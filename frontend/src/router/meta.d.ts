/**
 * Type definitions for Vue Router meta fields
 * Extends the RouteMeta interface with custom properties
 */

import 'vue-router'

declare module 'vue-router' {
  interface RouteMeta {
    /** Functional area and data scope are independent of the user's role. */
    workspaceArea?: 'console' | 'workbench'
    workspaceContext?: 'admin' | 'personal'
    /**
     * 会话外壳模式。immersive 用于对话、文件和扩展，外壳保持挂载，只切换内容区尺寸。
     */
    shell?: 'console' | 'immersive'
    /**
     * Whether this route requires authentication
     * @default true
     */
    requiresAuth?: boolean

    /**
     * Whether this route requires admin role
     * @default false
     */
    requiresAdmin?: boolean

    /**
     * Page title for this route
     */
    title?: string

    /**
     * Optional breadcrumb items for navigation
     */
    breadcrumbs?: Array<{
      label: string
      to?: string
    }>

    /**
     * Icon name for this route (for sidebar navigation)
     */
    icon?: string

    /**
     * Whether to hide this route from navigation menu
     * @default false
     */
    hideInMenu?: boolean

    /**
     * Whether this route requires internal payment system to be enabled
     * @default false
     */
    requiresPayment?: boolean

    /**
     * Whether this route requires at least one payment channel to be enabled
     * (regular payment switch or the standalone USDT recharge switch). Used by
     * order history and admin order management; unlike requiresUSDTRecharge it
     * does not depend on the current UI locale.
     * @default false
     */
    requiresPaymentOrUSDTEnabled?: boolean

    /**
     * 是否要求风控中心功能开关已启用
     * @default false
     */
    requiresRiskControl?: boolean

    /**
     * 是否要求订阅功能开关（subscription_enabled，opt-out）未被显式关闭
     * @default false
     */
    requiresSubscription?: boolean

    /**
     * 是否要求独立 USDT 充值功能对当前语言可见
     * （usdt_recharge_enabled + 语言在 usdt_recharge_locales 内；与常规支付开关无关）
     * @default false
     */
    requiresUSDTRecharge?: boolean

    /**
     * i18n key for the page title
     */
    titleKey?: string

    /**
     * i18n key for the page description
     */
    descriptionKey?: string

    /**
     * 页面自己绘制标题，顶栏只保留右侧工具。
     */
    embeddedTitle?: boolean
  }
}
