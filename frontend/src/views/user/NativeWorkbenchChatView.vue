<template>
  <WorkbenchChatLayout native @new-conversation="newConversation">
    <template #history="{ close }">
      <section class="bs-chat-history native-history" aria-label="本机对话">
        <div class="bs-chat-history-heading">本机对话</div>
        <div class="bs-chat-history-scroll">
          <div v-for="session in sessions" :key="session.id" class="bs-chat-history-row" :class="{ active: session.id === sessionId }">
            <RouterLink class="bs-chat-history-title" :to="sessionRoute(session.id)" :title="session.title" @click="close">{{ session.title }}</RouterLink>
            <span v-if="runtime.busy && runtime.sessionId === session.id" class="native-running-dot" aria-label="正在运行" />
          </div>
        </div>
        <button v-if="status?.history_available" type="button" class="bs-chat-load-more" @click="openLegacy">导入旧版对话</button>
        <RouterLink v-if="status?.history_available" class="bs-chat-load-more" to="/workbench/chat?history=1" @click="close">旧版对话</RouterLink>
      </section>
    </template>

    <div class="bs-chat native-workbench">
      <div v-if="loading" class="bs-chat-startup" role="status">正在打开工作区…</div>
      <div v-else-if="startupError" class="bs-chat-startup">
        <p role="alert">{{ startupError }}</p>
        <button type="button" class="bs-chat-text-button" @click="initialize">重新加载</button>
        <RouterLink class="bs-chat-text-button" to="/workbench/chat?history=1">查看旧版对话</RouterLink>
      </div>
      <template v-else>
        <header class="bs-chat-header native-header">
          <div class="native-title">
            <h1 :title="currentSession?.title">{{ currentSession?.title || '对话助手' }}</h1>
            <span>{{ conversationSyncStatus === 'synced' ? '已同步到账号' : '仅此设备' }}</span>
          </div>
          <button v-if="currentSession && !active && conversationSyncStatus !== 'synced'" type="button" class="bs-chat-text-button" :disabled="pending || resumable || conversationSyncStatus === 'pending'" @click="syncConversation">同步到账号</button>
          <button v-if="currentSession && !active" type="button" class="bs-chat-icon" aria-label="重命名对话" title="重命名对话" @click="renameOpen = true"><Icon name="edit" size="sm" /></button>
          <button v-if="messages.length" type="button" class="bs-chat-icon" aria-label="导出对话" title="导出对话" @click="exportChat"><Icon name="download" size="sm" /></button>
          <button v-if="currentSession && !active" type="button" class="bs-chat-icon" aria-label="删除对话" title="删除对话" @click="deleteOpen = true"><Icon name="trash" size="sm" /></button>
          <button type="button" class="bs-chat-text-button" :aria-pressed="filesOpen" @click="filesOpen = !filesOpen"><Icon name="document" size="sm" />工作区文件<span v-if="sessionFiles.length" class="bs-chat-file-count">{{ sessionFiles.length }}</span></button>
        </header>

        <div class="native-body">
          <div class="bs-chat-column native-conversation">
            <div v-if="currentSession || active" ref="scroll" class="bs-chat-message-scroll" @scroll.passive="onScroll">
              <div class="bs-chat-content">
                <template v-for="(message, index) in messages" :key="index">
                  <div v-if="message.role === 'user'" class="bs-chat-user-message native-message">
                    <div class="bs-chat-user-bubble">{{ userText(message) }}</div>
                  </div>
                  <article v-else-if="message.role === 'assistant'" class="bs-chat-assistant-message native-message">
                    <ChatMarkdown :content="answerText(message)" :files="fileLinks" @preview="showVersion($event.version_id)" />
                  </article>
                </template>
                <div v-if="active" class="native-progress">
                  <div v-for="tool in runtime.tools" :key="tool.id" class="native-tool-row">
                    <Icon :name="tool.finished ? (tool.failed ? 'x' : 'check') : 'refresh'" size="sm" />
                    <span :title="toolLabel(tool.name)">{{ toolLabel(tool.name) }}</span>
                  </div>
                  <ChatMarkdown v-if="runtime.output" :content="runtime.output" :files="fileLinks" @preview="showVersion($event.version_id)" />
                  <p v-else class="native-subtle" role="status">正在处理…</p>
                </div>
                <p v-if="checkpoint?.status === 'partial'" class="native-subtle">这轮保留了已完成的内容。你可以继续追问。</p>
                <p v-else-if="checkpoint?.status === 'stopped'" class="native-subtle">已停止这轮任务。</p>
                <div v-if="!active && resumable" class="native-resume">
                  <p>有一条未完成的任务。可以从本机检查点继续。</p>
                  <div class="native-actions">
                    <button type="button" class="btn btn-primary btn-sm" :disabled="pending || runtime.busy" @click="resume">继续任务</button>
                    <button type="button" class="btn btn-secondary btn-sm" :disabled="pending || runtime.busy" @click="abandon">结束这轮</button>
                  </div>
                </div>
                <div v-if="sessionFiles.some(file => file.source === 'generated') && !active" class="native-artifacts">
                  <button v-for="file in sessionFiles.filter(file => file.source === 'generated')" :key="file.id" type="button" class="bs-chat-text-button" @click="showVersion(file.id)"><Icon name="document" size="sm" />{{ file.name }}</button>
                </div>
              </div>
            </div>
            <div v-else class="bs-chat-welcome native-welcome">
              <img :src="app.siteLogo || '/logo.svg'" alt="" class="bs-chat-hero-mark" />
              <h1>今天想做什么？</h1>
            </div>

            <div class="bs-chat-composer-seat native-composer-seat">
              <div v-if="active" class="native-actions native-steering">
                <button type="button" class="bs-chat-text-button" :disabled="!draft.trim()" @click="steer">补充要求</button>
              </div>
              <div v-else class="native-key-row">
                <Select v-if="keys.length" v-model="keyId" :options="keyOptions" placeholder="选择 API Key" aria-label="选择 API Key" :disabled="pending || resumable" />
                <button v-if="status?.agent_group_id && !keys.some(key => key.name === 'Agent专用')" type="button" class="bs-chat-text-button" :disabled="pending" @click="createKey">创建 Agent专用 Key</button>
                <RouterLink to="/keys" class="bs-chat-text-button">管理 Key</RouterLink>
                <button v-if="library.length || status?.uploads_enabled" type="button" class="bs-chat-text-button" @click="filesOpen = true">从工作区添加</button>
              </div>
              <ChatComposer
                v-model="draft"
                v-model:model="modelId"
                v-model:effort="effort"
                v-model:web-search="webSearch"
                :models="models"
                :attachments="attachments"
                :busy="active"
                :disabled="!active && (!model || !keyId || pending || resumable || runtime.busy)"
                :search-enabled="searchEnabled"
                :search-price-per1000-usd="status?.search_price_per_1000_usd"
                :uploads-enabled="Boolean(model?.supports_tools && keyId)"
                :max-files="maxFiles"
                :attachment-extensions="extensions"
                :error="errorMessage"
                @send="submit"
                @stop="runtime.stop"
                @files="stageFiles"
                @remove-attachment="removeAttachment"
              />
            </div>
          </div>

          <aside v-if="filesOpen" class="native-files" aria-label="工作区文件">
            <header class="native-file-header">
              <h2>工作区文件</h2>
              <button type="button" class="bs-chat-icon" aria-label="关闭文件面板" @click="closeFiles"><Icon name="x" size="sm" /></button>
            </header>
            <div v-if="filePreview" class="native-file-preview">
              <div class="native-file-heading">
                <button type="button" class="bs-chat-text-button" @click="clearPreview">返回文件</button>
                <h3 :title="filePreview.name">{{ filePreview.name }}</h3>
              </div>
              <div class="native-actions">
                <button type="button" class="bs-chat-text-button" @click="downloadVersion(filePreview)">下载</button>
                <button v-if="!filePreview.inLibrary" type="button" class="bs-chat-text-button" @click="saveVersion(filePreview)">保存到本机文件</button>
                <button v-if="status?.uploads_enabled" type="button" class="bs-chat-text-button" :disabled="Boolean(syncing) || syncStatus[filePreview.id] === 'synced'" @click="syncVersion(filePreview)">{{ syncStatus[filePreview.id] === 'synced' ? '已同步' : syncing === filePreview.id ? '正在同步…' : '同步到私有云' }}</button>
                <button v-if="status?.uploads_enabled && syncStatus[filePreview.id] === 'synced'" type="button" class="bs-chat-text-button" @click="askDeleteCloud(filePreview)">删除云端副本</button>
                <button v-if="filePreview.inLibrary" type="button" class="bs-chat-text-button" @click="removeLibraryVersion(filePreview)">移出本机文件</button>
              </div>
              <iframe v-if="previewMarkup" title="Word 阅读预览" sandbox="" :srcdoc="previewMarkup" />
              <img v-else-if="previewImage" :src="previewImage" :alt="filePreview.name" />
              <pre v-else-if="previewText">{{ previewText }}</pre>
              <p v-else class="native-subtle" role="status">{{ previewNote }}</p>
            </div>
            <div v-else-if="legacyOpen" class="native-file-lists">
              <div class="native-file-row"><h3>旧版对话</h3><button type="button" class="bs-chat-text-button" @click="legacyOpen = false">返回文件</button></div>
              <p class="native-subtle">导入完整回答和可访问的附件。旧版数据与用量记录会保留。</p>
              <div v-for="conversation in legacyConversations" :key="conversation.id" class="native-file-row">
                <span class="native-file-name" :title="conversation.title">{{ conversation.title }}</span>
                <button type="button" class="bs-chat-text-button" :disabled="pending || runtime.busy || legacyBusyId === conversation.id" @click="importLegacy(conversation)">{{ legacyBusyId === conversation.id ? '正在导入…' : '导入' }}</button>
              </div>
              <button v-if="legacyCursor" type="button" class="bs-chat-text-button" :disabled="legacyLoading" @click="loadLegacy(legacyCursor)">{{ legacyLoading ? '正在读取…' : '加载更多' }}</button>
              <p v-else-if="!legacyConversations.length && !legacyLoading" class="native-subtle">没有可导入的旧版对话。</p>
            </div>
            <div v-else class="native-file-lists">
              <section v-if="sessionFiles.length">
                <h3>对话文件</h3>
                <button v-for="file in sessionFiles" :key="file.id" type="button" class="native-file-button" @click="showVersion(file.id)">{{ file.name }}</button>
              </section>
              <section>
                <h3>本机文件</h3>
                <p v-if="!library.length" class="native-subtle">保存对话产物后，可在这里复用。</p>
                <div v-for="file in library" :key="file.id" class="native-file-row">
                  <button type="button" class="native-file-button" @click="showVersion(file.id)">{{ file.name }}</button>
                  <button type="button" class="bs-chat-text-button" :disabled="active || pending || resumable || !model?.supports_tools" @click="stageVersion(file)">添加</button>
                </div>
              </section>
              <section v-if="status?.uploads_enabled">
                <div class="native-file-row"><h3>私有云文件</h3><button type="button" class="bs-chat-text-button" :disabled="cloudBusy" @click="loadCloud()">{{ cloudLoaded ? '刷新' : '查看' }}</button></div>
                <div v-for="file in cloudFiles" :key="file.versionId" class="native-file-row">
                  <span class="native-file-name" :title="file.name">{{ file.name }}</span>
                  <button type="button" class="bs-chat-text-button" :disabled="cloudBusy" @click="restoreCloud(file)">保存到本机</button>
                  <button type="button" class="bs-chat-text-button" :disabled="cloudBusy || pending" @click="requestCloudDelete(file.resourceId, file.name)">删除</button>
                </div>
                <button v-if="cloudCursor" type="button" class="bs-chat-text-button" :disabled="cloudBusy" @click="loadCloud(cloudCursor)">加载更多</button>
              </section>
            </div>
          </aside>
        </div>
      </template>
    </div>

    <ConfirmDialog :show="deleteOpen" title="删除对话" message="将删除本机对话、检查点和未保存到文件库的产物，并清除模型结果回放。已同步的文件、使用记录和费用会保留。" confirm-text="删除" :loading="pending" @confirm="removeConversation" @cancel="deleteOpen = false" />
    <ConfirmDialog :show="cloudDeleteOpen" title="删除云端文件" :message="`将从私有云删除「${cloudResourceName}」及该资源的云端版本。本机副本会保留。`" confirm-text="删除云端副本" :loading="pending" @confirm="removeCloudCopy" @cancel="cloudDeleteOpen = false" />
    <BaseDialog :show="renameOpen" title="重命名对话" @close="renameOpen = false">
      <form class="native-actions" @submit.prevent="renameConversation">
        <input v-model="newTitle" class="input" maxlength="100" aria-label="对话名称" required />
        <button type="submit" class="btn btn-primary btn-sm" :disabled="pending || !newTitle.trim()">保存</button>
      </form>
    </BaseDialog>
  </WorkbenchChatLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, toRaw, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { keysAPI } from '@/api/keys'
import { refreshAuthTokens } from '@/api/tokenRefresh'
import { workbenchChatApi } from '@/api/workbenchChat'
import WorkbenchChatLayout from '@/components/layout/WorkbenchChatLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import ChatComposer from '@/components/workbench/chat/ChatComposer.vue'
import ChatMarkdown from '@/components/workbench/chat/ChatMarkdown.vue'
import { useAppStore, useAuthStore } from '@/stores'
import { useNativeWorkbenchStore } from '@/stores/nativeWorkbench'
import { chatError } from '@/stores/workbenchChat'
import type { ApiKey } from '@/types'
import type { ChatArtifact, ChatConversation, ChatModel, ChatStatus } from '@/types/workbenchChat'
import { cancelModelOperation, deleteModelOperation } from '@/workbench-native/modelTransport'
import { projectCheckpoint } from '@/workbench-native/presentation'
import type { NativeCheckPoint, NativeRunPolicy } from '@/workbench-native/protocol'
import { openNativeWorkspace, type NativeFileVersion, type NativeSession, type NativeWorkspace } from '@/workbench-native/workspace'
import type { NativeFileSync } from '@/workbench-native/workspace/types'
import { createNativeCloudFiles, type NativeCloudResource } from '@/workbench-native/workspace/cloud'
import { createLegacyWorkbenchMigration } from '@/workbench-native/workspace/legacy'
import { createNativeConversationSync, type NativeConversationSyncStatus } from '@/workbench-native/workspace/conversationSync'
import '@/components/workbench/chat/chat.css'

const app = useAppStore()
const auth = useAuthStore()
const runtime = useNativeWorkbenchStore()
const route = useRoute()
const router = useRouter()
const workspace = shallowRef<NativeWorkspace>()
const conversationSync = shallowRef<ReturnType<typeof createNativeConversationSync>>()
const status = shallowRef<ChatStatus>()
const sessions = ref<NativeSession[]>([])
const models = ref<ChatModel[]>([])
type KeyChoice = Pick<ApiKey, 'id' | 'name' | 'group_id'>
const keys = ref<KeyChoice[]>([])
const keyId = ref<number>()
const modelId = ref('')
const effort = ref('')
const webSearch = ref(false)
const loading = ref(true)
const pending = ref(false)
const startupError = ref('')
const actionError = ref('')
const draft = ref('')
const sessionFiles = ref<NativeFileVersion[]>([])
const library = ref<NativeFileVersion[]>([])
const staged = shallowRef(new Map<string, { resource: ChatArtifact; file?: File }>())
const diskCheckpoint = shallowRef<NativeCheckPoint>()
const filesOpen = ref(false)
const filePreview = shallowRef<NativeFileVersion>()
const previewMarkup = ref('')
const previewText = ref('')
const previewImage = ref('')
const previewNote = ref('')
const deleteOpen = ref(false)
const renameOpen = ref(false)
const newTitle = ref('')
const syncing = ref('')
const syncStatus = ref<Record<string, string>>({})
const syncEntries = shallowRef<NativeFileSync[]>([])
const cloudFiles = ref<NativeCloudResource[]>([])
const cloudCursor = ref<string>()
const cloudBusy = ref(false)
const cloudLoaded = ref(false)
const conversationSyncStates = ref<Record<string, NativeConversationSyncStatus>>({})
const cloudDeleteOpen = ref(false)
const cloudResourceId = ref('')
const cloudResourceName = ref('')
const legacyOpen = ref(false)
const legacyLoading = ref(false)
const legacyBusyId = ref('')
const legacyConversations = ref<ChatConversation[]>([])
const legacyCursor = ref<string>()
const scroll = ref<HTMLElement>()
let follow = true
let refreshNumber = 0
let accountScope: AbortController | undefined
let previewScope: AbortController | undefined
let unobserve: (() => void) | undefined
let initializeRevision = 0

const sessionId = computed(() => typeof route.params.conversationId === 'string' ? route.params.conversationId : '')
const currentSession = computed(() => sessions.value.find(s => s.id === sessionId.value))
const conversationSyncStatus = computed(() => conversationSyncStates.value[sessionId.value] ?? 'local_only')
const active = computed(() => runtime.busy && runtime.sessionId === sessionId.value)
const checkpoint = computed(() => runtime.sessionId === sessionId.value && runtime.checkpoint ? runtime.checkpoint : diskCheckpoint.value)
const resumable = computed(() => !active.value && (checkpoint.value?.status === 'running' || checkpoint.value?.status === 'interrupted'))
const messages = computed(() => checkpoint.value?.messages ?? [])
const model = computed(() => models.value.find(m => m.id === modelId.value))
const errorMessage = computed(() => actionError.value || (runtime.sessionId === sessionId.value ? runtime.error : '') || checkpoint.value?.error || '')
const searchEnabled = computed(() => Boolean(status.value?.search_enabled && model.value?.supports_tools))
const keyOptions = computed(() => keys.value.map(key => ({ label: key.name, value: key.id })))
const attachments = computed(() => [...staged.value.values()].map(item => item.resource))
const fileLinks = computed(() => sessionFiles.value.map(asResource))
const maxFiles = computed(() => status.value?.max_files || 8)
const extensions = ['.txt', '.md', '.json', '.csv', '.docx', '.xlsx', '.pptx', '.zip', '.png', '.jpg', '.jpeg', '.webp']

function asResource(file: NativeFileVersion): ChatArtifact {
  return { id: file.resourceId, version_id: file.id, name: file.name, mime: file.mime, bytes: file.bytes, source: file.source }
}
function sessionRoute(id?: string) {
  return { name: 'NativeWorkbenchChat', params: { conversationId: id || '' } }
}
function report(error: unknown) { actionError.value = chatError(error) }

async function loadKeys(group: number, signal: AbortSignal) {
  const result: KeyChoice[] = []
  for (let page = 1; ; page++) {
    const current = await keysAPI.list(page, 100, { group_id: group, status: 'active' }, { signal })
    result.push(...current.items.filter(key => !key.managed && key.status === 'active' && key.group_id === group)
      .map(({ id, name, group_id }) => ({ id, name, group_id })))
    if (page >= current.pages || !current.items.length) break
  }
  signal.throwIfAborted()
  keys.value = result
  keyId.value = result.find(key => key.id === keyId.value)?.id
    ?? result.find(key => key.name === 'Agent专用')?.id ?? result[0]?.id
}

async function initialize() {
  const revision = ++initializeRevision
  const account = auth.user?.id
  accountScope?.abort()
  loading.value = true
  if (runtime.busy && runtime.accountId !== account) await runtime.stopAndWait()
  if (revision !== initializeRevision) return
  unobserve?.()
  workspace.value?.close()
  conversationSync.value?.close()
  conversationSync.value = undefined
  workspace.value = undefined
  status.value = undefined
  sessions.value = []
  diskCheckpoint.value = undefined
  sessionFiles.value = []
  library.value = []
  cloudFiles.value = []
  conversationSyncStates.value = {}
  cloudCursor.value = undefined
  cloudLoaded.value = false
  legacyOpen.value = false
  legacyConversations.value = []
  legacyCursor.value = undefined
  models.value = []
  keys.value = []
  keyId.value = undefined
  staged.value = new Map()
  draft.value = ''
  clearPreview()
  startupError.value = ''
  actionError.value = ''
  if (!account) { loading.value = false; return }
  const controller = new AbortController()
  const { signal } = controller
  accountScope = controller
  loading.value = true
  try {
    const config = await workbenchChatApi.status()
    signal.throwIfAborted()
    if (!config.browser_native_enabled || !config.agent_group_id) {
      startupError.value = '浏览器工作台当前未启用。'
      return
    }
    status.value = config
    const opened = await openNativeWorkspace(account)
    if (signal.aborted) { opened.close(); return }
    workspace.value = opened
    const catalog = await workbenchChatApi.models()
    signal.throwIfAborted()
    models.value = catalog.models.filter(m => m.protocol === 'responses')
    modelId.value = models.value.find(m => m.id === catalog.default_model)?.id ?? models.value[0]?.id ?? ''
    await loadKeys(config.agent_group_id, signal)
    const sync = createNativeConversationSync(account, opened, { policy: policy(), beforeDelete: cleanupModelOperations })
    conversationSync.value = sync
    const remote = await sync.refresh(signal).catch(error => {
      if (!signal.aborted) report(error)
      return []
    })
    signal.throwIfAborted()
    conversationSyncStates.value = Object.fromEntries(remote.map(record => [record.id, record.deleted ? 'deleted' : 'synced']))
    unobserve = opened.observe(() => { void refresh().catch(report) })
    await refresh()
    if (!models.value.length) actionError.value = '工作台暂无可用的 GPT Responses 模型。'
  } catch (error) {
    if (!signal.aborted) startupError.value = chatError(error)
  } finally {
    if (!signal.aborted) loading.value = false
  }
}

async function refresh() {
  const current = workspace.value
  if (!current) return
  const id = sessionId.value
  const revision = ++refreshNumber
  const [all, files, saved, sync, data] = await Promise.all([
    current.listSessions(), id ? current.listFiles(id) : [],
    current.listLibraryFiles(), current.listFileSync(), id ? current.loadCheckpoint<NativeCheckPoint>(id) : undefined,
  ])
  if (current !== workspace.value || revision !== refreshNumber) return
  sessions.value = all
  sessionFiles.value = files
  library.value = saved
  syncEntries.value = sync
  syncStatus.value = Object.fromEntries(sync.map(item => [item.versionId, item.status]))
  diskCheckpoint.value = data ? projectCheckpoint(data) : undefined
  if (filePreview.value) filePreview.value = [...files, ...saved].find(file => file.id === filePreview.value?.id) ?? filePreview.value
}

watch(() => auth.user?.id, initialize, { immediate: true })
watch(modelId, () => {
  effort.value = model.value?.default_reasoning_effort ?? ''
  if (!searchEnabled.value) webSearch.value = false
})
watch(sessionId, () => {
  actionError.value = ''
  staged.value = new Map()
  draft.value = ''
  diskCheckpoint.value = undefined
  sessionFiles.value = []
  follow = true
  clearPreview()
  void refresh().catch(report)
})
watch(() => [runtime.output, messages.value.length], async () => {
  if (!follow) return
  await nextTick()
  if (scroll.value && follow) scroll.value.scrollTop = scroll.value.scrollHeight
})
watch(() => [runtime.busy, runtime.sessionId, runtime.checkpoint?.status] as const, ([busy, id, state]) => {
  if (!busy && id && ['completed', 'partial', 'stopped', 'failed'].includes(state || '') &&
      conversationSyncStates.value[id] && conversationSyncStates.value[id] !== 'local_only' && conversationSyncStates.value[id] !== 'deleted') {
    void publishConversation(id)
  }
})
watch(renameOpen, open => { if (open) newTitle.value = currentSession.value?.title ?? '' })
watch(filesOpen, open => { if (!open) clearPreview() })
onBeforeUnmount(() => {
  accountScope?.abort()
  unobserve?.()
  conversationSync.value?.close()
  workspace.value?.close()
  clearPreview()
})

function token() {
  const value = localStorage.getItem('auth_token') || auth.token
  if (!value || !auth.user) throw new Error('请重新登录后继续。')
  return value
}
async function refreshToken(failedToken: string) {
  const accountId = auth.user?.id
  const result = await refreshAuthTokens({ failedAccessToken: failedToken })
  return auth.user?.id === accountId ? result.access_token : undefined
}
function policy(): NativeRunPolicy | undefined {
  if (!model.value || !keyId.value) return
  return {
    model: structuredClone(toRaw(model.value)), reasoning: effort.value, keyId: keyId.value,
    webSearch: webSearch.value && searchEnabled.value,
    searchPrice: typeof status.value?.search_price_per_1000_usd === 'number' ? status.value.search_price_per_1000_usd / 1000 : undefined,
    office: status.value?.office_enabled === true,
    maxModelCalls: status.value?.browser_max_model_calls ?? 24,
    maxToolCalls: status.value?.browser_max_tool_calls ?? 64,
  }
}
async function run(id: string, policy: NativeRunPolicy, prompt?: string, files?: string[]) {
  const userId = auth.user?.id
  const key = await keysAPI.getById(policy.keyId)
  if (!userId || auth.user?.id !== userId || key.managed || !key.key || key.user_id !== userId) throw new Error('请选择自己的普通 API Key。')
  if (prompt !== undefined && (key.status !== 'active' || key.group_id !== status.value?.agent_group_id)) throw new Error('该 Key 已停用或已更改分组。')
  runtime.start({ userId, sessionId: id, sessionToken: token(), key: key.key, policy, prompt, files })
}
async function cleanupModelOperations(lease: import('@/workbench-native/workspace').NativeSessionLease) {
  const saved = await lease.loadCheckpoint<NativeCheckPoint>()
  if (saved) {
    const operations = new Set([...(saved.modelOperationIds ?? []), ...(saved.pending ? [saved.pending.id] : [])])
    await Promise.all([...operations].map(id => deleteModelOperation(id, token(), refreshToken)))
  }
  const remote = await lease.listRemoteRequests()
  if (!remote.length) return
  const remoteIds = new Set<string>()
  for (const entry of remote) {
    if (typeof entry.value === 'string') { remoteIds.add(entry.value); continue }
    if (!entry.value || typeof entry.value !== 'object') continue
    const identity = entry.value as { id?: unknown }
    if (typeof identity.id === 'string') remoteIds.add(identity.id)
  }
  await Promise.all([...remoteIds].map(id => workbenchChatApi.deleteNativeOperationPayload(id)))
}
async function publishConversation(id: string) {
  const sync = conversationSync.value
  if (!sync || runtime.busy || id !== sessionId.value) return
  try {
    const result = await sync.publish(id)
    conversationSyncStates.value = { ...conversationSyncStates.value, [id]: result.status }
    if (result.branch) actionError.value = '其他设备也更新了此对话，已为本机内容创建独立副本。'
    await refresh()
  } catch (error) { report(error) }
}
async function syncConversation() {
  const sync = conversationSync.value
  if (!sync || !sessionId.value || pending.value || active.value || resumable.value) return
  pending.value = true
  actionError.value = ''
  try {
    await sync.setLocalOnly(sessionId.value, false)
    conversationSyncStates.value = { ...conversationSyncStates.value, [sessionId.value]: await sync.status(sessionId.value) }
    await refresh()
  } catch (error) { report(error) }
  finally { pending.value = false }
}
async function createKey() {
  if (pending.value || !status.value?.agent_group_id) return
  pending.value = true
  actionError.value = ''
  const group = status.value.agent_group_id
  const signal = accountScope?.signal
  try {
    const id = await navigator.locks.request('hahacode-workbench-key:' + auth.user?.id + ':' + group, async () => {
      signal?.throwIfAborted()
      await loadKeys(group, signal ?? new AbortController().signal)
      const existing = keys.value.find(key => key.name === 'Agent专用')
      if (existing) return existing.id
      return (await keysAPI.create('Agent专用', group)).id
    })
    signal?.throwIfAborted()
    keyId.value = id
    await loadKeys(group, signal ?? new AbortController().signal)
  } catch (error) { if (!signal?.aborted) report(error) }
  finally { pending.value = false }
}
async function submit() {
  const current = workspace.value
  const selected = policy()
  const prompt = draft.value.trim()
  const files = [...staged.value.values()]
  if (!current || !selected || !prompt || pending.value || runtime.busy || resumable.value) return
  if (new TextEncoder().encode(prompt).length > 32 * 1024) { report(new Error('消息过长，请分段发送或添加为文件。')); return }
  const hasImages = files.some(item => item.resource.mime.startsWith('image/'))
  if (hasImages && !selected.model.supports_vision) { report(new Error('当前模型不支持图片输入，请切换支持图片的模型。')); return }
  pending.value = true
  actionError.value = ''
  let id = sessionId.value
  try {
    if (!id) {
      const session = await current.createSession(Array.from(prompt.replace(/\s+/g, ' ')).slice(0, 52).join(''))
      id = session.id
      await router.push(sessionRoute(id))
    }
    const versions = await current.withSession(id, async lease => {
      const result: string[] = []
      for (const item of files) {
        if (item.file) {
          const version = await lease.commitFile({
            name: item.file.name, blob: new Blob([item.file], { type: item.resource.mime }), source: 'upload',
            operation: { id: 'attachment:' + item.resource.version_id, value: true },
          })
          result.push(version.id)
        } else {
          result.push(item.resource.version_id)
        }
      }
      return result
    })
    if (current !== workspace.value || id !== sessionId.value) return
    await run(id, selected, prompt, versions)
    draft.value = ''
    staged.value = new Map()
  } catch (error) {
    if (current === workspace.value && (!id || id === sessionId.value)) {
      draft.value = prompt
      staged.value = new Map(files.map(item => [item.resource.version_id, item]))
      report(error)
    }
  } finally { pending.value = false }
}
async function resume() {
  const saved = diskCheckpoint.value
  if (!saved || pending.value || !resumable.value) return
  pending.value = true
  actionError.value = ''
  try { await run(sessionId.value, saved.policy) }
  catch (error) { report(error) }
  finally { pending.value = false }
}
async function abandon() {
  if (!workspace.value || !resumable.value || pending.value) return
  pending.value = true
  actionError.value = ''
  try {
    await workspace.value.withSession(sessionId.value, async lease => {
      const saved = await lease.loadCheckpoint<NativeCheckPoint>()
      if (!saved || !['running', 'interrupted'].includes(saved.status)) return
      if (saved.pending) await cancelModelOperation(saved.pending.id, token(), refreshToken)
      await lease.saveCheckpoint({ ...saved, pending: undefined, status: 'stopped', error: undefined })
    })
    await refresh()
  } catch (error) { report(error) }
  finally { pending.value = false }
}
function steer() {
  const text = draft.value.trim()
  if (!active.value || !text || text.length > 16_000) return
  runtime.steer(text)
  draft.value = ''
}
function newConversation() { void router.push(sessionRoute()); actionError.value = ''; draft.value = ''; staged.value = new Map() }
async function removeConversation() {
  const current = workspace.value
  const id = sessionId.value
  if (!current || !id || active.value || pending.value) return
  pending.value = true
  try {
    if (conversationSync.value) await conversationSync.value.delete(id)
    else await current.deleteSession(id, cleanupModelOperations)
    deleteOpen.value = false
    await router.replace(sessionRoute())
  } catch (error) { report(error) }
  finally { pending.value = false }
}
async function openLegacy() {
  legacyOpen.value = true
  filesOpen.value = true
  if (!legacyConversations.value.length) await loadLegacy()
}
async function loadLegacy(cursor?: string) {
  if (legacyLoading.value) return
  const userId = auth.user?.id
  const signal = accountScope?.signal
  if (!userId) return
  legacyLoading.value = true
  try {
    const page = await createLegacyWorkbenchMigration(userId).list(cursor, signal)
    signal?.throwIfAborted()
    legacyConversations.value = cursor ? [...legacyConversations.value, ...page.items] : page.items
    legacyCursor.value = page.next_cursor
  } catch (error) { if (!signal?.aborted) report(error) }
  finally { legacyLoading.value = false }
}
async function importLegacy(conversation: ChatConversation) {
  const current = workspace.value
  const userId = auth.user?.id
  const signal = accountScope?.signal
  if (!current || !userId || pending.value || runtime.busy) return
  legacyBusyId.value = conversation.id
  actionError.value = ''
  try {
    const result = await createLegacyWorkbenchMigration(userId).import(current, conversation, policy(), signal)
    signal?.throwIfAborted()
    await refresh()
    legacyOpen.value = false
    await router.push(sessionRoute(result.session.id))
    filesOpen.value = Boolean(result.files.length)
  } catch (error) { if (!signal?.aborted) report(error) }
  finally { legacyBusyId.value = '' }
}
async function renameConversation() {
  if (!workspace.value || !sessionId.value || !newTitle.value.trim()) return
  try {
    await workspace.value.renameSession(sessionId.value, newTitle.value.trim())
    renameOpen.value = false
  } catch (error) { report(error) }
}
function stageFiles(files: File[]) {
  actionError.value = ''
  const next = new Map(staged.value)
  for (const file of files) {
    if (next.size >= maxFiles.value) { report(new Error('本轮已达到附件数量上限。')); break }
    if (!file.size || file.size > (status.value?.max_file_bytes ?? 24 * 1024 * 1024) || !extensions.some(ext => file.name.toLowerCase().endsWith(ext))) {
      report(new Error('附件格式或大小不受支持。'))
      continue
    }
    const id = crypto.randomUUID()
    const mime = file.type || (file.name.toLowerCase().endsWith('.png') ? 'image/png' : /\.jpe?g$/i.test(file.name) ? 'image/jpeg' : '')
    next.set(id, { file, resource: { id, version_id: id, name: file.name, bytes: file.size, mime } })
  }
  staged.value = next
}
function stageVersion(file: NativeFileVersion) {
  if (staged.value.size >= maxFiles.value) { report(new Error('本轮已达到附件数量上限。')); return }
  staged.value = new Map(staged.value).set(file.id, { resource: asResource(file) })
}
function removeAttachment(id: string) {
  const next = new Map(staged.value)
  next.delete(id)
  staged.value = next
}
function clearPreview() {
  previewScope?.abort()
  if (previewImage.value) URL.revokeObjectURL(previewImage.value)
  filePreview.value = undefined
  previewText.value = ''
  previewMarkup.value = ''
  previewImage.value = ''
  previewNote.value = ''
}
function closeFiles() { filesOpen.value = false; clearPreview() }
async function showVersion(id: string) {
  const current = workspace.value
  if (!current) return
  clearPreview()
  filesOpen.value = true
  const controller = new AbortController()
  const { signal } = controller
  previewScope = controller
  try {
    const version = await current.getFileVersion(id)
    signal.throwIfAborted()
    if (!version) throw new Error('这个文件版本已删除。')
    filePreview.value = version
    previewNote.value = '正在读取本机文件…'
    const file = await current.readFile(id, signal)
    if (/\.docx$/i.test(file.name)) {
      const { renderDOCXPreview } = await import('@/components/workbench/chat/docxPreview')
      const html = await renderDOCXPreview(new Uint8Array(await file.arrayBuffer()), signal)
      signal.throwIfAborted()
      previewMarkup.value = html
    } else if (/\.(txt|md|json|csv)$/i.test(file.name)) {
      const text = await file.slice(0, 128 * 1024).text()
      signal.throwIfAborted()
      previewText.value = text + (file.size > 128 * 1024 ? '\n…' : '')
      previewNote.value = '文件内容为空。'
    } else if (/\.(png|jpe?g)$/i.test(file.name)) {
      signal.throwIfAborted()
      previewImage.value = URL.createObjectURL(file.slice(0, file.size, /\.png$/i.test(file.name) ? 'image/png' : 'image/jpeg'))
    } else if (/\.(xlsx|pptx)$/i.test(file.name)) {
      const { BrowserOfficeClient } = await import('@/workbench-native/office/client')
      signal.throwIfAborted()
      const reader = new BrowserOfficeClient()
      try {
        const action = /\.xlsx$/i.test(file.name) ? 'read_xlsx' : 'read_pptx'
        const result = await reader.run({ action, args: {}, source: { name: file.name, bytes: await file.arrayBuffer() } }, signal)
        signal.throwIfAborted()
        previewText.value = JSON.stringify(result.summary, null, 2)
      } finally { reader.dispose() }
    } else {
      previewNote.value = '下载原件查看此格式。'
    }
  } catch (error) {
    if (!signal.aborted) previewNote.value = chatError(error)
  }
}
function download(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = name
  link.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
async function downloadVersion(file: NativeFileVersion) {
  try {
    const blob = await workspace.value?.readFile(file.id)
    if (blob) download(blob, file.name)
  } catch (error) { report(error) }
}
async function saveVersion(file: NativeFileVersion) {
  try { await workspace.value?.saveToLibrary(file.id) }
  catch (error) { report(error) }
}
async function removeLibraryVersion(file: NativeFileVersion) {
  try { await workspace.value?.removeFromLibrary(file.id); clearPreview() }
  catch (error) { report(error) }
}
function cloud() {
  const id = auth.user?.id
  if (!id) throw new Error('请重新登录后继续。')
  return createNativeCloudFiles(id)
}
async function syncVersion(file: NativeFileVersion) {
  const current = workspace.value
  if (!current || syncing.value) return
  syncing.value = file.id
  actionError.value = ''
  try {
    await current.queueFileSync(file.id)
    await current.syncFile(file.id, cloud().upload, accountScope?.signal)
    if (cloudLoaded.value) await loadCloud()
  } catch (error) { report(error) }
  finally { syncing.value = '' }
}
async function loadCloud(cursor?: string) {
  if (cloudBusy.value) return
  cloudBusy.value = true
  const signal = accountScope?.signal
  try {
    const page = await cloud().list(cursor, signal)
    signal?.throwIfAborted()
    cloudFiles.value = cursor ? [...cloudFiles.value, ...page.files] : page.files
    cloudCursor.value = page.nextCursor
    cloudLoaded.value = true
  } catch (error) { if (!signal?.aborted) report(error) }
  finally { cloudBusy.value = false }
}
async function askDeleteCloud(file: NativeFileVersion) {
  const remote = syncEntries.value.find(item => item.versionId === file.id)?.cloud
  if (!remote) { report(new Error('找不到此文件对应的云端副本。')); return }
  requestCloudDelete(remote.resourceId, file.name)
}
function requestCloudDelete(resourceId: string, name: string) {
  cloudResourceId.value = resourceId
  cloudResourceName.value = name
  cloudDeleteOpen.value = true
}
async function removeCloudCopy() {
  const current = workspace.value
  if (!current || !cloudResourceId.value || pending.value) return
  pending.value = true
  try {
    await current.deleteCloudFile(cloudResourceId.value, cloud().delete, accountScope?.signal)
    cloudFiles.value = cloudFiles.value.filter(file => file.resourceId !== cloudResourceId.value)
    cloudDeleteOpen.value = false
    cloudResourceId.value = ''
    cloudResourceName.value = ''
    await refresh()
  } catch (error) { report(error) }
  finally { pending.value = false }
}
async function restoreCloud(resource: NativeCloudResource) {
  const current = workspace.value
  if (!current || cloudBusy.value) return
  cloudBusy.value = true
  try {
    const existing = library.value.find(file => file.sha256 === resource.sha256 && file.name === resource.name)
    if (existing) { await showVersion(existing.id); return }
    const file = await cloud().download(resource, accountScope?.signal)
    const version = await current.importFile({ name: resource.name, blob: file })
    await showVersion(version.id)
  } catch (error) { report(error) }
  finally { cloudBusy.value = false }
}
function onScroll() {
  const el = scroll.value
  follow = !el || el.scrollHeight - el.scrollTop - el.clientHeight < 72
}
function answerText(message: Extract<NativeCheckPoint['messages'][number], { role: 'assistant' }>) {
  return message.content.map(part => part.type === 'text' ? part.text : '').join('')
}
function userText(message: Extract<NativeCheckPoint['messages'][number], { role: 'user' }>) {
  return typeof message.content === 'string' ? message.content : message.content
    .filter(part => part.type === 'text').map(part => part.text).join('')
}
function exportChat() {
  const markdown = messages.value.map(message => {
    if (message.role === 'user') return '## 用户\n\n' + message.content
    return message.role === 'assistant' ? '## 助手\n\n' + answerText(message) : ''
  }).join('\n\n')
  download(new Blob([markdown], { type: 'text/markdown' }), (currentSession.value?.title || '对话').replace(/[\\/:*?"<>|]/g, '_') + '.md')
}
function toolLabel(name: string) {
  const labels: Record<string, string> = {
    list_workspace_files: '查看对话文件', read_text: '读取文本', write_text: '生成文本文件', web_search: '联网搜索', web_read: '读取网页',
    create_docx: '新建 Word 文档', read_docx: '读取 Word 文档', edit_docx: '修改 Word 文档', batch_edit_docx: '批量修改 Word 文档',
    create_xlsx: '新建 Excel 工作簿', read_xlsx: '读取 Excel 工作簿', edit_xlsx: '修改 Excel 工作簿',
    create_pptx: '新建 PPT', template_pptx: '套用 PPT 模板', read_pptx: '读取 PPT', edit_pptx: '修改 PPT',
  }
  return labels[name] || '处理工作区任务'
}
</script>

<style scoped>
.native-workbench { display: flex; flex-direction: column; height: 100%; min-height: 0; }
.native-history { height: 100%; }
.native-running-dot { width: 6px; height: 6px; flex: 0 0 auto; border-radius: 50%; background: #22a875; }
.native-header { gap: 6px; }
.native-title { min-width: 0; flex: 1; display: flex; align-items: center; gap: 10px; }
.native-title h1 { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.native-title span, .native-subtle { font-size: 12px; color: var(--bc-muted, #697080); }
.native-title span { flex: 0 0 auto; }
.native-body { position: relative; display: flex; min-height: 0; flex: 1; }
.native-conversation { min-width: 0; }
.native-message { margin: 18px 0; }
.native-welcome { margin: auto 0; text-align: center; }
.native-welcome img { margin: 0 auto 16px; }
.native-composer-seat { padding-top: 8px; }
.native-key-row, .native-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 6px 10px; }
.native-key-row, .native-steering { margin: 0 auto 6px; width: min(100%, 760px); }
.native-key-row :deep(.select-container) { max-width: min(235px, 55vw); }
.native-resume { padding: 14px; border-radius: 12px; background: rgb(128 128 128 / 9%); }
.native-resume p { margin-bottom: 8px; }
.native-progress, .native-artifacts { display: grid; gap: 6px; margin: 12px 0 24px; }
.native-tool-row { display: flex; align-items: center; gap: 8px; min-width: 0; font-size: 13px; color: var(--bc-muted, #697080); }
.native-tool-row span { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.native-files { flex: 0 1 400px; min-width: 280px; overflow: auto; border-left: 1px solid rgb(128 128 128 / 18%); padding: 12px; background: var(--bc-surface, #fff); }
:global(.dark) .native-files { background: var(--bc-surface, #1e1f23); }
.native-file-header, .native-file-heading, .native-file-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; min-width: 0; }
.native-file-header h2, .native-file-lists h3 { font-weight: 600; }
.native-file-lists section, .native-file-preview { margin-top: 14px; }
.native-file-heading h3, .native-file-name, .native-file-button { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.native-file-button { display: block; width: 100%; padding: 7px 5px; text-align: left; }
.native-file-button:hover { background: rgb(128 128 128 / 8%); }
.native-file-row > button:last-child { flex-shrink: 0; }
.native-file-preview iframe { display: block; width: 100%; min-height: 65vh; margin-top: 8px; border: 0; }
.native-file-preview pre { white-space: pre-wrap; overflow-wrap: anywhere; font-size: 12px; }
.native-file-preview img { max-width: 100%; height: auto; }
@media (max-width: 767px) {
  .native-files { position: absolute; z-index: 10; inset: 0; }
  .native-title span { display: none; }
}
</style>
