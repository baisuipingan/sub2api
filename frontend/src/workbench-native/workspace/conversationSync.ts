import type { AssistantMessage, Message } from '@earendil-works/pi-ai'
import type { NativeCheckPoint, NativeRunPolicy } from '../protocol'
import { createWorkbenchAccountRequest } from './cloud'
import type { NativeWorkspace } from './index'
import { NativeWorkspaceBusyError, type NativeFileSync, type NativeSession } from './types'

const endpoint = '/workbench/native-conversations'
const databaseVersion = 1
const maximumBytes = 2 * 1024 * 1024
const publishableStates = new Set<NativeCheckPoint['status']>(['completed', 'partial', 'stopped', 'failed'])

class NativeConversationNotCommittedError extends Error {}

export interface NativeSyncedMessage {
  id: string
  turn_id: string
  role: 'user' | 'assistant'
  text: string
  model?: string
  created_at: string
}

export interface NativeSyncedFile {
  version_id: string
  state: 'synced' | 'local_unavailable'
  resource_id?: string
  cloud_version_id?: string
  name: string
  mime: string
  bytes?: number
  sha256?: string
}

export interface NativeSyncedConversation {
  version: 1
  title: string
  messages: NativeSyncedMessage[]
  files: NativeSyncedFile[]
  citations?: { title: string; url?: string }[]
}

export interface NativeConversationRecord {
  id: string
  title: string
  revision: number
  branch_from?: string
  snapshot?: NativeSyncedConversation
  deleted: boolean
  created_at: string
  updated_at: string
}

export type NativeConversationSyncStatus = 'local_only' | 'pending' | 'synced' | 'conflict' | 'deleted'

interface Outbox {
  kind: 'put' | 'delete'
  snapshot?: NativeSyncedConversation
  expectedRevision: number
  branchFrom?: string
}

interface NativeDeleteResult {
  deleted: boolean
  revision: number
  updatedAt: string
}

interface LocalSyncState {
  id: string
  status: NativeConversationSyncStatus
  revision: number
  branchFrom?: string
  outbox?: Outbox
  remotePending?: NativeConversationRecord
  fileManifests?: NativeSyncedFile[]
  updatedAt: string
}

interface SyncDatabase extends IDBDatabase {}
interface APIError extends Error { status?: number; data?: NativeConversationRecord }
type SyncRecordResult = NativeConversationRecord & { conflict?: boolean }

function idbValue<T>(request: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => reject(request.error)
  })
}

function openSyncDatabase(userId: string): Promise<SyncDatabase> {
  const request = indexedDB.open(`hahacode-native-conversation-sync-${userId}`, databaseVersion)
  request.onupgradeneeded = () => request.result.createObjectStore('conversations', { keyPath: 'id' })
  return idbValue(request)
}

async function transact<T>(db: SyncDatabase, mode: IDBTransactionMode, work: (store: IDBObjectStore) => Promise<T>): Promise<T> {
  const tx = db.transaction('conversations', mode)
  const complete = new Promise<void>((resolve, reject) => {
    tx.oncomplete = () => resolve()
    tx.onabort = () => reject(tx.error || new DOMException('同步记录事务失败', 'AbortError'))
  })
  void complete.catch(() => {})
  try {
    const value = await work(tx.objectStore('conversations'))
    await complete
    return value
  } catch (error) {
    try { tx.abort() } catch { /* The transaction has already finished. */ }
    await complete.catch(() => {})
    throw error
  }
}

function normalizeText(message: Message): string | undefined {
  if (message.role === 'user') {
    if (typeof message.content === 'string') return message.content
    return message.content.filter(part => part.type === 'text').map(part => part.text).join('')
  }
  if (message.role === 'assistant' && (message.stopReason === 'stop' || message.stopReason === 'length')) {
    return message.content.filter(part => part.type === 'text').map(part => part.text).join('')
  }
}

export function projectNativeCheckpoint(checkpoint: NativeCheckPoint, title: string, files: NativeSyncedFile[]): NativeSyncedConversation {
  if (!publishableStates.has(checkpoint.status) || checkpoint.pending) {
    throw new NativeConversationNotCommittedError('只有已提交完成的对话内容可以同步')
  }

  let turn = -1
  let turnTimestamp = 0
  const messages: NativeSyncedMessage[] = []
  for (let index = 0; index < checkpoint.messages.length; index++) {
    const source = checkpoint.messages[index]!
    if (source.role !== 'user' && source.role !== 'assistant') continue
    const text = normalizeText(source as Message)
    const timestamp = Number.isFinite(source.timestamp) && source.timestamp > 0 ? source.timestamp : Date.now()
    if (typeof text !== 'string' || !text.trim()) continue
    if (source.role === 'user') {
      turn++
      turnTimestamp = timestamp
    }
    if (turn < 0) continue
    messages.push({
      id: `message-${index}-${Math.floor(timestamp)}`,
      turn_id: `turn-${turn}-${Math.floor(turnTimestamp)}`,
      role: source.role,
      text,
      ...(source.role === 'assistant' ? { model: (source as AssistantMessage).model } : {}),
      created_at: new Date(timestamp).toISOString(),
    })
  }
    if (!messages.some(message => message.role === 'user')) throw new NativeConversationNotCommittedError('这条对话还没有可同步的用户消息')
  return { version: 1, title: title.slice(0, 200) || '新对话', messages, files }
}

function checkpointFromSnapshot(snapshot: NativeSyncedConversation, policy?: NativeRunPolicy): NativeCheckPoint {
  let model = policy?.model.id || ''
  for (let index = snapshot.messages.length - 1; index >= 0; index--) {
    const message = snapshot.messages[index]
    if (message?.role === 'assistant' && message.model) { model = message.model; break }
  }
  const resolvedPolicy = policy ?? {
    model: { id: model, display_name: '已同步的历史模型', protocol: 'responses' as const },
    reasoning: '', webSearch: false, office: false,
    maxModelCalls: 24, maxToolCalls: 64,
  }
  const messages: Message[] = snapshot.messages.map(message => message.role === 'user'
    ? { role: 'user', content: message.text, timestamp: Date.parse(message.created_at) }
    : ({
        role: 'assistant', content: [{ type: 'text', text: message.text }],
        api: 'openai-responses', provider: 'openai', model: message.model || model,
        usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0,
          cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
        stopReason: 'stop', timestamp: Date.parse(message.created_at),
      } as AssistantMessage))
  return {
    version: 1, runId: crypto.randomUUID(), status: 'completed', policy: resolvedPolicy,
    messages, modelCalls: 0, toolCalls: 0, activeFileIds: [],
  }
}

function validateRecord(record: NativeConversationRecord, includeSnapshot = true): void {
  if (!record || !/^[a-f0-9-]{36}$/.test(record.id) || !Number.isSafeInteger(record.revision) || record.revision < 1 ||
      typeof record.deleted !== 'boolean' || typeof record.updated_at !== 'string') throw new Error('云端对话记录格式有误')
  if (includeSnapshot && !record.deleted && (!record.snapshot || record.snapshot.version !== 1 || !Array.isArray(record.snapshot.messages))) {
    throw new Error('云端对话快照格式有误')
  }
}

function isTransient(error: unknown): boolean {
  const status = (error as APIError)?.status
  return status === undefined || status === 408 || status === 425 || status === 429 || status >= 500
}

function sameSnapshot(left: NativeSyncedConversation, right?: NativeSyncedConversation): boolean {
  return Boolean(right && JSON.stringify(left) === JSON.stringify(right))
}

export function createNativeConversationSync(
  userId: string | number,
  workspace: NativeWorkspace,
  options: { policy?: NativeRunPolicy; beforeDelete?: (lease: import('./index').NativeSessionLease) => Promise<void> } = {},
) {
  if (workspace.userId !== String(userId)) throw new Error('同步账号和本机工作区账号不一致')
  const { request, assertAccount } = createWorkbenchAccountRequest(userId)
  let databasePromise: Promise<SyncDatabase> | undefined

  function database() {
    assertAccount()
    return databasePromise ??= openSyncDatabase(String(userId))
  }

  async function getState(id: string): Promise<LocalSyncState | undefined> {
    return transact(await database(), 'readonly', store => idbValue(store.get(id)))
  }

  async function setState(state: LocalSyncState): Promise<void> {
    assertAccount()
    await transact(await database(), 'readwrite', async store => { store.put(state) })
  }

  async function listStates(legacyIDs: Set<string>): Promise<LocalSyncState[]> {
    return transact(await database(), legacyIDs.size ? 'readwrite' : 'readonly', async store => {
      const states = await idbValue<LocalSyncState[]>(store.getAll())
      for (const id of legacyIDs) store.delete(id)
      return states.filter(state => !legacyIDs.has(state.id))
    })
  }

  async function saveSnapshot(sessionId: string): Promise<{ session: NativeSession; checkpoint: NativeCheckPoint; snapshot: NativeSyncedConversation }> {
    return workspace.withSession(sessionId, async lease => {
      const session = await workspace.getSession(sessionId)
      const checkpoint = await lease.loadCheckpoint<NativeCheckPoint>()
      if (!session || !checkpoint) throw new Error('本机会话或已提交记录不存在')
      const [files, sync] = await Promise.all([lease.listFiles(), workspace.listFileSync()])
      const byVersion = new Map<string, NativeFileSync>(sync.map(entry => [entry.versionId, entry]))
      const manifest: NativeSyncedFile[] = files.map(file => {
        const cloud = byVersion.get(file.id)?.cloud
        if (cloud && byVersion.get(file.id)?.status === 'synced') {
          return {
            version_id: file.id, state: 'synced' as const,
            resource_id: cloud.resourceId, cloud_version_id: cloud.versionId,
            name: file.name, mime: file.mime, bytes: file.bytes, sha256: file.sha256,
          }
        }
        if (file.legacy) {
          return {
            version_id: file.id, state: 'synced' as const,
            resource_id: file.legacy.resourceId, cloud_version_id: file.legacy.versionId,
            name: file.name, mime: file.mime, bytes: file.bytes, sha256: file.sha256,
          }
        }
        return { version_id: file.id, state: 'local_unavailable' as const, name: file.name, mime: file.mime }
      })
      const localState = await getState(sessionId)
      const localVersionIDs = new Set(manifest.map(file => file.version_id))
      for (const file of localState?.fileManifests ?? []) {
        if (!localVersionIDs.has(file.version_id)) manifest.push(file)
      }
      const snapshot = projectNativeCheckpoint(checkpoint, session.title, manifest)
      if (new TextEncoder().encode(JSON.stringify(snapshot)).byteLength > maximumBytes) throw new Error('对话内容超过跨设备同步大小上限')
      return { session, checkpoint, snapshot }
    })
  }

  async function put(id: string, outbox: Outbox): Promise<NativeConversationRecord> {
    assertAccount()
    const record = await request<NativeConversationRecord>(`${endpoint}/${encodeURIComponent(id)}`, {
      method: 'PUT', signal: undefined, headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ expected_revision: outbox.expectedRevision, ...(outbox.branchFrom ? { branch_from: outbox.branchFrom } : {}), snapshot: outbox.snapshot }),
    })
    validateRecord(record)
    return record
  }

  async function get(id: string, signal?: AbortSignal): Promise<NativeConversationRecord> {
    assertAccount()
    const record = await request<NativeConversationRecord>(`${endpoint}/${encodeURIComponent(id)}`, { signal })
    validateRecord(record)
    return record
  }

  async function remove(id: string, expectedRevision: number): Promise<NativeConversationRecord> {
    const record = await request<NativeConversationRecord>(`${endpoint}/${encodeURIComponent(id)}`, {
      method: 'DELETE', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ expected_revision: expectedRevision }),
    })
    validateRecord(record)
    return record
  }

  async function applyRemote(record: NativeConversationRecord): Promise<void> {
    validateRecord(record)
    if (record.deleted) {
      const current = await workspace.getSession(record.id)
      if (current) await workspace.deleteSession(record.id, options.beforeDelete)
      await setState({ id: record.id, status: 'deleted', revision: record.revision, updatedAt: new Date().toISOString() })
      return
    }
    const current = await workspace.getSession(record.id)
    if (!current) await workspace.createSession(record.title, record.id)
    await workspace.withSession(record.id, async lease => {
      lease.signal.throwIfAborted()
      const checkpoint = checkpointFromSnapshot(record.snapshot!, options.policy)
      checkpoint.activeFileIds = []
      const previous = await lease.loadCheckpoint<NativeCheckPoint>()
      if (previous && options.beforeDelete) await options.beforeDelete(lease)
      const localFiles = await lease.listFiles()
      const remoteVersionIDs = new Set(record.snapshot!.files.map(file => file.version_id))
      for (const file of localFiles) if (!remoteVersionIDs.has(file.id)) await lease.detachFile(file.id)
      const localVersions = new Set(localFiles.map(file => file.id))
      for (const file of record.snapshot!.files) {
        if (localVersions.has(file.version_id)) {
          checkpoint.activeFileIds.push(file.version_id)
          await lease.attachFile(file.version_id)
        }
      }
      await lease.saveCheckpoint(checkpoint)
    })
    if (current?.title !== record.title) await workspace.renameSession(record.id, record.title)
    await setState({ id: record.id, status: 'synced', revision: record.revision, branchFrom: record.branch_from,
      fileManifests: record.snapshot!.files, updatedAt: record.updated_at })
  }

  async function makeConflictBranch(
    id: string,
    localCheckpoint: NativeCheckPoint,
    localSnapshot: NativeSyncedConversation,
    remote: NativeConversationRecord,
  ): Promise<NativeSession> {
    const localState = await getState(id)
    const branchId = crypto.randomUUID()
    const branch = await workspace.createSession(localSnapshot.title, branchId)
    const branchCheckpoint = { ...localCheckpoint, runId: crypto.randomUUID(), pending: undefined, modelOperationIds: [] }
    await workspace.withSession(branchId, async lease => {
      await lease.saveCheckpoint(branchCheckpoint)
      for (const file of localCheckpoint.activeFileIds ?? []) {
        if ((await workspace.getFileVersion(file))?.id) await lease.attachFile(file)
      }
    })
    await setState({
      id: branchId, status: 'pending', revision: 0, branchFrom: id,
      outbox: { kind: 'put', expectedRevision: 0, branchFrom: id, snapshot: localSnapshot },
      fileManifests: localSnapshot.files,
      updatedAt: new Date().toISOString(),
    })
    await applyRemote(remote)
    if (localState && !remote.deleted) {
      await setState({ ...localState, status: 'synced', revision: remote.revision, outbox: undefined,
        fileManifests: remote.snapshot?.files, updatedAt: remote.updated_at })
    }
    return branch
  }

  async function sendOutbox(id: string, outbox: Outbox): Promise<SyncRecordResult | undefined> {
    try {
      return outbox.kind === 'put' ? await put(id, outbox) : await remove(id, outbox.expectedRevision)
    } catch (error) {
      const conflict = error as APIError
      if (conflict.status === 409 && conflict.data) {
        validateRecord(conflict.data)
        return { ...conflict.data, conflict: true }
      }
      if (!isTransient(error)) throw error
      throw Object.assign(new Error(error instanceof Error ? error.message : '同步请求暂时失败'), { retryable: true })
    }
  }

  async function publish(sessionId: string): Promise<{ status: NativeConversationSyncStatus; record?: NativeConversationRecord; branch?: NativeSession }> {
    assertAccount()
    const currentState = await getState(sessionId)
    if (currentState?.status === 'local_only') return { status: 'local_only' }
    if (currentState?.status === 'deleted') return { status: 'deleted' }
    const { checkpoint, snapshot } = await saveSnapshot(sessionId)
    const outbox: Outbox = { kind: 'put', expectedRevision: currentState?.revision ?? 0, branchFrom: currentState?.branchFrom, snapshot }
    await setState({ id: sessionId, status: 'pending', revision: outbox.expectedRevision, branchFrom: outbox.branchFrom, outbox, updatedAt: new Date().toISOString() })
    let record: SyncRecordResult | undefined
    try { record = await sendOutbox(sessionId, outbox) }
    catch (error) {
      if ((error as { retryable?: boolean }).retryable) return { status: 'pending' }
      throw error
    }
    if (!record) return { status: 'pending' }
    if (!record.conflict && !record.deleted && record.id === sessionId && record.revision === outbox.expectedRevision + 1) {
      await setState({ id: sessionId, status: 'synced', revision: record.revision, branchFrom: record.branch_from,
        fileManifests: snapshot.files, updatedAt: record.updated_at })
      return { status: 'synced', record }
    }
    if (!record.deleted && sameSnapshot(snapshot, record.snapshot)) {
      await setState({ id: sessionId, status: 'synced', revision: record.revision, branchFrom: record.branch_from,
        fileManifests: record.snapshot?.files, updatedAt: record.updated_at })
      return { status: 'synced', record }
    }
    const branch = await makeConflictBranch(sessionId, checkpoint, snapshot, record)
    const branchState = await getState(branch.id)
    if (branchState?.outbox) {
      const branchResult = await sendOutbox(branch.id, branchState.outbox).catch(error => {
        if ((error as { retryable?: boolean }).retryable) return undefined
        throw error
      })
      if (branchResult && !branchResult.conflict && !branchResult.deleted && branchResult.revision === 1) {
        await setState({ id: branch.id, status: 'synced', revision: branchResult.revision, branchFrom: sessionId,
          fileManifests: snapshot.files, updatedAt: branchResult.updated_at })
        return { status: 'conflict', record, branch }
      }
    }
    return { status: 'conflict', record, branch }
  }

  async function flushPending(legacyIDs?: Set<string>): Promise<void> {
    for (const state of await listStates(legacyIDs ?? await workspace.legacySessionIds())) {
      assertAccount()
      if (state.status !== 'pending' || !state.outbox) continue
      const result = await sendOutbox(state.id, state.outbox).catch(error => {
        if ((error as { retryable?: boolean }).retryable) return undefined
        throw error
      })
      if (!result) continue
      if (state.outbox.kind === 'delete') {
        const deletion = await deleteRemote(state.id, result.conflict ? result.revision : state.outbox.expectedRevision)
        if (deletion.deleted) {
          await setState({ id: state.id, status: 'deleted', revision: deletion.revision, updatedAt: deletion.updatedAt })
        } else {
          const outbox: Outbox = { kind: 'delete', expectedRevision: deletion.revision }
          await setState({ ...state, status: 'pending', revision: deletion.revision, outbox, updatedAt: deletion.updatedAt })
        }
      } else if (!result.conflict && !result.deleted && result.revision === state.outbox.expectedRevision + 1) {
        await setState({ id: state.id, status: 'synced', revision: result.revision, branchFrom: result.branch_from,
          fileManifests: state.outbox.snapshot?.files, updatedAt: result.updated_at })
      } else {
        const local = await workspace.getSession(state.id)
        const localCheckpoint = local ? await workspace.loadCheckpoint<NativeCheckPoint>(local.id) : undefined
        if (!local || !localCheckpoint || state.outbox.kind !== 'put' || !state.outbox.snapshot) {
          await setState({ ...state, status: 'conflict', revision: result.revision, remotePending: result, outbox: undefined })
          continue
        }
        if (!result.deleted && sameSnapshot(state.outbox.snapshot, result.snapshot)) {
          await setState({ id: state.id, status: 'synced', revision: result.revision, branchFrom: result.branch_from,
            fileManifests: result.snapshot?.files, updatedAt: result.updated_at })
          continue
        }
        const branch = await makeConflictBranch(state.id, localCheckpoint, state.outbox.snapshot, result)
        const branchState = await getState(branch.id)
        if (branchState?.outbox) {
          try {
            const branchResult = await put(branch.id, branchState.outbox)
            if (!branchResult.deleted) {
              await setState({ id: branch.id, status: 'synced', revision: branchResult.revision, branchFrom: state.id,
                fileManifests: state.outbox.snapshot?.files, updatedAt: branchResult.updated_at })
            }
          } catch { /* The branch outbox remains recoverable. */ }
        }
      }
    }
  }

  async function refresh(signal?: AbortSignal): Promise<NativeConversationRecord[]> {
    assertAccount()
    const legacyIDs = await workspace.legacySessionIds()
    await flushPending(legacyIDs)
    const remote: NativeConversationRecord[] = []
    let cursor: string | undefined
    do {
      signal?.throwIfAborted()
      const query = new URLSearchParams({ limit: '50' })
      if (cursor) query.set('cursor', cursor)
      const page = await request<{ items: NativeConversationRecord[]; next_cursor?: string }>(`${endpoint}?${query}`, { signal })
      for (const record of page.items) {
        validateRecord(record, false)
        if (legacyIDs.has(record.id)) continue
        remote.push(record)
        const localState = await getState(record.id)
        if (localState?.status === 'local_only' || localState?.status === 'conflict' ||
            (localState?.status === 'pending' && (!localState.remotePending || localState.outbox))) continue
        if (localState?.revision === record.revision && localState.status === 'synced') continue
        const incoming = record.snapshot || record.deleted ? record : await get(record.id, signal)
        if (incoming.deleted) {
          try { await applyRemote(incoming) }
          catch (error) {
            if (!(error instanceof NativeWorkspaceBusyError)) throw error
            await setState({ id: incoming.id, status: 'deleted', revision: incoming.revision, updatedAt: incoming.updated_at })
          }
          continue
        }
        const local = await workspace.getSession(incoming.id)
        if (!local) {
          await applyRemote(incoming)
          continue
        }
        if (localState?.status === 'deleted') continue
        if (localState?.status === 'synced' || localState?.remotePending) {
          const localData = await saveSnapshot(local.id).catch(error => {
              if (error instanceof NativeWorkspaceBusyError || error instanceof NativeConversationNotCommittedError) return undefined
              throw error
            })
          if (!localData) {
            await setState({ ...(localState ?? { id: local.id, status: 'pending' as const, revision: 0, updatedAt: new Date().toISOString() }),
              status: 'pending', remotePending: incoming, updatedAt: new Date().toISOString() })
            continue
          }
          if (!sameSnapshot(localData.snapshot, incoming.snapshot)) {
            await makeConflictBranch(local.id, localData.checkpoint, localData.snapshot, incoming)
            continue
          }
          // An equal cloud snapshot may omit the local execution transcript.
          // Only acknowledge its revision so the browser keeps the tool history.
          await setState({ id: incoming.id, status: 'synced', revision: incoming.revision, branchFrom: incoming.branch_from,
            fileManifests: incoming.snapshot?.files, updatedAt: incoming.updated_at })
          continue
        }
        const checkpoint = await workspace.loadCheckpoint<NativeCheckPoint>(incoming.id)
        if (checkpoint && !localState) {
          try {
            const files = (await workspace.listFiles(incoming.id)).map(file => ({ version_id: file.id, state: 'local_unavailable' as const, name: file.name, mime: file.mime }))
            const snapshot = projectNativeCheckpoint(checkpoint, local.title, files)
            await makeConflictBranch(local.id, checkpoint, snapshot, incoming)
          } catch (error) {
            if (!(error instanceof NativeConversationNotCommittedError)) throw error
            await applyRemote(incoming)
          }
        } else if (!localState) {
          await applyRemote(incoming)
        }
      }
      cursor = page.next_cursor
    } while (cursor)
    await flushPending()
    return remote
  }

  async function deleteConversation(id: string): Promise<NativeConversationSyncStatus> {
    assertAccount()
    const state = await getState(id)
    const current = await workspace.getSession(id)
    if (!current) return synchronizeDelete(id, state)
    let outcome: NativeConversationSyncStatus = 'deleted'
    await workspace.deleteSession(id, async lease => {
      if (options.beforeDelete) await options.beforeDelete(lease)
      outcome = await synchronizeDelete(id, state)
    })
    return outcome
  }

  async function synchronizeDelete(id: string, initial?: LocalSyncState): Promise<NativeConversationSyncStatus> {
    const state = initial ?? await getState(id)
    if (state?.status === 'local_only') {
      await setState({ ...state, status: 'deleted', outbox: undefined, updatedAt: new Date().toISOString() })
      return 'deleted'
    }
    const deletion = await deleteRemote(id, state?.revision ?? 0)
    if (deletion.deleted) {
      await setState({ id, status: 'deleted', revision: deletion.revision, updatedAt: deletion.updatedAt })
      return 'deleted'
    }
    const outbox: Outbox = { kind: 'delete', expectedRevision: deletion.revision }
    await setState({ id, status: 'pending', revision: deletion.revision, outbox, updatedAt: deletion.updatedAt })
    return 'pending'
  }

  async function deleteRemote(id: string, initialRevision: number): Promise<NativeDeleteResult> {
    let expectedRevision = initialRevision
    for (let attempt = 0; attempt < 3; attempt++) {
      try {
        const record = await remove(id, expectedRevision)
        return { deleted: true, revision: record.revision, updatedAt: record.updated_at }
      } catch (error) {
        const conflict = error as APIError
        if (conflict.status === 404) {
          return { deleted: true, revision: expectedRevision, updatedAt: new Date().toISOString() }
        }
        if (conflict.status === 409 && conflict.data) {
          validateRecord(conflict.data)
          if (conflict.data.deleted) {
            return { deleted: true, revision: conflict.data.revision, updatedAt: conflict.data.updated_at }
          }
          expectedRevision = conflict.data.revision
          continue
        }
        if (!isTransient(error)) throw error
        break
      }
    }
    return { deleted: false, revision: expectedRevision, updatedAt: new Date().toISOString() }
  }

  async function setLocalOnly(id: string, localOnly: boolean): Promise<void> {
    assertAccount()
    const current = await getState(id)
    if (current?.status === 'deleted') throw new Error('已删除的同步会话不能重新启用')
    await setState({
      id, status: localOnly ? 'local_only' : 'pending', revision: current?.revision ?? 0,
      branchFrom: current?.branchFrom, outbox: undefined, updatedAt: new Date().toISOString(),
    })
    if (!localOnly) await publish(id)
  }

  async function status(id: string): Promise<NativeConversationSyncStatus> {
    assertAccount()
    return (await getState(id))?.status ?? 'local_only'
  }

  function close(): void {
    databasePromise?.then(db => db.close()).catch(() => {})
    databasePromise = undefined
  }

  return { publish, get, refresh, delete: deleteConversation, setLocalOnly, status, flushPending, close }
}
