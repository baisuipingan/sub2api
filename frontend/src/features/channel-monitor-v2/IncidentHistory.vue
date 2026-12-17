<template>
  <div class="space-y-1.5">
    <div
      ref="track"
      class="history flex touch-pan-y items-stretch gap-[2px] sm:gap-[3px]"
      :class="compact ? 'h-5' : 'h-8'"
      role="slider"
      tabindex="0"
      :aria-label="label"
      :aria-valuemin="1"
      :aria-valuemax="row.slots.length"
      :aria-valuenow="target + 1"
      :aria-valuetext="detail"
      @pointermove="follow"
      @pointerdown="choose"
      @pointerleave="leave"
      @focus="focus"
      @blur="clear"
      @keydown.left.prevent="move(-1)"
      @keydown.right.prevent="move(1)"
      @keydown.home.prevent="selected = 0"
      @keydown.end.prevent="selected = row.slots.length - 1"
      @keydown.esc="clear"
    >
      <span
        v-for="(state, index) in row.slots"
        :key="index"
        class="block min-w-0 flex-1 rounded-[3px] transition-opacity"
        :class="{
          'opacity-60': selected !== null && index !== selected,
          'ring-1 ring-current ring-offset-1 dark:ring-offset-slate-900': index === selected,
        }"
        :data-state="state"
        aria-hidden="true"
      />
    </div>
    <div v-if="!compact || selected !== null" class="flex min-h-4 flex-wrap items-center justify-between gap-x-1 text-[11px] leading-4 tabular-nums text-gray-500 dark:text-gray-400">
      <template v-if="selected === null">
        <span>{{ t(`channelMonitorV2.statusPage.axisStart.${range}`) }}</span>
        <span>{{ t('channelMonitorV2.statusPage.axisEnd') }}</span>
      </template>
      <template v-else>
        <span>{{ period }}</span>
        <span class="font-medium">{{ stateLabel }}</span>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { IncidentRow } from '@/api/channelMonitorV2'

const props = defineProps<{
  row: IncidentRow
  start: string
  seconds: number
  range: string
  compact?: boolean
}>()
const { t, locale } = useI18n()
const track = ref<HTMLElement | null>(null)
const selected = ref<number | null>(null)
let pinned = false
const target = computed(() => selected.value ?? props.row.slots.length - 1)
const label = computed(() => `${props.row.model || props.row.group_name} · ${t('channelMonitorV2.incident.history')}`)
const format = (date: Date, day: boolean) =>
  date.toLocaleString(locale.value, {
    ...(day ? { month: '2-digit', day: '2-digit' } : {}),
    hour: '2-digit', minute: '2-digit', hour12: false,
  })
const period = computed(() => {
  const from = new Date(Date.parse(props.start) + target.value * props.seconds * 1000)
  const to = new Date(Math.min(from.getTime() + props.seconds * 1000, Date.now()))
  return `${format(from, true)} – ${format(to, from.toDateString() !== to.toDateString())}`
})
const stateLabel = computed(() => {
  const status = props.row.slots[target.value]
  return status === 'clear' ? t('channelMonitorV2.incident.noIssue') : t(`channelMonitorV2.incident.states.${status}`)
})
const detail = computed(() => `${period.value} · ${stateLabel.value}`)

function follow(event: PointerEvent) {
  const rect = track.value?.getBoundingClientRect()
  if (!rect?.width) return
  const count = props.row.slots.length
  selected.value = Math.max(0, Math.min(count - 1, Math.floor((event.clientX - rect.left) / rect.width * count)))
}
function choose(event: PointerEvent) {
  pinned = true
  follow(event)
}
function leave() { if (!pinned) clear() }
function focus() { if (selected.value === null) selected.value = props.row.slots.length - 1 }
function clear() { pinned = false; selected.value = null }
function move(delta: number) {
  pinned = true
  selected.value = Math.max(0, Math.min(props.row.slots.length - 1, target.value + delta))
}
watch(() => props.start, clear)
</script>

<style scoped>
.history {
  border-radius: 4px;
  cursor: crosshair;
  outline-offset: 4px;
}
.history [data-state='clear'] { background: #26b884; }
.history [data-state='recovered'] { background: #0d9488; }
.history [data-state='degraded'], .history [data-state='partial'] { background: #f59e0b; }
.history [data-state='pending'], .history [data-state='recovering'] { background: #f5b858; }
.history [data-state='down'] { background: #e64e61; }
.history [data-state='stale'] { background: repeating-linear-gradient(135deg, #94a3b84d 0 3px, #94a3b814 3px 6px); }
</style>
