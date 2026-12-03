import { onBeforeUnmount, ref, watch, type Ref } from 'vue'
import { standaloneAgent } from '@/standalone-agent/mode'
import { openNativeWorkspace, type NativeSession } from '@/workbench-native/workspace'
import { createNativeConversationSync } from '@/workbench-native/workspace/conversationSync'

export function useWorkbenchConversationHistory(account: Ref<number | undefined>, enabled: Ref<boolean>) {
  const sessions = ref<NativeSession[]>([])
  const more = ref(false)
  const loading = ref(false)
  let loadMore: (() => Promise<void>) | undefined
  const stop = watch([account, enabled], ([userId, allowed], _previous, onCleanup) => {
    sessions.value = []
    more.value = false
    loading.value = false
    loadMore = undefined
    const owner = userId
    if (!owner || !allowed) return

    const controller = new AbortController()
    const { signal } = controller
    let close: (() => void) | undefined
    onCleanup(() => { controller.abort(); close?.() })

    async function open(userId: number) {
      const workspace = await openNativeWorkspace(userId)
      if (signal.aborted) { workspace.close(); return }
      let sync: ReturnType<typeof createNativeConversationSync> | undefined
      try {
        if (!standaloneAgent) sync = createNativeConversationSync(userId, workspace)
      } catch (error) { workspace.close(); throw error }
      let revision = 0
      const refresh = async () => {
        const generation = ++revision
        const local = await workspace.listSessions()
        if (!signal.aborted && generation === revision) sessions.value = local
      }
      const list = async (append = false) => {
        if (!sync || loading.value || signal.aborted) return
        loading.value = true
        try {
          const result = await sync.list(append)
          if (!signal.aborted) {
            more.value = result.more
            await refresh()
          }
        } catch {
          // The local conversation list remains available while offline.
        } finally {
          if (!signal.aborted) loading.value = false
        }
      }
      const onVisible = () => { if (document.visibilityState === 'visible') void list() }
      const onOnline = () => { void list() }
      const unsubscribe = workspace.observe(() => { void refresh().catch(() => {}) })
      document.addEventListener('visibilitychange', onVisible)
      window.addEventListener('online', onOnline)
      close = () => {
        unsubscribe()
        document.removeEventListener('visibilitychange', onVisible)
        window.removeEventListener('online', onOnline)
        sync?.close()
        workspace.close()
      }
      loadMore = () => list(true)
      await refresh()
      await list()
    }

    void open(owner).catch(() => {})
  }, { immediate: true })
  onBeforeUnmount(stop)
  return { sessions, more, loading, loadMore: () => loadMore?.() }
}
