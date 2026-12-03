# HaHaCode Agent 本机开发

在仓库的 `frontend` 目录下运行。沿用仓库 CI 使用的 pnpm 9。开发服务监听本机地址。

```sh
npx --yes pnpm@9.15.9 install --frozen-lockfile
npx --yes pnpm@9.15.9 run dev:agent
```

打开 [本机工作台](http://127.0.0.1:5173/)。本机模式使用和 HaHaCode 线上工作台同一份对话页、Vue 组件、Pi Worker、文件操作、Office 运行时和扩展代码。修改源码会由 Vite 热更新。生产入口和独立开发入口使用各自的 Vite 配置。

## 模型请求

在侧栏「模型设置」填入 Base URL `https://hahacode.com/v1`、账号 API Key，以及该 Key 所在分组可用的 Responses 模型 ID，保存后即可开始对话。多个 ID 用逗号分隔，可在对话页切换。设置保存在当前系统用户的 `~/.config/hahacode-agent/`，开发服务重启后自动读取。修改同一站点的模型或 API 路径时，API Key 留空即可沿用。首次启动可在 `frontend/.env.agent.local` 写入以下预设。

```dotenv
HAHACODE_AGENT_BASE_URL=https://hahacode.com/v1
HAHACODE_AGENT_MODEL=deepseek-v4.1-flash
HAHACODE_AGENT_API_KEY=在本机填入
```

该文件由 Git 忽略。模型设置页保存后，以本机保存的配置为准。凭据由本机开发中间件转发至配置的 HTTPS 模型接口。用 HaHaCode 时，独立搜索和公开网页读取也经现有网关 API。

## 本机工作台

项目文件、对话、运行记录和交付使用当前浏览器的 IndexedDB 和 OPFS。新建项目后，同一项目的对话共享文件树。可以在「项目文件」导入资料、预览文件和下载项目 ZIP。导入保存的是浏览器中的副本。对话附件和生成过程中的草稿位于对话工作区，交付版本可在「我的文件」再次使用。

生产账号同步、私有云文件和管理后台留在站内部署。开发服务重启后，已完成的浏览器数据还在，旧进程中尚未结束的模型回执需从已保存的进度继续。

开发时运行相关模块的测试。要发生产版时，再走仓库的完整验收和发布流程。
