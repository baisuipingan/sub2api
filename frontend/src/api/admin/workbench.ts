import { apiClient } from '../client'
import type { ChatArtifact, ChatHistory, ChatMessage, ChatResourceAccess, ChatRun, ChatRunStatus, ChatToolDetail, ChatToolSummary } from '@/types/workbenchChat'

export type WorkbenchDays = 7 | 30 | 90

export interface WorkbenchModelConfig {
  id: string
  display_name?: string
  default_reasoning?: string
  default_max_output_tokens?: number
  profile_id?: string
  profile_overrides?: WorkbenchModelProfileOverrides
}

export interface WorkbenchModelProfileOverrides {
  context_window?: number
  max_input_tokens?: number
  max_output_tokens?: number
  supports_tools?: false
  supports_vision?: false
  reasoning_efforts?: string[]
}

export interface WorkbenchModelProfile {
  id: string
  display_name: string
  source: string
  source_url: string
  reviewed_at: string
  revision: string
  aliases: string[] | null
  official_context_window: number | null
  max_input_tokens: number | null
  official_max_output_tokens: number | null
  official_reasoning_levels: string[] | null
  notes: string[] | null
  reasoning_efforts_by_protocol: Record<string, string[]>
  model: {
    output_limit_kind?: 'fixed' | 'not_published' | 'unlimited'
    default_max_output_tokens?: number
    supports_tool_call: boolean | null
    supports_streaming: boolean | null
    input: { image: boolean | null } | null
  }
}

export interface WorkbenchModelProfileCatalog {
  profiles: WorkbenchModelProfile[]
  deployment_max_output_tokens: number
  deployment_max_output_tokens_min: number
  deployment_max_output_tokens_max: number
  catalog?: {
    source: 'builtin' | 'imported'
    revision: string
    imported_at?: string
    profile_count: number
    imported_profile_count: number
    invalid_import?: boolean
  }
}

interface WorkbenchModelProfileDocument {
  schema_version: 1
  revision: string
  profiles: object[]
}

export interface WorkbenchConfig {
  chat_enabled: boolean
  browser_native_enabled?: boolean
  files_enabled: boolean
  office_enabled: boolean
  search_enabled: boolean
  agent_group_id: number
  default_model_id: string
  output_limit_mode: 'provider' | 'custom'
  max_output_tokens: number
  browser_max_model_calls?: number
  browser_max_tool_calls?: number
  models: WorkbenchModelConfig[]
}

export async function getWorkbenchConfig() {
  return (await apiClient.get<WorkbenchConfig>('/admin/workbench/config')).data
}

export async function updateWorkbenchConfig(config: WorkbenchConfig) {
  return (await apiClient.put<WorkbenchConfig>('/admin/workbench/config', config)).data
}

export async function getWorkbenchModelProfiles() {
  return (await apiClient.get<WorkbenchModelProfileCatalog>('/admin/workbench/model-profiles')).data
}

const workbenchProfileCatalogPath = '/admin/workbench/model-profiles/catalog'

export async function exportWorkbenchProfileCatalog() {
  return (await apiClient.get<WorkbenchModelProfileDocument>(workbenchProfileCatalogPath)).data
}

export async function importWorkbenchProfileCatalog(document: string) {
  return (await apiClient.put<WorkbenchModelProfileCatalog>(workbenchProfileCatalogPath, document, {
    headers: { 'Content-Type': 'application/json' },
  })).data
}

export async function resetWorkbenchProfileCatalog() {
  return (await apiClient.delete<WorkbenchModelProfileCatalog>(workbenchProfileCatalogPath)).data
}

export interface WorkbenchModelOption {
  id: string
  protocol?: string
  profile_id?: string
  profile_match?: 'public' | 'upstream'
  reasoning_efforts: string[]
  context_window?: number
  max_input_tokens?: number
  max_output_tokens?: number
  default_max_output_tokens?: number
  supports_tools: boolean
  supports_vision: boolean
}

export async function getWorkbenchModelOptions(groupId: number, signal?: AbortSignal): Promise<WorkbenchModelOption[]> {
  const { data } = await apiClient.get<{ models: WorkbenchModelOption[] }>('/admin/workbench/models', {
    params: { group_id: groupId },
    signal,
  })
  return data.models
}

export type WorkbenchSearchProvider = '' | 'brave' | 'tavily' | 'exa' | 'deepseek'
export interface WorkbenchSearchConfig {
  enabled: boolean
  provider: WorkbenchSearchProvider
  price_usd: number
  api_key_configured: boolean
  ready: boolean
}
export type WorkbenchSearchDraft = Omit<WorkbenchSearchConfig, 'api_key_configured' | 'ready'> & { api_key?: string }
export interface WorkbenchSearchTestResult {
  results: { url: string; title: string; snippet: string }[]
}

export async function getWorkbenchSearchConfig() {
  return (await apiClient.get<WorkbenchSearchConfig>('/admin/hahacode/search/settings')).data
}

export async function updateWorkbenchSearchConfig(config: WorkbenchSearchDraft) {
  return (await apiClient.put<WorkbenchSearchConfig>('/admin/hahacode/search/settings', config)).data
}

export async function testWorkbenchSearch(query: string) {
  return (await apiClient.post<WorkbenchSearchTestResult>('/admin/hahacode/search/test', { query })).data
}

export interface OfficeStorageConfig {
  source: 'backup' | 'custom'
  bucket: string
  endpoint: string
  region: string
  access_key_id: string
  secret_access_key?: string
  force_path_style: boolean
  ticket_attachments_enabled: boolean
}
export interface OfficeStorageConfigResponse {
  config: OfficeStorageConfig
  configured: boolean
  effective_bucket?: string
  secret_configured: boolean
  target_in_use: boolean
}

export async function getOfficeStorageConfig() {
  return (await apiClient.get<OfficeStorageConfigResponse>('/admin/workbench/office-storage')).data
}
export async function updateOfficeStorageConfig(config: OfficeStorageConfig) {
  return (await apiClient.put<OfficeStorageConfigResponse>('/admin/workbench/office-storage', config)).data
}
export async function testOfficeStorageConnection(config: OfficeStorageConfig) {
  return (await apiClient.post<{ ok: boolean; message?: string }>('/admin/workbench/office-storage/test', config)).data
}

export const OFFICE_RUN_STATUSES: ChatRunStatus[] = ['queued', 'running', 'waiting_user', 'recovering', 'needs_confirmation', 'completed', 'partially_completed', 'failed', 'cancelled']
export interface WorkbenchChatOverview {
  since: string; until: string
  total_runs: number; completed: number; partially_completed: number; failed: number; cancelled: number
  model_calls: number; input_tokens: number; output_tokens: number; model_cost_usd: number
  search_calls: number; search_cost_usd: number; total_cost_usd: number
  used_bytes: number; resource_count: number
  office_tools: 'ready' | 'unavailable' | 'unconfigured' | 'disabled'
  office_nodes?: { total: number; online: number; draining: number; running: number; queued: number; slots: number }
}
export interface WorkbenchChatRun extends ChatRun {
  user_id: number; user_email: string; user_name: string
  input_tokens: number; output_tokens: number; cost_usd: number
  started_at?: string; group_id: number
}
export interface WorkbenchChatRunQuery {
  page?: number; page_size?: number; user_id?: number; execution?: 'browser' | 'historical'; status?: ChatRunStatus; model?: string; days?: WorkbenchDays
}
export interface WorkbenchAdminPage<T> { items: T[]; total: number; page: number; page_size: number; pages: number }
export interface WorkbenchChatOperation {
  id: string; run_id: string; kind: string; state: string; request_id: string
  created_at: string; dispatched_at?: string; completed_at?: string
  tool?: ChatToolSummary
  usage?: { settled: boolean; input_tokens: number; output_tokens: number; cache_read_tokens: number; actual_cost: number; duration_ms?: number }
  upstreams?: { account_id: number; account_name?: string; upstream_model?: string; status_code?: number; recorded_at: string; outcome: 'usage' | 'failed' }[]
}
export interface WorkbenchChatRunDetail {
  run: ChatRun & { user_id: number; group_id: number }; user_email: string; user_name: string; operations: WorkbenchChatOperation[]
}
export interface WorkbenchAdminResource extends ChatArtifact {
  user_id: number
  user_email: string
  user_name: string
  source: 'upload' | 'generated'
  parent_version_id?: string
}
export async function getWorkbenchChatOverview(days: WorkbenchDays, signal?: AbortSignal): Promise<WorkbenchChatOverview> {
  const { data } = await apiClient.get<WorkbenchChatOverview>('/admin/workbench/chat/overview', { params: { days }, signal }); return data
}
export async function listWorkbenchChatRuns(params: WorkbenchChatRunQuery, signal?: AbortSignal): Promise<WorkbenchAdminPage<WorkbenchChatRun>> {
  const { data } = await apiClient.get<WorkbenchAdminPage<WorkbenchChatRun>>('/admin/workbench/chat/runs', { params, signal }); return data
}
export async function getWorkbenchChatRun(id: string, signal?: AbortSignal): Promise<WorkbenchChatRunDetail> {
  const { data } = await apiClient.get<WorkbenchChatRunDetail>(`/admin/workbench/chat/runs/${encodeURIComponent(id)}`, { signal }); return data
}
export interface WorkbenchConversationPage extends ChatHistory {
  conversation_title: string
  selected_user_message?: ChatMessage
}
export async function getWorkbenchConversationPage(id: string, before?: number, signal?: AbortSignal): Promise<WorkbenchConversationPage> {
  const { data } = await apiClient.get<WorkbenchConversationPage>(`/admin/workbench/chat/runs/${encodeURIComponent(id)}/messages`, { params: { before_seq: before }, signal })
  return data
}
export async function getWorkbenchChatToolDetail(id: string, operation: string, signal: AbortSignal): Promise<ChatToolDetail> {
  const { data } = await apiClient.get<ChatToolDetail>(`/admin/workbench/chat/runs/${encodeURIComponent(id)}/tools/${encodeURIComponent(operation)}`, { signal })
  return data
}
export async function listWorkbenchChatResources(params: { page?: number; page_size?: number; user_id?: number }, signal?: AbortSignal): Promise<WorkbenchAdminPage<WorkbenchAdminResource>> {
  const { data } = await apiClient.get<WorkbenchAdminPage<WorkbenchAdminResource>>('/admin/workbench/chat/resources', { params, signal }); return data
}
export async function getWorkbenchChatResourceAccess(versionId: string, variant: 'preview' | 'original', signal?: AbortSignal): Promise<ChatResourceAccess> {
  const { data } = await apiClient.post<ChatResourceAccess>(`/admin/workbench/chat/resources/${encodeURIComponent(versionId)}/access`, undefined, { params: { variant }, signal })
  return data
}
