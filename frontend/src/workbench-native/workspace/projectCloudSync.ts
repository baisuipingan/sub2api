import { createWorkbenchAccountRequest, isRetryableWorkbenchRequest } from './cloud'
import {
  assertProjectFileTree, nativeProjectID, nativeProjectName, normalizeNativeProjectPath,
  projectChangeMaximumBytes, projectChangeMaximumFiles, projectFileMaximumBytes,
  type NativeProjectCloudFile, type NativeProjectCloudManifest, type NativeProjectCloudMembership, type NativeProjectDeletion, type NativeWorkspaceProject,
} from './project'
import type { NativeWorkspace } from './index'
import { NativeProjectFilesBusyError, NativeWorkspaceConflictError, type NativeProjectFileVersion } from './types'

const endpoint = '/workbench/native-projects'

type WireProject = {
  id: string; name: string; revision: number; files_enabled: boolean; created_at: string; updated_at: string
}
type WireCatalog = { projects: WireProject[]; memberships: NativeProjectCloudMembership[] }
type WireDeletion = { deleted: boolean; conversation_ids: string[]; kept_files: boolean }
type APIError = Error & { status?: number; reason?: string; data?: unknown; retryAfterSeconds?: number }
export type NativeProjectFileSyncStatus = {
  state: 'local' | 'ready' | 'pending' | 'conflict' | 'offline'
  pendingFiles?: number
}
type FileChange =
  | { kind: 'delete'; path: string }
  | { kind: 'write'; file: NativeProjectFileVersion }

class ProjectFileConflict extends Error {
  constructor() { super('项目文件在另一设备发生冲突。本机文件仍在，请下载备份后处理冲突。') }
}

function readProject(value: WireProject): NativeWorkspaceProject {
  if (!value || !nativeProjectID.test(value.id) || nativeProjectName(value.name) !== value.name ||
      !Number.isSafeInteger(value.revision) || value.revision < 1 || typeof value.files_enabled !== 'boolean' ||
      !Number.isFinite(Date.parse(value.created_at)) || !Number.isFinite(Date.parse(value.updated_at))) {
    throw new Error('云端项目记录格式有误。')
  }
  return { id: value.id, name: value.name, cloudRevision: value.revision, filesEnabled: value.files_enabled,
    createdAt: value.created_at, updatedAt: value.updated_at }
}

function readMembership(value: NativeProjectCloudMembership): NativeProjectCloudMembership {
  if (!value || !nativeProjectID.test(value.conversation_id) ||
      (value.project_id !== null && !nativeProjectID.test(value.project_id)) ||
      !Number.isSafeInteger(value.revision) || value.revision < 1) throw new Error('云端项目归属记录格式有误。')
  return value
}

function readDeletion(value: WireDeletion): NativeProjectDeletion {
  if (value?.deleted !== true || typeof value.kept_files !== 'boolean' || !Array.isArray(value.conversation_ids) ||
      value.conversation_ids.some(id => typeof id !== 'string' || !nativeProjectID.test(id))) {
    throw new Error('云端未确认项目删除。')
  }
  return { conversationIds: value.conversation_ids, keepFiles: value.kept_files }
}

function readManifest(value: NativeProjectCloudManifest): NativeProjectCloudManifest {
  if (!value || !Number.isSafeInteger(value.revision) || value.revision < 0 || !Array.isArray(value.files)) {
    throw new Error('云端项目文件清单格式有误。')
  }
  const paths = new Set<string>()
  const versions = new Set<string>()
  for (const file of value.files) {
    if (!file || normalizeNativeProjectPath(file.path) !== file.path || paths.has(file.path) ||
        !nativeProjectID.test(file.version_id) || versions.has(file.version_id) ||
        !/^[a-f\d]{64}$/.test(file.sha256) || !Number.isSafeInteger(file.bytes) || file.bytes < 0 ||
        file.bytes > projectFileMaximumBytes || typeof file.mime !== 'string' || file.mime.length > 128 ||
        Array.from(file.mime).some(char => char.charCodeAt(0) < 32 || char.charCodeAt(0) === 127)) {
      throw new Error('云端项目文件记录格式有误。')
    }
    paths.add(file.path)
    versions.add(file.version_id)
  }
  assertProjectFileTree(paths)
  return value
}

function sameFile(local: NativeProjectFileVersion | undefined, remote: NativeProjectCloudFile | undefined): boolean {
  if (!local || !remote) return !local && !remote
  return local.sha256 === remote.sha256 && local.bytes === remote.bytes && local.mime === remote.mime
}

export function planProjectFileSync(files: readonly NativeProjectFileVersion[], base: NativeProjectCloudManifest | undefined,
  remote: NativeProjectCloudManifest): FileChange[] {
  const localByPath = new Map(files.map(file => [file.path, file]))
  const baseByPath = new Map(base?.files.map(file => [file.path, file]))
  const remoteByPath = new Map(remote.files.map(file => [file.path, file]))
  const desired = new Set(remoteByPath.keys())
  const changes: FileChange[] = []
  for (const path of new Set([...baseByPath.keys(), ...localByPath.keys(), ...remoteByPath.keys()])) {
    const local = localByPath.get(path), before = baseByPath.get(path), after = remoteByPath.get(path)
    if (sameFile(local, after) || sameFile(local, before)) continue
    if (before?.version_id !== after?.version_id) throw new ProjectFileConflict()
    if (local) {
      desired.add(path)
      changes.push({ kind: 'write', file: local })
    } else {
      desired.delete(path)
      changes.push({ kind: 'delete', path })
    }
  }
  try { assertProjectFileTree(desired) } catch { throw new ProjectFileConflict() }
  return changes
}

function isDirectConflict(error: unknown): boolean {
  return error instanceof ProjectFileConflict || error instanceof NativeWorkspaceConflictError || (error as APIError)?.status === 409
}

function* fileBatches(changes: readonly FileChange[]): Generator<FileChange[]> {
  // Deletions first allow a file to become a folder and vice versa even
  // when the total exceeds the server's multipart request limit.
  const ordered = [...changes.filter(change => change.kind === 'delete'), ...changes.filter(change => change.kind === 'write')]
  let batch: FileChange[] = []
  let bytes = 0
  for (const change of ordered) {
    const size = change.kind === 'write' ? change.file.bytes : 0
    if (batch.length >= projectChangeMaximumFiles || bytes + size > projectChangeMaximumBytes) {
      yield batch
      batch = []
      bytes = 0
    }
    batch.push(change)
    bytes += size
  }
  if (batch.length) yield batch
}

export function createNativeProjectCloudSync(userId: number | string, workspace: NativeWorkspace) {
  if (String(userId) !== workspace.userId) throw new Error('同步账号和本机工作区账号不一致。')
  const auth = createWorkbenchAccountRequest(userId)
  const lifetime = new AbortController()
  const { signal } = lifetime
  const states = new Map<string, NativeProjectFileSyncStatus>()
  const subscribers = new Set<(projectId: string, status: NativeProjectFileSyncStatus) => void>()
  const knownFilesEnabled = new Set<string>()
  const scheduledFiles = new Set<string>()
  let timer: ReturnType<typeof setTimeout> | undefined
  let catalogPending = false
  let retryDelay = 400

  function mark(id: string, status: NativeProjectFileSyncStatus) {
    if (signal.aborted) return
    const old = states.get(id)
    if (old?.state === status.state && old.pendingFiles === status.pendingFiles) return
    states.set(id, status)
    for (const notify of subscribers) notify(id, status)
  }

  function locked<T>(operation: () => Promise<T>): Promise<T> {
    signal.throwIfAborted()
    return navigator.locks.request(`hahacode-native-workspace-${userId}:project-cloud`, { signal }, async () => {
      auth.assertAccount()
      signal.throwIfAborted()
      return operation()
    })
  }

  function json(body: unknown, method = 'PUT'): RequestInit {
    return { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), signal }
  }

  const projectPath = (id: string) => `${endpoint}/${encodeURIComponent(id)}`
  const filePath = (id: string) => `${projectPath(id)}/files`

  async function putProject(id: string, name: string, revision: number, filesEnabled: boolean) {
    try {
      const project = readProject(await auth.request<WireProject>(projectPath(id), json({
        name: nativeProjectName(name), expected_revision: revision, files_enabled: filesEnabled,
      })))
      if (project.id !== id) throw new Error('云端返回了其他项目。')
      await workspace.applyCloudProjects([project])
      rememberFiles(project)
      return (await workspace.getProject(id)) ?? project
    } catch (cause) {
      const error = cause as APIError
      if (error.status === 409 && error.data) {
        const latest = readProject(error.data as WireProject)
        if (latest.id !== id) throw error
        await workspace.applyCloudProjects([latest])
        rememberFiles(latest)
        if (latest.name === name && latest.filesEnabled === filesEnabled) {
          return (await workspace.getProject(id)) ?? latest
        }
      }
      throw error
    }
  }

  function rememberFiles(project: NativeWorkspaceProject) {
    if (project.filesEnabled) {
      knownFilesEnabled.add(project.id)
      if (!states.get(project.id) || states.get(project.id)?.state === 'local') mark(project.id, { state: 'pending' })
    }
    else {
      knownFilesEnabled.delete(project.id)
      mark(project.id, { state: 'local' })
    }
  }

  function forgetProject(id: string) {
    knownFilesEnabled.delete(id)
    scheduledFiles.delete(id)
    states.delete(id)
  }

  async function refreshCatalog(flush = true) {
    const incoming = await auth.request<WireCatalog>(endpoint, { signal })
    if (!Array.isArray(incoming?.projects) || !Array.isArray(incoming.memberships)) throw new Error('云端项目清单格式有误。')
    const projects = incoming.projects.map(readProject)
    const memberships = incoming.memberships.map(readMembership)
    const remoteIds = new Set(projects.map(project => project.id))
    for (const local of await workspace.listProjects()) {
      if (!local.cloudRevision || remoteIds.has(local.id)) continue
      try {
        await workspace.deleteProject(local.id, signal, async () => {
          const deletion = readDeletion(await auth.request<WireDeletion>(`${projectPath(local.id)}/deletion`, { signal }))
          forgetProject(local.id)
          return deletion
        })
      } catch (err) {
        if ((err as APIError)?.status === 404) continue
        if (!(err instanceof NativeProjectFilesBusyError)) throw err
        catalogPending = true
        schedule()
      }
    }
    await workspace.applyCloudProjects(projects)
    await workspace.applyCloudProjectMemberships(memberships)
    const localProjects = await workspace.listProjects()
    for (const project of localProjects) {
      if (!project.cloudRevision || !remoteIds.has(project.id)) continue
      const wasEnabled = knownFilesEnabled.has(project.id)
      rememberFiles(project)
      if (project.filesEnabled && !wasEnabled && await workspace.projectFilesNeedSync(project.id)) scheduledFiles.add(project.id)
      else if (!project.filesEnabled && wasEnabled) await workspace.prepareCloudProjectFiles(project.id, [], signal)
    }
    if (scheduledFiles.size) schedule()
    if (flush) await flushMemberships()
    return workspace.listProjects()
  }

  async function flushMemberships(only?: string) {
    const pending = await workspace.pendingCloudProjectMemberships()
    for (const change of pending) {
      if (only && change.id !== only) continue
      try {
        if (change.conflict) throw new Error('对话已在另一设备移动，请重新选择项目。')
        if (change.projectId && !(await workspace.getProject(change.projectId))?.cloudRevision) continue
        const membership = readMembership(await auth.request<NativeProjectCloudMembership>(
          `${endpoint}/memberships/${encodeURIComponent(change.id)}`, json({
            project_id: change.projectId, expected_revision: change.expectedRevision,
          }),
        ))
        if (membership.conversation_id !== change.id) throw new Error('云端返回了其他对话。')
        await workspace.applyCloudProjectMemberships([membership])
      } catch (cause) {
        const error = cause as APIError
        if (error.status === 409 && error.data) {
          const latest = readMembership(error.data as NativeProjectCloudMembership)
          if (latest.conversation_id !== change.id) throw error
          await workspace.applyCloudProjectMemberships([latest])
          if (latest.project_id === change.projectId) continue
        }
        if (only || isRetryableWorkbenchRequest(error)) throw error
      }
    }
  }

  async function replaceFileBatch(id: string, revision: number, changes: readonly FileChange[]) {
    const form = new FormData()
    const entries = changes.map((change, index) => change.kind === 'delete' ? change : ({
      kind: 'write', path: change.file.path, version_id: change.file.id, sha256: change.file.sha256,
      bytes: change.file.bytes, mime: change.file.mime, field: `file_${index}`,
    }))
    form.append('manifest', JSON.stringify({ base_revision: revision, changes: entries }))
    for (const [index, change] of changes.entries()) {
      if (change.kind === 'delete') continue
      const file = change.file
      const body = await workspace.readProjectFile(id, file.path, file.id, signal)
      form.append(`file_${index}`, body)
    }
    return readManifest(await auth.request<NativeProjectCloudManifest>(filePath(id), { method: 'PUT', body: form, signal }))
  }

  async function reconcileFiles(id: string, acceptCloud?: readonly NativeProjectFileVersion[]) {
    const project = await workspace.getProject(id)
    if (!project) throw new Error('项目不存在。')
    if (!project.filesEnabled) { mark(id, { state: 'local' }); return }
    const local = acceptCloud ?? await workspace.listProjectFiles(id)
    const base = await workspace.cloudProjectFileBase(id)
    let remote = readManifest(await auth.request<NativeProjectCloudManifest>(filePath(id), { signal }))
    if (!acceptCloud) {
      const changes = planProjectFileSync(local, base, remote)
      if (changes.length) {
        mark(id, { state: 'pending', pendingFiles: changes.length })
        for (const batch of fileBatches(changes)) {
          const expected = new Map(remote.files.map(file => [file.path, file.version_id]))
          const paths = new Set<string>()
          for (const change of batch) {
            if (change.kind === 'delete') { expected.delete(change.path); paths.add(change.path) }
            else { expected.set(change.file.path, change.file.id); paths.add(change.file.path) }
          }
          remote = await replaceFileBatch(id, remote.revision, batch)
          if (remote.files.length !== expected.size || remote.files.some(file => expected.get(file.path) !== file.version_id)) {
            throw new ProjectFileConflict()
          }
          await workspace.acknowledgeCloudProjectFiles(id, remote, paths)
        }
      }
    }
    const localByPath = new Map(local.map(file => [file.path, file.id]))
    const need = remote.files.filter(file => localByPath.get(file.path) !== file.version_id)
    const staged = await workspace.prepareCloudProjectFiles(id, need, signal)
    for (const metadata of need) {
      if (staged.has(metadata.version_id)) continue
      const file = await auth.download(`${filePath(id)}/${encodeURIComponent(metadata.version_id)}`, {
        versionId: metadata.version_id, name: metadata.path.split('/').at(-1)!,
        mime: metadata.mime, bytes: metadata.bytes, sha256: metadata.sha256,
      }, signal)
      await workspace.stageCloudProjectFile(id, metadata, file, signal)
    }
    await workspace.applyCloudProjectFiles(id, local, remote, signal)
    mark(id, { state: 'ready' })
  }

  async function checkFiles(id: string, acceptCloud?: readonly NativeProjectFileVersion[]) {
    try {
      try {
        return await reconcileFiles(id, acceptCloud)
      } catch (cause) {
        const error = cause as APIError
        if (!(error.reason === 'NATIVE_PROJECT_FILE_NOT_FOUND' || (!acceptCloud &&
            (cause instanceof NativeWorkspaceConflictError || error.reason === 'NATIVE_PROJECT_FILE_CONFLICT')))) throw cause
        return await reconcileFiles(id, acceptCloud)
      }
    } catch (cause) {
      if (isDirectConflict(cause)) mark(id, { state: 'conflict' })
      else if (cause instanceof NativeProjectFilesBusyError || isRetryableWorkbenchRequest(cause)) {
        mark(id, { state: cause instanceof NativeProjectFilesBusyError ? 'pending' : 'offline' })
        if (!acceptCloud) {
          scheduledFiles.add(id)
          const delay = (cause as APIError).retryAfterSeconds
          if (delay && Number.isFinite(delay)) retryDelay = Math.max(retryDelay, Math.min(60_000, delay * 1000))
          schedule()
        }
      }
      else mark(id, { state: 'pending' })
      throw cause
    }
  }

  async function drain() {
    const projectIds = [...scheduledFiles]
    const refresh = catalogPending
    scheduledFiles.clear()
    catalogPending = false
    try {
      await locked(async () => {
        if (refresh) await refreshCatalog()
        for (const projectId of projectIds) {
          try { await checkFiles(projectId) }
          catch (error) {
            if (error instanceof NativeProjectFilesBusyError || isRetryableWorkbenchRequest(error)) scheduledFiles.add(projectId)
          }
        }
      })
      if (!catalogPending && !scheduledFiles.size) retryDelay = 400
    } catch (error) {
      if (!signal.aborted && isRetryableWorkbenchRequest(error)) {
        catalogPending ||= refresh
        for (const id of projectIds) scheduledFiles.add(id)
      }
    } finally {
      if (catalogPending || scheduledFiles.size) {
        retryDelay = Math.min(60_000, retryDelay * 2)
        schedule()
      }
    }
  }

  function schedule() {
    if (timer !== undefined || signal.aborted || navigator.onLine === false) return
    timer = setTimeout(() => {
      timer = undefined
      void drain()
    }, retryDelay)
  }

  const unsubscribe = workspace.observe(event => {
    if (event.type === 'files' && event.projectId && !event.fromCloud && knownFilesEnabled.has(event.projectId)) {
      scheduledFiles.add(event.projectId)
      mark(event.projectId, { state: 'pending' })
      schedule()
    }
    if (event.type === 'conversation-sync') {
      catalogPending = true
      schedule()
    }
  })
  const onOnline = () => {
    catalogPending = true
    for (const projectId of knownFilesEnabled) {
      if (states.get(projectId)?.state === 'offline') scheduledFiles.add(projectId)
    }
    schedule()
  }
  window.addEventListener('online', onOnline)
  workspace.closeSignal.addEventListener('abort', close, { once: true })

  function close() {
    if (signal.aborted) return
    lifetime.abort()
    unsubscribe()
    subscribers.clear()
    window.removeEventListener('online', onOnline)
    workspace.closeSignal.removeEventListener('abort', close)
    if (timer !== undefined) clearTimeout(timer)
  }

  async function checkProject(projectId?: string, conversationId?: string, acceptCloud?: readonly NativeProjectFileVersion[]) {
    try {
      await refreshCatalog(false)
    } catch (error) {
      if (!projectId && (error as APIError)?.status === 404 &&
          (!conversationId || (await workspace.getSession(conversationId))?.projectId === undefined)) return
      if (projectId && isRetryableWorkbenchRequest(error)) mark(projectId, { state: 'offline' })
      throw error
    }
    if (conversationId) {
      const session = await workspace.getSession(conversationId)
      if (!session || session.projectId !== projectId) throw new Error('对话已在另一设备移动。请确认当前项目后再发送。')
    }
    if (projectId) {
      const existing = await workspace.getProject(projectId)
      if (!existing) throw new Error('项目不存在。')
      if (!existing.cloudRevision) {
        await putProject(existing.id, existing.name, 0, false)
        if (conversationId) await flushMemberships(conversationId)
      }
      await checkFiles(projectId, acceptCloud)
    }
  }

  return {
    refresh: () => locked(refreshCatalog),
    create(name: string, projectId: string = crypto.randomUUID()) {
      if (!nativeProjectID.test(projectId)) throw new Error('项目标识有误。')
      return locked(() => putProject(projectId, nativeProjectName(name), 0, false))
    },
    rename(projectId: string, name: string, expectedRevision?: number) {
      return locked(async () => {
        const project = await workspace.getProject(projectId)
        if (!project) throw new Error('项目不存在。')
        return putProject(projectId, name, expectedRevision ?? project.cloudRevision ?? 0, project.filesEnabled === true)
      })
    },
    deleteProject(projectId: string, expectedRevision: number | undefined, keepFiles: boolean) {
      return locked(async () => {
        if (!nativeProjectID.test(projectId)) throw new Error('项目标识有误。')
        // A legacy local project may have been registered by another browser.
        if (expectedRevision === undefined) await refreshCatalog(false)
        const project = await workspace.getProject(projectId)
        if (!project) return
        if (project.cloudRevision !== expectedRevision) {
          throw Object.assign(new Error('项目已在另一设备更新，请重新打开确认。'), { reason: 'NATIVE_PROJECT_CONFLICT' })
        }
        try {
          await workspace.deleteProject(projectId, signal, async () => {
            if (expectedRevision === undefined) return { conversationIds: [], keepFiles }
            const deletion = readDeletion(await auth.request<WireDeletion>(projectPath(projectId), json({
              expected_revision: expectedRevision,
              keep_files: keepFiles,
            }, 'DELETE')))
            forgetProject(projectId)
            return deletion
          })
        } catch (cause) {
          if ((cause as APIError)?.reason === 'NATIVE_PROJECT_CONFLICT') await refreshCatalog(false)
          throw cause
        }
        forgetProject(projectId)
        catalogPending = true
        schedule()
      })
    },
    moveConversation(conversationId: string, projectId?: string) {
      return locked(async () => {
        const project = projectId && await workspace.getProject(projectId)
        if (project && !project.cloudRevision) await putProject(project.id, project.name, 0, false)
        const local = await workspace.moveSessionToProject(conversationId, projectId, true)
        await flushMemberships(conversationId)
        return (await workspace.getSession(conversationId)) ?? local
      })
    },
    setFilesEnabled(projectId: string, enabled: boolean) {
      return locked(async () => {
        const project = await workspace.getProject(projectId)
        if (!project) throw new Error('项目不存在。')
        const saved = await putProject(projectId, project.name, project.cloudRevision ?? 0, enabled)
        if (enabled) await checkFiles(projectId)
        else await workspace.prepareCloudProjectFiles(projectId, [], signal)
        return saved
      })
    },
    syncFiles: (projectId: string) => locked(() => checkProject(projectId)),
    async acceptCloudFiles(projectId: string) {
      const current = await workspace.listProjectFiles(projectId)
      return locked(() => checkProject(projectId, undefined, current))
    },
    prepareRun: (projectId?: string, conversationId?: string) => locked(() => checkProject(projectId, conversationId)),
    getStatus: (projectId: string): NativeProjectFileSyncStatus =>
      states.get(projectId) ?? { state: knownFilesEnabled.has(projectId) ? 'pending' : 'local' },
    subscribe(notify: (projectId: string, status: NativeProjectFileSyncStatus) => void) {
      subscribers.add(notify)
      return () => { subscribers.delete(notify) }
    },
    close,
  }
}

export type NativeProjectCloudSync = ReturnType<typeof createNativeProjectCloudSync>
