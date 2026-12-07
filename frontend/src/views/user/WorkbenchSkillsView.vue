<template>
  <div class="wb-page-surface bs-chat market">
    <!-- 顶部控制栏：OxaPay 分段切换 + 搜索 + 导入 -->
    <header class="market-topbar">
      <div role="group" :aria-label="t('workbench.extensions.categoryLabel')" class="market-seg">
        <button
          v-for="tab in tabs"
          :key="tab.id"
          type="button"
          class="market-seg-btn"
          :aria-pressed="category === tab.category"
          @click="router.replace({ query: { ...route.query, tab: tab.id } })"
        >
          <span>{{ tab.label }}</span>
          <span class="market-seg-count">{{ tab.count }}</span>
        </button>
      </div>

      <div class="market-topbar-right">
        <label class="market-search">
          <Icon name="search" size="sm" aria-hidden="true" />
          <input v-model="query" type="search" class="input h-9 text-sm" :placeholder="searchLabel" :aria-label="searchLabel" />
        </label>

        <details v-if="policy?.allow_imports" ref="importMenu" class="market-import">
          <summary class="btn btn-primary btn-sm">
            <Icon name="plus" size="sm" aria-hidden="true" />
            <span>{{ category === 'skill' ? t('workbench.extensions.importSkill') : t('workbench.extensions.importPlugin') }}</span>
          </summary>
          <div v-if="category === 'skill'">
            <button class="btn btn-ghost btn-sm" type="button" :disabled="busy" @click="skillInput?.click()">
              {{ t('workbench.extensions.importSkillFile') }}
            </button>
            <button class="btn btn-ghost btn-sm" type="button" :disabled="busy" @click="folderInput?.click()">
              {{ t('workbench.extensions.importSkillFolder') }}
            </button>
          </div>
          <div v-else>
            <button class="btn btn-ghost btn-sm" type="button" :disabled="busy" @click="manifestInput?.click()">
              {{ t('workbench.extensions.importPluginManifest') }}
            </button>
          </div>
          <input ref="skillInput" type="file" hidden accept=".md,.zip" @change="importSkills" />
          <input ref="folderInput" type="file" hidden webkitdirectory multiple @change="importSkills" />
          <input ref="manifestInput" type="file" hidden accept=".json" @change="importManifest" />
        </details>
      </div>
    </header>

    <section class="market-content" :aria-label="t('nav.workbenchExtensions')">
      <p v-if="error" class="market-banner is-error" role="alert">{{ error }}</p>
      <p v-if="notice" class="market-banner is-notice" role="status">{{ notice }}</p>
      <p v-if="loading" class="market-message" role="status">{{ t('workbench.extensions.loading') }}</p>

      <!-- 技能卡片网格 -->
      <section v-else-if="category === 'skill'" class="market-grid" :aria-label="t('workbench.extensions.skillsList')">
        <article v-for="{ item, skill } in visibleSkills" :key="item.plugin.id + '/' + skill.name" class="market-card">
          <div class="market-card-top">
            <span class="market-icon skill" aria-hidden="true"><Icon name="book" size="md" /></span>
            <div class="market-card-badges">
              <span class="market-scope-tag">{{ scopeLabel(item) }}</span>
              <span v-if="!item.allowed" class="market-pill is-warn">{{ t('workbench.extensions.platformRestricted') }}</span>
              <span v-else-if="skillEnabled(item)" class="market-pill is-on">{{ t('workbench.extensions.enabled') }}</span>
              <span v-else class="market-pill is-off">{{ t('workbench.extensions.disabled') }}</span>
            </div>
          </div>

          <div class="market-card-body">
            <h2>{{ skill.name }}</h2>
            <p>{{ skill.description }}</p>
            <code class="market-trigger-code">{{ skillMention(item, skill) }}</code>
          </div>

          <div class="market-card-footer">
            <button
              v-if="item.allowed && skillEnabled(item)"
              type="button"
              class="btn btn-primary btn-sm"
              :disabled="busy || targetRunning || !availableInTarget(item)"
              :title="!availableInTarget(item) ? t('workbench.extensions.useUnavailableHint') : undefined"
              :aria-label="`${t('workbench.extensions.use')} ${skill.name}`"
              @click="useSkill(item, skill)"
            >
              {{ t('workbench.extensions.use') }}
            </button>
            <button
              v-else-if="item.entry && item.allowed"
              type="button"
              class="btn btn-secondary btn-sm"
              :disabled="busy"
              @click="toggle(item)"
            >
              {{ t('workbench.extensions.enable') }}
            </button>
            <button
              type="button"
              class="bs-chat-icon market-settings ml-auto"
              :aria-label="`${t('workbench.extensions.manageSkill')} ${skill.name}`"
              :title="t('workbench.extensions.manageSkill')"
              @click="manage(item, skill)"
            >
              <Icon name="cog" size="sm" aria-hidden="true" />
            </button>
          </div>
        </article>

        <div v-if="!visibleSkills.length" class="market-empty-card">
          <div class="market-empty-icon" aria-hidden="true"><Icon name="book" size="lg" /></div>
          <h3>{{ query.trim() ? t('workbench.extensions.emptySkillsSearch') : t('workbench.extensions.emptySkillsTitle') }}</h3>
          <p v-if="!query.trim()">
            {{ policy?.allow_imports ? t('workbench.extensions.emptySkillsDescImport') : t('workbench.extensions.emptySkillsDescReadonly') }}
          </p>
          <button
            v-if="policy?.allow_imports && !query.trim()"
            type="button"
            class="btn btn-primary btn-sm mt-2"
            :disabled="busy"
            @click="skillInput?.click()"
          >
            <Icon name="plus" size="sm" />
            <span>{{ t('workbench.extensions.importSkill') }}</span>
          </button>
        </div>
      </section>

      <!-- 插件卡片网格 -->
      <section v-else class="market-grid" :aria-label="t('workbench.extensions.pluginsList')">
        <!-- 默认内置：AI 图像生成（ImageGen） -->
        <article v-if="showImageGenCard" class="market-card">
          <div class="market-card-top">
            <span class="market-icon plugin" aria-hidden="true">
              <Icon name="sparkles" size="md" />
            </span>
            <div class="market-card-badges">
              <span class="market-scope-tag">{{ t('workbench.extensions.imageGenBuiltinBadge') }}</span>
              <span class="market-pill" :class="imageGenPrefs.enabled ? 'is-on' : 'is-off'">
                {{ imageGenPrefs.enabled ? t('workbench.extensions.enabled') : t('workbench.extensions.disabled') }}
              </span>
            </div>
          </div>

          <div class="market-card-body">
            <h2>{{ t('workbench.extensions.imageGenName') }}</h2>
            <p>{{ t('workbench.extensions.imageGenDesc') }}</p>
            <span
              v-if="effectiveImageGenModelName"
              class="market-connector-meta"
              :title="t('workbench.extensions.imageGenModelMeta', { model: effectiveImageGenModelName })"
            >
              {{ t('workbench.extensions.imageGenModelMeta', { model: effectiveImageGenModelName }) }}
            </span>
          </div>

          <div class="market-card-footer">
            <button
              type="button"
              class="btn btn-secondary btn-sm"
              :disabled="busy"
              @click="toggleImageGenEnabled"
            >
              {{ imageGenPrefs.enabled ? t('workbench.extensions.disable') : t('workbench.extensions.enable') }}
            </button>
            <button
              type="button"
              class="btn btn-primary btn-sm"
              :disabled="busy"
              @click="openImageGenDialog"
            >
              {{ t('workbench.extensions.imageGenConfigure') }}
            </button>
          </div>
        </article>

        <article v-for="item in visiblePlugins" :key="item.plugin.id" class="market-card">
          <div class="market-card-top">
            <span class="market-icon plugin" aria-hidden="true">
              <Icon :name="item.plugin.id === connectorId ? 'link' : 'plugin'" size="md" />
            </span>
            <div class="market-card-badges">
              <span v-if="item.entry" class="market-scope-tag">{{ scopeLabel(item) }}</span>
              <span v-if="!item.allowed" class="market-pill is-warn">{{ t('workbench.extensions.platformRestricted') }}</span>
              <span v-else-if="item.plugin.id === connectorId && catalog?.connector" class="market-pill" :class="connectorLive ? 'is-on' : 'is-warn'">
                {{ connectorLive ? t('workbench.extensions.connectorSaved') : t('workbench.extensions.connectorReconnect') }}
              </span>
              <span v-else-if="item.entry" class="market-pill" :class="item.enabled ? 'is-on' : 'is-off'">
                {{ item.enabled ? t('workbench.extensions.enabled') : t('workbench.extensions.disabled') }}
              </span>
            </div>
          </div>

          <div class="market-card-body">
            <h2>{{ pluginTitle(item) }}</h2>
            <p>{{ item.plugin.description }}</p>
            <span v-if="item.plugin.id === connectorId && catalog?.connector" class="market-connector-meta">
              {{ catalog.connector.name }}
            </span>
          </div>

          <div class="market-card-footer">
            <button
              v-if="item.allowed && item.plugin.id === connectorId"
              type="button"
              class="btn btn-secondary btn-sm"
              :disabled="busy"
              @click="openConnector(item)"
            >
              {{ catalog?.connector ? t('workbench.extensions.manageConnection') : t('workbench.extensions.connect') }}
            </button>
            <button
              v-else-if="item.entry && item.allowed"
              type="button"
              class="btn btn-secondary btn-sm"
              :disabled="busy"
              @click="toggle(item)"
            >
              {{ item.enabled ? t('workbench.extensions.disable') : t('workbench.extensions.enable') }}
            </button>
            <button
              v-if="item.entry"
              type="button"
              class="bs-chat-icon market-settings ml-auto"
              :aria-label="`${t('workbench.extensions.managePlugin')} ${pluginTitle(item)}`"
              :title="t('workbench.extensions.managePlugin')"
              @click="manage(item)"
            >
              <Icon name="cog" size="sm" aria-hidden="true" />
            </button>
          </div>
        </article>

        <div v-if="!visiblePlugins.length && !showImageGenCard" class="market-empty-card">
          <div class="market-empty-icon" aria-hidden="true"><Icon name="plugin" size="lg" /></div>
          <h3>{{ query.trim() ? t('workbench.extensions.emptyPluginsSearch') : t('workbench.extensions.emptyPluginsTitle') }}</h3>
          <p v-if="!query.trim()">{{ t('workbench.extensions.emptyPluginsDesc') }}</p>
        </div>
      </section>
    </section>

    <!-- 连接外部服务弹窗 -->
    <BaseDialog
      :show="connectorOpen && Boolean(policy && userId && connectorAvailable)"
      :title="catalog?.connector ? t('workbench.extensions.connectorDialogManage') : t('workbench.extensions.connectorDialogCreate')"
      width="reading"
      @close="connectorOpen = false"
    >
      <div v-if="connectorSessions.length" class="market-session">
        <label for="market-connector-session">{{ t('workbench.extensions.connectorSessionLabel') }}</label>
        <Select id="market-connector-session" v-model="connectorSessionId" :options="connectionOptions" :placeholder="t('workbench.extensions.connectorSessionPlaceholder')" />
        <p class="market-status">{{ t('workbench.extensions.connectorSessionHint') }}</p>
      </div>
      <p v-else class="text-sm">{{ t('workbench.extensions.connectorNeedSession') }}</p>
      <NativeExtensionsPanel
        v-if="selectedConnectorSession && userId && policy"
        :user-id="userId"
        :session-id="selectedConnectorSession.id"
        :project-id="selectedConnectorSession.projectId"
        :policy="policy"
        :connector="catalog?.connector"
        @change="refreshCatalog"
      />
    </BaseDialog>

    <!-- 管理扩展详情弹窗 -->
    <BaseDialog
      :show="Boolean(managedItem)"
      :title="managedSkill?.name ?? (managedItem ? pluginTitle(managedItem) : t('workbench.extensions.manageTitle'))"
      width="reading"
      @close="managed = undefined"
    >
      <template v-if="managedItem">
        <div class="market-manage">
          <p>{{ managedSkill?.description || managedItem.plugin.description }}</p>
          <div v-if="managedSkill" class="market-skill-details">
            <button type="button" class="btn btn-secondary btn-sm" @click="copyToClipboard(skillMention(managedItem, managedSkill))">
              {{ t('workbench.extensions.copyTrigger') }}
            </button>
            <code>{{ skillMention(managedItem, managedSkill) }}</code>
          </div>
          <div v-if="managedItem.entry" class="market-manage-controls">
            <div>
              <strong>{{ t('workbench.extensions.scopeTitle') }}</strong>
              <span>{{ scopeLabel(managedItem) }}</span>
            </div>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || !managedItem.allowed" @click="editScope(managedItem)">
              {{ t('workbench.extensions.editScope') }}
            </button>
          </div>
          <template v-if="managedSkill">
            <p v-if="managedSkill.source" class="text-sm text-gray-500 dark:text-gray-400">
              {{ t('workbench.extensions.sourceLabel') }} {{ managedSkill.source.packageName }} {{ managedSkill.source.packageVersion ?? '' }} · {{ managedSkill.source.path }}
            </p>
            <details>
              <summary>{{ t('workbench.extensions.skillContent') }}</summary>
              <pre>{{ managedSkill.instructions }}</pre>
              <details v-for="(content, path) in managedSkill.files" :key="path">
                <summary>{{ path }}</summary>
                <pre>{{ content }}</pre>
              </details>
            </details>
          </template>
          <p v-if="error" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ error }}</p>
        </div>
      </template>
      <template v-if="managedItem?.entry" #footer>
        <button type="button" class="btn btn-ghost market-uninstall" :disabled="busy" @click="askUninstall(managedItem)">
          {{ t('workbench.extensions.uninstall') }}
        </button>
        <button type="button" class="btn btn-secondary" :disabled="busy || (!managedItem.allowed && !managedItem.enabled)" @click="toggle(managedItem)">
          {{ managedItem.enabled ? t('workbench.extensions.disable') : t('workbench.extensions.enable') }}
        </button>
      </template>
    </BaseDialog>

    <!-- 生效范围弹窗 -->
    <BaseDialog :show="scopeItem !== undefined" :title="t('workbench.extensions.scopeDialogTitle')" width="narrow" @close="scopeItem = undefined">
      <fieldset v-if="scopeItem" class="market-scope-form">
        <legend>{{ scopeItem.plugin.name }}</legend>
        <label v-if="scopeItem.entry?.scope.kind === 'legacy'">
          <input v-model="scopeKind" type="radio" name="extension-scope" value="legacy" /> {{ t('workbench.extensions.scopeLegacyOption') }}
        </label>
        <label>
          <input v-model="scopeKind" type="radio" name="extension-scope" value="global" /> {{ t('workbench.extensions.scopeGlobalOption') }}
        </label>
        <label>
          <input v-model="scopeKind" type="radio" name="extension-scope" value="projects" /> {{ t('workbench.extensions.scopeProjectsOption') }}
        </label>
        <div v-if="scopeKind === 'projects'" class="market-project-list">
          <label v-for="project in projects" :key="project.id">
            <input v-model="scopeProjectIds" type="checkbox" :value="project.id" /> {{ project.name }}
          </label>
          <p v-if="!projects.length">{{ t('workbench.extensions.scopeNoProjects') }}</p>
        </div>
        <p v-if="scopeError" role="alert" class="text-sm text-red-700 dark:text-red-400">{{ scopeError }}</p>
      </fieldset>
      <template #footer>
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="scopeItem = undefined">{{ t('common.cancel') }}</button>
        <button type="button" class="btn btn-primary" :disabled="busy || (scopeKind === 'projects' && !scopeProjectIds.length)" @click="saveScope">
          {{ t('common.save') }}
        </button>
      </template>
    </BaseDialog>

    <!-- 卸载确认弹窗 -->
    <BaseDialog :show="removeItem !== undefined" :title="t('workbench.extensions.uninstallTitle')" width="narrow" @close="removeItem = undefined">
      <p v-if="removeItem">{{ t('workbench.extensions.uninstallConfirm', { name: removeItem.plugin.name }) }}</p>
      <p v-if="error" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ error }}</p>
      <template #footer>
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="removeItem = undefined">{{ t('common.cancel') }}</button>
        <button type="button" class="btn btn-danger" :disabled="busy" @click="uninstall">{{ t('workbench.extensions.uninstall') }}</button>
      </template>
    </BaseDialog>

    <!-- AI 图像生成偏好设置弹窗 -->
    <BaseDialog
      :show="imageGenDialogOpen && imageGenAvailable"
      :title="t('workbench.extensions.imageGenDialogTitle')"
      width="reading"
      @close="imageGenDialogOpen = false"
    >
      <div class="space-y-4">
        <div>
          <label for="wb-imagegen-default-model" class="input-label">{{ t('workbench.extensions.imageGenDefaultModel') }}</label>
          <Select
            id="wb-imagegen-default-model"
            :model-value="imageGenDraftModel"
            :options="imageGenModelSelectOptions"
            :aria-label="t('workbench.extensions.imageGenDefaultModel')"
            :searchable="imageGenModelSelectOptions.length > 6"
            @update:model-value="imageGenDraftModel = String($event ?? '')"
          />
          <div v-if="previewImageGenModel" class="mt-2 flex flex-wrap gap-1.5 text-xs">
            <span v-if="previewImageGenModel.supports_edit" class="rounded-md bg-gray-100 px-2 py-0.5 text-gray-700 dark:bg-dark-700 dark:text-gray-200">{{ t('admin.workbenchSettings.imageCapEdit') }}</span>
            <span v-if="previewImageGenModel.supports_transparent" class="rounded-md bg-gray-100 px-2 py-0.5 text-gray-700 dark:bg-dark-700 dark:text-gray-200">{{ t('admin.workbenchSettings.imageCapTransparent') }}</span>
            <span v-if="previewImageGenModel.supports_streaming_partial" class="rounded-md bg-gray-100 px-2 py-0.5 text-gray-700 dark:bg-dark-700 dark:text-gray-200">{{ t('admin.workbenchSettings.imageCapStreaming') }}</span>
            <span v-if="previewImageGenModel.supports_complexity" class="rounded-md bg-gray-100 px-2 py-0.5 text-gray-700 dark:bg-dark-700 dark:text-gray-200">{{ t('admin.workbenchSettings.imageCapComplexity') }}</span>
            <span v-if="previewImageGenModel.supports_gif" class="rounded-md bg-gray-100 px-2 py-0.5 text-gray-700 dark:bg-dark-700 dark:text-gray-200">{{ t('admin.workbenchSettings.imageCapGif') }}</span>
          </div>
        </div>

        <div class="grid gap-4 sm:grid-cols-2">
          <div>
            <label for="wb-imagegen-default-quality" class="input-label">{{ t('workbench.extensions.imageGenDefaultQuality') }}</label>
            <Select
              id="wb-imagegen-default-quality"
              :model-value="imageGenDraftQuality"
              :options="imageGenQualityOptions"
              :searchable="false"
              :aria-label="t('workbench.extensions.imageGenDefaultQuality')"
              @update:model-value="imageGenDraftQuality = ($event as any) ?? 'medium'"
            />
          </div>
          <div>
            <label for="wb-imagegen-default-size" class="input-label">{{ t('workbench.extensions.imageGenDefaultSize') }}</label>
            <Select
              id="wb-imagegen-default-size"
              :model-value="imageGenDraftSize"
              :options="imageGenSizeOptions"
              :searchable="false"
              :aria-label="t('workbench.extensions.imageGenDefaultSize')"
              @update:model-value="imageGenDraftSize = ($event as any) ?? 'auto'"
            />
          </div>
        </div>

        <p class="rounded-xl border border-blue-200/70 bg-blue-50/70 px-3.5 py-2.5 text-xs leading-5 text-blue-900 dark:border-blue-500/20 dark:bg-blue-500/10 dark:text-blue-200">
          {{ t('workbench.extensions.imageGenPromptSwitchHint') }}
        </p>
      </div>
      <template #footer>
        <button type="button" class="btn btn-secondary" @click="imageGenDialogOpen = false">{{ t('common.cancel') }}</button>
        <button type="button" class="btn btn-primary" @click="saveImageGenDialog">{{ t('common.save') }}</button>
      </template>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import { useAuthStore } from '@/stores/auth'
import { useNativeWorkbenchStore } from '@/stores/nativeWorkbench'
import { useWorkbenchStore } from '@/stores/workbench'
import { useClipboard } from '@/composables/useClipboard'
import { rememberedWorkbenchConversation, workbenchConversationRoute, workbenchProjectRoute } from '@/router/workbenchConversation'
import NativeExtensionsPanel from '@/workbench-native/extensions/NativeExtensionsPanel.vue'
import { nativeServiceConnectorId as connectorId } from '@/workbench-native/extensions/presets'
import {
  importNativeSkills, installNativePlugin, isNativePluginEnabledFor, listNativeMarketplaceExtensions, readNativeExtensionCatalog,
  removeNativePlugin, setNativePluginEnabled, setNativePluginScope, type NativeExtensionCatalog, type NativeExtensionScope,
} from '@/workbench-native/extensions/catalog'
import { importNativePlugin, importNativeSkillFiles } from '@/workbench-native/extensions/import'
import { closeNativeMCPConnection, nativeMCPAuthorizationLive } from '@/workbench-native/extensions/mcp'
import { getNativeExtensionPolicy, nativePluginAllowed, type NativeExtensionPolicy } from '@/workbench-native/extensions/policy'
import { stageNativeSkillDraft } from '@/workbench-native/skillDraft'
import { withSharedNativeWorkspace } from '@/workbench-native/workspace/shared'
import type { NativeSession, NativeWorkspaceProject } from '@/workbench-native/workspace'
import { assertWorkbenchAccountToken } from '@/workbench-native/workspace/cloud'
import type { NativeSkill } from '@/workbench-native/extensions/definitions'
import {
  readUserImageGenSettings,
  writeUserImageGenSettings,
  type UserImageGenSettings,
  type WorkbenchImageDefaultQuality,
  type WorkbenchImageDefaultSize,
} from '@/workbench-native/imageGenConfig'
import '@/components/workbench/chat/chat.css'

type Category = 'plugin' | 'skill'
type Entry = NativeExtensionCatalog['plugins'][number]
type MarketItem = ReturnType<typeof listNativeMarketplaceExtensions>[number] & {
  entry?: Entry
  enabled: boolean
  allowed: boolean
}

const { t } = useI18n()
const offers = listNativeMarketplaceExtensions()
const router = useRouter()
const route = useRoute()
const auth = useAuthStore()
const runtime = useNativeWorkbenchStore()
const workbenchStore = useWorkbenchStore()
const { copyToClipboard } = useClipboard()
const userId = computed(() => auth.user?.id)
const catalog = shallowRef<NativeExtensionCatalog>()
const policy = shallowRef<NativeExtensionPolicy>()
const localProjects = shallowRef<NativeWorkspaceProject[]>([])
const localSessions = shallowRef<NativeSession[]>([])
const projects = computed(() => workbenchStore.projects.length ? workbenchStore.projects : localProjects.value)
const sessions = computed(() => workbenchStore.sessions.length ? workbenchStore.sessions : localSessions.value)
const category = computed<Category>(() => route.query.tab === 'plugins' ? 'plugin' : 'skill')
const searchLabel = computed(() => category.value === 'skill' ? t('workbench.extensions.searchSkills') : t('workbench.extensions.searchPlugins'))
const query = ref('')
const busy = ref(false)
const loading = ref(true)
const error = ref('')
const notice = ref('')
const importMenu = ref<HTMLDetailsElement>()
const skillInput = ref<HTMLInputElement>()
const folderInput = ref<HTMLInputElement>()
const manifestInput = ref<HTMLInputElement>()
const scopeItem = shallowRef<MarketItem>()
const scopeKind = ref<Entry['scope']['kind']>('global')
const scopeProjectIds = ref<string[]>([])
const scopeError = ref('')
const removeItem = shallowRef<MarketItem>()
const managed = shallowRef<{ pluginId: string; skillName?: string }>()
const connectorOpen = ref(false)
const connectorSessionId = ref<string | number | boolean | null>()
const imageGenPrefs = ref<UserImageGenSettings>(readUserImageGenSettings(auth.user?.id))
const imageGenDialogOpen = ref(false)
const imageGenDraftModel = ref('')
const imageGenDraftQuality = ref<WorkbenchImageDefaultQuality>('medium')
const imageGenDraftSize = ref<WorkbenchImageDefaultSize>('auto')

const imageGenModels = computed(() => workbenchStore.status?.image_models ?? [])
const imageGenAvailable = computed(() => Boolean(workbenchStore.status?.image_enabled && imageGenModels.value.length > 0))
const effectiveImageGenModelId = computed(() => {
  const models = imageGenModels.value
  if (!models.length) return ''
  const custom = imageGenPrefs.value.defaultModel
  if (custom && models.some(item => item.id === custom)) return custom
  const platformDefault = workbenchStore.status?.default_image_model
  if (platformDefault && models.some(item => item.id === platformDefault)) return platformDefault
  return models[0].id
})
const effectiveImageGenModelName = computed(() => {
  const id = effectiveImageGenModelId.value
  if (!id) return ''
  const found = imageGenModels.value.find(item => item.id === id)
  return found?.display_name && found.display_name !== id ? `${found.display_name} (${id})` : id
})
const showImageGenCard = computed(() => {
  if (!imageGenAvailable.value) return false
  return matchesSearch(
    t('workbench.extensions.imageGenName'),
    t('workbench.extensions.imageGenDesc'),
    'imagegen',
    'gpt-image',
    effectiveImageGenModelId.value,
  )
})
const imageGenModelSelectOptions = computed(() => {
  const platformDefault = workbenchStore.status?.default_image_model || imageGenModels.value[0]?.id || ''
  return [
    { value: '', label: t('workbench.extensions.imageGenFollowAdminDefault', { model: platformDefault }) },
    ...imageGenModels.value.map(item => ({
      value: item.id,
      label: item.display_name && item.display_name !== item.id ? `${item.display_name} (${item.id})` : item.id,
    })),
  ]
})
const previewImageGenModel = computed(() => {
  const targetId = imageGenDraftModel.value || workbenchStore.status?.default_image_model || imageGenModels.value[0]?.id
  return imageGenModels.value.find(item => item.id === targetId)
})
const imageGenQualityOptions = computed(() => [
  { value: 'auto', label: t('workbench.extensions.imageGenQualityAuto') },
  { value: 'low', label: t('workbench.extensions.imageGenQualityLow') },
  { value: 'medium', label: t('workbench.extensions.imageGenQualityMedium') },
  { value: 'high', label: t('workbench.extensions.imageGenQualityHigh') },
])
const imageGenSizeOptions = computed(() => [
  { value: 'auto', label: t('workbench.extensions.imageGenSizeAuto') },
  { value: 'square', label: t('workbench.extensions.imageGenSizeSquare') },
  { value: 'landscape', label: t('workbench.extensions.imageGenSizeLandscape') },
  { value: 'portrait', label: t('workbench.extensions.imageGenSizePortrait') },
])

function syncImageGenPrefs() {
  imageGenPrefs.value = readUserImageGenSettings(userId.value)
}

function toggleImageGenEnabled() {
  const id = userId.value
  if (!id) return
  const next = writeUserImageGenSettings(id, { enabled: !imageGenPrefs.value.enabled })
  imageGenPrefs.value = next
  notice.value = t(next.enabled ? 'workbench.extensions.imageGenEnabledToast' : 'workbench.extensions.imageGenDisabledToast')
}

function openImageGenDialog() {
  const current = readUserImageGenSettings(userId.value)
  imageGenDraftModel.value = imageGenModels.value.some(m => m.id === current.defaultModel) ? current.defaultModel : ''
  imageGenDraftQuality.value = current.defaultQuality
  imageGenDraftSize.value = current.defaultSize
  imageGenDialogOpen.value = true
}

function saveImageGenDialog() {
  const id = userId.value
  if (!id) return
  imageGenPrefs.value = writeUserImageGenSettings(id, {
    defaultModel: imageGenDraftModel.value,
    defaultQuality: imageGenDraftQuality.value,
    defaultSize: imageGenDraftSize.value,
  })
  imageGenDialogOpen.value = false
  notice.value = t('workbench.extensions.imageGenSavedToast')
}

const targetId = computed(() => {
  const candidate = route.query.conversation
  if (candidate === 'new') return ''
  if (typeof candidate === 'string') return sessions.value.some(session => session.id === candidate) ? candidate : ''
  return userId.value ? rememberedWorkbenchConversation(userId.value) ?? '' : ''
})
const targetProjectId = computed(() => {
  if (targetId.value) return sessions.value.find(session => session.id === targetId.value)?.projectId
  if (typeof route.query.project === 'string' && projects.value.some(project => project.id === route.query.project)) return route.query.project
  return undefined
})
const targetRunning = computed(() => Boolean(targetId.value && (runtime.isSessionBusy
  ? runtime.isSessionBusy(targetId.value)
  : (runtime.busy && runtime.accountId === userId.value && runtime.sessionId === targetId.value))))

const items = computed<MarketItem[]>(() => {
  const entries = new Map(catalog.value?.plugins.map(entry => [entry.plugin.id, entry]))
  const merged = new Map(offers.map(offer => [offer.plugin.id, offer]))
  for (const entry of entries.values()) if (!merged.has(entry.plugin.id)) {
    merged.set(entry.plugin.id, { plugin: entry.plugin, recommended: false, kind: entry.skillsOnly ? 'skill' : 'plugin' })
  }
  return [...merged.values()].map(item => {
    const entry = entries.get(item.plugin.id)
    return {
      ...item, plugin: entry?.plugin ?? item.plugin, entry,
      enabled: !!entry && (entry.skillsOnly ? entry.skillEnabled : entry.enabled),
      allowed: !!policy.value && nativePluginAllowed(policy.value, item.plugin.id),
    }
  })
})

const allSkillsCount = computed(() => items.value.reduce((acc, item) => acc + (item.entry ? item.plugin.skills.length : 0), 0))
const allPluginsCount = computed(() => items.value.filter(item => item.kind === 'plugin' && (item.entry || item.allowed)).length + (imageGenAvailable.value ? 1 : 0))

const tabs = computed(() => [
  { id: 'skills', category: 'skill' as const, label: t('workbench.extensions.tabSkills'), count: allSkillsCount.value },
  { id: 'plugins', category: 'plugin' as const, label: t('workbench.extensions.tabPlugins'), count: allPluginsCount.value },
])

const needle = computed(() => query.value.trim().toLowerCase())
const matchesSearch = (...values: string[]) => !needle.value || values.some(value => value.toLowerCase().includes(needle.value))
const visibleSkills = computed(() => items.value.flatMap(item => !item.entry ? [] : item.plugin.skills
  .filter(skill => matchesSearch(skill.name, skill.description, item.plugin.name, skill.source?.packageName ?? ''))
  .map(skill => ({ item, skill }))).sort((first, second) => first.skill.name.localeCompare(second.skill.name)))
const visiblePlugins = computed(() => items.value.filter(item => item.kind === 'plugin' && (item.entry || item.allowed) &&
  matchesSearch(pluginTitle(item), item.plugin.name, item.plugin.id, item.plugin.description)))
const managedItem = computed(() => items.value.find(item => item.plugin.id === managed.value?.pluginId))
const managedSkill = computed(() => managedItem.value?.plugin.skills.find(skill => skill.name === managed.value?.skillName))

const connectorEntry = computed(() => catalog.value?.plugins.find(entry => entry.plugin.id === connectorId))
const connectorLive = computed(() => !!userId.value && !!catalog.value?.connector &&
  nativeMCPAuthorizationLive(userId.value, catalog.value.connector.revision))
const connectorAvailable = computed(() => items.value.some(item => item.plugin.id === connectorId && item.enabled && item.allowed))
const connectorSessions = computed(() => sessions.value.filter(session => !session.archived &&
  isNativePluginEnabledFor(connectorEntry.value, session.id, session.projectId)))
const selectedConnectorSession = computed(() => connectorSessions.value.find(session => session.id === connectorSessionId.value))
const connectionOptions = computed(() => connectorSessions.value.map(session => {
  const project = projects.value.find(item => item.id === session.projectId)
  return { value: session.id, label: project ? project.name + ' / ' + session.title : session.title }
}))
watch(connectorSessions, choices => {
  if (!choices.some(session => session.id === connectorSessionId.value)) {
    connectorSessionId.value = choices.find(session => session.id === targetId.value)?.id ?? choices[0]?.id
  }
})
watch(category, () => {
  query.value = ''
  notice.value = ''
  if (importMenu.value) importMenu.value.open = false
})

function pluginTitle(item: MarketItem) {
  if (item.plugin.id !== connectorId) return item.plugin.name
  return policy.value?.oauth?.name || t('workbench.extensions.customMcpName')
}

function skillEnabled(item: MarketItem) {
  return item.enabled && (!item.entry?.skillRevision || item.entry.skillEnabled)
}

function scopeLabel(item: MarketItem) {
  if (item.entry?.scope.kind === 'projects') return t('workbench.extensions.scopeProjects', { count: item.entry.scope.projectIds.length })
  if (item.entry?.scope.kind === 'legacy') return t('workbench.extensions.scopeLegacy')
  return t('workbench.extensions.scopeGlobal')
}

function availableInTarget(item: MarketItem) {
  if (!skillEnabled(item)) return false
  const scope = item.entry?.scope
  if (scope?.kind === 'projects') return !!targetProjectId.value && scope.projectIds.includes(targetProjectId.value)
  if (scope?.kind === 'legacy') return scope.sessionIds.includes(targetId.value)
  return true
}

function refreshCatalog() {
  try {
    if (userId.value) catalog.value = readNativeExtensionCatalog(userId.value)
    syncImageGenPrefs()
  }
  catch (cause) { error.value = cause instanceof Error ? cause.message : '无法读取本机扩展。' }
}

watch(userId, async (id, _, onCleanup) => {
  const controller = new AbortController()
  const { signal } = controller
  onCleanup(() => controller.abort())
  catalog.value = undefined
  policy.value = undefined
  localProjects.value = []
  localSessions.value = []
  scopeItem.value = undefined
  removeItem.value = undefined
  managed.value = undefined
  connectorOpen.value = false
  connectorSessionId.value = undefined
  notice.value = ''
  error.value = ''
  loading.value = Boolean(id)
  busy.value = false
  if (!id) return
  syncImageGenPrefs()
  refreshCatalog()
  try {
    await Promise.all([workbenchStore.refreshStatus(), refreshProjects(id, signal), getNativeExtensionPolicy(signal).then(result => {
      if (!signal.aborted) policy.value = result
    })])
  } catch (cause) {
    if (!signal.aborted) error.value = cause instanceof Error ? cause.message : '暂时无法加载扩展。'
  } finally {
    if (!signal.aborted) loading.value = false
  }
}, { immediate: true })

async function refreshProjects(id: number, signal?: AbortSignal) {
  await withSharedNativeWorkspace(id, async workspace => {
    const [allProjects, allSessions] = await Promise.all([workspace.listProjects(), workspace.listSessions()])
    if (id !== userId.value || signal?.aborted) return
    localProjects.value = allProjects
    localSessions.value = allSessions
  })
}

onMounted(() => window.addEventListener('storage', refreshCatalog))
onUnmounted(() => window.removeEventListener('storage', refreshCatalog))

async function apply(action: (id: number) => Promise<string | void>, onError?: (message: string) => void) {
  const id = userId.value
  if (!id || busy.value) return
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    assertWorkbenchAccountToken(id)
    const result = await action(id)
    if (userId.value === id) {
      assertWorkbenchAccountToken(id)
      refreshCatalog()
      notice.value = result ?? ''
    }
  } catch (cause) {
    if (userId.value === id) {
      const message = cause instanceof Error ? cause.message : '扩展操作失败。'
      if (onError) onError(message)
      else error.value = message
    }
  } finally {
    if (userId.value === id) busy.value = false
  }
}

function manage(item: MarketItem, skill?: NativeSkill) {
  error.value = ''
  managed.value = { pluginId: item.plugin.id, skillName: skill?.name }
}

function toggle(item: MarketItem) {
  return apply(async id => {
    await setNativePluginEnabled(id, item.plugin.id, !item.enabled)
    return item.enabled ? `已停用「${item.plugin.name}」。` : `已启用「${item.plugin.name}」。`
  })
}

function uninstall() {
  const item = removeItem.value
  if (!item) return
  return apply(async id => {
    if (item.plugin.id === connectorId) closeNativeMCPConnection(id)
    await removeNativePlugin(id, item.plugin.id)
    removeItem.value = undefined
    return `已卸载「${item.plugin.name}」。`
  })
}

function askUninstall(item: MarketItem) {
  managed.value = undefined
  error.value = ''
  removeItem.value = item
}

function editScope(item: MarketItem) {
  const scope = item.entry?.scope
  scopeKind.value = scope?.kind ?? 'global'
  scopeProjectIds.value = scope?.kind === 'projects' ? scope.projectIds.filter(id => projects.value.some(project => project.id === id)) : []
  scopeError.value = ''
  managed.value = undefined
  scopeItem.value = item
  if (userId.value) void refreshProjects(userId.value).catch(cause => {
    if (scopeItem.value === item) scopeError.value = cause instanceof Error ? cause.message : '无法读取项目。'
  })
}

function saveScope() {
  const item = scopeItem.value
  if (!item) return
  if (scopeKind.value === 'legacy') { scopeItem.value = undefined; return }
  scopeError.value = ''
  return apply(async id => {
    const scope: NativeExtensionScope = scopeKind.value === 'projects' ? {
      kind: 'projects', projectIds: scopeProjectIds.value.filter(projectId => projects.value.some(project => project.id === projectId)),
    } : {
      kind: 'global',
    }
    await setNativePluginScope(id, item.plugin.id, scope)
    scopeItem.value = undefined
    return `已更新「${item.plugin.name}」的生效范围。`
  }, message => { scopeError.value = message })
}

function pickedFiles(event: Event) {
  const input = event.target as HTMLInputElement
  const result = Array.from(input.files ?? [])
  input.value = ''
  const menu = input.closest('details')
  if (menu) menu.open = false
  return result
}

function importSkills(event: Event) {
  const files = pickedFiles(event)
  if (!files.length || !policy.value?.allow_imports) return
  return apply(async id => {
    const imported = await importNativeSkillFiles(files)
    if (id !== userId.value) return ''
    assertWorkbenchAccountToken(id)
    await importNativeSkills(id, imported.skills)
    if (id === userId.value) query.value = ''
    return `已导入 ${imported.skills.length} 个技能。${imported.hasUnloadedPackageResources ? '包内的运行脚本、提示词和主题没有导入。' : ''}`
  })
}

function importManifest(event: Event) {
  const file = pickedFiles(event)[0]
  if (!file || !policy.value?.allow_imports) return
  return apply(async id => {
    const plugin = await importNativePlugin(file)
    if (id !== userId.value) return ''
    assertWorkbenchAccountToken(id)
    await installNativePlugin(id, plugin)
    if (id === userId.value) query.value = ''
    return `已导入「${plugin.name}」。`
  })
}

function skillMention(item: MarketItem, skill: NativeSkill) { return '$' + item.plugin.id + '/' + skill.name }

async function useSkill(item: MarketItem, skill: NativeSkill) {
  const id = userId.value
  if (!id || !item.allowed || !availableInTarget(item) || targetRunning.value) return
  const conversation = targetId.value
  const project = targetProjectId.value
  const destination = !conversation && project ? workbenchProjectRoute(project) : workbenchConversationRoute(conversation)
  const cancel = stageNativeSkillDraft(id, conversation || undefined, skillMention(item, skill), project)
  try {
    const failure = await router.push(destination)
    const selected = router.currentRoute.value
    if (failure || selected.name !== 'NativeWorkbenchChat' || (selected.params.conversationId ?? '') !== conversation ||
        (!conversation && selected.query.project !== project)) cancel()
  } catch {
    cancel()
    error.value = '暂时无法打开对话。'
  }
}

function openConnector(item: MarketItem) {
  if (!item.allowed) return
  return apply(async id => {
    if (!item.entry) await installNativePlugin(id, item.plugin)
    else if (!item.enabled) await setNativePluginEnabled(id, item.plugin.id, true)
    if (userId.value !== id) return
    assertWorkbenchAccountToken(id)
    refreshCatalog()
    connectorSessionId.value = connectorSessions.value.find(session => session.id === catalog.value?.connector?.sessionId)?.id ??
      connectorSessions.value.find(session => session.id === targetId.value)?.id ?? connectorSessions.value[0]?.id
    connectorOpen.value = true
  })
}
</script>

<style scoped>
.market {
  display: flex;
  flex-direction: column;
  height: 100%;
  overflow: hidden;
}

.market-topbar {
  display: flex;
  flex: none;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 14px 24px;
  border-bottom: 1px solid var(--bc-border);
}

.market-seg {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px;
  border-radius: 12px;
  background: var(--bc-fill);
  border: 1px solid var(--bc-border);
}

.market-seg-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-height: 30px;
  padding: 0 12px;
  border: 0;
  border-radius: 9px;
  background: transparent;
  color: var(--bc-muted);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 150ms ease, color 150ms ease, box-shadow 150ms ease;
}

.market-seg-btn:hover {
  color: var(--bc-ink);
}

.market-seg-btn[aria-pressed="true"] {
  background: var(--bc-page);
  color: var(--bc-ink);
  font-weight: 600;
  box-shadow: 0 1px 4px rgba(18, 21, 55, 0.08);
}

.dark .market-seg-btn[aria-pressed="true"] {
  background: #26283b;
  box-shadow: 0 1px 4px rgba(0, 0, 0, 0.35);
}

.market-seg-count {
  display: inline-flex;
  min-width: 18px;
  height: 18px;
  padding: 0 5px;
  align-items: center;
  justify-content: center;
  border-radius: 999px;
  background: var(--bc-fill-2);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  color: var(--bc-muted);
}

.market-topbar-right {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  gap: 10px;
}

.market-search {
  position: relative;
  width: 240px;
  flex: 0 0 auto;
}

.market-search svg {
  position: absolute;
  inset-inline-start: 10px;
  top: 50%;
  transform: translateY(-50%);
  color: var(--bc-muted);
  pointer-events: none;
}

.market-search input {
  padding-inline-start: 32px;
}

.market-import {
  position: relative;
}

.market-import > summary {
  list-style: none;
  cursor: pointer;
}

.market-import > summary::-webkit-details-marker {
  display: none;
}

.market-import > div {
  position: absolute;
  inset-inline-end: 0;
  top: calc(100% + 6px);
  z-index: 15;
  display: grid;
  min-width: max-content;
  padding: 6px;
  border: 1px solid var(--bc-border);
  border-radius: 12px;
  background: var(--bc-page);
  box-shadow: 0 10px 28px rgba(18, 21, 55, 0.14);
}

.market-import > div > button {
  justify-content: flex-start;
}

.market-content {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 20px 24px 28px;
}

.market-banner {
  margin-bottom: 14px;
  padding: 10px 14px;
  border-radius: 12px;
  font-size: 13px;
}

.market-banner.is-error {
  background: rgba(239, 68, 68, 0.08);
  color: #dc2626;
  border: 1px solid rgba(239, 68, 68, 0.2);
}

.dark .market-banner.is-error {
  color: #fca5a5;
}

.market-banner.is-notice {
  background: rgba(52, 120, 246, 0.08);
  color: #2563eb;
  border: 1px solid rgba(52, 120, 246, 0.2);
}

.dark .market-banner.is-notice {
  color: #93c5fd;
}

.market-message {
  padding: 24px 0;
  text-align: center;
  font-size: 13px;
  color: var(--bc-muted);
}

.market-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(300px, 100%), 1fr));
  gap: 14px;
}

.market-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px;
  border: 1px solid var(--bc-border);
  border-radius: 14px;
  background: var(--bc-page);
  transition: border-color 150ms ease, box-shadow 150ms ease, background-color 150ms ease;
}

.market-card:hover {
  border-color: rgba(52, 120, 246, 0.32);
  background: color-mix(in srgb, var(--bc-fill) 55%, var(--bc-page));
  box-shadow: 0 4px 16px rgba(18, 21, 55, 0.04);
}

.market-card-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.market-icon {
  display: inline-flex;
  width: 38px;
  height: 38px;
  flex: none;
  align-items: center;
  justify-content: center;
  border-radius: 11px;
}

.market-icon.skill {
  background: rgba(52, 120, 246, 0.12);
  color: #2563eb;
}

.dark .market-icon.skill {
  background: rgba(59, 130, 246, 0.2);
  color: #93c5fd;
}

.market-icon.plugin {
  background: rgba(99, 102, 241, 0.12);
  color: #4f46e5;
}

.dark .market-icon.plugin {
  background: rgba(99, 102, 241, 0.22);
  color: #a5b4fc;
}

.market-card-badges {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 6px;
}

.market-scope-tag {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--bc-fill-2);
  color: var(--bc-muted);
  font-size: 11px;
  line-height: 18px;
}

.market-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 500;
  line-height: 18px;
}

.market-pill.is-on { background: rgba(16, 185, 129, 0.12); color: #059669; }
.market-pill.is-off { background: var(--bc-fill-2); color: var(--bc-muted); }
.market-pill.is-warn { background: rgba(245, 158, 11, 0.14); color: #d97706; }

.dark .market-pill.is-on { background: rgba(16, 185, 129, 0.2); color: #6ee7b7; }
.dark .market-pill.is-warn { background: rgba(245, 158, 11, 0.2); color: #fcd34d; }

.market-card-body {
  display: flex;
  flex: 1;
  min-width: 0;
  flex-direction: column;
  gap: 6px;
}

.market-card-body h2 {
  margin: 0;
  font-size: 14.5px;
  font-weight: 600;
  color: var(--bc-ink);
  overflow-wrap: anywhere;
}

.market-card-body p {
  margin: 0;
  font-size: 13px;
  line-height: 1.55;
  color: var(--bc-muted);
  overflow-wrap: anywhere;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.market-trigger-code {
  align-self: flex-start;
  margin-top: 2px;
  padding: 2px 7px;
  border-radius: 6px;
  background: var(--bc-fill);
  color: var(--bc-muted);
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 11.5px;
}

.market-connector-meta {
  display: block;
  max-width: 100%;
  margin-top: 2px;
  font-size: 12px;
  line-height: 1.4;
  color: var(--bc-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.market-card-footer {
  display: flex;
  align-items: center;
  gap: 8px;
  padding-top: 10px;
  border-top: 1px solid var(--bc-border);
}

.market-settings {
  color: var(--bc-muted);
}

.market-empty-card {
  grid-column: 1 / -1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 72px 24px;
  text-align: center;
}

.market-empty-icon {
  display: flex;
  width: 52px;
  height: 52px;
  align-items: center;
  justify-content: center;
  border-radius: 16px;
  background: var(--bc-fill);
  border: 1px solid var(--bc-border);
  color: var(--bc-muted);
  margin-bottom: 4px;
}

.market-empty-card h3 {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  color: var(--bc-ink);
}

.market-empty-card p {
  max-width: 460px;
  margin: 0;
  font-size: 13px;
  line-height: 1.55;
  color: var(--bc-muted);
}

.market-status { color: var(--bc-muted); font-size: 12px; }
.market-session { display: grid; gap: 5px; max-width: 370px; margin-bottom: 14px; font-size: 13px; }
.market-manage { display: grid; gap: 12px; font-size: 14px; overflow-wrap: anywhere; }
.market-manage-controls { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
.market-manage-controls > div { display: grid; gap: 3px; }
.market-manage-controls span { color: var(--bc-muted); font-size: 12px; }
.market-skill-details { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; font-size: 12px; }
.market-manage summary { cursor: pointer; }
.market-manage pre { max-height: 230px; overflow: auto; margin: 6px 0; padding: 10px; border-radius: 10px; background: var(--bc-fill); white-space: pre-wrap; font-size: 12px; }
.market-uninstall { margin-inline-end: auto; color: #b42321; }
:global(html.dark) .market-uninstall { color: #f69491; }
.market-scope-form, .market-project-list { display: grid; gap: 9px; font-size: 13px; }
.market-scope-form legend { font-weight: 650; margin-bottom: 10px; }
.market-scope-form label { display: flex; align-items: center; gap: 7px; }
.market-project-list { max-height: 210px; overflow: auto; padding-inline-start: 17px; }

@media (max-width: 767px) {
  .market-topbar,
  .market-content {
    padding-inline: 14px;
  }
  .market-topbar-right {
    width: 100%;
    flex-wrap: wrap;
  }
  .market-search {
    width: 100%;
    flex: 1 1 180px;
  }
}
</style>
