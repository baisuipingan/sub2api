import { reactive, readonly } from 'vue'

export interface ConfirmOptions {
  title?: string
  message: string
  confirmText?: string
  cancelText?: string
  danger?: boolean
}

interface InternalConfirmState {
  open: boolean
  title: string
  message: string
  confirmText: string
  cancelText: string
  danger: boolean
}

const state = reactive<InternalConfirmState>({
  open: false,
  title: '',
  message: '',
  confirmText: '',
  cancelText: '',
  danger: false,
})

let pendingResolver: ((confirmed: boolean) => void) | null = null

/** 全局确认弹窗只读响应式状态，供 GlobalConfirmDialog 订阅展示 */
export const confirmState = readonly(state)

/**
 * 结束当前等待中的确认弹窗并返回决策结果。
 */
export function resolveConfirm(confirmed: boolean): void {
  const resolver = pendingResolver
  pendingResolver = null
  state.open = false
  resolver?.(confirmed)
}

/**
 * 命令式二次确认 Composable，替代阻塞线程且无法统一样式的原生 window.confirm。
 */
export function useConfirm() {
  function confirm(options: string | ConfirmOptions): Promise<boolean> {
    // 若上一次弹窗尚未结束就发起新确认，先安全释放前序 Promise，避免悬挂
    if (pendingResolver) {
      const stale = pendingResolver
      pendingResolver = null
      stale(false)
    }

    const normalized: ConfirmOptions =
      typeof options === 'string' ? { message: options } : options

    state.title = normalized.title || ''
    state.message = normalized.message
    state.confirmText = normalized.confirmText || ''
    state.cancelText = normalized.cancelText || ''
    state.danger = Boolean(normalized.danger)
    state.open = true

    return new Promise<boolean>((resolve) => {
      pendingResolver = resolve
    })
  }

  return { confirm }
}
