import { afterEach, describe, expect, it, vi } from 'vitest'
import { buildApiUrl, buildGatewayUrl } from '../url'

describe('API URL helpers', () => {
  afterEach(() => { vi.unstubAllGlobals(); vi.unstubAllEnvs() })

  it('uses the browser origin when resolving a relative API base in a module worker', () => {
    vi.stubGlobal('window', undefined)
    expect(buildGatewayUrl('/v1/responses')).toBe(new URL('/v1/responses', location.origin).href)
  })

  it('preserves an absolute configured API origin for gateway calls', () => {
    vi.stubEnv('VITE_API_BASE_URL', 'https://api.example.test/api/v1')
    vi.resetModules()
    return import('../url').then(({ buildGatewayUrl: gateway }) => {
      expect(gateway('/v1/hahacode/search')).toBe('https://api.example.test/v1/hahacode/search')
    })
  })

  it('normalizes panel endpoints below the configured API base', () => {
    expect(buildApiUrl('/workbench/chat/status')).toContain('/api/v1/workbench/chat/status')
  })
})
