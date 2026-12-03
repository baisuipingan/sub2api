import { isWorkbenchTextFile } from '@/utils/workbenchTextFiles'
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

export function publicVersion({ ownerSessionId: _, projectFile: _projectFile, ...version }: FileVersionRecord): NativeFileVersion {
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

const requiredOfficePart: Readonly<Record<string, string>> = {
  '.docx': 'word/document.xml',
  '.xlsx': 'xl/workbook.xml',
  '.pptx': 'ppt/presentation.xml',
}

async function validateOfficePackage(file: File, required: string): Promise<void> {
  const { unzipSync } = await import('fflate')
  const contentTypes = '[Content_Types].xml'
  const entries = new Set<string>()
  let expandedBytes = 0
  try {
    const bytes = new Uint8Array(await file.arrayBuffer())
    const metadata = unzipSync(bytes, { filter: ({ name, size, originalSize }) => {
      if (entries.size >= 10_000 || entries.has(name) || !Number.isSafeInteger(originalSize) || originalSize < 0 ||
          size > bytes.length || originalSize > 128 * 1024 * 1024 - expandedBytes || /vbaproject/i.test(name)) {
        throw new Error('Invalid office package')
      }
      entries.add(name)
      expandedBytes += originalSize
      if (name !== contentTypes) return false
      if (size > 1024 * 1024 || originalSize > 1024 * 1024) throw new Error('Office metadata is too large')
      return true
    } })[contentTypes]
    if (!entries.has(required) || !metadata?.length || /macroenabled|vbaproject|macrosheet/i.test(new TextDecoder().decode(metadata))) {
      throw new Error('Missing office parts or unsupported macros')
    }
  } catch {
    throw new Error(`「${file.name}」缺少对应的 Office 文件结构或包含不受支持的宏，请检查后交付。`)
  }
}

// Detect common server format failures before an artifact is announced.
export async function validateNativeFileDelivery(file: File): Promise<void> {
  const extension = file.name.slice(file.name.lastIndexOf('.')).toLowerCase()
  if (file.size <= 0) throw new Error('空文件可以留在本机工作区，请加入内容后再交付。')
  if (file.size > 24 * 1024 * 1024) throw new Error('云端单文件大小须在 24 MiB 以内。')
  if (isWorkbenchTextFile(file.name) || extension === '.py' || extension === '.drawio') {
    try {
      const content = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(await file.arrayBuffer())
      if (content.includes('\0')) throw new Error()
      if (extension === '.json') JSON.parse(content)
    } catch {
      const details = extension === '.json' ? '须为合法的 UTF-8 JSON' : '须为有效的 UTF-8 文本'
      throw new Error(`「${file.name}」${details}，请修改后交付。`)
    }
    return
  }
  const header = new Uint8Array(await file.slice(0, 12).arrayBuffer())
  const matches = (bytes: number[], offset = 0) => bytes.every((value, index) => header[index + offset] === value)
  const valid =
    (extension === '.pdf' && matches([0x25, 0x50, 0x44, 0x46, 0x2d])) ||
    (extension === '.png' && matches([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])) ||
    (['.jpeg', '.jpg'].includes(extension) && matches([0xff, 0xd8])) ||
    (extension === '.webp' && matches([0x52, 0x49, 0x46, 0x46]) && matches([0x57, 0x45, 0x42, 0x50], 8)) ||
    (['.docx', '.xlsx', '.pptx', '.zip'].includes(extension) && matches([0x50, 0x4b, 0x03, 0x04]))
  if (!valid) throw new Error(`「${file.name}」的文件内容与受支持格式不符，请检查后交付。`)
  const required = requiredOfficePart[extension]
  if (required) await validateOfficePackage(file, required)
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
      const replacement = head ?? related.filter(version => keep.has(version.id))
        .sort((left, right) => right.createdAt.localeCompare(left.createdAt))[0]
      if (replacement) resources.put({ ...resource, head: replacement.id })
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
