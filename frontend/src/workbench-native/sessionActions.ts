/**
 * 工作台会话快捷操作类型（统一由 useWorkbenchStore 调度，不再使用模块级全局事件总线）。
 */
export type WorkbenchSessionAction =
  | 'rename'
  | 'branch'
  | 'directory'
  | 'export'
  | 'archive'
  | 'delete'
  | 'sync'
