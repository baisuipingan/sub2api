import {
  nativeWorkspaceMarkerPrefix, openDatabase, readKeys, readRecord, readRecords, runTransaction,
  type CheckpointRecord, type FileResourceRecord, type FileVersionRecord,
  type ReceiptRecord, type RunEventRecord, type Store,
} from './database'
import { deleteBytes, pruneVersions, publicVersion, readVerifiedBytes, safeFileName, sessionReferences, sha256, stageFile, verifyBytes } from './files'
import { completedConversationTurn, conversationTitle, type NativeConversationBase, type NativeConversationChange,
  type NativeConversationFile, type NativeConversationMutation, type NativeConversationRecord,
  type NativeConversationTurn, type NativeStoredChange, type NativeStoredConversation, type NativeSyncedConversation } from './conversationRecord'
import type { NativeCheckPoint, NativeRunJournal, NativeRunUpdate } from '../protocol'
import { appendRunBoundaries, readRunEventPage, runEventPageSize } from '../runJournal'
import { combineNativeSignals } from '../abort'
import { settleNativeGoalTurn, startNativeGoalTurn, updateNativeGoal, type NativeGoalChange, type NativeWorkspaceGoal } from './goal'
import type { NativeCloudResource } from './cloud'
import { assertProjectFileTree, nativeProjectName, normalizeNativeProjectPath, normalizeProjectFileChanges, projectCatalogScope,
  projectCloudManifestKey, projectFileStageScope, projectMembershipKey,
  projectFileHeadKey, projectFileScope, publicProjectVersion, putNativeProject, readNativeProject, readProjectFileHeads,
  type NativeProjectCloudFile, type NativeProjectCloudManifest, type NativeProjectCloudMembership, type NativeProjectDeletion,
  type NativeProjectRecord, type NativeProjectUpdate, type NativeWorkspaceProject, type ProjectFileHead, type ProjectMembershipRecord } from './project'
import {
  compareTimestampDesc, NativeProjectFilesBusyError, NativeWorkspaceBusyError, NativeWorkspaceConflictError,
  type NativeCloudFile, type NativeCloudUpload, type NativeCompletedTurn, type NativeFileCommit, type NativeFileInput, type NativeFileSync,
  type NativeFilePatch, type NativeFileVersion, type NativeProgressCommit, type NativeProjectFileChange, type NativeProjectFileVersion,
  type NativeSession, type NativeTurnDelivery, type NativeWorkspaceChange,
} from './types'

export * from './types'
export { normalizeNativeProjectPath, projectFileMaximumBytes, projectChangeMaximumBytes, projectChangeMaximumFiles } from './project'
export type { NativeProjectUpdate, NativeWorkspaceProject } from './project'

const fileStores: Store[] = ['resources', 'versions', 'references', 'sync', 'fileBytes']
const conversationStores: Store[] = ['conversationState', 'conversationChanges', 'conversationOutbox', 'conversationDeliveries']

type SessionRecord = NativeSession & { legacy?: { state: 'staging' | 'imported' }; hiddenFileIds?: string[] }
type RetiredSessionRecord = { id: string; legacy?: true }
type FileSyncRecord = Omit<NativeFileSync, 'status'> & { status: NativeFileSync['status'] | 'cancelled' }
type ProjectFileResults = Array<NativeProjectFileVersion | undefined>
type ProjectFileOperation<T> = { sessionId: string; operationId: string; receipt: (versions: readonly (NativeProjectFileVersion | undefined)[]) => T }
type ProjectFileContent = { bytes: ArrayBuffer; sha256: string; mime: string; source: NativeFileVersion['source'] }

function activeSync(record: FileSyncRecord): record is NativeFileSync {
  return record.status !== 'cancelled'
}

function publicSession({ id, title, createdAt, updatedAt, archived, pinned, pinnedAt, projectId }: SessionRecord): NativeSession {
  return {
    id,
    title,
    createdAt,
    updatedAt,
    ...(archived && { archived }),
    ...(pinned && { pinned }),
    ...(pinned && pinnedAt && { pinnedAt }),
    ...(projectId && { projectId }),
  }
}

export interface NativeSessionLease {
  readonly id: string
  readonly signal: AbortSignal
  readonly projectId?: string
  loadCheckpoint<T>(): Promise<T | undefined>
  loadRunJournal?(): Promise<NativeRunJournal | undefined>
  loadGoal(): Promise<NativeWorkspaceGoal | undefined>
  saveCheckpoint<T>(value: T): Promise<void>
  getReceipt<T>(operationId: string): Promise<T | undefined>
  saveReceipt<T>(operationId: string, value: T): Promise<void>
  getRemoteRequest<T>(operationId: string): Promise<T | undefined>
  saveRemoteRequest<T>(operationId: string, value: T): Promise<void>
  listRemoteRequests(): Promise<Array<{ id: string; value: unknown }>>
  commitProgress(progress: NativeProgressCommit): Promise<NativeRunJournal | undefined>
  commitFile(input: NativeFileCommit): Promise<NativeFileVersion>
  commitFilePatch<T>(files: readonly NativeFilePatch[], operationId: string, receipt: (versions: readonly (NativeFileVersion | undefined)[]) => T, signal?: AbortSignal): Promise<T>
  attachFile(versionId: string): Promise<void>
  detachFile(versionId: string): Promise<void>
  listFiles(): Promise<NativeFileVersion[]>
  listHiddenFileIds(): Promise<string[]>
  readFile(versionId: string): Promise<File>
  listConversationFiles(): Promise<NativeConversationFile[]>
  hydrateRemoteFile(version: NativeFileVersion, blob: Blob): Promise<NativeFileVersion>
  listProjectFiles?(): Promise<NativeProjectFileVersion[]>
  readProjectFile?(path: string, versionId?: string, signal?: AbortSignal): Promise<File>
  commitProjectFiles?<T>(changes: readonly NativeProjectFileChange[], operationId: string, receipt: ProjectFileOperation<T>['receipt'], signal?: AbortSignal): Promise<T>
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
  try {
    await workspace.removeLegacySessions()
  } catch (error) {
    workspace.close()
    throw error
  }
  try { globalThis.localStorage?.setItem(nativeWorkspaceMarkerPrefix + account, '1') }
  catch { /* This is only an optimization for the window's startup probe. */ }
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

  get closeSignal(): AbortSignal {
    return this.lifetime.signal
  }

  close(): void {
    this.lifetime.abort()
    this.listeners.clear()
    this.changes?.close()
    this.db.close()
  }

  conversationState(sessionId: string): Promise<NativeStoredConversation | undefined> {
    return this.tx(['conversationState'], 'readonly', tx => readRecord(tx.objectStore('conversationState'), sessionId))
  }

  listConversationChanges(sessionId: string): Promise<NativeStoredChange[]> {
    return this.tx(['conversationChanges'], 'readonly', tx => readRecords(tx.objectStore('conversationChanges').index('session'), sessionId))
  }

  listConversationOutbox(sessionId?: string): Promise<NativeConversationMutation[]> {
    return this.tx(['conversationOutbox'], 'readonly', async tx => {
      const store = tx.objectStore('conversationOutbox')
      const items = await readRecords<NativeConversationMutation>(sessionId ? store.index('session') : store, sessionId)
      return items.sort((a, b) => a.sequence - b.sequence)
    })
  }

  async updateConversationHeader(record: NativeConversationRecord, options: { inheritProjectFrom?: string } = {}): Promise<void> {
    await this.tx(['conversationState', 'sessions', 'retiredSessions', 'conversationOutbox', 'receipts'], 'readwrite', async tx => {
      const state = await this.readConversationState(tx, record.id)
      if (state.deleted || await readRecord(tx.objectStore('retiredSessions'), record.id)) return
      const sessions = tx.objectStore('sessions')
      const previous = await readRecord<SessionRecord>(sessions, record.id)
      // A list request may have already created the fork's header. Preserve
      // explicit local moves, including moving back to the conversation list.
      const source = options.inheritProjectFrom && !record.deleted && (!previous || !('projectId' in previous))
        ? await readRecord<SessionRecord>(sessions, options.inheritProjectFrom) : undefined
      const inheritedProject = source?.projectId ? { projectId: source.projectId } : {}
      const membership = await readRecord<ProjectMembershipRecord>(tx.objectStore('receipts'), projectMembershipKey(record.id))
      const remoteProject = previous || !membership?.membership
        ? {} : { projectId: membership.membership.project_id ?? undefined }
      const newerArchive = (state.remote?.archive_revision ?? 0) > (record.archive_revision ?? 0)
      const newerPin = (state.remote?.pin_revision ?? 0) > (record.pin_revision ?? 0)
      if ((state.remote?.revision ?? 0) > record.revision || newerArchive || newerPin) {
        if (previous && !previous.legacy && inheritedProject.projectId) sessions.put({ ...previous, ...inheritedProject })
        return
      }
      tx.objectStore('conversationState').put({ ...state, remote: record })
      const pending = await readRecords<NativeConversationMutation>(tx.objectStore('conversationOutbox').index('session'), record.id)
      if (record.deleted || previous?.legacy) return
      sessions.put({
        ...previous, ...inheritedProject, ...remoteProject,
        id: record.id, title: pending.length && previous ? previous.title : record.title,
        archived: record.archived,
        pinned: record.archived ? false : record.pinned,
        pinnedAt: record.archived || !record.pinned ? undefined : record.pinned_at,
        createdAt: record.created_at, updatedAt: pending.length && previous ? previous.updatedAt : record.updated_at,
      })
    })
    this.emit({ type: 'conversation-sync', sessionId: record.id })
  }

  async applyConversationChanges(
    record: NativeConversationRecord,
    changes: readonly NativeConversationChange[],
    materialize: (entries: NativeStoredChange[], legacy: NativeSyncedConversation | undefined) => NativeCheckPoint | undefined,
    options: { baseRevision: number; oldestBefore?: number; keepOlder?: boolean; legacy?: NativeSyncedConversation },
    signal?: AbortSignal,
  ): Promise<boolean> {
    const committed = await this.withSessionLock(record.id, locked => this.withFiles('exclusive', locked, async () => {
      const removed = new Set<string>()
      const applied = await this.tx([
        'sessions', 'retiredSessions', 'checkpoints', ...fileStores, ...conversationStores, 'fileRevocations',
      ], 'readwrite', async tx => {
        const state = await this.readConversationState(tx, record.id)
        if (state.deleted || state.revision !== options.baseRevision || await readRecord(tx.objectStore('retiredSessions'), record.id)) return false
        const pending = await readRecords<NativeConversationMutation>(tx.objectStore('conversationOutbox').index('session'), record.id)
        if (pending.some(item => item.kind !== 'rename')) return false
        const current = await readRecord<CheckpointRecord>(tx.objectStore('checkpoints'), record.id)
        const previous = current?.value as NativeCheckPoint | undefined
        if (previous?.status === 'running' || previous?.status === 'interrupted') return false
        const store = tx.objectStore('conversationChanges')
        if (options.baseRevision === 0 && !options.keepOlder) {
          for (const key of await readKeys(store.index('session'), record.id)) store.delete(key)
        }
        for (const change of changes) {
          store.put({ ...change, sessionId: record.id })
          const files = change.kind === 'files' ? change.files : change.kind === 'turn' ? change.turn.files : undefined
          for (const file of files ?? []) {
            if (file.state === 'revoked') await this.revokeFile(tx, file.version_id, file.resource_id, removed)
          }
        }
        for (const file of options.legacy?.files ?? []) {
          if (file.state === 'revoked') await this.revokeFile(tx, file.version_id, file.resource_id, removed)
        }
        const entries = await readRecords<NativeStoredChange>(store.index('session'), record.id)
        const legacy = options.legacy ?? state.legacy
        const value = materialize(entries, legacy)
        if (value && (previous?.runId !== record.head_turn_id || options.keepOlder || (previous?.messages.length ?? 0) < value.messages.length)) {
          const merged = previous ? this.mergeConversationHistory(previous, value, changes) : value
          // Retain this browser's skill receipts when rebuilding synchronized turns.
          const skillsByRun = new Map(Object.values(previous?.turnsByMessage ?? {}).flatMap(turn =>
            turn.runId && turn.loadedSkills?.length ? [[turn.runId, turn.loadedSkills] as const] : []))
          for (const turn of Object.values(merged.turnsByMessage ?? {})) {
            const loadedSkills = turn.runId && skillsByRun.get(turn.runId)
            if (loadedSkills && !turn.loadedSkills?.length) turn.loadedSkills = loadedSkills
          }
          const files = await sessionReferences(tx, record.id)
          merged.activeFileIds = files.map(file => file.versionId)
          merged.modelOperationIds = [...new Set([...(previous?.modelOperationIds ?? []), ...(merged.modelOperationIds ?? [])])]
          tx.objectStore('checkpoints').put({ sessionId: record.id, value: merged })
        }
        const session = await readRecord<SessionRecord>(tx.objectStore('sessions'), record.id)
        const title = pending.some(item => item.kind === 'rename') && session ? session.title : record.title
        const newerArchive = (state.remote?.archive_revision ?? 0) > (record.archive_revision ?? 0)
        const newerPin = (state.remote?.pin_revision ?? 0) > (record.pin_revision ?? 0)
        tx.objectStore('sessions').put({
          ...session,
          id: record.id,
          title,
          archived: newerArchive ? session?.archived : record.archived,
          pinned: newerPin ? session?.pinned : (record.archived ? false : record.pinned),
          pinnedAt: newerPin ? session?.pinnedAt : (record.archived || !record.pinned ? undefined : record.pinned_at),
          createdAt: record.created_at,
          updatedAt: newerArchive ? session?.updatedAt ?? record.updated_at : record.updated_at,
        })
        const head = entries.find(entry => entry.kind === 'turn' && entry.turn.id === record.head_turn_id)
        const localHead = {
          revision: record.revision, head: record.head_turn_id, contextVersion: record.context_version,
          parent: head?.kind === 'turn' ? head.turn.parent_turn_id : state.localHead?.parent,
        }
        const effectiveRemote = newerArchive || newerPin ? state.remote : record
        tx.objectStore('conversationState').put({ sessionId: record.id, remote: effectiveRemote, revision: record.revision,
          oldestBefore: options.oldestBefore, legacy, localHead, movedTo: state.movedTo, legacyCopyId: state.legacyCopyId,
          runJournal: state.runJournal, goal: state.goal })
        locked.throwIfAborted()
        return true
      })
      await deleteBytes(this.directory, removed)
      return applied
    }), signal)
    if (committed) this.emit({ type: 'conversation-sync', sessionId: record.id })
    return committed
  }

  async copyLegacyConversation(id: string, checkpoint: NativeCheckPoint, title: string): Promise<NativeSession | undefined> {
    const branch = await this.withSessionLock(id, () => this.tx(['sessions', 'checkpoints', 'references', 'conversationState'], 'readwrite', async tx => {
      const origin = await this.readConversationState(tx, id)
      const value = (await readRecord<CheckpointRecord>(tx.objectStore('checkpoints'), id))?.value as NativeCheckPoint | undefined
      if (origin.deleted || !value || value.runId !== checkpoint.runId || value.status === 'running' || value.status === 'interrupted') return
      const sessions = tx.objectStore('sessions')
      if (origin.legacyCopyId) return readRecord<NativeSession>(sessions, origin.legacyCopyId)
      const sessionId = crypto.randomUUID()
      const time = new Date().toISOString()
      const copy = { id: sessionId, title: conversationTitle(`${title}（本机旧版本）`), createdAt: time, updatedAt: time }
      sessions.add(copy)
      const references = await sessionReferences(tx, id)
      for (const { versionId } of references) tx.objectStore('references').put({ sessionId, versionId })
      tx.objectStore('checkpoints').put({ sessionId, value: checkpoint })
      tx.objectStore('conversationState').put({ ...origin, legacyCopyId: sessionId })
      return copy
    }))
    if (branch) this.emit({ type: 'session', sessionId: branch.id })
    return branch
  }

  private mergeConversationHistory(
    previous: NativeCheckPoint, next: NativeCheckPoint, changes: readonly NativeConversationChange[],
  ): NativeCheckPoint {
    const turns = changes.filter(change => change.kind === 'turn').map(change => change.turn)
    const priorBoundary = Object.entries(previous.turnsByMessage ?? {}).find(([, turn]) => turn.runId === previous.runId)
    const nextBoundary = Object.entries(next.turnsByMessage ?? {}).find(([, turn]) => turn.runId === previous.runId)
    if (!priorBoundary || !nextBoundary) return next
    const priorLast = Number(priorBoundary[0])
    const nextLast = Number(nextBoundary[0])
    const priorFirstId = Object.values(previous.turnsByMessage ?? {})[0]?.runId
    const before = Number(Object.entries(next.turnsByMessage ?? {}).find(([, turn]) => turn.runId === priorFirstId)?.[0] ?? 0)
    if (!turns.length && before === 0) return previous
    const nextAfter = Math.min(...Object.keys(next.turnsByMessage ?? {}).map(Number).filter(index => index > nextLast), next.messages.length)
    if (priorLast >= previous.messages.length || before > nextLast) return next
    const mapping = (source: NativeCheckPoint, max: number, min: number, offset: number) => Object.entries(source.turnsByMessage ?? {})
      .filter(([index]) => Number(index) >= min && Number(index) < max)
      .map(([index, turn]) => [Number(index) + offset, { ...turn,
        steeringMessageIndexes: turn.steeringMessageIndexes?.map(index => index + offset),
      }] as const)
    const incoming = next.runId !== previous.runId
    return {
      ...(incoming ? next : previous),
      messages: [...next.messages.slice(0, before), ...previous.messages, ...next.messages.slice(nextAfter)],
      turnsByMessage: Object.fromEntries([
        ...mapping(next, before, 0, 0), ...mapping(previous, previous.messages.length, 0, before),
        ...mapping(next, next.messages.length, nextAfter, before + previous.messages.length - nextAfter),
      ]),
      contextNeedsRebase: incoming ? next.contextNeedsRebase || previous.contextNeedsRebase : previous.contextNeedsRebase,
    }
  }

  async enqueueConversationRename(sessionId: string, title: string): Promise<void> {
    await this.tx(['sessions', 'conversationState', 'conversationOutbox'], 'readwrite', async tx => {
      const session = await this.requireSession(tx, sessionId)
      const state = await this.readConversationState(tx, sessionId)
      if (state.deleted) throw new Error('此会话已删除')
      const name = conversationTitle(title)
      tx.objectStore('sessions').put({ ...session, title: name, updatedAt: new Date().toISOString() })
      const outbox = tx.objectStore('conversationOutbox')
      const items = await readRecords<NativeConversationMutation>(outbox.index('session'), sessionId)
      if (!state.remote && !items.some(item => item.kind === 'turn' || item.kind === 'legacy')) return
      for (const item of items) if (item.kind === 'rename' && item.baseRevision === undefined) outbox.delete(item.operationId)
      outbox.add({ kind: 'rename', sessionId, operationId: crypto.randomUUID(), sequence: this.nextConversationSequence(items), title: name } satisfies NativeConversationMutation)
    })
    this.emit({ type: 'conversation-outbox', sessionId })
  }

  async queueLegacyConversation(sessionId: string, snapshot: NativeSyncedConversation, revision = 0): Promise<boolean> {
    return this.tx(['conversationState', 'conversationOutbox'], 'readwrite', async tx => {
      const state = await this.readConversationState(tx, sessionId)
      const outbox = tx.objectStore('conversationOutbox')
      const items = await readRecords<NativeConversationMutation>(outbox.index('session'), sessionId)
      if (state.deleted || (state.remote?.revision ?? 0) !== revision || (revision > 0 && state.revision >= revision) || items.length) return false
      outbox.add({ kind: 'legacy', sessionId, operationId: crypto.randomUUID(), snapshot, baseRevision: revision, sequence: 1 } satisfies NativeConversationMutation)
      return true
    })
  }

  async queueLegacyTurns(sessionId: string, checkpoint: NativeCheckPoint, title: string, turns: NativeConversationTurn[]): Promise<boolean> {
    if (!turns.length) return false
    return this.withSessionLock(sessionId, () => this.tx(['conversationState', 'conversationOutbox', 'checkpoints'], 'readwrite', async tx => {
      const state = await this.readConversationState(tx, sessionId)
      const outbox = tx.objectStore('conversationOutbox')
      const queued = await readRecords(outbox.index('session'), sessionId)
      const saved = await readRecord<CheckpointRecord>(tx.objectStore('checkpoints'), sessionId)
      if (state.deleted || state.remote || queued.length || (saved?.value as NativeCheckPoint | undefined)?.runId !== checkpoint.runId) return false
      let parent: string | undefined
      for (const [index, entry] of turns.entries()) {
        const turn = { ...entry, parent_turn_id: parent }
        outbox.add({ kind: 'turn', sessionId, operationId: turn.id, sequence: index + 1, baseRevision: 0,
          baseHead: parent, baseContextVersion: parent ? 'native-v1' : undefined, title, turn } satisfies NativeConversationMutation)
        parent = turn.id
      }
      tx.objectStore('conversationState').put({ ...state, localHead: { revision: 0, head: parent,
        parent: turns.at(-2)?.id, contextVersion: 'native-v1' } } satisfies NativeStoredConversation)
      return true
    }))
  }

  async updatePendingConversationMutation(entry: NativeConversationMutation) {
    await this.tx(['conversationOutbox'], 'readwrite', async tx => {
      const store = tx.objectStore('conversationOutbox')
      if (await readRecord(store, entry.operationId)) store.put(entry)
    })
    if (entry.blockedReason) this.emit({ type: 'conversation-sync', sessionId: entry.sessionId })
  }

  async retryConversationMutations(sessionId: string): Promise<void> {
    await this.tx(['conversationOutbox'], 'readwrite', async tx => {
      const store = tx.objectStore('conversationOutbox')
      const entries = await readRecords<NativeConversationMutation>(store.index('session'), sessionId)
      for (const entry of entries) if (entry.blockedReason) store.put({ ...entry, blockedReason: undefined })
    })
  }

  async acknowledgeConversationMutation(entry: NativeConversationMutation, record: NativeConversationRecord, revision: number): Promise<void> {
    await this.withSessionLock(entry.sessionId, () => this.tx(['sessions', 'checkpoints', 'references', 'versions', 'sync', ...conversationStores], 'readwrite', async tx => {
      const outbox = tx.objectStore('conversationOutbox')
      if (!await readRecord(outbox, entry.operationId)) return
      const origin = await this.readConversationState(tx, entry.sessionId)
      if (origin.deleted || record.deleted) return
      const branch = record.id !== entry.sessionId
      const destination = branch ? await this.readConversationState(tx, record.id) : origin
      const turnEntry = entry.kind === 'turn' ? entry : undefined
      const turn = turnEntry?.turn
      // Keep exact bytes and receipts available until the canonical branch
      // takes ownership of its file references.
      if (branch && turn) {
        const items = await readRecords<NativeConversationMutation>(outbox.index('session'), entry.sessionId)
        const descendants = new Set([turn.id])
        let branchHead = turn
        const diverged = [turn]
        for (const item of items.sort((a, b) => a.sequence - b.sequence)) {
          if (item.kind !== 'turn' || item.operationId === entry.operationId || !item.baseHead || !descendants.has(item.baseHead)) continue
          descendants.add(item.turn.id)
          branchHead = item.turn
          diverged.push(item.turn)
          outbox.put({ ...item, sessionId: record.id, baseRevision: record.revision })
        }
        const originalSession = await readRecord<SessionRecord>(tx.objectStore('sessions'), entry.sessionId)
        tx.objectStore('sessions').put({ id: record.id, title: record.title, createdAt: record.created_at, updatedAt: record.updated_at,
          hiddenFileIds: originalSession?.hiddenFileIds, projectId: originalSession?.projectId })
        const upstreamFiles = await this.readCommittedConversationFiles(tx, entry.sessionId)
        const newFiles = new Set(diverged.flatMap(item => item.files?.map(file => file.version_id) ?? []))
        const references = tx.objectStore('references')
        const versions = tx.objectStore('versions')
        for (const { versionId } of await sessionReferences(tx, entry.sessionId)) {
          references.put({ sessionId: record.id, versionId })
          const file = await readRecord<FileVersionRecord>(versions, versionId)
          if (!file || upstreamFiles.has(versionId) || (!newFiles.has(versionId) && file.ownerSessionId !== entry.sessionId)) continue
          references.delete([entry.sessionId, versionId])
          if (file.ownerSessionId === entry.sessionId) versions.put({ ...file, ownerSessionId: record.id })
        }
        const checkpoint = await readRecord<CheckpointRecord>(tx.objectStore('checkpoints'), entry.sessionId)
        if (checkpoint) {
          tx.objectStore('checkpoints').put({ ...checkpoint, sessionId: record.id })
          tx.objectStore('checkpoints').delete(entry.sessionId)
        }
        const deliveries = tx.objectStore('conversationDeliveries')
        for (const item of await readRecords<NativeTurnDelivery>(deliveries.index('session'), entry.sessionId)) {
          if (!descendants.has(item.turnId)) continue
          deliveries.delete([item.sessionId, item.turnId, item.versionId])
          deliveries.put({ ...item, sessionId: record.id, cloudSessionId: item.turnId === turn.id ? record.id : undefined })
        }
        tx.objectStore('conversationState').put({ ...origin, localHead: undefined, movedTo: record.id })
        destination.localHead = {
          revision, head: branchHead.id, contextVersion: branchHead.context_version ?? record.context_version,
          parent: branchHead.parent_turn_id,
        }
      }
      if (turn && !branch) {
        const deliveries = tx.objectStore('conversationDeliveries')
        for (const item of await readRecords<NativeTurnDelivery>(deliveries.index('session'), entry.sessionId)) {
          if (item.turnId === turn.id) deliveries.put({ ...item, cloudSessionId: record.id })
        }
      }
      if (turn) {
        const deliveries = tx.objectStore('conversationDeliveries')
        for (const file of turn.files ?? []) {
          if (file.state !== 'pending') continue
          const key = [record.id, turn.id, file.version_id]
          if (await readRecord(deliveries, key)) continue
          const local = await readRecord<FileVersionRecord>(tx.objectStore('versions'), file.version_id)
          if (!local) continue
          // A formerly ready pointer can disappear when its last cloud reference is released.
          tx.objectStore('versions').put({ ...local, cloud: undefined })
          tx.objectStore('sync').delete(local.id)
          deliveries.put({ sessionId: record.id, cloudSessionId: record.id, turnId: turn.id,
            versionId: local.id, file: publicVersion(local), parentVersionId: file.parent_local_version_id,
            operationId: crypto.randomUUID(), status: 'pending' } satisfies NativeTurnDelivery)
        }
      }
      const changes = tx.objectStore('conversationChanges')
      if (turn) changes.put({ sessionId: record.id, revision, kind: 'turn', turn } satisfies NativeStoredChange)
      else if (entry.kind === 'rename') changes.put({ sessionId: record.id, revision, kind: 'rename', title: entry.title } satisfies NativeStoredChange)
      const remaining = await readRecords<NativeConversationMutation>(outbox.index('session'), record.id)
      if (turn) {
        for (const item of remaining) {
          if (item.kind === 'turn' && item.baseHead === turn.id) {
            outbox.put({ ...item, baseRevision: revision, baseContextVersion: turn.context_version ?? turnEntry?.baseContextVersion })
          }
        }
      } else if (entry.kind === 'legacy') {
        for (const item of remaining) {
          if (item.kind === 'turn' && !item.baseHead && item.baseRevision === entry.baseRevision) {
            outbox.put({ ...item, baseRevision: revision })
          }
        }
      }
      const head = destination.localHead
      const latest = (destination.remote?.revision ?? 0) > record.revision ||
        (destination.remote?.archive_revision ?? 0) > (record.archive_revision ?? 0) ||
        (destination.remote?.pin_revision ?? 0) > (record.pin_revision ?? 0)
        ? destination.remote
        : record
      tx.objectStore('conversationState').put({
        ...destination, remote: latest,
        // A metadata update or unknown revisions between the used base and
        // this ACK still need to be read through the changes endpoint.
        revision: entry.kind === 'legacy' || revision === destination.revision + 1 ? revision : destination.revision,
        legacy: entry.kind === 'legacy' ? entry.snapshot : destination.legacy,
        localHead: head ? { ...head, revision: Math.max(revision, head.revision) } : undefined,
      })
      if (!remaining.some(item => item.operationId !== entry.operationId && item.kind === 'rename')) {
        const session = await readRecord<SessionRecord>(tx.objectStore('sessions'), record.id)
        if (session && latest) {
          tx.objectStore('sessions').put({
            ...session,
            title: latest.title,
            archived: latest.archived,
            pinned: latest.archived ? false : latest.pinned,
            pinnedAt: latest.archived || !latest.pinned ? undefined : latest.pinned_at,
            updatedAt: latest.updated_at,
          })
        }
      }
      outbox.delete(entry.operationId)
    }))
    this.emit({ type: 'conversation-sync', sessionId: entry.sessionId })
    if (record.id !== entry.sessionId) this.emit({ type: 'conversation-sync', sessionId: record.id })
  }

  async deleteConversation(sessionId: string, revision?: number, keepFiles?: boolean): Promise<void> {
    await this.withSessionLock(sessionId, signal => this.releaseSession(sessionId, signal, { revision, keepFiles }))
    this.emit({ type: 'deleted', sessionId })
    this.emit({ type: 'conversation-outbox', sessionId })
    this.emit({ type: 'files' })
  }

  async acceptConversationDeletion(record: NativeConversationRecord): Promise<void> {
    await this.tx(['conversationState', 'conversationOutbox', 'conversationDeliveries'], 'readwrite', async tx => {
      tx.objectStore('conversationState').put({ sessionId: record.id, remote: record, revision: record.revision, deleted: true } satisfies NativeStoredConversation)
      await this.clearConversationPending(tx, record.id)
    })
    this.emit({ type: 'deleted', sessionId: record.id })
    await this.withSessionLock(record.id, signal => this.releaseSession(record.id, signal, { remote: record }))
    this.emit({ type: 'files' })
  }

  private async readConversationState(tx: IDBTransaction, sessionId: string): Promise<NativeStoredConversation> {
    return await readRecord<NativeStoredConversation>(tx.objectStore('conversationState'), sessionId) ?? { sessionId, revision: 0 }
  }

  private nextConversationSequence(items: NativeConversationMutation[]): number {
    return Math.max(0, ...items.map(item => item.sequence)) + 1
  }

  private async clearConversationPending(tx: IDBTransaction, sessionId: string): Promise<void> {
    for (const name of ['conversationOutbox', 'conversationDeliveries']) {
      const store = tx.objectStore(name)
      for (const key of await readKeys(store.index('session'), sessionId)) store.delete(key)
    }
  }

  async listConversationFiles(sessionId: string): Promise<NativeConversationFile[]> {
    return this.tx(['conversationState', 'conversationChanges', 'conversationOutbox', 'fileRevocations'], 'readonly', tx =>
      this.readConversationFiles(tx, sessionId))
  }

  private async readConversationFiles(tx: IDBTransaction, sessionId: string): Promise<NativeConversationFile[]> {
    const state = await this.readConversationState(tx, sessionId)
    if (state.deleted) return []
    const entries = await readRecords<NativeStoredChange>(tx.objectStore('conversationChanges').index('session'), sessionId)
    const mutations = await readRecords<NativeConversationMutation>(tx.objectStore('conversationOutbox').index('session'), sessionId)
    const files = new Map((state.legacy?.files ?? []).map(file => [file.version_id, file]))
    const add = (entries?: NativeConversationFile[]) => {
      for (const file of entries ?? []) {
        const current = files.get(file.version_id)
        if (current?.state === 'revoked') continue
        if (current?.state !== 'synced' || file.state === 'synced' || file.state === 'revoked') {
          files.set(file.version_id, { ...file, parent_local_version_id: file.parent_local_version_id ?? current?.parent_local_version_id })
        }
      }
    }
    for (const item of entries) if (item.kind !== 'rename') add(item.kind === 'files' ? item.files : item.turn.files)
    for (const item of mutations) if (item.kind === 'turn') add(item.turn.files)
    const revoked = tx.objectStore('fileRevocations')
    return Promise.all([...files.values()].map(async file => {
      if (!await readRecord(revoked, ['version', file.version_id]) &&
          !(file.resource_id && await readRecord(revoked, ['resource', file.resource_id]))) return file
      return { version_id: file.version_id, name: file.name, mime: file.mime, state: 'revoked' as const }
    }))
  }

  private async readCommittedConversationFiles(tx: IDBTransaction, sessionId: string): Promise<Set<string>> {
    const state = await this.readConversationState(tx, sessionId)
    const changes = await readRecords<NativeStoredChange>(tx.objectStore('conversationChanges').index('session'), sessionId)
    const result = new Set(state.legacy?.files.map(file => file.version_id))
    for (const change of changes) {
      const files = change.kind === 'turn' ? change.turn.files : change.kind === 'files' ? change.files : undefined
      for (const file of files ?? []) result.add(file.version_id)
    }
    return result
  }

  listPendingDeliveries(): Promise<NativeTurnDelivery[]> {
    return this.tx(['conversationDeliveries', 'conversationState'], 'readonly', async tx => {
      const deliveries = await readRecords<NativeTurnDelivery>(tx.objectStore('conversationDeliveries'))
      const pending: NativeTurnDelivery[] = []
      for (const entry of deliveries) {
        if (entry.status === 'pending' && entry.cloudSessionId && !(await this.readConversationState(tx, entry.cloudSessionId)).deleted) pending.push(entry)
      }
      return pending
    })
  }

  rememberDeliveryUpload(entry: NativeTurnDelivery, cloud: NativeCloudFile): Promise<void> {
    return this.updateDelivery(entry, cloud, 'pending')
  }

  markDeliveryUploaded(entry: NativeTurnDelivery, cloud: NativeCloudFile): Promise<void> {
    return this.updateDelivery(entry, cloud, 'synced')
  }

  private async updateDelivery(entry: NativeTurnDelivery, cloud: NativeCloudFile, status: NativeTurnDelivery['status']): Promise<void> {
    await this.tx(['conversationDeliveries', 'versions'], 'readwrite', async tx => {
      const store = tx.objectStore('conversationDeliveries')
      const current = await readRecord<NativeTurnDelivery>(store, [entry.sessionId, entry.turnId, entry.versionId])
      if (current?.operationId !== entry.operationId || current.status !== 'pending') return
      store.put({ ...current, cloud, status, error: undefined, retryable: undefined })
      if (status === 'synced') {
        const versions = tx.objectStore('versions')
        const file = await readRecord<FileVersionRecord>(versions, entry.versionId)
        if (file) versions.put({ ...file, cloud })
      }
    })
    if (status === 'synced') this.emit({ type: 'conversation-sync', sessionId: entry.cloudSessionId ?? entry.sessionId })
  }

  listConversationDeliveryFailures(sessionId: string): Promise<Record<string, string>> {
    return this.tx(['conversationDeliveries'], 'readonly', async tx => {
      const entries = await readRecords<NativeTurnDelivery>(tx.objectStore('conversationDeliveries').index('session'), sessionId)
      return Object.fromEntries(entries.flatMap(entry => entry.status === 'pending' && entry.error ? [[entry.versionId, entry.error]] : []))
    })
  }

  async recordDeliveryFailure(entry: NativeTurnDelivery, message: string, retryable: boolean): Promise<void> {
    const updated = await this.tx(['conversationDeliveries'], 'readwrite', async tx => {
      const store = tx.objectStore('conversationDeliveries')
      const current = await readRecord<NativeTurnDelivery>(store, [entry.sessionId, entry.turnId, entry.versionId])
      if (current?.operationId !== entry.operationId || current.status !== 'pending' ||
          (current.error === message && current.retryable === retryable)) return false
      store.put({ ...current, error: message, retryable })
      return true
    })
    if (updated) this.emit({ type: 'files', sessionId: entry.sessionId })
  }

  async applyFileRevocation(versionId: string, resourceId?: string): Promise<void> {
    await this.withFiles('exclusive', this.lifetime.signal, async () => {
      const removed = new Set<string>()
      await this.tx([...fileStores, 'fileRevocations', 'conversationDeliveries'], 'readwrite', tx =>
        this.revokeFile(tx, versionId, resourceId, removed))
      await deleteBytes(this.directory, removed)
    })
    this.emit({ type: 'files' })
  }

  private async revokeFile(tx: IDBTransaction, versionId: string, resourceId: string | undefined, removed: Set<string>) {
    const versions = tx.objectStore('versions')
    const original = await readRecord<FileVersionRecord>(versions, versionId)
    const revoked = tx.objectStore('fileRevocations')
    const deliveries = tx.objectStore('conversationDeliveries')
    const synced = await readRecord<FileSyncRecord>(tx.objectStore('sync'), versionId)
    const cloudResource = resourceId ?? original?.cloud?.resourceId ?? synced?.cloud?.resourceId
    revoked.put(true, ['version', versionId])
    if (cloudResource) revoked.put(true, ['resource', cloudResource])
    const aliases = cloudResource ? await readRecords<FileVersionRecord>(versions.index('cloudResource'), cloudResource) : []
    const ids = new Set([versionId, ...aliases.map(file => file.id)])
    const affected = new Set<string>()
    for (const id of ids) {
      revoked.put(true, ['version', id])
      const file = await readRecord<FileVersionRecord>(versions, id)
      if (!file) continue
      affected.add(file.resourceId)
      for (const key of await readKeys(tx.objectStore('references').index('version'), id)) tx.objectStore('references').delete(key)
      versions.delete(id)
      tx.objectStore('sync').delete(id)
      tx.objectStore('fileBytes').delete(id)
      removed.add(id)
    }
    for (const item of await readRecords<NativeTurnDelivery>(deliveries)) {
      if (!ids.has(item.versionId) && (!cloudResource || item.cloud?.resourceId !== cloudResource)) continue
      deliveries.put({ ...item, status: 'revoked', cloud: undefined, error: undefined })
      revoked.put(true, ['version', item.versionId])
    }
    for (const id of affected) {
      const resources = tx.objectStore('resources')
      const existing = await readRecord<FileResourceRecord>(resources, id)
      if (!existing || !ids.has(existing.head)) continue
      const surviving = await readRecords<FileVersionRecord>(versions.index('resource'), id)
      const head = surviving.sort((a, b) => b.createdAt.localeCompare(a.createdAt))[0]
      if (head) resources.put({ id, head: head.id })
      else resources.delete(id)
    }
  }

  importAccountFile(resource: NativeCloudResource, blob: Blob, signal = this.lifetime.signal): Promise<NativeFileVersion> {
    return this.commitRemoteFile({
      id: resource.versionId, resourceId: resource.resourceId, name: resource.name, mime: resource.mime,
      bytes: resource.bytes, sha256: resource.sha256, createdAt: resource.createdAt,
      source: resource.source ?? 'upload', inLibrary: false, cloud: resource,
    }, blob, undefined, signal)
  }

  async rememberAccountFile(versionId: string, resource: NativeCloudFile): Promise<void> {
    await this.withFiles('exclusive', this.lifetime.signal, () => this.tx(['versions', 'fileRevocations'], 'readwrite', async tx => {
      const version = await this.requireVersion(tx, versionId)
      const revoked = tx.objectStore('fileRevocations')
      if (await readRecord(revoked, ['version', version.id]) || await readRecord(revoked, ['resource', resource.resourceId])) {
        throw new Error('文件已从账号删除。')
      }
      if (resource.bytes !== version.bytes || resource.sha256 !== version.sha256) throw new NativeWorkspaceConflictError()
      const { resourceId, versionId: cloudVersionId, bytes, sha256 } = resource
      tx.objectStore('versions').put({ ...version, cloud: { resourceId, versionId: cloudVersionId, bytes, sha256 } })
    }))
    this.emit({ type: 'files' })
  }

  async commitRemoteFile(version: NativeFileVersion, blob: Blob, sessionId?: string, signal = this.lifetime.signal): Promise<NativeFileVersion> {
    const result = await this.withFiles('exclusive', signal, async () => {
      const bytes = await blob.arrayBuffer()
      await verifyBytes(bytes, version)
      const existing = await this.getFileVersion(version.id)
      if (existing && (existing.sha256 !== version.sha256 || existing.bytes !== version.bytes)) throw new NativeWorkspaceConflictError()
      const file: FileVersionRecord = existing
        ? { ...existing, cloud: version.cloud ?? existing.cloud }
        : { ...version, name: safeFileName(version.name), ownerSessionId: sessionId }
      try {
        if (!existing && this.directory) await stageFile(this.directory, file, blob, signal)
        await this.tx(['sessions', 'conversationState', ...fileStores, 'fileRevocations'], 'readwrite', async tx => {
          const revoked = tx.objectStore('fileRevocations')
          if (await readRecord(revoked, ['version', file.id]) ||
              (file.cloud && await readRecord(revoked, ['resource', file.cloud.resourceId]))) {
            throw new Error('文件已从账号删除。')
          }
          if (sessionId !== undefined) {
            await this.requireSession(tx, sessionId)
            if ((await this.readConversationState(tx, sessionId)).deleted) throw new Error('此会话已删除')
            tx.objectStore('references').put({ sessionId, versionId: file.id })
          }
          tx.objectStore('versions').put(file)
          if (existing) return
          const resources = tx.objectStore('resources')
          if (!await readRecord(resources, file.resourceId)) resources.put({ id: file.resourceId, head: file.id })
          if (!this.directory) tx.objectStore('fileBytes').add(bytes, file.id)
          signal.throwIfAborted()
        })
      } catch (error) {
        if (!existing) await deleteBytes(this.directory, [file.id])
        throw error
      }
      return publicVersion(file)
    })
    this.emit({ type: 'files', sessionId })
    return result
  }

  async createSession(title: string, id: string = crypto.randomUUID(), projectId?: string): Promise<NativeSession> {
    if (id === projectCatalogScope) throw new Error('会话标识无效。')
    const stores: Store[] = ['sessions', 'retiredSessions', 'conversationState']
    if (projectId) stores.push('receipts')
    const session = await this.tx(stores, 'readwrite', async tx => {
      if (await readRecord(tx.objectStore('retiredSessions'), id) || (await this.readConversationState(tx, id)).deleted) throw new Error('此会话已删除')
      const sessions = tx.objectStore('sessions')
      const existing = await readRecord<SessionRecord>(sessions, id)
      if (existing?.legacy) throw new Error('此会话已删除')
      if (existing) {
        if (projectId && existing.projectId !== projectId) throw new Error('会话已属于其他项目。')
        return publicSession(existing)
      }
      if (projectId && !await readNativeProject(tx.objectStore('receipts'), projectId)) throw new Error('项目不存在。')
      const now = new Date().toISOString()
      const created = { id, title, createdAt: now, updatedAt: now, ...(projectId && { projectId }) }
      sessions.add(created)
      return created
    })
    this.emit({ type: 'session', sessionId: id })
    return session
  }

  async createGoalSession(title: string, change: Extract<NativeGoalChange, { kind: 'set' }>, projectId?: string):
    Promise<{ session: NativeSession; goal: NativeWorkspaceGoal }> {
    const goal = updateNativeGoal(undefined, change)
    const time = new Date().toISOString()
    const session = { id: crypto.randomUUID(), title: conversationTitle(title), createdAt: time, updatedAt: time, ...(projectId && { projectId }) }
    const stores: Store[] = ['sessions', 'conversationState']
    if (projectId) stores.push('receipts')
    await this.tx(stores, 'readwrite', async tx => {
      if (projectId && !await readNativeProject(tx.objectStore('receipts'), projectId)) throw new Error('项目不存在。')
      tx.objectStore('sessions').add(session)
      tx.objectStore('conversationState').add({ sessionId: session.id, revision: 0, goal } satisfies NativeStoredConversation)
    })
    this.emit({ type: 'session', sessionId: session.id })
    return { session, goal }
  }

  listProjects(): Promise<NativeWorkspaceProject[]> {
    return this.tx(['receipts'], 'readonly', async tx => {
      const projects = await readRecords<NativeProjectRecord>(tx.objectStore('receipts'),
        IDBKeyRange.bound([projectCatalogScope, 'project'], [projectCatalogScope, 'project', []]))
      return projects.map(record => record.value).sort((a, b) => compareTimestampDesc(a.updatedAt, b.updatedAt) || a.name.localeCompare(b.name))
    })
  }

  getProject(id: string): Promise<NativeWorkspaceProject | undefined> {
    return this.tx(['receipts'], 'readonly', tx => readNativeProject(tx.objectStore('receipts'), id))
  }

  async applyCloudProjects(projects: readonly NativeWorkspaceProject[]): Promise<void> {
    const changed = await this.tx(['receipts'], 'readwrite', async tx => {
      const receipts = tx.objectStore('receipts')
      const ids: string[] = []
      for (const project of projects) {
        const previous = await readNativeProject(receipts, project.id)
        if ((previous?.cloudRevision ?? 0) >= (project.cloudRevision ?? 0)) continue
        putNativeProject(receipts, { ...previous, ...project })
        ids.push(project.id)
      }
      return ids
    })
    for (const projectId of changed) this.emit({ type: 'project', projectId })
  }

  async applyCloudProjectMemberships(memberships: readonly NativeProjectCloudMembership[]): Promise<void> {
    const candidates = await this.tx(['receipts', 'sessions'], 'readwrite', async tx => {
      const receipts = tx.objectStore('receipts')
      const sessions = tx.objectStore('sessions')
      const candidates: string[] = []
      for (const membership of memberships) {
        const id = membership.conversation_id
        const prior = await readRecord<ProjectMembershipRecord>(receipts, projectMembershipKey(id))
        if ((prior?.membership?.revision ?? 0) > membership.revision) continue
        const desired = prior?.desired?.projectId === membership.project_id ? undefined : prior?.desired
        const session = await readRecord<SessionRecord>(sessions, id)
        receipts.put({ sessionId: projectCatalogScope, kind: 'project-membership', id, membership, desired } satisfies ProjectMembershipRecord)
        if (session && !session.legacy &&
            !(desired && desired.expectedRevision === membership.revision) &&
            session.projectId !== (membership.project_id ?? undefined)) candidates.push(id)
      }
      return candidates
    })
    for (const sessionId of candidates) {
      const changed = await this.withSessionLock(sessionId, () => this.tx(['receipts', 'sessions', 'conversationState', 'checkpoints'], 'readwrite', async tx => {
        const sessions = tx.objectStore('sessions')
        const session = await readRecord<SessionRecord>(sessions, sessionId)
        if (!session || session.legacy || (await this.readConversationState(tx, sessionId)).deleted) return false
        const record = await readRecord<ProjectMembershipRecord>(tx.objectStore('receipts'), projectMembershipKey(sessionId))
        const membership = record?.membership
        if (!membership || record.desired?.expectedRevision === membership.revision) return false
        const projectId = membership.project_id ?? undefined
        if (session.projectId === projectId) return false
        const checkpoint = (await readRecord<CheckpointRecord>(tx.objectStore('checkpoints'), sessionId))?.value as NativeCheckPoint | undefined
        if (checkpoint?.status === 'running' || checkpoint?.status === 'interrupted' || checkpoint?.pending || checkpoint?.stopRequested) return false
        sessions.put({ ...session, projectId })
        return true
      })).catch(error => {
        if (error instanceof NativeWorkspaceBusyError) return false
        throw error
      })
      if (changed) this.emit({ type: 'session', sessionId })
    }
  }

  async pendingCloudProjectMemberships(): Promise<Array<{
    id: string; projectId: string | null; expectedRevision: number; conflict: boolean
  }>> {
    return this.tx(['receipts', 'sessions', 'conversationState'], 'readonly', async tx => {
      const receipts = tx.objectStore('receipts')
      const sessions = await readRecords<SessionRecord>(tx.objectStore('sessions'))
      const changes = []
      for (const session of sessions) {
        const state = await this.readConversationState(tx, session.id)
        if (session.legacy || state.deleted || !state.remote?.revision || state.remote.deleted) continue
        const prior = await readRecord<ProjectMembershipRecord>(receipts, projectMembershipKey(session.id))
        const desired = prior?.desired ?? (!prior?.membership && session.projectId
          ? { projectId: session.projectId, expectedRevision: 0 } : undefined)
        if (desired) changes.push({ id: session.id, ...desired, conflict: (prior?.membership?.revision ?? 0) !== desired.expectedRevision })
      }
      return changes
    })
  }

  async createProject(name: string): Promise<NativeWorkspaceProject> {
    const now = new Date().toISOString()
    const project: NativeWorkspaceProject = {
      id: crypto.randomUUID(), name: nativeProjectName(name), createdAt: now, updatedAt: now,
    }
    await this.tx(['receipts'], 'readwrite', async tx => { putNativeProject(tx.objectStore('receipts'), project) })
    this.emit({ type: 'project', projectId: project.id })
    return project
  }

  async updateProject(id: string, update: NativeProjectUpdate): Promise<NativeWorkspaceProject> {
    const project = await this.tx(['receipts'], 'readwrite', async tx => {
      const store = tx.objectStore('receipts')
      const before = await readNativeProject(store, id)
      if (!before) throw new Error('项目不存在。')
      const name = update.name === undefined ? before.name : nativeProjectName(update.name)
      const changed = { ...before, name, updatedAt: new Date().toISOString() }
      putNativeProject(store, changed)
      return changed
    })
    this.emit({ type: 'project', projectId: id })
    return project
  }

  async deleteProject(projectId: string, signal: AbortSignal, confirmDeletion: () => Promise<NativeProjectDeletion>): Promise<void> {
    await this.withProjectActivity(projectId, 'exclusive', signal, async () => {
      const { conversationIds, keepFiles } = await confirmDeletion()
      const scope = projectFileScope(projectId)
      const stage = projectFileStageScope(projectId)
      const deleted = await this.withFiles('exclusive', signal, async () => {
        const result = await this.tx(['receipts', 'sessions', 'checkpoints', 'retiredSessions', ...fileStores, ...conversationStores], 'readwrite', async tx => {
          const receipts = tx.objectStore('receipts')
          const sessions = tx.objectStore('sessions')
          const references = tx.objectStore('references')
          const versions = tx.objectStore('versions')
          const remoteDeleted = new Set(conversationIds)
          const localDeleted = new Set<string>()
          const detached: string[] = []
          const affected = new Set<string>()
          receipts.delete([projectCatalogScope, 'project', projectId])
          receipts.delete(projectCloudManifestKey(projectId))
          receipts.delete(IDBKeyRange.bound([scope, 'project-file-head'], [scope, 'project-file-head', []]))
          const memberships = await readRecords<ProjectMembershipRecord>(receipts,
            IDBKeyRange.bound([projectCatalogScope, 'project-membership'], [projectCatalogScope, 'project-membership', []]))
          for (const record of memberships) {
            const membership = record.membership?.project_id === projectId
              ? { ...record.membership, project_id: null } : record.membership
            const desired = record.desired?.projectId === projectId ? undefined : record.desired
            if (membership !== record.membership || desired !== record.desired) {
              receipts.put({ ...record, membership, desired })
            }
          }
          for (const session of await readRecords<SessionRecord>(sessions)) {
            if (session.projectId !== projectId || remoteDeleted.has(session.id) || session.legacy) continue
            const state = await this.readConversationState(tx, session.id)
            if (!state.remote?.revision && !state.deleted) {
              localDeleted.add(session.id)
            } else {
              // A synced conversation may already have moved elsewhere in the cloud.
              sessions.put({ ...session, projectId: undefined })
              detached.push(session.id)
            }
          }
          for (const sessionId of remoteDeleted) {
            receipts.delete(projectMembershipKey(sessionId))
            await this.releaseSessionInTransaction(tx, sessionId, affected, { cloudDeleted: true })
          }
          for (const sessionId of localDeleted) {
            receipts.delete(projectMembershipKey(sessionId))
            await this.releaseSessionInTransaction(tx, sessionId, affected, { keepFiles })
          }
          for (const namespace of [scope, stage]) {
            for (const { versionId } of await sessionReferences(tx, namespace)) {
              references.delete([namespace, versionId])
              const version = await readRecord<FileVersionRecord>(versions, versionId)
              if (version) affected.add(version.resourceId)
            }
          }
          signal.throwIfAborted()
          return { removed: await pruneVersions(tx, affected), remoteDeleted, localDeleted, detached }
        })
        await deleteBytes(this.directory, result.removed)
        return result
      })
      this.emit({ type: 'project', projectId, deleted: true })
      for (const sessionId of deleted.detached) this.emit({ type: 'session', sessionId })
      for (const sessionId of [...deleted.remoteDeleted, ...deleted.localDeleted]) this.emit({ type: 'deleted', sessionId, projectId })
      for (const sessionId of deleted.localDeleted) this.emit({ type: 'conversation-outbox', sessionId })
      this.emit({ type: 'files' })
    })
  }

  listProjectFiles(projectId: string): Promise<NativeProjectFileVersion[]> {
    const scope = projectFileScope(projectId)
    return this.tx(['receipts', 'versions'], 'readonly', async tx => {
      const receipts = tx.objectStore('receipts')
      if (!await readNativeProject(receipts, projectId)) throw new Error('项目不存在。')
      const heads = await readProjectFileHeads(receipts, scope)
      const found = await Promise.all(heads.map(async head => {
        const version = await readRecord<FileVersionRecord>(tx.objectStore('versions'), head.versionId)
        const file = version && publicProjectVersion(version, projectId)
        if (!file || file.path !== head.id) throw new NativeWorkspaceConflictError()
        return file
      }))
      return found.sort((first, second) => first.path.localeCompare(second.path))
    })
  }

  cloudProjectFileBase(projectId: string): Promise<NativeProjectCloudManifest | undefined> {
    return this.tx(['receipts'], 'readonly', async tx =>
      (await readRecord<{ value: NativeProjectCloudManifest }>(tx.objectStore('receipts'), projectCloudManifestKey(projectId)))?.value)
  }

  projectFilesNeedSync(projectId: string): Promise<boolean> {
    return this.tx(['receipts', 'references'], 'readonly', async tx => {
      const receipts = tx.objectStore('receipts')
      const [heads, known, staged] = await Promise.all([
        readProjectFileHeads(receipts, projectFileScope(projectId)),
        readRecord<{ value: NativeProjectCloudManifest }>(receipts, projectCloudManifestKey(projectId)),
        readKeys(tx.objectStore('references').index('session'), projectFileStageScope(projectId)),
      ])
      const synced = new Map(known?.value.files.map(file => [file.path, file.version_id]))
      return staged.length > 0 || heads.length !== synced.size || heads.some(head => synced.get(head.id) !== head.versionId)
    })
  }

  acknowledgeCloudProjectFiles(projectId: string, remote: NativeProjectCloudManifest, paths: ReadonlySet<string>): Promise<void> {
    return this.tx(['receipts'], 'readwrite', async tx => {
      const receipts = tx.objectStore('receipts')
      const key = projectCloudManifestKey(projectId)
      const previous = await readRecord<{ value: NativeProjectCloudManifest }>(receipts, key)
      const files = [
        ...(previous?.value.files.filter(file => !paths.has(file.path)) ?? []),
        ...remote.files.filter(file => paths.has(file.path)),
      ]
      receipts.put({ sessionId: projectCatalogScope, kind: 'project-cloud-manifest', id: projectId,
        value: { revision: remote.revision, files } satisfies NativeProjectCloudManifest })
    })
  }

  private cloudProjectFileMatches(version: FileVersionRecord, projectId: string, file: NativeProjectCloudFile): boolean {
    return version.projectFile?.projectId === projectId && version.projectFile.path === file.path &&
      version.bytes === file.bytes && version.sha256 === file.sha256 && version.mime === file.mime
  }

  async prepareCloudProjectFiles(projectId: string, wanted: readonly NativeProjectCloudFile[], signal: AbortSignal): Promise<Set<string>> {
    const stage = projectFileStageScope(projectId)
    const needed = new Set(wanted.map(file => file.version_id))
    return this.withFiles('exclusive', signal, async () => {
      const { existing, removed } = await this.tx(fileStores, 'readwrite', async tx => {
        const versions = tx.objectStore('versions')
        const references = tx.objectStore('references')
        const stale = new Set<string>()
        for (const { versionId } of await sessionReferences(tx, stage)) {
          if (needed.has(versionId)) continue
          references.delete([stage, versionId])
          const version = await readRecord<FileVersionRecord>(versions, versionId)
          if (version) stale.add(version.resourceId)
        }
        const existing = new Set<string>()
        for (const file of wanted) {
          const record = await readRecord<FileVersionRecord>(versions, file.version_id)
          if (!record) continue
          if (!this.cloudProjectFileMatches(record, projectId, file)) throw new NativeWorkspaceConflictError()
          existing.add(file.version_id)
        }
        return { existing, removed: await pruneVersions(tx, stale) }
      })
      await deleteBytes(this.directory, removed)
      return existing
    })
  }

  async stageCloudProjectFile(projectId: string, file: NativeProjectCloudFile, blob: File, signal: AbortSignal): Promise<void> {
    return this.withFiles('exclusive', signal, async () => {
      const version: FileVersionRecord = {
        id: file.version_id, resourceId: crypto.randomUUID(), name: file.path.split('/').at(-1)!,
        mime: file.mime, bytes: file.bytes, sha256: file.sha256, createdAt: new Date().toISOString(),
        inLibrary: false, source: 'upload', projectFile: { projectId, path: file.path },
      }
      const saved = await this.tx(['versions'], 'readonly', tx => readRecord<FileVersionRecord>(tx.objectStore('versions'), version.id))
      if (saved) {
        if (!this.cloudProjectFileMatches(saved, projectId, file)) throw new NativeWorkspaceConflictError()
        return
      }
      const bytes = await blob.arrayBuffer()
      await verifyBytes(bytes, version)
      try {
        if (this.directory) await stageFile(this.directory, version, blob, signal)
        await this.tx(['receipts', ...fileStores], 'readwrite', async tx => {
          const project = await readNativeProject(tx.objectStore('receipts'), projectId)
          if (!project?.filesEnabled) throw new NativeWorkspaceConflictError()
          tx.objectStore('versions').add(version)
          tx.objectStore('references').put({ sessionId: projectFileStageScope(projectId), versionId: version.id })
          if (!this.directory) tx.objectStore('fileBytes').add(bytes, version.id)
          signal.throwIfAborted()
        })
      } catch (error) {
        await deleteBytes(this.directory, [version.id])
        throw error
      }
    })
  }

  async applyCloudProjectFiles(projectId: string, expected: readonly NativeProjectFileVersion[],
    manifest: NativeProjectCloudManifest, signal: AbortSignal): Promise<void> {
    const scope = projectFileScope(projectId)
    const stage = projectFileStageScope(projectId)
    const synced = new Map(manifest.files.map(file => [file.path, file.version_id]))
    const replacesLocalHeads = expected.length !== manifest.files.length || expected.some(file => synced.get(file.path) !== file.id)
    assertProjectFileTree(synced.keys())
    const apply = () => this.withFiles('exclusive', signal, async () => {
      const removed = await this.tx(['receipts', ...fileStores], 'readwrite', async tx => {
        const receipts = tx.objectStore('receipts')
        const project = await readNativeProject(receipts, projectId)
        if (!project?.filesEnabled) throw new NativeWorkspaceConflictError()
        const expectedByPath = new Map(expected.map(file => [file.path, file]))
        const heads = await readProjectFileHeads(receipts, scope)
        if (heads.length !== expected.length || heads.some(head => expectedByPath.get(head.id)?.id !== head.versionId)) {
          throw new NativeWorkspaceConflictError()
        }
        const references = tx.objectStore('references')
        const resources = tx.objectStore('resources')
        const affected = new Set<string>()
        for (const file of expected) {
          if (synced.get(file.path) === file.id) continue
          receipts.delete(projectFileHeadKey(scope, file.path))
          references.delete([scope, file.id])
          affected.add(file.resourceId)
        }
        for (const file of manifest.files) {
          const previous = expectedByPath.get(file.path)
          const record = await this.requireVersion(tx, file.version_id)
          if (!this.cloudProjectFileMatches(record, projectId, file)) throw new NativeWorkspaceConflictError()
          if (previous?.id === file.version_id) continue
          const staged = await readRecord(references, [stage, file.version_id])
          if (staged) {
            references.delete([stage, file.version_id])
          }
          resources.put({ id: record.resourceId, head: record.id } satisfies FileResourceRecord)
          references.put({ sessionId: scope, versionId: record.id })
          receipts.put({ sessionId: scope, kind: 'project-file-head', id: file.path, versionId: record.id } satisfies ProjectFileHead)
        }
        receipts.put({ sessionId: projectCatalogScope, kind: 'project-cloud-manifest', id: projectId, value: manifest })
        signal.throwIfAborted()
        return pruneVersions(tx, affected)
      })
      await deleteBytes(this.directory, removed)
    })
    if (replacesLocalHeads) await this.withProjectActivity(projectId, 'exclusive', signal, apply)
    else await apply()
    if (replacesLocalHeads) this.emit({ type: 'files', projectId, fromCloud: true })
  }

  readProjectFile(projectId: string, path: string, versionId?: string, signal = this.lifetime.signal): Promise<File> {
    const normalized = normalizeNativeProjectPath(path)
    return this.withFiles('shared', signal, async () => {
      const id = await this.tx(['receipts', 'versions'], 'readonly', async tx => {
        const receipts = tx.objectStore('receipts')
        if (!await readNativeProject(receipts, projectId)) throw new Error('项目不存在。')
        const head = versionId === undefined ? await readRecord<ProjectFileHead>(
          receipts, projectFileHeadKey(projectFileScope(projectId), normalized)) : undefined
        const id = versionId ?? head?.versionId
        const version = id ? await readRecord<FileVersionRecord>(tx.objectStore('versions'), id) : undefined
        if (!version || version.projectFile?.projectId !== projectId || version.projectFile.path !== normalized) {
          throw new Error('此项目文件版本已删除或不存在。')
        }
        return version.id
      })
      const file = await this.fileBytes(id)
      signal.throwIfAborted()
      this.lifetime.signal.throwIfAborted()
      return file
    })
  }

  commitProjectFiles(projectId: string, changes: readonly NativeProjectFileChange[], signal = this.lifetime.signal): Promise<ProjectFileResults> {
    return this.withProjectActivity(projectId, 'exclusive', signal, () => this.writeProjectFiles(projectId, changes, signal))
  }

  private writeProjectFiles(projectId: string, requested: readonly NativeProjectFileChange[], signal: AbortSignal): Promise<ProjectFileResults>
  private writeProjectFiles<T>(projectId: string, requested: readonly NativeProjectFileChange[], signal: AbortSignal,
    operation: ProjectFileOperation<T>): Promise<T>
  private writeProjectFiles<T>(projectId: string, requested: readonly NativeProjectFileChange[], signal: AbortSignal,
    operation?: ProjectFileOperation<T>): Promise<T | ProjectFileResults> {
    const changes = normalizeProjectFileChanges(requested)
    return this.withFiles('exclusive', signal, async () => {
      const scope = projectFileScope(projectId)
      const prepared: Array<{ change: NativeProjectFileChange; data?: ProjectFileContent }> = []
      for (const change of changes) {
        signal.throwIfAborted()
        if (change.kind === 'delete') {
          prepared.push({ change, data: undefined })
          continue
        }
        const bytes = await change.blob.arrayBuffer()
        prepared.push({ change, data: { bytes, sha256: await sha256(bytes), mime: change.blob.type, source: change.source ?? 'generated' as const } })
      }
      const signature = operation ? JSON.stringify(prepared.map(({ change, data }) => [
        change.kind, change.path, change.baseVersionId ?? null, change.kind === 'write' ? change.previousPath ?? null : null,
        data?.sha256 ?? null, data?.mime ?? null, data?.source ?? null,
      ])) : undefined
      const changeset = await this.tx(['receipts', 'versions', 'sessions', 'conversationState'], 'readonly', async tx => {
        const receipts = tx.objectStore('receipts')
        const project = await readNativeProject(receipts, projectId)
        if (!project) throw new Error('项目不存在。')
        if (operation) {
          await this.requireProjectSession(tx, operation.sessionId, projectId)
          const receipt = await readRecord<ReceiptRecord>(receipts, [operation.sessionId, 'tool', operation.operationId])
          if (receipt) {
            if (receipt.projectWrite?.projectId !== projectId || receipt.projectWrite?.signature !== signature) throw new NativeWorkspaceConflictError()
            return { cached: true as const, result: receipt.value as T }
          }
        }
        const heads = new Map((await readProjectFileHeads(receipts, scope)).map(head => [head.id, head.versionId]))
        const now = new Date().toISOString()
        const files = await Promise.all(prepared.map(async ({ change, data }) => {
          const previousPath = change.kind === 'write' ? change.previousPath ?? change.path : change.path
          if (heads.get(previousPath) !== change.baseVersionId || (previousPath !== change.path && heads.has(change.path))) {
            throw new NativeWorkspaceConflictError()
          }
          const parent = change.baseVersionId
            ? await this.requireVersion(tx, change.baseVersionId) : undefined
          if (parent && (parent.projectFile?.projectId !== projectId || parent.projectFile.path !== previousPath)) {
            throw new NativeWorkspaceConflictError()
          }
          const version: FileVersionRecord | undefined = data && {
            id: crypto.randomUUID(), resourceId: parent?.resourceId ?? crypto.randomUUID(), parentVersionId: parent?.id,
            name: change.path.split('/').at(-1)!, mime: data.mime, bytes: data.bytes.byteLength, sha256: data.sha256,
            source: data.source, createdAt: now, inLibrary: false, projectFile: { projectId, path: change.path },
          }
          return { path: change.path, previousPath, parent, version, bytes: data?.bytes }
        }))
        for (const file of files) {
          heads.delete(file.previousPath)
          if (file.version) heads.set(file.path, file.version.id)
        }
        assertProjectFileTree(heads.keys())
        return { cached: false as const, files, now }
      })
      if (changeset.cached) return changeset.result
      const { files, now } = changeset
      const versions = files.map(file => file.version && publicProjectVersion(file.version, projectId))
      const result = operation ? operation.receipt(versions) : versions
      if (!files.length && !operation) return result
      const staged: string[] = []
      let removed: string[]
      try {
        if (this.directory) for (const { version, bytes } of files) {
          if (!version || !bytes) continue
          staged.push(version.id)
          await stageFile(this.directory, version, new Blob([bytes]), signal)
        }
        signal.throwIfAborted()
        removed = await this.tx(['receipts', 'sessions', 'conversationState', ...fileStores], 'readwrite', async tx => {
          const receipts = tx.objectStore('receipts')
          const records = tx.objectStore('versions')
          const references = tx.objectStore('references')
          const project = await readNativeProject(receipts, projectId)
          if (!project) throw new Error('项目不存在。')
          if (operation) await this.requireProjectSession(tx, operation.sessionId, projectId)
          const affected = new Set<string>()
          for (const { path, previousPath, parent, version, bytes } of files) {
            const head = await readRecord<ProjectFileHead>(receipts, projectFileHeadKey(scope, previousPath))
            if (head?.versionId !== parent?.id ||
                (previousPath !== path && await readRecord(receipts, projectFileHeadKey(scope, path)))) {
              throw new NativeWorkspaceConflictError()
            }
            receipts.delete(projectFileHeadKey(scope, previousPath))
            if (parent) references.delete([scope, parent.id])
            if (version) {
              records.add(version)
              tx.objectStore('resources').put({ id: version.resourceId, head: version.id })
              references.put({ sessionId: scope, versionId: version.id })
              receipts.put({ sessionId: scope, kind: 'project-file-head', id: path, versionId: version.id } satisfies ProjectFileHead)
              if (!this.directory) tx.objectStore('fileBytes').add(bytes, version.id)
            } else if (parent) affected.add(parent.resourceId)
          }
          if (files.length) putNativeProject(receipts, { ...project, updatedAt: now })
          if (operation) receipts.add({
            sessionId: operation.sessionId, kind: 'tool', id: operation.operationId, value: result,
            projectWrite: { projectId, signature: signature! },
          } satisfies ReceiptRecord)
          const inactive = await pruneVersions(tx, affected)
          signal.throwIfAborted()
          return inactive
        })
      } catch (error) {
        await deleteBytes(this.directory, staged)
        throw error
      }
      await deleteBytes(this.directory, removed)
      if (files.length) this.emit({ type: 'files', projectId, sessionId: operation?.sessionId })
      return result
    })
  }

  private async requireProjectSession(tx: IDBTransaction, sessionId: string, projectId: string): Promise<void> {
    const session = await this.requireSession(tx, sessionId)
    if (session.projectId !== projectId || (await this.readConversationState(tx, sessionId)).deleted) {
      throw new Error('当前会话不再属于此项目。')
    }
  }

  private async assertProjectFileAccess(versionId: string, sessionId: string, projectId?: string): Promise<void> {
    await this.tx(['versions', 'references'], 'readonly', async tx => {
      const version = await this.requireVersion(tx, versionId)
      if (version.projectFile && version.projectFile.projectId !== projectId &&
          !await readRecord(tx.objectStore('references'), [sessionId, versionId])) {
        throw new Error('此文件版本不属于当前会话或项目。')
      }
    })
  }

  async moveSessionToProject(sessionId: string, projectId?: string, queueAccountSync = false): Promise<NativeSession> {
    const session = await this.withSessionLock(sessionId, () => this.tx(['sessions', 'conversationState', 'receipts', 'checkpoints'], 'readwrite', async tx => {
      const current = await this.requireSession(tx, sessionId)
      const state = await this.readConversationState(tx, sessionId)
      if (current.legacy || state.deleted) throw new Error('此会话已删除。')
      if (current.projectId === projectId && !queueAccountSync) return publicSession(current)
      const saved = await readRecord<CheckpointRecord>(tx.objectStore('checkpoints'), sessionId)
      const run = saved?.value as NativeCheckPoint | undefined
      if (run?.status === 'running' || run?.status === 'interrupted' || run?.pending || run?.stopRequested) {
        throw new Error('请先继续或结束当前任务，再移动对话。')
      }
      const receipts = tx.objectStore('receipts')
      if (projectId && !await readNativeProject(receipts, projectId)) throw new Error('项目不存在。')
      if (queueAccountSync) {
        const prior = await readRecord<ProjectMembershipRecord>(receipts, projectMembershipKey(sessionId))
        const membership = prior?.membership
        const next = projectId ?? null
        const desired = (membership?.project_id ?? null) === next ? undefined
          : { projectId: next, expectedRevision: membership?.revision ?? 0 }
        receipts.put({ sessionId: projectCatalogScope, kind: 'project-membership', id: sessionId, membership, desired } satisfies ProjectMembershipRecord)
      }
      const changed = { ...current, projectId, updatedAt: new Date().toISOString() }
      tx.objectStore('sessions').put(changed)
      return publicSession(changed)
    }))
    this.emit({ type: 'session', sessionId })
    return session
  }

  listSessions(): Promise<NativeSession[]> {
    return this.tx(['sessions', 'conversationState'], 'readonly', async tx => {
      const sessions = await readRecords<SessionRecord>(tx.objectStore('sessions'))
      const states = await readRecords<NativeStoredConversation>(tx.objectStore('conversationState'))
      const deleted = new Set(states.filter(state => state.deleted).map(state => state.sessionId))
      return sessions.filter(session => !session.legacy && !deleted.has(session.id)).map(publicSession)
        .sort((a, b) => compareTimestampDesc(a.updatedAt, b.updatedAt) || b.id.localeCompare(a.id))
    })
  }

  async getSession(sessionId: string): Promise<NativeSession | undefined> {
    return this.tx(['sessions', 'conversationState'], 'readonly', async tx => {
      const session = await readRecord<SessionRecord>(tx.objectStore('sessions'), sessionId)
      return session && !session.legacy && !(await this.readConversationState(tx, sessionId)).deleted ? publicSession(session) : undefined
    })
  }

  async legacySessionIds(): Promise<Set<string>> {
    return this.tx(['sessions', 'retiredSessions'], 'readonly', async tx => {
      const sessions = await readRecords<SessionRecord>(tx.objectStore('sessions'))
      const retired = await readRecords<RetiredSessionRecord>(tx.objectStore('retiredSessions'))
      return new Set([...sessions, ...retired].filter(session => session.legacy).map(session => session.id))
    })
  }

  async removeLegacySessions(): Promise<void> {
    const sessions = await this.tx(['sessions'], 'readonly', tx =>
      readRecords<SessionRecord>(tx.objectStore('sessions')))
    for (const session of sessions) {
      if (!session.legacy) continue
      try {
        await this.deleteSession(session.id)
      } catch (error) {
        // An old tab can still hold this session's lock. Keep the import
        // hidden and retry cleanup the next time the workspace opens.
        if (!(error instanceof NativeWorkspaceBusyError)) throw error
      }
    }
  }

  async renameSession(sessionId: string, title: string): Promise<NativeSession> {
    const session = await this.tx(['sessions'], 'readwrite', async tx => {
      const current = await this.requireSession(tx, sessionId)
      if (current.legacy) throw new Error('此会话已删除')
      const changed = { ...current, title, updatedAt: new Date().toISOString() }
      tx.objectStore('sessions').put(changed)
      return publicSession(changed)
    })
    this.emit({ type: 'session', sessionId })
    return session
  }

  async archiveLocalConversation(sessionId: string, archived: boolean): Promise<NativeSession> {
    const session = await this.withSessionLock(sessionId, () => this.tx(['sessions', 'conversationState'], 'readwrite', async tx => {
      const current = await this.requireSession(tx, sessionId)
      const state = await this.readConversationState(tx, sessionId)
      if (current.legacy || state.deleted) throw new Error('此会话已删除')
      if (state.remote) throw new Error('此会话由站点同步，不能仅在本机归档。')
      if (!!current.archived === archived) return publicSession(current)
      const changed = {
        ...current,
        archived,
        ...(archived ? { pinned: false, pinnedAt: undefined } : {}),
        updatedAt: new Date().toISOString(),
      }
      tx.objectStore('sessions').put(changed)
      return publicSession(changed)
    }))
    this.emit({ type: 'session', sessionId })
    return session
  }

  /** 更新尚未完成首次云端同步的本机草稿会话置顶状态 */
  async setLocalConversationPinned(sessionId: string, pinned: boolean): Promise<NativeSession> {
    const session = await this.withSessionLock(sessionId, () => this.tx(['sessions', 'conversationState'], 'readwrite', async tx => {
      const current = await this.requireSession(tx, sessionId)
      const state = await this.readConversationState(tx, sessionId)
      if (current.legacy || state.deleted) throw new Error('此会话已删除')
      if (current.archived && pinned) throw new Error('已归档的对话不能置顶。')
      if (Boolean(current.pinned) === pinned) return publicSession(current)
      const changed: SessionRecord = {
        ...current,
        pinned,
        pinnedAt: pinned ? new Date().toISOString() : undefined,
      }
      tx.objectStore('sessions').put(changed)
      return publicSession(changed)
    }))
    this.emit({ type: 'session', sessionId })
    return session
  }

  async forkLocalConversation(sessionId: string, turnId: string): Promise<NativeSession> {
    const fork = await this.withSessionLock(sessionId, signal => this.withFiles('exclusive', signal, () =>
      this.tx(['sessions', 'checkpoints', 'conversationState', 'versions', 'references', 'fileRevocations'], 'readwrite', async tx => {
        const source = await this.requireSession(tx, sessionId)
        const state = await this.readConversationState(tx, sessionId)
        if (source.legacy || state.deleted) throw new Error('此会话已删除')
        if (state.remote) throw new Error('此会话由站点同步，请通过站点创建分支。')
        const checkpoints = tx.objectStore('checkpoints')
        const saved = (await readRecord<CheckpointRecord>(checkpoints, sessionId))?.value as NativeCheckPoint | undefined
        const turns = Object.entries(saved?.turnsByMessage ?? {}).sort(([a], [b]) => Number(a) - Number(b))
        const position = turns.findIndex(([, turn]) => turn.runId === turnId)
        const selected = turns[position]?.[1]
        if (!saved || !selected?.completedAt || !selected.localWorkspace) throw new Error('请选择已保存的本机会话轮次。')

        const id = crypto.randomUUID()
        const time = new Date().toISOString()
        const local = selected.localWorkspace
        const session = { id, title: conversationTitle(`${source.title}（分支）`), createdAt: time,
          updatedAt: time, hiddenFileIds: [...local.hiddenFileIds], projectId: source.projectId } satisfies SessionRecord
        const versions = tx.objectStore('versions')
        const revocations = tx.objectStore('fileRevocations')
        const references = tx.objectStore('references')
        const copiedVersions: string[] = []
        for (const versionId of local.versionIds) {
          const version = await readRecord<FileVersionRecord>(versions, versionId)
          if (!version || await readRecord(revocations, ['version', versionId]) ||
              (version.cloud && await readRecord(revocations, ['resource', version.cloud.resourceId]))) continue
          references.put({ sessionId: id, versionId })
          copiedVersions.push(versionId)
        }

        const turnsByMessage = Object.fromEntries(turns.slice(0, position + 1).map(([index, turn]) => {
          // Model and web receipts belong to the originating conversation.
          const { modelOperationIds: _operations, queuedSteering: _queued, ...publicTurn } = turn
          return [index, publicTurn]
        }))
        const end = Number(turns[position + 1]?.[0] ?? saved.messages.length)
        const snapshot: NativeCheckPoint = { version: 1, runId: turnId, status: 'completed', policy: local.policy,
          messages: saved.messages.slice(0, end), turnsByMessage, activeFileIds: copiedVersions, modelCalls: 0, toolCalls: 0,
          contextNeedsRebase: true }
        signal.throwIfAborted()
        tx.objectStore('sessions').add(session)
        checkpoints.put({ sessionId: id, value: snapshot })
        return publicSession(session)
      })))
    this.emit({ type: 'session', sessionId: fork.id })
    return fork
  }

  async withSession<T>(sessionId: string, work: (lease: NativeSessionLease) => Promise<T>, signal?: AbortSignal,
    options?: { lockProject?: boolean }): Promise<T> {
    return this.withSessionLock(sessionId, async locked => {
      const session = await this.getSession(sessionId)
      if (!session) throw new Error('会话已删除或不存在')
      locked.throwIfAborted()
      const run = () => work(this.lease(sessionId, locked, session.projectId))
      if (!options?.lockProject || !session.projectId) return run()
      return this.withProjectActivity(session.projectId, 'shared', locked, async () => {
        if ((await this.getSession(sessionId))?.projectId !== session.projectId) {
          throw new Error('当前对话的项目已变更，请重试。')
        }
        return run()
      })
    }, signal)
  }

  async deleteSession(sessionId: string, beforeDelete?: (lease: NativeSessionLease) => Promise<void>): Promise<void> {
    await this.withSessionLock(sessionId, async signal => {
      if (beforeDelete && await this.getSession(sessionId)) await beforeDelete(this.lease(sessionId, signal))
      await this.releaseSession(sessionId, signal)
    })
    this.emit({ type: 'deleted', sessionId })
    this.emit({ type: 'files' })
  }

  private releaseSession(sessionId: string, signal: AbortSignal, conversation?: { revision?: number; remote?: NativeConversationRecord; keepFiles?: boolean }): Promise<void> {
    return this.withFiles('exclusive', signal, async () => {
      const removed = await this.tx(['sessions', 'retiredSessions', 'checkpoints', 'receipts', ...fileStores, ...conversationStores], 'readwrite', async tx => {
        const affected = new Set<string>()
        await this.releaseSessionInTransaction(tx, sessionId, affected, conversation)
        return pruneVersions(tx, affected)
      })
      await deleteBytes(this.directory, removed)
    })
  }

  private async releaseSessionInTransaction(tx: IDBTransaction, sessionId: string, affected: Set<string>,
    conversation?: { revision?: number; remote?: NativeConversationRecord; keepFiles?: boolean; cloudDeleted?: boolean }): Promise<void> {
    const state = await this.readConversationState(tx, sessionId)
    await this.clearConversationPending(tx, sessionId)
    const changes = tx.objectStore('conversationChanges')
    for (const key of await readKeys(changes.index('session'), sessionId)) changes.delete(key)
    tx.objectStore('receipts').delete(IDBKeyRange.bound([sessionId], [sessionId, []]))
    const revision = conversation?.remote?.revision ?? conversation?.revision ?? state.remote?.revision ?? 0
    tx.objectStore('conversationState').put({ sessionId, deleted: true, revision, remote: conversation?.remote } satisfies NativeStoredConversation)
    if (conversation && !conversation.remote && !conversation.cloudDeleted) {
      tx.objectStore('conversationOutbox').put({ kind: 'delete', sessionId, operationId: crypto.randomUUID(), sequence: 1,
        baseRevision: revision, keepFiles: conversation.keepFiles } satisfies NativeConversationMutation)
    }
    const session = await readRecord<SessionRecord>(tx.objectStore('sessions'), sessionId)
    if (!session) return
    const versions = tx.objectStore('versions')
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
    tx.objectStore('checkpoints').delete(sessionId)
    tx.objectStore('sessions').delete(sessionId)
    const retired: RetiredSessionRecord = { id: sessionId, ...(session.legacy && { legacy: true }) }
    tx.objectStore('retiredSessions').put(retired)
  }

  async loadCheckpoint<T>(sessionId: string): Promise<T | undefined> {
    return this.tx(['sessions', 'checkpoints', 'conversationState'], 'readonly', async tx => {
      const session = await readRecord<SessionRecord>(tx.objectStore('sessions'), sessionId)
      if (session?.legacy || (await this.readConversationState(tx, sessionId)).deleted) return undefined
      const checkpoint = await readRecord<CheckpointRecord>(tx.objectStore('checkpoints'), sessionId)
      return checkpoint?.value as T | undefined
    })
  }

  async getGoal(sessionId: string): Promise<NativeWorkspaceGoal | undefined> {
    const state = await this.conversationState(sessionId)
    return state?.deleted ? undefined : state?.goal
  }

  async changeGoal(sessionId: string, change: NativeGoalChange): Promise<NativeWorkspaceGoal> {
    const goal = await this.withSessionLock(sessionId, () => this.tx(['sessions', 'conversationState', 'checkpoints'], 'readwrite', async tx => {
      const session = await this.requireSession(tx, sessionId)
      const state = await this.readConversationState(tx, sessionId)
      if (session.legacy || state.deleted) throw new Error('此会话已删除')
      const checkpoint = (await readRecord<CheckpointRecord>(tx.objectStore('checkpoints'), sessionId))?.value as NativeCheckPoint | undefined
      if (change.kind === 'set' && checkpoint && (checkpoint.stopRequested || checkpoint.status === 'running' || checkpoint.status === 'interrupted')) {
        throw new Error('请先继续或结束这轮任务，再设置目标。')
      }
      if (change.kind === 'complete' && checkpoint && (checkpoint.stopRequested || checkpoint.status === 'running' || checkpoint.status === 'interrupted')) {
        throw new Error('请先结束这轮任务，再确认目标完成。')
      }
      const goal = updateNativeGoal(state.goal, change)
      tx.objectStore('conversationState').put({ ...state, goal })
      return goal
    }))
    this.emit({ type: 'goal', sessionId })
    return goal
  }

  readRunEventPage(sessionId: string, after: number, through: number): Promise<NativeRunUpdate> {
    return this.tx(['conversationState', 'receipts'], 'readonly', async tx => {
      const state = await this.readConversationState(tx, sessionId)
      const journal = state.runJournal
      if (state.deleted || !journal || !Number.isSafeInteger(after) || after < 0 ||
          !Number.isSafeInteger(through) || through < after || through > journal.sequence) {
        return { conversationId: sessionId, sequence: journal?.sequence ?? 0, reset: true, events: [] }
      }
      const end = Math.min(through, after + runEventPageSize)
      const archiveEnd = Math.min(end, (journal.events[0]?.sequence ?? journal.sequence + 1) - 1)
      const archived = after < archiveEnd
        ? await readRecords<RunEventRecord>(tx.objectStore('receipts'),
          IDBKeyRange.bound([sessionId, 'run-event', after + 1], [sessionId, 'run-event', archiveEnd]), runEventPageSize)
        : []
      return readRunEventPage(journal, sessionId, after, through, archived.map(record => record.event))
    })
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
      if (sessionId !== undefined && (await readRecord<SessionRecord>(tx.objectStore('sessions'), sessionId))?.legacy) return []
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

  readConversationFile(sessionId: string, versionId: string, signal = this.lifetime.signal): Promise<File> {
    return this.withFiles('shared', signal, async () => {
      await this.tx(['sessions', 'references', 'versions'], 'readonly', async tx => {
        const session = await this.requireSession(tx, sessionId)
        const reference = await readRecord(tx.objectStore('references'), [sessionId, versionId])
        const version = !reference && session.projectId
          ? await readRecord<FileVersionRecord>(tx.objectStore('versions'), versionId) : undefined
        if (session.legacy || (!reference && (!version?.projectFile || version.projectFile.projectId !== session.projectId))) {
          throw new Error('此文件版本已不在当前会话的本机工作区。')
        }
      })
      signal.throwIfAborted()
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

  private lease(sessionId: string, signal: AbortSignal, projectId?: string): NativeSessionLease {
    const read = <T>(kind: ReceiptRecord['kind'], id: string) => this.readReceipt<T>(sessionId, kind, id, signal)
    const commit = (progress: NativeProgressCommit) => this.commitProgress(sessionId, progress, signal)
    const project: Partial<NativeSessionLease> | undefined = projectId ? {
      projectId,
      listProjectFiles: () => { signal.throwIfAborted(); return this.listProjectFiles(projectId) },
      readProjectFile: (path, versionId, abort) => this.readProjectFile(projectId, path, versionId,
        abort ? combineNativeSignals([signal, abort]) : signal),
      commitProjectFiles: (changes, operationId, receipt, abort) => this.writeProjectFiles(projectId, changes,
        abort ? combineNativeSignals([signal, abort]) : signal, { sessionId, operationId, receipt }),
    } : undefined
    return {
      id: sessionId, signal,
      ...project,
      loadCheckpoint: <T>() => { signal.throwIfAborted(); return this.loadCheckpoint<T>(sessionId) },
      loadRunJournal: async () => (await this.conversationState(sessionId))?.runJournal,
      loadGoal: () => { signal.throwIfAborted(); return this.getGoal(sessionId) },
      saveCheckpoint: async value => { await commit({ checkpoint: value }) },
      getReceipt: id => read('tool', id),
      saveReceipt: async (id, value) => { await commit({ receipts: [{ id, value }] }) },
      getRemoteRequest: id => read('remote', id),
      saveRemoteRequest: async (id, value) => { await commit({ remoteRequests: [{ id, value }] }) },
      listRemoteRequests: async () => {
        signal.throwIfAborted()
        const records = await this.tx(['receipts'], 'readonly', tx =>
          readRecords<ReceiptRecord>(tx.objectStore('receipts'), IDBKeyRange.bound([sessionId, 'remote'], [sessionId, 'remote', []])))
        return records.map(({ id, value }) => ({ id, value }))
      },
      commitProgress: commit,
      commitFile: input => this.commitFile(input, signal, sessionId),
      commitFilePatch: (files, operationId, receipt, abort) => this.commitFilePatch(sessionId, files, operationId, receipt,
        abort ? combineNativeSignals([signal, abort]) : signal),
      attachFile: async versionId => { await this.setReference(sessionId, versionId, true, signal) },
      detachFile: async versionId => { await this.setReference(sessionId, versionId, false, signal) },
      listFiles: () => { signal.throwIfAborted(); return this.listFiles(sessionId) },
      listHiddenFileIds: () => this.tx(['sessions'], 'readonly', async tx => {
        signal.throwIfAborted()
        return (await this.requireSession(tx, sessionId)).hiddenFileIds ?? []
      }),
      readFile: versionId => this.withFiles('shared', signal, async () => {
        await this.assertProjectFileAccess(versionId, sessionId, projectId)
        const file = await this.fileBytes(versionId)
        signal.throwIfAborted()
        this.lifetime.signal.throwIfAborted()
        return file
      }),
      listConversationFiles: () => { signal.throwIfAborted(); return this.listConversationFiles(sessionId) },
      hydrateRemoteFile: (version, bytes) => this.commitRemoteFile(version, bytes, sessionId, signal),
    }
  }

  private async readReceipt<T>(sessionId: string, kind: ReceiptRecord['kind'], id: string, signal: AbortSignal): Promise<T | undefined> {
    signal.throwIfAborted()
    const receipt = await this.tx(['receipts'], 'readonly', tx => readRecord<ReceiptRecord>(tx.objectStore('receipts'), [sessionId, kind, id]))
    return receipt?.value as T | undefined
  }

  private async commitProgress(sessionId: string, progress: NativeProgressCommit, signal: AbortSignal): Promise<NativeRunJournal | undefined> {
    signal.throwIfAborted()
    const stores: Store[] = ['sessions', 'checkpoints', 'receipts', 'conversationState']
    if (progress.completedTurn) stores.push('conversationOutbox', 'conversationDeliveries', 'versions', 'sync', 'references')
    else if (progress.localLibraryVersionIds?.length) stores.push('versions', 'references')
    const { queued, journal } = await this.tx(stores, 'readwrite', async tx => {
      const session = await this.requireSession(tx, sessionId)
      const state = await this.readConversationState(tx, sessionId)
      if (state.deleted) throw new Error('此会话已删除')
      if (progress.runEvents?.events.length) {
        const archive = tx.objectStore('receipts')
        // Share the existing store so an older client can still open this workspace.
        state.runJournal = appendRunBoundaries(state.runJournal, progress.runEvents.turnId, progress.runEvents.events,
          event => archive.put({ sessionId, kind: 'run-event', id: event.sequence, event } satisfies RunEventRecord))
      }
      if (progress.goalTurn) {
        const { current, runId, commandId } = progress.goalTurn
        state.goal = startNativeGoalTurn(state.goal, current, runId, commandId)
      }
      if (progress.goalSettlement) {
        const { runId, modelCalls, report } = progress.goalSettlement
        const next = settleNativeGoalTurn(state.goal, runId, modelCalls, report)
        if (next) state.goal = next
      }
      if (progress.runEvents?.events.length || progress.goalTurn || progress.goalSettlement) tx.objectStore('conversationState').put(state)
      if ('checkpoint' in progress) this.putCheckpoint(tx, session, progress.checkpoint)
      for (const versionId of progress.localLibraryVersionIds ?? []) {
        if (!await readRecord(tx.objectStore('references'), [sessionId, versionId])) throw new NativeWorkspaceConflictError()
        const file = await this.requireVersion(tx, versionId)
        tx.objectStore('versions').put({ ...file, inLibrary: true })
      }
      for (const receipt of progress.receipts ?? []) await this.putReceipt(tx, sessionId, 'tool', receipt.id, receipt.value)
      for (const request of progress.remoteRequests ?? []) await this.putReceipt(tx, sessionId, 'remote', request.id, request.value)
      const added = progress.completedTurn && progress.checkpoint && await this.enqueueCompletedTurn(tx, session,
        progress.checkpoint as NativeCheckPoint, progress.completedTurn, state)
      signal.throwIfAborted()
      return { queued: Boolean(added), journal: state.runJournal }
    })
    if (progress.goalTurn || progress.goalSettlement) this.emit({ type: 'goal', sessionId })
    this.emit({ type: 'checkpoint', sessionId })
    if (progress.localLibraryVersionIds?.length) this.emit({ type: 'files', sessionId })
    if (queued) this.emit({ type: 'conversation-outbox', sessionId })
    return journal
  }

  private async enqueueCompletedTurn(tx: IDBTransaction, session: NativeSession, checkpoint: NativeCheckPoint,
    completed: NativeCompletedTurn, state: NativeStoredConversation): Promise<boolean> {
    const outbox = tx.objectStore('conversationOutbox')
    if (state.localHead?.head === checkpoint.runId || await readRecord(outbox, checkpoint.runId)) return false
    const localBase: NativeConversationBase = state.localHead ?? { revision: state.revision }
    const attachments = checkpoint.turnsByMessage?.[completed.promptIndex]?.attachments?.map(item => item.versionId) ?? []
    const fileIds = [...new Set([...attachments, ...(completed.deliveryVersionIds ?? [])])].slice(0, 64)
    const selectedVersions = new Set(fileIds)
    const files: NativeConversationFile[] = []
    const intents: NativeTurnDelivery[] = []
    for (const versionId of fileIds) {
      if (!await readRecord(tx.objectStore('references'), [session.id, versionId])) continue
      const local = await readRecord<FileVersionRecord>(tx.objectStore('versions'), versionId)
      if (!local) continue
      const cloud = await this.readyCloudFile(tx, local)
      const parent = !cloud ? await this.deliveryParent(tx, local, selectedVersions) : undefined
      files.push({ version_id: versionId, state: cloud ? 'synced' : 'pending', name: safeFileName(local.name), mime: local.mime,
        bytes: local.bytes, sha256: local.sha256, source: local.source,
        resource_id: cloud?.resourceId, cloud_version_id: cloud?.versionId,
        parent_version_id: parent?.cloud?.versionId, parent_local_version_id: parent?.id })
      if (!cloud) intents.push({ sessionId: session.id, turnId: checkpoint.runId, versionId, file: publicVersion(local),
        operationId: crypto.randomUUID(), status: 'pending', parentVersionId: parent?.id })
    }
    const turn = completedConversationTurn(checkpoint, completed, files, localBase)
    if (!turn) return false
    const items = await readRecords<NativeConversationMutation>(outbox.index('session'), session.id)
    outbox.add({ kind: 'turn', sessionId: session.id, operationId: turn.id, sequence: this.nextConversationSequence(items),
      baseRevision: localBase.revision, baseHead: localBase.head, baseContextVersion: localBase.contextVersion,
      title: conversationTitle(session.title), turn } satisfies NativeConversationMutation)
    for (const item of intents) tx.objectStore('conversationDeliveries').add(item)
    tx.objectStore('conversationState').put({ ...state, movedTo: undefined, localHead: {
      revision: localBase.revision, head: turn.id, parent: turn.parent_turn_id, contextVersion: turn.context_version ?? localBase.contextVersion,
    } } satisfies NativeStoredConversation)
    return true
  }

  private async readyCloudFile(tx: IDBTransaction, version: FileVersionRecord): Promise<NativeCloudFile | undefined> {
    if (version.cloud) return version.cloud
    const sync = await readRecord<FileSyncRecord>(tx.objectStore('sync'), version.id)
    if (sync?.status === 'synced') return sync.cloud
    // Older clients stored automatic uploads only in their original delivery rows.
    const deliveries = await readRecords<NativeTurnDelivery>(tx.objectStore('conversationDeliveries').index('version'), version.id)
    return deliveries.find(entry => entry.status === 'synced')?.cloud
  }

  private async deliveryParent(tx: IDBTransaction, file: FileVersionRecord, selected: ReadonlySet<string>) {
    const versions = tx.objectStore('versions')
    const deliveries = tx.objectStore('conversationDeliveries').index('version')
    // Draft edits can form several local versions between two published files.
    // Link to the nearest ancestor that another browser can actually open.
    for (let id = file.parentVersionId; id;) {
      const parent = await readRecord<FileVersionRecord>(versions, id)
      if (!parent || parent.resourceId !== file.resourceId) return
      const cloud = await this.readyCloudFile(tx, parent)
      if (cloud || selected.has(id) || (await readRecords<NativeTurnDelivery>(deliveries, id)).some(delivery => delivery.status === 'pending')) {
        return { id, cloud }
      }
      id = parent.parentVersionId
    }
  }

  private async sessionFileHeads(tx: IDBTransaction, session: SessionRecord): Promise<Set<string>> {
    const localVersions = tx.objectStore('versions')
    const hidden = new Set(session.hiddenFileIds)
    const cloud = await this.readConversationFiles(tx, session.id)
    const fromCloudId = new Map(cloud.flatMap(file => file.cloud_version_id ? [[file.cloud_version_id, file.version_id] as const] : []))
    const revoked = new Set(cloud.filter(file => file.state === 'revoked').map(file => file.version_id))
    const parents = new Map(cloud.filter(file => file.state !== 'revoked').map(file => [
      file.version_id, file.parent_local_version_id ?? fromCloudId.get(file.parent_version_id ?? ''),
    ]))
    for (const { versionId } of await sessionReferences(tx, session.id)) {
      const version = await readRecord<FileVersionRecord>(localVersions, versionId)
      if (version && !revoked.has(versionId)) parents.set(versionId, version.parentVersionId ?? parents.get(versionId))
    }
    const heads = new Set([...parents.keys()].filter(id => !hidden.has(id)))
    for (const id of [...heads]) {
      const visited = new Set([id])
      for (let parent = parents.get(id); parent && !visited.has(parent); parent = parents.get(parent)) {
        visited.add(parent)
        heads.delete(parent)
      }
    }
    return heads
  }

  private async commitFilePatch<T>(sessionId: string, files: readonly NativeFilePatch[], operationId: string,
    receipt: (versions: readonly (NativeFileVersion | undefined)[]) => T, signal: AbortSignal): Promise<T> {
    return this.withFiles('exclusive', signal, async () => {
      const cached = await this.readReceipt<T>(sessionId, 'tool', operationId, signal)
      if (cached !== undefined) return cached
      const prepared = await Promise.all(files.map(async file => {
        if (file.kind === 'delete') return undefined
        const bytes = await file.blob.arrayBuffer()
        const version: FileVersionRecord = {
          id: crypto.randomUUID(), resourceId: file.parent?.resourceId ?? crypto.randomUUID(), parentVersionId: file.parent?.id,
          name: safeFileName(file.name), mime: file.blob.type, bytes: bytes.byteLength, sha256: await sha256(bytes),
          source: 'generated', createdAt: new Date().toISOString(), inLibrary: false, ownerSessionId: sessionId,
        }
        return { version, bytes, blob: file.blob }
      }))
      const value = receipt(prepared.map(file => file && publicVersion(file.version)))
      const staged: string[] = []
      let removed: string[]
      try {
        if (this.directory) {
          for (const file of prepared) {
            if (!file) continue
            staged.push(file.version.id)
            await stageFile(this.directory, file.version, file.blob, signal)
          }
        }
        signal.throwIfAborted()
        removed = await this.tx(['sessions', 'receipts', 'fileRevocations', ...conversationStores, ...fileStores], 'readwrite', async tx => {
          const session = await this.requireSession(tx, sessionId)
          if ((await this.readConversationState(tx, sessionId)).deleted) throw new Error('此会话已删除')
          const versions = tx.objectStore('versions')
          const resources = tx.objectStore('resources')
          const references = tx.objectStore('references')
          const hidden = new Set(session.hiddenFileIds)
          const affected = new Set<string>()
          const heads = files.some(file => file.parent) ? await this.sessionFileHeads(tx, session) : undefined
          for (const [index, file] of files.entries()) {
            if (file.parent) {
              const parent = await readRecord<FileVersionRecord>(versions, file.parent.id)
              if (!heads?.delete(file.parent.id) || parent?.resourceId !== file.parent.resourceId ||
                !await readRecord(references, [sessionId, file.parent.id])) throw new NativeWorkspaceConflictError()
            }
            const output = prepared[index]
            if (output) {
              const { version, bytes } = output
              versions.add(version)
              const resource = await readRecord<FileResourceRecord>(resources, version.resourceId)
              if (!resource || resource.head === version.parentVersionId) {
                resources.put({ id: version.resourceId, head: version.id })
              }
              references.put({ sessionId, versionId: version.id })
              if (!this.directory) tx.objectStore('fileBytes').add(bytes, version.id)
            } else if (file.kind === 'delete') {
              for (const id of file.hiddenVersionIds) hidden.add(id)
              const retained = new Set(file.retainedVersionIds)
              const related = await readRecords<FileVersionRecord>(versions.index('resource'), file.parent.resourceId)
              for (const version of related) {
                if (retained.has(version.id)) continue
                references.delete([sessionId, version.id])
                if (version.ownerSessionId !== sessionId) continue
                const { ownerSessionId: _, ...released } = version
                versions.put(released)
              }
              affected.add(file.parent.resourceId)
            }
          }
          if (hidden.size !== (session.hiddenFileIds?.length ?? 0)) {
            tx.objectStore('sessions').put({ ...session, hiddenFileIds: [...hidden] })
          }
          await this.putReceipt(tx, sessionId, 'tool', operationId, value)
          const inactive = await pruneVersions(tx, affected)
          signal.throwIfAborted()
          return inactive
        })
      } catch (error) {
        await deleteBytes(this.directory, staged)
        throw error
      }
      await deleteBytes(this.directory, removed)
      this.emit({ type: 'files', sessionId })
      return value
    })
  }

  private async commitFile(input: NativeFileCommit, signal: AbortSignal, sessionId?: string): Promise<NativeFileVersion> {
    return this.withFiles('exclusive', signal, async () => {
      const name = safeFileName(input.name)
      const content = await input.blob.arrayBuffer()
      const checksum = await sha256(content)
      signal.throwIfAborted()
      const existing = await this.tx(['receipts', 'versions'], 'readonly', async tx => {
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
      })
      if (existing) return existing

      const version: FileVersionRecord = {
        id: crypto.randomUUID(), resourceId: input.resourceId ?? crypto.randomUUID(), parentVersionId: input.parentVersionId,
        name, mime: input.blob.type, bytes: input.blob.size, sha256: checksum,
        source: input.source ?? 'generated', createdAt: new Date().toISOString(),
        inLibrary: sessionId === undefined, ownerSessionId: sessionId,
      }
      const published = publicVersion(version)
      try {
        if (this.directory) await stageFile(this.directory, version, input.blob, signal)
        signal.throwIfAborted()
        await this.tx(['sessions', 'checkpoints', 'receipts', 'fileRevocations', ...conversationStores, ...fileStores], 'readwrite', async tx => {
          const session = sessionId ? await this.requireSession(tx, sessionId) : undefined
          if (session && (await this.readConversationState(tx, session.id)).deleted) throw new Error('此会话已删除')
          const resources = tx.objectStore('resources')
          const resource = await readRecord<FileResourceRecord>(resources, version.resourceId)
          if (input.resourceId || input.parentVersionId) {
            if (!input.resourceId || !input.parentVersionId) throw new NativeWorkspaceConflictError()
            const parent = await readRecord<FileVersionRecord>(tx.objectStore('versions'), input.parentVersionId)
            const current = session
              ? (await this.sessionFileHeads(tx, session)).has(input.parentVersionId) &&
                await readRecord(tx.objectStore('references'), [session.id, input.parentVersionId])
              : resource?.head === input.parentVersionId
            if (parent?.resourceId !== input.resourceId || !current) throw new NativeWorkspaceConflictError()
          }
          tx.objectStore('versions').add(version)
          if (!resource || resource.head === version.parentVersionId) {
            resources.put({ id: version.resourceId, head: version.id })
          }
          if (!this.directory) tx.objectStore('fileBytes').add(content, version.id)
          if (session) {
            tx.objectStore('references').put({ sessionId: session.id, versionId: version.id })
            if ('checkpoint' in input) this.putCheckpoint(tx, session, input.checkpoint)
            if (input.operation) {
              const value = 'receipt' in input.operation ? input.operation.receipt(published) : input.operation.value
              await this.putReceipt(tx, session.id, 'tool', input.operation.id, value, version.id)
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

  private async setReference(sessionId: string, versionId: string, attach: boolean, signal: AbortSignal): Promise<void> {
    await this.withFiles('exclusive', signal, async () => {
      const deleted = await this.tx(['sessions', ...fileStores], 'readwrite', async tx => {
        const session = await this.requireSession(tx, sessionId)
        const version = await this.requireVersion(tx, versionId)
        const references = tx.objectStore('references')
        if (attach) {
          if (version.projectFile && version.projectFile.projectId !== session.projectId && !version.inLibrary &&
              !await readRecord(references, [sessionId, versionId])) {
            throw new Error('此文件版本不属于当前会话或项目。')
          }
          references.put({ sessionId, versionId })
          if (session.hiddenFileIds?.includes(versionId)) {
            tx.objectStore('sessions').put({ ...session, hiddenFileIds: session.hiddenFileIds.filter(id => id !== versionId) })
          }
        } else references.delete([sessionId, versionId])
        const removed = attach ? [] : await pruneVersions(tx, new Set([version.resourceId]))
        signal.throwIfAborted()
        return removed
      })
      await deleteBytes(this.directory, deleted)
    })
    this.emit({ type: 'files', sessionId })
  }

  private async visibleFile(tx: IDBTransaction, file: FileVersionRecord): Promise<boolean> {
    if (file.projectFile) return file.inLibrary
    if (file.inLibrary || !file.ownerSessionId) return true
    const sessions = tx.objectStore('sessions')
    if (!(await readRecord<SessionRecord>(sessions, file.ownerSessionId))?.legacy) return true
    for (const key of await readKeys(tx.objectStore('references').index('version'), file.id)) {
      const [sessionId] = key as string[]
      if (!(await readRecord<SessionRecord>(sessions, sessionId))?.legacy) return true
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

  private withProjectActivity<T>(projectId: string, mode: LockMode, signal: AbortSignal, work: () => Promise<T>): Promise<T> {
    signal.throwIfAborted()
    return navigator.locks.request(`${this.namespace}:project-activity:${projectId}`, { mode, ifAvailable: true }, lock => {
      signal.throwIfAborted()
      if (!lock) throw new NativeProjectFilesBusyError()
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
