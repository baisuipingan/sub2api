import { createPinia, defineStore, setActivePinia } from 'pinia'
import { ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ResourcePreview from '../ResourcePreview.vue'
import { buildChatDocx } from '../chatExport'
import { zipSync } from 'fflate'
import { useAuthStore } from '@/stores/auth'
import type { ChatArtifact } from '@/types/workbenchChat'

const mocks = vi.hoisted(() => ({ access: vi.fn(), fetch: vi.fn(), create: vi.fn(), revoke: vi.fn(), save: vi.fn() }))
vi.mock('file-saver', () => ({ saveAs: mocks.save }))
vi.mock('@/api/workbenchChat', () => ({ workbenchChatApi: { access: mocks.access } }))
vi.mock('@/utils/workbenchChatError', () => ({ chatError: (error: Error) => error.message }))
vi.mock('@/stores/auth', () => ({ useAuthStore: defineStore('preview-test-auth', () => ({ user: ref<{ id: number } | null>({ id: 1 }) })) }))
const file = (id = 'pdf'): ChatArtifact => ({ id, version_id: id, name: `${id}.pdf`, mime: 'application/pdf', bytes: 100 })
const wrappers: ReturnType<typeof mount>[] = []
function render(value: ChatArtifact | null = file()) { const wrapper = mount(ResourcePreview, { props: { files: value ? [value] : [], file: value }, global: { stubs: { Icon: true, ChatMarkdown: true } } }); wrappers.push(wrapper); return wrapper }
function pdfResponse(value = '%PDF-1.4\npreview', type = 'application/pdf') { return new Response(value, { headers: { 'Content-Type': type } }) }
const wordFile = (): ChatArtifact => ({
  ...file('word'),
  name: '天气报告.docx',
  mime: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
  preview_kind: 'unsupported',
})
function wordResponse(bytes = buildChatDocx({ messages: [{ id: 'msg', role: 'assistant', content: '上海天气：晴转多云', sequence: 1, conversation_id: 'chat', run_id: 'run', created_at: '' }] })) {
  return new Response(bytes)
}
function wordAccess() {
  return { url: 'https://private-storage.test/word', preview_kind: 'unsupported', expires_at: new Date(Date.now() + 300000).toISOString() }
}

describe('private resource previews', () => {
  beforeEach(() => {
    setActivePinia(createPinia()); vi.clearAllMocks()
    vi.stubGlobal('fetch', mocks.fetch)
    mocks.create.mockReturnValue('blob:https://site.test/local-preview')
    vi.stubGlobal('URL', class extends URL { static createObjectURL = mocks.create; static revokeObjectURL = mocks.revoke })
    mocks.access.mockResolvedValue({ url: 'https://private-storage.test/original', preview_url: 'https://private-storage.test/preview', preview_kind: 'pdf', expires_at: new Date(Date.now() + 300000).toISOString() })
    mocks.fetch.mockImplementation(async () => pdfResponse())
  })
  afterEach(() => { wrappers.splice(0).forEach(wrapper => wrapper.unmount()); vi.restoreAllMocks(); vi.unstubAllGlobals() })
  it('fetches an authorized PDF into a typed local blob and reuses it when reopened', async () => {
    const wrapper = render(); await flushPromises()
    expect(wrapper.get('iframe').attributes('src')).toBe('blob:https://site.test/local-preview')
    expect(wrapper.get('iframe').attributes('sandbox')).toBeUndefined()
    expect(wrapper.get('iframe').attributes('referrerpolicy')).toBe('no-referrer')
    expect(mocks.create.mock.calls[0]?.[0].type).toBe('application/pdf')
    await wrapper.setProps({ file: null }); await wrapper.setProps({ file: file() }); await flushPromises()
    expect(mocks.access).toHaveBeenCalledTimes(1); expect(mocks.fetch).toHaveBeenCalledTimes(1)
  })
  it.each([['<html>not a PDF</html>', 'application/pdf'], ['%PDF-1.4\npreview', 'text/html']])('never embeds a non-PDF response (%s / %s)', async (body, type) => {
    mocks.fetch.mockResolvedValueOnce(pdfResponse(body, type))
    const wrapper = render(); await flushPromises()
    expect(wrapper.find('iframe').exists()).toBe(false)
    expect(wrapper.get('[role="alert"]').text()).toContain('不是有效的 PDF')
    expect(mocks.create).not.toHaveBeenCalled()
  })
  it('rejects oversized previews before allocating a blob', async () => {
    mocks.fetch.mockResolvedValueOnce(new Response('%PDF-', { headers: { 'Content-Type': 'application/pdf', 'Content-Length': String(25 * 1024 * 1024) } }))
    const wrapper = render(); await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('超过 24 MB')
    expect(mocks.create).not.toHaveBeenCalled()
  })
  it('previews HTML as a static sandboxed document and downloads the unchanged original', async () => {
    const value = { ...file('demo'), name: 'demo.htm', mime: 'text/html', preview_kind: 'html' }
    const raw = '<!doctype html><html><head><style>p { color: navy; }</style></head><body><details><summary>打开</summary><p>示例</p></details><script>const live = true</script></body></html>'
    mocks.access.mockResolvedValue({ url: 'https://private-storage.test/html', preview_kind: 'html', expires_at: new Date(Date.now() + 300000).toISOString() })
    mocks.fetch.mockImplementation(async () => new Response(raw, { headers: { 'Content-Type': 'application/octet-stream' } }))
    const wrapper = render(value)
    await vi.waitFor(() => expect(wrapper.find('iframe').exists()).toBe(true))
    const frame = wrapper.get('iframe')
    expect(frame.attributes('sandbox')).toBe('')
    expect(frame.attributes('referrerpolicy')).toBe('no-referrer')
    expect(frame.attributes('src')).toBeUndefined()
    expect(mocks.fetch).toHaveBeenCalledWith('https://private-storage.test/html', expect.objectContaining({ credentials: 'omit' }))
    const markup = frame.attributes('srcdoc')
    const rendered = new DOMParser().parseFromString(markup, 'text/html')
    expect(rendered.head.firstElementChild?.getAttribute('http-equiv')).toBe('Content-Security-Policy')
    expect(rendered.querySelector('style')?.textContent).toContain('color: navy')
    expect(rendered.querySelector('summary')?.textContent).toBe('打开')
    expect(rendered.querySelector('script')).toBeNull()
    const sourceToggle = wrapper.get('button[aria-pressed="false"]')
    await sourceToggle.trigger('click')
    expect(sourceToggle.attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('pre').element.textContent).toBe(raw)
    expect(wrapper.get('pre').find('script').exists()).toBe(false)
    expect(wrapper.find('iframe').exists()).toBe(false)
    await sourceToggle.trigger('click')
    expect(wrapper.get('iframe').attributes('sandbox')).toBe('')
    expect(mocks.fetch).toHaveBeenCalledTimes(1)
    const downloadResponse = new Response(raw, { headers: { 'Content-Type': 'application/octet-stream' } })
    const original = new Blob([raw], { type: 'application/octet-stream' })
    vi.spyOn(downloadResponse, 'blob').mockResolvedValue(original)
    mocks.fetch.mockResolvedValueOnce(downloadResponse)
    await wrapper.get('button[aria-label="下载文件"]').trigger('click')
    await flushPromises()
    expect(mocks.save).toHaveBeenCalledOnce()
    expect(mocks.save.mock.calls[0]?.[0]).toBe(original)
    expect(mocks.save.mock.calls[0]?.[1]).toBe('demo.htm')
  })
  it('evicts bounded previews and revokes private blob URLs on logout and unmount', async () => {
    mocks.create.mockImplementation(() => `blob:https://site.test/${mocks.create.mock.calls.length}`)
    const wrapper = render(); await flushPromises()
    for (let index = 1; index < 9; index++) { await wrapper.setProps({ file: file(`pdf-${index}`) }); await flushPromises() }
    expect(mocks.revoke).toHaveBeenCalledWith('blob:https://site.test/1')
    useAuthStore().user = null; await flushPromises()
    expect(wrapper.find('iframe').exists()).toBe(false)
    expect(mocks.revoke).toHaveBeenCalledTimes(9)
    wrapper.unmount(); expect(mocks.revoke).toHaveBeenCalledTimes(9)
  })
  it('does not restore private bytes after logout while the response is in flight', async () => {
    let resolve!: (response: Response) => void
    mocks.fetch.mockImplementationOnce(() => new Promise<Response>(r => { resolve = r }))
    const wrapper = render(); await flushPromises()
    useAuthStore().user = null; resolve(pdfResponse()); await flushPromises()
    expect(wrapper.find('iframe').exists()).toBe(false)
    expect(mocks.create).not.toHaveBeenCalled()
  })
  it('switches preview/source and back to the file list without reading the object again', async () => {
    const value = file('notes'); value.name = 'notes.md'; value.mime = 'text/markdown'
    mocks.access.mockResolvedValue({ url: 'https://private-storage.test/notes', preview_kind: 'markdown', expires_at: new Date(Date.now() + 300000).toISOString() })
    mocks.fetch.mockResolvedValue(new Response('# 计划\n\n文档内容', { headers: { 'Content-Type': 'text/markdown' } }))
    const wrapper = render(value); await flushPromises()
    expect(wrapper.getComponent({ name: 'ChatMarkdown' }).exists()).toBe(true)
    await wrapper.findAll('[role="tab"]')[1]!.trigger('click')
    expect(wrapper.get('pre').text()).toContain('# 计划')
    await wrapper.findAll('[role="tab"]')[0]!.trigger('click')
    expect(mocks.fetch).toHaveBeenCalledTimes(1)
    await wrapper.get('button[aria-label="返回文件列表"]').trigger('click')
    expect(wrapper.emitted('preview')?.[0]).toEqual([null])
    await wrapper.setProps({ file: null }); await wrapper.setProps({ file: value }); await flushPromises()
    expect(wrapper.find('pre').exists()).toBe(false)
    expect(mocks.access).toHaveBeenCalledTimes(1)
    expect(mocks.fetch).toHaveBeenCalledTimes(1)
  })
  it('offers continue-edit only for editable office files outside read-only mode', async () => {
    const value = { ...file('office'), name: 'report.docx' }
    const wrapper = render(value); await flushPromises()
    await wrapper.get('.bso-continue-edit').trigger('click')
    expect(wrapper.emitted('edit')?.[0]).toEqual([value])
    await wrapper.setProps({ readOnly: true })
    expect(wrapper.find('.bso-continue-edit').exists()).toBe(false)
  })
  it('renders a DOCX from its signed original in a scriptless iframe and reuses it for download', async () => {
    mocks.access.mockResolvedValue(wordAccess())
    mocks.fetch.mockImplementation(async () => wordResponse())
    const value = wordFile()
    const wrapper = render(value)
    await vi.waitFor(() => expect(wrapper.find('iframe.bs-chat-docx-preview').exists()).toBe(true))
    const preview = wrapper.get('iframe')
    expect(preview.attributes('sandbox')).toBe('')
    expect(preview.attributes('srcdoc')).toContain('上海天气：晴转多云')
    expect(preview.attributes('srcdoc')).toContain("default-src 'none'")
    expect(wrapper.find('[aria-label="打印版预览"]').exists()).toBe(false)
    expect(mocks.fetch.mock.calls[0]?.[0]).toBe('https://private-storage.test/word')
    await wrapper.setProps({ fullscreen: true })
    await wrapper.setProps({ file: null })
    await wrapper.setProps({ file: value })
    await wrapper.get('[aria-label="下载文件"]').trigger('click')
    await flushPromises()
    expect(mocks.access).toHaveBeenCalledTimes(1)
    expect(mocks.fetch).toHaveBeenCalledTimes(1)
    expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({ type: value.mime }), value.name)
  })
  it('prefers an existing PDF preview for a Word file', async () => {
    const wrapper = render(wordFile())
    await flushPromises()
    expect(wrapper.find('.bs-chat-pdf-preview').exists()).toBe(true)
    expect(wrapper.find('.bs-chat-docx-preview').exists()).toBe(false)
    expect(mocks.fetch.mock.calls[0]?.[0]).toBe('https://private-storage.test/preview')
  })
  it('loads original Draw.io XML only when its file opens and reuses it for the same version', async () => {
    const value: ChatArtifact = { ...file('diagram'), name: '流程.drawio', mime: 'application/xml', preview_kind: 'text' }
    const wrapper = render(null)
    mocks.access.mockResolvedValue({ ...wordAccess(), url: 'https://private-storage.test/diagram' })
    mocks.fetch.mockImplementation(async () => new Response('<mxfile><diagram><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/><mxCell id="2" value="开始" vertex="1" parent="1"><mxGeometry x="0" y="0" width="100" height="60" as="geometry"/></mxCell></root></mxGraphModel></diagram></mxfile>'))
    expect(mocks.fetch).not.toHaveBeenCalled()
    await wrapper.setProps({ file: value })
    await vi.waitFor(() => expect(wrapper.getComponent({ name: 'DrawioPreview' }).props('xml')).toContain('mxGraphModel'))
    await wrapper.setProps({ file: null })
    await wrapper.setProps({ file: value })
    await flushPromises()
    expect(mocks.fetch).toHaveBeenCalledTimes(1)
  })
  it('stops after the expanded XML exceeds the browser budget and retains original download', async () => {
    const bytes = zipSync({ 'word/document.xml': new Uint8Array(9 * 1024 * 1024) })
    mocks.access.mockResolvedValue(wordAccess())
    mocks.fetch.mockImplementation(async () => wordResponse(bytes))
    const wrapper = render(wordFile())
    await vi.waitFor(() => expect(wrapper.get('[role="alert"]').text()).toContain('预览内容过大'))
    expect(wrapper.find('iframe').exists()).toBe(false)
    expect(wrapper.get('[aria-label="下载文件"]').exists()).toBe(true)
  })
  it('refreshes a rejected Word link once and removes the preview on account change', async () => {
    mocks.access.mockResolvedValue(wordAccess())
    mocks.fetch.mockResolvedValueOnce(new Response(null, { status: 403 }))
    mocks.fetch.mockImplementation(async () => wordResponse())
    const wrapper = render(wordFile())
    await vi.waitFor(() => expect(wrapper.find('.bs-chat-docx-preview').exists()).toBe(true))
    expect(mocks.access).toHaveBeenCalledTimes(2)
    expect(mocks.fetch).toHaveBeenCalledTimes(2)
    useAuthStore().user = null
    await flushPromises()
    expect(wrapper.find('.bs-chat-docx-preview').exists()).toBe(false)
  })
})
