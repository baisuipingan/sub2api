<template>
  <BaseDialog :show="true" :title="project ? t('workbench.project.settingsTitle') : t('workbench.project.createTitle')" @close="close">
    <form :id="formId" class="space-y-5" @submit.prevent="submit">
      <label class="block">
        <span class="mb-1.5 block text-sm font-medium">{{ t('workbench.project.nameLabel') }}</span>
        <input
          v-model="name"
          type="text"
          class="input"
          :placeholder="t('workbench.project.namePlaceholder')"
          maxlength="160"
          required
          :disabled="busy"
        />
      </label>
      <p v-if="!project" class="text-sm text-gray-500 dark:text-gray-400">
        {{ t('workbench.project.syncHint') }}
      </p>
      <p v-if="error" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ error }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="close">{{ t('common.cancel') }}</button>
      <button type="submit" :form="formId" class="btn btn-primary" :disabled="busy || !name.trim()">
        {{ project ? t('workbench.project.saveButton') : t('workbench.project.createButton') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useWorkbenchStore } from '@/stores/workbench'
import { generateUUID } from '@/utils/uuid'
import type { NativeWorkspaceProject } from '@/workbench-native/workspace'

const { t } = useI18n()
const props = defineProps<{ userId: number; project?: NativeWorkspaceProject }>()
const emit = defineEmits<{ close: []; saved: [project: NativeWorkspaceProject] }>()
const workbenchStore = useWorkbenchStore()
const formId = useId()
const projectId = generateUUID()
const name = ref(props.project?.name ?? '')
const busy = ref(false)
const error = ref('')

function close() {
  if (!busy.value) emit('close')
}

async function submit() {
  if (busy.value || !name.value.trim()) return
  const userId = props.userId
  busy.value = true
  error.value = ''
  try {
    const saved = await workbenchStore.saveProject({
      userId,
      name: name.value,
      project: props.project,
      projectId,
    })
    if (props.userId === userId) emit('saved', saved)
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : t('workbench.project.saveFailed')
  } finally {
    busy.value = false
  }
}
</script>
