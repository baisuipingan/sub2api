import type { RouteRecordRaw } from 'vue-router'

const OUTSIDE_SHELL_PATHS = new Set([
  '/setup',
  '/home',
  '/login',
  '/register',
  '/email-verify',
  '/auth/callback',
  '/auth/linuxdo/callback',
  '/auth/wechat/callback',
  '/auth/wechat/payment/callback',
  '/auth/dingtalk/callback',
  '/auth/dingtalk/email-completion',
  '/auth/oidc/callback',
  '/forgot-password',
  '/reset-password',
  '/key-usage',
  '/legal/:documentId',
  '/model-plaza',
  '/oauth/mcp/authorize',
  '/payment/result',
  '/payment/stripe',
  '/payment/stripe-popup',
  '/admin/ops',
  '/:pathMatch(.*)*',
])

/**
 * 登录后的页面挂到同一个外壳下。认证、安装、回调和公开页留在外壳外。
 */
export function withAppShell(routes: RouteRecordRaw[]): RouteRecordRaw[] {
  const outside: RouteRecordRaw[] = []
  const inside: RouteRecordRaw[] = []
  for (const route of routes) {
    if (route.path === '/') {
      inside.push({ ...route, path: '', name: route.name ?? 'RootRedirect' })
      continue
    }
    if (route.path && OUTSIDE_SHELL_PATHS.has(route.path)) outside.push(route)
    else inside.push(route)
  }

  const shell: RouteRecordRaw = {
    path: '/',
    name: 'AppShell',
    component: () => import('@/components/layout/AppLayout.vue'),
    children: inside,
  }
  const notFoundIndex = outside.findIndex((route) => route.path === '/:pathMatch(.*)*')
  if (notFoundIndex === -1) return [...outside, shell]
  return [
    ...outside.slice(0, notFoundIndex),
    shell,
    ...outside.slice(notFoundIndex),
  ]
}
