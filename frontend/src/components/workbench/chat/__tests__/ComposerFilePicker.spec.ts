import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import zhWorkbench from '@/i18n/locales/zh/workbench'
import ComposerFilePicker from '../ComposerFilePicker.vue'
import { workbenchChatApi } from '@/api/workbenchChat'
import type { ChatArtifact } from '@/types/workbenchChat'

vi.mock('@/api/workbenchChat', () => ({ workbenchChatApi: { resources: vi.fn(), access: vi.fn() } }))
const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: zhWorkbench } })
const first: ChatArtifact = { id: 'resource-1', version_id: 'version-1', name: '说明.docx', mime: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', bytes: 1024 }
const second: ChatArtifact = { id: 'resource-2', version_id: 'version-2', name: '图片.png', mime: 'image/png', bytes: 2000 }
const third: ChatArtifact = { id: 'resource-3', version_id: 'version-3', name: '数据.xlsx', mime: 'application/octet-stream', bytes: 3000 }
let wrapper: ReturnType<typeof mount> | undefined
const global = {
  plugins: [i18n],
  stubs: { BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' }, Select: true },
}
beforeEach(() => { vi.mocked(workbenchChatApi.resources).mockResolvedValue({ items: [first, second, third] }) })
afterEach(() => { wrapper?.unmount(); wrapper = undefined; vi.clearAllMocks() })

describe('Authorized composer file selection', () => {
  it('lists metadata without signing/fetching image objects, counts existing files and emits only new additions', async () => {
    wrapper = mount(ComposerFilePicker, { props: { show: true, attachments: [first], maxFiles: 2 }, global })
    await flushPromises()
    const checks = wrapper.findAll<HTMLInputElement>('input[type=checkbox]')
    expect(checks[0]!.element.checked).toBe(true)
    expect(checks[0]!.element.disabled).toBe(true)
    await checks[1]!.setValue(true)
    expect(checks[2]!.element.disabled).toBe(true)
    expect(wrapper.text()).toContain('2 / 2')
    expect(wrapper.find('img').exists()).toBe(false)
    expect(workbenchChatApi.access).not.toHaveBeenCalled()
    await wrapper.find('.btn-primary').trigger('click')
    expect(wrapper.emitted('select')).toEqual([[[second]]])
  })

  it('deduplicates paged versions and filters file names while preserving selected items', async () => {
    vi.mocked(workbenchChatApi.resources).mockResolvedValueOnce({ items: [first, second], next_cursor: 'next' }).mockResolvedValueOnce({ items: [second, third] })
    wrapper = mount(ComposerFilePicker, { props: { show: true, attachments: [] }, global })
    await flushPromises()
    await wrapper.find('.bs-composer-picker-more').trigger('click')
    await flushPromises()
    expect(workbenchChatApi.resources).toHaveBeenLastCalledWith('next', expect.any(Object), expect.any(AbortSignal))
    expect(wrapper.findAll('input[type=checkbox]')).toHaveLength(3)
    await wrapper.findAll('input[type=checkbox]')[0]!.setValue(true)
    vi.mocked(workbenchChatApi.resources).mockResolvedValueOnce({ items: [second] })
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    try {
      await wrapper.find('input:not([type=checkbox])').setValue('图片')
      await vi.advanceTimersByTimeAsync(250)
    } finally { vi.useRealTimers() }
    await flushPromises()
    expect(workbenchChatApi.resources).toHaveBeenLastCalledWith(undefined, expect.objectContaining({ q: '图片' }), expect.any(AbortSignal))
    expect(wrapper.findAll('input[type=checkbox]')).toHaveLength(1)
    await wrapper.find('.btn-primary').trigger('click')
    expect(wrapper.emitted('select')).toEqual([[[first]]])
  })

  it('ignores an old request after closing and reopening the picker', async () => {
    let finish: (value: { items: ChatArtifact[] }) => void = () => {}
    vi.mocked(workbenchChatApi.resources).mockReturnValueOnce(new Promise(resolve => { finish = resolve })).mockResolvedValueOnce({ items: [third] })
    wrapper = mount(ComposerFilePicker, { props: { show: true, attachments: [] }, global })
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    await flushPromises()
    finish({ items: [first] })
    await flushPromises()
    expect(wrapper.text()).toContain('数据.xlsx')
    expect(wrapper.text()).not.toContain('说明.docx')
  })

})
