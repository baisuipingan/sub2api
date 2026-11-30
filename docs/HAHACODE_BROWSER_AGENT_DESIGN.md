# HaHaCode 浏览器原生 Agent

工作台在浏览器执行整轮任务。Vue 接收用户操作并展示进度，Agent Worker 用 Pi 管理模型和工具循环。服务器处理单次模型请求、联网工具请求和账号数据同步。Office Worker 在本机处理文档。

```mermaid
flowchart TD
    UI["Vue 工作台"] <-->|"指令与执行事件"| A["Agent Worker · Pi"]
    A <-->|"会话检查点、文件索引与工具回执"| L["IndexedDB"]
    A <-->|"文档操作"| W["Office Worker · Pyodide"]
    A <-->|"文件字节"| F["OPFS 或 IndexedDB"]
    A -->|"登录态 · 单次模型操作"| G["Sub2API 网关 · Agent专用 Key"]
    A -->|"登录态 · 搜索或公开网页读取"| T["独立联网工具 API"]
    UI <-->|"版本校验、逐轮同步、文件交付"| S["会话与文件 API"]
    S --> D["PostgreSQL · 会话与版本历史"]
    S --> R["私有对象存储 · 已交付文件"]
```

## 执行与呈现

- Vue 通过应用级 Store 启动 Agent Worker，接收文字增量、阶段、工具事件和持久化后的会话状态。执行过程使用来自 MiloRouter 的折叠交互，摘要展开后可查看本轮每个工具及其结果。聊天与文件组件沿用同一套 Vue 界面。
- Agent Worker 取得会话级 Web Lock，保存用户消息、模型设置和检查点。Pi 的 `runAgentLoopContinue` 驱动后续调用，工具按注册规则执行。恢复时用本机工具回执找回已完成操作，按原调用顺序补齐结果后再续调。停止会中断 Worker 当前任务并尝试取消已提交的模型操作。
- 工作台当前选用目录中的 Responses 路由。模型档案提供上下文、工具和视觉能力、推理选项及输出策略。前端使用站内路由 ID 发请求，界面显示别名。Worker 在预算临界时将较早的完整轮次压缩成摘录，并保留最近的工具调用与结果。压缩位置随会话同步，用户仍可翻阅历史消息。
- 每轮模型和工具调用预算分别默认 24 次和 64 次，管理员可在后台调整到最多 64 次和 128 次。账户权限、余额、网关限额及私有存储配额由服务器执行。

[Vue 页面](../frontend/src/views/user/NativeWorkbenchChatView.vue) · [应用级 Store](../frontend/src/stores/nativeWorkbench.ts) · [Agent Worker](../frontend/src/workbench-native/agent.worker.ts) · [Pi Agent 循环](https://github.com/earendil-works/pi/blob/356d346e48a8c88f59e92981b20ffe30245cc39f/packages/agent/src/agent-loop.ts) · [Pi Responses 适配器](https://github.com/earendil-works/pi/blob/356d346e48a8c88f59e92981b20ffe30245cc39f/packages/ai/src/api/openai-responses.ts)

## 托管 Key、模型恢复和计费

管理员选择工作台分组。服务器首次处理需要该身份的模型或联网请求时，按需为账号创建「Agent专用」Key。浏览器以站内登录态调用工作台接口，Key 的查询和网关鉴权在服务端完成。用户可在密钥列表识别这把托管 Key。界面隐藏密钥原文，编辑权限由管理员掌握。管理员保存新分组时批量更新现有托管 Key 的绑定，实际调用仍按用户的分组访问权限校验。

每个模型操作有独立 ID。浏览器提交一次 Responses 请求，服务器使用托管 Key 通过普通 Sub2API 网关派发并记录回执。浏览器断线后按原操作 ID 和事件游标接回同一次调用。缺失连接、未知终态、已收到明确失败是不同状态。只有回执明确允许且原调用无语义输出和计费用量时，浏览器才重新发起，最多自动重试 5 次。网关记录用量和费用，浏览器根据回执推进对话。模型回放最多保留 24 小时、4 MiB，过期后仍保留同 ID 去重记录。

| 操作 | 登录态接口 |
| --- | --- |
| 读取能力与模型目录 | `GET /api/v1/workbench/chat/status`、`GET /api/v1/workbench/chat/models` |
| 提交或接回模型调用 | `POST/GET /api/v1/workbench/model-operations/{id}`、`GET …/{id}/events` |
| 取消或清理模型回放 | `POST …/{id}/cancel`、`DELETE …/{id}` |
| 搜索及查回 | `POST /api/v1/workbench/search`、`GET …/search/{id}` |
| 网页读取及查回 | `POST /api/v1/workbench/read`、`GET …/read/{id}` |

搜索是可供其他 API 客户端使用的独立服务，公开接口为 `/v1/hahacode/search`。后台按每千次美元配置价格，由服务按成功搜索结算。网页读取使用独立回执、地址检查、限流和文本上限，无搜索费用。会话删除会请求清理模型回放、搜索词及搜索和网页正文，保留费用、用量和去重记录。工作台审计保留登录身份、操作路径和响应状态，使用统一的占位值替代模型、会话同步、搜索、网页读取和文件上传的请求体。

[托管 Key](../backend/internal/repository/api_key_workbench.go) · [管理员换组](../backend/internal/repository/setting_repo.go) · [模型操作入口](../backend/internal/handler/browser_model_operation_handler.go) · [浏览器模型传输](../frontend/src/workbench-native/modelTransport.ts) · [搜索 API](HAHACODE_SEARCH_API.md) · [网页登录态路由](../backend/internal/server/routes/user.go)

## 本地文件与账号同步

- 会话和检查点默认存于账号分区的 IndexedDB。文件内容优先用 OPFS，浏览器不支持或写入出错时使用 IndexedDB。文件版本有摘要、大小和父版本。删除会话时清理本地检查点、工具回执和无其他引用的文件版本。
- 每轮完成时，Worker 在同一个 IndexedDB 事务中提交最终检查点和待同步操作。打开会话时先显示本机历史，再按云端版本增量拉取。离线写入联网后按原操作 ID 补传。双端从同一历史同时续写时保留独立分支，删除标记阻止旧设备复活已删会话。
- 支持重放的 Responses 轮次保存有序模型消息、工具调用与对应结果。换浏览器时恢复最新可用的上下文和压缩位置。包含本机草稿或无法安全重放的内容时，Worker 以可见历史恢复。上游提示缓存命中由模型服务决定。
- 启用私有存储后，已发送附件和正式交付物进入「我的文件」。对话里始终引用当时的原始版本。新浏览器按需鉴权下载，核对大小与摘要，再作为新对话附件复用同一个云端对象。草稿留在本机，用户可从对话文件面板主动保存。文件同步完成以服务端确认的版本为准，临时失败可恢复补传。
- 删除对话默认释放它独有、未专门保存的文件。选择保留时，已上传的文件留在个人文件库。其他对话仍引用的版本继续可用。从文件库移除可保留对话引用，彻底删除会让引用失效并回收存储。旧记录复用现有对象键，正式交付物无需重新上传。
- HTML 原件可按原名下载，站内提供静态隔离预览和源码查看。文件预览 iframe 隔离登录态、脚本和外部资源。依赖脚本的交互可在下载原件后运行。
- 管理员通过「工作台 → 对话记录」查看账号的可见轮次和已有用量记录。读取会话受二次验证保护，并写入审计记录。
- Office Worker 通过 Pyodide 执行固定文档操作，直接复用 Word、Excel、PPT 的纯文档处理。运行时和格式依赖按需加载。固定样本涵盖中文 DOCX、XLSX、PPTX 的生成、定点修改和重读。完整 Excel 重算、打印级 Word 分页、大型文件与实体手机仍是独立验证范围。

[文件工作区](../frontend/src/workbench-native/workspace/index.ts) · [会话同步](../frontend/src/workbench-native/workspace/conversationSync.ts) · [云文件](../frontend/src/workbench-native/workspace/cloud.ts) · [Office Worker](../frontend/src/workbench-native/office/native-office.worker.ts) · [云文件预览](../frontend/src/components/workbench/chat/ResourcePreview.vue)

## 旧服务端 Agent 与发布

旧对话列表、运行入口及导入入口均已下线。浏览器打开工作区会清理标记为旧版导入的本地会话。旧 Worker 的接单、租约、工件和模型转发路由，以及远程打印转换入口已从路由树移除。旧办公节点管理页面与 API 处理器已移除，主应用停止节点探活和派发结果检查。旧办公节点配置与容器部署样例保留在旧部署资料中。

旧 Go 执行实现、SQL 迁移和部分清理代码仍在仓库。保留的历史搜索结算和去重记录支撑既有用量。旧文件清理通过共享存储服务处理，保留仍被引用的文件版本。云文件、可视配置和模型目录仍复用现有服务，浏览器会话同步和单次模型回执使用自己的表。物理删除历史表需要先核对结算引用、对象存储清理和镜像回滚兼容性。

应用镜像在开发机或 CI 构建并验收。生产主机负责备份、按摘要拉取和切换镜像、验证站点健康。切换后核对浏览器发起模型、搜索、会话同步、私有文件预览及旧路由返回 404。

[路由入口](../backend/internal/server/router.go) · [历史数据清理](../backend/internal/repository/office_conversation_delete.go) · [共享文件服务](../backend/internal/service/office_resources.go) · [镜像发布](../deploy/HAHACODE_RELEASE.md)
