import type { AgentTool, AfterToolCallResult, BeforeToolCallResult } from '@earendil-works/pi-agent-core'
import type { Message, ToolResultMessage } from '@earendil-works/pi-ai'

export interface Todo { id: number; text: string; done: boolean }

export interface StructuredAnswer {
  headline: string
  summary: string
  actionItems: string[]
}

export type PiCommandResult =
  | { kind: 'todos'; todos: readonly Todo[] }
  | { kind: 'structured-answer'; answer?: StructuredAnswer }

interface PiToolEvent {
  toolName: string
  toolCallId: string
  input: unknown
}

export interface PiBrowserEvents {
  session_start: (branch: readonly Message[]) => void
  session_tree: (branch: readonly Message[]) => void
  tool_call: (event: PiToolEvent) => BeforeToolCallResult | undefined
  tool_result: (event: PiToolEvent & Pick<ToolResultMessage, 'content' | 'details' | 'isError'>) => AfterToolCallResult | undefined
}

export interface PiCommand {
  description: string
  handler(): PiCommandResult | Promise<PiCommandResult>
}

export interface PiBrowserExtensionAPI {
  on<K extends keyof PiBrowserEvents>(event: K, handler: PiBrowserEvents[K]): void
  registerTool<TParameters extends object, TDetails>(tool: AgentTool<TParameters, TDetails>): void
  registerCommand(name: string, command: PiCommand): void
}

export interface PiBrowserExtension {
  id: string
  name: string
  description: string
  version: number
  tools: readonly string[]
  commands: readonly { name: string; description: string }[]
  source: string
  register(api: PiBrowserExtensionAPI): void
}
