<template>
  <WorkbenchChatLayout :files-enabled="filesEnabled" mobile-title="扩展" @new-conversation="router.push(workbenchConversationRoute())">
    <div class="bs-chat market">
      <section class="market-content" aria-labelledby="extensions-title">
        <header class="market-header">
          <h1 id="extensions-title">扩展</h1>
          <details v-if="policy?.allow_imports" ref="importMenu" class="market-import">
            <summary class="btn btn-secondary btn-sm">
              <Icon name="plus" size="sm" aria-hidden="true" />{{ category === 'skill' ? '导入技能' : '导入插件' }}
            </summary>
            <div v-if="category === 'skill'">
              <button class="btn btn-ghost btn-sm" type="button" :disabled="busy" @click="skillInput?.click()">SKILL.md 或 ZIP</button>
              <button class="btn btn-ghost btn-sm" type="button" :disabled="busy" @click="folderInput?.click()">技能文件夹</button>
            </div>
            <div v-else>
              <button class="btn btn-ghost btn-sm" type="button" :disabled="busy" @click="manifestInput?.click()">插件清单（JSON）</button>
            </div>
            <input ref="skillInput" type="file" hidden accept=".md,.zip" @change="importSkills" />
            <input ref="folderInput" type="file" hidden webkitdirectory multiple @change="importSkills" />
            <input ref="manifestInput" type="file" hidden accept=".json" @change="importManifest" />
          </details>
        </header>

        <div class="market-controls">
          <div role="group" aria-label="扩展分类" class="market-tabs">
            <button v-for="tab in tabs" :key="tab.id" type="button" :aria-pressed="category === tab.category"
              @click="router.replace({ query: { ...route.query, tab: tab.id } })">{{ tab.label }}</button>
          </div>
          <label class="market-search">
            <Icon name="search" size="sm" aria-hidden="true" />
            <input v-model="query" type="search" class="input" :placeholder="searchLabel" :aria-label="searchLabel" />
          </label>
        </div>

        <p v-if="error" class="bs-chat-small-error" role="alert">{{ error }}</p>
        <p v-if="notice" class="market-message" role="status">{{ notice }}</p>
        <p v-if="loading" class="market-message" role="status">正在加载扩展…</p>

        <section v-else-if="category === 'skill'" class="market-list" aria-label="技能列表">
          <article v-for="{ item, skill } in visibleSkills" :key="item.plugin.id + '/' + skill.name" class="market-row">
            <span class="market-icon skill"><Icon name="book" size="md" aria-hidden="true" /></span>
            <div class="market-row-main">
              <h2>{{ skill.name }}</h2>
              <p>{{ skill.description }}</p>
            </div>
            <div class="market-row-actions">
              <span v-if="!item.allowed" class="market-status">平台已限制</span>
              <span v-else-if="!skillEnabled(item)" class="market-status">已停用</span>
              <button v-else type="button" class="btn btn-secondary btn-sm" :disabled="busy || targetRunning || !availableInTarget(item)"
                :title="!availableInTarget(item) ? '请在适用项目中打开对话' : undefined" :aria-label="'使用 ' + skill.name"
                @click="useSkill(item, skill)">使用</button>
              <button type="button" class="bs-chat-icon market-settings" :aria-label="'管理技能 ' + skill.name" title="管理技能"
                @click="manage(item, skill)"><Icon name="more" size="sm" aria-hidden="true" /></button>
            </div>
          </article>
          <p v-if="!visibleSkills.length" class="market-empty">
            {{ query.trim() ? '没有符合条件的技能。' : policy?.allow_imports ? '暂无技能。导入 SKILL.md、ZIP 或技能文件夹即可开始。' : '暂无可用技能。' }}
          </p>
        </section>

        <section v-else class="market-list" aria-label="插件列表">
          <article v-for="item in visiblePlugins" :key="item.plugin.id" class="market-row">
            <span class="market-icon"><Icon :name="item.plugin.id === connectorId ? 'link' : 'plugin'" size="md" aria-hidden="true" /></span>
            <div class="market-row-main">
              <h2>{{ pluginTitle(item) }}</h2>
              <p>{{ item.plugin.description }}</p>
              <span v-if="item.plugin.id === connectorId && catalog?.connector" class="market-status">
                {{ catalog.connector.name }} · {{ connectorLive ? '已保存授权' : '需重新连接' }}
              </span>
            </div>
            <div class="market-row-actions">
              <span v-if="!item.allowed" class="market-status">平台已限制</span>
              <button v-else-if="item.plugin.id === connectorId" type="button" class="btn btn-secondary btn-sm" :disabled="busy"
                @click="openConnector(item)">{{ catalog?.connector ? '管理连接' : '连接' }}</button>
              <span v-else-if="item.entry" class="market-status">{{ item.enabled ? '已启用' : '已停用' }}</span>
              <button v-if="item.entry" type="button" class="bs-chat-icon market-settings" :aria-label="'管理插件 ' + pluginTitle(item)" title="管理插件"
                @click="manage(item)"><Icon name="more" size="sm" aria-hidden="true" /></button>
            </div>
          </article>
          <p v-if="!visiblePlugins.length" class="market-empty">{{ query.trim() ? '没有符合条件的插件。' : '暂无可用插件。' }}</p>
        </section>
      </section>
    </div>

    <BaseDialog :show="connectorOpen && Boolean(policy && userId && connectorAvailable)" :title="catalog?.connector ? '管理连接' : '连接服务'"
      width="reading" @close="connectorOpen = false">
      <div v-if="connectorSessions.length" class="market-session">
        <label for="market-connector-session">授权对话</label>
        <Select id="market-connector-session" v-model="connectorSessionId" :options="connectionOptions" placeholder="选择已有对话" />
        <p class="market-status">所选资源和工具只对这条对话开放。</p>
      </div>
      <p v-else class="text-sm">先在插件生效范围内创建一条对话，再连接服务。</p>
      <NativeExtensionsPanel v-if="selectedConnectorSession && userId && policy" :user-id="userId"
        :session-id="selectedConnectorSession.id" :project-id="selectedConnectorSession.projectId"
        :policy="policy" :connector="catalog?.connector" @change="refreshCatalog" />
    </BaseDialog>

    <BaseDialog :show="Boolean(managedItem)" :title="managedSkill?.name ?? (managedItem ? pluginTitle(managedItem) : '管理扩展')"
      width="reading" @close="managed = undefined">
      <template v-if="managedItem">
        <div class="market-manage">
          <p>{{ managedSkill?.description || managedItem.plugin.description }}</p>
          <div v-if="managedSkill" class="market-skill-details">
            <button type="button" class="btn btn-secondary btn-sm" @click="copyToClipboard(skillMention(managedItem, managedSkill))">复制调用名</button>
            <code>{{ skillMention(managedItem, managedSkill) }}</code>
          </div>
          <div v-if="managedItem.entry" class="market-manage-controls">
            <div>
              <strong>生效范围</strong>
              <span>{{ scopeLabel(managedItem) }}</span>
            </div>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || !managedItem.allowed" @click="editScope(managedItem)">修改范围</button>
          </div>
          <template v-if="managedSkill">
            <p v-if="managedSkill.source" class="text-sm text-gray-500 dark:text-gray-400">
              来源 {{ managedSkill.source.packageName }} {{ managedSkill.source.packageVersion ?? '' }} · {{ managedSkill.source.path }}
            </p>
            <details>
              <summary>技能内容</summary>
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
        <button type="button" class="btn btn-ghost market-uninstall" :disabled="busy" @click="askUninstall(managedItem)">卸载</button>
        <button type="button" class="btn btn-secondary" :disabled="busy || (!managedItem.allowed && !managedItem.enabled)"
          @click="toggle(managedItem)">{{ managedItem.enabled ? '停用' : '启用' }}</button>
      </template>
    </BaseDialog>

    <BaseDialog :show="scopeItem !== undefined" title="扩展生效范围" width="narrow" @close="scopeItem = undefined">
      <fieldset v-if="scopeItem" class="market-scope-form">
        <legend>{{ scopeItem.plugin.name }}</legend>
        <label v-if="scopeItem.entry?.scope.kind === 'legacy'"><input v-model="scopeKind" type="radio" name="extension-scope" value="legacy" /> 保留原有会话范围</label>
        <label><input v-model="scopeKind" type="radio" name="extension-scope" value="global" /> 全局 · 所有项目和独立对话</label>
        <label><input v-model="scopeKind" type="radio" name="extension-scope" value="projects" /> 指定项目 · 这些项目下的全部对话</label>
        <div v-if="scopeKind === 'projects'" class="market-project-list">
          <label v-for="project in projects" :key="project.id">
            <input v-model="scopeProjectIds" type="checkbox" :value="project.id" /> {{ project.name }}
          </label>
          <p v-if="!projects.length">先在侧栏创建项目，再设置指定项目范围。</p>
        </div>
        <p v-if="scopeError" role="alert" class="text-sm text-red-700 dark:text-red-400">{{ scopeError }}</p>
      </fieldset>
      <template #footer>
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="scopeItem = undefined">取消</button>
        <button type="button" class="btn btn-primary" :disabled="busy || (scopeKind === 'projects' && !scopeProjectIds.length)" @click="saveScope">保存</button>
      </template>
    </BaseDialog>

    <BaseDialog :show="removeItem !== undefined" title="卸载扩展" width="narrow" @close="removeItem = undefined">
      <p v-if="removeItem">卸载「{{ removeItem.plugin.name }}」？</p>
      <p v-if="error" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ error }}</p>
      <template #footer>
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="removeItem = undefined">取消</button>
        <button type="button" class="btn btn-danger" :disabled="busy" @click="uninstall">卸载</button>
      </template>
    </BaseDialog>
  </WorkbenchChatLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import WorkbenchChatLayout from '@/components/layout/WorkbenchChatLayout.vue'
import { workbenchChatApi } from '@/api/workbenchChat'
import { useAuthStore } from '@/stores/auth'
import { useNativeWorkbenchStore } from '@/stores/nativeWorkbench'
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
import { openNativeWorkspace, type NativeSession, type NativeWorkspaceProject } from '@/workbench-native/workspace'
import { assertWorkbenchAccountToken } from '@/workbench-native/workspace/cloud'
import type { NativeSkill } from '@/workbench-native/extensions/definitions'
import '@/components/workbench/chat/chat.css'

type Category = 'plugin' | 'skill'
type Entry = NativeExtensionCatalog['plugins'][number]
type MarketItem = ReturnType<typeof listNativeMarketplaceExtensions>[number] & {
  entry?: Entry
  enabled: boolean
  allowed: boolean
}

const tabs = [{ id: 'skills', category: 'skill', label: '技能' }, { id: 'plugins', category: 'plugin', label: '插件' }] as const
const offers = listNativeMarketplaceExtensions()
const router = useRouter()
const route = useRoute()
const auth = useAuthStore()
const runtime = useNativeWorkbenchStore()
const { copyToClipboard } = useClipboard()
const userId = computed(() => auth.user?.id)
const catalog = shallowRef<NativeExtensionCatalog>()
const policy = shallowRef<NativeExtensionPolicy>()
const projects = shallowRef<NativeWorkspaceProject[]>([])
const sessions = shallowRef<NativeSession[]>([])
const category = computed<Category>(() => route.query.tab === 'plugins' ? 'plugin' : 'skill')
const searchLabel = computed(() => category.value === 'skill' ? '搜索技能' : '搜索插件')
const query = ref('')
const busy = ref(false)
const loading = ref(true)
const filesEnabled = ref(false)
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
const targetRunning = computed(() => runtime.busy && runtime.accountId === userId.value && runtime.sessionId === targetId.value)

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
  return policy.value?.oauth?.name || '自定义服务（MCP）'
}

function skillEnabled(item: MarketItem) {
  return item.enabled && (!item.entry?.skillRevision || item.entry.skillEnabled)
}

function scopeLabel(item: MarketItem) {
  if (item.entry?.scope.kind === 'projects') return '指定项目（' + item.entry.scope.projectIds.length + '）'
  if (item.entry?.scope.kind === 'legacy') return '旧版会话范围'
  return '全局生效'
}

function availableInTarget(item: MarketItem) {
  if (!skillEnabled(item)) return false
  const scope = item.entry?.scope
  if (scope?.kind === 'projects') return !!targetProjectId.value && scope.projectIds.includes(targetProjectId.value)
  if (scope?.kind === 'legacy') return scope.sessionIds.includes(targetId.value)
  return true
}

function refreshCatalog() {
  try { if (userId.value) catalog.value = readNativeExtensionCatalog(userId.value) }
  catch (cause) { error.value = cause instanceof Error ? cause.message : '无法读取本机扩展。' }
}

watch(userId, async (id, _, onCleanup) => {
  const controller = new AbortController()
  const { signal } = controller
  onCleanup(() => controller.abort())
  catalog.value = undefined
  policy.value = undefined
  projects.value = []
  sessions.value = []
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
  refreshCatalog()
  const status = workbenchChatApi.status().then(result => {
    if (!signal.aborted) filesEnabled.value = result.files_enabled === true
  }).catch(() => {})
  try {
    await Promise.all([status, refreshProjects(id, signal), getNativeExtensionPolicy(signal).then(result => {
      if (!signal.aborted) policy.value = result
    })])
  } catch (cause) {
    if (!signal.aborted) error.value = cause instanceof Error ? cause.message : '暂时无法加载扩展。'
  } finally {
    if (!signal.aborted) loading.value = false
  }
}, { immediate: true })

async function refreshProjects(id: number, signal?: AbortSignal) {
  const workspace = await openNativeWorkspace(id)
  try {
    const [allProjects, allSessions] = await Promise.all([workspace.listProjects(), workspace.listSessions()])
    if (id !== userId.value || signal?.aborted) return
    projects.value = allProjects
    sessions.value = allSessions
  } finally {
    workspace.close()
  }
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
    return item.enabled ? '已停用「' + item.plugin.name + '」。' : '已启用「' + item.plugin.name + '」。'
  })
}

function uninstall() {
  const item = removeItem.value
  if (!item) return
  return apply(async id => {
    if (item.plugin.id === connectorId) closeNativeMCPConnection(id)
    await removeNativePlugin(id, item.plugin.id)
    removeItem.value = undefined
    return '已卸载「' + item.plugin.name + '」。'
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
    return '已更新「' + item.plugin.name + '」的生效范围。'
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
    return '已导入「' + plugin.name + '」。'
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
.market { height: 100%; overflow: auto; }
.market-content { max-width: 920px; margin-inline: auto; padding: clamp(20px, 4.2vw, 52px); }
.market-header, .market-controls, .market-row, .market-row-actions, .market-manage-controls, .market-skill-details { display: flex; align-items: center; gap: 10px; }
.market-header, .market-controls, .market-manage-controls { justify-content: space-between; }
.market-header h1 { margin: 0; font-size: clamp(24px, 3vw, 32px); font-weight: 650; }
.market-import { position: relative; }
.market-import > summary { list-style: none; cursor: pointer; }
.market-import > summary::-webkit-details-marker { display: none; }
.market-import > div { position: absolute; inset-inline-end: 0; top: calc(100% + 6px); z-index: 5; display: grid; min-width: max-content; padding: 4px; border: 1px solid var(--bc-border); border-radius: 9px; background: var(--bc-page); box-shadow: 0 6px 18px rgb(0 0 0 / 8%); }
.market-import > div > button { justify-content: flex-start; }
.market-controls { flex-wrap: wrap; gap: 10px; margin: 20px 0 0; border-bottom: 1px solid var(--bc-border); }
.market-tabs { display: flex; gap: 16px; }
.market-tabs button { padding: 9px 6px; border-bottom: 2px solid transparent; color: var(--bc-muted); }
.market-tabs button[aria-pressed="true"] { border-bottom-color: var(--bc-blue); color: var(--bc-ink); font-weight: 600; }
.market-search { position: relative; width: min(220px, 100%); margin-bottom: 6px; }
.market-search svg { position: absolute; inset-inline-start: 9px; top: 50%; transform: translateY(-50%); color: var(--bc-muted); pointer-events: none; }
.market-search input { min-height: 32px; padding-block: 5px; padding-inline-start: 31px; }
.market-message, .market-empty { padding: 16px 0; font-size: 13px; color: var(--bc-muted); }
.market-row { min-height: 73px; padding: 12px 2px; border-bottom: 1px solid var(--bc-border); }
.market-icon { display: grid; place-items: center; flex: none; width: 34px; height: 34px; border-radius: 8px; background: var(--bc-fill); color: var(--bc-muted); }
.market-icon.skill { color: var(--bc-blue); }
.market-row-main { flex: 1; min-width: 0; }
.market-row h2 { margin: 0; font-size: 14px; font-weight: 650; overflow-wrap: anywhere; }
.market-row p { margin-top: 2px; font-size: 13px; line-height: 1.5; color: var(--bc-muted); overflow-wrap: anywhere; }
.market-row-actions { flex: none; justify-self: end; gap: 5px; }
.market-status { color: #5e6773; font-size: 12px; }
:global(html.dark) .market-status { color: #aeb1bb; }
.market-settings { color: var(--bc-muted); }
.market-session { display: grid; gap: 5px; max-width: 370px; margin-bottom: 14px; font-size: 13px; }
.market-manage { display: grid; gap: 12px; font-size: 14px; overflow-wrap: anywhere; }
.market-manage-controls > div { display: grid; gap: 3px; }
.market-manage-controls span { color: #5e6773; font-size: 12px; }
:global(html.dark) .market-manage-controls span { color: #aeb1bb; }
.market-skill-details { flex-wrap: wrap; font-size: 12px; }
.market-manage summary { cursor: pointer; }
.market-manage pre { max-height: 230px; overflow: auto; margin: 6px 0; padding: 10px; border-radius: 7px; background: rgb(128 128 128 / 9%); white-space: pre-wrap; font-size: 12px; }
.market-uninstall { margin-inline-end: auto; color: #b42321; }
:global(html.dark) .market-uninstall { color: #f69491; }
.market-scope-form, .market-project-list { display: grid; gap: 9px; font-size: 13px; }
.market-scope-form legend { font-weight: 650; margin-bottom: 10px; }
.market-scope-form label { display: flex; align-items: center; gap: 7px; }
.market-project-list { max-height: 210px; overflow: auto; padding-inline-start: 17px; }
@media (max-width: 480px) {
  .market-search { width: min(160px, 55%); }
  .market-row { gap: 7px; }
  .market-row-actions { gap: 2px; }
}
</style>
