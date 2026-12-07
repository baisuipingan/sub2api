import type { RouteRecordRaw } from 'vue-router'
import { workbenchChatApi } from '@/api/workbenchChat'
import { useAuthStore } from '@/stores/auth'
import { workspaceDefault } from './workspace'
import { workbenchProjectRoute } from './workbenchConversation'

const userMeta = { requiresAuth: true, requiresAdmin: false, workspaceArea: 'workbench', workspaceContext: 'personal', shell: 'immersive' } as const
const adminMeta = { requiresAuth: true, requiresAdmin: true, workspaceArea: 'workbench', workspaceContext: 'admin' } as const

export const workbenchRoutes: RouteRecordRaw[] = [
  {
    path: '/workbench',
    component: () => import('@/views/user/NativeWorkbenchChatView.vue'),
    meta: userMeta,
    beforeEnter: async to => {
      const status = await workbenchChatApi.status().catch(() => undefined)
      let path = workspaceDefault('console', 'personal', useAuthStore().isAdmin)
      if (status?.browser_native_enabled) path = '/workbench/native'
      else if (status?.files_enabled) path = '/workbench/files'
      return { path, query: to.query, hash: to.hash, replace: true }
    },
  },
  {
    path: '/workbench/native/:conversationId?',
    name: 'NativeWorkbenchChat',
    component: () => import('@/views/user/NativeWorkbenchChatView.vue'),
    meta: { ...userMeta, title: 'Chat', titleKey: 'nav.workbenchChat' },
  },
  {
    path: '/workbench/projects/:projectId/files',
    redirect: to => {
      const project = workbenchProjectRoute(String(to.params.projectId))
      return { ...project, query: { ...to.query, ...project.query, panel: 'project-files' }, hash: to.hash }
    },
    meta: userMeta,
  },
  {
    path: '/workbench/files',
    name: 'WorkbenchFiles',
    component: () => import('@/views/user/WorkbenchFilesView.vue'),
    meta: { ...userMeta, title: 'My Files', titleKey: 'nav.workbenchFiles' },
  },
  {
    path: '/workbench/extensions',
    alias: '/workbench/skills',
    name: 'WorkbenchSkills',
    component: () => import('@/views/user/WorkbenchSkillsView.vue'),
    meta: { ...userMeta, title: 'Extensions', titleKey: 'nav.workbenchExtensions' },
  },
  {
    path: '/admin/workbench',
    name: 'AdminWorkbench',
    component: () => import('@/views/admin/workbench/WorkbenchOverviewView.vue'),
    meta: { ...adminMeta, title: 'Workbench Overview', titleKey: 'nav.workbenchOverview' },
  },
  {
    path: '/admin/workbench/chat',
    name: 'AdminWorkbenchChat',
    component: () => import('@/views/admin/workbench/WorkbenchChatRunsView.vue'),
    meta: { ...adminMeta, title: 'Conversation History', titleKey: 'nav.workbenchAdminConversations' },
  },
  {
    path: '/admin/workbench/files',
    name: 'AdminWorkbenchFiles',
    component: () => import('@/views/admin/workbench/WorkbenchResourcesView.vue'),
    meta: { ...adminMeta, title: 'User Files', titleKey: 'nav.workbenchAdminFiles' },
  },
  {
    path: '/admin/workbench/settings',
    name: 'AdminWorkbenchSettings',
    component: () => import('@/views/admin/workbench/WorkbenchSettingsView.vue'),
    meta: { ...adminMeta, title: 'Workbench Settings', titleKey: 'nav.workbenchSettings' },
  },
]
