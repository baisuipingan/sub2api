<template>
  <div class="wb-page-surface bs-chat bs-chat-files-page">
    <!-- 顶栏：空间配额进度 + 操作按钮 -->
    <header class="wb-files-head">
      <div class="wb-quota-block">
        <template v-if="quota">
          <div class="wb-quota-meta">
            <span class="wb-quota-label">{{ t('workbench.files.storageQuota') }}</span>
            <strong class="wb-quota-numbers">{{ formatBytes(quota.used_bytes) }} / {{ formatBytes(quota.max_bytes) }}</strong>
            <span class="wb-quota-sep" aria-hidden="true">·</span>
            <span class="wb-quota-count">{{ t('workbench.files.fileCount', { used: quota.used_files, max: quota.max_files }) }}</span>
          </div>
          <div class="wb-quota-track" role="progressbar" :aria-valuenow="quotaPercent" aria-valuemin="0" aria-valuemax="100">
            <span class="wb-quota-fill" :class="{ 'is-warn': quotaPercent >= 80 }" :style="{ width: `${quotaPercent}%` }" />
          </div>
        </template>
      </div>
      <div class="wb-files-actions">
        <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="reload">
          <Icon name="refresh" size="sm" :class="{ 'bs-chat-spin': loading }" />
          <span>{{ t('workbench.files.refresh') }}</span>
        </button>
        <button v-if="uploadsEnabled" type="button" class="btn btn-primary btn-sm" :disabled="uploading" @click="picker?.click()">
          <Icon name="upload" size="sm" />
          <span>{{ uploading ? t('workbench.files.uploading') : t('workbench.files.upload') }}</span>
        </button>
        <input ref="picker" type="file" hidden multiple @change="upload" />
      </div>
    </header>

    <!-- 筛选条 -->
    <div class="account-files-toolbar">
      <AccountFileFilters v-model:query="query" v-model:source="source" v-model:kind="kind" />
      <p v-if="error || actionError" class="wb-files-error" role="alert">
        <span>{{ actionError || error }}</span>
        <button v-if="error" type="button" class="bs-chat-text-button" @click="retry">{{ t('workbench.files.retry') }}</button>
      </p>
    </div>

    <!-- 主体：文件网格 + 右侧预览抽屉 -->
    <div class="bs-chat-files-body">
      <section class="account-files-grid" :aria-label="t('workbench.files.listLabel')" :aria-busy="loading">
        <article
          v-for="file in files"
          :key="file.version_id"
          class="account-file-card"
          :class="{ 'is-open': selected?.version_id === file.version_id }"
        >
          <button type="button" class="account-file-open" @click="selected = file">
            <div class="account-file-card-top">
              <span class="account-file-mark" :class="`is-${fileFormatInfo(file).tone}`" aria-hidden="true">
                <span class="account-file-ext">{{ fileFormatInfo(file).badge }}</span>
              </span>
              <span class="account-file-source-pill" :class="isGenerated(file) ? 'is-generated' : 'is-upload'">
                {{ isGenerated(file) ? t('workbench.files.sourceGenerated') : t('workbench.files.sourceUpload') }}
              </span>
            </div>
            <div class="account-file-info">
              <strong :title="file.name">{{ file.name }}</strong>
              <small>
                <span>{{ formatBytes(file.bytes) }}</span>
                <span v-if="file.conversation_count"> · {{ t('workbench.files.refCount', { count: file.conversation_count }) }}</span>
                <span v-if="file.in_library && file.conversation_count"> · {{ t('workbench.files.savedInLibrary') }}</span>
              </small>
            </div>
          </button>

          <div class="account-file-actions">
            <RouterLink
              v-if="file.origin_conversation_id"
              class="bs-chat-icon"
              :to="{ name: 'NativeWorkbenchChat', params: { conversationId: file.origin_conversation_id } }"
              :aria-label="`查看来源对话 ${file.name}`"
              :title="t('workbench.files.openOriginChat')"
            >
              <Icon name="chatBubble" size="sm" />
            </RouterLink>
            <button type="button" class="bs-chat-icon" :aria-label="`下载${file.name}`" :title="t('workbench.files.download')" @click="download(file)">
              <Icon name="download" size="sm" />
            </button>
            <button
              v-if="file.parent_version_id"
              type="button"
              class="bs-chat-icon"
              :aria-label="`版本记录 ${file.name}`"
              :title="t('workbench.files.versionHistory')"
              @click="openVersions(file)"
            >
              <Icon name="clock" size="sm" />
            </button>
            <button
              v-if="file.conversation_count && !file.in_library"
              type="button"
              class="bs-chat-text-button text-xs"
              :title="t('workbench.files.keepTitle')"
              :disabled="saving"
              @click="save(file)"
            >
              {{ t('workbench.files.keep') }}
            </button>
            <button
              type="button"
              class="bs-chat-icon account-file-delete"
              :aria-label="`删除${file.name}`"
              :title="t('workbench.files.delete')"
              @click="askDelete(file)"
            >
              <Icon name="trash" size="sm" />
            </button>
          </div>
        </article>

        <!-- 空状态 -->
        <div v-if="!files.length && !loading && !error" class="wb-empty-state">
          <div class="wb-empty-icon" aria-hidden="true">
            <Icon name="folder" size="lg" />
          </div>
          <h3>{{ query || source || kind ? t('workbench.files.emptySearch') : t('workbench.files.emptyTitle') }}</h3>
          <p v-if="!query && !source && !kind">{{ t('workbench.files.emptyDesc') }}</p>
          <button v-if="uploadsEnabled && !query && !source && !kind" type="button" class="btn btn-primary btn-sm mt-2" :disabled="uploading" @click="picker?.click()">
            <Icon name="upload" size="sm" />
            <span>{{ t('workbench.files.upload') }}</span>
          </button>
        </div>

        <p v-if="loading" class="bs-chat-muted account-files-status" role="status">{{ t('workbench.files.loading') }}</p>
        <div v-if="cursor" class="account-files-more">
          <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="loadMore">
            {{ t('workbench.files.loadMore') }}
          </button>
        </div>
      </section>

      <div v-if="selected" class="bs-chat-files-preview">
        <ResourcePreview :file="selected" :files="files" read-only hide-fullscreen @preview="selected = $event" @close="selected = null" />
      </div>
    </div>

    <!-- 版本记录弹窗 -->
    <BaseDialog :show="!!versionFile" :title="t('workbench.files.versionsTitle')" width="reading" :z-index="160" @close="closeVersions">
      <div class="space-y-2">
        <p class="break-words text-sm font-medium">{{ versionFile?.name }}</p>
        <p v-if="versionsError" class="bs-chat-small-error" role="alert">
          {{ versionsError }}
          <button type="button" class="bs-chat-text-button" @click="loadVersions(Boolean(versionCursor))">{{ t('workbench.files.retry') }}</button>
        </p>
        <article v-for="item in versions" :key="item.version_id" class="account-file-row">
          <button type="button" class="account-file-main bs-chat-text-button" @click="previewVersion(item)">
            <Icon name="document" size="md" />
            <span>
              <strong :title="item.name">{{ item.name }}</strong>
              <small>{{ item.version_id === versionFile?.version_id ? t('workbench.files.currentVersion') : '' }}{{ versionDate(item.created_at) }} · {{ formatBytes(item.bytes) }}</small>
            </span>
          </button>
          <button type="button" class="bs-chat-icon" :aria-label="`下载版本 ${item.name}`" :title="t('workbench.files.downloadVersion')" @click="downloadVersion(item)">
            <Icon name="download" size="sm" />
          </button>
        </article>
        <p v-if="versionsLoading" class="bs-chat-muted" role="status">{{ t('workbench.files.loadingVersions') }}</p>
        <p v-else-if="!versions.length && !versionsError" class="bs-chat-muted">{{ t('workbench.files.noVersions') }}</p>
        <button v-if="versionCursor" type="button" class="bs-chat-text-button" :disabled="versionsLoading" @click="loadVersions(true)">
          {{ t('workbench.files.loadEarlierVersions') }}
        </button>
      </div>
    </BaseDialog>

    <!-- 删除确认弹窗 -->
    <BaseDialog :show="!!toDelete" :title="t('workbench.files.deleteTitle')" width="narrow" :z-index="160" @close="cancelDelete">
      <div class="space-y-3 text-sm">
        <p>{{ t('workbench.files.deleteConfirm', { name: toDelete?.name ?? '' }) }}</p>
        <template v-if="toDelete?.conversation_count">
          <p>{{ t('workbench.files.deleteRefCount', { count: toDelete.conversation_count }) }}</p>
          <label class="flex items-center gap-2">
            <input v-model="deleteEverywhere" type="checkbox" :disabled="deleting" />
            {{ t('workbench.files.deleteEverywhere') }}
          </label>
          <p v-if="deleteEverywhere" class="text-xs text-red-600 dark:text-red-400">{{ t('workbench.files.deleteEverywhereWarn') }}</p>
          <p v-else class="text-xs text-gray-500 dark:text-dark-400">{{ t('workbench.files.deleteLibraryOnlyHint') }}</p>
        </template>
        <p v-else class="text-xs text-gray-500 dark:text-dark-400">{{ t('workbench.files.deletePermanentHint') }}</p>
        <p v-if="actionError" class="bs-chat-small-error" role="alert">{{ actionError }}</p>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-secondary" :disabled="deleting" @click="cancelDelete">{{ t('common.cancel') }}</button>
          <button type="button" class="btn btn-danger" :disabled="deleting" @click="remove">
            {{ deleting ? t('workbench.files.deleting') : t('workbench.files.delete') }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import AccountFileFilters from '@/components/workbench/chat/AccountFileFilters.vue'
import ResourcePreview from '@/components/workbench/chat/ResourcePreview.vue'
import { workbenchChatApi, type AccountFile } from '@/api/workbenchChat'
import { useWorkbenchAccountFiles } from '@/composables/useWorkbenchAccountFiles'
import { formatBytes } from '@/utils/format'
import { chatError } from '@/utils/workbenchChatError'
import { useAuthStore } from '@/stores/auth'
import { useWorkbenchStore } from '@/stores/workbench'
import { createNativeCloudFiles } from '@/workbench-native/workspace/cloud'
import { withSharedNativeWorkspace } from '@/workbench-native/workspace/shared'
import { saveAs } from 'file-saver'
import '@/components/workbench/chat/chat.css'

const { t } = useI18n()
const auth = useAuthStore()
const workbenchStore = useWorkbenchStore()
const ready = ref(false)
const enabled = computed(() => ready.value && Boolean(auth.user?.id))
const { files, quota, cursor, loading, error, query, source, kind, reload, loadMore, retry } = useWorkbenchAccountFiles(enabled)
const actionError = ref('')
const limits = ref({ max_files: 8, max_file_bytes: 24 * 1024 * 1024 })
const uploading = ref(false), uploadsEnabled = ref(false)
const picker = ref<HTMLInputElement | null>(null), selected = ref<AccountFile | null>(null)
const toDelete = ref<AccountFile | null>(null)
const deleting = ref(false), deleteEverywhere = ref(false), saving = ref(false)
const versionFile = ref<AccountFile | null>(null)
const versions = ref<AccountFile[]>([])
const versionCursor = ref<string>()
const versionsLoading = ref(false), versionsError = ref('')
let versionRequest: AbortController | undefined
let downloadRequest: AbortController | undefined
let epoch = 0

const quotaPercent = computed(() => {
  if (!quota.value?.max_bytes) return 0
  return Math.min(100, Math.round((quota.value.used_bytes / quota.value.max_bytes) * 100))
})

function isGenerated(file: AccountFile) {
  return file.source === 'generated' || file.role === 'output'
}

/** 按扩展名/MIME 返回统一视觉色标与短格式名 */
function fileFormatInfo(file: AccountFile): { badge: string; tone: 'blue' | 'emerald' | 'amber' | 'rose' | 'violet' | 'cyan' | 'slate' } {
  const ext = file.name.match(/\.([a-z0-9]{1,8})$/i)?.[1]?.toUpperCase() || ''
  if (ext === 'DOCX' || ext === 'DOC') return { badge: ext, tone: 'blue' }
  if (ext === 'XLSX' || ext === 'XLS' || ext === 'CSV') return { badge: ext, tone: 'emerald' }
  if (ext === 'PPTX' || ext === 'PPT') return { badge: ext, tone: 'amber' }
  if (ext === 'PDF') return { badge: 'PDF', tone: 'rose' }
  if (['PNG', 'JPG', 'JPEG', 'WEBP', 'GIF', 'SVG'].includes(ext)) return { badge: ext === 'JPEG' ? 'JPG' : ext, tone: 'violet' }
  if (['HTML', 'HTM', 'JSON', 'MD', 'PY', 'TS', 'JS'].includes(ext)) return { badge: ext, tone: 'cyan' }
  return { badge: ext.slice(0, 4) || 'FILE', tone: 'slate' }
}

watch(() => auth.user?.id, async id => {
  const owner = ++epoch
  ready.value = false
  closeVersions()
  downloadRequest?.abort()
  selected.value = null
  toDelete.value = null
  uploading.value = false
  deleting.value = false
  saving.value = false
  uploadsEnabled.value = false
  actionError.value = ''
  await nextTick()
  if (!id || owner !== epoch) return
  ready.value = true
  try {
    const status = await workbenchStore.refreshStatus()
    if (owner !== epoch || !status) return
    uploadsEnabled.value = status.uploads_enabled === true
    limits.value = { max_files: status.max_files || 8, max_file_bytes: status.max_file_bytes || 24 * 1024 * 1024 }
  } catch (failure) {
    if (owner === epoch) actionError.value = chatError(failure)
  }
}, { immediate: true, flush: 'sync' })

async function upload(event: Event) {
  const input = event.target as HTMLInputElement
  const list = Array.from(input.files || [])
  input.value = ''
  if (uploading.value || !uploadsEnabled.value || !list.length) return
  if (list.length > limits.value.max_files) {
    actionError.value = `每次最多上传 ${limits.value.max_files} 个文件`
    return
  }
  const tooLarge = list.find(file => file.size > limits.value.max_file_bytes)
  if (tooLarge) {
    actionError.value = `「${tooLarge.name}」超过 ${formatBytes(limits.value.max_file_bytes)} 限制`
    return
  }
  const owner = epoch
  uploading.value = true
  actionError.value = ''
  try {
    for (const file of list) {
      if (owner !== epoch) return
      await workbenchChatApi.upload(file)
    }
  } catch (failure) {
    if (owner === epoch) actionError.value = chatError(failure)
  } finally {
    if (owner === epoch) {
      uploading.value = false
      await reload()
    }
  }
}

async function download(file: AccountFile) {
  const account = auth.user?.id
  if (!account) return
  downloadRequest?.abort()
  downloadRequest = new AbortController()
  const { signal } = downloadRequest
  actionError.value = ''
  try {
    const result = await createNativeCloudFiles(account).download({
      versionId: file.version_id, name: file.name, mime: file.mime, bytes: file.bytes,
      sha256: file.sha256, createdAt: file.created_at,
    }, signal)
    if (!signal.aborted) saveAs(result, file.name)
  } catch (failure) {
    if (!signal.aborted) actionError.value = chatError(failure)
  }
}

function openVersions(file: AccountFile) {
  closeVersions()
  versionFile.value = file
  void loadVersions()
}
function closeVersions() {
  versionRequest?.abort()
  versionFile.value = null
  versions.value = []
  versionCursor.value = undefined
  versionsLoading.value = false
  versionsError.value = ''
}
async function loadVersions(append = false) {
  const resourceId = versionFile.value?.id
  if (!resourceId || versionsLoading.value) return
  versionRequest = new AbortController()
  const { signal } = versionRequest
  versionsLoading.value = true
  versionsError.value = ''
  try {
    const start = append ? versionCursor.value : undefined
    const page = await workbenchChatApi.resourceVersions(resourceId, start, signal)
    if (signal.aborted) return
    const prior = append ? versions.value : []
    versions.value = [...new Map([...prior, ...page.items].map(item => [item.version_id, item])).values()]
    versionCursor.value = page.next_cursor
  } catch (failure) {
    if (!signal.aborted) versionsError.value = chatError(failure)
  } finally {
    if (!signal.aborted) versionsLoading.value = false
  }
}
function versionDate(value?: string) {
  return value ? new Date(value).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }) : ''
}
function previewVersion(file: AccountFile) {
  closeVersions()
  selected.value = file
}
async function downloadVersion(file: AccountFile) {
  closeVersions()
  await download(file)
}
function askDelete(file: AccountFile) {
  toDelete.value = file
  deleteEverywhere.value = false
  actionError.value = ''
}
function cancelDelete() {
  if (deleting.value) return
  toDelete.value = null
  actionError.value = ''
}
async function remove() {
  const file = toDelete.value, owner = epoch, account = auth.user?.id
  if (!file || deleting.value) return
  deleting.value = true
  actionError.value = ''
  const removeOnlyFromLibrary = file.conversation_count && !deleteEverywhere.value
  try {
    if (removeOnlyFromLibrary) {
      await workbenchChatApi.setResourceInLibrary(file.version_id, false)
    } else {
      await workbenchChatApi.deleteResource(file.id, deleteEverywhere.value ? file.version_id : undefined)
    }
    if (owner !== epoch) return
    if (selected.value?.id === file.id) selected.value = null
    toDelete.value = null
    if (!removeOnlyFromLibrary && account) {
      void revokeCachedFile(account, file)
    }
    await reload()
  } catch (failure) {
    if (owner === epoch) actionError.value = chatError(failure)
  } finally {
    if (owner === epoch) deleting.value = false
  }
}
async function revokeCachedFile(account: number, file: AccountFile) {
  try {
    await withSharedNativeWorkspace(account, workspace => workspace.applyFileRevocation(file.version_id, file.id))
  } catch { /* 云端删除已成功，下次同步也会回收 */ }
}
async function save(file: AccountFile) {
  const owner = epoch
  if (saving.value) return
  saving.value = true
  actionError.value = ''
  try {
    await workbenchChatApi.setResourceInLibrary(file.version_id, true)
    if (owner === epoch) await reload()
  } catch (failure) {
    if (owner === epoch) actionError.value = chatError(failure)
  } finally {
    if (owner === epoch) saving.value = false
  }
}
onBeforeUnmount(() => { ++epoch; versionRequest?.abort(); downloadRequest?.abort() })
</script>

<style scoped>
.wb-files-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px 16px;
  padding: 16px 24px;
  border-bottom: 1px solid var(--bc-border);
}

.wb-quota-block {
  display: flex;
  flex: 1 1 260px;
  min-width: 0;
  max-width: 440px;
  flex-direction: column;
  gap: 6px;
}

.wb-quota-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 6px;
  font-size: 12.5px;
  color: var(--bc-muted);
}

.wb-quota-label {
  font-weight: 500;
}

.wb-quota-numbers {
  color: var(--bc-ink);
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}

.wb-quota-count {
  font-variant-numeric: tabular-nums;
}

.wb-quota-track {
  width: 100%;
  height: 5px;
  overflow: hidden;
  border-radius: 999px;
  background: var(--bc-fill-2);
}

.wb-quota-fill {
  display: block;
  height: 100%;
  min-width: 4px;
  border-radius: inherit;
  background: linear-gradient(90deg, #3478f6 0%, #60a5fa 100%);
  transition: width 240ms ease;
}

.wb-quota-fill.is-warn {
  background: linear-gradient(90deg, #f59e0b 0%, #ef4444 100%);
}

.wb-files-actions {
  display: flex;
  flex: none;
  align-items: center;
  gap: 8px;
}

.account-files-toolbar {
  padding: 12px 24px;
  border-bottom: 1px solid var(--bc-border);
  background: color-mix(in srgb, var(--bc-fill) 55%, var(--bc-page));
}

.wb-files-error {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 8px;
  font-size: 12.5px;
  color: var(--bc-warning);
}

.account-files-grid {
  display: grid;
  flex: 1;
  min-width: 0;
  align-content: start;
  grid-template-columns: repeat(auto-fill, minmax(min(248px, 100%), 1fr));
  gap: 14px;
  overflow: auto;
  padding: 20px 24px 24px;
}

.account-file-card {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 12px;
  border: 1px solid var(--bc-border);
  border-radius: 14px;
  background: var(--bc-page);
  padding: 14px;
  transition: border-color 150ms ease, box-shadow 150ms ease, background-color 150ms ease, transform 120ms ease;
}

.account-file-card:hover {
  border-color: rgba(52, 120, 246, 0.32);
  background: color-mix(in srgb, var(--bc-fill) 65%, var(--bc-page));
  box-shadow: 0 4px 14px rgba(18, 21, 55, 0.04);
}

.account-file-card.is-open {
  border-color: var(--bc-blue);
  box-shadow: 0 0 0 1px var(--bc-blue);
}

.account-file-open {
  display: flex;
  min-width: 0;
  flex-direction: column;
  align-items: stretch;
  gap: 12px;
  border: 0;
  background: transparent;
  padding: 0;
  color: inherit;
  text-align: start;
  cursor: pointer;
}

.account-file-card-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.account-file-mark {
  display: inline-flex;
  min-width: 40px;
  height: 36px;
  padding: 0 8px;
  align-items: center;
  justify-content: center;
  border-radius: 10px;
  font-weight: 700;
  letter-spacing: 0.02em;
}

.account-file-ext {
  font-size: 10.5px;
  line-height: 1;
}

.account-file-mark.is-blue { background: rgba(52, 120, 246, 0.12); color: #2563eb; }
.account-file-mark.is-emerald { background: rgba(16, 185, 129, 0.12); color: #059669; }
.account-file-mark.is-amber { background: rgba(245, 158, 11, 0.14); color: #d97706; }
.account-file-mark.is-rose { background: rgba(244, 63, 94, 0.12); color: #e11d48; }
.account-file-mark.is-violet { background: rgba(139, 92, 246, 0.12); color: #7c3aed; }
.account-file-mark.is-cyan { background: rgba(6, 182, 212, 0.12); color: #0891b2; }
.account-file-mark.is-slate { background: var(--bc-fill-2); color: var(--bc-muted); }

.dark .account-file-mark.is-blue { background: rgba(59, 130, 246, 0.2); color: #93c5fd; }
.dark .account-file-mark.is-emerald { background: rgba(16, 185, 129, 0.2); color: #6ee7b7; }
.dark .account-file-mark.is-amber { background: rgba(245, 158, 11, 0.2); color: #fcd34d; }
.dark .account-file-mark.is-rose { background: rgba(244, 63, 94, 0.2); color: #fda4af; }
.dark .account-file-mark.is-violet { background: rgba(139, 92, 246, 0.22); color: #c4b5fd; }
.dark .account-file-mark.is-cyan { background: rgba(6, 182, 212, 0.2); color: #67e8f9; }

.account-file-source-pill {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 500;
  line-height: 18px;
}

.account-file-source-pill.is-generated {
  background: rgba(52, 120, 246, 0.1);
  color: #2563eb;
}

.dark .account-file-source-pill.is-generated {
  background: rgba(59, 130, 246, 0.18);
  color: #93c5fd;
}

.account-file-source-pill.is-upload {
  background: var(--bc-fill-2);
  color: var(--bc-muted);
}

.account-file-info {
  min-width: 0;
}

.account-file-open strong,
.account-file-main strong {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13.5px;
  font-weight: 600;
  color: var(--bc-ink);
}

.account-file-open small,
.account-file-main small {
  display: block;
  margin-top: 3px;
  color: var(--bc-muted);
  font-size: 12px;
  line-height: 18px;
  font-variant-numeric: tabular-nums;
}

.account-file-actions {
  display: flex;
  align-items: center;
  gap: 2px;
  padding-top: 8px;
  border-top: 1px solid var(--bc-border);
  margin: 0 -2px -4px;
  color: var(--bc-muted);
}

.account-file-delete {
  margin-left: auto;
}

.account-file-delete:hover {
  color: #dc2626;
}

.wb-empty-state {
  grid-column: 1 / -1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 72px 24px;
  text-align: center;
}

.wb-empty-icon {
  display: flex;
  width: 52px;
  height: 52px;
  align-items: center;
  justify-content: center;
  border-radius: 16px;
  background: var(--bc-fill);
  border: 1px solid var(--bc-border);
  color: var(--bc-muted);
  margin-bottom: 4px;
}

.wb-empty-state h3 {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  color: var(--bc-ink);
}

.wb-empty-state p {
  max-width: 380px;
  margin: 0;
  font-size: 13px;
  line-height: 1.55;
  color: var(--bc-muted);
}

.account-files-status,
.account-files-more {
  grid-column: 1 / -1;
  display: flex;
  justify-content: center;
  padding-top: 8px;
}

.account-file-row {
  display: flex;
  align-items: center;
  gap: 8px;
  border-bottom: 1px solid var(--bc-border);
  padding: 12px 0;
}

.account-file-main {
  display: flex;
  flex: 1;
  min-width: 0;
  text-align: start;
}

.account-file-main > svg {
  flex: none;
  color: var(--bc-muted);
}

.account-file-main > span {
  min-width: 0;
}

@media (max-width: 767px) {
  .wb-files-head,
  .account-files-toolbar,
  .account-files-grid {
    padding-inline: 14px;
  }
  .account-files-grid {
    grid-template-columns: repeat(auto-fill, minmax(min(180px, 100%), 1fr));
  }
}
</style>
