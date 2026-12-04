<template>
  <div class="oxa-charts">
    <section class="card oxa-panel oxa-slot-model" :aria-busy="loading || undefined">
      <header class="oxa-panel-head">
        <div>
          <h3>{{ t('dashboard.modelDistribution') }}</h3>
          <p>{{ t('dashboard.modelDistributionHint') }}</p>
        </div>
        <div class="oxa-panel-tools min-w-0 flex-wrap">
          <DateRangePicker quiet :start-date="startDate" :end-date="endDate" @update:startDate="$emit('update:startDate', $event)" @update:endDate="$emit('update:endDate', $event)" @change="$emit('dateRangeChange', $event)" />
          <button type="button" class="oxa-icon-btn" :disabled="loading" :aria-label="t('common.refresh')" @click="$emit('refresh')">
            <Icon name="refresh" size="sm" />
          </button>
        </div>
      </header>
      <div v-if="modelData" class="oxa-model oxa-chart-fill">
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
      <div v-else-if="loading" class="oxa-chart-loading oxa-chart-fill"><LoadingSpinner size="md" /></div>
      <div v-else class="oxa-chart-fill"><ChartFrame :caption="chartStatus" :error="loadError" /></div>
    </section>

    <section class="card oxa-panel oxa-slot-trend" :aria-busy="loading || undefined">
      <header class="oxa-panel-head">
        <div>
          <h3>{{ t('dashboard.tokenUsageTrend') }}</h3>
          <p>{{ t('dashboard.tokenTrendHint') }}</p>
        </div>
          <SegmentedControl
            control="radio"
            :model-value="granularity"
            :options="granularityOptions"
            :aria-label="t('dashboard.granularity')"
            @update:model-value="setGranularity($event as 'day' | 'hour')"
          />
      </header>
      <TokenUsageTrend v-if="trend.length" class="oxa-chart-fill" bare :trend-data="trend" :loading="loading" />
      <div v-else-if="loading" class="oxa-chart-loading oxa-chart-fill"><LoadingSpinner size="md" /></div>
      <div v-else class="oxa-chart-fill"><ChartFrame :caption="chartStatus" :error="loadError" /></div>
    </section>
    <p v-if="loadError && modelData && trend.length" class="col-span-full text-sm text-red-700 dark:text-red-400" role="alert">
      {{ chartStatus }}
    </p>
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
import { formatNumberLocaleString as formatNumber, formatTokensK as formatTokens, formatUSD } from '@/utils/format'
import { Chart as ChartJS, ArcElement, Tooltip } from 'chart.js'

ChartJS.register(ArcElement, Tooltip)

const props = defineProps<{
  loading: boolean
  loadError?: boolean
  startDate: string
  endDate: string
  granularity: string
  trend: TrendDataPoint[]
  models: ModelStat[]
}>()
const emit = defineEmits(['update:startDate', 'update:endDate', 'update:granularity', 'dateRangeChange', 'granularityChange', 'refresh'])
const { t } = useI18n()

const chartStatus = computed(() => t(props.loadError ? 'dashboard.loadFailed' : 'dashboard.noDataAvailable'))

const granularityOptions = computed(() => [
  { value: 'day', label: t('dashboard.day') },
  { value: 'hour', label: t('dashboard.hour') },
])

const setGranularity = (value: string) => {
  if (value === props.granularity) return
  emit('update:granularity', value)
  emit('granularityChange')
}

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
        label: (context: any) => `${context.label}: ${formatTokens(context.parsed)} ${t('dashboard.tokens')}`
      }
    }
  }
}
</script>
