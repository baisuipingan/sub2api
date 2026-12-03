<template>
  <div class="bs-chat-user-message">
    <div v-if="text" class="bs-chat-user-bubble">{{ text }}</div>
    <div v-if="date || text" class="bs-chat-user-actions">
      <time v-if="date" :datetime="date.toISOString()" :title="date.toLocaleString()">{{ formattedTime }}</time>
      <button v-if="text" type="button" class="bs-chat-icon" :aria-label="copyLabel" :title="copyLabel" @click="copyToClipboard(text)">
        <Icon :name="copied ? 'check' : 'copy'" size="sm" aria-hidden="true" />
      </button>
    </div>
    <slot />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'

const props = defineProps<{ text: string; timestamp?: number }>()
const { copied, copyToClipboard } = useClipboard()
const copyLabel = computed(() => copied.value ? '已复制' : '复制问题')
const date = computed(() => {
  const value = new Date(props.timestamp ?? 0)
  if (props.timestamp && Number.isFinite(value.getTime())) return value
  return undefined
})
const formattedTime = computed(() => date.value?.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }))
</script>
