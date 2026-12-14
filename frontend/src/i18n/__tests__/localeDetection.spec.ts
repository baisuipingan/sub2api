import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { resolveInitialLocale } from '../index'

const LOCALE_KEY = 'sub2api_locale'

describe('i18n locale detection & fallback', () => {
  const originalPath = window.location.pathname + window.location.search

  beforeEach(() => {
    window.localStorage.clear()
    window.history.replaceState({}, '', '/')
  })

  afterEach(() => {
    vi.restoreAllMocks()
    window.localStorage.clear()
    window.history.replaceState({}, '', originalPath)
  })

  it('根据浏览器语言默认分流：zh* 进中文，英/法/俄/日等进英文', () => {
    const langSpy = vi.spyOn(window.navigator, 'language', 'get')

    langSpy.mockReturnValue('zh-CN')
    expect(resolveInitialLocale()).toBe('zh')

    langSpy.mockReturnValue('zh-TW')
    expect(resolveInitialLocale()).toBe('zh')

    for (const browserLang of ['en-US', 'en', 'fr-FR', 'ru-RU', 'ja-JP', 'de-DE']) {
      langSpy.mockReturnValue(browserLang)
      expect(resolveInitialLocale()).toBe('en')
    }
  })

  it('用户已手动切换过（localStorage）时优先于浏览器语言', () => {
    vi.spyOn(window.navigator, 'language', 'get').mockReturnValue('zh-CN')
    window.localStorage.setItem(LOCALE_KEY, 'en')
    expect(resolveInitialLocale()).toBe('en')

    vi.spyOn(window.navigator, 'language', 'get').mockReturnValue('en-US')
    window.localStorage.setItem(LOCALE_KEY, 'zh')
    expect(resolveInitialLocale()).toBe('zh')
  })

  it('URL 参数 ?lang= 优先级最高，并同步记住选择', () => {
    vi.spyOn(window.navigator, 'language', 'get').mockReturnValue('zh-CN')
    window.localStorage.setItem(LOCALE_KEY, 'zh')
    window.history.replaceState({}, '', '/?lang=en-US')

    expect(resolveInitialLocale()).toBe('en')
    expect(window.localStorage.getItem(LOCALE_KEY)).toBe('en')

    window.history.replaceState({}, '', '/?lang=zh-CN')
    expect(resolveInitialLocale()).toBe('zh')
    expect(window.localStorage.getItem(LOCALE_KEY)).toBe('zh')

    // 未支持的 lang 参数会被忽略并回退缓存/浏览器
    window.localStorage.removeItem(LOCALE_KEY)
    window.history.replaceState({}, '', '/?lang=fr')
    vi.spyOn(window.navigator, 'language', 'get').mockReturnValue('zh-CN')
    expect(resolveInitialLocale()).toBe('zh')
  })

  it('localStorage 在隐私模式下抛异常时安全降级不崩溃', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new DOMException('Blocked', 'SecurityError')
    })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new DOMException('Blocked', 'SecurityError')
    })
    vi.spyOn(window.navigator, 'language', 'get').mockReturnValue('ru-RU')

    expect(resolveInitialLocale()).toBe('en')

    window.history.replaceState({}, '', '/?lang=zh')
    expect(resolveInitialLocale()).toBe('zh')
  })
})
