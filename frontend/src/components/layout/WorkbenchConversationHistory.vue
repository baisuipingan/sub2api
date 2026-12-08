<template>
  <section
    v-if="showProjects || sessions.length || more"
    class="bs-chat-history workbench-conversation-history"
    :aria-label="showProjects ? t('workbench.sidebar.projectsAndChats') : t('workbench.sidebar.conversations')"
  >
    <div ref="scrollEl" class="bs-chat-history-scroll">
      <!-- 独立「置顶」分区（位于「项目」之上，容纳普通与项目内全部已置顶会话） -->
      <section v-if="pinnedSessions.length" class="workbench-pinned-section" :aria-label="t('workbench.sidebar.pinnedSection')">
        <div class="bs-chat-history-heading workbench-section-heading">
          <button
            type="button"
            class="workbench-section-toggle"
            :aria-expanded="!collapsedSections.pinned"
            :aria-controls="collapsedSections.pinned ? undefined : 'wb-sidebar-pinned-list'"
            :aria-label="t('workbench.sidebar.toggleSection', { name: t('workbench.sidebar.pinnedSection') })"
            @click="toggleSection('pinned')"
          >
            <span>{{ t('workbench.sidebar.pinnedSection') }}</span>
            <Icon :name="collapsedSections.pinned ? 'chevronRight' : 'chevronDown'" size="xs" class="workbench-section-arrow" aria-hidden="true" />
          </button>
        </div>
        <div v-show="!collapsedSections.pinned" id="wb-sidebar-pinned-list" class="workbench-section-list">
          <div
            v-for="session in pinnedSessions"
            :key="`pinned:${session.id}`"
            class="bs-chat-history-row workbench-pinned-row is-pinned"
            :class="{ active: session.id === currentId }"
            @contextmenu.prevent="emit('sessionContextMenu', session, $event, `pinned:${session.id}`)"
          >
            <RouterLink
              class="bs-chat-history-title workbench-pinned-link"
              :to="workbenchConversationRoute(session.id)"
              :title="session.title"
              @click="emit('navigate')"
            >
              <span class="workbench-pinned-title-text">{{ session.title }}</span>
              <span v-if="projectName(session)" class="workbench-pin-project-tag" :title="projectName(session)">
                <Icon name="folder" size="xs" aria-hidden="true" />
                <span>{{ projectName(session) }}</span>
              </span>
            </RouterLink>
            <Icon
              name="pin"
              size="xs"
              class="workbench-history-pin-badge"
              :title="t('workbench.sidebar.pinned')"
              :aria-label="t('workbench.sidebar.pinned')"
            />
            <span
              v-if="sessionStatusClass(session.id)"
              class="workbench-history-status"
              :class="sessionStatusClass(session.id)"
              :title="sessionStatusLabel(session.id)"
              :aria-label="sessionStatusLabel(session.id)"
            />
            <slot name="actions" :session="session" :menu-key="`pinned:${session.id}`" />
          </div>
        </div>
      </section>

      <!-- 项目分组（可整体折叠，并在各自文件夹内保留项目会话视图） -->
      <section v-if="showProjects" class="workbench-projects" :aria-label="t('workbench.sidebar.projects')">
        <div class="bs-chat-history-heading workbench-section-heading workbench-project-heading">
          <button
            type="button"
            class="workbench-section-toggle"
            :aria-expanded="!collapsedSections.projects"
            :aria-controls="collapsedSections.projects ? undefined : 'wb-sidebar-projects-list'"
            :aria-label="t('workbench.sidebar.toggleSection', { name: t('workbench.sidebar.projects') })"
            @click="toggleSection('projects')"
          >
            <span>{{ t('workbench.sidebar.projects') }}</span>
            <Icon :name="collapsedSections.projects ? 'chevronRight' : 'chevronDown'" size="xs" class="workbench-section-arrow" aria-hidden="true" />
          </button>
          <button
            ref="createProjectButton"
            type="button"
            class="bs-chat-icon"
            :aria-label="t('workbench.project.createTitle')"
            :title="t('workbench.project.createTitle')"
            @click="openProjectSettings()"
          >
            <Icon name="plus" size="sm" aria-hidden="true" />
          </button>
        </div>
        <div v-show="!collapsedSections.projects" id="wb-sidebar-projects-list" class="workbench-projects-body">
          <div v-for="project in projects" :key="project.id" class="workbench-project">
            <div
              class="workbench-project-row"
              :class="{ 'workbench-project-current': currentProjectId === project.id, 'workbench-project-expanded': expanded.has(project.id) }"
            >
              <button
                type="button"
                class="workbench-project-title"
                :title="project.name"
                :aria-expanded="expanded.has(project.id)"
                :aria-controls="expanded.has(project.id) ? `project-chats-${project.id}` : undefined"
                @click="toggleProject(project.id)"
              >
                <span class="workbench-project-glyph" aria-hidden="true">
                  <Icon v-if="expanded.has(project.id)" name="chevronDown" size="sm" />
                  <template v-else>
                    <Icon name="folder" size="sm" class="workbench-project-folder" />
                    <Icon name="chevronRight" size="sm" class="workbench-project-chevron" />
                  </template>
                </span>
                <span>{{ project.name }}</span>
              </button>
              <WorkbenchActionMenu
                :label="t('workbench.project.actionsFor', { name: project.name })"
                trigger-class="bs-chat-icon workbench-project-settings"
                :items="projectMenu"
                @select="selectProjectAction(project, $event)"
              />
              <RouterLink
                class="bs-chat-icon workbench-project-new"
                :to="workbenchProjectRoute(project.id)"
                :aria-label="t('workbench.project.newChatIn', { name: project.name })"
                :title="t('workbench.project.newChatTooltip')"
                @click="visitProject(project.id)"
              >
                <Icon name="plus" size="sm" aria-hidden="true" />
              </RouterLink>
            </div>
            <div v-if="expanded.has(project.id)" :id="`project-chats-${project.id}`" class="workbench-project-chats">
              <div
                v-for="session in activeByProject[project.id] ?? []"
                :key="session.id"
                class="bs-chat-history-row workbench-project-chat"
                :class="{ active: session.id === currentId, 'is-pinned': isPinned(session.id) }"
                @contextmenu.prevent="emit('sessionContextMenu', session, $event, `project:${session.id}`)"
              >
                <RouterLink class="workbench-project-chat-link" :to="workbenchConversationRoute(session.id)" @click="emit('navigate')">
                  <span
                    class="workbench-project-chat-dot"
                    :class="sessionStatusClass(session.id)"
                    aria-hidden="true"
                  />
                  <span class="workbench-project-chat-title" :title="session.title">{{ session.title }}</span>
                  <Icon
                    v-if="isPinned(session.id)"
                    name="pin"
                    size="xs"
                    class="workbench-history-pin-badge"
                    :title="t('workbench.sidebar.pinned')"
                    :aria-label="t('workbench.sidebar.pinned')"
                  />
                  <span v-if="sessionStatusLabel(session.id)" class="sr-only">{{ sessionStatusLabel(session.id) }}</span>
                  <time class="workbench-project-chat-time" :datetime="session.updatedAt" :title="formatDateTime(session.updatedAt)">{{ formatRelativeTime(session.updatedAt) }}</time>
                </RouterLink>
                <div v-if="$slots.actions" class="workbench-project-chat-actions"><slot name="actions" :session="session" :menu-key="`project:${session.id}`" /></div>
              </div>
              <p v-if="!activeByProject[project.id]?.length" class="workbench-project-empty">{{ t('workbench.project.emptyChats') }}</p>
            </div>
          </div>
          <p v-if="projectError" class="px-2 py-1 text-xs text-red-600 dark:text-red-400" role="alert">{{ projectError }}</p>
        </div>
      </section>

      <!-- 对话记录分组（自动扣除已移入顶部置顶区的独立会话，支持点击折叠） -->
      <section v-if="recentSessions.length || archivedSessions.length || more" class="workbench-conversations-section" :aria-label="t('workbench.sidebar.conversations')">
        <div class="bs-chat-history-heading workbench-section-heading workbench-threads-heading">
          <button
            type="button"
            class="workbench-section-toggle"
            :aria-expanded="!collapsedSections.conversations"
            :aria-controls="collapsedSections.conversations ? undefined : 'wb-sidebar-conversations-list'"
            :aria-label="t('workbench.sidebar.toggleSection', { name: t('workbench.sidebar.conversations') })"
            @click="toggleSection('conversations')"
          >
            <span>{{ t('workbench.sidebar.conversations') }}</span>
            <Icon :name="collapsedSections.conversations ? 'chevronRight' : 'chevronDown'" size="xs" class="workbench-section-arrow" aria-hidden="true" />
          </button>
        </div>

        <div v-show="!collapsedSections.conversations" id="wb-sidebar-conversations-list" class="workbench-section-list">
          <div
            v-for="session in recentSessions"
            :key="session.id"
            class="bs-chat-history-row"
            :class="{ active: session.id === currentId }"
            @contextmenu.prevent="emit('sessionContextMenu', session, $event, `recent:${session.id}`)"
          >
            <RouterLink class="bs-chat-history-title" :to="workbenchConversationRoute(session.id)" :title="session.title" @click="emit('navigate')">
              {{ session.title }}
            </RouterLink>
            <span
              v-if="sessionStatusClass(session.id)"
              class="workbench-history-status"
              :class="sessionStatusClass(session.id)"
              :title="sessionStatusLabel(session.id)"
              :aria-label="sessionStatusLabel(session.id)"
            />
            <slot name="actions" :session="session" :menu-key="`recent:${session.id}`" />
          </div>

          <details v-if="archivedSessions.length" ref="archive" class="workbench-history-archive">
            <summary>{{ t('workbench.sidebar.archived') }}</summary>
            <div
              v-for="session in archivedSessions"
              :key="session.id"
              class="bs-chat-history-row"
              :class="{ active: session.id === currentId }"
              @contextmenu.prevent="emit('sessionContextMenu', session, $event, `archived:${session.id}`)"
            >
              <RouterLink class="bs-chat-history-title" :to="workbenchConversationRoute(session.id)" :title="session.title" @click="emit('navigate')">
                {{ session.title }}
              </RouterLink>
              <span
                v-if="sessionStatusClass(session.id)"
                class="workbench-history-status"
                :class="sessionStatusClass(session.id)"
                :title="sessionStatusLabel(session.id)"
                :aria-label="sessionStatusLabel(session.id)"
              />
              <slot name="actions" :session="session" :menu-key="`archived:${session.id}`" />
            </div>
          </details>

          <div v-if="more" ref="sentinelEl" class="workbench-history-more">
            <span v-if="loading" class="workbench-history-loading" role="status">
              {{ t('workbench.sidebar.loadingMore') }}
            </span>
            <button v-else type="button" class="bs-chat-text-button" @click="requestLoadMore(true)">
              {{ t('workbench.sidebar.loadMore') }}
            </button>
          </div>
        </div>
      </section>
    </div>

    <WorkbenchProjectDialog
      v-if="settingsOpen && showProjects && ownerId"
      :key="editingProject?.id ?? 'new'"
      :user-id="ownerId"
      :project="editingProject"
      @close="settingsOpen = false"
      @saved="projectSaved"
    />
    <BaseDialog
      :show="!!projectToDelete"
      :title="t('workbench.project.deleteTitle')"
      width="narrow"
      :show-close-button="!deletingProject"
      :close-on-escape="!deletingProject"
      @close="cancelProjectDeletion"
    >
      <div v-if="projectToDelete" class="space-y-3 text-sm">
        <p>{{ t('workbench.project.deleteDescription', { name: projectToDelete.project.name }) }}</p>
        <p v-if="projectPreviewLoading" class="text-gray-500 dark:text-gray-400" role="status">{{ t('workbench.project.deletePreviewLoading') }}</p>
        <p v-else-if="projectDeletePreview" class="text-gray-500 dark:text-gray-400">
          {{ t('workbench.project.deletePreview', {
            conversations: projectDeletePreview.conversations,
            projectFiles: projectDeletePreview.project_files,
            exclusiveFiles: projectDeletePreview.exclusive_files,
          }) }}
        </p>
        <p v-else-if="projectPreviewFailed" class="text-gray-500 dark:text-gray-400" role="status">{{ t('workbench.project.deletePreviewFailed') }}</p>
        <label class="flex items-start gap-2">
          <input v-model="keepProjectFiles" type="checkbox" class="mt-0.5" :disabled="deletingProject || projectDeleteConflict" />
          {{ t('workbench.project.keepFiles') }}
        </label>
        <p class="text-gray-500 dark:text-gray-400">{{ t('workbench.project.deleteRetained') }}</p>
        <p v-if="projectDeleteActive" class="text-red-600 dark:text-red-400" role="alert">{{ t('workbench.project.deleteBusy') }}</p>
        <p v-else-if="projectDeleteError" class="text-red-600 dark:text-red-400" role="alert">{{ projectDeleteError }}</p>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-secondary" :disabled="deletingProject" @click="cancelProjectDeletion">
            {{ t('common.cancel') }}
          </button>
          <button
            type="button"
            class="btn btn-danger"
            :disabled="deletingProject || projectDeleteActive || projectDeleteConflict || projectPreviewLoading"
            @click="deleteProject"
          >
            {{ deletingProject ? t('workbench.chat.deleting') : t('workbench.project.deleteTitle') }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch, watchEffect } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import WorkbenchActionMenu, { type WorkbenchAction } from '@/components/workbench/chat/WorkbenchActionMenu.vue'
import WorkbenchProjectDialog from './WorkbenchProjectDialog.vue'
import { useAuthStore } from '@/stores/auth'
import { useWorkbenchStore } from '@/stores/workbench'
import { createWorkbenchAccountRequest } from '@/workbench-native/workspace/cloud'
import { compareTimestampDesc, NativeProjectFilesBusyError, NativeWorkspaceBusyError } from '@/workbench-native/workspace/types'
import type { NativeSession, NativeWorkspaceProject } from '@/workbench-native/workspace'
import { workbenchConversationRoute, workbenchProjectRoute } from '@/router/workbenchConversation'
import { formatDateTime, formatRelativeTime } from '@/utils/format'
import '@/components/workbench/chat/chat.css'

type SidebarSectionKey = 'pinned' | 'projects' | 'conversations'
interface CollapsedSectionState {
  pinned: boolean
  projects: boolean
  conversations: boolean
}
interface ProjectDeletePreview {
  conversations: number
  project_files: number
  exclusive_files: number
}

const DEFAULT_COLLAPSED: CollapsedSectionState = {
  pinned: false,
  projects: false,
  conversations: false,
}

const { t } = useI18n()
const props = withDefaults(defineProps<{
  sessions?: NativeSession[]
  projects?: NativeWorkspaceProject[]
  projectError?: string
  currentId?: string
  runningId?: string
  runningIds?: string[]
  approvalIds?: string[]
  completedIds?: string[]
  pinnedIds?: string[]
  more?: boolean
  loading?: boolean
}>(), { sessions: () => [] })
const emit = defineEmits<{
  loadMore: []
  navigate: []
  sessionContextMenu: [session: NativeSession, event: MouseEvent, menuKey: string]
}>()
defineSlots<{ actions?(props: { session: NativeSession; menuKey: string }): unknown }>()

const runningSet = computed(() => {
  const set = new Set(props.runningIds ?? [])
  if (props.runningId) set.add(props.runningId)
  return set
})
const approvalSet = computed(() => new Set(props.approvalIds ?? []))
const completedSet = computed(() => new Set(props.completedIds ?? []))

function sessionStatusClass(id: string): string {
  if (approvalSet.value.has(id)) return 'workbench-history-approval'
  if (runningSet.value.has(id)) return 'workbench-history-running'
  if (completedSet.value.has(id)) return 'workbench-history-completed'
  return ''
}

function sessionStatusLabel(id: string): string | undefined {
  if (approvalSet.value.has(id)) return t('workbench.sidebar.waitingApproval')
  if (runningSet.value.has(id)) return t('workbench.sidebar.running')
  if (completedSet.value.has(id)) return t('workbench.sidebar.completedUnread')
  return undefined
}

const auth = useAuthStore()
const workbenchStore = useWorkbenchStore()
const route = useRoute()
const router = useRouter()

const ownerId = computed(() => auth.user?.id)
const showProjects = computed(() => !!ownerId.value)
const projects = computed(() => props.projects ?? workbenchStore.projects)
const projectError = computed(() => props.projectError ?? workbenchStore.projectError)
const settingsOpen = ref(false)
const editingProject = shallowRef<NativeWorkspaceProject>()
const createProjectButton = ref<HTMLButtonElement>()
const projectToDelete = shallowRef<{ userId: number; project: NativeWorkspaceProject }>()
const deletingProject = ref(false)
const keepProjectFiles = ref(false)
const projectDeleteError = ref('')
const projectDeleteConflict = ref(false)
const projectDeletePreview = shallowRef<ProjectDeletePreview>()
const projectPreviewLoading = ref(false)
const projectPreviewFailed = ref(false)
const projectMenu = computed<WorkbenchAction[]>(() => [
  { id: 'settings', label: t('workbench.project.settingsTitle'), icon: 'cog' },
  { id: 'delete', label: t('workbench.project.deleteTitle'), icon: 'trash', danger: true },
])
const projectDeleteActive = computed(() => {
  const selection = projectToDelete.value
  return !!selection && props.sessions.some(session =>
    session.projectId === selection.project.id && (runningSet.value.has(session.id) || approvalSet.value.has(session.id)),
  )
})
const expanded = ref(new Set<string>())
const scrollEl = ref<HTMLElement>()
const sentinelEl = ref<HTMLElement>()

function sectionStorageKey(userId: number | undefined): string {
  return userId ? `hahacode:workbench:sidebar-sections:${userId}` : ''
}

function readCollapsedSections(userId: number | undefined): CollapsedSectionState {
  const key = sectionStorageKey(userId)
  if (!key || typeof localStorage === 'undefined') return { ...DEFAULT_COLLAPSED }
  try {
    const raw = localStorage.getItem(key)
    if (!raw) return { ...DEFAULT_COLLAPSED }
    const parsed = JSON.parse(raw) as Partial<CollapsedSectionState>
    return {
      pinned: Boolean(parsed.pinned),
      projects: Boolean(parsed.projects),
      conversations: Boolean(parsed.conversations),
    }
  } catch {
    return { ...DEFAULT_COLLAPSED }
  }
}

const collapsedSections = ref<CollapsedSectionState>(readCollapsedSections(ownerId.value))

function toggleSection(section: SidebarSectionKey) {
  collapsedSections.value = {
    ...collapsedSections.value,
    [section]: !collapsedSections.value[section],
  }
  const key = sectionStorageKey(ownerId.value)
  if (key && typeof localStorage !== 'undefined') {
    try {
      localStorage.setItem(key, JSON.stringify(collapsedSections.value))
    } catch { /* 存储不可用时仅保持内存态 */ }
  }
}

const draftProjectId = computed(() =>
  route.name === 'NativeWorkbenchChat' && !route.params.conversationId && typeof route.query.project === 'string'
    ? route.query.project
    : undefined,
)
const currentProjectId = computed(() => draftProjectId.value ?? props.sessions.find(session => session.id === props.currentId)?.projectId)
const effectivePinnedSet = computed(() => {
  const set = new Set(props.pinnedIds ?? [])
  const storePinned = workbenchStore.pinnedSessionIds
  if (storePinned) {
    for (const id of storePinned) set.add(id)
  }
  for (const session of props.sessions) {
    if (!session.archived && session.pinned) set.add(session.id)
  }
  return set
})

function isPinned(id: string): boolean {
  return effectivePinnedSet.value.has(id)
}

function sortByUpdatedDesc(list: NativeSession[]): NativeSession[] {
  return [...list].sort((a, b) => compareTimestampDesc(a.updatedAt, b.updatedAt) || b.id.localeCompare(a.id))
}

function sortSessions(list: NativeSession[], pinned: ReadonlySet<string>): NativeSession[] {
  return [...list].sort((a, b) => {
    const pinDiff = Number(pinned.has(b.id)) - Number(pinned.has(a.id))
    if (pinDiff !== 0) return pinDiff
    return compareTimestampDesc(a.updatedAt, b.updatedAt) || b.id.localeCompare(a.id)
  })
}

const projectNameById = computed(() => new Map(projects.value.map(project => [project.id, project.name])))
const visibleProjectIds = computed(() => new Set(projects.value.map(project => project.id)))

function projectName(session: NativeSession): string | undefined {
  if (!session.projectId || !showProjects.value) return undefined
  return projectNameById.value.get(session.projectId)
}

const pinnedSessions = computed(() =>
  props.sessions
    .filter(session => !session.archived && isPinned(session.id))
    .sort((a, b) => compareTimestampDesc(a.pinnedAt || a.updatedAt, b.pinnedAt || b.updatedAt) || b.id.localeCompare(a.id)),
)

const activeByProject = computed(() => {
  const groups: Record<string, NativeSession[]> = Object.create(null)
  for (const session of props.sessions) {
    if (!session.archived && session.projectId) (groups[session.projectId] ??= []).push(session)
  }
  for (const key of Object.keys(groups)) {
    groups[key] = sortSessions(groups[key]!, effectivePinnedSet.value)
  }
  return groups
})

// 独立置顶会话已置顶至顶部「置顶」区展示，此处不再重复出现
const recentSessions = computed(() =>
  sortByUpdatedDesc(
    props.sessions.filter(session =>
      !session.archived
      && !isPinned(session.id)
      && (!showProjects.value || !session.projectId || !visibleProjectIds.value.has(session.projectId))),
  ),
)

const archivedSessions = computed(() => sortByUpdatedDesc(props.sessions.filter(session => session.archived)))
const archive = ref<HTMLDetailsElement>()

watch(ownerId, id => {
  expanded.value = new Set()
  settingsOpen.value = false
  projectToDelete.value = undefined
  deletingProject.value = false
  collapsedSections.value = readCollapsedSections(id)
})
watch(currentProjectId, id => { if (id) expanded.value.add(id) }, { immediate: true })
watch(projectToDelete, async (selection, _, onCleanup) => {
  projectDeletePreview.value = undefined
  projectPreviewLoading.value = false
  projectPreviewFailed.value = false
  if (!selection?.project.cloudRevision) return
  const controller = new AbortController()
  const { signal } = controller
  onCleanup(() => controller.abort())
  const isCurrent = () => !signal.aborted && projectToDelete.value === selection && ownerId.value === selection.userId
  projectPreviewLoading.value = true
  try {
    const preview = await createWorkbenchAccountRequest(selection.userId).request<ProjectDeletePreview>(
      `/workbench/native-projects/${encodeURIComponent(selection.project.id)}/delete-preview`, { signal },
    )
    if (isCurrent()) projectDeletePreview.value = preview
  } catch {
    if (isCurrent()) projectPreviewFailed.value = true
  } finally {
    if (isCurrent()) projectPreviewLoading.value = false
  }
})

// 滚动翻页防重入保护：若单次自动拉取结束后条数未增加，暂停自动触发并等待用户手动点击
let autoLoadPaused = false
let lastLoadCount = -1

function requestLoadMore(manual = false) {
  if (!props.more || props.loading) return
  if (!manual && autoLoadPaused) return
  lastLoadCount = props.sessions.length
  emit('loadMore')
}

watch(() => props.sessions.length, (len, prev) => {
  if (len > (prev ?? 0)) {
    autoLoadPaused = false
  }
})

watch(() => props.loading, (isLoading, wasLoading) => {
  if (wasLoading && !isLoading && props.more && props.sessions.length <= lastLoadCount) {
    autoLoadPaused = true
  }
})

let observer: IntersectionObserver | undefined
function teardownObserver() {
  observer?.disconnect()
  observer = undefined
}

watch([scrollEl, sentinelEl, () => props.more, () => collapsedSections.value.conversations], ([root, sentinel, hasMore, collapsed]) => {
  teardownObserver()
  if (!root || !sentinel || !hasMore || collapsed || typeof IntersectionObserver !== 'function') return
  observer = new IntersectionObserver(entries => {
    if (entries.some(entry => entry.isIntersecting)) {
      requestLoadMore(false)
    }
  }, { root, rootMargin: '0px 0px 120px 0px' })
  observer.observe(sentinel)
}, { flush: 'post' })

onBeforeUnmount(() => {
  teardownObserver()
  projectToDelete.value = undefined
})

function toggleProject(id: string) {
  if (expanded.value.has(id)) expanded.value.delete(id)
  else expanded.value.add(id)
}
function visitProject(id: string) {
  expanded.value.add(id)
  emit('navigate')
}
function openProjectSettings(project?: NativeWorkspaceProject) {
  editingProject.value = project
  settingsOpen.value = true
}

function selectProjectAction(project: NativeWorkspaceProject, action: string) {
  if (action === 'settings') {
    openProjectSettings(project)
    return
  }
  const userId = ownerId.value
  if (action !== 'delete' || !userId || deletingProject.value) return
  projectDeleteError.value = ''
  projectDeleteConflict.value = false
  keepProjectFiles.value = false
  projectToDelete.value = { userId, project }
}

function cancelProjectDeletion() {
  if (!deletingProject.value) projectToDelete.value = undefined
}

async function deleteProject() {
  const selection = projectToDelete.value
  if (!selection || selection.userId !== ownerId.value || deletingProject.value || projectDeleteActive.value || projectDeleteConflict.value || projectPreviewLoading.value) return

  const isCurrent = () => projectToDelete.value === selection && ownerId.value === selection.userId
  const projectRoute = currentProjectId.value === selection.project.id ? route.fullPath : undefined
  deletingProject.value = true
  projectDeleteError.value = ''
  try {
    await workbenchStore.deleteProject(selection.userId, selection.project, keepProjectFiles.value)
  } catch (cause) {
    if (!isCurrent()) return
    deletingProject.value = false
    const reason = (cause as { reason?: string } | null)?.reason
    const conflict = reason === 'NATIVE_PROJECT_CONFLICT'
    projectDeleteConflict.value = conflict
    const busy = cause instanceof NativeProjectFilesBusyError || cause instanceof NativeWorkspaceBusyError || reason === 'NATIVE_PROJECT_BUSY'
    projectDeleteError.value = t(conflict ? 'workbench.project.deleteConflict'
      : busy ? 'workbench.project.deleteBusy' : 'workbench.project.deleteFailed')
    return
  }
  if (!isCurrent()) return
  const deletedId = selection.project.id
  expanded.value.delete(deletedId)
  deletingProject.value = false
  projectToDelete.value = undefined
  if (draftProjectId.value === deletedId || (projectRoute !== undefined && route.fullPath === projectRoute)) {
    await router.replace(workbenchConversationRoute())
  }
  await nextTick()
  if (ownerId.value === selection.userId) createProjectButton.value?.focus({ preventScroll: true })
}

function projectSaved(project: NativeWorkspaceProject) {
  const editing = editingProject.value !== undefined
  settingsOpen.value = false
  if (!editing) {
    visitProject(project.id)
    void router.push(workbenchProjectRoute(project.id))
  }
}

watchEffect(() => {
  if (archive.value && archivedSessions.value.some(session => session.id === props.currentId)) archive.value.open = true
})
</script>

<style scoped>
.workbench-conversation-history { height: 100%; }
.workbench-pinned-section { display: grid; grid-template-columns: minmax(0, 1fr); gap: 2px; margin-bottom: 10px; }
.workbench-projects { display: grid; grid-template-columns: minmax(0, 1fr); gap: 2px; margin-bottom: 10px; }
.workbench-projects-body { display: grid; grid-template-columns: minmax(0, 1fr); gap: 2px; }
.workbench-conversations-section { display: grid; grid-template-columns: minmax(0, 1fr); gap: 2px; }
.workbench-section-list { display: grid; grid-template-columns: minmax(0, 1fr); gap: 2px; }
.workbench-section-heading { min-height: 28px; gap: 4px; }
.workbench-section-toggle {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
  padding: 2px 4px;
  margin-inline-start: -4px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: inherit;
  font: inherit;
  cursor: pointer;
  transition: color 140ms ease, background-color 140ms ease;
}
.workbench-section-toggle:hover { color: #374151; background: rgba(15, 23, 42, 0.04); }
.dark .workbench-section-toggle:hover { color: #e2e8f0; background: rgba(255, 255, 255, 0.06); }
.workbench-section-toggle:focus-visible { outline: 2px solid #3478f6; outline-offset: -1px; }
.workbench-section-arrow { flex: none; opacity: 0.7; }
.workbench-pinned-link { display: flex; flex-direction: column; gap: 1px; min-width: 0; padding-block: 1px; }
.workbench-pinned-title-text { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.workbench-pin-project-tag {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 100%;
  font-size: 11px;
  font-weight: 400;
  line-height: 1.25;
  color: var(--bc-muted, #8d91a5);
}
.workbench-pin-project-tag > svg { flex: none; opacity: 0.78; }
.workbench-pin-project-tag > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.workbench-project-heading { min-height: 28px; }
.workbench-project-row { display: flex; align-items: center; min-width: 0; min-height: 34px; padding-inline-end: 3px; border-radius: 10px; transition: background-color 150ms ease; }
.workbench-project-row:hover, .workbench-project-row:focus-within { background: #f4f6fa; }
.dark .workbench-project-row:hover, .dark .workbench-project-row:focus-within { background: #262633; }
.workbench-project-current { background: #eef3ff; color: #3478f6; }
.dark .workbench-project-current { background: rgba(52, 120, 246, 0.16); color: #8ab4ff; }
.workbench-project-row > .bs-chat-icon { width: 26px; height: 28px; flex: none; color: var(--chat-nav-secondary, #7f8297); }
.workbench-project-title { display: flex; min-width: 0; min-height: 34px; align-items: center; flex: 1; gap: 8px; padding: 4px 3px 4px 9px; border-radius: 10px; text-align: start; font-size: 13.5px; font-weight: 500; color: inherit; cursor: pointer; }
.workbench-project-title > span:last-child { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.workbench-project-glyph { display: grid; width: 17px; flex: none; place-items: center; color: var(--chat-nav-secondary, #7f8297); }
.workbench-project-chevron { display: none; }
.workbench-project-title:focus-visible .workbench-project-folder { display: none; }
.workbench-project-title:focus-visible .workbench-project-chevron { display: block; }
.workbench-project-chats { display: grid; grid-template-columns: minmax(0, 1fr); gap: 2px; margin: 2px 0 6px 10px; padding-left: 8px; border-left: 1px solid #eceef4; }
.dark .workbench-project-chats { border-left-color: #2a2a3c; }
.workbench-project-chat.bs-chat-history-row { min-height: 32px; margin: 0; padding: 0; gap: 0; color: var(--chat-nav-secondary, #7f8297); }
.workbench-project-chat.active { color: #121537; background: #eef3ff; }
.dark .workbench-project-chat.active { color: #fff; background: rgba(52, 120, 246, 0.18); }
.workbench-project-chat-link { display: flex; min-width: 0; min-height: 32px; flex: 1; align-items: center; gap: 8px; padding: 4px 7px 4px 8px; border-radius: inherit; color: inherit; }
.workbench-project-chat-title { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 13px; }
.workbench-project-chat-dot { width: 5px; height: 5px; flex: none; border-radius: 50%; background: currentColor; opacity: .44; }
.workbench-project-chat-dot.workbench-history-running { background: #22a875; opacity: 1; animation: workbench-dot-pulse 1.6s ease-in-out infinite; }
.workbench-project-chat-dot.workbench-history-approval { background: #d97706; opacity: 1; animation: workbench-dot-pulse 1.2s ease-in-out infinite; }
.workbench-project-chat-dot.workbench-history-completed { background: #2563eb; opacity: 1; }
.workbench-project-chat-time { flex: 0 1 auto; min-width: 29px; max-width: 60px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; text-align: end; font-size: 11px; color: var(--bc-muted); }
.workbench-project-chat-actions { position: absolute; inset-inline-end: 3px; display: flex; pointer-events: none; }
.workbench-project-chat-actions :deep(.workbench-history-trigger) { width: 26px; height: 26px; pointer-events: auto; }
.workbench-project-empty { margin: 0; padding: 5px 8px 5px 21px; font-size: 12px; color: var(--bc-muted); }
.workbench-project-title:focus-visible, .workbench-project-chat-link:focus-visible, .workbench-project-row > .bs-chat-icon:focus-visible { outline: 2px solid #3478f6; outline-offset: -2px; }
.workbench-conversation-history :deep(.workbench-history-trigger) {
  flex-shrink: 0;
  opacity: 0;
  transition: opacity 120ms ease;
}
.bs-chat-history-row.active :deep(.workbench-history-trigger),
.bs-chat-history-row:hover :deep(.workbench-history-trigger),
.bs-chat-history-row:focus-within :deep(.workbench-history-trigger),
:deep(.workbench-history-trigger[aria-expanded="true"]) { opacity: 1; }
@media (hover: hover) and (pointer: fine) {
  .workbench-project-title:hover .workbench-project-folder { display: none; }
  .workbench-project-title:hover .workbench-project-chevron { display: block; }
  .workbench-project-row:not(:hover):not(:focus-within):not(.workbench-project-expanded):not(.workbench-project-current) > .workbench-project-new,
  .workbench-project-row:not(:hover):not(:focus-within) > :deep(.workbench-project-settings:not([aria-expanded="true"])),
  .workbench-project-chat:not(:hover):not(:focus-within):not(:has(.workbench-history-trigger[aria-expanded="true"])) :deep(.workbench-history-trigger) { opacity: 0; pointer-events: none; }
  .workbench-project-chat:is(:hover, :focus-within, :has(.workbench-history-trigger[aria-expanded="true"])):has(.workbench-project-chat-actions) .workbench-project-chat-time { opacity: 0; }
}
@media (hover: none), (pointer: coarse) {
  .workbench-project-chat-actions { position: static; margin-inline-end: 3px; }
  .workbench-project-chat-actions :deep(.workbench-history-trigger),
  .bs-chat-history-row :deep(.workbench-history-trigger) { opacity: 1; }
  .workbench-project-title, .workbench-project-chat-link { min-height: 40px; }
}
.workbench-threads-heading { padding-bottom: 4px; }
.workbench-history-archive { margin: 8px 0; }
.workbench-history-archive > summary { cursor: pointer; color: var(--bc-muted); padding: 6px 10px; font-size: 12px; }
.workbench-history-pin-badge { width: 12px; height: 12px; flex: none; color: #3478f6; opacity: 0.9; }
.dark .workbench-history-pin-badge { color: #8ab4ff; }
.workbench-history-more { padding: 4px 0 6px; text-align: center; }
.workbench-history-loading { display: inline-block; padding: 6px 8px; font-size: 12px; color: var(--bc-muted, #8d91a5); }
.workbench-history-status { width: 7px; height: 7px; flex: none; border-radius: 50%; }
.workbench-history-status.workbench-history-running { background: #22a875; animation: workbench-dot-pulse 1.6s ease-in-out infinite; }
.workbench-history-status.workbench-history-approval { background: #d97706; animation: workbench-dot-pulse 1.2s ease-in-out infinite; }
.workbench-history-status.workbench-history-completed { background: #2563eb; }
@keyframes workbench-dot-pulse {
  0%, 100% { transform: scale(1); opacity: 1; }
  50% { transform: scale(1.25); opacity: 0.55; }
}
@media (prefers-reduced-motion: reduce) {
  .workbench-history-status.workbench-history-running,
  .workbench-history-status.workbench-history-approval,
  .workbench-project-chat-dot.workbench-history-running,
  .workbench-project-chat-dot.workbench-history-approval {
    animation: none;
  }
}
</style>
