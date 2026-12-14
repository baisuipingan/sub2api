<template>
  <!-- 首页控制台全景展示：锁定 1520x860 (16:9) 桌面画布并按容器宽度等比例整体缩放，确保 100% 缩放构图稳重齐整 -->
  <div
    ref="stageOuterRef"
    class="home-dash-outer relative w-full overflow-hidden rounded-2xl border border-[var(--oxa-border)] bg-[var(--oxa-bg)] text-left shadow-[0_24px_70px_-16px_rgba(18,21,55,0.16)] lg:rounded-[28px] dark:shadow-[0_28px_80px_-16px_rgba(0,0,0,0.75)]"
    :style="outerStyle"
  >
    <div
      class="home-dash-stage origin-top-left"
      :style="innerStyle"
    >
      <div class="home-dash-shell">
        <!-- 左栏：真实 AppSidebar 结构复刻（固定在 860px 内，保证左下角余额与头像完整可见） -->
        <aside class="flex h-full min-h-0 flex-col justify-between overflow-hidden border-r border-[var(--oxa-border)] bg-[var(--oxa-sidebar-bg)] p-4">
          <div>
            <!-- 站点标识（对齐普通用户侧真实侧边栏，不显示版本号） -->
            <div class="flex items-center gap-2.5 px-1.5 py-1.5">
              <div class="flex h-9 w-9 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-[var(--oxa-card)] p-1 shadow-sm ring-1 ring-black/5 dark:ring-white/10">
                <img :src="siteLogo || '/logo.svg'" alt="" class="h-full w-full object-contain" />
              </div>
              <div class="min-w-0 flex-1 truncate text-[15px] font-semibold tracking-tight text-[#121537] dark:text-white">
                {{ siteName }}
              </div>
            </div>

            <!-- 真实「控制台 | 工作台」双态切换器（样式展示） -->
            <div class="mt-4 grid grid-cols-2 rounded-xl border border-[var(--oxa-border)] bg-[var(--oxa-well)] p-1 text-[11px] font-medium">
              <div class="flex items-center justify-center gap-1 rounded-lg bg-[var(--oxa-card)] py-1.5 text-[#121537] shadow-sm dark:text-white">
                <Icon name="grid" size="xs" />
                <span>{{ t('home.flagship.mockup.modeConsole') }}</span>
              </div>
              <div class="flex items-center justify-center gap-1 rounded-lg py-1.5 text-[var(--oxa-caption)]">
                <Icon name="chat" size="xs" />
                <span>{{ t('home.flagship.mockup.modeWorkbench') }}</span>
              </div>
            </div>

            <!-- 导航菜单列表 -->
            <nav class="mt-5 space-y-1 text-xs" aria-hidden="true">
              <div class="flex items-center gap-2.5 rounded-xl bg-[var(--oxa-card)] px-3 py-2 font-semibold text-[#1A34C2] shadow-sm dark:text-[#60A5FA]">
                <Icon name="home" size="xs" />
                <span>{{ t('dashboard.title') }}</span>
              </div>
              <div class="flex items-center gap-2.5 rounded-xl px-3 py-2 font-medium text-[var(--oxa-caption)]">
                <Icon name="key" size="xs" />
                <span>{{ t('keys.title') }}</span>
              </div>
              <div class="flex items-center gap-2.5 rounded-xl px-3 py-2 font-medium text-[var(--oxa-caption)]">
                <Icon name="chartBar" size="xs" />
                <span>{{ t('usage.title') }}</span>
              </div>
              <div class="flex items-center gap-2.5 rounded-xl px-3 py-2 font-medium text-[var(--oxa-caption)]">
                <Icon name="grid" size="xs" />
                <span>{{ t('nav.modelPlaza') }}</span>
              </div>
              <div class="flex items-center gap-2.5 rounded-xl px-3 py-2 font-medium text-[var(--oxa-caption)]">
                <Icon name="gift" size="xs" />
                <span>{{ t('dashboard.redeemCode') }}</span>
              </div>
            </nav>
          </div>

          <!-- 底部真实个人余额卡 -->
          <div class="rounded-xl border border-[var(--oxa-border)] bg-[var(--oxa-card)] p-3">
            <div class="flex items-center justify-between">
              <div>
                <div class="text-[10px] text-[var(--oxa-caption)]">{{ t('dashboard.balance') }}</div>
                <div class="mt-0.5 font-mono text-sm font-bold tabular-nums text-[#121537] dark:text-white">$1,284.50</div>
              </div>
              <span class="rounded-lg bg-[#1a34c2] px-2.5 py-1 text-[11px] font-medium text-white dark:bg-[#3478f6]">
                {{ t('nav.recharge') }}
              </span>
            </div>
            <div class="mt-2.5 flex items-center gap-2 border-t border-[var(--oxa-border)] pt-2.5">
              <span class="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-[#1a34c2]/10 text-[11px] font-bold text-[#1a34c2] dark:bg-[#3478f6]/20 dark:text-[#60A5FA]">
                D
              </span>
              <span class="truncate text-[11px] text-[var(--oxa-caption)]">{{ demoUserEmail }}</span>
            </div>
          </div>
        </aside>

        <!-- 中栏：直接复用真实 UserDashboardStats + UserDashboardCharts + UserDashboardRecentUsage，支持内部平滑滚动 -->
        <div class="relative h-full min-h-0 min-w-0">
          <div
            ref="centerScrollRef"
            class="home-dash-center h-full overflow-y-auto p-5"
            @scroll.passive="syncCenterScrollState"
          >
            <div class="mb-3.5 flex items-center justify-between gap-3">
              <div>
                <h3 class="text-lg font-medium text-[#121537] dark:text-white">
                  {{ t('auth.welcomeBack') }}
                </h3>
                <p class="text-xs font-medium text-[var(--oxa-caption)]">
                  {{ t('dashboard.welcomeMessage') }}
                </p>
              </div>
              <div class="flex items-center gap-2 text-xs text-[var(--oxa-caption)]">
                <span class="inline-flex items-center gap-1.5 rounded-lg border border-[var(--oxa-border)] bg-[var(--oxa-card)] px-2.5 py-1">
                  <span class="h-1.5 w-1.5 rounded-full bg-emerald-500"></span>
                  {{ t('home.flagship.mockup.liveStatus') }}
                </span>
              </div>
            </div>

            <div class="oxa-bento">
              <UserDashboardStats
                :stats="mockStats"
                :balance="1284.5"
                :is-simple="false"
                :platform-quotas="null"
                hide-platform-breakdown
              />
              <UserDashboardCharts
                v-if="hasCanvas2D"
                v-model:start-date="mockStartDate"
                v-model:end-date="mockEndDate"
                v-model:granularity="mockGranularity"
                :loading="false"
                :load-error="false"
                :trend="activeMockTrend"
                :models="mockModels"
              />
              <UserDashboardRecentUsage
                class="oxa-slot-recent"
                :data="mockRecentUsage"
                :loading="false"
              />
            </div>
          </div>
          <!-- 底部柔和渐隐提示：告知用户下方还有最近调用表格可滚动，滚到底后自动隐藏 -->
          <div
            v-show="!centerAtBottom"
            class="pointer-events-none absolute inset-x-0 bottom-0 h-8 bg-gradient-to-t from-[var(--oxa-bg)] to-transparent transition-opacity duration-200"
            aria-hidden="true"
          ></div>
        </div>

        <!-- 右栏：直接复用真实 UserDashboardWallet（3D 翻转粉蓝钱包卡）+ UserDashboardQuickActions -->
        <aside class="flex h-full min-h-0 flex-col gap-4 overflow-hidden border-l border-[var(--oxa-border)] p-5">
          <UserDashboardWallet
            preview-mode
            :preview-balance="1284.5"
            :preview-frozen="0"
            :today-cost="12.86"
            :today-requests="1482"
          />
          <UserDashboardQuickActions preview-mode />
        </aside>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, provide, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import UserDashboardStats from '@/components/user/dashboard/UserDashboardStats.vue'
import UserDashboardCharts from '@/components/user/dashboard/UserDashboardCharts.vue'
import UserDashboardRecentUsage from '@/components/user/dashboard/UserDashboardRecentUsage.vue'
import UserDashboardWallet from '@/components/user/dashboard/UserDashboardWallet.vue'
import UserDashboardQuickActions from '@/components/user/dashboard/UserDashboardQuickActions.vue'
import { personalWorkbenchAccessKey } from '@/components/layout/shell'
import type { UserDashboardStats as UserDashboardStatsType } from '@/api/usage'
import type { ModelStat, TrendDataPoint, UsageLog } from '@/types'

const props = defineProps<{
  siteName: string
  siteLogo: string
  apiBaseUrl?: string
}>()

// 校验并清理非本地占位主机名（去掉 www. / api. 前缀，排除 localhost、example.com 和纯 IP 地址）
function normalizeShowcaseDomain(host: string | undefined): string {
  if (!host) return ''
  const cleaned = host.trim().toLowerCase().replace(/^www\.|^api\./, '')
  if (
    !cleaned ||
    cleaned === 'localhost' ||
    cleaned === 'example.com' ||
    cleaned.endsWith('.localhost') ||
    cleaned.endsWith('.example.com') ||
    cleaned.includes(':') ||
    cleaned.includes('[') ||
    /^[\d.]+$/.test(cleaned)
  ) {
    return ''
  }
  return cleaned
}

// 动态推导展示用登录账号邮箱，避免多站点复用代码时硬编码单一站点域名
const demoUserEmail = computed(() => {
  // 1. 优先使用当前浏览器访问域名
  if (typeof window !== 'undefined' && window.location?.hostname) {
    const hostDomain = normalizeShowcaseDomain(window.location.hostname)
    if (hostDomain) {
      return `dev@${hostDomain}`
    }
  }

  // 2. 其次解析后台配置的 API Base URL 域名
  if (props.apiBaseUrl) {
    try {
      const apiDomain = normalizeShowcaseDomain(new URL(props.apiBaseUrl).hostname)
      if (apiDomain) {
        return `dev@${apiDomain}`
      }
    } catch {
      // 非完整 URL 时跳过解析，继续尝试站点名称推导
    }
  }

  // 3. 再将英文站点名称转为合法小写域名（如 MiloRouter -> milorouter.com）
  const slug = (props.siteName || '')
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]/g, '')
  if (slug) {
    return `dev@${slug}.com`
  }

  // 4. 以上均不可用（如本地开发 + 纯中文站点名）时回退通用中性域名
  return 'dev@example.com'
})

const { t } = useI18n()

// 固定 16:9 桌面设计画布 1520x860，按外层实际宽度等比例整体缩放
const VIRTUAL_WIDTH = 1520
const VIRTUAL_HEIGHT = 860
const stageOuterRef = ref<HTMLElement | null>(null)
const centerScrollRef = ref<HTMLElement | null>(null)
const centerAtBottom = ref(false)
const scale = ref(1)
const scaledHeight = ref<number | null>(null)
let resizeObserver: ResizeObserver | null = null

function syncCenterScrollState() {
  const el = centerScrollRef.value
  if (!el) return
  if (el.scrollHeight <= el.clientHeight + 2) {
    centerAtBottom.value = true
    return
  }
  centerAtBottom.value = el.scrollTop + el.clientHeight >= el.scrollHeight - 2
}

const outerStyle = computed(() =>
  scaledHeight.value && scaledHeight.value > 0 ? { height: `${scaledHeight.value}px` } : undefined,
)

const innerStyle = computed(() => ({
  width: `${VIRTUAL_WIDTH}px`,
  transform: `scale(${scale.value})`,
}))

function measureStage() {
  const outer = stageOuterRef.value
  if (!outer) return
  const outerWidth = outer.clientWidth
  if (outerWidth <= 0) return

  const nextScale = Math.min(1, outerWidth / VIRTUAL_WIDTH)
  scale.value = nextScale
  scaledHeight.value = Math.round(VIRTUAL_HEIGHT * nextScale)
}

// 为真实钱包组件注入工作台入口可见权，使其底部流光 Dock 与实际登录控制台完全一致
provide(personalWorkbenchAccessKey, ref(true))

// 在 jsdom 等无 Canvas 2D 的测试环境下跳过 Chart.js 渲染
const hasCanvas2D = computed(() => {
  if (typeof document === 'undefined') return false
  try {
    const canvas = document.createElement('canvas')
    return Boolean(canvas.getContext?.('2d'))
  } catch {
    return false
  }
})

// 传空数组以保持中栏概览+图表+最近用量两列紧凑对齐（分平台配额卡片在下方 Showcase 独立展示）
const mockStats: UserDashboardStatsType = {
  total_api_keys: 6,
  active_api_keys: 5,
  total_requests: 42890,
  total_input_tokens: 162_400_000,
  total_output_tokens: 19_800_000,
  total_cache_creation_tokens: 64_200_000,
  total_cache_read_tokens: 401_400_000,
  total_tokens: 647_800_000,
  total_cost: 684.2,
  total_actual_cost: 386.42,
  today_requests: 1482,
  today_input_tokens: 4_820_000,
  today_output_tokens: 680_000,
  today_cache_creation_tokens: 1_940_000,
  today_cache_read_tokens: 11_160_000,
  today_tokens: 18_600_000,
  today_cost: 24.5,
  today_actual_cost: 12.86,
  average_duration_ms: 2450,
  rpm: 24,
  tpm: 412000,
  by_platform: [],
}

const mockStartDate = ref('2026-12-07')
const mockEndDate = ref('2026-12-13')
const mockGranularity = ref<'day' | 'hour'>('day')

const dailyMockTrend: TrendDataPoint[] = [
  { date: '2026-12-07', requests: 980, input_tokens: 3_100_000, output_tokens: 420_000, cache_creation_tokens: 1_100_000, cache_read_tokens: 7_200_000, total_tokens: 11_820_000, cost: 18.2, actual_cost: 9.4 },
  { date: '2026-12-08', requests: 1190, input_tokens: 3_800_000, output_tokens: 510_000, cache_creation_tokens: 1_350_000, cache_read_tokens: 8_900_000, total_tokens: 14_560_000, cost: 21.8, actual_cost: 11.2 },
  { date: '2026-12-09', requests: 1050, input_tokens: 3_400_000, output_tokens: 460_000, cache_creation_tokens: 1_240_000, cache_read_tokens: 8_100_000, total_tokens: 13_200_000, cost: 19.6, actual_cost: 10.1 },
  { date: '2026-12-10', requests: 1340, input_tokens: 4_200_000, output_tokens: 580_000, cache_creation_tokens: 1_620_000, cache_read_tokens: 10_200_000, total_tokens: 16_600_000, cost: 24.1, actual_cost: 12.6 },
  { date: '2026-12-11', requests: 1280, input_tokens: 4_050_000, output_tokens: 540_000, cache_creation_tokens: 1_510_000, cache_read_tokens: 9_600_000, total_tokens: 15_700_000, cost: 22.9, actual_cost: 11.9 },
  { date: '2026-12-12', requests: 1560, input_tokens: 5_100_000, output_tokens: 690_000, cache_creation_tokens: 1_980_000, cache_read_tokens: 12_100_000, total_tokens: 19_870_000, cost: 28.4, actual_cost: 14.5 },
  { date: '2026-12-13', requests: 1482, input_tokens: 4_820_000, output_tokens: 680_000, cache_creation_tokens: 1_940_000, cache_read_tokens: 11_160_000, total_tokens: 18_600_000, cost: 24.5, actual_cost: 12.86 },
]

const hourlyMockTrend: TrendDataPoint[] = [
  { date: '2026-12-13 00:00', requests: 110, input_tokens: 340_000, output_tokens: 48_000, cache_creation_tokens: 140_000, cache_read_tokens: 820_000, total_tokens: 1_348_000, cost: 1.8, actual_cost: 0.92 },
  { date: '2026-12-13 04:00', requests: 145, input_tokens: 460_000, output_tokens: 62_000, cache_creation_tokens: 180_000, cache_read_tokens: 1_050_000, total_tokens: 1_752_000, cost: 2.3, actual_cost: 1.18 },
  { date: '2026-12-13 08:00', requests: 290, input_tokens: 920_000, output_tokens: 130_000, cache_creation_tokens: 360_000, cache_read_tokens: 2_180_000, total_tokens: 3_590_000, cost: 4.8, actual_cost: 2.46 },
  { date: '2026-12-13 12:00', requests: 340, input_tokens: 1_120_000, output_tokens: 158_000, cache_creation_tokens: 440_000, cache_read_tokens: 2_650_000, total_tokens: 4_368_000, cost: 5.7, actual_cost: 2.98 },
  { date: '2026-12-13 16:00', requests: 382, input_tokens: 1_240_000, output_tokens: 174_000, cache_creation_tokens: 490_000, cache_read_tokens: 2_840_000, total_tokens: 4_744_000, cost: 6.2, actual_cost: 3.24 },
  { date: '2026-12-13 20:00', requests: 215, input_tokens: 740_000, output_tokens: 108_000, cache_creation_tokens: 330_000, cache_read_tokens: 1_620_000, total_tokens: 2_798_000, cost: 3.7, actual_cost: 2.08 },
]

const activeMockTrend = computed(() =>
  mockGranularity.value === 'hour' ? hourlyMockTrend : dailyMockTrend,
)

const mockModels: ModelStat[] = [
  { model: 'gpt-6.2-sol', requests: 4120, input_tokens: 72_000_000, output_tokens: 8_400_000, cache_creation_tokens: 24_000_000, cache_read_tokens: 186_000_000, total_tokens: 290_400_000, cost: 280.4, actual_cost: 168.2 },
  { model: 'claude-opus-5-5', requests: 2860, input_tokens: 41_000_000, output_tokens: 5_200_000, cache_creation_tokens: 19_200_000, cache_read_tokens: 112_000_000, total_tokens: 177_400_000, cost: 224.8, actual_cost: 118.4 },
  { model: 'gpt-6.2-astra', requests: 2390, input_tokens: 34_000_000, output_tokens: 4_100_000, cache_creation_tokens: 15_600_000, cache_read_tokens: 86_000_000, total_tokens: 139_700_000, cost: 162.5, actual_cost: 88.6 },
  { model: 'claude-sonnet-5', requests: 2140, input_tokens: 28_000_000, output_tokens: 3_400_000, cache_creation_tokens: 12_800_000, cache_read_tokens: 68_000_000, total_tokens: 112_200_000, cost: 118.2, actual_cost: 64.8 },
  { model: 'gemini-3-pro', requests: 1960, input_tokens: 24_200_000, output_tokens: 3_100_000, cache_creation_tokens: 9_400_000, cache_read_tokens: 49_200_000, total_tokens: 85_900_000, cost: 84.6, actual_cost: 46.2 },
  { model: 'deepseek-v4.1-flash', requests: 1850, input_tokens: 21_400_000, output_tokens: 2_800_000, cache_creation_tokens: 8_200_000, cache_read_tokens: 35_400_000, total_tokens: 67_800_000, cost: 60.8, actual_cost: 35.02 },
]

function buildMockLog(id: number, model: string, createdAt: string, inputTokens: number, outputTokens: number, actualCost: number): UsageLog {
  return {
    id,
    user_id: 1,
    api_key_id: 1,
    account_id: 1,
    request_id: `req_demo_${id}`,
    model,
    group_id: 1,
    subscription_id: null,
    input_tokens: inputTokens,
    output_tokens: outputTokens,
    cache_creation_tokens: 0,
    cache_read_tokens: 0,
    cache_creation_5m_tokens: 0,
    cache_creation_1h_tokens: 0,
    input_cost: actualCost * 0.6,
    output_cost: actualCost * 0.4,
    cache_creation_cost: 0,
    cache_read_cost: 0,
    total_cost: actualCost * 1.4,
    actual_cost: actualCost,
    rate_multiplier: 1,
    long_context_billing_applied: false,
    billing_type: 0,
    stream: true,
    native_compaction_v2: false,
    duration_ms: 2150,
    first_token_ms: 340,
    image_count: 0,
    image_size: null,
    image_input_size: null,
    image_output_size: null,
    image_size_source: null,
    image_size_breakdown: null,
    image_input_tokens: 0,
    image_input_cost: 0,
    image_output_tokens: 0,
    image_output_cost: 0,
    user_agent: 'ClaudeCode/2.1',
    cache_ttl_overridden: false,
    created_at: createdAt,
  }
}

const mockRecentUsage: UsageLog[] = [
  buildMockLog(1001, 'claude-opus-5-5', '2026-12-13T12:04:18+08:00', 18420, 2140, 0.0248),
  buildMockLog(1002, 'gpt-6.2-sol', '2026-12-13T12:01:52+08:00', 24610, 1980, 0.0185),
  buildMockLog(1003, 'claude-sonnet-5', '2026-12-13T11:57:30+08:00', 12350, 1460, 0.0094),
  buildMockLog(1004, 'deepseek-v4.1-flash', '2026-12-13T11:52:11+08:00', 9850, 2640, 0.0032),
]

onMounted(() => {
  measureStage()
  if (typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(measureStage)
    if (stageOuterRef.value) resizeObserver.observe(stageOuterRef.value)
  }
  if (typeof requestAnimationFrame === 'function') {
    requestAnimationFrame(syncCenterScrollState)
  } else {
    syncCenterScrollState()
  }
})

onBeforeUnmount(() => {
  if (resizeObserver) {
    resizeObserver.disconnect()
    resizeObserver = null
  }
})
</script>

<style scoped>
/* 锁定 1520x860 (16:9) 桌面三栏画布，全比例保持卡片基线严格对齐 */
.home-dash-shell {
  display: grid;
  height: 860px;
  overflow: hidden;
  grid-template-columns: 216px minmax(0, 1fr) 344px;
  grid-template-rows: minmax(0, 1fr);
  align-items: stretch;
}

.home-dash-center {
  overscroll-behavior-y: auto;
  scrollbar-width: thin;
  scrollbar-color: color-mix(in srgb, var(--oxa-caption) 24%, transparent) transparent;
}

.home-dash-center::-webkit-scrollbar {
  width: 6px;
}

.home-dash-center::-webkit-scrollbar-track {
  background: transparent;
}

.home-dash-center::-webkit-scrollbar-thumb {
  border-radius: 9999px;
  background-color: color-mix(in srgb, var(--oxa-caption) 20%, transparent);
}

.home-dash-center:hover::-webkit-scrollbar-thumb {
  background-color: color-mix(in srgb, var(--oxa-caption) 38%, transparent);
}

.home-dash-stage :deep(.oxa-bento) {
  display: grid;
  grid-template-columns: 264px minmax(0, 1fr);
  gap: 14px;
  align-items: stretch;
}

.home-dash-stage :deep(.oxa-bento .oxa-slot-metrics) {
  grid-column: 1;
  grid-row: 1;
}

.home-dash-stage :deep(.oxa-bento .oxa-slot-model) {
  grid-column: 2;
  grid-row: 1;
  display: flex;
  flex-direction: column;
  align-self: stretch;
  height: 100%;
}

.home-dash-stage :deep(.oxa-bento .oxa-slot-metrics-b) {
  grid-column: 1;
  grid-row: 2;
}

.home-dash-stage :deep(.oxa-bento .oxa-slot-trend) {
  grid-column: 2;
  grid-row: 2;
}

.home-dash-stage :deep(.oxa-bento .oxa-slot-recent) {
  grid-column: 1 / -1;
  grid-row: 3;
}

.home-dash-stage :deep(.oxa-panel-head) {
  padding: 14px 18px 10px;
}

.home-dash-stage :deep(.oxa-slot-metrics .oxa-stats),
.home-dash-stage :deep(.oxa-slot-metrics-b .oxa-stats) {
  padding: 0 18px 10px;
}

.home-dash-stage :deep(.oxa-bento .oxa-slot-metrics .oxa-metric),
.home-dash-stage :deep(.oxa-bento .oxa-slot-metrics-b .oxa-metric) {
  padding: 7px 0;
}

.home-dash-stage :deep(.oxa-model.oxa-chart-fill) {
  flex: 1 1 auto;
  display: flex;
  align-items: center;
  padding: 0 18px 14px;
}

.home-dash-stage :deep(.oxa-chart-fill) {
  padding: 0 18px 14px;
}

.home-dash-stage :deep(.oxa-chart-fill-plot) {
  height: 205px;
  min-height: 205px;
}

.home-dash-stage :deep(.oxa-model.oxa-chart-fill .oxa-donut) {
  width: 132px;
  height: 132px;
}

.home-dash-stage :deep(.oxa-usage th:first-child),
.home-dash-stage :deep(.oxa-usage td:first-child) {
  padding-left: 18px;
}

.home-dash-stage :deep(.oxa-usage th:last-child),
.home-dash-stage :deep(.oxa-usage td:last-child) {
  padding-right: 18px;
}

.home-dash-stage :deep(.oxa-usage td),
.home-dash-stage :deep(.oxa-usage th) {
  padding-top: 7px;
  padding-bottom: 7px;
}
</style>
