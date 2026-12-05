<template>
  <div class="native-patch-file">
    <div class="native-patch-file-header">
      <span class="native-patch-file-kind" :class="`is-${change.status}`">{{ statusLabels[change.status] }}</span>
      <bdi class="native-patch-file-name">{{ name }}</bdi>
      <button type="button" class="native-patch-file-action" :aria-label="`${open ? '收起' : '查看'} ${name} 的差异`"
        :aria-controls="panelId" :aria-expanded="open" @click="toggle">
        {{ open ? '收起差异' : '查看差异' }}
      </button>
    </div>
    <div v-show="open" :id="panelId">
      <NativeFileDiff v-if="diff" :diff="diff" />
      <p v-else-if="error" role="status">{{ error }}</p>
      <p v-else-if="loading" role="status">正在读取本机文件版本…</p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, useId, watch } from 'vue'
import type { NativePatchFileChange } from '@/workbench-native/presentation'
import NativeFileDiff from './NativeFileDiff.vue'
import type { FileDiffResult } from './fileDiff'

const props = defineProps<{
  change: NativePatchFileChange
  availableFileIds: ReadonlySet<string>
  loadDiff: (change: NativePatchFileChange, signal: AbortSignal) => Promise<FileDiffResult>
}>()

const statusLabels = { added: '新增', updated: '修改', moved: '重命名', deleted: '删除' }
const name = computed(() => props.change.previousName ? `${props.change.previousName} → ${props.change.name}` : props.change.name)
const panelId = useId()
const open = ref(false)
const loading = ref(false)
const diff = shallowRef<FileDiffResult>()
const error = ref('')
let request: AbortController | undefined

const versionsAvailable = computed(() => [props.change.beforeId, props.change.afterId]
  .every(id => id === undefined || props.availableFileIds.has(id)))
const unavailable = '所需文件版本已不在当前会话的本机工作区，无法显示差异。'

function clearPreview() {
  request?.abort()
  request = undefined
  loading.value = false
  diff.value = undefined
  error.value = ''
}

watch(versionsAvailable, available => {
  if (available || !open.value) return
  clearPreview()
  error.value = unavailable
})
onBeforeUnmount(clearPreview)

async function toggle() {
  open.value = !open.value
  clearPreview()
  if (!open.value) return
  if (!versionsAvailable.value) {
    error.value = unavailable
    return
  }
  request = new AbortController()
  const { signal } = request
  loading.value = true
  try {
    const result = await props.loadDiff(props.change, signal)
    if (!signal.aborted) diff.value = result
  } catch (cause) {
    if (!signal.aborted) error.value = cause instanceof Error ? cause.message : '无法读取文件差异。'
  } finally {
    if (!signal.aborted) loading.value = false
  }
}
</script>

<style scoped>
.native-patch-file {
  min-width: 0;
  border: 1px solid var(--bc-border);
  border-radius: 10px;
  background: var(--bc-page);
  overflow: hidden;
}
.native-patch-file-header {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  padding: 6px 10px;
}
.native-patch-file-kind {
  flex: none;
  padding: 1px 7px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  background: var(--bc-fill-2);
  color: var(--bc-muted);
}
.native-patch-file-kind.is-added { background: rgba(16, 185, 129, 0.14); color: var(--bc-patch-added-fg, #059669); }
.native-patch-file-kind.is-updated { background: rgba(52, 120, 246, 0.14); color: var(--bc-patch-updated-fg, #2563eb); }
.native-patch-file-kind.is-moved { background: rgba(139, 92, 246, 0.14); color: var(--bc-patch-moved-fg, #7c3aed); }
.native-patch-file-kind.is-deleted { background: rgba(239, 68, 68, 0.14); color: var(--bc-patch-deleted-fg, #dc2626); }
.native-patch-file-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  color: var(--bc-ink);
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.native-patch-file-action {
  flex: none;
  min-height: 24px;
  padding: 0 9px;
  border-radius: 999px;
  background: var(--bc-fill);
  border: 1px solid var(--bc-border);
  color: var(--bc-ink);
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 140ms ease, border-color 140ms ease;
}
.native-patch-file-action:hover {
  background: var(--bc-fill-2);
  border-color: rgba(52, 120, 246, 0.35);
}
.native-patch-file-action:focus-visible { outline: 2px solid var(--bc-blue); outline-offset: 2px; }
.native-patch-file p { margin: 0; padding: 6px 10px 10px; font-size: 12px; color: var(--bc-muted); }
</style>
