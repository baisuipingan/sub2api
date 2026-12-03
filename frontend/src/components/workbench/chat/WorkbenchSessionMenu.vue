<template>
  <WorkbenchActionMenu
    :label="row ? `更多对话操作：${session.title}` : '更多对话操作'"
    :trigger-class="row ? 'bs-chat-icon workbench-history-trigger' : 'bs-chat-icon'"
    :items="items" @select="select"
  />
  <BaseDialog v-if="moveOpen" :show="true" title="移动对话" @close="closeMove">
    <div class="space-y-3">
      <p class="break-words text-sm text-gray-500">{{ session.title }}</p>
      <Select v-if="moveOptions.length" v-model="selectedProject" :options="moveOptions" :disabled="moveBusy"
        aria-label="选择项目" />
      <p v-else-if="moveBusy" role="status" class="text-sm text-gray-500">正在读取项目…</p>
      <p v-if="moveError" role="alert" class="text-sm text-red-600">{{ moveError }}</p>
    </div>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="moveBusy" @click="closeMove">取消</button>
      <button type="button" class="btn btn-primary" :disabled="moveBusy || !moveOptions.length || (session.projectId ?? '') === selectedProject"
        @click="moveSession">移动对话</button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import { useAuthStore } from '@/stores/auth'
import { useNativeWorkbenchStore } from '@/stores/nativeWorkbench'
import { workbenchConversationRoute } from '@/router/workbenchConversation'
import { requestedSessionAction, type WorkbenchSessionAction } from '@/workbench-native/sessionActions'
import { openNativeWorkspace, type NativeSession } from '@/workbench-native/workspace'
import { assertWorkbenchAccountToken } from '@/workbench-native/workspace/cloud'
import { createNativeProjectCloudSync, type NativeProjectCloudSync } from '@/workbench-native/workspace/projectCloudSync'
import { standaloneAgent } from '@/standalone-agent/mode'
import WorkbenchActionMenu, { type WorkbenchAction } from './WorkbenchActionMenu.vue'

const props = withDefaults(defineProps<{
  session: NativeSession
  row?: boolean
  busy?: boolean
  canBranch?: boolean
  canArchive?: boolean
  canExport?: boolean
  canRetrySync?: boolean
}>(), { canBranch: true, canArchive: true, canExport: true })
const emit = defineEmits<{ navigate: [] }>()
const router = useRouter()
const auth = useAuthStore()
const runtime = useNativeWorkbenchStore()
const locked = computed(() => props.busy || (runtime.busy && runtime.sessionId === props.session.id))
const moveOpen = ref(false)
const moveBusy = ref(false)
const moveError = ref('')
const selectedProject = ref('')
const moveOptions = ref<Array<{ value: string; label: string }>>([])
const items = computed<WorkbenchAction[]>(() => [
  { id: 'rename', label: '重命名对话', icon: 'edit', disabled: locked.value },
  { id: 'branch', label: '创建对话分支', icon: 'gitBranch', disabled: locked.value || props.canBranch === false },
  { id: 'move', label: '移动到项目', icon: 'folder', disabled: locked.value },
  ...(!standaloneAgent && !props.session.projectId ? [{ id: 'directory', label: '本机目录', icon: 'folder' as const }] : []),
  { id: 'export', label: '导出对话', icon: 'download', disabled: props.canExport === false },
  { id: 'open', label: '在新标签页打开', icon: 'externalLink' },
  ...(props.canRetrySync ? [{ id: 'sync', label: '重试同步', icon: 'sync' as const, disabled: locked.value }] : []),
  { id: 'archive', label: props.session.archived ? '取消归档' : '归档', icon: 'archiveBox', disabled: locked.value || props.canArchive === false },
  { id: 'delete', label: '删除对话', icon: 'trash', danger: true, disabled: locked.value },
])

function closeMove() {
  if (!moveBusy.value) moveOpen.value = false
}

async function openMove(userId: number) {
  moveOpen.value = true
  moveBusy.value = true
  moveError.value = ''
  moveOptions.value = []
  selectedProject.value = props.session.projectId ?? ''
  let workspace: Awaited<ReturnType<typeof openNativeWorkspace>> | undefined
  let sync: NativeProjectCloudSync | undefined
  try {
    assertWorkbenchAccountToken(userId)
    workspace = await openNativeWorkspace(userId)
    if (!standaloneAgent) sync = createNativeProjectCloudSync(userId, workspace)
    const projects = await (sync?.refresh() ?? workspace.listProjects())
    assertWorkbenchAccountToken(userId)
    if (!projects.length && !props.session.projectId) {
      moveError.value = '暂无项目。请先在侧栏创建项目。'
      return
    }
    moveOptions.value = [{ value: '', label: '对话记录' }, ...projects.map(project => ({ value: project.id, label: project.name }))]
  } catch (cause) {
    moveError.value = cause instanceof Error ? cause.message : '无法读取项目。'
  } finally {
    sync?.close()
    workspace?.close()
    moveBusy.value = false
  }
}

async function moveSession() {
  const userId = auth.user?.id
  if (!userId || moveBusy.value || locked.value) return
  moveBusy.value = true
  moveError.value = ''
  let workspace: Awaited<ReturnType<typeof openNativeWorkspace>> | undefined
  let sync: NativeProjectCloudSync | undefined
  try {
    assertWorkbenchAccountToken(userId)
    workspace = await openNativeWorkspace(userId)
    assertWorkbenchAccountToken(userId)
    if (!standaloneAgent) sync = createNativeProjectCloudSync(userId, workspace)
    const projectId = selectedProject.value || undefined
    if (sync) await sync.moveConversation(props.session.id, projectId)
    else await workspace.moveSessionToProject(props.session.id, projectId)
    moveOpen.value = false
  } catch (cause) {
    moveError.value = cause instanceof Error ? cause.message : '无法移动对话。'
  } finally {
    sync?.close()
    workspace?.close()
    moveBusy.value = false
  }
}

async function select(id: string) {
  const target = workbenchConversationRoute(props.session.id)
  if (id === 'open') { window.open(router.resolve(target).href, '_blank', 'noopener,noreferrer'); return }
  const userId = auth.user?.id
  if (!userId) return
  if (id === 'move') { await openMove(userId); return }
  const request = { userId, sessionId: props.session.id, action: id as WorkbenchSessionAction }
  requestedSessionAction.value = request
  emit('navigate')
  try {
    const failure = await router.push(target)
    const route = router.currentRoute.value
    if (failure && (route.name !== target.name || route.params.conversationId !== target.params.conversationId) &&
        requestedSessionAction.value === request) requestedSessionAction.value = undefined
  } catch {
    if (requestedSessionAction.value === request) requestedSessionAction.value = undefined
  }
}
</script>

<style>
.workbench-history-trigger { flex-shrink: 0; opacity: 0; }
.bs-chat-history-row.active .workbench-history-trigger,
.bs-chat-history-row:hover .workbench-history-trigger,
.bs-chat-history-row:focus-within .workbench-history-trigger,
.workbench-history-trigger[aria-expanded="true"] { opacity: 1; }
@media (hover: none) { .workbench-history-trigger { opacity: 1; } }
</style>
