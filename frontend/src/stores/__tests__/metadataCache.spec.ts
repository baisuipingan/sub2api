import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import {
  getCachedAdminGroups,
  getCachedAdminProxies,
  invalidateCachedAdminGroups,
  invalidateCachedAdminProxies,
  useMetadataCacheStore,
} from '../metadataCache'
import { useAuthStore } from '../auth'

const apiMocks = vi.hoisted(() => ({
  getAllGroups: vi.fn(),
  getAllIncludingInactive: vi.fn(),
  getAllProxies: vi.fn(),
  getAllProxiesWithCount: vi.fn(),
}))

vi.mock('@/api/admin/groups', () => ({
  getAll: apiMocks.getAllGroups,
  getAllIncludingInactive: apiMocks.getAllIncludingInactive,
}))

vi.mock('@/api/admin/proxies', () => ({
  getAll: apiMocks.getAllProxies,
  getAllWithCount: apiMocks.getAllProxiesWithCount,
}))

describe('useMetadataCacheStore', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-13T00:00:00Z'))
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  afterEach(() => {
    vi.useRealTimers()
    setActivePinia(undefined as any)
  })

  it('缓存分组列表、去重并发请求并区分 active 与 all 作用域', async () => {
    const store = useMetadataCacheStore()
    apiMocks.getAllGroups.mockResolvedValue([{ id: 1, name: 'G1' }])
    apiMocks.getAllIncludingInactive.mockResolvedValue([{ id: 1, name: 'G1' }, { id: 2, name: 'G2' }])

    const [a, b] = await Promise.all([store.getAdminGroups(), store.getAdminGroups()])
    expect(a).toEqual([{ id: 1, name: 'G1' }])
    expect(b).toEqual([{ id: 1, name: 'G1' }])
    expect(apiMocks.getAllGroups).toHaveBeenCalledTimes(1)

    // TTL 有效期内直接命中缓存
    await vi.advanceTimersByTimeAsync(20_000)
    await store.getAdminGroups()
    expect(apiMocks.getAllGroups).toHaveBeenCalledTimes(1)

    // includeInactive 使用独立缓存键
    const all = await store.getAdminGroups({ includeInactive: true })
    expect(all).toHaveLength(2)
    expect(apiMocks.getAllIncludingInactive).toHaveBeenCalledTimes(1)

    // 超过 30s TTL 后自动过期并重新拉取
    await vi.advanceTimersByTimeAsync(11_000)
    await store.getAdminGroups()
    expect(apiMocks.getAllGroups).toHaveBeenCalledTimes(2)
  })

  it('支持 force 强制刷新、invalidate 定向失效以及代次防过期回写', async () => {
    const store = useMetadataCacheStore()
    let finishFirst!: (val: any[]) => void
    const customFetcher = vi.fn()
      .mockImplementationOnce(() => new Promise((resolve) => { finishFirst = resolve }))
      .mockResolvedValueOnce([{ id: 9, name: 'Fresh' }])
      .mockResolvedValue([{ id: 10, name: 'Forced' }])

    const staleRequest = store.getAdminGroups({ fetcher: customFetcher })
    // 在旧请求返回前使缓存失效（模拟用户新建/修改分组）
    invalidateCachedAdminGroups()
    finishFirst([{ id: 1, name: 'Stale' }])
    await staleRequest

    // 旧响应不应写入缓存，下一跳应重新拉取最新数据
    const fresh = await store.getAdminGroups({ fetcher: customFetcher })
    expect(fresh).toEqual([{ id: 9, name: 'Fresh' }])
    expect(customFetcher).toHaveBeenCalledTimes(2)

    await store.getAdminGroups({ force: true, fetcher: customFetcher })
    expect(customFetcher).toHaveBeenCalledTimes(3)
  })

  it('支持代理缓存与失效并在账号切换时自动清空', async () => {
    const authStore = useAuthStore()
    authStore.user = { id: 10, role: 'admin' } as any
    const store = useMetadataCacheStore()

    apiMocks.getAllProxies.mockResolvedValue([{ id: 100, name: 'P1' }])
    apiMocks.getAllProxiesWithCount.mockResolvedValue([{ id: 100, name: 'P1', account_count: 3 }])

    await store.getAdminProxies()
    await store.getAdminProxies({ withCount: true })
    expect(apiMocks.getAllProxies).toHaveBeenCalledTimes(1)
    expect(apiMocks.getAllProxiesWithCount).toHaveBeenCalledTimes(1)

    // 切换用户自动清空全部缓存
    authStore.user = { id: 20, role: 'admin' } as any
    await store.getAdminProxies()
    expect(apiMocks.getAllProxies).toHaveBeenCalledTimes(2)

    invalidateCachedAdminProxies()
    await store.getAdminProxies({ withCount: true })
    expect(apiMocks.getAllProxiesWithCount).toHaveBeenCalledTimes(2)
  })

  it('无激活 Pinia 时安全降级直接执行 fetcher', async () => {
    setActivePinia(undefined as any)
    const groupsFetcher = vi.fn().mockResolvedValue([{ id: 3, name: 'Direct' }])
    const proxiesFetcher = vi.fn().mockResolvedValue([{ id: 4, name: 'DirectProxy' }])

    await expect(getCachedAdminGroups({ fetcher: groupsFetcher })).resolves.toEqual([{ id: 3, name: 'Direct' }])
    await expect(getCachedAdminProxies({ fetcher: proxiesFetcher })).resolves.toEqual([{ id: 4, name: 'DirectProxy' }])
    expect(groupsFetcher).toHaveBeenCalledTimes(1)
    expect(proxiesFetcher).toHaveBeenCalledTimes(1)
  })
})
