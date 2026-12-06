<template>
  <div class="bso-html-preview">
    <div class="bso-html-preview-toolbar">
      <p class="bso-html-preview-note">{{ running ? playable ? '内置贪吃蛇预览' : '隔离交互预览' : previewNote }}</p>
      <div class="bso-html-preview-actions">
        <button v-if="playable || interactive" type="button" class="bs-chat-text-button" @click="togglePlay">{{ running ? '停止运行' : '运行预览' }}</button>
        <button type="button" class="bs-chat-text-button" :aria-pressed="showSource" @click="toggleSource">查看源码</button>
      </div>
    </div>
    <pre v-if="showSource" class="bso-html-preview-source">{{ html }}</pre>
    <PlayableHtmlPreview v-else-if="running && playable" :spec="playable" />
    <InteractiveHtmlPreview v-else-if="running && interactive" :html="html" :title="title" @stop="running = false" />
    <iframe v-else :srcdoc="markup" :title="title" class="bs-chat-docx-preview" sandbox="" referrerpolicy="no-referrer" />
  </div>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, ref, watch } from 'vue'
import { readPlayableHtml } from './playableHtml'
import { previewMarkup, previewScripts } from './htmlPreviewDocument'
import { canRunIsolatedHTML } from './htmlPreviewProtocol'

const props = defineProps<{ html: string; title: string; autoRun?: boolean }>()
const PlayableHtmlPreview = defineAsyncComponent(() => import('./PlayableHtmlPreview.vue'))
const InteractiveHtmlPreview = defineAsyncComponent(() => import('./InteractiveHtmlPreview.vue'))
const showSource = ref(false)
const running = ref(false)

const documentFragment = computed(() => {
  // The inert template owner is never loaded or rendered by the parent page.
  const template = document.createElement('template')
  template.innerHTML = props.html
  return template.content
})

const playable = computed(() => readPlayableHtml(documentFragment.value))
const scripts = computed(() => previewScripts(documentFragment.value))
const interactive = computed(() => !playable.value && scripts.value.scripts.length > 0 && canRunIsolatedHTML())
const markup = computed(() => previewMarkup(documentFragment.value))
// 仅在首次挂载或切换文件时按 autoRun 自动进入隔离交互预览，用户点击「停止运行」后不会反复拉起
watch([() => props.title, () => props.html], () => {
  showSource.value = false
  running.value = Boolean(props.autoRun && (interactive.value || playable.value))
}, { immediate: true })
const previewNote = computed(() => {
  if (interactive.value || playable.value) return '静态预览 · 选择运行预览开始交互'
  if (scripts.value.limitation) return scripts.value.limitation
  if (scripts.value.scripts.length) return '当前浏览器可查看静态预览，下载原件可运行脚本。'
  return '静态预览'
})

function togglePlay() {
  if (!playable.value && !interactive.value) return
  showSource.value = false
  running.value = !running.value
}

function toggleSource() {
  running.value = false
  showSource.value = !showSource.value
}
</script>

<style scoped>
.bso-html-preview {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-height: 0;
}
.bso-html-preview-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 4px 12px;
  padding: 8px 12px;
}
.bso-html-preview-note {
  font-size: 12px;
  color: var(--bc-text-3, #64748b);
}
.bso-html-preview-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
}
.bso-html-preview-source {
  flex: 1;
  min-height: 0;
  max-height: 65dvh;
  overflow: auto;
  padding: 12px;
  font-size: 12px;
  line-height: 1.6;
  tab-size: 4;
  color: var(--bc-ink, #1a1a1a);
  background: var(--bc-fill, #f8f9fa);
}
.bso-html-preview iframe {
  flex: 1;
  min-height: 220px;
  width: 100%;
  border: 0;
  background: #fff;
}
</style>
