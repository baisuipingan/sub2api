<template>
  <div class="account-file-filters">
    <label class="relative">
      <span class="sr-only">搜索文件名称</span>
      <Icon name="search" size="md" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400" />
      <input v-model="query" type="search" class="input pl-10" maxlength="240" placeholder="搜索文件名称" />
    </label>
    <Select v-model="source" :options="sources" aria-label="文件来源" />
    <Select v-model="kind" :options="kinds" aria-label="文件类型" />
  </div>
</template>

<script setup lang="ts">
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'

const query = defineModel<string>('query', { required: true })
const source = defineModel<string>('source', { required: true })
const kind = defineModel<string>('kind', { required: true })
const sources = [
  { value: '', label: '全部来源' }, { value: 'upload', label: '上传资料' }, { value: 'generated', label: '生成成果' },
]
const kinds = [
  { value: '', label: '全部类型' }, { value: 'document', label: '文档' }, { value: 'spreadsheet', label: '表格' },
  { value: 'presentation', label: '演示文稿' }, { value: 'image', label: '图片' }, { value: 'pdf', label: 'PDF' },
  { value: 'text', label: '文本' }, { value: 'archive', label: '压缩包' }, { value: 'other', label: '其他' },
]
</script>

<style scoped>
.account-file-filters { display: grid; grid-template-columns: minmax(0, 1fr) minmax(8rem, auto) minmax(8rem, auto); gap: 8px; }
@media (max-width: 600px) {
  .account-file-filters { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .account-file-filters > :first-child { grid-column: 1 / -1; }
}
</style>
