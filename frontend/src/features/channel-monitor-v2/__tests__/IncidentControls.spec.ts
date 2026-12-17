import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import IncidentSettings from '../IncidentSettings.vue'
import IncidentDiagnostics from '../IncidentDiagnostics.vue'
import type { IncidentPolicy, IncidentReport } from '@/api/channelMonitorV2'
import Select from '@/components/common/Select.vue'
import zh from '@/i18n/locales/zh/channelMonitorV2'

const { getProbeOptions, verifyIncident } = vi.hoisted(() => ({
  getProbeOptions: vi.fn(), verifyIncident: vi.fn(),
}))
vi.mock('@/api/channelMonitorV2', () => ({ getProbeOptions, verifyIncident }))
const i18n = () => createI18n({ legacy: false, locale: 'zh', messages: { zh } })

describe('channel incident controls', () => {
  it('warns when Ops has no recipients, and limits choices to configured groups', async () => {
    getProbeOptions.mockResolvedValue({
      keys: [
        { id: 23, group_id: 5, group_name: 'Kiro', name: 'Monitor' },
        { id: 24, group_id: 6, group_name: 'Hidden', name: 'Hidden key' },
      ],
      ops_enabled: true, recipient_count: 0, recovery_enabled: false,
    })
    const policy: IncidentPolicy = { auto_probe: false, daily_limit: 12, reminder_minutes: 30, email: true, recovery_email: true, bindings: [] }
    const wrapper = mount(IncidentSettings, {
      props: { modelValue: policy, groupIds: [5], disabled: false },
      global: { plugins: [i18n()], stubs: { teleport: true } },
    })
    await flushPromises()
    expect(wrapper.text()).toContain('收件人为空')
    expect(wrapper.text()).toContain('尚未启用恢复通知')
    await wrapper.findAll('button').find((b) => b.text() === '仅配置手动验证')!.trigger('click')
    const select = wrapper.findAllComponents(Select).at(-1)!
    expect(select.props('options')).toEqual([{ value: 23, label: 'Kiro · Monitor · #23' }])
    select.vm.$emit('update:modelValue', 23)
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text() === '添加分组')!.trigger('click')
    await wrapper.get('input[type="text"]').setValue('opus, sonnet, opus')
    expect(policy.auto_probe).toBe(false)
    expect(policy.bindings).toEqual([{ group_id: 5, key_id: 23, models: ['opus', 'sonnet'] }])
    expect(wrapper.text()).toContain('流式')
    wrapper.unmount()
  })

  it('shows no percentage for an empty denominator, then confirms the exact incident and key', async () => {
    verifyIncident.mockResolvedValue('pass')
    const report: IncidentReport = {
      start: new Date().toISOString(), data_through: null, delayed: false, bucket_seconds: 1800, refresh_interval_seconds: 60,
      items: [{ platform: 'anthropic', group_id: 1, group_name: 'Kiro', model: 'opus', status: 'pending',
        slots: ['pending'], diagnostics: { ok: 0, failed: 0, uncertain: 3, excluded: 5, probe_count: 0, incident_id: 9, probe_key_id: 23 } }],
    }
    const wrapper = mount(IncidentDiagnostics, {
      props: { report, failed: false },
      global: { plugins: [i18n()], stubs: { ConfirmDialog: {
        props: ['message', 'show'], emits: ['confirm'],
        template: '<button v-if="show" class="confirm" @click="$emit(\'confirm\')">{{ message }}</button>',
      } } },
    })
    expect(wrapper.text()).not.toContain('%')
    await wrapper.get('button').trigger('click')
    expect(verifyIncident).not.toHaveBeenCalled()
    expect(wrapper.get('.confirm').text()).toContain('Key #23')
    await wrapper.get('.confirm').trigger('click')
    await flushPromises()
    expect(verifyIncident).toHaveBeenCalledWith(9, 23)
    expect(wrapper.emitted('verified')).toHaveLength(1)
    expect(wrapper.text()).toContain('验证通过')
    wrapper.unmount()
  })
})
