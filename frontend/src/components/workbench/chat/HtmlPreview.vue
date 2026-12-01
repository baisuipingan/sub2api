<template>
  <div class="bso-html-preview">
    <div class="bso-html-preview-toolbar">
      <p class="bso-html-preview-note">{{ running ? '内置交互预览' : '静态预览 · 下载原文件可运行页面脚本' }}</p>
      <div class="bso-html-preview-actions">
        <button v-if="playable" type="button" class="bs-chat-text-button" @click="togglePlay">{{ running ? '停止运行' : '运行预览' }}</button>
        <button type="button" class="bs-chat-text-button" :aria-pressed="showSource" @click="toggleSource">查看源码</button>
      </div>
    </div>
    <pre v-if="showSource" class="bso-html-preview-source">{{ html }}</pre>
    <PlayableHtmlPreview v-else-if="running && playable" :spec="playable" />
    <iframe v-else :srcdoc="markup" :title="title" class="bs-chat-docx-preview" sandbox="" referrerpolicy="no-referrer" />
  </div>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, ref, watch } from 'vue'
import DOMPurify from 'dompurify'
import { readPlayableHtml } from './playableHtml'

const props = defineProps<{ html: string; title: string }>()
const PlayableHtmlPreview = defineAsyncComponent(() => import('./PlayableHtmlPreview.vue'))
const policy = "default-src 'none'; img-src data:; media-src data:; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'"
const showSource = ref(false)
const running = ref(false)
watch([() => props.title, () => props.html], () => { showSource.value = false; running.value = false })

const documentFragment = computed(() => {
  // The inert template owner is never loaded or rendered by the parent page.
  const template = document.createElement('template')
  template.innerHTML = props.html
  return template.content
})

const playable = computed(() => readPlayableHtml(documentFragment.value))
const markup = computed(() => {
  const fragment = documentFragment.value
  const html = fragment.ownerDocument.createElement('html')
  const head = fragment.ownerDocument.createElement('head')
  const body = fragment.ownerDocument.createElement('body')
  html.append(head, body)
  body.append(fragment.cloneNode(true))
  const sanitized = DOMPurify.sanitize(html, {
    WHOLE_DOCUMENT: true,
    IN_PLACE: true,
    USE_PROFILES: { html: true },
    FORBID_TAGS: ['base', 'embed', 'form', 'frame', 'frameset', 'iframe', 'link', 'meta', 'object', 'script', 'template'],
    FORBID_ATTR: ['action', 'download', 'formaction', 'href', 'ping', 'srcset', 'target'],
  })
  if (!(sanitized instanceof HTMLElement)) return ''

  const csp = sanitized.ownerDocument.createElement('meta')
  csp.httpEquiv = 'Content-Security-Policy'
  csp.content = policy
  head.prepend(csp)
  return '<!doctype html>' + sanitized.outerHTML
})

function togglePlay() {
  if (!playable.value) return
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
