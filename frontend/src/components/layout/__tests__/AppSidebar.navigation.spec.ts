import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { reactive, ref } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { workbenchRoutes } from '@/router/workbenchRoutes'
import { withWorkspaceMeta } from '@/router/workspace'
import { resetSharedNativeWorkspacesForTesting } from '@/workbench-native/workspace/shared'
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
const auth = reactive({ isAdmin: true, isSimpleMode: false, user: { id: 7, role: 'admin', username: 'Tester', email: 'test@example.test' } })
const ticketCounts = reactive({ userUnreadCount: 0, adminUnreadCount: 0 })
const adminSettings = { customMenuItems: [], fetch: vi.fn(), paymentEnabled: false, paymentManagementEnabled: false }
const localeRef = ref('en')
let wrapper: VueWrapper | undefined
let desktopQuery: EventTarget & { matches: boolean }

vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key, locale: localeRef }),
}))
vi.mock('@/stores', () => ({
  useAppStore: () => app,
  useAuthStore: () => auth,
  useAdminSettingsStore: () => adminSettings,
  useOnboardingStore: () => ({ isCurrentStep: () => false }),
  useTicketStore: () => ticketCounts,
}))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/stores/adminSettings', () => ({ useAdminSettingsStore: () => adminSettings }))
vi.mock('@/stores/onboarding', () => ({ useOnboardingStore: () => ({ isCurrentStep: () => false }) }))
vi.mock('@/stores/tickets', () => ({ useTicketStore: () => ticketCounts }))
vi.mock('@/api/workbenchChat', () => ({ workbenchChatApi: { status: getStatus } }))
vi.mock('@/workbench-native/workspace', () => ({
  openNativeWorkspace: vi.fn().mockResolvedValue({
    listSessions: vi.fn().mockResolvedValue([]),
    listProjects: vi.fn().mockResolvedValue([]),
    observe: vi.fn().mockReturnValue(() => {}),
    close: vi.fn(),
  }),
}))
vi.mock('@/workbench-native/workspace/conversationSync', () => ({
  createNativeConversationSync: () => ({ list: vi.fn().mockResolvedValue({ more: false }), close: vi.fn() }),
}))
vi.mock('@/workbench-native/workspace/projectCloudSync', () => ({
  createNativeProjectCloudSync: () => ({ refresh: vi.fn().mockResolvedValue([]), close: vi.fn() }),
}))
vi.mock('@/utils/featureFlags', async importOriginal => ({
  ...await importOriginal<typeof import('@/utils/featureFlags')>(),
  makeSidebarFlag: () => () => true,
}))
vi.mock('@/utils/siteBillingMode', () => ({ resolveSiteBillingMode: () => 'both' }))
vi.mock('@/composables/useBatchImageAccess', () => ({
  useBatchImageAccess: () => ({ canUseBatchImage: ref(false), refreshBatchImageAccess: vi.fn() }),
}))

async function settleAsyncComponents() {
  await vi.dynamicImportSettled()
  await flushPromises()
}

async function setup(path: string) {
  const component = { template: '<div />' }
  const router = createRouter({ history: createMemoryHistory(), routes: withWorkspaceMeta([
    ...workbenchRoutes.map(route => ({ ...route, component })),
    { path: '/admin/dashboard', component, meta: { requiresAdmin: true } },
    ...['/dashboard', '/keys', '/usage', '/profile', '/tickets'].map(p => ({ path: p, component })),
    { path: '/:pathMatch(.*)*', component },
  ]) })
  await router.push(path)
  const sidebar = mount(AppSidebar, {
    attachTo: document.body,
    global: { plugins: [router, createPinia()], stubs: { VersionBadge: true } },
  })
  wrapper = sidebar
  await settleAsyncComponents()
  return { sidebar, router }
}

describe('workspace sidebar navigation', () => {
  beforeEach(() => {
    sessionStorage.clear()
    app.siteLogo = ''
    app.sidebarCollapsed = false
    app.mobileOpen = false
    app.backendModeEnabled = false
    app.cachedPublicSettings = { custom_menu_items: [] }
    localeRef.value = 'en'
    auth.isAdmin = true
    auth.isSimpleMode = false
    adminSettings.paymentEnabled = false
    adminSettings.paymentManagementEnabled = false
    ticketCounts.userUnreadCount = 0
    ticketCounts.adminUnreadCount = 0
    getStatus.mockReset().mockResolvedValue({ browser_native_enabled: true, files_enabled: true })
    desktopQuery = Object.assign(new EventTarget(), { matches: true })
    vi.stubGlobal('matchMedia', (query: string) => query.includes('1024px') ? desktopQuery : { matches: false })
  })

  afterEach(() => {
    wrapper?.unmount()
    wrapper = undefined
    resetSharedNativeWorkspacesForTesting()
    vi.unstubAllGlobals()
  })

  it.each(['/admin/usage', '/usage', '/workbench/native'])('自定义站点 Logo 在 %s 侧栏随深色主题变白', async path => {
    auth.isAdmin = path.startsWith('/admin/')
    app.siteLogo = '/api/v1/settings/public/logo/example.png'
    const { sidebar } = await setup(path)
    for (const collapsed of [false, true]) {
      app.sidebarCollapsed = collapsed
      await flushPromises()
      const logo = sidebar.get('.sidebar-logo img')
      expect(logo.attributes('src')).toBe(app.siteLogo)
      expect(logo.classes()).toEqual(expect.arrayContaining(['dark:brightness-0', 'dark:invert']))
    }
  })

  it('默认 Logo 保留原图', async () => {
    const { sidebar } = await setup('/dashboard')
    const logo = sidebar.get('.sidebar-logo img')
    expect(logo.attributes('src')).toBe('/logo.svg')
    expect(logo.classes()).not.toContain('dark:invert')
  })

  it('将工作台管理收拢为顶部可折叠分组，并在个人对话页默认折叠', async () => {
    const { sidebar, router } = await setup('/admin/dashboard')
    await sidebar.get('.user-area-switcher a[aria-label="nav.workbench"]').trigger('click')
    await settleAsyncComponents()
    expect(router.currentRoute.value.path).toBe('/admin/workbench')

    // 在管理路由下，「工作台管理」分组自动展开
    const adminGroupBtn = sidebar.get('.wb-admin-section button.sidebar-link')
    expect(adminGroupBtn.text()).toContain('nav.workbenchManagement')
    expect(adminGroupBtn.attributes('aria-expanded')).toBe('true')
    expect(sidebar.get('.wb-admin-section a[href="/admin/workbench"]').classes()).toContain('sidebar-link-active')

    // 单层侧栏内直接提供新建对话、我的文件、扩展入口
    expect(sidebar.get('button.wb-new-chat-btn').text()).toContain('workbench.sidebar.newChat')
    expect(sidebar.get('a[href="/workbench/files"]').text()).toContain('nav.workbenchFiles')
    expect(sidebar.get('a[href^="/workbench/extensions"]').text()).toContain('nav.workbenchExtensions')

    // 点击新建对话进入个人对话页后，管理分组默认折叠，释放纵向空间
    await sidebar.get('button.wb-new-chat-btn').trigger('click')
    await settleAsyncComponents()
    expect(router.currentRoute.value.path).toBe('/workbench/native')
    expect(sidebar.get('.wb-admin-section button.sidebar-link').attributes('aria-expanded')).toBe('false')
    expect(sidebar.find('a[href="/admin/workbench"]').exists()).toBe(false)
  })

  it('普通用户工作台侧栏直接展示单层创作入口且不含管理分组', async () => {
    auth.isAdmin = false
    const { sidebar, router } = await setup('/usage?period=month')
    await sidebar.get('.user-area-switcher a[aria-label="nav.workbench"]').trigger('click')
    await settleAsyncComponents()
    expect(router.currentRoute.value.path).toBe('/workbench/native')
    expect(sidebar.find('.wb-admin-section').exists()).toBe(false)
    expect(sidebar.find('a[href^="/admin/workbench"]').exists()).toBe(false)
    expect(sidebar.get('button.wb-new-chat-btn').exists()).toBe(true)
    expect(sidebar.get('a[href="/workbench/files"]').exists()).toBe(true)
    expect(sidebar.get('a[href^="/workbench/extensions"]').exists()).toBe(true)

    await sidebar.get('.user-area-switcher a[aria-label="nav.console"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/usage?period=month')
  })

  it('设置刷新后动态更新工作台入口权限而不影响管理分组', async () => {
    const { sidebar } = await setup('/admin/workbench/settings')
    getStatus.mockResolvedValue({ browser_native_enabled: false, files_enabled: true })
    app.cachedPublicSettings = { custom_menu_items: [] }
    await settleAsyncComponents()
    expect(sidebar.find('button.wb-new-chat-btn').exists()).toBe(false)
    expect(sidebar.find('a[href="/workbench/files"]').exists()).toBe(true)
    expect(sidebar.find('.sidebar-nav a[href="/admin/workbench/settings"]').exists()).toBe(true)
  })

  it('桌面收起态保留图标动作并在移动端抽屉展开完整标签', async () => {
    app.sidebarCollapsed = true
    const { sidebar } = await setup('/workbench/native')
    expect(sidebar.get('aside').classes()).toContain('w-[106px]')
    expect(sidebar.find('.user-area-switcher a span').exists()).toBe(false)
    expect(sidebar.get('button.wb-new-chat-btn').attributes('aria-label')).toBe('workbench.sidebar.newChat')
    expect(sidebar.get('button[aria-label="workbench.sidebar.expandHistory"]').exists()).toBe(true)

    desktopQuery.matches = false
    desktopQuery.dispatchEvent(Object.assign(new Event('change'), { matches: false }))
    app.mobileOpen = true
    await flushPromises()
    expect(sidebar.get('aside').classes()).toContain('w-[280px]')
    expect(sidebar.find('.user-area-switcher a span').exists()).toBe(true)
    expect(sidebar.get('a[href="/workbench/files"] .sidebar-label').attributes('aria-hidden')).toBe('false')
    expect(app.sidebarCollapsed).toBe(true)
  })

  it('移动端抽屉支持 Esc 关闭并恢复焦点，点击账户链接自动关闭', async () => {
    desktopQuery.matches = false
    const { sidebar, router } = await setup('/workbench/native')
    const trigger = document.createElement('button')
    document.body.append(trigger)
    try {
      trigger.focus()
      app.mobileOpen = true
      await flushPromises()
      const drawer = sidebar.get('[role="dialog"]')
      expect(drawer.attributes('aria-modal')).toBe('true')
      expect(document.activeElement).toBe(drawer.get('button[aria-label="common.close"]').element)
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))
      await flushPromises()
      expect(app.mobileOpen).toBe(false)
      expect(document.activeElement).toBe(trigger)

      app.mobileOpen = true
      await flushPromises()
      await sidebar.get('button[aria-label="common.userMenu"]').trigger('click')
      await sidebar.get('.account-menu-popover a[href="/profile"]').trigger('click')
      await flushPromises()
      expect(router.currentRoute.value.path).toBe('/profile')
      expect(app.mobileOpen).toBe(false)
    } finally {
      trigger.remove()
    }
  })

  it('工作台区域内底部账户菜单保留工单未读数', async () => {
    ticketCounts.userUnreadCount = 3
    const { sidebar } = await setup('/workbench/native')
    await sidebar.get('.account-menu > button').trigger('click')
    const menu = sidebar.get('.account-menu-popover')
    expect(menu.get('a[href="/tickets"]').text()).toContain('3')
    expect(menu.get('a[href="/keys"]').text()).toContain('nav.apiKeys')
    expect(menu.find('a[href*="github.com"]').exists()).toBe(false)
  })

  it('管理员控制台使用 B+C 分组收口并保留高频直达入口与双端菜单隔离', async () => {
    const { sidebar } = await setup('/admin/dashboard')
    const buttonsText = sidebar.findAll('.sidebar-nav button.sidebar-link').map(b => b.text())

    expect(buttonsText.some(t => t.includes('nav.channelAndNodes'))).toBe(true)
    expect(buttonsText.some(t => t.includes('nav.promotionsAndAffiliate'))).toBe(true)
    expect(buttonsText.some(t => t.includes('nav.messagesAndTickets'))).toBe(true)
    expect(buttonsText.some(t => t.includes('nav.dataAndAudit'))).toBe(true)

    // 高频与新手引导锚点保留一级直达
    expect(sidebar.get('#sidebar-channel-manage').attributes('href')).toBe('/admin/accounts')
    expect(sidebar.get('#sidebar-group-manage').attributes('href')).toBe('/admin/groups')
    expect(sidebar.get('a[href="/admin/usage"]').exists()).toBe(true)

    // 我的账户个人菜单独立展示，与管理员区通过分隔线隔离
    expect(sidebar.find('.sidebar-section-divider').exists()).toBe(true)
    expect(sidebar.get('a[href="/usage"]').exists()).toBe(true)
  })

  it('未读管理员工单红点在消息与工单折叠时展示在父级，展开后展示在子项', async () => {
    ticketCounts.adminUnreadCount = 5
    const { sidebar } = await setup('/admin/dashboard')

    const msgGroupBtn = sidebar
      .findAll('.sidebar-nav button.sidebar-link')
      .find(b => b.text().includes('nav.messagesAndTickets'))
    expect(msgGroupBtn).toBeDefined()
    expect(msgGroupBtn!.text()).toContain('5')
    expect(sidebar.find('a[href="/admin/tickets"]').exists()).toBe(false)

    await msgGroupBtn!.trigger('click')
    await flushPromises()

    const refreshedBtn = sidebar
      .findAll('.sidebar-nav button.sidebar-link')
      .find(b => b.text().includes('nav.messagesAndTickets'))
    expect(refreshedBtn!.text()).not.toContain('5')
    const ticketLink = sidebar.get('a[href="/admin/tickets"]')
    expect(ticketLink.text()).toContain('5')
  })

  it('shows the standalone USDT recharge entry in English and hides it in Chinese by default', async () => {
    app.cachedPublicSettings = {
      custom_menu_items: [],
      usdt_recharge_enabled: true,
      payment_enabled: true,
      payment_balance_disabled: false,
      usdt_recharge_locales: ['en'],
    }
    const { sidebar } = await setup('/admin/dashboard')

    const englishEntry = sidebar.find('a[href="/usdt-recharge"]')
    expect(englishEntry.exists()).toBe(true)
    expect(englishEntry.text()).toContain('nav.usdtRecharge')
    const navHrefs = sidebar.findAll('.sidebar-nav a').map(link => link.attributes('href'))
    expect(navHrefs.indexOf('/usdt-recharge')).toBe(navHrefs.indexOf('/purchase') + 1)

    localeRef.value = 'zh'
    await flushPromises()
    expect(sidebar.find('a[href="/usdt-recharge"]').exists()).toBe(false)

    app.cachedPublicSettings = { ...app.cachedPublicSettings, usdt_recharge_locales: ['en', 'zh'] }
    await flushPromises()
    expect(sidebar.find('a[href="/usdt-recharge"]').exists()).toBe(true)
  })

  it('shows USDT recharge and order history even when the regular payment switch is disabled', async () => {
    app.cachedPublicSettings = {
      custom_menu_items: [],
      usdt_recharge_enabled: true,
      payment_enabled: false,
      payment_balance_disabled: true,
      usdt_recharge_locales: ['en'],
    }
    const { sidebar } = await setup('/admin/dashboard')
    expect(sidebar.find('a[href="/usdt-recharge"]').exists()).toBe(true)
    expect(sidebar.find('a[href="/orders"]').exists()).toBe(true)
  })

  it('keeps order history available even when the current locale hides USDT recharge', async () => {
    app.cachedPublicSettings = {
      custom_menu_items: [],
      usdt_recharge_enabled: true,
      payment_enabled: false,
      payment_balance_disabled: true,
      usdt_recharge_locales: ['zh'],
    }
    const { sidebar } = await setup('/admin/dashboard')
    expect(sidebar.find('a[href="/orders"]').exists()).toBe(true)
    expect(sidebar.find('a[href="/usdt-recharge"]').exists()).toBe(false)
  })

  it('shows admin order management when only USDT recharge is enabled', async () => {
    adminSettings.paymentManagementEnabled = true
    app.cachedPublicSettings = {
      custom_menu_items: [],
      usdt_recharge_enabled: true,
      payment_enabled: false,
      usdt_recharge_locales: ['en'],
    }
    const { sidebar } = await setup('/admin/orders')
    expect(sidebar.find('a[href="/admin/orders"]').exists()).toBe(true)
    expect(sidebar.find('a[href="/admin/orders/dashboard"]').exists()).toBe(true)
    // Subscription plans remain gated by the regular payment switch.
    expect(sidebar.find('a[href="/admin/orders/plans"]').exists()).toBe(false)
  })

  it('hides the standalone USDT recharge entry when the feature is disabled', async () => {
    app.cachedPublicSettings = {
      custom_menu_items: [],
      usdt_recharge_enabled: false,
      payment_enabled: false,
      payment_balance_disabled: false,
      usdt_recharge_locales: ['en'],
    }
    const { sidebar } = await setup('/admin/dashboard')
    expect(sidebar.find('a[href="/usdt-recharge"]').exists()).toBe(false)
    // Order history is always reachable for authenticated users.
    expect(sidebar.find('a[href="/orders"]').exists()).toBe(true)
  })
})
