import { createNativeCloudFiles, createWorkbenchAccountRequest } from './cloud'
import { safeFileName } from './files'
import type { NativeWorkspace } from './index'
import type { NativeFileVersion, NativeTurnDelivery } from './types'

export interface NativeDeliveryManifest {
  version_id: string
  state: 'pending' | 'synced' | 'local_unavailable'
  resource_id?: string
  cloud_version_id?: string
  name: string
  mime: string
  bytes?: number
  sha256?: string
  source?: 'upload' | 'generated'
}

export function remoteDeliveryVersion(file: NativeDeliveryManifest): NativeFileVersion {
  if (file.state !== 'synced' || !file.resource_id || !file.cloud_version_id ||
      !file.sha256 || !file.bytes || file.bytes > 24 * 1024 * 1024) {
    throw new Error('文件还未同步到账号。')
  }
  return {
    id: file.version_id, resourceId: file.version_id, name: safeFileName(file.name), mime: file.mime,
    bytes: file.bytes, sha256: file.sha256, source: file.source ?? 'upload', createdAt: new Date().toISOString(), inLibrary: false,
  }
}

export function createNativeDeliveries(userId: string | number, workspace: NativeWorkspace) {
  const { request } = createWorkbenchAccountRequest(userId)
  const cloud = createNativeCloudFiles(userId)
  let inFlight: Promise<void> | undefined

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

  function flush(options: { signal?: AbortSignal; onSynced?: (sessionId: string) => void } = {}): Promise<void> {
    const { signal, onSynced } = options
    return inFlight ??= navigator.locks.request(`hahacode-file-deliveries:${userId}`, { signal }, async () => {
      const errors: unknown[] = []
      for (const entry of await workspace.listPendingDeliveries()) {
        signal?.throwIfAborted()
        if (!entry.cloudSessionId) continue
        try {
          await publish(entry, entry.cloudSessionId, signal)
          onSynced?.(entry.cloudSessionId)
        } catch (error) {
          if (signal?.aborted) throw error
          errors.push(error)
        }
      }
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
