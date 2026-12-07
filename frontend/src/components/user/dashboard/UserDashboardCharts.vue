<template>
  <div class="oxa-charts">
    <section class="card oxa-panel oxa-slot-model">
      <header class="oxa-panel-head">
        <div>
          <h3>{{ t('dashboard.modelDistribution') }}</h3>
          <p>{{ t('dashboard.modelDistributionHint') }}</p>
        </div>
        <div class="oxa-panel-tools">
          <DateRangePicker quiet :start-date="startDate" :end-date="endDate" @update:startDate="$emit('update:startDate', $event)" @update:endDate="$emit('update:endDate', $event)" @change="$emit('dateRangeChange', $event)" />
          <button type="button" class="oxa-icon-btn" :disabled="loading" :aria-label="t('common.refresh')" @click="$emit('refresh')">
            <Icon name="refresh" size="sm" />
          </button>
        </div>
      </header>
      <div v-if="loading" class="oxa-chart-loading oxa-chart-fill"><LoadingSpinner size="md" /></div>
      <div v-else-if="modelData" class="oxa-model oxa-chart-fill">
        <div class="oxa-donut">
          <Doughnut :data="modelData" :options="doughnutOptions" />
        </div>
        <div class="oxa-model-table">
          <table>
            <thead>
              <tr>
                <th>{{ t('dashboard.model') }}</th>
                <th>{{ t('dashboard.requests') }}</th>
                <th>{{ t('dashboard.tokens') }}</th>
                <th>{{ t('dashboard.actual') }}</th>
                <th>{{ t('dashboard.standard') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="model in models" :key="model.model">
                <td class="is-name" :title="model.model">{{ model.model }}</td>
                <td>{{ formatNumber(model.requests) }}</td>
                <td>{{ formatTokens(model.total_tokens) }}</td>
                <td class="is-accent">{{ formatCost(model.actual_cost) }}</td>
                <td class="is-muted">{{ formatCost(model.cost) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
      <div v-else class="oxa-chart-fill"><ChartFrame :labels="axisLabels" caption="" /></div>
    </section>

    <section class="card oxa-panel oxa-slot-trend">
      <header class="oxa-panel-head">
        <div>
          <h3>{{ t('dashboard.tokenUsageTrend') }}</h3>
          <p>{{ t('dashboard.tokenTrendHint') }}</p>
        </div>
          <SegmentedControl
            :model-value="granularity"
            :options="granularityOptions"
            :aria-label="t('dashboard.granularity')"
            @update:model-value="setGranularity($event as 'day' | 'hour')"
          />
      </header>
      <div v-if="loading" class="oxa-chart-loading oxa-chart-fill"><LoadingSpinner size="md" /></div>
      <TokenUsageTrend v-else-if="trend.length" class="oxa-chart-fill" bare :trend-data="trend" />
      <div v-else class="oxa-chart-fill"><ChartFrame :labels="axisLabels" caption="" /></div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import SegmentedControl from '@/components/common/SegmentedControl.vue'
import Icon from '@/components/icons/Icon.vue'
import ChartFrame from '@/components/charts/ChartFrame.vue'
import { Doughnut } from 'vue-chartjs'
import TokenUsageTrend from '@/components/charts/TokenUsageTrend.vue'
import type { TrendDataPoint, ModelStat } from '@/types'
import { formatNumberLocaleString as formatNumber, formatTokensK as formatTokens } from '@/utils/format'
import { useBillingCurrency } from '@/composables/useBillingCurrency'
import { Chart as ChartJS, CategoryScale, LinearScale, PointElement, LineElement, ArcElement, Title, Tooltip, Legend, Filler } from 'chart.js'
ChartJS.register(CategoryScale, LinearScale, PointElement, LineElement, ArcElement, Title, Tooltip, Legend, Filler)

const props = defineProps<{ loading: boolean, startDate: string, endDate: string, granularity: string, trend: TrendDataPoint[], models: ModelStat[] }>()
const emit = defineEmits(['update:startDate', 'update:endDate', 'update:granularity', 'dateRangeChange', 'granularityChange', 'refresh'])
const { t } = useI18n()

const granularityOptions = computed(() => [
  { value: 'day', label: t('dashboard.day') },
  { value: 'hour', label: t('dashboard.hour') },
])

const setGranularity = (value: string) => {
  if (value === props.granularity) return
  emit('update:granularity', value)
  emit('granularityChange')
}

const axisMonths = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

const axisLabels = computed(() => {
  const start = new Date(`${props.startDate}T00:00:00`)
  const end = new Date(`${props.endDate}T00:00:00`)
  if (Number.isNaN(start.getTime()) || Number.isNaN(end.getTime()) || end < start) return []
  const dayCount = Math.max(0, Math.round((end.getTime() - start.getTime()) / 86400000))
  if (dayCount === 0) return ['00:00', '06:00', '12:00', '18:00', '24:00']
  const steps = dayCount <= 14 ? dayCount : 6
  return Array.from({ length: steps + 1 }, (_, index) => {
    const date = new Date(start.getTime() + Math.round((dayCount * index) / steps) * 86400000)
    return `${String(date.getDate()).padStart(2, '0')} ${axisMonths[date.getMonth()]}`
  })
})
const { formatUSD } = useBillingCurrency()
const formatCost = (amountUSD: number) => formatUSD(amountUSD, 4)

const modelData = computed(() => !props.models?.length ? null : {
  labels: props.models.map((m: ModelStat) => m.model),
  datasets: [{
    data: props.models.map((m: ModelStat) => m.total_tokens),
    backgroundColor: ['#3b82f6', '#10b981', '#f59e0b', '#ef4444', '#8b5cf6', '#ec4899', '#06b6d4', '#84cc16']
  }]
})

const doughnutOptions = {
  responsive: true,
  maintainAspectRatio: false,
  plugins: {
    legend: { display: false },
    tooltip: {
      callbacks: {
        label: (context: any) => `${context.label}: ${formatTokens(context.parsed)} tokens`
      }
    }
  }
}
</script>
