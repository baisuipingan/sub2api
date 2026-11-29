import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { NativeRunInput, NativeWorkerCommand, NativeWorkerEvent } from '@/workbench-native/protocol'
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
