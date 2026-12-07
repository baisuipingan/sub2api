import { apiClient } from '../client'
import type { NativeConversationTurn, NativeSyncedConversation } from '@/workbench-native/workspace/conversationRecord'

export interface WorkbenchConversationEntry {
  id: string
  user_id: number
  user_email: string
  user_name: string
  title: string
  branch_from?: string
  updated_at: string
}

export interface WorkbenchConversationUsage {
  operation_id: string
  request_id: string
  kind: 'model' | 'search'
  status: string
  input_tokens: number
  output_tokens: number
  cache_read_tokens: number
  cache_write_tokens: number
  cost_usd?: number
  duration_ms?: number
}

export interface WorkbenchConversationDetail {
  entry: WorkbenchConversationEntry
  turns: NativeConversationTurn[]
  legacy_snapshot?: NativeSyncedConversation
  previous_before_revision?: number
  usage: Record<string, WorkbenchConversationUsage[]>
}

const base = '/admin/workbench/chat/conversations'

export async function listWorkbenchConversations(userId?: number, cursor?: string, signal?: AbortSignal) {
  const { data } = await apiClient.get<{ items: WorkbenchConversationEntry[]; next_cursor?: string }>(base, {
    signal, params: { user_id: userId, cursor, limit: 20 },
  })
  return data
}

export async function getWorkbenchConversation(entry: WorkbenchConversationEntry, before?: number, signal?: AbortSignal) {
  const { data } = await apiClient.get<WorkbenchConversationDetail>(`${base}/${encodeURIComponent(entry.id)}`, {
    signal, params: { user_id: entry.user_id, before_revision: before },
  })
  return data
}
