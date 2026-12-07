import { apiClient } from '../client'
import type { BackupS3Config } from './backup'

export type RawdataS3Input = BackupS3Config
export type RawdataS3Config = Omit<RawdataS3Input, 'secret_access_key'> & {
  secret_access_key_configured: boolean
}

interface RawdataSettings {
  enabled: boolean
  group_ids: number[]
  user_scope: 'all' | 'selected'
  user_ids: number[]
  model_allowlist: string[]
  records_per_file: number
  retention_hours: number
  pause_upload: boolean
  storage_mode: 'local' | 's3'
}

export interface RawdataConfig extends RawdataSettings {
  version: number
  s3?: RawdataS3Config | null
}

export interface RawdataConfigUpdate extends RawdataSettings {
  expected_version: number
  clear_secret_access_key?: boolean
  s3?: RawdataS3Input
}

export interface RawdataStatus {
  node: string
  ready: boolean
  active_version: number
  stats: {
    active: number
    memory_bytes: number
    queue_depth: number
    saved: number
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
  expires_at: string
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

export async function testStorage(expected_version: number, s3: RawdataS3Input): Promise<{ ok: boolean }> {
  const { data } = await apiClient.post<{ ok: boolean }>(`${resource}/storage/test`, { expected_version, s3 })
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

export async function downloadBatch(id: string): Promise<Blob> {
  const { data } = await apiClient.get<ArrayBuffer>(`${resource}/batches/${encodeURIComponent(id)}/download`, {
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
  return new Blob([data], { type: 'application/json' })
}

export async function deleteBatch(id: string): Promise<void> {
  await apiClient.delete(`${resource}/batches/${encodeURIComponent(id)}`)
}
