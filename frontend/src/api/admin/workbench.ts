import type { NativeExtensionPolicy } from '@/workbench-native/extensions/policy'
import { apiClient } from '../client'
import type { ChatArtifact, ChatResourceAccess, WorkbenchImageModel } from '@/types/workbenchChat'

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

export interface WorkbenchImageProfileOverrides {
  supports_edit?: boolean
  max_reference_images?: number
  supports_transparent?: boolean
  supports_streaming_partial?: boolean
  supports_complexity?: boolean
  supports_gif?: boolean
  sizes?: string[]
  qualities?: string[]
  complexities?: string[]
  output_formats?: string[]
}

export interface WorkbenchImageModelConfig {
  id: string
  display_name?: string
  profile_id?: string
  default_quality?: string
  default_size?: string
  profile_overrides?: WorkbenchImageProfileOverrides
}

export interface WorkbenchImageModelProfile {
  id: string
  display_name: string
  aliases?: string[]
  protocol: string
  supports_edit: boolean
  max_reference_images: number
  supports_transparent: boolean
  supports_streaming_partial: boolean
  max_partial_images: number
  supports_input_fidelity: boolean
  supports_complexity: boolean
  supports_gif: boolean
  sizes: string[]
  qualities: string[]
  complexities?: string[]
  output_formats: string[]
  default_size: string
  default_quality: string
  default_output_format: string
}

export interface WorkbenchAdminImageModel extends WorkbenchImageModel {
  profile_id?: string
  profile_match?: 'exact' | 'manual' | 'family' | 'fallback'
}

export interface WorkbenchAdminImageModelOptions {
  group_allows_image_generation: boolean
  models: WorkbenchAdminImageModel[]
  profiles: WorkbenchImageModelProfile[]
}

export interface WorkbenchConfig {
  chat_enabled: boolean
  browser_native_enabled?: boolean
  files_enabled: boolean
  office_enabled: boolean
  search_enabled: boolean
  image_enabled?: boolean
  agent_group_id: number
  default_model_id: string
  output_limit_mode: 'provider' | 'custom'
  max_output_tokens: number
  browser_run_limit_mode?: 'unlimited' | 'capped'
  browser_max_model_calls?: number
  browser_max_tool_calls?: number
  models: WorkbenchModelConfig[]
  default_image_model_id?: string
  image_models?: WorkbenchImageModelConfig[]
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

export async function getAdminWorkbenchImageModels(groupId: number, signal?: AbortSignal): Promise<WorkbenchAdminImageModelOptions> {
  const { data } = await apiClient.get<WorkbenchAdminImageModelOptions>('/admin/workbench/image-models', {
    params: { group_id: groupId },
    signal,
  })
  return data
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

export interface WorkbenchStorageUsage {
  used_bytes: number
  resource_count: number
}
export interface WorkbenchDailyTrendPoint {
  date: string
  conversations: number
  model_calls: number
  failed_calls: number
  search_calls: number
  tokens: number
  cost_usd: number
}
export interface WorkbenchModelStat {
  model: string
  requests: number
  tokens: number
  cost_usd: number
  share: number
}
export interface WorkbenchAdminStats {
  days: number
  since: string
  until: string
  active_users: number
  total_conversations: number
  period_conversations: number
  model_calls: number
  model_succeeded: number
  model_failed: number
  search_calls: number
  search_failed: number
  input_tokens: number
  output_tokens: number
  cache_tokens: number
  total_tokens: number
  total_cost_usd: number
  search_cost_usd: number
  resource_count: number
  used_bytes: number
  daily_trend: WorkbenchDailyTrendPoint[]
  top_models: WorkbenchModelStat[]
}
export interface WorkbenchAdminPage<T> { items: T[]; total: number; page: number; page_size: number; pages: number }
export interface WorkbenchAdminResource extends ChatArtifact {
  user_id: number
  user_email: string
  user_name: string
  source: 'upload' | 'generated'
  parent_version_id?: string
}
export async function getWorkbenchStorageUsage(signal?: AbortSignal): Promise<WorkbenchStorageUsage> {
  const { data } = await apiClient.get<WorkbenchStorageUsage>('/admin/workbench/storage-usage', { signal })
  return data
}
export async function getWorkbenchStats(days = 7, signal?: AbortSignal): Promise<WorkbenchAdminStats> {
  const { data } = await apiClient.get<WorkbenchAdminStats>('/admin/workbench/stats', { params: { days }, signal })
  return data
}
export async function listWorkbenchChatResources(params: { page?: number; page_size?: number; user_id?: number }, signal?: AbortSignal): Promise<WorkbenchAdminPage<WorkbenchAdminResource>> {
  const { data } = await apiClient.get<WorkbenchAdminPage<WorkbenchAdminResource>>('/admin/workbench/chat/resources', { params, signal }); return data
}
export async function getWorkbenchChatResourceAccess(versionId: string, variant: 'preview' | 'original', signal?: AbortSignal): Promise<ChatResourceAccess> {
  const { data } = await apiClient.post<ChatResourceAccess>(`/admin/workbench/chat/resources/${encodeURIComponent(versionId)}/access`, undefined, { params: { variant }, signal })
  return data
}

const extensionPolicyPath = '/admin/workbench/extensions'

export async function getWorkbenchExtensionPolicy() {
  return (await apiClient.get<NativeExtensionPolicy>(extensionPolicyPath)).data
}

export async function updateWorkbenchExtensionPolicy(policy: NativeExtensionPolicy) {
  return (await apiClient.put<NativeExtensionPolicy>(extensionPolicyPath, policy)).data
}
