<template>
  <section
    v-if="visibleItems.length"
    class="wb-imagegen-canvas-grid"
    :class="{ 'is-multi': visibleItems.length > 1 }"
    aria-label="正在生成的图像"
  >
    <article
      v-for="item in visibleItems"
      :key="item.callId"
      class="wb-imagegen-canvas"
    >
      <!-- 克制的中性建筑感画布舞台 -->
      <div
        class="wb-imagegen-stage"
        :style="{ aspectRatio: aspectRatioFor(item.size) }"
      >
        <!-- 单向中性微光泽扫描骨架（无高饱和渐变） -->
        <div
          class="wb-imagegen-shimmer"
          :class="{ 'is-hidden': Boolean(item.partialDataUrl) }"
          aria-hidden="true"
        >
          <svg
            class="wb-imagegen-placeholder-icon"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.4"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <rect x="3.5" y="4.5" width="17" height="15" rx="2.5" />
            <circle cx="9" cy="10" r="1.4" />
            <path d="M5.5 17.5l4.4-4.6a1.1 1.1 0 0 1 1.56-.02l2.4 2.26 1.94-1.8a1.1 1.1 0 0 1 1.52.04l2.98 3.12" />
          </svg>
        </div>

        <!-- 透明背景棋盘格衬底 -->
        <div
          v-if="item.transparentBackground"
          class="wb-imagegen-checkerboard"
          aria-hidden="true"
        />

        <!-- 渐进显影图帧：仅在显式开启流式显影且有分片数据时出现 -->
        <img
          v-if="item.partialDataUrl"
          :src="item.partialDataUrl"
          :alt="item.prompt"
          class="wb-imagegen-partial"
          :style="partialFilterStyle(item)"
        />
      </div>

      <!-- 极简 OxaPay 一体式底栏：仅展示状态、模型与耗时，避免提示词复读 -->
      <footer class="wb-imagegen-footer">
        <div class="wb-imagegen-status-group">
          <span
            class="wb-imagegen-dot"
            :class="{ 'is-done': item.phase === 'done', 'is-error': item.phase === 'error' }"
            aria-hidden="true"
          />
          <span class="wb-imagegen-status">{{ statusLabel(item) }}</span>
        </div>
        <div class="wb-imagegen-meta">
          <span class="wb-imagegen-model" :title="item.model">{{ item.model }}</span>
          <span class="wb-imagegen-sep" aria-hidden="true">·</span>
          <span class="wb-imagegen-timer">{{ formatSeconds(item) }}</span>
        </div>
      </footer>
    </article>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import type { NativeImageProgressEvent } from '@/workbench-native/protocol'

const props = defineProps<{
  generations: Record<string, NativeImageProgressEvent>
}>()

const now = ref(Date.now())
let timer: number | undefined

onMounted(() => {
  timer = window.setInterval(() => {
    now.value = Date.now()
  }, 500)
})

onBeforeUnmount(() => {
  if (timer !== undefined) window.clearInterval(timer)
})

const visibleItems = computed(() =>
  Object.values(props.generations)
    .filter(item => item.phase === 'starting' || item.phase === 'partial')
    .sort((a, b) => a.startedAt - b.startedAt),
)

function aspectRatioFor(size?: string): string {
  switch ((size || '').toLowerCase()) {
    case 'landscape':
    case '1536x1024':
    case '3:2':
      return '3 / 2'
    case '2048x1152':
    case '16:9':
      return '16 / 9'
    case 'portrait':
    case '1024x1536':
    case '2:3':
      return '2 / 3'
    case '1152x2048':
    case '9:16':
      return '9 / 16'
    default:
      return '1 / 1'
  }
}

function partialFilterStyle(item: NativeImageProgressEvent): Record<string, string> {
  if (item.phase === 'done') {
    return { filter: 'blur(0px)', transform: 'scale(1)', opacity: '1' }
  }
  const idx = item.partialIndex ?? 0
  if (idx <= 0) {
    return { filter: 'blur(14px)', transform: 'scale(1.04)', opacity: '0.9' }
  }
  return { filter: 'blur(5px)', transform: 'scale(1.01)', opacity: '0.96' }
}

function statusLabel(item: NativeImageProgressEvent): string {
  if (item.phase === 'partial') {
    return item.mode === 'edit' ? '正在精修图像' : '正在显影图像'
  }
  if (item.retryAttempt && item.retryAttempt > 1) {
    return `重试中 (${item.retryAttempt}/${item.maxAttempts ?? 3})`
  }
  return item.mode === 'edit' ? '正在编辑图像' : '正在绘制图像'
}

function formatSeconds(item: NativeImageProgressEvent): string {
  const secs = Math.max(0, Math.floor((now.value - item.startedAt) / 1000))
  return `${secs}s`
}
</script>

<style scoped>
.wb-imagegen-canvas-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 12px;
  max-width: 400px;
  margin: 10px 0 12px;
}

.wb-imagegen-canvas-grid.is-multi {
  grid-template-columns: repeat(2, minmax(0, 1fr));
  max-width: 660px;
}

.wb-imagegen-canvas {
  display: flex;
  flex-direction: column;
  width: 100%;
  overflow: hidden;
  border-radius: 14px;
  border: 1px solid var(--bc-border, #e5e8f0);
  background: var(--bc-page, #ffffff);
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.04);
}

.dark .wb-imagegen-canvas {
  border-color: rgba(255, 255, 255, 0.08);
  background: #141621;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.28);
}

.wb-imagegen-stage {
  position: relative;
  width: 100%;
  max-height: 360px;
  overflow: hidden;
  background: var(--bc-fill, #f8f9fc);
}

.dark .wb-imagegen-stage {
  background: #10121b;
}

.wb-imagegen-shimmer {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  background: linear-gradient(
    110deg,
    transparent 30%,
    rgba(148, 163, 184, 0.08) 48%,
    rgba(148, 163, 184, 0.14) 50%,
    rgba(148, 163, 184, 0.08) 52%,
    transparent 70%
  );
  background-size: 220% 100%;
  animation: wb-imagegen-sweep 2.1s cubic-bezier(0.4, 0, 0.2, 1) infinite;
  transition: opacity 320ms ease;
}

.dark .wb-imagegen-shimmer {
  background: linear-gradient(
    110deg,
    transparent 30%,
    rgba(255, 255, 255, 0.03) 48%,
    rgba(255, 255, 255, 0.06) 50%,
    rgba(255, 255, 255, 0.03) 52%,
    transparent 70%
  );
  background-size: 220% 100%;
}

.wb-imagegen-shimmer.is-hidden {
  opacity: 0;
  pointer-events: none;
}

.wb-imagegen-placeholder-icon {
  width: 28px;
  height: 28px;
  color: var(--bc-muted, #94a3b8);
  opacity: 0.42;
}

.wb-imagegen-checkerboard {
  position: absolute;
  inset: 0;
  background-image:
    linear-gradient(45deg, rgba(15, 23, 42, 0.035) 25%, transparent 25%),
    linear-gradient(-45deg, rgba(15, 23, 42, 0.035) 25%, transparent 25%),
    linear-gradient(45deg, transparent 75%, rgba(15, 23, 42, 0.035) 75%),
    linear-gradient(-45deg, transparent 75%, rgba(15, 23, 42, 0.035) 75%);
  background-size: 16px 16px;
  background-position: 0 0, 0 8px, 8px -8px, -8px 0;
}

.dark .wb-imagegen-checkerboard {
  background-image:
    linear-gradient(45deg, rgba(255, 255, 255, 0.04) 25%, transparent 25%),
    linear-gradient(-45deg, rgba(255, 255, 255, 0.04) 25%, transparent 25%),
    linear-gradient(45deg, transparent 75%, rgba(255, 255, 255, 0.04) 75%),
    linear-gradient(-45deg, transparent 75%, rgba(255, 255, 255, 0.04) 75%);
}

.wb-imagegen-partial {
  position: relative;
  z-index: 1;
  width: 100%;
  height: 100%;
  object-fit: contain;
  transition: filter 520ms cubic-bezier(0.22, 1, 0.36, 1), transform 520ms cubic-bezier(0.22, 1, 0.36, 1), opacity 320ms ease;
}

.wb-imagegen-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 9px 12px;
  border-top: 1px solid var(--bc-border, #e5e8f0);
  background: var(--bc-page, #ffffff);
  font-size: 12px;
  line-height: 1.3;
}

.dark .wb-imagegen-footer {
  border-top-color: rgba(255, 255, 255, 0.07);
  background: #141621;
}

.wb-imagegen-status-group {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  color: var(--bc-ink, #121537);
  font-weight: 500;
}

.dark .wb-imagegen-status-group {
  color: #e2e8f0;
}

.wb-imagegen-dot {
  width: 6px;
  height: 6px;
  flex: none;
  border-radius: 999px;
  background: var(--bc-blue, #3478f6);
  animation: wb-imagegen-pulse 1.6s ease-in-out infinite;
}

.wb-imagegen-dot.is-done {
  background: #10b981;
  animation: none;
}

.wb-imagegen-dot.is-error {
  background: #ef4444;
  animation: none;
}

.wb-imagegen-status {
  white-space: nowrap;
}

.wb-imagegen-meta {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  color: var(--bc-muted, #64748b);
  font-size: 11.5px;
}

.dark .wb-imagegen-meta {
  color: #94a3b8;
}

.wb-imagegen-model {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.wb-imagegen-timer {
  flex: none;
  font-variant-numeric: tabular-nums;
}

.wb-imagegen-sep {
  flex: none;
  opacity: 0.55;
}

@keyframes wb-imagegen-sweep {
  0% { background-position: 200% 0; }
  100% { background-position: -120% 0; }
}

@keyframes wb-imagegen-pulse {
  0%, 100% { opacity: 1; transform: scale(1); }
  50% { opacity: 0.4; transform: scale(0.82); }
}

@media (prefers-reduced-motion: reduce) {
  .wb-imagegen-shimmer,
  .wb-imagegen-dot {
    animation: none;
  }
  .wb-imagegen-partial {
    transition: none;
  }
}

@media (max-width: 640px) {
  .wb-imagegen-canvas-grid.is-multi {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
