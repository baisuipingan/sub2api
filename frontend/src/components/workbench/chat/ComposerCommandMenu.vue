<template>
  <Teleport to="body">
    <div :id="id" ref="menu" class="bs-chat bs-composer-menu bs-composer-slash-menu"
      :style="position" role="listbox" aria-label="输入命令">
      <button v-for="(command, index) in commands" :id="`${id}-${index}`" :key="command.id" type="button"
        class="bs-composer-command-row" role="option" :aria-selected="index === activeIndex" tabindex="-1"
        @mousedown.prevent @pointermove="emit('highlight', index)" @click="emit('select', command)">
        <Icon :name="command.icon ?? 'terminal'" size="sm" aria-hidden="true" />
        <span class="bs-composer-command-name">{{ command.label }}</span>
        <span v-if="command.description" class="bs-composer-command-description" :title="command.description">{{ command.description }}</span>
      </button>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch, type CSSProperties } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import type { ComposerCommand } from './composerCommands'

const props = defineProps<{ id: string; anchor: HTMLElement; commands: ComposerCommand[]; activeIndex: number; placement?: 'above' | 'below' }>()
const emit = defineEmits<{ highlight: [index: number]; select: [command: ComposerCommand] }>()
const menu = ref<HTMLElement | null>(null)
const position = ref<CSSProperties>({ visibility: 'hidden' })
let observer: ResizeObserver | undefined

function measure() {
  const rect = props.anchor.getBoundingClientRect()
  const viewport = window.visualViewport
  const viewportTop = viewport?.offsetTop ?? 0
  const viewportBottom = viewportTop + (viewport?.height ?? window.innerHeight)
  const gutter = 12
  const gap = 6
  const availableAbove = rect.top - viewportTop - gutter - gap
  const availableBelow = viewportBottom - rect.bottom - gutter - gap
  const minNeeded = Math.min(180, props.commands.length * 34 + 10)
  // 落地页居中胶囊优先向下展开，避免压住上方主标题；会话底部保持向上展开
  const above = props.placement === 'below'
    ? availableBelow < minNeeded && availableAbove > availableBelow
    : availableAbove >= minNeeded || availableAbove >= availableBelow
  const width = Math.min(rect.width, window.innerWidth - 2 * gutter)
  position.value = {
    left: `${Math.max(gutter, Math.min(rect.left, window.innerWidth - width - gutter))}px`,
    width: `${width}px`,
    maxHeight: `${Math.max(0, Math.min(360, above ? availableAbove : availableBelow))}px`,
    ...(above ? { bottom: `${window.innerHeight - rect.top + gap}px` } : { top: `${rect.bottom + gap}px` }),
  }
}

onMounted(() => {
  measure()
  if (typeof ResizeObserver !== 'undefined') {
    observer = new ResizeObserver(measure)
    observer.observe(props.anchor)
  }
  window.addEventListener('resize', measure)
  window.addEventListener('scroll', measure, true)
  window.visualViewport?.addEventListener('resize', measure)
  window.visualViewport?.addEventListener('scroll', measure)
})
onBeforeUnmount(() => {
  observer?.disconnect()
  window.removeEventListener('resize', measure)
  window.removeEventListener('scroll', measure, true)
  window.visualViewport?.removeEventListener('resize', measure)
  window.visualViewport?.removeEventListener('scroll', measure)
})
watch(() => props.commands.length, measure)
watch(() => props.activeIndex, () => {
  const selected = menu.value?.querySelector('[aria-selected="true"]')
  selected?.scrollIntoView?.({ block: 'nearest' })
}, { flush: 'post' })
</script>

<style scoped>
.bs-chat.bs-composer-menu.bs-composer-slash-menu { overflow-y: auto; overscroll-behavior: contain; scrollbar-width: thin; }
.bs-composer-command-row[aria-selected='true'] { background: var(--bc-fill-2); }
.bs-composer-command-name { max-width: 65%; }
</style>
