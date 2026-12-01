import { createNativeCloudFiles, createWorkbenchAccountRequest, isRetryableWorkbenchRequest } from './cloud'
import { combineNativeSignals } from '../abort'
import { safeFileName } from './files'
import type { NativeWorkspace } from './index'
import type { NativeFileVersion, NativeTurnDelivery } from './types'

export interface NativeDeliveryManifest {
  version_id: string
  state: 'pending' | 'synced' | 'local_unavailable' | 'revoked'
  resource_id?: string
  cloud_version_id?: string
  parent_version_id?: string
  parent_local_version_id?: string
  name: string
  mime: string
  bytes?: number
  sha256?: string
  source?: 'upload' | 'generated'
}

export function remoteDeliveryVersion(file: NativeDeliveryManifest): NativeFileVersion {
  if (file.state === 'revoked') throw new Error('此文件已彻底删除。')
  if (file.state !== 'synced' || !file.resource_id || !file.cloud_version_id ||
      !file.sha256 || !file.bytes || file.bytes > 24 * 1024 * 1024) {
    throw new Error('文件还未同步到账号。')
  }
  return {
    id: file.version_id, resourceId: file.resource_id, parentVersionId: file.parent_local_version_id,
    name: safeFileName(file.name), mime: file.mime,
    bytes: file.bytes, sha256: file.sha256, source: file.source ?? 'upload', createdAt: new Date().toISOString(), inLibrary: false,
    cloud: { resourceId: file.resource_id, versionId: file.cloud_version_id, bytes: file.bytes, sha256: file.sha256 },
  }
}

export function createNativeDeliveries(userId: string | number, workspace: NativeWorkspace) {
  const { request } = createWorkbenchAccountRequest(userId)
  const cloud = createNativeCloudFiles(userId)
  let inFlight: Promise<void> | undefined
  let retryTimer: ReturnType<typeof setTimeout> | undefined
  let retryDelay = 1000

  async function publish(entry: NativeTurnDelivery, sessionId: string, signal?: AbortSignal) {
    let uploaded = entry.cloud
    if (!uploaded) {
      const file = await workspace.readFile(entry.versionId, signal)
      uploaded = await cloud.uploadDelivery(file, { sessionId, turnId: entry.turnId, versionId: entry.versionId }, signal)
      if (uploaded.sha256 !== entry.file.sha256 || uploaded.bytes !== entry.file.bytes) throw new Error('云端文件内容校验失败。')
      await workspace.rememberDeliveryUpload(entry, uploaded)
    }
    await request(`/workbench/native-conversations/${encodeURIComponent(sessionId)}/files`, {
      method: 'POST', signal, headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        operation_id: entry.operationId, turn_id: entry.turnId, version_id: entry.versionId,
        resource_id: uploaded.resourceId, cloud_version_id: uploaded.versionId, sha256: uploaded.sha256, bytes: uploaded.bytes,
      }),
    })
    await workspace.markDeliveryUploaded(entry, uploaded)
  }

  function flush(options: { signal?: AbortSignal; onSynced?: (sessionId: string) => void; retry?: boolean; retryFailed?: boolean } = {}): Promise<void> {
    const { signal, onSynced, retry, retryFailed = !options.retry } = options
    if (inFlight) return inFlight
    if (retryTimer) { clearTimeout(retryTimer); retryTimer = undefined }
    return inFlight ??= navigator.locks.request(`hahacode-file-deliveries:${userId}`, { signal }, async () => {
      const errors: unknown[] = []
      let retryable = false
      const pending = await workspace.listPendingDeliveries()
      const byVersion = new Map(pending.map(entry => [`${entry.sessionId}:${entry.versionId}`, entry]))
      const ordered: NativeTurnDelivery[] = []
      const visited = new Set<string>()
      const parentOf = (entry: NativeTurnDelivery) => entry.parentVersionId
        ? byVersion.get(`${entry.sessionId}:${entry.parentVersionId}`) : undefined
      const visit = (entry: NativeTurnDelivery) => {
        if (visited.has(entry.operationId)) return
        visited.add(entry.operationId)
        const parent = parentOf(entry)
        if (parent) visit(parent)
        ordered.push(entry)
      }
      for (const entry of pending) visit(entry)
      const waiting = new Set(pending.map(entry => entry.operationId))
      const blocked = new Set<string>()
      for (const entry of ordered) {
        signal?.throwIfAborted()
        if (!entry.cloudSessionId) continue
        if (entry.retryable === false && !retryFailed) {
          waiting.delete(entry.operationId)
          continue
        }
        const parent = parentOf(entry)
        if (parent && waiting.has(parent.operationId)) {
          blocked.add(entry.operationId)
          continue
        }
        blocked.delete(entry.operationId)
        try {
          const timeout = AbortSignal.timeout(90_000)
          await publish(entry, entry.cloudSessionId, signal ? combineNativeSignals([signal, timeout]) : timeout)
          waiting.delete(entry.operationId)
          onSynced?.(entry.cloudSessionId)
        } catch (error) {
          if (signal?.aborted) throw error
          const status = (error as { status?: number })?.status
          if (status === 410) {
            await workspace.applyFileRevocation(entry.versionId, entry.cloud?.resourceId)
            waiting.delete(entry.operationId)
            onSynced?.(entry.cloudSessionId)
            continue
          }
          const canRetry = isRetryableWorkbenchRequest(error)
          if (canRetry) retryable = true
          else waiting.delete(entry.operationId)
          await workspace.recordDeliveryFailure(entry, error instanceof Error ? error.message : '文件未能保存到账号。', canRetry)
          errors.push(error)
        }
      }
      if (blocked.size) retryable = true
      if (retry && retryable && !signal?.aborted) {
        retryTimer = setTimeout(() => {
          retryTimer = undefined
          if (!signal?.aborted) void flush({ ...options, retryFailed: false }).catch(() => {})
        }, retryDelay)
        retryDelay = Math.min(30_000, retryDelay * 2)
      } else retryDelay = 1000
      if (errors.length) throw errors[0]
    }).finally(() => { inFlight = undefined })
  }

  async function hydrate(sessionId: string, file: NativeDeliveryManifest, signal?: AbortSignal): Promise<NativeFileVersion> {
    const version = remoteDeliveryVersion(file)
    const local = await workspace.getFileVersion(version.id)
    if (local) {
      if (local.sha256 !== version.sha256 || local.bytes !== version.bytes) throw new Error('本机与云端的文件版本不一致。')
      return local
    }
    const downloaded = await cloud.download({ versionId: file.cloud_version_id!, name: version.name, mime: version.mime, sha256: version.sha256, bytes: version.bytes }, signal)
    return workspace.commitRemoteFile(version, downloaded, sessionId, signal)
  }

  return { flush, hydrate }
}
