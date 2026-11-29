import { defineStore } from 'pinia'
import { ref, shallowRef, watch } from 'vue'
import { useAuthStore } from './auth'
import { refreshAuthTokens } from '@/api/tokenRefresh'
import type { NativeCheckPoint, NativeRunInput, NativeWorkerCommand, NativeWorkerEvent } from '@/workbench-native/protocol'
import { assertWorkbenchAccountToken } from '@/workbench-native/workspace/cloud'

export const useNativeWorkbenchStore = defineStore('nativeWorkbench', () => {
  const auth = useAuthStore()
  const sessionId = ref('')
  const accountId = ref<number>()
  const busy = ref(false)
  const checkpoint = shallowRef<NativeCheckPoint>()
  const output = ref('')
  const tools = ref<Extract<NativeWorkerEvent, { type: 'tool' }>[]>([])
  const error = ref('')
  let worker: Worker | undefined
  const idleWaiters = new Set<() => void>()

  function finishWorker(current: Worker, interrupted = false) {
    if (worker !== current) return
    current.terminate()
    worker = undefined
    busy.value = false
    if (interrupted) {
      output.value = ''
      error.value = '浏览器任务已停止，可以从最近的检查点继续。'
    }
    for (const resolve of idleWaiters) resolve()
    idleWaiters.clear()
  }

  watch(() => auth.user?.id, (userId, previousUserId) => {
    if (previousUserId !== undefined && userId !== previousUserId) void stopAndWait()
  }, { flush: 'sync' })

  function send(command: NativeWorkerCommand) {
    worker?.postMessage(command)
  }

  function start(input: NativeRunInput) {
    if (busy.value) throw new Error('请先完成当前标签页正在运行的任务。')
    if (auth.user?.id !== input.userId) throw new Error('登录账号已改变，请重新打开工作台。')
    assertWorkbenchAccountToken(input.userId)
    assertWorkbenchAccountToken(input.userId, input.sessionToken)
    worker ??= new Worker(new URL('../workbench-native/agent.worker.ts', import.meta.url), { type: 'module' })
    const current = worker
    current.onmessage = ({ data }: MessageEvent<NativeWorkerEvent>) => {
      if (worker !== current) return
      switch (data.type) {
        case 'state': checkpoint.value = data.checkpoint; output.value = ''; break
        case 'delta': output.value = data.message ? output.value + data.message : ''; break
        case 'tool': tools.value = [...tools.value.filter(tool => tool.id !== data.id), data]; break
        case 'error': error.value = data.message; break
        case 'refresh-auth':
          void (async () => {
            let token: string | undefined
            try {
              if (auth.user?.id === data.userId) {
                assertWorkbenchAccountToken(data.userId)
                const response = await refreshAuthTokens({ failedAccessToken: data.failedToken })
                if (auth.user?.id === data.userId) {
                  assertWorkbenchAccountToken(data.userId)
                  token = assertWorkbenchAccountToken(data.userId, response.access_token)
                }
              }
            } catch { /* The Agent will surface a recoverable authentication error. */ }
            if (worker === current) current.postMessage({ type: 'refresh-auth-result', requestId: data.requestId, userId: data.userId, token })
          })()
          break
        case 'idle':
          finishWorker(current)
          break
      }
    }
    current.onerror = event => {
      event.preventDefault()
      if (worker !== current) return
      finishWorker(current, true)
    }
    current.onmessageerror = () => {
      if (worker !== current) return
      finishWorker(current, true)
    }
    sessionId.value = input.sessionId
    accountId.value = input.userId
    busy.value = true
    checkpoint.value = undefined
    output.value = ''
    tools.value = []
    error.value = ''
    send({ type: 'run', input })
  }

  function stop() { send({ type: 'stop' }) }
  function stopAndWait(timeoutMs = 9_000): Promise<void> {
    if (!busy.value) return Promise.resolve()
    const current = worker
    if (!current) { busy.value = false; return Promise.resolve() }
    stop()
    return new Promise(resolve => {
      let settled = false
      const finish = () => {
        if (settled) return
        settled = true
        clearTimeout(timer)
        idleWaiters.delete(finish)
        resolve()
      }
      const timer = setTimeout(() => {
        finishWorker(current, true)
        finish()
      }, timeoutMs)
      idleWaiters.add(finish)
    })
  }
  function steer(text: string) { send({ type: 'steer', text }) }
  return { sessionId, accountId, busy, checkpoint, output, tools, error, start, stop, stopAndWait, steer }
})
