<script setup lang="ts">
import { RouterView, useRouter, useRoute } from 'vue-router'
import { computed, defineAsyncComponent, onMounted, onBeforeUnmount, watch } from 'vue'
import Toast from '@/components/common/Toast.vue'
import NavigationProgress from '@/components/common/NavigationProgress.vue'
import { resolveRouteDocumentTitle } from '@/router/title'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { useSubscriptionStore } from '@/stores/subscriptions'
import { useAnnouncementStore } from '@/stores/announcements'
import { useAdminComplianceStore } from '@/stores/adminCompliance'
import { useAdminSettingsStore } from '@/stores/adminSettings'
import { useTicketStore } from '@/stores/tickets'
import { getSetupStatus } from '@/api/setup'
import { updateFavicon } from '@/utils/branding'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import { resolveSiteBillingMode } from '@/utils/siteBillingMode'
import { nativeWorkspaceMarkerPrefix } from '@/workbench-native/workspace/database'
import { confirmState } from '@/composables/useConfirm'

// 仅在需要弹出公告或管理员合规确认时按需拉取对应组件（及 marked/dompurify 等重依赖）
const AnnouncementPopup = defineAsyncComponent(() => import('@/components/common/AnnouncementPopup.vue'))
const AdminComplianceDialog = defineAsyncComponent(() => import('@/components/admin/AdminComplianceDialog.vue'))
const GlobalConfirmDialog = defineAsyncComponent(() => import('@/components/common/GlobalConfirmDialog.vue'))

const router = useRouter()
const route = useRoute()
const appStore = useAppStore()
const authStore = useAuthStore()
const subscriptionStore = useSubscriptionStore()
const announcementStore = useAnnouncementStore()
const adminComplianceStore = useAdminComplianceStore()
const adminSettingsStore = useAdminSettingsStore()
const ticketStore = useTicketStore()

watch(() => authStore.user?.id, (userId, _previous, onCleanup) => {
  if (!userId) return
  let active = true
  let stopOutbox: (() => void) | undefined
  const bootstrap = async () => {
    try {
      if (!active || authStore.user?.id !== userId) return
      const marker = localStorage.getItem(nativeWorkspaceMarkerPrefix + userId)
      if (marker !== '1') {
        if (!globalThis.indexedDB?.databases) return
        const workspaceName = `hahacode-native-workspace-${userId}`
        if (!(await indexedDB.databases()).some(database => database.name === workspaceName)) return
      }
      const outbox = await import('@/workbench-native/workspace/accountOutbox')
      if (!active || authStore.user?.id !== userId) return
      stopOutbox = () => outbox.closeNativeAccountOutbox(userId)
      void outbox.getNativeAccountOutbox(userId).flush()
    } catch { /* Workbench opens its own workspace when selected. */ }
  }
  const schedule = () => { void bootstrap() }
  const cancel = typeof window.requestIdleCallback === 'function' && typeof window.cancelIdleCallback === 'function'
    ? (() => {
      const idle = window.requestIdleCallback(schedule, { timeout: 2000 })
      return () => window.cancelIdleCallback(idle)
    })()
    : (() => {
      const timer = window.setTimeout(schedule, 0)
      return () => window.clearTimeout(timer)
    })()
  onCleanup(() => {
    active = false
    cancel()
    stopOutbox?.()
  })
}, { immediate: true, flush: 'sync' })

function updateDocumentTitle() {
  const customMenuItems = [
    ...(appStore.cachedPublicSettings?.custom_menu_items ?? []),
    ...(authStore.isAdmin ? adminSettingsStore.customMenuItems : []),
  ]
  document.title = resolveRouteDocumentTitle(route, appStore.siteName, customMenuItems, {
    billingMode: resolveSiteBillingMode(appStore.cachedPublicSettings),
  })
}

// Watch for site settings changes and update favicon/title
watch(
  () => appStore.siteLogo,
  (newLogo) => {
    if (newLogo) {
      updateFavicon(newLogo)
    }
  },
  { immediate: true }
)

watch(
  [
    () => route.fullPath,
    () => route.meta.title,
    () => route.meta.titleKey,
    () => appStore.siteName,
    () => appStore.cachedPublicSettings?.custom_menu_items,
    () => appStore.cachedPublicSettings?.subscription_enabled,
    () => appStore.cachedPublicSettings?.payment_balance_disabled,
    () => authStore.isAdmin,
    () => adminSettingsStore.customMenuItems,
  ],
  updateDocumentTitle,
  { deep: true }
)

// Watch for authentication state and manage subscription data + announcements
function onVisibilityChange() {
  if (document.visibilityState === 'visible' && authStore.isAuthenticated) {
    announcementStore.fetchAnnouncements()
  }
}

function onAdminComplianceRequired(event: Event) {
  const detail = (event as CustomEvent<Record<string, string>>).detail || {}
  adminComplianceStore.requireAcknowledgement(detail)
}

// 订阅功能开关（opt-out）。关闭后不再预加载/轮询订阅接口；开关在登录后才到达时补启动，反向则清空。
const subscriptionFeatureEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.subscription))

function startSubscriptionSync() {
  subscriptionStore.fetchActiveSubscriptions().catch((error) => {
    console.error('Failed to preload subscriptions:', error)
  })
  subscriptionStore.startPolling()
}

watch(subscriptionFeatureEnabled, (enabled) => {
  if (!authStore.isAuthenticated) return
  if (enabled) {
    startSubscriptionSync()
  } else {
    subscriptionStore.clear()
  }
})

watch(
  [
    () => authStore.isAuthenticated ? authStore.user?.id : undefined,
    () => authStore.isAdmin,
    () => route.matched.length > 0 && route.meta.requiresAuth !== false,
  ],
  ([userId, isAdmin, isAppRoute], _, onCleanup) => {
    if (!userId || !isAppRoute) return
    ticketStore.startPolling(isAdmin)
    onCleanup(ticketStore.stopPolling)
  },
  { immediate: true },
)

let loginAnnouncementTimer: ReturnType<typeof setTimeout> | null = null

function clearLoginAnnouncementTimer() {
  if (loginAnnouncementTimer !== null) {
    clearTimeout(loginAnnouncementTimer)
    loginAnnouncementTimer = null
  }
}

watch(
  () => authStore.isAuthenticated,
  (isAuthenticated, oldValue) => {
    if (isAuthenticated) {
      if (authStore.isAdmin) {
        adminComplianceStore.fetchStatus().catch((error) => {
          console.error('Failed to fetch admin compliance status:', error)
        })
      }

      // User logged in: preload subscriptions and start polling (skipped when the
      // subscription feature is switched off; see the flag watcher below)
      if (subscriptionFeatureEnabled.value) {
        startSubscriptionSync()
      }

      // Announcements: new login vs page refresh restore
      clearLoginAnnouncementTimer()
      if (oldValue === false) {
        // 首次登录后延迟 3 秒强制拉取公告，退出或卸载时清理定时器并在回调内复核登录态
        loginAnnouncementTimer = setTimeout(() => {
          loginAnnouncementTimer = null
          if (authStore.isAuthenticated) {
            announcementStore.fetchAnnouncements(true)
          }
        }, 3000)
      } else {
        // Page refresh restore (oldValue was undefined)
        announcementStore.fetchAnnouncements()
      }

      // Register visibility change listener
      document.addEventListener('visibilitychange', onVisibilityChange)
    } else {
      // User logged out: clear data and stop polling
      clearLoginAnnouncementTimer()
      subscriptionStore.clear()
      announcementStore.reset()
      adminComplianceStore.reset()
      document.removeEventListener('visibilitychange', onVisibilityChange)
    }
  },
  { immediate: true }
)

// Route change trigger (throttled by store)
const removeAfterEach = router.afterEach(() => {
  if (authStore.isAuthenticated) {
    announcementStore.fetchAnnouncements()
  }
})

onBeforeUnmount(() => {
  clearLoginAnnouncementTimer()
  removeAfterEach()
  document.removeEventListener('visibilitychange', onVisibilityChange)
  window.removeEventListener('admin-compliance-required', onAdminComplianceRequired)
})

onMounted(async () => {
  window.addEventListener('admin-compliance-required', onAdminComplianceRequired)

  // Check if setup is needed
  try {
    const status = await getSetupStatus()
    if (status.needs_setup && route.path !== '/setup') {
      router.replace('/setup')
      return
    }
  } catch {
    // If setup endpoint fails, assume normal mode and continue
  }

  // Load public settings into appStore (will be cached for other components)
  await appStore.fetchPublicSettings()

  // Re-resolve document title now that site settings are available
  updateDocumentTitle()
})
</script>

<template>
  <NavigationProgress />
  <RouterView />
  <Toast />
  <AnnouncementPopup v-if="Boolean(announcementStore.currentPopup)" />
  <AdminComplianceDialog
    v-if="authStore.isAuthenticated && authStore.isAdmin && adminComplianceStore.shouldShow"
  />
  <GlobalConfirmDialog v-if="confirmState.open" />
</template>
