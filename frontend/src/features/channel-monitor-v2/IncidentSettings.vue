<template>
  <fieldset :disabled="disabled" class="card !rounded-3xl !border-0 !p-0 shadow-sm ring-1 ring-gray-900/5 dark:!bg-dark-800 dark:ring-dark-700">
    <div class="card-header !py-3">
      <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ tr('settings') }}</h3>
      <p class="mt-1 text-xs leading-5 text-gray-500 dark:text-dark-400">{{ tr('rules') }}</p>
    </div>
    <div class="divide-y divide-gray-100 px-4 dark:divide-dark-700 sm:px-5">
      <div class="space-y-3 py-4">
        <label class="flex items-center justify-between gap-4 text-sm font-medium">
          {{ tr('mail') }}
          <Toggle v-model="policy.email" :disabled="disabled" :aria-label="tr('mail')" />
        </label>
        <p class="text-xs leading-5 text-gray-500 dark:text-dark-400">{{ tr('mailHint') }}</p>
        <p v-if="loadFailed" role="alert" class="notice">{{ tr('optionsFailed') }}</p>
        <template v-if="options">
          <p v-if="!options.ops_enabled || !options.recipient_count" class="notice">{{ tr('mailMissing') }}</p>
          <p v-else class="text-xs text-emerald-700 dark:text-emerald-400">{{ t('channelMonitorV2.incident.recipients', { count: options.recipient_count }) }}</p>
        </template>
        <div v-if="policy.email" class="flex flex-wrap items-center justify-between gap-4 text-sm">
          <label class="inline-flex items-center gap-2">
            {{ tr('reminder') }}
            <Select v-model="policy.reminder_minutes" :options="reminders" class="min-w-36" compact :disabled="disabled" />
          </label>
          <label class="inline-flex items-center gap-2">
            <input v-model="policy.recovery_email" type="checkbox" class="rounded border-gray-300 text-primary-600" />
            {{ tr('recoveryMail') }}
          </label>
        </div>
        <p v-if="policy.email && policy.recovery_email && options && !options.recovery_enabled" class="notice">{{ tr('recoveryMissing') }}</p>
      </div>
      <div class="space-y-3 py-4">
        <label class="flex items-center justify-between gap-4 text-sm font-medium">
          {{ tr('probe') }}
          <Toggle v-model="policy.auto_probe" :disabled="disabled" :aria-label="tr('probe')" />
        </label>
        <p class="text-xs leading-5 text-gray-500 dark:text-dark-400">{{ tr('probeHint') }}</p>
        <button v-if="!policy.auto_probe && !policy.bindings.length" class="text-xs font-medium text-primary-600 dark:text-primary-300" type="button" @click="manual = !manual">
          {{ tr('manual') }}
        </button>
        <template v-if="manual || policy.auto_probe || policy.bindings.length">
          <p class="notice">{{ tr('cost') }}</p>
          <label class="flex flex-wrap items-center gap-2 text-sm">
            {{ tr('limit') }}
            <input v-model.number="policy.daily_limit" type="number" class="input !w-24 !py-1.5" min="1" max="48" step="1" />
          </label>
          <div v-for="(binding, index) in policy.bindings" :key="binding.group_id" class="space-y-2.5 rounded-xl border border-gray-200 p-3 dark:border-dark-600">
            <div class="flex items-center justify-between gap-2 text-sm font-medium">
              <span>{{ groupName(binding.group_id) }}</span>
              <button type="button" class="text-xs text-red-600 dark:text-red-400" @click="policy.bindings.splice(index, 1)">{{ tr('remove') }}</button>
            </div>
            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <label class="min-w-0 space-y-1 text-xs">
                <span>{{ tr('key') }}</span>
                <Select
                  v-model="binding.key_id"
                  :options="keyOptions(binding.group_id, binding.key_id)"
                  :disabled="disabled"
                  :aria-label="tr('key')"
                />
              </label>
              <label class="min-w-0 space-y-1 text-xs">
                <span>{{ tr('modelList') }}</span>
                <input
                  class="input !py-2"
                  type="text"
                  :value="binding.models.join(', ')"
                  placeholder="claude-opus-5-5, claude-sonnet-5-5"
                  @change="binding.models = models(($event.target as HTMLInputElement).value)"
                />
              </label>
            </div>
            <p v-if="!binding.models.length || (options && !isAvailable(binding.key_id, binding.group_id))" class="text-xs text-amber-700 dark:text-amber-300">{{ tr('bindingMissing') }}</p>
          </div>
          <div v-if="available.length" class="flex flex-wrap items-center gap-2">
            <Select
              v-model="selected"
              :options="availableOptions"
              class="min-w-0 flex-1 sm:max-w-sm"
              :placeholder="tr('chooseKey')"
              :aria-label="tr('chooseKey')"
              :disabled="disabled"
            />
            <button type="button" class="btn btn-secondary btn-sm" :disabled="!selected" @click="add">{{ tr('bind') }}</button>
          </div>
          <p v-else-if="options && !policy.bindings.length" class="text-xs text-gray-500 dark:text-gray-400">{{ tr('noKeys') }}</p>
          <p v-if="policy.auto_probe && !policy.bindings.length" class="text-xs text-amber-700 dark:text-amber-300">{{ tr('bindingMissing') }}</p>
        </template>
      </div>
    </div>
  </fieldset>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import { getProbeOptions, type IncidentPolicy, type ProbeOptions } from '@/api/channelMonitorV2'

const policy = defineModel<IncidentPolicy>({ required: true })
const props = defineProps<{ groupIds: number[]; disabled: boolean }>()
const { t } = useI18n()
const tr = (name: string) => t(`channelMonitorV2.incident.${name}`)
const options = ref<ProbeOptions | null>(null)
const loadFailed = ref(false)
const manual = ref(false)
const selected = ref<number | null>(null)
const intervals = computed(() => [...new Set([30, 60, 120, 360, 720, 1440, policy.value.reminder_minutes])].filter(Boolean).sort((a, b) => a - b))
const reminders = computed(() => [
  { value: 0, label: tr('noReminder') },
  ...intervals.value.map((count) => ({ value: count, label: t('channelMonitorV2.incident.minutes', { count }) })),
])
const available = computed(() => (options.value?.keys ?? []).filter((key) =>
  (!props.groupIds.length || props.groupIds.includes(key.group_id)) && !policy.value.bindings.some((b) => b.group_id === key.group_id),
))
const keysFor = (id: number) => (options.value?.keys ?? []).filter((k) => k.group_id === id)
const groupName = (id: number) => keysFor(id)[0]?.group_name || `#${id}`
const isAvailable = (id: number, group: number) => keysFor(group).some((k) => k.id === id) && (!props.groupIds.length || props.groupIds.includes(group))
const availableOptions = computed(() => available.value.map((k) => ({ value: k.id, label: `${k.group_name} · ${k.name} · #${k.id}` })))
function keyOptions(group: number, id: number) {
  return [
    ...(!isAvailable(id, group) ? [{ value: id, label: tr('unavailableKey'), disabled: true }] : []),
    ...keysFor(group).filter((k) => isAvailable(k.id, group)).map((k) => ({ value: k.id, label: `${k.name} · #${k.id}` })),
  ]
}
const models = (value: string) => [...new Set(value.split(/[\s,，]+/).map((v) => v.trim()).filter(Boolean))]
function add() {
  const key = available.value.find((k) => k.id === selected.value)
  if (!key) return
  policy.value.bindings.push({ group_id: key.group_id, key_id: key.id, models: [] })
  selected.value = null
}
const controller = new AbortController()
onMounted(async () => {
  try {
    options.value = await getProbeOptions(controller.signal)
  } catch {
    if (!controller.signal.aborted) loadFailed.value = true
  }
})
onBeforeUnmount(() => controller.abort())
</script>

<style scoped>
.notice { @apply rounded-lg bg-amber-50 px-3 py-2 text-xs leading-5 text-amber-800 dark:bg-amber-900/20 dark:text-amber-200; }
</style>
