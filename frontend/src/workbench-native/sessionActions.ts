import { shallowRef } from 'vue'

export type WorkbenchSessionAction = 'rename' | 'branch' | 'directory' | 'export' | 'archive' | 'delete' | 'sync'

export const requestedSessionAction = shallowRef<{
  userId: number
  sessionId: string
  action: WorkbenchSessionAction
}>()
