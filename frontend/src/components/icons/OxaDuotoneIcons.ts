import { h, type VNode } from 'vue'

/**
 * OxaPay 风格双色实心图标（Bold Duotone）
 *
 * 设计规范：
 * - 统一 24×24 viewBox，有效视觉区占满 2..22，饱满舒展不缩水
 * - 使用语义类名 `.oxa-ico-soft`（底层柔色）与 `.oxa-ico-main`（前景主色），
 *   由 CSS 变量按浅色/深色与未选中/高亮态精准驱动，彻底告别 CSS filter 脏灰
 */
function duo(children: VNode[]) {
  return {
    render: () =>
      h(
        'svg',
        {
          class: 'oxa-duo',
          xmlns: 'http://www.w3.org/2000/svg',
          viewBox: '0 0 24 24',
          fill: 'none',
          'aria-hidden': 'true',
        },
        children,
      ),
  }
}

const soft = (d: string, extra?: Record<string, string | number>) =>
  h('path', { d, class: 'oxa-ico-soft', ...extra })
const main = (d: string, extra?: Record<string, string | number>) =>
  h('path', { d, class: 'oxa-ico-main', ...extra })
const softRect = (x: number, y: number, width: number, height: number, rx: number) =>
  h('rect', { x, y, width, height, rx, class: 'oxa-ico-soft' })
const mainRect = (x: number, y: number, width: number, height: number, rx: number) =>
  h('rect', { x, y, width, height, rx, class: 'oxa-ico-main' })
const softCircle = (cx: number, cy: number, r: number) =>
  h('circle', { cx, cy, r, class: 'oxa-ico-soft' })
const mainCircle = (cx: number, cy: number, r: number) =>
  h('circle', { cx, cy, r, class: 'oxa-ico-main' })

/** 顶部工作区切换器：控制台（圆润四宫格） */
export const ConsoleSwitchIcon = duo([
  mainRect(2.5, 2.5, 8.5, 8.5, 2.6),
  softRect(13, 2.5, 8.5, 8.5, 2.6),
  softRect(2.5, 13, 8.5, 8.5, 2.6),
  softRect(13, 13, 8.5, 8.5, 2.6),
])

/** 顶部工作区切换器：工作台（立体圆角魔方 + 顶面高光） */
export const WorkbenchSwitchIcon = duo([
  soft('M3.2 8.9 12 13.7l8.8-4.8v6.9c0 1-.5 1.9-1.4 2.4l-6.1 3.3c-.8.4-1.8.4-2.6 0l-6.1-3.3c-.9-.5-1.4-1.4-1.4-2.4V8.9Z'),
  main('M10.7 2.8c.8-.4 1.8-.4 2.6 0l6.6 3.6c1 .5 1 1.9 0 2.5l-6.6 3.6c-.8.4-1.8.4-2.6 0L4.1 8.9c-1-.6-1-2 0-2.5l6.6-3.6Z'),
  main('M12 13.4c.5 0 .9.4.9.9v7.2a.9.9 0 0 1-1.8 0v-7.2c0-.5.4-.9.9-.9Z'),
])

/** 仪表盘：圆润四宫格（左上高亮主色，其余三格柔色） */
export const DashboardIcon = duo([
  mainRect(2.5, 2.5, 8.6, 8.6, 2.7),
  softRect(12.9, 2.5, 8.6, 8.6, 2.7),
  softRect(2.5, 12.9, 8.6, 8.6, 2.7),
  softRect(12.9, 12.9, 8.6, 8.6, 2.7),
])

/** 运维监控 / 使用统计：圆润阶梯柱状图 */
export const ChartIcon = duo([
  softRect(2.5, 11.2, 5.2, 10.3, 2.1),
  mainRect(9.4, 3.2, 5.2, 18.3, 2.1),
  softRect(16.3, 7.6, 5.2, 13.9, 2.1),
])

/** 用户管理 / 邀请返利：饱满双人协作剪影 */
export const UsersIcon = duo([
  softCircle(16.5, 7.8, 3.2),
  soft('M14.3 13.6c1-.4 2.1-.6 3.2-.6 2.5 0 4.5 1.4 4.8 3.8.1.9-.6 1.7-1.6 1.7h-4.7c-.2-2-.9-3.7-1.7-4.9Z'),
  mainCircle(9.2, 7.5, 3.8),
  main('M2.3 18.3c.4-3.3 3.2-5.4 6.9-5.4s6.5 2.1 6.9 5.4c.1 1.1-.7 2.1-1.9 2.1H4.2c-1.2 0-2-1-1.9-2.1Z'),
])

/** 个人资料：单人圆润头像 */
export const UserIcon = duo([
  mainCircle(12, 7.4, 4.2),
  soft('M4 18.8c.5-3.6 3.7-5.8 8-5.8s7.5 2.2 8 5.8c.1 1.2-.8 2.2-2 2.2H6c-1.2 0-2.1-1-2-2.2Z'),
])

/** 分组管理 / 文件夹：饱满现代圆角文件夹 */
export const FolderIcon = duo([
  main('M2.5 7.4A3.4 3.4 0 0 1 5.9 4h3.2c1 0 1.9.4 2.5 1.2l1.2 1.4h5.3a3.4 3.4 0 0 1 3.4 3.4v1.2H2.5V7.4Z'),
  soft('M2.5 9.8h19v7.2a3.5 3.5 0 0 1-3.5 3.5H6a3.5 3.5 0 0 1-3.5-3.5V9.8Z'),
])

/** 渠道管理：圆润堆叠路由图层（饱满立体，告别三条细横杠） */
export const ChannelIcon = duo([
  soft('M3.2 14.9 11 19c.6.3 1.4.3 2 0l7.8-4.1c.9-.5.9-1.7 0-2.2l-1.5-.8-6.3 3.3c-.6.3-1.4.3-2 0l-6.3-3.3-1.5.8c-.9.5-.9 1.7 0 2.2Z'),
  soft('M3.2 18.6 11 22.3c.6.3 1.4.3 2 0l7.8-3.7c.7-.4.9-1.2.4-1.8l-1.3.7-6.9 3.3c-.6.3-1.4.3-2 0l-6.9-3.3-1.3-.7c-.5.6-.3 1.4.4 1.8Z'),
  main('M11 3.1c.6-.3 1.4-.3 2 0l7.8 4.1c1 .5 1 1.9 0 2.4L13 13.7c-.6.3-1.4.3-2 0L3.2 9.6c-1-.5-1-1.9 0-2.4L11 3.1Z'),
])

/** 账号管理：现代地球/云端网络节点 */
export const GlobeIcon = duo([
  softCircle(12, 12, 9.2),
  main('M12 2.8c2.4 2.5 3.8 5.8 3.8 9.2s-1.4 6.7-3.8 9.2c-2.4-2.5-3.8-5.8-3.8-9.2S9.6 5.3 12 2.8Z'),
  main('M3.5 11.1h17a.9.9 0 1 1 0 1.8h-17a.9.9 0 1 1 0-1.8Z'),
])

/** 公告：饱满圆润铃铛 */
export const BellIcon = duo([
  soft('M9.3 18.8a2.7 2.7 0 0 0 5.4 0H9.3Z'),
  main('M12 2.6a1.4 1.4 0 0 1 1.4 1.2c3.2.6 5.5 3.4 5.5 6.8v3.1c0 .7.3 1.4.8 1.9l.6.6a1.4 1.4 0 0 1-1 2.4H4.7a1.4 1.4 0 0 1-1-2.4l.6-.6c.5-.5.8-1.2.8-1.9v-3.1c0-3.4 2.3-6.2 5.5-6.8A1.4 1.4 0 0 1 12 2.6Z'),
])

/** IP/代理管理：双层现代服务器机架 + 指示灯 */
export const ServerIcon = duo([
  softRect(2.8, 3, 18.4, 8, 2.8),
  softRect(2.8, 13, 18.4, 8, 2.8),
  mainCircle(7.2, 7, 1.5),
  mainRect(11, 6.1, 6.8, 1.8, 0.9),
  mainCircle(7.2, 17, 1.5),
  mainRect(11, 16.1, 6.8, 1.8, 0.9),
])

/** 安全审计 / 风控：饱满圆润安全盾 + 内嵌对勾 */
export const ShieldIcon = duo([
  soft('M12 2.4c.5 0 1 .1 1.4.3l6 2.4c1 .4 1.7 1.4 1.7 2.5v4.3c0 4.9-3.2 8.4-8.2 9.9-.6.2-1.2.2-1.8 0-5-1.5-8.2-5-8.2-9.9V7.6c0-1.1.7-2.1 1.7-2.5l6-2.4c.4-.2.9-.3 1.4-.3Z'),
  main('M15.8 9.2a1.1 1.1 0 0 1 0 1.6l-4.2 4.2a1.1 1.1 0 0 1-1.6 0l-1.9-1.9a1.1 1.1 0 1 1 1.6-1.6l1.1 1.1 3.4-3.4a1.1 1.1 0 0 1 1.6 0Z'),
])

/** 兑换码：经典两侧半圆缺口票券 */
export const TicketIcon = duo([
  soft('M4.6 5.2h14.8a2.6 2.6 0 0 1 2.6 2.6v2a2.2 2.2 0 1 0 0 4.4v2a2.6 2.6 0 0 1-2.6 2.6H4.6A2.6 2.6 0 0 1 2 16.2v-2a2.2 2.2 0 1 0 0-4.4v-2a2.6 2.6 0 0 1 2.6-2.6Z'),
  mainRect(9.2, 8.2, 1.8, 2.4, 0.9),
  mainRect(9.2, 13.4, 1.8, 2.4, 0.9),
  mainRect(13.2, 10.6, 5.2, 2.8, 1.1),
])

/** 优惠码 / 兑换：圆润精美礼盒 + 丝带 */
export const GiftIcon = duo([
  soft('M4.2 10.4h15.6v7.4a3.2 3.2 0 0 1-3.2 3.2H7.4a3.2 3.2 0 0 1-3.2-3.2v-7.4Z'),
  mainRect(2.4, 7.2, 19.2, 4.2, 1.8),
  mainRect(10.6, 7.2, 2.8, 13.8, 0.9),
  main('M8.7 7.2c-1.8 0-3.1-1.1-3.1-2.5S6.9 2.4 8.6 2.4c1.6 0 2.8 1.5 3.4 3.4.6-1.9 1.8-3.4 3.4-3.4 1.7 0 3 1 3 2.3s-1.3 2.5-3.1 2.5H8.7Z'),
])

/** API 密钥：圆润钥匙头 + 立体齿 */
export const KeyIcon = duo([
  soft('M13.2 10.2h7.2c1 0 1.8.8 1.8 1.8s-.8 1.8-1.8 1.8h-.7v2a1.5 1.5 0 0 1-3 0v-2h-1.2v1.4a1.4 1.4 0 0 1-2.8 0v-1.4h-.8l1.3-3.6Z'),
  main('M8.2 6.2a5.8 5.8 0 1 0 0 11.6 5.8 5.8 0 0 0 0-11.6Zm0 3.6a2.2 2.2 0 1 1 0 4.4 2.2 2.2 0 0 1 0-4.4Z', { 'fill-rule': 'evenodd' }),
])

/** 订阅管理：圆润金融卡 + 磁条与芯片 */
export const CreditCardIcon = duo([
  softRect(2.2, 4.6, 19.6, 14.8, 3.2),
  mainRect(2.2, 8.2, 19.6, 3.2, 0),
  mainRect(5.2, 14, 5.2, 2.4, 1.1),
  mainCircle(17.2, 15.2, 1.4),
])

/** 充值 / 订阅：饱满钱包 + 扣位 */
export const RechargeSubscriptionIcon = duo([
  soft('M5.4 4.2h12.2a2.6 2.6 0 0 1 2.6 2.6v1.4H4.6a2.2 2.2 0 0 0-2.2 2.2V7.2a3 3 0 0 1 3-3Z'),
  soft('M2.4 9.8A2.6 2.6 0 0 1 5 7.2h14a2.6 2.6 0 0 1 2.6 2.6v7.4a3 3 0 0 1-3 3H5.4a3 3 0 0 1-3-3V9.8Z'),
  main('M14.4 11.6h7.2v4.2h-7.2a2.1 2.1 0 1 1 0-4.2Zm1.4 2.1a1 1 0 1 0 2 0 1 1 0 0 0-2 0Z', { 'fill-rule': 'evenodd' }),
])

/** 批量生图：圆润画框 + 山峰与星光 */
export const BatchImageIcon = duo([
  softRect(2.4, 3.4, 19.2, 17.2, 3.4),
  mainCircle(8.4, 8.8, 2.1),
  main('M4.8 18.4c-.9 0-1.4-1-.9-1.7l3.7-5c.5-.7 1.5-.7 2 0l1.9 2.5 2.4-3.3c.5-.7 1.6-.7 2.1 0l3.2 4.8c.5.8 0 1.8-1 1.8H4.8Z'),
])

/** 插件管理：立体圆润模块魔方 */
export const PluginIcon = duo([
  soft('M3.2 9 12 13.8l8.8-4.8v6.8c0 1-.6 2-1.5 2.5l-5.8 3.2c-.9.5-2.1.5-3 0l-5.8-3.2c-.9-.5-1.5-1.5-1.5-2.5V9Z'),
  main('M10.6 2.8c.9-.5 1.9-.5 2.8 0l6.4 3.5c1 .6 1 2 0 2.6l-6.4 3.5c-.9.5-1.9.5-2.8 0L4.2 8.9c-1-.6-1-2 0-2.6l6.4-3.5Z'),
])

/** 工单 / 对话助手：圆润双层对话气泡 */
export const TicketSupportIcon = duo([
  soft('M12 3C6.8 3 2.6 6.7 2.6 11.3c0 2.3 1 4.4 2.7 5.9l-.9 3a1 1 0 0 0 1.3 1.2l3.4-1.3c.9.3 1.9.4 2.9.4 5.2 0 9.4-3.7 9.4-8.3S17.2 3 12 3Z'),
  mainCircle(8.2, 11.4, 1.3),
  mainCircle(12, 11.4, 1.3),
  mainCircle(15.8, 11.4, 1.3),
])

/** 系统设置：精确对称 8 齿圆润齿轮 + 中心双色核心 */
export const CogIcon = duo([
  soft(
    'M10.35 4.84 L10.51 2.57 A9.55 9.55 0 0 1 13.49 2.57 L13.65 4.84 A7.35 7.35 0 0 1 15.89 5.77 L17.61 4.27 A9.55 9.55 0 0 1 19.73 6.39 L18.23 8.11 A7.35 7.35 0 0 1 19.16 10.35 L21.43 10.51 A9.55 9.55 0 0 1 21.43 13.49 L19.16 13.65 A7.35 7.35 0 0 1 18.23 15.89 L19.73 17.61 A9.55 9.55 0 0 1 17.61 19.73 L15.89 18.23 A7.35 7.35 0 0 1 13.65 19.16 L13.49 21.43 A9.55 9.55 0 0 1 10.51 21.43 L10.35 19.16 A7.35 7.35 0 0 1 8.11 18.23 L6.39 19.73 A9.55 9.55 0 0 1 4.27 17.61 L5.77 15.89 A7.35 7.35 0 0 1 4.84 13.65 L2.57 13.49 A9.55 9.55 0 0 1 2.57 10.51 L4.84 10.35 A7.35 7.35 0 0 1 5.77 8.11 L4.27 6.39 A9.55 9.55 0 0 1 6.39 4.27 L8.11 5.77 A7.35 7.35 0 0 1 10.35 4.84 Z M8.5 12 a3.5 3.5 0 1 0 7 0 a3.5 3.5 0 1 0 -7 0 Z',
    { 'fill-rule': 'evenodd' },
  ),
  mainCircle(12, 12, 3.2),
])

/** 订单管理 / 单据：圆角折页文档 */
export const OrderIcon = duo([
  soft('M5 5.2A2.8 2.8 0 0 1 7.8 2.4h5.7c.8 0 1.5.3 2 .9l3.1 3.2c.5.5.8 1.2.8 2v10.3a2.8 2.8 0 0 1-2.8 2.8H7.8A2.8 2.8 0 0 1 5 18.8V5.2Z'),
  main('M13.6 2.6v4.1a1.6 1.6 0 0 0 1.6 1.6h4.1l-5.7-5.7Z'),
  mainRect(8.2, 12.2, 7.6, 1.9, 0.95),
  mainRect(8.2, 15.8, 5.2, 1.9, 0.95),
])

/** 我的订单：圆角剪贴板清单 */
export const OrderListIcon = duo([
  softRect(3.6, 4.6, 16.8, 17, 3.2),
  mainRect(8.2, 2.4, 7.6, 4, 1.8),
  mainRect(7.4, 10.6, 9.2, 1.9, 0.95),
  mainRect(7.4, 14.8, 6.4, 1.9, 0.95),
])

/** 渠道状态 / 监测：垂直居中满格三弧 Wi-Fi 信号 */
export const SignalIcon = duo([
  main('M3.94 9.54a11.4 11.4 0 0 1 16.12 0', {
    style: 'fill: none; stroke: var(--oxa-ico-main); stroke-width: 2.15; stroke-linecap: round; transition: stroke 160ms ease',
  }),
  main('M6.48 12.08a7.8 7.8 0 0 1 11.04 0', {
    style: 'fill: none; stroke: var(--oxa-ico-main); stroke-width: 2.15; stroke-linecap: round; transition: stroke 160ms ease',
  }),
  main('M9.03 14.63a4.2 4.2 0 0 1 5.94 0', {
    style: 'fill: none; stroke: var(--oxa-ico-main); stroke-width: 2.15; stroke-linecap: round; transition: stroke 160ms ease',
  }),
  mainCircle(12, 17.6, 1.45),
])

/** 分组定价 / 价签：圆润斜置标签 + 穿孔圆点 */
export const PriceTagIcon = duo([
  soft('M11.7 3.2h6.7a2.4 2.4 0 0 1 2.4 2.4v6.7c0 .7-.3 1.4-.8 1.9l-7.2 7.2a2.4 2.4 0 0 1-3.4 0l-6.8-6.8a2.4 2.4 0 0 1 0-3.4L9.8 4c.5-.5 1.2-.8 1.9-.8Z'),
  mainCircle(16.2, 7.8, 2),
])
