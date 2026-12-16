<template>
  <aside
    :id="appSidebarId"
    ref="sidebarRef"
    class="sidebar"
    :inert="!desktopViewport && !mobileOpen"
    :role="!desktopViewport && mobileOpen ? 'dialog' : undefined"
    :aria-modal="!desktopViewport && mobileOpen ? true : undefined"
    :aria-label="t('common.toggleMenu')"
    :class="[
      sidebarCollapsed ? 'w-[106px] lg:w-[106px]' : 'w-[280px]',
      { '-translate-x-full lg:translate-x-0': !mobileOpen }
    ]"
    @wheel="handleSidebarWheel"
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
        @pointerenter="prefetchRoutePath(homePath)"
        @pointerdown="prefetchRoutePath(homePath)"
        @focus="prefetchRoutePath(homePath)"
        @click="handleMenuItemClick(homePath)"
      >
        <img v-if="settingsLoaded" :src="siteLogo || '/logo.svg'" alt="Logo" class="h-full w-full object-contain" />
      </router-link>
      <div class="sidebar-brand" :class="{ 'sidebar-brand-collapsed': sidebarCollapsed }" :inert="sidebarCollapsed">
        <router-link
          :to="homePath"
          class="sidebar-brand-title text-[0.94rem] font-medium text-[#121537] dark:text-white"
          @pointerenter="prefetchRoutePath(homePath)"
          @pointerdown="prefetchRoutePath(homePath)"
          @focus="prefetchRoutePath(homePath)"
          @click="handleMenuItemClick(homePath)"
        >
          {{ siteName }}
        </router-link>
        <!-- Version Badge -->
        <VersionBadge :version="siteVersion" />
      </div>
      <button ref="mobileCloseRef" type="button" class="btn-ghost btn-icon ml-auto lg:hidden" :aria-label="t('common.close')" @click="closeMobile()">
        <Icon name="x" size="sm" />
      </button>
    </div>

    <UserAreaSwitcher
      v-if="showWorkspaceSwitcher"
      :area="workspace.area"
      :collapsed="sidebarCollapsed"
      :console-to="consoleDestination"
      :workbench-to="workbenchDestination"
      @navigate="handleMenuItemClick"
    />
    <div
      class="sidebar-nav-wrap"
      :class="{
        'can-scroll-up': navCanScrollUp,
        'can-scroll-down': navCanScrollDown
      }"
    >
    <nav ref="sidebarNavRef" class="sidebar-nav scrollbar-hide" :class="{ 'sidebar-nav-workbench': workspace.area === 'workbench' }" @scroll="updateNavScrollFade">
      <!-- Workbench Area: 融合后的单层 AI 工作台侧栏 -->
      <template v-if="workspace.area === 'workbench'">
        <!-- 管理员：收拢在顶部的默认折叠「工作台管理」分组 -->
        <div v-if="isAdmin && adminNavItems.length" class="sidebar-section wb-admin-section">
          <template v-for="item in adminNavItems" :key="item.path">
            <template v-if="item.children?.length">
              <button
                type="button"
                class="sidebar-link"
                :class="{
                  'sidebar-link-active': isGroupActive(item) && !isGroupExpanded(item),
                  'sidebar-link-collapsed': sidebarCollapsed
                }"
                :aria-label="sidebarCollapsed ? item.label : undefined"
                :title="sidebarCollapsed ? item.label : undefined"
                :aria-expanded="sidebarCollapsed ? undefined : isGroupExpanded(item)"
                @pointerenter="prefetchGroupChildren(item)"
                @focus="prefetchGroupChildren(item)"
                @click="handleGroupClick(item)"
              >
                <component :is="item.icon" class="h-[18px] w-[18px] flex-shrink-0" />
                <span v-if="!sidebarCollapsed" class="sidebar-label sidebar-label-flex">
                  <span class="min-w-0 truncate">{{ item.label }}</span>
                  <ChevronDownIcon
                    class="h-4 w-4 flex-shrink-0 transition-transform duration-200"
                    :class="isGroupExpanded(item) ? 'rotate-180' : ''"
                  />
                </span>
              </button>
              <div v-if="!sidebarCollapsed && isGroupExpanded(item)" class="mb-1 ml-[18px] space-y-1 border-l border-[var(--oxa-border)] pl-2.5">
                <router-link
                  v-for="child in item.children"
                  :key="child.path"
                  :to="child.path"
                  class="sidebar-link min-h-[34px] rounded-[9px] px-2.5 py-1 text-[13px]"
                  :class="{
                    'sidebar-link-active': isActive(child.path),
                    'sidebar-link-pending': isPending(child.path)
                  }"
                  @pointerenter="prefetchRoutePath(child.path)"
                  @pointerdown="prefetchRoutePath(child.path)"
                  @focus="prefetchRoutePath(child.path)"
                  @click="handleMenuItemClick(child.path)"
                >
                  <component :is="child.icon" class="h-4 w-4 flex-shrink-0" />
                  <span>{{ child.label }}</span>
                </router-link>
              </div>
            </template>
          </template>
        </div>

        <!-- 个人创作区：新建对话 / 我的文件 / 扩展 / 项目与对话记录 -->
        <WorkbenchSidebarSection
          v-if="canUsePersonalWorkbench"
          :collapsed="sidebarCollapsed"
          :chat-enabled="Boolean(canOpenWorkbenchChat)"
          :files-enabled="Boolean(workbenchStatus?.files_enabled)"
          @navigate="handleMenuItemClick($event || '')"
          @expand-sidebar="toggleSidebar"
        />
      </template>

      <!-- Console Area · Admin View: Admin menu first, then personal menu -->
      <template v-else-if="isAdmin">
        <!-- Admin Section -->
        <div class="sidebar-section">
          <div class="sidebar-section-title" :class="{ 'sidebar-section-title-collapsed': sidebarCollapsed }" :aria-hidden="sidebarCollapsed">
            <span class="sidebar-section-title-text" :class="{ 'sidebar-section-title-text-collapsed': sidebarCollapsed }">
              {{ t('nav.platformManagement') }}
            </span>
          </div>
          <template v-for="item in adminNavItems" :key="item.path">
            <!-- Collapsible group (has children) -->
            <template v-if="item.children?.length">
              <button
                type="button"
                class="sidebar-link"
                :class="{
                  'sidebar-link-active': isGroupActive(item) && !isGroupExpanded(item),
                  'sidebar-link-collapsed': sidebarCollapsed
                }"
                :aria-label="sidebarCollapsed ? item.label : undefined"
                :title="sidebarCollapsed ? item.label : undefined"
                :aria-expanded="sidebarCollapsed ? undefined : isGroupExpanded(item)"
                @pointerenter="prefetchGroupChildren(item)"
                @focus="prefetchGroupChildren(item)"
                @click="handleGroupClick(item)"
              >
                <component :is="item.icon" class="h-[18px] w-[18px] flex-shrink-0" />
                <span v-if="!sidebarCollapsed" class="sidebar-label sidebar-label-flex">
                  <span class="min-w-0 truncate">{{ item.label }}</span>
                  <span
                    v-if="item.badge && item.badge() > 0 && !isGroupExpanded(item)"
                    class="ml-auto mr-1 flex h-4 min-w-4 items-center justify-center rounded-full bg-red-500 px-1 text-[10px] font-semibold leading-none text-white"
                    :aria-label="t('tickets.unreadCount', { count: item.badge() })"
                  >{{ formatBadge(item.badge()) }}</span>
                  <ChevronDownIcon
                    class="h-4 w-4 flex-shrink-0 transition-transform duration-200"
                    :class="isGroupExpanded(item) ? 'rotate-180' : ''"
                  />
                </span>
                <span
                  v-else-if="item.badge && item.badge() > 0"
                  :class="badgeClass"
                  :aria-label="t('tickets.unreadCount', { count: item.badge() })"
                >{{ formatBadge(item.badge()) }}</span>
              </button>
              <!-- Children -->
              <div v-if="!sidebarCollapsed && isGroupExpanded(item)" class="mb-1 ml-[18px] space-y-1 border-l border-[var(--oxa-border)] pl-2.5">
                <router-link
                  v-for="child in item.children"
                  :key="child.path"
                  :to="child.path"
                  :id="child.path === '/admin/redeem' ? 'sidebar-wallet' : undefined"
                  class="sidebar-link min-h-[34px] rounded-[9px] px-2.5 py-1 text-[13px]"
                  :class="{
                    'sidebar-link-active': activeNavPath === child.path,
                    'sidebar-link-pending': isPending(child.path)
                  }"
                  @pointerenter="prefetchRoutePath(child.path)"
                  @pointerdown="prefetchRoutePath(child.path)"
                  @focus="prefetchRoutePath(child.path)"
                  @click="handleMenuItemClick(child.path)"
                >
                  <component :is="child.icon" class="h-4 w-4 flex-shrink-0" />
                  <span class="min-w-0 truncate">{{ child.label }}</span>
                  <span
                    v-if="child.badge && child.badge() > 0"
                    class="ml-auto flex h-4 min-w-4 items-center justify-center rounded-full bg-red-500 px-1 text-[10px] font-semibold leading-none text-white"
                    :aria-label="t('tickets.unreadCount', { count: child.badge() })"
                  >{{ formatBadge(child.badge()) }}</span>
                </router-link>
              </div>
            </template>
            <!-- Normal item (no children) -->
            <router-link
              v-else
              :to="item.path"
              class="sidebar-link"
              :class="{
                'sidebar-link-active': isActive(item.path),
                'sidebar-link-pending': isPending(item.path),
                'sidebar-link-collapsed': sidebarCollapsed
              }"
              :aria-label="sidebarCollapsed ? item.label : undefined"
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
              @pointerenter="prefetchRoutePath(item.path)"
              @pointerdown="prefetchRoutePath(item.path)"
              @focus="prefetchRoutePath(item.path)"
              @click="handleMenuItemClick(item.path)"
            >
              <span v-if="item.iconSvg" class="h-[18px] w-[18px] flex-shrink-0 sidebar-svg-icon" v-html="sanitizeSvg(item.iconSvg)"></span>
              <component v-else :is="item.icon" class="h-[18px] w-[18px] flex-shrink-0" />
              <span class="sidebar-label" :class="{ 'sidebar-label-collapsed': sidebarCollapsed }" :aria-hidden="sidebarCollapsed ? 'true' : 'false'">{{ item.label }}</span>
              <span v-if="item.badge && item.badge() > 0" :class="badgeClass" :aria-label="t('tickets.unreadCount', { count: item.badge() })">{{ formatBadge(item.badge()) }}</span>
            </router-link>
          </template>
        </div>

        <!-- 管理员与个人账户之间保持清晰视觉边界 -->
        <div v-if="personalNavItems.length && !authStore.isSimpleMode" class="sidebar-section-divider" aria-hidden="true" />

        <!-- Personal links for the console workspace -->
        <div v-if="personalNavItems.length && !authStore.isSimpleMode" class="sidebar-section">
          <div class="sidebar-section-title" :class="{ 'sidebar-section-title-collapsed': sidebarCollapsed }" :aria-hidden="sidebarCollapsed ? 'true' : 'false'">
            <span class="sidebar-section-title-text" :class="{ 'sidebar-section-title-text-collapsed': sidebarCollapsed }">
              {{ t('nav.myAccount') }}
            </span>
          </div>

          <router-link
            v-for="item in personalNavItems"
            :key="item.path"
            :to="item.path"
            class="sidebar-link"
            :class="{
              'sidebar-link-active': isActive(item.path),
              'sidebar-link-pending': isPending(item.path),
              'sidebar-link-collapsed': sidebarCollapsed
            }"
            :aria-label="sidebarCollapsed ? item.label : undefined"
            :title="sidebarCollapsed ? item.label : undefined"
            :data-tour="item.path === '/keys' ? 'sidebar-my-keys' : undefined"
            @pointerenter="prefetchRoutePath(item.path)"
            @pointerdown="prefetchRoutePath(item.path)"
            @focus="prefetchRoutePath(item.path)"
            @click="handleMenuItemClick(item.path)"
          >
            <span v-if="item.iconSvg" class="h-[18px] w-[18px] flex-shrink-0 sidebar-svg-icon" v-html="sanitizeSvg(item.iconSvg)"></span>
            <component v-else :is="item.icon" class="h-[18px] w-[18px] flex-shrink-0" />
            <span class="sidebar-label" :class="{ 'sidebar-label-collapsed': sidebarCollapsed }" :aria-hidden="sidebarCollapsed ? 'true' : 'false'">{{ item.label }}</span>
            <span v-if="item.badge && item.badge() > 0" :class="badgeClass" :aria-label="t('tickets.unreadCount', { count: item.badge() })">{{ formatBadge(item.badge()) }}</span>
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
            :class="{
              'sidebar-link-active': isActive(item.path),
              'sidebar-link-pending': isPending(item.path),
              'sidebar-link-collapsed': sidebarCollapsed
            }"
            :aria-label="sidebarCollapsed ? item.label : undefined"
            :title="sidebarCollapsed ? item.label : undefined"
            :data-tour="item.path === '/keys' ? 'sidebar-my-keys' : undefined"
            @pointerenter="prefetchRoutePath(item.path)"
            @pointerdown="prefetchRoutePath(item.path)"
            @focus="prefetchRoutePath(item.path)"
            @click="handleMenuItemClick(item.path)"
          >
            <span v-if="item.iconSvg" class="h-[18px] w-[18px] flex-shrink-0 sidebar-svg-icon" v-html="sanitizeSvg(item.iconSvg)"></span>
            <component v-else :is="item.icon" class="h-[18px] w-[18px] flex-shrink-0" />
            <span class="sidebar-label" :class="{ 'sidebar-label-collapsed': sidebarCollapsed }" :aria-hidden="sidebarCollapsed ? 'true' : 'false'">{{ item.label }}</span>
            <span v-if="item.badge && item.badge() > 0" :class="badgeClass" :aria-label="t('tickets.unreadCount', { count: item.badge() })">{{ formatBadge(item.badge()) }}</span>
          </router-link>
        </div>
      </template>
    </nav>
    </div>

    <div class="sidebar-foot">
      <div v-if="authStore.user && !sidebarCollapsed" class="sidebar-balance">
        <small>{{ t('common.balance') }}</small>
        <div class="sidebar-balance-row">
          <span>{{ formatSidebarMoney(Number(authStore.user.balance || 0)) }}</span>
          <button v-if="rechargeTarget" type="button" class="sidebar-recharge" @click="goToPurchase">{{ t('nav.recharge') }}</button>
        </div>
        <small v-if="Number(authStore.user.frozen_balance || 0) > 0">{{ t('common.frozenBalance') }} {{ formatSidebarMoney(Number(authStore.user.frozen_balance || 0)) }}</small>
      </div>
      <AccountMenu placement="sidebar" :collapsed="sidebarCollapsed" :workbench-context="workspace.area === 'workbench'" :unread-tickets="workspace.area === 'workbench' ? ticketStore.userUnreadCount : 0">
        <template #links="{ close }">
          <a v-if="docUrl" :href="docUrl" target="_blank" rel="noopener noreferrer" class="dropdown-item" :class="{ 'md:hidden': workspace.area !== 'workbench' }" @click="close">
            <Icon name="book" size="sm" />{{ t('nav.docs') }}
          </a>
          <template v-if="workspace.area === 'workbench'">
            <RouterLink v-if="flagModelPlaza()" :to="{ path: '/model-plaza', query: { embedded: '1' } }" class="dropdown-item" @click="close">
              <Icon name="grid" size="sm" />{{ t('nav.modelPlaza') }}
            </RouterLink>
            <RouterLink v-if="flagSubscription() && !authStore.isSimpleMode" to="/subscriptions" class="dropdown-item" @click="close">
              <Icon name="creditCard" size="sm" />{{ t('nav.mySubscriptions') }}
            </RouterLink>
            <RouterLink to="/tickets" class="dropdown-item" @click="close">
              <Icon name="chatBubble" size="sm" />{{ t('nav.tickets') }}
              <span v-if="ticketStore.userUnreadCount > 0" :class="badgeClass[0]" :aria-label="t('tickets.unreadCount', { count: ticketStore.userUnreadCount })">{{ formatBadge(ticketStore.userUnreadCount) }}</span>
            </RouterLink>
          </template>
        </template>
      </AccountMenu>
    </div>
  </aside>

  <!-- Mobile Overlay -->
  <transition name="fade">
    <div
      v-if="mobileOpen"
      class="fixed inset-0 z-[39] bg-black/50 lg:hidden"
      aria-hidden="true"
      @click="closeMobile()"
    ></div>
  </transition>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, h, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAdminSettingsStore } from '@/stores/adminSettings'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { useOnboardingStore } from '@/stores/onboarding'
import { useTicketStore } from '@/stores/tickets'
import { useWorkbenchStore } from '@/stores/workbench'
import { useWorkspaceNavigationStore } from '@/stores/workspaceNavigation'
import { workspaceDefault, workspaceKey, workspaceLocation, type WorkspaceArea } from '@/router/workspace'
import UserAreaSwitcher from './UserAreaSwitcher.vue'
import AccountMenu from './AccountMenu.vue'
import VersionBadge from '@/components/common/VersionBadge.vue'
import Icon from '@/components/icons/Icon.vue'

// 仅在切换到个人工作台时按需加载工作台侧栏区块，避免在普通控制台首屏拖入工作台对话依赖
const WorkbenchSidebarSection = Object.assign(
  defineAsyncComponent(() => import('./WorkbenchSidebarSection.vue')),
  { name: 'WorkbenchSidebarSection' }
)
import { formatUSD } from '@/utils/format'
import { resolveRechargeTarget } from '@/utils/rechargeTarget'
import { sanitizeSvg } from '@/utils/sanitize'
import { sanitizeUrl } from '@/utils/url'
import { FeatureFlags, isFeatureFlagEnabled, makeSidebarFlag } from '@/utils/featureFlags'
import { resolveSiteBillingMode } from '@/utils/siteBillingMode'
import { isUSDTRechargeVisible } from '@/utils/usdtRecharge'
import { useBatchImageAccess } from '@/composables/useBatchImageAccess'
import { useNavigationLoadingState } from '@/composables/useNavigationLoading'
import { cancelWarmRoutePaths, prefetchRoutePath, warmRoutePaths } from '@/composables/useRoutePrefetch'
import { appSidebarId } from './shell'

interface NavItem {
  path: string
  label: string
  icon: unknown
  iconSvg?: string
  badge?: () => number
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

// applyFeatureFlags 递归过滤掉 featureFlag() === false 的节点（含子节点），空分组自动隐藏。
// 使用 `!== false` 宽容语义：undefined（设置未加载）或 true 都视为显示。
function applyFeatureFlags(items: NavItem[]): NavItem[] {
  const out: NavItem[] = []
  for (const item of items) {
    if (item.featureFlag && item.featureFlag() === false) continue
    if (item.children) {
      const nextChildren = applyFeatureFlags(item.children)
      if (item.expandOnly && nextChildren.length === 0) continue
      out.push({ ...item, children: nextChildren })
    } else {
      out.push(item)
    }
  }
  return out
}

// filterSimpleMode 递归剔除简易模式下隐藏的菜单及空折叠分组。
function filterSimpleMode(items: NavItem[]): NavItem[] {
  const out: NavItem[] = []
  for (const item of items) {
    if (item.hideInSimpleMode) continue
    if (item.children) {
      const nextChildren = filterSimpleMode(item.children)
      if (item.expandOnly && nextChildren.length === 0) continue
      out.push({ ...item, children: nextChildren })
    } else {
      out.push(item)
    }
  }
  return out
}

const { t, locale } = useI18n()
const emit = defineEmits<{ personalWorkbenchAccess: [available: boolean] }>()

const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const authStore = useAuthStore()
const ticketStore = useTicketStore()
const workspaceNavigation = useWorkspaceNavigationStore()
const onboardingStore = useOnboardingStore()
const adminSettingsStore = useAdminSettingsStore()
const workbenchStore = useWorkbenchStore()
const { canUseBatchImage, refreshBatchImageAccess } = useBatchImageAccess()
const navigationLoading = useNavigationLoadingState()
const activeNavPath = computed(() => navigationLoading.pendingPath.value || route.path)

const desktopQuery = window.matchMedia('(min-width: 1024px)')
const desktopViewport = ref(desktopQuery.matches)
const sidebarCollapsed = computed(() => desktopViewport.value && appStore.sidebarCollapsed)
const mobileOpen = computed(() => appStore.mobileOpen)
const isAdmin = computed(() => authStore.isAdmin)
const sidebarRef = ref<HTMLElement | null>(null)
const mobileCloseRef = ref<HTMLButtonElement | null>(null)
const sidebarNavRef = ref<HTMLElement | null>(null)
const navCanScrollUp = ref(false)
const navCanScrollDown = ref(false)

function updateNavScrollFade() {
  const nav = sidebarNavRef.value
  if (!nav) {
    navCanScrollUp.value = false
    navCanScrollDown.value = false
    return
  }
  const maxScroll = nav.scrollHeight - nav.clientHeight
  navCanScrollUp.value = nav.scrollTop > 4
  navCanScrollDown.value = maxScroll > 4 && maxScroll - nav.scrollTop > 4
}
const workbenchStatus = computed(() => workbenchStore.status)
const badgeClass = computed(() => [
  'ml-auto flex h-4 min-w-4 items-center justify-center rounded-full bg-red-500 px-1 text-[10px] font-semibold leading-none text-white',
  sidebarCollapsed.value && 'sidebar-badge-collapsed absolute right-1.5 top-1.5 ml-0',
])

function formatBadge(count: number): string {
  return count > 99 ? '99+' : String(count)
}

import {
  BatchImageIcon,
  BellIcon,
  ChannelIcon,
  ChartIcon,
  CogIcon,
  CreditCardIcon,
  DashboardIcon,
  FolderIcon,
  GiftIcon,
  GlobeIcon,
  KeyIcon,
  OrderIcon,
  OrderListIcon,
  PluginIcon,
  PriceTagIcon,
  RechargeSubscriptionIcon,
  ServerIcon,
  ShieldIcon,
  SignalIcon,
  TicketIcon,
  TicketSupportIcon,
  UserIcon,
  UsersIcon,
} from '@/components/icons/OxaDuotoneIcons'

const adminCustomIds = computed(() => isAdmin.value
  ? adminSettingsStore.customMenuItems.filter(item => item.visibility === 'admin').map(item => String(item.id))
  : [])
const workspace = computed(() => workspaceLocation(route, adminCustomIds.value))
// 管理员在同一区域（控制台或工作台）内上下共用同一个侧栏滚动容器，
// 按「角色 + 区域」记录滚动位置，避免点击底部个人菜单时把最底端 scrollTop 误存进 admin:console，导致切回仪表盘时自动滚到底部
const scrollKey = computed(() => workspaceKey(workspace.value.area, isAdmin.value ? 'admin' : 'personal'))
let sidebarOwner = { userId: authStore.user?.id ?? null, key: scrollKey.value }
let restoringSidebar = false

function saveSidebarScroll() {
  if (!sidebarNavRef.value || restoringSidebar || sidebarOwner.userId !== (authStore.user?.id ?? null)) return
  workspaceNavigation.saveScroll(sidebarOwner.key, sidebarNavRef.value.scrollTop)
}

async function restoreSidebarScroll(key: string) {
  restoringSidebar = true
  await nextTick()
  if (sidebarOwner.key === key && sidebarNavRef.value) {
    sidebarNavRef.value.scrollTop = workspaceNavigation.scrollPositions[key] ?? 0
  }
  restoringSidebar = false
  updateNavScrollFade()
}

// 隔离侧栏滚轮事件：当侧栏内无可纵向滚动区域或已滚到边界时阻止滚动穿透到右侧主页面
function handleSidebarWheel(event: WheelEvent) {
  if (event.ctrlKey || event.deltaY === 0 || Math.abs(event.deltaX) > Math.abs(event.deltaY)) return
  const root = sidebarRef.value
  if (!root) return

  let el = event.target instanceof HTMLElement ? event.target : null
  while (el && el !== root) {
    const style = window.getComputedStyle(el)
    const scrollableY = (style.overflowY === 'auto' || style.overflowY === 'scroll')
      && el.scrollHeight > el.clientHeight + 1
    if (scrollableY) {
      const atTop = el.scrollTop <= 0
      const atBottom = el.scrollTop + el.clientHeight >= el.scrollHeight - 1
      if ((event.deltaY < 0 && !atTop) || (event.deltaY > 0 && !atBottom)) {
        return
      }
      event.preventDefault()
      return
    }
    el = el.parentElement
  }

  // 侧栏当前区域无任何可滚动空间（例如工作台顶部菜单或历史记录未溢出），直接阻断穿透
  event.preventDefault()
}
const canManageWorkbench = computed(() => isAdmin.value && router.hasRoute('AdminWorkbench'))
const canOpenWorkbenchChat = computed(() => workbenchStatus.value?.browser_native_enabled)
const canUsePersonalWorkbench = computed(() =>
  (isAdmin.value || !appStore.backendModeEnabled) && Boolean(canOpenWorkbenchChat.value || workbenchStatus.value?.files_enabled)
)
watch(canUsePersonalWorkbench, available => emit('personalWorkbenchAccess', available), { immediate: true })
const showWorkspaceSwitcher = computed(() => {
  return canManageWorkbench.value || canUsePersonalWorkbench.value
})
const workbenchDestination = computed(() => areaDestination('workbench'))
const consoleDestination = computed(() => areaDestination('console'))

watch(() => authStore.user?.id ?? null, userId => workspaceNavigation.syncUser(userId), { immediate: true, flush: 'sync' })
watch(() => [route.fullPath, adminCustomIds.value.join(',')], () => {
  workspaceNavigation.remember(route, adminCustomIds.value)
}, { immediate: true })

watch(() => [authStore.user?.id ?? null, scrollKey.value] as const, ([userId, key]) => {
  saveSidebarScroll()
  sidebarOwner = { userId, key }
  void restoreSidebarScroll(key)
})

watch(() => authStore.user?.id, (userId) => {
  if (!userId || !router.hasRoute('NativeWorkbenchChat')) return
  void workbenchStore.refreshStatus()
}, { immediate: true })

const homePath = computed(() => workspaceDefault(workspace.value.area, workspace.value.context, isAdmin.value))

// Per-group expand/collapse overrides. A group with no entry follows the
// automatic behavior (expanded while the active route is one of its children);
// a chevron click records the user's choice, which wins over the automatic
// state so an active group can still be collapsed manually.
const groupExpandOverrides = ref<Map<string, boolean>>(new Map())

// Site settings from appStore (cached, no flicker)
const siteName = computed(() => appStore.siteName)
const siteLogo = computed(() => sanitizeUrl(appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const docUrl = computed(() => sanitizeUrl(appStore.docUrl || ''))
const siteVersion = computed(() => appStore.siteVersion)
const settingsLoaded = computed(() => appStore.publicSettingsLoaded)

const MCPIcon = {
  render: () => h(Icon, { name: 'mcp' })
}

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
const flagModelPlaza = makeSidebarFlag(FeatureFlags.modelPlaza)
const rechargeTarget = computed(() => resolveRechargeTarget(appStore.cachedPublicSettings))
const flagAvailableChannels = makeSidebarFlag(FeatureFlags.availableChannels)
const flagSubscription = makeSidebarFlag(FeatureFlags.subscription)

// 独立 USDT 充值菜单：仅在后台启用且当前语言在配置列表内时展示（与常规支付开关无关）。
function currentLocaleCode(): string {
  const raw = locale as unknown
  if (typeof raw === 'string') return raw
  if (raw && typeof raw === 'object' && 'value' in raw) {
    return String((raw as { value?: string }).value || '')
  }
  return ''
}
const flagUSDTRecharge = () => isUSDTRechargeVisible(appStore.cachedPublicSettings, currentLocaleCode())
// 订单历史：常规支付或独立 USDT 充值任一可用即可访问。
const flagOrders = () => isFeatureFlagEnabled(FeatureFlags.payment) || flagUSDTRecharge()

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
function buildSelfNavItems(withDashboard: boolean, area: WorkspaceArea): NavItem[] {
  if (area === 'workbench') {
    return [
      ...(canOpenWorkbenchChat.value ? [{ path: '/workbench/native', label: t('nav.workbenchChat'), icon: TicketSupportIcon }] : []),
      ...(workbenchStatus.value?.files_enabled ? [{ path: '/workbench/files', label: t('nav.workbenchFiles'), icon: FolderIcon }] : []),
      ...(canOpenWorkbenchChat.value ? [{ path: '/workbench/extensions', label: t('nav.workbenchExtensions'), icon: PluginIcon }] : []),
    ]
  }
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
    { path: '/usdt-recharge', label: t('nav.usdtRecharge'), icon: RechargeSubscriptionIcon, hideInSimpleMode: true, featureFlag: flagUSDTRecharge },
    { path: '/orders', label: t('nav.myOrders'), icon: OrderListIcon, hideInSimpleMode: true, featureFlag: flagOrders },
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

// finalizeNav 合并过滤：featureFlag 过滤 + simple 模式过滤。
function finalizeNav(items: NavItem[]): NavItem[] {
  const visible = applyFeatureFlags(items)
  return authStore.isSimpleMode ? filterSimpleMode(visible) : visible
}

// User navigation items (for regular users)
const userNavItems = computed((): NavItem[] => finalizeNav(buildSelfNavItems(true, workspace.value.area)))

// Personal navigation items (for admin's "My Account" section, without Dashboard).
// Admins access 可用渠道 from this section just like regular users — there is no
// separate admin entry, since the page is purely a user-facing view.
const personalNavItems = computed((): NavItem[] => finalizeNav(buildSelfNavItems(false, workspace.value.area)))

function resolveCustomMenuLabel(item: { label: string; i18n?: Record<string, string> }): string {
  const i18nMap = item.i18n
  if (!i18nMap) return item.label
  const current = String(locale.value || '').toLowerCase()
  const primary = current.split('-')[0]
  return i18nMap[current] || (primary && i18nMap[primary]) || item.label
}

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
const adminNavItems = computed(() => buildAdminNavItems(workspace.value.area))

function buildAdminNavItems(area: WorkspaceArea): NavItem[] {
  if (area === 'workbench') {
    return [
      {
        path: '/admin/workbench-management',
        label: t('nav.workbenchManagement'),
        icon: CogIcon,
        expandOnly: true,
        children: [
          { path: '/admin/workbench', label: t('nav.workbenchOverview'), icon: ChartIcon },
          { path: '/admin/workbench/chat', label: t('nav.workbenchAdminConversations'), icon: TicketSupportIcon },
          { path: '/admin/workbench/files', label: t('nav.workbenchAdminFiles'), icon: FolderIcon },
          { path: '/admin/workbench/settings', label: t('nav.workbenchSettings'), icon: CogIcon },
        ],
      },
    ]
  }
  const baseItems: NavItem[] = [
    { path: '/admin/dashboard', label: t('nav.dashboard'), icon: DashboardIcon },
    { path: '/admin/ops', label: t('nav.ops'), icon: ChartIcon, featureFlag: flagOpsMonitoring },
    { path: '/admin/users', label: t('nav.users'), icon: UsersIcon, hideInSimpleMode: true },
    { path: '/admin/groups', label: t('nav.groups'), icon: FolderIcon },
    { path: '/admin/accounts', label: t('nav.accounts'), icon: GlobeIcon },
    {
      path: '/admin/channels',
      label: t('nav.channelAndNodes'),
      icon: ChannelIcon,
      expandOnly: true,
      children: [
        { path: '/admin/channels/pricing', label: t('nav.channelPricing'), icon: PriceTagIcon, hideInSimpleMode: true },
        { path: '/admin/channels/monitor', label: t('nav.channelMonitor'), icon: SignalIcon, hideInSimpleMode: true, featureFlag: flagChannelMonitor },
        { path: '/admin/proxies', label: t('nav.proxies'), icon: ServerIcon },
      ],
    },
    // 「仅充值」站点连管理端的「订阅管理」入口也一并收起（路由本身不拦截）。
    { path: '/admin/subscriptions', label: t('nav.subscriptions'), icon: CreditCardIcon, hideInSimpleMode: true, featureFlag: flagSubscription },
    { path: '/admin/usage', label: t('nav.usage'), icon: ChartIcon },
    {
      path: '/admin/promotions',
      label: t('nav.promotionsAndAffiliate'),
      icon: GiftIcon,
      hideInSimpleMode: true,
      expandOnly: true,
      children: [
        { path: '/admin/redeem', label: t('nav.redeemCodes'), icon: TicketIcon },
        { path: '/admin/promo-codes', label: t('nav.promoCodes'), icon: GiftIcon },
        { path: '/admin/affiliates/invites', label: t('nav.affiliateInviteRecords'), icon: UsersIcon, featureFlag: flagAffiliate },
        { path: '/admin/affiliates/rebates', label: t('nav.affiliateRebateRecords'), icon: OrderIcon, featureFlag: flagAffiliate },
        { path: '/admin/affiliates/transfers', label: t('nav.affiliateTransferRecords'), icon: CreditCardIcon, featureFlag: flagAffiliate },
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
    {
      path: '/admin/messages-tickets',
      label: t('nav.messagesAndTickets'),
      icon: TicketSupportIcon,
      expandOnly: true,
      badge: () => ticketStore.adminUnreadCount,
      children: [
        { path: '/admin/announcements', label: t('nav.announcements'), icon: BellIcon },
        { path: '/admin/tickets', label: t('nav.ticketManagement'), icon: TicketSupportIcon, badge: () => ticketStore.adminUnreadCount },
      ],
    },
    {
      path: '/admin/data-audit',
      label: t('nav.dataAndAudit'),
      icon: ShieldIcon,
      expandOnly: true,
      children: [
        { path: '/admin/risk-control', label: t('nav.contentModeration'), icon: ShieldIcon, featureFlag: flagRiskControl },
        { path: '/admin/prompt-audit', label: t('nav.promptAudit'), icon: ShieldIcon, featureFlag: flagRiskControl },
        { path: '/admin/rawdata', label: t('nav.rawdata'), icon: FolderIcon },
        { path: '/admin/audit-logs', label: t('nav.auditLogs'), icon: ShieldIcon, hideInSimpleMode: true },
      ],
    },
    { path: '/admin/plugins', label: t('nav.plugins'), icon: PluginIcon, featureFlag: flagPluginManagement },
  ]

  const visible = applyFeatureFlags(baseItems)

  // 简单模式下，在系统设置前插入 API密钥
  if (authStore.isSimpleMode) {
    const filtered = filterSimpleMode(visible)
    filtered.push({ path: '/keys', label: t('nav.apiKeys'), icon: KeyIcon })
    if (flagMCP()) filtered.push({ path: '/settings/mcp', label: t('mcp.title'), icon: MCPIcon })
    filtered.push({ path: '/admin/settings', label: t('nav.settings'), icon: CogIcon })
    for (const cm of customMenuItemsForAdmin.value) {
      filtered.push({ path: `/custom/${cm.id}`, label: resolveCustomMenuLabel(cm), icon: null, iconSvg: cm.icon_svg })
    }
    return filtered
  }

  visible.push({ path: '/admin/settings', label: t('nav.settings'), icon: CogIcon })
  for (const cm of customMenuItemsForAdmin.value) {
    visible.push({ path: `/custom/${cm.id}`, label: resolveCustomMenuLabel(cm), icon: null, iconSvg: cm.icon_svg })
  }
  return visible
}

function areaDestination(area: WorkspaceArea) {
  const adminContext = workspace.value.context === 'admin'
    || (area === 'workbench' && canManageWorkbench.value && !canUsePersonalWorkbench.value)
  const context = isAdmin.value && adminContext ? 'admin' : 'personal'
  const items = context === 'admin'
    ? buildAdminNavItems(area)
    : finalizeNav(buildSelfNavItems(!isAdmin.value, area))
  return workspaceNavigation.destination(router, area, context, {
    isAdmin: isAdmin.value,
    backendModeEnabled: appStore.backendModeEnabled,
    isSimpleMode: authStore.isSimpleMode,
    visiblePaths: items.flatMap(item => [item.path, ...(item.children?.map(child => child.path) ?? [])]),
    adminCustomIds: adminCustomIds.value,
  })
}

function toggleSidebar() {
  appStore.toggleSidebar()
}

function formatSidebarMoney(value: number) {
  return formatUSD(Number.isFinite(value) ? value : 0, 2)
}

function goToPurchase() {
  const target = rechargeTarget.value
  if (!target) return
  if ('url' in target) {
    window.open(target.url, '_blank', 'noopener,noreferrer')
    closeMobile()
  } else {
    void router.push(target.path)
    closeMobile(false)
  }
}

let previousFocus: HTMLElement | null = null

/** 切换移动端侧栏滚动锁定 class，避免直接覆写 inline overflow 与弹窗锁冲突 */
function lockBodyScroll(locked: boolean) {
  if (typeof document === 'undefined') return
  document.body.classList.toggle('sidebar-open', locked)
}

function closeMobile(restoreFocus = true) {
  if (!mobileOpen.value) return
  appStore.setMobileOpen(false)
  const focus = previousFocus
  previousFocus = null
  if (restoreFocus) void nextTick(() => focus?.focus())
}

watch(mobileOpen, async (open) => {
  if (!open) {
    lockBodyScroll(false)
    return
  }
  if (desktopViewport.value) { closeMobile(false); return }
  previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
  lockBodyScroll(true)
  await nextTick()
  if (mobileOpen.value) mobileCloseRef.value?.focus()
}, { flush: 'sync' })

watch(() => [route.fullPath, authStore.user?.id], () => closeMobile(false))

function handleMobileKey(event: KeyboardEvent) {
  if (!mobileOpen.value || desktopViewport.value || event.defaultPrevented) return
  const sidebar = sidebarRef.value
  if (!sidebar) return
  const active = document.activeElement
  if (active?.closest('[role="dialog"], .select-dropdown-portal') && !sidebar.contains(active)) return
  if (event.key === 'Escape') { event.preventDefault(); closeMobile(); return }
  if (event.key !== 'Tab') return
  const items = [...sidebar.querySelectorAll<HTMLElement>('a[href], button:not([disabled]), input:not([disabled]), summary, [tabindex="0"]')].filter(element => {
    const closed = element.closest('details:not([open])')
    return element.tabIndex >= 0 && !element.closest('[inert]') && (!closed || closed.querySelector('summary') === element) &&
      getComputedStyle(element).display !== 'none' && getComputedStyle(element).visibility !== 'hidden'
  })
  const first = items[0]
  const last = items.at(-1)
  if (event.shiftKey && (active === first || !sidebar.contains(active))) { event.preventDefault(); last?.focus() }
  else if (!event.shiftKey && (active === last || !sidebar.contains(active))) { event.preventDefault(); first?.focus() }
}

function handleMenuItemClick(itemPath: string) {
  closeMobile(false)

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

function matchesNavPath(currentPath: string, targetPath: string): boolean {
  if (targetPath === '/admin/workbench') return currentPath === targetPath
  return currentPath === targetPath || currentPath.startsWith(targetPath + '/')
}

function isActive(path: string): boolean {
  return matchesNavPath(activeNavPath.value, path)
}

function isPending(path: string): boolean {
  const pending = navigationLoading.pendingPath.value
  if (!navigationLoading.isLoading.value || !pending) return false
  return matchesNavPath(pending, path) && !matchesNavPath(route.path, path)
}

function isGroupActive(item: NavItem): boolean {
  if (!item.children) return false
  return item.children.some(child => isActive(child.path))
}

function isGroupExpanded(item: NavItem): boolean {
  const override = groupExpandOverrides.value.get(item.path)
  if (override !== undefined) return override
  return isGroupActive(item)
}

function toggleGroup(item: NavItem) {
  groupExpandOverrides.value.set(item.path, !isGroupExpanded(item))
  void nextTick(updateNavScrollFade)
}

/**
 * Click handler for collapsible parent items.
 * - When sidebar is collapsed: do nothing (children are not visible).
 * - When `expandOnly` is true: only toggle expand state.
 * - Otherwise (default, e.g. /admin/orders): navigate to the parent path
 *   (router-link semantics) and ensure the group is expanded.
 */
function handleGroupClick(item: NavItem) {
  if (sidebarCollapsed.value) {
    if (item.expandOnly) {
      appStore.toggleSidebar()
      groupExpandOverrides.value.set(item.path, true)
    }
    return
  }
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

function prefetchGroupChildren(item: NavItem) {
  if (!item.children) return
  for (const child of item.children) {
    prefetchRoutePath(child.path)
  }
}

// 预热优先级权重：空闲预热仅保留最高频的 Top 6 路由，低频页面依赖悬停/聚焦时按需预加载
const WARMUP_PRIORITY_WEIGHTS: Record<string, number> = {
  '/admin/dashboard': 1,
  '/admin/accounts': 2,
  '/admin/users': 3,
  '/admin/groups': 4,
  '/admin/usage': 5,
  '/admin/settings': 6,
  '/dashboard': 11,
  '/keys': 12,
  '/usage': 13,
  '/model-plaza': 14,
  '/tickets': 15,
  '/redeem': 16,
  '/usdt-recharge': 17,
}

const MAX_IDLE_WARMUP_PATHS = 6

// 收集当前控制台最高频的可见菜单路径（排除当前页、动态 /custom/ 路由与极重型监控页）用于空闲分批预热
const warmableSidebarPaths = computed(() => {
  if (workspace.value.area !== 'console' || !authStore.user?.id) return []
  const candidates = new Set<string>()
  const collect = (items: NavItem[]) => {
    for (const item of items) {
      if (item.children?.length) {
        collect(item.children)
      } else if (item.path && !item.path.startsWith('/custom/') && item.path !== route.path && item.path !== '/admin/ops') {
        candidates.add(item.path)
      }
    }
  }
  if (isAdmin.value) {
    collect(adminNavItems.value)
    if (!authStore.isSimpleMode) collect(personalNavItems.value)
  } else if (!appStore.backendModeEnabled) {
    collect(userNavItems.value)
  }
  return [...candidates]
    .filter((path) => path in WARMUP_PRIORITY_WEIGHTS)
    .sort((a, b) => (WARMUP_PRIORITY_WEIGHTS[a] ?? 100) - (WARMUP_PRIORITY_WEIGHTS[b] ?? 100))
    .slice(0, MAX_IDLE_WARMUP_PATHS)
})

let warmupTimer: ReturnType<typeof setTimeout> | null = null

function scheduleSidebarWarmup() {
  if (warmupTimer !== null) {
    clearTimeout(warmupTimer)
    warmupTimer = null
  }
  const targets = warmableSidebarPaths.value
  if (targets.length === 0) return
  // 延迟至首屏接口稳定后再在浏览器空闲时间分批预热（自适应并发）
  warmupTimer = setTimeout(() => {
    warmupTimer = null
    warmRoutePaths(targets)
  }, 1200)
}

watch(
  () => `${workspace.value.area}:${authStore.user?.id ?? ''}:${isAdmin.value}:${warmableSidebarPaths.value.join('|')}`,
  () => scheduleSidebarWarmup()
)

watch(
  () => [route.path, adminNavItems.value.length, personalNavItems.value.length, userNavItems.value.length, sidebarCollapsed.value],
  () => void nextTick(updateNavScrollFade)
)

onMounted(() => {
  desktopQuery.addEventListener('change', onDesktopViewportChange)
  document.addEventListener('keydown', handleMobileKey)
  window.addEventListener('resize', updateNavScrollFade)
  void refreshBatchImageAccess()
  // adminSettingsStore.fetch() 已由上方 immediate watch(isAdmin) 统一触发，此处不再重复请求
  void restoreSidebarScroll(scrollKey.value)
  scheduleSidebarWarmup()
})

onBeforeUnmount(() => {
  desktopQuery.removeEventListener('change', onDesktopViewportChange)
  document.removeEventListener('keydown', handleMobileKey)
  window.removeEventListener('resize', updateNavScrollFade)
  if (warmupTimer !== null) {
    clearTimeout(warmupTimer)
    warmupTimer = null
  }
  cancelWarmRoutePaths()
  closeMobile(false)
  lockBodyScroll(false)
  saveSidebarScroll()
})

function onDesktopViewportChange(event: MediaQueryListEvent) {
  desktopViewport.value = event.matches
  if (event.matches) closeMobile(false)
}
</script>

<style scoped>
.sidebar-logo {
  flex: 0 0 2.25rem;
  min-width: 2.25rem;
}

.sidebar-header-collapsed {
  justify-content: center;
  gap: 0;
  padding-inline: 0;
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
  align-self: center;
  width: 40px;
  height: 40px;
  min-height: 40px;
  border-radius: 10px;
  justify-content: center;
  gap: 0;
  margin-inline: auto;
  padding-inline: 0;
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

.sidebar-section-title-collapsed {
  min-height: 1px;
  max-height: 1px;
  padding-inline: 0;
}

.sidebar-section-title-collapsed::after {
  inset-inline: 0;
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
  flex: 1 1 auto;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
}

.sidebar-label-collapsed {
  display: none;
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

.sidebar-nav-workbench {
  display: flex;
  flex-direction: column;
  margin-top: 14px;
  margin-bottom: 12px;
  gap: 6px;
  overflow: hidden;
}

.wb-admin-section {
  flex: 0 0 auto;
  gap: 3px;
  margin-bottom: 2px;
}

.wb-admin-section .sidebar-link:not(.sidebar-link-collapsed) {
  width: 100%;
  min-height: 35px;
  margin: 0;
  padding: 0 11px;
  border-radius: 9px;
  gap: 11px;
}
</style>
