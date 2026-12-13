import { defineAsyncComponent, nextTick, ref, watch, type Component, type Ref } from 'vue'

/**
 * 门控按需弹窗返回值
 */
export interface LazyModalHandle<T extends Component = Component> {
  /** 带名称标记的异步门控组件，供模板原标签调用且可被测试 stubs 按组件名精准拦截 */
  Modal: T
  /** 实际传给弹窗组件的 `:show`，在真实异步挂载完成后再由 false 翻为 true */
  visible: Ref<boolean>
}

/**
 * 门控按需加载重型弹窗（`defineAsyncComponent` + 首次打开门控 + `global.stubs` 完全兼容）。
 *
 * 工作机制：
 * 1. 页面挂载时，`AsyncComponentWrapper` 仅阻塞在内存中的 `gatePromise` 上，不发任何 chunk 请求。
 * 2. 一旦 `sourceShow` 首次变为 `true`，放行门控并发起 `loader()` 动态分包下载；
 *    下载完成后，内层弹窗以 `:show="false"` 真实挂载，再等待渲染刷新将 `visible` 翻为 `true`，
 *    完整保留原弹窗内部非 immediate `watch(() => props.show)` 的开窗生命周期。
 * 3. 在单元测试中若使用了 `global.stubs[name]`，`AsyncComponentWrapper` 不会被挂载，门控从未激活，
 *    `visible` 会同步跟随 `sourceShow`，零改动兼容所有现有单测 stub 与同步断言。
 */
export function useLazyModal<T extends Component = Component>(
  sourceShow: Ref<boolean>,
  loader: () => Promise<{ default: T }>,
  componentName?: string,
  stubProps?: string[]
): LazyModalHandle<T> {
  const visible = ref(false)

  // 区分是否处于真实异步封装环境：只有 AsyncComponentWrapper 真实 setup 时才为 true
  let gateActivated = false
  let chunkLoaded = false
  let loadingErrorHandled = false
  let openSeq = 0

  let releaseOpenGate: (() => void) | null = null
  let openGatePromise: Promise<void> = new Promise((resolve) => {
    releaseOpenGate = resolve
  })

  const notifyOpenGate = () => {
    if (releaseOpenGate) {
      const resolve = releaseOpenGate
      releaseOpenGate = null
      resolve()
    }
  }

  const resetOpenGate = () => {
    openGatePromise = new Promise((resolve) => {
      releaseOpenGate = resolve
    })
  }

  let chunkPromise: Promise<T> | null = null
  let activeLoadPromise: Promise<T> | null = null

  const loadWithGate = async (): Promise<T> => {
    gateActivated = true
    while (true) {
      if (!sourceShow.value) {
        await openGatePromise
      }
      if (!chunkPromise) {
        chunkPromise = loader().then((mod) =>
          mod && typeof mod === 'object' && 'default' in mod ? mod.default : (mod as unknown as T)
        )
      }
      try {
        const comp = await chunkPromise
        chunkLoaded = true
        return comp
      } catch (error) {
        chunkPromise = null
        loadingErrorHandled = true
        sourceShow.value = false
        loadingErrorHandled = false
        resetOpenGate()
        console.error('[useLazyModal] Failed to load modal component:', error)
      }
    }
  }

  const asyncModal = defineAsyncComponent(() => {
    activeLoadPromise = loadWithGate()
    return activeLoadPromise
  })
  if (componentName) {
    Object.assign(asyncModal, {
      name: componentName,
      __name: componentName,
      ...(stubProps?.length
        ? { props: Object.fromEntries(stubProps.map((key) => [key, { type: null }])) }
        : {}),
    })
  }

  watch(
    sourceShow,
    async (show) => {
      const seq = ++openSeq
      if (!show) {
        visible.value = false
        if (loadingErrorHandled) return
        return
      }

      // 测试 stub 场景或 chunk 已加载完毕：同步打开，不额外延迟 tick
      if (!gateActivated || chunkLoaded) {
        visible.value = true
        return
      }

      // 首次打开：唤醒门控开始拉取分包，期间保持 visible = false
      notifyOpenGate()
      try {
        const asyncLoader = (asyncModal as { __asyncLoader?: () => Promise<unknown> }).__asyncLoader
        if (asyncLoader) {
          await asyncLoader()
        } else if (activeLoadPromise) {
          await activeLoadPromise
        }
        if (seq !== openSeq || !sourceShow.value) return
        // 等待两个微任务/渲染周期，确保 loaded.value = true 已先以 :show="false" 挂载内层弹窗
        await nextTick()
        await nextTick()
        if (seq !== openSeq || !sourceShow.value) return
        visible.value = true
      } catch {
        // loadWithGate 内部已记录日志并回落 sourceShow
        if (seq === openSeq) {
          visible.value = false
        }
      }
    },
    { flush: 'sync' }
  )

  return {
    Modal: asyncModal as unknown as T,
    visible,
  }
}
