<template>
  <AppLayout>
    <TablePageLayout>
      <template #filters>
        <form class="card flex flex-wrap items-end gap-3 p-4" @submit.prevent="search">
          <div class="w-full sm:w-72">
            <UserSearchSelect id="workbench-conversation-user" ref="userPicker" v-model="userId" label="用户" placeholder="搜索昵称或邮箱" :error="filterError" />
          </div>
          <button type="submit" class="btn btn-primary" :disabled="loading">搜索</button>
          <button type="button" class="btn btn-secondary" :disabled="loading" @click="reset">重置</button>
          <p v-if="error" class="w-full text-sm text-red-600 dark:text-red-400" role="alert">{{ error }}</p>
        </form>
      </template>
      <template #table>
        <DataTable :data="items" :columns="columns" :loading="loading" row-key="rowKey">
          <template #cell-title="{ row }">
            <button type="button" class="block max-w-md truncate text-primary-600 hover:underline dark:text-primary-400" :title="row.title" @click="selected = row">{{ row.title }}</button>
            <span v-if="row.branch_from" class="text-xs text-gray-500">会话分支</span>
          </template>
          <template #cell-user="{ row }">
            <span class="block text-sm">{{ row.user_name || row.user_email }}</span>
            <span v-if="row.user_name" class="text-xs text-gray-500">{{ row.user_email }}</span>
          </template>
          <template #cell-updated_at="{ row }"><time :datetime="row.updated_at" class="whitespace-nowrap text-xs">{{ displayTime(row.updated_at) }}</time></template>
          <template #empty><EmptyState title="没有匹配的对话记录" /></template>
        </DataTable>
      </template>
      <template #pagination>
        <div v-if="cursors.length > 1 || nextCursor" class="flex justify-end gap-2 p-3">
          <button type="button" class="btn btn-secondary" :disabled="loading || cursors.length < 2" @click="previousPage">上一页</button>
          <button type="button" class="btn btn-secondary" :disabled="loading || !nextCursor" @click="nextPage">下一页</button>
        </div>
      </template>
    </TablePageLayout>
    <BaseDialog :show="!!selected" title="会话详情" width="full" @close="selected = undefined">
      <WorkbenchConversationDetail v-if="selected" :key="selected.rowKey" :entry="selected" />
    </BaseDialog>
    <TotpStepUpDialog :controller="stepUp" />
  </AppLayout>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { listWorkbenchConversations, type WorkbenchConversationEntry } from '@/api/admin/workbenchConversations'
import UserSearchSelect from '@/components/admin/UserSearchSelect.vue'
import TotpStepUpDialog from '@/components/admin/TotpStepUpDialog.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import DataTable from '@/components/common/DataTable.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import { isStepUpCancelled, useStepUp } from '@/composables/useStepUp'
import { chatError } from '@/utils/workbenchChatError'
import WorkbenchConversationDetail from './WorkbenchConversationDetail.vue'

type Entry = WorkbenchConversationEntry & { rowKey: string }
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

const columns = [{ key: 'title', label: '会话' }, { key: 'user', label: '用户' }, { key: 'updated_at', label: '最近更新' }]
function displayTime(value: string) { return new Date(value).toLocaleString() }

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
  if (userPicker.value?.hasUnselectedQuery()) { filterError.value = '请从搜索结果中选择用户'; return }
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
