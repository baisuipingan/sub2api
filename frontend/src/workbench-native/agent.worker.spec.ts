import { createAssistantMessageEventStream, type AssistantMessage } from '@earendil-works/pi-ai'
import { afterEach, expect, it, vi } from 'vitest'
import type { NativeCheckPoint, NativeRunInput, NativeRunJournal, NativeWorkerCommand, NativeWorkerEvent } from './protocol'
import type { NativeProgressCommit } from './workspace'
import { appendRunBoundaries } from './runJournal'

const { openNativeWorkspace, streamNativeResponses } = vi.hoisted(() => ({
  openNativeWorkspace: vi.fn(),
  streamNativeResponses: vi.fn(),
}))
const { cancelModelOperation, createModelFetch, replayCompletedModelOperation } = vi.hoisted(() => ({
  cancelModelOperation: vi.fn(),
  replayCompletedModelOperation: vi.fn(),
  createModelFetch: vi.fn((transport: { save(operation: { id: string; body: string; attempts: number }): Promise<void> }) =>
    async (_url: string, init: RequestInit) => {
      const id = crypto.randomUUID()
      await transport.save({ id, body: String(init.body), attempts: 0 })
      return new Response('data: {}\n\n', { status: 200, headers: { 'content-type': 'text/event-stream' } })
    }),
}))
vi.mock('./workspace', () => ({ openNativeWorkspace }))
vi.mock('./responses', async importOriginal => ({ ...await importOriginal<typeof import('./responses')>(), streamNativeResponses }))
vi.mock('./modelTransport', () => ({ cancelModelOperation, createModelFetch, replayCompletedModelOperation }))

function reply(text: string, stopReason: 'stop' | 'error' = 'stop') {
  const stream = createAssistantMessageEventStream()
  const message: AssistantMessage = {
    role: 'assistant', api: 'openai-responses', provider: 'openai', model: 'test-model',
    content: [{ type: 'text', text }], timestamp: Date.now(), stopReason,
    usage: {
      input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0,
      cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
    },
  }
  if (stopReason === 'error') stream.push({ type: 'error', reason: 'error', error: { ...message, errorMessage: text } })
  else stream.push({ type: 'done', reason: 'stop', message })
  return stream
}

afterEach(() => {
  vi.resetModules()
  vi.resetAllMocks()
  vi.unstubAllGlobals()
  createModelFetch.mockImplementation(transport => async (_url, init) => {
    const id = crypto.randomUUID()
    await transport.save({ id, body: String(init?.body), attempts: 0 })
    const terminal = { type: 'response.completed', response: { id: 'fixture', status: 'completed', output: [] } }
    return new Response(`data: ${JSON.stringify(terminal)}\n\n`, { status: 200, headers: { 'content-type': 'text/event-stream' } })
  })
})

it('saves steering on its original turn and restores that turn if regeneration fails', async () => {
  const worker = new EventTarget()
  let saved: NativeCheckPoint | undefined
  const events: Array<{ event: NativeWorkerEvent; at: NativeCheckPoint | undefined }> = []
  const commitProgress = vi.fn(async ({ checkpoint }: { checkpoint: NativeCheckPoint }) => {
    saved = structuredClone(checkpoint)
  })
  vi.stubGlobal('self', Object.assign(worker, {
    postMessage: (event: NativeWorkerEvent) => events.push({ event, at: saved }),
  }))
  const send = (data: NativeWorkerCommand) => worker.dispatchEvent(new MessageEvent('message', { data }))
  openNativeWorkspace.mockResolvedValue({
    close: vi.fn(),
    withSession: async (_id: string, run: (lease: object) => Promise<void>) => run({
      listFiles: async () => [],
      loadCheckpoint: async () => saved && structuredClone(saved),
      saveCheckpoint: async (checkpoint: NativeCheckPoint) => { saved = structuredClone(checkpoint) },
      listRemoteRequests: async () => [],
      listConversationFiles: async () => [],
      commitProgress,
    }),
  })
  const first = createAssistantMessageEventStream()
  streamNativeResponses
    .mockReturnValueOnce(first)
    .mockReturnValueOnce(reply('已根据补充要求回答'))
    .mockReturnValueOnce(reply('模型暂不可用', 'error'))
  const input: NativeRunInput = {
    sessionId: 'conversation', sessionToken: 'fixture', userId: 1, prompt: '原始问题',
    policy: { model: { id: 'test-model' }, reasoning: '', webSearch: false, office: false, maxModelCalls: 4, maxToolCalls: 4 },
  }
  await import('./agent.worker')
  send({ type: 'run', input })
  await vi.waitFor(() => expect(streamNativeResponses).toHaveBeenCalledTimes(1))
  send({ type: 'steer', id: 'stale', text: '过时输入', expectedTurnId: 'old-turn' })
  send({ type: 'steer', id: 'steering-command', text: '补充要求', expectedTurnId: saved!.runId })
  first.end(await reply('原始回答').result())
  await vi.waitFor(() => expect(events.at(-1)?.event.type).toBe('idle'))

  expect(saved?.turnsByMessage).toEqual({
    0: { runId: saved?.runId, attachments: [], steeringIds: ['steering-command'],
      steeringMessageIndexes: [2], completedAt: expect.any(Number) },
  })
  const ack = events.find(({ event }) => event.type === 'steering-saved')
  expect(events.some(({ event }) => event.type === 'steering-rejected' && event.id === 'stale')).toBe(true)
  expect(ack?.event).toEqual({ type: 'steering-saved', id: 'steering-command' })
  expect(ack?.at?.messages[2]).toMatchObject({ role: 'user', content: '补充要求' })
  expect(commitProgress).toHaveBeenCalledOnce()
  expect(commitProgress).toHaveBeenCalledWith(expect.objectContaining({
    completedTurn: expect.objectContaining({
      promptIndex: 0,
      replay: expect.objectContaining({ messages: expect.arrayContaining([expect.objectContaining({ role: 'user', content: '补充要求' })]) }),
    }),
  }))

  const completed = saved
  events.length = 0
  send({ type: 'run', input: { ...input, replaceRunId: completed?.runId } })
  await vi.waitFor(() => expect(events.at(-1)?.event.type).toBe('idle'))
  expect(streamNativeResponses).toHaveBeenCalledTimes(3)
  expect(events.some(({ event }) => event.type === 'error' && event.message === '模型暂不可用')).toBe(true)
  expect(saved).toEqual(completed)
  expect(commitProgress).toHaveBeenCalledOnce()
})

it.each(['terminal', 'text done', 'deltas', 'no reasoning start', 'redacted replay'] as const)(
  'handles Responses reasoning from %s before writing a file', async source => {
    const actual = await vi.importActual<typeof import('./responses')>('./responses')
    const modelTransport = await vi.importActual<typeof import('./modelTransport')>('./modelTransport')
    createModelFetch.mockImplementation(modelTransport.createModelFetch)
    streamNativeResponses.mockImplementation(actual.streamNativeResponses)
    const worker = new EventTarget()
    const events: NativeWorkerEvent[] = []
    let saved: NativeCheckPoint | undefined
    const version = { id: crypto.randomUUID(), resourceId: crypto.randomUUID(), name: 'snake.html', bytes: 34 }
    const html = '<!doctype html><p>Snake game</p>'
    const file = Object.assign(new File([html], 'snake.html', { type: 'text/html' }), {
      arrayBuffer: async () => new TextEncoder().encode(html).buffer,
    })
    const commitFile = vi.fn(async () => version)
    const commitProgress = vi.fn(async ({ checkpoint }: { checkpoint: NativeCheckPoint }) => { saved = structuredClone(checkpoint) })
    vi.stubGlobal('self', Object.assign(worker, { location: { origin: 'https://workbench.example' },
      postMessage: (event: NativeWorkerEvent) => events.push(event) }))
    openNativeWorkspace.mockResolvedValue({ close: vi.fn(), withSession: async (_id: string, run: (lease: object) => Promise<void>) => run({
      loadCheckpoint: async () => saved && structuredClone(saved),
      saveCheckpoint: async (checkpoint: NativeCheckPoint) => { saved = structuredClone(checkpoint) },
      listFiles: async () => commitFile.mock.calls.length ? [version] : [],
      readFile: async () => file,
      listRemoteRequests: async () => [], listConversationFiles: async () => [], listHiddenFileIds: async () => [],
      getReceipt: async () => undefined, commitFile, commitProgress,
    }) })

    const reasoning = { type: 'reasoning', id: 'rs_workbench', status: 'completed', content: [] }
    const fullReasoning = [{ type: 'reasoning_text', text: 'Private reasoning, complete.' }]
    const call = { type: 'function_call', id: 'fc_workbench', call_id: 'call_workbench', name: 'write_text', status: 'completed',
      arguments: JSON.stringify({ name: 'snake.html', text: html }) }
    const delivery = { ...call, id: 'fc_delivery', call_id: 'call_delivery', name: 'deliver_files',
      arguments: JSON.stringify({ version_ids: [version.id] }) }
    const delta = (text: string) => ({ type: 'response.reasoning_text.delta', output_index: 0, content_index: 0, item_id: reasoning.id, delta: text })
    function sse(events: object[]) {
      return new Response(events.map((event, index) => `id: ${index + 1}\ndata: ${JSON.stringify(event)}\n\n`).join(''),
        { headers: { 'content-type': 'text/event-stream' } })
    }
    const requests: Record<string, unknown>[] = []
    const fetch = vi.fn(async (_url: string, init: RequestInit) => {
      expect(init.method).toBe('POST')
      requests.push(JSON.parse(String(init.body)))
      if (requests.length === 1) return sse([
        { type: 'response.created', response: { id: 'resp_tool' } },
        ...(source === 'no reasoning start' ? [] : [{ type: 'response.output_item.added', output_index: 0,
          item: { ...reasoning, status: 'in_progress' } }]),
        ...(source === 'redacted replay' ? [{ type: 'response.workbench_replay_redacted' }, delta('complete.')]
          : source === 'deltas' ? [delta('Private reasoning, '), delta('complete.')] : [delta('partial')]),
        ...(source === 'text done' ? [{ type: 'response.reasoning_text.done', item_id: reasoning.id, output_index: 0,
          content_index: 0, text: fullReasoning[0]!.text }] : []),
        { type: 'response.output_item.added', output_index: 1, item: { ...call, arguments: '', status: 'in_progress' } },
        { type: 'response.function_call_arguments.delta', output_index: 1, delta: call.arguments },
        { type: 'response.output_item.done', output_index: 0, item: reasoning },
        { type: 'response.output_item.done', output_index: 1, item: call },
        { type: 'response.completed', response: { id: 'resp_tool', status: 'completed', output: [
          source === 'terminal' || source === 'no reasoning start' ? { ...reasoning, content: fullReasoning } : reasoning, call,
        ] } },
      ])
      if (requests.length === 2) return sse([{ type: 'response.completed', response: { id: 'resp_delivery', status: 'completed', output: [delivery] } }])
      return sse([{ type: 'response.completed', response: { id: 'resp_final', status: 'completed', output: [
        { type: 'message', id: 'msg_workbench', role: 'assistant', status: 'completed',
          content: [{ type: 'output_text', text: '文件已创建。', annotations: [] }] },
      ] } }])
    })
    vi.stubGlobal('fetch', fetch)

    await import('./agent.worker')
    const command: NativeWorkerCommand = { type: 'run', input: {
      sessionId: 'conversation', sessionToken: 'fixture', userId: 1, prompt: '生成贪吃蛇游戏',
      policy: { model: { id: 'unified-responses-fixture', supports_tools: true, reasoning_efforts: ['high'] },
        reasoning: 'high', webSearch: false, office: false, maxModelCalls: 4, maxToolCalls: 4 },
    } }
    worker.dispatchEvent(new MessageEvent('message', { data: command }))
    await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))

    expect(JSON.stringify(saved?.messages)).not.toMatch(/Private reasoning|partial|complete\./)
    if (source === 'redacted replay') {
      expect(saved).toMatchObject({ status: 'partial', error: expect.stringContaining('文件已保存在「对话文件」') })
      expect(commitFile).toHaveBeenCalledOnce()
      expect(requests).toHaveLength(1)
      return
    }
    expect(saved).toMatchObject({ status: 'completed', modelCalls: 3, toolCalls: 2 })
    expect(commitFile).toHaveBeenCalledOnce()
    expect(commitFile).toHaveBeenCalledWith(expect.objectContaining({ name: 'snake.html', blob: expect.any(Blob) }))
    expect((requests[1]?.input as Array<{ type: string }>).map(item => item.type).slice(-3)).toEqual([
      'reasoning', 'function_call', 'function_call_output',
    ])
    expect(requests[1]?.input).toEqual(expect.arrayContaining([
      expect.objectContaining({ type: 'reasoning', content: fullReasoning }),
      expect.objectContaining({ type: 'function_call', call_id: call.call_id }),
      expect.objectContaining({ type: 'function_call_output', call_id: call.call_id }),
    ]))
    expect(requests[2]?.input).toEqual(expect.arrayContaining([
      expect.objectContaining({ type: 'function_call_output', call_id: delivery.call_id }),
    ]))
    expect(events.filter(event => event.type === 'phase').map(event => event.phase.kind)).toEqual(expect.arrayContaining([
      'waiting-for-model', 'reasoning', 'preparing-file', 'executing-tools', 'streaming-answer',
    ]))
    expect(commitProgress).toHaveBeenCalledOnce()
    expect(commitProgress).toHaveBeenCalledWith(expect.objectContaining({
      completedTurn: expect.objectContaining({ deliveryVersionIds: [version.id] }),
    }))
  },
)

it.each(['cancelled', 'unconfirmed'] as const)('persists the stop intent before the remote result is %s', async outcome => {
  createModelFetch.mockImplementation(transport => async (_url, init) => {
    const id = crypto.randomUUID()
    await transport.save({ id, body: String(init?.body), attempts: 0 })
    return new Response('data: {}\n\n', { status: 200, headers: { 'content-type': 'text/event-stream' } })
  })
  const worker = new EventTarget()
  const events: NativeWorkerEvent[] = []
  let saved: NativeCheckPoint | undefined
  let journal: NativeRunJournal | undefined
  const commitProgress = vi.fn(async ({ checkpoint, runEvents }: NativeProgressCommit) => {
    saved = structuredClone(checkpoint) as NativeCheckPoint
    if (runEvents) journal = appendRunBoundaries(journal, runEvents.turnId, runEvents.events)
    return journal
  })
  vi.stubGlobal('self', Object.assign(worker, { postMessage: (event: NativeWorkerEvent) => events.push(event) }))
  openNativeWorkspace.mockResolvedValue({ close: vi.fn(), withSession: async (_id: string, run: (lease: object) => Promise<void>) => run({
    listFiles: async () => [], loadCheckpoint: async () => saved && structuredClone(saved),
    loadRunJournal: async () => structuredClone(journal),
    saveCheckpoint: async (checkpoint: NativeCheckPoint) => { saved = structuredClone(checkpoint) },
    listRemoteRequests: async () => [], listConversationFiles: async () => [], commitProgress,
  }) })
  streamNativeResponses.mockImplementation((_model, _context, options, fetcher) => {
    const stream = createAssistantMessageEventStream()
    void fetcher('https://gateway.example/v1/responses', { body: '{"model":"fixture","input":[]}' })
    const aborted = () => {
      void reply('stopped', 'error').result().then(message => stream.end([message]))
    }
    options.signal?.addEventListener('abort', aborted, { once: true })
    return stream
  })
  await import('./agent.worker')
  const input: NativeRunInput = { sessionId: 'cancel-conversation', sessionToken: 'fixture', userId: 1, prompt: '生成文件',
    policy: { model: { id: 'fixture-model' }, reasoning: '', webSearch: false, office: false, maxModelCalls: 4, maxToolCalls: 4 } }
  worker.dispatchEvent(new MessageEvent('message', { data: { type: 'run', input } satisfies NativeWorkerCommand }))
  await vi.waitFor(() => expect(saved?.pending?.id).toBeDefined())
  const operationID = saved!.pending!.id
  let confirmCancel!: (outcome: 'cancelled') => void
  let rejectCancel!: (error: Error) => void
  cancelModelOperation.mockImplementationOnce(() => new Promise((resolve, reject) => {
    expect(saved).toMatchObject({ status: 'interrupted', stopRequested: true, pending: { id: operationID } })
    expect(journal?.events.at(-1)).toMatchObject({ kind: 'stop', state: 'requested', itemId: operationID, turnId: saved?.runId })
    confirmCancel = resolve
    rejectCancel = reject
  }))
  worker.dispatchEvent(new MessageEvent('message', { data: { type: 'stop', expectedTurnId: saved!.runId } satisfies NativeWorkerCommand }))
  await vi.waitFor(() => expect(cancelModelOperation).toHaveBeenCalledWith(operationID, 'fixture', expect.any(Function)))
  expect(events).toContainEqual(expect.objectContaining({ type: 'phase', phase: { kind: 'stopping' } }))
  expect(events.at(-1)?.type).not.toBe('idle')
  if (outcome === 'cancelled') confirmCancel('cancelled')
  else rejectCancel(new Error('remote cancellation timed out'))
  await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))
  if (outcome === 'cancelled') {
    expect(saved).toMatchObject({ status: 'stopped', pending: undefined, stopRequested: undefined, modelOperationIds: [operationID] })
    expect(journal?.events.at(-1)).toMatchObject({ kind: 'turn', state: 'stopped', turnId: saved?.runId })
    expect(commitProgress.mock.calls.filter(([progress]) => progress.completedTurn)).toHaveLength(1)
  } else {
    expect(saved).toMatchObject({ status: 'interrupted', stopRequested: true, pending: { id: operationID }, modelOperationIds: [operationID] })
    expect(commitProgress.mock.calls.filter(([progress]) => progress.completedTurn)).toHaveLength(0)
  }
  const after = journal!.sequence - 1
  worker.dispatchEvent(new MessageEvent('message', { data: { type: 'subscribe', conversationId: input.sessionId, after } satisfies NativeWorkerCommand }))
  expect(events.at(-1)).toMatchObject({ type: 'state', update: { replay: true, sequence: after + 1, events: [{ sequence: after + 1 }] } })
})

it.each([{ status: 'interrupted', stopRequested: true }, { status: 'stopped' }] as const)(
  'reconciles a stopped request after reload without executing its tool calls ($status)', async previous => {
    const worker = new EventTarget()
    const events: NativeWorkerEvent[] = []
    const operationId = crypto.randomUUID()
    const turnId = crypto.randomUUID()
    const policy = { model: { id: 'fixture-model', supports_tools: true }, reasoning: '', webSearch: false,
      office: false, maxModelCalls: 4, maxToolCalls: 4 }
    let saved: NativeCheckPoint = { version: 1, runId: turnId, ...previous, policy, pending: { id: operationId, attempts: 0 },
      modelOperationIds: [operationId], modelCalls: 1, toolCalls: 0, messages: [{ role: 'user', content: '生成文件', timestamp: 1 }],
      turnsByMessage: { 0: { runId: turnId, modelOperationIds: [operationId] } } }
    const commitProgress = vi.fn(async ({ checkpoint }: { checkpoint: NativeCheckPoint }) => { saved = structuredClone(checkpoint) })
    const commitFile = vi.fn()
    vi.stubGlobal('self', Object.assign(worker, { postMessage: (event: NativeWorkerEvent) => events.push(event) }))
    openNativeWorkspace.mockResolvedValue({ close: vi.fn(), withSession: async (_id: string, run: (lease: object) => Promise<void>) => run({
      listFiles: async () => [], loadCheckpoint: async () => structuredClone(saved),
      saveCheckpoint: async (checkpoint: NativeCheckPoint) => { saved = structuredClone(checkpoint) },
      listRemoteRequests: async () => [], listConversationFiles: async () => [], commitProgress, commitFile,
    }) })
    cancelModelOperation.mockResolvedValue('succeeded')
    replayCompletedModelOperation.mockResolvedValue(new Response())
    streamNativeResponses.mockImplementation(() => {
      const stream = createAssistantMessageEventStream()
      void reply('原请求已完成').result().then(message => stream.end({ ...message, stopReason: 'toolUse', content: [
        ...message.content, { type: 'toolCall', id: 'must-not-run', name: 'write_text', arguments: { name: 'stopped.txt', text: 'text' } },
      ] }))
      return stream
    })
    await import('./agent.worker')
    const input = { sessionId: 'reload-conversation', sessionToken: 'fixture', userId: 1, policy }
    worker.dispatchEvent(new MessageEvent('message', { data: { type: 'run', input } satisfies NativeWorkerCommand }))
    await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))
    expect(cancelModelOperation).toHaveBeenCalledWith(operationId, 'fixture', expect.any(Function))
    expect(replayCompletedModelOperation).toHaveBeenCalledWith(operationId, 'fixture', expect.any(Function), expect.any(AbortSignal))
    expect(createModelFetch).not.toHaveBeenCalled()
    expect(commitFile).not.toHaveBeenCalled()
    expect(commitProgress).toHaveBeenCalledOnce()
    expect(saved).toMatchObject({ status: 'stopped', stopRequested: undefined, pending: undefined,
      error: '模型调用已在停止前完成，剩余任务已停止。' })
    expect(saved.messages[1]).toMatchObject({ stopReason: 'stop', content: [{ type: 'text', text: '原请求已完成' }] })
  },
)
