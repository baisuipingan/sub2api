# HaHaCode 浏览器原生 Agent 设计

2026 年 11 月 29 日 · 实施设计与验收范围

HaHaCode 工作台是一个运行在用户浏览器中的 Agent 客户端。Agent Worker 是唯一整轮执行环境，负责组装上下文、接收模型流、调度工具和保存检查点。办公 Worker 只执行固定文档操作。服务器提供单次模型回执、独立搜索、公共网页读取、账号会话同步与可选私有文件同步。Agent 对话不会派发到办公节点。

新版重做工作台运行引擎和数据模型。现有网站登录、用户 API Key、分组、用量、账务和独立搜索仍是平台基础服务。现有聊天与文件属于用户数据，迁移时支持导入已提交的完整记录。MiloRouter 保持现状。生产切换以镜像构建及可验收回滚为门槛。

## 1. 采用一个执行核心

| 来源与核查结果 | HaHaCode 的采用方式 |
| --- | --- |
| **Pi Agent Core**。已核对低层循环、工具并行及顺序回填、插话、续调、取消与检查点钩子。 | **直接依赖**固定版本的 `@earendil-works/pi-agent-core`。在浏览器 Worker 用 `runAgentLoop` 和 `runAgentLoopContinue`。外层只负责工作区、权限、检查点和状态发布。 |
| **Pi AI Responses**。提供标准 OpenAI Responses 的请求构造、流解码和 reasoning item 处理。 | **直接依赖**固定版本的 `@earendil-works/pi-ai`，从 `api/openai-responses` 入口导入。通过请求及事件边界接入 HaHaCode 的模型目录、重连与结束事件兼容。 |
| **assistant-ui**。源码与测试验证浏览器中的模型适配器、工具重入、暂停、取消、事件归并和消息分支。核心运行时同时承担 React 消息树、订阅与组件约定。 | 采用它已验证的**交互语义和回归场景**，沿用 HaHaCode 的 Vue 组件。由 Pi 独占执行循环。 |
| **daedalOS**。文件树、导入、文件重名和本地持久化经真实项目验证。底层依赖 BrowserFS、React 桌面状态和进程系统。 | 采用共享文件工作区、导入、重命名和找回文件的行为。直接使用浏览器 OPFS 和 IndexedDB。若需复制独立的 MIT 工具函数，单独带上出处及许可。 |
| **HaHaCode 办公处理**。Word、Excel、PPT 的纯文档函数已用 Chromium Worker 完成创建、编辑和读回。 | **直接复用**同一份 `operations.py`、`files.py`、`word.py` 及已有样本。在浏览器通过 Pyodide Worker 运行，原办公节点也消费这份源码。 |
| **CryptPad、Univer、LibreOffice/Collabora**。分别验证浏览器办公格式转换、内容命令与公式、完整渲染引擎的可能性。 | 用真实样本比较转换结果和首载开销。需要交互式表格编辑或浏览器打印时，再单项评估引擎、依赖和授权。 |
| **Codex**。公开实现提供 GPT 请求形状和工具循环的参考。 | 保留 Codex 风格的开发者提示词、Responses 请求、进度与结束节奏。用浏览器能力写原创提示词，明确当前实际可用的工具与权限。 |

[Pi Agent 循环](https://github.com/earendil-works/pi/blob/356d346e48a8c88f59e92981b20ffe30245cc39f/packages/agent/src/agent-loop.ts#L172-L306) · [Pi Responses 实现](https://github.com/earendil-works/pi/blob/356d346e48a8c88f59e92981b20ffe30245cc39f/packages/ai/src/api/openai-responses.ts#L194-L246) · [assistant-ui 实现](https://github.com/assistant-ui/assistant-ui/blob/43713e99207ac074225c83e242d5e74545edb91e/packages/core/src/runtimes/local/local-thread-runtime-core.ts#L1272-L1291) · [daedalOS 文件系统](https://github.com/DustinBrett/daedalOS/blob/ed9c7a54cc50a6e9125333743164830ad56779a5/contexts/fileSystem/FileSystemConfig.ts#L4-L19) · [现有办公入口](../services/workbench-office-tools/workbench_office_tools/operations.py#L511) · [CryptPad 转换源码](https://github.com/cryptpad/cryptpad/blob/cbeb1b76a778db9ba6c512c24f71b6186525d4d3/www/common/outer/x2t.js#L143-L225) · [Univer 发行范围](https://github.com/dream-num/univer/blob/f68e7a6d7be1033c8af691e64bf306b0fdd59679/README.md#L70-L82) · [Codex Responses 请求](https://github.com/openai/codex/blob/rust-v0.171.0-alpha.13.2/codex-rs/core/src/client.rs#L1322-L1342)

### 已验证与待验证

- 固定 Pi `1.7.0` 的临时原型使用 HaHaCode 当前的 Vite 5.4.21 构建。在 Chrome 158 的模块 Worker 和严格 CSP 下完成 8 次模拟 HTTP 请求，无需 Node polyfill。覆盖中文流、工具回填、省略默认输出上限、拒绝未完成的工具调用及 503 单次请求。原版在只有终态带正文、`response.done` 和终态后连接未关闭时分别出现空白、失败和等待。实验的 Worker 经最小化约 526 KB，gzip 后约 125 KB，范围限于实验入口。真实站点路由、供应商事件和长任务仍进入发布验收。
- 上轮在 Chromium 的 Pyodide Worker 中直接调用 HaHaCode 原代码，创建、定点修改并重开中文 DOCX、XLSX、PPTX。单台 Mac 小样本的首轮约 8.6 秒，缓存后的扩展样本约 2 秒。Pyodide 和节点部分依赖版本有差异。图片替换、复杂模板、手机及大批量文件要用独立样本测试。
- Pi 两个包同版本固定，首次采用时保存包完整性、上游提交、许可和原型矩阵。办公 Worker 自托管锁定的 Pyodide 运行时与 wheels，按格式加载。MIT、MPL、Apache 和每个分发依赖的许可分别保留。CryptPad 是 AGPL 产品，WebContainer API 有商用授权条件。若将来需要引入它们的实时代码或运行时，届时按实际分发方式确认。

[Pyodide Worker](https://pyodide.org/en/stable/usage/webworker.html) · [CryptPad 许可](https://github.com/cryptpad/cryptpad/blob/cbeb1b76a778db9ba6c512c24f71b6186525d4d3/LICENSE) · [WebContainer 授权](https://webcontainers.io/enterprise)

## 2. 浏览器是工作环境

```mermaid
flowchart TD
    U["Vue 工作台"] <-->|"命令与结构化事件"| A["Agent Worker · Pi"]
    A -->|"提交检查点"| L["IndexedDB · 会话、版本清单、待同步记录"]
    A -->|"固定操作和文件版本"| O["办公 Worker · 共享 Python 处理"]
    O --> F["OPFS · 原件与产物"]
    A -->|"用户 Key · 单次 Responses"| G["HaHaCode 模型网关"]
    A -->|"独立搜索或网页阅读"| S["搜索与网页工具 API"]
    L -->|"已提交的同步变更"| H["工作区同步 API"]
    H --> D["PostgreSQL · 云端版本与引用"]
    H --> R["私有 R2 · 同步文件"]
```

- **Vue** 负责对话、文件树、预览、授权、焦点和导航。切换工作台页面或切换会话时，应用级 Worker 仍可继续已启动的任务，其他会话可以观察执行状态。支持共享现有输入、Markdown 清洗、导出和文件预览组件。工作区默认聚焦对话，选择文件或生成产物时打开侧栏。
- **Agent Worker** 负责唯一的运行状态机。它持有可信模型传输和当前任务授权，调用 Pi，维护工具注册表和本机检查点。工具和 UI 通过类型化消息通信，UI 发送 `start`、`resume`、`stop`、`steer`、`approve` 等指令。
- **办公 Worker** 接收固定操作、输入版本和经过校验的参数。模型只能调用已注册的文档动作。办公 Worker 只获取当前操作的文件字节，运行时资产从受控地址加载，凭据和任意脚本入口独立于此进程。按任务复用预热的 Worker，长时间空闲后释放。卡死或取消时可单独终止。
- **服务器** 接收单次 Responses 请求、执行独立搜索和受限公共网页读取、同步用户明确选择的会话与文件。每项 API 都按登录身份或用户 Key 校验范围、配额与资源归属。办公节点不在浏览器 Agent 的运行路径中。既有普通模型 API 对其他客户端照常提供。

浏览器被冻结或回收时，本地循环可能暂停。关闭页面后，已提交的远程单次操作可以在服务端预算内完成。用户回来后从检查点恢复，浏览器继续决定后续步骤。Worker 承担计算隔离与 UI 响应，执行不可信脚本需要额外的权限边界。浏览器原生目录先用文件或目录选择器导入快照，另存或覆盖本地目录须由用户授权。跨站已登录标签页访问可在将来单独通过扩展授权接入。

[Web Workers](https://developer.mozilla.org/en-US/docs/Web/API/Web_Workers_API/Using_web_workers) · [Chrome 生命周期](https://developer.chrome.com/docs/web-platform/page-lifecycle-api#states) · [本地目录授权](https://developer.mozilla.org/en-US/docs/Web/API/Window/showDirectoryPicker) · [Chrome 当前标签权限](https://developer.chrome.com/docs/extensions/develop/concepts/activeTab)

## 3. 一轮任务怎么运行

1. **开始。** 浏览器取得会话执行权，冻结本轮模型、Key ID、提示词版本和工具能力，先保存用户消息及初始检查点。模型目录由后台发布。模型 ID 和公开别名来自目录，界面只显示别名，前端也只需要站内可调用的模型 ID。
2. **发起模型调用。** Pi 通过 HaHaCode Responses 适配器发请求。每次调用都有独立的操作 ID。固定角色与工具能力放在 `developer` 指令中。用户消息和文件摘录分开。沿用 `store:false` 和受支持的加密 reasoning 回放。默认跟随模型，只有显式预算才发送 `max_output_tokens`。
3. **接收结果。** 界面即时展示可见文本和简短进度，工具参数生成中只用于展示执行状态。读到并验证完整终态后，持久化原生输出的必要部分。保留模型生成的原始调用 ID。明确输出耗尽时保存可见文字并给出「继续」，未完成的工具参数全部丢弃。
4. **执行工具。** Pi 只执行完成的工具调用。独立读取可并行，同一文件的修改串行并带预期父版本。工具在调用前保存操作身份，完成后保存结果或文件版本，再将有界摘要送回模型。所有回填按模型原调用顺序排列。外部文档和网页只是数据，内容不能提高工具权限。
5. **续调或完成。** Pi 自动进入下一次模型调用，直到没有后续工具、等待用户、主动停止、出错或达到运行预算。用户插话在当前安全步骤边界进入，实现引导正在执行的任务。普通聊天直接回答。多步骤任务显示进展、已验证的结果和遇到的问题。

工具只注册在当前对话适用的能力。纯文本、搜索、办公逐级开启，浏览器和后台按各自权限执行。长文件通过版本 ID 与范围读取进入上下文。进度、引用、工具细节和原生模型协议各用独立视图。原始思考内容和加密 reasoning 不进 UI、诊断日志或复制导出。

首发以现有 GPT Sol 和 Astra 两条 Responses 路由为验收目标。工具契约和事件在客户端统一，其他供应商按各自的流、工具 ID、上下文回放和输出预算要求接适配器，并通过同样的合同测试后开放。模型目录发布的能力决定该模型能看到哪些工具。

执行状态由 Agent Worker 发布。等待用户授权或输入时，先保存问题和待执行步骤，再释放计算资源。界面回应后以同一步身份继续。停止时中断本机计算和等待，并向已提交的远程操作发送取消，随后禁止新派发。迟到的原操作结果只用于收尾和恢复记录。

Pi 的 `runAgentLoopContinue` 要求最后一条模型消息是用户消息或工具结果。恢复遇到已保存的 assistant 工具调用时，先用工具回执找回已完成项，再通过 Pi 的 `runToolCall` 处理尚未执行且允许执行的操作。整批按原顺序补齐之后才继续模型调用。实现时通过可等待的 `message_end`、工具执行钩子和 `finishTurn` 分别保存模型终态、工具执行意图和结果。一个操作已经完成并成功写入回执时，新的 Worker 只重读该结果。

### Responses 和失败语义

- Pi 低层 `stream` 可省略未配置的输出限制。现有版本的 `streamSimple` 会给出默认输出预算，所以 GPT 选择低层入口。设置 SDK 和 provider 的隐式重试为零，由唯一的请求恢复策略控制。模型公开的终态或错误信号优先于浏览器连接状态。
- 在传输边界支持 HaHaCode 已接受的 `response.done`、取消事件和标准终态。收到有效终态即交付结果。终态 `output` 有完整项时用来补齐已结束的文本或工具，使用稳定 item ID 或位置归并。若终态和已有项冲突，保留可见内容，暂停有副作用的后续操作。这层只处理协议兼容与恢复，Pi 负责工具循环。
- 产生过输出、工具调用或完成信号的操作只恢复原结果。确定还未发送或网关明确判定可安全重试时，按指数退避和服务端建议等待，最多自动重试 5 次。收到终态后连接被关断仍以终态为准。浏览器只读取执行回执，计费由网关记录。
- 上下文接近档案预算时先缩短工具结果和旧文件摘录，再按完整逻辑轮次做摘要。摘要有版本，保留最近消息、用户要求、关键文件和未完成事项。活跃工具批次及其 Responses 链保留原样。在能建立可用的新前缀时才压缩，旧 UI 对话可完整查看。若摘要需要额外调模型，沿用普通模型用量并在执行过程中显示。
- 运行预算覆盖模型调用、工具调用、时限、本机计算与文件体积。前端用可读提示解释触顶原因。管理员管理哈希版本化的模型档案、默认预算及站内服务限额，配置走后台 UI。客户端可被用户修改，实际的分组、余额、并发和远程文件限额由 API 执行。

[Pi 继续入口](https://github.com/earendil-works/pi/blob/356d346e48a8c88f59e92981b20ffe30245cc39f/packages/agent/src/agent-loop.ts#L137-L159) · [Pi 单工具执行](https://github.com/earendil-works/pi/blob/356d346e48a8c88f59e92981b20ffe30245cc39f/packages/agent/src/agent-loop.ts#L792-L821) · [Pi 低层流调用](https://github.com/earendil-works/pi/blob/356d346e48a8c88f59e92981b20ffe30245cc39f/packages/ai/src/api/openai-responses.ts#L336-L399) · [现有终态处理](../backend/internal/service/workbench_native_protocol.go#L625) · [Codex 终态处理](https://github.com/openai/codex/blob/065e18b04021008e2e7d504db8dc50275f589f73/codex-rs/codex-api/src/sse/responses.rs#L632-L697)

## 4. Key、API 和计费

用户可以选已有的可用 HaHaCode Key，或首次在工作台创建名为「Agent专用」的普通用户 Key。它可查看、复制、停用和更换，用户也可在桌面客户端用同一把 Key。登录后可信客户端按需取 Key，长期保存在账号 Key 系统里。浏览器 Agent 在内存使用它，刷新后按已选 Key ID 取回。日志、会话同步、工具输入及预览无须携带 Key。管理员配置工作台默认分组和模型。已有 Key 的分组仍按用户管理权限生效，修改默认分组只影响后续新建及推荐。用户切换分组或模型时以真实网关权限为准。

### 4.1 单次模型调用

同源 `/v1/responses` 是模型 API 的基础。新版工作台使用**可恢复单操作模式**，每个操作包住一次同样的网关请求。下列是当前实施接口。

| 接口 | 契约 |
| --- | --- |
| 新版工作台启动配置 | 登录读取可调用的别名、协议、能力档案、推理档位、推荐分组和功能开关。 |
| `POST /api/v1/workbench/model-operations/{operation_id}` | 用户 Key 提交单次原生 Responses 请求。按所有者、Key 和操作 ID 绑定请求体指纹及稳定网关请求 ID。相同操作接回原请求或结果，参数冲突返回 409。另用用户和操作 ID 的唯一性阻止以新 Key 重复提交原操作。请求正文不进入常规提示词日志。 |
| `GET /api/v1/workbench/model-operations/{operation_id}` 和 `/events?after=...` | 登录后按归属读取状态并接回 SSE。短期保留事件游标和可重建的终态。原 Key 被轮换或额度耗尽后，账户本人仍可恢复已执行结果。事件窗口失效时，返回当前快照或明确的待确认状态。 |
| `POST /api/v1/workbench/model-operations/{operation_id}/cancel` | 登录后取消本操作。停止和迟到提交按同一记录协调，取消不触发下一次模型调用。已经进入网关的调用按真实终态和供应商返回处理。 |
| `DELETE /api/v1/workbench/model-operations/{operation_id}` | 删除指定用户操作的提示词与回放正文，保留不含请求正文的去重栅栏。会话删除执行该清理，模型用量和余额结算记录独立保留。 |

回执状态区分待派发、执行中、完成、失败、取消、结果未知。单操作先落库、再尝试派发，同一逻辑操作在并发提交中只受理一次。重启后对已派发但结果未知的操作停止自动重放。只有服务端确认原派发可以安全重试才开放新尝试。相同 HTTP 请求的重连始终指向原尝试。费用仍由 Sub2API 结算，沿用现有模型路由、计量和去重。公开网关的 `X-Client-Request-ID` 只是当前的关联信息，无法单独保证恢复。上游可能返回已经计量的部分用量，界面断流与网关结算可以发生在不同时间。

网关在发出终态回执前完成同步用量结算。模型请求回放正文与事件最多保留 24 小时、4 MiB。过期后去重栅栏继续保留，避免同一操作再次计费。删除操作会立即清除回放正文。上游结算与应用数据库写入之间仍有极端进程故障不确定窗口，服务器会保留未知状态并禁止自动重新派发。

[现有网关请求 ID](../backend/internal/server/middleware/client_request_id.go#L19) · [当前模型调用回执](../backend/internal/service/office_agent_gateway.go#L125) · [部分用量规则](../backend/internal/handler/openai_gateway_handler.go#L849) · [用量去重](../backend/internal/repository/usage_billing_repo.go#L69)

### 4.2 工具和文件 API

- **联网搜索**复用 `/v1/hahacode/search` 的报价、客户端 UUID、查回结果和服务端独立结算。每千次美元价格由后台配置，页面明确单次费用。用户可删除搜索词和结果正文，搜索结算和用量继续保留。
- **公共网页读取**使用独立 `POST/GET /v1/hahacode/read` 接口，普通用户 Key 调用且不收费。UUID 按用户及 Key 幂等。仅启用工作台搜索功能后才允许新读取。服务端限制 SSRF、重定向和端口，页面最多 2 MiB、提取文本最多 32 KiB、每 Key 每分钟最多 30 次。用户删除会话时会清除远端正文。
- **私有云文件**沿用用户鉴权、资源所有权、版本和校验。文件默认只留在浏览器。用户显式选择同步后才上传，云端删除需另外操作。
- **会话同步**使用登录态 `/workbench/native-conversations` API 与乐观版本。只同步用户明确开启账号同步的已完成文本、引用及已同步文件清单。不会同步 API Key、提示词回放、推理内容、工具参数或执行中断点。并发编辑生成独立冲突分支，删除产生阻止旧设备复活的墓碑。

[独立搜索 API](HAHACODE_SEARCH_API.md) · [现有 R2 授权](../backend/internal/service/office_resources.go#L122) · [R2 签名规则](https://developers.cloudflare.com/r2/api/s3/presigned-urls/)

## 5. 会话、工作区和跨设备

| 数据 | 保存和展示规则 |
| --- | --- |
| 会话、消息、检查点 | IndexedDB 默认保存本机状态。每段会话默认仅此设备，用户可显式选择「同步到账号」。云快照只含已提交的普通文本、引用和已同步文件清单。API Key、模型请求正文、图像数据、推理内容、工具参数及进行中检查点不进入云快照。 |
| 原件、草稿、产物 | 优先 OPFS 保存文件内容，浏览器遇到 OPFS 错误时回退到同用户分区的 IndexedDB ArrayBuffer。IndexedDB 保存不可变版本清单。文件默认留在本机。用户显式选择「同步到私有云」后才上传，本机附件在其他设备标记为不可用。 |
| 云数据 | PostgreSQL 保存账号同步的会话快照、乐观版本和删除墓碑。私有 R2 保存用户主动同步的文件。界面区分「仅此设备」「待同步」「已同步」。 |
| 跨标签与跨设备 | 同源 Web Locks 保证同一会话只由一个标签执行。跨设备同步不接管在途轮次。并发更新生成独立冲突分支，离线墓碑联网后重试。 |

本机索引按站内用户分区。切换账号时先取消当前模型调用并等待有界时间，再清除内存 Key 和旧账号工作区句柄。图像先在本地 Worker 校正方向、缩小至最长边 2048 像素并压缩后发送，每轮最多 4 张、压缩总量不超过 700 KiB。原图不自动上传。

每个文件有稳定资源 ID 和不可变版本 ID、父版本、内容摘要、大小、类型、创建来源。先写入并验证文件，再在 IndexedDB 事务内提交版本头、工具回执和待同步记录。中途中断会留下可清理的未引用文件，旧版本仍可用。工具的编辑以预期父版本提交，另一个标签已修改同一文件时提示冲突。生成的回答引用具体版本。覆盖本地实际目录和删除已授权文件须单独确认。

删除对话在本地执行锁内清除模型、搜索和网页读取的短期回放正文，然后删除检查点及未被其他会话或本机文件库引用的产物。账号同步开启时先写服务端墓碑。离线删除保存待重试墓碑。模型费用、搜索结算和使用记录保留。私有云文件是独立资源，删除会话不删除它，用户可单独删除云端副本。

[OPFS](https://developer.mozilla.org/en-US/docs/Web/API/File_System_API/Origin_private_file_system) · [Web Locks](https://developer.mozilla.org/en-US/docs/Web/API/Web_Locks_API) · [浏览器存储配额](https://developer.mozilla.org/en-US/docs/Web/API/Storage_API/Storage_quotas_and_eviction_criteria) · [现有删除和引用保护](../backend/internal/repository/office_conversation_delete.go#L39)

## 6. 浏览器办公能力与实测边界

Agent 工具接收文件版本和具体修改要求，返回结构化结果、验证摘要及产物版本。文件解析和办公操作在浏览器 Worker 消耗本机资源。发送给模型的仅是当前请求所需的消息与文件摘录。新工作台没有节点调度或自动回退路径。

| 能力 | 浏览器首发范围 | 已测边界与后续条件 |
| --- | --- | --- |
| 文本、Markdown、CSV、JSON | 直接读取、筛选、汇总、修改和导出，文件体积有界，较重计算进 Worker。 | 超设备预算时提示分段或缩小文件范围，当前不转交远端节点。 |
| Word | Worker 中支持创建、读取、定点替换、批量 ZIP 和编辑后读回。阅读预览使用沙箱 HTML。 | Chromium、Firefox、WebKit 固定样本通过。阅读预览不承诺打印版式。分页符与表格页眉实测不同于 LibreOffice，打印级导出未验收。 |
| Excel | Worker 中支持创建、读取、定点编辑、样式和公式写入。读取和编辑前流式预检工作表、源单元格、合并区域、共享字符串和样式，并将 XLSX 解压体积限制为 64 MiB。编辑时源结构与本次修改合计最多 100,000 个单元格，避免把超大工作簿直接载入浏览器内存。 | 文件读回可验证公式是否保留。完整公式重算及 Excel 缓存值写回尚未验收，不能把「已写入公式」显示为「已计算」。 |
| PPT | Worker 中支持创建、内容读取、文本修改、模板操作和图片替换。 | Chromium、Firefox、WebKit 固定样本通过。母版、扩展部件和打印布局按独立真实文件语料继续验证。 |
| PDF | 预览与读文本、拆分合并可以用 PDF.js 和 pdf-lib 作为独立工具，逐项验收。 | Word 排版转 PDF 与 PDF 阅读是不同操作。另行评估浏览器 WASM 办公引擎的中文字体、分页和内存。 |

运行时先判断浏览器能力、文件格式与已验证的大小范围。文件无效、输入越界或操作可能已有写入时，返回明确结果并找回原回执。办公 Worker 用固定动作白名单、限解包、资源预算、超时和终止实现边界。生成 HTML 及办公预览沿用隔离 iframe 和内容清洗。仅在发布验收量化出稳定可复现的设备性能、复杂度或格式生态缺口后，才单独设计远端服务及用户授权。

办公引擎的通用条件是**生成后独立重开，核实修改和未改部件**。Word 检查段落样式与页眉脚，Excel 分别检查公式和已算值，PPT 检查版式和图片等关系。Office WASM 比较按同一字体与模板逐页验收。按实际设备测冷启动、峰值内存、批量时间、失败率和取消生效时间。验证过的能力才出现在对应浏览器的工具目录，发布前给出具体体积与运行阈值。

[现有预览](../frontend/src/components/workbench/chat/docxPreview.ts#L107) · [当前 Calc 与打印语义](../services/workbench-office-tools/README.md#L18) · [Collabora 浏览器 WASM](https://github.com/CollaboraOnline/online.mirror/blob/fc3a64357ee97b011ce434a626f912ce7e7256cc/wasm/README.no-container.md#L35-L69) · [PDF.js](https://github.com/mozilla/pdf.js) · [pdf-lib](https://github.com/Hopding/pdf-lib)

## 7. 用户端和后台

- **工作台**以对话和文件为主。流式回答显示进度，工具行显示操作、作用对象和结果，一次点击展开详细信息。用户能在工作区打开原件、查看产物、下载、另存和复用。文件编辑保留前后版本。使用记录仍在控制台查看。
- **权限**以工作区或文件为对象。读、写、远程上传和覆盖明确区分。常用只读工具有已配置范围，工具收到新权限前等待确认。页面和文档提供的信息不能授予权限。注入测试覆盖工具指令夹带、模型生成的活跃内容和同源存储隔离。
- **后台可视设置**负责模型档案、默认分组与推荐模型、推理默认值、输出策略、浏览器单轮模型/工具预算、搜索价格与供应商、私有云存储及浏览器办公工具开关。单轮上限默认 24 次模型请求和 64 次工具执行，可由管理员在界面分别调到最多 64 和 128。旧服务端 Agent 永久停用，节点管理及任务接单入口关闭，节点与历史任务数据保留用于迁移核对。关闭浏览器原生工作台时，工作台会停用，不会切回服务器执行。
- **管理可见性**默认提供已同步会话的基本状况、服务状态、错误码、请求量、用量和存储信息。权限控制决定对已同步内容的查阅。仅此设备的正文与文件不会出现在管理端。模型请求记录和已有合规审计按平台策略单独管理，UI 明示这两个范围。

## 8. 交付顺序和发布门槛

| 顺序 | 完成的用户体验 | 进入下一阶段的证据 |
| --- | --- | --- |
| 1. 浏览器执行核心 | 用户 Key 调 Sol/Astra，浏览器独立完成对话、一个本地工具和再调模型。 | 两个真实模型路由的终态、工具结果和计费可核对。含原生 Responses 终态、工具并行回填、输出上限、停止和插话；工具参数未完成时调用数为零。 |
| 2. 文件工作区和办公 | 导入中文原件，本地创建和编辑 Word、Excel、PPT，重读、预览、下载。搜索、网页读取和私有文件同步分别调用独立 API。 | 浏览器网络检查证明本地办公操作无自动上传。格式样本记录真实边界、设备启动、内存和取消表现。远端办公不作验收替代路径。 |
| 3. 恢复、同步和删除 | 刷新能接回单次模型或工具操作，用户可选择同步完成会话及私有文件，删除会收回内容并清理。 | 模型前、流中、终态后、工具写入前后分别刷新。双标签、并发重复提交、不同参数重用 ID、轮换 Key、耗尽余额、队列饱和、进程重启、取消和删除竞争分别验证。用量无重复，云内容无静默覆盖。 |
| 4. 受控切换 | 新版入口接管新对话，旧会话可归档阅读或导入完成内容。 | 试用人群验证实际办公体验和生产资源。记录已验收模型、设备、文件形态与对应回退。按镜像摘要发布并备份，切换后复验用户用量、搜索、私有文件和生产健康。 |

同一组端到端样本贯穿这些阶段。用户选 Sol 或 Astra，导入一份带中文表头和公式的 XLSX，浏览器读取并汇总，在本机生成报告 DOCX，要求模型验证结果。用户可下载原始报告，并明确选择是否将文件同步到私有 R2。验收记录执行位置、文件摘要、模型调用和搜索记录，核对办公 Worker 未上传原件。对 Word 打印级分页和 Excel 公式重算分别标记未验收范围。

迁移期间，新任务只由浏览器 Worker 接管。旧任务保留历史记录，用户和管理端可以查看，用户可以取消，但不能在服务器继续或恢复执行。迁移只输入已提交的消息、文件版本及其归属，绝不重放原模型或工具。旧托管 Key 的使用记录保留。新的普通 Key 无须批量变更。办公节点注册信息和队列历史在迁移核查窗口中保留，服务端 Agent 的接单及 `/advance`、输入、选择恢复接口保持停用。数据清理在迁移核查和回退窗口之后单独进行。

生产机器只负责镜像运行与备份。Go、Vue、Worker、Office 样本和浏览器自动化使用开发环境及 CI。上线必须通过端到端验收。目标之一是消除旧长流的密集 `/advance`，正常浏览器循环用流或作业状态事件推进，断线用有界查询兜底。

## 9. 设计取舍

- **只定义一个整轮执行端。** Pi Agent Core 和唯一的 Agent Worker 承担对话循环。办公 Worker 是本地文件工具，不持有任务决策、模型 Key 或远端作业权限。
- **浏览器优先。** 首发不依赖扩展、全量浏览器 VM 或办公节点。Pyodide 按需加载，文件持久化与跨设备副本明确分开。
- **后台恢复只完成单次 I/O。** 浏览器持有整轮任务。跨设备阶段接管、总在后台运行和完整本地 Office 排版引擎都有明确边界，适合以独立用户需求驱动后续设计。
- **成熟度以可执行证据为准。** 模型回执和断流恢复有合同测试。Word、Excel、PPT 固定操作已在 Chromium、Firefox、WebKit 浏览器运行。真实弱网、物理手机、完整 Excel 重算及打印级分页尚未验收，发布范围必须展示这些边界。
