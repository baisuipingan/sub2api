import { apiClient } from './client'
import type { ChatArtifact, ChatModels, ChatResource, ChatResourceAccess, ChatStatus } from '@/types/workbenchChat'
const base = '/workbench/chat'
const segment = (id: string) => encodeURIComponent(id)
export interface AccountFile extends ChatArtifact {
  sha256?: string
  in_library?: boolean
  conversation_count?: number
  origin_conversation_id?: string
  can_delete?: boolean
  parent_version_id?: string
}
export interface AccountFileQuota {
  used_bytes: number
  max_bytes: number
  used_files: number
  max_files: number
}
export interface AccountFileFilters { q?: string; source?: string; file_kind?: string }
export interface AccountFilePage { items: AccountFile[]; next_cursor?: string; quota?: AccountFileQuota }
export const workbenchChatApi = {
  async status() { return (await apiClient.get<ChatStatus>(`${base}/status`)).data },
  async models() { return (await apiClient.get<ChatModels>(`${base}/models`)).data },
  async deleteNativeOperationPayload(id: string) {
    await apiClient.delete(`/workbench/native-operation-payloads/${segment(id)}`)
  },
  async upload(file: File) { const body = new FormData(); body.append('file', file); return (await apiClient.post<ChatResource>(`${base}/resources`, body, { headers: { 'Content-Type': 'multipart/form-data' }, timeout: 120000 })).data },
  async resources(cursor?: string, filters?: AccountFileFilters, signal?: AbortSignal) {
    return (await apiClient.get<AccountFilePage>(`${base}/resources`, { params: { cursor, limit: 40, ...filters }, signal })).data
  },
  async resourceVersions(id: string, cursor?: string, signal?: AbortSignal) {
    return (await apiClient.get<AccountFilePage>(`${base}/resources/${segment(id)}/versions`, { params: { cursor, limit: 40 }, signal })).data
  },
  async setResourceInLibrary(versionId: string, inLibrary: boolean) {
    return (await apiClient.patch<AccountFile>(`${base}/resources/${segment(versionId)}/library`, { in_library: inLibrary })).data
  },
  async deleteResource(id: string, expectedVersionId?: string) {
    const params = expectedVersionId ? { force: true, expected_version_id: expectedVersionId } : undefined
    await apiClient.delete(`${base}/resources/${segment(id)}`, { params })
  },
  async access(versionId: string, signal?: AbortSignal) { return (await apiClient.get<ChatResourceAccess>(`${base}/resources/${segment(versionId)}/access`, { signal })).data },
}
