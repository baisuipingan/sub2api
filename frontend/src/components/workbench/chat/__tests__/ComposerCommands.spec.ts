import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h, ref } from 'vue'
import { afterEach, describe, expect, it } from 'vitest'
import ChatComposer from '../ChatComposer.vue'
import type { ComposerCommand } from '../composerCommands'

const commands: ComposerCommand[] = [
  { id: 'goal', label: '/goal', description: '设置要持续推进的目标', aliases: ['目标模式'] },
  { id: 'skill:tools/doc', label: '/doc', description: '处理文档', insertText: '$tools/doc' },
]

const cleanups: Array<() => void> = []
afterEach(() => cleanups.splice(0).forEach(cleanup => cleanup()))

function setup() {
  const value = ref('')
  const wrapper = mount(defineComponent({
    setup: () => () => h(ChatComposer, {
      modelValue: value.value,
      model: 'configured-model',
      models: [{ id: 'configured-model' }],
      effort: '',
      webSearch: false,
      attachments: [{ id: 'file', version_id: 'version', name: '资料.txt', mime: 'text/plain', bytes: 10 }],
      commands,
      'onUpdate:modelValue': (draft: string) => { value.value = draft },
    }),
  }), { attachTo: document.body, global: { stubs: { Select: true } } })
  cleanups.push(() => wrapper.unmount())
  const component = wrapper.getComponent(ChatComposer)
  const editor = wrapper.get<HTMLElement>('[contenteditable]')

  async function type(draft: string, caret = draft.length) {
    editor.element.textContent = draft
    editor.element.focus()
    const range = document.createRange()
    range.setStart(editor.element.firstChild || editor.element, caret)
    range.collapse(true)
    window.getSelection()?.removeAllRanges()
    window.getSelection()?.addRange(range)
    await editor.trigger('input')
  }

  return { component, editor, type, value }
}

function options() {
  return [...document.querySelectorAll<HTMLElement>('[role="listbox"][aria-label="输入命令"] [role="option"]')]
}

describe('Native workbench slash commands', () => {
  it('selects a skill with the keyboard and preserves the surrounding draft and attachment', async () => {
    const { component, editor, type, value } = setup()
    await type('请帮我 /处理这份资料')
    expect(options()).toHaveLength(0)

    await type('请帮我 / 处理这份资料', 5)
    expect(options()).toHaveLength(2)
    await editor.trigger('keydown', { key: 'ArrowDown' })
    expect(options()[1]?.getAttribute('aria-selected')).toBe('true')
    expect(editor.attributes('aria-activedescendant')).toBe(options()[1]?.id)
    await editor.trigger('keydown', { key: 'Enter' })
    await flushPromises()

    expect(value.value).toBe('请帮我 $tools/doc 处理这份资料')
    expect(component.emitted('command')).toEqual([['skill:tools/doc']])
    expect(component.emitted('send')).toBeUndefined()
    expect(component.text()).toContain('资料.txt')
    expect(options()).toHaveLength(0)
  })

  it('filters Goal from either slash key and dismisses suggestions on Escape until input changes', async () => {
    const { component, editor, type, value } = setup()
    await type('/go')
    expect(options().map(option => option.textContent)).toEqual(['/goal设置要持续推进的目标'])
    await editor.trigger('keydown', { key: 'Escape' })
    await editor.trigger('keyup', { key: 'Escape' })
    expect(options()).toHaveLength(0)
    expect(value.value).toBe('/go')

    await type('\\goal 实现需求', 5)
    expect(options()).toHaveLength(1)
    await editor.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(component.emitted('command')).toEqual([['goal']])
    expect(value.value).toBe(' 实现需求')
  })

  it('leaves composing Enter untouched and filters Chinese aliases after composition ends', async () => {
    const { component, editor, type } = setup()
    await type('/')
    await editor.trigger('compositionstart')
    await type('/目标')
    await editor.trigger('keydown', { key: 'Enter', isComposing: true, keyCode: 229 })
    expect(component.emitted('command')).toBeUndefined()
    expect(component.emitted('send')).toBeUndefined()

    await editor.trigger('compositionend')
    expect(options()).toHaveLength(1)
    expect(options()[0]?.textContent).toContain('/goal')
  })
})
