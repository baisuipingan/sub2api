import { expect, it } from 'vitest'
import { runToolCall } from '@earendil-works/pi-agent-core'
import type { AssistantMessage, ToolCall, ToolResultMessage } from '@earendil-works/pi-ai'
import type { NativeExtensionSelection } from '../definitions'
import { listBuiltinExtensions } from '../catalog'
import { activatePiBrowserExtensions } from './host'
import { piTodoPluginID, piTodoToolName } from './todo'
import { endsWithStructuredOutput, structuredOutputToolName, structuredPluginID } from './structuredOutput'

function selectionFor(...ids: string[]): NativeExtensionSelection {
  return { userId: 1, sessionId: 'thread', plugins: ids.map(id => ({
    plugin: listBuiltinExtensions().find(item => item.id === id)!,
    grant: { userId: 1, sessionId: 'thread', id, kind: 'plugin', revision: 'v1' },
  })) }
}

it('registers the Pi todo tool and command, restores branch state and respects revocation', async () => {
  const selection = selectionFor(piTodoPluginID)
  let allowed = true
  const options = { selection, userId: 1, sessionId: 'thread', branch: [], authorized: () => allowed }
  const runtime = activatePiBrowserExtensions(options)
  const tool = runtime.tools.find(item => item.name === piTodoToolName)!
  const add = await tool.execute('add', { action: 'add', text: 'Review draft' })
  expect(await tool.execute('add', { action: 'add', text: 'Review draft' })).toEqual(add)
  const receipt: ToolResultMessage = { role: 'toolResult', toolCallId: 'add', toolName: tool.name,
    details: undefined, content: add.content, isError: false, timestamp: 1 }
  const expected = [{ id: 1, text: 'Review draft', done: false }]
  expect(await runtime.command('todos')).toEqual({ kind: 'todos', todos: expected })
  await tool.execute('toggle', { action: 'toggle', id: 1 })
  expect(await runtime.command('todos')).toMatchObject({ todos: [{ done: true }] })
  runtime.selectBranch([receipt])
  expect(await runtime.command('todos')).toEqual({ kind: 'todos', todos: expected })
  expect(await activatePiBrowserExtensions({ ...options, branch: [receipt] }).command('todos')).toEqual({ kind: 'todos', todos: expected })
  allowed = false
  await expect(tool.execute('clear', { action: 'clear' })).rejects.toThrow('授权已失效')
  await expect(runtime.command('todos')).rejects.toThrow('授权已失效')
})

it('uses the real Pi tool lifecycle for two registered modules, including validation and a terminating structured result', async () => {
  let allowStructured = true
  const selection = selectionFor(piTodoPluginID, structuredPluginID)
  const opts = { selection, userId: 1, sessionId: 'thread', branch: [],
    authorized: ({ id }: { id: string }) => id === piTodoPluginID || allowStructured }
  const runtime = activatePiBrowserExtensions(opts)
  expect(runtime.tools.map(tool => tool.name)).toEqual([piTodoToolName, structuredOutputToolName])
  const run = async (call: ToolCall) => {
    const message: AssistantMessage = { role: 'assistant', api: 'openai-responses', provider: 'openai', model: 'test',
      content: [call], stopReason: 'toolUse', timestamp: 1,
      usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0,
        cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } } }
    const outcome = await runToolCall(call, { ...runtime, context: { messages: [message] }, assistantMessage: message })
    const result: ToolResultMessage = { role: 'toolResult', toolCallId: call.id, toolName: call.name,
      content: outcome.result.content, details: outcome.result.details, timestamp: 2, isError: outcome.isError }
    return { outcome, history: [message, result] }
  }
  const request = { type: 'toolCall' as const, id: 'structured-1', name: structuredOutputToolName }
  const answer = { headline: 'Check release', summary: 'Frontend verified', actionItems: ['Verify backup'] }
  const invalid = await run({ ...request, arguments: { ...answer, headline: ' ' } })
  expect(invalid.outcome.isError).toBe(true)
  expect(invalid.outcome.result.content).toEqual([{ type: 'text', text: '请提供标题、摘要及有效的下一步事项。' }])
  const valid = await run({ ...request, arguments: answer })
  expect(valid.outcome.result).toMatchObject({ content: [{ type: 'text', text: JSON.stringify(answer) }], structuredContent: answer, terminate: true })
  expect(endsWithStructuredOutput(valid.history)).toBe(true)
  expect(await activatePiBrowserExtensions({ ...opts, branch: valid.history }).command('structured')).toEqual({ kind: 'structured-answer', answer })
  runtime.selectBranch([])
  expect(await runtime.command('structured')).toEqual({ kind: 'structured-answer', answer: undefined })
  allowStructured = false
  expect((await run({ ...request, arguments: answer })).outcome.isError).toBe(true)
  await expect(runtime.command('structured')).rejects.toThrow('授权已失效')
  expect(await runtime.command('todos')).toEqual({ kind: 'todos', todos: [] })
  expect(() => activatePiBrowserExtensions({ ...opts, userId: 2 })).toThrow('当前对话不匹配')
  expect(() => activatePiBrowserExtensions({ ...opts, reservedTools: runtime.tools })).toThrow('工具注册冲突')
})
