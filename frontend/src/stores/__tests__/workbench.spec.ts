import { flushPromises } from '@vue/test-utils'
import { createPinia, disposePinia, setActivePinia } from 'pinia'
import { nextTick, reactive } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ChatStatus } from '@/types/workbenchChat'
import { useWorkbenchStore } from '../workbench'

const mocks = vi.hoisted(() => ({
  auth: { user: null as { id: number } | null },
  status: vi.fn(),
  acquire: vi.fn(),
  list: vi.fn(),
  projectRefresh: vi.fn(),
  projectCreate: vi.fn(),
}))

vi.mock('../auth', () => ({ useAuthStore: () => mocks.auth }))
vi.mock('../app', () => ({ useAppStore: () => ({ cachedPublicSettings: null }) }))
vi.mock('@/api/workbenchChat', () => ({ workbenchChatApi: { status: mocks.status } }))
vi.mock('@/workbench-native/workspace/shared', () => ({ acquireSharedNativeWorkspace: mocks.acquire }))
vi.mock('@/workbench-native/workspace/conversationSync', () => ({
  createNativeConversationSync: () => ({ list: mocks.list, close: vi.fn() }),
}))
vi.mock('@/workbench-native/workspace/projectCloudSync', () => ({
  createNativeProjectCloudSync: () => ({ refresh: mocks.projectRefresh, create: mocks.projectCreate, close: vi.fn() }),
}))
vi.mock('@/workbench-native/workspace/cloud', () => ({
  assertWorkbenchAccountToken: (userId: number) => {
    if (mocks.auth.user?.id !== userId) throw new Error('Account changed')
  },
}))

const status = (enabled: boolean) => ({ browser_native_enabled: enabled }) as ChatStatus

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { promise, resolve }
}

let pinia: ReturnType<typeof createPinia>
beforeEach(() => {
  pinia = createPinia()
  setActivePinia(pinia)
  mocks.auth = reactive({ user: { id: 1 } })
  mocks.status.mockReset()
  mocks.acquire.mockResolvedValue({
    workspace: { listSessions: async () => [], listProjects: async () => [], observe: () => vi.fn() },
    release: vi.fn(),
  })
  mocks.list.mockReset().mockResolvedValue({ more: true })
  mocks.projectRefresh.mockReset().mockResolvedValue([])
  mocks.projectCreate.mockReset()
})
afterEach(() => disposePinia(pinia))

describe('shared workbench state', () => {
  it('keeps the newer capability status when a previous refresh resolves late', async () => {
    const older = deferred<ChatStatus>()
    const newer = deferred<ChatStatus>()
    mocks.status.mockReturnValueOnce(older.promise).mockReturnValueOnce(newer.promise)
    const store = useWorkbenchStore()
    const first = store.refreshStatus()
    const second = store.refreshStatus(true)

    newer.resolve(status(false))
    await second
    older.resolve(status(true))
    await expect(first).resolves.toEqual(status(false))
    expect(store.chatEnabled).toBe(false)
  })

  it('loads sidebar history after leaving chat for another workbench page', async () => {
    const store = useWorkbenchStore()
    const unregister = store.registerChatHost({
      sessionMenuOptions: () => ({}), loadMore: vi.fn(), moreSessions: () => true, listLoading: () => false,
    })
    const release = store.retainHistory()
    await flushPromises()
    expect(mocks.list).not.toHaveBeenCalled()

    unregister()
    await nextTick()
    await flushPromises()
    expect(mocks.list).toHaveBeenCalledWith(false)
    expect(store.moreSessions).toBe(true)
    release()
  })

  it('discards an old account project result after switching accounts', async () => {
    const store = useWorkbenchStore()
    const release = store.retainHistory()
    await flushPromises()
    const create = deferred<{ id: string; name: string }>()
    mocks.projectCreate.mockReturnValueOnce(create.promise)
    const saving = store.saveProject({ userId: 1, name: 'old', projectId: 'first' })
    const result = expect(saving).rejects.toThrow('Account changed')
    mocks.auth.user = { id: 2 }
    create.resolve({ id: 'first', name: 'old' })

    await result
    expect(store.projects).toEqual([])
    release()
  })

  it('persists pinned sessions per account in localStorage and supports toggle/unpin', async () => {
    localStorage.clear()
    const store = useWorkbenchStore()
    expect(store.isSessionPinned('s1')).toBe(false)

    expect(store.togglePinSession('s1')).toBe(true)
    expect(store.isSessionPinned('s1')).toBe(true)
    expect(localStorage.getItem('hahacode:workbench:pinned-sessions:1')).toBe(JSON.stringify(['s1']))

    // 切换账号后自动隔离置顶列表，切回原账号自动恢复
    mocks.auth.user = { id: 2 }
    await nextTick()
    expect(store.isSessionPinned('s1')).toBe(false)

    mocks.auth.user = { id: 1 }
    await nextTick()
    expect(store.isSessionPinned('s1')).toBe(true)

    store.unpinSession('s1')
    expect(store.isSessionPinned('s1')).toBe(false)
    localStorage.clear()
  })
})
