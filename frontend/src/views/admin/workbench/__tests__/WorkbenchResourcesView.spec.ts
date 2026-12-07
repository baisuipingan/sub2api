import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh'
import WorkbenchResourcesView from '../WorkbenchResourcesView.vue'
const mocks = vi.hoisted(() => ({ resources: vi.fn(), access: vi.fn() }))
vi.mock('@/api/admin/workbench', async original => ({ ...await original<typeof import('@/api/admin/workbench')>(), listWorkbenchChatResources: mocks.resources, getWorkbenchChatResourceAccess: mocks.access }))
const Table = defineComponent({ props: ['data', 'columns'], setup(props, { slots }) { return () => h('div', props.data.map((row: unknown) => h('div', props.columns.map((col: { key: string }) => slots[`cell-${col.key}`]?.({ row }))))) } })
const User = defineComponent({ props: ['modelValue'], emits: ['update:modelValue', 'change'], setup(_, { emit, expose }) { expose({ hasUnselectedQuery: () => false, clear: () => {} }); return () => h('button', { type: 'button', 'data-user': '', onClick: () => { emit('update:modelValue', 9); emit('change', { id: 9 }) } }, '选择用户') } })
const wrappers: ReturnType<typeof mount>[] = []
function render() { const wrapper = mount(WorkbenchResourcesView, { global: { plugins: [createPinia(), createI18n({ legacy: false, locale: 'zh', messages: { zh } })], stubs: { AppLayout: { template: '<div><slot /></div>' }, TablePageLayout: { template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>' }, DataTable: Table, UserSearchSelect: User, Pagination: true, BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /></div>' }, ResourcePreview: true, TotpStepUpDialog: true, Teleport: true } } }); wrappers.push(wrapper); return wrapper }
const file = { id: 'resource', version_id: 'v1', name: '测试.docx', mime: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', source: 'generated', bytes: 100, user_id: 9, user_name: '昵称', user_email: 'user@example.test', created_at: '2026-11-19T00:00:00Z' }
describe('workbench administrator resource view', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.resources.mockResolvedValue({ items: [file], total: 1, page: 1, pages: 1 })
  })
  afterEach(() => wrappers.splice(0).forEach(wrapper => wrapper.unmount()))
  it('lists resources across users and filters by the selected user', async () => {
    const image = { ...file, id: 'image', version_id: 'v2', name: '图表.png', mime: 'image/png', user_id: 12, user_name: '另一位用户' }
    mocks.resources.mockResolvedValueOnce({ items: [file, image], total: 2, page: 1, pages: 1 })
    const wrapper = render()
    await flushPromises()
    expect(mocks.resources).toHaveBeenLastCalledWith({ page: 1, page_size: 20 }, expect.any(AbortSignal))
    expect(wrapper.text()).toContain('测试.docx')
    expect(wrapper.text()).toContain('图表.png')
    expect(wrapper.text()).toContain('另一位用户')
    expect(wrapper.text()).toContain('助手生成')
    expect(wrapper.text()).not.toContain('云端图库')
    expect(wrapper.text()).not.toContain('删除文件')
    expect(mocks.access).not.toHaveBeenCalled()

    await wrapper.get('[data-user]').trigger('click')
    await flushPromises()
    expect(mocks.resources).toHaveBeenLastCalledWith({ page: 1, page_size: 20, user_id: 9 }, expect.any(AbortSignal))
    expect(wrapper.text()).not.toContain('图表.png')
    await wrapper.findAll('button').find(button => button.text() === '查看文件')!.trigger('click')
    await flushPromises()
    expect(wrapper.findComponent({ name: 'ResourcePreview' }).exists()).toBe(true)
    expect(mocks.access).not.toHaveBeenCalled()
  })
  it('contains long metadata within the file cells and displays a short format', async () => {
    const name = `${'很长的测试文件名'.repeat(30)}.docx`
    const email = `${'long'.repeat(36)}@example.test`
    mocks.resources.mockResolvedValue({ items: [{ ...file, name, user_email: email }], total: 1, page: 1, pages: 1 })
    const wrapper = render()
    await flushPromises()
    const filename = wrapper.get(`button[title="${name}"]`)
    expect(filename.get('span').classes()).toContain('truncate')
    expect(wrapper.get(`[title="${email}"]`).classes()).toContain('truncate')
    expect(wrapper.get(`[title="${file.mime}"]`).text()).toBe('DOCX')
    expect(wrapper.text()).not.toContain(file.mime)
    await filename.trigger('click')
    expect(wrapper.findComponent({ name: 'ResourcePreview' }).exists()).toBe(true)
  })
  it('requests verification before granting file access', async () => {
    mocks.access.mockRejectedValueOnce({ reason: 'STEP_UP_REQUIRED' })
      .mockResolvedValueOnce({ url: 'https://files.example.test/original' })
    const wrapper = render()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === '查看文件')!.trigger('click')
    const signal = new AbortController().signal
    const loadAccess = wrapper.findComponent({ name: 'ResourcePreview' }).props('loadAccess')
    const pending = loadAccess(file.version_id, 'original', signal)
    await flushPromises()
    const controller = wrapper.findComponent({ name: 'TotpStepUpDialog' }).props('controller')
    expect(controller.visible.value).toBe(true)
    controller.onVerified()
    await expect(pending).resolves.toEqual({ url: 'https://files.example.test/original' })
    expect(mocks.access.mock.calls).toEqual([
      [file.version_id, 'original', signal],
      [file.version_id, 'original', signal],
    ])
  })
})
