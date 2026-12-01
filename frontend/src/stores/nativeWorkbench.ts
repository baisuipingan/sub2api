import { defineStore } from 'pinia'
import { computed, ref, shallowRef, watch } from 'vue'
import { useAuthStore } from './auth'
import { refreshAuthTokens } from '@/api/tokenRefresh'
import type { NativeApproval, NativeRunInput, NativeRunPhase, NativeTextPlacement, NativeWorkerCommand, NativeWorkerEvent } from '@/workbench-native/protocol'
import { assertWorkbenchAccountToken } from '@/workbench-native/workspace/cloud'
import { activityReferences, type NativePresentedCheckPoint, type NativeToolActivity } from '@/workbench-native/presentation'
import { closeNativeAccountOutbox, getNativeAccountOutbox } from '@/workbench-native/workspace/accountOutbox'
import { isNativeExtensionGrantActive, selectNativeExtensions } from '@/workbench-native/extensions/catalog'
import { closeNativeMCPConnection, readNativeExtensionResource } from '@/workbench-native/extensions/mcp'
import type { NativeExtensionEvent } from '@/workbench-native/extensions/definitions'

export const useNativeWorkbenchStore = defineStore('nativeWorkbench', () => {
  const auth = useAuthStore()
  const sessionId = ref('')
  const accountId = ref<number>()
  const busy = ref(false)
  const startedAt = ref<number>()
  const phase = shallowRef<NativeRunPhase>()
  const approvals = shallowRef<NativeApproval[]>([])
  const extensionEvents = shallowRef<NativeExtensionEvent[]>([])
  const queuedSteering = shallowRef<{ id: string; text: string }>()
  let queuedSteeringDurable = false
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
  let outbox: ReturnType<typeof getNativeAccountOutbox> | undefined
  let extensionScope: AbortController | undefined

  function finishWorker(current: Worker, interrupted = false) {
    if (worker !== current) return
    extensionScope?.abort()
    current.terminate()
    worker = undefined
    approvals.value = []
    busy.value = false
    startedAt.value = undefined
    phase.value = undefined
    textParts.value = []
    const unsaved = queuedSteering.value
    queuedSteering.value = undefined
    if (unsaved && !queuedSteeringDurable && accountId.value === auth.user?.id) {
      const previous = recoverableSteering.value.get(sessionId.value)
      const text = previous ? previous + '\n\n' + unsaved.text : unsaved.text
      recoverableSteering.value = new Map(recoverableSteering.value).set(sessionId.value, text)
    }
    queuedSteeringDurable = false
    if (interrupted) {
      error.value = '浏览器任务已停止，可以从最近的检查点继续。'
    }
    for (const resolve of idleWaiters) resolve()
    idleWaiters.clear()
  }

  watch(() => auth.user?.id, (userId, previousUserId) => {
    if (previousUserId !== undefined && previousUserId !== userId) closeNativeAccountOutbox(previousUserId)
    outbox = userId ? getNativeAccountOutbox(userId) : undefined
    void outbox?.flush()
    if (previousUserId !== undefined && userId !== previousUserId) {
      closeNativeMCPConnection(previousUserId)
      queuedSteering.value = undefined
      recoverableSteering.value = new Map()
      void stopAndWait()
    }
  }, { flush: 'sync', immediate: true })

  function send(command: NativeWorkerCommand) {
    worker?.postMessage(command)
  }

  function start(input: NativeRunInput) {
    if (busy.value) throw new Error('请先完成当前标签页正在运行的任务。')
    if (auth.user?.id !== input.userId) throw new Error('登录账号已改变，请重新打开工作台。')
    assertWorkbenchAccountToken(input.userId)
    assertWorkbenchAccountToken(input.userId, input.sessionToken)
    const extensions = selectNativeExtensions(input.userId, input.sessionId)
    worker ??= new Worker(new URL('../workbench-native/agent.worker.ts', import.meta.url), { type: 'module' })
    const current = worker
    const scope = new AbortController()
    extensionScope = scope
    current.onmessage = ({ data }: MessageEvent<NativeWorkerEvent>) => {
      if (worker !== current) return
      switch (data.type) {
        case 'state': checkpoint.value = data.checkpoint; textParts.value = []; break
        case 'phase': phase.value = data.phase; break
        case 'steering-queued':
          if (queuedSteering.value?.id === data.id) queuedSteeringDurable = true
          break
        case 'steering-saved':
          if (queuedSteering.value?.id === data.id) queuedSteering.value = undefined
          break
        case 'steering-rejected': {
          const pending = queuedSteering.value
          if (pending?.id === data.id) {
            queuedSteering.value = undefined
            recoverableSteering.value = new Map(recoverableSteering.value).set(sessionId.value, pending.text)
          }
          break
        }
        case 'output': {
          const parts = textParts.value.slice()
          const text = data.replace ? data.text : (parts[data.index]?.text ?? '') + data.text
          parts[data.index] = { text, placement: data.placement }
          textParts.value = parts
          break
        }
        case 'tool': liveTools.value = new Map(liveTools.value).set(data.activity.id, data.activity); break
        case 'error': error.value = data.message; break
        case 'extension-event':
          extensionEvents.value = [...extensionEvents.value.slice(-79), data.event]
          break
        case 'approval':
          if (checkpoint.value?.runId === data.approval.turnId) approvals.value = [...approvals.value, data.approval]
          break
        case 'approval-settled':
          approvals.value = approvals.value.filter(item => item.turnId !== data.turnId || item.itemId !== data.itemId)
          break
        case 'extension-request':
          void (async () => {
            const reply: Extract<NativeWorkerCommand, { type: 'extension-result' }> = { type: 'extension-result', id: data.id }
            try {
              if (scope.signal.aborted || data.grant.userId !== auth.user?.id || data.grant.sessionId !== input.sessionId ||
                  !isNativeExtensionGrantActive(data.grant)) return
              assertWorkbenchAccountToken(input.userId)
              reply.allowed = true
              if (data.uri !== undefined) {
                const resource = await readNativeExtensionResource(data.grant, data.uri, scope.signal)
                assertWorkbenchAccountToken(input.userId)
                scope.signal.throwIfAborted()
                reply.resource = resource
              }
            } catch {
              reply.allowed = false
            } finally {
              if (worker === current) current.postMessage(reply)
            }
          })()
          break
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
          if (checkpoint.value && !['running', 'interrupted'].includes(checkpoint.value.status)) void outbox?.flush()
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
    phase.value = { kind: 'waiting-for-model' }
    checkpoint.value = undefined
    textParts.value = []
    liveTools.value = new Map()
    extensionEvents.value = []
    error.value = ''
    send({ type: 'run', input: { ...input, commandId: input.commandId ?? crypto.randomUUID(),
      extensions } })
  }

  function stop() {
    extensionScope?.abort()
    send({ type: 'stop', expectedTurnId: checkpoint.value?.runId })
  }
  function decideApproval(approval: NativeApproval, allowed: boolean) {
    if (!approvals.value.some(item => item.turnId === approval.turnId && item.itemId === approval.itemId)) return
    send({ type: 'approval-decision', turnId: approval.turnId, itemId: approval.itemId, allowed })
  }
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
    const expectedTurnId = checkpoint.value?.runId
    if (!worker || !busy.value || !expectedTurnId || phase.value?.kind === 'stopping' || queuedSteering.value ||
      !text.trim() || text.length > 16_000 || accountId.value !== auth.user?.id) return false
    const id = crypto.randomUUID()
    queuedSteeringDurable = false
    worker.postMessage({ type: 'steer', id, text, expectedTurnId } satisfies NativeWorkerCommand)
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
    sessionId, accountId, busy, startedAt, phase, approvals, decideApproval, extensionEvents, steeringPending, recoverableSteering,
    checkpoint, turns, output, commentary, error, start, stop, stopAndWait, steer, takeRecoverableSteering,
  }
})
