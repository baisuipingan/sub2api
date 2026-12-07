<template>
  <div class="oxa-usage-page space-y-5" :aria-busy="loading" data-testid="workbench-overview">
    <div v-if="loading && !stats && !config" class="card flex min-h-[240px] items-center justify-center p-8">
      <LoadingSpinner />
    </div>

    <template v-else>
      <!-- 顶部 Bento 核心运营指标卡 -->
      <section class="card oxa-panel" aria-labelledby="workbench-storage-usage">
        <header class="oxa-panel-head">
          <div>
            <h3 id="workbench-storage-usage">{{ t('admin.workbench.overview.officeFiles') }}</h3>
            <p>{{ t('admin.workbench.overview.subtitle') }}</p>
          </div>
          <div class="oxa-panel-tools">
            <div class="wb-range-seg" role="group" :aria-label="t('admin.workbench.overview.trendTitle')">
              <button
                v-for="d in dayOptions"
                :key="d"
                type="button"
                class="wb-range-btn"
                :class="{ 'is-active': selectedDays === d }"
                :disabled="loading"
                @click="selectDays(d)"
              >
                {{ t('admin.workbench.overview.rangeDays', { days: d }) }}
              </button>
            </div>
            <button type="button" class="oxa-icon-btn" :disabled="loading" :aria-label="t('common.refresh')" @click="load">
              <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
            </button>
          </div>
        </header>

        <div class="wb-panel-body">
          <div class="wb-kpi-grid">
          <div class="wb-kpi-cell">
            <span class="wb-kpi-label">{{ t('admin.workbench.overview.activeUsers') }}</span>
            <strong class="wb-kpi-value">{{ stats ? stats.active_users.toLocaleString(locale) : '—' }}</strong>
            <span class="wb-kpi-sub">
              {{
                stats
                  ? t('admin.workbench.overview.conversationsSub', {
                      period: stats.period_conversations.toLocaleString(locale),
                      total: stats.total_conversations.toLocaleString(locale),
                    })
                  : '—'
              }}
            </span>
          </div>

          <div class="wb-kpi-cell">
            <span class="wb-kpi-label">{{ t('admin.workbench.overview.modelCalls') }}</span>
            <strong class="wb-kpi-value">{{ stats ? stats.model_calls.toLocaleString(locale) : '—' }}</strong>
            <span class="wb-kpi-sub">
              <template v-if="stats && successRate !== null">
                <span class="wb-dot" :class="successRate >= 95 ? 'is-on' : 'is-warn'" />
                {{ t('admin.workbench.overview.successRateSub', { rate: successRateText, failed: stats.model_failed }) }}
              </template>
              <template v-else-if="stats?.model_calls">{{ t('admin.workbench.overview.noFinalCalls') }}</template>
              <template v-else>{{ stats ? t('admin.workbench.overview.noCallsYet') : '—' }}</template>
            </span>
          </div>

          <div class="wb-kpi-cell">
            <span class="wb-kpi-label">{{ t('admin.workbench.overview.tokensAndCost') }}</span>
            <strong class="wb-kpi-value">{{ stats ? formatUsd(stats.total_cost_usd) : '—' }}</strong>
            <span class="wb-kpi-sub">
              {{
                stats
                  ? t('admin.workbench.overview.tokensBreakdown', {
                      tokens: formatCompactTokens(stats.total_tokens),
                      searchCost: formatUsd(stats.search_cost_usd),
                    })
                  : '—'
              }}
            </span>
          </div>

          <div class="wb-kpi-cell">
            <span class="wb-kpi-label">{{ t('admin.workbench.overview.fileStorage') }}</span>
            <strong class="wb-kpi-value">{{ stats ? formatBytes(stats.used_bytes, 1) : '—' }}</strong>
            <div class="wb-kpi-sub-row">
              <span class="wb-kpi-sub">{{ stats ? t('admin.workbench.overview.filesSummary', { count: stats.resource_count.toLocaleString(locale) }) : '—' }}</span>
              <RouterLink to="/admin/workbench/files" class="wb-kpi-link">{{ t('admin.workbench.overview.userFiles') }} →</RouterLink>
            </div>
          </div>
        </div>

          <p v-if="statsError" class="mt-4 text-sm text-red-600 dark:text-red-400" role="alert">
            {{ t('admin.workbench.overview.storageLoadFailed') }}
          </p>
        </div>
      </section>

      <!-- 中部数据洞察 Bento：按日趋势柱图 + 模型消耗分布 -->
      <div class="grid grid-cols-1 gap-5 lg:grid-cols-12">
        <section class="card oxa-panel lg:col-span-7">
          <header class="oxa-panel-head">
            <div>
              <h3>{{ t('admin.workbench.overview.trendTitle') }}</h3>
              <p>{{ hoveredPointSummary || t('admin.workbench.overview.trendSubtitle') }}</p>
            </div>
            <div class="wb-range-seg" role="group">
              <button
                v-for="m in metricOptions"
                :key="m.key"
                type="button"
                class="wb-range-btn"
                :class="{ 'is-active': selectedMetric === m.key }"
                @click="selectedMetric = m.key"
              >
                {{ t(`admin.workbench.overview.${m.label}`) }}
              </button>
            </div>
          </header>

          <div class="wb-panel-body">
            <div v-if="!hasTrendActivity" class="wb-chart-empty">
              <Icon name="chart" size="lg" class="opacity-40" />
              <p>{{ t('admin.workbench.overview.trendEmpty') }}</p>
            </div>

            <div v-else class="wb-chart-wrap" @mouseleave="hoveredIndex = -1">
              <div class="wb-chart-grid">
                <div v-for="(tick, idx) in yAxisTicks" :key="idx" class="wb-chart-gridline">
                  <span class="wb-chart-y">{{ tick }}</span>
                </div>
              </div>
              <div class="wb-chart-bars" :style="{ '--bar-count': String(trendBars.length) }">
                <div
                  v-for="(bar, idx) in trendBars"
                  :key="bar.date"
                  class="wb-bar-col"
                  :class="{ 'is-hovered': hoveredIndex === idx }"
                  @mouseenter="hoveredIndex = idx"
                >
                  <div class="wb-bar-track">
                    <div
                      class="wb-bar-fill"
                      :class="{ 'is-zero': bar.value === 0 }"
                      :style="{ height: `${bar.heightPct}%` }"
                    >
                      <span
                        v-if="selectedMetric === 'calls' && bar.failed > 0"
                        class="wb-bar-fail-cap"
                        :style="{ height: `${bar.failedPct}%` }"
                      />
                    </div>
                  </div>
                  <span class="wb-bar-label" :class="{ 'is-hidden': !bar.showLabel }">{{ bar.shortDate }}</span>
                </div>
              </div>
            </div>

            <div v-if="hasTrendActivity || (stats && (stats.search_calls > 0 || stats.search_failed > 0))" class="wb-trend-foot">
              <div v-if="hasTrendActivity && selectedMetric === 'calls'" class="wb-trend-legend">
                <span class="wb-legend-item">
                  <span class="wb-legend-dot is-blue" />
                  {{ t('admin.workbench.overview.legendSuccess') }}
                </span>
                <span class="wb-legend-item">
                  <span class="wb-legend-dot is-amber" />
                  {{ t('admin.workbench.overview.legendFailed') }}
                </span>
              </div>
              <span v-if="stats && (stats.search_calls > 0 || stats.search_failed > 0)" class="wb-foot-chip">
                <Icon name="search" size="xs" />
                {{ t('admin.workbench.overview.searchCallsSub', { calls: stats.search_calls, failed: stats.search_failed }) }}
              </span>
            </div>
          </div>
        </section>

        <section class="card oxa-panel lg:col-span-5">
          <header class="oxa-panel-head">
            <div>
              <h3>{{ t('admin.workbench.overview.modelDistTitle') }}</h3>
              <p>{{ t('admin.workbench.overview.modelDistSubtitle') }}</p>
            </div>
            <span v-if="config" class="wb-meta-badge">
              {{ t('admin.workbench.overview.configuredModels') }} · {{ config.models.length }}
            </span>
          </header>

          <div class="wb-panel-body">
            <div v-if="!stats || stats.top_models.length === 0" class="wb-chart-empty">
              <Icon name="cpu" size="lg" class="opacity-40" />
              <p>{{ t('admin.workbench.overview.modelDistEmpty') }}</p>
            </div>

            <div v-else class="wb-model-list">
              <div v-for="(item, idx) in stats.top_models" :key="item.model" class="wb-model-row">
                <div class="wb-model-head">
                  <div class="wb-model-name-wrap">
                    <span class="wb-model-dot" :style="{ background: modelColor(idx) }" />
                    <span class="wb-model-name" :title="item.model">{{ item.model }}</span>
                  </div>
                  <div class="wb-model-metrics">
                    <span class="wb-model-req">{{ item.requests.toLocaleString(locale) }}</span>
                    <span class="wb-model-tok">{{ formatCompactTokens(item.tokens) }}</span>
                    <strong class="wb-model-cost">{{ formatUsd(item.cost_usd) }}</strong>
                  </div>
                </div>
                <div class="wb-model-bar-track">
                  <div
                    class="wb-model-bar-fill"
                    :style="{ width: `${Math.max(4, Math.min(100, item.share))}%`, background: modelColor(idx) }"
                  />
                </div>
              </div>
            </div>
          </div>
        </section>
      </div>

      <!-- 底部双栏 Bento：能力模块矩阵 + 快捷管理 -->
      <div class="grid grid-cols-1 gap-5 lg:grid-cols-12">
        <section class="card oxa-panel lg:col-span-7">
          <header class="oxa-panel-head">
            <div>
              <h3>{{ t('admin.workbench.overview.capabilitiesTitle') }}</h3>
              <p>
                {{
                  config?.default_model_id
                    ? t('admin.workbench.overview.defaultModel', { model: config.default_model_id })
                    : t('admin.workbench.overview.capabilitiesSubtitle')
                }}
              </p>
            </div>
            <div class="oxa-panel-tools">
              <span v-if="config" class="wb-meta-badge">
                {{ enabledFeatureCount }} / {{ featureRows.length }}
              </span>
              <RouterLink to="/admin/workbench/settings" class="oxa-filter-btn">
                {{ t('admin.workbench.overview.configureAction') }}
              </RouterLink>
            </div>
          </header>

          <div class="wb-panel-body">
            <div class="wb-cap-list">
              <div v-for="item in featureRows" :key="item.key" class="wb-cap-row">
                <div class="wb-cap-icon" :class="item.enabled ? 'is-on' : 'is-off'">
                  <Icon :name="item.icon" size="sm" />
                </div>
                <div class="wb-cap-info">
                  <strong>{{ t(`admin.workbenchSettings.${item.label}`) }}</strong>
                  <p>{{ t(`admin.workbenchSettings.${item.hint}`) }}</p>
                </div>
                <span class="wb-cap-pill" :class="item.enabled ? 'is-on' : 'is-off'">
                  <span class="wb-dot" :class="item.enabled ? 'is-on' : 'is-off'" />
                  {{ item.enabled ? t('admin.workbench.overview.statusOn') : t('admin.workbench.overview.statusOff') }}
                </span>
              </div>
            </div>
          </div>
        </section>

        <section class="card oxa-panel lg:col-span-5">
          <header class="oxa-panel-head">
            <div>
              <h3>{{ t('admin.workbench.overview.quickActionsTitle') }}</h3>
              <p>{{ t('admin.workbench.overview.quickActionsSubtitle') }}</p>
            </div>
          </header>

          <div class="wb-panel-body">
            <div class="wb-qa-list">
              <RouterLink to="/admin/workbench/chat" class="oxa-list-row wb-qa-row">
                <span class="wb-qa-icon is-blue"><TicketSupportIcon class="h-5 w-5" /></span>
                <span class="wb-qa-body">
                  <strong>{{ t('nav.workbenchAdminConversations') }}</strong>
                  <small>{{ t('admin.workbench.overview.actionConversationsDesc') }}</small>
                </span>
                <Icon name="chevronRight" size="sm" class="qa-tile-arrow" />
              </RouterLink>

              <RouterLink to="/admin/workbench/files" class="oxa-list-row wb-qa-row">
                <span class="wb-qa-icon is-emerald"><FolderIcon class="h-5 w-5" /></span>
                <span class="wb-qa-body">
                  <strong>{{ t('nav.workbenchAdminFiles') }}</strong>
                  <small>{{ t('admin.workbench.overview.actionFilesDesc') }}</small>
                </span>
                <Icon name="chevronRight" size="sm" class="qa-tile-arrow" />
              </RouterLink>

              <RouterLink to="/admin/workbench/settings" class="oxa-list-row wb-qa-row">
                <span class="wb-qa-icon is-violet"><CogIcon class="h-5 w-5" /></span>
                <span class="wb-qa-body">
                  <strong>{{ t('nav.workbenchSettings') }}</strong>
                  <small>{{ t('admin.workbench.overview.actionSettingsDesc') }}</small>
                </span>
                <Icon name="chevronRight" size="sm" class="qa-tile-arrow" />
              </RouterLink>
            </div>
          </div>
        </section>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  getWorkbenchConfig,
  getWorkbenchStats,
  type WorkbenchAdminStats,
  type WorkbenchConfig,
} from '@/api/admin/workbench'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import { CogIcon, FolderIcon, TicketSupportIcon } from '@/components/icons/OxaDuotoneIcons'
import { formatBytes } from '@/utils/format'

type FeatureIconName = 'chat' | 'globe' | 'folder' | 'document' | 'search'

const { t, locale } = useI18n()
const loading = ref(false)
const statsError = ref(false)
const stats = ref<WorkbenchAdminStats | null>(null)
const config = ref<WorkbenchConfig | null>(null)

const dayOptions = [7, 14, 30] as const
const selectedDays = ref<(typeof dayOptions)[number]>(7)

type MetricKey = 'calls' | 'tokens' | 'cost'
const metricOptions: { key: MetricKey; label: string }[] = [
  { key: 'calls', label: 'metricCalls' },
  { key: 'tokens', label: 'metricTokens' },
  { key: 'cost', label: 'metricCost' },
]
const selectedMetric = ref<MetricKey>('calls')
const hoveredIndex = ref(-1)

let request: AbortController | null = null

const modelPalette = ['#3478f6', '#22c55e', '#8b5cf6', '#f59e0b', '#06b6d4', '#ec4899', '#ef4444', '#64748b']
function modelColor(idx: number) {
  return modelPalette[idx % modelPalette.length]
}

const featureRows = computed(() => {
  const c = config.value
  const items: { key: string; label: string; hint: string; icon: FeatureIconName; enabled: boolean }[] = [
    { key: 'chat_enabled', label: 'chatEnabled', hint: 'chatHint', icon: 'chat', enabled: !!c?.chat_enabled },
    { key: 'browser_native_enabled', label: 'browserNativeEnabled', hint: 'browserNativeHint', icon: 'globe', enabled: !!c?.browser_native_enabled },
    { key: 'files_enabled', label: 'filesEnabled', hint: 'filesHint', icon: 'folder', enabled: !!c?.files_enabled },
    { key: 'office_enabled', label: 'officeEnabled', hint: 'officeHint', icon: 'document', enabled: !!c?.office_enabled },
    { key: 'search_enabled', label: 'searchEnabled', hint: 'searchHint', icon: 'search', enabled: !!c?.search_enabled },
  ]
  return items
})

const enabledFeatureCount = computed(() => featureRows.value.filter((f) => f.enabled).length)

const successRate = computed(() => {
  const s = stats.value
  if (!s || s.model_succeeded + s.model_failed === 0) return null
  return (s.model_succeeded / (s.model_succeeded + s.model_failed)) * 100
})

const successRateText = computed(() => {
  const rate = successRate.value
  return rate === 100 ? '100' : (rate?.toFixed(1) ?? '')
})

function metricValueOf(point: WorkbenchAdminStats['daily_trend'][number], metric: MetricKey) {
  if (metric === 'tokens') return point.tokens
  if (metric === 'cost') return point.cost_usd
  return point.model_calls + point.search_calls
}

const maxTrendValue = computed(() => {
  const points = stats.value?.daily_trend ?? []
  let maxVal = 0
  for (const p of points) {
    const v = metricValueOf(p, selectedMetric.value)
    if (v > maxVal) maxVal = v
  }
  return maxVal
})

const hasTrendActivity = computed(() => maxTrendValue.value > 0)

const trendBars = computed(() => {
  const points = stats.value?.daily_trend ?? []
  const maxVal = maxTrendValue.value || 1
  const stride = points.length > 16 ? 5 : points.length > 9 ? 2 : 1
  return points.map((p, idx) => {
    const value = metricValueOf(p, selectedMetric.value)
    const pct = value > 0 ? Math.max(6, Math.round((value / maxVal) * 100)) : 2
    const failedPct = value > 0 && p.failed_calls > 0 ? Math.min(100, Math.max(12, Math.round((p.failed_calls / value) * 100))) : 0
    const showLabel = idx === 0 || idx === points.length - 1 || idx % stride === 0
    return {
      date: p.date,
      shortDate: p.date.slice(5),
      value,
      failed: p.failed_calls,
      failedPct,
      conversations: p.conversations,
      heightPct: pct,
      showLabel,
      raw: p,
    }
  })
})

const yAxisTicks = computed(() => {
  const maxVal = maxTrendValue.value
  if (maxVal <= 0) return ['0', '0', '0']
  const mid = maxVal / 2
  const fmt = (v: number) => {
    if (selectedMetric.value === 'cost') return formatUsd(v)
    if (selectedMetric.value === 'tokens') return formatCompactTokens(Math.round(v))
    return Math.round(v).toLocaleString(locale.value)
  }
  return [fmt(maxVal), fmt(mid), '0']
})

const hoveredPointSummary = computed(() => {
  const idx = hoveredIndex.value
  if (idx < 0) return ''
  const bar = trendBars.value[idx]
  if (!bar) return ''
  const p = bar.raw
  const failText = p.failed_calls > 0 ? `（${t('admin.workbench.overview.hoverFailedNote', { failed: p.failed_calls })}）` : ''
  return `${p.date} · ${p.model_calls + p.search_calls} ${t('admin.workbench.overview.colRequests')}${failText} · ${formatCompactTokens(p.tokens)} Token · ${formatUsd(p.cost_usd)}`
})

function formatUsd(amount: number) {
  if (!Number.isFinite(amount) || amount <= 0) return '$0.00'
  if (amount < 0.01) return `$${amount.toFixed(4)}`
  return `$${amount.toFixed(2)}`
}

function formatCompactTokens(tokens: number) {
  if (!Number.isFinite(tokens) || tokens <= 0) return '0'
  if (tokens >= 1_000_000) return `${(tokens / 1_000_000).toFixed(2)}M`
  if (tokens >= 1_000) return `${(tokens / 1_000).toFixed(1)}K`
  return tokens.toLocaleString(locale.value)
}

function selectDays(days: (typeof dayOptions)[number]) {
  if (selectedDays.value === days) return
  selectedDays.value = days
  stats.value = null
  hoveredIndex.value = -1
  void load()
}

async function load() {
  request?.abort()
  const controller = new AbortController()
  request = controller
  loading.value = true
  statsError.value = false
  try {
    const [statsRes, cfgRes] = await Promise.allSettled([
      getWorkbenchStats(selectedDays.value, controller.signal),
      getWorkbenchConfig(),
    ])
    if (controller.signal.aborted) return
    if (statsRes.status === 'fulfilled') {
      stats.value = statsRes.value
    } else {
      statsError.value = true
    }
    if (cfgRes.status === 'fulfilled') {
      config.value = cfgRes.value
    }
  } finally {
    if (request === controller) loading.value = false
  }
}

onMounted(load)
onBeforeUnmount(() => request?.abort())
</script>

<style scoped>
/* 面板统一内边距，与 .oxa-panel-head (padding: 22px 32px) 严格左右对齐 */
.wb-panel-body {
  padding: 0 32px 24px;
}

/* 时间范围与指标凹槽分段切换器 */
.wb-range-seg {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 3px;
  border-radius: 11px;
  background: #f1f5f9;
  border: 1px solid #e2e8f0;
}

.dark .wb-range-seg {
  background: #0d0d14;
  border-color: rgba(255, 255, 255, 0.06);
}

.wb-range-btn {
  padding: 5px 11px;
  border-radius: 8px;
  font-size: 12px;
  font-weight: 500;
  color: #64748b;
  transition: background-color 150ms ease, color 150ms ease, box-shadow 150ms ease;
  white-space: nowrap;
}

.wb-range-btn:hover:not(.is-active) {
  color: #0f172a;
}

.wb-range-btn.is-active {
  background: #ffffff;
  color: #0f172a;
  font-weight: 600;
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.08);
}

.dark .wb-range-btn {
  color: #8c90a8;
}

.dark .wb-range-btn:hover:not(.is-active) {
  color: #f3f4f8;
}

.dark .wb-range-btn.is-active {
  background: #1f2030;
  color: #ffffff;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.3);
}

.wb-meta-badge {
  display: inline-flex;
  align-items: center;
  padding: 4px 10px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  background: #f1f5f9;
  color: #475569;
  white-space: nowrap;
}

.dark .wb-meta-badge {
  background: #1f2030;
  color: #cbd5e1;
}

/* 顶部四格 KPI Bento 网格 */
.wb-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
}

.wb-kpi-cell {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 16px 18px;
  border-radius: 14px;
  background: #f8fafc;
  border: 1px solid #eef0f5;
  min-width: 0;
  transition: border-color 150ms ease, background-color 150ms ease;
}

.wb-kpi-cell:hover {
  border-color: #dce3ee;
}

.dark .wb-kpi-cell {
  background: #1a1b28;
  border-color: rgba(255, 255, 255, 0.06);
}

.dark .wb-kpi-cell:hover {
  border-color: rgba(255, 255, 255, 0.12);
}

.wb-kpi-label {
  font-size: 12px;
  font-weight: 500;
  color: #64748b;
}

.dark .wb-kpi-label {
  color: #8c90a8;
}

.wb-kpi-value {
  font-size: 26px;
  font-weight: 700;
  letter-spacing: -0.02em;
  line-height: 1.15;
  color: #0f172a;
  font-variant-numeric: tabular-nums;
}

.dark .wb-kpi-value {
  color: #f8fafc;
}

.wb-kpi-sub-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.wb-kpi-sub {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: #64748b;
  min-width: 0;
}

.dark .wb-kpi-sub {
  color: #8c90a8;
}

.wb-kpi-link {
  font-size: 12px;
  font-weight: 600;
  color: #2563eb;
  white-space: nowrap;
}

.wb-kpi-link:hover {
  text-decoration: underline;
}

.dark .wb-kpi-link {
  color: #60a5fa;
}

/* 趋势柱图区域 */
.wb-chart-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  min-height: 210px;
  border-radius: 14px;
  background: #f8fafc;
  border: 1px dashed #e2e8f0;
  color: #64748b;
  font-size: 13px;
  text-align: center;
  padding: 24px;
}

.dark .wb-chart-empty {
  background: #141522;
  border-color: rgba(255, 255, 255, 0.08);
  color: #8c90a8;
}

.wb-chart-wrap {
  position: relative;
  height: 224px;
  padding: 12px 10px 26px 46px;
}

.wb-chart-grid {
  position: absolute;
  inset: 12px 0 26px 0;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  pointer-events: none;
}

.wb-chart-gridline {
  position: relative;
  border-top: 1px dashed rgba(148, 163, 184, 0.25);
}

.dark .wb-chart-gridline {
  border-top-color: rgba(255, 255, 255, 0.07);
}

.wb-chart-y {
  position: absolute;
  left: 0;
  top: -8px;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  color: #94a3b8;
  width: 42px;
  text-align: right;
  padding-right: 6px;
}

.dark .wb-chart-y {
  color: #646a82;
}

.wb-chart-bars {
  position: relative;
  z-index: 1;
  height: 100%;
  display: grid;
  grid-template-columns: repeat(var(--bar-count, 7), minmax(0, 1fr));
  gap: 6px;
  align-items: end;
}

.wb-bar-col {
  height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: flex-end;
  position: relative;
  cursor: pointer;
}

.wb-bar-track {
  width: 100%;
  max-width: 32px;
  height: 100%;
  display: flex;
  align-items: flex-end;
  justify-content: center;
}

.wb-bar-fill {
  position: relative;
  width: 100%;
  border-radius: 6px 6px 3px 3px;
  overflow: hidden;
  background: linear-gradient(180deg, #3b82f6 0%, #2563eb 100%);
  transition: height 260ms cubic-bezier(0.22, 1, 0.36, 1), opacity 150ms ease, filter 150ms ease;
}

.wb-bar-fail-cap {
  position: absolute;
  top: 0;
  left: 0;
  right: 0;
  min-height: 4px;
  background: linear-gradient(180deg, #fbbf24 0%, #f59e0b 100%);
}

.wb-bar-fill.is-zero {
  background: rgba(148, 163, 184, 0.22);
  border-radius: 3px;
}

.dark .wb-bar-fill.is-zero {
  background: rgba(255, 255, 255, 0.07);
}

.wb-bar-col.is-hovered .wb-bar-fill:not(.is-zero) {
  filter: brightness(1.15);
  box-shadow: 0 0 14px rgba(52, 120, 246, 0.35);
}

.wb-bar-label {
  position: absolute;
  bottom: -22px;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  color: #64748b;
  white-space: nowrap;
}

.dark .wb-bar-label {
  color: #7c819b;
}

.wb-bar-col:first-child .wb-bar-label {
  left: 0;
}

.wb-bar-col:last-child .wb-bar-label {
  right: 0;
}

.wb-bar-label.is-hidden {
  visibility: hidden;
}

.wb-bar-col.is-hovered .wb-bar-label {
  visibility: visible;
  color: #2563eb;
  font-weight: 600;
}

.dark .wb-bar-col.is-hovered .wb-bar-label {
  color: #60a5fa;
}

.wb-trend-foot {
  margin-top: 14px;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.wb-trend-legend {
  display: inline-flex;
  align-items: center;
  gap: 14px;
}

.wb-legend-item {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: #64748b;
}

.dark .wb-legend-item {
  color: #8c90a8;
}

.wb-legend-dot {
  width: 8px;
  height: 8px;
  border-radius: 999px;
}

.wb-legend-dot.is-blue {
  background: #3478f6;
}

.wb-legend-dot.is-amber {
  background: #f59e0b;
}

.wb-foot-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 10px;
  border-radius: 999px;
  font-size: 12px;
  color: #475569;
  background: #f1f5f9;
}

.dark .wb-foot-chip {
  color: #9ca3b8;
  background: #1a1b28;
}

/* 模型消耗分布列表 */
.wb-model-list {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.wb-model-row {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.wb-model-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  font-size: 13px;
}

.wb-model-name-wrap {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex: 1;
}

.wb-model-dot {
  width: 8px;
  height: 8px;
  border-radius: 999px;
  flex-shrink: 0;
}

.wb-model-name {
  font-weight: 600;
  color: #0f172a;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.dark .wb-model-name {
  color: #f1f5f9;
}

.wb-model-metrics {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-shrink: 0;
  font-variant-numeric: tabular-nums;
  font-size: 12px;
}

.wb-model-req,
.wb-model-tok {
  color: #64748b;
}

.dark .wb-model-req,
.dark .wb-model-tok {
  color: #8c90a8;
}

.wb-model-cost {
  color: #0f172a;
  font-weight: 600;
  min-width: 56px;
  text-align: right;
}

.dark .wb-model-cost {
  color: #f8fafc;
}

.wb-model-bar-track {
  height: 6px;
  border-radius: 999px;
  background: #eef2f6;
  overflow: hidden;
}

.dark .wb-model-bar-track {
  background: #1f2030;
}

.wb-model-bar-fill {
  height: 100%;
  border-radius: 999px;
  transition: width 260ms ease;
}

/* 能力模块矩阵 */
.wb-cap-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.wb-cap-row {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 12px 14px;
  border-radius: 13px;
  background: #f8fafc;
  border: 1px solid #eef0f5;
}

.dark .wb-cap-row {
  background: #1a1b28;
  border-color: rgba(255, 255, 255, 0.05);
}

.wb-cap-icon {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.wb-cap-icon.is-on {
  background: rgba(52, 120, 246, 0.12);
  color: #2563eb;
}

.dark .wb-cap-icon.is-on {
  background: rgba(52, 120, 246, 0.18);
  color: #60a5fa;
}

.wb-cap-icon.is-off {
  background: rgba(148, 163, 184, 0.12);
  color: #94a3b8;
}

.wb-cap-info {
  flex: 1;
  min-width: 0;
}

.wb-cap-info strong {
  display: block;
  font-size: 13.5px;
  font-weight: 600;
  color: #0f172a;
}

.dark .wb-cap-info strong {
  color: #f3f4f8;
}

.wb-cap-info p {
  margin: 2px 0 0;
  font-size: 12px;
  color: #64748b;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.dark .wb-cap-info p {
  color: #8c90a8;
}

.wb-cap-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 10px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 600;
  flex-shrink: 0;
}

.wb-cap-pill.is-on {
  background: rgba(16, 185, 129, 0.12);
  color: #059669;
}

.dark .wb-cap-pill.is-on {
  background: rgba(16, 185, 129, 0.16);
  color: #34d399;
}

.wb-cap-pill.is-off {
  background: rgba(148, 163, 184, 0.14);
  color: #64748b;
}

.dark .wb-cap-pill.is-off {
  background: rgba(148, 163, 184, 0.12);
  color: #8c90a8;
}

.wb-dot {
  width: 6px;
  height: 6px;
  border-radius: 999px;
  flex-shrink: 0;
}

.wb-dot.is-on {
  background: #10b981;
}

.wb-dot.is-warn {
  background: #f59e0b;
}

.wb-dot.is-off {
  background: #94a3b8;
}

/* 快捷管理列表 */
.wb-qa-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.wb-qa-row {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 14px 16px;
  text-decoration: none;
}

.wb-qa-icon {
  width: 40px;
  height: 40px;
  border-radius: 12px;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.wb-qa-icon.is-blue {
  background: rgba(52, 120, 246, 0.12);
  color: #2563eb;
}

.dark .wb-qa-icon.is-blue {
  background: rgba(52, 120, 246, 0.18);
  color: #60a5fa;
}

.wb-qa-icon.is-emerald {
  background: rgba(16, 185, 129, 0.12);
  color: #059669;
}

.dark .wb-qa-icon.is-emerald {
  background: rgba(16, 185, 129, 0.18);
  color: #34d399;
}

.wb-qa-icon.is-violet {
  background: rgba(139, 92, 246, 0.12);
  color: #7c3aed;
}

.dark .wb-qa-icon.is-violet {
  background: rgba(139, 92, 246, 0.18);
  color: #a78bfa;
}

.wb-qa-body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.wb-qa-body strong {
  font-size: 14px;
  font-weight: 600;
  color: #0f172a;
}

.dark .wb-qa-body strong {
  color: #f3f4f8;
}

.wb-qa-body small {
  font-size: 12px;
  color: #64748b;
  line-height: 1.45;
}

.dark .wb-qa-body small {
  color: #8c90a8;
}

@media (max-width: 1024px) {
  .wb-kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 640px) {
  .wb-panel-body {
    padding: 0 16px 18px;
  }
}

@media (max-width: 560px) {
  .wb-kpi-grid {
    grid-template-columns: 1fr;
  }
}
</style>
