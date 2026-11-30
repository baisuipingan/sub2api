<template>
  <div class="bs-chat-task-turn bso-task-turn" data-component="TaskTurnPanel">
    <details v-if="hasProcess || running" class="bs-chat-process bs-chat-turn-process" :open="processOpen">
      <summary
        ref="processSummary"
        :aria-label="processLabel === '执行过程' ? processLabel : '执行过程，' + processLabel"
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
  startedAt?: number
  elapsedMs?: number
  progressLabel?: string
}>()

const processExpanded = ref<boolean>()
const processOpen = computed(() => processExpanded.value ?? props.running)
const processSummary = ref<HTMLElement>()
const processBody = ref<HTMLElement>()
const clock = ref(Date.now())

function duration(ms: number) {
  const seconds = Math.floor(ms / 1000)
  const minutes = Math.floor(seconds / 60)
  return `${minutes ? `${minutes} 分钟 ` : ''}${seconds % 60} 秒`
}

const elapsed = computed(() => {
  const value = props.elapsedMs
  if (value == null || !Number.isFinite(value) || value < 0) return undefined
  return value < 1000 ? '用时不到 1 秒' : `用时 ${duration(value)}`
})
const processLabel = computed(() => {
  if (!props.running) return elapsed.value ?? '执行过程'
  if (props.startedAt == null) return '进行中'
  return `进行中 · ${duration(Math.max(0, clock.value - props.startedAt))}`
})

function toggleProcess() {
  processExpanded.value = !processOpen.value
}

watch(() => props.running, (running, _previous, onCleanup) => {
  processExpanded.value = undefined
  if (!running) return
  clock.value = Date.now()
  const timer = window.setInterval(() => { clock.value = Date.now() }, 1000)
  onCleanup(() => window.clearInterval(timer))
}, { immediate: true })

watch(processOpen, open => {
  if (!open && processBody.value?.contains(document.activeElement)) processSummary.value?.focus()
})
</script>

<style scoped>
.bs-chat-turn-time { margin: 6px 0 10px; color: var(--bc-muted); font-size: 13px; }
.bs-chat-turn-process > summary { font-variant-numeric: tabular-nums; }
@media (prefers-reduced-motion: reduce) {
  .bso-breathing .bs-chat-spin { animation: none; }
}
</style>
