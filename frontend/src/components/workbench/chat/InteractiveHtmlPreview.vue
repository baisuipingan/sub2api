<template>
  <div class="html-interactive" @keydown.esc.stop="leave()">
    <p v-if="failure" role="alert" class="html-interactive-message is-error">{{ failure }}</p>
    <p v-else-if="!ready" role="status" class="html-interactive-message">正在启动隔离预览沙箱…</p>
    <iframe
      ref="frame"
      :src="workbenchSandboxURL"
      :title="title"
      sandbox="allow-scripts"
      referrerpolicy="no-referrer"
      @load="onFrameLoad"
    />
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { workbenchSandboxURL } from './htmlPreviewProtocol'

const props = defineProps<{ html: string; title: string }>()
const emit = defineEmits<{ stop: []; ready: []; failure: [message: string] }>()

const frame = ref<HTMLIFrameElement>()
const ready = ref(false)
const failure = ref('')

let port: MessagePort | undefined
let sentInit = false
let fallbackTimer: ReturnType<typeof setTimeout> | undefined
let bootTimeout: ReturnType<typeof setTimeout> | undefined

function cleanup() {
  if (fallbackTimer !== undefined) { clearTimeout(fallbackTimer); fallbackTimer = undefined }
  if (bootTimeout !== undefined) { clearTimeout(bootTimeout); bootTimeout = undefined }
  window.removeEventListener('message', onWindowMessage)
  if (port) {
    port.onmessage = null
    port.close()
    port = undefined
  }
}

function leave() {
  emit('stop')
}

function sendInit() {
  if (sentInit || !frame.value?.contentWindow) return
  sentInit = true
  if (fallbackTimer !== undefined) { clearTimeout(fallbackTimer); fallbackTimer = undefined }

  const channel = new MessageChannel()
  port = channel.port1
  port.onmessage = ({ data }: MessageEvent) => {
    if (!data || typeof data !== 'object') return
    if (data.type === 'ready') {
      if (bootTimeout !== undefined) { clearTimeout(bootTimeout); bootTimeout = undefined }
      ready.value = true
      if (Array.isArray(data.runtimeErrors) && data.runtimeErrors.length > 0) {
        failure.value = `脚本提示：${data.runtimeErrors[0]}`
      }
      emit('ready')
    } else if (data.type === 'runtime-error') {
      if (!failure.value) failure.value = `脚本提示：${String(data.message || '执行异常')}`
    } else if (data.type === 'error') {
      if (bootTimeout !== undefined) { clearTimeout(bootTimeout); bootTimeout = undefined }
      const message = String(data.message || '交互预览启动失败。')
      failure.value = message
      emit('failure', message)
    } else if (data.type === 'escape') {
      leave()
    }
  }
  port.start()

  try {
    frame.value.contentWindow.postMessage(
      { type: 'hahacode-sandbox-init', mode: 'preview', html: props.html },
      '*',
      [channel.port2],
    )
  } catch {
    failure.value = '无法与隔离预览沙箱建立通信。'
    emit('failure', failure.value)
  }
}

function onWindowMessage(event: MessageEvent) {
  if (!frame.value?.contentWindow || event.source !== frame.value.contentWindow) return
  if (event.data?.type === 'hahacode-sandbox-boot') {
    sendInit()
  }
}

function onFrameLoad() {
  if (sentInit) return
  // 兜底触发：防止极少数浏览器在 load 前错过 boot 通知
  fallbackTimer = setTimeout(() => sendInit(), 40)
}

onMounted(() => {
  window.addEventListener('message', onWindowMessage)
  bootTimeout = setTimeout(() => {
    if (!ready.value && !failure.value) {
      failure.value = '交互预览启动超时，请点击“停止运行”后重试或下载原件。'
      emit('failure', failure.value)
    }
  }, 12_000)
})

onBeforeUnmount(cleanup)
</script>

<style scoped>
.html-interactive {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-height: 0;
}
.html-interactive-message {
  margin: 0;
  padding: 6px 12px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--bc-muted, #64748b);
  background: var(--bc-fill, #f8f9fa);
  border-bottom: 1px solid var(--bc-border, #e5e7eb);
}
.html-interactive-message.is-error {
  color: #b91c1c;
  background: #fef2f2;
}
.dark .html-interactive-message.is-error {
  color: #fca5a5;
  background: rgba(185, 28, 28, 0.16);
}
.html-interactive iframe {
  flex: 1;
  width: 100%;
  min-height: 280px;
  border: 0;
  background: #fff;
}
</style>
