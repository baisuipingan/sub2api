import type { ImageContent } from '@earendil-works/pi-ai'
import { afterEach, expect, it, vi } from 'vitest'
import type { NativeCheckPoint } from '../../protocol'
import { loadConversationImageInputs } from '../historyImages'

const mocks = vi.hoisted(() => ({
  download: vi.fn(),
  modelImage: vi.fn(),
}))
vi.mock('../cloud', async importOriginal => ({
  ...(await importOriginal<typeof import('../cloud')>()),
  downloadNativeCloudFile: mocks.download,
}))
vi.mock('../../images', async importOriginal => ({
  ...(await importOriginal<typeof import('../../images')>()),
  makeUserMessage: mocks.modelImage,
}))

afterEach(() => vi.resetAllMocks())

it('hydrates an immutable cloud image for request context without storing its bytes in the checkpoint', async () => {
  const message = { role: 'user' as const, content: 'Look at the report image', timestamp: 100 }
  const checkpoint: NativeCheckPoint = {
    version: 1, runId: 'turn', status: 'running', messages: [message], modelCalls: 0, toolCalls: 0,
    policy: { model: { id: 'vision-model', supports_vision: true }, reasoning: '', webSearch: false, office: false,
      maxModelCalls: 24, maxToolCalls: 64 },
    turnsByMessage: { 0: { runId: 'turn', attachments: [{ versionId: 'image-id', name: 'report.png' }] } },
  }
  const file = { state: 'synced' as const, version_id: 'image-id', cloud_version_id: 'cloud-id', resource_id: 'cloud-resource',
    name: 'report.png', mime: 'image/png', sha256: 'a'.repeat(64), bytes: 4 }
  const lease = { listFiles: vi.fn(async () => []), listConversationFiles: vi.fn(async () => [file]), readFile: vi.fn() }
  const image: ImageContent = { type: 'image', data: 'image-data', mimeType: 'image/jpeg' }
  const signal = new AbortController().signal
  const request = vi.fn(async () => Response.json({ data: { url: 'https://objects.example/report.png' } }))
  const cache = new Map<string, ImageContent | null>()
  mocks.download.mockResolvedValue(new File(['file'], file.name, { type: file.mime }))
  mocks.modelImage.mockResolvedValue({ ...message, content: [image] })
  const messages = await loadConversationImageInputs(lease, checkpoint, { signal, request, cache })

  expect(messages[0]).toMatchObject({ ...message, content: [{ type: 'text', text: message.content }, image] })
  expect(mocks.download).toHaveBeenCalledWith({
    versionId: file.cloud_version_id, bytes: file.bytes, name: file.name, mime: file.mime, sha256: file.sha256,
  }, 'https://objects.example/report.png', expect.any(AbortSignal))
  expect(checkpoint.messages).toEqual([message])
  await expect(loadConversationImageInputs(lease, checkpoint, { signal, request, cache })).resolves.toEqual(messages)
  expect(request).toHaveBeenCalledOnce()
})
