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

interface StreamedReasoningItem {
  finished?: WireObject
  id?: string
  outputIndex?: number
  started?: boolean
  addedContent?: unknown
  addedAt: number
  doneAt?: number
  lostRawDone?: boolean
  lastLostDeltaAt?: number
  parts: Map<number, { deltas: string[]; done?: string; doneAt?: number }>
}

function validIndex(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0
}

function hasReasoningContent(value: unknown): value is WireObject[] {
  return Array.isArray(value) && value.length > 0 &&
    value.every(part => isObject(part) && part.type === 'reasoning_text' && typeof part.text === 'string' && part.text.length > 0)
}

// Normalize the native Responses wire format before passing it to Pi. Pi owns
// the per-item parser and the next-model/tool decision.
export function normalizeResponsesStream(response: Response, cursor: (id: number) => void = () => {}): Response {
  if (!response.ok || !response.body || !response.headers.get('content-type')?.includes('text/event-stream')) return response
  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  const encoder = new TextEncoder()
  const finishedItems = new Map<number, WireObject>()
  const reasoningByIndex = new Map<number, StreamedReasoningItem>()
  const reasoningById = new Map<string, StreamedReasoningItem>()
  let latestUnattributedLoss = 0
  let firstFrameHasGap = false
  let frameNumber = 0
  let previousEventID = 0
  let pending = ''
  let ended = false

  function reasoningRecord(outputIndex: unknown, itemId: unknown) {
    const index = validIndex(outputIndex) ? outputIndex : undefined
    const id = typeof itemId === 'string' && itemId ? itemId : undefined
    if (index === undefined && !id) return
    const indexed = index === undefined ? undefined : reasoningByIndex.get(index)
    const identified = id ? reasoningById.get(id) : undefined
    if ((indexed?.id && id && indexed.id !== id) || (identified?.outputIndex !== undefined && index !== undefined && identified.outputIndex !== index) ||
        (indexed && identified && indexed !== identified)) throw new Error('模型返回了冲突的推理上下文。')
    const record: StreamedReasoningItem = indexed ?? identified ?? { parts: new Map(), addedAt: frameNumber }
    if (firstFrameHasGap && !indexed && !identified) record.lastLostDeltaAt = frameNumber
    if (id) {
      record.id = id
      reasoningById.set(id, record)
    }
    if (index !== undefined) {
      record.outputIndex = index
      reasoningByIndex.set(index, record)
    }
    return record
  }

  function markUnattributedLoss() {
    latestUnattributedLoss = frameNumber
    for (const record of new Set([...reasoningByIndex.values(), ...reasoningById.values()])) {
      if (record.doneAt === undefined) record.lastLostDeltaAt = frameNumber
    }
  }

  function rememberReasoning(event: WireObject, type: string) {
    const item = isObject(event.item) && event.item.type === 'reasoning' ? event.item : undefined
    const completedPart = type === 'response.content_part.done' && isObject(event.part) && event.part.type === 'reasoning_text'
      ? event.part : undefined
    const marker = type === 'response.workbench_replay_redacted'
    const rawDelta = type === 'response.reasoning_text.delta'
    const rawDone = type === 'response.reasoning_text.done'
    if (marker) {
      const source = event.source_type
      // Completion events restate their own part, while a missing part
      // start can lose original text. Summaries are separate.
      if (source !== undefined && source !== 'response.reasoning_text.delta' && source !== 'response.reasoning_text.done' &&
          source !== 'response.content_part.added' && source !== 'response.content_part.done') return
      const record = reasoningRecord(event.output_index, event.item_id)
      const isCompletion = source === 'response.reasoning_text.done' || source === 'response.content_part.done'
      if (!record && !isCompletion) markUnattributedLoss()
      else if (record && isCompletion) {
        record.lostRawDone = true
        const index = validIndex(event.content_index) ? event.content_index : 0
        if (!record.parts.has(index)) record.parts.set(index, { deltas: [] })
      }
      else if (record) record.lastLostDeltaAt = frameNumber
      return
    }
    if (!item && !completedPart && !rawDelta && !rawDone) return
    const record = reasoningRecord(event.output_index, item?.id ?? event.item_id)
    if (!record) return
    if (item && type === 'response.output_item.added') record.addedContent = item.content
    if (item && type === 'response.output_item.done') {
      record.finished = item
      record.doneAt = frameNumber
    }
    const index = event.content_index ?? 0
    if (validIndex(index) && (rawDelta || rawDone || completedPart)) {
      const part = record.parts.get(index) ?? { deltas: [] }
      if (rawDelta && typeof event.delta === 'string') part.deltas.push(event.delta)
      const text = completedPart?.text ?? (rawDone ? event.text : undefined)
      if (typeof text === 'string') {
        part.done = text
        part.doneAt = frameNumber
      }
      record.parts.set(index, part)
    }
    return record
  }

  function reasoningWithContent(item: WireObject, record?: StreamedReasoningItem) {
    const { workbench_replay_redacted: marker, ...unmarked } = item
    const content = [item.content, record?.finished?.content, record?.addedContent].find(hasReasoningContent)
    if (content) return { ...unmarked, content }
    if (item.encrypted_content) return unmarked

    const redacted = marker === true || record?.finished?.workbench_replay_redacted === true
    const parts = [...(record?.parts ?? [])].sort(([a], [b]) => a - b)
    const start = record?.addedAt ?? 0
    const end = record?.doneAt ?? frameNumber
    const relevantLoss = latestUnattributedLoss >= start && latestUnattributedLoss <= end ? latestUnattributedLoss : 0
    const lastLoss = Math.max(record?.lastLostDeltaAt ?? 0, relevantLoss)
    // The backend annotates even an empty replay's item with a marker when
    // its full terminal content was removed. If any part survived only as
    // deltas or done, it must be based on an intact stream. A done marker
    // without any captured plaintext still shows that content was removed.
    const hadRawEvent = record?.lostRawDone || (record?.lastLostDeltaAt ?? 0) > 0
    // A final marker describes the durable copy, which may arrive after every
    // live delta. Only a missing raw event in this item prevents reconstruction.
    const completeParts = parts.every(([index, part], ordinal) => index === ordinal && (part.done !== undefined
      ? part.done.length > 0 && (part.doneAt ?? 0) > lastLoss : !lastLoss && part.deltas.some(Boolean)))
    if (parts.length && completeParts) {
      return { ...unmarked, content: parts.map(([, part]) => ({ type: 'reasoning_text', text: part.done ?? part.deltas.join('') })) }
    }
    const lostPlaintext = hadRawEvent || (lastLoss > 0 && parts.length > 0)
    return redacted || lostPlaintext ? { ...unmarked, workbench_replay_redacted: true } : unmarked
  }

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
    frameNumber++
    firstFrameHasGap = false
    if (Number.isSafeInteger(id) && id > 0) {
      if (id !== previousEventID + 1) {
        firstFrameHasGap = previousEventID === 0
        markUnattributedLoss()
      }
      previousEventID = id
    }
    const reasoning = rememberReasoning(event, event.type)
    let reasoningStart = ''
    if (reasoning?.id && reasoning.outputIndex !== undefined && !reasoning.started) {
      reasoning.started = true
      if (event.type !== 'response.output_item.added' || !validIndex(event.output_index)) {
        reasoningStart = encode({ type: 'response.output_item.added', output_index: reasoning.outputIndex,
          item: { id: reasoning.id, type: 'reasoning', status: 'in_progress' } })
      }
    }
    if (event.type === 'response.output_item.added' && isObject(event.item) && event.item.type === 'reasoning' && !validIndex(event.output_index)) {
      if (Number.isSafeInteger(id) && id > 0) cursor(id)
      return { content: reasoningStart, terminal: false }
    }
    const completedIndex = reasoning?.outputIndex ?? event.output_index
    if (event.type === 'response.output_item.done' && validIndex(completedIndex) && isObject(event.item)) {
      finishedItems.set(completedIndex, event.item)
      // The final Responses item may be the first one with full plaintext.
      // Pi closes its reasoning slot at item.done, so close it only once.
      if (event.item.type === 'reasoning') {
        if (Number.isSafeInteger(id) && id > 0) cursor(id)
        return { content: reasoningStart, terminal: false }
      }
    }
    if (!terminalTypes.has(event.type)) {
      if (Number.isSafeInteger(id) && id > 0) cursor(id)
      return { content: reasoningStart + encode(event), terminal: event.type === 'error' }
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
    for (const [outputIndex, item] of finishedItems) {
      if (item.type !== 'reasoning') continue
      const canonical = Array.isArray(final.output) ? final.output[outputIndex] : undefined
      const complete = isObject(canonical) && canonical.type === 'reasoning' && canonical.id === item.id ? { ...item, ...canonical } : item
      additions.push(encode({ type: 'response.output_item.done', output_index: outputIndex,
        item: reasoningWithContent(complete, reasoningRecord(outputIndex, complete.id)) }))
    }
    const terminalReasoning = new Set<number>()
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
          if (item.type === 'reasoning') terminalReasoning.add(outputIndex)
          const complete = item.type === 'reasoning' ? reasoningWithContent(item, reasoningRecord(outputIndex, item.id)) : item
          additions.push(encode({ type: 'response.output_item.done', output_index: outputIndex, item: complete }))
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
    for (const [outputIndex, record] of reasoningByIndex) {
      if (finishedItems.has(outputIndex) || terminalReasoning.has(outputIndex) || !record.id) continue
      additions.push(encode({ type: 'response.output_item.done', output_index: outputIndex,
        item: reasoningWithContent({ type: 'reasoning', id: record.id, status: 'completed' }, record) }))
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
      if (options?.reasoning === 'max' && isObject(payload.reasoning)) {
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
