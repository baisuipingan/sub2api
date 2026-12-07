import { combineNativeSignals } from '../abort'
import { validateConnectorEndpoint } from './catalog'
import { record } from './definitions'
import type { NativeMCPPublicClient } from './policy'

export const nativeMCPRedirectPath = '/workbench-mcp-callback.html'
const channelPrefix = 'hahacode-mcp-oauth:'
const maximumExchangeBytes = 32 * 1024

function base64url(bytes: Uint8Array): string {
  return btoa(String.fromCharCode(...bytes)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

export function validateNativeMCPClient(value: NativeMCPPublicClient): NativeMCPPublicClient {
  return {
    ...value,
    resource: validateConnectorEndpoint(value.resource),
    issuer: validateConnectorEndpoint(value.issuer),
    authorization_url: validateConnectorEndpoint(value.authorization_url),
    token_url: validateConnectorEndpoint(value.token_url),
  }
}

export function sameNativeMCPClient(a: NativeMCPPublicClient, b?: NativeMCPPublicClient): boolean {
  if (!b) return false
  const other = validateNativeMCPClient(b)
  return a.resource === other.resource && a.issuer === other.issuer && a.authorization_url === other.authorization_url &&
    a.token_url === other.token_url && a.client_id === other.client_id && a.read_scope === other.read_scope
}

function waitForCode(channel: BroadcastChannel, client: NativeMCPPublicClient, state: string, signal: AbortSignal): Promise<string> {
  return new Promise((resolve, reject) => {
    const abort = () => reject(signal.reason)
    if (signal.aborted) return abort()
    signal.addEventListener('abort', abort, { once: true })
    channel.onmessage = ({ data }) => {
      const response = record(data)
      if (response.state !== state) return
      signal.removeEventListener('abort', abort)
      channel.postMessage({ received: true })
      if (response.error) return reject(new Error('连接器授权未完成。'))
      if (response.issuer && (typeof response.issuer !== 'string' || validateIssuer(response.issuer) !== client.issuer)) {
        return reject(new Error('连接器授权服务器与预期不一致。'))
      }
      const { code } = response
      if (typeof code !== 'string' || !/^[!-~]{1,4096}$/.test(code)) return reject(new Error('连接器返回了无效的授权码。'))
      resolve(code)
    }
  })
}

function validateIssuer(value: string): string | undefined {
  try { return validateConnectorEndpoint(value) } catch { return undefined }
}

async function readToken(response: Response) {
  const reader = response.body?.getReader()
  if (!reader) throw new Error('连接器未返回访问令牌。')
  const decoder = new TextDecoder()
  let size = 0
  let text = ''
  try {
    for (;;) {
      const { done, value } = await reader.read()
      size += value?.byteLength ?? 0
      if (size > maximumExchangeBytes) throw new Error('连接器返回的令牌响应过大。')
      text += decoder.decode(value, { stream: !done })
      if (done) return record(JSON.parse(text))
    }
  } finally {
    void reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}

export interface NativeMCPLogin {
  client: NativeMCPPublicClient
  token: string
  expiresAt?: number
}

export async function authorizeNativeMCP(config: NativeMCPPublicClient, parentSignal: AbortSignal): Promise<NativeMCPLogin> {
  const client = validateNativeMCPClient(config)
  parentSignal.throwIfAborted()
  if (typeof BroadcastChannel !== 'function' || !crypto.subtle) throw new Error('当前浏览器不支持连接器登录。')
  const popup = window.open('about:blank', '_blank', 'popup,width=540,height=720')
  if (!popup) throw new Error('请允许工作台打开连接器登录窗口，再试一次。')
  popup.opener = null
  const state = base64url(crypto.getRandomValues(new Uint8Array(32)))
  const verifier = base64url(crypto.getRandomValues(new Uint8Array(32)))
  const redirect = new URL(nativeMCPRedirectPath, window.location.origin).href
  const channel = new BroadcastChannel(channelPrefix + state)
  const flowSignal = combineNativeSignals([parentSignal, AbortSignal.timeout(180_000)])
  try {
    const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(verifier))
    flowSignal.throwIfAborted()
    const authorization = new URL(client.authorization_url)
    authorization.search = new URLSearchParams({
      response_type: 'code', client_id: client.client_id, redirect_uri: redirect,
      state, code_challenge: base64url(new Uint8Array(digest)), code_challenge_method: 'S256',
      scope: client.read_scope, resource: client.resource,
    }).toString()
    popup.location.replace(authorization)
    const code = await waitForCode(channel, client, state, flowSignal)
    const response = await fetch(client.token_url, {
      method: 'POST', credentials: 'omit', mode: 'cors', cache: 'no-store', redirect: 'error',
      signal: combineNativeSignals([flowSignal, AbortSignal.timeout(12_000)]),
      body: new URLSearchParams({
        grant_type: 'authorization_code', client_id: client.client_id, code, code_verifier: verifier,
        redirect_uri: redirect, resource: client.resource,
      }),
    })
    if (!response.ok) {
      void response.body?.cancel().catch(() => {})
      throw new Error('连接器拒绝交换令牌，请重新登录。')
    }
    const result = await readToken(response)
    const { access_token: token, token_type: type, expires_in: expires } = result
    if (typeof type !== 'string' || type.toLowerCase() !== 'bearer' || typeof token !== 'string' || !/^[!-~]{1,4096}$/.test(token) ||
        (result.scope !== undefined && result.scope !== client.read_scope) ||
        (expires !== undefined && (typeof expires !== 'number' || !Number.isFinite(expires) || expires <= 0))) {
      throw new Error('连接器返回的令牌格式或授权范围无效。')
    }
    flowSignal.throwIfAborted()
    return { client, token, ...(typeof expires === 'number' && { expiresAt: Date.now() + Math.min(expires, 86_400) * 1000 }) }
  } finally {
    channel.close()
    popup.close()
  }
}
