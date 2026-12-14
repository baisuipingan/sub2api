<template>
  <div
    class="min-h-screen bg-[var(--oxa-bg)] text-[color:var(--oxa-ink)]"
    :class="{ 'h-dvh overflow-hidden': immersive }"
  >
    <AppSidebar @personal-workbench-access="personalWorkbenchAccess = $event" />
    <MediaRail
      v-if="authStore.isAuthenticated && !appStore.mobileOpen"
      :class="{ 'workbench-media-rail': immersive }"
    />

    <div
      class="app-frame relative min-h-screen transition-[margin-left] duration-300"
      :class="[sidebarCollapsed ? 'lg:ml-[148px]' : 'lg:ml-[322px]', { 'is-immersive': immersive }]"
      :inert="appStore.mobileOpen"
    >
      <AppHeader />

      <main :class="immersive ? 'workbench-immersive-main' : ['app-main px-4 pb-16 lg:px-8', embeddedTitle ? 'pt-4 lg:pt-0' : 'pt-5']">
        <slot v-if="slots.default" />
        <RouterView v-else v-slot="{ Component, route: childRoute }">
          <KeepAlive :key="keepAliveUserScope" :include="KEEP_ALIVE_VIEW_NAMES" :max="6">
            <component :is="Component" :key="pageStateKey(childRoute)" />
          </KeepAlive>
        </RouterView>
      </main>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, provide, ref, useSlots, watch } from 'vue'
import { RouterView, useRoute } from 'vue-router'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { useOnboardingTour } from '@/composables/useOnboardingTour'
import { useOnboardingStore } from '@/stores/onboarding'
import { pageStateKey } from '@/router/pageStateKey'
import AppSidebar from './AppSidebar.vue'
import AppHeader from './AppHeader.vue'
import MediaRail from './MediaRail.vue'
import { appShellKey, personalWorkbenchAccessKey, workbenchTopbarTargetKey } from './shell'

// 仅对高频只读/列表控制台页面启用有界缓存（按用户作用域隔离，排除含复杂全局状态或 SSE 流的页面）
const KEEP_ALIVE_VIEW_NAMES = [
  'AdminDashboardView',
  'AdminUsersView',
  'AdminGroupsView',
  'AdminUsageView',
  'AdminTicketsView',
  'AdminChannelsView',
  'UserDashboardView',
  'UserKeysView',
  'UserUsageView',
  'UserTicketsView',
]

const props = defineProps<{ immersive?: boolean }>()

const slots = useSlots()
const appStore = useAppStore()
const authStore = useAuthStore()
const keepAliveUserScope = computed(() => String(authStore.user?.id ?? 'guest'))
const route = useRoute()
const sidebarCollapsed = computed(() => appStore.sidebarCollapsed)
const embeddedTitle = computed(() => route.meta.embeddedTitle === true)
const immersive = computed(() => props.immersive === true || route.meta.shell === 'immersive')
const isAdmin = computed(() => authStore.user?.role === 'admin')
const onConsolePage = computed(() => route.meta.shell !== 'immersive' && route.meta.workspaceArea !== 'workbench')

provide(appShellKey, true)
const personalWorkbenchAccess = ref(false)
provide(personalWorkbenchAccessKey, personalWorkbenchAccess)
const workbenchTopbarTarget = ref<HTMLElement | null>(null)
provide(workbenchTopbarTargetKey, workbenchTopbarTarget)

const { replayTour, startTour, hasSeen } = useOnboardingTour({
  storageKey: isAdmin.value ? 'admin_guide' : 'user_guide',
  autoStart: false,
})

const onboardingStore = useOnboardingStore()
let tourTimer: ReturnType<typeof setTimeout> | null = null
let tourArmed = false

watch(onConsolePage, (active) => {
  if (!active) {
    if (tourTimer) {
      clearTimeout(tourTimer)
      tourTimer = null
    }
    return
  }
  if (tourArmed || authStore.isSimpleMode || authStore.user?.role !== 'admin' || hasSeen()) return
  tourTimer = setTimeout(() => {
    tourTimer = null
    if (!onConsolePage.value || hasSeen()) return
    tourArmed = true
    void startTour()
  }, 1000)
}, { immediate: true })

onMounted(() => {
  onboardingStore.setReplayCallback(replayTour)
})

onBeforeUnmount(() => {
  if (tourTimer) clearTimeout(tourTimer)
})

defineExpose({ replayTour })
</script>

<style scoped>
.app-frame.is-immersive {
  position: fixed;
  inset: 0;
  display: flex;
  height: auto;
  min-height: 0;
  flex-direction: column;
  padding-top: 0;
  overflow: hidden;
}
.app-frame.is-immersive > :deep(header.app-topbar) {
  flex: 0 0 auto;
}
.workbench-immersive-main {
  position: relative;
  display: flex;
  flex: 1 1 0;
  flex-direction: column;
  height: 0;
  min-height: 0;
  overflow: hidden;
  padding: 0 16px max(12px, env(safe-area-inset-bottom));
}
@media (max-width: 1023px) {
  .workbench-media-rail {
    display: none;
  }
}
@media (min-width: 1024px) {
  .app-frame.is-immersive {
    top: 18px;
    bottom: 18px;
  }
  .workbench-immersive-main {
    padding: 6px 28px 0;
  }
}
</style>
