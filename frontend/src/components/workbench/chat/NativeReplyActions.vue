<template>
  <div class="bs-chat-message-actions native-reply-actions" role="group" aria-label="回答操作">
    <button v-if="text" type="button" class="bs-chat-icon" :aria-label="copyLabel" :title="copyLabel" @click="copyToClipboard(text)">
      <Icon :name="copied ? 'check' : 'copy'" size="sm" aria-hidden="true" />
    </button>
    <WorkbenchActionMenu v-if="menuItems.length" label="更多回答操作" :items="menuItems" align="start" trigger-class="bs-chat-icon" @select="selectAction" />
    <button v-if="sources.length" ref="referencesToggle" type="button" class="bs-chat-reference-entry" :aria-expanded="referencesOpen" :aria-controls="referencesOpen ? referencesId : undefined" @click="toggleReferences">
      <Icon name="globe" size="sm" /><span>参考资料 {{ sources.length }}</span><Icon :name="referencesOpen ? 'chevronDown' : 'chevronRight'" size="xs" />
    </button>
    <time v-if="date" :datetime="date.toISOString()" :title="date.toLocaleString()">{{ formattedTime }}</time>
  </div>
  <div v-if="referencesOpen && sources.length" :id="referencesId" class="native-reply-references" @keydown.esc.stop="closeReferences">
    <ChatReferencesPanel :citations="sources" :active-id="activeCitationId" @close="closeReferences" />
  </div>
  <ChatExportDialog v-if="exportOpen" :show="exportOpen" :messages="exportMessages" :title="title || '助手回答'" @close="exportOpen = false" />
</template>

<script setup lang="ts">
import { computed, nextTick, ref, useId } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import type { ChatCitation, ChatMessage } from '@/types/workbenchChat'
import ChatExportDialog from './ChatExportDialog.vue'
import ChatReferencesPanel from './ChatReferencesPanel.vue'
import WorkbenchActionMenu from './WorkbenchActionMenu.vue'

const props = defineProps<{
  text: string
  timestamp?: number
  title?: string
  citations?: ChatCitation[]
  canBranch?: boolean
  branchDisabled?: boolean
}>()
const emit = defineEmits<{ branch: [] }>()
const { copyToClipboard, copied } = useClipboard()
const copyLabel = computed(() => copied.value ? '已复制' : '复制回答')
const referencesId = useId()
const referencesToggle = ref<HTMLElement>()
const referencesOpen = ref(false)
const activeCitationId = ref<string>()
const exportOpen = ref(false)
const menuItems = computed(() => [
  ...(props.canBranch ? [{ id: 'branch', label: '从此轮创建分支', icon: 'gitBranch' as const, disabled: props.branchDisabled }] : []),
  ...(props.text ? [{ id: 'export', label: '导出回答', icon: 'download' as const }] : []),
])
const date = computed(() => {
  const value = new Date(props.timestamp || 0)
  return props.timestamp && Number.isFinite(value.getTime()) ? value : undefined
})
const formattedTime = computed(() => date.value?.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false }))
const sources = computed(() => props.citations?.filter(citation => {
  try {
    const url = new URL(citation.url || '')
    return ['https:', 'http:'].includes(url.protocol) && !url.username && !url.password
  } catch { return false }
}) ?? [])
const exportMessages = computed<ChatMessage[]>(() => [{
  id: referencesId, conversation_id: '', run_id: '', sequence: 1, role: 'assistant',
  content: props.text, created_at: date.value?.toISOString() ?? '',
}])

function showReference(id: string) {
  if (!sources.value.some(source => source.id === id)) return
  activeCitationId.value = id
  referencesOpen.value = true
}

function selectAction(id: string) {
  if (id === 'branch' && props.canBranch && !props.branchDisabled) emit('branch')
  if (id === 'export' && props.text) exportOpen.value = true
}

function toggleReferences() {
  if (referencesOpen.value) {
    void closeReferences()
    return
  }
  activeCitationId.value = undefined
  referencesOpen.value = true
}

defineExpose({ showReference })

async function closeReferences() {
  referencesOpen.value = false
  await nextTick()
  referencesToggle.value?.focus()
}
</script>

<style scoped>
.native-reply-actions {
  margin-top: 6px;
  gap: 2px;
}
.native-reply-actions time {
  margin-inline-start: 6px;
  font-size: 11.5px;
  font-variant-numeric: tabular-nums;
  opacity: 0.78;
}
.native-reply-references { margin-block: 8px 14px; }
.native-reply-references :deep(.bs-chat-references) { min-width: 0; max-height: min(320px, 48dvh); height: auto; border-radius: 12px; }
.native-reply-references :deep(.bs-chat-reference) { padding-block: 10px; }
.native-reply-references :deep(.bs-chat-reference:last-child) { border-bottom: 0; }
.native-reply-references :deep(.bs-chat-references-list) { padding-bottom: 4px; }
.native-reply-references :deep(a) { overflow-wrap: anywhere; }
</style>
