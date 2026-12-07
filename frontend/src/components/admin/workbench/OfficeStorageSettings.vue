<template>
  <section id="office-storage" class="card scroll-mt-24 p-5 sm:p-6" :aria-busy="loading">
    <div class="mb-5 flex flex-wrap items-start justify-between gap-3">
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2.5">
          <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t(section + 'title') }}</h2>
          <span
            v-if="settings"
            class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-semibold"
            :class="settings.configured
              ? 'bg-emerald-500/12 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
              : 'bg-gray-100 text-gray-600 dark:bg-white/[0.07] dark:text-dark-300'"
          >
            <span class="h-1.5 w-1.5 rounded-full" :class="settings.configured ? 'bg-emerald-500' : 'bg-gray-400'" />
            {{ settings.configured ? t('admin.workbench.overview.storageStatusConfigured') : t('admin.workbench.overview.storageStatusPending') }}
          </span>
        </div>
        <p class="mt-1 text-sm leading-6 text-gray-500 dark:text-dark-400">{{ t(section + 'hint') }}</p>
      </div>
      <button type="button" class="btn btn-secondary btn-sm shrink-0" :disabled="busy" @click="load">{{ t('common.refresh') }}</button>
    </div>

    <p v-if="error" class="mb-4 break-words rounded-xl border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-600 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-400" role="alert">{{ error }}</p>

    <fieldset class="min-w-0 space-y-5" :disabled="!settings || busy">
      <div class="grid gap-4 md:grid-cols-2">
        <div class="min-w-0">
          <label for="office-storage-source" class="input-label mb-1.5 block">{{ t(section + 'source') }}</label>
          <Select
            id="office-storage-source"
            :model-value="form.source"
            :options="sourceOptions"
            :aria-label="t(section + 'source')"
            :disabled="!settings || busy"
            @update:model-value="selectSource"
          />
        </div>
        <Input
          id="office-storage-bucket"
          v-model="form.bucket"
          :label="t(section + 'bucket')"
          placeholder="office-files"
        />
        <template v-if="form.source === 'custom'">
          <Input id="office-storage-endpoint" v-model="form.endpoint" :label="t('admin.backup.s3.endpoint')" placeholder="https://<account_id>.r2.cloudflarestorage.com" />
          <Input id="office-storage-region" v-model="form.region" :label="t('admin.backup.s3.region')" placeholder="auto" />
          <Input id="office-storage-access-key" v-model="form.access_key_id" :label="t('admin.backup.s3.accessKeyId')" autocomplete="off" />
          <Input id="office-storage-secret" v-model="form.secret_access_key" :label="t('admin.backup.s3.secretAccessKey')" :placeholder="settings?.secret_configured ? t('admin.backup.s3.secretConfigured') : ''" type="password" autocomplete="new-password" />
        </template>
      </div>

      <!-- 开关项网格（凹槽卡片） -->
      <div class="grid gap-3 sm:grid-cols-2">
        <div v-if="form.source === 'custom'" class="flex items-center justify-between gap-3 rounded-2xl border border-gray-200/85 bg-[#fafbfe] px-4 py-3.5 dark:border-white/[0.07] dark:bg-[#191a28]">
          <label for="office-storage-path-style" class="cursor-pointer text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('admin.backup.s3.forcePathStyle') }}</label>
          <Toggle id="office-storage-path-style" v-model="form.force_path_style" :aria-label="t('admin.backup.s3.forcePathStyle')" />
        </div>
        <div
          class="flex items-center justify-between gap-3 rounded-2xl border border-gray-200/85 bg-[#fafbfe] px-4 py-3.5 dark:border-white/[0.07] dark:bg-[#191a28]"
          :class="{ 'sm:col-span-2': form.source !== 'custom' }"
        >
          <label for="ticket-attachment-enabled" class="cursor-pointer text-sm font-medium text-gray-800 dark:text-gray-200">{{ t(section + 'tickets') }}</label>
          <Toggle id="ticket-attachment-enabled" v-model="form.ticket_attachments_enabled" :aria-label="t(section + 'tickets')" />
        </div>
      </div>

      <!-- 生效状态与 CORS 说明栏 -->
      <div class="space-y-1.5 rounded-2xl border border-gray-200/75 bg-gray-50/80 px-4 py-3 text-xs leading-5 text-gray-600 dark:border-white/[0.06] dark:bg-[#131420] dark:text-dark-300" aria-live="polite">
        <p v-if="settings?.configured" class="font-medium text-gray-800 dark:text-gray-200">{{ t(section + 'effectiveBucket', { bucket: settings.effective_bucket }) }}</p>
        <p v-if="settings?.target_in_use" class="text-amber-700 dark:text-amber-300">{{ t(section + 'targetInUse') }}</p>
        <p class="text-gray-500 dark:text-dark-400">{{ t(section + 'cors') }}</p>
      </div>

      <div class="flex flex-wrap items-center gap-2.5">
        <button type="button" data-testid="office-storage-save" class="btn btn-primary btn-sm" @click="save">{{ saving ? t('common.loading') : t('common.save') }}</button>
        <button type="button" data-testid="office-storage-test" class="btn btn-secondary btn-sm" @click="test">{{ testing ? t('common.loading') : t('admin.backup.s3.testConnection') }}</button>
      </div>
    </fieldset>
    <TotpStepUpDialog :controller="stepUp" />
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getOfficeStorageConfig, testOfficeStorageConnection, updateOfficeStorageConfig, type OfficeStorageConfig, type OfficeStorageConfigResponse } from '@/api/admin/workbench'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason, useStepUp } from '@/composables/useStepUp'
import { useAppStore } from '@/stores'

const section = 'admin.workbenchSettings.officeStorage.'
const { t } = useI18n()
const sourceOptions = computed(() => [
  { value: 'backup', label: t(section + 'backup') },
  { value: 'custom', label: t(section + 'custom') },
])
const app = useAppStore()
const stepUp = useStepUp()
const settings = ref<OfficeStorageConfigResponse>()
const form = ref<OfficeStorageConfig>({
  source: 'custom', ticket_attachments_enabled: false, bucket: '', endpoint: '', region: 'auto', access_key_id: '', secret_access_key: '', force_path_style: true,
})
const loading = ref(false)
const saving = ref(false)
const testing = ref(false)
const error = ref('')
const busy = computed(() => loading.value || saving.value || testing.value)
let disposed = false

function selectSource(source: unknown) {
  if (source === 'backup' || source === 'custom') {
    form.value.source = source
  }
}

function apply(response: OfficeStorageConfigResponse) {
  settings.value = response
  form.value = { ...response.config, region: response.config.region || 'auto', secret_access_key: '' }
}

function errorMessage(cause: unknown) {
  if (isStepUpBlocked(cause)) {
    return t(stepUpBlockReason(cause) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN' ? 'stepUp.adminApiKeyForbidden' : 'stepUp.notEnabled')
  }
  const reason = (cause as { reason?: string })?.reason
  if (reason === 'OFFICE_STORAGE_TARGET_IN_USE') {
    return t(section + 'targetInUse')
  }
  if (reason === 'OFFICE_STORAGE_PROBE_FAILED') return t(section + 'probeFailed')
  return (cause as { message?: string })?.message || t('errors.networkError')
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const response = await getOfficeStorageConfig()
    if (!disposed) apply(response)
  } catch (cause) {
    if (disposed) return
    settings.value = undefined
    error.value = errorMessage(cause)
  } finally {
    if (!disposed) loading.value = false
  }
}

function draft(): OfficeStorageConfig {
  return form.value.source === 'custom' ? { ...form.value } : {
    source: form.value.source, bucket: form.value.bucket, endpoint: '', region: '', access_key_id: '', force_path_style: false, ticket_attachments_enabled: form.value.ticket_attachments_enabled,
  }
}

async function test() {
  if (!settings.value || busy.value) return
  testing.value = true
  error.value = ''
  try {
    const result = await stepUp.run(() => testOfficeStorageConnection(draft()))
    if (disposed) return
    if (result.ok) app.showSuccess(t(section + 'tested'))
    else error.value = result.message || t('admin.backup.s3.testFailed')
  } catch (cause) {
    if (!disposed && !isStepUpCancelled(cause)) error.value = errorMessage(cause)
  } finally {
    if (!disposed) testing.value = false
  }
}

async function save() {
  if (!settings.value || busy.value) return
  saving.value = true
  error.value = ''
  const payload = draft()
  try {
    const result = await stepUp.run(() => updateOfficeStorageConfig(payload))
    if (disposed) return
    apply(result)
    app.showSuccess(t(section + 'saved'))
  } catch (cause) {
    if (!disposed && !isStepUpCancelled(cause)) error.value = errorMessage(cause)
  } finally {
    if (!disposed) saving.value = false
  }
}

watch(() => form.value.source, () => { form.value.secret_access_key = ''; error.value = '' })
onMounted(load)
onBeforeUnmount(() => { disposed = true; form.value.secret_access_key = '' })
</script>
