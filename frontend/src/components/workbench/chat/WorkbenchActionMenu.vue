<template>
  <button
    ref="trigger" type="button" class="workbench-action-trigger" :class="triggerClass"
    :title="label" :aria-label="label" aria-haspopup="menu" :aria-expanded="open"
    :aria-controls="open ? menuId : undefined" @click="toggle" @keydown="onTriggerKey"
  >
    <Icon name="more" size="sm" aria-hidden="true" />
  </button>
  <Teleport to="body">
    <div
      v-if="open" :id="menuId" ref="menu" class="workbench-action-menu"
      :style="position" role="menu" :aria-label="label" @keydown="onMenuKey"
    >
      <button
        v-for="item in items" :key="item.id" type="button" role="menuitem" tabindex="-1"
        :class="{ 'workbench-action-danger': item.danger }" :aria-disabled="item.disabled || undefined"
        @click="select(item)"
      >
        <Icon v-if="item.icon" :name="item.icon" size="sm" aria-hidden="true" />
        {{ item.label }}
      </button>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref, useId, watch, type CSSProperties } from 'vue'
import Icon from '@/components/icons/Icon.vue'

export interface WorkbenchAction {
  id: string
  label: string
  icon?: InstanceType<typeof Icon>['$props']['name']
  disabled?: boolean
  danger?: boolean
}

const props = withDefaults(defineProps<{
  label: string
  items: WorkbenchAction[]
  align?: 'start' | 'end'
  triggerClass?: string
}>(), { align: 'end' })
const emit = defineEmits<{ select: [id: string] }>()
const trigger = ref<HTMLButtonElement>()
const menu = ref<HTMLElement>()
const open = ref(false)
const menuId = 'workbench-action-menu-' + useId()
const anchorPoint = ref<{ x: number; y: number } | null>(null)
const position = ref<CSSProperties>({ left: '0px', top: '0px', maxHeight: '0px', visibility: 'hidden' })
const buttons = () => Array.from(menu.value?.querySelectorAll<HTMLButtonElement>('button') ?? [])

function measure() {
  if (!menu.value) return
  const margin = 8
  const width = menu.value.offsetWidth
  const height = menu.value.scrollHeight + 2
  if (anchorPoint.value) {
    const gap = 2
    const { x, y } = anchorPoint.value
    const above = Math.max(0, y - margin - gap)
    const below = Math.max(0, window.innerHeight - y - margin - gap)
    const flip = height > below && above > below
    const available = flip ? above : below
    position.value = {
      left: Math.max(margin, Math.min(x, window.innerWidth - width - margin)) + 'px',
      top: (flip ? y - gap - Math.min(height, available) : y + gap) + 'px',
      maxHeight: available + 'px',
      visibility: 'visible',
    }
    return
  }
  if (!trigger.value) return
  const anchor = trigger.value.getBoundingClientRect()
  const gap = 5
  const above = Math.max(0, anchor.top - margin - gap)
  const below = Math.max(0, window.innerHeight - anchor.bottom - margin - gap)
  const flip = height > below && above > below
  const available = flip ? above : below
  const left = props.align === 'start' ? anchor.left : anchor.right - width
  position.value = {
    left: Math.max(margin, Math.min(left, window.innerWidth - width - margin)) + 'px',
    top: (flip ? anchor.top - gap - Math.min(height, available) : anchor.bottom + gap) + 'px',
    maxHeight: available + 'px',
    visibility: 'visible',
  }
}

async function show(last = false) {
  open.value = true
  await nextTick()
  if (!open.value) return
  measure()
  await nextTick()
  if (!open.value) return
  const items = buttons()
  items[last ? items.length - 1 : 0]?.focus({ preventScroll: true })
}
function close(restoreFocus = false) {
  const fromContext = anchorPoint.value !== null
  anchorPoint.value = null
  open.value = false
  if (restoreFocus && !fromContext) trigger.value?.focus({ preventScroll: true })
}
function toggle() {
  if (open.value) close(true)
  else {
    anchorPoint.value = null
    void show()
  }
}
function openAt(point: { x: number; y: number }) {
  anchorPoint.value = point
  void show()
}
function select(item: WorkbenchAction) {
  if (item.disabled) return
  close(true)
  emit('select', item.id)
}
function onTriggerKey(event: KeyboardEvent) {
  if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return
  event.preventDefault()
  anchorPoint.value = null
  void show(event.key === 'ArrowUp')
}
function onMenuKey(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    close(true)
    return
  }
  if (event.key === 'Tab') {
    close(true)
    return
  }
  if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
  event.preventDefault()
  const items = buttons()
  if (!items.length) return
  const index = items.findIndex(item => item === document.activeElement)
  const move = event.key === 'ArrowDown' ? 1 : -1
  const target = event.key === 'Home' ? 0 : event.key === 'End' ? items.length - 1
    : (index + move + items.length) % items.length
  items[target]?.focus()
}
function onOutside(event: PointerEvent) {
  const target = event.target
  if (target instanceof Node && !menu.value?.contains(target) && !trigger.value?.contains(target)) close()
}
function detach() {
  document.removeEventListener('pointerdown', onOutside)
  window.removeEventListener('scroll', measure, true)
  window.removeEventListener('resize', measure)
}
watch(open, enabled => {
  if (!enabled) { detach(); return }
  document.addEventListener('pointerdown', onOutside)
  window.addEventListener('scroll', measure, true)
  window.addEventListener('resize', measure)
})
onBeforeUnmount(detach)
defineExpose({ openAt, close })
</script>

<style scoped>
.workbench-action-trigger { border-radius: 7px; }
.workbench-action-trigger[aria-expanded="true"] { background: var(--bc-fill-2, #f2f2f4); color: inherit; }
.workbench-action-menu {
  --action-menu-hover: #f1f4f8;
  --action-menu-danger: #b42321;
  position: fixed;
  z-index: 130;
  min-width: min(176px, calc(100vw - 16px));
  max-width: calc(100vw - 16px);
  padding: 4px;
  overflow-y: auto;
  border-radius: 11px;
  border: 1px solid #e3e7ed;
  background: #fff;
  color: #202631;
  box-shadow: 0 8px 24px #1720301c;
}
.workbench-action-menu button {
  display: flex;
  width: 100%;
  min-height: 32px;
  align-items: center;
  gap: 8px;
  padding: 5px 8px;
  border-radius: 6px;
  white-space: nowrap;
  text-align: start;
  font-size: 13px;
}
.workbench-action-menu button:hover,
.workbench-action-menu button:focus-visible { background: var(--action-menu-hover); outline: none; }
.workbench-action-menu button[aria-disabled="true"] { opacity: .45; cursor: default; }
.workbench-action-danger { color: var(--action-menu-danger); }
:global(html.dark .workbench-action-menu) {
  --action-menu-hover: #363639;
  --action-menu-danger: #f69491;
  background: #252527;
  border-color: #3b3b3e;
  color: #e5e7eb;
  color-scheme: dark;
  box-shadow: 0 8px 24px rgb(0 0 0 / 30%);
}
</style>
