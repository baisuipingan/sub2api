import { defineStore } from 'pinia'
import { computed, markRaw, reactive, ref, shallowRef, watch } from 'vue'
import { useAuthStore } from './auth'
import { refreshAuthTokens } from '@/api/tokenRefresh'
import type { NativeApproval, NativeImageProgressEvent, NativeRunInput, NativeRunPhase, NativeTextPlacement, NativeWorkerCommand, NativeWorkerEvent } from '@/workbench-native/protocol'
import { assertWorkbenchAccountToken } from '@/workbench-native/workspace/cloud'
import { activityReferences, type NativePresentedCheckPoint, type NativeToolActivity } from '@/workbench-native/presentation'
import { closeNativeAccountOutbox, getNativeAccountOutbox } from '@/workbench-native/workspace/accountOutbox'
import { isNativeExtensionGrantActive, selectNativeExtensions } from '@/workbench-native/extensions/catalog'
import { callNativeExtensionTool, closeNativeMCPConnection, nativeMCPAuthorizationLive, nativeMCPConnectionAllowed, readNativeExtensionResource } from '@/workbench-native/extensions/mcp'
import { getNativeExtensionPolicy, nativeGrantAllowed } from '@/workbench-native/extensions/policy'
import type { NativeExtensionEvent } from '@/workbench-native/extensions/definitions'
import { currentNativeDirectory, disconnectNativeDirectory, runNativeDirectoryAction } from '@/workbench-native/workspace/directory'
import type { NativeDirectoryApproval } from '@/workbench-native/workspace/directoryProtocol'
import { canRunIsolatedHTML } from '@/workbench-native/htmlPreviewProtocol'
import { isWorkbenchHTML, maxWorkbenchHTMLPreviewBytes } from '@/utils/workbenchHTML'
import { withSharedNativeWorkspace } from '@/workbench-native/workspace/shared'
import { combineNativeSignals } from '@/workbench-native/abort'

/** 同一标签页允许同时运行的原生工作台会话上限（兼顾响应速度与 QuickJS / Worker 内存开销）。 */
export const maxNativeConcurrentRuns = 3
const maxRetainedFinishedSlots = 8

type TextDelta = Extract<NativeWorkerEvent, { type: 'output' }>
type QueuedSteering = { id: string; text: string }

interface RunController {
  worker?: Worker
  extensionScope?: AbortController
  subscribeToRun?: () => void
  confirmedMCP: Map<string, NonNullable<NativeApproval['connector']>>
  resolveDirectoryApproval?: (allowed: boolean) => void
  idleWaiters: Set<() => void>
  queuedSteeringDurable: boolean
  pendingText: TextDelta[]
  textFrame?: number
  phaseStarted: number
  timingStarted: number
  phaseElapsed: Map<NativeRunPhase['kind'], number>
  reconnects: number
  sequence: number
  pendingReplay: boolean
  waitingToFinish: boolean
  replayTimeout?: number
  stopForceTimer?: number
  suppressUnread?: boolean
  finishedAt?: number
}

export interface NativeSessionRun {
  sessionId: string
  accountId: number
  projectId: string | undefined
  busy: boolean
  startedAt: number | undefined
  phase: NativeRunPhase | undefined
  approvals: NativeApproval[]
  directoryApproval: NativeDirectoryApproval | undefined
  extensionEvents: NativeExtensionEvent[]
  queuedSteering: QueuedSteering | undefined
  readonly steeringPending: boolean
  checkpoint: NativePresentedCheckPoint | undefined
  textParts: Array<{ placement: NativeTextPlacement; text: string }>
  readonly output: string
  readonly commentary: string
  liveTools: Map<string, NativeToolActivity>
  liveImageGenerations: Record<string, NativeImageProgressEvent>
  readonly turns: NativePresentedCheckPoint['turns']
  error: string
}

function createRunSlot(initial: { sessionId: string; accountId: number; projectId?: string }): NativeSessionRun {
  const sessionId = ref(initial.sessionId)
  const accountId = ref(initial.accountId)
  const projectId = ref<string | undefined>(initial.projectId)
  const busy = ref(false)
  const startedAt = ref<number | undefined>(undefined)
  const phase = shallowRef<NativeRunPhase | undefined>(undefined)
  const approvals = shallowRef<NativeApproval[]>([])
  const directoryApproval = shallowRef<NativeDirectoryApproval | undefined>(undefined)
  const extensionEvents = shallowRef<NativeExtensionEvent[]>([])
  const queuedSteering = shallowRef<QueuedSteering | undefined>(undefined)
  const steeringPending = computed(() => Boolean(queuedSteering.value))
  const checkpoint = shallowRef<NativePresentedCheckPoint | undefined>(undefined)
  const textParts = shallowRef<Array<{ placement: NativeTextPlacement; text: string }>>([])
  const output = computed(() => textParts.value.filter(part => part.placement === 'answer').map(part => part.text).join('\n\n'))
  const commentary = computed(() => textParts.value.filter(part => part.placement === 'commentary').map(part => part.text).join('\n\n'))
  const liveTools = shallowRef(new Map<string, NativeToolActivity>())
  const liveImageGenerations = shallowRef<Record<string, NativeImageProgressEvent>>({})
  const turns = computed(() => (checkpoint.value?.turns ?? []).map(turn => {
    if (!liveTools.value.size || !busy.value) return turn
    const items = turn.items.map(item => {
      if (item.kind !== 'tool' || item.state !== 'pending') return item
      return liveTools.value.get(item.id) ?? item
    })
    return { ...turn, items, references: activityReferences(items) }
  }))
  const error = ref('')

  return reactive({
    sessionId,
    accountId,
    projectId,
    busy,
    startedAt,
    phase,
    approvals,
    directoryApproval,
    extensionEvents,
    queuedSteering,
    steeringPending,
    checkpoint,
    textParts,
    output,
    commentary,
    liveTools,
    liveImageGenerations,
    turns,
    error,
  }) as unknown as NativeSessionRun
}

export const useNativeWorkbenchStore = defineStore('nativeWorkbench', () => {
  const auth = useAuthStore()
  const runs = shallowRef(new Map<string, NativeSessionRun>())
  const controllers = new Map<string, RunController>()
  const lastActiveSessionId = ref('')
  const viewedSessionId = ref('')
  const unreadCompletedSessionIds = shallowRef(new Set<string>())
  const completedRunCounter = ref(0)
  const recoverableSteering = shallowRef(new Map<string, string>())
  let outbox: ReturnType<typeof getNativeAccountOutbox> | undefined
  let unloadBound = false

  function createController(): RunController {
    return {
      confirmedMCP: new Map(),
      idleWaiters: new Set(),
      queuedSteeringDurable: false,
      pendingText: [],
      phaseStarted: 0,
      timingStarted: 0,
      phaseElapsed: new Map(),
      reconnects: 0,
      sequence: 0,
      pendingReplay: false,
      waitingToFinish: false,
    }
  }

  function currentAccountRuns() {
    const account = auth.user?.id
    const list: NativeSessionRun[] = []
    for (const run of runs.value.values()) {
      if (account === undefined || run.accountId === account) list.push(run)
    }
    return list
  }

  const runningSessionIds = computed(() =>
    currentAccountRuns().filter(run => run.busy).map(run => run.sessionId),
  )
  const waitingApprovalSessionIds = computed(() =>
    currentAccountRuns()
      .filter(run => run.busy && (run.approvals.length > 0 || Boolean(run.directoryApproval)))
      .map(run => run.sessionId),
  )
  const activeRunCount = computed(() => {
    let count = 0
    for (const run of runs.value.values()) {
      if (run.busy) count++
    }
    return count
  })
  const atCapacity = computed(() => runningSessionIds.value.length >= maxNativeConcurrentRuns)

  // 向后兼容：单槽只读字段默认反映最近一次启动的会话槽位
  const fallbackRun = computed(() => runs.value.get(lastActiveSessionId.value))
  const sessionId = computed(() => fallbackRun.value?.sessionId ?? '')
  const accountId = computed(() => fallbackRun.value?.accountId)
  const busy = computed(() => fallbackRun.value?.busy ?? false)
  const startedAt = computed(() => fallbackRun.value?.startedAt)
  const phase = computed(() => fallbackRun.value?.phase)
  const approvals = computed(() => fallbackRun.value?.approvals ?? [])
  const directoryApproval = computed(() => fallbackRun.value?.directoryApproval)
  const extensionEvents = computed(() => fallbackRun.value?.extensionEvents ?? [])
  const steeringPending = computed(() => fallbackRun.value?.steeringPending ?? false)
  const checkpoint = computed(() => fallbackRun.value?.checkpoint)
  const turns = computed(() => fallbackRun.value?.turns ?? [])
  const output = computed(() => fallbackRun.value?.output ?? '')
  const commentary = computed(() => fallbackRun.value?.commentary ?? '')
  const liveImageGenerations = computed(() => fallbackRun.value?.liveImageGenerations ?? {})
  const error = computed(() => fallbackRun.value?.error ?? '')

  function preventUnloadWhileBusy(event: BeforeUnloadEvent) {
    if (activeRunCount.value <= 0) return
    event.preventDefault()
    event.returnValue = ''
  }

  function syncUnloadListener(runningCount: number) {
    if (typeof window === 'undefined') return
    if (runningCount > 0 && !unloadBound) {
      window.addEventListener('beforeunload', preventUnloadWhileBusy)
      unloadBound = true
    } else if (runningCount <= 0 && unloadBound) {
      window.removeEventListener('beforeunload', preventUnloadWhileBusy)
      unloadBound = false
    }
  }

  watch(activeRunCount, syncUnloadListener, { flush: 'sync', immediate: true })

  function getSessionRun(id: string): NativeSessionRun | undefined {
    return id ? runs.value.get(id) : undefined
  }

  function isSessionBusy(id: string): boolean {
    return Boolean(id && runs.value.get(id)?.busy)
  }

  function runningProjectSessionId(projectId: string): string | undefined {
    if (!projectId) return undefined
    const account = auth.user?.id
    for (const run of runs.value.values()) {
      if (run.busy && run.projectId === projectId && (account === undefined || run.accountId === account)) {
        return run.sessionId
      }
    }
    return undefined
  }

  function markSessionRead(id: string) {
    if (!id || !unreadCompletedSessionIds.value.has(id)) return
    const next = new Set(unreadCompletedSessionIds.value)
    next.delete(id)
    unreadCompletedSessionIds.value = next
  }

  function setViewedSession(id: string) {
    viewedSessionId.value = id
    if (id) markSessionRead(id)
  }

  function pruneFinishedSlots() {
    const finished: Array<{ id: string; at: number }> = []
    for (const [id, run] of runs.value) {
      if (run.busy || id === lastActiveSessionId.value || id === viewedSessionId.value) continue
      finished.push({ id, at: controllers.get(id)?.finishedAt ?? 0 })
    }
    if (finished.length <= maxRetainedFinishedSlots) return
    finished.sort((a, b) => a.at - b.at)
    const next = new Map(runs.value)
    for (const victim of finished.slice(0, finished.length - maxRetainedFinishedSlots)) {
      next.delete(victim.id)
      controllers.delete(victim.id)
    }
    runs.value = next
  }

  function setPhase(run: NativeSessionRun, controller: RunController, next?: NativeRunPhase) {
    const now = performance.now()
    const prior = run.phase?.kind
    if (prior) controller.phaseElapsed.set(prior, (controller.phaseElapsed.get(prior) ?? 0) + now - controller.phaseStarted)
    if (next?.kind === 'reconnecting' && (prior !== 'reconnecting' ||
        (run.phase?.kind === 'reconnecting' && run.phase.attempt !== next.attempt))) controller.reconnects++
    controller.phaseStarted = now
    run.phase = next
  }

  function resetTextOutput(run: NativeSessionRun, controller: RunController) {
    if (controller.textFrame !== undefined) cancelAnimationFrame(controller.textFrame)
    controller.textFrame = undefined
    controller.pendingText = []
    run.textParts = []
  }

  function flushTextOutput(run: NativeSessionRun, controller: RunController) {
    if (controller.textFrame !== undefined) cancelAnimationFrame(controller.textFrame)
    controller.textFrame = undefined
    if (!controller.pendingText.length) return
    const parts = run.textParts.slice()
    for (const delta of controller.pendingText) {
      const text = delta.replace ? delta.text : (parts[delta.index]?.text ?? '') + delta.text
      parts[delta.index] = { text, placement: delta.placement }
    }
    controller.pendingText = []
    run.textParts = parts
  }

  function finishWorker(run: NativeSessionRun, controller: RunController, current: Worker, interrupted = false) {
    if (controller.worker !== current) return
    controller.extensionScope?.abort()
    if (controller.subscribeToRun) document.removeEventListener('visibilitychange', controller.subscribeToRun)
    controller.subscribeToRun = undefined
    window.clearTimeout(controller.replayTimeout)
    window.clearTimeout(controller.stopForceTimer)
    controller.stopForceTimer = undefined
    current.terminate()
    controller.worker = undefined
    controller.finishedAt = Date.now()
    run.approvals = []
    controller.confirmedMCP.clear()
    run.busy = false
    run.startedAt = undefined
    run.liveImageGenerations = {}
    setPhase(run, controller)
    if (controller.phaseElapsed.size && typeof performance.measure === 'function') {
      if (performance.getEntriesByName('hahacode-workbench-turn', 'measure').length >= 32) {
        performance.clearMeasures('hahacode-workbench-turn')
      }
      performance.measure('hahacode-workbench-turn', {
        start: controller.timingStarted,
        end: controller.phaseStarted,
        detail: {
          status: interrupted ? 'interrupted' : run.checkpoint?.status,
          phase_ms: Object.fromEntries([...controller.phaseElapsed].map(([kind, elapsed]) => [kind, Math.round(elapsed)])),
          reconnects: controller.reconnects,
        },
      })
    }
    resetTextOutput(run, controller)
    const unsaved = run.queuedSteering
    run.queuedSteering = undefined
    if (unsaved && !controller.queuedSteeringDurable && run.accountId === auth.user?.id) {
      const previous = recoverableSteering.value.get(run.sessionId)
      const text = previous ? previous + '\n\n' + unsaved.text : unsaved.text
      recoverableSteering.value = new Map(recoverableSteering.value).set(run.sessionId, text)
    }
    controller.queuedSteeringDurable = false
    if (interrupted) {
      run.error = '浏览器任务已停止，可以从最近的检查点继续。'
    }
    for (const resolve of controller.idleWaiters) resolve()
    controller.idleWaiters.clear()

    // 后台会话完成后若当前并不在该对话页，加入未读完成提示
    const shouldMarkUnread = !controller.suppressUnread &&
      run.accountId === auth.user?.id &&
      viewedSessionId.value !== '' &&
      viewedSessionId.value !== run.sessionId &&
      (!run.checkpoint || !['running'].includes(run.checkpoint.status))
    if (shouldMarkUnread) {
      const nextUnread = new Set(unreadCompletedSessionIds.value)
      nextUnread.add(run.sessionId)
      unreadCompletedSessionIds.value = nextUnread
    }
    completedRunCounter.value += 1
    pruneFinishedSlots()
  }

  watch(() => auth.user?.id, (userId, previousUserId) => {
    if (previousUserId !== undefined && previousUserId !== userId) closeNativeAccountOutbox(previousUserId)
    outbox = userId ? getNativeAccountOutbox(userId) : undefined
    void outbox?.flush()
    if (previousUserId !== undefined && userId !== previousUserId) {
      closeNativeMCPConnection(previousUserId)
      disconnectNativeDirectory(previousUserId)
      recoverableSteering.value = new Map()
      unreadCompletedSessionIds.value = new Set()
      void stopAllAndWait().then(() => {
        const next = new Map(runs.value)
        for (const [id, run] of next) {
          if (run.accountId !== userId) {
            next.delete(id)
            controllers.delete(id)
          }
        }
        runs.value = next
        if (lastActiveSessionId.value && !next.has(lastActiveSessionId.value)) {
          lastActiveSessionId.value = ''
        }
      })
    }
  }, { flush: 'sync', immediate: true })

  function askDirectoryApproval(
    run: NativeSessionRun,
    controller: RunController,
    approval: NativeDirectoryApproval,
    signal: AbortSignal,
  ): Promise<boolean> {
    signal.throwIfAborted()
    if (run.directoryApproval) throw new Error('已有一项本机文件修改正在等待确认。')
    return new Promise(resolve => {
      const settle = (allowed: boolean) => {
        signal.removeEventListener('abort', abort)
        controller.resolveDirectoryApproval = undefined
        run.directoryApproval = undefined
        resolve(allowed)
      }
      const abort = () => settle(false)
      controller.resolveDirectoryApproval = settle
      signal.addEventListener('abort', abort, { once: true })
      run.directoryApproval = approval
    })
  }

  function resolveSlotForSession(targetSessionId?: string): { run: NativeSessionRun; controller: RunController } | undefined {
    const id = targetSessionId || lastActiveSessionId.value
    if (!id) return undefined
    const run = runs.value.get(id)
    const controller = controllers.get(id)
    return run && controller ? { run, controller } : undefined
  }

  function start(input: NativeRunInput, project?: { id: string }) {
    if (auth.user?.id !== input.userId) throw new Error('登录账号已改变，请重新打开工作台。')
    if (isSessionBusy(input.sessionId)) throw new Error('当前对话正在运行，请等待完成或先停止。')
    if (project?.id) {
      const occupiedId = runningProjectSessionId(project.id)
      if (occupiedId) throw new Error('当前项目已有另一条对话正在运行，避免并发修改同一项目文件。')
    }
    if (atCapacity.value) {
      throw new Error(`当前标签页已有 ${maxNativeConcurrentRuns} 个对话并行运行，请等待其中一项完成后再启动。`)
    }
    assertWorkbenchAccountToken(input.userId)
    assertWorkbenchAccountToken(input.userId, input.sessionToken)
    const extensions = selectNativeExtensions(input.userId, input.sessionId, project?.id)
    if (extensions?.connector && !nativeMCPAuthorizationLive(input.userId, extensions.connector.grant.revision)) {
      delete extensions.connector
    }
    const directoryGrant = project ? undefined : currentNativeDirectory(input.userId, input.sessionId)

    let run = runs.value.get(input.sessionId)
    if (!run || run.accountId !== input.userId) {
      run = createRunSlot({ sessionId: input.sessionId, accountId: input.userId, projectId: project?.id })
      runs.value = new Map(runs.value).set(input.sessionId, run)
    } else {
      run.projectId = project?.id
    }
    markSessionRead(input.sessionId)

    const controller = controllers.get(input.sessionId) ?? createController()
    controllers.set(input.sessionId, controller)
    controller.suppressUnread = false
    controller.confirmedMCP.clear()
    controller.resolveDirectoryApproval = undefined
    controller.idleWaiters.clear()
    controller.queuedSteeringDurable = false
    controller.sequence = 0
    controller.pendingReplay = false
    controller.waitingToFinish = false
    controller.replayTimeout = undefined

    const current = markRaw(new Worker(new URL('../workbench-native/agent.worker.ts', import.meta.url), { type: 'module' }))
    controller.worker = current
    const scope = new AbortController()
    controller.extensionScope = scope

    const sendToSlot = (command: NativeWorkerCommand) => {
      if (controller.worker === current) current.postMessage(command)
    }

    const requestReplay = () => {
      if (controller.pendingReplay || controller.worker !== current) return
      controller.pendingReplay = true
      sendToSlot({ type: 'subscribe', conversationId: input.sessionId, after: controller.sequence })
      controller.replayTimeout = window.setTimeout(() => {
        controller.pendingReplay = false
        if (controller.waitingToFinish) finishWorker(run, controller, current, true)
      }, 1_000)
    }

    const finishWhenReady = () => {
      if (!controller.waitingToFinish || controller.pendingReplay) return
      finishWorker(run, controller, current)
      if (run.checkpoint && !['running', 'interrupted'].includes(run.checkpoint.status)) void outbox?.flush()
    }

    scope.signal.addEventListener('abort', () => window.clearTimeout(controller.replayTimeout), { once: true })
    const onVisibilityChange = () => { if (!document.hidden && run.checkpoint) requestReplay() }
    controller.subscribeToRun = onVisibilityChange
    document.addEventListener('visibilitychange', onVisibilityChange)

    let pendingExtensionPolicy: ReturnType<typeof getNativeExtensionPolicy> | undefined
    const refreshExtensionPolicy = () => pendingExtensionPolicy ??= getNativeExtensionPolicy(scope.signal).finally(() => {
      pendingExtensionPolicy = undefined
    })

    current.onmessage = ({ data }: MessageEvent<NativeWorkerEvent>) => {
      if (controller.worker !== current) return
      switch (data.type) {
        case 'run-events':
        case 'state': {
          const update = data.update
          if (update && update.conversationId !== input.sessionId) break
          if (update?.replay) {
            controller.pendingReplay = false
            window.clearTimeout(controller.replayTimeout)
          }
          if (update && update.sequence < controller.sequence) {
            if (data.type === 'run-events') requestReplay()
            else finishWhenReady()
            break
          }
          const events = update?.events.filter(event => event.sequence > controller.sequence) ?? []
          if (update && !update.reset && (events.some((event, index) => event.sequence !== controller.sequence + index + 1) ||
              controller.sequence + events.length !== update.sequence)) {
            requestReplay()
            break
          }
          for (const item of events) {
            if (item.kind === 'steering' && item.itemId === run.queuedSteering?.id) {
              if (item.state === 'applied') run.queuedSteering = undefined
              else if (item.state === 'queued') controller.queuedSteeringDurable = true
            }
            if (item.kind === 'approval' && (item.state === 'granted' || item.state === 'denied')) {
              run.approvals = run.approvals.filter(approval => approval.turnId !== item.turnId || approval.itemId !== item.itemId)
            }
          }
          if (update) controller.sequence = update.sequence
          if (data.type === 'run-events') {
            requestReplay()
            break
          }
          const sameRun = run.checkpoint?.runId === data.checkpoint.runId
          if (!update?.replay || update.reset || events.length || !sameRun) resetTextOutput(run, controller)
          run.checkpoint = data.checkpoint
          finishWhenReady()
          break
        }
        case 'phase':
          if (!data.turnId || !run.checkpoint || data.turnId === run.checkpoint.runId) setPhase(run, controller, data.phase)
          break
        case 'steering-queued':
          if (run.queuedSteering?.id === data.id) controller.queuedSteeringDurable = true
          break
        case 'steering-saved':
          if (run.queuedSteering?.id === data.id) run.queuedSteering = undefined
          break
        case 'steering-rejected': {
          const pending = run.queuedSteering
          if (pending?.id === data.id) {
            run.queuedSteering = undefined
            recoverableSteering.value = new Map(recoverableSteering.value).set(run.sessionId, pending.text)
          }
          break
        }
        case 'output': {
          if (data.turnId && run.checkpoint && data.turnId !== run.checkpoint.runId) break
          controller.pendingText.push(data)
          if (document.hidden || controller.pendingText.length >= 128) flushTextOutput(run, controller)
          else controller.textFrame ??= requestAnimationFrame(() => flushTextOutput(run, controller))
          break
        }
        case 'tool':
          run.liveTools = new Map(run.liveTools).set(data.activity.id, data.activity)
          break
        case 'image-progress':
          run.liveImageGenerations = { ...run.liveImageGenerations, [data.progress.callId]: data.progress }
          break
        case 'error':
          run.error = data.message
          break
        case 'extension-event':
          run.extensionEvents = [...run.extensionEvents.slice(-79), data.event]
          break
        case 'approval':
          if (run.checkpoint?.runId === data.approval.turnId) run.approvals = [...run.approvals, data.approval]
          break
        case 'approval-settled':
          run.approvals = run.approvals.filter(item => item.turnId !== data.turnId || item.itemId !== data.itemId)
          break
        case 'directory-request':
          void (async () => {
            const reply: Extract<NativeWorkerCommand, { type: 'directory-result' }> = { type: 'directory-result', id: data.id }
            try {
              if (directoryGrant?.id !== data.grantId || run.checkpoint?.runId !== data.turnId) throw new Error('本机目录授权已失效。')
              const assertAccount = () => {
                if (controller.worker !== current || auth.user?.id !== input.userId) throw new Error('登录账号已改变，请重新打开工作台。')
                assertWorkbenchAccountToken(input.userId)
              }
              reply.value = await runNativeDirectoryAction(input.userId, input.sessionId, data.grantId,
                `${data.turnId}:${data.itemId}`, data.action, {
                  signal: scope.signal,
                  assertAccount,
                  approve: (approval, signal) => askDirectoryApproval(run, controller, approval, signal),
                })
            } catch (cause) {
              reply.error = cause instanceof Error ? cause.message : '本机目录操作未完成。'
            } finally {
              sendToSlot(reply)
            }
          })()
          break
        case 'extension-request':
          void (async () => {
            const reply: Extract<NativeWorkerCommand, { type: 'extension-result' }> = { type: 'extension-result', id: data.id }
            try {
              const currentProjectId = async () => {
                if (!project) return undefined
                return withSharedNativeWorkspace(input.userId, async workspace => (await workspace.getSession(input.sessionId))?.projectId)
              }
              const currentPid = await currentProjectId()
              if (scope.signal.aborted || data.grant.userId !== auth.user?.id || data.grant.sessionId !== input.sessionId ||
                  currentPid !== project?.id || !isNativeExtensionGrantActive(data.grant, currentPid)) return
              assertWorkbenchAccountToken(input.userId)
              if (data.grant.kind !== 'project') {
                const policy = await refreshExtensionPolicy()
                scope.signal.throwIfAborted()
                assertWorkbenchAccountToken(input.userId)
                if (await currentProjectId() !== currentPid || !isNativeExtensionGrantActive(data.grant, currentPid) ||
                    !nativeGrantAllowed(policy, data.grant)) return
                if (data.grant.kind === 'connector' && (!nativeMCPConnectionAllowed(input.userId, policy) ||
                    !nativeMCPAuthorizationLive(input.userId, data.grant.revision))) return
              }
              reply.allowed = true
              if (data.uri !== undefined) {
                const resource = await readNativeExtensionResource(data.grant, data.uri, scope.signal, currentPid)
                assertWorkbenchAccountToken(input.userId)
                scope.signal.throwIfAborted()
                reply.resource = resource
              }
              if (data.call) {
                const { turnId, itemId, tool, endpoint, arguments: args } = data.call
                const key = JSON.stringify([turnId, itemId])
                const confirmed = controller.confirmedMCP.get(key)
                if (data.grant.kind !== 'connector' || turnId !== run.checkpoint?.runId ||
                    confirmed?.endpoint !== endpoint || confirmed.name !== tool.name || confirmed.arguments !== args) {
                  throw new Error('该外部工具调用未经本次确认。')
                }
                controller.confirmedMCP.delete(key)
                const assertAccount = () => {
                  scope.signal.throwIfAborted()
                  if (controller.worker !== current || auth.user?.id !== input.userId) throw new Error('连接器操作已结束。')
                  assertWorkbenchAccountToken(input.userId)
                }
                reply.result = await callNativeExtensionTool(data.grant, data.call, async () => {
                  const latest = await refreshExtensionPolicy()
                  assertAccount()
                  if (await currentProjectId() !== currentPid || !isNativeExtensionGrantActive(data.grant, currentPid) ||
                      !latest.allow_direct_mcp || !nativeMCPConnectionAllowed(input.userId, latest)) throw new Error('直连 MCP 工具已停用。')
                }, scope.signal, currentPid)
              }
            } catch (err) {
              reply.allowed = false
              if (data.call && !scope.signal.aborted) reply.error = err instanceof Error ? err.message : '连接器工具未能发出。'
            } finally {
              sendToSlot(reply)
            }
          })()
          break
        case 'html-test-request':
          void (async () => {
            const reply: Extract<NativeWorkerCommand, { type: 'html-test-result' }> = { type: 'html-test-result', id: data.id }
            const abort = combineNativeSignals([scope.signal, AbortSignal.timeout(14_500)])
            const assertScope = () => {
              abort.throwIfAborted()
              // 按各自会话槽位校对身份与 turnId，切换查看其他对话时不误打断后台网页交互测试
              if (controller.worker !== current || auth.user?.id !== input.userId || run.sessionId !== input.sessionId ||
                  run.checkpoint?.runId !== data.turnId) throw new Error('这次网页验收已不属于当前对话。')
              assertWorkbenchAccountToken(input.userId)
            }
            try {
              assertScope()
              const html = await withSharedNativeWorkspace(input.userId, async workspace => {
                const file = await workspace.readConversationFile(input.sessionId, data.versionId, abort)
                if (!isWorkbenchHTML(file.name) || !file.size || file.size > maxWorkbenchHTMLPreviewBytes) {
                  throw new Error('请选择当前对话中的有效 HTML 文件。')
                }
                return new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
              })
              const { testHtmlInteraction } = await import('@/components/workbench/chat/testHtmlInteraction')
              assertScope()
              reply.report = await testHtmlInteraction(html, data.steps, abort)
              assertScope()
            } catch (err) {
              delete reply.report
              reply.error = err instanceof Error ? err.message : '网页交互验收未完成。'
            } finally {
              if (controller.worker === current && !scope.signal.aborted) current.postMessage(reply)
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
            sendToSlot({ type: 'refresh-auth-result', requestId: data.requestId, userId: data.userId, token })
          })()
          break
        case 'idle':
          if (controller.pendingReplay) { controller.waitingToFinish = true; break }
          finishWorker(run, controller, current)
          if (run.checkpoint && !['running', 'interrupted'].includes(run.checkpoint.status)) void outbox?.flush()
          break
      }
    }

    current.onerror = event => {
      event.preventDefault()
      if (controller.worker !== current) return
      finishWorker(run, controller, current, true)
    }
    current.onmessageerror = () => {
      if (controller.worker !== current) return
      finishWorker(run, controller, current, true)
    }

    lastActiveSessionId.value = input.sessionId
    run.sessionId = input.sessionId
    run.accountId = input.userId
    run.projectId = project?.id
    run.startedAt = Date.now()
    run.busy = true
    run.approvals = []
    run.directoryApproval = undefined
    run.queuedSteering = undefined
    controller.timingStarted = performance.now()
    controller.phaseElapsed = new Map()
    controller.reconnects = 0
    setPhase(run, controller, { kind: 'waiting-for-model' })
    run.checkpoint = undefined
    resetTextOutput(run, controller)
    run.liveTools = new Map()
    run.liveImageGenerations = {}
    run.extensionEvents = []
    run.error = ''
    sendToSlot({
      type: 'run',
      input: {
        ...input,
        workspaceProjectId: project?.id ?? null,
        commandId: input.commandId ?? crypto.randomUUID(),
        extensions,
        directoryGrant,
        htmlInteraction: canRunIsolatedHTML() ? true : undefined,
      },
    })
  }

  function decideDirectoryApproval(id: string, allowed: boolean, targetSessionId?: string) {
    const candidates = targetSessionId
      ? [resolveSlotForSession(targetSessionId)].filter((v): v is { run: NativeSessionRun; controller: RunController } => Boolean(v))
      : [...runs.value.keys()].map(sid => resolveSlotForSession(sid)).filter((v): v is { run: NativeSessionRun; controller: RunController } => Boolean(v))
    for (const { run, controller } of candidates) {
      if (run.directoryApproval?.id === id) {
        controller.resolveDirectoryApproval?.(allowed)
        return
      }
    }
  }

  function stop(targetSessionId?: string) {
    const slot = resolveSlotForSession(targetSessionId)
    if (!slot) return
    const { run, controller } = slot
    controller.extensionScope?.abort()
    // 点击停止立即切到 stopping 阶段提供即时 UI 反馈，不等 Worker 往返
    if (run.busy && run.phase?.kind !== 'stopping') {
      setPhase(run, controller, { kind: 'stopping' })
    }
    const current = controller.worker
    current?.postMessage({ type: 'stop', expectedTurnId: run.checkpoint?.runId } satisfies NativeWorkerCommand)
    // 兜底硬杀：若 Worker 卡在慢工具、同步计算或网络回执中超过 2.5 秒仍未退出，直接强杀并立即解锁对话
    if (current && controller.stopForceTimer === undefined) {
      controller.stopForceTimer = window.setTimeout(() => {
        if (controller.worker !== current) return
        if (run.checkpoint) {
          run.checkpoint = {
            ...run.checkpoint,
            status: 'stopped',
            stopRequested: undefined,
            pending: undefined,
          }
        }
        finishWorker(run, controller, current, true)
      }, 2_500)
    }
  }

  function stopChild(expectedTurnId: string, childId: string, targetSessionId?: string) {
    const slot = resolveSlotForSession(targetSessionId)
    if (!slot) return
    const { run, controller } = slot
    if (!controller.worker || !run.busy || run.checkpoint?.runId !== expectedTurnId || run.phase?.kind === 'stopping' ||
      run.accountId !== auth.user?.id || ![...run.liveTools.values()].some(tool =>
        tool.state === 'running' && tool.childRuns?.some(child => child.id === childId && child.status === 'running'))) return
    controller.worker.postMessage({ type: 'stop-child', expectedTurnId, childId } satisfies NativeWorkerCommand)
  }

  function decideApproval(approval: NativeApproval, allowed: boolean, targetSessionId?: string) {
    const candidates = targetSessionId
      ? [resolveSlotForSession(targetSessionId)].filter((v): v is { run: NativeSessionRun; controller: RunController } => Boolean(v))
      : [...runs.value.keys()].map(sid => resolveSlotForSession(sid)).filter((v): v is { run: NativeSessionRun; controller: RunController } => Boolean(v))
    for (const { run, controller } of candidates) {
      const pending = run.approvals.find(item => item.turnId === approval.turnId && item.itemId === approval.itemId)
      if (!pending) continue
      if (pending.connector || pending.delegatedEdit) {
        if (pending.connector) {
          const key = JSON.stringify([pending.turnId, pending.itemId])
          if (allowed) controller.confirmedMCP.set(key, pending.connector)
          else controller.confirmedMCP.delete(key)
        }
        run.approvals = run.approvals.filter(item => item !== pending)
      }
      controller.worker?.postMessage({ type: 'approval-decision', turnId: approval.turnId, itemId: approval.itemId, allowed } satisfies NativeWorkerCommand)
      return
    }
  }

  function stopAndWait(sessionIdOrTimeout?: string | number, timeoutMs = 9_000): Promise<void> {
    const targetSessionId = typeof sessionIdOrTimeout === 'string' ? sessionIdOrTimeout : undefined
    const waitMs = typeof sessionIdOrTimeout === 'number' ? sessionIdOrTimeout : timeoutMs
    const slot = resolveSlotForSession(targetSessionId)
    if (!slot || !slot.run.busy) return Promise.resolve()
    const { run, controller } = slot
    const current = controller.worker
    if (!current) {
      run.busy = false
      run.startedAt = undefined
      setPhase(run, controller)
      return Promise.resolve()
    }
    stop(run.sessionId)
    return new Promise(resolve => {
      let settled = false
      const finish = () => {
        if (settled) return
        settled = true
        clearTimeout(timer)
        controller.idleWaiters.delete(finish)
        resolve()
      }
      const timer = setTimeout(() => {
        finishWorker(run, controller, current, true)
        finish()
      }, waitMs)
      controller.idleWaiters.add(finish)
    })
  }

  async function stopAllAndWait(timeoutMs = 9_000): Promise<void> {
    const runningIds: string[] = []
    for (const [id, run] of runs.value) {
      if (!run.busy) continue
      const controller = controllers.get(id)
      if (controller) controller.suppressUnread = true
      runningIds.push(id)
    }
    await Promise.all(runningIds.map(id => stopAndWait(id, timeoutMs)))
  }

  /** 仅停止非当前账号的残留运行任务，避免页面切出后再返回工作台误杀同账号后台任务。 */
  async function stopForeignAccountRuns(accountId?: number, timeoutMs = 9_000): Promise<void> {
    const foreignIds: string[] = []
    for (const [id, run] of runs.value) {
      if (!run.busy || run.accountId === accountId) continue
      const controller = controllers.get(id)
      if (controller) controller.suppressUnread = true
      foreignIds.push(id)
    }
    if (!foreignIds.length) return
    await Promise.all(foreignIds.map(id => stopAndWait(id, timeoutMs)))
  }

  function steer(text: string, targetSessionId?: string): boolean {
    const slot = resolveSlotForSession(targetSessionId)
    if (!slot) return false
    const { run, controller } = slot
    const expectedTurnId = run.checkpoint?.runId
    if (!controller.worker || !run.busy || !expectedTurnId || run.phase?.kind === 'stopping' || run.queuedSteering ||
      !text.trim() || text.length > 16_000 || run.accountId !== auth.user?.id) return false
    const id = crypto.randomUUID()
    controller.queuedSteeringDurable = false
    controller.worker.postMessage({ type: 'steer', id, text, expectedTurnId } satisfies NativeWorkerCommand)
    run.queuedSteering = { id, text }
    return true
  }

  function takeRecoverableSteering(id: string): string | undefined {
    const pending = new Map(recoverableSteering.value)
    const text = pending.get(id)
    if (pending.delete(id)) recoverableSteering.value = pending
    return text
  }

  return {
    maxConcurrentRuns: maxNativeConcurrentRuns,
    runs,
    runningSessionIds,
    waitingApprovalSessionIds,
    unreadCompletedSessionIds,
    activeRunCount,
    atCapacity,
    completedRunCounter,
    viewedSessionId,
    setViewedSession,
    markSessionRead,
    getSessionRun,
    isSessionBusy,
    runningProjectSessionId,
    sessionId,
    accountId,
    busy,
    startedAt,
    phase,
    approvals,
    decideApproval,
    directoryApproval,
    decideDirectoryApproval,
    extensionEvents,
    steeringPending,
    recoverableSteering,
    checkpoint,
    turns,
    output,
    commentary,
    liveImageGenerations,
    error,
    start,
    stop,
    stopChild,
    stopAndWait,
    stopAllAndWait,
    stopForeignAccountRuns,
    steer,
    takeRecoverableSteering,
  }
})
