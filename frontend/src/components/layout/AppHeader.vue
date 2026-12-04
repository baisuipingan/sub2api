<template>
  <header class="app-topbar sticky top-0 z-30 backdrop-blur-md" :class="{ 'is-embedded': embeddedTitle }">
    <div class="app-topbar-row flex h-14 items-center justify-between gap-3 px-3 md:px-5">
      <!-- Left: Mobile Menu Toggle + Page Title -->
      <div class="flex min-w-0 flex-1 items-center gap-2 sm:gap-4">
        <button
          type="button"
          @click="toggleMobileSidebar"
          class="btn-ghost btn-icon pointer-events-auto lg:hidden"
          :aria-label="t('common.toggleMenu')"
          :aria-controls="appSidebarId"
          :aria-expanded="appStore.mobileOpen"
        >
          <Icon name="menu" size="md" />
        </button>

        <h1 v-if="embeddedTitle" class="sr-only">{{ pageTitle }}</h1>
        <div v-else class="min-w-0">
          <p v-if="route.meta.workspaceArea === 'workbench'" class="oxa-page-sub">
            {{ t(route.meta.requiresAdmin ? 'nav.workbenchManagement' : 'nav.workbench') }}
          </p>
          <h1 class="oxa-page-title truncate">
            {{ pageTitle }}
          </h1>
          <p v-if="pageDescription && route.meta.workspaceArea !== 'workbench'" class="oxa-page-sub hidden lg:block">
            {{ pageDescription }}
          </p>
        </div>
      </div>

      <!-- Right: language, announcements, theme -->
      <div class="oxa-top-tools flex shrink-0 items-center gap-3">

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

        <!-- Model Plaza Entry (icon only below sm) -->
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

        <div v-if="user" ref="themeRef" class="oxa-tool-menu" @keydown.esc="escapeTheme" @focusout="leaveTheme">
          <button ref="themeTrigger" type="button" class="oxa-tool is-icon" :aria-label="t(isDark ? 'nav.lightMode' : 'nav.darkMode')" :aria-expanded="themeOpen" :aria-controls="themeOpen ? themeMenuId : undefined" @click="themeOpen = !themeOpen">
            <Icon :name="isDark ? 'moon' : 'sun'" size="sm" />
          </button>
          <div v-if="themeOpen" :id="themeMenuId" class="oxa-pop">
            <button type="button" :aria-pressed="!isDark" :class="{ 'is-on': !isDark }" @click="setTheme(false)">
              <Icon name="sun" size="sm" />
              <span>{{ t('nav.lightMode') }}</span>
              <Icon v-if="!isDark" name="check" size="sm" class="ml-auto" aria-hidden="true" />
            </button>
            <button type="button" :aria-pressed="isDark" :class="{ 'is-on': isDark }" @click="setTheme(true)">
              <Icon name="moon" size="sm" />
              <span>{{ t('nav.darkMode') }}</span>
              <Icon v-if="isDark" name="check" size="sm" class="ml-auto" aria-hidden="true" />
            </button>
          </div>
        </div>
      </div>
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAppStore, useAuthStore } from '@/stores'
import { useAdminSettingsStore } from '@/stores/adminSettings'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import SubscriptionProgressMini from '@/components/common/SubscriptionProgressMini.vue'
import AnnouncementBell from '@/components/common/AnnouncementBell.vue'
import Icon from '@/components/icons/Icon.vue'
import { sanitizeUrl } from '@/utils/url'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import { resolveRouteMetaKeys } from '@/router/title'
import { resolveSiteBillingMode } from '@/utils/siteBillingMode'
import { appSidebarId } from './shell'
import { useIsDark } from '@/composables/useIsDark'

const route = useRoute()
const { t } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()
const adminSettingsStore = useAdminSettingsStore()

const user = computed(() => authStore.user)
const docUrl = computed(() => sanitizeUrl(appStore.docUrl))
const modelPlazaEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.modelPlaza))
const isDark = useIsDark()
const themeOpen = ref(false)
const themeRef = ref<HTMLElement | null>(null)
const themeTrigger = ref<HTMLButtonElement | null>(null)
const themeMenuId = `theme-options-${useId()}`

function setTheme(dark: boolean) {
  isDark.value = dark
  document.documentElement.classList.toggle('dark', dark)
  try { localStorage.setItem('theme', dark ? 'dark' : 'light') }
  catch { /* Keep the current theme when browser storage is unavailable. */ }
  themeOpen.value = false
  themeTrigger.value?.focus()
}

function escapeTheme(event: KeyboardEvent) {
  if (!themeOpen.value) return
  event.preventDefault()
  event.stopPropagation()
  themeOpen.value = false
  themeTrigger.value?.focus()
}

function leaveTheme(event: FocusEvent) {
  if (event.relatedTarget instanceof Node && !themeRef.value?.contains(event.relatedTarget)) themeOpen.value = false
}

function clickOutsideTheme(event: MouseEvent) {
  if (themeRef.value && !themeRef.value.contains(event.target as Node)) themeOpen.value = false
}

const subscriptionFeatureEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.subscription))

const routeMetaKeys = computed(() => resolveRouteMetaKeys(route, {
  billingMode: resolveSiteBillingMode(appStore.cachedPublicSettings),
}))

const embeddedTitle = computed(() => route.meta.embeddedTitle === true)

const pageTitle = computed(() => {
  if (route.name === 'CustomPage') {
    const id = route.params.id as string
    const publicItems = appStore.cachedPublicSettings?.custom_menu_items ?? []
    const menuItem = publicItems.find((item) => item.id === id)
      ?? (authStore.isAdmin ? adminSettingsStore.customMenuItems.find((item) => item.id === id) : undefined)
    if (menuItem?.label) return menuItem.label
  }
  const titleKey = routeMetaKeys.value.titleKey
  if (titleKey) return t(titleKey)
  return (route.meta.title as string) || ''
})

const pageDescription = computed(() => {
  const descKey = routeMetaKeys.value.descriptionKey
  if (descKey) return t(descKey)
  return (route.meta.description as string) || ''
})

function toggleMobileSidebar(event: MouseEvent) {
  if (event.currentTarget instanceof HTMLElement) event.currentTarget.focus()
  appStore.toggleMobileSidebar()
}

watch(() => route.fullPath, () => { themeOpen.value = false })
onMounted(() => document.addEventListener('click', clickOutsideTheme))
onBeforeUnmount(() => document.removeEventListener('click', clickOutsideTheme))
</script>

<style scoped>
@media (max-width: 1023px) {
  .app-topbar.is-embedded {
    position: sticky;
    inset: 0 auto auto;
    pointer-events: auto;
  }
  .app-topbar.is-embedded > .app-topbar-row {
    min-height: 56px;
    padding-inline: 12px;
  }
}
</style>
