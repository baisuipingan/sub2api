<template>
  <section v-if="showProjects || sessions.length || more" class="bs-chat-history workbench-conversation-history"
    :aria-label="showProjects ? '项目与对话' : '对话记录'">
    <div class="bs-chat-history-scroll">
      <section v-if="showProjects" class="workbench-projects" aria-label="项目">
        <div class="bs-chat-history-heading workbench-project-heading">
          <span>项目 <small v-if="standaloneAgent" class="workbench-project-scope">仅此浏览器</small></span>
          <button type="button" class="bs-chat-icon" aria-label="创建项目" title="创建项目" @click="openProjectSettings()">
            <Icon name="plus" size="sm" aria-hidden="true" />
          </button>
        </div>
        <div v-for="project in projects" :key="project.id" class="workbench-project">
          <div class="workbench-project-row" :class="{ 'workbench-project-current': currentProjectId === project.id, 'workbench-project-expanded': expanded.has(project.id) }">
            <button type="button" class="workbench-project-title" :title="project.name" :aria-expanded="expanded.has(project.id)"
              :aria-controls="expanded.has(project.id) ? `project-chats-${project.id}` : undefined" @click="toggleProject(project.id)">
              <span class="workbench-project-glyph" aria-hidden="true">
                <Icon v-if="expanded.has(project.id)" name="chevronDown" size="sm" />
                <template v-else>
                  <Icon name="folder" size="sm" class="workbench-project-folder" />
                  <Icon name="chevronRight" size="sm" class="workbench-project-chevron" />
                </template>
              </span>
              <span>{{ project.name }}</span>
            </button>
            <WorkbenchActionMenu :label="'项目操作：' + project.name" trigger-class="bs-chat-icon workbench-project-settings"
              :items="[{ id: 'settings', label: '项目设置', icon: 'cog' }]" @select="openProjectSettings(project)" />
            <RouterLink class="bs-chat-icon workbench-project-new" :to="workbenchProjectRoute(project.id)"
              :aria-label="'在项目中新建对话：' + project.name" title="在项目中新建对话" @click="visitProject(project.id)">
              <Icon name="plus" size="sm" aria-hidden="true" />
            </RouterLink>
          </div>
          <div v-if="expanded.has(project.id)" :id="`project-chats-${project.id}`" class="workbench-project-chats">
            <div v-for="session in activeByProject[project.id] ?? []" :key="session.id" class="bs-chat-history-row workbench-project-chat"
              :class="{ active: session.id === currentId }">
              <RouterLink class="workbench-project-chat-link" :to="workbenchConversationRoute(session.id)" @click="emit('navigate')">
                <span class="workbench-project-chat-dot" :class="{ 'workbench-history-running': runningId === session.id }" aria-hidden="true" />
                <span class="workbench-project-chat-title" :title="session.title">{{ session.title }}</span>
                <span v-if="runningId === session.id" class="sr-only">正在运行</span>
                <time class="workbench-project-chat-time" :datetime="session.updatedAt" :title="formatDateTime(session.updatedAt)">{{ formatRelativeTime(session.updatedAt) }}</time>
              </RouterLink>
              <div v-if="$slots.actions" class="workbench-project-chat-actions"><slot name="actions" :session="session" /></div>
            </div>
            <p v-if="!activeByProject[project.id]?.length" class="workbench-project-empty">暂无对话</p>
          </div>
        </div>
        <p v-if="projectError" class="px-2 py-1 text-xs text-red-600" role="alert">{{ projectError }}</p>
      </section>
      <div v-if="activeSessions.length || archivedSessions.length || more" class="bs-chat-history-heading workbench-threads-heading">对话记录</div>
      <div v-for="session in activeSessions" :key="session.id" class="bs-chat-history-row" :class="{ active: session.id === currentId }">
        <RouterLink class="bs-chat-history-title" :to="workbenchConversationRoute(session.id)" :title="session.title" @click="emit('navigate')">{{ session.title }}</RouterLink>
        <span v-if="runningId === session.id" class="workbench-history-running" aria-label="正在运行" />
        <slot name="actions" :session="session" />
      </div>
      <details v-if="archivedSessions.length" ref="archive" class="workbench-history-archive">
        <summary>已归档</summary>
        <div v-for="session in archivedSessions" :key="session.id" class="bs-chat-history-row" :class="{ active: session.id === currentId }">
          <RouterLink class="bs-chat-history-title" :to="workbenchConversationRoute(session.id)" :title="session.title" @click="emit('navigate')">{{ session.title }}</RouterLink>
          <span v-if="runningId === session.id" class="workbench-history-running" aria-label="正在运行" />
          <slot name="actions" :session="session" />
        </div>
      </details>
      <button v-if="more" type="button" class="bs-chat-text-button" :disabled="loading" @click="emit('loadMore')">更多对话</button>
    </div>
    <WorkbenchProjectDialog v-if="settingsOpen && showProjects && ownerId" :key="editingProject?.id ?? 'new'"
      :user-id="ownerId" :project="editingProject" @close="settingsOpen = false" @saved="projectSaved" />
  </section>
</template>

<script setup lang="ts">
import { computed, ref, shallowRef, watch, watchEffect } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import WorkbenchActionMenu from '@/components/workbench/chat/WorkbenchActionMenu.vue'
import WorkbenchProjectDialog from './WorkbenchProjectDialog.vue'
import { useAuthStore } from '@/stores/auth'
import { openNativeWorkspace, type NativeSession, type NativeWorkspaceProject } from '@/workbench-native/workspace'
import { workbenchConversationRoute, workbenchProjectRoute } from '@/router/workbenchConversation'
import { createNativeProjectCloudSync, type NativeProjectCloudSync } from '@/workbench-native/workspace/projectCloudSync'
import { standaloneAgent } from '@/standalone-agent/mode'
import { formatDateTime, formatRelativeTime } from '@/utils/format'
import '@/components/workbench/chat/chat.css'

const props = withDefaults(defineProps<{
  sessions?: NativeSession[]
  currentId?: string
  runningId?: string
  more?: boolean
  loading?: boolean
  parentSyncsProjects?: boolean
}>(), { sessions: () => [] })
const emit = defineEmits<{ loadMore: []; navigate: [] }>()
defineSlots<{ actions?(props: { session: NativeSession }): unknown }>()
const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const ownerId = computed(() => auth.user?.id)
const showProjects = computed(() => !!ownerId.value)
const projects = shallowRef<NativeWorkspaceProject[]>([])
const settingsOpen = ref(false)
const editingProject = shallowRef<NativeWorkspaceProject>()
const expanded = ref(new Set<string>())
const projectError = ref('')
const draftProjectId = computed(() => route.name === 'NativeWorkbenchChat' && !route.params.conversationId &&
  typeof route.query.project === 'string' ? route.query.project : undefined)
const currentProjectId = computed(() => draftProjectId.value ?? props.sessions.find(session => session.id === props.currentId)?.projectId)
const activeByProject = computed(() => {
  const groups: Record<string, NativeSession[]> = Object.create(null)
  for (const session of props.sessions) {
    if (!session.archived && session.projectId) (groups[session.projectId] ??= []).push(session)
  }
  return groups
})
const visibleProjectIds = computed(() => new Set(projects.value.map(project => project.id)))
const activeSessions = computed(() => props.sessions.filter(session =>
  !session.archived && (!showProjects.value || !session.projectId || !visibleProjectIds.value.has(session.projectId))))
const archivedSessions = computed(() => props.sessions.filter(session => session.archived))
const archive = ref<HTMLDetailsElement>()

watch(ownerId, (id, _previous, onCleanup) => {
  projects.value = []
  expanded.value = new Set()
  settingsOpen.value = false
  projectError.value = ''
  if (!id) return
  let stopped = false
  let revision = 0
  let workspace: Awaited<ReturnType<typeof openNativeWorkspace>> | undefined
  let projectSync: NativeProjectCloudSync | undefined
  let unobserve: (() => void) | undefined
  onCleanup(() => { stopped = true; unobserve?.(); projectSync?.close(); workspace?.close() })
  async function refresh(opened: Awaited<ReturnType<typeof openNativeWorkspace>>) {
    const generation = ++revision
    try {
      const current = await opened.listProjects()
      if (!stopped && generation === revision) {
        projects.value = current
        projectError.value = ''
      }
    } catch (cause) {
      if (!stopped && generation === revision) projectError.value = cause instanceof Error ? cause.message : '无法读取项目。'
    }
  }
  void openNativeWorkspace(id).then(opened => {
    if (stopped) { opened.close(); return }
    workspace = opened
    unobserve = opened.observe(event => {
      if (event.type === 'project' || (event.type === 'files' && event.projectId)) void refresh(opened)
    })
    if (!standaloneAgent && !props.parentSyncsProjects) {
      projectSync = createNativeProjectCloudSync(id, opened)
      void projectSync.refresh().catch(() => {
        if (!stopped) projectError.value = '暂时无法同步项目。'
      })
    }
    return refresh(opened)
  }).catch(cause => { if (!stopped) projectError.value = cause instanceof Error ? cause.message : '无法打开项目。' })
}, { immediate: true })
watch(currentProjectId, id => { if (id) expanded.value.add(id) }, { immediate: true })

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
function projectSaved(project: NativeWorkspaceProject) {
  const editing = editingProject.value !== undefined
  settingsOpen.value = false
  projects.value = [project, ...projects.value.filter(item => item.id !== project.id)]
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
.workbench-projects { display: grid; grid-template-columns: minmax(0, 1fr); gap: 2px; margin-bottom: 16px; }
.workbench-project-heading { min-height: 32px; }
.workbench-project-scope { margin-inline-start: 4px; color: var(--bc-muted); font-size: 11px; font-weight: 400; }
.workbench-project-row { display: flex; align-items: center; min-width: 0; min-height: 34px; padding-inline-end: 3px; border-radius: 8px; }
.workbench-project-row:hover, .workbench-project-row:focus-within { background: rgb(128 128 128 / 9%); }
.workbench-project-current { background: rgb(128 128 128 / 11%); }
.workbench-project-row > .bs-chat-icon { width: 26px; height: 28px; flex: none; color: var(--chat-nav-secondary, var(--bc-muted)); }
.workbench-project-title { display: flex; min-width: 0; min-height: 34px; align-items: center; flex: 1; gap: 8px; padding: 4px 3px 4px 9px; border-radius: 8px; text-align: start; font-size: 14px; color: inherit; cursor: pointer; }
.workbench-project-title > span:last-child { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.workbench-project-glyph { display: grid; width: 17px; flex: none; place-items: center; color: var(--chat-nav-secondary, var(--bc-muted)); }
.workbench-project-chevron { display: none; }
.workbench-project-title:focus-visible .workbench-project-folder { display: none; }
.workbench-project-title:focus-visible .workbench-project-chevron { display: block; }
.workbench-project-chats { display: grid; grid-template-columns: minmax(0, 1fr); gap: 1px; margin: 2px 0 5px 10px; }
.workbench-project-chat.bs-chat-history-row { min-height: 32px; margin: 0; padding: 0; gap: 0; color: var(--chat-nav-secondary, var(--bc-muted)); }
.workbench-project-chat.active { color: inherit; background: rgb(128 128 128 / 14%); }
.workbench-project-chat-link { display: flex; min-width: 0; min-height: 32px; flex: 1; align-items: center; gap: 8px; padding: 4px 7px 4px 8px; border-radius: inherit; color: inherit; }
.workbench-project-chat-title { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.workbench-project-chat-dot { width: 5px; height: 5px; flex: none; border-radius: 50%; background: currentColor; opacity: .44; }
.workbench-project-chat-dot.workbench-history-running { background: #22a875; opacity: 1; }
.workbench-project-chat-time { flex: 0 1 auto; min-width: 29px; max-width: 60px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; text-align: end; font-size: 11px; color: var(--bc-muted); }
.workbench-project-chat-actions { position: absolute; inset-inline-end: 3px; display: flex; pointer-events: none; }
.workbench-project-chat-actions :deep(.workbench-history-trigger) { width: 26px; height: 26px; pointer-events: auto; }
.workbench-project-empty { margin: 0; padding: 5px 8px 5px 21px; font-size: 12px; color: var(--bc-muted); }
.workbench-project-title:focus-visible, .workbench-project-chat-link:focus-visible, .workbench-project-row > .bs-chat-icon:focus-visible { outline: 2px solid #2b7fff; outline-offset: -2px; }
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
  .workbench-project-chat-actions :deep(.workbench-history-trigger) { opacity: 1; }
  .workbench-project-title, .workbench-project-chat-link { min-height: 40px; }
}
.workbench-threads-heading { padding-bottom: 5px; }
.workbench-history-archive { margin: 8px 0; }
.workbench-history-archive > summary { cursor: pointer; color: var(--bc-muted); padding: 6px 10px; font-size: 12px; }
.workbench-history-running { width: 6px; height: 6px; flex: none; border-radius: 50%; background: #22a875; }
</style>
