<template>
  <ResourcePreview :file="file" :files="[file]" :load-access="loadAccess" read-only hide-fullscreen
    @close="emit('close')" @preview="value => { if (!value) emit('close') }" />
  <Teleport to="body">
    <TotpStepUpDialog :controller="stepUp" />
  </Teleport>
</template>

<script setup lang="ts">
import { onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import { getWorkbenchChatResourceAccess } from '@/api/admin/workbench'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import ResourcePreview from '@/components/workbench/chat/ResourcePreview.vue'
import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason, useStepUp } from '@/composables/useStepUp'
import type { ChatArtifact } from '@/types/workbenchChat'

defineProps<{ file: ChatArtifact }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const stepUp = useStepUp()

async function loadAccess(versionId: string, variant: 'preview' | 'original', signal: AbortSignal) {
  try {
    return await stepUp.run(() => {
      signal.throwIfAborted()
      return getWorkbenchChatResourceAccess(versionId, variant, signal)
    })
  } catch (cause) {
    if (isStepUpCancelled(cause) && !signal.aborted) emit('close')
    if (isStepUpBlocked(cause)) {
      const error = stepUpBlockReason(cause)
      throw new Error(t(error === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN' ? 'stepUp.adminApiKeyForbidden' : 'stepUp.notEnabled'))
    }
    throw cause
  }
}

onBeforeUnmount(stepUp.onCancel)
</script>
