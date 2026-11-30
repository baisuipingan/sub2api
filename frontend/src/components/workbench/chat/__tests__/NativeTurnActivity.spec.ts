import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import NativeTurnActivity from '../NativeTurnActivity.vue'
import type { NativeToolActivity } from '@/workbench-native/presentation'

function search(id: string, preview: string): NativeToolActivity {
  return {
    kind: 'tool', id, batchId: 'batch-1', label: '联网搜索', state: 'done', preview, input: preview,
    result: '上海天气', sources: [
      { url: 'https://example.test/weather', title: '上海天气' },
      { url: 'javascript:alert(1)', title: '无效链接' },
    ],
  }
}

describe('native turn activity', () => {
  it('uses one disclosure for a single tool and retains useful metadata', () => {
    const wrapper = mount(NativeTurnActivity, { props: { items: [{ ...search('first', '上海天气预报'), durationMs: 3400 }] } })

    expect(wrapper.findAll('details')).toHaveLength(1)
    expect(wrapper.get('summary').get('.native-activity-excerpt').text()).toBe('上海天气预报')
    expect(wrapper.get('.native-activity-time').text()).toBe('用时 3 秒')
    expect(wrapper.get('.native-activity-sources a').attributes('href')).toBe('https://example.test/weather')
    expect(wrapper.get('.native-activity-sources a').attributes('rel')).toBe('noopener noreferrer')
    expect(wrapper.text()).not.toContain('无效链接')
  })

  it('groups adjacent calls and lets the reader expand each call in order', () => {
    const wrapper = mount(NativeTurnActivity, {
      props: { items: [search('first', '上海天气预报'), search('second', '上海未来七天降雨')] },
    })

    const group = wrapper.get('details')
    expect(wrapper.findAll('details')).toHaveLength(3)
    expect(group.get('summary').text()).toContain('2 项')
    expect(group.get('summary .native-activity-excerpt').text()).toBe('上海天气预报 · 上海未来七天降雨')
    expect(group.attributes('open')).toBeUndefined()
    expect(group.findAll('details').every(step => step.attributes('open') === undefined)).toBe(true)
    expect(group.findAll('.native-activity-step-line .native-activity-excerpt').map(item => item.text())).toEqual([
      '上海天气预报', '上海未来七天降雨',
    ])
  })

  it('exposes the actual running call even when it follows completed calls in a batch', async () => {
    const before = search('first', '当前天气')
    const current: NativeToolActivity = { ...search('second', '未来天气'), state: 'running', result: undefined, sources: [] }
    const wrapper = mount(NativeTurnActivity, { props: { items: [before, current] } })

    const batch = wrapper.get('details')
    expect(batch.attributes('open')).toBeDefined()
    expect(batch.get(':scope > summary .native-activity-excerpt').text()).toBe('未来天气')
    expect(batch.get(':scope > summary .native-activity-status').text()).toBe('进行中')

    await wrapper.setProps({ items: [before, { ...current, preview: '' }] })
    expect(batch.find(':scope > summary .native-activity-excerpt').exists()).toBe(false)

    await wrapper.setProps({ items: [before, { ...current, state: 'failed' }] })
    expect(batch.attributes('open')).toBeUndefined()
    expect(batch.get(':scope > summary .native-activity-status').text()).toBe('失败')
  })

  it('keeps different batches and intervening reasoning in chronological order', () => {
    const wrapper = mount(NativeTurnActivity, { props: { items: [
      { ...search('first', '当前天气'), batchId: 'batch-1' },
      { ...search('second', '未来天气'), batchId: 'batch-2' },
      { kind: 'reasoning', id: 'summary', summary: '汇总相关资料' },
      { ...search('third', '风力'), batchId: 'batch-2' },
    ] } })
    expect(wrapper.findAll('summary .native-activity-excerpt').map(item => item.text())).toEqual([
      '当前天气', '未来天气', '汇总相关资料', '风力',
    ])
  })

  it('keeps older calls separate when their original batch was not recorded', () => {
    const wrapper = mount(NativeTurnActivity, { props: { items: [
      { ...search('first', '当前天气'), batchId: undefined },
      { ...search('second', '未来天气'), batchId: undefined },
    ] } })
    expect(wrapper.findAll('.native-activity-row')).toHaveLength(2)
  })

  it('renders state without an empty disclosure and excludes unapproved preview actions', () => {
    const wrapper = mount(NativeTurnActivity, { props: { items: [{
      kind: 'tool', id: 'pending', label: '生成文件', state: 'pending', preview: '',
      sources: [{ url: 'https://user:password@example.test/file', title: '含凭据的网址' }],
      generatedVersionId: 'unavailable',
    }], previewableFileIds: new Set(['available']) } })

    expect(wrapper.text()).toContain('等待执行')
    expect(wrapper.find('details').exists()).toBe(false)
    expect(wrapper.find('button').exists()).toBe(false)
    expect(wrapper.find('a').exists()).toBe(false)
  })

  it('emits preview for an available generated file outside the disclosure summary', async () => {
    const wrapper = mount(NativeTurnActivity, { props: { items: [{
      kind: 'tool', id: 'done', label: '生成文件', state: 'done', preview: '海报.html',
      result: '海报.html', sources: [], generatedVersionId: 'available',
    }], previewableFileIds: new Set(['available']) } })

    expect(wrapper.find('summary button').exists()).toBe(false)
    await wrapper.get('button').trigger('click')
    expect(wrapper.emitted('preview')).toEqual([['available']])
    expect(wrapper.get('details').attributes('open')).toBeUndefined()
  })

  it('lists each eligible file once when a tool delivers more than one', async () => {
    const wrapper = mount(NativeTurnActivity, { props: { items: [{
      kind: 'tool', id: 'delivery', label: '交付文件', state: 'done', preview: '2 个文件',
      sources: [], deliveredVersionIds: ['one', 'missing', 'one', 'two'],
    }], previewableFileIds: new Set(['one', 'two']) } })

    const buttons = wrapper.findAll('button')
    expect(buttons).toHaveLength(2)
    expect(wrapper.find('summary button').exists()).toBe(false)
    await buttons[1]!.trigger('click')
    expect(wrapper.emitted('preview')).toEqual([['two']])
  })
})
