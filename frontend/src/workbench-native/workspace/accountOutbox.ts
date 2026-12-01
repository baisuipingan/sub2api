import { createNativeConversationSync } from './conversationSync'
import { createNativeDeliveries } from './deliveries'
import { openNativeWorkspace, type NativeWorkspace } from './index'
import { assertWorkbenchAccountToken, isRetryableWorkbenchRequest } from './cloud'

const runningOutboxes = new Map<string, ReturnType<typeof createNativeAccountOutbox>>()

export function getNativeAccountOutbox(userId: string | number) {
  const key = String(userId)
  const current = runningOutboxes.get(key)
  if (current) return current
  const outbox = createNativeAccountOutbox(userId)
  runningOutboxes.set(key, outbox)
  return outbox
}

export function closeNativeAccountOutbox(userId: string | number) {
  const key = String(userId)
  runningOutboxes.get(key)?.close()
  runningOutboxes.delete(key)
}

/** Runs for the lifetime of the signed-in account, including away from the chat route. */
export function createNativeAccountOutbox(userId: string | number) {
  const lifetime = new AbortController()
  const { signal } = lifetime
  let workspace: NativeWorkspace | undefined
  let sync: ReturnType<typeof createNativeConversationSync> | undefined
  let deliveries: ReturnType<typeof createNativeDeliveries> | undefined
  let inFlight: Promise<void> | undefined
  let queued = false
  let unobserve: (() => void) | undefined
  let retryTimer: ReturnType<typeof setTimeout> | undefined
  let retryDelay = 1000

  const schedule = () => { void flush().catch(() => {}) }
  const foreground = () => { if (document.visibilityState === 'visible') schedule() }

  async function run() {
    try {
      if (!workspace) {
        const opened = await openNativeWorkspace(userId)
        if (signal.aborted) { opened.close(); return }
        try {
          assertWorkbenchAccountToken(userId)
        } catch {
          opened.close()
          return
        }
        workspace = opened
        sync = createNativeConversationSync(userId, opened)
        deliveries = createNativeDeliveries(userId, opened)
        unobserve = opened.observe(event => {
          if (event.type === 'conversation-outbox' || event.type === 'conversation-sync') schedule()
        })
      }
      const started = performance.now()
      let synchronized: number | undefined
      let completed = false
      try {
        await sync?.flush()
        synchronized = performance.now()
        await deliveries?.flush({ signal, retry: true, retryFailed: false })
        completed = true
      } finally {
        if (typeof performance.measure === 'function') {
          const name = 'hahacode-workbench-sync'
          if (performance.getEntriesByName(name, 'measure').length >= 32) performance.clearMeasures(name)
          const end = performance.now()
          performance.measure(name, { start: started, end, detail: {
            conversation_ms: Math.round((synchronized ?? end) - started),
            files_ms: synchronized === undefined ? null : Math.round(end - synchronized), completed,
          } })
        }
      }
      retryDelay = 1000
    } catch (error) {
      if (!signal.aborted && isRetryableWorkbenchRequest(error) && !retryTimer) {
        retryTimer = setTimeout(() => { retryTimer = undefined; schedule() }, retryDelay)
        retryDelay = Math.min(30_000, retryDelay * 2)
      }
    }
  }

  function flush(): Promise<void> {
    if (signal.aborted || navigator.onLine === false) return Promise.resolve()
    if (inFlight) {
      queued = true
      return inFlight
    }
    if (retryTimer) {
      clearTimeout(retryTimer)
      retryTimer = undefined
    }
    inFlight = run().finally(() => {
      inFlight = undefined
      if (queued) {
        queued = false
        schedule()
      }
    })
    return inFlight
  }

  window.addEventListener('online', schedule)
  document.addEventListener('visibilitychange', foreground)
  return {
    flush,
    close() {
      lifetime.abort()
      if (retryTimer) clearTimeout(retryTimer)
      window.removeEventListener('online', schedule)
      document.removeEventListener('visibilitychange', foreground)
      unobserve?.()
      sync?.close()
      workspace?.close()
    },
  }
}
