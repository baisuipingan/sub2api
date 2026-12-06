import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ChannelStatusV2View from '../ChannelStatusV2View.vue'
import zhChannelMonitorV2 from '@/i18n/locales/zh/channelMonitorV2'

const { getSnapshot, getMatrix, replaceRoute } = vi.hoisted(() => ({
  getSnapshot: vi.fn(),
  getMatrix: vi.fn(),
  replaceRoute: vi.fn(),
}))

vi.mock('@/api/channelMonitorV2', () => ({
  getSnapshot,
  getMatrix,
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ query: {} }),
  useRouter: () => ({ replace: replaceRoute }),
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ isAdmin: false }),
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn() }),
}))

function lookupZh(key: string): string {
  const parts = key.split('.')
  let cur: unknown = zhChannelMonitorV2
  for (const part of parts) {
    if (!cur || typeof cur !== 'object') return key
    cur = (cur as Record<string, unknown>)[part]
  }
  return typeof cur === 'string' ? cur : key
}

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    locale: { value: 'zh-CN' },
    t: (key: string, params?: Record<string, unknown>) => {
      let tpl = lookupZh(key)
      if (params) {
        for (const [k, v] of Object.entries(params)) {
          tpl = tpl.replace(new RegExp(`\\{${k}\\}`, 'g'), String(v))
        }
      }
      return tpl
    },
  }),
}))

const IconStub = defineComponent({ props: ['name', 'size'], template: '<i class="icon-stub" />' })
const EmptyStateStub = defineComponent({ props: ['title', 'description'], template: '<div class="empty-stub">{{ title }}</div>' })

function makeLatency(p90Ms: number | null, avgMs: number | null = p90Ms) {
  return { sample_count: 0, p50_ms: p90Ms, p90_ms: p90Ms, p95_ms: p90Ms, avg_ms: avgMs }
}

function makeMetric(overrides: Record<string, unknown> = {}) {
  return {
    success_requests: 0,
    error_requests: 0,
    request_count: 0,
    token_count: 0,
    rpm: 0,
    tpm: 0,
    output_tps: 25.4,
    error_rate: 0,
    cache_rate: 0.962,
    cache_rate_numerator: 0,
    cache_rate_denominator: 0,
    ttft: makeLatency(330),
    duration: makeLatency(2100),
    ...overrides,
  }
}

function makeSnapshot(range: '1d' | '3d' | '1w' = '1d') {
  const bucketSeconds = range === '1w' ? 7200 : range === '3d' ? 3600 : 1200
  const count = range === '1w' ? 84 : 72
  const end = new Date('2026-12-06T12:00:00Z')
  const start = new Date(end.getTime() - count * bucketSeconds * 1000)
  return {
    config: {
      version: 1,
      enabled: true,
      refresh_interval_seconds: 60,
      platforms: [],
      group_ids: [],
      health_thresholds: {
        minimum_sample: 5,
        warning_error_rate: 0.05,
        critical_error_rate: 0.2,
        target_ttft_ms: 3000,
        warning_ttft_ms: 8000,
        critical_ttft_ms: 20000,
        warning_cache_rate: 0.2,
        critical_cache_rate: 0.05,
        error_weight: 0.6,
        ttft_weight: 0.2,
        cache_weight: 0.2,
      },
    },
    coverage: {
      requested_start: start.toISOString(),
      requested_end: end.toISOString(),
      coverage_start: start.toISOString(),
      data_through: end.toISOString(),
      computed_at: end.toISOString(),
      aggregation_lag_seconds: 5,
      coverage_complete: true,
      bucket_seconds: bucketSeconds,
    },
    metrics: makeMetric(),
    health: { overall: 'healthy', error_rate: 'healthy', ttft: 'healthy', minimum_sample: 5 },
    trend: [],
  }
}

describe('ChannelStatusV2View', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('renders Krill×OxaPay group cards with quiet soft-green bars, real traffic health bands, __other__ filtering, and image metrics', async () => {
    const snap = makeSnapshot('1d')
    const endMs = Date.parse(snap.coverage.requested_end)
    const stepMs = snap.coverage.bucket_seconds * 1000

    getSnapshot.mockResolvedValue(snap)
    getMatrix.mockResolvedValue({
      coverage: snap.coverage,
      group_by: 'platform_group_model',
      items: [
        {
          platform: 'openai',
          group_id: 3,
          group_name: 'GPT-特惠',
          model: 'gpt-6.2-sol',
          metrics: makeMetric({ error_rate: 0.015, output_tps: 29.4, cache_rate: 0.965, ttft: makeLatency(310) }),
          health: { overall: 'healthy', error_rate: 'healthy', ttft: 'healthy', minimum_sample: 5 },
          buckets: [
            {
              bucket_start: new Date(endMs - 3 * stepMs).toISOString(),
              metrics: makeMetric({ error_rate: 0 }),
              health: { overall: 'healthy', error_rate: 'healthy', ttft: 'healthy', minimum_sample: 5 },
            },
            {
              bucket_start: new Date(endMs - 2 * stepMs).toISOString(),
              metrics: makeMetric({ error_rate: 0.1 }),
              health: { overall: 'warning', error_rate: 'warning', ttft: 'healthy', minimum_sample: 5 },
            },
            {
              bucket_start: new Date(endMs - 1 * stepMs).toISOString(),
              metrics: makeMetric({ error_rate: 0.35 }),
              health: { overall: 'critical', error_rate: 'critical', ttft: 'healthy', minimum_sample: 5 },
            },
          ],
        },
        {
          // 有具名模型时应自动隐去 __other__ 合成行
          platform: 'openai',
          group_id: 3,
          group_name: 'GPT-特惠',
          model: '__other__',
          metrics: makeMetric(),
          health: { overall: 'healthy', error_rate: 'healthy', ttft: 'healthy', minimum_sample: 5 },
          buckets: [],
        },
        {
          // 无流量生图模型，仅显示平均出图速度且全部保持柔绿静默条
          platform: 'openai',
          group_id: 3,
          group_name: 'GPT-特惠',
          model: 'gpt-image-2',
          metrics: makeMetric({ output_tps: null, duration: makeLatency(27030, 27030) }),
          health: { overall: 'unknown', error_rate: 'unknown', ttft: 'unknown', minimum_sample: 5 },
          buckets: [],
        },
      ],
    })

    const wrapper = mount(ChannelStatusV2View, {
      global: {
        stubs: {
          Icon: IconStub,
          EmptyState: EmptyStateStub,
          Teleport: true,
        },
      },
    })
    await flushPromises()

    expect(getMatrix).toHaveBeenCalledWith(
      { range: '1d', platforms: [], groupIds: [], models: [] },
      'platform_group_model',
      false,
      expect.any(AbortSignal),
    )

    const cards = wrapper.findAll('.oxapay-model-card')
    expect(cards).toHaveLength(2)
    expect(wrapper.text()).toContain('GPT-特惠')
    expect(wrapper.text()).toContain('gpt-6.2-sol')
    expect(wrapper.text()).toContain('gpt-image-2')
    expect(wrapper.text()).not.toContain('其他模型')

    // 第一张卡包含 72 根竖条：69 柔绿静默 + 1 实测绿 + 1 波动黄 + 1 异常红
    const firstBars = cards[0].findAll('.status-bar')
    expect(firstBars).toHaveLength(72)
    expect(cards[0].findAll('.bar-quiet')).toHaveLength(69)
    expect(cards[0].findAll('.bar-healthy')).toHaveLength(1)
    expect(cards[0].findAll('.bar-warning')).toHaveLength(1)
    expect(cards[0].findAll('.bar-critical')).toHaveLength(1)
    expect(cards[0].text()).toContain('0.31s')
    expect(cards[0].text()).toContain('29.4 tok/s')
    expect(cards[0].text()).toContain('96.5%')

    // 生图卡显示平均出图速度，并全部为 72 根柔绿静默条
    expect(cards[1].findAll('.bar-quiet')).toHaveLength(72)
    expect(cards[1].text()).toContain('平均出图速度')
    expect(cards[1].text()).toContain('27.0s')

    // Hover 静默格显示无调用提示；Hover 异常格显示可用率
    await firstBars[0].trigger('mouseenter')
    expect(wrapper.find('.krill-bar-tooltip').text()).toContain('该时段暂无调用')
    await firstBars[71].trigger('mouseenter')
    expect(wrapper.find('.krill-bar-tooltip').text()).toContain('可用率 65.0%')

    // 切换到 最近1周（84 根）
    const weekSnap = makeSnapshot('1w')
    getSnapshot.mockResolvedValue(weekSnap)
    getMatrix.mockResolvedValue({
      coverage: weekSnap.coverage,
      group_by: 'platform_group_model',
      items: [
        {
          platform: 'openai',
          group_id: 3,
          group_name: 'GPT-特惠',
          model: 'gpt-6.2-sol',
          metrics: makeMetric(),
          health: { overall: 'healthy', error_rate: 'healthy', ttft: 'healthy', minimum_sample: 5 },
          buckets: [],
        },
      ],
    })
    const buttons = wrapper.findAll('button')
    const weekBtn = buttons.find(b => b.text().includes('最近1周'))
    expect(weekBtn).toBeTruthy()
    await weekBtn!.trigger('click')
    await flushPromises()

    expect(wrapper.findAll('.oxapay-model-card')[0].findAll('.status-bar')).toHaveLength(84)
  })
})
