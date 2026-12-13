import { readonly, ref } from 'vue'

/** 主题偏好：浅色、深色或跟随系统 */
export type ThemePreference = 'system' | 'light' | 'dark'

/** 主题图标名称（对应 Icon.vue 中的图标键） */
export type ThemeIconName = 'monitor' | 'sun' | 'moon'

export const THEME_STORAGE_KEY = 'theme'
export const THEME_SWITCHING_CLASS = 'theme-switching'

const DARK_MEDIA_QUERY = '(prefers-color-scheme: dark)'

const themePreference = ref<ThemePreference>('system')
const isDark = ref<boolean>(false)

let initialized = false
let mediaQueryList: MediaQueryList | null = null
let mediaListener: ((event: MediaQueryListEvent) => void) | null = null
let storageListener: ((event: StorageEvent) => void) | null = null
let switchRaf1: number | null = null
let switchRaf2: number | null = null
let switchTimer: ReturnType<typeof setTimeout> | null = null

/**
 * 规范化主题偏好值：
 * 仅保留明确的 'light' 和 'dark'，未设置、空值、'system' 或旧的非法值一律按跟随系统处理。
 */
export function normalizeThemePreference(raw: string | null | undefined): ThemePreference {
  if (raw === 'light' || raw === 'dark') {
    return raw
  }
  return 'system'
}

/** 获取三态循环的下一个偏好：跟随系统 → 浅色 → 深色 → 跟随系统 */
export function nextThemePreference(current: ThemePreference): ThemePreference {
  if (current === 'system') return 'light'
  if (current === 'light') return 'dark'
  return 'system'
}

/** 根据当前主题偏好返回对应图标名（用于下拉菜单选项） */
export function themeIconName(preference: ThemePreference): ThemeIconName {
  if (preference === 'light') return 'sun'
  if (preference === 'dark') return 'moon'
  return 'monitor'
}

/** 根据当前实际生效的明暗状态返回触发按钮图标（跟随系统时也直白展示太阳/月亮，避免电脑图标引起歧义） */
export function resolvedThemeIconName(dark: boolean): 'sun' | 'moon' {
  return dark ? 'moon' : 'sun'
}

/** 根据当前主题偏好返回模式名称的 i18n 键 */
export function themeModeI18nKey(preference: ThemePreference): 'nav.lightMode' | 'nav.darkMode' | 'nav.systemMode' {
  if (preference === 'light') return 'nav.lightMode'
  if (preference === 'dark') return 'nav.darkMode'
  return 'nav.systemMode'
}

/** 根据当前主题偏好返回三态循环下一次切换提示的 i18n 键 */
export function nextThemeSwitchI18nKey(
  preference: ThemePreference,
): 'home.switchToLight' | 'home.switchToDark' | 'home.switchToSystem' {
  const next = nextThemePreference(preference)
  if (next === 'light') return 'home.switchToLight'
  if (next === 'dark') return 'home.switchToDark'
  return 'home.switchToSystem'
}

function readStoredPreference(): ThemePreference {
  if (typeof window === 'undefined') return 'system'
  try {
    return normalizeThemePreference(window.localStorage.getItem(THEME_STORAGE_KEY))
  } catch {
    return 'system'
  }
}

function writeStoredPreference(preference: ThemePreference): void {
  if (typeof window === 'undefined') return
  try {
    window.localStorage.setItem(THEME_STORAGE_KEY, preference)
  } catch {
    // 浏览器隐私模式等场景下本地存储不可用时，保留内存中的主题状态
  }
}

function getSystemPrefersDark(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
    return false
  }
  return window.matchMedia(DARK_MEDIA_QUERY).matches
}

function clearThemeSwitchLock(): void {
  if (typeof window !== 'undefined' && typeof window.cancelAnimationFrame === 'function') {
    if (switchRaf1 !== null) window.cancelAnimationFrame(switchRaf1)
    if (switchRaf2 !== null) window.cancelAnimationFrame(switchRaf2)
  }
  if (switchTimer !== null) clearTimeout(switchTimer)
  switchRaf1 = null
  switchRaf2 = null
  switchTimer = null
}

/**
 * 冻结全站 CSS transition 并原子执行主题类切换，
 * 确保主干、表格行、按钮与浮层在同一合成帧完成切色，避免黑白交错闪烁。
 */
export function runWithThemeTransitionFreeze(apply: () => void): void {
  if (typeof document === 'undefined') {
    apply()
    return
  }
  const root = document.documentElement
  clearThemeSwitchLock()
  root.classList.add(THEME_SWITCHING_CLASS)
  apply()
  if (typeof window !== 'undefined' && typeof window.getComputedStyle === 'function') {
    // 强制在禁用了 transition 的当前帧完成样式重算
    void window.getComputedStyle(root).opacity
  }
  const unlock = () => {
    switchRaf1 = null
    switchRaf2 = null
    switchTimer = null
    root.classList.remove(THEME_SWITCHING_CLASS)
  }
  if (typeof window !== 'undefined' && typeof window.requestAnimationFrame === 'function') {
    switchRaf1 = window.requestAnimationFrame(() => {
      switchRaf1 = null
      switchRaf2 = window.requestAnimationFrame(unlock)
    })
  } else {
    switchTimer = setTimeout(unlock, 0)
  }
}

function applyResolvedTheme(preference: ThemePreference): void {
  const dark = preference === 'dark' || (preference === 'system' && getSystemPrefersDark())
  isDark.value = dark
  if (typeof document !== 'undefined') {
    const root = document.documentElement
    if (root.classList.contains('dark') === dark) return
    runWithThemeTransitionFreeze(() => {
      root.classList.toggle('dark', dark)
    })
  }
}

function detachListeners(): void {
  if (mediaQueryList && mediaListener) {
    if (typeof mediaQueryList.removeEventListener === 'function') {
      mediaQueryList.removeEventListener('change', mediaListener)
    } else if (typeof mediaQueryList.removeListener === 'function') {
      mediaQueryList.removeListener(mediaListener)
    }
  }
  mediaQueryList = null
  mediaListener = null

  if (typeof window !== 'undefined' && storageListener) {
    window.removeEventListener('storage', storageListener)
  }
  storageListener = null
}

function attachListeners(): void {
  if (typeof window === 'undefined') return

  if (!mediaListener && typeof window.matchMedia === 'function') {
    const mql = window.matchMedia(DARK_MEDIA_QUERY)
    const onMediaChange = () => {
      if (themePreference.value === 'system') {
        applyResolvedTheme('system')
      }
    }
    if (typeof mql.addEventListener === 'function') {
      mql.addEventListener('change', onMediaChange)
    } else if (typeof mql.addListener === 'function') {
      mql.addListener(onMediaChange)
    }
    mediaQueryList = mql
    mediaListener = onMediaChange
  }

  if (!storageListener) {
    const onStorage = (event: StorageEvent) => {
      if (event.key !== null && event.key !== THEME_STORAGE_KEY) return
      const next = normalizeThemePreference(event.newValue)
      themePreference.value = next
      applyResolvedTheme(next)
    }
    window.addEventListener('storage', onStorage)
    storageListener = onStorage
  }
}

/**
 * 首屏初始化主题并挂载系统主题变更监听。
 * 可安全重复调用（重复调用会重新同步当前存储值与系统主题）。
 */
export function initTheme(): void {
  const preference = readStoredPreference()
  themePreference.value = preference
  applyResolvedTheme(preference)
  attachListeners()
  initialized = true
}

/** 设置主题偏好并持久化，立即应用到页面 */
export function setThemePreference(preference: ThemePreference): void {
  const normalized = normalizeThemePreference(preference)
  themePreference.value = normalized
  writeStoredPreference(normalized)
  applyResolvedTheme(normalized)
  attachListeners()
  initialized = true
}

/** 三态循环切换主题：跟随系统 → 浅色 → 深色 → 跟随系统 */
export function cycleThemePreference(): ThemePreference {
  const next = nextThemePreference(themePreference.value)
  setThemePreference(next)
  return next
}

/** 全站统一主题组合式函数 */
export function useTheme() {
  if (!initialized) {
    initTheme()
  }
  return {
    themePreference: readonly(themePreference),
    isDark: readonly(isDark),
    setThemePreference,
    cycleThemePreference,
    initTheme,
  }
}

/** 仅供单元测试在用例间重置模块单例与监听器 */
export function resetThemeForTesting(): void {
  detachListeners()
  clearThemeSwitchLock()
  if (typeof document !== 'undefined') {
    document.documentElement.classList.remove(THEME_SWITCHING_CLASS)
  }
  initialized = false
  themePreference.value = 'system'
  isDark.value = false
}
