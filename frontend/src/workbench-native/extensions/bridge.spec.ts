import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useNativeWorkbenchStore } from '@/stores/nativeWorkbench'
import type { NativeRunInput, NativeWorkerCommand, NativeWorkerEvent } from '../protocol'
import { installNativePlugin, listBuiltinExtensions, setNativeConnector, setNativePluginEnabled } from './catalog'

const { readResource } = vi.hoisted(() => ({ readResource: vi.fn() }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 71 } }) }))
vi.mock('../workspace/accountOutbox', () => ({ getNativeAccountOutbox: () => ({ flush: vi.fn(), close: vi.fn() }), closeNativeAccountOutbox: vi.fn() }))
vi.mock('./mcp', () => ({ closeNativeMCPConnection: vi.fn(), nativeMCPConnectionAllowed: () => true, readNativeExtensionResource: readResource }))
vi.mock('./policy', async importOriginal => ({
  ...await importOriginal<typeof import('./policy')>(),
  getNativeExtensionPolicy: vi.fn().mockResolvedValue({ allow_imports: true, allow_direct_mcp: true, disabled_builtins: [] }),
}))

class TestWorker {
  static instance: TestWorker
  onmessage?: (packet: MessageEvent<NativeWorkerEvent>) => void
  postMessage = vi.fn<(command: NativeWorkerCommand) => void>()
  terminate() {}
  constructor() { TestWorker.instance = this }
  emit(data: NativeWorkerEvent) { this.onmessage?.(new MessageEvent('message', { data })) }
}

const sessionId = 'extension-bridge'
const userId = 71
const uri = 'fixture://guide'
function token(userId: number) { return `header.${btoa(JSON.stringify({ user_id: userId })).replace(/=+$/, '')}.signature` }
const input: NativeRunInput = {
  userId, sessionId, sessionToken: token(userId), prompt: '读取指南',
  policy: { model: { id: 'test-model', supports_tools: true }, reasoning: '', webSearch: false, office: false, maxModelCalls: 4, maxToolCalls: 4 },
}

async function configureReadOnlyConnector() {
  const plugin = listBuiltinExtensions().find(item => item.id === 'builtin-readonly-mcp')!
  await installNativePlugin(userId, plugin)
  await setNativePluginEnabled(userId, plugin.id, true)
  await setNativePluginEnabled(userId, plugin.id, true, sessionId)
  await setNativeConnector(userId, { id: 'bound-connector', revision: 'revision-a', sessionId, name: 'test fixture', endpoint: 'https://docs.example.com/mcp',
    resources: [{ name: 'Approved guide', uri }] })
}

beforeEach(() => {
  localStorage.clear()
  localStorage.setItem('auth_token', token(userId))
  setActivePinia(createPinia())
  vi.stubGlobal('Worker', TestWorker)
})
afterEach(() => { readResource.mockReset(); vi.unstubAllGlobals() })

describe('Workbench extension bridge', () => {
  it('forwards only an account-owned, conversation-owned current resource grant and aborts an in-flight read on stop', async () => {
    await configureReadOnlyConnector()
    const store = useNativeWorkbenchStore()
    store.start(input)
    const worker = TestWorker.instance
    const run = worker.postMessage.mock.lastCall?.[0]
    if (run?.type !== 'run' || !run.input.extensions?.connector) throw new Error('Missing connector selection')
    const { grant } = run.input.extensions.connector
    expect(JSON.stringify(run.input.extensions)).not.toContain('https://docs.example.com')
    worker.emit({ type: 'extension-request', id: 'wrong-account', grant: { ...grant, userId: 72 }, uri })
    worker.emit({ type: 'extension-request', id: 'wrong-session', grant: { ...grant, sessionId: 'foreign-conversation' }, uri })
    worker.emit({ type: 'extension-request', id: 'wrong-revision', grant: { ...grant, revision: 'stale' }, uri })
    expect(readResource).not.toHaveBeenCalled()
    const badReplies = worker.postMessage.mock.calls.slice(1).map(([reply]) => reply)
    expect(badReplies).toEqual(['wrong-account', 'wrong-session', 'wrong-revision'].map(id => ({ type: 'extension-result', id })))

    let lookupSignal: AbortSignal | undefined
    readResource.mockImplementation((_grant: unknown, _uri: string, signal: AbortSignal) => {
      lookupSignal = signal
      return new Promise((_, reject) => signal.addEventListener('abort', () => reject(signal.reason), { once: true }))
    })
    worker.emit({ type: 'extension-request', id: 'authorized', grant, uri })
    await vi.waitFor(() => expect(lookupSignal?.aborted).toBe(false))
    store.stop()
    expect(lookupSignal?.aborted).toBe(true)
    await vi.waitFor(() => expect(worker.postMessage).toHaveBeenLastCalledWith({ type: 'extension-result', id: 'authorized', allowed: false }))
    worker.emit({ type: 'idle' })
  })

  it('binds approval confirmation to the active turn and item and drops completed requests', async () => {
    const store = useNativeWorkbenchStore()
    store.start(input)
    const worker = TestWorker.instance
    worker.emit({ type: 'state', checkpoint: { version: 1, runId: 'active-turn', status: 'running', policy: input.policy,
      messages: [], modelCalls: 1, toolCalls: 1, turns: [] } })
    const current = { turnId: 'active-turn', itemId: 'tool-1', uri }
    const old = { ...current, turnId: 'old-turn' }
    worker.emit({ type: 'approval', approval: old })
    expect(store.approvals).toHaveLength(0)
    worker.emit({ type: 'approval', approval: current })
    expect(store.approvals).toEqual([current])
    const count = worker.postMessage.mock.calls.length
    store.decideApproval(old, true)
    expect(worker.postMessage).toHaveBeenCalledTimes(count)
    store.decideApproval(current, false)
    expect(worker.postMessage).toHaveBeenLastCalledWith({ type: 'approval-decision', turnId: current.turnId, itemId: current.itemId, allowed: false })
    worker.emit({ type: 'approval-settled', turnId: current.turnId, itemId: current.itemId })
    expect(store.approvals).toHaveLength(0)
    worker.emit({ type: 'idle' })
  })
})
