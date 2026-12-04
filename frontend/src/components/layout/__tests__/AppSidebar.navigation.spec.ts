import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { reactive, ref } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { workbenchRoutes } from '@/router/workbenchRoutes'
import { withWorkspaceMeta } from '@/router/workspace'
import AppSidebar from '../AppSidebar.vue'

const { getStatus } = vi.hoisted(() => ({ getStatus: vi.fn() }))
const app = reactive({
  sidebarCollapsed: false,
  mobileOpen: false,
  backendModeEnabled: false,
  siteName: 'HaHaCode',
  siteLogo: '',
  siteVersion: 'test',
  publicSettingsLoaded: true,
  cachedPublicSettings: { custom_menu_items: [] },
  toggleSidebar: () => { app.sidebarCollapsed = !app.sidebarCollapsed },
  setMobileOpen: (open: boolean) => { app.mobileOpen = open },
})
const auth = reactive({ isAdmin: true, isSimpleMode: false, user: { id: 7 } })
const adminSettings = { customMenuItems: [], fetch: vi.fn() }
let wrapper: VueWrapper | undefined
let desktopQuery: EventTarget & { matches: boolean }

vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))
vi.mock('@/stores', () => ({
  useAppStore: () => app,
  useAuthStore: () => auth,
  useAdminSettingsStore: () => adminSettings,
  useOnboardingStore: () => ({ isCurrentStep: () => false }),
  useTicketStore: () => ({ userUnreadCount: 0, adminUnreadCount: 0 }),
}))
vi.mock('@/api/workbenchChat', () => ({ workbenchChatApi: { status: getStatus } }))
vi.mock('@/utils/featureFlags', () => ({
  FeatureFlags: {},
  makeSidebarFlag: () => () => true,
}))
vi.mock('@/utils/siteBillingMode', () => ({ resolveSiteBillingMode: () => 'both' }))
vi.mock('@/composables/useBatchImageAccess', () => ({
  useBatchImageAccess: () => ({ canUseBatchImage: ref(false), refreshBatchImageAccess: vi.fn() }),
}))

async function setup(path: string) {
  const component = { template: '<div />' }
  const router = createRouter({ history: createMemoryHistory(), routes: withWorkspaceMeta([
    ...workbenchRoutes.map(route => ({ ...route, component })),
    { path: '/admin/dashboard', component, meta: { requiresAdmin: true } },
    ...['/dashboard', '/keys', '/usage'].map(path => ({ path, component })),
    { path: '/:pathMatch(.*)*', component },
  ]) })
  await router.push(path)
  const sidebar = mount(AppSidebar, {
    global: { plugins: [router, createPinia()], stubs: { VersionBadge: true } },
  })
  wrapper = sidebar
  await flushPromises()
  return { sidebar, router }
}

describe('workspace sidebar navigation', () => {
  beforeEach(() => {
    sessionStorage.clear()
    app.sidebarCollapsed = false
    app.mobileOpen = false
    app.backendModeEnabled = false
    app.cachedPublicSettings = { custom_menu_items: [] }
    auth.isAdmin = true
    auth.isSimpleMode = false
    getStatus.mockReset().mockResolvedValue({ browser_native_enabled: true, files_enabled: true })
    desktopQuery = Object.assign(new EventTarget(), { matches: true })
    vi.stubGlobal('matchMedia', (query: string) => query.includes('1024px') ? desktopQuery : { matches: false })
  })

  afterEach(() => {
    wrapper?.unmount()
    wrapper = undefined
    vi.unstubAllGlobals()
  })

  it('opens management from the admin console and the personal assistant from the creations section', async () => {
    const { sidebar, router } = await setup('/admin/dashboard')
    await sidebar.findAll('.user-area-switcher button')[1].trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/admin/workbench')

    const [management, personal] = sidebar.findAll('.sidebar-section')
    expect(management.text()).toContain('nav.workbenchManagement')
    expect(personal.text()).toContain('nav.myCreations')
    expect(personal.get('a[href="/workbench/native"]').text()).toBe('nav.workbenchChat')
    expect(personal.find('a[href="/workbench/files"]').exists()).toBe(false)
    expect(sidebar.find('a[href="/workbench/image"]').exists()).toBe(false)

    expect(management.get('a[href="/admin/workbench"]').classes()).toContain('sidebar-link-active')
    await management.get('a[href="/admin/workbench/chat"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/admin/workbench/chat')
    await personal.get('a[href="/workbench/native"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/workbench/native')
  })

  it('keeps personal destinations and excludes management links for regular users', async () => {
    auth.isAdmin = false
    const { sidebar, router } = await setup('/usage?period=month')
    await sidebar.findAll('.user-area-switcher button')[1].trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/workbench/native')
    expect(sidebar.find('a[href^="/admin/workbench"]').exists()).toBe(false)
    expect(sidebar.get('.sidebar-nav a[href="/workbench/native"]').text()).toBe('nav.workbenchChat')
    expect(sidebar.find('a[href="/workbench/files"]').exists()).toBe(false)
    await sidebar.findAll('.user-area-switcher button')[0].trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/usage?period=month')
  })

  it('refreshes personal access without hiding the management links after a settings save', async () => {
    const { sidebar } = await setup('/admin/workbench/settings')
    getStatus.mockResolvedValue({ browser_native_enabled: false, files_enabled: true })
    app.cachedPublicSettings = { custom_menu_items: [] }
    await flushPromises()
    expect(sidebar.find('a[href="/workbench/native"]').exists()).toBe(false)
    expect(sidebar.find('a[href="/workbench/files"]').exists()).toBe(true)
    expect(sidebar.find('.sidebar-nav a[href="/admin/workbench/settings"]').exists()).toBe(true)
  })

  it('keeps the desktop collapse preference while showing full labels in the mobile drawer', async () => {
    app.sidebarCollapsed = true
    const { sidebar } = await setup('/admin/workbench')
    expect(sidebar.get('aside').classes()).toContain('w-[106px]')
    expect(sidebar.find('.user-area-switcher button span').exists()).toBe(false)
    expect(sidebar.get('a[href="/workbench/native"]').attributes('aria-label')).toBe('nav.workbenchChat')

    desktopQuery.matches = false
    desktopQuery.dispatchEvent(Object.assign(new Event('change'), { matches: false }))
    app.mobileOpen = true
    await flushPromises()
    expect(sidebar.get('aside').classes()).toContain('w-[280px]')
    expect(sidebar.find('.user-area-switcher button span').exists()).toBe(true)
    expect(sidebar.get('a[href="/workbench/native"] .sidebar-label').attributes('aria-hidden')).toBe('false')
    expect(app.sidebarCollapsed).toBe(true)
  })
})
