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
.native-diff { padding-block: 10px; font-size: 12px; }
.native-diff-summary { display: flex; flex-wrap: wrap; gap: 6px 16px; margin: 0; padding: 5px 16px 12px; }
.native-diff-table { width: 100%; table-layout: fixed; border-collapse: collapse; }
.native-diff-table th { text-align: start; font-weight: 500; border-bottom: 1px solid var(--bc-border); }
.native-diff-table :is(th, td):nth-child(-n + 2) { width: 44px; padding: 4px 4px 4px 8px; color: var(--bc-muted); text-align: end; vertical-align: top; }
.native-diff-table :is(th, td):nth-child(3) { padding: 4px 12px; }
.native-diff-table td > code { white-space: pre-wrap; overflow-wrap: anywhere; }
.native-diff-marker { display: inline-block; width: 14px; user-select: none; }
.native-diff-ending { margin-inline-start: 8px; opacity: .8; }
.native-diff-added { color: #166534; }
.native-diff-removed { color: #9f1239; }
.native-diff-table .native-diff-added { background: rgb(34 197 94 / 12%); }
.native-diff-table .native-diff-removed { background: rgb(244 63 94 / 12%); }
.native-diff-context-gap td { text-align: center !important; background: var(--bc-fill-2); }
:global(.dark) .native-diff-added { color: #86efac; }
:global(.dark) .native-diff-removed { color: #fda4af; }
</style>
