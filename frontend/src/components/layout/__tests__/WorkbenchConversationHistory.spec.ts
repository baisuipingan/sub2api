import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { nextTick } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import zhWorkbench from '@/i18n/locales/zh/workbench'
import { useWorkbenchStore } from '@/stores/workbench'
import { compareTimestampDesc, type NativeSession } from '@/workbench-native/workspace/types'
import WorkbenchConversationHistory from '../WorkbenchConversationHistory.vue'
import WorkbenchSidebarSection from '../WorkbenchSidebarSection.vue'

const mocks = vi.hoisted(() => ({
  auth: { user: { id: 9 } },
  acquire: vi.fn(),
  pin: vi.fn(),
  preview: vi.fn(),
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
vi.mock('@/workbench-native/workspace/cloud', () => ({
  assertWorkbenchAccountToken: vi.fn(),
  createWorkbenchAccountRequest: () => ({ request: mocks.preview }),
}))
vi.mock('@/workbench-native/workspace/conversationSync', () => ({
  createNativeConversationSync: () => ({ list: vi.fn().mockResolvedValue({ more: false }), pin: mocks.pin, close: vi.fn() }),
}))
vi.mock('@/workbench-native/workspace/projectCloudSync', () => ({
  createNativeProjectCloudSync: () => ({ refresh: vi.fn().mockResolvedValue([]), close: vi.fn() }),
}))

let wrapper: VueWrapper | undefined

function makeRouterAndI18n() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/workbench/native/:conversationId?', name: 'NativeWorkbenchChat', component: { template: '<div />' } },
      { path: '/workbench/files', name: 'WorkbenchFiles', component: { template: '<div />' } },
      { path: '/workbench/extensions', name: 'WorkbenchSkills', component: { template: '<div />' } },
    ],
  })
  const i18n = createI18n({
    legacy: false,
    locale: 'zh',
    messages: { zh: { ...zhWorkbench, common: { cancel: '取消' }, nav: { workbenchFiles: '我的文件', workbenchExtensions: '扩展' } } },
  })
  return { router, i18n }
}

beforeEach(() => {
  localStorage.clear()
  setActivePinia(createPinia())
  mocks.pin.mockReset()
  mocks.preview.mockReset().mockResolvedValue({ conversations: 3, project_files: 2, exclusive_files: 1 })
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
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('WorkbenchConversationHistory sorting, pinning and context menu', () => {
  it('compares mixed +08:00 and UTC Z timestamps accurately in descending order', () => {
    const olderShanghai = '2026-12-06T13:55:00+08:00' // 05:55 UTC
    const newerUtc = '2026-12-06T06:05:00.000Z'      // 06:05 UTC (14:05 +08:00)
    expect(compareTimestampDesc(newerUtc, olderShanghai)).toBeLessThan(0)
    expect(compareTimestampDesc(olderShanghai, newerUtc)).toBeGreaterThan(0)
  })

  it('places unified pinned section above projects, shows project tag on project-pinned chats, and supports section collapsing', async () => {
    const { router, i18n } = makeRouterAndI18n()
    await router.push('/workbench/native')

    let sessions: NativeSession[] = [
      { id: 'old-server', title: '旧服务端会话', createdAt: '2026-12-06T13:50:00+08:00', updatedAt: '2026-12-06T13:55:00+08:00' },
      { id: 'mid-server', title: '较旧服务端会话', createdAt: '2026-12-06T13:00:00+08:00', updatedAt: '2026-12-06T13:10:00+08:00' },
      { id: 'new-local', title: '新创建UTC会话', createdAt: '2026-12-06T06:05:00.000Z', updatedAt: '2026-12-06T06:05:00.000Z' },
      {
        id: 'proj-pinned',
        title: '项目内置顶会话',
        projectId: 'p1',
        pinned: true,
        pinnedAt: '2026-12-06T06:10:00.000Z',
        createdAt: '2026-12-06T05:00:00.000Z',
        updatedAt: '2026-12-06T05:30:00.000Z',
      },
    ]
    const projects = [{ id: 'p1', name: 'AI网关改造', revision: 1, filesEnabled: false, createdAt: '2026-12-06T00:00:00Z', updatedAt: '2026-12-06T00:00:00Z' }]
    let observeCb: (() => void) | undefined

    mocks.acquire.mockResolvedValue({
      workspace: {
        listSessions: async () => sessions,
        listProjects: async () => projects,
        observe: (cb: () => void) => { observeCb = cb; return vi.fn() },
      },
      release: vi.fn(),
    })
    mocks.pin.mockImplementation(async (id: string, pinned: boolean) => {
      sessions = sessions.map(s => s.id === id ? { ...s, pinned, pinnedAt: pinned ? '2026-12-06T07:00:00.000Z' : undefined } : s)
      observeCb?.()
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

    // 置顶分区必须在项目之上，且项目内已置顶会话带项目归属标签
    const scrollHtml = wrapper.find('.bs-chat-history-scroll').html()
    expect(scrollHtml.indexOf('workbench-pinned-section')).toBeGreaterThan(-1)
    expect(scrollHtml.indexOf('workbench-pinned-section')).toBeLessThan(scrollHtml.indexOf('workbench-projects'))
    expect(wrapper.find('.workbench-pin-project-tag').text()).toContain('AI网关改造')

    // 对话记录区初始只含 3 条独立会话，按真实时间降序排列
    const recentTitles = () => wrapper!.findAll('#wb-sidebar-conversations-list .bs-chat-history-title').map(el => el.text())
    expect(recentTitles()).toEqual(['新创建UTC会话', '旧服务端会话', '较旧服务端会话'])

    // 右键「较旧服务端会话」->「置顶会话」，同步置顶后移至置顶分区且不再在下方对话记录重复
    const recentRows = wrapper.findAll('#wb-sidebar-conversations-list .bs-chat-history-row')
    await recentRows[2]!.trigger('contextmenu', { clientX: 120, clientY: 220 })
    await nextTick()

    const menuButtons = Array.from(document.body.querySelectorAll<HTMLButtonElement>('.workbench-action-menu button[role="menuitem"]'))
    const pinButton = menuButtons.find(button => button.textContent?.includes('置顶会话'))
    expect(pinButton).toBeDefined()
    pinButton!.click()
    await flushPromises()
    await nextTick()

    expect(mocks.pin).toHaveBeenCalledWith('mid-server', true)
    expect(wrapper.findAll('#wb-sidebar-pinned-list .workbench-pinned-title-text').map(el => el.text())).toEqual(['较旧服务端会话', '项目内置顶会话'])
    expect(recentTitles()).toEqual(['新创建UTC会话', '旧服务端会话'])

    // 测试置顶/项目/对话记录分组可点击折叠并记忆状态
    const pinnedToggle = wrapper.get('[aria-label="展开或折叠置顶"]')
    expect(pinnedToggle.attributes('aria-expanded')).toBe('true')
    await pinnedToggle.trigger('click')
    expect(pinnedToggle.attributes('aria-expanded')).toBe('false')
    expect(wrapper.get('#wb-sidebar-pinned-list').isVisible()).toBe(false)
  })

  it('auto-triggers loadMore when infinite-scroll sentinel intersects viewport', async () => {
    const { router, i18n } = makeRouterAndI18n()
    await router.push('/workbench/native')

    let observedCallback: ((entries: Array<{ isIntersecting: boolean }>) => void) | undefined
    class IntersectionObserverStub {
      constructor(cb: (entries: Array<{ isIntersecting: boolean }>) => void) {
        observedCallback = cb
      }
      observe = vi.fn()
      disconnect = vi.fn()
    }
    vi.stubGlobal('IntersectionObserver', IntersectionObserverStub)

    wrapper = mount(WorkbenchConversationHistory, {
      attachTo: document.body,
      props: {
        sessions: [{ id: 's1', title: '第一条', createdAt: '2026-12-06T00:00:00Z', updatedAt: '2026-12-06T00:00:00Z' }],
        projects: [],
        more: true,
        loading: false,
      },
      global: { plugins: [createPinia(), router, i18n] },
    })
    await nextTick()

    observedCallback?.([{ isIntersecting: true }])
    await nextTick()
    expect(wrapper.emitted('loadMore')).toHaveLength(1)
  })
})

async function openProjectDeleteConfirmation(inProjectConversation = false) {
  const { router, i18n } = makeRouterAndI18n()
  const pinia = createPinia()
  const project = {
    id: '908a53de-a694-46a5-a001-d56a35a0b80e', name: '待删除项目', cloudRevision: 2,
    createdAt: '2026-12-06T00:00:00Z', updatedAt: '2026-12-06T00:00:00Z',
  }
  await router.push(inProjectConversation
    ? { name: 'NativeWorkbenchChat', params: { conversationId: 'member' } }
    : { name: 'NativeWorkbenchChat', query: { project: project.id } })
  const history = mount(WorkbenchConversationHistory, {
    attachTo: document.body,
    props: {
      projects: [project],
      currentId: inProjectConversation ? 'member' : undefined,
      sessions: [{
        id: 'member', title: '待删除的项目对话', projectId: project.id,
        createdAt: project.createdAt, updatedAt: project.updatedAt,
      }],
    },
    global: { plugins: [pinia, router, i18n] },
  })
  wrapper = history
  await history.get('.workbench-project-settings').trigger('click')
  const item = Array.from(document.body.querySelectorAll<HTMLButtonElement>('[role="menuitem"]'))
    .find(element => element.textContent?.trim() === '删除项目')
  expect(item).toBeDefined()
  item!.click()
  await flushPromises()
  return { history, project, router, store: useWorkbenchStore(pinia) }
}

describe('Workbench project deletion', () => {
  it('requires confirmation and deletes the project and its conversations with file retention off by default', async () => {
    const { history, project, router, store } = await openProjectDeleteConfirmation()
    const remove = vi.spyOn(store, 'deleteProject').mockImplementation(async () => {
      await history.setProps({ projects: [], sessions: [] })
    })
    const dialog = document.body.querySelector('[role="dialog"]')!
    const confirm = dialog.querySelector<HTMLButtonElement>('.btn-danger')!
    expect(dialog.textContent).toContain('待删除项目')
    expect(dialog.textContent).toContain('其中的全部对话及项目文件')
    expect(dialog.textContent).toContain('云端有 3 条对话、2 个项目文件')
    expect(dialog.textContent).toContain('对话已上传的文件')
    expect(dialog.querySelector<HTMLInputElement>('input[type="checkbox"]')?.checked).toBe(false)
    expect(remove).not.toHaveBeenCalled()

    confirm.click()
    await flushPromises()
    expect(remove).toHaveBeenCalledTimes(1)
    expect(remove).toHaveBeenCalledWith(9, project, false)
    expect(router.currentRoute.value.query.project).toBeUndefined()
    expect(history.find('.workbench-project-row').exists()).toBe(false)
    expect(history.text()).not.toContain('待删除的项目对话')
  })

  it('forwards the file-retention choice and leaves a deleted project conversation', async () => {
    const { history, project, router, store } = await openProjectDeleteConfirmation(true)
    const remove = vi.spyOn(store, 'deleteProject').mockImplementation(async () => {
      await history.setProps({ projects: [], sessions: [] })
    })
    const dialog = document.body.querySelector('[role="dialog"]')!
    dialog.querySelector<HTMLInputElement>('input[type="checkbox"]')!.click()
    await nextTick()
    dialog.querySelector<HTMLButtonElement>('.btn-danger')!.click()
    await flushPromises()

    expect(remove).toHaveBeenCalledWith(9, project, true)
    expect(router.currentRoute.value.params.conversationId).toBeFalsy()
  })

  it('disables confirmation while pending and prevents retrying a stale project revision', async () => {
    const { history, store } = await openProjectDeleteConfirmation()
    let complete!: () => void
    const remove = vi.spyOn(store, 'deleteProject').mockImplementation(() => new Promise((_, reject) => {
      complete = () => reject({ reason: 'NATIVE_PROJECT_CONFLICT' })
    }))
    const dialog = document.body.querySelector('[role="dialog"]')!
    const confirm = dialog.querySelector<HTMLButtonElement>('.btn-danger')!
    confirm.click()
    await nextTick()
    expect(confirm.disabled).toBe(true)
    complete()
    await flushPromises()
    expect(dialog.querySelector('[role="alert"]')?.textContent).toContain('项目已在另一设备上更新')
    expect(confirm.disabled).toBe(true)
    expect(dialog.querySelector<HTMLButtonElement>('.btn-secondary')?.disabled).toBe(false)
    expect(history.find('.workbench-project-row').exists()).toBe(true)
    expect(remove).toHaveBeenCalledTimes(1)
  })
})
