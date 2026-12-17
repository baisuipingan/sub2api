# GM Pay（USDT）接入与部署指南

Sub2API 通过自托管的加密货币支付网关 **GM Pay**（原名 **EPUSDT**，仓库 [`GMWalletApp/epusdt`](https://github.com/GMWalletApp/epusdt)）提供**独立 USDT 充值**能力，对应服务商类型 **GM Pay（USDT）**（provider key：`gmpay`）。USDT **不属于常规支付方式菜单**：用户在侧边栏看到独立的充值菜单（路径 `/usdt-recharge`，中文菜单为 **「USDT充值」**、英文菜单为 **USDT Recharge**），进入独立充值页选择金额并下单，再由 GM Pay 收银台自行选择网络与代币，并按收银台显示的**精确金额**付款；GM Pay 确认到账后通过签名回调通知 Sub2API，Sub2API 再按原法币订单（CNY 或 USD，由 GM Pay 实例“支付币种”决定）和既有充值规则为用户入账。常规充值页（支付宝、微信、Stripe、Airwallex 等）保持不变，不展示 USDT。

> **版本提示**：本文按 GMPay v1 商户 API（`/payments/gmpay/v1/...`、HMAC-SHA256 签名）和 epusdt `v2.1.x` 的部署与后台编写，示例镜像版本为 **`v2.1.10`**（撰写时当前稳定版，请以 [Releases](https://github.com/GMWalletApp/epusdt/releases) 的实际最新稳定版为准）。GM Pay 迭代较快，后台菜单名称、配置项默认值、安装向导行为可能随版本变化；文中标注“视版本而定”的部分，请以你实际部署的版本和[官方文档](https://epusdt.com/zh/guide/intro)为准。生产环境建议固定版本并记录镜像 digest，不要直接使用 `latest`。
>
> Sub2API 的 `GM Pay` 服务商**只对接现行 GMPay v1 API**，不兼容 BEpusdt 或旧版 EPUSDT 的旧接口（如 `/api/v1/order/create-transaction`、MD5 签名）。从 BEpusdt 迁移前请先阅读[第 6 节](#6-从-bepusdt-迁移)。

**本文覆盖**：独立 USDT 充值的入口与可见性、GM Pay 网关部署与安全加固、GM Pay 后台配置、Sub2API 后台配置、精确金额与到账速度、从 BEpusdt 迁移、上线验收与故障排查。Sub2API 支付系统的通用设置（金额范围、订单超时、帮助信息等）见 [PAYMENT_CN.md](PAYMENT_CN.md)。

---

## 目录

- [1. 适用范围与前置条件](#1-适用范围与前置条件)
- [2. 架构与支付流程](#2-架构与支付流程)
- [3. 部署 GM Pay 网关](#3-部署-gm-pay-网关)
- [4. 在 Sub2API 后台配置 GM Pay](#4-在-sub2api-后台配置-gm-pay)
- [5. 精确金额、0.01 与到账速度](#5-精确金额001-与到账速度)
- [6. 从 BEpusdt 迁移](#6-从-bepusdt-迁移)
- [7. 上线验收清单](#7-上线验收清单)
- [8. 故障排查](#8-故障排查)
- [9. 运维、备份与安全](#9-运维备份与安全)
- [10. 参考链接](#10-参考链接)

---

## 1. 适用范围与前置条件

### 1.1 工作方式

- **入口形态**：独立侧边栏菜单 **「USDT充值」**（`/usdt-recharge`），不是常规充值页里的支付方式按钮；菜单显示哪些界面语言可在后台配置（默认仅英文，见 [4.2](#42-开启支付与-usdt-独立充值)）。常规充值页与支付方式列表始终不包含 USDT。
- **资金路径**：用户 → 区块链网络（USDT）→ 你在 GM Pay 中配置的收款地址。GM Pay 是非托管网关，只观察收款地址到账，不保存私钥；Sub2API 不接触链上资金。
- **下单金额**：Sub2API 以 GM Pay 实例配置的法币创建订单（`currency` 为 `CNY` 或 `USD`，向 GM Pay 提交对应小写 `currency` 与订单法币实付金额 `pay_amount`，含既有费率/优惠）。GM Pay 按自己的汇率把该法币换算成 USDT，并在收银台显示精确的 `actual_amount`。
- **入账金额**：Sub2API 以原法币订单金额和既有充值倍率/优惠为用户入账；USDT 实付数量仅用于展示、对账与审计，不会按 USDT 数量直接折算余额。
- **不使用 EPay 兼容模式**：Sub2API 直接调用 GMPay v1 的 `create-transaction` 创建**占位订单**（`token` 与 `network` 均留空，状态 `4`），由用户在 GM Pay 收银台自行选择网络与币种，再按收银台显示的金额付款。
- **与常规支付解耦**：USDT 不会出现在常规 `/api/v1/payment` 的支付方式与限额中；常规 `POST /api/v1/payment/orders` 会拒绝 `usdt`（`USDT_RECHARGE_REQUIRED`）。独立充值使用专用接口 `GET /api/v1/usdt-recharge/config` 与 `POST /api/v1/usdt-recharge/orders`，订单查询、主动验单、取消与结果页复用既有通用接口与 `/payment/result`。

### 1.2 前置条件

| 项目 | 要求 |
|------|------|
| Sub2API 支付设置 | **USDT 独立充值**开关已开启，且当前界面语言已勾选（默认仅英文）；已添加并启用至少一个 **GM Pay（USDT）** 服务商实例。USDT 充值的金额范围、倍率、手续费、订单超时、优惠和帮助内容在 USDT 卡片内独立配置，与常规支付开关及常规充值参数无关 |
| 界面语言 | 菜单与页面仅在已勾选的语言下显示；默认 `["en"]`（中文默认隐藏），可按需同时勾选 `en`、`zh` |
| GM Pay 域名 | 一个买家可访问的公网 **HTTPS** 域名（生产环境必须使用 HTTPS），例如 `https://pay.example.com`；TLS 证书有效 |
| Sub2API 域名 | 已通过公网暴露（生产使用 HTTPS），且 **GM Pay 服务器能够访问** `https://<Sub2API 域名>/api/v1/payment/webhook/gmpay`；结果页 `https://<Sub2API 域名>/payment/result` 可正常打开 |
| 收款地址 | 每个要启用的网络至少 1 个（建议 2 个以上）由你控制的 USDT 收款地址；请确认网络与地址格式匹配 |
| 服务器 | 可运行 Docker / Docker Compose 的主机，以及用于 TLS 终止的反向代理（Nginx / Caddy 等） |
| 商户凭证 | 在 GM Pay 后台创建的 API 密钥（`PID` + `Secret Key`） |
| 时间同步 | 部署 GM Pay 的主机建议开启 NTP，避免 TLS、回调重试和过期时间出现偏差 |

> 生产环境请使用 HTTPS。GM Pay 校验回调地址时接受公网可达的 HTTP(S) 地址，但会拒绝 `localhost`、私有 IP、链路本地/云元数据地址及无法解析的域名；官方接入说明还要求回调地址使用 HTTPS、不能是 IP 且证书有效。
>
> 自托管部署请同时完成[第 9.4 节](#94-安全加固自托管部署)的安全加固（仅绑定回环地址、独立收银台域名、管理后台不暴露公网等）。

### 1.3 支持范围与限制

| 项目 | 说明 |
|------|------|
| 服务商类型 | **GM Pay（USDT）**，配置键 `gmpay`（仅用于独立 USDT 充值） |
| 用户入口 | 侧边栏独立菜单 **「USDT充值」**（`/usdt-recharge`）；不在常规充值页/支付方式列表中出现 |
| 支付类型 | `usdt`（仅供独立充值流程；常规 `POST /api/v1/payment/orders` 会拒绝并返回 `USDT_RECHARGE_REQUIRED`） |
| 可见语言 | 可配置为 `en`、`zh`（默认 `["en"]`，建议当前部署仅英文）；菜单文案：中文「USDT充值」，英文「USDT Recharge」 |
| 专用接口 | `GET /api/v1/usdt-recharge/config`（页面配置与可用性）、`POST /api/v1/usdt-recharge/orders`（创建充值订单） |
| 下单币种 | **CNY 或 USD**（由 GM Pay 服务商实例的“支付币种 / `currency`”配置决定，默认 `CNY`）；由 GM Pay 按自身汇率换算为 USDT 等代币展示。CNY 模式适合站内人民币计价（如 1 CNY 记 1 USD 余额）；USD 模式适合站内美元计价、1 USDT = 1 USD 的站点 |
| 可选网络 | 由 GM Pay 收银台决定。常见：TRON（`tron`）、Solana（`solana`）、BNB Smart Chain（API 网络 ID 为 `binance`）；实际以收银台和 `/payments/gmpay/v1/config` 返回为准 |
| 回调 | `POST https://<Sub2API 域名>/api/v1/payment/webhook/gmpay`（JSON，HMAC-SHA256 签名） |
| 同步返回页 | `https://<Sub2API 域名>/payment/result` |
| 自动退款 | **不支持**。GM Pay 商户 API 目前没有退款接口；请为 GM Pay 实例关闭退款，退款按人工方式处理 |
| 资金托管 | 不托管；GM Pay 只观察收款地址，链上资金直达商户钱包 |
| 旧版兼容性 | 仅支持 GMPay v1 API；不兼容 BEpusdt / 旧版 EPUSDT 接口，参见[第 6 节](#6-从-bepusdt-迁移) |

---

## 2. 架构与支付流程

### 2.1 组件关系

```mermaid
flowchart LR
    U["用户浏览器"] -->|"1. 侧边栏点击「USDT充值」"| FE["Sub2API 独立 USDT 充值页<br/>/usdt-recharge"]
    FE -->|"GET /api/v1/usdt-recharge/config"| BE["Sub2API 后端"]
    FE -->|"POST /api/v1/usdt-recharge/orders"| BE
    BE -->|"POST /payments/gmpay/v1/order/create-transaction<br/>创建 status=4 占位订单"| GM["GM Pay 网关"]
    GM -->|"trade_id / payment_url / expiration_time"| BE
    FE -->|"2. 新标签页打开收银台（移动端当前页）"| C["GM Pay 收银台<br/>/cashier/{trade_id}"]
    C -->|"选择网络与 USDT<br/>POST /pay/switch-network"| GM
    GM -->|"显示 actual_amount、地址、二维码、倒计时"| C
    U -->|"3. 按显示金额转账"| CHAIN["区块链网络"]
    CHAIN -->|"扫链检测"| SC["ChainScanner<br/>（默认内置）"]
    SC --> GM
    GM -->|"4. 支付成功后的签名回调<br/>POST /api/v1/payment/webhook/gmpay"| BE
    BE -->|"5. 验签 + 二次确认<br/>GET /pay/check-status/{trade_id}"| GM
    BE -->|"PAID → 入账 → COMPLETED"| DB[("Sub2API 数据库")]
    FE -->|"6. 约每 2～3 秒 POST /api/v1/payment/orders/verify"| BE
    BE -->|"主动查单（回调延迟兜底）"| GM
```

> 常规充值页（`/purchase`）与常规支付方式列表不参与上述流程，也不会展示 USDT；`POST /api/v1/payment/orders` 会拒绝 `usdt` 订单。

### 2.2 支付流程

```text
用户登录 Sub2API，在侧边栏点击「USDT充值」（/usdt-recharge）
  → 页面加载 GET /api/v1/usdt-recharge/config；仅当独立充值已开启、当前界面语言可见且存在可用 GM Pay 服务商时可下单（不依赖常规支付开关）
  → 用户输入/选择法币金额（CNY 或 USD，随实例“支付币种”显示 ¥ 或 $），页面按既有规则展示手续费、优惠/赠送与预计到账；提交 POST /api/v1/usdt-recharge/orders
     Sub2API 创建本地订单 (PENDING)，调 GM Pay 创建占位订单 (status=4，token/network 留空)
    提交 pid、order_id、currency=cny|usd、amount、notify_url、redirect_url、name、callback_version=2、signature
    保存 trade_id 与收银台地址，本地过期时间对齐 GM Pay expiration_time
  → 用户在新标签页（移动端当前页）打开 GM Pay 收银台，选择网络与 USDT
    GM Pay 补全订单 (status=1)，锁定收款地址与 actual_amount，展示金额、地址、二维码和倒计时
  → 用户按收银台显示的精确金额转账
    ChainScanner 发现匹配转账 → status=5（确认中；达到确认数并通过二次核验）→ status=2（已支付）
  → GM Pay 发送 POST JSON 签名回调至 /api/v1/payment/webhook/gmpay
    Sub2API 验签（HMAC-SHA256、pid、金额）→ 调 check-status 二次确认 → 记录 crypto_* → PAID → 入账 → COMPLETED
  ⇢ 兜底：前端在订单 PENDING 时约每 2～3 秒调用 /api/v1/payment/orders/verify；后台任务每 60 秒对账
  ⇢ 结果页：用户从 GM Pay 返回或重新打开 /payment/result 时继续确认订单状态；订单查询/取消复用通用 /api/v1/payment/orders 接口
```

### 2.3 GM Pay 订单状态与 Sub2API 处理

| GM Pay 状态 | 含义 | Sub2API 的查询结果 / 处理 |
|-------------|------|---------------------------|
| `1` | 等待支付 | 继续等待 |
| `2` | 支付成功 | 视为已支付，进入入账流程 |
| `3` | 已过期 | 不触发入账；Sub2API 本地订单到期后按过期规则处理（过期前会先查上游） |
| `4` | 等待选择支付网络/币种 | 占位订单，继续等待用户操作 |
| `5` | 已发现匹配转账，正在确认 | 继续等待（确认数 / 二次核验中） |
| `6` | 查无交易或转账与订单不符，待管理员复核 | 继续等待；需在 GM Pay 后台人工处理（例如核对后标记已支付/关闭），处理完成前不会自动入账 |

> Sub2API 本地订单状态仍使用既有定义：`PENDING`（待支付）→ `PAID`（已支付）→ `COMPLETED`（已入账）；入账期间可能短暂出现 `PAID`/`RECHARGING`。详情见 [PAYMENT_CN.md](PAYMENT_CN.md#订单状态说明)。

### 2.4 涉及的地址与接口

| 用途 | 地址 / 接口 | 配置位置 |
|------|-------------|----------|
| Sub2API 独立充值页面 | `https://sub.example.com/usdt-recharge` | 侧边栏「USDT充值」菜单 |
| Sub2API 独立充值配置 | `GET https://sub.example.com/api/v1/usdt-recharge/config` | 独立充值页加载（需登录） |
| Sub2API 独立充值下单 | `POST https://sub.example.com/api/v1/usdt-recharge/orders` | 独立充值页提交（需登录） |
| Sub2API 通用订单接口 | `GET /api/v1/payment/orders/:id`、`POST /api/v1/payment/orders/verify`、`POST /api/v1/payment/orders/:id/cancel`、`GET /api/v1/payment/orders/my` | 独立充值页、结果页、订单页与后台对账复用 |
| GM Pay API Base | `https://pay.example.com` | Sub2API 服务商配置 `apiBase` |
| GM Pay 收银台 | `https://pay.example.com/cashier/{trade_id}` | 由 GM Pay 返回或 `cashierOrigin` 拼接 |
| GM Pay 公开配置检查 | `GET https://pay.example.com/payments/gmpay/v1/config` | 排查用 |
| GM Pay 创建订单 | `POST https://pay.example.com/payments/gmpay/v1/order/create-transaction` | Sub2API 后端调用 |
| GM Pay 查单 | `GET https://pay.example.com/pay/check-status/{trade_id}` | Sub2API 后端查单/二次确认 |
| GM Pay 收银台数据 | `GET https://pay.example.com/pay/checkout-counter-resp/{trade_id}` | Sub2API 已支付时读取法币/代币金额与网络 |
| Sub2API 异步通知 | `POST https://sub.example.com/api/v1/payment/webhook/gmpay` | GM Pay 每笔订单的 `notify_url` |
| Sub2API 同步跳转 | `https://sub.example.com/payment/result` | GM Pay 每笔订单的 `redirect_url` |
| GM Pay 后台 | 仅管理员可达的私有地址或 SSH 隧道，例如 `http://127.0.0.1:8000/sign-in`；首次初始化 `/install` | 浏览器（不要暴露在公开收银台域名） |
| GM Pay 后台页面 | `/addresses`、`/chains`、`/rpc`、`/keys`、`/orders`、`/settings/pay`、`/settings/system` | 以所部署版本菜单为准 |

> 上表中的域名均为示例：`pay.example.com` 指你的 GM Pay 网关，`sub.example.com` 指你的 Sub2API 站点。请勿在公网回调/收银台地址中使用 `localhost`、内网 IP 或 `.local` 域名；管理后台则相反，应只在回环地址、私有网络或 SSH 隧道后访问（见 [9.4](#94-安全加固自托管部署)）。

---

## 3. 部署 GM Pay 网关

> 本节以官方镜像 `gmwallet/epusdt` 和 Docker Compose 为例，版本示例为当前稳定版 `v2.1.10`。升级、迁移或使用其他版本前，请先阅读对应 Release 说明和 [官方 Docker 部署文档](https://epusdt.com/zh/guide/installation/docker)；不同版本的镜像入口脚本、存储布局和安装向导行为**可能不同**。

### 3.1 准备目录与版本

在 Docker 主机上选一个私有目录（示例 `/opt/gmpay`），数据放到独立持久化目录，不放在 Web 根目录：

```sh
sudo mkdir -p /opt/gmpay/runtime/epusdt
sudo chown -R "$USER":"$USER" /opt/gmpay
cd /opt/gmpay
umask 077
```

建议固定一个稳定发布版本（例如 `v2.1.10`），不要在生产直接使用 `latest`，并记录所选镜像 tag / digest，方便回滚；生产环境建议把 digest 一并固定到 `image:`（例如 `gmwallet/epusdt:v2.1.10@sha256:...`），避免 tag 被重新推送后行为变化。版本与架构请对照：

- [GitHub Releases](https://github.com/GMWalletApp/epusdt/releases)
- [Docker Hub：gmwallet/epusdt](https://hub.docker.com/r/gmwallet/epusdt/tags)

拉取后记录实际 digest：

```sh
docker pull gmwallet/epusdt:v2.1.10
docker image inspect --format='{{index .RepoDigests 0}}' gmwallet/epusdt:v2.1.10
```

### 3.2 Docker Compose 配置

在 `/opt/gmpay` 下创建 `compose.yaml`：

```yaml
services:
  epusdt:
    # 按发布页选择稳定版本并建议固定 digest（见 3.1）；升级前请阅读对应 Release 说明
    image: gmwallet/epusdt:v2.1.10
    container_name: epusdt
    restart: unless-stopped
    ports:
      # 反向代理在宿主机时，只监听回环地址即可；如代理在 Docker 网络中，请改为共享网络或按需映射
      - "127.0.0.1:8000:8000"
    environment:
      # 应用配置、SQLite 数据库与内置扫描器数据都保存在 /app/runtime
      EPUSDT_CONFIG: /app/runtime/.env
      # 买家可访问的公开收银台地址；必须与反向代理的 HTTPS 域名一致
      APP_URI: https://pay.example.com
      # 独立收银台域名：与 APP_URI 相同。设置后该域名只提供公开收银台路径，
      # 管理后台/安装向导等非公开路径会返回 404（详见 3.3 与 9.4）
      CASHIER_SCRIPT_ORIGIN: https://pay.example.com
      # 可选：反向代理的 IP / CIDR，用于识别真实客户端 IP（按实际代理地址填写）
      # HTTP_TRUSTED_PROXIES: 127.0.0.1/32
      # 首次安装不要设置 EPUSDT_INSTALL=false；需要保持/重开安装向导时按所部署版本说明处理
    volumes:
      - ./runtime/epusdt:/app/runtime
    # 生产安全加固（只读根文件系统、裁剪能力、禁止提权）见 9.4
```

> **关于安装向导（`install`）**：当前官方镜像的首次启动模板通常以 `install=true` 运行，完成初始化后会把 `install=false` 写回 `/app/runtime/.env`。如果你使用的 Compose 文件或环境变量把 `EPUSDT_INSTALL` 设为 `false`，就会跳过 `/install` 向导；首次安装时请勿这样设置。不同版本对 `EPUSDT_INSTALL` 的处理可能不同，启动后请通过 SSH 隧道或私有管理地址检查 `/install` 或 `/sign-in` 页面。
>
> 如果使用仓库自带的 `docker-compose.yaml`，其端口变量是 `EPUSDT_PORT`（默认 `8000`），且可能包含 `build:` 和额外环境变量；也可以直接使用上面的精简配置对接官方镜像。

启动并查看日志：

```sh
cd /opt/gmpay
docker compose config --quiet
docker compose pull epusdt
docker compose up -d --no-build epusdt
docker compose logs --tail=100 epusdt
```

在宿主机验证网关已监听（初始化前可能返回安装页/默认数据，初始化后再以 JSON 配置为准）：

```sh
curl -fsS http://127.0.0.1:8000/payments/gmpay/v1/config
```

### 3.3 反向代理与 HTTPS

将 `https://pay.example.com` 反向代理到 `http://127.0.0.1:8000`。Nginx 示例：

```nginx
server {
    listen 443 ssl http2;
    server_name pay.example.com;

    ssl_certificate     /etc/letsencrypt/live/pay.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/pay.example.com/privkey.pem;

    # 防御性规则：公开收银台域名不暴露管理后台、安装向导与内部 API。
    # 配合 CASHIER_SCRIPT_ORIGIN，GM Pay 自身也会在该域名拒绝非公开路径。
    location ~ ^/(admin|api|install|sign-in)(/|$) {
        return 404;
    }

    location / {
        proxy_pass http://127.0.0.1:8000;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_http_version 1.1;
    }
}
```

注意事项：

- `APP_URI` 必须是买家浏览器实际访问的 HTTPS 地址（例如 `https://pay.example.com`）；如果后台/数据库里存了旧地址，收银台链接或返回链接可能指向错误地址。
- 为公开收银台分配**专用 HTTPS 主机名**（如 `pay.example.com`），并将 `APP_URI` 与进程环境变量 `CASHIER_SCRIPT_ORIGIN` 都设为该地址。设置 `CASHIER_SCRIPT_ORIGIN` 后，GM Pay 在该域名只提供公开收银台相关路径（`/cashier/`、`/payments/`、`/pay/`、静态资源等），其余路径（含管理后台、安装向导）返回 404；同时保留上面的反向代理拒绝规则作为纵深防御。
- 如果暂时无法在应用层设置 `CASHIER_SCRIPT_ORIGIN`，更稳妥的做法是在反向代理上按公开收银台路径做白名单：只放行 `/cashier/`、`/payments/`、`/pay/` 与静态资源（`/assets/`、`/images/`、`/static/` 等），其余路径（包括管理后台 SPA 页面与 API）一律返回 404。
- 管理后台不要挂在公开收银台域名上：请使用独立的管理主机名（仅 VPN/白名单可达），或仅通过 SSH 隧道访问 `127.0.0.1:8000`（见 [9.4](#94-安全加固自托管部署)）。
- 反向代理应保留原始 `Host`；如应用需要识别真实客户端 IP，再配置 `http_trusted_proxies` / `HTTP_TRUSTED_PROXIES`。
- 如果反向代理与 GM Pay 都在 Docker 网络中，请把代理指向服务名与容器端口（如 `http://epusdt:8000`），而不是宿主机的 `127.0.0.1`；此时 `ports` 可以只绑定回环或按需暴露。
- 若使用 Caddy，等价配置为 `pay.example.com { reverse_proxy 127.0.0.1:8000 }`，并确认 `APP_URI=https://pay.example.com`；同样需要限制管理/安装路径。
- 如果你使用「收银台客服脚本」或独立收银台域名，请按 [docker-RUN.md](https://github.com/GMWalletApp/epusdt/blob/master/wiki/docker-RUN.md) 将 `APP_URI` 与 `CASHIER_SCRIPT_ORIGIN` 设为同一公开收银台 origin；Sub2API 接入本身不依赖客服脚本功能，但这些设置同时提供了管理后台隔离能力。

### 3.4 首次启动与初始化

1. 通过 SSH 隧道或仅管理员可达的私有地址打开 `/install`（**不要**把安装向导暴露在公开收银台域名上）。例如：

   ```sh
   ssh -L 8000:127.0.0.1:8000 user@your-gateway-host
   # 然后在本地浏览器打开 http://127.0.0.1:8000/install
   ```

   向导里的 `App URI` 仍要填写最终的公开 HTTPS 地址 `https://pay.example.com`。
2. 按向导填写并提交：
   - **App URI / 公开地址**：`https://pay.example.com`
   - **监听地址 / 端口**：容器内为 `0.0.0.0:8000`（与 Compose 映射一致）
   - **运行时目录**：`/app/runtime`
   - **订单过期时间（分钟）**：`10`
   - **最大回调重试次数**：建议 `5`（见 [5.3](#53-到账速度优化)）
   - 其余字段保持默认或按需填写
3. 提交后保存页面显示的初始 `admin` 密码，并立即在 **账户密码**（`/account/password`）修改为独立强密码；后续管理后台同样通过 SSH 隧道或私有管理地址访问（如 `http://127.0.0.1:8000/sign-in`），不要把 `/sign-in` 暴露在公开收银台域名。
4. 确认初始化已完成：通过同一私有地址刷新 `/install` 不再出现安装表单；`./runtime/epusdt/.env` 中 `install=false` 且 `app_uri=https://pay.example.com`；`curl -fsS https://pay.example.com/payments/gmpay/v1/config` 返回有效 JSON。

> 版本提示：某些镜像/Compose 组合会跳过安装向导；如果你的版本不出现 `/install`，请按该版本官方文档手动初始化管理员与配置。无论哪种方式，确认数据落到了持久化卷 `./runtime/epusdt`，并验证容器重建后配置和订单仍在。
>
> 全新安装还会预置一个名为 `default` 的商户 API 密钥（PID 通常为 `1000`）。请按 [3.6.5](#365-创建商户-api-密钥pid--secret) 为 Sub2API 新建专用密钥，并在切换验证后停用/删除默认密钥。

### 3.5 运行时配置（订单过期与回调重试）

GM Pay 的订单过期和回调重试参数在运行时 `.env` 中配置（宿主机路径为 `/opt/gmpay/runtime/epusdt/.env`；容器内为 `/app/runtime/.env`）。建议重点确认：

> **不要用下面的片段覆盖整个 `.env`**。请在你现有的 `/app/runtime/.env` 中逐项确认/修改（保留向导生成的 `app_name`、`jwt_secret`、`static_path`、日志等其他配置）。

```dotenv
app_uri=https://pay.example.com
http_listen=0.0.0.0:8000
runtime_root_path=/app/runtime
sqlite_database_filename=/app/runtime/epusdt.db
install=false

# 订单过期时间（分钟）。建议 10 分钟，与 Sub2API 订单超时和前端倒计时协调
order_expiration_time=10
# 回调失败后最多重试次数。建议 5，避免网络抖动造成漏单
order_notice_max_retry=5
# 回调重试的基础间隔（秒），按指数退避，单次最大 5 分钟
callback_retry_base_seconds=5
```

修改后重启网关：

```sh
cd /opt/gmpay
docker compose restart epusdt
docker compose logs --tail=50 epusdt
```

说明：

- 初始化向导中也会填写 `order_expiration_time` 与 `order_notice_max_retry`；不同版本还可能把部分参数放到后台界面的系统配置中。若后台界面也能修改，请以**实际生效值**为准；`.env` 修改后需要重启进程。
- `order_notice_max_retry=0` 表示不重试；生产环境建议至少设置为 `3`～`5`。
- 当前版本默认使用**内置 ChainScanner**，无需额外部署扫描器。`chainscanner_url` 留空即内置模式；使用外部扫描器属于可选高级部署，参见[官方 docker-RUN.md](https://github.com/GMWalletApp/epusdt/blob/master/wiki/docker-RUN.md)。
- 当前版本支持 `EPUSDT_READ_ONLY=true` 将网关容器根文件系统挂载为只读（`/app/runtime` 仍需可写）；升级镜像、保存配置前请确认你的版本和入口脚本支持，详见官方升级说明。

### 3.6 GM Pay 后台配置

以下菜单名称以当前版本的中文后台为例（括号内为页面路径，便于在版本差异时定位）。若菜单名称不同，按功能寻找对应页面。

#### 3.6.1 添加收款地址（建议每个网络多个）

1. 进入 **财务 → 地址管理**（`/addresses`）。
2. 选择网络（例如 `tron`、`solana`、`binance`），填写你控制的 USDT 收款地址并保存；可添加备注（如“主钱包”）。
3. 对每个计划启用的网络至少添加 1 个地址，**建议 2 个以上**，以降低同地址同金额冲突（见[第 5.2 节](#52-为什么有时会多-001碰撞调整)）。
4. 地址仅用于观察链上到账，请确认网络与地址格式正确；同一地址不要填错网络。

> 提示：GM Pay 支持批量导入地址（不同版本入口不同）；地址格式错误会被拒绝。启用前先用小额测试。

#### 3.6.2 启用链与币种

1. 进入 **区块链 → 链与代币**（`/chains`）。
2. 启用需要用到的网络，并启用对应网络下的 **USDT** 代币；核对合约地址、精度（decimals）与最小金额，不要随意修改预置的 USDT 合约地址和精度。
   - 例如当前版本预置的 TRON USDT 合约为 `TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t`（6 位小数）；Solana 为 `Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB`（6 位小数）；BSC（网络 ID `binance`）为 `0x55d398326f99059fF775485246999027B3197955`（18 位小数）。**实际以你部署版本的预置值和官方网络文档为准**。
3. 检查链的 **最小确认数（`min_confirmations`）**：当前版本默认 TRON、Solana 等为 1，BSC、Ethereum 等为 3；可按风险偏好调整（见[5.3](#53-到账速度优化)）。
4. 只启用你实际有收款地址、且确认可用的网络；未启用的网络不会出现在收银台。

> 支持的链与代币映射、合约地址和默认确认数见[官方文档](https://epusdt.com/zh/guide/intro)；以 `GET /payments/gmpay/v1/config` 返回的 `data.supported_assets` 为准。

#### 3.6.3 配置汇率与金额精度

1. 进入 **系统 → 系统配置 → 支付配置**（`/settings/pay`）。
2. 配置 **汇率模式**：`fixed`（固定汇率）或 `auto`（从汇率 API 自动刷新）；固定模式下维护 `rate.forced_rate_list`（键为法币 base、值为代币汇率，如 `{"cny":{"usdt":0.14970059880239522},"usd":{"usdt":1}}`）。当前版本内置默认 CNY→USDT 汇率约为 `1/6.8 ≈ 0.1471`（即 100 CNY ≈ 14.71 USDT），**请按你的实际定价策略调整并核对**。
   - **CNY 模式（人民币计价站点）**：配置 `cny.usdt`，例如 `1/6.68 ≈ 0.14970059880239522`，表示 `1 USDT = 6.68 CNY`；按 2 位金额精度，`10 CNY → 1.50 USDT`、`100 CNY → 14.97 USDT`。
   - **USD 模式（美元计价站点、1 USDT = 1 USD）**：配置 `usd.usdt = 1`，表示 `1 USD → 1 USDT`，`10 USD → 10.00 USDT`。如果同一个 GM Pay 网关同时服务 CNY 与 USD 两个站点，请在 `rate.forced_rate_list` 中**同时配置 `cny` 与 `usd` 两个 base**；每个站点的订单币种必须与对应 base 一致，否则 GM Pay 会报汇率/金额相关错误。
   - 使用 `auto` 模式时，请确认汇率 API 能返回对应法币 base（`cny` / `usd`）的 USDT 汇率，并在调整后用小额订单核对 `actual_amount`。
3. 如使用自动汇率，填写 `rate.api_url`、缓存时间（默认 300 秒），并确认汇率服务可访问；自动刷新失败时通常会沿用缓存。
4. 检查 **金额精度**（`system.amount_precision`，2～6，默认 2）：
   - 精度越低（默认 2 位），金额越简短，但同金额碰撞概率相对更高；
   - 提高到 4～6 位可降低碰撞概率和递增幅度，但用户需要按更多小数位付款，请结合钱包体验权衡。
5. 保存后，用一个小额测试订单核对收银台显示的 `actual_amount` 是否与你的预期一致。

> 汇率直接决定用户实际支付的 USDT 数量；更改汇率只影响新订单，不影响已创建订单的 `actual_amount`。请在每次调整后重新做小额验证。

#### 3.6.4 节点与扫描器（推荐）

- 当前版本默认随网关启动**内置 ChainScanner**，并自带公共节点；通常无需单独部署扫描器。
- 建议在 **区块链 → 节点管理**（`/rpc`）为常用网络配置可靠节点和兜底节点（尤其是 Solana、TON、Plasma 等高频网络），并关注节点健康与扫描进度。
- 在 **系统 → 系统配置 → 系统日志**（`/settings/system`，不同版本可能位于其他系统设置页）中有 **入账前二次核验** 开关（对应 `system.strict_payment_verification`，当前版本默认开启）：开启后，对新匹配的转账会在入账前通过另一节点查询交易哈希，查到即通过二次核验；两种模式都会检查确认深度并匹配订单。其速度取舍见 [5.3](#53-到账速度优化)。
- 在 **订单管理**（`/orders`）中可查看订单状态、扫链进度和回调状态；遇到待人工复核（状态 `6`）的订单，按提示保留订单号与交易哈希并在后台处理。

#### 3.6.5 创建商户 API 密钥（PID + Secret）

1. 进入 **系统 → 支付管理**（`/keys`，页面标题可能是“API 密钥”）。
2. 全新安装会预置一个名为 `default` 的 API 密钥（PID 通常为 `1000`）。**不要长期使用默认密钥**：先为 Sub2API 新建专用密钥（如名称 `Sub2API`），完成切换与验证后停用/删除默认密钥。
3. 创建 API 密钥，填写名称（如 `Sub2API`）：
   - **默认回调地址**：可选。Sub2API 每笔订单都会显式传入 `notify_url`，因此这里可以留空；如果填写，应为公网可达地址，生产环境使用 HTTPS 域名（官方接入说明要求回调地址使用 HTTPS、不能是 IP 且证书有效），例如 `https://sub.example.com/api/v1/payment/webhook/gmpay`。
   - **IP 白名单**：可选。若 Sub2API 出口 IP 固定，建议填写；NAT/动态出口 IP 则留空，避免误拦。
4. 保存生成结果：记录 **PID**（以新建专用密钥的实际值为准，不要继续使用预置默认密钥的 PID）和 **Secret Key**。密钥通常只在创建时显示一次，请立即存入密码管理器。
5. 注意：**不要在有待支付订单时轮换、停用或删除 API 密钥**。GM Pay 的订单在创建时会固定签名密钥，商户也应按官方建议保留历史订单对应的验签密钥；同时 Sub2API 在实例存在待处理订单时会拒绝修改 `PID`/密钥/`API 基础地址`/`收银台域名`。

#### 3.6.6 验证可用资产

在任意能访问 GM Pay 公网地址的机器上执行：

```sh
curl -fsS https://pay.example.com/payments/gmpay/v1/config
```

确认：

- HTTP 200 且 `status_code == 200`；
- `data.supported_assets` 中出现你启用的网络与 `USDT`（例如 `tron` → `USDT`、`solana` → `USDT`、`binance` → `USDT`）；
- 如果列表为空或缺少某个网络，回到[3.6.1](#361-添加收款地址建议每个网络多个)／[3.6.2](#362-启用链与币种)检查：链已启用、币种已启用、该网络有可用收款地址，三者缺一不可。

也可以带着订单号查询该订单可选组合：`GET /payments/gmpay/v1/config?trade_id=...`（用于排查特定订单收银台选项）。

### 3.7 升级现有 GM Pay 实例

升级现有 GM Pay 时，保留 `./runtime/epusdt` 持久化目录与配置，先备份再升级；版本相关的存储/数据库迁移要点见 [6.4](#64-已有-epusdt--gm-pay-就地升级)，通用升级步骤见 [9.2](#92-升级流程)。

---

## 4. 在 Sub2API 后台配置 GM Pay

### 4.1 前置检查

在配置 Sub2API 之前，先确认：

1. GM Pay 已按第 3 节完成初始化与安全加固（仅绑定回环地址、管理后台不暴露公网、默认 API 密钥已替换），`https://pay.example.com/payments/gmpay/v1/config` 可正常返回且包含预期资产。
2. Sub2API 侧已具备前置条件：已添加并启用至少一个 **GM Pay（USDT）** 服务商实例；**USDT 独立充值**开关、可见语言及 USDT 独立充值参数在 [4.2](#42-开启支付与-usdt-独立充值) 设置。常规支付开关与常规充值参数不影响 USDT 充值。
3. Sub2API 的公网回调地址可被 GM Pay 服务器访问：

   ```sh
   # 在 GM Pay 所在主机上执行（或任意一台能模拟 GM Pay 出网环境的机器）
   curl -i -X POST https://sub.example.com/api/v1/payment/webhook/gmpay \
     -H 'Content-Type: application/json' -d '{}'
   ```

   期望返回 HTTP 400（验签失败）或类似业务响应（无匹配订单/多实例等情况下也可能是 200），而不是 DNS 失败、连接超时、502 或 HTML 验证页。只要请求能到达 Sub2API 即说明网络可达。
4. 公网 TLS 证书有效。GM Pay 校验 `notify_url` 时接受公网可达的 HTTP(S) 地址，并拒绝 `localhost`、私有 IP、链路本地/云元数据地址及无法解析的域名等（创建订单时报 `10041 通知地址无效` 等错误）；官方接入说明要求回调地址使用 HTTPS、不能是 IP 且证书有效。生产环境请始终使用 HTTPS 域名，不要使用内网域名或仅内网可解析的地址作为回调地址。

### 4.2 开启支付与 USDT 独立充值

进入 Sub2API 管理后台 → **设置** → **支付设置**。**启用支付**是常规支付总开关，可保持关闭；USDT 充值完全独立，不需要打开它。

1. 在 **USDT 独立充值**（英文界面为 **Standalone USDT Recharge**）卡片中：
   - 开启 **启用 USDT 独立充值**：对应设置键 `USDT_RECHARGE_ENABLED`、管理接口字段 `payment_usdt_recharge_enabled`，默认关闭。
   - 在 **菜单显示语言** 中勾选可见语言：对应设置键 `USDT_RECHARGE_LOCALES`、管理接口字段 `payment_usdt_recharge_locales`；仅允许 `en`、`zh`，默认 `["en"]`，空列表会回退为 `["en"]`，非法语言会被拒绝（`INVALID_USDT_RECHARGE_LOCALES`）。仅英文与中文界面会显示该入口，其他界面语言（如日文）不会显示。**当前部署建议只勾选 English，中文保持隐藏**；需要中文入口时再勾选 中文。
   - 菜单文案：中文界面 **「USDT充值」**，英文界面 **USDT Recharge**。
2. 在同一张 **USDT 独立充值** 卡片中配置 USDT 专属参数（对应管理字段 `payment_usdt_recharge_*`、设置键 `USDT_RECHARGE_*`，与常规支付配置互不影响）：
   - 最低金额、最高金额、每日限额（0/留空表示不限制；实际范围还会与 GM Pay 实例限额合并，见 [4.5](#45-多实例与限额可选)）；
   - 余额充值倍率、充值手续费率；
   - 订单超时时间（默认 10 分钟；实际以 GM Pay 收银台过期时间为准，Sub2API 会对齐 GM Pay 返回的过期时间）；
   - 最大待支付订单数；
   - USDT 充值优惠阶梯、活动文案；
   - 帮助图片、帮助文本。
   - 金额单位为已启用 GM Pay 实例的支付币种（CNY 或 USD）。用户实际支付的 USDT 数量由 GM Pay 按汇率换算。
   - 保存校验：最低/最高/每日限额不能为负数，最高金额非 0 时不能小于最低金额；订单超时与最大待支付订单数必须为 >0 的整数。前后端都会拦截非法值。倍率预览会按当前启用的 GM Pay 实例币种显示（CNY 或 USD；无可用实例时用“每 1 单位订单币种”）。
3. 在 **服务商管理** 中添加 GM Pay 服务商实例（见 [4.3](#43-添加-gm-pay-服务商实例)）。服务商管理在 **启用支付** 或 **启用 USDT 独立充值** 开启时显示；GM Pay 类型的可选支付方式为 **USDT**。
4. 常规的 **启用的服务商**（Enabled Providers）中不包含 USDT（无需也无法在此勾选）；常规充值页的支付方式选择器不会出现 USDT。

> **菜单与页面可见条件**：
>
> - 侧边栏 **「USDT充值」** 菜单仅在以下条件全部满足时显示：**启用 USDT 独立充值**已开启、当前界面语言在已勾选语言中。**启用支付**、**禁用余额充值**等常规支付开关不影响 USDT 充值菜单与页面。
> - 打开 `/usdt-recharge` 后，页面还会检查至少存在一个**已启用且支持 `usdt` 的 GM Pay 服务商实例**；缺少可用服务商时，页面显示“USDT 充值暂不可用”而不是下单表单。直接访问未满足可见条件（功能关闭或当前语言未勾选）的 `/usdt-recharge` 会被重定向到仪表盘。
> - 独立充值接口 `GET /api/v1/usdt-recharge/config`：功能开关关闭时返回 `403 USDT_RECHARGE_DISABLED`；开关已开时返回 HTTP 200，`enabled` 恒为 `true`（USDT 充值不受常规支付/余额充值开关影响），`available` 表示是否存在可用的 GM Pay 服务商；无可用服务商或实例币种冲突时 `available=false`。
> - 常规充值/支付接口不再暴露 USDT：`/api/v1/payment/limits` 与支付方式列表不含 `usdt`，`POST /api/v1/payment/orders` 提交 `usdt` 会返回 `USDT_RECHARGE_REQUIRED`。
>
> **关闭开关的行为**：关闭 **启用 USDT 独立充值** 后，菜单隐藏、新的 USDT 订单会被拒绝（已有待支付订单仍可按回调/对账完成或自然过期），但系统**不会自动停用**已有的 GM Pay 服务商实例；管理后台中 GM Pay 服务商卡片会随该开关置灰/不可操作，实例的启用状态保持原样，重新开启开关后继续生效。
>
> **升级与开关迁移**：从旧版本升级后，首次读取支付配置会把旧版当时生效的 USDT 参数一次性快照到 `USDT_RECHARGE_*` 独立键（`USDT_RECHARGE_CONFIG_VERSION=1`），**之后修改常规配置不会再改变 USDT**；新站未经 USDT 配置则使用独立默认值。注意：旧版曾靠“关闭常规支付”或“开启禁用余额充值”来暂停 USDT 的站点，升级后 USDT 不再受这些常规开关约束，若需要暂停 USDT，请**单独关闭「启用 USDT 独立充值」**（或确认其菜单语言未勾选）。
>
> **订单历史与管理入口**：用户端 `/orders` 对所有已登录用户始终可访问（即使两个支付开关都关闭、或当前语言未勾选 USDT），充值语言只控制新的 USDT 充值入口（菜单/页面）。管理员 `/admin/orders` 与 `/admin/orders/dashboard` 在常规支付或 USDT 任一开关开启时即可访问，**不受 USDT 菜单语言限制**；订阅套餐页仍只在常规支付开启时可用。钱包快捷充值入口在纯 USDT 模式下会指向 `/usdt-recharge`，自定义充值链接仍优先。

### 4.3 添加 GM Pay 服务商实例

进入 **设置 → 支付设置 → 服务商管理 → 添加服务商**（服务商管理在启用支付或启用 USDT 独立充值后显示）：

1. **服务商类型**选择 **GM Pay（USDT）**（`gmpay`）。
2. **名称**：自定义，例如 `GM Pay USDT`。
3. **支持的支付方式**：勾选 **USDT**（GM Pay 类型展示的支付方式为 USDT；USDT 不在常规支付方式列表中）。
4. 填写凭证与地址：

| 界面字段 | 配置键 | 必填 | 说明 |
|----------|--------|------|------|
| API 基础地址 | `apiBase` | 是 | GM Pay 网关基础地址（后端可访问），必须是 `http://` 或 `https://`，不能带用户名/密码、query 或 fragment；通常填 `https://pay.example.com`（不要带 `/cashier`、`/payments/...` 等路径）。如果该地址仅供内网访问，请同时填写“收银台域名” |
| PID | `pid` | 是 | GM Pay 后台创建的商户 API 密钥 PID（以你新建专用密钥的值为准，不要继续使用预置默认密钥的 PID） |
| 密钥 | `secretKey` | 是 | 创建 API 密钥时返回的 `secret_key`（Secret Key）；保存后界面不会回显，请确保已备份 |
| 支付币种 | `currency` | 否 | GM Pay 订单法币币种：`CNY`（默认）或 `USD`。CNY 模式按人民币金额下单并由 GM Pay 换算 USDT；USD 模式按美元金额下单并由 GM Pay 换算 USDT。**必须与 GM Pay 后台对应法币的汇率配置一致**：人民币计价站点选 CNY，美元计价且 1 USDT = 1 USD 的站点选 USD |
| 收银台域名 | `cashierOrigin` | 否 | 买家浏览器访问 GM Pay 收银台使用的公开 origin，例如 `https://pay.example.com`。只能填 `scheme://host[:port]`，不能带路径/query/fragment。**如果 API 基础地址是内网地址或容器主机名（如 `http://epusdt:8000`、`http://127.0.0.1:8000`），必须填写此项**，否则用户无法在浏览器打开收银台。若 API 基础地址已是买家可访问的公网地址，可留空 |

5. **异步通知地址（Notify URL）** 与 **同步跳转地址（Return URL）** 会按站点域名自动生成，也可以在界面上分别修改基址：
   - 异步通知地址：`https://<你的 Sub2API 域名>/api/v1/payment/webhook/gmpay`
   - 同步跳转地址：`https://<你的 Sub2API 域名>/payment/result`
   - `Notify URL` 必须是 GM Pay 服务器可访问的公网 HTTP(S) 地址（生产使用 HTTPS；不能是 `localhost`、内网 IP 或云元数据地址），它会在创建 GM Pay 订单时作为 `notify_url` 提交。
6. **退款**：保持关闭（GM Pay 当前不提供自动退款接口；开启后发起退款会失败或产生人工对账负担）。
7. **限额**（可选）：可按实例设置单笔最低/最高金额、每日限额；留空沿用全局配置。
8. 保存并启用实例。

> 说明：
>
> - GM Pay 服务商仅服务独立 USDT 充值，不参与常规支付方式路由；常规支付宝、微信、Stripe、Airwallex 等支付方式不受影响。
> - **收银台域名（Cashier Origin）的作用**：Sub2API 生成收银台链接时，优先使用 `cashierOrigin + "/cashier/" + trade_id`；未配置时依次回退到 GM Pay 返回的 `payment_url`、或 API 基础地址的 origin。若 Sub2API 通过 Docker 内网访问 GM Pay，而用户浏览器需要访问公网域名，用 `apiBase = http://epusdt:8000` + `cashierOrigin = https://pay.example.com` 即可兼顾服务端调用与浏览器跳转。
> - 修改 API 基础地址、PID、密钥、支付币种或收银台域名前，请确认该实例下没有待支付/处理中订单；Sub2API 会阻止这类修改，避免回调验签、汇率口径或查单失败。
> - 若站点域名变更，需同步更新回调基址（Notify/Return URL），否则 GM Pay 会继续叫旧域名或跳回旧页面；变更前先处理完待支付订单。
> - 如配置未通过校验，请根据界面提示修正（例如缺少 `apiBase`/`pid`/`secretKey`、URL 非 http(s)、`cashierOrigin` 带了路径等）。

### 4.4 用户端体验

- **入口**：用户在侧边栏点击独立菜单 **「USDT充值」**（`/usdt-recharge`），而不是在常规充值页选择支付方式。未开启该功能或当前语言未勾选时，菜单不显示；直接访问 `/usdt-recharge` 会被重定向。常规支付开关关闭时不会影响 USDT 入口；`我的订单` 页面在仅启用 USDT 时仍可访问。
- **独立充值页**：页面展示当前余额、金额输入、手续费/优惠/赠送与预计到账、帮助信息等；金额范围、倍率、手续费、优惠、订单超时和帮助内容均来自 USDT 独立配置，并与已启用 GM Pay 实例限额合并。页面面向用户说明“支付方式：USDT”与“按页面显示金额转账”，不展示 GM Pay、GM Pay 收银台等实现细节。
- **收银台到账提醒**：GM Pay 支持「到账提醒」标题与正文，正文支持换行与 `{amount}` 占位符（自动替换为应付金额）。自定义文案只有一份、不会自动翻译；标题/正文留空时会使用 GM Pay 按收银台语言切换的默认文案，但默认文案含 “after fees / 扣除手续费” 表述，且不同语言用户看到的内容不同，不适合 0 手续费的 USDT 充值。**当前部署使用固定双语自定义文案，所有用户看到同一段内容，且不涉及手续费/矿工费表述**：
  - 标题：`到账提醒 / Payment Notice`
  - 正文：`请按页面显示的精确金额 {amount} 转账，少付或多付可能无法自动到账。`（换行）`Please send exactly {amount} as shown above; underpayment or overpayment may not be credited automatically.`
  - 链上网络费由用户钱包在转账时另行支付，不从充值金额中扣除；Sub2API/GM Pay 不额外收取 USDT 充值手续费（USDT 手续费率配置为 0）。
- **下单与收银台**：提交后 Sub2API 创建 `usdt` 余额订单并返回 GM Pay 收银台地址：
  - **桌面端**：在新标签页打开 GM Pay 收银台，并关闭新标签页的 `opener`；若浏览器拦截弹窗，则回退为当前页跳转。
  - **移动端**：直接在当前页跳转到 GM Pay 收银台。
  - 用户在收银台选择网络（例如 BNB Smart Chain、TRON、Solana）与 USDT，再按收银台显示的**精确金额**付款；网络/币种选择、二维码、收款地址、精确金额和倒计时全部由 GM Pay 提供，Sub2API 不在站内渲染收款二维码。
- **等待与到账**：原 Sub2API 页面进入等待支付状态，展示倒计时与“重新打开支付页面”按钮；等待期间前端约每 **3 秒**调用 `POST /api/v1/payment/orders/verify` 主动查单，GM Pay 回调与后台每 60 秒对账共同兜底。
- **结果与记录**：支付成功后结果页/订单展示法币订单金额（CNY 或 USD），并展示 GM Pay 返回的 **USDT 实付数量**与网络标识（订单页显示“USDT 金额”/“USDT 实付”与“网络”，网络按 GM Pay 返回值大写展示，例如 `TRON`、`SOLANA`、`BINANCE`；GM Pay 中 BNB Smart Chain 的 API 网络 ID 为 `binance`）。订单记录同时保存收款地址与交易哈希，便于对账。若用户在 GM Pay 收银台点击“返回商户”，会跳回 `/payment/result` 结果页继续确认订单状态；USDT 订单结果页在待支付时会约每 2 秒刷新并主动查单，最长持续约 30 分钟（以当前前端版本为准）。
- **常规充值**：常规充值页（`/purchase`）与支付方式选择器不包含 USDT，常规支付方式行为保持不变。

> 提示用户：必须**按收银台显示的精确金额**、在倒计时内、在所选网络上转账；不要少付、多付、换网络或使用非 USDT 代币，否则 GM Pay 无法匹配，订单可能进入人工复核。服务商配置弹窗中也会提示默认约 10 分钟有效期与主动轮询。

### 4.5 多实例与限额（可选）

- 同一种服务商可以创建多个 GM Pay 实例，按轮询或最少金额策略负载均衡，并各自设置限额、启停；每个实例通常对应一个 GM Pay 商户 API 密钥。
- 独立充值页与 `GET /api/v1/usdt-recharge/config` 的 `min_amount`/`max_amount` 会综合 **USDT 独立金额范围** 与已启用 GM Pay 实例限额供展示：单笔最低取更严格（更高）的下限，单笔最高取更严格（更低）的上限，`0` 表示不限制。实际校验分为两级：输入金额对站内 `site_*` 限额、折后实付金额对实例 `channel_*` 限额。常规支付的最低/最高金额不参与 USDT 计算。
- 普通场景下无需多实例：GM Pay 自身已支持多收款地址随机分配；优先通过增加收款地址、合理设置过期时间来解决碰撞与容量问题。
- 如果使用多个实例，请分别记录 PID/Secret 与限额，确保每个实例的 GM Pay 网关都可用；任一实例出错时，落在该实例上的订单会创建失败。

---

## 5. 精确金额、0.01 与到账速度

### 5.1 Sub2API 如何计算金额与入账

1. 用户在独立 USDT 充值页（`/usdt-recharge`）输入/选择金额；页面通过 `GET /api/v1/usdt-recharge/config` 获取当前站点的法币币种（`currency`，来自 GM Pay 实例配置）、金额范围、倍率、手续费率与优惠阶梯，并按既有规则展示实付金额、优惠/赠送与预计到账。页面金额符号会随 `currency` 显示为 `¥`（CNY）或 `$`（USD）。
2. Sub2API 把订单的法币实付金额（`pay_amount`，写成 `amount` 参数）提交给 GM Pay，**不提交 USDT 数量**。GM Pay 按订单 `currency` 对应的汇率与精度计算代币数量。
3. 用户在收银台选择网络与 USDT 后，GM Pay 计算并展示 `actual_amount`（实际应付 USDT 数量），用户按此金额转账。
4. GM Pay 回调/查单返回法币 `amount`（CNY 或 USD）和链上 `actual_amount` 等；Sub2API 用订单法币金额与本地 `pay_amount` 核对，并二次确认上游确已支付后入账。
5. 入账仍按 Sub2API 的订单金额（输入法币金额）与 **USDT 独立配置的倍率/优惠** 执行；**USDT 实付数量只用于展示、核对和审计**，不会参与余额折算。站内余额始终按 USD 记账：`到账余额 = 输入金额 × USDT 充值倍率`（再叠加 USDT 优惠）。因此：
   - **CNY 计价站点（hahacode 类）**：站点把 1 CNY 记作 1 USD（倍率 1.0 或 1.01），用户输入 `10 CNY` 时到账 `$10.00`（倍率 1.0）；GM Pay 按 `cny.usdt` 汇率收取 USDT（如 `1 USDT = 6.68 CNY` 时约 `1.50 USDT`，按 2 位金额精度）。
   - **USD 计价站点（milorouter 类，1 USDT = 1 USD）**：GM Pay 实例“支付币种”选 `USD`，GM Pay 配置 `usd.usdt = 1`，充值倍率设为 `1.0`；用户输入 `$10` 时到账 `$10.00`，收银台应付 `10.00 USDT`。

示例（仅示意，假设无额外费率/优惠，汇率以实际配置为准）：
   - CNY 模式：用户充值 `100 CNY`，GM Pay 汇率为 `1 CNY = 1/6.68 ≈ 0.1497006 USDT`、金额精度为 2，则提交给 GM Pay 的 `amount` 为 `100`，收银台 `actual_amount` 约为 `14.97 USDT`；用户支付 `14.97 USDT`，Sub2API 按 `100 CNY` 订单及既有倍率入账。
   - USD 模式：用户充值 `$10`，GM Pay 汇率为 `1 USD = 1 USDT`、金额精度为 2，则提交 `amount = 10`、`currency = usd`，收银台 `actual_amount` 为 `10.00 USDT`；用户支付 `10 USDT`，Sub2API 按 `$10` 订单及倍率 `1.0` 入账 `$10.00`。

> 法币→USDT 汇率和金额精度都在 GM Pay 侧配置；Sub2API 不做二次加价或汇率换算，只把所选法币金额原样提交给 GM Pay。**GM Pay 实例的支付币种必须与 GM Pay 汇率表中的 base 对应**（CNY 站点用 `cny` 汇率、USD 站点用 `usd` 汇率），否则会出现汇率缺失、金额不符或 `currency mismatch`。调整 GM Pay 汇率会改变新订单的 USDT 数量，请提前核对。
>
> **两级金额校验**：站内“输入金额”按 USDT 独立最低/最高金额校验；GM Pay 实例的单笔限额按**折后实付金额（含手续费）**单独校验，二者不能混用。`GET /api/v1/usdt-recharge/config` 同时返回合并展示范围 `min_amount`/`max_amount`、站内输入范围 `site_min_amount`/`site_max_amount` 与实例实付限额 `channel_min_amount`/`channel_max_amount`。例如输入 100、满 100 打五折：100 命中站内范围即可通过输入校验，而折后实付 50 低于实例最低 60 时会在提交前提示“折后实付金额不能低于渠道最低限额”，与后端负载均衡校验一致。常规充值的最低/最高金额、倍率、手续费、优惠、订单超时和帮助内容均不参与 USDT 充值的计算与展示。
>
> **手续费与优惠口径**：手续费按支付币种最小单位向上取整到分，前端与后端使用一致的定额计算（例如 11 USD、手续费 5% → 手续费 0.55、实付 11.55；不会出现 11.56）。手续费率最多 2 位小数，0.29%、1.10%、1.15%、2.30% 等均可保存。
>
> **额度统计口径**：USDT 与常规充值完全分开统计、互不占用。**待支付上限**只统计同一渠道族的待支付订单（USDT 只数 USDT，常规只数常规）。**每日限额**只统计当日已支付/入账的**余额充值**订单，按同一订单币种、以**最终应付金额（含手续费）**累计，不含订阅订单。

### 5.2 为什么有时会多 0.01（碰撞调整）

**旧体验（BEpusdt / 旧版实现）**：常见问题是同地址同金额冲突导致应付金额被加 `0.01`，以及扫链/回调链路较慢导致到账慢。

**当前 GM Pay 的实际行为**（以所部署版本为准）：

1. 用户选定网络与 USDT 后，GM Pay 才计算代币金额并尝试锁定**收款地址 + 币种 + 金额**；订单一经锁定，收银台展示的 `actual_amount` 就是最终应付金额。
2. 同一网络下若配置了多个可用收款地址，GM Pay 会**随机打乱顺序**逐一尝试锁定，而不是固定使用某一个地址；只有该网络下**所有可用地址**的同一币种、同一金额都已被其他待支付订单锁定时，才会把金额按最小精度单位递增后重试（默认 `amount_precision=2`，即 `+0.01`；最多尝试 100 个金额档位），锁定成功后展示的 `actual_amount` 就是递增后的精确金额。
3. 因此：
   - **Sub2API 不会在收银台金额之上加 0.01 或任何隐藏费用**；收银台显示多少，用户就应该付多少。
   - 旧版那种“经常/总是多 0.01”的情况，在当前 GM Pay 中只有当所有可用地址都撞单时才会出现，而且通常只在并发量大、金额高度重复时发生。
   - 极端情况下如果连续 100 档都找不到可用金额，GM Pay 会返回“无可用金额通道”（`10005`）等错误；增加地址数量、提高金额精度或降低并发可避免。
4. **用户付款注意**：必须按收银台展示的精确 `actual_amount` 付款。自行四舍五入、少付、多付或选错网络都会导致扫链无法匹配，订单可能停留在处理中或进入人工复核（状态 `6`）。
   - 链上网络费（例如 TRON 转账所需的 TRX/能量、交易所提现手续费）由付款方另行承担，**不能从应付的 USDT 数量中扣除**；请确保收款地址实际收到与 `actual_amount` 完全一致的 USDT。

**如何降低碰撞（减少出现 `+0.01` 的概率）**：

- 每个启用的网络配置 **多个收款地址**（建议至少 2～3 个，视并发量增加）。
- 保持合理的订单过期时间（建议 10 分钟；过短会频繁过期，过长会让地址/金额锁占用更久）。
- 避免同一网络大量用户同时支付完全相同的法币金额（例如可结合充值档位设计或引导不同金额）。
- 评估将 GM Pay 的 **金额精度** 从默认 2 提高到 4～6（降低碰撞概率与递增幅度；代价是小数位更长）。
- 观察 GM Pay 订单日志/地址占用情况，按高峰并发扩容地址。

**排查“金额不对”时**：

- 先看 GM Pay 收银台或 `GET /pay/checkout-counter-resp/{trade_id}` 返回的 `amount`、`actual_amount`，以及用户钱包实际转账金额；确认用户是否按显示金额付款。
- 检查 GM Pay 汇率模式和固定汇率配置是否正确；修改汇率后需用新订单验证。
- 确认 Sub2API 中 GM Pay 实例的“支付币种”与订单金额口径一致：CNY 站点选 CNY 并配置 `cny.usdt`，USD 站点选 USD 并配置 `usd.usdt`；若出现 `gmpay create: currency mismatch` 或汇率缺失，说明订单币种与 GM Pay 返回/汇率配置不一致。
- 确认没有把 Sub2API 指向旧 BEpusdt/旧网关（旧版可能仍保留旧的加价逻辑）；用 `GET /payments/gmpay/v1/config` 与回调格式确认版本。
- 在 Sub2API 订单详情/审计日志中核对 `paid` 金额与本地 `pay_amount`；金额不一致会被拒绝入账并记录 `PAYMENT_AMOUNT_MISMATCH`。

### 5.3 到账速度优化

GM Pay 从“用户付款”到“Sub2API 入账”的耗时主要花在：**扫链发现 → 确认数 → 二次核验 → 回调送达 → Sub2API 处理**。Sub2API 侧采用“**签名回调为主 + 前端约每 2～3 秒主动验单 + 后台每 60 秒对账**”的组合，尽量缩短到账延迟；可按以下顺序优化整个链路：

1. **使用内置 ChainScanner（默认）**
   - 当前版本默认随网关启动内置 ChainScanner，通常无需单独部署；保持其运行健康、磁盘和日志有空间。只有你有特殊需求时才考虑外部扫描器（`CHAINSCANNER_URL`）。
2. **确认数（`min_confirmations`）**
   - 当前版本默认：TRON、Solana、TON、Aptos、Plasma、Sui 等为 `1`；BSC、Ethereum、Polygon、Arbitrum、Base、Optimism、Avalanche 等为 `3`（以实际后台为准）。
   - 如果业务能接受更低的重组风险，可把常用网络的确认数设为 `1`（尤其是 BSC 等默认 3 的网络）；不要为了速度把所有链都盲目设为 1，需自行评估安全与客诉风险。
3. **配置可靠节点与兜底节点**
   - 在 GM Pay 节点管理中为常用网络配置稳定的 RPC/WS 节点，并为 Solana、TON、Plasma 等高频查询网络准备来自不同服务商的兜底节点；关注后台的节点健康、扫描进度和链高度延迟。
   - 当前版本默认开启“入账前二次核验”，节点查询失败会按退避重试（最长约 1 分钟一轮），会直接拖慢到账；若节点不稳定，先修节点，再考虑是否关闭严格核验。
4. **回调重试配置**
   - 在 `.env` / 初始化向导中设置 `order_notice_max_retry=5`、`callback_retry_base_seconds=5`，让 GM Pay 在回调失败时按指数退避重试（单次最大 5 分钟）。
   - 确保 GM Pay 能访问 Sub2API 的公网回调地址，且 Sub2API 返回 HTTP 200、响应体为 `success`（GM Pay 接受 `ok` 或 `success`，大小写不敏感）。Sub2API 默认返回 `success`。
   - 若 Sub2API 前置了 Cloudflare/WAF/风控，请放行 `POST /api/v1/payment/webhook/gmpay`，避免返回验证页或 403；不要把回调路径放在需要登录鉴权的路由后面。
5. **Sub2API 侧主动查单**
   - 独立 USDT 充值页（等待面板约每 3 秒轮询）与结果页（约每 2 秒刷新）会在订单 `PENDING` 时主动调用 `POST /api/v1/payment/orders/verify`，服务端据此查询 GM Pay `check-status`（已支付时读取收银台信息），所以即使 webhook 延迟，只要用户停留在充值页/结果页，也能较快入账。
   - 后台任务每 **60 秒**对账待支付订单（最多处理最旧的 20 笔），可兜底用户关闭页面后的漏回调；前提是 Sub2API 能访问 GM Pay API Base。
   - 若用户关闭页面后又收到回调，Sub2API 会直接处理，不依赖前端在线。
6. **订单过期时间**
   - 建议 GM Pay `order_expiration_time=10`（分钟），Sub2API 会把本地订单过期时间对齐到 GM Pay 返回的 `expiration_time`（异常/超长值会被忽略并沿用本地超时）。
   - 倒计时过短会让用户来不及付款；过长会让地址/金额锁定更久、增加碰撞。10 分钟是较均衡的默认值。
   - 订单过期后，Sub2API 后台任务会先查上游再标记过期；如果用户实际已付款、GM Pay 稍后才发送有效回调，Sub2API 仍会恢复过期/取消订单并入账（审计日志记录 `ORDER_RECOVERED`）。但仍应提示用户尽量在倒计时内完成支付，避免进入人工处理。
7. **用户操作与页面保持**
   - 告诉用户付款后**不要立即关闭 Sub2API 的 USDT 充值等待页**；页面轮询和 GM Pay 回调并行工作，等待页通常数秒内即可显示成功。
   - 若用户误关页面，可通过订单结果页/订单记录查看；必要时让用户回到 GM Pay 收银台查看订单状态，或在 GM Pay 后台重发回调。
8. **其他**
   - 保持主机时间同步（NTP），避免过期时间与 TLS 校验异常。
   - 不要在高峰期同时重启网关或数据库；升级/重启尽量避开支付高峰。
   - 关注 GM Pay 队列与回调日志、Sub2API webhook 日志，出现重试积压先查网络与回调可达性。

---

## 6. 从 BEpusdt 迁移

### 6.1 先判断旧网关是否兼容

Sub2API 的 GM Pay 服务商只实现现行 GMPay v1 接口。**BEpusdt（以及较旧的 EPUSDT 版本）通常只提供旧接口/旧签名，不能直接把 Sub2API 的 GM Pay 配置指过去**。迁移前先用旧网关域名做一次探测：

```sh
# 新 GMPay v1 网关应返回 JSON（status_code=200 且包含 supported_assets）
curl -fsS https://old-pay.example.com/payments/gmpay/v1/config
```

- 返回有效 JSON 且 `data.supported_assets` 存在：说明该实例已经是较新的 GM Pay，可按[第 4 节](#4-在-sub2api-后台配置-gm-pay)配置；仍需确认商户 API 签名算法为 HMAC-SHA256（见 `wiki/API.md`）。
- 返回 404、HTML、旧版 JSON 或签名规则为 MD5：属于旧接口，请按 6.2 部署/迁移到新版 GM Pay，而不是直接复用。
- 如果你的旧网关仍在正常收款：在迁移完成前**不要停掉它**，让旧订单继续由旧网关处理。

> 官方部署指南也明确建议从 BEpusdt / TokenPay 迁移时保留旧网关处理历史订单，并部署独立的 GM Pay 实例。参考：[部署与迁移清单](https://epusdt.com/agent-setup/prompt.md)。
旧版 BEpusdt 常见的“同金额加 `0.01`”与“到账慢”成因及当前改进，见 [5.2](#52-为什么有时会多-001碰撞调整) 与 [5.3](#53-到账速度优化)。

### 6.2 推荐迁移路径（保留旧数据，不覆盖历史）

官方推荐采用“**新实例并行 + 按订单归属切换**”的方式，而不是直接把 BEpusdt 数据目录改成 GM Pay 的运行时目录：

1. **盘点现状**
   - 记录旧网关的版本、容器/服务名、存储位置和挂载卷。BEpusdt 的 Docker SQLite 数据常见于容器内 `/var/lib/bepusdt`（以你的实际部署为准）；如使用 MySQL/PostgreSQL，请单独备份。
   - 记录旧网关的商户号/密钥、回调地址、各网络收款地址、待处理订单、历史订单统计、扫描器/节点配置。
   - 在 Sub2API 侧记录当前支付配置、仍在等待支付的订单，以及这些订单的归属网关。
2. **部署独立的新 GM Pay**
   - 按[第 3 节](#3-部署-gm-pay-网关)选择新的目录、端口、数据卷和域名（例如继续使用同一公开域名，但把流量切到新网关；或使用新域名）。
   - 建议新 GM Pay 使用**独立存储**，不要让新旧网关共用同一个 SQLite 文件或同一套扫描器数据。
   - 首次启动保持安装向导开启，由管理员本人完成初始化与改密；不要把初始化密码或密钥写入脚本/聊天。
3. **迁移配置与收款地址**
   - 在新 GM Pay 后台重新添加收款地址（每个网络、每个地址逐一核对）。地址是只读观察地址，不会迁移私钥；私钥始终由你的钱包保管。
   - 启用对应链与 USDT 代币，核对合约地址/精度/最小金额；配置汇率、金额精度、确认数与节点。
   - 创建新的商户 API 密钥（PID + Secret）；旧密钥可保留用于旧订单对账，但新订单应使用新密钥。
4. **在 Sub2API 配置新服务商**
   - 按[第 4 节](#4-在-sub2api-后台配置-gm-pay)添加 GM Pay 服务商实例、配置 API 基础地址/PID/密钥/收银台域名和回调地址，开启 **USDT 独立充值**并勾选可见语言（建议先仅英文），再用独立充值页完成小额测试。
   - 此时新旧订单按归属分别处理：**旧订单继续走旧网关**，新订单由 GM Pay 处理；不要在旧网关还有待支付订单时直接把旧网关停掉。
5. **切换新订单与并行运行**
   - 在明确的切换时点后，让所有新订单都走 Sub2API 的 GM Pay 服务商；旧的收银台链接、查单、回调和扫链仍留在旧网关。
   - 如果并行期间新旧网关要复用同一批收款地址，务必先**排空旧地址上的未完成订单**，或使用互不重叠的地址池；否则同一笔链上转账可能被两个扫描器同时识别，造成重复入账/错单。官方迁移清单特别提醒了这一点。
   - 保持旧网关的旧回调路由可用，直到所有旧订单关闭或过期；旧密钥和旧数据保留可查。
6. **对账、归档与下线**
   - 对比新旧网关的已支付、已过期、待处理、晚到账订单，以及未送达回调；逐笔核对 Sub2API 订单号、网关交易号、网络、币种和金额。
   - 确认没有重复入账（Sub2API 对回调幂等处理；仍建议人工抽查）。
   - 对账完成后再将旧网关转为只读归档或下线；保留旧数据库/配置备份直到确认无需追溯，不要用旧快照覆盖切换后产生的新数据。Sub2API 的历史订单记录仍在，GM Pay 不会自动导入 BEpusdt 的历史订单。

### 6.3 BEpusdt → GM Pay 映射速查

| BEpusdt 侧 | GM Pay 侧 | 说明 |
|-------------|-----------|------|
| 旧充值页/旧系统的 USDT 入口 | Sub2API 独立侧边栏 **「USDT充值」**（`/usdt-recharge`） | 不在常规充值页/支付方式列表；默认仅英文可见，中文默认隐藏，可在「USDT 独立充值」勾选 |
| 旧下单入口/回调 | 独立下单 `POST /api/v1/usdt-recharge/orders` + 通用订单接口；回调 `POST /api/v1/payment/webhook/gmpay`（JSON + HMAC-SHA256） | 常规 `POST /api/v1/payment/orders` 拒绝 `usdt`（`USDT_RECHARGE_REQUIRED`）；旧回调继续由旧网关使用 |
| 收款地址（按网络） | 财务 → 地址管理（`/addresses`），按网络逐一添加（如 `tron`、`solana`、`binance`） | 逐个核对地址格式与网络；建议多地址 |
| 网络/币种配置 | 区块链 → 链与代币（`/chains`） | 启用链 + USDT，核对合约/精度/确认数 |
| 商户 API 密钥 | 系统 → 支付管理（`/keys`） | 生成新的 PID + Secret，妥善保存 |
| 旧收银台/跳转链接 | GM Pay 收银台：`https://pay.example.com/cashier/{trade_id}` | 新订单由 Sub2API 自动打开 |
| 旧订单历史 | 保留在旧网关/旧数据库 | 不自动迁移；按需归档查询 |
| 旧汇率/金额规则与加价 | GM Pay 支付配置 + 汇率策略；`+0.01` 仅在所有地址同金额撞单时由 GM Pay 递增 | Sub2API 不加价；改为 GM Pay 汇率后用户实付 USDT 数量会变化，需提前确认 |
| 旧到账速度 | webhook + 约 2～3 秒主动验单 + 60 秒对账；订单过期对齐 GM Pay | 详见 [5.2](#52-为什么有时会多-001碰撞调整)、[5.3](#53-到账速度优化) |

### 6.4 已有 EPUSDT / GM Pay 就地升级

若你已在使用较新的 EPUSDT/GM Pay，只是升级版本：

1. 记录当前镜像 tag/digest、Compose 项目、配置路径、数据库文件名、扫描器拓扑和反代配置。
2. **备份**：按 [9.1](#91-备份与恢复) 备份整个 `./runtime/epusdt`（含 `.env`、业务库、运行库、内置扫描器库）与反代配置，并验证可恢复。
3. 阅读目标版本的 Release 说明，特别留意：
   - `v2.0.0` 及更早版本的 Docker 数据可能位于旧容器可写层，升级到 `v2.1.x` 前需先提取并迁移到新的 `/app/runtime` 挂载；
   - `v2.1.1` 起仅支持 SQLite，旧 MySQL/PostgreSQL 需先迁移并核对数据（仅改 `db_type` 不会迁移订单）；
   - `v2.1.10` 等较新版本支持只读根文件系统；若从会解压 `www/` 的旧镜像（如 `v2.1.1`）升级，请先换用包含前端内嵌修复的新版镜像，再启用 [9.4](#94-安全加固自托管部署) 的只读配置；
   - 如使用独立扫描器，保留其数据卷、连接地址与凭据。
4. 拉取新镜像并重建容器，确认仍挂载原 `./runtime/epusdt`，而不是新建空卷。
5. 启动后核对：管理员可登录、商户 API 密钥与订单数量、收款地址、`supported_assets`、订单历史与回调队列；用一个小额测试订单验证完整链路。
6. 按 [9.2](#92-升级流程) 保留旧镜像与备份用于回滚；已产生新订单时，回滚前先评估数据库向后兼容性，不要用旧备份覆盖新数据。更多版本细节见[官方升级说明](https://epusdt.com/zh/guide/installation/docker)。

---

## 7. 上线验收清单

建议在正式开放前，按以下清单逐项验证并记录结果（不要只验证“页面能打开”，要验证完整到账链路）。

### 7.1 GM Pay 网关

- [ ] `https://pay.example.com/payments/gmpay/v1/config` 返回 HTTP 200 且 `status_code=200`，`data.supported_assets` 包含目标网络与 USDT。
- [ ] `/install` 初始化已通过 SSH 隧道或私有管理地址完成，管理员密码已改为独立强密码，`install=false` 已写回 `.env`；公开收银台域名不暴露 `/install`、`/sign-in`、`/admin`、`/api`。
- [ ] `APP_URI` 与 `CASHIER_SCRIPT_ORIGIN` 均为公开 HTTPS 收银台地址；反向代理保留 Host，HTTPS 证书有效；GM Pay 在宿主机仅绑定 `127.0.0.1:8000`，防火墙未对公网开放 8000。
- [ ] 容器已按 [9.4](#94-安全加固自托管部署) 加固：只读根文件系统、`cap_drop`、`no-new-privileges`；`/app/runtime` 为唯一可写持久化卷。
- [ ] `order_expiration_time=10`、`order_notice_max_retry=5`、`callback_retry_base_seconds=5` 已生效（重启后再次确认）。
- [ ] 重启容器/重建容器后，订单、地址、设置、管理员账号仍保留（持久化卷生效）。
- [ ] 每个启用网络有收款地址（建议 ≥2 个），地址格式正确；`supported_assets` 无缺失。
- [ ] 链与币种已启用，USDT 合约/精度/最小金额正确；确认数符合你的风险策略。
- [ ] 节点健康、扫描进度正常；如开启“入账前二次核验”，至少验证一次正常通过（无长时间重试）。
- [ ] 汇率与金额精度已核对：用 10 CNY 测试单检查 `actual_amount` 与预期一致。
- [ ] 已为 Sub2API 创建专用 API 密钥（PID + Secret），并停用/删除全新安装预置的 `default` 密钥；若 Sub2API 出口 IP 固定，已将出口 IP 加入密钥 IP 白名单。
- [ ] 备份目录、`.env`、SQLite 数据库与凭据文件权限已收紧（建议目录 `700`、敏感文件 `600`），且未提交到 Git 或公开渠道。
- [ ] 网关日志无明显错误，磁盘空间、时间同步正常。

### 7.2 Sub2API 侧

- [ ] **USDT 独立充值**开关已开启，菜单显示语言按预期勾选（推荐仅 English，中文隐藏）；USDT 专属金额范围、倍率、手续费、订单超时、优惠和帮助内容已按站点需求配置（常规支付开关可关闭）。
- [ ] 侧边栏出现独立菜单（英文界面 **USDT Recharge**、中文界面 **「USDT充值」**）；在未勾选的语言下菜单不显示，直达 `/usdt-recharge` 会被重定向到仪表盘。
- [ ] 常规充值页（`/purchase`）与支付方式选择器不显示 USDT；常规 `POST /api/v1/payment/orders` 提交 `usdt` 会被拒绝（`USDT_RECHARGE_REQUIRED`）。
- [ ] GM Pay 服务商实例已启用，类型为 GM Pay（USDT），支付方式为 USDT；API 基础地址、PID、密钥正确；收银台域名按需配置；管理后台 GM Pay 卡片状态随 **USDT 独立充值** 开关变化。
- [ ] 停止 **USDT 独立充值** 时，GM Pay 服务商实例不会被自动停用；重新开启后无需重新创建实例即可恢复（如有需要请检查实例启用状态）。
- [ ] 自动生成的 Notify URL 为 `https://<Sub2API 域名>/api/v1/payment/webhook/gmpay`，Return URL 为 `https://<Sub2API 域名>/payment/result`，且公网可达。
- [ ] 实例退款已关闭；限额配置符合预期。
- [ ] 帮助文本/帮助图片已提示用户：选择网络、按精确金额付款、注意倒计时。
- [ ] 从 GM Pay 服务器（或公网）能访问 Sub2API 回调路径，且不会被 WAF/登录页/验证码拦截。
- [ ] `GET /api/v1/usdt-recharge/config` 在功能关闭时返回 `403 USDT_RECHARGE_DISABLED`；功能开启且禁用所有 GM Pay 实例时返回 HTTP 200 且 `available=false`，页面显示不可用提示；常规支付开关关闭时 `enabled` 仍为 `true`，页面可正常下单。
- [ ] 用户端从侧边栏「USDT充值」进入独立充值页，桌面端在新标签页打开收银台、移动端在当前页跳转；弹窗被拦截时可回退到当前页。
- [ ] 等待页能够显示倒计时与“重新打开支付页面”入口，并持续轮询订单状态。

### 7.3 端到端支付测试

- [ ] **入口与可见性**：英文界面侧边栏出现 **USDT Recharge** 并能打开独立充值页；切到中文（未勾选中文时）菜单隐藏、直达 `/usdt-recharge` 被重定向；勾选中文后中文界面显示「USDT充值」。
- [ ] **常规菜单隔离**：常规充值页（`/purchase`）没有 USDT；用该页提交订单不涉及 USDT；直接调用常规 `POST /api/v1/payment/orders` 传 `usdt` 返回 `USDT_RECHARGE_REQUIRED`。
- [ ] **小额成功单**：在独立充值页创建 `10 CNY` 订单 → 收银台选择网络（如 BSC）与 USDT → 核对 `actual_amount` 与钱包实际转账金额完全一致 → 支付 → GM Pay 订单变为 `2` → Sub2API 订单变为 `COMPLETED`，余额在数秒内到账。
- [ ] **金额与展示**：确认结果页/订单显示 USDT 实付数量与网络标识（如 `TRON`、`SOLANA`、`BINANCE`），且 Sub2API 入账金额按原法币订单（CNY 或 USD）与倍率计算，与 USDT 数量无关。USD 计价站点（1 USDT = 1 USD）还需验证：支付币种选 USD、GM Pay 配置 `usd.usdt=1` 时，`$10` 订单在收银台显示 `10.00 USDT`，到账 `$10.00`（倍率 1.0）。
- [ ] **优惠/费率/倍率**：若开启了充值倍率、手续费率或充值优惠阶梯，确认独立充值页展示的实付/到账金额与常规充值规则一致，且入账金额正确。
- [ ] **纯 USDT 站入口**：关闭常规“启用支付”、仅开启 USDT（并开启对应语言）时，用户仍可进入「USDT充值」与「我的订单」（切换未勾选的界面语言也不影响订单历史；关闭两个开关后 `/orders` 仍可直达）；管理员可进入 `/admin/orders` 与 `/admin/orders/dashboard`（订阅套餐页仍按常规支付开关隐藏）；钱包快捷充值指向 USDT 页或自定义链接。
- [ ] **额度互不占用**：保留 1 笔常规待支付订单，确认 USDT 待支付上限不拦截 USDT 下单；保留已支付的常规订单/订阅订单，确认 USDT 每日限额只统计 USDT 余额充值订单（同一币种、含手续费实付金额）；反向同理常规额度不被 USDT 订单占用。
- [ ] **费用与校验**：11 USD、5% 手续费时页面、订单、收银台实付均为 11.55 USD；保存 0.29%/1.10%/1.15%/2.30% 费率成功；保存负数限额或最高额小于最低额时前后端均拒绝；输入 100 打五折（实例最低 60）时提示折后实付低于渠道限额，输入超出站内范围时在下单前拦截。
- [ ] **升级迁移**：旧站首次打开支付配置后 `USDT_RECHARGE_CONFIG_VERSION=1` 且独立键已写入；再修改常规倍率/优惠/帮助，USDT 页面参数不变；只更新 USDT 优惠阶梯时会按迁移后的优惠模式做交叉校验。
- [ ] **不可用状态**：禁用全部 GM Pay 实例，确认页面显示不可用提示（不会出现下单表单）；恢复后重新可用。关闭常规“启用支付”/开启“禁用余额充值”不应影响 USDT 页面。
- [ ] **开关状态**：关闭 **USDT 独立充值** 后，菜单隐藏、独立下单接口拒绝新订单，但 GM Pay 实例保持原启用状态且管理后台卡片置灰；重新开启后恢复可用并完成一笔测试。
- [ ] **仅回调路径**：用户支付后立即关闭 Sub2API 页面（或等待回调先到），验证仅靠 GM Pay 回调也能完成入账；检查 Sub2API 日志出现回调验签成功记录。
- [ ] **轮询兜底**：在测试环境模拟回调延迟/不可达（例如暂时阻断回调入口或使用测试配置），确认独立充值页/结果页轮询 `/orders/verify` 仍能在较短时间内完成订单；随后恢复回调并确认 GM Pay 重试/重发回调不会重复入账。
- [ ] **签名与安全**：向回调地址发送伪造/错误签名 JSON，Sub2API 返回 400 且不入账；重放同一成功回调不会重复入账（幂等）。
- [ ] **安全边界**：公开收银台域名访问 `/install`、`/sign-in`、`/admin`、`/api` 被拒绝（404/403）；管理后台仅能通过 SSH 隧道/私有地址访问；默认 API 密钥已停用/删除。
- [ ] **异常金额/网络**：用错误金额或错误网络付款时，确认 GM Pay 不会将订单标记为已支付，Sub2API 不会入账；必要时在 GM Pay 后台进入人工复核流程。
- [ ] **超时场景**：创建订单后不付款，等待超过 10 分钟（后台任务每 60 秒检查，实际过期可能再延迟约 1 分钟），确认 Sub2API 订单变 `EXPIRED`（且后台先查询上游）；再验证晚到账回调可以恢复订单（如在测试环境可控）。
- [ ] **碰撞场景（可选）**：同一网络、同一金额并发创建多笔订单，观察 GM Pay 是否按地址轮换以及何时出现 `+0.01`；增加地址后重复测试。
- [ ] **重发回调**：在 GM Pay 订单管理中对一笔测试订单执行“重发回调”，确认 Sub2API 幂等处理且不重复入账。
- [ ] **后台对账**：Sub2API 管理后台订单详情/接口可看到 USDT 金额、网络、地址与交易哈希，审计日志可看到 `ORDER_PAID` / `ORDER_COMPLETED` 等事件（以当前版本展示字段为准）。
- [ ] **备份恢复演练**：按第 9 节备份 `./runtime/epusdt`，在副本上验证可启动、可登录、订单与地址仍在，并记录恢复步骤。

---

## 8. 故障排查

> 排查时优先保留 `request_id`（GM Pay 响应）、GM Pay 交易号 `trade_id`、Sub2API 订单号 `out_trade_no` 和时间点；**不要在日志、工单或聊天中粘贴 Secret Key、API Key 明文、管理员密码或完整签名参数**。

### 8.1 Sub2API 创建订单失败

常见表现：前端提示下单失败/`PAYMENT_GATEWAY_ERROR`，Sub2API 日志出现 `CreatePayment failed`，或 GM Pay 返回业务错误码。

| 可能原因 | 排查方式 | 处理 |
|----------|----------|------|
| API Base 不可达 / 地址错误 | 在 Sub2API 主机上 `curl -fsS https://pay.example.com/payments/gmpay/v1/config`；检查 DNS、防火墙、Docker 网络、TLS 证书 | 修正 `apiBase`；内网访问可用容器名/内网地址，但浏览器跳转需同时配置 `cashierOrigin`；不要把路径写成 `/cashier` 等 |
| PID / Secret Key 错误或来源 IP 不在白名单 | GM Pay 响应 HTTP 401 或 `status_code=401`；GM Pay 后台确认密钥状态与 IP 白名单 | 核对 PID 与 Secret（注意不是管理员密码/其他密钥）；再核对 Sub2API 实际出口 IP（容器环境可能是 Docker 网桥地址，如 `192.168.x.x`，需把容器子网或正确出口 IP 加入白名单）；重新获取或重置密钥后同步更新 Sub2API |
| 回调地址被 GM Pay 拒绝 | 报错含 `10041`（通知地址无效）或类似提示 | 确认 Notify URL 是公网可达的 HTTP(S) 域名（生产使用 HTTPS；官方接入说明要求 HTTPS、不能是 IP 且证书有效），Sub2API 域名可被 GM Pay 服务器解析且解析到公网 IP；不要用 `localhost`、`127.0.0.1`、内网 IP、链路本地/云元数据地址、`.local` 或无法解析的域名 |
| 汇率缺失或金额超出范围 | `10004` 支付金额有误 / `10006` 汇率计算错误 | 检查 GM Pay 汇率配置、金额精度、最小金额；确认 Sub2API 订单金额大于 `0.01` 且符合 USDT 独立金额范围与实例限额 |
| 订单号重复 | `10002` 支付交易已存在 | 让用户重新下单；如频繁出现，检查时间/随机数或是否多个 Sub2API 环境共用同一 GM Pay 订单号 |
| Sub2API 配置校验不通过 | 保存服务商时提示缺少字段或 URL 非法 | `apiBase` 必须是 http/https 且无用户信息/query/fragment；`cashierOrigin` 只能是 `scheme://host[:port]`；`pid`/`secretKey` 必填；`notifyUrl` 必填且为合法 http/https URL |
| 金额精度/四舍五入导致不匹配 | Sub2API 本地 `pay_amount` 与 GM Pay 创建响应金额差异 | 检查 Sub2API 费率/优惠/币种设置；该错误会在创建阶段被拦截，修正后重试 |
| 独立充值功能未开启 | API/页面返回 `403`、`USDT_RECHARGE_DISABLED` | 在“USDT 独立充值”卡片开启开关并保存；确认当前语言已勾选 |
| 绕过独立充值页提交 USDT | 常规 `POST /api/v1/payment/orders` 返回 `USDT_RECHARGE_REQUIRED` | 属预期保护；USDT 只能从 `/usdt-recharge` 页面下单 |
| 常规支付开关/余额充值被关闭 | 仅影响常规支付；USDT 独立充值不再依赖这些开关 | 若仅使用 USDT，可保持常规“启用支付”关闭；若 USDT 页面异常，请检查 USDT 独立开关与 GM Pay 实例 |
| 无可用 GM Pay 服务商 | `NO_AVAILABLE_INSTANCE` 或页面提示未配置 GM Pay | 在服务商管理中添加并启用 GM Pay（USDT）实例，确认已勾选 USDT 且实例启用 |

常见 GM Pay 错误码对照（完整列表见官方 [API 文档](https://github.com/GMWalletApp/epusdt/blob/master/wiki/API.md)）：

| 状态码 | 含义 | 处理方向 |
|--------|------|----------|
| `401` | 签名认证错误 | 核对 PID/Secret、参数是否被代理改写、是否误用了旧版 MD5 配置 |
| `10002` | 订单已存在 | 检查是否重复提交同一订单号 |
| `10003` | 无可用钱包地址 | 给该网络添加收款地址 |
| `10004` | 金额有误/不满足最小支付单位 | 检查金额、汇率、精度、最小金额 |
| `10005` | 无可用金额通道 | 同一网络撞单过多；增加地址、提高精度或稍后重试 |
| `10006` | 汇率计算错误 | 检查 GM Pay 汇率配置/汇率 API |
| `10009` | 参数无法解析 | 核对 Sub2API 请求参数与 GM Pay 版本兼容性 |
| `10014` | 链未启用 | 在 GM Pay 启用对应链 |
| `10016` | 支持的资产不存在 | 启用对应网络与 USDT 币种 |
| `10041` | 通知地址无效 | 修正公网回调地址与 DNS/TLS |
| `10045` | 商户密钥不可用 | 检查 API 密钥状态与 PID |

### 8.2 侧边栏没有「USDT充值」或页面提示不可用

先区分“菜单不显示”和“菜单可见但页面不可用”：

| 现象 | 可能原因 | 处理 |
|------|----------|------|
| 侧边栏没有「USDT充值」 | **启用 USDT 独立充值**未开启 | 在 **设置 → 支付设置 → USDT 独立充值** 中开启并保存 |
| 菜单只在该语言不显示 | 当前界面语言未在 **菜单显示语言** 中勾选（默认仅 `en`，中文默认隐藏） | 按需勾选 English / 中文；中文菜单为「USDT充值」，英文菜单为 USDT Recharge |
| 菜单可见但页面提示“USDT 充值暂不可用” | 没有已启用且支持 `usdt` 的 GM Pay 服务商实例 | 检查服务商管理中的 GM Pay 实例是否启用、支付方式是否勾选 USDT、凭证是否完整 |
| 菜单不显示但常规“启用支付”已关闭 | USDT 独立充值不依赖常规支付开关；此开关关闭不影响 USDT | 检查 USDT 独立充值开关、菜单显示语言与 GM Pay 实例；关闭常规支付开关后左侧不再出现常规“充值”菜单属于预期行为 |
| 直达 `/usdt-recharge` 被跳回仪表盘 | 功能未开启或当前语言未勾选（前端路由守卫按可见性拦截） | 调整开关/语言后重新进入；不要通过直接改 URL 绕过 |
| 保存设置后菜单仍旧 | 页面未刷新或使用了缓存的公共设置 | 刷新页面/重新登录；确认后台设置已保存成功 |

排查命令与接口：

- `GET /api/v1/usdt-recharge/config` 需要登录用户会话。功能开关关闭时返回 `403 USDT_RECHARGE_DISABLED`；功能开启时返回 HTTP 200，`enabled` 为 `true`（与常规支付/余额充值开关无关），`available` 为 `false` 表示缺少可用 GM Pay 服务商或实例币种冲突。可据此判断是功能开关问题还是可用性条件问题。
- 在浏览器开发者工具查看 `usdt_recharge_enabled`、`usdt_recharge_locales` 等公共设置值是否与后台一致；`payment_enabled`、`payment_balance_disabled` 只影响常规支付，不影响 USDT 充值。
- 管理后台中 GM Pay 服务商卡片在 **启用 USDT 独立充值** 关闭时会置灰/不可操作，这是开关联动效果，不代表实例被停用；重新开启开关后再管理实例。

### 8.3 收银台打不开、白屏或 404

- **API 基础地址与浏览器地址不一致**：Sub2API 用内网地址调用 GM Pay，但未配置收银台域名（`cashierOrigin`），导致用户浏览器打开内网地址失败。将“收银台域名”设置为 `https://pay.example.com`。
- **GM Pay 返回的 `payment_url` 指向错误域名/HTTP**：检查 GM Pay 的 `APP_URI` 是否设置为公开 HTTPS 地址；修改后重启网关。
- **404/502/连接被拒绝**：检查反向代理上游和端口（容器内 `8000`、宿主机映射）、TLS 证书、防火墙、容器状态与日志。
- **收银台提示无可选网络/币种或选择时报错**：`supported_assets` 为空或缺少目标网络；对应错误 `10003`（无可用钱包地址）、`10014`（链未启用）、`10016`（支持的资产不存在）。注意：占位订单创建本身不要求已有可用资产，所以 `Sub2API` 下单可能成功，但收银台无法选择网络；请按 [3.6.1](#361-添加收款地址建议每个网络多个)、[3.6.2](#362-启用链与币种)添加地址并启用链/币种，同时确认订单未过期且未被关闭。
- **移动端无法返回 Sub2API**：确认同步跳转地址（`redirect_url`）为 `https://<Sub2API 域名>/payment/result`，并能在浏览器正常打开；GM Pay 的商户返回链接需为公网 HTTP(S) 地址。

### 8.4 用户已付款但 Sub2API 一直显示待支付

按“GM Pay 订单状态 → 回调 → Sub2API 查单与入账”的顺序排查：

1. **看 GM Pay 订单状态**（订单管理 `/orders` 或 `GET /pay/check-status/{trade_id}`）：
   - `1`/`4`：等待支付或用户尚未选择网络；`5`：确认数/二次核验中，检查节点与扫描进度；`6`：待人工复核，保留订单号和交易哈希在 GM Pay 后台处理；`2`：GM Pay 已确认，重点查回调与入账；`3`：已过期，若用户超时付款按晚到账处理。
2. **查回调是否送达 Sub2API**：
   - 在 GM Pay 后台订单详情查看回调状态与重试次数；检查 `notify_url` 是否为当前正确的 Sub2API 公网地址。
   - 在 Sub2API 日志中搜索 `[Payment Webhook]`、`gmpay`、`trade_id` / `out_trade_no`：
     - `verify failed`：签名/pid/字段校验失败。核对 Sub2API 实例的 PID/Secret 是否与创建该订单的 GM Pay 密钥一致；确认没有在 GM Pay 侧轮换密钥；确认代理未改写请求体。
     - `upstream confirmation failed`：回调验签通过，但 Sub2API 二次查询 GM Pay 失败或金额不一致（审计日志可能记录 `PAYMENT_UPSTREAM_UNCONFIRMED`）；检查 Sub2API 到 GM Pay 的网络与 API 基础地址，以及 GM Pay 订单状态/金额。
     - `handle notification failed`：入账阶段失败（如金额不匹配、数据库问题等）；查看审计日志和错误详情，必要时修复后重试履约。
   - 确认回调入口未被 WAF/Cloudflare 拦截、未被重定向到登录页；Sub2API 应返回 HTTP 200 + `success`。可在 GM Pay 后台执行“重发回调”，若成功说明是瞬时网络问题。
3. **确认 Sub2API 主动查单是否工作**：
   - 本地订单 PENDING 时，独立 USDT 充值页/结果页约每 2～3 秒调用 `/api/v1/payment/orders/verify`；后台任务每 60 秒对账。若这些路径失败，检查 Sub2API 到 GM Pay `apiBase` 的连通性、TLS、防火墙。
   - 在浏览器开发者工具确认 `/orders/verify` 请求正常返回、无 4xx/5xx。
4. **已过期但用户已付款 / 晚到账**：
   - GM Pay 最终确认支付并发送有效回调时，Sub2API 可恢复 `EXPIRED`/`CANCELLED` 订单并入账（审计日志 `ORDER_RECOVERED`）；若订单停留在 `3`/`6` 或回调持续失败，需在 GM Pay 后台人工处理/补单并核对，不要未经核对直接改余额。
5. **金额不一致**：
   - 用户少付/多付、选错网络或代币时，GM Pay 通常不会确认；若进入复核，核对钱包实际到账与收银台金额。Sub2API 会核对法币金额与本地 `pay_amount`，不一致会拒绝入账并记录 `PAYMENT_AMOUNT_MISMATCH`；不要强行标记成功，先查 GM Pay 订单与汇率/设置。

### 8.5 “多了 0.01”或金额异常

- 确认当前接入的是新版 GM Pay（旧 BEpusdt/旧网关可能因单地址碰撞而经常加 0.01）；检查 GM Pay 收款地址数量、同金额并发、订单过期时间与金额精度。
- 核对 GM Pay 收银台/`checkout-counter-resp` 的 `actual_amount` 与用户钱包实际转账；提醒用户按显示金额付款（链上网络费另付）。`+0.01` 是碰撞调整结果，不是 Sub2API 加价或手续费。
- 若希望减少出现：为每个网络增加多个地址、适当提高金额精度、控制同金额并发与过期时间；原理见 [5.2](#52-为什么有时会多-001碰撞调整)。

### 8.6 到账慢

- 定位耗时环节：GM Pay 状态（`1→4→5→2` 的时间）、回调时间、Sub2API 入账时间；个别订单优先查是否停在 `5`/`6` 或付款金额/网络不匹配。
- 常见原因：确认数较高、二次核验节点慢/失败、ChainScanner 追块延迟、回调重试、Sub2API 无法查单、用户已关闭页面且 webhook 尚未送达。
- 处理：按 [5.3](#53-到账速度优化)检查节点、确认数、`order_notice_max_retry`、回调可达性与前端轮询；查看 GM Pay 节点/扫描进度和 Sub2API webhook 日志。

### 8.7 GM Pay 后台/升级/安全加固问题

- **`/install` 没出现、返回 404 或一直出现**：若通过公开收银台域名访问 `/install` 得到 404，通常是 `CASHIER_SCRIPT_ORIGIN` 的主机隔离生效，请改用 SSH 隧道或私有管理地址访问 `http://127.0.0.1:8000/install`。若通过回环地址仍不出现安装页，检查 `./runtime/epusdt/.env` 的 `install` 值、是否挂载到了正确卷、是否误设 `EPUSDT_INSTALL=false`；重建容器前确认数据目录没有被换掉。
- **升级后订单/配置“消失”**：多半是挂载目录或数据库文件名不对；对照升级前记录的 `.env`、挂载和 `sqlite_database_filename`；不要直接覆盖数据目录。大版本升级按[6.4](#64-已有-epusdt--gm-pay-就地升级)处理。
- **`/payments/gmpay/v1/config` 返回 HTML/502**：先直连 `http://127.0.0.1:8000` 判断是网关问题还是反代/TLS 问题；再查容器日志、上游端口、代理配置与 `APP_URI`。
- **后台有大量回调失败**：检查 Sub2API 回调地址可达性、TLS 证书、WAF、响应内容是否为 `success`/`ok`；修复后可在 GM Pay 订单页重发回调或等待重试队列。
- **数据库锁定/写入失败**：GM Pay 使用 SQLite，避免多个实例共享同一数据库文件；确保磁盘空间充足、容器有写权限、不要频繁备份同时写入。
- **公开收银台域名能打开管理后台或安装向导**：检查 `CASHIER_SCRIPT_ORIGIN` 是否与公开收银台域名一致、反向代理是否配置了拒绝规则；按 [9.4](#94-安全加固自托管部署) 使用独立管理主机名或 SSH 隧道。
- **仍在使用默认 API 密钥**：全新安装预置的 `default` 密钥（PID 通常为 `1000`）应在创建 Sub2API 专用密钥后停用/删除；轮换后同步更新 Sub2API 服务商配置。
- **启用只读根文件系统后容器起不来**：确认镜像为包含前端内嵌修复的较新版本（如 `v2.1.10`），`/app/runtime` 挂载为可写，且当前用户对持久化目录有写权限；旧镜像升级前不要开启只读。

### 8.8 常用排查命令

```sh
# 1) GM Pay 公开配置（应返回 JSON）
curl -fsS https://pay.example.com/payments/gmpay/v1/config

# 2) 查某笔 GM Pay 订单状态（把 trade_id 换成实际值）
curl -fsS https://pay.example.com/pay/check-status/<trade_id>

# 3) 查某笔 GM Pay 收银台数据（金额、actual_amount、网络、地址等）
curl -fsS https://pay.example.com/pay/checkout-counter-resp/<trade_id>

# 4) 容器状态与日志
cd /opt/gmpay && docker compose ps && docker compose logs --tail=200 epusdt

# 5) 检查运行时关键配置（不要公开粘贴完整 .env）
grep -E '^(app_uri|order_expiration_time|order_notice_max_retry|callback_retry_base_seconds|install)=' /opt/gmpay/runtime/epusdt/.env

# 6) 确认公开收银台域名不暴露管理/安装路径（应返回 404/403）
curl -sS -o /dev/null -w '%{http_code}\n' https://pay.example.com/install
curl -sS -o /dev/null -w '%{http_code}\n' https://pay.example.com/sign-in

# 7) 确认 GM Pay 只监听回环地址（宿主机上应看到 127.0.0.1:8000）
ss -lntp | grep ':8000'

# 8) 在 Sub2API 侧检查回调日志（路径按实际部署调整）
journalctl -u sub2api -n 200 --no-pager | grep -Ei 'Payment Webhook|gmpay|PAYMENT_'
```

---

## 9. 运维、备份与安全

### 9.1 备份与恢复

- GM Pay 的数据都在 `./runtime/epusdt`（容器内 `/app/runtime`），至少包含：`.env`、业务 SQLite 数据库、运行时库、内置扫描器数据库与日志（具体文件名视版本而定）。请整体备份该目录。
- 运行中备份 SQLite 建议使用在线备份并校验完整性，例如：

  ```sh
  sudo mkdir -p /opt/gmpay/backups/$(date +%F)
  # 将源路径替换为实际数据库路径；对发现的所有 SQLite 文件重复执行
  sqlite3 -readonly /opt/gmpay/runtime/epusdt/epusdt.db \
    ".backup '/opt/gmpay/backups/$(date +%F)/epusdt.db'"
  sqlite3 -readonly /opt/gmpay/backups/$(date +%F)/epusdt.db 'PRAGMA integrity_check;'
  ```

  多文件备份可能不在同一时刻；重要切换前请先停止写入（或停容器）做一致快照。若为离线复制，请一并保留 `-wal`/`-shm` 等伴生文件。
- 备份应保存到源目录之外、有访问控制的存储，并异地保存；定期做恢复演练（在独立目录/端口中启动副本，确认可登录、订单与地址仍存在）。
- 收紧备份与凭据文件权限（示例：目录 `700`、`.env`/数据库/备份文件 `600`，见 [9.4.5](#945-备份与凭据文件权限)）；不要把数据库、`.env`、API 密钥或管理员凭据提交到 Git 或公开聊天。

### 9.2 升级流程

1. 记录当前版本/镜像 digest、Compose 与挂载、反代/扫描器拓扑；按 9.1 完成备份并验证可恢复。
2. 阅读目标版本 Release 说明（大版本升级先看 [6.4](#64-已有-epusdt--gm-pay-就地升级)），修改镜像 tag/digest 后执行 `docker compose pull`、`docker compose up -d`，确保仍挂载原 `./runtime/epusdt` 卷。生产环境建议固定 digest（如 `gmwallet/epusdt:v2.1.10@sha256:...`），升级时显式更新并记录新旧 digest。
3. 核对配置、`supported_assets`、订单/地址/密钥、回调队列与扫描进度，并执行一笔小额测试。
4. 保留旧镜像和旧备份以便回滚；已产生新订单后不要用旧备份覆盖当前数据。生产环境建议错峰升级并尽量缩短中断。

### 9.3 密钥与配置轮换

- GM Pay API 密钥轮换/停用/删除后，历史订单仍使用创建时的密钥签名；商户需保留对应历史密钥用于验签。
- Sub2API 在实例存在待处理订单时会拒绝修改 `PID`、密钥、API 基础地址、收银台域名；请在无待支付订单时操作，并同步更新 GM Pay 与 Sub2API 两端。修改站点域名/回调地址前也要先处理完待支付订单。
- 推荐轮换流程：确认无待支付订单 → 在 GM Pay 创建新密钥（或轮换 Secret）→ 更新 Sub2API 服务商配置并保存 → 用小额订单验证 → 再停用/删除旧密钥（历史订单验签需要时保留旧密钥）。
- 定期轮换管理员密码（含 Sub2API 与 GM Pay）、清理不再使用的 API 密钥、检查 GM Pay 管理员登录记录与节点配置；如怀疑泄露，立即轮换密钥并检查订单与回调日志。
- `.env` 中由安装向导生成的 `jwt_secret` 等敏感值如确需轮换，会使现有管理后台登录会话失效，请在维护窗口操作并提前备份。

### 9.4 安全加固（自托管部署）

以下基线适用于把 GM Pay 部署在公网服务器上的自托管场景；即使只做小额收款，也建议全部落实。

#### 9.4.1 网络边界与监听

- GM Pay 在宿主机仅绑定回环地址 `127.0.0.1:8000`（Compose 中 `ports: "127.0.0.1:8000:8000"`），由同机 TLS 反向代理（Nginx/Caddy）终止 HTTPS；不要在防火墙/安全组对公网开放 `8000`、数据库或管理端口。
- 公网只暴露收银台所需路径（`/cashier/`、`/payments/`、`/pay/` 与静态资源）。管理后台、安装向导、内部 API 不放在公开收银台域名上。
- 生产环境强制 HTTPS（TLS 证书有效），避免 HTTP 被降级或回调/凭据被窃听；反向代理保留原始 `Host`，按需配置 `HTTP_TRUSTED_PROXIES`。
- **注意 Docker 端口发布可能绕过 UFW/主机防火墙**：Compose 中 `ports: "0.0.0.0:8080:8080"` 会把端口直接暴露到公网；所有业务容器都应写成 `127.0.0.1:端口:端口`，只允许同机反向代理访问。上线后从外部扫描确认 8000/18090 及数据库/管理端口不可达。
- **GM Pay 在 Docker + Nginx 之后时，`HTTP_TRUSTED_PROXIES` 必须包含 Docker 网关地址**（Nginx→容器经 Docker NAT 后源地址通常是网桥网关，而不是 `127.0.0.1`），否则 API Key 的 IP 白名单会看到网桥网关 IP、真实客户端 IP 也记录不准。建议在 Compose 中固定专用网段与网关（例如 `10.250.0.0/24` + `10.250.0.1`），并设置 `HTTP_TRUSTED_PROXIES=127.0.0.1/32,10.250.0.1/32`；修改后用小额订单验证白名单：服务器出口 IP 应通过，其他 IP 应返回 401。

#### 9.4.2 独立收银台域名与管理路径隔离

- 为收银台使用专用 HTTPS 主机名（如 `pay.example.com`），并在 Compose 环境变量中同时设置：
  - `APP_URI=https://pay.example.com`
  - `CASHIER_SCRIPT_ORIGIN=https://pay.example.com`
- 设置 `CASHIER_SCRIPT_ORIGIN` 后，GM Pay 只在该主机名提供公开收银台相关路径，其余路径（含管理后台、安装向导）返回 404；这是应用层隔离。
- 反向代理再加一层拒绝规则（纵深防御）：公开收银台 server 显式拒绝 `/admin`、`/api`、`/install`、`/sign-in`（示例见 [3.3](#33-反向代理与-https)）。
- 管理后台使用另一个仅内网/VPN 可达的主机名，或完全不暴露管理后台、仅通过 SSH 隧道访问 `127.0.0.1:8000`：

  ```sh
  ssh -L 8000:127.0.0.1:8000 user@your-gateway-host
  # 浏览器访问 http://127.0.0.1:8000/sign-in（首次初始化用 /install）
  ```

  若通过 SSH 隧道首次初始化，向导中的 `App URI` 仍填公开 HTTPS 地址。
- 不要把管理后台挂在公开收银台域名，也不要把 `CASHIER_SCRIPT_ORIGIN` 指向管理域名。管理后台仅允许可信 IP/VPN 访问；不要把后台暴露给买家。

#### 9.4.3 容器加固

在 `compose.yaml` 中为 GM Pay 容器启用只读根文件系统、裁剪 Linux capabilities、禁止提权，并限制端口只绑定回环。示例：

```yaml
services:
  epusdt:
    image: gmwallet/epusdt:v2.1.10@sha256:<pinned-digest>
    container_name: epusdt
    restart: unless-stopped
    read_only: true
    cap_drop:
      - ALL
    security_opt:
      - no-new-privileges:true
    ports:
      - "127.0.0.1:8000:8000"
    environment:
      EPUSDT_CONFIG: /app/runtime/.env
      APP_URI: https://pay.example.com
      CASHIER_SCRIPT_ORIGIN: https://pay.example.com
    volumes:
      - ./runtime/epusdt:/app/runtime
```

- `/app/runtime` 是唯一需要可写的持久化卷（配置、SQLite、扫描器库与日志）。
- 只读根文件系统需要包含前端内嵌修复的较新镜像（如 `v2.1.10`）；从 `v2.1.1` 等会解压 `www/` 的旧镜像升级时，先换镜像再启用只读（见 [6.4](#64-已有-epusdt--gm-pay-就地升级)）。
- 不要使用 `privileged: true`、挂载宿主机根目录或把 Docker socket 挂进容器；可按需增加 `mem_limit`、`pids_limit` 等资源限制，并确保 Docker daemon 仅管理员可操作。

#### 9.4.4 API 密钥、默认密钥与管理员账号

- **删除默认 API 密钥**：全新安装会预置名为 `default` 的 API 密钥（PID 通常为 `1000`）。为 Sub2API 新建专用密钥并验证通过后，在 `/keys` 页面停用/删除默认密钥。
- **IP 白名单**：待 Sub2API 出口 IP 固定后，在 GM Pay API 密钥中填写出口 IP/CIDR 白名单；如出口为 NAT/动态 IP，先留空避免误拦，同时通过防火墙/网络策略限制来源。若 Sub2API 有多个出口 IP，请全部加入。
- 密钥只存密码管理器，不写进代码仓库、聊天或工单；Sub2API 服务商配置中的 Secret 不回显，但仍应限制管理后台访问。
- **轮换密钥**：在无待支付订单的维护窗口创建/轮换密钥并同步更新 Sub2API；旧密钥按官方建议保留至历史订单对账完成（详见 [9.3](#93-密钥与配置轮换)）。
- **强管理员密码**：首次登录后立即修改初始随机密码，使用独立强密码（建议密码管理器生成），不要复用 Sub2API/邮箱密码；定期检查登录记录与密钥列表，移除不再使用的密钥。

#### 9.4.5 备份与凭据文件权限

- 备份目录、`.env`、SQLite 数据库、扫描器库与配置备份应限制权限，例如：

  ```sh
  chmod 700 /opt/gmpay /opt/gmpay/runtime /opt/gmpay/runtime/epusdt /opt/gmpay/backups
  chmod 600 /opt/gmpay/runtime/epusdt/.env
  ```

  具体文件名按部署版本核对；`./runtime/epusdt` 含敏感配置与业务数据，不要放在 Web 根目录或可公开下载的位置。备份文件建议使用 `600` 权限并加密存储。
- 备份送到源目录之外、访问受控且加密的存储并异地保存；恢复演练在隔离环境进行（见 [9.1](#91-备份与恢复)）。
- 不要把 `.env`、数据库、API 密钥、管理员凭据或备份提交到 Git、云盘公开链接或聊天。

#### 9.4.6 其他安全事项

- 收款地址只填写**观察地址**，不要向 GM Pay 导入私钥或助记词；私钥/助记词离线保存。上线前逐一核对地址与网络，大额资金及时转出。
- 生产环境回调地址应使用 HTTPS（域名与证书有效）；GM Pay 会拒绝 `localhost`、私有 IP、链路本地/云元数据地址等非公网地址。Sub2API 回调路径无需登录，但必须经过签名与上游二次确认。
- 限制 Sub2API 对公网暴露的管理后台；保护 API Base、PID、Secret 等配置；日志中不要打印密钥。
- 仅启用实际需要的链与币种，减少攻击面与运维负担；定期关注官方安全公告与[安全审计报告](https://github.com/VectorBits/audit/blob/main/epusdt-secure-audit-report-2026-05-14.pdf)。
- 自行评估加密货币收款的合规、税务与风控要求；本项目和 GM Pay 均不构成合规或投资建议。

### 9.5 监控建议

- GM Pay：进程/容器存活、`/payments/gmpay/v1/config` 可用性、磁盘空间、SQLite 大小与备份成功、节点健康、扫描延迟/高度落后、回调失败与重试队列、待人工复核订单数、管理员登录与密钥变更记录、公开收银台域名对管理/安装路径的访问拒绝情况。
- Sub2API：待支付订单数量与账龄、webhook 验签失败/上游确认失败计数、`PAYMENT_AMOUNT_MISMATCH` 等审计事件、GM Pay API 调用失败/超时、订单入账耗时、用户支付页异常反馈。
- 告警阈值与值班联系人按业务规模设定；至少保证“网关不可用、回调连续失败、扫描延迟过大、待复核订单积压”能被及时发现。

---

## 10. 参考链接

### Sub2API

- [支付系统配置指南（中文）](PAYMENT_CN.md)
- [Payment System Configuration Guide (English)](PAYMENT.md)

### GM Pay / EPUSDT

- 官方仓库：<https://github.com/GMWalletApp/epusdt>
- 官方 Docker 镜像：<https://hub.docker.com/r/gmwallet/epusdt>
- Releases：<https://github.com/GMWalletApp/epusdt/releases>
- Docker Compose 部署说明：<https://github.com/GMWalletApp/epusdt/blob/master/wiki/docker-RUN.md>
- 商户 API 与回调（中文）：<https://github.com/GMWalletApp/epusdt/blob/master/wiki/API.md>
- 旧版接口迁移说明：<https://github.com/GMWalletApp/epusdt/blob/master/wiki/LEGACY_API_MIGRATION.md>
- 官方文档：<https://epusdt.com/zh/guide/intro>
- 部署与迁移清单（官方 Agent 提示词）：<https://epusdt.com/agent-setup/prompt.md>
- 安全审计报告：<https://github.com/VectorBits/audit/blob/main/epusdt-secure-audit-report-2026-05-14.pdf>

> 许可：GM Pay / EPUSDT 以 AGPL-3.0 许可发布（以仓库 `LICENSE` 为准）；部署与二次分发前请确认你已理解并遵守其许可与免责声明。
