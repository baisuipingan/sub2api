import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { nextTick } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import zhWorkbench from '@/i18n/locales/zh/workbench'
import { compareTimestampDesc, type NativeSession } from '@/workbench-native/workspace/types'
import WorkbenchSidebarSection from '../WorkbenchSidebarSection.vue'

const mocks = vi.hoisted(() => ({
  auth: { user: { id: 9 } },
  acquire: vi.fn(),
}))

vi.mock('@/stores/auth', () => ({ useAuthStore: () => mocks.auth }))
vi.mock('@/stores/nativeWorkbench', () => ({
  useNativeWorkbenchStore: () => ({
    runningSessionIds: [],
    waitingApprovalSessionIds: [],
    unreadCompletedSessionIds: new Set<string>(),
    isSessionBusy: () => false,
    busy: false,
    sessionId: '',
    accountId: 9,
  }),
}))
vi.mock('@/workbench-native/workspace/shared', () => ({ acquireSharedNativeWorkspace: mocks.acquire }))
vi.mock('@/workbench-native/workspace/conversationSync', () => ({
  createNativeConversationSync: () => ({ list: vi.fn().mockResolvedValue({ more: false }), close: vi.fn() }),
}))
vi.mock('@/workbench-native/workspace/projectCloudSync', () => ({
  createNativeProjectCloudSync: () => ({ refresh: vi.fn().mockResolvedValue([]), close: vi.fn() }),
}))

let wrapper: VueWrapper | undefined

beforeEach(() => {
  localStorage.clear()
  setActivePinia(createPinia())
  mocks.acquire.mockResolvedValue({
    workspace: { listSessions: async () => [], listProjects: async () => [], observe: () => vi.fn() },
    release: vi.fn(),
  })
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  localStorage.clear()
  document.body.replaceChildren()
})

describe('WorkbenchConversationHistory sorting, pinning and context menu', () => {
  it('compares mixed +08:00 and UTC Z timestamps accurately in descending order', () => {
    const olderShanghai = '2026-12-06T13:55:00+08:00' // 05:55 UTC
    const newerUtc = '2026-12-06T06:05:00.000Z'      // 06:05 UTC (14:05 +08:00)
    expect(compareTimestampDesc(newerUtc, olderShanghai)).toBeLessThan(0)
    expect(compareTimestampDesc(olderShanghai, newerUtc)).toBeGreaterThan(0)
  })

  it('keeps newly created UTC chats above older +08:00 chats and pins selected chats to top with divider & context menu', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/workbench/native/:conversationId?', name: 'NativeWorkbenchChat', component: { template: '<div />' } },
        { path: '/workbench/files', name: 'WorkbenchFiles', component: { template: '<div />' } },
        { path: '/workbench/extensions', name: 'WorkbenchSkills', component: { template: '<div />' } },
      ],
    })
    await router.push('/workbench/native')
    const i18n = createI18n({
      legacy: false,
      locale: 'zh',
      messages: { zh: { ...zhWorkbench, nav: { workbenchFiles: '我的文件', workbenchExtensions: '扩展' } } },
    })

    const sessions: NativeSession[] = [
      { id: 'old-server', title: '旧服务端会话', createdAt: '2026-12-06T13:50:00+08:00', updatedAt: '2026-12-06T13:55:00+08:00' },
      { id: 'mid-server', title: '较旧服务端会话', createdAt: '2026-12-06T13:00:00+08:00', updatedAt: '2026-12-06T13:10:00+08:00' },
      { id: 'new-local', title: '新创建UTC会话', createdAt: '2026-12-06T06:05:00.000Z', updatedAt: '2026-12-06T06:05:00.000Z' },
    ]

    mocks.acquire.mockResolvedValue({
      workspace: { listSessions: async () => sessions, listProjects: async () => [], observe: () => vi.fn() },
      release: vi.fn(),
    })

    const pinia = createPinia()
    setActivePinia(pinia)

    wrapper = mount(WorkbenchSidebarSection, {
      attachTo: document.body,
      props: { collapsed: false, chatEnabled: true, filesEnabled: true },
      global: { plugins: [pinia, router, i18n] },
    })
    await flushPromises()
    await nextTick()

    const titles = () => wrapper!.findAll('.bs-chat-history-title').map(el => el.text())
    // 新创建 UTC 会话（06:05Z = 14:05+08:00）必须排在最上，其次 13:55+08:00、13:10+08:00
    expect(titles()).toEqual(['新创建UTC会话', '旧服务端会话', '较旧服务端会话'])
    expect(wrapper.find('.workbench-history-pin-divider').exists()).toBe(false)

    // 鼠标右键点击最后一条「较旧服务端会话」，在光标处打开菜单并点「置顶会话」
    const rows = wrapper.findAll('.bs-chat-history-row')
    await rows[2]!.trigger('contextmenu', { clientX: 120, clientY: 220 })
    await nextTick()

    const menuButtons = Array.from(document.body.querySelectorAll<HTMLButtonElement>('.workbench-action-menu button[role="menuitem"]'))
    const pinButton = menuButtons.find(button => button.textContent?.includes('置顶会话'))
    expect(pinButton).toBeDefined()
    pinButton!.click()
    await nextTick()

    // 置顶后「较旧服务端会话」移至最顶部并展示分隔线与图钉图标
    expect(titles()).toEqual(['较旧服务端会话', '新创建UTC会话', '旧服务端会话'])
    expect(wrapper.find('.workbench-history-pin-divider').exists()).toBe(true)
    expect(wrapper.findAll('.workbench-history-pin-badge')).toHaveLength(1)
  })
})
