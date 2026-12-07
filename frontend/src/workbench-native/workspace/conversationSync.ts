import type { Message } from '@earendil-works/pi-ai'
import { combineNativeSignals } from '../abort'
import { readRecords } from './database'
import { safeFileName } from './files'
import { restoreNativeReplayTurn } from '../context'
import type { NativeCheckPoint, NativeRunPolicy, NativeTurnMetadata } from '../protocol'
import { defaultBrowserMaxModelCalls, defaultBrowserMaxToolCalls, defaultBrowserRunLimitMode } from '../runLimits'
import { activityReferences, type NativePresentedTurn } from '../presentation'
import { createWorkbenchAccountRequest, isRetryableWorkbenchRequest } from './cloud'
import {
  conversationTitle, legacyTextTurn, nativeJSONBytes, publishableStates, syntheticAssistant, visibleText, type NativeConversationChange,
  type NativeConversationMutation, type NativeConversationMutationResult, type NativeConversationPage,
  type NativeConversationRecord, type NativeConversationTurn, type NativeSyncedConversation,
  type NativeSyncedMessage,
} from './conversationRecord'
import type { NativeSessionLease, NativeWorkspace } from './index'
import { NativeWorkspaceBusyError, type NativeFileSync, type NativeFileVersion } from './types'

export type { NativeConversationFile, NativeConversationMutationResult, NativeConversationRecord, NativeSyncedFile } from './conversationRecord'
const endpoint = '/workbench/native-conversations'
const pageSize = 20
const maxInitialHistoryPages = 5
const maxInitialHeadPages = 10
const openTimeoutMs = 20_000
const legacySnapshotLimit = 2 * 1024 * 1024

export type NativeConversationSyncStatus = 'local_only' | 'pending' | 'synced' | 'offline' | 'deleted'

export function projectNativeCheckpoint(
  checkpoint: NativeCheckPoint, title: string, files: NativeSyncedConversation['files'],
): NativeSyncedConversation {
  if (!publishableStates.has(checkpoint.status) || checkpoint.pending) throw new Error('只有已提交完成的对话内容可以同步')
  let turn = -1
  let turnTimestamp = 0
  const messages: NativeSyncedMessage[] = []
  for (const [index, source] of checkpoint.messages.entries()) {
    if (source.role !== 'user' && source.role !== 'assistant') continue
    const text = visibleText(source)
    const timestamp = Number.isFinite(source.timestamp) && source.timestamp > 0 ? source.timestamp : Date.now()
    if (typeof text !== 'string' || !text.trim()) continue
    if (source.role === 'user') { turn++; turnTimestamp = timestamp }
    if (turn < 0) continue
    messages.push({ id: `message-${index}-${Math.floor(timestamp)}`,
      turn_id: `turn-${turn}-${Math.floor(turnTimestamp)}`, role: source.role, text: text.split('\0').join(''),
      ...(source.role === 'assistant' ? { model: source.model } : {}), created_at: new Date(timestamp).toISOString() })
  }
  if (!messages.some(message => message.role === 'user')) throw new Error('这条对话还没有可同步的用户消息')
  return { version: 1, title: conversationTitle(title), messages, files }
}

export function projectPreviouslySyncedFiles(
  files: readonly NativeFileVersion[], sync: readonly NativeFileSync[],
): NativeSyncedConversation['files'] {
  const uploaded = new Map(sync.filter(entry => entry.status === 'synced').map(entry => [entry.versionId, entry.cloud]))
  return files.flatMap(file => {
    const identity = uploaded.get(file.id) ?? file.legacy
    if (!identity) return []
    return [{
      version_id: file.id, state: 'synced' as const, name: safeFileName(file.name), mime: file.mime,
      bytes: file.bytes, sha256: file.sha256, resource_id: identity.resourceId, cloud_version_id: identity.versionId,
    }]
  }).slice(0, 64)
}

function publicMessages(turn: NativeConversationTurn, fallbackModel: string): Message[] {
  return turn.messages.map(message => message.role === 'user'
    ? { role: 'user', content: message.text, timestamp: Date.parse(message.created_at) }
    : syntheticAssistant(message, fallbackModel))
}

function legacyTurns(legacy: NativeSyncedConversation | undefined): NativeConversationTurn[] {
  const turns = new Map<string, NativeConversationTurn>()
  for (const message of legacy?.messages ?? []) {
    const turn = turns.get(message.turn_id) ?? { id: message.turn_id, status: 'completed', messages: [] }
    turn.messages.push(message)
    turns.set(turn.id, turn)
  }
  return [...turns.values()]
}

function equivalentLegacySnapshot(value: unknown, snapshot: NativeSyncedConversation) {
  if (!value || typeof value !== 'object') return false
  const previous = value as NativeSyncedConversation
  if (previous.title !== snapshot.title || previous.messages.length !== snapshot.messages.length || previous.files.length !== snapshot.files.length) return false
  return previous.messages.every((item, index) => {
    const candidate = snapshot.messages[index]
    return candidate && item.id === candidate.id && item.turn_id === candidate.turn_id && item.role === candidate.role &&
      item.text === candidate.text && (item.model || '') === (candidate.model || '') && Date.parse(item.created_at) === Date.parse(candidate.created_at)
  }) && previous.files.every((file, index) => {
    const candidate = snapshot.files[index]
    return candidate && ['version_id', 'state', 'resource_id', 'cloud_version_id', 'name', 'mime', 'bytes', 'sha256'].every(key =>
      Reflect.get(file, key) === Reflect.get(candidate, key))
  })
}

export function selectedConversationTurns(entries: readonly NativeConversationChange[]): NativeConversationTurn[] {
  const turns = new Map<string, NativeConversationTurn>()
  for (const entry of entries) {
    if (entry.kind === 'turn') {
      if (entry.turn.replace_turn_id) turns.delete(entry.turn.replace_turn_id)
      turns.set(entry.turn.id, entry.turn)
    } else if (entry.kind === 'files') {
      const turn = turns.get(entry.turn_id)
      if (!turn) continue
      const byVersion = new Map((turn.files ?? []).map(file => [file.version_id, file]))
      for (const file of entry.files) byVersion.set(file.version_id, file)
      turns.set(turn.id, { ...turn, files: [...byVersion.values()] })
    }
  }
  return [...turns.values()]
}

export function restoreConversationCheckpoint(
  changes: readonly NativeConversationChange[],
  legacy?: NativeSyncedConversation,
  resolvePolicy?: (modelId?: string) => NativeRunPolicy | undefined,
): NativeCheckPoint | undefined {
  const turns = [...legacyTurns(legacy), ...selectedConversationTurns(changes)]
  const latest = turns.at(-1)
  if (!latest) return
  const previousModel = latest.policy?.model ?? [...latest.messages].reverse().find(message => message.role === 'assistant')?.model
  const policy = resolvePolicy?.(previousModel)
  const model = previousModel ?? policy?.model.id ?? ''
  const selected: NativeRunPolicy = {
    model: policy?.model.id === model ? policy.model : { id: model, protocol: 'responses' },
    reasoning: latest.policy?.reasoning ?? policy?.reasoning ?? '',
    webSearch: latest.policy?.web_search ?? policy?.webSearch ?? false,
    office: policy?.office ?? false,
    unlimitedRunLimits: policy?.unlimitedRunLimits ?? (defaultBrowserRunLimitMode === 'unlimited'),
    maxModelCalls: policy?.maxModelCalls ?? defaultBrowserMaxModelCalls,
    maxToolCalls: policy?.maxToolCalls ?? defaultBrowserMaxToolCalls,
  }
  const messages: Message[] = []
  const turnsByMessage: Record<number, NativeTurnMetadata> = {}
  const modelOperationIds = new Set<string>()
  const latestContext = restoreNativeReplayTurn(latest.context).context
  const fromTurnIndex = latestContext?.fromTurnId ? turns.findIndex(turn => turn.id === latestContext.fromTurnId) : 0
  let contextNeedsRebase = false
  for (const [index, turn] of turns.entries()) {
    const replay = restoreNativeReplayTurn(turn.context)
    const restored = replay.messages ?? publicMessages(turn, model)
    if (index >= Math.max(0, fromTurnIndex) && (!replay.messages || replay.projected)) contextNeedsRebase = true
    if (!restored.length || restored[0]?.role !== 'user') continue
    const cursor = messages.length
    const fileNames = new Map((turn.files ?? []).map(file => [file.version_id, file.name]))
    turnsByMessage[cursor] = {
      runId: turn.id,
      attachments: (turn.attachment_version_ids ?? []).map(versionId => ({ versionId, name: fileNames.get(versionId) || '附件' })),
      steeringMessageIndexes: restored.flatMap((message, offset) => offset > 0 && message.role === 'user' ? [cursor + offset] : []),
      completedAt: turn.duration_ms === undefined ? undefined : restored[0].timestamp + turn.duration_ms,
      modelOperationIds: turn.model_operation_ids,
      deliveryVersionIds: turn.output_version_ids,
      plannedItems: turn.plan?.slice(0, 16).map(item => ({ description: item.description, status: item.status })),
      publicActivityOnly: replay.projected,
    }
    for (const id of turn.model_operation_ids ?? []) modelOperationIds.add(id)
    messages.push(...restored)
  }
  return {
    version: 1, runId: latest.id, status: latest.status, policy: selected, messages, turnsByMessage,
    modelCalls: latest.model_operation_ids?.length ?? 0, toolCalls: latest.tools?.length ?? 0,
    modelOperationIds: [...modelOperationIds], context: latestContext, contextNeedsRebase, error: latest.error_summary,
  }
}

/** Restore the public timeline even when old executable context was compacted. */
export function syncTurnPresentation(turns: NativePresentedTurn[], changes: readonly NativeConversationChange[]): NativePresentedTurn[] {
  const byId = new Map(selectedConversationTurns(changes).map(turn => [turn.id, turn]))
  return turns.map(turn => {
    const remote = turn.runId && byId.get(turn.runId)
    if (!remote) return turn
    const items = restoreSyncedToolActivity(turn, remote)
    const toolReferences = items === turn.items ? turn.references : activityReferences(items)
    const referencesByURL = new Map(toolReferences.map(reference => [reference.url, reference]))
    const links = (remote.citations ?? []).flatMap(item => item.url
      ? [{ ...referencesByURL.get(item.url), title: item.title, url: item.url }] : [])
    return { ...turn, items, references: links.length ? links : toolReferences }
  })
}

function restoreSyncedToolActivity(turn: NativePresentedTurn, remote: NativeConversationTurn): NativePresentedTurn['items'] {
  if ((!turn.publicActivityOnly && turn.items.some(item => item.kind === 'tool')) || !remote.tools?.length) return turn.items
  const userIds = remote.messages.filter(message => message.role === 'user').map(message => message.id)
  const tools = new Map<string | undefined, NativePresentedTurn['items']>()
  for (const tool of remote.tools) {
    const anchor = tool.after_message_id ?? userIds[0]
    const group = tools.get(anchor) ?? []
    group.push({
      kind: 'tool', id: tool.id, batchId: tool.batch_id, label: tool.title ?? tool.name, state: tool.state,
      toolName: tool.tool_name, preview: tool.preview ?? '', input: tool.input_summary, parameters: tool.parameters_summary,
      result: tool.result_summary, durationMs: tool.duration_ms,
      generatedVersionId: tool.generated_version_id, deliveredVersionIds: tool.delivered_version_ids,
      sources: (tool.sources ?? []).flatMap(item => item.url ? [{ title: item.title, url: item.url, snippet: item.snippet }] : []),
    })
    tools.set(anchor, group)
  }
  let user = 0
  const items = [...(tools.get(userIds[0]) ?? [])]
  for (const item of turn.items) {
    if (turn.publicActivityOnly && item.kind === 'tool' && !item.structuredAnswer) continue
    items.push(item)
    if (item.kind === 'steering' && ++user < userIds.length) items.push(...(tools.get(userIds[user]) ?? []))
  }
  return items
}

interface APIError extends Error { status?: number; reason?: string; data?: NativeConversationRecord }
const statusOf = (error: unknown) => (error as APIError)?.status

function routeFor(id: string) { return `${endpoint}/${encodeURIComponent(id)}` }

function validateRecord(record: NativeConversationRecord) {
  if (!record || !/^[0-9a-f-]{36}$/.test(record.id) || !Number.isSafeInteger(record.revision) || record.revision < 1 ||
      typeof record.deleted !== 'boolean' || typeof record.updated_at !== 'string' ||
      (record.archived !== undefined && typeof record.archived !== 'boolean') ||
      (record.archive_revision !== undefined && (!Number.isSafeInteger(record.archive_revision) || record.archive_revision < 0)) ||
      (record.pinned !== undefined && typeof record.pinned !== 'boolean') ||
      (record.pin_revision !== undefined && (!Number.isSafeInteger(record.pin_revision) || record.pin_revision < 0)) ||
      (record.pinned_at !== undefined && typeof record.pinned_at !== 'string')) {
    throw new Error('云端对话记录格式有误')
  }
}

type SyncOptions = {
  policy?: (modelId?: string) => NativeRunPolicy | undefined
  beforeDelete?: (lease: NativeSessionLease) => Promise<void>
  onBranch?: (original: string, branch: NativeConversationRecord) => void
  onDeleted?: (id: string) => Promise<void>
}

export function createNativeConversationSync(userId: string | number, workspace: NativeWorkspace, options: SyncOptions = {}) {
  if (workspace.userId !== String(userId)) throw new Error('同步账号和本机工作区账号不一致')
  const { request, requestIfChanged, assertAccount } = createWorkbenchAccountRequest(userId)
  const lifetime = new AbortController()
  const { signal } = lifetime
  let flushInFlight: Promise<void> | undefined
  let retryTimer: ReturnType<typeof setTimeout> | undefined
  let retryDelay = 1000
  let listCursor: string | undefined
  let moreSessions = false
  const pendingForkIds = new Map<string, string>()
  let queriedOldQueue: Promise<Map<string, PreviousConversationState>> | undefined

  type PreviousConversationState = {
    id: string
    revision: number
    outbox?: { kind: 'delete' | 'put'; expectedRevision: number; snapshot?: NativeSyncedConversation }
  }

  function wire(body: unknown, method: string): RequestInit {
    return { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), signal }
  }

  async function acceptDeletion(record: NativeConversationRecord) {
    await options.onDeleted?.(record.id)
    await workspace.acceptConversationDeletion(record).catch(error => {
      if (!(error instanceof NativeWorkspaceBusyError)) throw error
    })
  }

  async function list(append = false): Promise<{ more: boolean }> {
    if (append && !moreSessions) return { more: false }
    await migrateOldQueue()
    const query = new URLSearchParams({ limit: '40' })
    if (append && listCursor) query.set('cursor', listCursor)
    const page = await request<{ items: NativeConversationRecord[]; next_cursor?: string }>(`${endpoint}?${query}`, { signal })
    const retired = await workspace.legacySessionIds()
    for (const record of page.items) {
      validateRecord(record)
      if (retired.has(record.id)) continue
      if (record.deleted) await acceptDeletion(record)
      else await workspace.updateConversationHeader(record)
    }
    listCursor = page.next_cursor
    moreSessions = Boolean(listCursor)
    return { more: moreSessions }
  }

  async function readPage(id: string, query: URLSearchParams, abort: AbortSignal) {
    query.set('limit', String(pageSize))
    const page = await request<NativeConversationPage>(`${routeFor(id)}/changes?${query}`, { signal: abort })
    validateRecord(page.conversation)
    if (!Array.isArray(page.changes)) throw new Error('云端对话增量格式有误')
    return page
  }

  async function open(id: string, incomingSignal?: AbortSignal): Promise<NativeConversationSyncStatus> {
    const scope = incomingSignal ? combineNativeSignals([signal, incomingSignal]) : signal
    const abort = combineNativeSignals([scope, AbortSignal.timeout(openTimeoutMs)])
    try {
      const oldStates = await migrateOldQueue()
      const state = await workspace.conversationState(id)
      if (state?.deleted) {
        if (state.remote?.deleted) await acceptDeletion(state.remote)
        return 'deleted'
      }
      // Only send an ETag for history committed locally, never one that came
      // just from a list response or a mutation ACK with missing revisions.
      const remote = state?.revision
        ? await requestIfChanged<NativeConversationRecord>(
          `${routeFor(id)}?view=sync`,
          state.revision,
          abort,
          state.remote?.archive_revision,
          state.remote?.pin_revision,
        )
        : await request<NativeConversationRecord>(`${routeFor(id)}?view=sync`, { signal: abort })
      if (!remote) return (await workspace.listConversationOutbox(id)).length ? 'pending' : 'synced'
      validateRecord(remote)
      if (remote.deleted) { await acceptDeletion(remote); return 'deleted' }
      await workspace.updateConversationHeader(remote)
      const previous = oldStates.get(id)?.outbox
      if (previous?.kind === 'put' && previous.snapshot) {
        if (remote.sync_version === 1 && previous.expectedRevision === remote.revision) {
          if (await workspace.queueLegacyConversation(id, previous.snapshot, remote.revision)) {
            void flush().catch(() => {})
            return 'pending'
          }
        } else if (!state?.revision && await workspace.loadCheckpoint<NativeCheckPoint>(id)) {
          // A V1 operation had no idempotency ID. Preserve the on-device
          // result when its first retry races another already-updated device.
          const existing = await request<NativeConversationRecord>(routeFor(id), { signal: abort })
          if ('snapshot' in existing && equivalentLegacySnapshot(existing.snapshot, previous.snapshot)) {
            await loadChanges(id, remote, 0, undefined, abort)
            return 'synced'
          }
          const local = await workspace.loadCheckpoint<NativeCheckPoint>(id)
          if (local) await preserveOlderDivergence(id, local, previous.snapshot.title)
        }
      }
      if ((await workspace.listConversationOutbox(id)).some(item => item.kind !== 'rename')) return 'pending'
      if (remote.revision <= (state?.revision ?? 0)) return 'synced'
      // The previous V1 client may change its snapshot without emitting any
      // round deltas. A fresh seed is needed until the first V2 change.
      if (remote.sync_version === 1 && state?.revision && !remote.head_turn_id) {
        const page = await readPage(id, new URLSearchParams({ tail: 'true', through_revision: String(remote.revision) }), abort)
        if (page.conversation.deleted) { await acceptDeletion(page.conversation); return 'deleted' }
        const applied = await workspace.applyConversationChanges(remote, page.changes,
          (entries, legacy) => restoreConversationCheckpoint(entries, legacy, options.policy),
          { baseRevision: state.revision, legacy: page.legacy_snapshot }, abort)
        return applied ? 'synced' : 'offline'
      }
      return await loadChanges(id, remote, state?.revision ?? 0, state?.oldestBefore, abort) ? 'synced' : 'deleted'
    } catch (error) {
      if (scope.aborted) return 'local_only'
      if (abort.aborted) return 'offline'
      if (statusOf(error) === 404 && await workspace.getSession(id)) {
        if ((await workspace.listConversationOutbox(id)).length) return 'pending'
        return await migratePreviousLocalConversation(id) ? 'pending' : 'local_only'
      }
      if (error instanceof NativeWorkspaceBusyError || isRetryableWorkbenchRequest(error)) return 'offline'
      throw error
    }
  }

  async function preserveOlderDivergence(id: string, checkpoint: NativeCheckPoint, title: string) {
    const branch = await workspace.copyLegacyConversation(id, checkpoint, title)
    if (!branch) return
    const snapshot = projectNativeCheckpoint(checkpoint, branch.title, [])
    if (nativeJSONBytes(snapshot) <= legacySnapshotLimit && !snapshot.messages.some(message => new TextEncoder().encode(message.text).length > 128 * 1024)) {
      await workspace.queueLegacyConversation(branch.id, snapshot)
    } else await workspace.queueLegacyTurns(branch.id, checkpoint, snapshot.title, legacyTurns(snapshot).map(turn => legacyTextTurn(turn.messages, crypto.randomUUID())))
    void flush().catch(() => {})
  }

  async function migratePreviousLocalConversation(id: string) {
    if ((await workspace.conversationState(id))?.deleted) return false
    const session = await workspace.getSession(id)
    if (!session || (await workspace.listConversationOutbox(id)).length) return false
    const checkpoint = await workspace.loadCheckpoint<NativeCheckPoint>(id)
    if (!checkpoint || !publishableStates.has(checkpoint.status) || checkpoint.pending) return false
    const [files, sync] = await Promise.all([workspace.listFiles(id), workspace.listFileSync()])
    const snapshot = projectNativeCheckpoint(checkpoint, session.title, projectPreviouslySyncedFiles(files, sync))
    const queued = nativeJSONBytes(snapshot) <= legacySnapshotLimit && !snapshot.messages.some(message => new TextEncoder().encode(message.text).length > 128 * 1024)
      ? await workspace.queueLegacyConversation(id, snapshot)
      : await workspace.queueLegacyTurns(id, checkpoint, snapshot.title, legacyTurns(snapshot).map(turn => turn.messages)
        .map(messages => legacyTextTurn(messages, crypto.randomUUID())))
    if (queued) void flush().catch(() => {})
    return queued
  }

  function migrateOldQueue() {
    queriedOldQueue ??= (async () => {
      // V1 used a separate IndexedDB. Preserve offline deletion requests so
      // a previously deleted session is never pulled back by the new client.
      if (typeof indexedDB.databases === 'function') {
        const listed = await indexedDB.databases()
        if (!listed.some(item => item.name === `hahacode-native-conversation-sync-${userId}`)) return new Map<string, PreviousConversationState>()
      }
      const db = await new Promise<IDBDatabase>((resolve, reject) => {
        const opening = indexedDB.open(`hahacode-native-conversation-sync-${userId}`)
        opening.onsuccess = () => resolve(opening.result)
        opening.onerror = () => reject(opening.error)
      })
      try {
        if (!db.objectStoreNames.contains('conversations')) return new Map<string, PreviousConversationState>()
        const retired = await workspace.legacySessionIds()
        const states = await readRecords<PreviousConversationState>(
          db.transaction('conversations', 'readonly').objectStore('conversations'))
        for (const state of states) {
          signal.throwIfAborted()
          if (state.outbox?.kind === 'delete' && !retired.has(state.id) && !(await workspace.conversationState(state.id))?.deleted) {
            await workspace.deleteConversation(state.id, state.outbox.expectedRevision)
          }
        }
        return new Map(states.filter(state => !retired.has(state.id)).map(state => [state.id, state]))
      } finally { db.close() }
    })()
    return queriedOldQueue
  }

  async function loadChanges(
    id: string, remote: NativeConversationRecord, baseRevision: number, oldestBefore: number | undefined, abort: AbortSignal,
    earlier = false,
  ) {
    const bound = String(remote.revision)
    const entries: NativeConversationChange[] = []
    let legacy: NativeSyncedConversation | undefined
    if (!baseRevision || earlier) {
      let before = earlier ? oldestBefore : undefined
      for (let pages = 0; ; pages++) {
        const query = new URLSearchParams({ through_revision: bound })
        if (before) query.set('before_revision', String(before))
        else query.set('tail', 'true')
        const page = await readPage(id, query, abort)
        if (page.conversation.deleted) { await acceptDeletion(page.conversation); return false }
        entries.unshift(...page.changes)
        legacy = page.legacy_snapshot ?? legacy
        oldestBefore = page.previous_before_revision
        // Pull another page only if the current replay checkpoint still
        // depends on material earlier than the pages already loaded.
        const last = selectedConversationTurns(entries).at(-1)
        const replay = last ? restoreNativeReplayTurn(last.context).context : undefined
        const floor = replay?.fromTurnId
        const hasHead = remote.head_turn_id ? last?.id === remote.head_turn_id : true
        if (earlier || !oldestBefore || pages + 1 >= maxInitialHeadPages || (hasHead &&
          (pages + 1 >= maxInitialHistoryPages || (!floor && Boolean(last)) ||
            entries.some(change => change.kind === 'turn' && change.turn.id === floor)))) break
        if (before !== undefined && oldestBefore >= before) throw new Error('云端对话分页异常')
        before = oldestBefore
      }
    } else {
      let after = baseRevision
      for (;;) {
        const page = await readPage(id, new URLSearchParams({ after_revision: String(after), through_revision: bound }), abort)
        if (page.conversation.deleted) { await acceptDeletion(page.conversation); return false }
        entries.push(...page.changes)
        legacy = page.legacy_snapshot ?? legacy
        if (page.next_after_revision === undefined) break
        if (page.next_after_revision <= after) throw new Error('云端对话分页异常')
        after = page.next_after_revision
      }
    }
    const materialize = (changes: NativeConversationChange[], previous?: NativeSyncedConversation) =>
      restoreConversationCheckpoint(changes, previous, options.policy)
    const applied = await workspace.applyConversationChanges(remote, entries, materialize, {
      baseRevision, oldestBefore, legacy, keepOlder: earlier,
    }, abort)
    if (!applied) throw new NativeWorkspaceBusyError()
    return true
  }

  async function loadEarlier(id: string): Promise<boolean> {
    const state = await workspace.conversationState(id)
    if (!state?.remote || !state.oldestBefore || state.deleted || !state.revision) return false
    await loadChanges(id, { ...state.remote, revision: state.revision }, state.revision, state.oldestBefore, signal, true)
    return Boolean((await workspace.conversationState(id))?.oldestBefore)
  }

  function appendTurn(path: string, entry: Extract<NativeConversationMutation, { kind: 'turn' }>) {
    return request<NativeConversationMutationResult>(`${path}/turns`, wire({
      operation_id: entry.operationId, base_revision: entry.baseRevision, base_head: entry.baseHead,
      base_context_version: entry.baseContextVersion, title: entry.title, turn: entry.turn,
    }, 'POST'))
  }

  function compatibleTurn(turn: NativeConversationTurn): NativeConversationTurn | undefined {
    const { tools, plan, context, error_summary: errorSummary, ...compatible } = turn
    const replay = restoreNativeReplayTurn(context)
    const rebase = replay.projected || !!replay.context?.prunedBeforeTurnId
    if (!rebase && !plan?.length && !errorSummary &&
        !tools?.some(tool => tool.tool_name !== undefined || tool.parameters_summary !== undefined)) return
    // An older decoder rejects the replay markers. Drop the replay as a unit
    // so recipients rebuild model context from the public turns.
    return { ...compatible, context: rebase ? undefined : context,
      tools: tools?.map(({ tool_name: _name, parameters_summary: _parameters, ...tool }) => tool) }
  }

  async function publish(entry: NativeConversationMutation) {
    const path = routeFor(entry.sessionId)
    const state = await workspace.conversationState(entry.sessionId)
    try {
      if (entry.kind === 'delete') {
        const record = await request<NativeConversationRecord>(path, wire({ expected_revision: entry.baseRevision, keep_files: entry.keepFiles }, 'DELETE'))
        await acceptDeletion(record)
        return
      }
      if (entry.kind === 'legacy') {
        const record = await request<NativeConversationRecord>(path,
          wire({ expected_revision: entry.baseRevision, snapshot: entry.snapshot }, 'PUT'))
        validateRecord(record)
        await workspace.acknowledgeConversationMutation(entry, record, record.revision)
        return
      }
      if (entry.kind === 'rename' && entry.baseRevision === undefined) {
        if (!state?.remote?.revision) throw new NativeWorkspaceBusyError()
        entry = { ...entry, baseRevision: state.remote.revision }
        await workspace.updatePendingConversationMutation(entry)
      }
      let result: NativeConversationMutationResult
      if (entry.kind === 'turn') {
        try {
          result = await appendTurn(path, entry)
        } catch (error) {
          if (statusOf(error) !== 400 || (error as APIError).reason !== 'NATIVE_CONVERSATION_INVALID') throw error
          const turn = compatibleTurn(entry.turn)
          if (!turn) throw error
          entry = { ...entry, turn }
          // Save the exact fallback before sending it so a lost response
          // cannot lead to a different request with the same operation ID.
          await workspace.updatePendingConversationMutation(entry)
          result = await appendTurn(path, entry)
        }
      } else {
        result = await request<NativeConversationMutationResult>(path, wire({
          operation_id: entry.operationId, base_revision: entry.baseRevision, title: entry.title,
        }, 'PATCH'))
      }
      validateRecord(result.conversation)
      if (result.conversation.deleted) { await acceptDeletion(result.conversation); return }
      if (entry.kind === 'turn' && result.files) {
        for (const file of result.files) {
          if (file.state === 'revoked') await workspace.applyFileRevocation(file.version_id, file.resource_id)
        }
        entry = { ...entry, turn: { ...entry.turn, files: result.files } }
      }
      await workspace.acknowledgeConversationMutation(entry, result.conversation, result.revision)
      if (result.branched) {
        options.onBranch?.(entry.sessionId, result.conversation)
        await open(entry.sessionId)
      } else if ((await workspace.conversationState(entry.sessionId))?.revision !== result.conversation.revision) {
        await open(entry.sessionId)
      }
    } catch (error) {
      const conflict = (error as APIError)?.data
      if (statusOf(error) !== 409 || !conflict || typeof conflict.revision !== 'number') throw error
      if (conflict.deleted) { await acceptDeletion(conflict); return }
      if (entry.kind === 'delete' || entry.kind === 'rename') {
        await workspace.updatePendingConversationMutation({ ...entry, baseRevision: conflict.revision })
        if (entry.kind === 'rename') await workspace.updateConversationHeader(conflict)
      } else if (entry.kind === 'legacy' && 'snapshot' in conflict && equivalentLegacySnapshot(conflict.snapshot, entry.snapshot)) {
        await workspace.acknowledgeConversationMutation(entry, conflict, conflict.revision)
        return
      }
      throw new NativeWorkspaceBusyError()
    }
  }

  function scheduleRetry() {
    if (retryTimer || signal.aborted) return
    retryTimer = setTimeout(() => {
      retryTimer = undefined
      void flush().catch(() => {})
    }, retryDelay)
    retryDelay = Math.min(30_000, retryDelay * 2)
  }

  function flush() {
    if (flushInFlight) return flushInFlight
    flushInFlight = navigator.locks.request(`hahacode-native-workspace-${userId}:conversation-sync`, { signal }, async () => {
      assertAccount()
      await migrateOldQueue()
      const blocked = new Set<string>()
      let retry = false
      while (!signal.aborted) {
        const entries = await workspace.listConversationOutbox()
        if (!entries.length) break
        const entry = entries.find(item => !blocked.has(item.sessionId))
        if (!entry) break
        if (entry.blockedReason) { blocked.add(entry.sessionId); continue }
        try { await publish(entry) } catch (error) {
          blocked.add(entry.sessionId)
          if (signal.aborted) return
          if (error instanceof NativeWorkspaceBusyError || isRetryableWorkbenchRequest(error)) retry = true
          else await workspace.updatePendingConversationMutation({ ...entry, blockedReason: error instanceof Error ? error.message : '云端同步失败。' })
        }
      }
      if (retry) scheduleRetry()
      else retryDelay = 1000
    }).finally(() => { flushInFlight = undefined })
    return flushInFlight
  }

  async function remove(id: string, deletion: { keepFiles?: boolean } = {}) {
    if (options.beforeDelete && await workspace.getSession(id)) {
      await workspace.withSession(id, options.beforeDelete).catch(error => {
        if (!isRetryableWorkbenchRequest(error)) throw error
      })
    }
    await workspace.deleteConversation(id, undefined, deletion.keepFiles)
    await flush()
  }

  async function rename(id: string, title: string) {
    await workspace.enqueueConversationRename(id, title)
    await flush()
  }

  async function archive(id: string, archived: boolean) {
    await flush()
    const state = await workspace.conversationState(id)
    if (!state?.remote || state.deleted) throw new Error('请先同步这条对话再操作。')
    try {
      const result = await request<NativeConversationMutationResult>(`${routeFor(id)}/archive`, wire({
        archived, expected_archive_revision: state.remote.archive_revision ?? 0,
      }, 'PUT'))
      validateRecord(result.conversation)
      await workspace.updateConversationHeader(result.conversation)
    } catch (error) {
      const conflict = (error as APIError).data
      if (statusOf(error) !== 409 || !conflict) throw error
      validateRecord(conflict)
      if (conflict.deleted) await acceptDeletion(conflict)
      else await workspace.updateConversationHeader(conflict)
      throw new Error('对话状态已在另一设备更新，请查看后再操作。')
    }
  }

  async function pin(id: string, pinned: boolean) {
    await flush()
    const state = await workspace.conversationState(id)
    if (state?.deleted) throw new Error('此对话已删除。')
    if (!state?.remote) {
      await workspace.setLocalConversationPinned(id, pinned)
      return
    }
    try {
      const result = await request<NativeConversationMutationResult>(`${routeFor(id)}/pin`, wire({
        pinned, expected_pin_revision: state.remote.pin_revision ?? 0,
      }, 'PUT'))
      validateRecord(result.conversation)
      await workspace.updateConversationHeader(result.conversation)
    } catch (error) {
      const conflict = (error as APIError).data
      if (statusOf(error) !== 409 || !conflict) throw error
      validateRecord(conflict)
      if (conflict.deleted) await acceptDeletion(conflict)
      else await workspace.updateConversationHeader(conflict)
      throw new Error('对话置顶状态已在另一设备更新，请查看后再操作。')
    }
  }

  async function fork(id: string, turnId: string) {
    const key = `${id}:${turnId}`
    const operationId = pendingForkIds.get(key) ?? crypto.randomUUID()
    pendingForkIds.set(key, operationId)
    const result = await request<NativeConversationMutationResult>(`${routeFor(id)}/forks`, wire({
      operation_id: operationId, turn_id: turnId,
    }, 'POST')).catch(error => {
      if ((error as APIError)?.reason === 'NATIVE_CONVERSATION_FORK_FILES_PENDING') {
        throw new Error('此轮或更早的文件仍在同步。请在生成文件的浏览器中完成同步，再创建分支。')
      }
      throw error
    })
    validateRecord(result.conversation)
    if (!result.branched || result.conversation.branch_from !== id || result.turn_id !== turnId) {
      throw new Error('云端分支记录格式有误')
    }
    await workspace.updateConversationHeader(result.conversation, { inheritProjectFrom: id })
    pendingForkIds.delete(key)
    return result.conversation
  }

  return { open, list, loadEarlier, flush, delete: remove, rename, archive, pin, fork, close() {
    lifetime.abort()
    if (retryTimer) clearTimeout(retryTimer)
  } }
}
