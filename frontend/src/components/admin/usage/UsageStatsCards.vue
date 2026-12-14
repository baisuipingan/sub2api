<template>
  <div class="oxa-usage-stats">
    <article class="card oxa-usage-stat">
      <p>{{ t('usage.totalRequests') }}</p>
      <strong>{{ stats?.total_requests?.toLocaleString() || '0' }}</strong>
      <small>{{ t('usage.inSelectedRange') }}</small>
    </article>
    <article class="card oxa-usage-stat">
      <p>{{ t('usage.totalTokens') }}</p>
      <strong>{{ formatTokens(stats?.total_tokens || 0) }}</strong>
      <small>
        <span>{{ t('usage.in') }}: {{ formatTokens(stats?.total_input_tokens || 0) }}</span>
        <span> / {{ t('usage.out') }}: {{ formatTokens(stats?.total_output_tokens || 0) }} / </span>
        <HelpTooltip width-class="w-56">
          <template #trigger>
            <span class="inline-flex cursor-help items-center gap-0.5">
              <span>{{ cacheLabel() }}: {{ formatTokens(stats?.total_cache_tokens || 0) }}</span>
            </span>
          </template>
          <span class="mb-2 block font-medium">{{ cacheDetailLabel() }}</span>
          <span class="flex items-center justify-between gap-3 text-gray-300">
            <span>{{ t('usage.cacheCreationTokensLabel') }}</span>
            <span class="tabular-nums">{{ formatTokens(stats?.total_cache_creation_tokens || 0) }}</span>
          </span>
          <span class="mt-1 flex items-center justify-between gap-3 text-gray-300">
            <span>{{ t('usage.cacheReadTokensLabel') }}</span>
            <span class="tabular-nums">{{ formatTokens(stats?.total_cache_read_tokens || 0) }}</span>
          </span>
        </HelpTooltip>
      </small>
    </article>
    <article class="card oxa-usage-stat is-cost">
      <p>{{ t('usage.totalCost') }}</p>
      <strong>{{ formatUSD(stats?.total_actual_cost || 0, 4) }}</strong>
      <small>
        <template v-if="showAccountCost && totalAccountCost != null">
          <span>
            {{ t('usage.accountCost') }}
            <span class="oxa-val-account-cost font-medium">{{ formatUSD(totalAccountCost, 4) }}</span>
          </span>
          <span> · </span>
        </template>
        <span>
          {{ t('usage.standardCost') }}
          <span :class="{ 'is-strike': strikeStandardCost }">{{ formatUSD(stats?.total_cost || 0, 4) }}</span>
        </span>
      </small>
    </article>
    <article class="card oxa-usage-stat">
      <p>{{ t('usage.avgDuration') }}</p>
      <strong :class="latencyTextClass">{{ formatDuration(stats?.average_duration_ms || 0) }}</strong>
    </article>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AdminUsageStatsResponse } from '@/api/admin/usage'
import type { UsageStatsResponse } from '@/types'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import { formatUSD, resolveLatencyTextClass } from '@/utils/format'

const props = withDefaults(defineProps<{
  stats: (AdminUsageStatsResponse | UsageStatsResponse) | null
  showAccountCost?: boolean
  strikeStandardCost?: boolean
}>(), {
  showAccountCost: true,
  strikeStandardCost: false,
})

const { t } = useI18n()

const totalAccountCost = computed(() => {
  const stats = props.stats as (AdminUsageStatsResponse & { total_account_cost?: number }) | null
  return stats?.total_account_cost ?? null
})
const showAccountCost = computed(() => props.showAccountCost)
const strikeStandardCost = computed(() => props.strikeStandardCost)
const latencyTextClass = computed(() => resolveLatencyTextClass(props.stats?.average_duration_ms))

const formatDuration = (ms: number) =>
  ms < 1000 ? `${ms.toFixed(0)}ms` : `${(ms / 1000).toFixed(2)}s`

const formatTokens = (value: number) => {
  if (value >= 1e9) return (value / 1e9).toFixed(2) + 'B'
  if (value >= 1e6) return (value / 1e6).toFixed(2) + 'M'
  if (value >= 1e3) return (value / 1e3).toFixed(2) + 'K'
  return value.toLocaleString()
}

const cacheLabel = () => t('usage.cacheTotal')
const cacheDetailLabel = () => t('usage.cacheBreakdown')
</script>
