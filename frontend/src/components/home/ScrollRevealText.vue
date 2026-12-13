<template>
  <span ref="rootRef" class="oxa-scroll-reveal">
    <template v-for="(tok, idx) in tokens" :key="idx">
      <span v-if="tok.isSpace">{{ tok.text }}</span>
      <span
        v-else
        :ref="setCharRef"
        class="oxa-reveal-tok"
      >{{ tok.text }}</span>
    </template>
  </span>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch, type ComponentPublicInstance } from 'vue'

const props = withDefaults(defineProps<{
  text: string
  /** 最低未点亮透明度，保持清晰可读的同时保留渐亮层次 */
  baseOpacity?: number
}>(), {
  baseOpacity: 0.28,
})

interface RevealToken {
  text: string
  isSpace: boolean
}

const tokens = computed<RevealToken[]>(() => {
  const input = props.text || ''
  // 按中文单字、英文词组与空白符拆分，保证中英文都能呈现细腻的逐字/逐词点亮节奏
  const matched = input.match(/([\u4e00-\u9fff]|[^\u4e00-\u9fff\s]+|\s+)/g)
  if (!matched) return []
  return matched.map((text) => ({
    text,
    isSpace: /^\s+$/.test(text),
  }))
})

const rootRef = ref<HTMLElement | null>(null)
const charEls: HTMLElement[] = []

function setCharRef(el: Element | ComponentPublicInstance | null) {
  if (el instanceof HTMLElement && !charEls.includes(el)) {
    charEls.push(el)
  }
}

watch(tokens, () => {
  charEls.length = 0
}, { flush: 'pre' })

let observer: IntersectionObserver | null = null
let activeListening = false
let rafId: number | null = null

function prefersReducedMotion(): boolean {
  if (typeof window === 'undefined' || !window.matchMedia) return false
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

function updateOpacities() {
  rafId = null
  const el = rootRef.value
  const total = charEls.length
  if (!el || total === 0) return

  if (prefersReducedMotion()) {
    for (let i = 0; i < total; i += 1) {
      charEls[i].style.opacity = '1'
    }
    return
  }

  const rect = el.getBoundingClientRect()
  const vh = window.innerHeight || 900
  // 当段落顶部从视口 86% 处滚升到 34% 处时，文本逐字从 0% 点亮到 100%
  const startY = vh * 0.86
  const endY = vh * 0.34
  const span = Math.max(120, startY - endY)
  const rawProgress = (startY - rect.top) / span
  const progress = Math.min(1, Math.max(0, rawProgress))

  const base = props.baseOpacity
  const range = 1 - base
  // 轻微的渐进过渡窗口，避免相邻两字生硬阶跃
  const windowRatio = Math.min(0.18, 3 / Math.max(1, total))

  for (let i = 0; i < total; i += 1) {
    const threshold = (i / total) * (1 - windowRatio)
    const local = Math.min(1, Math.max(0, (progress - threshold) / Math.max(0.01, windowRatio)))
    const opacity = base + range * local
    charEls[i].style.opacity = opacity.toFixed(3)
  }
}

function scheduleUpdate() {
  if (rafId !== null) return
  rafId = window.requestAnimationFrame(updateOpacities)
}

function attachScrollListeners() {
  if (activeListening || typeof window === 'undefined') return
  activeListening = true
  window.addEventListener('scroll', scheduleUpdate, { passive: true })
  window.addEventListener('resize', scheduleUpdate, { passive: true })
  scheduleUpdate()
}

function detachScrollListeners() {
  if (!activeListening || typeof window === 'undefined') return
  activeListening = false
  window.removeEventListener('scroll', scheduleUpdate)
  window.removeEventListener('resize', scheduleUpdate)
  if (rafId !== null) {
    window.cancelAnimationFrame(rafId)
    rafId = null
  }
}

onMounted(() => {
  if (typeof window === 'undefined' || typeof IntersectionObserver === 'undefined' || prefersReducedMotion()) {
    return
  }

  updateOpacities()

  observer = new IntersectionObserver(
    (entries) => {
      const entry = entries[0]
      if (!entry) return
      if (entry.isIntersecting) {
        attachScrollListeners()
      } else {
        updateOpacities()
        detachScrollListeners()
      }
    },
    { rootMargin: '120px 0px 120px 0px' },
  )

  if (rootRef.value) {
    observer.observe(rootRef.value)
  }
})

onBeforeUnmount(() => {
  detachScrollListeners()
  if (observer) {
    observer.disconnect()
    observer = null
  }
})
</script>

<style scoped>
.oxa-reveal-tok {
  transition: opacity 90ms linear;
  will-change: opacity;
}

@media (prefers-reduced-motion: reduce) {
  .oxa-reveal-tok {
    opacity: 1 !important;
    transition: none;
  }
}
</style>
