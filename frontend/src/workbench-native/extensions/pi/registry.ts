import type { PiBrowserExtension } from './api'
import { piTodoCommand, piTodoPluginID, piTodoToolName, registerPiTodoExtension } from './todo'
import { registerStructuredOutput, structuredCommand, structuredOutputToolName, structuredPluginID } from './structuredOutput'

export const piBrowserExtensions: readonly PiBrowserExtension[] = [
  {
    id: piTodoPluginID, version: 1, name: 'Pi 对话待办',
    description: '由助手维护此对话分支的待办。输入 /todos 查看进度。',
    tools: [piTodoToolName], commands: [piTodoCommand],
    source: 'https://github.com/earendil-works/pi/blob/v1.7.0/packages/coding-agent/examples/extensions/todo.ts',
    register: registerPiTodoExtension,
  },
  {
    id: structuredPluginID, version: 1, name: 'Pi 结构化答复',
    description: '将标题、摘要和下一步事项组成可复制的 JSON。输入 /structured 查看最新结果。',
    tools: [structuredOutputToolName], commands: [structuredCommand],
    source: 'https://github.com/earendil-works/pi/blob/v1.7.0/packages/coding-agent/examples/extensions/structured-output.ts',
    register: registerStructuredOutput,
  },
]
