<template>
  <aside class="project-files-drawer" aria-label="项目文件" @keydown.esc.stop="dismiss">
    <ResourcePreview v-if="selectedFile" ref="preview" class="project-file-preview" :file="selectedFile" :files="previewFiles"
      :load-file="readPreview" read-only hide-fullscreen
      @preview="previewFile($event?.version_id)" @close="requestClose" />
    <div v-show="!selectedFile" class="project-files-overview">
      <header class="project-files-header">
        <h2>项目文件</h2>
        <button ref="closeButton" type="button" class="bs-chat-icon" aria-label="关闭项目文件" title="关闭项目文件" @click="requestClose">
          <Icon name="x" size="sm" aria-hidden="true" />
        </button>
      </header>
      <div class="project-files-sync">
        <p class="project-files-notice" role="status">{{ syncLabel }}</p>
        <div v-if="sync" class="project-files-sync-actions">
          <button v-if="project.filesEnabled" type="button" class="bs-chat-text-button" :disabled="busy" @click="syncNow">立即同步</button>
          <button type="button" class="bs-chat-text-button" :disabled="busy || (!project.filesEnabled && !canEnableSync)"
            @click="confirmSync = project.filesEnabled ? 'pause' : 'enable'">{{ project.filesEnabled ? '暂停同步' : '开启文件同步' }}</button>
          <button v-if="syncStatus.state === 'conflict' && project.filesEnabled" type="button" class="bs-chat-text-button"
            :disabled="busy" @click="confirmSync = 'restore'">使用云端版本</button>
        </div>
      </div>
      <div class="project-files-actions">
        <button type="button" class="bs-chat-text-button" :disabled="busy" @click="filePicker?.click()">
          <Icon name="upload" size="sm" aria-hidden="true" />导入文件
        </button>
        <button v-if="folderImportSupported" type="button" class="bs-chat-text-button" :disabled="busy" @click="folderPicker?.click()">
          <Icon name="folder" size="sm" aria-hidden="true" />导入文件夹
        </button>
        <button type="button" class="bs-chat-text-button" :disabled="busy || !files.length" @click="downloadProject">
          <Icon name="download" size="sm" aria-hidden="true" />下载 ZIP
        </button>
        <input ref="filePicker" type="file" hidden multiple @change="importFiles" />
        <input ref="folderPicker" type="file" hidden webkitdirectory @change="importFiles" />
      </div>
      <p v-if="files.length" class="project-files-notice">{{ files.length }} 个文件 · {{ formatBytes(totalBytes) }}</p>
      <p v-if="error" class="bs-chat-page-error" role="alert">{{ error }}</p>
      <p v-if="notice" class="project-files-notice" role="status">{{ notice }}</p>
      <section class="project-files-list" aria-label="项目中的文件" :aria-busy="loading">
        <p v-if="loading" class="bs-chat-muted" role="status">正在加载项目文件…</p>
        <ProjectFileTree v-if="files.length" :files="files" :busy="busy"
          @preview="previewFile($event.id)" @download="downloadFile" @remove="fileToDelete = $event" />
        <p v-else-if="!loading && !error" class="project-files-empty">导入资料后，项目内的对话可以使用这些文件。</p>
      </section>
    </div>

    <BaseDialog :show="Boolean(fileToDelete)" title="删除项目文件" width="narrow" :z-index="160" @close="closeDelete">
      <div class="space-y-2">
        <p class="break-all text-sm">从项目中删除「{{ fileToDelete?.path }}」？</p>
        <p v-if="error" class="bs-chat-small-error" role="alert">{{ error }}</p>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-secondary" :disabled="busy" @click="closeDelete">取消</button>
          <button type="button" class="btn btn-danger" :disabled="busy" @click="deleteProjectFile">删除</button>
        </div>
      </template>
    </BaseDialog>
    <BaseDialog :show="confirmSync !== undefined" :title="syncDialogTitle" width="narrow" :z-index="160" @close="confirmSync = undefined">
      <p v-if="confirmSync === 'enable'" class="text-sm">开启后，此项目的文件会同步到账号的私有云存储。以后在其他浏览器登录同一账号即可读取。</p>
      <p v-else-if="confirmSync === 'pause'" class="text-sm">暂停后，已有的云端和浏览器文件会保留。再次开启时会检查两边的改动。</p>
      <p v-else class="text-sm">这会用云端版本替换此浏览器的项目文件。需要保留本机改动时，请先下载项目 ZIP。</p>
      <template #footer>
        <button type="button" class="btn btn-secondary" @click="confirmSync = undefined">取消</button>
        <button type="button" class="btn btn-primary" @click="applySyncChoice">{{ syncDialogTitle }}</button>
      </template>
    </BaseDialog>
  </aside>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, shallowRef, watch } from 'vue'
import { saveAs } from 'file-saver'
import { Zip, ZipPassThrough } from 'fflate'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import ProjectFileTree from './ProjectFileTree.vue'
import ResourcePreview from './ResourcePreview.vue'
import type { ChatArtifact } from '@/types/workbenchChat'
import { formatBytes } from '@/utils/format'
import { isWorkbenchProjectTextFile } from '@/utils/workbenchTextFiles'
import type { NativeProjectFileVersion, NativeWorkspace, NativeWorkspaceProject } from '@/workbench-native/workspace'
import { assertWorkbenchAccountToken } from '@/workbench-native/workspace/cloud'
import { skipProjectFolderFile } from '@/workbench-native/workspace/projectFileImport'
import type { NativeProjectCloudSync, NativeProjectFileSyncStatus } from '@/workbench-native/workspace/projectCloudSync'
import '@/components/workbench/chat/chat.css'

interface ProjectScope {
  workspace: NativeWorkspace
  userId: string
  id: string
  signal: AbortSignal
  request: number
}
const props = defineProps<{ project: NativeWorkspaceProject; workspace: NativeWorkspace; sync?: NativeProjectCloudSync; canEnableSync?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const files = shallowRef<NativeProjectFileVersion[]>([])
const scope = shallowRef<ProjectScope>()
const selectedVersion = ref<string>()
const fileToDelete = shallowRef<NativeProjectFileVersion>()
const closeButton = ref<HTMLButtonElement>()
const preview = ref<InstanceType<typeof ResourcePreview>>()
const filePicker = ref<HTMLInputElement>()
const folderPicker = ref<HTMLInputElement>()
const loading = ref(false), busy = ref(false), error = ref(''), notice = ref('')
const confirmSync = ref<'enable' | 'pause' | 'restore'>()
const syncStatus = shallowRef<NativeProjectFileSyncStatus>({ state: 'local' })
const syncDialogTitle = computed(() => confirmSync.value === 'restore' ? '使用云端版本' : confirmSync.value === 'pause' ? '暂停文件同步' : '开启文件同步')
const syncLabel = computed(() => {
  if (props.sync && !props.canEnableSync) return '站点私有文件存储暂不可用。'
  if (!props.project.filesEnabled || !props.sync) return '项目文件保存在此浏览器。'
  switch (syncStatus.value.state) {
    case 'ready': return '项目文件已同步'
    case 'conflict': return '两边修改了同一文件。本机改动已保留。'
    case 'offline': return '暂时无法连接云端，本机文件已保留。'
    default: return '项目文件待同步'
  }
})
const folderImportSupported = 'webkitdirectory' in document.createElement('input')
const totalBytes = computed(() => files.value.reduce((total, file) => total + file.bytes, 0))
const previewFiles = computed<ChatArtifact[]>(() => files.value.map(file => ({
  id: file.resourceId, version_id: file.id, name: file.name, mime: file.mime, bytes: file.bytes, source: file.source,
  preview_kind: /\.(?:md|markdown)$/i.test(file.name) ? 'markdown' : isWorkbenchProjectTextFile(file.name) ? 'text' : undefined,
})))
const selectedFile = computed(() => previewFiles.value.find(file => file.version_id === selectedVersion.value) ?? null)
let previewTrigger: HTMLElement | undefined

onMounted(() => closeButton.value?.focus({ preventScroll: true }))

watch([() => props.sync, () => props.project.id, () => props.project.filesEnabled], ([sync, id, enabled], previous, onCleanup) => {
  syncStatus.value = sync?.getStatus(id) ?? { state: 'local' }
  if (!sync) return
  const unsubscribe = sync.subscribe((projectId, status) => { if (id === projectId) syncStatus.value = status })
  onCleanup(unsubscribe)
  if (enabled && (sync !== previous?.[0] || id !== previous?.[1] || !previous?.[2])) {
    void sync.syncFiles(id).catch(() => { /* The project sync status reports the failure. */ })
  }
}, { immediate: true })

async function previewFile(versionId?: string) {
  const trigger = document.activeElement
  if (versionId && !selectedVersion.value) previewTrigger = trigger instanceof HTMLElement ? trigger : undefined
  selectedVersion.value = versionId
  await nextTick()
  if (selectedVersion.value !== versionId) return
  if (versionId) {
    preview.value?.focusBack()
    return
  }
  const previous = previewTrigger
  previewTrigger = undefined
  const focusTarget = previous?.isConnected ? previous : closeButton.value
  focusTarget?.focus({ preventScroll: true })
}

function requestClose() {
  emit('close')
}

function dismiss() {
  if (fileToDelete.value) closeDelete()
  else if (selectedVersion.value) void previewFile()
  else requestClose()
}

function stillCurrent(current: ProjectScope) {
  return scope.value === current && props.workspace === current.workspace && props.project.id === current.id && !current.signal.aborted
}

function assertCurrent(current: ProjectScope) {
  if (!stillCurrent(current)) throw new DOMException('项目已变更。', 'AbortError')
  assertWorkbenchAccountToken(current.userId)
}

async function refresh(current: ProjectScope) {
  const request = ++current.request
  try {
    assertCurrent(current)
    const versions = await current.workspace.listProjectFiles(current.id)
    assertCurrent(current)
    if (current.request !== request) return
    files.value = versions
    if (selectedVersion.value && !versions.some(file => file.id === selectedVersion.value)) void previewFile()
  } catch (cause) {
    if (stillCurrent(current) && current.request === request) error.value = cause instanceof Error ? cause.message : '无法读取项目文件。'
  } finally {
    if (stillCurrent(current) && current.request === request) loading.value = false
  }
}

watch([() => props.workspace, () => props.project.id], ([workspace, id], _previous, onCleanup) => {
  const controller = new AbortController()
  files.value = []
  selectedVersion.value = undefined
  previewTrigger = undefined
  fileToDelete.value = undefined
  busy.value = false
  error.value = ''
  notice.value = ''
  loading.value = true
  const current: ProjectScope = { workspace, userId: workspace.userId, id, signal: controller.signal, request: 0 }
  scope.value = current
  const unsubscribe = workspace.observe(event => {
    if (event.type === 'files' && event.projectId === id) void refresh(current)
  })
  onCleanup(() => { controller.abort(); unsubscribe() })
  void refresh(current)
}, { immediate: true })

async function fileAction(action: (current: ProjectScope) => Promise<void>) {
  const current = scope.value
  if (!current || busy.value) return
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    assertCurrent(current)
    await action(current)
  } catch (cause) {
    if (stillCurrent(current)) {
      notice.value = ''
      error.value = cause instanceof Error ? cause.message : '无法操作项目文件。'
    }
  } finally {
    if (stillCurrent(current)) busy.value = false
  }
}

function syncNow() {
  const sync = props.sync
  if (sync) void fileAction(async ({ id }) => { await sync.syncFiles(id) })
}

function applySyncChoice() {
  const sync = props.sync
  const choice = confirmSync.value
  confirmSync.value = undefined
  if (!sync || !choice) return
  void fileAction(async ({ id }) => {
    if (choice === 'restore') await sync.acceptCloudFiles(id)
    else await sync.setFilesEnabled(id, choice === 'enable')
  })
}

function importFiles(event: Event) {
  const input = event.target as HTMLInputElement
  const chosen = Array.from(input.files ?? [])
  input.value = ''
  if (!chosen.length) return
  const eligible = chosen.flatMap(file => {
    const relative = file.webkitRelativePath
    if (relative && skipProjectFolderFile(relative)) return []
    return [{ file, path: relative ? relative.slice(relative.indexOf('/') + 1) : file.name }]
  })
  const skipped = chosen.length - eligible.length
  const skippedNotice = skipped ? `已跳过 ${skipped} 个依赖、版本库、系统或凭证文件。` : ''
  void fileAction(async current => {
    if (!eligible.length) { notice.value = skippedNotice; return }
    await current.workspace.commitProjectFiles(current.id, eligible.map(({ file, path }) => ({
      kind: 'write', path, blob: file, source: 'upload',
    })), current.signal)
    assertCurrent(current)
    await refresh(current)
    if (stillCurrent(current)) notice.value = `已导入 ${eligible.length} 个项目文件。${skippedNotice}`
  })
}

async function readProjectFile(current: ProjectScope, file: NativeProjectFileVersion, signal = current.signal) {
  assertCurrent(current)
  const data = await current.workspace.readProjectFile(current.id, file.path, file.id, signal)
  assertCurrent(current)
  return data
}

async function readPreview(versionId: string, signal: AbortSignal) {
  const current = scope.value
  const file = files.value.find(item => item.id === versionId)
  if (!current || !file) throw new Error('项目文件已变更，请刷新后重试。')
  const blob = await readProjectFile(current, file, signal)
  signal.throwIfAborted()
  return blob
}

function downloadFile(file: NativeProjectFileVersion) {
  void fileAction(async current => {
    const data = await readProjectFile(current, file)
    saveAs(data, file.name)
  })
}

function downloadProject() {
  void fileAction(async current => {
    const name = props.project.name
    const chunks: Uint8Array[] = []
    const archive = new Zip((failure, bytes) => {
      if (failure) throw failure
      chunks.push(bytes)
    })
    notice.value = '正在打包项目文件…'
    for (const file of files.value) {
      const data = await readProjectFile(current, file)
      const entry = new ZipPassThrough(file.path)
      archive.add(entry)
      const reader = data.stream().getReader()
      try {
        for (;;) {
          assertCurrent(current)
          const part = await reader.read()
          if (part.done) { entry.push(new Uint8Array(), true); break }
          entry.push(part.value)
        }
      } finally {
        await reader.cancel()
        reader.releaseLock()
      }
    }
    archive.end()
    assertCurrent(current)
    saveAs(new Blob(chunks, { type: 'application/zip' }), `${name}.zip`)
    notice.value = ''
  })
}

function closeDelete() { if (!busy.value) fileToDelete.value = undefined }

function deleteProjectFile() {
  const file = fileToDelete.value
  if (!file) return
  void fileAction(async current => {
    await current.workspace.commitProjectFiles(current.id, [{
      kind: 'delete', path: file.path, baseVersionId: file.id,
    }], current.signal)
    assertCurrent(current)
    fileToDelete.value = undefined
    await refresh(current)
  })
}
</script>

<style scoped>
.project-files-drawer, .project-files-overview { display: flex; flex-direction: column; min-height: 0; }
.project-files-overview { flex: 1; }
.project-files-header { display: flex; align-items: center; justify-content: space-between; flex: none; min-height: 48px; padding: 8px 12px; border-bottom: 1px solid var(--bc-border); }
.project-files-header h2 { font-weight: 600; }
.project-files-actions { display: flex; flex-wrap: wrap; gap: 4px; padding: 8px 12px; }
.project-files-sync { padding-top: 8px; }
.project-files-sync-actions { display: flex; flex-wrap: wrap; gap: 2px 4px; padding-inline: 12px; }
.project-files-actions > button { gap: 5px; }
.project-files-notice, .project-files-empty { margin: 0; color: var(--bc-muted); font-size: 13px; }
.project-files-notice { padding: 2px 16px 6px; }
.project-files-list { flex: 1; min-width: 0; min-height: 0; overflow: auto; overscroll-behavior: contain; scrollbar-width: thin; padding: 8px 12px; }
.project-files-empty { padding: 6px 4px; }
.project-files-drawer > .project-file-preview { flex: 1; min-width: 0; min-height: 0; width: 100%; border: 0; border-radius: 0; }
</style>
