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
      :style="{ aspectRatio: aspectRatioFor(item.size) }"
    >
      <!-- 初始流光呼吸骨架 -->
      <div class="wb-imagegen-shimmer" :class="{ 'is-hidden': Boolean(item.partialDataUrl) }" aria-hidden="true" />

      <!-- 透明背景棋盘格衬底 -->
      <div v-if="item.transparentBackground" class="wb-imagegen-checkerboard" aria-hidden="true" />

      <!-- 渐进显影图帧：从模糊逐步清晰 -->
      <img
        v-if="item.partialDataUrl"
        :src="item.partialDataUrl"
        :alt="item.prompt"
        class="wb-imagegen-partial"
        :style="partialFilterStyle(item)"
      />

      <!-- 底部轻毛玻璃状态胶囊 -->
      <div class="wb-imagegen-hud">
        <div class="wb-imagegen-pill">
          <span class="wb-imagegen-dot" :class="{ 'is-done': item.phase === 'done', 'is-error': item.phase === 'error' }" aria-hidden="true" />
          <span class="wb-imagegen-status">{{ statusLabel(item) }}</span>
          <span class="wb-imagegen-sep" aria-hidden="true">·</span>
          <span class="wb-imagegen-model">{{ item.model }}</span>
          <span class="wb-imagegen-sep" aria-hidden="true">·</span>
          <span class="wb-imagegen-timer">{{ formatSeconds(item) }}</span>
        </div>
        <p v-if="item.prompt" class="wb-imagegen-prompt" :title="item.prompt">
          {{ item.prompt }}
        </p>
      </div>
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
    return `上游波动，正在重试 (${item.retryAttempt}/${item.maxAttempts ?? 3})`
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
  max-width: 440px;
  margin: 10px 0 12px;
}

.wb-imagegen-canvas-grid.is-multi {
  grid-template-columns: repeat(2, minmax(0, 1fr));
  max-width: 680px;
}

.wb-imagegen-canvas {
  position: relative;
  width: 100%;
  max-height: 440px;
  overflow: hidden;
  border-radius: 16px;
  border: 1px solid var(--bc-border, #e5e8f0);
  background: #f5f7fc;
  box-shadow: 0 6px 20px rgba(18, 21, 55, 0.06);
}

.dark .wb-imagegen-canvas {
  border-color: rgba(255, 255, 255, 0.1);
  background: #171828;
}

.wb-imagegen-shimmer {
  position: absolute;
  inset: 0;
  background:
    radial-gradient(circle at 24% 28%, rgba(65, 118, 230, 0.18), transparent 54%),
    radial-gradient(circle at 76% 72%, rgba(124, 58, 237, 0.16), transparent 56%),
    linear-gradient(120deg, rgba(65, 118, 230, 0.04) 25%, rgba(65, 118, 230, 0.14) 50%, rgba(124, 58, 237, 0.04) 75%);
  background-size: 100% 100%, 100% 100%, 200% 100%;
  animation: wb-imagegen-flow 2.4s ease-in-out infinite;
  transition: opacity 420ms ease;
}

.wb-imagegen-shimmer.is-hidden {
  opacity: 0;
}

.wb-imagegen-checkerboard {
  position: absolute;
  inset: 0;
  background-image:
    linear-gradient(45deg, rgba(15, 23, 42, 0.05) 25%, transparent 25%),
    linear-gradient(-45deg, rgba(15, 23, 42, 0.05) 25%, transparent 25%),
    linear-gradient(45deg, transparent 75%, rgba(15, 23, 42, 0.05) 75%),
    linear-gradient(-45deg, transparent 75%, rgba(15, 23, 42, 0.05) 75%);
  background-size: 16px 16px;
  background-position: 0 0, 0 8px, 8px -8px, -8px 0;
}

.wb-imagegen-partial {
  position: relative;
  z-index: 1;
  width: 100%;
  height: 100%;
  object-fit: contain;
  transition: filter 520ms cubic-bezier(0.22, 1, 0.36, 1), transform 520ms cubic-bezier(0.22, 1, 0.36, 1), opacity 320ms ease;
}

.wb-imagegen-hud {
  position: absolute;
  inset-inline: 12px;
  bottom: 12px;
  z-index: 2;
  display: flex;
  flex-direction: column;
  gap: 6px;
  pointer-events: none;
}

.wb-imagegen-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  width: fit-content;
  max-width: 100%;
  padding: 5px 11px;
  border-radius: 999px;
  background: rgba(18, 21, 55, 0.72);
  color: #f8fafc;
  font-size: 12px;
  font-weight: 500;
  backdrop-filter: blur(10px);
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.16);
}

.wb-imagegen-dot {
  width: 7px;
  height: 7px;
  flex: none;
  border-radius: 999px;
  background: #60a5fa;
  animation: wb-imagegen-pulse 1.4s ease-in-out infinite;
}

.wb-imagegen-dot.is-done {
  background: #34d399;
  animation: none;
}

.wb-imagegen-dot.is-error {
  background: #f87171;
  animation: none;
}

.wb-imagegen-model {
  opacity: 0.85;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.wb-imagegen-timer {
  font-variant-numeric: tabular-nums;
  opacity: 0.9;
}

.wb-imagegen-sep {
  opacity: 0.45;
}

.wb-imagegen-prompt {
  margin: 0;
  padding: 4px 10px;
  width: fit-content;
  max-width: 100%;
  border-radius: 8px;
  background: rgba(255, 255, 255, 0.82);
  color: #1e293b;
  font-size: 11.5px;
  line-height: 1.4;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  backdrop-filter: blur(8px);
}

.dark .wb-imagegen-prompt {
  background: rgba(15, 23, 42, 0.78);
  color: #e2e8f0;
}

@keyframes wb-imagegen-flow {
  0% { background-position: 0 0, 0 0, 200% 0; }
  100% { background-position: 0 0, 0 0, -200% 0; }
}

@keyframes wb-imagegen-pulse {
  0%, 100% { opacity: 1; transform: scale(1); }
  50% { opacity: 0.45; transform: scale(0.8); }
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
