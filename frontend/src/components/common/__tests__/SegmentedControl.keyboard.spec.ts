import { nextTick } from 'vue'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import SegmentedControl from '../SegmentedControl.vue'

enableAutoUnmount(afterEach)

const options = [
  { value: 'day', label: 'Day' },
  { value: 'hour', label: 'Hour' },
  { value: 'week', label: 'Week' },
]

function mockButtonBox(el: HTMLElement, left: number, width: number) {
  Object.defineProperty(el, 'offsetLeft', { configurable: true, get: () => left })
  Object.defineProperty(el, 'offsetWidth', { configurable: true, get: () => width })
}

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

  it('tracks uneven button widths in non-block mode and resets on selection change', async () => {
    const ticketOptions = [
      { value: 'all', label: '全部' },
      { value: 'pending_admin', label: '待管理员处理' },
      { value: 'pending_user', label: '待用户回复' },
      { value: 'closed', label: '已关闭' },
    ]
    const wrapper = mount(SegmentedControl, {
      props: { modelValue: 'all', options: ticketOptions },
      attachTo: document.body,
    })
    const buttons = wrapper.findAll<HTMLButtonElement>('button')
    mockButtonBox(buttons[0]!.element, 0, 52)
    mockButtonBox(buttons[1]!.element, 52, 118)
    mockButtonBox(buttons[2]!.element, 170, 96)
    mockButtonBox(buttons[3]!.element, 266, 68)

    await wrapper.setProps({ modelValue: 'pending_admin' })
    await nextTick()
    await nextTick()

    const pill = wrapper.find('.oxa-seg2-pill').element as HTMLElement
    expect(pill.style.left).toBe('52px')
    expect(pill.style.width).toBe('118px')

    await wrapper.setProps({ modelValue: 'closed' })
    await nextTick()
    await nextTick()

    expect(pill.style.left).toBe('266px')
    expect(pill.style.width).toBe('68px')
  })

  it('uses equal percentage sizing when block is true', async () => {
    const wrapper = mount(SegmentedControl, {
      props: { modelValue: 'hour', options, block: true },
      attachTo: document.body,
    })
    const buttons = wrapper.findAll<HTMLButtonElement>('button')
    mockButtonBox(buttons[1]!.element, 100, 120)
    await nextTick()

    const pill = wrapper.find('.oxa-seg2-pill').element as HTMLElement
    // jsdom 会把 calc(100% / 3) 规范化为 calc(33.3333%)，确保未使用按钮 px 宽度且处于均分 calc 模式
    expect(pill.style.width).toContain('calc(')
    expect(pill.style.width).not.toBe('120px')
    expect(pill.style.left).toContain('calc(')
    expect(pill.style.left).not.toBe('100px')
  })
})
