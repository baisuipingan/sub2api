<template>
  <div class="mx-auto w-full max-w-6xl space-y-5 pb-12">
    <!-- OxaPay 风格顶部工具栏：全局状态 + 分段时间窗（24h / 3d / 1w） -->
    <header
      class="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-[#e6eaf2] bg-white px-5 py-4 shadow-[0_1px_2px_rgba(15,23,42,0.03)] dark:border-white/[0.08] dark:bg-[#151823] sm:px-6"
    >
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-3">
          <h1 class="text-lg font-bold tracking-tight text-slate-900 dark:text-white sm:text-xl">
            {{ t('channelMonitorV2.statusPage.title') }}
          </h1>
          <span
            class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium ring-1 ring-inset"
            :class="
              overallDegraded
                ? 'bg-amber-50 text-amber-700 ring-amber-200/80 dark:bg-amber-500/10 dark:text-amber-300 dark:ring-amber-500/25'
                : 'bg-emerald-50 text-emerald-700 ring-emerald-200/80 dark:bg-emerald-500/10 dark:text-emerald-300 dark:ring-emerald-500/25'
            "
          >
            <span class="relative flex h-2 w-2">
              <span
                class="relative inline-flex h-2 w-2 rounded-full"
                :class="overallDegraded ? 'bg-amber-500' : 'bg-emerald-500'"
              />
            </span>
            {{
              overallDegraded
                ? t('channelMonitorV2.statusPage.partialDegraded')
                : t('channelMonitorV2.statusPage.allOperational')
            }}
          </span>
        </div>
        <p class="mt-1 flex flex-wrap items-center gap-2 text-xs text-slate-500 dark:text-slate-400">
          <span>{{ t('channelMonitorV2.statusPage.subtitle') }}</span>
          <span v-if="snapshot?.coverage?.data_through" class="text-slate-300 dark:text-slate-600">·</span>
          <span v-if="snapshot?.coverage?.data_through" class="tabular-nums">
            {{ t('channelMonitorV2.updatedTo', { time: formatUpdatedTime(snapshot.coverage.data_through) }) }}
          </span>
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <div
          class="inline-flex items-center rounded-xl border border-[#e6eaf2] bg-[#f6f8fc] p-1 dark:border-white/[0.08] dark:bg-[#0e111a]"
          role="group"
          :aria-label="t('channelMonitorV2.timeRange')"
        >
          <button
            v-for="opt in rangeOptions"
            :key="opt.value"
            type="button"
            class="rounded-lg px-3 py-1.5 text-xs font-medium transition-all"
            :class="
              selectedRange === opt.value
                ? 'bg-white text-slate-900 shadow-sm dark:bg-[#1f2433] dark:text-white'
                : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
            "
            @click="selectedRange = opt.value"
          >
            {{ opt.label }}
          </button>
        </div>

        <button
          type="button"
          class="inline-flex h-9 w-9 items-center justify-center rounded-xl border border-[#e6eaf2] bg-white text-slate-500 transition hover:bg-slate-50 hover:text-slate-800 disabled:opacity-50 dark:border-white/[0.08] dark:bg-[#151823] dark:text-slate-400 dark:hover:bg-white/[0.04] dark:hover:text-slate-200"
          :title="t('channelMonitorV2.statusPage.refreshAria')"
          :aria-label="t('channelMonitorV2.statusPage.refreshAria')"
          :disabled="loading"
          @click="reload(false)"
        >
          <Icon name="refresh" size="sm" :class="loading || refreshing ? 'animate-spin' : ''" />
        </button>
      </div>
    </header>

    <!-- 首次开启被动聚合的历史回补进度条 -->
    <div
      v-if="bootstrapActive"
      class="rounded-2xl border border-blue-200/80 bg-blue-50/70 px-5 py-3 dark:border-blue-500/20 dark:bg-blue-950/30"
      role="status"
      aria-live="polite"
    >
      <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span class="font-semibold text-blue-900 dark:text-blue-200">
          {{ t('channelMonitorV2.bootstrap.title') }}
        </span>
        <span class="font-medium tabular-nums text-blue-700 dark:text-blue-300">
          {{ t('channelMonitorV2.bootstrap.progress', { percent: bootstrapPercent }) }}
        </span>
      </div>
      <div class="mt-2 h-1.5 overflow-hidden rounded-full bg-blue-200/70 dark:bg-blue-900/50">
        <div
          class="h-full rounded-full bg-[#3478f6] transition-[width] duration-500 ease-out"
          :style="{ width: `${bootstrapPercent}%` }"
        />
      </div>
    </div>

    <!-- 轻量分组筛选 + 四态极简图例 -->
    <div class="flex flex-wrap items-center justify-between gap-3 px-0.5">
      <div class="flex flex-wrap items-center gap-1.5">
        <template v-if="groupFilterOptions.length > 1">
          <button
            type="button"
            class="rounded-full px-3 py-1 text-xs font-medium transition"
            :class="
              selectedGroupId === null
                ? 'bg-[#3478f6] text-white shadow-sm'
                : 'border border-[#e6eaf2] bg-white text-slate-600 hover:border-slate-300 dark:border-white/[0.08] dark:bg-[#151823] dark:text-slate-300'
            "
            @click="selectedGroupId = null"
          >
            {{ t('channelMonitorV2.statusPage.allGroups') }}
          </button>
          <button
            v-for="g in groupFilterOptions"
            :key="g.id"
            type="button"
            class="rounded-full px-3 py-1 text-xs font-medium transition"
            :class="
              selectedGroupId === g.id
                ? 'bg-[#3478f6] text-white shadow-sm'
                : 'border border-[#e6eaf2] bg-white text-slate-600 hover:border-slate-300 dark:border-white/[0.08] dark:bg-[#151823] dark:text-slate-300'
            "
            @click="selectedGroupId = g.id"
          >
            {{ g.name }}
          </button>
        </template>
      </div>

      <div class="flex flex-wrap items-center gap-4 text-[11.5px] text-slate-500 dark:text-slate-400">
        <span class="inline-flex items-center gap-1.5">
          <i class="legend-dot bar-healthy" />
          {{ t('channelMonitorV2.statusPage.legend.healthy') }}
        </span>
        <span class="inline-flex items-center gap-1.5">
          <i class="legend-dot bar-quiet" />
          {{ t('channelMonitorV2.statusPage.legend.quiet') }}
        </span>
        <span class="inline-flex items-center gap-1.5">
          <i class="legend-dot bar-warning" />
          {{ t('channelMonitorV2.statusPage.legend.warning') }}
        </span>
        <span class="inline-flex items-center gap-1.5">
          <i class="legend-dot bar-critical" />
          {{ t('channelMonitorV2.statusPage.legend.critical') }}
        </span>
      </div>
    </div>

    <!-- 骨架加载 -->
    <div v-if="loading && !matrix" class="grid grid-cols-1 gap-4 md:grid-cols-2">
      <div
        v-for="i in 4"
        :key="i"
        class="h-36 animate-pulse rounded-2xl border border-[#e6eaf2] bg-white p-4 dark:border-white/[0.08] dark:bg-[#151823]"
      />
    </div>

    <!-- 空状态 -->
    <div
      v-else-if="visibleGroupSections.length === 0"
      class="rounded-2xl border border-[#e6eaf2] bg-white py-12 dark:border-white/[0.08] dark:bg-[#151823]"
    >
      <EmptyState
        :title="t('channelMonitorV2.statusPage.emptyTitle')"
        :description="t('channelMonitorV2.statusPage.emptyDescription')"
      />
    </div>

    <!-- 分组分区 + Krill 风格 2 列 OxaPay 卡片 -->
    <div v-else class="space-y-7">
      <section
        v-for="group in visibleGroupSections"
        :key="group.groupId"
        class="space-y-3"
      >
        <div class="flex items-center gap-2.5 px-0.5">
          <span class="relative flex h-2.5 w-2.5">
            <span
              v-if="group.state === 'healthy'"
              class="absolute inline-flex h-full w-full animate-ping rounded-full bg-emerald-400 opacity-50"
            />
            <span
              class="relative inline-flex h-2.5 w-2.5 rounded-full"
              :class="
                group.state === 'critical'
                  ? 'bg-red-500'
                  : group.state === 'warning'
                    ? 'bg-amber-500'
                    : 'bg-emerald-500'
              "
            />
          </span>
          <h2 class="text-sm font-semibold text-slate-900 dark:text-white">
            {{ group.groupName }}
          </h2>
          <span
            class="rounded-md border border-[#e6eaf2] bg-[#f6f8fc] px-2 py-0.5 text-[11px] font-medium uppercase tracking-wide text-slate-500 dark:border-white/[0.08] dark:bg-[#1c2030] dark:text-slate-400"
          >
            {{ platformDisplayLabel(group.platform) }}
          </span>
        </div>

        <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
          <article
            v-for="card in group.cards"
            :key="card.key"
            class="oxapay-model-card rounded-2xl border border-[#e6eaf2] bg-white p-4 shadow-[0_1px_2px_rgba(15,23,42,0.03)] transition hover:border-slate-300/90 dark:border-white/[0.08] dark:bg-[#151823] dark:hover:border-white/[0.14]"
          >
            <!-- 模型标题 + 整体可用率 -->
            <div class="flex items-center justify-between gap-3">
              <div class="flex min-w-0 items-center gap-2">
                <span :class="providerColorClass(card.row.platform)" class="shrink-0">
                  <ProviderIcon :provider="card.row.platform" :size="17" />
                </span>
                <h3 class="truncate text-sm font-semibold text-slate-900 dark:text-slate-100">
                  {{ modelDisplayName(card.row.model) }}
                </h3>
              </div>
              <span
                class="shrink-0 text-xs font-semibold tabular-nums"
                :class="uptimeTextClass(card)"
              >
                {{ card.hasTraffic ? formatUptime(1 - card.row.metrics.error_rate) : t('channelMonitorV2.statusPage.states.healthy') }}
              </span>
            </div>

            <!-- 高密度竖条矩阵：72 根（24h/3d）或 84 根（1w） -->
            <div class="mt-3 flex h-6 items-stretch gap-[2px]">
              <span
                v-for="slot in card.slots"
                :key="slot.startMs"
                class="status-bar flex-1 rounded-[2px] transition-transform duration-150 hover:scale-y-110"
                :class="slot.barClass"
                tabindex="0"
                role="img"
                :aria-label="slotAriaLabel(card, slot)"
                @mouseenter="openTooltip($event, card, slot)"
                @mousemove="moveTooltip($event)"
                @mouseleave="closeTooltip"
                @focus="openTooltip($event, card, slot)"
                @blur="closeTooltip"
              />
            </div>

            <!-- 时间轴刻度 -->
            <div class="mt-1.5 flex items-center justify-between text-[10.5px] text-slate-400 dark:text-slate-500">
              <span>{{ axisStartLabel }}</span>
              <span>{{ t('channelMonitorV2.statusPage.axisEnd') }}</span>
            </div>

            <!-- 底部单行核心指标 -->
            <div class="mt-3 flex flex-wrap items-center gap-x-5 gap-y-1 border-t border-slate-100 pt-2.5 text-xs dark:border-white/[0.06]">
              <template v-if="card.isImage">
                <div class="inline-flex items-baseline gap-1.5">
                  <span class="text-slate-400 dark:text-slate-500">
                    {{ t('channelMonitorV2.statusPage.metrics.avgImageSpeed') }}
                  </span>
                  <span class="font-medium tabular-nums text-slate-700 dark:text-slate-200">
                    {{ formatDurationSeconds(card.row.metrics.duration?.avg_ms ?? card.row.metrics.duration?.p50_ms) }}
                  </span>
                </div>
              </template>
              <template v-else>
                <div class="inline-flex items-baseline gap-1.5">
                  <span class="text-slate-400 dark:text-slate-500">
                    {{ t('channelMonitorV2.statusPage.metrics.ttftP90') }}
                  </span>
                  <span class="font-medium tabular-nums text-slate-700 dark:text-slate-200">
                    {{ formatLatencySeconds(card.row.metrics.ttft) }}
                  </span>
                </div>
                <div class="inline-flex items-baseline gap-1.5">
                  <span class="text-slate-400 dark:text-slate-500">
                    {{ t('channelMonitorV2.statusPage.metrics.avgThroughput') }}
                  </span>
                  <span class="font-medium tabular-nums text-slate-700 dark:text-slate-200">
                    {{ formatOutputTps(card.row.metrics.output_tps) }}
                  </span>
                </div>
                <div class="inline-flex items-baseline gap-1.5">
                  <span class="text-slate-400 dark:text-slate-500">
                    {{ t('channelMonitorV2.statusPage.metrics.cacheRate') }}
                  </span>
                  <span class="font-medium tabular-nums text-slate-700 dark:text-slate-200">
                    {{ card.hasTraffic ? formatCachePercent(card.row.metrics.cache_rate) : '-' }}
                  </span>
                </div>
              </template>
            </div>
          </article>
        </div>
      </section>
    </div>

    <!-- 丝滑 Hover 浮层（含防溢出定位） -->
    <Teleport to="body">
      <div
        v-if="tooltip.visible"
        class="krill-bar-tooltip"
        :style="{ left: `${tooltip.x}px`, top: `${tooltip.y}px` }"
        role="tooltip"
      >
        <div class="flex items-center justify-between gap-3 border-b border-white/10 pb-1.5">
          <span class="font-medium tabular-nums text-slate-200">{{ tooltip.timeRange }}</span>
          <span
            class="inline-flex items-center gap-1 font-medium"
            :class="tooltip.stateTextClass"
          >
            <i class="h-1.5 w-1.5 rounded-full bg-current" />
            {{ tooltip.stateLabel }}
          </span>
        </div>
        <div class="mt-1.5 space-y-1 text-[11.5px] text-slate-300">
          <div v-for="(line, idx) in tooltip.lines" :key="idx" class="tabular-nums">
            {{ line }}
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import ProviderIcon from '@/components/user/monitor/ProviderIcon.vue'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import * as api from '@/api/channelMonitorV2'
import type {
  LatencyMetric,
  MonitorMatrixBucket,
  MonitorMatrixResponse,
  MonitorMatrixRow,
  MonitorRange,
  MonitorSnapshot,
} from '@/api/channelMonitorV2'

type StatusRange = '1d' | '3d' | '1w'
type BarClass = 'bar-healthy' | 'bar-quiet' | 'bar-warning' | 'bar-critical'

interface AlignedSlot {
  startMs: number
  endMs: number
  bucket: MonitorMatrixBucket | null
  barClass: BarClass
  stateKind: 'healthy' | 'quiet' | 'warning' | 'critical'
}

interface ModelCardItem {
  key: string
  row: MonitorMatrixRow
  isImage: boolean
  hasTraffic: boolean
  slots: AlignedSlot[]
}

interface GroupSection {
  groupId: number
  groupName: string
  platform: string
  state: 'healthy' | 'warning' | 'critical'
  cards: ModelCardItem[]
}

const IMAGE_MODEL_RE = /(^|[-_])image($|[-_])|dall-e|imagen|flux|midjourney/i

const RANGE_META: Record<StatusRange, { bucketSeconds: number; maxBars: number }> = {
  '1d': { bucketSeconds: 1200, maxBars: 72 },
  '3d': { bucketSeconds: 3600, maxBars: 72 },
  '1w': { bucketSeconds: 7200, maxBars: 84 },
}

const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()
const appStore = useAppStore()
const { t, locale } = useI18n()

const isAdmin = computed(() => authStore.isAdmin)
const selectedRange = ref<StatusRange>(parseRange(route.query.range))
const selectedGroupId = ref<number | null>(parseGroupQuery(route.query.group))

const snapshot = ref<MonitorSnapshot | null>(null)
const matrix = ref<MonitorMatrixResponse | null>(null)
const loading = ref(false)
const refreshing = ref(false)

let abortController: AbortController | null = null
let reqSeq = 0
let refreshTimer: number | null = null

const tooltip = reactive({
  visible: false,
  x: 0,
  y: 0,
  timeRange: '',
  stateLabel: '',
  stateTextClass: 'text-emerald-400',
  lines: [] as string[],
})

const rangeOptions = computed(() => [
  { value: '1d' as StatusRange, label: t('channelMonitorV2.ranges.1d') },
  { value: '3d' as StatusRange, label: t('channelMonitorV2.ranges.3d') },
  { value: '1w' as StatusRange, label: t('channelMonitorV2.ranges.1w') },
])

const axisStartLabel = computed(() => t(`channelMonitorV2.statusPage.axisStart.${selectedRange.value}`))

const bootstrapActive = computed(() => Boolean(snapshot.value?.coverage?.bootstrap?.active))
const bootstrapPercent = computed(() => {
  const raw = snapshot.value?.coverage?.bootstrap?.progress_percent
  if (typeof raw !== 'number' || Number.isNaN(raw)) return 0
  return Math.min(100, Math.max(0, Math.round(raw)))
})

const thresholds = computed(() => ({
  warningErrorRate: snapshot.value?.config?.health_thresholds?.warning_error_rate ?? 0.05,
  criticalErrorRate: snapshot.value?.config?.health_thresholds?.critical_error_rate ?? 0.2,
}))

const slotWindowBounds = computed(() => {
  const meta = RANGE_META[selectedRange.value]
  const cov = matrix.value?.coverage ?? snapshot.value?.coverage
  const bucketSeconds = cov?.bucket_seconds && cov.bucket_seconds > 0 ? cov.bucket_seconds : meta.bucketSeconds
  const stepMs = bucketSeconds * 1000
  const parsedEnd = cov?.requested_end ? Date.parse(cov.requested_end) : Number.NaN
  const nowAligned = Math.ceil(Date.now() / stepMs) * stepMs
  const endMs = Number.isFinite(parsedEnd) ? Math.floor(parsedEnd / stepMs) * stepMs : nowAligned
  const startMs = endMs - meta.maxBars * stepMs
  return { startMs, endMs, stepMs, maxBars: meta.maxBars }
})

const groupSections = computed<GroupSection[]>(() => {
  const items = (matrix.value?.items || []).filter(row => row.group_id != null && Number(row.group_id) > 0)
  const byGroup = new Map<number, { groupName: string; platform: string; rows: MonitorMatrixRow[] }>()

  for (const row of items) {
    const gid = Number(row.group_id)
    let bucket = byGroup.get(gid)
    if (!bucket) {
      bucket = {
        groupName: row.group_name || `#${gid}`,
        platform: row.platform,
        rows: [],
      }
      byGroup.set(gid, bucket)
    }
    bucket.rows.push(row)
  }

  const sections: GroupSection[] = []
  const { startMs, stepMs, maxBars } = slotWindowBounds.value
  const warnThreshold = thresholds.value.warningErrorRate
  const critThreshold = thresholds.value.criticalErrorRate

  for (const [groupId, group] of byGroup.entries()) {
    const hasNamedModel = group.rows.some(r => r.model && r.model !== '__other__')
    // 严格遵守管理员勾选的具名模型清单：有具名模型时自动隐去兜底的 __other__ 行
    const filteredRows = hasNamedModel ? group.rows.filter(r => r.model !== '__other__') : group.rows

    const cards: ModelCardItem[] = filteredRows.map((row) => {
      const bucketMap = new Map<number, MonitorMatrixBucket>()
      for (const b of row.buckets || []) {
        const ms = Date.parse(b.bucket_start)
        if (!Number.isFinite(ms)) continue
        const aligned = Math.floor(ms / stepMs) * stepMs
        bucketMap.set(aligned, b)
      }

      const slots: AlignedSlot[] = []
      for (let i = 0; i < maxBars; i++) {
        const slotStart = startMs + i * stepMs
        const b = bucketMap.get(slotStart) ?? null
        let barClass: BarClass = 'bar-quiet'
        let stateKind: AlignedSlot['stateKind'] = 'quiet'
        if (b) {
          const errRate = b.metrics.error_rate ?? 0
          if (errRate >= critThreshold) {
            barClass = 'bar-critical'
            stateKind = 'critical'
          } else if (errRate >= warnThreshold) {
            barClass = 'bar-warning'
            stateKind = 'warning'
          } else {
            barClass = 'bar-healthy'
            stateKind = 'healthy'
          }
        }
        slots.push({
          startMs: slotStart,
          endMs: slotStart + stepMs,
          bucket: b,
          barClass,
          stateKind,
        })
      }

      const hasTraffic = slots.some(s => s.bucket !== null)
      return {
        key: `${groupId}:${row.platform}:${row.model || ''}`,
        row,
        isImage: IMAGE_MODEL_RE.test(row.model || ''),
        hasTraffic,
        slots,
      }
    })

    if (cards.length === 0) continue

    // 组级状态判定：最近 3 个窗口有异常/波动，或整组汇总错误率超阈值
    let groupState: GroupSection['state'] = 'healthy'
    for (const card of cards) {
      const tail = card.slots.slice(-3)
      if (tail.some(s => s.stateKind === 'critical') || (card.hasTraffic && card.row.metrics.error_rate >= critThreshold)) {
        groupState = 'critical'
        break
      }
      if (tail.some(s => s.stateKind === 'warning') || (card.hasTraffic && card.row.metrics.error_rate >= warnThreshold)) {
        groupState = 'warning'
      }
    }

    sections.push({
      groupId,
      groupName: group.groupName,
      platform: group.platform,
      state: groupState,
      cards,
    })
  }

  return sections
})

const groupFilterOptions = computed(() =>
  groupSections.value.map(g => ({ id: g.groupId, name: g.groupName })),
)

const visibleGroupSections = computed(() => {
  if (selectedGroupId.value === null) return groupSections.value
  const matched = groupSections.value.filter(g => g.groupId === selectedGroupId.value)
  return matched.length ? matched : groupSections.value
})

const overallDegraded = computed(() =>
  groupSections.value.some(g => g.state === 'warning' || g.state === 'critical'),
)

function parseRange(raw: unknown): StatusRange {
  const val = String(raw || '')
  return val === '3d' || val === '1w' || val === '1d' ? val : '1d'
}

function parseGroupQuery(raw: unknown): number | null {
  const n = Number(raw)
  return Number.isInteger(n) && n > 0 ? n : null
}

function syncQuery() {
  void router.replace({
    query: {
      range: selectedRange.value,
      group: selectedGroupId.value ? String(selectedGroupId.value) : undefined,
    },
  })
}

async function reload(silent = true) {
  abortController?.abort()
  const ctrl = new AbortController()
  abortController = ctrl
  const seq = ++reqSeq
  refreshing.value = true
  if (!silent) loading.value = true

  const filter = {
    range: selectedRange.value as MonitorRange,
    platforms: [],
    groupIds: [],
    models: [],
  }

  try {
    const [nextSnapshot, nextMatrix] = await Promise.all([
      api.getSnapshot(filter, isAdmin.value, ctrl.signal),
      api.getMatrix(filter, 'platform_group_model', isAdmin.value, ctrl.signal),
    ])
    if (seq !== reqSeq) return
    snapshot.value = nextSnapshot
    matrix.value = nextMatrix
    scheduleRefresh()
  } catch (error) {
    const err = error as { name?: string; code?: string }
    if (err?.name === 'AbortError' || err?.name === 'CanceledError' || err?.code === 'ERR_CANCELED') {
      return
    }
    appStore.showError(extractApiErrorMessage(error, t('channelMonitorV2.loadFailed')))
  } finally {
    if (seq === reqSeq) {
      loading.value = false
      refreshing.value = false
    }
  }
}

function scheduleRefresh() {
  if (refreshTimer !== null) {
    window.clearInterval(refreshTimer)
    refreshTimer = null
  }
  const seconds = bootstrapActive.value
    ? 15
    : Math.max(60, snapshot.value?.config?.refresh_interval_seconds || 60)
  refreshTimer = window.setInterval(() => {
    if (document.hidden || loading.value || refreshing.value) return
    void reload(true)
  }, seconds * 1000)
}

function modelDisplayName(model?: string): string {
  if (!model) return t('channelMonitorV2.otherModels')
  return model === '__other__' ? t('channelMonitorV2.otherModels') : model
}

function platformDisplayLabel(platform: string): string {
  const map: Record<string, string> = {
    openai: 'OpenAI',
    anthropic: 'Anthropic',
    gemini: 'Gemini',
    grok: 'Grok',
    deepseek: 'DeepSeek',
    kimi: 'Kimi',
    zhipu: 'GLM',
    minimax: 'MiniMax',
    antigravity: 'Antigravity',
    kiro: 'Kiro',
  }
  return map[platform.toLowerCase()] || platform
}

function providerColorClass(platform: string): string {
  switch (platform.toLowerCase()) {
    case 'openai':
      return 'text-[#10a37f] dark:text-[#34d399]'
    case 'anthropic':
    case 'kiro':
      return 'text-[#d97757] dark:text-[#fb923c]'
    case 'gemini':
      return 'text-[#2563eb] dark:text-[#60a5fa]'
    case 'grok':
      return 'text-slate-900 dark:text-slate-100'
    case 'deepseek':
      return 'text-[#3b82f6] dark:text-[#60a5fa]'
    case 'kimi':
      return 'text-indigo-600 dark:text-indigo-400'
    case 'zhipu':
      return 'text-cyan-600 dark:text-cyan-400'
    case 'minimax':
      return 'text-rose-500 dark:text-rose-400'
    default:
      return 'text-slate-700 dark:text-slate-200'
  }
}

function uptimeTextClass(card: ModelCardItem): string {
  if (!card.hasTraffic) return 'text-emerald-600 dark:text-emerald-400'
  const errRate = card.row.metrics.error_rate ?? 0
  if (errRate >= thresholds.value.criticalErrorRate) return 'text-red-500 dark:text-red-400'
  if (errRate >= thresholds.value.warningErrorRate) return 'text-amber-500 dark:text-amber-400'
  return 'text-emerald-600 dark:text-emerald-400'
}

function formatUptime(ratio: number): string {
  const pct = Math.max(0, Math.min(100, (ratio || 0) * 100))
  return `${pct.toFixed(pct >= 99.95 || pct === 0 ? 1 : 2).replace(/\.00$/, '.0')}%`
}

function formatSecondsFromMs(ms: number | null | undefined): string {
  if (ms == null || !Number.isFinite(ms) || ms <= 0) return '-'
  const sec = ms / 1000
  return sec >= 10 ? `${sec.toFixed(1)}s` : `${sec.toFixed(2)}s`
}

function formatLatencySeconds(latency?: LatencyMetric | null): string {
  if (!latency) return '-'
  return formatSecondsFromMs(latency.p90_ms ?? latency.p50_ms ?? latency.avg_ms)
}

function formatDurationSeconds(ms: number | null | undefined): string {
  return formatSecondsFromMs(ms)
}

function formatOutputTps(tps: number | null | undefined): string {
  if (tps == null || !Number.isFinite(tps) || tps <= 0) return '-'
  return `${tps.toFixed(1)} tok/s`
}

function formatCachePercent(rate: number | null | undefined): string {
  if (rate == null || !Number.isFinite(rate)) return '-'
  return `${Math.max(0, Math.min(100, rate * 100)).toFixed(1)}%`
}

function formatUpdatedTime(iso: string): string {
  return new Intl.DateTimeFormat(locale.value || undefined, {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  }).format(new Date(iso))
}

function formatSlotRange(startMs: number, endMs: number): string {
  const fmtDate = (ms: number) =>
    new Intl.DateTimeFormat(locale.value || undefined, {
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      hour12: false,
    }).format(new Date(ms))
  const fmtTime = (ms: number) =>
    new Intl.DateTimeFormat(locale.value || undefined, {
      hour: '2-digit',
      minute: '2-digit',
      hour12: false,
    }).format(new Date(ms))
  return `${fmtDate(startMs)} – ${fmtTime(endMs)}`
}

function slotAriaLabel(card: ModelCardItem, slot: AlignedSlot): string {
  const modelName = modelDisplayName(card.row.model)
  const range = formatSlotRange(slot.startMs, slot.endMs)
  const label = t(`channelMonitorV2.statusPage.states.${slot.stateKind}`)
  if (!slot.bucket) return `${modelName} · ${range} · ${label}`
  return `${modelName} · ${range} · ${label} · ${t('channelMonitorV2.statusPage.metrics.availability')} ${formatUptime(1 - slot.bucket.metrics.error_rate)}`
}

function positionTooltip(event: Event) {
  const vw = window.innerWidth
  const vh = window.innerHeight
  const boxW = 240
  const boxH = 140
  let x = 0
  let y = 0
  if (event instanceof MouseEvent) {
    x = event.clientX + 12
    y = event.clientY + 14
  } else if (event.currentTarget instanceof HTMLElement) {
    const rect = event.currentTarget.getBoundingClientRect()
    x = rect.left
    y = rect.bottom + 8
  }
  if (x + boxW > vw - 12) x = Math.max(12, vw - boxW - 12)
  if (y + boxH > vh - 12) y = Math.max(12, y - boxH - 22)
  tooltip.x = x
  tooltip.y = y
}

function openTooltip(event: Event, card: ModelCardItem, slot: AlignedSlot) {
  tooltip.timeRange = formatSlotRange(slot.startMs, slot.endMs)
  tooltip.stateLabel = t(`channelMonitorV2.statusPage.states.${slot.stateKind}`)
  tooltip.stateTextClass =
    slot.stateKind === 'critical'
      ? 'text-red-400'
      : slot.stateKind === 'warning'
        ? 'text-amber-400'
        : slot.stateKind === 'quiet'
          ? 'text-emerald-300'
          : 'text-emerald-400'

  if (!slot.bucket) {
    tooltip.lines = [t('channelMonitorV2.statusPage.tooltip.noCalls')]
  } else {
    const m = slot.bucket.metrics
    const lines = [
      t('channelMonitorV2.statusPage.tooltip.availability', {
        value: formatUptime(1 - m.error_rate),
      }),
    ]
    if (card.isImage) {
      lines.push(
        t('channelMonitorV2.statusPage.tooltip.avgImageSpeed', {
          value: formatDurationSeconds(m.duration?.avg_ms ?? m.duration?.p50_ms),
        }),
      )
    } else {
      lines.push(
        t('channelMonitorV2.statusPage.tooltip.ttftP90', {
          value: formatLatencySeconds(m.ttft),
        }),
        t('channelMonitorV2.statusPage.tooltip.avgThroughput', {
          value: formatOutputTps(m.output_tps),
        }),
        t('channelMonitorV2.statusPage.tooltip.cacheRate', {
          value: formatCachePercent(m.cache_rate),
        }),
      )
    }
    tooltip.lines = lines
  }
  positionTooltip(event)
  tooltip.visible = true
}

function moveTooltip(event: MouseEvent) {
  if (!tooltip.visible) return
  positionTooltip(event)
}

function closeTooltip() {
  tooltip.visible = false
}

watch(selectedRange, () => {
  syncQuery()
  void reload(false)
})

watch(selectedGroupId, () => {
  syncQuery()
})

onMounted(() => {
  void reload(false)
})

onBeforeUnmount(() => {
  abortController?.abort()
  if (refreshTimer !== null) window.clearInterval(refreshTimer)
})
</script>

<style scoped>
.bar-healthy {
  background-color: #22c55e;
}

.bar-quiet {
  background-color: #bbf7d0;
}

.dark .bar-quiet {
  background-color: rgba(34, 197, 94, 0.24);
}

.bar-warning {
  background-color: #f59e0b;
}

.bar-critical {
  background-color: #ef4444;
}

.legend-dot {
  display: inline-block;
  width: 8px;
  height: 8px;
  border-radius: 2px;
  flex: none;
}

.krill-bar-tooltip {
  position: fixed;
  z-index: 9999;
  min-width: 210px;
  max-width: 260px;
  padding: 9px 11px;
  border-radius: 10px;
  border: 1px solid rgba(255, 255, 255, 0.1);
  background: rgba(15, 23, 42, 0.94);
  color: #f8fafc;
  font-size: 12px;
  line-height: 1.45;
  box-shadow: 0 10px 26px rgba(2, 6, 23, 0.32);
  backdrop-filter: blur(8px);
  pointer-events: none;
}
</style>
