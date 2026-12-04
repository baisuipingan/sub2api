import { flushPromises, shallowMount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import UserDashboardCharts from '@/components/user/dashboard/UserDashboardCharts.vue'
import DashboardView from '../DashboardView.vue'

const mocks = vi.hoisted(() => ({
  getDashboardStats: vi.fn(),
  getDashboardTrend: vi.fn(),
  getDashboardModels: vi.fn(),
  getByDateRange: vi.fn(),
  getMyPlatformQuotas: vi.fn(),
  refreshUser: vi.fn(),
}))

vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: { balance: 10 },
    isSimpleMode: false,
    refreshUser: mocks.refreshUser,
  }),
}))

vi.mock('@/api/usage', () => ({
  usageAPI: {
    getDashboardStats: mocks.getDashboardStats,
    getDashboardTrend: mocks.getDashboardTrend,
    getDashboardModels: mocks.getDashboardModels,
    getByDateRange: mocks.getByDateRange,
  },
}))

vi.mock('@/api/user', () => ({
  getMyPlatformQuotas: mocks.getMyPlatformQuotas,
}))

const stats = { today_actual_cost: 0.73, today_requests: 2 }

beforeEach(() => {
  mocks.getDashboardStats.mockReset().mockResolvedValue(stats)
  mocks.getDashboardTrend.mockReset().mockResolvedValue({ trend: [] })
  mocks.getDashboardModels.mockReset().mockResolvedValue({ models: [] })
  mocks.getByDateRange.mockReset().mockResolvedValue({ items: [] })
  mocks.getMyPlatformQuotas.mockReset().mockResolvedValue({ platform_quotas: [] })
  mocks.refreshUser.mockReset().mockResolvedValue(undefined)
})

afterEach(() => {
  vi.restoreAllMocks()
})

describe('DashboardView', () => {
  it('shows a retry action after the initial stats request fails', async () => {
    let rejectStats!: (error: Error) => void
    mocks.getDashboardStats.mockReturnValueOnce(new Promise((_, reject) => {
      rejectStats = reject
    }))
    const wrapper = shallowMount(DashboardView)
    await nextTick()
    expect(wrapper.get('[role="status"]').attributes('aria-label')).toBe('common.loading')
    rejectStats(new Error('Unavailable'))
    await flushPromises()

    expect(wrapper.get('[role="alert"]').text()).toBe('dashboard.loadFailed')
    await wrapper.get('button').trigger('click')
    await flushPromises()

    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.getComponent({ name: 'UserDashboardStats' }).props('stats')).toEqual(stats)
    expect(mocks.getDashboardStats).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('loads stats even when refreshing the user fails', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {})
    mocks.refreshUser.mockRejectedValueOnce(new Error('Unavailable'))
    const wrapper = shallowMount(DashboardView)
    await flushPromises()

    expect(wrapper.getComponent({ name: 'UserDashboardStats' }).props('stats')).toEqual(stats)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('only retains results for the selected range during a failed chart refresh', async () => {
    const trend = [{ date: '2026-01-02', total_tokens: 42 }]
    mocks.getDashboardTrend.mockResolvedValueOnce({ trend })
    const wrapper = shallowMount(DashboardView)
    await flushPromises()
    const charts = wrapper.getComponent(UserDashboardCharts)
    expect(charts.props('trend')).toEqual(trend)

    mocks.getDashboardTrend.mockRejectedValueOnce(new Error('Unavailable'))
    charts.vm.$emit('refresh')
    await flushPromises()
    expect(charts.props('trend')).toEqual(trend)
    expect(charts.props('loadError')).toBe(true)

    mocks.getDashboardTrend.mockRejectedValueOnce(new Error('Unavailable'))
    charts.vm.$emit('update:startDate', '2026-01-01')
    charts.vm.$emit('dateRangeChange', { startDate: '2026-01-01' })
    await flushPromises()
    expect(charts.props('trend')).toEqual([])
    expect(charts.props('loadError')).toBe(true)
    wrapper.unmount()
  })
})
