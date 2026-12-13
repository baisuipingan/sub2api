<template>
  <div class="space-y-6">
    <!-- 顶部 Tab 切换（统一全站分段器规范） -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <SegmentedControl
        :model-value="activeTab"
        :options="tabOptions"
        size="md"
        :aria-label="t('admin.settings.rawdata.title')"
        @update:model-value="activeTab = $event as 'data' | 'config'"
      />
    </div>

    <!-- 复用单一 RawdataSettings 实例，切换 Tab 时保留已加载状态不重复请求 -->
    <RawdataSettings :section="activeTab" />
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import SegmentedControl, { type SegmentOption } from '@/components/common/SegmentedControl.vue'
import RawdataSettings from '@/views/admin/settings/RawdataSettings.vue'

const { t } = useI18n()
// 默认停留在「数据」Tab
const activeTab = ref<'data' | 'config'>('data')

const tabOptions = computed<SegmentOption[]>(() => [
  { value: 'data', label: t('admin.settings.rawdata.tabData') },
  { value: 'config', label: t('admin.settings.rawdata.tabConfig') },
])
</script>
