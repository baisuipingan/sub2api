import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import zh from '@/i18n/locales/zh'
import { workbenchChatApi, type AccountFile } from '@/api/workbenchChat'
import { resetSharedNativeWorkspacesForTesting } from '@/workbench-native/workspace/shared'
import WorkbenchFilesView from '../WorkbenchFilesView.vue'

const revoke = vi.hoisted(() => vi.fn())
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 7 } }) }))
vi.mock('@/workbench-native/workspace', () => ({
  openNativeWorkspace: vi.fn().mockResolvedValue({ applyFileRevocation: revoke, close: vi.fn() }),
}))
vi.mock('@/api/workbenchChat', () => ({
  workbenchChatApi: {
    status: vi.fn(), resources: vi.fn(), resourceVersions: vi.fn(),
    setResourceInLibrary: vi.fn(), deleteResource: vi.fn(),
  },
}))

const file: AccountFile = {
  id: 'report', version_id: 'version-2', name: '工作计划.docx', mime: 'application/octet-stream', bytes: 2048,
  source: 'generated', conversation_count: 2, origin_conversation_id: 'conversation-1', parent_version_id: 'version-1', created_at: '2026-11-29T08:00:00Z',
}
const firstVersion: AccountFile = { ...file, version_id: 'version-1', parent_version_id: undefined, name: '工作计划初稿.docx', created_at: '2026-11-28T08:00:00Z' }
const quota = { used_bytes: 2048, max_bytes: 1048576, used_files: 1, max_files: 20 }

let wrapper: ReturnType<typeof mount> | undefined
async function setup() {
  const router = createRouter({ history: createMemoryHistory(), routes: [
    { path: '/workbench/files', component: WorkbenchFilesView },
    { path: '/workbench/native/:conversationId?', name: 'NativeWorkbenchChat', component: { template: '<div />' } },
  ] })
  await router.push('/workbench/files')
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh } })
  wrapper = mount(WorkbenchFilesView, {
    global: {
      plugins: [router, createPinia(), i18n],
      stubs: {
        BaseDialog: { props: ['show', 'title'], template: '<section v-if="show" :aria-label="title"><slot /><slot name="footer" /></section>' },
        AccountFileFilters: true,
        ResourcePreview: { props: ['file'], template: '<div data-testid="preview">{{ file.version_id }}</div>' },
        RouterLink: { props: ['to'], template: '<a :href="\'/workbench/native/\' + to.params.conversationId"><slot /></a>' },
      },
    },
  })
  await flushPromises()
  return wrapper
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(workbenchChatApi.status).mockResolvedValue({ uploads_enabled: true, browser_native_enabled: true })
  vi.mocked(workbenchChatApi.resources).mockResolvedValue({ items: [file], quota })
  vi.mocked(workbenchChatApi.resourceVersions).mockResolvedValue({ items: [file, firstVersion] })
  vi.mocked(workbenchChatApi.setResourceInLibrary).mockResolvedValue(file)
})
afterEach(() => {
  wrapper?.unmount()
  resetSharedNativeWorkspacesForTesting()
})

describe('account workbench files', () => {
  it('shows account quota, live conversation count, and opens the exact historical version', async () => {
    const view = await setup()
    expect(view.get('.wb-page-surface').exists()).toBe(true)
    expect(view.text()).toContain('2 KB / 1 MB')
    expect(view.text()).toContain('2 个对话引用')
    expect(view.get('[aria-label="查看来源对话 工作计划.docx"]').attributes('href')).toBe('/workbench/native/conversation-1')
    await view.get('[aria-label="版本记录 工作计划.docx"]').trigger('click')
    await flushPromises()
    expect(workbenchChatApi.resourceVersions).toHaveBeenCalledWith('report', undefined, expect.any(AbortSignal))
    const history = view.get('[aria-label="文件版本记录"]')
    await history.get('[title="工作计划初稿.docx"]').trigger('click')
    expect(view.get('[data-testid="preview"]').text()).toBe('version-1')
  })

  it('removes a referenced file from My Files by default and confirms before deleting all versions', async () => {
    const view = await setup()
    const open = () => view.get('[aria-label="删除工作计划.docx"]').trigger('click')
    const dialog = () => view.get('[aria-label="删除文件"]')
    await open()
    expect((dialog().get('input[type="checkbox"]').element as HTMLInputElement).checked).toBe(false)
    await dialog().get('.btn-danger').trigger('click')
    await flushPromises()
    expect(workbenchChatApi.setResourceInLibrary).toHaveBeenCalledWith('version-2', false)
    expect(workbenchChatApi.deleteResource).not.toHaveBeenCalled()

    await open()
    await dialog().get('input[type="checkbox"]').setValue(true)
    await dialog().get('.btn-danger').trigger('click')
    await flushPromises()
    expect(workbenchChatApi.deleteResource).toHaveBeenCalledWith('report', 'version-2')
    expect(revoke).toHaveBeenCalledWith('version-2', 'report')
  })
})
