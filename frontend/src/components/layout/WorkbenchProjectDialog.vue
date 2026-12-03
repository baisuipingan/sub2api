<template>
  <BaseDialog :show="true" :title="project ? '项目设置' : '创建项目'" @close="close">
    <form :id="formId" class="space-y-5" @submit.prevent="submit">
      <label class="block">
        <span class="mb-1.5 block text-sm font-medium">项目名称</span>
        <input v-model="name" type="text" class="input" placeholder="输入项目名称" maxlength="160" required :disabled="busy" />
      </label>
      <p v-if="!project" class="text-sm text-gray-500">项目建立在此浏览器中。创建后可从「项目文件」导入资料，供项目内的对话使用。</p>
      <p v-if="error" class="text-sm text-red-600" role="alert">{{ error }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="close">取消</button>
      <button type="submit" :form="formId" class="btn btn-primary" :disabled="busy || !name.trim()">
        {{ project ? '保存项目' : '创建项目' }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, useId } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { openNativeWorkspace, type NativeWorkspaceProject } from '@/workbench-native/workspace'
import { assertWorkbenchAccountToken } from '@/workbench-native/workspace/cloud'

const props = defineProps<{ userId: number; project?: NativeWorkspaceProject }>()
const emit = defineEmits<{ close: []; saved: [project: NativeWorkspaceProject] }>()
const formId = useId()
const name = ref(props.project?.name ?? '')
const busy = ref(false)
const error = ref('')

function close() {
  if (!busy.value) emit('close')
}

async function submit() {
  if (busy.value || !name.value.trim()) return
  const userId = props.userId
  const existing = props.project
  busy.value = true
  error.value = ''
  let workspace: Awaited<ReturnType<typeof openNativeWorkspace>> | undefined
  try {
    assertWorkbenchAccountToken(userId)
    workspace = await openNativeWorkspace(userId)
    assertWorkbenchAccountToken(userId)
    const project = existing ? await workspace.updateProject(existing.id, { name: name.value }) : await workspace.createProject(name.value)
    if (props.userId === userId) emit('saved', project)
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法保存项目。'
  } finally {
    workspace?.close()
    busy.value = false
  }
}
</script>
