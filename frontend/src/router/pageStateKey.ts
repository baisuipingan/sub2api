import type { RouteLocationNormalized, RouteLocationNormalizedLoaded } from 'vue-router'

type PageRoute = Pick<RouteLocationNormalized | RouteLocationNormalizedLoaded, 'matched' | 'name' | 'path' | 'params'>

/**
 * 页面实例的身份。query 变化不算换页。对话 id 变化仍是同一个对话页。
 */
export function pageStateKey(route: PageRoute): string {
  const leaf = route.matched[route.matched.length - 1]
  const name = String(leaf?.name || route.name || leaf?.path || route.path)
  if (name === 'NativeWorkbenchChat') return name
  const keys = Object.keys(route.params)
  if (keys.length === 0) return name
  return `${name}:${keys.map((key) => `${key}=${String(route.params[key] ?? '')}`).join('&')}`
}
