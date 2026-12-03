import { readRecord, readRecords, type FileVersionRecord } from './database'
import type { NativeDirectoryGrant } from './directoryProtocol'
import { publicVersion, safeFileName } from './files'
import type { NativeProjectFileChange, NativeProjectFileVersion } from './types'

export interface NativeWorkspaceProject {
  id: string
  name: string
  createdAt: string
  updatedAt: string
  cloudRevision?: number
  filesEnabled?: boolean
  directory?: FileSystemDirectoryHandle
  directoryMode?: NativeDirectoryGrant['mode']
  directoryRevision?: string
}

export interface NativeProjectCloudFile {
  path: string
  version_id: string
  sha256: string
  bytes: number
  mime: string
}

export interface NativeProjectCloudManifest {
  revision: number
  files: NativeProjectCloudFile[]
}

export interface NativeProjectCloudMembership {
  conversation_id: string
  project_id: string | null
  revision: number
}

export interface ProjectMembershipRecord {
  sessionId: typeof projectCatalogScope
  kind: 'project-membership'
  id: string
  membership?: NativeProjectCloudMembership
  desired?: { projectId: string | null; expectedRevision: number }
}

export const projectMembershipKey = (id: string) => [projectCatalogScope, 'project-membership', id]
export const projectCloudManifestKey = (id: string) => [projectCatalogScope, 'project-cloud-manifest', id]

export type NativeProjectDirectory = NonNullable<NativeWorkspaceProject['directory']>

export interface NativeProjectUpdate {
  name?: string
  directory?: FileSystemDirectoryHandle | null
  directoryMode?: NativeDirectoryGrant['mode']
}

export interface NativeProjectRecord {
  sessionId: string
  kind: 'project'
  id: string
  value: NativeWorkspaceProject
}

// Keep projects separately keyed from session receipts without an IndexedDB
// schema upgrade so earlier clients can still open this workspace.
export const projectCatalogScope = ':workspace-projects'
export const nativeProjectID = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
const projectPathEncoder = new TextEncoder()
export const projectFileMaximumBytes = 24 * 1024 * 1024
export const projectChangeMaximumBytes = 64 * 1024 * 1024
export const projectChangeMaximumFiles = 256

export function normalizeNativeProjectPath(path: string): string {
  const segments = path.split('/')
  if (!path || path.length > 768 || segments.length > 32 ||
      /[\\:%?#]|\p{Bidi_Control}/u.test(path) ||
      segments.some(part => !part || part !== part.trim() || safeFileName(part) !== part) ||
      projectPathEncoder.encode(path).length > 768) {
    throw new Error('请输入有效的项目相对路径。')
  }
  return path
}

export function normalizeProjectFileChanges(changes: readonly NativeProjectFileChange[]): NativeProjectFileChange[] {
  if (changes.length > projectChangeMaximumFiles) throw new Error('一次最多变更 256 个项目文件。')
  const paths = new Set<string>()
  let bytes = 0
  return changes.map(change => {
    const path = normalizeNativeProjectPath(change.path)
    const previousPath = change.kind === 'write' && change.previousPath !== undefined
      ? normalizeNativeProjectPath(change.previousPath) : undefined
    if ((previousPath && (!change.baseVersionId || previousPath === path)) ||
        (change.kind === 'delete' && !change.baseVersionId)) throw new Error('项目文件变更需要有效的原始版本。')
    if (change.kind === 'write') {
      if (change.blob.size > projectFileMaximumBytes) throw new Error('单个项目文件不能超过 24 MiB。')
      bytes += change.blob.size
      if (bytes > projectChangeMaximumBytes) throw new Error('一次项目文件变更不能超过 64 MiB。')
    }
    for (const touched of previousPath ? [path, previousPath] : [path]) {
      if (paths.has(touched)) throw new Error('一次项目文件变更中不能重复操作同一路径。')
      paths.add(touched)
    }
    return { ...change, path, ...(previousPath && { previousPath }) }
  })
}

export function assertProjectFileTree(paths: Iterable<string>): void {
  const files = new Set(paths)
  for (const path of files) {
    for (let index = path.indexOf('/'); index !== -1; index = path.indexOf('/', index + 1)) {
      if (files.has(path.slice(0, index))) throw new Error('项目中的同一路径不能同时是文件和文件夹。')
    }
  }
}

export interface ProjectFileHead {
  sessionId: string
  kind: 'project-file-head'
  id: string
  versionId: string
}

// Use a project-only key range in the existing store and reserved reference
// scope so current versions participate in existing garbage collection.
export const projectFileScope = (projectId: string) => `:workspace-project-files:${projectId}`
export const projectFileStageScope = (projectId: string) => `:workspace-project-cloud-stage:${projectId}`
export const projectFileHeadKey = (scope: string, path: string) => [scope, 'project-file-head', path]
export const readProjectFileHeads = (store: IDBObjectStore, scope: string) =>
  readRecords<ProjectFileHead>(store, IDBKeyRange.bound([scope, 'project-file-head'], [scope, 'project-file-head', []]))

export function publicProjectVersion(version: FileVersionRecord, projectId: string): NativeProjectFileVersion | undefined {
  if (version.projectFile?.projectId !== projectId) return
  return { ...publicVersion(version), path: version.projectFile.path }
}

export function nativeProjectName(name: string) {
  const normalized = name.trim().replace(/\s+/g, ' ')
  const characters = Array.from(normalized)
  if (!characters.length || characters.length > 80 || characters.some(character => {
    const code = character.charCodeAt(0)
    return code < 32 || code === 127
  })) {
    throw new Error('项目名称须为 1 到 80 个字符。')
  }
  return normalized
}

export async function readNativeProject(store: IDBObjectStore, id: string): Promise<NativeWorkspaceProject | undefined> {
  if (!nativeProjectID.test(id)) return
  const record = await readRecord<NativeProjectRecord>(store, [projectCatalogScope, 'project', id])
  return record?.value
}

export function putNativeProject(store: IDBObjectStore, project: NativeWorkspaceProject): void {
  store.put({ sessionId: projectCatalogScope, kind: 'project', id: project.id, value: project } satisfies NativeProjectRecord)
}
