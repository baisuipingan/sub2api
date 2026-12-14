<template>
  <div class="card oxa-panel oxa-slot-metrics">
    <header class="oxa-panel-head">
      <div>
        <h3>{{ t('dashboard.overview') }}</h3>
        <p>{{ t('dashboard.overviewHint') }}</p>
      </div>
    </header>
    <dl class="oxa-stats">
      <div v-if="!isSimple" class="oxa-metric">
        <dd><strong>{{ formatBalance(balance) }}</strong></dd>
        <dt>{{ t('dashboard.balance') }}</dt>
      </div>
      <div class="oxa-metric">
        <dd>
          <strong>{{ stats?.total_api_keys || 0 }}</strong>
          <span class="oxa-kpi-pill is-good mt-0.5">{{ stats?.active_api_keys || 0 }} {{ t('common.active') }}</span>
        </dd>
        <dt>{{ t('dashboard.apiKeys') }}</dt>
      </div>
      <div class="oxa-metric">
        <dd>
          <strong>{{ stats?.today_requests || 0 }}</strong>
          <small>{{ t('common.total') }} {{ formatNumber(stats?.total_requests || 0) }}</small>
        </dd>
        <dt>{{ t('dashboard.todayRequests') }}</dt>
      </div>
      <div class="oxa-metric">
        <dd>
          <strong class="oxa-val-cost" :title="t('dashboard.actual')">{{ formatCost(stats?.today_actual_cost || 0) }}</strong>
          <small :title="t('dashboard.standard')">{{ t('common.total') }} {{ formatCost(stats?.total_actual_cost || 0) }}</small>
        </dd>
        <dt>{{ t('dashboard.todayCost') }}</dt>
      </div>
    </dl>
  </div>

  <div class="card oxa-panel oxa-slot-metrics-b">
    <header class="oxa-panel-head">
      <div>
        <h3>{{ t('dashboard.usageBoard') }}</h3>
        <p>{{ t('dashboard.usageBoardHint') }}</p>
      </div>
    </header>
    <dl class="oxa-stats">
      <div class="oxa-metric">
        <dd>
          <strong>{{ formatTokens(stats?.today_tokens || 0) }}</strong>
          <small>{{ t('dashboard.input') }} {{ formatTokens(stats?.today_input_tokens || 0) }} / {{ t('dashboard.output') }} {{ formatTokens(stats?.today_output_tokens || 0) }}</small>
        </dd>
        <dt>{{ t('dashboard.todayTokens') }}</dt>
      </div>
      <div class="oxa-metric">
        <dd>
          <strong>{{ formatTokens(stats?.total_tokens || 0) }}</strong>
          <small>{{ t('dashboard.input') }} {{ formatTokens(stats?.total_input_tokens || 0) }} / {{ t('dashboard.output') }} {{ formatTokens(stats?.total_output_tokens || 0) }}</small>
        </dd>
        <dt>{{ t('dashboard.totalTokens') }}</dt>
      </div>
      <div class="oxa-metric">
        <dd>
          <strong>{{ formatTokens(stats?.rpm || 0) }} <span>RPM</span> / {{ formatTokens(stats?.tpm || 0) }} <span>TPM</span></strong>
        </dd>
        <dt>{{ t('dashboard.performance') }}</dt>
      </div>
      <div class="oxa-metric">
        <dd><strong :class="latencyTextClass">{{ formatDuration(stats?.average_duration_ms || 0) }}</strong></dd>
        <dt>{{ t('dashboard.avgResponse') }}</dt>
      </div>
    </dl>
  </div>

  <!-- Row 3: Per-platform breakdown（对齐 OxaPay 扁平嵌套卡与克制细进度条） -->
  <div v-if="!isSimple && !hidePlatformBreakdown && platformCards.length > 0" class="card oxa-panel oxa-slot-platforms">
    <div class="mb-4 flex items-center justify-between">
      <h3 class="text-[16px] font-semibold text-[#121537] dark:text-white">{{ t('dashboard.platformBreakdown') }}</h3>
      <span class="text-xs text-[#7f8297]">
        {{ t('dashboard.platformCount', { count: platformCount }) }}
      </span>
    </div>
    <div class="grid grid-cols-[repeat(auto-fit,minmax(200px,1fr))] gap-3.5">
      <div
        v-for="item in platformCards"
        :key="item.platform"
        data-testid="platform-card"
        :data-platform="item.platform"
        :class="[
          'min-w-0 rounded-[12px] p-4 transition-colors',
          item.isOther
            ? 'border border-dashed border-[#d5dbe6] bg-[#f7f9fc] dark:border-[#323347] dark:bg-[#1e1e2c]/60'
            : 'border border-[#f0f0f2] bg-[#f7f9fc] dark:border-[#2b2c36] dark:bg-[#1e1e2c]'
        ]"
      >
        <div class="flex items-center justify-between gap-2">
          <span class="min-w-0 truncate text-sm font-semibold text-[#121537] dark:text-white">
            {{ item.isOther ? t('dashboard.platformOther') : platformLabel(item.platform) }}
          </span>
          <span class="shrink-0 font-mono text-sm font-semibold tabular-nums text-[#121537] dark:text-white" :title="t('dashboard.actual')">
            {{ formatCost(item.total_actual_cost) }}
          </span>
        </div>
        <div class="mt-2.5 space-y-1.5 text-xs">
          <div class="flex items-center justify-between gap-2">
            <span class="text-[#7f8297]">{{ t('dashboard.todayCost') }}</span>
            <span class="shrink-0 font-mono tabular-nums text-[#121537] dark:text-[#d5dbe6]">{{ formatCost(item.today_actual_cost) }}</span>
          </div>
          <div class="flex items-center justify-between gap-2">
            <span class="text-[#7f8297]">{{ t('dashboard.requests') }}</span>
            <span class="shrink-0 font-mono tabular-nums text-[#5f6276] dark:text-[#a2a5b5]">
              {{ item.total_requests > 0 ? formatNumber(item.total_requests) : '-' }}
            </span>
          </div>
          <div class="flex items-center justify-between gap-2">
            <span class="text-[#7f8297]">{{ t('dashboard.tokens') }}</span>
            <span class="shrink-0 font-mono tabular-nums text-[#5f6276] dark:text-[#a2a5b5]">
              {{ item.total_tokens > 0 ? formatTokens(item.total_tokens) : '-' }}
            </span>
          </div>
        </div>

        <!-- Quota 区：仅当 quota 配置存在、非 __other__ 且至少有一个窗口配了 limit 时显示 -->
        <div v-if="hasAnyLimit(item.quota) && !item.isOther" class="mt-3 space-y-1.5 border-t border-[#e5e6ee] pt-2.5 dark:border-[#2b2c36]">
          <p class="text-[11px] font-medium text-[color:var(--oxa-caption)]">
            {{ t('dashboard.platformQuota.title') }}
          </p>
          <template v-for="w in (['daily', 'weekly', 'monthly'] as const)" :key="w">
            <div v-if="quotaVal(item.quota, `${w}_limit_usd`) != null" class="space-y-1">
              <!-- limit=0：完全禁用 -->
              <template v-if="(quotaVal(item.quota, `${w}_limit_usd`) as number) === 0">
                <div class="flex items-center justify-between text-xs">
                  <span class="text-[#5f6276] dark:text-[#a2a5b5]">{{ t(`dashboard.platformQuota.${w}`) }}</span>
                  <span class="font-mono text-[#ca5252] dark:text-[#f87171]">{{ t('dashboard.platformQuota.disabled') }}</span>
                </div>
                <div class="h-1.5 w-full overflow-hidden rounded-full bg-[#e5e6ee] dark:bg-[#151520]">
                  <div class="h-full w-full rounded-full bg-[#ff3939]" />
                </div>
              </template>
              <!-- limit>0：正常用量进度条 -->
              <template v-else>
                <div class="flex items-center justify-between text-xs">
                  <span class="text-[#5f6276] dark:text-[#a2a5b5]">{{ t(`dashboard.platformQuota.${w}`) }}</span>
                  <span class="font-mono tabular-nums text-[#121537] dark:text-[#d5dbe6]">
                    {{ formatUsd((quotaVal(item.quota, `${w}_usage_usd`) as number) ?? 0) }} / {{ formatUsd(quotaVal(item.quota, `${w}_limit_usd`) as number) }}
                  </span>
                </div>
                <div class="h-1.5 w-full overflow-hidden rounded-full bg-[#e5e6ee] dark:bg-[#151520]">
                  <div
                    class="h-full rounded-full transition-all"
                    :class="quotaBarClass(calcPercent((quotaVal(item.quota, `${w}_usage_usd`) as number) ?? 0, quotaVal(item.quota, `${w}_limit_usd`) as number))"
                    :style="{ width: calcPercent((quotaVal(item.quota, `${w}_usage_usd`) as number) ?? 0, quotaVal(item.quota, `${w}_limit_usd`) as number) + '%' }"
                  />
                </div>
                <p v-if="quotaVal(item.quota, `${w}_window_resets_at`)" class="text-[10px] text-[color:var(--oxa-caption)]">
                  {{ t('dashboard.platformQuota.resetsAt', { time: formatResetTime(quotaVal(item.quota, `${w}_window_resets_at`) as string) }) }}
                </p>
              </template>
            </div>
          </template>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatUSD, resolveLatencyTextClass } from '@/utils/format'
import type { PlatformDashboardStats, UserDashboardStats as UserStatsType } from '@/api/usage'
import type { PlatformQuotaItem } from '@/types'

interface FusedPlatformCard {
  platform: string
  total_actual_cost: number
  today_actual_cost: number
  total_requests: number
  total_tokens: number
  isOther?: boolean
  quota?: PlatformQuotaItem
}

const props = defineProps<{
  stats: UserStatsType
  balance: number
  isSimple: boolean
  platformQuotas?: PlatformQuotaItem[] | null
  /** 首页预览等紧凑场景下可隐藏底部分平台拆分卡片 */
  hidePlatformBreakdown?: boolean
}>()
const { t } = useI18n()
const latencyTextClass = computed(() => resolveLatencyTextClass(props.stats?.average_duration_ms))

const PLATFORM_LABELS: Record<string, string> = {
  anthropic: 'Claude',
  openai: 'OpenAI',
  gemini: 'Gemini',
  antigravity: 'Antigravity',
  grok: 'Grok',
  kimi: 'Kimi',
  zhipu: 'Zhipu GLM',
  deepseek: 'DeepSeek',
  minimax: 'MiniMax',
  typesafe: 'TypeSafe / Jev',
}

const platformLabel = (p: string) => PLATFORM_LABELS[p] ?? p

// 处理"各平台之和 < 总值"的差值：后端按平台聚合时过滤了无法归属平台的行
// （group 与 account 都缺 platform）。这里把差值作为"其他"卡片显式展示，
// 避免 Row 1 总值与 Row 3 平台拆分加总对不上、用户困惑。
const OTHER_THRESHOLD = 0.0001
const platformCards = computed<FusedPlatformCard[]>(() => {
  // 建立 by_platform Map
  const byPlat = new Map<string, PlatformDashboardStats>()
  for (const item of props.stats?.by_platform ?? []) byPlat.set(item.platform, item)

  // 建立 quota Map。三档全空的记录不产生卡片，挂到卡片上也不渲染配额区。
  const byQuota = new Map<string, PlatformQuotaItem>()
  for (const q of props.platformQuotas ?? []) byQuota.set(q.platform, q)

  // 卡片集合 = 有用量的平台 ∪ 至少配置了一档限额的平台。
  // 三档全空的限额记录等价于不限额，不单独产生卡片。
  // 后端 by_platform / quota 接口均不会返回 platform='__other__'，
  // 无需显式排除；__other__ 由下方差值补差逻辑单独追加。
  const platforms = new Set<string>(byPlat.keys())
  for (const [platform, q] of byQuota) {
    if (hasAnyLimit(q)) platforms.add(platform)
  }

  const PLATFORM_ORDER = ['anthropic', 'openai', 'gemini', 'antigravity', 'grok', 'typesafe']
  const cards: FusedPlatformCard[] = []

  for (const p of platforms) {
    const stat = byPlat.get(p)
    cards.push({
      platform: p,
      total_actual_cost: stat?.total_actual_cost ?? 0,
      today_actual_cost: stat?.today_actual_cost ?? 0,
      total_requests: stat?.total_requests ?? 0,
      total_tokens: stat?.total_tokens ?? 0,
      quota: byQuota.get(p),
    })
  }

  // 排序：按 PLATFORM_ORDER，未知平台按名称排序
  cards.sort((a, b) => {
    const ai = PLATFORM_ORDER.indexOf(a.platform)
    const bi = PLATFORM_ORDER.indexOf(b.platform)
    if (ai === -1 && bi === -1) return a.platform.localeCompare(b.platform)
    if (ai === -1) return 1
    if (bi === -1) return -1
    return ai - bi
  })

  // __other__ 补差逻辑：只对 by_platform 有 usage 数据的总和计算
  const total = props.stats?.total_actual_cost ?? 0
  const today = props.stats?.today_actual_cost ?? 0
  const sumTotal = cards.reduce((s, c) => s + c.total_actual_cost, 0)
  const sumToday = cards.reduce((s, c) => s + c.today_actual_cost, 0)
  const diffTotal = Math.max(0, total - sumTotal)
  const diffToday = Math.max(0, today - sumToday)

  if (diffTotal > OTHER_THRESHOLD || diffToday > OTHER_THRESHOLD) {
    cards.push({
      platform: '__other__',
      total_actual_cost: diffTotal,
      today_actual_cost: diffToday,
      total_requests: 0,
      total_tokens: 0,
      isOther: true,
    })
  }

  return cards
})

// 标题右侧的平台计数 = 实际渲染的平台卡片数，不含"其他"差额卡。
const platformCount = computed(() => platformCards.value.filter((c) => !c.isOther).length)

// Quota helpers

type QuotaWindow = 'daily' | 'weekly' | 'monthly'
type QuotaField = `${QuotaWindow}_limit_usd` | `${QuotaWindow}_usage_usd` | `${QuotaWindow}_window_resets_at`

function quotaVal(q: PlatformQuotaItem | undefined, key: QuotaField): PlatformQuotaItem[QuotaField] {
  return q?.[key]
}

function hasAnyLimit(q: PlatformQuotaItem | undefined): boolean {
  if (!q) return false
  return q.daily_limit_usd != null || q.weekly_limit_usd != null || q.monthly_limit_usd != null
}

function calcPercent(usage: number, limit: number): number {
  if (!limit || limit <= 0) return 0
  return Math.min(100, Math.max(0, Math.round((usage / limit) * 100)))
}

function quotaBarClass(p: number): string {
  if (p >= 95) return 'bg-red-500'
  if (p >= 75) return 'bg-amber-500'
  return 'bg-green-500'
}

function formatResetTime(iso: string | null | undefined): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString(undefined, {
    month: 'numeric',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}

const formatBalance = (b: number) => formatUSD(b, 2)
const formatUsd = (n: number) => formatUSD(n, 2)
const formatNumber = (n: number) => n.toLocaleString()
const formatCost = (c: number) => formatUSD(c, 4)
const formatTokens = (t: number) => {
  if (t >= 1_000_000) return `${(t / 1_000_000).toFixed(1)}M`
  if (t >= 1000) return `${(t / 1000).toFixed(1)}K`
  return t.toString()
}
const formatDuration = (ms: number) => ms >= 1000 ? `${(ms / 1000).toFixed(2)}s` : `${ms.toFixed(0)}ms`
</script>
