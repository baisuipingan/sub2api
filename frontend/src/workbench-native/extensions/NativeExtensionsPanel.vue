<template>
  <BaseDialog :show="show" title="工作台扩展" width="reading" @close="$emit('close')">
    <div class="space-y-5">
      <section v-if="catalog" class="space-y-3" aria-labelledby="extension-plugins-title">
        <h4 id="extension-plugins-title" class="font-semibold">技能与插件</h4>
        <div v-if="policy?.allow_imports" class="flex flex-wrap gap-2">
          <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="skillInput?.click()">导入 SKILL.md 或 ZIP</button>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="skillDirectory?.click()">导入技能文件夹</button>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="pluginInput?.click()">导入插件清单</button>
          <input ref="skillInput" type="file" class="hidden" accept=".md,.zip" @change="importSkill" />
          <input ref="skillDirectory" type="file" class="hidden" webkitdirectory multiple @change="importSkill" />
          <input ref="pluginInput" type="file" class="hidden" accept=".json" @change="importPlugin" />
        </div>
        <div v-for="plugin in plugins" :key="plugin.id" class="rounded-lg border border-gray-200 p-3 dark:border-dark-600">
          <div class="flex flex-wrap items-start justify-between gap-2">
            <div>
              <p class="font-medium">{{ plugin.name }} <small class="text-gray-500">v{{ plugin.version }}</small></p>
              <p class="text-sm text-gray-500">{{ plugin.description }}</p>
            </div>
            <button v-if="!installed(plugin.id)" type="button" class="btn btn-secondary btn-sm" :disabled="busy || !pluginAllowed(plugin.id)" @click="act(() => installNativePlugin(userId, plugin))">安装</button>
            <button v-else type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="act(() => removePlugin(plugin.id))">卸载</button>
          </div>
          <div v-if="installed(plugin.id)" class="mt-2 flex flex-wrap gap-x-4 gap-y-2 text-sm">
            <label class="flex items-center gap-2"><input type="checkbox" :checked="installed(plugin.id)?.enabled" :disabled="busy || (!installed(plugin.id)?.enabled && !pluginAllowed(plugin.id))" @change="togglePlugin(plugin.id, $event)" /> 在账号中启用</label>
            <label class="flex items-center gap-2"><input type="checkbox" :checked="!!installed(plugin.id)?.sessions[sessionId]" :disabled="busy || !sessionId || !installed(plugin.id)?.enabled || (!installed(plugin.id)?.sessions[sessionId] && !pluginAllowed(plugin.id))" @change="togglePlugin(plugin.id, $event, sessionId)" /> 在此对话启用</label>
          </div>
          <p v-if="policy && !pluginAllowed(plugin.id)" class="mt-2 text-xs text-gray-500">平台尚未开放此插件。</p>
          <p v-if="plugin.skills.length" class="mt-2 text-sm text-gray-500">{{ plugin.skills.map(skill => '$' + skill.name).join(' · ') }}</p>
          <p v-if="plugin.hooks?.length" class="mt-1 text-sm text-gray-500">{{ plugin.hooks.length }} 项生命周期检查</p>
        </div>
      </section>

      <section v-if="catalog" class="space-y-3" aria-labelledby="extension-project-title">
        <h4 id="extension-project-title" class="font-semibold">项目指令</h4>
        <p class="text-sm text-gray-500">仅读取所选文件夹中的 AGENTS.md。需要编辑的项目文件仍须单独添加到当前对话。</p>
        <p v-if="!sessionId" class="text-sm text-gray-500">打开一条对话后可选择项目文件夹。</p>
        <div v-else class="space-y-2">
          <p v-if="project" class="text-sm text-gray-500">{{ project.name }} · {{ Object.keys(project.instructions).length }} 个 AGENTS.md</p>
          <div class="flex flex-wrap gap-2">
            <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="projectInput?.click()">{{ project ? '更换指令来源文件夹' : '导入指令来源文件夹' }}</button>
            <button v-if="project" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="act(() => setNativeProject(userId, sessionId, undefined))">取消授权</button>
          </div>
          <input ref="projectInput" type="file" class="hidden" webkitdirectory multiple @change="importProject" />
          <form v-if="project" class="flex flex-wrap items-end gap-2" @submit.prevent="saveProjectPath">
            <label class="min-w-48 flex-1 text-sm">用于选择嵌套指令的相对路径<input v-model.trim="projectPath" class="input mt-1" maxlength="240" placeholder="例如 src/main.ts，留空使用根目录指令" /></label>
            <button type="submit" class="btn btn-secondary btn-sm" :disabled="busy || projectPath === project.path">保存路径</button>
          </form>
        </div>
      </section>

      <section v-if="connectorEnabled || catalog?.connector" class="space-y-3" aria-labelledby="extension-connector-title">
        <h4 id="extension-connector-title" class="font-semibold">只读 MCP 连接</h4>
        <p v-if="catalog?.connector" class="text-sm text-gray-500">{{ catalog.connector.name }} · {{ catalog.connector.resources.length }} 项已授权 · {{ catalog.connector.sessionId === sessionId ? '此对话' : '其他对话' }}</p>
        <button v-if="sessionId && connectorEnabled && policy?.oauth" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="discoverOAuth">
          登录 {{ policy.oauth.name }} 并列出资源
        </button>
        <form v-if="sessionId && connectorEnabled && policy?.allow_direct_mcp" class="space-y-2" @submit.prevent="discover">
          <label class="block text-sm">MCP 服务地址<input v-model.trim="endpoint" type="url" class="input mt-1" placeholder="https://example.com/mcp" maxlength="2048" required /></label>
          <label class="block text-sm">访问令牌（选填）<input v-model="accessToken" type="password" class="input mt-1" autocomplete="off" maxlength="4096" /></label>
          <button type="submit" class="btn btn-secondary btn-sm" :disabled="busy || !endpoint">连接并列出资源</button>
        </form>
        <div v-if="discovery" class="space-y-2">
          <p v-if="!discovery.resources.length" class="text-sm text-gray-500">该连接没有可授权的资源。</p>
          <label v-for="resource in discovery.resources" :key="resource.uri" class="flex items-start gap-2 text-sm">
            <input v-model="resourceSelection" type="checkbox" :value="resource.uri" :disabled="busy" />
            <span class="min-w-0 break-all">{{ resource.name }}<small class="block text-gray-500">{{ resource.uri }}</small></span>
          </label>
          <button v-if="discovery.resources.length" type="button" class="btn btn-primary btn-sm" :disabled="busy || !resourceSelection.length || resourceSelection.length > 24" @click="approve">允许此对话读取所选资源</button>
        </div>
        <button v-if="catalog?.connector" type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="act(() => revokeNativeMCPResources(userId))">撤销连接授权</button>
      </section>
      <section v-if="activity.length" class="space-y-2" aria-labelledby="extension-activity-title">
        <h4 id="extension-activity-title" class="font-semibold">本轮扩展活动</h4>
        <ul class="space-y-1 text-sm text-gray-500">
          <li v-for="entry in activity" :key="entry.id">{{ entry.label }}</li>
        </ul>
      </section>
      <p v-if="error" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ error }}</p>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import {
  installNativePlugin, listBuiltinExtensions, readNativeExtensionCatalog, removeNativePlugin, setNativePluginEnabled, setNativeProject,
  type NativeExtensionCatalog,
} from './catalog'
import { importNativePlugin, importNativeSkillFiles, importProjectGuidance } from './import'
import { approveNativeMCPResources, closeNativeMCPConnection, discoverNativeMCPResources, revokeNativeMCPResources, type NativeMCPDiscovery } from './mcp'
import type { NativeExtensionEvent } from './definitions'
import { getNativeExtensionPolicy, nativePluginAllowed, type NativeExtensionPolicy } from './policy'
import { authorizeNativeMCP } from './oauth'
import { assertWorkbenchAccountToken } from '../workspace/cloud'

const props = defineProps<{ show: boolean; userId: number; sessionId: string; events?: NativeExtensionEvent[] }>()
defineEmits<{ (event: 'close'): void }>()
const catalog = shallowRef<NativeExtensionCatalog>()
const policy = shallowRef<NativeExtensionPolicy>()
const pluginAllowed = (id: string) => !!policy.value && nativePluginAllowed(policy.value, id)
const builtins = listBuiltinExtensions()
const skillInput = ref<HTMLInputElement>()
const skillDirectory = ref<HTMLInputElement>()
const pluginInput = ref<HTMLInputElement>()
const projectInput = ref<HTMLInputElement>()
const projectPath = ref('')
const error = ref('')
const busy = ref(false)
const endpoint = ref('')
const accessToken = ref('')
const discovery = shallowRef<NativeMCPDiscovery>()
const resourceSelection = ref<string[]>([])
const project = computed(() => catalog.value?.projects[props.sessionId])
const plugins = computed(() => [...builtins, ...(catalog.value?.plugins ?? []).filter(item => !item.plugin.id.startsWith('builtin-')).map(item => item.plugin)])
const installed = (id: string) => catalog.value?.plugins.find(item => item.plugin.id === id)
const connectorEnabled = computed(() => {
  const plugin = installed('builtin-readonly-mcp')
  return plugin?.enabled && plugin.sessions[props.sessionId] && pluginAllowed('builtin-readonly-mcp')
})
const activity = computed(() => {
  const latest = new Map<string, string>()
  const status = { running: '进行中', completed: '已完成', failed: '失败' }
  for (const item of props.events?.slice(-32) ?? []) {
    if (item.type === 'skill-loaded') latest.set(`skill:${item.pluginId}:${item.name}`, `已加载技能 $${item.name}`)
    if (item.type === 'connector-read') latest.set(`resource:${item.uri}`, `读取已授权的连接器资源 · ${status[item.status]}`)
    if (item.type === 'child-read') latest.set(`child:${item.id}`, `文件只读子任务 · ${status[item.status]}`)
    if (item.type === 'hook-settled') latest.set(`hook:${item.id}`, `${item.label} · ${status[item.status]} · ${item.durationMs} ms`)
  }
  return [...latest].slice(-10).map(([id, label]) => ({ id, label }))
})
let panelScope = new AbortController()

function reload() {
  if (!props.show || !props.userId) return
  try {
    catalog.value = readNativeExtensionCatalog(props.userId)
    projectPath.value = project.value?.path ?? ''
    if (!endpoint.value) endpoint.value = catalog.value.connector?.endpoint ?? ''
  } catch (cause) { error.value = cause instanceof Error ? cause.message : '无法读取扩展设置。' }
}

watch(() => [props.show, props.userId, props.sessionId] as const, () => {
  panelScope.abort()
  panelScope = new AbortController()
  error.value = ''
  busy.value = false
  endpoint.value = ''
  accessToken.value = ''
  discovery.value = undefined
  resourceSelection.value = []
  policy.value = undefined
  reload()
  const signal = panelScope.signal
  const userId = props.userId
  if (props.show && userId) {
    void getNativeExtensionPolicy(signal).then(result => {
      if (!signal.aborted) {
        assertWorkbenchAccountToken(userId)
        policy.value = result
      }
    }).catch(() => { if (!signal.aborted) error.value = '暂时无法读取平台扩展策略。' })
  }
}, { immediate: true })
onMounted(() => window.addEventListener('storage', reload))
onUnmounted(() => { panelScope.abort(); window.removeEventListener('storage', reload) })

async function act(action: (signal: AbortSignal) => Promise<void>) {
  if (busy.value) return
  const scope = panelScope
  busy.value = true
  error.value = ''
  try { await action(scope.signal); if (!scope.signal.aborted) reload() }
  catch (cause) { if (!scope.signal.aborted) error.value = cause instanceof Error ? cause.message : '扩展操作失败。' }
  finally { if (!scope.signal.aborted) busy.value = false }
}

function filesFrom(event: Event) {
  const input = event.target as HTMLInputElement
  const files = Array.from(input.files ?? [])
  input.value = ''
  return files
}

function importSkill(event: Event) {
  const files = filesFrom(event)
  const userId = props.userId
  if (files.length) void act(async signal => {
    const skill = await importNativeSkillFiles(files)
    signal.throwIfAborted()
    await installNativePlugin(userId, skill)
  })
}

function importPlugin(event: Event) {
  const file = filesFrom(event)[0]
  const userId = props.userId
  if (file) void act(async signal => {
    const plugin = await importNativePlugin(file)
    signal.throwIfAborted()
    await installNativePlugin(userId, plugin)
  })
}

function importProject(event: Event) {
  const files = filesFrom(event)
  const { userId, sessionId } = props
  if (files.length) void act(async signal => {
    const selected = await importProjectGuidance(files)
    signal.throwIfAborted()
    await setNativeProject(userId, sessionId, { ...selected, path: '' })
  })
}

function saveProjectPath() {
  const selected = project.value
  const { userId, sessionId } = props
  if (selected) void act(() => setNativeProject(userId, sessionId, { name: selected.name, instructions: selected.instructions, path: projectPath.value }))
}

function togglePlugin(id: string, event: Event, sessionId?: string) {
  const enabled = (event.target as HTMLInputElement).checked
  const userId = props.userId
  void act(() => setNativePluginEnabled(userId, id, enabled, sessionId))
}

async function removePlugin(id: string) {
  const userId = props.userId
  if (id === 'builtin-readonly-mcp') closeNativeMCPConnection(userId)
  await removeNativePlugin(userId, id)
}

function discoverOAuth() {
  const userId = props.userId
  const client = policy.value?.oauth
  if (!client || !connectorEnabled.value) return
  void act(async signal => {
    discovery.value = undefined
    resourceSelection.value = []
    const login = await authorizeNativeMCP(client, signal)
    assertWorkbenchAccountToken(userId)
    const result = await discoverNativeMCPResources(userId, { endpoint: login.client.resource, login }, signal)
    signal.throwIfAborted()
    discovery.value = result
  })
}

function discover() {
  if (!connectorEnabled.value || !policy.value?.allow_direct_mcp) return
  const userId = props.userId
  const requested = { endpoint: endpoint.value, token: accessToken.value }
  accessToken.value = ''
  void act(async signal => {
    discovery.value = undefined
    resourceSelection.value = []
    assertWorkbenchAccountToken(userId)
    const result = await discoverNativeMCPResources(userId, requested, signal)
    signal.throwIfAborted()
    discovery.value = result
  })
}

function approve() {
  const selected = discovery.value
  const { userId, sessionId } = props
  if (selected) void act(async signal => {
    signal.throwIfAborted()
    assertWorkbenchAccountToken(userId)
    await approveNativeMCPResources(userId, sessionId, selected, resourceSelection.value)
    signal.throwIfAborted()
    discovery.value = undefined
    resourceSelection.value = []
  })
}
</script>
