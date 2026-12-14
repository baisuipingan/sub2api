import { createI18n } from 'vue-i18n'

type LocaleCode = 'en' | 'zh'
export type LocaleNamespace = 'admin' | 'workbench'

type LocaleMessages = Record<string, any>

const LOCALE_KEY = 'sub2api_locale'
const DEFAULT_LOCALE: LocaleCode = 'en'

// 首屏仅加载核心语言包（含共用子域），管理端与工作台词条随路由按需动态合入
const coreLocaleLoaders: Record<LocaleCode, () => Promise<{ default: LocaleMessages }>> = {
  en: () => import('./locales/en/core'),
  zh: () => import('./locales/zh/core')
}

const namespaceLoaders: Record<LocaleCode, Record<LocaleNamespace, () => Promise<{ default: LocaleMessages }>>> = {
  en: {
    admin: () => import('./locales/en/adminBundle'),
    workbench: () => import('./locales/en/workbenchBundle')
  },
  zh: {
    admin: () => import('./locales/zh/adminBundle'),
    workbench: () => import('./locales/zh/workbenchBundle')
  }
}

function isLocaleCode(value: string): value is LocaleCode {
  return value === 'en' || value === 'zh'
}

/** 规范化任意语言标记（如 zh-CN / en-US / ZH → 'zh' | 'en'），不支持则返回 null */
function normalizeLocaleTag(raw: string | null | undefined): LocaleCode | null {
  if (!raw) return null
  const normalized = raw.trim().toLowerCase()
  if (normalized.startsWith('zh')) return 'zh'
  if (normalized.startsWith('en')) return 'en'
  return null
}

function readStoredLocale(): LocaleCode | null {
  if (typeof window === 'undefined') return null
  try {
    const saved = window.localStorage.getItem(LOCALE_KEY)
    return saved && isLocaleCode(saved) ? saved : null
  } catch {
    return null
  }
}

function writeStoredLocale(locale: LocaleCode): void {
  if (typeof window === 'undefined') return
  try {
    window.localStorage.setItem(LOCALE_KEY, locale)
  } catch {
    // 隐私模式或受限沙盒下忽略持久化失败
  }
}

function readQueryLocale(): LocaleCode | null {
  if (typeof window === 'undefined') return null
  try {
    const raw = new URLSearchParams(window.location.search).get('lang')
    return normalizeLocaleTag(raw)
  } catch {
    return null
  }
}

/** 解析初始界面语言：URL ?lang 参数 > 本地存储记录 > 浏览器语言（仅 zh* 进中文，其余回退英文） */
export function resolveInitialLocale(): LocaleCode {
  const queryLocale = readQueryLocale()
  if (queryLocale) {
    writeStoredLocale(queryLocale)
    return queryLocale
  }

  const saved = readStoredLocale()
  if (saved) {
    return saved
  }

  if (typeof navigator !== 'undefined') {
    const rawLang = navigator.language || navigator.languages?.[0] || ''
    if (normalizeLocaleTag(rawLang) === 'zh') {
      return 'zh'
    }
  }

  return DEFAULT_LOCALE
}

function getDefaultLocale(): LocaleCode {
  return resolveInitialLocale()
}

export const i18n = createI18n({
  legacy: false,
  locale: getDefaultLocale(),
  fallbackLocale: DEFAULT_LOCALE,
  messages: {},
  // 禁用 HTML 消息警告 - 引导步骤使用富文本内容（driver.js 支持 HTML）
  // 这些内容是内部定义的，不存在 XSS 风险
  warnHtmlMessage: false
})

const loadedCoreLocales = new Set<LocaleCode>()
const inflightCoreLoads = new Map<LocaleCode, Promise<void>>()
const activeNamespaces = new Set<LocaleNamespace>()
const loadedNamespaces = new Set<string>()
const inflightNamespaceLoads = new Map<string, Promise<void>>()

async function loadCoreMessages(locale: LocaleCode): Promise<void> {
  if (loadedCoreLocales.has(locale)) {
    return
  }
  const existing = inflightCoreLoads.get(locale)
  if (existing) {
    return existing
  }

  const task = coreLocaleLoaders[locale]()
    .then((module) => {
      // 使用 mergeLocaleMessage，避免先合入按需命名空间后再加载核心包时覆盖掉嵌套键
      i18n.global.mergeLocaleMessage(locale, module.default)
      loadedCoreLocales.add(locale)
    })
    .finally(() => {
      inflightCoreLoads.delete(locale)
    })
  inflightCoreLoads.set(locale, task)
  return task
}

export async function ensureLocaleNamespace(ns: LocaleNamespace, locale?: LocaleCode): Promise<void> {
  activeNamespaces.add(ns)
  const target: LocaleCode = locale && isLocaleCode(locale) ? locale : getLocale()
  const key = `${target}:${ns}`
  if (loadedNamespaces.has(key)) {
    return
  }

  const existing = inflightNamespaceLoads.get(key)
  if (existing) {
    return existing
  }

  const task = namespaceLoaders[target][ns]()
    .then((module) => {
      i18n.global.mergeLocaleMessage(target, module.default)
      loadedNamespaces.add(key)
    })
    .finally(() => {
      inflightNamespaceLoads.delete(key)
    })
  inflightNamespaceLoads.set(key, task)
  return task
}

export async function loadLocaleMessages(locale: LocaleCode): Promise<void> {
  await loadCoreMessages(locale)
  if (activeNamespaces.size > 0) {
    await Promise.all([...activeNamespaces].map((ns) => ensureLocaleNamespace(ns, locale)))
  }
}

export async function initI18n(): Promise<void> {
  const current = getLocale()
  await loadLocaleMessages(current)
  document.documentElement.setAttribute('lang', current)
}

export async function setLocale(locale: string): Promise<void> {
  if (!isLocaleCode(locale)) {
    return
  }

  await loadLocaleMessages(locale)
  i18n.global.locale.value = locale
  writeStoredLocale(locale)
  document.documentElement.setAttribute('lang', locale)

  // 同步更新浏览器页签标题，使其跟随语言切换
  const { resolveRouteDocumentTitle } = await import('@/router/title')
  const { default: router } = await import('@/router')
  const { useAppStore } = await import('@/stores/app')
  const { useAuthStore } = await import('@/stores/auth')
  const { useAdminSettingsStore } = await import('@/stores/adminSettings')
  const route = router.currentRoute.value
  const appStore = useAppStore()
  // 切换语言后同步重新本地化公开配置中的动态文案（站点副标题、联系方式、自定义菜单等）
  appStore.relocalizePublicSettings(locale)
  const authStore = useAuthStore()
  const adminSettingsStore = useAdminSettingsStore()
  const customMenuItems = [
    ...(appStore.cachedPublicSettings?.custom_menu_items ?? []),
    ...(authStore.isAdmin ? adminSettingsStore.customMenuItems : []),
  ]
  document.title = resolveRouteDocumentTitle(route, appStore.siteName, customMenuItems)
}

export function getLocale(): LocaleCode {
  const current = i18n.global.locale.value
  return isLocaleCode(current) ? current : DEFAULT_LOCALE
}

export const availableLocales = [
  { code: 'en', name: 'English', flag: '🇺🇸' },
  { code: 'zh', name: '中文', flag: '🇨🇳' }
] as const

export default i18n
