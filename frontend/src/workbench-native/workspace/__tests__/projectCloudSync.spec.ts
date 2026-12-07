import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createNativeProjectCloudSync, planProjectFileSync } from '../projectCloudSync'
import type { NativeProjectCloudFile, NativeProjectCloudManifest } from '../project'
import type { NativeWorkspace, NativeWorkspaceProject } from '../index'
import { NativeWorkspaceConflictError, type NativeProjectFileVersion } from '../types'

const http = vi.hoisted(() => ({ request: vi.fn(), download: vi.fn(), assertAccount: vi.fn() }))
vi.mock('../cloud', async importOriginal => ({
  ...await importOriginal<typeof import('../cloud')>(),
  createWorkbenchAccountRequest: () => http,
}))

const projectId = '96349251-7182-47fd-99a5-e4f5e9ad0272'
const conversationId = '21234189-7347-4558-aa39-a796d1022634'
const createdAt = '2026-12-01T00:00:00Z'
const endpoint = '/workbench/native-projects'
const path = `${endpoint}/${projectId}`
const manifestPath = path + '/files'
const original: NativeProjectCloudFile = {
  path: 'README.txt', version_id: '1b97fc1b-1b50-44c7-9e71-9c6751d1533d', bytes: 1, sha256: 'a'.repeat(64), mime: 'text/plain',
}
const changeA = { ...original, version_id: '2cb3abcd-389e-408b-a35b-53adc33ef474', sha256: 'b'.repeat(64) }
const changeB = { ...original, version_id: '3c766f63-7189-4953-afdc-366df697ed64', sha256: 'c'.repeat(64) }
const independent = { ...changeB, path: 'notes.txt' }
function localFile(value: NativeProjectCloudFile): NativeProjectFileVersion {
  return { ...value, id: value.version_id, resourceId: value.version_id, name: value.path.split('/').at(-1)!,
    source: 'upload', inLibrary: false, createdAt }
}
const manifest = (revision: number, ...files: NativeProjectCloudFile[]): NativeProjectCloudManifest => ({ revision, files })
const project = (enabled: boolean, revision = 1) => ({
  id: projectId, name: '项目', revision, files_enabled: enabled, created_at: createdAt, updated_at: createdAt,
})
const copies = new Set<ReturnType<typeof createNativeProjectCloudSync>>()

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('navigator', {
    onLine: true,
    locks: { request: (_key: string, _options: LockOptions, run: () => unknown) => Promise.resolve().then(run) },
  })
})
afterEach(() => {
  for (const sync of copies) sync.close()
  copies.clear()
  vi.unstubAllGlobals()
})

function browser(files: NativeProjectFileVersion[], base?: NativeProjectCloudManifest, enabled = true) {
  let current: NativeWorkspaceProject = { id: projectId, name: '项目', cloudRevision: 1, filesEnabled: enabled, createdAt, updatedAt: createdAt }
  let currentFiles = files
  let known = base
  let membership: string | undefined = projectId
  const staged = new Set<string>()
  const close = new AbortController()
  const workspace = {
    userId: '42', closeSignal: close.signal, observe: vi.fn(() => () => {}),
    listProjects: vi.fn(async () => [current]),
    getProject: vi.fn(async () => current),
    getSession: vi.fn(async () => ({ id: conversationId, projectId: membership })),
    deleteProject: vi.fn(async (_id: string, _signal: AbortSignal, confirmDeletion: () => Promise<unknown>) => {
      await confirmDeletion()
      workspace.listProjects.mockResolvedValue([])
    }),
    applyCloudProjects: vi.fn(async ([account]: NativeWorkspaceProject[]) => {
      if (account) current = { ...current, ...account }
    }),
    applyCloudProjectMemberships: vi.fn(async (entries: { conversation_id: string; project_id: string | null }[]) => {
      const entry = entries.find(item => item.conversation_id === conversationId)
      if (entry) membership = entry.project_id ?? undefined
    }),
    pendingCloudProjectMemberships: vi.fn(async () => []),
    listProjectFiles: vi.fn(async () => currentFiles.slice()),
    projectFilesNeedSync: vi.fn(async () => false),
    cloudProjectFileBase: vi.fn(async () => known),
    readProjectFile: vi.fn(async () => new File(['x'], 'README.txt', { type: 'text/plain' })),
    prepareCloudProjectFiles: vi.fn(async (_id: string, files: NativeProjectCloudFile[]) =>
      new Set(files.filter(file => staged.has(file.version_id)).map(file => file.version_id))),
    stageCloudProjectFile: vi.fn(async (_id: string, file: NativeProjectCloudFile) => { staged.add(file.version_id) }),
    applyCloudProjectFiles: vi.fn(async (_id: string, expected: NativeProjectFileVersion[], remote: NativeProjectCloudManifest) => {
      if (expected.map(file => file.id).join() !== currentFiles.map(file => file.id).join()) throw new NativeWorkspaceConflictError()
      currentFiles = remote.files.map(localFile)
      known = remote
    }),
    acknowledgeCloudProjectFiles: vi.fn(async (_id: string, remote: NativeProjectCloudManifest, paths: Set<string>) => {
      known = { revision: remote.revision, files: [
        ...(known?.files.filter(file => !paths.has(file.path)) ?? []), ...remote.files.filter(file => paths.has(file.path)),
      ] }
    }),
  }
  const sync = createNativeProjectCloudSync(42, workspace as unknown as NativeWorkspace)
  copies.add(sync)
  return { sync, workspace, replaceFiles: (newFiles: NativeProjectFileVersion[]) => { currentFiles = newFiles }, close }
}

it('merges disjoint file edits and rejects divergent edits, including an unbased first opt-in', () => {
  expect(planProjectFileSync([localFile(changeA)], manifest(1, original), manifest(2, original, independent)))
    .toEqual([{ kind: 'write', file: localFile(changeA) }])
  expect(() => planProjectFileSync([localFile(changeA)], manifest(1, original), manifest(2, changeB))).toThrow('冲突')
  expect(() => planProjectFileSync([localFile(changeA)], undefined, manifest(1, changeB))).toThrow('冲突')
  expect(() => planProjectFileSync([localFile({ ...original, path: 'folder/note.txt' })], undefined,
    manifest(1, { ...changeB, path: 'folder' }))).toThrow('冲突')
  expect(planProjectFileSync([localFile(original)], manifest(1, original), manifest(2))).toEqual([])
  expect(planProjectFileSync([], manifest(1, original), manifest(1, original))).toEqual([{ kind: 'delete', path: original.path }])
})

it('syncs project metadata without reading or transferring files until the explicit opt-in', async () => {
  const { sync, workspace } = browser([localFile(original)], undefined, false)
  http.request.mockImplementation(async (url: string, init: RequestInit) => {
    if (url === endpoint) return { projects: [project(false)], memberships: [] }
    if (url === path) {
      expect(JSON.parse(String(init.body))).toEqual({ name: '项目', expected_revision: 1, files_enabled: true })
      return project(true, 2)
    }
    if (url === manifestPath && init.method === 'PUT') {
      const form = init.body as FormData
      expect(JSON.parse(String(form.get('manifest')))).toEqual({
        base_revision: 0, changes: [{ kind: 'write', ...original, field: 'file_0' }],
      })
      return manifest(1, original)
    }
    if (url === manifestPath) return manifest(0)
    throw new Error('unexpected route ' + url)
  })
  await sync.refresh()
  await sync.prepareRun(projectId, conversationId)
  expect(workspace.readProjectFile).not.toHaveBeenCalled()
  expect(http.request.mock.calls.every(([url]) => url === endpoint)).toBe(true)
  await sync.setFilesEnabled(projectId, true)
  expect(sync.getStatus(projectId)).toEqual({ state: 'ready' })
  expect(workspace.readProjectFile).toHaveBeenCalledWith(projectId, original.path, original.version_id, expect.any(AbortSignal))
  expect(workspace.acknowledgeCloudProjectFiles).toHaveBeenCalledWith(projectId, manifest(1, original), new Set([original.path]))
})

it('retains both edits on conflict and blocks a run before sending file bytes', async () => {
  const { sync, workspace } = browser([localFile(changeA)], manifest(1, original))
  http.request.mockImplementation(async (url: string) => url === endpoint
    ? { projects: [project(true)], memberships: [] } : manifest(2, changeB))

  await expect(sync.prepareRun(projectId, conversationId)).rejects.toThrow('冲突')
  expect(sync.getStatus(projectId)).toEqual({ state: 'conflict' })
  expect(workspace.applyCloudProjectFiles).not.toHaveBeenCalled()
  expect(workspace.readProjectFile).not.toHaveBeenCalled()
  expect(http.request.mock.calls.every(([, init]) => !init.method)).toBe(true)
})

it('uses verified cloud bytes only after an explicit conflict resolution and rejects new local edits', async () => {
  const { sync, workspace, replaceFiles } = browser([localFile(changeA)], manifest(1, original))
  http.request.mockImplementation(async (url: string) => url === endpoint
    ? { projects: [project(true)], memberships: [] } : manifest(2, changeB))
  const downloaded = new File(['b'], changeB.path, { type: changeB.mime })
  http.download.mockImplementationOnce(async () => {
    replaceFiles([localFile(changeA), localFile({ ...original, path: 'new.txt' })])
    return downloaded
  })

  await expect(sync.acceptCloudFiles(projectId)).rejects.toBeInstanceOf(NativeWorkspaceConflictError)
  expect((await workspace.listProjectFiles()).map(file => file.path)).toContain('new.txt')
  http.download.mockResolvedValue(downloaded)
  await sync.acceptCloudFiles(projectId)
  expect(http.download).toHaveBeenLastCalledWith(`${manifestPath}/${changeB.version_id}`, expect.objectContaining({
    versionId: changeB.version_id, bytes: changeB.bytes, sha256: changeB.sha256,
  }), expect.any(AbortSignal))
  expect((await workspace.listProjectFiles()).map(file => file.id)).toEqual([changeB.version_id])
})

it('does not start a project run when a second device has moved the conversation', async () => {
  const { sync, workspace } = browser([], manifest(0))
  http.request.mockResolvedValue({ projects: [project(true)], memberships: [{ conversation_id: conversationId, project_id: null, revision: 2 }] })
  await expect(sync.prepareRun(projectId, conversationId)).rejects.toThrow('另一设备移动')
  expect(workspace.applyCloudProjectFiles).not.toHaveBeenCalled()
  expect(http.request).toHaveBeenCalledTimes(1)
})

it('resumes a rate-limited restore without requesting the verified first file again', async () => {
  const { sync, workspace } = browser([], manifest(0))
  http.request.mockImplementation(async (url: string) => url === endpoint
    ? { projects: [project(true)], memberships: [] } : manifest(1, original, independent))
  http.download.mockResolvedValueOnce(new File(['x'], original.path))
    .mockRejectedValueOnce(Object.assign(new Error('Too many requests'), { status: 429 }))
    .mockResolvedValueOnce(new File(['y'], independent.path))

  await expect(sync.prepareRun(projectId, conversationId)).rejects.toThrow('Too many requests')
  expect(workspace.applyCloudProjectFiles).not.toHaveBeenCalled()
  expect((await workspace.listProjectFiles())).toEqual([])
  await sync.prepareRun(projectId, conversationId)
  expect(http.download.mock.calls.map(([url]) => url)).toEqual([
    `${manifestPath}/${original.version_id}`, `${manifestPath}/${independent.version_id}`, `${manifestPath}/${independent.version_id}`,
  ])
  expect((await workspace.listProjectFiles()).map(file => file.id)).toEqual([original.version_id, independent.version_id])
})

it('re-fetches the current manifest if a peer removes a file during hydration', async () => {
  const { sync, workspace } = browser([], manifest(0))
  let reads = 0
  http.request.mockImplementation(async (url: string) => url === endpoint
    ? { projects: [project(true)], memberships: [] } : (++reads === 1 ? manifest(1, original) : manifest(2, changeB)))
  http.download.mockRejectedValueOnce(Object.assign(new Error('version no longer exists'), {
    status: 404, reason: 'NATIVE_PROJECT_FILE_NOT_FOUND',
  })).mockResolvedValueOnce(new File(['current'], changeB.path))

  await sync.prepareRun(projectId, conversationId)
  expect(http.download.mock.calls.map(([url]) => url)).toEqual([
    `${manifestPath}/${original.version_id}`, `${manifestPath}/${changeB.version_id}`,
  ])
  expect((await workspace.listProjectFiles()).map(file => file.id)).toEqual([changeB.version_id])
})

it('registers only the preexisting project explicitly used by the current conversation', async () => {
  const { sync, workspace } = browser([localFile(original)], undefined, false)
  const legacy = { id: projectId, name: '浏览器项目', createdAt, updatedAt: createdAt }
  workspace.listProjects.mockResolvedValue([legacy])
  workspace.getProject.mockResolvedValueOnce(legacy)
  http.request.mockImplementation(async (url: string, init: RequestInit) => {
    if (url === endpoint) return { projects: [], memberships: [] }
    expect(JSON.parse(String(init.body))).toEqual({ name: '浏览器项目', expected_revision: 0, files_enabled: false })
    return { ...project(false), name: '浏览器项目' }
  })

  await sync.refresh()
  expect(http.request).toHaveBeenCalledTimes(1)
  await sync.prepareRun(projectId, conversationId)
  expect(http.request.mock.calls.map(([url]) => url)).toEqual([endpoint, endpoint, path])
  expect(workspace.readProjectFile).not.toHaveBeenCalled()
})

it('sends the confirmed project revision before removing the local project', async () => {
  const { sync, workspace } = browser([])
  http.request.mockResolvedValue({ deleted: true, conversation_ids: [conversationId], kept_files: true })

  await sync.deleteProject(projectId, 1, true)

  expect(http.request).toHaveBeenCalledWith(path, expect.objectContaining({
    method: 'DELETE', body: JSON.stringify({ expected_revision: 1, keep_files: true }),
  }))
  expect(workspace.deleteProject).toHaveBeenCalledWith(projectId, expect.any(AbortSignal), expect.any(Function))
  expect(await workspace.listProjects()).toEqual([])
})

it('removes a known cloud project missing from the catalog and preserves local-only projects', async () => {
  const { sync, workspace } = browser([])
  const localOnly = { id: crypto.randomUUID(), name: '本机项目', createdAt, updatedAt: createdAt }
  workspace.listProjects.mockResolvedValueOnce([
    { id: projectId, name: '云端项目', cloudRevision: 1, createdAt, updatedAt: createdAt },
    localOnly,
  ])
  workspace.deleteProject.mockImplementation(async (_id, _signal, confirmDeletion) => {
    expect(await confirmDeletion()).toEqual({ conversationIds: [conversationId], keepFiles: true })
    workspace.listProjects.mockResolvedValue([localOnly])
  })
  http.request.mockResolvedValueOnce({ projects: [], memberships: [] })
    .mockResolvedValueOnce({ deleted: true, conversation_ids: [conversationId], kept_files: true })

  expect(await sync.refresh()).toEqual([localOnly])
  expect(workspace.deleteProject).toHaveBeenCalledOnce()
  expect(workspace.deleteProject).toHaveBeenCalledWith(projectId, expect.any(AbortSignal), expect.any(Function))
  expect(http.request).toHaveBeenLastCalledWith(path + '/deletion', { signal: expect.any(AbortSignal) })
})

it('preserves local files and refreshes the project after a stale delete request', async () => {
  const { sync, workspace } = browser([localFile(original)])
  http.request
    .mockRejectedValueOnce(Object.assign(new Error('Conflict'), { status: 409, reason: 'NATIVE_PROJECT_CONFLICT' }))
    .mockResolvedValueOnce({ projects: [project(true, 2)], memberships: [] })

  await expect(sync.deleteProject(projectId, 1, false)).rejects.toThrow('Conflict')
  expect(http.request.mock.calls.map(([url]) => url)).toEqual([path, endpoint])
  expect(await workspace.listProjectFiles()).toEqual([localFile(original)])
  expect((await workspace.listProjects())[0]?.cloudRevision).toBe(2)
})

it('never treats an empty catalog as confirmation to delete a conversation', async () => {
  const { sync, workspace } = browser([])
  http.request.mockResolvedValueOnce({ projects: [], memberships: [] })
    .mockRejectedValueOnce(Object.assign(new Error('Not found'), { status: 404 }))

  expect((await sync.refresh()).map(item => item.id)).toEqual([projectId])
  expect(http.request).toHaveBeenLastCalledWith(path + '/deletion', { signal: expect.any(AbortSignal) })
  expect(await workspace.getSession()).toMatchObject({ projectId })
})
