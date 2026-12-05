<template>
  <div class="account-file-filters">
    <label class="relative">
      <span class="sr-only">{{ t('workbench.files.searchPlaceholder') }}</span>
      <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400" />
      <input
        v-model="query"
        type="search"
        class="input h-9 pl-9 text-sm"
        maxlength="240"
        :placeholder="t('workbench.files.searchPlaceholder')"
      />
    </label>
    <Select v-model="source" :options="sources" :aria-label="t('workbench.files.sourceFilter')" />
    <Select v-model="kind" :options="kinds" :aria-label="t('workbench.files.kindFilter')" />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'

const { t } = useI18n()
const query = defineModel<string>('query', { required: true })
const source = defineModel<string>('source', { required: true })
const kind = defineModel<string>('kind', { required: true })

const sources = computed(() => [
  { value: '', label: t('workbench.files.allSources') },
  { value: 'upload', label: t('workbench.files.sourceUpload') },
  { value: 'generated', label: t('workbench.files.sourceGenerated') },
])

const kinds = computed(() => [
  { value: '', label: t('workbench.files.allKinds') },
  { value: 'document', label: t('workbench.files.kindDocument') },
  { value: 'spreadsheet', label: t('workbench.files.kindSpreadsheet') },
  { value: 'presentation', label: t('workbench.files.kindPresentation') },
  { value: 'image', label: t('workbench.files.kindImage') },
  { value: 'pdf', label: t('workbench.files.kindPdf') },
  { value: 'text', label: t('workbench.files.kindText') },
  { value: 'archive', label: t('workbench.files.kindArchive') },
  { value: 'other', label: t('workbench.files.kindOther') },
])
</script>

<style scoped>
.account-file-filters {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(8.5rem, 10rem) minmax(8.5rem, 10rem);
  gap: 8px;
  align-items: center;
}

@media (max-width: 640px) {
  .account-file-filters {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .account-file-filters > :first-child {
    grid-column: 1 / -1;
  }
}
</style>
