<template>
  <div class="card oxa-panel flex flex-col" :aria-busy="(activeView === 'model_distribution' ? loading : rankingLoading) || undefined">
    <div class="oxa-panel-head">
      <h3 class="oxa-panel-title">
        {{ !enableRankingView || activeView === 'model_distribution'
          ? t('admin.dashboard.modelDistribution')
          : t('admin.dashboard.spendingRankingTitle') }}
      </h3>
      <div class="flex min-w-0 flex-wrap items-center gap-2">
        <SegmentedControl
          v-if="showSourceToggle && activeView === 'model_distribution'"
          control="radio"
          :model-value="source"
          :options="sourceOptions"
          @update:model-value="emit('update:source', $event as ModelSource)"
        />
        <SegmentedControl
          v-if="showMetricToggle && activeView === 'model_distribution'"
          control="radio"
          :model-value="metric"
          :options="metricOptions"
          @update:model-value="emit('update:metric', $event as DistributionMetric)"
        />
        <SegmentedControl
          v-if="enableRankingView"
          :model-value="activeView"
          :options="viewOptions"
          @update:model-value="activeView = $event as 'model_distribution' | 'spending_ranking'"
        />
      </div>
    </div>

    <div
      v-if="activeView === 'model_distribution' && displayModelStats.length > 0 && chartData"
      class="flex min-h-0 flex-1 min-w-0 flex-col items-center gap-4 px-7 pb-6 sm:flex-row sm:items-center sm:gap-5"
    >
      <div class="h-36 w-36 shrink-0">
        <Doughnut :data="chartData" :options="doughnutOptions" />
      </div>
      <div class="max-h-[268px] min-w-0 w-full flex-1 overflow-auto">
        <table class="oxa-dist-table w-max min-w-full whitespace-nowrap text-xs">
          <thead>
            <tr class="text-[#7f8297] dark:text-[#7f8297]">
              <th class="pb-2.5 text-left font-medium">{{ t('admin.dashboard.model') }}</th>
              <th class="pb-2.5 text-right font-medium">{{ t('admin.dashboard.requests') }}</th>
              <th class="pb-2.5 text-right font-medium">{{ t('admin.dashboard.tokens') }}</th>
              <th class="pb-2.5 text-right font-medium">{{ t('admin.dashboard.actual') }}</th>
              <th v-if="showAccountCost" class="pb-2.5 text-right font-medium">{{ t('admin.dashboard.accountCost') }}</th>
              <th class="pb-2.5 text-right font-medium">{{ t('admin.dashboard.standard') }}</th>
            </tr>
          </thead>
          <tbody>
            <template v-for="(model, idx) in displayModelStats" :key="model.model">
              <tr
                class="border-t border-[#f0f0f2] transition-colors dark:border-[#1e1e2c]"
                :class="enableBreakdown ? 'cursor-pointer hover:bg-[#f7f9fc] dark:hover:bg-[#1e1e2c]' : ''"
                @click="enableBreakdown && toggleBreakdown('model', model.model)"
              >
                <td
                  class="max-w-56 truncate py-2 font-medium"
                  :class="enableBreakdown ? 'text-[#121537] hover:text-[#1a34c2] dark:text-white dark:hover:text-[#98b9ff]' : 'text-[#121537] dark:text-white'"
                  :title="model.model"
                >
                  <button
                    v-if="enableBreakdown"
                    type="button"
                    class="inline-flex items-center gap-2 rounded focus-visible:outline focus-visible:outline-2 focus-visible:outline-[#4b90f1]"
                    :aria-expanded="expandedKey === `model-${model.model}`"
                    @click.stop="toggleBreakdown('model', model.model)"
                  >
                    <span class="h-2.5 w-2.5 shrink-0 rounded-[3px]" :style="{ backgroundColor: oxaChartColor(idx) }" aria-hidden="true" />
                    <Icon :name="expandedKey === `model-${model.model}` ? 'chevronDown' : 'chevronRight'" size="xs" class="text-[color:var(--oxa-caption)]" aria-hidden="true" />
                    <span class="truncate">{{ model.model }}</span>
                  </button>
                  <span v-else class="inline-flex items-center gap-2">
                    <span class="h-2.5 w-2.5 shrink-0 rounded-[3px]" :style="{ backgroundColor: oxaChartColor(idx) }" aria-hidden="true" />
                    <span class="truncate">{{ model.model }}</span>
                  </span>
                </td>
                <td class="py-2 text-right tabular-nums text-[#5f6276] dark:text-[#a2a5b5]">
                  {{ formatNumber(model.requests) }}
                </td>
                <td class="py-2 text-right tabular-nums text-[#5f6276] dark:text-[#a2a5b5]">
                  {{ formatTokens(model.total_tokens) }}
                </td>
                <td class="py-2 text-right font-medium tabular-nums text-[#121537] dark:text-white">
                  {{ formatCost(model.actual_cost) }}
                </td>
                <td v-if="showAccountCost" class="py-2 text-right tabular-nums text-[#5f6276] dark:text-[#a2a5b5]">
                  {{ formatCost(model.account_cost) }}
                </td>
                <td class="py-2 text-right tabular-nums text-[color:var(--oxa-caption)]">
                  {{ formatCost(model.cost) }}
                </td>
              </tr>
              <template v-if="expandedKey === `model-${model.model}`">
                <tr v-if="breakdownError">
                  <td :colspan="distributionColspan" class="p-0">
                    <p class="py-2 text-center text-xs text-red-700 dark:text-red-400" role="alert">
                      {{ t('admin.dashboard.failedToLoad') }}
                    </p>
                  </td>
                </tr>
                <UserBreakdownSubTable
                  v-else
                  inline-rows
                  :items="breakdownItems"
                  :loading="breakdownLoading"
                  :show-account-cost="showAccountCost"
                />
              </template>
            </template>
          </tbody>
        </table>
      </div>
    </div>
    <div v-else-if="activeView === 'model_distribution' && loading" class="flex h-48 items-center justify-center px-7 pb-6">
      <LoadingSpinner />
    </div>
    <ChartFrame
      v-else-if="activeView === 'model_distribution'"
      class="px-7 pb-6"
      :caption="t(error ? 'admin.dashboard.failedToLoad' : 'admin.dashboard.noDataAvailable')"
      :error="error"
    />

    <div v-else-if="rankingLoading && rankingDisplayItems.length === 0" class="flex h-48 items-center justify-center px-7 pb-6">
      <LoadingSpinner />
    </div>
    <ChartFrame v-else-if="rankingError" class="px-7 pb-6" :caption="t('admin.dashboard.failedToLoad')" error />
    <div v-else-if="rankingDisplayItems.length > 0 && rankingChartData" class="flex min-h-0 flex-1 min-w-0 flex-col items-center gap-4 px-7 pb-6 sm:flex-row sm:items-center sm:gap-5">
      <div class="h-36 w-36 shrink-0">
        <Doughnut :data="rankingChartData" :options="rankingDoughnutOptions" />
      </div>
      <div class="max-h-[268px] min-w-0 w-full flex-1 overflow-auto">
        <table class="oxa-dist-table w-max min-w-full whitespace-nowrap text-xs">
          <thead>
            <tr class="text-[#7f8297]">
              <th class="pb-2.5 text-left font-medium">{{ t('admin.dashboard.spendingRankingUser') }}</th>
              <th class="pb-2.5 text-right font-medium">{{ t('admin.dashboard.spendingRankingRequests') }}</th>
              <th class="pb-2.5 text-right font-medium">{{ t('admin.dashboard.spendingRankingTokens') }}</th>
              <th class="pb-2.5 text-right font-medium">{{ t('admin.dashboard.spendingRankingSpend') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="(item, index) in rankingDisplayItems"
              :key="item.isOther ? 'others' : `${item.user_id}-${index}`"
              class="border-t border-[#f0f0f2] transition-colors dark:border-[#1e1e2c]"
              :class="item.isOther
                ? 'bg-[#f7f9fc]/70 dark:bg-[#1e1e2c]/50'
                : 'cursor-pointer hover:bg-[#f7f9fc] dark:hover:bg-[#1e1e2c]'"
              @click="item.isOther ? undefined : emit('ranking-click', item)"
            >
              <td class="py-2">
                <div class="flex min-w-0 items-center gap-2">
                  <span
                    class="h-2.5 w-2.5 shrink-0 rounded-[3px]"
                    :style="{ backgroundColor: item.isOther ? '#94a3b8' : oxaChartColor(index) }"
                    aria-hidden="true"
                  />
                  <span class="shrink-0 text-[11px] font-semibold tabular-nums text-[color:var(--oxa-caption)]">
                    {{ item.isOther ? 'Σ' : `#${index + 1}` }}
                  </span>
                  <button
                    v-if="!item.isOther"
                    type="button"
                    class="block max-w-56 truncate rounded font-medium text-[#121537] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[#4b90f1] dark:text-white"
                    :title="getRankingRowLabel(item)"
                    @click.stop="emit('ranking-click', item)"
                  >
                    {{ getRankingRowLabel(item) }}
                  </button>
                  <span v-else class="font-medium text-[#121537] dark:text-white">{{ getRankingRowLabel(item) }}</span>
                </div>
              </td>
              <td class="py-2 text-right tabular-nums text-[#5f6276] dark:text-[#a2a5b5]">
                {{ formatNumber(item.requests) }}
              </td>
              <td class="py-2 text-right tabular-nums text-[#5f6276] dark:text-[#a2a5b5]">
                {{ formatTokens(item.tokens) }}
              </td>
              <td class="py-2 text-right font-medium tabular-nums text-[#121537] dark:text-white">
                {{ formatCost(item.actual_cost) }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
    <ChartFrame v-else class="px-7 pb-6" :caption="t('admin.dashboard.noDataAvailable')" />
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Chart as ChartJS, ArcElement, Tooltip, Legend } from 'chart.js'
import { Doughnut } from 'vue-chartjs'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatCompactUSD as formatCompact } from '@/utils/format'
import UserBreakdownSubTable from './UserBreakdownSubTable.vue'
import SegmentedControl from '@/components/common/SegmentedControl.vue'
import ChartFrame from '@/components/charts/ChartFrame.vue'
import { useIsDark } from '@/composables/useIsDark'
import { oxaChartAxisColors, oxaChartColor, oxaChartTooltip } from '@/components/charts/chartTheme'
import type { ModelStat, UserSpendingRankingItem, UserBreakdownItem } from '@/types'
import { getUserBreakdown } from '@/api/admin/dashboard'

ChartJS.register(ArcElement, Tooltip, Legend)

const { t } = useI18n()

type DistributionMetric = 'tokens' | 'actual_cost'
type ModelSource = 'requested' | 'upstream' | 'mapping'
type RankingDisplayItem = UserSpendingRankingItem & { isOther?: boolean }
const props = withDefaults(defineProps<{
  modelStats: ModelStat[]
  upstreamModelStats?: ModelStat[]
  mappingModelStats?: ModelStat[]
  source?: ModelSource
  enableRankingView?: boolean
  rankingItems?: UserSpendingRankingItem[]
  rankingTotalActualCost?: number
  rankingTotalRequests?: number
  rankingTotalTokens?: number
  loading?: boolean
  error?: boolean
  metric?: DistributionMetric
  showSourceToggle?: boolean
  showMetricToggle?: boolean
  enableBreakdown?: boolean
  showAccountCost?: boolean
  rankingLoading?: boolean
  rankingError?: boolean
  startDate?: string
  endDate?: string
  filters?: Record<string, any>
}>(), {
  upstreamModelStats: () => [],
  mappingModelStats: () => [],
  source: 'requested',
  enableRankingView: false,
  rankingItems: () => [],
  rankingTotalActualCost: 0,
  rankingTotalRequests: 0,
  rankingTotalTokens: 0,
  loading: false,
  metric: 'tokens',
  showSourceToggle: false,
  showMetricToggle: false,
  enableBreakdown: true,
  showAccountCost: true,
  rankingLoading: false,
  rankingError: false
})

const sourceOptions = computed(() => [
  { value: 'requested', label: t('usage.requestedModel') },
  { value: 'upstream', label: t('usage.upstreamModel') },
  { value: 'mapping', label: t('usage.mapping') },
])
const metricOptions = computed(() => [
  { value: 'tokens', label: t('admin.dashboard.metricTokens') },
  { value: 'actual_cost', label: t('admin.dashboard.metricActualCost') },
])
const viewOptions = computed(() => [
  { value: 'model_distribution', label: t('admin.dashboard.viewModelDistribution') },
  { value: 'spending_ranking', label: t('admin.dashboard.viewSpendingRanking') },
])

const expandedKey = ref<string | null>(null)
const breakdownItems = ref<UserBreakdownItem[]>([])
const breakdownLoading = ref(false)
const breakdownError = ref(false)
let breakdownRequest: AbortController | undefined

function closeBreakdown() {
  breakdownRequest?.abort()
  breakdownRequest = undefined
  expandedKey.value = null
  breakdownLoading.value = false
  breakdownError.value = false
  breakdownItems.value = []
}

const toggleBreakdown = async (type: string, id: string) => {
  const key = `${type}-${id}`
  if (expandedKey.value === key) {
    closeBreakdown()
    return
  }
  closeBreakdown()
  const request = new AbortController()
  breakdownRequest = request
  expandedKey.value = key
  breakdownLoading.value = true
  try {
    const res = await getUserBreakdown({
      ...props.filters,
      start_date: props.startDate,
      end_date: props.endDate,
      model: id,
      model_source: props.source,
    }, { signal: request.signal })
    if (breakdownRequest === request) breakdownItems.value = res.users || []
  } catch {
    if (breakdownRequest === request) breakdownError.value = true
  } finally {
    if (breakdownRequest === request) {
      breakdownRequest = undefined
      breakdownLoading.value = false
    }
  }
}

const emit = defineEmits<{
  'update:metric': [value: DistributionMetric]
  'update:source': [value: ModelSource]
  'ranking-click': [item: UserSpendingRankingItem]
}>()

const enableRankingView = computed(() => props.enableRankingView)
const showAccountCost = computed(() => props.showAccountCost)
const distributionColspan = computed(() => showAccountCost.value ? 6 : 5)
const activeView = ref<'model_distribution' | 'spending_ranking'>('model_distribution')

watch(() => [props.startDate, props.endDate, props.source, props.filters, props.enableBreakdown, activeView.value], closeBreakdown, { deep: true })
onBeforeUnmount(closeBreakdown)

const isDarkMode = useIsDark()

const displayModelStats = computed(() => {
  const sourceStats = props.source === 'upstream'
    ? props.upstreamModelStats
    : props.source === 'mapping'
      ? props.mappingModelStats
      : props.modelStats
  if (!sourceStats?.length) return []

  const metricKey = props.metric === 'actual_cost' ? 'actual_cost' : 'total_tokens'
  return [...sourceStats].sort((a, b) => toFiniteNumber(b[metricKey]) - toFiniteNumber(a[metricKey]))
})

const chartData = computed(() => {
  if (!displayModelStats.value.length) return null

  return {
    labels: displayModelStats.value.map((m) => m.model),
    datasets: [
      {
        data: displayModelStats.value.map((m) => toFiniteNumber(props.metric === 'actual_cost' ? m.actual_cost : m.total_tokens)),
        backgroundColor: displayModelStats.value.map((_, index) => oxaChartColor(index)),
        borderColor: oxaChartAxisColors(isDarkMode.value).sliceBorder,
        borderWidth: displayModelStats.value.length > 1 ? 2 : 0,
        hoverOffset: 4
      }
    ]
  }
})

const rankingChartData = computed(() => {
  if (!props.rankingItems?.length) return null

  const labels = props.rankingItems.map((item, index) => `#${index + 1} ${getRankingUserLabel(item)}`)
  const data = props.rankingItems.map((item) => toFiniteNumber(item.actual_cost))
  const backgroundColor = props.rankingItems.map((_, index) => oxaChartColor(index))

  if (otherRankingItem.value) {
    labels.push(t('admin.dashboard.spendingRankingOther'))
    data.push(otherRankingItem.value.actual_cost)
    backgroundColor.push('#94a3b8')
  }

  return {
    labels,
    datasets: [
      {
        data,
        backgroundColor,
        borderColor: oxaChartAxisColors(isDarkMode.value).sliceBorder,
        borderWidth: data.length > 1 ? 2 : 0,
        hoverOffset: 4
      }
    ]
  }
})

const otherRankingItem = computed<RankingDisplayItem | null>(() => {
  if (!props.rankingItems?.length) return null

  const rankedActualCost = props.rankingItems.reduce((sum, item) => sum + toFiniteNumber(item.actual_cost), 0)
  const rankedRequests = props.rankingItems.reduce((sum, item) => sum + toFiniteNumber(item.requests), 0)
  const rankedTokens = props.rankingItems.reduce((sum, item) => sum + toFiniteNumber(item.tokens), 0)

  const otherActualCost = Math.max((props.rankingTotalActualCost || 0) - rankedActualCost, 0)
  const otherRequests = Math.max((props.rankingTotalRequests || 0) - rankedRequests, 0)
  const otherTokens = Math.max((props.rankingTotalTokens || 0) - rankedTokens, 0)

  if (otherActualCost <= 0.000001 && otherRequests <= 0 && otherTokens <= 0) return null

  return {
    user_id: 0,
    email: '',
    username: '',
    actual_cost: otherActualCost,
    requests: otherRequests,
    tokens: otherTokens,
    isOther: true
  }
})

const rankingDisplayItems = computed<RankingDisplayItem[]>(() => {
  if (!props.rankingItems?.length) return []
  return otherRankingItem.value
    ? [...props.rankingItems, otherRankingItem.value]
    : [...props.rankingItems]
})

const doughnutOptions = computed(() => ({
  responsive: true,
  maintainAspectRatio: false,
  cutout: '76%',
  plugins: {
    legend: {
      display: false
    },
    tooltip: {
      ...oxaChartTooltip(isDarkMode.value),
      callbacks: {
        label: (context: any) => {
          const value = context.raw as number
          const total = context.dataset.data.reduce((a: number, b: number) => a + b, 0)
          const percentage = total > 0 ? ((value / total) * 100).toFixed(1) : '0.0'
          const formattedValue = props.metric === 'actual_cost'
            ? formatCost(value)
            : formatTokens(value)
          return `${context.label}: ${formattedValue} (${percentage}%)`
        }
      }
    }
  }
}))

const rankingDoughnutOptions = computed(() => ({
  responsive: true,
  maintainAspectRatio: false,
  cutout: '76%',
  plugins: {
    legend: {
      display: false
    },
    tooltip: {
      ...oxaChartTooltip(isDarkMode.value),
      callbacks: {
        label: (context: any) => {
          const value = context.raw as number
          const total = context.dataset.data.reduce((a: number, b: number) => a + b, 0)
          const percentage = total > 0 ? ((value / total) * 100).toFixed(1) : '0.0'
          return `${context.label}: ${formatCost(value)} (${percentage}%)`
        }
      }
    }
  }
}))

const formatTokens = (value: number): string => {
  if (value >= 1_000_000_000) {
    return `${(value / 1_000_000_000).toFixed(2)}B`
  } else if (value >= 1_000_000) {
    return `${(value / 1_000_000).toFixed(2)}M`
  } else if (value >= 1_000) {
    return `${(value / 1_000).toFixed(2)}K`
  }
  return value.toLocaleString()
}

const formatNumber = (value: number): string => {
  return toFiniteNumber(value).toLocaleString()
}

const getRankingUserLabel = (item: UserSpendingRankingItem): string => {
  if (item.username?.trim()) return item.username.trim()
  if (item.email?.trim()) return item.email.trim()
  return t('admin.redeem.userPrefix', { id: item.user_id })
}

const getRankingRowLabel = (item: RankingDisplayItem): string => {
  if (item.isOther) return t('admin.dashboard.spendingRankingOther')
  return getRankingUserLabel(item)
}

const toFiniteNumber = (value: unknown): number => {
  const numberValue = Number(value)
  return Number.isFinite(numberValue) ? numberValue : 0
}

const formatCost = (value: number | null | undefined): string => {
  return formatCompact(toFiniteNumber(value))
}

</script>
