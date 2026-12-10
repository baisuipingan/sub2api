import { apiClient, buildApiUrl } from '../client'
import type { BackupS3Config } from './backup'

export type RawdataS3Input = BackupS3Config
export type RawdataS3Config = Omit<RawdataS3Input, 'secret_access_key'> & {
  secret_access_key_configured: boolean
}

interface RawdataSettings {
  enabled: boolean
  group_ids: number[]
  user_scope: 'all' | 'excluded' | 'selected'
  user_ids: number[]
  model_allowlist: string[]
  records_per_file: number
  archive_format?: 'json' | 'zip' | 'jsonl'
  retention_hours: number
  pause_upload: boolean
  storage_mode: 'local' | 's3'
  /** 采集自身可占用的内存上限（十进制 GB），超出时丢弃采集、不影响请求 */
  memory_limit_gb?: number
  /** 采集文件可占用的磁盘上限（十进制 GB），含待上传和未封存文件 */
  disk_limit_gb?: number
  /** 单个文件达到该大小（十进制 GB）时自动封存 */
  seal_size_gb?: number
}

export interface RawdataConfig extends RawdataSettings {
  version: number
  local_quota_gib?: number
  s3?: RawdataS3Config | null
}

export interface RawdataConfigUpdate extends RawdataSettings {
  expected_version: number
  clear_secret_access_key?: boolean
  s3?: RawdataS3Input
}

export interface RawdataS3Capabilities {
  checked: boolean
  can_list: boolean
  can_delete: boolean
}

export interface RawdataS3Object {
  key: string
  filename: string
  bytes: number
  last_modified: string
}

export interface RawdataBatchDeleteResult {
  deleted_ids: string[]
  s3_deleted: string[]
  failed?: Record<string, string>
  s3_failed?: Record<string, string>
  s3_capabilities?: RawdataS3Capabilities | null
}

export interface RawdataS3DeleteResult {
  deleted: string[]
  failed?: Record<string, string>
  s3_capabilities: RawdataS3Capabilities
}

export interface RawdataStatus {
  node: string
  ready: boolean
  active_version: number
  s3_capabilities?: RawdataS3Capabilities | null
  stats: {
    active: number
    memory_bytes: number
    queue_depth: number
    saved: number
    open_records?: number
    open_records_by_model?: Record<string, number>
    dropped: Record<string, number> | null
    spool_bytes: number
    cleanup_failures?: number
    pending: number
    uploading_batch_id?: string
    uploaded: number
    last_upload_error?: string
    /** 本节点正在上传的文件及进度（自动或手动上传） */
    upload?: RawdataUploadProgress | null
    /** 手动上传排队中的批次 ID，按请求顺序 */
    upload_queue?: string[] | null
    /** 批次 ID → 最近一次上传失败原因，上传成功后清除 */
    upload_errors?: Record<string, string> | null
  }
}

export interface RawdataUploadProgress {
  batch_id: string
  manual: boolean
  sent_bytes: number
  total_bytes: number
  /** 最近几秒的平均发送速度（字节/秒） */
  bytes_per_second: number
  started_at: string
}

export interface RawdataBatch {
  id: string
  filename: string
  created_at: string
  expires_at?: string
  records: number
  bytes: number
  models: Record<string, number>
  status: string
  checksum: string
}

export interface RawdataBatchList {
  node: string
  batches: RawdataBatch[] | null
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

export async function testStorage(
  expected_version: number,
  s3: RawdataS3Input
): Promise<{ ok: boolean; s3_capabilities?: RawdataS3Capabilities }> {
  const { data } = await apiClient.post<{ ok: boolean; s3_capabilities?: RawdataS3Capabilities }>(
    `${resource}/storage/test`,
    { expected_version, s3 }
  )
  return data
}

export async function getStatus(): Promise<RawdataStatus> {
  const { data } = await apiClient.get<RawdataStatus>(`${resource}/status`)
  return data
}

export async function listBatches(): Promise<RawdataBatchList> {
  const { data } = await apiClient.get<RawdataBatchList>(`${resource}/batches`)
  return data
}

export async function prepareBatchDownload(id: string): Promise<string> {
  const { data } = await apiClient.post<{ grant_id: string }>(`${resource}/batches/${encodeURIComponent(id)}/download-grant`)
  return buildApiUrl(`/rawdata-download/${encodeURIComponent(data.grant_id)}`)
}

export async function prepareS3Download(filename: string): Promise<string> {
  const { data } = await apiClient.post<{ url: string }>(`${resource}/s3/objects/download`, { filename })
  return data.url
}

export async function deleteBatch(id: string): Promise<void> {
  await apiClient.delete(`${resource}/batches/${encodeURIComponent(id)}`)
}

/** 把一个本机文件加入手动上传队列（排在自动上传之前，暂停自动上传时也可用） */
export async function uploadBatch(id: string): Promise<{ queued: boolean }> {
  const { data } = await apiClient.post<{ queued: boolean }>(`${resource}/batches/${encodeURIComponent(id)}/upload`)
  return data
}

export async function flushBatch(): Promise<{ flushed: boolean }> {
  const { data } = await apiClient.post<{ flushed: boolean }>(`${resource}/batches/flush`)
  return data
}

export async function batchDeleteBatches(ids: string[], delete_s3 = false): Promise<RawdataBatchDeleteResult> {
  const { data } = await apiClient.post<RawdataBatchDeleteResult>(`${resource}/batches/delete`, { ids, delete_s3 })
  return data
}

export async function listS3Objects(limit = 200): Promise<{
  objects: RawdataS3Object[]
  s3_capabilities: RawdataS3Capabilities
}> {
  const { data } = await apiClient.get<{
    objects: RawdataS3Object[]
    s3_capabilities: RawdataS3Capabilities
  }>(`${resource}/s3/objects`, { params: { limit } })
  return data
}

export async function deleteS3Objects(filenames: string[]): Promise<RawdataS3DeleteResult> {
  const { data } = await apiClient.post<RawdataS3DeleteResult>(`${resource}/s3/objects/delete`, { filenames })
  return data
}
