import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { ref } from 'vue'

import type { DashboardStats } from '@/types'
import DashboardView from '../DashboardView.vue'

const { getSnapshotV2, getUserUsageTrend, getUserSpendingRanking } = vi.hoisted(() => ({
  getSnapshotV2: vi.fn(),
  getUserUsageTrend: vi.fn(),
  getUserSpendingRanking: vi.fn()
}))

vi.mock('vue-chartjs', () => ({
  Line: { name: 'Line', props: ['data', 'options'], template: '<div class="line-chart" />' }
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    dashboard: {
      getSnapshotV2,
      getUserUsageTrend,
      getUserSpendingRanking
    }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: vi.fn()
  })
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({
    push: vi.fn()
  })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      locale: ref('en'),
      t: (key: string) => key
    })
  }
})

const formatLocalDate = (date: Date): string => {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

const createDashboardStats = (): DashboardStats => ({
  total_users: 0,
  today_new_users: 0,
  active_users: 0,
  hourly_active_users: 0,
  stats_updated_at: '',
  stats_stale: false,
  total_api_keys: 0,
  active_api_keys: 0,
  total_accounts: 0,
  normal_accounts: 0,
  error_accounts: 0,
  ratelimit_accounts: 0,
  overload_accounts: 0,
  total_requests: 0,
  total_input_tokens: 0,
  total_output_tokens: 0,
  total_cache_creation_tokens: 0,
  total_cache_read_tokens: 0,
  total_tokens: 0,
  total_cost: 0,
  total_actual_cost: 0,
  total_account_cost: 0,
  today_requests: 0,
  today_input_tokens: 0,
  today_output_tokens: 0,
  today_cache_creation_tokens: 0,
  today_cache_read_tokens: 0,
  today_tokens: 0,
  today_cost: 0,
  today_actual_cost: 0,
  today_account_cost: 0,
  average_duration_ms: 0,
  uptime: 0,
  rpm: 0,
  tpm: 0
})

describe('admin DashboardView', () => {
  beforeEach(() => {
    setActivePinia(createPinia())

    getSnapshotV2.mockReset()
    getUserUsageTrend.mockReset()
    getUserSpendingRanking.mockReset()

    getSnapshotV2.mockResolvedValue({
      stats: createDashboardStats(),
      trend: [],
      models: []
    })
    getUserUsageTrend.mockResolvedValue({
      trend: [],
      start_date: '',
      end_date: '',
      granularity: 'hour'
    })
    getUserSpendingRanking.mockResolvedValue({
      ranking: [],
      total_actual_cost: 0,
      total_requests: 0,
      total_tokens: 0,
      start_date: '',
      end_date: ''
    })
  })

  it('switches metrics and ignores a stale tokens response', async () => {
    let resolveTokens!: (value: any) => void
    getUserUsageTrend.mockImplementationOnce(() => new Promise(resolve => { resolveTokens = resolve }))
    getUserUsageTrend.mockResolvedValueOnce({ trend: [{ date: '2026-01-01', user_id: 2, username: 'spender', email: '', requests: 1, tokens: 10, cost: 5, actual_cost: 5 }] })
    const wrapper = mount(DashboardView, {
      global: { stubs: {
        AppLayout: { template: '<div><slot /></div>' }, LoadingSpinner: true,
        Icon: true, DateRangePicker: true, Select: true, ModelDistributionChart: true,
        TokenUsageTrend: true
      } }
    })
    await flushPromises()
    expect(getUserUsageTrend).toHaveBeenCalledWith(expect.objectContaining({ metric: 'tokens', limit: 12 }))
    await wrapper.findAll('button').find(button => button.text() === 'admin.dashboard.actualSpending')!.trigger('click')
    expect(getUserUsageTrend).toHaveBeenCalledWith(expect.objectContaining({ metric: 'actual_cost', limit: 12 }))
    await flushPromises()
    const chart = wrapper.findComponent({ name: 'Line' })
    expect(chart.props('data').datasets[0].data).toEqual([5])
    expect(chart.props('options').scales.y.ticks.callback(5)).toBe('$5.00')
    resolveTokens({ trend: [{ date: '2026-01-01', user_id: 1, username: 'tokens', email: '', requests: 1, tokens: 100, cost: 1, actual_cost: 1 }] })
    await flushPromises()
    expect(chart.props('data').datasets[0].data).toEqual([5])
  })

  it('does not show old metric data while refreshing the user ranking series', async () => {
    getUserUsageTrend.mockResolvedValueOnce({ trend: [{ date: '2026-01-01', user_id: 1, username: 'tokens', email: '', requests: 1, tokens: 100, cost: 1, actual_cost: 1 }] })
    let rejectSpending!: (reason: Error) => void
    getUserUsageTrend.mockImplementationOnce(() => new Promise((_resolve, reject) => { rejectSpending = reject }))
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {})
    try {
      const wrapper = mount(DashboardView, {
        global: { stubs: {
          LoadingSpinner: true, Icon: true, DateRangePicker: true, Select: true,
          ModelDistributionChart: true, TokenUsageTrend: true
        } }
      })
      await flushPromises()
      expect(wrapper.find('.line-chart').exists()).toBe(true)
      await wrapper.get('.oxa-slot-usertrend [role="radio"][aria-checked="false"]').trigger('click')
      expect(getUserUsageTrend).toHaveBeenLastCalledWith(expect.objectContaining({ metric: 'actual_cost' }))
      expect(getUserSpendingRanking).toHaveBeenCalledTimes(1)
      expect(wrapper.find('.line-chart').exists()).toBe(false)
      rejectSpending(new Error('network'))
      await flushPromises()
      expect(wrapper.get('.oxa-slot-usertrend [role="alert"]').text()).toBe('admin.dashboard.failedToLoad')
      expect(wrapper.find('.oxa-slot-usertrend [role="status"]').exists()).toBe(false)
      wrapper.unmount()
    } finally {
      consoleError.mockRestore()
    }
  })

  it('uses last 24 hours as default dashboard range', async () => {
    mount(DashboardView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          LoadingSpinner: true,
          Icon: true,
          DateRangePicker: true,
          Select: true,
          ModelDistributionChart: true,
          TokenUsageTrend: true,
          Line: true
        }
      }
    })

    await flushPromises()

    const now = new Date()
    const yesterday = new Date(now.getTime() - 24 * 60 * 60 * 1000)

    expect(getSnapshotV2).toHaveBeenCalledTimes(1)
    expect(getSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({
      start_date: formatLocalDate(yesterday),
      end_date: formatLocalDate(now),
      granularity: 'hour'
    }))
  })

  it('renders dedicated todayCost card with account cost, cache hit pill, latency health tone, and abnormal account badge', async () => {
    getSnapshotV2.mockResolvedValueOnce({
      stats: {
        ...createDashboardStats(),
        today_requests: 8682,
        total_requests: 250658,
        today_tokens: 491010000,
        total_tokens: 16460000000,
        today_input_tokens: 20000000,
        today_cache_read_tokens: 80000000,
        today_actual_cost: 34.95,
        today_account_cost: 28.12,
        total_actual_cost: 488.61,
        average_duration_ms: 10370,
        total_accounts: 50,
        normal_accounts: 48,
        error_accounts: 2,
        total_users: 469,
        today_new_users: 15,
        active_users: 12,
        hourly_active_users: 5
      },
      trend: [],
      models: []
    })

    const wrapper = mount(DashboardView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          LoadingSpinner: true,
          Icon: true,
          DateRangePicker: true,
          Select: true,
          ModelDistributionChart: true,
          TokenUsageTrend: true,
          Line: true
        }
      }
    })
    await flushPromises()

    const kpiText = wrapper.get('.oxa-admin-kpis').text()
    expect(kpiText).toContain('admin.dashboard.todayCost')
    expect(kpiText).toContain('$34.95')
    expect(kpiText).toContain('$28.12')
    expect(kpiText).toContain('80%')
    expect(wrapper.get('.oxa-admin-kpi-value.is-cost').text()).toBe('$34.95')
    expect(wrapper.find('.oxa-admin-kpis .oxa-kpi-pill.is-neutral').text()).toContain('10.37s')

    const stripText = wrapper.get('.oxa-admin-asset-strip').text()
    expect(stripText).toContain('admin.dashboard.abnormalShort')
    expect(stripText).toContain('admin.dashboard.todayNewShort')
    expect(stripText).toContain('admin.dashboard.hourlyActiveShort')
  })

  it('marks average response as danger when latency exceeds 30s', async () => {
    getSnapshotV2.mockResolvedValueOnce({
      stats: {
        ...createDashboardStats(),
        average_duration_ms: 32500
      },
      trend: [],
      models: []
    })

    const wrapper = mount(DashboardView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          LoadingSpinner: true,
          Icon: true,
          DateRangePicker: true,
          Select: true,
          ModelDistributionChart: true,
          TokenUsageTrend: true,
          Line: true
        }
      }
    })
    await flushPromises()

    expect(wrapper.find('.oxa-admin-kpis .oxa-kpi-pill.is-danger').text()).toContain('32.50s')
  })
})
