import type { CodemodeRemote } from '@earendil-works/pi-codemode/portable'
import wasmUrl from 'quickjs-wasi/quickjs.wasm?url'

let wasmBytes: ArrayBuffer | undefined

export function browserCodeSandbox(signal?: AbortSignal, timeoutMs = 95_000): CodemodeRemote {
  return {
    async execute(request, exchange) {
      signal?.throwIfAborted()
      const bytes = (wasmBytes ??= await loadWasm(signal)).slice(0)
      signal?.throwIfAborted()
      const worker = new Worker(new URL('./native-code.worker.ts', import.meta.url), { type: 'module' })
      const channel = new MessageChannel()
      let cleanup: (() => void) | undefined
      try {
        await new Promise<void>((resolve, reject) => {
          const finish = (error?: Error) => error ? reject(error) : resolve()
          const timeout = setTimeout(() => finish(new Error('浏览器代码执行超时。')), timeoutMs)
          const abort = () => finish()
          signal?.addEventListener('abort', abort, { once: true })
          cleanup = () => {
            clearTimeout(timeout)
            signal?.removeEventListener('abort', abort)
          }
          worker.onerror = () => finish(new Error('无法启动浏览器代码执行环境。'))
          channel.port1.onmessageerror = () => finish(new Error('无法读取代码执行结果。'))
          channel.port1.onmessage = ({ data }) => {
            if (data.type === 'settled') return finish()
            void exchange(data.messages).then(reply => {
              channel.port1.postMessage({ id: data.id, reply })
            }).catch(() => finish(new Error('代码工具通道中断。')))
          }
          try {
            worker.postMessage({ request, wasm: bytes, port: channel.port2 }, [bytes, channel.port2])
          } catch {
            finish(new Error('无法打开代码工具通道。'))
          }
        })
      } finally {
        cleanup?.()
        channel.port1.close()
        channel.port2.close()
        worker.terminate()
      }
    },
  }
}

async function loadWasm(signal?: AbortSignal) {
  const response = await fetch(wasmUrl, { credentials: 'omit', redirect: 'error', signal })
  if (!response.ok) throw new Error('无法加载浏览器代码执行组件。')
  return response.arrayBuffer()
}
