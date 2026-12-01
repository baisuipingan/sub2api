import { stream } from '@earendil-works/pi-ai/api/openai-responses'
import type { Model, SimpleStreamOptions, TranscriptContext } from '@earendil-works/pi-ai'
import type { NativeTextPlacement } from './protocol'

type WireObject = Record<string, unknown>

function isObject(value: unknown): value is WireObject {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}

export function responseTextPlacement(event: unknown): { index: number; placement?: NativeTextPlacement } | undefined {
  if (!isObject(event) || (event.type !== 'response.output_item.added' && event.type !== 'response.output_item.done') ||
      typeof event.output_index !== 'number' || !Number.isSafeInteger(event.output_index) || event.output_index < 0 ||
      !isObject(event.item) || event.item.type !== 'message') return
  const phase = event.item.phase
  const placement = phase === 'commentary' ? 'commentary' : phase === 'final_answer' ? 'answer' : undefined
  return { index: event.output_index, placement }
}

const terminalTypes = new Set(['response.completed', 'response.incomplete', 'response.failed', 'response.done', 'response.cancelled', 'response.canceled'])
const maxFrameLength = 6 * 1024 * 1024

// Normalize the native Responses wire format before passing it to Pi. Pi owns
// the per-item parser and the next-model/tool decision.
export function normalizeResponsesStream(response: Response, cursor: (id: number) => void = () => {}): Response {
  if (!response.ok || !response.body || !response.headers.get('content-type')?.includes('text/event-stream')) return response
  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  const encoder = new TextEncoder()
  const finishedItems = new Map<number, WireObject>()
  let pending = ''
  let ended = false

  function frame(text: string): { content: string; terminal: boolean } {
    let id = 0
    const data: string[] = []
    for (const line of text.split(/\r?\n/)) {
      if (line.startsWith('id:')) id = Number(line.slice(3).trim())
      if (line.startsWith('data:')) data.push(line.slice(5).replace(/^ /, ''))
    }
    if (!data.length || data.join('\n') === '[DONE]') return { content: '', terminal: false }
    const event: unknown = JSON.parse(data.join('\n'))
    if (!isObject(event) || typeof event.type !== 'string') throw new Error('模型响应事件格式无效。')
    const encode = (item: WireObject) => `data: ${JSON.stringify(item)}\n\n`
    if (event.type === 'response.output_item.done' && Number.isSafeInteger(event.output_index) && isObject(event.item)) {
      finishedItems.set(event.output_index as number, event.item)
    }
    if (!terminalTypes.has(event.type)) {
      if (Number.isSafeInteger(id) && id > 0) cursor(id)
      return { content: encode(event), terminal: event.type === 'error' }
    }

    if (!isObject(event.response)) throw new Error('模型没有返回有效的结束信息。')
    const final = event.response
    const status = typeof final.status === 'string' ? final.status : ({
      'response.completed': 'completed', 'response.done': 'completed', 'response.incomplete': 'incomplete',
      'response.cancelled': 'cancelled', 'response.canceled': 'cancelled',
    }[event.type] ?? 'failed')
    if (status === 'cancelled' || status === 'canceled' || status === 'failed') {
      return { content: encode({ ...event, type: 'response.failed', response: { ...final, status } }), terminal: true }
    }
    if (status !== 'completed' && status !== 'incomplete') throw new Error('模型响应尚未结束。')

    const additions: string[] = []
    if (Array.isArray(final.output)) {
      final.output.forEach((item: unknown, outputIndex) => {
        if (!isObject(item)) return
        const known = finishedItems.get(outputIndex)
        if (item.type === 'function_call' && status === 'completed') {
          if (item.status && item.status !== 'completed') throw new Error('模型返回了未完成的工具调用。')
          const args: unknown = typeof item.arguments === 'string' ? JSON.parse(item.arguments) : undefined
          if (!isObject(args) || !item.call_id || !item.name) throw new Error('模型工具参数不完整。')
          if (known && (known.call_id !== item.call_id || known.name !== item.name || known.arguments !== item.arguments)) {
            throw new Error('模型返回了冲突的工具调用结果。')
          }
        }
        if (!known && (item.type === 'message' || item.type === 'reasoning' || (item.type === 'function_call' && status === 'completed'))) {
          additions.push(encode({ type: 'response.output_item.done', output_index: outputIndex, item }))
        }
      })
      if (final.output.length && status === 'completed') {
        for (const [index, item] of finishedItems) {
          const canonical: unknown = final.output[index]
          if (item.type === 'function_call' && (!isObject(canonical) || canonical.type !== 'function_call')) {
            throw new Error('模型结束结果缺少已发送的工具调用。')
          }
        }
      }
    }
    if (Number.isSafeInteger(id) && id > 0) cursor(id)
    return {
      content: additions.join('') + encode({
        ...event, type: status === 'completed' ? 'response.completed' : 'response.incomplete',
        response: { ...final, status },
      }),
      terminal: true,
    }
  }

  async function release() {
    if (ended) return
    ended = true
    await reader.cancel().catch(() => undefined)
    reader.releaseLock()
  }

  const body = new ReadableStream<Uint8Array>({
    async pull(controller) {
      try {
        for (;;) {
          const boundary = /\r?\n\r?\n/.exec(pending)
          if (boundary) {
            if (boundary.index > maxFrameLength) throw new Error('模型响应事件超过浏览器处理上限。')
            const result = frame(pending.slice(0, boundary.index))
            pending = pending.slice(boundary.index + boundary[0].length)
            if (result.content) controller.enqueue(encoder.encode(result.content))
            if (result.terminal) {
              controller.close()
              await release()
              return
            }
            if (result.content) return
            continue
          }
          if (pending.length > maxFrameLength) throw new Error('模型响应事件超过浏览器处理上限。')
          const chunk = await reader.read()
          if (chunk.done) {
            pending += decoder.decode()
            if (pending.trim()) {
              const result = frame(pending)
              if (result.content) controller.enqueue(encoder.encode(result.content))
            }
            controller.close()
            await release()
            return
          }
          pending += decoder.decode(chunk.value, { stream: true })
        }
      } catch (error) {
        await release()
        controller.error(error)
      }
    },
    cancel: release,
  })
  const headers = new Headers(response.headers)
  headers.delete('content-length')
  headers.delete('content-encoding')
  return new Response(body, { status: response.status, statusText: response.statusText, headers })
}

function reasoningEffort(value: SimpleStreamOptions['reasoning']) {
  switch (value) {
    case 'minimal':
    case 'low':
    case 'medium':
    case 'high':
    case 'xhigh':
      return value
    case 'max':
      return 'xhigh'
  }
}

export function streamNativeResponses(
  model: Model<'openai-responses'>,
  context: TranscriptContext,
  options: SimpleStreamOptions | undefined,
  transport: typeof fetch,
  onProviderStreamEvent?: SimpleStreamOptions['onProviderStreamEvent'],
  nativeResponsesProvider?: 'deepseek',
) {
  return stream(model, context, {
    ...options,
    // Pi validates the provider credential before invoking the custom transport.
    // The transport sends only the user's login token to the workbench endpoint.
    apiKey: 'workbench-session',
    fetch: transport,
    onProviderStreamEvent,
    maxRetries: 0,
    reasoningEffort: reasoningEffort(options?.reasoning),
    onPayload: (payload: unknown) => {
      if (!isObject(payload)) return payload
      if (nativeResponsesProvider === 'deepseek' && options?.reasoning === 'max' && isObject(payload.reasoning)) {
        payload.reasoning.effort = 'max'
      }
      if (Array.isArray(payload.tools) && payload.tools.length) {
        payload.tool_choice = 'auto'
        payload.parallel_tool_calls = true
      }
      return payload
    },
  })
}
