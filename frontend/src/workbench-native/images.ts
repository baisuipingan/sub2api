import type { ImageContent, Message } from '@earendil-works/pi-ai'
import { OFFICE_FILE_BYTES } from './office/protocol'

export const maxWorkbenchImageCount = 4
const maxEncodedImageBytes = 700 * 1024
const maxImageSide = 2048
const maxImagePixels = 16_000_000
const maxImageHeaderBytes = 1024 * 1024

export function imageInputEnabled(mime: string) {
  return mime === 'image/png' || mime === 'image/jpeg'
}

function isImageFile(file: File) {
  return file.type.startsWith('image/') || /\.(png|jpe?g|webp|gif|svg)$/i.test(file.name)
}

function dimensionsOf(bytes: Uint8Array, mime: string): { width: number; height: number } | undefined {
  if (mime === 'image/png' && bytes.length >= 24 &&
      bytes[0] === 0x89 && bytes[1] === 0x50 && bytes[2] === 0x4e && bytes[3] === 0x47 &&
      bytes[12] === 0x49 && bytes[13] === 0x48 && bytes[14] === 0x44 && bytes[15] === 0x52) {
    const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
    return { width: view.getUint32(16), height: view.getUint32(20) }
  }
  if (mime !== 'image/jpeg' || bytes.length < 4 || bytes[0] !== 0xff || bytes[1] !== 0xd8) return
  let offset = 2
  while (offset + 4 < bytes.length) {
    if (bytes[offset] !== 0xff) { offset++; continue }
    while (bytes[offset] === 0xff) offset++
    const marker = bytes[offset++]
    if (marker === 0xd9 || marker === 0xda) return
    if (marker === 0xd8 || marker === 0x01 || (marker >= 0xd0 && marker <= 0xd7)) continue
    if (offset + 1 >= bytes.length) return
    const length = (bytes[offset]! << 8) | bytes[offset + 1]!
    if (length < 2 || offset + length > bytes.length) return
    if ([0xc0, 0xc1, 0xc2, 0xc3, 0xc5, 0xc6, 0xc7, 0xc9, 0xca, 0xcb, 0xcd, 0xce, 0xcf].includes(marker)) {
      if (length < 7) return
      return { height: (bytes[offset + 3]! << 8) | bytes[offset + 4]!, width: (bytes[offset + 5]! << 8) | bytes[offset + 6]! }
    }
    offset += length
  }
}

async function makeModelImage(file: File, signal: AbortSignal): Promise<ImageContent> {
  signal.throwIfAborted()
  if (file.size <= 0 || file.size > OFFICE_FILE_BYTES || !imageInputEnabled(file.type)) {
    throw new Error('图片附件须为 24 MiB 以内的 PNG 或 JPEG 文件。')
  }
  const header = new Uint8Array(await file.slice(0, maxImageHeaderBytes).arrayBuffer())
  const dimensions = dimensionsOf(header, file.type)
  if (!dimensions || dimensions.width <= 0 || dimensions.height <= 0 ||
      dimensions.width > maxImagePixels / dimensions.height) {
    throw new Error('图片格式无效或分辨率超过 16 百万像素。')
  }
  signal.throwIfAborted()
  const bitmap = await createImageBitmap(file, { imageOrientation: 'from-image' })
  try {
    signal.throwIfAborted()
    if (bitmap.width !== dimensions.width || bitmap.height !== dimensions.height) {
      throw new Error('图片尺寸与文件头不匹配。')
    }
    const scale = Math.min(1, maxImageSide / Math.max(bitmap.width, bitmap.height))
    const canvas = new OffscreenCanvas(Math.max(1, Math.round(bitmap.width * scale)), Math.max(1, Math.round(bitmap.height * scale)))
    const context = canvas.getContext('2d')
    if (!context) throw new Error('当前浏览器无法处理图片。')
    context.fillStyle = '#fff'
    context.fillRect(0, 0, canvas.width, canvas.height)
    context.drawImage(bitmap, 0, 0, canvas.width, canvas.height)
    for (const quality of [0.84, 0.72, 0.58]) {
      signal.throwIfAborted()
      const blob = await canvas.convertToBlob({ type: 'image/jpeg', quality })
      if (blob.size <= maxEncodedImageBytes) {
        const bytes = new Uint8Array(await blob.arrayBuffer())
        let binary = ''
        for (let offset = 0; offset < bytes.length; offset += 32 * 1024) {
          binary += String.fromCharCode(...bytes.subarray(offset, offset + 32 * 1024))
        }
        return { type: 'image', data: btoa(binary), mimeType: 'image/jpeg' }
      }
    }
    throw new Error('压缩后的图片仍过大，请缩小图片或减少附件数量。')
  } finally {
    bitmap.close()
  }
}

export async function makeUserMessage(prompt: string, files: File[], signal: AbortSignal): Promise<Message> {
  const images = files.filter(isImageFile)
  if (images.length > maxWorkbenchImageCount) throw new Error(`一轮最多添加 ${maxWorkbenchImageCount} 张图片。`)
  const contents: Array<{ type: 'text'; text: string } | ImageContent> = [{ type: 'text', text: prompt }]
  let encodedBytes = 0
  for (const image of images) {
    const content = await makeModelImage(image, signal)
    const bytes = Math.ceil(content.data.length * 3 / 4)
    encodedBytes += bytes
    if (encodedBytes > maxEncodedImageBytes) throw new Error('图片附件合计过大，请减少数量或缩小图片。')
    contents.push(content)
  }
  return { role: 'user', content: contents, timestamp: Date.now() }
}

export function estimateContextTokens(messages: Message[]) {
  const textOnly = messages.map(message => {
    if (message.role === 'user' && Array.isArray(message.content)) {
      return { ...message, content: message.content.filter(part => part.type !== 'image') }
    }
    return message
  })
  const imageCount = messages.reduce((total, message) => total + (
    message.role === 'user' && Array.isArray(message.content)
      ? message.content.filter(part => part.type === 'image').length
      : 0
  ), 0)
  return Math.ceil(JSON.stringify(textOnly).length / 2) + imageCount * 1800
}
