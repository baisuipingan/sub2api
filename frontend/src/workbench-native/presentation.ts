import type { AssistantMessage, Message, ToolCall, ToolResultMessage, UserMessage } from '@earendil-works/pi-ai'
import type { NativeAttachmentLabel, NativeCheckPoint } from './protocol'

export interface NativeActivitySource {
  title: string
  url: string
  snippet?: string
}

export interface NativeToolActivity {
  kind: 'tool'
  id: string
  batchId?: string
  label: string
  state: 'pending' | 'running' | 'done' | 'failed' | 'stopped'
  preview: string
  input?: string
  result?: string
  sources: NativeActivitySource[]
  durationMs?: number
  generatedVersionId?: string
  deliveredVersionIds?: string[]
}

export type NativeTurnItem =
  | { kind: 'assistant'; id: string; placement: 'commentary' | 'answer'; message: AssistantMessage }
  | { kind: 'steering'; id: string; message: UserMessage }
  | { kind: 'reasoning'; id: string; summary: string }
  | NativeToolActivity

export interface NativePresentedTurn {
  id: string
  runId?: string
  user: UserMessage
  attachments: NativeAttachmentLabel[]
  items: NativeTurnItem[]
  references: NativeActivitySource[]
  deliveryVersionIds?: string[]
  durationMs?: number
}

export interface NativePresentedCheckPoint extends NativeCheckPoint {
  turns: NativePresentedTurn[]
}

export function splitNativeTurn(turn: NativePresentedTurn) {
  type SegmentItem = Exclude<NativeTurnItem, { kind: 'steering' }>
  const segments = [{ id: turn.id, user: turn.user, items: [] as SegmentItem[] }]
  for (const item of turn.items) {
    if (item.kind === 'steering') segments.push({ id: item.id, user: item.message, items: [] })
    else segments[segments.length - 1]!.items.push(item)
  }
  return segments
}

export function nativeSegmentAnswer(items: readonly NativeTurnItem[]) {
  const answers = items.flatMap(item => item.kind === 'assistant' && item.placement === 'answer' &&
    item.message.stopReason !== 'aborted' && item.message.stopReason !== 'error' ? [item.message] : [])
  return {
    text: answers.flatMap(message => message.content.flatMap(part => part.type === 'text' ? [part.text] : [])).join('\n\n'),
    timestamp: answers.at(-1)?.timestamp,
  }
}

const toolLabels = new Map(Object.entries({
  list_workspace_files: '查看对话文件',
  read_text: '读取文本',
  write_text: '生成文本文件',
  deliver_files: '交付最终文件',
  web_search: '联网搜索',
  web_read: '读取网页',
  create_docx: '新建 Word 文档',
  read_docx: '读取 Word 文档',
  edit_docx: '修改 Word 文档',
  batch_edit_docx: '批量修改 Word 文档',
  create_xlsx: '新建 Excel 工作簿',
  read_xlsx: '读取 Excel 工作簿',
  edit_xlsx: '修改 Excel 工作簿',
  create_pptx: '新建 PPT',
  template_pptx: '套用 PPT 模板',
  read_pptx: '读取 PPT',
  edit_pptx: '修改 PPT',
}))

function object(value: unknown): Record<string, unknown> {
  if (value && typeof value === 'object' && !Array.isArray(value)) return value as Record<string, unknown>
  return {}
}

function truncated(value: string, max: number): string {
  if (value.length <= max) return value
  return value.slice(0, max - 1).replace(/[\uD800-\uDBFF]$/, '') + '…'
}

function line(value: unknown, max = 360): string {
  if (typeof value !== 'string') return ''
  // eslint-disable-next-line no-control-regex -- Strip control and bidirectional override characters from untrusted labels.
  const text = value.slice(0, max * 4).replace(/[\u0000-\u001f\u007f\u202a-\u202e\u2066-\u2069]+/g, ' ').replace(/\s+/g, ' ').trim()
  return truncated(text, max)
}

function source(value: unknown): NativeActivitySource | undefined {
  const { title, url, snippet } = object(value)
  if (typeof url !== 'string' || url.length > 2_048 || !/^https?:\/\//i.test(url.trim())) return
  try {
    const parsed = new URL(url)
    if (parsed.username || parsed.password) return
    return { title: line(title, 180) || parsed.hostname, url: parsed.href, snippet: line(snippet, 360) || undefined }
  } catch {
    return undefined
  }
}

export function activityReferences(items: readonly NativeTurnItem[]): NativeActivitySource[] {
  const references = new Map<string, NativeActivitySource>()
  for (const item of items) {
    if (item.kind !== 'tool') continue
    for (const entry of item.sources) {
      if (!references.has(entry.url) && references.size < 40) references.set(entry.url, entry)
    }
  }
  return [...references.values()]
}

function resultDetails(result?: Pick<ToolResultMessage, 'details' | 'content'>): Record<string, unknown> {
  if (result?.details && Object.keys(object(result.details)).length) return object(result.details)
  const text = result?.content.find(part => part.type === 'text')?.text
  if (!text || text.length > 24_000) return {}
  try { return object(JSON.parse(text)) } catch { return {} }
}

function toolInput(call: ToolCall, fileNames: ReadonlyMap<string, string>): string {
  const args = call.arguments
  if (call.name === 'web_search') return line(args.query)
  if (call.name === 'web_read') return source({ url: args.url })?.url ?? ''
  if (!toolLabels.has(call.name)) return ''
  const file = typeof args.version_id === 'string' ? line(fileNames.get(args.version_id), 100) : ''
  const name = line(args.name, 100)
  const target = [line(args.sheet, 80), line(args.range, 50)].filter(Boolean).join(' ')
  return [file, name === file ? '' : name, target || line(args.title, 100)].filter(Boolean).join(' · ')
}

function toolResult(name: string, details: Record<string, unknown>, input: string): { text: string; sources: NativeActivitySource[] } {
  if (name === 'web_search') {
    if (!Array.isArray(details.results)) return { text: '', sources: [] }
    const results = details.results
    const sources = [...new Map(results.slice(0, 5).flatMap(value => {
      const entry = source(value)
      return entry ? [[entry.url, entry] as const] : []
    })).values()]
    return { text: sources.length ? sources.map(entry => entry.title).join(' · ') : '暂无可显示的搜索结果', sources }
  }
  if (name === 'web_read') {
    const page = line(details.text) ? source({ url: details.url || input, title: details.title, snippet: details.text }) : undefined
    return { text: line(details.text, 480), sources: page ? [page] : [] }
  }
  if (name === 'list_workspace_files' || name === 'deliver_files') {
    if (!Array.isArray(details.files)) return { text: '', sources: [] }
    const files = details.files
    const names = files.slice(0, 6).map(file => line(object(file).name, 100)).filter(Boolean)
    return { text: names.length ? `${files.length} 个文件 · ${names.join(' · ')}` : '暂无对话文件', sources: [] }
  }
  if (!toolLabels.has(name)) return { text: '', sources: [] }
  const resultName = line(details.name, 100)
  const sheet = line(details.sheet, 80)
  const range = line(details.range, 50)
  const readLength = name === 'read_text' && typeof details.text === 'string' ? `读取 ${details.text.length} 个字符` : ''
  const partial = details.status === 'partial' ? '部分完成' : ''
  return { text: [resultName, [sheet, range].filter(Boolean).join(' '), readLength, partial].filter(Boolean).join(' · '), sources: [] }
}

export function projectToolActivity(
  id: string, call: ToolCall, fileNames: ReadonlyMap<string, string>,
  state: NativeToolActivity['state'], result?: Pick<ToolResultMessage, 'details' | 'content' | 'durationMs'>,
  batchId?: string,
): NativeToolActivity {
  const input = toolInput(call, fileNames)
  const details = state === 'done' ? resultDetails(result) : {}
  const { text, sources } = toolResult(call.name, details, input)
  const preview = call.name === 'web_search' ? [input, sources.slice(0, 2).map(entry => entry.title).join('、')].filter(Boolean).join(' · ')
    : call.name === 'web_read' ? input || text : text || input
  const generatedVersionId = state === 'done' && toolLabels.has(call.name) &&
    /^(?:write|create|edit|template|batch)_/.test(call.name) && typeof details.version_id === 'string' &&
    /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(details.version_id)
    ? details.version_id : undefined
  const durationMs = result?.durationMs
  const deliveredVersionIds = call.name === 'deliver_files' && Array.isArray(details.delivered_version_ids)
    ? details.delivered_version_ids.filter((id): id is string => typeof id === 'string').slice(0, 16) : undefined
  return {
    kind: 'tool', id, batchId, label: toolLabels.get(call.name) ?? '处理工作区任务',
    state, preview: line(preview, 135), input: input || undefined, result: text || undefined, sources, generatedVersionId,
    ...(deliveredVersionIds?.length ? { deliveredVersionIds } : {}),
    ...(typeof durationMs === 'number' && Number.isFinite(durationMs) && durationMs >= 0 ? { durationMs } : {}),
  }
}

export function toolActivityID(messageIndex: number, partIndex: number): string {
  return `tool-${messageIndex}-${partIndex}`
}

export function toolBatchID(messageIndex: number): string {
  return `tool-batch-${messageIndex}`
}

function providerReasoningSummary(signature: string | undefined): string {
  // The parser's generic thinking field may contain raw reasoning. Only the
  // completed Responses item's explicitly typed summary is safe to present.
  if (!signature || signature.length > 512 * 1024) return ''
  try {
    const item = object(JSON.parse(signature))
    if (item.type !== 'reasoning' || !Array.isArray(item.summary)) return ''
    const paragraphs = item.summary.slice(0, 8).flatMap(value => {
      const part = object(value)
      return part.type === 'summary_text' && typeof part.text === 'string' ? [part.text.slice(0, 2_400)] : []
    })
    return truncated(paragraphs.join('\n\n').trim(), 2_400)
  } catch {
    return ''
  }
}

function textUser(message: UserMessage): UserMessage {
  return {
    role: 'user',
    content: typeof message.content === 'string' ? message.content : message.content.map(part => part.type === 'text' ? part.text : '').join(''),
    timestamp: message.timestamp,
  }
}

function textAssistant(message: AssistantMessage, text: string): AssistantMessage {
  const { api, provider, model, usage, stopReason, timestamp, durationMs } = message
  return { role: 'assistant', content: [{ type: 'text', text }], api, provider, model, usage, stopReason, timestamp, durationMs }
}

function assistantPlacement(message: AssistantMessage, signature?: string): 'commentary' | 'answer' {
  if (message.api === 'openai-responses' && signature?.startsWith('{') && signature.length <= 4_096) {
    try {
      const { v, id, phase } = object(JSON.parse(signature))
      if (v === 1 && typeof id === 'string') {
        if (phase === 'commentary') return 'commentary'
        if (phase === 'final_answer') return 'answer'
      }
    } catch { /* Older responses may carry a plain item ID. */ }
  }
  return message.stopReason === 'toolUse' ? 'commentary' : 'answer'
}

function elapsed(startedAt: number, endedAt: number): number | undefined {
  if (Number.isFinite(startedAt) && startedAt > 0 && Number.isFinite(endedAt) && endedAt >= startedAt) return endedAt - startedAt
}

export function projectCheckpoint(checkpoint: NativeCheckPoint, files: readonly { id: string; name: string }[] = []): NativePresentedCheckPoint {
  const fileNames = new Map(files.map(file => [file.id, file.name]))
  const turns: NativePresentedTurn[] = []
  const messages: Message[] = []
  let current: NativePresentedTurn | undefined
  let calls = new Map<string, { call: ToolCall; index: number; batchId: string }>()
  let endedAt = 0
  let completedAt: number | undefined
  let steeringIndexes: Set<number> | undefined

  function finishTurn(active = false) {
    if (!current) return
    if (!active) {
      for (const item of current.items) {
        if (item.kind === 'tool' && item.state === 'pending') item.state = 'stopped'
      }
    }
    current.references = activityReferences(current.items)
    current.durationMs = elapsed(current.user.timestamp, completedAt ?? endedAt)
  }

  checkpoint.messages.forEach((message, messageIndex) => {
    if (message.role === 'user') {
      const metadata = checkpoint.turnsByMessage?.[messageIndex]
      const user = textUser(message)
      messages.push(user)
      // Cloud snapshots have no run IDs. An untagged follow-up is only
      // inferred to be steering within an older local run.
      if (current && !metadata?.runId && (steeringIndexes?.has(messageIndex) || current.runId)) {
        current.items.push({ kind: 'steering', id: `steering-${messageIndex}`, message: user })
        completedAt ??= metadata?.completedAt
        return
      }
      finishTurn()
      current = { id: `turn-${messageIndex}`, runId: metadata?.runId, user,
        attachments: metadata?.attachments ?? [], items: [], references: [],
        ...(metadata?.deliveryVersionIds ? { deliveryVersionIds: metadata.deliveryVersionIds } : {}) }
      turns.push(current)
      calls = new Map()
      endedAt = 0
      completedAt = metadata?.completedAt
      steeringIndexes = metadata?.steeringMessageIndexes ? new Set(metadata.steeringMessageIndexes) : undefined
    } else if (message.role === 'assistant') {
      const text = message.content.map(part => part.type === 'text' ? part.text : '').join('')
      if (text) messages.push(textAssistant(message, text))
      if (!current) return
      calls = new Map()
      if (typeof message.durationMs === 'number' && Number.isFinite(message.durationMs) && message.durationMs >= 0 &&
          message.stopReason !== 'toolUse') endedAt = message.timestamp + message.durationMs
      const items = current.items
      message.content.forEach((part, partIndex) => {
        const id = `message-${messageIndex}-${partIndex}`
        if (part.type === 'text' && part.text.trim()) {
          items.push({ kind: 'assistant', id, placement: assistantPlacement(message, part.textSignature), message: textAssistant(message, part.text) })
        } else if (part.type === 'thinking' && !part.redacted && message.api === 'openai-responses') {
          const summary = providerReasoningSummary(part.thinkingSignature)
          if (summary) items.push({ kind: 'reasoning', id, summary })
        } else if (part.type === 'toolCall') {
          const batchId = toolBatchID(messageIndex)
          calls.set(part.id, { call: part, index: items.length, batchId })
          items.push(projectToolActivity(toolActivityID(messageIndex, partIndex), part, fileNames,
            checkpoint.status === 'running' ? 'pending' : 'stopped', undefined, batchId))
        }
      })
    } else if (message.role === 'toolResult' && current) {
      const slot = calls.get(message.toolCallId)
      if (!slot) return
      const previous = current.items[slot.index]!
      const state = message.isError ? (checkpoint.status === 'stopped' && message.content.some(part =>
        part.type === 'text' && part.text === 'Operation aborted') ? 'stopped' : 'failed') : 'done'
      current.items[slot.index] = projectToolActivity(previous.id, slot.call, fileNames, state, message, slot.batchId)
      endedAt = Math.max(endedAt, message.timestamp)
    }
  })
  finishTurn(checkpoint.status === 'running')
  if (checkpoint.status === 'running' || checkpoint.status === 'interrupted') {
    const latest = turns[turns.length - 1]
    if (latest) delete latest.durationMs
  }

  const { version, runId, status, policy, modelCalls, toolCalls, error } = checkpoint
  return { version, runId, status, policy, modelCalls, toolCalls, error, messages, turns }
}

export function restoreReplacedTurn(checkpoint: NativeCheckPoint): NativeCheckPoint | undefined {
  const turn = checkpoint.replacedTurn
  if (!turn) return
  const earlier = checkpoint.messages.slice(0, turn.messageIndex)
  const turnsByMessage = Object.fromEntries(Object.entries(checkpoint.turnsByMessage ?? {})
    .filter(([index]) => Number(index) < turn.messageIndex))
  turnsByMessage[turn.messageIndex] = turn.metadata
  return {
    ...checkpoint,
    pending: undefined, error: undefined, replacedTurn: undefined, status: 'completed',
    runId: turn.runId, policy: turn.policy, messages: [...earlier, ...turn.messages], turnsByMessage,
    modelCalls: turn.modelCalls, toolCalls: turn.toolCalls, activeFileIds: turn.activeFileIds,
    context: turn.context, contextNeedsRebase: turn.contextNeedsRebase,
  }
}
