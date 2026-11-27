<template>
  <AppLayout>
    <div class="space-y-5" :aria-busy="loading" data-testid="workbench-overview">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h2 class="text-xl font-semibold text-gray-900 dark:text-white">{{ t('admin.workbench.overviewTitle') }}</h2>
        <div class="flex flex-wrap items-center gap-2">
          <div class="w-36 sm:w-40">
            <Select :model-value="days" :options="periodOptions" :aria-label="t('admin.workbench.period')" @update:model-value="days = Number($event) as WorkbenchDays" />
          </div>
          <button type="button" class="btn btn-secondary" :disabled="loading" @click="load">
            <Icon name="refresh" class="mr-1.5" :class="{ 'animate-spin': loading }" />{{ t('common.refresh') }}
          </button>
        </div>
      </div>

      <LoadingSpinner v-if="loading" />
      <template v-else>
        <WorkbenchChatOverview v-if="chat" :overview="chat" />
        <p v-else class="card p-4 text-sm text-red-600 dark:text-red-400" role="alert">{{ t('admin.workbench.overview.chatLoadFailed') }}</p>

      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import Select from '@/components/common/Select.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { getWorkbenchChatOverview, type WorkbenchChatOverview as ChatOverview, type WorkbenchDays } from '@/api/admin/workbench'
import WorkbenchChatOverview from './WorkbenchChatOverview.vue'

const { t } = useI18n()
const days = ref<WorkbenchDays>(7)
const chat = ref<ChatOverview>()
const loading = ref(true)
let controller: AbortController | undefined

const periodOptions = computed(() => ([7, 30, 90] as const).map(value => ({
  value, label: t('admin.workbench.days', { days: value }),
})))

async function load() {
  controller?.abort()
  const request = new AbortController()
  controller = request
  loading.value = true
  try {
    const result = await getWorkbenchChatOverview(days.value, request.signal)
    if (!request.signal.aborted) chat.value = result
  } catch {
    if (!request.signal.aborted) chat.value = undefined
  } finally {
    if (!request.signal.aborted) loading.value = false
  }
}

watch(days, load, { immediate: true })
onBeforeUnmount(() => controller?.abort())
</script>
