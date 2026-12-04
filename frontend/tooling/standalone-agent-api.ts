import { createHash, randomBytes } from 'node:crypto'
import { closeSync, constants, fstatSync, fsyncSync, lstatSync, mkdirSync, openSync, readFileSync, renameSync, unlinkSync, writeFileSync } from 'node:fs'
import type { Stats } from 'node:fs'
import type { IncomingMessage, ServerResponse } from 'node:http'
import { homedir } from 'node:os'
import { join } from 'node:path'
import type { Plugin } from 'vite'

export interface StandaloneAgentOptions {
  baseUrl?: string
  apiKey?: string
  model?: string
  settingsDirectory?: string
}

export const standalonePublicSettings = {
  site_name: 'HaHaCode Agent',
  site_subtitle: '本机工作台',
  version: 'standalone',
  registration_enabled: false,
  subscription_enabled: false,
  payment_enabled: false,
  backend_mode_enabled: false,
  balance_low_notify_enabled: false,
  available_channels_enabled: false,
  model_plaza_enabled: false,
  mcp_enabled: false,
  risk_control_enabled: false,
  custom_menu_items: [],
  media_bar_enabled: false,
  media_bar_items: [],
  custom_endpoints: [],
}

type ObjectData = Record<string, unknown>
type OperationStatus = 'running' | 'succeeded' | 'failed' | 'cancelled' | 'unknown'
type ModelOperation = {
  id: string
  digest?: string
  status: OperationStatus
  httpStatus: number
  code?: string
  retryable?: boolean
  cancelled: boolean
  purged: boolean
  controller: AbortController
  frames: string[]
  bytes: number
  cursor: number
  expiresAt: number
  listeners: Set<() => void>
}

type Upstream = { baseUrl: string; apiKey: string; models: string[] }
const emptyUpstream: Upstream = { baseUrl: '', apiKey: '', models: [] }
const settingsFileName = 'hahacode-agent-model-settings.json'
const configurationRequired = '请先在模型设置中填写 Responses API 地址和模型 ID。'
const uuidPattern = /^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/
const responsePath = /^\/api\/v1\/workbench\/model-operations\/([a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12})(?:\/(events|cancel))?$/
const maxModelRequest = 2 * 1024 * 1024
const maxOperationReplay = 4 * 1024 * 1024
const maximumOperations = 128
const maxStoredReplay = 24 * 1024 * 1024
const maxConcurrentOperations = 4
const replayRetention = 10 * 60_000
const receiptRetention = 60 * 60_000
const oneDay = 24 * 60 * 60
const privateSettingsPath = '/api/v1/workbench/standalone/settings'
const searchOrigin = 'https://hahacode.com'
const searchPath = '/v1/hahacode/search'
const readPath = '/v1/hahacode/read'
const localWebReadPath = '/api/v1/workbench/read'
const localPayloadPath = '/api/v1/workbench/native-operation-payloads/'
type SearchCapability = { allowed: boolean; configured: boolean; provider?: string; price?: number }
type SearchOperation = { digest: string; settings: string }

class RequestFailure extends Error {
  constructor(readonly status: number, readonly reason: string, message: string) { super(message) }
}

function record(value: unknown): ObjectData | undefined {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as ObjectData : undefined
}

function isLoopback(host: string) {
  return host === 'localhost' || host === '127.0.0.1' || host === '[::1]' || host === '::1' || host === '::ffff:127.0.0.1'
}

function localRequest(req: IncomingMessage) {
  if (!req.socket.remoteAddress || !isLoopback(req.socket.remoteAddress)) return false
  const host = req.headers.host
  if (!host || !/^(?:localhost|127\.0\.0\.1|\[::1\])(?::\d{1,5})?$/i.test(host)) return false
  const origin = req.headers.origin
  return (!origin || origin === 'http://' + host || origin === 'https://' + host) &&
    (req.headers['sec-fetch-site'] === undefined || req.headers['sec-fetch-site'] === 'none' || req.headers['sec-fetch-site'] === 'same-origin')
}

function json(res: ServerResponse, status: number, data: unknown) {
  if (res.destroyed) return
  res.writeHead(status, { 'Content-Type': 'application/json; charset=utf-8', 'Cache-Control': 'no-store',
    'X-Content-Type-Options': 'nosniff' })
  res.end(JSON.stringify(data))
}

async function boundedJSON(response: Response, limit: number) {
  if (!response.body) throw new Error('Empty upstream body')
  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  let size = 0
  let raw = ''
  try {
    for (;;) {
      const chunk = await reader.read()
      if (chunk.done) return JSON.parse(raw + decoder.decode()) as unknown
      size += chunk.value.length
      if (size > limit) throw new Error('Upstream response too large')
      raw += decoder.decode(chunk.value, { stream: true })
    }
  } finally {
    void reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}

function success(res: ServerResponse, data: unknown) {
  json(res, 200, { code: 0, message: 'success', data })
}

function error(res: ServerResponse, status: number, code: string, message = code) {
  json(res, status, { code: status, reason: code, message })
}

async function readInput(req: IncomingMessage, limit: number) {
  if (!/^application\/json(?:\s*;|$)/i.test(req.headers['content-type'] ?? '')) {
    throw new RequestFailure(415, 'INVALID_CONTENT_TYPE', '请发送 JSON 请求。')
  }
  const chunks: Buffer[] = []
  let size = 0
  for await (const chunk of req) {
    size += chunk.length
    if (size > limit) throw new RequestFailure(413, 'REQUEST_TOO_LARGE', '本地请求内容超过上限。')
    chunks.push(chunk)
  }
  const raw = Buffer.concat(chunks).toString('utf8')
  let value: ObjectData | undefined
  try { value = record(JSON.parse(raw)) } catch { /* Invalid JSON is rejected below. */ }
  if (!value) throw new RequestFailure(400, 'INVALID_REQUEST', 'JSON 请求格式有误。')
  return { raw, value }
}

function validateUpstream(baseUrl: string, apiKey: string, model: string): Upstream {
  const modelIds = [...new Set(model.split(',').map(id => id.trim()).filter(Boolean))]
  if (modelIds.length > 16 || modelIds.some(id => id.length > 180 || [...id].some(char => char.charCodeAt(0) < 32 || char.charCodeAt(0) === 127))) {
    throw new RequestFailure(400, 'INVALID_MODEL', '模型 ID 无效。')
  }
  if (apiKey.length > 4096 || [...apiKey].some(char => char.charCodeAt(0) <= 32 || char.charCodeAt(0) >= 127)) {
    throw new RequestFailure(400, 'INVALID_CREDENTIAL', 'API Key 格式无效。')
  }
  const base = baseUrl.trim()
  if (!base) return { ...emptyUpstream, models: modelIds }
  let parsed: URL
  try { parsed = new URL(base) } catch { throw new RequestFailure(400, 'INVALID_UPSTREAM', '请填写有效的 Responses API 基础地址。') }
  const local = isLoopback(parsed.hostname)
  const normalized = parsed.href.replace(/\/+$/, '')
  if (base.length > 2048 || (parsed.protocol !== 'https:' && !(local && parsed.protocol === 'http:')) ||
    parsed.username || parsed.password || parsed.search || parsed.hash || normalized.endsWith('/responses') ||
    (apiKey && parsed.protocol !== 'https:')) {
    throw new RequestFailure(400, 'INVALID_UPSTREAM', '地址须为 HTTPS 或本机 HTTP 基础地址，例如 http://127.0.0.1:8000/v1。')
  }
  return { baseUrl: normalized, apiKey, models: modelIds }
}

function hasModelConfiguration(upstream: Upstream) {
  return !!upstream.baseUrl && upstream.models.length > 0 &&
    (!!upstream.apiKey || isLoopback(new URL(upstream.baseUrl).hostname))
}

function verifyPrivateStats(stats: Stats) {
  if ((process.getuid && stats.uid !== process.getuid()) ||
    (process.platform !== 'win32' && (stats.mode & 0o077) !== 0)) {
    throw new Error('Settings storage permissions are not private')
  }
}

function verifySettingsDirectory(directory: string) {
  const stats = lstatSync(directory)
  if (!stats.isDirectory()) throw new Error('Invalid settings directory')
  verifyPrivateStats(stats)
}

function settingsErrorCode(cause: unknown) {
  return record(cause)?.code
}

function readSavedUpstream(directory: string): Upstream | undefined {
  let fd: number
  try {
    verifySettingsDirectory(directory)
    fd = openSync(join(directory, settingsFileName), constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK)
  } catch (cause) {
    if (settingsErrorCode(cause) === 'ENOENT') return
    throw cause
  }
  try {
    const stats = fstatSync(fd)
    if (!stats.isFile() || stats.size > 32 * 1024) throw new Error('Invalid settings file')
    verifyPrivateStats(stats)
    const value = record(JSON.parse(readFileSync(fd, 'utf8')))
    if (value?.version !== 1 || typeof value.base_url !== 'string' ||
      typeof value.model !== 'string' || typeof value.api_key !== 'string') {
      throw new Error('Invalid saved model settings')
    }
    const upstream = validateUpstream(value.base_url, value.api_key, value.model)
    if (!hasModelConfiguration(upstream)) throw new Error('Incomplete saved model settings')
    return upstream
  } finally {
    closeSync(fd)
  }
}

function writeSavedUpstream(directory: string, upstream: Upstream) {
  mkdirSync(directory, { recursive: true, mode: 0o700 })
  verifySettingsDirectory(directory)
  const temp = join(directory, '.hahacode-agent-model-settings-' + randomBytes(16).toString('hex') + '.tmp')
  const fd = openSync(temp, 'wx', 0o600)
  try {
    try {
      writeFileSync(fd, JSON.stringify({
        version: 1, base_url: upstream.baseUrl, model: upstream.models.join(', '), api_key: upstream.apiKey,
      }), 'utf8')
      fsyncSync(fd)
    } finally {
      closeSync(fd)
    }
    renameSync(temp, join(directory, settingsFileName))
  } catch (cause) {
    try { unlinkSync(temp) } catch { /* Leave any private temp file for manual recovery. */ }
    throw cause
  }
}

function endpointFor(base: string) {
  return base + '/responses'
}

function supportsRemoteSearch(upstream: Upstream) {
  return !!upstream.apiKey && !!upstream.baseUrl && new URL(upstream.baseUrl).origin === searchOrigin
}

function searchIdentity(upstream: Upstream) {
  return createHash('sha256').update(upstream.baseUrl).update('\0').update(upstream.apiKey).digest('hex')
}

function receipt(op: ModelOperation) {
  return {
    operation_id: op.id, request_id: 'standalone-model-' + op.id, status: op.status,
    http_status: op.httpStatus, error_code: op.code, retryable: op.retryable ?? false,
    cancel_requested: op.cancelled, replay_expired: op.purged, last_event_id: op.cursor,
  }
}

async function readEvents(response: Response, onEvent: (value: ObjectData) => boolean) {
  if (!response.body) return
  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  let pending = ''
  const flush = (frame: string) => {
    const data: string[] = []
    let type = ''
    for (const line of frame.split(/\r?\n/)) {
      if (line.startsWith('data:')) data.push(line.slice(5).trimStart())
      if (line.startsWith('event:')) type = line.slice(6).trim()
    }
    if (!data.length || data.join('\n') === '[DONE]') return true
    const value = record(JSON.parse(data.join('\n')))
    if (!value) throw new Error('Invalid upstream SSE')
    if (typeof value.type !== 'string' && type) value.type = type
    if (typeof value.type !== 'string') throw new Error('Invalid upstream SSE event type')
    return onEvent(value)
  }
  try {
    for (;;) {
      const chunk = await reader.read()
      if (chunk.done) {
        pending += decoder.decode()
        if (pending.trim()) flush(pending)
        return
      }
      pending += decoder.decode(chunk.value, { stream: true })
      let boundary = /\r?\n\r?\n/.exec(pending)
      while (boundary) {
        if (boundary.index > maxOperationReplay || !flush(pending.slice(0, boundary.index))) return
        pending = pending.slice(boundary.index + boundary[0].length)
        boundary = /\r?\n\r?\n/.exec(pending)
      }
      if (pending.length > maxOperationReplay) throw new Error('Upstream SSE frame too large')
    }
  } finally {
    void reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}

function newOperation(id: string, digest?: string): ModelOperation {
  return {
    id, digest, status: 'running', httpStatus: 200, cancelled: false, purged: false,
    controller: new AbortController(), frames: [], bytes: 0, cursor: 0, expiresAt: Date.now() + receiptRetention,
    listeners: new Set(),
  }
}

function configuredSettings(upstream: Upstream, configurationError?: string) {
  return {
    base_url: upstream.baseUrl, model: upstream.models.join(', '), has_api_key: !!upstream.apiKey,
    configured: hasModelConfiguration(upstream), configuration_error: configurationError,
  }
}

function useOperations() {
  const operations = new Map<string, ModelOperation>()
  let storedBytes = 0
  let active = 0

  function notify(op: ModelOperation) {
    for (const send of op.listeners) send()
  }

  function purge(op: ModelOperation) {
    storedBytes -= op.bytes
    op.bytes = 0
    op.frames.length = 0
    op.purged = true
    notify(op)
  }

  function prune() {
    const now = Date.now()
    for (const [id, op] of operations) {
      if (op.status === 'running') continue
      if (op.expiresAt <= now) {
        purge(op)
        operations.delete(id)
      } else if (op.expiresAt <= now + receiptRetention - replayRetention && !op.purged) purge(op)
    }
  }

  function terminate(op: ModelOperation, status: OperationStatus, code?: string, httpStatus = 200, retryable = false) {
    if (op.status !== 'running') return
    op.status = status
    op.code = code
    op.httpStatus = httpStatus
    op.retryable = retryable
    op.expiresAt = Date.now() + receiptRetention
    notify(op)
  }

  function append(op: ModelOperation, event: ObjectData) {
    const frame = `id: ${op.cursor + 1}\ndata: ${JSON.stringify(event)}\n\n`
    const bytes = Buffer.byteLength(frame)
    if (bytes > maxOperationReplay - op.bytes || bytes > maxStoredReplay - storedBytes) {
      terminate(op, 'unknown', 'MODEL_RESPONSE_TOO_LARGE')
      op.controller.abort()
      return false
    }
    op.frames.push(frame)
    op.bytes += bytes
    op.cursor++
    storedBytes += bytes
    return true
  }

  function cancel(op: ModelOperation, forget = false) {
    op.cancelled = true
    if (forget) purge(op)
    if (op.status === 'running') {
      terminate(op, 'cancelled', 'MODEL_OPERATION_CANCELLED')
      op.controller.abort()
    }
  }

  async function forward(op: ModelOperation, request: ObjectData, upstream: Upstream) {
    let timeout: ReturnType<typeof setTimeout> | undefined
    const receive = (event: ObjectData) => {
      if (op.status !== 'running') return false
      const response = record(event.response)
      const kind = event.type
      if (kind === 'error' || kind === 'response.failed' || response?.status === 'failed') {
        terminate(op, 'failed', 'MODEL_RESPONSE_FAILED', 502)
        return false
      }
      if (kind === 'response.cancelled' || kind === 'response.canceled' || response?.status === 'cancelled' || response?.status === 'canceled') {
        cancel(op)
        return false
      }
      const done = kind === 'response.completed' || kind === 'response.done' || kind === 'response.incomplete'
      if (done && (!response || (response.status && response.status !== 'completed' && response.status !== 'incomplete'))) {
        terminate(op, 'unknown', 'MODEL_STREAM_FINISH_MISSING')
        return false
      }
      if (!append(op, event)) return false
      if (!done) {
        notify(op)
        return true
      }
      terminate(op, 'succeeded')
      return false
    }
    try {
      const signal = op.controller.signal
      timeout = setTimeout(() => {
        terminate(op, 'unknown', 'MODEL_STREAM_TIMEOUT')
        op.controller.abort()
      }, 300_000)
      const response = await fetch(endpointFor(upstream.baseUrl), {
        method: 'POST', redirect: 'error', signal,
        headers: {
          'Content-Type': 'application/json',
          'Accept': 'text/event-stream',
          ...(upstream.apiKey && { 'Authorization': 'Bearer ' + upstream.apiKey }),
        },
        body: JSON.stringify(request),
      })
      if (!response.ok) {
        await response.body?.cancel().catch(() => {})
        const limited = response.status === 429
        const knownRejection = response.status >= 400 && response.status < 500 && response.status !== 408
        terminate(op, knownRejection ? 'failed' : 'unknown', limited ? 'MODEL_UPSTREAM_RATE_LIMITED'
          : knownRejection ? 'MODEL_UPSTREAM_REQUEST_REJECTED' : 'MODEL_OPERATION_UPSTREAM_UNCONFIRMED', response.status, limited)
        return
      }
      if (!response.headers.get('content-type')?.includes('text/event-stream')) {
        await response.body?.cancel().catch(() => {})
        terminate(op, 'unknown', 'MODEL_STREAM_FINISH_MISSING')
        return
      }
      await readEvents(response, receive)
      terminate(op, 'unknown', 'MODEL_STREAM_FINISH_MISSING')
    } catch {
      terminate(op, 'unknown', 'MODEL_OPERATION_UPSTREAM_UNCONFIRMED')
    } finally {
      if (timeout !== undefined) clearTimeout(timeout)
      active--
    }
  }

  function listen(op: ModelOperation, res: ServerResponse, after: number) {
    if (op.purged) return error(res, 410, 'MODEL_OPERATION_REPLAY_EXPIRED')
    if (after > op.cursor) return error(res, 400, 'MODEL_OPERATION_CURSOR_INVALID')
    if (op.status !== 'running' && op.status !== 'succeeded' && op.frames.length <= after) {
      return error(res, op.httpStatus >= 400 ? op.httpStatus : 409, op.code ?? 'MODEL_RESPONSE_FAILED')
    }
    res.writeHead(200, { 'Content-Type': 'text/event-stream; charset=utf-8', 'Cache-Control': 'no-store',
      'X-Accel-Buffering': 'no', 'X-HaHaCode-Request-ID': receipt(op).request_id })
    res.flushHeaders()
    let cursor = after
    let waiting = false
    const send = () => {
      if (res.destroyed || res.writableEnded || waiting) return
      while (cursor < op.frames.length) {
        if (!res.write(op.frames[cursor++])) {
          waiting = true
          res.once('drain', () => { waiting = false; send() })
          return
        }
      }
      if (op.status !== 'running' || op.purged) res.end()
    }
    const keepalive = setInterval(() => { if (!waiting && !res.destroyed) res.write(': keepalive\n\n') }, 8_000)
    res.on('close', () => { clearInterval(keepalive); op.listeners.delete(send) })
    op.listeners.add(send)
    send()
  }

  async function handle(req: IncomingMessage, res: ServerResponse, url: URL, id: string, action: string | undefined, upstream: Upstream) {
    const method = req.method
    prune()
    let op = operations.get(id)
    if (method === 'POST' && action === undefined) {
      const { raw, value } = await readInput(req, maxModelRequest)
      if (typeof value.model !== 'string' || value.stream !== true || value.store !== false ||
        !(Array.isArray(value.input) || typeof value.input === 'string')) {
        return error(res, 400, 'MODEL_OPERATION_INVALID', '只支持流式 Responses 请求。')
      }
      op = operations.get(id)
      const digest = createHash('sha256').update(raw).digest('hex')
      if (op) {
        if (op.digest && op.digest !== digest) return error(res, 409, 'MODEL_OPERATION_CONFLICT')
        return listen(op, res, 0)
      }
      if (!hasModelConfiguration(upstream)) return error(res, 503, 'MODEL_CONFIGURATION_REQUIRED', configurationRequired)
      if (!upstream.models.includes(value.model)) return error(res, 409, 'MODEL_ROUTE_CHANGED', '模型设置已变更，请刷新模型列表。')
      if (operations.size >= maximumOperations || active >= maxConcurrentOperations) {
        return error(res, 429, 'MODEL_OPERATION_CAPACITY')
      }
      op = newOperation(id, digest)
      operations.set(id, op)
      active++
      listen(op, res, 0)
      void forward(op, value, upstream)
      return
    }
    if ((method === 'POST' && action === 'cancel') || (method === 'DELETE' && action === undefined)) {
      if (!op) {
        if (method === 'DELETE') return error(res, 404, 'MODEL_OPERATION_NOT_FOUND')
        if (operations.size >= maximumOperations) return error(res, 429, 'MODEL_OPERATION_CAPACITY')
        op = newOperation(id)
        operations.set(id, op)
      }
      cancel(op, method === 'DELETE')
      return success(res, receipt(op))
    }
    if (method !== 'GET' || action === 'cancel') return error(res, 405, 'METHOD_NOT_ALLOWED')
    if (!op) return error(res, 404, 'MODEL_OPERATION_NOT_FOUND')
    if (action !== 'events') return success(res, receipt(op))
    const cursor = url.searchParams.get('after') ?? '0'
    if (!/^\d{1,8}$/.test(cursor)) return error(res, 400, 'MODEL_OPERATION_CURSOR_INVALID')
    return listen(op, res, Number(cursor))
  }

  function close() {
    for (const op of operations.values()) cancel(op, true)
    operations.clear()
  }

  return { handle, close, prune }
}

export function standaloneAgentApi(options: StandaloneAgentOptions = {}): Plugin {
  const settingsDirectory = options.settingsDirectory ?? join(homedir(), '.config', 'hahacode-agent')
  let upstream = emptyUpstream
  let configurationError: string | undefined
  try {
    upstream = readSavedUpstream(settingsDirectory) ??
      validateUpstream(options.baseUrl ?? '', options.apiKey ?? '', options.model ?? '')
  } catch (cause) {
    configurationError = cause instanceof RequestFailure ? cause.message : '读取本机模型设置失败，请重新保存。'
  }
  const operations = useOperations()
  const searches = new Map<string, SearchOperation>()
  const reads = new Map<string, { settings: string; url: string }>()
  let searchCache: { upstream: Upstream; until: number; pending: Promise<SearchCapability> } | undefined
  const now = new Date().toISOString()
  const user = {
    id: 1, email: '', username: '本机工作台', role: 'user', status: 'active', balance: 0,
    concurrency: maxConcurrentOperations, allowed_groups: [1], balance_notify_enabled: false,
    balance_notify_threshold: null, balance_notify_extra_emails: [], created_at: now, updated_at: now,
  }
  const claims = Buffer.from(JSON.stringify({ user_id: user.id, local_only: true })).toString('base64url')
  const token = `eyJhbGciOiJub25lIn0.${claims}.${randomBytes(32).toString('base64url')}`
  const session = { access_token: token, token_type: 'Bearer', user, expires_in: oneDay }
  const summary = { notice_count: 0, timeline_count: 0, timeline_unread_count: 0, snapshot: '', popup_candidates: [] }

  function searchCapability(config: Upstream): Promise<SearchCapability> {
    if (!supportsRemoteSearch(config)) return Promise.resolve({ allowed: false, configured: false })
    const now = Date.now()
    if (searchCache?.upstream === config && searchCache.until > now) return searchCache.pending
    const pending = fetch(searchOrigin + searchPath + '/settings', {
      redirect: 'error', signal: AbortSignal.timeout(2500), headers: { Authorization: 'Bearer ' + config.apiKey },
    }).then(async response => {
      const settings = record(record(await boundedJSON(response, 8192))?.data)
      const price = settings?.price_usd
      if (!response.ok || settings?.enabled !== true || settings?.ready === false || typeof price !== 'number' ||
        !Number.isFinite(price) || price <= 0 || typeof settings.provider !== 'string' || !/^[a-z][a-z0-9_-]{0,31}$/.test(settings.provider)) {
        return { allowed: true, configured: false }
      }
      return { allowed: true, configured: true, provider: settings.provider, price }
    }).catch(() => ({ allowed: true, configured: false }))
    searchCache = { upstream: config, until: now + 30_000, pending }
    return pending
  }

  async function relaySearch(config: Upstream, res: ServerResponse, method: 'GET' | 'POST', id: string, payload?: ObjectData) {
    const controller = new AbortController()
    const abort = () => controller.abort()
    const timer = setTimeout(abort, 8_000)
    res.once('close', abort)
    try {
      const reply = await fetch(searchOrigin + searchPath + (method === 'GET' ? '/' + id : ''), {
        method, redirect: 'error', signal: controller.signal,
        headers: { Authorization: 'Bearer ' + config.apiKey, 'Content-Type': 'application/json' },
        body: payload && JSON.stringify(payload),
      })
      const response = record(await boundedJSON(reply, 128 * 1024))
      if (!reply.ok) {
        if (reply.status === 409) searchCache = undefined
        return error(res, reply.status, reply.status === 409 ? 'WORKBENCH_SEARCH_PRICE_CHANGED' : 'WORKBENCH_SEARCH_UNAVAILABLE')
      }
      const data = record(response?.data)
      if (response?.code !== 0 || !data || data.operation_id !== id ||
        !['running', 'succeeded', 'failed', 'expired'].includes(String(data.status))) throw new Error('Invalid search receipt')
      const results = Array.isArray(data.results) ? data.results.slice(0, 20).flatMap(item => {
        const result = record(item)
        return typeof result?.title === 'string' && typeof result.url === 'string'
          ? [{ title: result.title, url: result.url, snippet: typeof result.snippet === 'string' ? result.snippet : '' }]
          : []
      }) : undefined
      return success(res, { operation_id: id, status: data.status, results, error_code: data.status === 'failed' ? 'SEARCH_FAILED' : undefined })
    } catch {
      return error(res, 503, 'WORKBENCH_SEARCH_UNAVAILABLE')
    } finally {
      clearTimeout(timer)
      res.removeListener('close', abort)
    }
  }

  async function handle(req: IncomingMessage, res: ServerResponse, url: URL) {
    const path = url.pathname
    const method = req.method
    if (method === 'GET' && path === '/api/v1/settings/public') return success(res, standalonePublicSettings)
    if (method === 'GET' && path === '/api/v1/workbench/standalone/session') return success(res, session)
    if (req.headers.authorization !== 'Bearer ' + token) return error(res, 401, 'LOCAL_SESSION_REQUIRED')
    if (method === 'GET' && path === '/api/v1/auth/me') return success(res, user)
    if (method === 'GET' && path === '/api/v1/announcements') return success(res, [])
    if (method === 'GET' && path === '/api/v1/announcements/summary') return success(res, summary)
    if (method === 'GET' && path === '/api/v1/workbench/chat/status') {
      const search = await searchCapability(upstream)
      return success(res, {
        browser_native_enabled: true, agent_group_id: 1, office_enabled: true, files_enabled: true,
        uploads_enabled: false, search_allowed: search.allowed, search_enabled: search.configured,
        web_read_enabled: supportsRemoteSearch(upstream),
        ...(search.price !== undefined && { search_price_per_1000_usd: search.price * 1000 }),
        browser_max_model_calls: 24, browser_max_tool_calls: 64, max_file_bytes: 24 * 1024 * 1024, max_files: 8,
      })
    }
    if (method === 'GET' && path === '/api/v1/workbench/chat/models') {
      const ids = hasModelConfiguration(upstream) ? upstream.models : []
      return success(res, {
        models: ids.map(id => ({
          id, display_name: id,
          protocol: 'responses', supports_tools: true, supports_vision: true,
          reasoning_efforts: ['low', 'medium', 'high'], default_reasoning_effort: '',
          max_input_tokens: 110_000, max_output_tokens: 16_384, context_window: 128_000,
        })),
        default_model: ids[0],
      })
    }
    if (method === 'GET' && path === '/api/v1/workbench/chat/extensions') {
      return success(res, { allow_imports: true, allow_direct_mcp: true, disabled_builtins: [] })
    }
    if (path === privateSettingsPath) {
      if (method === 'GET') return success(res, configuredSettings(upstream, configurationError))
      if (method !== 'PUT') return error(res, 405, 'METHOD_NOT_ALLOWED')
      const { value } = await readInput(req, 8192)
      if (typeof value.base_url !== 'string' || typeof value.model !== 'string' ||
        (value.api_key !== undefined && typeof value.api_key !== 'string')) return error(res, 400, 'INVALID_CONFIGURATION')
      const proposed = validateUpstream(value.base_url, typeof value.api_key === 'string' ? value.api_key.trim() : '', value.model)
      if (!proposed.baseUrl || !proposed.models.length) return error(res, 400, 'MODEL_CONFIGURATION_REQUIRED', configurationRequired)
      if (!proposed.apiKey && upstream.baseUrl && new URL(proposed.baseUrl).origin === new URL(upstream.baseUrl).origin) {
        proposed.apiKey = upstream.apiKey
      }
      if (!hasModelConfiguration(proposed)) return error(res, 400, 'MODEL_API_KEY_REQUIRED', '请填写该 API 地址对应的 API Key。')
      try {
        writeSavedUpstream(settingsDirectory, proposed)
      } catch {
        return error(res, 500, 'MODEL_SETTINGS_SAVE_FAILED', '无法保存本机模型设置，请检查本机配置目录的访问权限。')
      }
      upstream = proposed
      configurationError = undefined
      searchCache = undefined
      return success(res, configuredSettings(upstream))
    }
    if (path === '/api/v1/workbench/search' && method === 'POST') {
      const { value } = await readInput(req, 8192)
      const id = value.operation_id
      const query = value.query
      const limit = value.limit ?? 5
      if (typeof id !== 'string' || !uuidPattern.test(id) || typeof query !== 'string' || !query.trim() || query.length > 1024 ||
        typeof limit !== 'number' || !Number.isSafeInteger(limit) || limit < 1 || limit > 20) {
        return error(res, 400, 'SEARCH_REQUEST_INVALID')
      }
      const config = upstream
      const settings = searchIdentity(config)
      const digest = createHash('sha256').update(JSON.stringify([query, limit, value.expected_price_usd])).digest('hex')
      const previous = searches.get(id)
      if (previous && (previous.settings !== settings || previous.digest !== digest)) return error(res, 409, 'SEARCH_OPERATION_CONFLICT')
      if (!previous && searches.size >= 512) return error(res, 429, 'SEARCH_OPERATION_CAPACITY')
      const capability = await searchCapability(config)
      if (!capability.configured || capability.price === undefined || !capability.provider) {
        return error(res, 503, 'WORKBENCH_SEARCH_UNAVAILABLE', '本机工作台尚未配置独立联网搜索服务。')
      }
      if (typeof value.expected_price_usd !== 'number' || Math.abs(value.expected_price_usd - capability.price) > 1e-8) {
        return error(res, 409, 'WORKBENCH_SEARCH_PRICE_CHANGED')
      }
      if (upstream !== config) return error(res, 409, 'WORKBENCH_SEARCH_PRICE_CHANGED')
      const raced = searches.get(id)
      if (raced && (raced.settings !== settings || raced.digest !== digest)) return error(res, 409, 'SEARCH_OPERATION_CONFLICT')
      if (!raced && searches.size >= 512) return error(res, 429, 'SEARCH_OPERATION_CAPACITY')
      searches.set(id, { settings, digest })
      return relaySearch(config, res, 'POST', id, { operation_id: id, query, limit, provider: capability.provider,
        expected_price_usd: capability.price })
    }
    if (method === 'GET' && path.startsWith('/api/v1/workbench/search/')) {
      const id = path.slice('/api/v1/workbench/search/'.length)
      if (!uuidPattern.test(id)) return error(res, 404, 'SEARCH_OPERATION_NOT_FOUND')
      const result = searches.get(id)
      if (result && result.settings !== searchIdentity(upstream)) return error(res, 409, 'SEARCH_OPERATION_CONFLICT')
      if (supportsRemoteSearch(upstream)) return relaySearch(upstream, res, 'GET', id)
      return error(res, 404, 'SEARCH_OPERATION_NOT_FOUND')
    }
    if (path === localWebReadPath || path.startsWith(localWebReadPath + '/')) {
      const value = method === 'POST' && path === localWebReadPath ? (await readInput(req, 8192)).value : undefined
      const id = value?.operation_id ?? path.slice(localWebReadPath.length + 1)
      if (typeof id !== 'string' || !uuidPattern.test(id) || (method !== 'GET' && !value)) {
        return error(res, 400, 'WEB_READ_REQUEST_INVALID')
      }
      const config = upstream
      const identity = searchIdentity(config)
      if (!supportsRemoteSearch(config)) return error(res, 503, 'WORKBENCH_READ_UNAVAILABLE')
      const existing = reads.get(id)
      if (existing && existing.settings !== identity) return error(res, 409, 'WEB_READ_OPERATION_CONFLICT')
      if (value) {
        if (typeof value.url !== 'string' || value.url.length > 2048) return error(res, 400, 'WEB_READ_REQUEST_INVALID')
        let target: URL
        try { target = new URL(value.url) } catch { return error(res, 400, 'WEB_READ_REQUEST_INVALID') }
        if (!['http:', 'https:'].includes(target.protocol) || target.username || target.password) {
          return error(res, 400, 'WEB_READ_REQUEST_INVALID')
        }
        if (existing && existing.url !== value.url) return error(res, 409, 'WEB_READ_OPERATION_CONFLICT')
        if (!existing && reads.size >= 128) return error(res, 429, 'WEB_READ_OPERATION_CAPACITY')
        reads.set(id, { settings: identity, url: value.url })
      }
      const reply = await fetch(searchOrigin + readPath + (value ? '' : '/' + id), {
        method, redirect: 'error', signal: AbortSignal.timeout(8000),
        headers: { Authorization: 'Bearer ' + config.apiKey, 'Content-Type': 'application/json' },
        body: value ? JSON.stringify({ operation_id: id, url: value.url }) : undefined,
      })
      const data = record(record(await boundedJSON(reply, 128 * 1024))?.data)
      if (!reply.ok || !data || data.operation_id !== id || typeof data.status !== 'string') {
        return error(res, reply.ok ? 502 : reply.status, 'WORKBENCH_READ_UNAVAILABLE')
      }
      return success(res, { operation_id: id, status: data.status, url: data.url, text: data.text, error_code: data.error_code })
    }
    if (method === 'DELETE' && path.startsWith(localPayloadPath)) {
      const id = path.slice(localPayloadPath.length)
      if (!uuidPattern.test(id)) return error(res, 400, 'INVALID_OPERATION_ID')
      const search = searches.get(id)
      const read = reads.get(id)
      if ((search?.settings === searchIdentity(upstream) || read?.settings === searchIdentity(upstream)) && supportsRemoteSearch(upstream)) {
        const endpoint = search ? searchPath : readPath
        const reply = await fetch(searchOrigin + endpoint + '/' + id, {
          method: 'DELETE', redirect: 'error', signal: AbortSignal.timeout(8000),
          headers: { Authorization: 'Bearer ' + upstream.apiKey },
        })
        void reply.body?.cancel().catch(() => {})
        if (!reply.ok && reply.status !== 404) return error(res, reply.status, 'LOCAL_PAYLOAD_DELETE_UNCONFIRMED')
      }
      searches.delete(id)
      reads.delete(id)
      return success(res, {})
    }
    const match = responsePath.exec(path)
    if (match) return operations.handle(req, res, url, match[1], match[2], upstream)
    if (method === 'GET' && (path === '/api/v1/workbench/native-conversations' || path === '/api/v1/workbench/chat/resources')) {
      return success(res, { items: [] })
    }
    if (path.startsWith('/api/v1/workbench/native-conversations/') || path.startsWith('/api/v1/workbench/chat/resources/')) {
      return error(res, method === 'GET' ? 404 : 503, method === 'GET' ? 'LOCAL_RECORD_NOT_FOUND' : 'LOCAL_ONLY')
    }
    return error(res, 404, 'LOCAL_ROUTE_NOT_FOUND')
  }

  return {
    name: 'standalone-agent-api',
    apply: 'serve',
    configureServer(server) {
      const cleanup = setInterval(operations.prune, 30_000)
      cleanup.unref?.()
      server.httpServer?.once('close', () => { clearInterval(cleanup); operations.close(); searches.clear(); reads.clear() })
      server.middlewares.use((req, res, next) => {
        let url: URL
        try { url = new URL(req.url ?? '/', 'http://localhost') } catch { return error(res, 400, 'INVALID_REQUEST') }
        if (!url.pathname.startsWith('/api/') && url.pathname !== '/api' && !url.pathname.startsWith('/v1/') &&
          url.pathname !== '/v1' && !url.pathname.startsWith('/setup/')) return next()
        if (!localRequest(req)) return error(res, 403, 'LOCAL_REQUEST_REQUIRED')
        void handle(req, res, url).catch(cause => {
          if (res.headersSent) return res.end()
          if (cause instanceof RequestFailure) return error(res, cause.status, cause.reason, cause.message)
          return error(res, 500, 'LOCAL_WORKBENCH_ERROR')
        })
      })
    },
  }
}
