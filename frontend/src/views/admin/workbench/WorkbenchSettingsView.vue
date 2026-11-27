<template>
  <AppLayout>
    <div class="mx-auto max-w-5xl space-y-5">
      <h1 class="text-xl font-semibold">{{ t(prefix + 'title') }}</h1>
      <form class="divide-y divide-gray-200 dark:divide-dark-700" @submit.prevent="save">
        <fieldset class="space-y-4 pb-5" :disabled="!config || busy" :aria-busy="busy">
          <legend class="pb-3 font-semibold">{{ t(prefix + 'accessTitle') }}</legend>
          <div v-if="config" class="grid gap-3 sm:grid-cols-2">
            <div v-for="feature in features" :key="feature.key" class="flex items-center gap-3">
              <Toggle :id="feature.key" v-model="config[feature.key]" :aria-label="t(prefix + feature.label)" />
              <label :for="feature.key">{{ t(prefix + feature.label) }}</label>
            </div>
          </div>
        </fieldset>
        <fieldset v-if="config" class="space-y-4 py-5" :disabled="busy">
          <div class="grid gap-4 sm:grid-cols-2">
            <label class="block">
              <span class="input-label">{{ t(prefix + 'agentGroup') }}</span>
              <select v-model.number="config.agent_group_id" class="input">
                <option :value="0">{{ t(prefix + 'agentGroupUnconfigured') }}</option>
                <option v-if="config.agent_group_id && !selectedGroup" :value="config.agent_group_id" disabled>
                  {{ t(prefix + 'agentGroupUnavailable', { id: config.agent_group_id }) }}
                </option>
                <option v-for="group in eligibleGroups" :key="group.id" :value="group.id">{{ group.name }}</option>
              </select>
            </label>
            <label class="block">
              <span class="input-label">{{ t(prefix + 'defaultModel') }}</span>
              <select v-model="config.default_model_id" class="input">
                <option value="">{{ t(prefix + 'selectDefaultModel') }}</option>
                <option v-for="(model, index) in config.models" :key="index" :value="model.id.trim()" :disabled="!model.id.trim()">
                  {{ model.display_name || model.id }}
                </option>
              </select>
            </label>
          </div>
          <div v-for="(model, index) in config.models" :key="index" class="grid items-end gap-3 sm:grid-cols-[1fr_1fr_1fr_1fr_auto]">
            <Input v-model="model.id" :label="t(prefix + 'modelId')" required />
            <Input v-model="model.display_name" :label="t(prefix + 'modelName')" />
            <Input v-model="model.default_reasoning" :label="t(prefix + 'reasoning')" placeholder="medium" />
            <label class="block">
              <span class="input-label">{{ t(prefix + 'outputTokens') }}</span>
              <input v-model.number="model.default_max_output_tokens" type="number" min="1" step="1" class="input" />
            </label>
            <button type="button" class="btn btn-secondary" :aria-label="t(prefix + 'removeModel', { id: model.id })" @click="removeModel(index)">
              <Icon name="trash" size="sm" />
            </button>
          </div>
          <button type="button" class="btn btn-secondary" @click="config.models.push({ id: '' })">
            <Icon name="plus" size="sm" class="mr-1.5" />{{ t(prefix + 'addModel') }}
          </button>
        </fieldset>
        <div class="space-y-3 pt-4">
          <p v-if="error || validation" class="text-sm text-red-600 dark:text-red-400" :role="error ? 'alert' : undefined">{{ error || validation }}</p>
          <div class="flex gap-2">
            <button type="submit" class="btn btn-primary" :disabled="!config || busy || !!validation">{{ t('common.save') }}</button>
            <button type="button" class="btn btn-secondary" :disabled="busy" @click="load">{{ t('common.refresh') }}</button>
          </div>
        </div>
      </form>
      <WorkbenchSearchSettings />
      <OfficeStorageSettings />
      <TotpStepUpDialog :controller="stepUp" />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api'
import { getWorkbenchConfig, updateWorkbenchConfig, type WorkbenchConfig, type WorkbenchModelConfig } from '@/api/admin/workbench'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import OfficeStorageSettings from '@/components/admin/workbench/OfficeStorageSettings.vue'
import WorkbenchSearchSettings from '@/components/admin/workbench/WorkbenchSearchSettings.vue'
import Input from '@/components/common/Input.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason, useStepUp } from '@/composables/useStepUp'
import { useAppStore } from '@/stores'
import type { AdminGroup } from '@/types'

const prefix = 'admin.workbenchSettings.'
const features = [
  { key: 'chat_enabled', label: 'chatEnabled' },
  { key: 'files_enabled', label: 'filesEnabled' },
  { key: 'office_enabled', label: 'officeEnabled' },
  { key: 'search_enabled', label: 'searchEnabled' },
] as const
const { t } = useI18n()
const app = useAppStore()
const stepUp = useStepUp()
const config = ref<WorkbenchConfig>()
const groups = ref<AdminGroup[]>([])
const busy = ref(false)
const error = ref('')
const eligibleGroups = computed(() => groups.value.filter(group =>
  group.status === 'active' &&
  group.subscription_type === 'standard' &&
  (group.platform === 'openai' || group.platform === 'composite'),
))
const selectedGroup = computed(() => eligibleGroups.value.find(group => group.id === config.value?.agent_group_id))
const validation = computed(() => {
  const value = config.value
  if (!value) return ''
  if (value.search_enabled && !value.chat_enabled) return t(prefix + 'searchNeedsChat')
  if (value.office_enabled && (!value.chat_enabled || !value.files_enabled)) return t(prefix + 'officeNeedsChatFiles')
  const ids = value.models.map(model => model.id.trim())
  if (ids.some(id => !id) || new Set(ids).size !== ids.length) return t(prefix + 'uniqueModels')
  if (value.chat_enabled && !selectedGroup.value) return t(prefix + 'agentGroupRequired')
  if (value.chat_enabled && !ids.includes(value.default_model_id)) return t(prefix + 'defaultRequired')
  return ''
})

function showError(cause: unknown) {
  if (isStepUpBlocked(cause)) {
    error.value = t(stepUpBlockReason(cause) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN' ? 'stepUp.adminApiKeyForbidden' : 'stepUp.notEnabled')
  } else if (!isStepUpCancelled(cause)) {
    error.value = (cause as { message?: string })?.message || t('errors.networkError')
  }
}

function apply(value: WorkbenchConfig) {
  config.value = { ...value, models: value.models ?? [] }
}

function removeModel(index: number) {
  const current = config.value
  if (!current) return
  const [removed] = current.models.splice(index, 1)
  if (removed?.id.trim() === current.default_model_id) current.default_model_id = ''
}

async function load() {
  busy.value = true
  error.value = ''
  try {
    const [current, availableGroups] = await Promise.all([getWorkbenchConfig(), adminAPI.groups.getAll()])
    groups.value = availableGroups
    apply(current)
  } catch (cause) {
    showError(cause)
  } finally {
    busy.value = false
  }
}

function normalizeModel(model: WorkbenchModelConfig): WorkbenchModelConfig {
  return {
    id: model.id.trim(),
    display_name: model.display_name?.trim() || undefined,
    default_reasoning: model.default_reasoning?.trim() || undefined,
    default_max_output_tokens: Number(model.default_max_output_tokens) || undefined,
  }
}

async function save() {
  if (!config.value || validation.value || busy.value) return
  const payload = { ...config.value, models: config.value.models.map(normalizeModel) }
  busy.value = true
  error.value = ''
  try {
    apply(await stepUp.run(() => updateWorkbenchConfig(payload)))
    app.showSuccess(t(prefix + 'saved'))
  } catch (cause) {
    showError(cause)
  } finally {
    busy.value = false
  }
}
onMounted(load)
</script>
