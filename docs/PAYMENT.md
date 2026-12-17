# Payment System Configuration Guide

Sub2API has a built-in payment system that enables user self-service top-up. The regular payment menu (EasyPay, Alipay, WeChat Pay, Stripe, Airwallex, and other channels) needs no separate payment service. USDT is offered separately as a **standalone USDT recharge page** through a self-hosted [GM Pay](GMPAY_USDT.md) gateway: it has its own sidebar menu (`USDT Recharge` in English, `USDT充值` in Chinese), its own page and APIs, and configurable language visibility, and it is **not** part of the regular payment method list. See [Standalone USDT Recharge](#standalone-usdt-recharge) and the [GM Pay (USDT) deployment and setup guide](GMPAY_USDT.md) (Chinese).

---

## Table of Contents

- [Supported Payment Methods](#supported-payment-methods)
- [Standalone USDT Recharge](#standalone-usdt-recharge)
- [Quick Start](#quick-start)
- [System Settings](#system-settings)
- [Provider Configuration](#provider-configuration)
- [Provider Instance Management](#provider-instance-management)
- [Webhook Configuration](#webhook-configuration)
- [Payment Flow](#payment-flow)
- [Migrating from Sub2ApiPay](#migrating-from-sub2apipay)

---

## Supported Payment Methods

| Provider | Payment Methods | Description |
|----------|----------------|-------------|
| **EasyPay** | Alipay, WeChat Pay | Third-party aggregation via EasyPay protocol |
| **Alipay (Direct)** | Desktop QR code, mobile Alipay redirect | Direct integration with Alipay Open Platform, returning desktop QR codes and mobile WAP/app launch links |
| **WeChat Pay (Direct)** | Native QR, H5, MP/JSAPI Pay | Direct integration with WeChat Pay APIv3 with environment-aware routing |
| **Stripe** | Card, Alipay, WeChat Pay, Link, etc. | International payments, multi-currency support |

> Alipay/WeChat Pay direct and EasyPay can both exist as backend provider instances, but the frontend always exposes only two visible buttons: `Alipay` and `WeChat Pay`. Admins choose exactly one source for each visible method: direct or EasyPay. Direct channels connect to payment APIs directly with lower fees; EasyPay aggregates through third-party platforms with easier setup.

> **USDT is not part of the regular payment menu.** It is offered only through the standalone sidebar entry **`USDT充值`** (`/usdt-recharge`) and its dedicated page, powered by **GM Pay (USDT)** provider instances, with configurable visibility per UI language. Regular methods (Alipay, WeChat Pay, Stripe, Airwallex, etc.) are unchanged, and regular orders never include USDT. See [Standalone USDT Recharge](#standalone-usdt-recharge) and the [GM Pay (USDT) deployment and setup guide](GMPAY_USDT.md) (Chinese).

> **EasyPay Provider Recommendations**: Both options below are third-party aggregators compatible with the EasyPay protocol. Pick based on the funding channel and settlement currency you need:
>
> - **Domestic channel / CNY settlement** — [ZPay](https://z-pay.cn/?uid=23808) (`https://z-pay.cn/?uid=23808`): direct integration with official Alipay / WeChat Pay APIs, fee **1.6%**; funds go straight to the merchant account with **T+1 automatic settlement**. Supports **individual users** (no business license required) with up to 10,000 CNY daily transactions; business-licensed accounts have no limit. Link contains the referral code of [Sub2ApiPay](https://github.com/touwaeriol/sub2apipay) original author [@touwaeriol](https://github.com/touwaeriol) — feel free to remove it.
> - **International channel / USDT or USD settlement** — [Kyren Topup](https://kyrenpay.com/?code=SUB2API) (`https://kyrenpay.com/?code=SUB2API`): a ready-to-launch global payment stack for AI startups with WeChat Pay and Alipay support, local-currency checkout, and USD settlement. Fees: WeChat 2.5%, Alipay 2.5%; Multiple withdrawal methods are available. Withdrawals to overseas company accounts incur a $20 fee, while USDT withdrawals incur a $30 fee plus a 0.4% transaction fee, settled in **USDT or USD**. No qualification review required — sign up and use immediately, making it the lowest barrier to entry. Withdrawal threshold is relatively high, recommended for users **who do not use domestic Chinese payment channels, cannot tolerate Stripe's 6%+ fees, have high transaction volume, and have USD or USDT channels to receive withdrawn funds**. Kyren Topup charges a $200 account opening fee; signing up via this link (which contains Sub2Api author [@Wei-Shaw](https://github.com/Wei-Shaw)'s referral code) **waives the opening fee**. Feel free to remove it if you prefer.
>
> Please evaluate the security, reliability, and compliance of any third-party payment provider on your own — this project does not endorse or guarantee any of them.

---

## Standalone USDT Recharge

USDT top-ups are provided by a **standalone, configurable-locale recharge page** rather than as a payment method inside the regular recharge flow.

- **Entry**: an independent sidebar menu item labeled **`USDT Recharge`** in English and **`USDT充值`** in Chinese at `/usdt-recharge`. It is not shown in the regular recharge page, payment method selector, or regular `/api/v1/payment/limits`.
- **Isolation**: USDT is excluded from the regular enabled providers/payment types (`ENABLED_PAYMENT_TYPES`, admin **Enabled Providers**) and `/api/v1/payment/limits`; `POST /api/v1/payment/orders` rejects `usdt` with `USDT_RECHARGE_REQUIRED`. Alipay, WeChat Pay, Stripe, Airwallex, and other regular methods are unchanged.
- **Provider**: only enabled **GM Pay (USDT)** provider instances (`gmpay`, payment type `usdt`) can serve it. GM Pay is managed in Provider Management but is never exposed in the regular method list.
- **Gateway**: requires a self-hosted [GM Pay (formerly EPUSDT)](https://github.com/GMWalletApp/epusdt) gateway. Users choose a network (e.g. BSC, TRON, Solana) and USDT in the GM Pay cashier and pay the exact USDT amount shown there; Sub2API credits the original fiat order (CNY or USD) using the **independent USDT recharge settings** (amount range, multiplier, fee, bonus, order timeout).
- **Currency modes**: the GM Pay instance's **Currency** field selects `CNY` (e.g. CNY-denominated sites that credit 1 CNY as 1 USD, with `cny.usdt` configured in GM Pay) or `USD` (USD-denominated sites, e.g. 1 USDT = 1 USD with `usd.usdt = 1`). Sub2API submits the fiat amount as-is; fiat-to-USDT conversion happens in GM Pay. The USDT recharge page shows `¥` or `$` according to this setting.
- **Config isolation**: USDT recharge owns its own amount range, daily limit, multiplier, fee rate, order timeout, max pending orders, bonus tiers/notice and help content (`USDT_RECHARGE_*` settings / `payment_usdt_recharge_*` admin fields). It neither reads nor changes regular payment/recharge settings and does not depend on the regular **Enable Payment** or **Disable Balance Recharge** switches. Only the shared order/fulfillment engine and the GM Pay cashier/webhook/query capabilities are reused. **Upgrade migration**: on first payment-config read after upgrading, the then-effective legacy USDT values are snapshotted once into dedicated `USDT_RECHARGE_*` keys (including explicit 0/empty values); subsequent regular edits no longer affect USDT. A brand-new site without prior USDT setup starts from independent defaults (0/0/0/1/0/10/3, empty bonus/help).

### Visibility and Locale Settings

Configure in Admin **Settings → Payment Settings → Standalone USDT Recharge** (Chinese UI: **USDT 独立充值**):

| Setting | Setting key | Admin field | Default | Notes |
|---------|-------------|-------------|---------|-------|
| **Enable Standalone USDT Recharge** | `USDT_RECHARGE_ENABLED` | `payment_usdt_recharge_enabled` | Off | Opt-in feature switch. Turning it off does not automatically disable existing GM Pay provider instances. |
| **Menu visibility by language** | `USDT_RECHARGE_LOCALES` | `payment_usdt_recharge_locales` | `["en"]` | Allowed values: `en`, `zh` (normalized in `en`/`zh` order); only English and Chinese UI locales are supported, other UI languages hide the entry. Only the selected languages show the menu/page. Recommended for the current deployment: English only, Chinese hidden. |
| **Min / max amount** | `USDT_RECHARGE_MIN_AMOUNT` / `USDT_RECHARGE_MAX_AMOUNT` | `payment_usdt_recharge_min_amount` / `payment_usdt_recharge_max_amount` | `0` / `0` (unlimited; legacy values snapshotted once on upgrade) | Site **input amount** bounds in the GM Pay provider currency; `0` = unlimited; negative values and a non-zero max below the min are rejected. GM Pay instance limits are validated separately against the final payable amount. |
| **Daily limit** | `USDT_RECHARGE_DAILY_LIMIT` | `payment_usdt_recharge_daily_limit` | `0` (unlimited) | Per-user daily USDT recharge limit. Counts only USDT **balance-recharge** orders in the same order currency using the **final payable amount (fee included)**; regular-payment and subscription orders are excluded. |
| **Recharge multiplier** | `USDT_RECHARGE_BALANCE_MULTIPLIER` | `payment_usdt_recharge_balance_multiplier` | `1` | Credited USD balance per 1 unit of payment currency. |
| **Fee rate** | `USDT_RECHARGE_FEE_RATE` | `payment_usdt_recharge_fee_rate` | `0` (0%) | Applies to USDT orders only; up to 2 decimals (0.29%, 1.15% etc. are valid); page and backend round the fee up in minor units identically (11 USD at 5% = 11.55 USD payable). |
| **Order timeout** | `USDT_RECHARGE_ORDER_TIMEOUT_MINUTES` | `payment_usdt_recharge_order_timeout_minutes` | `10` | **Initial** timeout used when creating the order (positive whole minutes); the actual expiry is controlled by the GM Pay cashier and the local deadline is aligned to GM Pay's returned expiration. |
| **Max pending orders** | `USDT_RECHARGE_MAX_PENDING_ORDERS` | `payment_usdt_recharge_max_pending_orders` | `3` | Per-user pending **USDT** order limit (positive whole number). Regular pending orders do not consume this quota and vice versa. |
| **Bonus / notice / help** | `USDT_RECHARGE_BONUS_*` / `USDT_RECHARGE_HELP_*` | `payment_usdt_recharge_bonus_*` / `payment_usdt_recharge_help_*` | Empty | Apply only to the standalone USDT recharge page. |

The sidebar entry appears only when **all** of the following hold:

1. Standalone USDT Recharge is enabled.
2. The current UI language is selected in **Menu visibility by language**.

The page itself additionally requires at least one enabled GM Pay provider instance that supports USDT; if none is available, `/usdt-recharge` renders an "unavailable" state instead of the order form. Directly opening `/usdt-recharge` when the feature is off or the current language is not selected redirects to the dashboard. The menu label is `USDT Recharge` in English and `USDT充值` in Chinese. User-facing page copy only describes the payment method and exact amount, without exposing GM Pay implementation details. **Enable Payment** and **Disable Balance Recharge** are regular-payment switches and do not affect USDT recharge; turning the regular payment switch off hides the regular Recharge menu but standalone USDT recharge and **My Orders** remain available.

> Turning **Enable Standalone USDT Recharge** off hides the menu/page and rejects new USDT orders (`403 USDT_RECHARGE_DISABLED`), but it does **not** automatically disable GM Pay provider instances. In the admin UI the GM Pay provider card is gated by this toggle (inactive while the feature is off); existing instances keep their enabled state and resume when the toggle is turned back on.

### Provider Credentials

Add a **GM Pay (USDT)** provider in **Provider Management → Add Provider** (provider management is visible when payment or standalone USDT recharge is enabled; the GM Pay provider type shows USDT as its payment method).

| Parameter | Description | Required |
|-----------|-------------|----------|
| **API Base URL** | GM Pay gateway base URL (`http`/`https`, e.g. `https://pay.example.com`; do not include `/cashier` or API paths) | Yes |
| **PID** | Merchant API key PID from the GM Pay admin dashboard | Yes |
| **Secret Key** | Merchant API key secret from the GM Pay admin dashboard | Yes |
| **Currency** | Fiat currency for GM Pay orders: `CNY` (default; CNY-denominated sites where 1 CNY is credited as 1 USD) or `USD` (USD-denominated sites such as 1 USDT = 1 USD). Must match the corresponding fiat rate configured in GM Pay | No |
| **Cashier Origin** | Optional public browser-facing origin of the GM Pay cashier (e.g. `https://pay.example.com`, `scheme://host[:port]` only). Required when API Base is an internal address or Docker hostname; can be left empty when API Base is already public | No |

> **GM Pay notes**:
>
> - Notify and Return URLs are auto-generated as `https://your-domain.com/api/v1/payment/webhook/gmpay` and `https://your-domain.com/payment/result`. GM Pay requires the Notify URL to be a **publicly reachable HTTP(S) URL**; use HTTPS in production (the official integration notes require HTTPS, a hostname rather than an IP, and a valid TLS certificate). `localhost`, private IPs, link-local/metadata addresses, and domains resolving to non-public IPs are rejected.
> - Sub2API never adds a markup or hidden `+0.01` to the cashier amount. Users pay the exact `actual_amount` displayed by GM Pay. A collision increment (`+0.01` by default) can only occur inside GM Pay when every available receiving address on that network is already locked for the same token and amount; see [section 5.2 of the GM Pay guide](GMPAY_USDT.md#52-为什么有时会多-001碰撞调整).
> - GM Pay has no automatic refund API; keep refunds disabled for GM Pay instances.
> - While an instance has pending orders, changing `PID`, `Secret Key`, `API Base`, `Currency`, or `Cashier Origin` is rejected; finish pending orders first.
> - Fiat-to-USDT rates are configured in GM Pay: CNY sites maintain `cny.usdt` (e.g. `1/6.68`, so 100 CNY ≈ 14.97 USDT at 2-decimal amount precision), while USD sites maintain `usd.usdt` (`1` for 1 USDT = 1 USD, so 10 USD = 10 USDT). Sub2API submits the chosen fiat amount as-is without a second conversion or markup.
> - GM Pay (USDT) instances serve only the standalone USDT recharge page and do not participate in regular payment method routing. Turning off the standalone USDT recharge toggle does not automatically disable GM Pay provider instances.
> - See the [GM Pay (USDT) deployment and setup guide](GMPAY_USDT.md) (Chinese) for deployment, security hardening, migration, acceptance checks, and troubleshooting.

### Dedicated API and Order Lifecycle

| Endpoint | Purpose |
|----------|---------|
| `GET /api/v1/usdt-recharge/config` | Page configuration: `enabled`, `available`, `visible_locales`, `min_amount`/`max_amount` (combined display range), `site_min_amount`/`site_max_amount` (site input bounds), `channel_min_amount`/`channel_max_amount` (GM Pay instance limits applied to the discounted **payable** amount), and independent USDT multiplier/fee/bonus/help settings. Authenticated. Returns `403 USDT_RECHARGE_DISABLED` when the feature switch is off; otherwise returns HTTP 200: `enabled` is true for the enabled USDT feature (independent from regular payment/balance switches), and `available` is false when no enabled GM Pay provider (or a consistent provider currency) is available. |
| `POST /api/v1/usdt-recharge/orders` | Creates a balance recharge order (`payment_type=usdt`, `order_type=balance`); body `{ "amount": 100, "return_url": "...", "is_mobile": false }`. Returns the same order payload shape as regular orders. |
| Generic order APIs | `GET /api/v1/payment/orders/:id`, `POST /api/v1/payment/orders/verify`, `POST /api/v1/payment/orders/:id/cancel`, and `GET /api/v1/payment/orders/my` are reused for USDT orders. |
| `/payment/result` | Shared result/return page used by GM Pay's `redirect_url` and resumed payments. |

Fast crediting uses three complementary paths: a signed GM Pay webhook is primary; the standalone page and `/payment/result` call `POST /api/v1/payment/orders/verify` about every 2–3 seconds while the order is `PENDING`; and a background job reconciles pending orders every 60 seconds. The local order expiry is aligned with GM Pay's `expiration_time` (about 10 minutes when `order_expiration_time=10` is configured in GM Pay).

### User Flow

`Sidebar "USDT充值"` → `/usdt-recharge` → enter amount and view the fee/bonus/credited quote → create order → GM Pay cashier opens in a new tab on desktop (same tab on mobile) → choose network (e.g. BSC) and USDT → pay the exact amount shown → return to `/payment/result` or wait on the page → signed webhook/active verification credits the balance. The regular recharge page has no USDT.

See the [GM Pay (USDT) deployment and setup guide](GMPAY_USDT.md) (Chinese) for full deployment, security hardening, migration, acceptance checks, and troubleshooting.

---

## Quick Start

1. Go to Admin Dashboard → **Settings** → **Payment Settings** tab
2. Enable **Payment**
3. Configure basic parameters (amount range, timeout, etc.)
4. Add at least one provider instance in **Provider Management**
5. Users can now top up from the frontend

> To offer **USDT** top-ups, deploy the GM Pay gateway first (receiving addresses, rates, and an API key), then add a **GM Pay (USDT)** provider instance, and finally enable **Standalone USDT Recharge** and pick its visible languages (English only recommended, Chinese hidden) under **Settings → Payment Settings**. Test from the sidebar **`USDT充值`** entry. See [Standalone USDT Recharge](#standalone-usdt-recharge) and the [GM Pay (USDT) deployment and setup guide](GMPAY_USDT.md) (Chinese).

---

## System Settings

Configure the following in Admin Dashboard **Settings → Payment Settings**:

### Basic Settings

| Setting | Description | Default |
|---------|-------------|---------|
| **Enable Payment** | Enable or disable the payment system | Off |
| **Product Name Prefix** | Prefix shown on payment page | - |
| **Product Name Suffix** | Suffix (e.g., "Credits") | - |
| **Minimum Amount** | Minimum single top-up amount | 1 |
| **Maximum Amount** | Maximum single top-up amount (empty = unlimited) | - |
| **Daily Limit** | Per-user daily cumulative limit (empty = unlimited). Counts paid **balance-recharge** orders only, in the same order currency, using the final payable amount (fee included); subscription orders are excluded and USDT has its own separate quota | - |
| **Order Timeout** | Order timeout in minutes (minimum 1) | 30 |
| **Max Pending Orders** | Maximum concurrent pending **regular** orders per user; USDT pending orders are counted separately and do not consume this quota | 3 |
| **Load Balance Strategy** | Strategy for selecting provider instances | Round Robin |
| **Disable Balance Recharge** | Close **regular** balance top-up. It does not affect the standalone USDT recharge page or existing orders | Off |

> Amount validation: the admin **Minimum/Maximum Amount** checks the raw amount entered by the user, while each provider instance's single min/max applies to the **final payable amount (after discount and fee)**. The page shows the same check before submit, matching backend `validateOrderInput` and load-balancer limits. Negative limits and a non-zero max below the min are rejected by both backend and admin UI.

### Frontend Visible Method Routing

The current payment UX keeps the frontend method list unified and does not expose provider brands directly:

- **Alipay**: when enabled, this button must be routed to either `Alipay (Direct)` or `EasyPay Alipay`
- **WeChat Pay**: when enabled, this button must be routed to either `WeChat Pay (Direct)` or `EasyPay WeChat`
- Alipay and WeChat Pay can each route to only one source at a time
- If a visible method is enabled without a selected source, the frontend will not expose that method

> **USDT is not part of this routing or the regular method list.** It is served exclusively by the standalone [USDT recharge page](#standalone-usdt-recharge) and is never returned by regular `/api/v1/payment/limits` or exposed in the regular method selector.

### Standalone USDT Recharge Settings

| Setting | Description | Default |
|---------|-------------|---------|
| **Enable Standalone USDT Recharge** | Opt-in toggle (`USDT_RECHARGE_ENABLED` / admin field `payment_usdt_recharge_enabled`). Does not auto-disable GM Pay instances when turned off | Off |
| **Menu visibility by language** | Language checkboxes (`USDT_RECHARGE_LOCALES` / admin field `payment_usdt_recharge_locales`). Allowed: English (`en`), Chinese (`zh`); only selected UI languages show the menu/page. The menu label is `USDT Recharge` in English and `USDT充值` in Chinese | `["en"]` (English only) |
| **USDT recharge parameters** | Independent amount range, daily limit, multiplier, fee rate, order timeout, max pending orders, bonus tiers/notice and help image/text (`USDT_RECHARGE_*` / `payment_usdt_recharge_*`); independent from regular recharge settings | 0/0/0/1/0/10/3, others empty |

See [Standalone USDT Recharge](#standalone-usdt-recharge) for the complete visibility conditions, provider credentials, APIs, and user flow. Recommended for the current deployment: enable the feature, configure the independent USDT parameters as needed, keep **English** checked, and leave **Chinese** unchecked; the regular payment switch can stay off.

### Load Balance Strategies

| Strategy | Description |
|----------|-------------|
| **Round Robin** | Distribute orders to instances in rotation |
| **Least Amount** | Prefer instances with the lowest daily cumulative amount |

### Cancel Rate Limiting

Prevents users from repeatedly creating and canceling orders:

| Setting | Description |
|---------|-------------|
| **Enable Limit** | Toggle |
| **Window Mode** | Sliding / Fixed window |
| **Time Window** | Window duration |
| **Window Unit** | Minutes / Hours |
| **Max Cancels** | Maximum cancellations allowed within the window |

### Help Information

| Setting | Description |
|---------|-------------|
| **Help Image** | Customer service QR code or help image (supports upload) |
| **Help Text** | Instructions displayed on the payment page |

---

## Provider Configuration

Each provider type requires different credentials. Select the type when adding a new provider instance in **Provider Management → Add Provider**.

> **Callback URLs are auto-generated**: When adding a provider, the Notify URL and Return URL are automatically constructed from your site domain. You only need to confirm the domain is correct.

> **GM Pay (USDT)** is not configured as a regular visible payment method; its credentials, webhook path, and standalone-page behavior are documented in [Standalone USDT Recharge](#standalone-usdt-recharge).

### EasyPay

Compatible with any payment service that implements the EasyPay protocol.

| Parameter | Description | Required |
|-----------|-------------|----------|
| **Merchant ID (PID)** | EasyPay merchant ID | Yes |
| **Merchant Key (PKey)** | EasyPay merchant secret key | Yes |
| **API Base URL** | EasyPay API base address | Yes |
| **Alipay Channel ID** | Specify Alipay channel (optional) | No |
| **WeChat Channel ID** | Specify WeChat channel (optional) | No |

### Alipay (Direct)

Direct integration with Alipay Open Platform. Mobile flows return an Alipay WAP/app redirect URL. Desktop flows prefer Face-to-Face Precreate QR payloads; if the merchant has not enabled that product, the provider falls back to Computer Website Pay and also returns the cashier URL so the frontend can render a QR code or open the hosted checkout page directly.

| Parameter | Description | Required |
|-----------|-------------|----------|
| **AppID** | Alipay application AppID | Yes |
| **Private Key** | RSA2 application private key | Yes |
| **Alipay Public Key** | Alipay public key | Yes |

### WeChat Pay (Direct)

Direct integration with WeChat Pay APIv3. Supports Native QR code payment, H5 payment, and MP/JSAPI payment inside the WeChat environment.

| Parameter | Description | Required |
|-----------|-------------|----------|
| **AppID** | WeChat Pay AppID | Yes |
| **Merchant ID (MchID)** | WeChat Pay merchant ID | Yes |
| **Merchant API Private Key** | Merchant API private key (PEM format) | Yes |
| **APIv3 Key** | 32-byte APIv3 key | Yes |
| **WeChat Pay Public Key** | WeChat Pay public key (PEM format) | Yes |
| **WeChat Pay Public Key ID** | WeChat Pay public key ID | Yes |
| **Certificate Serial Number** | Merchant certificate serial number | Yes |

### Stripe

International payment platform supporting multiple payment methods and currencies.

| Parameter | Description | Required |
|-----------|-------------|----------|
| **Secret Key** | Stripe secret key (`sk_live_...` or `sk_test_...`) | Yes |
| **Publishable Key** | Stripe publishable key (`pk_live_...` or `pk_test_...`) | Yes |
| **Webhook Secret** | Stripe Webhook signing secret (`whsec_...`) | Yes |

---

## Provider Instance Management

You can create **multiple instances** of the same provider type for load balancing and risk control:

- **Multi-instance load balancing** — Distribute orders via round-robin or least-amount strategy
- **Independent limits** — Each instance can have its own min/max amount and daily limit
- **Independent toggle** — Enable/disable individual instances without affecting others
- **Refund control** — Enable or disable refunds per instance
- **Payment methods** — Each instance can support a subset of payment methods
- **Ordering** — Drag to reorder instances

> **GM Pay (USDT) instances** follow the same multi-instance/limit mechanism, but they power only the standalone USDT recharge page and are gated in the admin UI by the **Enable Standalone USDT Recharge** toggle. They are not part of the regular visible method list. See [Standalone USDT Recharge](#standalone-usdt-recharge).

### Instance Limit Configuration

Each instance supports these limits:

| Limit | Description |
|-------|-------------|
| **Minimum Amount** | Minimum order amount accepted by this instance |
| **Maximum Amount** | Maximum order amount accepted by this instance |
| **Daily Limit** | Daily cumulative transaction limit for this instance |

> During load balancing, instances that exceed their limits are automatically skipped.

---

## Webhook Configuration

Payment callbacks are essential for the payment system to work correctly.

### Callback URL Format

When adding a provider, the system auto-generates callback URLs from your site domain:

| Provider | Callback Path |
|----------|-------------|
| **EasyPay** | `https://your-domain.com/api/v1/payment/webhook/easypay` |
| **Alipay (Direct)** | `https://your-domain.com/api/v1/payment/webhook/alipay` |
| **WeChat Pay (Direct)** | `https://your-domain.com/api/v1/payment/webhook/wxpay` |
| **GM Pay (USDT)** (standalone USDT recharge) | `https://your-domain.com/api/v1/payment/webhook/gmpay` |
| **Stripe** | `https://your-domain.com/api/v1/payment/webhook/stripe` |

> Replace `your-domain.com` with your actual domain. For EasyPay / Alipay / WeChat Pay / GM Pay, the callback URL is auto-filled when adding the provider — no manual configuration needed.

### GM Pay Webhook Notes

- This webhook path serves **standalone USDT recharge orders** created from `/usdt-recharge` (not regular payment-menu orders).
- GM Pay sends a `POST` JSON success notification signed with HMAC-SHA256 using the merchant Secret Key. Sub2API verifies the signature, `pid`, order, and amount, then actively re-checks the GM Pay order before crediting the balance.
- The Notify URL must be publicly reachable over HTTP(S) (use HTTPS in production; official notes require HTTPS, not an IP, with a valid TLS certificate). GM Pay resolves and validates the host and rejects non-public addresses. If you use a WAF/CDN, allow this path and do not return a challenge page or redirect to login.
- Sub2API returns HTTP 200 with `success` on successful handling. If GM Pay does not receive a success ack, it retries according to `order_notice_max_retry` (set to 5 recommended). In addition, the standalone page/result page actively verifies pending orders about every 2–3 seconds and a background job reconciles every 60 seconds, so balance is credited promptly even when the webhook is delayed.

### Stripe Webhook Setup

1. Log in to [Stripe Dashboard](https://dashboard.stripe.com/)
2. Go to **Developers → Webhooks**
3. Add an endpoint with the callback URL
4. Subscribe to events: `payment_intent.succeeded`, `payment_intent.payment_failed`
5. Copy the generated Webhook Secret (`whsec_...`) to your provider configuration

### Important Notes

- Callback URLs must use **HTTPS** (required by Stripe, strongly recommended for others)
- Ensure your firewall allows callback requests from payment platforms
- The system automatically verifies callback signatures to prevent forgery
- Balance top-up is processed automatically upon successful payment — no manual intervention needed

---

## Payment Flow

### Regular Payment Flow

```
User selects amount and payment method in the regular recharge page
       │
       ▼
  Create Order (PENDING)
  ├─ Validate amount range, pending order count, daily limit
  ├─ Load balance to select provider instance
  └─ Call provider to get payment info
       │
       ▼
  User completes payment
  ├─ EasyPay     → QR code / H5 redirect
  ├─ Alipay      → Desktop QR payload (Face-to-Face preferred, Website Pay fallback) / mobile Alipay redirect
  ├─ WeChat Pay  → Desktop Native QR / non-WeChat H5 / in-WeChat JSAPI
  └─ Stripe      → Payment Element (card/Alipay/WeChat/etc.)
       │
       ▼
  Webhook callback verified → Order PAID
       │
       ▼
  Auto top-up to user balance → Order COMPLETED
```

> The regular payment menu never includes USDT; USDT orders can only be created from the standalone page.

### Standalone USDT Recharge Flow

```
User opens the sidebar "USDT充值" menu (/usdt-recharge)
       │
       ▼
  GET /api/v1/usdt-recharge/config
  ├─ Standalone USDT recharge enabled (independent from regular payment switches)
  ├─ Current UI language selected in Standalone USDT Recharge settings
  └─ At least one enabled GM Pay (USDT) provider available (else page shows "unavailable")
       │
       ▼
  User enters amount and sees fee/bonus/credited quote
       │
       ▼
  POST /api/v1/usdt-recharge/orders → local order PENDING + GM Pay placeholder order (status 4)
       │
       ▼
  GM Pay cashier (new tab on desktop / same tab on mobile)
  └─ User selects network (e.g. BSC, TRON, Solana) and USDT, pays the exact displayed amount
       │
       ▼
  Signed GM Pay webhook → Order PAID → balance credited → Order COMPLETED
  ⇢ Client verifies via POST /api/v1/payment/orders/verify about every 2–3s while PENDING
  ⇢ Background job reconciles pending orders every 60s
  ⇢ User can return to /payment/result; generic order APIs handle polling/cancel
```

> **GM Pay (USDT) details**: Sub2API first creates a GM Pay placeholder order (status `4`, with `token`/`network` omitted) and aligns the local expiry with GM Pay's `expiration_time`. The payer picks a network and USDT in the cashier, at which point GM Pay locks the receiving address and exact `actual_amount`. After payment, GM Pay sends a signed webhook; Sub2API verifies it, re-checks the upstream order, and credits the balance. The on-chain USDT amount is shown for reference and reconciliation only; balance crediting still follows the original CNY order and recharge multiplier.

### Order Status Reference

| Status | Description |
|--------|-------------|
| `PENDING` | Waiting for user to complete payment |
| `PAID` | Payment confirmed, awaiting balance credit |
| `COMPLETED` | Balance credited successfully |
| `EXPIRED` | Timed out without payment |
| `CANCELLED` | Cancelled by user |
| `FAILED` | Balance credit failed, admin can retry |
| `REFUND_REQUESTED` | Refund requested |
| `REFUNDING` | Refund in progress |
| `REFUNDED` | Refund completed |

### Timeout and Fallback

- Before marking an order as expired, the background job queries the upstream payment status first
- If the user has actually paid but the callback was delayed, the system will reconcile automatically
- The background job runs every 60 seconds to check for timed-out orders
- For standalone USDT (GM Pay) orders, set `order_expiration_time=10` in GM Pay (Sub2API aligns to GM Pay's expiry, about 10 minutes); a valid late success webhook can still recover an expired order and credit the balance

---

## Migrating from Sub2ApiPay

If you previously used [Sub2ApiPay](https://github.com/touwaeriol/sub2apipay) as an external payment system, you can migrate to the built-in payment system:

### Key Differences

| Aspect | Sub2ApiPay | Built-in Payment |
|--------|-----------|-----------------|
| Deployment | Separate service (Next.js + PostgreSQL) | Built into Sub2API, no extra deployment |
| Payment Methods | EasyPay, Alipay, WeChat, Stripe | Same |
| Configuration | Environment variables + separate admin UI | Unified in Sub2API admin dashboard |
| Top-up Integration | Via Admin API callback | Internal processing, more reliable |
| Subscription Plans | Supported | Not yet (planned) |
| Order Management | Separate admin interface | Integrated in Sub2API admin dashboard |

### Migration Steps

1. Enable payment in Sub2API admin dashboard and configure providers (use the same payment credentials)
2. Update webhook callback URLs to Sub2API's callback endpoints
3. Verify that new orders are processed correctly via built-in payment
4. Decommission the Sub2ApiPay service

> **Note**: Historical order data from Sub2ApiPay will not be automatically migrated. Keep Sub2ApiPay running for a while to access historical records.

> When migrating from BEpusdt to GM Pay, follow the [GM Pay (USDT) migration section](GMPAY_USDT.md#6-从-bepusdt-迁移): deploy a separate GM Pay instance, keep the old gateway available for historical orders, and cut over new orders by order ownership to avoid overwriting or double-processing old data. USDT now runs through the standalone `USDT充值` menu (`/usdt-recharge`) and its dedicated APIs rather than the regular payment method list.
