import { defineStore } from 'pinia'
import { computed, ref, shallowRef, watch } from 'vue'
import { useAuthStore } from './auth'
import { refreshAuthTokens } from '@/api/tokenRefresh'
import type { NativeRunInput, NativeRunPhase, NativeTextPlacement, NativeWorkerCommand, NativeWorkerEvent } from '@/workbench-native/protocol'
import { assertWorkbenchAccountToken } from '@/workbench-native/workspace/cloud'
import { activityReferences, type NativePresentedCheckPoint, type NativeToolActivity } from '@/workbench-native/presentation'
import { openNativeWorkspace } from '@/workbench-native/workspace'
import { createNativeConversationSync } from '@/workbench-native/workspace/conversationSync'
import { createNativeDeliveries } from '@/workbench-native/workspace/deliveries'

export const useNativeWorkbenchStore = defineStore('nativeWorkbench', () => {
  const auth = useAuthStore()
  const sessionId = ref('')
  const accountId = ref<number>()
  const busy = ref(false)
  const startedAt = ref<number>()
  const phase = shallowRef<NativeRunPhase>()
  const queuedSteering = shallowRef<{ id: string; text: string }>()
  const steeringPending = computed(() => Boolean(queuedSteering.value))
  const recoverableSteering = shallowRef(new Map<string, string>())
  const checkpoint = shallowRef<NativePresentedCheckPoint>()
  const textParts = shallowRef<Array<{ placement: NativeTextPlacement; text: string }>>([])
  const output = computed(() => textParts.value.filter(part => part.placement === 'answer').map(part => part.text).join('\n\n'))
  const commentary = computed(() => textParts.value.filter(part => part.placement === 'commentary').map(part => part.text).join('\n\n'))
  const liveTools = shallowRef(new Map<string, NativeToolActivity>())
  const turns = computed(() => (checkpoint.value?.turns ?? []).map(turn => {
    if (!liveTools.value.size || !busy.value) return turn
    const items = turn.items.map(item => {
      if (item.kind !== 'tool' || item.state !== 'pending') return item
      return liveTools.value.get(item.id) ?? item
    })
    return { ...turn, items, references: activityReferences(items) }
  }))
  const error = ref('')
  let worker: Worker | undefined
  const idleWaiters = new Set<() => void>()

  async function publishFinishedTurn(userId: number | undefined) {
    if (!userId || userId !== auth.user?.id) return
    const controller = new AbortController()
    const unwatch = watch(() => auth.user?.id, id => { if (id !== userId) controller.abort() }, { flush: 'sync' })
    try {
      const workspace = await openNativeWorkspace(userId)
      const sync = createNativeConversationSync(userId, workspace)
      const abort = () => sync.close()
      controller.signal.addEventListener('abort', abort, { once: true })
      try {
        controller.signal.throwIfAborted()
        await sync.flush()
        controller.signal.throwIfAborted()
        await createNativeDeliveries(userId, workspace).flush({ signal: controller.signal })
      } finally {
        controller.signal.removeEventListener('abort', abort)
        sync.close()
        workspace.close()
      }
    } catch { /* The account-scoped outbox remains available for the next sync. */ }
    finally { unwatch() }
  }

  function finishWorker(current: Worker, interrupted = false) {
    if (worker !== current) return
    current.terminate()
    worker = undefined
    busy.value = false
    startedAt.value = undefined
    phase.value = undefined
    textParts.value = []
    const unsaved = queuedSteering.value
    queuedSteering.value = undefined
    if (unsaved && accountId.value === auth.user?.id) {
      const previous = recoverableSteering.value.get(sessionId.value)
      const text = previous ? previous + '\n\n' + unsaved.text : unsaved.text
      recoverableSteering.value = new Map(recoverableSteering.value).set(sessionId.value, text)
    }
    if (interrupted) {
      error.value = '浏览器任务已停止，可以从最近的检查点继续。'
    }
    for (const resolve of idleWaiters) resolve()
    idleWaiters.clear()
  }

  watch(() => auth.user?.id, (userId, previousUserId) => {
    if (previousUserId !== undefined && userId !== previousUserId) {
      queuedSteering.value = undefined
      recoverableSteering.value = new Map()
      void stopAndWait()
    }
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
        case 'state': checkpoint.value = data.checkpoint; textParts.value = []; break
        case 'phase': phase.value = data.phase; break
        case 'steering-saved':
          if (queuedSteering.value?.id === data.id) queuedSteering.value = undefined
          break
        case 'output': {
          const parts = textParts.value.slice()
          const text = data.replace ? data.text : (parts[data.index]?.text ?? '') + data.text
          parts[data.index] = { text, placement: data.placement }
          textParts.value = parts
          break
        }
        case 'tool': liveTools.value = new Map(liveTools.value).set(data.activity.id, data.activity); break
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
          if (checkpoint.value && !['running', 'interrupted'].includes(checkpoint.value.status)) void publishFinishedTurn(accountId.value)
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
    startedAt.value = Date.now()
    busy.value = true
    phase.value = { kind: 'generating' }
    checkpoint.value = undefined
    textParts.value = []
    liveTools.value = new Map()
    error.value = ''
    send({ type: 'run', input })
  }

  function stop() { send({ type: 'stop' }) }
  function stopAndWait(timeoutMs = 9_000): Promise<void> {
    if (!busy.value) return Promise.resolve()
    const current = worker
    if (!current) {
      busy.value = false
      startedAt.value = undefined
      phase.value = undefined
      return Promise.resolve()
    }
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
  function steer(text: string): boolean {
    if (!worker || !busy.value || queuedSteering.value || !text.trim() || text.length > 16_000 || accountId.value !== auth.user?.id) return false
    const id = crypto.randomUUID()
    worker.postMessage({ type: 'steer', id, text } satisfies NativeWorkerCommand)
    queuedSteering.value = { id, text }
    return true
  }

  function takeRecoverableSteering(id: string): string | undefined {
    const pending = new Map(recoverableSteering.value)
    const text = pending.get(id)
    if (pending.delete(id)) recoverableSteering.value = pending
    return text
  }

  return {
    sessionId, accountId, busy, startedAt, phase, steeringPending, recoverableSteering,
    checkpoint, turns, output, commentary, error, start, stop, stopAndWait, steer, takeRecoverableSteering,
  }
})
