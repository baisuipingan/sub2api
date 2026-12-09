import { afterEach, describe, expect, it } from 'vitest'
import { AxiosError, AxiosHeaders } from 'axios'
import { isStepUpRequired } from '@/composables/useStepUp'
import { prepareBatchDownload } from '../admin/rawdata'
import { apiClient } from '../client'

const originalAdapter = apiClient.defaults.adapter

afterEach(() => {
  apiClient.defaults.adapter = originalAdapter
})

describe('Rawdata batch download', () => {
  it('requests an authenticated grant and returns the browser URL', async () => {
    apiClient.defaults.adapter = async (config) => {
      expect(config.method).toBe('post')
      expect(config.url).toBe('/admin/settings/rawdata/batches/batch-001/download-grant')
      return {
        config,
        status: 200,
        statusText: 'OK',
        headers: new AxiosHeaders(),
        data: { code: 0, data: { grant_id: 'browser-grant' } },
      }
    }
    expect(await prepareBatchDownload('batch-001')).toBe('/api/v1/rawdata-download/browser-grant')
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
    const error = await prepareBatchDownload('batch-001').catch((failure: unknown) => failure)
    expect(isStepUpRequired(error)).toBe(true)
  })
})
