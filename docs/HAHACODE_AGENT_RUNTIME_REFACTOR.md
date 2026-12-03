# HaHaCode 浏览器原生 Agent 重构方案

2026 年 12 月 2 日 · 调研与设计 · 对照 HaHaCode `ef00fc194`、Pi `v1.7.0`、Codex `a3bca8a1`

**HaHaCode 在浏览器中运行 Pi，用 Codex 的产品流程组织任务、审批、差异、恢复与协作。** Pi 负责模型与工具循环、扩展生命周期和可移植的代码执行。HaHaCode 提供浏览器宿主、文件与权限、工作台界面、账号同步和 Sub2API 接入。每项能力按完整任务验收，包括执行、结果核查、停止、恢复和交付。

## 1. 原生工具、技能、扩展和插件

目前「HTML 交付」「工作簿交付」显示为技能，因为目录把两段提示文案封装在两个内置插件里。HTML 和表格的实际读写已经由浏览器原生工具提供。插件还附带批量读文件权限，HTML 条目另有一个核查钩子。这个划分把默认能力、质量检查和可选提示混在了同一个入口。 [现有目录](../frontend/src/workbench-native/extensions/catalog.ts#L14) · [工具注册](../frontend/src/workbench-native/agent.worker.ts#L335) · [文本与交付](../frontend/src/workbench-native/tools.ts#L280) · [办公工具](../frontend/src/workbench-native/office/tools.ts#L39)

| 概念 | 产品里的位置 | 例子 |
| --- | --- | --- |
| 原生工具 | 默认可用，按任务和模型能力挂载，由宿主统一授权 | 文件树、搜索、阅读、补丁、HTML、Word、Excel、PPT、交付、计划、代码执行。联网沿用工作台开关和独立计费。 |
| 技能 Skills | 左侧「技能」页管理，输入框可显式选用，Agent 也可按描述匹配 | 一个标准 `SKILL.md` 加可选资料、脚本和模板。例如按公司标准制作月度营收分析。先读说明，再读取任务需要的资料。 |
| 扩展 Pi Extensions | 软件运行层，可把工具、命令和钩子注册进 Pi | 给工具补上特定文件解析器，或在工具完成后校验输出。扩展通过受限宿主接口使用能力。 |
| 插件 Plugins | 可安装和更新的发行单元，后续有独立菜单页 | 同时带扩展、技能与连接器声明。预装插件由发行版管理，第三方插件进入兼容性和权限审查。 |
| 连接器 | 管理某个外部服务的登录、权限和断开 | GitHub 等远程服务。插件安装、连接器登录、允许本次动作是三个独立决定。 |

P0 移除上述两张内置技能卡，把必要提示和格式校验移入原生工具，批量读并入工作区的只读能力。带有旧技能标记的历史条目仍可阅读。真实导入的技能按来源、版本和目录保留。技能本身只给指令，脚本执行仍走文件权限和隔离环境。 [Agent Skills 规范](https://agentskills.io/specification) · [Pi Skills](https://github.com/earendil-works/pi/blob/v1.7.0/packages/coding-agent/docs/skills.md) · [Pi Extensions](https://github.com/earendil-works/pi/blob/v1.7.0/packages/coding-agent/docs/extensions.md)

## 2. 源码调研与重构范围

- **Codex 的核心借鉴是协议和结果语义。** App Server 用 Thread、Turn、Item 让界面和执行端共享稳定身份。插话绑定目标轮次，停止能收束审批，计划与文件差异有明确事件。历史可分页、分支和撤回。会话撤回与文件恢复是独立操作。子 Agent 有自己的线程、上下文、工具、结果和运行状态。 [Codex App Server](https://github.com/openai/codex/blob/a3bca8a1b5f78c745e5a68c78b0aaabf493bea41/codex-rs/app-server/README.md) · [轮次协议](https://github.com/openai/codex/blob/a3bca8a1b5f78c745e5a68c78b0aaabf493bea41/codex-rs/app-server-protocol/src/protocol/v2/turn.rs) · [子 Agent 控制](https://github.com/openai/codex/blob/a3bca8a1b5f78c745e5a68c78b0aaabf493bea41/codex-rs/core/src/agent/api.rs)
- **Pi 已经在现有浏览器 Worker 里实际运行。** 锁定的 `pi-agent-core`、`pi-ai` 和 `pi-schema` 为 1.7.0。项目调用了 `runAgentLoopContinue`、`runToolCall` 及模型流解析。缺口主要在 Worker 宿主把恢复、事件、权限和扩展混在一起，及工具能力的深度。Pi 的 Coding Agent SDK 依赖 Node 文件系统、动态加载等宿主能力，适合移植其会话和扩展流程。Pi 的 `codemode/portable` 用 QuickJS WASM，已在独立 Chromium module Worker 原型中验证注入工具可用、浏览器网络与存储 API 不直接暴露、死循环可中止。该原型还需要 HaHaCode 的权限代理、生产 CSP 和实际浏览器矩阵验收。 [项目依赖](../frontend/package.json#L21) · [现有循环](../frontend/src/workbench-native/agent.worker.ts#L767) · [Pi Agent Core](https://github.com/earendil-works/pi/blob/v1.7.0/packages/agent/README.md) · [Pi Code Mode](https://github.com/earendil-works/pi/blob/v1.7.0/packages/codemode/src/portable.ts)
- **现有文件与云同步已有可用底座。** 现有工作区使用 OPFS、IndexedDB 降级、文件版本与哈希、本机目录授权、同步队列、会话分支及逐轮云端版本。运行记录目前保留最近 128 个关键事件。办公 Worker 可创建、编辑和回读三种 Office 格式，工作簿已支持原生柱状图和折线图，公式由办公软件重算。HTML 有原件、静态预览和专用贪吃蛇播放。通用运行、可重复的产物验证、完整事件回放、真正的子 Agent 和跨设备运行接管，都需要各自验收。 [工作区](../frontend/src/workbench-native/workspace/index.ts) · [运行记录](../frontend/src/workbench-native/runJournal.ts#L3) · [办公验收样本](../frontend/tooling/office-smoke/README.md) · [HTML 预览](../frontend/src/components/workbench/chat/HtmlPreview.vue)

本方案承接上一版的浏览器循环、Responses、原操作回执和本地优先同步。新增实施边界包括统一工具和扩展宿主、可执行浏览器能力、版本差异与恢复、兼容 Pi 生态、MCP 工具、真实子 Agent 和持久目标。每个新模块接替现有入口后收口旧逻辑。Pi 的依赖判断以正式 `v1.7.0` 为准，旧方案中的 stateless MCP 参考提交晚于该版本。 [上一版方案](./HAHACODE_AGENT_CODEX_PLAN.md) · [Pi 发布标签](https://github.com/earendil-works/pi/releases/tag/v1.7.0) · [后续 MCP 变更](https://github.com/earendil-works/pi/commit/356d346e48a8c88f59e92981b20ffe30245cc39f)

## 3. Codex 模块对应的浏览器实现

| Codex 能力 | HaHaCode 实现 | Pi 复用 |
| --- | --- | --- |
| Core、Protocol、Tools | 活动任务、插话、取消、计划、权限、工具执行和稳定事件。产品轮次内可有多次模型迭代。 | 直接用 Pi loop、模型和工具事件、steering、lifecycle。宿主处理任务状态和回执。 |
| App Server、TUI、CLI、SDK | 版本化 Worker 消息契约。Vue 和本机独立入口共用。自动化测试用同一 TypeScript 客户端发命令与订阅。 | 将 Pi 事件映射到会话、轮次、动作。按需暴露给授权的浏览器扩展。 |
| Model Provider、Client、Login | 工作台统一 Responses。用户已登录后，浏览器以站内会话调用，网关在服务端使用该账号的「Agent专用」Key。模型按站内配置公开别名，由管理员控制分组。个人开发用本机代理。 | 用 Pi AI 处理请求与响应，项目宿主接管鉴权、操作回执、SSE 接回。 |
| exec、execpolicy、沙箱、审批 | 默认工作区、本机目录写回、JS/TS 执行、Office、PDF 与数据工具。按具体动作核准访问及外部写入。无人值守入口只接受已授权动作，遇到新审批时暂停。 | 复用 Pi Code Mode、工具契约和调用钩子。浏览器提供能力代理、隔离和差异提交。 |
| Thread Store、State、Rollout | IndexedDB 事件与索引、OPFS 文件内容、云端提交版本、可恢复快照和分页。 | 用 Pi 的会话树、分支摘要、上下文压缩语义，适配浏览器持久化。 |
| Skills、Plugins、Hooks | 标准技能、Pi 包导入、扩展注册 API、权限与升级。 | 复用 Pi 的技能格式、包资源结构和扩展 API 子集，移植可纯 JS/WASM 执行的代码。 |
| MCP、Connectors | 在现有资源读取上增加工具发现、调用、授权与外部回执。 | 按浏览器与协议实测接 Pi HTTP transport，有限连接服务承担浏览器连接不了的部分。 |
| Code Mode | 默认的可组合代码工具。模型用脚本串联经授权的工具，支持结构化输入、日志和可见文件变更。 | 直接用 `pi-codemode/portable` 与 QuickJS WASM，独立执行上下文。 |
| Agents、Goals | 子 Agent 有独立 Pi 会话、模型请求和上下文，目标跨轮保存，并能停止、继续和查看结果。 | 用独立 Pi Agent 实例，借鉴 Pi 扩展的子会话、日志、重放，宿主处理资源隔离与调度。 |
| Config、Features、OTel | 工作台设置可视化、模型与预算档案、运行诊断、分项耗时、按能力启用发布。 | 采集 Pi 事件与模型 usage，关联网关与同步事件。 |
| Exec Server、系统后台、系统级权限 | 通用终端、全盘访问和网页关闭后持续执行需要额外宿主。用户授权的标签页动作属于可选浏览器扩展。 | 有明确任务收益并经浏览器实测后，再评审专用执行宿主。 |

## 4. 浏览器运行时与用户交互

```mermaid
flowchart LR
    UI["Vue 工作台与本机独立入口"] <-->|命令、快照、动作事件| Host["可信 Agent Worker"]
    Host <-->|循环、工具、插话| Pi["Pi Agent Core"]
    Pi --> Model["Pi AI 与操作回执"]
    Model --> Gateway["Sub2API 模型网关"]
    Host --> Journal["IndexedDB 事件、快照、同步队列"]
    Journal --> Cloud["账号 API 与私有文件"]
    Pi --> Tools["权限、工具执行与提交"]
    Tools --> Files["OPFS 与用户授权目录"]
    Tools --> Sandbox["隔离的 Code Mode 与文档执行"]
    Tools --> Services["联网搜索与已授权连接器"]
```

**执行协议。** 一条 Thread 有历史和活动分支。用户每次发送开始一个 Turn。一次模型调用、一个工具、一个审批、一条计划或一次文件交付各有 Item，同一条目随事件更新。保留 `threadId`、`turnId`、`itemId`、`operationId`，模型迭代另有顺序。Worker 启动轮次时保存输入、命令 ID、模型档案、版本化工具清单和文件引用。UI 重发命令按原 ID 取确认。会话协议兼容相邻客户端版本，事件序号有缺口时从持久记录补读，高频文本增量丢失可从快照恢复。

以现有 `agent.worker.ts` 为迁移入口。Worker 接收打开、订阅、开始、补充、停止、审批、恢复等命令，调用独立的会话执行模块。Pi 适配模块只负责把 Agent 上下文、工具、生命周期和模型事件接进宿主。会话执行模块调用事件存储和工具调度，模型传输模块沿用当前操作回执。组件通过统一客户端取得状态，分支和历史也读取同一套事件投影。工具调度接收工具参数、上下文、权限和取消信号，向执行模块返回结果和持久化回执。按模块接替原路由，避免浏览器本机版和站内版发展出两套任务管理。 [当前 Worker](../frontend/src/workbench-native/agent.worker.ts) · [当前协议](../frontend/src/workbench-native/protocol.ts)

**调度与副作用。** Pi 负责下一次模型调用和工具循环，利用 `prepareRequest`、`beforeToolCall`、`afterToolCall`、`finishTurn` 接宿主。统一工具入口验证参数，按文件和外部作用域调度，先记意图，执行后记回执。只读批次可并行，向模型反馈时按原调用次序。副作用动作在工具参数校验及模型终态确认后派发。工作区提交与本地回执原子确认，外部操作按原 ID 查询状态。远端结果待确认时挂起后续有依赖的动作。恢复路径同样经过权限、预算和回执判断。

**插话、中断和审批。** 补充要求带目标轮次 ID，先保存，再在 Pi 安全边界接入。正在输出最终回答时收到的补充要求按实际接入位置展示。错过边界时保留草稿让用户作为下一轮发送。停止立即阻止下一个动作，断开本机等待并尝试取消远端。已落盘的结果继续可见。审批绑定账号、会话、轮次、动作、目标与版本，授权期间版本变化则重新确认。任务结束、授权撤销、退出账号时同步撤掉未完成审批。 [Codex 插话测试](https://github.com/openai/codex/blob/a3bca8a1b5f78c745e5a68c78b0aaabf493bea41/codex-rs/app-server/tests/suite/v2/turn_steer.rs) · [中断测试](https://github.com/openai/codex/blob/a3bca8a1b5f78c745e5a68c78b0aaabf493bea41/codex-rs/app-server/tests/suite/v2/turn_interrupt.rs)

**时间线。** 收起时显示真实动作和对象，例如「搜索了 3 个来源」「修改了 index.html 的 2 处」「生成了 销售汇总.xlsx」。展开看工具名、简要输入、受影响文件、差异、结果和耗时。模型生成工具参数、等待审批、浏览器实际执行、格式校验、上传分别计时。38 秒收到完整参数、0.2 秒写入和 1 秒上传，应在记录中对应这三个实测时钟。断流接回同一 Item。Agent 主动再次执行时增加一条实际动作，提供区分重复显示、回放和真实重做的依据。计划、差异、交付和子任务支持独立查看，从实时和历史入口看到同一份状态。 [Codex 条目结构](https://github.com/openai/codex/blob/a3bca8a1b5f78c745e5a68c78b0aaabf493bea41/codex-rs/app-server-protocol/src/protocol/v2/item.rs#L322-L498)

**系统提示词。** 用 Codex 的任务流程作验收依据，将默认指令限定为理解当前任务、选择动作、核对结果和交付。工具各自声明输入、结果、权限、失败和续接条件。多步骤任务才展开计划，已确认的用户需求随插话接入。模型能力由模型档案决定，GPT 和兼容模型沿用相同产品语义。权限、预算、写入和交付校验由程序执行。办公格式的细节随工具挂载，专业流程由技能按需加入。

任务模型和可用工具取站内可视配置，默认值由管理员设定，用户可以查看本轮可用能力和触及的限制。模型的上下文、输出、工具与推理档由路由档案声明。子任务并发和持久目标另有账号预算，单次 SSE 重连和新请求重试单独统计。工作台设置只作用于工作台发起的任务。

## 5. 模型、恢复、上下文与账号同步

| 问题 | 实施决定 |
| --- | --- |
| GPT 与 DeepSeek | 工作台维持统一 Responses。复用 Sub2API 在出站前的协议选择和既有 Chat Completions 流转换。用工具调用、原 `call_id`、并行工具回填、续调、终态和用量做完整验收。能力缺口在工作台模型配置中显示，避免用用户的付费请求试探另一种协议。 |
| 原流断开 | 按原操作 ID 和游标重连或查终态。新模型操作只处理明确可安全重试的失败。当前实现配有 5 次安全新调用重试和 8 次流重连。重构按用户此前的 5 次要求，将安全重发和一次断流内的连续重连分别限制为 5 次，再以真实长流和回执回放验收。整体恢复还有截止时间。Codex 当前默认 4 次 HTTP 重试、5 次流重连。 |
| 操作可能完成或计费 | 原回执优先。流已经送出语义结果、回执显示完成或状态仍不明确时，避免自动新发。每个模型步骤有独立合法用量，浏览器不另设余额账本。搜索继续走独立成功查询计费和回执。 |
| 上下文和缓存 | 把完整历史、Pi 活动分支及本轮模型输入分开。稳定排列系统指令、插件槽位和文件引用。按模型实际预算压缩完成的旧轮次，保留任务目标、近端工具链、承诺与关键文件版本。在云端同步可恢复的上下文锚点，换设备重建同等前缀。记录缓存读取与失效原因，命中率取决于供应商、所用路由和时效。 |
| 刷新、离线、存储回收 | 本机快照和关键动作事件恢复到安全边界，未完成远端动作查询原回执。每次轮次结束即排队上传已完成对话和正式交付。每次进入会话先查云版本，缺的历史和成果按需拉取。仅本地的过程文件与草稿可在原浏览器恢复，设备清除浏览器数据时随本地数据丢失。 |
| 双标签和双设备 | Web Locks 协调同源多个标签。云端已有会话版本及冲突分支。第一阶段允许各自续聊并保留分支。未完成运行接管单独立项，需要服务端租约与递增代号，并在模型、搜索和外部副作用派发及最终提交时校验执行者。设备缺少本机文件或授权时，从最近已提交轮次续聊。 |
| 分支、撤回和删除 | 从指定轮次建立独立历史头及文件引用。恢复文件从文件差异创建新版本。删除会话后按引用清理该会话独占文件与回放，仍被其它对话或个人文件库引用的文件按用户可见的所有权管理。使用记录按 Sub2API 账务规则保留。 |

存储沿用不可变文件内容与 SHA-256。文件字节先暂存，IndexedDB 同一事务提交版本引用、工具动作和回执，孤立临时字节延迟回收。快照与从快照之后的事件可确定性重放。云端沿用有版本的会话增量与私有文件，附件只传必要的完成版本。管理员账号隔离、授权和审计沿用站内入口，诊断数据默认记录状态和时间。 [协议选路](../backend/internal/service/upstream_protocol_routing.go#L26) · [现有流转换](../backend/internal/service/openai_gateway_responses_chat_fallback.go#L208) · [现有传输](../frontend/src/workbench-native/modelTransport.ts#L74) · [现有会话同步](../frontend/src/workbench-native/workspace/conversationSync.ts) · [网关回执](../backend/internal/handler/browser_model_operation_handler.go#L222) · [搜索 API](./HAHACODE_SEARCH_API.md) · [Codex Provider](https://github.com/openai/codex/blob/a3bca8a1b5f78c745e5a68c78b0aaabf493bea41/codex-rs/model-provider-info/src/lib.rs) · [Pi 会话和压缩](https://github.com/earendil-works/pi/blob/v1.7.0/packages/coding-agent/docs/compaction.md)

## 6. 桌面工具在浏览器做到什么程度

| 工作 | 首批完整能力 | 后续按真实项目验证 |
| --- | --- | --- |
| 像 `rg`、`sed`、`apply_patch` 一样改文件 | 项目树、路径与内容搜索、有行号的范围读取、上下文补丁、基于版本的多文件工作区事务、统一差异、局部回读、当前版本与撤销。用户授权目录支持写回预览和逐文件确认。 | 流式索引大目录，跨文件替换。系统目录多文件改动出错时逐文件报告，提供补偿和恢复入口，原子性适用于浏览器工作区。 |
| 像终端一样运行和验证 | 用 Pi Code Mode 调用受授权的读写和数据工具。文件内容、标准输出、错误、退出状态、用时和实际变更均可查看。按需引入 `esbuild-wasm` 构建 JS/TS，搭配浏览器可跑的断言、格式检查与依赖白名单。 | 真实 Web 项目需要 npm/Git 时，优先验证浏览器内本地 Git、固定依赖、打包和测试。完整 Node/POSIX 宿主等性能、兼容性和许可实测均合格后再评审。 |
| 工作簿、文档、演示文稿 | 现有固定 Office 处理器增加结构校验、样式与图表保留、公式声明、修改回读、交付和跨浏览器查看。界面标明公式待办公软件计算和预览能力。 | 选真实模板做高频功能的专项验证。公式重算、打印级还原、大文件及 OCR 以代表性样本决定，优先验证浏览器库的质量和资源开销。 |
| 数据和 PDF | CSV、JSON、文本处理提供可复用脚本与可重放结果，增加 PDF 页范围读取、抽取与基础预览。 | 重型 Python、OCR、大数据转换先测浏览器内耗时和内存。只有明确超过移动端或浏览器门槛的工作才评估专用服务。 |
| HTML 交付 | 原件可创建、编辑、验证、回读、下载和云同步。新增通用交互预览时，执行脚本进入独立受限环境，由明确支持的 DOM、事件、绘图接口更新页面。验收多个不同的 HTML 产物，交互预览能力在交付详情可查。 | 有第三方网络、弹窗、跨站导航等要求时独立评审。普通带脚本的 iframe 能导航自身，独立来源与 iframe sandbox 仍需和资源、导航控制一起验收。 |
| 读网页或操作网站 | 搜索、公开正文、引用，用独立服务计费。MCP 和连接器提供用户授权的业务操作。 | 确有跨站交互任务时做可选扩展，限定用户主动授予的标签与会话，提供动作日志和撤销。 |

例如用户要求「在上传的三个网页文件里加入筛选功能并交付」。时间线依次记录列项目文件、定位过滤逻辑、读取两个片段、对两个指定版本应用补丁、编译与运行筛选断言、展示差异、交付三个文件。若编译失败，动作显示对应错误与文件位置，Agent 修正后重跑检查。若用户拒绝将变更写回授权目录，工作区的预览和下载仍可用。对同一任务检查最终页面能操作、断言通过、文件内容可回读、交付的版本在另一台设备可见。

大文件首创先测 Pi 的完整参数收集和现有写入路径。图表、表格和项目脚手架可由模板或本地执行器消费结构化输入，避免让模型逐字输出可程序生成的重复内容。已有文件走定点读取和补丁。新增文件确需分段时，分段写入带固定顺序和哈希的暂存对象，最终验证后发布一个完整版本。模型生成中断只恢复到已确认的段，交付校验优先返回机器可核查的结果及需要抽看的范围。工具性能验收分别比较输出 token、工具调用次数、实际处理耗时和端到端时间，选对样本有效的实现。

**执行边界。** 可信 Pi Worker 持有执行状态，语义隔离由能力代理和独立执行环境实现。普通 Worker 仍可访问网络和浏览器存储。给模型代码和第三方扩展时，默认只传选中文件版本或限定读取能力，开放经过检查的工具输入输出。脚本在 QuickJS/WASM 内执行，脚本结果由可信宿主校验，再提交文件。隔离代码和预览使用独立无站点凭证的执行来源，消息按来源、会话和调用身份校验，设置工作量、内存、输出和时限，并支持硬终止。固定 Office 处理器继续使用已验证的 Python 库，任意 Python 脚本另行验证 JS 互操作、网络、存储和中断边界。后台标签可能被冻结或回收，页面关闭后的体验从持久化和续跑入口保证。 [文件系统规范](https://fs.spec.whatwg.org/) · [Web Locks](https://w3c.github.io/web-locks/) · [Worker API](https://developer.mozilla.org/en-US/docs/Web/API/Web_Workers_API/Using_web_workers) · [WebAssembly 安全边界](https://webassembly.org/docs/security/) · [esbuild 浏览器接口](https://esbuild.github.io/api/#browser) · [Pyodide 中断](https://pyodide.org/en/stable/usage/keyboard-interrupts.html) · [Chrome activeTab](https://developer.chrome.com/docs/extensions/develop/concepts/activeTab)

**嵌套调用。** Code Mode 默认开放只读与工作区暂存写入。脚本里的每次工具调用有独立 Item、授权和回执，进入 Pi 的 `runToolCall` 及宿主调度，并由宿主补齐事件。刷新或取消时逐项检查已完成效果。脚本只获得声明的工具集合，统一提交由可信宿主完成。连接器、本机目录写回和其他外部写操作逐项验证后接入。数据外发也按授权检查，例如搜索或只读 MCP 的参数可能含私有文件内容。HTML 预览和脚本工具各用独立执行实例及绑定身份的消息通道，验收资源请求、导航、权限和退出清理。 [Pi MCP Code Mode 示例](https://github.com/earendil-works/pi/tree/v1.7.0/packages/agent/examples/mcp-codemode)

工作区内对已提供文件的读写默认通过，前提是匹配账号、会话和文件版本。浏览器文件选择器授予目录范围，实际写回另显示差异。连接器权限按身份、服务和工具登记，外部写入按具体资源及预览确认。动作发现、计划、插件清单和授权相互独立。插件钩子可收紧任务约束，不能提升宿主权限。界面显示当前可用范围与撤销入口，相关操作留有审计记录。

## 7. Pi 扩展生态怎么接入

### 兼容策略

| 来源 | 首批支持 | 验收依据 |
| --- | --- | --- |
| Pi package 中的技能、提示模板、静态资料 | 从声明的目录导入，校验清单、文件和固定版本。按来源显示技能，可按会话选择。 | 从真实 Pi package 导入一个标准技能及其参考文件，用一次任务证明按需加载。重复安装同版本结果一致。 |
| Pi 的工具、钩子和命令 API | 为审过的扩展提供 `registerTool`、`on`、`registerCommand` 的浏览器可移植子集。工具执行进 Pi 生命周期，配置和 UI 由宿主按声明渲染。 | 选真实扩展完成一次移植，比较原行为、工具定义、输出和错误。遇到缺失 API 可在安装前定位。 |
| 有 Node、VCS、终端和本地进程依赖的 Pi 扩展 | 逐项替换为等价宿主接口，保留该扩展可移植的功能。安装检查报告只能导入的技能、可以执行的模块、所缺能力。 | 同一清单可复核兼容性，权限增加必须重新授权。安装包脚本和浏览器外的执行需求经单独评审。 |

首批固定官方 `todo.ts` 做兼容验收样本。移植 TypeBox 工具验证、异步执行与进度、`session_start` 和 `session_tree` 的分支恢复，用工作台组件承载交互。另测 `tool_call` 拒绝、`tool_result` 的受限转换以及卸载时取消订阅。第三方工具拥有独立命名空间，宿主根据已支持的接口生成兼容报告。对 Pi 包的静态导入只提取声明的资源。 [Pi Todo 示例](https://github.com/earendil-works/pi/blob/v1.7.0/packages/coding-agent/examples/extensions/todo.ts) · [Pi 钩子契约](https://github.com/earendil-works/pi/blob/v1.7.0/packages/coding-agent/docs/extensions.md#handler-composition)

Pi 包锁定版本及内容摘要，插件卸载和授权撤销立刻阻止后续调用，历史保留已知的工具版本与回执。安装、启用、版本更新、权限变动和连接器登录各自有状态。首批由 HaHaCode 审核并发布可复用扩展，再考虑开放用户安装可执行包。允许插件声明工具、格式检查、钩子和受控 UI 区块。下载的扩展进入隔离域执行，宿主在打包激活前核对依赖、许可和声明权限。生命周期钩子有执行时限、明确失败策略和审计记录。钩子权限由宿主约束，例如核查钩子只拿到本次输出摘要和被授予的文件版本。 [Pi Packages](https://github.com/earendil-works/pi/blob/v1.7.0/packages/coding-agent/docs/packages.md) · [Pi Extensions](https://github.com/earendil-works/pi/blob/v1.7.0/packages/coding-agent/docs/extensions.md) · [Pi 插件目录](https://pi.dev/packages)

### 首批可复用项目

- **Pi Code Mode。** 已过独立 Chromium Worker 原型。将原生工作区、数据处理和工具路由接到 Pi 的可移植 SDK。沿用 Pi 脚本工具描述、类型和状态。可选将大量扩展工具按任务发现后暴露给脚本，避免每次把全部工具塞入模型上下文。 [Pi Code Mode](https://github.com/earendil-works/pi/blob/v1.7.0/packages/codemode/README.md)
- **Pi Web Access。** 优先评估移植 `formatSearchResultsAsAnswer` 和 `buildSearchErrorPlan` 的引用整理及取消诊断逻辑。工作台提供可验证的引用 URL、结构化结果及独立搜索和正文服务，沿用同一出站及计费入口。 [搜索结果格式化](https://github.com/nicobailon/pi-web-access/blob/4427fb2044adcd176ced091dc82ff787f3b039ff/search-answer-formatting.ts) · [搜索错误](https://github.com/nicobailon/pi-web-access/blob/4427fb2044adcd176ced091dc82ff787f3b039ff/render-search-error.ts)
- **Pi 自带 subagent 示例与 Pi Dynamic Workflows。** 使用前者的角色、结果和编排约定，移植后者的子任务历史裁剪和中断结算逻辑，验证状态结算与实际已提交动作能分别恢复。浏览器把 Node 子进程替换为独立 Pi 会话，文件修改通过版本分支及宿主合并。 [Pi Subagent](https://github.com/earendil-works/pi/blob/v1.7.0/packages/coding-agent/examples/extensions/subagent/index.ts) · [子任务历史裁剪](https://github.com/QuintinShaw/pi-dynamic-workflows/blob/4df9c3d25b28eb0bc995ac2e265dafb3190a00ff/src/agent-history.ts) · [中断结算](https://github.com/QuintinShaw/pi-dynamic-workflows/blob/4df9c3d25b28eb0bc995ac2e265dafb3190a00ff/src/run-agent-settlement.ts)
- **Pi MCP 与社区适配器。** 以锁定的 Pi 版本实现协议和工具调用，参考社区适配器动态发现和按需加载。现有只读 MCP 有可用的浏览器 OAuth 和资源读取路径。Pi 包根入口含 Node stdio 及本地 OAuth 依赖，应先验证浏览器可打包的 HTTP 子集，再决定是否抽出可移植入口或使用窄连接服务。 [Pi MCP 入口](https://github.com/earendil-works/pi/blob/v1.7.0/packages/mcp/src/index.ts) · [Pi MCP HTTP](https://github.com/earendil-works/pi/blob/v1.7.0/packages/mcp/src/transports/streamable-http.ts) · [Pi MCP Adapter](https://github.com/nicobailon/pi-mcp-adapter)

项目约定仍从已授权的工作区读取根目录及相关子目录的 `AGENTS.md`，根据实际目标路径注入。技能、项目约定、网页内容和连接器结果分别标记来源。来自外部的数据无法自行增加权限或改变授权范围。持久项目记忆优先采用可审阅的项目文件和可定位的上下文摘要。跨会话的个人记忆需要单独设计用户启用、查看、删除和同步，排在核心流程完成之后。

## 8. MCP、子 Agent 与目标

**MCP。** 用现有资源连接作为迁移起点，先完成 `initialize`、`tools/list`、带 SSE 终态的 `tools/call`、变更通知、取消和断线处理。工具定义及权限按连接版本登记，通过原生工具入口统一审批。首个连接同时验收只读查询与用户明确确认的测试写操作。浏览器能取用规范要求的响应头且目标支持 CORS 时走直连。需要处理受保护凭证或目标拒绝浏览器连接时，由窄连接服务处理 OAuth、凭证和调用，Agent 仍在浏览器。连接服务绑定账号、资源和目标服务，校验目标与重定向，限制出站访问，避免成为通用代理。先记录写入意图和确认范围。目标服务提供可查询回执或幂等键时，接回同一动作。否则把失联写入标成待确认。 [现有资源连接](../frontend/src/workbench-native/extensions/mcp.ts) · [MCP 传输](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports) · [MCP 授权](https://modelcontextprotocol.io/specification/2025-11-25/basic/authorization)

**子 Agent。** 父任务可启动明确角色的独立 Pi 会话，例如资料研究、项目检查和结果验证。给子任务只需的用户要求、文件与工具，单独记上下文、模型调用、预算和完成状态。父任务能观察、补充、等待、取消，分别处理成功与失败。初始并发数由设备和账号预算控制，先以两个只读子任务跑通。需要编辑时为子 Agent 分配私有文件版本，父 Agent 审阅差异后显式合并。多个 Agent 修改同一版本时进入冲突处理。初步只给父 Agent 启动子任务权限，保留后续按离线和移动端实测调整的空间。

**目标。** 目标跨多轮保存，包含交付要求、验收条件、状态、预算和最近验证证据。单轮计划服务于当次执行，可关联到一个目标。目标支持开始、暂停、继续、阻塞和完成，结果在工作台可见。暂停会阻止继续派发。关页后保留可恢复状态，重新打开时按明确的操作恢复。通过用量、验收证据和已完成子任务决定是否继续。开放跨设备运行接管前，验证云租约、边界快照、旧执行者回执以及授权重新获取。 [Codex 子 Agent](https://github.com/openai/codex/blob/a3bca8a1b5f78c745e5a68c78b0aaabf493bea41/codex-rs/core/src/agent/api.rs) · [Codex Goal 恢复测试](https://github.com/openai/codex/blob/a3bca8a1b5f78c745e5a68c78b0aaabf493bea41/codex-rs/app-server/tests/suite/v2/guardian_goal_tests.rs)

## 9. 实施顺序与交付门槛

整个项目继续在 HaHaCode 的独立 Agent 分支开发。沿用完整 Web Agent 和现成独立入口，接 HaHaCode Base URL 与本机配置的 API Key，凭证经本机代理使用。生产工作台使用各用户的「Agent专用」Key，分组由后台管理。两个入口共用 Pi Worker、工具、事件契约和组件。本机环境与生产的边界差异放在账号、模型网关和同步适配层。每阶段先做专项重放和浏览器用例，全面测试留到合并和生产发布前。 [本机适配入口](../frontend/tooling/standalone-agent-api.ts) · [部署说明](../deploy/HAHACODE_RELEASE.md)

| 阶段 | 要交付的变化 | 达到这些条件再推进 |
| --- | --- | --- |
| P0 · 核心和基线 | 整理 Worker 命令、事件和 Pi 宿主边界。把默认交付、批量核查和对应提示从两张技能卡迁回原生工具。建立故障重放与时钟基线。 | 同一浏览器完成无技能依赖的正常对话、生成 HTML、生成带图表的 XLSX。GPT 与 DeepSeek 各过一次真实调用、工具和续答。录制首开、长流、写入与同步耗时。 |
| P1 · 事件、恢复与工作区 | 使用版本化事件、快照和原回执收口运行状态，完成插话、取消、计划、差异、分支与云版本校验。 | 注入断流、掉电式刷新、审批冲突、同时续聊、换浏览器。界面能恢复相同最终状态，重放未重复触发已提交动作。 |
| P2 · 浏览器执行与产物 | 接 Pi Code Mode，完成项目搜索、打补丁、脚本、构建、预览、断言、差异和交付。办公工具深化结构校验。 | 同一个真实小项目能自行修改和验证。用两类 HTML 交互产物验证通用路径。编辑真实 XLSX 模板，检查公式与图表、回读并同步。停止进程和拒绝结果都能追溯。能隔离模型脚本与主站凭证。 |
| P3 · Skills 与 Pi 扩展 | 延用现有独立技能页，完善标准技能导入、可审阅的执行能力，以及经过审核的 Pi 扩展注册、插件安装和撤销。 | 导入并运行一个真实标准技能，用官方扩展验收工具、命令及分支恢复。记录所用版本、加载位置与工具回执。测试禁用、权限变更、版本更新和中途撤销。 |
| P4 · MCP 与连接器 | 让远端工具进入同一模型调度、权控、时间线和恢复，确定浏览器直连与窄服务分工。 | 只读工具、明确批准的写操作、凭证过期、取消、断网后的回执都过关。搜索仍可被非对话调用方独立使用及计费。 |
| P5 · 子 Agent 与目标 | 实现独立 Pi 会话、子任务界面、分支差异、预算与目标恢复。按接管需求验证云租约。 | 两个可追踪子 Agent 完成研究和验证，主 Agent 收结果并提交文件。另测取消一个子任务、失败重试、文件冲突、目标暂停和恢复。 |
| P6 · 整体验收与收口 | 覆盖浏览器、兼容、资源和发布。达到新入口运行与回滚条件后退役重叠代码。 | 开发机或 CI 出带摘要的镜像和验收记录。备份后小范围验证真实账号，确认搜索、计费、会话与云文件。生产机负责备份、拉镜像、切换和健康检查。 |

## 10. 贯穿全程的验收与发布

1. **真实项目。** 用独立入口完成三项可复用任务。一项上传多文件网页，要求定位、修改、构建、运行断言、预览和交付。一项编辑带图表与公式的 Excel 模板，进行回读并换浏览器查看同一版本。一项先搜索并给引用，再由两个独立 Pi 子任务分工核验，记录每次实际模型调用、费用来源和结果出处。每条验收记录关联输入样本、模型、浏览器、操作记录与交付哈希。
2. **长响应与恢复。** 用约 1.5 万条 SSE 和约 19 KB HTML 构造长流样本，覆盖中文、多段工具参数和重新连接。在提交前、服务已接收、模型终态已写、文件已写、云回执丢失等位置断开。Code Mode 内第二个子动作后刷新，前一个已完成动作只确认一次。真实 GPT、DeepSeek 验收完整工具接续、推理隐私、取消和终态，核对实际请求计数及网关用量。
3. **权限和同步。** 含不同账号、不同会话、工作区与本机目录、多个标签、旧客户端和新客户端。测试授权撤销、文件版本竞争、插件升级、归档路径和超额资源，确认宿主只提交获准变更。测试模型代码、HTML 预览和连接器只能访问授予的能力。受限测试使用无凭据的样本。
4. **性能。** 按首开、执行环境冷启动和暖启动分别记录端到端 p50/p95，同时记录首段模型输出、参数流、文件执行与同步分段耗时。覆盖 Chromium、Firefox、Safari 和代表性移动设备。普通问答首开不下载 Office、Code Mode WASM 和可选扩展。P0 固定设备和样本，进入 P2 前根据实测定下首开体积、常驻内存、长任务比例和总耗时的发布阈值。低内存、浏览器回收和能力缺失分别验收恢复或可用降级。
5. **兼容和回滚。** 已有原生会话、附件、交付物和云对象按已有 ID 读取。先引入向前兼容的事件版本和格式读写并做备份，验收切换和退回。现存会话及账务数据走现有访问边界，避免把旧服务端执行路径引回来。运行时与各可选扩展独立控制上线，兼容窗口结束后再移除老入口。生产发布后按镜像摘要、账号权限、模型操作、计费、双浏览器同步和对象校验核对；恢复优先退回兼容镜像。

后续是否引入办公或代码执行节点，以已测任务的耗时、内存、兼容性、授权和运维成本共同决定。评审时必须能指出具体失败的浏览器样本、已实测的本机方案与结果、执行节点最小接口，以及对任务恢复和文件权限的影响。

退役顺序按接替证据决定。两张技能卡由 P0 的原生交付测试接替。旧状态投影及 128 条运行日志的恢复职责由 P1 的事件回放接替。通用交互预览过真实产物验收后，再迁移已有贪吃蛇清单，原件照常可读取。只读 MCP 连接在同权限下由 P4 全链路测试接替。历史记录引用的工具名和文件版本继续可解释。若旧客户端仍在运行，先完成或中断其活动轮次，再切换事件写入版本。

## 11. Pi 社区实现与本机落地

| 参考 | 从源码确认的做法 | 本次接入 |
| --- | --- | --- |
| Oh My Pi，约 4 万星，MIT | 用 Rust/N-API 深化补丁、冲突定位和文件工具。脚本工具桥过滤递归及有特殊生命周期的能力。 | 以其三组公开补丁用例实跑浏览器工作区。45 条中 40 条语义一致。5 条含重复匹配或同路径先删后建，沿用显式拒绝和零写入。用沙箱工具白名单限制脚本可接触的范围。 |
| Pi Web，约 8500 星，MIT | 从 Pi 事件投影工具进度、嵌套调用、回放和差异。执行会话依赖服务器端 Node。 | 时间线接真实 Pi 工具更新，展示子动作和两类耗时。恢复按浏览器可持久化的事件 ID 与序号查缺。文件差异展开后读取本机原始版本。 |
| pi-subagents，约 4300 星，MIT | 每个委派有独立 Pi 上下文、状态和结果。后台执行依赖 Node 进程。 | 同一个可信浏览器 Worker 可并行两个独立只读 Pi 会话。每个会话有独立调用、结果和上游会话标识，计入父轮次总预算。 |
| narumiruna/pi-extensions，约 820 星，MIT | 目标的继续意图在轮次安全结束后固化，能拒绝过期的续跑。 | 目标与对话、本机版本及当前调用关联。每次由用户点击继续，完成时保存证据。 |
| Superpowers，跨 Agent 项目，MIT | Pi 入口有仓库源码，标准技能可独立加载。 | 选真实源码包验收 `SKILL.md` 发现及明确调用。默认停用导入技能。 |

热度为 2026 年 12 月 2 日 GitHub API 采样。 [Oh My Pi 补丁用例](https://github.com/can1357/oh-my-pi/tree/9087bced9c7125a7b3edda31d3779a1e9de6e3e4/crates/edit/tests/fixtures/apply_patch) · [Oh My Pi 工具桥](https://github.com/can1357/oh-my-pi/blob/9087bced9c7125a7b3edda31d3779a1e9de6e3e4/packages/coding-agent/src/eval/tool-bridge-policy.ts) · [Pi Web 事件投影](https://github.com/agegr/pi-web/blob/ec920b1f127836868d87e4fb3f1cf1261abcc2c4/lib/agent-event-wire.ts) · [pi-subagents 委派](https://github.com/nicobailon/pi-subagents/blob/bee7e4b9e30f787282a0a95d39ea52ba4464bc4c/src/api/delegation.ts) · [pi-goal 续跑测试](https://github.com/narumiruna/pi-extensions/blob/5718e640362c76cc626f533f2d22ddd73b631554/packages/pi-goal/test/goal-continuation.test.ts) · [Superpowers Pi 入口](https://github.com/obra/superpowers/blob/22f0b463e7a5e579904dd6211a520321035526f7/.pi/extensions/superpowers.ts)

本机分支包含默认 HTML/Office 工具、128 条热窗口之外的可分页执行事件、版本差异、Pi Code Mode、网页项目验证、技能包、Pi Todo、直连 MCP、只读子 Agent 与目标。Code Mode 中的脚本可调用经过授权的工作区只读操作和计算，正式文件通过原生版本工具提交。网页验证按需加载 parse5 和 esbuild WASM，检查确切版本的 HTML、JS、TS 和 CSS，输出结构、编译和未运行页面三类状态。执行脚本与编译 Worker 各自隔离，生产响应拒绝其网络连接。 [Code Mode](../frontend/src/workbench-native/codeMode.ts) · [网页项目验证](../frontend/src/workbench-native/webProjectValidation.ts) · [Pi Todo](../frontend/src/workbench-native/extensions/pi/todo.ts) · [子 Agent](../frontend/src/workbench-native/readonlyDelegation.ts) · [目标](../frontend/src/workbench-native/workspace/goal.ts)

直连 MCP 工具使用支持流式上传的浏览器，服务端需支持 CORS 和 HTTP/2 或 HTTP/3。用户每次确认目标和完整参数。本机先记录派发意图，再通过无法重放请求体的流式上传提交。真实 Chromium 测试中，模拟服务收到请求后断开，收到一次提交，刷新仍显示效果待确认。托管 OAuth 当前支持已有的资源读取。 [MCP 实现](../frontend/src/workbench-native/extensions/mcp.ts)

## 12. 真模型验收与合并条件

以下任务使用本机独立工作台已配置的 HaHaCode Responses `deepseek-v4.1-flash`。业务连接器使用回环 HTTPS 测试服务，跨设备恢复使用本机 PostgreSQL、真实云同步接口和隔离对象存储。

| 项目 | 实际结果 |
| --- | --- |
| 自包含 HTML 游戏 | 模型生成、静态验证并交付《风筝穿云》。浏览器隔离预览实测画布绘制、空格开始、碰撞、R 重开及 Escape 退出。 |
| 多文件网页 | 模型分别生成 HTML、JS 和 CSS，经浏览器构建成交付 HTML。模型随后调用 `test_html_interaction`，真实点击两次并读得计数 2。另用浏览器界面启动、停止并重复运行。 |
| Code Mode | 模型通过 Pi Code Mode 计算并暂存产物。脚本成功后统一提交文件，恢复原调用后完成交付，下载内容为单行 42。 |
| Office | 模型创建并回读 Excel 工作簿。下载核对 B4 的 `SUM(B2:B3)` 公式及原生柱状图数据范围。Excel 的公式计算由办公软件完成。 |
| 技能与扩展 | 导入 Superpowers 的验收技能，真模型明确调用后实际执行 JavaScript 并出示结果，界面记录加载。Pi 扩展共用授权、工具、命令和生命周期宿主。真模型通过结构化答复插件一次模型调用完成输出，`/structured` 可读到当前分支回执。 |
| MCP | 真模型发出调用，经用户批准后回环服务收到一次写入。另一次拒绝后服务无写入。四个模型请求回执成功。 |
| 联网搜索 | 真模型查询 WHATWG 规范一次，得到五个搜索结果并引用规范入口。搜索 POST 的响应中断后，浏览器查原操作回执继续。在线按原搜索 ID 只查到一条成功用量，独立计费 0.005 美元。 |
| 子 Agent | 真模型委派两个独立 Pi 会话。取消一个时只向对应操作提交一次停止，另一子任务继续完成。五个模型操作回执中四个成功、被停止者为取消。另实测子任务只暂存指定版本的补丁，用户核对后由主 Agent 合并，差异只显示指定的一行，交付文件的字节与预期一致。 |
| 目标 | 真模型跨两轮自动推进并保留进展。共四个模型步骤后进入待验收。用户可启用在前台页面中的自动推进，额度为 24 个模型步骤。暂停、阻塞和等待验收均结束自动推进。刷新后从持久目标和已有任务继续。 |
| 同步与隐私 | 真实数据库和 HTTP 接口下，首个 Chromium 配置写入已完成轮次及文件版本，独立配置恢复并下载同 SHA-256 产物。私有工具参数与回执剔除，保留可核实的公开调用和回执对，重新构建的上下文允许一次重置缓存前缀。异账号读取会话和文件均返回 404。 |

本地数据层集成验证包括操作并发去重、取消先于派发、托管 Key、余额及订阅计费去重。测试期间曾遇到短时上游连接失败，原操作回执未确认时恢复只读取同一 ID。2026 年 12 月 2 日 19:30（北京时间），在短测中用模型名、时间窗口和三类 token 数匹配线上用量，只读核对到两笔模型步骤各一条，合计实际费用 0.0070746180 美元。此范围内的两笔请求可与本机各自的模型步骤对应。第二个生产模型路由及实际 R2 部署须在生产合并与发布验收核对。模型输出报告实际测试层级，结构通过、编译通过与浏览器运行通过分别记录。

当前源码支持子 Agent 只读与指定版本的补丁提案、经审核插件、离线 HTML 交互和支持流式上传的 MCP 直连。任意桌面 npm 包、跨设备正在执行任务接管、完整 DOM、跨域后台执行与无 CORS 服务需额外宿主和各自的实测理由。生产合并确认依赖清单、同镜像发布的回放协议、浏览器兼容和真实账号权限。前端、镜像构建与全量检查在开发机或 CI，生产主机只承担备份、镜像切换和健康检查。 [镜像发布](../deploy/HAHACODE_RELEASE.md)

## 13. 独立 Agent 项目与扩展

项目可以先创建，再选择是否挂载浏览器授予的本机目录。项目中的对话继承该目录和项目范围的扩展。已有对话可移入或移出项目，分支继承归属。目录句柄在同一浏览器保存，挂载时可选只读或允许申请写回。运行时核查项目归属、挂载版本和浏览器权限，写回仍展示补丁供确认。独立对话可按全局范围使用扩展和自己的工作区文件。

独立入口默认提供排错、计划、审阅、任务分派和交付核验。运行时在接近上下文预算时精简已完成轮次的读取结果，保留工具调用与回执的配对及浏览器中的完整记录。「扩展」分为技能和插件，导入的技能默认全局启用，可改为仅指定项目。外部服务按对话授权。旧版内置流程和 Pi 样例只用于兼容已有运行记录。 [默认工作流程](../frontend/src/workbench-native/agent.worker.ts) · [扩展](../frontend/src/views/user/WorkbenchSkillsView.vue) · [上下文整理](../frontend/src/workbench-native/context.ts)

## 14. 并入 HaHaCode 站点

独立开发入口与站点共用浏览器 Worker、工具、项目和界面。站点继续使用登录会话、后台允许的模型和服务端「Agent专用」Key。独立入口的模型设置和开发中间件随本机开发命令加载。

| 数据 | 站点保存与恢复 |
| --- | --- |
| 对话与正式交付 | 已结束的轮次同步用户消息、可见回答、适合同步的工具摘要及文件清单。用户明确交付的文件走现有私有文件上传。另一浏览器登录同一账号，可以打开对话、下载可用的交付并继续提问。 |
| 项目 | 项目名称和对话归属随账号同步，分支继承源对话的项目。默认源文件留在浏览器。开启项目文件同步后，文件头按路径和版本协调，变更文件写入私有对象存储。项目可导出 ZIP。 |
| 运行与目标 | 当前轮执行、恢复检查点、审批、目标状态及自动推进意图保存在当前浏览器。换浏览器可看已结束轮次并发起新一轮。 |
| 技能与连接 | 导入技能、项目生效范围和服务授权保存在当前浏览器。服务登录凭据保存在当前页面内存。刷新后重新连接，工具调用仍需匹配本轮确认。 |

项目搜索结果及未交付文件的原始工具数据留在浏览器。暂停源文件同步会保留两端已有的文件。重新启用时对照上次的版本同步不同路径的改动。同一路径发生冲突时，浏览器保留本机文件，可导出 ZIP 后选择云端版本。项目运行中不会切换本机文件树。目标状态继续由当前浏览器保存。
