import { createMemoryHistory, createRouter } from 'vue-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { workbenchRoutes } from '../workbenchRoutes'

const { status, auth } = vi.hoisted(() => ({ status: vi.fn(), auth: { isAdmin: false } }))
vi.mock('@/api/workbenchChat', () => ({ workbenchChatApi: { status } }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/views/user/WorkbenchChatView.vue', () => ({ default: {} }))
vi.mock('@/views/user/WorkbenchFilesView.vue', () => ({ default: {} }))

function createWorkbenchRouter() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [...workbenchRoutes, { path: '/dashboard', component: {} }, { path: '/keys', component: {} }],
  })
}

describe('Workbench navigation', () => {
  beforeEach(() => {
    status.mockReset()
    auth.isAdmin = false
  })

  it.each([
    [{ enabled: true, files_enabled: true }, '/workbench/chat'],
    [{ enabled: false, history_available: true, files_enabled: false }, '/workbench/chat'],
    [{ enabled: false, files_enabled: true }, '/workbench/files'],
    [{ enabled: false, files_enabled: false }, '/dashboard'],
  ])('opens the allowed section with the requested query and hash', async (flags, path) => {
    status.mockResolvedValue(flags)
    const router = createWorkbenchRouter()
    await router.push('/workbench?source=nav#section')
    expect(router.currentRoute.value.fullPath).toBe(path + '?source=nav#section')
  })

  it('keeps user and administrator workbench navigation in their own workspace', () => {
    const router = createWorkbenchRouter()
    expect(router.resolve('/workbench/chat/123').meta).toMatchObject({
      requiresAuth: true, requiresAdmin: false, workspaceArea: 'workbench', workspaceContext: 'personal',
    })
    expect(router.resolve('/admin/workbench/settings').meta).toMatchObject({
      requiresAuth: true, requiresAdmin: true, workspaceArea: 'workbench', workspaceContext: 'admin',
    })
  })

  it('returns to the console when the status cannot be loaded', async () => {
    status.mockRejectedValue(new Error('unavailable'))
    const router = createWorkbenchRouter()
    await router.push('/workbench')
    expect(router.currentRoute.value.path).toBe('/dashboard')
  })

  it('returns administrators to their personal console when the workbench is disabled', async () => {
    auth.isAdmin = true
    status.mockResolvedValue({ enabled: false, files_enabled: false })
    const router = createWorkbenchRouter()
    await router.push('/workbench?source=nav#section')
    expect(router.currentRoute.value.fullPath).toBe('/keys?source=nav#section')
  })
})
