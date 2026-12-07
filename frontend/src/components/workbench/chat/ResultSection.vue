<template>
  <div class="bs-chat-result" data-component="ResultSection">
    <ChatMarkdown v-if="text" :content="text" :files="linkedFiles ?? files" :citations="citations" @preview="emit('preview', $event)" @reference="emit('reference', $event)" />

    <!-- 内联生成图像画廊（单图大画框，多图双列响应式网格） -->
    <ul
      v-if="imageDeliverables.length"
      class="wb-result-gallery"
      :class="{ 'is-multi': imageDeliverables.length > 1 }"
      aria-label="生成图像"
    >
      <li v-for="file in imageDeliverables" :key="file.version_id" class="wb-gallery-item">
        <div
          class="wb-gallery-frame"
          :class="{ 'is-unavailable': !imageUrls?.[file.version_id] && (imageStates?.[file.version_id] === 'pending' || imageStates?.[file.version_id] === 'unavailable') }"
          @click="handleImageOpen(file)"
        >
          <div class="wb-gallery-checker" aria-hidden="true" />
          <img
            v-if="imageUrls?.[file.version_id]"
            :src="imageUrls[file.version_id]"
            :alt="file.name"
            class="wb-gallery-img"
            loading="lazy"
          />
          <div v-else class="wb-gallery-placeholder" aria-hidden="true">
            <Icon name="sparkles" size="md" />
            <span>{{ placeholderLabel(file) }}</span>
          </div>

          <!-- 悬停/聚焦微操作胶囊（仅图像可用或同步就绪时显示，避免 pending/unavailable 出现无效按钮） -->
          <div
            v-if="imageUrls?.[file.version_id] || (imageStates?.[file.version_id] !== 'pending' && imageStates?.[file.version_id] !== 'unavailable')"
            class="wb-gallery-overlay"
            @click.stop
          >
            <button
              type="button"
              class="wb-gallery-action"
              title="放大查看"
              :aria-label="`放大查看 ${file.name}`"
              @click="handleImageOpen(file)"
            >
              <Icon name="eye" size="xs" />
              <span>放大</span>
            </button>
            <button
              v-if="canRefineImage"
              type="button"
              class="wb-gallery-action is-accent"
              title="基于此图继续微调"
              :aria-label="`微调 ${file.name}`"
              @click="emit('refine-image', file)"
            >
              <Icon name="sparkles" size="xs" />
              <span>微调</span>
            </button>
            <button
              type="button"
              class="wb-gallery-action"
              title="下载原图"
              :aria-label="`下载 ${file.name}`"
              @click="emit('download', file)"
            >
              <Icon name="download" size="xs" />
            </button>
          </div>
        </div>
        <div class="wb-gallery-caption">
          <span class="wb-gallery-name" :title="file.name">{{ file.name }}</span>
          <small v-if="file.bytes" class="wb-gallery-size">{{ formatBytes(file.bytes, 1) }}</small>
        </div>
      </li>
    </ul>

    <!-- 其他文件交付物列表（及已删除的图片降级占位） -->
    <ul v-if="otherDeliverables.length" class="bs-chat-deliverables" aria-label="生成文件">
      <li v-for="file in otherDeliverables" :key="file.version_id" class="bs-chat-deliverable" :class="{ 'is-revoked': file.revoked }">
        <button type="button" class="bso-file-open" :disabled="file.revoked" @click="emit('preview', file)">
          <WorkspaceFileIcon :file="file" />
          <span class="bso-file-info">
            <strong :title="file.name">{{ file.name }}</strong>
            <small v-if="file.revoked">已彻底删除</small>
            <small v-else-if="file.bytes">{{ formatBytes(file.bytes, 1) }}</small>
          </span>
          <span v-if="!file.revoked" class="wb-artifact-open-cue" aria-hidden="true">
            <span>{{ isInteractiveHtml(file) ? '打开预览' : '预览' }}</span>
            <Icon name="chevronRight" size="xs" />
          </span>
        </button>
        <button v-if="!file.revoked" type="button" class="bs-chat-icon" :aria-label="`下载${file.name}`" title="下载文件" @click="emit('download', file)">
          <Icon name="download" size="sm" />
        </button>
      </li>
    </ul>
  </div>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import ChatMarkdown from './ChatMarkdown.vue'
import WorkspaceFileIcon from './WorkspaceFileIcon.vue'
import { formatBytes } from '@/utils/format'
import type { ChatArtifact, ChatCitation } from '@/types/workbenchChat'
import './workbenchArtifacts.css'

const props = defineProps<{
  text: string
  files: ChatArtifact[]
  linkedFiles?: ChatArtifact[]
  citations?: ChatCitation[]
  imageUrls?: Record<string, string>
  imageStates?: Record<string, 'loading' | 'pending' | 'unavailable' | 'ready'>
  canRefineImage?: boolean
}>()

const emit = defineEmits<{
  preview: [file: ChatArtifact]
  'preview-image': [file: ChatArtifact]
  'refine-image': [file: ChatArtifact]
  download: [file: ChatArtifact]
  reference: [citation: ChatCitation]
}>()

function isDeliverableImage(file: ChatArtifact): boolean {
  if (file.revoked) return false
  if (file.preview_kind === 'image') return true
  if (file.mime?.startsWith('image/') && !file.mime.includes('svg')) return true
  return /\.(png|jpe?g|webp|gif)$/i.test(file.name)
}

const imageDeliverables = computed(() =>
  props.imageUrls ? props.files.filter(isDeliverableImage) : [],
)
const otherDeliverables = computed(() =>
  props.imageUrls ? props.files.filter(file => !isDeliverableImage(file)) : props.files,
)

function placeholderLabel(file: ChatArtifact): string {
  switch (props.imageStates?.[file.version_id]) {
    case 'pending':
      return '等待原浏览器同步至云端'
    case 'unavailable':
      return '此图片仅保存在原浏览器'
    case 'loading':
      return '正在同步图像…'
    default:
      return file.name
  }
}

function handleImageOpen(file: ChatArtifact) {
  if (props.imageUrls?.[file.version_id]) {
    emit('preview-image', file)
    return
  }
  const state = props.imageStates?.[file.version_id]
  if (state === 'pending' || state === 'unavailable') {
    return
  }
  emit('preview', file)
}

function isInteractiveHtml(file: ChatArtifact) {
  return /\.html?$/i.test(file.name) || file.mime === 'text/html'
}
</script>
