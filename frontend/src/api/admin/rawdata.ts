import axios from 'axios'
import { apiClient } from '../client'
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
}

export interface RawdataConfig extends RawdataSettings {
  version: number
  local_quota_gib?: number
  s3?: RawdataS3Config | null
}

export interface RawdataConfigUpdate extends RawdataSettings {
  expected_version: number
  local_quota_gib: number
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
    uploaded: number
    last_upload_error?: string
  }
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

export async function downloadBatch(id: string, filename = ''): Promise<Blob> {
  const { data } = await apiClient.get<ArrayBuffer>(`${resource}/batches/${encodeURIComponent(id)}/download`, {
    // Legacy and small archives can use the browser's normal download flow.
    timeout: 0,
    responseType: 'arraybuffer',
    transformResponse: [(data: unknown, _headers, status) => {
      // Preserve the attachment bytes and decode JSON errors for the shared 2FA handler.
      if (typeof status !== 'number' || status < 400 || Object.prototype.toString.call(data) !== '[object ArrayBuffer]') {
        return data
      }
      const body = data as ArrayBuffer
      if (body.byteLength > 64 * 1024) return data
      try {
        return JSON.parse(new TextDecoder().decode(body))
      } catch {
        return data
      }
    }],
  })
  const mimeType = filename.endsWith('.zip') ? 'application/zip' : filename.endsWith('.jsonl') ? 'application/x-ndjson' : 'application/json'
  return new Blob([data], { type: mimeType })
}

// Decode only bounded error bodies so the common response interceptor can
// process 401 refresh and step-up 2FA normally, even on streamed downloads.
async function readStreamError(stream: ReadableStream<Uint8Array>): Promise<unknown> {
  const reader = stream.getReader()
  const decoder = new TextDecoder()
  let bytes = 0
  let body = ''
  try {
    while (true) {
      const { done, value } = await reader.read()
      if (done) return JSON.parse(body + decoder.decode())
      bytes += value.byteLength
      if (bytes > 64 * 1024) return undefined
      body += decoder.decode(value, { stream: true })
    }
  } catch {
    return undefined
  } finally {
    await reader.cancel().catch(() => undefined)
    reader.releaseLock()
  }
}

export async function downloadBatchStream(id: string): Promise<ReadableStream<Uint8Array>> {
  const fetchAdapter = axios.getAdapter('fetch')
  const { data } = await apiClient.get<ReadableStream<Uint8Array>>(`${resource}/batches/${encodeURIComponent(id)}/download`, {
    timeout: 0,
    responseType: 'stream',
    adapter: async config => {
      try {
        return await fetchAdapter(config)
      } catch (error) {
        if (axios.isAxiosError(error) && error.response?.data?.getReader) {
          error.response.data = await readStreamError(error.response.data)
        }
        throw error
      }
    },
  })
  return data
}

export async function deleteBatch(id: string): Promise<void> {
  await apiClient.delete(`${resource}/batches/${encodeURIComponent(id)}`)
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
