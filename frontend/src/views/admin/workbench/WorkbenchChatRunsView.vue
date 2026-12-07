<template>
  <TablePageLayout>
    <template #filters>
      <div class="card p-4 sm:p-5">
        <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
          <p class="text-sm text-gray-500 dark:text-dark-400">
            {{ t('admin.workbench.conversations.subtitle') }}
          </p>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="load">
            <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
            <span>{{ t('common.refresh') }}</span>
          </button>
        </div>
        <form class="flex flex-wrap items-end gap-3" @submit.prevent="search">
          <div class="w-full sm:w-80">
            <UserSearchSelect
              id="workbench-conversation-user"
              ref="userPicker"
              v-model="userId"
              :label="t('admin.workbench.filters.user')"
              :placeholder="t('admin.workbench.filters.userPlaceholder')"
              :error="filterError"
            />
          </div>
          <button type="submit" class="btn btn-primary btn-sm" :disabled="loading">{{ t('common.search') }}</button>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="reset">{{ t('common.reset') }}</button>
          <p v-if="error" class="w-full text-sm text-red-600 dark:text-red-400" role="alert">{{ error }}</p>
        </form>
      </div>
    </template>

    <template #table>
      <DataTable :data="items" :columns="columns" :loading="loading" row-key="rowKey">
        <template #cell-title="{ row }">
          <div class="flex min-w-0 items-center gap-2">
            <button
              type="button"
              class="min-w-0 max-w-md truncate font-medium text-[#121537] transition-colors hover:text-[#3478f6] dark:text-white dark:hover:text-blue-400"
              :title="row.title"
              @click="selected = row"
            >
              {{ row.title }}
            </button>
            <span
              v-if="row.branch_from"
              class="inline-flex shrink-0 items-center rounded-full bg-indigo-50 px-2 py-0.5 text-[11px] font-medium text-indigo-600 dark:bg-indigo-500/15 dark:text-indigo-300"
            >
              {{ t('admin.workbench.conversations.branchTag') }}
            </span>
          </div>
        </template>

        <template #cell-user="{ row }">
          <div class="flex min-w-0 items-center gap-2.5">
            <span class="flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-blue-50 text-xs font-semibold text-blue-600 dark:bg-blue-500/15 dark:text-blue-300">
              {{ userInitial(row) }}
            </span>
            <div class="min-w-0">
              <span class="block truncate text-sm font-medium text-gray-900 dark:text-white">{{ row.user_name || row.user_email }}</span>
              <span v-if="row.user_name" class="block truncate text-xs text-gray-500 dark:text-dark-400">{{ row.user_email }}</span>
            </div>
          </div>
        </template>

        <template #cell-updated_at="{ row }">
          <time :datetime="row.updated_at" class="whitespace-nowrap text-xs tabular-nums text-gray-500 dark:text-dark-400">
            {{ formatDateTime(row.updated_at) }}
          </time>
        </template>

        <template #cell-actions="{ row }">
          <button type="button" class="btn btn-secondary btn-sm whitespace-nowrap" @click="selected = row">
            {{ t('admin.workbench.conversations.viewDetail') }}
          </button>
        </template>

        <template #empty>
          <EmptyState
            :title="t('admin.workbench.conversations.emptyTitle')"
            :description="t('admin.workbench.conversations.emptyDesc')"
          />
        </template>
      </DataTable>
    </template>

    <template #pagination>
      <div v-if="cursors.length > 1 || nextCursor" class="flex justify-end gap-2 p-3">
        <button type="button" class="btn btn-secondary btn-sm" :disabled="loading || cursors.length < 2" @click="previousPage">
          {{ t('admin.workbench.conversations.prevPage') }}
        </button>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="loading || !nextCursor" @click="nextPage">
          {{ t('admin.workbench.conversations.nextPage') }}
        </button>
      </div>
    </template>
  </TablePageLayout>

  <BaseDialog :show="!!selected" :title="t('admin.workbench.conversations.detailTitle')" width="full" @close="selected = undefined">
    <WorkbenchConversationDetail v-if="selected" :key="selected.rowKey" :entry="selected" />
  </BaseDialog>
  <TotpStepUpDialog :controller="stepUp" />
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { listWorkbenchConversations, type WorkbenchConversationEntry } from '@/api/admin/workbenchConversations'
import UserSearchSelect from '@/components/admin/UserSearchSelect.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import DataTable from '@/components/common/DataTable.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import Icon from '@/components/icons/Icon.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import { isStepUpCancelled, useStepUp } from '@/composables/useStepUp'
import { formatDateTime } from '@/utils/format'
import { chatError } from '@/utils/workbenchChatError'
import WorkbenchConversationDetail from './WorkbenchConversationDetail.vue'

type Entry = WorkbenchConversationEntry & { rowKey: string }
const { t } = useI18n()
const items = ref<Entry[]>([])
const selected = ref<Entry>()
const userId = ref<number>()
const userPicker = ref<InstanceType<typeof UserSearchSelect>>()
const loading = ref(false)
const error = ref('')
const filterError = ref('')
const cursors = ref<Array<string | undefined>>([undefined])
const nextCursor = ref<string>()
const stepUp = useStepUp()
let appliedUser: number | undefined
let current: AbortController | undefined

const columns = computed(() => [
  { key: 'title', label: t('admin.workbench.conversations.colTitle') },
  { key: 'user', label: t('admin.workbench.conversations.colUser') },
  { key: 'updated_at', label: t('admin.workbench.conversations.colUpdatedAt'), class: 'w-44' },
  { key: 'actions', label: t('admin.workbench.conversations.colActions'), class: 'w-28' },
])

function userInitial(row: Entry) {
  const source = (row.user_name || row.user_email || '?').trim()
  return source.charAt(0).toUpperCase() || '?'
}

async function load() {
  current?.abort()
  const request = current = new AbortController()
  const cursor = cursors.value.at(-1)
  loading.value = true
  error.value = ''
  try {
    const result = await stepUp.run(() => listWorkbenchConversations(appliedUser, cursor, request.signal))
    if (request.signal.aborted) return
    items.value = result.items.map(item => ({ ...item, rowKey: `${item.user_id}:${item.id}` }))
    nextCursor.value = result.next_cursor
  } catch (cause) {
    if (!request.signal.aborted && !isStepUpCancelled(cause)) error.value = chatError(cause)
  } finally {
    if (request === current) loading.value = false
  }
}

function search() {
  filterError.value = ''
  if (userPicker.value?.hasUnselectedQuery()) { filterError.value = t('admin.workbench.filters.chooseUser'); return }
  appliedUser = userId.value
  cursors.value = [undefined]
  nextCursor.value = undefined
  selected.value = undefined
  void load()
}

function reset() { userId.value = undefined; userPicker.value?.clear(); search() }
function previousPage() { if (cursors.value.length > 1) { cursors.value.pop(); void load() } }
function nextPage() { if (nextCursor.value) { cursors.value.push(nextCursor.value); void load() } }
onMounted(() => { void load() })
onBeforeUnmount(() => current?.abort())
</script>
