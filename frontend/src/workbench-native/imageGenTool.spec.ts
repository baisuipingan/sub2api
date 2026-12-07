import { describe, expect, it, vi } from 'vitest'
import { buildImageGenToolDescription, executeWorkbenchImageGeneration } from './imageGenTool'
import type { NativeImageGenPolicy } from './imageGenConfig'
import type { NativeImageProgressEvent } from './protocol'
import type { NativeSessionLease } from './workspace'

function makePolicy(): NativeImageGenPolicy {
  return {
    enabled: true,
    defaultModel: 'gpt-image-2.6-sunburst',
    defaultQuality: 'medium',
    defaultSize: 'auto',
    models: [
      {
        id: 'gpt-image-2.6-sunburst',
        display_name: 'GPT Image 2.6 Sunburst',
        protocol: 'openai_images',
        supports_edit: true,
        max_reference_images: 5,
        supports_transparent: true,
        supports_streaming_partial: true,
        max_partial_images: 3,
        supports_input_fidelity: true,
        supports_complexity: true,
        supports_gif: true,
        sizes: ['auto', '1024x1024', '1536x1024'],
        qualities: ['auto', 'low', 'medium', 'high', 'xhigh'],
        output_formats: ['png', 'webp', 'jpeg', 'gif'],
        default_size: 'auto',
        default_quality: 'medium',
        default_output_format: 'png',
      },
    ],
  }
}

function makeLease() {
  let commitPayload: unknown
  const lease = {
    listFiles: vi.fn(async () => [{ id: 'v1', name: 'sunset.png' }]),
    commitFile: vi.fn(async (input: { name: string; blob: Blob; operation: { receipt: (v: { id: string; name: string; bytes: number }) => unknown } }) => {
      commitPayload = input
      const version = { id: '11111111-1111-4111-8111-111111111111', name: input.name, bytes: input.blob.size }
      input.operation.receipt(version)
      return version
    }),
  } as unknown as NativeSessionLease
  return { lease, getCommit: () => commitPayload as { name: string; blob: Blob } }
}

describe('imageGenTool', () => {
  it('builds description with model capabilities and SVG boundary', () => {
    const desc = buildImageGenToolDescription(makePolicy())
    expect(desc).toContain('gpt-image-2.6-sunburst')
    expect(desc).toContain('SVG')
    expect(desc).toContain('deliver_files')
  })

  it('streams partial frames, saves generated PNG to workspace, and avoids base64 in result', async () => {
    const encoder = new TextEncoder()
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(encoder.encode(
          'event: partial\ndata: {"index":0,"b64_json":"cGFydA==","output_format":"png"}\n\n',
        ))
        controller.enqueue(encoder.encode(
          'event: completed\ndata: {"model":"gpt-image-2.6-sunburst","images":[{"b64_json":"aGVsbG8=","output_format":"png","size":"1024x1024","revised_prompt":"a bright pelican"}]}\n\n',
        ))
        controller.close()
      },
    })

    const fetcher = vi.fn(async () => new Response(stream, {
      status: 200,
      headers: { 'Content-Type': 'text/event-stream; charset=utf-8' },
    }))
    const events: NativeImageProgressEvent[] = []
    const { lease } = makeLease()
    const activeIds: string[] = []

    const res = await executeWorkbenchImageGeneration({
      callId: 'call_1',
      turnId: 'turn_1',
      operationId: 'op-12345678',
      args: {
        prompt: 'a cute pelican',
        transparent_background: true,
        filename: 'sunset.png', // 与已有文件重名时自动升版本号为 sunset-v2.png
      },
      policy: makePolicy(),
      lease,
      allowedFile: vi.fn(),
      activeFileIds: activeIds,
      request: fetcher,
      onProgress: ev => events.push(ev),
    })

    expect(fetcher).toHaveBeenCalledTimes(1)
    expect(events.map(e => e.phase)).toEqual(['starting', 'partial', 'done'])
    expect(events[1]?.partialDataUrl).toBe('data:image/png;base64,cGFydA==')
    expect(activeIds).toEqual(['11111111-1111-4111-8111-111111111111'])
    expect(res.details.name).toBe('sunset-v2.png')
    expect(res.details.transparent_background).toBe(true)
    expect(JSON.stringify(res.content)).not.toContain('aGVsbG8=')
  })

  it('uses non-streaming JSON by default when supports_streaming_partial is false', async () => {
    const policy = makePolicy()
    policy.models[0].supports_streaming_partial = false
    policy.models[0].max_partial_images = 0

    const fetcher = vi.fn(async (_url: string, init: RequestInit) => {
      const headers = init.headers as Record<string, string>
      expect(headers.Accept).toBe('text/event-stream')
      const parsed = JSON.parse(String(init.body))
      expect(parsed.stream).toBe(false)
      return new Response(JSON.stringify({
        data: {
          model: 'gpt-image-2.6-sunburst',
          images: [{ b64_json: 'aGVsbG8=', output_format: 'png', size: '1024x1024' }],
        },
      }), { status: 200, headers: { 'Content-Type': 'application/json' } })
    })
    const { lease } = makeLease()
    const events: NativeImageProgressEvent[] = []
    const res = await executeWorkbenchImageGeneration({
      callId: 'call_nonstream',
      turnId: 'turn_1',
      operationId: 'op-nonstream-1',
      args: { prompt: 'calm ocean sunrise' },
      policy,
      lease,
      allowedFile: vi.fn(),
      activeFileIds: [],
      request: fetcher,
      onProgress: ev => events.push(ev),
    })

    expect(events.map(e => e.phase)).toEqual(['starting', 'done'])
    expect(res.details.model).toBe('gpt-image-2.6-sunburst')
  })

  it('reads reference workspace images for iterative editing', async () => {
    const fetcher = vi.fn(async (_url: string, init: RequestInit) => {
      const parsed = JSON.parse(String(init.body))
      expect(parsed.reference_images).toEqual(['data:image/png;base64,AQID'])
      return new Response(JSON.stringify({
        data: {
          model: 'gpt-image-2.6-sunburst',
          images: [{ b64_json: 'AQID', output_format: 'png' }],
        },
      }), { status: 200, headers: { 'Content-Type': 'application/json' } })
    })
    const { lease } = makeLease()
    const refFile = new File([new Uint8Array([1, 2, 3])], 'orig.png', { type: 'image/png' })

    const res = await executeWorkbenchImageGeneration({
      callId: 'call_edit',
      turnId: 'turn_1',
      operationId: 'op-edit-1234',
      args: {
        prompt: 'change sky to sunset',
        reference_version_ids: ['ref-v1'],
      },
      policy: makePolicy(),
      lease,
      allowedFile: vi.fn(async () => refFile),
      activeFileIds: [],
      request: fetcher,
    })

    expect(res.details.mode).toBe('edit')
    expect(res.details.reference_version_ids).toEqual(['ref-v1'])
  })

  it('retries transient upstream_error 400 up to 2 times in place with unique retry operation_id', async () => {
    const policy = makePolicy()
    policy.models[0].supports_streaming_partial = false
    const seenOperationIds: string[] = []
    const fetcher = vi.fn(async (_url: string, init: RequestInit) => {
      const parsed = JSON.parse(String(init.body))
      seenOperationIds.push(parsed.operation_id)
      if (seenOperationIds.length < 3) {
        return new Response(JSON.stringify({
          error: { message: '模型请求失败，请稍后重试或更换模型。', type: 'upstream_error', retryable: true },
        }), { status: 400, headers: { 'Content-Type': 'application/json' } })
      }
      expect(parsed.frame_count).toBe(9)
      expect(parsed.frame_duration_ms).toBe(200)
      const encoder = new TextEncoder()
      const sseBody = new ReadableStream<Uint8Array>({
        start(controller) {
          controller.enqueue(encoder.encode(': keepalive\n\n'))
          controller.enqueue(encoder.encode(
            'event: completed\ndata: {"model":"gpt-image-2.6-sunburst","images":[{"b64_json":"R0lGODlh","output_format":"gif","size":"1024x1024"}]}\n\n',
          ))
          controller.close()
        },
      })
      return new Response(sseBody, { status: 200, headers: { 'Content-Type': 'text/event-stream; charset=utf-8' } })
    })
    const { lease } = makeLease()
    const events: NativeImageProgressEvent[] = []
    const res = await executeWorkbenchImageGeneration({
      callId: 'call_retry',
      turnId: 'turn_1',
      operationId: 'op-retry-1234',
      args: {
        prompt: 'animated pink hero star',
        output_format: 'gif',
        frame_count: 9,
        frame_duration_ms: 200,
        filename: 'hero.gif',
      },
      policy,
      lease,
      allowedFile: vi.fn(),
      activeFileIds: [],
      retryDelaysMs: [0, 0],
      request: fetcher,
      onProgress: ev => events.push(ev),
    })

    expect(fetcher).toHaveBeenCalledTimes(3)
    expect(seenOperationIds).toEqual(['op-retry-1234', 'op-retry-1234-r1', 'op-retry-1234-r2'])
    expect(events.filter(e => e.phase === 'starting').map(e => e.retryAttempt)).toEqual([1, 2, 3])
    expect(res.details.name).toBe('hero.gif')
    expect(res.details.mime).toBe('image/gif')
    expect(res.details.output_format).toBe('gif')
  })

  it('does not retry content_policy_violation and reports clean Chinese message on abort', async () => {
    const policy = makePolicy()
    policy.models[0].supports_streaming_partial = false
    const policyFetcher = vi.fn(async () => new Response(JSON.stringify({
      error: {
        code: 'content_policy_violation',
        type: 'invalid_request_error',
        message: '非常抱歉，生成的图片可能违反了关于与第三方内容相似性的防护限制。',
        retryable: false,
      },
    }), { status: 400, headers: { 'Content-Type': 'application/json' } }))
    const { lease } = makeLease()

    await expect(executeWorkbenchImageGeneration({
      callId: 'call_policy',
      turnId: 'turn_1',
      operationId: 'op-policy-1234',
      args: { prompt: 'one punch man patrick star' },
      policy,
      lease,
      allowedFile: vi.fn(),
      activeFileIds: [],
      retryDelaysMs: [0, 0],
      request: policyFetcher,
    })).rejects.toThrow('相似性的防护限制')
    expect(policyFetcher).toHaveBeenCalledTimes(1)

    const ac = new AbortController()
    const abortFetcher = vi.fn(async () => {
      ac.abort()
      throw new DOMException('signal is aborted without reason', 'AbortError')
    })
    await expect(executeWorkbenchImageGeneration({
      callId: 'call_abort',
      turnId: 'turn_1',
      operationId: 'op-abort-1234',
      args: { prompt: 'sunset' },
      policy,
      lease,
      allowedFile: vi.fn(),
      activeFileIds: [],
      signal: ac.signal,
      retryDelaysMs: [0, 0],
      request: abortFetcher,
    })).rejects.toThrow('已停止生成图像')
  })
})
