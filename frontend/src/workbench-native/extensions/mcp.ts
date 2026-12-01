import { boundedText, record, validateConnectorResource } from './definitions'
import type { NativeConnectorResource, NativeExtensionGrant, NativeExtensionResource } from './definitions'
import { isNativeExtensionGrantActive, readNativeExtensionCatalog, setNativeConnector, validateConnectorEndpoint } from './catalog'
import { combineNativeSignals } from '../abort'
import { sameNativeMCPClient, type NativeMCPLogin } from './oauth'
import { nativePluginAllowed, type NativeExtensionPolicy, type NativeMCPPublicClient } from './policy'

const versions = ['2025-11-25', '2025-06-18', '2025-03-26']
const maximumBody = 96 * 1024
const connections = new Map<number, ReadonlyMCPConnection>()

interface ReadonlyMCPConnection {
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
  revision?: string
  reconnect?: Promise<void>
}

export interface NativeMCPDiscovery {
  endpoint: string
  resources: NativeConnectorResource[]
}

class ConnectorSessionExpired extends Error {
  constructor() { super('连接已失效，请在扩展设置重新连接。') }
}

async function postMCP(connection: ReadonlyMCPConnection, method: string, params: object | undefined, signal?: AbortSignal, notification = false) {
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
  const response = await fetch(connection.endpoint, {
    method: 'POST', headers, signal: combined, mode: 'cors', credentials: 'omit', redirect: 'error', cache: 'no-store',
    body: JSON.stringify({ jsonrpc: '2.0', id, method, params }),
  })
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
  if (reply.error || !Object.prototype.hasOwnProperty.call(reply, 'result')) throw new Error('连接器未完成只读请求。')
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

async function initialize(connection: ReadonlyMCPConnection, signal?: AbortSignal) {
  const initialized = await postMCP(connection, 'initialize', {
    protocolVersion: versions[0], capabilities: {}, clientInfo: { name: 'HaHaCode Workspace', version: '1.0.0' },
  }, signal)
  if (typeof initialized?.protocolVersion !== 'string' || !versions.includes(initialized.protocolVersion)) {
    throw new Error('连接器使用了不受支持的 MCP 协议版本。')
  }
  const capabilities = record(initialized.capabilities)
  if (!capabilities.resources || typeof capabilities.resources !== 'object') throw new Error('该 MCP 服务未提供可读资源。')
  connection.protocol = initialized.protocolVersion
  await postMCP(connection, 'notifications/initialized', undefined, signal, true)
}

async function discoverResources(connection: ReadonlyMCPConnection, signal?: AbortSignal) {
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

export async function discoverNativeMCPResources(userId: number, input: { endpoint: string; token?: string; login?: NativeMCPLogin }, signal?: AbortSignal): Promise<NativeMCPDiscovery> {
  const endpoint = validateConnectorEndpoint(input.endpoint)
  if (input.login && input.login.client.resource !== endpoint) throw new Error('连接器令牌与资源地址不匹配。')
  const token = input.login?.token ?? input.token?.trim()
  if (!Number.isSafeInteger(userId) || userId < 1) throw new Error('请选择有效的工作台账号。')
  if (token && !/^[!-~]{1,4096}$/.test(token)) throw new Error('访问令牌格式无效。')
  connections.get(userId)?.state.abort()
  const connection: ReadonlyMCPConnection = { userId, endpoint, token, oauth: input.login?.client, expiresAt: input.login?.expiresAt, state: new AbortController(), protocol: versions[0]!, nextRequestId: 1 }
  connections.set(userId, connection)
  try {
    await initialize(connection, signal)
    connection.resources = await discoverResources(connection, signal)
    return { endpoint, resources: connection.resources }
  } catch (error) {
    if (connections.get(userId) === connection) connections.delete(userId)
    throw error
  }
}

export async function approveNativeMCPResources(userId: number, sessionId: string, discovery: NativeMCPDiscovery, selected: string[]): Promise<void> {
  const connection = connections.get(userId)
  const uris = new Set(selected)
  const resources = connection?.resources?.filter(resource => uris.has(resource.uri))
  if (!connection || connection.endpoint !== discovery.endpoint || !resources?.length || resources.length !== uris.size || resources.length > 24) {
    throw new Error('请选择刚刚发现的 1 至 24 个资源。')
  }
  const revision = crypto.randomUUID()
  await setNativeConnector(userId, { id: crypto.randomUUID(), revision, sessionId, endpoint: connection.endpoint,
    name: new URL(connection.endpoint).hostname, resources })
  connection.revision = revision
}

export function nativeMCPConnectionAllowed(userId: number, policy: NativeExtensionPolicy): boolean {
  const connection = connections.get(userId)
  if (!connection || !nativePluginAllowed(policy, 'builtin-readonly-mcp')) return false
  if (connection.oauth) return sameNativeMCPClient(connection.oauth, policy.oauth)
  return policy.allow_direct_mcp
}

export function closeNativeMCPConnection(userId: number): void {
  connections.get(userId)?.state.abort()
  connections.delete(userId)
}

export async function revokeNativeMCPResources(userId: number): Promise<void> {
  closeNativeMCPConnection(userId)
  await setNativeConnector(userId)
}

export async function readNativeExtensionResource(grant: NativeExtensionGrant, uri: string, signal?: AbortSignal): Promise<NativeExtensionResource> {
  if (grant.kind !== 'connector' || !isNativeExtensionGrantActive(grant)) throw new Error('连接器读取授权已经失效。')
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
    if (!isNativeExtensionGrantActive(grant)) throw new Error('连接器读取授权已经失效。')
    connection.reconnect ??= (async () => {
      connection.remoteSession = undefined
      await initialize(connection, signal)
    })().finally(() => { connection.reconnect = undefined })
    await connection.reconnect
    signal?.throwIfAborted()
    if (!isNativeExtensionGrantActive(grant)) throw new Error('连接器读取授权已经失效。')
    result = await postMCP(connection, 'resources/read', { uri }, signal)
  }
  if (!isNativeExtensionGrantActive(grant) || connections.get(grant.userId) !== connection || connection.state.signal.aborted) {
    throw new Error('连接器读取授权已经失效。')
  }
  if (!Array.isArray(result?.contents) || result.contents.length !== 1) throw new Error('连接器返回了不受支持的资源内容。')
  const content = record(result.contents[0])
  if (content.uri !== uri) throw new Error('连接器返回的资源和已授权地址不一致。')
  const mimeType = typeof content.mimeType === 'string' ? boundedText(content.mimeType, 128, '资源格式') : undefined
  return { uri, mimeType, text: boundedText(content.text, 16_384, '资源正文', true) }
}
