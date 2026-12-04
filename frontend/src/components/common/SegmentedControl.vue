<template>
  <div
    class="oxa-seg2"
    :class="[`is-${size}`, block ? 'is-block' : '']"
    :role="control === 'radio' ? 'radiogroup' : 'tablist'"
  >
    <div class="oxa-seg2-track">
      <div class="oxa-seg2-pill" :style="pillStyle" aria-hidden="true"></div>
      <button
        v-for="option in options"
        :key="option.value"
        type="button"
        :role="control === 'radio' ? 'radio' : 'tab'"
        class="oxa-seg2-btn"
        :data-testid="option.testId"
        :aria-selected="control === 'radio' ? undefined : option.value === modelValue"
        :aria-checked="control === 'radio' ? option.value === modelValue : undefined"
        @click="choose(option.value)"
      >
        <slot name="option" :option="option">{{ option.label }}</slot>
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'

export interface SegmentOption {
  value: string
  label: string
  testId?: string
}

const props = withDefaults(defineProps<{
  modelValue: string
  options: SegmentOption[]
  size?: 'sm' | 'md'
  block?: boolean
  control?: 'tab' | 'radio'
}>(), {
  size: 'sm',
  block: false,
  control: 'tab',
})

const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

const index = computed(() => {
  const found = props.options.findIndex((option) => option.value === props.modelValue)
  return found < 0 ? 0 : found
})

const pillStyle = computed(() => {
  const count = Math.max(props.options.length, 1)
  return {
    width: `calc(100% / ${count})`,
    left: `calc((100% / ${count}) * ${index.value})`,
  }
})

function choose(value: string) {
  if (value === props.modelValue) return
  emit('update:modelValue', value)
}
</script>
