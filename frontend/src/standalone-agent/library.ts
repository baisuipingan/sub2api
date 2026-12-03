import type { AccountFile, AccountFileFilters, AccountFilePage } from '@/api/workbenchChat'
import { openNativeWorkspace, type NativeFileVersion, type NativeWorkspace } from '@/workbench-native/workspace'

function asAccountFile(file: NativeFileVersion): AccountFile {
  return {
    id: file.resourceId, version_id: file.id, parent_version_id: file.parentVersionId,
    name: file.name, mime: file.mime, bytes: file.bytes, sha256: file.sha256,
    source: file.source, created_at: file.createdAt, in_library: file.inLibrary,
  }
}

async function withWorkspace<T>(work: (workspace: NativeWorkspace) => Promise<T>): Promise<T> {
  const workspace = await openNativeWorkspace(1)
  try { return await work(workspace) } finally { workspace.close() }
}

function fileKind(file: NativeFileVersion) {
  if (/\.(docx?|odt)$/i.test(file.name)) return 'document'
  if (/\.(xlsx?|ods)$/i.test(file.name)) return 'spreadsheet'
  if (/\.(pptx?|odp)$/i.test(file.name)) return 'presentation'
  if (file.mime.startsWith('image/')) return 'image'
  if (/\.pdf$/i.test(file.name)) return 'pdf'
  if (/\.(txt|md|csv|json|html?)$/i.test(file.name) || file.mime.startsWith('text/')) return 'text'
  if (/\.zip$/i.test(file.name)) return 'archive'
  return 'other'
}

export function standaloneFiles(cursor?: string, filters: AccountFileFilters = {}, signal?: AbortSignal): Promise<AccountFilePage> {
  return withWorkspace(async workspace => {
    signal?.throwIfAborted()
    const query = filters.q?.toLowerCase()
    const versions = (await workspace.listLibraryFiles()).filter(file =>
      (!query || file.name.toLowerCase().includes(query)) &&
      (!filters.source || file.source === filters.source) &&
      (!filters.file_kind || fileKind(file) === filters.file_kind))
    const offset = cursor ? Math.max(0, versions.findIndex(file => file.id === cursor) + 1) : 0
    const page = versions.slice(offset, offset + 40)
    signal?.throwIfAborted()
    return { items: page.map(asAccountFile), next_cursor: offset + page.length < versions.length ? page.at(-1)?.id : undefined }
  })
}

export function readStandaloneFile(id: string, signal?: AbortSignal) {
  return withWorkspace(workspace => workspace.readFile(id, signal))
}

export function importStandaloneFile(file: File) {
  return withWorkspace(async workspace => {
    await workspace.importFile({ name: file.name, blob: file })
  })
}

export function removeStandaloneFile(versionId: string) {
  return withWorkspace(workspace => workspace.removeFromLibrary(versionId))
}

export function standaloneFileVersions(resourceId: string, cursor?: string, signal?: AbortSignal): Promise<AccountFilePage> {
  return withWorkspace(async workspace => {
    signal?.throwIfAborted()
    const versions = await workspace.listVersions(resourceId)
    const offset = cursor ? Math.max(0, versions.findIndex(version => version.id === cursor) + 1) : 0
    const page = versions.slice(offset, offset + 40)
    signal?.throwIfAborted()
    return { items: page.map(asAccountFile), next_cursor: offset + page.length < versions.length ? page.at(-1)?.id : undefined }
  })
}
