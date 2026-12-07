<template>
  <aside
    class="sidebar"
    :class="[
      sidebarCollapsed ? 'w-[106px] lg:w-[106px]' : 'w-[280px]',
      { '-translate-x-full lg:translate-x-0': !mobileOpen }
    ]"
  >
    <button
      type="button"
      class="sidebar-edge-toggle"
      :title="sidebarCollapsed ? t('nav.expand') : t('nav.collapse')"
      :aria-label="sidebarCollapsed ? t('nav.expand') : t('nav.collapse')"
      :aria-expanded="!sidebarCollapsed"
      @click="toggleSidebar"
    >
      <Icon :name="sidebarCollapsed ? 'chevronRight' : 'chevronLeft'" size="sm" />
    </button>

    <!-- Logo/Brand -->
    <div class="sidebar-header" :class="{ 'sidebar-header-collapsed': sidebarCollapsed }">
      <!-- Custom Logo or Default Logo -->
      <router-link
        :to="homePath"
        class="sidebar-logo flex h-[39px] w-[39px] items-center justify-center overflow-hidden bg-transparent"
        @click="handleMenuItemClick(homePath)"
      >
        <img v-if="settingsLoaded" :src="siteLogo || '/logo.svg'" alt="Logo" class="h-full w-full object-contain" />
      </router-link>
      <div class="sidebar-brand" :class="{ 'sidebar-brand-collapsed': sidebarCollapsed }" :aria-hidden="sidebarCollapsed ? 'true' : 'false'">
        <router-link
          :to="homePath"
          class="sidebar-brand-title text-[0.94rem] font-medium text-[#121537] dark:text-white"
          @click="handleMenuItemClick(homePath)"
        >
          {{ siteName }}
        </router-link>
        <!-- Version Badge -->
        <VersionBadge :version="siteVersion" />
      </div>
    </div>

    <UserAreaSwitcher
      v-if="isAdmin || !appStore.backendModeEnabled"
      :area="workspace.area"
      :collapsed="sidebarCollapsed"
      :console-to="areaDestination('console')"
      :workbench-to="areaDestination('workbench')"
      @navigate="handleMenuItemClick"
    />

    <!-- Navigation -->
    <nav ref="sidebarNavRef" class="sidebar-nav scrollbar-hide">
      <!-- Admin View: Admin menu first, then personal menu -->
      <template v-if="isAdmin">
        <!-- Admin Section -->
        <div class="sidebar-section">
          <div class="sidebar-section-title" :class="{ 'sidebar-section-title-collapsed': sidebarCollapsed }" :aria-hidden="sidebarCollapsed ? 'true' : 'false'">
            <span class="sidebar-section-title-text" :class="{ 'sidebar-section-title-text-collapsed': sidebarCollapsed }">{{ t(workspace.area === 'workbench' ? 'nav.workbenchManagement' : 'nav.platformManagement') }}</span>
          </div>
          <template v-for="item in adminNavItems" :key="item.path">
            <!-- Collapsible group (has children) -->
            <template v-if="item.children?.length">
              <button
                type="button"
                class="sidebar-link w-full"
                :class="{
                  'sidebar-link-active': isGroupActive(item) && !isGroupExpanded(item),
                  'sidebar-link-collapsed': sidebarCollapsed
                }"
                :title="sidebarCollapsed ? item.label : undefined"
                @click="handleGroupClick(item)"
              >
                <component :is="item.icon" class="h-5 w-5 flex-shrink-0" />
                <span
                  class="sidebar-label sidebar-label-flex"
                  :class="{ 'sidebar-label-collapsed': sidebarCollapsed }"
                  :aria-hidden="sidebarCollapsed ? 'true' : 'false'"
                >
                  <span class="min-w-0 truncate">{{ item.label }}</span>
                  <ChevronDownIcon
                    class="h-4 w-4 flex-shrink-0 transition-transform duration-200"
                    :class="isGroupExpanded(item) ? 'rotate-180' : ''"
                  />
                </span>
              </button>
              <!-- Children -->
              <div v-if="!sidebarCollapsed && isGroupExpanded(item)" class="mb-1 ml-4 border-l border-gray-200 pl-2 dark:border-dark-600">
                <router-link
                  v-for="child in item.children"
                  :key="child.path"
                  :to="child.path"
                  class="sidebar-link"
                  :class="{ 'sidebar-link-active': route.path === child.path }"
                  @click="handleMenuItemClick(child.path)"
                >
                  <component :is="child.icon" class="h-4 w-4 flex-shrink-0" />
                  <span>{{ child.label }}</span>
                </router-link>
              </div>
            </template>
            <!-- Normal item (no children) -->
            <router-link
              v-else
              :to="item.path"
              class="sidebar-link"
              :class="{ 'sidebar-link-active': isActive(item.path), 'sidebar-link-collapsed': sidebarCollapsed }"
              :title="sidebarCollapsed ? item.label : undefined"
              :id="
                item.path === '/admin/accounts'
                  ? 'sidebar-channel-manage'
                  : item.path === '/admin/groups'
                    ? 'sidebar-group-manage'
                    : item.path === '/admin/redeem'
                      ? 'sidebar-wallet'
                      : undefined
              "
              @click="handleMenuItemClick(item.path)"
            >
              <span v-if="item.iconSvg" class="h-5 w-5 flex-shrink-0 sidebar-svg-icon" v-html="sanitizeSvg(item.iconSvg)"></span>
              <component v-else :is="item.icon" class="h-5 w-5 flex-shrink-0" />
              <span class="sidebar-label" :class="{ 'sidebar-label-collapsed': sidebarCollapsed }" :aria-hidden="sidebarCollapsed ? 'true' : 'false'">{{ item.label }}</span>
            </router-link>
          </template>
        </div>

        <!-- Personal Section for Admin (hidden in simple mode) -->
        <div v-if="!authStore.isSimpleMode && personalNavItems.length" class="sidebar-section">
          <div class="sidebar-section-title" :class="{ 'sidebar-section-title-collapsed': sidebarCollapsed }" :aria-hidden="sidebarCollapsed ? 'true' : 'false'">
            <span class="sidebar-section-title-text" :class="{ 'sidebar-section-title-text-collapsed': sidebarCollapsed }">
              {{ t(workspace.area === 'workbench' ? 'nav.myCreations' : 'nav.myAccount') }}
            </span>
          </div>

          <router-link
            v-for="item in personalNavItems"
            :key="item.path"
            :to="item.path"
            class="sidebar-link"
            :class="{ 'sidebar-link-active': isActive(item.path), 'sidebar-link-collapsed': sidebarCollapsed }"
            :title="sidebarCollapsed ? item.label : undefined"
            :data-tour="item.path === '/keys' ? 'sidebar-my-keys' : undefined"
            @click="handleMenuItemClick(item.path)"
          >
            <span v-if="item.iconSvg" class="h-5 w-5 flex-shrink-0 sidebar-svg-icon" v-html="sanitizeSvg(item.iconSvg)"></span>
            <component v-else :is="item.icon" class="h-5 w-5 flex-shrink-0" />
            <span class="sidebar-label" :class="{ 'sidebar-label-collapsed': sidebarCollapsed }" :aria-hidden="sidebarCollapsed ? 'true' : 'false'">{{ item.label }}</span>
            <!-- 未读红点：展开态贴右，收起态浮在图标右上角 -->
            <span
              v-if="resolveBadge(item) > 0"
              class="ml-auto flex h-4 min-w-4 items-center justify-center rounded-full bg-red-500 px-1 text-[10px] font-semibold leading-none text-white"
              :class="sidebarCollapsed ? 'sidebar-badge-collapsed absolute right-1.5 top-1.5 ml-0' : ''"
              :aria-label="t('tickets.unreadCount', { count: resolveBadge(item) })"
            >{{ resolveBadge(item) > 99 ? '99+' : resolveBadge(item) }}</span>
          </router-link>
        </div>
      </template>

      <!-- Regular User View -->
      <template v-else-if="!appStore.backendModeEnabled">
        <div class="sidebar-section">
          <router-link
            v-for="item in userNavItems"
            :key="item.path"
            :to="item.path"
            class="sidebar-link"
            :class="{ 'sidebar-link-active': isActive(item.path), 'sidebar-link-collapsed': sidebarCollapsed }"
            :title="sidebarCollapsed ? item.label : undefined"
            :data-tour="item.path === '/keys' ? 'sidebar-my-keys' : undefined"
            @click="handleMenuItemClick(item.path)"
          >
            <span v-if="item.iconSvg" class="h-5 w-5 flex-shrink-0 sidebar-svg-icon" v-html="sanitizeSvg(item.iconSvg)"></span>
            <component v-else :is="item.icon" class="h-5 w-5 flex-shrink-0" />
            <span class="sidebar-label" :class="{ 'sidebar-label-collapsed': sidebarCollapsed }" :aria-hidden="sidebarCollapsed ? 'true' : 'false'">{{ item.label }}</span>
            <!-- 未读红点：展开态贴右，收起态浮在图标右上角 -->
            <span
              v-if="resolveBadge(item) > 0"
              class="ml-auto flex h-4 min-w-4 items-center justify-center rounded-full bg-red-500 px-1 text-[10px] font-semibold leading-none text-white"
              :class="sidebarCollapsed ? 'sidebar-badge-collapsed absolute right-1.5 top-1.5 ml-0' : ''"
              :aria-label="t('tickets.unreadCount', { count: resolveBadge(item) })"
            >{{ resolveBadge(item) > 99 ? '99+' : resolveBadge(item) }}</span>
          </router-link>
        </div>
      </template>
    <ConversationList v-if="workspace.area === 'workbench' && workspace.context === 'personal' && route.path.startsWith('/workbench/chat') && !sidebarCollapsed" />
    </nav>

    <div class="sidebar-foot">
      <div v-if="authStore.user && !sidebarCollapsed" class="sidebar-balance">
        <small>{{ t('common.balance') }}</small>
        <div class="sidebar-balance-row">
          <span>{{ formatSidebarMoney(Number(authStore.user.balance || 0)) }}</span>
          <button type="button" class="sidebar-recharge" @click="goToPurchase">{{ t('nav.recharge') }}</button>
        </div>
        <small v-if="Number(authStore.user.frozen_balance || 0) > 0">{{ t('common.frozenBalance') }} {{ formatSidebarMoney(Number(authStore.user.frozen_balance || 0)) }}</small>
      </div>
      <AccountMenu placement="sidebar" :collapsed="sidebarCollapsed" />
    </div>
  </aside>

  <!-- Mobile Overlay -->
  <transition name="fade">
    <div
      v-if="mobileOpen"
      class="fixed inset-0 z-30 bg-black/50 lg:hidden"
      @click="closeMobile"
    ></div>
  </transition>
</template>

<script setup lang="ts">
import { computed, h, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAdminSettingsStore, useAppStore, useAuthStore, useOnboardingStore, useTicketStore } from '@/stores'
import VersionBadge from '@/components/common/VersionBadge.vue'
import UserAreaSwitcher from './UserAreaSwitcher.vue'
import AccountMenu from './AccountMenu.vue'
import Icon from '@/components/icons/Icon.vue'
import { sanitizeSvg } from '@/utils/sanitize'
import { sanitizeUrl } from '@/utils/url'
import { FeatureFlags, makeSidebarFlag } from '@/utils/featureFlags'
import { resolveSiteBillingMode } from '@/utils/siteBillingMode'
import { useBatchImageAccess } from '@/composables/useBatchImageAccess'
import ConversationList from '@/components/workbench/chat/ConversationList.vue'
import { workbenchChatApi } from '@/api/workbenchChat'
import type { ChatStatus } from '@/types/workbenchChat'
import { useWorkspaceNavigationStore } from '@/stores/workspaceNavigation'
import { workspaceDefault, workspaceKey, workspaceLocation, type WorkspaceArea } from '@/router/workspace'
import { desktopDownloadPath } from '@/router/desktopDownloadRoutes'
import { formatCurrentBillingAmount } from '@/utils/billingCurrency'

interface NavItem {
  path: string
  label: string
  icon: unknown
  /**
   * 未读等提示数。>0 时在菜单右侧（收起态在图标右上角）渲染红点。
   * 用 getter 传，保证 computed 能追踪到 store 变化。
   */
  badge?: () => number
  iconSvg?: string
  hideInSimpleMode?: boolean
  children?: NavItem[]
  /**
   * When true, the parent item only toggles the expand/collapse state and
   * does NOT navigate to its `path`. The `path` is purely a stable key.
   */
  expandOnly?: boolean
  /**
   * 可选的功能开关 getter。返回 false 时菜单项被隐藏；返回 undefined/true 时显示。
   * 宽容策略（undefined → 显示）避免 public settings 未加载完成时菜单闪烁消失。
   * Getter 里访问的 reactive 来源（store / composable）会被 computed 自动追踪，
   * 开关切换时菜单自动更新。
   */
  featureFlag?: () => boolean | undefined
}

// applyFeatureFlags 递归过滤掉 featureFlag() === false 的节点（含子节点）。
// 使用 `!== false` 宽容语义：undefined（设置未加载）或 true 都视为显示。
function applyFeatureFlags(items: NavItem[]): NavItem[] {
  const out: NavItem[] = []
  for (const item of items) {
    if (item.featureFlag && item.featureFlag() === false) continue
    if (item.children) {
      out.push({ ...item, children: applyFeatureFlags(item.children) })
    } else {
      out.push(item)
    }
  }
  return out
}

const { t } = useI18n()

const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const ticketStore = useTicketStore()
const authStore = useAuthStore()
const onboardingStore = useOnboardingStore()
const adminSettingsStore = useAdminSettingsStore()
const workspaceNavigation = useWorkspaceNavigationStore()
const chatFlags = ref<ChatStatus | null>(null)
watch(() => authStore.user?.id, async id => {
 chatFlags.value = null
 if (!id) return
 try { const flags = await workbenchChatApi.status(); if (authStore.user?.id === id) chatFlags.value = flags } catch { /* feature is not exposed if unavailable */ }
}, { immediate: true })
const { canUseBatchImage, refreshBatchImageAccess } = useBatchImageAccess()

// Mobile drawers always show labels. Resizing an open drawer back to desktop
// must still honor AppLayout's 58px collapsed-rail offset.
const desktopQuery = window.matchMedia('(min-width: 1024px)')
const desktopViewport = ref(desktopQuery.matches)
const sidebarCollapsed = computed(() => appStore.sidebarCollapsed && (desktopViewport.value || !appStore.mobileOpen))
const mobileOpen = computed(() => appStore.mobileOpen)
const isAdmin = computed(() => authStore.isAdmin)
const sidebarNavRef = ref<HTMLElement | null>(null)

const adminCustomIds = computed(() => isAdmin.value ? adminSettingsStore.customMenuItems.filter(item => item.visibility === 'admin').map(item => item.id) : [])
const workspace = computed(() => workspaceLocation(route, adminCustomIds.value))
const homePath = computed(() => workspaceDefault(workspace.value.area, workspace.value.context, isAdmin.value))
const currentScrollKey = computed(() => workspaceKey(workspace.value.area, workspace.value.context))
let scrollOwner = { userId: authStore.user?.id ?? null, key: currentScrollKey.value }
let restoringScroll = false

function saveSidebarScroll() {
  if (!sidebarNavRef.value || restoringScroll || scrollOwner.userId !== (authStore.user?.id ?? null)) return
  appStore.sidebarScrollTop = sidebarNavRef.value.scrollTop
  workspaceNavigation.saveScroll(scrollOwner.key, sidebarNavRef.value.scrollTop)
}

// CustomPageView can reuse the same AppLayout while switching from an admin
// custom menu to a personal one; move scroll ownership without a remount.
watch(() => [authStore.user?.id ?? null, currentScrollKey.value] as const, async ([userId, key], _previous, onCleanup) => {
  saveSidebarScroll()
  scrollOwner = { userId, key }
  restoringScroll = true
  let cancelled = false
  onCleanup(() => { cancelled = true })
  await nextTick()
  if (cancelled) return
  if (sidebarNavRef.value) sidebarNavRef.value.scrollTop = workspaceNavigation.scrollPositions[key] ?? 0
  restoringScroll = false
})

watch(() => authStore.user?.id ?? null, userId => workspaceNavigation.syncUser(userId), { immediate: true, flush: 'sync' })
watch(() => [route.fullPath, adminCustomIds.value.join(',')] as const,
  () => workspaceNavigation.remember(route, adminCustomIds.value), { immediate: true })

// Per-group expand/collapse overrides. A group with no entry follows the
// automatic behavior (expanded while the active route is one of its children);
// a chevron click records the user's choice, which wins over the automatic
// state so an active group can still be collapsed manually.
const groupExpandOverrides = ref<Map<string, boolean>>(new Map())

// Site settings from appStore (cached, no flicker)
const siteName = computed(() => appStore.siteName)
const siteLogo = computed(() => sanitizeUrl(appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const siteVersion = computed(() => appStore.siteVersion)
const settingsLoaded = computed(() => appStore.publicSettingsLoaded)

// Filled two-tone menu marks. Inactive links desaturate them in CSS.
const ACCENT = '#1a34c2'
const SOFT = '#bcc4eb'

function oxaIcon(children: ReturnType<typeof h>[]) {
  return {
    render: () =>
      h(
        'svg',
        {
          class: 'oxa-duo',
          xmlns: 'http://www.w3.org/2000/svg',
          viewBox: '0 0 24 24',
          fill: 'none'
        },
        children
      )
  }
}

const box = (x: number, y: number, w: number, height: number, fill: string, rx = 2) =>
  h('rect', { x, y, width: w, height, rx, fill })
const dot = (cx: number, cy: number, radius: number, fill: string) =>
  h('circle', { cx, cy, r: radius, fill })
const shape = (d: string, fill: string) => h('path', { d, fill })

const DashboardIcon = oxaIcon([
  box(2, 2, 9, 9, ACCENT, 2.4),
  box(13, 2, 9, 9, SOFT, 2.4),
  box(2, 13, 9, 9, SOFT, 2.4),
  box(13, 13, 9, 9, SOFT, 2.4)
])

const KeyIcon = oxaIcon([
  dot(8.2, 9, 4.6, ACCENT),
  dot(8.2, 9, 1.8, SOFT),
  box(11, 7.8, 10, 2.6, SOFT, 1.3),
  box(16.4, 10.2, 2.2, 3.2, ACCENT, 0.7)
])

const TicketSupportIcon = oxaIcon([
  shape('M5 6.6A2.6 2.6 0 0 1 7.6 4h8.8A2.6 2.6 0 0 1 19 6.6v6.6A2.6 2.6 0 0 1 16.4 15.8H11l-3.6 3.4v-3.4H7.6A2.6 2.6 0 0 1 5 13.2Z', SOFT),
  dot(9.2, 10.4, 1.15, ACCENT),
  dot(12, 10.4, 1.15, ACCENT),
  dot(14.8, 10.4, 1.15, ACCENT)
])

const ImageStudioIcon = oxaIcon([
  dot(12, 12, 8, SOFT),
  dot(9, 9.2, 1.7, ACCENT),
  dot(14.2, 8.4, 1.5, ACCENT),
  dot(15.4, 12.6, 1.5, ACCENT),
  dot(11.2, 14.6, 1.4, ACCENT)
])

const BatchImageIcon = oxaIcon([
  box(7.4, 4.2, 9.2, 3.2, ACCENT, 1.4),
  box(3, 7.2, 18, 12.2, SOFT, 3),
  dot(12, 13.2, 3.1, ACCENT),
  dot(12, 13.2, 1.3, SOFT)
])

const ChartIcon = oxaIcon([
  box(3.2, 13, 4.6, 7.6, SOFT, 1.6),
  box(9.7, 7.4, 4.6, 13.2, ACCENT, 1.6),
  box(16.2, 4, 4.6, 16.6, SOFT, 1.6)
])

const GiftIcon = oxaIcon([
  box(3, 11, 18, 9.4, SOFT, 2.2),
  box(2.2, 7.4, 19.6, 4, ACCENT, 1.4),
  box(10.7, 7.4, 2.6, 13, ACCENT, 0.8),
  dot(8.2, 6.2, 2, SOFT),
  dot(15.8, 6.2, 2, SOFT)
])

const UserIcon = oxaIcon([
  dot(12, 8, 3.6, ACCENT),
  shape('M5.2 19.8c1.1-3.5 3.6-5.2 6.8-5.2s5.7 1.7 6.8 5.2c.3.8-.3 1.6-1.1 1.6H6.3c-.8 0-1.4-.8-1.1-1.6Z', SOFT)
])

const UsersIcon = oxaIcon([
  dot(9, 8.2, 3.1, ACCENT),
  dot(16.2, 9, 2.5, SOFT),
  shape('M3.8 19.4c.9-3 3-4.5 5.6-4.5 2.4 0 4.3 1.3 5.3 3.6.2.5 0 1-.5 1.1H4.4c-.6 0-.9-.6-.6-1.2Z', SOFT),
  shape('M13.2 18.6c.4-1.6 1.5-2.7 3.2-2.7 1.5 0 2.6.8 3.2 2.2.2.4 0 .9-.5.9h-5.4c-.2 0-.4-.2-.5-.4Z', ACCENT)
])

const FolderIcon = oxaIcon([
  box(3, 8.4, 18, 11.2, SOFT, 2.4),
  shape('M3 9.2V8A2 2 0 0 1 5 6h3.3L10 8.4H5.2A2.2 2.2 0 0 0 3 9.2Z', ACCENT)
])

const ChannelIcon = oxaIcon([
  box(3.5, 4, 17, 4.4, ACCENT, 1.8),
  box(3.5, 9.8, 17, 4.4, SOFT, 1.8),
  box(3.5, 15.6, 17, 4.4, SOFT, 1.8)
])

const CreditCardIcon = oxaIcon([
  box(2.2, 5.2, 19.6, 13.6, SOFT, 2.8),
  box(2.2, 9, 19.6, 3.2, ACCENT, 0),
  dot(7.2, 15.2, 1.3, ACCENT)
])

const RechargeSubscriptionIcon = oxaIcon([
  box(3, 6.2, 18, 12.4, SOFT, 2.6),
  box(3, 6.2, 18, 4.2, ACCENT, 2),
  dot(16.2, 14.2, 1.5, ACCENT)
])

const GlobeIcon = oxaIcon([
  dot(12, 12, 8, SOFT),
  shape('M12 4.2c2 2.3 3.1 5 3.1 7.8s-1.1 5.5-3.1 7.8c-2-2.3-3.1-5-3.1-7.8s1.1-5.5 3.1-7.8Z', ACCENT),
  box(5, 11, 14, 2, ACCENT, 1)
])

const ServerIcon = oxaIcon([
  box(4, 3, 16, 5, ACCENT, 1.8),
  box(4, 9.5, 16, 5, SOFT, 1.8),
  box(4, 16, 16, 5, SOFT, 1.8),
  dot(7.2, 5.5, 0.9, SOFT),
  dot(7.2, 12, 0.9, ACCENT),
  dot(7.2, 18.5, 0.9, ACCENT)
])

const PluginIcon = oxaIcon([
  shape('M12 3.2 20 7.6 12 12 4 7.6Z', ACCENT),
  shape('M4 9.2V16.4L12 20.8V13.6Z', SOFT),
  shape('M20 9.2V16.4L12 20.8V13.6Z', '#9aabeb')
])

const MCPIcon = oxaIcon([
  dot(6.2, 12, 2.5, ACCENT),
  dot(17.6, 6.8, 2.2, SOFT),
  dot(17.6, 17.2, 2.2, SOFT),
  box(8.2, 11, 7.2, 2, SOFT, 1)
])

const BellIcon = oxaIcon([
  shape('M12 3.4a1.5 1.5 0 0 1 1.5 1.4c2.6.5 4.5 2.8 4.5 5.6v3.2l1.3 2.2a1 1 0 0 1-.8 1.5H5.5a1 1 0 0 1-.8-1.5l1.3-2.2V10.4c0-2.8 1.9-5.1 4.5-5.6A1.5 1.5 0 0 1 12 3.4Z', ACCENT),
  dot(12, 19.4, 1.6, SOFT)
])

const TicketIcon = oxaIcon([
  box(3, 7, 6.2, 10, ACCENT, 2),
  box(8.2, 7, 12.8, 10, SOFT, 2),
  dot(6, 12, 1.1, SOFT)
])

const CogIcon = oxaIcon([
  h('path', {
    d: 'M10.35 4.84 L10.51 2.57 A9.55 9.55 0 0 1 13.49 2.57 L13.65 4.84 A7.35 7.35 0 0 1 15.89 5.77 L17.61 4.27 A9.55 9.55 0 0 1 19.73 6.39 L18.23 8.11 A7.35 7.35 0 0 1 19.16 10.35 L21.43 10.51 A9.55 9.55 0 0 1 21.43 13.49 L19.16 13.65 A7.35 7.35 0 0 1 18.23 15.89 L19.73 17.61 A9.55 9.55 0 0 1 17.61 19.73 L15.89 18.23 A7.35 7.35 0 0 1 13.65 19.16 L13.49 21.43 A9.55 9.55 0 0 1 10.51 21.43 L10.35 19.16 A7.35 7.35 0 0 1 8.11 18.23 L6.39 19.73 A9.55 9.55 0 0 1 4.27 17.61 L5.77 15.89 A7.35 7.35 0 0 1 4.84 13.65 L2.57 13.49 A9.55 9.55 0 0 1 2.57 10.51 L4.84 10.35 A7.35 7.35 0 0 1 5.77 8.11 L4.27 6.39 A9.55 9.55 0 0 1 6.39 4.27 L8.11 5.77 A7.35 7.35 0 0 1 10.35 4.84 Z M9.25 12.00 a2.75 2.75 0 1 1 5.50 0 a2.75 2.75 0 1 1 -5.50 0 Z',
    fill: ACCENT,
    'fill-rule': 'evenodd'
  })
])

const OrderIcon = oxaIcon([
  shape('M7 3.4h6.6L19 8.8V20a1.6 1.6 0 0 1-1.6 1.6H7A1.6 1.6 0 0 1 5.4 20V5A1.6 1.6 0 0 1 7 3.4Z', SOFT),
  shape('M13.4 3.6V8.6H18.6Z', ACCENT),
  box(8.2, 12, 7.2, 1.6, ACCENT, 0.8),
  box(8.2, 15.4, 5.2, 1.6, ACCENT, 0.8)
])

const OrderListIcon = oxaIcon([
  box(4, 4, 16, 16, SOFT, 2.4),
  box(7, 8, 10, 1.7, ACCENT, 0.8),
  box(7, 11.2, 8, 1.7, ACCENT, 0.8),
  box(7, 14.4, 6, 1.7, ACCENT, 0.8)
])

const SignalIcon = oxaIcon([
  h('path', { d: 'M5.8 13.2a8.6 8.6 0 0 1 12.4 0', fill: 'none', stroke: SOFT, 'stroke-width': 2.2, 'stroke-linecap': 'round' }),
  h('path', { d: 'M8.6 15.6a4.8 4.8 0 0 1 6.8 0', fill: 'none', stroke: ACCENT, 'stroke-width': 2.2, 'stroke-linecap': 'round' }),
  dot(12, 18.4, 1.6, ACCENT)
])

const ShieldIcon = oxaIcon([
  shape('M12 3 19.2 6v5.6c0 4.3-2.9 7.3-7.2 9.2C7.7 18.9 4.8 15.9 4.8 11.6V6Z', SOFT),
  shape('M12 6.6 16.2 8.2v3.2c0 2.5-1.7 4.2-4.2 5.3-2.5-1.1-4.2-2.8-4.2-5.3V8.2Z', ACCENT)
])

const PriceTagIcon = oxaIcon([
  shape('M12.2 4.2 20 4.2 20 12 11.2 20.6 3.6 13Z', SOFT),
  dot(16.4, 7.6, 1.4, ACCENT)
])

const ChevronDownIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'm19.5 8.25-7.5 7.5-7.5-7.5'
        })
      ]
    )
}

// Public-settings flags go through the registry in utils/featureFlags.ts,
// which handles the opt-in vs opt-out fallback when settings haven't loaded
// yet. Admin-only flags (not in public settings) stay inline below.
const flagChannelMonitor = makeSidebarFlag(FeatureFlags.channelMonitor)
const flagPayment = makeSidebarFlag(FeatureFlags.payment)
const flagAvailableChannels = makeSidebarFlag(FeatureFlags.availableChannels)
const flagSubscription = makeSidebarFlag(FeatureFlags.subscription)

// 购买入口文案随站点计费模式切换：仅充值 → 「充值」，仅订阅 → 「订阅」，否则「充值/订阅」。
const purchaseNavLabel = computed(() => {
  switch (resolveSiteBillingMode(appStore.cachedPublicSettings)) {
    case 'recharge_only':
      return t('nav.recharge')
    case 'subscription_only':
      return t('nav.subscribe')
    default:
      return t('nav.buySubscription')
  }
})
const flagAffiliate = makeSidebarFlag(FeatureFlags.affiliate)
const flagRiskControl = makeSidebarFlag(FeatureFlags.riskControl)
const flagPluginManagement = makeSidebarFlag(FeatureFlags.pluginManagement)
const flagMCP = makeSidebarFlag(FeatureFlags.mcp)
const flagOpsMonitoring = () => adminSettingsStore.opsMonitoringEnabled
const flagAdminPayment = () => adminSettingsStore.paymentEnabled
const flagBatchImageAccess = () => canUseBatchImage.value

// buildSelfNavItems 构造用户自己的导航项（用户端主菜单和管理员的"我的账户"子菜单共享这组声明）。
// withDashboard=true 时包含仪表盘（用户端），false 时不含（管理员的个人区已经有独立仪表盘入口）。
//
// 条目顺序：密钥 → 用量 → 可用渠道 → 渠道状态 → 订阅/支付 → 兑换/资料。
// 可用渠道紧挨渠道状态之上，让用户"先看自己能用什么、再看对应状态"。
/** 读取菜单项的提示数；getter 抛错时按 0 处理，避免侧栏整体崩掉 */
function resolveBadge(item: NavItem): number {
  if (!item.badge) return 0
  try {
    const value = item.badge()
    return Number.isFinite(value) && value > 0 ? value : 0
  } catch {
    return 0
  }
}

function buildSelfNavItems(withDashboard: boolean, area: WorkspaceArea = workspace.value.area): NavItem[] {
  if (area === 'workbench') return [
 ...(chatFlags.value?.enabled ? [{ path: '/workbench/chat', label: '对话助手', icon: TicketSupportIcon }] : []),
 { path: '/workbench/image', label: t('nav.imageStudio'), icon: ImageStudioIcon, featureFlag: makeSidebarFlag(FeatureFlags.imageStudio) },
 ...(chatFlags.value?.files_enabled ? [{ path: '/workbench/files', label: '我的文件', icon: FolderIcon }] : []),
 ]
  const items: NavItem[] = []
  if (withDashboard) {
    items.push({ path: '/dashboard', label: t('nav.dashboard'), icon: DashboardIcon })
  }
  items.push(
    { path: '/keys', label: t('nav.apiKeys'), icon: KeyIcon },
    { path: '/tickets', label: t('nav.tickets'), icon: TicketSupportIcon, badge: () => ticketStore.userUnreadCount },
    { path: '/batch-image', label: t('nav.batchImage'), icon: BatchImageIcon, hideInSimpleMode: true, featureFlag: flagBatchImageAccess },
    { path: '/usage', label: t('nav.usage'), icon: ChartIcon, hideInSimpleMode: true },
    { path: '/available-channels', label: t('nav.availableChannels'), icon: ChannelIcon, hideInSimpleMode: true, featureFlag: flagAvailableChannels },
    { path: '/monitor', label: t('nav.channelStatus'), icon: SignalIcon, featureFlag: flagChannelMonitor },
    { path: '/subscriptions', label: t('nav.mySubscriptions'), icon: CreditCardIcon, hideInSimpleMode: true, featureFlag: flagSubscription },
    { path: '/purchase', label: purchaseNavLabel.value, icon: RechargeSubscriptionIcon, hideInSimpleMode: true, featureFlag: flagPayment },
    { path: '/orders', label: t('nav.myOrders'), icon: OrderListIcon, hideInSimpleMode: true, featureFlag: flagPayment },
    { path: '/redeem', label: t('nav.redeem'), icon: GiftIcon, hideInSimpleMode: true },
    { path: '/affiliate', label: t('nav.affiliate'), icon: UsersIcon, hideInSimpleMode: true, featureFlag: flagAffiliate },
    { path: '/profile', label: t('nav.profile'), icon: UserIcon },
    { path: '/settings/mcp', label: t('mcp.title'), icon: MCPIcon, featureFlag: flagMCP },
    ...customMenuItemsForUser.value.map((item): NavItem => ({
      path: `/custom/${item.id}`,
      label: item.label,
      icon: null,
      iconSvg: item.icon_svg,
    })),
  )
  return items
}

// finalizeNav 合并三重过滤：featureFlag 过滤 + simple 模式过滤。
function finalizeNav(items: NavItem[]): NavItem[] {
  const visible = applyFeatureFlags(items)
  return authStore.isSimpleMode ? visible.filter(item => !item.hideInSimpleMode) : visible
}

// User navigation items (for regular users)
const userNavItems = computed((): NavItem[] => finalizeNav(buildSelfNavItems(true)))

// Personal navigation items (for admin's "My Account" section, without Dashboard).
// Admins access 可用渠道 from this section just like regular users — there is no
// separate admin entry, since the page is purely a user-facing view.
const personalNavItems = computed((): NavItem[] => finalizeNav(buildSelfNavItems(false)))

// Custom menu items filtered by visibility
const customMenuItemsForUser = computed(() => {
  const items = appStore.cachedPublicSettings?.custom_menu_items ?? []
  return items
    .filter((item) => item.visibility === 'user')
    .sort((a, b) => a.sort_order - b.sort_order)
})

const customMenuItemsForAdmin = computed(() => {
  return adminSettingsStore.customMenuItems
    .filter((item) => item.visibility === 'admin')
    .sort((a, b) => a.sort_order - b.sort_order)
})

// Admin navigation items
const adminNavItems = computed((): NavItem[] => buildAdminNavItems(workspace.value.area))

function buildAdminNavItems(area: WorkspaceArea): NavItem[] {
  if (area === 'workbench') return [
    { path: '/admin/workbench', label: t('nav.workbenchOverview'), icon: ChartIcon },
    { path: '/admin/workbench/chat', label: '对话记录', icon: TicketSupportIcon },
    { path: '/admin/workbench/tasks', label: t('nav.workbenchTasks'), icon: OrderListIcon },
    { path: '/admin/workbench/gallery', label: t('nav.workbenchGallery'), icon: BatchImageIcon },
    { path: '/admin/workbench/files', label: '用户文件', icon: FolderIcon },
    { path: '/admin/workbench/office-nodes', label: t('nav.workbenchOfficeNodes'), icon: ServerIcon },
    { path: '/admin/workbench/settings', label: t('nav.workbenchSettings'), icon: CogIcon },
  ]
  const baseItems: NavItem[] = [
    { path: '/admin/dashboard', label: t('nav.dashboard'), icon: DashboardIcon },
    { path: '/admin/ops', label: t('nav.ops'), icon: ChartIcon, featureFlag: flagOpsMonitoring },
    { path: '/admin/users', label: t('nav.users'), icon: UsersIcon, hideInSimpleMode: true },
    { path: '/admin/groups', label: t('nav.groups'), icon: FolderIcon },
    {
      path: '/admin/channels',
      label: t('nav.channelManagement'),
      icon: ChannelIcon,
      hideInSimpleMode: true,
      expandOnly: true,
      children: [
        { path: '/admin/channels/pricing', label: t('nav.channelPricing'), icon: PriceTagIcon },
        { path: '/admin/channels/monitor', label: t('nav.channelMonitor'), icon: SignalIcon, featureFlag: flagChannelMonitor },
      ],
    },
    // 「仅充值」站点连管理端的「订阅管理」入口也一并收起（路由本身不拦截）。
    { path: '/admin/subscriptions', label: t('nav.subscriptions'), icon: CreditCardIcon, hideInSimpleMode: true, featureFlag: flagSubscription },
    { path: '/admin/accounts', label: t('nav.accounts'), icon: GlobeIcon },
    { path: '/admin/plugins', label: t('nav.plugins'), icon: PluginIcon, featureFlag: flagPluginManagement },
    { path: '/admin/announcements', label: t('nav.announcements'), icon: BellIcon },
    { path: '/admin/proxies', label: t('nav.proxies'), icon: ServerIcon },
    {
      path: '/admin/security-audit',
      label: t('nav.securityAudit'),
      icon: ShieldIcon,
      expandOnly: true,
      featureFlag: flagRiskControl,
      children: [
        { path: '/admin/risk-control', label: t('nav.contentModeration'), icon: ShieldIcon },
        { path: '/admin/prompt-audit', label: t('nav.promptAudit'), icon: ShieldIcon },
      ],
    },
    { path: '/admin/redeem', label: t('nav.redeemCodes'), icon: TicketIcon, hideInSimpleMode: true },
    { path: '/admin/promo-codes', label: t('nav.promoCodes'), icon: GiftIcon, hideInSimpleMode: true },
    {
      path: '/admin/affiliates',
      label: t('nav.affiliateManagement'),
      icon: UsersIcon,
      hideInSimpleMode: true,
      expandOnly: true,
      featureFlag: flagAffiliate,
      children: [
        { path: '/admin/affiliates/invites', label: t('nav.affiliateInviteRecords'), icon: UsersIcon },
        { path: '/admin/affiliates/rebates', label: t('nav.affiliateRebateRecords'), icon: OrderIcon },
        { path: '/admin/affiliates/transfers', label: t('nav.affiliateTransferRecords'), icon: CreditCardIcon },
      ],
    },
    {
      path: '/admin/orders',
      label: t('nav.orderManagement'),
      icon: OrderIcon,
      hideInSimpleMode: true,
      expandOnly: true,
      featureFlag: flagAdminPayment,
      children: [
        { path: '/admin/orders/dashboard', label: t('nav.paymentDashboard'), icon: ChartIcon },
        { path: '/admin/orders', label: t('nav.orderManagement'), icon: OrderIcon },
        { path: '/admin/orders/plans', label: t('nav.paymentPlans'), icon: CreditCardIcon },
      ],
    },
    { path: '/admin/usage', label: t('nav.usage'), icon: ChartIcon },
    { path: '/admin/tickets', label: t('nav.ticketManagement'), icon: TicketSupportIcon, badge: () => ticketStore.adminUnreadCount },
    { path: '/admin/audit-logs', label: t('nav.auditLogs'), icon: ShieldIcon, hideInSimpleMode: true }
  ]

  const visible = applyFeatureFlags(baseItems)

  // 简单模式下，在系统设置前插入 API密钥
  if (authStore.isSimpleMode) {
    const filtered = visible.filter(item => !item.hideInSimpleMode)
    filtered.push({ path: '/keys', label: t('nav.apiKeys'), icon: KeyIcon })
    if (flagMCP()) filtered.push({ path: '/settings/mcp', label: t('mcp.title'), icon: MCPIcon })
    filtered.push({ path: '/admin/settings', label: t('nav.settings'), icon: CogIcon })
    for (const cm of customMenuItemsForAdmin.value) {
      filtered.push({ path: `/custom/${cm.id}`, label: cm.label, icon: null, iconSvg: cm.icon_svg })
    }
    return filtered
  }

  visible.push({ path: '/admin/settings', label: t('nav.settings'), icon: CogIcon })
  for (const cm of customMenuItemsForAdmin.value) {
    visible.push({ path: `/custom/${cm.id}`, label: cm.label, icon: null, iconSvg: cm.icon_svg })
  }
  return visible
}

function areaDestination(area: WorkspaceArea) {
  const flatten = (items: NavItem[]): string[] => items.flatMap(item => [item.path, ...flatten(item.children ?? [])])
  const context = isAdmin.value ? workspace.value.context : 'personal'
  const visiblePaths = context === 'admin'
    ? flatten(buildAdminNavItems(area))
    : flatten(finalizeNav(buildSelfNavItems(!isAdmin.value, area)))
  // The download page is reached from the header and remains a valid return
  // destination even though it is no longer a sidebar item.
  visiblePaths.push(desktopDownloadPath(area, context))
  return workspaceNavigation.destination(router, area, context, {
    isAdmin: isAdmin.value,
    backendModeEnabled: appStore.backendModeEnabled,
    isSimpleMode: authStore.isSimpleMode,
    visiblePaths,
    adminCustomIds: adminCustomIds.value,
  })
}

function toggleSidebar() {
  appStore.toggleSidebar()
}

function formatSidebarMoney(value: number) {
  return formatCurrentBillingAmount(Number.isFinite(value) ? value : 0, 2)
}

function goToPurchase() {
  const mode = appStore.rechargeLinkMode
  const custom = (appStore.rechargeCustomUrl || '').trim()
  if (mode === 'custom' && custom) {
    if (/^https?:\/\//i.test(custom)) {
      window.open(custom, '_blank', 'noopener,noreferrer')
    } else {
      router.push(custom.startsWith('/') ? custom : `/${custom}`)
    }
  } else {
    router.push('/purchase')
  }
  if (mobileOpen.value) closeMobile()
}

function closeMobile() {
  appStore.setMobileOpen(false)
}

function handleMenuItemClick(itemPath: string) {
  if (mobileOpen.value) {
    setTimeout(() => {
      appStore.setMobileOpen(false)
    }, 150)
  }

  // Map paths to tour selectors
  const pathToSelector: Record<string, string> = {
    '/admin/groups': '#sidebar-group-manage',
    '/admin/accounts': '#sidebar-channel-manage',
    '/keys': '[data-tour="sidebar-my-keys"]'
  }

  const selector = pathToSelector[itemPath]
  if (selector && onboardingStore.isCurrentStep(selector)) {
    onboardingStore.nextStep(500)
  }
}

function isActive(path: string): boolean {
  if (path === '/admin/workbench') return route.path === path
  return route.path === path || route.path.startsWith(path + '/')
}

function isGroupActive(item: NavItem): boolean {
  if (!item.children) return false
  return item.children.some(child => route.path === child.path)
}

function isGroupExpanded(item: NavItem): boolean {
  const override = groupExpandOverrides.value.get(item.path)
  if (override !== undefined) return override
  return isGroupActive(item)
}

function toggleGroup(item: NavItem) {
  groupExpandOverrides.value.set(item.path, !isGroupExpanded(item))
}

/**
 * Click handler for collapsible parent items.
 * - When sidebar is collapsed: do nothing (children are not visible).
 * - When `expandOnly` is true: only toggle expand state.
 * - Otherwise (default, e.g. /admin/orders): navigate to the parent path
 *   (router-link semantics) and ensure the group is expanded.
 */
function handleGroupClick(item: NavItem) {
  if (sidebarCollapsed.value) return
  if (item.expandOnly) {
    toggleGroup(item)
    return
  }
  // Push to path and ensure expanded
  if (route.path !== item.path) {
    router.push(item.path)
  }
  groupExpandOverrides.value.set(item.path, true)
}

// Initialize theme
const savedTheme = localStorage.getItem('theme')
if (
  savedTheme === 'dark' ||
  (!savedTheme && window.matchMedia('(prefers-color-scheme: dark)').matches)
) {
  document.documentElement.classList.add('dark')
}

// Fetch admin settings (for feature-gated nav items like Ops).
watch(
  isAdmin,
  (v) => {
    if (v) {
      adminSettingsStore.fetch()
    }
  },
  { immediate: true }
)

onMounted(() => {
  desktopQuery.addEventListener('change', onDesktopViewportChange)
  void refreshBatchImageAccess()
  if (isAdmin.value) {
    adminSettingsStore.fetch()
  }
  // Restore sidebar scroll position after route change re-mounts the component
  const savedScroll = workspaceNavigation.scrollPositions[currentScrollKey.value] ?? 0
  if (savedScroll > 0 && sidebarNavRef.value) {
    void nextTick(() => {
      if (sidebarNavRef.value) {
        sidebarNavRef.value.scrollTop = savedScroll
      }
    })
  }
})

onBeforeUnmount(() => {
  desktopQuery.removeEventListener('change', onDesktopViewportChange)
  saveSidebarScroll()
})

function onDesktopViewportChange(event: MediaQueryListEvent) {
  desktopViewport.value = event.matches
}
</script>

<style scoped>
.sidebar-logo {
  flex: 0 0 2.25rem;
  min-width: 2.25rem;
}

.sidebar-header-collapsed {
  gap: 0;
  padding-left: 1.125rem;
  padding-right: 1.125rem;
}

.sidebar-brand {
  min-width: 0;
  flex: 1 1 auto;
  white-space: nowrap;
  transition:
    max-width 0.22s ease,
    opacity 0.14s ease,
    transform 0.14s ease;
  max-width: 12rem;
}

.sidebar-brand-collapsed {
  max-width: 0;
  overflow: hidden;
  opacity: 0;
  transform: translateX(-4px);
  pointer-events: none;
}

.sidebar-brand-title {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sidebar-link-collapsed {
  gap: 0;
  margin-right: 0;
  margin-left: 0;
  justify-content: center;
  padding-left: 0;
  padding-right: 0;
}

.sidebar-section-title {
  position: relative;
  display: flex;
  align-items: center;
  min-height: 1.25rem;
  overflow: hidden;
  white-space: nowrap;
}

.sidebar-section-title-text {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  transition:
    opacity 0.16s ease,
    transform 0.16s ease;
}

.sidebar-section-title::after {
  content: '';
  position: absolute;
  left: 0.75rem;
  right: 0.75rem;
  top: 50%;
  height: 1px;
  background: rgb(229 231 235);
  opacity: 0;
  transform: translateY(-50%);
  transition: opacity 0.18s ease;
}

.dark .sidebar-section-title::after {
  background: rgb(55 65 81);
}

.sidebar-section-title-text-collapsed {
  opacity: 0;
  transform: translateX(-4px);
}

.sidebar-section-title-collapsed::after {
  opacity: 1;
  transition-delay: 0.08s;
}

.sidebar-label {
  display: block;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  transition:
    max-width 0.2s ease,
    opacity 0.12s ease,
    transform 0.12s ease;
  max-width: 12rem;
}

.sidebar-label-flex {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
}

.sidebar-label-collapsed {
  max-width: 0;
  opacity: 0;
  transform: translateX(-4px);
  pointer-events: none;
}

/* Custom SVG icon in sidebar: constrain size without overriding uploaded SVG colors */
.sidebar-svg-icon {
  color: currentColor;
}

.sidebar-svg-icon :deep(svg) {
  display: block;
  width: 1.25rem;
  height: 1.25rem;
}
</style>
