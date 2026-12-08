import type { NativeGoalRef, NativeGoalReport } from './goal'

export interface NativeSession {
  id: string
  title: string
  createdAt: string
  updatedAt: string
  archived?: boolean
  pinned?: boolean
  pinnedAt?: string
  projectId?: string
}

/**
 * 按真实毫秒时间戳降序比较（同时兼容服务端带 `+08:00` 偏移与前端 UTC `Z` 字符串）。
 */
export function compareTimestampDesc(a: string, b: string): number {
  const ta = Date.parse(a)
  const tb = Date.parse(b)
  if (Number.isFinite(ta) && Number.isFinite(tb)) return tb - ta
  return b.localeCompare(a)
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
  cloud?: NativeCloudFile
  legacy?: NativeLegacyFileIdentity
}

export interface NativeProjectFileVersion extends NativeFileVersion {
  path: string
}

export type NativeProjectFileChange =
  | { kind: 'write'; path: string; blob: Blob; baseVersionId?: string; previousPath?: string; source?: NativeFileVersion['source'] }
  | { kind: 'delete'; path: string; baseVersionId: string }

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
  operation?: {
    id: string
    value: unknown
  } | {
    id: string
    receipt: (version: NativeFileVersion) => unknown
  }
  checkpoint?: unknown
}

export type NativeFilePatch =
  | { kind: 'write'; name: string; blob: Blob; parent?: NativeFileVersion }
  | { kind: 'delete'; parent: NativeFileVersion; hiddenVersionIds: readonly string[]; retainedVersionIds: readonly string[] }

export interface NativeProgressCommit {
  checkpoint?: unknown
  localLibraryVersionIds?: readonly string[]
  receipts?: ReadonlyArray<{ id: string; value: unknown }>
  remoteRequests?: ReadonlyArray<{ id: string; value: unknown }>
  completedTurn?: NativeCompletedTurn
  runEvents?: { turnId: string; events: readonly import('../protocol').NativeRunBoundary[] }
  goalTurn?: { current: NativeGoalRef; runId: string; commandId: string }
  goalSettlement?: { runId: string; modelCalls: number; report?: NativeGoalReport }
}

export interface NativeCompletedTurn {
  promptIndex: number
  replaceRunId?: string
  replay?: unknown
  privateToolActivityIds?: string[]
  deliveryVersionIds?: string[]
  modelOperationIds?: string[]
  remoteOperationIds?: string[]
}

export type NativeWorkspaceChange =
  | { type: 'session' | 'checkpoint' | 'conversation-outbox' | 'conversation-sync' | 'goal'; sessionId: string }
  | { type: 'deleted'; sessionId: string; projectId?: string }
  | { type: 'project'; projectId: string; deleted?: boolean }
  | { type: 'files'; sessionId?: string; projectId?: string; fromCloud?: true }

export interface NativeCloudFile {
  resourceId: string
  versionId: string
  bytes: number
  sha256: string
}

export interface NativeTurnDelivery {
  sessionId: string
  turnId: string
  versionId: string
  file: NativeFileVersion
  operationId: string
  cloudSessionId?: string
  parentVersionId?: string
  status: 'pending' | 'synced' | 'revoked'
  cloud?: NativeCloudFile
  error?: string
  retryable?: boolean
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

export class NativeProjectFilesBusyError extends Error {
  constructor() {
    super('此项目正在运行，云端文件将于本轮结束后更新。')
    this.name = 'NativeProjectFilesBusyError'
  }
}
