import { apiClient } from '../client'

export interface RawdataS3Input {
  endpoint: string
  region: string
  bucket: string
  prefix: string
  force_path_style: boolean
  access_key_id: string
  /** 留空表示保留已存密钥 */
  secret_access_key?: string
}

export interface RawdataS3Config extends Omit<RawdataS3Input, 'secret_access_key'> {
  secret_access_key_configured: boolean
}

export interface RawdataConfig {
  version: number
  enabled: boolean
  pause_upload: boolean
  group_ids: number[]
  excluded_user_ids: number[]
  model_allowlist: string[]
  memory_limit_gb: number
  disk_limit_gb: number
  seal_size_gb: number
  upload_concurrency: number
  s3: RawdataS3Config | null
}

export interface RawdataConfigUpdate {
  expected_version: number
  enabled: boolean
  group_ids: number[]
  excluded_user_ids: number[]
  model_allowlist: string[]
  memory_limit_gb: number
  disk_limit_gb: number
  seal_size_gb: number
  upload_concurrency: number
  s3: RawdataS3Input
  clear_secret_access_key?: boolean
}

export interface RawdataS3Capabilities {
  checked: boolean
  can_write: boolean
  can_list: boolean
  can_delete: boolean
}

export interface RawdataUploadProgress {
  file_id: string
  manual: boolean
  sent_bytes: number
  total_bytes: number
  bytes_per_second: number
  started_at: string
}

export type RawdataFileState = 'writing' | 'queued' | 'uploading' | 'retry_wait' | 'failed' | 'paused'

export interface RawdataLocalFile {
  id: string
  filename: string
  data_date: string
  created_at: string
  records: number
  bytes: number
  state: RawdataFileState
  /** 最近一次失败原因代码，无则为空串 */
  error: string
  next_retry_at?: string
}

export interface RawdataModelFiles {
  model: string
  writing: RawdataLocalFile | null
  pending: RawdataLocalFile[]
}

export interface RawdataOverview {
  node: string
  ready: boolean
  capturing: boolean
  paused: boolean
  bucket: string
  prefix: string
  since: string
  written: number
  dropped: Record<string, number>
  memory_bytes: number
  memory_limit_bytes: number
  disk_bytes: number
  disk_limit_bytes: number
  seal_bytes: number
  upload: RawdataUploadProgress | null
  last_upload_error: string
  models: RawdataModelFiles[]
  s3_capabilities: RawdataS3Capabilities | null
}

export interface RawdataS3Object {
  key: string
  filename: string
  date: string
  model: string
  bytes: number
  last_modified: string
}

export interface RawdataS3ObjectList {
  objects: RawdataS3Object[]
  truncated: boolean
  s3_capabilities: RawdataS3Capabilities
}

export interface RawdataS3DeleteResult {
  deleted: string[]
  failed?: Record<string, string>
  s3_capabilities: RawdataS3Capabilities
}

export interface RawdataS3ListFilter {
  date?: string
  model?: string
  limit?: number
}

const resource = '/admin/settings/rawdata'

export async function getConfig(): Promise<RawdataConfig> {
  const { data } = await apiClient.get<RawdataConfig>(`${resource}/config`)
  return data
}

export async function updateConfig(config: RawdataConfigUpdate): Promise<RawdataConfig> {
  const { data } = await apiClient.put<RawdataConfig>(`${resource}/config`, config)
  return data
}

export async function setUploadPause(expected_version: number, paused: boolean): Promise<RawdataConfig> {
  const { data } = await apiClient.put<RawdataConfig>(`${resource}/upload-pause`, { expected_version, paused })
  return data
}

export async function testStorage(
  expected_version: number,
  s3: RawdataS3Input,
): Promise<{ ok: boolean; s3_capabilities: RawdataS3Capabilities }> {
  const { data } = await apiClient.post<{ ok: boolean; s3_capabilities: RawdataS3Capabilities }>(
    `${resource}/storage/test`,
    { expected_version, s3 },
  )
  return data
}

export async function getOverview(): Promise<RawdataOverview> {
  const { data } = await apiClient.get<RawdataOverview>(`${resource}/overview`)
  return data
}

/** 写入中的文件会按现状封存后排到队首；等待或失败的文件清除退避并排到队首 */
export async function uploadFile(id: string): Promise<{ queued: boolean }> {
  const { data } = await apiClient.post<{ queued: boolean }>(`${resource}/files/${encodeURIComponent(id)}/upload`)
  return data
}

export async function listS3Objects(filter: RawdataS3ListFilter = {}): Promise<RawdataS3ObjectList> {
  const params: Record<string, string | number> = { limit: filter.limit ?? 200 }
  if (filter.date) params.date = filter.date
  if (filter.model) params.model = filter.model
  const { data } = await apiClient.get<RawdataS3ObjectList>(`${resource}/s3/objects`, { params })
  return data
}

export async function prepareS3Download(filename: string): Promise<string> {
  const { data } = await apiClient.post<{ url: string }>(`${resource}/s3/objects/download`, { filename })
  return data.url
}

export async function deleteS3Objects(filenames: string[]): Promise<RawdataS3DeleteResult> {
  const { data } = await apiClient.post<RawdataS3DeleteResult>(`${resource}/s3/objects/delete`, { filenames })
  return data
}
