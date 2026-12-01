<template>
  <section class="workbench-playable" :aria-label="spec.title" @keydown="keyDown">
    <div class="workbench-playable-notice">
      <strong>{{ spec.title }}</strong>
      <span>得分 {{ state.score }}<template v-if="state.status === 'lost'"> · 游戏结束</template><template v-if="state.status === 'won'"> · 已通关</template></span>
      <button type="button" class="bs-chat-text-button" @click="restart">重新开始</button>
      <button v-if="state.status === 'playing'" type="button" class="bs-chat-text-button" @click="togglePause">{{ paused ? '继续' : '暂停' }}</button>
    </div>
    <canvas ref="canvas" tabindex="0" :width="spec.columns * cell" :height="spec.rows * cell" aria-label="游戏画布，方向键控制" />
    <div class="workbench-playable-controls" aria-label="方向控制">
      <button v-for="direction in directions" :key="direction.key" type="button" class="bs-chat-text-button"
        :aria-label="direction.label" @click="desired = direction.key">{{ direction.glyph }}</button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { advanceSnake, startSnake, type SnakeDirection, type SnakePreviewSpec } from './playableHtml'

const props = defineProps<{ spec: SnakePreviewSpec }>()
const canvas = ref<HTMLCanvasElement>()
const paused = ref(false)
const state = shallowRef(startSnake(props.spec))
const cell = 14
let desired: SnakeDirection = 'right'
let timer: ReturnType<typeof setInterval> | undefined
const directions = [
  { key: 'up', label: '向上', glyph: '↑' }, { key: 'left', label: '向左', glyph: '←' },
  { key: 'down', label: '向下', glyph: '↓' }, { key: 'right', label: '向右', glyph: '→' },
] as const
const keys: Record<string, SnakeDirection> = { ArrowUp: 'up', ArrowDown: 'down', ArrowLeft: 'left', ArrowRight: 'right' }

function draw() {
  const surface = canvas.value
  const context = surface?.getContext('2d')
  if (!context || !surface) return
  context.fillStyle = props.spec.colors.background
  context.fillRect(0, 0, surface.width, surface.height)
  if (state.value.food) {
    context.fillStyle = props.spec.colors.food
    const { x, y } = state.value.food
    context.fillRect(x * cell + 1, y * cell + 1, cell - 2, cell - 2)
  }
  context.fillStyle = props.spec.colors.snake
  for (const part of state.value.body) context.fillRect(part.x * cell + 1, part.y * cell + 1, cell - 2, cell - 2)
}

function stopClock() {
  if (timer !== undefined) clearInterval(timer)
  timer = undefined
}

function startClock() {
  if (timer !== undefined) return
  timer = setInterval(() => {
    if (document.visibilityState !== 'visible') return
    state.value = advanceSnake(props.spec, state.value, desired)
    draw()
    if (state.value.status !== 'playing') stopClock()
  }, props.spec.stepMs)
}

function restart() {
  desired = 'right'
  paused.value = false
  state.value = startSnake(props.spec)
  draw()
  startClock()
  canvas.value?.focus()
}

function togglePause() {
  paused.value = !paused.value
  if (paused.value) stopClock()
  else startClock()
  canvas.value?.focus()
}

function keyDown(event: KeyboardEvent) {
  if (!Object.prototype.hasOwnProperty.call(keys, event.key)) return
  event.preventDefault()
  desired = keys[event.key]!
}

onMounted(async () => {
  await nextTick()
  if (canvas.value) restart()
})
onBeforeUnmount(stopClock)
</script>

<style scoped>
.workbench-playable {
  display: grid;
  justify-items: center;
  align-content: start;
  gap: 12px;
  padding: 12px;
}
.workbench-playable-notice,
.workbench-playable-controls {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  align-items: center;
  gap: 8px;
}
.workbench-playable-notice span {
  font-size: 13px;
  color: var(--bc-text-3, #64748b);
}
.workbench-playable canvas {
  max-width: min(100%, 370px);
  max-height: min(55vh, 370px);
  border-radius: 6px;
}
.workbench-playable-controls button {
  min-width: 44px;
  min-height: 44px;
}
</style>
