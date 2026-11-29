export interface NativeSession {
  id: string
  title: string
  createdAt: string
  updatedAt: string
}

export interface NativeFileVersion {
  id: string
  resourceId: string
  parentVersionId?: string
  name: string
  mime: string
  bytes: number
  sha256: string
  source: 'upload' | 'generated'
  createdAt: string
  inLibrary: boolean
  legacy?: NativeLegacyFileIdentity
}

export interface NativeLegacyFileIdentity {
  resourceId: string
  versionId: string
  parentVersionId?: string
}

export interface NativeFileInput {
  name: string
  blob: Blob
  resourceId?: string
  parentVersionId?: string
  source?: NativeFileVersion['source']
}

export interface NativeFileCommit extends NativeFileInput {
  legacy?: NativeLegacyFileIdentity
  operation?: {
    id: string
    value: unknown
  } | {
    id: string
    receipt: (version: NativeFileVersion) => unknown
  }
  checkpoint?: unknown
}

export interface NativeLegacyProgress<T> {
  checkpoint: unknown
  record: T
}

export interface NativeProgressCommit {
  checkpoint?: unknown
  receipts?: ReadonlyArray<{ id: string; value: unknown }>
  remoteRequests?: ReadonlyArray<{ id: string; value: unknown }>
}

export type NativeWorkspaceChange =
  | { type: 'session' | 'checkpoint' | 'deleted'; sessionId: string }
  | { type: 'files'; sessionId?: string }

export interface NativeCloudFile {
  resourceId: string
  versionId: string
  bytes: number
  sha256: string
}

export interface NativeFileSync {
  versionId: string
  operationId: string
  status: 'pending' | 'synced'
  cloud?: NativeCloudFile
}

export type NativeCloudUpload = (
  file: File,
  idempotencyKey: string,
  signal: AbortSignal,
) => Promise<NativeCloudFile>

export class NativeWorkspaceBusyError extends Error {
  constructor() {
    super('此会话正在另一个浏览器标签页运行')
    this.name = 'NativeWorkspaceBusyError'
  }
}

export class NativeWorkspaceConflictError extends Error {
  constructor() {
    super('文件版本已经改变，请打开最新版本再编辑')
    this.name = 'NativeWorkspaceConflictError'
  }
}
