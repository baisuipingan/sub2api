<template>
  <section class="card oxa-panel">
    <header class="oxa-panel-head">
      <div>
        <h3>{{ t('dashboard.recentUsage') }}</h3>
        <p>{{ t('dashboard.recentUsageHint') }}</p>
      </div>
      <router-link to="/usage" class="oxa-text-btn">{{ t('dashboard.viewAllUsage') }}</router-link>
    </header>

    <div v-if="loading" class="oxa-chart-loading">
      <LoadingSpinner size="md" />
    </div>
    <table v-else class="oxa-usage">
      <thead>
        <tr>
          <th>{{ t('dashboard.model') }}</th>
          <th>{{ t('dashboard.when') }}</th>
          <th>{{ t('dashboard.tokens') }}</th>
          <th>{{ t('dashboard.actual') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="data.length === 0">
          <td class="oxa-usage-empty" colspan="4">{{ t('dashboard.noUsageRecords') }}</td>
        </tr>
        <tr v-for="log in data" :key="log.id">
          <td class="is-name">{{ log.model }}</td>
          <td class="is-muted">{{ formatDateTime(log.created_at) }}</td>
          <td>{{ (log.input_tokens + log.output_tokens).toLocaleString() }}</td>
          <td class="is-accent">{{ formatCost(log.actual_cost) }}</td>
        </tr>
      </tbody>
    </table>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { formatDateTime } from '@/utils/format'
import { useBillingCurrency } from '@/composables/useBillingCurrency'
import type { UsageLog } from '@/types'

defineProps<{
  data: UsageLog[]
  loading: boolean
}>()
const { t } = useI18n()
const { formatUSD } = useBillingCurrency()
const formatCost = (c: number) => formatUSD(c, 4)
</script>
