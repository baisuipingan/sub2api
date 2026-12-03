import { beforeEach, expect, it, vi } from 'vitest'
import {
  importNativeSkills, installNativePlugin, isNativeExtensionGrantActive, listBuiltinExtensions,
  listNativeMarketplaceExtensions, readNativeExtensionCatalog, selectNativeExtensions, setNativePluginEnabled, setNativePluginScope,
} from './catalog'
import type { NativeExtensionGrant } from './definitions'
import { nativeServiceConnectorId } from './presets'
import { createNativeExtensionsRuntime } from './runtime'

vi.mock('@/standalone-agent/mode', () => ({ standaloneAgent: true }))

const account = 72
const session = 'old-conversation'
const key = 'hahacode-workbench-extensions-v1:' + account
const builtin = (id: string) => listBuiltinExtensions().find(plugin => plugin.id === id)!

beforeEach(() => localStorage.clear())

it('offers the connector without installing or enabling extensions for a new account', async () => {
  expect(listNativeMarketplaceExtensions().map(entry => entry.plugin.id)).toEqual([nativeServiceConnectorId])
  expect(readNativeExtensionCatalog(account).plugins).toEqual([])
  expect(selectNativeExtensions(account, session)).toBeUndefined()
  await expect(installNativePlugin(account, builtin('builtin-systematic-debugging'))).rejects.toThrow('已并入')
  await expect(installNativePlugin(account, builtin('builtin-pi-todo'))).rejects.toThrow('已下架')
})

it('retires old menu entries while preserving explicit imports, scope and captured legacy grants', async () => {
  const legacy = builtin('builtin-systematic-debugging')
  const example = builtin('builtin-pi-todo')
  localStorage.setItem(key, JSON.stringify({ schema: 1, projects: {}, plugins: [
    { plugin: legacy, revision: 'saved-core', enabled: false, skillRevision: 'old-skill', skillEnabled: true, sessions: {}, scope: { kind: 'global' } },
    { plugin: example, revision: 'old-pi', enabled: true, sessions: { [session]: true } },
  ] }))
  expect(readNativeExtensionCatalog(account).plugins).toEqual([])
  expect(selectNativeExtensions(account, session)).toBeUndefined()
  const grant = { userId: account, sessionId: session, kind: 'skill', id: legacy.id, revision: 'old-skill' } satisfies NativeExtensionGrant
  const piGrant = { ...grant, kind: 'plugin', id: example.id, revision: 'old-pi' } satisfies NativeExtensionGrant
  expect(isNativeExtensionGrantActive(grant)).toBe(true)
  expect(isNativeExtensionGrantActive(piGrant)).toBe(true)
  expect(isNativeExtensionGrantActive({ ...piGrant, sessionId: 'another-conversation' })).toBe(false)

  const skill = { name: 'team-report', description: 'Format a team report.', instructions: 'Use the saved team template.', files: {} }
  await importNativeSkills(account, [{ id: skill.name, name: skill.name, version: 1, description: skill.description, capabilities: [], skills: [skill] }])
  const options = { userId: account, sessionId: session, checkGrant: (grant: NativeExtensionGrant) => isNativeExtensionGrantActive(grant, 'team-project') }
  expect(await createNativeExtensionsRuntime(selectNativeExtensions(account, session), options).guidance('Hello')).toContain(skill.description)
  await setNativePluginScope(account, skill.name, { kind: 'projects', projectIds: ['team-project'] })
  expect(selectNativeExtensions(account, session)).toBeUndefined()
  expect(await createNativeExtensionsRuntime(selectNativeExtensions(account, session, 'team-project'), options)
    .guidance('$team-report/team-report')).toContain(skill.instructions)
  expect(isNativeExtensionGrantActive(piGrant)).toBe(true)
})

it('preserves a saved service authorization and does not widen its scope or connect a fresh account', async () => {
  const plugin = builtin(nativeServiceConnectorId)
  const connector = { id: 'existing-connector', revision: 'saved', sessionId: session, name: 'Team service',
    endpoint: 'https://tools.example.com/mcp', resources: [{ uri: 'resource://welcome.txt', name: 'Welcome' }] }
  localStorage.setItem(key, JSON.stringify({ schema: 1, projects: {}, connector, plugins: [
    { plugin, revision: 'saved-plugin', enabled: true, sessions: {}, scope: { kind: 'projects', projectIds: ['team-project'] } },
  ] }))
  expect(readNativeExtensionCatalog(account).connector).toMatchObject(connector)
  const selection = selectNativeExtensions(account, session, 'team-project')
  expect(selection?.connector?.grant).toMatchObject({ projectId: 'team-project', pluginRevision: 'saved-plugin' })
  expect(selectNativeExtensions(account, 'another-conversation', 'team-project')?.connector).toBeUndefined()
  expect(selectNativeExtensions(account, session, 'other-project')).toBeUndefined()
  expect(readNativeExtensionCatalog(account + 1).connector).toBeUndefined()
  await setNativePluginEnabled(account, plugin.id, false)
  expect(selectNativeExtensions(account, session, 'team-project')).toBeUndefined()
  expect(isNativeExtensionGrantActive(selection!.connector!.grant, 'team-project')).toBe(false)
})
