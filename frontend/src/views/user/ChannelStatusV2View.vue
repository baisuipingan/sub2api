<template>
  <div class="oxa-status-page mx-auto max-w-[1380px] space-y-5 pb-10">
    <div class="flex flex-wrap items-center justify-between gap-3 pt-1">
      <div v-if="platforms.length" class="segment" role="group" :aria-label="tr('platforms')">
        <button type="button" :aria-pressed="!selectedPlatform" @click="selectPlatform(null)">{{ tr('all') }}</button>
        <button
          v-for="platform in platforms"
          :key="platform"
          type="button"
          :aria-pressed="selectedPlatform === platform"
          @click="selectPlatform(platform)"
        >
          <ProviderIcon :provider="platform" colored :size="15" />
          {{ platformLabel(platform) }}
        </button>
      </div>
      <div class="flex items-center gap-2">
        <div role="group" :aria-label="t('channelMonitorV2.timeRange')" class="segment">
          <button
            v-for="range in ranges"
            :key="range"
            type="button"
            :aria-pressed="selectedRange === range"
            @click="selectRange(range)"
          >
            {{ t(`channelMonitorV2.ranges.${range}`) }}
          </button>
        </div>
        <button
          type="button"
          class="inline-flex h-8 w-8 items-center justify-center rounded-lg text-gray-500 hover:bg-gray-100 disabled:opacity-50 dark:text-gray-400 dark:hover:bg-dark-700"
          :aria-label="t('channelMonitorV2.statusPage.refreshAria')"
          :disabled="loading"
          @click="refresh"
        >
          <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
        </button>
      </div>
    </div>

    <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-gray-500 dark:text-gray-400">
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1" role="status" aria-live="polite">
        <strong v-if="delayed" class="badge" data-tone="stale">{{ tr('delayed') }}</strong>
        <strong v-else-if="visible.length" class="badge" :data-tone="tone(summary)">
          <span class="dot" />{{ tr(summary === 'clear' ? 'allClear' : 'affected') }}
        </strong>
        <span v-if="updatedAt">{{ t('channelMonitorV2.updatedTo', { time: updatedAt }) }}</span>
      </div>
      <div class="flex flex-wrap items-center gap-3.5">
        <span v-for="state in legend" :key="state" class="inline-flex items-center gap-1.5">
          <i class="h-2.5 w-2.5 rounded-sm" :class="legendColor[state]" />
          {{ tr(`states.${state}`) }}
        </span>
      </div>
    </div>
    <p v-if="delayed" role="alert" class="rounded-xl bg-amber-50 px-4 py-3 text-sm text-amber-800 dark:bg-amber-900/20 dark:text-amber-200">
      {{ report ? tr('staleDetail') : tr('unavailable') }}
    </p>
    <div v-if="loading && !report" class="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <div v-for="i in 4" :key="i" class="h-32 animate-pulse rounded-xl bg-white dark:bg-dark-800" />
    </div>
    <EmptyState
      v-else-if="report && !visible.length"
      :title="t('channelMonitorV2.statusPage.emptyTitle')"
      :description="t('channelMonitorV2.statusPage.emptyDescription')"
    />
    <div v-if="report" class="space-y-7">
      <section v-for="group in visible" :key="group.id" class="space-y-3.5">
        <div class="flex flex-wrap items-center gap-2.5">
          <ProviderIcon :provider="group.row.platform" colored :size="19" />
          <h2 class="break-words text-[16px] font-semibold text-[#121537] dark:text-white">{{ group.row.group_name }}</h2>
          <span class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ platformLabel(group.row.platform) }}</span>
          <span class="ml-auto badge" :data-tone="tone(group.row.status)">
            <span class="dot" />{{ tr(`states.${group.row.status}`) }}
          </span>
        </div>
        <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
          <article
            v-for="row in group.models.length ? group.models : [group.row]"
            :key="row.model"
            class="min-w-0 rounded-[14px] border border-gray-100 bg-white px-4 py-3.5 shadow-[var(--oxa-shadow-card)] dark:border-[#2c2f44] dark:bg-[#1e2030] dark:shadow-none"
          >
            <div class="mb-3 flex min-h-6 flex-wrap items-center justify-between gap-2">
              <h3 class="min-w-0 truncate text-sm font-semibold text-gray-900 dark:text-gray-100" :title="row.model">{{ row.model || tr('groupHistory') }}</h3>
              <span v-if="row.model" class="badge" :data-tone="tone(row.status)">
                <span class="dot" />
                {{ row.inherited ? tr('inherited') : tr(`states.${row.status}`) }}
              </span>
            </div>
            <IncidentHistory :row="row" :start="report.start" :seconds="report.bucket_seconds" :range="displayRange" />
          </article>
        </div>
      </section>
    </div>
    <p v-if="report" class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ tr('intro') }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import ProviderIcon from '@/components/user/monitor/ProviderIcon.vue'
import IncidentHistory from '@/features/channel-monitor-v2/IncidentHistory.vue'
import { getAvailability, type IncidentReport, type IncidentRow, type IncidentStatus } from '@/api/channelMonitorV2'

const { t, locale } = useI18n()
const tr = (key: string) => t(`channelMonitorV2.incident.${key}`)
const route = useRoute()
const router = useRouter()
const ranges = ['1d', '3d', '1w'] as const
type StatusRange = typeof ranges[number]
interface Group { id: string; row: IncidentRow; models: IncidentRow[] }
const legend = ['clear', 'degraded', 'down', 'stale'] as const
const legendColor = { clear: 'bg-[#26b884]', degraded: 'bg-[#f59e0b]', down: 'bg-[#e64e61]', stale: 'hatch' }
const labels: Record<string, string> = {
  anthropic: 'Anthropic', openai: 'OpenAI', gemini: 'Gemini', grok: 'Grok', deepseek: 'DeepSeek', kimi: 'Kimi',
  zhipu: 'Zhipu GLM', minimax: 'MiniMax', antigravity: 'Antigravity', opencode_go: 'OpenCode', kiro: 'Kiro',
}
const platformLabel = (platform: string) => labels[platform] || platform.toUpperCase()
function normalizeRange(raw: unknown): StatusRange {
  const value = Array.isArray(raw) ? raw[0] : raw
  return value === '3d' || value === '1w' ? value : '1d'
}
function normalizePlatform(raw: unknown) {
  const value = Array.isArray(raw) ? raw[0] : raw
  return typeof value === 'string' && value.trim() ? value.trim().toLowerCase() : null
}
const selectedRange = ref<StatusRange>(normalizeRange(route.query.range))
const displayRange = ref(selectedRange.value)
const selectedPlatform = ref(normalizePlatform(route.query.platform))
const loading = ref(false)
const failed = ref(false)
const report = ref<IncidentReport | null>(null)
const delayed = computed(() => failed.value || report.value?.delayed)
const platforms = computed(() => [...new Set(report.value?.items.map((row) => row.platform))])
const visible = computed<Group[]>(() => {
  const groups = new Map<string, Group>()
  const id = (row: IncidentRow) => `${row.platform}/${row.group_id}`
  for (const row of report.value?.items ?? []) {
    if (selectedPlatform.value && row.platform !== selectedPlatform.value) continue
    if (!row.model) groups.set(id(row), { id: id(row), row, models: [] })
  }
  for (const row of report.value?.items ?? []) {
    if (row.model) groups.get(id(row))?.models.push(row)
  }
  return [...groups.values()]
})
function tone(state: IncidentStatus) {
  if (state === 'recovered' || state === 'clear') return 'clear'
  return state === 'down' || state === 'stale' ? state : 'warning'
}
const summary = computed<IncidentStatus>(() => {
  const states = visible.value.flatMap((group) => [group.row, ...group.models]).map((row) => tone(row.status))
  if (states.includes('down')) return 'down'
  return states.some((v) => v !== 'clear') ? 'degraded' : 'clear'
})
const updatedAt = computed(() => {
  const value = report.value?.data_through
  return value ? new Date(value).toLocaleString(locale.value, { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }) : ''
})
function syncQuery() {
  const query = { ...route.query, range: selectedRange.value, platform: selectedPlatform.value ?? undefined }
  void router.replace({ query }).catch(() => {})
}
function selectPlatform(platform: string | null) { selectedPlatform.value = platform; syncQuery() }
function selectRange(range: StatusRange) { selectedRange.value = range; syncQuery() }

let current: AbortController | null = null
let timer: ReturnType<typeof setTimeout> | undefined
async function refresh() {
  clearTimeout(timer)
  current?.abort()
  const controller = new AbortController()
  current = controller
  loading.value = true
  const range = selectedRange.value
  try {
    const value = await getAvailability({ range, platforms: [], groupIds: [], models: [] }, false, controller.signal)
    if (controller.signal.aborted) return
    report.value = value
    displayRange.value = range
    failed.value = false
    if (selectedPlatform.value && !platforms.value.includes(selectedPlatform.value)) selectPlatform(null)
  } catch {
    if (!controller.signal.aborted) {
      failed.value = true
      if (report.value && displayRange.value !== selectedRange.value) {
        selectedRange.value = displayRange.value
        syncQuery()
      }
    }
  } finally {
    if (!controller.signal.aborted) {
      loading.value = false
      timer = setTimeout(() => { if (!document.hidden) void refresh() }, Math.max(60, report.value?.refresh_interval_seconds || 60) * 1000)
    }
  }
}
function wake() { if (!document.hidden && !loading.value) void refresh() }
watch(() => route.query.platform, (v) => { selectedPlatform.value = normalizePlatform(v) })
watch(() => route.query.range, (v) => { selectedRange.value = normalizeRange(v) })
watch(selectedRange, (range) => { if (range !== displayRange.value || !failed.value) void refresh() })
onMounted(() => { document.addEventListener('visibilitychange', wake); void refresh() })
onBeforeUnmount(() => { clearTimeout(timer); current?.abort(); document.removeEventListener('visibilitychange', wake) })
</script>

<style scoped>
.segment {
  @apply inline-flex flex-wrap items-center gap-0.5 rounded-xl border border-gray-200 bg-white p-1 text-xs dark:border-[#2c2f44] dark:bg-[#161826];
}
.segment button {
  @apply inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 font-medium text-gray-500 transition-colors hover:text-gray-900 dark:text-gray-400 dark:hover:text-white;
}
.segment button[aria-pressed='true'] {
  @apply bg-gray-100 font-semibold text-gray-900 dark:bg-[#272b3f] dark:text-white;
}
.badge {
  @apply inline-flex shrink-0 items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium;
}
.badge[data-tone='clear'] { @apply bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-400; }
.badge[data-tone='warning'] { @apply bg-amber-50 text-amber-800 dark:bg-amber-400/10 dark:text-amber-300; }
.badge[data-tone='down'] { @apply bg-rose-50 text-rose-700 dark:bg-rose-400/10 dark:text-rose-300; }
.badge[data-tone='stale'] { @apply bg-slate-100 text-slate-600 dark:bg-slate-700 dark:text-slate-200; }
.dot { @apply h-1.5 w-1.5 rounded-full bg-current; }
.hatch { background: repeating-linear-gradient(135deg, #94a3b84d 0 3px, #94a3b814 3px 6px); }
</style>
