<template>
  
    <div class="oxa-usage-page" :aria-busy="loading" data-testid="workbench-overview">
      <LoadingSpinner v-if="loading" />
      <section v-else-if="storage" class="card oxa-panel" aria-labelledby="workbench-storage-usage">
        <header class="oxa-panel-head">
          <div>
            <h3 id="workbench-storage-usage">{{ t('admin.workbench.overview.officeFiles') }}</h3>
            <p>{{ t('admin.workbench.overviewTitle') }}</p>
          </div>
          <div class="oxa-panel-tools">
            <RouterLink to="/admin/workbench/files" class="oxa-filter-btn">{{ t('admin.workbench.overview.userFiles') }}</RouterLink>
            <button type="button" class="oxa-icon-btn" :disabled="loading" :aria-label="t('common.refresh')" @click="load">
              <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
            </button>
          </div>
        </header>
        <dl class="oxa-stats">
          <div class="oxa-metric">
            <dt>{{ t('admin.workbench.overview.availableFiles') }}</dt>
            <strong>{{ storage.resource_count.toLocaleString(locale) }}</strong>
          </div>
          <div class="oxa-metric">
            <dt>{{ t('admin.workbench.overview.fileStorage') }}</dt>
            <strong>{{ formatBytes(storage.used_bytes, 1) }}</strong>
          </div>
        </dl>
      </section>
      <p v-else class="card p-4 text-sm text-red-600 dark:text-red-400" role="alert">{{ t('admin.workbench.overview.storageLoadFailed') }}</p>
    </div>
  
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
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
