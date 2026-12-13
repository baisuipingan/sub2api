import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  THEME_STORAGE_KEY,
  THEME_SWITCHING_CLASS,
  cycleThemePreference,
  initTheme,
  normalizeThemePreference,
  resetThemeForTesting,
  setThemePreference,
  themeIconName,
  resolvedThemeIconName,
  useTheme,
} from '../useTheme'

type MediaChangeHandler = (event: MediaQueryListEvent) => void

function createMatchMediaMock(initialDark: boolean) {
  let matches = initialDark
  const listeners = new Set<MediaChangeHandler>()

  const mql = {
    media: '(prefers-color-scheme: dark)',
    get matches() {
      return matches
    },
    onchange: null,
    addEventListener: vi.fn((event: string, cb: MediaChangeHandler) => {
      if (event === 'change') listeners.add(cb)
    }),
    removeEventListener: vi.fn((event: string, cb: MediaChangeHandler) => {
      if (event === 'change') listeners.delete(cb)
    }),
    addListener: vi.fn(),
    removeListener: vi.fn(),
    dispatchEvent: vi.fn(),
  } as unknown as MediaQueryList

  const setSystemDark = (dark: boolean) => {
    matches = dark
    const event = { matches: dark, media: mql.media } as MediaQueryListEvent
    listeners.forEach((cb) => cb(event))
  }

  vi.stubGlobal(
    'matchMedia',
    vi.fn(() => mql),
  )

  return { mql, setSystemDark }
}

describe('useTheme', () => {
  beforeEach(() => {
    localStorage.clear()
    document.documentElement.classList.remove('dark')
    resetThemeForTesting()
  })

  afterEach(() => {
    resetThemeForTesting()
    vi.unstubAllGlobals()
  })

  it('将未设置、空值和非 light/dark 的旧值统一按跟随系统处理', () => {
    expect(normalizeThemePreference(null)).toBe('system')
    expect(normalizeThemePreference(undefined)).toBe('system')
    expect(normalizeThemePreference('')).toBe('system')
    expect(normalizeThemePreference('system')).toBe('system')
    expect(normalizeThemePreference('auto')).toBe('system')
    expect(normalizeThemePreference('light')).toBe('light')
    expect(normalizeThemePreference('dark')).toBe('dark')

    createMatchMediaMock(true)
    localStorage.setItem(THEME_STORAGE_KEY, 'legacy-auto')
    initTheme()

    const { themePreference, isDark } = useTheme()
    expect(themePreference.value).toBe('system')
    expect(isDark.value).toBe(true)
    expect(document.documentElement.classList.contains('dark')).toBe(true)
  })

  it('选中跟随系统后实时响应系统主题切换，显式浅色/深色不受系统影响', () => {
    const { setSystemDark } = createMatchMediaMock(false)
    initTheme()

    const { themePreference, isDark } = useTheme()
    expect(themePreference.value).toBe('system')
    expect(isDark.value).toBe(false)
    expect(document.documentElement.classList.contains('dark')).toBe(false)

    // 系统切到深色，页面实时变深色
    setSystemDark(true)
    expect(isDark.value).toBe(true)
    expect(document.documentElement.classList.contains('dark')).toBe(true)

    // 显式切到浅色后，系统再怎么变都不应覆盖
    setThemePreference('light')
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light')
    expect(isDark.value).toBe(false)
    expect(document.documentElement.classList.contains('dark')).toBe(false)

    setSystemDark(false)
    setSystemDark(true)
    expect(isDark.value).toBe(false)
    expect(document.documentElement.classList.contains('dark')).toBe(false)

    // 切回跟随系统后立即同步当前系统深色并继续监听
    setThemePreference('system')
    expect(isDark.value).toBe(true)
    expect(document.documentElement.classList.contains('dark')).toBe(true)

    setSystemDark(false)
    expect(isDark.value).toBe(false)
    expect(document.documentElement.classList.contains('dark')).toBe(false)
  })

  it('三态循环按 跟随系统 → 浅色 → 深色 → 跟随系统 依次切换并映射正确图标', () => {
    createMatchMediaMock(true)
    initTheme()

    const { themePreference, isDark } = useTheme()
    expect(themePreference.value).toBe('system')
    expect(themeIconName(themePreference.value)).toBe('monitor')
    expect(resolvedThemeIconName(isDark.value)).toBe('moon')
    expect(isDark.value).toBe(true)

    expect(cycleThemePreference()).toBe('light')
    expect(themeIconName(themePreference.value)).toBe('sun')
    expect(resolvedThemeIconName(isDark.value)).toBe('sun')
    expect(isDark.value).toBe(false)

    expect(cycleThemePreference()).toBe('dark')
    expect(themeIconName(themePreference.value)).toBe('moon')
    expect(resolvedThemeIconName(isDark.value)).toBe('moon')
    expect(isDark.value).toBe(true)

    expect(cycleThemePreference()).toBe('system')
    expect(themeIconName(themePreference.value)).toBe('monitor')
    expect(resolvedThemeIconName(isDark.value)).toBe('moon')
    expect(isDark.value).toBe(true)
  })

  it('通过 storage 事件跨标签页同步主题偏好', () => {
    createMatchMediaMock(false)
    initTheme()

    const { themePreference, isDark } = useTheme()
    window.dispatchEvent(
      new StorageEvent('storage', { key: THEME_STORAGE_KEY, newValue: 'dark' }),
    )
    expect(themePreference.value).toBe('dark')
    expect(isDark.value).toBe(true)
    expect(document.documentElement.classList.contains('dark')).toBe(true)

    window.dispatchEvent(
      new StorageEvent('storage', { key: THEME_STORAGE_KEY, newValue: null }),
    )
    expect(themePreference.value).toBe('system')
    expect(isDark.value).toBe(false)
    expect(document.documentElement.classList.contains('dark')).toBe(false)
  })

  it('明暗主题实际切换时短暂挂载 theme-switching 冻结锁，并在帧回调后自动移除', () => {
    vi.useFakeTimers()
    try {
      createMatchMediaMock(false)
      initTheme()
      expect(document.documentElement.classList.contains(THEME_SWITCHING_CLASS)).toBe(false)

      // 切换到深色时应立即同步加上冻结类，保证各组件原子切色
      setThemePreference('dark')
      expect(document.documentElement.classList.contains('dark')).toBe(true)
      expect(document.documentElement.classList.contains(THEME_SWITCHING_CLASS)).toBe(true)

      // 双帧动画回调结束后自动清除冻结类，不阻塞正常交互动画
      vi.runAllTimers()
      expect(document.documentElement.classList.contains(THEME_SWITCHING_CLASS)).toBe(false)
    } finally {
      vi.useRealTimers()
    }
  })
})
