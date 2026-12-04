<template>
  <BaseDialog :show="open" :title="title" :close-label="t('common.cancel')" variant="filter" close-on-click-outside @close="emit('close')">
    <slot />
    <template #footer>
      <button type="button" class="oxa-filter-reset" @click="emit('reset')">{{ t('common.reset') }}</button>
      <button type="button" class="oxa-filter-apply" @click="emit('apply')">{{ t('common.apply') }}</button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import BaseDialog from './BaseDialog.vue'

defineProps<{ open: boolean; title: string }>()
const emit = defineEmits<{ close: []; reset: []; apply: [] }>()
const { t } = useI18n()
</script>

<style>
.oxa-filter-overlay {
  overflow-y: auto;
  overscroll-behavior: contain;
}

.oxa-filter-card button:focus-visible {
  outline: 2px solid #3478f6;
  outline-offset: 2px;
}
</style>
