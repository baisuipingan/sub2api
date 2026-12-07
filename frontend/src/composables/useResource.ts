import { ref, type Ref } from 'vue'

export interface PageResource<T> {
  data: Ref<T | null>
  pending: Ref<boolean>
  error: Ref<unknown>
  refresh: () => Promise<void>
}

/**
 * 页面数据。再次请求时保留上一份结果，调用方用 pending 表示等待，而不是把界面拆掉。
 */
export function useResource<T>(loader: () => Promise<T>): PageResource<T> {
  const data = ref<T | null>(null) as Ref<T | null>
  const pending = ref(false)
  const error = ref<unknown>(null)
  let requestSeq = 0

  async function refresh() {
    const current = ++requestSeq
    pending.value = true
    try {
      const next = await loader()
      if (current !== requestSeq) return
      data.value = next
      error.value = null
    } catch (cause) {
      if (current !== requestSeq) return
      error.value = cause
    } finally {
      if (current === requestSeq) pending.value = false
    }
  }

  return { data, pending, error, refresh }
}
