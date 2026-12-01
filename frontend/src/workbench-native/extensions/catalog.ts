import {
  boundedText, record, validateConnectorResource, validateExtensionPath, validateNativePlugin, validateProjectInstructions,
} from './definitions'
import type { NativeConnectorResource, NativeExtensionGrant, NativeExtensionSelection, NativePlugin } from './definitions'

export type { NativeExtensionGrant, NativeExtensionSelection } from './definitions'

const catalogPrefix = 'hahacode-workbench-extensions-v1:'
const maximumCatalogBytes = 768 * 1024
const maximumInstalledPlugins = 16
const maximumSessionOptions = 256

const builtins = [
  validateNativePlugin({ schema: 1, id: 'builtin-html', version: 1, name: 'HTML 交付', description: '生成、检查并交付可以在浏览器中打开的 HTML 文件。',
    hooks: [{ stage: 'tool-settled', action: 'verify-read-result', tool: 'parallel_read_files' }],
    capabilities: ['workspace-read-batch'], skills: [{ name: 'html-delivery', description: '生成可运行的 HTML 页面或浏览器小游戏。',
      instructions: 'Create a self-contained HTML file with all styles and code inline. Do not rely on a remote asset. Read back key sections to confirm the implementation and use deliver_files to deliver the verified version. Describe any verification which could not run.', files: {} }] }, true),
  validateNativePlugin({ schema: 1, id: 'builtin-workbook', version: 1, name: '工作簿交付', description: '按用户提供的数据和模板创建、检查并交付工作簿。',
    capabilities: ['workspace-read-batch'], skills: [{ name: 'workbook-delivery', description: '按模板创建工作簿和所需图表，检查后交付。',
      instructions: 'Use read_xlsx to inspect the supplied template. Build the requested data with create_xlsx or edit_xlsx. Use charts to create native Excel bar or line charts, giving the sheet-local data range, an optional category range, a title, and a free cell anchor. Read the final sheet, check values and the chart verification receipt, and deliver the exact final version. Explain unsupported chart requirements.', files: {} }] }, true),
  validateNativePlugin({ schema: 1, id: 'builtin-readonly-mcp', version: 1, name: '只读资源连接器', description: '读取用户明确选中的 MCP 资源。',
    capabilities: ['mcp-resources'], skills: [] }, true),
]

export function listBuiltinExtensions(): NativePlugin[] {
  return structuredClone(builtins)
}

interface InstalledPlugin {
  plugin: NativePlugin
  revision: string
  enabled: boolean
  sessions: Record<string, boolean>
}

interface ProjectSettings {
  name: string
  path: string
  revision: string
  instructions: Record<string, string>
}

export interface NativeConnectorSettings {
  id: string
  revision: string
  sessionId: string
  name: string
  endpoint: string
  resources: NativeConnectorResource[]
}

export interface NativeExtensionCatalog {
  plugins: InstalledPlugin[]
  projects: Record<string, ProjectSettings>
  connector?: NativeConnectorSettings
}

function validAccount(userId: number) {
  return Number.isSafeInteger(userId) && userId > 0
}

function validSessionId(sessionId: string) {
  return /^[a-zA-Z0-9_-]{1,128}$/.test(sessionId) && !['__proto__', 'constructor', 'prototype'].includes(sessionId)
}

function accountKey(userId: number) {
  if (!validAccount(userId)) throw new Error('请选择有效的工作台账号。')
  return catalogPrefix + userId
}

function validatePluginRecord(plugin: unknown): NativePlugin {
  const source = record(plugin)
  if (typeof source.id === 'string' && source.id.startsWith('builtin-')) {
    const builtin = builtins.find(candidate => candidate.id === source.id && candidate.version === source.version)
    if (!builtin) throw new Error('当前版本的内置插件不可用。')
    return builtin
  }
  return validateNativePlugin({ ...source, schema: 1 })
}

export function validateConnectorEndpoint(endpoint: string): string {
  const url = new URL(boundedText(endpoint, 2048, '连接器地址'))
  const host = url.hostname.toLowerCase()
  if (url.protocol !== 'https:' || url.username || url.password || url.hash || url.search || url.port ||
      !/^(?:[a-z\d-]+\.)+[a-z][a-z\d-]+$/i.test(host) || /\.(?:localhost|local|internal|lan|home|test|invalid)$/i.test(host)) {
    throw new Error('请选择公开的 HTTPS MCP 地址。地址中不能包含凭据、查询参数或片段。')
  }
  return url.href
}

function validateConnector(value: unknown): NativeConnectorSettings {
  const item = record(value)
  const sessionId = boundedText(item.sessionId, 128, '会话')
  if (!validSessionId(sessionId) || !Array.isArray(item.resources) || !item.resources.length || item.resources.length > 24) {
    throw new Error('请选择此会话允许读取的资源。')
  }
  const resources = item.resources.map(validateConnectorResource)
  if (new Set(resources.map(resource => resource.uri)).size !== resources.length) throw new Error('连接器资源地址重复。')
  return {
    id: boundedText(item.id, 128, '连接 ID'), revision: boundedText(item.revision, 128, '授权版本'), sessionId,
    endpoint: validateConnectorEndpoint(boundedText(item.endpoint, 2048, '连接器地址')),
    name: boundedText(item.name, 120, '连接器名称'), resources,
  }
}

function validateProject(value: unknown): ProjectSettings {
  const item = record(value)
  const path = typeof item.path === 'string' ? item.path : ''
  if (path) validateExtensionPath(path)
  return {
    name: boundedText(item.name, 120, '项目名称'), revision: boundedText(item.revision, 128, '项目授权版本'),
    path, instructions: validateProjectInstructions(record(item.instructions)),
  }
}

export function readNativeExtensionCatalog(userId: number): NativeExtensionCatalog {
  const empty = (): NativeExtensionCatalog => ({ plugins: [], projects: Object.create(null) as Record<string, ProjectSettings> })
  const raw = localStorage.getItem(accountKey(userId))
  if (!raw || raw.length > maximumCatalogBytes) return empty()
  try {
    const saved = record(JSON.parse(raw))
    if (saved.schema !== 1 || !Array.isArray(saved.plugins) || saved.plugins.length > maximumInstalledPlugins) return empty()
    const catalog = empty()
    const seen = new Set<string>()
    for (const value of saved.plugins) {
      try {
        const entry = record(value)
        const plugin = validatePluginRecord(entry.plugin)
        if (seen.has(plugin.id)) continue
        const sessions = Object.create(null) as Record<string, boolean>
        for (const [session, enabled] of Object.entries(record(entry.sessions)).slice(0, maximumSessionOptions)) {
          if (validSessionId(session) && typeof enabled === 'boolean') sessions[session] = enabled
        }
        catalog.plugins.push({ plugin, revision: boundedText(entry.revision, 128, '授权版本'), enabled: entry.enabled === true, sessions })
        seen.add(plugin.id)
      } catch { /* An unsupported installed package cannot grant any capability. */ }
    }
    for (const [session, project] of Object.entries(record(saved.projects)).slice(0, maximumSessionOptions)) {
      if (!validSessionId(session)) continue
      try { catalog.projects[session] = validateProject(project) } catch { /* Keep other project settings. */ }
    }
    if (saved.connector) {
      try { catalog.connector = validateConnector(saved.connector) } catch { /* An invalid connector remains disconnected. */ }
    }
    return catalog
  } catch { return empty() }
}

async function editCatalog(userId: number, edit: (catalog: NativeExtensionCatalog) => void): Promise<void> {
  const key = accountKey(userId)
  const update = () => {
    const existing = readNativeExtensionCatalog(userId)
    edit(existing)
    const stored = boundedText(JSON.stringify({ schema: 1, ...existing }), maximumCatalogBytes, '已安装扩展')
    localStorage.setItem(key, stored)
  }
  if (navigator.locks && typeof navigator.locks.request === 'function') await navigator.locks.request(key, update)
  else update()
}

export async function installNativePlugin(userId: number, incoming: NativePlugin): Promise<void> {
  const plugin = validatePluginRecord(incoming)
  await editCatalog(userId, catalog => {
    const existing = catalog.plugins.find(entry => entry.plugin.id === plugin.id)
    if (existing && plugin.version <= existing.plugin.version) throw new Error('已安装相同或更新的版本。')
    if (!existing && catalog.plugins.length >= maximumInstalledPlugins) throw new Error('已安装插件数量达到上限。')
    const changed = !!existing && plugin.capabilities.some(capability => !existing.plugin.capabilities.includes(capability))
    const entry = { plugin, revision: crypto.randomUUID(), enabled: !!existing?.enabled && !changed, sessions: changed ? {} : existing?.sessions ?? {} }
    if (existing) Object.assign(existing, entry)
    else catalog.plugins.push(entry)
  })
}

export function removeNativePlugin(userId: number, pluginId: string): Promise<void> {
  return editCatalog(userId, catalog => {
    catalog.plugins = catalog.plugins.filter(entry => entry.plugin.id !== pluginId)
    if (pluginId === 'builtin-readonly-mcp') catalog.connector = undefined
  })
}

export function setNativePluginEnabled(userId: number, pluginId: string, enabled: boolean, sessionId?: string): Promise<void> {
  return editCatalog(userId, catalog => {
    const entry = catalog.plugins.find(item => item.plugin.id === pluginId)
    if (!entry) throw new Error('请先安装插件。')
    if (sessionId === undefined) {
      if (entry.enabled !== enabled && !enabled) entry.revision = crypto.randomUUID()
      entry.enabled = enabled
    } else {
      if (!validSessionId(sessionId)) throw new Error('请先打开一条对话。')
      if (enabled) {
        if (Object.keys(entry.sessions).length >= maximumSessionOptions && !entry.sessions[sessionId]) {
          throw new Error('会话启用记录达到上限。')
        }
        entry.sessions[sessionId] = true
      } else {
        if (entry.sessions[sessionId]) entry.revision = crypto.randomUUID()
        delete entry.sessions[sessionId]
      }
    }
  })
}

export function setNativeProject(userId: number, sessionId: string, project: Omit<ProjectSettings, 'revision'> | undefined): Promise<void> {
  if (!validSessionId(sessionId)) throw new Error('请先打开一条对话。')
  return editCatalog(userId, catalog => {
    if (project) {
      if (Object.keys(catalog.projects).length >= maximumSessionOptions && !catalog.projects[sessionId]) throw new Error('已授权项目数量达到上限。')
      catalog.projects[sessionId] = validateProject({ ...project, revision: crypto.randomUUID() })
    } else delete catalog.projects[sessionId]
  })
}

export function setNativeConnector(userId: number, connector?: NativeConnectorSettings): Promise<void> {
  return editCatalog(userId, catalog => {
    catalog.connector = connector && validateConnector(connector)
  })
}

function grantFor(userId: number, sessionId: string, kind: NativeExtensionGrant['kind'], id: string, revision: string): NativeExtensionGrant {
  return { userId, sessionId, kind, id, revision }
}

export function selectNativeExtensions(userId: number, sessionId: string): NativeExtensionSelection | undefined {
  if (!validSessionId(sessionId)) return
  const catalog = readNativeExtensionCatalog(userId)
  const plugins = catalog.plugins.filter(entry => entry.enabled && entry.sessions[sessionId]).map(({ plugin, revision }) => ({
    plugin, grant: grantFor(userId, sessionId, 'plugin', plugin.id, revision),
  }))
  const project = catalog.projects[sessionId]
  const connector = catalog.connector?.sessionId === sessionId && plugins.some(entry => entry.plugin.capabilities.includes('mcp-resources'))
    ? catalog.connector : undefined
  if (!plugins.length && !project) return
  const selection: NativeExtensionSelection = {
    userId, sessionId, plugins,
    ...(project && { project: { name: project.name, path: project.path, instructions: project.instructions, grant: grantFor(userId, sessionId, 'project', sessionId, project.revision) } }),
    ...(connector && { connector: { name: connector.name,
      resources: connector.resources.map(({ uri, name, mimeType }) => ({ uri, name, ...(mimeType && { mimeType }) })),
      grant: grantFor(userId, sessionId, 'connector', connector.id, connector.revision) } }),
  }
  boundedText(JSON.stringify(selection), 224 * 1024, '本轮扩展内容')
  return selection
}

export function isNativeExtensionGrantActive(grant: NativeExtensionGrant): boolean {
  if (!validAccount(grant.userId) || !validSessionId(grant.sessionId)) return false
  const catalog = readNativeExtensionCatalog(grant.userId)
  const enabled = catalog.plugins.filter(entry => entry.enabled && entry.sessions[grant.sessionId])
  switch (grant.kind) {
    case 'plugin': return enabled.some(entry => entry.plugin.id === grant.id && entry.revision === grant.revision)
    case 'project': return grant.id === grant.sessionId && catalog.projects[grant.sessionId]?.revision === grant.revision
    case 'connector': return catalog.connector?.id === grant.id && catalog.connector.revision === grant.revision &&
      catalog.connector.sessionId === grant.sessionId && enabled.some(entry => entry.plugin.capabilities.includes('mcp-resources'))
  }
}
