<template>
  <component :is="shellComponent" v-bind="shellBindings">
    <div class="workbench-chat-layout" :class="{ 'chat-sidebar-collapsed': collapsed, 'chat-mobile-open': mobileOpen, 'is-standalone': standaloneAgent }">
      <button v-if="mobileOpen && !desktop" class="chat-nav-backdrop" tabindex="-1" :aria-label="standaloneAgent ? '关闭导航' : '关闭对话列表'" @click="closeMobile()" />

      <aside
        :id="sidebarId"
        ref="sidebarRef"
        class="chat-navigation"
        :inert="!desktop && !mobileOpen"
        :aria-hidden="!desktop && !mobileOpen ? true : undefined"
        :role="!desktop && mobileOpen ? 'dialog' : undefined"
        :aria-modal="!desktop && mobileOpen ? true : undefined"
        :aria-label="standaloneAgent ? '工作台导航' : '对话列表'"
      >
        <div v-if="standaloneAgent" class="chat-brand-row">
          <RouterLink :to="chatEnabled === false ? '/workbench/files' : chatDestination" class="chat-brand" :title="appStore.siteName" @click="closeMobile(false)">
            <img v-if="appStore.publicSettingsLoaded" :src="siteLogo || '/logo.svg'" alt="" width="24" height="24" />
            <span v-if="!collapsed">{{ appStore.siteName }}</span>
            <span v-else class="sr-only">{{ appStore.siteName }}</span>
          </RouterLink>
          <button v-if="!desktop" ref="closeButtonRef" type="button" class="chat-nav-icon" aria-label="关闭导航" @click="closeMobile()"><Icon name="x" size="md" /></button>
          <button v-else-if="!collapsed" type="button" class="chat-nav-icon" aria-label="收起侧栏" @click="appStore.toggleSidebar()"><Icon name="chevronLeft" size="sm" /></button>
        </div>
        <div v-else class="chat-panel-head">
          <span v-if="!collapsed" class="chat-panel-kicker">对话</span>
          <button v-if="!desktop" ref="closeButtonRef" type="button" class="chat-nav-icon" aria-label="关闭对话列表" @click="closeMobile()"><Icon name="x" size="md" /></button>
          <button v-else type="button" class="chat-nav-icon" :aria-label="collapsed ? '展开对话列表' : '收起对话列表'" :title="collapsed ? '展开对话列表' : '收起对话列表'" @click="togglePanel">
            <Icon :name="collapsed ? 'chevronRight' : 'chevronLeft'" size="sm" />
          </button>
        </div>

        <nav class="chat-module-nav" aria-label="工作台功能">
          <RouterLink v-if="showReturn" :to="chatDestination" class="chat-nav-link chat-current-link" :title="collapsed ? '返回对话' : undefined" @click="closeMobile(false)">
            <Icon name="chatBubble" size="sm" /><span :class="{ 'sr-only': collapsed }">返回对话</span>
          </RouterLink>
          <button v-if="chatEnabled !== false" type="button" class="chat-nav-link chat-new-conversation" :title="collapsed ? '新建对话' : undefined" @click="newConversation">
            <Icon name="edit" size="sm" /><span v-if="!collapsed">新建对话</span><span v-else class="sr-only">新建对话</span>
          </button>
          <RouterLink v-if="filesEnabled" to="/workbench/files" class="chat-nav-link" :class="{ 'chat-nav-selected': route.name === 'WorkbenchFiles' }" :title="collapsed ? t('nav.workbenchFiles') : undefined" @click="closeMobile(false)">
            <Icon name="document" size="sm" /><span :class="{ 'sr-only': collapsed }">{{ t('nav.workbenchFiles') }}</span>
          </RouterLink>
          <RouterLink v-if="chatEnabled !== false && authStore.user" :to="marketDestination" class="chat-nav-link"
            :class="{ 'chat-nav-selected': route.name === 'WorkbenchSkills' }"
            :title="collapsed ? t('nav.workbenchExtensions') : undefined" @click="closeMobile(false)">
            <Icon name="plugin" size="sm" /><span :class="{ 'sr-only': collapsed }">{{ t('nav.workbenchExtensions') }}</span>
          </RouterLink>
        </nav>

        <div class="chat-history-spacer">
          <slot v-if="!collapsed && chatEnabled !== false" name="history" :close="() => closeMobile(false)">
            <WorkbenchConversationHistory :sessions="history.sessions.value" :current-id="rememberedConversationId"
              :running-id="runningConversationId" :more="history.more.value" :loading="history.loading.value"
              @navigate="closeMobile(false)" @load-more="history.loadMore()">
              <template #actions="{ session }">
                <slot name="history-actions" :session="session" :chat-destination="chatDestination">
                  <WorkbenchSessionMenu :session="session" row @navigate="closeMobile(false)" />
                </slot>
              </template>
            </WorkbenchConversationHistory>
          </slot>
        </div>

        <footer v-if="standaloneAgent" class="chat-sidebar-footer">
          <RouterLink to="/workbench/model-settings" class="chat-nav-link chat-admin-entry" title="模型设置" @click="closeMobile(false)">
            <Icon name="cog" size="sm" /><span :class="{ 'sr-only': collapsed }">模型设置</span>
          </RouterLink>
          <div class="chat-global-actions">
            <LocaleSwitcher placement="top" :compact="collapsed" />
            <button type="button" class="chat-nav-icon" :title="isDark ? '切换浅色模式' : '切换深色模式'" :aria-label="isDark ? '切换浅色模式' : '切换深色模式'" @click="toggleTheme"><Icon :name="isDark ? 'sun' : 'moon'" size="sm" /></button>
            <button v-if="desktop && collapsed" type="button" class="chat-nav-icon" aria-label="展开侧栏" @click="appStore.toggleSidebar()"><Icon name="chevronRight" size="sm" /></button>
          </div>
        </footer>
      </aside>

      <div class="chat-main-column">
        <header class="chat-mobile-header" :inert="mobileOpen && !desktop">
          <button ref="mobileTriggerRef" type="button" class="chat-nav-icon" :aria-label="standaloneAgent ? '打开工作台导航' : '打开对话列表'" :aria-expanded="mobileOpen" :aria-controls="sidebarId" @click="openMobile"><Icon name="menu" size="md" /></button>
          <span>{{ mobileTitle || '对话助手' }}</span>
          <button v-if="chatEnabled !== false" type="button" class="chat-nav-icon" aria-label="新建对话" @click="newConversation"><Icon name="edit" size="sm" /></button>
        </header>
        <component :is="standaloneAgent ? 'main' : 'div'" ref="mainRef" class="chat-layout-main" :inert="mobileOpen && !desktop" tabindex="-1"><slot /></component>
      </div>
    </div>
  </component>
</template>

<script setup lang="ts">
import { computed, inject, nextTick, onBeforeUnmount, onMounted, ref, useId, useSlots, watch } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAppStore, useAuthStore } from '@/stores'
import { useWorkspaceNavigationStore } from '@/stores/workspaceNavigation'
import { useNativeWorkbenchStore } from '@/stores/nativeWorkbench'
import { useWorkbenchConversationHistory } from '@/composables/useWorkbenchConversationHistory'
import { sanitizeUrl } from '@/utils/url'
import AppLayout from './AppLayout.vue'
import WorkbenchConversationHistory from './WorkbenchConversationHistory.vue'
import WorkbenchSessionMenu from '@/components/workbench/chat/WorkbenchSessionMenu.vue'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import Icon from '@/components/icons/Icon.vue'
import { standaloneAgent } from '@/standalone-agent/mode'
import { rememberWorkbenchConversation, rememberedWorkbenchConversation, workbenchConversationRoute } from '@/router/workbenchConversation'
import { appShellKey } from './shell'

const { t } = useI18n()
const props = withDefaults(defineProps<{ filesEnabled?: boolean; mobileTitle?: string; chatEnabled?: boolean }>(), { chatEnabled: true })
const emit = defineEmits<{ newConversation: [] }>()
const route = useRoute()
const appStore = useAppStore(), authStore = useAuthStore()
const runtime = useNativeWorkbenchStore()
const slots = useSlots()
const navigation = useWorkspaceNavigationStore()
const rememberedConversationId = ref<string>()
const insideShell = inject(appShellKey, false)
const useProductLayout = !standaloneAgent && !insideShell
const shellComponent = useProductLayout ? AppLayout : 'div'
const shellBindings = standaloneAgent
  ? { class: 'standalone-chat-shell' }
  : useProductLayout
    ? { immersive: true }
    : {}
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
const history = useWorkbenchConversationHistory(computed(() => authStore.user?.id), computed(() => !slots.history && props.chatEnabled !== false))
const runningConversationId = computed(() => runtime.busy && runtime.accountId === authStore.user?.id ? runtime.sessionId : undefined)
const chatDestination = computed(() => rememberedConversationId.value ? workbenchConversationRoute(rememberedConversationId.value) : '/workbench/native')
const showReturn = computed(() => Boolean(rememberedConversationId.value) && props.chatEnabled !== false && route.params.conversationId !== rememberedConversationId.value)
const sidebarId = `chat-navigation-${useId()}`
const desktopQuery = window.matchMedia('(min-width: 1024px)')
const desktop = ref(desktopQuery.matches), mobileOpen = ref(false)
const panelCollapsed = ref(false)
const PANEL_KEY = 'hahacode-chat-panel-collapsed'
if (!standaloneAgent) {
  try { panelCollapsed.value = localStorage.getItem(PANEL_KEY) === '1' } catch { /* Preference storage can be unavailable. */ }
}
const collapsed = computed(() => desktop.value && (standaloneAgent ? Boolean(appStore.sidebarCollapsed) : panelCollapsed.value))
const sidebarRef = ref<HTMLElement | null>(null), mainRef = ref<HTMLElement | null>(null)
const closeButtonRef = ref<HTMLButtonElement | null>(null), mobileTriggerRef = ref<HTMLButtonElement | null>(null)
const isDark = ref(document.documentElement.classList.contains('dark'))
const siteLogo = computed(() => sanitizeUrl(appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
let previousOverflow: string | null = null

function toggleTheme() {
  isDark.value = !isDark.value
  document.documentElement.classList.toggle('dark', isDark.value)
  localStorage.setItem('theme', isDark.value ? 'dark' : 'light')
}
function togglePanel() {
  panelCollapsed.value = !panelCollapsed.value
  try { localStorage.setItem(PANEL_KEY, panelCollapsed.value ? '1' : '0') } catch { /* Preference storage can be unavailable. */ }
}
function newConversation() {
  closeMobile(false)
  emit('newConversation')
  mainRef.value?.focus()
}
async function openMobile() { mobileOpen.value = true; await nextTick(); closeButtonRef.value?.focus() }
function closeMobile(restoreFocus = true) {
  if (!mobileOpen.value) return
  mobileOpen.value = false
  if (restoreFocus) void nextTick(() => mobileTriggerRef.value?.focus())
}
function viewportChanged(event: MediaQueryListEvent) { desktop.value = event.matches; if (event.matches) closeMobile(false) }
function handleNavigationKey(event: KeyboardEvent) {
  if (!mobileOpen.value || desktop.value || event.defaultPrevented) return
  const active = document.activeElement
  if (active?.closest('[role="dialog"], .select-dropdown-portal') && !sidebarRef.value?.contains(active)) return
  if (event.key === 'Escape') { event.preventDefault(); closeMobile(); return }
  if (event.key !== 'Tab') return
  const focusable = 'a[href], button:not([disabled]), input:not([disabled]), summary, [tabindex="0"]'
  const items = [...(sidebarRef.value?.querySelectorAll<HTMLElement>(focusable) ?? [])].filter(el => {
    const closed = el.closest('details:not([open])')
    return (!closed || closed.querySelector('summary') === el) &&
      getComputedStyle(el).display !== 'none' && getComputedStyle(el).visibility !== 'hidden'
  })
  const first = items[0], last = items[items.length - 1]
  if (event.shiftKey && (active === first || !sidebarRef.value?.contains(active))) { event.preventDefault(); last?.focus() }
  else if (!event.shiftKey && (active === last || !sidebarRef.value?.contains(active))) { event.preventDefault(); first?.focus() }
}
watch(mobileOpen, open => {
  if (open) { previousOverflow = document.body.style.overflow; document.body.style.overflow = 'hidden' }
  else if (previousOverflow !== null) { document.body.style.overflow = previousOverflow; previousOverflow = null }
})
watch(() => [authStore.user?.id, route.fullPath] as const, ([userID]) => {
  navigation.syncUser(userID ?? null)
  navigation.remember(route)
  const conversationId = route.name === 'NativeWorkbenchChat' && typeof route.params.conversationId === 'string' ? route.params.conversationId : ''
  if (userID && conversationId) rememberWorkbenchConversation(userID, conversationId)
  rememberedConversationId.value = userID ? rememberedWorkbenchConversation(userID) : undefined
  closeMobile(false)
}, { immediate: true })
onMounted(() => {
  if (standaloneAgent) {
    const savedTheme = localStorage.getItem('theme')
    isDark.value = savedTheme === 'dark' || (!savedTheme && window.matchMedia('(prefers-color-scheme: dark)').matches)
    document.documentElement.classList.toggle('dark', isDark.value)
  }
  desktopQuery.addEventListener('change', viewportChanged)
  document.addEventListener('keydown', handleNavigationKey)
})
onBeforeUnmount(() => {
  desktopQuery.removeEventListener('change', viewportChanged)
  document.removeEventListener('keydown', handleNavigationKey)
  if (previousOverflow !== null) document.body.style.overflow = previousOverflow
})
</script>

<style scoped>
.standalone-chat-shell { height: 100dvh; min-height: 0; }
.workbench-chat-layout {
  --workbench-chat-header-height: 0px;
  --chat-nav-width: 260px;
  --chat-layout-background: transparent;
  --chat-nav-background: #fff;
  --chat-nav-border: #f0f0f2;
  --chat-nav-new-background: #f4f6fa;
  --chat-nav-text: #121537;
  --chat-nav-secondary: #7f8297;
  --bc-muted: #a2a5b5;
  display: flex;
  flex: 1 1 0;
  align-items: stretch;
  width: 100%;
  height: 100%;
  min-width: 0;
  min-height: 0;
  gap: 16px;
  overflow: hidden;
  color: var(--chat-nav-text);
  background: transparent;
}
.dark .workbench-chat-layout {
  --chat-nav-background: #151520;
  --chat-nav-border: #2a2a3c;
  --chat-nav-new-background: #1e1e2c;
  --chat-nav-text: #fff;
  --chat-nav-secondary: #a2a5b5;
  --bc-muted: #7f8297;
  --bc-fill-2: #1e1e2c;
}
.workbench-chat-layout.is-standalone {
  --chat-nav-width: 240px;
  --chat-layout-background: #fff;
  --chat-nav-border: #e8e9eb;
  --chat-nav-new-background: #f5f5f5;
  --chat-nav-text: #1e1e2e;
  --chat-nav-secondary: #59606b;
  --bc-muted: #81858c;
  gap: 0;
  height: 100dvh;
  background: var(--chat-layout-background);
}
.dark .workbench-chat-layout.is-standalone {
  --chat-layout-background: #171719;
  --chat-nav-background: #1e1e20;
  --chat-nav-border: #333336;
  --chat-nav-new-background: #2c2c2e;
  --chat-nav-text: #e5e7eb;
  --chat-nav-secondary: #b4b7c0;
  --bc-muted: #a0a2aa;
  --bc-fill-2: #2c2c2e;
  color-scheme: dark;
}
.chat-sidebar-collapsed { --chat-nav-width: 68px; }
.is-standalone.chat-sidebar-collapsed { --chat-nav-width: 58px; }
.chat-navigation {
  position: relative;
  z-index: 30;
  display: flex;
  flex: 0 0 var(--chat-nav-width);
  align-self: stretch;
  width: var(--chat-nav-width);
  height: auto;
  min-width: 0;
  min-height: 0;
  flex-direction: column;
  gap: 8px;
  border-radius: 14px;
  padding: 16px 12px 12px;
  background: var(--chat-nav-background);
}
.is-standalone .chat-navigation {
  height: 100dvh;
  gap: 12px;
  border-radius: 0;
  border-right: 0.5px solid var(--chat-nav-border);
  padding: 20px 12px 12px;
}
.chat-panel-head { display: flex; min-height: 28px; flex-shrink: 0; align-items: center; justify-content: space-between; gap: 8px; padding: 0 4px; }
.chat-panel-kicker { font-size: 12px; font-weight: 500; line-height: 20px; color: #a2a5b5; }
.chat-brand-row { display: flex; height: 32px; flex-shrink: 0; align-items: center; justify-content: space-between; gap: 8px; }
.chat-brand { display: flex; min-width: 0; align-items: center; gap: 8px; font-size: 16px; font-weight: 600; color: inherit; text-decoration: none; }
.chat-brand img { width: 24px; height: 24px; flex-shrink: 0; object-fit: contain; }
.chat-brand span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.chat-nav-icon { display: inline-flex; width: 32px; height: 32px; flex-shrink: 0; align-items: center; justify-content: center; border: 0; border-radius: 8px; color: inherit; background: transparent; cursor: pointer; }
.chat-nav-icon:hover, .chat-nav-link:hover { background: #f4f6fa; }
.dark .chat-nav-icon:hover, .dark .chat-nav-link:hover { background: #1e1e2c; }
.chat-nav-link.chat-nav-selected { background: #f4f6fa; }
.dark .chat-nav-link.chat-nav-selected { background: #1e1e2c; }
.chat-nav-icon:focus-visible, .chat-nav-link:focus-visible, .chat-brand:focus-visible { outline: 2px solid #3478f6; outline-offset: 2px; }
.chat-module-nav { display: flex; flex-shrink: 0; flex-direction: column; gap: 4px; }
.chat-nav-link { display: flex; min-width: 0; min-height: 36px; align-items: center; gap: 8px; border: 0; border-radius: 10px; padding: 6px 10px; color: inherit; font-size: 14px; font-weight: 500; line-height: 20px; text-align: left; text-decoration: none; background: transparent; cursor: pointer; }
.chat-new-conversation { background: var(--chat-nav-new-background); }
.chat-navigation :deep(.bs-chat-history) { color: inherit; }
.chat-navigation :deep(.bs-chat-history-heading) { min-height: 28px; padding: 0 8px; color: #a2a5b5; font-weight: 500; }
.chat-navigation :deep(.bs-chat-history-title),
.chat-navigation :deep(.workbench-project-title) { color: inherit; }
.chat-history-spacer { flex: 1; min-height: 0; }
.chat-sidebar-footer { display: flex; flex-shrink: 0; flex-direction: column; gap: 8px; border-top: 0.5px solid var(--chat-nav-border); padding-top: 8px; }
.chat-global-actions { display: flex; align-items: center; justify-content: space-between; gap: 2px; }
.chat-main-column { display: flex; flex: 1; align-self: stretch; min-width: 0; height: auto; min-height: 0; flex-direction: column; overflow: hidden; border-radius: 14px; background: #fff; }
.workbench-chat-layout:not(.is-standalone) {
  position: absolute;
  inset: 16px 16px max(12px, env(safe-area-inset-bottom));
  display: grid;
  width: auto;
  height: auto;
  grid-template-columns: var(--chat-nav-width) minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr);
  align-content: stretch;
}
.workbench-chat-layout:not(.is-standalone) > .chat-navigation,
.workbench-chat-layout:not(.is-standalone) > .chat-main-column {
  height: auto;
  max-height: none;
  min-height: 0;
  align-self: stretch;
}
.dark .chat-navigation,
.dark .chat-main-column { background: #151520; color: #fff; }
.is-standalone .chat-main-column { height: 100dvh; border-radius: 0; background: var(--chat-layout-background); }
.chat-layout-main { display: flex; flex: 1 1 0; min-width: 0; height: 100%; min-height: 0; flex-direction: column; overflow: hidden; outline: none; }
.chat-layout-main > :deep(.bs-chat),
.chat-layout-main > :deep(.market) { flex: 1 1 auto; min-height: 0; height: 100%; background: transparent; }
.workbench-chat-layout:not(.is-standalone) :deep(.bs-chat-surface),
.workbench-chat-layout:not(.is-standalone) :deep(.bs-chat-files-page) { height: 100%; min-height: 0; }
.dark .chat-layout-main > :deep(.bs-chat),
.dark .chat-layout-main > :deep(.market) {
  --bc-page: transparent;
  --bc-fill: #1e1e2c;
  --bc-fill-2: #2c2c2e;
  --bc-ink: #f9fafb;
  --bc-muted: #a0a2aa;
  --bc-border: #2a2a3c;
  --bc-bubble: #2c2c2e;
  --bc-composer: #2c2c2e;
  color: #f9fafb;
  background: transparent;
}
.chat-layout-main :deep(.bs-chat-files-page) { height: 100%; flex: 1 1 auto; min-height: 0; }
.workbench-chat-layout:not(.is-standalone) :deep(.bs-chat-files-header) { padding: 20px 32px; }
.workbench-chat-layout:not(.is-standalone) :deep(.bs-chat-files-header h1),
.workbench-chat-layout:not(.is-standalone) :deep(.market-header h1) {
  position: absolute;
  width: 1px;
  height: 1px;
  padding: 0;
  margin: -1px;
  overflow: hidden;
  clip: rect(0, 0, 0, 0);
  white-space: nowrap;
  border: 0;
}
.chat-mobile-header { display: none; }
.chat-sidebar-collapsed .chat-navigation { padding-right: 8px; padding-left: 8px; }
.chat-sidebar-collapsed .chat-panel-head,
.chat-sidebar-collapsed .chat-brand-row,
.chat-sidebar-collapsed .chat-brand { justify-content: center; }
.chat-sidebar-collapsed .chat-module-nav .chat-nav-link,
.chat-sidebar-collapsed .chat-admin-entry { justify-content: center; padding: 6px; }
.chat-sidebar-collapsed .chat-global-actions { flex-direction: column; gap: 4px; }
.is-standalone.chat-sidebar-collapsed .chat-navigation { gap: 16px; }
.chat-nav-backdrop { position: fixed; inset: 0; z-index: 34; border: 0; background: rgb(0 0 0 / 35%); }
@media (min-width: 1024px) {
  .workbench-chat-layout:not(.is-standalone) { inset: 16px 32px 0; }
}
@media (max-width: 1023px) {
  .workbench-chat-layout { --workbench-chat-header-height: 48px; gap: 0; }
  .workbench-chat-layout:not(.is-standalone) { grid-template-columns: minmax(0, 1fr); }
  .chat-navigation {
    position: fixed;
    inset: 0 auto 0 0;
    z-index: 35;
    width: min(300px, 100vw);
    height: 100dvh;
    border-radius: 0 14px 14px 0;
    padding-bottom: max(12px, env(safe-area-inset-bottom));
    transform: translateX(-105%);
    visibility: hidden;
  }
  .is-standalone .chat-navigation { border-radius: 0; }
  .chat-mobile-open .chat-navigation { transform: translateX(0); visibility: visible; }
  .chat-main-column { border-radius: 14px; }
  .chat-mobile-header { display: flex; flex: 0 0 48px; align-items: center; justify-content: space-between; gap: 8px; border-bottom: 1px solid var(--chat-nav-border); padding: 0 8px; font-size: 14px; font-weight: 500; }
}
</style>
