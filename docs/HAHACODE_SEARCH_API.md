# HaHaCode 联网搜索 API

使用 HaHaCode API Key，通过 `Authorization: Bearer <key>` 鉴权。管理员在「工作台管理 → 设置 → 工作台搜索供应商」配置 Brave、Tavily、Exa 或 DeepSeek 的凭据与每次成功搜索的美元价格。网页工作台和外部程序共用搜索服务，外部程序可直接调用。

| 请求 | 用途 |
| --- | --- |
| `GET /v1/hahacode/search/settings` | 读取 `data.enabled`、`data.provider` 和 `data.price_usd`。 |
| `POST /v1/hahacode/search` | 提交搜索，或用同一 Key 和相同参数取回已有操作。 |
| `GET /v1/hahacode/search/{operation_id}` | 用提交时的 Key 查询进度和结果。 |

提交请求使用 `Content-Type: application/json`。`operation_id` 为客户端生成的 UUID，`query` 为搜索词，`limit` 默认为 5，接受 1 到 20。`provider` 和 `expected_price_usd` 可从报价接口读取并随请求提交。供应商或价格发生变更时，新请求返回 HTTP 409，客户端可重新确认报价后提交。

```json
{
  "operation_id": "d84f3d61-306f-4915-92ac-ecfbd089bbae",
  "query": "HaHaCode 联网搜索",
  "limit": 5,
  "provider": "brave",
  "expected_price_usd": 0.01
}
```

响应使用 Sub2API 的 `code`、`message`、`data` 格式。`data.status` 为 `running` 时可继续查询，重复提交也可能在操作仍在执行时返回 HTTP 202。`succeeded` 返回 `data.results`，包含 URL、标题和摘要。`failed` 或 `expired` 可读取 `data.error_code`。同一用户用已占用的操作 ID 提交不同参数会收到 HTTP 409。

搜索开始时预留 `price_usd` 对应的账户余额。成功后结算并记录一条联网搜索用量，失败、无结果或超时会释放预留。重复查询或以同一 ID 重放成功请求只返回已有结果。`price_usd` 表示该操作的报价，实际结算以最终状态和用量记录为准。

独立 API 的原始搜索词和结果保留 30 天。清理后查询该操作或以原 ID 重放会返回 HTTP 410，已有的结算和用量记录继续保留，原操作 ID 不会再次扣费。工作台对话中已引用的内容随对话历史保留。
