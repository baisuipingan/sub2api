import { createAssistantMessageEventStream, type AssistantMessage } from '@earendil-works/pi-ai'
import { afterEach, expect, it, vi } from 'vitest'
import type { NativeCheckPoint, NativeRunInput, NativeRunJournal, NativeWorkerCommand, NativeWorkerEvent } from './protocol'
import type { NativeProgressCommit } from './workspace'
import { projectCheckpoint } from './presentation'
import { appendRunBoundaries } from './runJournal'
import { startNativeGoalTurn, updateNativeGoal } from './workspace/goal'
import { listBuiltinExtensions } from './extensions/catalog'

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

it('runs an explicit goal in the current Pi session and consumes its command once', async () => {
  const worker = new EventTarget()
  const events: NativeWorkerEvent[] = []
  const history: NativeCheckPoint['messages'] = [{ role: 'user', content: '此前的工作记录', timestamp: 1 }]
  const policy = { model: { id: 'fixture-model' }, reasoning: '', webSearch: false, office: false, maxModelCalls: 4, maxToolCalls: 4 }
  let saved: NativeCheckPoint = { version: 1, runId: 'previous', status: 'completed', messages: history, policy, modelCalls: 1, toolCalls: 0 }
  let goal = updateNativeGoal(undefined, { kind: 'set', objective: '修改统计表', acceptance: '汇总与模板一致' })
  goal = updateNativeGoal(goal, { kind: 'pause', current: goal })
  const ref = { id: goal.id, revision: goal.revision }
  let journal: NativeRunJournal | undefined
  vi.stubGlobal('self', Object.assign(worker, { postMessage: (event: NativeWorkerEvent) => events.push(event) }))
  const commitProgress = vi.fn(async ({ checkpoint, goalTurn, runEvents }: NativeProgressCommit) => {
    if (goalTurn) goal = startNativeGoalTurn(goal, goalTurn.current, goalTurn.runId, goalTurn.commandId)
    saved = structuredClone(checkpoint) as NativeCheckPoint
    if (runEvents) journal = appendRunBoundaries(journal, runEvents.turnId, runEvents.events)
    return journal
  })
  openNativeWorkspace.mockResolvedValue({ close: vi.fn(), withSession: async (_id: string, run: (lease: object) => Promise<void>) => run({
    listFiles: async () => [], loadCheckpoint: async () => structuredClone(saved), loadGoal: async () => structuredClone(goal),
    loadRunJournal: async () => structuredClone(journal), listRemoteRequests: async () => [], listConversationFiles: async () => [], commitProgress,
    saveCheckpoint: async (checkpoint: NativeCheckPoint) => { saved = structuredClone(checkpoint) },
  }) })
  streamNativeResponses.mockImplementation(() => reply('已核对模板。'))
  await import('./agent.worker')
  const input: NativeRunInput = { sessionId: 'conversation', sessionToken: 'fixture', userId: 1, policy, goal: ref, commandId: 'goal-turn' }
  const send = (command: NativeWorkerCommand) => worker.dispatchEvent(new MessageEvent('message', { data: command }))
  send({ type: 'run', input })
  await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))
  expect(saved).toMatchObject({ runId: 'goal-turn', status: 'completed' })
  expect(saved.messages[0]).toEqual(history[0])
  expect(saved.messages[1]).toMatchObject({ role: 'user', content: [
    { type: 'text', text: expect.stringMatching(/修改统计表[\s\S]*汇总与模板一致/) },
  ] })
  expect(goal).toMatchObject({ lastRunId: 'goal-turn', lastCommandId: 'goal-turn', status: 'active', revision: ref.revision + 1 })
  expect(commitProgress.mock.calls.filter(([progress]) => progress.goalTurn)).toHaveLength(1)
  expect(streamNativeResponses).toHaveBeenCalledOnce()

  events.length = 0
  send({ type: 'run', input })
  await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))
  expect(events).toContainEqual(expect.objectContaining({ type: 'state', checkpoint: expect.objectContaining({ runId: 'goal-turn' }) }))
  expect(streamNativeResponses).toHaveBeenCalledOnce()

  saved.status = 'interrupted'
  saved.messages = saved.messages.filter(message => message.role !== 'assistant')
  goal = updateNativeGoal(goal, { kind: 'pause', current: goal })
  events.length = 0
  send({ type: 'run', input: { ...input, goal: { id: goal.id, revision: goal.revision }, commandId: 'recover-goal' } })
  await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))
  expect(goal).toMatchObject({ lastRunId: 'goal-turn', lastCommandId: 'recover-goal', status: 'active' })
  expect(saved.messages.filter(message => message.role === 'user')).toHaveLength(2)
  expect(streamNativeResponses).toHaveBeenCalledTimes(2)
  events.length = 0
  send({ type: 'run', input: { ...input, goal: { id: goal.id, revision: goal.revision - 1 }, commandId: 'recover-goal' } })
  await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))
  expect(streamNativeResponses).toHaveBeenCalledTimes(2)
})

it('ends without another model step after three failed file-read batches, counting again after success', async () => {
  const worker = new EventTarget()
  const events: NativeWorkerEvent[] = []
  let saved: NativeCheckPoint | undefined
  vi.stubGlobal('self', Object.assign(worker, { postMessage: (event: NativeWorkerEvent) => events.push(event) }))
  openNativeWorkspace.mockResolvedValue({ close: vi.fn(), withSession: async (_id: string, run: (lease: object) => Promise<void>) => run({
    listFiles: async () => [], listHiddenFileIds: async () => [], listConversationFiles: async () => [], listRemoteRequests: async () => [],
    loadCheckpoint: async () => undefined,
    saveCheckpoint: async (checkpoint: NativeCheckPoint) => { saved = structuredClone(checkpoint) },
  }) })

  let step = 0
  streamNativeResponses.mockImplementation(() => {
    const id = String(++step)
    if (step > 6) return reply('不应该再执行模型调用')
    const stream = createAssistantMessageEventStream()
    void reply('已检查部分内容。').result().then(message => stream.end({ ...message, stopReason: 'toolUse', content: [
      ...message.content,
      step === 3 ? { type: 'toolCall', id, name: 'list_workspace_files', arguments: {} }
        : { type: 'toolCall', id, name: 'read_text', arguments: { version_id: `missing-${id}` } },
    ] }))
    return stream
  })
  await import('./agent.worker')
  worker.dispatchEvent(new MessageEvent<NativeWorkerCommand>('message', { data: { type: 'run', input: {
    sessionId: 'conversation', sessionToken: 'fixture', userId: 1, prompt: '列出项目文件', localOnly: true,
    policy: { model: { id: 'fixture', supports_tools: true }, reasoning: '', webSearch: false, office: false, maxModelCalls: 24, maxToolCalls: 64 },
  } } }))
  await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))
  expect(streamNativeResponses).toHaveBeenCalledTimes(6)
  expect(saved).toMatchObject({ status: 'partial', error: expect.stringContaining('连续三次未能读取工作区文件') })
  expect(saved?.messages.filter(message => message.role === 'toolResult').map(message => message.isError)).toEqual([true, true, false, true, true, true])
  expect(saved?.messages).toContainEqual(expect.objectContaining({ role: 'assistant', content: expect.arrayContaining([
    expect.objectContaining({ type: 'text', text: '已检查部分内容。' }),
  ]) }))
})

it('explains why a turn stopped early when the tool-call budget is used up', async () => {
  const worker = new EventTarget()
  const events: NativeWorkerEvent[] = []
  let saved: NativeCheckPoint | undefined
  vi.stubGlobal('self', Object.assign(worker, { postMessage: (event: NativeWorkerEvent) => events.push(event) }))
  openNativeWorkspace.mockResolvedValue({ close: vi.fn(), withSession: async (_id: string, run: (lease: object) => Promise<void>) => run({
    listFiles: async () => [], listHiddenFileIds: async () => [], listConversationFiles: async () => [], listRemoteRequests: async () => [],
    loadCheckpoint: async () => undefined,
    saveCheckpoint: async (checkpoint: NativeCheckPoint) => { saved = structuredClone(checkpoint) },
  }) })

  let step = 0
  streamNativeResponses.mockImplementation(() => {
    const id = String(++step)
    const stream = createAssistantMessageEventStream()
    void reply('继续查看。').result().then(message => stream.end({ ...message, stopReason: 'toolUse', content: [
      ...message.content, { type: 'toolCall', id, name: 'list_workspace_files', arguments: {} },
    ] }))
    return stream
  })
  await import('./agent.worker')
  worker.dispatchEvent(new MessageEvent<NativeWorkerCommand>('message', { data: { type: 'run', input: {
    sessionId: 'conversation', sessionToken: 'fixture', userId: 1, prompt: '列出项目文件', localOnly: true,
    policy: { model: { id: 'fixture', supports_tools: true }, reasoning: '', webSearch: false, office: false, maxModelCalls: 24, maxToolCalls: 2 },
  } } }))
  await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))
  // 界面此前只会显示笼统的“保留了已完成的内容”，现在必须写明是工具调用额度用完
  expect(saved).toMatchObject({ status: 'partial', error: expect.stringContaining('2 次工具调用额度') })
})

it('does not enforce fixed model/tool count limits when unlimitedRunLimits is enabled (Codex mode)', async () => {
  const worker = new EventTarget()
  const events: NativeWorkerEvent[] = []
  let saved: NativeCheckPoint | undefined
  vi.stubGlobal('self', Object.assign(worker, { postMessage: (event: NativeWorkerEvent) => events.push(event) }))
  openNativeWorkspace.mockResolvedValue({ close: vi.fn(), withSession: async (_id: string, run: (lease: object) => Promise<void>) => run({
    listFiles: async () => [], listHiddenFileIds: async () => [], listConversationFiles: async () => [], listRemoteRequests: async () => [],
    loadCheckpoint: async () => undefined,
    saveCheckpoint: async (checkpoint: NativeCheckPoint) => { saved = structuredClone(checkpoint) },
  }) })

  let step = 0
  streamNativeResponses.mockImplementation(() => {
    step++
    const stream = createAssistantMessageEventStream()
    if (step <= 3) {
      void reply(`第 ${step} 步`).result().then(message => stream.end({ ...message, stopReason: 'toolUse', content: [
        ...message.content, { type: 'toolCall', id: `c-${step}`, name: 'list_workspace_files', arguments: {} },
      ] }))
    } else {
      void reply('全部步骤完成。').result().then(message => stream.end({ ...message, stopReason: 'stop' }))
    }
    return stream
  })
  await import('./agent.worker')
  worker.dispatchEvent(new MessageEvent<NativeWorkerCommand>('message', { data: { type: 'run', input: {
    sessionId: 'conversation', sessionToken: 'fixture', userId: 1, prompt: '持续推进任务', localOnly: true,
    policy: { model: { id: 'fixture', supports_tools: true }, reasoning: '', webSearch: false, office: false,
      unlimitedRunLimits: true, maxModelCalls: 1, maxToolCalls: 1 },
  } } }))
  await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))
  expect(streamNativeResponses).toHaveBeenCalledTimes(4)
  expect(saved).toMatchObject({ status: 'completed', toolCalls: 3 })
})

it.each(['repeated', 'four-failed', 'reset-by-success'] as const)('enforces generic tool-loop guard correctly (%s)', async mode => {
  const worker = new EventTarget()
  const events: NativeWorkerEvent[] = []
  let saved: NativeCheckPoint | undefined
  vi.stubGlobal('self', Object.assign(worker, { postMessage: (event: NativeWorkerEvent) => events.push(event) }))
  openNativeWorkspace.mockResolvedValue({ close: vi.fn(), withSession: async (_id: string, run: (lease: object) => Promise<void>) => run({
    listFiles: async () => [], listHiddenFileIds: async () => [], listConversationFiles: async () => [], listRemoteRequests: async () => [],
    loadCheckpoint: async () => undefined,
    saveCheckpoint: async (checkpoint: NativeCheckPoint) => { saved = structuredClone(checkpoint) },
  }) })

  let step = 0
  streamNativeResponses.mockImplementation(() => {
    step++
    const stream = createAssistantMessageEventStream()
    const badCall = (arg: string) => ({ type: 'toolCall' as const, id: `bad-${step}`, name: 'apply_patch', arguments: { patch: arg, version_ids: [] } })
    const okCall = { type: 'toolCall' as const, id: `ok-${step}`, name: 'list_workspace_files', arguments: {} }
    if (mode === 'repeated') {
      void reply('尝试补丁').result().then(message => stream.end({ ...message, stopReason: 'toolUse', content: [badCall('same-payload')] }))
    } else if (mode === 'four-failed') {
      void reply('换参数重试').result().then(message => stream.end({ ...message, stopReason: 'toolUse', content: [badCall(`diff-${step}`)] }))
    } else {
      // 两批失败 -> 一批夹杂成功 -> 再两批失败 -> 正常回答：不触发熔断
      if (step <= 2 || step === 4 || step === 5) {
        void reply('重试').result().then(message => stream.end({ ...message, stopReason: 'toolUse', content: [badCall(`mix-${step}`)] }))
      } else if (step === 3) {
        void reply('核对文件').result().then(message => stream.end({ ...message, stopReason: 'toolUse', content: [okCall, badCall('mix-3')] }))
      } else {
        void reply('调研结束。').result().then(message => stream.end({ ...message, stopReason: 'stop' }))
      }
    }
    return stream
  })
  await import('./agent.worker')
  worker.dispatchEvent(new MessageEvent<NativeWorkerCommand>('message', { data: { type: 'run', input: {
    sessionId: 'conversation', sessionToken: 'fixture', userId: 1, prompt: '执行任务', localOnly: true,
    policy: { model: { id: 'fixture', supports_tools: true }, reasoning: '', webSearch: false, office: false,
      unlimitedRunLimits: true, maxModelCalls: 10, maxToolCalls: 20 },
  } } }))
  await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))
  if (mode === 'repeated') {
    expect(streamNativeResponses).toHaveBeenCalledTimes(3)
    expect(saved).toMatchObject({ status: 'partial', error: expect.stringContaining('连续重复执行相同且失败的工具调用') })
  } else if (mode === 'four-failed') {
    expect(streamNativeResponses).toHaveBeenCalledTimes(4)
    expect(saved).toMatchObject({ status: 'partial', error: expect.stringContaining('连续多批工具调用均未成功') })
  } else {
    expect(streamNativeResponses).toHaveBeenCalledTimes(6)
    expect(saved).toMatchObject({ status: 'completed' })
  }
})

it.each(['unconfirmed', 'denied', 'stopped'] as const)('does not resend a %s MCP call after reloading', async mode => {
  const worker = new EventTarget()
  const events: NativeWorkerEvent[] = []
  const receipts = new Map<string, unknown>()
  const sessionId = 'mcp-conversation'
  const userId = 1
  const turnId = 'original-turn'
  const itemId = 'original-tool-call'
  const endpoint = 'https://tools.example.com/mcp'
  const remote = { name: 'create_note', inputSchema: { type: 'object', properties: { note: { type: 'string' } }, required: ['note'] } }
  const plugin = listBuiltinExtensions().find(item => item.id === 'builtin-readonly-mcp')!
  const scope = { userId, sessionId, revision: 'binding' }
  const policy = { model: { id: 'fixture', supports_tools: true }, reasoning: '', webSearch: false, office: false, maxModelCalls: 4, maxToolCalls: 4 }
  let stored: NativeCheckPoint = {
    version: 1, runId: turnId, status: 'interrupted', policy, modelCalls: 1, toolCalls: 0,
    turnsByMessage: { 0: { runId: turnId } },
    extensions: { userId, sessionId, plugins: [{ plugin, grant: { ...scope, kind: 'plugin', id: plugin.id } }],
      connector: { name: 'Notes', endpoint, tools: [remote], resources: [], grant: { ...scope, kind: 'connector', id: 'connected' } } },
    messages: [{ role: 'user', timestamp: 1, content: '写一条项目备注' }, {
      role: 'assistant', timestamp: 2, api: 'openai-responses', provider: 'openai', model: 'fixture', stopReason: 'toolUse',
      usage: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0,
        cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } },
      content: [{ type: 'toolCall', id: itemId, name: 'mcp_call_1', arguments: { note: 'approved' } }],
    }],
  }
  const commitProgress = async ({ checkpoint }: NativeProgressCommit) => { stored = structuredClone(checkpoint) as NativeCheckPoint }
  openNativeWorkspace.mockResolvedValue({ close: vi.fn(), withSession: async (_id: string, run: (lease: object) => Promise<void>) => run({
    listFiles: async () => [], listRemoteRequests: async () => [], listConversationFiles: async () => [], listHiddenFileIds: async () => [],
    loadCheckpoint: async () => structuredClone(stored), loadRunJournal: async () => undefined,
    saveCheckpoint: async (checkpoint: NativeCheckPoint) => { stored = structuredClone(checkpoint) },
    saveReceipt: async (id: string, receipt: unknown) => { receipts.set(id, structuredClone(receipt)) },
    getReceipt: async (id: string) => receipts.get(id), commitProgress,
  }) })
  const send = (target: EventTarget, data: NativeWorkerCommand) => target.dispatchEvent(new MessageEvent('message', { data }))
  const dispatched = vi.fn((event: NativeWorkerEvent) => events.push(event))
  vi.stubGlobal('self', Object.assign(worker, { postMessage: (event: NativeWorkerEvent) => {
    events.push(event)
    if (event.type === 'extension-request' && !event.call) send(worker, { type: 'extension-result', id: event.id, allowed: true })
    if (event.type === 'extension-request' && event.call) {
      expect(receipts.get(`${turnId}:mcp:${itemId}`)).toMatchObject({ result: { status: 'uncertain' } })
      dispatched(event)
    }
  } }))
  streamNativeResponses.mockImplementation(() => reply('已保留本轮结果。'))
  await import('./agent.worker')
  const input = { userId, sessionId, sessionToken: 'fixture', policy, localOnly: true as const }
  send(worker, { type: 'run', input })
  await vi.waitFor(() => expect(events).toContainEqual(expect.objectContaining({ type: 'approval', approval: {
    turnId, itemId, connector: { endpoint, name: 'create_note', arguments: '{"note":"approved"}' },
  } })))
  expect(dispatched).not.toHaveBeenCalled()
  const allowed = mode !== 'denied'
  send(worker, { type: 'approval-decision', turnId, itemId, allowed })
  if (allowed) {
    await vi.waitFor(() => expect(dispatched).toHaveBeenCalledOnce())
  } else {
    await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))
    expect(receipts.get(`${turnId}:mcp:${itemId}`)).toMatchObject({ result: { status: 'failed' }, error: expect.stringContaining('拒绝') })
    expect(dispatched).not.toHaveBeenCalled()
    stored.status = 'interrupted'
    stored.privateOutputUnavailable = undefined
    stored.messages = stored.messages.filter(message => message.role === 'user' ||
      message.role === 'assistant' && message.content.some(part => part.type === 'toolCall'))
  }

  const restarted = new EventTarget()
  const replayed: NativeWorkerEvent[] = []
  vi.resetModules()
  vi.stubGlobal('self', Object.assign(restarted, { postMessage: (event: NativeWorkerEvent) => replayed.push(event) }))
  await import('./agent.worker')
  send(restarted, { type: 'run', input: mode === 'stopped' ? { ...input, stopTurnId: turnId } : input })
  await vi.waitFor(() => expect(replayed.at(-1)?.type).toBe('idle'))
  expect(replayed.filter(event => event.type === 'approval' || event.type === 'extension-request' || event.type === 'error')).toEqual([])
  if (allowed) {
    expect(stored).toMatchObject({ status: mode === 'stopped' ? 'stopped' : 'partial', error: expect.stringContaining('效果待确认') })
    expect(streamNativeResponses).not.toHaveBeenCalled()
  } else {
    expect(stored.messages).toContainEqual(expect.objectContaining({ role: 'toolResult', isError: true }))
    expect(streamNativeResponses).toHaveBeenCalledTimes(2)
  }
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

it('persists a skill on the requesting turn only, including repeated loads', async () => {
  const worker = new EventTarget()
  const events: NativeWorkerEvent[] = []
  const send = (data: NativeWorkerCommand) => worker.dispatchEvent(new MessageEvent('message', { data }))
  vi.stubGlobal('self', Object.assign(worker, { postMessage(event: NativeWorkerEvent) {
    events.push(event)
    if (event.type === 'extension-request') send({ type: 'extension-result', id: event.id, allowed: true })
  } }))
  let saved: NativeCheckPoint | undefined
  const persist = async (checkpoint: NativeCheckPoint) => { saved = structuredClone(checkpoint) }
  openNativeWorkspace.mockResolvedValue({ close: vi.fn(), withSession: async (_id: string, run: (lease: object) => Promise<void>) => run({
    listFiles: async () => [], loadCheckpoint: async () => saved && structuredClone(saved), saveCheckpoint: persist,
    listRemoteRequests: async () => [], listConversationFiles: async () => [],
    commitProgress: ({ checkpoint }: NativeProgressCommit) => persist(checkpoint as NativeCheckPoint),
  }) })
  const userId = 1
  const sessionId = 'conversation'
  const packageId = 'writing-pack'
  const input: NativeRunInput = { userId, sessionId, sessionToken: 'fixture', prompt: '你好',
    policy: { model: { id: 'test-model', supports_tools: true }, reasoning: '', webSearch: false, office: false, maxModelCalls: 4, maxToolCalls: 4 },
    extensions: { userId, sessionId, plugins: [], skills: [{ packageId, version: 1,
      skills: [{ name: 'short-note', description: 'Write a note', instructions: 'Private note procedure.', files: {} }],
      grant: { userId, sessionId, kind: 'skill', id: packageId, revision: 'fixture' },
    }] } }
  const firstWithSkill = createAssistantMessageEventStream()
  streamNativeResponses.mockReturnValueOnce(reply('你好')).mockReturnValueOnce(firstWithSkill).mockReturnValueOnce(reply('已补充'))
  await import('./agent.worker')

  send({ type: 'run', input })
  await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))
  expect(projectCheckpoint(saved!).turns[0]?.loadedSkills).toBeUndefined()

  events.length = 0
  send({ type: 'run', input: { ...input, prompt: '使用 $short-note' } })
  await vi.waitFor(() => expect(streamNativeResponses).toHaveBeenCalledTimes(2))
  send({ type: 'steer', id: 'steering-command', text: '加上小标题', expectedTurnId: saved!.runId })
  firstWithSkill.end(await reply('已写好').result())
  await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))

  expect(streamNativeResponses).toHaveBeenCalledTimes(3)
  const restored = projectCheckpoint(structuredClone(saved!))
  expect(restored.turns.map(turn => turn.loadedSkills)).toEqual([undefined, [{ name: 'short-note', pluginId: 'writing-pack' }]])
  expect(JSON.stringify(saved)).not.toContain('Private note procedure.')
})

it.each(['terminal', 'text done', 'deltas', 'no reasoning start', 'redacted replay', 'local mode'] as const)(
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
    let journal: NativeRunJournal | undefined
    const commitProgress = vi.fn(async ({ checkpoint, runEvents }: NativeProgressCommit) => {
      saved = structuredClone(checkpoint) as NativeCheckPoint
      if (runEvents) journal = appendRunBoundaries(journal, runEvents.turnId, runEvents.events)
      return journal
    })
    vi.stubGlobal('self', Object.assign(worker, { location: { origin: 'https://workbench.example' },
      postMessage: (event: NativeWorkerEvent) => events.push(event) }))
    openNativeWorkspace.mockResolvedValue({ close: vi.fn(), withSession: async (_id: string, run: (lease: object) => Promise<void>) => run({
      loadCheckpoint: async () => saved && structuredClone(saved),
      ...(source === 'local mode' ? { loadRunJournal: async () => structuredClone(journal) } : {}),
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
          source === 'terminal' || source === 'no reasoning start' || source === 'local mode'
            ? { ...reasoning, content: fullReasoning } : reasoning, call,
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
      ...(source === 'local mode' ? { localOnly: true } : {}),
      policy: { model: { id: 'unified-responses-fixture', supports_tools: true, reasoning_efforts: ['high'] },
        reasoning: 'high', webSearch: source === 'local mode', office: false, maxModelCalls: 4, maxToolCalls: 4 },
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
    if (source === 'local mode') {
      expect((requests[0]?.tools as { name: string }[]).map(tool => tool.name)).toContain('web_search')
      expect(commitProgress.mock.calls.some(([input]) => input.completedTurn)).toBe(false)
      expect(commitProgress).toHaveBeenCalledWith(expect.objectContaining({ localLibraryVersionIds: [version.id] }))
      expect(saved?.turnsByMessage?.[0]).toMatchObject({ deliveryVersionIds: [version.id],
        localWorkspace: { versionIds: [version.id], hiddenFileIds: [], policy: { webSearch: true } } })
      expect(journal?.events.at(-1)).toMatchObject({ kind: 'turn', state: 'completed' })
      return
    }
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

it('trips the loop guard on consecutive execute_code batches whose nested calls all failed', async () => {
  vi.doMock('./codeMode', () => ({
    codeModeToolName: 'execute_code',
    createCodeModeTool: () => ({
      name: 'execute_code',
      label: '执行脚本',
      description: 'Run code',
      parameters: {},
      execute: async () => ({
        content: [{ type: 'text', text: JSON.stringify({ status: 'completed', value: [], warning: '本次脚本中的全部工具调用均失败' }) }],
        details: { code_mode_calls: [{ tool_name: 'web_read', state: 'failed' }], all_nested_calls_failed: true },
        isError: false,
      }),
    }),
  }))
  try {
    const worker = new EventTarget()
    const events: NativeWorkerEvent[] = []
    let saved: NativeCheckPoint | undefined
    vi.stubGlobal('self', Object.assign(worker, { postMessage: (event: NativeWorkerEvent) => events.push(event) }))
    openNativeWorkspace.mockResolvedValue({ close: vi.fn(), withSession: async (_id: string, run: (lease: object) => Promise<void>) => run({
      listFiles: async () => [], listHiddenFileIds: async () => [], listConversationFiles: async () => [], listRemoteRequests: async () => [],
      loadCheckpoint: async () => undefined,
      saveCheckpoint: async (checkpoint: NativeCheckPoint) => { saved = structuredClone(checkpoint) },
    }) })

    let step = 0
    streamNativeResponses.mockImplementation(() => {
      step++
      const stream = createAssistantMessageEventStream()
      void reply('尝试抓包').result().then(message => stream.end({
        ...message,
        stopReason: 'toolUse',
        content: [{ type: 'toolCall', id: `code-${step}`, name: 'execute_code', arguments: { code: `return ${step}` } }],
      }))
      return stream
    })

    await import('./agent.worker')
    worker.dispatchEvent(new MessageEvent<NativeWorkerCommand>('message', { data: { type: 'run', input: {
      sessionId: 'codemode-loop', sessionToken: 'fixture', userId: 1, prompt: '联网调研', localOnly: true,
      policy: { model: { id: 'fixture', supports_tools: true }, reasoning: '', webSearch: true, office: false,
        unlimitedRunLimits: true, maxModelCalls: 10, maxToolCalls: 20 },
    } } }))
    await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))
    expect(streamNativeResponses).toHaveBeenCalledTimes(4)
    expect(saved).toMatchObject({
      status: 'partial',
      error: expect.stringContaining('连续多批工具调用均未成功'),
    })
  } finally {
    vi.doUnmock('./codeMode')
  }
})

it('shows a safe actionable error instead of internal placeholder when parallel_read_files fails', async () => {
  const worker = new EventTarget()
  const events: NativeWorkerEvent[] = []
  let saved: NativeCheckPoint | undefined
  const secretDocName = '绝密薪资方案.docx'
  vi.stubGlobal('self', Object.assign(worker, { postMessage: (event: NativeWorkerEvent) => events.push(event) }))
  openNativeWorkspace.mockResolvedValue({ close: vi.fn(), withSession: async (_id: string, run: (lease: object) => Promise<void>) => run({
    listFiles: async () => [{ id: 'secret-doc-id', name: secretDocName, mime: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', bytes: 512 }],
    listHiddenFileIds: async () => [], listConversationFiles: async () => [], listRemoteRequests: async () => [],
    readFile: async () => ({ name: secretDocName, size: 512, text: async () => 'PRIVATE_BODY_DO_NOT_LEAK' }),
    loadCheckpoint: async () => undefined,
    saveCheckpoint: async (checkpoint: NativeCheckPoint) => { saved = structuredClone(checkpoint) },
  }) })

  let step = 0
  streamNativeResponses.mockImplementation(() => {
    step++
    const stream = createAssistantMessageEventStream()
    if (step === 1) {
      void reply('核对文档').result().then(message => stream.end({
        ...message,
        stopReason: 'toolUse',
        content: [{ type: 'toolCall', id: 'batch-fail', name: 'parallel_read_files', arguments: { files: [{ version_id: 'secret-doc-id' }] } }],
      }))
    } else {
      void reply('改为使用 read_docx。').result().then(message => stream.end({ ...message, stopReason: 'stop' }))
    }
    return stream
  })

  await import('./agent.worker')
  worker.dispatchEvent(new MessageEvent<NativeWorkerCommand>('message', { data: { type: 'run', input: {
    sessionId: 'parallel-fail', sessionToken: 'fixture', userId: 1, prompt: '核对文件', localOnly: true,
    policy: { model: { id: 'fixture', supports_tools: true }, reasoning: '', webSearch: false, office: true,
      unlimitedRunLimits: true, maxModelCalls: 6, maxToolCalls: 6 },
  } } }))
  await vi.waitFor(() => expect(events.at(-1)?.type).toBe('idle'))

  const failedToolEvent = [...events].reverse().find(event => event.type === 'tool' && event.activity.state === 'failed')
  expect(failedToolEvent).toMatchObject({
    type: 'tool',
    activity: {
      result: expect.stringContaining('该格式不能作为文本读取'),
    },
  })
  const storedToolMessage = saved?.messages.find(msg => msg.role === 'toolResult')
  expect(storedToolMessage?.content[0]).toMatchObject({
    type: 'text',
    text: expect.stringContaining('Word/Excel/PPT 请改用对应文档读取工具'),
  })
  expect(JSON.stringify(storedToolMessage)).not.toContain('此扩展工具的内容只保留在本轮运行中')
  expect(JSON.stringify(storedToolMessage)).not.toContain('PRIVATE_BODY_DO_NOT_LEAK')
  expect(JSON.stringify(storedToolMessage)).not.toContain(secretDocName)
})
