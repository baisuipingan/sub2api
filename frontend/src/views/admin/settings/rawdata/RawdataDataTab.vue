<template>
  <div class="space-y-6">
    <!-- 状态栏 -->
    <section class="card" aria-labelledby="rawdata-state">
      <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-6 py-4 dark:border-dark-700">
        <div class="flex min-w-0 flex-wrap items-center gap-x-5 gap-y-2 text-sm">
          <span id="rawdata-state" class="inline-flex items-center gap-2 font-semibold text-gray-900 dark:text-white" data-testid="rawdata-state">
            <span class="h-2.5 w-2.5 rounded-full" :class="stateDotClass" aria-hidden="true" />
            {{ stateText }}
          </span>
          <template v-if="overview">
            <span class="text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.data.node', { node: overview.node }) }}</span>
            <span class="text-gray-700 dark:text-gray-200" :title="t('admin.settings.rawdata.data.since', { time: formatDateTime(overview.since) })">
              {{ t('admin.settings.rawdata.data.written', { count: overview.written }) }}
            </span>
            <span class="relative" @mouseenter="dropsOpen = true" @mouseleave="dropsOpen = false">
              <button
                type="button"
                class="underline decoration-dotted underline-offset-4"
                :class="droppedTotal > 0 ? 'text-amber-700 dark:text-amber-400' : 'text-gray-700 dark:text-gray-200'"
                :aria-expanded="dropsOpen"
                aria-controls="rawdata-drops"
                data-testid="rawdata-dropped"
                @click="dropsOpen = !dropsOpen"
              >
                {{ t('admin.settings.rawdata.data.dropped', { count: droppedTotal }) }}
              </button>
              <div
                v-if="dropsOpen"
                ref="dropsPanel"
                id="rawdata-drops"
                role="tooltip"
                class="absolute left-0 top-full z-20 mt-2 w-64 max-w-[calc(100vw-2rem)] rounded-xl border border-gray-200/80 bg-white p-3 text-xs shadow-lg before:absolute before:inset-x-0 before:bottom-full before:h-3 dark:border-dark-600 dark:bg-dark-800"
              >
                <p v-if="dropRows.length === 0" class="text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.data.droppedNone') }}</p>
                <ul v-else class="space-y-1">
                  <li v-for="row in dropRows" :key="row.reason" class="flex justify-between gap-3 text-gray-700 dark:text-gray-200">
                    <span>{{ row.label }}</span>
                    <span class="font-mono tabular-nums">{{ row.count }}</span>
                  </li>
                </ul>
              </div>
            </span>
            <span class="inline-flex items-center gap-2" :class="diskTextClass" :data-level="diskLevel" data-testid="rawdata-disk">
              {{ t('admin.settings.rawdata.data.disk', { used: formatGb(overview.disk_bytes), limit: formatGb(overview.disk_limit_bytes) }) }}
              <span class="h-1.5 w-20 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600" aria-hidden="true">
                <span class="block h-full rounded-full" :class="diskBarClass" :style="{ width: `${diskPercent}%` }" />
              </span>
            </span>
            <span class="truncate text-gray-500 dark:text-gray-400">
              {{ overview.bucket ? t('admin.settings.rawdata.data.bucket', { path: bucketPath }) : t('admin.settings.rawdata.data.noBucket') }}
            </span>
          </template>
        </div>
        <div class="flex shrink-0 items-center gap-2">
          <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="refreshAll">
            {{ loading ? t('common.loading') : t('common.refresh') }}
          </button>
          <button
            type="button"
            class="btn btn-secondary btn-sm"
            data-testid="rawdata-pause"
            :disabled="locked || pausing || !config.s3"
            @click="togglePause"
          >
            {{ config.pause_upload ? t('admin.settings.rawdata.data.resume') : t('admin.settings.rawdata.data.pause') }}
          </button>
        </div>
      </div>

      <div v-if="loadError || overview?.paused || overview?.last_upload_error" class="space-y-2 px-6 py-3 text-sm">
        <p v-if="loadError" class="text-red-600 dark:text-red-400" role="alert">{{ loadError }}</p>
        <p v-if="overview?.paused" class="text-amber-700 dark:text-amber-400" data-testid="rawdata-paused-hint">
          {{ t('admin.settings.rawdata.data.pausedHint', { seal: formatGb(overview.seal_bytes), disk: formatGb(overview.disk_limit_bytes) }) }}
        </p>
        <p v-if="overview?.last_upload_error" class="text-red-600 dark:text-red-400">
          {{ t('admin.settings.rawdata.data.lastUploadError', { reason: uploadErrorText(overview.last_upload_error) }) }}
        </p>
      </div>
    </section>

    <!-- 本机文件 -->
    <section class="card overflow-hidden" aria-labelledby="rawdata-local-title">
      <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
        <h3 id="rawdata-local-title" class="text-base font-semibold text-gray-900 dark:text-white">
          {{ t('admin.settings.rawdata.data.localFiles') }}
        </h3>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.settings.rawdata.data.archiveHint') }}</p>
      </div>
      <p v-if="!overview" class="px-6 py-4 text-sm text-gray-500 dark:text-gray-400">{{ t('common.loading') }}</p>
      <p v-else-if="overview.models.length === 0" class="px-6 py-4 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.rawdata.data.noModels') }}
      </p>
      <div v-else class="overflow-x-auto">
        <table class="min-w-full text-sm">
          <thead class="bg-gray-50/70 dark:bg-dark-900/40">
            <tr class="text-left text-xs font-medium text-gray-500 dark:text-gray-400">
              <th class="px-6 py-2.5">{{ t('admin.settings.rawdata.data.colModel') }}</th>
              <th class="px-4 py-2.5">{{ t('admin.settings.rawdata.data.colRecords') }}</th>
              <th class="px-4 py-2.5">{{ t('admin.settings.rawdata.data.colSize') }}</th>
              <th class="px-4 py-2.5">{{ t('admin.settings.rawdata.data.colState') }}</th>
              <th class="px-6 py-2.5 text-right">{{ t('common.actions') }}</th>
            </tr>
          </thead>
          <tbody v-for="group in overview.models" :key="group.model" class="border-t border-gray-100 dark:border-dark-700" data-testid="rawdata-model">
            <tr>
              <td class="px-6 py-3 font-mono text-xs font-medium text-gray-900 dark:text-white">{{ modelLabel(group.model) }}</td>
              <template v-if="group.writing">
                <td class="px-4 py-3 tabular-nums text-gray-700 dark:text-gray-200">{{ group.writing.records }}</td>
                <td class="px-4 py-3">
                  <div class="flex items-center gap-2">
                    <span class="h-1.5 w-28 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600" aria-hidden="true">
                      <span class="block h-full rounded-full bg-primary-500" :style="{ width: `${percent(group.writing.bytes, overview.seal_bytes)}%` }" />
                    </span>
                    <span class="whitespace-nowrap text-xs tabular-nums text-gray-600 dark:text-gray-300">
                      {{ formatSize(group.writing.bytes) }} / {{ formatSize(overview.seal_bytes) }}
                    </span>
                  </div>
                </td>
                <td class="px-4 py-3"><span class="inline-flex items-center rounded-md px-2 py-0.5 text-xs font-medium" :class="stateBadgeClass(group.writing.state)">{{ fileStateText(group.writing.state) }}</span></td>
              </template>
              <td v-else colspan="3" class="px-4 py-3 text-gray-400 dark:text-gray-500">{{ t('admin.settings.rawdata.data.noOpenFile') }}</td>
              <td class="px-6 py-3 text-right">
                <button
                  type="button"
                  class="btn btn-secondary btn-sm"
                  data-testid="rawdata-upload-writing"
                  :disabled="!group.writing || uploadsPaused || locked || requesting !== null"
                  @click="group.writing && requestUpload(group.writing)"
                >
                  {{ t('admin.settings.rawdata.data.uploadNow') }}
                </button>
              </td>
            </tr>
            <tr v-for="file in group.pending" :key="file.id" class="bg-gray-50/40 dark:bg-dark-900/20" data-testid="rawdata-pending">
              <td class="py-2.5 pl-10 pr-4">
                <div class="break-all font-mono text-xs text-gray-700 dark:text-gray-200">{{ file.filename }}</div>
                <div class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ file.data_date }}</div>
              </td>
              <td class="px-4 py-2.5 tabular-nums text-gray-700 dark:text-gray-200">{{ file.records }}</td>
              <td class="px-4 py-2.5 whitespace-nowrap text-xs tabular-nums text-gray-600 dark:text-gray-300">{{ formatSize(file.bytes) }}</td>
              <td class="px-4 py-2.5">
                <span class="inline-flex items-center rounded-md px-2 py-0.5 text-xs font-medium" :class="stateBadgeClass(file.state)">{{ fileStateText(file.state) }}</span>
                <div v-if="progressFor(file)" class="mt-1.5 space-y-1 text-xs text-gray-600 dark:text-gray-300" data-testid="rawdata-progress">
                  <span class="block h-1.5 w-32 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600" aria-hidden="true">
                    <span class="block h-full rounded-full bg-primary-500" :style="{ width: `${progressFor(file)!.percent}%` }" />
                  </span>
                  <div class="tabular-nums">{{ progressFor(file)!.text }}</div>
                  <div class="tabular-nums">{{ progressFor(file)!.speed }}</div>
                </div>
                <div
                  v-if="file.error"
                  class="mt-1 text-xs"
                  :class="file.state === 'uploading' ? 'text-amber-600 dark:text-amber-400' : 'text-red-600 dark:text-red-400'"
                >
                  {{
                    file.state === 'uploading'
                      ? t('admin.settings.rawdata.data.retryingAfterError', { reason: uploadErrorText(file.error) })
                      : uploadErrorText(file.error)
                  }}
                </div>
                <div v-if="file.next_retry_at && file.state === 'retry_wait'" class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
                  {{ t('admin.settings.rawdata.data.nextRetry', { time: formatDateTime(file.next_retry_at) }) }}
                </div>
              </td>
              <td class="px-6 py-2.5 text-right">
                <button
                  v-if="file.state !== 'uploading'"
                  type="button"
                  class="btn btn-secondary btn-sm"
                  data-testid="rawdata-upload-pending"
                  :disabled="uploadsPaused || locked || requesting !== null"
                  @click="requestUpload(file)"
                >
                  {{ file.state === 'failed' || file.state === 'retry_wait' ? t('admin.settings.rawdata.data.retry') : t('admin.settings.rawdata.data.uploadNow') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <RawdataBucketFiles
      ref="bucketFiles"
      :config="config"
      :active="pollingEnabled"
      :step-up="stepUp"
      :locked="locked"
      @conflict="emit('conflict')"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, watch } from 'vue'
import { useWindowSize } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import * as rawdataAPI from '@/api/admin/rawdata'
import type { RawdataConfig, RawdataFileState, RawdataLocalFile, RawdataOverview } from '@/api/admin/rawdata'
import type { StepUpController } from '@/composables/useStepUp'
import { useAppStore } from '@/stores'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import RawdataBucketFiles from './RawdataBucketFiles.vue'
import { createErrorReporter, formatDuration, formatGb, formatSize, percent } from './shared'

const props = defineProps<{
  config: RawdataConfig
  /** 数据 Tab 是否可见；不可见时停止轮询 */
  active: boolean
  stepUp: StepUpController
  /** 配置版本冲突时锁定所有写操作 */
  locked: boolean
}>()
const emit = defineEmits<{
  'config-updated': [config: RawdataConfig]
  conflict: []
}>()

const FAST_POLL_MS = 2000
const SLOW_POLL_MS = 10_000
const DISK_WARNING = 0.8
const DISK_DANGER = 0.95

const { t, te } = useI18n()
const appStore = useAppStore()
const reportActionError = createErrorReporter({
  t,
  showError: message => appStore.showError(message),
  onConflict: () => emit('conflict'),
})

const bucketFiles = ref<InstanceType<typeof RawdataBucketFiles> | null>(null)
const overview = ref<RawdataOverview | null>(null)
const loading = ref(false)
const loadError = ref('')
const pausing = ref(false)
const requesting = ref<string | null>(null)
const dropsOpen = ref(false)
const dropsPanel = ref<HTMLElement | null>(null)
const { width: viewportWidth } = useWindowSize()

// 状态栏换行后，丢弃数按钮可能靠近视口右边缘。
watch([dropsPanel, viewportWidth], ([panel]) => {
  if (!panel?.parentElement) return
  const anchorLeft = panel.parentElement.getBoundingClientRect().left
  const available = document.documentElement.clientWidth - anchorLeft - 16
  panel.style.left = `${Math.min(0, available - panel.offsetWidth)}px`
}, { flush: 'post' })

const uploadsPaused = computed(() => props.config.pause_upload || Boolean(overview.value?.paused))

const statusKey = computed(() => {
  if (!props.config.enabled) return 'off'
  const current = overview.value
  if (!current) return 'loading'
  if (!current.ready || !current.bucket) return 'storageUnavailable'
  if (!current.capturing) return 'notSynced'
  if (current.paused) return 'paused'
  return 'capturing'
})
const stateText = computed(() =>
  statusKey.value === 'loading' ? t('common.loading') : t(`admin.settings.rawdata.data.status.${statusKey.value}`),
)
const stateDotClass = computed(() => ({
  capturing: 'bg-emerald-500',
  paused: 'bg-amber-500',
  notSynced: 'bg-amber-500',
  storageUnavailable: 'bg-red-500',
  off: 'bg-gray-400 dark:bg-gray-500',
  loading: 'bg-gray-300 dark:bg-dark-500',
}[statusKey.value]))

const droppedTotal = computed(() => Object.values(overview.value?.dropped ?? {}).reduce((sum, n) => sum + n, 0))
const dropRows = computed(() =>
  Object.entries(overview.value?.dropped ?? {})
    .filter(([, count]) => count > 0)
    .sort((a, b) => b[1] - a[1])
    .map(([reason, count]) => {
      const key = `admin.settings.rawdata.data.dropReasons.${reason}`
      return { reason, count, label: te(key) ? t(key) : reason }
    }),
)

const diskRatio = computed(() => {
  const current = overview.value
  if (!current || current.disk_limit_bytes <= 0) return 0
  return current.disk_bytes / current.disk_limit_bytes
})
const diskPercent = computed(() => Math.min(100, Math.round(diskRatio.value * 100)))
const diskLevel = computed(() => (diskRatio.value >= DISK_DANGER ? 'danger' : diskRatio.value >= DISK_WARNING ? 'warning' : 'normal'))
const diskTextClass = computed(() => ({
  danger: 'font-medium text-red-600 dark:text-red-400',
  warning: 'font-medium text-amber-600 dark:text-amber-400',
  normal: 'text-gray-700 dark:text-gray-200',
}[diskLevel.value]))
const diskBarClass = computed(() => ({
  danger: 'bg-red-500 dark:bg-red-400',
  warning: 'bg-amber-500 dark:bg-amber-400',
  normal: 'bg-primary-500',
}[diskLevel.value]))

const bucketPath = computed(() => {
  const current = overview.value
  if (!current) return ''
  return current.prefix ? `${current.bucket}/${current.prefix}` : current.bucket
})

function modelLabel(model: string) {
  return model === '' ? t('admin.settings.rawdata.data.legacyModel') : model
}

function fileStateText(state: RawdataFileState) {
  const key = `admin.settings.rawdata.data.states.${state}`
  return te(key) ? t(key) : state
}

function stateBadgeClass(state: RawdataFileState) {
  switch (state) {
    case 'uploading':
      return 'bg-primary-50 text-primary-700 dark:bg-primary-500/15 dark:text-primary-300'
    case 'queued':
      return 'bg-sky-50 text-sky-700 dark:bg-sky-500/15 dark:text-sky-300'
    case 'failed':
      return 'bg-red-50 text-red-700 dark:bg-red-500/15 dark:text-red-300'
    case 'retry_wait':
    case 'paused':
      return 'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300'
    default:
      return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
  }
}

function uploadErrorText(code: string) {
  // 解析动态 HTTP 状态码错误（如 s3_upload_http_503），避免笼统展示"上传失败"
  const httpMatch = /^s3_upload_http_(\d+)$/.exec(code)
  if (httpMatch) {
    return t('admin.settings.rawdata.data.uploadErrors.s3_upload_http', { status: httpMatch[1] })
  }
  const key = `admin.settings.rawdata.data.uploadErrors.${code}`
  return te(key) ? t(key) : code
}

function progressFor(file: RawdataLocalFile) {
  const upload = overview.value?.upload
  if (!upload || upload.file_id !== file.id) return null
  const total = upload.total_bytes || file.bytes
  const value = percent(upload.sent_bytes, total)
  const speed = upload.bytes_per_second > 0
    ? t('admin.settings.rawdata.data.speed', {
        speed: formatSize(upload.bytes_per_second),
        eta: formatDuration(Math.max(0, total - upload.sent_bytes) / upload.bytes_per_second),
      })
    : t('admin.settings.rawdata.data.measuring')
  return {
    percent: value,
    text: t('admin.settings.rawdata.data.progress', { percent: value, sent: formatSize(upload.sent_bytes), total: formatSize(total) }),
    speed,
  }
}

// ---- 轮询：有上传或排队时 2 秒一次，否则 10 秒；Tab 隐藏、页面隐藏或被 keep-alive 停用时停止 ----
const pageVisible = ref(typeof document === 'undefined' || document.visibilityState !== 'hidden')
const deactivated = ref(false)
const pollingEnabled = computed(() => props.active && pageVisible.value && !deactivated.value)
const fastPoll = computed(() => {
  const current = overview.value
  if (!current) return false
  return Boolean(current.upload) || current.models.some(group => group.pending.some(file => file.state === 'queued' || file.state === 'uploading'))
})
const pollInterval = computed(() => (fastPoll.value ? FAST_POLL_MS : SLOW_POLL_MS))

let timer: ReturnType<typeof setTimeout> | undefined
let disposed = false
let revision = 0

async function refresh() {
  const current = ++revision
  loading.value = true
  try {
    const next = await rawdataAPI.getOverview()
    if (current !== revision) return
    overview.value = next
    loadError.value = ''
  } catch (error) {
    if (current === revision) loadError.value = extractApiErrorMessage(error, t('admin.settings.rawdata.data.overviewFailed'))
  } finally {
    if (current === revision) loading.value = false
  }
}

function clearTimer() {
  if (timer !== undefined) clearTimeout(timer)
  timer = undefined
}

function schedule() {
  clearTimer()
  if (disposed || !pollingEnabled.value) return
  timer = setTimeout(async () => {
    timer = undefined
    await refresh()
    schedule()
  }, pollInterval.value)
}

async function refreshNow() {
  clearTimer()
  await refresh()
  schedule()
}

function onVisibilityChange() {
  pageVisible.value = document.visibilityState !== 'hidden'
}

watch(pollingEnabled, enabled => {
  if (enabled) void refreshNow()
  else clearTimer()
})
watch(pollInterval, () => {
  if (timer !== undefined) schedule()
})
watch(() => props.config.version, () => {
  if (pollingEnabled.value) void refreshNow()
})

onMounted(() => {
  document.addEventListener('visibilitychange', onVisibilityChange)
  if (pollingEnabled.value) void refreshNow()
})
onActivated(() => {
  deactivated.value = false
})
onDeactivated(() => {
  deactivated.value = true
  dropsOpen.value = false
})
onBeforeUnmount(() => {
  disposed = true
  clearTimer()
  document.removeEventListener('visibilitychange', onVisibilityChange)
})

// ---- 操作 ----
async function togglePause() {
  if (pausing.value || props.locked) return
  pausing.value = true
  const version = props.config.version
  const paused = !props.config.pause_upload
  try {
    const next = await props.stepUp.run(() => rawdataAPI.setUploadPause(version, paused))
    emit('config-updated', next)
    appStore.showSuccess(t(next.pause_upload ? 'admin.settings.rawdata.data.pauseDone' : 'admin.settings.rawdata.data.resumeDone'))
  } catch (error) {
    reportActionError(error, 'admin.settings.rawdata.data.pauseFailed')
  } finally {
    pausing.value = false
  }
}

async function requestUpload(file: RawdataLocalFile) {
  if (requesting.value || uploadsPaused.value || props.locked) return
  requesting.value = file.id
  try {
    await props.stepUp.run(() => rawdataAPI.uploadFile(file.id))
    appStore.showSuccess(t('admin.settings.rawdata.data.uploadQueued', { name: file.filename }))
    await refreshNow()
  } catch (error) {
    reportActionError(error, 'admin.settings.rawdata.data.uploadFailed')
  } finally {
    requesting.value = null
  }
}

// The periodic overview must not trigger a full bucket listing.
async function refreshAll() {
  bucketFiles.value?.refresh()
  await refreshNow()
}

defineExpose({ refresh: refreshAll })
</script>
