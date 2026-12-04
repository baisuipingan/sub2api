import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import SegmentedControl from '../SegmentedControl.vue'

enableAutoUnmount(afterEach)

const options = [
  { value: 'day', label: 'Day' },
  { value: 'hour', label: 'Hour' },
  { value: 'week', label: 'Week' },
]

describe('SegmentedControl keyboard selection', () => {
  it.each(['tab', 'radio'] as const)('moves focus and selection together in a %s group', async control => {
    const wrapper = mount(SegmentedControl, { props: { modelValue: 'day', options, control }, attachTo: document.body })
    const buttons = wrapper.findAll<HTMLButtonElement>('button')
    const selection = control === 'radio' ? 'aria-checked' : 'aria-selected'

    expect(buttons.map(button => button.element.tabIndex)).toEqual([0, -1, -1])
    buttons[0]!.element.focus()
    await buttons[0]!.trigger('keydown', { key: 'ArrowLeft' })
    expect(document.activeElement).toBe(buttons[2]!.element)
    expect(wrapper.emitted('update:modelValue')).toEqual([['week']])
    await wrapper.setProps({ modelValue: 'week' })
    expect(buttons.map(button => button.element.tabIndex)).toEqual([-1, -1, 0])
    expect(buttons[2]!.attributes(selection)).toBe('true')

    await buttons[2]!.trigger('keydown', { key: control === 'radio' ? 'ArrowDown' : 'Home' })
    expect(document.activeElement).toBe(buttons[0]!.element)
    expect(wrapper.emitted('update:modelValue')).toEqual([['week'], ['day']])
  })
})
