import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AgentToolResult } from '@earendil-works/pi-agent-core'
import { strToU8, zipSync } from 'fflate'
import {
  importNativeSkills, installNativePlugin, isNativeExtensionGrantActive, listBuiltinExtensions, readNativeExtensionCatalog,
  removeNativeSkill, selectNativeExtensions, setNativePluginEnabled, setNativePluginScope, setNativeProject, setNativeSkillEnabled,
} from './catalog'
import { maximumSkillReferenceBytes, type NativeExtensionSelection, type NativePlugin } from './definitions'
import { importNativeSkillFiles, parseSkillMarkdown } from './import'
import { nativeGrantAllowed } from './policy'
import { createNativeExtensionsRuntime } from './runtime'
import {
  approveNativeMCPResources, callNativeExtensionTool, closeNativeMCPConnection, discoverNativeMCPResources, readNativeExtensionResource,
  revokeNativeMCPResources,
} from './mcp'

const userId = 71
const sessionId = 'workbench-example'
function builtin(id: string) { return listBuiltinExtensions().find(plugin => plugin.id === id)! }

async function activate(id: string) {
  await installNativePlugin(userId, builtin(id))
}

const options = () => ({ userId, sessionId, checkGrant: (grant: Parameters<typeof isNativeExtensionGrantActive>[0]) => isNativeExtensionGrantActive(grant) })
function contents(result: AgentToolResult) { return JSON.parse(result.content[0]?.type === 'text' ? result.content[0].text : '') }

function skillPackage(name: string, instructions: string): NativePlugin {
  const description = 'Prepare a note.'
  return {
    id: name, name, description, version: 1, capabilities: [],
    skills: [{ name, description, instructions, files: { 'references/sample.md': 'Example' } }],
  }
}

beforeEach(() => { localStorage.clear() })
afterEach(() => { closeNativeMCPConnection(userId); vi.unstubAllGlobals() })

describe('Workbench skill and plugin selection', () => {
  it('installs and enables a standalone skill across conversations for one account, with revocable references and one usage event', async () => {
    const skill = skillPackage('note', 'Write a short note.')
    await setNativeSkillEnabled(userId, skill.id, undefined, skill)
    expect(readNativeExtensionCatalog(userId).plugins[0]).toMatchObject({ skillsOnly: true, skillEnabled: true, enabled: false })
    const selection = selectNativeExtensions(userId, sessionId)!
    const grant = selection.skills![0]!.grant
    expect(grant.kind).toBe('skill')
    expect(selection.plugins).toEqual([])
    expect(selectNativeExtensions(userId, 'another-conversation')?.skills).toHaveLength(1)
    expect(selectNativeExtensions(72, sessionId)).toBeUndefined()

    const events = vi.fn()
    const runtime = createNativeExtensionsRuntime(selection, { ...options(), onEvent: events })
    const load = runtime.tools.find(tool => tool.name === 'load_skill')!
    expect(await runtime.guidance('使用 $note 或 $note/note')).toContain('Write a short note.')
    expect(await runtime.guidance('再使用 $note')).toContain('Write a short note.')
    expect(contents(await load.execute('load', { name: 'note/note' }))).toMatchObject({ instructions: 'Write a short note.', references: ['references/sample.md'] })
    expect(contents(await load.execute('reference', { name: 'note', reference: 'references/sample.md' }))).toMatchObject({ content: 'Example' })
    expect(events.mock.calls).toEqual([[{ type: 'skill-loaded', name: 'note', pluginId: 'note' }]])

    await setNativeSkillEnabled(userId, skill.id, false)
    await setNativeSkillEnabled(userId, skill.id, true)
    expect(isNativeExtensionGrantActive(grant)).toBe(false)
    expect(await runtime.guidance('$note')).toBe('')
    await expect(load.execute('revoked', { name: 'note' })).rejects.toThrow('授权已失效')
    await removeNativeSkill(userId, skill.id)
    expect(selectNativeExtensions(userId, sessionId)).toBeUndefined()
  })

  it('ignores retired delivery plugins in existing catalogs and running checkpoints', async () => {
    const note = skillPackage('note', 'Write a short note.')
    await setNativeSkillEnabled(userId, note.id, true, note)
    const storageKey = 'hahacode-workbench-extensions-v1:' + userId
    const catalog = JSON.parse(localStorage.getItem(storageKey)!)
    const legacyPlugin = { ...skillPackage('builtin-html', 'Legacy HTML guide'), capabilities: ['workspace-read-batch'] }
    catalog.plugins.push({ plugin: legacyPlugin, revision: 'old', enabled: true, sessions: { [sessionId]: true } })
    localStorage.setItem(storageKey, JSON.stringify(catalog))
    expect(readNativeExtensionCatalog(userId).plugins.map(item => item.plugin.id)).toEqual([note.id])
    expect(listBuiltinExtensions().map(item => item.id)).toEqual(expect.arrayContaining(['builtin-pi-todo', 'builtin-pi-structured-output', 'builtin-readonly-mcp']))
    expect(listBuiltinExtensions().some(item => item.id === 'builtin-html' || item.id === 'builtin-workbook')).toBe(false)

    const oldGrant = { userId, sessionId, kind: 'plugin', id: legacyPlugin.id, revision: 'old' } as const
    const selection = selectNativeExtensions(userId, sessionId)!
    const legacySelection = {
      ...selection,
      plugins: [{ plugin: legacyPlugin, grant: oldGrant }],
      skills: [...selection.skills!, { packageId: legacyPlugin.id, version: 1, skills: legacyPlugin.skills, grant: { ...oldGrant, kind: 'skill' } }],
    } as unknown as NativeExtensionSelection
    const runtime = createNativeExtensionsRuntime(legacySelection, options())
    expect(await runtime.guidance('$builtin-html $note')).toContain('Write a short note.')
    expect(await runtime.guidance('$builtin-html')).not.toContain('Legacy HTML guide')
    expect(runtime.tools.some(tool => tool.name === 'parallel_read_files')).toBe(false)
    expect(isNativeExtensionGrantActive(oldGrant)).toBe(false)
  })

  it('reimports the same standalone skill while preserving its switch, and protects members of plugin packages', async () => {
    const skill = skillPackage('note', 'Previous procedure')
    await setNativeSkillEnabled(userId, skill.id, true, skill)
    await setNativeSkillEnabled(userId, skill.id, false)
    await setNativeSkillEnabled(userId, skill.id, undefined, skillPackage('note', 'Updated procedure'))
    expect(readNativeExtensionCatalog(userId).plugins[0]).toMatchObject({ skillEnabled: false })
    expect(selectNativeExtensions(userId, sessionId)).toBeUndefined()
    await setNativeSkillEnabled(userId, skill.id, true)
    expect(await createNativeExtensionsRuntime(selectNativeExtensions(userId, sessionId), options()).guidance('$note')).toContain('Updated procedure')

    const plugin = skillPackage('manual-plugin', 'Plugin procedure')
    await installNativePlugin(userId, plugin)
    await expect(removeNativeSkill(userId, plugin.id)).rejects.toThrow('独立技能')
    await expect(setNativeSkillEnabled(userId, plugin.id, undefined, plugin)).rejects.toThrow('同名的插件')
  })

  it('checks platform policy for imported skills and the installed MCP connector', async () => {
    const plugin = builtin('builtin-readonly-mcp')
    await activate(plugin.id)
    const note = skillPackage('note', 'Write a note.')
    await setNativeSkillEnabled(userId, note.id, true, note)
    const { plugins, skills } = selectNativeExtensions(userId, sessionId)!
    const policy = { allow_imports: false, allow_direct_mcp: true, disabled_builtins: [plugin.id] }
    expect(nativeGrantAllowed(policy, plugins[0]!.grant)).toBe(false)
    expect(nativeGrantAllowed({ ...policy, disabled_builtins: [] }, plugins[0]!.grant)).toBe(true)
    expect(nativeGrantAllowed(policy, skills![0]!.grant)).toBe(false)
    expect(nativeGrantAllowed({ ...policy, allow_imports: true }, skills![0]!.grant)).toBe(true)
  })

  it('keeps valid large skill packages available together without making their references part of general guidance', async () => {
    for (const name of ['note', 'other-note']) {
      const skill = skillPackage(name, 'Write a short note.')
      skill.skills[0]!.files = Object.fromEntries(Array.from({ length: 15 }, (_, index) => [
        `references/example-${index}.txt`, 'x'.repeat(8192),
      ]))
      await setNativeSkillEnabled(userId, skill.id, true, skill)
    }
    const selection = selectNativeExtensions(userId, sessionId)!
    expect(selection.skills).toHaveLength(2)
    const guidance = await createNativeExtensionsRuntime(selection, options()).guidance()
    expect(guidance).toContain('other-note/other-note')
    expect(guidance).not.toContain('x'.repeat(100))
  })

  it('reports only full inline skill instructions and resolves whole mention identifiers', async () => {
    const first = skillPackage('note', 'A'.repeat(24_576))
    const second = skillPackage('another-note', 'B'.repeat(2_000))
    await setNativeSkillEnabled(userId, first.id, true, first)
    await setNativeSkillEnabled(userId, second.id, true, second)
    const events = vi.fn()
    const runtime = createNativeExtensionsRuntime(selectNativeExtensions(userId, sessionId), { ...options(), onEvent: events })
    const prefixOnly = await runtime.guidance('$note/note-preview/further')
    expect(prefixOnly).not.toContain('Requested skill')
    expect(events).not.toHaveBeenCalled()
    const guidance = await runtime.guidance('$note $another-note')
    expect(guidance).toContain(first.skills[0]!.instructions)
    expect(guidance).toContain('another-note/another-note')
    expect(guidance).not.toContain(second.skills[0]!.instructions)
    expect(events.mock.calls).toEqual([[{ type: 'skill-loaded', name: 'note', pluginId: 'note' }]])
  })

  it('enables new installs globally and fences project selection, scope changes and toggles', async () => {
    const plugin = builtin('builtin-readonly-mcp')
    await installNativePlugin(userId, plugin)
    const globalGrant = selectNativeExtensions(userId, 'another-conversation')!.plugins[0]!.grant
    expect(selectNativeExtensions(72, sessionId)).toBeUndefined()
    expect(isNativeExtensionGrantActive(globalGrant)).toBe(true)
    await setNativePluginScope(userId, plugin.id, { kind: 'projects', projectIds: ['selected-project'] })
    expect(selectNativeExtensions(userId, 'another-conversation')).toBeUndefined()
    expect(selectNativeExtensions(userId, sessionId, 'other-project')).toBeUndefined()
    expect(isNativeExtensionGrantActive(globalGrant)).toBe(false)
    const projectGrant = selectNativeExtensions(userId, sessionId, 'selected-project')!.plugins[0]!.grant
    expect(projectGrant.projectId).toBe('selected-project')
    expect(isNativeExtensionGrantActive(projectGrant)).toBe(false)
    expect(isNativeExtensionGrantActive(projectGrant, 'other-project')).toBe(false)
    expect(isNativeExtensionGrantActive(projectGrant, 'selected-project')).toBe(true)
    await setNativePluginEnabled(userId, plugin.id, false)
    await setNativePluginEnabled(userId, plugin.id, true)
    expect(isNativeExtensionGrantActive(projectGrant, 'selected-project')).toBe(false)
  })

  it('preserves older explicit conversation grants until a project or global scope is selected', async () => {
    const plugin = builtin('builtin-readonly-mcp')
    const raw = { schema: 1, projects: {}, plugins: [
      { plugin, enabled: true, revision: 'previous', sessions: { [sessionId]: true, off: false } },
    ] }
    localStorage.setItem('hahacode-workbench-extensions-v1:' + userId, JSON.stringify(raw))
    expect(readNativeExtensionCatalog(userId).plugins[0]?.scope).toEqual({ kind: 'legacy', sessionIds: [sessionId] })
    expect(selectNativeExtensions(userId, sessionId)?.plugins).toHaveLength(1)
    expect(selectNativeExtensions(userId, 'off')).toBeUndefined()
    await setNativePluginScope(userId, plugin.id, { kind: 'global' })
    expect(selectNativeExtensions(userId, 'off')?.plugins).toHaveLength(1)
  })

  it('makes newly enabled legacy installations with no selected conversation apply globally', async () => {
    const plugin = builtin('builtin-readonly-mcp')
    localStorage.setItem('hahacode-workbench-extensions-v1:' + userId, JSON.stringify({
      schema: 1, projects: {}, plugins: [{ plugin, enabled: false, revision: 'previous', sessions: {} }],
    }))
    expect(selectNativeExtensions(userId, sessionId)).toBeUndefined()
    await setNativePluginEnabled(userId, plugin.id, true)
    expect(selectNativeExtensions(userId, sessionId)?.plugins).toHaveLength(1)
  })

  it('applies a skill package to selected projects and loads only an authorized current grant', async () => {
    const skill = skillPackage('note', 'Use a structured checklist.')
    await importNativeSkills(userId, [skill])
    await setNativePluginScope(userId, skill.id, { kind: 'projects', projectIds: ['selected-project'] })
    expect(selectNativeExtensions(userId, sessionId)).toBeUndefined()
    const selection = selectNativeExtensions(userId, sessionId, 'selected-project')!
    const runtime = createNativeExtensionsRuntime(selection, { ...options(),
      checkGrant: grant => isNativeExtensionGrantActive(grant, 'selected-project') })
    expect(await runtime.guidance('an ordinary request')).toContain('note/note')
    expect(await runtime.guidance('an ordinary request')).not.toContain('Use a structured checklist.')
    expect(await runtime.guidance('$note')).toContain('Use a structured checklist.')
    await setNativePluginEnabled(userId, skill.id, false)
    expect(await runtime.guidance('$note')).toBe('')
  })

  it('parses SKILL.md metadata and rejects executable, oversized or traversing references', () => {
    const markdown = '---\nname: note\ndescription: >-\n  Write short notes\n  from files\n---\nRead references/sample.md when needed.'
    expect(parseSkillMarkdown(markdown, { 'references/sample.md': 'Example' })).toMatchObject({
      name: 'note', description: 'Write short notes from files', instructions: 'Read references/sample.md when needed.',
    })
    expect(() => parseSkillMarkdown(markdown, { 'references/../secret.md': 'restricted' })).toThrow('路径')
    expect(() => parseSkillMarkdown(markdown, { 'assets/shell.sh': 'text' })).toThrow('静态数据')
    expect(() => parseSkillMarkdown(markdown, { 'references/long.md': 'a'.repeat(maximumSkillReferenceBytes + 1) })).toThrow('大小')
  })

  it('imports a bounded skill ZIP and rejects traversing or oversized archive entries', async () => {
    const markdown = strToU8('---\nname: note\ndescription: Write a note\n---\nWrite a short note.')
    const archive = (files: Record<string, Uint8Array>) => {
      const bytes = zipSync(files)
      const file = new File([bytes], 'note.zip')
      Object.defineProperty(file, 'arrayBuffer', { value: async () => bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength) })
      return file
    }
    expect(await importNativeSkillFiles([archive({ 'my-skill/SKILL.md': markdown, 'my-skill/references/note.txt': strToU8('notes') })]))
      .toMatchObject({ skills: [{ id: 'note', skills: [{ files: { 'references/note.txt': 'notes' } }] }] })
    await expect(importNativeSkillFiles([archive({ 'SKILL.md': markdown, 'references/../note.txt': strToU8('bad') })])).rejects.toThrow('路径')
    await expect(importNativeSkillFiles([archive({ 'SKILL.md': markdown, 'references/big.txt': new Uint8Array(maximumSkillReferenceBytes + 1) })])).rejects.toThrow('解包限制')
  })

  it('imports only the skills selected by a Pi package and loads long references on demand', async () => {
    const markdown = '---\nname: note\ndescription: Write a note\n---\nRead references/notes.md when needed.'
    const body = 'a'.repeat(3999) + '🌐' + 'b'.repeat(4500)
    const manifest = { name: '@example/pi-notes', version: '2.1.0', scripts: { postinstall: 'ignored' },
      pi: { skills: ['./guides'], extensions: ['./extension.ts'], prompts: ['./prompts'], themes: ['./themes'] } }
    const entries = {
      'package.json': JSON.stringify(manifest),
      'guides/note/SKILL.md': markdown,
      'guides/note/references/notes.md': body,
      'guides/note/scripts/work.js': 'ignored',
      'other/SKILL.md': markdown,
      'extension.ts': 'ignored',
    }
    const files = Object.entries(entries).map(([path, contents]) => {
      const file = new File([contents], path.split('/').at(-1)!)
      Object.defineProperties(file, {
        arrayBuffer: { value: async () => new TextEncoder().encode(contents).buffer },
        webkitRelativePath: { value: `pi-notes/${path}` },
      })
      return file
    })
    const result = await importNativeSkillFiles(files)
    expect(result).toMatchObject({ packageName: '@example/pi-notes', hasUnloadedPackageResources: true,
      skills: [{ id: 'note', capabilities: [], skills: [{ source: { packageName: '@example/pi-notes', packageVersion: '2.1.0', path: 'guides/note/SKILL.md' } }] }] })
    expect(result.skills[0]!.skills[0]!.files).toEqual({ 'references/notes.md': body })
    await importNativeSkills(userId, result.skills)
    const selection = selectNativeExtensions(userId, sessionId)!
    await importNativeSkills(userId, result.skills)
    expect(selectNativeExtensions(userId, sessionId)?.skills?.[0]?.grant).toEqual(selection.skills?.[0]?.grant)
    const runtime = createNativeExtensionsRuntime(selection, options())
    expect(await runtime.guidance('hello')).toContain('note/note')
    expect(await runtime.guidance('hello')).not.toContain('Read references/notes.md')
    const load = runtime.tools.find(tool => tool.name === 'load_skill')!
    expect(contents(await load.execute('body', { name: 'note' })).references).toEqual(['references/notes.md'])
    const first = contents(await load.execute('first', { name: 'note', reference: 'references/notes.md' }))
    const second = contents(await load.execute('second', { name: 'note', reference: 'references/notes.md', offset: first.next_offset }))
    expect(first.content).toHaveLength(3999)
    expect(first.content + second.content).toBe(body.slice(0, 7999))
    await expect(importNativeSkills(userId, [skillPackage('new-note', 'Another skill'), skillPackage('note', 'Collision')])).rejects.toThrow('同名')
    expect(readNativeExtensionCatalog(userId).plugins.map(item => item.plugin.id)).toEqual(['note'])
  })

  it('loads a Pi manual-only skill only after an explicit command', async () => {
    const skill = skillPackage('explicit-note', 'Use explicit steps')
    skill.skills[0] = parseSkillMarkdown('---\nname: explicit-note\ndescription: Prepare a note.\ndisable-model-invocation: true\n---\nUse explicit steps')
    await setNativeSkillEnabled(userId, skill.id, true, skill)
    const runtime = createNativeExtensionsRuntime(selectNativeExtensions(userId, sessionId), options())
    const loader = runtime.tools.find(tool => tool.name === 'load_skill')!
    expect(await runtime.guidance('a note')).toBe('')
    await expect(loader.execute('rejected', { name: skill.id })).rejects.toThrow('明确调用')
    expect(await runtime.guidance('/skill:explicit-note make it short')).toContain('Use explicit steps')
    expect(contents(await loader.execute('opened', { name: skill.id })).instructions).toBe('Use explicit steps')
  })

  it('pins imported plugin revisions and changes access only after checking the current revision', async () => {
    const activePlugin = { id: 'my-note', name: 'My note', description: 'Write notes', version: 1, capabilities: [], skills: [
      parseSkillMarkdown('---\nname: note\ndescription: Write a note\n---\nPrevious procedure'),
    ] }
    await installNativePlugin(userId, activePlugin)
    const previous = selectNativeExtensions(userId, sessionId)
    expect(await createNativeExtensionsRuntime(previous, options()).guidance('$note')).toContain('Previous procedure')
    await installNativePlugin(userId, { ...activePlugin, version: 2, skills: [{ ...activePlugin.skills[0]!, instructions: 'New procedure' }] })
    const resumed = createNativeExtensionsRuntime(previous, options())
    expect(await resumed.guidance('$note')).toBe('')
    await expect(resumed.tools.find(tool => tool.name === 'load_skill')!.execute('call', { name: 'note' })).rejects.toThrow('授权已失效')
    expect(await createNativeExtensionsRuntime(selectNativeExtensions(userId, sessionId), options()).guidance('$note')).toContain('New procedure')
  })

  it('runs bounded declarative hooks for matching enabled operations without exposing result data', async () => {
    const plugin: NativePlugin = {
      id: 'check-resource', version: 1, name: 'Check Resource', description: 'Check the shape of a connected resource.',
      skills: [], capabilities: [], hooks: [{ stage: 'tool-settled', action: 'verify-read-result', tool: 'read_connected_resource' }],
    }
    await installNativePlugin(userId, plugin)
    const events = vi.fn()
    const runtime = createNativeExtensionsRuntime(selectNativeExtensions(userId, sessionId), { ...options(), onEvent: events })
    const event = { type: 'tool-settled', turnId: 'one', toolCallId: 'check', toolName: 'read_connected_resource' } as const
    const result = { content: [{ type: 'text' as const, text: '{"uri":"fixture://test","text":"private marker"}' }], details: undefined }
    await runtime.lifecycle(event, { result, isError: false })
    expect(events).toHaveBeenCalledWith(expect.objectContaining({ type: 'hook-settled', status: 'completed', durationMs: expect.any(Number) }))
    expect(JSON.stringify(events.mock.calls)).not.toContain('private marker')
    await runtime.lifecycle({ ...event, toolCallId: 'check-failed' }, { result, isError: true })
    expect(events).toHaveBeenCalledWith(expect.objectContaining({ type: 'hook-settled', status: 'failed' }))
    await setNativePluginEnabled(userId, plugin.id, false)
    const reported = events.mock.calls.filter(([value]) => value.type === 'hook-settled').length
    await runtime.lifecycle({ ...event, toolCallId: 'check-revoked' }, { result, isError: false })
    expect(events.mock.calls.filter(([value]) => value.type === 'hook-settled')).toHaveLength(reported)
    await expect(installNativePlugin(userId, { id: 'invalid', version: 1, name: 'Invalid', description: 'Invalid', skills: [], capabilities: [],
      hooks: [{ stage: 'turn-started', action: 'exec', text: 'blocked' }] } as never)).rejects.toThrow('操作无效')
  })

  it('loads explicit skill instructions and reads only the current project ancestry', async () => {
    const note = skillPackage('note', 'Write a short note.')
    await setNativeSkillEnabled(userId, note.id, true, note)
    await setNativeProject(userId, sessionId, { name: 'project', path: 'src/page.ts',
      instructions: { 'AGENTS.md': 'root rules', 'src/AGENTS.md': 'source rules', 'other/AGENTS.md': 'unrelated rules' } })
    const events = vi.fn()
    const runtime = createNativeExtensionsRuntime(selectNativeExtensions(userId, sessionId), { ...options(), onEvent: events })
    const general = await runtime.guidance('hello')
    expect(general).toContain('note/note')
    expect(general).not.toContain('Write a short note.')
    expect(general).toContain('root rules')
    expect(general).toContain('source rules')
    expect(general).not.toContain('unrelated rules')
    expect(await runtime.guidance('使用 $note')).toContain('Write a short note.')
    expect(events).toHaveBeenCalledWith({ type: 'skill-loaded', name: 'note', pluginId: 'note' })
    await setNativeSkillEnabled(userId, note.id, false)
    await expect(runtime.tools.find(tool => tool.name === 'load_skill')!.execute('call', { name: 'note' })).rejects.toThrow('授权已失效')
  })
})

describe('Read-only Streamable HTTP connector', () => {
  const endpoint = 'https://documentation.example.com/mcp'
  type RPC = { method: string; id?: number; params?: { uri?: string } }
  const publicResource = { uri: 'fixture://approved', name: 'Approved guide', mimeType: 'text/plain' }
  const privateResource = { uri: 'fixture://unselected', name: 'Unselected guide' }

  function mockMCP() {
    return vi.fn(async (url: string, init: RequestInit) => {
      expect(url).toBe(endpoint)
      expect(init).toMatchObject({ method: 'POST', redirect: 'error', credentials: 'omit' })
      expect((init.headers as Headers).get('Authorization')).toBe('Bearer fixture-token')
      const request = JSON.parse(String(init.body)) as RPC
      if (request.method === 'notifications/initialized') return new Response(null, { status: 202 })
      const msg = (result: object) => ({ jsonrpc: '2.0', id: request.id, result })
      if (request.method === 'initialize') return Response.json(msg({ protocolVersion: '2025-11-25', capabilities: { resources: {} } }),
        { headers: { 'Mcp-Session-Id': 'fixture-session' } })
      expect((init.headers as Headers).get('Mcp-Session-Id')).toBe('fixture-session')
      if (request.method === 'resources/list') return Response.json(msg({ resources: [publicResource, privateResource] }))
      expect(request.method).toBe('resources/read')
      expect(request.params?.uri).toBe(publicResource.uri)
      return new Response('data: ' + JSON.stringify(msg({ contents: [{ ...publicResource, text: 'selected guide text' }] })) + '\n\n',
        { headers: { 'Content-Type': 'text/event-stream' } })
    })
  }

  it('discovers resources, reads only the approved URI, omits secrets from the snapshot and revokes without calling the service', async () => {
    await activate('builtin-readonly-mcp')
    const fetch = mockMCP()
    vi.stubGlobal('fetch', fetch)
    const discovered = await discoverNativeMCPResources(userId, { endpoint, token: 'fixture-token' })
    await approveNativeMCPResources(userId, sessionId, discovered, [publicResource.uri])
    const selection = selectNativeExtensions(userId, sessionId)!
    const grant = selection.connector!.grant
    expect(JSON.stringify(readNativeExtensionCatalog(userId))).not.toContain('fixture-token')
    expect(JSON.stringify(selection)).not.toContain(endpoint)
    expect(selection.connector!.resources).toEqual([publicResource])
    await expect(readNativeExtensionResource(grant, privateResource.uri)).rejects.toThrow('未授权')
    expect(fetch).toHaveBeenCalledTimes(3)
    const read = createNativeExtensionsRuntime(selection, { ...options(), readResource: readNativeExtensionResource }).tools.find(tool => tool.name === 'read_connected_resource')!
    expect(contents(await read.execute('read', { uri: publicResource.uri }))).toMatchObject({ text: 'selected guide text' })
    await revokeNativeMCPResources(userId)
    await expect(read.execute('read-again', { uri: publicResource.uri })).rejects.toThrow('授权已失效')
    expect(fetch).toHaveBeenCalledTimes(4)
  })

  it('blocks unsafe connection endpoints before sending title, token or account data', async () => {
    const fetch = vi.fn()
    vi.stubGlobal('fetch', fetch)
    await expect(discoverNativeMCPResources(userId, { endpoint: 'https://127.0.0.1/mcp', token: 'secret' })).rejects.toThrow('公开')
    await expect(discoverNativeMCPResources(userId, { endpoint: 'https://documentation.example.com/mcp?token=secret' })).rejects.toThrow('公开')
    expect(fetch).not.toHaveBeenCalled()
  })

  it('reconnects a stale MCP session once with the same resource and current authorization', async () => {
    await activate('builtin-readonly-mcp')
    const normal = mockMCP()
    let failRead = true
    const fetch = vi.fn(async (url: string, init: RequestInit) => {
      const body = JSON.parse(String(init.body)) as RPC
      if (body.method === 'resources/read' && failRead) {
        failRead = false
        return new Response(null, { status: 404 })
      }
      return normal(url, init)
    })
    vi.stubGlobal('fetch', fetch)
    const discovery = await discoverNativeMCPResources(userId, { endpoint, token: 'fixture-token' })
    await approveNativeMCPResources(userId, sessionId, discovery, [publicResource.uri])
    const grant = selectNativeExtensions(userId, sessionId)!.connector!.grant
    await expect(readNativeExtensionResource(grant, publicResource.uri)).resolves.toMatchObject({ text: 'selected guide text' })
    expect(fetch.mock.calls.map(([, init]) => JSON.parse(String(init.body)).method)).toEqual([
      'initialize', 'notifications/initialized', 'resources/list', 'resources/read', 'initialize', 'notifications/initialized', 'resources/read',
    ])
  })

  it('cancels an active MCP read through the parent signal', async () => {
    await activate('builtin-readonly-mcp')
    const normal = mockMCP()
    let started: () => void = () => {}
    const requestStarted = new Promise<void>(resolve => { started = resolve })
    const fetch = vi.fn(async (url: string, init: RequestInit) => {
      if ((JSON.parse(String(init.body)) as RPC).method !== 'resources/read') return normal(url, init)
      return new Promise<Response>((_, reject) => {
        init.signal!.addEventListener('abort', () => reject(init.signal!.reason), { once: true })
        started()
      })
    })
    vi.stubGlobal('fetch', fetch)
    const discovery = await discoverNativeMCPResources(userId, { endpoint, token: 'fixture-token' })
    await approveNativeMCPResources(userId, sessionId, discovery, [publicResource.uri])
    const grant = selectNativeExtensions(userId, sessionId)!.connector!.grant
    const abort = new AbortController()
    const current = readNativeExtensionResource(grant, publicResource.uri, abort.signal)
    await requestStarted
    abort.abort()
    await expect(current).rejects.toMatchObject({ name: 'AbortError' })
    expect(fetch).toHaveBeenCalledTimes(4)
  })
})

describe('Streamable HTTP MCP tools', () => {
  const endpoint = 'https://tools.example.com/mcp'
  const createNote = { name: 'create_note', description: 'Add a project note',
    inputSchema: { type: 'object', properties: { note: { type: 'string' } }, required: ['note'], additionalProperties: false } }
  const unselected = { name: 'archive_note', inputSchema: { type: 'object' } }
  const unsupported = { name: 'unsafe_schema', inputSchema: { type: 'object', properties: { note: { $ref: 'https://example.com/schema' } } } }
  async function setup(outcome: 'completed' | 'dropped' = 'completed') {
    if (!readNativeExtensionCatalog(userId).plugins.some(item => item.plugin.id === 'builtin-readonly-mcp')) {
      await activate('builtin-readonly-mcp')
    }
    let offered = [createNote, unselected]
    const fetch = vi.fn(async (_url: string, init: RequestInit) => {
      expect(init).toMatchObject({ mode: 'cors', credentials: 'omit', redirect: 'error' })
      const body = init.body instanceof ReadableStream
        ? await new Response(init.body).text() : String(init.body)
      const request = JSON.parse(body)
      const rpc = (result: object) => ({ jsonrpc: '2.0', id: request.id, result })
      switch (request.method) {
        case 'initialize': return Response.json(rpc({ protocolVersion: '2025-11-25', capabilities: { tools: {} } }))
        case 'notifications/initialized': return new Response(null, { status: 202 })
        case 'tools/list': return Response.json(rpc({ tools: [...offered, unsupported] }))
        case 'tools/call':
          expect(request.params).toEqual({ name: createNote.name, arguments: { note: 'approved content' } })
          if (outcome === 'dropped') throw new TypeError('Disconnected')
          return new Response(`data: ${JSON.stringify(rpc({ content: [{ type: 'text', text: 'Created note 35' }] }))}\n\n`,
            { headers: { 'Content-Type': 'text/event-stream' } })
        default: throw new Error('Unexpected MCP method')
      }
    })
    vi.stubGlobal('fetch', fetch)
    const discovered = await discoverNativeMCPResources(userId, { endpoint, token: 'auth-fixture' })
    expect(discovered.resources).toEqual([])
    expect(discovered.tools).toEqual(offered)
    await approveNativeMCPResources(userId, sessionId, discovered, [], [createNote.name])
    const selection = selectNativeExtensions(userId, sessionId)!
    const connector = selection.connector!
    const call = { endpoint, tool: createNote, arguments: '{"note":"approved content"}', itemId: 'call-1', turnId: 'turn-1' }
    const invoke = () => callNativeExtensionTool(connector.grant, call, () => {}, new AbortController().signal)
    const called = () => fetch.mock.calls.filter(([, init]) => init.body instanceof ReadableStream)
    return { invoke, called, connector, selection, call, changeSchema() {
      offered = [{ ...createNote, inputSchema: { ...createNote.inputSchema, additionalProperties: true } }, unselected]
    } }
  }

  it('registers the selected tool with its schema and dispatches the same approved parameters through SSE', async () => {
    const { selection, call, connector, invoke, called } = await setup()
    expect(connector.tools?.map(tool => tool.name)).toEqual([createNote.name])
    expect(JSON.stringify(selection)).not.toMatch(/archive_note|auth-fixture/)
    const callConnector = vi.fn(async () => invoke())
    const runtime = createNativeExtensionsRuntime(selection, { ...options(), callConnector })
    const tools = runtime.tools.filter(tool => tool.name.startsWith('mcp_call_'))
    expect(tools).toHaveLength(1)
    await expect(tools[0]!.execute(call.itemId, { note: 3 })).rejects.toThrow('参数')
    expect(called()).toHaveLength(0)
    const returned = await tools[0]!.execute(call.itemId, JSON.parse(call.arguments))
    expect(callConnector).toHaveBeenCalledWith(connector.grant, call.itemId, endpoint, createNote, call.arguments, undefined)
    expect(contents(returned)).toMatchObject({ tool: createNote.name, text: 'Created note 35' })
    expect(called()).toHaveLength(1)
  })

  it('stops on changed remote definitions and treats a disconnected write as uncertain', async () => {
    let fixture = await setup('dropped')
    await expect(fixture.invoke()).resolves.toEqual({ status: 'uncertain' })
    expect(fixture.called()).toHaveLength(1)
    fixture = await setup()
    fixture.changeSchema()
    await expect(fixture.invoke()).rejects.toThrow('工具规范或授权已变化')
    expect(fixture.called()).toHaveLength(0)
  })
})
