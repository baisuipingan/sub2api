import { createAssistantMessageEventStream, type AssistantMessage, type Model } from '@earendil-works/pi-ai'
import { obj } from '@earendil-works/pi-schema'
import { describe, expect, it, vi } from 'vitest'
import { createReadonlyDelegationTool, type NativeDelegationReceipt } from './readonlyDelegation'

const model: Model<'openai-responses'> = {
  id: 'fixture', name: 'Fixture', api: 'openai-responses', provider: 'openai', baseUrl: 'https://example.test/v1',
  reasoning: false, input: ['text'], contextWindow: 16_000, maxTokens: 512,
  cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
}
const readResult = { content: [{ type: 'text' as const, text: 'Current workspace evidence' }], details: {} }
const tasks = [
  { label: 'First', task: 'Check dates in the first chapter' },
  { label: 'Second', task: 'Check totals in the second chapter' },
]

function answer(content: AssistantMessage['content'], stopReason: AssistantMessage['stopReason'] = 'stop') {
  const stream = createAssistantMessageEventStream()
  const message: AssistantMessage = {
    role: 'assistant', model: model.id, provider: model.provider, api: model.api,
    content, stopReason, timestamp: Date.now(),
    usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0,
      cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
  }
  if (stopReason === 'aborted' || stopReason === 'error') stream.push({ type: 'error', reason: stopReason, error: message })
  else if (stopReason === 'stop' || stopReason === 'toolUse' || stopReason === 'length') stream.push({ type: 'done', reason: stopReason, message })
  return stream
}

function fixture(options: Partial<Parameters<typeof createReadonlyDelegationTool>[0]> = {}) {
  const storage = new Map<string, NativeDelegationReceipt>()
  const read = vi.fn(async () => readResult)
  const write = vi.fn(async () => readResult)
  const getReceipt = vi.fn(async (id: string) => structuredClone(storage.get(id)))
  const saveReceipt = vi.fn(async (id: string, value: NativeDelegationReceipt) => { storage.set(id, structuredClone(value)) })
  const tool = createReadonlyDelegationTool({
    model,
    tools: [
      { name: 'read_text', label: 'Read text', description: 'Read a file.', parameters: obj({}), execute: read },
      { name: 'apply_patch', label: 'Write text', description: 'Edit a file.', parameters: obj({}), execute: write },
    ],
    getReceipt, saveReceipt,
    stream: () => answer([{ type: 'text', text: 'Default result' }]),
    ...options,
  })
  return { tool, storage, read, write, saveReceipt }
}

describe('read-only Pi delegation', () => {
  it('runs isolated Pi transcripts concurrently, using only the allowed tools and stable replay receipts', async () => {
    const starts: Array<{ id: string; task: string }> = []
    let release!: () => void
    const started = new Promise<void>(resolve => { release = resolve })
    const stream = vi.fn<Parameters<typeof createReadonlyDelegationTool>[0]['stream']>(async (id, step, _model, context, options) => {
      expect(context.messages[0]).toMatchObject({ role: 'system', toolsAdded: [expect.objectContaining({ name: 'read_text' })] })
      expect(options?.maxTokens).toBe(512)
      if (step === 2) {
        const read = context.messages.find(message => message.role === 'toolResult')
        expect(read).toMatchObject({ content: readResult.content, toolName: 'read_text' })
        return answer([{ type: 'text', text: 'Dates verified' }])
      }
      expect(context.messages).toHaveLength(2)
      const task = context.messages[1]
      expect(task?.role).toBe('user')
      if (task?.role !== 'user') throw new Error('Missing child assignment')
      starts.push({ id, task: String(task.content) })
      if (starts.length === 2) release()
      await started
      return task.content === tasks[0]!.task
        ? answer([{ type: 'toolCall', id: 'only-read', name: 'read_text', arguments: {} }], 'toolUse')
        : answer([{ type: 'text', text: 'Totals verified' }])
    })
    const { tool, read, write, storage } = fixture({ stream })
    const progress = vi.fn()
    const result = await tool.execute('delegation', { tasks }, undefined, progress)
    expect(starts).toEqual([
      { id: expect.any(String), task: tasks[0]!.task },
      { id: expect.any(String), task: tasks[1]!.task },
    ])
    expect(starts[0]?.id).not.toBe(starts[1]?.id)
    expect(read).toHaveBeenCalledOnce()
    expect(write).not.toHaveBeenCalled()
    expect(result.details.child_runs).toMatchObject([
      { label: 'First', status: 'completed', model_calls: 2, tool_calls: 1 },
      { label: 'Second', status: 'completed', model_calls: 1, tool_calls: 0 },
    ])
    expect(result.content[0]).toMatchObject({ text: expect.stringContaining('Totals verified') })
    expect(JSON.stringify(progress.mock.calls)).not.toMatch(/Dates verified|Totals verified|first chapter|second chapter/)
    expect(storage.get('delegation')?.runs.map(run => run.id)).toEqual(starts.map(run => run.id))
    expect(await tool.execute('delegation', { tasks })).toEqual(result)
    expect(stream).toHaveBeenCalledTimes(3)
  })

  it('blocks tools when the parent budget is exhausted and settles a previously running receipt without another request', async () => {
    const stream = vi.fn(() => answer([{ type: 'toolCall', id: 'read', name: 'read_text', arguments: {} }], 'toolUse'))
    const { tool, storage, read } = fixture({ stream, beforeChildTool: () => false })
    const result = await tool.execute('limited', { tasks: tasks.slice(0, 1) })
    expect(result.isError).toBe(true)
    expect(result.details.child_runs).toMatchObject([{ status: 'failed', error: 'turn-tool-limit', model_calls: 1, tool_calls: 0 }])
    expect(read).not.toHaveBeenCalled()

    storage.set('recovered', { version: 1, runs: [
      { id: 'original-child', label: 'First', status: 'running', model_calls: 1, tool_calls: 0 },
    ] })
    const restored = await tool.execute('recovered', { tasks: tasks.slice(0, 1) })
    expect(restored.details.child_runs).toMatchObject([
      { id: 'original-child', status: 'interrupted', error: 'interrupted', model_calls: 1 },
    ])
    expect(storage.get('recovered')?.runs[0]?.status).toBe('interrupted')
    expect(stream).toHaveBeenCalledOnce()
  })

  it('waits for the host to settle stopped children before returning a cancelled result', async () => {
    const controller = new AbortController()
    let permitSettlement!: () => void
    const settlement = new Promise<void>(resolve => { permitSettlement = resolve })
    const settleChild = vi.fn(() => settlement)
    const stream = vi.fn<Parameters<typeof createReadonlyDelegationTool>[0]['stream']>(
      (_id, _step, _model, _context, options) => new Promise(resolve => {
        options?.signal?.addEventListener('abort', () => resolve(answer([], 'aborted')), { once: true })
      }),
    )
    const { tool } = fixture({ stream, settleChild })
    const resultObserver = vi.fn()
    const pending = tool.execute('cancel', { tasks }, controller.signal).then(result => { resultObserver(result); return result })
    await vi.waitFor(() => expect(stream).toHaveBeenCalledTimes(2))
    controller.abort()
    await vi.waitFor(() => expect(settleChild).toHaveBeenCalledTimes(2))
    expect(resultObserver).not.toHaveBeenCalled()
    permitSettlement()
    const result = await pending
    expect(result.details.child_runs.map(run => run.status)).toEqual(['cancelled', 'cancelled'])
    expect(result.isError).toBe(true)
  })

  it('cancels a selected child while a sibling finishes and retains both receipts', async () => {
    const parent = new AbortController()
    const stops = new Map<string, () => void>()
    let completeSibling!: () => void
    const sibling = new Promise<void>(resolve => { completeSibling = resolve })
    const settleChild = vi.fn(async () => {})
    const stream = vi.fn<Parameters<typeof createReadonlyDelegationTool>[0]['stream']>(
      (_id, _step, _model, context, options) => {
        const user = context.messages.at(-1)
        if (user?.role === 'user' && user.content === tasks[1]!.task) {
          return sibling.then(() => answer([{ type: 'text', text: 'Sibling completed independently' }]))
        }
        return new Promise(resolve => {
          options?.signal?.addEventListener('abort', () => resolve(answer([], 'aborted')), { once: true })
        })
      },
    )
    const { tool, storage } = fixture({ stream, settleChild,
      registerCancellation(id, cancel) {
        stops.set(id, cancel)
        return () => { stops.delete(id) }
      },
    })
    const progress = vi.fn()
    const pending = tool.execute('cancel-one', { tasks }, parent.signal, progress)
    await vi.waitFor(() => expect(stream).toHaveBeenCalledTimes(2))
    const original = storage.get('cancel-one')!.runs
    stops.get(original[0]!.id)!()
    await vi.waitFor(() => expect(settleChild).toHaveBeenCalledTimes(1))
    expect(parent.signal.aborted).toBe(false)
    expect(progress.mock.calls.some(([item]) => item.details.child_runs[0]?.status === 'stopping' &&
      item.details.child_runs[1]?.status === 'running')).toBe(true)
    completeSibling()
    const result = await pending
    expect(result.details.child_runs.map(run => run.status)).toEqual(['cancelled', 'completed'])
    expect(result.content[0]?.text).toContain('Sibling completed independently')
    expect(stops.size).toBe(0)
    expect(await tool.execute('cancel-one', { tasks }, parent.signal)).toEqual(result)
    expect(stream).toHaveBeenCalledTimes(2)
  })
})
