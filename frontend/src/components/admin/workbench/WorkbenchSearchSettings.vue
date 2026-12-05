<template>
  <section id="workbench-search" class="card scroll-mt-24 p-5 sm:p-6" :aria-busy="busy">
    <div class="mb-5 flex flex-wrap items-start justify-between gap-3">
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2.5">
          <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.workbenchSettings.searchProviders.title') }}</h2>
          <span
            v-if="saved"
            class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-semibold"
            :class="saved.ready
              ? 'bg-emerald-500/12 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
              : 'bg-gray-100 text-gray-600 dark:bg-white/[0.07] dark:text-dark-300'"
          >
            <span class="h-1.5 w-1.5 rounded-full" :class="saved.ready ? 'bg-emerald-500' : 'bg-gray-400'" />
            {{ saved.ready ? t('admin.workbench.overview.searchStatusReady') : t('admin.workbench.overview.searchStatusNotReady') }}
          </span>
        </div>
        <p class="mt-1 text-sm leading-6 text-gray-500 dark:text-dark-400">{{ t('admin.workbenchSettings.searchProviders.hint') }}</p>
      </div>
      <button type="button" class="btn btn-ghost btn-sm shrink-0" :disabled="busy" @click="load">{{ t('common.refresh') }}</button>
    </div>

    <fieldset class="min-w-0 space-y-5" :disabled="busy || !saved">
      <!-- 主开关行（凹槽卡片） -->
      <div class="flex items-center justify-between gap-4 rounded-2xl border border-gray-200/85 bg-[#fafbfe] px-4 py-3.5 dark:border-white/[0.07] dark:bg-[#191a28]">
        <label for="workbench-search-enabled" class="cursor-pointer text-sm font-medium text-gray-900 dark:text-white">
          {{ t('admin.workbenchSettings.searchProviders.enabled') }}
        </label>
        <Toggle id="workbench-search-enabled" v-model="enabled" :disabled="!provider" :aria-label="t('admin.workbenchSettings.searchProviders.enabled')" />
      </div>

      <!-- 供应商、密钥与计费网格 -->
      <div class="grid items-start gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <div class="min-w-0">
          <label for="workbench-search-provider" class="input-label mb-1.5 block">{{ t('admin.workbenchSettings.searchProviders.provider') }}</label>
          <Select id="workbench-search-provider" :model-value="provider" :options="providers" :aria-label="t('admin.workbenchSettings.searchProviders.provider')" :disabled="busy || !saved" @update:model-value="selectProvider" />
        </div>
        <Input v-if="provider" id="workbench-search-key" v-model="apiKey" type="password" autocomplete="new-password" :maxlength="1024" :label="t('admin.workbenchSettings.searchProviders.key')" :placeholder="keyCanBeKept ? t('admin.workbenchSettings.searchProviders.keepKey') : undefined" />
        <Input
          v-if="provider"
          id="workbench-search-price"
          v-model="priceInput"
          type="number"
          min="0"
          step="any"
          :label="t('admin.workbenchSettings.searchProviders.price')"
          :hint="t('admin.workbenchSettings.searchProviders.priceHint')"
          :error="priceInput && price === undefined ? t('admin.workbenchSettings.searchProviders.invalidPrice') : undefined"
        />
      </div>

      <p v-if="saved?.enabled && saved.api_key_configured && !saved.ready" class="rounded-xl border border-amber-300/70 bg-amber-50/80 px-4 py-3 text-sm text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-300">
        {{ t('admin.workbenchSettings.searchProviders.keyUnreadable') }}
      </p>

      <div class="flex flex-wrap items-center gap-3">
        <button type="button" class="btn btn-primary btn-sm" :disabled="!canSave" @click="save">{{ t('common.save') }}</button>
      </div>

      <!-- 在线检索连通性测试区 -->
      <div v-if="saved?.api_key_configured && !dirty" class="rounded-2xl border border-gray-200/80 bg-[#fafbfe] p-4 dark:border-white/[0.06] dark:bg-[#191a28]">
        <div class="flex flex-wrap items-end gap-3">
          <div class="min-w-44 flex-1">
            <Input id="workbench-search-query" v-model="query" :maxlength="128" :label="t('admin.workbenchSettings.searchProviders.testQuery')" :placeholder="t('admin.workbenchSettings.searchProviders.sampleQuery')" @enter="runTest" />
          </div>
          <button type="button" class="btn btn-secondary btn-sm shrink-0" :disabled="busy" @click="runTest">{{ t('admin.workbenchSettings.searchProviders.test') }}</button>
        </div>
        <p v-if="result" role="status" class="mt-3 text-xs font-medium text-gray-600 dark:text-dark-300">{{ t('admin.workbenchSettings.searchProviders.result', { count: result.results.length }) }}</p>
        <ul v-if="result?.results.length" class="mt-3 space-y-2.5 text-sm">
          <li v-for="(source, index) in result.results" :key="index" class="break-words rounded-xl border border-gray-200/75 bg-white p-3 dark:border-white/[0.06] dark:bg-[#131420]">
            <a v-if="safeLink(source.url)" :href="safeLink(source.url)" target="_blank" rel="noopener noreferrer" class="font-medium text-primary-600 hover:underline dark:text-primary-400">{{ source.title || source.url }}</a>
            <span v-else class="font-medium text-gray-900 dark:text-white">{{ source.title }}</span>
            <p v-if="source.snippet" class="mt-1 text-xs leading-5 text-gray-500 dark:text-dark-400">{{ source.snippet }}</p>
          </li>
        </ul>
      </div>
    </fieldset>
    <p v-if="error" role="alert" class="mt-3 break-words text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    <TotpStepUpDialog :controller="stepUp" />
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { getWorkbenchSearchConfig, testWorkbenchSearch, updateWorkbenchSearchConfig, type WorkbenchSearchConfig, type WorkbenchSearchProvider, type WorkbenchSearchTestResult } from '@/api/admin/workbench'
import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason, useStepUp } from '@/composables/useStepUp'
import { sanitizeUrl } from '@/utils/url'
import { useAppStore } from '@/stores'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'

const emit = defineEmits<{ configured: [configured: boolean | undefined] }>()
const { t } = useI18n()
const app = useAppStore()
const stepUp = useStepUp()
const providers = computed(() => [
  { value: '', label: t('admin.workbenchSettings.searchProviders.none') },
  { value: 'deepseek', label: 'DeepSeek' },
  { value: 'brave', label: 'Brave' },
  { value: 'tavily', label: 'Tavily' },
  { value: 'exa', label: 'Exa' },
])
const saved = ref<WorkbenchSearchConfig>()
const provider = ref<WorkbenchSearchProvider>('')
const enabled = ref(false)
const apiKey = ref('')
const priceInput = ref('0')
const query = ref('')
const result = ref<WorkbenchSearchTestResult>()
const error = ref('')
const busy = ref(false)
let disposed = false

const searchErrorLabels: Readonly<Record<string, string>> = {
  SEARCH_API_KEY_UNUSABLE: 'keyUnreadable',
  SEARCH_PROVIDER_AUTH_FAILED: 'authFailed',
  SEARCH_PROVIDER_QUOTA_EXCEEDED: 'quotaExceeded',
  SEARCH_PROVIDER_RATE_LIMITED: 'rateLimited',
  SEARCH_PROVIDER_UNAVAILABLE: 'providerUnavailable',
  SEARCH_TIMEOUT: 'timedOut',
}

const keyCanBeKept = computed(() =>
  saved.value?.api_key_configured && (!saved.value.enabled || saved.value.ready) && provider.value === saved.value.provider,
)

// Shift the decimal exponent through the form boundary without multiplying a binary float.
function shiftPrice(amount: number, places: number) {
  const [mantissa, exponent] = amount.toExponential().split('e')
  return Number(`${mantissa}e${Number(exponent) + places}`)
}

const price = computed(() => {
  if (!priceInput.value.trim()) return undefined
  const perThousand = Number(priceInput.value)
  if (!Number.isFinite(perThousand) || perThousand < 0) return undefined
  const stored = saved.value?.price_usd ?? 0
  if (perThousand === shiftPrice(stored, 3)) return stored
  return shiftPrice(perThousand, -3)
})
const dirty = computed(() =>
  enabled.value !== saved.value?.enabled || provider.value !== saved.value?.provider ||
  !!apiKey.value.trim() || price.value !== saved.value?.price_usd,
)
const canSave = computed(() =>
  !!saved.value && !busy.value && dirty.value &&
  (!provider.value || price.value !== undefined) &&
  (!enabled.value || (!!provider.value && (keyCanBeKept.value || !!apiKey.value.trim()))),
)

function selectProvider(value: unknown) {
  if (value === '' || value === 'deepseek' || value === 'brave' || value === 'tavily' || value === 'exa') {
    provider.value = value
    if (!value) enabled.value = false
    apiKey.value = ''
    result.value = undefined
    error.value = ''
  }
}

function apply(config: WorkbenchSearchConfig) {
  saved.value = config
  provider.value = config.provider
  enabled.value = config.enabled
  apiKey.value = ''
  priceInput.value = String(shiftPrice(config.price_usd ?? 0, 3))
  result.value = undefined
  emit('configured', config.ready)
}

function reportError(cause: unknown) {
  if (disposed || isStepUpCancelled(cause)) return
  if (isStepUpBlocked(cause)) {
    error.value = t(stepUpBlockReason(cause) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN' ? 'stepUp.adminApiKeyForbidden' : 'stepUp.notEnabled')
    return
  }
  const failure = cause as { reason?: string; message?: string } | undefined
  const label = failure?.reason && Object.prototype.hasOwnProperty.call(searchErrorLabels, failure.reason)
    ? searchErrorLabels[failure.reason]
    : undefined
  error.value = label ? t(`admin.workbenchSettings.searchProviders.${label}`) : failure?.message || t('errors.networkError')
}

async function load() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const config = await getWorkbenchSearchConfig()
    if (!disposed) apply(config)
  } catch (cause) {
    if (!disposed) {
      saved.value = undefined
      emit('configured', undefined)
      reportError(cause)
    }
  } finally { busy.value = false }
}

async function save() {
  if (!canSave.value) return
  busy.value = true
  error.value = ''
  const key = apiKey.value.trim()
  const payload = {
    provider: provider.value,
    ...(provider.value && key ? { api_key: key } : {}),
    enabled: enabled.value,
    price_usd: price.value ?? saved.value?.price_usd ?? 0,
  }
  try {
    const config = await stepUp.run(() => updateWorkbenchSearchConfig(payload))
    if (!disposed) {
      apply(config)
      app.showSuccess(t('admin.workbenchSettings.searchProviders.saved'))
    }
  } catch (cause) { reportError(cause) }
  finally { busy.value = false }
}

async function runTest() {
  if (busy.value || dirty.value || !saved.value?.api_key_configured) return
  busy.value = true
  error.value = ''
  result.value = undefined
  try {
    const text = query.value.trim() || t('admin.workbenchSettings.searchProviders.sampleQuery')
    const response = await stepUp.run(() => testWorkbenchSearch(text))
    if (!disposed) result.value = response
  } catch (cause) { reportError(cause) }
  finally { busy.value = false }
}

function safeLink(raw: string) {
  const href = sanitizeUrl(raw)
  if (!href) return ''
  const url = new URL(href, window.location.origin)
  return url.username || url.password ? '' : href
}

onMounted(load)
onBeforeUnmount(() => { disposed = true })
</script>
