import { computed, nextTick, ref, shallowRef, watch, type ComputedRef, type Ref, type ShallowRef } from 'vue'
import { saveAs } from 'file-saver'
import { assertFileDiffSize, compareFileVersions, isFileDiffText, type FileDiffResult } from '@/components/workbench/chat/fileDiff'
import { chatError } from '@/utils/workbenchChatError'
import { isWorkbenchHTML, maxWorkbenchHTMLPreviewBytes } from '@/utils/workbenchHTML'
import type { NativePatchFileChange } from '@/workbench-native/presentation'
import type { NativeFileVersion, NativeWorkspace } from '@/workbench-native/workspace'
import { createNativeCloudFiles } from '@/workbench-native/workspace/cloud'
import type { NativeConversationFile } from '@/workbench-native/workspace/conversationSync'
import type { createNativeDeliveries } from '@/workbench-native/workspace/deliveries'

export interface UseNativeFilePreviewOptions {
  workspace: ShallowRef<NativeWorkspace | undefined>
  deliveries: ShallowRef<ReturnType<typeof createNativeDeliveries> | undefined>
  sessionId: ComputedRef<string>
  accountId: ComputedRef<number | undefined>
  getAccountSignal: () => AbortSignal | undefined
  sessionFiles: Ref<NativeFileVersion[]>
  cloudConversationFiles: ShallowRef<NativeConversationFile[]>
  cloudFilesByVersion: ComputedRef<Map<string, NativeConversationFile>>
  fileLinks: ComputedRef<Array<{ version_id: string; name: string }>>
  revokedFileIds: ComputedRef<Set<string>>
  localDraftIds: ComputedRef<Set<string>>
  localPatchFileIds: ComputedRef<Set<string>>
  compactFiles: Ref<boolean>
  fileToggle: Ref<HTMLButtonElement | undefined>
  projectFilesOpen: Ref<boolean>
  onRefresh: () => Promise<void>
  onReportError: (error: unknown) => void
}

export interface NativeFilesDrawerControls {
  focusBack: () => void
  focusClose: () => void
  focusResize: () => void
}

/**
 * 封装对话文件侧边抽屉、多格式本地/云端文件预览、版本 Diff 对比、下载及草稿保存逻辑，
 * 避免 NativeWorkbenchChatView.vue 承担过重的文件预览状态机。
 */
export function useNativeFilePreview(options: UseNativeFilePreviewOptions) {
  const filesOpen = ref(false)
  const previewVersionId = ref('')
  const previewExpanded = ref(false)
  const filePreview = shallowRef<NativeFileVersion>()
  const previewMarkup = ref('')
  const previewHTML = ref('')
  const previewText = ref('')
  const previewImage = ref('')
  const previewNote = ref('')
  const fileError = ref('')
  const diffOpen = ref(false)
  const fileDiff = shallowRef<FileDiffResult>()
  const diffError = ref('')
  const savingDraft = ref('')
  const drawerControls = ref<NativeFilesDrawerControls>()

  let previewScope: AbortController | undefined
  let diffScope: AbortController | undefined
  let filePanelTrigger: HTMLElement | undefined
  let previewTrigger: HTMLElement | undefined

  const previewName = computed(() =>
    filePreview.value?.name
    || options.fileLinks.value.find(file => file.version_id === previewVersionId.value)?.name
    || '',
  )

  const previewParentId = computed(() => {
    const file = filePreview.value
    if (!file || !isFileDiffText(file.name)) return ''
    const manifest = options.cloudFilesByVersion.value.get(file.id)
    const id = file.parentVersionId ?? manifest?.parent_local_version_id ?? (manifest?.parent_version_id
      ? options.cloudConversationFiles.value.find(parent => parent.cloud_version_id === manifest.parent_version_id)?.version_id
      : undefined)
    if (!id || id === file.id || options.revokedFileIds.value.has(id)) return ''
    const parent = options.cloudFilesByVersion.value.get(id)
    const local = options.sessionFiles.value.find(candidate => candidate.id === id)
    if ((local || parent?.state === 'synced') && isFileDiffText(local?.name ?? parent?.name ?? '')
      && !options.revokedFileIds.value.has(local?.cloud?.versionId ?? '')) return id
    return ''
  })

  watch(previewParentId, closeFileDiff)

  function closeFileDiff() {
    diffScope?.abort()
    diffScope = undefined
    diffOpen.value = false
    diffError.value = ''
    fileDiff.value = undefined
  }

  function clearPreview() {
    closeFileDiff()
    previewScope?.abort()
    previewScope = undefined
    if (previewImage.value) URL.revokeObjectURL(previewImage.value)
    previewVersionId.value = ''
    previewExpanded.value = false
    previewTrigger = undefined
    filePreview.value = undefined
    previewText.value = ''
    previewMarkup.value = ''
    previewHTML.value = ''
    previewImage.value = ''
    previewNote.value = ''
    fileError.value = ''
  }

  function openFiles() {
    options.projectFilesOpen.value = false
    if (!filesOpen.value) {
      filePanelTrigger = document.activeElement instanceof HTMLElement ? document.activeElement : undefined
    }
    filesOpen.value = true
  }

  function resetPanelTrigger() {
    filePanelTrigger = undefined
  }

  async function closeFiles() {
    const trigger = filePanelTrigger
    filePanelTrigger = undefined
    clearPreview()
    filesOpen.value = false
    await nextTick()
    if (filesOpen.value) return
    if (trigger?.isConnected && trigger !== document.body) trigger.focus({ preventScroll: true })
    if (!trigger || document.activeElement !== trigger) options.fileToggle.value?.focus({ preventScroll: true })
  }

  async function backToFiles() {
    const trigger = previewTrigger
    clearPreview()
    await nextTick()
    if (!filesOpen.value || previewVersionId.value) return
    if (trigger?.isConnected && trigger.closest('.native-file-lists')) trigger.focus({ preventScroll: true })
    if (!trigger || document.activeElement !== trigger) drawerControls.value?.focusClose()
  }

  function onFilePanelEscape() {
    if (!options.compactFiles.value && previewExpanded.value) {
      previewExpanded.value = false
      drawerControls.value?.focusResize()
    } else {
      void closeFiles()
    }
  }

  watch([filesOpen, options.compactFiles], async ([open, compact]) => {
    if (!open || !compact) return
    await nextTick()
    if (filesOpen.value && options.compactFiles.value) {
      if (previewVersionId.value) drawerControls.value?.focusBack()
      else drawerControls.value?.focusClose()
    }
  })

  async function ensureVersion(id: string, signal?: AbortSignal): Promise<NativeFileVersion> {
    const manifest = options.cloudFilesByVersion.value.get(id)
    if (manifest?.state === 'revoked') throw new Error('此文件已彻底删除。')
    const local = await options.workspace.value?.getFileVersion(id)
    if (local?.cloud && options.revokedFileIds.value.has(local.cloud.versionId)) throw new Error('此文件已彻底删除。')
    if (local) return local
    if (manifest?.state === 'pending') throw new Error('请等待原浏览器上传此文件。')
    if (manifest?.state === 'local_unavailable') throw new Error('此文件仅保存在原浏览器。')
    if (!manifest || !options.sessionId.value || !options.deliveries.value) throw new Error('这个文件版本已删除。')
    return options.deliveries.value.hydrate(options.sessionId.value, manifest, signal ?? options.getAccountSignal())
  }

  async function loadPatchDiff(change: NativePatchFileChange, signal: AbortSignal): Promise<FileDiffResult> {
    const current = options.workspace.value
    const session = options.sessionId.value
    if (!current || !session) throw new Error('会话已关闭。')
    const ids = [change.beforeId, change.afterId] as const
    for (const id of ids) {
      if (!id) continue
      const version = options.sessionFiles.value.find(file => file.id === id)
      if (!version || !options.localPatchFileIds.value.has(id)) throw new Error('此文件版本已不在当前会话的本机工作区。')
      assertFileDiffSize(version)
    }
    const [before, after] = await Promise.all(ids.map(id => id ? current.readConversationFile(session, id, signal) : undefined))
    const diff = await compareFileVersions(before, after)
    signal.throwIfAborted()
    if (current !== options.workspace.value || session !== options.sessionId.value || ids.some(id => id && !options.localPatchFileIds.value.has(id))) {
      throw new Error('文件版本已不可用。')
    }
    return diff
  }

  async function toggleFileDiff() {
    if (diffOpen.value) {
      closeFileDiff()
      return
    }
    const current = options.workspace.value
    const version = filePreview.value
    const parentId = previewParentId.value
    if (!current || !version || !parentId) return
    diffScope = new AbortController()
    const { signal } = diffScope
    diffOpen.value = true
    try {
      assertFileDiffSize(version)
      const metadata = options.sessionFiles.value.find(file => file.id === parentId) ?? options.cloudFilesByVersion.value.get(parentId)
      if (metadata?.bytes !== undefined) assertFileDiffSize({ bytes: metadata.bytes })
      const parent = await ensureVersion(parentId, signal)
      assertFileDiffSize(parent)
      signal.throwIfAborted()
      const [before, after] = await Promise.all([current.readFile(parent.id, signal), current.readFile(version.id, signal)])
      const result = await compareFileVersions(before, after)
      if (!signal.aborted) fileDiff.value = result
    } catch (error) {
      if (!signal.aborted) diffError.value = chatError(error)
    }
  }

  async function showVersion(id: string) {
    const current = options.workspace.value
    if (!current) return
    const trigger = document.activeElement
    clearPreview()
    previewTrigger = trigger instanceof HTMLElement ? trigger : undefined
    openFiles()
    previewVersionId.value = id
    previewNote.value = '正在读取文件…'
    const controller = new AbortController()
    const { signal } = controller
    previewScope = controller
    void nextTick(() => {
      if (!signal.aborted) drawerControls.value?.focusBack()
    })
    try {
      const version = await ensureVersion(id, signal)
      signal.throwIfAborted()
      filePreview.value = version
      previewNote.value = '正在读取本机文件…'
      const file = await current.readFile(id, signal)
      if (isWorkbenchHTML(file.name)) {
        if (file.size > maxWorkbenchHTMLPreviewBytes) {
          previewNote.value = '预览文件超过 2 MB，请下载原文件查看。'
          return
        }
        const html = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
        signal.throwIfAborted()
        previewHTML.value = html
      } else if (/\.docx$/i.test(file.name)) {
        const { renderDOCXPreview } = await import('@/components/workbench/chat/docxPreview')
        const html = await renderDOCXPreview(new Uint8Array(await file.arrayBuffer()), signal)
        signal.throwIfAborted()
        previewMarkup.value = html
      } else if (/\.(txt|md|json|csv)$/i.test(file.name)) {
        const text = await file.slice(0, 128 * 1024).text()
        signal.throwIfAborted()
        previewText.value = text + (file.size > 128 * 1024 ? '\n…' : '')
        previewNote.value = '文件内容为空。'
      } else if (/\.(png|jpe?g|webp|gif)$/i.test(file.name)) {
        signal.throwIfAborted()
        const mime = /\.png$/i.test(file.name)
          ? 'image/png'
          : /\.webp$/i.test(file.name)
            ? 'image/webp'
            : /\.gif$/i.test(file.name)
              ? 'image/gif'
              : 'image/jpeg'
        previewImage.value = URL.createObjectURL(file.slice(0, file.size, mime))
      } else if (/\.(xlsx|pptx)$/i.test(file.name)) {
        const { BrowserOfficeClient } = await import('@/workbench-native/office/client')
        signal.throwIfAborted()
        const reader = new BrowserOfficeClient()
        try {
          const action = /\.xlsx$/i.test(file.name) ? 'read_xlsx' : 'read_pptx'
          const result = await reader.run({ action, args: {}, source: { name: file.name, bytes: await file.arrayBuffer() } }, signal)
          signal.throwIfAborted()
          previewText.value = JSON.stringify(result.summary, null, 2)
        } finally { reader.dispose() }
      } else {
        previewNote.value = '下载原件查看此格式。'
      }
    } catch (error) {
      if (!signal.aborted) fileError.value = chatError(error)
    }
  }

  async function downloadVersion(file: NativeFileVersion) {
    fileError.value = ''
    try {
      const blob = await options.workspace.value?.readFile(file.id)
      if (blob) saveAs(blob, file.name)
    } catch (error) { fileError.value = chatError(error) }
  }

  async function downloadById(id: string) {
    try { await downloadVersion(await ensureVersion(id)) }
    catch (error) { options.onReportError(error) }
  }

  async function saveDraft(version: NativeFileVersion) {
    const current = options.workspace.value
    const account = options.accountId.value
    const signal = options.getAccountSignal()
    if (!current || !account || !signal || savingDraft.value || version.cloud || !options.localDraftIds.value.has(version.id)) return
    savingDraft.value = version.id
    fileError.value = ''
    try {
      const file = await current.readFile(version.id, signal)
      const uploaded = await createNativeCloudFiles(account).upload(file, version.id, signal)
      signal.throwIfAborted()
      await current.rememberAccountFile(version.id, uploaded)
      await options.onRefresh()
    } catch (error) {
      if (!signal.aborted && filePreview.value?.id === version.id) fileError.value = chatError(error)
    } finally {
      if (!signal.aborted) savingDraft.value = ''
    }
  }

  function reconcileAfterRefresh(files: NativeFileVersion[]) {
    if (options.revokedFileIds.value.has(previewVersionId.value) || options.revokedFileIds.value.has(filePreview.value?.cloud?.versionId ?? '')) {
      void backToFiles()
      fileError.value = '此文件已彻底删除。'
    } else if (filePreview.value) {
      filePreview.value = files.find(file => file.id === filePreview.value?.id) ?? filePreview.value
    }
  }

  return {
    filesOpen,
    previewVersionId,
    previewExpanded,
    filePreview,
    previewName,
    previewParentId,
    previewMarkup,
    previewHTML,
    previewText,
    previewImage,
    previewNote,
    fileError,
    diffOpen,
    fileDiff,
    diffError,
    savingDraft,
    drawerControls,
    clearPreview,
    closeFileDiff,
    openFiles,
    closeFiles,
    backToFiles,
    resetPanelTrigger,
    onFilePanelEscape,
    showVersion,
    ensureVersion,
    loadPatchDiff,
    toggleFileDiff,
    downloadVersion,
    downloadById,
    saveDraft,
    reconcileAfterRefresh,
  }
}
