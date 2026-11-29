import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import NativeTurnActivity from '../NativeTurnActivity.vue'
import type { NativeToolActivity } from '@/workbench-native/presentation'

function search(id: string, preview: string): NativeToolActivity {
  return {
    kind: 'tool', id, label: '联网搜索', state: 'done', preview, input: preview,
    result: '上海天气', sources: [
      { url: 'https://example.test/weather', title: '上海天气' },
      { url: 'javascript:alert(1)', title: '无效链接' },
    ],
  }
}

describe('native turn activity', () => {
  it('groups parallel search calls while keeping their own summaries and safe sources', () => {
    const wrapper = mount(NativeTurnActivity, {
      props: { items: [search('first', '上海天气预报'), search('second', '上海未来七天降雨')] },
    })

    const groups = wrapper.findAll('.native-activity-group')
    expect(groups).toHaveLength(1)
    expect(groups[0].get('summary').text()).toContain('2 项')
    expect(groups[0].get('.bs-chat-tool-group-preview').text()).toBe('上海天气预报 · 上海未来七天降雨')
    expect(groups[0].attributes('open')).toBeUndefined()
    expect(groups[0].findAll('.native-activity-preview').map(item => item.text())).toEqual([
      '上海天气预报', '上海未来七天降雨',
    ])
    expect(wrapper.findAll('a').map(link => link.attributes('href'))).toEqual([
      'https://example.test/weather', 'https://example.test/weather',
    ])
  })
  it('keeps sequential model batches separately expandable', () => {
    const wrapper = mount(NativeTurnActivity, { props: { items: [
      { ...search('first', '当前天气'), batchId: 'batch-1' },
      { ...search('second', '未来天气'), batchId: 'batch-2' },
    ] } })
    expect(wrapper.findAll('.native-activity-group')).toHaveLength(2)
  })
})
