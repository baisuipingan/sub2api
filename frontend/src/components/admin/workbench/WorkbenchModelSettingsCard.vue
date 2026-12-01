<template>
  <article class="min-w-0 border-gray-100 p-5 first:border-t sm:p-6 dark:border-dark-700">
    <div class="grid min-w-0 items-end gap-4 sm:grid-cols-2 xl:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,0.8fr)_auto]">
      <Input :id="'workbench-model-id-' + index" :model-value="modelValue.id" :label="t(prefix + 'modelId')" required @update:model-value="update('id', $event)" @change="syncProfileBinding" />
      <Input :id="'workbench-model-name-' + index" :model-value="modelValue.display_name" :label="t(prefix + 'modelName')" @update:model-value="update('display_name', $event)" />
      <div class="min-w-0">
        <label :for="'workbench-reasoning-' + index" class="input-label">{{ t(prefix + 'reasoning') }}</label>
        <Select
          :id="'workbench-reasoning-' + index"
          :model-value="modelValue.default_reasoning ?? ''"
          :options="reasoningOptions"
          :aria-label="t(prefix + 'reasoning')"
          :disabled="disabled"
          :searchable="false"
          @update:model-value="update('default_reasoning', String($event ?? ''))"
        />
      </div>
      <button
        type="button"
        class="btn btn-secondary justify-self-start text-red-600 dark:text-red-400"
        :aria-label="t(prefix + 'removeModel', { id: modelValue.display_name?.trim() || modelValue.id.trim() || index + 1 })"
        @click="$emit('remove')"
      >
        <Icon name="trash" size="sm" />
      </button>
    </div>

    <div :id="'workbench-effective-output-' + index" class="mt-3 flex flex-wrap items-baseline gap-x-3 gap-y-1 text-sm">
      <p class="font-medium text-gray-900 dark:text-white">
        {{ budgetLabel }}
      </p>
      <p v-if="outputClamped" class="text-xs leading-5 text-amber-700 dark:text-amber-300">{{ t(prefix + 'outputClamped') }}</p>
    </div>
    <p v-if="unavailable" class="mt-2 text-xs leading-5 text-amber-700 dark:text-amber-300">{{ t(prefix + 'modelUnavailable') }}</p>
    <p v-else-if="modelOption?.protocol === 'responses'" class="mt-2 text-xs leading-5 text-gray-500 dark:text-dark-400">{{ t(prefix + 'modelBrowserResponses') }}</p>
    <p v-else-if="modelOption?.protocol" class="mt-2 text-xs leading-5 text-amber-700 dark:text-amber-300">{{ t(prefix + 'modelBrowserUnsupported', { protocol: routeProtocol }) }}</p>

    <div v-if="profiles && modelValue.id.trim()" class="mt-4 space-y-3 rounded-xl bg-gray-50 p-4 dark:bg-dark-800/60">
      <div class="max-w-lg">
        <label :for="'workbench-model-profile-' + index" class="input-label">{{ t(prefix + 'profile') }}</label>
        <Select
          :id="'workbench-model-profile-' + index"
          :model-value="publicProfile?.id ?? modelValue.profile_id ?? ''"
          :options="profileOptions"
          :disabled="disabled || !!publicProfile"
          :aria-label="t(prefix + 'profile')"
          :searchable="true"
          @update:model-value="changeProfile"
        />
      </div>
      <p v-if="!publicProfile && profile" class="text-xs leading-5 text-gray-500 dark:text-dark-400">{{ t(prefix + 'profileBindingHint') }}</p>

      <template v-if="profile">
        <p class="text-xs leading-5 text-gray-500 dark:text-dark-400">
          <a :href="profile.source_url" target="_blank" rel="noopener noreferrer" class="text-primary-600 underline dark:text-primary-400">{{ t(prefix + 'profileDocumentation', { vendor: vendorName }) }}</a>
          <span> · {{ t(prefix + 'profileReviewed', { date: profile.reviewed_at, revision: profile.revision }) }}</span>
        </p>
        <dl class="grid min-w-0 gap-3 rounded-lg border border-gray-200 bg-white p-3 text-sm sm:grid-cols-3 dark:border-dark-700 dark:bg-dark-900">
          <div>
            <dt class="text-xs text-gray-500 dark:text-dark-400">{{ t(prefix + 'officialContext') }}</dt>
            <dd class="mt-1 font-medium text-gray-900 dark:text-white">{{ limitText(profile.official_context_window) }}</dd>
          </div>
          <div>
            <dt class="text-xs text-gray-500 dark:text-dark-400">{{ t(prefix + 'officialInput') }}</dt>
            <dd class="mt-1 font-medium text-gray-900 dark:text-white">{{ limitText(profile.max_input_tokens) }}</dd>
          </div>
          <div>
            <dt class="text-xs text-gray-500 dark:text-dark-400">{{ t(prefix + 'officialOutput') }}</dt>
            <dd class="mt-1 font-medium text-gray-900 dark:text-white">{{ officialOutputText }}</dd>
          </div>
        </dl>
        <p v-if="capabilities.length" class="text-xs leading-5 text-gray-500 dark:text-dark-400">{{ capabilities.join(' · ') }}</p>
        <details v-if="profileNotes.length" class="text-xs leading-5 text-gray-500 dark:text-dark-400">
          <summary class="cursor-pointer font-medium">{{ t(prefix + 'profileNotesTitle') }}</summary>
          <ul class="mt-1 list-inside list-disc space-y-1">
            <li v-for="note in profileNotes" :key="note">{{ t(prefix + 'profileNotes.' + note) }}</li>
          </ul>
        </details>
      </template>
      <p v-else class="text-xs leading-5 text-gray-500 dark:text-dark-400">{{ t(prefix + 'profileUnmatched') }}</p>
    </div>

    <details class="mt-4 rounded-xl border border-gray-200 dark:border-dark-700" :open="overrides ? true : undefined">
      <summary class="cursor-pointer px-4 py-3 text-sm font-medium">{{ t(prefix + 'advanced') }}</summary>
      <div class="space-y-4 border-t border-gray-100 p-4 dark:border-dark-700">
        <div class="max-w-xs">
          <label :for="'workbench-output-tokens-' + index" class="input-label">{{ t(prefix + 'outputTokens') }}</label>
          <input
            :id="'workbench-output-tokens-' + index"
            :value="modelValue.default_max_output_tokens"
            type="number"
            min="0"
            :max="maxOutputTokens"
            step="1"
            class="input"
            :placeholder="t(prefix + 'outputTokensPlaceholder')"
            :aria-describedby="'workbench-effective-output-' + index + ' workbench-output-tokens-hint-' + index"
            @input="update('default_max_output_tokens', numberValue($event))"
          />
          <p :id="'workbench-output-tokens-hint-' + index" class="mt-1 text-xs leading-5 text-gray-500 dark:text-dark-400">{{ t(prefix + 'modelOutputHint') }}</p>
        </div>
        <div v-if="profile || overrides" class="flex flex-wrap items-center gap-3">
          <label class="flex items-center gap-2 text-sm">
            <input :checked="!!overrides" type="checkbox" :disabled="disabled || !profile" @change="setOverride(checked($event))" />
            {{ t(prefix + 'enableOverrides') }}
          </label>
          <button v-if="overrides" type="button" class="btn btn-secondary btn-sm" :disabled="disabled" @click="setOverride(false)">{{ t(prefix + 'restoreProfile') }}</button>
        </div>
        <p v-if="profile || overrides" class="text-xs leading-5 text-gray-500 dark:text-dark-400">{{ t(prefix + 'overridesHint') }}</p>
        <template v-if="overrides && profile">
          <div class="grid min-w-0 gap-4 sm:grid-cols-3">
            <div v-for="field in limitFields" :key="field.key">
              <label :for="'workbench-profile-' + field.key + '-' + index" class="input-label">{{ t(prefix + field.label) }}</label>
              <input
                :id="'workbench-profile-' + field.key + '-' + index"
                :value="overrides[field.key]"
                type="number"
                min="1"
                :max="field.max"
                step="1"
                class="input"
                :placeholder="limitText(field.official)"
                @input="updateOverride(field.key, numberValue($event))"
              />
            </div>
          </div>
          <div v-if="profile.model.supports_tool_call || profile.model.input?.image" class="flex flex-wrap gap-4">
            <label v-if="profile.model.supports_tool_call" class="flex items-center gap-2 text-sm">
              <input :checked="overrides.supports_tools !== false" type="checkbox" @change="updateOverride('supports_tools', checked($event) ? undefined : false)" />
              {{ t(prefix + 'modelSupportsTools') }}
            </label>
            <label v-if="profile.model.input?.image" class="flex items-center gap-2 text-sm">
              <input :checked="overrides.supports_vision !== false" type="checkbox" @change="updateOverride('supports_vision', checked($event) ? undefined : false)" />
              {{ t(prefix + 'modelSupportsVision') }}
            </label>
          </div>
          <fieldset v-if="profileReasoning.length" class="space-y-2">
            <legend class="input-label">{{ t(prefix + 'restrictReasoning') }}</legend>
            <div class="flex flex-wrap gap-x-4 gap-y-2">
              <label v-for="level in profileReasoning" :key="level" class="flex items-center gap-2 text-sm">
                <input :checked="reasoningLevels.includes(level)" type="checkbox" @change="setReasoningLevel(level, checked($event))" />
                {{ reasoningLabel(level) }}
              </label>
            </div>
          </fieldset>
        </template>
      </div>
    </details>
  </article>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { WorkbenchModelConfig, WorkbenchModelOption, WorkbenchModelProfile, WorkbenchModelProfileOverrides } from '@/api/admin/workbench'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { reasoningEffortSourceOptionsForPlatform } from '@/views/admin/groupsReasoningEffort'

const props = defineProps<{
  modelValue: WorkbenchModelConfig
  index: number
  maxOutputTokens: number
  globalMaxOutputTokens?: number
  profiles?: WorkbenchModelProfile[]
  modelOption?: WorkbenchModelOption
  unavailable: boolean
  disabled: boolean
}>()
const emit = defineEmits<{ 'update:modelValue': [value: WorkbenchModelConfig]; remove: [] }>()
const { t, n, te } = useI18n()
const prefix = 'admin.workbenchSettings.'
const protocolLabels: Record<string, string> = {
  chat_completions: 'Chat Completions',
  anthropic: 'Anthropic Messages',
  gemini: 'Gemini',
}
const routeProtocol = computed(() => {
  const protocol = props.modelOption?.protocol
  return protocol ? protocolLabels[protocol] ?? protocol : ''
})
const profilesById = computed(() => new Map(props.profiles?.map(profile => [profile.id, profile])))
const publicProfile = computed(() => {
  const id = props.modelValue.id.trim()
  if (props.modelOption?.profile_match === 'public') return profilesById.value.get(props.modelOption.profile_id ?? '')
  return props.profiles?.find(profile => profile.id === id || profile.aliases?.includes(id))
})
const autoProfile = computed(() => publicProfile.value ?? profilesById.value.get(props.modelOption?.profile_id ?? ''))
const profile = computed(() => publicProfile.value ?? (props.modelValue.profile_id
  ? profilesById.value.get(props.modelValue.profile_id)
  : autoProfile.value))
const profileOptions = computed(() => [
  ...(publicProfile.value ? [] : [{
    value: '',
    label: autoProfile.value ? t(prefix + 'profileAutomaticMatched', { name: autoProfile.value.display_name }) : t(prefix + 'profileAutomatic'),
  }]),
  ...(publicProfile.value ? [publicProfile.value] : (props.profiles ?? [])).map(profile => ({
    value: profile.id, label: profile.display_name,
  })),
  ...(props.modelValue.profile_id && !profilesById.value.has(props.modelValue.profile_id)
    ? [{ value: props.modelValue.profile_id, label: props.modelValue.profile_id, disabled: true }]
    : []),
])
const overrides = computed(() => props.modelValue.profile_overrides)
const vendorNames: Record<string, string> = {
  official_openai: 'OpenAI',
  official_deepseek: 'DeepSeek',
  official_anthropic: 'Anthropic',
  official_xai: 'xAI',
  official_google: 'Google',
}
const vendorName = computed(() => vendorNames[profile.value?.source ?? ''] || profile.value?.display_name || '')
const profileNotes = computed(() => profile.value?.notes?.filter(note => te(prefix + 'profileNotes.' + note)) ?? [])
const officialOutputText = computed(() => profile.value?.model.output_limit_kind === 'unlimited'
  ? t(prefix + 'limitUnlimited')
  : limitText(profile.value?.official_max_output_tokens))
const capabilities = computed(() => {
  const model = profile.value?.model
  if (!model) return []
  return [
    model.supports_streaming && t(prefix + 'modelSupportsStreaming'),
    model.supports_tool_call && overrides.value?.supports_tools !== false && t(prefix + 'modelSupportsTools'),
    model.input?.image && overrides.value?.supports_vision !== false && t(prefix + 'modelSupportsVision'),
  ].filter(Boolean)
})
const configuredBudget = computed(() => positiveLimit(props.modelValue.default_max_output_tokens))
const officialBudget = computed(() => positiveLimit(profile.value ? profile.value.official_max_output_tokens : props.modelOption?.max_output_tokens))
const profileBudget = computed(() => narrowerLimit(officialBudget.value, overrides.value?.max_output_tokens))
const requestedModelBudget = computed(() => {
  const configured = configuredBudget.value
  const ceiling = profileBudget.value
  return props.globalMaxOutputTokens === 0 && ceiling !== undefined && configured !== undefined && configured >= ceiling ? undefined : configured
})
const effectiveBudget = computed(() => {
  if (props.globalMaxOutputTokens === undefined) return undefined
  const configured = [props.globalMaxOutputTokens, overrides.value?.max_output_tokens, requestedModelBudget.value]
    .map(positiveLimit).filter((value): value is number => value !== undefined)
  if (!configured.length) {
    if (props.modelOption?.protocol !== 'anthropic') return undefined
    const context = narrowerLimit(
      profile.value ? profile.value.official_context_window : props.modelOption.context_window,
      overrides.value?.context_window,
    )
    const fallback = positiveLimit(profile.value?.model.default_max_output_tokens) ?? 8192
    configured.push(context !== undefined && fallback >= context ? Math.max(1, Math.floor(context / 4)) : fallback)
  }
  return narrowerLimit(Math.min(...configured), profileBudget.value)
})
const budgetLabel = computed(() => {
  if (effectiveBudget.value !== undefined) return t(prefix + 'effectiveOutput', { count: n(effectiveBudget.value) })
  if (props.globalMaxOutputTokens === 0) return t(prefix + 'providerModelOutput')
  return t(prefix + 'effectiveOutputUnknown')
})
const outputClamped = computed(() => effectiveBudget.value !== undefined && configuredBudget.value !== undefined && effectiveBudget.value < configuredBudget.value)
const limitFields = computed(() => {
  const fields = [
    { key: 'context_window', label: 'overrideContext', official: profile.value?.official_context_window },
    { key: 'max_input_tokens', label: 'overrideInput', official: profile.value?.max_input_tokens },
    { key: 'max_output_tokens', label: 'overrideOutput', official: profile.value?.official_max_output_tokens },
  ] as const
  return fields.map(field => ({ ...field, max: Math.min(field.official ?? props.maxOutputTokens, props.maxOutputTokens) }))
})
const profileReasoning = computed(() => {
  if (profile.value) {
    const protocol = props.modelOption?.protocol ?? ''
    return profile.value.reasoning_efforts_by_protocol?.[protocol] ?? profile.value.official_reasoning_levels ?? []
  }
  return props.modelOption?.reasoning_efforts ?? reasoningEffortSourceOptionsForPlatform('openai').map(option => option.value)
})
const reasoningLevels = computed(() => overrides.value?.reasoning_efforts ?? profileReasoning.value)
const reasoningOptions = computed(() => {
  const saved = props.modelValue.default_reasoning
  return [
    { value: '', label: t(prefix + 'reasoningDefault') },
    ...reasoningLevels.value.map(value => ({ value, label: reasoningLabel(value) })),
    ...(saved && !reasoningLevels.value.includes(saved) ? [{ value: saved, label: saved, disabled: true }] : []),
  ]
})

function positiveLimit(value: number | null | undefined) {
  return typeof value === 'number' && value > 0 ? value : undefined
}
function narrowerLimit(first: number | null | undefined, second: number | null | undefined) {
  const limits = [positiveLimit(first), positiveLimit(second)].filter((value): value is number => value !== undefined)
  return limits.length ? Math.min(...limits) : undefined
}
function limitText(value: number | null | undefined) {
  const limit = positiveLimit(value)
  return limit === undefined ? t(prefix + 'limitUnpublished') : n(limit)
}
function reasoningLabel(level: string) {
  return level === 'none' ? t(prefix + 'reasoningNone') : level
}
function numberValue(event: Event) {
  const el = event.target as HTMLInputElement
  return el.value === '' ? undefined : el.valueAsNumber
}
function checked(event: Event) {
  return (event.target as HTMLInputElement).checked
}
function update<K extends keyof WorkbenchModelConfig>(key: K, value: WorkbenchModelConfig[K]) {
  emit('update:modelValue', { ...props.modelValue, [key]: value })
}
function syncProfileBinding() {
  const previousBinding = props.modelValue.profile_id
  if (previousBinding && publicProfile.value && previousBinding !== publicProfile.value.id) {
    emit('update:modelValue', { ...props.modelValue, profile_id: undefined, profile_overrides: undefined })
  }
}
function changeProfile(value: string | number | boolean | null) {
  if (publicProfile.value || typeof value !== 'string' || (value && !profilesById.value.has(value))) return
  const next = profilesById.value.get(value) ?? autoProfile.value
  const protocol = props.modelOption?.protocol ?? ''
  const levels = next?.reasoning_efforts_by_protocol?.[protocol] ?? next?.official_reasoning_levels
  const saved = props.modelValue.default_reasoning
  emit('update:modelValue', {
    ...props.modelValue,
    profile_id: value || undefined,
    profile_overrides: next?.id === profile.value?.id ? overrides.value : undefined,
    default_reasoning: saved && levels && !levels.includes(saved) ? undefined : saved,
  })
}
function setOverride(enabled: boolean) {
  update('profile_overrides', enabled ? {} : undefined)
}
function updateOverride<K extends keyof WorkbenchModelProfileOverrides>(key: K, value: WorkbenchModelProfileOverrides[K]) {
  update('profile_overrides', { ...overrides.value, [key]: value })
}
function setReasoningLevel(level: string, enabled: boolean) {
  const next = profileReasoning.value.filter(value => value === level ? enabled : reasoningLevels.value.includes(value))
  const saved = props.modelValue.default_reasoning
  emit('update:modelValue', {
    ...props.modelValue,
    default_reasoning: saved && !next.includes(saved) ? undefined : saved,
    profile_overrides: { ...overrides.value, reasoning_efforts: next.length === profileReasoning.value.length ? undefined : next },
  })
}
</script>
