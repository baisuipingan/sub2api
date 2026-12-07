import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { reactive } from 'vue'
import AppHeader from '../AppHeader.vue'
import { THEME_STORAGE_KEY, resetThemeForTesting } from '@/composables/useTheme'

const app = reactive({
  mobileOpen: false,
  docUrl: '',
  cachedPublicSettings: null,
  toggleMobileSidebar: vi.fn(),
})

const auth = reactive({
  user: { id: 1, role: 'user', email: 'test@example.com' },
  isAdmin: false,
})

vi.mock('@/stores', () => ({
  useAppStore: () => app,
  useAuthStore: () => auth,
}))

vi.mock('@/stores/adminSettings', () => ({
  useAdminSettingsStore: () => ({ customMenuItems: [] }),
}))

vi.mock('@/utils/featureFlags', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/utils/featureFlags')>()),
  isFeatureFlagEnabled: () => false,
}))

async function mountHeader(locale: 'zh' | 'en' = 'zh') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/dashboard', name: 'Dashboard', component: { template: '<div />' } }],
  })
  await router.push('/dashboard')
  await router.isReady()

  const i18n = createI18n({
    legacy: false,
    locale,
    messages: {
      zh: {
        common: { toggleMenu: '切换菜单' },
        nav: {
          theme: '主题',
          lightMode: '浅色模式',
          darkMode: '深色模式',
          systemMode: '跟随系统',
          docs: '文档',
          modelPlaza: '模型广场',
          workbench: '工作台',
          workbenchManagement: '工作台管理',
        },
      },
      en: {
        common: { toggleMenu: 'Toggle menu' },
        nav: {
          theme: 'Theme',
          lightMode: 'Light Mode',
          darkMode: 'Dark Mode',
          systemMode: 'System',
          docs: 'Docs',
          modelPlaza: 'Model Plaza',
          workbench: 'Workbench',
          workbenchManagement: 'Workbench Management',
        },
      },
    },
  })

  return mount(AppHeader, {
    global: {
      plugins: [router, i18n],
      stubs: {
        LocaleSwitcher: true,
        AnnouncementBell: true,
        SubscriptionProgressMini: true,
        Icon: {
          props: ['name', 'size'],
          template: '<span class="icon-stub" :data-icon="name" />',
        },
      },
    },
  })
}

describe('AppHeader 主题三选一菜单', () => {
  beforeEach(() => {
    localStorage.clear()
    document.documentElement.classList.remove('dark')
    resetThemeForTesting()
    vi.stubGlobal(
      'matchMedia',
      vi.fn(() => ({
        matches: false,
        media: '(prefers-color-scheme: dark)',
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        addListener: vi.fn(),
        removeListener: vi.fn(),
      })),
    )
  })

  afterEach(() => {
    resetThemeForTesting()
    vi.unstubAllGlobals()
  })

  it('默认处于跟随系统态，顶栏按钮按当前明暗显示 sun/moon 图标且菜单包含三态选项', async () => {
    const wrapper = await mountHeader('zh')
    const trigger = wrapper.get('.oxa-tool-menu > button.oxa-tool')

    expect(trigger.get('.icon-stub').attributes('data-icon')).toBe('sun')
    expect(trigger.attributes('aria-label')).toContain('跟随系统')
    expect(trigger.attributes('aria-label')).toContain('浅色模式')

    await trigger.trigger('click')
    const items = wrapper.findAll('.oxa-pop button')
    expect(items).toHaveLength(3)
    expect(items.map((item) => item.text())).toEqual(['浅色模式', '深色模式', '跟随系统'])
    expect(items[2].get('.icon-stub').attributes('data-icon')).toBe('monitor')
    expect(items[2].classes()).toContain('is-on')

    // 切换到深色模式
    await items[1].trigger('click')
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark')
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    expect(trigger.get('.icon-stub').attributes('data-icon')).toBe('moon')
    expect(trigger.attributes('aria-label')).toContain('深色模式')

    // 再切回跟随系统（当前系统为浅色，按钮直观展示太阳图标）
    await trigger.trigger('click')
    await wrapper.findAll('.oxa-pop button')[2].trigger('click')
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('system')
    expect(document.documentElement.classList.contains('dark')).toBe(false)
    expect(trigger.get('.icon-stub').attributes('data-icon')).toBe('sun')
  })

  it('系统为深色时跟随系统态顶栏按钮显示 moon 图标', async () => {
    vi.stubGlobal(
      'matchMedia',
      vi.fn(() => ({
        matches: true,
        media: '(prefers-color-scheme: dark)',
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        addListener: vi.fn(),
        removeListener: vi.fn(),
      })),
    )
    const wrapper = await mountHeader('zh')
    const trigger = wrapper.get('.oxa-tool-menu > button.oxa-tool')
    expect(trigger.get('.icon-stub').attributes('data-icon')).toBe('moon')
    expect(trigger.attributes('aria-label')).toContain('跟随系统')
    expect(trigger.attributes('aria-label')).toContain('深色模式')
  })

  it('英文环境下跟随系统文案为 System', async () => {
    const wrapper = await mountHeader('en')
    const trigger = wrapper.get('.oxa-tool-menu > button.oxa-tool')
    await trigger.trigger('click')

    const items = wrapper.findAll('.oxa-pop button')
    expect(items[2].text()).toBe('System')
  })
})
