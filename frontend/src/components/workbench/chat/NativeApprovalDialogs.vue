<template>
  <!-- 已连接资源读取授权提示条 -->
  <div
    v-for="approval in resourceApprovals"
    :key="approval.itemId"
    class="native-approval-bar"
    role="group"
    :aria-label="t('workbench.chat.approvalResourceTitle')"
  >
    <span class="break-all">{{ t('workbench.chat.approvalResourcePrompt', { uri: approval.uri }) }}</span>
    <div class="native-approval-actions">
      <button type="button" class="bs-chat-text-button" @click="runtime.decideApproval(approval, false)">
        {{ t('workbench.chat.approvalReject') }}
      </button>
      <button type="button" class="bs-chat-text-button" @click="runtime.decideApproval(approval, true)">
        {{ t('workbench.chat.approvalAllowOnce') }}
      </button>
    </div>
  </div>

  <!-- 外部 MCP 工具调用授权弹窗 -->
  <BaseDialog
    v-if="activeMCPApproval?.connector"
    :show="true"
    :title="t('workbench.chat.approvalExternalToolTitle')"
    width="reading"
    @close="runtime.decideApproval(activeMCPApproval, false)"
  >
    <p class="break-all text-sm">
      允许向 {{ activeMCPApproval.connector.endpoint }} 提交 {{ activeMCPApproval.connector.name }} 这次调用？
    </p>
    <pre class="my-3 max-h-[45vh] overflow-auto whitespace-pre-wrap break-all rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800">{{ activeMCPApproval.connector.arguments }}</pre>
    <div class="flex justify-end gap-2">
      <button type="button" class="btn btn-secondary" @click="runtime.decideApproval(activeMCPApproval, false)">
        {{ t('workbench.chat.approvalReject') }}
      </button>
      <button type="button" class="btn btn-primary" @click="runtime.decideApproval(activeMCPApproval, true)">
        {{ t('workbench.chat.approvalAllowOnce') }}
      </button>
    </div>
  </BaseDialog>

  <!-- 子任务补丁合并授权弹窗 -->
  <BaseDialog
    v-if="activeDelegatedEdit?.delegatedEdit"
    :show="true"
    :title="t('workbench.chat.approvalDelegatedTitle')"
    width="reading"
    @close="runtime.decideApproval(activeDelegatedEdit, false)"
  >
    <p class="break-all text-sm">
      子任务「{{ activeDelegatedEdit.delegatedEdit.childLabel }}」拟修改 {{ activeDelegatedEdit.delegatedEdit.file }}。
    </p>
    <p class="break-all text-sm">原文件版本 <code>{{ activeDelegatedEdit.delegatedEdit.versionId }}</code></p>
    <pre class="my-3 max-h-[45vh] overflow-auto whitespace-pre-wrap break-all rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800">{{ activeDelegatedEdit.delegatedEdit.patch }}</pre>
    <div class="flex justify-end gap-2">
      <button type="button" class="btn btn-secondary" @click="runtime.decideApproval(activeDelegatedEdit, false)">
        {{ t('workbench.chat.approvalReject') }}
      </button>
      <button type="button" class="btn btn-primary" @click="runtime.decideApproval(activeDelegatedEdit, true)">
        合并补丁
      </button>
    </div>
  </BaseDialog>

  <!-- 本机目录写回授权弹窗 -->
  <BaseDialog
    v-if="active && runtime.directoryApproval"
    :show="true"
    :title="t('workbench.chat.approvalDirectoryTitle')"
    width="reading"
    @close="runtime.decideDirectoryApproval(runtime.directoryApproval.id, false)"
  >
    <p class="break-all text-sm">{{ runtime.directoryApproval.directory }}/{{ runtime.directoryApproval.path }}</p>
    <pre class="my-3 max-h-[50vh] overflow-auto whitespace-pre-wrap break-all rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800">{{ runtime.directoryApproval.patch }}</pre>
    <div class="flex justify-end gap-2">
      <button type="button" class="btn btn-secondary" @click="runtime.decideDirectoryApproval(runtime.directoryApproval.id, false)">
        {{ t('workbench.chat.approvalReject') }}
      </button>
      <button type="button" class="btn btn-primary" @click="runtime.decideDirectoryApproval(runtime.directoryApproval.id, true)">
        写回文件
      </button>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useNativeWorkbenchStore } from '@/stores/nativeWorkbench'

const props = defineProps<{ active: boolean }>()
const { t } = useI18n()
const runtime = useNativeWorkbenchStore()

const resourceApprovals = computed(() =>
  props.active ? runtime.approvals.filter(item => item.uri !== undefined) : [],
)
const activeMCPApproval = computed(() =>
  props.active ? runtime.approvals.find(item => item.connector) : undefined,
)
const activeDelegatedEdit = computed(() =>
  props.active ? runtime.approvals.find(item => item.delegatedEdit) : undefined,
)
</script>

<style scoped>
.native-approval-bar {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  min-height: 44px;
  padding: 6px clamp(14px, 2.5vw, 28px);
  border-bottom: 1px solid var(--bc-border);
  background: var(--bc-fill);
  font-size: 13px;
}

.native-approval-actions {
  display: flex;
  flex: none;
  align-items: center;
  gap: 4px;
}
</style>
