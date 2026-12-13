import { defineComponent, h, nextTick, ref, watch } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { useLazyModal } from '../useLazyModal'

describe('useLazyModal', () => {
  it('应在首次打开前完全不触发 loader，打开挂载后再将 props.show 从 false 翻转为 true', async () => {
    const transitions: boolean[] = []
    const RealModal = defineComponent({
      props: { show: { type: Boolean, required: true } },
      setup(props) {
        watch(
          () => props.show,
          (val) => {
            transitions.push(val)
          }
        )
        return () => (props.show ? h('div', { 'data-test': 'modal-body' }, 'opened') : null)
      },
    })

    const loader = vi.fn().mockResolvedValue({ default: RealModal })

    const Host = defineComponent({
      setup() {
        const show = ref(false)
        const lazy = useLazyModal(show, loader, 'RealModal')
        return {
          show,
          visible: lazy.visible,
          renderModal: () => h(lazy.Modal, { show: lazy.visible.value }),
        }
      },
      render() {
        return this.renderModal()
      },
    })

    const wrapper = mount(Host)
    await flushPromises()

    // 初始仅挂载外层门控，绝不触发动态 import
    expect(loader).not.toHaveBeenCalled()
    expect(wrapper.find('[data-test="modal-body"]').exists()).toBe(false)

    // 首次打开：触发加载，先以 false 挂载，随后变为 true
    wrapper.vm.show = true
    await flushPromises()
    await nextTick()

    expect(loader).toHaveBeenCalledTimes(1)
    expect(transitions).toEqual([true])
    expect(wrapper.find('[data-test="modal-body"]').exists()).toBe(true)

    // 关闭后再次打开，同步切换且不重复调用 loader
    wrapper.vm.show = false
    await nextTick()
    expect(transitions).toEqual([true, false])

    wrapper.vm.show = true
    await nextTick()
    expect(loader).toHaveBeenCalledTimes(1)
    expect(transitions).toEqual([true, false, true])
  })

  it('使用 global.stubs 按组件名替换时应同步透传 show 状态', async () => {
    const RealModal = defineComponent({
      props: { show: { type: Boolean, required: true } },
      template: `<div data-test="real" />`,
    })
    const loader = vi.fn().mockResolvedValue({ default: RealModal })

    const Host = defineComponent({
      setup() {
        const show = ref(false)
        const lazy = useLazyModal(show, loader, 'SampleAccountModal')
        return {
          show,
          visible: lazy.visible,
          renderModal: () => h(lazy.Modal, { show: lazy.visible.value }),
        }
      },
      render() {
        return this.renderModal()
      },
    })

    const wrapper = mount(Host, {
      global: {
        stubs: {
          SampleAccountModal: {
            props: ['show'],
            template: `<div data-test="stubbed-modal" :data-show="String(show)" />`,
          },
        },
      },
    })

    expect(loader).not.toHaveBeenCalled()
    expect(wrapper.get('[data-test="stubbed-modal"]').attributes('data-show')).toBe('false')

    wrapper.vm.show = true
    await nextTick()
    expect(wrapper.get('[data-test="stubbed-modal"]').attributes('data-show')).toBe('true')
    expect(loader).not.toHaveBeenCalled()
  })

  it('异步加载完成前若已关闭弹窗，则不应误弹出', async () => {
    let resolveLoader!: (mod: { default: ReturnType<typeof defineComponent> }) => void
    const loader = vi.fn(
      () =>
        new Promise<{ default: ReturnType<typeof defineComponent> }>((resolve) => {
          resolveLoader = resolve
        })
    )
    const RealModal = defineComponent({
      props: { show: { type: Boolean, required: true } },
      template: `<div data-test="modal-body" />`,
    })

    const Host = defineComponent({
      setup() {
        const show = ref(false)
        const lazy = useLazyModal(show, loader, 'PendingModal')
        return {
          show,
          visible: lazy.visible,
          renderModal: () => h(lazy.Modal, { show: lazy.visible.value }),
        }
      },
      render() {
        return this.renderModal()
      },
    })

    const wrapper = mount(Host)
    wrapper.vm.show = true
    await flushPromises()
    expect(loader).toHaveBeenCalledTimes(1)

    // 加载完成前取消打开
    wrapper.vm.show = false
    resolveLoader({ default: RealModal })
    await flushPromises()
    await nextTick()

    expect(wrapper.vm.visible).toBe(false)
  })

  it('加载失败时应回落开关状态并支持下次点击重试', async () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    const RealModal = defineComponent({
      props: { show: { type: Boolean, required: true } },
      template: `<div data-test="recovered-modal">{{ show ? 'ok' : '' }}</div>`,
    })
    let shouldFail = true
    const loader = vi.fn().mockImplementation(() => {
      if (shouldFail) {
        return Promise.reject(new Error('network error'))
      }
      return Promise.resolve({ default: RealModal })
    })

    const Host = defineComponent({
      setup() {
        const show = ref(false)
        const lazy = useLazyModal(show, loader, 'RetryModal')
        return {
          show,
          visible: lazy.visible,
          renderModal: () => h(lazy.Modal, { show: lazy.visible.value }),
        }
      },
      render() {
        return this.renderModal()
      },
    })

    const wrapper = mount(Host)
    wrapper.vm.show = true
    await flushPromises()
    expect(wrapper.vm.show).toBe(false)
    expect(wrapper.vm.visible).toBe(false)

    shouldFail = false
    wrapper.vm.show = true
    await flushPromises()
    await nextTick()

    expect(loader).toHaveBeenCalledTimes(2)
    expect(wrapper.vm.visible).toBe(true)
    expect(wrapper.get('[data-test="recovered-modal"]').text()).toBe('ok')

    errorSpy.mockRestore()
  })
})
