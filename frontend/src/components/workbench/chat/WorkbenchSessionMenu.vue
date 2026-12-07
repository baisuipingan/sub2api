<template>
  <WorkbenchActionMenu
    ref="actionMenu"
    :label="row ? t('workbench.sessionMenu.moreFor', { title: session.title }) : t('workbench.sessionMenu.more')"
    :trigger-class="row ? 'bs-chat-icon workbench-history-trigger' : 'bs-chat-icon'"
    :items="items"
    @select="select"
  />
  <BaseDialog v-if="moveOpen" :show="true" :title="t('workbench.sessionMenu.moveTitle')" @close="closeMove">
    <div class="space-y-3">
      <p class="break-words text-sm text-gray-500 dark:text-gray-400">{{ session.title }}</p>
      <Select
        v-if="moveOptions.length"
        v-model="selectedProject"
        :options="moveOptions"
        :disabled="moveBusy"
        :aria-label="t('workbench.sessionMenu.selectProject')"
      />
      <p v-else-if="moveBusy" role="status" class="text-sm text-gray-500">{{ t('workbench.project.loading') }}</p>
      <p v-if="moveError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ moveError }}</p>
    </div>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="moveBusy" @click="closeMove">{{ t('common.cancel') }}</button>
      <button
        type="button"
        class="btn btn-primary"
        :disabled="moveBusy || !moveOptions.length || (session.projectId ?? '') === selectedProject"
        @click="moveSession"
      >
        {{ t('workbench.sessionMenu.moveTitle') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { useNativeWorkbenchStore } from '@/stores/nativeWorkbench'
import { useWorkbenchStore } from '@/stores/workbench'
import { workbenchConversationRoute } from '@/router/workbenchConversation'
import type { WorkbenchSessionAction } from '@/workbench-native/sessionActions'
import type { NativeSession } from '@/workbench-native/workspace'
import WorkbenchActionMenu, { type WorkbenchAction } from './WorkbenchActionMenu.vue'

const { t } = useI18n()
const props = withDefaults(defineProps<{
  session: NativeSession
  row?: boolean
  busy?: boolean
  canPin?: boolean
  canBranch?: boolean
  canArchive?: boolean
  canExport?: boolean
  canRetrySync?: boolean
}>(), { canPin: true, canBranch: true, canArchive: true, canExport: true })
const emit = defineEmits<{ navigate: [] }>()
const router = useRouter()
const app = useAppStore()
const auth = useAuthStore()
const runtime = useNativeWorkbenchStore()
const workbenchStore = useWorkbenchStore()
const locked = computed(() => props.busy || (runtime.isSessionBusy ? runtime.isSessionBusy(props.session.id) : (runtime.busy && runtime.sessionId === props.session.id)))
const pinned = computed(() => workbenchStore.isSessionPinned?.(props.session.id) ?? false)
const actionMenu = ref<InstanceType<typeof WorkbenchActionMenu>>()
const moveOpen = ref(false)
const moveBusy = ref(false)
const moveError = ref('')
const selectedProject = ref('')
const moveOptions = ref<Array<{ value: string; label: string }>>([])

const items = computed<WorkbenchAction[]>(() => [
  ...(!props.session.archived && props.canPin !== false
    ? [{ id: 'pin', label: pinned.value ? t('workbench.sessionMenu.unpin') : t('workbench.sessionMenu.pin'), icon: 'pin' as const, disabled: locked.value }]
    : []),
  { id: 'rename', label: t('workbench.sessionMenu.rename'), icon: 'edit', disabled: locked.value },
  { id: 'branch', label: t('workbench.sessionMenu.branch'), icon: 'gitBranch', disabled: locked.value || props.canBranch === false },
  { id: 'move', label: t('workbench.sessionMenu.moveToProject'), icon: 'folder', disabled: locked.value },
  ...(!props.session.projectId ? [{ id: 'directory', label: t('workbench.sessionMenu.localDirectory'), icon: 'folder' as const }] : []),
  { id: 'export', label: t('workbench.sessionMenu.export'), icon: 'download', disabled: props.canExport === false },
  { id: 'open', label: t('workbench.sessionMenu.openInNewTab'), icon: 'externalLink' },
  ...(props.canRetrySync ? [{ id: 'sync', label: t('workbench.sessionMenu.retrySync'), icon: 'sync' as const, disabled: locked.value }] : []),
  { id: 'archive', label: props.session.archived ? t('workbench.sessionMenu.unarchive') : t('workbench.sessionMenu.archive'), icon: 'archiveBox', disabled: locked.value || props.canArchive === false },
  { id: 'delete', label: t('workbench.sessionMenu.delete'), icon: 'trash', danger: true, disabled: locked.value },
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
  try {
    const projects = await workbenchStore.refreshProjects(userId)
    if (!projects.length && !props.session.projectId) {
      moveError.value = t('workbench.project.emptyMoveHint')
      return
    }
    moveOptions.value = [
      { value: '', label: t('workbench.sidebar.conversations') },
      ...projects.map(project => ({ value: project.id, label: project.name })),
    ]
  } catch (cause) {
    moveError.value = cause instanceof Error ? cause.message : t('workbench.project.loadFailed')
  } finally {
    moveBusy.value = false
  }
}

async function moveSession() {
  const userId = auth.user?.id
  if (!userId || moveBusy.value || locked.value) return
  moveBusy.value = true
  moveError.value = ''
  try {
    const projectId = selectedProject.value || undefined
    await workbenchStore.moveConversationToProject(userId, props.session.id, projectId)
    moveOpen.value = false
  } catch (cause) {
    moveError.value = cause instanceof Error ? cause.message : t('workbench.sessionMenu.moveFailed')
  } finally {
    moveBusy.value = false
  }
}

async function select(id: string) {
  if (id === 'pin') {
    try {
      await workbenchStore.togglePinSession?.(props.session.id)
    } catch (cause) {
      app.showError(cause instanceof Error ? cause.message : t('workbench.sessionMenu.pinFailed'))
    }
    return
  }
  const target = workbenchConversationRoute(props.session.id)
  if (id === 'open') {
    window.open(router.resolve(target).href, '_blank', 'noopener,noreferrer')
    return
  }
  const userId = auth.user?.id
  if (!userId) return
  if (id === 'move') {
    await openMove(userId)
    return
  }
  const request = { userId, sessionId: props.session.id, action: id as WorkbenchSessionAction }
  workbenchStore.requestSessionAction(request)
  emit('navigate')
  try {
    const failure = await router.push(target)
    const route = router.currentRoute.value
    if (failure && (route.name !== target.name || route.params.conversationId !== target.params.conversationId)) {
      workbenchStore.clearSessionAction(request)
    }
  } catch {
    workbenchStore.clearSessionAction(request)
  }
}

defineExpose({
  openContextMenu: (event: MouseEvent) => actionMenu.value?.openAt({ x: event.clientX, y: event.clientY }),
})
</script>

<style scoped>
:deep(.workbench-history-trigger) {
  flex-shrink: 0;
  opacity: 0;
}
</style>
