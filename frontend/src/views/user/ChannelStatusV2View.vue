<template>
  <div class="oxa-status-page mx-auto max-w-[1380px] space-y-6 pb-10">
    <!-- OxaPay 极简无框单行控制栏（与全局 Topbar 标题自然融合，无多余白色大横幅） -->
    <div class="flex flex-wrap items-center justify-between gap-3 pt-1">
      <!-- 左侧：平台分类分段切换（带各平台官方彩色品牌 Logo） -->
      <div
        v-if="platformTabs.length > 0"
        role="tablist"
        aria-label="平台分类筛选"
        class="inline-flex flex-wrap items-center gap-0.5 rounded-xl border border-[var(--oxa-border-ctrl)] bg-white p-1 text-xs dark:border-[#2c2f44] dark:bg-[#161826]"
      >
        <button
          type="button"
          role="tab"
          :aria-selected="selectedPlatform === null"
          class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 transition-all"
          :class="
            selectedPlatform === null
              ? 'bg-[var(--oxa-well)] font-semibold text-[#121537] shadow-[inset_0_0_0_1px_var(--oxa-well-border)] dark:bg-[#272b3f] dark:text-white dark:shadow-sm'
              : 'font-medium text-[color:var(--oxa-caption)] hover:text-[#121537] dark:text-[#9096b0] dark:hover:text-white'
          "
          @click="selectPlatform(null)"
        >
          全部
        </button>
        <button
          v-for="tab in platformTabs"
          :key="tab.platform"
          type="button"
          role="tab"
          :aria-selected="selectedPlatform === tab.platform"
          class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 transition-all"
          :class="
            selectedPlatform === tab.platform
              ? 'bg-[var(--oxa-well)] font-semibold text-[#121537] shadow-[inset_0_0_0_1px_var(--oxa-well-border)] dark:bg-[#272b3f] dark:text-white dark:shadow-sm'
              : 'font-medium text-[color:var(--oxa-caption)] hover:text-[#121537] dark:text-[#9096b0] dark:hover:text-white'
          "
          @click="selectPlatform(tab.platform)"
        >
          <ProviderIcon :provider="tab.platform" colored :size="15" class="shrink-0" />
          <span>{{ tab.label }}</span>
        </button>
      </div>
      <div v-else />

      <!-- 右侧：时间范围分段器 + 运行状态轻胶囊 + 刷新按钮（严格对齐 OxaPay 工具栏规范） -->
      <div class="flex flex-wrap items-center gap-2.5">
        <div
          role="tablist"
          :aria-label="t('channelMonitorV2.timeRange')"
          class="inline-flex items-center rounded-xl border border-[var(--oxa-border-ctrl)] bg-white p-1 text-xs dark:border-[#2c2f44] dark:bg-[#161826]"
        >
          <button
            v-for="rangeOption in RANGE_OPTIONS"
            :key="rangeOption"
            type="button"
            role="tab"
            :aria-selected="selectedRange === rangeOption"
            class="rounded-lg px-3 py-1.5 transition-all"
            :class="
              selectedRange === rangeOption
                ? 'bg-[var(--oxa-well)] font-semibold text-[#121537] shadow-[inset_0_0_0_1px_var(--oxa-well-border)] dark:bg-[#272b3f] dark:text-white dark:shadow-sm'
                : 'font-medium text-[color:var(--oxa-caption)] hover:text-[#121537] dark:text-[#9096b0] dark:hover:text-white'
            "
            @click="selectRange(rangeOption)"
          >
            {{ t(`channelMonitorV2.ranges.${rangeOption}`) }}
          </button>
        </div>

        <span
          class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium"
          :class="overallStatusBadgeClass"
        >
          <span class="h-1.5 w-1.5 rounded-full" :class="overallStatusDotClass" />
          {{
            hasAnyDegraded
              ? t('channelMonitorV2.statusPage.partialDegraded')
              : t('channelMonitorV2.statusPage.allOperational')
          }}
        </span>

        <button
          type="button"
          class="inline-flex h-8 w-8 items-center justify-center rounded-lg text-gray-500 transition-colors hover:bg-gray-100 hover:text-gray-800 disabled:opacity-50 dark:text-[#9096b0] dark:hover:bg-[#23273b] dark:hover:text-white"
          :aria-label="t('channelMonitorV2.statusPage.refreshAria')"
          :title="updatedAtLabel ? t('channelMonitorV2.updatedTo', { time: updatedAtLabel }) : t('channelMonitorV2.statusPage.refreshAria')"
          :disabled="loading"
          @click="refreshAll"
        >
          <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
        </button>
      </div>
    </div>

    <!-- 初次加载骨架 -->
    <div v-if="loading && platformBlocks.length === 0" class="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <div
        v-for="i in 4"
        :key="i"
        class="h-[138px] animate-pulse rounded-[14px] bg-white p-4 shadow-[var(--oxa-shadow-card)] dark:border dark:border-[#2c2f44] dark:bg-[#1e2030] dark:shadow-none"
      />
    </div>

    <!-- 空状态 -->
    <EmptyState
      v-else-if="!loading && platformBlocks.length === 0"
      :title="t('channelMonitorV2.statusPage.emptyTitle')"
      :description="t('channelMonitorV2.statusPage.emptyDescription')"
    />

    <!-- 按平台大区块归类 -> 自定义顺序渠道分组 -> 2列 Krill × OxaPay 模型卡片 -->
    <div v-else class="space-y-8">
      <section
        v-for="block in platformBlocks"
        :key="block.platform"
        class="oxa-platform-block space-y-5"
      >
        <!-- 平台大区块头（带彩色官方品牌 Logo） -->
        <div
          class="flex items-center justify-between border-b border-[var(--oxa-border-head)] pb-2.5 dark:border-[#2a2d42]"
        >
          <div class="flex items-center gap-2.5">
            <span
              class="inline-flex h-7 w-7 items-center justify-center rounded-lg border border-[var(--oxa-border)] bg-white shadow-[0_1px_2px_rgba(18,21,55,0.04)] dark:border-[#30344c] dark:bg-[#23263a]"
            >
              <ProviderIcon :provider="block.platform" colored :size="16" />
            </span>
            <h2 class="text-[15px] font-semibold tracking-[-0.01em] text-[#171923] dark:text-[#f2f4fb]">
              {{ block.label }}
            </h2>
            <span class="text-[12px] text-[color:var(--oxa-caption)] dark:text-[#767c96]">
              {{ block.groups.length }} 个渠道
            </span>
          </div>
        </div>

        <!-- 平台内各个渠道分组（按管理员配置顺序从上到下展示，不再挂灰扑扑的平台小方框） -->
        <div class="space-y-5">
          <div v-for="section in block.groups" :key="section.sectionKey" class="space-y-2.5">
            <!-- 纯净分组标题行 -->
            <div class="flex items-center gap-2 px-0.5">
              <span class="h-2 w-2 rounded-full" :class="sectionDotClass(section)" />
              <h3 class="text-[13.5px] font-semibold text-[#232738] dark:text-[#e6e9f4]">
                {{ section.title }}
              </h3>
            </div>

            <!-- 2 列模型监控卡片网格 -->
            <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
              <article
                v-for="card in section.cards"
                :key="card.cardKey"
                class="krill-status-card rounded-[14px] bg-white p-4 transition-shadow duration-150"
              >
                <!-- 卡片顶栏：左侧彩色官方平台 Logo + 模型名，右侧等权平分可用率百分比 -->
                <div class="mb-3 flex items-center justify-between gap-3">
                  <div class="flex min-w-0 items-center gap-2">
                    <ProviderIcon :provider="card.platform" colored :size="18" class="shrink-0" />
                    <span class="truncate font-mono text-[13.5px] font-semibold text-[#171923] dark:text-[#f2f4fb]">
                      {{ card.modelLabel }}
                    </span>
                  </div>
                  <span
                    class="shrink-0 font-mono text-[13px] font-semibold tabular-nums"
                    :class="uptimeTextClass(card.uptimeState)"
                  >
                    {{ card.uptimeText }}
                  </span>
                </div>

                <!-- Krill 风格饱满绿色状态块阵（1d=48格, 3d=48格, 1w=56格；无调用默认全绿，无悬停弹窗） -->
                <div
                  class="krill-bars-grid"
                  :style="{ '--bar-count': card.slots.length }"
                  role="img"
                  :aria-label="`${card.modelLabel} ${card.uptimeText}`"
                >
                  <span
                    v-for="slot in card.slots"
                    :key="slot.index"
                    class="krill-bar"
                    :class="slot.barClass"
                  />
                </div>

                <!-- 左右时间边界 -->
                <div
                  class="mt-1.5 flex items-center justify-between text-[11px] text-[color:var(--oxa-caption)] dark:text-[#6f7590]"
                >
                  <span>{{ t(`channelMonitorV2.statusPage.axisStart.${selectedRange}`) }}</span>
                  <span>{{ t('channelMonitorV2.statusPage.axisEnd') }}</span>
                </div>

                <!-- 底部核心指标行（直接沿用最后一条健康记录） -->
                <div
                  v-if="card.isImage"
                  class="mt-3 flex flex-wrap items-center gap-x-5 gap-y-1 border-t border-[var(--oxa-border)] pt-2.5 text-[12px] dark:border-[#292c40]"
                >
                  <div class="flex items-center gap-1.5">
                    <span class="text-[color:var(--oxa-caption)] dark:text-[#7f859f]">
                      {{ t('channelMonitorV2.statusPage.metrics.avgImageSpeed') }}
                    </span>
                    <span class="font-mono font-medium tabular-nums text-[#202433] dark:text-[#e5e8f2]">
                      {{ card.metricsText.imageSpeed }}
                    </span>
                  </div>
                  <div class="flex items-center gap-1.5">
                    <span class="text-[color:var(--oxa-caption)] dark:text-[#7f859f]">
                      {{ t('channelMonitorV2.statusPage.metrics.availability') }}
                    </span>
                    <span class="font-mono font-medium tabular-nums text-[#202433] dark:text-[#e5e8f2]">
                      {{ card.uptimeText }}
                    </span>
                  </div>
                </div>
                <div
                  v-else
                  class="mt-3 flex flex-wrap items-center gap-x-5 gap-y-1 border-t border-[var(--oxa-border)] pt-2.5 text-[12px] dark:border-[#292c40]"
                >
                  <div class="flex items-center gap-1.5">
                    <span class="text-[color:var(--oxa-caption)] dark:text-[#7f859f]">
                      {{ t('channelMonitorV2.statusPage.metrics.ttftP90') }}
                    </span>
                    <span class="font-mono font-medium tabular-nums text-[#202433] dark:text-[#e5e8f2]">
                      {{ card.metricsText.ttft }}
                    </span>
                  </div>
                  <div class="flex items-center gap-1.5">
                    <span class="text-[color:var(--oxa-caption)] dark:text-[#7f859f]">
                      {{ t('channelMonitorV2.statusPage.metrics.avgThroughput') }}
                    </span>
                    <span class="font-mono font-medium tabular-nums text-[#202433] dark:text-[#e5e8f2]">
                      {{ card.metricsText.tps }}
                    </span>
                  </div>
                  <div class="flex items-center gap-1.5">
                    <span class="text-[color:var(--oxa-caption)] dark:text-[#7f859f]">
                      {{ t('channelMonitorV2.statusPage.metrics.cacheRate') }}
                    </span>
                    <span class="font-mono font-medium tabular-nums text-[#202433] dark:text-[#e5e8f2]">
                      {{ card.metricsText.cacheRate }}
                    </span>
                  </div>
                </div>
              </article>
            </div>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import ProviderIcon from '@/components/user/monitor/ProviderIcon.vue'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import * as api from '@/api/channelMonitorV2'
import type {
  MonitorHealth,
  MonitorMatrixBucket,
  MonitorMatrixResponse,
  MonitorMatrixRow,
  MonitorMetric,
  MonitorSnapshot,
} from '@/api/channelMonitorV2'

type StatusRange = '1d' | '3d' | '1w'
type BarState = 'healthy' | 'warning' | 'critical'

interface BarSlot {
  index: number
  barClass: 'bar-healthy' | 'bar-warning' | 'bar-critical'
  bucket: MonitorMatrixBucket | null
}

interface CardViewModel {
  cardKey: string
  platform: string
  groupId: number
  groupName: string
  modelLabel: string
  isImage: boolean
  uptime: number
  uptimeText: string
  uptimeState: BarState
  slots: BarSlot[]
  metricsText: {
    ttft: string
    tps: string
    cacheRate: string
    imageSpeed: string
  }
}

interface SectionViewModel {
  sectionKey: string
  groupId: number
  title: string
  platform: string
  cards: CardViewModel[]
}

interface PlatformBlockViewModel {
  platform: string
  label: string
  groups: SectionViewModel[]
}

const props = withDefaults(defineProps<{ admin?: boolean }>(), {
  admin: false,
})

const RANGE_OPTIONS: StatusRange[] = ['1d', '3d', '1w']
const RANGE_META: Record<StatusRange, { bucketSeconds: number; maxBars: number }> = {
  '1d': { bucketSeconds: 1800, maxBars: 48 },
  '3d': { bucketSeconds: 5400, maxBars: 48 },
  '1w': { bucketSeconds: 10800, maxBars: 56 },
}
const IMAGE_MODEL_TOKENS = ['gpt-image', 'dall-e', 'flux', 'midjourney', 'imagen', 'recraft', 'ideogram']
const PLATFORM_LABELS: Record<string, string> = {
  anthropic: 'Anthropic',
  openai: 'OpenAI',
  gemini: 'Gemini',
  grok: 'Grok',
  deepseek: 'DeepSeek',
  kimi: 'Kimi',
  zhipu: 'Zhipu GLM',
  minimax: 'MiniMax',
  antigravity: 'Antigravity',
  opencode_go: 'OpenCode',
  kiro: 'Kiro',
}

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const appStore = useAppStore()

const selectedRange = ref<StatusRange>(normalizeRange(route.query.range))
const selectedPlatform = ref<string | null>(normalizePlatformQuery(route.query.platform))
const loading = ref(false)
const snapshot = ref<MonitorSnapshot | null>(null)
const matrix = ref<MonitorMatrixResponse | null>(null)
const fallbackMatrix1w = ref<MonitorMatrixResponse | null>(null)

let activeAbort: AbortController | null = null

function normalizeRange(raw: unknown): StatusRange {
  const val = Array.isArray(raw) ? raw[0] : raw
  if (val === '3d' || val === '1w') return val
  return '1d'
}

function normalizePlatformQuery(raw: unknown): string | null {
  const val = Array.isArray(raw) ? raw[0] : raw
  if (typeof val !== 'string' || !val.trim()) return null
  return val.trim().toLowerCase()
}

function formatPlatformLabel(platform: string): string {
  const key = platform.trim().toLowerCase()
  return PLATFORM_LABELS[key] || platform.toUpperCase()
}

function isImageModel(model: string | undefined): boolean {
  if (!model) return false
  const lower = model.toLowerCase()
  return IMAGE_MODEL_TOKENS.some((token) => lower.includes(token))
}

function formatLatencyMs(ms: number | null | undefined): string {
  if (ms == null || !Number.isFinite(ms) || ms <= 0) return '-'
  if (ms >= 1000) return `${(ms / 1000).toFixed(2)}s`
  return `${Math.round(ms)}ms`
}

function formatTps(tps: number | null | undefined): string {
  if (tps == null || !Number.isFinite(tps) || tps <= 0) return '-'
  return `${tps.toFixed(1)} tok/s`
}

function formatPercent(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value) || value < 0) return '-'
  return `${(value * 100).toFixed(1)}%`
}

function formatUptimePercent(value: number): string {
  const clamped = Math.max(0, Math.min(1, value))
  if (clamped >= 1) return '100.0%'
  // 极接近 100% 但确有报错时不误四舍五入为 100.0%
  if (clamped > 0.9994) return '99.9%'
  return `${(clamped * 100).toFixed(1)}%`
}

function extractTtftMs(metric: MonitorMetric | undefined): number | null {
  if (!metric?.ttft) return null
  const candidate = metric.ttft.p90_ms ?? metric.ttft.p50_ms ?? metric.ttft.avg_ms
  return candidate != null && Number.isFinite(candidate) && candidate > 0 ? candidate : null
}

function extractDurationMs(metric: MonitorMetric | undefined): number | null {
  if (!metric?.duration) return null
  const candidate = metric.duration.avg_ms ?? metric.duration.p50_ms ?? metric.duration.p95_ms
  return candidate != null && Number.isFinite(candidate) && candidate > 0 ? candidate : null
}

function extractTps(metric: MonitorMetric | undefined): number | null {
  if (!metric) return null
  const tps = metric.output_tps
  return tps != null && Number.isFinite(tps) && tps > 0 ? tps : null
}

/**
 * 兼容普通用户脱敏后的请求存在性判断：
 * 后端 redactChannelMonitorV2Metric 会清零 request_count/sample_count/cache_rate_denominator，
 * 但会保留 error_rate/cache_rate/output_tps/ttft/duration 延迟分位数以及 health.overall。
 */
function hasObservedTraffic(metric: MonitorMetric | undefined, health?: MonitorHealth): boolean {
  if (!metric) return false
  if ((metric.request_count ?? 0) > 0) return true
  if ((metric.error_rate ?? 0) > 0) return true
  if ((metric.cache_rate ?? 0) > 0) return true
  if (extractTtftMs(metric) !== null) return true
  if (extractTps(metric) !== null) return true
  if (extractDurationMs(metric) !== null) return true
  if (health && health.overall !== 'unknown') return true
  return false
}

function extractCacheRate(metric: MonitorMetric | undefined, strictPositive = false): number | null {
  if (!metric || !Number.isFinite(metric.cache_rate) || metric.cache_rate < 0) return null
  if (metric.cache_rate > 0) return metric.cache_rate
  // 严格模式跳过 cache_rate === 0 的样本（优先沿用更早或 1w 中真正带缓存命中的健康记录）
  if (strictPositive) return null
  // 放宽模式：有分母或已明确有健康流式首字/吞吐记录时才展示 0.0%
  if (
    metric.cache_rate_denominator > 0 ||
    extractTtftMs(metric) !== null ||
    extractTps(metric) !== null
  ) {
    return 0
  }
  return null
}

/**
 * 构建等步长连续状态格子序列：
 * - 无调用时间窗口统一归入健康（.bar-healthy，按 100% 可用计），消除浅色“静默”视觉噪音
 * - 仅真实存在调用且错误率达到阈值的窗口才显示警告/异常
 */
function buildBarSlots(
  row: MonitorMatrixRow,
  coverage: MonitorMatrixResponse['coverage'] | undefined,
  range: StatusRange,
  warnThreshold: number,
  critThreshold: number,
): BarSlot[] {
  const { bucketSeconds, maxBars } = RANGE_META[range]
  const stepMs = bucketSeconds * 1000
  const bucketMap = new Map<number, MonitorMatrixBucket>()

  for (const b of row.buckets ?? []) {
    const ms = Date.parse(b.bucket_start)
    if (Number.isFinite(ms)) {
      const snapped = Math.floor(ms / stepMs) * stepMs
      bucketMap.set(snapped, b)
    }
  }

  let endMs = coverage?.requested_end
    ? Date.parse(coverage.requested_end)
    : coverage?.data_through
      ? Date.parse(coverage.data_through)
      : Date.now()
  if (!Number.isFinite(endMs) || endMs <= 0) {
    endMs = Date.now()
  }
  // 将终点对齐到最近整格右边界，使最后一个格为当前活跃窗口
  const lastBucketMs = Math.floor((endMs - 1) / stepMs) * stepMs

  const slots: BarSlot[] = []
  for (let i = 0; i < maxBars; i++) {
    const ts = lastBucketMs - (maxBars - 1 - i) * stepMs
    const bucket = bucketMap.get(ts) ?? null
    let barClass: BarSlot['barClass'] = 'bar-healthy'
    if (bucket && hasObservedTraffic(bucket.metrics, bucket.health)) {
      const err = bucket.metrics.error_rate ?? 0
      if (err >= critThreshold) {
        barClass = 'bar-critical'
      } else if (err >= warnThreshold) {
        barClass = 'bar-warning'
      }
    }
    slots.push({ index: i, barClass, bucket })
  }
  return slots
}

/**
 * 收集行内按时间倒序排列的健康时间桶（有观测流量且错误率未达警戒线）
 */
function sortedHealthyBuckets(row: MonitorMatrixRow | undefined, warnThreshold: number): MonitorMatrixBucket[] {
  if (!row?.buckets?.length) return []
  return [...row.buckets]
    .filter((b) => hasObservedTraffic(b.metrics, b.health) && (b.metrics.error_rate ?? 0) < warnThreshold)
    .sort((a, b) => Date.parse(b.bucket_start) - Date.parse(a.bucket_start))
}

/**
 * 整个大窗口综合值优先 + 跨窗口健康兜底：
 * 按 当前所选大窗口综合汇总 -> 当前窗口最新健康桶 -> 1w大窗口综合汇总 -> 1w最新健康桶 的优先级取值，
 * 既避免单个 30m 小格请求极少造成极端毛刺，又保证空窗口平滑沿用 1w 健康综合基准。
 */
function resolveLatestHealthyMetrics(
  row: MonitorMatrixRow,
  fallbackRow: MonitorMatrixRow | undefined,
  warnThreshold: number,
) {
  const curBuckets = sortedHealthyBuckets(row, warnThreshold)
  const fbBuckets = sortedHealthyBuckets(fallbackRow, warnThreshold)

  const curAgg =
    hasObservedTraffic(row.metrics, row.health) && (row.metrics.error_rate ?? 0) < warnThreshold
      ? row.metrics
      : undefined
  const fbAgg =
    fallbackRow &&
    hasObservedTraffic(fallbackRow.metrics, fallbackRow.health) &&
    (fallbackRow.metrics.error_rate ?? 0) < warnThreshold
      ? fallbackRow.metrics
      : undefined

  const orderedMetrics: MonitorMetric[] = [
    ...(curAgg ? [curAgg] : []),
    ...curBuckets.map((b) => b.metrics),
    ...(fbAgg ? [fbAgg] : []),
    ...fbBuckets.map((b) => b.metrics),
  ]

  let ttftMs: number | null = null
  let tps: number | null = null
  let cacheRate: number | null = null
  let durationMs: number | null = null

  for (const m of orderedMetrics) {
    if (ttftMs === null) ttftMs = extractTtftMs(m)
    if (tps === null) tps = extractTps(m)
    if (cacheRate === null) cacheRate = extractCacheRate(m, true)
    if (durationMs === null) durationMs = extractDurationMs(m)
    if (ttftMs !== null && tps !== null && cacheRate !== null && durationMs !== null) break
  }

  // 若严格筛选后缓存率仍为空（例如该模型确实支持对话但命中率 0%），再放宽条件读取有分母的健康样本
  if (cacheRate === null) {
    for (const m of orderedMetrics) {
      cacheRate = extractCacheRate(m, false)
      if (cacheRate !== null) break
    }
  }

  return {
    ttftMs,
    tps,
    cacheRate,
    durationMs,
  }
}

const thresholds = computed(() => {
  const th = snapshot.value?.config?.health_thresholds
  return {
    warnError: th?.warning_error_rate ?? 0.05,
    critError: th?.critical_error_rate ?? 0.2,
  }
})

const fallbackMap1w = computed(() => {
  const map = new Map<string, MonitorMatrixRow>()
  for (const row of fallbackMatrix1w.value?.items ?? []) {
    const key = `${row.group_id ?? 0}:${row.platform}:${row.model ?? ''}`
    map.set(key, row)
  }
  return map
})

const allCards = computed<CardViewModel[]>(() => {
  const items = (matrix.value?.items ?? []).filter((row) => row.model !== '__other__')
  const cov = matrix.value?.coverage
  const { warnError, critError } = thresholds.value

  return items.map((row) => {
    const groupId = row.group_id ?? 0
    const rowKey = `${groupId}:${row.platform}:${row.model ?? ''}`
    const slots = buildBarSlots(row, cov, selectedRange.value, warnError, critError)

    // 按 N 个时间窗口等权平分计算可用率：无调用时间窗计 100% (1.0)
    const uptimeSum = slots.reduce((sum, s) => {
      if (!s.bucket || !hasObservedTraffic(s.bucket.metrics, s.bucket.health)) return sum + 1
      const err = Math.max(0, Math.min(1, s.bucket.metrics.error_rate ?? 0))
      return sum + (1 - err)
    }, 0)
    const uptime = slots.length > 0 ? uptimeSum / slots.length : 1

    let uptimeState: BarState = 'healthy'
    if (uptime < 1 - critError) {
      uptimeState = 'critical'
    } else if (uptime < 1 - warnError) {
      uptimeState = 'warning'
    }

    const fbRow = selectedRange.value === '1w' ? undefined : fallbackMap1w.value.get(rowKey)
    const resolved = resolveLatestHealthyMetrics(row, fbRow, warnError)

    return {
      cardKey: rowKey,
      platform: row.platform,
      groupId,
      groupName: row.group_name || formatPlatformLabel(row.platform),
      modelLabel: row.model || t('channelMonitorV2.otherModels'),
      isImage: isImageModel(row.model),
      uptime,
      uptimeText: formatUptimePercent(uptime),
      uptimeState,
      slots,
      metricsText: {
        ttft: formatLatencyMs(resolved.ttftMs),
        tps: formatTps(resolved.tps),
        cacheRate: formatPercent(resolved.cacheRate),
        imageSpeed: formatLatencyMs(resolved.durationMs),
      },
    }
  })
})

/** 按后端已排序顺序提取当前存在的所有平台分类标签 */
const platformTabs = computed(() => {
  const seen = new Map<string, { platform: string; label: string }>()
  for (const card of allCards.value) {
    const key = card.platform.trim().toLowerCase()
    if (!seen.has(key)) {
      seen.set(key, {
        platform: key,
        label: formatPlatformLabel(key),
      })
    }
  }
  return Array.from(seen.values())
})

/** 按平台大区块 -> 平台内渠道分组归类（严格沿用后端按管理员配置排好的先后顺序） */
const platformBlocks = computed<PlatformBlockViewModel[]>(() => {
  const filtered =
    selectedPlatform.value === null
      ? allCards.value
      : allCards.value.filter((c) => c.platform.trim().toLowerCase() === selectedPlatform.value)

  const blockMap = new Map<string, { block: PlatformBlockViewModel; groupMap: Map<string, SectionViewModel> }>()

  for (const card of filtered) {
    const platKey = card.platform.trim().toLowerCase()
    let entry = blockMap.get(platKey)
    if (!entry) {
      entry = {
        block: {
          platform: platKey,
          label: formatPlatformLabel(platKey),
          groups: [],
        },
        groupMap: new Map(),
      }
      blockMap.set(platKey, entry)
    }

    const sectionKey = `${card.groupId}:${platKey}`
    let section = entry.groupMap.get(sectionKey)
    if (!section) {
      section = {
        sectionKey,
        groupId: card.groupId,
        title: card.groupName,
        platform: platKey,
        cards: [],
      }
      entry.groupMap.set(sectionKey, section)
      entry.block.groups.push(section)
    }
    section.cards.push(card)
  }

  return Array.from(blockMap.values()).map((entry) => entry.block)
})

const hasAnyDegraded = computed(() => {
  return allCards.value.some((card) =>
    card.slots.some((slot) => slot.barClass === 'bar-warning' || slot.barClass === 'bar-critical'),
  )
})

const overallStatusBadgeClass = computed(() =>
  hasAnyDegraded.value
    ? 'bg-amber-50 text-amber-700 ring-1 ring-inset ring-amber-200 dark:bg-amber-500/10 dark:text-amber-300 dark:ring-amber-500/20'
    : 'bg-emerald-50 text-emerald-700 ring-1 ring-inset ring-emerald-200 dark:bg-emerald-500/10 dark:text-emerald-300 dark:ring-emerald-500/20',
)

const overallStatusDotClass = computed(() =>
  hasAnyDegraded.value ? 'bg-amber-500' : 'bg-emerald-500',
)

const updatedAtLabel = computed(() => {
  const raw = matrix.value?.coverage?.data_through || matrix.value?.coverage?.computed_at
  if (!raw) return ''
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return ''
  return `${String(d.getMonth() + 1).padStart(2, '0')}/${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
})

function sectionDotClass(section: SectionViewModel): string {
  if (section.cards.some((c) => c.uptimeState === 'critical' || c.slots.some((s) => s.barClass === 'bar-critical'))) {
    return 'bg-[#ef4444]'
  }
  if (section.cards.some((c) => c.uptimeState === 'warning' || c.slots.some((s) => s.barClass === 'bar-warning'))) {
    return 'bg-[#f59e0b]'
  }
  return 'bg-[#22c55e]'
}

function uptimeTextClass(state: BarState): string {
  if (state === 'critical') return 'text-[#ef4444] dark:text-[#f87171]'
  if (state === 'warning') return 'text-[#d97706] dark:text-[#fbbf24]'
  return 'text-[#10b981] dark:text-[#34d399]'
}

function selectRange(range: StatusRange) {
  if (selectedRange.value === range) return
  selectedRange.value = range
  syncQuery()
}

function selectPlatform(platform: string | null) {
  if (selectedPlatform.value === platform) return
  selectedPlatform.value = platform
  syncQuery()
}

function syncQuery() {
  const nextQuery: Record<string, string> = { range: selectedRange.value }
  if (selectedPlatform.value !== null) {
    nextQuery.platform = selectedPlatform.value
  }
  router.replace({ query: nextQuery }).catch(() => {})
}

function needs1wFallback(items: MonitorMatrixRow[]): boolean {
  const warn = thresholds.value.warnError
  return items
    .filter((row) => row.model !== '__other__')
    .some((row) => {
      const resolved = resolveLatestHealthyMetrics(row, undefined, warn)
      if (isImageModel(row.model)) {
        return resolved.durationMs === null
      }
      return resolved.ttftMs === null || resolved.tps === null || resolved.cacheRate === null
    })
}

async function fetchData(forceRefreshFallback = false) {
  if (activeAbort) activeAbort.abort()
  const controller = new AbortController()
  activeAbort = controller
  loading.value = true

  try {
    const filter: api.MonitorFilter = {
      range: selectedRange.value,
      platforms: [],
      groupIds: [],
      models: [],
    }
    const [nextSnapshot, nextMatrix] = await Promise.all([
      api.getSnapshot(filter, props.admin, controller.signal),
      api.getMatrix(filter, 'platform_group_model', props.admin, controller.signal),
    ])
    if (controller.signal.aborted) return

    snapshot.value = nextSnapshot
    matrix.value = nextMatrix

    // 若路由中指定的 platform 已不在当前可见平台列表内，自动回退到“全部”
    if (selectedPlatform.value !== null) {
      const available = new Set(
        (nextMatrix.items ?? [])
          .filter((r) => r.model !== '__other__')
          .map((r) => r.platform.trim().toLowerCase()),
      )
      if (!available.has(selectedPlatform.value)) {
        selectedPlatform.value = null
      }
    }

    if (selectedRange.value === '1w') {
      fallbackMatrix1w.value = nextMatrix
    } else if (
      (forceRefreshFallback || !fallbackMatrix1w.value) &&
      needs1wFallback(nextMatrix.items ?? [])
    ) {
      // 当前较短窗口部分指标无记录时，静默拉取 1w 矩阵继承最近一条历史健康基准
      try {
        const fbMatrix = await api.getMatrix(
          { range: '1w', platforms: [], groupIds: [], models: [] },
          'platform_group_model',
          props.admin,
          controller.signal,
        )
        if (!controller.signal.aborted) {
          fallbackMatrix1w.value = fbMatrix
        }
      } catch {
        // 兜底查询失败时静默忽略，不影响主状态页展示
      }
    }
  } catch (err) {
    if (controller.signal.aborted) return
    appStore.showError(extractApiErrorMessage(err) || t('channelMonitorV2.loadFailed'))
  } finally {
    if (activeAbort === controller) {
      loading.value = false
    }
  }
}

function refreshAll() {
  void fetchData(true)
}

watch(selectedRange, () => {
  void fetchData(false)
})

onMounted(() => {
  void fetchData(false)
})

onBeforeUnmount(() => {
  if (activeAbort) activeAbort.abort()
})
</script>

<style scoped>
/* 协调日夜双模式与全站卡片一致的光学丝线和阴影，旧版对比模式下由全局样式接管回退 */
.krill-status-card {
  box-shadow: var(--oxa-shadow-card);
}

.dark .krill-status-card {
  background-color: var(--oxa-card);
  border-color: transparent;
  box-shadow: var(--oxa-shadow-card);
}

.krill-bars-grid {
  display: grid;
  grid-template-columns: repeat(var(--bar-count, 48), minmax(0, 1fr));
  gap: 2.5px;
  align-items: center;
}

.krill-bar {
  display: block;
  height: 22px;
  width: 100%;
  border-radius: 3px;
  transition: filter 140ms ease;
}

.krill-bar.bar-healthy {
  background-color: #22c55e;
}

.krill-bar.bar-warning {
  background-color: #f59e0b;
}

.krill-bar.bar-critical {
  background-color: #ef4444;
}
</style>
