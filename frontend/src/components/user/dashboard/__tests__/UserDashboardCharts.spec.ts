import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import UserDashboardCharts from '../UserDashboardCharts.vue'

vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key })
}))

describe('user dashboard chart states', () => {
  it('shows distinct loading, empty and failed states in both charts', async () => {
    const wrapper = mount(UserDashboardCharts, {
      props: { loading: true, startDate: '2026-12-03', endDate: '2026-12-04', granularity: 'day', trend: [], models: [] },
      global: { stubs: { DateRangePicker: true, TokenUsageTrend: true, LoadingSpinner: true } }
    })
    expect(wrapper.findAll('[aria-busy="true"]')).toHaveLength(2)
    expect(wrapper.findAll('.oxa-chart-loading')).toHaveLength(2)

    await wrapper.setProps({ loading: false })
    expect(wrapper.findAll('[role="status"]').map(node => node.text())).toEqual(['dashboard.noDataAvailable', 'dashboard.noDataAvailable'])
    expect(wrapper.find('.oxa-frame-tick, .oxa-frame-x').exists()).toBe(false)

    await wrapper.setProps({ loadError: true })
    expect(wrapper.findAll('[role="alert"]').map(node => node.text())).toEqual(['dashboard.loadFailed', 'dashboard.loadFailed'])
    wrapper.unmount()
  })
})
