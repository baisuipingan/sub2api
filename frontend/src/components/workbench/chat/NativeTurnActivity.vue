<template>
  <div v-if="groups.length" class="native-activity" aria-label="执行过程">
    <template v-for="group in groups" :key="group.id">
      <details v-if="group.kind === 'reasoning'" class="bs-chat-process native-activity-group">
        <summary><Icon name="chevronRight" size="sm" aria-hidden="true" />推理摘要</summary>
        <p class="bs-chat-reasoning-summary">{{ group.summary }}</p>
      </details>
      <details v-else class="bs-chat-process bs-chat-tool-group native-activity-group">
        <summary :title="group.preview || undefined">
          <Icon name="chevronRight" size="sm" aria-hidden="true" />
          <span class="bs-chat-tool-group-title">{{ group.label }}</span>
          <span class="bs-chat-tool-count">{{ group.tools.length }} 项</span>
          <span v-if="group.preview" class="bs-chat-tool-group-preview">{{ group.preview }}</span>
          <Icon v-if="group.running" name="refresh" size="xs" class="native-activity-spin" aria-label="执行中" />
        </summary>
        <ul class="bs-chat-process-steps native-activity-steps">
          <li v-for="tool in group.tools" :key="tool.id">
            <details class="native-activity-tool">
              <summary :title="tool.preview || undefined">
                <Icon name="chevronRight" size="xs" aria-hidden="true" />
                <span class="native-activity-label">{{ tool.label }}</span>
                <span class="native-activity-preview">{{ tool.preview }}</span>
                <span class="native-activity-state" :class="{ 'native-activity-failed': tool.state === 'failed' }">{{ states[tool.state] }}</span>
              </summary>
              <div class="native-activity-detail">
                <p v-if="tool.input">{{ tool.input }}</p>
                <p v-if="tool.result && tool.result !== tool.input">{{ tool.result }}</p>
                <ul v-if="tool.sources.length" class="native-activity-sources">
                  <template v-for="source in tool.sources" :key="source.url">
                    <li v-if="safeHref(source.url)">
                      <a :href="safeHref(source.url)" target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer">
                        {{ source.title || source.url }}<Icon name="externalLink" size="xs" aria-hidden="true" />
                      </a>
                      <small v-if="source.snippet">{{ source.snippet }}</small>
                    </li>
                  </template>
                </ul>
                <p v-if="formatElapsed(tool.durationMs)" class="native-activity-time">{{ formatElapsed(tool.durationMs) }}</p>
                <p v-if="!tool.input && !tool.result && !tool.sources.length && !tool.durationMs" class="native-activity-time">{{ states[tool.state] }}</p>
              </div>
            </details>
          </li>
        </ul>
      </details>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import type { NativePresentedTurn } from '@/workbench-native/presentation'

type Item = NativePresentedTurn['items'][number]
type Tool = Extract<Item, { kind: 'tool' }>
type Reasoning = Extract<Item, { kind: 'reasoning' }>
type Group = Reasoning | { kind: 'tools'; id: string; label: string; batchId?: string; running: boolean; tools: Tool[] }
const props = defineProps<{ items: Array<Tool | Reasoning> }>()
const states: Record<Tool['state'], string> = {
  pending: '等待执行', running: '进行中', done: '已完成', failed: '失败', stopped: '已停止',
}
const groups = computed(() => {
  const result: Group[] = []
  for (const item of props.items) {
    if (item.kind === 'reasoning') {
      result.push(item)
      continue
    }
    const previous = result.at(-1)
    const running = item.state === 'running'
    if (previous?.kind === 'tools' && previous.label === item.label && previous.batchId === item.batchId) {
      previous.tools.push(item)
      previous.running ||= running
    } else {
      result.push({ kind: 'tools', id: item.id, label: item.label, batchId: item.batchId, running, tools: [item] })
    }
  }
  return result.map(group => group.kind === 'tools' ? {
    ...group,
    preview: [...new Set(group.tools.map(tool => tool.preview).filter(Boolean))].slice(0, 2).join(' · '),
  } : group)
})

function formatElapsed(value?: number) {
  if (!value || !Number.isFinite(value) || value < 0) return
  if (value < 1000) return '用时不到 1 秒'
  const seconds = Math.floor(value / 1000)
  const minutes = Math.floor(seconds / 60)
  return `用时 ${minutes ? `${minutes} 分 ` : ''}${seconds % 60} 秒`
}

function safeHref(raw: string) {
  try {
    const url = new URL(raw)
    if (['https:', 'http:'].includes(url.protocol) && !url.username && !url.password) return url.href
  } catch { /* Ignore malformed source links. */ }
}
</script>

<style scoped>
.native-activity { display: grid; gap: 6px; min-width: 0; margin-block: 6px 14px; }
.native-activity-time { margin: 0; color: var(--bc-muted); font-size: 12px; line-height: 20px; }
.native-activity-group { margin: 0; min-width: 0; }
.native-activity-group > summary { min-height: 30px; }
.native-activity-group > summary > .native-activity-spin { transform: none; animation: bs-chat-spin 1.3s linear infinite; }
.native-activity-steps { margin-top: 5px; }
.native-activity-tool > summary { display: flex; align-items: center; gap: 8px; min-width: 0; min-height: 30px; color: var(--bc-muted); cursor: pointer; list-style: none; }
.native-activity-tool > summary::-webkit-details-marker { display: none; }
.native-activity-tool > summary:focus-visible { outline: 2px solid var(--bc-blue); outline-offset: 2px; border-radius: 4px; }
.native-activity-tool > summary > svg { flex: none; }
.native-activity-tool[open] > summary > svg { transform: rotate(90deg); }
.native-activity-label { flex: 0 1 auto; max-width: 48%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--bc-ink); }
.native-activity-preview { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.native-activity-state { flex: none; font-size: 12px; white-space: nowrap; }
.native-activity-failed { color: var(--bc-warning); }
.native-activity-detail { display: grid; gap: 6px; margin: 4px 0 5px 19px; padding: 7px 10px; border-inline-start: 1px solid var(--bc-border); color: var(--bc-muted); }
.native-activity-detail p { margin: 0; overflow-wrap: anywhere; white-space: pre-wrap; }
.native-activity-sources { display: grid; gap: 8px; min-width: 0; }
.native-activity-sources a { display: inline; overflow-wrap: anywhere; color: var(--bc-blue); }
.native-activity-sources svg { display: inline; margin-inline-start: 4px; vertical-align: middle; }
.native-activity-sources small { overflow-wrap: anywhere; }
@media (prefers-reduced-motion: reduce) { .native-activity-group > summary > .native-activity-spin { animation: none; } }
</style>
