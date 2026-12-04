<template>
  <WorkbenchChatLayout files-enabled mobile-title="我的文件" :chat-enabled="chatEnabled"
    @new-conversation="router.push(workbenchConversationRoute())">
    <div class="bs-chat bs-chat-files-page">
      <header class="bs-chat-files-header">
        <div>
          <h1>我的文件</h1>
          <p v-if="quota">{{ formatBytes(quota.used_bytes) }} / {{ formatBytes(quota.max_bytes) }} · {{ quota.used_files }} / {{ quota.max_files }} 个文件</p>
        </div>
        <button type="button" class="btn btn-secondary" :disabled="loading" @click="reload">
          <Icon name="refresh" size="sm" :class="{ 'bs-chat-spin': loading }" />刷新
        </button>
        <button v-if="uploadsEnabled" type="button" class="btn btn-primary" :disabled="uploading" @click="picker?.click()">
          <Icon name="upload" size="sm" />{{ standaloneAgent ? (uploading ? '正在导入…' : '导入文件') : (uploading ? '正在上传…' : '上传文件') }}
        </button>
        <input ref="picker" type="file" hidden multiple @change="upload" />
      </header>
      <div class="account-files-toolbar">
        <AccountFileFilters v-model:query="query" v-model:source="source" v-model:kind="kind" />
        <p v-if="error || actionError" class="bs-chat-page-error" role="alert">
          {{ actionError || error }}
          <button v-if="error" type="button" class="bs-chat-text-button" @click="retry">重试</button>
        </p>
      </div>
      <div class="bs-chat-files-body">
        <section class="account-files-grid" aria-label="文件列表" :aria-busy="loading">
          <article v-for="file in files" :key="file.version_id" class="account-file-card" :class="{ 'is-open': selected?.version_id === file.version_id }">
            <button type="button" class="account-file-open" @click="selected = file">
              <span class="account-file-mark" aria-hidden="true">
                <Icon name="document" size="md" />
              </span>
              <span>
                <strong :title="file.name">{{ file.name }}</strong>
                <small>{{ formatBytes(file.bytes) }} · {{ file.source === 'generated' || file.role === 'output' ? '对话成果' : '上传资料' }}<span v-if="file.conversation_count"> · {{ file.conversation_count }} 个对话引用</span><span v-if="file.in_library && file.conversation_count"> · 已保留</span></small>
              </span>
            </button>
            <div class="account-file-actions">
              <RouterLink v-if="file.origin_conversation_id" class="bs-chat-icon" :to="{ name: 'NativeWorkbenchChat', params: { conversationId: file.origin_conversation_id } }" :aria-label="`查看来源对话 ${file.name}`" title="查看来源对话">
                <Icon name="chatBubble" size="sm" />
              </RouterLink>
              <button type="button" class="bs-chat-icon" :aria-label="`下载${file.name}`" title="下载" @click="download(file)">
                <Icon name="download" size="sm" />
              </button>
              <button v-if="file.parent_version_id" type="button" class="bs-chat-icon" :aria-label="`版本记录 ${file.name}`" title="版本记录" @click="openVersions(file)">
                <Icon name="clock" size="sm" />
              </button>
              <button v-if="file.conversation_count && !file.in_library" type="button" class="bs-chat-text-button" title="删除原对话后仍保留此文件" :disabled="saving" @click="save(file)">保留</button>
              <button type="button" class="bs-chat-icon account-file-delete" :aria-label="`删除${file.name}`" title="删除" @click="askDelete(file)">
                <Icon name="trash" size="sm" />
              </button>
            </div>
          </article>
          <p v-if="!files.length && !loading && !error" class="bs-chat-empty-library">
            {{ query || source || kind ? '没有找到匹配的文件。' : '上传的资料和对话成果会显示在这里。' }}
          </p>
          <p v-if="loading" class="bs-chat-muted account-files-status" role="status">正在加载文件…</p>
          <button v-if="cursor" type="button" class="bs-chat-text-button account-files-more" :disabled="loading" @click="loadMore">加载更多</button>
        </section>
        <div v-if="selected" class="bs-chat-files-preview">
          <ResourcePreview :file="selected" :files="files" :load-file="standaloneAgent ? readStandaloneFile : undefined" read-only hide-fullscreen
            @preview="selected = $event" @close="selected = null" />
        </div>
      </div>
      <BaseDialog :show="!!versionFile" title="文件版本记录" width="reading" :z-index="160" @close="closeVersions">
        <div class="space-y-2">
          <p class="break-words text-sm font-medium">{{ versionFile?.name }}</p>
          <p v-if="versionsError" class="bs-chat-small-error" role="alert">
            {{ versionsError }}
            <button type="button" class="bs-chat-text-button" @click="loadVersions(Boolean(versionCursor))">重试</button>
          </p>
          <article v-for="item in versions" :key="item.version_id" class="account-file-row">
            <button type="button" class="account-file-main bs-chat-text-button" @click="previewVersion(item)">
              <Icon name="document" size="md" />
              <span>
                <strong :title="item.name">{{ item.name }}</strong>
                <small>{{ item.version_id === versionFile?.version_id ? '当前版本 · ' : '' }}{{ versionDate(item.created_at) }} · {{ formatBytes(item.bytes) }}</small>
              </span>
            </button>
            <button type="button" class="bs-chat-icon" :aria-label="`下载版本 ${item.name}`" title="下载版本" @click="downloadVersion(item)">
              <Icon name="download" size="sm" />
            </button>
          </article>
          <p v-if="versionsLoading" class="bs-chat-muted" role="status">正在加载版本…</p>
          <p v-else-if="!versions.length && !versionsError" class="bs-chat-muted">没有可用的版本。</p>
          <button v-if="versionCursor" type="button" class="bs-chat-text-button" :disabled="versionsLoading" @click="loadVersions(true)">加载更早的版本</button>
        </div>
      </BaseDialog>
      <BaseDialog :show="!!toDelete" title="删除文件" width="narrow" :z-index="160" @close="cancelDelete">
        <div class="space-y-3 text-sm">
          <p>删除「{{ toDelete?.name }}」？</p>
          <template v-if="toDelete?.conversation_count">
            <p>有 {{ toDelete.conversation_count }} 个对话引用此文件。</p>
            <label class="flex items-center gap-2">
              <input v-model="deleteEverywhere" type="checkbox" :disabled="deleting" />
              同时删除对话中的文件
            </label>
            <p v-if="deleteEverywhere">将永久删除此文件的全部版本。相关对话将无法再打开这些文件。</p>
            <p v-else>此文件将从「我的文件」移除，原对话仍可访问。</p>
          </template>
          <p v-else>{{ standaloneAgent ? '将此版本从本机文件库移除。已引用它的对话仍可访问。' : '将从账号中永久删除此文件的全部版本。' }}</p>
          <p v-if="actionError" class="bs-chat-small-error" role="alert">{{ actionError }}</p>
        </div>
        <template #footer>
          <div class="flex justify-end gap-2">
            <button type="button" class="btn btn-secondary" :disabled="deleting" @click="cancelDelete">取消</button>
            <button type="button" class="btn btn-danger" :disabled="deleting" @click="remove">{{ deleting ? '正在删除…' : '删除' }}</button>
          </div>
        </template>
      </BaseDialog>
    </div>
  </WorkbenchChatLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import WorkbenchChatLayout from '@/components/layout/WorkbenchChatLayout.vue'
import { workbenchConversationRoute } from '@/router/workbenchConversation'
import { standaloneAgent } from '@/standalone-agent/mode'
import { importStandaloneFile, readStandaloneFile, removeStandaloneFile, standaloneFileVersions } from '@/standalone-agent/library'
import Icon from '@/components/icons/Icon.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import AccountFileFilters from '@/components/workbench/chat/AccountFileFilters.vue'
import ResourcePreview from '@/components/workbench/chat/ResourcePreview.vue'
import { workbenchChatApi, type AccountFile } from '@/api/workbenchChat'
import { useWorkbenchAccountFiles } from '@/composables/useWorkbenchAccountFiles'
import { formatBytes } from '@/utils/format'
import { chatError } from '@/utils/workbenchChatError'
import { useAuthStore } from '@/stores/auth'
import { createNativeCloudFiles } from '@/workbench-native/workspace/cloud'
import { openNativeWorkspace } from '@/workbench-native/workspace'
import { saveAs } from 'file-saver'
import '@/components/workbench/chat/chat.css'

const auth = useAuthStore()
const router = useRouter()
const ready = ref(false)
const chatEnabled = ref(standaloneAgent)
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
  chatEnabled.value = standaloneAgent
  actionError.value = ''
  await nextTick()
  if (!id || owner !== epoch) return
  ready.value = true
  try {
    const status = await workbenchChatApi.status()
    if (owner !== epoch) return
    uploadsEnabled.value = standaloneAgent || status.uploads_enabled === true
    chatEnabled.value = standaloneAgent || status.browser_native_enabled === true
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
      if (standaloneAgent) await importStandaloneFile(file)
      else await workbenchChatApi.upload(file)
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
    const result = standaloneAgent ? await readStandaloneFile(file.version_id, signal) : await createNativeCloudFiles(account).download({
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
    const page = standaloneAgent ? await standaloneFileVersions(resourceId, start, signal)
      : await workbenchChatApi.resourceVersions(resourceId, start, signal)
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
    if (standaloneAgent) await removeStandaloneFile(file.version_id)
    else if (removeOnlyFromLibrary) {
      await workbenchChatApi.setResourceInLibrary(file.version_id, false)
    } else {
      await workbenchChatApi.deleteResource(file.id, deleteEverywhere.value ? file.version_id : undefined)
    }
    if (owner !== epoch) return
    if (selected.value?.id === file.id) selected.value = null
    toDelete.value = null
    if (!standaloneAgent && !removeOnlyFromLibrary && account) {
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
  // A later conversation pull also removes cached bytes when this browser's workspace is unavailable.
  const workspace = await openNativeWorkspace(account).catch(() => undefined)
  try { await workspace?.applyFileRevocation(file.version_id, file.id) }
  catch { /* The cloud deletion has already succeeded. */ }
  finally { workspace?.close() }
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
.account-files-toolbar { padding: 16px 32px; border-bottom: 1px solid var(--bc-border); }
.account-files-grid {
  display: grid;
  flex: 1;
  min-width: 0;
  align-content: start;
  grid-template-columns: repeat(auto-fill, minmax(min(220px, 100%), 1fr));
  gap: 12px;
  overflow: auto;
  padding: 16px 32px 20px;
}
.account-file-card {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 10px;
  border: 1px solid var(--bc-border);
  border-radius: 14px;
  background: var(--bc-fill);
  padding: 14px 14px 8px;
}
.account-file-card:hover,
.account-file-card.is-open { border-color: #c5cedd; }
.dark .account-file-card:hover,
.dark .account-file-card.is-open { border-color: #4a5164; }
.account-file-card.is-open { box-shadow: inset 0 0 0 1px var(--bc-blue); }
.account-file-open {
  display: flex;
  min-width: 0;
  flex-direction: column;
  align-items: flex-start;
  gap: 12px;
  border: 0;
  background: transparent;
  padding: 0;
  color: inherit;
  text-align: start;
  cursor: pointer;
}
.account-file-mark {
  display: inline-flex;
  width: 36px;
  height: 36px;
  align-items: center;
  justify-content: center;
  border-radius: 10px;
  background: var(--bc-page);
  color: var(--bc-blue);
}
.account-file-open > span:last-child { min-width: 0; max-width: 100%; }
.account-file-open strong,
.account-file-main strong { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 500; }
.account-file-open small,
.account-file-main small { display: block; color: var(--bc-muted); font-size: 12px; line-height: 18px; }
.account-file-actions { display: flex; align-items: center; gap: 2px; margin: 0 -4px; }
.account-file-delete { margin-left: auto; }
.account-files-status,
.account-files-more,
.bs-chat-empty-library { grid-column: 1 / -1; }
.account-file-row { display: flex; align-items: center; gap: 8px; border-bottom: 1px solid var(--bc-border); padding: 12px 0; }
.account-file-main { display: flex; flex: 1; min-width: 0; text-align: start; }
.account-file-main > svg { flex: none; color: var(--bc-muted); }
.account-file-main > span { min-width: 0; }
@media (max-width: 767px) {
  .account-files-toolbar, .account-files-grid { padding-inline: 12px; }
  .account-files-grid { grid-template-columns: repeat(auto-fill, minmax(min(160px, 100%), 1fr)); }
}
</style>
