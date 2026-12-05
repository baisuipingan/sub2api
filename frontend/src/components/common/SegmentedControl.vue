<template>
  <div
    class="oxa-seg2"
    :class="[`is-${size}`, block ? 'is-block' : '']"
    :role="control === 'radio' ? 'radiogroup' : 'tablist'"
  >
    <div class="oxa-seg2-track">
      <div class="oxa-seg2-pill" :style="pillStyle" aria-hidden="true"></div>
      <button
        v-for="(option, optionIndex) in options"
        :key="option.value"
        type="button"
        :role="control === 'radio' ? 'radio' : 'tab'"
        class="oxa-seg2-btn"
        :data-testid="option.testId"
        :aria-selected="control === 'radio' ? undefined : option.value === modelValue"
        :aria-checked="control === 'radio' ? option.value === modelValue : undefined"
        :tabindex="optionIndex === activeIndex ? 0 : -1"
        @click="choose(option.value)"
        @keydown="handleKeydown($event, optionIndex)"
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

const activeIndex = computed(() => {
  const found = props.options.findIndex((option) => option.value === props.modelValue)
  return found < 0 ? 0 : found
})

const pillStyle = computed(() => {
  const count = Math.max(props.options.length, 1)
  return {
    width: `calc(100% / ${count})`,
    left: `calc((100% / ${count}) * ${activeIndex.value})`,
  }
})

function choose(value: string) {
  if (value === props.modelValue) return
  emit('update:modelValue', value)
}

function handleKeydown(event: KeyboardEvent, index: number) {
  const count = props.options.length
  let nextIndex: number
  switch (event.key) {
    case 'ArrowLeft':
    case 'ArrowUp':
      if (event.key === 'ArrowUp' && props.control === 'tab') return
      nextIndex = (index + count - 1) % count
      break
    case 'ArrowRight':
    case 'ArrowDown':
      if (event.key === 'ArrowDown' && props.control === 'tab') return
      nextIndex = (index + 1) % count
      break
    case 'Home':
      nextIndex = 0
      break
    case 'End':
      nextIndex = count - 1
      break
    default:
      return
  }

  const option = props.options[nextIndex]
  if (!option) return
  event.preventDefault()
  const track = (event.currentTarget as HTMLButtonElement).parentElement
  track?.querySelectorAll<HTMLButtonElement>('.oxa-seg2-btn')[nextIndex]?.focus()
  choose(option.value)
}
</script>

<style scoped>
.oxa-seg2 .oxa-seg2-btn {
  color: #656b82;
  cursor: pointer;
  border-radius: 5px;
  transition: background-color 150ms ease, color 150ms ease;
}

.oxa-seg2 .oxa-seg2-btn:not([aria-selected='true']):not([aria-checked='true']):hover {
  background: #f4f6fa;
  color: #121537;
}

.oxa-seg2 .oxa-seg2-btn:not([aria-selected='true']):not([aria-checked='true']):active {
  background: #e9edf5;
  color: #121537;
}

.dark .oxa-seg2 .oxa-seg2-btn {
  color: #a2a5b5;
}

.dark .oxa-seg2 .oxa-seg2-btn:not([aria-selected='true']):not([aria-checked='true']):hover {
  background: #262633;
  color: #fff;
}

.dark .oxa-seg2 .oxa-seg2-btn:not([aria-selected='true']):not([aria-checked='true']):active {
  background: #2f3040;
  color: #fff;
}

.oxa-seg2-btn[aria-selected='true'],
.oxa-seg2-btn[aria-checked='true'] {
  color: #121537;
  font-weight: 500;
}

.dark .oxa-seg2-btn[aria-selected='true'],
.dark .oxa-seg2-btn[aria-checked='true'] {
  color: #fff;
}

.oxa-seg2-btn:focus-visible {
  outline: 2px solid #3478f6;
  outline-offset: -2px;
  border-radius: 5px;
}
</style>
