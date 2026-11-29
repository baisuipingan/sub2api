<template>
  <div class="min-w-0">
    <header class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-200 pb-3 dark:border-dark-700">
      <div class="min-w-0">
        <h4 class="break-words text-sm font-semibold">{{ entry.title }}</h4>
        <p class="mt-1 break-all text-xs text-gray-500">{{ entry.user_name || entry.user_email }}</p>
      </div>
      <div v-if="selected" class="flex gap-1 md:hidden">
        <button type="button" class="btn btn-secondary px-2 py-1 text-xs" :aria-pressed="!showCalls" @click="showCalls = false">会话</button>
        <button type="button" class="btn btn-secondary px-2 py-1 text-xs" :aria-pressed="showCalls" @click="showCalls = true">调用</button>
      </div>
    </header>

    <div class="bs-chat grid h-[62dvh] min-h-56 min-w-0 md:grid-cols-[minmax(0,1.55fr)_minmax(0,1fr)]">
      <section ref="scroll" aria-label="会话消息" tabindex="0" class="min-w-0 overflow-auto overscroll-contain py-3 md:pr-4" :class="{ 'hidden md:block': showCalls }">
        <div v-if="before || error" class="mb-3 flex flex-wrap items-center justify-center gap-2 text-xs">
          <p v-if="error" role="alert" class="text-red-600 dark:text-red-400">{{ error }}</p>
          <button type="button" class="btn btn-secondary px-2 py-1 text-xs" :disabled="loading" @click="load">
            {{ loading ? '载入中…' : error ? '重试' : '加载更早的消息' }}
          </button>
        </div>
        <LoadingSpinner v-if="loading && !turns.length" />
        <p v-else-if="!turns.length && !legacy.length && !error" class="py-6 text-center text-sm text-gray-500">暂无会话消息</p>
        <ol class="divide-y divide-gray-100 dark:divide-dark-700">
          <li v-for="message in legacy" :key="message.id" class="min-w-0 px-2 py-3 sm:px-3">
            <p class="mb-1 text-xs text-gray-500">{{ message.role === 'user' ? '用户' : '助手' }} · {{ displayTime(message.created_at) }}</p>
            <p v-if="message.role === 'user'" class="whitespace-pre-wrap break-words text-sm">{{ message.text }}</p>
            <ChatMarkdown v-else :content="message.text" class="text-sm" />
          </li>
          <li v-for="turn in turns" :key="turn.id" class="min-w-0 px-2 py-3 sm:px-3" :class="{ 'bg-primary-50/70 dark:bg-primary-950/30': turn.id === selected?.id }">
            <div class="mb-1 flex flex-wrap items-center gap-2 text-xs text-gray-500">
              <span v-if="turn.replace_turn_id">重新生成</span>
              <span v-if="replaced.has(turn.id)">已被替换</span>
              <button type="button" class="ml-auto text-primary-600 hover:underline dark:text-primary-400" :aria-pressed="turn.id === selected?.id" @click="select(turn)">调用明细</button>
            </div>
            <div v-for="message in turn.messages" :key="message.id" class="mb-3">
              <p class="mb-1 text-xs text-gray-500">
                <strong class="text-gray-800 dark:text-gray-200">{{ message.role === 'user' ? '用户' : '助手' }}</strong>
                <time class="ml-2" :datetime="message.created_at">{{ displayTime(message.created_at) }}</time>
              </p>
              <p v-if="message.role === 'user'" class="whitespace-pre-wrap break-words text-sm">{{ message.text }}</p>
              <ChatMarkdown v-else :content="message.text" class="text-sm" />
            </div>
            <ul v-if="turn.files?.length" class="flex flex-wrap gap-2">
              <li v-for="file in turn.files" :key="file.version_id" class="flex items-center gap-1.5 rounded-md border border-gray-200 px-2 py-1 text-xs dark:border-dark-700">
                <Icon name="document" size="sm" class="shrink-0" />
                <button v-if="file.state === 'synced' && file.cloud_version_id" type="button" class="break-all text-primary-600 hover:underline dark:text-primary-400" @click="openFile(file)">{{ file.name }}</button>
                <span v-else class="break-all text-gray-500">{{ file.name }} · {{ file.state === 'pending' ? '待同步' : '仅原设备' }}</span>
              </li>
            </ul>
            <details v-if="turn.citations?.length" class="mt-2 text-xs text-gray-600 dark:text-gray-400">
              <summary class="cursor-pointer">参考资料 {{ turn.citations.length }}</summary>
              <ul class="mt-1 space-y-1">
                <li v-for="(citation, index) in turn.citations" :key="index" class="break-all">
                  <a v-if="safeCitation(citation.url)" :href="safeCitation(citation.url)" target="_blank" rel="noopener noreferrer" class="text-primary-600 hover:underline dark:text-primary-400">{{ citation.title }}</a>
                  <span v-else>{{ citation.title }}</span>
                </li>
              </ul>
            </details>
          </li>
        </ol>
      </section>

      <aside v-if="selected" aria-label="本轮调用明细" class="min-w-0 overflow-auto overscroll-contain py-3 md:border-l md:border-gray-200 md:pl-4 md:dark:border-dark-700" :class="{ 'hidden md:block': !showCalls }">
        <div class="flex flex-wrap items-center gap-2">
          <h5 class="break-all text-sm font-semibold">{{ selected.policy?.model || selected.messages.find(message => message.model)?.model || '本轮调用' }}</h5>
          <span class="rounded-md bg-gray-100 px-2 py-0.5 text-xs dark:bg-dark-700">{{ stateLabel(selected.status) }}</span>
        </div>
        <p class="mt-1 text-xs text-gray-500">{{ duration(selected.duration_ms) }} · 模型 {{ selected.model_operation_ids?.length ?? 0 }} · 工具 {{ selected.tools?.length ?? 0 }}</p>
        <p v-if="combinedCost !== undefined" class="mt-1 text-xs text-gray-500">已结算 {{ formatCostFixed(combinedCost, 6) }}</p>
        <ul v-if="operations.length || selected.tools?.length" class="mt-3 divide-y divide-gray-100 border-y border-gray-100 dark:divide-dark-700 dark:border-dark-700">
          <li v-for="operation in operations" :key="operation.kind + operation.operation_id" class="py-1.5 text-xs">
            <details>
              <summary class="cursor-pointer break-words"><strong>{{ operation.kind === 'model' ? '模型调用' : '搜索用量' }}</strong> · {{ stateLabel(operation.status) }}</summary>
              <div class="mt-2 space-y-1 break-all pl-4 text-gray-600 dark:text-gray-400">
                <p class="font-mono">{{ operation.request_id }}</p>
                <p v-if="operation.kind === 'model'">输入 {{ operation.input_tokens }} · 输出 {{ operation.output_tokens }} · 缓存读 {{ operation.cache_read_tokens }} · 缓存写 {{ operation.cache_write_tokens }}</p>
                <p>{{ operation.cost_usd === undefined ? '暂无结算记录' : formatCostFixed(operation.cost_usd, 6) }}<template v-if="operation.duration_ms !== undefined"> · {{ duration(operation.duration_ms) }}</template></p>
              </div>
            </details>
          </li>
          <li v-for="tool in selected.tools" :key="tool.id" class="py-1.5 text-xs">
            <details>
              <summary class="cursor-pointer break-words"><strong>{{ tool.title || tool.name }}</strong> · {{ stateLabel(tool.state) }}</summary>
              <div class="mt-2 space-y-1 break-words pl-4 text-gray-600 dark:text-gray-400">
                <p v-if="tool.preview">{{ tool.preview }}</p>
                <p v-if="tool.duration_ms !== undefined">{{ duration(tool.duration_ms) }}</p>
                <p v-for="(source, index) in tool.sources" :key="index"><a v-if="safeCitation(source.url)" :href="safeCitation(source.url)" target="_blank" rel="noopener noreferrer" class="break-all text-primary-600 hover:underline dark:text-primary-400">{{ source.title }}</a><span v-else>{{ source.title }}</span></p>
              </div>
            </details>
          </li>
        </ul>
        <p v-else class="mt-4 text-xs text-gray-500">暂无调用摘要</p>
      </aside>
    </div>
    <BaseDialog :show="!!preview" title="查看用户文件" width="extra-wide" @close="preview = undefined">
      <div v-if="preview" class="bs-chat h-[65dvh] overflow-hidden">
        <WorkbenchAdminResourcePreview :key="preview.version_id" :file="preview" @close="preview = undefined" />
      </div>
    </BaseDialog>
    <TotpStepUpDialog :controller="stepUp" />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { getWorkbenchConversation, type WorkbenchConversationEntry, type WorkbenchConversationUsage } from '@/api/admin/workbenchConversations'
import type { WorkbenchAdminResource } from '@/api/admin/workbench'
import TotpStepUpDialog from '@/components/admin/TotpStepUpDialog.vue'
import WorkbenchAdminResourcePreview from '@/components/admin/workbench/WorkbenchAdminResourcePreview.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import ChatMarkdown from '@/components/workbench/chat/ChatMarkdown.vue'
import { isStepUpCancelled, useStepUp } from '@/composables/useStepUp'
import { formatCostFixed } from '@/utils/format'
import { sanitizeUrl } from '@/utils/url'
import { chatError } from '@/utils/workbenchChatError'
import type { NativeConversationFile, NativeConversationTurn, NativeSyncedMessage } from '@/workbench-native/workspace/conversationRecord'
import '@/components/workbench/chat/chat.css'

const { entry } = defineProps<{ entry: WorkbenchConversationEntry }>()
const turns = ref<NativeConversationTurn[]>([])
const legacy = ref<NativeSyncedMessage[]>([])
const usage = ref<Record<string, WorkbenchConversationUsage[]>>({})
const selected = ref<NativeConversationTurn>()
const preview = ref<WorkbenchAdminResource>()
const scroll = ref<HTMLElement>()
const before = ref<number>()
const loading = ref(false)
const error = ref('')
const showCalls = ref(false)
const stepUp = useStepUp()
let pending: AbortController | undefined

const operations = computed(() => selected.value ? usage.value[selected.value.id] ?? [] : [])
const replaced = computed(() => new Set(turns.value.flatMap(turn => turn.replace_turn_id ? [turn.replace_turn_id] : [])))
const combinedCost = computed(() => {
  const costs = operations.value.flatMap(op => op.cost_usd !== undefined ? [op.cost_usd] : [])
  return costs.length ? costs.reduce((total, cost) => total + cost, 0) : undefined
})

function duration(ms?: number) { return ms === undefined ? '—' : `${(ms / 1000).toFixed(1)} 秒` }
function displayTime(value: string) { return new Date(value).toLocaleString() }
function safeCitation(url?: string) { return sanitizeUrl(url ?? '') || undefined }
const stateLabels: Record<string, string> = { completed: '已完成', succeeded: '已完成', done: '已完成', failed: '失败', partial: '部分完成', pending: '等待中', running: '运行中', stopped: '已停止', cancelled: '已取消', unknown: '结果待确认', expired: '已过期' }
function stateLabel(value: string) { return stateLabels[value] || value }
function select(turn: NativeConversationTurn) { selected.value = turn; showCalls.value = true }

function openFile(file: NativeConversationFile) {
  if (!file.resource_id || !file.cloud_version_id) return
  preview.value = { id: file.resource_id, version_id: file.cloud_version_id, name: file.name, mime: file.mime,
    bytes: file.bytes ?? 0, source: file.source ?? 'upload', created_at: entry.updated_at,
    user_id: entry.user_id, user_email: entry.user_email, user_name: entry.user_name }
}

async function load() {
  if (loading.value) return
  const controller = pending = new AbortController()
  const cursor = before.value
  const priorHeight = scroll.value?.scrollHeight ?? 0
  const priorTop = scroll.value?.scrollTop ?? 0
  loading.value = true
  error.value = ''
  try {
    const detail = await stepUp.run(() => getWorkbenchConversation(entry, cursor, controller.signal))
    if (controller.signal.aborted) return
    turns.value = [...detail.turns, ...turns.value]
    if (detail.legacy_snapshot) legacy.value = detail.legacy_snapshot.messages
    usage.value = { ...usage.value, ...detail.usage }
    before.value = detail.previous_before_revision
    selected.value ??= turns.value.at(-1)
    await nextTick()
    const element = scroll.value
    if (element && !controller.signal.aborted) element.scrollTop = cursor ? priorTop + element.scrollHeight - priorHeight : element.scrollHeight
  } catch (cause) {
    if (!controller.signal.aborted) error.value = isStepUpCancelled(cause) ? '验证已取消。' : chatError(cause)
  } finally {
    if (pending === controller) loading.value = false
  }
}

onMounted(() => { void load() })
onBeforeUnmount(() => pending?.abort())
</script>
