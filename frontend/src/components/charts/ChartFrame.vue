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
  color: #656b82;
  text-align: center;
}

.oxa-frame-caption span {
  border-radius: 6px;
  background: #fff;
  padding: 4px 10px;
}

.dark .oxa-frame-caption {
  color: #a2a5b5;
}

.dark .oxa-frame-caption span {
  background: #151520;
}
</style>
