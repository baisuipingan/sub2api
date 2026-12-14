<template>
  <div class="relative" ref="dropdownRef">
    <button
      @click="toggleDropdown"
      :disabled="switching"
      :class="variant === 'oxa' ? 'oxa-tool' : ['flex items-center gap-1.5 rounded-lg px-2 py-1.5 text-sm font-medium text-gray-600 transition-colors hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-700', { 'locale-switcher-compact': compact }]"
      :title="currentLocale?.name"
      :aria-label="currentLocale?.name"
      :aria-expanded="isOpen"
      @keydown.esc="onEscape"
    >
      <span v-if="variant !== 'oxa'" class="text-base">{{ currentLocale?.flag }}</span>
      <span v-if="variant === 'oxa'" class="oxa-tool-code">{{ currentLocale?.code === 'zh' ? 'Zh' : 'En' }}</span>
      <span v-else-if="!compact" class="hidden sm:inline">{{ currentLocale?.code.toUpperCase() }}</span>
        <Icon
        v-if="variant !== 'oxa' && !compact"
        name="chevronDown"
        size="xs"
        class="text-gray-400 transition-transform duration-200"
        :class="{ 'rotate-180': isOpen }"
      />
    </button>

    <transition name="dropdown">
      <div
        v-if="isOpen"
        :class="[variant === 'oxa' ? 'oxa-pop' : 'absolute right-0 z-50 mt-1 w-32 overflow-hidden rounded-lg border border-gray-200 bg-white shadow-lg dark:border-dark-700 dark:bg-dark-800', { 'locale-menu-above': placement === 'top' }]"
      >
        <button
          v-for="locale in availableLocales"
          :key="locale.code"
          :disabled="switching"
          @click="selectLocale(locale.code)"
          :class="variant === 'oxa'
            ? { 'is-on': locale.code === currentLocaleCode }
            : ['flex w-full items-center gap-2 px-3 py-2 text-sm text-gray-700 transition-colors hover:bg-gray-100 dark:text-gray-200 dark:hover:bg-dark-700', { 'bg-primary-50 text-primary-600 dark:bg-primary-900/20 dark:text-primary-400': locale.code === currentLocaleCode }]"
        >
          <span v-if="variant !== 'oxa'" class="text-base">{{ locale.flag }}</span>
          <span>{{ locale.name }}</span>
          <Icon v-if="locale.code === currentLocaleCode" name="check" size="sm" class="ml-auto text-primary-500" />
        </button>
      </div>
    </transition>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { setLocale, availableLocales } from '@/i18n'

withDefaults(defineProps<{ placement?: 'top' | 'bottom'; compact?: boolean; variant?: 'default' | 'oxa' }>(), { placement: 'bottom', compact: false, variant: 'default' })
const { locale } = useI18n()

const isOpen = ref(false)
const dropdownRef = ref<HTMLElement | null>(null)
const switching = ref(false)

const currentLocaleCode = computed(() => locale.value)
const currentLocale = computed(() => availableLocales.find((l) => l.code === locale.value))

function toggleDropdown() {
  isOpen.value = !isOpen.value
}

function onEscape(event: KeyboardEvent) {
  if (!isOpen.value) return
  event.preventDefault()
  event.stopPropagation()
  isOpen.value = false
}

async function selectLocale(code: string) {
  if (switching.value || code === currentLocaleCode.value) {
    isOpen.value = false
    return
  }
  switching.value = true
  try {
    await setLocale(code)
    isOpen.value = false
    // 若当前地址带 ?lang= 参数，切换后需先剥离旧参数，防止重载时被 URL 强制覆盖
    const nextUrl = new URL(window.location.href)
    if (nextUrl.searchParams.has('lang')) {
      nextUrl.searchParams.delete('lang')
      window.location.replace(nextUrl.toString())
      return
    }
    // 分组名称等内容由后端按请求语言返回，整页刷新让已加载的数据换成新语言
    window.location.reload()
  } finally {
    switching.value = false
  }
}

function handleClickOutside(event: MouseEvent) {
  if (dropdownRef.value && !dropdownRef.value.contains(event.target as Node)) {
    isOpen.value = false
  }
}

/** 无论焦点在触发按钮还是菜单内部选项上，按下 Escape 键均可关闭语言菜单 */
function handleDocumentKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && isOpen.value) {
    isOpen.value = false
  }
}

onMounted(() => {
  document.addEventListener('click', handleClickOutside)
  document.addEventListener('keydown', handleDocumentKeydown)
})

onBeforeUnmount(() => {
  document.removeEventListener('click', handleClickOutside)
  document.removeEventListener('keydown', handleDocumentKeydown)
})
</script>

<style scoped>
.locale-switcher-compact { width:32px; height:32px; justify-content:center; padding:0; }
.locale-menu-above { top:auto; bottom:calc(100% + 4px); margin-top:0; left:0; right:auto; }
.dropdown-enter-active,
.dropdown-leave-active {
  transition: all 0.15s ease;
}

.dropdown-enter-from,
.dropdown-leave-to {
  opacity: 0;
  transform: scale(0.95) translateY(-4px);
}
</style>
