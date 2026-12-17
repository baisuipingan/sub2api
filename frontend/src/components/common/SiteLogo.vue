<template>
  <img
    :src="src || '/logo.svg'"
    :alt="alt ?? 'Logo'"
    class="shrink-0 object-contain"
    :class="{ 'dark:brightness-0 dark:invert': src }"
  />
</template>

<script setup lang="ts">
defineProps<{ src: string; alt?: string }>()
</script>
