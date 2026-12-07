// Browser adaptation of the Pi v1.7.0 todo extension. See the adjacent MIT license.
// https://github.com/earendil-works/pi/blob/v1.7.0/packages/coding-agent/examples/extensions/todo.ts
import type { AgentTool } from '@earendil-works/pi-agent-core'
import type { Message, ToolResultMessage } from '@earendil-works/pi-ai'
import { int, lit, obj, opt, str, union } from '@earendil-works/pi-schema'
import type { PiBrowserExtensionAPI, Todo } from './api'

export const piTodoPluginID = 'builtin-pi-todo'
export const piTodoToolName = 'pi_todo'
export const piTodoCommand = { name: 'todos', description: '查看此分支的待办进度' }

interface TodoState { todos: Todo[]; nextId: number }
const maximumTodos = 16
const maximumTodoLength = 160

function stateFromResult(message: ToolResultMessage): TodoState | undefined {
  if (message.toolName !== piTodoToolName || message.isError) return
  let value: unknown = message.details
  if (!value) {
    const text = message.content[0]
    if (text?.type !== 'text' || text.text.length > 20_000) return
    try { value = JSON.parse(text.text) } catch { return }
  }
  if (!value || typeof value !== 'object') return
  const state = value as Partial<TodoState>
  if (!Array.isArray(state.todos) || state.todos.length > maximumTodos || typeof state.nextId !== 'number' ||
      !Number.isSafeInteger(state.nextId) || state.nextId < 1) return
  const seen = new Set<number>()
  for (const todo of state.todos) {
    if (!todo || !Number.isSafeInteger(todo.id) || todo.id < 1 || todo.id >= state.nextId || seen.has(todo.id) ||
        typeof todo.text !== 'string' || !todo.text.trim() || todo.text.length > maximumTodoLength ||
        typeof todo.done !== 'boolean') return
    seen.add(todo.id)
  }
  return { todos: state.todos.map(todo => ({ id: todo.id, text: todo.text, done: todo.done })), nextId: state.nextId }
}

function followingBranch(messages: readonly Message[]): TodoState {
  for (let index = messages.length - 1; index >= 0; index--) {
    const message = messages[index]
    if (message?.role !== 'toolResult') continue
    const state = stateFromResult(message)
    if (state) return state
  }
  return { todos: [], nextId: 1 }
}

const schema = obj({
  action: union([lit('list'), lit('add'), lit('toggle'), lit('clear')]),
  text: opt(str({ maxLength: maximumTodoLength, description: 'Todo text for add.' })),
  id: opt(int({ minimum: 1, description: 'Todo ID for toggle.' })),
})

export function registerPiTodoExtension(pi: PiBrowserExtensionAPI) {
  let state: TodoState = { todos: [], nextId: 1 }
  let replayed = new Map<string, ReturnType<typeof result>>()
  const reconstruct = (branch: readonly Message[]) => {
    state = followingBranch(branch)
    replayed = new Map()
  }
  pi.on('session_start', reconstruct)
  pi.on('session_tree', reconstruct)

  function result(action: string, text: string) {
    const details = { action, text, todos: state.todos.map(todo => ({ ...todo })), nextId: state.nextId }
    return { content: [{ type: 'text' as const, text: JSON.stringify(details) }], details }
  }

  const tool: AgentTool<typeof schema> = {
    name: piTodoToolName, label: '更新对话待办',
    description: 'Maintain the conversation todo list when requested by the user. list shows todos, add creates one from text, toggle updates its done status by id, and clear removes all todos. Use update_plan separately for the Agent’s current process.',
    parameters: schema, executionMode: 'sequential', replay: 'safe',
    async execute(id, { action, text, id: todoId }, signal) {
      signal?.throwIfAborted()
      const previous = replayed.get(id)
      if (previous) return previous
      let summary: string
      switch (action) {
        case 'list':
          summary = `${state.todos.length} 项待办`
          break
        case 'add': {
          const label = text?.trim()
          if (!label || label.length > maximumTodoLength) throw new Error('请输入有效的待办内容。')
          if (state.todos.length >= maximumTodos) throw new Error('待办数量已达上限。')
          const item = { id: state.nextId++, text: label, done: false }
          state.todos.push(item)
          summary = `已添加待办 #${item.id}`
          break
        }
        case 'toggle': {
          const item = state.todos.find(todo => todo.id === todoId)
          if (!item) throw new Error('找不到该待办。')
          item.done = !item.done
          summary = item.done ? `已完成待办 #${item.id}` : `已重新打开待办 #${item.id}`
          break
        }
        case 'clear':
          state = { todos: [], nextId: 1 }
          summary = '已清空待办'
          break
        default:
          throw new Error('待办操作无效。')
      }
      const value = result(action, summary)
      replayed.set(id, value)
      return value
    },
  }
  pi.registerTool(tool)
  pi.registerCommand(piTodoCommand.name, {
    description: piTodoCommand.description,
    handler: () => ({ kind: 'todos', todos: state.todos.map(todo => ({ ...todo })) }),
  })
}
