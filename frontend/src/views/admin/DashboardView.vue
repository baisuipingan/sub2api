<template>
  
    <div class="space-y-6">
      <!-- Loading State -->
      <div v-if="loading && !stats" class="flex items-center justify-center py-12">
        <LoadingSpinner />
      </div>

      <template v-else-if="stats">
        <!-- bento -->

        <div class="oxa-assets">
          <h3 class="oxa-assets-title">{{ t('admin.dashboard.quickActions') }}</h3>
          <div class="grid grid-cols-1 gap-2 md:grid-cols-2">
            <button
              v-if="canUseBatchImage"
              type="button"
              class="oxa-list-row"
              @click="router.push('/batch-image')"
            >
              <span class="qa-tile-icon">
                <Icon name="sparkles" size="md" :stroke-width="2" />
              </span>
              <span class="qa-tile-body">
                <span class="qa-tile-title">
                  {{ t('admin.dashboard.batchImage') }}
                </span>
                <span class="qa-tile-desc">
                  {{ t('admin.dashboard.batchImageDesc') }}
                </span>
              </span>
              <Icon name="chevronRight" size="sm" class="text-gray-400 group-hover:text-sky-500" />
            </button>
            <button
              type="button"
              class="oxa-list-row"
              @click="router.push('/admin/groups')"
            >
              <span class="qa-tile-icon">
                <Icon name="grid" size="md" :stroke-width="2" />
              </span>
              <span class="qa-tile-body">
                <span class="qa-tile-title">
                  {{ t('admin.dashboard.groupPricing') }}
                </span>
                <span class="qa-tile-desc">
                  {{ t('admin.dashboard.groupPricingDesc') }}
                </span>
              </span>
              <Icon name="chevronRight" size="sm" class="text-gray-400 group-hover:text-emerald-500" />
            </button>
          </div>
        </div>

        <!-- Charts Section -->
        <div class="space-y-6">
          <div class="oxa-chart-toolbar">
            <p>{{ displayRange }}</p>
            <div class="oxa-chart-toolbar-tools">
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

          <div class="oxa-bento">
            <section class="card oxa-panel oxa-slot-metrics">
              <header class="oxa-panel-head">
                <div>
                  <h3>{{ t('admin.dashboard.title') }}</h3>
                  <p>{{ t('admin.dashboard.description') }}</p>
                </div>
              </header>
              <dl class="oxa-stats">
                <div class="oxa-metric">
                  <dd>
                    <strong>{{ stats.total_api_keys }}</strong>
                    <small class="is-good">{{ stats.active_api_keys }} {{ t('common.active') }}</small>
                  </dd>
                  <dt>{{ t('admin.dashboard.apiKeys') }}</dt>
                </div>
                <div class="oxa-metric">
                  <dd>
                    <strong>{{ stats.total_accounts }}</strong>
                    <small>{{ stats.normal_accounts }} {{ t('common.active') }}</small>
                  </dd>
                  <dt>{{ t('admin.dashboard.accounts') }}</dt>
                </div>
                <div class="oxa-metric">
                  <dd>
                    <strong>{{ stats.today_requests }}</strong>
                    <small>{{ t('common.total') }} {{ formatNumber(stats.total_requests) }}</small>
                  </dd>
                  <dt>{{ t('admin.dashboard.todayRequests') }}</dt>
                </div>
                <div class="oxa-metric">
                  <dd>
                    <strong>+{{ stats.today_new_users }}</strong>
                    <small>{{ t('common.total') }} {{ formatNumber(stats.total_users) }}</small>
                  </dd>
                  <dt>{{ t('admin.dashboard.users') }}</dt>
                </div>
              </dl>
            </section>
            <ModelDistributionChart
              class="oxa-slot-model"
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
            <section class="card oxa-panel oxa-slot-metrics-b">
              <header class="oxa-panel-head">
                <div>
                  <h3>{{ t('admin.dashboard.usageBoard') }}</h3>
                  <p>{{ t('admin.dashboard.usageBoardHint') }}</p>
                </div>
              </header>
              <dl class="oxa-stats">
                <div class="oxa-metric">
                  <dd>
                    <strong>{{ formatTokens(stats.today_tokens) }}</strong>
                    <small>{{ formatCost(stats.today_actual_cost) }}</small>
                  </dd>
                  <dt>{{ t('admin.dashboard.todayTokens') }}</dt>
                </div>
                <div class="oxa-metric">
                  <dd>
                    <strong>{{ formatTokens(stats.total_tokens) }}</strong>
                    <small>{{ formatCost(stats.total_actual_cost) }}</small>
                  </dd>
                  <dt>{{ t('admin.dashboard.totalTokens') }}</dt>
                </div>
                <div class="oxa-metric">
                  <dd>
                    <strong>{{ formatTokens(stats.rpm) }} <span>RPM</span> / {{ formatTokens(stats.tpm) }} <span>TPM</span></strong>
                  </dd>
                  <dt>{{ t('admin.dashboard.performance') }}</dt>
                </div>
                <div class="oxa-metric">
                  <dd>
                    <strong>{{ formatDuration(stats.average_duration_ms) }}</strong>
                    <small>{{ stats.active_users }} {{ t('admin.dashboard.activeUsers') }}</small>
                  </dd>
                  <dt>{{ t('admin.dashboard.avgResponse') }}</dt>
                </div>
              </dl>
            </section>
            <TokenUsageTrend class="oxa-slot-trend" :trend-data="trendData" :loading="chartsLoading" :error="chartsError" />
            <div class="card p-4 oxa-slot-usertrend">
            <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
              <h3 class="text-lg font-semibold leading-7 text-[#121537] dark:text-white">{{ t('admin.dashboard.userUsageTrend') }}</h3>
              <SegmentedControl
                control="radio"
                :model-value="userTrendMetric"
                :options="userTrendOptions"
                :aria-label="t('admin.dashboard.userUsageTrend')"
                @update:model-value="setUserTrendMetric($event as 'tokens' | 'actual_cost')"
              />
            </div>
            <div class="h-64" :aria-busy="userTrendLoading || undefined">
              <Line v-if="userTrendChartData" :data="userTrendChartData" :options="lineOptions" />
              <div v-else-if="userTrendLoading" class="flex h-full items-center justify-center">
                <LoadingSpinner size="md" />
              </div>
              <ChartFrame v-else :caption="t(userTrendError ? 'admin.dashboard.failedToLoad' : 'admin.dashboard.noDataAvailable')" :error="userTrendError" />
            </div>
          </div>
          </div>
        </div>
      </template>
      <div v-else class="card flex flex-wrap items-center justify-between gap-3 p-4">
        <p role="alert">{{ t('admin.dashboard.failedToLoad') }}</p>
        <button type="button" class="btn btn-secondary" @click="loadDashboardStats">{{ t('common.refresh') }}</button>
      </div>
    </div>
  
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAppStore } from '@/stores/app'

const { t, locale } = useI18n()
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
import { formatCompactUSD as formatCompact } from '@/utils/format'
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

// Chart colors
const chartColors = computed(() => ({
  text: isDarkMode.value ? '#a2a5b5' : '#656b82',
  ink: isDarkMode.value ? '#ffffff' : '#121537',
  grid: isDarkMode.value ? '#3a3b4b' : '#edeef6'
}))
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
      labels: {
        color: chartColors.value.ink,
        usePointStyle: true,
        pointStyle: 'circle',
        padding: 14,
        font: {
          size: 14,
          weight: 400
        }
      }
    },
    tooltip: {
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
      grid: {
        color: chartColors.value.grid
      },
      ticks: {
        color: chartColors.value.text,
        font: {
          size: 12,
          weight: 400
        },
        ...categoryTimeTicks(userTrendLabels.value)
      }
    },
    y: {
      grid: {
        color: chartColors.value.grid
      },
      ticks: {
        color: chartColors.value.text,
        font: {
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
  const colors = [
    '#3b82f6',
    '#10b981',
    '#f59e0b',
    '#ef4444',
    '#8b5cf6',
    '#ec4899',
    '#14b8a6',
    '#f97316',
    '#6366f1',
    '#84cc16',
    '#06b6d4',
    '#a855f7'
  ]

  const datasets = Array.from(userGroups.values()).map((group, idx) => ({
    label: group.name,
    data: sortedDates.map((date) => group.data.get(date) || 0),
    borderColor: colors[idx % colors.length],
    backgroundColor: `${colors[idx % colors.length]}20`,
    fill: false,
    tension: 0.3
  }))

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
