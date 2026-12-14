<template>
    <div class="space-y-6">
      <!-- 吸顶分区快捷导航条：一键定位五大配置区块 -->
      <nav class="wb-settings-nav" aria-label="工作台配置分区">
        <div class="wb-settings-pills">
          <a href="#wb-sec-access" class="wb-settings-pill">{{ t('admin.workbench.settingsNav.access') }}</a>
          <a href="#wb-sec-models" class="wb-settings-pill">{{ t('admin.workbench.settingsNav.models') }}</a>
          <a href="#wb-sec-images" class="wb-settings-pill">{{ t('admin.workbench.settingsNav.images') }}</a>
          <a href="#workbench-search" class="wb-settings-pill">{{ t('admin.workbench.settingsNav.search') }}</a>
          <a href="#wb-sec-storage" class="wb-settings-pill">{{ t('admin.workbench.settingsNav.storage') }}</a>
          <a href="#wb-sec-extensions" class="wb-settings-pill">{{ t('admin.workbench.settingsNav.extensions') }}</a>
        </div>
        <button type="button" class="btn btn-secondary btn-sm shrink-0" :disabled="busy || profileBusy" @click="load">
          {{ t('common.refresh') }}
        </button>
      </nav>

      <form class="space-y-6" @submit.prevent="save">
        <section id="wb-sec-access" class="card scroll-mt-24 p-5 sm:p-6" data-testid="workbench-access-settings" :aria-busy="busy">
          <div class="mb-5 flex flex-wrap items-start justify-between gap-3">
            <div>
              <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t(prefix + 'accessTitle') }}</h2>
              <p class="mt-1 text-sm leading-6 text-gray-500 dark:text-dark-400">{{ t(prefix + 'accessHint') }}</p>
            </div>
          </div>
          <p v-if="!config && busy" role="status" class="text-sm text-gray-500 dark:text-dark-400">{{ t('common.loading') }}</p>
          <p v-if="!config && error" role="alert" class="break-words text-sm text-red-600 dark:text-red-400">{{ error }}</p>
          <div v-if="config?.chat_enabled && !config.browser_native_enabled" class="mb-4 rounded-xl border border-amber-300 bg-amber-50 p-4 dark:border-amber-700 dark:bg-amber-950/30" role="alert">
            <p class="text-sm text-amber-900 dark:text-amber-100">{{ t(prefix + 'browserNativeRequired') }}</p>
            <div class="mt-3 flex flex-wrap gap-2">
              <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="setFeature('browser_native_enabled', true)">{{ t(prefix + 'enableBrowserNative') }}</button>
              <button type="button" class="btn btn-ghost btn-sm" :disabled="busy" @click="setFeature('chat_enabled', false)">{{ t(prefix + 'disableChatAssistant') }}</button>
            </div>
          </div>
          <fieldset v-if="config" class="min-w-0 space-y-5" :disabled="busy">
            <!-- 对话助手总开关跨两列置顶，下方 4 项子能力呈对称 2×2 网格，消除 5 卡片孤岛缺口 -->
            <div class="grid gap-3 sm:grid-cols-2">
              <div
                v-for="feature in features"
                :key="feature.key"
                class="flex items-start justify-between gap-3 rounded-xl border p-4 transition-colors"
                :class="[
                  feature.key === 'chat_enabled' ? 'sm:col-span-2 bg-[#f8faff] border-blue-200/70 dark:bg-[#1b1f33] dark:border-blue-500/25' : 'border-gray-200/90 bg-white/60 dark:border-dark-700 dark:bg-[#191a28]',
                ]"
              >
                <div>
                  <label :for="feature.key" class="text-sm font-medium text-gray-900 dark:text-white">{{ t(prefix + feature.label) }}</label>
                  <p :id="feature.key + '-hint'" class="mt-1 text-xs leading-5 text-gray-500 dark:text-dark-400">{{ t(prefix + feature.hint) }}</p>
                  <div v-if="feature.key === 'search_enabled'" class="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
                    <span
                      v-if="searchConfigured !== undefined"
                      class="font-medium"
                      :class="searchConfigured ? 'text-green-700 dark:text-green-400' : 'text-amber-700 dark:text-amber-300'"
                      role="status"
                    >{{ t(prefix + (searchConfigured ? 'searchProviders.configured' : 'searchProviders.unconfigured')) }}</span>
                    <a href="#workbench-search" class="font-medium text-primary-600 hover:underline dark:text-primary-400">{{ t(prefix + 'searchProviders.configure') }}</a>
                  </div>
                </div>
                <Toggle
                  :id="feature.key"
                  :model-value="!!config[feature.key]"
                  :aria-label="t(prefix + feature.label)"
                  :aria-describedby="feature.key + '-hint'"
                  @update:model-value="setFeature(feature.key, $event)"
                />
              </div>
            </div>
            <p v-if="featureNotice" role="status" class="text-sm text-gray-600 dark:text-dark-300">{{ featureNotice }}</p>
            <div class="grid gap-4 sm:grid-cols-2">
              <div class="min-w-0">
                <label for="workbench-agent-group" class="input-label">{{ t(prefix + 'agentGroup') }}</label>
                <Select
                  id="workbench-agent-group"
                  :model-value="config.agent_group_id"
                  :options="groupOptions"
                  :searchable="groupOptions.length > 6"
                  :aria-label="t(prefix + 'agentGroup')"
                  aria-describedby="workbench-agent-group-hint"
                  :disabled="busy"
                  @update:model-value="config.agent_group_id = Number($event) || 0"
                />
                <p id="workbench-agent-group-hint" class="mt-2 text-xs leading-5 text-gray-500 dark:text-dark-400">{{ t(prefix + 'agentGroupHint') }}</p>
              </div>
              <div class="min-w-0">
                <label for="workbench-default-model" class="input-label">{{ t(prefix + 'defaultModel') }}</label>
                <Select
                  id="workbench-default-model"
                  :model-value="config.default_model_id"
                  :options="modelOptions"
                  :aria-label="t(prefix + 'defaultModel')"
                  :placeholder="t(prefix + 'selectDefaultModel')"
                  :disabled="busy || (modelOptions.length === 1 && !config.default_model_id)"
                  @update:model-value="config.default_model_id = String($event ?? '')"
                />
              </div>
            </div>
            <details v-if="config.browser_native_enabled" class="rounded-2xl border border-gray-200/85 bg-[#fafbfe] dark:border-white/[0.07] dark:bg-[#191a28]">
              <summary class="cursor-pointer select-none px-4 py-3 text-sm font-medium text-gray-900 dark:text-white">{{ t(prefix + 'browserRunBudgetTitle') }}</summary>
              <div class="space-y-4 border-t border-gray-200/70 p-4 dark:border-white/[0.06]">
                <div class="max-w-sm">
                  <label for="workbench-browser-run-limit-mode" class="input-label">{{ t(prefix + 'browserRunLimitMode') }}</label>
                  <Select
                    id="workbench-browser-run-limit-mode"
                    :model-value="config.browser_run_limit_mode"
                    :options="browserRunLimitModeOptions"
                    :aria-label="t(prefix + 'browserRunLimitMode')"
                    :searchable="false"
                    :disabled="busy"
                    @update:model-value="setBrowserRunLimitMode"
                  />
                </div>
                <p v-if="config.browser_run_limit_mode !== 'capped'" class="text-xs leading-5 text-gray-500 dark:text-dark-400">
                  {{ t(prefix + 'browserRunLimitUnlimitedHint') }}
                </p>
                <div v-else class="grid gap-4 sm:grid-cols-2">
                  <div>
                    <label for="workbench-browser-model-calls" class="input-label">{{ t(prefix + 'browserMaxModelCalls') }}</label>
                    <input id="workbench-browser-model-calls" v-model.number="config.browser_max_model_calls" type="number" class="input max-w-56" min="1" :max="maxBrowserModelCalls" step="1" required />
                    <p class="mt-2 text-xs leading-5 text-gray-500 dark:text-dark-400">{{ t(prefix + 'browserMaxModelCallsHint', { max: maxBrowserModelCalls, default: defaultBrowserMaxModelCalls }) }}</p>
                  </div>
                  <div>
                    <label for="workbench-browser-tool-calls" class="input-label">{{ t(prefix + 'browserMaxToolCalls') }}</label>
                    <input id="workbench-browser-tool-calls" v-model.number="config.browser_max_tool_calls" type="number" class="input max-w-56" min="1" :max="maxBrowserToolCalls" step="1" required />
                    <p class="mt-2 text-xs leading-5 text-gray-500 dark:text-dark-400">{{ t(prefix + 'browserMaxToolCallsHint', { max: maxBrowserToolCalls, default: defaultBrowserMaxToolCalls }) }}</p>
                  </div>
                </div>
              </div>
            </details>
          </fieldset>
        </section>

        <section v-if="config" id="wb-sec-models" class="card scroll-mt-24" aria-labelledby="workbench-models-title">
          <fieldset class="min-w-0" :disabled="busy">
            <div class="space-y-4 p-5 sm:p-6">
              <div>
                <h2 id="workbench-models-title" class="text-base font-semibold text-gray-900 dark:text-white">{{ t(prefix + 'modelsTitle') }}</h2>
                <p class="mt-1 text-sm leading-6 text-gray-500 dark:text-dark-400">{{ t(prefix + 'modelsHint') }}</p>
              </div>
              <details class="rounded-2xl border border-gray-200/85 bg-[#fafbfe] dark:border-white/[0.07] dark:bg-[#191a28]" :open="config.output_limit_mode === 'custom' ? true : undefined">
                <summary class="cursor-pointer select-none px-4 py-3 text-sm font-medium text-gray-900 dark:text-white">
                  {{ t(prefix + (config.output_limit_mode === 'custom' ? 'customOutputSummary' : 'providerOutputSummary')) }}
                </summary>
                <div class="space-y-3 border-t border-gray-200/70 p-4 dark:border-white/[0.06]">
                  <div class="max-w-sm">
                    <label for="workbench-output-mode" class="input-label">{{ t(prefix + 'outputMode') }}</label>
                    <Select
                      id="workbench-output-mode"
                      :model-value="config.output_limit_mode"
                      :options="outputModeOptions"
                      :aria-label="t(prefix + 'outputMode')"
                      :searchable="false"
                      :disabled="busy"
                      @update:model-value="setOutputMode"
                    />
                  </div>
                  <div v-if="config.output_limit_mode === 'custom'">
                    <label for="workbench-global-output-tokens" class="input-label">{{ t(prefix + 'globalOutput') }}</label>
                    <input
                      id="workbench-global-output-tokens"
                      v-model="globalOutputDraft"
                      type="number"
                      class="input max-w-56"
                      :min="globalOutputMin"
                      :max="globalOutputMax"
                      :aria-invalid="globalOutput === undefined"
                      aria-describedby="workbench-global-output-hint workbench-global-output-range"
                      step="1"
                      required
                    />
                    <p id="workbench-global-output-range" class="mt-2 text-xs leading-5 text-gray-500 dark:text-dark-400">{{ t(prefix + 'globalOutputRange', globalOutputRange) }}</p>
                  </div>
                  <p id="workbench-global-output-hint" class="text-xs leading-5 text-gray-500 dark:text-dark-400">
                    {{ t(prefix + (config.output_limit_mode === 'custom' ? 'globalOutputHint' : 'providerOutputHint')) }}
                  </p>
                </div>
              </details>
              <div v-if="profileStatus !== 'ready'">
                <p role="status" class="text-xs leading-5 text-gray-500 dark:text-dark-400">{{ t(prefix + (profileStatus === 'failed' ? 'profilesFailed' : 'profilesLoading')) }}</p>
                <button v-if="profileStatus === 'failed'" type="button" class="btn btn-secondary btn-sm mt-2" :disabled="busy" @click="loadProfiles">{{ t(prefix + 'retryProfiles') }}</button>
              </div>
              <WorkbenchProfileCatalogSettings
                v-if="profileCatalog?.catalog"
                :catalog="profileCatalog.catalog"
                :disabled="busy || profileStatus !== 'ready'"
                :step-up="stepUp"
                @busy-change="profileBusy = $event"
                @updated="applyProfiles"
              />
              <div class="flex min-w-0 flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-end">
                <div class="min-w-0 flex-1">
                  <label for="workbench-model-picker" class="input-label">{{ t(prefix + 'modelPicker') }}</label>
                  <Select
                    id="workbench-model-picker"
                    :model-value="modelToAdd"
                    :options="catalogOptions"
                    :placeholder="t(prefix + 'modelPickerPlaceholder')"
                    :aria-label="t(prefix + 'modelPicker')"
                    :searchable="true"
                    :loading="catalogStatus === 'loading'"
                    :disabled="busy || !catalogOptions.length || config.models.length >= maxModels"
                    @update:model-value="modelToAdd = typeof $event === 'string' ? $event : ''"
                  />
                </div>
                <button type="button" class="btn btn-secondary shrink-0" :disabled="!canAddModel" @click="addModel">
                  {{ t(prefix + 'addModel') }}
                </button>
                <button type="button" class="btn btn-secondary shrink-0" :disabled="!selectedGroup || catalogStatus === 'loading'" @click="loadModelCatalog()">
                  {{ t(prefix + 'refreshModels') }}
                </button>
              </div>
              <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
                <p v-if="catalogMessage" class="text-xs leading-5 text-gray-500 dark:text-dark-400" role="status">{{ catalogMessage }}</p>
                <button type="button" class="text-xs font-medium text-primary-600 hover:underline disabled:text-gray-400 dark:text-primary-400" :disabled="config.models.length >= maxModels" @click="config.models.push({ id: '' })">
                  {{ t(prefix + 'addModelManually') }}
                </button>
              </div>
            </div>
            <p v-if="!config.models.length" class="px-5 pb-5 text-sm text-gray-500 dark:text-dark-400 sm:px-6 sm:pb-6">{{ t(prefix + 'noModels') }}</p>
            <div class="pb-3">
              <WorkbenchModelSettingsCard
                v-for="(model, index) in config.models"
                :key="index"
                v-model="config.models[index]"
                :index="index"
                :profiles="profileCatalog?.profiles"
                :global-max-output-tokens="globalOutput"
                :max-output-tokens="maxOutputTokens"
                :model-option="catalogById.get(model.id.trim())"
                :unavailable="catalogStatus === 'ready' && !!model.id.trim() && !catalogById.has(model.id.trim())"
                :disabled="busy"
                @remove="removeModel(index)"
              />
            </div>
          </fieldset>
        </section>

        <WorkbenchImageSettingsSection
          v-if="config"
          :enabled="!!config.image_enabled"
          :group-id="selectedGroup?.id"
          :models="config.image_models ?? []"
          :default-model-id="config.default_image_model_id ?? ''"
          :disabled="busy"
          @update:models="config.image_models = $event"
          @update:default-model-id="config.default_image_model_id = $event"
        />

        <div v-if="config" class="card space-y-3 p-5 sm:p-6">
          <p v-if="error || (validation && !(config?.chat_enabled && !config.browser_native_enabled))" class="break-words text-sm text-red-600 dark:text-red-400" :role="error ? 'alert' : 'status'">{{ error || validation }}</p>
          <button type="submit" data-testid="workbench-access-save" class="btn btn-primary btn-sm" :disabled="busy || profileBusy || !!validation">
            {{ busy ? t('common.saving') : t('common.save') }}
          </button>
        </div>
      </form>

      <WorkbenchSearchSettings @configured="searchConfigured = $event" />
      <div id="wb-sec-storage" class="scroll-mt-24">
        <OfficeStorageSettings />
      </div>
      <div id="wb-sec-extensions" class="scroll-mt-24 space-y-6">
        <WorkbenchExtensionSettings :step-up="stepUp" />

        <section class="card p-5 sm:p-6">
          <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t(prefix + 'routingTitle') }}</h2>
          <p class="mt-1 text-sm leading-6 text-gray-500 dark:text-dark-400">{{ t(prefix + 'routingHint') }}</p>
          <div class="mt-4 flex flex-wrap gap-3">
            <router-link to="/admin/groups" class="btn btn-secondary btn-sm">{{ t(prefix + 'manageGroups') }}</router-link>
            <router-link to="/admin/accounts" class="btn btn-secondary btn-sm">{{ t(prefix + 'manageAccounts') }}</router-link>
            <router-link to="/admin/channels" class="btn btn-secondary btn-sm">{{ t(prefix + 'manageChannels') }}</router-link>
          </div>
        </section>
      </div>
      <TotpStepUpDialog :controller="stepUp" />
    </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api'
import { getWorkbenchConfig, getWorkbenchModelOptions, getWorkbenchModelProfiles, updateWorkbenchConfig, type WorkbenchConfig, type WorkbenchModelConfig, type WorkbenchModelOption, type WorkbenchModelProfileCatalog } from '@/api/admin/workbench'
import { getCachedAdminGroups } from '@/stores/metadataCache'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import OfficeStorageSettings from '@/components/admin/workbench/OfficeStorageSettings.vue'
import WorkbenchExtensionSettings from '@/components/admin/workbench/WorkbenchExtensionSettings.vue'
import WorkbenchImageSettingsSection from '@/components/admin/workbench/WorkbenchImageSettingsSection.vue'
import WorkbenchSearchSettings from '@/components/admin/workbench/WorkbenchSearchSettings.vue'
import WorkbenchModelSettingsCard from '@/components/admin/workbench/WorkbenchModelSettingsCard.vue'
import WorkbenchProfileCatalogSettings from '@/components/admin/workbench/WorkbenchProfileCatalogSettings.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason, useStepUp } from '@/composables/useStepUp'
import { useAppStore } from '@/stores'
import type { AdminGroup } from '@/types'
import {
  defaultBrowserMaxModelCalls,
  defaultBrowserMaxToolCalls,
  defaultBrowserRunLimitMode,
  maxBrowserModelCalls,
  maxBrowserToolCalls,
} from '@/workbench-native/runLimits'

const prefix = 'admin.workbenchSettings.'
const maxModels = 128
const maxOutputTokens = 2_000_000
const features = [
  { key: 'chat_enabled', label: 'chatEnabled', hint: 'chatHint' },
  { key: 'browser_native_enabled', label: 'browserNativeEnabled', hint: 'browserNativeHint' },
  { key: 'search_enabled', label: 'searchEnabled', hint: 'searchHint' },
  { key: 'image_enabled', label: 'imageEnabled', hint: 'imageHint' },
  { key: 'files_enabled', label: 'filesEnabled', hint: 'filesHint' },
  { key: 'office_enabled', label: 'officeEnabled', hint: 'officeHint' },
] as const
type FeatureKey = typeof features[number]['key']

const { t, n } = useI18n()
const app = useAppStore()
const stepUp = useStepUp()
const config = ref<WorkbenchConfig>()
const globalOutputDraft = ref<number | ''>('')
const groups = ref<AdminGroup[]>([])
const busy = ref(false)
const error = ref('')
const featureNotice = ref('')
const searchConfigured = ref<boolean>()
const modelCatalog = ref<WorkbenchModelOption[]>([])
const catalogStatus = ref<'idle' | 'loading' | 'ready' | 'failed'>('idle')
const modelToAdd = ref('')
const profileCatalog = ref<WorkbenchModelProfileCatalog>()
const profileStatus = ref<'idle' | 'loading' | 'ready' | 'failed'>('idle')
const profileBusy = ref(false)
let catalogRequest: AbortController | undefined
let disposed = false

const globalOutputMin = computed(() => profileCatalog.value?.deployment_max_output_tokens_min ?? 128)
const globalOutputMax = computed(() => profileCatalog.value?.deployment_max_output_tokens_max ?? 32768)
const globalOutputRange = computed(() => ({ min: n(globalOutputMin.value), max: n(globalOutputMax.value) }))
const outputModeOptions = computed(() => [
  { value: 'provider', label: t(prefix + 'providerOutputMode') },
  { value: 'custom', label: t(prefix + 'customOutputMode') },
])
const browserRunLimitModeOptions = computed(() => [
  { value: 'unlimited', label: t(prefix + 'browserRunLimitModeUnlimited') },
  { value: 'capped', label: t(prefix + 'browserRunLimitModeCapped') },
])
function setBrowserRunLimitMode(value: string | number | boolean | null) {
  if (!config.value || (value !== 'unlimited' && value !== 'capped')) return
  config.value.browser_run_limit_mode = value
}
const globalOutput = computed(() => {
  if (config.value?.output_limit_mode === 'provider') return 0
  const value = globalOutputDraft.value
  if (typeof value === 'number' && Number.isInteger(value) && value >= globalOutputMin.value && value <= globalOutputMax.value) {
    return value
  }
  return undefined
})

function setOutputMode(value: string | number | boolean | null) {
  if (!config.value || (value !== 'provider' && value !== 'custom')) return
  config.value.output_limit_mode = value
  if (value === 'custom' && !globalOutputDraft.value) globalOutputDraft.value = 8192
}

const eligibleGroups = computed(() => groups.value.filter(group =>
  group.status === 'active' &&
  group.subscription_type === 'standard' &&
  (group.platform === 'openai' || group.platform === 'composite'),
))
const selectedGroup = computed(() => eligibleGroups.value.find(group => group.id === config.value?.agent_group_id))
const groupOptions = computed(() => {
  const id = config.value?.agent_group_id ?? 0
  return [
    { value: 0, label: t(prefix + 'agentGroupUnconfigured') },
    ...(id > 0 && !selectedGroup.value
      ? [{ value: id, label: t(prefix + 'agentGroupUnavailable', { id }), disabled: true }]
      : []),
    ...eligibleGroups.value.map(group => ({ value: group.id, label: group.name })),
  ]
})
const modelOptions = computed(() => {
  const names = new Map<string, string>()
  for (const model of config.value?.models ?? []) {
    const id = model.id.trim()
    if (id && !names.has(id)) names.set(id, model.display_name?.trim() || id)
  }
  return [
    { value: '', label: t(prefix + 'selectDefaultModel') },
    ...Array.from(names, ([value, label]) => ({ value, label })),
  ]
})
const catalogById = computed(() => new Map(modelCatalog.value.map(model => [model.id, model])))
const catalogOptions = computed(() => {
  const ids = new Set(config.value?.models.map(model => model.id.trim()))
  return modelCatalog.value.filter(model => !ids.has(model.id)).map(model => ({ value: model.id, label: model.id }))
})
const canAddModel = computed(() => Boolean(config.value && config.value.models.length < maxModels &&
  catalogOptions.value.some(option => option.value === modelToAdd.value)))
const catalogMessage = computed(() => {
  if (catalogStatus.value === 'idle') return t(prefix + 'catalogChooseGroup')
  if (catalogStatus.value === 'loading') return t(prefix + 'catalogLoading')
  if (catalogStatus.value === 'failed') return t(prefix + 'catalogFailed')
  if (!catalogOptions.value.length) return t(prefix + 'catalogEmpty')
  return ''
})
const validation = computed(() => {
  const value = config.value
  if (!value) return ''
  if (globalOutput.value === undefined) return t(prefix + 'globalOutputInvalid', globalOutputRange.value)
  if (value.browser_run_limit_mode === 'capped') {
    const modelCalls = value.browser_max_model_calls ?? defaultBrowserMaxModelCalls
    const toolCalls = value.browser_max_tool_calls ?? defaultBrowserMaxToolCalls
    if (!Number.isInteger(modelCalls) || modelCalls < 1 || modelCalls > maxBrowserModelCalls ||
        !Number.isInteger(toolCalls) || toolCalls < 1 || toolCalls > maxBrowserToolCalls) {
      return t(prefix + 'browserRunBudgetInvalid', { maxModel: maxBrowserModelCalls, maxTool: maxBrowserToolCalls })
    }
  }
  if (value.chat_enabled && !value.browser_native_enabled) return t(prefix + 'browserNativeRequired')
  if (value.search_enabled && !value.chat_enabled) return t(prefix + 'searchNeedsChat')
  if (value.image_enabled && (!value.chat_enabled || !value.browser_native_enabled)) return t(prefix + 'imageNeedsChat')
  if (value.office_enabled && (!value.chat_enabled || (!value.browser_native_enabled && !value.files_enabled))) return t(prefix + 'officeNeedsChatFiles')
  const ids = value.models.map(model => model.id.trim())
  if (ids.some(id => !id) || new Set(ids).size !== ids.length) return t(prefix + 'uniqueModels')
  if (value.chat_enabled && !selectedGroup.value) return t(prefix + 'agentGroupRequired')
  if ((value.chat_enabled || value.default_model_id) && !ids.includes(value.default_model_id)) return t(prefix + 'defaultRequired')
  const imageIds = (value.image_models ?? []).map(model => model.id.trim())
  if (imageIds.some(id => !id) || new Set(imageIds).size !== imageIds.length) return t(prefix + 'uniqueModels')
  if (value.image_enabled && (!imageIds.length || (value.default_image_model_id && !imageIds.includes(value.default_image_model_id)))) {
    return t(prefix + 'imageDefaultRequired')
  }
  if (value.models.some(model => {
    const output = Number(model.default_max_output_tokens ?? 0)
    return !Number.isInteger(output) || output < 0 || output > maxOutputTokens
  })) return t(prefix + 'outputTokensInvalid', { max: maxOutputTokens })
  return ''
})

function setFeature(key: FeatureKey, enabled: boolean) {
  const value = config.value
  if (!value) return
  featureNotice.value = ''
  value[key] = enabled
  if (key === 'chat_enabled' && !enabled) {
    value.browser_native_enabled = false
    value.search_enabled = false
    value.image_enabled = false
    value.office_enabled = false
  }
  if (key === 'browser_native_enabled' && !enabled) {
    if (value.chat_enabled || value.search_enabled || value.image_enabled || value.office_enabled) {
      featureNotice.value = t(prefix + 'browserNativeDisabledNotice')
    }
    value.chat_enabled = false
    value.search_enabled = false
    value.image_enabled = false
    value.office_enabled = false
  }
  if (key === 'files_enabled' && !enabled && !value.browser_native_enabled) value.office_enabled = false
  if (key === 'chat_enabled' && enabled) value.browser_native_enabled = true
  if ((key === 'search_enabled' || key === 'image_enabled' || key === 'office_enabled' || key === 'browser_native_enabled') && enabled) {
    value.chat_enabled = true
    value.browser_native_enabled = true
  }
}

async function loadProfiles() {
  if (profileStatus.value === 'loading' || disposed) return
  profileStatus.value = 'loading'
  try {
    const catalog = await getWorkbenchModelProfiles()
    if (disposed) return
    profileCatalog.value = catalog
    profileStatus.value = 'ready'
  } catch {
    if (!disposed) profileStatus.value = 'failed'
  }
}

function applyProfiles(catalog: WorkbenchModelProfileCatalog) {
  if (disposed) return
  profileCatalog.value = catalog
  profileStatus.value = 'ready'
  void loadModelCatalog()
}

async function loadModelCatalog(groupId = selectedGroup.value?.id) {
  catalogRequest?.abort()
  modelCatalog.value = []
  modelToAdd.value = ''
  if (!groupId) {
    catalogStatus.value = 'idle'
    return
  }
  catalogStatus.value = 'loading'
  const request = new AbortController()
  catalogRequest = request
  try {
    const models = await getWorkbenchModelOptions(groupId, request.signal)
    if (request.signal.aborted) return
    modelCatalog.value = models
    catalogStatus.value = 'ready'
  } catch {
    if (!request.signal.aborted) catalogStatus.value = 'failed'
  }
}

function addModel() {
  if (!config.value || !canAddModel.value) return
  config.value.models.push({ id: modelToAdd.value })
  modelToAdd.value = ''
}

function showError(cause: unknown) {
  if (disposed || isStepUpCancelled(cause)) return
  if (isStepUpBlocked(cause)) {
    error.value = t(stepUpBlockReason(cause) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN' ? 'stepUp.adminApiKeyForbidden' : 'stepUp.notEnabled')
  } else {
    const failure = cause as { reason?: string; code?: string | number; message?: string; metadata?: { model_id?: string; field?: string } } | undefined
    const reason = failure?.reason || failure?.code
    if (reason === 'WORKBENCH_BROWSER_NATIVE_REQUIRED') {
      error.value = t(prefix + 'browserNativeRequired')
    } else if (reason === 'WORKBENCH_OUTPUT_LIMIT_INVALID') {
      error.value = t(prefix + 'globalOutputInvalid', globalOutputRange.value)
    } else if (reason === 'WORKBENCH_PROFILE_CATALOG_CHANGED') {
      error.value = t(prefix + 'profileCatalog.changed')
    } else if (reason === 'WORKBENCH_MODEL_UNAVAILABLE') {
      error.value = t(prefix + 'saveModelUnavailable')
    } else if (reason === 'WORKBENCH_IMAGE_GROUP_NOT_ALLOWED') {
      error.value = t(prefix + 'imageSaveGroupError')
    } else if (reason === 'WORKBENCH_IMAGE_MODEL_UNAVAILABLE') {
      error.value = t(prefix + 'imageSaveModelUnavailable')
    } else if (reason === 'WORKBENCH_PROFILE_INVALID') {
      const id = failure?.metadata?.model_id
      if (!id) error.value = t(prefix + 'saveProfileInvalid')
      else error.value = t(prefix + (failure?.metadata?.field === 'profile_overrides.context_window' ? 'saveProfileContextInvalid' : 'saveProfileInvalidModel'), { id })
    } else {
      error.value = failure?.message || t('errors.networkError')
    }
  }
}

function apply(value: WorkbenchConfig) {
  config.value = {
    ...value,
    image_enabled: Boolean(value.image_enabled),
    output_limit_mode: value.output_limit_mode ?? (value.max_output_tokens > 0 ? 'custom' : 'provider'),
    browser_run_limit_mode: value.browser_run_limit_mode === 'capped' ? 'capped' : defaultBrowserRunLimitMode,
    browser_max_model_calls: value.browser_max_model_calls || defaultBrowserMaxModelCalls,
    browser_max_tool_calls: value.browser_max_tool_calls || defaultBrowserMaxToolCalls,
    models: value.models ?? [],
  }
  globalOutputDraft.value = value.max_output_tokens || ''
}

function removeModel(index: number) {
  const current = config.value
  if (!current) return
  const [removed] = current.models.splice(index, 1)
  if (removed?.id.trim() === current.default_model_id) current.default_model_id = ''
}

async function load() {
  if (busy.value || profileBusy.value || disposed) return
  busy.value = true
  error.value = ''
  void loadProfiles()
  try {
    const [current, availableGroups] = await Promise.all([
      getWorkbenchConfig(),
      getCachedAdminGroups({ fetcher: () => adminAPI.groups.getAll() }),
    ])
    if (disposed) return
    groups.value = availableGroups
    apply(current)
  } catch (cause) {
    config.value = undefined
    showError(cause)
  } finally {
    busy.value = false
  }
}

function normalizeModel(model: WorkbenchModelConfig): WorkbenchModelConfig {
  const overrides = model.profile_overrides
  const hasOverrides = overrides && Object.values(overrides).some(value => value !== undefined)
  return {
    id: model.id.trim(),
    display_name: model.display_name?.trim() || undefined,
    default_reasoning: model.default_reasoning?.trim() || undefined,
    default_max_output_tokens: Number(model.default_max_output_tokens) || undefined,
    ...(model.profile_id ? { profile_id: model.profile_id } : {}),
    ...(hasOverrides ? { profile_overrides: overrides } : {}),
  }
}

async function save() {
  const maxOutput = globalOutput.value
  if (!config.value || maxOutput === undefined || validation.value || busy.value || profileBusy.value) return
  const imageModels = (config.value.image_models ?? []).map(item => ({
    id: item.id.trim(),
    ...(item.display_name?.trim() ? { display_name: item.display_name.trim() } : {}),
    ...(item.profile_id ? { profile_id: item.profile_id } : {}),
    ...(item.profile_overrides ? { profile_overrides: item.profile_overrides } : {}),
  }))
  const defaultImageModelId = config.value.default_image_model_id?.trim() || undefined
  const payload: WorkbenchConfig = {
    ...config.value,
    image_enabled: Boolean(config.value.image_enabled),
    max_output_tokens: maxOutput,
    models: config.value.models.map(normalizeModel),
  }
  if (defaultImageModelId) payload.default_image_model_id = defaultImageModelId
  else delete payload.default_image_model_id
  if (imageModels.length) payload.image_models = imageModels
  else delete payload.image_models
  busy.value = true
  error.value = ''
  try {
    const saved = await stepUp.run(() => updateWorkbenchConfig(payload))
    if (disposed) return
    apply(saved)
    app.showSuccess(t(prefix + 'saved'))
    await app.fetchPublicSettings(true)
  } catch (cause) {
    showError(cause)
  } finally {
    busy.value = false
  }
}

onMounted(load)
watch(() => selectedGroup.value?.id, groupId => { void loadModelCatalog(groupId) })
onBeforeUnmount(() => {
  disposed = true
  catalogRequest?.abort()
})
</script>

<style scoped>
.wb-settings-nav {
  position: sticky;
  top: 64px;
  z-index: 25;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 14px;
  border: 1px solid #eceef4;
  border-radius: 14px;
  background: rgba(255, 255, 255, 0.92);
  backdrop-filter: blur(10px);
}

/* 桌面端顶部标题栏随页面滚走（position: static），吸顶分区条应贴近视口顶端而非悬空 64px 遮挡下方内容 */
@media (min-width: 1024px) {
  .wb-settings-nav {
    top: 14px;
  }
}

.dark .wb-settings-nav {
  border-color: #262638;
  background: rgba(21, 21, 32, 0.88);
}

.wb-settings-pills {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.wb-settings-pill {
  display: inline-flex;
  align-items: center;
  min-height: 30px;
  padding: 0 12px;
  border-radius: 9px;
  font-size: 13px;
  font-weight: 500;
  color: #5f6276;
  text-decoration: none;
  transition: background-color 150ms ease, color 150ms ease;
}

.wb-settings-pill:hover {
  background: #f4f6fa;
  color: #121537;
}

.dark .wb-settings-pill {
  color: #989cb0;
}

.dark .wb-settings-pill:hover {
  background: #262636;
  color: #fff;
}
</style>
