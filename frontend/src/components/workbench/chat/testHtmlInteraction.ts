import { previewScripts } from './htmlPreviewDocument'
import { canRunIsolatedHTML, workbenchSandboxURL, type HtmlInteractionReport, type HtmlInteractionStep } from './htmlPreviewProtocol'

/**
 * 在无同源权限的真浏览器隔离沙箱（/workbench-sandbox.html，sandbox="allow-scripts"）中
 * 运行离线 HTML 并通过一次性 MessageChannel 执行交互与断言步骤。
 */
export async function testHtmlInteraction(
  html: string,
  steps: HtmlInteractionStep[],
  signal: AbortSignal,
): Promise<HtmlInteractionReport> {
  if (!canRunIsolatedHTML()) throw new Error('当前浏览器无法运行隔离 HTML 验收。')
  signal.throwIfAborted()

  const template = document.createElement('template')
  template.innerHTML = html
  const prepared = previewScripts(template.content)
  if (!prepared.scripts.length) {
    throw new Error(prepared.limitation ?? '这个版本没有可执行的离线脚本。')
  }

  const host = document.createElement('div')
  host.setAttribute('aria-hidden', 'true')
  // 必须保持在视口内且非 opacity:0，防止 Chromium 将跨源隔离 iframe 判定为离屏不可见而冻结其动画帧与定时器
  Object.assign(host.style, {
    position: 'fixed',
    left: '0',
    top: '0',
    width: '1024px',
    height: '720px',
    pointerEvents: 'none',
    opacity: '0.001',
    zIndex: '-1',
  })

  const iframe = document.createElement('iframe')
  iframe.title = '隔离 HTML 交互验收'
  iframe.tabIndex = -1
  iframe.setAttribute('sandbox', 'allow-scripts allow-forms')
  iframe.setAttribute('referrerpolicy', 'no-referrer')
  Object.assign(iframe.style, {
    width: '1024px',
    height: '720px',
    border: '0',
  })
  host.append(iframe)

  return await new Promise<HtmlInteractionReport>((resolve, reject) => {
    let settled = false
    let sentInit = false
    let port: MessagePort | undefined

    function cleanup() {
      window.removeEventListener('message', onWindowMessage)
      signal.removeEventListener('abort', onAbort)
      if (port) {
        port.onmessage = null
        port.close()
        port = undefined
      }
      host.remove()
    }

    function finish(report: HtmlInteractionReport) {
      if (settled) return
      settled = true
      cleanup()
      resolve(report)
    }

    function fail(error: Error) {
      if (settled) return
      settled = true
      cleanup()
      reject(error)
    }

    function onAbort() {
      fail(signal.reason instanceof Error ? signal.reason : new Error('交互验收已取消。'))
    }

    function sendInit() {
      if (sentInit || settled || !iframe.contentWindow) return
      sentInit = true

      const channel = new MessageChannel()
      port = channel.port1
      port.onmessage = ({ data }: MessageEvent) => {
        if (!data || typeof data !== 'object') return
        if (data.type === 'test-report' && data.report) {
          finish(data.report as HtmlInteractionReport)
        } else if (data.type === 'error') {
          fail(new Error(String(data.message || '隔离沙箱执行失败。')))
        }
      }
      port.start()

      try {
        iframe.contentWindow.postMessage(
          { type: 'hahacode-sandbox-init', mode: 'test', html, steps },
          '*',
          [channel.port2],
        )
      } catch {
        fail(new Error('无法与隔离 HTML 验收沙箱通信。'))
      }
    }

    function onWindowMessage(event: MessageEvent) {
      if (event.source !== iframe.contentWindow) return
      if (event.data?.type === 'hahacode-sandbox-boot') {
        sendInit()
      }
    }

    signal.addEventListener('abort', onAbort, { once: true })
    window.addEventListener('message', onWindowMessage)
    iframe.addEventListener('error', () => fail(new Error('隔离 HTML 验收沙箱加载失败。')), { once: true })

    // 先设置 src 再挂入 DOM，避免空 iframe 触发 about:blank 抢跑事件；
    // 严格等待 /workbench-sandbox.html 主动发出 hahacode-sandbox-boot 后再握手发送 init。
    iframe.src = workbenchSandboxURL
    document.body.append(host)
  })
}
