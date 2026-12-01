import { afterEach, expect, it, vi } from 'vitest'
import { createNativeDeliveries } from '../deliveries'
import type { NativeWorkspace } from '../index'
import type { NativeTurnDelivery } from '../types'

afterEach(() => {
  vi.unstubAllGlobals()
  localStorage.clear()
})

it('leaves a full-quota delivery pending for explicit retry and allows a child delivery to proceed', async () => {
  const sessionId = '2294478c-87ad-4b19-a485-07f59f829909'
  const turnId = 'a98a415c-c5ec-447c-929d-9ebc12e14df9'
  const checksum = 'a'.repeat(64)
  const createDelivery = (versionId: string): NativeTurnDelivery => ({
    sessionId, cloudSessionId: sessionId, turnId, versionId, operationId: versionId, status: 'pending',
    file: { id: versionId, resourceId: 'resource', sha256: checksum, bytes: 4, name: 'x.txt', mime: 'text/plain',
      createdAt: '2026-12-01T00:00:00Z', inLibrary: false, source: 'generated' },
  })
  const parent = createDelivery('base')
  const child = { ...createDelivery('child'), parentVersionId: parent.versionId }
  const workspace = {
    listPendingDeliveries: vi.fn(async () => [parent, child].filter(item => item.status === 'pending')),
    readFile: vi.fn(async () => new File(['data'], 'x.txt', { type: 'text/plain' })),
    rememberDeliveryUpload: vi.fn(async () => {}),
    markDeliveryUploaded: vi.fn(async (entry: NativeTurnDelivery) => { entry.status = 'synced' }),
    recordDeliveryFailure: vi.fn(async (entry: NativeTurnDelivery, message: string, retryable: boolean) => {
      entry.error = message
      entry.retryable = retryable
    }),
  }
  let quotaFull = true
  const fetch = vi.fn(async (_path: string, init: RequestInit) => {
    const version = new Headers(init.headers).get('X-Workbench-File-Version-ID')
    if (version === 'base' && quotaFull) {
      return Response.json({ error: { code: 'FILE_QUOTA_EXCEEDED', retryable: false, message: '文件配额已满' } }, { status: 429 })
    }
    return Response.json({ code: 0, data: { id: 'saved-resource', version_id: version, bytes: 4,
      sha256: checksum, name: 'x.txt', mime: 'text/plain' } })
  })
  vi.stubGlobal('fetch', fetch)
  vi.stubGlobal('navigator', { locks: { request: async (_name: string, _options: LockOptions, run: () => Promise<void>) => run() } })
  localStorage.setItem('auth_token', `header.${btoa(JSON.stringify({ user_id: 42 }))}.signature`)
  const deliveries = createNativeDeliveries(42, workspace as unknown as NativeWorkspace)

  await expect(deliveries.flush({ retry: true })).rejects.toThrow('文件配额已满')
  expect(workspace.recordDeliveryFailure).toHaveBeenCalledWith(parent, '文件配额已满', false)
  expect(workspace.markDeliveryUploaded).toHaveBeenCalledWith(child, expect.objectContaining({ versionId: 'child' }))
  expect(fetch).toHaveBeenCalledTimes(3)
  await deliveries.flush({ retry: true })
  expect(fetch).toHaveBeenCalledTimes(3)
  quotaFull = false
  await deliveries.flush({ retry: true, retryFailed: true })
  expect(workspace.markDeliveryUploaded).toHaveBeenCalledWith(parent, expect.objectContaining({ versionId: 'base' }))
})
