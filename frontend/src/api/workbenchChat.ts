import { apiClient } from './client'
import type { ChatArtifact, ChatModels, ChatPrintPreview, ChatResource, ChatResourceAccess, ChatStatus } from '@/types/workbenchChat'
const base = '/workbench/chat'
const segment = (id: string) => encodeURIComponent(id)
export const workbenchChatApi = {
  async status() { return (await apiClient.get<ChatStatus>(`${base}/status`)).data },
  async models() { return (await apiClient.get<ChatModels>(`${base}/models`)).data },
  async deleteNativeOperationPayload(id: string) {
    await apiClient.delete(`/workbench/native-operation-payloads/${segment(id)}`)
  },
  async upload(file: File) { const body = new FormData(); body.append('file', file); return (await apiClient.post<ChatResource>(`${base}/resources`, body, { headers: { 'Content-Type': 'multipart/form-data' }, timeout: 120000 })).data },
  async resources(cursor?: string) { return (await apiClient.get<{ items: ChatArtifact[]; next_cursor?: string }>(`${base}/resources`, { params: { cursor, limit: 40 } })).data },
  async deleteResource(id: string) { await apiClient.delete(`${base}/resources/${segment(id)}`) },
  async access(versionId: string, signal?: AbortSignal) { return (await apiClient.get<ChatResourceAccess>(`${base}/resources/${segment(versionId)}/access`, { signal })).data },
  async printPreview(versionId: string, signal: AbortSignal, retry = false) {
    return (await apiClient.post<ChatPrintPreview>(`${base}/resources/${segment(versionId)}/print-preview`, undefined, { signal, params: retry ? { retry: 1 } : undefined })).data
  },
}
