import workbench from './workbench'
import workbenchSettings from './admin/workbenchSettings'

// 工作台按需语言包：覆盖 /workbench/* 文案及 WorkbenchSkillsView 引用的 admin.workbenchSettings.imageCap*
export default {
  ...workbench,
  admin: {
    ...workbenchSettings,
  },
}
