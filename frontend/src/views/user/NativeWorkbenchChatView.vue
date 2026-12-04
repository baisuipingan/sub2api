<template>
  <WorkbenchChatLayout :files-enabled="status?.files_enabled" @new-conversation="newConversation">
    <template #history="{ close }">
      <WorkbenchConversationHistory :sessions="sessions" :current-id="sessionId" :more="moreSessions" :loading="listLoading" parent-syncs-projects
        :running-id="runtime.busy ? runtime.sessionId : undefined" @navigate="close" @load-more="loadConversationList(true)">
        <template #actions="{ session }">
          <WorkbenchSessionMenu :session="session" v-bind="sessionMenuOptions(session.id)" row @navigate="close" />
        </template>
      </WorkbenchConversationHistory>
    </template>

    <div class="bs-chat native-workbench">
      <div v-if="loading" class="bs-chat-startup" role="status">正在打开工作区…</div>
      <div v-else-if="startupError" class="bs-chat-startup">
        <p role="alert">{{ startupError }}</p>
        <button type="button" class="bs-chat-text-button" @click="initialize">重新加载</button>
      </div>
      <template v-else>
        <header class="bs-chat-header native-header">
          <div class="native-title">
            <h1 v-if="currentSession || projectDetails" :title="currentSession?.title || projectDetails?.name">{{ currentSession?.title || projectDetails?.name }}</h1>
            <span v-if="currentSession?.archived">已归档</span>
            <RouterLink v-if="currentSession && projectDetails" :to="workbenchProjectRoute(projectDetails.id)" class="bs-chat-text-button">
              {{ projectDetails.name }}
            </RouterLink>
            <span v-if="currentSession" role="status">{{ conversationSyncLabel }}</span>
          </div>
          <div class="native-header-actions">
            <WorkbenchSessionMenu v-if="currentSession" :session="currentSession" v-bind="sessionMenuOptions(currentSession.id)" />
            <button v-if="projectDetails" ref="projectFileToggle" type="button" class="bs-chat-text-button native-file-toggle"
              aria-label="项目文件" title="项目文件" :aria-expanded="projectFilesOpen" :aria-controls="projectFilesOpen ? projectFilesPanelId : undefined"
              @click="projectFilesOpen ? closeProjectFiles() : openProjectFiles()">
              <Icon name="folder" size="sm" /><span class="native-file-toggle-label">项目文件</span>
            </button>
            <button ref="fileToggle" type="button" class="bs-chat-text-button native-file-toggle" aria-label="对话文件" title="对话文件" :aria-expanded="filesOpen" :aria-controls="filesOpen ? filePanelId : undefined" @click="filesOpen ? closeFiles() : openFiles()">
              <Icon name="document" size="sm" /><span class="native-file-toggle-label">对话文件</span><span v-if="conversationFileCount" class="bs-chat-file-count">{{ conversationFileCount }}</span>
            </button>
          </div>
        </header>
        <div v-for="approval in active ? runtime.approvals.filter(item => item.uri !== undefined) : []" :key="approval.itemId" class="native-header" role="group" aria-label="读取资源授权">
          <span class="break-all">允许读取已连接资源 {{ approval.uri }}？</span>
          <button type="button" class="bs-chat-text-button" @click="runtime.decideApproval(approval, false)">拒绝</button>
          <button type="button" class="bs-chat-text-button" @click="runtime.decideApproval(approval, true)">允许本次</button>
        </div>
        <BaseDialog v-if="activeMCPApproval?.connector" :show="true" title="外部工具授权" width="reading"
          @close="runtime.decideApproval(activeMCPApproval, false)">
          <p class="break-all text-sm">允许向 {{ activeMCPApproval.connector.endpoint }} 提交 {{ activeMCPApproval.connector.name }} 这次调用？</p>
          <pre class="my-3 max-h-[45vh] overflow-auto whitespace-pre-wrap break-all rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800">{{ activeMCPApproval.connector.arguments }}</pre>
          <div class="flex justify-end gap-2">
            <button type="button" class="btn btn-secondary" @click="runtime.decideApproval(activeMCPApproval, false)">拒绝</button>
            <button type="button" class="btn btn-primary" @click="runtime.decideApproval(activeMCPApproval, true)">允许本次</button>
          </div>
        </BaseDialog>
        <BaseDialog v-if="activeDelegatedEdit?.delegatedEdit" :show="true" title="确认合并子任务补丁" width="reading"
          @close="runtime.decideApproval(activeDelegatedEdit, false)">
          <p class="break-all text-sm">子任务「{{ activeDelegatedEdit.delegatedEdit.childLabel }}」拟修改 {{ activeDelegatedEdit.delegatedEdit.file }}。</p>
          <p class="break-all text-sm">原文件版本 <code>{{ activeDelegatedEdit.delegatedEdit.versionId }}</code></p>
          <pre class="my-3 max-h-[45vh] overflow-auto whitespace-pre-wrap break-all rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800">{{ activeDelegatedEdit.delegatedEdit.patch }}</pre>
          <div class="flex justify-end gap-2">
            <button type="button" class="btn btn-secondary" @click="runtime.decideApproval(activeDelegatedEdit, false)">拒绝</button>
            <button type="button" class="btn btn-primary" @click="runtime.decideApproval(activeDelegatedEdit, true)">合并补丁</button>
          </div>
        </BaseDialog>
        <NativeDirectoryDialog v-if="directoryOpen && !activeProjectId && auth.user?.id" :show="directoryOpen" :user-id="auth.user.id"
          :session-id="sessionId" :busy="active" @close="directoryOpen = false" />
        <BaseDialog v-if="active && runtime.directoryApproval" :show="true" title="确认写回本机文件" width="reading"
          @close="runtime.decideDirectoryApproval(runtime.directoryApproval.id, false)">
          <p class="break-all text-sm">{{ runtime.directoryApproval.directory }}/{{ runtime.directoryApproval.path }}</p>
          <pre class="my-3 max-h-[50vh] overflow-auto whitespace-pre-wrap break-all rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800">{{ runtime.directoryApproval.patch }}</pre>
          <div class="flex justify-end gap-2">
            <button type="button" class="btn btn-secondary" @click="runtime.decideDirectoryApproval(runtime.directoryApproval.id, false)">拒绝</button>
            <button type="button" class="btn btn-primary" @click="runtime.decideDirectoryApproval(runtime.directoryApproval.id, true)">写回文件</button>
          </div>
        </BaseDialog>

        <div class="native-body">
          <div class="bs-chat-column native-conversation" :class="{ 'native-landing': landing }" :inert="(filesOpen && (compactFiles || previewExpanded)) || (projectFilesOpen && compactFiles)">
            <div v-if="!landing" ref="scroll" class="bs-chat-message-scroll" @scroll.passive="onScroll">
              <div class="bs-chat-content">
                <button v-if="earlierAvailable" type="button" class="bs-chat-text-button" :disabled="earlierLoading || active" @click="loadEarlier">加载更早的消息</button>
                <section v-for="(turn, turnIndex) in turnViews" :key="turn.viewKey" class="native-turn"
                  :class="{ 'native-turn-deferred': turnViews.length >= 24 && turnIndex < turnViews.length - 4 }">
                  <div v-for="(part, index) in turn.parts" :key="part.id" class="native-turn-part">
                    <NativeUserMessage :text="userText(part.user)" :timestamp="part.user.timestamp">
                      <div v-if="index === 0 && turn.attachments.length" class="bs-chat-user-files">
                        <button v-for="file in turn.attachments" :key="file.versionId" type="button" :title="file.name" :disabled="revokedFileIds.has(file.versionId)" @click="showVersion(file.versionId)">
                          <Icon name="document" size="sm" /><span>{{ file.name }}{{ revokedFileIds.has(file.versionId) ? ' · 已彻底删除' : '' }}</span>
                        </button>
                      </div>
                    </NativeUserMessage>

                    <div v-if="index === 0 && turn.loadedSkills?.length" class="native-loaded-skills" aria-label="本轮加载的技能">
                      <Icon name="cube" size="sm" aria-hidden="true" />
                      <span>已加载技能</span>
                      <code v-for="skill in turn.loadedSkills" :key="skill.pluginId + '/' + skill.name" :title="skill.pluginId + '/' + skill.name">${{ skill.name }}</code>
                    </div>

                    <TurnProcess
                      v-if="part.running || part.process.length || part.text || part.files.length || part.citations.length || part.elapsedMs !== undefined || part.canBranch"
                      class="native-turn-response"
                      :has-process="part.process.length > 0"
                      :running="part.running"
                      :started-at="part.running ? turn.user.timestamp || runtime.startedAt : undefined"
                      :elapsed-ms="part.elapsedMs"
                      :progress-label="liveProgressLabel"
                    >
                      <template #process>
                        <template v-for="block in part.process" :key="block.id">
                          <NativeTurnActivity v-if="block.kind === 'activity'" :items="block.items" :previewable-file-ids="previewableFileIds"
                            :can-stop-child="part.running && !!turn.runId && runtime.phase?.kind !== 'stopping'"
                            @stop-child="turn.runId && runtime.stopChild(turn.runId, $event)"
                            :local-patch-file-ids="localPatchFileIds" :load-patch-diff="loadPatchDiff" @preview="showVersion($event)" />
                          <div v-else class="bs-chat-step-commentary">
                            <ChatMarkdown :content="block.text" :files="fileLinks" @preview="showVersion($event.version_id)" />
                          </div>
                        </template>
                      </template>
                      <template #live>
                        <ol v-if="part.running && turn.plan?.length" aria-label="任务计划" class="bs-chat-step-commentary">
                          <li v-for="(item, step) in turn.plan" :key="step">{{ item.description }}
                            <span> · {{ item.status === 'completed' ? '完成' : item.status === 'in_progress' ? '进行中' : '待做' }}</span>
                          </li>
                        </ol>
                        <ChatMarkdown v-if="runtime.commentary" class="bs-chat-step-commentary" :content="runtime.commentary" :files="fileLinks" @preview="showVersion($event.version_id)" />
                      </template>
                      <ResultSection
                        v-if="part.text || part.files.length || (part.running && runtime.output)"
                        class="bs-chat-assistant-message native-message"
                        :text="part.running && runtime.output ? [part.text, runtime.output].filter(Boolean).join('\n\n') : part.text"
                        :files="part.files"
                        :linked-files="fileLinks"
                        :citations="part.running ? undefined : part.citations"
                        @preview="showVersion($event.version_id)"
                        @download="downloadById($event.version_id)"
                        @reference="replyActions.get(part.id)?.showReference($event.id)"
                      />
                      <NativeReplyActions
                        v-if="!part.running && (part.text || part.citations.length || part.canBranch)"
                        :ref="instance => assignReplyActions(part.id, instance)"
                        :text="part.text"
                        :timestamp="part.timestamp"
                        :title="currentSession?.title || '对话'"
                        :citations="part.citations"
                        :can-branch="part.canBranch"
                        :branch-disabled="active || pending || checkingSession"
                        @branch="turn.runId && forkConversation(turn.runId)"
                      />
                    </TurnProcess>
                  </div>
                </section>
                <TurnProcess v-if="active && !hasLiveTurn" :has-process="false" running :started-at="runtime.startedAt" :progress-label="liveProgressLabel" />
                <p v-if="checkpoint?.status === 'partial'" class="native-subtle">这轮保留了已完成的内容。你可以继续追问。</p>
                <p v-else-if="checkpoint?.status === 'stopped' && !checkpoint.stopRequested" class="native-subtle">已停止这轮任务。</p>
                <div v-if="!active && resumable" class="native-resume">
                  <p>{{ checkpoint?.stopRequested ? '远端停止状态待确认。' : pausedGoalTurn
                    ? '当前目标已暂停，可从对话框上方恢复。' : '有一条未完成的任务。可以从本机检查点继续。' }}</p>
                  <div class="native-actions">
                    <button v-if="checkpoint?.stopRequested" type="button" class="btn btn-primary btn-sm" :disabled="pending || runtime.busy" @click="resume(true)">确认停止状态</button>
                    <template v-else>
                      <button v-if="!pausedGoalTurn" type="button" class="btn btn-primary btn-sm" :disabled="pending || runtime.busy" @click="resume()">继续任务</button>
                      <button type="button" class="btn btn-secondary btn-sm" :disabled="pending || runtime.busy" @click="resume(true)">结束这轮</button>
                    </template>
                  </div>
                </div>
              </div>
            </div>

            <div class="bs-chat-composer-seat native-composer-seat">
              <button v-if="!landing && !follow" type="button" class="bs-chat-return-bottom" @click="returnToBottom">
                <Icon name="arrowDown" size="sm" />回到底部
              </button>
              <div v-if="landing" class="bs-chat-welcome native-welcome">
                <img :src="siteLogo" alt="" class="bs-chat-hero-mark" width="44" height="44" />
                <h2>今天想做什么？</h2>
                <p v-if="draftProjectUnavailable" class="native-subtle" role="status">
                  此项目在当前浏览器不可用。<RouterLink :to="sessionRoute()" class="underline underline-offset-2">打开新对话</RouterLink>
                </p>
              </div>
              <div v-if="runtime.recoverableSteering.has(sessionId)" class="native-actions native-steering">
                <button type="button" class="bs-chat-text-button" @click="restoreSteeringDraft">恢复未发送的补充</button>
              </div>
              <p v-if="standaloneAgent && !model" class="native-subtle mb-2">
                请先<RouterLink class="underline underline-offset-2" to="/workbench/model-settings">配置真实模型</RouterLink>再发送消息。
              </p>
              <NativeGoalControls v-if="goal" ref="goalControls" :key="sessionId"
                :goal="goal" :locked="runtime.busy || pending || checkingSession"
                :own-run="goalRunning" :incomplete-turn="resumable"
                :can-continue="canContinueGoal"
                :change="changeGoal" :run="continueGoal" />
              <ChatComposer
                ref="composer"
                v-model="draft"
                v-model:model="modelId"
                v-model:effort="effort"
                v-model:web-search="webSearch"
                :models="models"
                :attachments="attachments"
                :busy="active"
                :disabled="!active && (pending || resumable || runtime.busy || checkingSession || draftProjectUnavailable)"
                :steering-pending="runtime.steeringPending"
                :steering-disabled="!runtime.checkpoint?.runId || runtime.phase?.kind === 'stopping' || draft.trim().length > 16_000"
                :commands="composerCommands"
                :placeholder-override="draftGoal ? '描述要持续推进的目标，可另起一行填写「验收条件：…」' : undefined"
                :search-enabled="searchEnabled"
                :search-unavailable-reason="searchUnavailableReason"
                :search-price-per1000-usd="status?.search_price_per_1000_usd"
                :uploads-enabled="Boolean(model?.supports_tools)"
                :resources-enabled="Boolean(model?.supports_tools && status?.files_enabled)"
                :preparing-attachments="preparingAttachments"
                :max-files="maxFiles"
                :attachment-extensions="extensions"
                :attachment-availability="attachmentUnavailableReason"
                :error="errorMessage"
                @send="submit"
                @steer="steer"
                @command="selectComposerCommand"
                @stop="runtime.stop"
                @files="stageFiles"
                @select-resources="stageAccountFiles"
                @remove-attachment="removeAttachment"
              >
                <template v-if="draftGoal" #mode>
                  <button type="button" class="bs-chat-text-button native-goal-mode" aria-label="退出目标模式" title="退出目标模式"
                    :disabled="pending || active" @click="leaveGoalMode">
                    <Icon name="target" size="sm" aria-hidden="true" />目标<Icon name="x" size="xs" aria-hidden="true" />
                  </button>
                </template>
              </ChatComposer>
            </div>
          </div>

          <ProjectFilesDrawer v-if="projectFilesOpen && projectDetails && workspace" :id="projectFilesPanelId"
            class="native-files native-project-files" :project="projectDetails" :workspace="workspace"
            :sync="projectSync" :can-enable-sync="status?.files_enabled === true" @close="closeProjectFiles" />
          <aside
            v-if="filesOpen"
            :id="filePanelId"
            class="native-files"
            :class="{ 'native-files-previewing': previewVersionId, 'native-files-expanded': previewExpanded }"
            aria-label="对话文件"
            @keydown.esc.stop="onFilePanelEscape"
          >
            <header class="native-file-header">
              <div v-if="previewVersionId" class="native-file-heading">
                <button ref="previewBack" type="button" class="bs-chat-icon" aria-label="返回文件列表" title="返回文件列表" @click="backToFiles">
                  <Icon name="arrowLeft" size="sm" />
                </button>
                <h2 :title="previewName">{{ previewName || '文件预览' }}</h2>
              </div>
              <h2 v-else>对话文件</h2>
              <div class="native-file-header-actions">
                <button v-if="previewVersionId && !compactFiles" ref="previewResize" type="button" class="bs-chat-text-button native-preview-resize" @click="previewExpanded = !previewExpanded">
                  <Icon :name="previewExpanded ? 'arrowRight' : 'arrowsUpDown'" size="sm" :class="{ 'native-expand-icon': !previewExpanded }" />
                  {{ previewExpanded ? '恢复分栏' : '扩大预览' }}
                </button>
                <button ref="fileClose" type="button" class="bs-chat-icon" aria-label="关闭文件面板" title="关闭文件面板" @click="closeFiles"><Icon name="x" size="sm" /></button>
              </div>
            </header>
            <div v-if="previewVersionId" class="native-file-preview">
              <div v-if="filePreview" class="native-actions native-preview-actions">
                <button type="button" class="bs-chat-text-button" @click="downloadVersion(filePreview)">下载</button>
                <button v-if="previewParentId" type="button" class="bs-chat-text-button" :aria-pressed="diffOpen" @click="toggleFileDiff">
                  {{ diffOpen ? '返回预览' : '查看差异' }}
                </button>
                <button v-if="(status?.uploads_enabled || standaloneAgent) && localDraftIds.has(filePreview.id) && !filePreview.cloud && (!standaloneAgent || !filePreview.inLibrary)" type="button" class="bs-chat-text-button" :disabled="!!savingDraft" @click="saveDraft(filePreview)">{{ savingDraft === filePreview.id ? '正在保存…' : '保存到我的文件' }}</button>
                <span class="native-subtle">{{ fileSyncLabel(filePreview.id) }}</span>
                <button v-if="deliveryFailures[filePreview.id]" type="button" class="bs-chat-text-button" :disabled="retryingSync" @click="retrySync">重试上传</button>
              </div>
              <div class="native-preview-content">
                <template v-if="diffOpen">
                  <NativeFileDiff v-if="fileDiff" :diff="fileDiff" />
                  <p v-else-if="diffError" class="bs-chat-small-error native-file-error" role="alert">{{ diffError }}</p>
                  <p v-else class="native-subtle native-preview-note" role="status">正在比较两个文件版本…</p>
                </template>
                <iframe v-else-if="previewMarkup" class="native-preview-document" title="Word 阅读预览" sandbox="" :srcdoc="previewMarkup" />
                <HtmlPreview v-else-if="previewHTML" :html="previewHTML" :title="previewName" />
                <div v-else-if="previewImage" class="native-preview-image"><img :src="previewImage" :alt="previewName" /></div>
                <pre v-else-if="previewText" class="native-preview-text">{{ previewText }}</pre>
                <p v-else-if="!fileError" class="native-subtle native-preview-note" role="status">{{ previewNote }}</p>
              </div>
            </div>
            <div v-show="!previewVersionId" class="native-file-lists">
              <p v-if="!conversationFileCount && !localDrafts.length" class="native-subtle">发送的附件与生成的成果会显示在这里。</p>
              <section v-for="group in conversationFileGroups" :key="group.title">
                <h3>{{ group.title }}</h3>
                <div v-for="file in group.files" :key="file.version_id" class="native-file-row">
                  <button type="button" class="native-file-button" :title="file.name" :disabled="revokedFileIds.has(file.version_id)" @click="showVersion(file.version_id)">{{ file.name }}</button>
                  <span class="native-subtle">{{ fileSyncLabel(file.version_id) }}</span>
                  <button v-if="deliveryFailures[file.version_id] && !file.revoked" type="button" class="bs-chat-text-button native-file-failed" :title="deliveryFailures[file.version_id]" :aria-label="`重试上传 ${file.name}`" :disabled="retryingSync" @click="retrySync">重试</button>
                </div>
              </section>
              <details v-if="localDrafts.length" class="native-local-drafts">
                <summary>本机草稿 <span class="native-subtle">{{ localDrafts.length }}</span></summary>
                <div v-for="file in localDrafts" :key="file.id" class="native-file-row">
                  <button type="button" class="native-file-button" :title="file.name" @click="showVersion(file.id)">{{ file.name }}</button>
                </div>
              </details>
            </div>
            <p v-if="fileError" class="bs-chat-small-error native-file-error" role="alert">{{ fileError }}</p>
          </aside>
        </div>
      </template>
    </div>

    <BaseDialog :show="deleteOpen" title="删除对话" width="narrow" @close="cancelDelete">
      <div class="space-y-3 text-sm">
        <p>将删除这条对话及本机草稿。使用记录和费用记录会保留。</p>
        <p v-if="deletePreviewLoading" class="native-subtle" role="status">正在检查文件引用…</p>
        <label v-else-if="exclusiveFiles !== 0" class="flex items-center gap-2">
          <input v-model="keepFiles" type="checkbox" :disabled="pending" />
          {{ standaloneAgent ? '在「我的文件」中保留此对话的文件' : exclusiveFiles === undefined ? '在「我的文件」中保留此对话已上传的文件' : `在「我的文件」中保留这 ${exclusiveFiles} 个仅由本对话使用的文件` }}
        </label>
        <p v-if="deleteError" class="bs-chat-small-error" role="alert">{{ deleteError }}</p>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-secondary" :disabled="pending" @click="cancelDelete">取消</button>
          <button type="button" class="btn btn-danger" :disabled="pending || deletePreviewLoading" @click="removeConversation">{{ pending ? '正在删除…' : '删除' }}</button>
        </div>
      </template>
    </BaseDialog>
    <ChatExportDialog v-if="chatExportOpen" :show="chatExportOpen" :title="currentSession?.title" :messages="exportMessages" @close="chatExportOpen = false" />
    <BaseDialog :show="renameOpen" title="重命名对话" @close="renameOpen = false">
      <form class="native-actions" @submit.prevent="renameConversation">
        <input v-model="newTitle" class="input" maxlength="100" aria-label="对话名称" required />
        <button type="submit" class="btn btn-primary btn-sm" :disabled="pending || !newTitle.trim()">保存</button>
      </form>
    </BaseDialog>
  </WorkbenchChatLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, toRaw, useId, watch, type ComponentPublicInstance } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { useMediaQuery } from '@vueuse/core'
import { refreshAuthTokens } from '@/api/tokenRefresh'
import { workbenchChatApi, type AccountFile } from '@/api/workbenchChat'
import WorkbenchChatLayout from '@/components/layout/WorkbenchChatLayout.vue'
import WorkbenchConversationHistory from '@/components/layout/WorkbenchConversationHistory.vue'
import { forgetWorkbenchConversation, workbenchConversationRoute as sessionRoute, workbenchProjectRoute } from '@/router/workbenchConversation'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import ChatComposer from '@/components/workbench/chat/ChatComposer.vue'
import type { ComposerCommand } from '@/components/workbench/chat/composerCommands'
import ChatMarkdown from '@/components/workbench/chat/ChatMarkdown.vue'
import HtmlPreview from '@/components/workbench/chat/HtmlPreview.vue'
import NativeFileDiff from '@/components/workbench/chat/NativeFileDiff.vue'
import ProjectFilesDrawer from '@/components/workbench/chat/ProjectFilesDrawer.vue'
import { assertFileDiffSize, compareFileVersions, isFileDiffText, type FileDiffResult } from '@/components/workbench/chat/fileDiff'
import ChatExportDialog from '@/components/workbench/chat/ChatExportDialog.vue'
import ResultSection from '@/components/workbench/chat/ResultSection.vue'
import NativeTurnActivity from '@/components/workbench/chat/NativeTurnActivity.vue'
import NativeReplyActions from '@/components/workbench/chat/NativeReplyActions.vue'
import NativeUserMessage from '@/components/workbench/chat/NativeUserMessage.vue'
import TurnProcess from '@/components/workbench/chat/TurnProcess.vue'
import { useAppStore, useAuthStore } from '@/stores'
import { useNativeWorkbenchStore } from '@/stores/nativeWorkbench'
import { chatError } from '@/utils/workbenchChatError'
import { isWorkbenchHTML, maxWorkbenchHTMLPreviewBytes } from '@/utils/workbenchHTML'
import { sanitizeUrl } from '@/utils/url'
import { acceptsChatAttachment, type ChatArtifact, type ChatCitation, type ChatMessage, type ChatModel, type ChatResource, type ChatStatus } from '@/types/workbenchChat'
import { deleteModelOperation } from '@/workbench-native/modelTransport'
import { activityReferences, nativeSegmentAnswer, projectCheckpoint, splitNativeTurn, type NativePatchFileChange,
  type NativePresentedCheckPoint, type NativePresentedTurn } from '@/workbench-native/presentation'
import type { NativeCheckPoint, NativeRunPolicy, NativeRunInput } from '@/workbench-native/protocol'
import { imageInputEnabled, maxWorkbenchImageCount } from '@/workbench-native/images'
import { openNativeWorkspace, type NativeFileVersion, type NativeSession, type NativeWorkspace, type NativeWorkspaceProject } from '@/workbench-native/workspace'
import { assertWorkbenchAccountToken, createNativeCloudFiles, createWorkbenchAccountRequest, type NativeCloudResource } from '@/workbench-native/workspace/cloud'
import { createNativeConversationSync, selectedConversationTurns, syncTurnPresentation, type NativeConversationFile, type NativeConversationSyncStatus } from '@/workbench-native/workspace/conversationSync'
import { createNativeDeliveries } from '@/workbench-native/workspace/deliveries'
import { createNativeProjectCloudSync, type NativeProjectCloudSync } from '@/workbench-native/workspace/projectCloudSync'
import WorkbenchSessionMenu from '@/components/workbench/chat/WorkbenchSessionMenu.vue'
import NativeGoalControls from '@/components/workbench/chat/NativeGoalControls.vue'
import { goalTextLimit, type NativeGoalChange, type NativeGoalRef, type NativeWorkspaceGoal } from '@/workbench-native/workspace/goal'
import { requestedSessionAction } from '@/workbench-native/sessionActions'
import { preserveNativeSkillDraft, takeNativeSkillDraft, type NativeSkillDraftAttachment } from '@/workbench-native/skillDraft'
import { selectNativeExtensions } from '@/workbench-native/extensions/catalog'
import { getNativeExtensionPolicy, nativeGrantAllowed, type NativeExtensionPolicy } from '@/workbench-native/extensions/policy'
import NativeDirectoryDialog from '@/components/workbench/chat/NativeDirectoryDialog.vue'
import type { NativeConversationChange } from '@/workbench-native/workspace/conversationRecord'
import { standaloneAgent } from '@/standalone-agent/mode'
import { workbenchTextExtensions } from '@/utils/workbenchTextFiles'
import '@/components/workbench/chat/chat.css'

const app = useAppStore()
const auth = useAuthStore()
const runtime = useNativeWorkbenchStore()
const route = useRoute()
const router = useRouter()
const workspace = shallowRef<NativeWorkspace>()
const projectSync = shallowRef<NativeProjectCloudSync>()
const conversationSync = shallowRef<ReturnType<typeof createNativeConversationSync>>()
const deliveries = shallowRef<ReturnType<typeof createNativeDeliveries>>()
const status = shallowRef<ChatStatus>()
const sessions = ref<NativeSession[]>([])
const models = ref<ChatModel[]>([])
const modelId = ref('')
const effort = ref('')
const searchPreference = ref(true)
const directoryOpen = ref(false)
const explicitSearchPreference = ref(false)
const conversationSearchPreference = ref<boolean>()
const loading = ref(true)
const pending = ref(false)
const startupError = ref('')
const actionError = ref('')
const composer = ref<InstanceType<typeof ChatComposer>>()
const goalControls = ref<InstanceType<typeof NativeGoalControls>>()
const draftGoal = shallowRef<{ current?: NativeGoalRef }>()
const extensionPolicy = shallowRef<NativeExtensionPolicy>()
const extensionCatalogRevision = ref(0)
const draft = ref('')
const sessionFiles = ref<NativeFileVersion[]>([])
const staged = shallowRef(new Map<string, NativeSkillDraftAttachment>())
const preparingAttachments = ref(false)
const savingDraft = ref('')
const diskCheckpoint = shallowRef<NativePresentedCheckPoint>()
const goal = shallowRef<NativeWorkspaceGoal>()
let autoGoalTimer: ReturnType<typeof setTimeout> | undefined
let autoGoalSession = ''
const localForkableTurns = shallowRef(new Set<string>())
const filesOpen = ref(false)
const projectFilesOpen = ref(false)
const compactFiles = useMediaQuery('(max-width: 820px)')
const filePanelId = useId()
const projectFilesPanelId = useId()
const fileToggle = ref<HTMLButtonElement>()
const projectFileToggle = ref<HTMLButtonElement>()
const fileClose = ref<HTMLButtonElement>()
const previewBack = ref<HTMLButtonElement>()
const previewResize = ref<HTMLButtonElement>()
const previewVersionId = ref('')
const previewExpanded = ref(false)
const filePreview = shallowRef<NativeFileVersion>()
const previewMarkup = ref('')
const previewHTML = ref('')
const previewText = ref('')
const previewImage = ref('')
const previewNote = ref('')
const fileError = ref('')
const diffOpen = ref(false)
const fileDiff = shallowRef<FileDiffResult>()
const diffError = ref('')
const deleteOpen = ref(false)
const keepFiles = ref(false)
const exclusiveFiles = ref<number>()
const deletePreviewLoading = ref(false)
const deleteError = ref('')
const renameOpen = ref(false)
const chatExportOpen = ref(false)
const replyActions = new Map<string, InstanceType<typeof NativeReplyActions>>()
const newTitle = ref('')
const deliveryFailures = shallowRef<Record<string, string>>({})
const retryingSync = ref(false)
const uploadInProgress = ref(false)
const conversationSyncStates = ref<Record<string, NativeConversationSyncStatus>>({})
const cloudConversationFiles = shallowRef<NativeConversationFile[]>([])
const conversationChanges = shallowRef<NativeConversationChange[]>([])
const moreSessions = ref(false)
const listLoading = ref(false)
const earlierAvailable = ref(false)
const earlierLoading = ref(false)
const checkingSession = ref(false)
const deliveryError = ref('')
const scroll = ref<HTMLElement>()
const follow = ref(true)
let refreshNumber = 0
let refreshProjectNumber = 0
let accountScope: AbortController | undefined
let previewScope: AbortController | undefined
let diffScope: AbortController | undefined
let filePanelTrigger: HTMLElement | undefined
let previewTrigger: HTMLElement | undefined
let unobserve: (() => void) | undefined
let initializeRevision = 0
let selectionScope: AbortController | undefined

const sessionId = computed(() => typeof route.params.conversationId === 'string' ? route.params.conversationId : '')
const currentSession = computed(() => sessions.value.find(s => s.id === sessionId.value))
const draftProjectId = computed(() => !sessionId.value && typeof route.query.project === 'string' ? route.query.project : undefined)
const activeProjectId = computed(() => currentSession.value?.projectId ?? draftProjectId.value)
const projectDetails = shallowRef<NativeWorkspaceProject>()
const checkedProjectId = ref<string>()
const draftProjectUnavailable = computed(() => !!draftProjectId.value &&
  checkedProjectId.value === draftProjectId.value && !projectDetails.value)
const committedTurnIds = computed(() => standaloneAgent ? localForkableTurns.value : new Set(conversationChanges.value.flatMap(change => change.kind === 'turn' ? [change.turn.id] : [])))
const conversationSyncStatus = computed(() => conversationSyncStates.value[sessionId.value] ?? 'local_only')
const canArchive = computed(() => standaloneAgent || conversationSyncStatus.value === 'synced')
const canRetrySync = computed(() => conversationSyncStatus.value === 'pending' || conversationSyncStatus.value === 'offline' ||
  !!deliveryError.value || Object.keys(deliveryFailures.value).length > 0 ||
  cloudConversationFiles.value.some(file => file.state === 'pending' && sessionFiles.value.some(local => local.id === file.version_id)))
const conversationSyncLabel = computed(() => {
  if (standaloneAgent) return '保存在此浏览器'
  if (checkingSession.value) return '正在检查同步…'
  if (retryingSync.value) return '正在重试同步…'
  if (deliveryError.value || Object.keys(deliveryFailures.value).length) return '文件上传失败'
  if (cloudConversationFiles.value.some(file => file.state === 'pending')) return uploadInProgress.value ? '正在上传文件…' : '文件待上传'
  switch (conversationSyncStatus.value) {
    case 'synced': return '已同步到账号'
    case 'pending': return '本机已保存，待同步'
    case 'offline': return '尚未检查云端更新'
    default: return '暂存于本机'
  }
})
const active = computed(() => runtime.busy && runtime.sessionId === sessionId.value)
const activeMCPApproval = computed(() => active.value ? runtime.approvals.find(item => item.connector) : undefined)
const activeDelegatedEdit = computed(() => active.value ? runtime.approvals.find(item => item.delegatedEdit) : undefined)
const landing = computed(() => !currentSession.value && !active.value)
const siteLogo = computed(() => sanitizeUrl(app.siteLogo || '', { allowRelative: true, allowDataUrl: true }) || '/logo.svg')
const checkpoint = computed(() => active.value && runtime.checkpoint ? runtime.checkpoint : diskCheckpoint.value)
const resumable = computed(() => !active.value && (checkpoint.value?.stopRequested || checkpoint.value?.status === 'running' || checkpoint.value?.status === 'interrupted'))
const goalRunning = computed(() => active.value && !!goal.value?.lastRunId && goal.value.lastRunId === runtime.checkpoint?.runId)
const pausedGoalTurn = computed(() => goal.value?.status === 'paused' && goal.value.lastRunId === checkpoint.value?.runId)
const turns = computed(() => syncTurnPresentation(active.value && runtime.checkpoint ? runtime.turns : diskCheckpoint.value?.turns ?? [], conversationChanges.value))
const hasLiveTurn = computed(() => active.value && !!runtime.checkpoint && turns.value.at(-1)?.runId === runtime.checkpoint.runId)
const turnViews = computed(() => {
  const legacyTurnsAt = new Map<number, number>()
  return turns.value.map((turn, index, all) => {
    const segments = splitNativeTurn(turn)
    const last = segments.length - 1
    const deliverySegment = new Map<string, number>()
    for (const [segmentIndex, segment] of segments.entries()) {
      for (const item of segment.items) {
        if (item.kind !== 'tool') continue
        for (const id of item.deliveredVersionIds ?? []) deliverySegment.set(id, segmentIndex)
      }
    }
    const files = turnArtifacts(turn)
    const legacyIndex = legacyTurnsAt.get(turn.user.timestamp) ?? 0
    if (!turn.runId) legacyTurnsAt.set(turn.user.timestamp, legacyIndex + 1)
    return {
      ...turn,
      // Legacy snapshots omit run IDs. Keep mounted turns stable when an
      // earlier page changes message indexes.
      viewKey: turn.runId ?? `legacy-${turn.user.timestamp}-${legacyIndex}`,
      parts: segments.map((segment, segmentIndex) => {
        const isLast = segmentIndex === last
        const partFiles = files.filter(file => (deliverySegment.get(file.version_id) ?? last) === segmentIndex)
        const sources = isLast ? turn.references : activityReferences(segment.items)
        const citations: ChatCitation[] = sources.map((source, sourceIndex) => ({
          id: `${segment.id}-${sourceIndex}`, url: source.url, title: source.title, excerpt: source.snippet,
        }))
        return {
          ...segment, ...nativeSegmentAnswer(segment.items),
          process: groupProcessItems(segment.items), files: partFiles, citations,
          running: isLast && hasLiveTurn.value && index === all.length - 1,
          elapsedMs: isLast ? turn.durationMs : undefined,
          canBranch: isLast && !!turn.runId && committedTurnIds.value.has(turn.runId),
        }
      }),
    }
  })
})
const liveProgressLabel = computed(() => {
  const phase = runtime.phase
  switch (phase?.kind) {
    case 'reasoning': return '模型正在推理…'
    case 'streaming-answer': return runtime.output || runtime.commentary ? undefined : '正在接收回答…'
    case 'preparing-tools': return '模型正在准备工具参数…'
    case 'preparing-file': return '模型正在编写文件内容…'
    case 'preparing-patch': return '模型正在生成文件补丁…'
    case 'executing-tools': return turns.value.at(-1)?.items.some(item => item.kind === 'tool' && item.state === 'running')
      ? undefined : '正在执行工具…'
    case 'processing-results': return '正在整理工具结果…'
    case 'finalizing': return '正在整理回答…'
    case 'stopping': return '正在停止任务…'
    case 'waiting-for-approval': return '等待你确认…'
    case 'reconnecting': return `正在接回模型响应… ${phase.attempt}/${phase.limit}`
    case 'retrying': return `正在重试模型调用… ${phase.attempt}/${phase.limit}`
    case 'waiting-for-capacity': return `模型忙，等待重试… ${phase.attempt}/${phase.limit}`
    default: return '正在等待模型响应…'
  }
})
const exportMessages = computed<ChatMessage[]>(() => turnViews.value.flatMap(turn => turn.parts.flatMap(part => {
  const user = { id: part.id + '-user', role: 'user' as const, content: userText(part.user), timestamp: part.user.timestamp }
  const answer = { id: part.id + '-answer', role: 'assistant' as const, content: { text: part.text, artifacts: part.files }, timestamp: part.timestamp }
  return [user, ...(part.text || part.files.length ? [answer] : [])].map(message => ({
    id: message.id, conversation_id: sessionId.value, run_id: turn.runId || turn.id,
    role: message.role, content: message.content, created_at: message.timestamp ? new Date(message.timestamp).toISOString() : '',
  }))
})).map((message, sequence) => ({ ...message, sequence })))
const latestBranchableTurnId = computed(() => turns.value.filter(turn =>
  turn.runId && committedTurnIds.value.has(turn.runId)).at(-1)?.runId)
function sessionMenuOptions(id: string) {
  if (id !== sessionId.value) return {}
  return {
    busy: pending.value || checkingSession.value,
    canBranch: !!latestBranchableTurnId.value,
    canArchive: canArchive.value,
    canExport: exportMessages.value.length > 0,
    canRetrySync: canRetrySync.value,
  }
}
const model = computed(() => models.value.find(m => m.id === modelId.value))
const composerCommands = computed<ComposerCommand[]>(() => {
  const commands: ComposerCommand[] = [{
    id: 'goal', label: '/goal', icon: 'target', aliases: ['目标', '目标模式'],
    description: goal.value && goal.value.status !== 'completed' ? '查看或管理当前目标' : '设置要持续推进的目标',
  }]
  const account = auth.user?.id
  const policy = extensionPolicy.value
  if (!account || !policy) return commands
  // A catalog edit in another tab can change which skills apply to this project.
  void extensionCatalogRevision.value
  try {
    const selection = selectNativeExtensions(account, sessionId.value || 'new-conversation', activeProjectId.value)
    for (const { packageId, skills, grant } of selection?.skills ?? []) {
      if (!nativeGrantAllowed(policy, grant)) continue
      for (const skill of skills) commands.push({
        id: `skill:${packageId}/${skill.name}`, label: `/${skill.name}`, aliases: ['skill', 'skills', '技能', `${packageId}/${skill.name}`],
        description: skill.description, icon: 'book', insertText: `$${packageId}/${skill.name}`,
      })
    }
  } catch { /* Keep goal commands available if the extension snapshot exceeds its limit. */ }
  return commands
})
const canContinueGoal = computed(() => !runtime.busy && !pending.value && !checkingSession.value &&
  !checkpoint.value?.stopRequested &&
  (resumable.value ? !!goal.value?.lastRunId && checkpoint.value?.runId === goal.value.lastRunId : !!model.value))
const errorMessage = computed(() => actionError.value || (runtime.sessionId === sessionId.value ? runtime.error : '') || checkpoint.value?.error || '')
const searchEnabled = computed(() => Boolean(status.value?.search_enabled && model.value?.supports_tools))
const searchUnavailableReason = computed(() => {
  if (!model.value) return ''
  if (!status.value?.search_enabled) return status.value?.search_allowed ? '工作台搜索供应商尚未就绪，请联系管理员。' : ''
  return model.value.supports_tools ? '' : '当前模型未确认支持工具调用，请更换模型。'
})
const searchPreferenceKey = computed(() => auth.user?.id ? `workbench-chat-search:${auth.user.id}` : '')
const webSearch = computed({
  get: () => searchEnabled.value && (explicitSearchPreference.value ? searchPreference.value : conversationSearchPreference.value ?? true),
  set(enabled: boolean) {
    searchPreference.value = enabled
    explicitSearchPreference.value = true
    if (!searchPreferenceKey.value) return
    try { localStorage.setItem(searchPreferenceKey.value, enabled ? 'on' : 'off') }
    catch { /* Keep the selection in memory when browser storage is unavailable. */ }
  },
})
const attachments = computed(() => [...staged.value.values()].map(item => item.resource))
const cloudFilesByVersion = computed(() => new Map(cloudConversationFiles.value.map(file => [file.version_id, file])))
const revokedFileIds = computed(() => new Set(cloudConversationFiles.value.filter(file => file.state === 'revoked').map(file => file.version_id)))
const localPatchFileIds = computed(() => new Set(sessionFiles.value
  .filter(file => !revokedFileIds.value.has(file.id) && !revokedFileIds.value.has(file.cloud?.versionId ?? ''))
  .map(file => file.id)))
const fileLinks = computed(() => {
  const files = new Map(cloudConversationFiles.value.map(file => [file.version_id, cloudFileResource(file)]))
  for (const file of sessionFiles.value) {
    if (!revokedFileIds.value.has(file.id) && !revokedFileIds.value.has(file.cloud?.versionId ?? '')) files.set(file.id, asResource(file))
  }
  return [...files.values()]
})
const previewableFileIds = computed(() => {
  const ids = new Set<string>()
  for (const file of cloudConversationFiles.value) {
    if (file.state === 'synced' && file.cloud_version_id) ids.add(file.version_id)
  }
  for (const file of sessionFiles.value) {
    if (!revokedFileIds.value.has(file.id) && !revokedFileIds.value.has(file.cloud?.versionId ?? '')) ids.add(file.id)
  }
  return ids
})
const previewName = computed(() => filePreview.value?.name ||
  fileLinks.value.find(file => file.version_id === previewVersionId.value)?.name || '')
const previewParentId = computed(() => {
  const file = filePreview.value
  if (!file || !isFileDiffText(file.name)) return ''
  const manifest = cloudFilesByVersion.value.get(file.id)
  const id = file.parentVersionId ?? manifest?.parent_local_version_id ?? (manifest?.parent_version_id
    ? cloudConversationFiles.value.find(parent => parent.cloud_version_id === manifest.parent_version_id)?.version_id
    : undefined)
  if (!id || id === file.id || revokedFileIds.value.has(id)) return ''
  const parent = cloudFilesByVersion.value.get(id)
  const local = sessionFiles.value.find(candidate => candidate.id === id)
  if ((local || parent?.state === 'synced') && isFileDiffText(local?.name ?? parent?.name ?? '') &&
    !revokedFileIds.value.has(local?.cloud?.versionId ?? '')) return id
  return ''
})
watch(previewParentId, closeFileDiff)
const conversationFileGroups = computed(() => {
  const input = new Set<string>()
  const output = new Set<string>()
  for (const turn of turns.value) {
    for (const attachment of turn.attachments) input.add(attachment.versionId)
    for (const id of turn.deliveryVersionIds ?? []) output.add(id)
  }
  for (const turn of selectedConversationTurns(conversationChanges.value)) {
    for (const id of turn.attachment_version_ids ?? []) input.add(id)
    for (const id of turn.output_version_ids ?? []) output.add(id)
  }
  for (const file of cloudConversationFiles.value) {
    if (input.has(file.version_id) || output.has(file.version_id)) continue
    if (file.source === 'generated') output.add(file.version_id)
    else input.add(file.version_id)
  }
  return [
    { title: '已发送的附件', files: fileLinks.value.filter(file => input.has(file.version_id)) },
    { title: '生成成果', files: fileLinks.value.filter(file => output.has(file.version_id)) },
  ].filter(group => group.files.length)
})
const conversationFileCount = computed(() => new Set(conversationFileGroups.value.flatMap(group => group.files.map(file => file.version_id))).size)
const localDrafts = computed(() => {
  const cloudOrSent = new Set(conversationFileGroups.value.flatMap(group => group.files.map(file => file.version_id)))
  return sessionFiles.value.filter(file => !cloudOrSent.has(file.id) && !revokedFileIds.value.has(file.id) && !revokedFileIds.value.has(file.cloud?.versionId ?? ''))
})
const localDraftIds = computed(() => new Set(localDrafts.value.map(file => file.id)))
const maxFiles = computed(() => status.value?.max_files || 8)
const officeExtensions = ['.docx', '.xlsx', '.pptx', '.zip']
const imageExtensions = ['.png', '.jpg', '.jpeg']
const extensions = computed(() => [
  ...workbenchTextExtensions,
  ...(status.value?.office_enabled ? officeExtensions : []),
  ...(model.value?.supports_vision ? imageExtensions : []),
])

type TurnItem = Exclude<NativePresentedTurn['items'][number], { kind: 'steering' }>
type ActivityItem = Extract<TurnItem, { kind: 'tool' | 'reasoning' }>
type ProcessBlock = { id: string; kind: 'activity'; items: ActivityItem[] } | { id: string; kind: 'commentary'; text: string }

function groupProcessItems(items: TurnItem[]): ProcessBlock[] {
  const blocks: ProcessBlock[] = []
  for (const item of items) {
    if (item.kind === 'assistant') {
      if (item.placement === 'commentary') blocks.push({ id: item.id, kind: 'commentary', text: answerText(item.message) })
    } else {
      const previous = blocks.at(-1)
      if (previous?.kind === 'activity') previous.items.push(item)
      else blocks.push({ id: item.id, kind: 'activity', items: [item] })
    }
  }
  return blocks
}

function turnArtifacts(turn: NativePresentedTurn) {
  const remote = selectedConversationTurns(conversationChanges.value).find(item => item.id === turn.runId)
  const ids = new Set(remote?.output_version_ids ?? turn.deliveryVersionIds ?? [])
  return fileLinks.value.filter(file => ids.has(file.version_id))
}

function assignReplyActions(id: string, instance: Element | ComponentPublicInstance | null) {
  if (instance) replyActions.set(id, instance as InstanceType<typeof NativeReplyActions>)
  else replyActions.delete(id)
}

function asResource(file: NativeFileVersion): ChatArtifact {
  return { id: file.resourceId, version_id: file.id, name: file.name, mime: file.mime, bytes: file.bytes, source: file.source, created_at: file.createdAt }
}
function cloudFileResource(file: NativeConversationFile): ChatArtifact {
  return { id: file.resource_id ?? file.version_id, version_id: file.version_id, name: file.name, mime: file.mime,
    bytes: file.bytes ?? 0, source: file.source ?? 'upload', revoked: file.state === 'revoked' }
}
function fileSyncLabel(id: string) {
  const file = cloudFilesByVersion.value.get(id)
  if (file?.state !== 'revoked' && deliveryFailures.value[id]) return '上传失败'
  switch (file?.state) {
    case 'revoked': return '已彻底删除'
    case 'synced': return '已同步'
    case 'pending': return uploadInProgress.value ? '正在上传…' : '待上传'
    case 'local_unavailable': return sessionFiles.value.some(item => item.id === id) ? '仅此浏览器' : '仅原浏览器'
    default: return sessionFiles.value.some(item => item.id === id && item.cloud) ? '已保存到我的文件' : '仅此浏览器'
  }
}
function report(error: unknown) { actionError.value = chatError(error) }

function onExtensionCatalogStorage(event: StorageEvent) {
  if (event.storageArea === localStorage) extensionCatalogRevision.value++
}

async function initialize() {
  const revision = ++initializeRevision
  const account = auth.user?.id
  accountScope?.abort()
  selectionScope?.abort()
  loading.value = true
  if (runtime.busy && runtime.accountId !== account) await runtime.stopAndWait()
  if (revision !== initializeRevision) return
  unobserve?.()
  projectSync.value?.close()
  projectSync.value = undefined
  workspace.value?.close()
  conversationSync.value?.close()
  conversationSync.value = undefined
  deliveries.value = undefined
  workspace.value = undefined
  status.value = undefined
  sessions.value = []
  diskCheckpoint.value = undefined
  goal.value = undefined
  sessionFiles.value = []
  deliveryFailures.value = {}
  retryingSync.value = false
  uploadInProgress.value = false
  preparingAttachments.value = false
  pending.value = false
  savingDraft.value = ''
  deletePreviewLoading.value = false
  conversationSyncStates.value = {}
  conversationChanges.value = []
  cloudConversationFiles.value = []
  moreSessions.value = false
  listLoading.value = false
  earlierAvailable.value = false
  earlierLoading.value = false
  checkingSession.value = false
  deliveryError.value = ''
  models.value = []
  staged.value = new Map()
  draft.value = ''
  draftGoal.value = undefined
  extensionPolicy.value = undefined
  clearPreview()
  startupError.value = ''
  actionError.value = ''
  if (!account) { loading.value = false; return }
  const controller = new AbortController()
  const { signal } = controller
  accountScope = controller
  void getNativeExtensionPolicy(signal).then(value => {
    if (!signal.aborted) extensionPolicy.value = value
  }).catch(() => { /* A policy is required before listing extensions. */ })
  loading.value = true
  try {
    const opened = await openNativeWorkspace(account)
    if (signal.aborted) { opened.close(); return }
    workspace.value = opened
    if (!standaloneAgent) projectSync.value = createNativeProjectCloudSync(account, opened)
    await refresh()
    const [config, catalog] = await Promise.all([workbenchChatApi.status(), workbenchChatApi.models()]).catch(error => {
      if (sessions.value.length && (navigator.onLine === false || (error as { status?: number })?.status === undefined)) {
        return [undefined, undefined] as const
      }
      throw error
    })
    signal.throwIfAborted()
    if (config && (!config.browser_native_enabled || !config.agent_group_id)) {
      startupError.value = '浏览器工作台当前未启用。'
      return
    }
    status.value = config
    models.value = catalog?.models.filter(m => m.protocol === 'responses') ?? []
    modelId.value = models.value.find(m => m.id === catalog?.default_model)?.id ?? models.value[0]?.id ?? ''
    const sync = standaloneAgent ? undefined : createNativeConversationSync(account, opened, {
      policy, beforeDelete: cleanupModelOperations,
      async onDeleted(id) {
        forgetWorkbenchConversation(account, id)
        if (runtime.sessionId === id && runtime.busy) await runtime.stopAndWait()
        if (!signal.aborted && sessionId.value === id) void router.replace(sessionRoute())
      },
      onBranch(original, branch) {
        if (signal.aborted || sessionId.value !== original) return
        void router.replace(sessionRoute(branch.id)).then(() => {
          if (!signal.aborted && sessionId.value === branch.id) actionError.value = '另一设备已续写，当前回复已保存到独立分支。'
        })
      },
    })
    conversationSync.value = sync
    deliveries.value = standaloneAgent ? undefined : createNativeDeliveries(account, opened)
    unobserve = opened.observe(event => {
      if (event.type === 'project') {
        void refreshProject().catch(report)
        return
      }
      if (event.type === 'goal') {
        if (event.sessionId === sessionId.value) {
          void opened.getGoal(event.sessionId).then(latest => {
            if (!signal.aborted && opened === workspace.value && event.sessionId === sessionId.value) goal.value = latest
          }).catch(error => { if (!signal.aborted) report(error) })
        }
        return
      }
      // Loading earlier turns commits to IndexedDB before its promise resolves.
      // The explicit refresh can then anchor the visible turn before inserting rows.
      if (!earlierLoading.value) void refresh().catch(error => { if (!signal.aborted) report(error) })
      if (event.type === 'conversation-outbox' || event.type === 'conversation-sync') void pumpSync()
    })
    if (!standaloneAgent && catalog && !models.value.length) actionError.value = '工作台暂无可用的 Responses 模型，请检查工作台分组和模型路由。'
    void loadConversationList()
    void openConversation()
    void pumpSync()
  } catch (error) {
    if (!signal.aborted) startupError.value = chatError(error)
  } finally {
    if (!signal.aborted) loading.value = false
  }
}

async function refresh() {
  const current = workspace.value
  if (!current) return
  const id = sessionId.value
  const revision = ++refreshNumber
  const [all, files, data, state, changes, manifest, queue, failures] = await Promise.all([
    current.listSessions(), id ? current.listFiles(id) : [],
    id ? current.loadCheckpoint<NativeCheckPoint>(id) : undefined,
    id ? current.conversationState(id) : undefined, id ? current.listConversationChanges(id) : [],
    id ? current.listConversationFiles(id) : [], id ? current.listConversationOutbox(id) : [],
    id ? current.listConversationDeliveryFailures(id) : {},
  ])
  if (current !== workspace.value || revision !== refreshNumber) return
  if (id && state?.movedTo && !active.value && sessionId.value === id) {
    void router.replace(sessionRoute(state.movedTo)).then(() => {
      if (sessionId.value === state.movedTo) actionError.value = '另一设备已续写，当前回复已保存到独立分支。'
    })
    return
  }
  sessions.value = all
  goal.value = state?.deleted ? undefined : state?.goal
  sessionFiles.value = files
  deliveryFailures.value = failures
  cloudConversationFiles.value = manifest
  conversationChanges.value = changes
  earlierAvailable.value = Boolean(state?.oldestBefore)
  if (id && queue.length) conversationSyncStates.value = { ...conversationSyncStates.value, [id]: 'pending' }
  else if (id && state?.revision && state.remote?.revision === state.revision && conversationSyncStates.value[id] !== 'offline') {
    conversationSyncStates.value = { ...conversationSyncStates.value, [id]: 'synced' }
  }
  diskCheckpoint.value = data ? projectCheckpoint(data, files) : undefined
  if (standaloneAgent) {
    localForkableTurns.value = new Set(Object.values(data?.turnsByMessage ?? {})
      .flatMap(turn => turn.completedAt && turn.localWorkspace && turn.runId ? [turn.runId] : []))
  }
  const blocked = queue.find(item => item.blockedReason)
  if (blocked?.blockedReason) actionError.value = `对话保存在本机。同步失败：${blocked.blockedReason}`
  if (revokedFileIds.value.has(previewVersionId.value) || revokedFileIds.value.has(filePreview.value?.cloud?.versionId ?? '')) {
    void backToFiles()
    fileError.value = '此文件已彻底删除。'
  } else if (filePreview.value) {
    filePreview.value = files.find(file => file.id === filePreview.value?.id) ?? filePreview.value
  }
}

async function refreshProject() {
  const current = workspace.value
  const id = activeProjectId.value
  const revision = ++refreshProjectNumber
  if (projectDetails.value?.id !== id) projectDetails.value = undefined
  const project = current && id ? await current.getProject(id) : undefined
  if (current === workspace.value && id === activeProjectId.value && revision === refreshProjectNumber) {
    projectDetails.value = project
    checkedProjectId.value = current ? id : undefined
  }
}

watch([workspace, activeProjectId], ([current], [previous]) => {
  checkedProjectId.value = undefined
  if (current !== previous) projectDetails.value = undefined
  projectFilesOpen.value = false
  directoryOpen.value = false
  void refreshProject().catch(report)
}, { immediate: true })
watch([projectDetails, () => route.query.panel], ([project, panel]) => {
  if (panel !== 'project-files' || !project || project.id !== activeProjectId.value) return
  openProjectFiles()
  const query = { ...route.query }
  delete query.panel
  void router.replace({ query, hash: route.hash })
})

watch(searchPreferenceKey, key => {
  searchPreference.value = true
  explicitSearchPreference.value = false
  if (!key) return
  try {
    const saved = localStorage.getItem(key)
    explicitSearchPreference.value = saved === 'on' || saved === 'off'
    searchPreference.value = saved !== 'off'
  }
  catch { /* Default to search when browser storage is unavailable. */ }
}, { immediate: true, flush: 'sync' })
watch(() => auth.user?.id, initialize, { immediate: true })
watch(modelId, () => {
  effort.value = model.value?.default_reasoning_effort ?? ''
}, { flush: 'sync' })
watch(sessionId, () => {
  autoGoalSession = ''
  draftGoal.value = undefined
  actionError.value = ''
  renameOpen.value = false
  directoryOpen.value = false
  chatExportOpen.value = false
  staged.value = new Map()
  draft.value = ''
  diskCheckpoint.value = undefined
  goal.value = undefined
  sessionFiles.value = []
  cloudConversationFiles.value = []
  deliveryFailures.value = {}
  conversationChanges.value = []
  conversationSearchPreference.value = undefined
  earlierAvailable.value = false
  earlierLoading.value = false
  deliveryError.value = ''
  follow.value = true
  clearPreview()
  deleteOpen.value = false
  deletePreviewLoading.value = false
  void openConversation()
})
onBeforeRouteLeave(to => {
  if (to.name === 'WorkbenchSkills' && auth.user?.id && !pending.value) {
    preserveNativeSkillDraft(auth.user.id, sessionId.value || undefined, draft.value, staged.value, draftProjectId.value)
  }
})
watch(draftProjectId, (current, previous) => {
  if (sessionId.value || current === previous) return
  draftGoal.value = undefined
  draft.value = ''
  staged.value = new Map()
})
watch([composer, () => auth.user?.id, sessionId, checkingSession, loading, draftProjectId], async ([input, userId, id, checking, opening, projectId]) => {
  if (!input || !userId || checking || opening || route.name !== 'NativeWorkbenchChat') return
  const { draft: saved, mention } = takeNativeSkillDraft(userId, id || undefined, projectId)
  if (saved) {
    draft.value = saved.text
    staged.value = saved.files
  }
  if (!mention) return
  if (!draft.value.split(/\s+/).includes(mention)) draft.value = `${mention} ${draft.value}`
  await nextTick()
  if (composer.value === input && auth.user?.id === userId && sessionId.value === id) input.focus()
}, { immediate: true, flush: 'post' })
watch(() => [runtime.output, runtime.commentary, runtime.phase, turnViews.value], async () => {
  if (!follow.value) return
  await nextTick()
  if (scroll.value && follow.value) scroll.value.scrollTop = scroll.value.scrollHeight
})
watch(() => runtime.busy, busy => {
  if (busy) return
  if (runtime.sessionId === sessionId.value && runtime.accountId === auth.user?.id && runtime.checkpoint) {
    diskCheckpoint.value = runtime.checkpoint
  }
  void refresh().catch(report)
  void pumpSync()
})
watch([goal, () => runtime.busy, sessionId, checkingSession, pending], scheduleAutomaticGoal)

function scheduleAutomaticGoal() {
  if (autoGoalTimer) clearTimeout(autoGoalTimer)
  const current = goal.value
  const id = sessionId.value
  if (!current?.automaticIntent || !current.autoContinue || current.status !== 'active' || !canContinueGoal.value ||
      id !== autoGoalSession || document.visibilityState !== 'visible') return
  autoGoalTimer = setTimeout(() => {
    if (id !== sessionId.value || id !== autoGoalSession || goal.value?.revision !== current.revision ||
        document.visibilityState !== 'visible' || !canContinueGoal.value) return
    void continueGoal(current, true).catch(report)
  }, 200)
}
watch([requestedSessionAction, currentSession, checkingSession, loading], ([request, session, checking, opening]) => {
  if (!request || request.sessionId !== sessionId.value || checking || opening) return
  requestedSessionAction.value = undefined
  if (request.userId !== auth.user?.id || !session || startupError.value) return
  if (request.action === 'directory') {
    if (!standaloneAgent && !session.projectId) directoryOpen.value = true
    return
  }
  if (request.action === 'export') {
    if (exportMessages.value.length) chatExportOpen.value = true
    else report(new Error('这条对话暂无可导出的消息。'))
    return
  }
  if (active.value || pending.value) return
  switch (request.action) {
    case 'rename': renameOpen.value = true; break
    case 'delete': deleteOpen.value = true; break
    case 'sync': void retrySync(); break
    case 'archive':
      if (canArchive.value) void setConversationArchive(!session.archived)
      else report(new Error('请先完成对话同步。'))
      break
    case 'branch':
      if (latestBranchableTurnId.value) void forkConversation(latestBranchableTurnId.value)
      else report(new Error('这条对话暂无可创建分支的轮次。'))
      break
  }
}, { flush: 'post' })
watch(renameOpen, open => { if (open) newTitle.value = currentSession.value?.title ?? '' })
watch(deleteOpen, open => {
  if (open) void loadDeletePreview()
})
watch([filesOpen, compactFiles], async ([open, compact]) => {
  if (!open || !compact) return
  await nextTick()
  if (filesOpen.value && compactFiles.value) (previewBack.value ?? fileClose.value)?.focus({ preventScroll: true })
})
function onConnection() { void pumpSync(); void openConversation(false); void loadConversationList() }
function onForeground() {
  if (document.visibilityState === 'visible') {
    onConnection()
    void refreshProject().catch(report)
  }
  scheduleAutomaticGoal()
}
window.addEventListener('online', onConnection)
window.addEventListener('storage', onExtensionCatalogStorage)
document.addEventListener('visibilitychange', onForeground)
onBeforeUnmount(() => {
  if (autoGoalTimer) clearTimeout(autoGoalTimer)
  autoGoalSession = ''
  window.removeEventListener('online', onConnection)
  window.removeEventListener('storage', onExtensionCatalogStorage)
  document.removeEventListener('visibilitychange', onForeground)
  selectionScope?.abort()
  accountScope?.abort()
  unobserve?.()
  conversationSync.value?.close()
  projectSync.value?.close()
  workspace.value?.close()
  clearPreview()
})

function token() {
  const accountId = auth.user?.id
  if (!accountId) throw new Error('请重新登录后继续。')
  return assertWorkbenchAccountToken(accountId)
}
async function refreshToken(failedToken: string) {
  const accountId = auth.user?.id
  if (!accountId) return
  assertWorkbenchAccountToken(accountId, failedToken)
  assertWorkbenchAccountToken(accountId)
  const result = await refreshAuthTokens({ failedAccessToken: failedToken })
  if (auth.user?.id !== accountId) return
  assertWorkbenchAccountToken(accountId)
  return assertWorkbenchAccountToken(accountId, result.access_token)
}
function policy(modelOverride?: string): NativeRunPolicy | undefined {
  const chosen = modelOverride ? models.value.find(item => item.id === modelOverride) : model.value
  if (!chosen) return
  return {
    model: structuredClone(toRaw(chosen)), reasoning: effort.value,
    webSearch: webSearch.value,
    ...(standaloneAgent && { webRead: status.value?.web_read_enabled === true }),
    searchPrice: typeof status.value?.search_price_per_1000_usd === 'number' ? status.value.search_price_per_1000_usd / 1000 : undefined,
    office: status.value?.office_enabled === true,
    maxModelCalls: status.value?.browser_max_model_calls ?? 24,
    maxToolCalls: status.value?.browser_max_tool_calls ?? 64,
  }
}
async function startRun(id: string, args: Omit<NativeRunInput, 'userId' | 'sessionId' | 'sessionToken'>) {
  const userId = auth.user?.id
  const current = workspace.value
  if (!userId || !current) throw new Error('请重新登录后继续。')
  const session = await current.getSession(id)
  if (!session) throw new Error('当前对话已删除或不存在。')
  const project = session.projectId ? await current.getProject(session.projectId) : undefined
  if (session.projectId && !project) throw new Error('当前对话的项目已失效。')
  // An existing interrupted turn resumes its local operation and original file state.
  if (!args.stopTurnId && !resumable.value) await projectSync.value?.prepareRun(project?.id, id)
  if (workspace.value !== current || auth.user?.id !== userId || sessionId.value !== id) throw new Error('当前对话已改变。')
  const input = { userId, sessionId: id, sessionToken: token(), ...args }
  if (project) runtime.start(input, { id: project.id })
  else runtime.start(input)
}

async function changeGoal(change: NativeGoalChange): Promise<NativeWorkspaceGoal> {
  const current = workspace.value
  const id = sessionId.value
  const userId = auth.user?.id
  if (!current || !id || !userId || pending.value || checkingSession.value) throw new Error('请先打开对话。')
  assertWorkbenchAccountToken(userId)
  if (change.kind === 'pause' || change.kind === 'complete') autoGoalSession = ''
  if (runtime.busy) {
    if (change.kind !== 'pause' || !goalRunning.value) throw new Error('请等待当前任务结束。')
    pending.value = true
    try {
      await runtime.stopAndWait()
    } finally {
      if (current === workspace.value && id === sessionId.value) pending.value = false
    }
  }
  if (current !== workspace.value || id !== sessionId.value || auth.user?.id !== userId) throw new Error('当前对话已改变。')
  assertWorkbenchAccountToken(userId)
  const latest = change.kind === 'pause' ? await current.getGoal(id) : undefined
  const refreshed = change.kind === 'pause' && latest?.id === change.current.id ? { ...change, current: latest } : change
  const next = await current.changeGoal(id, refreshed)
  if (current === workspace.value && id === sessionId.value) goal.value = next
  return next
}

async function continueGoal(currentGoal: NativeGoalRef, automatic = false): Promise<void> {
  const current = workspace.value
  const id = sessionId.value
  const userId = auth.user?.id
  const selected = resumable.value ? checkpoint.value?.policy : policy()
  if (!current || !userId || !id || !selected || !canContinueGoal.value) throw new Error('当前无法继续目标。')
  pending.value = true
  actionError.value = ''
  try {
    if (await conversationSync.value?.open(id) === 'deleted') throw new Error('此对话已在其他设备删除。')
    if (current !== workspace.value || id !== sessionId.value || auth.user?.id !== userId) throw new Error('当前对话已改变。')
    if (!automatic) autoGoalSession = id
    await startRun(id, { policy: selected, goal: currentGoal, ...(automatic && { autoGoal: true as const }) })
  } finally {
    if (current === workspace.value) pending.value = false
  }
}
async function cleanupModelOperations(lease: import('@/workbench-native/workspace').NativeSessionLease) {
  const saved = await lease.loadCheckpoint<NativeCheckPoint>()
  if (saved) {
    const operations = new Set([...(saved.modelOperationIds ?? []), ...(saved.pending ? [saved.pending.id] : [])])
    await Promise.all([...operations].map(id => deleteModelOperation(id, token(), refreshToken)))
  }
  const remote = await lease.listRemoteRequests()
  if (!remote.length) return
  const remoteIds = new Set<string>()
  for (const entry of remote) {
    if (typeof entry.value === 'string') { remoteIds.add(entry.value); continue }
    if (!entry.value || typeof entry.value !== 'object') continue
    const identity = entry.value as { id?: unknown }
    if (typeof identity.id === 'string') remoteIds.add(identity.id)
  }
  await Promise.all([...remoteIds].map(id => workbenchChatApi.deleteNativeOperationPayload(id)))
}
async function pumpSync(retryFailed = false) {
  const signal = accountScope?.signal
  const sync = conversationSync.value
  const files = deliveries.value
  if (!sync || signal?.aborted) return
  try { await sync.flush() }
  catch (error) { if (!signal?.aborted) report(error) }
  if (signal?.aborted) return
  uploadInProgress.value = Boolean(files)
  try {
    await files?.flush({ signal, retry: true, retryFailed, onSynced: id => {
      if (!signal?.aborted && id === sessionId.value) void sync.open(id).then(() => refresh()).catch(report)
    } })
    if (!signal?.aborted) deliveryError.value = ''
  } catch (error) {
    if (!signal?.aborted) deliveryError.value = chatError(error)
  } finally {
    if (!signal?.aborted) uploadInProgress.value = false
  }
}
async function loadConversationList(append = false) {
  const sync = conversationSync.value
  const signal = accountScope?.signal
  if (!sync || listLoading.value) return
  listLoading.value = true
  try {
    const page = await sync.list(append)
    if (!signal?.aborted) moreSessions.value = page.more
  } catch (error) {
    if (!signal?.aborted && append) report(error)
  } finally { if (!signal?.aborted) listLoading.value = false }
}
async function openConversation(restorePolicy = true) {
  selectionScope?.abort()
  const controller = new AbortController()
  selectionScope = controller
  const { signal } = controller
  const sync = conversationSync.value
  const projects = projectSync.value
  const id = sessionId.value
  checkingSession.value = Boolean(id && workspace.value)
  try {
    await refresh()
    if (signal.aborted) return
    if (sync && id) {
      const result = await sync.open(id, signal)
      if (signal.aborted) return
      conversationSyncStates.value = { ...conversationSyncStates.value, [id]: result }
      await refresh()
    }
    if (projects) {
      await projects.refresh().catch(() => { /* Cached projects and conversation history stay available offline. */ })
      if (signal.aborted) return
      await refreshProject()
    }
    if (signal.aborted || !restorePolicy) return
    const remembered = diskCheckpoint.value?.policy
    conversationSearchPreference.value = remembered?.webSearch
    if (remembered?.model.id && models.value.some(model => model.id === remembered.model.id)) {
      modelId.value = remembered.model.id
      if (model.value?.reasoning_efforts?.includes(remembered.reasoning)) effort.value = remembered.reasoning
    } else if (remembered?.model.id && models.value.length) {
      actionError.value = '此对话之前使用的模型已不可用，请选择当前可用的模型继续。'
    }
  } catch (error) { if (!signal.aborted) report(error) }
  finally { if (!signal.aborted) checkingSession.value = false }
}
async function retrySync() {
  if (retryingSync.value) return
  const signal = accountScope?.signal
  retryingSync.value = true
  try {
    if (sessionId.value) await workspace.value?.retryConversationMutations(sessionId.value)
    await pumpSync(true)
    if (!signal?.aborted) await openConversation(false)
  } catch (error) {
    if (!signal?.aborted) report(error)
  } finally {
    if (!signal?.aborted) retryingSync.value = false
  }
}
async function loadEarlier() {
  const sync = conversationSync.value
  const id = sessionId.value
  if (!sync || !id || earlierLoading.value) return
  const el = scroll.value
  const anchor = el && firstVisibleTurn(el)
  let before = anchor?.getBoundingClientRect().top
  const preserveOffset = () => { if (anchor?.isConnected) before = anchor.getBoundingClientRect().top }
  el?.addEventListener('scroll', preserveOffset, { passive: true })
  earlierLoading.value = true
  follow.value = false
  try {
    await sync.loadEarlier(id)
    if (id !== sessionId.value || sync !== conversationSync.value) return
    el?.removeEventListener('scroll', preserveOffset)
    await refresh()
    await nextTick()
    // Chrome's own scroll anchoring can already compensate for the inserted
    // rows. Two frames also allow engines without that anchoring to measure
    // deferred turns just above the new viewport.
    if (el && el === scroll.value && anchor?.isConnected && before !== undefined && id === sessionId.value) {
      const offset = before
      const align = () => {
        if (el === scroll.value && anchor.isConnected && id === sessionId.value) {
          el.scrollTop += anchor.getBoundingClientRect().top - offset
        }
      }
      align()
      const beforeMeasurement = el.scrollTop
      requestAnimationFrame(() => requestAnimationFrame(() => {
        if (Math.abs(el.scrollTop - beforeMeasurement) < 1) align()
      }))
    }
  } catch (error) { if (id === sessionId.value && sync === conversationSync.value) report(error) }
  finally {
    el?.removeEventListener('scroll', preserveOffset)
    if (id === sessionId.value && sync === conversationSync.value) earlierLoading.value = false
  }
}
function enterGoalMode() {
  if (pending.value || runtime.busy || resumable.value || checkingSession.value) return false
  const existing = goal.value
  if (existing && existing.status !== 'completed' && !draftGoal.value) {
    goalControls.value?.open()
    return false
  }
  draftGoal.value ??= existing ? { current: { id: existing.id, revision: existing.revision } } : {}
  return true
}

function leaveGoalMode() {
  draftGoal.value = undefined
  composer.value?.focus()
}

function selectComposerCommand(id: string) {
  if (id === 'goal') enterGoalMode()
}

async function submit() {
  const current = workspace.value
  const selected = policy()
  let prompt = draft.value.trim()
  const files = [...staged.value.values()]
  const goalCommand = prompt.match(/^[/\\]goal(?:\s+|$)/i)
  if (goalCommand) {
    if (!enterGoalMode()) return
    prompt = prompt.slice(goalCommand[0].length).trim()
    draft.value = prompt
  }
  const goalMode = draftGoal.value
  if (!current || !selected || !prompt || pending.value || runtime.busy || resumable.value || checkingSession.value || draftProjectUnavailable.value) return
  if (new TextEncoder().encode(prompt).length > 32 * 1024) { report(new Error('消息过长，请分段发送或添加为文件。')); return }
  let goalChange: Extract<NativeGoalChange, { kind: 'set' }> | undefined
  if (goalMode) {
    const heading = /\n\s*验收条件\s*[：:]/.exec(prompt)
    const objective = heading ? prompt.slice(0, heading.index).trim() : prompt
    const acceptance = heading ? prompt.slice(heading.index + heading[0].length).trim() : '完成目标中明确的要求，并提供可核对的结果。'
    if (!objective || !acceptance || objective.length > goalTextLimit || acceptance.length > goalTextLimit) {
      report(new Error(`目标和验收条件各须填写 1–${goalTextLimit} 字。`))
      return
    }
    goalChange = { kind: 'set', current: goalMode.current, objective, acceptance, autoContinue: true }
  }
  if (files.length && !selected.model.supports_tools) { report(new Error('当前模型不支持附件，请切换支持工具的模型。')); return }
  const incompatible = files.find(item => attachmentUnavailableReason(item.resource))
  if (incompatible) {
    report(new Error(`「${incompatible.resource.name}」：${attachmentUnavailableReason(incompatible.resource)}，请切换模型或移除此附件。`))
    return
  }
  pending.value = true
  actionError.value = ''
  let id = sessionId.value
  let savedGoal: NativeWorkspaceGoal | undefined
  try {
    if (!id) {
      const title = Array.from((goalChange?.objective ?? prompt).replace(/\s+/g, ' ')).slice(0, 52).join('')
      const project = draftProjectId.value
      let session: NativeSession
      if (goalChange) {
        const created = await current.createGoalSession(title, goalChange, project)
        session = created.session
        savedGoal = created.goal
      } else {
        session = await current.createSession(title, undefined, project)
      }
      if (current !== workspace.value || sessionId.value || project !== draftProjectId.value) return
      id = session.id
      await router.push(sessionRoute(id))
    } else if (await conversationSync.value?.open(id) === 'deleted') {
      throw new Error('此对话已在其他设备删除。')
    }
    const account = auth.user?.id
    const signal = accountScope?.signal
    preparingAttachments.value = files.some(item => item.accountFile)
    const accountVersions = new Map<string, string>()
    for (const { accountFile } of files) {
      if (!accountFile) continue
      signal?.throwIfAborted()
      if (standaloneAgent) {
        if (!await current.getFileVersion(accountFile.version_id)) throw new Error('此本机文件已删除。')
        accountVersions.set(accountFile.version_id, accountFile.version_id)
        continue
      }
      if (!account || !accountFile.sha256) throw new Error('账号文件缺少校验信息，请重新选择。')
      const remote: NativeCloudResource = {
        resourceId: accountFile.id, versionId: accountFile.version_id, sha256: accountFile.sha256,
        name: accountFile.name, mime: accountFile.mime, bytes: accountFile.bytes,
        source: accountFile.source, createdAt: accountFile.created_at ?? '',
      }
      const blob = await createNativeCloudFiles(account).download(remote, signal)
      const version = await current.importAccountFile(remote, blob, signal)
      accountVersions.set(accountFile.version_id, version.id)
    }
    if (current !== workspace.value || id !== sessionId.value) return
    const versions = await current.withSession(id, async lease => {
      const result: string[] = []
      for (const item of files) {
        if (item.file) {
          const version = await lease.commitFile({
            name: item.file.name, blob: new Blob([item.file], { type: item.resource.mime }), source: 'upload',
            operation: { id: 'attachment:' + item.resource.version_id, value: true },
          })
          result.push(version.id)
        } else if (item.accountFile) {
          const version = accountVersions.get(item.accountFile.version_id)
          if (version) result.push(version)
        }
      }
      return result
    })
    if (current !== workspace.value || id !== sessionId.value) return
    if (goalChange) {
      savedGoal ??= await current.changeGoal(id, goalChange)
      if (current !== workspace.value || id !== sessionId.value) return
      goal.value = savedGoal
      autoGoalSession = id
      await startRun(id, { policy: selected, goal: { id: savedGoal.id, revision: savedGoal.revision }, files: versions })
    } else {
      await startRun(id, { policy: selected, prompt, files: versions })
    }
    draft.value = ''
    draftGoal.value = undefined
    staged.value = new Map()
  } catch (error) {
    if (current === workspace.value && (!id || id === sessionId.value)) {
      draft.value = prompt
      if (goalMode) draftGoal.value = savedGoal ? { current: { id: savedGoal.id, revision: savedGoal.revision } } : goalMode
      staged.value = new Map(files.map(item => [item.resource.version_id, item]))
      report(error)
    }
  } finally {
    if (current === workspace.value) {
      preparingAttachments.value = false
      pending.value = false
    }
  }
}
async function resume(stop = false) {
  const saved = diskCheckpoint.value
  if (!saved || pending.value || !resumable.value) return
  actionError.value = ''
  const current = workspace.value
  pending.value = true
  try {
    await startRun(sessionId.value, { policy: saved.policy, stopTurnId: stop ? saved.runId : undefined })
  } catch (error) { report(error) }
  finally { if (workspace.value === current) pending.value = false }
}
function steer() {
  const text = draft.value.trim()
  if (!active.value || !text || text.length > 16_000) return
  if (runtime.steer(text)) draft.value = ''
}
function restoreSteeringDraft() {
  const text = runtime.takeRecoverableSteering(sessionId.value)
  if (text) draft.value = [draft.value, text].filter(Boolean).join('\n')
}
function newConversation() {
  void router.push(sessionRoute())
  actionError.value = ''
  draft.value = ''
  draftGoal.value = undefined
  staged.value = new Map()
}
async function loadDeletePreview() {
  keepFiles.value = false
  exclusiveFiles.value = undefined
  deleteError.value = ''
  const account = auth.user?.id
  const id = sessionId.value
  const signal = selectionScope?.signal
  if (!account || !id || !conversationSync.value || !navigator.onLine) return
  deletePreviewLoading.value = true
  try {
    const { exclusive_files } = await createWorkbenchAccountRequest(account).request<{ exclusive_files: number }>(
      `/workbench/native-conversations/${encodeURIComponent(id)}/delete-preview`, { signal },
    )
    if (!signal?.aborted && deleteOpen.value && id === sessionId.value) exclusiveFiles.value = exclusive_files
  } catch (error) {
    if (!signal?.aborted && deleteOpen.value && id === sessionId.value && (error as { status?: number }).status !== 404) {
      deleteError.value = '暂时无法确认文件数量。选择保留后，已上传的文件仍可在「我的文件」中找到。'
    }
  } finally {
    if (!signal?.aborted) deletePreviewLoading.value = false
  }
}
function cancelDelete() {
  if (!pending.value) deleteOpen.value = false
}
async function removeConversation() {
  const current = workspace.value
  const id = sessionId.value
  if (!current || !id || active.value || pending.value) return
  pending.value = true
  deleteError.value = ''
  try {
    if (conversationSync.value) await conversationSync.value.delete(id, { keepFiles: keepFiles.value })
    else {
      if (standaloneAgent && keepFiles.value) {
        for (const file of await current.listFiles(id)) await current.saveToLibrary(file.id)
      }
      await current.deleteSession(id, cleanupModelOperations)
    }
    if (auth.user?.id) forgetWorkbenchConversation(auth.user.id, id)
    deleteOpen.value = false
    await router.replace(sessionRoute())
  } catch (error) { deleteError.value = chatError(error) }
  finally { pending.value = false }
}
async function renameConversation() {
  if (!workspace.value || !sessionId.value || !newTitle.value.trim()) return
  try {
    if (conversationSync.value) await conversationSync.value.rename(sessionId.value, newTitle.value.trim())
    else await workspace.value.renameSession(sessionId.value, newTitle.value.trim())
    renameOpen.value = false
  } catch (error) { report(error) }
}
async function setConversationArchive(archived: boolean) {
  const sync = conversationSync.value
  const id = sessionId.value
  const current = workspace.value
  if ((!sync && (!standaloneAgent || !current)) || !id || active.value || pending.value) return
  pending.value = true
  actionError.value = ''
  try {
    if (sync) await sync.archive(id, archived)
    else await current!.archiveLocalConversation(id, archived)
    if (sync !== conversationSync.value || sessionId.value !== id) return
    if (archived) await router.replace(sessionRoute())
    await refresh()
  } catch (error) {
    if (sync === conversationSync.value) report(error)
  } finally { pending.value = false }
}

async function forkConversation(turnId: string) {
  const sync = conversationSync.value
  const current = workspace.value
  const id = sessionId.value
  if ((!sync && !standaloneAgent) || !current || !id || active.value || pending.value) return
  pending.value = true
  actionError.value = ''
  try {
    if (!sync) {
      const branch = await current.forkLocalConversation(id, turnId)
      if (workspace.value === current && sessionId.value === id) await router.push(sessionRoute(branch.id))
      return
    }
    const prefix = selectedConversationTurns(conversationChanges.value)
    const boundary = prefix.findIndex(turn => turn.id === turnId)
    if (boundary < 0) return
    const pendingIds = new Set(prefix.slice(0, boundary + 1).flatMap(turn =>
      (turn.files ?? []).filter(file => file.state === 'pending').map(file => file.version_id)))
    if (status.value?.uploads_enabled && sessionFiles.value.some(file => pendingIds.has(file.id))) {
      await pumpSync(true)
    }
    if (sync !== conversationSync.value || sessionId.value !== id) return
    const branch = await sync.fork(id, turnId)
    if (sync === conversationSync.value && sessionId.value === id) await router.push(sessionRoute(branch.id))
  } catch (error) {
    if (sync === conversationSync.value) report(error)
  } finally { pending.value = false }
}

function attachmentUnavailableReason(file: ChatResource) {
  if (!acceptsChatAttachment(file, extensions.value)) return '当前模型或工作台不支持此格式'
  const maxBytes = status.value?.max_file_bytes ?? 24 * 1024 * 1024
  if (file.bytes <= 0 || file.bytes > maxBytes) return '附件为空或超过大小限制'
  if (acceptsChatAttachment(file, workbenchTextExtensions) && file.bytes > 8 * 1024 * 1024) return '文本附件须在 8 MiB 以内'
  if (acceptsChatAttachment(file, imageExtensions) && !imageInputEnabled(file.mime)) return '图片附件须为 PNG 或 JPEG'
  return ''
}
function canStage(file: ChatResource, attached: ReadonlyMap<string, { resource: ChatResource }>) {
  const unavailable = attachmentUnavailableReason(file)
  if (unavailable) {
    report(new Error(`「${file.name}」：${unavailable}。`))
    return false
  }
  if (imageInputEnabled(file.mime) && [...attached.values()].filter(item => imageInputEnabled(item.resource.mime)).length >= maxWorkbenchImageCount) {
    report(new Error(`一轮最多添加 ${maxWorkbenchImageCount} 张图片。`))
    return false
  }
  return true
}
function stageFiles(files: File[]) {
  actionError.value = ''
  const next = new Map(staged.value)
  for (const file of files) {
    if (next.size >= maxFiles.value) { report(new Error('本轮已达到附件数量上限。')); break }
    const id = crypto.randomUUID()
    const mime = /\.png$/i.test(file.name) ? 'image/png' : /\.jpe?g$/i.test(file.name) ? 'image/jpeg' : file.type
    const resource = { id, version_id: id, name: file.name, bytes: file.size, mime }
    if (canStage(resource, next)) next.set(id, { file, resource })
  }
  staged.value = next
}
function stageAccountFiles(files: AccountFile[]) {
  actionError.value = ''
  const next = new Map(staged.value)
  for (const file of files) {
    if (next.has(file.version_id)) continue
    if (next.size >= maxFiles.value) { report(new Error('本轮已达到附件数量上限。')); break }
    if (canStage(file, next)) next.set(file.version_id, { resource: file, accountFile: file })
  }
  staged.value = next
}
function removeAttachment(id: string) {
  const next = new Map(staged.value)
  next.delete(id)
  staged.value = next
}
function clearPreview() {
  closeFileDiff()
  previewScope?.abort()
  previewScope = undefined
  if (previewImage.value) URL.revokeObjectURL(previewImage.value)
  previewVersionId.value = ''
  previewExpanded.value = false
  previewTrigger = undefined
  filePreview.value = undefined
  previewText.value = ''
  previewMarkup.value = ''
  previewHTML.value = ''
  previewImage.value = ''
  previewNote.value = ''
  fileError.value = ''
}
function closeFileDiff() {
  diffScope?.abort()
  diffScope = undefined
  diffOpen.value = false
  diffError.value = ''
  fileDiff.value = undefined
}
async function loadPatchDiff(change: NativePatchFileChange, signal: AbortSignal): Promise<FileDiffResult> {
  const current = workspace.value
  const session = sessionId.value
  if (!current || !session) throw new Error('会话已关闭。')
  const ids = [change.beforeId, change.afterId] as const
  for (const id of ids) {
    if (!id) continue
    const version = sessionFiles.value.find(file => file.id === id)
    if (!version || !localPatchFileIds.value.has(id)) throw new Error('此文件版本已不在当前会话的本机工作区。')
    assertFileDiffSize(version)
  }
  const [before, after] = await Promise.all(ids.map(id => id ? current.readConversationFile(session, id, signal) : undefined))
  const diff = await compareFileVersions(before, after)
  signal.throwIfAborted()
  if (current !== workspace.value || session !== sessionId.value || ids.some(id => id && !localPatchFileIds.value.has(id))) {
    throw new Error('文件版本已不可用。')
  }
  return diff
}
async function toggleFileDiff() {
  if (diffOpen.value) {
    closeFileDiff()
    return
  }
  const current = workspace.value
  const version = filePreview.value
  const parentId = previewParentId.value
  if (!current || !version || !parentId) return
  diffScope = new AbortController()
  const { signal } = diffScope
  diffOpen.value = true
  try {
    assertFileDiffSize(version)
    const metadata = sessionFiles.value.find(file => file.id === parentId) ?? cloudFilesByVersion.value.get(parentId)
    if (metadata?.bytes !== undefined) assertFileDiffSize({ bytes: metadata.bytes })
    const parent = await ensureVersion(parentId, signal)
    assertFileDiffSize(parent)
    signal.throwIfAborted()
    const [before, after] = await Promise.all([current.readFile(parent.id, signal), current.readFile(version.id, signal)])
    const result = await compareFileVersions(before, after)
    if (!signal.aborted) fileDiff.value = result
  } catch (error) {
    if (!signal.aborted) diffError.value = chatError(error)
  }
}
function openFiles() {
  projectFilesOpen.value = false
  if (!filesOpen.value) filePanelTrigger = document.activeElement instanceof HTMLElement ? document.activeElement : undefined
  filesOpen.value = true
}
function openProjectFiles() {
  if (!projectDetails.value || projectDetails.value.id !== activeProjectId.value) return
  filePanelTrigger = undefined
  clearPreview()
  filesOpen.value = false
  projectFilesOpen.value = true
}
async function closeProjectFiles() {
  projectFilesOpen.value = false
  await nextTick()
  if (!projectFilesOpen.value && !filesOpen.value) projectFileToggle.value?.focus({ preventScroll: true })
}
async function closeFiles() {
  const trigger = filePanelTrigger
  filePanelTrigger = undefined
  clearPreview()
  filesOpen.value = false
  await nextTick()
  if (filesOpen.value) return
  if (trigger?.isConnected && trigger !== document.body) trigger.focus({ preventScroll: true })
  if (!trigger || document.activeElement !== trigger) fileToggle.value?.focus({ preventScroll: true })
}
async function backToFiles() {
  const trigger = previewTrigger
  clearPreview()
  await nextTick()
  if (!filesOpen.value || previewVersionId.value) return
  if (trigger?.isConnected && trigger.closest('.native-file-lists')) trigger.focus({ preventScroll: true })
  if (!trigger || document.activeElement !== trigger) fileClose.value?.focus({ preventScroll: true })
}
function onFilePanelEscape() {
  if (!compactFiles.value && previewExpanded.value) {
    previewExpanded.value = false
    previewResize.value?.focus({ preventScroll: true })
  } else {
    void closeFiles()
  }
}
async function showVersion(id: string) {
  const current = workspace.value
  if (!current) return
  const trigger = document.activeElement
  clearPreview()
  previewTrigger = trigger instanceof HTMLElement ? trigger : undefined
  openFiles()
  previewVersionId.value = id
  previewNote.value = '正在读取文件…'
  const controller = new AbortController()
  const { signal } = controller
  previewScope = controller
  void nextTick(() => {
    if (!signal.aborted) previewBack.value?.focus({ preventScroll: true })
  })
  try {
    const version = await ensureVersion(id, signal)
    signal.throwIfAborted()
    filePreview.value = version
    previewNote.value = '正在读取本机文件…'
    const file = await current.readFile(id, signal)
    if (isWorkbenchHTML(file.name)) {
      if (file.size > maxWorkbenchHTMLPreviewBytes) {
        previewNote.value = '预览文件超过 2 MB，请下载原文件查看。'
        return
      }
      const html = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
      signal.throwIfAborted()
      previewHTML.value = html
    } else if (/\.docx$/i.test(file.name)) {
      const { renderDOCXPreview } = await import('@/components/workbench/chat/docxPreview')
      const html = await renderDOCXPreview(new Uint8Array(await file.arrayBuffer()), signal)
      signal.throwIfAborted()
      previewMarkup.value = html
    } else if (/\.(txt|md|json|csv)$/i.test(file.name)) {
      const text = await file.slice(0, 128 * 1024).text()
      signal.throwIfAborted()
      previewText.value = text + (file.size > 128 * 1024 ? '\n…' : '')
      previewNote.value = '文件内容为空。'
    } else if (/\.(png|jpe?g|webp)$/i.test(file.name)) {
      signal.throwIfAborted()
      const mime = /\.png$/i.test(file.name) ? 'image/png' : /\.webp$/i.test(file.name) ? 'image/webp' : 'image/jpeg'
      previewImage.value = URL.createObjectURL(file.slice(0, file.size, mime))
    } else if (/\.(xlsx|pptx)$/i.test(file.name)) {
      const { BrowserOfficeClient } = await import('@/workbench-native/office/client')
      signal.throwIfAborted()
      const reader = new BrowserOfficeClient()
      try {
        const action = /\.xlsx$/i.test(file.name) ? 'read_xlsx' : 'read_pptx'
        const result = await reader.run({ action, args: {}, source: { name: file.name, bytes: await file.arrayBuffer() } }, signal)
        signal.throwIfAborted()
        previewText.value = JSON.stringify(result.summary, null, 2)
      } finally { reader.dispose() }
    } else {
      previewNote.value = '下载原件查看此格式。'
    }
  } catch (error) {
    if (!signal.aborted) fileError.value = chatError(error)
  }
}
async function ensureVersion(id: string, signal?: AbortSignal): Promise<NativeFileVersion> {
  const manifest = cloudFilesByVersion.value.get(id)
  if (manifest?.state === 'revoked') throw new Error('此文件已彻底删除。')
  const local = await workspace.value?.getFileVersion(id)
  if (local?.cloud && revokedFileIds.value.has(local.cloud.versionId)) throw new Error('此文件已彻底删除。')
  if (local) return local
  if (manifest?.state === 'pending') throw new Error('请等待原浏览器上传此文件。')
  if (manifest?.state === 'local_unavailable') throw new Error('此文件仅保存在原浏览器。')
  if (!manifest || !sessionId.value || !deliveries.value) throw new Error('这个文件版本已删除。')
  return deliveries.value.hydrate(sessionId.value, manifest, signal ?? accountScope?.signal)
}
function download(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = name
  link.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
async function downloadVersion(file: NativeFileVersion) {
  fileError.value = ''
  try {
    const blob = await workspace.value?.readFile(file.id)
    if (blob) download(blob, file.name)
  } catch (error) { fileError.value = chatError(error) }
}
async function saveDraft(version: NativeFileVersion) {
  const current = workspace.value
  const account = auth.user?.id
  const signal = accountScope?.signal
  if (!current || !account || !signal || savingDraft.value || version.cloud || (standaloneAgent && version.inLibrary) || !localDraftIds.value.has(version.id)) return
  savingDraft.value = version.id
  fileError.value = ''
  try {
    if (standaloneAgent) await current.saveToLibrary(version.id)
    else {
      const file = await current.readFile(version.id, signal)
      const uploaded = await createNativeCloudFiles(account).upload(file, version.id, signal)
      signal.throwIfAborted()
      await current.rememberAccountFile(version.id, uploaded)
    }
    await refresh()
  } catch (error) {
    if (!signal.aborted && filePreview.value?.id === version.id) fileError.value = chatError(error)
  } finally {
    if (!signal.aborted) savingDraft.value = ''
  }
}
function onScroll() {
  const el = scroll.value
  follow.value = !el || el.scrollHeight - el.scrollTop - el.clientHeight < 72
}
function firstVisibleTurn(el: HTMLElement) {
  const top = el.getBoundingClientRect().top
  const turns = el.querySelectorAll<HTMLElement>('.native-turn')
  let low = 0
  let high = turns.length
  while (low < high) {
    const middle = Math.floor((low + high) / 2)
    if (turns[middle]!.getBoundingClientRect().bottom <= top) low = middle + 1
    else high = middle
  }
  return turns[low]
}
function returnToBottom() {
  follow.value = true
  if (scroll.value) scroll.value.scrollTop = scroll.value.scrollHeight
}
function answerText(message: Extract<NativeCheckPoint['messages'][number], { role: 'assistant' }>) {
  return message.content.map(part => part.type === 'text' ? part.text : '').join('')
}
function userText(message: Extract<NativeCheckPoint['messages'][number], { role: 'user' }>) {
  return typeof message.content === 'string' ? message.content : message.content
    .filter(part => part.type === 'text').map(part => part.text).join('')
}
async function downloadById(id: string) {
  try { await downloadVersion(await ensureVersion(id)) }
  catch (error) { report(error) }
}
</script>

<style scoped>
.native-workbench { display: flex; flex-direction: column; height: 100%; min-height: 0; }
.native-header {
  height: 50px;
  justify-content: space-between;
  gap: 12px;
  padding: 0 clamp(14px, 2.5vw, 28px);
  border-bottom: 1px solid var(--bc-border);
}
.native-title, .native-header-actions { display: flex; align-items: center; }
.native-title { min-width: 0; gap: 10px; }
.native-title span, .native-subtle { color: var(--bc-muted); font-size: 12px; }
.native-title span, .native-header-actions { flex: none; }
.native-header-actions { gap: 4px; }
.native-file-toggle[aria-expanded='true'] { background: var(--bc-bubble); }
.native-body { position: relative; display: flex; min-height: 0; flex: 1; }
.native-landing { overflow-y: auto; overscroll-behavior: contain; }
.native-landing .native-composer-seat {
  margin-block: auto;
  padding-block: 24px max(24px, min(10dvh, 110px));
}
.native-welcome {
  flex-direction: column;
  gap: 14px;
  margin: 0 0 clamp(20px, 4dvh, 34px);
  text-align: center;
}
.native-welcome img { width: 44px; height: 44px; }
.native-welcome h2 { margin: 0; font-size: clamp(22px, 4cqw, 30px); font-weight: 600; line-height: 1.25; }
.native-turn { margin: 16px 0 30px; }
.native-turn + .native-turn { margin-top: 32px; }
/* Keep loaded text, focusable controls and tool disclosures in the DOM. The
   browser skips layout/paint of offscreen turns and remembers measured sizes. */
@media screen {
  .native-turn-deferred:not(:focus-within) {
    content-visibility: auto;
    contain-intrinsic-block-size: auto 240px;
    overflow-clip-margin: 8px;
  }
}
.native-loaded-skills { display: flex; flex-wrap: wrap; align-items: center; gap: 5px 7px; color: var(--bc-muted); font-size: 12px; margin: 0 0 8px; }
.native-loaded-skills code { overflow-wrap: anywhere; }
.native-turn-response { display: flex; flex-direction: column; gap: 10px; min-width: 0; }
.native-turn .bs-chat-user-files button { min-width: 0; padding: 6px 10px; font-size: 13px; }
.native-turn .bs-chat-user-files button > svg { flex: none; }
.native-turn .bs-chat-user-files button > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.native-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 6px 10px; }
.native-steering { margin-bottom: 6px; }
.native-goal-mode { color: var(--bc-blue); gap: 5px; white-space: nowrap; }
.native-resume { padding: 14px; border-radius: 12px; background: var(--bc-fill); }
.native-resume p { margin-bottom: 8px; }
.native-turn-part + .native-turn-part { margin-top: 18px; }
.native-files {
  display: flex;
  flex-direction: column;
  flex: 0 0 clamp(280px, 28vw, 400px);
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  border-inline-start: 1px solid var(--bc-border);
  background: var(--bc-page);
}
.native-files-previewing { flex-basis: clamp(360px, 48%, 760px); }
.native-project-files { flex-basis: min(44%, clamp(290px, 32vw, 480px)); }
.native-files-expanded { flex-basis: 100%; border-inline-start: 0; }
.native-file-header, .native-file-heading, .native-file-row { display: flex; align-items: center; gap: 8px; min-width: 0; }
.native-file-header {
  flex: none;
  justify-content: space-between;
  min-height: 48px;
  padding: 8px 12px;
  border-bottom: 1px solid var(--bc-border);
  background: var(--bc-page);
}
.native-file-header h2, .native-file-lists h3 { font-weight: 600; }
.native-file-header-actions { display: flex; align-items: center; flex: none; gap: 4px; }
.native-preview-resize { display: flex; align-items: center; gap: 5px; white-space: nowrap; }
.native-expand-icon { transform: rotate(90deg); }
.native-file-lists { flex: 1; min-height: 0; overflow: auto; padding: 14px 16px; }
.native-file-lists section + section, .native-local-drafts { margin-top: 16px; padding-top: 12px; border-top: 1px solid var(--bc-border); }
.native-file-lists h3 { margin: 0 0 6px; }
.native-local-drafts summary { margin-bottom: 6px; cursor: pointer; }
.native-file-row h3 { flex: 1; margin: 0; }
.native-file-heading h2, .native-file-button { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.native-file-heading > button, .native-file-row > .bs-chat-text-button { flex: none; }
.native-file-row .native-file-button { flex: 1; }
.native-file-button { display: block; width: 100%; padding: 7px 8px; border-radius: 8px; text-align: start; }
.native-file-button:not(:disabled):hover { background: var(--bc-fill-2); }
.native-file-button:disabled { opacity: .6; cursor: default; }
.native-file-failed { color: var(--bc-warning, #b45309); }
.native-file-preview { display: flex; flex: 1; flex-direction: column; min-height: 0; }
.native-preview-actions {
  flex: none;
  padding: 6px 12px;
  border-bottom: 1px solid var(--bc-border);
}
.native-preview-content { display: flex; flex: 1; flex-direction: column; min-height: 0; overflow: auto; background: var(--bc-fill); }
.native-file-lists, .native-preview-content { overscroll-behavior: contain; scrollbar-width: thin; }
.native-preview-document { display: block; flex: 1; width: 100%; min-height: 0; border: 0; }
.native-preview-content :deep(.bso-html-preview iframe) { min-height: 0; }
.native-preview-text { margin: 0; padding: 16px; white-space: pre-wrap; overflow-wrap: anywhere; font-size: 13px; }
.native-preview-image { display: grid; place-items: center; min-height: 100%; padding: 16px; }
.native-preview-image img { display: block; max-width: 100%; height: auto; }
.native-preview-note, .native-file-error { padding: 12px 16px; }
@media (max-width: 820px) {
  .native-files { position: absolute; z-index: 10; inset: 0; border-inline-start: 0; }
}
@media (max-width: 767px) {
  .native-header { height: 44px; padding-inline: 12px; }
  .native-title span { display: none; }
}
@media (max-height: 400px) {
  .native-landing .native-composer-seat { padding-block: 12px; }
  .native-welcome { gap: 6px; margin-bottom: 10px; }
  .native-welcome img { width: 28px; height: 28px; }
}
@media (max-width: 460px) {
  .native-file-toggle { min-width: 32px; height: 32px; }
  .native-file-toggle-label { display: none; }
}
@media (max-width: 460px) and (min-height: 401px) {
  .native-welcome img { width: 38px; height: 38px; }
}
</style>
