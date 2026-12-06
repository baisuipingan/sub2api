import type { AssistantMessage, Message } from '@earendil-works/pi-ai'
import { activityReferences, nativeSegmentAnswer, projectCheckpoint, splitNativeTurn, type NativeToolActivity } from '../presentation'
import type { NativeCheckPoint, NativeRunJournal } from '../protocol'
import type { NativeWorkspaceGoal } from './goal'
import type { NativeCompletedTurn, NativeFileVersion } from './types'

export interface NativeSyncedMessage {
  id: string
  turn_id: string
  role: 'user' | 'assistant'
  text: string
  model?: string
  created_at: string
}

export interface NativeConversationFile {
  version_id: string
  state: 'pending' | 'synced' | 'local_unavailable' | 'revoked'
  resource_id?: string
  cloud_version_id?: string
  parent_version_id?: string
  parent_local_version_id?: string
  name: string
  mime: string
  bytes?: number
  sha256?: string
  source?: NativeFileVersion['source']
}

export type NativeSyncedFile = NativeConversationFile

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
  head_turn_id?: string
  context_version?: string
  sync_version?: number
  branch_from?: string
  archived?: boolean
  archive_revision?: number
  pinned?: boolean
  pin_revision?: number
  pinned_at?: string
  deleted: boolean
  created_at: string
  updated_at: string
}

export type NativeSyncedTool = {
  id: string
  batch_id?: string
  name: string
  tool_name?: string
  state: NativeToolActivity['state']
  preview?: string
  title?: string
  input_summary?: string
  parameters_summary?: string
  result_summary?: string
  duration_ms?: number
  sources?: { title: string; url?: string; snippet?: string }[]
  after_message_id?: string
  generated_version_id?: string
  delivered_version_ids?: string[]
}

export interface NativeSyncedPlanItem {
  description: string
  status: 'pending' | 'in_progress' | 'completed'
}

export interface NativeConversationTurn {
  id: string
  parent_turn_id?: string
  replace_turn_id?: string
  context_version?: string
  status: 'completed' | 'partial' | 'stopped' | 'failed'
  messages: NativeSyncedMessage[]
  context?: unknown
  citations?: { title: string; url?: string }[]
  files?: NativeConversationFile[]
  tools?: NativeSyncedTool[]
  model_operation_ids?: string[]
  remote_operation_ids?: string[]
  attachment_version_ids?: string[]
  output_version_ids?: string[]
  duration_ms?: number
  policy?: { model: string; reasoning: string; web_search: boolean }
  plan?: NativeSyncedPlanItem[]
  error_summary?: string
}

export type NativeConversationChange =
  | { revision: number; kind: 'turn'; turn: NativeConversationTurn }
  | { revision: number; kind: 'rename'; title: string }
  | { revision: number; kind: 'files'; files: NativeConversationFile[]; turn_id: string }

export interface NativeConversationPage {
  conversation: NativeConversationRecord
  changes: NativeConversationChange[]
  next_after_revision?: number
  previous_before_revision?: number
  legacy_snapshot?: NativeSyncedConversation
}

export interface NativeConversationMutationResult {
  conversation: NativeConversationRecord
  revision: number
  turn_id?: string
  branched?: boolean
  files?: NativeConversationFile[]
}

export interface NativeConversationBase {
  revision: number
  head?: string
  contextVersion?: string
  parent?: string
}

export interface NativeStoredConversation {
  sessionId: string
  remote?: NativeConversationRecord
  revision: number
  oldestBefore?: number
  legacy?: NativeSyncedConversation
  localHead?: NativeConversationBase
  deleted?: boolean
  movedTo?: string
  legacyCopyId?: string
  runJournal?: NativeRunJournal
  goal?: NativeWorkspaceGoal
}

type CommonMutation = {
  sessionId: string
  operationId: string
  sequence: number
  blockedReason?: string
}

export type NativeConversationMutation =
  | CommonMutation & { kind: 'turn'; baseRevision: number; baseHead?: string; baseContextVersion?: string; title: string; turn: NativeConversationTurn }
  | CommonMutation & { kind: 'rename'; title: string; baseRevision?: number }
  | CommonMutation & { kind: 'delete'; baseRevision: number; keepFiles?: boolean }
  | CommonMutation & { kind: 'legacy'; snapshot: NativeSyncedConversation; baseRevision: number }

export type NativeStoredChange = NativeConversationChange & { sessionId: string }

export const publishableStates = new Set<NativeCheckPoint['status']>(['completed', 'partial', 'stopped', 'failed'])

export function visibleText(message: Message): string | undefined {
  if (message.role === 'user') {
    if (typeof message.content === 'string') return message.content
    return message.content.filter(part => part.type === 'text').map(part => part.text).join('')
  }
  if (message.role === 'assistant' && (message.stopReason === 'stop' || message.stopReason === 'length')) {
    return message.content.filter(part => part.type === 'text').map(part => part.text).join('')
  }
}

function timestamp(time: number) {
  return new Date(Number.isFinite(time) && time > 0 && time < 8.64e15 ? time : Date.now()).toISOString()
}

export function conversationTitle(value: string) {
  return Array.from(value.split('\0').join('').trim()).slice(0, 200).join('') || '新对话'
}

function limitedText(text: string, limit: number) {
  const safe = text.split('\0').join('')
  const encoded = new TextEncoder().encode(safe)
  return encoded.length <= limit ? safe : new TextDecoder().decode(encoded.slice(0, limit - 4)).replace(/\uFFFD$/, '') + '…'
}

function citations(items: { title: string; url?: string; snippet?: string }[], withSnippets = false) {
  return items.slice(0, 20).map(item => ({
    title: limitedText(item.title, 500),
    url: item.url && new TextEncoder().encode(item.url).length <= 2048 ? item.url : undefined,
    ...(withSnippets && item.snippet ? { snippet: limitedText(item.snippet, 1440) } : {}),
  }))
}

function operationIds(ids: string[] | undefined) {
  // 对齐后端 validNativeOperationIDs 上限 128，超限时优先保留最近产生的操作 ID
  return [...new Set(ids)].filter(id => /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(id)).slice(-128)
}

export function nativeJSONBytes(value: unknown) {
  return new TextEncoder().encode(JSON.stringify(value).replace(/[<>&\u2028\u2029]/g,
    character => `\\u${character.charCodeAt(0).toString(16).padStart(4, '0')}`)).length
}

export function legacyTextTurn(messages: NativeSyncedMessage[], id: string, parent?: string): NativeConversationTurn {
  return {
    id, parent_turn_id: parent, status: 'completed', context_version: 'native-v1',
    messages: messages.map((item, index) => ({ ...item, id: `${id}:${index}`, turn_id: id, text: limitedText(item.text, 128 * 1024) })),
  }
}

function boundConversationTurn(turn: NativeConversationTurn): NativeConversationTurn {
  const maxVisibleBytes = 256 * 1024
  const { context, ...visible } = turn
  if (context && nativeJSONBytes(context) > 192 * 1024) {
    turn.context = typeof context === 'object' && 'context' in context ? { v: 1, context: context.context } : undefined
  }
  if (nativeJSONBytes(visible) <= maxVisibleBytes) return turn
  const withoutSnippets = { ...visible, tools: visible.tools?.map(tool => ({
    ...tool, sources: tool.sources?.map(source => ({ title: source.title, url: source.url })),
  })) }
  if (nativeJSONBytes(withoutSnippets) <= maxVisibleBytes) return { ...withoutSnippets, context: turn.context }
  const withoutToolDetails = { ...withoutSnippets, tools: withoutSnippets.tools?.map(tool => ({
    ...tool, input_summary: undefined, parameters_summary: undefined, result_summary: undefined,
  })) }
  if (nativeJSONBytes(withoutToolDetails) <= maxVisibleBytes) return { ...withoutToolDetails, context: turn.context }
  const limited = { ...withoutToolDetails, tools: withoutToolDetails.tools?.map(tool => ({ ...tool, sources: undefined })) }
  if (nativeJSONBytes(limited) <= maxVisibleBytes) return { ...limited, context: turn.context }
  const messages = limited.messages.map(message => ({ ...message, text: '' }))
  let remaining = maxVisibleBytes - nativeJSONBytes({ ...limited, messages })
  for (const [index, message] of limited.messages.entries()) {
    if (remaining <= 16) break
    let limit = Math.min(remaining, 64 * 1024)
    let text = limitedText(message.text, limit)
    let bytes = nativeJSONBytes(text) - 2
    // Quotation and control characters take more bytes once serialized.
    while (bytes > remaining) {
      limit = Math.min(limit - 1, Math.floor(limit * remaining / bytes))
      text = limitedText(message.text, limit)
      bytes = nativeJSONBytes(text) - 2
    }
    messages[index]!.text = text
    remaining -= bytes
  }
  return { ...limited, messages, context: turn.context }
}

export function completedConversationTurn(
  checkpoint: NativeCheckPoint,
  completed: NativeCompletedTurn,
  files: NativeConversationFile[],
  base: NativeConversationBase,
): NativeConversationTurn | undefined {
  if (!publishableStates.has(checkpoint.status) || checkpoint.pending) return
  const { promptIndex, replaceRunId } = completed
  const metadata = checkpoint.turnsByMessage?.[promptIndex]
  const id = checkpoint.runId
  // Only a regeneration of the current cloud turn changes its parent. Older
  // local-only history has no server-side turn to supersede.
  const replace = replaceRunId && base.head === replaceRunId ? replaceRunId : undefined
  const section = {
    ...checkpoint, messages: checkpoint.messages.slice(promptIndex),
    turnsByMessage: metadata ? { 0: { ...metadata,
      steeringMessageIndexes: metadata.steeringMessageIndexes?.map(index => index - promptIndex) } } : undefined,
  }
  const projected = projectCheckpoint(section, files.map(file => ({ id: file.version_id, name: file.name }))).turns[0]
  if (!projected) return
  const messages: NativeSyncedMessage[] = []
  const add = (role: NativeSyncedMessage['role'], text: string, time: number, model?: string) => {
    const message = {
      id: `${id}:${messages.length}`, turn_id: id, role, text: limitedText(text, role === 'assistant' ? 112 * 1024 : 40 * 1024),
      created_at: timestamp(time), ...(model ? { model } : {}),
    }
    messages.push(message)
    return message.id
  }
  const outputVersionIds = files.filter(file => completed.deliveryVersionIds?.includes(file.version_id)).map(file => file.version_id)
  const outputs = new Set(outputVersionIds)
  const privateActivity = new Set(completed.privateToolActivityIds)
  const tools: NativeSyncedTool[] = []
  const segments = splitNativeTurn(projected)
  for (const segment of segments) {
    const anchor = add('user', visibleText(segment.user) || '', segment.user.timestamp)
    const answer = nativeSegmentAnswer(segment.items)
    if (answer.text.trim()) add('assistant', answer.text, answer.timestamp ?? segment.user.timestamp, checkpoint.policy.model.id)
    let previousBatch: string | undefined
    let batchBlock = 0
    for (const item of segment.items) {
      if (item.kind !== 'tool') {
        if (item.kind === 'reasoning' || item.placement === 'commentary') batchBlock++
        continue
      }
      if (previousBatch !== item.batchId) {
        previousBatch = item.batchId
        batchBlock = 0
      }
      const privateTool = privateActivity.has(item.id)
      const delivered = outputVersionIds.filter(id => item.deliveredVersionIds?.includes(id)).slice(0, 16)
      const generated = [item.generatedVersionId, ...(item.generatedVersionIds ?? [])]
        .find((id): id is string => !!id && outputs.has(id))
      const parameters = item.parameters
      tools.push({
        id: item.id, batch_id: item.batchId && (batchBlock ? `${item.batchId}:${batchBlock}` : item.batchId),
        name: item.label, state: item.state, title: item.label,
        tool_name: item.toolName && /^[A-Za-z0-9_-]{1,64}$/.test(item.toolName) ? item.toolName : undefined,
        preview: privateTool ? undefined : item.preview || undefined,
        ...(privateTool ? {} : {
          input_summary: item.input ? limitedText(item.input, 1536) : undefined,
          parameters_summary: parameters && limitedText(parameters, 1536) === parameters ? parameters : undefined,
          result_summary: item.result ? limitedText(item.result, 1536) : undefined,
          sources: citations(item.sources, true),
        }),
        duration_ms: item.durationMs === undefined ? undefined : Math.min(86_400_000, Math.round(item.durationMs)),
        ...(segments.length > 1 ? { after_message_id: anchor } : {}),
        generated_version_id: generated,
        delivered_version_ids: delivered.length ? delivered : undefined,
      })
    }
  }
  // Keep the opening request and as many complete recent exchanges as fit.
  if (messages.length > 64) {
    const cutoff = messages.findIndex((message, index) => index >= messages.length - 63 && message.role === 'user')
    messages.splice(1, (cutoff < 0 ? messages.length - 1 : cutoff) - 1)
    const retained = new Set(messages.map(message => message.id))
    // Keep tools with the user message they describe when long turns are trimmed.
    for (let index = tools.length - 1; index >= 0; index--) {
      const anchor = tools[index]?.after_message_id
      if (anchor && !retained.has(anchor)) tools.splice(index, 1)
    }
  }
  // 与后端 validNativeTurn 的 len(turn.Tools) <= 128 对齐：超限时按优先级保留（交付步骤 > 失败步骤 > 最近步骤），且维持原有时间顺序
  if (tools.length > 128) {
    const selected = new Set<number>()
    const isDelivery = (tool: NativeSyncedTool) => Boolean(tool.delivered_version_ids?.length || tool.generated_version_id)
    for (let index = 0; index < tools.length && selected.size < 128; index++) {
      if (isDelivery(tools[index]!)) selected.add(index)
    }
    for (let index = tools.length - 1; index >= 0 && selected.size < 128; index--) {
      if (!selected.has(index) && tools[index]!.state === 'failed') selected.add(index)
    }
    for (let index = tools.length - 1; index >= 0 && selected.size < 128; index--) {
      selected.add(index)
    }
    tools.splice(0, tools.length, ...tools.filter((_, index) => selected.has(index)))
  }
  const attachmentIds = new Set(projected.attachments.map(file => file.versionId))
  const boundary = checkpoint.context?.unsignedBefore
  const replayVersion = boundary ? `native-v1:${boundary.turnId}:${boundary.offset}` : base.contextVersion || 'native-v1'
  return boundConversationTurn({
    id, status: checkpoint.status as NativeConversationTurn['status'], messages, context: completed.replay,
    parent_turn_id: replace ? base.parent : base.head, replace_turn_id: replace,
    context_version: replayVersion,
    citations: citations(activityReferences(projected.items.filter(item => !privateActivity.has(item.id)))), tools, files,
    model_operation_ids: operationIds(completed.modelOperationIds),
    remote_operation_ids: operationIds(completed.remoteOperationIds),
    attachment_version_ids: files.filter(file => attachmentIds.has(file.version_id)).map(file => file.version_id),
    output_version_ids: outputVersionIds,
    duration_ms: projected.durationMs === undefined ? undefined : Math.min(86_400_000, Math.round(projected.durationMs)),
    plan: checkpoint.turnsByMessage?.[completed.promptIndex]?.plannedItems?.slice(0, 16).map(item => ({
      description: limitedText(item.description, 350), status: item.status,
    })),
    error_summary: checkpoint.error && (checkpoint.status === 'failed' || checkpoint.status === 'partial')
      ? limitedText(checkpoint.error, 400)
      : undefined,
    policy: { model: checkpoint.policy.model.id, reasoning: checkpoint.policy.reasoning, web_search: checkpoint.policy.webSearch },
  })
}

export function syntheticAssistant(message: NativeSyncedMessage, model: string): AssistantMessage {
  return {
    role: 'assistant', content: [{ type: 'text', text: message.text }],
    api: 'openai-responses', provider: 'openai', model: message.model || model,
    usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0,
      cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
    stopReason: 'stop', timestamp: Date.parse(message.created_at),
  }
}
