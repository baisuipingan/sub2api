import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import InteractiveHtmlPreview from '../InteractiveHtmlPreview.vue'
import { testHtmlInteraction } from '../testHtmlInteraction'
import { workbenchSandboxURL, type HtmlInteractionReport } from '../htmlPreviewProtocol'

const sandboxHtmlPath = resolve(dirname(fileURLToPath(import.meta.url)), '../../../../../public/workbench-sandbox.html')
const sandboxHtmlSource = readFileSync(sandboxHtmlPath, 'utf8')

afterEach(() => {
  vi.restoreAllMocks()
  document.body.innerHTML = ''
})

describe('workbench-sandbox.html security & runtime guarantees', () => {
  it('enforces offline zero-network CSP and installs in-memory storage & DOMContentLoaded shims', () => {
    expect(sandboxHtmlSource).toContain("connect-src 'none'")
    expect(sandboxHtmlSource).toContain("form-action 'none'")
    expect(sandboxHtmlSource).toContain("frame-src 'none'")
    expect(sandboxHtmlSource).toContain("installStorageShim('localStorage')")
    expect(sandboxHtmlSource).toContain("installStorageShim('sessionStorage')")
    expect(sandboxHtmlSource).toContain('DOMContentLoaded')
    expect(sandboxHtmlSource).toContain('collectingErrors')
  })
})

describe('testHtmlInteraction (isolated browser sandbox bridge)', () => {
  it('mounts a sandbox="allow-scripts" iframe without allow-same-origin and preserves full HTML with forms & dialogs', async () => {
    const html = `<!doctype html><html><body>
      <dialog id="settings-dialog"><form id="settings-form"><input id="minutes" value="25"><button id="save" type="submit">保存</button></form></dialog>
      <button id="open">设置</button><span id="display">25:00</span>
      <script>document.getElementById('open').onclick = () => document.getElementById('settings-dialog').showModal()</script>
    </body></html>`

    const fakeReport: HtmlInteractionReport = {
      status: 'passed',
      checks: [
        { step: 1, action: 'click', passed: true },
        { step: 2, action: 'expect-visible', passed: true, actual: 'visible' },
        { step: 3, action: 'fill', passed: true },
        { step: 4, action: 'click', passed: true },
        { step: 5, action: 'expect-text', passed: true, actual: '15:00' },
      ],
    }

    let postedPayload: any
    let transferredPort: MessagePort | undefined
    const origAppend = document.body.append.bind(document.body)
    vi.spyOn(document.body, 'append').mockImplementation((...nodes: (Node | string)[]) => {
      origAppend(...nodes)
      const iframe = document.body.querySelector('iframe')
      if (iframe) {
        const fakeWindow = {
          postMessage: vi.fn((payload: any, targetOrigin: string, transfer?: Transferable[]) => {
            postedPayload = { payload, targetOrigin }
            transferredPort = transfer?.[0] as MessagePort | undefined
            transferredPort?.postMessage({ type: 'test-report', report: fakeReport })
          }),
        }
        Object.defineProperty(iframe, 'contentWindow', { value: fakeWindow, configurable: true })
        queueMicrotask(() => {
          window.dispatchEvent(new MessageEvent('message', {
            source: fakeWindow as unknown as Window,
            data: { type: 'hahacode-sandbox-boot' },
          }))
        })
      }
    })

    const controller = new AbortController()
    const report = await testHtmlInteraction(html, [
      { action: 'click', target: { id: 'open' } },
      { action: 'expect-visible', target: { id: 'settings-dialog' }, visible: true },
      { action: 'fill', target: { id: 'minutes' }, value: '15' },
      { action: 'click', target: { id: 'save' } },
      { action: 'expect-text', target: { id: 'display' }, expected: '15:00' },
    ], controller.signal)

    expect(report).toEqual(fakeReport)
    expect(postedPayload.targetOrigin).toBe('*')
    expect(postedPayload.payload.type).toBe('hahacode-sandbox-init')
    expect(postedPayload.payload.mode).toBe('test')
    expect(postedPayload.payload.html).toContain('<form id="settings-form">')
    expect(postedPayload.payload.html).toContain('<dialog id="settings-dialog">')
    expect(document.body.querySelector('iframe')).toBeNull()
  })

  it('rejects cleanly when aborted before sandbox completes', async () => {
    const controller = new AbortController()
    const promise = testHtmlInteraction(
      '<!doctype html><body><script>console.log(1)</script></body>',
      [{ action: 'expect-text', target: { tag: 'body' }, contains: '' }],
      controller.signal,
    )
    controller.abort(new Error('用户取消'))
    await expect(promise).rejects.toThrow('用户取消')
    expect(document.body.querySelector('iframe')).toBeNull()
  })
})

describe('InteractiveHtmlPreview', () => {
  it('renders an isolated sandbox iframe without allow-same-origin and emits ready after handshake', async () => {
    const wrapper = mount(InteractiveHtmlPreview, {
      props: {
        html: '<!doctype html><body><form id="f"><button id="b">Go</button></form><script>window.__ok = true</script></body>',
        title: 'pomodoro.html',
      },
    })

    const iframe = wrapper.get('iframe')
    expect(iframe.attributes('src')).toBe(workbenchSandboxURL)
    expect(iframe.attributes('sandbox')).toBe('allow-scripts allow-forms')
    expect(iframe.attributes('sandbox')).not.toContain('allow-same-origin')
    expect(iframe.attributes('referrerpolicy')).toBe('no-referrer')

    const fakeWindow = {
      postMessage: vi.fn((_payload: any, _origin: string, transfer?: Transferable[]) => {
        const port = transfer?.[0] as MessagePort | undefined
        port?.postMessage({ type: 'ready', runtimeErrors: [] })
      }),
    }
    Object.defineProperty(iframe.element, 'contentWindow', { value: fakeWindow, configurable: true })
    window.dispatchEvent(new MessageEvent('message', {
      source: fakeWindow as unknown as Window,
      data: { type: 'hahacode-sandbox-boot' },
    }))

    await vi.waitFor(() => expect(wrapper.emitted('ready')).toBeTruthy())
    expect(fakeWindow.postMessage).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })
})
