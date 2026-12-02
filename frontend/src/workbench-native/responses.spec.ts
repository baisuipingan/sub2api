import { describe, expect, it } from 'vitest'
import { normalizeResponsesStream } from './responses'

const reasoning = { type: 'reasoning', id: 'rs_live', status: 'completed' }
const blankReasoning = { type: 'reasoning', id: 'rs_other', status: 'completed' }
const quoted = (text: string) => [{ type: 'reasoning_text', text }]
const added = (item = reasoning, index = 0) => ({ type: 'response.output_item.added', output_index: index, item })
const done = (item = reasoning, index = 0) => ({ type: 'response.output_item.done', output_index: index, item })
const redact = (source: string, index = 0) => ({ type: 'response.workbench_replay_redacted', source_type: source, output_index: index })
const delta = (text: string) => ({ type: 'response.reasoning_text.delta', output_index: 0, item_id: reasoning.id, content_index: 0, delta: text })
const terminal = (...output: object[]) => ({ type: 'response.completed', response: { status: 'completed', output } })

async function reasoningItems(events: object[], eventIds?: number[]) {
  const frames = events.map((event, index) => `id: ${eventIds?.[index] ?? index + 1}\ndata: ${JSON.stringify(event)}\n\n`)
  const response = new Response(frames.join(''), { headers: { 'content-type': 'text/event-stream' } })
  const normalized = await normalizeResponsesStream(response).text()
  return normalized.split('\n\n').flatMap(frame => {
    const data = /^data: (.+)$/.exec(frame)?.[1]
    if (!data) return []
    const event = JSON.parse(data)
    return event.type === 'response.output_item.done' && event.item?.type === 'reasoning' ? [event.item] : []
  })
}

describe('Responses reasoning continuation', () => {
  it('keeps a long, contiguous live delta sequence when only the terminal replay is redacted', async () => {
    const tokens = Array.from({ length: 9093 }, (_, index) => `${index} `)
    const items = await reasoningItems([
      added(), ...tokens.map(delta), redact('response.reasoning_text.done'), redact('response.content_part.done'), done(),
      terminal({ ...reasoning, workbench_replay_redacted: true }),
    ])
    expect(items).toEqual([{ ...reasoning, content: quoted(tokens.join('')) }])
  })

  it('isolates a missing raw delta and a removed summary to their respective output items', async () => {
    const items = await reasoningItems([
      added(), delta('complete live text'), done(), added(blankReasoning, 1),
      redact('response.reasoning_text.delta', 1), redact('response.reasoning_summary_text.delta', 2),
      done(blankReasoning, 1), terminal(reasoning, blankReasoning, { ...blankReasoning, id: 'rs_summary' }),
    ])
    expect(items).toEqual([
      { ...reasoning, content: quoted('complete live text') },
      { ...blankReasoning, workbench_replay_redacted: true },
      { ...blankReasoning, id: 'rs_summary' },
    ])
  })

  it('joins events that have only item_id before the reasoning item obtains its output index', async () => {
    const items = await reasoningItems([
      { type: 'response.reasoning_text.delta', item_id: reasoning.id, delta: 'first ' },
      added(), { type: 'response.reasoning_text.delta', item_id: reasoning.id, delta: 'second' },
      { type: 'response.output_item.done', item: reasoning }, terminal(reasoning),
    ])
    expect(items).toEqual([{ ...reasoning, content: quoted('first second') }])
  })

  it('uses an authoritative completed content part after a missing delta', async () => {
    const items = await reasoningItems([
      added(), delta('prefix'), redact('response.reasoning_text.delta'),
      { type: 'response.content_part.done', item_id: reasoning.id, content_index: 0,
        part: { type: 'reasoning_text', text: 'prefix and suffix' } },
      done(), terminal({ ...reasoning, workbench_replay_redacted: true }),
    ])
    expect(items).toEqual([{ ...reasoning, content: quoted('prefix and suffix') }])
  })

  it('keeps incomplete plaintext blocked when a same-item delta or cursor was lost', async () => {
    const events = [added(), delta('prefix'), delta('suffix'), done(), terminal(reasoning)]
    const missedCursor = await reasoningItems(events, [1, 2, 4, 5, 6])
    const missedDelta = await reasoningItems([added(), redact('response.reasoning_text.delta'), delta('suffix'), done(), terminal(reasoning)])
    expect(missedCursor).toEqual([{ ...reasoning, workbench_replay_redacted: true }])
    expect(missedDelta).toEqual(missedCursor)
  })

  it('marks a replayed raw done event missing if no plaintext survived', async () => {
    const items = await reasoningItems([added(), redact('response.reasoning_text.done'), done(), terminal(reasoning)])
    expect(items).toEqual([{ ...reasoning, workbench_replay_redacted: true }])
  })

  it('does not taint a completed reasoning item when a subsequent output has a cursor gap', async () => {
    const items = await reasoningItems([added(), delta('all reasoning'), done(), terminal(reasoning)], [1, 2, 3, 5])
    expect(items).toEqual([{ ...reasoning, content: quoted('all reasoning') }])
  })
})
