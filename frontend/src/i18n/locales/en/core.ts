import mcp from './mcp'
import landing from './landing'
import common from './common'
import dashboard from './dashboard'
import channelMonitorV2 from './channelMonitorV2'
import batchImage from './batchImage'
import misc from './misc'
import tickets from './tickets'
import adminOverview from './admin/overview'
import adminResources from './admin/resources'

// 首屏核心语言包：包含公共/用户端文案，以及用户页与共享图表直接引用的 admin.overview / admin.resources 子域
export default {
  mcp,
  ...landing,
  ...common,
  ...dashboard,
  ...channelMonitorV2,
  ...batchImage,
  ...misc,
  ...tickets,
  admin: {
    ...adminOverview,
    ...adminResources,
  },
}
