import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import Input from '../Input.vue'
import TextArea from '../TextArea.vue'

describe('Input & TextArea 属性透传拆分', () => {
  it('Input 将 class/style 留在外层容器，将交互与无障碍属性透传到原生 input', () => {
    const wrapper = mount(Input, {
      props: { modelValue: '' },
      attrs: {
        class: 'custom-wrap-class',
        style: 'margin-top: 8px;',
        maxlength: '64',
        'aria-label': 'API 名称',
        'data-testid': 'api-name-input',
        inputmode: 'numeric',
      },
    })

    expect(wrapper.classes()).toContain('custom-wrap-class')
    expect(wrapper.attributes('style')).toContain('margin-top: 8px')
    expect(wrapper.attributes('maxlength')).toBeUndefined()

    const input = wrapper.get('input')
    expect(input.classes()).not.toContain('custom-wrap-class')
    expect(input.attributes('maxlength')).toBe('64')
    expect(input.attributes('aria-label')).toBe('API 名称')
    expect(input.attributes('data-testid')).toBe('api-name-input')
    expect(input.attributes('inputmode')).toBe('numeric')
  })

  it('TextArea 将 class/style 留在外层容器，将交互与无障碍属性透传到原生 textarea', () => {
    const wrapper = mount(TextArea, {
      props: { modelValue: '' },
      attrs: {
        class: 'custom-textarea-wrap',
        style: 'width: 240px;',
        maxlength: '500',
        'aria-label': '备注说明',
        'data-testid': 'notes-textarea',
      },
    })

    expect(wrapper.classes()).toContain('custom-textarea-wrap')
    expect(wrapper.attributes('style')).toContain('width: 240px')
    expect(wrapper.attributes('maxlength')).toBeUndefined()

    const textarea = wrapper.get('textarea')
    expect(textarea.classes()).not.toContain('custom-textarea-wrap')
    expect(textarea.attributes('maxlength')).toBe('500')
    expect(textarea.attributes('aria-label')).toBe('备注说明')
    expect(textarea.attributes('data-testid')).toBe('notes-textarea')
  })
})
