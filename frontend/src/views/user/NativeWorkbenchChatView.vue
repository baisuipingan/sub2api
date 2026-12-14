<template>
  <div class="wb-page-surface bs-chat native-workbench">
      <div v-if="loading" class="bs-chat-startup" role="status">{{ t('workbench.chat.openingWorkspace') }}</div>
      <div v-else-if="startupError" class="bs-chat-startup">
        <p role="alert">{{ startupError }}</p>
        <button type="button" class="bs-chat-text-button" @click="initialize">{{ t('workbench.chat.reload') }}</button>
      </div>
      <template v-else>
        <!-- 单顶栏沉浸模式：同步完成时保持极简静谧，仅在同步中/异常/本地暂存时轻度提示 -->
        <Teleport v-if="workbenchTopbarTarget" :to="workbenchTopbarTarget">
          <div class="wb-topbar-content" :class="{ 'is-landing': landing && !projectDetails }">
            <div class="native-title">
              <h1 v-if="currentSession || projectDetails" :title="currentSession?.title || projectDetails?.name">{{ currentSession?.title || projectDetails?.name }}</h1>
              <span v-else class="wb-topbar-landing-label">{{ t('nav.workbenchChat') }}</span>
              <span v-if="currentSession?.archived" class="wb-archived-tag">{{ t('workbench.chat.archivedTag') }}</span>
              <RouterLink v-if="currentSession && projectDetails" :to="workbenchProjectRoute(projectDetails.id)" class="wb-project-crumb">
                <Icon name="folder" size="xs" aria-hidden="true" />
                <span>{{ projectDetails.name }}</span>
              </RouterLink>
              <span v-if="currentSession && showSyncBadge" class="wb-sync-pill" :class="`is-${conversationSyncStatus}`" role="status">{{ conversationSyncLabel }}</span>
              <span v-else-if="currentSession && conversationSyncLabel" class="sr-only" role="status">{{ conversationSyncLabel }}</span>
            </div>
            <div class="native-header-actions">
              <WorkbenchSessionMenu v-if="currentSession" :session="currentSession" v-bind="sessionMenuOptions(currentSession.id)" />
              <button v-if="projectDetails" ref="projectFileToggle" type="button" class="wb-header-pill native-file-toggle"
                :aria-label="t('workbench.chat.projectFiles')" :title="t('workbench.chat.projectFiles')" :aria-expanded="projectFilesOpen" :aria-controls="projectFilesOpen ? projectFilesPanelId : undefined"
                @click="projectFilesOpen ? closeProjectFiles() : openProjectFiles()">
                <Icon name="folder" size="sm" /><span class="native-file-toggle-label">{{ t('workbench.chat.projectFiles') }}</span>
              </button>
              <button ref="fileToggle" type="button" class="wb-header-pill native-file-toggle" :aria-label="t('workbench.chat.conversationFiles')" :title="t('workbench.chat.conversationFiles')" :aria-expanded="filesOpen" :aria-controls="filesOpen ? filePanelId : undefined" @click="filesOpen ? closeFiles() : openFiles()">
                <Icon name="document" size="sm" /><span class="native-file-toggle-label">{{ t('workbench.chat.conversationFiles') }}</span><span v-if="conversationFileCount" class="bs-chat-file-count">{{ conversationFileCount }}</span>
              </button>
            </div>
          </div>
        </Teleport>
        <header v-else class="bs-chat-header native-header" :class="{ 'is-landing': landing && !projectDetails }">
          <div class="native-title">
            <h1 v-if="currentSession || projectDetails" :title="currentSession?.title || projectDetails?.name">{{ currentSession?.title || projectDetails?.name }}</h1>
            <span v-if="currentSession?.archived" class="wb-archived-tag">{{ t('workbench.chat.archivedTag') }}</span>
            <RouterLink v-if="currentSession && projectDetails" :to="workbenchProjectRoute(projectDetails.id)" class="wb-project-crumb">
              <Icon name="folder" size="xs" aria-hidden="true" />
              <span>{{ projectDetails.name }}</span>
            </RouterLink>
            <span v-if="currentSession && showSyncBadge" class="wb-sync-pill" :class="`is-${conversationSyncStatus}`" role="status">{{ conversationSyncLabel }}</span>
            <span v-else-if="currentSession && conversationSyncLabel" class="sr-only" role="status">{{ conversationSyncLabel }}</span>
          </div>
          <div class="native-header-actions">
            <WorkbenchSessionMenu v-if="currentSession" :session="currentSession" v-bind="sessionMenuOptions(currentSession.id)" />
            <button v-if="projectDetails" ref="projectFileToggle" type="button" class="wb-header-pill native-file-toggle"
              :aria-label="t('workbench.chat.projectFiles')" :title="t('workbench.chat.projectFiles')" :aria-expanded="projectFilesOpen" :aria-controls="projectFilesOpen ? projectFilesPanelId : undefined"
              @click="projectFilesOpen ? closeProjectFiles() : openProjectFiles()">
              <Icon name="folder" size="sm" /><span class="native-file-toggle-label">{{ t('workbench.chat.projectFiles') }}</span>
            </button>
            <button ref="fileToggle" type="button" class="wb-header-pill native-file-toggle" :aria-label="t('workbench.chat.conversationFiles')" :title="t('workbench.chat.conversationFiles')" :aria-expanded="filesOpen" :aria-controls="filesOpen ? filePanelId : undefined" @click="filesOpen ? closeFiles() : openFiles()">
              <Icon name="document" size="sm" /><span class="native-file-toggle-label">{{ t('workbench.chat.conversationFiles') }}</span><span v-if="conversationFileCount" class="bs-chat-file-count">{{ conversationFileCount }}</span>
            </button>
          </div>
        </header>
        <NativeApprovalDialogs :active="active" :session-id="sessionId" />
        <div
          v-for="item in backgroundApprovalSessions"
          :key="item.id"
          class="native-bg-notice is-approval"
          role="status"
        >
          <span>后台对话「{{ item.title }}」正在等待你确认操作。</span>
          <RouterLink :to="sessionRoute(item.id)" class="wb-mono-btn is-ghost">前往处理</RouterLink>
        </div>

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

                    <!-- 无头像极简编辑风回复流（对齐 Grok 网页端），含直出任务清单与内联报错卡片 -->
                    <div
                      v-if="part.running || part.process.length || part.text || part.files.length || part.citations.length || part.error || part.elapsedMs !== undefined || part.canBranch"
                      class="wb-assistant-turn"
                      :class="{ 'is-latest': turnIndex === turnViews.length - 1 && index === turn.parts.length - 1, 'is-running': part.running }"
                    >
                      <TurnProcess
                        class="native-turn-response wb-assistant-body"
                        :has-process="part.process.length > 0"
                        :running="part.running"
                        :started-at="part.running && activePhase?.kind !== 'stopping' ? (turn.user.timestamp || activeStartedAt) : undefined"
                        :elapsed-ms="part.elapsedMs"
                        :progress-label="liveProgressLabel"
                      >
                        <template #process>
                          <template v-for="block in part.process" :key="block.id">
                            <NativeTurnActivity v-if="block.kind === 'activity'" :items="block.items" :previewable-file-ids="previewableFileIds"
                              :can-stop-child="part.running && !!turn.runId && activePhase?.kind !== 'stopping'"
                              @stop-child="turn.runId && runtime.stopChild(turn.runId, $event, sessionId)"
                              :local-patch-file-ids="localPatchFileIds" :load-patch-diff="loadPatchDiff" @preview="showVersion($event)" />
                            <div v-else class="bs-chat-step-commentary">
                              <ChatMarkdown :content="block.text" :files="fileLinks" @preview="showVersion($event.version_id)" />
                            </div>
                          </template>
                        </template>
                        <template #live>
                          <ChatMarkdown v-if="activeCommentary" class="bs-chat-step-commentary" :content="activeCommentary" :files="fileLinks" @preview="showVersion($event.version_id)" />
                        </template>

                        <!-- 流式渐进显影图像画布：生图进行中实时从模糊过渡至成图 -->
                        <NativeImageGenCanvas v-if="part.running && hasActiveLiveImages" :generations="activeLiveImages" />

                        <!-- 直出任务计划清单：运行中或中断待继续时无需翻 JSON 即可一目了然看到当前步骤 -->
                        <div
                          v-if="turn.plan?.length && index === turn.parts.length - 1 && (part.running || (resumable && turnIndex === turnViews.length - 1))"
                          class="wb-plan-inline"
                        >
                          <div class="wb-plan-head">
                            <span>执行计划</span>
                            <span class="wb-plan-progress">{{ turn.plan.filter(p => p.status === 'completed').length }}/{{ turn.plan.length }}</span>
                          </div>
                          <ol aria-label="任务计划" class="wb-plan-list">
                            <li v-for="(item, step) in turn.plan" :key="step" class="wb-plan-step" :class="`is-${item.status}`">
                              <span class="wb-plan-indicator" aria-hidden="true">
                                <Icon v-if="item.status === 'completed'" name="check" size="xs" />
                                <Icon v-else-if="item.status === 'in_progress'" name="refresh" size="xs" class="bs-chat-spin" />
                                <span v-else class="wb-plan-dot" />
                              </span>
                              <span class="wb-plan-desc">{{ item.description }}</span>
                            </li>
                          </ol>
                        </div>

                        <ResultSection
                          v-if="part.text || part.files.length || (part.running && activeOutput)"
                          class="bs-chat-assistant-message native-message"
                          :text="part.running && activeOutput ? [part.text, activeOutput].filter(Boolean).join('\n\n') : part.text"
                          :files="part.files"
                          :linked-files="fileLinks"
                          :citations="part.running ? undefined : part.citations"
                          :image-urls="galleryImageUrls"
                          :image-states="galleryImageStates"
                          :can-refine-image="!active && !pending && !checkingSession && Boolean(status?.image_enabled)"
                          @preview="showVersion($event.version_id)"
                          @preview-image="openImageLightbox($event)"
                          @refine-image="refineGeneratedImage($event)"
                          @download="downloadById($event.version_id)"
                          @reference="replyActions.get(part.id)?.showReference($event.id)"
                        />
                        <!-- 模型调用失败时直接在回复槽位展示清晰报错卡片，避免底部空白与误导性省略号 -->
                        <div v-if="!part.running && part.error" class="wb-reply-error" role="alert">
                          <div class="wb-reply-error-head">
                            <span class="wb-reply-error-icon" aria-hidden="true">!</span>
                            <span class="wb-reply-error-title">模型响应失败</span>
                          </div>
                          <p class="wb-reply-error-text">{{ part.error }}</p>
                          <div v-if="part.canRetryFailed" class="wb-reply-error-actions">
                            <button
                              type="button"
                              class="wb-mono-btn is-primary"
                              :disabled="active || pending || checkingSession || resumable"
                              @click="resendFailedTurn(part.user)"
                            >
                              重新发送
                            </button>
                          </div>
                        </div>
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
                  </div>
                </section>
                <div v-if="active && !hasLiveTurn" class="wb-assistant-turn is-latest is-running">
                  <NativeImageGenCanvas v-if="hasActiveLiveImages" :generations="activeLiveImages" />
                  <TurnProcess class="native-turn-response wb-assistant-body" :has-process="false" running :started-at="activeStartedAt" :progress-label="liveProgressLabel" />
                </div>
                <div v-if="checkpoint?.status === 'partial'" class="wb-resume-strip native-partial" role="status">
                  <div class="wb-resume-copy">
                    <span class="wb-resume-dot" aria-hidden="true" />
                    <p>{{ checkpoint.error || '这轮保留了已完成的内容，你可以继续追问。' }}</p>
                  </div>
                  <div v-if="canContinuePartial" class="wb-resume-actions">
                    <button type="button" class="wb-mono-btn is-primary" :disabled="pending || Boolean(runBlockedReason)" @click="continuePartialTurn()">
                      继续执行
                    </button>
                  </div>
                </div>
                <p v-else-if="checkpoint?.status === 'stopped' && !checkpoint.stopRequested" class="native-subtle">已停止这轮任务。</p>
                <!-- 轻量内联恢复条（替代原有突兀大灰块与冲突色按钮） -->
                <div v-if="!active && resumable" class="wb-resume-strip native-resume" role="status">
                  <div class="wb-resume-copy">
                    <span class="wb-resume-dot" aria-hidden="true" />
                    <p>
                      {{ resumeStripMessage }}
                      <template v-if="!checkpoint?.stopRequested && !checkpoint?.pending">{{ t('workbench.chat.newModelCallNotice') }}</template>
                    </p>
                  </div>
                  <div class="wb-resume-actions">
                    <button v-if="checkpoint?.stopRequested" type="button" class="wb-mono-btn is-primary" :disabled="pending || Boolean(runBlockedReason)" @click="resume(true)">确认停止状态</button>
                    <template v-else>
                      <button v-if="!pausedGoalTurn" type="button" class="wb-mono-btn is-primary" :disabled="pending || Boolean(runBlockedReason)" @click="resume()">
                        {{ checkpoint?.pending ? t('workbench.chat.resumeTask') : t('workbench.chat.retryCurrentStep') }}
                      </button>
                      <button type="button" class="wb-mono-btn is-ghost" :disabled="pending || Boolean(runBlockedReason)" @click="resume(true)">结束这轮</button>
                    </template>
                  </div>
                </div>
              </div>
            </div>

            <div class="bs-chat-composer-seat native-composer-seat">
              <button v-if="!landing && !follow && !previewExpanded" type="button" class="bs-chat-return-bottom" @click="returnToBottom">
                <Icon name="arrowDown" size="sm" />{{ t('workbench.chat.backToBottom') }}
              </button>
              <NativeWelcomeHero
                v-if="landing"
                section="header"
                :site-logo="siteLogo"
                :draft-project-unavailable="draftProjectUnavailable"
                :new-chat-route="sessionRoute()"
                :disabled="pending || Boolean(runBlockedReason) || checkingSession"
                @pick-prompt="applyQuickPrompt"
                @start-goal="startQuickGoal"
              />
              <div v-if="runBlockedReason" class="native-blocked-strip" role="status">
                <span>{{ runBlockedReason.message }}</span>
                <RouterLink
                  v-if="runBlockedReason.targetSessionId"
                  :to="sessionRoute(runBlockedReason.targetSessionId)"
                  class="wb-mono-btn is-ghost"
                >
                  查看运行中对话
                </RouterLink>
              </div>
              <div v-if="runtime.recoverableSteering.has(sessionId)" class="native-actions native-steering">
                <button type="button" class="bs-chat-text-button" @click="restoreSteeringDraft">{{ t('workbench.chat.restoreSteering') }}</button>
              </div>
              <NativeGoalControls v-if="goal" ref="goalControls" :key="sessionId"
                :goal="goal" :locked="active || Boolean(runBlockedReason) || pending || checkingSession"
                :own-run="goalRunning" :incomplete-turn="resumable"
                :can-continue="canContinueGoal"
                :change="changeGoal" :run="continueGoal" />
              <ChatComposer
                ref="composer"
                v-model="draft"
                :model="modelId"
                :effort="effort"
                v-model:web-search="webSearch"
                :models="models"
                :attachments="attachments"
                :busy="active"
                :stopping="activePhase?.kind === 'stopping'"
                :disabled="!active && (pending || resumable || Boolean(runBlockedReason) || checkingSession || draftProjectUnavailable)"
                :steering-pending="activeSteeringPending"
                :steering-disabled="!activeCheckpoint?.runId || activePhase?.kind === 'stopping' || draft.trim().length > 16_000"
                :commands="composerCommands"
                :command-menu-placement="landing ? 'below' : 'above'"
                :context-usage="landing ? undefined : contextUsage"
                :placeholder-override="draftMode && t(draftMode.kind === 'goal' ? 'workbench.chat.goalModePlaceholder' : 'workbench.chat.imageModePlaceholder')"
                :search-enabled="searchEnabled"
                :search-unavailable-reason="searchUnavailableReason"
                :search-price-per1000-usd="status?.search_price_per_1000_usd"
                :uploads-enabled="Boolean(model?.supports_tools)"
                :resources-enabled="Boolean(model?.supports_tools && status?.files_enabled)"
                :preparing-attachments="preparingAttachments"
                :max-files="maxFiles"
                :attachment-extensions="extensions"
                :attachment-availability="attachmentUnavailableReason"
                :error="composerErrorMessage"
                @update:model="handleUserModelChange"
                @update:effort="handleUserEffortChange"
                @send="submit"
                @steer="steer"
                @command="selectComposerCommand"
                @stop="runtime.stop(sessionId)"
                @files="stageFiles"
                @select-resources="stageAccountFiles"
                @remove-attachment="removeAttachment"
                @compact-context="compactIntoNewConversation"
              >
                <template v-if="draftMode" #mode>
                  <button type="button" class="bs-chat-text-button native-composer-mode" :aria-label="t(draftMode.kind === 'goal' ? 'workbench.chat.exitGoalMode' : 'workbench.chat.exitImageMode')"
                    :title="t(draftMode.kind === 'goal' ? 'workbench.chat.exitGoalMode' : 'workbench.chat.exitImageMode')"
                    :disabled="pending || active" @click="leaveComposerMode">
                    <Icon :name="draftMode.kind === 'goal' ? 'target' : 'sparkles'" size="sm" aria-hidden="true" />
                    {{ t(draftMode.kind === 'goal' ? 'workbench.chat.goalBadge' : 'workbench.chat.imageBadge') }}<Icon name="x" size="xs" aria-hidden="true" />
                  </button>
                </template>
              </ChatComposer>
              <NativeWelcomeHero
                v-if="landing"
                section="suggestions"
                :image-available="imageModeAvailable"
                @start-image="startQuickImage"
                :draft-project-unavailable="draftProjectUnavailable"
                :new-chat-route="sessionRoute()"
                :disabled="pending || Boolean(runBlockedReason) || checkingSession"
                @pick-prompt="applyQuickPrompt"
                @start-goal="startQuickGoal"
              />
            </div>
          </div>

          <ProjectFilesDrawer v-if="projectFilesOpen && projectDetails && workspace" :id="projectFilesPanelId"
            class="native-files native-project-files" :project="projectDetails" :workspace="workspace"
            :sync="projectSync" :can-enable-sync="status?.files_enabled === true" @close="closeProjectFiles" />
          <NativeConversationFilesDrawer
            v-if="filesOpen"
            ref="drawerControls"
            :panel-id="filePanelId"
            :preview-version-id="previewVersionId"
            :preview-expanded="previewExpanded"
            :preview-name="previewName"
            :preview-parent-id="previewParentId"
            :compact-files="compactFiles"
            :file-preview="filePreview"
            :uploads-enabled="status?.uploads_enabled"
            :local-draft-ids="localDraftIds"
            :saving-draft="savingDraft"
            :delivery-failures="deliveryFailures"
            :retrying-sync="retryingSync"
            :diff-open="diffOpen"
            :file-diff="fileDiff"
            :diff-error="diffError"
            :preview-markup="previewMarkup"
            :preview-h-t-m-l="previewHTML"
            :preview-image="previewImage"
            :preview-text="previewText"
            :preview-note="previewNote"
            :file-error="fileError"
            :conversation-file-count="conversationFileCount"
            :conversation-file-groups="conversationFileGroups"
            :local-drafts="localDrafts"
            :revoked-file-ids="revokedFileIds"
            :file-sync-label="fileSyncLabel"
            @escape="onFilePanelEscape"
            @back="backToFiles"
            @close="closeFiles"
            @update:preview-expanded="previewExpanded = $event"
            @download="downloadVersion"
            @toggle-diff="toggleFileDiff"
            @save-draft="saveDraft"
            @retry-sync="retrySync"
            @select-version="showVersion"
          />
        </div>
      </template>

    <BaseDialog :show="deleteOpen" :title="t('workbench.chat.deleteTitle')" width="narrow" @close="cancelDelete">
      <div class="space-y-3 text-sm">
        <p>{{ t('workbench.chat.deleteDesc') }}</p>
        <p v-if="deletePreviewLoading" class="native-subtle" role="status">{{ t('workbench.chat.checkingFiles') }}</p>
        <label v-else-if="exclusiveFiles !== 0" class="flex items-center gap-2">
          <input v-model="keepFiles" type="checkbox" :disabled="pending" />
          {{ exclusiveFiles === undefined ? t('workbench.chat.keepUploadedFiles') : t('workbench.chat.keepExclusiveFiles', { count: exclusiveFiles }) }}
        </label>
        <p v-if="deleteError" class="bs-chat-small-error" role="alert">{{ deleteError }}</p>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-secondary" :disabled="pending" @click="cancelDelete">{{ t('common.cancel') }}</button>
          <button type="button" class="btn btn-danger" :disabled="pending || deletePreviewLoading" @click="removeConversation">{{ pending ? t('workbench.chat.deleting') : t('common.delete') }}</button>
        </div>
      </template>
    </BaseDialog>
    <ChatExportDialog v-if="chatExportOpen" :show="chatExportOpen" :title="currentSession?.title" :messages="exportMessages" @close="chatExportOpen = false" />
    <ImageLightboxModal
      :show="lightboxShow"
      :file="lightboxFile"
      :image-url="lightboxFile ? galleryImageUrls[lightboxFile.version_id] : undefined"
      :can-refine="!active && !pending && !checkingSession && Boolean(status?.image_enabled)"
      @close="lightboxShow = false"
      @download="downloadById($event.version_id)"
      @refine="refineGeneratedImage($event)"
    />
    <BaseDialog :show="renameOpen" :title="t('workbench.chat.renameTitle')" @close="renameOpen = false">
      <form class="native-actions" @submit.prevent="renameConversation">
        <input v-model="newTitle" class="input" maxlength="100" :aria-label="t('workbench.chat.renameLabel')" required />
        <button type="submit" class="btn btn-primary btn-sm" :disabled="pending || !newTitle.trim()">{{ t('common.save') }}</button>
      </form>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, inject, nextTick, onBeforeUnmount, ref, shallowRef, toRaw, useId, watch, type ComponentPublicInstance } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useMediaQuery } from '@vueuse/core'
import { refreshAuthTokens } from '@/api/tokenRefresh'
import { workbenchChatApi, type AccountFile } from '@/api/workbenchChat'
import { forgetWorkbenchConversation, workbenchConversationRoute as sessionRoute, workbenchProjectRoute } from '@/router/workbenchConversation'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import ChatComposer from '@/components/workbench/chat/ChatComposer.vue'
import type { ComposerCommand } from '@/components/workbench/chat/composerCommands'
import { buildContextHandoffPrompt, computeNativeContextUsage } from '@/components/workbench/chat/contextUsage'
import ChatMarkdown from '@/components/workbench/chat/ChatMarkdown.vue'
import NativeApprovalDialogs from '@/components/workbench/chat/NativeApprovalDialogs.vue'
import NativeConversationFilesDrawer from '@/components/workbench/chat/NativeConversationFilesDrawer.vue'
import NativeWelcomeHero from '@/components/workbench/chat/NativeWelcomeHero.vue'
import ProjectFilesDrawer from '@/components/workbench/chat/ProjectFilesDrawer.vue'
import ChatExportDialog from '@/components/workbench/chat/ChatExportDialog.vue'
import ResultSection from '@/components/workbench/chat/ResultSection.vue'
import NativeImageGenCanvas from '@/components/workbench/chat/NativeImageGenCanvas.vue'
import ImageLightboxModal from '@/components/workbench/chat/ImageLightboxModal.vue'
import NativeTurnActivity from '@/components/workbench/chat/NativeTurnActivity.vue'
import NativeReplyActions from '@/components/workbench/chat/NativeReplyActions.vue'
import NativeUserMessage from '@/components/workbench/chat/NativeUserMessage.vue'
import TurnProcess from '@/components/workbench/chat/TurnProcess.vue'
import { workbenchTopbarTargetKey } from '@/components/layout/shell'
import { useAppStore, useAuthStore } from '@/stores'
import { useNativeWorkbenchStore } from '@/stores/nativeWorkbench'
import { useWorkbenchStore } from '@/stores/workbench'
import { useNativeFilePreview } from '@/composables/useNativeFilePreview'
import { chatError } from '@/utils/workbenchChatError'
import { sanitizeUrl } from '@/utils/url'
import { generateUUID } from '@/utils/uuid'
import { acceptsChatAttachment, type ChatArtifact, type ChatCitation, type ChatMessage, type ChatModel, type ChatResource, type ChatStatus } from '@/types/workbenchChat'
import { deleteModelOperation } from '@/workbench-native/modelTransport'
import { activityReferences, nativeSegmentAnswer, projectCheckpoint, splitNativeTurn,
  type NativePresentedCheckPoint, type NativePresentedTurn } from '@/workbench-native/presentation'
import type { NativeCheckPoint, NativeRunPolicy, NativeRunInput } from '@/workbench-native/protocol'
import { resolveEffectiveImageGenPolicy } from '@/workbench-native/imageGenConfig'
import { defaultBrowserMaxModelCalls, defaultBrowserMaxToolCalls, defaultBrowserRunLimitMode } from '@/workbench-native/runLimits'
import { imageInputEnabled, maxWorkbenchImageCount } from '@/workbench-native/images'
import type { NativeFileVersion, NativeSession, NativeWorkspace, NativeWorkspaceProject } from '@/workbench-native/workspace'
import { acquireSharedNativeWorkspace, type SharedNativeWorkspaceLease } from '@/workbench-native/workspace/shared'
import { assertWorkbenchAccountToken, createNativeCloudFiles, createWorkbenchAccountRequest, type NativeCloudResource } from '@/workbench-native/workspace/cloud'
import { createNativeConversationSync, selectedConversationTurns, syncTurnPresentation, type NativeConversationFile, type NativeConversationSyncStatus } from '@/workbench-native/workspace/conversationSync'
import { createNativeDeliveries } from '@/workbench-native/workspace/deliveries'
import { createNativeProjectCloudSync, type NativeProjectCloudSync } from '@/workbench-native/workspace/projectCloudSync'
import WorkbenchSessionMenu from '@/components/workbench/chat/WorkbenchSessionMenu.vue'
import NativeGoalControls from '@/components/workbench/chat/NativeGoalControls.vue'
import { goalTextLimit, type NativeGoalChange, type NativeGoalRef, type NativeWorkspaceGoal } from '@/workbench-native/workspace/goal'
import { preserveNativeSkillDraft, takeNativeSkillDraft, type NativeSkillDraftAttachment } from '@/workbench-native/skillDraft'
import { selectNativeExtensions } from '@/workbench-native/extensions/catalog'
import { getNativeExtensionPolicy, nativeGrantAllowed, type NativeExtensionPolicy } from '@/workbench-native/extensions/policy'
import type { NativeConversationChange } from '@/workbench-native/workspace/conversationRecord'
import { workbenchTextExtensions } from '@/utils/workbenchTextFiles'
import '@/components/workbench/chat/chat.css'

const { t } = useI18n()
const workbenchTopbarTarget = inject(workbenchTopbarTargetKey, ref<HTMLElement | null>(null))
const app = useAppStore()
const auth = useAuthStore()
const runtime = useNativeWorkbenchStore()
const workbenchStore = useWorkbenchStore()
const route = useRoute()
const router = useRouter()
const workspace = shallowRef<NativeWorkspace>()
let workspaceLease: SharedNativeWorkspaceLease | undefined
const projectSync = shallowRef<NativeProjectCloudSync>()
const conversationSync = shallowRef<ReturnType<typeof createNativeConversationSync>>()
const deliveries = shallowRef<ReturnType<typeof createNativeDeliveries>>()
const status = shallowRef<ChatStatus>()
const sessions = ref<NativeSession[]>([])
const models = ref<ChatModel[]>([])
const catalogDefaultModel = ref('')
const modelId = ref('')
const effort = ref('')
const searchPreference = ref(true)
const explicitSearchPreference = ref(false)
const conversationSearchPreference = ref<boolean>()
const loading = ref(true)
const pending = ref(false)
const startupError = ref('')
const actionError = ref('')
const composer = ref<InstanceType<typeof ChatComposer>>()
const goalControls = ref<InstanceType<typeof NativeGoalControls>>()
const draftMode = shallowRef<{ kind: 'goal'; current?: NativeGoalRef } | { kind: 'image' }>()
const extensionPolicy = shallowRef<NativeExtensionPolicy>()
const extensionCatalogRevision = ref(0)
const draft = ref('')
const sessionFiles = ref<NativeFileVersion[]>([])
const staged = shallowRef(new Map<string, NativeSkillDraftAttachment>())
const sessionDrafts = new Map<string, string>()
let activeDraftKey = ''
let pendingHandoffDraft = ''
let justCreatedSessionId = ''
function sessionDraftKey(userId: number | undefined, id: string, projectId: string | undefined) {
  if (!userId) return ''
  return `${userId}:${id || '__new__'}:${id ? '' : (projectId || '')}`
}
const preparingAttachments = ref(false)
const diskCheckpoint = shallowRef<NativePresentedCheckPoint>()
const goal = shallowRef<NativeWorkspaceGoal>()
let autoGoalTimer: ReturnType<typeof setTimeout> | undefined
let autoGoalSession = ''
const projectFilesOpen = ref(false)
const compactFiles = useMediaQuery('(max-width: 820px)')
const filePanelId = useId()
const projectFilesPanelId = useId()
const fileToggle = ref<HTMLButtonElement>()
const projectFileToggle = ref<HTMLButtonElement>()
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
const committedTurnIds = computed(() => new Set(conversationChanges.value.flatMap(change => change.kind === 'turn' ? [change.turn.id] : [])))
const conversationSyncStatus = computed(() => conversationSyncStates.value[sessionId.value] ?? 'local_only')
const canArchive = computed(() => conversationSyncStatus.value === 'synced')
const canRetrySync = computed(() => conversationSyncStatus.value === 'pending' || conversationSyncStatus.value === 'offline' ||
  !!deliveryError.value || Object.keys(deliveryFailures.value).length > 0 ||
  cloudConversationFiles.value.some(file => file.state === 'pending' && sessionFiles.value.some(local => local.id === file.version_id)))
const showSyncBadge = computed(() =>
  checkingSession.value || retryingSync.value || !!deliveryError.value ||
  Object.keys(deliveryFailures.value).length > 0 ||
  cloudConversationFiles.value.some(file => file.state === 'pending') ||
  conversationSyncStatus.value !== 'synced',
)
const conversationSyncLabel = computed(() => {
  if (checkingSession.value) return t('workbench.sync.checking')
  if (retryingSync.value) return t('workbench.sync.retrying')
  if (deliveryError.value || Object.keys(deliveryFailures.value).length) return t('workbench.sync.uploadFailed')
  if (cloudConversationFiles.value.some(file => file.state === 'pending')) return uploadInProgress.value ? t('workbench.sync.uploadingFiles') : t('workbench.sync.pendingUpload')
  switch (conversationSyncStatus.value) {
    case 'synced': return t('workbench.sync.synced')
    case 'pending': return t('workbench.sync.pendingLocal')
    case 'offline': return t('workbench.sync.offline')
    default: return t('workbench.sync.localTemp')
  }
})
const defaultMaxConcurrentRuns = 3
const currentRun = computed(() => {
  if (typeof runtime.getSessionRun === 'function') {
    return sessionId.value ? runtime.getSessionRun(sessionId.value) : undefined
  }
  return runtime.sessionId === sessionId.value ? runtime : undefined
})
const active = computed(() => Boolean(currentRun.value?.busy))
const activeOutput = computed(() => currentRun.value?.output ?? '')
const activeCommentary = computed(() => currentRun.value?.commentary ?? '')
const activePhase = computed(() => currentRun.value?.phase)
const activeStartedAt = computed(() => currentRun.value?.startedAt)
const activeLiveImages = computed(() => currentRun.value?.liveImageGenerations ?? {})
const hasActiveLiveImages = computed(() =>
  Object.values(activeLiveImages.value).some(item => item.phase === 'starting' || item.phase === 'partial'),
)
const activeSteeringPending = computed(() => currentRun.value?.steeringPending ?? false)
const activeCheckpoint = computed(() => currentRun.value?.checkpoint)
const runBlockedReason = computed<{ message: string; targetSessionId?: string } | undefined>(() => {
  if (active.value) return undefined
  const pid = activeProjectId.value
  if (pid && typeof runtime.runningProjectSessionId === 'function') {
    const occupiedId = runtime.runningProjectSessionId(pid)
    if (occupiedId && occupiedId !== sessionId.value) {
      return { message: '当前项目已有另一条对话正在运行，避免并发修改同一项目文件。', targetSessionId: occupiedId }
    }
  }
  const atCapacity = typeof runtime.atCapacity === 'boolean' ? runtime.atCapacity : runtime.busy
  if (atCapacity) {
    const limit = runtime.maxConcurrentRuns ?? defaultMaxConcurrentRuns
    const targetSessionId = typeof runtime.getSessionRun === 'function'
      ? runtime.runningSessionIds?.[0]
      : (runtime.sessionId || undefined)
    const message = typeof runtime.getSessionRun === 'function'
      ? `当前标签页已有 ${limit} 个对话并行运行，等待其中一项完成或停止后再发新消息。`
      : '当前标签页已有其他对话正在运行，请等待完成或停止后再发新消息。'
    return { message, targetSessionId }
  }
  return undefined
})
const backgroundApprovalSessions = computed(() => {
  const ids = runtime.waitingApprovalSessionIds ?? []
  return ids
    .filter(id => id && id !== sessionId.value)
    .map(id => ({
      id,
      title: sessions.value.find(item => item.id === id)?.title || '后台对话',
    }))
})
const landing = computed(() => !currentSession.value && !active.value)
const siteLogo = computed(() => sanitizeUrl(app.siteLogo || '', { allowRelative: true, allowDataUrl: true }) || '/logo.svg')
const checkpoint = computed(() => active.value && activeCheckpoint.value ? activeCheckpoint.value : diskCheckpoint.value)
const resumable = computed(() => !active.value && (checkpoint.value?.stopRequested || checkpoint.value?.status === 'running' || checkpoint.value?.status === 'interrupted'))
const goalRunning = computed(() => active.value && !!goal.value?.lastRunId && goal.value.lastRunId === activeCheckpoint.value?.runId)
const pausedGoalTurn = computed(() => goal.value?.status === 'paused' && goal.value.lastRunId === checkpoint.value?.runId)
const turns = computed(() => syncTurnPresentation(active.value && activeCheckpoint.value ? (currentRun.value?.turns ?? []) : diskCheckpoint.value?.turns ?? [], conversationChanges.value))
const hasLiveTurn = computed(() => active.value && !!activeCheckpoint.value && turns.value.at(-1)?.runId === activeCheckpoint.value.runId)
const syncedFailedErrors = computed(() => {
  const map = new Map<string, string>()
  for (const turn of selectedConversationTurns(conversationChanges.value)) {
    if (turn.status === 'failed' && turn.error_summary) {
      map.set(turn.id, turn.error_summary)
    }
  }
  return map
})
const activeSessionRuntimeError = computed(() => currentRun.value?.error ?? '')
const latestFailedTurnError = computed(() => {
  if (active.value || resumable.value) return ''
  if (activeSessionRuntimeError.value) return activeSessionRuntimeError.value
  if (checkpoint.value?.status === 'failed') return checkpoint.value.error || '模型调用失败，请稍后重试。'
  return ''
})
const turnViews = computed(() => {
  const legacyTurnsAt = new Map<number, number>()
  return turns.value.map((turn, index, all) => {
    const segments = splitNativeTurn(turn)
    const last = segments.length - 1
    const isLastTurn = index === all.length - 1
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
    const turnError = (() => {
      if (isLastTurn && latestFailedTurnError.value) {
        if (!checkpoint.value?.runId || !turn.runId || turn.runId === checkpoint.value.runId) {
          return latestFailedTurnError.value
        }
      }
      if (turn.runId) return syncedFailedErrors.value.get(turn.runId) || ''
      return ''
    })()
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
        const running = isLast && hasLiveTurn.value && isLastTurn
        const partError = isLast && !running ? turnError : ''
        return {
          ...segment, ...nativeSegmentAnswer(segment.items),
          process: groupProcessItems(segment.items), files: partFiles, citations,
          running,
          error: partError,
          canRetryFailed: Boolean(partError && isLastTurn && !active.value && !resumable.value && userText(segment.user).trim()),
          elapsedMs: isLast ? turn.durationMs : undefined,
          canBranch: isLast && !!turn.runId && committedTurnIds.value.has(turn.runId),
        }
      }),
    }
  })
})
const latestTurnShowsInlineError = computed(() => Boolean(
  latestFailedTurnError.value && turnViews.value.at(-1)?.parts.some(part => Boolean(part.error)),
))
const liveProgressLabel = computed(() => {
  const phase = activePhase.value
  switch (phase?.kind) {
    case 'reasoning': return '模型正在推理…'
    case 'streaming-answer': return activeOutput.value || activeCommentary.value ? undefined : '正在接收回答…'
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
    canPin: !currentSession.value?.archived,
    canBranch: !!latestBranchableTurnId.value,
    canArchive: canArchive.value,
    canExport: exportMessages.value.length > 0,
    canRetrySync: canRetrySync.value,
  }
}
const model = computed(() => models.value.find(m => m.id === modelId.value))
const imageModeAvailable = computed(() => {
  void extensionCatalogRevision.value
  return Boolean(model.value?.supports_tools && resolveEffectiveImageGenPolicy(auth.user?.id, status.value)?.enabled)
})
const composerCommands = computed<ComposerCommand[]>(() => {
  const commands: ComposerCommand[] = [{
    id: 'goal', label: '/goal', icon: 'target', aliases: ['目标', '目标模式'],
    description: goal.value && goal.value.status !== 'completed' ? '查看或管理当前目标' : '设置要持续推进的目标',
  }]
  const account = auth.user?.id
  void extensionCatalogRevision.value
  if (imageModeAvailable.value) {
    commands.push({ id: 'image', label: '/image', icon: 'sparkles', aliases: ['生图', 'imagegen'],
      description: t('workbench.chat.imageCommand') })
  }
  const policy = extensionPolicy.value
  if (!account || !policy) return commands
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
const canContinueGoal = computed(() => !active.value && !runBlockedReason.value && !pending.value && !checkingSession.value &&
  !checkpoint.value?.stopRequested &&
  (resumable.value ? !!goal.value?.lastRunId && checkpoint.value?.runId === goal.value.lastRunId : !!model.value))
// 当任务因上限、截断或死循环保护提前停在 partial 时，提供一键「继续执行」（不覆盖输入框草稿）
const canContinuePartial = computed(() => Boolean(
  checkpoint.value?.status === 'partial' &&
  !active.value &&
  !runBlockedReason.value &&
  !resumable.value &&
  !checkingSession.value &&
  !draftProjectUnavailable.value &&
  !checkpoint.value?.pending &&
  policy(),
))
// 恢复状态条已承接 checkpoint.error 时不再在输入框底部重复显示第二遍报错
const resumeStripMessage = computed(() => {
  if (checkpoint.value?.stopRequested) return '远端停止状态待确认。'
  if (pausedGoalTurn.value) return '当前目标已暂停，可从输入框上方恢复。'
  if (checkpoint.value?.error) return checkpoint.value.error
  return '上一轮任务在检查点处中断，可继续执行或结束本轮。'
})
const composerErrorMessage = computed(() => {
  if (actionError.value) return actionError.value
  // 当最新失败轮次已在助手回复位内联展示报错卡片时，不再在底部输入框重复显示第二遍错误
  if (latestTurnShowsInlineError.value) return ''
  if (activeSessionRuntimeError.value && !resumable.value) return activeSessionRuntimeError.value
  // partial 的原因已在对话区的提示行展示，不再在输入框底部重复
  if (!resumable.value && checkpoint.value?.status !== 'partial' && checkpoint.value?.error) return checkpoint.value.error
  return ''
})
const contextUsage = computed(() => computeNativeContextUsage({
  model: model.value,
  messages: checkpoint.value?.messages,
  turns: turns.value,
  draft: draft.value,
  canCompact: turns.value.length > 0 && !active.value && !pending.value,
}))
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
const {
  filesOpen, previewVersionId, previewExpanded, filePreview, previewName, previewParentId,
  previewMarkup, previewHTML, previewText, previewImage, previewNote, fileError,
  diffOpen, fileDiff, diffError, savingDraft, drawerControls,
  clearPreview, openFiles, closeFiles, backToFiles, resetPanelTrigger, onFilePanelEscape,
  showVersion, loadPatchDiff, toggleFileDiff, downloadVersion, downloadById, saveDraft,
  reconcileAfterRefresh,
} = useNativeFilePreview({
  workspace,
  deliveries,
  sessionId,
  accountId: computed(() => auth.user?.id),
  getAccountSignal: () => accountScope?.signal,
  sessionFiles,
  cloudConversationFiles,
  cloudFilesByVersion,
  fileLinks,
  revokedFileIds,
  localDraftIds,
  localPatchFileIds,
  compactFiles,
  fileToggle,
  projectFilesOpen,
  onRefresh: () => refresh(),
  onReportError: report,
})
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
  runtime.setViewedSession?.('')
  selectionScope?.abort()
  loading.value = true
  if (typeof runtime.stopForeignAccountRuns === 'function') {
    await runtime.stopForeignAccountRuns(account)
  } else if (runtime.busy && runtime.accountId !== account) {
    await runtime.stopAndWait()
  }
  if (revision !== initializeRevision) return
  sessionDrafts.clear()
  activeDraftKey = sessionDraftKey(account, sessionId.value, draftProjectId.value)
  unobserve?.()
  projectSync.value?.close()
  projectSync.value = undefined
  workspaceLease?.release()
  workspaceLease = undefined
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
  draftMode.value = undefined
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
    const lease = await acquireSharedNativeWorkspace(account)
    if (signal.aborted) { lease.release(); return }
    workspaceLease = lease
    const opened = lease.workspace
    workspace.value = opened
    projectSync.value = createNativeProjectCloudSync(account, opened)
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
    catalogDefaultModel.value = catalog?.default_model ?? ''
    if (!applyRememberedPolicy(false)) {
      applyPreferredOrDefaultModel()
    }
    const sync = createNativeConversationSync(account, opened, {
      policy, beforeDelete: cleanupModelOperations,
      async onDeleted(id) {
        forgetWorkbenchConversation(account, id)
        if (runtime.isSessionBusy ? runtime.isSessionBusy(id) : (runtime.sessionId === id && runtime.busy)) {
          await runtime.stopAndWait(id)
        }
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
    deliveries.value = createNativeDeliveries(account, opened)
    unobserve = opened.observe(event => {
      if (event.type === 'deleted' && event.projectId && event.sessionId === sessionId.value && !active.value) {
        forgetWorkbenchConversation(account, event.sessionId)
        void router.replace(sessionRoute()).catch(report)
        return
      }
      if (event.type === 'project') {
        if (event.deleted && event.projectId === activeProjectId.value) projectFilesOpen.value = false
        if (event.deleted && event.projectId === draftProjectId.value) {
          void router.replace(sessionRoute()).catch(report)
        }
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
    if (catalog && !models.value.length) actionError.value = '工作台暂无可用的 Responses 模型，请检查工作台分组和模型路由。'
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
  const blocked = queue.find(item => item.blockedReason)
  if (blocked?.blockedReason) actionError.value = `对话保存在本机。同步失败：${blocked.blockedReason}`
  reconcileAfterRefresh(files)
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
watch(sessionId, id => {
  runtime.setViewedSession?.(id)
}, { immediate: true })

// 按用户持久化模型与推理深度偏好，仅在用户主动切换时保存，打开历史旧对话不会覆盖
function modelPreferenceKey(userId: number | undefined): string {
  return userId ? `hahacode:workbench:model-pref:${userId}` : ''
}
function readModelPreference(userId: number | undefined): { modelId: string; reasoning: string } | undefined {
  const key = modelPreferenceKey(userId)
  if (!key) return undefined
  try {
    const raw = localStorage.getItem(key)
    if (!raw) return undefined
    const parsed = JSON.parse(raw) as { modelId?: unknown; reasoning?: unknown }
    if (typeof parsed?.modelId !== 'string') return undefined
    return { modelId: parsed.modelId, reasoning: typeof parsed.reasoning === 'string' ? parsed.reasoning : '' }
  } catch {
    return undefined
  }
}
function saveModelPreference(userId: number | undefined, nextModelId: string, nextReasoning: string) {
  const key = modelPreferenceKey(userId)
  if (!key || !nextModelId) return
  try {
    localStorage.setItem(key, JSON.stringify({ modelId: nextModelId, reasoning: nextReasoning }))
  } catch { /* 浏览器禁止存储时保持会话内有效 */ }
}
function applyPreferredOrDefaultModel() {
  const saved = readModelPreference(auth.user?.id)
  if (saved?.modelId && models.value.some(item => item.id === saved.modelId)) {
    modelId.value = saved.modelId
    if (saved.reasoning && model.value?.reasoning_efforts?.includes(saved.reasoning)) {
      effort.value = saved.reasoning
    }
    return
  }
  modelId.value = models.value.find(m => m.id === catalogDefaultModel.value)?.id ?? models.value[0]?.id ?? ''
}
function handleUserModelChange(nextModelId: string) {
  modelId.value = nextModelId
  saveModelPreference(auth.user?.id, nextModelId, effort.value)
}
function handleUserEffortChange(nextEffort: string) {
  effort.value = nextEffort
  saveModelPreference(auth.user?.id, modelId.value, nextEffort)
}

watch(sessionId, (nextId) => {
  const newlyCreated = Boolean(nextId && nextId === justCreatedSessionId)
  if (newlyCreated) justCreatedSessionId = ''
  const nextDraftKey = sessionDraftKey(auth.user?.id, nextId, draftProjectId.value)
  if (activeDraftKey) {
    if (newlyCreated) sessionDrafts.delete(activeDraftKey)
    else if (draft.value.trim()) sessionDrafts.set(activeDraftKey, draft.value)
    else sessionDrafts.delete(activeDraftKey)
  }
  activeDraftKey = nextDraftKey
  if (newlyCreated && nextDraftKey) sessionDrafts.delete(nextDraftKey)

  autoGoalSession = ''
  draftMode.value = undefined
  actionError.value = ''
  renameOpen.value = false
  chatExportOpen.value = false
  staged.value = new Map()
  const handoff = pendingHandoffDraft
  pendingHandoffDraft = ''
  draft.value = handoff || (!newlyCreated && nextDraftKey ? (sessionDrafts.get(nextDraftKey) ?? '') : '')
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
  void openConversation(!newlyCreated, newlyCreated)
})
onBeforeRouteLeave(to => {
  if (to.name === 'WorkbenchSkills' && auth.user?.id && !pending.value) {
    preserveNativeSkillDraft(auth.user.id, sessionId.value || undefined, draft.value, staged.value, draftProjectId.value)
  }
})
watch(draftProjectId, (current, previous) => {
  if (sessionId.value || current === previous) return
  if (activeDraftKey) {
    if (draft.value.trim()) sessionDrafts.set(activeDraftKey, draft.value)
    else sessionDrafts.delete(activeDraftKey)
  }
  activeDraftKey = sessionDraftKey(auth.user?.id, '', current)
  draftMode.value = undefined
  draft.value = activeDraftKey ? (sessionDrafts.get(activeDraftKey) ?? '') : ''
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
watch(() => [activeOutput.value, activeCommentary.value, activePhase.value, turnViews.value], async () => {
  if (!follow.value) return
  await nextTick()
  if (scroll.value && follow.value) scroll.value.scrollTop = scroll.value.scrollHeight
})
watch(active, (running, wasRunning) => {
  if (running || !wasRunning) return
  if (activeCheckpoint.value && currentRun.value?.accountId === auth.user?.id) {
    diskCheckpoint.value = activeCheckpoint.value
  }
  void refresh().catch(report)
  void pumpSync()
})
watch(() => runtime.completedRunCounter, () => {
  if (runtime.completedRunCounter === undefined) return
  void refresh().catch(report)
  void pumpSync()
})
watch(() => runtime.busy, (busy, wasBusy) => {
  if (typeof runtime.getSessionRun === 'function' || busy || !wasBusy) return
  if (runtime.sessionId === sessionId.value && runtime.accountId === auth.user?.id && runtime.checkpoint) {
    diskCheckpoint.value = runtime.checkpoint
  }
  void refresh().catch(report)
  void pumpSync()
})
watch([goal, active, () => Boolean(runBlockedReason.value), sessionId, checkingSession, pending], scheduleAutomaticGoal)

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
const unregisterChatHost = workbenchStore.registerChatHost({
  sessionMenuOptions: session => sessionMenuOptions(session.id),
  pinSession: async (id, pinned) => {
    if (conversationSync.value) {
      await conversationSync.value.pin(id, pinned)
    } else if (workspace.value) {
      await workspace.value.setLocalConversationPinned(id, pinned)
    } else {
      throw new Error('工作区尚未初始化，请稍后再试。')
    }
    await refresh()
  },
  loadMore: () => loadConversationList(true),
  onNewConversation: newConversation,
  moreSessions: () => moreSessions.value,
  listLoading: () => listLoading.value,
})
watch([() => workbenchStore.pendingSessionAction, currentSession, checkingSession, loading], ([request, session, checking, opening]) => {
  if (!request || request.sessionId !== sessionId.value || checking || opening) return
  workbenchStore.clearSessionAction(request)
  if (request.userId !== auth.user?.id || !session || startupError.value) return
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
  runtime.setViewedSession?.('')
  selectionScope?.abort()
  accountScope?.abort()
  unregisterChatHost()
  unobserve?.()
  conversationSync.value?.close()
  projectSync.value?.close()
  workspaceLease?.release()
  workspaceLease = undefined
  clearPreview()
  clearGalleryImageCache()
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
  const imageGen = resolveEffectiveImageGenPolicy(auth.user?.id, status.value ?? undefined)
  return {
    model: structuredClone(toRaw(chosen)), reasoning: effort.value,
    webSearch: webSearch.value,
    searchPrice: typeof status.value?.search_price_per_1000_usd === 'number' ? status.value.search_price_per_1000_usd / 1000 : undefined,
    office: status.value?.office_enabled === true,
    unlimitedRunLimits: (status.value?.browser_run_limit_mode ?? defaultBrowserRunLimitMode) === 'unlimited',
    maxModelCalls: status.value?.browser_max_model_calls ?? defaultBrowserMaxModelCalls,
    maxToolCalls: status.value?.browser_max_tool_calls ?? defaultBrowserMaxToolCalls,
    ...(imageGen ? { imageGen } : {}),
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
  const isTargetBusy = runtime.isSessionBusy ? runtime.isSessionBusy(id) : runtime.busy
  if (isTargetBusy) {
    if (change.kind !== 'pause' || !goalRunning.value) throw new Error('请等待当前任务结束。')
    pending.value = true
    try {
      await runtime.stopAndWait(id)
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
// 从本地检查点恢复会话记忆的模型、推理深度与联网偏好，避免先闪现系统默认模型
function applyRememberedPolicy(notifyUnavailable = false): boolean {
  const remembered = diskCheckpoint.value?.policy
  conversationSearchPreference.value = remembered?.webSearch
  if (!remembered?.model.id) return false
  if (models.value.some(item => item.id === remembered.model.id)) {
    modelId.value = remembered.model.id
    if (model.value?.reasoning_efforts?.includes(remembered.reasoning)) effort.value = remembered.reasoning
    return true
  }
  if (notifyUnavailable && models.value.length) {
    actionError.value = '此对话之前使用的模型已不可用，请选择当前可用的模型继续。'
  }
  return false
}
async function openConversation(restorePolicy = true, skipRemoteOpen = false) {
  runtime.setViewedSession?.('')
  selectionScope?.abort()
  const controller = new AbortController()
  selectionScope = controller
  const { signal } = controller
  const sync = conversationSync.value
  const projects = projectSync.value
  const id = sessionId.value
  checkingSession.value = Boolean(id && workspace.value && !skipRemoteOpen)
  try {
    await refresh()
    if (signal.aborted) return
    if (restorePolicy) {
      if (!id) applyPreferredOrDefaultModel()
      else applyRememberedPolicy(false)
    }
    if (skipRemoteOpen) return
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
    if (!id) applyPreferredOrDefaultModel()
    else applyRememberedPolicy(true)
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
  if (pending.value || active.value || Boolean(runBlockedReason.value) || resumable.value || checkingSession.value) return false
  const existing = goal.value
  if (existing && existing.status !== 'completed' && draftMode.value?.kind !== 'goal') {
    goalControls.value?.open()
    return false
  }
  draftMode.value = existing ? { kind: 'goal', current: { id: existing.id, revision: existing.revision } } : { kind: 'goal' }
  return true
}

function leaveComposerMode() {
  draftMode.value = undefined
  composer.value?.focus()
}

function enterImageMode() {
  if (pending.value || active.value || runBlockedReason.value || resumable.value || checkingSession.value) return false
  if (!model.value?.supports_tools || !resolveEffectiveImageGenPolicy(auth.user?.id, status.value)?.enabled) {
    report(new Error(t('workbench.chat.imageUnavailable')))
    return false
  }
  actionError.value = ''
  draftMode.value = { kind: 'image' }
  return true
}

function selectComposerCommand(id: string) {
  if (id === 'goal') enterGoalMode()
  else if (id === 'image') enterImageMode()
}

async function resendFailedTurn(userMessage: Extract<NativeCheckPoint['messages'][number], { role: 'user' }>) {
  const prompt = userText(userMessage).trim()
  if (!prompt || active.value || pending.value || resumable.value || checkingSession.value) return
  draft.value = prompt
  await submit()
}

async function continuePartialTurn() {
  const selected = policy()
  if (!canContinuePartial.value || !selected || pending.value) return
  const current = workspace.value
  const id = sessionId.value
  if (!current || !id) return
  actionError.value = ''
  pending.value = true
  try {
    await startRun(id, { policy: selected, prompt: '继续' })
  } catch (error) {
    if (workspace.value === current) report(error)
  } finally {
    if (workspace.value === current) pending.value = false
  }
}

async function submit() {
  const current = workspace.value
  const selected = policy()
  let prompt = draft.value.trim()
  const files = [...staged.value.values()]
  const command = prompt.match(/^[/\\](goal|image|imagegen|生图)(?:\s+|$)/i)
  if (command) {
    const entered = command[1].toLowerCase() === 'goal' ? enterGoalMode() : enterImageMode()
    if (!entered) return
    prompt = prompt.slice(command[0].length).trim()
    draft.value = prompt
  }
  const mode = draftMode.value
  if (mode?.kind === 'image' && (!selected?.model.supports_tools || !selected.imageGen?.enabled)) {
    report(new Error(t('workbench.chat.imageUnavailable')))
    return
  }
  if (!current || !selected || !prompt || pending.value || active.value || resumable.value || Boolean(runBlockedReason.value) || checkingSession.value || draftProjectUnavailable.value) return
  const runPrompt = mode?.kind === 'image' ? `/image ${prompt}` : prompt
  if (new TextEncoder().encode(runPrompt).length > 32 * 1024) { report(new Error('消息过长，请分段发送或添加为文件。')); return }
  let goalChange: Extract<NativeGoalChange, { kind: 'set' }> | undefined
  if (mode?.kind === 'goal') {
    const heading = /\n\s*验收条件\s*[：:]/.exec(prompt)
    const objective = heading ? prompt.slice(0, heading.index).trim() : prompt
    const acceptance = heading ? prompt.slice(heading.index + heading[0].length).trim() : '完成目标中明确的要求，并提供可核对的结果。'
    if (!objective || !acceptance || objective.length > goalTextLimit || acceptance.length > goalTextLimit) {
      report(new Error(`目标和验收条件各须填写 1–${goalTextLimit} 字。`))
      return
    }
    goalChange = { kind: 'set', current: mode.current, objective, acceptance, autoContinue: true }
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
      // 刚创建的本地会话尚未同步到服务端，跳过首次跳转触发的远端 sync.open 以避免必现 404
      justCreatedSessionId = id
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
      await startRun(id, { policy: selected, prompt: runPrompt, files: versions })
    }
    draft.value = ''
    if (activeDraftKey) sessionDrafts.delete(activeDraftKey)
    draftMode.value = undefined
    staged.value = new Map()
  } catch (error) {
    if (current === workspace.value && (!id || id === sessionId.value)) {
      draft.value = prompt
      draftMode.value = savedGoal ? { kind: 'goal', current: { id: savedGoal.id, revision: savedGoal.revision } } : mode
      staged.value = new Map(files.map(item => [item.resource.version_id, item]))
      report(error)
    }
  } finally {
    if (id && justCreatedSessionId === id && sessionId.value !== id) justCreatedSessionId = ''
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
  if (runtime.steer(text, sessionId.value)) draft.value = ''
}
function restoreSteeringDraft() {
  const text = runtime.takeRecoverableSteering(sessionId.value)
  if (text) draft.value = [draft.value, text].filter(Boolean).join('\n')
}
function newConversation() {
  pendingHandoffDraft = ''
  sessionDrafts.delete(sessionDraftKey(auth.user?.id, '', undefined))
  const wasLanding = !sessionId.value
  void router.push(sessionRoute())
  actionError.value = ''
  if (wasLanding) draft.value = ''
  draftMode.value = undefined
  staged.value = new Map()
}
async function compactIntoNewConversation() {
  if (active.value || pending.value || !turns.value.length) return
  const summary = buildContextHandoffPrompt({
    title: currentSession.value?.title,
    goal: goal.value,
    turns: turns.value,
    fileNames: sessionFiles.value.map(file => file.name),
  })
  actionError.value = ''
  draftMode.value = undefined
  staged.value = new Map()
  const targetProject = activeProjectId.value
  const destination = targetProject ? { path: '/workbench/native', query: { project: targetProject } } : sessionRoute()
  if (sessionId.value) {
    pendingHandoffDraft = summary
    await router.push(destination)
  } else {
    draft.value = summary
  }
  await nextTick()
  composer.value?.focus()
}
function applyQuickPrompt(promptText: string) {
  draft.value = promptText
  void nextTick(() => composer.value?.focus())
}
function startQuickGoal() {
  draftMode.value = { kind: 'goal' }
  void nextTick(() => composer.value?.focus())
}
function startQuickImage() {
  if (enterImageMode()) void nextTick(() => composer.value?.focus())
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
  if (!sync || !id || active.value || pending.value) return
  pending.value = true
  actionError.value = ''
  try {
    await sync.archive(id, archived)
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
  if (!sync || !current || !id || active.value || pending.value) return
  pending.value = true
  actionError.value = ''
  try {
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
    const id = generateUUID()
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
function openProjectFiles() {
  if (!projectDetails.value || projectDetails.value.id !== activeProjectId.value) return
  resetPanelTrigger()
  clearPreview()
  filesOpen.value = false
  projectFilesOpen.value = true
}
async function closeProjectFiles() {
  projectFilesOpen.value = false
  await nextTick()
  if (!projectFilesOpen.value && !filesOpen.value) projectFileToggle.value?.focus({ preventScroll: true })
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

// ==================== 生成图片内联画廊、灯箱与连续微调 ====================
type GalleryImageState = 'loading' | 'pending' | 'unavailable' | 'ready'
const galleryImageUrls = ref<Record<string, string>>({})
const galleryImageStates = ref<Record<string, GalleryImageState>>({})
const galleryImageLoading = new Set<string>()
const galleryBlobUrls = new Set<string>()
const lightboxShow = ref(false)
const lightboxFile = ref<ChatArtifact>()

function isGalleryImageFile(file: ChatArtifact): boolean {
  if (file.revoked) return false
  if (file.preview_kind === 'image') return true
  if (file.mime?.startsWith('image/') && !file.mime.includes('svg')) return true
  return /\.(png|jpe?g|webp|gif)$/i.test(file.name)
}

function setGalleryImageState(id: string, nextState: GalleryImageState) {
  if (galleryImageStates.value[id] === nextState) return
  galleryImageStates.value = { ...galleryImageStates.value, [id]: nextState }
}

function clearGalleryImageCache() {
  for (const url of galleryBlobUrls) {
    URL.revokeObjectURL(url)
  }
  galleryBlobUrls.clear()
  galleryImageLoading.clear()
  galleryImageUrls.value = {}
  galleryImageStates.value = {}
}

async function resolveGalleryImageUrl(file: ChatArtifact) {
  const id = file.version_id
  if (!id || galleryImageUrls.value[id] || galleryImageLoading.has(id)) return
  galleryImageLoading.add(id)
  const targetSession = sessionId.value
  try {
    if (workspace.value && targetSession) {
      try {
        const localFile = await workspace.value.readConversationFile(targetSession, id)
        if (sessionId.value === targetSession && localFile) {
          const objectUrl = URL.createObjectURL(localFile)
          galleryBlobUrls.add(objectUrl)
          galleryImageUrls.value = { ...galleryImageUrls.value, [id]: objectUrl }
          setGalleryImageState(id, 'ready')
          return
        }
      } catch {
        // 本机暂未缓存时尝试从云端拉取并落盘到 IndexedDB
      }
    }
    const manifest = cloudFilesByVersion.value.get(id)
    if (manifest?.state === 'pending') {
      setGalleryImageState(id, 'pending')
      return
    }
    if (manifest?.state === 'local_unavailable') {
      setGalleryImageState(id, 'unavailable')
      return
    }
    if (manifest?.state === 'synced' && targetSession && workspace.value && deliveries.value) {
      setGalleryImageState(id, 'loading')
      try {
        await deliveries.value.hydrate(targetSession, manifest, accountScope?.signal)
        const hydratedFile = await workspace.value.readConversationFile(targetSession, id)
        if (sessionId.value === targetSession && hydratedFile) {
          const objectUrl = URL.createObjectURL(hydratedFile)
          galleryBlobUrls.add(objectUrl)
          galleryImageUrls.value = { ...galleryImageUrls.value, [id]: objectUrl }
          setGalleryImageState(id, 'ready')
          return
        }
      } catch {
        // 云端落盘失败时尝试回退到签名预览 URL
      }
    }
    const cloudVersionId = manifest?.cloud_version_id
    if (cloudVersionId) {
      const grant = await workbenchChatApi.access(cloudVersionId)
      const safe = sanitizeUrl(grant.preview_url || grant.url)
      if (safe && sessionId.value === targetSession) {
        galleryImageUrls.value = { ...galleryImageUrls.value, [id]: safe }
        setGalleryImageState(id, 'ready')
      }
    }
  } catch {
    // 忽略读取失败，保留文件卡片降级展示
  } finally {
    galleryImageLoading.delete(id)
  }
}

watch(sessionId, () => {
  lightboxShow.value = false
  lightboxFile.value = undefined
  clearGalleryImageCache()
})

watch([() => turnViews.value, () => sessionFiles.value, () => cloudConversationFiles.value], () => {
  for (const turn of turnViews.value) {
    for (const part of turn.parts) {
      for (const file of part.files) {
        if (isGalleryImageFile(file)) {
          void resolveGalleryImageUrl(file)
        }
      }
    }
  }
}, { immediate: true, flush: 'post' })

function openImageLightbox(file: ChatArtifact) {
  lightboxFile.value = file
  lightboxShow.value = true
}

async function refineGeneratedImage(file: ChatArtifact) {
  if (!workspace.value || !sessionId.value) return
  try {
    let localFile: File | undefined
    try {
      localFile = await workspace.value.readConversationFile(sessionId.value, file.version_id)
    } catch {
      const manifest = cloudFilesByVersion.value.get(file.version_id)
      if (manifest?.state === 'synced' && deliveries.value) {
        await deliveries.value.hydrate(sessionId.value, manifest, accountScope?.signal)
        localFile = await workspace.value.readConversationFile(sessionId.value, file.version_id)
      }
    }
    if (localFile && model.value?.supports_vision && imageInputEnabled(localFile.type || file.mime)) {
      stageFiles([localFile])
      await nextTick()
      composer.value?.focus()
      return
    }
  } catch {
    // 若本地文件读取失败或当前主模型不支持图片输入，则直接填入自然语言引导
  }
  if (!draft.value.trim()) {
    draft.value = `请基于 ${file.name} 进行修改：`
  } else {
    draft.value = `${draft.value.trimEnd()}（基于 ${file.name}）`
  }
  await nextTick()
  composer.value?.focus()
}
function answerText(message: Extract<NativeCheckPoint['messages'][number], { role: 'assistant' }>) {
  return message.content.map(part => part.type === 'text' ? part.text : '').join('')
}
function userText(message: Extract<NativeCheckPoint['messages'][number], { role: 'user' }>) {
  return typeof message.content === 'string' ? message.content : message.content
    .filter(part => part.type === 'text').map(part => part.text).join('')
}
</script>

<style scoped>
.native-workbench { display: flex; flex-direction: column; height: 100%; min-height: 0; }
.native-header {
  height: 48px;
  justify-content: space-between;
  gap: 12px;
  padding: 0 clamp(14px, 2.5vw, 28px);
  border-bottom: 1px solid var(--bc-border);
}
.native-header.is-landing {
  border-bottom-color: transparent;
}
.native-body { position: relative; display: flex; min-height: 0; flex: 1; }
.native-landing { overflow-y: auto; overscroll-behavior: contain; }
.native-landing .native-composer-seat {
  margin-block: auto;
  padding-block: 24px max(24px, min(10dvh, 110px));
}
.native-landing .native-composer-seat::before {
  display: none;
}
.native-welcome {
  flex-direction: column;
  gap: 14px;
  margin: 0 0 clamp(20px, 4dvh, 34px);
  text-align: center;
}
.native-welcome img { width: 44px; height: 44px; }
.native-welcome h2 { margin: 0; font-size: clamp(22px, 4cqw, 30px); font-weight: 600; line-height: 1.25; }
.native-turn { margin: 12px 0 28px; }
.native-turn + .native-turn { margin-top: 32px; }
@media screen {
  .native-turn-deferred:not(:focus-within) {
    content-visibility: auto;
    contain-intrinsic-block-size: auto 240px;
    overflow-clip-margin: 8px;
  }
}

/* 无头像极简编辑风回复流 */
.wb-assistant-turn {
  min-width: 0;
}
.wb-assistant-body {
  min-width: 0;
}
.wb-assistant-turn :deep(.native-reply-actions) {
  opacity: 0;
  transition: opacity 150ms ease;
}
.wb-assistant-turn.is-latest :deep(.native-reply-actions),
.wb-assistant-turn:hover :deep(.native-reply-actions),
.wb-assistant-turn:focus-within :deep(.native-reply-actions) {
  opacity: 1;
}

/* 直出任务计划清单（克制单色编辑风，不再需要翻两层 JSON） */
.wb-plan-inline {
  margin: 6px 0 10px;
  padding: 10px 14px;
  border-radius: 12px;
  border: 1px solid var(--bc-border);
  background: var(--bc-fill);
}
.wb-plan-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--bc-muted);
  letter-spacing: 0.02em;
}
.wb-plan-progress {
  font-variant-numeric: tabular-nums;
}
.wb-plan-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.wb-plan-step {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  line-height: 1.45;
  color: var(--bc-ink);
}
.wb-plan-step.is-completed .wb-plan-desc {
  color: var(--bc-muted);
  text-decoration: line-through;
  text-decoration-color: color-mix(in srgb, var(--bc-muted) 45%, transparent);
}
.wb-plan-indicator {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 15px;
  height: 15px;
  border-radius: 999px;
  flex-shrink: 0;
  color: var(--bc-muted);
}
.wb-plan-step.is-completed .wb-plan-indicator {
  color: #10b981;
}
.wb-plan-step.is-in_progress .wb-plan-indicator {
  color: var(--bc-ink);
}
.wb-plan-dot {
  width: 5px;
  height: 5px;
  border-radius: 999px;
  background: var(--bc-muted);
  opacity: 0.4;
}
.wb-plan-desc {
  flex: 1;
  min-width: 0;
}

/* 失败轮次内联报错卡片：直接展示在模型回复位置，复用 --bc-err-* 主题变量兼容明暗主题 */
.wb-reply-error {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-width: 560px;
  padding: 12px 14px;
  border-radius: 14px;
  border: 1px solid var(--bc-err-border);
  background: var(--bc-err-bg);
  color: var(--bc-err-ink);
}
.wb-reply-error-head {
  display: flex;
  align-items: center;
  gap: 8px;
}
.wb-reply-error-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  border-radius: 999px;
  background: var(--bc-err-icon-bg);
  color: var(--bc-err-icon-fg);
  font-size: 11.5px;
  font-weight: 700;
  line-height: 1;
  flex-shrink: 0;
}
.wb-reply-error-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--bc-err-title);
}
.wb-reply-error-text {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.55;
  overflow-wrap: anywhere;
}
.wb-reply-error-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 2px;
}

/* 轻量内联恢复条（单色极简，替代大块灰框 + 突兀蓝钮） */
.wb-resume-strip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px 16px;
  margin-top: 16px;
  padding: 11px 14px;
  border-radius: 14px;
  border: 1px solid var(--bc-border);
  background: var(--bc-fill);
}
.wb-resume-copy {
  display: flex;
  align-items: center;
  gap: 9px;
  min-width: 0;
  flex: 1 1 240px;
}
.wb-resume-dot {
  width: 7px;
  height: 7px;
  border-radius: 999px;
  background: #d97706;
  flex-shrink: 0;
}
.wb-resume-copy p {
  margin: 0;
  font-size: 13px;
  line-height: 1.5;
  color: var(--bc-ink);
}
.wb-resume-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex: none;
}
.wb-mono-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 30px;
  padding: 0 13px;
  border-radius: 999px;
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: opacity 140ms ease, background-color 140ms ease, border-color 140ms ease;
}
.wb-mono-btn.is-primary {
  border: 0;
  background: var(--bc-ink);
  color: var(--bc-page);
}
.wb-mono-btn.is-primary:hover:not(:disabled) {
  opacity: 0.86;
}
.wb-mono-btn.is-ghost {
  border: 1px solid var(--bc-border);
  background: var(--bc-page);
  color: var(--bc-ink);
}
.wb-mono-btn.is-ghost:hover:not(:disabled) {
  background: var(--bc-fill-2);
}

.native-loaded-skills {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  color: var(--bc-muted);
  font-size: 12px;
  margin: 0 0 8px;
}
.native-loaded-skills code {
  padding: 1px 7px;
  border-radius: 6px;
  background: var(--bc-fill);
  border: 1px solid var(--bc-border);
  color: var(--bc-ink);
  font-size: 11.5px;
  overflow-wrap: anywhere;
}
.native-turn-response { display: flex; flex-direction: column; gap: 8px; min-width: 0; }
.native-turn .bs-chat-user-files button { min-width: 0; padding: 6px 11px; font-size: 12.5px; }
.native-turn .bs-chat-user-files button > svg { flex: none; }
.native-turn .bs-chat-user-files button > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.native-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 6px 10px; }
.native-steering { margin-bottom: 6px; }
.native-bg-notice,
.native-blocked-strip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px 12px;
  font-size: 13px;
  color: var(--bc-ink);
}
.native-bg-notice {
  flex-shrink: 0;
  padding: 8px clamp(14px, 2.5vw, 28px);
  border-bottom: 1px solid var(--bc-border);
  background: var(--bc-fill);
}
.native-blocked-strip {
  margin-bottom: 8px;
  padding: 9px 14px;
  border-radius: 12px;
  border: 1px solid var(--bc-border);
  background: var(--bc-fill);
}
.native-composer-mode {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 10px;
  border-radius: 999px;
  background: var(--bc-fill-2);
  color: var(--bc-ink);
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
}
.native-subtle { color: var(--bc-muted); font-size: 12px; }
.native-turn-part + .native-turn-part { margin-top: 22px; }
.native-project-files {
  display: flex;
  flex-direction: column;
  flex: 0 0 min(44%, clamp(290px, 32vw, 480px));
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  border-inline-start: 1px solid var(--bc-border);
  background: var(--bc-page);
}
@media (hover: none) {
  .wb-assistant-turn :deep(.native-reply-actions) { opacity: 1; }
}
@media (max-width: 820px) {
  .native-project-files { position: absolute; z-index: 10; inset: 0; border-inline-start: 0; }
}
@media (max-width: 767px) {
  .native-header { height: 44px; padding-inline: 12px; }
}
@media (max-height: 400px) {
  .native-landing .native-composer-seat { padding-block: 12px; }
}
</style>
