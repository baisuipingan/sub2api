<template>
  <ol v-if="rows.length" class="native-activity" aria-label="执行过程" role="list">
    <li v-for="row in rows" :key="row.id" class="native-activity-row" :class="{ 'native-activity-running': row.kind === 'tools' && row.state === 'running' }">
      <details v-if="row.kind === 'reasoning'" class="native-activity-disclosure">
        <summary class="native-activity-line" :title="row.excerpt">
          <Icon name="chevronRight" size="xs" class="native-activity-chevron" aria-hidden="true" />
          <span class="native-activity-label">推理摘要</span>
          <span class="native-activity-excerpt">{{ row.excerpt }}</span>
        </summary>
        <p class="native-activity-detail">{{ row.summary }}</p>
      </details>

      <template v-else>
        <component
          :is="row.expandable ? 'details' : 'div'"
          class="native-activity-disclosure"
          :open="row.isBatch && (row.state === 'running' || row.state === 'pending') ? true : undefined"
        >
          <component :is="row.expandable ? 'summary' : 'div'" class="native-activity-line" :title="row.excerpt || undefined">
            <Icon v-if="row.expandable" name="chevronRight" size="xs" class="native-activity-chevron" aria-hidden="true" />
            <span v-else class="native-activity-spacer" aria-hidden="true" />
            <span class="native-activity-label">{{ row.label }}</span>
            <span v-if="row.isBatch" class="native-activity-count">{{ row.tools.length }} 项</span>
            <span v-if="row.excerpt" class="native-activity-excerpt">{{ row.excerpt }}</span>
            <span v-if="row.state !== 'done'" class="native-activity-status" :class="{ 'native-activity-active-status': row.state === 'running', 'native-activity-failed': row.state === 'failed' }">
              <Icon v-if="row.state === 'running'" name="refresh" size="xs" class="native-activity-spin" aria-hidden="true" />
              {{ states[row.state] }}
            </span>
            <span v-else class="native-activity-status" :title="states.done">
              <Icon name="check" size="xs" aria-hidden="true" />
              <span class="sr-only">{{ states.done }}</span>
            </span>
          </component>

          <div v-if="row.expandable" class="native-activity-detail" :class="{ 'native-activity-batch': row.isBatch }">
            <template v-for="tool in row.tools" :key="tool.id">
              <component
                v-if="row.isBatch || tool.hasDetails || tool.files.length > 1"
                :is="row.isBatch && (tool.hasDetails || tool.files.length) ? 'details' : 'div'"
                class="native-activity-step"
              >
                <component v-if="row.isBatch" :is="tool.hasDetails || tool.files.length ? 'summary' : 'div'" class="native-activity-step-line">
                  <Icon v-if="tool.hasDetails || tool.files.length" name="chevronRight" size="xs" class="native-activity-chevron" aria-hidden="true" />
                  <span class="native-activity-excerpt" :title="tool.stepSummary || undefined">{{ tool.stepSummary }}</span>
                  <span class="native-activity-status" :class="{ 'native-activity-failed': tool.state === 'failed' }">{{ states[tool.state] }}</span>
                </component>
                <dl v-if="tool.hasInvocation" class="native-activity-invocation">
                  <div v-if="tool.toolName">
                    <dt>工具</dt>
                    <dd><code>{{ tool.toolName }}</code></dd>
                  </div>
                  <div v-if="tool.parameters">
                    <dt>参数</dt>
                    <dd><pre><code>{{ tool.parameters }}</code></pre></dd>
                  </div>
                </dl>
                <ul v-if="tool.codeModeCalls?.length" class="native-activity-sources">
                  <li v-for="(call, index) in tool.codeModeCalls" :key="index">
                    <code>{{ call.name }}</code>
                    <small>{{ states[call.state] }}<template v-if="call.target"> · {{ call.target }}</template><template v-if="call.reason"> · {{ call.reason }}</template><template v-if="call.durationMs !== undefined"> · {{ call.durationMs }} ms</template></small>
                  </li>
                </ul>
                <ul v-if="tool.childRuns?.length" class="native-activity-sources">
                  <li v-for="child in tool.childRuns" :key="child.id">
                    <span>{{ child.label }}</span>
                    <small>{{ childStates[child.status] }} · {{ child.model_calls }} 次模型调用 · {{ child.tool_calls }} 次工具</small>
                    <small v-if="child.proposal_files?.length">暂存补丁 · {{ child.proposal_files.join('、') }}</small>
                    <button v-if="canStopChild && tool.state === 'running' && child.status === 'running'" type="button"
                      class="native-activity-action" :aria-label="`停止子任务 ${child.label}`" @click="emit('stop-child', child.id)">停止子任务</button>
                  </li>
                </ul>
                <p v-if="!row.isBatch && tool.input && tool.input !== row.excerpt">{{ tool.input }}</p>
                <p v-if="tool.result && tool.result !== tool.input && (tool.hasInvocation || tool.result !== row.excerpt) && !tool.resultIsLinkList">{{ tool.result }}</p>
                <ul v-if="tool.links.length" class="native-activity-sources">
                  <li v-for="source in tool.links" :key="source.href">
                    <a :href="source.href" target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer">
                      {{ source.title || source.href }}<Icon name="externalLink" size="xs" aria-hidden="true" />
                    </a>
                    <small v-if="source.snippet">{{ source.snippet }}</small>
                  </li>
                </ul>
                <p v-if="tool.preparationMs !== undefined || tool.elapsed" class="native-activity-time">
                  <template v-if="tool.preparationMs !== undefined">模型生成参数 {{ formatStepTime(tool.preparationMs) }}</template>
                  <template v-if="tool.preparationMs !== undefined && tool.durationMs !== undefined"> · </template>
                  <template v-if="tool.durationMs !== undefined">{{ tool.preparationMs === undefined ? tool.elapsed : '工具执行 ' + formatStepTime(tool.durationMs) }}</template>
                </p>
                <template v-if="loadPatchDiff && localPatchFileIds">
                  <NativePatchFileChange v-for="change in tool.fileChanges" :key="change.afterId ?? change.beforeId"
                    :change="change" :available-file-ids="localPatchFileIds" :load-diff="loadPatchDiff" />
                </template>
                <div v-if="tool.files.length && (row.isBatch || tool.files.length > 1)" class="native-activity-files">
                  <button v-for="(versionId, index) in tool.files" :key="versionId" type="button" class="native-activity-action" @click="emit('preview', versionId)">
                    <Icon name="document" size="xs" aria-hidden="true" />
                    {{ tool.files.length === 1 ? '查看文件' : `查看文件 ${index + 1}` }}
                  </button>
                </div>
              </component>
            </template>
          </div>
        </component>

        <button v-if="row.file" type="button" class="native-activity-action" @click="emit('preview', row.file)">
          <Icon name="document" size="xs" aria-hidden="true" />查看文件
        </button>
      </template>
    </li>
  </ol>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Lexer, type Token } from 'marked'
import Icon from '@/components/icons/Icon.vue'
import type { NativePatchFileChange as PatchFileChange, NativeToolActivity as Tool, NativeTurnItem } from '@/workbench-native/presentation'
import NativePatchFileChange from './NativePatchFileChange.vue'
import type { FileDiffResult } from './fileDiff'

type Reasoning = Extract<NativeTurnItem, { kind: 'reasoning' }>
type ToolRow = { kind: 'tools'; id: string; label: string; batchId?: string; tools: Tool[] }

const props = defineProps<{
  items: Array<Tool | Reasoning>
  previewableFileIds?: ReadonlySet<string>
  localPatchFileIds?: ReadonlySet<string>
  loadPatchDiff?: (change: PatchFileChange, signal: AbortSignal) => Promise<FileDiffResult>
  canStopChild?: boolean
}>()
const emit = defineEmits<{ preview: [versionId: string]; 'stop-child': [childId: string] }>()
const states: Record<Tool['state'], string> = {
  pending: '等待执行', running: '进行中', done: '已完成', failed: '失败', stopped: '已停止',
}
const childStates = { running: '进行中', stopping: '正在停止', completed: '已完成', failed: '失败', cancelled: '已停止', interrupted: '已中断' }
const statePriority: Tool['state'][] = ['running', 'pending', 'failed', 'stopped']

const rows = computed(() => {
  const result: Array<ToolRow | Reasoning> = []
  for (const item of props.items) {
    if (item.kind === 'reasoning') {
      const summary = reasoningText(Lexer.lexInline(item.summary)).trim()
      if (summary) result.push({ ...item, summary })
      continue
    }
    const last = result.at(-1)
    if (last?.kind === 'tools' && item.batchId && last.label === item.label && last.batchId === item.batchId) {
      last.tools.push(item)
    } else {
      result.push({ kind: 'tools', id: item.id, label: item.label, batchId: item.batchId, tools: [item] })
    }
  }

  return result.map(row => {
    if (row.kind === 'reasoning') return { ...row, excerpt: row.summary.replace(/\s+/g, ' ') }
    const running = row.tools.find(tool => tool.state === 'running')
    const state = statePriority.find(status => row.tools.some(tool => tool.state === status)) ?? 'done'
    const tools = row.tools.map(tool => {
      const links = tool.sources.flatMap(source => {
        const href = safeHref(source.url)
        return href ? [{ ...source, href }] : []
      })
      const elapsed = formatElapsed(tool.durationMs)
      const resultIsLinkList = links.length > 0 && tool.result === links.map(source => source.title).join(' · ')
      const ids = tool.state === 'done' ? [tool.generatedVersionId, ...(tool.generatedVersionIds ?? []), ...(tool.deliveredVersionIds ?? [])] : []
      const files = [...new Set(ids.filter((id): id is string => !!id && props.previewableFileIds?.has(id) === true))]
      const hasInvocation = Boolean(tool.toolName || tool.parameters)
      // 批次子行失败时，把具体报错摘要接在文件名/入参后面，避免只看到文件名称而还要逐行点开确认
      const stepSummary = tool.state === 'failed' && tool.input && tool.preview && tool.preview !== tool.input
        ? `${tool.input} · ${tool.preview}`
        : (tool.input || tool.preview || tool.label)
      return { ...tool, links, elapsed, files, resultIsLinkList, hasInvocation, stepSummary,
        hasDetails: hasInvocation || Boolean(tool.input || tool.result || links.length || elapsed || tool.fileChanges?.length || tool.preparationMs !== undefined) }
    })
    const first = tools[0]!
    const isBatch = tools.length > 1
    return {
      ...row,
      state,
      tools,
      isBatch,
      expandable: isBatch || first.hasDetails || first.files.length > 1,
      excerpt: running ? running.preview
        : isBatch ? [...new Set(tools.map(tool => tool.input || tool.preview).filter(Boolean))].slice(0, 2).join(' · ')
        : first.preview,
      file: !isBatch && first.files.length === 1 ? first.files[0] : undefined,
    }
  })
})

function reasoningText(tokens: Token[]): string {
  return tokens.map(token => {
    // Render only plain text and remove matched Markdown formatting.
    if (token.type === 'br') return '\n'
    if ('tokens' in token && Array.isArray(token.tokens)) return reasoningText(token.tokens)
    return 'text' in token && typeof token.text === 'string' ? token.text : token.raw
  }).join('')
}

function formatElapsed(value?: number) {
  if (typeof value !== 'number' || !Number.isFinite(value) || value < 0) return
  if (value < 1000) return '用时不到 1 秒'
  const seconds = Math.floor(value / 1000)
  const minutes = Math.floor(seconds / 60)
  return `用时 ${minutes ? `${minutes} 分 ` : ''}${seconds % 60} 秒`
}

function formatStepTime(value: number) {
  return value < 1_000 ? `${Math.round(value)} 毫秒` : `${(value / 1_000).toFixed(1)} 秒`
}

function safeHref(raw: string) {
  try {
    const url = new URL(raw)
    if (['https:', 'http:'].includes(url.protocol) && !url.username && !url.password) return url.href
  } catch { /* Ignore malformed source links. */ }
}
</script>

<style scoped>
.native-activity {
  display: grid;
  gap: 2px;
  min-width: 0;
  margin: 6px 0 10px;
  padding-inline-start: 14px;
  border-inline-start: 1px solid var(--bc-border);
  list-style: none;
}
.native-activity-row {
  position: relative;
  display: flex;
  align-items: flex-start;
  gap: 8px;
  min-width: 0;
}
.native-activity-row::before {
  position: absolute;
  inset-inline-start: -17px;
  top: 12px;
  width: 5px;
  height: 5px;
  border-radius: 999px;
  background: var(--bc-muted);
  opacity: 0.4;
  content: '';
}
.native-activity-running::before {
  background: var(--bc-ink);
  opacity: 1;
}
.native-activity-disclosure { flex: 1; min-width: 0; }
.native-activity-line, .native-activity-step-line {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--bc-muted);
  min-width: 0;
  min-height: 29px;
  padding: 2px 6px;
  border-radius: 8px;
  font-size: 12.5px;
  transition: background-color 140ms ease, color 140ms ease;
}
summary:is(.native-activity-line, .native-activity-step-line) { list-style: none; cursor: pointer; }
summary:is(.native-activity-line, .native-activity-step-line)::-webkit-details-marker { display: none; }
summary:is(.native-activity-line, .native-activity-step-line):hover {
  background: var(--bc-fill);
}
summary.native-activity-line:hover .native-activity-label { color: var(--bc-ink); }
.native-activity-line:focus-visible, .native-activity-step-line:focus-visible, .native-activity-action:focus-visible { outline: 2px solid var(--bc-ink); outline-offset: 2px; }
.native-activity-chevron, .native-activity-spacer { flex: none; width: 12px; transition: transform 150ms ease; }
.native-activity :is(.native-activity-disclosure, .native-activity-step)[open] > summary > .native-activity-chevron { transform: rotate(90deg); }
.native-activity-label, .native-activity-excerpt { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.native-activity-label { flex: 0 1 auto; font-weight: 500; color: var(--bc-ink); }
.native-activity-excerpt { flex: 1; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; opacity: 0.78; }
.native-activity-count {
  display: inline-flex;
  align-items: center;
  flex: none;
  padding: 0 7px;
  border-radius: 999px;
  background: var(--bc-fill-2);
  color: var(--bc-muted);
  font-size: 11px;
  font-weight: 500;
  line-height: 18px;
  white-space: nowrap;
}
.native-activity-status, .native-activity-time { color: var(--bc-muted); font-size: 11.5px; }
.native-activity-status { display: inline-flex; align-items: center; gap: 4px; flex: none; margin-inline-start: auto; white-space: nowrap; }
.native-activity-active-status { color: var(--bc-ink); font-weight: 500; }
.native-activity-failed { color: var(--bc-warning); font-weight: 500; }
.native-activity-spin { animation: bs-chat-spin 1.3s linear infinite; }
.native-activity-detail {
  display: grid;
  gap: 8px;
  margin: 4px 0 8px 8px;
  padding: 10px 12px;
  border-radius: 10px;
  border: 1px solid var(--bc-border);
  background: var(--bc-fill);
  color: var(--bc-muted);
  font-size: 12.5px;
  line-height: 1.55;
}
.native-activity-step { display: grid; gap: 6px; min-width: 0; }
.native-activity-batch > .native-activity-step + .native-activity-step { padding-top: 8px; border-top: 1px solid var(--bc-border); }
.native-activity-detail p { margin: 0; overflow-wrap: anywhere; white-space: pre-wrap; }
.native-activity-invocation {
  display: grid;
  gap: 6px;
  min-width: 0;
  margin: 0;
  padding: 8px 10px;
  border-radius: 8px;
  background: var(--bc-page);
  border: 1px solid var(--bc-border);
}
.native-activity-invocation > div { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 8px; }
.native-activity-invocation dt { color: var(--bc-muted); font-size: 11.5px; font-weight: 500; }
.native-activity-invocation dd { min-width: 0; margin: 0; overflow-wrap: anywhere; }
.native-activity-invocation pre { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; max-height: 220px; overflow-y: auto; }
.native-activity-invocation code { color: var(--bc-ink); font-family: ui-monospace, SFMono-Regular, Consolas, monospace; font-size: 12px; }
.native-activity-sources { display: grid; gap: 6px; min-width: 0; list-style: none; padding: 0; margin: 0; }
.native-activity-sources li {
  padding: 6px 9px;
  border-radius: 8px;
  background: var(--bc-page);
  border: 1px solid var(--bc-border);
}
.native-activity-sources a { overflow-wrap: anywhere; color: var(--bc-ink); font-weight: 500; text-decoration: underline; text-decoration-color: var(--bc-muted); text-underline-offset: 3px; }
.native-activity-sources svg { display: inline; margin-inline-start: 4px; vertical-align: middle; }
.native-activity-sources small { display: block; margin-top: 2px; overflow-wrap: anywhere; color: var(--bc-muted); }
.native-activity-files { display: flex; flex-wrap: wrap; gap: 6px; }
.native-activity-action {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  flex: none;
  min-height: 26px;
  padding: 2px 9px;
  border-radius: 999px;
  border: 1px solid var(--bc-border);
  background: var(--bc-page);
  color: var(--bc-ink);
  font-size: 11.5px;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition: background-color 140ms ease, border-color 140ms ease;
}
.native-activity-action:hover {
  background: var(--bc-fill-2);
}
@media (prefers-reduced-motion: reduce) { .native-activity-spin { animation: none; } }
</style>
