<template>
  <div class="wb-sidebar-section" :class="{ 'is-collapsed': collapsed }">
    <!-- 工作台高频主动作与导航 -->
    <div class="wb-sidebar-actions">
      <button
        v-if="chatEnabled"
        type="button"
        class="wb-new-chat-btn"
        :class="{ 'is-collapsed': collapsed }"
        :title="collapsed ? t('workbench.sidebar.newChat') : undefined"
        :aria-label="collapsed ? t('workbench.sidebar.newChat') : undefined"
        @click="startNewConversation"
      >
        <Icon name="plus" size="sm" class="wb-new-chat-icon" aria-hidden="true" />
        <span v-if="!collapsed" class="truncate">{{ t('workbench.sidebar.newChat') }}</span>
      </button>

      <RouterLink
        v-if="showReturn"
        :to="chatDestination"
        class="sidebar-link wb-nav-item"
        :class="{ 'sidebar-link-collapsed': collapsed }"
        :title="collapsed ? t('workbench.sidebar.returnToChat') : undefined"
        :aria-label="collapsed ? t('workbench.sidebar.returnToChat') : undefined"
        @click="emit('navigate', chatDestinationPath)"
      >
        <TicketSupportIcon class="h-5 w-5 flex-shrink-0" />
        <span class="sidebar-label" :class="{ 'sidebar-label-collapsed': collapsed }" :aria-hidden="collapsed ? 'true' : 'false'">
          {{ t('workbench.sidebar.returnToChat') }}
        </span>
      </RouterLink>

      <RouterLink
        v-if="filesEnabled"
        to="/workbench/files"
        class="sidebar-link wb-nav-item"
        :class="{
          'sidebar-link-active': route.name === 'WorkbenchFiles',
          'sidebar-link-collapsed': collapsed,
        }"
        :title="collapsed ? t('nav.workbenchFiles') : undefined"
        :aria-label="collapsed ? t('nav.workbenchFiles') : undefined"
        @click="emit('navigate', '/workbench/files')"
      >
        <FolderIcon class="h-5 w-5 flex-shrink-0" />
        <span class="sidebar-label" :class="{ 'sidebar-label-collapsed': collapsed }" :aria-hidden="collapsed ? 'true' : 'false'">
          {{ t('nav.workbenchFiles') }}
        </span>
      </RouterLink>

      <RouterLink
        v-if="chatEnabled && authStore.user"
        :to="marketDestination"
        class="sidebar-link wb-nav-item"
        :class="{
          'sidebar-link-active': route.name === 'WorkbenchSkills',
          'sidebar-link-collapsed': collapsed,
        }"
        :title="collapsed ? t('nav.workbenchExtensions') : undefined"
        :aria-label="collapsed ? t('nav.workbenchExtensions') : undefined"
        @click="emit('navigate', '/workbench/extensions')"
      >
        <PluginIcon class="h-5 w-5 flex-shrink-0" />
        <span class="sidebar-label" :class="{ 'sidebar-label-collapsed': collapsed }" :aria-hidden="collapsed ? 'true' : 'false'">
          {{ t('nav.workbenchExtensions') }}
        </span>
      </RouterLink>

      <!-- 收起态下保留一个展开查看历史对话的快捷图标按钮 -->
      <button
        v-if="collapsed && chatEnabled"
        type="button"
        class="sidebar-link sidebar-link-collapsed wb-nav-item"
        :title="t('workbench.sidebar.expandHistory')"
        :aria-label="t('workbench.sidebar.expandHistory')"
        @click="emit('expandSidebar')"
      >
        <Icon name="clock" size="md" class="h-5 w-5 flex-shrink-0" aria-hidden="true" />
      </button>
    </div>

    <!-- 展开态下的项目与对话历史滚动列表 -->
    <div v-if="!collapsed && chatEnabled" class="wb-sidebar-history">
      <WorkbenchConversationHistory
        :sessions="workbenchStore.sessions"
        :projects="workbenchStore.projects"
        :project-error="workbenchStore.projectError"
        :current-id="activeConversationId"
        :running-id="runningConversationId"
        :running-ids="runningConversationIds"
        :approval-ids="waitingApprovalIds"
        :completed-ids="completedUnreadIds"
        :more="workbenchStore.moreSessions"
        :loading="workbenchStore.listLoading"
        @navigate="emit('navigate')"
        @load-more="workbenchStore.loadMoreSessions()"
        @session-context-menu="openSessionContextMenu"
      >
        <template #actions="{ session, menuKey }">
          <WorkbenchSessionMenu
            :ref="el => bindSessionMenu(menuKey, el)"
            :session="session"
            row
            v-bind="sessionMenuOptions(session)"
            @navigate="emit('navigate')"
          />
        </template>
      </WorkbenchConversationHistory>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch, type ComponentPublicInstance } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { FolderIcon, PluginIcon, TicketSupportIcon } from '@/components/icons/OxaDuotoneIcons'
import WorkbenchConversationHistory from './WorkbenchConversationHistory.vue'
import WorkbenchSessionMenu from '@/components/workbench/chat/WorkbenchSessionMenu.vue'
import { useAuthStore } from '@/stores/auth'
import { useNativeWorkbenchStore } from '@/stores/nativeWorkbench'
import { useWorkbenchStore } from '@/stores/workbench'
import { rememberWorkbenchConversation, rememberedWorkbenchConversation, workbenchConversationRoute } from '@/router/workbenchConversation'
import type { NativeSession } from '@/workbench-native/workspace'

const props = defineProps<{
  collapsed: boolean
  chatEnabled: boolean
  filesEnabled: boolean
}>()

const emit = defineEmits<{
  navigate: [path?: string]
  expandSidebar: []
}>()

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()
const runtime = useNativeWorkbenchStore()
const workbenchStore = useWorkbenchStore()

const rememberedConversationId = ref<string>()

// 仅在启用对话助手时持有共享工作区历史订阅，离开工作台自动释放引用
watch(() => props.chatEnabled, (enabled, _prev, onCleanup) => {
  if (!enabled) return
  const release = workbenchStore.retainHistory()
  onCleanup(release)
}, { immediate: true })

watch(() => [authStore.user?.id, route.fullPath] as const, ([userId]) => {
  const conversationId = route.name === 'NativeWorkbenchChat' && typeof route.params.conversationId === 'string'
    ? route.params.conversationId
    : ''
  if (userId && conversationId) rememberWorkbenchConversation(userId, conversationId)
  rememberedConversationId.value = userId ? rememberedWorkbenchConversation(userId) : undefined
}, { immediate: true })

const activeConversationId = computed(() => {
  if (route.name !== 'NativeWorkbenchChat') return undefined
  return typeof route.params.conversationId === 'string' && route.params.conversationId
    ? route.params.conversationId
    : undefined
})

const runningConversationIds = computed(() => runtime.runningSessionIds ?? [])
const runningConversationId = computed(() =>
  runningConversationIds.value[0] ?? (runtime.busy && runtime.accountId === authStore.user?.id ? runtime.sessionId : undefined),
)
const waitingApprovalIds = computed(() => runtime.waitingApprovalSessionIds ?? [])
const completedUnreadIds = computed(() => [...(runtime.unreadCompletedSessionIds ?? [])])

const chatDestination = computed(() =>
  rememberedConversationId.value ? workbenchConversationRoute(rememberedConversationId.value) : '/workbench/native',
)

const chatDestinationPath = computed(() =>
  typeof chatDestination.value === 'string'
    ? chatDestination.value
    : `/workbench/native/${rememberedConversationId.value ?? ''}`,
)

const showReturn = computed(() =>
  props.chatEnabled
  && Boolean(rememberedConversationId.value)
  && route.name !== 'NativeWorkbenchChat',
)

const marketDestination = computed(() => ({
  name: 'WorkbenchSkills',
  query: {
    ...(route.name === 'NativeWorkbenchChat' && {
      conversation: typeof route.params.conversationId === 'string' && route.params.conversationId ? route.params.conversationId : 'new',
    }),
    ...(route.name === 'WorkbenchSkills' && typeof route.query.conversation === 'string' && { conversation: route.query.conversation }),
    ...(typeof route.query.project === 'string' && { project: route.query.project }),
  },
}))

const sessionMenus = new Map<string, InstanceType<typeof WorkbenchSessionMenu>>()

function bindSessionMenu(key: string, instance: Element | ComponentPublicInstance | null) {
  if (instance && 'openContextMenu' in instance) {
    sessionMenus.set(key, instance as InstanceType<typeof WorkbenchSessionMenu>)
  } else {
    sessionMenus.delete(key)
  }
}

function openSessionContextMenu(_session: NativeSession, event: MouseEvent, menuKey: string) {
  sessionMenus.get(menuKey)?.openContextMenu(event)
}

function sessionMenuOptions(session: NativeSession) {
  return workbenchStore.chatHost?.sessionMenuOptions(session) ?? {}
}

function startNewConversation() {
  emit('navigate', '/workbench/native')
  if (route.name === 'NativeWorkbenchChat') {
    workbenchStore.triggerNewConversation()
  } else {
    void router.push(workbenchConversationRoute())
  }
}
</script>

<style scoped>
.wb-sidebar-section {
  display: flex;
  flex: 1 1 auto;
  min-height: 0;
  flex-direction: column;
  gap: 8px;
}

.wb-sidebar-actions {
  display: flex;
  flex: 0 0 auto;
  flex-direction: column;
  gap: 4px;
}

.wb-sidebar-section.is-collapsed .wb-sidebar-actions {
  align-items: center;
}

.wb-new-chat-btn {
  display: flex;
  width: 100%;
  min-height: 38px;
  align-items: center;
  justify-content: center;
  gap: 8px;
  margin-bottom: 4px;
  border: 1px solid rgba(52, 120, 246, 0.22);
  border-radius: 12px;
  padding: 0 12px;
  background: rgba(52, 120, 246, 0.08);
  color: #2563eb;
  font-size: 13.5px;
  font-weight: 600;
  line-height: 20px;
  cursor: pointer;
  transition: background-color 150ms ease, border-color 150ms ease, transform 120ms ease, color 150ms ease;
}

.wb-new-chat-btn:hover {
  background: rgba(52, 120, 246, 0.14);
  border-color: rgba(52, 120, 246, 0.34);
}

.wb-new-chat-btn:active {
  background: rgba(52, 120, 246, 0.2);
  transform: scale(0.985);
}

.dark .wb-new-chat-btn {
  background: rgba(52, 120, 246, 0.16);
  border-color: rgba(96, 165, 250, 0.28);
  color: #93c5fd;
}

.dark .wb-new-chat-btn:hover {
  background: rgba(52, 120, 246, 0.24);
  border-color: rgba(96, 165, 250, 0.42);
  color: #bfdbfe;
}

.dark .wb-new-chat-btn:active {
  background: rgba(52, 120, 246, 0.3);
}

.wb-new-chat-btn.is-collapsed {
  width: 40px;
  height: 40px;
  min-height: 40px;
  padding: 0;
  border-radius: 11px;
}

.wb-new-chat-icon {
  flex: none;
}

.wb-nav-item:not(.sidebar-link-collapsed) {
  width: 100%;
  min-height: 36px;
  margin: 0;
  padding: 0 10px;
  border-radius: 10px;
  gap: 11px;
  transition: background-color 150ms ease, color 150ms ease;
}

.wb-nav-item:not(.sidebar-link-collapsed):hover {
  background: #f4f6fa;
}

.dark .wb-nav-item:not(.sidebar-link-collapsed):hover {
  background: #262633;
}

.wb-nav-item.sidebar-link-active:not(.sidebar-link-collapsed) {
  background: #eef3ff;
}

.dark .wb-nav-item.sidebar-link-active:not(.sidebar-link-collapsed) {
  background: rgba(52, 120, 246, 0.16);
}

.wb-sidebar-history {
  display: flex;
  flex: 1 1 auto;
  min-height: 0;
  flex-direction: column;
  margin-top: 6px;
  border-top: 1px solid #eceef4;
  padding-top: 10px;
}

.dark .wb-sidebar-history {
  border-top-color: #242436;
}
</style>
