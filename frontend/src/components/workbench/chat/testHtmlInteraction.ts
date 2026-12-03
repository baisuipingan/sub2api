import { createApp, h, ref } from 'vue'
import { previewMarkup, previewScripts } from './htmlPreviewDocument'
import { canRunIsolatedHTML, type HtmlInteractionReport, type HtmlInteractionStep, type PreviewTarget } from './htmlPreviewProtocol'
import InteractiveHtmlPreview from './InteractiveHtmlPreview.vue'

function targetFor(document: Document, target: PreviewTarget | undefined, defaultTag: 'body' | 'canvas' = 'body') {
  const element = target?.id ? document.getElementById(target.id) : document.querySelector(target?.tag ?? defaultTag)
  if (!element) throw new Error('预览中找不到测试元素。')
  return element
}

function delay(milliseconds: number, signal: AbortSignal) {
  signal.throwIfAborted()
  return new Promise<void>((resolve, reject) => {
    const timer = setTimeout(() => {
      signal.removeEventListener('abort', abort)
      resolve()
    }, milliseconds)
    function abort() { clearTimeout(timer); reject(signal.reason) }
    signal.addEventListener('abort', abort, { once: true })
  })
}

function text(value: string) { return value.replace(/\s+/g, ' ').trim() }

export async function testHtmlInteraction(html: string, steps: HtmlInteractionStep[], signal: AbortSignal): Promise<HtmlInteractionReport> {
  if (!canRunIsolatedHTML()) throw new Error('当前浏览器无法运行隔离 HTML 验收。')
  if (document.visibilityState !== 'visible') throw new Error('请在前台打开工作台进行交互验收。')
  signal.throwIfAborted()
  const template = document.createElement('template')
  template.innerHTML = html
  const prepared = previewScripts(template.content)
  if (!prepared.scripts.length) throw new Error(prepared.limitation ?? '这个版本没有可执行的离线脚本。')
  const element = document.createElement('div')
  element.inert = true
  element.setAttribute('aria-hidden', 'true')
  Object.assign(element.style, {
    position: 'fixed', left: '-1200px', top: '0', width: '900px', height: '630px', pointerEvents: 'none',
  })
  document.body.append(element)
  const preview = ref<InstanceType<typeof InteractiveHtmlPreview>>()
  let failure: string | undefined
  let ready: () => void
  let startupFailed: (error: Error) => void
  const startup = new Promise<void>((resolve, reject) => { ready = resolve; startupFailed = reject })
  const stop = () => startupFailed(signal.reason instanceof Error ? signal.reason : new Error('交互验收已取消。'))
  signal.addEventListener('abort', stop, { once: true })
  const app = createApp({
    render: () => h(InteractiveHtmlPreview, {
      ref: preview, title: '隔离 HTML 验收', markup: previewMarkup(template.content, true), scripts: prepared.scripts, automated: true,
      onReady: () => ready(),
      onFailure: (message: string) => { failure = message; startupFailed(new Error(message)) },
    }),
  })
  const report: HtmlInteractionReport = { status: 'passed', checks: [] }
  try {
    app.mount(element)
    await startup
    const view = preview.value
    const page = view?.previewDocument()
    if (!view || !page) throw new Error('交互验收的页面未就绪。')
    for (const [index, step] of steps.entries()) {
      signal.throwIfAborted()
      const check = { step: index + 1, action: step.action, passed: true } as HtmlInteractionReport['checks'][number]
      try {
        if (failure) throw new Error(failure)
        if (step.action === 'wait') await delay(step.milliseconds, signal)
        else if (step.action === 'expect-text') {
          check.actual = text(targetFor(page, step.target).textContent ?? '').slice(0, 400)
          check.passed = check.actual === text(step.expected)
        } else if (step.action === 'expect-pixel') {
          const canvas = targetFor(page, step.target, 'canvas') as HTMLCanvasElement
          if (canvas.localName !== 'canvas' || step.x >= canvas.width || step.y >= canvas.height) throw new Error('像素超出画布范围。')
          const context = canvas.getContext('2d')
          if (!context) throw new Error('无法查看画布像素。')
          check.actual = '#' + [...context.getImageData(step.x, step.y, 1, 1).data]
            .map(channel => channel.toString(16).padStart(2, '0')).join('')
          check.passed = check.actual === (step.expected.length === 7 ? step.expected.toLowerCase() + 'ff' : step.expected.toLowerCase())
        } else {
          const target = targetFor(page, step.target)
          if (!target.getClientRects().length || target.matches(':disabled,[hidden]')) throw new Error('测试目标不可操作。')
          const received = view.waitForInput()
          if (step.action === 'click') {
            const { x, y, width, height } = target.getBoundingClientRect()
            const coordinates = { clientX: x + width / 2, clientY: y + height / 2, button: 0, bubbles: true, cancelable: true }
            target.dispatchEvent(new PointerEvent('pointerdown', { ...coordinates, pointerType: 'mouse' }))
            target.dispatchEvent(new PointerEvent('pointerup', { ...coordinates, pointerType: 'mouse' }))
            target.dispatchEvent(new MouseEvent('click', coordinates))
          } else {
            const key = step.key === 'Space' ? ' ' : step.key
            const code = key === ' ' ? 'Space' : /^[a-z]$/i.test(key) ? 'Key' + key.toUpperCase() : key
            target.dispatchEvent(new KeyboardEvent('keydown', { key, code, bubbles: true, cancelable: true }))
            target.dispatchEvent(new KeyboardEvent('keyup', { key, code, bubbles: true, cancelable: true }))
          }
          await received
        }
      } catch (error) {
        signal.throwIfAborted()
        check.passed = false
        check.reason = failure ?? (error instanceof Error ? error.message : '此步骤未完成。')
      }
      if (failure) { check.passed = false; check.reason = failure }
      report.checks.push(check)
      if (!check.passed) { report.status = 'failed'; break }
    }
    return report
  } finally {
    app.unmount()
    element.remove()
    signal.removeEventListener('abort', stop)
  }
}
