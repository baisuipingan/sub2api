<template>
  <ul class="project-file-tree">
    <li v-for="folder in children.folders" :key="folder.path">
      <details open>
        <summary :title="folder.path" class="project-file-row project-folder">
          <Icon name="chevronRight" size="xs" aria-hidden="true" class="project-folder-chevron" />
          <Icon name="folder" size="sm" aria-hidden="true" />
          <span>{{ folder.name }}</span>
        </summary>
        <ProjectFileTree :files="folder.files" :directory="folder.path" :selected="selected" :busy="busy"
          @preview="emit('preview', $event)" @download="emit('download', $event)" @remove="emit('remove', $event)" />
      </details>
    </li>
    <li v-for="file in children.entries" :key="file.path" class="project-file-row" :class="{ 'is-selected': selected === file.id }">
      <button type="button" class="project-file-name" :title="file.path" :aria-pressed="selected === file.id"
        @click="emit('preview', file)">
        <Icon name="document" size="sm" aria-hidden="true" />
        <span>{{ file.name }}</span>
        <small>{{ formatBytes(file.bytes) }}</small>
      </button>
      <button type="button" class="bs-chat-icon" :aria-label="`下载 ${file.path}`" title="下载" :disabled="busy" @click="emit('download', file)">
        <Icon name="download" size="sm" aria-hidden="true" />
      </button>
      <button type="button" class="bs-chat-icon" :aria-label="`删除 ${file.path}`" title="删除" :disabled="busy" @click="emit('remove', file)">
        <Icon name="trash" size="sm" aria-hidden="true" />
      </button>
    </li>
  </ul>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import type { NativeProjectFileVersion } from '@/workbench-native/workspace'
import { formatBytes } from '@/utils/format'

const props = defineProps<{ files: NativeProjectFileVersion[]; directory?: string; selected?: string; busy?: boolean }>()
const emit = defineEmits<{
  preview: [file: NativeProjectFileVersion]
  download: [file: NativeProjectFileVersion]
  remove: [file: NativeProjectFileVersion]
}>()

const children = computed(() => {
  const groups = new Map<string, NativeProjectFileVersion[]>()
  const files: NativeProjectFileVersion[] = []
  const prefix = props.directory ? `${props.directory}/` : ''
  for (const file of props.files) {
    const next = file.path.slice(prefix.length)
    const separator = next.indexOf('/')
    if (separator < 0) files.push(file)
    else {
      const folder = next.slice(0, separator)
      const group = groups.get(folder) ?? []
      group.push(file)
      groups.set(folder, group)
    }
  }
  return {
    folders: [...groups].sort(([left], [right]) => left.localeCompare(right, undefined, { numeric: true }))
      .map(([name, files]) => ({ name, path: prefix + name, files })),
    entries: files.sort((left, right) => left.path.localeCompare(right.path, undefined, { numeric: true })),
  }
})
</script>

<style scoped>
.project-file-tree { min-width: 0; margin: 0; padding: 0; list-style: none; }
.project-file-tree .project-file-tree { margin-inline-start: 14px; padding-inline-start: 7px; border-inline-start: 1px solid var(--bc-border); }
.project-file-row { display: flex; align-items: center; gap: 4px; padding-inline: 6px; border-radius: 7px; min-height: 38px; }
.project-file-row:hover, .project-file-row.is-selected { background: var(--bc-fill-2); }
.project-folder { gap: 7px; cursor: pointer; font-size: 14px; }
.project-folder::-webkit-details-marker { display: none; }
.project-folder > span, .project-file-name > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
details[open] > .project-folder .project-folder-chevron { transform: rotate(90deg); }
.project-file-name { display: flex; flex: 1; align-items: center; gap: 9px; min-width: 0; padding: 7px 4px; border: 0; color: inherit; background: transparent; text-align: start; font-size: 14px; }
.project-file-name > svg, .project-folder > svg, .project-file-row > button > svg, .project-file-name > small { flex: none; color: var(--bc-muted); }
.project-file-name > small { font-size: 12px; }
.project-file-row > .bs-chat-icon { flex: none; }
.project-file-row > .bs-chat-icon:disabled { opacity: .45; }
</style>
