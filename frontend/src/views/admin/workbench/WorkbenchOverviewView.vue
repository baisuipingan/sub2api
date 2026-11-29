<template>
  <AppLayout>
    <div class="space-y-5" :aria-busy="loading" data-testid="workbench-overview">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h2 class="text-xl font-semibold text-gray-900 dark:text-white">{{ t('admin.workbench.overviewTitle') }}</h2>
        <button type="button" class="btn btn-secondary" :disabled="loading" @click="load">
          <Icon name="refresh" class="mr-1.5" :class="{ 'animate-spin': loading }" />{{ t('common.refresh') }}
        </button>
      </div>

      <LoadingSpinner v-if="loading" />
      <section v-else-if="storage" class="card p-4 sm:p-5" aria-labelledby="workbench-storage-usage">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h3 id="workbench-storage-usage" class="font-semibold text-gray-900 dark:text-white">{{ t('admin.workbench.overview.officeFiles') }}</h3>
          <RouterLink to="/admin/workbench/files" class="text-sm text-primary-600 hover:underline dark:text-primary-400">
            {{ t('admin.workbench.overview.userFiles') }}
          </RouterLink>
        </div>
        <dl class="mt-3 grid grid-cols-2 gap-4">
          <div>
            <dt class="text-xs text-gray-500 dark:text-dark-400">{{ t('admin.workbench.overview.availableFiles') }}</dt>
            <dd class="mt-1 text-lg font-semibold tabular-nums">{{ storage.resource_count.toLocaleString(locale) }}</dd>
          </div>
          <div>
            <dt class="text-xs text-gray-500 dark:text-dark-400">{{ t('admin.workbench.overview.fileStorage') }}</dt>
            <dd class="mt-1 break-words text-lg font-semibold tabular-nums">{{ formatBytes(storage.used_bytes, 1) }}</dd>
          </div>
        </dl>
      </section>
      <p v-else class="card p-4 text-sm text-red-600 dark:text-red-400" role="alert">{{ t('admin.workbench.overview.storageLoadFailed') }}</p>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { getWorkbenchStorageUsage, type WorkbenchStorageUsage } from '@/api/admin/workbench'
import { formatBytes } from '@/utils/format'

const { t, locale } = useI18n()
const storage = ref<WorkbenchStorageUsage>()
const loading = ref(true)
let controller: AbortController | undefined

async function load() {
  controller?.abort()
  const request = new AbortController()
  controller = request
  loading.value = true
  try {
    const result = await getWorkbenchStorageUsage(request.signal)
    if (!request.signal.aborted) storage.value = result
  } catch {
    if (!request.signal.aborted) storage.value = undefined
  } finally {
    if (!request.signal.aborted) loading.value = false
  }
}

onMounted(load)
onBeforeUnmount(() => controller?.abort())
</script>
