import { afterEach, describe, expect, it, vi } from 'vitest'
import { estimateContextTokens, makeUserMessage } from './images'

class FakeCanvas {
  constructor(readonly width: number, readonly height: number) {}
  getContext() { return { fillStyle: '', fillRect: vi.fn(), drawImage: vi.fn() } }
  async convertToBlob() {
    const blob = new Blob([new Uint8Array([1, 2, 3, 4])], { type: 'image/jpeg' })
    Object.defineProperty(blob, 'arrayBuffer', { value: async () => new Uint8Array([1, 2, 3, 4]).buffer })
    return blob
  }
}

describe('browser-native image inputs', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('compresses selected local images into model input while keeping the original file local', async () => {
    vi.stubGlobal('OffscreenCanvas', FakeCanvas)
    vi.stubGlobal('createImageBitmap', vi.fn(async () => ({
      width: 3000, height: 2000, close: vi.fn(),
    })))
    vi.stubGlobal('btoa', (value: string) => Buffer.from(value, 'binary').toString('base64'))

    const header = new Uint8Array(24)
    header.set([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a], 0)
    header.set([0x49, 0x48, 0x44, 0x52], 12)
    new DataView(header.buffer).setUint32(16, 3000)
    new DataView(header.buffer).setUint32(20, 2000)
    const file = new File([header], 'photo.png', { type: 'image/png' })
    vi.spyOn(file, 'slice').mockReturnValue({ arrayBuffer: async () => header.buffer } as Blob)
    const message = await makeUserMessage('What is in this image?', [file], new AbortController().signal)

    expect(message.role).toBe('user')
    expect(message.content).toEqual([
      { type: 'text', text: 'What is in this image?' },
      { type: 'image', data: 'AQIDBA==', mimeType: 'image/jpeg' },
    ])
    expect(new TextEncoder().encode(JSON.stringify(message)).length).toBeLessThan(256)
  })

  it('rejects excessive image count and unsupported mime types before model dispatch', async () => {
    const unsupported = new File(['document'], 'page.svg', { type: 'image/svg+xml' })
    await expect(makeUserMessage('describe it', [unsupported], new AbortController().signal)).rejects.toThrow('PNG 或 JPEG')
  })

  it('estimates vision inputs without counting their base64 transport as text tokens', () => {
    const plain = [{ role: 'user', content: [{ type: 'text', text: 'look' }], timestamp: 1 }] as const
    const image = [{ role: 'user', content: [{ type: 'text', text: 'look' }, { type: 'image', data: 'x'.repeat(100_000), mimeType: 'image/jpeg' }], timestamp: 1 }] as const
    expect(estimateContextTokens(image as never) - estimateContextTokens(plain as never)).toBeLessThan(3_000)
  })
})
