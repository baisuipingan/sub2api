<template>
  <aside
    :id="panelId"
    class="native-files"
    :class="{ 'native-files-previewing': previewVersionId, 'native-files-expanded': previewExpanded }"
    :aria-label="t('workbench.chat.conversationFiles')"
    @keydown.esc.stop="emit('escape')"
  >
    <header class="native-file-header">
      <div v-if="previewVersionId" class="native-file-heading">
        <button
          ref="previewBack"
          type="button"
          class="bs-chat-icon"
          :aria-label="t('workbench.chat.backToFiles')"
          :title="t('workbench.chat.backToFiles')"
          @click="emit('back')"
        >
          <Icon name="arrowLeft" size="sm" />
        </button>
        <h2 :title="previewName">{{ previewName || t('workbench.chat.filePreviewTitle') }}</h2>
      </div>
      <h2 v-else>{{ t('workbench.chat.conversationFiles') }}</h2>

      <div class="native-file-header-actions">
        <button
          v-if="previewVersionId && !compactFiles"
          ref="previewResize"
          type="button"
          class="bs-chat-text-button native-preview-resize"
          @click="emit('update:previewExpanded', !previewExpanded)"
        >
          <Icon :name="previewExpanded ? 'arrowRight' : 'arrowsUpDown'" size="sm" :class="{ 'native-expand-icon': !previewExpanded }" />
          {{ previewExpanded ? t('workbench.chat.restoreSplit') : t('workbench.chat.expandPreview') }}
        </button>
        <button
          ref="fileClose"
          type="button"
          class="bs-chat-icon"
          :aria-label="t('workbench.chat.closeFilePanel')"
          :title="t('workbench.chat.closeFilePanel')"
          @click="emit('close')"
        >
          <Icon name="x" size="sm" />
        </button>
      </div>
    </header>

    <div v-if="previewVersionId" class="native-file-preview">
      <div v-if="filePreview" class="native-actions native-preview-actions">
        <button type="button" class="bs-chat-text-button" @click="emit('download', filePreview)">
          {{ t('workbench.chat.download') }}
        </button>
        <button v-if="previewParentId" type="button" class="bs-chat-text-button" :aria-pressed="diffOpen" @click="emit('toggleDiff')">
          {{ diffOpen ? t('workbench.chat.backToPreview') : t('workbench.chat.viewDiff') }}
        </button>
        <button
          v-if="uploadsEnabled && localDraftIds.has(filePreview.id) && !filePreview.cloud"
          type="button"
          class="bs-chat-text-button"
          :disabled="!!savingDraft"
          @click="emit('saveDraft', filePreview)"
        >
          {{ savingDraft === filePreview.id ? t('workbench.chat.savingDraft') : t('workbench.chat.saveToMyFiles') }}
        </button>
        <span class="native-subtle">{{ fileSyncLabel(filePreview.id) }}</span>
        <button
          v-if="deliveryFailures[filePreview.id]"
          type="button"
          class="bs-chat-text-button"
          :disabled="retryingSync"
          @click="emit('retrySync')"
        >
          {{ t('workbench.chat.retryUpload') }}
        </button>
      </div>
      <div class="native-preview-content">
        <template v-if="diffOpen">
          <NativeFileDiff v-if="fileDiff" :diff="fileDiff" />
          <p v-else-if="diffError" class="bs-chat-small-error native-file-error" role="alert">{{ diffError }}</p>
          <p v-else class="native-subtle native-preview-note" role="status">{{ t('workbench.chat.comparingVersions') }}</p>
        </template>
        <iframe v-else-if="previewMarkup" class="native-preview-document" title="Word 阅读预览" sandbox="" :srcdoc="previewMarkup" />
        <HtmlPreview v-else-if="previewHTML" :html="previewHTML" :title="previewName" auto-run />
        <div v-else-if="previewImage" class="native-preview-image"><img :src="previewImage" :alt="previewName" /></div>
        <pre v-else-if="previewText" class="native-preview-text">{{ previewText }}</pre>
        <p v-else-if="!fileError" class="native-subtle native-preview-note" role="status">{{ previewNote }}</p>
      </div>
    </div>

    <div v-show="!previewVersionId" class="native-file-lists">
      <p v-if="!conversationFileCount && !localDrafts.length" class="native-subtle">{{ t('workbench.chat.filesEmpty') }}</p>
      <section v-for="group in conversationFileGroups" :key="group.title">
        <h3>{{ group.title }}</h3>
        <div v-for="file in group.files" :key="file.version_id" class="native-file-row">
          <button
            type="button"
            class="native-file-button"
            :title="file.name"
            :disabled="revokedFileIds.has(file.version_id)"
            @click="emit('selectVersion', file.version_id)"
          >
            {{ file.name }}
          </button>
          <span class="native-subtle">{{ fileSyncLabel(file.version_id) }}</span>
          <button
            v-if="deliveryFailures[file.version_id] && !file.revoked"
            type="button"
            class="bs-chat-text-button native-file-failed"
            :title="deliveryFailures[file.version_id]"
            :aria-label="`重试上传 ${file.name}`"
            :disabled="retryingSync"
            @click="emit('retrySync')"
          >
            重试
          </button>
        </div>
      </section>
      <details v-if="localDrafts.length" class="native-local-drafts">
        <summary>{{ t('workbench.chat.localDrafts') }} <span class="native-subtle">{{ localDrafts.length }}</span></summary>
        <div v-for="file in localDrafts" :key="file.id" class="native-file-row">
          <button type="button" class="native-file-button" :title="file.name" @click="emit('selectVersion', file.id)">{{ file.name }}</button>
        </div>
      </details>
    </div>

    <p v-if="fileError" class="bs-chat-small-error native-file-error" role="alert">{{ fileError }}</p>
  </aside>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import HtmlPreview from './HtmlPreview.vue'
import NativeFileDiff from './NativeFileDiff.vue'
import type { FileDiffResult } from './fileDiff'
import type { NativeFileVersion } from '@/workbench-native/workspace'

export interface ConversationFileGroup {
  title: string
  files: Array<{ version_id: string; name: string; revoked?: boolean }>
}

const { t } = useI18n()

defineProps<{
  panelId: string
  previewVersionId: string
  previewExpanded: boolean
  previewName: string
  previewParentId?: string
  compactFiles: boolean
  filePreview?: NativeFileVersion
  uploadsEnabled?: boolean
  localDraftIds: Set<string>
  savingDraft: string
  deliveryFailures: Record<string, string>
  retryingSync: boolean
  diffOpen: boolean
  fileDiff?: FileDiffResult
  diffError: string
  previewMarkup: string
  previewHTML: string
  previewImage: string
  previewText: string
  previewNote: string
  fileError: string
  conversationFileCount: number
  conversationFileGroups: ConversationFileGroup[]
  localDrafts: NativeFileVersion[]
  revokedFileIds: Set<string>
  fileSyncLabel: (id: string) => string
}>()

const emit = defineEmits<{
  escape: []
  back: []
  close: []
  'update:previewExpanded': [expanded: boolean]
  download: [file: NativeFileVersion]
  toggleDiff: []
  saveDraft: [file: NativeFileVersion]
  retrySync: []
  selectVersion: [id: string]
}>()

const previewBack = ref<HTMLButtonElement>()
const previewResize = ref<HTMLButtonElement>()
const fileClose = ref<HTMLButtonElement>()

defineExpose({
  focusBack: () => previewBack.value?.focus({ preventScroll: true }),
  focusClose: () => fileClose.value?.focus({ preventScroll: true }),
  focusResize: () => previewResize.value?.focus({ preventScroll: true }),
})
</script>

<style scoped>
.native-files {
  display: flex;
  flex-direction: column;
  flex: 0 0 clamp(290px, 28vw, 400px);
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  border-inline-start: 1px solid var(--bc-border);
  background: var(--bc-page);
}
.native-files-previewing { flex-basis: clamp(400px, 50%, 780px); }
/* 扩大预览时以绝对定位铺满 .native-body（层级须高于“回到底部”按钮），避免压缩左侧对话栏 */
.native-files-expanded { position: absolute; inset: 0; z-index: 30; flex-basis: 100%; border-inline-start: 0; }
.native-file-header, .native-file-heading, .native-file-row { display: flex; align-items: center; gap: 8px; min-width: 0; }
.native-file-header {
  flex: none;
  justify-content: space-between;
  min-height: 48px;
  padding: 8px 14px;
  border-bottom: 1px solid var(--bc-border);
  background: var(--bc-fill);
}
.native-file-header h2 { font-size: 13.5px; font-weight: 600; color: var(--bc-ink); }
.native-file-lists h3 { font-size: 11.5px; font-weight: 600; color: var(--bc-muted); letter-spacing: 0.02em; }
.native-file-header-actions { display: flex; align-items: center; flex: none; gap: 4px; }
.native-preview-resize { display: flex; align-items: center; gap: 5px; white-space: nowrap; }
.native-expand-icon { transform: rotate(90deg); }
.native-file-lists { flex: 1; min-height: 0; overflow: auto; padding: 14px 14px; }
.native-file-lists section + section, .native-local-drafts { margin-top: 16px; padding-top: 14px; border-top: 1px solid var(--bc-border); }
.native-file-lists h3 { margin: 0 0 8px 4px; }
.native-local-drafts summary { margin-bottom: 8px; font-size: 12px; font-weight: 500; color: var(--bc-muted); cursor: pointer; }
.native-file-heading h2, .native-file-button { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.native-file-heading > button, .native-file-row > .bs-chat-text-button { flex: none; }
.native-file-row .native-file-button { flex: 1; }
.native-file-button {
  display: block;
  width: 100%;
  padding: 8px 10px;
  border-radius: 10px;
  text-align: start;
  font-size: 13px;
  color: var(--bc-ink);
  transition: background-color 140ms ease, color 140ms ease;
}
.native-file-button:not(:disabled):hover { background: var(--bc-fill); }
.native-file-button:disabled { opacity: .55; cursor: default; }
.native-file-failed { color: var(--bc-warning, #b45309); }
.native-file-preview { display: flex; flex: 1; flex-direction: column; min-height: 0; }
.native-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 6px 10px; }
.native-preview-actions {
  flex: none;
  padding: 7px 14px;
  border-bottom: 1px solid var(--bc-border);
  background: var(--bc-page);
}
.native-subtle { color: var(--bc-muted); font-size: 12px; }
.native-preview-content { display: flex; flex: 1; flex-direction: column; min-height: 0; overflow: auto; background: var(--bc-fill); }
.native-file-lists, .native-preview-content { overscroll-behavior: contain; scrollbar-width: thin; }
.native-preview-document { display: block; flex: 1; width: 100%; min-height: 0; border: 0; }
.native-preview-content :deep(.bso-html-preview iframe) { min-height: 0; }
.native-preview-text { margin: 0; padding: 18px 20px; white-space: pre-wrap; overflow-wrap: anywhere; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12.5px; line-height: 1.65; }
.native-preview-image { display: grid; place-items: center; min-height: 100%; padding: 20px; }
.native-preview-image img { display: block; max-width: 100%; height: auto; border-radius: 10px; }
.native-preview-note, .native-file-error { padding: 14px 16px; }
@media (max-width: 820px) {
  .native-files { position: absolute; z-index: 10; inset: 0; border-inline-start: 0; }
}
</style>
