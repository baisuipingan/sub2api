import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { NativeRunInput, NativeRunUpdate, NativeWorkerCommand, NativeWorkerEvent } from '@/workbench-native/protocol'
import type { NativeToolActivity } from '@/workbench-native/presentation'
import { useNativeWorkbenchStore } from '../nativeWorkbench'

const { refreshAuthTokens } = vi.hoisted(() => ({ refreshAuthTokens: vi.fn() }))
vi.mock('@/api/tokenRefresh', () => ({ refreshAuthTokens }))
vi.mock('../auth', () => ({ useAuthStore: () => ({ user: { id: 1 } }) }))

class TestWorker {
  static instance: TestWorker | undefined
  onmessage?: (event: MessageEvent<NativeWorkerEvent>) => void
  postMessage = vi.fn<(command: NativeWorkerCommand) => void>()

  constructor() {
    TestWorker.instance = this
  }

  terminate() {}


  emit(data: NativeWorkerEvent) {
    this.onmessage?.(new MessageEvent('message', { data }))
  }
}

function token(userId: number, version = 1) {
  return `header.${btoa(JSON.stringify({ user_id: userId, version })).replace(/=+$/, '')}.signature`
}

it('asks for missing conversation boundaries and applies only scoped snapshots', () => {
  const store = useNativeWorkbenchStore()
  store.start(input)
  const worker = TestWorker.instance!
  const state = (update: NativeRunUpdate, modelCalls: number) => worker.emit({ type: 'state', update, checkpoint: {
    version: 1, runId: 'turn', status: 'running', policy: input.policy, modelCalls, toolCalls: 0, messages: [], turns: [],
  } })
  const events = [1, 2, 3].map(sequence => ({ kind: 'turn' as const, state: 'running' as const,
    itemId: 'turn', turnId: 'turn', sequence }))
  state({ conversationId: 'other', sequence: 1, events: events.slice(0, 1), reset: false }, 9)
  expect(store.checkpoint).toBeUndefined()
  state({ conversationId: input.sessionId, sequence: 1, events: events.slice(0, 1), reset: false }, 1)
  state({ conversationId: input.sessionId, sequence: 3, events: events.slice(2), reset: false }, 3)
  expect(store.checkpoint?.modelCalls).toBe(1)
  expect(worker.postMessage).toHaveBeenLastCalledWith({ type: 'subscribe', conversationId: input.sessionId, after: 1 })
  state({ conversationId: input.sessionId, sequence: 3, events: events.slice(1), reset: false, replay: true }, 3)
  expect(store.checkpoint?.modelCalls).toBe(3)
  state({ conversationId: input.sessionId, sequence: 1, events: events.slice(0, 1), reset: false }, 1)
  expect(store.checkpoint?.modelCalls).toBe(3)
  worker.emit({ type: 'idle' })
})

it('reads additional pages before applying the recovered state and closing the worker', () => {
  const store = useNativeWorkbenchStore()
  store.start(input)
  const worker = TestWorker.instance!
  const checkpoint = {
    version: 1 as const, runId: 'turn', status: 'completed' as const, policy: input.policy,
    modelCalls: 3, toolCalls: 0, messages: [], turns: [],
  }
  const events = [1, 2, 3].map(sequence => ({ kind: 'model' as const, state: 'completed' as const,
    itemId: `model-${sequence}`, turnId: 'turn', sequence }))
  worker.emit({ type: 'state', checkpoint, update: {
    conversationId: input.sessionId, sequence: 3, reset: false, events: events.slice(2),
  } })
  worker.emit({ type: 'idle' })
  worker.emit({ type: 'run-events', update: {
    conversationId: input.sessionId, sequence: 2, reset: false, replay: true, more: true, events: events.slice(0, 2),
  } })
  expect(store.checkpoint).toBeUndefined()
  expect(store.busy).toBe(true)
  expect(worker.postMessage).toHaveBeenLastCalledWith({ type: 'subscribe', conversationId: input.sessionId, after: 2 })
  worker.emit({ type: 'state', checkpoint, update: {
    conversationId: input.sessionId, sequence: 3, reset: false, replay: true, events: events.slice(2),
  } })
  expect(store.checkpoint).toEqual(checkpoint)
  expect(store.busy).toBe(false)
})

const input: NativeRunInput = {
  userId: 1, sessionId: 'conversation', sessionToken: token(1),
  policy: {
    model: { id: 'Sol' }, reasoning: '', webSearch: false, office: false,
    maxModelCalls: 24, maxToolCalls: 64,
  },
}

beforeEach(() => {
  setActivePinia(createPinia())
  vi.stubGlobal('Worker', TestWorker)
  localStorage.setItem('auth_token', input.sessionToken)
})

afterEach(() => {
  refreshAuthTokens.mockReset()
  localStorage.clear()
  TestWorker.instance = undefined
  vi.unstubAllGlobals()
})

describe('browser workbench account ownership', () => {
  it('rejects a run from a stale tab after another account signs in', () => {
    localStorage.setItem('auth_token', token(2))
    expect(() => useNativeWorkbenchStore().start(input)).toThrow('登录账号已改变')
    expect(TestWorker.instance).toBeUndefined()
  })

  it.each([1, 2])('only passes a refreshed token for the current account to the worker (%d)', async renewedUserId => {
    const renewed = token(renewedUserId, 2)
    refreshAuthTokens.mockImplementationOnce(async () => {
      localStorage.setItem('auth_token', renewed)
      return { access_token: renewed }
    })
    useNativeWorkbenchStore().start(input)
    const worker = TestWorker.instance
    expect(worker).toBeDefined()
    worker?.emit({ type: 'refresh-auth', requestId: 'refresh', userId: 1, failedToken: input.sessionToken })
    await vi.waitFor(() => expect(worker?.postMessage).toHaveBeenLastCalledWith({
      type: 'refresh-auth-result', requestId: 'refresh', userId: 1,
      token: renewedUserId === 1 ? renewed : undefined,
    }))
  })
})

it('updates parallel tools in place and leaves committed activity projected after a run settles', () => {
  const store = useNativeWorkbenchStore()
  store.start(input)
  const worker = TestWorker.instance
  const first = { kind: 'tool', id: 'tool-1', label: '联网搜索', state: 'pending', preview: 'query', sources: [] } as const
  const second = { kind: 'tool', id: 'tool-2', label: '读取网页', state: 'pending', preview: 'https://example.test', sources: [] } as const
  const sources = [{ url: 'https://example.test', title: 'Example' }]
  const frame = (state: 'running' | 'completed'): NativeWorkerEvent => ({
    type: 'state',
    checkpoint: {
      version: 1, status: state, runId: 'run', policy: input.policy, messages: [], modelCalls: 1, toolCalls: 2,
      turns: [{
        id: 'turn', user: { role: 'user', content: 'Find a source', timestamp: 1 }, attachments: [],
        items: state === 'running' ? [{ ...first, sources: [] }, { ...second, sources: [] }]
          : [{ ...first, state: 'done', sources }, { ...second, state: 'done', sources: [] }],
        references: state === 'completed' ? sources : [],
      }],
    },
  })
  worker?.emit(frame('running'))
  worker?.emit({ type: 'tool', activity: { ...second, state: 'running', sources: [] } })
  worker?.emit({ type: 'tool', activity: { ...first, state: 'done', sources } })
  expect(store.turns[0]?.items.map(item => item.kind === 'tool' && [item.id, item.state])).toEqual([
    ['tool-1', 'done'], ['tool-2', 'running'],
  ])
  expect(store.turns[0]?.references).toEqual(sources)
  worker?.emit(frame('completed'))
  worker?.emit({ type: 'idle' })
  expect(store.busy).toBe(false)
  expect(store.turns[0]?.items.map(item => item.kind === 'tool' && item.state)).toEqual(['done', 'done'])
})

it('sends stop-child only for a running child of the current turn', () => {
  const store = useNativeWorkbenchStore()
  store.start(input)
  const worker = TestWorker.instance!
  worker.emit({ type: 'state', checkpoint: {
    version: 1, runId: 'turn', status: 'running', policy: input.policy,
    modelCalls: 2, toolCalls: 1, messages: [], turns: [],
  } })
  const activity: NativeToolActivity = {
    kind: 'tool', state: 'running', id: 'tool', label: 'Delegate', preview: '', sources: [],
    childRuns: [
      { id: 'active-child', label: 'Active', status: 'running', model_calls: 1, tool_calls: 0 },
      { id: 'done-child', label: 'Done', status: 'completed', model_calls: 1, tool_calls: 0 },
    ],
  }
  worker.emit({ type: 'tool', turnId: 'turn', activity })
  worker.postMessage.mockClear()
  store.stopChild('old-turn', 'active-child')
  store.stopChild('turn', 'done-child')
  expect(worker.postMessage).not.toHaveBeenCalled()
  store.stopChild('turn', 'active-child')
  expect(worker.postMessage).toHaveBeenCalledOnce()
  expect(worker.postMessage).toHaveBeenCalledWith({ type: 'stop-child', expectedTurnId: 'turn', childId: 'active-child' })
  worker.emit({ type: 'tool', turnId: 'turn', activity: { ...activity, childRuns: [
    { ...activity.childRuns![0]!, status: 'stopping' }, activity.childRuns![1]!,
  ] } })
  store.stopChild('turn', 'active-child')
  expect(worker.postMessage).toHaveBeenCalledOnce()
  worker.emit({ type: 'idle' })
})

it('shows the current worker phase and clears it when the task settles', () => {
  const store = useNativeWorkbenchStore()
  store.start(input)
  expect(store.phase).toEqual({ kind: 'waiting-for-model' })

  const worker = TestWorker.instance
  worker?.emit({ type: 'phase', phase: { kind: 'reconnecting', attempt: 2, limit: 8 } })
  expect(store.phase).toEqual({ kind: 'reconnecting', attempt: 2, limit: 8 })
  worker?.emit({ type: 'phase', phase: { kind: 'processing-results' } })
  expect(store.phase).toEqual({ kind: 'processing-results' })

  worker?.emit({ type: 'idle' })
  worker?.emit({ type: 'phase', phase: { kind: 'streaming-answer' } })
  expect(store.phase).toBeUndefined()
})

it('keeps streaming progress and the answer in their respective lanes and reconciles completed item text', async () => {
  const store = useNativeWorkbenchStore()
  store.start(input)
  const worker = TestWorker.instance!
  worker.emit({ type: 'output', index: 1, placement: 'commentary', text: '正在查找' })
  worker.emit({ type: 'output', index: 3, placement: 'answer', text: '上海' })
  worker.emit({ type: 'output', index: 3, placement: 'answer', text: '今天晴。' })
  await vi.waitFor(() => expect(store.commentary).toBe('正在查找'))
  expect(store.output).toBe('上海今天晴。')
  worker.emit({ type: 'output', index: 3, placement: 'answer', text: '上海今天是晴天。', replace: true })
  await vi.waitFor(() => expect(store.output).toBe('上海今天是晴天。'))
  worker.emit({ type: 'idle' })
  expect(store.output).toBe('')
  expect(store.commentary).toBe('')
  expect(store.startedAt).toBeUndefined()
})

it('recovers a steering draft if the worker settles before saving it', () => {
  const store = useNativeWorkbenchStore()
  store.start(input)
  const worker = TestWorker.instance!
  worker.emit({ type: 'state', checkpoint: { version: 1, status: 'running', runId: 'run',
    policy: input.policy, modelCalls: 0, toolCalls: 0, messages: [], turns: [] } })
  expect(store.steer('补充核对要求')).toBe(true)
  expect(store.steer('重复提交')).toBe(false)
  expect(store.steeringPending).toBe(true)
  expect(worker.postMessage).toHaveBeenLastCalledWith({ type: 'steer', id: expect.any(String), text: '补充核对要求', expectedTurnId: 'run' })

  worker.emit({ type: 'idle' })
  store.start({ ...input, sessionId: 'another-conversation' })
  expect(store.steeringPending).toBe(false)
  expect(store.takeRecoverableSteering('another-conversation')).toBeUndefined()
  expect(store.takeRecoverableSteering(input.sessionId)).toBe('补充核对要求')
  expect(store.takeRecoverableSteering(input.sessionId)).toBeUndefined()
})

it('does not recover a steering draft the worker has already saved', () => {
  const store = useNativeWorkbenchStore()
  store.start(input)
  const worker = TestWorker.instance!
  worker.emit({ type: 'state', checkpoint: { version: 1, status: 'running', runId: 'run',
    policy: input.policy, modelCalls: 0, toolCalls: 0, messages: [], turns: [] } })
  expect(store.steer('已进入当前轮的要求')).toBe(true)
  const command = worker.postMessage.mock.lastCall?.[0]
  expect(command?.type).toBe('steer')
  if (command?.type !== 'steer') return

  worker.emit({ type: 'steering-saved', id: 'stale-id' })
  expect(store.steeringPending).toBe(true)
  worker.emit({ type: 'steering-saved', id: command.id })
  expect(store.steeringPending).toBe(false)
  worker.emit({ type: 'idle' })
  expect(store.recoverableSteering.has(input.sessionId)).toBe(false)
})
