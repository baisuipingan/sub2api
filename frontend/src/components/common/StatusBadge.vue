<template>
  <div class="flex items-center gap-1.5">
    <span
      :class="[
        'inline-block h-2 w-2 rounded-full',
        variantClass
      ]"
    ></span>
    <span class="text-sm text-[#121537] dark:text-[#d5dbe6]">
      {{ label }}
    </span>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{
  status: string
  label: string
}>()

const variantClass = computed(() => {
  switch (props.status) {
    case 'active':
    case 'success':
      return 'bg-[#52ca89]'
    case 'disabled':
    case 'inactive':
    case 'warning':
      return 'bg-[#e7b940]'
    case 'error':
    case 'danger':
      return 'bg-[#ca5252]'
    default:
      return 'bg-[#a2a5b5]'
  }
})
</script>
