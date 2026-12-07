import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ChannelStatusV2View from '../ChannelStatusV2View.vue'
import zhChannelMonitorV2 from '@/i18n/locales/zh/channelMonitorV2'

const { getSnapshot, getMatrix, replaceRoute } = vi.hoisted(() => ({
  getSnapshot: vi.fn(),
  getMatrix: vi.fn(),
  replaceRoute: vi.fn(() => Promise.resolve()),
}))

vi.mock('@/api/channelMonitorV2', () => ({
  getSnapshot,
  getMatrix,
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ query: {} }),
  useRouter: () => ({ replace: replaceRoute }),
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

function makeMetric(overrides: Record<string, unknown> = {}) {
  return {
    success_requests: 0,
    error_requests: 0,
    request_count: 0,
    token_count: 0,
    rpm: 0,
    tpm: 0,
    output_tps: null,
    error_rate: 0,
    cache_rate: 0,
    cache_rate_numerator: 0,
    cache_rate_denominator: 0,
    ttft: { sample_count: 0, p50_ms: null, p90_ms: null, p95_ms: null, avg_ms: null },
    duration: { sample_count: 0, p50_ms: null, p90_ms: null, p95_ms: null, avg_ms: null },
    ...overrides,
  }
}

function makeHealth(overall: 'healthy' | 'warning' | 'critical' | 'unknown' = 'healthy') {
  return {
    overall,
    error_rate: overall,
    ttft: overall,
    minimum_sample: 5,
    thresholds: {
      warning_error_rate: 0.05,
      critical_error_rate: 0.2,
      target_ttft_ms: 800,
      warning_ttft_ms: 1500,
      critical_ttft_ms: 3000,
      warning_cache_rate: 0.2,
      critical_cache_rate: 0.05,
      error_weight: 0.6,
      ttft_weight: 0.4,
    },
  }
}

function makeSnapshot() {
  return {
    config: {
      version: 2,
      enabled: true,
      refresh_interval_seconds: 60,
      platforms: [],
      group_ids: [8],
      health_thresholds: {
        minimum_sample: 5,
        warning_error_rate: 0.05,
        critical_error_rate: 0.2,
        target_ttft_ms: 800,
        warning_ttft_ms: 1500,
        critical_ttft_ms: 3000,
        warning_cache_rate: 0.2,
        critical_cache_rate: 0.05,
        error_weight: 0.6,
        ttft_weight: 0.4,
        cache_weight: 0,
      },
    },
    coverage: {
      requested_start: '2026-12-05T14:00:00Z',
      requested_end: '2026-12-06T14:00:00Z',
      coverage_start: '2026-12-05T14:00:00Z',
      data_through: '2026-12-06T14:00:00Z',
      computed_at: '2026-12-06T14:00:00Z',
      aggregation_lag_seconds: 0,
      coverage_complete: true,
      bucket_seconds: 1800,
    },
    metrics: makeMetric(),
    health: makeHealth('healthy'),
    trend: [],
  }
}

const globalStubs = {
  Icon: defineComponent({ template: '<i />' }),
  EmptyState: defineComponent({ template: '<div data-test="empty" />' }),
  ProviderIcon: defineComponent({ props: ['provider'], template: '<span :data-provider="provider" />' }),
}

function mountView() {
  return mount(ChannelStatusV2View, {
    global: {
      mocks: {
        t: (key: string, params?: Record<string, unknown>) => {
          let tpl = lookupZh(key)
          if (params) {
            for (const [k, v] of Object.entries(params)) {
              tpl = tpl.replace(`{${k}}`, String(v))
            }
          }
          return tpl
        },
      },
      config: {
        globalProperties: {
          $t: (key: string) => lookupZh(key),
        },
      },
      stubs: globalStubs,
    },
  })
}

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string, params?: Record<string, unknown>) => {
      let tpl = lookupZh(key)
      if (params) {
        for (const [k, v] of Object.entries(params)) {
          tpl = tpl.replace(`{${k}}`, String(v))
        }
      }
      return tpl
    },
  }),
}))

describe('ChannelStatusV2View', () => {
  beforeEach(() => {
    getSnapshot.mockReset()
    getMatrix.mockReset()
    replaceRoute.mockClear()
    getSnapshot.mockResolvedValue(makeSnapshot())
  })

  it('无调用默认全绿48格、平分可用率并消除实测正常与悬停弹窗', async () => {
    const endIso = '2026-12-06T14:00:00Z'
    const endMs = Date.parse(endIso)
    const bucketWithError = new Date(Math.floor((endMs - 1) / (1800 * 1000)) * 1800 * 1000).toISOString()

    getMatrix.mockResolvedValueOnce({
      coverage: {
        requested_start: '2026-12-05T14:00:00Z',
        requested_end: endIso,
        coverage_start: '2026-12-05T14:00:00Z',
        data_through: endIso,
        computed_at: endIso,
        aggregation_lag_seconds: 0,
        coverage_complete: true,
        bucket_seconds: 1800,
      },
      group_by: 'platform_group_model',
      items: [
        {
          platform: 'anthropic',
          group_id: 8,
          group_name: 'Kiro-有缓',
          model: 'claude-opus-5-5',
          metrics: makeMetric({
            success_requests: 13,
            error_requests: 12,
            request_count: 25,
            error_rate: 0.48,
            output_tps: 88.2,
            cache_rate: 0.72,
            cache_rate_denominator: 1000,
            ttft: { sample_count: 13, p50_ms: 400, p90_ms: 850, p95_ms: 920, avg_ms: 450 },
          }),
          health: makeHealth('critical'),
          buckets: [
            {
              bucket_start: bucketWithError,
              metrics: makeMetric({
                success_requests: 13,
                error_requests: 12,
                request_count: 25,
                error_rate: 0.48,
                output_tps: 88.2,
                cache_rate: 0.72,
                cache_rate_denominator: 1000,
                ttft: { sample_count: 13, p50_ms: 400, p90_ms: 850, p95_ms: 920, avg_ms: 450 },
              }),
              health: makeHealth('critical'),
            },
          ],
        },
      ],
    })

    const wrapper = mountView()
    await flushPromises()

    const bars = wrapper.findAll('.krill-bar')
    expect(bars).toHaveLength(48)
    // 47 个无调用窗口全绿 + 1 个真实高错误率窗口标红
    expect(wrapper.findAll('.krill-bar.bar-healthy')).toHaveLength(47)
    expect(wrapper.findAll('.krill-bar.bar-critical')).toHaveLength(1)
    expect(wrapper.findAll('.krill-bar.bar-quiet')).toHaveLength(0)

    // 48 格等权平分可用率：(47 * 1.0 + 0.52) / 48 = 99.0%
    expect(wrapper.text()).toContain('99.0%')
    expect(wrapper.text()).not.toContain('实测正常')
    expect(wrapper.text()).not.toContain('静默正常')
    expect(wrapper.find('.krill-bar-tooltip').exists()).toBe(false)
  })

  it('当前1d无健康指标时静默回退1w并沿用最后一条健康记录展示底部三指标', async () => {
    const endIso = '2026-12-06T14:00:00Z'
    getMatrix
      // 首次 1d：无任何调用记录
      .mockResolvedValueOnce({
        coverage: {
          requested_start: '2026-12-05T14:00:00Z',
          requested_end: endIso,
          coverage_start: '2026-12-05T14:00:00Z',
          data_through: endIso,
          computed_at: endIso,
          aggregation_lag_seconds: 0,
          coverage_complete: true,
          bucket_seconds: 1800,
        },
        group_by: 'platform_group_model',
        items: [
          {
            platform: 'openai',
            group_id: 17,
            group_name: 'GPT-不降智',
            model: 'gpt-6.2-sol',
            metrics: makeMetric(),
            health: makeHealth('unknown'),
            buckets: [],
          },
        ],
      })
      // 静默兜底 1w：带有历史健康桶
      .mockResolvedValueOnce({
        coverage: {
          requested_start: '2026-11-29T14:00:00Z',
          requested_end: endIso,
          coverage_start: '2026-11-29T14:00:00Z',
          data_through: endIso,
          computed_at: endIso,
          aggregation_lag_seconds: 0,
          coverage_complete: true,
          bucket_seconds: 10800,
        },
        group_by: 'platform_group_model',
        items: [
          {
            platform: 'openai',
            group_id: 17,
            group_name: 'GPT-不降智',
            model: 'gpt-6.2-sol',
            metrics: makeMetric(),
            health: makeHealth('healthy'),
            buckets: [
              {
                bucket_start: '2026-12-02T09:00:00Z',
                metrics: makeMetric({
                  success_requests: 10,
                  request_count: 10,
                  error_rate: 0,
                  output_tps: 45.6,
                  cache_rate: 0.825,
                  cache_rate_denominator: 500,
                  ttft: { sample_count: 10, p50_ms: 300, p90_ms: 420, p95_ms: 500, avg_ms: 310 },
                }),
                health: makeHealth('healthy'),
              },
            ],
          },
        ],
      })

    const wrapper = mountView()
    await flushPromises()

    expect(getMatrix).toHaveBeenCalledTimes(2)
    expect(wrapper.text()).toContain('100.0%')
    expect(wrapper.text()).toContain('420ms')
    expect(wrapper.text()).toContain('45.6 tok/s')
    expect(wrapper.text()).toContain('82.5%')
  })

  it('切换到1w展示56格，且生图模型显示平均出图速度与可用率', async () => {
    const endIso = '2026-12-06T14:00:00Z'
    getMatrix.mockResolvedValueOnce({
      coverage: {
        requested_start: '2026-12-05T14:00:00Z',
        requested_end: endIso,
        coverage_start: '2026-12-05T14:00:00Z',
        data_through: endIso,
        computed_at: endIso,
        aggregation_lag_seconds: 0,
        coverage_complete: true,
        bucket_seconds: 1800,
      },
      group_by: 'platform_group_model',
      items: [
        {
          platform: 'openai',
          group_id: 49,
          group_name: '生图专线',
          model: 'gpt-image-2',
          metrics: makeMetric({
            success_requests: 5,
            request_count: 5,
            duration: { sample_count: 5, p50_ms: 12000, p90_ms: 15000, p95_ms: 16000, avg_ms: 12300 },
          }),
          health: makeHealth('healthy'),
          buckets: [],
        },
      ],
    })
    // 1w 请求 mock
    getMatrix.mockResolvedValueOnce({
      coverage: {
        requested_start: '2026-11-29T14:00:00Z',
        requested_end: endIso,
        coverage_start: '2026-11-29T14:00:00Z',
        data_through: endIso,
        computed_at: endIso,
        aggregation_lag_seconds: 0,
        coverage_complete: true,
        bucket_seconds: 10800,
      },
      group_by: 'platform_group_model',
      items: [
        {
          platform: 'openai',
          group_id: 49,
          group_name: '生图专线',
          model: 'gpt-image-2',
          metrics: makeMetric({
            success_requests: 5,
            request_count: 5,
            duration: { sample_count: 5, p50_ms: 12000, p90_ms: 15000, p95_ms: 16000, avg_ms: 12300 },
          }),
          health: makeHealth('healthy'),
          buckets: [],
        },
      ],
    })

    const wrapper = mountView()
    await flushPromises()

    const weekBtn = wrapper.findAll('button').find((b) => b.text() === '最近1周')
    expect(weekBtn).toBeTruthy()
    await weekBtn!.trigger('click')
    await flushPromises()

    expect(wrapper.findAll('.krill-bar')).toHaveLength(56)
    expect(wrapper.text()).toContain('平均出图速度')
    expect(wrapper.text()).toContain('12.30s')
  })

  it('普通用户脱敏后request_count与sample_count为0时仍正常渲染告警格与底部三指标', async () => {
    const endIso = '2026-12-06T14:00:00Z'
    const endMs = Date.parse(endIso)
    const lastBucket = new Date(Math.floor((endMs - 1) / (1800 * 1000)) * 1800 * 1000).toISOString()
    const prevBucket = new Date((Math.floor((endMs - 1) / (1800 * 1000)) - 1) * 1800 * 1000).toISOString()

    getMatrix.mockResolvedValueOnce({
      coverage: {
        requested_start: '2026-12-05T14:00:00Z',
        requested_end: endIso,
        coverage_start: '2026-12-05T14:00:00Z',
        data_through: endIso,
        computed_at: endIso,
        aggregation_lag_seconds: 0,
        coverage_complete: true,
        bucket_seconds: 1800,
      },
      group_by: 'platform_group_model',
      items: [
        {
          platform: 'openai',
          group_id: 3,
          group_name: 'GPT-特惠',
          model: 'gpt-6.2-sol',
          metrics: makeMetric({
            // 全部脱敏清零，但保留分位与比率
            request_count: 0,
            cache_rate_denominator: 0,
            error_rate: 0.04,
            output_tps: 54.3,
            cache_rate: 0.912,
            ttft: { sample_count: 0, p50_ms: 310, p90_ms: 480, p95_ms: 520, avg_ms: 330 },
          }),
          health: makeHealth('healthy'),
          buckets: [
            {
              bucket_start: prevBucket,
              metrics: makeMetric({
                request_count: 0,
                cache_rate_denominator: 0,
                error_rate: 0,
                output_tps: 54.3,
                cache_rate: 0.912,
                ttft: { sample_count: 0, p50_ms: 310, p90_ms: 480, p95_ms: 520, avg_ms: 330 },
              }),
              health: makeHealth('healthy'),
            },
            {
              bucket_start: lastBucket,
              metrics: makeMetric({
                request_count: 0,
                error_rate: 0.48,
              }),
              health: makeHealth('critical'),
            },
          ],
        },
      ],
    })

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.findAll('.krill-bar.bar-critical')).toHaveLength(1)
    expect(wrapper.findAll('.krill-bar.bar-healthy')).toHaveLength(47)
    expect(wrapper.text()).toContain('99.0%')
    expect(wrapper.text()).toContain('480ms')
    expect(wrapper.text()).toContain('54.3 tok/s')
    expect(wrapper.text()).toContain('91.2%')
  })

  it('自动过滤后端返回的__other__内部汇总占位卡片', async () => {
    const endIso = '2026-12-06T14:00:00Z'
    getMatrix.mockResolvedValueOnce({
      coverage: {
        requested_start: '2026-12-05T14:00:00Z',
        requested_end: endIso,
        coverage_start: '2026-12-05T14:00:00Z',
        data_through: endIso,
        computed_at: endIso,
        aggregation_lag_seconds: 0,
        coverage_complete: true,
        bucket_seconds: 1800,
      },
      group_by: 'platform_group_model',
      items: [
        {
          platform: 'openai',
          group_id: 3,
          group_name: 'GPT-特惠',
          model: 'gpt-6.2-sol',
          metrics: makeMetric({
            success_requests: 5,
            request_count: 5,
            output_tps: 40.0,
            cache_rate: 0.5,
            cache_rate_denominator: 100,
            ttft: { sample_count: 5, p50_ms: 300, p90_ms: 400, p95_ms: 450, avg_ms: 320 },
          }),
          health: makeHealth('healthy'),
          buckets: [],
        },
        {
          platform: 'openai',
          group_id: 3,
          group_name: 'GPT-特惠',
          model: '__other__',
          metrics: makeMetric(),
          health: makeHealth('unknown'),
          buckets: [],
        },
      ],
    })

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.findAll('article.krill-status-card')).toHaveLength(1)
    expect(wrapper.text()).toContain('gpt-6.2-sol')
    expect(wrapper.text()).not.toContain('__other__')
    // 不会因为 __other__ 缺指标而额外触发 1w 兜底请求
    expect(getMatrix).toHaveBeenCalledTimes(1)
  })

  it('按平台大区块归类并支持顶部平台分类标签切换筛选，且遵循后端返回自定义顺序', async () => {
    const endIso = '2026-12-06T14:00:00Z'
    getMatrix.mockResolvedValueOnce({
      coverage: {
        requested_start: '2026-12-05T14:00:00Z',
        requested_end: endIso,
        coverage_start: '2026-12-05T14:00:00Z',
        data_through: endIso,
        computed_at: endIso,
        aggregation_lag_seconds: 0,
        coverage_complete: true,
        bucket_seconds: 1800,
      },
      group_by: 'platform_group_model',
      items: [
        {
          platform: 'openai',
          group_id: 47,
          group_name: 'GPT-不降智',
          model: 'gpt-6.2-sol',
          metrics: makeMetric({
            success_requests: 5,
            request_count: 5,
            output_tps: 42.0,
            cache_rate: 0.6,
            cache_rate_denominator: 100,
            ttft: { sample_count: 5, p50_ms: 300, p90_ms: 400, p95_ms: 450, avg_ms: 320 },
          }),
          health: makeHealth('healthy'),
          buckets: [],
        },
        {
          platform: 'anthropic',
          group_id: 31,
          group_name: 'claude-kiro-有缓',
          model: 'claude-opus-5-5',
          metrics: makeMetric({
            success_requests: 5,
            request_count: 5,
            output_tps: 80.0,
            cache_rate: 0.75,
            cache_rate_denominator: 100,
            ttft: { sample_count: 5, p50_ms: 400, p90_ms: 500, p95_ms: 550, avg_ms: 420 },
          }),
          health: makeHealth('healthy'),
          buckets: [],
        },
      ],
    })

    const wrapper = mountView()
    await flushPromises()

    // 全部视图下按后端顺序渲染 OpenAI -> Anthropic 两个平台大区块
    const blocks = wrapper.findAll('.oxa-platform-block')
    expect(blocks).toHaveLength(2)
    expect(blocks[0].text()).toContain('OpenAI')
    expect(blocks[1].text()).toContain('Anthropic')

    // 点击顶部平台标签切换到 Anthropic
    const anthropicTab = wrapper.findAll('[role="tab"]').find((b) => b.text().includes('Anthropic'))
    expect(anthropicTab).toBeTruthy()
    await anthropicTab!.trigger('click')
    await flushPromises()

    const filteredBlocks = wrapper.findAll('.oxa-platform-block')
    expect(filteredBlocks).toHaveLength(1)
    expect(filteredBlocks[0].text()).toContain('Anthropic')
    expect(filteredBlocks[0].text()).not.toContain('GPT-不降智')
  })

  it('底部指标优先展示所选大窗口综合汇总值，不被最后一个小格的偶然慢请求带偏', async () => {
    const endIso = '2026-12-06T14:00:00Z'
    const endMs = Date.parse(endIso)
    const lastBucket = new Date(Math.floor((endMs - 1) / (1800 * 1000)) * 1800 * 1000).toISOString()

    getMatrix.mockResolvedValueOnce({
      coverage: {
        requested_start: '2026-12-05T14:00:00Z',
        requested_end: endIso,
        coverage_start: '2026-12-05T14:00:00Z',
        data_through: endIso,
        computed_at: endIso,
        aggregation_lag_seconds: 0,
        coverage_complete: true,
        bucket_seconds: 1800,
      },
      group_by: 'platform_group_model',
      items: [
        {
          platform: 'openai',
          group_id: 47,
          group_name: 'GPT-不降智',
          model: 'gpt-6.2-sol',
          // 整个 24h 大窗口综合值：3.20s / 28.8 tok/s / 95.5%
          metrics: makeMetric({
            success_requests: 800,
            request_count: 800,
            error_rate: 0,
            output_tps: 28.8,
            cache_rate: 0.955,
            cache_rate_denominator: 50000,
            ttft: { sample_count: 800, p50_ms: 1200, p90_ms: 3200, p95_ms: 3800, avg_ms: 1400 },
          }),
          health: makeHealth('healthy'),
          buckets: [
            {
              bucket_start: lastBucket,
              // 最后一个 30m 小格刚好只有 1 条偶然慢请求
              metrics: makeMetric({
                success_requests: 1,
                request_count: 1,
                error_rate: 0,
                output_tps: 4.1,
                cache_rate: 0.4,
                cache_rate_denominator: 100,
                ttft: { sample_count: 1, p50_ms: 6800, p90_ms: 6800, p95_ms: 6800, avg_ms: 6800 },
              }),
              health: makeHealth('healthy'),
            },
          ],
        },
      ],
    })

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.text()).toContain('3.20s')
    expect(wrapper.text()).toContain('28.8 tok/s')
    expect(wrapper.text()).toContain('95.5%')
    expect(wrapper.text()).not.toContain('4.1 tok/s')
  })
})
