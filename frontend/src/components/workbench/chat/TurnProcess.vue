<template>
  <div class="bs-chat-task-turn bso-task-turn" data-component="TaskTurnPanel">
    <details v-if="hasProcess || running" class="bs-chat-process bs-chat-turn-process" :open="processOpen">
      <summary
        ref="processSummary"
        :aria-label="processLabel === '执行过程' ? processLabel : '执行过程，' + processLabel"
        :aria-disabled="running || undefined"
        @click.prevent="toggleProcess"
      >
        <span>{{ processLabel }}</span>
        <Icon name="chevronRight" size="sm" aria-hidden="true" />
      </summary>
      <div ref="processBody" class="bs-chat-turn-process-body">
        <slot name="process" />
        <slot v-if="running" name="live" />
        <div v-if="running && progressLabel" class="bso-breathing" role="status">
          <Icon name="refresh" size="sm" class="bs-chat-spin" aria-hidden="true" />
          <span>{{ progressLabel }}</span>
        </div>
      </div>
    </details>
    <p v-else-if="elapsed" class="bs-chat-turn-time">{{ elapsed }}</p>
    <slot />
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import './workbenchArtifacts.css'

// The disclosure and focus behavior come from MiloRouter's TaskProgress.
// The workbench supplies its own transcript without coupling this view to a run API.
const props = defineProps<{
  hasProcess: boolean
  running: boolean
  elapsedMs?: number
  progressLabel?: string
}>()

const processExpanded = ref(false)
const processOpen = computed(() => props.running || processExpanded.value)
const processSummary = ref<HTMLElement>()
const processBody = ref<HTMLElement>()
const elapsed = computed(() => {
  if (props.elapsedMs == null || !Number.isFinite(props.elapsedMs) || props.elapsedMs < 0) return undefined
  const seconds = Math.floor(props.elapsedMs / 1000)
  if (seconds === 0) return '用时不到 1 秒'
  const minutes = Math.floor(seconds / 60)
  return `用时 ${minutes ? `${minutes} 分钟 ` : ''}${seconds % 60} 秒`
})
const processLabel = computed(() => (props.running ? undefined : elapsed.value) ?? '执行过程')

function toggleProcess() {
  if (!props.running) processExpanded.value = !processExpanded.value
}

watch(processOpen, open => {
  if (!open && processBody.value?.contains(document.activeElement)) processSummary.value?.focus()
})
</script>

<style scoped>
.bs-chat-turn-time { margin: 6px 0 10px; color: var(--bc-muted); font-size: 13px; }
@media (prefers-reduced-motion: reduce) {
  .bso-breathing .bs-chat-spin { animation: none; }
}
</style>
