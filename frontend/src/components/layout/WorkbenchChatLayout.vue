<template>
  <div class="workbench-chat-layout" :class="{ 'chat-sidebar-collapsed': collapsed, 'chat-mobile-open': mobileOpen }">
    <button v-if="mobileOpen && !desktop" class="chat-nav-backdrop" tabindex="-1" aria-label="关闭导航" @click="closeMobile()" />

    <aside
      :id="sidebarId"
      ref="sidebarRef"
      class="chat-navigation"
      :inert="!desktop && !mobileOpen"
      :aria-hidden="!desktop && !mobileOpen ? true : undefined"
      :role="!desktop && mobileOpen ? 'dialog' : undefined"
      :aria-modal="!desktop && mobileOpen ? true : undefined"
      aria-label="工作台导航"
    >
      <div class="chat-brand-row">
        <RouterLink :to="chatEnabled === false ? '/workbench/files' : chatDestination" class="chat-brand" :title="appStore.siteName" @click="closeMobile(false)">
          <img v-if="appStore.publicSettingsLoaded" :src="siteLogo || '/logo.svg'" alt="" width="24" height="24" />
          <span v-if="!collapsed">{{ appStore.siteName }}</span>
          <span v-else class="sr-only">{{ appStore.siteName }}</span>
        </RouterLink>
        <button v-if="!desktop" ref="closeButtonRef" type="button" class="chat-nav-icon" aria-label="关闭导航" @click="closeMobile()"><Icon name="x" size="md" /></button>
        <button v-else-if="!collapsed" type="button" class="chat-nav-icon" aria-label="收起侧栏" @click="appStore.toggleSidebar()"><Icon name="chevronLeft" size="sm" /></button>
      </div>

      <UserAreaSwitcher
        v-if="!standaloneAgent && (authStore.isAdmin || !appStore.backendModeEnabled)"
        class="chat-area-switcher"
        area="workbench"
        :collapsed="collapsed"
        :console-to="consoleDestination"
        :workbench-to="route.fullPath"
        @navigate="closeMobile(false)"
      />

      <nav class="chat-module-nav" aria-label="工作台功能">
        <button v-if="chatEnabled !== false" type="button" class="chat-nav-link chat-new-conversation" :title="collapsed ? '新建对话' : undefined" @click="newConversation">
          <Icon name="edit" size="sm" /><span v-if="!collapsed">新建对话</span><span v-else class="sr-only">新建对话</span>
        </button>
        <RouterLink v-if="filesEnabled" to="/workbench/files" class="chat-nav-link" :title="collapsed ? t('nav.workbenchFiles') : undefined" @click="closeMobile(false)">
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

      <footer class="chat-sidebar-footer">
        <RouterLink v-if="standaloneAgent" to="/workbench/model-settings" class="chat-nav-link chat-admin-entry" title="模型设置" @click="closeMobile(false)">
          <Icon name="cog" size="sm" /><span :class="{ 'sr-only': collapsed }">模型设置</span>
        </RouterLink>
        <RouterLink v-else-if="authStore.isAdmin" to="/admin/workbench" class="chat-nav-link chat-admin-entry" :title="collapsed ? t('nav.workbenchManagement') : undefined" @click="closeMobile(false)">
          <Icon name="cog" size="sm" /><span :class="{ 'sr-only': collapsed }">{{ t('nav.workbenchManagement') }}</span>
        </RouterLink>
        <SubscriptionProgressMini v-if="!collapsed && subscriptionEnabled" class="flex justify-end" placement="top" />
        <div class="chat-global-actions">
          <AnnouncementBell v-if="authStore.user && !standaloneAgent" />
          <LocaleSwitcher placement="top" :compact="collapsed" />
          <button type="button" class="chat-nav-icon" :title="isDark ? '切换浅色模式' : '切换深色模式'" :aria-label="isDark ? '切换浅色模式' : '切换深色模式'" @click="toggleTheme"><Icon :name="isDark ? 'sun' : 'moon'" size="sm" /></button>
          <button v-if="desktop && collapsed" type="button" class="chat-nav-icon" aria-label="展开侧栏" @click="appStore.toggleSidebar()"><Icon name="chevronRight" size="sm" /></button>
        </div>
        <div v-if="authStore.user && !standaloneAgent" ref="accountMenu" class="chat-account-menu" @focusout="onAccountFocusOut" @keydown.esc="onAccountEscape">
          <button
            ref="accountTrigger"
            type="button"
            class="chat-nav-link chat-account-trigger"
            :title="collapsed ? t('common.userMenu') : undefined"
            :aria-label="accountLabel"
            :aria-expanded="accountOpen"
            :aria-controls="accountOpen ? accountLinksId : undefined"
            @click="accountOpen = !accountOpen"
            @keydown.down.prevent="openAccountMenu"
          >
            <span class="flex h-8 w-8 shrink-0 items-center justify-center overflow-hidden rounded-xl bg-primary-600 text-sm font-medium text-white" aria-hidden="true">
              <img v-if="avatarUrl" :src="avatarUrl" alt="" class="h-full w-full object-cover" />
              <span v-else>{{ accountName.slice(0, 2).toUpperCase() }}</span>
            </span>
            <span v-if="!collapsed" class="flex min-w-0 flex-1 flex-col text-left">
              <span class="truncate font-medium">{{ accountName }}</span>
              <span class="truncate text-xs text-gray-500 dark:text-dark-400">{{ t(`admin.users.roles.${authStore.user.role}`) }}</span>
            </span>
            <span v-if="ticketStore.userUnreadCount > 0" class="chat-account-dot" aria-hidden="true" />
            <Icon v-if="!collapsed" name="more" size="sm" class="shrink-0 text-gray-400" />
          </button>
          <div v-if="accountOpen" :id="accountLinksId" class="dropdown chat-account-links" @keydown="onAccountLinksKeydown">
            <div class="chat-account-identity border-b border-gray-100 px-4 py-3 dark:border-dark-700">
              <div class="truncate text-sm font-medium text-gray-900 dark:text-white">{{ accountName }}</div>
              <div class="truncate text-xs text-gray-500 dark:text-dark-400">{{ authStore.user.email }}</div>
            </div>
            <dl class="border-b border-gray-100 px-4 py-2 dark:border-dark-700">
              <dt class="text-xs text-gray-500 dark:text-dark-400">{{ t('common.availableBalance') }}</dt>
              <dd class="text-sm font-semibold tabular-nums text-primary-600 dark:text-primary-400">{{ formatCurrency(authStore.user.balance) }}</dd>
            </dl>
            <a v-if="docUrl" :href="docUrl" target="_blank" rel="noopener noreferrer" class="dropdown-item" @click="closeAccountLink">
              <Icon name="book" size="sm" />{{ t('nav.docs') }}
            </a>
            <RouterLink v-if="modelPlazaEnabled" :to="{ path: '/model-plaza', query: { embedded: '1' } }" class="dropdown-item" @click="closeAccountLink">
              <Icon name="grid" size="sm" />{{ t('nav.modelPlaza') }}
            </RouterLink>
            <RouterLink v-if="subscriptionEnabled && collapsed" to="/subscriptions" class="dropdown-item" @click="closeAccountLink">
              <Icon name="creditCard" size="sm" />{{ t('nav.mySubscriptions') }}
            </RouterLink>
            <RouterLink to="/tickets" class="dropdown-item" @click="closeAccountLink">
              <Icon name="chatBubble" size="sm" />
              {{ t('nav.tickets') }}
              <span v-if="ticketStore.userUnreadCount > 0" class="chat-ticket-unread" :aria-label="t('tickets.unreadCount', { count: ticketStore.userUnreadCount })">{{ ticketStore.userUnreadCount }}</span>
            </RouterLink>
            <RouterLink to="/profile" class="dropdown-item" @click="closeAccountLink">
              <Icon name="user" size="sm" />{{ t('nav.profile') }}
            </RouterLink>
            <RouterLink to="/keys" class="dropdown-item" @click="closeAccountLink">
              <Icon name="key" size="sm" />{{ t('nav.apiKeys') }}
            </RouterLink>
            <div v-if="contactInfo" class="chat-account-support flex items-start gap-2 border-y border-gray-100 px-4 py-2.5 text-xs text-gray-500 dark:border-dark-700 dark:text-dark-400">
              <Icon name="chatBubble" size="sm" class="shrink-0" />
              <span class="shrink-0">{{ t('common.contactSupport') }}</span>
              <span class="min-w-0 font-medium text-gray-700 dark:text-gray-300">{{ contactInfo }}</span>
            </div>
            <button type="button" class="dropdown-item w-full text-red-600 dark:text-red-400" @click="handleLogout">
              <Icon name="arrowRight" size="sm" />{{ t('nav.logout') }}
            </button>
          </div>
        </div>
      </footer>
    </aside>

    <div class="chat-main-column">
      <header class="chat-mobile-header" :inert="mobileOpen && !desktop">
        <button ref="mobileTriggerRef" type="button" class="chat-nav-icon" aria-label="打开工作台导航" :aria-expanded="mobileOpen" :aria-controls="sidebarId" @click="openMobile"><Icon name="menu" size="md" /></button>
        <span>{{ mobileTitle || '对话助手' }}</span>
        <button v-if="chatEnabled !== false" type="button" class="chat-nav-icon" aria-label="新建对话" @click="newConversation"><Icon name="edit" size="sm" /></button>
      </header>
      <main ref="mainRef" class="chat-layout-main" :inert="mobileOpen && !desktop" tabindex="-1"><slot /></main>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useId, useSlots, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { onClickOutside } from '@vueuse/core'
import { useAppStore, useAuthStore } from '@/stores'
import { useTicketStore } from '@/stores/tickets'
import { useWorkspaceNavigationStore } from '@/stores/workspaceNavigation'
import { useNativeWorkbenchStore } from '@/stores/nativeWorkbench'
import { useWorkbenchConversationHistory } from '@/composables/useWorkbenchConversationHistory'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import { formatCurrency } from '@/utils/format'
import { sanitizeUrl } from '@/utils/url'
import AnnouncementBell from '@/components/common/AnnouncementBell.vue'
import UserAreaSwitcher from './UserAreaSwitcher.vue'
import WorkbenchConversationHistory from './WorkbenchConversationHistory.vue'
import WorkbenchSessionMenu from '@/components/workbench/chat/WorkbenchSessionMenu.vue'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import SubscriptionProgressMini from '@/components/common/SubscriptionProgressMini.vue'
import Icon from '@/components/icons/Icon.vue'
import { standaloneAgent } from '@/standalone-agent/mode'
import { rememberWorkbenchConversation, rememberedWorkbenchConversation, workbenchConversationRoute } from '@/router/workbenchConversation'

const { t } = useI18n()
const props = withDefaults(defineProps<{ filesEnabled?: boolean; mobileTitle?: string; chatEnabled?: boolean }>(), { chatEnabled: true })
const emit = defineEmits<{ newConversation: [] }>()
const route = useRoute(), router = useRouter()
const appStore = useAppStore(), authStore = useAuthStore()
const runtime = useNativeWorkbenchStore()
const slots = useSlots()
const ticketStore = useTicketStore()
const navigation = useWorkspaceNavigationStore()
const rememberedConversationId = ref<string>()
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
const sidebarId = `chat-navigation-${useId()}`
const accountLinksId = `chat-account-links-${useId()}`
const accountMenu = ref<HTMLElement | null>(null)
const accountTrigger = ref<HTMLButtonElement | null>(null)
const accountOpen = ref(false)
const accountLabel = computed(() => ticketStore.userUnreadCount > 0
  ? `${t('common.userMenu')}, ${t('tickets.unreadCount', { count: ticketStore.userUnreadCount })}`
  : t('common.userMenu'))
const desktopQuery = window.matchMedia('(min-width: 1024px)')
const desktop = ref(desktopQuery.matches), mobileOpen = ref(false)
const collapsed = computed(() => desktop.value && appStore.sidebarCollapsed)
const sidebarRef = ref<HTMLElement | null>(null), mainRef = ref<HTMLElement | null>(null)
const closeButtonRef = ref<HTMLButtonElement | null>(null), mobileTriggerRef = ref<HTMLButtonElement | null>(null)
const isDark = ref(document.documentElement.classList.contains('dark'))
const siteLogo = computed(() => sanitizeUrl(appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const docUrl = computed(() => sanitizeUrl(appStore.docUrl || ''))
const contactInfo = computed(() => appStore.contactInfo)
const accountName = computed(() => authStore.user?.username || authStore.user?.email?.split('@')[0] || '')
const avatarUrl = computed(() => authStore.user?.avatar_url?.trim() || '')
const modelPlazaEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.modelPlaza))
const subscriptionEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.subscription))
const consoleDestination = computed(() => {
  const paths = ['/dashboard', '/keys', '/profile', '/tickets']
  if (!authStore.isSimpleMode) paths.push('/usage', '/redeem')
  if (subscriptionEnabled.value) paths.push('/subscriptions')
  if (isFeatureFlagEnabled(FeatureFlags.payment)) paths.push('/purchase', '/orders')
  if (isFeatureFlagEnabled(FeatureFlags.affiliate)) paths.push('/affiliate')
  if (isFeatureFlagEnabled(FeatureFlags.channelMonitor)) paths.push('/monitor')
  if (isFeatureFlagEnabled(FeatureFlags.availableChannels)) paths.push('/available-channels')
  if (isFeatureFlagEnabled(FeatureFlags.mcp)) paths.push('/settings/mcp')
  paths.push(...(appStore.cachedPublicSettings?.custom_menu_items ?? [])
    .filter(item => item.visibility === 'user').map(item => `/custom/${item.id}`))
  return navigation.destination(router, 'console', 'personal', {
    isAdmin: authStore.isAdmin, isSimpleMode: authStore.isSimpleMode,
    backendModeEnabled: appStore.backendModeEnabled, visiblePaths: paths,
  })
})
let previousOverflow: string | null = null


function toggleTheme() {
  isDark.value = !isDark.value
  document.documentElement.classList.toggle('dark', isDark.value)
  localStorage.setItem('theme', isDark.value ? 'dark' : 'light')
}
function newConversation() {
  closeMobile(false)
  emit('newConversation')
  mainRef.value?.focus()
}
async function openMobile() { mobileOpen.value = true; await nextTick(); closeButtonRef.value?.focus() }
function closeMobile(restoreFocus = true) {
  if (!mobileOpen.value) return
  accountOpen.value = false
  mobileOpen.value = false
  if (restoreFocus) void nextTick(() => mobileTriggerRef.value?.focus())
}
function viewportChanged(event: MediaQueryListEvent) { desktop.value = event.matches; if (event.matches) closeMobile(false) }
function accountItems() { return [...(accountMenu.value?.querySelectorAll<HTMLElement>('.dropdown-item') ?? [])] }
async function openAccountMenu() { accountOpen.value = true; await nextTick(); accountItems()[0]?.focus() }
function closeAccountLink() { accountOpen.value = false; closeMobile(false) }
async function handleLogout() {
  closeAccountLink()
  try {
    await authStore.logout()
  } catch (error) {
    console.error('Logout error:', error)
  }
  await router.push('/login')
}
function onAccountFocusOut(event: FocusEvent) {
  if (event.relatedTarget instanceof Node && !accountMenu.value?.contains(event.relatedTarget)) accountOpen.value = false
}
function onAccountEscape(event: KeyboardEvent) {
  if (!accountOpen.value) return
  event.preventDefault()
  event.stopPropagation()
  accountOpen.value = false
  accountTrigger.value?.focus()
}
function onAccountLinksKeydown(event: KeyboardEvent) {
  if (!['Home', 'End', 'ArrowUp', 'ArrowDown'].includes(event.key)) return
  const items = accountItems()
  const current = items.findIndex(item => item === document.activeElement)
  const offset = event.key === 'ArrowUp' ? -1 : 1
  const target = event.key === 'Home' ? 0 : event.key === 'End' ? items.length - 1 : (current + offset + items.length) % items.length
  event.preventDefault()
  items[target]?.focus()
}
onClickOutside(accountMenu, () => { accountOpen.value = false })
function handleNavigationKey(event: KeyboardEvent) {
  if (!mobileOpen.value || desktop.value || event.defaultPrevented) return
  // Teleported dialogs and select menus keep their own keyboard/focus handling.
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
  accountOpen.value = false
  closeMobile(false)
}, { immediate: true })
onMounted(() => {
  const savedTheme = localStorage.getItem('theme')
  isDark.value = savedTheme === 'dark' || (!savedTheme && window.matchMedia('(prefers-color-scheme: dark)').matches)
  document.documentElement.classList.toggle('dark', isDark.value)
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
.workbench-chat-layout {
  --workbench-chat-header-height:0px;
  --chat-nav-width:240px;
  --chat-layout-background:#fff;
  --chat-nav-background:#fff;
  --chat-nav-border:#e8e9eb;
  --chat-nav-new-background:#f5f5f5;
  --chat-nav-text:#1e1e2e;
  --chat-nav-secondary:#59606b;
  --bc-muted:#81858c;
  display:flex;
  width:100%;
  height:100dvh;
  min-height:0;
  overflow:hidden;
  color:var(--chat-nav-text);
  background:var(--chat-layout-background);
}
html.dark .workbench-chat-layout {
  --chat-layout-background:#171719;
  --chat-nav-background:#1e1e20;
  --chat-nav-border:#333336;
  --chat-nav-new-background:#2c2c2e;
  --chat-nav-text:#e5e7eb;
  --chat-nav-secondary:#b4b7c0;
  --bc-muted:#a0a2aa;
  --bc-fill-2:#2c2c2e;
  --bc-warning:#fbbf24;
  color-scheme:dark;
}
.chat-sidebar-collapsed { --chat-nav-width:58px; }
.chat-navigation { position:relative; z-index:40; display:flex; flex:0 0 var(--chat-nav-width); width:var(--chat-nav-width); min-height:0; height:100dvh; flex-direction:column; gap:12px; border-right:.5px solid var(--chat-nav-border); padding:20px 12px 12px; background:var(--chat-nav-background); }
.chat-brand-row { display:flex; height:32px; flex-shrink:0; align-items:center; justify-content:space-between; gap:8px; }
.chat-brand { display:flex; min-width:0; align-items:center; gap:8px; font-size:16px; font-weight:600; color:inherit; text-decoration:none; }
.chat-brand img { width:24px; height:24px; flex-shrink:0; object-fit:contain; }
.chat-brand span { min-width:0; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
.chat-nav-icon { display:inline-flex; width:32px; height:32px; flex-shrink:0; align-items:center; justify-content:center; border:0; border-radius:8px; color:inherit; background:transparent; cursor:pointer; }
.chat-nav-icon:hover,.chat-nav-link:hover { background:rgb(128 128 128 / 8%); }
.chat-nav-link.chat-nav-selected { background:rgb(128 128 128 / 12%); }
.chat-nav-icon:focus-visible,.chat-nav-link:focus-visible,.chat-brand:focus-visible { outline:2px solid #2b7fff; outline-offset:2px; }
.chat-area-switcher { flex-shrink:0; padding:0; }
.chat-module-nav { display:flex; flex-shrink:0; flex-direction:column; gap:4px; }
.chat-nav-link { display:flex; min-width:0; min-height:32px; align-items:center; gap:8px; border:0; border-radius:8px; padding:4px 8px; color:inherit; font-size:14px; line-height:24px; text-align:left; text-decoration:none; background:transparent; cursor:pointer; }
.chat-new-conversation { background:var(--chat-nav-new-background); }
.chat-navigation :deep(.bs-chat-history-heading) { min-height:28px; padding:0 8px; }
.chat-navigation :deep(.bs-chat-history-heading),.chat-navigation :deep(.bs-chat-load-more) { color:var(--bc-muted); }
.chat-history-spacer { flex:1; min-height:0; }
.chat-sidebar-footer { display:flex; flex-shrink:0; flex-direction:column; gap:8px; border-top:.5px solid var(--chat-nav-border); padding-top:8px; }
.chat-global-actions { display:flex; align-items:center; justify-content:space-between; gap:2px; }
.chat-account-menu { position:relative; }
.chat-account-trigger { position:relative; width:100%; }
.chat-account-links { inset:auto auto calc(100% + 4px) 0; width:max(100%,14rem); max-width:calc(100vw - 24px); max-height:calc(100dvh - 84px); overflow-y:auto; }
.chat-account-identity { line-height:1.4; }
.chat-account-support { overflow-wrap:anywhere; }
.chat-account-dot { flex-shrink:0; width:6px; height:6px; border-radius:50%; background:#ef4444; }
.chat-ticket-unread { margin-left:auto; color:#ef4444; font-size:12px; }
.chat-main-column { display:flex; flex:1; min-width:0; min-height:0; height:100dvh; flex-direction:column; }
.chat-layout-main { flex:1; min-width:0; min-height:0; overflow:hidden; outline:none; }
.chat-mobile-header { display:none; }
.chat-sidebar-collapsed .chat-navigation { padding-left:8px; padding-right:8px; gap:16px; }
.chat-sidebar-collapsed .chat-brand-row,.chat-sidebar-collapsed .chat-brand { justify-content:center; }
.chat-sidebar-collapsed .chat-module-nav .chat-nav-link,.chat-sidebar-collapsed .chat-admin-entry { justify-content:center; padding:4px; }
.chat-sidebar-collapsed .chat-global-actions { flex-direction:column; gap:4px; }
.chat-sidebar-collapsed .chat-account-trigger { justify-content:center; padding:4px; }
.chat-sidebar-collapsed .chat-account-dot { position:absolute; top:4px; right:4px; }
.chat-nav-backdrop { position:fixed; inset:0; z-index:39; border:0; background:rgb(0 0 0 / 35%); }
@media (max-width:1023px) {
  .workbench-chat-layout { --workbench-chat-header-height:48px; }
  .chat-navigation { position:fixed; inset:0 auto 0 0; width:min(var(--chat-nav-width),100vw); padding-bottom:max(12px,env(safe-area-inset-bottom)); transform:translateX(-100%); visibility:hidden; }
  .chat-mobile-open .chat-navigation { transform:translateX(0); visibility:visible; }
  .chat-mobile-header { display:flex; flex:0 0 48px; align-items:center; justify-content:space-between; gap:8px; border-bottom:.5px solid var(--chat-nav-border); padding:0 8px; font-size:14px; font-weight:500; }
}
</style>
