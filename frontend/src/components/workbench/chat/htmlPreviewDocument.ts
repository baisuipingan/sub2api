import DOMPurify from 'dompurify'
import { previewNodeAttribute, type PreviewScript } from './htmlPreviewProtocol'

const policy = "default-src 'none'; img-src data:; media-src data:; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'"
const executableTypes = new Set(['', 'text/javascript', 'application/javascript', 'text/ecmascript', 'application/ecmascript', 'module'])

export function previewScripts(fragment: DocumentFragment): { scripts: PreviewScript[]; limitation?: string } {
  const scripts: PreviewScript[] = []
  let length = 0
  for (const element of fragment.querySelectorAll('script')) {
    const type = element.getAttribute('type')?.split(';', 1)[0]?.trim().toLowerCase() ?? ''
    if (!executableTypes.has(type) || element.hasAttribute('nomodule')) continue
    const src = element.getAttribute('src')
    let code = element.textContent ?? ''
    if (src !== null) {
      const encoded = /^data:(?:text|application)\/javascript(?:;charset=utf-8)?;base64,([a-z0-9+/=]+)$/i.exec(src)?.[1]
      if (!encoded || encoded.length > 640_000) return { scripts: [], limitation: '交互预览需要离线脚本。请先构建成单个 HTML 文件。' }
      try { code = new TextDecoder('utf-8', { fatal: true }).decode(Uint8Array.from(atob(encoded), character => character.charCodeAt(0))) }
      catch { return { scripts: [], limitation: '构建后的脚本无法解码。' } }
    }
    if (!code.trim()) continue
    length += code.length
    if (length > 480_000 || scripts.length >= 24) {
      return { scripts: [], limitation: '脚本超过交互预览的处理范围，可以下载原件运行。' }
    }
    scripts.push({ code, ...(type === 'module' && { module: true }), ...(element.hasAttribute('defer') && { defer: true }) })
  }
  return { scripts: scripts.sort((first, second) => Number(!!(first.module || first.defer)) - Number(!!(second.module || second.defer))) }
}

export function previewMarkup(fragment: DocumentFragment, interactive = false): string {
  const html = fragment.ownerDocument.createElement('html')
  const head = fragment.ownerDocument.createElement('head')
  const body = fragment.ownerDocument.createElement('body')
  html.append(head, body)
  body.append(fragment.cloneNode(true))
  const sanitized = DOMPurify.sanitize(html, {
    WHOLE_DOCUMENT: true,
    IN_PLACE: true,
    USE_PROFILES: { html: true },
    FORBID_TAGS: ['base', 'embed', 'form', 'frame', 'frameset', 'iframe', 'link', 'meta', 'object', 'script', 'template'],
    FORBID_ATTR: ['action', 'download', 'formaction', 'href', 'ping', 'srcset', 'target', previewNodeAttribute],
  })
  if (!(sanitized instanceof HTMLElement)) return ''

  if (interactive) {
    // This frame permits parent DOM access and keeps script execution disabled.
    // Strip URL-capable attributes before the document is parsed by the browser.
    for (const element of [body, ...body.querySelectorAll('*')]) {
      const src = element.getAttribute('src')
      if (src && !/^data:(?:image\/(?:png|jpeg|gif|webp|avif)|audio\/(?:mpeg|wav|ogg)|video\/(?:mp4|webm));base64,/i.test(src)) {
        element.removeAttribute('src')
      }
      for (const attribute of ['background', 'poster', 'srcdoc', 'attributionsrc', 'autoplay', 'contenteditable', 'autofocus']) {
        element.removeAttribute(attribute)
      }
      if (element.tagName === 'INPUT' && /^(?:file|password|image)$/i.test(element.getAttribute('type') ?? '')) {
        element.setAttribute('type', 'text')
      }
    }
  }
  const csp = sanitized.ownerDocument.createElement('meta')
  csp.httpEquiv = 'Content-Security-Policy'
  csp.content = policy
  head.prepend(csp)
  return '<!doctype html>' + sanitized.outerHTML
}
