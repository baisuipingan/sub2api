<template>
  <!-- bare=true 时去掉自带卡片与标题，供父级卡片内嵌使用 -->
  <div :class="bare ? 'oxa-chart-fill' : 'card p-4'" :aria-busy="loading || undefined">
    <h3 v-if="!bare" class="mb-4 shrink-0 text-lg font-semibold leading-7 text-[#121537] dark:text-white">
      {{ t('admin.dashboard.tokenUsageTrend') }}
    </h3>
    <div v-if="trendData.length > 0 && chartData" :class="bare ? 'oxa-chart-fill-plot' : 'oxa-trend-plot'">
      <Line :data="chartData" :options="lineOptions" />
    </div>
    <div v-else-if="loading" :class="['flex items-center justify-center', bare ? 'oxa-chart-fill-plot' : 'oxa-trend-plot']">
      <LoadingSpinner />
    </div>
    <div
      v-else
      class="flex items-center justify-center text-sm"
      :class="[bare ? 'oxa-chart-fill-plot' : 'oxa-trend-plot', error ? 'text-red-700 dark:text-red-400' : 'text-gray-500 dark:text-gray-400']"
      :role="error ? 'alert' : 'status'"
    >
      {{ t(error ? 'admin.dashboard.failedToLoad' : 'admin.dashboard.noDataAvailable') }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useIsDark } from '@/composables/useIsDark'
import { categoryTimeTicks, timeAxisTitle } from '@/utils/chartTimeAxis'
import {
  Chart as ChartJS,
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  Title,
  Tooltip,
  Legend,
  Filler
} from 'chart.js'
import { Line } from 'vue-chartjs'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { formatCompactUSD as formatCompact } from '@/utils/format'
import type { TrendDataPoint } from '@/types'

ChartJS.register(
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  Title,
  Tooltip,
  Legend,
  Filler
)

const { t } = useI18n()

const props = defineProps<{
  trendData: TrendDataPoint[]
  loading?: boolean
  error?: boolean
  /** 去掉外层卡片与标题，供父级卡片内嵌 */
  bare?: boolean
}>()

const isDarkMode = useIsDark()

const axisLabels = computed(() => props.trendData?.map((point) => point.date) ?? [])

const chartFont = {
  family: '"SF Pro Display", "SF Pro Text", Inter, Helvetica, "PingFang SC", sans-serif',
  size: 12,
  weight: 400
}

const chartColors = computed(() => ({
  text: isDarkMode.value ? '#7f8297' : '#a2a5b5',
  grid: isDarkMode.value ? '#3a3b4b' : '#edeef6',
  input: '#3b82f6',
  output: '#10b981',
  cacheCreation: '#f59e0b',
  cacheRead: '#06b6d4',
  cacheHitRate: '#8b5cf6'
}))

const chartData = computed(() => {
  if (!props.trendData?.length) return null

  return {
    labels: axisLabels.value,
    datasets: [
      {
        label: 'Input',
        data: props.trendData.map((d) => d.input_tokens),
        borderColor: chartColors.value.input,
        backgroundColor: `${chartColors.value.input}20`,
        fill: true,
        tension: 0.3
      },
      {
        label: 'Output',
        data: props.trendData.map((d) => d.output_tokens),
        borderColor: chartColors.value.output,
        backgroundColor: `${chartColors.value.output}20`,
        fill: true,
        tension: 0.3
      },
      {
        label: 'Cache Creation',
        data: props.trendData.map((d) => d.cache_creation_tokens),
        borderColor: chartColors.value.cacheCreation,
        backgroundColor: `${chartColors.value.cacheCreation}20`,
        fill: true,
        tension: 0.3
      },
      {
        label: 'Cache Read',
        data: props.trendData.map((d) => d.cache_read_tokens),
        borderColor: chartColors.value.cacheRead,
        backgroundColor: `${chartColors.value.cacheRead}20`,
        fill: true,
        tension: 0.3
      },
      {
        label: 'Cache Hit Rate',
        data: props.trendData.map((d) => {
          const totalPromptTokens = d.input_tokens + d.cache_read_tokens + d.cache_creation_tokens
          return totalPromptTokens > 0 ? (d.cache_read_tokens / totalPromptTokens) * 100 : 0
        }),
        borderColor: chartColors.value.cacheHitRate,
        backgroundColor: `${chartColors.value.cacheHitRate}20`,
        borderDash: [5, 5],
        fill: false,
        tension: 0.3,
        yAxisID: 'yPercent'
      }
    ]
  }
})

const lineOptions = computed(() => ({
  responsive: true,
  maintainAspectRatio: false,
  layout: {
    padding: {
      bottom: 6
    }
  },
  interaction: {
    intersect: false,
    mode: 'index' as const
  },
  color: isDarkMode.value ? '#ffffff' : '#121537',
  plugins: {
    legend: {
      position: 'top' as const,
      align: 'end' as const,
      labels: {
        color: isDarkMode.value ? '#ffffff' : '#121537',
        usePointStyle: true,
        pointStyle: 'circle',
        boxWidth: 8,
        boxHeight: 8,
        padding: 14,
        font: {
          family: chartFont.family,
          size: 14,
          weight: 400
        }
      }
    },
    tooltip: {
      callbacks: {
        title: (items: Array<{ dataIndex?: number }>) => timeAxisTitle(items, axisLabels.value),
        label: (context: any) => {
          if (context.dataset.yAxisID === 'yPercent') {
            return `${context.dataset.label}: ${context.raw.toFixed(1)}%`
          }
          return `${context.dataset.label}: ${formatTokens(context.raw)}`
        },
        footer: (tooltipItems: any) => {
          const dataIndex = tooltipItems[0]?.dataIndex
          if (dataIndex !== undefined && props.trendData[dataIndex]) {
            const data = props.trendData[dataIndex]
            return `${t('admin.dashboard.actual')}: ${formatCompact(data.actual_cost)} | ${t('admin.dashboard.standard')}: ${formatCompact(data.cost)}`
          }
          return ''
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
        font: chartFont,
        ...categoryTimeTicks(axisLabels.value)
      }
    },
    y: {
      grid: {
        color: chartColors.value.grid
      },
      ticks: {
        color: chartColors.value.text,
        font: chartFont,
        callback: (value: string | number) => formatTokens(Number(value))
      }
    },
    yPercent: {
      position: 'right' as const,
      min: 0,
      max: 100,
      grid: {
        drawOnChartArea: false
      },
      ticks: {
        color: chartColors.value.cacheHitRate,
        font: chartFont,
        callback: (value: string | number) => `${value}%`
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

</script>
