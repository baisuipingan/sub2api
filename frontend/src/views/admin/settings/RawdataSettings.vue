<template>
  <section class="card space-y-5 p-6" aria-labelledby="rawdata-title" @keydown.enter="preventParentSubmit">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h3 id="rawdata-title" class="text-base font-semibold text-gray-900 dark:text-white">
          {{ t('admin.settings.rawdata.title') }}
        </h3>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.description') }}</p>
      </div>
      <button v-if="loadError || conflict" type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="loadConfiguration">
        {{ t('admin.settings.rawdata.reload') }}
      </button>
    </div>

    <p v-if="loading" class="text-sm text-gray-500 dark:text-gray-400" role="status">{{ t('common.loading') }}</p>
    <p v-else-if="loadError" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ loadError }}</p>

    <fieldset v-else-if="config" :disabled="busy || conflict" class="min-w-0 space-y-5">
      <div class="flex items-center justify-between gap-4">
        <label id="rawdata-enabled-label" class="text-sm font-medium text-gray-900 dark:text-white">
          {{ t('admin.settings.rawdata.enabled') }}
        </label>
        <Toggle v-model="config.enabled" aria-labelledby="rawdata-enabled-label" />
      </div>

      <div>
        <GroupSelector v-model="config.group_ids" :groups="groups" searchable />
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.groupsHint') }}</p>
        <button
          v-for="id in unavailableGroupIds"
          :key="id"
          type="button"
          class="btn btn-secondary btn-sm mr-2 mt-2"
          @click="removeGroup(id)"
        >
          {{ t('admin.settings.rawdata.removeGroup', { id }) }}
        </button>
      </div>

      <div>
        <label for="rawdata-users" class="input-label">{{ t('admin.settings.rawdata.users') }}</label>
        <select id="rawdata-users" v-model="config.user_scope" class="input w-full md:max-w-xs">
          <option value="all">{{ t('admin.settings.rawdata.allUsers') }}</option>
          <option value="selected">{{ t('admin.settings.rawdata.selectedUsers') }}</option>
        </select>
        <OpenAIFastPolicyUserSelector v-if="config.user_scope === 'selected'" v-model="config.user_ids" class="mt-2" />
      </div>

      <div>
        <label for="rawdata-models" class="input-label">{{ t('admin.settings.rawdata.models') }}</label>
        <textarea
          id="rawdata-models"
          v-model="modelText"
          class="input w-full font-mono"
          rows="4"
          spellcheck="false"
          placeholder="gpt-6-astra"
          aria-describedby="rawdata-models-hint"
        />
        <p id="rawdata-models-hint" class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.settings.rawdata.modelsHint') }}
        </p>
      </div>

      <div class="grid gap-4 md:grid-cols-3">
        <div>
          <label for="rawdata-records" class="input-label">{{ t('admin.settings.rawdata.recordsPerFile') }}</label>
          <input id="rawdata-records" v-model.number="config.records_per_file" class="input w-full" type="number" min="1" max="1000" step="1" />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.recordsHint') }}</p>
        </div>
        <div>
          <label for="rawdata-retention" class="input-label">{{ t('admin.settings.rawdata.retentionHours') }}</label>
          <input id="rawdata-retention" v-model.number="config.retention_hours" class="input w-full" type="number" min="1" max="720" step="1" />
        </div>
        <div>
          <label for="rawdata-mode" class="input-label">{{ t('admin.settings.rawdata.storage') }}</label>
          <select id="rawdata-mode" v-model="config.storage_mode" class="input w-full">
            <option value="local">{{ t('admin.settings.rawdata.local') }}</option>
            <option value="s3">{{ t('admin.settings.rawdata.s3') }}</option>
          </select>
        </div>
      </div>

      <div v-if="config.storage_mode === 's3'" class="space-y-3 rounded-lg border border-gray-200 p-4 dark:border-dark-600">
        <p class="text-sm text-gray-600 dark:text-gray-300">{{ t('admin.settings.rawdata.s3Hint') }}</p>
        <div class="grid gap-3 md:grid-cols-2">
          <div v-for="field in s3TextFields" :key="field.key">
            <label :for="`rawdata-s3-${field.key}`" class="input-label">{{ t(field.label) }}</label>
            <input
              :id="`rawdata-s3-${field.key}`"
              v-model="s3Form[field.key]"
              :placeholder="field.key === 'region' ? defaultS3Region : field.placeholder"
              class="input w-full"
              autocomplete="off"
              spellcheck="false"
            />
          </div>
          <div>
            <label for="rawdata-s3-secret" class="input-label">{{ t('admin.backup.s3.secretAccessKey') }}</label>
            <input
              id="rawdata-s3-secret"
              v-model="s3Form.secret_access_key"
              type="password"
              class="input w-full"
              autocomplete="new-password"
              :placeholder="canReuseSecret ? t('admin.backup.s3.secretConfigured') : ''"
            />
          </div>
          <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
            <input v-model="s3Form.force_path_style" type="checkbox" />
            {{ t('admin.backup.s3.forcePathStyle') }}
          </label>
          <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
            <input v-model="config.pause_upload" type="checkbox" />
            {{ t('admin.settings.rawdata.pauseUpload') }}
          </label>
        </div>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="!storageValid" @click="testStorage">
          {{ testingStorage ? t('common.loading') : t('admin.backup.s3.testConnection') }}
        </button>
      </div>
      <label v-else-if="config.s3?.secret_access_key_configured" class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
        <input v-model="clearStoredSecret" type="checkbox" />
        {{ t('admin.settings.rawdata.clearStoredSecret') }}
      </label>

      <p v-if="validationError" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ validationError }}</p>
      <button type="button" class="btn btn-primary" :disabled="Boolean(validationError)" @click="save">
        {{ saving ? t('admin.settings.saving') : t('admin.settings.rawdata.save') }}
      </button>
    </fieldset>
    <p v-if="conflict" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ t('admin.settings.rawdata.conflict') }}</p>

    <div v-if="config" class="space-y-3 border-t border-gray-200 pt-5 dark:border-dark-600">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h4 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.settings.rawdata.batches') }}</h4>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="loadingBatches || busy" @click="loadOperations">
          {{ loadingBatches ? t('common.loading') : t('common.refresh') }}
        </button>
      </div>
      <p v-if="operationsError" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ operationsError }}</p>
      <template v-if="status">
        <p class="text-sm text-gray-600 dark:text-gray-300">
          {{ t('admin.settings.rawdata.nodeStatus', { node: status.node, version: status.active_version }) }}
        </p>
        <p v-if="!status.ready" class="text-sm text-amber-700 dark:text-amber-400">{{ t('admin.settings.rawdata.unavailable') }}</p>
        <p v-else-if="status.active_version !== config.version" class="text-sm text-amber-700 dark:text-amber-400">
          {{ t('admin.settings.rawdata.waitingForConfig') }}
        </p>
        <p class="text-sm text-gray-600 dark:text-gray-300">
          {{ t('admin.settings.rawdata.counters', { saved: status.stats.saved, dropped: droppedCount, pending: status.stats.pending, uploaded: status.stats.uploaded }) }}
        </p>
        <dl v-if="droppedCount" class="flex flex-wrap gap-x-4 gap-y-1 text-xs text-gray-500 dark:text-gray-400">
          <div v-for="(count, reason) in status.stats.dropped" :key="reason" class="flex items-baseline gap-1">
            <dt>{{ dropReason(reason) }}</dt>
            <dd class="tabular-nums">{{ count }}</dd>
          </div>
        </dl>
        <p v-if="status.stats.last_upload_error" class="text-sm text-amber-700 dark:text-amber-400">
          {{ t('admin.settings.rawdata.uploadError') }}
        </p>
        <p v-if="status.stats.cleanup_failures" class="text-sm text-amber-700 dark:text-amber-400">
          {{ t('admin.settings.rawdata.cleanupError', { count: status.stats.cleanup_failures }) }}
        </p>
      </template>
      <p v-if="batchNode" class="text-xs text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.rawdata.batchNode', { node: batchNode }) }}
      </p>
      <p v-if="!batches.length && !loadingBatches && !operationsError" class="text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.rawdata.noBatches') }}
      </p>
      <div v-if="batches.length" class="overflow-x-auto">
        <table class="w-full min-w-[36rem] text-left text-sm text-gray-600 dark:text-gray-300">
          <thead class="border-b border-gray-200 text-xs dark:border-dark-600">
            <tr>
              <th class="px-2 py-2" scope="col">{{ t('admin.settings.rawdata.file') }}</th>
              <th class="px-2 py-2" scope="col">{{ t('admin.settings.rawdata.captureDetails') }}</th>
              <th class="px-2 py-2" scope="col">{{ t('admin.settings.rawdata.fileStatus') }}</th>
              <th class="px-2 py-2 text-right" scope="col">{{ t('common.actions') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <tr v-for="batch in visibleBatches" :key="batch.id">
              <td class="px-2 py-2">
                <div class="break-all font-medium text-gray-900 dark:text-white">{{ batch.filename }}</div>
                <div class="text-xs">{{ formatDateTime(batch.created_at, undefined, locale) }}</div>
              </td>
              <td class="px-2 py-2">
                <div>{{ t('admin.settings.rawdata.fileDetails', { count: batch.records, size: formatBytes(batch.bytes) }) }}</div>
                <div class="break-all text-xs">{{ Object.keys(batch.models ?? {}).join(', ') }}</div>
              </td>
              <td class="px-2 py-2">{{ batchStatus(batch.status) }}</td>
              <td class="px-2 py-2">
                <div class="flex justify-end gap-2">
                  <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="download(batch)">
                    {{ t('admin.settings.rawdata.download') }}
                  </button>
                  <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="batchToDelete = batch">
                    {{ t('common.delete') }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-if="batchPages > 1" class="flex items-center justify-end gap-2">
        <button type="button" class="btn btn-secondary btn-sm" :disabled="batchPage <= 1" @click="batchPage--">
          {{ t('pagination.previous') }}
        </button>
        <span class="text-sm text-gray-600 dark:text-gray-300">{{ t('pagination.pageOf', { page: batchPage, total: batchPages }) }}</span>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="batchPage >= batchPages" @click="batchPage++">
          {{ t('pagination.next') }}
        </button>
      </div>
    </div>

    <ConfirmDialog
      :show="batchToDelete !== null"
      :title="t('admin.settings.rawdata.deleteTitle')"
      :message="t('admin.settings.rawdata.deleteMessage', { name: batchToDelete?.filename ?? '' })"
      :confirm-text="t('common.delete')"
      danger
      @cancel="batchToDelete = null"
      @confirm="deleteSelectedBatch"
    />
    <TotpStepUpDialog :controller="stepUp" />
  </section>
</template>

<script setup lang="ts">
import { saveAs } from 'file-saver'
import { computed, onDeactivated, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import * as rawdataAPI from '@/api/admin/rawdata'
import type { RawdataBatch, RawdataConfig, RawdataS3Input, RawdataStatus } from '@/api/admin/rawdata'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import GroupSelector from '@/components/common/GroupSelector.vue'
import Toggle from '@/components/common/Toggle.vue'
import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason, useStepUp } from '@/composables/useStepUp'
import { useAppStore } from '@/stores'
import type { AdminGroup } from '@/types'
import { extractApiErrorCode, extractApiErrorMessage } from '@/utils/apiError'
import { formatBytes, formatDateTime } from '@/utils/format'
import OpenAIFastPolicyUserSelector from './OpenAIFastPolicyUserSelector.vue'

const { t, te, locale } = useI18n()
const appStore = useAppStore()
const stepUp = useStepUp()
const config = ref<RawdataConfig | null>(null)
const groups = ref<AdminGroup[]>([])
const status = ref<RawdataStatus | null>(null)
const batches = ref<RawdataBatch[]>([])
const batchNode = ref('')
const batchPage = ref(1)
const batchPageSize = 25
const batchToDelete = ref<RawdataBatch | null>(null)
const modelText = ref('')
const loading = ref(false)
const loadingBatches = ref(false)
const saving = ref(false)
const testingStorage = ref(false)
const workingOnBatch = ref(false)
const conflict = ref(false)
const clearStoredSecret = ref(false)
const loadError = ref('')
const operationsError = ref('')
let operationsRevision = 0

const s3Form = reactive<RawdataS3Input>({
  endpoint: '',
  region: '',
  bucket: '',
  prefix: '',
  access_key_id: '',
  secret_access_key: '',
  force_path_style: false,
})
const s3TextFields: {
  key: Exclude<keyof RawdataS3Input, 'force_path_style' | 'secret_access_key'>
  label: string
  placeholder?: string
}[] = [
  { key: 'endpoint', label: 'admin.backup.s3.endpoint', placeholder: 'https://' },
  { key: 'region', label: 'admin.backup.s3.region' },
  { key: 'bucket', label: 'admin.backup.s3.bucket' },
  { key: 'prefix', label: 'admin.backup.s3.prefix', placeholder: 'rawdata' },
  { key: 'access_key_id', label: 'admin.backup.s3.accessKeyId' },
]

const busy = computed(() => saving.value || testingStorage.value || workingOnBatch.value)
const batchPages = computed(() => Math.max(1, Math.ceil(batches.value.length / batchPageSize)))
const visibleBatches = computed(() => {
  const offset = (batchPage.value - 1) * batchPageSize
  return batches.value.slice(offset, offset + batchPageSize)
})
const droppedCount = computed(() => Object.values(status.value?.stats.dropped ?? {}).reduce((sum, count) => sum + count, 0))
const unavailableGroupIds = computed(() => config.value?.group_ids.filter(id => !groups.value.some(group => group.id === id)) ?? [])
const modelAllowlist = computed(() => [...new Set(modelText.value.split(/[,，\r\n]+/).map(model => model.trim()).filter(Boolean))])
const modelIdPattern = /^[A-Za-z0-9][A-Za-z0-9_./:@-]{0,191}$/
const defaultS3Region = computed(() => s3Form.endpoint.trim() ? 'auto' : 'us-east-1')
const canReuseSecret = computed(() => {
  const saved = config.value?.s3
  const next = storageInput()
  return Boolean(saved?.secret_access_key_configured &&
    s3TextFields.every(({ key }) => saved[key] === next[key]) &&
    saved.force_path_style === next.force_path_style)
})
const storageValid = computed(() => Boolean(
  s3Form.bucket.trim() && s3Form.access_key_id.trim() && (s3Form.secret_access_key || canReuseSecret.value),
))

const validationError = computed(() => {
  const draft = config.value
  if (!draft) return ''
  if (draft.enabled && (!draft.group_ids.length || unavailableGroupIds.value.length > 0)) return t('admin.settings.rawdata.invalidGroups')
  if (draft.enabled && draft.user_scope === 'selected' && !draft.user_ids.length) return t('admin.settings.rawdata.invalidUsers')
  if (draft.enabled && !modelAllowlist.value.length) return t('admin.settings.rawdata.invalidModels')
  if (modelAllowlist.value.length > 500 || modelAllowlist.value.some(model => !modelIdPattern.test(model))) return t('admin.settings.rawdata.invalidModelIds')
  if (!Number.isInteger(draft.records_per_file) || draft.records_per_file < 1 || draft.records_per_file > 1000) return t('admin.settings.rawdata.invalidRecords')
  if (!Number.isInteger(draft.retention_hours) || draft.retention_hours < 1 || draft.retention_hours > 720) return t('admin.settings.rawdata.invalidRetention')
  if (draft.storage_mode === 's3' && !storageValid.value) return t('admin.settings.rawdata.invalidStorage')
  return ''
})

function applyConfig(value: RawdataConfig) {
  config.value = { ...value, group_ids: value.group_ids ?? [], user_ids: value.user_ids ?? [] }
  modelText.value = (value.model_allowlist ?? []).join('\n')
  for (const { key } of s3TextFields) s3Form[key] = value.s3?.[key] ?? ''
  s3Form.force_path_style = value.s3?.force_path_style ?? false
  s3Form.secret_access_key = ''
  clearStoredSecret.value = false
}

function storageInput(): RawdataS3Input {
  return {
    endpoint: s3Form.endpoint.trim().replace(/\/+$/, ''),
    region: s3Form.region.trim() || defaultS3Region.value,
    bucket: s3Form.bucket.trim(),
    prefix: s3Form.prefix.trim().replace(/^\/+|\/+$/g, '') || 'rawdata',
    access_key_id: s3Form.access_key_id.trim(),
    secret_access_key: s3Form.secret_access_key || undefined,
    force_path_style: s3Form.force_path_style,
  }
}

function preventParentSubmit(event: KeyboardEvent) {
  // SettingsView wraps its tabs in the general settings form.
  if (event.target instanceof HTMLInputElement && !['checkbox', 'radio'].includes(event.target.type)) event.preventDefault()
}

function removeGroup(id: number) {
  if (config.value) config.value.group_ids = config.value.group_ids.filter(groupId => groupId !== id)
}

function dropReason(reason: string) {
  const key = `admin.settings.rawdata.dropReasons.${reason}`
  return te(key) ? t(key) : reason
}

function batchStatus(value: string) {
  const key = `admin.settings.rawdata.batchStatuses.${value}`
  return te(key) ? t(key) : value
}

function reportActionError(error: unknown, fallback: string) {
  if (isStepUpCancelled(error)) return
  if (isStepUpBlocked(error)) {
    const key = stepUpBlockReason(error) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN' ? 'stepUp.adminApiKeyForbidden' : 'stepUp.notEnabled'
    appStore.showError(t(key))
    return
  }
  if (extractApiErrorCode(error) === 'RAWDATA_CONFIG_CONFLICT') {
    conflict.value = true
    return
  }
  appStore.showError(extractApiErrorMessage(error, t(fallback)))
}

async function loadConfiguration() {
  if (loading.value) return
  loading.value = true
  loadError.value = ''
  try {
    const [settings, availableGroups] = await Promise.all([rawdataAPI.getConfig(), adminAPI.groups.getAll()])
    groups.value = availableGroups
    applyConfig(settings)
    conflict.value = false
    void loadOperations()
  } catch (error) {
    loadError.value = extractApiErrorMessage(error, t('admin.settings.rawdata.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function loadOperations() {
  const revision = ++operationsRevision
  loadingBatches.value = true
  operationsError.value = ''
  try {
    const [currentStatus, fileList] = await Promise.all([rawdataAPI.getStatus(), rawdataAPI.listBatches()])
    if (revision !== operationsRevision) return
    status.value = currentStatus
    batchNode.value = fileList.node
    batches.value = fileList.batches ?? []
  } catch (error) {
    if (revision === operationsRevision) {
      operationsError.value = extractApiErrorMessage(error, t('admin.settings.rawdata.batchesFailed'))
    }
  } finally {
    if (revision === operationsRevision) loadingBatches.value = false
  }
}

async function save() {
  const draft = config.value
  if (!draft || busy.value || conflict.value || validationError.value) return
  saving.value = true
  const payload = {
    expected_version: draft.version,
    enabled: draft.enabled,
    group_ids: [...draft.group_ids],
    user_scope: draft.user_scope,
    user_ids: draft.user_scope === 'all' ? [] : [...draft.user_ids],
    model_allowlist: [...modelAllowlist.value],
    records_per_file: draft.records_per_file,
    retention_hours: draft.retention_hours,
    storage_mode: draft.storage_mode,
    pause_upload: draft.pause_upload,
    clear_secret_access_key: draft.storage_mode === 'local' && clearStoredSecret.value ? true : undefined,
    s3: draft.storage_mode === 's3' ? storageInput() : undefined,
  }
  try {
    applyConfig(await stepUp.run(() => rawdataAPI.updateConfig(payload)))
    appStore.showSuccess(t('admin.settings.rawdata.saved'))
    void loadOperations()
  } catch (error) {
    reportActionError(error, 'admin.settings.rawdata.saveFailed')
  } finally {
    saving.value = false
  }
}

async function testStorage() {
  if (!config.value || busy.value || conflict.value || !storageValid.value) return
  testingStorage.value = true
  const version = config.value.version
  const input = storageInput()
  try {
    const result = await stepUp.run(() => rawdataAPI.testStorage(version, input))
    if (result.ok) appStore.showSuccess(t('admin.backup.s3.testSuccess'))
    else appStore.showError(t('admin.backup.s3.testFailed'))
  } catch (error) {
    reportActionError(error, 'admin.backup.s3.testFailed')
  } finally {
    testingStorage.value = false
  }
}

async function download(batch: RawdataBatch) {
  if (busy.value) return
  workingOnBatch.value = true
  try {
    saveAs(await stepUp.run(() => rawdataAPI.downloadBatch(batch.id)), batch.filename)
  } catch (error) {
    reportActionError(error, 'admin.settings.rawdata.downloadFailed')
  } finally {
    workingOnBatch.value = false
  }
}

async function deleteSelectedBatch() {
  const batch = batchToDelete.value
  if (!batch || busy.value) return
  batchToDelete.value = null
  workingOnBatch.value = true
  try {
    await stepUp.run(() => rawdataAPI.deleteBatch(batch.id))
    batches.value = batches.value.filter(item => item.id !== batch.id)
    void loadOperations()
  } catch (error) {
    reportActionError(error, 'admin.settings.rawdata.deleteFailed')
  } finally {
    workingOnBatch.value = false
  }
}

onMounted(loadConfiguration)
watch(batchPages, pages => { batchPage.value = Math.min(batchPage.value, pages) })
onDeactivated(() => {
  s3Form.secret_access_key = ''
  clearStoredSecret.value = false
  batchToDelete.value = null
  stepUp.onCancel()
})
</script>
