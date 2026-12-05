import type { AgentTool, AgentToolCallOutcome, AgentToolResult } from '@earendil-works/pi-agent-core'
import type { JsonObject, ToolCall } from '@earendil-works/pi-ai'
import { obj, str } from '@earendil-works/pi-schema'
import type { CodemodeTool } from '@earendil-works/pi-codemode/portable'
import { safeFileName } from './workspace/files'
import { isWorkbenchHTML, workbenchHTMLMime } from '@/utils/workbenchHTML'
import { isWorkbenchTextFile } from '@/utils/workbenchTextFiles'
import { workspaceReadErrorCode, type WorkspaceReadErrorCode } from './workspaceReadErrors'

export const codeModeToolName = 'execute_code'
const workspaceReads = new Set(['list_workspace_files', 'read_text', 'search_text'])
const parameters = obj({ code: str({ minLength: 1, maxLength: 16_000 }) })
const maxCalls = 12
const maxToolInput = 8_192
const maxToolOutput = 24_000
const maxDrafts = 4
const maxDraftBytes = 256 * 1024

export type CodeModeDraft = { name: string; blob: Blob }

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
  error_code?: WorkspaceReadErrorCode | 'SCRIPT_OUTPUT_TOO_LARGE'
}

function toolText(result: AgentToolResult<unknown>) {
  return result.content.flatMap(item => item.type === 'text' ? [item.text] : []).join('\n')
}

export function createCodeModeTool(options: CodeModeOptions): AgentTool<typeof parameters> {
  const tools = options.tools.filter(tool => workspaceReads.has(tool.name))
  return {
    name: codeModeToolName,
    label: '运行 JavaScript',
    description: 'Run JavaScript in the browser for calculations, assertions, and processing workspace text. Code is an async function body. Use await tools.list_workspace_files({}), tools.read_text({version_id, start_line?, end_line?, offset?}) or tools.search_text({query, version_id?}). Use await tools.stage_text({name,text}) for new draft text files. All drafts are saved together only after the script succeeds, with version IDs in the result. Use apply_patch for edits and deliver_files for final outputs. No network, DOM, or Node.js.',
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
      const calls: ScriptActivity[] = []
      const drafts = new Map<string, CodeModeDraft>()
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
          if (next >= maxCalls) throw new Error('这次脚本已达到读取次数上限。')
          const index = next++
          const call: ToolCall = { type: 'toolCall', id: `${parentId}:read:${index + 1}`, name: tool.name, arguments: args as JsonObject }
          let errorCode: ScriptActivity['error_code']
          try {
            const outcome = await options.invoke(parentId, call, nestedSignal)
            nestedSignal.throwIfAborted()
            calls[index] = { tool_name: tool.name, state: 'done', duration_ms: outcome.durationMs }
            const output = toolText(outcome.result)
            if (outcome.isError) {
              const details = outcome.result.details as { workspace_error_code?: unknown } | undefined
              errorCode = workspaceReadErrorCode(details?.workspace_error_code)
              throw new Error(output.slice(0, 300) || '文件读取未完成。')
            }
            const value = outcome.result.structuredContent ?? outcome.result.details ?? JSON.parse(output)
            if (JSON.stringify(value).length > maxToolOutput) {
              errorCode = 'SCRIPT_OUTPUT_TOO_LARGE'
              throw new Error('读取结果过长，请缩小文件范围。')
            }
            return value
          } catch (error) {
            calls[index] = { ...calls[index], tool_name: tool.name, state: nestedSignal.aborted ? 'stopped' : 'failed',
              ...(!nestedSignal.aborted && errorCode && { error_code: errorCode }) }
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
        tools: scriptTools, remote: () => browserCodeSandbox(lifetime.signal),
        memoryLimitBytes: 16 * 1024 * 1024, timeoutMs: 15_000,
      })
      try {
        const run = await sandbox.execute(code, { signal: lifetime.signal })
        signal?.throwIfAborted()
        const stdout = run.output.flatMap(item => item.type === 'text' ? [item.text] : []).join('\n')
        const output = JSON.stringify({
          status: run.ok ? 'completed' : 'failed',
          ...(run.ok ? { value: run.value } : { error: run.error.message.slice(0, 600) }),
          ...(stdout && { stdout }),
        })
        const result: AgentToolResult = {
          content: [{ type: 'text', text: output.length <= maxToolOutput ? output : JSON.stringify({
            status: run.ok ? 'completed' : 'failed', excerpt: output.slice(0, 8_000), truncated: true,
          }) }],
          details: {
            code_mode_calls: [...calls.filter(Boolean), ...(run.ok ? [...drafts.values()].map(() =>
              ({ tool_name: 'stage_text', state: 'done' as const })) : [])],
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
