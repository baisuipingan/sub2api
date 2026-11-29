import {
  openDatabase, readKeys, readRecord, readRecords, runTransaction,
  type CheckpointRecord, type FileResourceRecord, type FileVersionRecord,
  type ReceiptRecord, type Store,
} from './database'
import { deleteBytes, pruneVersions, publicVersion, readVerifiedBytes, safeFileName, sessionReferences, sha256, stageFile, verifyBytes } from './files'
import {
  NativeWorkspaceBusyError, NativeWorkspaceConflictError,
  type NativeCloudUpload, type NativeFileCommit, type NativeFileInput, type NativeFileSync,
  type NativeFileVersion, type NativeLegacyProgress, type NativeProgressCommit, type NativeSession, type NativeWorkspaceChange,
} from './types'

export * from './types'

const fileStores: Store[] = ['resources', 'versions', 'references', 'sync', 'fileBytes']
const legacyVersionPattern = /^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/

type SessionRecord = NativeSession & { legacy?: { state: 'staging' } | { state: 'imported'; record: unknown } }
type FileSyncRecord = Omit<NativeFileSync, 'status'> & { status: NativeFileSync['status'] | 'cancelled' }

function activeSync(record: FileSyncRecord): record is NativeFileSync {
  return record.status !== 'cancelled'
}

function publicSession({ legacy: _, ...session }: SessionRecord): NativeSession {
  return session
}

export interface NativeSessionLease {
  readonly id: string
  readonly signal: AbortSignal
  loadCheckpoint<T>(): Promise<T | undefined>
  saveCheckpoint<T>(value: T): Promise<void>
  getReceipt<T>(operationId: string): Promise<T | undefined>
  saveReceipt<T>(operationId: string, value: T): Promise<void>
  getRemoteRequest<T>(operationId: string): Promise<T | undefined>
  saveRemoteRequest<T>(operationId: string, value: T): Promise<void>
  listRemoteRequests(): Promise<Array<{ id: string; value: unknown }>>
  commitProgress(progress: NativeProgressCommit): Promise<void>
  commitFile(input: NativeFileCommit): Promise<NativeFileVersion>
  attachFile(versionId: string): Promise<void>
  attachLegacyFile(versionId: string): Promise<NativeFileVersion | undefined>
  detachFile(versionId: string): Promise<void>
  listFiles(): Promise<NativeFileVersion[]>
  readFile(versionId: string): Promise<File>
}

export async function openNativeWorkspace(userId: string | number): Promise<NativeWorkspace> {
  const account = String(userId)
  if (!/^[1-9][0-9]{0,19}$/.test(account) || (typeof userId === 'number' && !Number.isSafeInteger(userId))) {
    throw new Error('打开工作区前请先登录')
  }
  if (!globalThis.indexedDB || !globalThis.navigator?.locks || !globalThis.crypto?.subtle) {
    throw new Error('当前浏览器不支持本机工作区所需的存储能力')
  }
  const namespace = `hahacode-native-workspace-${account}`
  // Some embedded browsers expose OPFS but deny its root at runtime. IndexedDB
  // can atomically store the same immutable bytes with metadata in that case.
  let directory: FileSystemDirectoryHandle | undefined
  if (typeof FileSystemFileHandle !== 'undefined' && 'createWritable' in FileSystemFileHandle.prototype && navigator.storage?.getDirectory) {
    try {
      const root = await navigator.storage.getDirectory()
      directory = await root.getDirectoryHandle(namespace, { create: true })
    } catch { /* Use the IndexedDB blob store. */ }
  }
  const database = await openDatabase(namespace)
  const workspace = new NativeWorkspace(database, directory, namespace, account)
  database.onversionchange = () => workspace.close()
  void workspace.collectGarbage().catch(() => {})
  return workspace
}

export class NativeWorkspace {
  private readonly lifetime = new AbortController()
  private readonly listeners = new Set<(event: NativeWorkspaceChange) => void>()
  private readonly changes?: BroadcastChannel

  constructor(
    private readonly db: IDBDatabase,
    private readonly directory: FileSystemDirectoryHandle | undefined,
    private readonly namespace: string,
    readonly userId: string,
  ) {
    if (typeof BroadcastChannel !== 'undefined') {
      this.changes = new BroadcastChannel(namespace)
      this.changes.onmessage = event => this.emit(event.data as NativeWorkspaceChange, false)
    }
  }

  observe(listener: (event: NativeWorkspaceChange) => void): () => void {
    this.lifetime.signal.throwIfAborted()
    this.listeners.add(listener)
    return () => this.listeners.delete(listener)
  }

  close(): void {
    this.lifetime.abort()
    this.listeners.clear()
    this.changes?.close()
    this.db.close()
  }

  async createSession(title: string, id: string = crypto.randomUUID()): Promise<NativeSession> {
    const session = await this.tx(['sessions', 'retiredSessions'], 'readwrite', async tx => {
      if (await readRecord(tx.objectStore('retiredSessions'), id)) throw new Error('此会话已删除')
      const sessions = tx.objectStore('sessions')
      const existing = await readRecord<SessionRecord>(sessions, id)
      if (existing?.legacy?.state === 'staging') throw new NativeWorkspaceBusyError()
      if (existing) return publicSession(existing)
      const now = new Date().toISOString()
      const created = { id, title, createdAt: now, updatedAt: now }
      sessions.add(created)
      return created
    })
    this.emit({ type: 'session', sessionId: id })
    return session
  }

  listSessions(): Promise<NativeSession[]> {
    return this.tx(['sessions'], 'readonly', async tx => {
      const sessions = await readRecords<SessionRecord>(tx.objectStore('sessions'))
      return sessions.filter(session => session.legacy?.state !== 'staging').map(publicSession)
        .sort((a, b) => b.updatedAt.localeCompare(a.updatedAt) || b.id.localeCompare(a.id))
    })
  }

  async getSession(sessionId: string): Promise<NativeSession | undefined> {
    const session = await this.tx(['sessions'], 'readonly', tx => readRecord<SessionRecord>(tx.objectStore('sessions'), sessionId))
    return session && session.legacy?.state !== 'staging' ? publicSession(session) : undefined
  }

  async renameSession(sessionId: string, title: string): Promise<NativeSession> {
    const session = await this.tx(['sessions'], 'readwrite', async tx => {
      const current = await this.requireSession(tx, sessionId)
      if (current.legacy?.state === 'staging') throw new NativeWorkspaceBusyError()
      const changed = { ...current, title, updatedAt: new Date().toISOString() }
      tx.objectStore('sessions').put(changed)
      return publicSession(changed)
    })
    this.emit({ type: 'session', sessionId })
    return session
  }

  async withSession<T>(sessionId: string, work: (lease: NativeSessionLease) => Promise<T>, signal?: AbortSignal): Promise<T> {
    return this.withSessionLock(sessionId, async locked => {
      if (!await this.getSession(sessionId)) throw new Error('会话已删除或不存在')
      locked.throwIfAborted()
      return work(this.lease(sessionId, locked))
    }, signal)
  }

  async deleteSession(sessionId: string, beforeDelete?: (lease: NativeSessionLease) => Promise<void>): Promise<void> {
    await this.withSessionLock(sessionId, async signal => {
      if (beforeDelete && await this.getSession(sessionId)) await beforeDelete(this.lease(sessionId, signal))
      await this.releaseSession(sessionId, true, signal)
    })
    this.emit({ type: 'deleted', sessionId })
    this.emit({ type: 'files' })
  }

  async getLegacyImport<T>(sessionId: string): Promise<{ session: NativeSession; record: T } | undefined> {
    const session = await this.tx(['sessions'], 'readonly', tx => readRecord<SessionRecord>(tx.objectStore('sessions'), sessionId))
    if (session?.legacy?.state === 'imported') return { session: publicSession(session), record: session.legacy.record as T }
  }

  async importLegacySession<T>(
    source: NativeSession,
    prepare: (lease: NativeSessionLease) => Promise<NativeLegacyProgress<T>>,
    signal?: AbortSignal,
  ): Promise<{ session: NativeSession; record: T; reused: boolean }> {
    return this.withSessionLock(source.id, async locked => {
      const sessions = await this.tx(['sessions', 'retiredSessions'], 'readwrite', async tx => {
        if (await readRecord(tx.objectStore('retiredSessions'), source.id)) throw new Error('此会话的本机副本已删除')
        const store = tx.objectStore('sessions')
        const existing = await readRecord<SessionRecord>(store, source.id)
        if (existing && !existing.legacy) throw new Error('存在同 ID 的本机工作台会话')
        if (!existing) store.add({ ...source, legacy: { state: 'staging' } })
        return existing
      })
      if (sessions?.legacy?.state === 'imported') {
        return { session: publicSession(sessions), record: sessions.legacy.record as T, reused: true }
      }

      try {
        const imported = await prepare(this.lease(source.id, locked))
        locked.throwIfAborted()
        await this.tx(['sessions', 'checkpoints'], 'readwrite', async tx => {
          tx.objectStore('checkpoints').put({ sessionId: source.id, value: imported.checkpoint })
          tx.objectStore('sessions').put({ ...source, legacy: { state: 'imported', record: imported.record } })
        })
        this.emit({ type: 'session', sessionId: source.id })
        this.emit({ type: 'files', sessionId: source.id })
        return { session: source, record: imported.record, reused: false }
      } catch (error) {
        if (!this.lifetime.signal.aborted) await this.releaseSession(source.id, false, this.lifetime.signal)
        throw error
      }
    }, signal)
  }

  private releaseSession(sessionId: string, retire: boolean, signal: AbortSignal): Promise<void> {
    return this.withFiles('exclusive', signal, async () => {
      const removed = await this.tx(['sessions', 'retiredSessions', 'checkpoints', 'receipts', ...fileStores], 'readwrite', async tx => {
        if (!await readRecord(tx.objectStore('sessions'), sessionId)) return []
        const versions = tx.objectStore('versions')
        const affected = new Set<string>()
        for (const version of await readRecords<FileVersionRecord>(versions.index('owner'), sessionId)) {
          affected.add(version.resourceId)
          const released = { ...version }
          delete released.ownerSessionId
          versions.put(released)
        }
        for (const reference of await sessionReferences(tx, sessionId)) {
          const version = await readRecord<FileVersionRecord>(versions, reference.versionId)
          if (version) affected.add(version.resourceId)
          tx.objectStore('references').delete([sessionId, reference.versionId])
        }
        const receipts = tx.objectStore('receipts')
        for (const key of await readKeys(receipts.index('session'), sessionId)) receipts.delete(key)
        tx.objectStore('checkpoints').delete(sessionId)
        tx.objectStore('sessions').delete(sessionId)
        if (retire) tx.objectStore('retiredSessions').put({ id: sessionId })
        return pruneVersions(tx, affected)
      })
      await deleteBytes(this.directory, removed)
    })
  }

  async loadCheckpoint<T>(sessionId: string): Promise<T | undefined> {
    const record = await this.tx(['checkpoints'], 'readonly', tx =>
      readRecord<CheckpointRecord>(tx.objectStore('checkpoints'), sessionId))
    return record?.value as T | undefined
  }

  async getFileVersion(versionId: string): Promise<NativeFileVersion | undefined> {
    const version = await this.tx(['versions'], 'readonly', tx => readRecord<FileVersionRecord>(tx.objectStore('versions'), versionId))
    return version && publicVersion(version)
  }

  listVersions(resourceId: string): Promise<NativeFileVersion[]> {
    return this.tx(['versions'], 'readonly', async tx => {
      const versions = await readRecords<FileVersionRecord>(tx.objectStore('versions').index('resource'), resourceId)
      return versions.map(publicVersion).sort((a, b) => b.createdAt.localeCompare(a.createdAt))
    })
  }

  listFiles(sessionId?: string): Promise<NativeFileVersion[]> {
    return this.tx(['sessions', ...fileStores], 'readonly', async tx => {
      const versions = tx.objectStore('versions')
      const keys = sessionId === undefined
        ? (await readRecords<FileResourceRecord>(tx.objectStore('resources'))).map(resource => resource.head)
        : (await sessionReferences(tx, sessionId)).map(reference => reference.versionId)
      const files = await Promise.all(keys.map(key => readRecord<FileVersionRecord>(versions, key)))
      const visible: NativeFileVersion[] = []
      for (const file of files) {
        if (!file) continue
        if (sessionId === undefined && !await this.visibleFile(tx, file)) continue
        visible.push(publicVersion(file))
      }
      return visible.sort((a, b) => b.createdAt.localeCompare(a.createdAt))
    })
  }

  async listLibraryFiles(): Promise<NativeFileVersion[]> {
    const versions = await this.tx(['versions'], 'readonly', tx => readRecords<FileVersionRecord>(tx.objectStore('versions')))
    return versions.filter(version => version.inLibrary).map(publicVersion).sort((a, b) => b.createdAt.localeCompare(a.createdAt))
  }

  readFile(versionId: string, signal = this.lifetime.signal): Promise<File> {
    return this.withFiles('shared', signal, async () => {
      const file = await this.fileBytes(versionId)
      signal.throwIfAborted()
      this.lifetime.signal.throwIfAborted()
      return file
    })
  }

  importFile(input: NativeFileInput): Promise<NativeFileVersion> {
    return this.commitFile({ source: 'upload', ...input }, this.lifetime.signal)
  }

  async saveToLibrary(versionId: string): Promise<void> {
    await this.tx(['versions'], 'readwrite', async tx => {
      const version = await this.requireVersion(tx, versionId)
      tx.objectStore('versions').put({ ...version, inLibrary: true })
    })
    this.emit({ type: 'files' })
  }

  async removeFromLibrary(versionId: string): Promise<void> {
    await this.withFiles('exclusive', this.lifetime.signal, async () => {
      const removed = await this.tx(fileStores, 'readwrite', async tx => {
        const version = await this.requireVersion(tx, versionId)
        const sync = await readRecord<NativeFileSync>(tx.objectStore('sync'), versionId)
        if (sync?.status === 'pending') throw new Error('请先完成此文件的待同步操作')
        tx.objectStore('versions').put({ ...version, inLibrary: false })
        return pruneVersions(tx, new Set([version.resourceId]))
      })
      await deleteBytes(this.directory, removed)
    })
    this.emit({ type: 'files' })
  }

  async queueFileSync(versionId: string): Promise<NativeFileSync> {
    const entry = await this.tx(['versions', 'sync'], 'readwrite', async tx => {
      const version = await this.requireVersion(tx, versionId)
      tx.objectStore('versions').put({ ...version, inLibrary: true })
      const sync = tx.objectStore('sync')
      const current = await readRecord<FileSyncRecord>(sync, versionId)
      if (current && activeSync(current)) return current
      const pending: NativeFileSync = {
        versionId, status: 'pending', operationId: current?.operationId || `hahacode-browser:${crypto.randomUUID()}`,
      }
      sync.put(pending)
      return pending
    })
    this.emit({ type: 'files' })
    return entry
  }

  listFileSync(): Promise<NativeFileSync[]> {
    return this.tx(['sync'], 'readonly', async tx =>
      (await readRecords<FileSyncRecord>(tx.objectStore('sync'))).filter(activeSync))
  }

  async cancelFileSync(versionId: string): Promise<void> {
    const signal = this.lifetime.signal
    signal.throwIfAborted()
    await navigator.locks.request(`${this.namespace}:cloud`, { signal }, async () => {
      await this.tx(['sync'], 'readwrite', async tx => {
        const store = tx.objectStore('sync')
        const state = await readRecord<FileSyncRecord>(store, versionId)
        if (state?.status === 'pending') store.put({ ...state, status: 'cancelled' })
      })
    })
    this.emit({ type: 'files' })
  }

  async deleteCloudFile(
    resourceId: string,
    remove: (resourceId: string, signal: AbortSignal) => Promise<void>,
    signal?: AbortSignal,
  ): Promise<void> {
    const scope = this.scope(signal)
    try {
      await navigator.locks.request(`${this.namespace}:cloud`, { signal: scope.signal }, async () => {
        scope.signal.throwIfAborted()
        await remove(resourceId, scope.signal)
        scope.signal.throwIfAborted()
        await this.tx(['sync', 'versions'], 'readwrite', async tx => {
          const store = tx.objectStore('sync')
          const versions = tx.objectStore('versions')
          for (const current of await readRecords<FileSyncRecord>(store)) {
            if (current.cloud?.resourceId === resourceId) store.delete(current.versionId)
          }
          for (const version of await readRecords<FileVersionRecord>(versions)) {
            if (version.legacy?.resourceId !== resourceId) continue
            const updated = { ...version }
            delete updated.legacy
            versions.put(updated)
          }
        })
      })
    } finally {
      scope.close()
    }
    this.emit({ type: 'files' })
  }

  async syncFile(versionId: string, upload: NativeCloudUpload, signal?: AbortSignal): Promise<NativeFileSync> {
    const scope = this.scope(signal)
    try {
      return await navigator.locks.request(`${this.namespace}:cloud`, { signal: scope.signal }, async () => {
        scope.signal.throwIfAborted()
        const pending = await this.tx(['sync'], 'readonly', tx => readRecord<FileSyncRecord>(tx.objectStore('sync'), versionId))
        if (!pending || !activeSync(pending)) throw new Error('请先选择要同步的文件')
        if (pending.status === 'synced') return pending
        const version = await this.getFileVersion(versionId)
        if (!version) throw new Error('文件版本已删除或不存在')
        const file = await this.readFile(versionId, scope.signal)
        scope.signal.throwIfAborted()
        const cloud = await upload(file, pending.operationId || `hahacode-browser:${versionId}`, scope.signal)
        if (cloud.bytes !== version.bytes || cloud.sha256 !== version.sha256 || !cloud.resourceId || !cloud.versionId) {
          throw new Error('云端文件内容校验失败')
        }
        scope.signal.throwIfAborted()
        const completed: NativeFileSync = { ...pending, status: 'synced', cloud }
        await this.tx(['sync'], 'readwrite', async tx => { tx.objectStore('sync').put(completed) })
        this.emit({ type: 'files' })
        return completed
      })
    } finally {
      scope.close()
    }
  }

  collectGarbage(): Promise<void> {
    return this.withFiles('exclusive', this.lifetime.signal, async () => {
      const directory = this.directory as FileSystemDirectoryHandle & { keys(): AsyncIterableIterator<string> }
      if (!directory?.keys) return
      const persisted = new Set(await this.tx(['versions'], 'readonly', tx => readKeys(tx.objectStore('versions'))))
      const orphans: string[] = []
      for await (const id of directory.keys()) {
        this.lifetime.signal.throwIfAborted()
        if (!persisted.has(id)) orphans.push(id)
      }
      await deleteBytes(directory, orphans)
    })
  }

  private lease(sessionId: string, signal: AbortSignal): NativeSessionLease {
    const read = <T>(kind: ReceiptRecord['kind'], id: string) => this.readReceipt<T>(sessionId, kind, id, signal)
    const commit = (progress: NativeProgressCommit) => this.commitProgress(sessionId, progress, signal)
    return {
      id: sessionId, signal,
      loadCheckpoint: <T>() => { signal.throwIfAborted(); return this.loadCheckpoint<T>(sessionId) },
      saveCheckpoint: value => commit({ checkpoint: value }),
      getReceipt: id => read('tool', id),
      saveReceipt: (id, value) => commit({ receipts: [{ id, value }] }),
      getRemoteRequest: id => read('remote', id),
      saveRemoteRequest: (id, value) => commit({ remoteRequests: [{ id, value }] }),
      listRemoteRequests: async () => {
        signal.throwIfAborted()
        const records = await this.tx(['receipts'], 'readonly', tx =>
          readRecords<ReceiptRecord>(tx.objectStore('receipts').index('session'), sessionId))
        return records.filter(record => record.kind === 'remote').map(({ id, value }) => ({ id, value }))
      },
      commitProgress: commit,
      commitFile: input => this.commitFile(input, signal, sessionId),
      attachFile: async versionId => { await this.setReference(sessionId, versionId, true, signal) },
      attachLegacyFile: versionId => this.setReference(sessionId, versionId, true, signal, true),
      detachFile: async versionId => { await this.setReference(sessionId, versionId, false, signal) },
      listFiles: () => { signal.throwIfAborted(); return this.listFiles(sessionId) },
      readFile: versionId => this.readFile(versionId, signal),
    }
  }

  private async readReceipt<T>(sessionId: string, kind: ReceiptRecord['kind'], id: string, signal: AbortSignal): Promise<T | undefined> {
    signal.throwIfAborted()
    const receipt = await this.tx(['receipts'], 'readonly', tx => readRecord<ReceiptRecord>(tx.objectStore('receipts'), [sessionId, kind, id]))
    return receipt?.value as T | undefined
  }

  private async commitProgress(sessionId: string, progress: NativeProgressCommit, signal: AbortSignal): Promise<void> {
    signal.throwIfAborted()
    await this.tx(['sessions', 'checkpoints', 'receipts'], 'readwrite', async tx => {
      const session = await this.requireSession(tx, sessionId)
      if ('checkpoint' in progress) this.putCheckpoint(tx, session, progress.checkpoint)
      for (const receipt of progress.receipts ?? []) await this.putReceipt(tx, sessionId, 'tool', receipt.id, receipt.value)
      for (const request of progress.remoteRequests ?? []) await this.putReceipt(tx, sessionId, 'remote', request.id, request.value)
      signal.throwIfAborted()
    })
    this.emit({ type: 'checkpoint', sessionId })
  }

  private async commitFile(input: NativeFileCommit, signal: AbortSignal, sessionId?: string): Promise<NativeFileVersion> {
    return this.withFiles('exclusive', signal, async () => {
      const name = safeFileName(input.name)
      if (input.legacy && (!sessionId || !legacyVersionPattern.test(input.legacy.versionId))) throw new Error('旧文件版本标识有误')
      const content = await input.blob.arrayBuffer()
      const checksum = await sha256(content)
      signal.throwIfAborted()
      const existing = await this.tx(['receipts', 'resources', 'versions'], 'readonly', async tx => {
        if (sessionId && input.operation) {
          const receipt = await readRecord<ReceiptRecord>(tx.objectStore('receipts'), [sessionId, 'tool', input.operation.id])
          if (receipt?.fileVersionId) {
            const version = await this.requireVersion(tx, receipt.fileVersionId)
            if (version.name !== name || version.sha256 !== checksum || version.mime !== input.blob.type ||
                version.parentVersionId !== input.parentVersionId || (input.resourceId && version.resourceId !== input.resourceId)) {
              throw new NativeWorkspaceConflictError()
            }
            return publicVersion(version)
          }
        }
        if (input.legacy) {
          const imported = await readRecord<FileVersionRecord>(tx.objectStore('versions'), input.legacy.versionId)
          if (imported && (imported.legacy?.resourceId !== input.legacy.resourceId || imported.sha256 !== checksum)) {
            throw new NativeWorkspaceConflictError()
          }
          if (imported) return publicVersion(imported)
        }
        if (input.resourceId || input.parentVersionId) {
          if (!input.resourceId || !input.parentVersionId) throw new NativeWorkspaceConflictError()
          const resource = await readRecord<FileResourceRecord>(tx.objectStore('resources'), input.resourceId)
          if (resource?.head !== input.parentVersionId) throw new NativeWorkspaceConflictError()
        }
      })
      if (existing) {
        if (sessionId && input.legacy) await this.tx(['sessions', 'references'], 'readwrite', async tx => {
          await this.requireSession(tx, sessionId)
          signal.throwIfAborted()
          tx.objectStore('references').put({ sessionId, versionId: existing.id })
        })
        return existing
      }

      const version: FileVersionRecord = {
        id: input.legacy?.versionId ?? crypto.randomUUID(), resourceId: input.resourceId ?? crypto.randomUUID(), parentVersionId: input.parentVersionId,
        name, mime: input.blob.type, bytes: input.blob.size, sha256: checksum,
        source: input.source ?? 'generated', createdAt: new Date().toISOString(),
        inLibrary: sessionId === undefined, ownerSessionId: sessionId, legacy: input.legacy,
      }
      const published = publicVersion(version)
      try {
        if (this.directory) await stageFile(this.directory, version, input.blob, signal)
        signal.throwIfAborted()
        await this.tx(['sessions', 'checkpoints', 'receipts', ...fileStores], 'readwrite', async tx => {
          tx.objectStore('versions').add(version)
          tx.objectStore('resources').put({ id: version.resourceId, head: version.id })
          if (!this.directory) tx.objectStore('fileBytes').add(content, version.id)
          if (sessionId !== undefined) {
            const session = await this.requireSession(tx, sessionId)
            tx.objectStore('references').put({ sessionId, versionId: version.id })
            if ('checkpoint' in input) this.putCheckpoint(tx, session, input.checkpoint)
            if (input.operation) {
              const value = 'receipt' in input.operation ? input.operation.receipt(published) : input.operation.value
              await this.putReceipt(tx, sessionId, 'tool', input.operation.id, value, version.id)
            }
          }
          signal.throwIfAborted()
        })
      } catch (error) {
        await deleteBytes(this.directory, [version.id])
        throw error
      }
      this.emit({ type: 'files', sessionId })
      if (sessionId && 'checkpoint' in input) this.emit({ type: 'checkpoint', sessionId })
      return published
    })
  }

  private async setReference(sessionId: string, versionId: string, attach: boolean, signal: AbortSignal, legacy = false): Promise<NativeFileVersion | undefined> {
    const file = await this.withFiles('exclusive', signal, async () => {
      const change = await this.tx(['sessions', ...fileStores], 'readwrite', async tx => {
        await this.requireSession(tx, sessionId)
        const version = legacy
          ? await readRecord<FileVersionRecord>(tx.objectStore('versions'), versionId)
          : await this.requireVersion(tx, versionId)
        if (!version || (legacy && !version.legacy)) return
        const references = tx.objectStore('references')
        if (attach) references.put({ sessionId, versionId })
        else references.delete([sessionId, versionId])
        const deleted = attach ? [] : await pruneVersions(tx, new Set([version.resourceId]))
        signal.throwIfAborted()
        return { version: publicVersion(version), deleted }
      })
      if (!change) return
      await deleteBytes(this.directory, change.deleted)
      return change.version
    })
    if (file) this.emit({ type: 'files', sessionId })
    return file
  }

  private async visibleFile(tx: IDBTransaction, file: FileVersionRecord): Promise<boolean> {
    if (file.inLibrary || !file.ownerSessionId) return true
    const sessions = tx.objectStore('sessions')
    if ((await readRecord<SessionRecord>(sessions, file.ownerSessionId))?.legacy?.state !== 'staging') return true
    for (const key of await readKeys(tx.objectStore('references').index('version'), file.id)) {
      const [sessionId] = key as string[]
      if ((await readRecord<SessionRecord>(sessions, sessionId))?.legacy?.state !== 'staging') return true
    }
    return false
  }

  private async fileBytes(versionId: string): Promise<File> {
    const { version, storedBytes } = await this.tx(['versions', 'fileBytes'], 'readonly', async tx => ({
      version: await this.requireVersion(tx, versionId),
      storedBytes: await readRecord<ArrayBuffer>(tx.objectStore('fileBytes'), versionId),
    }))
    let bytes: ArrayBuffer
    if (storedBytes) {
      bytes = storedBytes
      await verifyBytes(bytes, version)
    } else if (this.directory) {
      bytes = await readVerifiedBytes(this.directory, version)
    } else {
      throw new Error('当前浏览器无法访问这个文件的本机存储')
    }
    return new File([bytes], version.name, { type: version.mime, lastModified: Date.parse(version.createdAt) })
  }

  private putCheckpoint(tx: IDBTransaction, session: NativeSession, value: unknown): void {
    tx.objectStore('checkpoints').put({ sessionId: session.id, value })
    tx.objectStore('sessions').put({ ...session, updatedAt: new Date().toISOString() })
  }

  private async putReceipt(tx: IDBTransaction, sessionId: string, kind: ReceiptRecord['kind'], id: string, value: unknown, fileVersionId?: string): Promise<void> {
    const store = tx.objectStore('receipts')
    const existing = await readRecord<ReceiptRecord>(store, [sessionId, kind, id])
    store.put({ sessionId, kind, id, value, fileVersionId: fileVersionId ?? existing?.fileVersionId })
  }

  private async requireSession(tx: IDBTransaction, id: string): Promise<SessionRecord> {
    const session = await readRecord<SessionRecord>(tx.objectStore('sessions'), id)
    if (!session) throw new Error('会话已删除或不存在')
    return session
  }

  private async requireVersion(tx: IDBTransaction, id: string): Promise<FileVersionRecord> {
    const version = await readRecord<FileVersionRecord>(tx.objectStore('versions'), id)
    if (!version) throw new Error('文件版本已删除或不存在')
    return version
  }

  private async withSessionLock<T>(sessionId: string, work: (signal: AbortSignal) => Promise<T>, signal?: AbortSignal): Promise<T> {
    const scope = this.scope(signal)
    try {
      scope.signal.throwIfAborted()
      return await navigator.locks.request(`${this.namespace}:session:${sessionId}`, { ifAvailable: true }, async lock => {
        scope.signal.throwIfAborted()
        if (!lock) throw new NativeWorkspaceBusyError()
        try {
          return await work(scope.signal)
        } finally {
          scope.close()
        }
      })
    } finally {
      scope.close()
    }
  }

  private withFiles<T>(mode: LockMode, signal: AbortSignal, work: () => Promise<T>): Promise<T> {
    this.lifetime.signal.throwIfAborted()
    signal.throwIfAborted()
    return navigator.locks.request(`${this.namespace}:files`, { mode, signal }, () => {
      this.lifetime.signal.throwIfAborted()
      signal.throwIfAborted()
      return work()
    })
  }

  private scope(signal?: AbortSignal): { signal: AbortSignal; close: () => void } {
    const own = new AbortController()
    const sources = [this.lifetime.signal, ...(signal ? [signal] : [])]
    const listeners = sources.map(source => {
      const abort = () => own.abort(source.reason)
      if (source.aborted) abort()
      else source.addEventListener('abort', abort, { once: true })
      return () => source.removeEventListener('abort', abort)
    })
    return { signal: own.signal, close: () => { listeners.forEach(remove => remove()); own.abort() } }
  }

  private tx<T>(stores: Store[], mode: IDBTransactionMode, work: (tx: IDBTransaction) => Promise<T>): Promise<T> {
    this.lifetime.signal.throwIfAborted()
    return runTransaction(this.db, stores, mode, async tx => {
      const result = await work(tx)
      this.lifetime.signal.throwIfAborted()
      return result
    })
  }

  private emit(event: NativeWorkspaceChange, broadcast = true): void {
    if (this.lifetime.signal.aborted) return
    if (broadcast) this.changes?.postMessage(event)
    for (const listener of this.listeners) {
      // A view update cannot roll back an already committed transaction.
      try { listener(event) } catch (error) { console.error(error) }
    }
  }
}
