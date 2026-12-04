import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { reactive } from 'vue'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import App from '@/App.vue'
import { useTicketStore } from '@/stores/tickets'
import AppLayout from '../AppLayout.vue'
import WorkbenchChatLayout from '../WorkbenchChatLayout.vue'

const { getUnreadCount, adminGetUnreadCount, logout } = vi.hoisted(() => ({
  getUnreadCount: vi.fn(),
  adminGetUnreadCount: vi.fn(),
  logout: vi.fn(),
}))
vi.mock('@/api/tickets', () => ({ getUnreadCount, adminGetUnreadCount }))
vi.mock('@/api/setup', () => ({ getSetupStatus: vi.fn().mockResolvedValue({ needs_setup: false }) }))
vi.mock('@/utils/featureFlags', async importOriginal => ({
  ...await importOriginal<typeof import('@/utils/featureFlags')>(),
  isFeatureFlagEnabled: () => false,
}))
vi.mock('@/composables/useOnboardingTour', () => ({ useOnboardingTour: () => ({ replayTour: vi.fn() }) }))
vi.mock('@/stores', () => ({
  useAppStore: () => app,
  useAuthStore: () => auth,
  useSubscriptionStore: () => ({ clear: vi.fn() }),
  useAnnouncementStore: () => ({ fetchAnnouncements: vi.fn(), reset: vi.fn() }),
  useAdminComplianceStore: () => ({ fetchStatus: vi.fn().mockResolvedValue(undefined), reset: vi.fn() }),
  useAdminSettingsStore: () => ({ customMenuItems: [] }),
}))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/onboarding', () => ({ useOnboardingStore: () => ({ setReplayCallback: vi.fn() }) }))

const app = reactive({
  sidebarCollapsed: false,
  backendModeEnabled: false,
  siteName: 'HaHaCode',
  siteLogo: '',
  contactInfo: 'support@example.com',
  publicSettingsLoaded: true,
  cachedPublicSettings: { custom_menu_items: [] },
  fetchPublicSettings: vi.fn(),
})
const auth = reactive({
  user: { id: 7, role: 'user', balance: 25 } as { id: number; role: string; balance: number } | null,
  get isAuthenticated() { return this.user !== null },
  get isAdmin() { return this.user?.role === 'admin' },
  isSimpleMode: false,
  logout,
})
let mounted: VueWrapper | undefined
let visibility = 'visible'
let desktop = true

async function setup(path = '/workbench/native') {
  const router = createRouter({ history: createMemoryHistory(), routes: [
    { path: '/workbench/native/:conversationId?', name: 'NativeWorkbenchChat', component: WorkbenchChatLayout, meta: { requiresAuth: true, workspaceArea: 'workbench' } },
    { path: '/workbench/files', name: 'WorkbenchFiles', component: WorkbenchChatLayout, meta: { requiresAuth: true, workspaceArea: 'workbench' } },
    { path: '/workbench/extensions', alias: '/workbench/skills', name: 'WorkbenchSkills', component: { template: '<div />' }, meta: { requiresAuth: true, workspaceArea: 'workbench' } },
    ...['/dashboard', '/keys', '/profile', '/tickets', '/admin/workbench'].map(path => ({ path, component: AppLayout, meta: { requiresAuth: true } })),
    { path: '/login', component: { template: '<div />' }, meta: { requiresAuth: false } },
  ] })
  await router.push(path)
  const pinia = createPinia()
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: {
    common: { availableBalance: 'Available balance', userMenu: 'User menu', contactSupport: 'Contact support' },
    admin: { users: { roles: { user: 'User', admin: 'Admin' } } },
    nav: {
      console: 'Console',
      workbench: 'Workbench',
      workbenchExtensions: 'Extensions',
      workbenchManagement: 'Workbench Management',
      switchAreaLabel: 'Workspace',
      tickets: 'Tickets',
      profile: 'Profile',
      apiKeys: 'API keys',
      logout: 'Log out',
    },
    tickets: { unreadCount: '{count} unread tickets' },
  } } })
  mounted = mount(App, {
    attachTo: document.body,
    global: { plugins: [router, pinia, i18n], stubs: {
      AppSidebar: true, AppHeader: true, NavigationProgress: true, Toast: true, AdminComplianceDialog: true,
      AnnouncementPopup: true, AnnouncementBell: true, LocaleSwitcher: true,
      SubscriptionProgressMini: true, Icon: true,
    } },
  })
  await flushPromises()
  return { wrapper: mounted, router, tickets: useTicketStore(pinia) }
}

describe('workbench ticket account menu', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    sessionStorage.clear()
    localStorage.removeItem('hahacode-chat-panel-collapsed')
    desktop = true
    visibility = 'visible'
    auth.user = { id: 7, role: 'user', balance: 25 }
    getUnreadCount.mockReset().mockResolvedValue({ count: 2 })
    adminGetUnreadCount.mockReset().mockResolvedValue({ count: 5 })
    logout.mockReset().mockImplementation(async () => { auth.user = null })
    vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility as DocumentVisibilityState)
    vi.stubGlobal('matchMedia', vi.fn((query: string) => ({ matches: query.includes('1024px') && desktop, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
  })

  afterEach(() => {
    mounted?.unmount()
    mounted = undefined
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it('returns from the workbench file route to the conversation selected before navigation', async () => {
    const { wrapper, router } = await setup('/workbench/native/117b4a1d-bf26-49f2-abcd-763fa9185ce1')
    await router.push('/workbench/files')
    await flushPromises()

    const back = wrapper.get('a.chat-current-link')
    expect(back.attributes('href')).toBe('/workbench/native/117b4a1d-bf26-49f2-abcd-763fa9185ce1')
    expect(wrapper.find('a.chat-brand').exists()).toBe(false)
    expect(wrapper.find('.chat-account-trigger').exists()).toBe(false)
    await back.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.params.conversationId).toBe('117b4a1d-bf26-49f2-abcd-763fa9185ce1')
    expect(wrapper.find('a.chat-current-link').exists()).toBe(false)
  })

  it('keeps the product shell and does not open a second account menu', async () => {
    const { wrapper } = await setup()
    expect(wrapper.find('app-sidebar-stub').exists()).toBe(true)
    expect(wrapper.find('app-header-stub').exists()).toBe(true)
    expect(wrapper.get('aside').attributes('aria-label')).toBe('对话列表')
    expect(wrapper.get('button.chat-new-conversation').text()).toContain('新建对话')
    expect(wrapper.find('.chat-account-trigger').exists()).toBe(false)
    expect(wrapper.find('.chat-area-switcher').exists()).toBe(false)
    expect(wrapper.find('a[href="/admin/workbench"]').exists()).toBe(false)
    expect(getUnreadCount).toHaveBeenCalledTimes(1)
    expect(adminGetUnreadCount).not.toHaveBeenCalled()
  })

  it('collapses only the conversation list', async () => {
    const { wrapper } = await setup('/workbench/native/existing')
    expect(app.sidebarCollapsed).toBe(false)
    await wrapper.get('button[aria-label="收起对话列表"]').trigger('click')
    expect(wrapper.get('.workbench-chat-layout').classes()).toContain('chat-sidebar-collapsed')
    expect(wrapper.find('button.chat-new-conversation span.sr-only').exists()).toBe(true)
    expect(app.sidebarCollapsed).toBe(false)
    await wrapper.get('button[aria-label="展开对话列表"]').trigger('click')
    expect(wrapper.get('.workbench-chat-layout').classes()).not.toContain('chat-sidebar-collapsed')
  })

  it('opens the conversation list on a narrow screen and closes it from the keyboard', async () => {
    desktop = false
    auth.user = { id: 8, role: 'admin', balance: 25 }
    const { wrapper, tickets } = await setup()
    expect(adminGetUnreadCount).toHaveBeenCalledTimes(1)
    expect(tickets.adminUnreadCount).toBe(5)
    const opener = wrapper.get('button[aria-label="打开对话列表"]')
    await opener.trigger('click')
    await flushPromises()
    const layout = wrapper.get('.workbench-chat-layout')
    expect(layout.classes()).toContain('chat-mobile-open')
    expect(document.activeElement).toBe(wrapper.get('button.chat-nav-icon[aria-label="关闭对话列表"]').element)
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))
    await flushPromises()
    expect(layout.classes()).not.toContain('chat-mobile-open')
    expect(logout).not.toHaveBeenCalled()
  })
})
