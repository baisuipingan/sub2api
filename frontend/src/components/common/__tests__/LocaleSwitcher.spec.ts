import { ref } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import LocaleSwitcher from '../LocaleSwitcher.vue'

const { localeRef, setLocaleMock } = vi.hoisted(() => ({
  localeRef: { value: 'en' },
  setLocaleMock: vi.fn(async (code: string) => {
    localeRef.value = code
  }),
}))

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    locale: ref(localeRef.value),
    t: (key: string) => key,
  }),
}))

vi.mock('@/i18n', () => ({
  setLocale: setLocaleMock,
  availableLocales: [
    { code: 'en', name: 'English', flag: '🇺🇸' },
    { code: 'zh', name: '中文', flag: '🇨🇳' },
  ],
}))

describe('LocaleSwitcher', () => {
  const originalLocation = window.location

  beforeEach(() => {
    vi.clearAllMocks()
    localeRef.value = 'en'
  })

  afterEach(() => {
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: originalLocation,
    })
  })

  function mockWindowLocation(href: string) {
    const reload = vi.fn()
    const replace = vi.fn()
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: {
        href,
        reload,
        replace,
      },
    })
    return { reload, replace }
  }

  it('URL 带有 ?lang=en 时切换为中文会剥离 lang 参数并用 replace 跳转，保留其它参数与 hash', async () => {
    const { reload, replace } = mockWindowLocation('http://localhost:3000/home?lang=en&tab=demo#pricing')
    const wrapper = mount(LocaleSwitcher)

    await wrapper.get('button').trigger('click')
    const zhButton = wrapper.findAll('button').find((btn) => btn.text().includes('中文'))
    expect(zhButton).toBeDefined()
    await zhButton!.trigger('click')
    await flushPromises()

    expect(setLocaleMock).toHaveBeenCalledWith('zh')
    expect(replace).toHaveBeenCalledWith('http://localhost:3000/home?tab=demo#pricing')
    expect(reload).not.toHaveBeenCalled()
  })

  it('URL 不带 ?lang= 参数时切换语言走常规整页刷新 reload', async () => {
    const { reload, replace } = mockWindowLocation('http://localhost:3000/home?tab=demo')
    const wrapper = mount(LocaleSwitcher)

    await wrapper.get('button').trigger('click')
    const zhButton = wrapper.findAll('button').find((btn) => btn.text().includes('中文'))
    await zhButton!.trigger('click')
    await flushPromises()

    expect(setLocaleMock).toHaveBeenCalledWith('zh')
    expect(reload).toHaveBeenCalledTimes(1)
    expect(replace).not.toHaveBeenCalled()
  })
})
