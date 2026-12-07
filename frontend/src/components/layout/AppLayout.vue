<template>
  <div class="min-h-screen bg-[#F9FAFB] text-[#121537] dark:bg-black dark:text-white">
    <!-- Sidebar -->
    <AppSidebar />

    <!-- Main Content Area -->
    <!-- 左偏移必须与 AppSidebar 实际宽度一致（展开 220px / 收起 58px），
         用 ml-64(256px) 会多出 36px 空白缝隙 -->
    <div
      class="app-frame relative min-h-screen transition-all duration-300"
      :class="[sidebarCollapsed ? 'lg:ml-[148px]' : 'lg:ml-[322px]']"
    >
      <!-- Header -->
      <AppHeader />

      <!-- Main Content -->
      <main :class="immersive ? 'workbench-immersive-main' : ['px-3 pb-16 md:px-5', embeddedTitle ? 'pt-4 lg:pt-0' : 'pt-5']">
        <slot />
      </main>
    </div>
  </div>
</template>

<script setup lang="ts">
import '@/styles/onboarding.css'
import { computed, onBeforeUnmount, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { useAppStore } from '@/stores'
import { useAuthStore } from '@/stores/auth'
import { useOnboardingTour } from '@/composables/useOnboardingTour'
import { useOnboardingStore } from '@/stores/onboarding'
import { useTicketStore } from '@/stores/tickets'
import AppSidebar from './AppSidebar.vue'
import AppHeader from './AppHeader.vue'

withDefaults(defineProps<{ immersive?: boolean }>(), { immersive: false })

const appStore = useAppStore()
const authStore = useAuthStore()
const route = useRoute()
const sidebarCollapsed = computed(() => appStore.sidebarCollapsed)
const embeddedTitle = computed(() => route.meta.embeddedTitle === true)
const isAdmin = computed(() => authStore.user?.role === 'admin')

const { replayTour } = useOnboardingTour({
  storageKey: isAdmin.value ? 'admin_guide' : 'user_guide',
  autoStart: route.meta.workspaceArea !== 'workbench'
})

const onboardingStore = useOnboardingStore()
const ticketStore = useTicketStore()

onMounted(() => {
  onboardingStore.setReplayCallback(replayTour)
  // 侧栏工单红点：进入应用后开始轮询，管理员额外拉一次管理端未读
  ticketStore.startPolling(isAdmin.value)
})

onBeforeUnmount(() => {
  ticketStore.stopPolling()
})

defineExpose({ replayTour })
</script>

<style scoped>
.workbench-immersive-main{height:calc(100dvh - 64px);min-height:0;overflow:hidden;padding:0}
</style>
