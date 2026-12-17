import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ChannelStatusV2View from '../ChannelStatusV2View.vue'
import zhChannelMonitorV2 from '@/i18n/locales/zh/channelMonitorV2'
import type { IncidentReport, IncidentRow, IncidentStatus } from '@/api/channelMonitorV2'

const { getAvailability, replaceRoute, query } = vi.hoisted(() => ({
  getAvailability: vi.fn(),
  replaceRoute: vi.fn(() => Promise.resolve()),
  query: {} as Record<string, string>,
}))
vi.mock('@/api/channelMonitorV2', () => ({ getAvailability }))
vi.mock('vue-router', () => ({
  useRoute: () => ({ query }),
  useRouter: () => ({ replace: replaceRoute }),
}))
vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    locale: { value: 'zh-CN' },
    t: (key: string) => {
      let value: unknown = zhChannelMonitorV2
      for (const part of key.split('.')) value = (value as Record<string, unknown>)?.[part]
      return typeof value === 'string' ? value : key
    },
  }),
}))
function row(model = '', status: IncidentStatus = 'clear', count = 48): IncidentRow {
  return { model, status, platform: 'anthropic', group_id: 8, group_name: 'Kiro', slots: Array(count).fill('clear') }
}
function report(items: IncidentRow[] = [row(), row('opus')]): IncidentReport {
  return {
    items, delayed: false, data_through: '2026-12-17T10:00:00Z',
    start: '2026-12-16T10:00:00Z', refresh_interval_seconds: 60, bucket_seconds: 1800,
  }
}
const mountView = () => mount(ChannelStatusV2View, { global: { stubs: { Icon: true, EmptyState: true, ProviderIcon: true } } })
const mounted: ReturnType<typeof mountView>[] = []
function view() {
  const wrapper = mountView()
  mounted.push(wrapper)
  return wrapper
}

describe('ChannelStatusV2View', () => {
  beforeEach(() => {
    for (const key of Object.keys(query)) delete query[key]
    getAvailability.mockReset().mockResolvedValue(report())
    replaceRoute.mockClear()
  })
  afterEach(() => { mounted.splice(0).forEach((wrapper) => wrapper.unmount()) })

  it('静默和正常采用同一状态，不请求历史兜底或显示调用量、评分与耗时', async () => {
    const wrapper = view()
    await flushPromises()
    expect(getAvailability).toHaveBeenCalledTimes(1)
    expect(getAvailability).toHaveBeenCalledWith(expect.objectContaining({ range: '1d' }), false, expect.any(AbortSignal))
    expect(wrapper.findAll('[data-state="clear"]')).toHaveLength(48)
    expect(wrapper.text()).toContain('当前未发现服务异常')
    expect(wrapper.text()).not.toMatch(/%|可用率|TPS|缓存率|首字|静默|无人调用/)
    const track = wrapper.get('[role="slider"]')
    await track.trigger('focus')
    await track.trigger('keydown', { key: 'Home' })
    expect(track.attributes('aria-valuenow')).toBe('1')
    expect(wrapper.text()).toContain('该时段未发现服务异常')
    await track.trigger('keydown', { key: 'ArrowRight' })
    expect(track.attributes('aria-valuenow')).toBe('2')
  })

  it('当前状态独立于历史，保留故障格、恢复标记和数据空洞', async () => {
    const item = row('opus', 'recovered')
    item.slots.splice(0, 4, 'stale', 'down', 'pending', 'recovered')
    getAvailability.mockResolvedValueOnce(report([row(), item]))
    const wrapper = view()
    await flushPromises()
    expect(wrapper.text()).toContain('当前未发现服务异常')
    expect(wrapper.text()).toContain('已恢复')
    for (const value of ['stale', 'down', 'pending', 'recovered']) {
      expect(wrapper.findAll(`[data-state="${value}"]`)).toHaveLength(1)
    }
  })

  it('故障影响无请求模型，刷新失败保留上次已知状态并提示延迟', async () => {
    getAvailability.mockResolvedValueOnce(report([row('', 'down'), { ...row('sonnet', 'down'), inherited: true }]))
    const wrapper = view()
    await flushPromises()
    expect(wrapper.text()).toContain('受所属分组影响')
    expect(wrapper.text()).toContain('部分渠道存在异常')
    getAvailability.mockRejectedValueOnce(new Error('offline'))
    await wrapper.get('[aria-label="刷新渠道状态"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('状态更新延迟')
    expect(wrapper.text()).toContain('受所属分组影响')
    expect(wrapper.text()).not.toContain('当前未发现服务异常')
  })

  it('首次读取失败和采集滞后都不能显示正常', async () => {
    getAvailability.mockRejectedValueOnce(new Error('offline'))
    const wrapper = view()
    await flushPromises()
    expect(wrapper.text()).toContain('暂时无法读取')
    expect(wrapper.text()).not.toContain('当前未发现服务异常')
    getAvailability.mockResolvedValueOnce({ ...report(), delayed: true })
    await wrapper.get('[aria-label="刷新渠道状态"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('状态更新延迟')
    expect(wrapper.text()).not.toContain('当前未发现服务异常')
  })

  it('范围切换保留筛选条件，7 天展示 56 格，3 天展示 48 格', async () => {
    query.platform = 'anthropic'
    const wrapper = view()
    await flushPromises()
    for (const [range, label, count] of [['1w', '最近1周', 56], ['3d', '最近3天', 48]] as const) {
      getAvailability.mockResolvedValueOnce(report([row('', 'clear', count), row('opus', 'clear', count)]))
      await wrapper.findAll('button').find((button) => button.text() === label)!.trigger('click')
      await flushPromises()
      expect(wrapper.findAll('[data-state]')).toHaveLength(count)
      expect(replaceRoute).toHaveBeenLastCalledWith({ query: { range, platform: 'anthropic' } })
    }
  })

  it('按后台顺序展示平台，切换时只汇总当前可见事件', async () => {
    const oai = { platform: 'openai', group_id: 9, group_name: 'OpenAI A' }
    getAvailability.mockResolvedValueOnce(report([{ ...row(), ...oai }, { ...row('gpt'), ...oai }, row('', 'partial'), row('opus', 'down')]))
    const wrapper = view()
    await flushPromises()
    expect(wrapper.findAll('h2').map((h) => h.text())).toEqual(['OpenAI A', 'Kiro'])
    await wrapper.findAll('button').find((button) => button.text() === 'OpenAI')!.trigger('click')
    expect(wrapper.text()).not.toContain('Kiro')
    expect(wrapper.text()).toContain('当前未发现服务异常')
    expect(getAvailability).toHaveBeenCalledTimes(1)
  })
})
