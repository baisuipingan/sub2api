import { createMemoryHistory, createRouter } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { workbenchRoutes } from '../workbenchRoutes'

const { status, auth } = vi.hoisted(() => ({ status: vi.fn(), auth: { isAdmin: false } }))
vi.mock('@/api/workbenchChat', () => ({ workbenchChatApi: { status } }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/views/user/NativeWorkbenchChatView.vue', () => ({ default: {} }))
vi.mock('@/views/user/WorkbenchFilesView.vue', () => ({ default: {} }))
vi.mock('@/views/admin/workbench/WorkbenchOverviewView.vue', () => ({ default: {} }))

function createWorkbenchRouter() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      ...workbenchRoutes,
      { path: '/dashboard', component: {} },
      { path: '/keys', component: {} },
      { path: '/:pathMatch(.*)*', name: 'NotFound', component: {} },
    ],
  })
}

describe('Workbench navigation', () => {
  beforeEach(() => {
    status.mockReset()
    auth.isAdmin = false
  })

  it.each([
    [{ browser_native_enabled: true, files_enabled: true }, '/workbench/native'],
    [{ browser_native_enabled: false, files_enabled: true }, '/workbench/files'],
    [{ browser_native_enabled: false, files_enabled: false }, '/dashboard'],
  ])('opens the allowed section with the requested query and hash', async (flags, path) => {
    status.mockResolvedValue(flags)
    const router = createWorkbenchRouter()
    await router.push('/workbench?source=nav#section')
    expect(router.currentRoute.value.fullPath).toBe(path + '?source=nav#section')
  })

  it('keeps user and administrator workbench navigation in their own workspace', () => {
    const router = createWorkbenchRouter()
    expect(router.resolve('/workbench/native/123').meta).toMatchObject({
      requiresAuth: true, requiresAdmin: false, workspaceArea: 'workbench', workspaceContext: 'personal',
    })
    expect(router.resolve('/workbench/skills').name).toBe('WorkbenchSkills')
    expect(router.resolve('/workbench/skills').meta).toMatchObject({
      requiresAuth: true, requiresAdmin: false, workspaceArea: 'workbench', workspaceContext: 'personal',
    })
    expect(router.resolve('/admin/workbench/settings').meta).toMatchObject({
      requiresAuth: true, requiresAdmin: true, workspaceArea: 'workbench', workspaceContext: 'admin',
    })
    expect(router.resolve('/admin/workbench/chat').name).toBe('AdminWorkbenchChat')
    expect(router.resolve('/admin/workbench/chat').meta.requiresAdmin).toBe(true)
  })

  it('opens an existing browser project files bookmark in authenticated workbench chat', async () => {
    const router = createWorkbenchRouter()
    await router.push('/workbench/projects/project-1/files?source=bookmark#files')
    expect(router.currentRoute.value).toMatchObject({
      name: 'NativeWorkbenchChat', query: { project: 'project-1', panel: 'project-files', source: 'bookmark' },
      hash: '#files', meta: { requiresAuth: true, workspaceArea: 'workbench' },
    })
  })

  it.each([
    '/workbench/chat?history=1',
    '/workbench/chat/old-id?history=1#message',
  ])('shows the standard not-found page for retired URL %s', async (bookmark) => {
    const router = createWorkbenchRouter()
    await router.push(bookmark)
    expect(router.currentRoute.value.name).toBe('NotFound')
    expect(router.currentRoute.value.fullPath).toBe(bookmark)
  })

  it('returns to the console when the status cannot be loaded', async () => {
    status.mockRejectedValue(new Error('unavailable'))
    const router = createWorkbenchRouter()
    await router.push('/workbench')
    expect(router.currentRoute.value.path).toBe('/dashboard')
  })

  it('returns administrators to their personal console when the workbench is disabled', async () => {
    auth.isAdmin = true
    status.mockResolvedValue({ browser_native_enabled: false, files_enabled: false })
    const router = createWorkbenchRouter()
    await router.push('/workbench?source=nav#section')
    expect(router.currentRoute.value.fullPath).toBe('/keys?source=nav#section')
  })
})
