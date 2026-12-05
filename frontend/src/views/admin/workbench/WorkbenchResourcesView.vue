<template>
  <TablePageLayout>
    <template #filters>
      <div class="card p-4 sm:p-5">
        <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
          <p class="text-sm text-gray-500 dark:text-dark-400">
            {{ t('admin.workbench.resources.subtitle') }}
          </p>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="load">
            <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
            <span>{{ t('common.refresh') }}</span>
          </button>
        </div>
        <form class="flex flex-wrap items-end gap-3" @submit.prevent="search">
          <div class="w-full sm:w-80">
            <UserSearchSelect
              id="office-files-user"
              ref="userPicker"
              v-model="userId"
              :label="t('admin.workbench.filters.user')"
              :placeholder="t('admin.workbench.filters.userPlaceholder')"
              :error="filterError"
              @change="onUserChange"
            />
          </div>
          <button type="submit" class="btn btn-primary btn-sm" :disabled="loading">{{ t('common.search') }}</button>
          <button type="button" class="btn btn-secondary btn-sm" @click="reset">{{ t('common.reset') }}</button>
        </form>
        <p v-if="error" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400">{{ error }}</p>
      </div>
    </template>

    <template #table>
      <DataTable class="workbench-resources-table" :data="items" :columns="columns" :loading="loading" row-key="version_id">
        <template #cell-name="{ row }">
          <div class="min-w-0 md:w-[clamp(12rem,24vw,24rem)]">
            <button
              type="button"
              class="flex w-full min-w-0 items-center justify-end gap-2 font-medium text-[#121537] transition-colors hover:text-[#3478f6] dark:text-white dark:hover:text-blue-400 md:justify-start"
              :title="row.name"
              @click="openPreview(row)"
            >
              <Icon name="document" size="sm" class="shrink-0 text-[#3478f6] dark:text-blue-400" />
              <span class="min-w-0 truncate">{{ row.name }}</span>
            </button>
            <p class="mt-0.5 truncate font-mono text-[11px] text-gray-400" :title="row.id">{{ row.id }}</p>
          </div>
        </template>

        <template #cell-user="{ row }">
          <div class="min-w-0 md:w-[clamp(8rem,15vw,15rem)]">
            <p class="truncate text-sm font-medium text-gray-900 dark:text-white" :title="row.user_name || row.user_email">
              {{ row.user_name || row.user_email || `#${row.user_id}` }}
            </p>
            <p v-if="row.user_name && row.user_email" class="mt-0.5 truncate text-xs text-gray-500 dark:text-dark-400" :title="row.user_email">
              {{ row.user_email }}
            </p>
            <p class="text-[11px] tabular-nums text-gray-400">#{{ row.user_id }}</p>
          </div>
        </template>

        <template #cell-source="{ row }">
          <div class="flex flex-col items-start gap-1">
            <span
              class="inline-flex items-center rounded-full px-2.5 py-0.5 text-[11.5px] font-medium"
              :class="row.source === 'generated'
                ? 'bg-blue-50 text-blue-600 dark:bg-blue-500/15 dark:text-blue-300'
                : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-dark-300'"
            >
              {{ sourceLabel(row.source) }}
            </span>
            <span v-if="row.parent_version_id" class="text-[11px] text-gray-500 dark:text-dark-400">
              {{ t('admin.workbench.resources.revisionTag') }}
            </span>
          </div>
        </template>

        <template #cell-bytes="{ row }">
          <p class="whitespace-nowrap text-sm tabular-nums text-gray-900 dark:text-white">{{ formatBytes(row.bytes) }}</p>
          <span
            class="mt-1 inline-flex items-center rounded px-1.5 py-0.5 font-mono text-[10.5px] font-semibold"
            :class="formatBadgeClass(resourceFormat(row))"
            :title="row.mime"
          >
            {{ resourceFormat(row) }}
          </span>
        </template>

        <template #cell-created_at="{ row }">
          <p class="whitespace-nowrap text-xs tabular-nums text-gray-500 dark:text-dark-400">{{ formatDateTime(row.created_at) }}</p>
        </template>

        <template #cell-actions="{ row }">
          <button class="btn btn-secondary btn-sm whitespace-nowrap" type="button" @click="openPreview(row)">
            {{ t('admin.workbench.resources.viewFile') }}
          </button>
        </template>

        <template #empty>
          <EmptyState
            :title="t('admin.workbench.resources.emptyTitle')"
            :description="t('admin.workbench.resources.emptyDesc')"
          />
        </template>
      </DataTable>
    </template>

    <template #pagination>
      <Pagination v-if="total" :total="total" :page="page" :page-size="pageSize" @update:page="setPage" @update:page-size="setPageSize" />
    </template>
  </TablePageLayout>

  <BaseDialog :show="!!selected" :title="t('admin.workbench.resources.previewTitle')" width="extra-wide" @close="selected = null">
    <p class="mb-3 text-xs text-gray-500 dark:text-dark-400">
      {{ selected?.user_name || selected?.user_email }} · #{{ selected?.user_id }}
    </p>
    <div v-if="selected" class="bs-chat h-[70dvh] overflow-hidden rounded-xl border border-gray-200 dark:border-dark-600">
      <WorkbenchAdminResourcePreview :key="selected.version_id" :file="selected" @close="selected = null" />
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import UserSearchSelect from '@/components/admin/UserSearchSelect.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import WorkbenchAdminResourcePreview from '@/components/admin/workbench/WorkbenchAdminResourcePreview.vue'
import { listWorkbenchChatResources, type WorkbenchAdminResource } from '@/api/admin/workbench'
import { formatBytes, formatDateTime } from '@/utils/format'
import { chatError } from '@/utils/workbenchChatError'
import '@/components/workbench/chat/chat.css'

const { t } = useI18n()
const items = ref<WorkbenchAdminResource[]>([])
const loading = ref(false)
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const error = ref('')
const filterError = ref('')
const userId = ref<number>()
const appliedUser = ref<number>()
const userPicker = ref<InstanceType<typeof UserSearchSelect> | null>(null)
const selected = ref<WorkbenchAdminResource | null>(null)
let sequence = 0
let controller: AbortController | undefined
let resetting = false

const columns = computed(() => [
  { key: 'name', label: t('admin.workbench.resources.colFile') },
  { key: 'user', label: t('admin.workbench.resources.colUser') },
  { key: 'source', label: t('admin.workbench.resources.colSource'), class: 'w-28' },
  { key: 'bytes', label: t('admin.workbench.resources.colSizeType'), class: 'w-28' },
  { key: 'created_at', label: t('admin.workbench.resources.colCreatedAt'), class: 'w-44' },
  { key: 'actions', label: t('admin.workbench.resources.colActions'), class: 'w-28' },
])

const resourceFormats: Record<string, string> = {
  'application/vnd.openxmlformats-officedocument.wordprocessingml.document': 'DOCX',
  'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet': 'XLSX',
  'application/vnd.openxmlformats-officedocument.presentationml.presentation': 'PPTX',
  'application/pdf': 'PDF',
  'application/zip': 'ZIP',
  'application/json': 'JSON',
  'application/vnd.jgraph.mxfile': 'DRAW.IO',
  'image/jpeg': 'JPEG',
  'image/png': 'PNG',
  'image/webp': 'WebP',
  'text/plain': 'TXT',
  'text/markdown': 'MD',
  'text/csv': 'CSV',
  'text/x-python': 'PY',
}

function resourceFormat(file: WorkbenchAdminResource) {
  const mime = file.mime.split(';', 1)[0].trim().toLowerCase()
  const extension = file.name.match(/\.([a-z0-9]{1,10})$/i)?.[1]
  return resourceFormats[mime] || extension?.toUpperCase() || '—'
}

function formatBadgeClass(fmt: string) {
  if (fmt === 'DOCX') return 'bg-blue-50 text-blue-600 dark:bg-blue-500/15 dark:text-blue-300'
  if (fmt === 'XLSX' || fmt === 'CSV') return 'bg-emerald-50 text-emerald-600 dark:bg-emerald-500/15 dark:text-emerald-300'
  if (fmt === 'PPTX') return 'bg-amber-50 text-amber-600 dark:bg-amber-500/15 dark:text-amber-300'
  if (fmt === 'PDF') return 'bg-rose-50 text-rose-600 dark:bg-rose-500/15 dark:text-rose-300'
  if (fmt === 'PNG' || fmt === 'JPEG' || fmt === 'WebP') return 'bg-violet-50 text-violet-600 dark:bg-violet-500/15 dark:text-violet-300'
  return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-dark-300'
}

async function load() {
  controller?.abort()
  controller = new AbortController()
  const own = ++sequence
  loading.value = true
  error.value = ''
  try {
    const value = await listWorkbenchChatResources(
      { page: page.value, page_size: pageSize.value, ...(appliedUser.value ? { user_id: appliedUser.value } : {}) },
      controller.signal,
    )
    if (own !== sequence) return
    items.value = value.items
    total.value = value.total
    if (value.pages > 0 && page.value > value.pages) {
      page.value = value.pages
      void load()
    }
  } catch (e) {
    if (own === sequence) {
      error.value = chatError(e)
      items.value = []
      total.value = 0
    }
  } finally {
    if (own === sequence) loading.value = false
  }
}

function search() {
  filterError.value = ''
  if (userPicker.value?.hasUnselectedQuery()) {
    filterError.value = t('admin.workbench.filters.chooseUser')
    return
  }
  appliedUser.value = userId.value
  page.value = 1
  selected.value = null
  void load()
}

function onUserChange() { if (!resetting) search() }
function reset() { resetting = true; userId.value = undefined; userPicker.value?.clear(); resetting = false; search() }
function setPage(value: number) { page.value = value; void load() }
function setPageSize(value: number) { pageSize.value = value; page.value = 1; void load() }

function sourceLabel(value: WorkbenchAdminResource['source']) {
  if (value === 'upload') return t('admin.workbench.resources.sourceUpload')
  if (value === 'generated') return t('admin.workbench.resources.sourceGenerated')
  return '—'
}

function openPreview(file: WorkbenchAdminResource) { selected.value = file }
onMounted(() => { void load() })
onBeforeUnmount(() => { ++sequence; controller?.abort() })
</script>

<style scoped>
.workbench-resources-table :deep([data-field] > span:first-child) {
  flex-shrink: 0;
  white-space: nowrap;
}
</style>
