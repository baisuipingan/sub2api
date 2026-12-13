<template>
  <header
    class="sticky top-0 z-30 border-b border-[var(--oxa-border)] bg-[color-mix(in_srgb,var(--oxa-bg)_88%,transparent)] backdrop-blur-md"
  >
    <div class="mx-auto flex max-w-7xl items-center justify-between gap-4 px-4 py-3.5 sm:px-6 lg:px-8">
      <!-- 左：站点 Logo + 名称（可一键回官网首页） -->
      <div class="flex min-w-0 items-center gap-3">
        <template v-if="settings">
          <RouterLink
            to="/home"
            class="flex min-w-0 items-center gap-3 transition-opacity hover:opacity-85"
          >
            <span
              class="flex h-9 w-9 flex-shrink-0 items-center justify-center overflow-hidden rounded-xl border border-[var(--oxa-border)] bg-[var(--oxa-card)] p-1 shadow-sm"
            >
              <img :src="siteLogo || '/logo.svg'" alt="Logo" class="h-full w-full object-contain" />
            </span>
            <span class="truncate text-base font-bold tracking-tight text-[#121537] dark:text-white">
              {{ siteName }}
            </span>
          </RouterLink>
          <span class="hidden h-4 w-px bg-[var(--oxa-border)] sm:inline-block" aria-hidden="true"></span>
          <span class="hidden truncate text-xs font-medium text-[var(--oxa-caption)] sm:inline">
            {{ t('modelPlaza.title') }}
          </span>
        </template>
        <template v-else>
          <span class="h-9 w-9 flex-shrink-0 animate-pulse rounded-xl bg-[var(--oxa-well)]" aria-hidden="true"></span>
          <span class="h-5 w-28 animate-pulse rounded bg-[var(--oxa-well)]" aria-hidden="true"></span>
        </template>
      </div>

      <!-- 右：文档 + 语言 + 主题切换 + 登录/回到后台 -->
      <div class="flex shrink-0 items-center gap-2">
        <a
          v-if="docUrl"
          :href="docUrl"
          target="_blank"
          rel="noopener noreferrer"
          class="flex h-9 w-9 items-center justify-center rounded-xl text-[var(--oxa-caption)] transition-colors hover:bg-[var(--oxa-well)] hover:text-[#121537] dark:hover:text-white"
          :title="t('home.viewDocs')"
        >
          <Icon name="book" size="md" />
        </a>

        <LocaleSwitcher />

        <button
          type="button"
          class="flex h-9 w-9 items-center justify-center rounded-xl text-[var(--oxa-caption)] transition-colors hover:bg-[var(--oxa-well)] hover:text-[#121537] dark:hover:text-white"
          :title="themeToggleLabel"
          :aria-label="themeToggleLabel"
          @click="cycleThemePreference"
        >
          <Icon :name="themeIcon" size="md" />
        </button>

        <RouterLink
          v-if="isAuthenticated"
          :to="backTarget"
          class="inline-flex h-9 flex-shrink-0 items-center justify-center gap-1.5 rounded-xl bg-[#1E1B24] px-4 text-sm font-medium text-white transition-colors hover:bg-[#1A34C2] dark:bg-white dark:text-[#121537] dark:hover:bg-[#3478f6] dark:hover:text-white"
        >
          {{ t('modelPlaza.nav.backToDashboard') }}
        </RouterLink>
        <RouterLink
          v-else
          :to="{ path: '/login', query: { redirect: '/model-plaza' } }"
          class="inline-flex h-9 flex-shrink-0 items-center justify-center rounded-xl bg-[#1E1B24] px-4 text-sm font-medium text-white transition-colors hover:bg-[#1A34C2] dark:bg-white dark:text-[#121537] dark:hover:bg-[#3478f6] dark:hover:text-white"
        >
          {{ t('modelPlaza.nav.login') }}
        </RouterLink>
      </div>
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { sanitizeUrl } from '@/utils/url'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import Icon from '@/components/icons/Icon.vue'
import {
  useTheme,
  resolvedThemeIconName,
  themeModeI18nKey,
  nextThemeSwitchI18nKey,
} from '@/composables/useTheme'

const { t } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()

const settings = computed(() => appStore.cachedPublicSettings)
const siteName = computed(() => settings.value?.site_name || 'Sub2API')
const siteLogo = computed(() =>
  sanitizeUrl(settings.value?.site_logo || '', { allowRelative: true, allowDataUrl: true })
)
const docUrl = computed(() => sanitizeUrl(settings.value?.doc_url || appStore.docUrl || ''))
const isAuthenticated = computed(() => authStore.isAuthenticated)
const backTarget = computed(() => (authStore.isAdmin ? '/admin/dashboard' : '/dashboard'))

// 复用全局原子主题切换
const { themePreference, isDark, cycleThemePreference, initTheme } = useTheme()
const themeIcon = computed(() => resolvedThemeIconName(isDark.value))
const themeToggleLabel = computed(
  () => `${t(themeModeI18nKey(themePreference.value))} · ${t(nextThemeSwitchI18nKey(themePreference.value))}`,
)

onMounted(() => {
  initTheme()
})
</script>
