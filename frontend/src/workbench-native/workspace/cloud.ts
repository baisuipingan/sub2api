import { refreshAuthTokens } from '@/api/tokenRefresh'
import { buildApiUrl } from '@/api/url'
import { combineNativeSignals } from '../abort'
import { safeFileName, sha256, validateNativeFileDelivery } from './files'
import type { NativeCloudFile, NativeCloudUpload } from './types'

const resources = '/workbench/chat/resources'
// Matches the existing OfficeResourceMaxBytes server limit for this API.
const maxCloudBytes = 24 * 1024 * 1024
const requestTimeoutMs = 10_000
const fileTransferTimeoutMs = 90_000

export function isRetryableWorkbenchRequest(error: unknown): boolean {
  const failure = error as { status?: number; retryable?: boolean } | undefined
  if (typeof failure?.retryable === 'boolean') return failure.retryable
  const status = failure?.status
  return error instanceof TypeError || (error instanceof DOMException && error.name === 'TimeoutError') ||
    status === 408 || status === 429 || (status !== undefined && status >= 500)
}

function deadline(signal: AbortSignal | null | undefined, timeoutMs: number): AbortSignal {
  const timeout = AbortSignal.timeout(timeoutMs)
  return signal ? combineNativeSignals([signal, timeout]) : timeout
}

// Auth refresh is shared with other tabs. Bound the caller's wait without
// cancelling the underlying refresh or invalidating another caller's session.
async function waitForRefresh(token: string, signal: AbortSignal): Promise<void> {
  signal.throwIfAborted()
  await new Promise<void>((resolve, reject) => {
    const aborted = () => {
      signal.removeEventListener('abort', aborted)
      reject(signal.reason)
    }
    signal.addEventListener('abort', aborted, { once: true })
    void refreshAuthTokens({ failedAccessToken: token }).then(() => resolve(), reject)
      .finally(() => signal.removeEventListener('abort', aborted))
  })
}

export interface NativeCloudResource extends NativeCloudFile {
  name: string
  mime: string
  createdAt: string
  source?: 'upload' | 'generated'
}

export interface NativeCloudDownload {
  versionId: string
  name: string
  mime: string
  createdAt?: string
  bytes?: number
  sha256?: string
}

export async function downloadNativeCloudFile(resource: NativeCloudDownload, accessURL: string, signal?: AbortSignal): Promise<File> {
  const url = new URL(accessURL)
  const sameOriginHTTP = url.protocol === 'http:' && url.origin === location.origin
  if ((url.protocol !== 'https:' && !sameOriginHTTP) || url.username || url.password) throw new Error('云端文件下载地址有误')
  const abort = deadline(signal, fileTransferTimeoutMs)
  const response = await fetch(url, { signal: abort, credentials: 'omit', referrerPolicy: 'no-referrer', cache: 'no-store', redirect: 'error' })
  return readNativeCloudDownload(resource, response, abort)
}

async function readNativeCloudDownload(resource: NativeCloudDownload, response: Response, abort: AbortSignal, allowEmpty = false): Promise<File> {
  if (resource.bytes !== undefined && (!Number.isSafeInteger(resource.bytes) || resource.bytes < (allowEmpty ? 0 : 1) || resource.bytes > maxCloudBytes)) {
    await response.body?.cancel().catch(() => {})
    throw new Error('云端文件大小有误')
  }
  if (!response.ok || !response.body) throw new Error(`云端文件下载失败（${response.status}）`)
  const chunks: Uint8Array[] = []
  const reader = response.body.getReader()
  let length = 0
  try {
    while (true) {
      const chunk = await reader.read()
      if (chunk.done) break
      length += chunk.value.length
      if (length > (resource.bytes ?? maxCloudBytes)) throw new Error('云端文件大小与声明不符')
      chunks.push(chunk.value)
    }
  } finally {
    await reader.cancel().catch(() => {})
    reader.releaseLock()
  }
  const file = new File(chunks, safeFileName(resource.name), {
    type: resource.mime, lastModified: resource.createdAt ? Date.parse(resource.createdAt) : undefined,
  })
  if ((resource.bytes !== undefined && length !== resource.bytes) ||
      (resource.sha256 && await sha256(await file.arrayBuffer()) !== resource.sha256)) throw new Error('云端文件内容校验失败')
  abort.throwIfAborted()
  return file
}

type WireResource = {
  id: string
  version_id: string
  bytes: number
  sha256: string
  name: string
  mime: string
  created_at: string
  source?: 'upload' | 'generated'
}

function resourceFromWire(value: WireResource): NativeCloudResource {
  if (!value?.id || !value.version_id || !Number.isSafeInteger(value.bytes) || value.bytes <= 0 ||
      value.bytes > maxCloudBytes || !/^[a-f0-9]{64}$/.test(value.sha256)) {
    throw new Error('云端返回的文件信息有误')
  }
  return {
    resourceId: value.id, versionId: value.version_id, bytes: value.bytes, sha256: value.sha256,
    name: safeFileName(value.name), mime: value.mime, createdAt: value.created_at, source: value.source,
  }
}

function accountId(token: string): string {
  try {
    const payload = token.split('.')[1]
    const claims = JSON.parse(atob(payload.replace(/-/g, '+').replace(/_/g, '/'))) as { user_id?: number }
    return Number.isSafeInteger(claims.user_id) ? String(claims.user_id) : ''
  } catch {
    return ''
  }
}

export function assertWorkbenchAccountToken(userId: string | number, token = localStorage.getItem('auth_token') || '') {
  // The server validates the token signature. This check keeps data from the
  // current workspace from being sent using another tab's session.
  if (accountId(token) !== String(userId)) throw new Error('登录账号已改变，请重新打开工作区')
  return token
}

export function createWorkbenchAccountRequest(userId: string | number) {
  const accessToken = () => assertWorkbenchAccountToken(userId)

  async function sendRequest(path: string, init: RequestInit, signal: AbortSignal): Promise<Response> {
    const send = (token: string) => {
      const headers = new Headers(init.headers)
      headers.set('Authorization', `Bearer ${token}`)
      if (!headers.has('Accept')) headers.set('Accept', 'application/json')
      return fetch(buildApiUrl(path), { ...init, signal, headers, cache: 'no-store', redirect: 'error' })
    }
    signal.throwIfAborted()
    const token = accessToken()
    let response = await send(token)
    if (response.status === 401) {
      await response.body?.cancel().catch(() => {})
      signal.throwIfAborted()
      accessToken()
      await waitForRefresh(token, signal)
      signal.throwIfAborted()
      response = await send(accessToken())
    }
    signal.throwIfAborted()
    accessToken()
    return response
  }

  async function decode<T>(response: Response, signal: AbortSignal): Promise<T> {
    const payload = await response.json().catch(() => undefined) as {
      code: number; data: T; message?: string; reason?: string; error?: { message?: string; code?: string; retryable?: boolean }
    } | undefined
    signal.throwIfAborted()
    if (!response.ok || payload?.code !== 0) {
      throw Object.assign(new Error(payload?.message || payload?.error?.message || `工作台请求失败（${response.status}）`), {
        status: response.status, data: payload?.data, reason: payload?.reason || payload?.error?.code,
        retryable: typeof payload?.error?.retryable === 'boolean' ? payload.error.retryable : undefined,
        retryAfterSeconds: Number(response.headers.get('Retry-After')) || undefined,
      })
    }
    accessToken()
    return payload.data
  }

  async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
    const signal = deadline(init.signal, init.body instanceof FormData ? fileTransferTimeoutMs : requestTimeoutMs)
    return decode<T>(await sendRequest(path, init, signal), signal)
  }

  async function requestIfChanged<T>(
    path: string,
    revision: number,
    signal?: AbortSignal,
    archiveRevision?: number,
    pinRevision?: number,
  ): Promise<T | undefined> {
    let version = String(revision)
    if (pinRevision) {
      version = `${revision}:${archiveRevision ?? 0}:${pinRevision}`
    } else if (archiveRevision) {
      version = `${revision}:${archiveRevision}`
    }
    const headers = revision > 0 ? { 'If-None-Match': `"${version}"` } : undefined
    const timeout = deadline(signal, requestTimeoutMs)
    const response = await sendRequest(path, { headers }, timeout)
    if (response.status === 304) return
    return decode<T>(response, timeout)
  }

  async function download(path: string, resource: NativeCloudDownload, signal?: AbortSignal): Promise<File> {
    const abort = deadline(signal, fileTransferTimeoutMs)
    const response = await sendRequest(path, { headers: { Accept: 'application/octet-stream' } }, abort)
    if (!response.ok) await decode<never>(response, abort)
    const file = await readNativeCloudDownload(resource, response, abort, true)
    accessToken()
    return file
  }

  return { request, requestIfChanged, download, assertAccount: accessToken }
}

/** Instantiate in the authenticated window. File sync uses the logged-in account's JWT. */
export function createNativeCloudFiles(userId: string | number): {
  upload: NativeCloudUpload
  uploadDelivery: (file: File, identity: { sessionId: string; turnId: string; versionId: string }, signal?: AbortSignal) => Promise<NativeCloudResource>
  list: (cursor?: string, signal?: AbortSignal) => Promise<{ files: NativeCloudResource[]; nextCursor?: string }>
  download: (resource: NativeCloudDownload, signal?: AbortSignal) => Promise<File>
  delete: (resourceId: string, signal?: AbortSignal) => Promise<void>
} {
  const { request, assertAccount } = createWorkbenchAccountRequest(userId)

  return {
    async upload(file, idempotencyKey, signal) {
      await validateNativeFileDelivery(file)
      signal?.throwIfAborted()
      const body = new FormData()
      body.append('file', file)
      return resourceFromWire(await request<WireResource>(resources, {
        method: 'POST', headers: { 'Idempotency-Key': idempotencyKey }, body, signal,
      }))
    },

    async uploadDelivery(file, identity, signal) {
      if (file.size <= 0 || file.size > maxCloudBytes) throw new Error('云端单文件大小须在 24 MiB 以内')
      const body = new FormData()
      body.append('file', file)
      const headers = {
        'X-Workbench-Conversation-ID': identity.sessionId,
        'X-Workbench-Turn-ID': identity.turnId,
        'X-Workbench-File-Version-ID': identity.versionId,
      }
      return resourceFromWire(await request<WireResource>(resources, { method: 'POST', headers, body, signal }))
    },

    async list(cursor, signal) {
      const query = new URLSearchParams({ limit: '40' })
      if (cursor) query.set('cursor', cursor)
      const page = await request<{ items: WireResource[]; next_cursor?: string }>(`${resources}?${query}`, { signal })
      return { files: page.items.map(resourceFromWire), nextCursor: page.next_cursor }
    },

    async download(resource, signal) {
      const grant = await request<{ url: string }>(`${resources}/${encodeURIComponent(resource.versionId)}/access`, { signal })
      const file = await downloadNativeCloudFile(resource, grant.url, signal)
      assertAccount()
      return file
    },

    async delete(resourceId, signal) {
      try {
        await request(`${resources}/${encodeURIComponent(resourceId)}`, { method: 'DELETE', signal })
      } catch (error) {
        if ((error as { status?: number })?.status !== 404) throw error
        assertAccount()
      }
    },
  }
}
