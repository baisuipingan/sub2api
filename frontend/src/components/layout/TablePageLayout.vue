<template>
  <div class="table-page-layout" :class="{ 'mobile-mode': isMobile }">
    <!-- 固定区域：操作按钮 -->
    <div v-if="$slots.actions" class="layout-section-fixed">
      <slot name="actions" />
    </div>

    <!-- 固定区域：搜索和过滤器 -->
    <div v-if="$slots.filters" class="layout-section-fixed">
      <slot name="filters" />
    </div>

    <!-- 滚动区域：表格 -->
    <div class="layout-section-scrollable">
      <div class="card table-scroll-container">
        <slot name="table" />
      </div>
    </div>

    <!-- 固定区域：分页器 -->
    <div v-if="$slots.pagination" class="layout-section-fixed">
      <slot name="pagination" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onUnmounted } from 'vue'

const isMobile = ref(false)

const checkMobile = () => {
  isMobile.value = window.innerWidth < 1024
}

onMounted(() => {
  checkMobile()
  window.addEventListener('resize', checkMobile)
})

onUnmounted(() => {
  window.removeEventListener('resize', checkMobile)
})
</script>

<style scoped>
.table-page-layout {
  display: flex;
  flex-direction: column;
  gap: 16px;
  height: calc(100dvh - 112px);
}

.layout-section-fixed {
  flex-shrink: 0;
}

.layout-section-fixed :deep(form.card) {
  display: flex;
  flex-direction: row;
  flex-wrap: wrap;
  align-items: flex-end;
  justify-content: flex-start;
  gap: 12px;
  width: 100%;
  padding: 16px 20px;
}

.layout-section-scrollable {
  display: flex;
  min-height: 0;
  flex: 1;
  flex-direction: column;
}

.table-scroll-container {
  display: flex;
  flex: 1 1 auto;
  height: auto;
  min-height: 0;
  flex-direction: column;
  overflow: hidden;
  border-radius: 14px;
}

/* 保留 .dark .table-scroll-container 选择器以满足结构单测并隔离深色模式背景与阴影。
   不要在 scoped 块内套用全局暗色伪类，否则编译器会丢失后续选择器。 */
.dark .table-scroll-container {
  background: var(--oxa-card);
  box-shadow: var(--oxa-shadow-card);
}

.table-scroll-container :deep(.table-wrapper) {
  flex: 1;
  overflow-x: auto;
  overflow-y: auto;
  scrollbar-gutter: stable;
}

.table-scroll-container :deep(table) {
  width: 100%;
  min-width: max-content;
  display: table;
}

.table-scroll-container :deep(th) {
  padding: 18px 12px;
  text-align: left;
  font-size: 12px;
  font-weight: 500;
  line-height: 16px;
  letter-spacing: 0;
  text-transform: none;
  color: #656b82;
  border-bottom: 1px solid var(--oxa-border);
}

.table-scroll-container :deep(td) {
  padding: 14px 12px;
  font-size: 14px;
  font-weight: 400;
  line-height: 20px;
  color: #121537;
  border-bottom: 1px solid var(--oxa-border);
}

.table-scroll-container :deep(th:first-child),
.table-scroll-container :deep(td:first-child) {
  padding-left: 32px;
}

.table-scroll-container :deep(th:last-child),
.table-scroll-container :deep(td:last-child) {
  padding-right: 32px;
}

.dark .table-scroll-container :deep(th) {
  color: var(--oxa-caption);
  border-bottom-color: var(--oxa-border);
}

.dark .table-scroll-container :deep(td) {
  color: #d5dbe6;
  border-bottom-color: var(--oxa-border);
}

.dark .table-scroll-container :deep(tbody tr:hover) {
  background: var(--oxa-hover);
}

.table-page-layout.mobile-mode .table-scroll-container {
  height: auto;
  overflow: visible;
  background: transparent;
  box-shadow: none;
}

.table-page-layout.mobile-mode {
  height: auto;
}

.table-page-layout.mobile-mode .layout-section-scrollable {
  flex: none;
  min-height: fit-content;
}

.table-page-layout.mobile-mode .table-scroll-container :deep(table) {
  flex: none;
  display: table;
  min-width: 100%;
}
</style>
