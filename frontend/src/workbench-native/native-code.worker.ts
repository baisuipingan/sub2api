import { serveCodemodeRemote, type CodemodeRemoteMessage, type CodemodeRemoteExchange, type CodemodeRemoteReply, type CodemodeRemoteRequest } from '@earendil-works/pi-codemode/portable'

let active = false

self.addEventListener('message', async ({ data }: MessageEvent<{ request: CodemodeRemoteRequest; wasm: ArrayBuffer; port: MessagePort }>) => {
  if (active) return
  active = true
  const { request, port } = data
  let id = 0
  let remainingOutput = 48_000
  let tooMuchOutput = false
  const pending = new Map<number, (reply: CodemodeRemoteReply) => void>()
  port.onmessage = ({ data }: MessageEvent<{ id: number; reply: CodemodeRemoteReply }>) => {
    pending.get(data.id)?.(data.reply)
    pending.delete(data.id)
  }
  const exchange: CodemodeRemoteExchange = messages => {
    if (tooMuchOutput) return Promise.resolve({ type: 'stop' })
    const visible: CodemodeRemoteMessage[] = []
    for (const message of messages) {
      if (message.type === 'output') {
        if (message.item.type !== 'text') continue
        remainingOutput -= message.item.text.length + 32
      }
      if (message.type === 'done' && message.ok) remainingOutput -= (message.value?.length ?? 0) + message.writes.length
      if (remainingOutput < 0) {
        tooMuchOutput = true
        port.postMessage({ id: ++id, messages: [{ type: 'failure', error: { kind: 'sandbox', message: '代码输出过长，请只返回所需的结果。' } }] })
        return Promise.resolve({ type: 'stop' })
      }
      visible.push(message)
    }
    return new Promise(resolve => {
      const key = ++id
      pending.set(key, resolve)
      port.postMessage({ id: key, messages: visible })
    })
  }
  try {
    const wasm = await WebAssembly.compile(data.wasm)
    await serveCodemodeRemote(request, exchange, { wasm, maxInterruptBudget: 200_000, maxMemoryLimitBytes: 32 * 1024 * 1024 })
  } catch {
    await exchange([{ type: 'failure', error: { kind: 'sandbox', message: '无法初始化浏览器代码执行环境。' } }])
  } finally {
    port.postMessage({ type: 'settled' })
    port.close()
  }
})
