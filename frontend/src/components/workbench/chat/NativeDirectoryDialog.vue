<template>
  <BaseDialog :show="show" title="本机目录" width="reading" @close="$emit('close')">
    <div class="space-y-3 text-sm">
      <p v-if="!sessionId">打开一条对话后可选择目录。</p>
      <p v-else-if="!supported">此浏览器无法直接访问本机目录。可以把文件附加到对话，修改后下载。</p>
      <template v-else>
        <p v-if="grant" class="break-all"><strong>{{ grant.name }}</strong> · {{ grant.mode === 'readwrite' ? '可读写' : '只读' }}</p>
        <p>授权仅用于当前标签页中的这条对话。助手可列出文件和读取文本，读取的片段会发给当前模型。可读写模式下，每次写回都需确认补丁。</p>
        <div class="flex flex-wrap gap-2">
          <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || choosing" @click="choose('read')">选择目录并只读</button>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || choosing" @click="choose('readwrite')">选择目录并允许写回</button>
          <button v-if="grant" type="button" class="btn btn-secondary btn-sm" @click="disconnect">撤销授权</button>
        </div>
        <p v-if="busy">可在本轮结束后选择目录。</p>
      </template>
      <p v-if="error" role="alert" class="text-red-600 dark:text-red-400">{{ error }}</p>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { onUnmounted, ref, shallowRef, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { assertWorkbenchAccountToken } from '@/workbench-native/workspace/cloud'
import { chooseNativeDirectory, currentNativeDirectory, disconnectNativeDirectory, nativeDirectoryAvailable } from '@/workbench-native/workspace/directory'
import type { NativeDirectoryGrant } from '@/workbench-native/workspace/directoryProtocol'

const props = defineProps<{ show: boolean; userId: number; sessionId: string; busy: boolean }>()
defineEmits<{ (event: 'close'): void }>()
const supported = nativeDirectoryAvailable()
const grant = shallowRef<NativeDirectoryGrant>()
const choosing = ref(false)
const error = ref('')
let scope = new AbortController()

watch(() => [props.show, props.userId, props.sessionId], () => {
  scope.abort()
  scope = new AbortController()
  grant.value = currentNativeDirectory(props.userId, props.sessionId)
  choosing.value = false
  error.value = ''
}, { immediate: true })
onUnmounted(() => scope.abort())

async function choose(mode: NativeDirectoryGrant['mode']) {
  const { userId, sessionId } = props
  const signal = scope.signal
  choosing.value = true
  error.value = ''
  try {
    grant.value = await chooseNativeDirectory(userId, sessionId, mode, () => assertWorkbenchAccountToken(userId), signal)
  } catch (cause) {
    if (!signal.aborted && !(cause instanceof DOMException && cause.name === 'AbortError')) {
      error.value = cause instanceof Error ? cause.message : '无法授权此目录。'
    }
  } finally {
    if (!signal.aborted) choosing.value = false
  }
}

function disconnect() {
  scope.abort()
  scope = new AbortController()
  disconnectNativeDirectory(props.userId, props.sessionId)
  choosing.value = false
  grant.value = undefined
}
</script>
