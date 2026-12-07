import type { AssistantMessage, Message, ToolCall, ToolResultMessage, UserMessage } from '@earendil-works/pi-ai'
import type { NativeAttachmentLabel, NativeCheckPoint, NativeLoadedSkill, NativePlanItem } from './protocol'
import type { NativeDelegatedRun } from './readonlyDelegation'
import { isNativeMCPTool } from './extensions/definitions'
import { parseStructuredAnswer, structuredAnswerFromText, structuredAnswerMarkdown, structuredOutputToolName } from './extensions/pi/structuredOutput'
import type { StructuredAnswer } from './extensions/pi/api'
import { workspaceReadErrorCode, workspaceReadErrorLabels } from './workspaceReadErrors'

export interface NativeActivitySource {
  title: string
  url: string
  snippet?: string
}

export interface NativePatchFileChange {
  name: string
  status: 'added' | 'updated' | 'moved' | 'deleted'
  previousName?: string
  beforeId?: string
  afterId?: string
}

export interface NativeToolActivity {
  kind: 'tool'
  id: string
  batchId?: string
  label: string
  toolName?: string
  parameters?: string
  state: 'pending' | 'running' | 'done' | 'failed' | 'stopped'
  preview: string
  input?: string
  result?: string
  sources: NativeActivitySource[]
  durationMs?: number
  preparationMs?: number
  generatedVersionId?: string
  generatedVersionIds?: string[]
  deliveredVersionIds?: string[]
  fileChanges?: NativePatchFileChange[]
  codeModeCalls?: Array<{ name: string; state: 'done' | 'failed' | 'stopped'; durationMs?: number; target?: string; reason?: string }>
  childRuns?: NativeDelegatedRun[]
  structuredAnswer?: StructuredAnswer
  structuredAt?: number
}

export type NativeTurnItem =
  | { kind: 'assistant'; id: string; placement: 'commentary' | 'answer'; message: AssistantMessage }
  | { kind: 'steering'; id: string; message: UserMessage }
  | { kind: 'reasoning'; id: string; summary: string }
  | NativeToolActivity

export interface NativePresentedTurn {
  id: string
  runId?: string
  publicActivityOnly?: true
  user: UserMessage
  attachments: NativeAttachmentLabel[]
  items: NativeTurnItem[]
  references: NativeActivitySource[]
  deliveryVersionIds?: string[]
  durationMs?: number
  plan?: NativePlanItem[]
  loadedSkills?: NativeLoadedSkill[]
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
  const finalItem = items.at(-1)
  if (!answers.length && finalItem?.kind === 'tool' && finalItem.structuredAnswer) {
    return { text: structuredAnswerMarkdown(finalItem.structuredAnswer), timestamp: finalItem.structuredAt }
  }
  return {
    text: answers.flatMap(message => message.content.flatMap(part => part.type === 'text' ? [part.text] : [])).join('\n\n'),
    timestamp: answers.at(-1)?.timestamp,
  }
}

const toolLabels = new Map(Object.entries({
  list_workspace_files: '查看对话文件',
  search_text: '搜索文件内容',
  read_text: '读取文本',
  write_text: '生成文本文件',
  apply_patch: '应用文件补丁',
  deliver_files: '交付最终文件',
  web_search: '联网搜索',
  web_read: '读取网页',
  generate_image: '生成图像',
  update_plan: '更新计划',
  report_goal: '记录目标进展',
  pi_todo: '更新对话待办',
  [structuredOutputToolName]: '交付结构化答复',
  execute_code: '运行 JavaScript',
  delegate_readonly: '委派只读分析',
  merge_child_patch: '合并子任务补丁',
  validate_web_project: '验证网页项目',
  test_html_interaction: '运行网页交互测试',
  build_web_project: '构建网页项目',
  list_local_files: '列出本机目录',
  read_local_text: '读取本机文本',
  search_local_text: '搜索本机文本',
  read_local_guidance: '读取本机项目约定',
  apply_local_patch: '保存到本机文件',
  load_skill: '加载技能',
  project_guidance: '读取项目约定',
  parallel_read_files: '并行核对文件',
  list_connected_resources: '查看已授权资源',
  read_connected_resource: '读取已授权资源',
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

function toolInput(call: ToolCall, fileNames: ReadonlyMap<string, string>, details: Record<string, unknown>): string {
  const args = call.arguments
  if (call.name === 'web_search') return line(args.query)
  if (call.name === 'web_read') return source({ url: args.url })?.url ?? ''
  if (call.name === 'generate_image') {
    const mode = Array.isArray(args.reference_version_ids) && args.reference_version_ids.length ? '改图' : ''
    const model = line(args.model, 48)
    const prompt = line(args.prompt, 180)
    return [mode, model, prompt].filter(Boolean).join(' · ')
  }
  if (call.name === 'list_local_files' || call.name === 'read_local_text' || call.name === 'search_local_text' ||
      call.name === 'read_local_guidance' || call.name === 'apply_local_patch') return line(args.path, 180)
  if (!toolLabels.has(call.name)) return ''
  const file = typeof args.version_id === 'string' ? line(fileNames.get(args.version_id) ?? details.name, 100) : ''
  const name = line(args.name, 100)
  if (call.name === 'parallel_read_files' && Array.isArray(args.files)) {
    const names = args.files.slice(0, 4).map(value => {
      const id = object(value).version_id
      return typeof id === 'string' ? line(fileNames.get(id), 100) : ''
    }).filter(Boolean)
    return [`${args.files.length} 段`, ...names].join(' · ')
  }
  if (call.name === 'search_text') return [file, line(args.query, 180)].filter(Boolean).join(' · ')
  if (call.name === 'apply_patch') return typeof args.patch === 'string' ? `补丁 ${args.patch.length} 个字符` : ''
  if (call.name === 'read_text') {
    const start = lineNumber(details.start_line) ?? lineNumber(args.start_line)
    const end = lineNumber(details.end_line) ?? lineNumber(args.end_line)
    if (start) return [file, end && end > start ? `第 ${start}–${end} 行` : `第 ${start} 行`].filter(Boolean).join(' · ')
    const offset = readOffset(args.offset)
    const length = typeof details.text === 'string' ? details.text.length : 0
    const range = offset === undefined ? '' : length > 0 ? `字符 ${offset + 1}–${offset + length}` : `偏移 ${offset}`
    return [file, range].filter(Boolean).join(' · ')
  }
  const target = [line(args.sheet, 80), line(args.range, 50)].filter(Boolean).join(' ')
  return [file, name === file ? '' : name, target || line(args.title, 100)].filter(Boolean).join(' · ')
}

function lineNumber(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isSafeInteger(value) && value > 0 ? value : undefined
}

function readOffset(value: unknown): number | undefined {
  if (value === undefined) return 0
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 ? value : undefined
}

function toolParameters(call: ToolCall): string | undefined {
  const args = call.arguments
  const summary: Record<string, string | number | boolean> = {}
  for (const key of ['name', 'title', 'sheet', 'range', 'scope']) {
    const value = line(args[key], 80)
    if (value) summary[key] = value
  }
  if ((call.name === 'web_search' || call.name === 'search_text') && typeof args.query === 'string') summary.query = line(args.query, 180)
  if (call.name === 'generate_image') {
    if (typeof args.prompt === 'string') summary.prompt = line(args.prompt, 180)
    if (typeof args.model === 'string') summary.model = line(args.model, 64)
    if (typeof args.size === 'string') summary.size = line(args.size, 32)
    if (typeof args.quality === 'string') summary.quality = line(args.quality, 24)
    if (typeof args.transparent_background === 'boolean') summary.transparent_background = args.transparent_background
  }
  if (call.name === 'web_read') {
    const url = source({ url: args.url })?.url
    if (url) {
      const parsed = new URL(url)
      summary.url = line(parsed.origin + parsed.pathname, 200) + (parsed.search || parsed.hash ? ' [省略查询参数与片段]' : '')
    }
  }
  if (typeof args.version_id === 'string') summary.version_id = '[会话文件版本]'
  for (const key of ['start_line', 'end_line', 'context_lines', 'max_matches']) {
    const value = args[key]
    if (typeof value === 'number' && Number.isSafeInteger(value) && value >= 0) summary[key] = value
  }
  const offset = readOffset(args.offset)
  if (offset !== undefined && (args.offset !== undefined || call.name === 'read_text' && args.start_line === undefined)) summary.offset = offset
  if (typeof args.data_only === 'boolean') summary.data_only = args.data_only
  if (typeof args.case_sensitive === 'boolean') summary.case_sensitive = args.case_sensitive
  if (typeof args.keep_template_slides === 'boolean') summary.keep_template_slides = args.keep_template_slides
  if (call.name === 'write_text' && typeof args.text === 'string') summary.text = `[省略正文 · ${args.text.length} 个字符]`
  if (call.name === 'execute_code' && typeof args.code === 'string') summary.code = `[脚本 · ${args.code.length} 个字符]`
  if (call.name === 'delegate_readonly' && Array.isArray(args.tasks)) summary.tasks = `[${args.tasks.length} 个分析任务]`
  if ((call.name === 'apply_patch' || call.name === 'apply_local_patch') && typeof args.patch === 'string') {
    summary.patch = `[省略补丁内容 · ${args.patch.length} 个字符]`
  }
  for (const key of ['version_ids', 'files', 'paragraphs', 'edits', 'sheets', 'cells', 'ranges', 'slides', 'replacements', 'replace_images', 'remove_slides', 'add_slides']) {
    const items = args[key]
    if (Array.isArray(items)) summary[key] = `[${items.length} 项]`
  }
  if (!Object.keys(summary).length) return
  const serialized = JSON.stringify(summary, null, 2)
  if (new TextEncoder().encode(serialized).length <= 1536) return serialized
  return JSON.stringify({ summary: '参数较长，请查看本次操作摘要' }, null, 2)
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
  if (name === 'execute_code' && Array.isArray(details.sources)) {
    const sources = [...new Map(details.sources.slice(0, 24).flatMap(value => {
      const entry = source(value)
      return entry ? [[entry.url, entry] as const] : []
    })).values()]
    return { text: sources.length ? sources.slice(0, 4).map(entry => entry.title).join(' · ') : '', sources }
  }
  if (name === 'search_text') {
    if (!Array.isArray(details.matches)) return { text: '', sources: [] }
    const places = details.matches.slice(0, 5).map(value => {
      const match = object(value)
      const name = line(match.name, 100)
      const row = lineNumber(match.line)
      return name && row ? `${name}:${row}` : ''
    }).filter(Boolean)
    const prefix = details.truncated ? '已显示' : '命中'
    return { text: [details.matches.length ? `${prefix} ${details.matches.length} 处` : '未找到匹配', ...places].join(' · '), sources: [] }
  }
  if (name === 'parallel_read_files' && Array.isArray(details.results)) {
    const results = details.results.slice(0, 4).map(object)
    const completed = results.filter(result => result.status === 'completed')
    const places = completed.map(result => {
      const file = line(result.name, 100)
      const start = lineNumber(result.start_line)
      const end = lineNumber(result.end_line)
      return file && start && end && end >= start ? `${file} 第 ${start}–${end} 行` : file
    }).filter(Boolean)
    const failed = results.length - completed.length
    return { text: [`已读取 ${completed.length} 段`, ...(failed ? [`${failed} 段无法读取`] : []), ...places].join(' · '), sources: [] }
  }
  if (name === 'pi_todo') return { text: line(details.text, 100), sources: [] }
  if (name === structuredOutputToolName) return { text: line(details.headline, 100), sources: [] }
  if (name === 'apply_patch' || name === 'merge_child_patch') {
    if (!Array.isArray(details.files)) return { text: '', sources: [] }
    const names = details.files.slice(0, 5).map(value => {
      const file = object(value)
      const name = line(file.name, 100)
      if (!name) return ''
      switch (file.status) {
        case 'added': return `新增 ${name}`
        case 'updated': return `修改 ${name}`
        case 'moved': {
          const previous = line(file.previous_name, 100)
          return previous ? `重命名 ${previous} → ${name}` : `重命名 ${name}`
        }
        case 'deleted': return `删除 ${name}`
        default: return name
      }
    }).filter(Boolean)
    return { text: [`${details.files.length} 个文件`, ...names].join(' · '), sources: [] }
  }
  if (name === 'validate_web_project' || name === 'build_web_project') {
    const entry = line(details.entry, 100)
    const structure = details.structure === 'passed' ? '结构通过' : details.structure === 'failed' ? '结构有错误' : ''
    const build = details.build === 'passed' ? '编译通过' : details.build === 'failed' ? '编译失败' : ''
    const artifact = line(details.name, 100)
    return { text: entry ? [artifact || entry, structure, build, '未运行页面'].filter(Boolean).join(' · ') : '', sources: [] }
  }
  if (name === 'test_html_interaction' && Array.isArray(details.checks)) {
    const failed = details.checks.findIndex(item => object(item).passed !== true)
    const checks = details.checks.length
    const explanation = failed >= 0 ? line(object(details.checks[failed]).reason, 160) : ''
    return { text: failed >= 0 ? [`第 ${failed + 1} 步未通过`, explanation].filter(Boolean).join(' · ')
      : `${checks} 步通过`, sources: [] }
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
  const bytes = typeof details.bytes === 'number' && Number.isSafeInteger(details.bytes) && details.bytes >= 0 ? `${details.bytes} 字节` : ''
  const partial = details.status === 'partial' ? '部分完成' : ''
  return { text: [resultName, [sheet, range].filter(Boolean).join(' '), readLength, bytes, partial].filter(Boolean).join(' · '), sources: [] }
}

export function projectToolActivity(
  id: string, call: ToolCall, fileNames: ReadonlyMap<string, string>,
  state: NativeToolActivity['state'], result?: Pick<ToolResultMessage, 'details' | 'content' | 'durationMs'> & Partial<Pick<ToolResultMessage, 'timestamp'>>,
  batchId?: string, preparationMs?: number,
): NativeToolActivity {
  const webProject = call.name === 'validate_web_project' || call.name === 'build_web_project' || call.name === 'test_html_interaction'
  const details = state === 'done' || webProject ? resultDetails(result) : {}
  const structuredAnswer = state === 'done' && call.name === structuredOutputToolName
    ? parseStructuredAnswer(details) ?? structuredAnswerFromText(result?.content.find(part => part.type === 'text')?.text ?? '')
    : undefined
  const allowedCodeTools = new Set([
    'list_workspace_files', 'read_text', 'search_text', 'stage_text', 'web_search', 'web_read', 'validate_web_project',
  ])
  const codeCalls = call.name === 'execute_code' ? resultDetails(result).code_mode_calls : undefined
  const codeModeCalls = Array.isArray(codeCalls) ? codeCalls.slice(0, 40).flatMap<NonNullable<NativeToolActivity['codeModeCalls']>[number]>(value => {
    const { tool_name: name, state, duration_ms: duration, error_code: errorCode, error_detail: errorDetail, target } = object(value)
    if (typeof name !== 'string' || !allowedCodeTools.has(name) ||
        state !== 'done' && state !== 'failed' && state !== 'stopped') return []
    const code = workspaceReadErrorCode(errorCode)
    const detailText = typeof errorDetail === 'string' && errorDetail.trim() ? line(errorDetail, 160) : ''
    const reason = state === 'failed'
      ? code ? workspaceReadErrorLabels[code]
      : errorCode === 'SCRIPT_OUTPUT_TOO_LARGE' ? '读取或抓取结果过长，可缩小范围'
      : errorCode === 'SCRIPT_CALL_LIMIT' ? detailText || '单次脚本工具调用达到上限'
      : detailText || (name === 'web_search' || name === 'web_read' ? '联网请求未完成' : '未能完成读取，请核对参数或文件版本')
      : undefined
    const targetText = (name === 'web_search' || name === 'web_read') && typeof target === 'string' && target.trim()
      ? line(target, 120)
      : undefined
    return [{ name, state, durationMs: typeof duration === 'number' && Number.isFinite(duration) && duration >= 0 ? duration : undefined,
      ...(targetText && { target: targetText }),
      ...(reason && { reason }) }]
  }) : undefined
  const failedCodeCalls = codeModeCalls?.filter(item => item.state === 'failed').length ?? 0
  const hasPublicCodeCalls = codeModeCalls?.some(item => item.name === 'web_search' || item.name === 'web_read' || item.name === 'validate_web_project') ?? false
  // execute_code 失败时提取脚本本身抛出的错误摘要（仅来自受控的 script_error 或结构化 JSON error 字段，绝不泄露原始敏感文本）
  const codeScriptError = state === 'failed' && call.name === 'execute_code' ? (() => {
    const fromDetails = line(resultDetails(result).script_error, 200)
    if (fromDetails) return fromDetails
    const rawText = result?.content.find(part => part.type === 'text')?.text
    if (!rawText) return ''
    try {
      const parsed = JSON.parse(rawText) as { status?: unknown; error?: unknown }
      if (parsed && parsed.status === 'failed' && typeof parsed.error === 'string') {
        return line(parsed.error, 200)
      }
    } catch { /* 非结构化文本不透出，维持隐私保护 */ }
    return ''
  })() : ''
  const codeSummary = codeModeCalls?.length
    ? `调用 ${codeModeCalls.length} 个${hasPublicCodeCalls ? '工具' : '工作区工具'}${failedCodeCalls ? `，${failedCodeCalls} 项失败` : ''}${state === 'failed' ? (codeScriptError ? ` · 脚本报错：${codeScriptError}` : ' · 脚本执行失败') : ''}`
    : state === 'done' ? '脚本执行完成'
    : state === 'failed' ? (codeScriptError ? `脚本报错：${codeScriptError}` : '脚本执行失败') : ''
  const children = call.name === 'delegate_readonly' ? resultDetails(result).child_runs : undefined
  const childRuns = Array.isArray(children) ? children.slice(0, 2).flatMap<NativeDelegatedRun>(value => {
    const { id, label, status, model_calls, tool_calls, duration_ms, proposal_files } = object(value)
    if (typeof id !== 'string' || !/^[0-9a-f-]{36}$/i.test(id) ||
        status !== 'running' && status !== 'stopping' && status !== 'completed' && status !== 'failed' && status !== 'cancelled' && status !== 'interrupted') return []
    const proposed = Array.isArray(proposal_files) ? proposal_files.slice(0, 2).map(file => line(file, 100)).filter(Boolean) : []
    return [{ id, label: line(label, 80), status,
      model_calls: readOffset(model_calls) ?? 0, tool_calls: readOffset(tool_calls) ?? 0,
      ...(proposed.length && { proposal_files: proposed }),
      ...(typeof duration_ms === 'number' && Number.isFinite(duration_ms) && duration_ms >= 0 && { duration_ms }),
    }]
  }) : undefined
  const input = toolInput(call, fileNames, details)
  const outcome = toolResult(call.name, details, input)
  const text = call.name === 'delegate_readonly' ? (childRuns?.length ? `${childRuns.filter(child => child.status === 'completed').length}/${childRuns.length} 个子任务完成` : '')
    : call.name === 'execute_code' ? codeSummary
    : state === 'failed' && call.name !== 'read_connected_resource' && (!webProject || !outcome.text)
    ? line(result?.content.find(part => part.type === 'text')?.text, 300) || outcome.text : outcome.text
  const sources = outcome.sources
  const preview = call.name === 'web_search' ? [input, sources.slice(0, 2).map(entry => entry.title).join('、')].filter(Boolean).join(' · ')
    : call.name === 'web_read' ? input || text : text || input
  const isVersionId = (id: unknown): id is string => typeof id === 'string' &&
    /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(id)
  const changedFiles = call.name === 'apply_patch' || call.name === 'merge_child_patch'
  const generatedVersionIds = state === 'done' && (changedFiles || call.name === 'execute_code') && Array.isArray(details.files)
    ? details.files.map(file => object(file).version_id).filter(isVersionId) : undefined
  const fileChanges = state === 'done' && changedFiles && Array.isArray(details.files)
    ? details.files.slice(0, 32).flatMap((value): NativePatchFileChange[] => {
      const file = object(value)
      const name = line(file.name, 240)
      const status = file.status
      if (!name || (status !== 'added' && status !== 'updated' && status !== 'moved' && status !== 'deleted')) return []
      const beforeId = isVersionId(file.parent_version_id) ? file.parent_version_id : undefined
      const afterId = isVersionId(file.version_id) ? file.version_id : undefined
      if (status === 'added' ? !afterId || beforeId : status === 'deleted' ? !beforeId || afterId : !beforeId || !afterId || beforeId === afterId) return []
      const previousName = status === 'moved' ? line(file.previous_name, 240) : ''
      return [{ name, status, beforeId, afterId, previousName: previousName || undefined }]
    }) : undefined
  const generatedVersionId = generatedVersionIds?.[0] ?? (state === 'done' && toolLabels.has(call.name) &&
    /^(?:write|create|edit|template|batch|build|generate)_/.test(call.name) && isVersionId(details.version_id) ? details.version_id : undefined)
  const durationMs = result?.durationMs
  const toolName = toolLabels.has(call.name) ? call.name : undefined
  const label = call.name === 'list_workspace_files' && state === 'done' && details.scope === 'project'
    ? '查看项目文件' : toolLabels.get(call.name) ?? (isNativeMCPTool(call.name) ? '外部工具' : '处理工作区任务')
  const deliveredVersionIds = call.name === 'deliver_files' && Array.isArray(details.delivered_version_ids)
    ? details.delivered_version_ids.filter((id): id is string => typeof id === 'string').slice(0, 16) : undefined
  return {
    kind: 'tool', id, batchId, label,
    toolName, parameters: toolName ? toolParameters(call) : undefined,
    state, preview: line(call.name === 'read_text' ? input : preview, 135), input: input || undefined, result: text || undefined, sources, generatedVersionId,
    ...(generatedVersionIds?.length ? { generatedVersionIds } : {}),
    ...(deliveredVersionIds?.length ? { deliveredVersionIds } : {}),
    ...(fileChanges?.length ? { fileChanges } : {}),
    ...(codeModeCalls?.length ? { codeModeCalls } : {}),
    ...(childRuns?.length ? { childRuns } : {}),
    ...(structuredAnswer ? { structuredAnswer, structuredAt: result?.timestamp } : {}),
    ...(typeof durationMs === 'number' && Number.isFinite(durationMs) && durationMs >= 0 ? { durationMs } : {}),
    ...(typeof preparationMs === 'number' && Number.isFinite(preparationMs) && preparationMs >= 0 ? { preparationMs } : {}),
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
  let currentMessageIndex: number | undefined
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
        ...(metadata?.publicActivityOnly && { publicActivityOnly: true }),
        ...(metadata?.plannedItems?.length ? { plan: metadata.plannedItems } : {}),
        ...(metadata?.loadedSkills?.length ? { loadedSkills: metadata.loadedSkills } : {}),
        ...(metadata?.deliveryVersionIds ? { deliveryVersionIds: metadata.deliveryVersionIds } : {}) }
      turns.push(current)
      currentMessageIndex = messageIndex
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
            checkpoint.status === 'running' ? 'pending' : 'stopped', undefined, batchId,
            currentMessageIndex === undefined ? undefined : checkpoint.turnsByMessage?.[currentMessageIndex]?.toolPreparationMs?.[part.id]))
        }
      })
    } else if (message.role === 'toolResult' && current) {
      const slot = calls.get(message.toolCallId)
      if (!slot) return
      const previous = current.items[slot.index]!
      const state = message.isError ? (checkpoint.status === 'stopped' && message.content.some(part =>
        part.type === 'text' && part.text === 'Operation aborted') ? 'stopped' : 'failed') : 'done'
      current.items[slot.index] = projectToolActivity(previous.id, slot.call, fileNames, state, message, slot.batchId,
        previous.kind === 'tool' ? previous.preparationMs : undefined)
      endedAt = Math.max(endedAt, message.timestamp)
    }
  })
  if (current && currentMessageIndex !== undefined) {
    const plan = checkpoint.turnsByMessage?.[currentMessageIndex]?.plannedItems
    if (plan?.length) current.plan = plan
  }
  finishTurn(checkpoint.status === 'running')
  if (checkpoint.status === 'running' || checkpoint.status === 'interrupted') {
    const latest = turns[turns.length - 1]
    if (latest) delete latest.durationMs
  }

  const { version, runId, status, policy, modelCalls, toolCalls, error } = checkpoint
  // A previously shipped client could save `stopped` before it finished
  // reconciling the pending model operation.
  const stopRequested = checkpoint.stopRequested || (status === 'stopped' && checkpoint.pending ? true : undefined)
  return { version, runId, status, policy, modelCalls, toolCalls, error, stopRequested, messages, turns }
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
    pending: undefined, stopRequested: undefined, error: undefined, replacedTurn: undefined, status: 'completed',
    runId: turn.runId, policy: turn.policy, messages: [...earlier, ...turn.messages], turnsByMessage,
    modelCalls: turn.modelCalls, toolCalls: turn.toolCalls, activeFileIds: turn.activeFileIds,
    context: turn.context, contextNeedsRebase: turn.contextNeedsRebase,
    execution: turn.execution,
  }
}
