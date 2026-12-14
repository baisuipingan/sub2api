/**
 * Application State Store
 * Manages global UI state including sidebar, loading indicators, and toast notifications
 */

import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import type {
  Toast,
  ToastType,
  PublicSettings,
  LocalizedString,
  LoginAgreementLocaleText,
  LoginAgreementI18n,
} from '@/types'
import { i18n } from '@/i18n'
import {
  checkUpdates as checkUpdatesAPI,
  type VersionInfo,
  type ReleaseInfo
} from '@/api/admin/system'
import { getPublicSettings as fetchPublicSettingsAPI } from '@/api/auth'

// 根据语言标记解析多语言译文：先精确匹配（忽略大小写），再按主语言前缀（如 en-US -> en）回退到原始默认值
function resolveLocalizedValue(
  i18nMap: LocalizedString | undefined,
  fallback: string,
  locale: string,
): string {
  if (!i18nMap || typeof i18nMap !== 'object') {
    return fallback
  }
  const normalized = locale.trim().toLowerCase()
  const base = normalized.split('-')[0]
  const candidates = normalized && base && base !== normalized ? [normalized, base] : [normalized || base]
  for (const cand of candidates) {
    if (!cand) continue
    for (const [k, v] of Object.entries(i18nMap)) {
      if (k.trim().toLowerCase() === cand && typeof v === 'string' && v.trim() !== '') {
        return v
      }
    }
  }
  return fallback
}

// 解析登录协议单文档的多语言对象
function resolveAgreementLocaleEntry(
  i18nMap: LoginAgreementI18n | undefined,
  locale: string,
): LoginAgreementLocaleText | undefined {
  if (!i18nMap || typeof i18nMap !== 'object') {
    return undefined
  }
  const normalized = locale.trim().toLowerCase()
  const base = normalized.split('-')[0]
  const candidates = normalized && base && base !== normalized ? [normalized, base] : [normalized || base]
  for (const cand of candidates) {
    if (!cand) continue
    for (const [k, v] of Object.entries(i18nMap)) {
      if (k.trim().toLowerCase() === cand && v && typeof v === 'object') {
        return v
      }
    }
  }
  return undefined
}

// 按目标语言本地化公开配置中的所有动态文案字段，返回新对象而不破坏原始 raw 数据
function localizePublicSettings(raw: PublicSettings, locale: string): PublicSettings {
  const localized: PublicSettings = {
    ...raw,
    site_subtitle: resolveLocalizedValue(raw.site_subtitle_i18n, raw.site_subtitle || '', locale),
    contact_info: resolveLocalizedValue(raw.contact_info_i18n, raw.contact_info || '', locale),
  }

  if (Array.isArray(raw.custom_menu_items)) {
    localized.custom_menu_items = raw.custom_menu_items.map((item) => ({
      ...item,
      label: resolveLocalizedValue(item.i18n, item.label, locale),
    }))
  }

  if (Array.isArray(raw.media_bar_items)) {
    localized.media_bar_items = raw.media_bar_items.map((item) => ({
      ...item,
      label: resolveLocalizedValue(item.i18n, item.label, locale),
    }))
  }

  if (Array.isArray(raw.login_agreement_documents)) {
    localized.login_agreement_documents = raw.login_agreement_documents.map((doc) => {
      const entry = resolveAgreementLocaleEntry(doc.i18n, locale)
      if (!entry) return { ...doc }
      return {
        ...doc,
        title: typeof entry.title === 'string' && entry.title.trim() !== '' ? entry.title : doc.title,
        content_md:
          typeof entry.content_md === 'string' && entry.content_md.trim() !== ''
            ? entry.content_md
            : doc.content_md,
      }
    })
  }

  return localized
}

export const useAppStore = defineStore('app', () => {
  // ==================== State ====================

  const sidebarCollapsed = ref<boolean>(false)
  const mobileOpen = ref<boolean>(false)
  const sidebarScrollTop = ref<number>(0)
  const loading = ref<boolean>(false)
  const toasts = ref<Toast[]>([])

  // Public settings cache state
  const publicSettingsLoaded = ref<boolean>(false)
  const publicSettingsLoading = ref<boolean>(false)
  const siteName = ref<string>('Sub2API')
  const siteLogo = ref<string>('')
  const siteVersion = ref<string>('')
  const contactInfo = ref<string>('')
  const apiBaseUrl = ref<string>('')
  const docUrl = ref<string>('')
  const cachedPublicSettings = ref<PublicSettings | null>(null)
  // 保存未本地化前的原始公开配置及来源，确保反复切换语言不丢失默认语言原文
  const rawPublicSettings = ref<PublicSettings | null>(null)
  const rawPublicSettingsSource = ref<'injected' | 'api' | null>(null)
  let publicSettingsRequest: Promise<PublicSettings | null> | null = null

  // Version cache state
  const versionLoaded = ref<boolean>(false)
  const versionLoading = ref<boolean>(false)
  const currentVersion = ref<string>('')
  const upstreamVersion = ref<string>('')
  const latestVersion = ref<string>('')
  const versionWarning = ref<string>('')
  const hasUpdate = ref<boolean>(false)
  const buildType = ref<string>('source')
  const releaseInfo = ref<ReleaseInfo | null>(null)
  let lastVersionCheck = 0
  const versionCacheTTL = 20 * 60 * 1000

  // Auto-incrementing ID for toasts
  let toastIdCounter = 0

  // ==================== Computed ====================

  const hasActiveToasts = computed(() => toasts.value.length > 0)
  const backendModeEnabled = computed(() => cachedPublicSettings.value?.backend_mode_enabled ?? false)

  const loadingCount = ref<number>(0)

  // ==================== Actions ====================

  /**
   * Toggle sidebar collapsed state
   */
  function toggleSidebar(): void {
    sidebarCollapsed.value = !sidebarCollapsed.value
  }

  /**
   * Set sidebar collapsed state explicitly
   * @param collapsed - Whether sidebar should be collapsed
   */
  function setSidebarCollapsed(collapsed: boolean): void {
    sidebarCollapsed.value = collapsed
  }

  /**
   * Toggle mobile sidebar open state
   */
  function toggleMobileSidebar(): void {
    mobileOpen.value = !mobileOpen.value
  }

  /**
   * Set mobile sidebar open state explicitly
   * @param open - Whether mobile sidebar should be open
   */
  function setMobileOpen(open: boolean): void {
    mobileOpen.value = open
  }

  /**
   * Set global loading state
   * @param isLoading - Whether app is in loading state
   */
  function setLoading(isLoading: boolean): void {
    if (isLoading) {
      loadingCount.value++
    } else {
      loadingCount.value = Math.max(0, loadingCount.value - 1)
    }
    loading.value = loadingCount.value > 0
  }

  /**
   * Show a toast notification
   * @param type - Type of toast (success, error, info, warning)
   * @param message - Toast message content
   * @param duration - Auto-dismiss duration in ms (undefined = no auto-dismiss)
   * @returns Toast ID for manual dismissal
   */
  function showToast(type: ToastType, message: string, duration?: number): string {
    const id = `toast-${++toastIdCounter}`
    const toast: Toast = {
      id,
      type,
      message,
      duration,
      startTime: duration !== undefined ? Date.now() : undefined
    }

    toasts.value.push(toast)

    // Auto-dismiss if duration is specified
    if (duration !== undefined) {
      setTimeout(() => {
        hideToast(id)
      }, duration)
    }

    return id
  }

  /**
   * Show a success toast
   * @param message - Success message
   * @param duration - Auto-dismiss duration in ms (default: 3000)
   */
  function showSuccess(message: string, duration: number = 3000): string {
    return showToast('success', message, duration)
  }

  /**
   * Show an error toast
   * @param message - Error message
   * @param duration - Auto-dismiss duration in ms (default: 5000)
   */
  function showError(message: string, duration: number = 5000): string {
    return showToast('error', message, duration)
  }

  /**
   * Show an info toast
   * @param message - Info message
   * @param duration - Auto-dismiss duration in ms (default: 3000)
   */
  function showInfo(message: string, duration: number = 3000): string {
    return showToast('info', message, duration)
  }

  /**
   * Show a warning toast
   * @param message - Warning message
   * @param duration - Auto-dismiss duration in ms (default: 4000)
   */
  function showWarning(message: string, duration: number = 4000): string {
    return showToast('warning', message, duration)
  }

  /**
   * Hide a specific toast by ID
   * @param id - Toast ID to hide
   */
  function hideToast(id: string): void {
    const index = toasts.value.findIndex((t) => t.id === id)
    if (index !== -1) {
      toasts.value.splice(index, 1)
    }
  }

  /**
   * Clear all toasts
   */
  function clearAllToasts(): void {
    toasts.value = []
  }

  /**
   * Execute an async operation with loading state
   * Automatically manages loading indicator
   * @param operation - Async operation to execute
   * @returns Promise resolving to operation result
   */
  async function withLoading<T>(operation: () => Promise<T>): Promise<T> {
    setLoading(true)
    try {
      return await operation()
    } finally {
      setLoading(false)
    }
  }

  /**
   * Execute an async operation with loading and error handling
   * Shows error toast on failure
   * @param operation - Async operation to execute
   * @param errorMessage - Custom error message (optional)
   * @returns Promise resolving to operation result or null on error
   */
  async function withLoadingAndError<T>(
    operation: () => Promise<T>,
    errorMessage?: string
  ): Promise<T | null> {
    setLoading(true)
    try {
      return await operation()
    } catch (error) {
      const message =
        errorMessage ||
        (error as { message?: string }).message ||
        i18n.global.t('common.unknownError')
      showError(message)
      return null
    } finally {
      setLoading(false)
    }
  }

  /**
   * Reset app state to defaults
   * Useful for cleanup or testing
   */
  function reset(): void {
    sidebarCollapsed.value = false
    loading.value = false
    loadingCount.value = 0
    toasts.value = []
  }

  // ==================== Version Management ====================

  /**
   * Fetch version info (uses cache unless force=true)
   * @param force - Force refresh from API
   */
  async function fetchVersion(force = false): Promise<VersionInfo | null> {
    // Return cached data if available and not forcing refresh
    if (versionLoaded.value && !force && Date.now() - lastVersionCheck < versionCacheTTL) {
      return {
        current_version: currentVersion.value,
        upstream_version: upstreamVersion.value || undefined,
        latest_version: latestVersion.value,
        has_update: hasUpdate.value,
        build_type: buildType.value,
        release_info: releaseInfo.value || undefined,
        warning: versionWarning.value || undefined,
        cached: true
      }
    }

    // Prevent duplicate requests
    if (versionLoading.value) {
      return null
    }

    versionLoading.value = true
    try {
      const data = await checkUpdatesAPI(force)
      currentVersion.value = data.current_version
      upstreamVersion.value = data.upstream_version || ''
      latestVersion.value = data.latest_version
      versionWarning.value = data.warning || ''
      hasUpdate.value = data.has_update
      buildType.value = data.build_type || 'source'
      releaseInfo.value = data.release_info || null
      versionLoaded.value = true
      lastVersionCheck = Date.now()
      return data
    } catch (error) {
      versionWarning.value = i18n.global.t('version.forkCheckFailed')
      console.error('Failed to fetch version:', error)
      return null
    } finally {
      versionLoading.value = false
    }
  }

  /**
   * Clear version cache (e.g., after update)
   */
  function clearVersionCache(): void {
    versionLoaded.value = false
    hasUpdate.value = false
    versionWarning.value = ''
  }

  // ==================== Public Settings Management ====================

  /**
   * 将公开配置应用到 store 状态，并按当前界面语言即时本地化动态字段
   */
  function applySettings(config: PublicSettings, source: 'injected' | 'api' = 'api'): void {
    // 保留未按语言覆盖前的原始结构到 window.__APP_CONFIG__ 与 rawPublicSettings
    rawPublicSettings.value = config
    rawPublicSettingsSource.value = source
    if (typeof window !== 'undefined') {
      window.__APP_CONFIG__ = { ...config }
    }
    const currentLocale = String(i18n.global.locale.value || 'en')
    const localized = localizePublicSettings(config, currentLocale)
    cachedPublicSettings.value = localized
    siteName.value = localized.site_name || 'Sub2API'
    siteLogo.value = localized.site_logo || ''
    siteVersion.value = localized.version || ''
    contactInfo.value = localized.contact_info || ''
    apiBaseUrl.value = localized.api_base_url || ''
    docUrl.value = localized.doc_url || ''
    publicSettingsLoaded.value = true
  }

  /**
   * Fetch public settings (uses cache unless force=true)
   * @param force - Force refresh from API
   */
  function fetchPublicSettings(force = false): Promise<PublicSettings | null> {
    // An active request always wins over cache/force semantics so every caller observes
    // the same refresh result and no older request can overwrite a newer one.
    if (publicSettingsRequest) {
      return publicSettingsRequest
    }

    // Check for injected config from server (eliminates flash)
    if (!publicSettingsLoaded.value && !force && window.__APP_CONFIG__) {
      applySettings(window.__APP_CONFIG__, 'injected')
      return Promise.resolve(cachedPublicSettings.value ? { ...cachedPublicSettings.value } : null)
    }

    // Return cached data if available and not forcing refresh
    if (publicSettingsLoaded.value && !force) {
      if (cachedPublicSettings.value) {
        return Promise.resolve({ ...cachedPublicSettings.value })
      }
      return Promise.resolve({
        registration_enabled: false,
        email_verify_enabled: false,
        force_email_on_third_party_signup: false,
        registration_email_suffix_whitelist: [],
        promo_code_enabled: true,
        password_reset_enabled: false,
        invitation_code_enabled: false,
        turnstile_enabled: false,
        turnstile_site_key: '',
        aliyun_captcha_enabled: false,
        aliyun_captcha_scene_id: '',
        aliyun_captcha_prefix: '',
        aliyun_captcha_region: 'cn',
        site_name: siteName.value,
        site_logo: siteLogo.value,
        site_subtitle: '',
        api_base_url: apiBaseUrl.value,
        contact_info: contactInfo.value,
        doc_url: docUrl.value,
        home_content: '',
        compact_home_enabled: false,
        hide_ccs_import_button: false,
        payment_enabled: false,
        table_default_page_size: 20,
        table_page_size_options: [10, 20, 50, 100],
        custom_menu_items: [],
        media_bar_enabled: false,
        media_bar_items: [],
        custom_endpoints: [],
        linuxdo_oauth_enabled: false,
        wechat_oauth_enabled: false,
        wechat_oauth_open_enabled: false,
        wechat_oauth_mp_enabled: false,
        wechat_oauth_mobile_enabled: false,
        oidc_oauth_enabled: false,
        oidc_oauth_provider_name: 'OIDC',
        github_oauth_enabled: false,
        google_oauth_enabled: false,
        backend_mode_enabled: false,
        passkey_enabled: false,
        version: siteVersion.value,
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
        risk_control_enabled: false,
        service_quota_enabled: false,
        affiliate_enabled: false,
        allow_user_view_error_requests: false,
        mcp_enabled: false,
      })
    }

    publicSettingsLoading.value = true
    let apiRequest: Promise<PublicSettings>
    try {
      apiRequest = fetchPublicSettingsAPI()
    } catch (error) {
      console.error('Failed to fetch public settings:', error)
      publicSettingsLoading.value = false
      return Promise.resolve(null)
    }

    const request = apiRequest
      .then((data) => {
        applySettings(data, 'api')
        return cachedPublicSettings.value ? { ...cachedPublicSettings.value } : data
      })
      .catch((error) => {
        console.error('Failed to fetch public settings:', error)
        return null
      })
      .finally(() => {
        if (publicSettingsRequest === request) {
          publicSettingsRequest = null
          publicSettingsLoading.value = false
        }
      })

    publicSettingsRequest = request
    return request
  }

  /**
   * Clear public settings cache
   */
  function clearPublicSettingsCache(): void {
    publicSettingsLoaded.value = false
    cachedPublicSettings.value = null
    rawPublicSettings.value = null
    rawPublicSettingsSource.value = null
  }

  /**
   * 根据目标语言重新本地化已加载的公开配置；若配置来自 API 响应（非 SSR 注入），在后台静默拉取最新译文
   */
  function relocalizePublicSettings(locale?: string): void {
    if (!rawPublicSettings.value) {
      return
    }
    const targetLocale = locale || String(i18n.global.locale.value || 'en')
    const localized = localizePublicSettings(rawPublicSettings.value, targetLocale)
    cachedPublicSettings.value = localized
    contactInfo.value = localized.contact_info || ''
    if (rawPublicSettingsSource.value === 'api') {
      void fetchPublicSettings(true)
    }
  }

  /**
   * Initialize settings from injected config (window.__APP_CONFIG__)
   * This is called synchronously before Vue app mounts to prevent flash
   * @returns true if config was found and applied, false otherwise
   */
  function initFromInjectedConfig(): boolean {
    if (window.__APP_CONFIG__) {
      applySettings(window.__APP_CONFIG__, 'injected')
      return true
    }
    return false
  }

  // ==================== Return Store API ====================

  return {
    // State
    sidebarCollapsed,
    mobileOpen,
    sidebarScrollTop,
    loading,
    toasts,

    // Public settings state
    publicSettingsLoaded,
    siteName,
    siteLogo,
    siteVersion,
    contactInfo,
    apiBaseUrl,
    docUrl,
    cachedPublicSettings,

    // Version state
    versionLoaded,
    versionLoading,
    currentVersion,
    upstreamVersion,
    latestVersion,
    versionWarning,
    hasUpdate,
    buildType,
    releaseInfo,

    // Computed
    hasActiveToasts,
    backendModeEnabled,

    // Actions
    toggleSidebar,
    setSidebarCollapsed,
    toggleMobileSidebar,
    setMobileOpen,
    setLoading,
    showToast,
    showSuccess,
    showError,
    showInfo,
    showWarning,
    hideToast,
    clearAllToasts,
    withLoading,
    withLoadingAndError,
    reset,

    // Version actions
    fetchVersion,
    clearVersionCache,

    // Public settings actions
    fetchPublicSettings,
    clearPublicSettingsCache,
    initFromInjectedConfig,
    relocalizePublicSettings
  }
})
