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

    const brand = wrapper.get('a.chat-brand')
    expect(brand.attributes('href')).toBe('/workbench/native/117b4a1d-bf26-49f2-abcd-763fa9185ce1')
    await brand.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.params.conversationId).toBe('117b4a1d-bf26-49f2-abcd-763fa9185ce1')
  })

  it('opens tickets from the keyboard and shares one live unread poll with the console', async () => {
    const { wrapper, router } = await setup()
    const trigger = wrapper.get<HTMLButtonElement>('.chat-account-trigger')
    expect(trigger.attributes('aria-label')).toBe('User menu, 2 unread tickets')
    expect(trigger.find('.chat-account-dot').exists()).toBe(true)
    expect(getUnreadCount).toHaveBeenCalledTimes(1)
    expect(adminGetUnreadCount).not.toHaveBeenCalled()

    visibility = 'hidden'
    vi.advanceTimersByTime(60_000)
    expect(getUnreadCount).toHaveBeenCalledTimes(1)
    visibility = 'visible'
    getUnreadCount.mockResolvedValue({ count: 4 })
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(adminGetUnreadCount).not.toHaveBeenCalled()
    expect(trigger.attributes('aria-label')).toBe('User menu, 4 unread tickets')

    trigger.element.focus()
    await trigger.trigger('keydown', { key: 'ArrowDown' })
    await flushPromises()
    const ticketLink = wrapper.get('a[href="/tickets"]')
    expect(ticketLink.get('.chat-ticket-unread').text()).toBe('4')
    expect(document.activeElement).toBe(ticketLink.element)
    expect(wrapper.get('.chat-account-links a[href="/keys"]').text()).toBe('API keys')
    expect(wrapper.get('.chat-account-support').text()).toContain('support@example.com')
    await ticketLink.trigger('keydown', { key: 'End' })
    expect(document.activeElement?.textContent).toContain('Log out')
    await ticketLink.trigger('keydown', { key: 'Escape' })
    expect(document.activeElement).toBe(trigger.element)
    expect(trigger.attributes('aria-expanded')).toBe('false')

    await trigger.trigger('click')
    await wrapper.get('a[href="/tickets"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/tickets')
    expect(getUnreadCount).toHaveBeenCalledTimes(2)
    vi.advanceTimersByTime(60_000)
    expect(getUnreadCount).toHaveBeenCalledTimes(3)
    await router.push('/workbench/native')
    await flushPromises()
    expect(wrapper.get('.chat-account-trigger').attributes('aria-label')).toBe('User menu, 4 unread tickets')
    expect(getUnreadCount).toHaveBeenCalledTimes(3)
  })

  it('uses the shared switcher without clearing the open conversation', async () => {
    auth.user = { id: 8, role: 'admin', balance: 25 }
    const { wrapper, router } = await setup('/workbench/native/existing')
    const switcher = wrapper.get('nav[aria-label="Workspace"]')
    const workbench = switcher.get('a[href="/workbench/native/existing"]')
    expect(workbench.attributes('aria-current')).toBe('true')
    await workbench.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/workbench/native/existing')
    expect(wrapper.get('a[href="/admin/workbench"]').text()).toBe('Workbench Management')
    await switcher.get('a[href="/keys"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/keys')
  })

  it('logs out from the mobile menu and clears the old identity and its pending unread response', async () => {
    desktop = false
    auth.user = { id: 8, role: 'admin', balance: 25 }
    const { wrapper, router, tickets } = await setup()
    expect(adminGetUnreadCount).toHaveBeenCalledTimes(1)
    expect(tickets.adminUnreadCount).toBe(5)
    let finishUnread = (_: { count: number }) => {}
    getUnreadCount.mockImplementationOnce(() => new Promise(resolve => { finishUnread = resolve }))
    document.dispatchEvent(new Event('visibilitychange'))
    expect(adminGetUnreadCount).toHaveBeenCalledTimes(2)
    await wrapper.get('button[aria-label="打开工作台导航"]').trigger('click')
    const first = wrapper.get<HTMLAnchorElement>('aside a')
    first.element.focus()
    first.element.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', shiftKey: true, bubbles: true, cancelable: true }))
    const trigger = wrapper.get<HTMLButtonElement>('.chat-account-trigger')
    expect(document.activeElement).toBe(trigger.element)
    await trigger.trigger('click')
    await wrapper.get('.chat-account-links button').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/login')
    expect(logout).toHaveBeenCalledOnce()
    finishUnread({ count: 99 })
    await flushPromises()
    vi.advanceTimersByTime(60_000)
    expect(tickets.userUnreadCount).toBe(0)
    expect(tickets.adminUnreadCount).toBe(0)
    expect(getUnreadCount).toHaveBeenCalledTimes(2)
  })
})
