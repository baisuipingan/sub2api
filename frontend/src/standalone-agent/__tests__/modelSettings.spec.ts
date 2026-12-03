// @vitest-environment node
import { randomUUID } from 'node:crypto'
import { chmodSync, mkdtempSync, readFileSync, rmSync, statSync } from 'node:fs'
import { createServer } from 'node:http'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import type { Connect, ViteDevServer } from 'vite'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { standaloneAgentApi, type StandaloneAgentOptions } from '../../../tooling/standalone-agent-api'

const settingsPath = '/api/v1/workbench/standalone/settings'
const modelsPath = '/api/v1/workbench/chat/models'
const settingsName = 'hahacode-agent-model-settings.json'
const credential = 'local-test-credential'
let settingsDirectory: string
const servers = new Set<ReturnType<typeof createServer>>()

beforeEach(() => {
  settingsDirectory = mkdtempSync(join(tmpdir(), 'hahacode-agent-test-'))
})

afterEach(async () => {
  await Promise.all([...servers].map(server => new Promise<void>(resolve => {
    server.close(() => resolve())
    server.closeAllConnections()
  })))
  servers.clear()
  rmSync(settingsDirectory, { recursive: true, force: true })
})

async function start(options: StandaloneAgentOptions = {}) {
  let middleware: Connect.NextHandleFunction | undefined
  const server = createServer((req, res) => middleware?.(req, res, () => { res.writeHead(404).end() }))
  const configure = standaloneAgentApi({ settingsDirectory, ...options }).configureServer
  if (typeof configure !== 'function') throw new Error('Missing standalone middleware')
  await configure({
    httpServer: server,
    middlewares: { use(handler: Connect.NextHandleFunction) { middleware = handler } },
  } as ViteDevServer)
  await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve))
  servers.add(server)
  const address = server.address()
  if (!address || typeof address === 'string') throw new Error('Missing server address')
  const base = 'http://127.0.0.1:' + address.port
  const session = await fetch(base + '/api/v1/workbench/standalone/session').then(response => response.json())
  return async (path: string, method = 'GET', body?: Record<string, unknown>) => {
    const response = await fetch(base + path, {
      method,
      headers: { Authorization: 'Bearer ' + session.data.access_token, 'Content-Type': 'application/json' },
      body: body && JSON.stringify(body),
    })
    return { status: response.status, body: await response.json() }
  }
}

describe('standalone Agent model settings', () => {
  it('blocks generation and leaves the model list empty until configured', async () => {
    const request = await start({ baseUrl: 'https://models.example/v1', model: 'agent-model' })
    expect(await request(modelsPath)).toMatchObject({ status: 200, body: { data: { models: [] } } })
    expect(await request(settingsPath)).toMatchObject({ status: 200, body: { data: { configured: false } } })
    expect(await request('/api/v1/workbench/model-operations/' + randomUUID(), 'POST', {
      model: 'agent-model', input: 'hello', store: false, stream: true,
    })).toMatchObject({ status: 503, body: { reason: 'MODEL_CONFIGURATION_REQUIRED' } })
  })

  it('loads saved settings on a new instance and preserves the key across same-origin edits', async () => {
    const request = await start()
    const result = await request(settingsPath, 'PUT', {
      base_url: 'https://models.example/v1', model: 'agent-model', api_key: credential,
    })
    expect(result).toMatchObject({ status: 200, body: { data: { configured: true, has_api_key: true } } })
    expect(JSON.stringify(result.body)).not.toContain(credential)

    const restarted = await start({ baseUrl: 'https://preset.example/v1', model: 'other-model', apiKey: 'preset-key' })
    expect(await restarted(modelsPath)).toMatchObject({ status: 200, body: { data: {
      default_model: 'agent-model', models: [{ id: 'agent-model' }],
    } } })
    expect(await restarted(settingsPath, 'PUT', {
      base_url: 'https://models.example/another/v1', model: 'agent-model, second-model', api_key: '',
    })).toMatchObject({ status: 200, body: { data: { configured: true, has_api_key: true } } })
    expect(await restarted(settingsPath, 'PUT', {
      base_url: 'https://other.example/v1', model: 'agent-model',
    })).toMatchObject({ status: 400, body: { reason: 'MODEL_API_KEY_REQUIRED' } })

    const savedPath = join(settingsDirectory, settingsName)
    expect(JSON.parse(readFileSync(savedPath, 'utf8'))).toMatchObject({
      base_url: 'https://models.example/another/v1', model: 'agent-model, second-model', api_key: credential,
    })
    if (process.platform !== 'win32') expect(statSync(savedPath).mode & 0o777).toBe(0o600)
  })

  it.skipIf(process.platform === 'win32')('rejects a settings file other users can access', async () => {
    const request = await start()
    const result = await request(settingsPath, 'PUT', {
      base_url: 'https://models.example/v1', model: 'agent-model', api_key: credential,
    })
    expect(result.status).toBe(200)
    chmodSync(join(settingsDirectory, settingsName), 0o644)

    const restarted = await start()
    expect(await restarted(settingsPath)).toMatchObject({ status: 200, body: { data: {
      configured: false, has_api_key: false, configuration_error: expect.any(String),
    } } })
  })
})
