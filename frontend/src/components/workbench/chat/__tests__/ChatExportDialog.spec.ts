import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import ChatExportDialog from '../ChatExportDialog.vue'
import { saveAs } from 'file-saver'
import type { ChatMessage } from '@/types/workbenchChat'

vi.mock('file-saver', () => ({ saveAs: vi.fn() }))
const messages: ChatMessage[] = [{ id: 'a', role: 'assistant', content: '选中的内容', conversation_id: 'c', run_id: 'r', sequence: 1, created_at: '2026-11-19T00:00:00Z' }]
const wrappers: Array<ReturnType<typeof mount>> = []
beforeEach(() => { setActivePinia(createPinia()) })
afterEach(() => { wrappers.splice(0).forEach(wrapper => wrapper.unmount()); document.body.innerHTML = ''; vi.clearAllMocks(); vi.restoreAllMocks() })

describe('Native chat export dialog', () => {
  // 保留 ChatExportDialog 的核心单测覆盖：拦截空/系统消息并支持导出 Word 文档
  it('rejects empty/system-only selections and exports a Word file from the sheet', async () => {
    const wrapper = mount(ChatExportDialog, { props: { show: true, messages: [{ ...messages[0]!, role: 'system' }] }, attachTo: document.body })
    wrappers.push(wrapper)
    expect(document.querySelector<HTMLButtonElement>('.bs-chat-export-sheet>button')!.disabled).toBe(true)
    await wrapper.setProps({ messages })
    document.querySelector<HTMLButtonElement>('.bs-chat-export-sheet>button')!.click()
    await flushPromises()
    expect(saveAs).toHaveBeenCalledOnce()
    expect(vi.mocked(saveAs).mock.calls[0]?.[1]).toBe('对话记录.docx')
    expect(wrapper.emitted('exported')).toHaveLength(1)
  })
})
