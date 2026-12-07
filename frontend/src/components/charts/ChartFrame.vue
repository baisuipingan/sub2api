<template>
  <div class="oxa-frame" dir="ltr">
    <div class="oxa-frame-plot">
      <div v-for="tick in ticks" :key="tick" class="oxa-frame-row">
        <span class="oxa-frame-tick">{{ tick }}</span>
        <span class="oxa-frame-line" />
      </div>
      <p v-if="caption" class="oxa-frame-caption">{{ caption }}</p>
    </div>
    <div class="oxa-frame-x" aria-hidden="true">
      <span v-for="(label, index) in axis" :key="`${label}-${index}`">{{ label }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{
  caption?: string
  labels?: string[]
}>()

const ticks = ['2', '1.8', '1.6', '1.4', '1.2', '1', '0.8', '0.6', '0.4', '0.2', '0']
const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

const axis = computed(() => {
  if (props.labels?.length) return props.labels
  const end = new Date()
  end.setHours(0, 0, 0, 0)
  const start = new Date(end)
  start.setDate(end.getDate() - 14)
  const labels: string[] = []
  for (const date = new Date(start); date <= end; date.setDate(date.getDate() + 1)) {
    labels.push(`${String(date.getDate()).padStart(2, '0')} ${months[date.getMonth()]}`)
  }
  return labels
})
</script>
