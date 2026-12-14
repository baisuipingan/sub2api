import { ref, reactive, onUnmounted, toRaw } from 'vue'
import type { BasePaginationResponse, FetchOptions } from '@/types'
import { getPersistedPageSize, setPersistedPageSize } from './usePersistedPageSize'

interface PaginationState {
  page: number
  page_size: number
  total: number
  pages: number
}

interface TableLoaderOptions<T, P> {
  fetchFn: (page: number, pageSize: number, params: P, options?: FetchOptions) => Promise<BasePaginationResponse<T>>
  initialParams?: P
  pageSize?: number
  debounceMs?: number
}

interface LoadOptions {
  /** 是否静默刷新（不触发 loading 骨架屏，保留当前列表数据） */
  silent?: boolean
}

/**
 * 通用表格数据加载 Composable
 * 统一处理分页、筛选、搜索防抖、请求序号防竞态和请求取消
 */
export function useTableLoader<T, P extends Record<string, any>>(options: TableLoaderOptions<T, P>) {
  const { fetchFn, initialParams, pageSize, debounceMs = 300 } = options

  const items = ref<T[]>([])
  const loading = ref(false)
  const params = reactive<P>({ ...(initialParams || {}) } as P)
  const pagination = reactive<PaginationState>({
    page: 1,
    page_size: pageSize ?? getPersistedPageSize(),
    total: 0,
    pages: 0
  })

  let abortController: AbortController | null = null
  // 请求序号防竞态：仅允许最新一次请求回写列表和分页状态
  let requestSeq = 0
  let debounceTimer: ReturnType<typeof setTimeout> | null = null

  const clearDebounceTimer = () => {
    if (debounceTimer) {
      clearTimeout(debounceTimer)
      debounceTimer = null
    }
  }

  const isAbortError = (error: any) => {
    return error?.name === 'AbortError' || error?.code === 'ERR_CANCELED' || error?.name === 'CanceledError'
  }

  const load = async (loadOptions?: LoadOptions) => {
    clearDebounceTimer()
    if (abortController) {
      abortController.abort()
    }
    const currentController = new AbortController()
    abortController = currentController
    const seq = ++requestSeq
    if (!loadOptions?.silent) {
      loading.value = true
    }

    try {
      const response = await fetchFn(
        pagination.page,
        pagination.page_size,
        toRaw(params) as P,
        { signal: currentController.signal }
      )

      if (seq !== requestSeq || currentController.signal.aborted) {
        return
      }
      items.value = response.items || []
      pagination.total = response.total || 0
      pagination.pages = response.pages || 0
    } catch (error) {
      if (seq !== requestSeq || currentController.signal.aborted) {
        return
      }
      if (!isAbortError(error)) {
        console.error('Table load error:', error)
        throw error
      }
    } finally {
      if (seq === requestSeq && abortController === currentController) {
        loading.value = false
      }
    }
  }

  const reload = () => {
    clearDebounceTimer()
    pagination.page = 1
    return load()
  }

  const refreshSilently = () => {
    return load({ silent: true })
  }

  const debouncedReload = () => {
    clearDebounceTimer()
    return new Promise<void>((resolve, reject) => {
      debounceTimer = setTimeout(() => {
        debounceTimer = null
        reload().then(resolve).catch(reject)
      }, debounceMs)
    })
  }

  const handlePageChange = (page: number) => {
    // 确保页码在有效范围内
    const validPage = Math.max(1, Math.min(page, pagination.pages || 1))
    pagination.page = validPage
    load()
  }

  const handlePageSizeChange = (size: number) => {
    pagination.page_size = size
    pagination.page = 1
    setPersistedPageSize(size)
    load()
  }

  onUnmounted(() => {
    clearDebounceTimer()
    abortController?.abort()
  })

  return {
    items,
    loading,
    params,
    pagination,
    load,
    reload,
    refreshSilently,
    debouncedReload,
    handlePageChange,
    handlePageSizeChange
  }
}

export const useAdminTable = useTableLoader
