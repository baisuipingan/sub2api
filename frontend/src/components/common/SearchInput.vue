<template>
  <div class="relative w-full">
    <div class="pointer-events-none absolute inset-y-0 left-0 flex items-center pl-3">
      <Icon name="search" size="md" class="text-[color:var(--oxa-caption)]" />
    </div>
    <input
      v-model="searchValue"
      type="text"
      class="input pl-10"
      :class="{ 'pr-9': Boolean(searchValue) }"
      :placeholder="placeholder"
    />
    <button
      v-if="searchValue"
      type="button"
      class="absolute inset-y-0 right-0 flex items-center pr-3 text-[color:var(--oxa-caption)] transition-colors hover:text-[color:var(--oxa-ink)]"
      aria-label="清空搜索"
      @click="clearSearch"
    >
      <Icon name="x" size="sm" />
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount } from 'vue'
import Icon from '@/components/icons/Icon.vue'

const props = withDefaults(defineProps<{
  modelValue: string
  placeholder?: string
  debounceMs?: number
}>(), {
  placeholder: '搜索...',
  debounceMs: 300
})

const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void
  (e: 'search', value: string): void
}>()

let debounceTimer: ReturnType<typeof setTimeout> | null = null

function clearDebounceTimer() {
  if (debounceTimer !== null) {
    clearTimeout(debounceTimer)
    debounceTimer = null
  }
}

function scheduleSearch(value: string) {
  clearDebounceTimer()
  debounceTimer = setTimeout(() => {
    debounceTimer = null
    emit('search', value)
  }, props.debounceMs)
}

const searchValue = computed({
  get: () => props.modelValue,
  set: (value: string) => {
    emit('update:modelValue', value)
    scheduleSearch(value)
  }
})

function clearSearch() {
  // 清空时取消尚未触发的防抖搜索，防止旧关键词延后回写覆盖清空状态
  clearDebounceTimer()
  emit('update:modelValue', '')
  emit('search', '')
}

onBeforeUnmount(() => {
  clearDebounceTimer()
})
</script>
