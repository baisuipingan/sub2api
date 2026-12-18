<template>
  <section class="card overflow-hidden" aria-labelledby="rawdata-config-title" @keydown.enter="preventParentSubmit">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 id="rawdata-config-title" class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t('admin.settings.rawdata.title') }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.description') }}</p>
    </div>

    <fieldset :disabled="locked || saving" class="min-w-0 divide-y divide-gray-100 dark:divide-dark-700">
      <!-- 1. 开启采集 -->
      <div class="flex flex-wrap items-start justify-between gap-4 px-6 py-5">
        <div class="min-w-0">
          <p id="rawdata-enabled-label" class="text-sm font-medium text-gray-900 dark:text-white">
            {{ t('admin.settings.rawdata.config.enabled') }}
          </p>
          <p
            class="mt-1 text-xs"
            :class="enableBlocked ? 'text-amber-700 dark:text-amber-400' : 'text-gray-500 dark:text-gray-400'"
            data-testid="rawdata-enable-hint"
          >
            {{ enableBlocked ? t('admin.settings.rawdata.config.enableNeedsStorage') : t('admin.settings.rawdata.config.enabledHint') }}
          </p>
        </div>
        <Toggle
          v-model="draft.enabled"
          :disabled="locked || saving || enableBlocked"
          aria-labelledby="rawdata-enabled-label"
          data-testid="rawdata-enabled"
        />
      </div>

      <!-- 2. 采集范围 -->
      <div class="space-y-5 px-6 py-5">
        <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.settings.rawdata.config.scope') }}</h3>

        <div>
          <GroupSelector v-model="draft.group_ids" :groups="groups" searchable />
          <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.config.groupsHint') }}</p>
          <div v-if="unavailableGroupIds.length" class="mt-2 flex flex-wrap gap-2">
            <button
              v-for="id in unavailableGroupIds"
              :key="id"
              type="button"
              class="btn btn-danger-outline btn-sm"
              @click="removeGroup(id)"
            >
              {{ t('admin.settings.rawdata.config.removeGroup', { id }) }}
            </button>
          </div>
        </div>

        <div>
          <div class="mb-1.5 flex flex-wrap items-center justify-between gap-2">
            <label for="rawdata-models" class="input-label !mb-0">{{ t('admin.settings.rawdata.config.models') }}</label>
            <span
              v-if="draft.model_allowlist.length"
              class="inline-flex items-center rounded-md bg-gray-100 px-2 py-0.5 text-xs font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300"
            >
              {{ t('admin.settings.rawdata.config.modelsCount', { count: draft.model_allowlist.length }) }}
            </span>
          </div>
          <RawdataModelTags
            id="rawdata-models"
            v-model="draft.model_allowlist"
            :disabled="locked || saving"
            describedby="rawdata-models-hint"
          />
          <p id="rawdata-models-hint" class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.settings.rawdata.config.modelsHint') }}
          </p>
        </div>

        <div>
          <p class="input-label">{{ t('admin.settings.rawdata.config.users') }}</p>
          <div class="flex flex-wrap items-center justify-between gap-3">
            <p class="text-sm text-gray-700 dark:text-gray-200" data-testid="rawdata-users-summary">{{ usersSummary }}</p>
            <button type="button" class="btn btn-secondary btn-sm" data-testid="rawdata-open-picker" @click="pickerOpen = true">
              {{ t('admin.settings.rawdata.config.pickUsers') }}
            </button>
          </div>
          <div v-if="chipIds.length" class="mt-2 flex flex-wrap items-center gap-1.5">
            <span
              v-for="id in chipIds"
              :key="id"
              class="inline-flex items-center gap-1 rounded-md bg-gray-100 px-2 py-0.5 text-xs text-gray-800 dark:bg-dark-700 dark:text-gray-100"
              data-testid="rawdata-excluded-chip"
            >
              {{ labels.display(id) }}
              <button
                type="button"
                class="text-gray-400 hover:text-red-600 dark:text-gray-500 dark:hover:text-red-400"
                :aria-label="t('admin.settings.rawdata.config.restoreUser', { name: labels.display(id) })"
                @click="restoreUser(id)"
              >
                ✕
              </button>
            </span>
            <span v-if="hiddenChips > 0" class="text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.settings.rawdata.config.moreUsers', { count: hiddenChips }) }}
            </span>
          </div>
          <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.config.usersHint') }}</p>
        </div>
      </div>

      <!-- 3. 存储桶 -->
      <div class="space-y-4 px-6 py-5">
        <div>
          <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.settings.rawdata.config.storage') }}</h3>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.config.storageHint') }}</p>
        </div>
        <div class="grid gap-3 md:grid-cols-2">
          <div v-for="field in s3Fields" :key="field.key">
            <label :for="`rawdata-s3-${field.key}`" class="input-label">{{ t(field.label) }}</label>
            <input
              :id="`rawdata-s3-${field.key}`"
              v-model="s3Form[field.key]"
              :placeholder="field.placeholder"
              class="input w-full"
              autocomplete="off"
              spellcheck="false"
            />
          </div>
          <div>
            <label for="rawdata-s3-secret" class="input-label">{{ t('admin.settings.rawdata.config.s3.secretAccessKey') }}</label>
            <input
              id="rawdata-s3-secret"
              v-model="s3Form.secret_access_key"
              type="password"
              class="input w-full"
              autocomplete="new-password"
              :placeholder="canReuseSecret ? t('admin.settings.rawdata.config.s3.secretConfigured') : ''"
            />
          </div>
        </div>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex items-center gap-2.5">
            <span id="rawdata-s3-pathstyle-label" class="text-sm text-gray-700 dark:text-gray-200">
              {{ t('admin.settings.rawdata.config.s3.forcePathStyle') }}
            </span>
            <Toggle v-model="s3Form.force_path_style" :disabled="locked || saving" aria-labelledby="rawdata-s3-pathstyle-label" />
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <template v-if="testPassed">
              <span
                v-for="cap in capabilityBadges"
                :key="cap.key"
                class="inline-flex items-center rounded-md px-2 py-0.5 text-xs font-medium"
                :class="cap.ok === null
                  ? 'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300'
                  : cap.ok
                  ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
                  : 'bg-gray-100 text-gray-500 line-through dark:bg-dark-700 dark:text-gray-400'"
                :data-ok="cap.ok"
                data-testid="rawdata-capability"
              >
                {{ cap.label }}
              </span>
            </template>
            <button
              type="button"
              class="btn btn-secondary btn-sm"
              data-testid="rawdata-test-storage"
              :disabled="!storageValid || testing"
              @click="testStorage"
            >
              {{ testing ? t('common.loading') : t('admin.settings.rawdata.config.testConnection') }}
            </button>
          </div>
        </div>
      </div>

      <!-- 4. 资源上限（默认收起） -->
      <div class="px-6 py-5">
        <button
          type="button"
          class="flex w-full items-center justify-between gap-3 text-left"
          :aria-expanded="limitsOpen"
          aria-controls="rawdata-limits"
          data-testid="rawdata-limits-toggle"
          @click="limitsOpen = !limitsOpen"
        >
          <span class="min-w-0">
            <span class="block text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.settings.rawdata.config.limits') }}</span>
            <span class="mt-1 block text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.settings.rawdata.config.limitsSummary', { memory: draft.memory_limit_gb, disk: draft.disk_limit_gb, seal: draft.seal_size_gb, concurrency: draft.upload_concurrency }) }}
            </span>
          </span>
          <span class="text-gray-400 transition-transform dark:text-gray-500" :class="{ 'rotate-180': limitsOpen }" aria-hidden="true">▾</span>
        </button>
        <div v-show="limitsOpen" id="rawdata-limits" class="mt-4 grid gap-4 md:grid-cols-2 lg:grid-cols-4">
          <div v-for="field in limitFields" :key="field.key">
            <label :for="`rawdata-${field.id}`" class="input-label">{{ t(field.label) }}</label>
            <input
              :id="`rawdata-${field.id}`"
              v-model.number="draft[field.key]"
              class="input w-full tabular-nums"
              type="number"
              min="1"
              :max="field.max"
              step="1"
              :aria-describedby="`rawdata-${field.id}-hint`"
            />
            <p :id="`rawdata-${field.id}-hint`" class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">{{ t(field.hint) }}</p>
          </div>
          <p
            v-if="!limitError && draft.model_allowlist.length * draft.seal_size_gb >= draft.disk_limit_gb"
            class="col-span-full text-xs text-amber-700 dark:text-amber-400"
            data-testid="rawdata-capacity-hint"
          >
            {{ t('admin.settings.rawdata.config.diskCapacityHint', { count: draft.model_allowlist.length }) }}
          </p>
        </div>
      </div>

      <!-- 保存栏 -->
      <div class="flex flex-wrap items-center justify-between gap-3 px-6 py-4">
        <div class="min-w-0 flex-1">
          <p v-if="validationError" class="text-sm text-red-600 dark:text-red-400" role="alert" data-testid="rawdata-validation">
            {{ validationError }}
          </p>
          <p v-else-if="isDirty" class="inline-flex items-center gap-1.5 text-xs font-medium text-amber-600 dark:text-amber-400">
            <span class="h-1.5 w-1.5 rounded-full bg-amber-500" />
            {{ t('admin.settings.rawdata.config.unsaved') }}
          </p>
        </div>
        <button
          type="button"
          class="btn btn-primary"
          data-testid="rawdata-save"
          :disabled="Boolean(validationError) || !isDirty || saving"
          @click="requestSave"
        >
          {{ saving ? t('admin.settings.saving') : t('admin.settings.rawdata.config.save') }}
        </button>
      </div>
    </fieldset>

    <RawdataUserPicker
      :show="pickerOpen"
      :excluded="draft.excluded_user_ids"
      :labels="labels"
      @close="pickerOpen = false"
      @confirm="applyPicker"
    />
    <ConfirmDialog
      :show="confirmAllExcluded"
      :title="t('admin.settings.rawdata.config.allExcludedTitle')"
      :message="t('admin.settings.rawdata.config.allExcludedMessage')"
      :confirm-text="t('admin.settings.rawdata.config.save')"
      danger
      @cancel="confirmAllExcluded = false"
      @confirm="confirmSaveAllExcluded"
    />
  </section>
</template>

<script setup lang="ts">
import { computed, onDeactivated, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import * as rawdataAPI from '@/api/admin/rawdata'
import type { RawdataConfig, RawdataConfigUpdate, RawdataS3Capabilities, RawdataS3Input } from '@/api/admin/rawdata'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import GroupSelector from '@/components/common/GroupSelector.vue'
import Toggle from '@/components/common/Toggle.vue'
import type { StepUpController } from '@/composables/useStepUp'
import { useAppStore } from '@/stores'
import type { AdminGroup } from '@/types'
import RawdataModelTags from './RawdataModelTags.vue'
import RawdataUserPicker from './RawdataUserPicker.vue'
import { createErrorReporter, MAX_MODELS } from './shared'
import { createUserLabels } from './userLabels'

const props = defineProps<{
  config: RawdataConfig
  groups: AdminGroup[]
  stepUp: StepUpController
  /** 配置版本冲突时锁定表单 */
  locked: boolean
}>()
const emit = defineEmits<{
  saved: [config: RawdataConfig]
  conflict: []
}>()

// 与后端 rawdata 包的默认值和上限保持一致
const LIMIT_DEFAULTS = { memory_limit_gb: 5, disk_limit_gb: 30, seal_size_gb: 10, upload_concurrency: 2 } as const
const CHIP_LIMIT = 30

const { t } = useI18n()
const appStore = useAppStore()
const reportActionError = createErrorReporter({
  t,
  showError: message => appStore.showError(message),
  onConflict: () => emit('conflict'),
})

type S3TextKey = 'endpoint' | 'bucket' | 'region' | 'prefix' | 'access_key_id'
const S3_TEXT_KEYS: S3TextKey[] = ['endpoint', 'bucket', 'region', 'prefix', 'access_key_id']

const draft = reactive({
  enabled: false,
  group_ids: [] as number[],
  excluded_user_ids: [] as number[],
  model_allowlist: [] as string[],
  memory_limit_gb: LIMIT_DEFAULTS.memory_limit_gb as number,
  disk_limit_gb: LIMIT_DEFAULTS.disk_limit_gb as number,
  seal_size_gb: LIMIT_DEFAULTS.seal_size_gb as number,
  upload_concurrency: LIMIT_DEFAULTS.upload_concurrency as number,
})
const s3Form = reactive({
  endpoint: '',
  bucket: '',
  region: '',
  prefix: '',
  access_key_id: '',
  secret_access_key: '',
  force_path_style: false,
})
const baseVersion = ref(0)
const initialSnapshot = ref('')
const saving = ref(false)
const testing = ref(false)
const testedKey = ref('')
const testedCapabilities = ref<RawdataS3Capabilities | null>(null)
const limitsOpen = ref(false)
const pickerOpen = ref(false)
const confirmAllExcluded = ref(false)
const totalUsers = ref<number | null>(null)
const labels = createUserLabels()

const defaultRegion = computed(() => (s3Form.endpoint.trim() ? 'auto' : 'us-east-1'))
const s3Fields = computed(() => [
  { key: 'endpoint' as const, label: 'admin.settings.rawdata.config.s3.endpoint', placeholder: 'https://' },
  { key: 'bucket' as const, label: 'admin.settings.rawdata.config.s3.bucket', placeholder: '' },
  { key: 'region' as const, label: 'admin.settings.rawdata.config.s3.region', placeholder: defaultRegion.value },
  { key: 'prefix' as const, label: 'admin.settings.rawdata.config.s3.prefix', placeholder: t('admin.settings.rawdata.config.s3.rootPrefix') },
  { key: 'access_key_id' as const, label: 'admin.settings.rawdata.config.s3.accessKeyId', placeholder: '' },
])
const limitFields = [
  { key: 'memory_limit_gb', id: 'memory-limit', label: 'admin.settings.rawdata.config.memoryLimit', hint: 'admin.settings.rawdata.config.memoryLimitHint', max: 1024 },
  { key: 'disk_limit_gb', id: 'disk-limit', label: 'admin.settings.rawdata.config.diskLimit', hint: 'admin.settings.rawdata.config.diskLimitHint', max: 100_000 },
  { key: 'seal_size_gb', id: 'seal-size', label: 'admin.settings.rawdata.config.sealSize', hint: 'admin.settings.rawdata.config.sealSizeHint', max: 10 },
  { key: 'upload_concurrency', id: 'upload-concurrency', label: 'admin.settings.rawdata.config.uploadConcurrency', hint: 'admin.settings.rawdata.config.uploadConcurrencyHint', max: 8 },
] as const

/** 提交给后端的存储桶参数；密钥留空时不带该字段，表示保留已存密钥 */
function storageInput(): RawdataS3Input {
  const input: RawdataS3Input = {
    endpoint: s3Form.endpoint.trim().replace(/\/+$/, ''),
    region: s3Form.region.trim() || defaultRegion.value,
    bucket: s3Form.bucket.trim(),
    prefix: s3Form.prefix.trim().replace(/^\/+|\/+$/g, ''),
    force_path_style: s3Form.force_path_style,
    access_key_id: s3Form.access_key_id.trim(),
  }
  if (s3Form.secret_access_key) input.secret_access_key = s3Form.secret_access_key
  return input
}

function storageIdentity(input: Omit<RawdataS3Input, 'secret_access_key'>) {
  const { endpoint, region, bucket, prefix, force_path_style, access_key_id } = input
  return JSON.stringify({ endpoint, region, bucket, prefix, force_path_style, access_key_id })
}

const currentIdentity = computed(() => storageIdentity(storageInput()))
const savedIdentity = computed(() => (props.config.s3 ? storageIdentity(props.config.s3) : ''))
/** 存储桶地址和账号未改时才复用已存密钥，避免把旧密钥用到新的地址 */
const canReuseSecret = computed(() => Boolean(props.config.s3?.secret_access_key_configured && currentIdentity.value === savedIdentity.value))
const s3Filled = computed(() => S3_TEXT_KEYS.some(key => s3Form[key].trim()) || Boolean(s3Form.secret_access_key))
const storageValid = computed(() => Boolean(s3Form.bucket.trim() && s3Form.access_key_id.trim() && (s3Form.secret_access_key || canReuseSecret.value)))
const storageKey = computed(() => `${currentIdentity.value}\n${s3Form.secret_access_key}`)
const testPassed = computed(() => Boolean(testedCapabilities.value && testedKey.value === storageKey.value))
const savedStorageUnchanged = computed(() => Boolean(props.config.s3 && canReuseSecret.value && !s3Form.secret_access_key))
/** 开启采集需要当前存储桶已测试通过；已开启且存储桶未改时可直接保持开启 */
const canEnable = computed(() => storageValid.value && (testPassed.value || (props.config.enabled && savedStorageUnchanged.value)))
const enableBlocked = computed(() => !draft.enabled && !canEnable.value)

const capabilityBadges = computed(() => {
  const caps = testedCapabilities.value
  return [
    { key: 'write', ok: Boolean(caps?.can_write), label: t('admin.settings.rawdata.config.capWrite') },
    {
      key: 'list',
      ok: caps?.checked ? caps.can_list : null,
      label: caps?.checked ? t('admin.settings.rawdata.config.capList') : t('admin.settings.rawdata.config.capListUnknown'),
    },
    { key: 'delete', ok: Boolean(caps?.can_delete), label: t('admin.settings.rawdata.config.capDelete') },
  ]
})

const unavailableGroupIds = computed(() => draft.group_ids.filter(id => !props.groups.some(group => group.id === id)))
const chipIds = computed(() => draft.excluded_user_ids.slice(0, CHIP_LIMIT))
const hiddenChips = computed(() => Math.max(0, draft.excluded_user_ids.length - CHIP_LIMIT))
const usersSummary = computed(() =>
  totalUsers.value === null
    ? t('admin.settings.rawdata.config.usersSummaryNoTotal', { count: draft.excluded_user_ids.length })
    : t('admin.settings.rawdata.config.usersSummary', { total: totalUsers.value, count: draft.excluded_user_ids.length }),
)
const allUsersExcluded = computed(() => totalUsers.value !== null && totalUsers.value > 0 && draft.excluded_user_ids.length >= totalUsers.value)

function snapshot(): string {
  return JSON.stringify({
    ...draft,
    excluded_user_ids: [...draft.excluded_user_ids].sort((a, b) => a - b),
    s3: { identity: s3Filled.value ? currentIdentity.value : '', secret: s3Form.secret_access_key },
  })
}
const isDirty = computed(() => snapshot() !== initialSnapshot.value)

const limitError = computed(() => {
  const invalid = limitFields.find(({ key, max }) => {
    const value = draft[key]
    return !Number.isInteger(value) || value < 1 || value > max
  })
  if (invalid) return t('admin.settings.rawdata.config.invalidLimit', { field: t(invalid.label), max: invalid.max })
  if (draft.disk_limit_gb < draft.seal_size_gb) return t('admin.settings.rawdata.config.diskBelowSeal')
  return ''
})

const validationError = computed(() => {
  if (draft.enabled && (!draft.group_ids.length || unavailableGroupIds.value.length)) return t('admin.settings.rawdata.config.noGroups')
  if (draft.enabled && !draft.model_allowlist.length) return t('admin.settings.rawdata.config.noModels')
  if (draft.model_allowlist.length > MAX_MODELS) return t('admin.settings.rawdata.config.tooManyModels', { max: MAX_MODELS })
  if (limitError.value) return limitError.value
  if (s3Filled.value && !storageValid.value) return t('admin.settings.rawdata.config.incompleteStorage')
  if (draft.enabled && !canEnable.value) return t('admin.settings.rawdata.config.enableNeedsStorage')
  return ''
})

watch(limitError, error => {
  if (error) limitsOpen.value = true
})

function applyConfig(value: RawdataConfig) {
  baseVersion.value = value.version
  draft.enabled = value.enabled
  draft.group_ids = [...(value.group_ids ?? [])]
  draft.excluded_user_ids = [...(value.excluded_user_ids ?? [])].sort((a, b) => a - b)
  draft.model_allowlist = [...(value.model_allowlist ?? [])]
  draft.memory_limit_gb = value.memory_limit_gb ?? LIMIT_DEFAULTS.memory_limit_gb
  draft.disk_limit_gb = value.disk_limit_gb ?? LIMIT_DEFAULTS.disk_limit_gb
  draft.seal_size_gb = value.seal_size_gb ?? LIMIT_DEFAULTS.seal_size_gb
  draft.upload_concurrency = value.upload_concurrency ?? LIMIT_DEFAULTS.upload_concurrency
  for (const key of S3_TEXT_KEYS) s3Form[key] = value.s3?.[key] ?? ''
  s3Form.force_path_style = value.s3?.force_path_style ?? false
  s3Form.secret_access_key = ''
  initialSnapshot.value = snapshot()
}

/** 除版本号和暂停上传外的配置内容；仅这两项变化时（例如数据 Tab 暂停上传）保留未保存的修改 */
function settingsKey(value: RawdataConfig) {
  const { version: _version, pause_upload: _pause, ...rest } = value
  return JSON.stringify(rest)
}

watch(
  () => props.config,
  (next, prev) => {
    if (!prev || !isDirty.value || settingsKey(next) !== settingsKey(prev)) applyConfig(next)
    else baseVersion.value = next.version
  },
  { immediate: true },
)
watch(chipIds, ids => void labels.resolve(ids), { immediate: true })

function preventParentSubmit(event: KeyboardEvent) {
  if (event.target instanceof HTMLInputElement && !['checkbox', 'radio'].includes(event.target.type)) event.preventDefault()
}

function removeGroup(id: number) {
  draft.group_ids = draft.group_ids.filter(groupId => groupId !== id)
}

function restoreUser(id: number) {
  draft.excluded_user_ids = draft.excluded_user_ids.filter(userId => userId !== id)
}

function applyPicker(ids: number[]) {
  draft.excluded_user_ids = [...ids].sort((a, b) => a - b)
  pickerOpen.value = false
}

async function testStorage() {
  if (testing.value || props.locked || !storageValid.value) return
  testing.value = true
  const key = storageKey.value
  const input = storageInput()
  try {
    const res = await props.stepUp.run(() => rawdataAPI.testStorage(baseVersion.value, input))
    if (res.ok) {
      testedCapabilities.value = res.s3_capabilities
      testedKey.value = key
      appStore.showSuccess(t('admin.settings.rawdata.config.testOk'))
    } else {
      testedCapabilities.value = null
      appStore.showError(t('admin.settings.rawdata.config.testFailed'))
    }
  } catch (error) {
    testedCapabilities.value = null
    reportActionError(error, 'admin.settings.rawdata.config.testFailed')
  } finally {
    testing.value = false
  }
}

function requestSave() {
  if (validationError.value || !isDirty.value || saving.value) return
  if (draft.enabled && allUsersExcluded.value) {
    confirmAllExcluded.value = true
    return
  }
  void save()
}

function confirmSaveAllExcluded() {
  confirmAllExcluded.value = false
  void save()
}

async function save() {
  if (saving.value || props.locked || validationError.value || !isDirty.value) return
  saving.value = true
  const payload: RawdataConfigUpdate = {
    expected_version: baseVersion.value,
    enabled: draft.enabled,
    group_ids: [...draft.group_ids],
    excluded_user_ids: [...draft.excluded_user_ids],
    model_allowlist: [...draft.model_allowlist],
    memory_limit_gb: draft.memory_limit_gb,
    disk_limit_gb: draft.disk_limit_gb,
    seal_size_gb: draft.seal_size_gb,
    upload_concurrency: draft.upload_concurrency,
    s3: storageInput(),
  }
  try {
    const next = await props.stepUp.run(() => rawdataAPI.updateConfig(payload))
    applyConfig(next)
    emit('saved', next)
    appStore.showSuccess(t('admin.settings.rawdata.config.saved'))
  } catch (error) {
    reportActionError(error, 'admin.settings.rawdata.config.saveFailed')
  } finally {
    saving.value = false
  }
}

onMounted(async () => {
  try {
    const res = await adminAPI.users.list(1, 1)
    totalUsers.value = res.total
  } catch {
    totalUsers.value = null
  }
})

onDeactivated(() => {
  s3Form.secret_access_key = ''
  pickerOpen.value = false
  confirmAllExcluded.value = false
})
</script>
