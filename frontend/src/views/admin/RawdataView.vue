<template>
  <AppLayout>
    <div class="mx-auto max-w-6xl space-y-6">
      <!-- OxaPay 风格顶部 Tab 切换（数据包管理 / 采集配置） -->
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div
          class="inline-flex rounded-xl border border-gray-200/80 bg-white p-1 shadow-xs dark:border-dark-700 dark:bg-dark-800"
          role="tablist"
        >
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'batches'"
            class="rounded-lg px-4 py-2 text-sm font-medium transition-colors"
            :class="
              activeTab === 'batches'
                ? 'bg-primary-600 text-white shadow-xs'
                : 'text-gray-600 hover:text-gray-900 dark:text-gray-300 dark:hover:text-white'
            "
            @click="activeTab = 'batches'"
          >
            {{ t('admin.settings.rawdata.tabBatches') }}
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'config'"
            class="rounded-lg px-4 py-2 text-sm font-medium transition-colors"
            :class="
              activeTab === 'config'
                ? 'bg-primary-600 text-white shadow-xs'
                : 'text-gray-600 hover:text-gray-900 dark:text-gray-300 dark:hover:text-white'
            "
            @click="activeTab = 'config'"
          >
            {{ t('admin.settings.rawdata.tabConfig') }}
          </button>
        </div>
      </div>

      <!-- 复用单一 RawdataSettings 实例，切换 Tab 时保留已加载状态不重复请求 -->
      <RawdataSettings :section="activeTab" />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import RawdataSettings from '@/views/admin/settings/RawdataSettings.vue'

const { t } = useI18n()
// 默认停留在日常高频的「数据包管理」Tab
const activeTab = ref<'batches' | 'config'>('batches')
</script>
