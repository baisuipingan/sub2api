<template>
  <div class="space-y-3">
    <p v-if="connector" class="text-sm text-gray-600 dark:text-gray-300">
      {{ connector.name }} · 已授权 {{ connector.resources.length }} 个资源、{{ connector.tools?.length ?? 0 }} 个工具 ·
      {{ connector.sessionId === sessionId ? '此对话' : '其他对话' }}
    </p>
    <button v-if="policy.oauth" type="button" class="btn btn-primary btn-sm" :disabled="busy" @click="discoverOAuth">
      {{ connector?.sessionId === sessionId ? '重新登录' : '登录' }} {{ policy.oauth.name }}
    </button>
    <details v-if="policy.allow_direct_mcp" :open="!policy.oauth" class="text-sm">
      <summary class="cursor-pointer font-medium">自定义 MCP{{ policy.oauth ? '（高级）' : '' }}</summary>
      <form class="mt-2 max-w-lg space-y-2" @submit.prevent="discover">
        <label class="block text-sm">MCP 服务地址
          <input v-model.trim="endpoint" type="url" class="input mt-1" placeholder="https://example.com/mcp" maxlength="2048" required />
        </label>
        <label class="block text-sm">访问令牌（选填）
          <input v-model="accessToken" type="password" class="input mt-1" autocomplete="off" maxlength="4096" />
        </label>
        <button type="submit" class="btn btn-secondary btn-sm" :disabled="busy || !endpoint">连接并列出资源与工具</button>
      </form>
    </details>
    <div v-if="discovery" class="space-y-2">
      <p v-if="!discovery.resources.length && !discovery.tools.length" class="text-sm text-gray-500">该连接没有可授权的资源或工具。</p>
      <label v-for="resource in discovery.resources" :key="resource.uri" class="flex items-start gap-2 text-sm">
        <input v-model="resourceSelection" type="checkbox" :value="resource.uri" :disabled="busy" />
        <span class="min-w-0 break-all">{{ resource.name }}<small class="block text-gray-500">{{ resource.uri }}</small></span>
      </label>
      <p v-if="discovery.tools.length" class="text-sm text-gray-500">工具调用需要浏览器支持流式上传及 HTTP/2 或 HTTP/3 服务。</p>
      <p v-if="discovery.tools.length && !canUpload" role="status" class="text-sm text-gray-500">此浏览器可读取资源。调用工具请使用支持流式上传的 Chromium 浏览器。</p>
      <label v-for="tool in discovery.tools" :key="tool.name" class="flex items-start gap-2 text-sm">
        <input v-model="toolSelection" type="checkbox" :value="tool.name" :disabled="busy || !canUpload" />
        <span class="min-w-0 break-all">{{ tool.title || tool.name }}
          <small v-if="tool.title" class="ml-1 text-gray-500">{{ tool.name }}</small>
          <small v-if="tool.description" class="block text-gray-500">{{ tool.description }}</small>
        </span>
      </label>
      <button v-if="discovery.resources.length || discovery.tools.length" type="button" class="btn btn-primary btn-sm"
        :disabled="busy || (!resourceSelection.length && !toolSelection.length) || resourceSelection.length > 24 || toolSelection.length > 12"
        @click="approve">授权所选资源与工具</button>
    </div>
    <button v-if="connector" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="act(() => revokeNativeMCPResources(userId))">撤销连接授权</button>
    <p v-if="error" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
import { onUnmounted, ref, shallowRef, watch } from 'vue'
import type { NativeConnectorSettings } from './catalog'
import { approveNativeMCPResources, discoverNativeMCPResources, nativeMCPToolUploadAvailable, revokeNativeMCPResources, type NativeMCPDiscovery } from './mcp'
import type { NativeExtensionPolicy } from './policy'
import { authorizeNativeMCP } from './oauth'
import { assertWorkbenchAccountToken } from '../workspace/cloud'

const props = defineProps<{
  userId: number
  sessionId: string
  projectId?: string
  policy: NativeExtensionPolicy
  connector?: NativeConnectorSettings
}>()
const emit = defineEmits<{ change: [] }>()
const busy = ref(false)
const error = ref('')
const endpoint = ref('')
const accessToken = ref('')
const discovery = shallowRef<NativeMCPDiscovery>()
const resourceSelection = ref<string[]>([])
const toolSelection = ref<string[]>([])
const canUpload = nativeMCPToolUploadAvailable()
let panelScope = new AbortController()

function clearDiscovery() {
  discovery.value = undefined
  resourceSelection.value = []
  toolSelection.value = []
}

watch(() => [props.userId, props.sessionId, props.projectId] as const, () => {
  panelScope.abort()
  panelScope = new AbortController()
  busy.value = false
  error.value = ''
  endpoint.value = props.connector?.endpoint ?? ''
  accessToken.value = ''
  clearDiscovery()
}, { immediate: true })
onUnmounted(() => panelScope.abort())

async function act(action: (signal: AbortSignal) => Promise<void>) {
  if (busy.value) return
  const { signal } = panelScope
  busy.value = true
  error.value = ''
  try {
    assertWorkbenchAccountToken(props.userId)
    await action(signal)
    if (!signal.aborted) emit('change')
  } catch (cause) {
    if (!signal.aborted) error.value = cause instanceof Error ? cause.message : '连接操作失败。'
  } finally {
    if (!signal.aborted) busy.value = false
  }
}

function discoverOAuth() {
  const { userId, policy } = props
  if (!policy.oauth) return
  const client = policy.oauth
  return act(async signal => {
    clearDiscovery()
    const login = await authorizeNativeMCP(client, signal)
    assertWorkbenchAccountToken(userId)
    const result = await discoverNativeMCPResources(userId, { endpoint: login.client.resource, login }, signal)
    signal.throwIfAborted()
    discovery.value = result
  })
}

function discover() {
  if (!props.policy.allow_direct_mcp) return
  const userId = props.userId
  const requested = { endpoint: endpoint.value, token: accessToken.value }
  accessToken.value = ''
  return act(async signal => {
    clearDiscovery()
    const result = await discoverNativeMCPResources(userId, requested, signal)
    signal.throwIfAborted()
    discovery.value = result
  })
}

function approve() {
  const selected = discovery.value
  const { userId, sessionId, projectId } = props
  if (!selected) return
  return act(async signal => {
    signal.throwIfAborted()
    await approveNativeMCPResources(userId, sessionId, selected, resourceSelection.value, toolSelection.value, projectId)
    signal.throwIfAborted()
    clearDiscovery()
  })
}
</script>
