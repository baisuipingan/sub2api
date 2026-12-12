<template>
  <BaseDialog
    :show="show"
    :title="t('admin.settings.rawdata.picker.title')"
    width="wide"
    :close-label="t('admin.settings.rawdata.picker.cancel')"
    @close="emit('close')"
  >
    <div class="space-y-4">
      <div class="flex flex-wrap items-center gap-3">
        <div class="min-w-[14rem] flex-1">
          <SearchInput
            v-model="query"
            :placeholder="t('admin.settings.rawdata.picker.search')"
            @search="onSearch"
          />
        </div>
        <div class="flex items-center gap-2">
          <span id="rawdata-picker-only-excluded" class="text-sm text-gray-700 dark:text-gray-200">
            {{ t('admin.settings.rawdata.picker.onlyExcluded') }}
          </span>
          <Toggle
            :model-value="onlyExcluded"
            aria-labelledby="rawdata-picker-only-excluded"
            data-testid="rawdata-picker-only-excluded"
            @update:model-value="setOnlyExcluded"
          />
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button type="button" class="btn btn-secondary btn-sm" data-testid="rawdata-picker-check-page" :disabled="!rows.length" @click="checkPage(true)">
          {{ t('admin.settings.rawdata.picker.checkPage') }}
        </button>
        <button type="button" class="btn btn-secondary btn-sm" data-testid="rawdata-picker-uncheck-page" :disabled="!rows.length" @click="checkPage(false)">
          {{ t('admin.settings.rawdata.picker.uncheckPage') }}
        </button>
      </div>

      <p v-if="error" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ error }}</p>
      <p v-else-if="loading && !rows.length" class="text-sm text-gray-500 dark:text-gray-400">{{ t('common.loading') }}</p>
      <p v-else-if="!rows.length" class="text-sm text-gray-500 dark:text-gray-400">
        {{ onlyExcluded ? t('admin.settings.rawdata.picker.emptyExcluded') : t('admin.settings.rawdata.picker.empty') }}
      </p>
      <ul v-else class="divide-y divide-gray-100 rounded-xl border border-gray-200/80 dark:divide-dark-700 dark:border-dark-600">
        <li v-for="row in rows" :key="row.id">
          <label class="flex cursor-pointer items-center gap-3 px-4 py-2.5 hover:bg-gray-50 dark:hover:bg-dark-700/50" data-testid="rawdata-picker-row">
            <input
              type="checkbox"
              class="h-4 w-4 rounded border-gray-300 text-primary-600 dark:border-dark-500 dark:bg-dark-800"
              :checked="!working.has(row.id)"
              :data-user-id="row.id"
              @change="toggle(row.id)"
            />
            <span class="min-w-0 flex-1">
              <span class="block truncate text-sm text-gray-900 dark:text-white">{{ row.email || row.username || `#${row.id}` }}</span>
              <span class="block truncate text-xs text-gray-500 dark:text-gray-400">
                <template v-if="row.username && row.email">{{ row.username }} · </template>#{{ row.id }}
                <template v-if="row.missing"> · {{ t('admin.settings.rawdata.picker.missing') }}</template>
              </span>
            </span>
          </label>
        </li>
      </ul>

      <Pagination
        v-if="total > PAGE_SIZE"
        :total="total"
        :page="page"
        :page-size="PAGE_SIZE"
        :show-page-size-selector="false"
        @update:page="goToPage"
      />
    </div>

    <template #footer>
      <div class="flex w-full flex-wrap items-center justify-between gap-3">
        <span class="text-sm text-gray-600 dark:text-gray-300" data-testid="rawdata-picker-count">
          {{ t('admin.settings.rawdata.picker.excludedCount', { count: working.size }) }}
        </span>
        <div class="flex gap-2">
          <button type="button" class="btn btn-secondary" @click="emit('close')">{{ t('admin.settings.rawdata.picker.cancel') }}</button>
          <button type="button" class="btn btn-primary" data-testid="rawdata-picker-confirm" @click="confirm">
            {{ t('admin.settings.rawdata.picker.confirm') }}
          </button>
        </div>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import Toggle from '@/components/common/Toggle.vue'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { UserLabel, UserLabels } from './userLabels'

const props = defineProps<{
  show: boolean
  excluded: number[]
  labels: UserLabels
}>()
const emit = defineEmits<{
  close: []
  confirm: [excluded: number[]]
}>()

const PAGE_SIZE = 20

const { t } = useI18n()
const working = ref(new Set<number>())
const query = ref('')
const onlyExcluded = ref(false)
const page = ref(1)
const listed = ref<UserLabel[]>([])
const listTotal = ref(0)
/** 打开「只看已取消」时的排除名单快照，勾选恢复后行不会立刻消失 */
const excludedSnapshot = ref<number[]>([])
const loading = ref(false)
const error = ref('')
let revision = 0

const filteredExcluded = computed(() => {
  const needle = query.value.trim().toLowerCase()
  if (!needle) return excludedSnapshot.value
  return excludedSnapshot.value.filter(id => {
    const label = props.labels.labels.get(id)
    return String(id) === needle || Boolean(label && `${label.email} ${label.username}`.toLowerCase().includes(needle))
  })
})
const excludedPageIds = computed(() => filteredExcluded.value.slice((page.value - 1) * PAGE_SIZE, page.value * PAGE_SIZE))

const rows = computed<UserLabel[]>(() => {
  if (!onlyExcluded.value) return listed.value
  return excludedPageIds.value.map(id => props.labels.labels.get(id) ?? { id, email: '', username: '', missing: false })
})
const total = computed(() => (onlyExcluded.value ? filteredExcluded.value.length : listTotal.value))

async function load() {
  const current = ++revision
  error.value = ''
  loading.value = true
  try {
    if (onlyExcluded.value) {
      await props.labels.resolve(excludedPageIds.value)
      return
    }
    const search = query.value.trim()
    const res = await adminAPI.users.list(page.value, PAGE_SIZE, { search: search || undefined })
    if (current !== revision) return
    props.labels.remember(res.items)
    let items: UserLabel[] = res.items.map(user => ({ id: user.id, email: user.email, username: user.username, missing: false }))
    let count = res.total
    // 按纯数字搜索时补查该 ID，列表接口不一定按 ID 匹配
    if (/^\d+$/.test(search) && page.value === 1 && !items.some(item => item.id === Number(search))) {
      try {
        const user = await adminAPI.users.getById(Number(search))
        if (current !== revision) return
        props.labels.remember([user])
        items = [{ id: user.id, email: user.email, username: user.username, missing: false }, ...items]
        count += 1
      } catch {
        // 该 ID 不存在，保持搜索结果
      }
    }
    listed.value = items
    listTotal.value = count
  } catch (err) {
    if (current === revision) error.value = extractApiErrorMessage(err, t('admin.settings.rawdata.picker.loadFailed'))
  } finally {
    if (current === revision) loading.value = false
  }
}

function onSearch() {
  page.value = 1
  void load()
}

function goToPage(next: number) {
  page.value = next
  void load()
}

function setOnlyExcluded(value: boolean) {
  onlyExcluded.value = value
  excludedSnapshot.value = [...working.value].sort((a, b) => a - b)
  page.value = 1
  void load()
}

function toggle(id: number) {
  const next = new Set(working.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  working.value = next
}

/** checked=true 把当前结果全部勾上（移出排除名单），false 全部取消 */
function checkPage(checked: boolean) {
  const next = new Set(working.value)
  for (const row of rows.value) {
    if (checked) next.delete(row.id)
    else next.add(row.id)
  }
  working.value = next
}

function confirm() {
  emit('confirm', [...working.value].sort((a, b) => a - b))
}

watch(
  () => props.show,
  open => {
    if (!open) return
    working.value = new Set(props.excluded)
    query.value = ''
    onlyExcluded.value = false
    excludedSnapshot.value = []
    page.value = 1
    listed.value = []
    listTotal.value = 0
    void load()
  },
  { immediate: true },
)
</script>
