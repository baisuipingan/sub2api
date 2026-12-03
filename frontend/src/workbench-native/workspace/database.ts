import type { NativeFileVersion } from './types'
import type { NativeRunEvent } from '../protocol'

export const nativeWorkspaceMarkerPrefix = 'hahacode-native-workspace-present:'

export interface FileVersionRecord extends NativeFileVersion {
  ownerSessionId?: string
  projectFile?: { projectId: string; path: string }
}

export interface FileResourceRecord {
  id: string
  head: string
}

export interface FileReferenceRecord {
  sessionId: string
  versionId: string
}

export interface ReceiptRecord {
  sessionId: string
  kind: 'tool' | 'remote'
  id: string
  value: unknown
  fileVersionId?: string
  projectWrite?: { projectId: string; signature: string }
}

export interface RunEventRecord {
  sessionId: string
  kind: 'run-event'
  id: number
  event: NativeRunEvent
}

export interface CheckpointRecord {
  sessionId: string
  value: unknown
}

export type Store = 'sessions' | 'retiredSessions' | 'checkpoints' | 'receipts' | 'resources' | 'versions' | 'references' | 'sync' | 'fileBytes'
  | 'conversationState' | 'conversationChanges' | 'conversationOutbox' | 'conversationDeliveries' | 'fileRevocations'

type RequestSource = IDBObjectStore | IDBIndex

export function readRecord<T>(source: RequestSource, key: IDBValidKey): Promise<T | undefined> {
  return result<T | undefined>(source.get(key))
}

export function readRecords<T>(source: RequestSource, key?: IDBValidKey | IDBKeyRange, count?: number): Promise<T[]> {
  return result<T[]>(source.getAll(key, count))
}

export function readKeys(source: RequestSource, key?: IDBValidKey): Promise<IDBValidKey[]> {
  return result(source.getAllKeys(key))
}

function result<T>(request: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => reject(request.error)
  })
}

export function openDatabase(name: string): Promise<IDBDatabase> {
  const request = indexedDB.open(name, 4)
  request.onupgradeneeded = event => {
    const db = request.result
    if (event.oldVersion === 0) {
      db.createObjectStore('sessions', { keyPath: 'id' })
      db.createObjectStore('retiredSessions', { keyPath: 'id' })
      db.createObjectStore('checkpoints', { keyPath: 'sessionId' })
      const receipts = db.createObjectStore('receipts', { keyPath: ['sessionId', 'kind', 'id'] })
      receipts.createIndex('session', 'sessionId')
      db.createObjectStore('resources', { keyPath: 'id' })
      const versions = db.createObjectStore('versions', { keyPath: 'id' })
      versions.createIndex('resource', 'resourceId')
      versions.createIndex('owner', 'ownerSessionId')
      const references = db.createObjectStore('references', { keyPath: ['sessionId', 'versionId'] })
      references.createIndex('session', 'sessionId')
      references.createIndex('version', 'versionId')
      db.createObjectStore('sync', { keyPath: 'versionId' })
    }
    if (event.oldVersion < 2) db.createObjectStore('fileBytes')
    if (event.oldVersion < 3) {
      db.createObjectStore('conversationState', { keyPath: 'sessionId' })
      db.createObjectStore('conversationChanges', { keyPath: ['sessionId', 'revision'] }).createIndex('session', 'sessionId')
      db.createObjectStore('conversationOutbox', { keyPath: 'operationId' }).createIndex('session', 'sessionId')
      db.createObjectStore('conversationDeliveries', { keyPath: ['sessionId', 'turnId', 'versionId'] }).createIndex('session', 'sessionId')
    }
    if (event.oldVersion < 4) {
      db.createObjectStore('fileRevocations')
      request.transaction!.objectStore('versions').createIndex('cloudResource', 'cloud.resourceId')
      request.transaction!.objectStore('conversationDeliveries').createIndex('version', 'versionId')
    }
  }
  return result(request)
}

export async function runTransaction<T>(
  db: IDBDatabase,
  stores: Store[],
  mode: IDBTransactionMode,
  work: (tx: IDBTransaction) => Promise<T>,
): Promise<T> {
  const tx = db.transaction(stores, mode, mode === 'readwrite' ? { durability: 'strict' } : undefined)
  const completed = new Promise<void>((resolve, reject) => {
    tx.oncomplete = () => resolve()
    tx.onabort = () => reject(tx.error || new DOMException('事务已中止', 'AbortError'))
  })
  // An individual request can reject before its following transaction abort.
  void completed.catch(() => {})
  try {
    const value = await work(tx)
    await completed
    return value
  } catch (error) {
    try { tx.abort() } catch { /* Already completed or aborted by IndexedDB. */ }
    await completed.catch(() => {})
    throw error
  }
}
