import { defineStore, getActivePinia } from 'pinia'
import { watch } from 'vue'
import type { AdminGroup, Proxy } from '@/types'

async function defaultFetchAdminGroups(includeInactive?: boolean): Promise<AdminGroup[]> {
  const groupsApi = await import('@/api/admin/groups')
  return includeInactive ? groupsApi.getAllIncludingInactive() : groupsApi.getAll()
}

async function defaultFetchAdminProxies<T = Proxy>(withCount?: boolean): Promise<T[]> {
  const proxiesApi = await import('@/api/admin/proxies')
  return (withCount ? proxiesApi.getAllWithCount() : proxiesApi.getAll()) as Promise<T[]>
}

const METADATA_TTL_MS = 30_000

interface CacheEntry<T> {
  data: T
  fetchedAt: number
}

export interface AdminGroupsFetchOptions {
  force?: boolean
  includeInactive?: boolean
  fetcher?: () => Promise<AdminGroup[]>
}

export interface AdminProxiesFetchOptions<T = Proxy> {
  force?: boolean
  withCount?: boolean
  fetcher?: () => Promise<T[]>
}

/**
 * 管理端公共元数据（分组、代理等）SWR 缓存 Store。
 * 说明：
 * 1. 按作用域键（如 active/all、all/withCount）隔离，默认 TTL 30 秒，并发自动去重；
 * 2. 通过 generation 代次计数确保 invalidate/clear 之后回来的旧在途请求不会污染缓存；
 * 3. 绑定当前登录用户 ID 监听，账号切换或登出时同步清空缓存，避免跨账号脏数据。
 */
function invokeFetcher<T>(fetcher: () => Promise<T> | T): Promise<T> {
  try {
    return Promise.resolve(fetcher())
  } catch (error) {
    return Promise.reject(error)
  }
}

export const useMetadataCacheStore = defineStore('metadataCache', () => {
  const pinia = getActivePinia()

  const groupCache = new Map<string, CacheEntry<AdminGroup[]>>()
  const groupInflight = new Map<string, Promise<AdminGroup[]>>()
  let groupsGeneration = 0

  const proxyCache = new Map<string, CacheEntry<any[]>>()
  const proxyInflight = new Map<string, Promise<any[]>>()
  let proxiesGeneration = 0

  // 通过 Pinia 全局 state 响应式读取 auth.user.id，避免 metadataCache 静态耦合 ./auth 与 api/client/i18n
  watch(
    () => (pinia?.state.value as Record<string, { user?: { id?: number | null } } | undefined> | undefined)?.auth?.user?.id ?? null,
    () => {
      clear()
    },
    { flush: 'sync' },
  )

  async function getAdminGroups(options: AdminGroupsFetchOptions = {}): Promise<AdminGroup[]> {
    const key = options.includeInactive ? 'all' : 'active'
    const now = Date.now()
    const cached = groupCache.get(key)

    if (!options.force && cached && now - cached.fetchedAt < METADATA_TTL_MS) {
      return cached.data
    }

    const inflight = groupInflight.get(key)
    if (!options.force && inflight) {
      return inflight
    }

    const requestGeneration = groupsGeneration
    const fetcher =
      options.fetcher ??
      (() => defaultFetchAdminGroups(options.includeInactive))

    const request = invokeFetcher(fetcher)
      .then((list) => {
        const normalized = Array.isArray(list) ? list : []
        if (requestGeneration === groupsGeneration) {
          groupCache.set(key, {
            data: normalized,
            fetchedAt: Date.now(),
          })
        }
        return normalized
      })
      .finally(() => {
        if (groupInflight.get(key) === request) {
          groupInflight.delete(key)
        }
      })

    groupInflight.set(key, request)
    return request
  }

  async function getAdminProxies<T = Proxy>(
    options: AdminProxiesFetchOptions<T> = {},
  ): Promise<T[]> {
    const key = options.withCount ? 'withCount' : 'all'
    const now = Date.now()
    const cached = proxyCache.get(key)

    if (!options.force && cached && now - cached.fetchedAt < METADATA_TTL_MS) {
      return cached.data as T[]
    }

    const inflight = proxyInflight.get(key)
    if (!options.force && inflight) {
      return inflight as Promise<T[]>
    }

    const requestGeneration = proxiesGeneration
    const fetcher: () => Promise<T[]> =
      options.fetcher ??
      (() => defaultFetchAdminProxies<T>(options.withCount))

    const request = invokeFetcher(fetcher)
      .then((list) => {
        const normalized = Array.isArray(list) ? list : []
        if (requestGeneration === proxiesGeneration) {
          proxyCache.set(key, {
            data: normalized,
            fetchedAt: Date.now(),
          })
        }
        return normalized
      })
      .finally(() => {
        if (proxyInflight.get(key) === request) {
          proxyInflight.delete(key)
        }
      })

    proxyInflight.set(key, request)
    return request
  }

  function invalidateGroups(): void {
    groupsGeneration += 1
    groupCache.clear()
    groupInflight.clear()
  }

  function invalidateProxies(): void {
    proxiesGeneration += 1
    proxyCache.clear()
    proxyInflight.clear()
  }

  function clear(): void {
    invalidateGroups()
    invalidateProxies()
  }

  return {
    getAdminGroups,
    getAdminProxies,
    invalidateGroups,
    invalidateProxies,
    clear,
  }
})

/**
 * 读取管理员分组列表（若当前存在激活的 Pinia 实例则走 SWR 共享缓存，否则安全降级为直接调用 fetcher）。
 */
export async function getCachedAdminGroups(
  options: AdminGroupsFetchOptions = {},
): Promise<AdminGroup[]> {
  const pinia = getActivePinia()
  if (pinia) {
    return useMetadataCacheStore(pinia).getAdminGroups(options)
  }
  const fetcher =
    options.fetcher ??
    (() => defaultFetchAdminGroups(options.includeInactive))
  return fetcher()
}

/**
 * 读取管理员代理列表（若当前存在激活的 Pinia 实例则走 SWR 共享缓存，否则安全降级为直接调用 fetcher）。
 */
export async function getCachedAdminProxies<T = Proxy>(
  options: AdminProxiesFetchOptions<T> = {},
): Promise<T[]> {
  const pinia = getActivePinia()
  if (pinia) {
    return useMetadataCacheStore(pinia).getAdminProxies(options)
  }
  const fetcher: () => Promise<T[]> =
    options.fetcher ??
    (() => defaultFetchAdminProxies<T>(options.withCount))
  return fetcher()
}

export function invalidateCachedAdminGroups(): void {
  const pinia = getActivePinia()
  if (pinia) {
    useMetadataCacheStore(pinia).invalidateGroups()
  }
}

export function invalidateCachedAdminProxies(): void {
  const pinia = getActivePinia()
  if (pinia) {
    useMetadataCacheStore(pinia).invalidateProxies()
  }
}
