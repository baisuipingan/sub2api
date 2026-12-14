import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import HomeDashboardShowcase from '../HomeDashboardShowcase.vue'

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key }),
  }
})

function mountShowcase(props: { siteName: string; siteLogo?: string; apiBaseUrl?: string }) {
  return mount(HomeDashboardShowcase, {
    props: {
      siteName: props.siteName,
      siteLogo: props.siteLogo ?? '',
      apiBaseUrl: props.apiBaseUrl,
    },
    global: {
      stubs: {
        Icon: { template: '<span />' },
        UserDashboardStats: { template: '<div />' },
        UserDashboardCharts: { template: '<div />' },
        UserDashboardRecentUsage: { template: '<div />' },
        UserDashboardWallet: { template: '<div />' },
        UserDashboardQuickActions: { template: '<div />' },
      },
    },
  })
}

describe('HomeDashboardShowcase 品牌对齐与版本号清理', () => {
  const originalLocation = window.location

  afterEach(() => {
    Object.defineProperty(window, 'location', {
      value: originalLocation,
      configurable: true,
    })
  })

  it('不展示版本号且绝不硬编码 dev@hahacode.com', () => {
    const wrapper = mountShowcase({
      siteName: 'MiloRouter',
      apiBaseUrl: 'https://api.milorouter.com',
    })

    expect(wrapper.text()).not.toContain('v0.2.29')
    expect(wrapper.text()).not.toContain('dev@hahacode.com')
    expect(wrapper.text()).toContain('MiloRouter')
    expect(wrapper.text()).toContain('dev@milorouter.com')
  })

  it('当前访问域名为正式域名时优先剥离 www/api 前缀推导演示邮箱', () => {
    Object.defineProperty(window, 'location', {
      value: { ...originalLocation, hostname: 'www.milorouter.com' },
      configurable: true,
    })

    const wrapper = mountShowcase({
      siteName: '其他站点',
      apiBaseUrl: 'https://api.other.example.org',
    })

    expect(wrapper.text()).toContain('dev@milorouter.com')
  })

  it('无独立访问域名与 apiBaseUrl 时使用英文站点名推导，纯中文站点名回退 dev@example.com', () => {
    const enWrapper = mountShowcase({ siteName: 'Acme Gateway' })
    expect(enWrapper.text()).toContain('dev@acmegateway.com')

    const zhWrapper = mountShowcase({ siteName: '纯中文网关' })
    expect(zhWrapper.text()).toContain('dev@example.com')
  })
})
