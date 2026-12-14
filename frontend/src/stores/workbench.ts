import { defineStore } from 'pinia'
import { computed, ref, shallowRef, watch } from 'vue'
import { workbenchChatApi } from '@/api/workbenchChat'
import type { ChatStatus } from '@/types/workbenchChat'
import { useAuthStore } from './auth'
import { useAppStore } from './app'
import type { SharedNativeWorkspaceLease } from '@/workbench-native/workspace/shared'
import type { NativeProjectCloudSync } from '@/workbench-native/workspace/projectCloudSync'
import type { NativeSession, NativeWorkspaceProject } from '@/workbench-native/workspace'
import type { WorkbenchSessionAction } from '@/workbench-native/sessionActions'
import { generateUUID } from '@/utils/uuid'

// 工作台本地工作区/同步运行时按需加载，避免仅为侧栏探测状态就将重型依赖拉入首屏
async function loadNativeWorkspaceRuntime() {
  const [shared, conversationSync, projectCloudSync, cloud] = await Promise.all([
    import('@/workbench-native/workspace/shared'),
    import('@/workbench-native/workspace/conversationSync'),
    import('@/workbench-native/workspace/projectCloudSync'),
    import('@/workbench-native/workspace/cloud'),
  ])
  return {
    acquireSharedNativeWorkspace: shared.acquireSharedNativeWorkspace,
    createNativeConversationSync: conversationSync.createNativeConversationSync,
    createNativeProjectCloudSync: projectCloudSync.createNativeProjectCloudSync,
    assertWorkbenchAccountToken: cloud.assertWorkbenchAccountToken,
  }
}

type NativeConversationSync = Awaited<ReturnType<typeof loadNativeWorkspaceRuntime>>['createNativeConversationSync'] extends (...args: never[]) => infer R ? R : never

/**
 * 当前对话页向共享侧栏提供的会话菜单能力，避免侧栏和对话页维护两套会话状态。
 */
export interface WorkbenchChatHostBridge {
  sessionMenuOptions: (session: NativeSession) => {
    busy?: boolean
    canPin?: boolean
    canBranch?: boolean
    canArchive?: boolean
    canExport?: boolean
    canRetrySync?: boolean
  }
  pinSession?: (sessionId: string, pinned: boolean) => Promise<void>
  loadMore: () => Promise<void> | void
  onNewConversation?: () => void
  moreSessions: () => boolean
  listLoading: () => boolean
}

export interface PendingWorkbenchSessionAction {
  userId: number
  sessionId: string
  action: WorkbenchSessionAction
}

/**
 * 工作台全局共享状态与同步单例。
 * 职责：
 * 1. 统一缓存 `/workbench/chat/status`，消除侧栏、路由守卫与各子页的重复请求；
 * 2. 按需持有一份当前账号的共享工作区（IDB）与项目/对话列表订阅，供融合后的单层侧栏、
 *    扩展页、项目弹窗、会话菜单共享，杜绝多实例并发同步；
 * 3. 收口新建对话与会话操作请求，取代散落的模块级全局事件总线。
 */
export const useWorkbenchStore = defineStore('workbench', () => {
  const auth = useAuthStore()
  const app = useAppStore()

  // ==================== 工作台能力状态缓存 ====================
  const status = shallowRef<ChatStatus | null>(null)
  const statusLoaded = ref(false)
  const statusUserId = ref<number | null>(null)
  let statusInflight: Promise<ChatStatus | null> | undefined

  const filesEnabled = computed(() => status.value?.files_enabled === true)
  const chatEnabled = computed(() => status.value?.browser_native_enabled === true)
  const uploadsEnabled = computed(() => status.value?.uploads_enabled === true)

  async function refreshStatus(force = false): Promise<ChatStatus | null> {
    const userId = auth.user?.id ?? null
    if (!userId) {
      status.value = null
      statusLoaded.value = false
      statusUserId.value = null
      return null
    }
    if (!force && statusLoaded.value && statusUserId.value === userId) {
      return status.value
    }
    if (!force && statusInflight && statusUserId.value === userId) {
      return statusInflight
    }
    statusUserId.value = userId
    const request = workbenchChatApi.status()
      .then(result => {
        if (auth.user?.id !== userId) return null
        if (statusInflight !== request) return status.value
        status.value = result
        statusLoaded.value = true
        return result
      })
      .catch(() => {
        // 保持上次已知状态，防止网络瞬断导致导航闪烁消失
        return auth.user?.id === userId && statusUserId.value === userId ? status.value : null
      })
      .finally(() => {
        if (statusInflight === request) statusInflight = undefined
      })
    statusInflight = request
    return request
  }

  // 从同步工作区会话快照派生置顶会话集合（多端持久化来源，自动排除已归档）
  const pinnedSessionIds = computed(() =>
    new Set(sessions.value.filter(session => !session.archived && session.pinned).map(session => session.id)),
  )

  // 账号切换时重置状态；公共设置更新后静默刷新工作台开关
  watch(() => auth.user?.id ?? null, (userId, previousUserId) => {
    if (userId !== previousUserId) {
      status.value = null
      statusLoaded.value = false
      statusUserId.value = userId
      statusInflight = undefined
      pendingSessionAction.value = undefined
    }
  }, { flush: 'sync' })

  watch(() => app.cachedPublicSettings, () => {
    if (auth.user?.id) void refreshStatus(true)
  })

  // ==================== 共享项目 & 对话历史订阅 ====================
  const sessions = ref<NativeSession[]>([])
  const projects = shallowRef<NativeWorkspaceProject[]>([])
  const ownMoreSessions = ref(false)
  const ownListLoading = ref(false)
  const projectError = ref('')
  const historyConsumers = ref(0)
  const chatHost = shallowRef<WorkbenchChatHostBridge | null>(null)

  const moreSessions = computed(() => chatHost.value ? chatHost.value.moreSessions() : ownMoreSessions.value)
  const listLoading = computed(() => chatHost.value ? chatHost.value.listLoading() : ownListLoading.value)

  let activeLease: SharedNativeWorkspaceLease | undefined
  let activeOwnerId: number | undefined
  let activeConversationSync: NativeConversationSync | undefined
  let activeProjectSync: NativeProjectCloudSync | undefined
  let activeCleanup: (() => void) | undefined
  let historyEpoch = 0

  function teardownHistory() {
    historyEpoch += 1
    activeCleanup?.()
    activeCleanup = undefined
    activeConversationSync?.close()
    activeConversationSync = undefined
    activeProjectSync?.close()
    activeProjectSync = undefined
    activeLease?.release()
    activeLease = undefined
    activeOwnerId = undefined
    sessions.value = []
    projects.value = []
    ownMoreSessions.value = false
    ownListLoading.value = false
    projectError.value = ''
  }

  async function refreshLocalSnapshot(epoch: number) {
    const workspace = activeLease?.workspace
    if (!workspace || epoch !== historyEpoch) return
    const [nextSessions, nextProjects] = await Promise.all([
      workspace.listSessions(),
      workspace.listProjects(),
    ])
    if (epoch !== historyEpoch) return
    sessions.value = nextSessions
    projects.value = nextProjects
    projectError.value = ''
  }

  async function pullRemoteList(append = false, epoch = historyEpoch) {
    // 对话主视图挂载期间由主视图负责云端分页拉取，避免双路并发请求
    if (chatHost.value) {
      if (append) await chatHost.value.loadMore()
      return
    }
    if (!activeConversationSync || ownListLoading.value || epoch !== historyEpoch) return
    ownListLoading.value = true
    try {
      const result = await activeConversationSync.list(append)
      if (epoch === historyEpoch) {
        ownMoreSessions.value = result.more
        await refreshLocalSnapshot(epoch)
      }
    } catch {
      // 离线时保留本机缓存的对话列表
    } finally {
      if (epoch === historyEpoch) ownListLoading.value = false
    }
  }

  function refreshSidebarHistory(epoch = historyEpoch) {
    if (!activeProjectSync || epoch !== historyEpoch) return
    void activeProjectSync.refresh()
      .then(() => refreshLocalSnapshot(epoch))
      .catch(() => {
        if (epoch === historyEpoch) projectError.value = '暂时无法同步项目。'
      })
    void pullRemoteList(false, epoch)
  }

  async function startHistory(userId: number) {
    teardownHistory()
    const epoch = historyEpoch
    activeOwnerId = userId
    try {
      const runtime = await loadNativeWorkspaceRuntime()
      if (epoch !== historyEpoch) return
      const lease = await runtime.acquireSharedNativeWorkspace(userId)
      if (epoch !== historyEpoch) {
        lease.release()
        return
      }
      activeLease = lease
      const workspace = lease.workspace
      activeProjectSync = runtime.createNativeProjectCloudSync(userId, workspace)
      activeConversationSync = runtime.createNativeConversationSync(userId, workspace)

      const unobserve = workspace.observe(() => {
        void refreshLocalSnapshot(epoch).catch(() => {})
      })
      const onVisible = () => {
        if (document.visibilityState === 'visible') refreshSidebarHistory(epoch)
      }
      const onOnline = () => refreshSidebarHistory(epoch)
      document.addEventListener('visibilitychange', onVisible)
      window.addEventListener('online', onOnline)
      activeCleanup = () => {
        unobserve()
        document.removeEventListener('visibilitychange', onVisible)
        window.removeEventListener('online', onOnline)
      }

      await refreshLocalSnapshot(epoch)
      refreshSidebarHistory(epoch)
    } catch (cause) {
      if (epoch === historyEpoch) {
        projectError.value = cause instanceof Error ? cause.message : '无法打开工作台数据。'
      }
    }
  }

  // 当存在消费者（例如融合后的侧栏工作台区、扩展页）且用户已登录时自动挂载共享历史连接
  watch(
    [() => auth.user?.id, () => historyConsumers.value > 0] as const,
    ([userId, active]) => {
      if (!userId || !active) {
        teardownHistory()
        return
      }
      if (activeOwnerId !== userId) {
        void startHistory(userId)
      }
    },
    { immediate: true, flush: 'sync' },
  )

  watch(chatHost, (host, previous) => {
    // The sidebar remains active when switching from chat to files or extensions.
    if (!host && previous && historyConsumers.value > 0) refreshSidebarHistory()
  })

  function retainHistory(): () => void {
    historyConsumers.value += 1
    let released = false
    return () => {
      if (released) return
      released = true
      historyConsumers.value = Math.max(0, historyConsumers.value - 1)
    }
  }

  function registerChatHost(bridge: WorkbenchChatHostBridge): () => void {
    chatHost.value = bridge
    return () => {
      if (chatHost.value === bridge) chatHost.value = null
    }
  }

  async function loadMoreSessions() {
    if (chatHost.value) {
      await chatHost.value.loadMore()
      return
    }
    await pullRemoteList(true)
  }

  async function refreshProjects(userId: number): Promise<NativeWorkspaceProject[]> {
    const runtime = await loadNativeWorkspaceRuntime()
    runtime.assertWorkbenchAccountToken(userId)
    if (activeOwnerId === userId && activeProjectSync && activeLease) {
      const epoch = historyEpoch
      const list = await activeProjectSync.refresh()
      await refreshLocalSnapshot(epoch)
      runtime.assertWorkbenchAccountToken(userId)
      return list
    }
    const lease = await runtime.acquireSharedNativeWorkspace(userId)
    const sync = runtime.createNativeProjectCloudSync(userId, lease.workspace)
    try {
      const list = await sync.refresh()
      runtime.assertWorkbenchAccountToken(userId)
      return list
    } finally {
      sync.close()
      lease.release()
    }
  }

  async function saveProject(input: {
    userId: number
    name: string
    project?: NativeWorkspaceProject
    projectId?: string
  }): Promise<NativeWorkspaceProject> {
    const { userId, name, project, projectId } = input
    const runtime = await loadNativeWorkspaceRuntime()
    runtime.assertWorkbenchAccountToken(userId)
    if (activeOwnerId === userId && activeProjectSync && activeLease) {
      const epoch = historyEpoch
      const saved = project
        ? await activeProjectSync.rename(project.id, name, project.cloudRevision)
        : await activeProjectSync.create(name, projectId ?? generateUUID())
      runtime.assertWorkbenchAccountToken(userId)
      if (epoch === historyEpoch) projects.value = [saved, ...projects.value.filter(item => item.id !== saved.id)]
      return saved
    }
    const lease = await runtime.acquireSharedNativeWorkspace(userId)
    const sync = runtime.createNativeProjectCloudSync(userId, lease.workspace)
    try {
      runtime.assertWorkbenchAccountToken(userId)
      const saved = project
        ? await sync.rename(project.id, name, project.cloudRevision)
        : await sync.create(name, projectId ?? generateUUID())
      runtime.assertWorkbenchAccountToken(userId)
      return saved
    } finally {
      sync.close()
      lease.release()
    }
  }

  async function moveConversationToProject(userId: number, sessionId: string, projectId?: string) {
    const runtime = await loadNativeWorkspaceRuntime()
    runtime.assertWorkbenchAccountToken(userId)
    if (activeOwnerId === userId && activeProjectSync && activeLease) {
      const epoch = historyEpoch
      await activeProjectSync.moveConversation(sessionId, projectId)
      await refreshLocalSnapshot(epoch)
      runtime.assertWorkbenchAccountToken(userId)
      return
    }
    const lease = await runtime.acquireSharedNativeWorkspace(userId)
    const sync = runtime.createNativeProjectCloudSync(userId, lease.workspace)
    try {
      runtime.assertWorkbenchAccountToken(userId)
      await sync.moveConversation(sessionId, projectId)
      runtime.assertWorkbenchAccountToken(userId)
    } finally {
      sync.close()
      lease.release()
    }
  }

  async function deleteProject(userId: number, project: NativeWorkspaceProject, keepFiles: boolean): Promise<void> {
    const runtime = await loadNativeWorkspaceRuntime()
    runtime.assertWorkbenchAccountToken(userId)
    if (activeOwnerId === userId && activeProjectSync && activeLease) {
      const epoch = historyEpoch
      await activeProjectSync.deleteProject(project.id, project.cloudRevision, keepFiles)
      runtime.assertWorkbenchAccountToken(userId)
      await refreshLocalSnapshot(epoch)
      return
    }
    const lease = await runtime.acquireSharedNativeWorkspace(userId)
    const sync = runtime.createNativeProjectCloudSync(userId, lease.workspace)
    try {
      runtime.assertWorkbenchAccountToken(userId)
      await sync.deleteProject(project.id, project.cloudRevision, keepFiles)
      runtime.assertWorkbenchAccountToken(userId)
    } finally {
      sync.close()
      lease.release()
    }
  }

  // ==================== 会话置顶状态（经由云端同步接口持久化 + 多端实时同步） ====================
  const pinInflight = new Set<string>()

  function isSessionPinned(sessionId: string): boolean {
    return Boolean(sessionId && pinnedSessionIds.value.has(sessionId))
  }

  async function togglePinSession(sessionId: string): Promise<boolean> {
    const userId = auth.user?.id ?? null
    if (!userId || !sessionId || pinInflight.has(sessionId)) return isSessionPinned(sessionId)
    const current = sessions.value.find(session => session.id === sessionId)
    if (current?.archived) return false
    const nextPinned = !isSessionPinned(sessionId)
    pinInflight.add(sessionId)
    try {
      const runtime = await loadNativeWorkspaceRuntime()
      runtime.assertWorkbenchAccountToken(userId)
      if (chatHost.value?.pinSession) {
        await chatHost.value.pinSession(sessionId, nextPinned)
      } else if (activeOwnerId === userId && activeConversationSync && activeLease) {
        const epoch = historyEpoch
        await activeConversationSync.pin(sessionId, nextPinned)
        await refreshLocalSnapshot(epoch)
      } else {
        const lease = await runtime.acquireSharedNativeWorkspace(userId)
        const sync = runtime.createNativeConversationSync(userId, lease.workspace)
        try {
          runtime.assertWorkbenchAccountToken(userId)
          await sync.pin(sessionId, nextPinned)
        } finally {
          sync.close()
          lease.release()
        }
      }
      runtime.assertWorkbenchAccountToken(userId)
      return nextPinned
    } finally {
      pinInflight.delete(sessionId)
    }
  }

  // ==================== 会话操作与新建对话协调 ====================
  const pendingSessionAction = shallowRef<PendingWorkbenchSessionAction>()

  function requestSessionAction(request: PendingWorkbenchSessionAction) {
    pendingSessionAction.value = request
  }

  function clearSessionAction(expected?: PendingWorkbenchSessionAction) {
    if (!expected || pendingSessionAction.value === expected) {
      pendingSessionAction.value = undefined
    }
  }

  function triggerNewConversation() {
    chatHost.value?.onNewConversation?.()
  }

  return {
    status,
    statusLoaded,
    filesEnabled,
    chatEnabled,
    uploadsEnabled,
    refreshStatus,
    sessions,
    projects,
    moreSessions,
    listLoading,
    projectError,
    chatHost,
    retainHistory,
    registerChatHost,
    loadMoreSessions,
    refreshProjects,
    saveProject,
    deleteProject,
    moveConversationToProject,
    pinnedSessionIds,
    isSessionPinned,
    togglePinSession,
    pendingSessionAction,
    requestSessionAction,
    clearSessionAction,
    triggerNewConversation,
  }
})
