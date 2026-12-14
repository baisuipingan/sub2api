<template>
  <div class="space-y-6">
    <section v-if="!config" class="card p-6">
      <p v-if="loadError" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ loadError }}</p>
      <p v-else class="text-sm text-gray-500 dark:text-gray-400" role="status">{{ t('common.loading') }}</p>
      <button v-if="loadError" type="button" class="btn btn-secondary btn-sm mt-3" :disabled="loading" @click="load">
        {{ t('admin.settings.rawdata.reload') }}
      </button>
    </section>

    <template v-else>
      <div
        v-if="conflict"
        class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-300"
        role="alert"
        data-testid="rawdata-conflict"
      >
        <span>{{ t('admin.settings.rawdata.conflict') }}</span>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="load">
          {{ t('admin.settings.rawdata.reload') }}
        </button>
      </div>

      <!-- 两个 Tab 都保持挂载，切换时保留未保存的配置 -->
      <RawdataDataTab
        v-show="section === 'data'"
        :config="config"
        :active="section === 'data'"
        :step-up="stepUp"
        :locked="conflict"
        @config-updated="config = $event"
        @conflict="conflict = true"
      />
      <RawdataConfigTab
        v-show="section === 'config'"
        :config="config"
        :groups="groups"
        :step-up="stepUp"
        :locked="conflict"
        @saved="config = $event"
        @conflict="conflict = true"
      />
    </template>

    <TotpStepUpDialog :controller="stepUp" />
  </div>
</template>

<script setup lang="ts">
import { onDeactivated, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { getCachedAdminGroups } from '@/stores/metadataCache'
import * as rawdataAPI from '@/api/admin/rawdata'
import type { RawdataConfig } from '@/api/admin/rawdata'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { useStepUp } from '@/composables/useStepUp'
import type { AdminGroup } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'
import RawdataConfigTab from './rawdata/RawdataConfigTab.vue'
import RawdataDataTab from './rawdata/RawdataDataTab.vue'

withDefaults(defineProps<{ section?: 'data' | 'config' }>(), { section: 'data' })

const { t } = useI18n()
const stepUp = useStepUp()
const config = ref<RawdataConfig | null>(null)
const groups = ref<AdminGroup[]>([])
const conflict = ref(false)
const loading = ref(false)
const loadError = ref('')

async function load() {
  if (loading.value) return
  loading.value = true
  loadError.value = ''
  try {
    const [settings, availableGroups] = await Promise.all([
      rawdataAPI.getConfig(),
      getCachedAdminGroups({ fetcher: () => adminAPI.groups.getAll() }),
    ])
    groups.value = availableGroups
    config.value = settings
    conflict.value = false
  } catch (error) {
    loadError.value = extractApiErrorMessage(error, t('admin.settings.rawdata.loadFailed'))
  } finally {
    loading.value = false
  }
}

onMounted(load)
onDeactivated(() => stepUp.onCancel())
</script>
