import { computed, onScopeDispose, ref, watch, type Ref } from 'vue'
import { workbenchChatApi, type AccountFile, type AccountFileQuota } from '@/api/workbenchChat'
import { chatError } from '@/utils/workbenchChatError'
import { standaloneAgent } from '@/standalone-agent/mode'

export function useWorkbenchAccountFiles(enabled: Ref<boolean>) {
  const files = ref<AccountFile[]>([])
  const quota = ref<AccountFileQuota>()
  const cursor = ref<string>()
  const loading = ref(false)
  const error = ref('')
  const query = ref('')
  const source = ref('')
  const kind = ref('')
  const filters = computed(() => ({
    q: query.value.trim() || undefined,
    source: source.value || undefined,
    file_kind: kind.value || undefined,
  }))
  let active: AbortController | undefined
  let timeout: ReturnType<typeof setTimeout> | undefined
  let appendOnRetry = false

  function stop() {
    clearTimeout(timeout)
    active?.abort()
    loading.value = false
  }

  async function load(append = false) {
    if (!enabled.value || (append && (!cursor.value || loading.value))) return
    stop()
    active = new AbortController()
    const { signal } = active
    appendOnRetry = append
    loading.value = true
    error.value = ''
    try {
      const start = append ? cursor.value : undefined
      const page = standaloneAgent
        ? await (await import('@/standalone-agent/library')).standaloneFiles(start, filters.value, signal)
        : await workbenchChatApi.resources(start, filters.value, signal)
      if (signal.aborted) return
      const unique = new Map((append ? files.value : []).map(file => [file.version_id, file]))
      for (const file of page.items) unique.set(file.version_id, file)
      files.value = [...unique.values()]
      cursor.value = page.next_cursor
      quota.value = page.quota
    } catch (failure) {
      if (!signal.aborted) error.value = chatError(failure)
    } finally {
      if (!signal.aborted) loading.value = false
    }
  }

  watch(filters, () => {
    if (!enabled.value) return
    stop()
    files.value = []
    cursor.value = undefined
    loading.value = true
    error.value = ''
    timeout = setTimeout(() => void load(), 250)
  }, { flush: 'sync' })
  watch(enabled, value => {
    stop()
    files.value = []
    cursor.value = undefined
    quota.value = undefined
    error.value = ''
    if (value) void load()
  }, { immediate: true })
  onScopeDispose(stop)

  return { files, quota, cursor, loading, error, query, source, kind, reload: () => load(),
    loadMore: () => load(true), retry: () => load(appendOnRetry) }
}
