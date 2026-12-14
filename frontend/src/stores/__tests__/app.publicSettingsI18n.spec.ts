import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useAppStore } from '@/stores/app'
import { getPublicSettings } from '@/api/auth'
import { i18n } from '@/i18n'
import type { PublicSettings } from '@/types'

function createPublicSettings(overrides: Partial<PublicSettings> = {}): PublicSettings {
  return {
    registration_enabled: false,
    email_verify_enabled: false,
    force_email_on_third_party_signup: false,
    registration_email_suffix_whitelist: [],
    promo_code_enabled: true,
    password_reset_enabled: false,
    invitation_code_enabled: false,
    turnstile_enabled: false,
    turnstile_site_key: '',
    site_name: 'MiloRouter',
    site_logo: '',
    site_subtitle: '让每一次连接，都找到更好的路径',
    site_subtitle_i18n: {
      en: 'A better route for every connection',
    },
    api_base_url: '',
    contact_info: '联系客服：support@zh',
    contact_info_i18n: {
      en: 'Support: support@en',
    },
    doc_url: '',
    home_content: '',
    compact_home_enabled: false,
    hide_ccs_import_button: false,
    payment_enabled: false,
    risk_control_enabled: false,
    table_default_page_size: 20,
    table_page_size_options: [10, 20, 50, 100],
    custom_menu_items: [
      {
        id: 'menu-1',
        label: '状态页',
        i18n: { en: 'Status' },
        icon_svg: '',
        url: 'https://status.example.com',
        visibility: 'user',
        sort_order: 1,
      },
    ],
    media_bar_items: [
      {
        id: 'media-1',
        icon: 'github',
        label: '开源仓库',
        i18n: { en: 'GitHub Repo' },
        url: 'https://github.com/example/repo',
        sort_order: 1,
      },
    ],
    login_agreement_documents: [
      {
        id: 'tos',
        title: '服务条款',
        content_md: '中文条款正文',
        i18n: {
          en: {
            title: 'Terms of Service',
            content_md: 'English terms content',
          },
        },
      },
    ],
    custom_endpoints: [],
    linuxdo_oauth_enabled: false,
    wechat_oauth_enabled: false,
    oidc_oauth_enabled: false,
    oidc_oauth_provider_name: 'OIDC',
    github_oauth_enabled: false,
    google_oauth_enabled: false,
    backend_mode_enabled: false,
    version: '0.2.29',
    balance_low_notify_enabled: false,
    account_quota_notify_enabled: false,
    balance_low_notify_threshold: 0,
    channel_monitor_enabled: true,
    channel_monitor_default_interval_seconds: 60,
    available_channels_enabled: false,
    subscription_enabled: true,
    payment_balance_disabled: false,
    model_plaza_enabled: false,
    model_plaza_require_auth: false,
    plugin_management_enabled: false,
    service_quota_enabled: false,
    affiliate_enabled: false,
    ...overrides,
  }
}

vi.mock('@/api/admin/system', () => ({
  checkUpdates: vi.fn(),
}))

vi.mock('@/api/auth', () => ({
  getPublicSettings: vi.fn(),
}))

describe('useAppStore 公开配置多语言本地化', () => {
  const originalLocale = i18n.global.locale.value

  beforeEach(() => {
    setActivePinia(createPinia())
    localStorage.clear()
    vi.mocked(getPublicSettings).mockReset()
    delete (window as any).__APP_CONFIG__
  })

  afterEach(() => {
    i18n.global.locale.value = originalLocale
    localStorage.clear()
    delete (window as any).__APP_CONFIG__
  })

  it('首屏从 window.__APP_CONFIG__ 注入且当前语言为 en 时立即本地化全部动态字段', async () => {
    i18n.global.locale.value = 'en'
    window.__APP_CONFIG__ = createPublicSettings()

    const store = useAppStore()
    expect(store.initFromInjectedConfig()).toBe(true)

    expect(store.cachedPublicSettings?.site_subtitle).toBe('A better route for every connection')
    expect(store.cachedPublicSettings?.contact_info).toBe('Support: support@en')
    expect(store.contactInfo).toBe('Support: support@en')
    expect(store.cachedPublicSettings?.custom_menu_items?.[0]?.label).toBe('Status')
    expect(store.cachedPublicSettings?.media_bar_items?.[0]?.label).toBe('GitHub Repo')
    expect(store.cachedPublicSettings?.login_agreement_documents?.[0]?.title).toBe('Terms of Service')
    expect(store.cachedPublicSettings?.login_agreement_documents?.[0]?.content_md).toBe('English terms content')

    // fetchPublicSettings 命中注入缓存时应直接返回本地化后的配置，不发网络请求
    const result = await store.fetchPublicSettings()
    expect(result?.site_subtitle).toBe('A better route for every connection')
    expect(getPublicSettings).not.toHaveBeenCalled()
  })

  it('语言在 zh 与 en 之间往返切换时，即使未单独填写 zh 译文也能无损回退默认中文且不发请求', () => {
    i18n.global.locale.value = 'zh'
    window.__APP_CONFIG__ = createPublicSettings()

    const store = useAppStore()
    store.initFromInjectedConfig()
    expect(store.cachedPublicSettings?.site_subtitle).toBe('让每一次连接，都找到更好的路径')
    expect(store.cachedPublicSettings?.custom_menu_items?.[0]?.label).toBe('状态页')

    // 切到英文
    i18n.global.locale.value = 'en'
    store.relocalizePublicSettings('en')
    expect(store.cachedPublicSettings?.site_subtitle).toBe('A better route for every connection')
    expect(store.cachedPublicSettings?.contact_info).toBe('Support: support@en')
    expect(store.contactInfo).toBe('Support: support@en')
    expect(store.cachedPublicSettings?.custom_menu_items?.[0]?.label).toBe('Status')

    // 切回中文：因为保留了 rawPublicSettings，应能无损还原默认中文且注入态不触发额外 XHR
    i18n.global.locale.value = 'zh'
    store.relocalizePublicSettings('zh')
    expect(store.cachedPublicSettings?.site_subtitle).toBe('让每一次连接，都找到更好的路径')
    expect(store.cachedPublicSettings?.contact_info).toBe('联系客服：support@zh')
    expect(store.contactInfo).toBe('联系客服：support@zh')
    expect(store.cachedPublicSettings?.custom_menu_items?.[0]?.label).toBe('状态页')
    expect(getPublicSettings).not.toHaveBeenCalled()
  })

  it('配置来源为 API 响应时，切换语言会触发后台静默刷新以获取对应语言文本', async () => {
    i18n.global.locale.value = 'en'
    vi.mocked(getPublicSettings).mockResolvedValue(createPublicSettings())

    const store = useAppStore()
    await store.fetchPublicSettings()
    expect(getPublicSettings).toHaveBeenCalledTimes(1)
    expect(store.cachedPublicSettings?.site_subtitle).toBe('A better route for every connection')

    i18n.global.locale.value = 'zh'
    store.relocalizePublicSettings('zh')
    expect(getPublicSettings).toHaveBeenCalledTimes(2)
  })
})
