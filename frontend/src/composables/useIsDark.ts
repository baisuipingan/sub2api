import { getCurrentScope, onScopeDispose, ref } from 'vue'

/** 从 DOM 根节点读取当前是否处于深色模式 */
function readDomIsDark(): boolean {
  return typeof document !== 'undefined' && document.documentElement.classList.contains('dark')
}

/** 全局共享的深色状态与单实例 Observer，避免每个图表/视图组件重复挂载 MutationObserver */
const sharedIsDark = ref<boolean>(readDomIsDark())
let sharedObserver: MutationObserver | null = null
let activeConsumers = 0

function syncDomIsDark(): void {
  sharedIsDark.value = readDomIsDark()
}

function attachDarkObserver(): void {
  if (typeof document === 'undefined' || sharedObserver || typeof MutationObserver === 'undefined') {
    return
  }
  sharedObserver = new MutationObserver(syncDomIsDark)
  sharedObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] })
}

function detachDarkObserver(): void {
  if (!sharedObserver) return
  sharedObserver.disconnect()
  sharedObserver = null
}

/**
 * 跟随 html.dark（全局共享单一 MutationObserver + 引用计数）。
 * 图表颜色不能用无依赖的 computed，否则切换主题后不会重绘。
 */
export function useIsDark() {
  syncDomIsDark()

  if (typeof document !== 'undefined' && getCurrentScope()) {
    activeConsumers += 1
    if (activeConsumers === 1) {
      attachDarkObserver()
    }

    onScopeDispose(() => {
      activeConsumers = Math.max(0, activeConsumers - 1)
      if (activeConsumers === 0) {
        detachDarkObserver()
      }
    })
  }

  return sharedIsDark
}
