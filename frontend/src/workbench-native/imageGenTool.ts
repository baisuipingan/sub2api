import type { AgentToolResult } from '@earendil-works/pi-agent-core'
import { buildApiUrl } from '@/api/url'
import type { NativeImageGenPolicy } from './imageGenConfig'
import type { NativeImageProgressEvent } from './protocol'
import type { NativeSessionLease } from './workspace'
import { safeFileName } from './workspace/files'

export type ImageGenToolResult = AgentToolResult<Record<string, unknown>>
export type ImageGenFetch = (path: string, init: RequestInit) => Promise<Response>

const MAX_REFERENCE_IMAGES = 5
const MAX_REFERENCE_BYTES = 16 * 1024 * 1024
const IMAGE_GEN_TIMEOUT_MS = 240_000

function combineSignals(signals: Array<AbortSignal | undefined>): AbortSignal | undefined {
  const active = signals.filter((s): s is AbortSignal => Boolean(s))
  if (!active.length) return undefined
  if (active.length === 1) return active[0]
  return AbortSignal.any(active)
}

function imageMimeFromNameOrType(file: File): string | undefined {
  const type = file.type.toLowerCase()
  if (type === 'image/png' || type === 'image/jpeg' || type === 'image/webp' || type === 'image/gif') {
    return type
  }
  if (type === 'image/jpg') return 'image/jpeg'
  const lower = file.name.toLowerCase()
  if (lower.endsWith('.png')) return 'image/png'
  if (lower.endsWith('.jpg') || lower.endsWith('.jpeg')) return 'image/jpeg'
  if (lower.endsWith('.webp')) return 'image/webp'
  if (lower.endsWith('.gif')) return 'image/gif'
  return undefined
}

async function readFileBytes(file: File): Promise<Uint8Array> {
  if (typeof file.arrayBuffer === 'function') {
    return new Uint8Array(await file.arrayBuffer())
  }
  const buffer = await new Promise<ArrayBuffer>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result as ArrayBuffer)
    reader.onerror = () => reject(reader.error ?? new Error('无法读取参考图像内容'))
    reader.readAsArrayBuffer(file)
  })
  return new Uint8Array(buffer)
}

function bytesToBase64(bytes: Uint8Array): string {
  let binary = ''
  const chunkSize = 32 * 1024
  for (let i = 0; i < bytes.length; i += chunkSize) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunkSize))
  }
  return btoa(binary)
}

export function base64ToBytes(b64: string): Uint8Array {
  const cleaned = b64.trim()
  const binary = atob(cleaned)
  const out = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) {
    out[i] = binary.charCodeAt(i)
  }
  return out
}

function mimeFromOutputFormat(format?: string): string {
  switch ((format ?? '').toLowerCase()) {
    case 'webp': return 'image/webp'
    case 'jpeg':
    case 'jpg': return 'image/jpeg'
    case 'gif': return 'image/gif'
    default: return 'image/png'
  }
}

function extensionForFormat(format?: string): string {
  switch ((format ?? '').toLowerCase()) {
    case 'webp': return '.webp'
    case 'jpeg':
    case 'jpg': return '.jpg'
    case 'gif': return '.gif'
    default: return '.png'
  }
}

function sanitizeImageFilename(raw: string | undefined, format: string, isEdit: boolean, existingNames: Set<string>): string {
  const ext = extensionForFormat(format)
  const baseDefault = isEdit ? 'edited-image' : 'generated-image'
  let candidate = (raw ?? '').trim().replace(/^.*[\\/]/, '')
  if (!candidate) {
    candidate = baseDefault + ext
  } else {
    candidate = candidate.replace(/\.(png|jpe?g|webp|gif)$/i, '') + ext
  }
  candidate = safeFileName(candidate)
  if (!candidate || candidate === ext) {
    candidate = baseDefault + ext
  }
  if (!existingNames.has(candidate.toLowerCase())) {
    return candidate
  }
  const stem = candidate.slice(0, candidate.length - ext.length)
  for (let i = 2; i < 1000; i++) {
    const numbered = safeFileName(`${stem}-v${i}${ext}`)
    if (!existingNames.has(numbered.toLowerCase())) {
      return numbered
    }
  }
  return safeFileName(`${stem}-${Date.now()}${ext}`)
}

function slugPrompt(prompt: string): string {
  const words = prompt
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s-]/gu, ' ')
    .trim()
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 4)
  const asciiWords = words.filter(w => /^[a-z0-9-]+$/.test(w))
  if (asciiWords.length) return asciiWords.join('-').slice(0, 36)
  return ''
}

/** 结合当前开放的生图模型与官方能力摘要，动态拼装工具描述与行为准则。 */
export function buildImageGenToolDescription(policy: NativeImageGenPolicy): string {
  const modelSpecs = policy.models.map(m => {
    const caps: string[] = []
    if (m.supports_edit) caps.push('edit')
    if (m.supports_transparent) caps.push('transparent')
    if (m.supports_streaming_partial) caps.push('streaming')
    if (m.supports_complexity) caps.push('complexity')
    if (m.supports_gif) caps.push('gif')
    const nameLabel = m.display_name && m.display_name !== m.id ? `${m.id} (${m.display_name})` : m.id
    return `- ${nameLabel}: [${caps.join(', ')}]`
  }).join('\n')

  return [
    `Generate or edit raster bitmap images using the configured workbench image model (current default: ${policy.defaultModel}, quality: ${policy.defaultQuality}, size: ${policy.defaultSize}).`,
    `Available models enabled by the platform:\n${modelSpecs}`,
    'When to use:',
    '- Use for photos, illustrations, posters, covers, product visuals, sprites, memes, transparent cutouts, or editing existing conversation/attached images.',
    '- When editing or refining an existing uploaded or previously generated image, pass its workspace version IDs in reference_version_ids (max 5).',
    '- If the user explicitly names one of the available image models above in chat, pass that exact model ID in `model`; otherwise omit `model` to use the user default.',
    'When NOT to use:',
    '- Do NOT use for SVG vector animations, HTML/CSS/Canvas UIs, flowcharts, or code-native diagrams — write code/SVG directly for those.',
    'After generation:',
    '- The generated image is automatically saved in the workspace with a version_id. Call deliver_files with the returned version_id(s) before finishing, or embed it in HTML/Office deliverables.',
  ].join('\n')
}

interface ParsedImageSSEEvent {
  event: string
  data: Record<string, unknown>
}

function parseSSEFrames(buffer: string): { frames: ParsedImageSSEEvent[]; rest: string } {
  const normalized = buffer.replace(/\r\n/g, '\n')
  const frames: ParsedImageSSEEvent[] = []
  let cursor = 0
  while (true) {
    const boundary = normalized.indexOf('\n\n', cursor)
    if (boundary < 0) break
    const rawFrame = normalized.slice(cursor, boundary)
    cursor = boundary + 2

    let event = 'message'
    const dataLines: string[] = []
    for (const line of rawFrame.split('\n')) {
      if (!line || line.startsWith(':')) continue
      if (line.startsWith('event:')) {
        event = line.slice(6).trim()
      } else if (line.startsWith('data:')) {
        dataLines.push(line.slice(5).trim())
      }
    }
    if (!dataLines.length) continue
    try {
      const data = JSON.parse(dataLines.join('\n')) as Record<string, unknown>
      frames.push({ event, data })
    } catch {
      // 忽略异常分片
    }
  }
  return { frames, rest: normalized.slice(cursor) }
}

export interface ExecuteImageGenOptions {
  callId: string
  turnId: string
  operationId: string
  args: {
    prompt: string
    model?: string
    size?: string
    quality?: string
    complexity?: string
    transparent_background?: boolean
    reference_version_ids?: string[]
    filename?: string
  }
  policy: NativeImageGenPolicy
  lease: NativeSessionLease
  allowedFile: (id: string, signal?: AbortSignal) => Promise<File>
  activeFileIds: string[]
  request: ImageGenFetch
  signal?: AbortSignal
  onProgress?: (event: NativeImageProgressEvent) => void
}

interface CompletedImageItem {
  b64_json: string
  output_format?: string
  size?: string
  revised_prompt?: string
}

/**
 * 在浏览器工作区工具层执行图像生成 / 改图：
 * 读取参考图 -> 流式调用后端 /api/v1/workbench/images -> 实时推送渐进显影帧 -> 落盘为标准工作区文件版本。
 */
export async function executeWorkbenchImageGeneration(opts: ExecuteImageGenOptions): Promise<ImageGenToolResult> {
  const { callId, turnId, operationId, args, policy, lease, allowedFile, activeFileIds, request, signal, onProgress } = opts
  const startedAt = Date.now()
  const prompt = (args.prompt ?? '').trim()
  if (!prompt) {
    throw new Error('图像描述 prompt 不能为空。')
  }

  const allowedModelIds = new Set(policy.models.map(m => m.id))
  const requestedModel = (args.model ?? '').trim()
  const resolvedModelId = requestedModel || policy.defaultModel
  if (!allowedModelIds.has(resolvedModelId)) {
    throw new Error(`模型 ${resolvedModelId} 未在当前可用生图模型列表中（可选：${policy.models.map(m => m.id).join('、')}）。`)
  }
  const targetModel = policy.models.find(m => m.id === resolvedModelId) ?? policy.models[0]

  const referenceIds = (args.reference_version_ids ?? []).map(id => id.trim()).filter(Boolean)
  if (referenceIds.length > MAX_REFERENCE_IMAGES) {
    throw new Error(`单次最多引用 ${MAX_REFERENCE_IMAGES} 张参考图片。`)
  }
  const mode: 'generate' | 'edit' = referenceIds.length > 0 ? 'edit' : 'generate'
  if (mode === 'edit' && !targetModel.supports_edit) {
    throw new Error(`当前生图模型 ${targetModel.display_name || targetModel.id} 不支持基于参考图的编辑模式。`)
  }

  const size = (args.size ?? '').trim() || policy.defaultSize || targetModel.default_size
  const quality = (args.quality ?? '').trim() || policy.defaultQuality || targetModel.default_quality
  const transparentBackground = Boolean(args.transparent_background)

  const emitProgress = (patch: Partial<NativeImageProgressEvent>) => {
    onProgress?.({
      callId,
      turnId,
      phase: 'starting',
      mode,
      model: targetModel.id,
      prompt,
      size,
      transparentBackground,
      startedAt,
      elapsedMs: Date.now() - startedAt,
      ...patch,
    })
  }

  emitProgress({ phase: 'starting' })

  try {
    const referenceDataUrls: string[] = []
    for (const refId of referenceIds) {
      signal?.throwIfAborted()
      const file = await allowedFile(refId, signal)
      const mime = imageMimeFromNameOrType(file)
      if (!mime) {
        throw new Error(`参考文件「${file.name}」不是受支持的图片格式（仅支持 PNG、JPEG、WebP、GIF）。`)
      }
      if (file.size <= 0 || file.size > MAX_REFERENCE_BYTES) {
        throw new Error(`参考图片「${file.name}」大小须在 16 MiB 以内。`)
      }
      const bytes = await readFileBytes(file)
      referenceDataUrls.push(`data:${mime};base64,${bytesToBase64(bytes)}`)
    }

    const timeoutSignal = AbortSignal.timeout(IMAGE_GEN_TIMEOUT_MS)
    const requestSignal = combineSignals([signal, timeoutSignal])
    const wantStream = Boolean(targetModel.supports_streaming_partial)
    const response = await request(buildApiUrl('/workbench/images'), {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Accept: wantStream ? 'text/event-stream' : 'application/json',
      },
      body: JSON.stringify({
        operation_id: operationId,
        prompt,
        model: targetModel.id,
        size,
        quality,
        ...(args.complexity ? { complexity: args.complexity } : {}),
        transparent_background: transparentBackground,
        stream: wantStream,
        ...(referenceDataUrls.length ? { reference_images: referenceDataUrls } : {}),
      }),
      signal: requestSignal,
    })

    if (!response.ok) {
      let message = `图像生成失败（HTTP ${response.status}）`
      try {
        const errJson = await response.json() as { error?: { message?: string }; message?: string }
        message = errJson.error?.message || errJson.message || message
      } catch {
        // 保持默认错误信息
      }
      throw new Error(message)
    }

    const contentType = (response.headers.get('content-type') || '').toLowerCase()
    let completedImages: CompletedImageItem[] = []
    let completedModel = targetModel.id

    if (contentType.includes('text/event-stream') && response.body) {
      const reader = response.body.getReader()
      const decoder = new TextDecoder()
      let buffer = ''
      let streamError: string | undefined

      while (true) {
        requestSignal?.throwIfAborted()
        const { done, value } = await reader.read()
        if (done) break
        buffer += decoder.decode(value, { stream: true })
        const { frames, rest } = parseSSEFrames(buffer)
        buffer = rest
        for (const frame of frames) {
          if (frame.event === 'partial') {
            const b64 = typeof frame.data.b64_json === 'string' ? frame.data.b64_json : ''
            if (!b64) continue
            const format = typeof frame.data.output_format === 'string' ? frame.data.output_format : targetModel.default_output_format
            const partialIndex = typeof frame.data.partial_image_index === 'number'
              ? frame.data.partial_image_index
              : typeof frame.data.index === 'number' ? frame.data.index : 0
            emitProgress({
              phase: 'partial',
              partialIndex,
              partialDataUrl: `data:${mimeFromOutputFormat(format)};base64,${b64}`,
            })
          } else if (frame.event === 'completed') {
            if (typeof frame.data.model === 'string' && frame.data.model) {
              completedModel = frame.data.model
            }
            if (Array.isArray(frame.data.images)) {
              completedImages = frame.data.images.filter(
                (item): item is CompletedImageItem =>
                  Boolean(item && typeof item === 'object' && typeof (item as CompletedImageItem).b64_json === 'string'),
              )
            }
          } else if (frame.event === 'error') {
            streamError = typeof frame.data.message === 'string' && frame.data.message
              ? frame.data.message
              : '图像生成过程中发生错误'
          }
        }
      }
      if (streamError) {
        throw new Error(streamError)
      }
    } else {
      const json = await response.json() as {
        data?: { model?: string; images?: CompletedImageItem[] }
        model?: string
        images?: CompletedImageItem[]
      }
      const payload = json.data ?? json
      if (payload.model) completedModel = payload.model
      if (Array.isArray(payload.images)) completedImages = payload.images
    }

    const firstImage = completedImages[0]
    if (!firstImage?.b64_json) {
      throw new Error('未能从服务端获取到生成的图像数据。')
    }

    const existingFiles = await lease.listFiles()
    const existingNames = new Set(existingFiles.map(f => f.name.toLowerCase()))
    const format = firstImage.output_format || targetModel.default_output_format || 'png'
    const mime = mimeFromOutputFormat(format)
    const fallbackStem = slugPrompt(prompt)
    const desiredName = args.filename?.trim() || (fallbackStem ? `${fallbackStem}.${extensionForFormat(format).slice(1)}` : undefined)
    const finalName = sanitizeImageFilename(desiredName, format, mode === 'edit', existingNames)

    const binary = base64ToBytes(firstImage.b64_json)
    const blob = new Blob([binary], { type: mime })
    const elapsedMs = Date.now() - startedAt

    const detailsPayload = (version: { id: string; name: string; bytes: number }): Record<string, unknown> => ({
      version_id: version.id,
      name: version.name,
      mime,
      bytes: version.bytes,
      model: completedModel,
      prompt,
      size: firstImage.size || size,
      quality,
      transparent_background: transparentBackground,
      mode,
      ...(firstImage.revised_prompt ? { revised_prompt: firstImage.revised_prompt } : {}),
      ...(referenceIds.length ? { reference_version_ids: referenceIds } : {}),
      elapsed_ms: elapsedMs,
    })

    const committed = await lease.commitFile({
      name: finalName,
      blob,
      source: 'generated',
      operation: {
        id: operationId,
        receipt: version => ({
          content: [{ type: 'text', text: JSON.stringify(detailsPayload(version)) }],
          details: detailsPayload(version),
        }),
      },
    })

    if (!activeFileIds.includes(committed.id)) {
      activeFileIds.push(committed.id)
    }

    emitProgress({
      phase: 'done',
      versionId: committed.id,
      filename: committed.name,
      elapsedMs,
    })

    const resultDetails = detailsPayload(committed)
    return {
      content: [{ type: 'text', text: JSON.stringify(resultDetails) }],
      details: resultDetails,
    }
  } catch (error) {
    const message = error instanceof Error ? error.message : '图像生成失败'
    emitProgress({ phase: 'error', errorMessage: message })
    throw error
  }
}
