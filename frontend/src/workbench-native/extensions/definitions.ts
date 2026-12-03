export interface NativeSkill {
  name: string
  description: string
  instructions: string
  files: Record<string, string>
  manualOnly?: boolean
  source?: { packageName: string; packageVersion?: string; path: string }
}

export interface NativePlugin {
  id: string
  version: number
  name: string
  description: string
  skills: NativeSkill[]
  capabilities: Array<'mcp-resources'>
  hooks?: NativePluginHook[]
}

export type NativeHookStage = 'turn-started' | 'turn-settled' | 'tool-started' | 'tool-settled'
export type NativePluginHook =
  | { stage: NativeHookStage; action: 'note'; text: string; tool?: string }
  | { stage: 'tool-settled'; action: 'verify-read-result'; tool: 'parallel_read_files' | 'read_connected_resource' }

export interface NativeConnectorResource {
  uri: string
  name: string
  description?: string
  mimeType?: string
}

export interface NativeConnectorTool {
  name: string
  title?: string
  description?: string
  inputSchema: Record<string, unknown>
}

export interface NativeConnectorCall {
  tool: NativeConnectorTool
  arguments: string
  turnId: string
  itemId: string
  endpoint: string
}

export type NativeConnectorCallResult =
  | { status: 'completed' | 'failed'; text: string; requestId?: number }
  | { status: 'uncertain' }

export interface NativeExtensionGrant {
  userId: number
  sessionId: string
  projectId?: string
  pluginRevision?: string
  kind: 'skill' | 'plugin' | 'project' | 'connector'
  id: string
  revision: string
}

export interface NativeExtensionSelection {
  userId: number
  sessionId: string
  plugins: Array<{ plugin: NativePlugin; grant: NativeExtensionGrant }>
  skills?: Array<{ packageId: string; version: number; skills: NativeSkill[]; grant: NativeExtensionGrant }>
  project?: { name: string; path: string; instructions: Record<string, string>; grant: NativeExtensionGrant }
  connector?: { name: string; endpoint?: string; resources: NativeConnectorResource[]; tools?: NativeConnectorTool[]; grant: NativeExtensionGrant }
}

export interface NativeExtensionResource {
  uri: string
  mimeType?: string
  text: string
}

export type NativeExtensionEvent =
  | { type: 'skill-loaded'; name: string; pluginId: string }
  | { type: 'connector-read'; uri: string; status: 'running' | 'completed' | 'failed' }
  | { type: 'connector-call'; name: string; status: 'completed' | 'failed' | 'uncertain' }
  | { type: 'turn-started' | 'turn-settled'; turnId: string }
  | { type: 'tool-started' | 'tool-settled'; turnId: string; toolCallId: string; toolName: string; durationMs?: number }
  | { type: 'hook-settled'; id: string; pluginId: string; label: string; status: 'completed' | 'failed'; durationMs: number }

export const namePattern = /^[a-z0-9]+(?:-[a-z0-9]+)*$/
export function isRetiredNativeDeliveryPlugin(id: string): boolean {
  return id === 'builtin-html' || id === 'builtin-workbook'
}

// The 768 KiB local catalog also needs room for per-turn grants when selected.
export const maximumNativeExtensionSnapshotBytes = 800 * 1024
export const maximumNativeExtensionPackages = 24
export const maximumSkillReferenceBytes = 64 * 1024
const unsafeSegments = new Set(['.', '..', '__proto__', 'constructor', 'prototype'])

export function validateExtensionPath(path: string): string {
  if (path.length > 240 || !path || path.startsWith('/') || /[\\:%?#]/u.test(path) ||
      Array.from(path).some(character => character.charCodeAt(0) < 32 || character.charCodeAt(0) === 127)) {
    throw new Error('扩展文件路径无效。')
  }
  const segments = path.split('/')
  if (segments.length > 16 || segments.some(part => !part || part !== part.trim() || unsafeSegments.has(part))) {
    throw new Error('扩展文件路径无效。')
  }
  return path
}

export function boundedText(value: unknown, maximum: number, label: string, allowEmpty = false): string {
  if (typeof value !== 'string' || (!allowEmpty && !value.trim()) || value.includes('\u0000') ||
      value.length > maximum || new TextEncoder().encode(value).length > maximum) {
    throw new Error(`${label}缺失或超过大小限制。`)
  }
  return value
}

export function record(value: unknown): Record<string, unknown> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) throw new Error('扩展配置格式无效。')
  return value as Record<string, unknown>
}

function validateName(value: unknown): string {
  const name = boundedText(value, 64, '技能或插件标识')
  if (!namePattern.test(name)) throw new Error('技能与插件标识只能使用小写字母、数字和短横线。')
  return name
}

export function validateNativeSkill(value: unknown): NativeSkill {
  const input = record(value)
  const files = Object.create(null) as Record<string, string>
  const entries = Object.entries(record(input.files ?? {}))
  if (entries.length > 24) throw new Error('技能最多包含 24 个引用文件。')
  for (const [path, content] of entries) {
    if (!isSkillResource(path)) throw new Error('技能资源只支持引用资料、文本模板和静态数据。')
    files[validateExtensionPath(path)] = boundedText(content, maximumSkillReferenceBytes, '技能资源', true)
  }
  const source = input.source === undefined ? undefined : record(input.source)
  return {
    name: validateName(input.name), description: boundedText(input.description, 1_024, '技能描述'),
    instructions: boundedText(input.instructions, 24_576, '技能说明'), files,
    ...(input.manualOnly === true && { manualOnly: true }),
    ...(source && { source: {
      packageName: boundedText(source.packageName, 120, 'Pi 包名称'),
      ...(source.packageVersion !== undefined && { packageVersion: boundedText(source.packageVersion, 80, 'Pi 包版本') }),
      path: validateExtensionPath(boundedText(source.path, 240, '技能路径')),
    } }),
  }
}

export function isSkillResource(path: string): boolean {
  return /^(?:references|assets)\/.*\.(?:md|txt|csv|json|html|css)$/i.test(path)
}

const hookStages = ['turn-started', 'turn-settled', 'tool-started', 'tool-settled'] as const
const hookTools = new Set(['load_skill', 'project_guidance', 'read_connected_resource', 'list_connected_resources', 'parallel_read_files',
  'read_text', 'write_text', 'apply_patch', 'deliver_files', 'create_xlsx', 'edit_xlsx', 'read_xlsx', 'create_docx', 'edit_docx', 'read_docx',
  'create_pptx', 'edit_pptx', 'read_pptx', 'template_pptx'])

function validatePluginHooks(value: unknown): NativePluginHook[] | undefined {
  if (value === undefined) return undefined
  if (!Array.isArray(value) || value.length > 8) throw new Error('插件最多声明 8 个钩子。')
  return value.map(item => {
    const hook = record(item)
    if (!hookStages.includes(hook.stage as NativeHookStage)) throw new Error('插件钩子的生命周期无效。')
    const stage = hook.stage as NativeHookStage
    const tool = hook.tool
    const toolStage = stage.startsWith('tool-')
    if (tool !== undefined && (!toolStage || typeof tool !== 'string' || !hookTools.has(tool))) {
      throw new Error('插件钩子声明了不受支持的工具。')
    }
    if (hook.action === 'note') {
      const text = boundedText(hook.text, 240, '钩子提示')
      return { stage, action: 'note', text, ...(typeof tool === 'string' && { tool }) }
    }
    if (hook.action === 'verify-read-result' && stage === 'tool-settled' && (tool === 'parallel_read_files' || tool === 'read_connected_resource')) {
      return { stage, action: 'verify-read-result', tool }
    }
    throw new Error('插件钩子的操作无效。')
  })
}

export function validateNativePlugin(value: unknown, builtin = false): NativePlugin {
  const input = record(value)
  const capabilities = input.capabilities
  if (input.schema !== 1 || typeof input.version !== 'number' || !Number.isSafeInteger(input.version) || input.version < 1 ||
      !Array.isArray(input.skills) || input.skills.length > 12 || !Array.isArray(capabilities) ||
      capabilities.some(value => value !== 'mcp-resources') || (!builtin && capabilities.length > 0)) {
    throw new Error('插件格式或权限无效。')
  }
  const id = validateName(input.id)
  if (!builtin && id.startsWith('builtin-')) throw new Error('请使用不同的插件标识。')
  const skills = input.skills.map(validateNativeSkill)
  const hooks = validatePluginHooks(input.hooks)
  if (new Set(skills.map(skill => skill.name)).size !== skills.length) throw new Error('插件中技能名称重复。')
  const plugin: NativePlugin = {
    id, version: input.version, name: boundedText(input.name, 120, '插件名称'),
    description: boundedText(input.description, 1_024, '插件描述'), skills,
    capabilities: [...new Set<NativePlugin['capabilities'][number]>(capabilities)],
    ...(hooks?.length && { hooks }),
  }
  boundedText(JSON.stringify(plugin), 192 * 1024, '插件包')
  return plugin
}

export function scopedProjectInstructions(project: NonNullable<NativeExtensionSelection['project']>, target: string): string[] {
  const parts = target ? validateExtensionPath(target).split('/') : []
  const directories = ['', ...parts.slice(0, -1).map((_, index) => `${parts.slice(0, index + 1).join('/')}/`)]
  return directories.flatMap(directory => {
    const path = `${directory}AGENTS.md`
    if (!Object.prototype.hasOwnProperty.call(project.instructions, path)) return []
    return [`${path}\n${project.instructions[path]}`]
  })
}

export function validateProjectInstructions(framework: Record<string, unknown>): Record<string, string> {
  const entries = Object.entries(framework)
  if (entries.length > 24) throw new Error('一次最多选择 24 个项目指令文件。')
  const instructions = Object.create(null) as Record<string, string>
  for (const [key, text] of entries) {
    const path = validateExtensionPath(key)
    if (!/(?:^|\/)AGENTS\.md$/.test(path)) throw new Error('项目指令文件名应为 AGENTS.md。')
    instructions[path] = boundedText(text, 12_288, '项目指令')
  }
  boundedText(JSON.stringify(instructions), 96 * 1024, '项目指令总量')
  return instructions
}

export function validateConnectorResource(value: unknown): NativeConnectorResource {
  const item = record(value)
  const uri = boundedText(item.uri, 2_048, '资源地址')
  if (!/^[a-z][a-z0-9+.-]*:/i.test(uri) || /^(?:javascript|data|file|blob):/i.test(uri) ||
      Array.from(uri).some(character => character.charCodeAt(0) < 32)) {
    throw new Error('连接器返回了无效的资源地址。')
  }
  if (uri.includes('://')) {
    const parsed = new URL(uri)
    if (parsed.username || parsed.password) throw new Error('连接器资源地址不能包含凭据。')
  }
  return {
    uri, name: boundedText(item.name, 240, '资源名称'),
    ...(typeof item.description === 'string' && item.description.trim()
      ? { description: boundedText(item.description, 1_024, '资源描述') } : {}),
    ...(typeof item.mimeType === 'string' && item.mimeType.trim()
      ? { mimeType: boundedText(item.mimeType, 128, '资源格式') } : {}),
  }
}

export const maxConnectorArguments = 8_192
export const uncertainConnectorResult = '外部工具执行效果待确认。请检查原服务，避免重复提交。'
export const nativeMCPToolPrefix = 'mcp_call_'

export function isNativeMCPTool(name: string): boolean {
  return /^mcp_call_(?:[1-9]|1[0-2])$/.test(name)
}

export function validateConnectorTool(value: unknown): NativeConnectorTool {
  const item = record(value)
  const name = boundedText(item.name, 128, '连接器工具名')
  if (!/^[A-Za-z0-9_.-]+$/.test(name)) throw new Error('连接器工具名无效。')
  const inputSchema = record(item.inputSchema)
  if (inputSchema.type !== 'object') throw new Error('连接器工具须接受 JSON 对象。')
  boundedText(JSON.stringify(inputSchema), 8_192, '连接器工具参数规范')
  const pending: Array<{ value: unknown; depth: number }> = [{ value: inputSchema, depth: 0 }]
  for (let visited = 0; pending.length; visited++) {
    const node = pending.pop()!
    if (node.depth > 12 || visited >= 512) throw new Error('连接器工具参数规范过于复杂。')
    if (!node.value || typeof node.value !== 'object') continue
    for (const [key, child] of Object.entries(node.value)) {
      if (['$ref', '$dynamicRef', '$recursiveRef', 'pattern', 'patternProperties', '__proto__', 'constructor', 'prototype'].includes(key)) {
        throw new Error('连接器工具参数规范包含当前浏览器不支持的引用或匹配规则。')
      }
      pending.push({ value: child, depth: node.depth + 1 })
    }
  }
  return {
    name, inputSchema,
    ...(typeof item.title === 'string' && item.title.trim() && { title: boundedText(item.title, 240, '连接器工具标题') }),
    ...(typeof item.description === 'string' && item.description.trim() && { description: boundedText(item.description, 1_536, '连接器工具描述') }),
  }
}
