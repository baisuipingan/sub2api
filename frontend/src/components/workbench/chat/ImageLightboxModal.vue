<template>
  <Teleport to="body">
    <div
      v-if="show && file"
      class="wb-lightbox-backdrop"
      role="dialog"
      aria-modal="true"
      :aria-label="file.name"
      @click.self="$emit('close')"
    >
      <!-- 顶部工具栏 -->
      <header class="wb-lightbox-topbar">
        <div class="wb-lightbox-title-wrap">
          <strong class="wb-lightbox-title">{{ file.name }}</strong>
          <span v-if="metaText" class="wb-lightbox-meta">{{ metaText }}</span>
        </div>

        <div class="wb-lightbox-actions">
          <!-- 背景底纹切换：棋盘格 / 深色 / 浅色（便于核验透明通道） -->
          <div class="wb-lightbox-seg" role="group" aria-label="画布底色">
            <button type="button" :aria-pressed="backdrop === 'checker'" @click="backdrop = 'checker'">棋盘</button>
            <button type="button" :aria-pressed="backdrop === 'dark'" @click="backdrop = 'dark'">深底</button>
            <button type="button" :aria-pressed="backdrop === 'light'" @click="backdrop = 'light'">白底</button>
          </div>

          <!-- 改图对比原图按钮 -->
          <button
            v-if="compareUrl"
            type="button"
            class="wb-lightbox-btn"
            @pointerdown="comparing = true"
            @pointerup="comparing = false"
            @pointerleave="comparing = false"
            @keydown.space.prevent="comparing = true"
            @keyup.space="comparing = false"
          >
            {{ comparing ? '松开恢复新图' : '按住对比原图' }}
          </button>

          <button type="button" class="wb-lightbox-btn" @click="toggleZoom">
            {{ zoom === 1 ? '原始 1:1' : `${Math.round(zoom * 100)}% · 适应` }}
          </button>

          <button
            v-if="canRefine"
            type="button"
            class="wb-lightbox-btn is-primary"
            @click="handleRefine"
          >
            <Icon name="sparkles" size="xs" />
            <span>基于此图继续微调</span>
          </button>

          <button type="button" class="wb-lightbox-btn" @click="$emit('download', file)">
            <Icon name="download" size="xs" />
            <span>下载</span>
          </button>

          <button
            type="button"
            class="wb-lightbox-close"
            aria-label="关闭灯箱"
            @click="$emit('close')"
          >
            <Icon name="x" size="sm" />
          </button>
        </div>
      </header>

      <!-- 主画布（支持滚轮缩放） -->
      <div class="wb-lightbox-stage" @wheel.prevent="onWheel" @click.self="$emit('close')">
        <div class="wb-lightbox-frame" :class="`is-${backdrop}`">
          <img
            v-if="displayedUrl"
            :src="displayedUrl"
            :alt="file.name"
            class="wb-lightbox-img"
            :style="{ transform: `scale(${zoom})` }"
            @dblclick="toggleZoom"
          />
        </div>
      </div>

      <!-- 底部信息栏（若有模型/Prompt元数据可展开） -->
      <footer v-if="meta?.prompt || meta?.model" class="wb-lightbox-footer">
        <details class="wb-lightbox-details">
          <summary>
            <span>{{ meta.model || 'AI 图像生成' }}</span>
            <span v-if="meta.prompt" class="wb-lightbox-prompt-preview">· {{ meta.prompt }}</span>
          </summary>
          <p v-if="meta.prompt" class="wb-lightbox-prompt-full">{{ meta.prompt }}</p>
        </details>
      </footer>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { formatBytes } from '@/utils/format'
import type { ChatArtifact } from '@/types/workbenchChat'

export interface ImageLightboxMeta {
  model?: string
  prompt?: string
  size?: string
  elapsedMs?: number
}

const props = defineProps<{
  show: boolean
  file?: ChatArtifact
  imageUrl?: string
  compareUrl?: string
  meta?: ImageLightboxMeta
  canRefine?: boolean
}>()

const emit = defineEmits<{
  close: []
  download: [file: ChatArtifact]
  refine: [file: ChatArtifact]
}>()

const zoom = ref(1)
const backdrop = ref<'checker' | 'dark' | 'light'>('checker')
const comparing = ref(false)

const displayedUrl = computed(() => (comparing.value && props.compareUrl) ? props.compareUrl : props.imageUrl)

const metaText = computed(() => {
  const parts: string[] = []
  if (props.meta?.size) parts.push(props.meta.size)
  if (props.file?.bytes) parts.push(formatBytes(props.file.bytes, 1))
  if (props.meta?.elapsedMs) parts.push(`${(props.meta.elapsedMs / 1000).toFixed(1)}s`)
  return parts.join(' · ')
})

function toggleZoom() {
  zoom.value = zoom.value === 1 ? 1.5 : 1
}

function onWheel(event: WheelEvent) {
  const delta = event.deltaY < 0 ? 0.15 : -0.15
  zoom.value = Math.min(4, Math.max(0.4, Number((zoom.value + delta).toFixed(2))))
}

function handleRefine() {
  if (!props.file) return
  emit('refine', props.file)
  emit('close')
}

function onKeyDown(event: KeyboardEvent) {
  if (event.key === 'Escape' && props.show) {
    emit('close')
  }
}

watch(() => props.show, open => {
  zoom.value = 1
  comparing.value = false
  if (open) {
    window.addEventListener('keydown', onKeyDown)
  } else {
    window.removeEventListener('keydown', onKeyDown)
  }
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeyDown)
})
</script>

<style scoped>
.wb-lightbox-backdrop {
  position: fixed;
  inset: 0;
  z-index: 90;
  display: flex;
  flex-direction: column;
  background: rgba(10, 12, 24, 0.88);
  backdrop-filter: blur(14px);
  color: #f8fafc;
}

.wb-lightbox-topbar {
  display: flex;
  flex: none;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 20px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
}

.wb-lightbox-title-wrap {
  display: flex;
  align-items: baseline;
  gap: 10px;
  min-width: 0;
}

.wb-lightbox-title {
  font-size: 14px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.wb-lightbox-meta {
  font-size: 12px;
  color: rgba(226, 232, 240, 0.72);
  font-variant-numeric: tabular-nums;
}

.wb-lightbox-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.wb-lightbox-seg {
  display: inline-flex;
  padding: 2px;
  border-radius: 9px;
  background: rgba(255, 255, 255, 0.08);
}

.wb-lightbox-seg > button {
  padding: 4px 10px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: rgba(226, 232, 240, 0.75);
  font-size: 12px;
  cursor: pointer;
}

.wb-lightbox-seg > button[aria-pressed='true'] {
  background: rgba(255, 255, 255, 0.18);
  color: #fff;
  font-weight: 600;
}

.wb-lightbox-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 12px;
  border: 1px solid rgba(255, 255, 255, 0.14);
  border-radius: 9px;
  background: rgba(255, 255, 255, 0.08);
  color: #f8fafc;
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 140ms ease;
}

.wb-lightbox-btn:hover {
  background: rgba(255, 255, 255, 0.16);
}

.wb-lightbox-btn.is-primary {
  border-color: rgba(96, 165, 250, 0.45);
  background: #4176e6;
}

.wb-lightbox-btn.is-primary:hover {
  background: #3567d4;
}

.wb-lightbox-close {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border: 0;
  border-radius: 9px;
  background: rgba(255, 255, 255, 0.1);
  color: #f8fafc;
  cursor: pointer;
}

.wb-lightbox-close:hover {
  background: rgba(255, 255, 255, 0.2);
}

.wb-lightbox-stage {
  flex: 1;
  min-height: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: auto;
  padding: 24px;
}

.wb-lightbox-frame {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  max-width: 100%;
  max-height: 100%;
  border-radius: 14px;
  overflow: hidden;
  box-shadow: 0 20px 60px rgba(0, 0, 0, 0.5);
}

.wb-lightbox-frame.is-checker {
  background-color: #ffffff;
  background-image:
    linear-gradient(45deg, #e5e7eb 25%, transparent 25%),
    linear-gradient(-45deg, #e5e7eb 25%, transparent 25%),
    linear-gradient(45deg, transparent 75%, #e5e7eb 75%),
    linear-gradient(-45deg, transparent 75%, #e5e7eb 75%);
  background-size: 20px 20px;
  background-position: 0 0, 0 10px, 10px -10px, -10px 0;
}

.wb-lightbox-frame.is-dark {
  background: #0f172a;
}

.wb-lightbox-frame.is-light {
  background: #ffffff;
}

.wb-lightbox-img {
  display: block;
  max-width: min(90vw, 1280px);
  max-height: calc(100vh - 160px);
  object-fit: contain;
  transition: transform 120ms ease-out;
}

.wb-lightbox-footer {
  flex: none;
  padding: 10px 20px 14px;
  border-top: 1px solid rgba(255, 255, 255, 0.08);
  background: rgba(15, 17, 32, 0.72);
}

.wb-lightbox-details summary {
  display: flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
  font-size: 12.5px;
  color: rgba(226, 232, 240, 0.88);
}

.wb-lightbox-prompt-preview {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  opacity: 0.72;
}

.wb-lightbox-prompt-full {
  margin: 8px 0 0;
  font-size: 12.5px;
  line-height: 1.55;
  color: rgba(241, 245, 249, 0.9);
  white-space: pre-wrap;
}
</style>
