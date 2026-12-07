import { normalizeResponsesStream } from './responses'
import { combineNativeSignals } from './abort'
import { buildApiUrl } from '@/api/url'
import type { NativeModelProgress } from './protocol'

export interface NativeModelOperation {
  id: string
  body?: string
  attempts: number
}

export type NativeModelFailureKind = 'permanent' | 'recoverable' | 'unknown' | 'cancelled'

export interface NativeModelFailure {
  kind: NativeModelFailureKind
  code: string
  message: string
  operationId: string
  attempts: number
  phase: 'admission' | 'stream' | 'receipt' | 'authentication'
  /** 后端回执已处于终态（如 status='unknown' 或 replay_expired），原 operationId 不可能再恢复 */
  terminal?: boolean
}

export class NativeModelOperationError extends Error {
  constructor(readonly failure: NativeModelFailure, readonly transientRead = false) {
    super(failure.message)
    this.name = 'NativeModelOperationError'
  }
}

export interface NativeModelTransport {
  sessionId: string
  sessionToken: string
  pending?: NativeModelOperation
  transientInput?: boolean
  save(operation: NativeModelOperation): Promise<void>
  onOperation?(id: string): void
  refreshToken?(failedToken: string): Promise<string | undefined>
  onFailure?(failure: NativeModelFailure): void
  onProgress?(progress: NativeModelProgress): void
}

interface Receipt {
  operation_id?: string
  request_id?: string
  status: 'running' | 'succeeded' | 'failed' | 'cancelled' | 'unknown'
  http_status?: number
  error_code?: string
  retryable?: boolean
  retry_after_ms?: number
  last_event_id?: number
  replay_expired?: boolean
  cancel_requested?: boolean
}

interface ResponseError {
  code: string
  message: string
  retryAfterMillis: number
  status: number
}

interface TokenSession {
  value: string
  refreshToken?: (failedToken: string) => Promise<string | undefined>
  onRefresh?: (token: string) => void
  refreshInFlight?: Promise<string | undefined>
}

interface NativeSessionRequest {
  url: string
  init: RequestInit
}

const maxSafeModelRetries = 5
const maxAdmissionRetries = 5
const maxStreamReconnects = 5
const maxRetryDelayMs = 45_000
const maxFrameLength = 6 * 1024 * 1024
export type NativeCancelOutcome = 'cancelled' | 'failed' | 'succeeded' | 'unknown'
const retryableCodesWithoutReceipt = new Set(['MODEL_OPERATION_CAPACITY'])
const terminalTypes = new Set([
  'response.completed', 'response.done', 'response.incomplete', 'response.failed',
  'response.cancelled', 'response.canceled',
])

function endpoint(id: string) {
  return new URL(buildApiUrl(`/workbench/model-operations/${encodeURIComponent(id)}`), self.location.origin).href
}

function requestHeaders(session: TokenSession, sessionId: string) {
  return {
    Authorization: `Bearer ${session.value}`,
    'X-Workbench-Session-ID': sessionId,
  }
}

async function authenticatedFetch(
  session: TokenSession,
  sessionId: string,
  makeRequest: () => NativeSessionRequest,
  signal?: AbortSignal | null,
): Promise<Response> {
  signal?.throwIfAborted()
  const send = () => {
    const request = makeRequest()
    const headers = new Headers(request.init.headers)
    headers.set('X-Workbench-Session-ID', sessionId)
    return fetch(request.url, { ...request.init, headers })
  }
  let response = await send()
  if (response.status !== 401 || !session.refreshToken) return response
  const failedToken = session.value
  session.refreshInFlight ??= session.refreshToken(failedToken).finally(() => {
    session.refreshInFlight = undefined
  })
  const refreshed = await session.refreshInFlight
  if (!refreshed) return response
  session.value = refreshed
  session.onRefresh?.(refreshed)
  signal?.throwIfAborted()
  response = await send()
  return response
}

function sessionRequest(
  session: TokenSession,
  sessionId: string,
  url: string,
  init: RequestInit,
): () => NativeSessionRequest {
  return () => {
    const headers = new Headers(init.headers)
    headers.set('Authorization', `Bearer ${session.value}`)
    headers.set('X-Workbench-Session-ID', sessionId)
    return { url, init: { ...init, headers } }
  }
}

function failure(
  kind: NativeModelFailureKind,
  code: string,
  message: string,
  operation: NativeModelOperation,
  phase: NativeModelFailure['phase'],
  transientRead = false,
  terminal = false,
): NativeModelOperationError {
  return new NativeModelOperationError({
    kind, code, message, operationId: operation.id,
    attempts: operation.attempts, phase,
    ...(terminal ? { terminal: true } : {}),
  }, transientRead)
}

/** 将后端终态 unknown / replay_expired 错误码映射为清晰可读的中文原因 */
function unknownOperationMessage(code?: string, replayExpired?: boolean): string {
  if (replayExpired) return '原请求回放已过期，可点击「重试当前步骤」继续。'
  switch (code) {
    case 'MODEL_STREAM_TIMEOUT':
      return '上游模型响应超时，本步未完成，可点击「重试当前步骤」继续。'
    case 'MODEL_OPERATION_INTERRUPTED':
      return '模型请求中途被中断，本步未完成，可点击「重试当前步骤」继续。'
    case 'MODEL_STREAM_FINISH_MISSING':
      return '上游流式响应提前断开，本步未完成，可点击「重试当前步骤」继续。'
    case 'MODEL_OPERATION_UPSTREAM_UNCONFIRMED':
      return '上游模型异常中断，结果未确认，可点击「重试当前步骤」继续。'
    case 'MODEL_RESPONSE_TOO_LARGE':
      return '单步输出体积超出上限，未能完整保存。'
    case 'MODEL_OPERATION_SETTLEMENT_UNCONFIRMED':
      return '模型响应状态未确认，未自动重试，可手动继续或结束本轮。'
    default:
      return '原请求的完整结果无法恢复，未自动重发，可点击「重试当前步骤」继续。'
  }
}

function transientReadStatus(status: number) {
  return status === 408 || status === 429 || (status >= 500 && status <= 599)
}

function retryableRecoveryRead(error: unknown) {
  if (error instanceof NativeModelOperationError) return error.transientRead
  return error instanceof TypeError || (error instanceof DOMException && (error.name === 'NetworkError' || error.name === 'TimeoutError'))
}

function reportFailure(transport: NativeModelTransport, error: unknown) {
  if (error instanceof NativeModelOperationError) transport.onFailure?.(error.failure)
}

function delay(ms: number, signal?: AbortSignal | null): Promise<void> {
  return new Promise((resolve, reject) => {
    signal?.throwIfAborted()
    const finish = () => {
      signal?.removeEventListener('abort', stop)
      resolve()
    }
    const timer = setTimeout(finish, Math.max(0, ms))
    function stop() {
      clearTimeout(timer)
      signal?.removeEventListener('abort', stop)
      reject(signal?.reason)
    }
    signal?.addEventListener('abort', stop, { once: true })
  })
}

function retryDelay(operation: NativeModelOperation, retryAfter = 0) {
  const exponential = Math.min(maxRetryDelayMs, 500 * 2 ** operation.attempts)
  return Math.min(maxRetryDelayMs, Math.max(exponential, retryAfter))
}

async function readResponseError(response: Response): Promise<ResponseError> {
  const retryHeader = response.headers.get('retry-after')
  let retryAfterMillis = 0
  if (retryHeader) {
    const seconds = Number(retryHeader)
    retryAfterMillis = Number.isFinite(seconds) ? Math.max(0, seconds * 1000) : Math.max(0, Date.parse(retryHeader) - Date.now())
  }
  let payload: unknown
  try {
    payload = await response.clone().json()
  } catch {
    payload = undefined
  }
  const root = asRecord(payload)
  const error = asRecord(root?.error)
  return {
    code: stringValue(error?.code) || stringValue(root?.reason) || stringValue(root?.code) || `HTTP_${response.status}`,
    message: modelFailure(stringValue(error?.code) || stringValue(root?.reason) || stringValue(root?.code)),
    retryAfterMillis: Math.min(maxRetryDelayMs, retryAfterMillis),
    status: response.status,
  }
}

function asRecord(value: unknown): Record<string, unknown> | undefined {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : undefined
}

function stringValue(value: unknown) { return typeof value === 'string' ? value : '' }

async function readReceipt(
  operation: NativeModelOperation,
  session: TokenSession,
  sessionId: string,
  signal?: AbortSignal | null,
): Promise<Receipt | undefined> {
  const deadline = AbortSignal.timeout(6_000)
  const requestSignal = signal ? combineNativeSignals([signal, deadline]) : deadline
  const response = await authenticatedFetch(session, sessionId,
    sessionRequest(session, sessionId, endpoint(operation.id), { headers: requestHeaders(session, sessionId), signal: requestSignal }), requestSignal)
  if (response.status === 404) return
  if (!response.ok) {
    const problem = await readResponseError(response)
    if (response.status === 401) {
      throw failure('permanent', 'SESSION_EXPIRED', '登录状态已过期，无法恢复这次模型调用。', operation, 'authentication')
    }
    const transient = transientReadStatus(response.status)
    throw failure(transient ? 'recoverable' : 'permanent', problem.code,
      `无法读取模型调用状态（${problem.code}）。`, operation, 'receipt', transient)
  }
  const payload: unknown = await response.json()
  const receipt = asRecord(asRecord(payload)?.data)
  if (!receipt || typeof receipt.status !== 'string') {
    throw failure('unknown', 'MODEL_OPERATION_RECEIPT_INVALID', '服务端返回了无效的模型调用回执。', operation, 'receipt')
  }
  return receipt as unknown as Receipt
}

async function openEvents(
  operation: NativeModelOperation,
  after: number,
  session: TokenSession,
  sessionId: string,
  signal?: AbortSignal | null,
): Promise<Response> {
  const url = `${endpoint(operation.id)}/events?after=${after}`
  const response = await authenticatedFetch(session, sessionId,
    sessionRequest(session, sessionId, url, { headers: requestHeaders(session, sessionId), signal }), signal)
  if (!response.ok || !response.body || !response.headers.get('content-type')?.includes('text/event-stream')) {
    const problem = await readResponseError(response)
    let receipt: Receipt | undefined
    try {
      receipt = await readReceipt(operation, session, sessionId, signal)
    } catch (error) {
      if (error instanceof NativeModelOperationError && error.failure.phase === 'authentication') throw error
    }
    if (transientReadStatus(problem.status) &&
      (!receipt || ((receipt.status === 'running' || receipt.status === 'succeeded') && !receipt.replay_expired && !receipt.cancel_requested))) {
      throw failure('recoverable', problem.code, '暂时无法接回这次模型响应。', operation, 'stream', true)
    }
    throw operationFailureForReceipt(operation, receipt, problem.code, '无法接回这次模型响应。', problem.status)
  }
  return response
}

function operationFailureForReceipt(
  operation: NativeModelOperation,
  receipt: Receipt | undefined,
  fallbackCode: string,
  fallbackMessage: string,
  fallbackStatus = 0,
): NativeModelOperationError {
  if (receipt?.status === 'unknown' || receipt?.replay_expired) {
    const code = receipt.error_code || (receipt.replay_expired ? 'MODEL_OPERATION_REPLAY_EXPIRED' : 'MODEL_OPERATION_RESULT_UNKNOWN')
    return failure('unknown', code, unknownOperationMessage(receipt.error_code, receipt.replay_expired), operation, 'receipt', false, true)
  }
  if (receipt?.status === 'cancelled' || receipt?.cancel_requested) {
    return failure('cancelled', receipt.error_code || 'MODEL_OPERATION_CANCELLED', '模型调用已取消。', operation, 'receipt')
  }
  if (receipt?.status === 'failed') {
    const code = receipt.error_code || fallbackCode
    if (receipt.retryable && operation.attempts >= maxSafeModelRetries) {
      return failure('permanent', 'MODEL_RETRY_LIMIT_REACHED', `已达到 5 次安全重试上限（${code}）。`, operation, 'receipt')
    }
    return failure(receipt.retryable ? 'recoverable' : 'permanent', code,
      modelFailure(code), operation, 'receipt')
  }
  if (receipt?.status === 'running' || receipt?.status === 'succeeded') {
    return failure('recoverable', fallbackCode, fallbackMessage, operation, 'receipt')
  }
  if (fallbackStatus >= 400 && fallbackStatus < 500 && fallbackStatus !== 408 && fallbackStatus !== 429) {
    return failure('permanent', fallbackCode, modelFailure(fallbackCode), operation, 'admission')
  }
  return failure('unknown', fallbackCode, fallbackMessage, operation, 'receipt')
}

async function persistOperation(transport: NativeModelTransport, operation: NativeModelOperation) {
  const input: unknown = operation.body === undefined ? undefined : asRecord(parseSSEData(operation.body))?.input
  const hasPrivateReasoning = Array.isArray(input) && input.some(value => {
    const item = asRecord(value)
    return item?.type === 'reasoning' && Object.prototype.hasOwnProperty.call(item, 'content')
  })
  await transport.save(transport.transientInput || hasPrivateReasoning ? { id: operation.id, attempts: operation.attempts } : operation)
  transport.onOperation?.(operation.id)
}

async function newOperation(transport: NativeModelTransport, body: string, attempts: number) {
  const operation = { id: crypto.randomUUID(), body, attempts }
  await persistOperation(transport, operation)
  return operation
}

function operationBody(operation: NativeModelOperation) {
  if (operation.body === undefined) {
    throw failure('permanent', 'MODEL_OPERATION_BODY_UNAVAILABLE', '原请求的临时上下文已丢失，无法重新发送。请发起新一轮对话。', operation, 'admission')
  }
  return operation.body
}

function reportReconnect(transport: NativeModelTransport, attempt: number) {
  transport.onProgress?.({ kind: 'reconnecting', attempt, limit: maxStreamReconnects })
}

function reconnectDelay(attempt: number) {
  return Math.min(250 * 2 ** Math.min(attempt - 1, 4), 4_000)
}

function reportRetry(transport: NativeModelTransport, operation: NativeModelOperation) {
  transport.onProgress?.({ kind: 'retrying', attempt: operation.attempts + 1, limit: maxSafeModelRetries })
}

async function postOperation(
  operation: NativeModelOperation,
  transport: NativeModelTransport,
  session: TokenSession,
  signal?: AbortSignal | null,
): Promise<Response> {
  const body = operationBody(operation)
  const request = () => {
    const headers = new Headers(requestHeaders(session, transport.sessionId))
    headers.set('Content-Type', 'application/json')
    return { url: endpoint(operation.id), init: { method: 'POST', headers, body, signal } }
  }
  return authenticatedFetch(session, transport.sessionId, request, signal)
}

async function responseForOperation(
  operation: NativeModelOperation,
  transport: NativeModelTransport,
  session: TokenSession,
  signal?: AbortSignal | null,
  resume = false,
): Promise<{ operation: NativeModelOperation; response: Response }> {
  let networkRetries = 0
  let admissionRetries = 0
  if (resume) {
    reportReconnect(transport, 1)
    const receipt = await readReceipt(operation, session, transport.sessionId, signal)
    if (receipt?.status === 'running' || (receipt?.status === 'succeeded' && !receipt.replay_expired)) {
      return reopenOperation(operation, transport, session, signal)
    }
    if (receipt) {
      if (receipt.status === 'failed' && receipt.retryable && operation.attempts < maxSafeModelRetries) {
        const body = operationBody(operation)
        reportRetry(transport, operation)
        await delay(retryDelay(operation, receipt.retry_after_ms), signal)
        const retry = await newOperation(transport, body, operation.attempts + 1)
        return responseForOperation(retry, transport, session, signal)
      }
      throw operationFailureForReceipt(operation, receipt, receipt.error_code || 'MODEL_OPERATION_NOT_RETRYABLE', modelFailure(receipt.error_code))
    }
  }

  for (;;) {
    signal?.throwIfAborted()
    try {
      const response = await postOperation(operation, transport, session, signal)
      if (response.ok && response.body && response.headers.get('content-type')?.includes('text/event-stream')) {
        transport.onProgress?.({ kind: 'generating' })
        return { operation, response }
      }
      const problem = await readResponseError(response)
      let receipt: Receipt | undefined
      try {
        receipt = await readReceipt(operation, session, transport.sessionId, signal)
      } catch (error) {
        if (error instanceof NativeModelOperationError && error.failure.phase === 'authentication') throw error
      }
      if (receipt?.status === 'running' || (receipt?.status === 'succeeded' && !receipt.replay_expired)) {
        reportReconnect(transport, 1)
        return reopenOperation(operation, transport, session, signal)
      }
      if (receipt?.status === 'failed' && receipt.retryable && operation.attempts < maxSafeModelRetries) {
        reportRetry(transport, operation)
        await response.body?.cancel().catch(() => undefined)
        await delay(retryDelay(operation, Math.max(receipt.retry_after_ms ?? 0, problem.retryAfterMillis)), signal)
        const retry = await newOperation(transport, operationBody(operation), operation.attempts + 1)
        return responseForOperation(retry, transport, session, signal)
      }
      if (!receipt && retryableCodesWithoutReceipt.has(problem.code) && admissionRetries < maxAdmissionRetries) {
        await response.body?.cancel().catch(() => undefined)
        admissionRetries++
        transport.onProgress?.({ kind: 'waiting-for-capacity', attempt: admissionRetries, limit: maxAdmissionRetries })
        await delay(retryDelay(operation, problem.retryAfterMillis), signal)
        continue
      }
      if (!receipt && retryableCodesWithoutReceipt.has(problem.code)) {
        throw failure('recoverable', problem.code, '当前请求较多，稍后继续即可安全重试这次请求。', operation, 'admission')
      }
      await response.body?.cancel().catch(() => undefined)
      throw operationFailureForReceipt(operation, receipt, problem.code, problem.message, problem.status)
    } catch (error) {
      signal?.throwIfAborted()
      if (error instanceof NativeModelOperationError) throw error
      reportReconnect(transport, Math.min(networkRetries + 1, maxStreamReconnects))
      let receipt: Receipt | undefined
      try {
        receipt = await readReceipt(operation, session, transport.sessionId, signal)
      } catch (receiptError) {
        if (receiptError instanceof NativeModelOperationError && receiptError.failure.phase === 'authentication') throw receiptError
      }
      if (receipt?.status === 'running' || (receipt?.status === 'succeeded' && !receipt.replay_expired)) {
        return reopenOperation(operation, transport, session, signal)
      }
      if (receipt?.status === 'failed' && receipt.retryable && operation.attempts < maxSafeModelRetries) {
        reportRetry(transport, operation)
        await delay(retryDelay(operation, receipt.retry_after_ms), signal)
        const retry = await newOperation(transport, operationBody(operation), operation.attempts + 1)
        return responseForOperation(retry, transport, session, signal)
      }
      if (receipt) throw operationFailureForReceipt(operation, receipt, 'MODEL_OPERATION_RESULT_UNKNOWN', '模型调用回执无法确认。')
      if (networkRetries++ < maxStreamReconnects) {
        await delay(retryDelay({ ...operation, attempts: Math.min(networkRetries, 5) }), signal)
        continue
      }
      throw failure('recoverable', 'MODEL_OPERATION_ADMISSION_UNCONFIRMED', '暂时无法确认模型请求是否送达，请继续恢复原操作。', operation, 'admission')
    }
  }
}

async function reopenOperation(
  operation: NativeModelOperation,
  transport: NativeModelTransport,
  session: TokenSession,
  signal?: AbortSignal | null,
  safeToRetry = true,
  after = 0,
): Promise<{ operation: NativeModelOperation; response: Response }> {
  try {
    const response = await openEvents(operation, after, session, transport.sessionId, signal)
    transport.onProgress?.({ kind: 'generating' })
    return { operation, response }
  } catch (error) {
    let receipt: Receipt | undefined
    try {
      receipt = await readReceipt(operation, session, transport.sessionId, signal)
    } catch (receiptError) {
      if (receiptError instanceof NativeModelOperationError && receiptError.failure.phase === 'authentication') throw receiptError
    }
    if (safeToRetry && receipt?.status === 'failed' && receipt.retryable && operation.attempts < maxSafeModelRetries) {
      reportRetry(transport, operation)
      await delay(retryDelay(operation, receipt.retry_after_ms), signal)
      const retry = await newOperation(transport, operationBody(operation), operation.attempts + 1)
      return responseForOperation(retry, transport, session, signal)
    }
    throw error
  }
}

function semanticEvent(event: Record<string, unknown>) {
  const type = typeof event.type === 'string' ? event.type : ''
  return type.endsWith('.delta') || type.startsWith('response.output_item.')
}

function retryableTerminal(event: Record<string, unknown>) {
  if (event.type === 'response.failed') return true
  if (event.type === 'response.done' || event.type === 'response.completed') {
    const response = asRecord(event.response)
    return response?.status === 'failed' || response?.status === 'cancelled' || response?.status === 'canceled'
  }
  return false
}

function terminalResult(event: Record<string, unknown>) {
  if (event.type === 'response.incomplete') return true
  if (event.type === 'response.completed' || event.type === 'response.done') {
    const status = asRecord(event.response)?.status ?? 'completed'
    return status === 'completed' || status === 'incomplete'
  }
  return false
}

function encodeFailureFrame(receipt: Receipt | undefined, code: string) {
  const errorCode = receipt?.error_code || code
  const response = { id: '', status: 'failed', error: { code: errorCode, message: modelFailure(errorCode) }, output: [] }
  return `data: ${JSON.stringify({ type: 'response.failed', response })}\n\n`
}

function isErrorFrame(frame: string) {
  const fields = frame.split(/\r?\n/)
  if (fields.some(line => line.startsWith('event:') && line.slice(6).trim() === 'error')) return true
  const data = fields.filter(line => line.startsWith('data:')).map(line => line.slice(5).replace(/^ /, '')).join('\n')
  return asRecord(parseSSEData(data))?.type === 'error'
}

function terminalHasOutputOrUsage(event: Record<string, unknown>) {
  const response = asRecord(event.response)
  if (!response) return false
  if (Array.isArray(response.output) && response.output.length > 0) return true
  const usage = asRecord(response.usage)
  if (!usage) return false
  return Object.values(usage).some(value => typeof value === 'number' && value > 0)
}

async function* recoverableResponseFrames(
  initial: Response,
  initialOperation: NativeModelOperation,
  transport: NativeModelTransport,
  session: TokenSession,
  signal?: AbortSignal | null,
): AsyncGenerator<Uint8Array> {
  const decoder = new TextDecoder()
  const encoder = new TextEncoder()
  let operation = initialOperation
  let response = initial
  let cursor = 0
  let reconnects = 0
  let semanticOutputDelivered = false
  let heldFrames: string[] = []
  let heldBytes = 0
  async function startOperation(next: NativeModelOperation) {
    const result = await responseForOperation(next, transport, session, signal)
    operation = result.operation
    response = result.response
  }

  outer: for (;;) {
    signal?.throwIfAborted()
    if (!response.body) throw failure('unknown', 'MODEL_OPERATION_REPLAY_EXPIRED', '模型响应内容已不可恢复。', operation, 'stream')
    const reader = response.body.getReader()
    let pending = ''
    let sawTerminal = false
    try {
      for (;;) {
        let chunk: ReadableStreamReadResult<Uint8Array>
        try {
          chunk = await reader.read()
        } catch {
          chunk = { done: true, value: undefined }
        }
        if (chunk.done) {
          pending += decoder.decode()
          if (isCompleteSSEFrame(pending)) {
            const next = await handleNativeFrame(pending, operation, transport, session, signal, cursor, heldFrames,
              heldBytes, semanticOutputDelivered)
            cursor = next.cursor
            heldFrames = next.heldFrames
            heldBytes = next.heldBytes
            semanticOutputDelivered = next.semanticOutputDelivered
            if (next.retryOperation) {
              operation = next.retryOperation
              cursor = 0
              heldFrames = []
              heldBytes = 0
              semanticOutputDelivered = false
              reconnects = 0
              await delay(next.delay, signal)
              await startOperation(operation)
              continue outer
            }
            for (const frame of next.output) yield encoder.encode(frame)
            if (next.terminal) {
              sawTerminal = true
              break
            }
          }
          break
        }
        pending += decoder.decode(chunk.value, { stream: true })
        if (pending.length > maxFrameLength && !/\r?\n\r?\n/.test(pending)) {
          throw failure('unknown', 'MODEL_RESPONSE_FRAME_TOO_LARGE', '模型响应事件超过浏览器处理上限。', operation, 'stream')
        }
        for (;;) {
          const boundary = /\r?\n\r?\n/.exec(pending)
          if (!boundary) break
          if (boundary.index > maxFrameLength) {
            throw failure('unknown', 'MODEL_RESPONSE_FRAME_TOO_LARGE', '模型响应事件超过浏览器处理上限。', operation, 'stream')
          }
          const frame = pending.slice(0, boundary.index)
          pending = pending.slice(boundary.index + boundary[0].length)
          const next = await handleNativeFrame(frame, operation, transport, session, signal, cursor,
            heldFrames, heldBytes, semanticOutputDelivered)
          cursor = next.cursor
          heldFrames = next.heldFrames
          heldBytes = next.heldBytes
          semanticOutputDelivered = next.semanticOutputDelivered
          if (next.retryOperation) {
            await reader.cancel().catch(() => undefined)
            operation = next.retryOperation
            cursor = 0
            heldFrames = []
            heldBytes = 0
            semanticOutputDelivered = false
            reconnects = 0
            await delay(next.delay, signal)
            await startOperation(operation)
            continue outer
          }
          for (const item of next.output) yield encoder.encode(item)
          if (next.terminal) {
            sawTerminal = true
            break
          }
        }
        if (sawTerminal) break
      }
    } finally {
      if (!sawTerminal) await reader.cancel().catch(() => undefined)
      reader.releaseLock()
    }
    if (sawTerminal) return

    while (reconnects < maxStreamReconnects) {
      signal?.throwIfAborted()
      const attempt = ++reconnects
      reportReconnect(transport, attempt)
      let receipt: Receipt | undefined
      try {
        receipt = await readReceipt(operation, session, transport.sessionId, signal)
      } catch (error) {
        if (!retryableRecoveryRead(error)) throw error
        if (attempt < maxStreamReconnects) await delay(reconnectDelay(attempt), signal)
        continue
      }
      if (receipt?.status === 'cancelled' || receipt?.cancel_requested) {
        throw failure('cancelled', receipt.error_code || 'MODEL_OPERATION_CANCELLED', '模型调用已取消。', operation, 'stream')
      }
      if (receipt?.status === 'unknown' || receipt?.replay_expired) {
        const code = receipt.error_code || (receipt.replay_expired ? 'MODEL_OPERATION_REPLAY_EXPIRED' : 'MODEL_OPERATION_RESULT_UNKNOWN')
        throw failure('unknown', code, unknownOperationMessage(receipt.error_code, receipt.replay_expired), operation, 'stream', false, true)
      }
      if (receipt?.status === 'failed' && receipt.retryable && !semanticOutputDelivered && operation.attempts < maxSafeModelRetries) {
        reportRetry(transport, operation)
        const nextOperation = await newOperation(transport, operationBody(operation), operation.attempts + 1)
        await delay(retryDelay(operation, receipt.retry_after_ms), signal)
        await startOperation(nextOperation)
        cursor = 0
        heldFrames = []
        heldBytes = 0
        semanticOutputDelivered = false
        reconnects = 0
        continue outer
      }
      if (receipt?.status === 'failed') {
        const problem = operationFailureForReceipt(operation, receipt, 'MODEL_OPERATION_STREAM_ENDED', '模型响应未完整结束。')
        if (receipt.retryable && operation.attempts >= maxSafeModelRetries) {
          reportFailure(transport, failure('permanent', 'MODEL_RETRY_LIMIT_REACHED',
            `已达到 5 次安全重试上限（${receipt.error_code || '模型请求失败'}）。`, operation, 'stream'))
        }
        if (problem.failure.kind === 'permanent') {
          reportFailure(transport, problem)
          for (const held of heldFrames) {
            if (!isErrorFrame(held)) yield encoder.encode(held)
          }
          yield encoder.encode(encodeFailureFrame(receipt, problem.failure.code))
          return
        }
        throw problem
      }
      if (!receipt && attempt === 1 && cursor === 0 && !semanticOutputDelivered) {
        await startOperation(operation)
        continue outer
      }
      await delay(reconnectDelay(attempt), signal)
      try {
        const reopened = await reopenOperation(operation, transport, session, signal, !semanticOutputDelivered, cursor)
        if (reopened.operation.id !== operation.id) {
          operation = reopened.operation
          cursor = 0
          heldFrames = []
          heldBytes = 0
          semanticOutputDelivered = false
          reconnects = 0
        }
        response = reopened.response
        continue outer
      } catch (error) {
        if (!retryableRecoveryRead(error)) throw error
      }
    }
    throw failure('recoverable', 'MODEL_OPERATION_RECONNECT_LIMIT', '暂时无法接回模型响应，请稍后继续恢复这次操作。', operation, 'stream')
  }
}

interface HandledFrame {
  output: string[]
  cursor: number
  heldFrames: string[]
  heldBytes: number
  semanticOutputDelivered: boolean
  terminal: boolean
  retryOperation?: NativeModelOperation
  delay: number
}

async function handleNativeFrame(
  raw: string,
  operation: NativeModelOperation,
  transport: NativeModelTransport,
  session: TokenSession,
  signal: AbortSignal | null | undefined,
  cursor: number,
  previousHeldFrames: string[],
  previousHeldBytes: number,
  previousSemanticOutputDelivered: boolean,
): Promise<HandledFrame> {
  let id = 0
  const data: string[] = []
  let hasContent = false
  for (const line of raw.split(/\r?\n/)) {
    if (line.startsWith('id:')) id = Number(line.slice(3).trim())
    if (line.startsWith('data:')) data.push(line.slice(5).replace(/^ /, ''))
    if (!line.startsWith(':')) hasContent = true
  }
  if (!hasContent && !data.length) return { output: [], cursor, heldFrames: previousHeldFrames, heldBytes: previousHeldBytes,
    semanticOutputDelivered: previousSemanticOutputDelivered, terminal: false, delay: 0 }
  if (Number.isSafeInteger(id) && id > 0 && id <= cursor) {
    return { output: [], cursor, heldFrames: previousHeldFrames, heldBytes: previousHeldBytes,
      semanticOutputDelivered: previousSemanticOutputDelivered, terminal: false, delay: 0 }
  }
  const nextCursor = Number.isSafeInteger(id) && id > 0 ? id : cursor
  const frame = `${raw}\n\n`
  const event = data.length ? asRecord(parseSSEData(data.join('\n'))) : undefined
  const type = stringValue(event?.type)
  const semantic = event ? semanticEvent(event) : false
  const terminal = terminalTypes.has(type)
  const outputText = typeof event?.type === 'string' && (event.type === 'error' || terminal) ? frame : frame
  const heldFrames = [...previousHeldFrames, outputText]
  const heldBytes = previousHeldBytes + outputText.length
  if (heldBytes > maxFrameLength) {
    throw failure('unknown', 'MODEL_RESPONSE_PREAMBLE_TOO_LARGE', '模型响应前置事件超过浏览器处理上限。', operation, 'stream')
  }

  if (terminal && event && retryableTerminal(event)) {
    const receipt = await readReceipt(operation, session, transport.sessionId, signal)
    const retryIsSafe = !previousSemanticOutputDelivered && !terminalHasOutputOrUsage(event)
    if (receipt?.status === 'failed' && receipt.retryable && retryIsSafe && operation.attempts < maxSafeModelRetries) {
      reportRetry(transport, operation)
      const retry = await newOperation(transport, operationBody(operation), operation.attempts + 1)
      return { output: [], cursor: nextCursor, heldFrames: [], heldBytes: 0,
        semanticOutputDelivered: false, terminal: false, retryOperation: retry,
        delay: retryDelay(operation, receipt.retry_after_ms) }
    }
    if (receipt?.status === 'failed' && receipt.retryable && operation.attempts >= maxSafeModelRetries) {
      const exhausted = failure('permanent', 'MODEL_RETRY_LIMIT_REACHED',
        `已达到 5 次安全重试上限（${receipt.error_code || '模型请求失败'}）。`, operation, 'stream')
      reportFailure(transport, exhausted)
      return { output: heldFrames, cursor: nextCursor, heldFrames: [], heldBytes: 0,
        semanticOutputDelivered: previousSemanticOutputDelivered, terminal: true, delay: 0 }
    }
    if (receipt?.status === 'failed' && receipt.retryable && !retryIsSafe) {
      const unsafe = failure('unknown', 'MODEL_OPERATION_RETRY_UNSAFE',
        '服务端标记可重试，但响应中已有输出或用量，系统不会再次调用模型。', operation, 'stream')
      reportFailure(transport, unsafe)
      return { output: heldFrames, cursor: nextCursor, heldFrames: [], heldBytes: 0,
        semanticOutputDelivered: previousSemanticOutputDelivered, terminal: true, delay: 0 }
    }
    if (receipt?.status === 'unknown' || receipt?.replay_expired || !receipt) {
      throw operationFailureForReceipt(operation, receipt, 'MODEL_OPERATION_RESULT_UNKNOWN', '原请求的完整结果无法恢复。')
    }
    if (receipt?.status === 'cancelled' || receipt?.cancel_requested) {
      throw failure('cancelled', receipt.error_code || 'MODEL_OPERATION_CANCELLED', '模型调用已取消。', operation, 'stream')
    }
    const problem = operationFailureForReceipt(operation, receipt, 'MODEL_RESPONSE_FAILED', '模型请求失败。')
    if (problem.failure.kind === 'permanent') {
      reportFailure(transport, problem)
      return { output: heldFrames, cursor: nextCursor, heldFrames: [], heldBytes: 0,
        semanticOutputDelivered: previousSemanticOutputDelivered, terminal: true, delay: 0 }
    }
    throw problem
  }

  if (terminal && event && terminalResult(event)) {
    return { output: heldFrames, cursor: nextCursor, heldFrames: [], heldBytes: 0,
      semanticOutputDelivered: previousSemanticOutputDelivered, terminal: true, delay: 0 }
  }
  if (semantic) {
    return { output: heldFrames, cursor: nextCursor, heldFrames: [], heldBytes: 0,
      semanticOutputDelivered: true, terminal: false, delay: 0 }
  }
  return { output: [], cursor: nextCursor, heldFrames, heldBytes,
    semanticOutputDelivered: previousSemanticOutputDelivered, terminal: false, delay: 0 }
}

function parseSSEData(data: string): unknown {
  try {
    return JSON.parse(data)
  } catch {
    return undefined
  }
}

function isCompleteSSEFrame(raw: string) {
  const data = raw.split(/\r?\n/).filter(line => line.startsWith('data:'))
    .map(line => line.slice(5).replace(/^ /, '')).join('\n')
  return !data || data === '[DONE]' || asRecord(parseSSEData(data)) !== undefined
}

function responseFromSSE(response: Response, operation: NativeModelOperation, transport: NativeModelTransport,
  session: TokenSession, signal?: AbortSignal | null) {
  const iterator = recoverableResponseFrames(response, operation, transport, session, signal)
  const body = new ReadableStream<Uint8Array>({
    async pull(controller) {
      try {
        const next = await iterator.next()
        if (next.done) controller.close()
        else controller.enqueue(next.value)
      } catch (error) {
        if (signal?.aborted) {
          controller.error(signal.reason)
          return
        }
        reportFailure(transport, error)
        controller.error(error)
      }
    },
    async cancel() { await iterator.return?.(undefined) },
  })
  const headers = new Headers(response.headers)
  headers.set('Content-Type', 'text/event-stream; charset=utf-8')
  headers.delete('content-length')
  headers.delete('content-encoding')
  return normalizeResponsesStream(new Response(body, { status: 200, headers }))
}

async function operationResponse(transport: NativeModelTransport, body: string, signal?: AbortSignal | null) {
  const session: TokenSession = {
    value: transport.sessionToken,
    refreshToken: transport.refreshToken,
    onRefresh: token => { transport.sessionToken = token },
  }
  let operation = transport.pending
  if (!operation) operation = await newOperation(transport, body, 0)
  else await persistOperation(transport, operation)
  try {
    const result = await responseForOperation(operation, transport, session, signal, !!transport.pending)
    return responseFromSSE(result.response, result.operation, transport, session, signal)
  } catch (error) {
    if (signal?.aborted) throw signal.reason
    reportFailure(transport, error)
    throw error
  }
}

export async function cancelModelOperation(id: string, token: string,
  refreshToken?: (failedToken: string) => Promise<string | undefined>): Promise<NativeCancelOutcome> {
  const session: TokenSession = { value: token, refreshToken }
  const response = await mutateModelOperation(id, session, 'POST', 'cancel')
  const data = asRecord(asRecord(await response.json())?.data)
  if (!data?.cancel_requested) throw new Error('模型取消未确认。')
  if (data.status === 'cancelled' || data.status === 'failed' || data.status === 'succeeded' || data.status === 'unknown') return data.status
  if (data.status !== 'running') throw new Error('模型取消回执状态无效。')
  const signal = AbortSignal.timeout(1_200)
  const operation = { id, attempts: 0 }
  for (;;) {
    await delay(100, signal)
    const receipt = await readReceipt(operation, session, '', signal)
    if (!receipt?.cancel_requested) throw new Error('模型取消未确认。')
    if (receipt.status !== 'running') return receipt.status
  }
}

export async function replayCompletedModelOperation(
  id: string,
  token: string,
  refreshToken?: (failedToken: string) => Promise<string | undefined>,
  signal = AbortSignal.timeout(8_000),
) {
  const session: TokenSession = { value: token, refreshToken }
  const response = await openEvents({ id, attempts: 0 }, 0, session, '', signal)
  return normalizeResponsesStream(response)
}

export async function deleteModelOperation(id: string, token: string, refreshToken?: (failedToken: string) => Promise<string | undefined>) {
  await mutateModelOperation(id, { value: token, refreshToken }, 'DELETE', '')
}

async function mutateModelOperation(
  id: string,
  session: TokenSession,
  method: 'POST' | 'DELETE',
  suffix: string,
) {
  const url = `${endpoint(id)}${suffix ? `/${suffix}` : ''}`
  const timeoutMs = suffix === 'cancel' ? 2_500 : 8_000
  const response = await authenticatedFetch(session, '', sessionRequest(session, '', url, {
    method, signal: AbortSignal.timeout(timeoutMs),
  }))
  if (!response.ok && (method !== 'DELETE' || response.status !== 404)) {
    throw new Error(method === 'DELETE' ? '模型回放内容删除未确认。' : '模型取消未确认。')
  }
  return response
}

export function createModelFetch(transport: NativeModelTransport): typeof fetch {
  return async (_input, init) => {
    const body = init?.body
    if (typeof body !== 'string') throw new Error('模型请求格式无效。')
    return operationResponse(transport, body, init?.signal)
  }
}

function modelFailure(code?: string) {
  switch (code) {
    case 'INSUFFICIENT_BALANCE': return '余额不足，请充值后再试。'
    case 'MODEL_ROUTE_CHANGED':
    case 'MODEL_NOT_FOUND': return '工作台当前分组无法调用此模型。'
    case 'MODEL_OPERATION_KEY_UNAVAILABLE': return '暂时无法使用系统分配的 Agent 专用 Key，请联系管理员。'
    case 'MODEL_OPERATION_CANCELLED': return '模型调用已取消。'
    case 'MODEL_OPERATION_CAPACITY':
    case 'GATEWAY_QUEUE_FULL':
    case 'GATEWAY_CONCURRENCY_LIMIT': return '当前模型请求较多，请稍后重试。'
    case 'MODEL_UPSTREAM_ACCESS_DENIED': return '模型上游拒绝访问或触发风控拦截，请切换模型或检查上游账号配置。'
    case 'MODEL_UPSTREAM_RATE_LIMITED':
    case 'RATE_LIMIT_EXCEEDED':
    case 'HTTP_429': return '当前模型上游请求已达频率上限，请稍后重试或切换模型。'
    case 'MODEL_UPSTREAM_UNAVAILABLE':
    case 'HTTP_502':
    case 'HTTP_503':
    case 'HTTP_504': return '当前模型上游服务繁忙或暂时不可用，请稍后重试或切换模型。'
    case 'MODEL_QUOTA_EXHAUSTED': return '当前模型调用额度已用完，请稍后重试或切换模型。'
    case 'MODEL_CONTEXT_TOO_LARGE': return '对话内容超出模型上下文上限，可点击右下角上下文圆环提炼状态并开启新对话。'
    case 'MODEL_RESPONSE_FAILED': return '模型上游返回异常，未能生成有效回复，请稍后重试或切换模型。'
    case 'MODEL_RESPONSE_INCOMPLETE': return '模型输出被中途截断，未能生成完整回答，请重试或缩小单步任务范围。'
    case 'MODEL_REQUEST_FAILED': return '模型请求发送失败，请稍后重试或切换模型。'
    case 'MODEL_STREAM_TIMEOUT': return '上游模型响应超时，请稍后重试或切换模型。'
    case 'MODEL_OPERATION_INTERRUPTED': return '模型请求中途被中断，请重新发送或继续重试。'
    case 'MODEL_STREAM_FINISH_MISSING': return '上游流式响应提前断开，请重试或切换模型。'
    case 'MODEL_RESPONSE_TOO_LARGE': return '单步输出体积超出上限，未能完整保存，请重试或拆分需求。'
    case 'MODEL_OPERATION_NOT_RETRYABLE': return '本次模型调用失败且无法自动重试，请重新发送或切换模型。'
    case 'MODEL_OPERATION_RESULT_UNKNOWN':
    case 'MODEL_OPERATION_UPSTREAM_UNCONFIRMED':
    case 'MODEL_OPERATION_SETTLEMENT_UNCONFIRMED': return '模型响应状态未确认，请重新发送或稍后查看账单记录。'
    default: return code ? `模型调用失败（${code}），请稍后重试。` : '模型调用失败，请稍后重试。'
  }
}
