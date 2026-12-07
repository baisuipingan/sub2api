import { apiClient } from '@/api/client'
import { isRetiredNativeDeliveryPlugin } from './definitions'
import type { NativeExtensionGrant } from './definitions'

export interface NativeMCPPublicClient {
  name: string
  resource: string
  issuer: string
  authorization_url: string
  token_url: string
  client_id: string
  read_scope: string
}

export interface NativeExtensionPolicy {
  allow_imports: boolean
  allow_direct_mcp: boolean
  disabled_builtins: string[]
  oauth?: NativeMCPPublicClient
}

const policyPath = '/workbench/chat/extensions'

export async function getNativeExtensionPolicy(signal?: AbortSignal): Promise<NativeExtensionPolicy> {
  return (await apiClient.get<NativeExtensionPolicy>(policyPath, { signal, timeout: 8_000 })).data
}

export function nativePluginAllowed(policy: NativeExtensionPolicy, id: string): boolean {
  if (isRetiredNativeDeliveryPlugin(id)) return false
  if (id === 'builtin-readonly-mcp' && !policy.allow_direct_mcp && !policy.oauth) return false
  return id.startsWith('builtin-') ? !policy.disabled_builtins.includes(id) : policy.allow_imports
}

export function nativeGrantAllowed(policy: NativeExtensionPolicy, grant: NativeExtensionGrant): boolean {
  if (grant.kind === 'plugin' || grant.kind === 'skill') return nativePluginAllowed(policy, grant.id)
  if (grant.kind === 'connector') return nativePluginAllowed(policy, 'builtin-readonly-mcp')
  return true
}
