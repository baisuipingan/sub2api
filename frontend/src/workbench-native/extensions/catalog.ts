import {
  boundedText, maximumNativeExtensionPackages, maximumNativeExtensionSnapshotBytes, record, validateConnectorResource, validateConnectorTool, validateExtensionPath, validateNativePlugin, validateProjectInstructions,
} from './definitions'
import type { NativeConnectorResource, NativeConnectorTool, NativeExtensionGrant, NativeExtensionSelection, NativePlugin } from './definitions'
import { piBrowserExtensions } from './pi/registry'
import { legacyDefaultExtensionIds, legacyWorkflowIds, nativeServiceConnectorId, legacyNativeExtensions } from './presets'
import { standaloneAgent } from '@/standalone-agent/mode'

export type { NativeExtensionGrant, NativeExtensionSelection } from './definitions'

const catalogPrefix = 'hahacode-workbench-extensions-v1:'
const maximumCatalogBytes = 768 * 1024
const maximumSessionOptions = 256

const builtins = [
  ...piBrowserExtensions.map(({ id, version, name, description }) =>
    validateNativePlugin({ schema: 1, id, version, name, description, capabilities: [], skills: [] }, true)),
  ...legacyNativeExtensions.map(plugin => validateNativePlugin({ schema: 1, ...plugin }, true)),
]
const retiredIds = new Set([...legacyWorkflowIds, ...piBrowserExtensions.map(plugin => plugin.id)])
const isRetired = (id: string) => retiredIds.has(id)

export function listBuiltinExtensions(): NativePlugin[] {
  return structuredClone(builtins)
}

export type NativeExtensionScope = { kind: 'global' } | { kind: 'projects'; projectIds: string[] }
type StoredScope = NativeExtensionScope | { kind: 'legacy'; sessionIds: string[] }

export function listNativeMarketplaceExtensions(): Array<{ plugin: NativePlugin; kind: 'plugin' | 'skill'; recommended: boolean }> {
  return listBuiltinExtensions().filter(plugin => plugin.id === nativeServiceConnectorId)
    .map(plugin => ({ plugin, kind: 'plugin', recommended: false }))
}

export interface InstalledPlugin {
  plugin: NativePlugin
  revision: string
  enabled: boolean
  sessions: Record<string, boolean>
  scope: StoredScope
  skillsOnly: boolean
  skillEnabled: boolean
  skillRevision?: string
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
  tools?: NativeConnectorTool[]
}

export interface NativeExtensionCatalog {
  plugins: InstalledPlugin[]
  projects: Record<string, ProjectSettings>
  connector?: NativeConnectorSettings
  removedDefaults: string[]
}

function validAccount(userId: number) {
  return Number.isSafeInteger(userId) && userId > 0
}

function validSessionId(sessionId: string) {
  return /^[a-zA-Z0-9_-]{1,128}$/.test(sessionId) && !['__proto__', 'constructor', 'prototype'].includes(sessionId)
}

function readScope(value: unknown, sessions: Record<string, boolean>, skillsOnly: boolean): StoredScope {
  if (value === undefined) {
    if (skillsOnly) return { kind: 'global' }
    return { kind: 'legacy', sessionIds: Object.keys(sessions).filter(id => sessions[id] === true) }
  }
  const scope = record(value)
  if (scope.kind === 'global') return { kind: 'global' }
  const field = scope.kind === 'projects' ? scope.projectIds : scope.sessionIds
  if (!Array.isArray(field) || field.length > maximumSessionOptions ||
      field.some(id => typeof id !== 'string' || !validSessionId(id))) throw new Error('扩展使用范围无效。')
  const ids: string[] = [...new Set<string>(field)].sort()
  if (scope.kind === 'projects' && ids.length) return { kind: 'projects', projectIds: ids }
  if (scope.kind === 'legacy') return { kind: 'legacy', sessionIds: ids }
  throw new Error('请选择至少一个项目。')
}

function scopeMatches(scope: StoredScope, sessionId?: string, projectId?: string): boolean {
  switch (scope.kind) {
    case 'global': return true
    case 'projects': return !!projectId && scope.projectIds.includes(projectId)
    case 'legacy': return !!sessionId && scope.sessionIds.includes(sessionId)
  }
}

export function isNativePluginEnabledFor(entry: InstalledPlugin | undefined, sessionId?: string, projectId?: string): boolean {
  return !!entry?.enabled && !entry.skillsOnly && scopeMatches(entry.scope, sessionId, projectId)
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

function isStandaloneSkill(plugin: NativePlugin): boolean {
  const skill = plugin.skills[0]
  if (legacyWorkflowIds.has(plugin.id)) return !!skill
  return !!skill && plugin.version === 1 && plugin.skills.length === 1 && !plugin.capabilities.length && !plugin.hooks?.length &&
    plugin.id === skill.name && plugin.name === skill.name && plugin.description === skill.description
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
  const inputTools = item.tools ?? []
  if (!validSessionId(sessionId) || !Array.isArray(item.resources) || !Array.isArray(inputTools) ||
      (!item.resources.length && !inputTools.length) || item.resources.length > 24 || inputTools.length > 12) {
    throw new Error('请选择此会话允许使用的资源或工具。')
  }
  const resources = item.resources.map(validateConnectorResource)
  const tools = inputTools.map(validateConnectorTool)
  if (new Set(resources.map(resource => resource.uri)).size !== resources.length) throw new Error('连接器资源地址重复。')
  if (new Set(tools.map(tool => tool.name)).size !== tools.length) throw new Error('连接器工具名重复。')
  return {
    id: boundedText(item.id, 128, '连接 ID'), revision: boundedText(item.revision, 128, '授权版本'), sessionId,
    endpoint: validateConnectorEndpoint(boundedText(item.endpoint, 2048, '连接器地址')),
    name: boundedText(item.name, 120, '连接器名称'), resources, ...(tools.length && { tools }),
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

function readStoredCatalog(userId: number): NativeExtensionCatalog {
  const empty = (): NativeExtensionCatalog => ({ plugins: [], projects: Object.create(null) as Record<string, ProjectSettings>, removedDefaults: [] })
  const raw = localStorage.getItem(accountKey(userId))
  if (!raw) return empty()
  if (raw.length > maximumCatalogBytes) return empty()
  try {
    const saved = record(JSON.parse(raw))
    if (saved.schema !== 1 || !Array.isArray(saved.plugins) || saved.plugins.length > maximumNativeExtensionPackages + retiredIds.size) return empty()
    const catalog = empty()
    if (Array.isArray(saved.removedDefaults)) {
      catalog.removedDefaults = [...new Set(saved.removedDefaults.filter((id): id is string => typeof id === 'string' && legacyDefaultExtensionIds.has(id)))]
    }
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
        const skillRevision = entry.skillRevision === undefined ? undefined : boundedText(entry.skillRevision, 128, '技能授权版本')
        const skillsOnly = legacyWorkflowIds.has(plugin.id) && !!plugin.skills.length || (entry.skillsOnly !== false && isStandaloneSkill(plugin))
        // Older standalone builds implicitly seeded the retired workflows.
        const bundledLegacy = entry.scope === undefined && standaloneAgent && isRetired(plugin.id) && legacyDefaultExtensionIds.has(plugin.id)
        catalog.plugins.push({
          plugin, sessions, revision: boundedText(entry.revision, 128, '授权版本'),
          enabled: !skillsOnly && (entry.enabled === true || bundledLegacy),
          skillsOnly, scope: bundledLegacy ? { kind: 'global' } : readScope(entry.scope, sessions, skillsOnly),
          skillEnabled: !!skillRevision && !!plugin.skills.length && entry.skillEnabled === true,
          skillRevision,
        })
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

export function readNativeExtensionCatalog(userId: number): NativeExtensionCatalog {
  const catalog = readStoredCatalog(userId)
  return { ...catalog, plugins: catalog.plugins.filter(entry => !isRetired(entry.plugin.id)) }
}

function assertInstallable(pluginId: string) {
  if (isRetired(pluginId)) throw new Error('此扩展已并入工作台或已下架。')
}

function assertCapacity(catalog: NativeExtensionCatalog) {
  if (catalog.plugins.filter(entry => !isRetired(entry.plugin.id)).length >= maximumNativeExtensionPackages) {
    throw new Error('已安装扩展数量达到上限。')
  }
}

async function editCatalog(userId: number, edit: (catalog: NativeExtensionCatalog) => void): Promise<void> {
  const key = accountKey(userId)
  const update = () => {
    const existing = readStoredCatalog(userId)
    edit(existing)
    const stored = boundedText(JSON.stringify({ schema: 1, ...existing }), maximumCatalogBytes, '已安装扩展')
    localStorage.setItem(key, stored)
  }
  if (navigator.locks && typeof navigator.locks.request === 'function') await navigator.locks.request(key, update)
  else update()
}

export async function installNativePlugin(userId: number, incoming: NativePlugin): Promise<void> {
  const plugin = validatePluginRecord(incoming)
  assertInstallable(plugin.id)
  await editCatalog(userId, catalog => {
    const existing = catalog.plugins.find(entry => entry.plugin.id === plugin.id)
    if (existing && plugin.version <= existing.plugin.version) throw new Error('已安装相同或更新的版本。')
    if (!existing) assertCapacity(catalog)
    const changed = !!existing && plugin.capabilities.some(capability => !existing.plugin.capabilities.includes(capability))
    const skillsOnly = existing?.skillsOnly === true
    const skillRevision = skillsOnly || existing?.skillRevision ? crypto.randomUUID() : undefined
    const entry: InstalledPlugin = {
      plugin, revision: crypto.randomUUID(), enabled: !skillsOnly && (existing?.enabled ?? true) && !changed,
      sessions: changed ? {} : existing?.sessions ?? {}, scope: existing?.scope ?? { kind: 'global' },
      skillsOnly, skillEnabled: (existing?.skillEnabled ?? skillsOnly) && !!plugin.skills.length,
      skillRevision,
    }
    catalog.removedDefaults = catalog.removedDefaults.filter(id => id !== plugin.id)
    if (existing) Object.assign(existing, entry)
    else catalog.plugins.push(entry)
  })
}

function updateSkill(catalog: NativeExtensionCatalog, pluginId: string, enabled: boolean | undefined, plugin?: NativePlugin) {
  assertInstallable(pluginId)
  const entry = catalog.plugins.find(item => item.plugin.id === pluginId)
  if (!entry) {
    if (!plugin) throw new Error('请先安装技能。')
    assertCapacity(catalog)
    catalog.plugins.push({
      plugin, revision: crypto.randomUUID(), enabled: false, sessions: {}, scope: { kind: 'global' },
      skillsOnly: true, skillEnabled: enabled ?? true, skillRevision: crypto.randomUUID(),
    })
    catalog.removedDefaults = catalog.removedDefaults.filter(id => id !== plugin.id)
    return
  }
  if (!entry.plugin.skills.length) throw new Error('此扩展没有可启用的技能。')
  if (plugin && !entry.skillsOnly) throw new Error('已有同名的插件，请为导入的技能使用其他名称。')
  if (plugin && plugin.skills[0]?.source?.packageName !== entry.plugin.skills[0]?.source?.packageName) {
    throw new Error(`已有同名的技能「${plugin.name}」，请先检查已安装的来源。`)
  }
  const replaced = plugin !== undefined && JSON.stringify(plugin) !== JSON.stringify(entry.plugin)
  if (replaced) entry.plugin = plugin
  const nextEnabled = enabled ?? (entry.skillRevision ? entry.skillEnabled : true)
  // Old in-progress turns could still have captured the skill under the plugin grant.
  if (!entry.skillRevision) entry.revision = crypto.randomUUID()
  if (!entry.skillRevision || entry.skillEnabled !== nextEnabled || replaced) entry.skillRevision = crypto.randomUUID()
  entry.skillEnabled = nextEnabled
}

export function setNativeSkillEnabled(userId: number, pluginId: string, enabled: boolean | undefined, incoming?: NativePlugin): Promise<void> {
  const plugin = incoming && validatePluginRecord(incoming)
  if (plugin && (plugin.id !== pluginId || !isStandaloneSkill(plugin))) throw new Error('请选择有效的技能包。')
  return editCatalog(userId, catalog => updateSkill(catalog, pluginId, enabled, plugin))
}

export async function importNativeSkills(userId: number, incoming: NativePlugin[]): Promise<void> {
  const plugins = incoming.map(validatePluginRecord)
  if (!plugins.length || plugins.length > maximumNativeExtensionPackages || !plugins.every(isStandaloneSkill) ||
      new Set(plugins.map(plugin => plugin.id)).size !== plugins.length) throw new Error('导入的技能数量或名称无效。')
  await editCatalog(userId, catalog => {
    for (const plugin of plugins) {
      updateSkill(catalog, plugin.id, undefined, plugin)
    }
  })
}

export function removeNativeSkill(userId: number, pluginId: string): Promise<void> {
  return editCatalog(userId, catalog => {
    const entry = catalog.plugins.find(item => item.plugin.id === pluginId)
    if (!entry) return
    if (!entry.skillsOnly) throw new Error('只能移除自行导入的独立技能。')
    catalog.plugins = catalog.plugins.filter(item => item !== entry)
    if (legacyDefaultExtensionIds.has(pluginId) && !catalog.removedDefaults.includes(pluginId)) catalog.removedDefaults.push(pluginId)
  })
}

export function removeNativePlugin(userId: number, pluginId: string): Promise<void> {
  return editCatalog(userId, catalog => {
    catalog.plugins = catalog.plugins.filter(entry => entry.plugin.id !== pluginId)
    if (legacyDefaultExtensionIds.has(pluginId) && !catalog.removedDefaults.includes(pluginId)) catalog.removedDefaults.push(pluginId)
    if (pluginId === nativeServiceConnectorId) catalog.connector = undefined
  })
}

export function setNativePluginScope(userId: number, pluginId: string, scope: NativeExtensionScope): Promise<void> {
  const validated = readScope(scope, {}, false)
  if (validated.kind === 'legacy') throw new Error('请选择全局或指定项目。')
  return editCatalog(userId, catalog => {
    const entry = catalog.plugins.find(item => item.plugin.id === pluginId)
    if (!entry) throw new Error('请先安装扩展。')
    if (JSON.stringify(entry.scope) === JSON.stringify(validated)) return
    entry.scope = validated
    entry.sessions = {}
    entry.revision = crypto.randomUUID()
    if (entry.skillRevision) entry.skillRevision = crypto.randomUUID()
  })
}

export function setNativePluginEnabled(userId: number, pluginId: string, enabled: boolean): Promise<void> {
  return editCatalog(userId, catalog => {
    const entry = catalog.plugins.find(item => item.plugin.id === pluginId)
    if (!entry) throw new Error('请先安装插件。')
    if (entry.skillsOnly) {
      updateSkill(catalog, pluginId, enabled)
      return
    }
    const promotingUnscopedLegacy = enabled && entry.scope.kind === 'legacy' && entry.scope.sessionIds.length === 0
    if (entry.enabled === enabled && !promotingUnscopedLegacy) return
    if (promotingUnscopedLegacy) entry.scope = { kind: 'global' }
    entry.enabled = enabled
    entry.revision = crypto.randomUUID()
    if (entry.skillRevision) entry.skillRevision = crypto.randomUUID()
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

function grantFor(userId: number, sessionId: string, kind: NativeExtensionGrant['kind'], id: string, revision: string, projectId?: string): NativeExtensionGrant {
  return { userId, sessionId, kind, id, revision, ...(projectId && { projectId }) }
}

export function selectNativeExtensions(userId: number, sessionId: string, projectId?: string): NativeExtensionSelection | undefined {
  if (!validSessionId(sessionId)) return
  const catalog = readNativeExtensionCatalog(userId)
  const enabledPlugins = catalog.plugins.filter(entry => isNativePluginEnabledFor(entry, sessionId, projectId))
  const plugins = enabledPlugins.map(({ plugin, revision, scope }) => ({
    plugin: { ...plugin, skills: [] }, grant: grantFor(userId, sessionId, 'plugin', plugin.id, revision,
      scope.kind === 'projects' ? projectId : undefined),
  }))
  const skills = catalog.plugins.flatMap(entry => {
    const enabled = entry.skillsOnly
      ? entry.skillEnabled && scopeMatches(entry.scope, sessionId, projectId)
      : enabledPlugins.includes(entry) && (entry.skillRevision === undefined || entry.skillEnabled)
    if (!enabled || !entry.plugin.skills.length) return []
    const { id: packageId, version, skills } = entry.plugin
    return [{ packageId, version, skills, grant: grantFor(userId, sessionId, 'skill', packageId, entry.skillRevision ?? entry.revision,
      entry.scope.kind === 'projects' ? projectId : undefined) }]
  })
  const project = catalog.projects[sessionId]
  const connectorPlugin = enabledPlugins.find(entry => entry.plugin.capabilities.includes('mcp-resources'))
  const connector = catalog.connector?.sessionId === sessionId && connectorPlugin
    ? catalog.connector : undefined
  if (!plugins.length && !skills.length && !project) return
  const selection: NativeExtensionSelection = {
    userId, sessionId, plugins, skills,
    ...(project && { project: { name: project.name, path: project.path, instructions: project.instructions, grant: grantFor(userId, sessionId, 'project', sessionId, project.revision) } }),
    ...(connector && { connector: { name: connector.name,
      resources: connector.resources.map(({ uri, name, mimeType }) => ({ uri, name, ...(mimeType && { mimeType }) })),
      ...(connector.tools?.length && { tools: connector.tools, endpoint: connector.endpoint }),
      grant: { ...grantFor(userId, sessionId, 'connector', connector.id, connector.revision, connectorPlugin?.scope.kind === 'projects' ? projectId : undefined),
        pluginRevision: connectorPlugin?.revision } } }),
  }
  boundedText(JSON.stringify(selection), maximumNativeExtensionSnapshotBytes, '本轮扩展内容')
  return selection
}

export function isNativeExtensionGrantActive(grant: NativeExtensionGrant, projectId?: string): boolean {
  if (!validAccount(grant.userId) || !validSessionId(grant.sessionId)) return false
  const catalog = isRetired(grant.id) ? readStoredCatalog(grant.userId) : readNativeExtensionCatalog(grant.userId)
  if (standaloneAgent && isRetired(grant.id) && legacyDefaultExtensionIds.has(grant.id) &&
      grant.revision === 'bundled-v1' && !grant.projectId && !catalog.removedDefaults.includes(grant.id) &&
      !catalog.plugins.some(entry => entry.plugin.id === grant.id)) {
    // Only recovery of an already captured turn can present this old grant.
    const historic = builtins.find(plugin => plugin.id === grant.id)
    return grant.kind === (historic?.skills.length ? 'skill' : 'plugin')
  }
  const scopeIsCurrent = (entry: InstalledPlugin) => scopeMatches(entry.scope, grant.sessionId, projectId) &&
    grant.projectId === (entry.scope.kind === 'projects' ? projectId : undefined)
  const enabled = catalog.plugins.filter(entry => entry.enabled && !entry.skillsOnly && scopeIsCurrent(entry))
  switch (grant.kind) {
    case 'skill': {
      const entry = catalog.plugins.find(item => item.plugin.id === grant.id && item.plugin.skills.length)
      if (!entry || !scopeIsCurrent(entry) || !(entry.skillsOnly ? entry.skillEnabled : entry.enabled &&
          (entry.skillRevision === undefined || entry.skillEnabled))) return false
      return (entry.skillRevision ?? entry.revision) === grant.revision
    }
    case 'plugin': return enabled.some(entry => entry.plugin.id === grant.id && entry.revision === grant.revision)
    case 'project': return grant.id === grant.sessionId && catalog.projects[grant.sessionId]?.revision === grant.revision
    case 'connector': return catalog.connector?.id === grant.id && catalog.connector.revision === grant.revision &&
      catalog.connector.sessionId === grant.sessionId && enabled.some(entry => entry.plugin.capabilities.includes('mcp-resources') &&
        (entry.revision === grant.pluginRevision || (grant.pluginRevision === undefined && entry.scope.kind === 'legacy')))
  }
}
