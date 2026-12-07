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
  pin: vi.fn(),
  projectRefresh: vi.fn(),
  projectCreate: vi.fn(),
}))

vi.mock('../auth', () => ({ useAuthStore: () => mocks.auth }))
vi.mock('../app', () => ({ useAppStore: () => ({ cachedPublicSettings: null }) }))
vi.mock('@/api/workbenchChat', () => ({ workbenchChatApi: { status: mocks.status } }))
vi.mock('@/workbench-native/workspace/shared', () => ({ acquireSharedNativeWorkspace: mocks.acquire }))
vi.mock('@/workbench-native/workspace/conversationSync', () => ({
  createNativeConversationSync: () => ({ list: mocks.list, pin: mocks.pin, close: vi.fn() }),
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
  mocks.pin.mockReset().mockResolvedValue(undefined)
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

  it('derives pinned sessions from synced workspace snapshots and delegates togglePinSession to sync', async () => {
    let sessionsSnapshot = [
      { id: 's1', title: 'Pinned', createdAt: '2026-12-06T00:00:00Z', updatedAt: '2026-12-06T00:00:00Z', pinned: true, pinnedAt: '2026-12-06T01:00:00Z' },
      { id: 's2', title: 'Archived', createdAt: '2026-12-06T00:00:00Z', updatedAt: '2026-12-06T00:00:00Z', pinned: true, archived: true },
    ]
    let observer: (() => void) | undefined
    mocks.acquire.mockResolvedValue({
      workspace: {
        listSessions: async () => sessionsSnapshot,
        listProjects: async () => [],
        observe: (cb: () => void) => { observer = cb; return vi.fn() },
      },
      release: vi.fn(),
    })
    mocks.pin.mockImplementation(async (id: string, pinned: boolean) => {
      sessionsSnapshot = sessionsSnapshot.map(s => s.id === id ? { ...s, pinned } : s)
      observer?.()
    })

    const store = useWorkbenchStore()
    const release = store.retainHistory()
    await flushPromises()

    expect(store.isSessionPinned('s1')).toBe(true)
    expect(store.isSessionPinned('s2')).toBe(false)

    await expect(store.togglePinSession('s1')).resolves.toBe(false)
    expect(mocks.pin).toHaveBeenCalledWith('s1', false)
    await flushPromises()
    expect(store.isSessionPinned('s1')).toBe(false)

    await expect(store.togglePinSession('s1')).resolves.toBe(true)
    expect(mocks.pin).toHaveBeenCalledWith('s1', true)
    await flushPromises()
    expect(store.isSessionPinned('s1')).toBe(true)

    release()
  })
})
