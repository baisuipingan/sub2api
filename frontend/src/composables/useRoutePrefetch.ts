/**
 * 路由预加载组合式函数
 * 在浏览器空闲时预加载可能访问的下一个页面，提升导航体验
 *
 * 优化说明：
 * - 不使用静态 import() 映射表，避免增加入口文件大小
 * - 通过路由配置动态获取组件的 import 函数
 * - 只在实际需要预加载时才执行
 */
import { ref, readonly } from 'vue'
import type { RouteLocationNormalized, Router } from 'vue-router'

/**
 * 组件导入函数类型
 */
type ComponentImportFn = () => Promise<unknown>

/**
 * 预加载邻接表：定义每个路由应该预加载哪些相邻路由
 * 只存储路由路径，不存储 import 函数，避免打包问题
 */
const PREFETCH_ADJACENCY: Record<string, string[]> = {
  // Admin routes - 预加载最常访问的相邻页面
  '/admin/dashboard': ['/admin/accounts', '/admin/users'],
  '/admin/accounts': ['/admin/dashboard', '/admin/users'],
  '/admin/users': ['/admin/groups', '/admin/dashboard'],
  '/admin/groups': ['/admin/subscriptions', '/admin/users'],
  '/admin/subscriptions': ['/admin/groups', '/admin/redeem'],
  '/admin/tickets': ['/admin/usage', '/admin/settings'],
  '/admin/settings': ['/admin/tickets', '/admin/accounts'],
  '/admin/usage': ['/admin/rawdata', '/admin/dashboard'],
  '/admin/rawdata': ['/admin/usage', '/admin/tickets'],
  '/admin/announcements': ['/admin/proxies', '/admin/dashboard'],
  '/admin/proxies': ['/admin/accounts', '/admin/groups'],
  '/admin/promo-codes': ['/admin/redeem', '/admin/users'],
  '/admin/audit-logs': ['/admin/settings', '/admin/users'],
  // User routes
  '/dashboard': ['/keys', '/usage'],
  '/keys': ['/dashboard', '/usage'],
  '/usage': ['/keys', '/redeem'],
  '/redeem': ['/usage', '/profile'],
  '/profile': ['/dashboard', '/keys'],
  '/tickets': ['/dashboard', '/keys'],
  '/available-channels': ['/monitor', '/keys'],
  '/monitor': ['/available-channels', '/dashboard'],
  '/orders': ['/purchase', '/subscriptions'],
  '/purchase': ['/orders', '/dashboard']
}

/**
 * 浏览器网络信息接口（部分浏览器支持 Network Information API）
 */
interface NetworkConnectionLike {
  saveData?: boolean
  effectiveType?: string
}

/**
 * 检测是否处于省流量或极慢网络环境，避免后台自动预热浪费流量
 */
const shouldSkipBackgroundWarmup = (): boolean => {
  if (typeof navigator === 'undefined') return false
  const nav = navigator as Navigator & { connection?: NetworkConnectionLike }
  const conn = nav.connection
  if (!conn) return false
  if (conn.saveData === true) return true
  return conn.effectiveType === 'slow-2g' || conn.effectiveType === '2g'
}

/**
 * requestIdleCallback 的返回类型
 */
type IdleCallbackHandle = number | ReturnType<typeof setTimeout>

/**
 * requestIdleCallback polyfill (Safari < 15)
 */
const scheduleIdleCallback = (
  callback: IdleRequestCallback,
  options?: IdleRequestOptions
): IdleCallbackHandle => {
  if (typeof window.requestIdleCallback === 'function') {
    return window.requestIdleCallback(callback, options)
  }
  return setTimeout(() => {
    callback({ didTimeout: false, timeRemaining: () => 50 })
  }, 1000)
}

const cancelScheduledCallback = (handle: IdleCallbackHandle): void => {
  if (typeof window.cancelIdleCallback === 'function' && typeof handle === 'number') {
    window.cancelIdleCallback(handle)
  } else {
    clearTimeout(handle)
  }
}

/**
 * 内部预加载控制器构造函数（抽离以避免 useRoutePrefetch 与全局单例间类型自引用）
 */
function createRoutePrefetch(router?: Router) {
  // 当前挂起的邻接预加载任务句柄
  const pendingPrefetchHandle = ref<IdleCallbackHandle | null>(null)
  // 当前挂起的空闲分批预热任务句柄与代际标记（用于安全取消链式批次）
  let pendingWarmHandle: IdleCallbackHandle | null = null
  let warmGeneration = 0

  // 已触发过邻接预加载的来源路由集合
  const prefetchedRoutes = ref<Set<string>>(new Set())

  // 路径级去重集合与在途请求映射，避免悬停/点击/预热重复请求同一 chunk
  const prefetchedPaths = new Set<string>()
  const inFlightPaths = new Map<string, Promise<void>>()

  /**
   * 规范化路由路径（去除 query/hash）
   */
  const normalizePath = (path: string): string => {
    const clean = path.split(/[?#]/)[0]
    return clean || path
  }

  /**
   * 从路由配置中获取组件的 import 函数
   */
  const getComponentImporter = (path: string): ComponentImportFn | null => {
    if (!router) return null

    const targetPath = normalizePath(path)
    const routes = router.getRoutes()
    const route = routes.find((r) => r.path === targetPath)

    if (route && route.components?.default) {
      const component = route.components.default
      // 检查是否是懒加载组件（函数形式）
      if (typeof component === 'function') {
        return component as ComponentImportFn
      }
    }
    return null
  }

  /**
   * 获取当前路由应该预加载的路由路径列表
   */
  const getPrefetchPaths = (route: RouteLocationNormalized): string[] => {
    return PREFETCH_ADJACENCY[route.path] || []
  }

  /**
   * 按路径预加载单个懒加载路由（支持去重与失败重试）
   */
  const prefetchPath = (path: string): Promise<void> => {
    if (!path) return Promise.resolve()
    const targetPath = normalizePath(path)
    if (prefetchedPaths.has(targetPath)) {
      return Promise.resolve()
    }
    const existing = inFlightPaths.get(targetPath)
    if (existing) {
      return existing
    }

    const importFn = getComponentImporter(targetPath)
    if (!importFn) {
      return Promise.resolve()
    }

    const task = (async () => {
      try {
        await importFn()
        prefetchedPaths.add(targetPath)
      } catch (error) {
        // 静默处理预加载失败，不写入已预加载集合以允许后续重试
        if (import.meta.env.DEV) {
          console.debug('[Prefetch] Failed to prefetch route:', targetPath, error)
        }
      } finally {
        inFlightPaths.delete(targetPath)
      }
    })()

    inFlightPaths.set(targetPath, task)
    return task
  }

  /**
   * 取消挂起的邻接预加载任务
   */
  const cancelPendingPrefetch = (): void => {
    if (pendingPrefetchHandle.value !== null) {
      cancelScheduledCallback(pendingPrefetchHandle.value)
      pendingPrefetchHandle.value = null
    }
  }

  /**
   * 取消挂起的空闲分批预热任务
   */
  const cancelWarmPrefetch = (): void => {
    warmGeneration += 1
    if (pendingWarmHandle !== null) {
      cancelScheduledCallback(pendingWarmHandle)
      pendingWarmHandle = null
    }
  }

  /**
   * 触发邻接路由预加载
   */
  const triggerPrefetch = (route: RouteLocationNormalized): void => {
    cancelPendingPrefetch()

    const prefetchPaths = getPrefetchPaths(route)
    if (prefetchPaths.length === 0) return

    pendingPrefetchHandle.value = scheduleIdleCallback(
      () => {
        pendingPrefetchHandle.value = null

        const routePath = route.path
        if (prefetchedRoutes.value.has(routePath)) return

        const validPaths = prefetchPaths.filter((p) => getComponentImporter(p) !== null)
        if (validPaths.length > 0) {
          void Promise.all(validPaths.map(prefetchPath)).then(() => {
            prefetchedRoutes.value.add(routePath)
          })
        }
      },
      { timeout: 2000 }
    )
  }

  /**
   * 按当前网络状况决定默认的空闲预热并发度：3G 降级为 1，其余正常网络使用 3 以充分利用 HTTP/2 多路复用
   */
  const resolveDefaultConcurrency = (): number => {
    if (typeof navigator === 'undefined') return 3
    const conn = (navigator as Navigator & { connection?: NetworkConnectionLike }).connection
    if (conn?.effectiveType === '3g') return 1
    return 3
  }

  /**
   * 在浏览器空闲时分批预热一组路由（默认自适应并发 3，避免抢占首屏 API 带宽）
   */
  const warmPaths = (paths: string[], options?: { concurrency?: number }): void => {
    cancelWarmPrefetch()
    if (!router || shouldSkipBackgroundWarmup()) return

    const concurrency = Math.max(1, options?.concurrency ?? resolveDefaultConcurrency())
    const seen = new Set<string>()
    const queue: string[] = []
    for (const rawPath of paths) {
      const cleanPath = normalizePath(rawPath)
      if (!cleanPath || seen.has(cleanPath) || prefetchedPaths.has(cleanPath)) continue
      if (!getComponentImporter(cleanPath)) continue
      seen.add(cleanPath)
      queue.push(cleanPath)
    }
    if (queue.length === 0) return

    const gen = ++warmGeneration
    const scheduleNextBatch = () => {
      if (gen !== warmGeneration || queue.length === 0) return
      pendingWarmHandle = scheduleIdleCallback(
        () => {
          pendingWarmHandle = null
          if (gen !== warmGeneration) return
          const batch = queue.splice(0, concurrency)
          if (batch.length === 0) return
          void Promise.all(batch.map(prefetchPath)).then(() => {
            if (gen === warmGeneration && queue.length > 0) {
              scheduleNextBatch()
            }
          })
        },
        { timeout: 2000 }
      )
    }

    scheduleNextBatch()
  }

  /**
   * 重置预加载状态
   */
  const resetPrefetchState = (): void => {
    cancelPendingPrefetch()
    cancelWarmPrefetch()
    prefetchedRoutes.value.clear()
    prefetchedPaths.clear()
    inFlightPaths.clear()
  }

  /**
   * 判断是否为管理员路由
   */
  const isAdminRoute = (path: string): boolean => {
    return path.startsWith('/admin')
  }

  /**
   * 获取预加载配置（兼容旧 API）
   */
  const getPrefetchConfig = (route: RouteLocationNormalized): ComponentImportFn[] => {
    const paths = getPrefetchPaths(route)
    const importFns: ComponentImportFn[] = []
    for (const path of paths) {
      const importFn = getComponentImporter(path)
      if (importFn) importFns.push(importFn)
    }
    return importFns
  }

  return {
    prefetchedRoutes: readonly(prefetchedRoutes),
    prefetchPath,
    warmPaths,
    triggerPrefetch,
    cancelPendingPrefetch,
    cancelWarmPrefetch,
    resetPrefetchState,
    _getPrefetchConfig: getPrefetchConfig,
    _isAdminRoute: isAdminRoute
  }
}

// 模块级全局预加载实例，供路由守卫与侧边栏组件共享去重缓存
let globalRoutePrefetch: ReturnType<typeof createRoutePrefetch> | null = null

/**
 * 路由预加载组合式函数
 *
 * @param router - Vue Router 实例，用于获取路由组件
 * @param options - 可选配置；`shared: true` 时注册为跨组件共享的全局预加载实例
 */
export function useRoutePrefetch(router?: Router, options?: { shared?: boolean }) {
  const instance = createRoutePrefetch(router)
  if (options?.shared) {
    globalRoutePrefetch?.resetPrefetchState()
    globalRoutePrefetch = instance
  }
  return instance
}

/**
 * 注册全局 Router 实例，初始化跨组件共享的路由预加载控制器
 */
export function registerRoutePrefetchRouter(router: Router) {
  return useRoutePrefetch(router, { shared: true })
}

/**
 * 供侧边栏悬停/聚焦调用的轻量预加载入口
 */
export function prefetchRoutePath(path: string): void {
  void globalRoutePrefetch?.prefetchPath(path)
}

/**
 * 供侧边栏空闲分批预热可见菜单路径的全局入口
 */
export function warmRoutePaths(paths: string[], options?: { concurrency?: number }): void {
  globalRoutePrefetch?.warmPaths(paths, options)
}

/**
 * 取消挂起的全局分批预热任务
 */
export function cancelWarmRoutePaths(): void {
  globalRoutePrefetch?.cancelWarmPrefetch()
}

/**
 * 重置全局路由预加载实例（用于测试隔离）
 */
export function _resetGlobalRoutePrefetch(): void {
  globalRoutePrefetch?.resetPrefetchState()
  globalRoutePrefetch = null
}

// 兼容旧测试的导出
export const _adminPrefetchMap = PREFETCH_ADJACENCY
export const _userPrefetchMap = PREFETCH_ADJACENCY
