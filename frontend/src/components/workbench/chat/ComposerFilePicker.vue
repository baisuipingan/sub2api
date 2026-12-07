<template>
  <BaseDialog :show="show" title="从我的文件选取" width="reading" :z-index="190" @close="emit('close')">
    <div class="bs-chat bs-composer-file-picker">
      <AccountFileFilters v-model:query="query" v-model:source="source" v-model:kind="kind" />
      <div class="bs-composer-file-columns"><span>文件名称</span><span>上传或生成时间</span></div>
      <div class="bs-composer-file-list" :aria-busy="loading">
        <p v-if="!files.length && loading" class="bs-composer-picker-status" role="status"><Icon name="refresh" size="sm" class="bs-chat-spin" />正在加载文件…</p>
        <p v-else-if="!visibleFiles.length && !error" class="bs-composer-picker-status">{{ query || source || kind ? '没有找到匹配的文件' : '还没有可以选取的文件' }}</p>
        <label v-for="file in visibleFiles" :key="file.version_id" class="bs-composer-file-row" :class="{ selected: selected.has(file.version_id) || attachedIds.has(file.version_id), unavailable: !canSelect(file) }">
          <input type="checkbox" :checked="selected.has(file.version_id) || attachedIds.has(file.version_id)" :disabled="!canSelect(file) || loading" :aria-label="`选择${file.name}`" @change="toggle(file)" />
          <span class="bs-composer-file-icon"><Icon name="document" size="md" /></span>
          <span class="bs-composer-resource-body"><span class="bs-composer-resource-name" :title="file.name">{{ file.name }}</span><span class="bs-composer-resource-meta">{{ attachedIds.has(file.version_id) ? '已添加到对话' : props.attachmentAvailability?.(file) || (file.source === 'generated' ? '生成的文件' : '上传的文件') }} · {{ size(file.bytes) }}</span></span>
          <time>{{ date(file.created_at) }}</time>
        </label>
        <button v-if="cursor" type="button" class="bs-composer-picker-more" :disabled="loading" @click="loadMore">{{ loading ? '正在加载…' : '加载更多' }}</button>
      </div>
      <p v-if="error" class="bs-chat-small-error" role="alert">{{ error }}<button type="button" class="bs-chat-text-button" :disabled="loading" @click="retry">重试</button></p>
    </div>
    <template #footer><div class="bs-composer-picker-footer"><span>{{ selected.size + attachedIds.size }} / {{ maxFiles }} 个文件</span><button type="button" class="btn btn-secondary" @click="emit('close')">取消</button><button type="button" class="btn btn-primary" :disabled="!selected.size || loading" @click="confirm">添加到对话</button></div></template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, toRef, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import AccountFileFilters from './AccountFileFilters.vue'
import { useWorkbenchAccountFiles } from '@/composables/useWorkbenchAccountFiles'
import type { AccountFile } from '@/api/workbenchChat'
import { acceptsChatAttachment, type ChatResource } from '@/types/workbenchChat'
const props = withDefaults(defineProps<{ show: boolean; attachments: ChatResource[]; maxFiles?: number; attachmentExtensions?: string[]; attachmentAvailability?: (file: ChatResource) => string }>(), { maxFiles: 10 })
const emit = defineEmits<{ close: []; select: [files: AccountFile[]] }>()
const { files, query, source, kind, loading, error, cursor, loadMore, retry } = useWorkbenchAccountFiles(toRef(props, 'show'))
const selected = ref(new Map<string, AccountFile>())
const attachedIds = computed(() => new Set(props.attachments.map(file => file.version_id)))
const visibleFiles = computed(() => props.attachmentAvailability ? files.value : files.value.filter(file => acceptsChatAttachment(file, props.attachmentExtensions)))
function canSelect(file: AccountFile) {
  return !props.attachmentAvailability?.(file) && !attachedIds.value.has(file.version_id) &&
    (selected.value.has(file.version_id) || selected.value.size + attachedIds.value.size < props.maxFiles)
}
function toggle(file: AccountFile) {
  if (!canSelect(file)) return
  const next = new Map(selected.value)
  if (next.has(file.version_id)) next.delete(file.version_id)
  else next.set(file.version_id, file)
  selected.value = next
}

function size(bytes: number) { return bytes >= 1024 * 1024 ? `${(bytes / 1024 / 1024).toFixed(1)} MB` : `${Math.max(1, Math.ceil(bytes / 1024))} KB` }
function date(value?: string) { if (!value) return ''; const parsed = new Date(value); return Number.isNaN(parsed.valueOf()) ? '' : parsed.toLocaleDateString('zh-CN', { month: 'numeric', day: 'numeric' }) }
function confirm() {
  if (!props.show || loading.value || !selected.value.size) return
  emit('select', [...selected.value.values()])
  emit('close')
}
watch(() => props.show, show => {
  if (show) return
  query.value = ''
  source.value = ''
  kind.value = ''
  selected.value = new Map()
})
</script>
