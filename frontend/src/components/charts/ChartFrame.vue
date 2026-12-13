<template>
  <div class="oxa-frame">
    <div class="oxa-frame-plot" aria-hidden="true">
      <span v-for="line in 7" :key="line" class="oxa-frame-line" />
    </div>
    <p class="oxa-frame-caption" :role="error ? 'alert' : 'status'">
      <span>{{ caption }}</span>
    </p>
  </div>
</template>

<script setup lang="ts">
defineProps<{
  caption: string
  error?: boolean
}>()
</script>

<style scoped>
.oxa-frame {
  position: relative;
}

.oxa-frame-caption {
  inset: 0;
  padding: 0 12px;
  color: var(--oxa-caption);
  text-align: center;
}

.oxa-frame-caption span {
  border-radius: 6px;
  background: var(--oxa-card);
  padding: 4px 10px;
}
</style>
