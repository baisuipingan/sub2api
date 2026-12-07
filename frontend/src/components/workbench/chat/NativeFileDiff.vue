<template>
  <section class="native-diff" aria-label="文件差异">
    <p v-if="!diff.hunks.length" class="native-diff-summary" role="status">两个版本的文本相同。</p>
    <template v-else>
      <div class="native-diff-summary">
        <span class="native-diff-added">新增 {{ diff.added }} 行</span>
        <span class="native-diff-removed">删除 {{ diff.removed }} 行</span>
        <span v-if="diff.truncated">仅显示前 600 行差异及上下文</span>
      </div>
      <table class="native-diff-table">
        <thead>
          <tr><th scope="col">旧行</th><th scope="col">新行</th><th scope="col">内容</th></tr>
        </thead>
        <tbody v-for="(hunk, index) in diff.hunks" :key="index">
          <tr v-if="index" class="native-diff-context-gap"><td colspan="3">…</td></tr>
          <tr v-for="(line, lineIndex) in hunk" :key="lineIndex" :class="`native-diff-${line.kind}`">
            <td>{{ line.before }}</td>
            <td>{{ line.after }}</td>
            <td>
              <span class="native-diff-marker" :aria-label="line.kind === 'added' ? '新增' : line.kind === 'removed' ? '删除' : undefined">{{ line.kind === 'added' ? '+' : line.kind === 'removed' ? '−' : ' ' }}</span>
              <code>{{ line.text }}</code>
              <small v-if="line.ending" class="native-diff-ending">{{ line.ending }}</small>
            </td>
          </tr>
        </tbody>
      </table>
    </template>
  </section>
</template>

<script setup lang="ts">
import type { FileDiffResult } from './fileDiff'

defineProps<{ diff: FileDiffResult }>()
</script>

<style scoped>
.native-diff {
  border-top: 1px solid var(--bc-border);
  padding-block: 8px 4px;
  font-size: 12px;
}
.native-diff-summary {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 10px;
  margin: 0;
  padding: 2px 12px 10px;
}
.native-diff-summary .native-diff-added,
.native-diff-summary .native-diff-removed {
  display: inline-flex;
  align-items: center;
  padding: 1px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.native-diff-summary .native-diff-added {
  background: rgba(16, 185, 129, 0.12);
}
.native-diff-summary .native-diff-removed {
  background: rgba(244, 63, 94, 0.12);
}
.native-diff-table {
  width: 100%;
  table-layout: fixed;
  border-collapse: collapse;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.native-diff-table th {
  text-align: start;
  font-weight: 500;
  font-size: 11px;
  color: var(--bc-muted);
  background: var(--bc-fill);
  border-top: 1px solid var(--bc-border);
  border-bottom: 1px solid var(--bc-border);
}
.native-diff-table :is(th, td):nth-child(-n + 2) {
  width: 44px;
  padding: 3px 6px;
  color: var(--bc-muted);
  text-align: end;
  vertical-align: top;
  font-variant-numeric: tabular-nums;
  border-inline-end: 1px solid var(--bc-border);
  user-select: none;
}
.native-diff-table :is(th, td):nth-child(3) { padding: 3px 12px; }
.native-diff-table td > code { white-space: pre-wrap; overflow-wrap: anywhere; line-height: 1.55; }
.native-diff-marker { display: inline-block; width: 14px; font-weight: 600; user-select: none; }
.native-diff-ending { margin-inline-start: 8px; opacity: .75; }
.native-diff-added { color: var(--bc-diff-added-fg, #047857); }
.native-diff-removed { color: var(--bc-diff-removed-fg, #be123c); }
.native-diff-table .native-diff-added { background: var(--bc-diff-added-bg, rgba(16, 185, 129, 0.11)); }
.native-diff-table .native-diff-removed { background: var(--bc-diff-removed-bg, rgba(244, 63, 94, 0.11)); }
.native-diff-context-gap td { text-align: center !important; background: var(--bc-fill); color: var(--bc-muted); border-inline-end: 0 !important; }
</style>
