import { maxPreviewCanvasDimension } from '@/components/workbench/chat/htmlPreviewProtocol'

const methods = new Set(['clearRect', 'fillRect', 'strokeRect', 'beginPath', 'closePath', 'stroke', 'fill', 'clip',
  'moveTo', 'lineTo', 'arc', 'arcTo', 'rect', 'ellipse', 'roundRect', 'quadraticCurveTo', 'bezierCurveTo',
  'save', 'restore', 'translate', 'rotate', 'scale', 'transform', 'setTransform', 'resetTransform',
  'fillText', 'strokeText', 'setLineDash', 'reset'])
const styles = new Set(['fillStyle', 'strokeStyle', 'font', 'lineWidth', 'lineCap', 'lineJoin',
  'miterLimit', 'lineDashOffset', 'textAlign', 'textBaseline', 'direction', 'globalAlpha', 'globalCompositeOperation',
  'shadowBlur', 'shadowColor', 'shadowOffsetX', 'shadowOffsetY', 'imageSmoothingEnabled'])
const gradients = new Set(['createLinearGradient', 'createRadialGradient', 'createConicGradient'])
const pathMethods = new Set(['moveTo', 'lineTo', 'arc', 'arcTo', 'rect', 'ellipse', 'roundRect', 'quadraticCurveTo',
  'bezierCurveTo', 'closePath'])
const drawMethods = new Set(['clearRect', 'fillRect', 'strokeRect', 'stroke', 'fill', 'fillText', 'strokeText', 'reset'])

function number(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value) && Math.abs(value) <= 1_000_000
}

function argument(value: unknown) {
  return value === null || (typeof value === 'string' && value.length <= 2000) || typeof value === 'boolean' || number(value)
}

function args(value: unknown): unknown[] {
  if (!Array.isArray(value) || value.length > 10 || !value.every(item =>
    argument(item) || Array.isArray(item) && item.length <= 32 && item.every(number))) {
    throw new Error('画布参数超过交互预览的处理范围。')
  }
  return value
}

interface Surface {
  canvas: OffscreenCanvas
  copy: OffscreenCanvas
  copyContext: OffscreenCanvasRenderingContext2D
  context: OffscreenCanvasRenderingContext2D
  gradients: Map<number, { value: CanvasGradient; stops: number }>
  pathSize: number
  saved: number
  dirty: boolean
}

export function createPreviewPainter(canvases: Array<{ id: string; width: number; height: number }>) {
  const surfaces = new Map<string, Surface>()
  for (const { id, width, height } of canvases) {
    const canvas = new OffscreenCanvas(width, height)
    const copy = new OffscreenCanvas(width, height)
    const context = canvas.getContext('2d')
    const copyContext = copy.getContext('2d')
    if (!context || !copyContext) throw new Error('无法启动 2D 画布。')
    surfaces.set(id, { canvas, copy, context, copyContext, gradients: new Map(), pathSize: 0, saved: 0, dirty: false })
  }
  let frameCalls = 0
  let resized = 0
  function beginFrame() { frameCalls = 0; resized = 0 }
  function paint(raw: string) {
    if (raw.length > 200_000) throw new Error('画布请求过大。')
    const commands: unknown = JSON.parse(raw)
    if (!Array.isArray(commands) || (frameCalls += commands.length) > 4096) throw new Error('画布绘制命令超过单帧上限。')
    let measured: { width: number } | undefined
    for (const command of commands) {
      if (!Array.isArray(command) || typeof command[0] !== 'string') throw new Error('画布命令无法读取。')
      const surface = surfaces.get(command[0])
      if (!surface) throw new Error('所选画布不在当前预览中。')
      const { context, canvas } = surface
      const [, kind, name, value, rest] = command as unknown[]
      if (kind === 'resize' && (name === 'width' || name === 'height') && number(value)) {
        if (++resized > 8) throw new Error('画布大小调整过于频繁。')
        canvas[name] = Math.min(maxPreviewCanvasDimension, Math.max(1, Math.floor(value)))
        surface.pathSize = 0
        surface.saved = 0
        surface.dirty = true
      } else if (kind === 'style' && typeof name === 'string' && styles.has(name) && argument(value) && value !== null) {
        if (name === 'shadowBlur' && number(value)) context.shadowBlur = Math.min(48, Math.max(0, value))
        else Reflect.set(context, name, value)
      } else if (kind === 'gradient' && typeof name === 'string' && gradients.has(name) && number(value)) {
        const gradient = Reflect.apply(Reflect.get(context, name), context, args(rest)) as CanvasGradient
        surface.gradients.set(value, { value: gradient, stops: 0 })
        if (surface.gradients.size > 256) surface.gradients.delete(surface.gradients.keys().next().value!)
      } else if (kind === 'stop' && number(name) && number(value) && typeof rest === 'string' && rest.length <= 200) {
        const gradient = surface.gradients.get(name)
        if (!gradient || ++gradient.stops > 32) throw new Error('渐变色标超过限制。')
        gradient.value.addColorStop(value, rest)
      } else if (kind === 'gradient-style' && (name === 'fillStyle' || name === 'strokeStyle') && number(value)) {
        const gradient = surface.gradients.get(value)
        if (gradient) context[name] = gradient.value
      } else if (kind === 'measure' && typeof name === 'string' && name.length <= 2000) {
        measured = { width: context.measureText(name).width }
      } else if (kind === 'call' && typeof name === 'string' && methods.has(name)) {
        if (name === 'beginPath' || name === 'reset') surface.pathSize = 0
        if (name === 'reset') surface.saved = 0
        if (pathMethods.has(name) && ++surface.pathSize > 4096) throw new Error('画布路径超过限制。')
        if (name === 'save' && ++surface.saved > 32) throw new Error('画布状态保存过多。')
        if (name === 'restore') surface.saved = Math.max(0, surface.saved - 1)
        const callback = Reflect.get(context, name)
        if (typeof callback !== 'function') throw new Error('浏览器不支持该 2D 画布操作。')
        Reflect.apply(callback, context, args(value))
        if (drawMethods.has(name)) surface.dirty = true
      } else {
        throw new Error('该画布操作无法在交互预览中执行。')
      }
    }
    return measured
  }
  function bitmaps() {
    return [...surfaces].flatMap(([id, surface]) => {
      if (!surface.dirty) return []
      surface.dirty = false
      const { canvas, copy, copyContext } = surface
      if (copy.width !== canvas.width) copy.width = canvas.width
      if (copy.height !== canvas.height) copy.height = canvas.height
      copyContext.globalCompositeOperation = 'copy'
      copyContext.drawImage(canvas, 0, 0)
      return [{ id, image: copy.transferToImageBitmap() }]
    })
  }
  return { beginFrame, paint, bitmaps }
}
