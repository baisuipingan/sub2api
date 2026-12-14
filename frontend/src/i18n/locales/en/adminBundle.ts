import adminAccessKeys from './adminAccessKeys'
import channels from './admin/channels'
import accounts from './admin/accounts'
import ops from './admin/ops'
import settings from './admin/settings'
import audit from './admin/audit'
import promptAudit from './admin/promptAudit'
import plugins from './admin/plugins'
import workbench from './admin/workbench'
import workbenchSettings from './admin/workbenchSettings'

// 管理端按需语言包：仅在进入 /admin/* 路由时通过 mergeLocaleMessage 深度合并进 admin 命名空间
export default {
  adminAccessKeys,
  admin: {
    ...channels,
    ...accounts,
    ...ops,
    ...settings,
    ...audit,
    ...promptAudit,
    ...plugins,
    ...workbench,
    ...workbenchSettings,
  },
}
