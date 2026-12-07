import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import NativeTurnActivity from '../NativeTurnActivity.vue'
import { projectToolActivity, type NativeToolActivity } from '@/workbench-native/presentation'
import { workspaceReadErrorLabels } from '@/workbench-native/workspaceReadErrors'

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
  it('offers cancellation only for a live child that has not begun stopping', async () => {
    const activity: NativeToolActivity = {
      kind: 'tool', id: 'delegate', label: '委派只读分析', toolName: 'delegate_readonly', state: 'running', preview: '', sources: [],
      childRuns: [
        { id: 'active-child', label: '文件检查', status: 'running', model_calls: 1, tool_calls: 0 },
        { id: 'stopping-child', label: '独立核对', status: 'stopping', model_calls: 1, tool_calls: 0 },
      ],
    }
    const wrapper = mount(NativeTurnActivity, { props: { items: [activity], canStopChild: true } })
    expect(wrapper.findAll('button')).toHaveLength(1)
    await wrapper.get('button[aria-label="停止子任务 文件检查"]').trigger('click')
    expect(wrapper.emitted('stop-child')).toEqual([['active-child']])
    expect(wrapper.text()).toContain('正在停止')
    await wrapper.setProps({ canStopChild: false })
    expect(wrapper.find('button').exists()).toBe(false)
  })

  it('uses one disclosure for a single tool and retains useful metadata', () => {
    const wrapper = mount(NativeTurnActivity, { props: { items: [{ ...search('first', '上海天气预报'), durationMs: 3400 }] } })

    expect(wrapper.findAll('details')).toHaveLength(1)
    expect(wrapper.get('summary').get('.native-activity-excerpt').text()).toBe('上海天气预报')
    expect(wrapper.get('.native-activity-time').text()).toBe('用时 3 秒')
    expect(wrapper.get('.native-activity-sources a').attributes('href')).toBe('https://example.test/weather')
    expect(wrapper.get('.native-activity-sources a').attributes('rel')).toBe('noopener noreferrer')
    expect(wrapper.text()).not.toContain('无效链接')
  })

  it('shows technical tool details on expansion and keeps the summary compact', () => {
    const parameters = '{\n  "name": "snake.html",\n  "text": "<img src=x onerror=alert(1)>…"\n}'
    const wrapper = mount(NativeTurnActivity, { props: { items: [{
      kind: 'tool', id: 'write', label: '生成文本文件', state: 'done', preview: 'snake.html',
      toolName: 'write_text', parameters, result: 'snake.html', sources: [], durationMs: 5,
    }] } })

    expect(wrapper.get('summary').text()).not.toContain('write_text')
    expect(wrapper.get('summary').text()).toContain('snake.html')
    expect(wrapper.get('summary').text()).toContain('已完成')
    expect(wrapper.get('.native-activity-invocation dd > code').text()).toBe('write_text')
    expect(wrapper.get('.native-activity-invocation pre code').element.textContent).toBe(parameters)
    expect(wrapper.get('.native-activity-detail').text()).toContain('snake.html')
    expect(wrapper.get('.native-activity-time').text()).toBe('用时不到 1 秒')
    expect(wrapper.find('img').exists()).toBe(false)
  })

  it('keeps different file ranges and parameters visible within a read batch', () => {
    const wrapper = mount(NativeTurnActivity, { props: { items: [0, 8000].map(offset => ({
      kind: 'tool', id: `read-${offset}`, batchId: 'reads', label: '读取文本', state: 'done',
      preview: '读取 8000 个字符', input: `snake.html · 从字符 ${offset} 开始`,
      toolName: 'read_text', parameters: JSON.stringify({ offset }), sources: [],
    })) } })

    expect(wrapper.get('summary .native-activity-excerpt').text()).toBe('snake.html · 从字符 0 开始 · snake.html · 从字符 8000 开始')
    expect(wrapper.findAll('.native-activity-step-line .native-activity-excerpt').map(item => item.text())).toEqual([
      'snake.html · 从字符 0 开始', 'snake.html · 从字符 8000 开始',
    ])
    expect(wrapper.findAll('.native-activity-invocation pre code').map(item => item.text())).toEqual(['{"offset":0}', '{"offset":8000}'])
  })

  it('shows failed nested reads even when a script completed and keeps raw errors private', () => {
    const activity = projectToolActivity('code', { type: 'toolCall', id: 'code', name: 'execute_code', arguments: {} }, new Map(), 'done', {
      content: [{ type: 'text', text: '/Users/example/private/tool-error' }],
      details: { code_mode_calls: [
        { tool_name: 'list_workspace_files', state: 'done' },
        { tool_name: 'read_text', state: 'failed', error_code: 'UNSUPPORTED_TEXT' },
        { tool_name: 'read_text', state: 'failed', error_code: '/Users/example/private/path' },
      ] },
    })
    const wrapper = mount(NativeTurnActivity, { props: { items: [activity] } })

    expect(wrapper.get('summary').text()).toContain('2 项失败')
    expect(wrapper.get('.native-activity-sources').text()).toContain(workspaceReadErrorLabels.UNSUPPORTED_TEXT)
    expect(wrapper.text()).not.toContain('/Users/example/private')
  })

  it('surfaces script failure reason when execute_code fails after nested reads succeeded', () => {
    const activity = projectToolActivity('code-fail', { type: 'toolCall', id: 'code-fail', name: 'execute_code', arguments: { code: 'throw new Error("boom")' } }, new Map(), 'failed', {
      content: [{ type: 'text', text: JSON.stringify({ status: 'failed', error: 'ReferenceError: window is not defined' }) }],
      details: {
        code_mode_calls: [
          { tool_name: 'read_text', state: 'done', duration_ms: 12 },
          { tool_name: 'read_text', state: 'done', duration_ms: 14 },
        ],
        script_error: 'ReferenceError: window is not defined',
      },
    })
    const wrapper = mount(NativeTurnActivity, { props: { items: [activity] } })

    expect(wrapper.get('summary').text()).toContain('调用 2 个工作区工具 · 脚本报错：ReferenceError: window is not defined')
    expect(wrapper.get('summary').text()).toContain('失败')
  })

  it('labels completed file listings using their reported workspace scope', () => {
    const call = { type: 'toolCall' as const, id: 'list', name: 'list_workspace_files', arguments: {} }
    const activity = (scope?: string) => projectToolActivity('list', call, new Map(), 'done', {
      content: [], details: { scope, files: [] },
    })
    expect(activity('project').label).toBe('查看项目文件')
    expect(activity('conversation').label).toBe('查看对话文件')
    expect(activity().label).toBe('查看对话文件')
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

  it('reads emphasis as plain text without consuming literal punctuation or activating markup', () => {
    const wrapper = mount(NativeTurnActivity, { props: { items: [{
      kind: 'reasoning', id: 'summary',
      summary: '**检查 *已有* 结果**\n\n读取 `snake_file.html`，核对 2 * 2。<img src=x onerror=alert(1)>',
    }] } })

    const text = '检查 已有 结果 读取 snake_file.html，核对 2 * 2。<img src=x onerror=alert(1)>'
    expect(wrapper.get('summary .native-activity-excerpt').text()).toBe(text)
    expect(wrapper.get('summary').attributes('title')).toBe(text)
    expect(wrapper.get('p').element.textContent).toContain('检查 已有 结果\n\n读取')
    expect(wrapper.find('img').exists()).toBe(false)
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

  it('keeps a live batch expanded while the next call is only waiting to start', async () => {
    // 串行执行时，上一条刚完成、下一条尚未转为 running 的瞬间整批只有 pending，
    // 此前 open 会被摘掉导致整块折叠再展开，表现为每完成一条就“整页闪一下”。
    const call = (id: string, state: NativeToolActivity['state']): NativeToolActivity => ({ ...search(id, id), state })
    const wrapper = mount(NativeTurnActivity, { props: { items: [call('a', 'running'), call('b', 'pending')] } })
    const batch = () => wrapper.get('.native-activity-disclosure')
    expect(batch().attributes('open')).toBeDefined()

    await wrapper.setProps({ items: [call('a', 'done'), call('b', 'pending')] })
    expect(batch().attributes('open')).toBeDefined()

    await wrapper.setProps({ items: [call('a', 'done'), call('b', 'running')] })
    expect(batch().attributes('open')).toBeDefined()

    // 全部结束后仍交还给用户自己的展开/折叠选择
    await wrapper.setProps({ items: [call('a', 'done'), call('b', 'done')] })
    expect(batch().attributes('open')).toBeUndefined()
  })

  it('offers preview for every available file produced by a patch', async () => {
    const wrapper = mount(NativeTurnActivity, { props: { items: [{
      kind: 'tool', id: 'patch', label: '应用文件补丁', state: 'done', preview: '2 个文件',
      toolName: 'apply_patch', sources: [], generatedVersionId: 'first', generatedVersionIds: ['first', 'second', 'missing'],
    }], previewableFileIds: new Set(['first', 'second']) } })

    const buttons = wrapper.findAll('button')
    expect(buttons).toHaveLength(2)
    expect(wrapper.find('summary button').exists()).toBe(false)
    await buttons[1]!.trigger('click')
    expect(wrapper.emitted('preview')).toEqual([['second']])
  })

  it('renders nested web_search and web_read targets, error details, and collected sources inside execute_code', () => {
    const activity = projectToolActivity(
      'code-web',
      { type: 'toolCall', id: 'exec-web', name: 'execute_code', arguments: { code: 'await tools.web_search({query:"cursor"})' } },
      new Map(),
      'done',
      {
        content: [{ type: 'text', text: '{"status":"completed"}' }],
        details: {
          code_mode_calls: [
            { tool_name: 'web_search', state: 'done', duration_ms: 120, target: 'cursor pricing' },
            { tool_name: 'web_read', state: 'failed', target: 'https://blocked.test/pricing', error_detail: '目标网站拒绝访问（WEB_READ_ACCESS_DENIED）' },
          ],
          sources: [
            { url: 'https://cursor.com/pricing', title: 'Cursor 定价', snippet: 'Pro $20' },
          ],
        },
        durationMs: 300,
      },
    )

    expect(activity.result).toBe('调用 2 个工具，1 项失败')
    expect(activity.sources).toEqual([{ url: 'https://cursor.com/pricing', title: 'Cursor 定价', snippet: 'Pro $20' }])

    const wrapper = mount(NativeTurnActivity, { props: { items: [activity] } })
    expect(wrapper.text()).toContain('调用 2 个工具，1 项失败')
    expect(wrapper.text()).toContain('web_search')
    expect(wrapper.text()).toContain('cursor pricing')
    expect(wrapper.text()).toContain('https://blocked.test/pricing')
    expect(wrapper.text()).toContain('WEB_READ_ACCESS_DENIED')
    expect(wrapper.get('.native-activity-sources a').attributes('href')).toBe('https://cursor.com/pricing')
  })

  it('surfaces the failure preview right on the collapsed batch step summary line', () => {
    const okStep: NativeToolActivity = {
      kind: 'tool', id: 'step-1', batchId: 'html-batch', label: '运行网页交互测试', state: 'done',
      input: 'pomodoro.html', preview: '5 步通过', result: '5 步通过', sources: [],
    }
    const failStep: NativeToolActivity = {
      kind: 'tool', id: 'step-2', batchId: 'html-batch', label: '运行网页交互测试', state: 'failed',
      input: 'pomodoro.html', preview: '第 2 步未通过 · 期望文本 "试听中"，实际为 "试听"',
      result: '第 2 步未通过 · 期望文本 "试听中"，实际为 "试听"', sources: [],
    }
    const wrapper = mount(NativeTurnActivity, { props: { items: [okStep, failStep] } })
    const summaries = wrapper.findAll('.native-activity-step-line .native-activity-excerpt').map(el => el.text())
    expect(summaries[0]).toBe('pomodoro.html')
    expect(summaries[1]).toBe('pomodoro.html · 第 2 步未通过 · 期望文本 "试听中"，实际为 "试听"')
  })
})
