<template>
  <div>
    <button type="button" class="milo-light" @click="openPalette">
      <span class="milo-light-orb" aria-hidden="true"></span>
      <span>{{ t('nav.commandLight') }}</span>
      <kbd class="milo-light-kbd">⌘K</kbd>
    </button>

    <div v-if="open" class="milo-light-backdrop" @click.self="close">
      <div class="milo-light-panel" role="dialog" aria-modal="true" :aria-label="t('nav.commandLight')">
        <input
          ref="inputRef"
          v-model="query"
          class="milo-light-input"
          type="text"
          :placeholder="t('nav.commandLightHint')"
          @keydown="onInputKey"
        />
        <div v-if="filtered.length" class="milo-light-list" role="listbox">
          <button
            v-for="(item, index) in filtered"
            :key="item.path"
            type="button"
            class="milo-light-row"
            :class="{ 'is-active': index === cursor }"
            role="option"
            :aria-selected="index === cursor"
            @mouseenter="cursor = index"
            @click="go(item)"
          >
            <span class="truncate">{{ item.label }}</span>
            <span class="milo-light-path">{{ item.path }}</span>
          </button>
        </div>
        <p v-else class="milo-light-empty">{{ t('nav.commandLightEmpty') }}</p>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter, type RouteRecordNormalized } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'

interface JumpItem {
  path: string
  label: string
  haystack: string
}

const router = useRouter()
const authStore = useAuthStore()
const { t } = useI18n()

const open = ref(false)
const query = ref('')
const cursor = ref(0)
const inputRef = ref<HTMLInputElement | null>(null)

function labelOf(route: RouteRecordNormalized) {
  const key = route.meta.titleKey
  if (key) {
    const translated = t(key)
    if (translated && translated !== key) return String(translated)
  }
  return route.meta.title || route.path
}

const items = computed<JumpItem[]>(() => {
  const seen = new Set<string>()
  const out: JumpItem[] = []
  for (const route of router.getRoutes()) {
    if (!route.path || route.path === '/' || route.path.includes(':')) continue
    if (route.meta.requiresAuth === false || route.meta.hideInMenu) continue
    if (route.meta.requiresAdmin && !authStore.isAdmin) continue
    if (route.path.startsWith('/admin') && !authStore.isAdmin) continue
    if (seen.has(route.path)) continue
    seen.add(route.path)
    const label = labelOf(route)
    out.push({
      path: route.path,
      label,
      haystack: `${label} ${route.path}`.toLowerCase(),
    })
  }
  return out.sort((a, b) => a.label.localeCompare(b.label, 'zh'))
})

const filtered = computed(() => {
  const keyword = query.value.trim().toLowerCase()
  const source = keyword ? items.value.filter(item => item.haystack.includes(keyword)) : items.value
  return source.slice(0, 8)
})

watch(filtered, () => {
  cursor.value = 0
})

function openPalette() {
  open.value = true
  query.value = ''
  cursor.value = 0
  nextTick(() => inputRef.value?.focus())
}

function close() {
  open.value = false
}

function go(item: JumpItem) {
  close()
  if (router.currentRoute.value.path !== item.path) router.push(item.path)
}

function onInputKey(event: KeyboardEvent) {
  if (event.key === 'ArrowDown') {
    event.preventDefault()
    cursor.value = filtered.value.length ? (cursor.value + 1) % filtered.value.length : 0
  } else if (event.key === 'ArrowUp') {
    event.preventDefault()
    cursor.value = filtered.value.length ? (cursor.value - 1 + filtered.value.length) % filtered.value.length : 0
  } else if (event.key === 'Enter') {
    event.preventDefault()
    const item = filtered.value[cursor.value]
    if (item) go(item)
  } else if (event.key === 'Escape') {
    event.preventDefault()
    close()
  }
}

function onWindowKey(event: KeyboardEvent) {
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
    event.preventDefault()
    if (open.value) close()
    else openPalette()
    return
  }
  if (event.key === 'Escape' && open.value) close()
}

onMounted(() => window.addEventListener('keydown', onWindowKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onWindowKey))
</script>

<style scoped>
.milo-light {
  position: fixed;
  right: 24px;
  bottom: 18px;
  z-index: 45;
  display: flex;
  align-items: center;
  gap: 8px;
  height: 32px;
  padding: 0 10px 0 8px;
  border-radius: 999px;
  background: transparent;
  color: #5f6276;
  font-size: 13px;
  font-weight: 500;
  letter-spacing: 0;
  text-transform: none;
  box-shadow: none;
}

.milo-light:hover {
  color: #1a34c2;
}

@media (min-width: 1280px) {
  .milo-light {
    right: 424px;
  }
}

.milo-light-orb {
  width: 28px;
  height: 28px;
  border-radius: 999px;
  background: conic-gradient(from 200deg, #6d7cff, #ee63c8, #7ce7c5, #6d7cff);
  box-shadow: inset 0 0 0 6px #121537;
}

.milo-light-kbd {
  margin-left: 4px;
  border-radius: 6px;
  background: rgba(255, 255, 255, 0.12);
  padding: 2px 6px;
  font-size: 10px;
  letter-spacing: 0;
  font-weight: 500;
}

.milo-light-backdrop {
  position: fixed;
  inset: 0;
  z-index: 60;
  display: flex;
  align-items: flex-start;
  justify-content: center;
  padding: 18vh 16px 16px;
  background: rgba(18, 21, 55, 0.28);
}

.milo-light-panel {
  width: min(560px, 100%);
  overflow: hidden;
  border-radius: 18px;
  border: 1px solid var(--oxa-border);
  background: var(--oxa-modal);
  box-shadow: var(--oxa-shadow-modal);
}

.milo-light-input {
  width: 100%;
  border: 0;
  border-bottom: 1px solid var(--oxa-border);
  background: transparent;
  padding: 16px 18px;
  font-size: 15px;
  color: var(--oxa-ink);
  outline: none;
}

.milo-light-input::placeholder {
  color: var(--oxa-caption);
}

.milo-light-list {
  max-height: 320px;
  overflow: auto;
  padding: 6px;
}

.milo-light-row {
  display: flex;
  width: 100%;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  border-radius: 12px;
  padding: 10px 12px;
  text-align: left;
  font-size: 14px;
  color: #121537;
}

.milo-light-row.is-active {
  background: #f4f6fa;
}

.milo-light-path {
  flex-shrink: 0;
  font-size: 12px;
  color: var(--oxa-caption);
}

.milo-light-empty {
  padding: 22px 18px;
  text-align: center;
  font-size: 13px;
  color: var(--oxa-text-2);
}
</style>

<style>
/* 深色样式放在非 scoped 块中，避免 Vue scoped 编译器截断全局深色后代选择器造成全局 .dark 样式泄漏 */
.dark .milo-light {
  color: #7f8297;
}

.dark .milo-light:hover {
  color: #fff;
}

.dark .milo-light-panel {
  border-color: rgba(255, 255, 255, 0.14);
  background: var(--oxa-modal);
}

.dark .milo-light-input {
  color: var(--oxa-ink);
  background: transparent;
  border-bottom-color: var(--oxa-border);
}

.dark .milo-light-row {
  color: #fff;
}

.dark .milo-light-row.is-active {
  background: #272b33;
}
</style>
