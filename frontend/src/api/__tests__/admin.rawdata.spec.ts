import { afterEach, describe, expect, it } from 'vitest'
import { AxiosError, AxiosHeaders, type InternalAxiosRequestConfig } from 'axios'
import { isStepUpRequired } from '@/composables/useStepUp'
import { listS3Objects, prepareS3Download, setUploadPause, uploadFile } from '../admin/rawdata'
import { apiClient } from '../client'

const originalAdapter = apiClient.defaults.adapter

afterEach(() => {
  apiClient.defaults.adapter = originalAdapter
})

function respond(config: InternalAxiosRequestConfig, data: unknown) {
  return {
    config,
    status: 200,
    statusText: 'OK',
    headers: new AxiosHeaders(),
    data: { code: 0, data },
  }
}

describe('Rawdata admin API', () => {
  it('requests a presigned S3 download URL for an object key', async () => {
    apiClient.defaults.adapter = async (config) => {
      expect(config.method).toBe('post')
      expect(config.url).toBe('/admin/settings/rawdata/s3/objects/download')
      expect(JSON.parse(config.data as string)).toEqual({ filename: '2026-12-11/gpt-x/gpt-x-2026-12-11-0800-a1.jsonl' })
      return respond(config, { url: 'https://bucket.example/signed' })
    }
    expect(await prepareS3Download('2026-12-11/gpt-x/gpt-x-2026-12-11-0800-a1.jsonl')).toBe('https://bucket.example/signed')
  })

  it('preserves the existing two-factor challenge', async () => {
    apiClient.defaults.adapter = async (config) => {
      throw new AxiosError('Forbidden', AxiosError.ERR_BAD_REQUEST, config, undefined, {
        config,
        status: 403,
        statusText: 'Forbidden',
        headers: new AxiosHeaders(),
        data: { code: 403, reason: 'STEP_UP_REQUIRED' },
      })
    }
    const error = await prepareS3Download('a.jsonl').catch((failure: unknown) => failure)
    expect(isStepUpRequired(error)).toBe(true)
  })

  it('sends pause, upload and list requests in the documented shape', async () => {
    const seen: { method?: string; url?: string; data?: unknown; params?: unknown }[] = []
    apiClient.defaults.adapter = async (config) => {
      seen.push({
        method: config.method,
        url: config.url,
        data: config.data ? JSON.parse(config.data as string) : undefined,
        params: config.params,
      })
      return respond(config, config.url?.endsWith('/upload') ? { queued: true } : { objects: [], truncated: false })
    }

    await setUploadPause(7, true)
    await uploadFile('file/1')
    await listS3Objects({ date: '2026-12-11', model: 'openai:gpt-x' })
    await listS3Objects()

    expect(seen).toEqual([
      { method: 'put', url: '/admin/settings/rawdata/upload-pause', data: { expected_version: 7, paused: true }, params: undefined },
      { method: 'post', url: '/admin/settings/rawdata/files/file%2F1/upload', data: undefined, params: undefined },
      // The shared client interceptor appends the browser timezone to every GET request.
      {
        method: 'get',
        url: '/admin/settings/rawdata/s3/objects',
        data: undefined,
        params: { limit: 200, date: '2026-12-11', model: 'openai:gpt-x', timezone: expect.any(String) },
      },
      { method: 'get', url: '/admin/settings/rawdata/s3/objects', data: undefined, params: { limit: 200, timezone: expect.any(String) } },
    ])
  })
})
