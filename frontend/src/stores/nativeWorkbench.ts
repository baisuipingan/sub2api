import { defineStore } from 'pinia'
import { computed, ref, shallowRef, watch } from 'vue'
import { useAuthStore } from './auth'
import { refreshAuthTokens } from '@/api/tokenRefresh'
import type { NativeApproval, NativeRunInput, NativeRunPhase, NativeTextPlacement, NativeWorkerCommand, NativeWorkerEvent } from '@/workbench-native/protocol'
import { assertWorkbenchAccountToken } from '@/workbench-native/workspace/cloud'
import { activityReferences, type NativePresentedCheckPoint, type NativeToolActivity } from '@/workbench-native/presentation'
import { closeNativeAccountOutbox, getNativeAccountOutbox } from '@/workbench-native/workspace/accountOutbox'
import { isNativeExtensionGrantActive, selectNativeExtensions } from '@/workbench-native/extensions/catalog'
import { callNativeExtensionTool, closeNativeMCPConnection, nativeMCPAuthorizationLive, nativeMCPConnectionAllowed, readNativeExtensionResource } from '@/workbench-native/extensions/mcp'
import { getNativeExtensionPolicy, nativeGrantAllowed } from '@/workbench-native/extensions/policy'
import type { NativeExtensionEvent } from '@/workbench-native/extensions/definitions'
import { currentNativeDirectory, disconnectNativeDirectory, runNativeDirectoryAction } from '@/workbench-native/workspace/directory'
import { standaloneAgent } from '@/standalone-agent/mode'
import type { NativeDirectoryApproval } from '@/workbench-native/workspace/directoryProtocol'
import { canRunIsolatedHTML } from '@/components/workbench/chat/htmlPreviewProtocol'
import { isWorkbenchHTML, maxWorkbenchHTMLPreviewBytes } from '@/utils/workbenchHTML'
import { openNativeWorkspace } from '@/workbench-native/workspace'
import { combineNativeSignals } from '@/workbench-native/abort'

export const useNativeWorkbenchStore = defineStore('nativeWorkbench', () => {
  const auth = useAuthStore()
  const sessionId = ref('')
  const accountId = ref<number>()
  const busy = ref(false)
  const startedAt = ref<number>()
  const phase = shallowRef<NativeRunPhase>()
  const approvals = shallowRef<NativeApproval[]>([])
  const confirmedMCP = new Map<string, NonNullable<NativeApproval['connector']>>()
  const directoryApproval = shallowRef<NativeDirectoryApproval>()
  let resolveDirectoryApproval: ((allowed: boolean) => void) | undefined
  const extensionEvents = shallowRef<NativeExtensionEvent[]>([])
  const queuedSteering = shallowRef<{ id: string; text: string }>()
  let queuedSteeringDurable = false
  const steeringPending = computed(() => Boolean(queuedSteering.value))
  const recoverableSteering = shallowRef(new Map<string, string>())
  const checkpoint = shallowRef<NativePresentedCheckPoint>()
  type TextDelta = Extract<NativeWorkerEvent, { type: 'output' }>
  const textParts = shallowRef<Array<{ placement: NativeTextPlacement; text: string }>>([])
  let textFrame: number | undefined
  let pendingText: TextDelta[] = []
  let phaseStarted = 0
  let timingStarted = 0
  let phaseElapsed = new Map<NativeRunPhase['kind'], number>()
  let reconnects = 0

  function setPhase(next?: NativeRunPhase) {
    const now = performance.now()
    const prior = phase.value?.kind
    if (prior) phaseElapsed.set(prior, (phaseElapsed.get(prior) ?? 0) + now - phaseStarted)
    if (next?.kind === 'reconnecting' && (prior !== 'reconnecting' ||
        (phase.value?.kind === 'reconnecting' && phase.value.attempt !== next.attempt))) reconnects++
    phaseStarted = now
    phase.value = next
  }

  function resetTextOutput() {
    if (textFrame !== undefined) cancelAnimationFrame(textFrame)
    textFrame = undefined
    pendingText = []
    textParts.value = []
  }

  function flushTextOutput() {
    if (textFrame !== undefined) cancelAnimationFrame(textFrame)
    textFrame = undefined
    if (!pendingText.length) return
    const parts = textParts.value.slice()
    for (const delta of pendingText) {
      const text = delta.replace ? delta.text : (parts[delta.index]?.text ?? '') + delta.text
      parts[delta.index] = { text, placement: delta.placement }
    }
    pendingText = []
    textParts.value = parts
  }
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
  let subscribeToRun: (() => void) | undefined

  function finishWorker(current: Worker, interrupted = false) {
    if (worker !== current) return
    extensionScope?.abort()
    if (subscribeToRun) document.removeEventListener('visibilitychange', subscribeToRun)
    subscribeToRun = undefined
    current.terminate()
    worker = undefined
    approvals.value = []
    confirmedMCP.clear()
    busy.value = false
    startedAt.value = undefined
    setPhase()
    if (phaseElapsed.size && typeof performance.measure === 'function') {
      if (performance.getEntriesByName('hahacode-workbench-turn', 'measure').length >= 32) {
        performance.clearMeasures('hahacode-workbench-turn')
      }
      performance.measure('hahacode-workbench-turn', {
        start: timingStarted,
        end: phaseStarted,
        detail: { status: interrupted ? 'interrupted' : checkpoint.value?.status,
          phase_ms: Object.fromEntries([...phaseElapsed].map(([kind, elapsed]) => [kind, Math.round(elapsed)])), reconnects },
      })
    }
    resetTextOutput()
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
    outbox = userId && !standaloneAgent ? getNativeAccountOutbox(userId) : undefined
    void outbox?.flush()
    if (previousUserId !== undefined && userId !== previousUserId) {
      closeNativeMCPConnection(previousUserId)
      disconnectNativeDirectory(previousUserId)
      queuedSteering.value = undefined
      recoverableSteering.value = new Map()
      void stopAndWait()
    }
  }, { flush: 'sync', immediate: true })

  function send(command: NativeWorkerCommand) {
    worker?.postMessage(command)
  }

  function start(input: NativeRunInput, project?: { id: string }) {
    if (busy.value) throw new Error('请先完成当前标签页正在运行的任务。')
    if (auth.user?.id !== input.userId) throw new Error('登录账号已改变，请重新打开工作台。')
    assertWorkbenchAccountToken(input.userId)
    assertWorkbenchAccountToken(input.userId, input.sessionToken)
    const extensions = selectNativeExtensions(input.userId, input.sessionId, project?.id)
    if (extensions?.connector && !nativeMCPAuthorizationLive(input.userId, extensions.connector.grant.revision)) {
      delete extensions.connector
    }
    const directoryGrant = standaloneAgent || project ? undefined : currentNativeDirectory(input.userId, input.sessionId)
    worker ??= new Worker(new URL('../workbench-native/agent.worker.ts', import.meta.url), { type: 'module' })
    const current = worker
    const scope = new AbortController()
    extensionScope = scope
    let sequence = 0
    let pendingReplay = false
    let waitingToFinish = false
    let replayTimeout: number | undefined
    const requestReplay = () => {
      if (pendingReplay || worker !== current) return
      pendingReplay = true
      send({ type: 'subscribe', conversationId: input.sessionId, after: sequence })
      replayTimeout = window.setTimeout(() => {
        pendingReplay = false
        if (waitingToFinish) finishWorker(current, true)
      }, 1_000)
    }
    const finishWhenReady = () => {
      if (!waitingToFinish || pendingReplay) return
      finishWorker(current)
      if (checkpoint.value && !['running', 'interrupted'].includes(checkpoint.value.status)) void outbox?.flush()
    }
    scope.signal.addEventListener('abort', () => window.clearTimeout(replayTimeout), { once: true })
    subscribeToRun = () => { if (!document.hidden && checkpoint.value) requestReplay() }
    document.addEventListener('visibilitychange', subscribeToRun)
    let pendingExtensionPolicy: ReturnType<typeof getNativeExtensionPolicy> | undefined
    const refreshExtensionPolicy = () => pendingExtensionPolicy ??= getNativeExtensionPolicy(scope.signal).finally(() => {
      pendingExtensionPolicy = undefined
    })
    current.onmessage = ({ data }: MessageEvent<NativeWorkerEvent>) => {
      if (worker !== current) return
      switch (data.type) {
        case 'run-events':
        case 'state': {
          const update = data.update
          if (update && update.conversationId !== input.sessionId) break
          if (update?.replay) {
            pendingReplay = false
            window.clearTimeout(replayTimeout)
          }
          if (update && update.sequence < sequence) {
            if (data.type === 'run-events') requestReplay()
            else finishWhenReady()
            break
          }
          const events = update?.events.filter(event => event.sequence > sequence) ?? []
          if (update && !update.reset && (events.some((event, index) => event.sequence !== sequence + index + 1) ||
              sequence + events.length !== update.sequence)) {
            requestReplay()
            break
          }
          for (const item of events) {
            if (item.kind === 'steering' && item.itemId === queuedSteering.value?.id) {
              if (item.state === 'applied') queuedSteering.value = undefined
              else if (item.state === 'queued') queuedSteeringDurable = true
            }
            if (item.kind === 'approval' && (item.state === 'granted' || item.state === 'denied')) {
              approvals.value = approvals.value.filter(approval => approval.turnId !== item.turnId || approval.itemId !== item.itemId)
            }
          }
          if (update) sequence = update.sequence
          if (data.type === 'run-events') {
            requestReplay()
            break
          }
          const sameRun = checkpoint.value?.runId === data.checkpoint.runId
          if (!update?.replay || update.reset || events.length || !sameRun) resetTextOutput()
          checkpoint.value = data.checkpoint
          finishWhenReady()
          break
        }
        case 'phase':
          if (!data.turnId || !checkpoint.value || data.turnId === checkpoint.value.runId) setPhase(data.phase)
          break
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
          if (data.turnId && checkpoint.value && data.turnId !== checkpoint.value.runId) break
          pendingText.push(data)
          if (document.hidden || pendingText.length >= 128) flushTextOutput()
          else textFrame ??= requestAnimationFrame(flushTextOutput)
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
        case 'directory-request':
          void (async () => {
            const reply: Extract<NativeWorkerCommand, { type: 'directory-result' }> = { type: 'directory-result', id: data.id }
            try {
              if (directoryGrant?.id !== data.grantId || checkpoint.value?.runId !== data.turnId) throw new Error('本机目录授权已失效。')
              const assertAccount = () => {
                if (worker !== current || auth.user?.id !== input.userId) throw new Error('登录账号已改变，请重新打开工作台。')
                assertWorkbenchAccountToken(input.userId)
              }
              reply.value = await runNativeDirectoryAction(input.userId, input.sessionId, data.grantId,
                `${data.turnId}:${data.itemId}`, data.action, {
                  signal: scope.signal, assertAccount, approve: askDirectoryApproval,
                })
            } catch (cause) {
              reply.error = cause instanceof Error ? cause.message : '本机目录操作未完成。'
            } finally {
              if (worker === current) current.postMessage(reply)
            }
          })()
          break
        case 'extension-request':
          void (async () => {
            const reply: Extract<NativeWorkerCommand, { type: 'extension-result' }> = { type: 'extension-result', id: data.id }
            try {
              const currentProjectId = async () => {
                if (!project) return undefined
                const workspace = await openNativeWorkspace(input.userId)
                try { return (await workspace.getSession(input.sessionId))?.projectId }
                finally { workspace.close() }
              }
              const projectId = await currentProjectId()
              if (scope.signal.aborted || data.grant.userId !== auth.user?.id || data.grant.sessionId !== input.sessionId ||
                  projectId !== project?.id || !isNativeExtensionGrantActive(data.grant, projectId)) return
              assertWorkbenchAccountToken(input.userId)
              if (data.grant.kind !== 'project') {
                const policy = await refreshExtensionPolicy()
                scope.signal.throwIfAborted()
                assertWorkbenchAccountToken(input.userId)
                if (await currentProjectId() !== projectId || !isNativeExtensionGrantActive(data.grant, projectId) ||
                    !nativeGrantAllowed(policy, data.grant)) return
                if (data.grant.kind === 'connector' && (!nativeMCPConnectionAllowed(input.userId, policy) ||
                    !nativeMCPAuthorizationLive(input.userId, data.grant.revision))) return
              }
              reply.allowed = true
              if (data.uri !== undefined) {
                const resource = await readNativeExtensionResource(data.grant, data.uri, scope.signal, projectId)
                assertWorkbenchAccountToken(input.userId)
                scope.signal.throwIfAborted()
                reply.resource = resource
              }
              if (data.call) {
                const { turnId, itemId, tool, endpoint, arguments: args } = data.call
                const key = JSON.stringify([turnId, itemId])
                const confirmed = confirmedMCP.get(key)
                if (data.grant.kind !== 'connector' || turnId !== checkpoint.value?.runId ||
                    confirmed?.endpoint !== endpoint || confirmed.name !== tool.name || confirmed.arguments !== args) {
                  throw new Error('该外部工具调用未经本次确认。')
                }
                confirmedMCP.delete(key)
                const assertAccount = () => {
                  scope.signal.throwIfAborted()
                  if (worker !== current || auth.user?.id !== input.userId) throw new Error('连接器操作已结束。')
                  assertWorkbenchAccountToken(input.userId)
                }
                reply.result = await callNativeExtensionTool(data.grant, data.call, async () => {
                  const latest = await refreshExtensionPolicy()
                  assertAccount()
                  if (await currentProjectId() !== projectId || !isNativeExtensionGrantActive(data.grant, projectId) ||
                      !latest.allow_direct_mcp || !nativeMCPConnectionAllowed(input.userId, latest)) throw new Error('直连 MCP 工具已停用。')
                }, scope.signal, projectId)
              }
            } catch (error) {
              reply.allowed = false
              if (data.call && !scope.signal.aborted) reply.error = error instanceof Error ? error.message : '连接器工具未能发出。'
            } finally {
              if (worker === current) current.postMessage(reply)
            }
          })()
          break
        case 'html-test-request':
          void (async () => {
            const reply: Extract<NativeWorkerCommand, { type: 'html-test-result' }> = { type: 'html-test-result', id: data.id }
            const abort = combineNativeSignals([scope.signal, AbortSignal.timeout(9_500)])
            const assertScope = () => {
              abort.throwIfAborted()
              if (worker !== current || auth.user?.id !== input.userId || sessionId.value !== input.sessionId ||
                  checkpoint.value?.runId !== data.turnId) throw new Error('这次网页验收已不属于当前对话。')
              assertWorkbenchAccountToken(input.userId)
            }
            try {
              assertScope()
              const workspace = await openNativeWorkspace(input.userId)
              let html: string
              try {
                const file = await workspace.readConversationFile(input.sessionId, data.versionId, abort)
                if (!isWorkbenchHTML(file.name) || !file.size || file.size > maxWorkbenchHTMLPreviewBytes) {
                  throw new Error('请选择当前对话中的有效 HTML 文件。')
                }
                html = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
              } finally { workspace.close() }
              const { testHtmlInteraction } = await import('@/components/workbench/chat/testHtmlInteraction')
              assertScope()
              reply.report = await testHtmlInteraction(html, data.steps, abort)
              assertScope()
            } catch (error) {
              delete reply.report
              reply.error = error instanceof Error ? error.message : '网页交互验收未完成。'
            } finally {
              if (worker === current && !scope.signal.aborted) current.postMessage(reply)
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
          if (pendingReplay) { waitingToFinish = true; break }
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
    timingStarted = performance.now()
    phaseElapsed = new Map()
    reconnects = 0
    setPhase({ kind: 'waiting-for-model' })
    checkpoint.value = undefined
    resetTextOutput()
    liveTools.value = new Map()
    extensionEvents.value = []
    error.value = ''
    send({ type: 'run', input: { ...input, workspaceProjectId: project?.id ?? null, commandId: input.commandId ?? crypto.randomUUID(),
      extensions, directoryGrant, htmlInteraction: canRunIsolatedHTML() ? true : undefined,
      ...(standaloneAgent ? { localOnly: true } : {}) } })
  }

  function askDirectoryApproval(approval: NativeDirectoryApproval, signal: AbortSignal): Promise<boolean> {
    signal.throwIfAborted()
    if (directoryApproval.value) throw new Error('已有一项本机文件修改正在等待确认。')
    return new Promise(resolve => {
      const settle = (allowed: boolean) => {
        signal.removeEventListener('abort', abort)
        resolveDirectoryApproval = undefined
        directoryApproval.value = undefined
        resolve(allowed)
      }
      const abort = () => settle(false)
      resolveDirectoryApproval = settle
      signal.addEventListener('abort', abort, { once: true })
      directoryApproval.value = approval
    })
  }

  function decideDirectoryApproval(id: string, allowed: boolean) {
    if (directoryApproval.value?.id === id) resolveDirectoryApproval?.(allowed)
  }

  function stop() {
    extensionScope?.abort()
    send({ type: 'stop', expectedTurnId: checkpoint.value?.runId })
  }
  function stopChild(expectedTurnId: string, childId: string) {
    if (!worker || !busy.value || checkpoint.value?.runId !== expectedTurnId || phase.value?.kind === 'stopping' ||
      accountId.value !== auth.user?.id || ![...liveTools.value.values()].some(tool =>
        tool.state === 'running' && tool.childRuns?.some(child => child.id === childId && child.status === 'running'))) return
    send({ type: 'stop-child', expectedTurnId, childId })
  }
  function decideApproval(approval: NativeApproval, allowed: boolean) {
    const pending = approvals.value.find(item => item.turnId === approval.turnId && item.itemId === approval.itemId)
    if (!pending) return
    if (pending.connector || pending.delegatedEdit) {
      if (pending.connector) {
        const key = JSON.stringify([pending.turnId, pending.itemId])
        if (allowed) confirmedMCP.set(key, pending.connector)
        else confirmedMCP.delete(key)
      }
      approvals.value = approvals.value.filter(item => item !== pending)
    }
    send({ type: 'approval-decision', turnId: approval.turnId, itemId: approval.itemId, allowed })
  }
  function stopAndWait(timeoutMs = 9_000): Promise<void> {
    if (!busy.value) return Promise.resolve()
    const current = worker
    if (!current) {
      busy.value = false
      startedAt.value = undefined
      setPhase()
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
    sessionId, accountId, busy, startedAt, phase, approvals, decideApproval, directoryApproval, decideDirectoryApproval,
    extensionEvents, steeringPending, recoverableSteering,
    checkpoint, turns, output, commentary, error, start, stop, stopChild, stopAndWait, steer, takeRecoverableSteering,
  }
})
