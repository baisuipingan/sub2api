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
