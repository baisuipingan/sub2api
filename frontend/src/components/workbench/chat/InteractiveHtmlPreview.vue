<template>
  <div class="html-interactive" @keydown.esc.stop="leave()">
    <p v-if="failure" role="alert" class="html-interactive-message">{{ failure }}</p>
    <p v-else-if="!ready" role="status" class="html-interactive-message">正在启动交互预览…</p>
    <p v-else class="html-interactive-message">点击预览区域后可使用键盘和指针。预览中的网页数据只保留到本次运行结束。</p>
    <iframe ref="frame" :srcdoc="markup" :title="title" sandbox="allow-same-origin"
      referrerpolicy="no-referrer" @load="start" />
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { maxPreviewCanvasDimension, previewNodeAttribute, previewStyleProperties,
  type PreviewCommand, type PreviewDOMUpdate, type PreviewElement, type PreviewInput, type PreviewLayouts,
  type PreviewReply, type PreviewScript } from './htmlPreviewProtocol'
import wasmURL from 'quickjs-wasi/quickjs.wasm?url'

const props = defineProps<{ markup: string; scripts: PreviewScript[]; title: string; automated?: boolean }>()
const emit = defineEmits<{ stop: []; ready: []; failure: [message: string] }>()
const frame = ref<HTMLIFrameElement>()
const ready = ref(false)
const failure = ref('')
const allowedStyles = new Set<string>(previewStyleProperties)
const allowedAttribute = /^(?:id|class|type|role|name|aria-[\w-]+|data-[\w-]+|width|height|tabindex|hidden)$/i
const inputs = new Set(['keydown', 'keyup', 'pointerdown', 'pointerup', 'pointermove', 'pointercancel',
  'mousedown', 'mouseup', 'mousemove', 'touchstart', 'touchend', 'click', 'input', 'change', 'blur'])
const lifetime = new AbortController()
const elements = new Map<string, HTMLElement>()
const contexts = new Map<string, CanvasRenderingContext2D>()
const queued: PreviewInput[] = []
let worker: Worker | undefined
let frameID = 0
let watchdog: ReturnType<typeof setTimeout> | undefined
let loading = false
let busy = false
let active = false
let layoutDirty = false
let observer: ResizeObserver | undefined
let elapsed = 0
let previous: number | undefined
const frameWaiters: Array<() => void> = []

function stop() {
  if (watchdog !== undefined) clearTimeout(watchdog)
  if (frameID) (props.automated ? clearTimeout : cancelAnimationFrame)(frameID)
  observer?.disconnect()
  worker?.terminate()
  worker = undefined
  lifetime.abort()
  for (const settle of frameWaiters.splice(0)) settle()
}

function fail(message: string) {
  stop()
  failure.value = message
  emit('failure', message)
}

function leave() { emit('stop') }

function armTimeout(ms: number) {
  if (watchdog !== undefined) clearTimeout(watchdog)
  watchdog = setTimeout(() => fail('页面执行超时，交互预览已停止。'), ms)
}

function eventTarget(target: EventTarget | null) {
  return target && 'nodeType' in target && target.nodeType === 1 ? target as Element : undefined
}

function capture(event: Event) {
  if (!inputs.has(event.type)) return
  const target = eventTarget(event.target)
  const id = target?.getAttribute(previewNodeAttribute) ?? undefined
  const entry: PreviewInput = { type: event.type, target: id }
  if (event.type === 'keydown' || event.type === 'keyup') {
    const { key, code, keyCode, repeat, metaKey, ctrlKey, altKey } = event as KeyboardEvent
    if (key === 'Escape' && event.type === 'keydown') {
      leave()
      return
    }
    if (metaKey || ctrlKey || altKey || key === 'Tab' || key === 'Escape') return
    Object.assign(entry, { key, code, keyCode, repeat })
    if (!target?.matches('input,textarea,button,select') && (key === ' ' || key.startsWith('Arrow'))) event.preventDefault()
  } else if (event.type.startsWith('mouse') || event.type.startsWith('pointer') || event.type === 'click') {
    const { clientX, clientY, offsetX, offsetY, button, buttons, pointerType } = event as PointerEvent
    Object.assign(entry, { clientX, clientY, offsetX, offsetY, button, buttons, pointerType })
  } else if (event.type === 'touchstart' || event.type === 'touchend') {
    const touch = (event as TouchEvent).changedTouches?.[0]
    if (touch) Object.assign(entry, { clientX: touch.clientX, clientY: touch.clientY, pointerType: 'touch' })
  } else if (target && (event.type === 'input' || event.type === 'change') && target.matches('input,textarea,select')) {
    const control = target as HTMLInputElement
    entry.value = control.value.slice(0, 1200)
    if (control.type === 'checkbox' || control.type === 'radio') entry.checked = control.checked
  }
  const last = queued.at(-1)
  if (last?.type === entry.type && last.target === entry.target && (entry.type === 'mousemove' || entry.type === 'pointermove')) queued.pop()
  if (queued.length < 48) queued.push(entry)
  scheduleFrame()
}

function applyDOMUpdates(updates: PreviewDOMUpdate[]) {
  if (!Array.isArray(updates)) return
  for (const { id, field, value, name } of updates.slice(0, 256)) {
    const element = elements.get(id)
    if (!element?.isConnected) continue
    if (field === 'text' && typeof value === 'string' && !element.children.length && !element.matches('style,script,canvas')) {
      if (element.textContent !== value) { element.textContent = value.slice(0, 1200); layoutDirty = true }
    } else if (field === 'class' && typeof value === 'string') {
      if (element.className !== value) { element.className = value.slice(0, 1200); layoutDirty = true }
    } else if (field === 'hidden' && typeof value === 'boolean') {
      if (element.hidden !== value) { element.hidden = value; layoutDirty = true }
    } else if (field === 'style' && name && allowedStyles.has(name) && typeof value === 'string' && value.length <= 320 &&
        !/[\\<>@{}]|url\s*\(|image-set\s*\(|var\s*\(/i.test(value)) {
      if (element.style.getPropertyValue(name) !== value) { element.style.setProperty(name, value); layoutDirty = true }
    } else if (element.matches('button,input,select,textarea')) {
      const control = element as HTMLInputElement
      if (field === 'disabled' && typeof value === 'boolean') control.disabled = value
      else if (field === 'checked' && typeof value === 'boolean') control.checked = value
      else if (field === 'value' && typeof value === 'string' && control.value !== value) control.value = value.slice(0, 1200)
    }
  }
}

function advance(now: number) {
  frameID = 0
  if (!worker || !frame.value) return
  const delta = previous === undefined ? 16 : Math.min(50, now - previous)
  previous = now
  if (!busy && document.visibilityState === 'visible') {
    busy = true
    elapsed += delta
    let layouts: PreviewLayouts | undefined
    if (layoutDirty) {
      layouts = Object.fromEntries([...elements].map(([id, node]) => {
        const { x, y, width, height } = node.getBoundingClientRect()
        return [id, { x, y, width, height }]
      }))
      layoutDirty = false
    }
    worker.postMessage({ type: 'frame', now: elapsed, events: queued.splice(0),
      width: frame.value.clientWidth, height: frame.value.clientHeight, layouts } satisfies PreviewCommand)
    armTimeout(1500)
  }
}

function scheduleFrame() {
  if (!worker || !ready.value || frameID || busy || document.visibilityState !== 'visible') return
  if (!active && !queued.length && !layoutDirty) {
    previous = undefined
    return
  }
  frameID = props.automated ? window.setTimeout(() => advance(performance.now()), 16) : requestAnimationFrame(advance)
}

async function start() {
  if (loading || lifetime.signal.aborted || !frame.value) return
  const source = frame.value.contentDocument
  if (!source?.body) return
  loading = true
  try {
    const nodes = [source.body, ...source.body.querySelectorAll<HTMLElement>('*')].filter(node => !node.matches('style,meta,script,title'))
    if (nodes.length > 500) throw new Error('此页面元素较多，可以下载原件运行。')
    const canvasNodes = nodes.filter((node): node is HTMLCanvasElement => node.localName === 'canvas')
    if (canvasNodes.length > 4) throw new Error('交互预览最多支持四个 2D 画布。')
    for (const [index, node] of nodes.entries()) {
      const id = String(index)
      node.setAttribute(previewNodeAttribute, id)
      elements.set(id, node)
    }
    const canvases = canvasNodes.map(canvas => {
      canvas.width = Math.min(maxPreviewCanvasDimension, Math.max(1, canvas.width))
      canvas.height = Math.min(maxPreviewCanvasDimension, Math.max(1, canvas.height))
      if (!canvas.hasAttribute('tabindex')) canvas.tabIndex = 0
      const id = canvas.getAttribute(previewNodeAttribute)!
      const context = canvas.getContext('2d')
      if (!context) throw new Error('无法显示 2D 画布。')
      contexts.set(id, context)
      return { id, width: canvas.width, height: canvas.height }
    })
    const snapshot: PreviewElement[] = [...elements].map(([id, node]) => {
      const attributes = Object.fromEntries(Array.from(node.attributes).filter(attribute => attribute.name !== previewNodeAttribute &&
        attribute.value.length <= 320 && allowedAttribute.test(attribute.name)).map(attribute => [attribute.name, attribute.value]))
      const { x, y, width, height } = node.getBoundingClientRect()
      const text = node.children.length ? '' : node.textContent?.slice(0, 1200) ?? ''
      const formValue = node.matches('input,select,textarea') ? { value: (node as HTMLInputElement).value.slice(0, 1200),
        checked: (node as HTMLInputElement).checked, disabled: (node as HTMLInputElement).disabled } : {}
      return { id, parent: node.parentElement?.getAttribute(previewNodeAttribute) ?? undefined, tag: node.localName,
        children: [...node.children].flatMap(child => child.hasAttribute(previewNodeAttribute) ? [child.getAttribute(previewNodeAttribute)!] : []),
        attributes, text, rect: { x, y, width, height }, ...formValue }
    })
    for (const name of inputs) source.addEventListener(name, capture, { capture: true, signal: lifetime.signal })
    for (const canvas of canvasNodes) canvas.addEventListener('pointerdown', () => canvas.focus(), { signal: lifetime.signal })
    document.addEventListener('visibilitychange', scheduleFrame, { signal: lifetime.signal })
    observer = new ResizeObserver(() => { layoutDirty = true; scheduleFrame() })
    observer.observe(frame.value)
    armTimeout(12000)
    const response = await fetch(wasmURL, { credentials: 'omit', redirect: 'error', signal: lifetime.signal })
    if (!response.ok) throw new Error('无法下载交互预览组件。')
    const wasm = await response.arrayBuffer()
    lifetime.signal.throwIfAborted()
    worker = new Worker(new URL('../../../workbench-native/html-preview.worker.ts', import.meta.url), { type: 'module' })
    worker.onerror = () => fail('无法启动页面执行环境。')
    worker.onmessageerror = () => fail('无法读取页面执行结果。')
    worker.onmessage = ({ data }: MessageEvent<PreviewReply>) => {
      if (!worker || lifetime.signal.aborted) return
      if (watchdog !== undefined) clearTimeout(watchdog)
      if (data.type === 'error') return fail(data.message)
      applyDOMUpdates(data.updates)
      for (const { id, image } of data.bitmaps) {
        try {
          const context = contexts.get(id)
          if (!context) continue
          const { canvas } = context
          if (canvas.width !== image.width) { canvas.width = image.width; layoutDirty = true }
          if (canvas.height !== image.height) { canvas.height = image.height; layoutDirty = true }
          context.globalCompositeOperation = 'copy'
          context.drawImage(image, 0, 0)
        } finally { image.close() }
      }
      busy = false
      active = data.active
      if (data.type === 'ready') {
        ready.value = true
        emit('ready')
      } else {
        for (const settle of frameWaiters.splice(0)) settle()
      }
      scheduleFrame()
    }
    worker.postMessage({ type: 'start', wasm, scripts: props.scripts, elements: snapshot, canvases,
      width: frame.value.clientWidth, height: frame.value.clientHeight } satisfies PreviewCommand,
    [wasm])
    armTimeout(4500)
  } catch (error) {
    if (!lifetime.signal.aborted) fail(error instanceof Error ? error.message : '无法打开交互预览。')
  }
}

function waitForInput() {
  lifetime.signal.throwIfAborted()
  return new Promise<void>(resolve => frameWaiters.push(resolve)).then(() => lifetime.signal.throwIfAborted())
}

function previewDocument() { return frame.value?.contentDocument }

defineExpose({ previewDocument, waitForInput })
onBeforeUnmount(stop)
</script>

<style scoped>
.html-interactive { display: flex; flex: 1; min-height: 0; flex-direction: column; }
.html-interactive-message { padding: 4px 12px 8px; font-size: 12px; color: var(--bc-text-3, #64748b); }
.html-interactive-message[role='alert'] { color: var(--bc-danger, #b91c1c); }
.html-interactive iframe { flex: 1 0 min(58dvh, 590px); min-height: 280px; width: 100%; border: 0; background: #fff; }
</style>
