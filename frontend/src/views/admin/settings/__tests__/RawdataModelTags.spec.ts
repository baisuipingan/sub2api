import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import adminSettings from '@/i18n/locales/en/admin/settings'
import common from '@/i18n/locales/en/common'
import RawdataModelTags from '../rawdata/RawdataModelTags.vue'

function mountTags(initial: string[]) {
  const i18n = createI18n({
    legacy: false,
    locale: 'en',
    messages: { en: { ...common, admin: adminSettings } },
    missingWarn: false,
    fallbackWarn: false,
  })
  const wrapper = mount(RawdataModelTags, {
    props: {
      modelValue: initial,
      'onUpdate:modelValue': (value: string[]) => wrapper.setProps({ modelValue: value }),
    },
    global: { plugins: [i18n] },
  })
  return wrapper
}

type TagsWrapper = ReturnType<typeof mountTags>

async function paste(wrapper: TagsWrapper, text: string) {
  const event = new Event('paste', { bubbles: true, cancelable: true })
  Object.defineProperty(event, 'clipboardData', { value: { getData: () => text } })
  wrapper.get('input').element.dispatchEvent(event)
  await flushPromises()
}

describe('RawdataModelTags', () => {
  it('splits pasted lines, commas and spaces, drops duplicates and names invalid IDs', async () => {
    const wrapper = mountTags(['gpt-6-astra'])
    await paste(wrapper, 'gpt-6-astra\ngemini-4-carbon，claude-x; gemini-4-carbon bad*model')

    expect(wrapper.props('modelValue')).toEqual(['gpt-6-astra', 'gemini-4-carbon', 'claude-x'])
    expect(wrapper.emitted('update:modelValue')).toHaveLength(1)
    expect(wrapper.findAll('[data-testid="rawdata-model-tag"]')).toHaveLength(3)
    expect(wrapper.get('[data-testid="rawdata-model-rejected"]').text()).toContain('bad*model')
    expect(wrapper.get<HTMLInputElement>('input').element.value).toBe('')
  })

  it('adds on separator or Enter and removes with the tag button or Backspace', async () => {
    const wrapper = mountTags([])
    const input = wrapper.get<HTMLInputElement>('input')

    await input.setValue('o4-mini,')
    await flushPromises()
    expect(wrapper.props('modelValue')).toEqual(['o4-mini'])
    expect(input.element.value).toBe('')

    // 末尾未完成的部分留在输入框
    await input.setValue('qwen-max deepseek')
    await flushPromises()
    expect(wrapper.props('modelValue')).toEqual(['o4-mini', 'qwen-max'])
    expect(input.element.value).toBe('deepseek')

    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(wrapper.props('modelValue')).toEqual(['o4-mini', 'qwen-max', 'deepseek'])

    // 重复项不会再次加入
    await input.setValue('o4-mini')
    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(wrapper.props('modelValue')).toEqual(['o4-mini', 'qwen-max', 'deepseek'])

    await wrapper.findAll('[data-testid="rawdata-model-tag"] button')[0].trigger('click')
    await flushPromises()
    expect(wrapper.props('modelValue')).toEqual(['qwen-max', 'deepseek'])

    await input.trigger('keydown', { key: 'Backspace' })
    await flushPromises()
    expect(wrapper.props('modelValue')).toEqual(['qwen-max'])
  })

  it('does not add invalid IDs typed by hand', async () => {
    const wrapper = mountTags(['gpt-6-astra'])
    const input = wrapper.get<HTMLInputElement>('input')
    await input.setValue('-bad')
    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()

    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    expect(wrapper.get('[data-testid="rawdata-model-rejected"]').text()).toContain('-bad')
  })
})
