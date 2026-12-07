import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  cancelModelOperation,
  createModelFetch,
  deleteModelOperation,
  replayCompletedModelOperation,
  NativeModelOperationError,
  type NativeModelFailure,
  type NativeModelOperation,
  type NativeModelTransport,
} from './modelTransport'
import { streamNativeResponses } from './responses'

const originalID = '7b28f62e-9649-4d4b-afca-1d0de2129e44'
const retryIDs = [
  'a33fd4db-41ef-4f99-a6e7-5dbfb2e3a310',
  'b711a586-31e5-433e-a456-a403e2354ef3',
  'c522b697-42f6-444f-b567-b514f3465f04',
  'd633c7a8-5307-4550-c678-c62504576a15',
  'e744d8b9-6418-4661-d789-d73615687b26',
]

function event(id: number, data: Record<string, unknown>) {
  return `id: ${id}\ndata: ${JSON.stringify(data)}\n\n`
}

function sse(body: string, status = 200) {
  return new Response(body, { status, headers: { 'content-type': 'text/event-stream; charset=utf-8' } })
}

function receipt(status: string, extras: Record<string, unknown> = {}) {
  return new Response(JSON.stringify({ code: 0, data: { status, ...extras } }), {
    headers: { 'content-type': 'application/json' },
  })
}

function responseText() {
  return event(2, { type: 'response.output_text.delta', delta: 'hello' }) + event(3, {
    type: 'response.completed', response: {
      id: 'resp_1', status: 'completed', output: [{ type: 'message', role: 'assistant', status: 'completed', content: [{ type: 'output_text', text: 'hello' }] }],
    },
  })
}

function makeTransport(overrides: Partial<NativeModelTransport> = {}) {
  const saved: NativeModelOperation[] = []
  const active: string[] = []
  const failures: NativeModelFailure[] = []
  const transport: NativeModelTransport = {
    sessionToken: 'jwt-old', sessionId: 'session-123',
    async save(operation) { saved.push({ ...operation }) },
    onOperation(id) { active.push(id) },
    onFailure(value) { failures.push(value) },
    ...overrides,
  }
  return { transport, saved, active, failures }
}

function installUUIDs(ids: string[]) {
  let index = 0
  vi.spyOn(crypto, 'randomUUID').mockImplementation(() => ids[index++] ?? `retry-${index}`)
}

function installFetch(implementation: (request: Request) => Promise<Response> | Response) {
  const requests: Request[] = []
  vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    // Use the fake request's native signal to avoid mixing jsdom with Node 24.
    const request = input instanceof Request && init === undefined ? input : new Request(input, init ? { ...init, signal: undefined } : undefined)
    requests.push(request)
    return implementation(request)
  }))
  return requests
}

describe('browser-native model transport', () => {
  beforeEach(() => {
    installUUIDs([...retryIDs])
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it('authenticates a model call with the login session and conversation ID', async () => {
    const { transport } = makeTransport()
    const requests = installFetch(request => {
      expect(request.method).toBe('POST')
      expect(request.headers.has('X-API-Key')).toBe(false)
      expect(request.headers.get('Authorization')).toBe('Bearer jwt-old')
      expect(request.headers.get('X-Workbench-Session-ID')).toBe('session-123')
      return sse(responseText())
    })

    const response = await createModelFetch(transport)('https://api.example/v1/responses', {
      method: 'POST', body: '{"model":"gpt-6.2-sol","input":"hello","store":false,"stream":true}',
    })
    const body = await response.text()

    expect(body).toContain('response.output_text.delta')
    expect(body).toContain('response.completed')
    expect(requests).toHaveLength(1)
  })

  it('starts the Pi Responses stream without a user-supplied API key', async () => {
    const stream = sse(responseText())
    const adapter = vi.fn<typeof fetch>().mockResolvedValue(stream)
    const result = await streamNativeResponses({
      id: 'gpt-6.2-sol', name: 'Fixture', api: 'openai-responses', provider: 'openai',
      baseUrl: 'https://api.example/v1', reasoning: false, input: ['text'],
      cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
      contextWindow: 128_000, maxTokens: 8_192,
    }, { messages: [{ role: 'user', content: 'hello', timestamp: 0 }] }, {
      signal: AbortSignal.timeout(2_000),
    }, adapter).result()

    expect(adapter).toHaveBeenCalledOnce()
    expect(result.stopReason, result.errorMessage).toBe('stop')
  })

  it('keeps plaintext reasoning out of the checkpoint without a provider header', async () => {
    const { transport, saved } = makeTransport()
    const body = '{"model":"fixture","input":[{"type":"reasoning","content":[{"type":"reasoning_text","text":"ephemeral"}]}]}'
    installFetch(async request => {
      expect(request.method).toBe('POST')
      expect(request.headers.has('X-Workbench-Responses-Provider')).toBe(false)
      expect(await request.text()).toBe(body)
      return sse(responseText())
    })

    const result = await createModelFetch(transport)('', { body })
    expect(await result.text()).toContain('response.completed')
    expect(saved).toEqual([{ id: retryIDs[0], attempts: 0 }])
  })

  it('only attaches to an existing operation when its request body was never stored', async () => {
    const { transport } = makeTransport({ pending: { id: originalID, attempts: 0 } })
    const requests = installFetch(request => request.url.includes('/events?') ? sse(responseText()) : receipt('succeeded'))

    const response = await createModelFetch(transport)('', { body: '{"input":"not the original body"}' })
    expect(await response.text()).toContain('response.completed')
    expect(requests.map(request => request.method)).toEqual(['GET', 'GET'])
  })

  it.each(['missing', 'failed'])('does not replace a missing request body when its receipt is %s', async status => {
    const { transport } = makeTransport({ pending: { id: originalID, attempts: 0 } })
    const requests = installFetch(() => status === 'missing' ? new Response(null, { status: 404 }) : receipt('failed', { retryable: true }))

    await expect(createModelFetch(transport)('', { body: '{"input":"not the original body"}' }))
      .rejects.toMatchObject({ failure: { code: 'MODEL_OPERATION_BODY_UNAVAILABLE', operationId: originalID } })
    expect(requests.map(request => request.method)).toEqual(['GET'])
  })

  it('reattaches after a truncated stream using the last complete server event ID', async () => {
    installUUIDs([originalID])
    const onProgress = vi.fn()
    const { transport } = makeTransport({ onProgress })
    const requests = installFetch(request => {
      if (request.method === 'POST') return sse(event(1, { type: 'response.output_text.delta', delta: 'first-' }))
      if (request.url.includes('/events?after=1')) return sse(
        event(1, { type: 'response.output_text.delta', delta: 'first-' }) +
        event(2, { type: 'response.output_text.delta', delta: 'second' }) + event(3, {
        type: 'response.completed', response: { id: 'resp_1', status: 'completed', output: [] },
        }),
      )
      if (request.url.endsWith(originalID)) return receipt('running', { last_event_id: 3 })
      throw new Error(`unexpected request ${request.method} ${request.url}`)
    })

    const response = await createModelFetch(transport)('', { method: 'POST', body: '{"model":"gpt-6.2-sol","input":"hello","store":false,"stream":true}' })
    const body = await response.text()

    expect(body.match(/response.output_text.delta/g)).toHaveLength(2)
    expect(body).toContain('first-')
    expect(body).toContain('second')
    expect(requests.map(request => request.method)).toEqual(['POST', 'GET', 'GET'])
    expect(requests[2]?.url).toContain('/events?after=1')
    expect(requests.every(request => request.headers.get('X-Workbench-Session-ID') === 'session-123')).toBe(true)
    expect(onProgress.mock.calls.flat()).toEqual([
      { kind: 'generating' }, { kind: 'reconnecting', attempt: 1, limit: 5 }, { kind: 'generating' },
    ])
  })

  it('reattaches the original request after transient receipt and replay read failures', async () => {
    vi.useFakeTimers()
    installUUIDs([originalID])
    const onProgress = vi.fn()
    const { transport, saved } = makeTransport({ onProgress })
    let receipts = 0
    let replayReads = 0
    const requests = installFetch(request => {
      if (request.method === 'POST') return sse(event(1, { type: 'response.output_text.delta', delta: 'first-' }))
      if (request.url.endsWith('/events?after=1')) {
        if (++replayReads === 1) return new Response(null, { status: 503 })
        return sse(responseText())
      }
      if (++receipts === 1) throw new TypeError('Network request failed')
      return receipt('succeeded')
    })

    const promise = createModelFetch(transport)('', { body: '{"model":"m"}' }).then(response => response.text())
    await vi.runAllTimersAsync()
    const body = await promise

    expect(body.match(/first-/g)).toHaveLength(1)
    expect(body).toContain('response.completed')
    expect(requests.filter(request => request.method === 'POST')).toHaveLength(1)
    expect(requests.every(request => new URL(request.url).pathname.includes(originalID))).toBe(true)
    expect(requests.filter(request => request.url.endsWith('/events?after=1'))).toHaveLength(2)
    expect(onProgress.mock.calls.flat().filter(progress => progress.kind === 'reconnecting').map(progress => progress.attempt)).toEqual([1, 2, 3])
    expect(saved.map(operation => operation.id)).toEqual([originalID])
  })

  it('stops recovery immediately if the receipt becomes unknown after a temporary outage', async () => {
    vi.useFakeTimers()
    installUUIDs([originalID])
    const { transport, failures } = makeTransport()
    let receiptReads = 0
    const requests = installFetch(request => {
      if (request.method === 'POST') return sse(event(1, { type: 'response.output_text.delta', delta: 'partial' }))
      if (++receiptReads === 1) return new Response(null, { status: 503 })
      return receipt('unknown', { error_code: 'MODEL_OPERATION_INTERRUPTED' })
    })

    const promise = createModelFetch(transport)('', { body: '{"model":"m"}' }).then(response => response.text())
    const check = expect(promise).rejects.toMatchObject({ failure: { kind: 'unknown', code: 'MODEL_OPERATION_INTERRUPTED', terminal: true } })
    await vi.runAllTimersAsync()
    await check

    expect(requests.map(request => request.method)).toEqual(['POST', 'GET', 'GET'])
    expect(failures).toHaveLength(1)
  })

  it('bounds repeated unavailable receipt reads without reissuing the model call', async () => {
    vi.useFakeTimers()
    installUUIDs([originalID])
    const { transport, failures } = makeTransport()
    const requests = installFetch(request => request.method === 'POST'
      ? sse(event(1, { type: 'response.output_text.delta', delta: 'partial' }))
      : new Response(null, { status: 503 }))

    const promise = createModelFetch(transport)('', { body: '{"model":"m"}' }).then(response => response.text())
    const check = expect(promise).rejects.toMatchObject({ failure: { kind: 'recoverable', code: 'MODEL_OPERATION_RECONNECT_LIMIT' } })
    await vi.runAllTimersAsync()
    await check

    expect(requests.filter(request => request.method === 'GET')).toHaveLength(5)
    expect(requests.filter(request => request.method === 'POST')).toHaveLength(1)
    expect(failures).toHaveLength(1)
  })

  it('does not replay an operation after semantic output has already been emitted', async () => {
    const { transport, failures } = makeTransport()
    const requests = installFetch(request => {
      if (request.method === 'POST') return sse(
        event(1, { type: 'response.output_text.delta', delta: 'visible' }) + event(2, {
          type: 'response.failed', response: { id: 'resp_1', status: 'failed', output: [] },
        }),
      )
      if (request.url.endsWith(originalID) || request.url.endsWith(retryIDs[0]!)) return receipt('failed', { retryable: true, error_code: 'MODEL_UPSTREAM_UNAVAILABLE' })
      throw new Error(`unexpected request ${request.method} ${request.url}`)
    })
    transport.pending = { id: originalID, attempts: 0, body: '{"model":"m","input":"x","store":false,"stream":true}' }

    const response = await createModelFetch(transport)('', { method: 'POST', body: transport.pending.body })
    const body = await response.text()

    expect(body).toContain('visible')
    expect(requests.filter(request => request.method === 'POST')).toHaveLength(1)
    expect(requests.some(request => request.url.endsWith(retryIDs[0]!))).toBe(true)
    expect(failures).toHaveLength(1)
    expect(failures[0]?.kind).toBe('unknown')
  })

  it('reattaches a retried operation after its stream truncates before semantic output', async () => {
    installUUIDs([retryIDs[0]!])
    const { transport } = makeTransport()
    transport.pending = { id: originalID, attempts: 0, body: '{"model":"m","input":"x","store":false,"stream":true}' }
    const requests = installFetch(request => {
      if (request.method === 'GET' && request.url.endsWith(originalID)) {
        return receipt('failed', { retryable: true, error_code: 'MODEL_UPSTREAM_RATE_LIMITED' })
      }
      if (request.method === 'POST' && request.url.endsWith(retryIDs[0]!)) {
        return sse(event(1, { type: 'response.output_text.delta', delta: 'first-' }))
      }
      if (request.method === 'GET' && request.url.endsWith(retryIDs[0]!)) {
        return receipt('running', { last_event_id: 1 })
      }
      if (request.url.endsWith(`/events?after=1`)) {
        return sse(event(2, { type: 'response.output_text.delta', delta: 'second' }) + event(3, {
          type: 'response.completed', response: { id: 'resp_retry', status: 'completed', output: [] },
        }))
      }
      throw new Error(`unexpected request ${request.method} ${request.url}`)
    })

    const response = await createModelFetch(transport)('', { method: 'POST', body: transport.pending.body })
    const body = await response.text()

    expect(body).toContain('first-')
    expect(body).toContain('second')
    expect(requests.some(request => request.url.endsWith(`${retryIDs[0]!}/events?after=1`))).toBe(true)
    expect(requests.filter(request => request.method === 'POST')).toHaveLength(1)
  })

  it('uses a fresh operation ID only after an explicit safe retry receipt', async () => {
    vi.useFakeTimers()
    installUUIDs([originalID, ...retryIDs])
    const onProgress = vi.fn()
    const { transport, active } = makeTransport({ onProgress })
    const requests = installFetch(request => {
      if (request.method === 'POST' && request.url.endsWith(originalID)) {
        return sse(event(1, { type: 'response.failed', response: { id: 'resp_1', status: 'failed', output: [] } }))
      }
      if (request.method === 'GET' && request.url.endsWith(originalID)) {
        return receipt('failed', { retryable: true, retry_after_ms: 0, error_code: 'MODEL_UPSTREAM_RATE_LIMITED' })
      }
      if (request.method === 'POST' && request.url.endsWith(retryIDs[0])) return sse(responseText())
      throw new Error(`unexpected request ${request.method} ${request.url}`)
    })
    const response = await createModelFetch(transport)('', { method: 'POST', body: '{"model":"m","input":"x","store":false,"stream":true}' })
    const bodyPromise = response.text()
    await vi.runAllTimersAsync()
    const body = await bodyPromise

    expect(body).toContain('response.completed')
    expect(requests.filter(request => request.method === 'POST')).toHaveLength(2)
    expect(active).toContain(retryIDs[0])
    expect(onProgress.mock.calls.flat()).toEqual([
      { kind: 'generating' }, { kind: 'retrying', attempt: 1, limit: 5 }, { kind: 'generating' },
    ])
  })

  it('reattaches the admitted request after the POST acknowledgement is lost', async () => {
    installUUIDs([originalID])
    const { transport } = makeTransport()
    let postCalls = 0
    const requests = installFetch(request => {
      if (request.method === 'POST') {
        postCalls++
        if (postCalls === 1) throw new TypeError('connection closed after admission')
      }
      if (request.method === 'GET' && request.url.endsWith(originalID)) return receipt('running')
      if (request.url.endsWith('/events?after=0')) return sse(responseText())
      throw new Error(`unexpected request ${request.method} ${request.url}`)
    })

    const response = await createModelFetch(transport)('', { method: 'POST', body: '{"model":"m","input":"x","store":false,"stream":true}' })
    const body = await response.text()

    expect(body).toContain('response.completed')
    expect(postCalls).toBe(1)
    expect(requests.map(request => request.method)).toEqual(['POST', 'GET', 'GET'])
  })

  it('reports capacity backoff separately and keeps the original operation ID', async () => {
    vi.useFakeTimers()
    installUUIDs([originalID])
    const onProgress = vi.fn()
    const { transport, active } = makeTransport({ onProgress })
    let postCalls = 0
    const requests = installFetch(request => {
      if (request.method === 'GET') return new Response(null, { status: 404 })
      postCalls++
      if (postCalls === 1) {
        return new Response(JSON.stringify({ code: 'MODEL_OPERATION_CAPACITY' }), {
          status: 429, headers: { 'content-type': 'application/json' },
        })
      }
      return sse(responseText())
    })
    const result = createModelFetch(transport)('', { method: 'POST', body: '{"model":"m","input":"x","store":false,"stream":true}' })
    await vi.runAllTimersAsync()
    expect(await (await result).text()).toContain('response.completed')

    expect(requests.map(request => request.method)).toEqual(['POST', 'GET', 'POST'])
    expect(requests.every(request => request.url.endsWith(originalID))).toBe(true)
    expect(active).toEqual([originalID])
    expect(onProgress.mock.calls.flat()).toEqual([
      { kind: 'waiting-for-capacity', attempt: 1, limit: 5 }, { kind: 'generating' },
    ])
  })

  it('allows exactly five explicit safe retries and reports exhaustion', async () => {
    vi.useFakeTimers()
    installUUIDs([originalID, ...retryIDs])
    const { transport, failures } = makeTransport()
    const requests = installFetch(request => {
      if (request.method === 'POST') return sse(event(1, { type: 'response.failed', response: { id: 'resp_x', status: 'failed', output: [] } }))
      const attempt = request.url.endsWith(originalID) ? 0 : retryIDs.findIndex(id => request.url.endsWith(id)) + 1
      return receipt('failed', { retryable: true, error_code: 'MODEL_UPSTREAM_RATE_LIMITED', retry_after_ms: 0, attempt })
    })
    const response = await createModelFetch(transport)('', { method: 'POST', body: '{"model":"m","input":"x","store":false,"stream":true}' })
    const bodyPromise = response.text()
    await vi.runAllTimersAsync()
    const body = await bodyPromise

    expect(requests.filter(request => request.method === 'POST')).toHaveLength(6)
    expect(failures).toHaveLength(1)
    expect(failures[0]?.kind).toBe('permanent')
    expect(failures[0]?.code).toBe('MODEL_RETRY_LIMIT_REACHED')
    expect(body).toContain('response.failed')
  })

  it('never issues a fresh model call when the original outcome is unknown', async () => {
    const { transport, failures } = makeTransport()
    const requests = installFetch(request => {
      if (request.method === 'POST') return sse(event(1, { type: 'response.output_text.delta', delta: 'partial' }))
      return receipt('unknown', { error_code: 'MODEL_OPERATION_INTERRUPTED' })
    })
    transport.pending = { id: originalID, attempts: 0, body: '{"model":"m","input":"x","store":false,"stream":true}' }

    await expect(createModelFetch(transport)('', { method: 'POST', body: transport.pending.body })).rejects.toBeInstanceOf(NativeModelOperationError)

    expect(requests.filter(request => request.method === 'POST')).toHaveLength(0)
    expect(requests).toHaveLength(1)
    expect(failures[0]?.kind).toBe('unknown')
  })

  it('refreshes the session token once and replays the same operation', async () => {
    const { transport } = makeTransport({ refreshToken: vi.fn().mockResolvedValue('jwt-refreshed') })
    const seen: string[] = []
    installFetch(request => {
      seen.push(request.headers.get('Authorization') || '')
      if (seen.length === 1) return new Response('', { status: 401 })
      return sse(responseText())
    })

    const response = await createModelFetch(transport)('', { method: 'POST', body: '{"model":"m","input":"x","store":false,"stream":true}' })
    await response.text()

    expect(seen).toEqual(['Bearer jwt-old', 'Bearer jwt-refreshed'])
    expect(transport.refreshToken).toHaveBeenCalledWith('jwt-old')
  })

  it('cancels or deletes model operation replay content through the same authenticated route', async () => {
    const requests = installFetch(request => request.method === 'POST'
      ? receipt('cancelled', { cancel_requested: true }) : new Response(null, { status: 200 }))
    vi.stubGlobal('AbortSignal', { timeout: () => undefined })

    await cancelModelOperation(originalID, 'jwt-old')
    await deleteModelOperation(originalID, 'jwt-old')

    expect(requests.map(request => [request.method, request.url])).toEqual([
      ['POST', `http://localhost:3000${'/api/v1/workbench/model-operations'}/${originalID}/cancel`],
      ['DELETE', `http://localhost:3000${'/api/v1/workbench/model-operations'}/${originalID}`],
    ])
  })

  it('reads a completed operation after cancellation without submitting a model request', async () => {
    const requests = installFetch(request => {
      expect(request.headers.get('Authorization')).toBe('Bearer jwt-old')
      return sse(responseText())
    })
    const response = await replayCompletedModelOperation(originalID, 'jwt-old')

    expect(await response.text()).toContain('response.completed')
    expect(requests.map(request => [request.method, request.url])).toEqual([
      ['GET', `http://localhost:3000/api/v1/workbench/model-operations/${originalID}/events?after=0`],
    ])
  })
})
