<template>
  <div class="bs-chat-composer-shell bs-native-composer" :class="{ 'is-steering': busy && !waiting }" @dragenter.prevent="dragEnter" @dragover.prevent="dragOver" @dragleave.prevent="dragLeave" @drop.prevent="dropFiles">
    <div v-if="dragging && uploadsEnabled && !busy" class="bs-composer-drop" aria-hidden="true"><Icon name="upload" size="xl" /><span>将文件拖到这里</span></div>
    <div ref="commandAnchor" class="bs-chat-composer" :class="{ elevated, 'has-resources': attachments.length || editTarget || uploading }">
      <ComposerAttachmentBar :attachments="attachments" :edit-target="editTarget" :uploading="uploading" :preparing-attachments="preparingAttachments" :disabled="busy || preparingAttachments" @remove="emit('removeAttachment', $event)" @clear-edit="emit('clearEdit')" />
      <div class="bs-composer-writing">
        <ComposerEditor ref="editor" :model-value="modelValue" :disabled="disabled" :placeholder="placeholder"
          :track-selection="commandsEnabled" :command-menu-id="commandChoices.length ? commandMenuId : undefined"
          :command-option-id="commandChoices.length ? `${commandMenuId}-${activeCommand}` : undefined"
          @update:model-value="emit('update:modelValue', $event)" @submit="send" @paste-files="pasteFiles"
          @selection="commandCaret = $event" @command-keydown="onCommandKeydown" />
      </div>
      <div class="bs-chat-composer-toolbar">
        <div class="bs-chat-composer-leading">
          <ComposerResourceMenu v-if="uploadsEnabled || resourcesEnabled || workspaceFilesEnabled" :disabled="disabled || busy || waiting" :uploading="uploading" :uploads-enabled="uploadsEnabled" :resources-enabled="resourcesEnabled || workspaceFilesEnabled" @upload="fileInput?.click()" @resources="openResources" @focus-editor="editor?.focus()" />
          <slot name="mode" />
          <ComposerToolTag
            v-if="webSearch || searchEnabled || searchUnavailableReason"
            label="联网搜索"
            icon="globe"
            :active="webSearch"
            :disabled="busy || waiting || disabled"
            :unavailable="!webSearch && !searchEnabled"
            :hint="!webSearch && !searchEnabled ? searchUnavailableReason : undefined"
            :description-id="searchPriceLabel ? searchPriceId : !webSearch && searchUnavailableReason ? searchReasonId : undefined"
            @toggle="toggleSearch"
          />
          <span v-if="searchPriceLabel" :id="searchPriceId" class="bs-composer-search-price">{{ searchPriceLabel }}</span>
        </div>
        <div class="bs-chat-composer-trailing">
          <Select class="bs-chat-model-select" :model-value="model" :options="modelOptions" :disabled="busy || !modelOptions.length" placeholder="暂无可用模型" searchable chevron-follows-placement aria-label="选择模型" @update:model-value="emit('update:model', String($event))" />
          <Select v-if="effortOptions.length" class="bs-chat-effort-select" :model-value="effort" :options="effortOptions" :disabled="busy" compact chevron-follows-placement aria-label="推理强度" @update:model-value="emit('update:effort', String($event))">
            <template #selected>{{ labels[effort] || effort || '模型默认' }}</template>
          </Select>
          <button type="button" class="bs-chat-submit" :title="submitTitle" :aria-label="submitLabel" :disabled="!showStop && !canSend" @click="pressAction">
            <span v-if="showStop" class="bs-chat-stop-square" aria-hidden="true"></span>
            <Icon v-else name="arrowUp" size="md" />
          </button>
        </div>
      </div>
    </div>
    <ComposerCommandMenu v-if="commandAnchor && commandChoices.length" :id="commandMenuId" :anchor="commandAnchor"
      :commands="commandChoices" :active-index="activeCommand" @highlight="activeCommand = $event" @select="selectCommand" />
    <p v-if="error" class="bs-chat-small-error" role="alert">{{ error }}</p>
    <p v-if="!webSearch && searchUnavailableReason" :id="searchReasonId" :class="showSearchReason ? 'bs-composer-tool-reason' : 'sr-only'">{{ searchUnavailableReason }}</p>
    <input ref="fileInput" type="file" multiple hidden :accept="accept" @change="pickFiles" />
    <ComposerFilePicker v-if="resourcesEnabled" :show="pickerOpen" :attachments="attachments" :max-files="maxFiles" :attachment-extensions="attachmentExtensions" :attachment-availability="attachmentAvailability" @select="selectResources" @close="closePicker" />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import ComposerEditor from './ComposerEditor.vue'
import ComposerAttachmentBar from './ComposerAttachmentBar.vue'
import ComposerResourceMenu from './ComposerResourceMenu.vue'
import ComposerFilePicker from './ComposerFilePicker.vue'
import ComposerToolTag from './ComposerToolTag.vue'
import ComposerCommandMenu from './ComposerCommandMenu.vue'
import { applyComposerCommand, filterComposerCommands, findComposerCommandToken, type ComposerCommand } from './composerCommands'
import type { ChatModel, ChatResource } from '@/types/workbenchChat'
import type { AccountFile } from '@/api/workbenchChat'
import { formatScaled } from '@/utils/pricing'
import './composer.css'

const props = withDefaults(defineProps<{ modelValue: string; model: string; models: ChatModel[]; effort: string; webSearch: boolean; attachments: ChatResource[]; editTarget?: { version_id: string; name: string } | null; disabled?: boolean; busy?: boolean; waiting?: boolean; steeringPending?: boolean; steeringDisabled?: boolean; elevated?: boolean; uploading?: boolean; preparingAttachments?: boolean; error?: string; searchEnabled?: boolean; searchUnavailableReason?: string; searchPricePer1000Usd?: number; uploadsEnabled?: boolean; resourcesEnabled?: boolean; workspaceFilesEnabled?: boolean; maxFiles?: number; attachmentExtensions?: string[]; attachmentAvailability?: (file: ChatResource) => string; commands?: ComposerCommand[]; placeholderOverride?: string }>(), { maxFiles: 10 })
const emit = defineEmits<{ 'update:modelValue': [value: string]; 'update:model': [value: string]; 'update:effort': [value: string]; 'update:webSearch': [value: boolean]; send: []; steer: []; stop: []; files: [files: File[]]; selectResources: [files: AccountFile[]]; removeAttachment: [id: string]; clearEdit: []; openWorkspaceFiles: []; command: [id: string] }>()
const editor = ref<InstanceType<typeof ComposerEditor> | null>(null), fileInput = ref<HTMLInputElement | null>(null)
const dragging = ref(false), pickerOpen = ref(false)
const searchReasonId = `bs-composer-search-${useId()}`
const searchPriceId = `bs-composer-search-price-${useId()}`
const searchPriceLabel = computed(() => {
  const price = props.searchPricePer1000Usd ?? 0
  return props.webSearch && props.searchEnabled && Number.isFinite(price) && price > 0
    ? `${formatScaled(price, 1)} / 千次搜索`
    : ''
})
const showSearchReason = ref(false)
let dragDepth = 0
const accept = computed(() => props.attachmentExtensions?.join(',') ?? '.pdf,.docx,.xlsx,.pptx,.csv,.json,.txt,.md,.png,.jpg,.jpeg,.webp')
const placeholder = computed(() => {
  if (props.waiting) return '请先回答上方的问题'
  if (props.busy) return '引导，但不打断'
  if (props.placeholderOverride) return props.placeholderOverride
  if (props.uploadsEnabled || props.resourcesEnabled || props.workspaceFilesEnabled) return '发送消息或添加附件'
  return '发送消息'
})
const modelOptions = computed(() => props.models.map(model => ({
  value: model.id,
  label: model.display_name?.trim() || model.id,
})))
const labels: Record<string, string> = { minimal: '极低', low: '低', medium: '中', high: '高', xhigh: '极高', max: '最高', none: '关闭', auto: '默认' }
const effortOptions = computed(() => {
  const model = props.models.find(item => item.id === props.model)
  const levels = model?.reasoning_efforts ?? []
  if (!levels.length) return []
  const recommended = model?.default_reasoning_effort
  const options = levels.map(value => ({
    value,
    label: (labels[value] || value) + (value === recommended ? '（推荐）' : ''),
  }))
  return recommended && levels.includes(recommended) ? options : [{ value: '', label: '模型默认' }, ...options]
})
const hasDraft = computed(() => Boolean(props.modelValue.trim()))
const showStop = computed(() => props.busy && !props.waiting && !hasDraft.value)
const submitLabel = computed(() => showStop.value ? '停止生成' : props.busy && !props.waiting ? '发送引导' : '发送消息')
const submitTitle = computed(() => {
  if (submitLabel.value === '发送引导' && props.steeringPending) return '正在发送引导'
  return submitLabel.value
})
const canSend = computed(() => {
  if (props.disabled || props.waiting || !hasDraft.value) return false
  if (props.busy) return !props.steeringDisabled && !props.steeringPending
  return !props.uploading && !(props.webSearch && !props.searchEnabled) && modelOptions.value.some(option => option.value === props.model)
})
function send() {
  if (!canSend.value) return
  if (props.busy) {
    emit('steer')
    void nextTick(() => editor.value?.focus())
  } else {
    emit('send')
  }
}

function pressAction() {
  if (showStop.value) emit('stop')
  else send()
}
function toggleSearch() {
  if (props.disabled || props.busy || props.waiting) return
  if (!props.webSearch && !props.searchEnabled) {
    showSearchReason.value = !showSearchReason.value
    return
  }
  showSearchReason.value = false
  emit('update:webSearch', !props.webSearch)
  void nextTick(() => editor.value?.focus())
}
function pickFiles(event: Event) { const input = event.target as HTMLInputElement; if (props.uploadsEnabled && !props.disabled && !props.busy && !props.uploading && input.files?.length) emit('files', Array.from(input.files)); input.value = '' }
function dragEnter(event: DragEvent) { if (!event.dataTransfer?.types.includes('Files') || !props.uploadsEnabled || props.disabled || props.busy) return; dragDepth++; dragging.value = true }
function dragOver(event: DragEvent) { if (event.dataTransfer) event.dataTransfer.dropEffect = props.uploadsEnabled && !props.disabled && !props.busy && !props.uploading ? 'copy' : 'none' }
function dragLeave() { dragDepth = Math.max(0, dragDepth - 1); if (!dragDepth) dragging.value = false }
function dropFiles(event: DragEvent) { dragDepth = 0; dragging.value = false; if (props.uploadsEnabled && !props.disabled && !props.busy && !props.uploading && event.dataTransfer?.files.length) emit('files', Array.from(event.dataTransfer.files)) }
function pasteFiles(event: ClipboardEvent) { const files = Array.from(event.clipboardData?.files || []); if (files.length && props.uploadsEnabled && !props.disabled && !props.busy && !props.uploading) { event.preventDefault(); emit('files', files) } }
function openResources() {
  if (props.workspaceFilesEnabled) emit('openWorkspaceFiles')
  else pickerOpen.value = true
}
function selectResources(files: AccountFile[]) { if (props.resourcesEnabled && !props.disabled && !props.busy && !props.uploading) emit('selectResources', files) }
function closePicker() { pickerOpen.value = false; editor.value?.focus() }

const commandAnchor = ref<HTMLElement | null>(null)
const commandMenuId = `bs-composer-commands-${useId()}`
const commandCaret = ref<number | null>(null)
const activeCommand = ref(0)
const dismissedCommand = ref('')
const commandsEnabled = computed(() => !props.busy && !props.waiting && !props.disabled && Boolean(props.commands?.length))
const commandToken = computed(() => commandsEnabled.value && commandCaret.value !== null
  ? findComposerCommandToken(props.modelValue, commandCaret.value)
  : null)
const commandKey = computed(() => {
  const token = commandToken.value
  return token ? `${token.start}:${token.end}:${token.query}` : ''
})
const commandChoices = computed(() => {
  const token = commandToken.value
  return token && commandKey.value !== dismissedCommand.value ? filterComposerCommands(props.commands ?? [], token.query) : []
})

function selectCommand(command: ComposerCommand) {
  const token = commandToken.value
  if (!token) return
  const edit = applyComposerCommand(props.modelValue, token, command.insertText)
  commandCaret.value = null
  emit('update:modelValue', edit.value)
  void nextTick(() => {
    editor.value?.focusAt(edit.caret)
    emit('command', command.id)
  })
}

function onCommandKeydown(event: KeyboardEvent) {
  const choices = commandChoices.value
  if (!choices.length || event.shiftKey || event.metaKey || event.ctrlKey || event.altKey) return
  if (event.key === 'Escape') dismissedCommand.value = commandKey.value
  else if (event.key === 'ArrowDown') activeCommand.value = (activeCommand.value + 1) % choices.length
  else if (event.key === 'ArrowUp') activeCommand.value = (activeCommand.value + choices.length - 1) % choices.length
  else if (event.key === 'Enter') selectCommand(choices[activeCommand.value]!)
  else return
  event.preventDefault()
  event.stopPropagation()
}

watch(commandKey, () => { dismissedCommand.value = '' })
watch(commandChoices, () => { activeCommand.value = 0 })
watch(() => [props.disabled, props.busy, props.resourcesEnabled], () => { if (props.disabled || props.busy || !props.resourcesEnabled) pickerOpen.value = false })
defineExpose({ focus: () => editor.value?.focus() })
</script>
