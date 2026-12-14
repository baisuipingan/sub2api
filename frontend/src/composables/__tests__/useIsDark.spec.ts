import { defineComponent, h, nextTick } from 'vue'
import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useIsDark } from '../useIsDark'

describe('useIsDark', () => {
  const originalMutationObserver = globalThis.MutationObserver
  let observerCallbacks: MutationCallback[] = []
  let observeMock = vi.fn()
  let disconnectMock = vi.fn()
  let constructorSpy = vi.fn()

  beforeEach(() => {
    document.documentElement.classList.remove('dark')
    observerCallbacks = []
    observeMock = vi.fn()
    disconnectMock = vi.fn()
    constructorSpy = vi.fn()

    class MockMutationObserver {
      constructor(callback: MutationCallback) {
        constructorSpy(callback)
        observerCallbacks.push(callback)
      }
      observe = observeMock
      disconnect = disconnectMock
      takeRecords = vi.fn(() => [])
    }

    vi.stubGlobal('MutationObserver', MockMutationObserver)
  })

  afterEach(() => {
    document.documentElement.classList.remove('dark')
    vi.stubGlobal('MutationObserver', originalMutationObserver)
  })

  function createConsumer() {
    return defineComponent({
      setup() {
        const isDark = useIsDark()
        return () => h('div', String(isDark.value))
      },
    })
  }

  it('多个组件同时挂载时仅创建一个共享 MutationObserver，并在全部卸载后断开', async () => {
    const w1 = mount(createConsumer())
    const w2 = mount(createConsumer())
    const w3 = mount(createConsumer())

    // 三个消费者共享同一个 MutationObserver 实例
    expect(constructorSpy).toHaveBeenCalledTimes(1)
    expect(observeMock).toHaveBeenCalledTimes(1)
    expect(observeMock).toHaveBeenCalledWith(document.documentElement, {
      attributes: true,
      attributeFilter: ['class'],
    })
    expect(w1.text()).toBe('false')
    expect(w2.text()).toBe('false')
    expect(w3.text()).toBe('false')

    // 切换 html.dark 并触发共享 observer 回调，所有消费者同步更新
    document.documentElement.classList.add('dark')
    observerCallbacks.forEach((cb) => cb([], {} as MutationObserver))
    await nextTick()

    expect(w1.text()).toBe('true')
    expect(w2.text()).toBe('true')
    expect(w3.text()).toBe('true')

    // 卸载前两个组件时不应断开共享监听
    w1.unmount()
    w2.unmount()
    expect(disconnectMock).not.toHaveBeenCalled()

    // 卸载最后一个组件后自动断开
    w3.unmount()
    expect(disconnectMock).toHaveBeenCalledTimes(1)

    // 再次挂载新组件会重新创建一个新实例
    document.documentElement.classList.remove('dark')
    const w4 = mount(createConsumer())
    expect(constructorSpy).toHaveBeenCalledTimes(2)
    expect(w4.text()).toBe('false')
    w4.unmount()
    expect(disconnectMock).toHaveBeenCalledTimes(2)
  })
})
