import { compile } from '@earendil-works/pi-schema'
import { boundedText, maxConnectorArguments, record, validateConnectorResource, validateConnectorTool } from './definitions'
import type { NativeConnectorCall, NativeConnectorCallResult, NativeConnectorResource, NativeConnectorTool, NativeExtensionGrant, NativeExtensionResource } from './definitions'
import { isNativeExtensionGrantActive, isNativePluginEnabledFor, readNativeExtensionCatalog, setNativeConnector, validateConnectorEndpoint } from './catalog'
import { combineNativeSignals } from '../abort'
import { sameNativeMCPClient, type NativeMCPLogin } from './oauth'
import { nativePluginAllowed, type NativeExtensionPolicy, type NativeMCPPublicClient } from './policy'

const versions = ['2025-11-25', '2025-06-18', '2025-03-26']
const maximumBody = 96 * 1024
const connections = new Map<number, NativeMCPConnection>()

interface NativeMCPConnection {
  userId: number
  endpoint: string
  state: AbortController
  token?: string
  oauth?: NativeMCPPublicClient
  expiresAt?: number
  protocol: string
  remoteSession?: string
  nextRequestId: number
  resources?: NativeConnectorResource[]
  tools?: NativeConnectorTool[]
  supportsResources?: boolean
  supportsTools?: boolean
  revision?: string
  reconnect?: Promise<void>
}

export interface NativeMCPDiscovery {
  endpoint: string
  resources: NativeConnectorResource[]
  tools: NativeConnectorTool[]
}

export function nativeMCPToolUploadAvailable(): boolean {
  try {
    let duplexRead = false
    const request = new Request('https://example.com', {
      method: 'POST', body: new ReadableStream(),
      get duplex() { duplexRead = true; return 'half' },
    } as RequestInit)
    return duplexRead && !request.headers.has('Content-Type')
  } catch { return false }
}

class ConnectorSessionExpired extends Error {
  constructor() { super('连接已失效，请在扩展设置重新连接。') }
}

async function postMCP(connection: NativeMCPConnection, method: string, params: object | undefined, signal?: AbortSignal, notification = false) {
  const signals = [connection.state.signal, AbortSignal.timeout(12_000)]
  if (signal) signals.push(signal)
  const combined = combineNativeSignals(signals)
  if (connection.expiresAt !== undefined && Date.now() >= connection.expiresAt) throw new Error('连接器登录已过期，请重新授权。')
  const id = notification ? undefined : connection.nextRequestId++
  const headers = new Headers({ 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream' })
  if (method !== 'initialize') headers.set('MCP-Protocol-Version', connection.protocol)
  if (connection.remoteSession) headers.set('Mcp-Session-Id', connection.remoteSession)
  if (connection.token) headers.set('Authorization', `Bearer ${connection.token}`)
  const expected = connection.remoteSession
  // Chrome can replay a buffered HTTP POST if the connection closes before
  // the response starts. A half-duplex upload stream makes this body
  // non-rewindable. Write-capable tools require browser/server streaming
  // request support, while the resource path keeps its existing compatibility.
  const json = JSON.stringify({ jsonrpc: '2.0', id, method, params })
  const execution = method === 'tools/call'
  const body = execution ? new ReadableStream<Uint8Array>({
    start(controller) {
      controller.enqueue(new TextEncoder().encode(json))
      controller.close()
    },
  }) : json
  const request: RequestInit & { duplex?: 'half' } = {
    method: 'POST', headers, signal: combined, mode: 'cors', credentials: 'omit', redirect: 'error', cache: 'no-store', body,
    ...(execution && { duplex: 'half' }),
  }
  const response = await fetch(connection.endpoint, request)
  const abortBody = () => response.body?.cancel().catch(() => {})
  if (!response.ok) {
    void abortBody()
    if (response.status === 404 && expected) throw new ConnectorSessionExpired()
    if (response.status === 401 || response.status === 403) throw new Error('连接器登录已失效或缺少权限，请重新连接。')
    throw new Error(`连接器返回 HTTP ${response.status}。`)
  }
  if (method === 'initialize') {
    const remote = response.headers.get('Mcp-Session-Id')
    if (remote && !/^[!-~]{1,256}$/.test(remote)) { void abortBody(); throw new Error('连接器返回了无效的会话标识。') }
    connection.remoteSession = remote || undefined
  }
  if (notification) { void abortBody(); return }
  const type = response.headers.get('content-type')?.toLowerCase().split(';')[0]?.trim()
  if (type !== 'application/json' && type !== 'text/event-stream') { void abortBody(); throw new Error('连接器返回格式无效。') }
  return readMCPResponse(response, type === 'text/event-stream', id!)
}

function decodeReply(value: unknown, id: number) {
  const reply = record(value)
  if (reply.jsonrpc !== '2.0' || reply.id !== id) return undefined
  if (reply.error || !Object.prototype.hasOwnProperty.call(reply, 'result')) throw new Error('连接器未完成请求。')
  return record(reply.result)
}

async function readMCPResponse(response: Response, sse: boolean, id: number) {
  const reader = response.body?.getReader()
  if (!reader) throw new Error('连接器响应为空。')
  const decoder = new TextDecoder('utf-8', { fatal: true })
  let bytes = 0
  let buffer = ''
  try {
    for (;;) {
      const chunk = await reader.read()
      bytes += chunk.value?.byteLength ?? 0
      if (bytes > maximumBody) throw new Error('连接器响应超过大小限制。')
      buffer += decoder.decode(chunk.value, { stream: !chunk.done })
      if (sse) {
        for (let boundary = /\r?\n\r?\n/.exec(buffer); boundary; boundary = /\r?\n\r?\n/.exec(buffer)) {
          const frame = buffer.slice(0, boundary.index)
          buffer = buffer.slice(boundary.index + boundary[0].length)
          const data = frame.split(/\r?\n/).filter(line => line.startsWith('data:')).map(line => line.slice(5).trimStart()).join('\n')
          if (!data) continue
          const reply = decodeReply(JSON.parse(data), id)
          if (reply) return reply
        }
      }
      if (chunk.done) break
    }
    if (!sse) {
      const reply = decodeReply(JSON.parse(buffer), id)
      if (reply) return reply
    }
    throw new Error('连接器未返回对应的请求结果。')
  } finally {
    void reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}

async function initialize(connection: NativeMCPConnection, signal?: AbortSignal) {
  const initialized = await postMCP(connection, 'initialize', {
    protocolVersion: versions[0], capabilities: {}, clientInfo: { name: 'HaHaCode Workspace', version: '1.0.0' },
  }, signal)
  if (typeof initialized?.protocolVersion !== 'string' || !versions.includes(initialized.protocolVersion)) {
    throw new Error('连接器使用了不受支持的 MCP 协议版本。')
  }
  const capabilities = record(initialized.capabilities)
  connection.supportsResources = !!capabilities.resources && typeof capabilities.resources === 'object'
  connection.supportsTools = !!capabilities.tools && typeof capabilities.tools === 'object'
  if (!connection.supportsResources && !connection.supportsTools) throw new Error('该 MCP 服务未提供资源或工具。')
  connection.protocol = initialized.protocolVersion
  await postMCP(connection, 'notifications/initialized', undefined, signal, true)
}

async function discoverResources(connection: NativeMCPConnection, signal?: AbortSignal) {
  const resources = new Map<string, NativeConnectorResource>()
  const cursors = new Set<string>()
  let cursor: string | undefined
  do {
    const reply = await postMCP(connection, 'resources/list', cursor ? { cursor } : {}, signal)
    if (!Array.isArray(reply?.resources)) throw new Error('连接器返回了无效的资源列表。')
    for (const entry of reply.resources) {
      const resource = validateConnectorResource(entry)
      if (resources.has(resource.uri)) throw new Error('连接器返回了重复的资源。')
      resources.set(resource.uri, resource)
      if (resources.size > 96) throw new Error('该来源的资源超过 96 项，请选择范围更小的连接。')
    }
    cursor = typeof reply.nextCursor === 'string' ? boundedText(reply.nextCursor, 1024, '资源游标') : undefined
    if (cursor) {
      if (cursors.size >= 3 || cursors.has(cursor)) throw new Error('连接器资源分页超过限制。')
      cursors.add(cursor)
    }
  } while (cursor)
  return [...resources.values()]
}

async function discoverTools(connection: NativeMCPConnection, signal?: AbortSignal) {
  const tools = new Map<string, NativeConnectorTool>()
  const names = new Set<string>()
  const cursors = new Set<string>()
  let cursor: string | undefined
  do {
    const reply = await postMCP(connection, 'tools/list', cursor ? { cursor } : {}, signal)
    if (!Array.isArray(reply?.tools)) throw new Error('连接器返回了无效的工具列表。')
    for (const item of reply.tools) {
      if (names.size >= 96) throw new Error('该来源的工具超过 96 项，请选择范围更小的连接。')
      const name = boundedText(record(item).name, 128, '连接器工具名')
      if (names.has(name)) throw new Error('连接器返回了重复的工具。')
      names.add(name)
      let tool: NativeConnectorTool
      try {
        tool = validateConnectorTool(item)
        compile(tool.inputSchema)
      } catch { continue }
      tools.set(tool.name, tool)
    }
    cursor = typeof reply.nextCursor === 'string' ? boundedText(reply.nextCursor, 1024, '工具游标') : undefined
    if (cursor) {
      if (cursors.size >= 3 || cursors.has(cursor)) throw new Error('连接器工具分页超过限制。')
      cursors.add(cursor)
    }
  } while (cursor)
  return [...tools.values()]
}

export async function discoverNativeMCPResources(userId: number, input: { endpoint: string; token?: string; login?: NativeMCPLogin }, signal?: AbortSignal): Promise<NativeMCPDiscovery> {
  const endpoint = validateConnectorEndpoint(input.endpoint)
  if (input.login && input.login.client.resource !== endpoint) throw new Error('连接器令牌与资源地址不匹配。')
  const token = input.login?.token ?? input.token?.trim()
  if (!Number.isSafeInteger(userId) || userId < 1) throw new Error('请选择有效的工作台账号。')
  if (token && !/^[!-~]{1,4096}$/.test(token)) throw new Error('访问令牌格式无效。')
  connections.get(userId)?.state.abort()
  const connection: NativeMCPConnection = { userId, endpoint, token, oauth: input.login?.client, expiresAt: input.login?.expiresAt, state: new AbortController(), protocol: versions[0]!, nextRequestId: 1 }
  connections.set(userId, connection)
  try {
    await initialize(connection, signal)
    const [resources, tools] = await Promise.all([
      connection.supportsResources ? discoverResources(connection, signal) : [],
      connection.supportsTools && !connection.oauth ? discoverTools(connection, signal) : [],
    ])
    connection.resources = resources
    connection.tools = tools
    return structuredClone({ endpoint, resources, tools })
  } catch (error) {
    if (connections.get(userId) === connection) connections.delete(userId)
    throw error
  }
}

export async function approveNativeMCPResources(
  userId: number, sessionId: string, discovery: NativeMCPDiscovery, selected: string[], selectedTools: string[] = [],
  projectId?: string,
): Promise<void> {
  const entry = readNativeExtensionCatalog(userId).plugins.find(item => item.plugin.id === 'builtin-readonly-mcp')
  if (!isNativePluginEnabledFor(entry, sessionId, projectId)) throw new Error('当前对话未启用 MCP 连接器。')
  const connection = connections.get(userId)
  const uris = new Set(selected)
  const names = new Set(selectedTools)
  const resources = connection?.resources?.filter(resource => uris.has(resource.uri)) ?? []
  const tools = connection?.tools?.filter(tool => names.has(tool.name)) ?? []
  if (!connection || connection.endpoint !== discovery.endpoint || (!resources.length && !tools.length) ||
      resources.length !== uris.size || resources.length > 24 || tools.length !== names.size || tools.length > 12) {
    throw new Error('请从当前连接选择资源或工具。最多可选 24 个资源和 12 个工具。')
  }
  if (resources.some(resource => !discovery.resources.some(item => JSON.stringify(item) === JSON.stringify(resource))) ||
      tools.some(tool => !discovery.tools.some(item => JSON.stringify(item) === JSON.stringify(tool)))) {
    throw new Error('连接器发现结果已更新，请重新选择。')
  }
  const revision = crypto.randomUUID()
  await setNativeConnector(userId, { id: crypto.randomUUID(), revision, sessionId, endpoint: connection.endpoint,
    name: new URL(connection.endpoint).hostname, resources, tools })
  connection.revision = revision
}

export function nativeMCPConnectionAllowed(userId: number, policy: NativeExtensionPolicy): boolean {
  const connection = connections.get(userId)
  if (!connection || !nativePluginAllowed(policy, 'builtin-readonly-mcp')) return false
  if (connection.oauth) return sameNativeMCPClient(connection.oauth, policy.oauth)
  return policy.allow_direct_mcp
}

export function nativeMCPAuthorizationLive(userId: number, revision: string): boolean {
  const connection = connections.get(userId)
  return !!connection && connection.revision === revision && !connection.state.signal.aborted &&
    (connection.expiresAt === undefined || Date.now() < connection.expiresAt)
}

export function closeNativeMCPConnection(userId: number): void {
  connections.get(userId)?.state.abort()
  connections.delete(userId)
}

export async function revokeNativeMCPResources(userId: number): Promise<void> {
  closeNativeMCPConnection(userId)
  await setNativeConnector(userId)
}

export async function readNativeExtensionResource(grant: NativeExtensionGrant, uri: string, signal?: AbortSignal,
  projectId?: string): Promise<NativeExtensionResource> {
  if (grant.kind !== 'connector' || !isNativeExtensionGrantActive(grant, projectId)) throw new Error('连接器读取授权已经失效。')
  const selected = readNativeExtensionCatalog(grant.userId).connector
  if (!selected?.resources.some(resource => resource.uri === uri)) throw new Error('此资源未授权给当前会话。')
  const connection = connections.get(grant.userId)
  if (connection?.revision !== grant.revision || connection.endpoint !== selected.endpoint) {
    throw new Error('请在扩展设置重新连接。浏览器会话中的登录凭据已释放。')
  }
  let result: Awaited<ReturnType<typeof postMCP>>
  try { result = await postMCP(connection, 'resources/read', { uri }, signal) }
  catch (error) {
    if (!(error instanceof ConnectorSessionExpired)) throw error
    if (!isNativeExtensionGrantActive(grant, projectId)) throw new Error('连接器读取授权已经失效。')
    connection.reconnect ??= (async () => {
      connection.remoteSession = undefined
      await initialize(connection, signal)
    })().finally(() => { connection.reconnect = undefined })
    await connection.reconnect
    signal?.throwIfAborted()
    if (!isNativeExtensionGrantActive(grant, projectId)) throw new Error('连接器读取授权已经失效。')
    result = await postMCP(connection, 'resources/read', { uri }, signal)
  }
  if (!isNativeExtensionGrantActive(grant, projectId) || connections.get(grant.userId) !== connection || connection.state.signal.aborted) {
    throw new Error('连接器读取授权已经失效。')
  }
  if (!Array.isArray(result?.contents) || result.contents.length !== 1) throw new Error('连接器返回了不受支持的资源内容。')
  const content = record(result.contents[0])
  if (content.uri !== uri) throw new Error('连接器返回的资源和已授权地址不一致。')
  const mimeType = typeof content.mimeType === 'string' ? boundedText(content.mimeType, 128, '资源格式') : undefined
  return { uri, mimeType, text: boundedText(content.text, 16_384, '资源正文', true) }
}

export async function callNativeExtensionTool(
  grant: NativeExtensionGrant, call: NativeConnectorCall, assertAllowed: () => void | Promise<void>, signal: AbortSignal, projectId?: string,
): Promise<NativeConnectorCallResult> {
  if (!nativeMCPToolUploadAvailable()) throw new Error('当前浏览器不支持 MCP 工具安全提交所需的流式上传。')
  const selected = readNativeExtensionCatalog(grant.userId).connector
  const tool = selected?.tools?.find(item => item.name === call.tool.name)
  const connection = connections.get(grant.userId)
  const contract = JSON.stringify(validateConnectorTool(call.tool))
  if (grant.kind !== 'connector' || !isNativeExtensionGrantActive(grant, projectId) || !selected || selected.endpoint !== call.endpoint ||
      !tool || JSON.stringify(tool) !== contract || connection?.oauth ||
      connection?.revision !== grant.revision || connection.endpoint !== selected.endpoint) {
    throw new Error('工具授权或连接已变化，请重新连接并授权。')
  }
  const args = record(JSON.parse(boundedText(call.arguments, maxConnectorArguments, '工具参数')))
  if (!compile(tool.inputSchema).check(args)) throw new Error('工具参数与已授权规范不一致。')
  const current = (await discoverTools(connection, signal)).find(item => item.name === tool.name)
  await assertAllowed()
  signal.throwIfAborted()
  if (JSON.stringify(current) !== contract || !isNativeExtensionGrantActive(grant, projectId) || connections.get(grant.userId) !== connection ||
      connection.state.signal.aborted) throw new Error('工具规范或授权已变化，请重新连接并授权。')
  try {
    const requestId = connection.nextRequestId
    const reply = await postMCP(connection, 'tools/call', { name: tool.name, arguments: args }, signal)
    if (!reply || (!Array.isArray(reply.content) && reply.structuredContent === undefined)) return { status: 'uncertain' }
    const contents = Array.isArray(reply?.content) ? reply.content : []
    const text = contents.flatMap(item => {
      const entry = record(item)
      return entry.type === 'text' && typeof entry.text === 'string' ? [entry.text] : []
    }).join('\n').slice(0, 12_000)
    const structured = reply?.structuredContent
    const structuredText = !text && structured !== undefined ? JSON.stringify(structured).slice(0, 12_000) : ''
    return { status: reply?.isError === true ? 'failed' : 'completed', text: text || structuredText, requestId }
  } catch {
    // A lost response cannot prove the remote action was rejected. There is
    // no universal MCP receipt lookup or idempotency key for tools/call.
    return { status: 'uncertain' }
  }
}
