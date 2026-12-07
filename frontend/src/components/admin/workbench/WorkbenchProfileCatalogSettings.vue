<template>
  <details class="rounded-2xl border border-gray-200/85 bg-[#fafbfe] dark:border-white/[0.07] dark:bg-[#191a28]">
    <summary class="flex cursor-pointer select-none flex-wrap items-center justify-between gap-2 px-4 py-3 text-sm font-medium text-gray-900 dark:text-white">
      <span>{{ t(prefix + 'title') }}</span>
      <span class="inline-flex items-center rounded-full bg-gray-200/70 px-2.5 py-0.5 font-mono text-xs font-medium text-gray-600 dark:bg-white/[0.07] dark:text-dark-300">
        {{ catalog.revision }} · {{ n(catalog.profile_count) }}
      </span>
    </summary>
    <div class="space-y-3 border-t border-gray-200/70 p-4 dark:border-white/[0.06]">
      <p class="text-sm text-gray-600 dark:text-dark-300">
        {{ t(prefix + (catalog.source === 'imported' ? 'imported' : 'builtin'), { revision: catalog.revision, count: n(catalog.profile_count) }) }}
      </p>
      <p v-if="catalog.invalid_import" role="status" class="rounded-lg bg-amber-50 px-3 py-2 text-xs leading-5 text-amber-800 dark:bg-amber-500/10 dark:text-amber-300">{{ t(prefix + 'invalidStored') }}</p>
      <p id="workbench-catalog-import-hint" class="text-xs leading-5 text-gray-500 dark:text-dark-400">{{ t(prefix + 'hint') }}</p>
      <div class="flex flex-wrap items-center gap-2 pt-1">
        <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || disabled" @click="download">{{ t(prefix + 'download') }}</button>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || disabled" aria-describedby="workbench-catalog-import-hint" @click="fileInput?.click()">{{ t(prefix + 'chooseFile') }}</button>
        <input ref="fileInput" hidden type="file" accept=".json,application/json" @change="selectFile" />
        <button v-if="catalog.source === 'imported' || catalog.invalid_import" type="button" class="btn btn-ghost btn-sm" :disabled="busy || disabled" @click="confirmReset = true">{{ t(prefix + 'reset') }}</button>
      </div>
      <div v-if="selectedFile" class="flex flex-wrap items-center gap-2 rounded-xl bg-white p-3 ring-1 ring-gray-200/80 dark:bg-[#131420] dark:ring-white/[0.08]">
        <span class="max-w-full break-all font-mono text-xs text-gray-700 dark:text-dark-200">{{ selectedFile.name }}</span>
        <button type="button" class="btn btn-primary btn-sm" :disabled="busy || disabled" @click="upload">{{ t(prefix + 'apply') }}</button>
        <button type="button" class="btn btn-ghost btn-sm" :disabled="busy || disabled" @click="clearFile">{{ t('common.cancel') }}</button>
      </div>
      <p v-if="error" role="alert" class="break-words text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    </div>
  </details>
  <ConfirmDialog
    :show="confirmReset"
    :title="t(prefix + 'reset')"
    :message="t(prefix + 'resetHint')"
    @cancel="confirmReset = false"
    @confirm="reset"
  />
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { saveAs } from 'file-saver'
import { exportWorkbenchProfileCatalog, importWorkbenchProfileCatalog, resetWorkbenchProfileCatalog, type WorkbenchModelProfileCatalog } from '@/api/admin/workbench'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason, type StepUpController } from '@/composables/useStepUp'
import { useAppStore } from '@/stores'

const props = defineProps<{
  catalog: NonNullable<WorkbenchModelProfileCatalog['catalog']>
  stepUp: StepUpController
  disabled: boolean
}>()
const emit = defineEmits<{ updated: [catalog: WorkbenchModelProfileCatalog]; 'busy-change': [busy: boolean] }>()
const { t, n } = useI18n()
const app = useAppStore()
const prefix = 'admin.workbenchSettings.profileCatalog.'
const fileInput = ref<HTMLInputElement>()
const selectedFile = ref<File>()
const confirmReset = ref(false)
const busy = ref(false)
const error = ref('')
const maxImportBytes = 2 * 1024 * 1024

function clearFile() {
  selectedFile.value = undefined
  if (fileInput.value) fileInput.value.value = ''
  error.value = ''
}

function selectFile(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0]
  if (!file) return
  clearFile()
  if (file.size === 0 || file.size > maxImportBytes) {
    error.value = t(prefix + 'fileSize')
    return
  }
  selectedFile.value = file
}

function showError(cause: unknown) {
  if (isStepUpCancelled(cause)) return
  if (isStepUpBlocked(cause)) {
    error.value = t(stepUpBlockReason(cause) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN' ? 'stepUp.adminApiKeyForbidden' : 'stepUp.notEnabled')
    return
  }
  const failure = cause as { reason?: string; code?: string | number; metadata?: { field?: string; model_id?: string } } | undefined
  const reason = failure?.reason || failure?.code
  if (reason === 'WORKBENCH_PROFILE_CATALOG_CONFLICT') {
    error.value = t(prefix + 'conflict', { id: failure?.metadata?.model_id || '' })
  } else if (reason === 'WORKBENCH_PROFILE_CATALOG_CHANGED') {
    error.value = t(prefix + 'changed')
  } else if (reason === 'WORKBENCH_PROFILE_CATALOG_INVALID') {
    const field = failure?.metadata?.field
    error.value = field ? t(prefix + 'invalidField', { field }) : t(prefix + 'invalid')
  } else {
    error.value = t('errors.networkError')
  }
}

async function run(action: () => Promise<void>) {
  if (busy.value || props.disabled) return
  busy.value = true
  emit('busy-change', true)
  error.value = ''
  try {
    await action()
  } catch (cause) {
    showError(cause)
  } finally {
    busy.value = false
    emit('busy-change', false)
  }
}

function download() {
  return run(async () => {
    const document = await exportWorkbenchProfileCatalog()
    saveAs(new Blob([JSON.stringify(document)], { type: 'application/json' }), 'workbench-model-profiles.json')
  })
}

async function upload() {
  const file = selectedFile.value
  if (!file) return
  return run(async () => {
    const document = await file.text()
    const updated = await props.stepUp.run(() => importWorkbenchProfileCatalog(document))
    clearFile()
    emit('updated', updated)
    app.showSuccess(t(prefix + 'saved'))
  })
}

function reset() {
  confirmReset.value = false
  return run(async () => {
    const updated = await props.stepUp.run(resetWorkbenchProfileCatalog)
    clearFile()
    emit('updated', updated)
    app.showSuccess(t(prefix + 'resetDone'))
  })
}
</script>
