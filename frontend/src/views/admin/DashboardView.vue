<template>
  
    <div class="space-y-6">
      <!-- Loading State -->
      <div v-if="loading && !stats" class="flex items-center justify-center py-12">
        <LoadingSpinner />
      </div>

      <template v-else-if="stats">
        <!-- 顶部工具栏：时间范围、粒度、筛选、刷新 + 紧凑快捷入口（替代原来孤零零占满整行的快捷操作长条） -->
        <div class="space-y-5">
          <div class="oxa-chart-toolbar">
            <p>{{ displayRange }}</p>
            <div class="oxa-chart-toolbar-tools">
              <button
                v-if="canUseBatchImage"
                type="button"
                class="oxa-filter-btn"
                @click="router.push('/batch-image')"
              >
                <Icon name="sparkles" size="sm" />
                {{ t('admin.dashboard.batchImage') }}
              </button>
              <button
                type="button"
                class="oxa-filter-btn"
                @click="router.push('/admin/groups')"
              >
                <Icon name="grid" size="sm" />
                {{ t('admin.dashboard.groupPricing') }}
              </button>
              <SegmentedControl
                control="radio"
                :model-value="granularity"
                :options="granularityOptions"
                :aria-label="t('admin.dashboard.granularity')"
                @update:model-value="onGranularity"
              />
              <button type="button" class="oxa-filter-btn" @click="openFilter">
                <Icon name="filter" size="sm" />
                {{ t('common.filter') }}
              </button>
              <button type="button" class="oxa-filter-btn" :disabled="chartsLoading || userTrendLoading || rankingLoading" @click="loadDashboardStats">
                {{ t('common.refresh') }}
              </button>
            </div>
          </div>
          <OxaFilterDialog :open="filterOpen" :title="t('common.filter')" @close="filterOpen = false" @reset="resetFilter" @apply="applyFilter">
            <section class="oxa-filter-section">
              <div class="oxa-filter-section-head">{{ t('admin.dashboard.timeRange') }}</div>
              <DateRangePicker quiet v-model:start-date="draftStart" v-model:end-date="draftEnd" @change="onDraftRange" />
            </section>
            <section class="oxa-filter-section">
              <div class="oxa-filter-section-head">{{ t('admin.dashboard.granularity') }}</div>
              <SegmentedControl v-model="draftGranularity" block control="radio" :options="granularityOptions" :aria-label="t('admin.dashboard.granularity')" />
            </section>
          </OxaFilterDialog>

          <!-- 第一排：4 张独立等高核心 KPI 卡（一卡一维度：请求 / 吞吐 / 消费 / 性能） -->
          <section class="oxa-admin-kpis" :aria-label="t('admin.dashboard.title')">
            <article class="card oxa-admin-kpi">
              <p class="oxa-admin-kpi-label">{{ t('admin.dashboard.todayRequests') }}</p>
              <strong class="oxa-admin-kpi-value">{{ formatNumber(stats.today_requests) }}</strong>
              <span class="oxa-admin-kpi-sub">
                <span>{{ t('common.total') }}</span>
                <span class="oxa-val-strong">{{ formatNumber(stats.total_requests) }}</span>
              </span>
            </article>
            <article class="card oxa-admin-kpi" :title="todayTokenDetailTitle">
              <p class="oxa-admin-kpi-label">{{ t('admin.dashboard.todayTokens') }}</p>
              <strong class="oxa-admin-kpi-value">{{ formatTokens(stats.today_tokens) }}</strong>
              <span class="oxa-admin-kpi-sub">
                <span>{{ t('common.total') }} <span class="oxa-val-strong">{{ formatTokens(stats.total_tokens) }}</span></span>
                <span v-if="todayCacheHitRate !== null" class="oxa-kpi-pill is-info">
                  {{ t('admin.dashboard.cacheHitRate') }} {{ todayCacheHitRate }}%
                </span>
              </span>
            </article>
            <article class="card oxa-admin-kpi" :title="todayCostDetailTitle">
              <p class="oxa-admin-kpi-label">{{ t('admin.dashboard.todayCost') }}</p>
              <strong class="oxa-admin-kpi-value is-cost">{{ formatCost(stats.today_actual_cost) }}</strong>
              <span class="oxa-admin-kpi-sub">
                <span>
                  {{ t('admin.dashboard.accountCost') }}
                  <span :class="isTodayCostInverted ? 'oxa-val-danger font-medium' : 'oxa-val-account-cost font-medium'">
                    {{ formatCost(stats.today_account_cost) }}
                  </span>
                </span>
                <span aria-hidden="true">·</span>
                <span>{{ t('common.total') }} <span class="oxa-val-strong">{{ formatCost(stats.total_actual_cost) }}</span></span>
              </span>
            </article>
            <article class="card oxa-admin-kpi">
              <p class="oxa-admin-kpi-label">{{ t('admin.dashboard.performance') }}</p>
              <strong class="oxa-admin-kpi-value">{{ formatTokens(stats.rpm) }} <span>RPM</span> / {{ formatTokens(stats.tpm) }} <span>TPM</span></strong>
              <span class="oxa-admin-kpi-sub">
                <span>{{ t('admin.dashboard.avgResponse') }}</span>
                <span class="oxa-kpi-pill" :class="latencyHealthTone">{{ formatDuration(stats.average_duration_ms) }}</span>
              </span>
            </article>
          </section>

          <!-- 轻量基础设施资产条（单行 4 格，对称状态徽章与异常可见） -->
          <section class="card oxa-admin-asset-strip">
            <div class="oxa-admin-asset-cell">
              <span class="oxa-admin-asset-label">{{ t('admin.dashboard.apiKeys') }}</span>
              <span class="oxa-admin-asset-val">
                {{ formatNumber(stats.total_api_keys) }}
                <span class="oxa-kpi-pill is-good">{{ formatNumber(stats.active_api_keys) }} {{ t('common.active') }}</span>
              </span>
            </div>
            <div class="oxa-admin-asset-cell">
              <span class="oxa-admin-asset-label">{{ t('admin.dashboard.accounts') }}</span>
              <span class="oxa-admin-asset-val">
                {{ formatNumber(stats.total_accounts) }}
                <span class="oxa-kpi-pill is-good">{{ formatNumber(stats.normal_accounts) }} {{ t('common.active') }}</span>
                <span v-if="abnormalAccountsCount > 0" class="oxa-kpi-pill is-danger">
                  {{ t('admin.dashboard.abnormalShort', { count: formatNumber(abnormalAccountsCount) }) }}
                </span>
              </span>
            </div>
            <div class="oxa-admin-asset-cell">
              <span class="oxa-admin-asset-label">{{ t('admin.dashboard.users') }}</span>
              <span class="oxa-admin-asset-val">
                {{ formatNumber(stats.total_users) }}
                <span class="oxa-kpi-pill" :class="toFiniteNumber(stats.today_new_users) > 0 ? 'is-good' : 'is-neutral'">
                  {{ t('admin.dashboard.todayNewShort', { count: formatNumber(stats.today_new_users) }) }}
                </span>
              </span>
            </div>
            <div class="oxa-admin-asset-cell">
              <span class="oxa-admin-asset-label">{{ t('admin.dashboard.activeUsers') }}</span>
              <span class="oxa-admin-asset-val">
                {{ formatNumber(stats.active_users) }}
                <span class="oxa-kpi-pill is-info">
                  {{ t('admin.dashboard.hourlyActiveShort', { count: formatNumber(stats.hourly_active_users) }) }}
                </span>
              </span>
            </div>
          </section>

          <!-- 第二排：Token 趋势与模型分布（统一 OxaPay .oxa-panel 头部与边距） -->
          <div class="oxa-admin-charts-row">
            <section class="card oxa-panel">
              <header class="oxa-panel-head">
                <div>
                  <h3>{{ t('admin.dashboard.tokenUsageTrend') }}</h3>
                  <p>{{ t('admin.dashboard.usageBoardHint') }}</p>
                </div>
              </header>
              <TokenUsageTrend bare :trend-data="trendData" :loading="chartsLoading" :error="chartsError" />
            </section>
            <ModelDistributionChart
              :model-stats="modelStats"
              :enable-ranking-view="true"
              :ranking-items="rankingItems"
              :ranking-total-actual-cost="rankingTotalActualCost"
              :ranking-total-requests="rankingTotalRequests"
              :ranking-total-tokens="rankingTotalTokens"
              :loading="chartsLoading"
              :error="chartsError"
              :ranking-loading="rankingLoading"
              :ranking-error="rankingError"
              :start-date="startDate"
              :end-date="endDate"
              @ranking-click="goToUserUsage"
            />
          </div>

          <!-- 第三排：用户使用趋势（Top 12） -->
          <section class="card oxa-panel oxa-slot-usertrend">
            <header class="oxa-panel-head">
              <div>
                <h3>{{ t('admin.dashboard.userUsageTrend') }}</h3>
              </div>
              <SegmentedControl
                control="radio"
                :model-value="userTrendMetric"
                :options="userTrendOptions"
                :aria-label="t('admin.dashboard.userUsageTrend')"
                @update:model-value="setUserTrendMetric($event as 'tokens' | 'actual_cost')"
              />
            </header>
            <div class="oxa-chart-fill">
              <div class="h-64" :aria-busy="userTrendLoading || undefined">
                <Line v-if="userTrendChartData" :data="userTrendChartData" :options="lineOptions" />
                <div v-else-if="userTrendLoading" class="flex h-full items-center justify-center">
                  <LoadingSpinner size="md" />
                </div>
                <ChartFrame v-else :caption="t(userTrendError ? 'admin.dashboard.failedToLoad' : 'admin.dashboard.noDataAvailable')" :error="userTrendError" />
              </div>
            </div>
          </section>
        </div>
      </template>
      <div v-else class="card flex flex-wrap items-center justify-between gap-3 p-4">
        <p role="alert">{{ t('admin.dashboard.failedToLoad') }}</p>
        <button type="button" class="btn btn-secondary" @click="loadDashboardStats">{{ t('common.refresh') }}</button>
      </div>
    </div>
  
</template>

<script setup lang="ts">
defineOptions({ name: 'AdminDashboardView' })
import { ref, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAppStore } from '@/stores/app'

const { t, locale } = useI18n()
import {
  OXA_CHART_FONT_FAMILY,
  oxaChartAxisColors,
  oxaChartColor,
  oxaChartLegendLabels,
  oxaChartTooltip,
} from '@/components/charts/chartTheme'
import { adminAPI } from '@/api/admin'
import type {
  DashboardStats,
  TrendDataPoint,
  ModelStat,
  UserUsageTrendPoint,
  UserSpendingRankingItem
} from '@/types'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import SegmentedControl from '@/components/common/SegmentedControl.vue'
import OxaFilterDialog from '@/components/common/OxaFilterDialog.vue'
import ModelDistributionChart from '@/components/charts/ModelDistributionChart.vue'
import TokenUsageTrend from '@/components/charts/TokenUsageTrend.vue'
import ChartFrame from '@/components/charts/ChartFrame.vue'
import { useBatchImageAccess } from '@/composables/useBatchImageAccess'
import { useIsDark } from '@/composables/useIsDark'
import { formatCompactUSD as formatCompact, resolveLatencyHealthClass } from '@/utils/format'
import { categoryTimeTicks, timeAxisTitle } from '@/utils/chartTimeAxis'

import {
  Chart as ChartJS,
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  Tooltip,
  Legend,
  Filler
} from 'chart.js'
import { Line } from 'vue-chartjs'

// Register Chart.js components
ChartJS.register(
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  Tooltip,
  Legend,
  Filler
)

const appStore = useAppStore()
const router = useRouter()
const { canUseBatchImage, refreshBatchImageAccess } = useBatchImageAccess()
const stats = ref<DashboardStats | null>(null)
const loading = ref(false)
const chartsLoading = ref(false)
const chartsError = ref(false)
const userTrendLoading = ref(false)
const userTrendError = ref(false)
const rankingLoading = ref(false)
const rankingError = ref(false)

// Chart data
const trendData = ref<TrendDataPoint[]>([])
const modelStats = ref<ModelStat[]>([])
const userTrend = ref<UserUsageTrendPoint[]>([])
const userTrendMetric = ref<'tokens' | 'actual_cost'>('tokens')
const rankingItems = ref<UserSpendingRankingItem[]>([])
const rankingTotalActualCost = ref(0)
const rankingTotalRequests = ref(0)
const rankingTotalTokens = ref(0)
let chartLoadSeq = 0
let usersTrendLoadSeq = 0
let rankingLoadSeq = 0
const rankingLimit = 12

// Helper function to format date in local timezone
const formatLocalDate = (date: Date): string => {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
}

const getLast24HoursRangeDates = (): { start: string; end: string } => {
  const end = new Date()
  const start = new Date(end.getTime() - 24 * 60 * 60 * 1000)
  return {
    start: formatLocalDate(start),
    end: formatLocalDate(end)
  }
}

// Date range
const granularity = ref<'day' | 'hour'>('hour')
const defaultRange = getLast24HoursRangeDates()
const startDate = ref(defaultRange.start)
const endDate = ref(defaultRange.end)
const filterOpen = ref(false)
const draftStart = ref(defaultRange.start)
const draftEnd = ref(defaultRange.end)
const draftGranularity = ref<'day' | 'hour'>('hour')

const displayRange = computed(() => {
  const start = new Date(`${startDate.value}T00:00:00`)
  const end = new Date(`${endDate.value}T00:00:00`)
  if (Number.isNaN(start.getTime()) || Number.isNaN(end.getTime()) || end < start) return `${startDate.value} – ${endDate.value}`

  const formatter = new Intl.DateTimeFormat(locale.value, {
    month: 'short',
    day: 'numeric',
    year: start.getFullYear() === end.getFullYear() ? undefined : 'numeric'
  })
  const from = formatter.format(start)
  return startDate.value === endDate.value ? from : `${from} – ${formatter.format(end)}`
})

const granularityOptions = computed(() => [
  { value: 'day', label: t('admin.dashboard.day') },
  { value: 'hour', label: t('admin.dashboard.hour') }
])

// Dark mode detection
const isDarkMode = useIsDark()

const userTrendLabels = computed(() => {
  const dates = new Set<string>()
  userTrend.value?.forEach((point) => dates.add(point.date))
  return Array.from(dates).sort()
})

// Chart colors（统一接入 OxaPay 图表主题）
const chartColors = computed(() => oxaChartAxisColors(isDarkMode.value))
const userTrendOptions = computed(() => [
  { value: 'tokens', label: t('admin.dashboard.tokens') },
  { value: 'actual_cost', label: t('admin.dashboard.actualSpending') },
])

// Line chart options (for user trend chart)
const lineOptions = computed(() => ({
  responsive: true,
  maintainAspectRatio: false,
  interaction: {
    intersect: false,
    mode: 'index' as const
  },
  color: chartColors.value.ink,
  plugins: {
    legend: {
      position: 'top' as const,
      labels: oxaChartLegendLabels(isDarkMode.value)
    },
    tooltip: {
      ...oxaChartTooltip(isDarkMode.value),
      itemSort: (a: any, b: any) => {
        const aValue = typeof a?.raw === 'number' ? a.raw : Number(a?.parsed?.y ?? 0)
        const bValue = typeof b?.raw === 'number' ? b.raw : Number(b?.parsed?.y ?? 0)
        return bValue - aValue
      },
      callbacks: {
        title: (items: Array<{ dataIndex?: number }>) => timeAxisTitle(items, userTrendLabels.value),
        label: (context: any) => {
          return `${context.dataset.label}: ${formatUserTrendValue(Number(context.raw))}`
        }
      }
    }
  },
  scales: {
    x: {
      border: { display: false },
      grid: { display: false },
      ticks: {
        color: chartColors.value.text,
        font: {
          family: OXA_CHART_FONT_FAMILY,
          size: 12,
          weight: 400
        },
        ...categoryTimeTicks(userTrendLabels.value)
      }
    },
    y: {
      border: { display: false, dash: [4, 4] },
      grid: {
        color: chartColors.value.grid,
        tickBorderDash: [4, 4]
      },
      ticks: {
        color: chartColors.value.text,
        font: {
          family: OXA_CHART_FONT_FAMILY,
          size: 12,
          weight: 400
        },
        callback: (value: string | number) => formatUserTrendValue(Number(value))
      }
    }
  }
}))

// User trend chart data
const userTrendChartData = computed(() => {
  if (!userTrend.value?.length) return null

  const getDisplayName = (point: UserUsageTrendPoint): string => {
    const username = point.username?.trim()
    if (username) {
      return username
    }

    const email = point.email?.trim()
    if (email) {
      return email
    }

    return t('admin.redeem.userPrefix', { id: point.user_id })
  }

  // Group by user_id to avoid merging different users with the same display name
  const userGroups = new Map<number, { name: string; data: Map<string, number> }>()
  userTrend.value.forEach((point) => {
    const key = point.user_id
    if (!userGroups.has(key)) {
      userGroups.set(key, { name: getDisplayName(point), data: new Map() })
    }
    userGroups.get(key)!.data.set(point.date, userTrendMetric.value === 'tokens' ? point.tokens : point.actual_cost)
  })

  const sortedDates = userTrendLabels.value

  const datasets = Array.from(userGroups.values()).map((group, idx) => {
    const color = oxaChartColor(idx)
    return {
      label: group.name,
      data: sortedDates.map((date) => group.data.get(date) || 0),
      borderColor: color,
      backgroundColor: `${color}18`,
      borderWidth: 2,
      pointRadius: 0,
      pointHoverRadius: 4,
      fill: false,
      tension: 0.35
    }
  })

  return {
    labels: sortedDates,
    datasets
  }
})

// Format helpers
const formatUserTrendValue = (value: number): string =>
  userTrendMetric.value === 'tokens' ? formatTokens(value) : formatCost(value)

const formatTokens = (value: number | undefined): string => {
  if (value === undefined || value === null) return '0'
  if (value >= 1_000_000_000) {
    return `${(value / 1_000_000_000).toFixed(2)}B`
  } else if (value >= 1_000_000) {
    return `${(value / 1_000_000).toFixed(2)}M`
  } else if (value >= 1_000) {
    return `${(value / 1_000).toFixed(2)}K`
  }
  return value.toLocaleString()
}

const toFiniteNumber = (value: unknown): number => {
  const numberValue = Number(value)
  return Number.isFinite(numberValue) ? numberValue : 0
}

const formatNumber = (value: number | null | undefined): string => {
  return toFiniteNumber(value).toLocaleString()
}

const formatCost = (value: number | null | undefined): string => {
  return formatCompact(toFiniteNumber(value))
}

const formatDuration = (ms: number): string => {
  if (ms >= 1000) {
    return `${(ms / 1000).toFixed(2)}s`
  }
  return `${Math.round(ms)}ms`
}

// 顶部 KPI 卡辅助计算（命中率、异常账号数、成本倒挂预警、耗时健康色）
const latencyHealthTone = computed(() => resolveLatencyHealthClass(stats.value?.average_duration_ms))

const todayCacheHitRate = computed<number | null>(() => {
  const s = stats.value
  if (!s) return null
  const input = toFiniteNumber(s.today_input_tokens)
  const cacheRead = toFiniteNumber(s.today_cache_read_tokens)
  const denom = input + cacheRead
  if (denom <= 0) return null
  return Math.round((cacheRead / denom) * 100)
})

const abnormalAccountsCount = computed<number>(() => {
  const s = stats.value
  if (!s) return 0
  return (
    toFiniteNumber(s.error_accounts) +
    toFiniteNumber(s.ratelimit_accounts) +
    toFiniteNumber(s.overload_accounts)
  )
})

const isTodayCostInverted = computed<boolean>(() => {
  const s = stats.value
  if (!s) return false
  const actual = toFiniteNumber(s.today_actual_cost)
  const account = toFiniteNumber(s.today_account_cost)
  return account > 0 && actual < account
})

const todayTokenDetailTitle = computed<string>(() => {
  const s = stats.value
  if (!s) return ''
  return `${t('admin.dashboard.input')} ${formatTokens(s.today_input_tokens)} · ${t('admin.dashboard.output')} ${formatTokens(s.today_output_tokens)} · ${t('admin.dashboard.cacheToday')} ${formatTokens(toFiniteNumber(s.today_cache_creation_tokens) + toFiniteNumber(s.today_cache_read_tokens))}`
})

const todayCostDetailTitle = computed<string>(() => {
  const s = stats.value
  if (!s) return ''
  return `${t('admin.dashboard.standard')} ${formatCost(s.today_cost)} · ${t('common.total')} ${t('admin.dashboard.accountCost')} ${formatCost(s.total_account_cost)} / ${t('admin.dashboard.standard')} ${formatCost(s.total_cost)}`
})

const goToUserUsage = (item: UserSpendingRankingItem) => {
  void router.push({
    path: '/admin/usage',
    query: {
      user_id: String(item.user_id),
      start_date: startDate.value,
      end_date: endDate.value
    }
  })
}

const onDraftRange = (range: {
  startDate: string
  endDate: string
  preset: string | null
}) => {
  const start = new Date(range.startDate)
  const end = new Date(range.endDate)
  const daysDiff = Math.ceil((end.getTime() - start.getTime()) / (1000 * 60 * 60 * 24))
  draftGranularity.value = daysDiff <= 1 ? 'hour' : 'day'
}

// Load data
const loadDashboardSnapshot = async (includeStats: boolean) => {
  const currentSeq = ++chartLoadSeq
  if (includeStats && !stats.value) {
    loading.value = true
  }
  chartsLoading.value = true
  chartsError.value = false
  try {
    const response = await adminAPI.dashboard.getSnapshotV2({
      start_date: startDate.value,
      end_date: endDate.value,
      granularity: granularity.value,
      include_stats: includeStats,
      include_trend: true,
      include_model_stats: true,
      include_group_stats: false,
      include_users_trend: false
    })
    if (currentSeq !== chartLoadSeq) return
    if (includeStats && response.stats) {
      stats.value = response.stats
    }
    trendData.value = response.trend || []
    modelStats.value = response.models || []
  } catch (error) {
    if (currentSeq !== chartLoadSeq) return
    chartsError.value = true
    appStore.showError(t('admin.dashboard.failedToLoad'))
    console.error('Error loading dashboard snapshot:', error)
  } finally {
    if (currentSeq === chartLoadSeq) {
      loading.value = false
      chartsLoading.value = false
    }
  }
}

const openFilter = () => {
  draftStart.value = startDate.value
  draftEnd.value = endDate.value
  draftGranularity.value = granularity.value
  filterOpen.value = true
}

const resetFilter = () => {
  const range = getLast24HoursRangeDates()
  draftStart.value = range.start
  draftEnd.value = range.end
  draftGranularity.value = 'hour'
}

const applyFilter = () => {
  const rangeChanged = startDate.value !== draftStart.value || endDate.value !== draftEnd.value
  const granularityChanged = granularity.value !== draftGranularity.value
  filterOpen.value = false
  if (!rangeChanged && !granularityChanged) return

  trendData.value = []
  userTrend.value = []
  if (rangeChanged) {
    modelStats.value = []
    rankingItems.value = []
  }
  startDate.value = draftStart.value
  endDate.value = draftEnd.value
  granularity.value = draftGranularity.value
  void loadChartData(rangeChanged)
}

const onGranularity = (value: string) => {
  if (value !== 'day' && value !== 'hour') return
  if (granularity.value === value) return
  trendData.value = []
  userTrend.value = []
  granularity.value = value
  void loadChartData(false)
}

const setUserTrendMetric = (metric: 'tokens' | 'actual_cost') => {
  if (userTrendMetric.value === metric) return
  userTrend.value = []
  userTrendMetric.value = metric
  void loadUsersTrend()
}

const loadUsersTrend = async () => {
  const currentSeq = ++usersTrendLoadSeq
  userTrendLoading.value = true
  userTrendError.value = false
  try {
    const response = await adminAPI.dashboard.getUserUsageTrend({
      start_date: startDate.value,
      end_date: endDate.value,
      granularity: granularity.value,
      limit: 12,
      metric: userTrendMetric.value
    })
    if (currentSeq !== usersTrendLoadSeq) return
    userTrend.value = response.trend || []
  } catch (error) {
    if (currentSeq !== usersTrendLoadSeq) return
    console.error('Error loading users trend:', error)
    userTrend.value = []
    userTrendError.value = true
  } finally {
    if (currentSeq === usersTrendLoadSeq) {
      userTrendLoading.value = false
    }
  }
}

const loadUserSpendingRanking = async () => {
  const currentSeq = ++rankingLoadSeq
  rankingLoading.value = true
  rankingError.value = false
  try {
    const response = await adminAPI.dashboard.getUserSpendingRanking({
      start_date: startDate.value,
      end_date: endDate.value,
      limit: rankingLimit
    })
    if (currentSeq !== rankingLoadSeq) return
    rankingItems.value = response.ranking || []
    rankingTotalActualCost.value = response.total_actual_cost || 0
    rankingTotalRequests.value = response.total_requests || 0
    rankingTotalTokens.value = response.total_tokens || 0
  } catch (error) {
    if (currentSeq !== rankingLoadSeq) return
    console.error('Error loading user spending ranking:', error)
    rankingItems.value = []
    rankingTotalActualCost.value = 0
    rankingTotalRequests.value = 0
    rankingTotalTokens.value = 0
    rankingError.value = true
  } finally {
    if (currentSeq === rankingLoadSeq) {
      rankingLoading.value = false
    }
  }
}

const loadDashboardStats = async () => {
  await Promise.all([
    loadDashboardSnapshot(true),
    loadUsersTrend(),
    loadUserSpendingRanking()
  ])
}

const loadChartData = async (includeRanking: boolean) => {
  await Promise.all([
    loadDashboardSnapshot(false),
    loadUsersTrend(),
    includeRanking ? loadUserSpendingRanking() : undefined
  ])
}

onMounted(() => {
  void refreshBatchImageAccess()
  loadDashboardStats()
})
</script>

<style scoped>
</style>
