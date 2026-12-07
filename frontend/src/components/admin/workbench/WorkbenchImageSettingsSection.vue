<template>
  <section id="wb-sec-images" class="card scroll-mt-24 p-5 sm:p-6" aria-labelledby="workbench-images-title">
    <div class="mb-5 flex flex-wrap items-start justify-between gap-3">
      <div>
        <h2 id="workbench-images-title" class="text-base font-semibold text-gray-900 dark:text-white">
          {{ t(prefix + 'imageSectionTitle') }}
        </h2>
        <p class="mt-1 text-sm leading-6 text-gray-500 dark:text-dark-400">
          {{ t(prefix + 'imageSectionHint') }}
        </p>
      </div>
      <div class="flex items-center gap-3">
        <span
          v-if="groupId && status === 'ready'"
          class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium"
          :class="groupAllowsImage
            ? 'bg-emerald-500/10 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
            : 'bg-amber-500/12 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300'"
        >
          <span class="h-1.5 w-1.5 rounded-full" :class="groupAllowsImage ? 'bg-emerald-500' : 'bg-amber-500'" />
          {{ t(prefix + (groupAllowsImage ? 'imageGroupAllowed' : 'imageGroupNotAllowed')) }}
        </span>
      </div>
    </div>

    <!-- 分组权限告警 -->
    <div
      v-if="enabled && groupId && status === 'ready' && !groupAllowsImage"
      role="alert"
      class="mb-4 rounded-xl border border-amber-300 bg-amber-50 p-3.5 text-sm text-amber-900 dark:border-amber-700 dark:bg-amber-950/30 dark:text-amber-100"
    >
      {{ t(prefix + 'imageGroupNotAllowed') }}
    </div>

    <fieldset class="min-w-0 space-y-5" :disabled="disabled">
      <!-- 全局默认生图模型 + 添加分组生图模型 -->
      <div class="grid gap-4 sm:grid-cols-2">
        <div class="min-w-0">
          <label for="workbench-default-image-model" class="input-label">{{ t(prefix + 'imageDefaultModel') }}</label>
          <Select
            id="workbench-default-image-model"
            :model-value="defaultModelId"
            :options="defaultModelOptions"
            :placeholder="t(prefix + 'imageDefaultModelPlaceholder')"
            :aria-label="t(prefix + 'imageDefaultModel')"
            :disabled="disabled || !models.length"
            @update:model-value="$emit('update:defaultModelId', String($event ?? ''))"
          />
        </div>

        <div class="min-w-0 flex flex-col justify-end">
          <label for="workbench-image-picker" class="input-label">{{ t(prefix + 'imagePicker') }}</label>
          <div class="flex min-w-0 items-center gap-2">
            <div class="min-w-0 flex-1">
              <Select
                id="workbench-image-picker"
                :model-value="modelToAdd"
                :options="availableOptions"
                :placeholder="t(prefix + 'imagePickerPlaceholder')"
                :aria-label="t(prefix + 'imagePicker')"
                :searchable="true"
                :loading="status === 'loading'"
                :disabled="disabled || !availableOptions.length || models.length >= 64"
                @update:model-value="modelToAdd = typeof $event === 'string' ? $event : ''"
              />
            </div>
            <button type="button" class="btn btn-secondary shrink-0" :disabled="disabled || !canAdd" @click="addSelected">
              {{ t(prefix + 'imageAddModel') }}
            </button>
            <button type="button" class="btn btn-secondary shrink-0" :disabled="disabled || !groupId || status === 'loading'" @click="loadOptions">
              {{ t(prefix + 'imageRefreshModels') }}
            </button>
          </div>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
        <p v-if="!groupId" class="text-gray-500 dark:text-dark-400">{{ t(prefix + 'catalogChooseGroup') }}</p>
        <p v-else-if="status === 'ready' && !availableOptions.length" class="text-gray-500 dark:text-dark-400">
          {{ t(prefix + 'imageCatalogEmpty') }}
        </p>
        <button
          type="button"
          class="font-medium text-primary-600 hover:underline disabled:text-gray-400 dark:text-primary-400"
          :disabled="disabled || models.length >= 64"
          @click="addManual"
        >
          {{ t(prefix + 'imageAddManual') }}
        </button>
      </div>

      <p v-if="!models.length" class="text-sm text-gray-500 dark:text-dark-400">
        {{ t(prefix + 'imageNoModels') }}
      </p>

      <!-- 已选生图模型列表卡片 -->
      <div v-else class="space-y-3">
        <article
          v-for="(item, index) in models"
          :key="index"
          class="rounded-2xl border border-gray-200/85 bg-[#fafbfe] p-4 transition-colors dark:border-white/[0.07] dark:bg-[#191a28]"
        >
          <div class="mb-3 flex flex-wrap items-center justify-between gap-2 border-b border-gray-200/70 pb-3 dark:border-white/[0.06]">
            <div class="flex min-w-0 flex-wrap items-center gap-2">
              <span class="inline-flex h-6 min-w-6 items-center justify-center rounded-md bg-blue-500/10 px-1.5 font-mono text-xs font-semibold text-blue-600 dark:bg-blue-500/15 dark:text-blue-400">
                {{ String(index + 1).padStart(2, '0') }}
              </span>
              <strong class="truncate text-sm font-semibold text-gray-900 dark:text-white">
                {{ item.display_name?.trim() || item.id.trim() || `#${index + 1}` }}
              </strong>
              <span
                v-if="status === 'ready' && item.id.trim() && !optionById.has(item.id.trim())"
                class="inline-flex items-center gap-1 rounded-full bg-amber-500/12 px-2.5 py-0.5 text-xs font-medium text-amber-700 dark:bg-amber-500/15 dark:text-amber-300"
              >
                {{ t(prefix + 'imageModelUnavailable') }}
              </span>
              <span
                v-else-if="profileLabel(item)"
                class="inline-flex items-center gap-1 rounded-full bg-blue-500/10 px-2.5 py-0.5 text-xs font-medium text-blue-700 dark:bg-blue-500/15 dark:text-blue-300"
              >
                {{ profileLabel(item) }}
              </span>
            </div>

            <button
              type="button"
              class="inline-flex h-8 w-8 items-center justify-center rounded-lg text-gray-400 transition-colors hover:bg-red-50 hover:text-red-600 dark:text-dark-400 dark:hover:bg-red-500/10 dark:hover:text-red-400"
              :aria-label="t(prefix + 'removeModel', { id: item.id || index + 1 })"
              @click="removeAt(index)"
            >
              <Icon name="trash" size="sm" />
            </button>
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <div>
              <label :for="'wb-img-id-' + index" class="input-label">{{ t(prefix + 'modelId') }}</label>
              <input
                :id="'wb-img-id-' + index"
                :value="item.id"
                type="text"
                class="input"
                placeholder="gpt-image-2.6-sunburst"
                @input="updateItem(index, { id: ($event.target as HTMLInputElement).value })"
              />
            </div>
            <div>
              <label :for="'wb-img-name-' + index" class="input-label">{{ t(prefix + 'imageDisplayName') }}</label>
              <input
                :id="'wb-img-name-' + index"
                :value="item.display_name ?? ''"
                type="text"
                class="input"
                :placeholder="optionById.get(item.id.trim())?.display_name || item.id"
                @input="updateItem(index, { display_name: ($event.target as HTMLInputElement).value })"
              />
            </div>
          </div>

          <!-- 能力徽章一览 -->
          <div v-if="effectiveCapabilities(item)" class="mt-3 flex flex-wrap gap-1.5 text-xs">
            <span v-if="effectiveCapabilities(item)?.supports_edit" class="rounded-md bg-white px-2 py-0.5 text-gray-700 ring-1 ring-gray-200/80 dark:bg-[#131420] dark:text-gray-200 dark:ring-white/[0.08]">
              {{ t(prefix + 'imageCapEdit') }}
            </span>
            <span v-if="effectiveCapabilities(item)?.supports_transparent" class="rounded-md bg-white px-2 py-0.5 text-gray-700 ring-1 ring-gray-200/80 dark:bg-[#131420] dark:text-gray-200 dark:ring-white/[0.08]">
              {{ t(prefix + 'imageCapTransparent') }}
            </span>
            <span v-if="effectiveCapabilities(item)?.supports_streaming_partial" class="rounded-md bg-white px-2 py-0.5 text-gray-700 ring-1 ring-gray-200/80 dark:bg-[#131420] dark:text-gray-200 dark:ring-white/[0.08]">
              {{ t(prefix + 'imageCapStreaming') }}
            </span>
            <span v-if="effectiveCapabilities(item)?.supports_complexity" class="rounded-md bg-white px-2 py-0.5 text-gray-700 ring-1 ring-gray-200/80 dark:bg-[#131420] dark:text-gray-200 dark:ring-white/[0.08]">
              {{ t(prefix + 'imageCapComplexity') }}
            </span>
            <span v-if="effectiveCapabilities(item)?.supports_gif" class="rounded-md bg-white px-2 py-0.5 text-gray-700 ring-1 ring-gray-200/80 dark:bg-[#131420] dark:text-gray-200 dark:ring-white/[0.08]">
              {{ t(prefix + 'imageCapGif') }}
            </span>
          </div>

          <!-- 高级能力覆盖开关 -->
          <details class="mt-3 rounded-xl border border-gray-200/75 bg-white px-3.5 py-2.5 text-xs dark:border-white/[0.06] dark:bg-[#131420]">
            <summary class="cursor-pointer select-none font-medium text-gray-700 dark:text-gray-200">
              {{ t(prefix + 'imageOverrideToggle') }}
            </summary>
            <div class="mt-3 flex flex-wrap items-center gap-4">
              <label class="inline-flex items-center gap-1.5">
                <input
                  type="checkbox"
                  :checked="overrideFlag(item, 'supports_edit')"
                  @change="setOverrideFlag(index, 'supports_edit', ($event.target as HTMLInputElement).checked)"
                />
                <span>{{ t(prefix + 'imageCapEdit') }}</span>
              </label>
              <label class="inline-flex items-center gap-1.5">
                <input
                  type="checkbox"
                  :checked="overrideFlag(item, 'supports_transparent')"
                  @change="setOverrideFlag(index, 'supports_transparent', ($event.target as HTMLInputElement).checked)"
                />
                <span>{{ t(prefix + 'imageCapTransparent') }}</span>
              </label>
              <label class="inline-flex items-center gap-1.5">
                <input
                  type="checkbox"
                  :checked="overrideFlag(item, 'supports_streaming_partial')"
                  @change="setOverrideFlag(index, 'supports_streaming_partial', ($event.target as HTMLInputElement).checked)"
                />
                <span>{{ t(prefix + 'imageCapStreaming') }}</span>
              </label>
              <label class="inline-flex items-center gap-1.5">
                <input
                  type="checkbox"
                  :checked="overrideFlag(item, 'supports_complexity')"
                  @change="setOverrideFlag(index, 'supports_complexity', ($event.target as HTMLInputElement).checked)"
                />
                <span>{{ t(prefix + 'imageCapComplexity') }}</span>
              </label>
              <label class="inline-flex items-center gap-1.5">
                <input
                  type="checkbox"
                  :checked="overrideFlag(item, 'supports_gif')"
                  @change="setOverrideFlag(index, 'supports_gif', ($event.target as HTMLInputElement).checked)"
                />
                <span>{{ t(prefix + 'imageCapGif') }}</span>
              </label>
              <button
                v-if="item.profile_overrides"
                type="button"
                class="ml-auto font-medium text-primary-600 hover:underline dark:text-primary-400"
                @click="updateItem(index, { profile_overrides: undefined })"
              >
                {{ t(prefix + 'imageRestoreProfile') }}
              </button>
            </div>
          </details>
        </article>
      </div>
    </fieldset>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import Select from '@/components/common/Select.vue'
import {
  getAdminWorkbenchImageModels,
  type WorkbenchAdminImageModel,
  type WorkbenchImageModelConfig,
  type WorkbenchImageModelProfile,
  type WorkbenchImageProfileOverrides,
} from '@/api/admin/workbench'

const props = defineProps<{
  enabled: boolean
  groupId?: number
  models: WorkbenchImageModelConfig[]
  defaultModelId: string
  disabled?: boolean
}>()

const emit = defineEmits<{
  'update:models': [models: WorkbenchImageModelConfig[]]
  'update:defaultModelId': [id: string]
  'group-allowed': [allowed: boolean]
}>()

const prefix = 'admin.workbenchSettings.'
const { t } = useI18n()

const status = ref<'idle' | 'loading' | 'ready' | 'failed'>('idle')
const groupAllowsImage = ref(true)
const catalog = ref<WorkbenchAdminImageModel[]>([])
const profiles = ref<WorkbenchImageModelProfile[]>([])
const modelToAdd = ref('')
let requestController: AbortController | undefined

const optionById = computed(() => new Map(catalog.value.map(item => [item.id, item])))
const profileById = computed(() => new Map(profiles.value.map(item => [item.id, item])))

const defaultModelOptions = computed(() => {
  const seen = new Map<string, string>()
  for (const item of props.models) {
    const id = item.id.trim()
    if (id && !seen.has(id)) {
      seen.set(id, item.display_name?.trim() || optionById.value.get(id)?.display_name || id)
    }
  }
  return [
    { value: '', label: t(prefix + 'imageDefaultModelPlaceholder') },
    ...Array.from(seen, ([value, label]) => ({ value, label })),
  ]
})

const availableOptions = computed(() => {
  const configured = new Set(props.models.map(item => item.id.trim()))
  return catalog.value
    .filter(item => !configured.has(item.id))
    .map(item => ({ value: item.id, label: item.display_name ? `${item.id} (${item.display_name})` : item.id }))
})

const canAdd = computed(() => availableOptions.value.some(opt => opt.value === modelToAdd.value) && props.models.length < 64)

async function loadOptions() {
  requestController?.abort()
  catalog.value = []
  modelToAdd.value = ''
  if (!props.groupId) {
    status.value = 'idle'
    return
  }
  status.value = 'loading'
  const controller = new AbortController()
  requestController = controller
  try {
    const res = await getAdminWorkbenchImageModels(props.groupId, controller.signal)
    if (controller.signal.aborted) return
    groupAllowsImage.value = res.group_allows_image_generation
    catalog.value = res.models ?? []
    profiles.value = res.profiles ?? []
    status.value = 'ready'
    emit('group-allowed', res.group_allows_image_generation)
  } catch {
    if (!controller.signal.aborted) {
      status.value = 'failed'
    }
  }
}

watch(() => props.groupId, () => {
  void loadOptions()
}, { immediate: true })

onBeforeUnmount(() => requestController?.abort())

function addSelected() {
  if (!canAdd.value) return
  const id = modelToAdd.value
  const option = optionById.value.get(id)
  const next = [...props.models, {
    id,
    ...(option?.display_name && option.display_name !== id ? { display_name: option.display_name } : {}),
  }]
  emit('update:models', next)
  if (!props.defaultModelId) {
    emit('update:defaultModelId', id)
  }
  modelToAdd.value = ''
}

function addManual() {
  if (props.models.length >= 64) return
  emit('update:models', [...props.models, { id: '' }])
}

function removeAt(index: number) {
  const next = props.models.slice()
  const [removed] = next.splice(index, 1)
  emit('update:models', next)
  if (removed?.id.trim() === props.defaultModelId) {
    emit('update:defaultModelId', next[0]?.id.trim() || '')
  }
}

function updateItem(index: number, patch: Partial<WorkbenchImageModelConfig>) {
  const next = props.models.slice()
  next[index] = { ...next[index], ...patch }
  emit('update:models', next)
}

function effectiveCapabilities(item: WorkbenchImageModelConfig): WorkbenchAdminImageModel | WorkbenchImageModelProfile | undefined {
  const id = item.id.trim()
  const matched = optionById.value.get(id)
  if (matched) return matched
  if (item.profile_id && profileById.value.has(item.profile_id)) {
    return profileById.value.get(item.profile_id)
  }
  return profiles.value.find(p => p.id === id) ?? (id.startsWith('gpt-image-') ? profiles.value.find(p => p.id === 'gpt-image-2') : undefined)
}

function profileLabel(item: WorkbenchImageModelConfig): string {
  const option = optionById.value.get(item.id.trim())
  const match = option?.profile_match
  const name = option?.profile_id ? (profileById.value.get(option.profile_id)?.display_name || option.profile_id) : ''
  if (match === 'exact' && name) return t(prefix + 'imageProfileAuto', { name })
  if (match === 'family' && name) return t(prefix + 'imageProfileFamily', { name })
  if (match === 'fallback') return t(prefix + 'imageProfileFallback')
  return ''
}

type BoolOverrideKey = 'supports_edit' | 'supports_transparent' | 'supports_streaming_partial' | 'supports_complexity' | 'supports_gif'

function overrideFlag(item: WorkbenchImageModelConfig, key: BoolOverrideKey): boolean {
  const ov = item.profile_overrides
  if (ov && ov[key] !== undefined) return Boolean(ov[key])
  return Boolean(effectiveCapabilities(item)?.[key])
}

function setOverrideFlag(index: number, key: BoolOverrideKey, checked: boolean) {
  const item = props.models[index]
  if (!item) return
  const nextOverrides: WorkbenchImageProfileOverrides = {
    ...(item.profile_overrides ?? {}),
    [key]: checked,
  }
  updateItem(index, { profile_overrides: nextOverrides })
}
</script>
