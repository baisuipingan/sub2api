<template>
  <div class="auth-shell" :class="{ 'is-dark': isDark }">
    <main class="auth-form">
      <div class="auth-form-inner">
        <div v-if="settingsLoaded" class="mb-8 text-center">
          <div class="mb-4 inline-flex h-12 w-12 items-center justify-center overflow-hidden rounded-[14px] bg-white">
            <img :src="siteLogo || '/logo.svg'" alt="Logo" class="h-full w-full object-contain" />
          </div>
          <p class="text-sm font-semibold tracking-[0.18em] text-[#121537] dark:text-white">{{ siteName }}</p>
        </div>

        <slot />

        <div v-if="$slots.footer" class="mt-6 text-center text-sm">
          <slot name="footer" />
        </div>
      </div>
    </main>

    <aside class="auth-hero" aria-hidden="true">
      <div class="max-w-md text-center">
        <h2 class="whitespace-pre-line text-5xl font-semibold leading-tight tracking-tight text-[#121537]">{{ t('auth.heroHeadline') }}</h2>
        <p class="mt-4 text-sm text-[#5F6276]">{{ siteSubtitle || t('auth.heroSupport') }}</p>
      </div>
    </aside>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores'
import { sanitizeUrl } from '@/utils/url'

const { t } = useI18n()
const appStore = useAppStore()

const siteName = computed(() => appStore.siteName || 'Sub2API')
const siteLogo = computed(() => sanitizeUrl(appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const siteSubtitle = computed(() => appStore.cachedPublicSettings?.site_subtitle || '')
const settingsLoaded = computed(() => appStore.publicSettingsLoaded)
const isDark = ref(document.documentElement.classList.contains('dark'))
let themeObserver: MutationObserver | null = null

onMounted(() => {
  appStore.fetchPublicSettings()
  themeObserver = new MutationObserver(() => {
    isDark.value = document.documentElement.classList.contains('dark')
  })
  themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] })
})

onBeforeUnmount(() => themeObserver?.disconnect())
</script>

<style scoped>
.auth-shell {
  display: flex;
  min-height: 100vh;
  background: #fff;
}

.auth-form {
  display: flex;
  flex: 1;
  align-items: center;
  justify-content: center;
  padding: 32px 24px;
}

.auth-form-inner {
  width: 100%;
  max-width: 420px;
}

.auth-hero {
  display: none;
}

@media (min-width: 1024px) {
  .auth-hero {
    display: flex;
    flex: 1;
    align-items: center;
    justify-content: center;
    padding: 48px;
    background:
      radial-gradient(circle at 28% 24%, rgba(186, 230, 210, 0.95), transparent 42%),
      radial-gradient(circle at 72% 38%, rgba(247, 196, 220, 0.9), transparent 40%),
      radial-gradient(circle at 48% 78%, rgba(214, 206, 245, 0.85), transparent 46%),
      #fff;
  }
}

.auth-shell.is-dark {
  background: #0d0f13;
}

.auth-shell.is-dark .auth-hero {
  background:
    radial-gradient(circle at 28% 24%, rgba(40, 80, 70, 0.55), transparent 42%),
    radial-gradient(circle at 72% 38%, rgba(90, 40, 70, 0.45), transparent 40%),
    #0d0f13;
}

.auth-shell.is-dark .auth-hero h2 {
  color: #fff;
}
.auth-shell.is-dark .auth-hero p {
  color: #a2a5b5;
}
</style>
