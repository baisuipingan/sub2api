import { afterEach, describe, expect, it, vi } from 'vitest'
import axios, { AxiosError, AxiosHeaders } from 'axios'
import { isStepUpRequired } from '@/composables/useStepUp'
import { downloadBatch, downloadBatchStream } from '../admin/rawdata'
import { apiClient } from '../client'

const originalAdapter = apiClient.defaults.adapter

afterEach(() => {
  vi.restoreAllMocks()
  apiClient.defaults.adapter = originalAdapter
})

describe('Rawdata batch download', () => {
  it('keeps attachment bytes unchanged', async () => {
    const payload = '[\r\n  { "response": "line\\n" }\r\n]'
    apiClient.defaults.adapter = async (config) => ({
      config,
      status: 200,
      statusText: 'OK',
      headers: new AxiosHeaders({ 'Content-Type': 'application/json' }),
      data: new TextEncoder().encode(payload).buffer,
    })

    const file = await downloadBatch('batch-001')
    const text = await new Promise<string>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(reader.result as string)
      reader.onerror = reject
      reader.readAsText(file)
    })
    expect(text).toBe(payload)
  })

  it('decodes binary HTTP error responses for the shared two-factor prompt', async () => {
    apiClient.defaults.adapter = async (config) => {
      throw new AxiosError('Forbidden', AxiosError.ERR_BAD_REQUEST, config, undefined, {
        config,
        status: 403,
        statusText: 'Forbidden',
        headers: new AxiosHeaders({ 'Content-Type': 'application/json' }),
        data: new TextEncoder().encode(JSON.stringify({ code: 403, reason: 'STEP_UP_REQUIRED' })).buffer,
      })
    }

    const error = await downloadBatch('batch-001').catch((failure: unknown) => failure)
    expect(isStepUpRequired(error)).toBe(true)
  })

  it('returns a readable stream for large attachments without materializing the body', async () => {
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(new TextEncoder().encode('{"response":1}\n'))
        controller.close()
      },
    })
    vi.spyOn(axios, 'getAdapter').mockReturnValue(async config => ({
      config,
      status: 200,
      statusText: 'OK',
      headers: new AxiosHeaders({ 'Content-Type': 'application/x-ndjson' }),
      data: stream,
    }))
    expect(await downloadBatchStream('batch-001')).toBe(stream)
  })

  it('decodes streamed HTTP error responses before the shared two-factor handler runs', async () => {
    vi.spyOn(axios, 'getAdapter').mockReturnValue(async config => {
      throw new AxiosError('Forbidden', AxiosError.ERR_BAD_REQUEST, config, undefined, {
        config,
        status: 403,
        statusText: 'Forbidden',
        headers: new AxiosHeaders({ 'Content-Type': 'application/json' }),
        data: new ReadableStream<Uint8Array>({
          start(controller) {
            controller.enqueue(new TextEncoder().encode(JSON.stringify({ code: 403, reason: 'STEP_UP_REQUIRED' })))
            controller.close()
          },
        }),
      })
    })
    const error = await downloadBatchStream('batch-001').catch((failure: unknown) => failure)
    expect(isStepUpRequired(error)).toBe(true)
  })
})
