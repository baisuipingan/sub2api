<template>
  <div>
    <div
      class="input flex min-h-[2.75rem] w-full cursor-text flex-wrap items-center gap-1.5 py-1.5"
      :class="{ 'cursor-not-allowed opacity-60': disabled }"
      @click="inputRef?.focus()"
    >
      <span
        v-for="item in modelValue"
        :key="item"
        class="inline-flex items-center gap-1 rounded-md bg-gray-100 px-2 py-0.5 font-mono text-xs text-gray-800 dark:bg-dark-700 dark:text-gray-100"
        data-testid="rawdata-model-tag"
      >
        {{ item }}
        <button
          type="button"
          class="text-gray-400 hover:text-red-600 dark:text-gray-500 dark:hover:text-red-400"
          :disabled="disabled"
          :aria-label="t('admin.settings.rawdata.config.removeModel', { model: item })"
          @click.stop="remove(item)"
        >
          ✕
        </button>
      </span>
      <input
        :id="id"
        ref="inputRef"
        v-model="draft"
        type="text"
        class="min-w-[10rem] flex-1 border-0 bg-transparent p-0 font-mono text-xs text-gray-900 placeholder:text-gray-400 focus:outline-none focus:ring-0 dark:text-white"
        :placeholder="modelValue.length ? '' : t('admin.settings.rawdata.config.modelsPlaceholder')"
        :disabled="disabled"
        :aria-describedby="describedby"
        autocomplete="off"
        spellcheck="false"
        @keydown="onKeydown"
        @paste="onPaste"
        @input="onInput"
        @blur="commit()"
      />
    </div>
    <p v-if="rejected.length" class="mt-1.5 text-xs text-red-600 dark:text-red-400" role="alert" data-testid="rawdata-model-rejected">
      {{ t('admin.settings.rawdata.config.invalidModels', { models: rejected.join(', ') }) }}
    </p>
    <p v-if="overLimit" class="mt-1.5 text-xs text-red-600 dark:text-red-400" role="alert">
      {{ t('admin.settings.rawdata.config.tooManyModels', { max: MAX_MODELS }) }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MAX_MODELS, parseModelInput } from './shared'

const props = withDefaults(defineProps<{
  modelValue: string[]
  id?: string
  disabled?: boolean
  describedby?: string
}>(), {
  id: undefined,
  disabled: false,
  describedby: undefined,
})
const emit = defineEmits<{ 'update:modelValue': [value: string[]] }>()

const { t } = useI18n()
const inputRef = ref<HTMLInputElement | null>(null)
const draft = ref('')
const rejected = ref<string[]>([])
const overLimit = ref(false)

const SEPARATOR = /[\s,，;；]/

/** 把输入框里的文本拆成标签；无效的模型 ID 不加入，单独列出提示 */
function commit(text = draft.value) {
  draft.value = ''
  const { valid, invalid } = parseModelInput(text)
  rejected.value = invalid
  if (!valid.length) return
  const next = [...props.modelValue]
  for (const item of valid) {
    if (!next.includes(item)) next.push(item)
  }
  overLimit.value = next.length > MAX_MODELS
  const limited = next.slice(0, MAX_MODELS)
  if (limited.length !== props.modelValue.length) emit('update:modelValue', limited)
}

function remove(item: string) {
  overLimit.value = false
  emit('update:modelValue', props.modelValue.filter(model => model !== item))
}

function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Enter' || event.key === ',' || event.key === '，') {
    event.preventDefault()
    commit()
  } else if (event.key === 'Backspace' && !draft.value && props.modelValue.length) {
    remove(props.modelValue[props.modelValue.length - 1])
  }
}

function onPaste(event: ClipboardEvent) {
  const text = event.clipboardData?.getData('text')
  if (!text) return
  event.preventDefault()
  commit(`${draft.value} ${text}`)
}

function onInput() {
  // 输入或粘贴后包含分隔符时立即拆分，末尾未完成的部分留在输入框
  if (!SEPARATOR.test(draft.value)) return
  const parts = draft.value.split(SEPARATOR)
  const tail = parts.pop() ?? ''
  commit(parts.join(' '))
  draft.value = tail
}
</script>
