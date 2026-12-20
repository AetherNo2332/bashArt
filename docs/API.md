# Slice 1 HTTP API 参考（2026-12-16）

> 本文件描述 **`assembly.BuildSlice1` 当前实际挂载**的 HTTP 面：`/billing/*`（W1 账务回补）、`/identity/*`（W2 身份主链）、`/assets/*`（W3 资产 HTTP）、`/admin/audit` / `/admin/settings`（W0 管理面）与 `/healthz`。不是未来 S2/W5 的完整产品契约；新接口以代码与对应 plan 为准。
>
> 对象字段名为 Go DTO 的默认 JSON 字段名（当前 billing DTO 无小写 json tag；例如 `Status`、`ReservedMicrocredits`）。所有金额单位均为 **microcredits（整数）**。

## 1. 通用约定

- Base URL：`http://<host>:<BASHART_HTTP_ADDR>`（默认 `:8080`）。
- JSON 请求上限 1 MiB；未知字段拒绝（billing/identity decode 用 `DisallowUnknownFields`）；请求体只允许一个 JSON 值。
- 错误响应统一形状：

```json
{"code":"billing.forbidden","message":"administrator authorization is required"}
```

- 通用状态码（billing 分类映射）：`400` 参数/签名无效，`401` 未认证，`402` 余额不足，`403` 非管理员/越权，`404` 不存在，`405` 方法不允许，`409` 状态冲突/退款超限，`429` 限额或频控，`503` 存储/策略不可用。
- 认证：identity 注册/登录/OAuth 成功后下发 **`bashart_session`** cookie；也接受 `Authorization: Bearer <session token>`。`billing` 的 self 路由只读调用者自己的账户；管理动作的 actor 一律取**当前 live admin session**，请求体中的 `actor_user_id` 会被忽略。
- **HTTP `action=reserve` 是 admin/运维面**，不是普通用户自助下单口：reserve body 带完整价格/模式快照，必须由可信调用方给（普通用户带快照建单会被 403）。未来的 task 由服务端内部用可信 Quote 快照调用 `Reserve`；普通用户的 self 钱包只有 account/redeem/ledger/referral bind、自己的订单读取。

## 2. 路由总览

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| GET | `/healthz` | 无 | 存活探针（200） |
| GET | `/billing/account` | self | 自己的余额快照（`?user_id=` 只能是本人） |
| GET | `/billing/ledger` | self | 自己的流水页；带 `entry_type`、`limit`、`offset`（`?user_id=` 只能是本人） |
| POST | `/billing/redeem` | self | 兑换码入账（`{code}`） |
| POST | `/billing/referral/bind` | self | 绑定推荐码（`{code}`） |
| GET | `/billing/orders/{id}` | owner/admin | 订单读模型；非 owner 的普通用户 403 |
| POST | `/billing/orders` | **admin（所有 action）** | 订单命令：reserve/running/settle/usage_settle/restore/refund/uncertain/resolve |
| POST | `/billing/pay/notify` | 支付渠道签名 | 支付回调（原始 body + `X-Pay-*` 头） |
| GET | `/billing/recon/export?day=YYYY-MM-DD` | admin | 当日对账 CSV 导出 |
| POST | `/billing/admin/grant` | admin | 管理员调账 |
| POST | `/billing/admin/redeem-batches` | admin | 生成兑换码批次 |
| POST | `/identity/register` | 无（首账号 bootstrap）/门禁 | 注册；见 §4 |
| POST | `/identity/login` | 无 | 密码登录 |
| POST | `/identity/logout` | self | 注销并清 cookie |
| POST | `/identity/password` | self | 改密 `{current_password,new_password}` |
| POST | `/identity/email` | self | 改邮 `{email,code,current_password}` |
| POST | `/identity/email/verify` | self | 邮箱验证 `{code}` |
| POST | `/identity/reset` | 无（验证码） | 重置密码 `{target,code,new_password}` |
| POST | `/identity/codes` | 无/self | 请求验证码 `{target,channel,purpose,current_password}` |
| POST | `/identity/codes/login` | 无 | 验证码登录 `{target,channel,code}` |
| GET | `/identity/profile` | self | 我的资料投影 |
| GET/POST | `/identity/avatar` | self | 读/写头像 |
| POST | `/identity/oauth/begin` | 无（可带 session 做 reauth） | 开始 OIDC `{provider,next_path,accepted_terms}` |
| POST | `/identity/oauth/complete` | 无（需 state cookie） | 完成 OIDC `{provider,code,state}` |
| GET/POST | `/admin/audit` | admin | 审计读取/追加（actor 由 session 覆盖） |
| GET/PUT | `/admin/settings`、`/admin/settings/{key}` | admin | 策略设置读/写（PUT body 为原始 JSON 值） |
| GET/POST/DELETE | `/assets/**` | self（`/assets/admin/**` 为 admin） | quota、upload/chunk、resolve、delete、catalog、admin quota/grant/sweeps；详见 §6 |
| GET | `/features` | 无 | 公开可用性布尔开关投影（policysettings 公开读轴） |
| GET | `/public/appearance` | 无 | 公开站点外观投影（品牌/登录媒体/SEO/页尾/ICP；不含内部字段） |
| GET/PATCH | `/admin/settings/email` | admin | SMTP 配置读/写（密码不回显） |
| POST | `/admin/settings/email/test` | admin | 发送测试邮件（限流 10 次/10 分钟，进程内） |
| GET | `/admin/email-logs` | admin | 投递日志分页/筛选/统计 |
| POST | `/assets/admin/storage/test` | admin | 存储平台连接自检（local/s3 驱动能力往返） |
| GET | `/assets/admin/resources/{id}/file` | admin | 跨用户取资源字节（octet-stream / inline） |
| GET | `/admin/channels`、`/admin/channel-models/snapshot`、`/admin/channel-health` | admin | 渠道聚合列表/模型快照/健康汇总 |
| PUT | `/admin/channels/reorder`、`/admin/channel-models/reorder` | admin | 渠道/模型排序（id 集合不匹配 409） |
| POST | `/admin/channels/{id}/upstream-fetch`、`/upstream-import` | admin | 上游候选拉取 / 勾选导入 |
| POST | `/admin/channel-models/{id}/toggle`、`/probe` | admin | 模型启停；探测（出站未接时 503） |
| GET | `/admin/logical-models` | admin | 后台模型投影读面（活跃模型窄视图） |
| GET | `/admin/user-groups` | admin | 用户分组读轴 |
| GET | `/admin/api-logs`、`/admin/api-logs/stats`、`/admin/api-logs/export.csv`、`/admin/api-logs/{id}` | admin | 调用日志列表/统计/CSV 导出/详情 |
| GET/POST | `/admin/users`；`GET/PATCH/POST` `/admin/users/{id}`[`/disable`]；`POST /admin/users/bulk-disable` | admin | 用户目录列表/详情/新建/更新/停用/批量停用 |
| GET | `/billing/admin/orders`、`/billing/admin/redeem-codes/{id}` | admin | 订单 admin 读 / 单码读 |
| POST | `/billing/admin/redeem-batches/{id}/disable`、`/billing/admin/redeem-codes/{id}/disable`、`/billing/admin/orders/resolve-batch` | admin | 批次/单码禁用；批量核对 |
| GET | `/payment/admin/orders/export`、`/runs/export`、`/items/export?run_id=&result=` | admin | 订单/批次/明细三条 CSV 导出（10000 上限） |
| GET | `/affiliate/overview`、`/affiliate/invitees`、`/affiliate/commissions` | self | 本人概览/邀请人/返佣读面（调用者来自会话） |
| GET | `/announcements`、`/announcements/read` | self（登录） | 公告列表 / 标记已读 |
| GET | `/banner-announcements` | 无 | 公开常驻横幅列表 |
| GET/POST | `/admin/announcements`；`PATCH`/`POST` `/admin/announcements/{id}`[`/close`] | admin | 公告列表/新建/编辑/关闭 |
| GET/POST | `/admin/banner-announcements`；`PUT`/`DELETE` `/admin/banner-announcements/{id}` | admin | 横幅列表/新建/编辑/删除 |

## 3. Billing

### 3.1 钱包与读面

**GET `/billing/account`** — 返回 `{"account": Account}`，`Account = {UserID, AvailableMicrocredits, ReservedMicrocredits, Version}`。

**GET `/billing/ledger`** — 查询参数 `entry_type`、`limit`、`offset`；返回 `{"entries": [LedgerEntry...], "total": N}`。`LedgerEntry` 含 `ID, UserID, EntryType, AmountMicrocredits, AvailableAfterMicrocredits, ReservedAfterMicrocredits, ReferenceKey, OrderID, ActorUserID, Memo, CreatedAt`，以及 additive 的两列 `AvailableDeltaMicrocredits`、`ReservedDeltaMicrocredits`（本行 signed movement）。账本页会按存储 delta 链校验（`wallet.VerifyChain`）；`settle` 的差值退款两行（`order_settle` + `order_settle-refund`）靠 `entry_seq` 保证先后的确定性，不依赖 UUID 排序/同毫秒写入顺序。

**POST `/billing/redeem`** — body `{"code":"..."}` → `{"account": Account}`。
**POST `/billing/referral/bind`** — body `{"code":"..."}` → `{"referrer_user_id":"..."}`；自返 400、已绑定同一推荐人幂等、不同推荐人冲突、未知码 404。

### 3.2 POST `/billing/orders` — 订单命令

所有当前 action 都要求 admin（先认证，再 admin）。成功返回 `Order`。

`Order` 的主要字段：`ID, UserID, Capability, Status, BillingMode, UsageAvailable, ReservedMicrocredits, ActualMicrocredits, RefundedMicrocredits, ChargeLimitSet, ChargeLimitMicrocredits, MultiplierBPS, ProviderReqID, IdempotencyKey, UncertainReason, RefundIdempotencyKey`；价格快照（`PriceTierID, PriceTierVersion, UserGroup, PriceCurrency, CurrencyRateMicrocredits, VideoFormulaTokens, ReferenceVideoDurationMillis, ReferenceVideoPixels, InputTokenPriceMicrocredits, OutputTokenPriceMicrocredits, CachedTokenPriceMicrocredits, CacheWriteTokenPriceMicrocredits, UnitPriceMicrocredits`）；usage 快照（`InputTokens, OutputTokens, CachedTokens, CacheWriteTokens, ActualDurationMillis`）与 `StartedAt, SettledAt, RefundedAt, CreatedAt, UpdatedAt`。

| action | body 关键字段 | 语义 |
|---|---|---|
| `reserve` | `user_id`（可省=管理员自己）、`capability`、`microcredits`、`billing_mode`、`idempotency_key`、`charge_limit_set/charge_limit_microcredits`、`multiplier_bps`、`price_tier_id/version`、`user_group`、`price_currency`、`currency_rate_microcredits`、`video_formula_tokens`、`reference_video_duration_ms`、`reference_video_pixels`、`input_token_price_microcredits`、`output_token_price_microcredits`、`cached_token_price_microcredits`、`cache_write_token_price_microcredits`、`unit_price_microcredits` | 创建 hold 并冻结价格/模式快照；按 `(user_id,idempotency_key)` 幂等。`billing_mode` 为 `token`（空=token）/`per_second`/`fixed`；`multiplier_bps` 0=10000。 |
| `running` | `order_id`、`provider_req_id` | `reserved → running`，记录上游请求号。 |
| `usage_settle` | `order_id`、`input_tokens`、`output_tokens`、`cached_tokens`、`cache_write_tokens`、`actual_duration_ms` | 正常按已存价格快照计价：token 四档（video 仅 output）、per_second 按 duration、fixed 按订单金额；`ChargeLimit` 约束，差额退/补扣；进入 `settled`；`UsageAvailable=true`。 |
| `settle` | `order_id`、`microcredits`、`reason` | **operator-declared override**（旧管理语义）：将声明金额作为 actual，不用 usage/模式公式，仍受 hold/charge-limit 上限；置 `UsageAvailable=false`。 |
| `restore` | `order_id` + usage 字段（与 `usage_settle` 同） | 仅 admin。仅 `refunded → settled`，用同一公式重算 actual 并从 `available` 扣（必须足额），`Refunded=max(R−A,0)`，清退款字段；`settled` 幂等。 |
| `refund` | `order_id`、`microcredits`（必须等于 R−A−F）、`idempotency_key`（可省=按 actor/order/amount/reason 派生稳定 key）、`reason` | **整笔退**（无 partial）：`reserved/running/uncertain → refunded`，ledger `order:<id>:refund:<key>`；同 key 同额 replay 幂等；`settled` 拒绝。 |
| `uncertain` | `order_id`、`reason` | 挂起到 `uncertain` 等人审。 |
| `resolve` | `order_id`、`admin_action`（`settle` 或 `refund`）、`microcredits`、`note` | 管理员处置。`settle` 为 declared override；`refund` 走整笔退（同样受 idem 规则约束）。 |

状态机：`reserved → running | settled | uncertain | refunded`；`running → settled | uncertain | refunded`；`uncertain → settled | refunded`；`settled` 是普通动作终态；`refunded → settled` 只能经 admin `restore`。所有来源/去向与 ledger 写入在同一数据库事务内（`Orders.CommitNew`/`CommitTransition`，条件 UPDATE 防并发；异 key 并发退款只有一笔生效）。

**程序内 `billing.Quoter`（无公开 HTTP 路由；S2 提交/预览的唯一报价入口）**：`Quote(ctx, QuoteRequest)`。`BillingMode`：`token`（text/video，原 token 公式不变）、`fixed`（text/image/video/audio；image 的数量=`ImageCount`，0→1、1..20，其余能力数量 1；兼容 `fixed_request` 输入但返回 canonical `fixed`）、`per_second`（仅 video/audio；`Quantity` 秒数优先，否则 `ceil(DurationMillis/1000)`）。`UnitPriceMicrocredits` 是最终微积分单价；`PriceCurrency`/`CurrencyRateMicrocredits` 只做快照回显，不再二次换算。三模式均经 `finish` 一次 floor；per_second 秒数 ceil 与 `order.PlanSettle` 一致。`Quote` 返回 canonical `BillingMode/Quantity/UnitPriceMicrocredits/PriceCurrency/CurrencyRateMicrocredits`，可直接映射 `ReserveRequest`（`MultiplierBPS` 用 `Quote.MultiplierBPS`，已 fused，切勿二次乘）；0 元 Quote 仍不可 Reserve。证据：`billing/pricing/internal/modes_test.go`、`billing/store/quote_settlement_sqlite_test.go`、`assembly/contracttest` 的 `quote_*` / `TestFakeConsumer_TaskQuoteImageFixedPerSecond`。

### 3.3 支付回调、对账与导出

**POST `/billing/pay/notify`** — 无 session；headers：`X-Pay-Provider`、`X-Pay-Event`、`X-Pay-Signature`，query：`provider_order_id`；body 为渠道原始字节（不重编码，gateway 对原文验签；上限 1 MiB）。校验：
- 签名/网关/`Provider` 合法；
- `PaidCents == order.AmountCents`、`Currency == order.Currency`、`TradeNo` 非空且同 provider 全局唯一；
- 同一订单/回调幂等：`CommitPaid` 同事务写 paid/trade_no/ledger（`reference` 唯一）、并发重复只入账一次；重复 trade_no 回滚并 400；
- 成功后可触发 referral commission（按 `CommissionForOrder` 端口；幂等 `referral_commission:<orderID>`；佣金写入失败时 `HandleNotify` 返回错误，可由下面的 durable inbox 重试补齐）。
- **通知 durable retry（W4-6）**：可重试失败（`ErrStoreUnavailable` 或未知上游/gateway 错误；`ErrInsufficientCredits` 也保守重试）写入 `payment_notifications` inbox：`provider/provider_event_id/provider_order_id/signature/raw_body` + `attempts/next_attempt_at/last_error`；`EventID` 为空时以 `provider_order_id` 作 inbox key，`Provider` 为空时用配置的 provider。`billing_notify_retry` maintenance job（15s）调 `RetryPaymentNotifications`：按 15s×20 重放，成功→`processed`，第 20 次或遇不可重试错误→`exhausted`（不再 due）；每行 attempts/last_error（≤1024 rune）有界更新。六类最终拒绝（invalid request/signature/not found/illegal transition/refund exceeds/limit exceeded）不写 inbox。迁移 `00014_billing.sql` 给 inbox 加 `provider_order_id`。`HandleNotify` 直接成功不写行。
- 过期的 pending 单由 W4 maintenance 的 `billing_close_expired` job（每分钟）调用 `CloseExpiredOrders` 关闭并返库存。

**GET `/billing/recon/export?day=YYYY-MM-DD`** — admin；对账并导出 CSV。同一天可重复调用（run 按 day upsert，items 替换为本次最新）；渠道流水 >10000 拒绝 429 `ErrLimitExceeded`；CSV 字段先 trim 空白/BOM/控制符，再对 `= + - @ \t \r` 前缀做公式中和。对账含 channel ↔ local 双向：`missing_local` 表示本地 paid 未在渠道流水出现；`PaidOn(day)` 的 `day` 是 **`BASHART_TIMEZONE` 下的业务日**（默认 Asia/Shanghai），对账日边界按本地零点换算为 UTC half-open 范围并保留日首亚秒。W4 的 `billing_reconcile` job（每小时）对本地前一日调用它；provider 未配置时 `noGateway` 会 fail-closed 失败并退避，不会把 0 差异当通过。

**自动退款（D3，无公开 HTTP 入口）**：W4 maintenance 的 `billing_auto_refund` job（每分钟）调用 `billing.Module.ScanRefunds` 并逐 candidate `ApplyRefund`；`reserved/uncertain` 需 failed/cancelled 证据且不要求 40m；`running` 需满 `AutoRefundCutoff`（默认 40m）；Incident 的 `MediaRestored/ResultPersistenceFailed/ProviderSucceeded` 排除；`auto_refund_enabled` 策略读出 resolver（缺失/非法/失败→disabled）；退避 attempt 持久化，2m 起翻倍、上限 1h；游标 `(created_at,id)` 100/页。

## 4. Identity

所有成功写会话的接口（register/login/codes/login/oauth/complete/password）设置 `bashart_session` cookie 并返回 `{"user_id","session_id","expires_at"}`；logout/change-email/reset 会清 cookie。

- **POST `/identity/register`** — body `{username,email,password,display_name,email_code,accepted_terms}`。**首账号 bootstrap**：无 admin 时允许无 email_code（仍需 `accepted_terms`），成为 admin。**之后**必须 `sms_email_registration`（policy feature）开启 + 正确 email_code + accepted_terms；否则 403/400。201 创建。
- **POST `/identity/login`** — `{login,password}`；设 cookie。有频控（KV），统一错误文案不给账号枚举。
- **POST `/identity/password`** — `{current_password,new_password}`；成功后旧会话轮换（revokeSessions）。
- **POST `/identity/email`** — `{email,code,current_password}`：改邮要求已绑定的 `change_email` 码（当前密码或 5m reauth 窗口）；成功 204 + 清 cookie。
- **POST `/identity/email/verify`** — `{code}` → 204，置 `EmailVerifiedAt`。
- **POST `/identity/reset`** — `{target,code,new_password}`；未知账号/错码/重放同为 400，第 6 次统一 429；先兑码后查账号。
- **POST `/identity/codes`** — `{target,channel,purpose,current_password}` → 202 challenge；用途 `registration/login/reset/change_email/verify_email`。带 session 的 `verify_email` / `change_email` 绑定到用户+session；未认证 `verify_email` 走注册前流程；真实/未知 target 的状态码/body 对齐，**timing 不作强保证**。未配 MailSender 返回 503；注册门禁关闭时请求注册码 403。
- **POST `/identity/codes/login`** — `{target,channel,code}` → session。
- **GET `/identity/profile`**、**GET/POST `/identity/avatar`** — self 资料/头像；avatar POST 与 72B 密码/PNG JPEG 等校验见 handler。
- **POST `/identity/oauth/begin`** — `{provider,next_path,accepted_terms}`，返回 authorization URL payload，并设 `__Host-bashart-oidc-state`（HttpOnly, Secure, SameSite=Lax, Path=/, maxAge=600）；已登录 cookie 会自动将 state 绑定 user+session（用于 reauth，不信任 body 字段）。
- **POST `/identity/oauth/complete`** — `{provider,code,state}` + 匹配 state cookie → 设 session cookie。OIDC：JWKS 验签 id_token（iss/aud/nonce/exp）、`email_verified` 仅对 OIDC 验签路径强制；subject 归一为 `issuer + 0x1f + base64url(sub)`（PG-safe 无 NUL）；OAuth 新账号还要求 accepted_terms 与 RegistrationGate 开启（Linux.do 非 OIDC userinfo 旧语义保留）。

Provider 配置：`BASHART_OAUTH_PROVIDERS_JSON`（JSON array；字段 `name,authorize_url,token_url,userinfo_url,redirect_url,client_id,client_secret,scopes,issuer,jwks_url`，OIDC 必须同时给 issuer+jwks_url，缺一启动失败；`client_secret` 只作只读配置，日志/格式化脱敏）。SMTP：后台 `mail_config` 是运行时真源（enabled=false/缺失即 503；保存后下一次发送即生效）。`BASHART_SMTP_HOST/PORT/USERNAME/PASSWORD/FROM` 仅作首次启动的引导默认（DB 无行时写入一次，已有行不再覆盖；部分配置→启动失败）。持久化 SMTP 密码用 AES-256-GCM 加密落库，`BASHART_CREDENTIAL_KEY` 为必填 64 hex（32 字节），缺失/非法启动失败。Linux.do/OAuth 的动态 provider 以 `policysettings` 的 `linuxdo_oauth` 为策略源，`client_auth_method` 支持 `client_secret_post`（默认）/`client_secret_basic`；`BASHART_OAUTH_PROVIDERS_JSON` 仍为静态/OIDC provider 源。

## 5. 管理面（admin-only）

- **GET `/admin/audit`** — query `actor_user_id,action,target_type,target_id,limit,offset` → `{"entries":[...],"total":N}`；调用者必须活管理员，否则 403 `audit.forbidden`。**POST `/admin/audit`** — body 为 `audit.api.Entry`（未知字段拒绝）；`ActorUserID`/`CreatedAt` 由服务端强制覆盖；201 `{"status":"recorded"}`。Entry 含 `Reason/RequestID/TraceID`，摘要按 500 rune 截断并脱敏，metadata 的 token/secret 类 key 也脱敏。**审计覆盖（AUDIT-1 收口）**：billing `AdminGrant`/`AdminResolve`/`CreateRedeemBatch`/`AdminReserve`/`AdminMarkRunning`/`AdminSettle`/`AdminMarkUncertain`/`Restore`/`Refund`、`policysettings.Set`、`assets.DeleteResources`——均与业务写同事务（audit 失败回滚；校验失败/非法状态/replay 不写幽灵审计）。HTTP 的 `reserve`/`running`/`usage_settle`/`uncertain` 使用 `Admin*` 变体并传 live admin actor（action `billing.admin_reserve` / `billing.admin_running` / `billing.admin_usage_settle` / `billing.admin_restore` / `billing.admin_refund` / `billing.admin_uncertain`，既有 `billing.admin_resolve`/`billing.admin_grant`/`billing.redeem_batch_create` 保留）；`settle`/`resolve` 仍走 `AdminResolve`。`api.OrderManager` 由 8 个方法扩为 12 个（新增四个 `Admin*` 审计变体）；自动退款（`system:auto-refund`）不经 admin audit。
- **GET `/admin/settings?key=...`** 或 `GET /admin/settings/{key}` — 读取一条 setting（返回内容带 `revision`）；**PUT `/admin/settings/{key}?expected_revision=N`** — body 为原始 JSON 值。`expected_revision` 省略/0 表示**仅新建**（行已存在则 409 `policysettings.conflict`），`>0` 表示**仅在当前 revision 相等时更新**（0 行→409）；200 `{"status":"stored","key":"...","revision":N}`。未知 key/非法类型 400，修改需要 live admin。
- `/admin/settings` 的目录（启动时 seed，只插入缺行、不覆盖管理员值）：`auto_refund_enabled=false`、`email_domain_whitelist=[]`、`allow_user_s3=false`、`sms_email_registration=false`、`workbench.enabled=false`；另有 `storage.system` 与 `storage.setting.<id>` 前缀族（**不 seed**，只在管理员写后存在）。`email_domain_whitelist=[]` 表示不限制；**缺 key 或非法值会让邮箱策略失败关闭（503 identity.unavailable）**。`Get` 读已 seed 的键应有 revision ≥1；首次 PUT 需带当前 revision（或 0 建新键）。
- W5 追加的 S2 key（经构造期 `Deps.Keys` 注入，不改变内置 7 条）：`workbench.image.enabled=false`、`workbench.video.enabled=false`（bool）；`task.max_concurrency=8`（int，1..999）；`task.execution_timeout_seconds`（int，≥1，**无 default、不 seed**，由消费方按需设置）。这些 key 同样走 `expected_revision`/revision CAS 和审计。

### 5.1 2026-12-19 admin-settings-gap 批次新增端点

> 鉴权口径：`admin` 路由取当前 live admin session（actor 不来自请求体）；`self` 路由调用者来自会话；`无` 为公开只读。错误响应形状沿用 §1；写操作返回分类化结果（成功/不可用/失败），不解析字符串。

**policysettings 公开读轴**

- `GET /features` —— 无鉴权；投影公开安全布尔开关（14 个可用性布尔；shortplayEnabled 已删除），无 actor/时间戳/密钥；坏行 fail-closed。非 GET 405。
- `GET /public/appearance` —— 公开站点外观投影；字段为品牌标识（`brand_name`；`brand_slug` 已删除，另含 logo_light/logo_dark/login_autoplay/icp_enabled/icp_number 等）、登录媒体（`login_title/login_description/login_video/login_poster`）、SEO（`seo_title/seo_description`）、页尾（`footer_copyright`、`purchase_link`）；缺行返空外观，畸形行 `ErrInvalidValue`。

**mail（`/admin/settings/email`、`/admin/email-logs`）**

- `GET /admin/settings/email` —— 配置脱敏投影（密码不回显）；`PATCH` 合并写（空密码保留凭证；凭证加密落库，见 `BASHART_CREDENTIAL_KEY`；启用态校验 host/端口/发件邮箱，用户名密码成对），body 上限 16KB。保存后的配置即驱动运行时 SMTP。
- `POST /admin/settings/email/test` —— body `{"recipient": "..."}`；经当前已装配 transport 投递并写日志；缺 transport 503；测试信限流 10 次/10 分钟（进程内 map）。
- `GET /admin/email-logs` —— query `keyword`（to_address/subject/user_id）、`purpose`、`status`、`from`、`to`、`page`、`page_size`（分页 clamp 1..100）；返回日志页 + 24h 计数统计；每条日志含 `stage`、`reason`、`duration_ms`、`smtp_host`。

**assets admin 自检/预览**

- `POST /assets/admin/storage/test` —— 驱动能力往返自检（local/s3 `Verify`）；返回自检结果；配置不一致 fail-closed。
- `GET /assets/admin/resources/{id}/file` —— 跨用户取资源字节；`octet-stream`/`inline`；缺失/他人按 404/403 口径。

**channeladmin / logicalmodel 管理面**

- `GET /admin/channels` —— 渠道聚合列表（含最近失败/健康快照）。
- `GET /admin/channel-models/snapshot` —— 跨渠道模型快照；`GET /admin/channel-health` —— 读时健康聚合（24h/7d 计数，无轮询）。
- `PUT /admin/channels/reorder`、`PUT /admin/channel-models/reorder` —— body 为 id 有序集合；id 集合不匹配 `ErrConflict`（409），不做部分重排。
- `POST /admin/channels/{id}/upstream-fetch` —— 拉取上游候选模型；`POST /admin/channels/{id}/upstream-import` —— body 勾选候选键集合导入；上游出站未接 503。
- `POST /admin/channel-models/{id}/toggle` —— body `{"enabled": bool}`；`POST /admin/channel-models/{id}/probe` —— 探测；`UpstreamProbe` 未接时 `ErrOutboundUnavailable`（503）。
- `GET /admin/logical-models` —— 后台模型投影（活跃模型窄视图，不含归档行/原始 revision 载荷）。
- `GET /admin/user-groups` —— 分组读轴。

**调用日志（`/admin/api-logs`）**

- `GET /admin/api-logs` —— 列表（筛选/分页）；`GET /admin/api-logs/stats` —— 窗口内按状态分组统计；`GET /admin/api-logs/export.csv` —— CSV 导出；`GET /admin/api-logs/{id}` —— 详情。写链路 best-effort 同步记录（不阻断执行、不轮询、不重试）。

**identity 管理目录（`/admin/users`）**

- `GET /admin/users` —— query `search`、`role`、`status`、`group`、`page`、`page_size`（默认 20、上限 100）；`POST /admin/users` —— 新建（密码 `passwords.Hash`；角色/状态白名单；admin 动作写 audit 台账）。
- `GET /admin/users/{id}` —— 详情；`PATCH /admin/users/{id}` —— 更新（字段可选：省略=不变；`display_name`/`user_group` 传 `""` 清空；`role`/`status` 不可空；`is_promoter` 省略不变）；`POST /admin/users/{id}/disable` —— 停用；`POST /admin/users/bulk-disable` —— body 批量停用；管理员自检（禁改/停自己）。

**billing / payment / affiliate**

- `GET /billing/admin/orders` —— 订单 admin 读（`OrderQuery` 筛选）；`GET /billing/admin/redeem-codes/{id}` —— 单码读。
- `POST /billing/admin/redeem-batches/{id}/disable`、`POST /billing/admin/redeem-codes/{id}/disable` —— 批次/单码禁用（已兑换/已禁用零命中；审计与状态变更同事务）；`POST /billing/admin/orders/resolve-batch` —— 批量核对。兑换码只存 `code_hash` + `code_suffix`，创建批次响应的 `codes` 是唯一一次明文返回；`POST /billing/admin/redeem-batches` 可选 `expires_at`（RFC3339 UTC，必须晚于当前时间；空=不过期，批次级），领取过期返回 409 `billing.redeem_code_expired`。
- `GET /payment/admin/orders/export`、`GET /payment/admin/runs/export`、`GET /payment/admin/items/export?run_id=&result=` —— 三条 CSV 导出；受 `MaxExportRows=10000` 上限约束；CSV 字段防公式注入。既有 `GET /payment/admin/reconciliations/export?day=` 保留。
- `GET /affiliate/overview`、`GET /affiliate/invitees`、`GET /affiliate/commissions` —— 本人概览/邀请人/返佣；调用者来自会话，不传 `user_id`。

**announcements（公告 / 横幅）**

- `GET /announcements` —— 登录用户公告列表；`POST /announcements/read` —— 标记已读。
- `GET /banner-announcements` —— 公开常驻横幅列表。
- `GET/POST /admin/announcements` —— 公告列表/新建；`PATCH /admin/announcements/{id}` 与 `POST /admin/announcements/{id}/close` —— 编辑/关闭，**必须带 `expected_revision`（正数）**；缺失/非法 400，版本过期 409 `announcements.conflict`。
- `GET/POST /admin/banner-announcements` —— 横幅列表/新建；`PUT /admin/banner-announcements/{id}` —— 编辑（同样必须带 `expected_revision`）；`DELETE /admin/banner-announcements/{id}` —— 删除。

### 5.2 2026-12-21 admin-wiring-closure 追加（PR #45）

- task：`GET /api/tasks/{id}/logs?page=&page_size=`（默认 50、上限 200，最新在前）；`GET /api/tasks/{id}/provider-query`（只读本地 task 快照，`source=local_task_snapshot`，不发上游查询）。`POST /api/tasks/{id}/retry` 仍是授权门禁，不重排队。
- agent（Node 管理面经 `/agent/*` 网关）：`GET /agent/sessions/{sid}/messages?cursor=&limit=`、`.../context`、`.../trace`（只读；messages 排除 withdrawn 与内部事件；context/trace 只报真实可测数据，未测量时 `measured:false`/字段缺席）。
- policysettings：`runtime_policy` 启动 seed 默认 `{"resource":{},"storage":{},"task":{},"request":{}}`；`linuxdo_oauth` 的 `client_secret` 永不回显（仅 `has_client_secret`），保存留空保留原密文；`/public/welcome` 已删除（欢迎门禁只读 `/features` 的 `welcomeEnabled`）；`auto_refund_enabled` 与 `affiliate.enabled/mode/rate_bps` 仍走通用 `/admin/settings/{key}` CAS。
- assets：`RefChecker` 由 assembly 注入 canvas/drama 真实资源引用投影（canvas 活节点 `runtime.outputs[].assetId`；drama reference bindings、cuts、export artifacts、job pinned refs、package manifest zip/source resource id），查引用失败 fail-closed；被引用的资源在删除仲裁中视为 referenced。
- announcements：PATCH 公告 / close 公告 / PUT 横幅必须带 `expected_revision`（正数；缺失/非法 400，过期 409 `announcements.conflict`）。
- billing：兑换码只存 `code_hash` + `code_suffix`，创建批次响应 `codes` 为唯一一次明文返回；`expires_at` 为批次级可选字段（RFC3339 UTC，必须晚于当前时间），领取过期返回 409 `billing.redeem_code_expired`。
- identity：`PATCH /admin/users/{id}` 字段三态（省略=不变；`display_name`/`user_group` 传 `""` 清空；`role`/`status` 不可空；`is_promoter` 省略不变）；登录/登出/注册/OAuth 事件 metadata 写入 `ip`/`user_agent`/`session_ref`。
- mail：后台 `mail_config` 驱动运行时 SMTP（保存即生效）；`email_logs` 回填 `stage/duration_ms/smtp_host`；`mail_config.password` 密文落库。
## 6. Assets HTTP

所有 `/assets/...` **caller** 路由都 auth-first：从 live identity session（`bashart_session` 或 `Authorization: Bearer`）解析调用者，匿名 401 `assets.unauthenticated`；owner 归属由 assets capability 内核校验（他人资源/资产/版本/token → 404）。**写配额 guard 包住 caller handler**：GET/HEAD/OPTIONS 和 **DELETE** 豁免（超容仍可读配额/解析/删除）；其余方法在超限时 507 `assets.over_limit`，配额读失败 503 `assets.quota_unavailable`。`/assets/admin/…` 单独挂载、不过 guard，要求 live admin：匿名 401，已认证非管理员 403 `assets.forbidden`。

JSON 请求为 snake_case，`DisallowUnknownFields` + 单值 + ≤1 MiB；响应复用 `assets/api` DTO（Go 字段名，外层小写 key）。`upload_key` 在 HTTP 层限 1–128 字节 `[A-Za-z0-9._-]` 且不含 `..`；服务端从 caller+upload_key 派生 object key，**不接受客户端 object_key**。

### 6.1 Caller routes

| 方法 | 路径 | 说明 / 成功响应 |
|---|---|---|
| GET | `/assets/quota` | 调用者自己的配额；`?user_id=` 非本人 403 → 200 `{"quota": QuotaStatus}` |
| POST | `/assets/uploads/reserve` | `{upload_key,total_size}` → 201 `{"reservation": Reservation}` |
| POST | `/assets/uploads/chunk?upload_key=&index=&total_size=` | raw `application/octet-stream`（≤8 MiB+64 KiB）→ 200 `{"session": ChunkState}` |
| POST | `/assets/uploads/complete` | `{upload_key,total_size,kind?}` → 201 `{"resource": Resource}` |
| DELETE | `/assets/uploads/{upload_key}` | 取消上传并释放预留 → 204（无预留是 no-op） |
| POST | `/assets/register` | `{upload_key,total_size,kind?,mode?}`；`mode` 空/`direct`→RegisterDirect，`store`→RegisterStore → 201 `{"resource": Resource}` |
| POST | `/assets/probe` | raw body ≤128 MiB → 200 `{"probe": ProbeInfo}` |
| GET | `/assets/resolve?resource_id=<id>&mode=file\|playback` | 200 flat `ResolvedURL`（`{URL,ExpiresAt}`；URL 带 `?d=` sealed token） |
| GET | `/assets/resolve?d=<token>` | 200 `{"descriptor": Descriptor}`（`{ResourceID,UserID,ObjectKey,Mode,ExpiresAt}`）；他人 → 404；坏 token/与 resource_id/mode 同用 → 400 |
| DELETE | `/assets/resources/{id}` | 200 `{"result": DeleteResult}`；不存在/非本人 404；被引用 409 `assets.referenced`；物理删除失败 503（行保留 + 重试 outbox） |
| POST | `/assets/catalog/folders` | `{name,parent_id?}` → 201 `{"folder": AssetFolder}` |
| POST | `/assets/catalog/assets` | `{name,kind?,folder_id?}` → 201 `{"asset": Asset}` |
| GET | `/assets/catalog/assets/{id}` | 200 `{"asset": Asset}`；他人 404 |
| POST | `/assets/catalog/assets/{id}/versions` | `{resource_id}` → 201 `{"version": AssetVersion}`（asset 与 resource 的 owner 在 module 校验） |
| POST | `/assets/catalog/versions/{version_id}/representations` | `{kind,resource_id}` → 201 `{"representation": AssetRepresentation}` |
| GET | `/assets/catalog/assets/{id}/versions/{version}` | Pin 读取：200 `{"version": AssetVersion}`（含 Representations）；非正整数 400；他人/不存在 404 |

### 6.2 Admin routes（`/assets/admin/…`，不过写 guard）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/assets/admin/quota?user_id=<id>` | 200 `{"quota": QuotaStatus}`；缺 user_id 400 |
| POST | `/assets/admin/grants` | `{user_id,granted_bytes}`（字段必填、≥0）→ GrantStorage 后读 quota → 200 `{"quota": QuotaStatus}` |
| POST | `/assets/admin/deletions/retry` | optional `{limit}` → 200 `{"retried": N}` |
| POST | `/assets/admin/offload/drain` | optional `{limit}` → 200 `{"drained": N}` |
| POST | `/assets/admin/probe/backfill` | → 200 `{"processed": N}` |

Admin sweeps 只是手动触发既有 capability 方法；周期调度由 W4 maintenance 的 `assets_retry_deletions` / `assets_drain_offloads` / `assets_backfill_probe` jobs 承担。**未暴露**（已记债务）：catalog list/search、单资源 offload 触发、`?d=` token 过期校验、转码/远端 8MB head 读端口；`allow_user_s3` 尚无消费。真 `RefChecker` 已由 assembly 注入 canvas/drama 资源引用投影（见 §5.2）。错误映射：400 invalid_input/invalid_request、401 unauthenticated、403 forbidden、404 not_found、405 method（带 Allow）、409 referenced、429 too_many_sessions、507 over_limit、503 unavailable/quota_unavailable；JSON 形如 `{"code":"assets.invalid_input","message":"..."}`。

## 7. 配置与安全边界（摘要）

- 生产默认 DB driver 是 `postgres`（`BASHART_DB_DRIVER`）；`sqlite` 只建议单机/测试。服务启动在 `OpenDatabase` 后、`BuildSlice1` 前调用 `migrations.ApplyDialect(ctx, db, cfg.Database.Driver)`；PG 有事务级 advisory lock + 账本幂等。
- admin 路由的鉴权在组合根以 live session 角色判定；请求体 `actor_user_id` 不可信。
- `GET /billing/orders/{id}`：owner 可读自己的；admin 可读任意；非 owner 普通用户 403（UUID 不可猜，低风险；后续可统一 404 防存在性探针）。
- `POST /billing/orders` 的 `reserve`、`running`、`settle`、`usage_settle`、`restore`、`refund`、`uncertain`、`resolve` 都是 admin-only；普通用户没有自助 reserve/settle 通道。 
- 任何新 SQL/store/迁移变更必须按 `backend/ARCHITECTURE.md` 的「双数据库硬要求」跑真实 PostgreSQL live，同时保留 SQLite 测试。
- **本切片未做 / 已知债务**：真实 `yingce.payment/v1` 支付 provider（`BASHART_BILLING_PROVIDER=disabled` 时 fail-closed）；`storage` 商品 defer（下单 fail-closed，等 assets grant 端口）；W4 maintenance 已注册 **9** 个真实 job（mail sweep、assets retry/drain/probe、billing patrol/auto-refund/close-expired/reconcile、billing_notify_retry 15s；每 job 独立 lease/timeout/backoff，main 启停）；`payment_notifications` durable inbox/retry 已落地（15s×20，migration `00014_billing.sql`）；admin-gated billing 订单写已全部同事务审计（`AUDIT-1` 已关闭；自动退款系统动作不写 admin audit）；`topup_products`/`referral_profiles` seed 未做（R2，等产品值）；跨域 task/provider Facts（当前 `noEvidence` 下自动退款 scan 无 candidates）；T2.6 剩余（cookie 名/TTL、白名单上限、验证码窗口、头像裁方、停用 admin 补选）；assets 真视频转码/远端 8MB head 读端口/allow_user_s3 等（见各 slice 报告）。Sweep 调度已由 W4 maintenance 的 `mail_sweep` job 承担（`capability/mail` 拥有 `email_logs` 与 90 天保留）。

## 8. S1→S2 契约（W5，capability API，不经 HTTP）

W5 的消费面是 Go `capability/*/api`（S2 只 import `api`）。完整 12 条 P0 状态、api 坐标、fake consumer 与真实证据见 [W5-6 回归表](superpowers/plans/2026-12-16-w5-s2-contract-regression.md)。要点：

- **控制 Grant**（`identity/api`）：`TargetAuthorizer` 增 `IssueControlGrant` / `VerifyControlGrant` / `RevokeControlGrant`；`AccessRequest`/`Grant`/`Claims`/`GrantRequest` 扩 `TargetID/OwnerUserID/Epoch/Capabilities` 绑定字段；TTL **固定 24h**；仅 `read|write`；校验可重复（不耗 nonce）；撤销走 `KV.Exists` 的 revocation marker；**不建 grant 表**。消费域适配器负责解析 target owner/epoch，S2 target kind 须加入 `identityapi.Deps.Scopes`。worker run/task grant 仍是 5m、one-shot，与 control grant 分离。
- **Reserve 单事务 seam**（`billing/api`）：`ReserveRequest.Then func(tx.Tx) error`。billing store 在自己的 `db.Atomic` 内写 order+hold 后、commit 前调用；callback 用 `foundation/tx.Tx` 写 S2 的 task/binding/idempotency/audit；callback 错整笔回滚；校验/余额失败不调用；同 `(UserID,IdempotencyKey)` replay 返回原 order 且不执行 callback（consumer 用本地 `wrote` bool + 按幂等键回查/fingerprint）。`tx.Tx` 不做方言 rebind，callback SQL 自行按 SQLite `?` / PG `$n` 处理。
- **assets owner 读 + 服务端字节入库**（`assets/api`）：`ResourceManager.Resource(ctx,userID,resourceID)`（owner-scoped，缺失/他人 `ErrNotFound`；行存在=ready，kind 由消费方比对）；`ResourceManager.PutBytes(ctx, UploadRequest, data)`（服务端保存字节 + 配额 admission + 资源行/used/reservation 同事务；`(user_id,upload_key)` 幂等；`Kind` 默认 `file`；不做 provider 下载/暂存预算）。
- **S2 settings key 目录**：4 个 key 及默认见 §5；构造期 `Deps.Keys` 注入，消费方缺 key/非法 fail-closed。
- **P0-5 报价缺口已由 W5-X 关闭**（`billing.Quoter` 单入口 `Quote`；image/fixed/per_second/currency 快照；`16273d4`，PR19）：S2 必须经 Quoter 报价，不得自算价。P1-3 worker claim grant 仍移出（S2 worker 接入另行设计）；S2 域/适配器尚未开始。
