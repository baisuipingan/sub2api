<template>
  <ConfirmDialog
    :show="confirmState.open"
    :title="resolvedTitle"
    :message="confirmState.message"
    :confirm-text="confirmState.confirmText || undefined"
    :cancel-text="confirmState.cancelText || undefined"
    :danger="confirmState.danger"
    @confirm="resolveConfirm(true)"
    @cancel="resolveConfirm(false)"
  />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import ConfirmDialog from './ConfirmDialog.vue'
import { confirmState, resolveConfirm } from '@/composables/useConfirm'

const { t } = useI18n()

const resolvedTitle = computed(() => confirmState.title || t('common.confirm'))
</script>
