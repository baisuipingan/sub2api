import type { AgentTool, AgentToolCallOutcome, AgentToolResult } from '@earendil-works/pi-agent-core'
import type { JsonObject, ToolCall } from '@earendil-works/pi-ai'
import { obj, str } from '@earendil-works/pi-schema'
import type { CodemodeTool } from '@earendil-works/pi-codemode/portable'
import { safeFileName } from './workspace/files'
import { isWorkbenchHTML, workbenchHTMLMime } from '@/utils/workbenchHTML'
import { isWorkbenchTextFile } from '@/utils/workbenchTextFiles'
import { workspaceReadErrorCode, type WorkspaceReadErrorCode } from './workspaceReadErrors'

export const codeModeToolName = 'execute_code'
// 对齐 Codex Code Mode：除工作区只读/校验工具外，若会话开启联网能力也允许在 JS 中通过 Promise.all 并发编排搜索与网页读取
const scriptAllowedTools = new Set([
  'list_workspace_files',
  'read_text',
  'search_text',
  'web_search',
  'web_read',
  'validate_web_project',
])
const publicTargetTools = new Set(['web_search', 'web_read'])
const parameters = obj({ code: str({ minLength: 1, maxLength: 16_000 }) })
const maxCalls = 40
const maxWebSearchCalls = 16
const maxToolInput = 8_192
const maxToolOutput = 48_000
const maxDrafts = 4
const maxDraftBytes = 256 * 1024
const maxCollectedSources = 24
const sandboxMemoryBytes = 32 * 1024 * 1024
const sandboxTimeoutMs = 90_000
const workerWatchdogTimeoutMs = 95_000

export type CodeModeDraft = { name: string; blob: Blob }

type CodeModeSource = {
  url: string
  title: string
  snippet?: string
}

interface CodeModeOptions {
  tools: readonly AgentTool[]
  invoke(parentId: string, call: ToolCall, signal: AbortSignal): Promise<AgentToolCallOutcome>
  getReceipt(id: string): Promise<AgentToolResult | undefined>
  commit(id: string, result: AgentToolResult, drafts: CodeModeDraft[], signal?: AbortSignal): Promise<AgentToolResult>
}

type ScriptActivity = {
  tool_name: string
  state: 'done' | 'failed' | 'stopped'
  duration_ms?: number
  target?: string
  error_code?: WorkspaceReadErrorCode | 'SCRIPT_OUTPUT_TOO_LARGE' | 'SCRIPT_CALL_LIMIT'
  error_detail?: string
}

function toolText(result: AgentToolResult<unknown>) {
  return result.content.flatMap(item => item.type === 'text' ? [item.text] : []).join('\n')
}

function publicTarget(toolName: string, args: Record<string, unknown>): string | undefined {
  if (!publicTargetTools.has(toolName)) return
  const raw = toolName === 'web_search' ? args.query : args.url
  if (typeof raw !== 'string') return
  const trimmed = raw.replace(/\s+/g, ' ').trim()
  if (!trimmed) return
  const limit = toolName === 'web_search' ? 120 : 160
  return trimmed.length > limit ? `${trimmed.slice(0, limit - 1)}…` : trimmed
}

function collectSourcesFromOutcome(
  toolName: string,
  args: Record<string, unknown>,
  result: AgentToolResult<unknown>,
  targetMap: Map<string, CodeModeSource>,
) {
  if (targetMap.size >= maxCollectedSources) return
  const details = result.details as Record<string, unknown> | undefined
  if (!details || typeof details !== 'object') return
  const add = (urlValue: unknown, titleValue: unknown, snippetValue?: unknown) => {
    if (targetMap.size >= maxCollectedSources || typeof urlValue !== 'string') return
    const url = urlValue.trim()
    if (!/^https?:\/\//i.test(url) || targetMap.has(url)) return
    const title = typeof titleValue === 'string' && titleValue.trim() ? titleValue.trim().slice(0, 200) : url
    const snippet = typeof snippetValue === 'string' && snippetValue.trim() ? snippetValue.trim().slice(0, 320) : undefined
    targetMap.set(url, { url, title, ...(snippet && { snippet }) })
  }
  if (toolName === 'web_search' && Array.isArray(details.results)) {
    for (const item of details.results.slice(0, 5)) {
      if (!item || typeof item !== 'object') continue
      const entry = item as Record<string, unknown>
      add(entry.url, entry.title, entry.snippet)
    }
  } else if (toolName === 'web_read') {
    const text = typeof details.text === 'string' ? details.text : ''
    add(details.url || args.url, details.title, text)
  }
}

function buildCodeModeDescription(tools: readonly AgentTool[]): string {
  const names = new Set(tools.map(tool => tool.name))
  const signatures: string[] = []
  if (names.has('list_workspace_files')) signatures.push('tools.list_workspace_files({scope?})')
  if (names.has('read_text')) signatures.push('tools.read_text({version_id, start_line?, end_line?, offset?})')
  if (names.has('search_text')) signatures.push('tools.search_text({query, version_id?})')
  if (names.has('validate_web_project')) signatures.push('tools.validate_web_project({entry, files})')
  if (names.has('web_search')) signatures.push('tools.web_search({query})')
  if (names.has('web_read')) signatures.push('tools.web_read({url})')
  signatures.push('tools.stage_text({name, text})')

  const parts = [
    'Run JavaScript (QuickJS async function body) to compose/orchestrate multiple tools in parallel and process results cleanly in one step.',
    `Available tools: ${signatures.join(', ')}.`,
  ]
  if (names.has('web_search') || names.has('web_read')) {
    parts.push(
      'For multi-topic web research or reading multiple pages, batch calls with Promise.all / Promise.allSettled inside execute_code (up to 16 web_search calls and 40 total nested calls per execution), filter noise or extract structured tables in JS, and return a concise summary. Use plain natural-language search keywords without site: or unnecessary quotes.',
    )
  }
  parts.push(
    'Draft files created via stage_text are committed together after the script succeeds, returning version IDs. Use apply_patch for edits, deliver_files for final outputs, and test_html_interaction for live HTML UI checks. No direct fetch(), DOM, or Node.js.',
  )
  return parts.join(' ')
}

export function createCodeModeTool(options: CodeModeOptions): AgentTool<typeof parameters> {
  const tools = options.tools.filter(tool => scriptAllowedTools.has(tool.name))
  return {
    name: codeModeToolName,
    label: '运行 JavaScript',
    description: buildCodeModeDescription(tools),
    parameters,
    executionMode: 'sequential',
    replay: 'safe',
    async execute(parentId, { code }, signal, update) {
      signal?.throwIfAborted()
      const cached = await options.getReceipt(parentId)
      if (cached) return cached
      const [{ RemoteCodemodeSandbox }, { browserCodeSandbox }] = await Promise.all([
        import('@earendil-works/pi-codemode/portable'), import('./codeModeSandbox'),
      ])
      signal?.throwIfAborted()
      let next = 0
      let webSearchCount = 0
      const calls: ScriptActivity[] = []
      const drafts = new Map<string, CodeModeDraft>()
      const collectedSources = new Map<string, CodeModeSource>()
      let draftBytes = 0
      const scriptTools: CodemodeTool[] = tools.map(tool => ({
        name: tool.name,
        description: tool.description,
        inputSchema: { ...tool.parameters },
        async execute(args, { signal: nestedSignal }) {
          nestedSignal.throwIfAborted()
          if (!args || typeof args !== 'object' || Array.isArray(args) || JSON.stringify(args).length > maxToolInput) {
            throw new Error('请传入有效的工具参数对象。')
          }
          const argRecord = args as Record<string, unknown>
          const target = publicTarget(tool.name, argRecord)
          if (next >= maxCalls) {
            throw new Error(`这次脚本的工具调用总数已达上限（最多 ${maxCalls} 次）。`)
          }
          if (tool.name === 'web_search' && webSearchCount >= maxWebSearchCalls) {
            const index = next++
            calls[index] = {
              tool_name: tool.name,
              state: 'failed',
              ...(target && { target }),
              error_code: 'SCRIPT_CALL_LIMIT',
              error_detail: `单次脚本最多发起 ${maxWebSearchCalls} 次联网搜索`,
            }
            update?.({ details: { code_mode_calls: calls.filter(Boolean) }, content: [] })
            throw new Error(`这次脚本的联网搜索次数已达上限（最多 ${maxWebSearchCalls} 次），请整理已有搜索结果或缩小范围。`)
          }
          if (tool.name === 'web_search') webSearchCount++
          const index = next++
          const call: ToolCall = { type: 'toolCall', id: `${parentId}:call:${index + 1}`, name: tool.name, arguments: args as JsonObject }
          let errorCode: ScriptActivity['error_code']
          let errorDetail: string | undefined
          try {
            const outcome = await options.invoke(parentId, call, nestedSignal)
            nestedSignal.throwIfAborted()
            calls[index] = {
              tool_name: tool.name,
              state: 'done',
              duration_ms: outcome.durationMs,
              ...(target && { target }),
            }
            const output = toolText(outcome.result)
            if (outcome.isError) {
              const details = outcome.result.details as { workspace_error_code?: unknown } | undefined
              errorCode = workspaceReadErrorCode(details?.workspace_error_code)
              const cleanMessage = output.slice(0, 400).trim() || '工具调用未完成。'
              errorDetail = cleanMessage.slice(0, 160)
              throw new Error(cleanMessage)
            }
            collectSourcesFromOutcome(tool.name, argRecord, outcome.result, collectedSources)
            const value = outcome.result.structuredContent ?? outcome.result.details ?? JSON.parse(output)
            if (JSON.stringify(value).length > maxToolOutput) {
              errorCode = 'SCRIPT_OUTPUT_TOO_LARGE'
              errorDetail = '返回结果过长，已超出单次工具限制'
              throw new Error('读取或抓取结果过长，请缩小范围或分段读取。')
            }
            return value
          } catch (error) {
            const message = error instanceof Error ? error.message : String(error)
            calls[index] = {
              ...calls[index],
              tool_name: tool.name,
              state: nestedSignal.aborted ? 'stopped' : 'failed',
              ...(target && { target }),
              ...(!nestedSignal.aborted && errorCode && { error_code: errorCode }),
              ...(!nestedSignal.aborted && (errorDetail || message) && { error_detail: (errorDetail ?? message).slice(0, 160) }),
            }
            throw error
          } finally {
            update?.({ details: { code_mode_calls: calls.filter(Boolean) }, content: [] })
          }
        },
      } satisfies CodemodeTool))
      scriptTools.push({
        name: 'stage_text',
        description: 'Stage a new workspace text file. This operation returns only its name. New versions are published after the script completes.',
        inputSchema: obj({ name: str(), text: str() }),
        execute(args, { signal: nestedSignal }) {
          nestedSignal.throwIfAborted()
          if (!args || typeof args !== 'object' || !('name' in args) || !('text' in args) ||
              typeof args.name !== 'string' || typeof args.text !== 'string') throw new Error('请提供文件名与文本。')
          const name = safeFileName(args.name)
          if (name !== args.name || name.includes(':') || !isWorkbenchTextFile(name)) throw new Error('请输入支持的文本文件名。')
          if (drafts.has(name) || drafts.size >= maxDrafts) throw new Error('暂存文件名重复或达到数量上限。')
          const blob = new Blob([args.text], { type: isWorkbenchHTML(name) ? workbenchHTMLMime : 'text/plain' })
          if (blob.size + draftBytes > maxDraftBytes) throw new Error('暂存文件超过 256 KiB。')
          draftBytes += blob.size
          drafts.set(name, { name, blob })
          return { name }
        },
      })
      const lifetime = new AbortController()
      const stop = () => lifetime.abort(signal?.reason)
      signal?.addEventListener('abort', stop, { once: true })
      const sandbox = new RemoteCodemodeSandbox({
        tools: scriptTools,
        remote: () => browserCodeSandbox(lifetime.signal, workerWatchdogTimeoutMs),
        memoryLimitBytes: sandboxMemoryBytes,
        timeoutMs: sandboxTimeoutMs,
      })
      try {
        const run = await sandbox.execute(code, { signal: lifetime.signal })
        signal?.throwIfAborted()
        const stdout = run.output.flatMap(item => item.type === 'text' ? [item.text] : []).join('\n')
        const executedCalls = calls.filter(Boolean)
        // 脚本未暂存新文件且所有嵌套工具调用均失败时，显式标记给模型与死循环熔断器，避免 Promise.allSettled 吞掉连续失败
        const allNestedCallsFailed = executedCalls.length > 0 && executedCalls.every(call => call.state === 'failed') && drafts.size === 0
        const allFailedWarning = allNestedCallsFailed
          ? '本次脚本中的全部工具调用均失败，请更换检索关键词或换用其他公开可访问来源，避免重复抓取无法访问的网站。'
          : undefined
        const output = JSON.stringify({
          status: run.ok ? 'completed' : 'failed',
          ...(run.ok ? { value: run.value } : { error: run.error.message.slice(0, 600) }),
          ...(allFailedWarning && { warning: allFailedWarning }),
          ...(stdout && { stdout }),
        })
        const sources = [...collectedSources.values()]
        const result: AgentToolResult = {
          content: [{ type: 'text', text: output.length <= maxToolOutput ? output : JSON.stringify({
            status: run.ok ? 'completed' : 'failed',
            ...(allFailedWarning && { warning: allFailedWarning }),
            excerpt: output.slice(0, 12_000),
            truncated: true,
          }) }],
          details: {
            code_mode_calls: [...executedCalls, ...(run.ok ? [...drafts.values()].map(() =>
              ({ tool_name: 'stage_text', state: 'done' as const })) : [])],
            ...(allNestedCallsFailed ? { all_nested_calls_failed: true } : {}),
            ...(sources.length ? { sources } : {}),
            ...(!run.ok && run.error.message ? { script_error: run.error.message.slice(0, 240) } : {}),
          },
          isError: !run.ok,
        }
        return run.ok ? await options.commit(parentId, result, [...drafts.values()], signal) : result
      } finally {
        signal?.removeEventListener('abort', stop)
        lifetime.abort()
        await sandbox.close()
      }
    },
  }
}
