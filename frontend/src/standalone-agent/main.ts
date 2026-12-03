import { createApp, h } from 'vue'
import { createPinia } from 'pinia'
import { createRouter, createWebHistory, RouterView } from 'vue-router'
import i18n, { initI18n } from '@/i18n'
import { apiClient } from '@/api/client'
import Toast from '@/components/common/Toast.vue'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import type { PublicSettings, User } from '@/types'
import { workbenchProjectRoute } from '@/router/workbenchConversation'
import '@/style.css'

const chat = '/workbench/native'
const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', redirect: chat },
    { path: '/workbench', redirect: chat },
    { path: chat + '/:conversationId?', name: 'NativeWorkbenchChat', component: () => import('@/views/user/NativeWorkbenchChatView.vue') },
    { path: '/workbench/projects/:projectId/files', redirect: to => ({
      ...workbenchProjectRoute(String(to.params.projectId)), query: { project: to.params.projectId, panel: 'project-files' },
    }) },
    { path: '/workbench/files', name: 'WorkbenchFiles', component: () => import('@/views/user/WorkbenchFilesView.vue') },
    { path: '/workbench/extensions', alias: '/workbench/skills', name: 'WorkbenchSkills', component: () => import('@/views/user/WorkbenchSkillsView.vue') },
    { path: '/workbench/model-settings', name: 'StandaloneAgentSettings', component: () => import('./ModelSettings.vue') },
    { path: '/:rest(.*)*', redirect: chat },
  ],
})

async function start() {
  const app = createApp({ render: () => [h(RouterView), h(Toast)] })
  app.use(createPinia())
  const [settings, session] = await Promise.all([
    apiClient.get<PublicSettings>('/settings/public'),
    apiClient.get<{ access_token: string; user: User }>('/workbench/standalone/session'),
  ])
  window.__APP_CONFIG__ = settings.data
  useAppStore().initFromInjectedConfig()
  localStorage.setItem('auth_user', JSON.stringify(session.data.user))
  localStorage.setItem('auth_token', session.data.access_token)
  localStorage.removeItem('refresh_token')
  localStorage.removeItem('token_expires_at')
  useAuthStore().checkAuth()
  await initI18n()
  app.use(i18n)
  app.use(router)
  await router.isReady()
  app.mount('#app')
}

void start().catch(() => {
  const root = document.querySelector('#app')
  if (root) root.textContent = '本机 Agent 启动失败。请确认 Agent 开发服务正在运行后刷新。'
})
