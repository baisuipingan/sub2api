<template>
  <section class="card overflow-hidden" aria-labelledby="rawdata-bucket-title">
    <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h3 id="rawdata-bucket-title" class="text-base font-semibold text-gray-900 dark:text-white">
        {{ t('admin.settings.rawdata.bucket.title') }}
      </h3>
      <div v-if="configured" class="flex flex-wrap items-center gap-2">
        <input
          id="rawdata-bucket-date"
          v-model="date"
          type="date"
          class="input w-40 text-sm"
          :aria-label="t('admin.settings.rawdata.bucket.date')"
        />
        <div class="w-56">
          <Select
            id="rawdata-bucket-model"
            v-model="model"
            :options="modelOptions"
            :aria-label="t('admin.settings.rawdata.bucket.model')"
          />
        </div>
        <button type="button" class="btn btn-secondary btn-sm" data-testid="rawdata-bucket-refresh" :disabled="loading || working" @click="refresh">
          {{ loading ? t('common.loading') : t('common.refresh') }}
        </button>
        <button
          v-if="canDelete"
          type="button"
          class="btn btn-danger-outline btn-sm"
          data-testid="rawdata-bucket-delete-selected"
          :disabled="selected.length === 0 || locked || working"
          @click="deleteTargets = [...selected]"
        >
          {{ t('admin.settings.rawdata.bucket.deleteSelected', { count: selected.length }) }}
        </button>
      </div>
    </div>

    <p v-if="!configured" class="px-6 py-8 text-center text-sm text-gray-500 dark:text-gray-400" data-testid="rawdata-bucket-empty-state">
      {{ t('admin.settings.rawdata.bucket.notConfigured') }}
    </p>
    <p v-else-if="denied && !loading && !error" class="px-6 py-8 text-center text-sm text-gray-500 dark:text-gray-400" data-testid="rawdata-bucket-empty-state">
      {{ t('admin.settings.rawdata.bucket.noListPermission') }}
    </p>
    <div v-else>
      <div v-if="error || truncated" class="space-y-1 px-6 pt-4 text-sm">
        <p v-if="error" class="text-red-600 dark:text-red-400" role="alert">{{ error }}</p>
        <p v-if="truncated" class="text-amber-700 dark:text-amber-400" data-testid="rawdata-bucket-truncated">
          {{ t('admin.settings.rawdata.bucket.truncated', { count: objects.length }) }}
        </p>
      </div>
      <p v-if="loading && objects.length === 0" class="px-6 py-6 text-sm text-gray-500 dark:text-gray-400">{{ t('common.loading') }}</p>
      <p v-else-if="objects.length === 0 && !error" class="px-6 py-6 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.rawdata.bucket.empty') }}
      </p>
      <div v-else-if="objects.length" class="overflow-x-auto">
        <table class="min-w-full text-sm">
          <thead class="bg-gray-50/70 dark:bg-dark-900/40">
            <tr class="text-left text-xs font-medium text-gray-500 dark:text-gray-400">
              <th v-if="canDelete" class="w-10 py-2.5 pl-6">
                <input
                  type="checkbox"
                  class="h-4 w-4 rounded border-gray-300 text-primary-600 dark:border-dark-500 dark:bg-dark-800"
                  :checked="allSelected"
                  :aria-label="t('admin.settings.rawdata.bucket.selectAll')"
                  @change="toggleAll"
                />
              </th>
              <th class="px-6 py-2.5">{{ t('admin.settings.rawdata.bucket.colFile') }}</th>
              <th class="px-4 py-2.5">{{ t('admin.settings.rawdata.bucket.colDate') }}</th>
              <th class="px-4 py-2.5">{{ t('admin.settings.rawdata.bucket.colModel') }}</th>
              <th class="px-4 py-2.5">{{ t('admin.settings.rawdata.bucket.colSize') }}</th>
              <th class="px-4 py-2.5">{{ t('admin.settings.rawdata.bucket.colModified') }}</th>
              <th class="px-6 py-2.5 text-right">{{ t('common.actions') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <tr v-for="object in objects" :key="object.filename" data-testid="rawdata-bucket-row">
              <td v-if="canDelete" class="py-2.5 pl-6">
                <input
                  type="checkbox"
                  class="h-4 w-4 rounded border-gray-300 text-primary-600 dark:border-dark-500 dark:bg-dark-800"
                  :checked="selected.includes(object.filename)"
                  :aria-label="object.filename"
                  @change="toggleOne(object.filename)"
                />
              </td>
              <td class="break-all px-6 py-2.5 font-mono text-xs text-gray-700 dark:text-gray-200">{{ basename(object.filename) }}</td>
              <td class="whitespace-nowrap px-4 py-2.5 text-gray-600 dark:text-gray-300">{{ object.date || '-' }}</td>
              <td class="px-4 py-2.5 font-mono text-xs text-gray-600 dark:text-gray-300">{{ object.model || '-' }}</td>
              <td class="whitespace-nowrap px-4 py-2.5 tabular-nums text-gray-600 dark:text-gray-300">{{ formatSize(object.bytes) }}</td>
              <td class="whitespace-nowrap px-4 py-2.5 text-gray-600 dark:text-gray-300">{{ formatDateTime(object.last_modified) }}</td>
              <td class="whitespace-nowrap px-6 py-2.5 text-right">
                <button
                  type="button"
                  class="btn btn-secondary btn-sm"
                  :disabled="downloading || locked"
                  @click="download(object)"
                >
                  {{ t('admin.settings.rawdata.bucket.download') }}
                </button>
                <button
                  v-if="canDelete"
                  type="button"
                  class="btn btn-danger-outline btn-sm ml-2"
                  data-testid="rawdata-bucket-delete"
                  :disabled="working || locked"
                  @click="deleteTargets = [object.filename]"
                >
                  {{ t('common.delete') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <ConfirmDialog
      :show="deleteTargets.length > 0"
      :title="t('admin.settings.rawdata.bucket.deleteTitle')"
      :message="deleteMessage"
      :confirm-text="t('common.delete')"
      danger
      @cancel="deleteTargets = []"
      @confirm="confirmDelete"
    />
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import * as rawdataAPI from '@/api/admin/rawdata'
import type { RawdataConfig, RawdataS3Capabilities, RawdataS3Object } from '@/api/admin/rawdata'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Select from '@/components/common/Select.vue'
import type { StepUpController } from '@/composables/useStepUp'
import { useAppStore } from '@/stores'
import { extractApiErrorCode, extractApiErrorMessage } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import { beijingToday, createErrorReporter, formatSize } from './shared'

const props = defineProps<{
  config: RawdataConfig
  active: boolean
  stepUp: StepUpController
  locked: boolean
}>()
const emit = defineEmits<{ conflict: [] }>()

const { t } = useI18n()
const appStore = useAppStore()
const reportActionError = createErrorReporter({
  t,
  showError: message => appStore.showError(message),
  onConflict: () => emit('conflict'),
})

const date = ref(beijingToday())
const model = ref('')
const objects = ref<RawdataS3Object[]>([])
const truncated = ref(false)
const loading = ref(false)
const error = ref('')
const selected = ref<string[]>([])
const deleteTargets = ref<string[]>([])
const working = ref(false)
const downloading = ref(false)
const listedCapabilities = ref<RawdataS3Capabilities | null>(null)
let revision = 0
let retryTimer: ReturnType<typeof setTimeout> | undefined
const retryDelays = [3000, 10000]

// The overview probes the root. The selected date or model can have different permissions.
const configured = computed(() => Boolean(props.config.s3?.bucket))
const denied = computed(() => listedCapabilities.value?.checked && !listedCapabilities.value.can_list)
const canDelete = computed(() => !denied.value && listedCapabilities.value?.can_delete === true)
const allSelected = computed(() => objects.value.length > 0 && objects.value.every(obj => selected.value.includes(obj.filename)))
const modelOptions = computed(() => [
  { value: '', label: t('admin.settings.rawdata.bucket.allModels') },
  ...props.config.model_allowlist.map(item => ({ value: item, label: item })),
])
const deleteMessage = computed(() =>
  deleteTargets.value.length === 1
    ? t('admin.settings.rawdata.bucket.deleteSingleMessage', { name: basename(deleteTargets.value[0]) })
    : t('admin.settings.rawdata.bucket.deleteMessage', { count: deleteTargets.value.length }),
)

function basename(filename: string) {
  return filename.split('/').pop() || filename
}

function invalidate() {
  revision++
  clearTimeout(retryTimer)
  loading.value = false
}

function refresh() {
  if (!loading.value && !working.value) void load()
}

async function load(attempt = 0) {
  if (!props.active || !configured.value) return
  invalidate()
  const current = revision
  loading.value = true
  error.value = ''
  try {
    const res = await rawdataAPI.listS3Objects({ date: date.value || undefined, model: model.value || undefined })
    if (current !== revision) return
    listedCapabilities.value = res.s3_capabilities
    objects.value = denied.value ? [] : res.objects ?? []
    truncated.value = !denied.value && Boolean(res.truncated)
    const names = new Set(objects.value.map(obj => obj.filename))
    selected.value = canDelete.value ? selected.value.filter(name => names.has(name)) : []
    if (!canDelete.value) deleteTargets.value = []
  } catch (err) {
    if (current !== revision) return
    const code = extractApiErrorCode(err)
    if (code === 'RAWDATA_CONFIG_CONFLICT') {
      objects.value = []
      selected.value = []
      deleteTargets.value = []
      listedCapabilities.value = null
      error.value = t('admin.settings.rawdata.conflict')
      emit('conflict')
      return
    }
    const retryable = ['RAWDATA_S3_LIST_UNAVAILABLE', 'ERR_NETWORK', 'ECONNABORTED', 'ETIMEDOUT'].includes(code ?? '')
    if (retryable && attempt < retryDelays.length) {
      error.value = t('admin.settings.rawdata.bucket.retrying')
      retryTimer = setTimeout(() => {
        if (current === revision) void load(attempt + 1)
      }, retryDelays[attempt])
    } else {
      error.value = retryable
        ? t('admin.settings.rawdata.bucket.retryFailed')
        : extractApiErrorMessage(err, t('admin.settings.rawdata.bucket.loadFailed'))
    }
  } finally {
    if (current === revision) loading.value = false
  }
}

defineExpose({ refresh })

function toggleOne(filename: string) {
  selected.value = selected.value.includes(filename)
    ? selected.value.filter(name => name !== filename)
    : [...selected.value, filename]
}

function toggleAll() {
  selected.value = allSelected.value ? [] : objects.value.map(obj => obj.filename)
}

async function download(object: RawdataS3Object) {
  if (downloading.value) return
  downloading.value = true
  try {
    const url = await props.stepUp.run(() => rawdataAPI.prepareS3Download(object.filename))
    const link = document.createElement('a')
    link.href = url
    link.download = basename(object.filename)
    link.referrerPolicy = 'no-referrer'
    document.body.appendChild(link)
    try {
      link.click()
    } finally {
      link.remove()
    }
  } catch (err) {
    reportActionError(err, 'admin.settings.rawdata.bucket.downloadFailed')
  } finally {
    downloading.value = false
  }
}

async function confirmDelete() {
  const targets = [...deleteTargets.value]
  const current = revision
  deleteTargets.value = []
  if (!targets.length || working.value || !canDelete.value) return
  working.value = true
  try {
    const res = await props.stepUp.run(() => rawdataAPI.deleteS3Objects(targets))
    if (current !== revision) return
    // A delete result describes the bucket root, not the selected list prefix.
    if (listedCapabilities.value) listedCapabilities.value.can_delete = res.s3_capabilities.can_delete
    const deleted = new Set(res.deleted)
    objects.value = objects.value.filter(obj => !deleted.has(obj.filename))
    selected.value = selected.value.filter(name => !deleted.has(name))
    if (!res.s3_capabilities.can_delete) {
      selected.value = []
      appStore.showError(t('admin.settings.rawdata.bucket.noDeletePermission'))
    } else if (Object.keys(res.failed ?? {}).length > 0) {
      appStore.showError(t('admin.settings.rawdata.bucket.deletePartial', { deleted: res.deleted.length, failed: Object.keys(res.failed ?? {}).length }))
    } else {
      appStore.showSuccess(t('admin.settings.rawdata.bucket.deleted', { count: res.deleted.length }))
    }
  } catch (err) {
    if (current !== revision) return
    if (extractApiErrorCode(err) === 'RAWDATA_S3_DELETE_FORBIDDEN') {
      if (listedCapabilities.value) listedCapabilities.value.can_delete = false
      selected.value = []
    }
    reportActionError(err, 'admin.settings.rawdata.bucket.deleteFailed')
  } finally {
    working.value = false
  }
}

watch(
  () => props.config.model_allowlist,
  list => {
    if (model.value && !list.includes(model.value)) model.value = ''
  },
)

// Returning from the test tab also rechecks the saved bucket without a config save.
watch(
  [() => props.active, () => props.config.version, configured, date, model],
  () => {
    invalidate()
    listedCapabilities.value = null
    objects.value = []
    selected.value = []
    deleteTargets.value = []
    truncated.value = false
    error.value = ''
    if (props.active && configured.value) void load()
  },
  { immediate: true },
)
onBeforeUnmount(invalidate)
</script>
