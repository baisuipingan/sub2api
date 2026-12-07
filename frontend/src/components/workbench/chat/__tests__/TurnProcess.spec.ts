import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import TurnProcess from '../TurnProcess.vue'

describe('turn process disclosure', () => {
  it('opens the live edge initially and folds the completed process without folding the final answer', async () => {
    const wrapper = mount(TurnProcess, {
      props: { hasProcess: false, running: true, progressLabel: '正在生成回答…' },
      slots: {
        process: '<details data-tool><summary>联网搜索 1 项</summary><div>执行细节</div></details>',
        live: '<p data-live>正在写</p>',
        default: '<p data-answer>最终回答</p><button data-file>下载文件</button>',
      },
    })
    const process = wrapper.get<HTMLDetailsElement>('.bs-chat-turn-process')
    expect(process.element.open).toBe(true)
    expect(wrapper.get('[role="status"]').text()).toBe('正在生成回答…')
    await process.get('summary').trigger('click')
    expect(process.element.open).toBe(false)
    await process.get('summary').trigger('click')
    expect(process.element.open).toBe(true)
    expect(process.find('[data-live]').exists()).toBe(true)
    expect(process.find('[data-answer], [data-file]').exists()).toBe(false)

    await wrapper.setProps({ hasProcess: true, progressLabel: '正在整理工具结果…' })
    expect(wrapper.get('[role="status"]').text()).toBe('正在整理工具结果…')
    await wrapper.setProps({ running: false, elapsedMs: 22000 })
    expect(process.element.open).toBe(false)
    expect(process.get('summary').attributes('aria-label')).toBe('执行过程，用时 22 秒')
    expect(process.find('[data-live], [role="status"]').exists()).toBe(false)
    expect(wrapper.get('[data-answer]').isVisible()).toBe(true)
    expect(wrapper.get('[data-file]').isVisible()).toBe(true)
    await process.get('summary').trigger('click')
    expect(process.element.open).toBe(true)
    expect(process.get<HTMLDetailsElement>('[data-tool]').element.open).toBe(false)
    wrapper.unmount()
  })

  it('ticks only while running, anchored to the whole turn rather than when it is opened', async () => {
    vi.useFakeTimers()
    const clearInterval = vi.spyOn(window, 'clearInterval')
    vi.setSystemTime(new Date('2026-11-30T12:00:00Z'))
    const wrapper = mount(TurnProcess, { props: { hasProcess: true, running: true, startedAt: Date.now() - 23_000 } })
    try {
      expect(wrapper.get('summary').text()).toBe('进行中 · 23 秒')
      await vi.advanceTimersByTimeAsync(1_000)
      await nextTick()
      expect(wrapper.get('summary').text()).toBe('进行中 · 24 秒')
      await wrapper.setProps({ running: false, elapsedMs: 24_000 })
      expect(wrapper.get('summary').text()).toBe('用时 24 秒')
      expect(clearInterval).toHaveBeenCalledTimes(1)
    } finally {
      wrapper.unmount()
      clearInterval.mockRestore()
      vi.useRealTimers()
    }
  })

  it('returns focus to the summary if a run finishes while a process control is focused', async () => {
    const wrapper = mount(TurnProcess, {
      attachTo: document.body,
      props: { hasProcess: true, running: true, progressLabel: '正在整理回答…' },
      slots: { process: '<button data-preview>预览</button>' },
    })
    try {
      wrapper.get<HTMLButtonElement>('[data-preview]').element.focus()
      await wrapper.setProps({ running: false })
      expect(document.activeElement).toBe(wrapper.get('summary').element)
    } finally { wrapper.unmount() }
  })

  it('shows elapsed time without a disclosure when a reply has no recorded process', () => {
    const wrapper = mount(TurnProcess, { props: { hasProcess: false, running: false, elapsedMs: 185000 } })
    expect(wrapper.find('details').exists()).toBe(false)
    expect(wrapper.text()).toBe('用时 3 分钟 5 秒')
  })
})
