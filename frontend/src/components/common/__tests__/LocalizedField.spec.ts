import { defineComponent, h, reactive } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import LocalizedField from '../LocalizedField.vue'
import { resetAITranslateStatus, setAITranslateEnabled } from '@/composables/useAdminAITranslate'
import { settingsAPI } from '@/api/admin/settings'

vi.mock('@/api/admin/settings', () => ({
  settingsAPI: {
    getAITranslateConfig: vi.fn().mockResolvedValue({
      enabled: false,
      base_url: '',
      model: '',
      api_key_configured: false,
    }),
    translateContent: vi.fn(),
  },
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, string>) =>
        params?.language ? `${key}:${params.language}` : key,
    }),
  }
})

describe('LocalizedField', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    resetAITranslateStatus()
  })

  it('单字段模式：切换默认/中文/English 编辑互不干扰，清空译文自动删除空键', async () => {
    const state = reactive<{ text: string; i18n: Record<string, string> }>({
      text: '企业级模型网关',
      i18n: { en: 'Enterprise AI Gateway' },
    })

    const wrapper = mount(
      defineComponent({
        setup() {
          return () =>
            h(LocalizedField, {
              label: '站点副标题',
              modelValue: state.text,
              i18n: state.i18n,
              'onUpdate:modelValue': (v: string) => { state.text = v },
              'onUpdate:i18n': (v: Record<string, string>) => { state.i18n = v },
            })
        },
      })
    )

    const input = () => wrapper.get('input')
    expect((input().element as HTMLInputElement).value).toBe('企业级模型网关')

    await wrapper.get('button[data-locale="en"]').trigger('click')
    expect((input().element as HTMLInputElement).value).toBe('Enterprise AI Gateway')

    await input().setValue('Enterprise Model Gateway')
    expect(state.i18n).toEqual({ en: 'Enterprise Model Gateway' })
    expect(state.text).toBe('企业级模型网关')

    await input().setValue('')
    expect(state.i18n).toEqual({})
  })

  it('对象字段模式（multiline + field）：写入与保留同语种其他字段', async () => {
    const state = reactive<{
      content: string
      i18n: Record<string, { title?: string; content?: string }>
    }>({
      content: '默认正文',
      i18n: { en: { title: 'Maintenance' } },
    })

    const wrapper = mount(
      defineComponent({
        setup() {
          return () =>
            h(LocalizedField, {
              label: '公告正文',
              multiline: true,
              field: 'content',
              modelValue: state.content,
              i18n: state.i18n,
              'onUpdate:modelValue': (v: string) => { state.content = v },
              'onUpdate:i18n': (v: Record<string, { title?: string; content?: string }>) => {
                state.i18n = v
              },
            })
        },
      })
    )

    await wrapper.get('button[data-locale="en"]').trigger('click')
    const textarea = wrapper.get('textarea')
    await textarea.setValue('Scheduled tonight')

    expect(state.i18n).toEqual({
      en: { title: 'Maintenance', content: 'Scheduled tonight' },
    })
    expect(state.content).toBe('默认正文')
  })

  it('未传 translateContext 时不展示 AI 翻译按钮，也不发起配置请求', () => {
    setAITranslateEnabled(true)
    const wrapper = mount(LocalizedField, {
      props: {
        label: '副标题',
        modelValue: '默认',
        i18n: {},
      },
    })
    expect(wrapper.find('[data-testid="localized-ai-translate-btn"]').exists()).toBe(false)
    expect(settingsAPI.getAITranslateConfig).not.toHaveBeenCalled()
  })

  it('开启 AI 翻译后点击「AI 翻译」生成译文并写回对应语种；原文为空时展示行内提示', async () => {
    vi.mocked(settingsAPI.getAITranslateConfig).mockResolvedValueOnce({
      enabled: true,
      base_url: '',
      model: 'gpt-4o-mini',
      api_key_configured: true,
    })
    vi.mocked(settingsAPI.translateContent).mockResolvedValueOnce({
      translated_text: 'Enterprise AI Gateway',
    })

    const state = reactive<{ text: string; i18n: Record<string, string> }>({
      text: '企业级模型网关',
      i18n: {},
    })

    const wrapper = mount(
      defineComponent({
        setup() {
          return () =>
            h(LocalizedField, {
              label: '站点副标题',
              translateContext: 'site_subtitle',
              modelValue: state.text,
              i18n: state.i18n,
              'onUpdate:modelValue': (v: string) => { state.text = v },
              'onUpdate:i18n': (v: Record<string, string>) => { state.i18n = v },
            })
        },
      })
    )
    await flushPromises()

    await wrapper.get('button[data-locale="en"]').trigger('click')
    const btn = wrapper.get('[data-testid="localized-ai-translate-btn"]')
    await btn.trigger('click')
    await flushPromises()

    expect(settingsAPI.translateContent).toHaveBeenCalledWith({
      text: '企业级模型网关',
      target_locale: 'en',
      context: 'site_subtitle',
    })
    expect(state.i18n).toEqual({ en: 'Enterprise AI Gateway' })

    // 原文为空时点击应显示行内提示且不再发起翻译请求
    state.text = '   '
    await flushPromises()
    await btn.trigger('click')
    expect(wrapper.get('[role="alert"]').text()).toContain('common.i18nField.translateEmptySource')
    expect(settingsAPI.translateContent).toHaveBeenCalledTimes(1)
  })
})
