import { EvalFlags, JSException, QuickJS, type JSValueHandle } from 'quickjs-wasi'
import { maxPreviewCanvasDimension, previewStyleProperties, type PreviewCommand, type PreviewDOMUpdate, type PreviewReply } from '@/components/workbench/chat/htmlPreviewProtocol'
import { createPreviewPainter } from './htmlPreviewCanvas'
import bootstrap from './html-preview-runtime.js?raw'

let vm: QuickJS | undefined
let runtime: JSValueHandle | undefined
let deadline = 0
let started = false
let painter: ReturnType<typeof createPreviewPainter> | undefined
let moduleError: string | undefined
const notify = (reply: PreviewReply) => self.postMessage(reply, {
  transfer: reply.type === 'error' ? [] : reply.bitmaps.map(item => item.image),
})
const frameBudget = 240

function fail(error: unknown) {
  let message = '页面脚本运行失败。'
  if (error instanceof Error) {
    message = error.message === 'interrupted' ? '页面脚本超过执行时间限制。' : error.message.slice(0, 300) || message
  }
  if (error instanceof JSException) error.handle.dispose()
  runtime?.dispose()
  vm?.dispose()
  runtime = vm = undefined
  notify({ type: 'error', message })
}

function run(name: string, input?: object) {
  if (!runtime || !vm) throw new Error('执行环境未就绪。')
  const engine = vm
  const environment = runtime
  return engine.withScope(() => {
    const callback = environment.getProp(name)
    const value = input ? engine.callFunction(callback, environment, engine.newString(JSON.stringify(input)))
      : engine.callFunction(callback, environment)
    if (name === 'drain') return JSON.parse(value.toString()) as { updates: PreviewDOMUpdate[]; active: boolean }
  })
}

function settleMicrotasks() {
  if (!vm) return
  const exports = vm._getExports()
  let jobs = 0
  while (exports.qjs_is_job_pending()) {
    if (++jobs > 1024 || performance.now() > deadline || exports.qjs_execute_pending_job() < 0) {
      throw new Error('页面的异步任务超过执行预算。')
    }
  }
  if (moduleError !== undefined) throw new Error(moduleError)
}

self.onmessage = async ({ data }: MessageEvent<PreviewCommand>) => {
  try {
    if (data.type === 'start') {
      if (started) return
      started = true
      painter = createPreviewPainter(data.canvases)
      vm = await QuickJS.create({ wasm: data.wasm, maxStackSize: 256 * 1024, memoryLimit: 20 * 1024 * 1024,
        interruptHandler: () => performance.now() > deadline })
      const engine = vm
      deadline = performance.now() + 1500
      runtime = engine.withScope(scope => {
        const factory = engine.evalCode(bootstrap + '\ncreatePreviewRuntime', 'preview-runtime')
        const input = engine.evalCode('(' + JSON.stringify({ elements: data.elements, width: data.width, height: data.height,
          styleProperties: previewStyleProperties, maxCanvasDimension: maxPreviewCanvasDimension }) + ')', 'preview-document')
        const draw = scope.escape(engine.newFunction('draw', function(raw) {
          if (!raw?.isString) throw new Error('无法读取画布绘制命令。')
          const value = painter!.paint(raw.toString())
          return value ? engine.newString(JSON.stringify(value)) : engine.undefined
        }))
        try {
          return scope.escape(engine.callFunction(factory, engine.undefined, input, draw))
        } finally {
          draw.dispose()
        }
      })
      for (const [index, script] of data.scripts.entries()) {
        const result = engine.evalCode(script.code, 'script-' + (index + 1), script.module ? EvalFlags.TYPE_MODULE : EvalFlags.TYPE_GLOBAL)
        if (result.isPromise) {
          void engine.resolvePromise(result).then(outcome => {
            if ('error' in outcome) {
              try { moduleError = outcome.error.toString().slice(0, 300) }
              finally { outcome.error.dispose() }
            } else outcome.value.dispose()
          }).catch(() => { moduleError = '模块脚本未能完成。' })
        }
        result.dispose()
        settleMicrotasks()
        await Promise.resolve()
        if (moduleError !== undefined) throw new Error(moduleError)
      }
      run('ready')
      settleMicrotasks()
      const activity = run('drain') ?? { updates: [], active: false }
      notify({ type: 'ready', ...activity, bitmaps: painter.bitmaps() })
    } else if (vm && painter) {
      deadline = performance.now() + frameBudget
      painter.beginFrame()
      run('frame', { time: data.now, events: data.events, width: data.width, height: data.height, layouts: data.layouts })
      settleMicrotasks()
      const activity = run('drain') ?? { updates: [], active: false }
      notify({ type: 'frame', ...activity, bitmaps: painter.bitmaps() })
    }
  } catch (error) { fail(error) }
}
