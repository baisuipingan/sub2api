import type { AgentTool, AfterToolCallContext, BeforeToolCallContext } from '@earendil-works/pi-agent-core'
import type { Message } from '@earendil-works/pi-ai'
import type { NativeExtensionGrant, NativeExtensionSelection } from '../definitions'
import type { PiBrowserEvents, PiBrowserExtension, PiCommand } from './api'
import { piBrowserExtensions } from './registry'

type Authorized = (grant: NativeExtensionGrant, signal?: AbortSignal) => boolean | Promise<boolean>
type Handlers = { [K in keyof PiBrowserEvents]: Array<PiBrowserEvents[K]> }

interface HostOptions {
  selection?: NativeExtensionSelection
  userId: number
  sessionId: string
  branch: readonly Message[]
  authorized: Authorized
  reservedTools?: readonly AgentTool[]
}

function loadModule(module: PiBrowserExtension, grant: NativeExtensionGrant, names: Set<string>, commandNames: Set<string>) {
  const handlers: Handlers = { session_start: [], session_tree: [], tool_call: [], tool_result: [] }
  const tools: AgentTool[] = []
  const commands = new Map<string, PiCommand>()
  module.register({
    on(event, handler) { handlers[event].push(handler) },
    registerTool(tool) {
      if (!module.tools.includes(tool.name) || names.has(tool.name)) throw new Error('Pi 插件工具注册冲突。')
      names.add(tool.name)
      tools.push(tool)
    },
    registerCommand(name, command) {
      if (!module.commands.some(item => item.name === name) || commandNames.has(name)) throw new Error('Pi 插件命令注册冲突。')
      commandNames.add(name)
      commands.set(name, command)
    },
  })
  return { handlers, tools, commands, grant }
}

export function activatePiBrowserExtensions(options: HostOptions) {
  const { selection, branch, authorized, userId, sessionId } = options
  if (selection && (selection.userId !== userId || selection.sessionId !== sessionId)) throw new Error('Pi 插件授权与当前对话不匹配。')
  const names = new Set(options.reservedTools?.map(tool => tool.name))
  const commandNames = new Set<string>()
  const modules = piBrowserExtensions.flatMap(module => {
    const selected = selection?.plugins.find(item => item.plugin.id === module.id && item.plugin.version === module.version)
    if (!selected) return []
    const { grant } = selected
    if (grant.kind !== 'plugin' || grant.id !== module.id || grant.userId !== userId || grant.sessionId !== sessionId) {
      throw new Error('Pi 插件授权与当前对话不匹配。')
    }
    return [loadModule(module, grant, names, commandNames)]
  })
  const tools = modules.flatMap(module => module.tools.map(tool => ({
    ...tool,
    async execute(id, args, signal, onUpdate) {
      await requireGrant(module.grant, signal)
      return tool.execute(id, args, signal, onUpdate)
    },
  } satisfies AgentTool)))
  const ownTool = (name: string) => modules.find(module => module.tools.some(tool => tool.name === name))

  async function requireGrant(grant: NativeExtensionGrant, signal?: AbortSignal) {
    signal?.throwIfAborted()
    if (!await authorized(grant, signal)) throw new Error('Pi 插件授权已失效。')
    signal?.throwIfAborted()
  }

  for (const module of modules) for (const handler of module.handlers.session_start) handler(branch)

  return {
    tools,
    selectBranch(messages: readonly Message[]) {
      for (const module of modules) for (const handler of module.handlers.session_tree) handler(messages)
    },
    async command(name: string, signal?: AbortSignal) {
      const module = modules.find(item => item.commands.has(name))
      const command = module?.commands.get(name)
      if (!module || !command) throw new Error('请在「插件」中为此对话启用该命令所属的插件。')
      await requireGrant(module.grant, signal)
      const result = await command.handler()
      signal?.throwIfAborted()
      return result
    },
    async beforeToolCall({ toolCall, args }: BeforeToolCallContext, signal?: AbortSignal) {
      const module = ownTool(toolCall.name)
      if (!module) return
      await requireGrant(module.grant, signal)
      for (const handler of module.handlers.tool_call) {
        const result = handler({ toolName: toolCall.name, toolCallId: toolCall.id, input: args })
        if (result?.block) return result
      }
    },
    async afterToolCall({ toolCall, args, result, isError }: AfterToolCallContext, signal?: AbortSignal) {
      const module = ownTool(toolCall.name)
      if (!module?.handlers.tool_result.length || isError) return
      await requireGrant(module.grant, signal)
      // Only the owning plugin sees the result. Handlers compose in registration order.
      const event = { toolName: toolCall.name, toolCallId: toolCall.id, input: args,
        content: result.content, details: result.details, isError }
      const patch = {}
      for (const handler of module.handlers.tool_result) Object.assign(patch, handler({ ...event, ...patch }))
      if (Object.keys(patch).length) return patch
    },
  }
}
