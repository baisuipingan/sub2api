import {
  readKeys,
  readRecord,
  readRecords,
  type FileReferenceRecord,
  type FileResourceRecord,
  type FileVersionRecord,
} from './database'
import type { NativeFileVersion } from './types'

export async function sha256(bytes: ArrayBuffer): Promise<string> {
  const hash = await crypto.subtle.digest('SHA-256', bytes)
  return Array.from(new Uint8Array(hash), byte => byte.toString(16).padStart(2, '0')).join('')
}

export function publicVersion({ ownerSessionId: _, ...version }: FileVersionRecord): NativeFileVersion {
  return version
}

export function safeFileName(name: string): string {
  const clean = name.trim()
  const hasControlCharacter = Array.from(clean).some(character => {
    const code = character.charCodeAt(0)
    return code < 32 || code === 127
  })
  if (!clean || clean === '.' || clean === '..' || /[/\\]/.test(clean) || hasControlCharacter) {
    throw new Error('请输入有效的文件名')
  }
  const encoder = new TextEncoder()
  if (encoder.encode(clean).length <= 240) return clean
  const dot = clean.lastIndexOf('.')
  const extension = dot > 0 && clean.length - dot <= 16 ? clean.slice(dot) : ''
  const base = extension ? clean.slice(0, dot) : clean
  const limit = 240 - encoder.encode(extension).length
  const shortened = new TextDecoder().decode(encoder.encode(base).subarray(0, limit)).replace(/\uFFFD$/, '').trimEnd()
  return shortened + extension
}

export async function readVerifiedBytes(directory: FileSystemDirectoryHandle, version: NativeFileVersion): Promise<ArrayBuffer> {
  const handle = await directory.getFileHandle(version.id)
  const snapshot = await handle.getFile()
  const bytes = await snapshot.arrayBuffer()
  await verifyBytes(bytes, version)
  return bytes
}

export async function verifyBytes(bytes: ArrayBuffer, version: NativeFileVersion): Promise<void> {
  if (bytes.byteLength !== version.bytes || await sha256(bytes) !== version.sha256) {
    throw new Error('本机文件内容校验失败')
  }
}

export async function stageFile(
  directory: FileSystemDirectoryHandle,
  version: NativeFileVersion,
  blob: Blob,
  signal: AbortSignal,
): Promise<void> {
  signal.throwIfAborted()
  const handle = await directory.getFileHandle(version.id, { create: true })
  const writer = await handle.createWritable()
  try {
    await writer.write(blob)
    signal.throwIfAborted()
    await writer.close()
  } catch (error) {
    await writer.abort().catch(() => {})
    throw error
  }
  await readVerifiedBytes(directory, version)
}

export async function deleteBytes(directory: FileSystemDirectoryHandle | undefined, versionIds: Iterable<string>): Promise<void> {
  if (!directory) return
  for (const versionId of versionIds) {
    // After metadata commits, future garbage collection can safely retry any interrupted cleanup.
    await directory.removeEntry(versionId).catch(() => {})
  }
}

export async function sessionReferences(tx: IDBTransaction, sessionId: string): Promise<FileReferenceRecord[]> {
  return readRecords(tx.objectStore('references').index('session'), sessionId)
}

export async function pruneVersions(tx: IDBTransaction, affected: Set<string>): Promise<string[]> {
  const versions = tx.objectStore('versions')
  const resources = tx.objectStore('resources')
  const references = tx.objectStore('references').index('version')
  const deleted: string[] = []

  for (const resourceId of affected) {
    const related = await readRecords<FileVersionRecord>(versions.index('resource'), resourceId)
    const byId = new Map(related.map(version => [version.id, version]))
    const keep = new Set<string>()
    for (const version of related) {
      if (!version.ownerSessionId && !version.inLibrary && !(await readKeys(references, version.id)).length) continue
      for (let current: FileVersionRecord | undefined = version; current && !keep.has(current.id);) {
        keep.add(current.id)
        current = current.parentVersionId ? byId.get(current.parentVersionId) : undefined
      }
    }

    const resource = await readRecord<FileResourceRecord>(resources, resourceId)
    if (!keep.size) {
      resources.delete(resourceId)
    } else if (resource && !keep.has(resource.head)) {
      let head = byId.get(resource.head)
      while (head && !keep.has(head.id)) head = head.parentVersionId ? byId.get(head.parentVersionId) : undefined
      if (!head) throw new Error('工作区文件的历史版本缺失')
      resources.put({ ...resource, head: head.id })
    }

    for (const version of related) {
      if (keep.has(version.id)) continue
      versions.delete(version.id)
      tx.objectStore('sync').delete(version.id)
      tx.objectStore('fileBytes').delete(version.id)
      deleted.push(version.id)
    }
  }
  return deleted
}
