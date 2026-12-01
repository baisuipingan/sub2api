import { mount } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import HtmlPreview from '../HtmlPreview.vue'
import { advanceSnake, readPlayableHtml, startSnake } from '../playableHtml'

const manifest = { version: 1, engine: 'snake', title: '测试贪吃蛇', columns: 12, rows: 12, stepMs: 190 }
const encode = (value: unknown) => `<script type="application/json" id="hahacode-playable">${JSON.stringify(value)}</script>`
function fragment(html: string) {
  const template = document.createElement('template')
  template.innerHTML = html
  return template.content
}

afterEach(() => vi.restoreAllMocks())

it('only parses a bounded declarative game descriptor', () => {
  expect(readPlayableHtml(fragment(encode(manifest)))).toMatchObject(manifest)
  for (const invalid of [
    { engine: 'javascript' }, { version: 2 }, { columns: 1_000_000 },
    { rows: 2.5 }, { stepMs: 'fast' }, { url: 'https://example.test' },
    { colors: { background: '#222222', snake: 'blue', food: '#aa0000' } },
  ]) expect(readPlayableHtml(fragment(encode({ ...manifest, ...invalid })))).toBeUndefined()
  expect(readPlayableHtml(fragment(encode(manifest).repeat(2)))).toBeUndefined()
})

it('runs game movement, collision, and scoring as local state transitions', () => {
  const spec = readPlayableHtml(fragment(encode(manifest)))!
  const initial = startSnake(spec)
  expect(advanceSnake(spec, initial, 'left').direction).toBe('right')
  const head = initial.body[0]!
  const eating = advanceSnake(spec, { ...initial, food: { x: head.x, y: head.y - 1 } }, 'up')
  expect(eating.score).toBe(1)
  expect(eating.body).toHaveLength(initial.body.length + 1)
  const collision = advanceSnake(spec, { ...initial, body: [{ x: 0, y: 0 }], direction: 'left' }, 'left')
  expect(collision.status).toBe('lost')
})

it('opens the trusted renderer only on explicit action and keeps the original HTML available as source', async () => {
  const game = '<script>globalThis.untrustedPreviewRan = true</script><p>game fallback</p>' + encode(manifest)
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ fillRect: vi.fn() } as never)
  const wrapper = mount(HtmlPreview, { props: { html: game, title: 'game.html' } })
  const button = (text: string) => wrapper.findAll('button').find(value => value.text() === text)!
  expect(wrapper.get('iframe').attributes('sandbox')).toBe('')
  expect(wrapper.get('iframe').attributes('srcdoc')).not.toContain('untrustedPreviewRan')
  await button('运行预览').trigger('click')
  await vi.waitFor(() => expect(wrapper.find('canvas').exists()).toBe(true))
  expect(wrapper.get('canvas').attributes('width')).toBe(String(12 * 14))
  expect(wrapper.find('iframe').exists()).toBe(false)
  expect(wrapper.text()).toContain('得分 0')
  await button('停止运行').trigger('click')
  expect(wrapper.find('canvas').exists()).toBe(false)
  await button('查看源码').trigger('click')
  expect(wrapper.get('pre').element.textContent).toBe(game)
  wrapper.unmount()
})
