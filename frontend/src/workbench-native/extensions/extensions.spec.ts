import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AgentTool, AgentToolResult } from '@earendil-works/pi-agent-core'
import { int, obj, opt, str } from '@earendil-works/pi-schema'
import { strToU8, zipSync } from 'fflate'
import {
  installNativePlugin, isNativeExtensionGrantActive, listBuiltinExtensions, readNativeExtensionCatalog,
  selectNativeExtensions, setNativePluginEnabled, setNativeProject,
} from './catalog'
import { importNativeSkillFiles, parseSkillMarkdown } from './import'
import { createNativeExtensionsRuntime } from './runtime'
import {
  approveNativeMCPResources, closeNativeMCPConnection, discoverNativeMCPResources, readNativeExtensionResource,
  revokeNativeMCPResources,
} from './mcp'

const userId = 71
const sessionId = 'workbench-example'
function builtin(id: string) { return listBuiltinExtensions().find(plugin => plugin.id === id)! }

async function activate(id: string) {
  await installNativePlugin(userId, builtin(id))
  await setNativePluginEnabled(userId, id, true)
  await setNativePluginEnabled(userId, id, true, sessionId)
}

const options = (tools: AgentTool[] = []) => ({ userId, sessionId, tools, checkGrant: isNativeExtensionGrantActive })
function contents(result: AgentToolResult) { return JSON.parse(result.content[0]?.type === 'text' ? result.content[0].text : '') }

beforeEach(() => { localStorage.clear() })
afterEach(() => { closeNativeMCPConnection(userId); vi.unstubAllGlobals() })

describe('Workbench skill and plugin selection', () => {
  it('requires separate install, account enablement and conversation selection, and invalidates captured grants on revoke', async () => {
    const plugin = builtin('builtin-html')
    await installNativePlugin(userId, plugin)
    expect(selectNativeExtensions(userId, sessionId)).toBeUndefined()
    await setNativePluginEnabled(userId, plugin.id, true)
    expect(selectNativeExtensions(userId, sessionId)).toBeUndefined()
    await setNativePluginEnabled(userId, plugin.id, true, sessionId)
    const selection = selectNativeExtensions(userId, sessionId)
    const grant = selection!.plugins[0]!.grant
    expect(selectNativeExtensions(72, sessionId)).toBeUndefined()
    expect(selectNativeExtensions(userId, 'another-conversation')).toBeUndefined()
    expect(isNativeExtensionGrantActive(grant)).toBe(true)
    await setNativePluginEnabled(userId, plugin.id, false, sessionId)
    await setNativePluginEnabled(userId, plugin.id, true, sessionId)
    expect(isNativeExtensionGrantActive(grant)).toBe(false)
  })

  it('parses SKILL.md metadata and rejects executable, oversized or traversing references', () => {
    const markdown = '---\nname: note\ndescription: >-\n  Write short notes\n  from files\n---\nRead references/sample.md when needed.'
    expect(parseSkillMarkdown(markdown, { 'references/sample.md': 'Example' })).toMatchObject({
      name: 'note', description: 'Write short notes from files', instructions: 'Read references/sample.md when needed.',
    })
    expect(() => parseSkillMarkdown(markdown, { 'references/../secret.md': 'restricted' })).toThrow('路径')
    expect(() => parseSkillMarkdown(markdown, { 'assets/shell.sh': 'text' })).toThrow('静态数据')
    expect(() => parseSkillMarkdown(markdown, { 'references/long.md': 'a'.repeat(8193) })).toThrow('大小')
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
      .toMatchObject({ id: 'note', skills: [{ files: { 'references/note.txt': 'notes' } }] })
    await expect(importNativeSkillFiles([archive({ 'SKILL.md': markdown, 'references/../note.txt': strToU8('bad') })])).rejects.toThrow('路径')
    await expect(importNativeSkillFiles([archive({ 'SKILL.md': markdown, 'references/big.txt': new Uint8Array(40_000) })])).rejects.toThrow('解包限制')
  })

  it('pins imported plugin revisions and changes access only after checking the current revision', async () => {
    const activePlugin = { id: 'my-note', name: 'My note', description: 'Write notes', version: 1, capabilities: [], skills: [
      parseSkillMarkdown('---\nname: note\ndescription: Write a note\n---\nPrevious procedure'),
    ] }
    await installNativePlugin(userId, activePlugin)
    await setNativePluginEnabled(userId, activePlugin.id, true)
    await setNativePluginEnabled(userId, activePlugin.id, true, sessionId)
    const previous = selectNativeExtensions(userId, sessionId)
    expect(await createNativeExtensionsRuntime(previous, options()).guidance('$note')).toContain('Previous procedure')
    await installNativePlugin(userId, { ...activePlugin, version: 2, skills: [{ ...activePlugin.skills[0]!, instructions: 'New procedure' }] })
    const resumed = createNativeExtensionsRuntime(previous, options())
    expect(await resumed.guidance('$note')).toBe('')
    await expect(resumed.tools.find(tool => tool.name === 'load_skill')!.execute('call', { name: 'note' })).rejects.toThrow('授权已失效')
    expect(await createNativeExtensionsRuntime(selectNativeExtensions(userId, sessionId), options()).guidance('$note')).toContain('New procedure')
  })

  it('runs bounded declarative hooks for matching enabled operations without exposing result data', async () => {
    await activate('builtin-html')
    const events = vi.fn()
    const runtime = createNativeExtensionsRuntime(selectNativeExtensions(userId, sessionId), { ...options(), onEvent: events })
    const event = { type: 'tool-settled', turnId: 'one', toolCallId: 'check', toolName: 'parallel_read_files' } as const
    const result = { content: [{ type: 'text' as const, text: '{"results":[{"status":"completed","text":"private marker"}]}' }], details: undefined }
    await runtime.lifecycle(event, { result, isError: false })
    expect(events).toHaveBeenCalledWith(expect.objectContaining({ type: 'hook-settled', status: 'completed', durationMs: expect.any(Number) }))
    expect(JSON.stringify(events.mock.calls)).not.toContain('private marker')
    await runtime.lifecycle({ ...event, toolCallId: 'check-failed' }, { result, isError: true })
    expect(events).toHaveBeenCalledWith(expect.objectContaining({ type: 'hook-settled', status: 'failed' }))
    await setNativePluginEnabled(userId, 'builtin-html', false, sessionId)
    const reported = events.mock.calls.filter(([value]) => value.type === 'hook-settled').length
    await runtime.lifecycle({ ...event, toolCallId: 'check-revoked' }, { result, isError: false })
    expect(events.mock.calls.filter(([value]) => value.type === 'hook-settled')).toHaveLength(reported)
    await expect(installNativePlugin(userId, { id: 'invalid', version: 1, name: 'Invalid', description: 'Invalid', skills: [], capabilities: [],
      hooks: [{ stage: 'turn-started', action: 'exec', text: 'blocked' }] } as never)).rejects.toThrow('操作无效')
  })

  it('loads explicit skill instructions and reads only the current project ancestry', async () => {
    await activate('builtin-html')
    await setNativeProject(userId, sessionId, { name: 'project', path: 'src/page.ts',
      instructions: { 'AGENTS.md': 'root rules', 'src/AGENTS.md': 'source rules', 'other/AGENTS.md': 'unrelated rules' } })
    const events = vi.fn()
    const runtime = createNativeExtensionsRuntime(selectNativeExtensions(userId, sessionId), { ...options(), onEvent: events })
    const general = await runtime.guidance('hello')
    expect(general).toContain('html-delivery')
    expect(general).not.toContain('Create a self-contained HTML file')
    expect(general).toContain('root rules')
    expect(general).toContain('source rules')
    expect(general).not.toContain('unrelated rules')
    expect(await runtime.guidance('使用 $html-delivery')).toContain('Create a self-contained HTML file')
    expect(events).toHaveBeenCalledWith({ type: 'skill-loaded', name: 'html-delivery', pluginId: 'builtin-html' })
    await setNativePluginEnabled(userId, 'builtin-html', false)
    await expect(runtime.tools.find(tool => tool.name === 'load_skill')!.execute('call', { name: 'html-delivery' })).rejects.toThrow('授权已失效')
  })

  it('validates bounded parallel child reads, emits separate outcomes and restores a prior receipt without rerunning', async () => {
    await activate('builtin-html')
    const execute = vi.fn(async () => ({ content: [{ type: 'text' as const, text: 'selected content' }], details: undefined }))
    const schema = obj({ version_id: str(), start_line: opt(int()), end_line: opt(int()) })
    const tool: AgentTool<typeof schema> = { name: 'read_text', label: '读取', description: 'Read', parameters: schema, execute }
    const onEvent = vi.fn()
    const receipts = new Map<string, AgentToolResult>()
    const storedOptions = { ...options([tool]), onEvent,
      getReceipt: async (id: string) => receipts.get(id), saveReceipt: async (id: string, result: AgentToolResult) => { receipts.set(id, result) } }
    const selection = selectNativeExtensions(userId, sessionId)
    const batch = createNativeExtensionsRuntime(selection, storedOptions).tools.find(tool => tool.name === 'parallel_read_files')!
    const args = { files: [{ version_id: 'version-1', start_line: 3, end_line: 300 }, { version_id: 'version-2' }] }
    const read = await batch.execute('batch', args)
    expect(contents(read).results).toHaveLength(2)
    expect(execute).toHaveBeenCalledWith('batch:0', { version_id: 'version-1', start_line: 3, end_line: 42 }, expect.objectContaining({ aborted: false }), expect.any(Function))
    expect(onEvent.mock.calls.map(([event]) => event.status)).toEqual(['running', 'running', 'completed', 'completed'])
    const restarted = createNativeExtensionsRuntime(selection, storedOptions).tools.find(tool => tool.name === 'parallel_read_files')!
    expect(await restarted.execute('batch', args)).toEqual(read)
    expect(execute).toHaveBeenCalledTimes(2)
    const group = { files: Array.from({ length: 4 }, (_, index) => ({ version_id: `version-${index}` })) }
    await restarted.execute('batch-2', group)
    await restarted.execute('batch-3', group)
    const resumed = createNativeExtensionsRuntime(selection, storedOptions).tools.find(tool => tool.name === 'parallel_read_files')!
    await expect(resumed.execute('batch-4', group)).rejects.toThrow('余量不足')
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
