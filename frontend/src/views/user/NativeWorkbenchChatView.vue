<template>
  <WorkbenchChatLayout @new-conversation="newConversation">
    <template #history="{ close }">
      <section v-if="sessions.length" class="bs-chat-history native-history" aria-label="对话记录">
        <div class="bs-chat-history-heading">对话记录</div>
        <div class="bs-chat-history-scroll">
          <div v-for="session in sessions" :key="session.id" class="bs-chat-history-row" :class="{ active: session.id === sessionId }">
            <RouterLink class="bs-chat-history-title" :to="sessionRoute(session.id)" :title="session.title" @click="close">{{ session.title }}</RouterLink>
            <span v-if="runtime.busy && runtime.sessionId === session.id" class="native-running-dot" aria-label="正在运行" />
          </div>
          <button v-if="moreSessions" type="button" class="bs-chat-text-button" :disabled="listLoading" @click="loadConversationList(true)">更多对话</button>
        </div>
      </section>
    </template>

    <div class="bs-chat native-workbench">
      <div v-if="loading" class="bs-chat-startup" role="status">正在打开工作区…</div>
      <div v-else-if="startupError" class="bs-chat-startup">
        <p role="alert">{{ startupError }}</p>
        <button type="button" class="bs-chat-text-button" @click="initialize">重新加载</button>
      </div>
      <template v-else>
        <header class="bs-chat-header native-header">
          <div class="native-title">
            <h1 :title="currentSession?.title">{{ currentSession?.title || '对话助手' }}</h1>
            <span v-if="currentSession" role="status">{{ conversationSyncLabel }}</span>
          </div>
          <div class="native-header-actions">
            <button v-if="currentSession && !active && (conversationSyncStatus === 'pending' || conversationSyncStatus === 'offline' || deliveryError)" type="button" class="bs-chat-text-button native-sync-button" aria-label="重试同步" :disabled="pending" @click="retrySync">
              <Icon name="upload" size="sm" /><span>重试同步</span>
            </button>
            <button v-if="currentSession && !active" type="button" class="bs-chat-icon" aria-label="重命名对话" title="重命名对话" @click="renameOpen = true"><Icon name="edit" size="sm" /></button>
            <button v-if="exportMessages.length" type="button" class="bs-chat-icon" aria-label="导出对话" title="导出对话" @click="chatExportOpen = true"><Icon name="download" size="sm" /></button>
            <button v-if="currentSession && !active" type="button" class="bs-chat-icon" aria-label="删除对话" title="删除对话" @click="deleteOpen = true"><Icon name="trash" size="sm" /></button>
            <button ref="fileToggle" type="button" class="bs-chat-text-button native-file-toggle" aria-label="工作区文件" title="工作区文件" :aria-expanded="filesOpen" :aria-controls="filesOpen ? filePanelId : undefined" @click="filesOpen ? closeFiles() : (filesOpen = true)">
              <Icon name="document" size="sm" /><span class="native-file-toggle-label">工作区文件</span><span v-if="fileLinks.length" class="bs-chat-file-count">{{ fileLinks.length }}</span>
            </button>
          </div>
        </header>

        <div class="native-body">
          <div class="bs-chat-column native-conversation" :class="{ 'native-landing': landing }" :inert="compactFiles && filesOpen">
            <div v-if="!landing" ref="scroll" class="bs-chat-message-scroll" @scroll.passive="onScroll">
              <div class="bs-chat-content">
                <button v-if="earlierAvailable" type="button" class="bs-chat-text-button" :disabled="earlierLoading || active" @click="loadEarlier">加载更早的消息</button>
                <section v-for="turn in turnViews" :key="turn.runId ?? turn.id" class="native-turn">
                  <div class="bs-chat-user-message">
                    <div v-if="turn.attachments.length" class="bs-chat-user-files">
                      <button v-for="file in turn.attachments" :key="file.versionId" type="button" :title="file.name" @click="showVersion(file.versionId)">
                        <Icon name="document" size="sm" /><span>{{ file.name }}</span>
                      </button>
                    </div>
                    <div v-if="userText(turn.user)" class="bs-chat-user-bubble">{{ userText(turn.user) }}</div>
                  </div>

                  <TurnProcess
                    class="native-turn-response"
                    :has-process="turn.process.length > 0"
                    :running="turn.running"
                    :elapsed-ms="turn.durationMs"
                    :progress-label="liveProgressLabel"
                  >
                    <template #process>
                      <template v-for="block in turn.process" :key="block.id">
                        <NativeTurnActivity v-if="block.kind === 'activity'" :items="block.items" />
                        <div v-else-if="block.kind === 'steering'" class="bs-chat-user-message native-steering-message">
                          <div class="bs-chat-user-bubble">{{ block.text }}</div>
                        </div>
                        <div v-else class="bs-chat-step-commentary">
                          <ChatMarkdown :content="block.text" :files="fileLinks" @preview="showVersion($event.version_id)" />
                        </div>
                      </template>
                    </template>
                    <template #live>
                      <ChatMarkdown v-if="runtime.output" :content="runtime.output" :files="fileLinks" @preview="showVersion($event.version_id)" />
                    </template>
                    <ResultSection
                      v-if="turn.text || turn.files.length"
                      class="bs-chat-assistant-message native-message"
                      :text="turn.text"
                      :files="turn.files"
                      :linked-files="fileLinks"
                      :citations="turn.running ? undefined : turn.citations"
                      @preview="showVersion($event.version_id)"
                      @download="downloadById($event.version_id)"
                      @reference="replyActions.get(turn.id)?.showReference($event.id)"
                    />
                    <NativeReplyActions
                      v-if="!turn.running && (turn.text || turn.citations.length)"
                      :ref="instance => assignReplyActions(turn.id, instance)"
                      :text="turn.text"
                      :timestamp="turn.timestamp"
                      :title="currentSession?.title || '对话'"
                      :citations="turn.citations"
                      :retryable="turn.retryable"
                      @retry="retryOpen = true"
                    />
                  </TurnProcess>
                </section>
                <TurnProcess v-if="active && !turnViews.length" :has-process="false" running :progress-label="liveProgressLabel" />
                <p v-if="checkpoint?.status === 'partial'" class="native-subtle">这轮保留了已完成的内容。你可以继续追问。</p>
                <p v-else-if="checkpoint?.status === 'stopped'" class="native-subtle">已停止这轮任务。</p>
                <div v-if="!active && resumable" class="native-resume">
                  <p>有一条未完成的任务。可以从本机检查点继续。</p>
                  <div class="native-actions">
                    <button type="button" class="btn btn-primary btn-sm" :disabled="pending || runtime.busy" @click="resume">继续任务</button>
                    <button type="button" class="btn btn-secondary btn-sm" :disabled="pending || runtime.busy" @click="abandon">结束这轮</button>
                  </div>
                </div>
              </div>
            </div>

            <div class="bs-chat-composer-seat native-composer-seat">
              <button v-if="!landing && !follow" type="button" class="bs-chat-return-bottom" @click="returnToBottom">
                <Icon name="arrowDown" size="sm" />回到底部
              </button>
              <div v-if="landing" class="bs-chat-welcome native-welcome">
                <img :src="siteLogo" alt="" class="bs-chat-hero-mark" width="44" height="44" />
                <h2>今天想做什么？</h2>
              </div>
              <div v-if="active" class="native-actions native-steering">
                <button type="button" class="bs-chat-text-button" :disabled="!draft.trim() || runtime.steeringPending" @click="steer">{{ runtime.steeringPending ? '正在提交补充…' : '补充要求' }}</button>
              </div>
              <div v-if="runtime.recoverableSteering.has(sessionId)" class="native-actions native-steering">
                <button type="button" class="bs-chat-text-button" @click="restoreSteeringDraft">恢复未发送的补充</button>
              </div>
              <ChatComposer
                v-model="draft"
                v-model:model="modelId"
                v-model:effort="effort"
                v-model:web-search="webSearch"
                :models="models"
                :attachments="attachments"
                :busy="active"
                :disabled="!active && (!model || pending || resumable || runtime.busy || checkingSession)"
                :search-enabled="searchEnabled"
                :search-unavailable-reason="searchUnavailableReason"
                :search-price-per1000-usd="status?.search_price_per_1000_usd"
                :uploads-enabled="Boolean(model?.supports_tools)"
                :workspace-files-enabled="Boolean(model?.supports_tools && (library.length || status?.uploads_enabled))"
                :max-files="maxFiles"
                :attachment-extensions="extensions"
                :error="errorMessage"
                @send="submit"
                @stop="runtime.stop"
                @files="stageFiles"
                @open-workspace-files="filesOpen = true"
                @remove-attachment="removeAttachment"
              />
            </div>
          </div>

          <aside v-if="filesOpen" :id="filePanelId" class="native-files" aria-label="工作区文件" @keydown.esc.stop="closeFiles">
            <header class="native-file-header">
              <h2>工作区文件</h2>
              <button ref="fileClose" type="button" class="bs-chat-icon" aria-label="关闭文件面板" @click="closeFiles"><Icon name="x" size="sm" /></button>
            </header>
            <div v-if="filePreview" class="native-file-preview">
              <div class="native-file-heading">
                <button type="button" class="bs-chat-text-button" @click="clearPreview">返回文件</button>
                <h3 :title="filePreview.name">{{ filePreview.name }}</h3>
              </div>
              <div class="native-actions">
                <button type="button" class="bs-chat-text-button" @click="downloadVersion(filePreview)">下载</button>
                <button v-if="!filePreview.inLibrary" type="button" class="bs-chat-text-button" @click="saveVersion(filePreview)">保存到本机文件</button>
                <button v-if="status?.uploads_enabled" type="button" class="bs-chat-text-button" :disabled="Boolean(syncing) || syncStatus[filePreview.id] === 'synced'" @click="syncVersion(filePreview)">{{ syncStatus[filePreview.id] === 'synced' ? '已同步' : syncing === filePreview.id ? '正在同步…' : syncStatus[filePreview.id] === 'pending' ? '补传到私有云' : '同步到私有云' }}</button>
                <button v-if="status?.uploads_enabled && syncEntries.some(file => file.versionId === filePreview?.id && file.cloud)" type="button" class="bs-chat-text-button" @click="askDeleteCloud(filePreview)">删除云端副本</button>
                <button v-if="filePreview.inLibrary" type="button" class="bs-chat-text-button" @click="removeLibraryVersion(filePreview)">移出本机文件</button>
              </div>
              <iframe v-if="previewMarkup" title="Word 阅读预览" sandbox="" :srcdoc="previewMarkup" />
              <img v-else-if="previewImage" :src="previewImage" :alt="filePreview.name" />
              <pre v-else-if="previewText">{{ previewText }}</pre>
              <p v-else class="native-subtle" role="status">{{ previewNote }}</p>
            </div>
            <div v-else class="native-file-lists">
              <section v-if="fileLinks.length">
                <h3>对话文件</h3>
                <div v-for="file in fileLinks" :key="file.version_id" class="native-file-row">
                  <button type="button" class="native-file-button" @click="showVersion(file.version_id)">{{ file.name }}</button>
                  <span v-if="syncStatus[file.version_id] === 'pending'" class="native-subtle">待上传</span>
                  <span v-else-if="syncStatus[file.version_id] === 'local_unavailable'" class="native-subtle">仅原设备</span>
                </div>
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
            <p v-if="fileError" class="bs-chat-small-error native-file-error" role="alert">{{ fileError }}</p>
          </aside>
        </div>
      </template>
    </div>

    <ConfirmDialog :show="deleteOpen" danger title="删除对话" message="将删除本机对话、检查点和未保存到文件库的产物，并清除模型结果回放。已同步的文件、使用记录和费用会保留。" confirm-text="删除" @confirm="removeConversation" @cancel="deleteOpen = false" />
    <ConfirmDialog :show="cloudDeleteOpen" danger title="删除云端文件" :message="`将从私有云删除「${cloudResourceName}」及该资源的云端版本。本机副本会保留。`" confirm-text="删除云端副本" @confirm="removeCloudCopy" @cancel="cloudDeleteOpen = false" />
    <ConfirmDialog :show="retryOpen" title="重新生成回复" message="将用本轮原消息和附件生成新的回复。模型调用和联网搜索可能再次计费。" confirm-text="重新生成" @confirm="regenerate" @cancel="retryOpen = false" />
    <ChatExportDialog v-if="chatExportOpen" :show="chatExportOpen" :title="currentSession?.title" :messages="exportMessages" @close="chatExportOpen = false" />
    <BaseDialog :show="renameOpen" title="重命名对话" @close="renameOpen = false">
      <form class="native-actions" @submit.prevent="renameConversation">
        <input v-model="newTitle" class="input" maxlength="100" aria-label="对话名称" required />
        <button type="submit" class="btn btn-primary btn-sm" :disabled="pending || !newTitle.trim()">保存</button>
      </form>
    </BaseDialog>
  </WorkbenchChatLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, toRaw, useId, watch, type ComponentPublicInstance } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useMediaQuery } from '@vueuse/core'
import { refreshAuthTokens } from '@/api/tokenRefresh'
import { workbenchChatApi } from '@/api/workbenchChat'
import WorkbenchChatLayout from '@/components/layout/WorkbenchChatLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import ChatComposer from '@/components/workbench/chat/ChatComposer.vue'
import ChatMarkdown from '@/components/workbench/chat/ChatMarkdown.vue'
import ChatExportDialog from '@/components/workbench/chat/ChatExportDialog.vue'
import ResultSection from '@/components/workbench/chat/ResultSection.vue'
import NativeTurnActivity from '@/components/workbench/chat/NativeTurnActivity.vue'
import NativeReplyActions from '@/components/workbench/chat/NativeReplyActions.vue'
import TurnProcess from '@/components/workbench/chat/TurnProcess.vue'
import { useAppStore, useAuthStore } from '@/stores'
import { useNativeWorkbenchStore } from '@/stores/nativeWorkbench'
import { chatError } from '@/utils/workbenchChatError'
import { sanitizeUrl } from '@/utils/url'
import type { ChatArtifact, ChatCitation, ChatMessage, ChatModel, ChatStatus } from '@/types/workbenchChat'
import { cancelModelOperation, deleteModelOperation } from '@/workbench-native/modelTransport'
import { projectCheckpoint, restoreReplacedTurn, type NativePresentedCheckPoint, type NativePresentedTurn } from '@/workbench-native/presentation'
import type { NativeCheckPoint, NativeRunPolicy } from '@/workbench-native/protocol'
import { buildNativeCompletedTurn } from '@/workbench-native/context'
import { openNativeWorkspace, type NativeFileVersion, type NativeSession, type NativeWorkspace } from '@/workbench-native/workspace'
import type { NativeFileSync } from '@/workbench-native/workspace/types'
import { assertWorkbenchAccountToken, createNativeCloudFiles, type NativeCloudResource } from '@/workbench-native/workspace/cloud'
import { createNativeConversationSync, selectedConversationTurns, syncTurnPresentation, type NativeConversationFile, type NativeConversationSyncStatus } from '@/workbench-native/workspace/conversationSync'
import { createNativeDeliveries } from '@/workbench-native/workspace/deliveries'
import type { NativeConversationChange } from '@/workbench-native/workspace/conversationRecord'
import '@/components/workbench/chat/chat.css'

const app = useAppStore()
const auth = useAuthStore()
const runtime = useNativeWorkbenchStore()
const route = useRoute()
const router = useRouter()
const workspace = shallowRef<NativeWorkspace>()
const conversationSync = shallowRef<ReturnType<typeof createNativeConversationSync>>()
const deliveries = shallowRef<ReturnType<typeof createNativeDeliveries>>()
const status = shallowRef<ChatStatus>()
const sessions = ref<NativeSession[]>([])
const models = ref<ChatModel[]>([])
const modelId = ref('')
const effort = ref('')
const searchPreference = ref(true)
const explicitSearchPreference = ref(false)
const conversationSearchPreference = ref<boolean>()
const loading = ref(true)
const pending = ref(false)
const startupError = ref('')
const actionError = ref('')
const draft = ref('')
const sessionFiles = ref<NativeFileVersion[]>([])
const library = ref<NativeFileVersion[]>([])
const staged = shallowRef(new Map<string, { resource: ChatArtifact; file?: File }>())
const diskCheckpoint = shallowRef<NativePresentedCheckPoint>()
const filesOpen = ref(false)
const compactFiles = useMediaQuery('(max-width: 820px)')
const filePanelId = useId()
const fileToggle = ref<HTMLButtonElement>()
const fileClose = ref<HTMLButtonElement>()
const filePreview = shallowRef<NativeFileVersion>()
const previewMarkup = ref('')
const previewText = ref('')
const previewImage = ref('')
const previewNote = ref('')
const fileError = ref('')
const deleteOpen = ref(false)
const renameOpen = ref(false)
const retryOpen = ref(false)
const chatExportOpen = ref(false)
const replyActions = new Map<string, InstanceType<typeof NativeReplyActions>>()
const newTitle = ref('')
const syncing = ref('')
const syncStatus = ref<Record<string, string>>({})
const syncEntries = shallowRef<NativeFileSync[]>([])
const cloudFiles = ref<NativeCloudResource[]>([])
const cloudCursor = ref<string>()
const cloudBusy = ref(false)
const cloudLoaded = ref(false)
const conversationSyncStates = ref<Record<string, NativeConversationSyncStatus>>({})
const cloudConversationFiles = shallowRef<NativeConversationFile[]>([])
const conversationChanges = shallowRef<NativeConversationChange[]>([])
const moreSessions = ref(false)
const listLoading = ref(false)
const earlierAvailable = ref(false)
const earlierLoading = ref(false)
const checkingSession = ref(false)
const deliveryError = ref('')
const cloudDeleteOpen = ref(false)
const cloudResourceId = ref('')
const cloudResourceName = ref('')
const scroll = ref<HTMLElement>()
const follow = ref(true)
let refreshNumber = 0
let accountScope: AbortController | undefined
let previewScope: AbortController | undefined
let unobserve: (() => void) | undefined
let initializeRevision = 0
let selectionScope: AbortController | undefined

const sessionId = computed(() => typeof route.params.conversationId === 'string' ? route.params.conversationId : '')
const currentSession = computed(() => sessions.value.find(s => s.id === sessionId.value))
const conversationSyncStatus = computed(() => conversationSyncStates.value[sessionId.value] ?? 'local_only')
const conversationSyncLabel = computed(() => {
  if (checkingSession.value) return '正在检查同步…'
  if (deliveryError.value) return '文件待补传'
  switch (conversationSyncStatus.value) {
    case 'synced': return '已同步到账号'
    case 'pending': return '本机已保存，待同步'
    case 'offline': return '尚未检查云端更新'
    default: return '暂存于本机'
  }
})
const active = computed(() => runtime.busy && runtime.sessionId === sessionId.value)
const landing = computed(() => !currentSession.value && !active.value)
const siteLogo = computed(() => sanitizeUrl(app.siteLogo || '', { allowRelative: true, allowDataUrl: true }) || '/logo.svg')
const checkpoint = computed(() => active.value && runtime.checkpoint ? runtime.checkpoint : diskCheckpoint.value)
const resumable = computed(() => !active.value && (checkpoint.value?.status === 'running' || checkpoint.value?.status === 'interrupted'))
const turns = computed(() => syncTurnPresentation(active.value && runtime.checkpoint ? runtime.turns : diskCheckpoint.value?.turns ?? [], conversationChanges.value))
const retryTarget = computed(() => {
  const last = turns.value.at(-1)
  if (runtime.busy || pending.value || checkpoint.value?.status !== 'completed' || !last?.runId ||
      last.runId !== checkpoint.value.runId || !userText(last.user).trim()) return
  if (last.attachments.some(attachment => !sessionFiles.value.some(file => file.id === attachment.versionId) &&
    !cloudConversationFiles.value.some(file => file.version_id === attachment.versionId && file.state === 'synced'))) return
  return last
})
const turnViews = computed(() => turns.value.map((turn, index, all) => {
  const citations: ChatCitation[] = turn.references.map((source, sourceIndex) => ({
    id: `${turn.id}-${sourceIndex}`, url: source.url, title: source.title, excerpt: source.snippet,
  }))
  const answers = turn.items.flatMap(item => item.kind === 'assistant' && item.placement === 'answer'
    ? [{ id: item.id, text: answerText(item.message), timestamp: item.message.timestamp }]
    : [])
  return {
    ...turn,
    process: groupProcessItems(turn.items),
    files: turnArtifacts(turn),
    citations,
    running: active.value && index === all.length - 1,
    text: answers.map(answer => answer.text).join('\n\n'),
    timestamp: answers.at(-1)?.timestamp,
    retryable: retryTarget.value?.id === turn.id,
  }
}))
const liveProgressLabel = computed(() => {
  const phase = runtime.phase
  switch (phase?.kind) {
    case 'preparing-tools': return '准备调用工具…'
    case 'executing-tools': {
      const running = turns.value.at(-1)?.items.filter(item => item.kind === 'tool' && item.state === 'running') ?? []
      if (running.length > 1) return `正在执行 ${running.length} 项工具…`
      const tool = running[0]
      return tool?.kind === 'tool' ? tool.label : '正在执行工具…'
    }
    case 'processing-results': return '正在整理工具结果…'
    case 'finalizing': return '正在整理回答…'
    case 'reconnecting': return `正在接回模型响应… ${phase.attempt}/${phase.limit}`
    case 'retrying': return `正在重试模型调用… ${phase.attempt}/${phase.limit}`
    case 'waiting-for-capacity': return `模型忙，等待重试… ${phase.attempt}/${phase.limit}`
    default: return runtime.output ? undefined : '正在生成回答…'
  }
})
const exportMessages = computed<ChatMessage[]>(() => turnViews.value.flatMap((turn, index) => {
  const user = { id: turn.id + '-user', role: 'user' as const, content: userText(turn.user), timestamp: turn.user.timestamp }
  const answer = { id: turn.id + '-answer', role: 'assistant' as const, content: { text: turn.text, artifacts: turn.files }, timestamp: turn.timestamp }
  return [user, ...(turn.text || turn.files.length ? [answer] : [])].map((message, offset) => ({
    id: message.id, conversation_id: sessionId.value, run_id: turn.runId || turn.id, sequence: index * 2 + offset,
    role: message.role, content: message.content, created_at: message.timestamp ? new Date(message.timestamp).toISOString() : '',
  }))
}))
const model = computed(() => models.value.find(m => m.id === modelId.value))
const errorMessage = computed(() => actionError.value || (runtime.sessionId === sessionId.value ? runtime.error : '') || checkpoint.value?.error || '')
const searchEnabled = computed(() => Boolean(status.value?.search_enabled && model.value?.supports_tools))
const searchUnavailableReason = computed(() => {
  if (!model.value) return ''
  if (!status.value?.search_enabled) return status.value?.search_allowed ? '工作台搜索供应商尚未就绪，请联系管理员。' : ''
  return model.value.supports_tools ? '' : '当前模型未确认支持工具调用，请更换模型。'
})
const searchPreferenceKey = computed(() => auth.user?.id ? `workbench-chat-search:${auth.user.id}` : '')
const webSearch = computed({
  get: () => searchEnabled.value && (explicitSearchPreference.value ? searchPreference.value : conversationSearchPreference.value ?? true),
  set(enabled: boolean) {
    searchPreference.value = enabled
    explicitSearchPreference.value = true
    if (!searchPreferenceKey.value) return
    try { localStorage.setItem(searchPreferenceKey.value, enabled ? 'on' : 'off') }
    catch { /* Keep the selection in memory when browser storage is unavailable. */ }
  },
})
const attachments = computed(() => [...staged.value.values()].map(item => item.resource))
const fileLinks = computed(() => {
  const files = new Map(cloudConversationFiles.value.map(file => [file.version_id, cloudFileResource(file)]))
  for (const file of sessionFiles.value) files.set(file.id, asResource(file))
  return [...files.values()]
})
const maxFiles = computed(() => status.value?.max_files || 8)
const extensions = ['.txt', '.md', '.json', '.csv', '.docx', '.xlsx', '.pptx', '.zip', '.png', '.jpg', '.jpeg', '.webp']

type TurnItem = NativePresentedTurn['items'][number]
type ActivityItem = Extract<TurnItem, { kind: 'tool' | 'reasoning' }>
type ProcessBlock = { id: string; kind: 'activity'; items: ActivityItem[] } | { id: string; kind: 'commentary' | 'steering'; text: string }

function groupProcessItems(items: TurnItem[]): ProcessBlock[] {
  const blocks: ProcessBlock[] = []
  for (const item of items) {
    if (item.kind === 'assistant') {
      if (item.placement === 'commentary') blocks.push({ id: item.id, kind: 'commentary', text: answerText(item.message) })
    } else if (item.kind === 'steering') {
      blocks.push({ id: item.id, kind: 'steering', text: userText(item.message) })
    } else {
      const previous = blocks.at(-1)
      if (previous?.kind === 'activity') previous.items.push(item)
      else blocks.push({ id: item.id, kind: 'activity', items: [item] })
    }
  }
  return blocks
}

function turnArtifacts(turn: NativePresentedTurn) {
  const remote = selectedConversationTurns(conversationChanges.value).find(item => item.id === turn.runId)
  const ids = new Set(remote?.output_version_ids ?? turn.deliveryVersionIds ?? [])
  return fileLinks.value.filter(file => ids.has(file.version_id))
}

function assignReplyActions(id: string, instance: Element | ComponentPublicInstance | null) {
  if (instance) replyActions.set(id, instance as InstanceType<typeof NativeReplyActions>)
  else replyActions.delete(id)
}

function asResource(file: NativeFileVersion): ChatArtifact {
  return { id: file.resourceId, version_id: file.id, name: file.name, mime: file.mime, bytes: file.bytes, source: file.source }
}
function cloudFileResource(file: NativeConversationFile): ChatArtifact {
  return { id: file.resource_id ?? file.version_id, version_id: file.version_id, name: file.name, mime: file.mime,
    bytes: file.bytes ?? 0, source: file.source ?? 'upload' }
}
function sessionRoute(id?: string) {
  return { name: 'NativeWorkbenchChat', params: { conversationId: id || '' } }
}
function report(error: unknown) { actionError.value = chatError(error) }

async function initialize() {
  const revision = ++initializeRevision
  const account = auth.user?.id
  accountScope?.abort()
  selectionScope?.abort()
  loading.value = true
  if (runtime.busy && runtime.accountId !== account) await runtime.stopAndWait()
  if (revision !== initializeRevision) return
  unobserve?.()
  workspace.value?.close()
  conversationSync.value?.close()
  conversationSync.value = undefined
  deliveries.value = undefined
  workspace.value = undefined
  status.value = undefined
  sessions.value = []
  diskCheckpoint.value = undefined
  sessionFiles.value = []
  library.value = []
  cloudFiles.value = []
  conversationSyncStates.value = {}
  conversationChanges.value = []
  cloudConversationFiles.value = []
  moreSessions.value = false
  listLoading.value = false
  earlierAvailable.value = false
  checkingSession.value = false
  deliveryError.value = ''
  cloudCursor.value = undefined
  cloudLoaded.value = false
  models.value = []
  staged.value = new Map()
  draft.value = ''
  clearPreview()
  fileError.value = ''
  startupError.value = ''
  actionError.value = ''
  if (!account) { loading.value = false; return }
  const controller = new AbortController()
  const { signal } = controller
  accountScope = controller
  loading.value = true
  try {
    const opened = await openNativeWorkspace(account)
    if (signal.aborted) { opened.close(); return }
    workspace.value = opened
    await refresh()
    const [config, catalog] = await Promise.all([workbenchChatApi.status(), workbenchChatApi.models()]).catch(error => {
      if (sessions.value.length && (navigator.onLine === false || (error as { status?: number })?.status === undefined)) {
        return [undefined, undefined] as const
      }
      throw error
    })
    signal.throwIfAborted()
    if (config && (!config.browser_native_enabled || !config.agent_group_id)) {
      startupError.value = '浏览器工作台当前未启用。'
      return
    }
    status.value = config
    models.value = catalog?.models.filter(m => m.protocol === 'responses') ?? []
    modelId.value = models.value.find(m => m.id === catalog?.default_model)?.id ?? models.value[0]?.id ?? ''
    const sync = createNativeConversationSync(account, opened, {
      policy, beforeDelete: cleanupModelOperations,
      async onDeleted(id) {
        if (runtime.sessionId === id && runtime.busy) await runtime.stopAndWait()
        if (!signal.aborted && sessionId.value === id) void router.replace(sessionRoute())
      },
      onBranch(original, branch) {
        if (signal.aborted || sessionId.value !== original) return
        void router.replace(sessionRoute(branch.id)).then(() => {
          if (!signal.aborted && sessionId.value === branch.id) actionError.value = '另一设备已续写，当前回复已保存到独立分支。'
        })
      },
    })
    conversationSync.value = sync
    deliveries.value = createNativeDeliveries(account, opened)
    unobserve = opened.observe(event => {
      void refresh().catch(error => { if (!signal.aborted) report(error) })
      if (event.type === 'conversation-outbox' || event.type === 'conversation-sync') void pumpSync()
    })
    if (catalog && !models.value.length) actionError.value = '工作台暂无可用的 GPT Responses 模型。'
    void loadConversationList()
    void openConversation()
    void pumpSync()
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
  const [all, files, saved, sync, data, state, changes, manifest, queue] = await Promise.all([
    current.listSessions(), id ? current.listFiles(id) : [],
    current.listLibraryFiles(), current.listFileSync(), id ? current.loadCheckpoint<NativeCheckPoint>(id) : undefined,
    id ? current.conversationState(id) : undefined, id ? current.listConversationChanges(id) : [],
    id ? current.listConversationFiles(id) : [], id ? current.listConversationOutbox(id) : [],
  ])
  if (current !== workspace.value || revision !== refreshNumber) return
  sessions.value = all
  sessionFiles.value = files
  library.value = saved
  syncEntries.value = sync
  syncStatus.value = Object.fromEntries([...manifest.map(item => [item.version_id, item.state]), ...sync.map(item => [item.versionId, item.status])])
  cloudConversationFiles.value = manifest
  conversationChanges.value = changes
  earlierAvailable.value = Boolean(state?.oldestBefore)
  if (id && queue.length) conversationSyncStates.value = { ...conversationSyncStates.value, [id]: 'pending' }
  else if (id && state?.revision && state.remote?.revision === state.revision && conversationSyncStates.value[id] !== 'offline') {
    conversationSyncStates.value = { ...conversationSyncStates.value, [id]: 'synced' }
  }
  diskCheckpoint.value = data ? projectCheckpoint(data, files) : undefined
  const blocked = queue.find(item => item.blockedReason)
  if (blocked?.blockedReason) actionError.value = `对话保存在本机。同步失败：${blocked.blockedReason}`
  if (filePreview.value) filePreview.value = [...files, ...saved].find(file => file.id === filePreview.value?.id) ?? filePreview.value
}

watch(searchPreferenceKey, key => {
  searchPreference.value = true
  explicitSearchPreference.value = false
  if (!key) return
  try {
    const saved = localStorage.getItem(key)
    explicitSearchPreference.value = saved === 'on' || saved === 'off'
    searchPreference.value = saved !== 'off'
  }
  catch { /* Default to search when browser storage is unavailable. */ }
}, { immediate: true, flush: 'sync' })
watch(() => auth.user?.id, initialize, { immediate: true })
watch(modelId, () => {
  effort.value = model.value?.default_reasoning_effort ?? ''
}, { flush: 'sync' })
watch(sessionId, () => {
  actionError.value = ''
  retryOpen.value = false
  chatExportOpen.value = false
  staged.value = new Map()
  draft.value = ''
  diskCheckpoint.value = undefined
  sessionFiles.value = []
  cloudConversationFiles.value = []
  conversationChanges.value = []
  conversationSearchPreference.value = undefined
  earlierAvailable.value = false
  deliveryError.value = ''
  follow.value = true
  clearPreview()
  void openConversation()
})
watch(() => [runtime.output, runtime.phase, turnViews.value], async () => {
  if (!follow.value) return
  await nextTick()
  if (scroll.value && follow.value) scroll.value.scrollTop = scroll.value.scrollHeight
})
watch(() => runtime.busy, busy => {
  if (!busy) { void refresh().catch(report); void pumpSync() }
})
watch(renameOpen, open => { if (open) newTitle.value = currentSession.value?.title ?? '' })
watch(filesOpen, async open => {
  if (!open) {
    clearPreview()
    fileError.value = ''
    return
  }
  if (compactFiles.value) {
    await nextTick()
    fileClose.value?.focus()
  }
})
function onConnection() { void pumpSync(); void openConversation(false); void loadConversationList() }
function onForeground() { if (document.visibilityState === 'visible') onConnection() }
window.addEventListener('online', onConnection)
document.addEventListener('visibilitychange', onForeground)
onBeforeUnmount(() => {
  window.removeEventListener('online', onConnection)
  document.removeEventListener('visibilitychange', onForeground)
  selectionScope?.abort()
  accountScope?.abort()
  unobserve?.()
  conversationSync.value?.close()
  workspace.value?.close()
  clearPreview()
})

function token() {
  const accountId = auth.user?.id
  if (!accountId) throw new Error('请重新登录后继续。')
  return assertWorkbenchAccountToken(accountId)
}
async function refreshToken(failedToken: string) {
  const accountId = auth.user?.id
  if (!accountId) return
  assertWorkbenchAccountToken(accountId, failedToken)
  assertWorkbenchAccountToken(accountId)
  const result = await refreshAuthTokens({ failedAccessToken: failedToken })
  if (auth.user?.id !== accountId) return
  assertWorkbenchAccountToken(accountId)
  return assertWorkbenchAccountToken(accountId, result.access_token)
}
function policy(modelOverride?: string): NativeRunPolicy | undefined {
  const chosen = modelOverride ? models.value.find(item => item.id === modelOverride) : model.value
  if (!chosen) return
  return {
    model: structuredClone(toRaw(chosen)), reasoning: effort.value,
    webSearch: webSearch.value,
    searchPrice: typeof status.value?.search_price_per_1000_usd === 'number' ? status.value.search_price_per_1000_usd / 1000 : undefined,
    office: status.value?.office_enabled === true,
    maxModelCalls: status.value?.browser_max_model_calls ?? 24,
    maxToolCalls: status.value?.browser_max_tool_calls ?? 64,
  }
}
function run(id: string, policy: NativeRunPolicy, prompt?: string, files?: string[], replaceRunId?: string) {
  const userId = auth.user?.id
  if (!userId) throw new Error('请重新登录后继续。')
  runtime.start({ userId, sessionId: id, sessionToken: token(), policy, prompt, files, replaceRunId })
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
async function pumpSync() {
  const signal = accountScope?.signal
  const sync = conversationSync.value
  const files = deliveries.value
  if (!sync || signal?.aborted) return
  try { await sync.flush() }
  catch (error) { if (!signal?.aborted) report(error) }
  if (signal?.aborted) return
  try {
    await files?.flush({ signal, onSynced: id => {
      if (!signal?.aborted && id === sessionId.value) void sync.open(id).then(() => refresh()).catch(report)
    } })
    if (!signal?.aborted) deliveryError.value = ''
  } catch (error) {
    if (!signal?.aborted) deliveryError.value = chatError(error)
  }
}
async function loadConversationList(append = false) {
  const sync = conversationSync.value
  const signal = accountScope?.signal
  if (!sync || listLoading.value) return
  listLoading.value = true
  try {
    const page = await sync.list(append)
    if (!signal?.aborted) moreSessions.value = page.more
  } catch (error) {
    if (!signal?.aborted && append) report(error)
  } finally { if (!signal?.aborted) listLoading.value = false }
}
async function openConversation(restorePolicy = true) {
  selectionScope?.abort()
  const controller = new AbortController()
  selectionScope = controller
  const { signal } = controller
  const sync = conversationSync.value
  const id = sessionId.value
  checkingSession.value = Boolean(id && sync)
  try {
    await refresh()
    if (!id || !sync || signal.aborted) return
    const result = await sync.open(id, signal)
    if (signal.aborted) return
    conversationSyncStates.value = { ...conversationSyncStates.value, [id]: result }
    await refresh()
    if (signal.aborted || !restorePolicy) return
    const remembered = diskCheckpoint.value?.policy
    conversationSearchPreference.value = remembered?.webSearch
    if (remembered?.model.id && models.value.some(model => model.id === remembered.model.id)) {
      modelId.value = remembered.model.id
      if (model.value?.reasoning_efforts?.includes(remembered.reasoning)) effort.value = remembered.reasoning
    } else if (remembered?.model.id && models.value.length) {
      actionError.value = '此对话之前使用的模型已不可用，请选择当前可用的模型继续。'
    }
  } catch (error) { if (!signal.aborted) report(error) }
  finally { if (!signal.aborted) checkingSession.value = false }
}
async function retrySync() {
  if (sessionId.value) await workspace.value?.retryConversationMutations(sessionId.value)
  await pumpSync()
  await openConversation(false)
}
async function loadEarlier() {
  const sync = conversationSync.value
  const id = sessionId.value
  if (!sync || !id || earlierLoading.value) return
  earlierLoading.value = true
  const el = scroll.value
  const before = el?.scrollHeight ?? 0
  follow.value = false
  try {
    await sync.loadEarlier(id)
    if (id !== sessionId.value) return
    await refresh()
    await nextTick()
    if (el) el.scrollTop += el.scrollHeight - before
  } catch (error) { report(error) }
  finally { earlierLoading.value = false }
}
async function submit() {
  const current = workspace.value
  const selected = policy()
  const prompt = draft.value.trim()
  const files = [...staged.value.values()]
  if (!current || !selected || !prompt || pending.value || runtime.busy || resumable.value || checkingSession.value) return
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
    } else if (await conversationSync.value?.open(id) === 'deleted') {
      throw new Error('此对话已在其他设备删除。')
    }
    await Promise.all(files.filter(item => !item.file).map(item => ensureVersion(item.resource.version_id)))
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
    run(id, selected, prompt, versions)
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
async function regenerate() {
  retryOpen.value = false
  const target = retryTarget.value
  const selected = policy()
  if (!target?.runId || !selected || !sessionId.value) return
  const files = target.attachments.map(file => file.versionId)
  const attachedFiles = fileLinks.value.filter(file => files.includes(file.version_id))
  if (files.length && !selected.model.supports_tools) {
    report(new Error('当前模型不支持附件，请切换支持工具的模型。'))
    return
  }
  if (attachedFiles.some(file => file.mime.startsWith('image/')) && !selected.model.supports_vision) {
    report(new Error('当前模型不支持图片输入，请切换支持图片的模型。'))
    return
  }
  actionError.value = ''
  follow.value = true
  const original = sessionId.value
  try {
    await conversationSync.value?.open(original)
    await refresh()
    if (original !== sessionId.value || retryTarget.value?.runId !== target.runId) throw new Error('此对话已更新，请重新选择要重试的回复。')
    await Promise.all(files.map(versionId => ensureVersion(versionId)))
    run(original, selected, userText(target.user), files, target.runId)
  }
  catch (error) { report(error) }
}
async function resume() {
  const saved = diskCheckpoint.value
  if (!saved || pending.value || !resumable.value) return
  pending.value = true
  actionError.value = ''
  try { run(sessionId.value, saved.policy) }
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
      const replaced = restoreReplacedTurn(saved)
      if (replaced) { await lease.saveCheckpoint(replaced); return }
      const stopped: NativeCheckPoint = { ...saved, pending: undefined, status: 'stopped', error: undefined }
      const index = Number(Object.keys(saved.turnsByMessage ?? {}).find(key => saved.turnsByMessage?.[Number(key)]?.runId === saved.runId))
      if (!Number.isInteger(index)) { await lease.saveCheckpoint(stopped); return }
      await lease.commitProgress({ checkpoint: stopped, completedTurn: await buildNativeCompletedTurn(lease, stopped, index) })
    })
    await refresh()
  } catch (error) { report(error) }
  finally { pending.value = false }
}
function steer() {
  const text = draft.value.trim()
  if (!active.value || !text || text.length > 16_000) return
  if (runtime.steer(text)) draft.value = ''
}
function restoreSteeringDraft() {
  const text = runtime.takeRecoverableSteering(sessionId.value)
  if (text) draft.value = [draft.value, text].filter(Boolean).join('\n')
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
async function renameConversation() {
  if (!workspace.value || !sessionId.value || !newTitle.value.trim()) return
  try {
    if (conversationSync.value) await conversationSync.value.rename(sessionId.value, newTitle.value.trim())
    else await workspace.value.renameSession(sessionId.value, newTitle.value.trim())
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
  if (!staged.value.has(file.id) && staged.value.size >= maxFiles.value) {
    fileError.value = '本轮已达到附件数量上限。'
    return
  }
  fileError.value = ''
  staged.value = new Map(staged.value).set(file.id, { resource: asResource(file) })
  if (compactFiles.value) closeFiles()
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
function closeFiles() {
  filesOpen.value = false
  fileToggle.value?.focus()
}
async function showVersion(id: string) {
  const current = workspace.value
  if (!current) return
  clearPreview()
  fileError.value = ''
  filesOpen.value = true
  const controller = new AbortController()
  const { signal } = controller
  previewScope = controller
  try {
    const version = await ensureVersion(id, signal)
    signal.throwIfAborted()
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
    } else if (/\.(png|jpe?g|webp)$/i.test(file.name)) {
      signal.throwIfAborted()
      const mime = /\.png$/i.test(file.name) ? 'image/png' : /\.webp$/i.test(file.name) ? 'image/webp' : 'image/jpeg'
      previewImage.value = URL.createObjectURL(file.slice(0, file.size, mime))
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
    if (!signal.aborted) fileError.value = chatError(error)
  }
}
async function ensureVersion(id: string, signal?: AbortSignal): Promise<NativeFileVersion> {
  const local = await workspace.value?.getFileVersion(id)
  if (local) return local
  const manifest = cloudConversationFiles.value.find(file => file.version_id === id)
  if (manifest?.state === 'pending') throw new Error('请等待原浏览器上传此文件。')
  if (manifest?.state === 'local_unavailable') throw new Error('此文件仅保存在原浏览器。')
  if (!manifest || !sessionId.value || !deliveries.value) throw new Error('这个文件版本已删除。')
  return deliveries.value.hydrate(sessionId.value, manifest, signal ?? accountScope?.signal)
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
  fileError.value = ''
  try {
    const blob = await workspace.value?.readFile(file.id)
    if (blob) download(blob, file.name)
  } catch (error) { fileError.value = chatError(error) }
}
async function saveVersion(file: NativeFileVersion) {
  fileError.value = ''
  try { await workspace.value?.saveToLibrary(file.id) }
  catch (error) { fileError.value = chatError(error) }
}
async function removeLibraryVersion(file: NativeFileVersion) {
  fileError.value = ''
  try { await workspace.value?.removeFromLibrary(file.id); clearPreview() }
  catch (error) { fileError.value = chatError(error) }
}
function cloud() {
  const id = auth.user?.id
  if (!id) throw new Error('请重新登录后继续。')
  return createNativeCloudFiles(id)
}
async function syncVersion(file: NativeFileVersion) {
  const current = workspace.value
  if (!current || syncing.value) return
  if (cloudConversationFiles.value.some(item => item.version_id === file.id && item.state === 'pending')) {
    await retrySync()
    return
  }
  syncing.value = file.id
  fileError.value = ''
  try {
    await current.queueFileSync(file.id)
    await current.syncFile(file.id, cloud().upload, accountScope?.signal)
    if (cloudLoaded.value) await loadCloud()
  } catch (error) { fileError.value = chatError(error) }
  finally { syncing.value = '' }
}
async function loadCloud(cursor?: string) {
  if (cloudBusy.value) return
  cloudBusy.value = true
  const signal = accountScope?.signal
  fileError.value = ''
  try {
    const page = await cloud().list(cursor, signal)
    signal?.throwIfAborted()
    cloudFiles.value = cursor ? [...cloudFiles.value, ...page.files] : page.files
    cloudCursor.value = page.nextCursor
    cloudLoaded.value = true
  } catch (error) { if (!signal?.aborted) fileError.value = chatError(error) }
  finally { cloudBusy.value = false }
}
async function askDeleteCloud(file: NativeFileVersion) {
  const remote = syncEntries.value.find(item => item.versionId === file.id)?.cloud
  if (!remote) { fileError.value = '找不到此文件对应的云端副本。'; return }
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
  fileError.value = ''
  try {
    await current.deleteCloudFile(cloudResourceId.value, cloud().delete, accountScope?.signal)
    cloudFiles.value = cloudFiles.value.filter(file => file.resourceId !== cloudResourceId.value)
    cloudDeleteOpen.value = false
    cloudResourceId.value = ''
    cloudResourceName.value = ''
    await refresh()
  } catch (error) { fileError.value = chatError(error) }
  finally { pending.value = false }
}
async function restoreCloud(resource: NativeCloudResource) {
  const current = workspace.value
  if (!current || cloudBusy.value) return
  cloudBusy.value = true
  fileError.value = ''
  try {
    const existing = library.value.find(file => file.sha256 === resource.sha256 && file.name === resource.name)
    if (existing) { await showVersion(existing.id); return }
    const file = await cloud().download(resource, accountScope?.signal)
    const version = await current.importFile({ name: resource.name, blob: file })
    await showVersion(version.id)
  } catch (error) { fileError.value = chatError(error) }
  finally { cloudBusy.value = false }
}
function onScroll() {
  const el = scroll.value
  follow.value = !el || el.scrollHeight - el.scrollTop - el.clientHeight < 72
}
function returnToBottom() {
  follow.value = true
  if (scroll.value) scroll.value.scrollTop = scroll.value.scrollHeight
}
function answerText(message: Extract<NativeCheckPoint['messages'][number], { role: 'assistant' }>) {
  return message.content.map(part => part.type === 'text' ? part.text : '').join('')
}
function userText(message: Extract<NativeCheckPoint['messages'][number], { role: 'user' }>) {
  return typeof message.content === 'string' ? message.content : message.content
    .filter(part => part.type === 'text').map(part => part.text).join('')
}
async function downloadById(id: string) {
  try { await downloadVersion(await ensureVersion(id)) }
  catch (error) { report(error) }
}
</script>

<style scoped>
.native-workbench { display: flex; flex-direction: column; height: 100%; min-height: 0; }
.native-history { height: 100%; }
.native-running-dot { width: 6px; height: 6px; flex: none; border-radius: 50%; background: #22a875; }
.native-header {
  height: 50px;
  justify-content: space-between;
  gap: 12px;
  padding: 0 clamp(14px, 2.5vw, 28px);
  border-bottom: 1px solid var(--bc-border);
}
.native-title, .native-header-actions { display: flex; align-items: center; }
.native-title { min-width: 0; gap: 10px; }
.native-title span, .native-subtle { color: var(--bc-muted); font-size: 12px; }
.native-title span, .native-header-actions { flex: none; }
.native-header-actions { gap: 4px; }
.native-file-toggle[aria-expanded='true'] { background: var(--bc-bubble); }
.native-body { position: relative; display: flex; min-height: 0; flex: 1; }
.native-landing { overflow-y: auto; overscroll-behavior: contain; }
.native-landing .native-composer-seat {
  margin-block: auto;
  padding-block: 24px max(24px, min(10dvh, 110px));
}
.native-welcome {
  flex-direction: column;
  gap: 14px;
  margin: 0 0 clamp(20px, 4dvh, 34px);
  text-align: center;
}
.native-welcome img { width: 44px; height: 44px; }
.native-welcome h2 { margin: 0; font-size: clamp(22px, 4cqw, 30px); font-weight: 600; line-height: 1.25; }
.native-turn { margin: 16px 0 30px; }
.native-turn + .native-turn { margin-top: 32px; }
.native-turn-response { display: flex; flex-direction: column; gap: 10px; min-width: 0; }
.native-turn .bs-chat-user-files button { min-width: 0; padding: 6px 10px; font-size: 13px; }
.native-turn .bs-chat-user-files button > svg { flex: none; }
.native-turn .bs-chat-user-files button > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.native-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 6px 10px; }
.native-steering { margin-bottom: 6px; }
.native-resume { padding: 14px; border-radius: 12px; background: var(--bc-fill); }
.native-resume p { margin-bottom: 8px; }
.native-steering-message { margin-block: 8px; }
.native-files {
  flex: 0 0 clamp(280px, 28vw, 400px);
  min-width: 0;
  overflow: auto;
  overscroll-behavior: contain;
  scrollbar-width: thin;
  border-inline-start: 1px solid var(--bc-border);
  background: var(--bc-page);
}
.native-file-header, .native-file-heading, .native-file-row { display: flex; align-items: center; gap: 8px; min-width: 0; }
.native-file-header {
  position: sticky;
  top: 0;
  z-index: 1;
  justify-content: space-between;
  min-height: 48px;
  padding: 8px 16px;
  border-bottom: 1px solid var(--bc-border);
  background: var(--bc-page);
}
.native-file-header h2, .native-file-lists h3 { font-weight: 600; }
.native-file-lists, .native-file-preview { padding: 14px 16px; }
.native-file-lists section + section { margin-top: 16px; padding-top: 12px; border-top: 1px solid var(--bc-border); }
.native-file-lists h3 { margin: 0 0 6px; }
.native-file-row h3 { flex: 1; margin: 0; }
.native-file-heading h3, .native-file-name, .native-file-button { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.native-file-heading > button, .native-file-row > .bs-chat-text-button { flex: none; }
.native-file-name, .native-file-row .native-file-button { flex: 1; }
.native-file-button { display: block; width: 100%; padding: 7px 8px; border-radius: 8px; text-align: start; }
.native-file-button:hover { background: var(--bc-fill-2); }
.native-file-preview .native-actions { margin-top: 8px; }
.native-file-preview iframe { display: block; width: 100%; min-height: 55dvh; margin-top: 8px; border: 0; }
.native-file-error { margin: 0 16px 10px; }
.native-file-preview pre { margin-top: 8px; white-space: pre-wrap; overflow-wrap: anywhere; font-size: 12px; }
.native-file-preview img { max-width: 100%; height: auto; margin-top: 8px; }
@media (max-width: 820px) {
  .native-files { position: absolute; z-index: 10; inset: 0; border-inline-start: 0; }
}
@media (max-width: 767px) {
  .native-header { height: 44px; padding-inline: 12px; }
  .native-title span { display: none; }
}
@media (max-height: 400px) {
  .native-landing .native-composer-seat { padding-block: 12px; }
  .native-welcome { gap: 6px; margin-bottom: 10px; }
  .native-welcome img { width: 28px; height: 28px; }
}
@media (max-width: 460px) {
  .native-sync-button, .native-file-toggle { min-width: 32px; height: 32px; }
  .native-sync-button span, .native-file-toggle-label { display: none; }
}
@media (max-width: 460px) and (min-height: 401px) {
  .native-welcome img { width: 38px; height: 38px; }
}
</style>
