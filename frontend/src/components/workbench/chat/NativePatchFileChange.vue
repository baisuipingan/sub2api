<template>
  <div class="native-patch-file">
    <div class="native-patch-file-header">
      <span class="native-patch-file-kind">{{ statusLabels[change.status] }}</span>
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
.native-patch-file { min-width: 0; border: 1px solid var(--bc-border); border-radius: 6px; }
.native-patch-file-header { display: flex; align-items: center; gap: 7px; min-width: 0; padding: 3px 8px; }
.native-patch-file-kind { flex: none; color: var(--bc-muted); font-size: 12px; }
.native-patch-file-name { flex: 1; min-width: 0; overflow: hidden; color: var(--bc-ink); text-overflow: ellipsis; white-space: nowrap; }
.native-patch-file-action { flex: none; min-height: 28px; color: var(--bc-blue); font-size: 12px; }
.native-patch-file-action:hover { text-decoration: underline; }
.native-patch-file-action:focus-visible { outline: 2px solid var(--bc-blue); outline-offset: 2px; }
.native-patch-file p { margin: 0; padding: 5px 8px 8px; }
</style>
