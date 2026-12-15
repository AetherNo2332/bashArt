# Slice 1 绿地业务逻辑缺口分析（2026-12-15）

> **问题**：已完成的 Slice 1 绿地（`F:\bashart\backend`）有没有业务逻辑缺失？
> **答案**：**有，而且是成体系的缺失。** 当前是"能力内核（纯函数 / 状态机 / 契约测试）已写，生产业务闭环没成立"的状态。
> 5 份只读子审计底稿在 `F:\bashart\.s1-gap\`（billing / identity / assets / governance / s2-contracts）。

## 0. 口径

- **目标**：`F:\bashart\backend`。内容与 greenfield 仓 `e71a17a`（Slice 1 提交）逐字节一致；只含 5 个 capability（audit / policysettings / identity / assets / billing）+ foundation + assembly + migrations，**没有** Slice 2 的 task/generation/logicalmodel/channeladmin/provider/workbench。
- **规格**：`docs/greenfield/01-slice-day0-and-w1a-spec.md`（§4.1–4.5、§6 验收）、`docs/greenfield/00-overall-construction-map.md`（Day 0、多实例、计费口径）。
- **旧仓**：`.ref-snapshot/pr10-1b8377ae5/backend/internal`（只读）；旧包业务拆解索引 `docs/legacy-s1-2/`。
- **重要边界**：`docs/legacy-s1-2` 的 414 文件范围**不含** identity / billing / assets 的旧包；其 `03-landing-playbook.md` §3 第 2 行写明 "billing 结算边界 … Slice 1 已封板，不在本轮拆解"。所以"S1 自身是否缺"要用 `greenfield/01` + pr10 旧源码核对；`docs/legacy-s1-2` 直接用于 **S2 消费 S1 的契约承载** 与跨域边界（task 对 billing / identity / assets / audit / policysettings 的用法）。
- **既有对账** `slice1-2-audit-report-2026-12-15.md` 的基线是 `96aa580`（Slice 2 状态）。本分析的行号全部回 `F:\bashart\backend` 本快照重核，**没有**照抄它的行号。
- **本轮实测**：`go test -race -count=1 ./...` 全 PASS；`go run ./scripts/arch` → 7 条守卫 0 findings。**"全绿"只证明守卫与现有契约测试通过，不代表业务完整**（下面每条缺失大多在测试盲区）。

---

## 1. 结论速览

| 层 | 判定 | 一句话 |
|---|---|---|
| 守卫 / 结构 | ✅ | G1–G7 0 findings；5 包独立 build、race 测试通过 |
| 5 项"必须修复"的硬门禁 | ✅（局部） | 72B 密码、income 七类、15m/40m 常量、NoRoute 只读守卫、首管理员并发等确有实现与测试 |
| S1 自身业务逻辑 | ❌ 大量缺失 | 计费结算边界、账号业务链、资产配额账、管理面鉴权均不完整（见 §2） |
| 生产装配 / 运行时 | ❌ 起不来 | `BuildSlice1` 因缺 `Billing.Provider` 构造必败；无人调用 `migrations.Apply`；billing HTTP 未挂、admin 零鉴权、所有后台循环未调度 |
| 给 Slice 2 的契约承载 | ❌ 撑不住 | 无订单读模型、无 usage 结算、无 Restore、无控制 Grant、无事务内审计、无按 owner 读资源 / 服务端字节入库（见 §3） |

**最重的 8 条（先看这些就够了）**

1. **生产启动直接失败**：`cmd/server/main.go:85-101` 没有向 `Slice1Deps` 传 `Billing`；`assembly/slice1.go:388-391` 把空 `Provider` 交给 `billing.New` → `payment.New` 在 `payment.go:90-92` 报 `Deps.Provider is required`。测试 `assembly/slice1_wiring_test.go:199` 手填了 `Provider:"test-provider"`，掩盖了这一点。
2. **生产不执行迁移**：`migrations.Apply` 全仓只在 5 个 `*_sqlite_test.go` 里被调用，`main.go` / `assembly` 无调用、无独立 migrate 入口。空库启动后所有表不存在。
3. **管理面零鉴权**：`assembly/slice1.go:164,171-172` 把 `/admin/audit`、`/admin/settings` 裸挂在 `graph.Routes` 上；无中间件（`cmd/server/main.go:106-112`）。审计 handler 直接收请求体里的 actor / created_at；settings 的 actor 取自 `X-Actor-Id` 头（`policysettings/surface/http/handler.go:88-94`）。匿名可改注册白名单 / 退款开关 / 存储配置，可伪造审计。
4. **billing 结算边界没落地**：`Settle(ctx, orderID, actualMicrocredits)` 只收一个金额（`billing/api/contract.go:57-58`）。实际 usage 分档（input / cached / cache-write / output）、video OutputTokens-only、价格快照、分时规则、`ChargeLimit` 截断、差额退回、Restore 都不存在；`Order` 也没有任何 usage 字段（`:138-157`）。
5. **billing 资金语义做反/做丢**：超 ChargeLimit 是报错不是截断（`billing/order/internal/logic.go:108-124`）；`Settle` 只把 `reserved -= actual`，不退 `reserved - actual`（`:146-151`）；允许 `settled→refunded`（`:50-64`）；固定 reference `order:<id>:refund` 让第二次部分退款"静默成功但不退钱"（`:161-173`、`order/order.go:326-355`）；支付回调不看实付金额 / 币种 / 交易号（`billing/payment/payment.go:168-193`）。
6. **identity 的账号业务链缺失**：`Register` 直接建号（`identity/module.go:214-261`；HTTP `handler.go:113-128` 只要 username/email/password/display_name）——没有注册验证码、协议同意、注册开关，`sms_email_registration` 是死开关，`email_verified_at` 永不置位；改邮箱 / 重置密码没有 reauth 前置，验证码行不绑定 user/session（`module.go:340-365`、`290-292`）；`MailSender` 从未注入 → 所有验证码链 503（`assembly/slice1.go:89,267,539-546`）；OIDC 只取 UserInfo，不验 ID Token，state 不绑浏览器 Cookie（`identity/oauth/internal/oauth.go:226-296`、`surface/http/handler.go:312-350`）。
7. **assets 配额账不闭环**：`ReserveUpload` 只 Insert 预订不消费不释放（`assets/quota/quota.go:108-165`），四条 ingest 写路径不查配额；`used_bytes` 只增不减（`assets/store/sql.go`），删除不回收、`over_limit_since` 只置不清；`user_storage_grants` 全仓无写入路径，而 `granted=0` 被当"无限制" → 7 天超容只读门在真实数据上永不生效。
8. **治理 / 运行时是孤岛**：审计零业务接入且没有事务内 Writer（`audit/api/contract.go:12-17`）；policysettings 的 `Validate` 钩子从未注入、无 CAS/revision/Delete、写 key 是硬编码白名单（`policysettings/module.go:218-247`）；4 个开关 3 个无消费方；后台循环（identity sweep、billing patrol / auto-refund、assets deletion / offload / probe）全无调度；billing HTTP 未挂载；assets 只有 `guard.Wrap(NotFoundHandler())`。

---

## 2. 按域缺口（去重后的主清单）

> 行号均指 `F:\bashart\backend\` 下文件。完整逐条（含旧仓坐标、影响、判据）见 `.s1-gap/*.md`。

### 2.1 billing（钱）

| 严重度 | 缺口 | 证据 |
|---|---|---|
| P0 | 实际 token 用量分档结算不存在；`Order`/`QuoteRequest` 只有单一金额/单价；迁移有价格快照列但 api/store 不读不写 | `billing/api/contract.go:57-58,138-157`；`billing/pricing/internal/logic.go:129-135`；`migrations/00005_billing.sql:33-62` |
| P0 | `ChargeLimit` 超限报错而非截断；`Settle` 不退 `reserved-actual`；被结算订单不在自动退款扫描内 | `billing/order/internal/logic.go:108-124,146-151`；`billing/order/order.go:282-314`；`billing/refund/internal/logic.go:15-18` |
| P0 | 支付回调不校验 `PaidCents`/`Currency`/tradeNo；`Notification` 连 tradeNo 字段都没有，无唯一约束；商品只有积分，无 storage 权益/限购 | `billing/payment/payment.go:168-193,238-277`；`billing/api/contract.go:248-271` |
| P0 | 固定 `order:<id>:refund` → 第二次部分退款静默 no-op；首次部分退款即把未结算单置 `refunded`；`settled→refunded` 被允许 | `billing/order/internal/logic.go:48-64,161-173`；`billing/order/order.go:318-355` |
| P1 | reserve/settle/refund/payment/wallet/referral 跨表非原子：如 Reserve 先独立事务 Insert 订单再独立事务 Apply 流水；Settle 先 Update 后记流水；Refund 先流水后 Update | `billing/order/order.go:157-206,258-315,318-356`；`billing/payment/payment.go:238-277` |
| P1 | 自动退款语义缩水：`auto_refund_enabled` 无人读；40m 套 reserved/running/uncertain 三态（旧：仅 running 要 40m）；退避 30s→30m（旧 2m→1h）且 Load 遇过期值返回 false 导致永远回 30s；无游标（Scan 取 updated_at DESC 的 500 条） | `billing/refund/internal/logic.go:15-18,28-31,85-97`；`assembly/slice1.go:405-418`；`billing/store/store.go:367-389` |
| P1 | 通知重试 15s×20 / 通知收件箱 / 过期关单 / 失败下单（create_failed）状态 / PayURL 持久化缺失；T+1 只做单向对账，同日第二次 `Reconcile`/`Export` 必撞 `payment_reconciliation_runs(day)` 唯一索引；CSV 行数静默截断 | `billing/payment/payment.go:196-235`；`billing/payment/internal/logic.go:15-21`；`00005_billing.sql`（reconciliation day 唯一）；`billing/module.go:266-296` |
| P1 | 返佣脱离绑定/设置/支付触发（`BindReferral` / `ReferralCommission` 无 caller）；`referral_profiles` 无写入；`payment.credit` 不触发返佣 | `billing/module.go:311-319`；`billing/payment/payment.go:238-277` |
| P1 | 完整价格/配额快照（price tier / currency / token rules / video formula / reference video）列有、api 无、store 不读写；无分时规则、无参考视频计费 | `00005_billing.sql:38-50`；`billing/api/contract.go:138-157` |
| P2 | 取整改 floor（旧 ceil）；文本估算只看 prompt；`MaxOutputTokens` 调用方在 S2 不传；CSV 防注入只看首字节；15m 巡检只统计最近 500 条 | `billing/pricing/internal/logic.go:87-110,129-139`；`billing/module.go:300-309`；`billing/order/order.go:140-154` |

**已实现未接线 / 空壳**：billing HTTP handler 存在但 `BuildSlice1` 根本没 import / 挂载（`assembly/slice1.go:157-199`、`billing/surface/http/handler.go:46-59`）；且它自身无鉴权、ledger 信 query `user_id`、orders 信 body 的 `user_id`/`actor_user_id`。`wireBilling` 注入 `Gateway: noGateway{}`（Open/Parse/Settlements 全 ErrUnavailable）与 `Facts: noEvidence`（恒 nil）→ 即使调度了自动退款也恒 0 候选（`assembly/slice1.go:377-391,432-449`、`billing/refund/internal/logic.go:33-42`）。`ScanRefunds`/`Patrol` 全仓无调用。

### 2.2 identity（人）

- **P0**：`/admin/*` 零鉴权已见 §1；`identity.Module.Authorize` 在生产无任何调用（`assembly`/`cmd` 全文无 `Authorize`）。
- **P0**：`ChangeEmail` / `ResetPassword` 无当前密码或 reauth 前置；`RequestCode` 匿名可用且不写 `user_id/session_id`；schema 三列恒空 → 会话泄露即可改邮箱→接管（`identity/module.go:290-292,340-365`、`identity/verification/verification.go:123-132`、`identity/store/store.go:335-344`）。
- **P1**：`MailSender` 未注入（`assembly/slice1.go:89,267,539-546`）→ 验证码登录、改邮箱、重置密码、邮箱验证全部 503。
- **P1**：注册链路缺注册开关 / 注册验证码 / 协议同意 / 邮箱验证闭环（`identity/module.go:214-261`；`verification/purposes.go` 的 `verify_email` 可发不可兑；`email_verified_at` 仅 OAuth 分支按 `result.EmailVerified` 置位）。
- **P1**：OIDC 只做 code→token→userinfo，不验 ID Token 的签名/iss/aud/nonce/exp；`email_verified` 未采信即建号；subject 未按 issuer 归一；OAuth state 未与浏览器 Cookie 绑定（`identity/oauth/internal/oauth.go:226-296`；`identity/module.go:412-499`；`surface/http/handler.go:312-350`）。
- **P1**：会话签发/凭据轮换缺快照 CAS（`identity/store/store.go:176-212,217-235`）：并发登录可把刚改的 password_hash 写回旧值；登录/注册/改密无频控；未知账号与错码响应不同 → 可枚举（`identity/module.go:265-287,369-397`）。
- **P2**：Cookie 名/TTL（24h vs 旧 30d）/恒 Secure；白名单缺 key 时放行、按后缀匹配、无 100 上限；验证码频控窗口/键与旧不同；头像收 GIF / 不居中裁方；`email_logs` 90d sweep 无调度；停用 admin 会永久阻塞首管理员补选。

**已实现未接线**：`identity.Sweep` 无调用方；`TargetAuthorizer` 只能判 kind/owner/capability，**没有 target ID / epoch / 归属实体校验**，也不发 Grant（`identity/api/contract.go:30-35,99-103`）；`PublicAuthUser` 有实现但无任何 HTTP 投影。

### 2.3 assets（存储 / 素材）

- **P0**：上传预订只 Insert，不消费不释放；四条 ingest 写路径完全不查配额，容量准入非原子（`assets/quota/quota.go:108-165`；`assets/ingest/ingest.go` 无 quota 调用）。
- **P0**：`used_bytes` 只增不减（`assets/store/sql.go:20-26`）；删除不回收额度（`assets/deletion/deletion.go`）；`over_limit_since` 只置不清（`assets/quota/internal/logic.go`）。
- **P0**：`user_storage_grants` 无任何写入路径；`granted=0` 被当无限制 → 7 天宽限 / 只读门只在手工构造的假端口中成立（`guard_test.go:68,87-113` 自证）。
- **P1**：AssetCatalog 只实现 `Create/Get/Pin`，无 `AssetVersion`/`Representation`/`Folder` 写路径 → 生产里 `Pin` 永远 ErrNotFound（`assets/catalog/catalog.go`、`assets/store/store.go`）。
- **P1**：`MediaProber` 只有纯 Go `Probe`，没有 `ProbeAndTranscode` / 转码 / 32MB 图片 / 远端 8MB head；`NeedsTranscode` 把 AV1/VP9/非 AAC/非 faststart 全判需转码；`BackfillProbe` 拿锁后 `return 0,nil` 空壳（`assets/probe/probe.go:83-95`、`probe/internal/mp4.go:127-130`）。
- **P1**：三级 bucket 回退只走 System（`storageSetting(ctx,"")` + `userStorageLookup` 恒 false，`assembly/slice1.go:688-732`）；`allow_user_s3` 零消费者；只有 Local 驱动；`ResolveURL` 签出的 `?d=` 无解码端；`T.Open` 不在 api、`Open` 不验过期。
- **P1**：分片完成不核 `ReceivedBytes==TotalSize`、`TotalSize=0` 可零记账；过期会话永不清理，同 `upload_key` 永久卡死；残片不删；32 上限非原子。
- **P1**：offload 预算只统计"成功/待转存"而非真正占盘副本；熔断打开时绕过预算/磁盘检查；转存成功不切资源位置；`InsertResource` 与 `CommitUsage` 非原子 → 失败后重试永久漏记用量。
- **P2**：配额边界 `>` vs 旧 `>=`、KV 失败会 `Del` 清整日计数；删除仲裁 all-or-nothing、无 purge、不删 `PlaybackObjectKey`；只读 guard 把 DELETE 也 507（超容后无法删文件自救）。

**已实现未接线**：`assembly/slice1.go:192` 只有 `assetsGuard.Wrap(http.NotFoundHandler())`；`assets/surface/http/` 只有 `guard.go`，无 upload/register/resolve/delete/catalog handler，也无 `?d=` 解码端点。删除 outbox / offload / probe 回填无生产循环。`Refs: noReferences{}` 恒 false（`assembly/slice1.go:303-306,674-679`）。整个 assets 能在生产跑到的只有 guard 的 `Status`。

### 2.4 audit + policysettings + assembly

- **P0**：see §1 (admin 无鉴权；审计零业务接入；`Journal.Insert` 无事务句柄，`WrapSQL` 只认 `*sql.DB` → 无法与业务写同事务，`audit/api/deps.go:11-14`、`audit/journal/journal.go:49-63`、`audit/store/store.go:178-196`)。
- **P0**：`migrations.Apply` 无生产调用（仅有 5 个 `*_sqlite_test.go`）。
- **P1**：`policysettings` 的 `api.Deps.Validate` 从未注入（`assembly/slice1.go:223-243`）；Set 只做"是合法 JSON"的结构校验；无 CAS/revision/Delete/tombstone；写 key 硬编码白名单（`module.go:218-247`）→ S2 的 `workbench.*` / 超时 / 并发等动态开关无法写入。`email_domain_whitelist` 缺 key 时 fail-open；`auto_refund_enabled`、`allow_user_s3`、`sms_email_registration` 三个 key 无消费者。
- **P1**：所有后台循环缺位：`identity.Sweep`、`billing.Patrol/ScanRefunds/ApplyRefund`、`assets.RetryDeletions/DrainOffloads/BackfillProbe` 全无调用；`cmd/server/main.go:106-134` 只起 HTTP server。
- **P1**：审计脱敏退化：生产注入 `redact.Scrub` 只按 key 且 `isSensitive` 不含 `session_token`（`foundation/redact/redact.go:97-117`）；`summary` 按 512 字节拒绝而非旧 500 rune 截断+脱敏；Entry 无 reason/request_id/trace_id。
- **P2**：`BASHART_TIMEZONE` 只出现在启动日志；15m/40m 阈值无配置入口；`BASHART_GRANT_KEYS` / `BASHART_DESCRIPTOR_KEY` 未设时**每进程随机** → 多实例不共享（`cmd/server/main.go:174-222`）；无默认 seed（topup_products / referral_profiles / policysettings 全空）；版本广播只发不收；广播失败把已落库的 Set 返回 503。

### 2.5 给 Slice 2 的契约承载（据 docs/legacy-s1-2）

`docs/legacy-s1-2` 对 task / workbench 等的要求里，S1 契约撑不住的主要有：

| S2 要求（legacy-s1-2 坐标） | S1 缺什么 |
|---|---|
| TSK-04 Snapshot 需 `Billing{Status,Amount,Charged,Refunded}`；tsk-02 ApplyRetryCap 读账单（`L1/task.md:144,145,158`） | `billing` 只有写订单，**没有 Order 读模型**；`api.OrderManager` 无按 ID 读（`billing/api/contract.go:52-65`） |
| 终态矩阵 / 媒体恢复 `charge|waive` / 重试上限需 Restore、按 usage 结算、ChargeLimit、差额退回（`03-landing-playbook.md:86`、`L1/task.md:69-80`） | Settle 只收一个金额；无 Restore（`order/internal/logic.go:50-64` 只允许从 uncertain/settled 去 refunded）；`settled→refunded` 会把 BillingStatus 变成 refunded |
| TSK-01：先授权→路由→报价→单事务 `Reserve` + tasks + binding + idempotency | `Reserve` 无法加入外部事务（api 没有 tx 参数，且自身 Insert+Apply 两段） |
| task 需控制 Grant `{ID,Subject,Owner,Target,Capabilities,Epoch,ExpiresAt}`，TargetAuthorizer 查真实目标归属/epoch（`L1/task.md:124-128`、`L1/taskadapters.md`） | `TargetAuthorizer.Authorize` 只收 `Kind/Capability/Owners`，无 target ID / epoch；不发 Grant；现有 Grant 只是 worker bearer token（`identity/api/contract.go:30-35,99-131`） |
| 管理写要审计，最好同事务（`L1/channeladmin.md:129,144`、`L1/workbench.md:15`） | audit 无 TxWriter；`Recorder.Append` 自带 store 事务，无法并入业务事务 |
| 所有动态开关归 policysettings（`00:86`、`L1/workbench.md` governance） | 写 key 白名单封闭；S2 的新开关/阈值无法落库 |
| workbench/task 引用校验与结果登记（`L1/workbench.md` tasks.go；`L1/task.md:30,159`） | assets 无按 owner 读资源（引用校验无法走 api）、无服务端字节入库/下载/暂存（`RegisterStore` 只登记已存对象）、无版本/Representation 写入 |
| W1 生图需 image / fixed_request / per_second 报价 | Quoter 只支持 text / video 两种公式（`billing/module.go:134-143`） |

**不算 S1 缺失**：task 状态机/终态矩阵本身、RouteAttempt/选路/轮询、channeladmin/logicalmodel 目录与价档规则、workbench 批次/目录/视图、结果写回、creationplatform 拆除、文本回放、管理端用户治理——这些在 `docs/legacy-s1-2` 里明确是 S2/后续切片。`yingce.payment/v1` 进程插件、`/api/ai/custom`、ModelProbe 属规格明确延后。

---

## 3. 已核对"没缺"的关键行为（防误报）

- 守卫 G1–G7 = 0 findings；`go test -race ./...` 通过。
- identity：72B UTF-8 密码双路拒绝；改密后旧会话全失效（一次端口调用）；`PublicAuthUser` 返回真实 provider；首管理员并发只成功 1 个；`TargetAuthorizer` 未知 kind / 跨 owner / 超 100 owners / 过期 / 能力超限 fail-closed；scopeauthz 会**重读**账户 status。
- billing：`"income"` 七类正确（含 payment_topup / referral_commission）；五态状态机；15m / 40m 常量与 Normalized；同 `(user_id,idempotency_key)` 并发只记一次；`income` / 退款上限算术；`payment` 每用户最多 5 个在途订单、库存扣减/关单回补、回调 1MB 上限、同回调重复入账只一次；`Apply` 账本行锁+条件余额+版本自增+流水在同一事务；`TextTokens=(runes+3)/4`、Seedance 基础式 +10% 与旧一致。
- assets：NoRoute / 空路由在只读超容宽限过期后仍拒（guard 修好了）；AES-256-GCM sealed descriptor + ttl/4 单窗；删除"先物理后 DB + failed outbox"及退避/租约/批量数值；分片几何 / TTL / 32 会话与多实例 DB 态；共享 KV 熔断；纯 Go MP4 解析（moov/stsd）；迁移表/索引/ownership；未迁入 `MigrateLegacyStorage`。
- audit：只有 Append/Query、limit≤100、必填字段、分页；policysettings：`Get/Set/Snapshot` 三方法、强类型读取 fail-closed（Bool/Strings/Int64）；Redis 为必需且租约/计数器走 Redis。

**但注意**：这些大多只在 `contracttest` / 子包单测 / 假端口（手填 `Granted:1<<40`、`zeroDB`、手写 raw SQL 插入 assets 目录行）下成立；生产装配并未把它们串起来。

---

## 4. 建议的回补顺序（先阻断，后语义，最后精度）

1. **让进程能起来**：注入 `Billing.Provider`（config）；启动调用 `migrations.Apply`；给 `/admin/*` 与 `/billing/*` 套 session→Principal→admin 鉴权；挂上 billing HTTP。
2. **钱**：`SettleRequest` 带实际 usage＋分档价＋ChargeLimit 截断＋差额退回（保持 `settled`）；把订单读模型、Restore、价格快照补进 billing api/表；支付回调校金额/币种/tradeNo；修固定 refund reference key；把 reserve/settle/refund/payment 做成单事务；恢复 auto-refund 的开关/状态门槛/退避/游标。
3. **权**：identity 注册验证闭环、改邮/重置 reauth、`MailSender` 注入、OIDC ID Token 校验 + state Cookie、会话写 CAS。
4. **账（assets）**：配额预订消费/释放、ingest 配额门、used_bytes 回收、grant 写入；素材目录/版本写入、probe/转码/回填。
5. **治理**：各 S1 管理写接 audit（+ 事务内 Writer）；policysettings 注入 Validate / CAS / 放开 key 目录；调度所有后台循环。
6. 再按 `docs/legacy-s1-2` 补 S2 消费面（Order 读模型、控制 Grant、assets 读模型/字节入库、审计 Tx、开关目录）。

---

## 5. 子审计底稿（完整逐条证据、旧仓坐标、影响与 ❓拍板项）

| 底稿 | 覆盖 | 条目 |
|---|---|---|
| `.s1-gap/billing.md` | billing 内部 / S1 结算边界 | P0×4、P1×7、P2×5、未接线×6 |
| `.s1-gap/identity.md` | identity 全链 | P0×2、P1×11、P2×10 |
| `.s1-gap/assets.md` | assets 全链 | P0×3、P1×6、P2×4 |
| `.s1-gap/governance.md` | audit / policysettings / assembly / cmd | P0×4、P1×7、P2×4 |
| `.s1-gap/s2-contracts.md` | Slice 1 → Slice 2 契约承载 | P0×12、P1×5、P2×7（与按域报告有重叠） |

> 计数为各底稿自己的编号，跨底稿有重复（例如 admin 无鉴权同时出现在 identity / governance；usage 结算同时出现在 billing 与 S2 契约）。读结论请按主题去重，勿把条目数当独立缺陷数。
