<template>
  <div>
    <div v-if="label || showLocaleTabs" class="mb-1.5 flex flex-wrap items-center justify-between gap-2">
      <label
        v-if="label"
        :for="inputId"
        :class="labelClass || 'block text-sm font-medium text-gray-700 dark:text-gray-300'"
      >
        {{ label }}
        <span v-if="required" class="text-red-500">*</span>
      </label>

      <div v-if="showLocaleTabs" class="ml-auto flex flex-wrap items-center gap-1.5">
        <button
          v-if="canShowAITranslate"
          type="button"
          data-testid="localized-ai-translate-btn"
          :disabled="translating"
          class="inline-flex items-center gap-1 rounded-md border border-indigo-200 bg-indigo-50/80 px-2 py-0.5 text-[11px] font-medium text-indigo-700 transition-colors hover:bg-indigo-100 disabled:cursor-not-allowed disabled:opacity-60 dark:border-indigo-500/30 dark:bg-indigo-500/15 dark:text-indigo-300 dark:hover:bg-indigo-500/25"
          @click="handleAITranslate"
        >
          <span v-if="translating" class="inline-block h-3 w-3 animate-spin rounded-full border-2 border-indigo-500 border-t-transparent" />
          <span v-else aria-hidden="true">✨</span>
          <span>{{ translating ? t('common.i18nField.translating') : t('common.i18nField.aiTranslate') }}</span>
        </button>

        <!-- 扩展操作插槽 -->
        <slot name="actions" :active-locale="activeLocale" :default-text="modelValue" />

        <!-- 轻量语种切页胶囊：默认 | 中文 | English，已填语言带绿点标识 -->
        <div
          class="inline-flex items-center rounded-lg border border-gray-200 bg-gray-100/80 p-0.5 dark:border-dark-600 dark:bg-dark-800"
          role="tablist"
        >
          <button
            type="button"
            role="tab"
            data-locale="default"
            :aria-selected="activeLocale === ''"
            class="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-[11px] font-medium transition-colors"
            :class="
              activeLocale === ''
                ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                : 'text-gray-500 hover:text-gray-700 dark:text-dark-400 dark:hover:text-gray-200'
            "
            @click="selectLocale('')"
          >
            <span>{{ t('common.i18nField.default') }}</span>
            <span
              v-if="Boolean(modelValue && modelValue.trim())"
              class="h-1.5 w-1.5 rounded-full bg-emerald-500"
            />
          </button>

          <button
            v-for="loc in availableLocales"
            :key="loc.code"
            type="button"
            role="tab"
            :data-locale="loc.code"
            :aria-selected="activeLocale === loc.code"
            class="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-[11px] font-medium transition-colors"
            :class="
              activeLocale === loc.code
                ? 'bg-white text-primary-600 shadow-sm dark:bg-dark-700 dark:text-primary-400'
                : 'text-gray-500 hover:text-gray-700 dark:text-dark-400 dark:hover:text-gray-200'
            "
            @click="selectLocale(loc.code)"
          >
            <span>{{ loc.code === 'en' ? 'EN' : loc.name }}</span>
            <span
              v-if="Boolean(getTranslation(loc.code).trim())"
              class="h-1.5 w-1.5 rounded-full bg-emerald-500"
            />
          </button>
        </div>
      </div>
    </div>

    <textarea
      v-if="multiline"
      v-bind="$attrs"
      :id="inputId"
      ref="controlRef"
      :class="controlClass"
      :value="currentValue"
      :required="required && !activeLocale"
      :placeholder="currentPlaceholder"
      @input="onInput"
    ></textarea>
    <input
      v-else
      v-bind="$attrs"
      :id="inputId"
      ref="controlRef"
      type="text"
      :class="controlClass"
      :value="currentValue"
      :required="required && !activeLocale"
      :placeholder="currentPlaceholder"
      @input="onInput"
    />

    <p v-if="activeLocale" class="mt-1 text-[11px] text-gray-400 dark:text-dark-400">
      {{ t('common.i18nField.fallbackHint') }}
    </p>
    <p v-if="translateError" class="mt-1 text-xs text-red-500 dark:text-red-400" role="alert">
      {{ translateError }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, useAttrs } from 'vue'
import { useI18n } from 'vue-i18n'
import { availableLocales } from '@/i18n'
import { useAdminAITranslate } from '@/composables/useAdminAITranslate'
import { extractApiErrorMessage } from '@/utils/apiError'

// 属性（rows、maxlength、data-testid 等）直接透传给内部输入框
defineOptions({ inheritAttrs: false })

type I18nMapValue = Record<string, string | object | undefined>

const props = withDefaults(
  defineProps<{
    label?: string
    labelClass?: string
    /** 默认原文（v-model） */
    modelValue: string
    /** 多语言映射：单字段模式传 Record<string, string>；对象模式配合 field 传 Record<string, Record<string, string>> */
    i18n?: I18nMapValue
    /** 对象模式下的子字段名（例如 'title' / 'content' / 'name' / 'description'）；留空表示单字段模式 */
    field?: string
    multiline?: boolean
    required?: boolean
    placeholder?: string
    inputClass?: string
    showLocaleTabs?: boolean
    /** 可选 AI 翻译上下文标识；留空时不显示「✨ AI 翻译」按钮也不发起状态探针 */
    translateContext?: string
  }>(),
  {
    label: '',
    labelClass: '',
    i18n: () => ({}),
    field: '',
    multiline: false,
    required: false,
    placeholder: '',
    inputClass: 'input',
    showLocaleTabs: true,
    translateContext: '',
  }
)

const emit = defineEmits<{
  'update:modelValue': [value: string]
  'update:i18n': [value: Record<string, any>]
}>()

const attrs = useAttrs()
const { t } = useI18n()

const activeLocale = ref('')
const controlRef = ref<HTMLInputElement | HTMLTextAreaElement | null>(null)
const translating = ref(false)
const translateError = ref('')
const { aiTranslateEnabled, ensureAITranslateStatus, translateFieldText } = useAdminAITranslate()

const canShowAITranslate = computed(
  () => Boolean(props.translateContext && aiTranslateEnabled.value && activeLocale.value)
)

onMounted(() => {
  if (props.translateContext) {
    void ensureAITranslateStatus()
  }
})

const inputId = computed(() => (typeof attrs.id === 'string' ? attrs.id : undefined))
const controlClass = computed(() => {
  const extraClass = attrs.class
  return extraClass ? [props.inputClass, extraClass] : props.inputClass
})

const activeLocaleName = computed(
  () => availableLocales.find((loc) => loc.code === activeLocale.value)?.name ?? ''
)

function getTranslation(localeCode: string): string {
  const map = props.i18n ?? {}
  if (!props.field) {
    const val = map[localeCode]
    return typeof val === 'string' ? val : ''
  }
  const entry = map[localeCode]
  if (entry && typeof entry === 'object') {
    const val = (entry as Record<string, unknown>)[props.field]
    return typeof val === 'string' ? val : ''
  }
  return ''
}

const currentValue = computed(() =>
  activeLocale.value ? getTranslation(activeLocale.value) : props.modelValue
)

const currentPlaceholder = computed(() =>
  activeLocale.value
    ? t('common.i18nField.placeholder', { language: activeLocaleName.value })
    : props.placeholder
)

function updateLocaleTranslation(localeCode: string, value: string) {
  const nextMap: Record<string, any> = { ...(props.i18n ?? {}) }
  if (!props.field) {
    if (value) {
      nextMap[localeCode] = value
    } else {
      delete nextMap[localeCode]
    }
    emit('update:i18n', nextMap)
    return
  }

  const existingEntry = nextMap[localeCode]
  const entryObj: Record<string, any> =
    existingEntry && typeof existingEntry === 'object' ? { ...existingEntry } : {}
  if (value) {
    entryObj[props.field] = value
  } else {
    delete entryObj[props.field]
  }
  if (Object.keys(entryObj).length > 0) {
    nextMap[localeCode] = entryObj
  } else {
    delete nextMap[localeCode]
  }
  emit('update:i18n', nextMap)
}

function onInput(event: Event) {
  translateError.value = ''
  const value = (event.target as HTMLInputElement | HTMLTextAreaElement).value
  if (!activeLocale.value) {
    emit('update:modelValue', value)
    return
  }
  updateLocaleTranslation(activeLocale.value, value)
}

async function handleAITranslate() {
  if (!activeLocale.value || translating.value) return
  translateError.value = ''
  if (!props.modelValue?.trim()) {
    translateError.value = t('common.i18nField.translateEmptySource')
    return
  }
  const targetLocale = activeLocale.value
  translating.value = true
  try {
    const translated = await translateFieldText({
      text: props.modelValue,
      target_locale: targetLocale,
      context: props.translateContext || undefined,
    })
    updateLocaleTranslation(targetLocale, translated)
    await nextTick()
    controlRef.value?.focus()
  } catch (err: unknown) {
    translateError.value = extractApiErrorMessage(err, t('common.i18nField.translateFailed'))
  } finally {
    translating.value = false
  }
}

async function selectLocale(code: string) {
  translateError.value = ''
  activeLocale.value = code
  await nextTick()
  controlRef.value?.focus()
}
</script>
