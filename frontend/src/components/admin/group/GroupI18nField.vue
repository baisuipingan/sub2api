<template>
  <div>
    <div class="mb-1.5 flex items-center justify-between gap-2">
      <label class="input-label mb-0">{{ label }}</label>
      <div class="flex flex-wrap items-center gap-1.5">
        <!-- 直观展示已配译文胶囊，提示管理员该字段支持中英文双语 -->
        <div class="flex items-center gap-1" aria-hidden="true">
          <span
            v-for="pill in localeStatusPills"
            :key="pill.code"
            class="inline-flex items-center rounded-md px-1.5 py-0.5 text-[10px] font-medium leading-none"
            :class="
              pill.filled
                ? 'bg-blue-50 text-blue-700 ring-1 ring-inset ring-blue-600/20 dark:bg-blue-900/30 dark:text-blue-300 dark:ring-blue-400/25'
                : 'bg-gray-100 text-gray-400 dark:bg-dark-700 dark:text-dark-400'
            "
          >
            {{ pill.shortLabel }}{{ pill.filled ? ' ✓' : '' }}
          </span>
        </div>
        <button
          v-if="canShowAITranslate"
          type="button"
          data-testid="group-ai-translate-btn"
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
        <div ref="menuRef" class="relative">
        <button
          type="button"
          data-testid="group-i18n-menu"
          class="flex items-center gap-1.5 rounded-lg px-2 py-1 text-xs font-medium transition-colors"
          :class="
            activeLocale
              ? 'bg-primary-50 text-primary-600 dark:bg-primary-900/20 dark:text-primary-400'
              : 'text-gray-500 hover:bg-gray-100 hover:text-gray-700 dark:text-dark-400 dark:hover:bg-dark-700 dark:hover:text-gray-200'
          "
          :aria-expanded="menuOpen"
          @click="menuOpen = !menuOpen"
        >
          <Icon name="globe" size="sm" />
          <span>{{ activeLabel }}</span>
          <Icon
            name="chevronDown"
            size="xs"
            class="transition-transform duration-200"
            :class="{ 'rotate-180': menuOpen }"
          />
        </button>
        <div v-if="menuOpen" class="dropdown right-0 mt-1 min-w-[10rem]">
          <button
            v-for="option in options"
            :key="option.code"
            type="button"
            :data-locale="option.code || 'default'"
            class="dropdown-item w-full whitespace-nowrap text-left"
            :class="{
              'bg-primary-50 text-primary-600 dark:bg-primary-900/20 dark:text-primary-400':
                option.active
            }"
            @click="selectLocale(option.code)"
          >
            <span>{{ option.label }}</span>
            <Icon v-if="option.active" name="check" size="sm" class="ml-auto text-primary-500" />
          </button>
        </div>
      </div>
      </div>
    </div>
    <textarea
      v-if="multiline"
      v-bind="$attrs"
      ref="controlRef"
      class="input"
      :value="currentValue"
      :required="required && !activeLocale"
      :placeholder="currentPlaceholder"
      @input="onInput"
    ></textarea>
    <input
      v-else
      v-bind="$attrs"
      ref="controlRef"
      type="text"
      class="input"
      :value="currentValue"
      :required="required && !activeLocale"
      :placeholder="currentPlaceholder"
      @input="onInput"
    />
    <p v-if="translateError" class="mt-1 text-xs text-red-500 dark:text-red-400" role="alert">
      {{ translateError }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { availableLocales } from '@/i18n'
import type { GroupI18n } from '@/types'
import { useAdminAITranslate } from '@/composables/useAdminAITranslate'
import { extractApiErrorMessage } from '@/utils/apiError'

// 透传的属性（rows、data-tour 等）落在输入控件上，而不是外层容器
defineOptions({ inheritAttrs: false })

const props = withDefaults(
  defineProps<{
    label: string
    /** 默认内容，即分组自身的 name / description */
    modelValue: string
    /** 全部语言的译文；本组件只读写其中的 field 字段 */
    i18n: GroupI18n
    field: 'name' | 'description'
    multiline?: boolean
    /** 仅约束默认内容，译文始终可留空 */
    required?: boolean
    placeholder?: string
    /** 可选 AI 翻译上下文标识；留空时不展示翻译按钮 */
    translateContext?: string
  }>(),
  { multiline: false, required: false, placeholder: '', translateContext: '' }
)

const emit = defineEmits<{
  'update:modelValue': [value: string]
  'update:i18n': [value: GroupI18n]
}>()

const { t } = useI18n()

// 输入控件当前编辑的版本：空串为默认内容，其余为界面语言代码
const activeLocale = ref('')
const translating = ref(false)
const translateError = ref('')
const { aiTranslateEnabled, ensureAITranslateStatus, translateFieldText } = useAdminAITranslate()

const canShowAITranslate = computed(
  () => Boolean(props.translateContext && aiTranslateEnabled.value && activeLocale.value)
)

const options = computed(() => [
  {
    code: '',
    label: t('admin.groups.i18nField.default'),
    active: activeLocale.value === ''
  },
  ...availableLocales.map((locale) => ({
    code: locale.code as string,
    label: t(
      props.i18n[locale.code]?.[props.field]
        ? 'admin.groups.i18nField.edit'
        : 'admin.groups.i18nField.add',
      { language: locale.name }
    ),
    active: activeLocale.value === locale.code
  }))
])

const activeLocaleName = computed(
  () => availableLocales.find((locale) => locale.code === activeLocale.value)?.name ?? ''
)

const activeLabel = computed(
  () => activeLocaleName.value || t('admin.groups.i18nField.default')
)

// 状态胶囊（仅显示已填写的语种；如果全未填写则显示柔和未配提示）
const localeStatusPills = computed(() => {
  const filled = availableLocales
    .filter((locale) => Boolean(props.i18n[locale.code]?.[props.field]?.trim()))
    .map((locale) => ({
      code: locale.code as string,
      shortLabel: locale.code === 'en' ? 'EN' : locale.name,
      filled: true
    }))
  if (filled.length > 0) return filled
  return [{ code: 'none', shortLabel: t('common.i18nField.untranslated'), filled: false }]
})

const currentValue = computed(() =>
  activeLocale.value ? (props.i18n[activeLocale.value]?.[props.field] ?? '') : props.modelValue
)

const currentPlaceholder = computed(() =>
  activeLocale.value
    ? t('admin.groups.i18nField.placeholder', { language: activeLocaleName.value })
    : props.placeholder
)

function onInput(event: Event) {
  translateError.value = ''
  const value = (event.target as HTMLInputElement | HTMLTextAreaElement).value
  if (!activeLocale.value) {
    emit('update:modelValue', value)
    return
  }
  emit('update:i18n', {
    ...props.i18n,
    [activeLocale.value]: { ...props.i18n[activeLocale.value], [props.field]: value }
  })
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
    emit('update:i18n', {
      ...props.i18n,
      [targetLocale]: { ...props.i18n[targetLocale], [props.field]: translated }
    })
    await nextTick()
    controlRef.value?.focus()
  } catch (err: unknown) {
    translateError.value = extractApiErrorMessage(err, t('common.i18nField.translateFailed'))
  } finally {
    translating.value = false
  }
}

const controlRef = ref<HTMLInputElement | HTMLTextAreaElement | null>(null)

async function selectLocale(code: string) {
  translateError.value = ''
  menuOpen.value = false
  activeLocale.value = code
  await nextTick()
  controlRef.value?.focus()
}

const menuOpen = ref(false)
const menuRef = ref<HTMLElement | null>(null)

function handleClickOutside(event: MouseEvent) {
  if (menuRef.value && !menuRef.value.contains(event.target as Node)) {
    menuOpen.value = false
  }
}

onMounted(() => {
  document.addEventListener('click', handleClickOutside)
  if (props.translateContext) {
    void ensureAITranslateStatus()
  }
})

onBeforeUnmount(() => {
  document.removeEventListener('click', handleClickOutside)
})
</script>
