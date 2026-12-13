<template>
  <!-- 内嵌行模式：直接输出父 <tbody> 的原生 <tr>，确保各数值列与父表严格共享同一套列宽与左右边距 -->
  <template v-if="inlineRows">
    <tr v-if="loading" class="oxa-dist-subrow bg-[var(--oxa-well)]">
      <td :colspan="colspan" class="py-3 text-center">
        <div class="flex items-center justify-center">
          <LoadingSpinner />
        </div>
      </td>
    </tr>
    <tr v-else-if="items.length === 0" class="oxa-dist-subrow bg-[var(--oxa-well)]">
      <td :colspan="colspan" class="py-2 text-center text-xs text-[color:var(--oxa-caption)]">
        {{ t('admin.dashboard.noDataAvailable') }}
      </td>
    </tr>
    <template v-else>
      <tr
        v-for="user in items"
        :key="user.user_id"
        class="oxa-dist-subrow border-t border-[#f0f0f2] bg-[var(--oxa-well)] dark:border-[#2b2c36]/60"
      >
        <td class="max-w-[200px] py-1.5 text-[#121537] dark:text-[#d5dbe6]" :title="user.email">
          <span class="inline-flex max-w-full items-center gap-2 pl-4">
            <span class="h-1.5 w-1.5 shrink-0 rounded-full bg-current opacity-35" aria-hidden="true"></span>
            <span class="truncate">{{ user.email || `User #${user.user_id}` }}</span>
          </span>
        </td>
        <td class="py-1.5 text-right tabular-nums text-[#5f6276] dark:text-[#a2a5b5]">
          {{ user.requests.toLocaleString() }}
        </td>
        <td class="py-1.5 text-right tabular-nums text-[#5f6276] dark:text-[#a2a5b5]">
          {{ formatTokens(user.total_tokens) }}
        </td>
        <td class="py-1.5 text-right font-medium tabular-nums text-[#121537] dark:text-white">
          {{ formatCost(user.actual_cost) }}
        </td>
        <td v-if="showAccountCost" class="py-1.5 text-right tabular-nums text-[#5f6276] dark:text-[#a2a5b5]">
          {{ formatCost(user.account_cost) }}
        </td>
        <td class="py-1.5 text-right tabular-nums text-[color:var(--oxa-caption)]">
          {{ formatCost(user.cost) }}
        </td>
      </tr>
    </template>
  </template>

  <!-- 独立子表模式（用于带独立表头的条形分布展开区域） -->
  <div v-else class="bg-[var(--oxa-well)]">
    <div v-if="loading" class="flex items-center justify-center py-3">
      <LoadingSpinner />
    </div>
    <div v-else-if="items.length === 0" class="py-2 text-center text-xs text-[color:var(--oxa-caption)]">
      {{ t('admin.dashboard.noDataAvailable') }}
    </div>
    <div v-else class="overflow-x-auto">
      <table class="w-full text-xs" :class="{ 'min-w-[480px]': showHeader }">
        <thead v-if="showHeader">
          <tr class="border-b border-[#e5e6ee] text-[11px] text-[#7f8297] dark:border-[#2b2c36]">
            <th scope="col" class="px-3 py-2 text-left font-medium">{{ t('usage.distribution.user') }}</th>
            <th scope="col" class="py-2 text-right font-medium">{{ t('admin.dashboard.requests') }}</th>
            <th scope="col" class="py-2 text-right font-medium">{{ t('admin.dashboard.tokens') }}</th>
            <th scope="col" class="py-2 text-right font-medium">{{ t('admin.dashboard.actual') }}</th>
            <th v-if="showAccountCost" scope="col" class="py-2 text-right font-medium">{{ t('usage.accountCost') }}</th>
            <th scope="col" class="px-3 py-2 text-right font-medium">{{ t('admin.dashboard.standard') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="user in items"
            :key="user.user_id"
            class="border-t border-[#f0f0f2] dark:border-[#2b2c36]/60"
          >
            <td class="max-w-[140px] truncate py-1.5 text-[#121537] dark:text-[#d5dbe6]" :class="showHeader ? 'pl-3' : 'pl-6'" :title="user.email">
              {{ user.email || `User #${user.user_id}` }}
            </td>
            <td class="py-1.5 text-right tabular-nums text-[#5f6276] dark:text-[#a2a5b5]">
              {{ user.requests.toLocaleString() }}
            </td>
            <td class="py-1.5 text-right tabular-nums text-[#5f6276] dark:text-[#a2a5b5]">
              {{ formatTokens(user.total_tokens) }}
            </td>
            <td class="py-1.5 text-right font-medium tabular-nums text-[#121537] dark:text-white">
              {{ formatCost(user.actual_cost) }}
            </td>
            <td v-if="showAccountCost" class="py-1.5 text-right tabular-nums text-[#5f6276] dark:text-[#a2a5b5]">
              {{ formatCost(user.account_cost) }}
            </td>
            <td class="py-1.5 pr-3 text-right tabular-nums text-[color:var(--oxa-caption)]">
              {{ formatCost(user.cost) }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { formatCompactUSD as formatCompact } from '@/utils/format'
import type { UserBreakdownItem } from '@/types'

const { t } = useI18n()

const props = withDefaults(defineProps<{
  items: UserBreakdownItem[]
  loading?: boolean
  showAccountCost?: boolean
  showHeader?: boolean
  /** 直接作为父表 <tbody> 的原生 <tr> 行渲染，保证列宽与父表像素级对齐 */
  inlineRows?: boolean
}>(), {
  loading: false,
  showAccountCost: true,
  showHeader: false,
  inlineRows: false,
})

const showAccountCost = computed(() => props.showAccountCost)
const colspan = computed(() => (showAccountCost.value ? 6 : 5))

const toFiniteNumber = (value: unknown): number => {
  const numberValue = Number(value)
  return Number.isFinite(numberValue) ? numberValue : 0
}

const formatTokens = (value: number): string => {
  if (value >= 1_000_000_000) return `${(value / 1_000_000_000).toFixed(2)}B`
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(2)}M`
  if (value >= 1_000) return `${(value / 1_000).toFixed(2)}K`
  return value.toLocaleString()
}

const formatCost = (value: number | null | undefined): string => {
  return formatCompact(toFiniteNumber(value))
}

</script>
