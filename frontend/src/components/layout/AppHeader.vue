<template>
  <header class="app-topbar sticky top-0 z-30 backdrop-blur-md" :class="{ 'is-embedded': embeddedTitle }">
    <div class="flex h-14 items-center justify-between gap-3 px-3 md:px-5">
      <!-- Left: Mobile Menu Toggle + Page Title -->
      <div class="flex min-w-0 flex-1 items-center gap-2 sm:gap-4">
        <button
          @click="toggleMobileSidebar"
          class="btn-ghost btn-icon lg:hidden"
          :aria-label="t('common.toggleMenu')"
        >
          <Icon name="menu" size="md" />
        </button>

        <div v-if="!embeddedTitle" class="min-w-0">
          <p v-if="workspace.area === 'workbench'" class="oxa-page-sub">{{ t(workspace.context === 'admin' ? 'nav.workbenchManagement' : 'nav.workbench') }}</p>
          <h1 class="oxa-page-title truncate">
            {{ pageTitle }}
          </h1>
          <p v-if="pageDescription && workspace.area !== 'workbench'" class="oxa-page-sub hidden lg:block">
            {{ pageDescription }}
          </p>
        </div>
      </div>

      <!-- Right: Desktop Client + Announcements + Account Actions -->
      <div class="oxa-top-tools flex shrink-0 items-center gap-3">
        <router-link
          v-if="user && miloCodeDownloadEntryEnabled && (authStore.isAdmin || !appStore.backendModeEnabled)"
          :to="downloadPath"
          :title="t('nav.milocodeDownload')"
          :aria-label="t('nav.milocodeDownload')"
          data-testid="milocode-download-header"
          class="group flex shrink-0 items-center gap-2 rounded-xl border border-transparent bg-transparent px-2 py-1 text-[#121537] shadow-none transition-colors hover:text-[#1A34C2] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#1A34C2]/30 dark:text-white sm:px-2.5"
        >
          <img :src="miloCodeIcon" alt="" width="28" height="28" class="h-7 w-7 shrink-0 rounded-md bg-transparent object-contain" data-testid="milocode-download-icon" />
          <div class="hidden sm:block">
            <div class="text-xs font-bold leading-5 sm:text-sm">MiloCode</div>
            <div class="hidden text-[10px] leading-3 text-[#667085] xl:block">{{ t('nav.milocodeTagline') }}</div>
          </div>
          <Icon name="download" size="sm" class="hidden transition-transform group-hover:translate-y-0.5 sm:block" />
        </router-link>

        <!-- Keep secondary labels compact at tablet widths so account actions fit. -->
        <!-- Docs Link -->
        <a
          v-if="docUrl"
          :href="docUrl"
          target="_blank"
          rel="noopener noreferrer"
          class="hidden items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-sm font-medium text-gray-600 transition-colors hover:bg-gray-100 hover:text-gray-900 dark:text-dark-400 dark:hover:bg-dark-800 dark:hover:text-white md:flex"
        >
          <Icon name="book" size="sm" />
          <span class="hidden sm:inline">{{ t('nav.docs') }}</span>
        </a>

        <!-- Model Plaza Entry (icon only below lg) -->
        <router-link
          v-if="user && modelPlazaEnabled"
          :to="{ path: '/model-plaza', query: { embedded: '1' } }"
          :title="t('nav.modelPlaza')"
          :aria-label="t('nav.modelPlaza')"
          class="flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-sm font-medium text-gray-600 transition-colors hover:bg-gray-100 hover:text-gray-900 dark:text-dark-400 dark:hover:bg-dark-800 dark:hover:text-white"
        >
          <Icon name="grid" size="sm" />
          <span class="hidden lg:inline">{{ t('nav.modelPlaza') }}</span>
        </router-link>

        <SubscriptionProgressMini v-if="user && subscriptionFeatureEnabled" />
        <LocaleSwitcher variant="oxa" />
        <AnnouncementBell v-if="user" appearance="oxa" />

        <div v-if="user" ref="themeRef" class="oxa-tool-menu">
          <button type="button" class="oxa-tool is-icon" :aria-label="isDark ? t('nav.lightMode') : t('nav.darkMode')" :aria-expanded="themeOpen" @click="themeOpen = !themeOpen">
            <Icon :name="isDark ? 'moon' : 'sun'" size="sm" />
          </button>
          <div v-if="themeOpen" class="oxa-pop" role="menu">
            <button type="button" role="menuitem" :class="{ 'is-on': !isDark }" @click="setTheme(false)">
              <Icon name="sun" size="sm" />
              <span>{{ t('nav.lightMode') }}</span>
              <Icon v-if="!isDark" name="check" size="sm" class="ml-auto" />
            </button>
            <button type="button" role="menuitem" :class="{ 'is-on': isDark }" @click="setTheme(true)">
              <Icon name="moon" size="sm" />
              <span>{{ t('nav.darkMode') }}</span>
              <Icon v-if="isDark" name="check" size="sm" class="ml-auto" />
            </button>
          </div>
        </div>

      </div>
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAppStore, useAuthStore } from '@/stores'
import { useAdminSettingsStore } from '@/stores/adminSettings'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import SubscriptionProgressMini from '@/components/common/SubscriptionProgressMini.vue'
import AnnouncementBell from '@/components/common/AnnouncementBell.vue'
import Icon from '@/components/icons/Icon.vue'
import { sanitizeUrl } from '@/utils/url'
import { FeatureFlags, isFeatureFlagEnabled, resolveFeatureFlag } from '@/utils/featureFlags'
import { resolveRouteMetaKeys } from '@/router/title'
import { resolveSiteBillingMode } from '@/utils/siteBillingMode'
import { workspaceLocation } from '@/router/workspace'
import { desktopDownloadPath } from '@/router/desktopDownloadRoutes'
import miloCodeIcon from '@/assets/milocode-icon.png'
const route = useRoute()
const { t } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()
const adminSettingsStore = useAdminSettingsStore()
const workspace = computed(() => workspaceLocation(route, authStore.isAdmin
  ? adminSettingsStore.customMenuItems.filter(item => item.visibility === 'admin').map(item => item.id)
  : []))
const downloadPath = computed(() => desktopDownloadPath(workspace.value.area, workspace.value.context))
const miloCodeDownloadEntryEnabled = computed(() => resolveFeatureFlag(appStore.cachedPublicSettings, FeatureFlags.miloCodeDownloadEntry))

const user = computed(() => authStore.user)
const docUrl = computed(() => sanitizeUrl(appStore.docUrl))
const modelPlazaEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.modelPlaza))
const isDark = ref(document.documentElement.classList.contains('dark'))
const themeOpen = ref(false)
const themeRef = ref<HTMLElement | null>(null)

function setTheme(dark: boolean) {
  isDark.value = dark
  document.documentElement.classList.toggle('dark', dark)
  localStorage.setItem('theme', dark ? 'dark' : 'light')
  themeOpen.value = false
}

function closeTheme(event: MouseEvent) {
  if (themeRef.value && !themeRef.value.contains(event.target as Node)) themeOpen.value = false
}

// 订阅功能关闭时不挂载顶栏订阅徽章（组件 onMounted 会拉取订阅接口）。
const subscriptionFeatureEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.subscription))

// /purchase 的标题/描述随站点计费模式切换，与 document.title 共用同一解析。
const routeMetaKeys = computed(() => resolveRouteMetaKeys(route, {
  billingMode: resolveSiteBillingMode(appStore.cachedPublicSettings),
}))

const embeddedTitle = computed(() => route.meta.embeddedTitle === true)

const pageTitle = computed(() => {
  // For custom pages, use the menu item's label instead of generic "自定义页面"
  if (route.name === 'CustomPage') {
    const id = route.params.id as string
    const publicItems = appStore.cachedPublicSettings?.custom_menu_items ?? []
    const menuItem = publicItems.find((item) => item.id === id)
      ?? (authStore.isAdmin ? adminSettingsStore.customMenuItems.find((item) => item.id === id) : undefined)
    if (menuItem?.label) return menuItem.label
  }
  const titleKey = routeMetaKeys.value.titleKey
  if (titleKey) {
    return t(titleKey)
  }
  return (route.meta.title as string) || ''
})

const pageDescription = computed(() => {
  const descKey = routeMetaKeys.value.descriptionKey
  if (descKey) {
    return t(descKey)
  }
  return (route.meta.description as string) || ''
})

function toggleMobileSidebar() {
  appStore.toggleMobileSidebar()
}

onMounted(() => document.addEventListener('click', closeTheme))
onBeforeUnmount(() => document.removeEventListener('click', closeTheme))

</script>
