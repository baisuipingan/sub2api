# 支付系统配置指南

Sub2API 内置支付系统，支持用户自助充值；常规支付菜单（EasyPay 易支付、支付宝、微信、Stripe、Airwallex 等渠道）无需部署独立支付服务。USDT 则通过自托管的 [GM Pay](GMPAY_USDT.md) 网关以**独立 USDT 充值页**形式提供：拥有独立侧边栏菜单（中文「USDT充值」、英文「USDT Recharge」）、独立页面与专用接口，并支持按界面语言配置可见性；USDT **不属于常规支付方式菜单**。详见[独立 USDT 充值](#独立-usdt-充值)与 [GM Pay（USDT）接入与部署指南](GMPAY_USDT.md)。

---

## 目录

- [支持的支付方式](#支持的支付方式)
- [独立 USDT 充值](#独立-usdt-充值)
- [快速开始](#快速开始)
- [系统设置](#系统设置)
- [服务商配置](#服务商配置)
- [服务商实例管理](#服务商实例管理)
- [Webhook 配置](#webhook-配置)
- [支付流程](#支付流程)
- [从 Sub2ApiPay 迁移](#从-sub2apipay-迁移)

---

## 支持的支付方式

| 服务商 | 支付方式 | 说明 |
|--------|---------|------|
| **EasyPay（易支付）** | 支付宝、微信支付 | 兼容易支付协议的第三方聚合支付 |
| **支付宝官方** | 桌面二维码扫码、移动端支付宝跳转或当面付唤起 | 直接对接支付宝开放平台；移动端默认 WAP，也可选择当面付二维码唤起支付宝 |
| **微信官方** | Native 扫码、H5、公众号/JSAPI 支付 | 直接对接微信支付 APIv3，按终端环境自动分流 |
| **Stripe** | 银行卡、支付宝、微信支付、Link 等 | 国际支付，支持多币种 |

> 支付宝官方 / 微信官方与易支付可以同时作为后台服务商实例存在，但前台始终只展示 `支付宝`、`微信支付` 两个可见按钮。管理员需要分别为这两个按钮选择唯一支付来源：官方或易支付。官方渠道直接对接 API，资金直达商户账户，手续费更低；易支付通过第三方平台聚合，接入门槛更低。

> **USDT 不属于常规支付方式菜单。** 它只通过独立侧边栏菜单 **「USDT充值」**（`/usdt-recharge`）及其独立页面提供，由 **GM Pay（USDT）** 服务商实例承载，并可按界面语言配置菜单/页面可见性。常规支付方式（支付宝、微信、Stripe、Airwallex 等）保持不变，常规充值不会包含 USDT。详见[独立 USDT 充值](#独立-usdt-充值)与 [GM Pay（USDT）接入与部署指南](GMPAY_USDT.md)。

> **易支付服务商推荐**：以下两家均为兼容易支付协议的第三方聚合支付，按资金通道与结算方式选择：
>
> - **国内渠道 / 人民币结算** — [ZPay](https://z-pay.cn/?uid=23808)（`https://z-pay.cn/?uid=23808`）：支付宝 / 微信官方 API 直连，手续费 **1.6%**；资金直达商家账户，**T+1 自动到账**。支持**个人用户**（无营业执照）每日 1 万元以内交易；拥有营业执照则无限额。链接含 [Sub2ApiPay](https://github.com/touwaeriol/sub2apipay) 原作者 [@touwaeriol](https://github.com/touwaeriol) 的邀请码，介意可去掉。
> - **国际渠道 / USDT 或美元结算** — [启润支付](https://merchant.kyrenpay.com/?code=SUB2API)（`https://merchant.kyrenpay.com/?code=SUB2API`）：为 AI 项目提供低门槛国际收款通道，支持国际版微信支付与支付宝，本地货币支付、美元结算。微信 2.5%、支付宝 2.5%；多种提现方式，海外公司账户提现手续费 20 美金，USDT 提现手续费 30 美金 + 0.4% 流水，以 **USDT 或美元** 到账。无资质审核、注册即用，使用门槛最低；提现门槛略高，适合**不使用国内支付渠道、无法接受 Stripe 高达 6%+ 手续费、流水较大，且拥有美元或 USDT 渠道可接收提现资金**的用户。启润支付开户费 200 美元，通过本链接注册（含 Sub2Api 作者 [@Wei-Shaw](https://github.com/Wei-Shaw) 邀请码）可**免开户费**，介意可去掉。
>
> 支付渠道的安全性、稳定性及合规性请自行鉴别，本项目不对任何第三方支付服务商做担保或背书。

---

## 独立 USDT 充值

USDT 充值采用**独立、可按语言配置可见性的充值页**，而不是常规充值流程中的一种支付方式。

- **入口**：侧边栏独立菜单（中文 **「USDT充值」**、英文 **USDT Recharge**），路径 `/usdt-recharge`。不会出现在常规充值页、支付方式选择器或常规 `/api/v1/payment/limits` 中。
- **隔离**：`usdt` 被排除在常规启用的服务商/支付类型（`ENABLED_PAYMENT_TYPES`，后台「启用的服务商」）与 `/api/v1/payment/limits` 之外；常规 `POST /api/v1/payment/orders` 会以 `USDT_RECHARGE_REQUIRED` 拒绝 `usdt`。支付宝、微信、Stripe、Airwallex 等常规支付方式不受影响。
- **服务商**：仅已启用且支持 `usdt` 的 **GM Pay（USDT）** 服务商实例（provider key `gmpay`）可承载；GM Pay 在服务商管理中配置，但绝不会进入常规支付方式列表。
- **网关**：需要自托管 [GM Pay（原 EPUSDT）](https://github.com/GMWalletApp/epusdt) 网关。用户在 GM Pay 收银台选择网络（如 BSC、TRON、Solana）与 USDT，并按收银台显示的精确金额付款；Sub2API 按原法币订单（GM Pay 实例“支付币种”为 CNY 或 USD）和 **USDT 独立充值规则**（金额范围、倍率、手续费、优惠、订单超时）入账。
- **币种模式**：GM Pay 实例的“支付币种”可选 `CNY`（人民币计价站点，如 1 CNY 记 1 USD，GM Pay 配置 `cny.usdt`）或 `USD`（美元计价站点，如 1 USDT = 1 USD，GM Pay 配置 `usd.usdt = 1`）。Sub2API 原样提交法币金额，法币→USDT 换算在 GM Pay 完成；独立充值页按该设置显示 `¥` 或 `$`。
- **配置独立性**：USDT 充值有独立的金额范围、每日限额、充值倍率、手续费率、订单超时、最大待支付订单数、优惠阶梯、活动文案和帮助内容（`USDT_RECHARGE_*` 设置键 / `payment_usdt_recharge_*` 管理字段），**不读取也不修改**常规支付/常规充值配置，也不依赖常规“启用支付”“禁用余额充值”开关。仅底层订单/履约引擎与 GM Pay 收银台、回调、查单能力共用。
- **升级迁移**：升级后首次读取支付配置时会做一次性快照，把旧版当时生效的 USDT 配置写入 `USDT_RECHARGE_*` 独立键（包括显式的 0、空文案、空阶梯），之后常规配置再变化也不会影响 USDT；新站从未开启过 USDT 时直接使用独立默认值（0/0/0/1/0/10/3、无优惠/帮助）。

### 可见性与语言设置

在管理后台 **设置 → 支付设置 → USDT 独立充值**（英文界面为 **Standalone USDT Recharge**）中配置：

| 设置项 | 设置键 | 管理接口字段 | 默认值 | 说明 |
|--------|--------|--------------|--------|------|
| **启用 USDT 独立充值** | `USDT_RECHARGE_ENABLED` | `payment_usdt_recharge_enabled` | 关闭 | 独立充值功能开关，默认关闭；关闭时不会自动停用已有的 GM Pay 服务商实例。 |
| **菜单显示语言** | `USDT_RECHARGE_LOCALES` | `payment_usdt_recharge_locales` | `["en"]` | 允许 `en`、`zh`（按 `en`/`zh` 顺序归一化）；仅支持英文与中文界面，其他界面语言不会显示该入口。仅在所选界面语言下显示菜单/页面。当前部署建议仅勾选 English，中文保持隐藏。 |
| **最低 / 最高金额** | `USDT_RECHARGE_MIN_AMOUNT` / `USDT_RECHARGE_MAX_AMOUNT` | `payment_usdt_recharge_min_amount` / `payment_usdt_recharge_max_amount` | `0` / `0`（不限制；升级时旧站第一次读取一次性快照旧有效值） | 站内**输入金额**范围，单位为 GM Pay 实例的支付币种；`0` 表示不限制；后端拒绝负数以及“最高额非 0 但小于最低额”。GM Pay 实例限额另按最终实付金额校验，两者独立。 |
| **每日限额** | `USDT_RECHARGE_DAILY_LIMIT` | `payment_usdt_recharge_daily_limit` | `0`（不限制） | 单用户每日 USDT 充值限额。只统计 **USDT 余额充值订单**、按同一订单币种、以**实际应付金额（含手续费）**累计，不含常规支付和订阅订单；与常规充值额度互不占用。 |
| **充值倍率** | `USDT_RECHARGE_BALANCE_MULTIPLIER` | `payment_usdt_recharge_balance_multiplier` | `1` | 每 1 单位支付币种到账多少 USD 余额。 |
| **手续费率** | `USDT_RECHARGE_FEE_RATE` | `payment_usdt_recharge_fee_rate` | `0`（0%） | 仅作用于 USDT 订单；最多 2 位小数（如 0.29%、1.15% 均可保存）；页面与后端统一按十进制最小单位向上取整到分，例如 11 USD × 5% = 实付 11.55 USD。 |
| **订单超时时间** | `USDT_RECHARGE_ORDER_TIMEOUT_MINUTES` | `payment_usdt_recharge_order_timeout_minutes` | `10` | 创建订单时的**初始**超时时间（必须为 >0 的整数分钟）；实际有效期由 GM Pay 收银台控制，下单后本地到期时间对齐 GM Pay 返回的过期时间。 |
| **最大待支付订单数** | `USDT_RECHARGE_MAX_PENDING_ORDERS` | `payment_usdt_recharge_max_pending_orders` | `3` | 单用户同时待支付的 **USDT** 订单上限（必须为 >0 的整数）；常规待支付订单不占用此额度，USDT 待支付订单也不占用常规额度。 |
| **优惠阶梯 / 活动文案 / 帮助内容** | `USDT_RECHARGE_BONUS_*` / `USDT_RECHARGE_HELP_*` | `payment_usdt_recharge_bonus_*` / `payment_usdt_recharge_help_*` | 空 | 仅作用于 USDT 独立充值页。 |

侧边栏 **「USDT充值」** 菜单仅在以下条件**全部满足**时显示：

1. 已开启 **启用 USDT 独立充值**；
2. 当前界面语言已勾选。

展开 `/usdt-recharge` 后，页面还会检查至少存在一个已启用且支持 USDT 的 GM Pay 服务商实例；缺少可用服务商时页面显示“USDT 充值暂不可用”，不显示下单表单。功能关闭或当前语言未勾选时，直接访问 `/usdt-recharge` 会被重定向到仪表盘。菜单文案：中文「USDT充值」，英文「USDT Recharge」。页面和收银台提醒面向用户只说明支付方式与精确金额，不展示 GM Pay 等实现细节。**常规“启用支付”、 “禁用余额充值”等开关不影响 USDT 充值**；关闭常规支付后左侧不再显示常规“充值”菜单，但 USDT 充值与“我的订单”仍可使用。

> 关闭 **启用 USDT 独立充值** 后，菜单/页面隐藏，新的 USDT 订单会被拒绝（`403 USDT_RECHARGE_DISABLED`），但系统**不会自动停用** GM Pay 服务商实例。管理后台中 GM Pay 服务商卡片会随该开关置灰/不可操作，实例的启用状态保持原样，重新开启后继续生效。

### 服务商凭证

在 **服务商管理 → 添加服务商** 中添加 **GM Pay（USDT）**（启用支付或启用 USDT 独立充值后显示服务商管理；GM Pay 类型的支付方式为 USDT）。

| 参数 | 说明 | 必填 |
|------|------|------|
| **API 基础地址** | GM Pay 网关基础地址（http/https，如 `https://pay.example.com`；不要带 `/cashier` 等路径） | 是 |
| **PID** | GM Pay 商户 API 密钥的 PID | 是 |
| **密钥** | GM Pay 商户 API 密钥的 Secret Key | 是 |
| **支付币种** | GM Pay 订单法币币种：`CNY`（默认，人民币计价站点，如 1 CNY 记 1 USD）或 `USD`（美元计价站点，如 1 USDT = 1 USD）。必须与 GM Pay 后台对应法币的汇率配置一致 | 否 |
| **收银台域名** | 买家浏览器访问 GM Pay 收银台使用的公开 origin（如 `https://pay.example.com`），仅支持 `scheme://host[:port]`。当 API 基础地址使用内网地址或容器主机名时必须填写，否则用户无法打开收银台；API 基础地址已是公网地址时可留空 | 否 |

> **GM Pay 注意事项**：
>
> - 异步通知地址与同步跳转地址会自动生成为 `https://your-domain.com/api/v1/payment/webhook/gmpay` 和 `https://your-domain.com/payment/result`；GM Pay 要求通知地址为**公网可达的 HTTP(S) 地址**（官方接入说明要求生产使用 HTTPS、不能是 IP 且证书有效），不能使用 `localhost`、内网 IP、链路本地/云元数据地址或解析到内网的域名。
> - Sub2API 不会在 GM Pay 收银台金额上额外加价；用户按收银台显示的精确 `actual_amount` 付款即可。`+0.01` 只可能在 GM Pay 同网络所有收款地址都发生同金额锁冲突时由 GM Pay 自动递增，详见 [GMPAY_USDT.md](GMPAY_USDT.md#52-为什么有时会多-001碰撞调整)。
> - GM Pay 当前不提供自动退款接口，请为 GM Pay 实例关闭退款。
> - 实例存在待处理订单时，后台会拒绝修改 `PID`、密钥、API 基础地址、支付币种、收银台域名；修改前请先处理完待支付订单。
> - 法币→USDT 汇率在 GM Pay 侧配置：CNY 站点维护 `cny.usdt`（例如 `1/6.68`，100 CNY ≈ 14.97 USDT，按 2 位金额精度），USD 站点维护 `usd.usdt`（1 USDT = 1 USD 时填 `1`，10 USD = 10 USDT）。Sub2API 只提交所选法币金额，不做二次换算或加价。
> - GM Pay（USDT）实例只服务独立 USDT 充值页，不参与常规支付方式路由；关闭 USDT 独立充值开关不会自动停用 GM Pay 实例。
> - 部署、安全加固、迁移、验收与排障详见 [GMPAY_USDT.md](GMPAY_USDT.md)。

### 专用接口与订单生命周期

| 接口 | 用途 |
|------|------|
| `GET /api/v1/usdt-recharge/config` | 页面配置：`enabled`、`available`、`visible_locales`、`min_amount`/`max_amount`（合并展示范围）、`site_min_amount`/`site_max_amount`（站内输入范围）、`channel_min_amount`/`channel_max_amount`（GM Pay 实例对**折后实付金额**的限额）、独立 USDT 倍率/手续费/优惠/帮助信息等。需登录；功能开关关闭时返回 `403 USDT_RECHARGE_DISABLED`；开关已开时返回 HTTP 200，其中 `enabled` 恒为 `true`（与常规支付/余额充值开关无关），`available` 表示是否存在可用的 GM Pay 服务商（且实例币种一致）。 |
| `POST /api/v1/usdt-recharge/orders` | 创建余额充值订单（`payment_type=usdt`、`order_type=balance`）；请求体 `{ "amount": 100, "return_url": "...", "is_mobile": false }`；返回结构与常规订单一致。 |
| 通用订单接口 | USDT 订单复用 `GET /api/v1/payment/orders/:id`、`POST /api/v1/payment/orders/verify`、`POST /api/v1/payment/orders/:id/cancel` 与 `GET /api/v1/payment/orders/my`。 |
| `/payment/result` | GM Pay `redirect_url` 与恢复支付共用的结果页。 |

快速入账由三条路径共同保障：GM Pay 签名回调为主；独立充值页与 `/payment/result` 在订单 `PENDING` 时约每 2～3 秒调用 `POST /api/v1/payment/orders/verify`；后台任务每 60 秒对账待支付订单。本地订单过期时间对齐 GM Pay 的 `expiration_time`（配置 `order_expiration_time=10` 时约 10 分钟）。

### 用户流程

侧边栏 **「USDT充值」** → `/usdt-recharge` → 输入金额并查看手续费/优惠/到账预估 → 创建订单 → 桌面端在新标签页打开 GM Pay 收银台（移动端当前页）→ 选择网络（如 BSC）与 USDT → 按收银台显示的精确金额付款 → 返回 `/payment/result` 或停留在等待页 → 签名回调/主动验单后余额入账。常规充值页不包含 USDT。

完整部署、安全加固、迁移、验收与排障见 [GM Pay（USDT）接入与部署指南](GMPAY_USDT.md)。

---

## 快速开始

1. 进入管理后台 → **设置** → **支付设置** 标签页
2. 开启 **启用支付**
3. 配置基本参数（金额范围、超时时间等）
4. 在 **服务商管理** 中添加至少一个服务商实例
5. 用户即可在前端页面进行充值

> 如需启用 **USDT** 充值，请先部署 GM Pay 网关（完成初始化、收款地址与汇率等配置），在服务商管理中添加 **GM Pay（USDT）** 实例，再在 **设置 → 支付设置 → USDT 独立充值** 中开启开关并勾选可见语言（建议仅勾选英文、中文隐藏），最后从侧边栏 **「USDT充值」** 入口完成测试。详见[独立 USDT 充值](#独立-usdt-充值)与 [GM Pay（USDT）接入与部署指南](GMPAY_USDT.md)。

---

## 系统设置

在管理后台 **设置 → 支付设置** 中配置以下参数：

### 基本设置

| 设置项 | 说明 | 默认值 |
|--------|------|--------|
| **启用支付** | 启用或禁用支付系统 | 关闭 |
| **商品名前缀** | 支付页面显示的商品名前缀 | - |
| **商品名后缀** | 商品名后缀（如"元"） | - |
| **最低金额** | 单笔最低充值金额 | 1 |
| **最高金额** | 单笔最高充值金额（留空表示不限制） | - |
| **每日限额** | 每用户每日累计充值上限（留空表示不限制）。按同一订单币种、实际应付金额（含手续费）统计当日已支付的**余额充值**订单，不含订阅订单；与 USDT 的每日限额分开统计 | - |
| **订单超时时间** | 订单超时分钟数，至少 1 分钟（USDT 的初始超时默认 10 分钟，实际以 GM Pay 收银台为准） | 30 |
| **最大待支付订单数** | 同一用户最大并行待支付的常规支付订单数（USDT 待支付订单分开统计，互不占用） | 3 |
| **负载均衡策略** | 多服务商实例时的选择策略 | 轮询 |
| **禁用余额充值** | 关闭**常规**余额充值；不影响独立 USDT 充值页与已产生的订单 | 关闭 |

> 金额校验：后台设置的**最低/最高金额**校验用户输入的原始金额；各支付服务商实例的单笔最低/最高限额校验**最终应付金额（折后 + 手续费）**。页面会在提交前按同样口径提示，与后端 `validateOrderInput` / 负载均衡限额校验保持一致。最低/最高/每日限额不能为负数，最高额非 0 时不能低于最低额，前后端都会拦截。

### 支付宝移动端当面付唤起

`支付宝移动端当面付唤起` 默认关闭，仅对前台路由到 **支付宝官方** 的移动端订单生效。开启后，服务端调用 `alipay.trade.precreate` 获取动态二维码，前端立即使用支付宝 Scheme 尝试唤起 App；页面未进入后台时会自动展示动态二维码备用页，继续轮询订单状态。桌面端仍保持“当面付二维码优先，电脑网站支付回退”的既有行为。

- 需要为该支付宝应用开通 **当面付 / 扫码支付**；未开通时保持关闭。
- 管理后台开关保存为 `ALIPAY_MOBILE_PRECREATE_DEEP_LINK`；部署环境变量 `ALIPAY_MOBILE_PRECREATE_DEEP_LINK=true` 可强制开启，未设置时使用后台值。
- 与“支付宝强制二维码支付”同时开启时，当面付唤起优先。关闭本开关即可恢复移动端手机网站支付。

### 前台可见支付方式路由

当前版本对用户统一展示支付方式，不区分官方渠道还是易支付：

- **支付宝**：后台启用后，需要额外指定该按钮路由到 `支付宝官方` 或 `易支付支付宝`
- **微信支付**：后台启用后，需要额外指定该按钮路由到 `微信官方` 或 `易支付微信`
- 支付宝 / 微信支付各自在同一时刻只能路由到一个来源
- 支付来源未选择时，即使对应按钮被开启，前台也不会暴露该支付方式

> **USDT 不参与上述路由，也不在常规支付方式列表中。** 它只由独立的 [USDT 充值页](#独立-usdt-充值) 提供，常规 `/api/v1/payment/limits` 与支付方式选择器均不会返回 USDT。

### USDT 独立充值与语言可见性

| 设置项 | 说明 | 默认值 |
|--------|------|--------|
| **启用 USDT 独立充值** | 独立充值功能开关（`USDT_RECHARGE_ENABLED` / 管理字段 `payment_usdt_recharge_enabled`）；关闭时不会自动停用 GM Pay 实例 | 关闭 |
| **菜单显示语言** | 语言复选框（`USDT_RECHARGE_LOCALES` / 管理字段 `payment_usdt_recharge_locales`），允许 English（`en`）、中文（`zh`）；仅英文/中文界面支持，其他界面语言不会显示该入口。仅在所选界面语言显示菜单/页面。菜单文案：中文「USDT充值」，英文「USDT Recharge」 | `["en"]`（仅英文） |
| **USDT 充值参数** | 独立的金额范围、每日限额、充值倍率、手续费率、订单超时、最大待支付订单数、优惠阶梯/活动文案、帮助图片/文本（`USDT_RECHARGE_*` / `payment_usdt_recharge_*`）；与常规充值参数互不影响 | 0/0/0/1/0/10/3，其余为空 |

完整可见条件、服务商凭证、专用接口与用户流程见 [独立 USDT 充值](#独立-usdt-充值)。当前部署建议：开启独立充值，按需设置 USDT 独立参数，只勾选 English，中文保持隐藏；常规支付开关可保持关闭。

> 后台保存限额前会校验：最低/最高/每日限额不能为负数，最高金额非 0 时不能小于最低金额；订单超时与最大待支付订单数必须为正整数。前端会先给出提示，后端同样强制校验。USDT 卡片中的倍率提示按当前启用的 GM Pay 实例币种显示（CNY 或 USD），无法确定时使用“每 1 单位订单币种”的通用文案。

### 负载均衡策略

| 策略 | 说明 |
|------|------|
| **轮询（round-robin）** | 按顺序轮流分配到各服务商实例 |
| **最少金额（least-amount）** | 优先分配到当日累计金额最少的实例 |

### 取消频率限制

防止用户频繁创建并取消订单：

| 设置项 | 说明 |
|--------|------|
| **启用限制** | 开关 |
| **窗口模式** | 滚动窗口 / 固定窗口 |
| **时间窗口** | 窗口长度 |
| **窗口单位** | 分钟 / 小时 |
| **最大次数** | 窗口内允许的最大取消次数 |

### 帮助信息

| 设置项 | 说明 |
|--------|------|
| **帮助图片** | 充值页面显示的客服二维码等图片（支持上传） |
| **帮助文本** | 充值页面显示的说明文字 |

---

## 服务商配置

每种服务商需要不同的凭证和参数。在 **服务商管理 → 添加服务商** 中选择类型后填写。

> **回调地址自动生成**：添加服务商时，异步回调地址（Notify URL）和同步跳转地址（Return URL）由系统根据你的站点域名自动拼接，无需手动填写。管理员只需确认域名正确即可。

> **GM Pay（USDT）** 不作为常规可见支付方式配置；其凭证、回调路径与独立充值页行为统一记录在 [独立 USDT 充值](#独立-usdt-充值)。

### EasyPay（易支付）

兼容任何 EasyPay 协议的支付服务商。

| 参数 | 说明 | 必填 |
|------|------|------|
| **商户 ID（PID）** | EasyPay 商户 ID | 是 |
| **商户密钥（PKey）** | EasyPay 商户密钥 | 是 |
| **API 地址** | EasyPay API 基础地址 | 是 |
| **支付宝通道 ID** | 指定支付宝通道（可选） | 否 |
| **微信通道 ID** | 指定微信通道（可选） | 否 |

### 支付宝官方

直接对接支付宝开放平台。移动端默认走支付宝手机网站支付跳转；开启“支付宝移动端当面付唤起”后改为调用当面付，前端尝试打开支付宝 App，失败时显示动态二维码备用页。桌面端优先使用当面付返回扫码串，若商户未开通当面付则回退到电脑网站支付，并将收银台链接同时返回给前端用于渲染二维码或直接打开支付页。

| 参数 | 说明 | 必填 |
|------|------|------|
| **AppID** | 支付宝应用 AppID | 是 |
| **应用私钥** | RSA2 应用私钥 | 是 |
| **支付宝公钥** | 支付宝公钥 | 是 |

### 微信官方

直接对接微信支付 APIv3，支持 Native 扫码支付、H5 支付，以及在微信环境内的公众号/JSAPI 支付。

| 参数 | 说明 | 必填 |
|------|------|------|
| **AppID** | 微信支付 AppID | 是 |
| **商户号（MchID）** | 微信支付商户号 | 是 |
| **商户 API 私钥** | 商户 API 私钥（PEM 格式） | 是 |
| **APIv3 密钥** | 32 位 APIv3 密钥 | 是 |
| **微信支付公钥** | 微信支付公钥（PEM 格式） | 是 |
| **微信支付公钥 ID** | 微信支付公钥 ID | 是 |
| **商户证书序列号** | 商户证书序列号 | 是 |

### Stripe

国际支付平台，支持多种支付方式和币种。

| 参数 | 说明 | 必填 |
|------|------|------|
| **Secret Key** | Stripe 密钥（`sk_live_...` 或 `sk_test_...`） | 是 |
| **Publishable Key** | Stripe 可公开密钥（`pk_live_...` 或 `pk_test_...`） | 是 |
| **Webhook Secret** | Stripe Webhook 签名密钥（`whsec_...`） | 是 |

---

## 服务商实例管理

同一种服务商可以创建**多个实例**，实现负载均衡和风控：

- **多实例负载均衡** — 按轮询或最少金额策略分流订单
- **独立限额** — 每个实例可独立配置单笔最小/最大金额和每日限额
- **独立启停** — 可单独启用/禁用某个实例，不影响其他实例
- **退款控制** — 每个实例可单独开启或关闭退款功能
- **支付方式** — 每个实例可选择支持的支付方式子集
- **排序** — 拖拽调整实例顺序

> **GM Pay（USDT）实例** 同样支持多实例与限额，但只服务独立 USDT 充值页，并在管理界面中受 **启用 USDT 独立充值** 开关联动（开关关闭时卡片置灰/不可操作）；它不属于常规可见支付方式列表。详见 [独立 USDT 充值](#独立-usdt-充值)。

### 实例限额配置

每个实例支持以下限额：

| 限额项 | 说明 |
|--------|------|
| **单笔最小金额** | 该实例接受的最小订单金额 |
| **单笔最大金额** | 该实例接受的最大订单金额 |
| **每日限额** | 该实例每日累计交易上限 |

> 负载均衡时，系统会自动跳过超出限额的实例。

---

## Webhook 配置

支付回调是支付系统的核心环节，必须正确配置：

### 回调地址格式

添加服务商时，系统会自动根据站点域名拼接回调地址，格式如下：

| 服务商 | 回调路径 |
|--------|---------|
| **EasyPay** | `https://your-domain.com/api/v1/payment/webhook/easypay` |
| **支付宝官方** | `https://your-domain.com/api/v1/payment/webhook/alipay` |
| **微信官方** | `https://your-domain.com/api/v1/payment/webhook/wxpay` |
| **GM Pay（USDT）**（独立 USDT 充值） | `https://your-domain.com/api/v1/payment/webhook/gmpay` |
| **Stripe** | `https://your-domain.com/api/v1/payment/webhook/stripe` |

> 将 `your-domain.com` 替换为你的实际域名。EasyPay / 支付宝 / 微信 / GM Pay 的回调地址在添加服务商时自动填入，无需手动配置。

### GM Pay 回调说明

- 该回调路径服务于从 `/usdt-recharge` 创建的**独立 USDT 充值订单**，不用于常规支付菜单订单。
- GM Pay 以 `POST` JSON 形式发送支付成功回调，使用商户 Secret Key 计算 HMAC-SHA256 签名；Sub2API 会验证签名、`pid`、订单与金额，并主动查询 GM Pay 订单二次确认后才入账。
- 回调地址必须是公网可达的 HTTP(S) 地址，生产环境使用 HTTPS（GM Pay 会校验/解析该域名，并拒绝 `localhost`、私有 IP、链路本地/云元数据地址等；官方接入说明还要求 HTTPS、不能是 IP 且证书有效）；如使用 WAF/CDN，请放行该路径，不要返回验证页或跳转登录。
- Sub2API 成功处理回调时返回 HTTP 200 与 `success`；GM Pay 未收到成功确认时会按 `order_notice_max_retry` 重试（建议设为 5）。同时独立充值页/结果页会约每 2～3 秒主动验单、后台每 60 秒对账，即使回调延迟也能较快入账。

### Stripe Webhook 设置

1. 登录 [Stripe Dashboard](https://dashboard.stripe.com/)
2. 进入 **Developers → Webhooks**
3. 添加端点，填写回调地址
4. 订阅事件：`payment_intent.succeeded`、`payment_intent.payment_failed`
5. 将生成的 Webhook Secret（`whsec_...`）填入服务商配置

### 注意事项

- 回调地址必须是 **HTTPS**（Stripe 强制要求，其他服务商强烈推荐）
- 确保服务器防火墙允许支付平台的回调请求
- 系统会自动进行签名验证，防止伪造回调
- 支付成功后自动完成余额充值，无需人工干预

---

## 支付流程

### 常规支付流程

```
用户在常规充值页选择充值金额和支付方式
       │
       ▼
  创建订单 (PENDING)
  ├─ 校验金额范围、待支付订单数、每日限额
  ├─ 负载均衡选择服务商实例
  └─ 调用服务商获取支付信息
       │
       ▼
  用户完成支付
  ├─ EasyPay    → 扫码 / H5 跳转
  ├─ 支付宝官方  → 桌面扫码单（当面付优先，电脑网站支付回退）/ 移动端 WAP 或当面付唤起 + 动态二维码备用页
  ├─ 微信官方    → 桌面 Native 扫码 / 非微信 H5 / 微信内 JSAPI
  └─ Stripe     → Payment Element（银行卡/支付宝/微信等）
       │
       ▼
  支付回调验签 → 订单 PAID
       │
       ▼
  自动充值到用户余额 → 订单 COMPLETED
```

> 常规支付方式列表始终不包含 USDT；USDT 订单只能从独立充值页创建。

### 独立 USDT 充值流程

```
用户在侧边栏点击「USDT充值」菜单（/usdt-recharge）
       │
       ▼
  GET /api/v1/usdt-recharge/config
  ├─ 独立充值已开启（不依赖常规支付/余额充值开关）
  ├─ 当前界面语言已勾选
  └─ 至少一个已启用的 GM Pay（USDT）服务商（否则页面显示不可用）
       │
       ▼
  用户输入金额，页面展示手续费/优惠/到账预估
       │
       ▼
  POST /api/v1/usdt-recharge/orders → 本地订单 PENDING + GM Pay 占位订单（状态 4）
       │
       ▼
  GM Pay 收银台（桌面端新标签页 / 移动端当前页）
  └─ 用户选择网络（如 BSC、TRON、Solana）与 USDT，按显示的精确金额付款
       │
       ▼
  GM Pay 签名回调 → 订单 PAID → 入账 → 订单 COMPLETED
  ⇢ 客户端在 PENDING 时约每 2～3 秒调用 POST /api/v1/payment/orders/verify
  ⇢ 后台任务每 60 秒对账
  ⇢ 用户可返回 /payment/result；订单查询/取消复用通用订单接口
```

> **GM Pay（USDT）补充**：Sub2API 先向 GM Pay 创建状态 `4` 的占位订单（`token`/`network` 留空），并把本地订单过期时间对齐 GM Pay 返回的 `expiration_time`；用户在收银台选择网络和 USDT 后，GM Pay 才锁定收款地址与精确 `actual_amount`。支付完成后 GM Pay 发送签名回调，Sub2API 验签并二次确认上游状态后入账；独立充值页/结果页在 `PENDING` 期间约每 2～3 秒主动验单，后台任务每 60 秒对账，避免回调延迟导致漏单。USDT 实付数量仅用于展示和核对，入账仍按原法币订单金额（CNY 或 USD）与充值倍率计算。

### 订单状态说明

| 状态 | 说明 |
|------|------|
| `PENDING` | 待支付，等待用户完成支付 |
| `PAID` | 已支付，等待充值到账 |
| `COMPLETED` | 已完成，余额已到账 |
| `EXPIRED` | 已过期，超时未支付 |
| `CANCELLED` | 已取消，用户主动取消 |
| `FAILED` | 充值失败，可管理员重试 |
| `REFUND_REQUESTED` | 已申请退款 |
| `REFUNDING` | 退款处理中 |
| `REFUNDED` | 已退款 |

### 超时与兜底

- 订单超时后，后台任务会先查询上游支付状态再标记过期
- 如果用户实际已支付但回调延迟，系统会通过查询补单
- 后台任务每 60 秒执行一次超时检查
- 独立 USDT（GM Pay）订单的过期时间建议在 GM Pay 中设为 10 分钟（`order_expiration_time=10`），Sub2API 会尽量对齐；即使订单已过期，GM Pay 稍后发送的有效成功回调仍可恢复订单并入账

---

## 从 Sub2ApiPay 迁移

如果你之前使用 [Sub2ApiPay](https://github.com/touwaeriol/sub2apipay) 作为外部支付系统，现在可以迁移到内置支付：

### 主要差异

| 对比项 | Sub2ApiPay | 内置支付 |
|--------|-----------|---------|
| 部署方式 | 独立服务（Next.js + PostgreSQL） | 内置于 Sub2API，无需额外部署 |
| 支付方式 | EasyPay、支付宝、微信、Stripe | 相同 |
| 配置方式 | 环境变量 + 独立管理后台 | Sub2API 管理后台内统一配置 |
| 充值对接 | 通过 Admin API 回调 | 内部直接处理，更可靠 |
| 订阅套餐 | 支持 | 暂不支持（计划中） |
| 订单管理 | 独立管理界面 | 集成在 Sub2API 管理后台 |

### 迁移步骤

1. 在 Sub2API 管理后台启用支付并配置服务商（使用相同的支付凭证）
2. 更新 Webhook 回调地址为 Sub2API 的回调地址
3. 确认新订单通过内置支付正常处理
4. 停用 Sub2ApiPay 服务

> **注意**：Sub2ApiPay 中的历史订单数据不会自动迁移。建议保留 Sub2ApiPay 一段时间以便查询历史记录。

> 如从 BEpusdt 迁移到 GM Pay，请参考 [GMPAY_USDT.md](GMPAY_USDT.md#6-从-bepusdt-迁移)：建议部署独立的 GM Pay 实例并保留旧网关处理历史订单，再按订单归属切换新订单，避免覆盖或重复处理旧数据。USDT 现已改为独立侧边栏「USDT充值」菜单（`/usdt-recharge`）与专用接口，不再通过常规支付方式列表下单。
