import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import LoadingSpinner from '../LoadingSpinner.vue'

function mountSpinner(props?: { size?: 'sm' | 'md' | 'lg' | 'xl'; color?: 'primary' | 'secondary' | 'white' | 'gray' }) {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh',
    messages: { zh: { common: { loading: '加载中...' } } },
  })
  return mount(LoadingSpinner, {
    props,
    global: { plugins: [i18n] },
  })
}

describe('LoadingSpinner', () => {
  it('使用专属 .loading-spinner 类名避免与全局 .spinner 样式冲突', () => {
    const wrapper = mountSpinner()
    const root = wrapper.get('[role="status"]')

    expect(root.classes()).toContain('loading-spinner')
    expect(root.classes()).toContain('loading-spinner-md')
    expect(root.classes()).not.toContain('spinner')
  })

  it('按 size 输出对应尺寸类', () => {
    for (const size of ['sm', 'md', 'lg', 'xl'] as const) {
      const wrapper = mountSpinner({ size })
      expect(wrapper.get('[role="status"]').classes()).toContain(`loading-spinner-${size}`)
    }
  })
})
