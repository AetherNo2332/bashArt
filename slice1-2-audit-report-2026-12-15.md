# Slice 1 + Slice 2 业务逻辑完整度对账（最终·只读）

**基线**：绿地 `feat/slice2-w1bc` @ `96aa580`；旧仓 `HEAD 1b8377ae5`（与蒸馏声明一致）。蒸馏取 `origin/docs/rewrite-consolidation:docs/distilled/{README.md,01,02,04}`。
**引用简写**：`新`=`D:\DevProjects\bashArt-greenfield\backend\`；`旧`=`D:\DevProjects\pr10-agent-sdk-v2\backend\internal\`。
六个只读子审计（identity、billing、assets、task、models、runtime）均已回收，全部合并于下。**全程只读，未改文件、未做 Git 写操作、未跑构建/测试**；未核实范围仅为“测试运行结果”。

**总判断**：纯函数与单包 contract test 较齐；但**当前 `cmd/server` 的注入会在启动装配期直接失败**，即使绕过，计费终态裁定、Token 实际结算、取消/媒体恢复、任务与资产 HTTP 面、除自动退款外的后台循环均缺失或未接线。下面用【PR14 阻断】【PR14 安全】【PR14 真缺失】【后续分片】标注归属。

---

## 1. ❌ 缺失 / 漏实现

### A. PR14 必须回补（阻断/安全/真缺失）

1. **【PR14 阻断】生产组合根必在 `payment.New` 失败：`cmd/server` 没注入 `Billing.Provider`。**
   新：`cmd/server/main.go:88-107` 的 `Slice1Deps` 未填 `Billing`；`assembly/slice1.go:393-406` 把空 Provider 传入；`capability/billing/module.go:75-83` → `payment.New`；`capability/billing/payment/payment.go:90-92` 空 Provider 直接报错。仅两处测试填了：`assembly/workbench_e2e_test.go:198`、`assembly/slice1_wiring_test.go:199`。
   旧：`payment/service.go:119-130` 无已配置/启用渠道不得下单；蒸馏 `01:56-60`。

2. **【PR14 安全】`/billing` 查询、改账、导出完全丢失 `currentUser`/`RequireAdmin`。**
   新：`capability/billing/surface/http/handler.go:189-210` ledger 直接按 query `user_id`，不调 `caller`；`:229-270` `/billing/orders` 可匿名 `reserve/running/settle/refund/uncertain/resolve`，`actor_user_id` 直接取请求体；`:303-322` recon export 无管理员校验。
   旧：`handler/wallet_routes.go:11-27` 只查本人；`billing/application_wallet.go:136-142,196-219` RequireAdmin；`payment/app_export.go:30-35` RequireAdmin。

3. **【PR14 安全】`/admin/audit`、`/admin/settings` 匿名可写；策略接口信 `X-Actor-Id`。**
   新：`assembly/slice1.go:163-176` 无外层鉴权直挂；`capability/audit/surface/http/handler.go:37-48,82-99` 接受任意 actor 写/查；`capability/policysettings/surface/http/handler.go:82-99` 信任请求头；`assembly/workbench.go:104` 原样返回 `slice1.Routes`，`cmd/server/main.go:113-115` 直接做 Handler。可匿名改 `auto_refund_enabled`、邮箱白名单、`workbench.enabled`。
   旧：`auth/verification_policy.go:36-44` 写前 RequireAdmin；旧审计是业务事务内 Writer（`audit/audit.go:164-198`）。

4. **【PR14 安全】`ResultSink` 无租约复验投递；`TargetAuthorizer` 只判 allowlist + owner==user，不查目标实体。**
   新：`capability/taskadapters/authorizer.go:63-75` 只调 identity 通用 Authorize；`capability/identity/scopeauthz/internal/policy.go:25-35,86-101` 仅 kind 白名单与 owner 相等；唯一接线把 target 硬编码 `{Kind:"workbench",ID:principal.UserID}`：`assembly/workbench_adapters.go:220-222`。`capability/taskadapters/sink.go:14-16,46-54` 的 `Deliver(ctx,taskID,completion)` 无 lease/envelope，且 `assembly/workbench_worker.go:271-289` 从不调用 Sink。
   旧：`taskadapters/canvas/authorizer.go:86-128` 查真实目标归属/epoch；`taskadapters/canvas/sink.go:45-105,125-144` 写回前复验 lease/envelope/binding/grant；`task/worker_delivery.go:100-189` 的终态投递失败不回滚语义因此无处落地。

5. **【PR14 真缺失】`/api/tasks` 整面缺失、`/api/workbench/tasks` 不能替代限流/16MB；`QuoteTask` 无路由。**
   新：`assembly/workbench.go:221-237` 仅 admin/`/api/models`/`/api/workbench/`；`capability/task` 无 `surface/http`（方法集 `capability/task/module.go:59-127`）；`modules/workbench/surface/http/handler.go:18,64-67,241-243` 统一 `1MiB` 且无限流；全库无 `TaskCreatePerMinute`/`16<<20` 任务体限制。`QuoteTask`（`capability/task/module.go:63-66`、`intake/intake.go:148-187`）仅 contracttest 调。
   旧：`handler/routes.go:17-29,74` 的 `tasks:<user.ID>` 限流/16MB；`handler/logical_models.go:45-60` 的 `/api/models/:id/quote`。旧 `POST /api/ai/models` 是 W1 延后的自定义渠道探测，不计缺失。

6. **【PR14 真缺失】在途限制、内联媒体拒绝、全部任务/存储准入配额未实现。**
   新：`capability/task/intake/internal/rules.go:29-69` 仅字段校验；`capability/task/api/deps.go:37-48`、`store/store.go:128-238` 无活动任务数、配额、pending 字节端口；仅 workbench 的引用≤20（`modules/workbench/module.go:300-302`）。
   旧：`task/creation.go:149-195` 拒超限与递归内联 `data:image/video/audio`；`task/quota.go:17-59`、`task/application/storage_admission.go:46-80` 的 StructuredDataMB/AssetCount/CanvasCount/TaskCount/TaskDataGB/APICallLogCount/StoredFileGB（`stored+pending>=limit`）及 UTC 日上传余量。

7. **【PR14 真缺失】计费终态裁定矩阵缺失；成功反成“先结算后写终态”，`uncertain` 无写入路径。**
   新：`assembly/workbench_worker.go:264-269` 任意失败直接 `FailClaimed`；`capability/task/module.go:111-121` 不结算、留扫描；`:271-290` 成功固定按 `lease.AuthorizedMicrocredits` 调 `CompleteClaimed`；`capability/task/execution/execution.go:156-174` **先 `billing.Settle` 再 `store.FinishTask`**，结算失败或终态失败使钱/任务分裂；全库无 `submission_uncertain` 写入（表 `00009_task.sql:5-49`，`store.go:448-455`）；无 `execution_diagnostic_json`/`result_persistence_failed`。
   旧：`task/runtime/terminal.go:104-196,221-248,317-322`（准备失败按是否触达上游、执行失败 `providerSucceeded`/`BillingFailureRequiresReview` 判 `uncertain`，结算失败转 uncertain 不回滚终态）；`task/runtime/billing.go:126-158`；`repository/finance_billing_queries.go:70-77` 排除 `result_persistence_failed`。新 `billing.MarkUncertain`（`billing/module.go:198-206`）有 HTTP 入口却从未被 worker/task 调用；“上游成功但落盘失败→fail→自动退款”是新风险。

8. **【PR14 真缺失】Token 实际用量分档结算全缺：无 video-only OutputTokens、无未命中/缓存命中/缓存写入、无 ChargeLimit 截断。**
   新：`capability/billing/api/contract.go:57-58` 的 `Settle(orderID,amount)` 只收整数，`Order`（`:141-160`）无 usage/价格档字段；`billing/pricing/internal/logic.go:129-138` 用同一 `TokenMicrocredits` 乘 prompt 与 output；`assembly/workbench_worker.go:286-289` 把实扣设成预留额；迁移 `00005_billing.sql:38-50` 的用量/价格快照列在 `billing/store/store.go:834-844` 不读不写。
   旧：`repository/finance_billing.go:664-695` video 仅 OutputTokens、非 video 拆 Input-Cached-CacheWrite/Cached/CacheWrite；`:188-221` 按实际用量、ChargeLimit 截断、差额即退可补扣。新 `order/order.go:282-314` 不释放 `actual<reserved` 的差额。

9. **【PR14 真缺失】任务取消与 `provider_cancellation`（5s/1m/41 次）整链不存在；UI action 是空承诺。**
   新：`capability/task/view/view.go:76-92` 仍宣称 queued/running 可 cancel、failed 可 retry，但 `task/module.go:58-127` 无 Cancel/Retry；`provider_cancel_status` 只在 `migrations/00009_task.sql:35` 有列，无实现无循环。
   旧：`task/cancel.go:73-123`；`task/application/provider_cancellation.go:14-40,83-105`。

10. **【PR14 真缺失】媒体恢复 `[15s,1m,3m,10m]` 与已退款禁二次扣费流程不存在。**
    新：仅 `migrations/00009_task.sql:36` 列与 `capability/task/retry/retry.go:50,70-75` 布尔守卫；无 checkpoint 写入、无恢复执行入口（`task/module.go:58-127`）。
    旧：`task/application/media_recovery.go:48-50,224-246`（4 次/20m 窗口/32 条/URL≤16384）；`:438-469` 已退款只能管理员显式 `charge|waive`。

11. **【PR14 真缺失】文本增量/SSE 回放/ReplayService 全缺；文本任务实际无法完成。**
    新：`migrations/00009_task.sql:108-114` 仅建 `task_text_deltas` 表，无读写 Go；`foundation/sseframe/sseframe.go:65-139` 仅纯编码/游标，全库无调用；`assembly/workbench.go:221-237` 无 SSE 路由。`capability/provider/text/internal/text.go:117-181` 把回答放 `Result.Text`，而 `assembly/workbench_worker.go:298-306` 只收 Images/Videos/Audios，`:276-278` 因 outputs=0 直接 fail → 文本任务必败。
    旧：`handler/routes.go:78-133,225-278`；`provider/text/replay.go:16-20,91-119`（≤1000 条、24h/7d）；`task/application/replay_service.go:101-144`。旧 `relaySSE` 仅自定义中转，延后不计。

12. **【PR14 真缺失】分离轮询 48h、迟到结果 2m/24 次、幂等创建 3 次、下载重试 3 次全缺；multipart 被硬拒。**
    新：`assembly/workbench_worker.go:115-129` 只创建一次；`:189-243` 单循环无分离阶段/重试分类；`:309-313` 首次下载失败即 fail；`MaxDownloadTries` 仅赋值（`generation/api/contract.go:16-18,101`）；`PollState` 无 deadline/queue 字段（`:89-114`）；`capability/provider/transport/internal/transport.go:93-95` 对任何 `spec.Files` 直接 `ErrInvalidRequest`。
    旧：`generation/protocol_result.go:20-25,45-83`；`task/application/worker_polling.go:16,56-70`；`protocol/result_rules.go:145-164`；旧 multipart 见 `protocol/manifest.go:35-40,543-557`、`protocol/builtin.go:193-209`。

13. **【PR14 真缺失】CreditPolicy 整项缺：注册赠送、签到、奖励上限；单价/Token 价上限未实现。**
    新：`capability/billing/module.go:24-32` 无 credit/policy；`wallet/internal/logic.go:17-28` 仅 `signup_bonus/checkin_bonus` 字符串；`pricing/internal/logic.go:117-119,147-149,181-183`、`logicalmodel/module.go:104-109,285-289` 只校验非负无限额。
    旧：`credit/policy.go:16-61`（注册上限 1e6×CreditScale、签到 1e5×CreditScale、倍率 1..1e6）；`credit/wallet.go:149-167`（`signup:<userID>`、`checkin:<userID>:<UTC-date>`）；`credit/cost.go:8-41`。

14. **【PR14 真缺失】支付回调不看实付金额/币种/交易号；商品权益仅积分、无 storage/限购。**
    新：`capability/billing/payment/payment.go:168-193` 仅用 Provider/ProviderOrderID/Status，忽略 `PaidCents/Currency`（字段在 `api/contract.go:261-274`）；`:238-277` 直接按订单 `CreditedMicrocredits` 入账，无 tradeNo；`api/contract.go:250-259` Product 无 kind/storage/限购。
    旧：`payment/service.go:257-271` 比金额/币种；`repository/payment.go:291-346,355-376`（tradeNo 非空且同 provider 不复用、防重放、按 `credits|storage` 发放）；`model/models_payment.go:16`、`payment/products.go:146-166`。

15. **【PR14 真缺失】注册验证与注册策略被整体绕过；`cmd/server` 未注入 `MailSender`。**
    新：`capability/identity/module.go:214-260` 的 Register 不接验证码/协议/注册开关；`surface/http/handler.go:113-128` 无 ticket/terms/emailCode；`policysettings/api/contract.go:69-70` 的 `sms_email_registration` 只有定义无消费者。`cmd/server/main.go:88-105` 未赋 `MailSender`，`assembly/slice1.go:279,555-559` 在 Deliver 返 `ErrUnavailable` → `/identity/codes`、验证码登录、改邮箱、重置密码全必失败；全仓无 SMTP/短信 adapter。
    旧：`auth/auth.go:152-155,182-225`（术语同意、registration.Enabled、EmailRequired/verificationRequired）；`auth/verification_policy.go:14-78`；`auth/email_smtp.go:37-64`、`auth/verification.go:186-194`。

16. **【PR14 真缺失/安全】OIDC 用 UserInfo 简化替换 ID Token 校验链；state 未绑浏览器 Cookie，未验邮箱仍建号。**
    新：`capability/identity/oauth/internal/oauth.go:180-250,252-296` 只 code→access_token→userinfo 取 sub/email；`capability/identity/module.go:412-470` Email 非空即建号，忽略 `EmailVerified`（`:469`），subject 未做 `HashToken(issuer+"\x00"+sub)`；`surface/http/handler.go:312-350` 的 begin/complete 不设/不校验 state Cookie。
    旧：`auth/oidc.go:168-199`（签名/issuer/subject/nonce/azp，仅 email_verified 采信）；`handler/auth_oidc.go:15,33,42-69`（`__Host-yingce-oidc-state` HttpOnly/Secure/SameSite=Lax/600s、常量时间比对）。

17. **【PR14 真缺失】Assets 无任何业务 HTTP API；只挂 quota guard + NotFound。**
    新：`assembly/slice1.go:199-204` `assetsGuard.Wrap(http.NotFoundHandler())`；`capability/assets/surface/http/guard.go:59-92` 只鉴权/看配额后调 next；该包无业务 handler。`assets/module.go:177-242` 的 ReserveUpload/UploadChunk/CompleteChunk/RegisterDirect/DeleteResources/ResolveURL/Status 等只在 contracttest/单测可达；生产仅 worker 的 `ResolveURL`(178) 与 `RegisterStore`(318)。签出的 `?d=token` 无端点解封。
    旧：`handler/user_data.go:33,163,195,240-251`、`handler/resource_upload_session.go:129-136`、`handler/user_data_assets.go:21,39,63,239`、`handler/storage_grants.go:13-58`。

18. **【PR14 真缺失】上传配额预留是孤儿代码；已用容量只加不减；grant 模型缺关键字段。**
    新：`capability/assets/quota/quota.go:110-159` 的 Reserve 只有 `assets/module.go:177-180` 转发，无生产调用；`ingest/ingest.go:125-209` 不检查/消费/释放配额；`store/sql.go:20-26` 只有 `used_bytes=used_bytes+?`，`store/store.go:138-159` 永远正增量；`deletion/deletion.go:123-143` 不更新用量、不清 `over_limit_since`。`migrations/00004_assets.sql:89-94` 的 `user_storage_grants` 仅 `(user_id,granted_bytes)`，无 duration/expires/revoked/source；全仓无写入该表的 Go；旧 `StorageStatusCacheTTL=15s`、`MaxUserStoredFileBytes=1<<50`、`MaxStorageGrantBytes=100_000<<30`、`MaxStorageGrantDays=3650` 在新仓均不存在。
    旧：`storage/application_upload.go:13-53`；`repository/upload_reservations.go:49-70,122-165`；`storage/application_capacity.go:73-79`；`storage/quota.go:13-19`、`model/models_storage.go:14-34`。

19. **【PR14 真缺失】`probe.Backfill` 拿锁后 `return 0,nil`（空壳）；过期分片不回收；图片转码与 `MediaOrigin` 无对应类型。**
    新：`capability/assets/probe/probe.go:83-95` 只 `TryAcquire` 后 `return 0,nil`，不读 DB/不探测/不更新；`ingest/ingest.go:146-148` 过期仅返 `ErrNotFound`，不删 `chunks/*`/DB 行；全树无 32MB 转码、无 `MediaOrigin direct|store|cleaned`/`MediaDescriptor`。
    旧：`assets/resource/dimension_repair.go:105-139`、`transcode/repair.go:37-58`；`handler/resource_upload_session.go:87-127`；`handler/resource_transcode.go:19-68`；`assets/media_descriptor.go:8-39`。

20. **【PR14 真缺失】生成结果写 OSS 失败不走本地兜底；offload 成功也不把资源行切到 OSS。**
    新：`assembly/workbench_worker.go:314-321` 直接 `objects.Put`，失败即 `completeResult:272-275`→fail，从不调 `OffloadLocal`（`assets/module.go:249-252`）；`assets/offload/offload.go:150-203` 成功只 Put 对象并置 job done，不改 resources 行（`api.Resource` 也无 provider/endpoint/storage_setting_id；缺列见 `migrations/00004_assets.sql:5-18`）。唯一实现是同目录 localfs（`cmd/server/main.go:70`）。
    旧：`assets/resource/generated_fallback.go:157-231`（失败落本地并建 offload job、改资源指向）；`assets/resource/offload_worker.go:135-184`（`SwitchResourceToObjectStorage`）。

21. **【PR14 真缺失】Workbench `InputContract`/`ReferenceSlot` 只迁极小部分；无 `referenceKinds`/`MediaTypes`/`MaxCount`/`MinCount`/`ResourceKind`，不校验 tool.Kind 与请求 kind。**
    新：`modules/workbench/catalog/catalog.go:70-82,273-317` 的 slot 只有 key/kind/roles/required；`module.go:94-101` 的 Resolve 输入无请求 kind；无逐槽上下限、无 `PromptRequired/MinTextReferences`、无旧 `containsSensitiveURL`；`Parameters map[string]any` 可随 capability spec 任意入（`modules/workbench/api/contract.go:66`、`generation/submission/internal/submission.go:172-208`），`ProtectJSON` 不脱敏 url/baseUrl/headers（`task/intake/internal/rules.go:125-150`）。
    旧：`workbench/catalog.go:9-27,88-126`、`workbench/tasks.go:380-436`（refKinds、image 仅 image、逐槽计数）、`:108-110`（kind 一致）、`:358-378`（敏感 URL 参数）、`:321-325`（拒 UserChannelID）。

### B. 后续分片/范围外（不列 PR14 阻断，但属旧仓差距）

- **渠道健康报表、调用日志维度、批量调价乐观锁（PR15+ 管理面）**：新 `channeladmin/module.go:10-13` 只有 channels/pricingtier/calllog；`surface/http/handler.go:49-120` 只有写路由，无 `/admin/channel-models/health`；`api_call_logs` DTO 仅 13 列缺 RequestKind/ProviderRequestID/usage（`channeladmin/api/contract.go:142-159`）。旧 `channeladmin/health/report.go:12-36,40-100`、`runtime_reprice.go:25-45,83-149`、`handler/finance_model_read_routes.go:45-57`、`provider/transport/call_log.go:24-91`。
- **旧 `/api/ai/models`、`/api/ai/custom`、`ModelProbe`、`relaySSE`**：W1 明确延后，**不报缺失**（文档 `02:80`）。
- **`ecommerce*`、`shortplay`、`creationplatform`、`Platform` 壳、`legacymigrate`、`Legacy` 无绑定领取、`CreationGeneration`、`provider/text/task.go` 回退链、`cloud_agent_holding`、`auth/{libtv,tapnow}`**：全部按排除清单退役，不报。

---

## 2. ⚠️ 语义 / 数值 / 边界偏差

### A. PR14 必须回补

1. **【PR14】幂等 KeyHash 不是八段复合哈希；输入回退优先级丢失；授权被移出落库事务，回放先重新授权。**
   新：`capability/task/intake/internal/rules.go:72-76` 仅 `sha256(userID+"\x00"+trim(key))`，`:36-42` 要求 `idempotency_key` 必填，`ClientID/OperationID/Metadata` 不参与；`intake/intake.go:73-99,132-135` 先 `Authorize`（铸新 grant）再 CheckIdempotency，之后另起事务落库。
   旧：`task/controlplane.go:463-473`（ownerKind/ownerID/consumer/targetKind/targetID/subject/clientID/operationID 八段拼接 sha256）；`task/idempotency.go:17-30`（explicit→clientOperationID→metadata）；`repository/repository_task_controlplane.go:74-113`（命中直接回放不重新授权，未命中才在同一事务 authorize）。

2. **【PR14 阻断】控制 grant 被换成固定 5 分钟未验签 worker grant：排队>5m 的任务永远领不到，执行>5m 的 fence 必败。**
   新：`capability/taskadapters/authorizer.go:72-83` 调 IssueTaskGrant；`capability/identity/module.go:121-127` 未传 TTL 落到 `workergrant/internal/grant.go:22` 的 5m；`capability/task/execution/execution.go:99-123` 只查 grant ID/Subject 非空与到期，不验签/不消费 nonce；`task/store/store.go:348-356` ClaimNext 跳过 `GrantExpiresAt<=now`。
   旧：域 TargetAuthorizer 24h（`taskadapters/canvas/authorizer.go:59-62,120-128`），worker 签名授权默认 10m（`repository/taskstore/runtime.go:74-81`）。

3. **【PR14】Worker 租约 45s/15s 续约改为固定 2h、无续约、无并发槽；Run 吞 error 会热循环。**
   新：`assembly/workbench.go:247-250` 默认 `lease=2h`；`cmd/server/main.go:111` 仅单 goroutine；`assembly/workbench_worker.go:51-72` 丢弃 RunOnce/ProcessRefunds 错误，且 Fence 失败返回 `(true,err)`（`:87-90`）会不休眠 continue；无 Renew、无 ConcurrencyLimit/分布式 `"workers"` 槽、无执行墙钟超时。
   旧：`task/application/worker.go:13-44`（本地信号量+分布式槽）、`:64-69`（45s）；`task/application/worker_execution.go:25-52`（每 15s 续 45s、leaseLost 优先）；`task/worker_policy.go:13-31`。新 `channeladmin` 的 ConcurrencyLimit 只存不用（`channels/internal/channels.go:45-47`）。

4. **【PR14】ApplyRetryCap 已 fail-closed，但 `max_charge_set` 被写成恒 true 且值取本次报价；无生产调用。**
   新：`task/store/store.go:223-231` 无论请求是否给 MaxChargeMicrocredits 都写 `max_charge_set=true`、值=本次报价；`task/retry/retry.go:66-87` 仅排 refunded，对 running/settled/uncertain 有预留就放行，只算数不回写授权。`task/module.go:76-80` 无 HTTP/worker 调用者。
   旧：`creationplatform/application/generation_runtime_rules.go:227-236`（只有显式授权才 true 并保存用户上限）；`task/runtime/billing.go:99-117` 拒 uncertain。

5. **【PR14】FenceClaimed 虽改 `(Lease,error)` 失败中止，但释放租约的错误被 `_ =` 吞掉。**
   新：`capability/task/execution/execution.go:80-95` 两次 `_ = ReleaseLease`；`store/store.go:489-515` 无匹配行静默 nil。旧缺陷位 `task/application/worker.go:91-100` 同样未检查；蒸馏 `02:75` 要求必须释放并中止。

6. **【PR14】轮询实际路径与状态机脱节：声明式标志=“是否视频”、2500ms 分支死代码、NotFound 永不触发、状态不持久化。**
   新：`assembly/workbench_worker.go:192` `StartPolling(cap, cap=="video", ...)`，而 `generation/polling/internal/polling.go:21-28` 仅在 `cap!="video" && declarative` 时选 2500ms/NotFound=1；`:215,238` 固定睡 `r.pollInterval` 不读 `state.NextPollAt`；`:220-224` 只传 Done/Status 不传 NotFound；`00009_task.sql:41` 的 `poll_state_json` 无生产读写，重启 attempt/窗口清零。
   旧：`generation/protocol_result.go:59-84`；`generation/polling/poll.go:105-199`。

7. **【PR14】计费取整由旧 ceil 改 floor；CombineMultiplier 由逐次 ceil+超限钳到 `1<<40` 改为 floor+超限报错。**
   新：`billing/pricing/internal/logic.go:203-222` 用 `Quo` 向下取整、以前后差补 multiplier 行；`:87-110` 只收两参数、0→10000、除法向下、`>1<<40` 报错、负值报错。
   旧：`credit/wallet.go:170-186` 的 `(base*mult+9999)/10000` 向上取整（`kernel/token_billing.go:19-38` Token 也 ceil）；`billing/pricing.go:34-53` 的逐次 ceil、超限返 `1<<40`。

8. **【PR14】文本估算只看 prompt（空串 0）；生产 preflight 从不传 MaxOutputTokens；超 131072 旧钳位新报错。**
   新：`billing/pricing/internal/logic.go:32-52` 只数 `req.Text` runes；`assembly/workbench_preflight.go:159-162` 只传 Text=Prompt，未读 options 的 max token。
   旧：`billing/order/estimates.go:130-184`（对整份 marshaled input 计、至少 1、读多字段 max token 并钳 131072）。

9. **【PR14/需拍板】Seedance 基础公式+10% 通过，但“未知时长 15000ms/未知分辨率 1024×1024”与旧源码相反。**
   新：`billing/pricing/internal/logic.go:60-84` 把 `VideoMillis==0` 当整段生成 15000，`VideoPixels==0` 当 1024×1024；`assembly/workbench_preflight.go:163-169` 无宽高时落此回退。
   旧：`billing/video/tokens.go:47-57` 生成时长缺失直接报错，15000 仅用于参考视频（`billing/video/reference.go:13-17,71`）；`:129-203` 空/auto 默认 720p 或按官方 dims、无 1024×1024。**蒸馏口径与旧代码冲突，请主控裁定以谁为准**；新按蒸馏实现。

10. **【PR14】自动退款状态条件/退避/开关/游标/超时均偏离旧仓。**
    新：`billing/refund/internal/logic.go:15-18` 把 reserved/running/uncertain 统一走 `refund/refund.go:133-138` 的 40m cutoff；旧 `repository/finance_billing_queries.go:70-77` 仅 running 要 40m，reserved/uncertain 可直接退。新 `refund/internal/logic.go:28-31,85-97` 首次 30s 上限 30m，旧 `order/refund.go:16-24`+`application_auto_refund.go:95` 是 2m..1h；且新 `assembly/slice1.go:421-433` 的 KV Load 对过期项返 `found=false`，`Backoff` 永远重回落 30s、无法翻倍。旧有默认关闭的管理员开关（`order/refund.go:39-55`、`application_auto_refund.go:115-123`），新 `refund/refund.go:110-161` 无开关恒扫；旧 30s/单笔 5s 超时（`application_auto_refund.go:108-140`），新 `workbench_worker.go:394-410` 无超时且首个错误即 return。旧按 `(created_at,id)` 游标 100 条翻页，新 `refund/refund.go:110-115` 一次取 `MaxScan=500`（`order/internal/logic.go:40-41`）且 `store/store.go:366-375` 按 updated_at DESC 无游标 → 老卡单可能永久饿死。旧 AutoRefundBatch=100（未找到蒸馏所称 500/1000）。

11. **【PR14】计费跨表原子性被拆多步；部分退款第二笔静默 no-op；settled→refunded 被允许；settle 差额/ChargeLimit 退化。**
    新：`billing/store/store.go:118-194` 的 Apply 本身单事务，但调用方拆开：`billing/order/order.go:187-205`（先 Insert 后 Apply，余额在事务外 `:162-169` 读）、`:285-314`（先改订单后记账）、`:332-355`（先记账后退款状态）；`payment/payment.go:253-264`、`wallet/wallet.go:142-161`（先 ClaimCode 后记账）、`referral/referral.go:115-138` 同跨步。Insert 成功 Apply 余额不足后重放同键走 `!created` 返回“成功”却无冻结；refund 流水成功订单更新失败后 `order:<id>:refund` 引用已存在永久无法重放。
    新：`billing/order/internal/logic.go:48-63` 新增 `settled→refunded`、`refunded→refunded`；固定引用键 `order:<id>:refund`（`:161-173`）+ `order.go:338-345` duplicate 即返回旧订单 → 第二次部分退款 `RefundedMicrocredits` 不长；`CheckSettle`（`internal/logic.go:108-124`）对 `actual>reserved`/`>chargeLimit` 一律 `ErrInsufficientCredits`，不截断不补扣；`actual<reserved` 不退（`order.go:282-314`）。
    旧：`repository/finance_billing.go:20-71,156-243,554-562,615-659`（账户+订单+流水同事务；整笔且仅未结算可退）；`billing/order/lifecycle.go:18-38` 禁 `settled→refunded`。

12. **【PR14】支付状态词表/幂等冲突/同日对账/CSV 边界退化。**
    新：`payment/internal/logic.go:15-21` 仅 pending/paid/closed/failed（旧 `model/models_payment.go:27-33` 六态含 created/closing/credited/create_failed）；`payment/payment.go:153-163` Open 失败直接返错、保持 pending、无 create_failed；`:146-152` 同幂等 key 换商品直接回旧订单（旧 `payment/service.go:48-59` 检查 product/provider/method 不一致返 409）；`:196-235` 单向 settlement→local 对账，无本地 credited 渠道缺单/金额/币种/tradeNo 核对；每次 newID 写 `payment_reconciliation_runs(day)`，但 `00005_billing.sql:171-172` 对 day 唯一 → 同日第二次 Reconcile/Export 必唯一键失败（旧 `payment/reconciliation.go:67-220`、`app_reconciliation.go:72-78`）。`billing/module.go:319-330` 的 CSV 防公式注入只看原始首字节（空格/BOM/字段内换行可绕），`payment/payment.go:205-207` 超 10000 行静默截断（旧 `payment/export.go:84-88,150-177` 拒绝并先剥 BOM/空白）。`payment/payment.go:132-145` 直接用 product.PriceCents/Currency，无 `RateScale`（旧 `payment/money.go:15-26`）。

13. **【PR14】出站超时/大小在生产被压到 15s/8MiB；HTTP 渠道保存成功但执行必被拒；自定义头/密钥/代理/鉴权方式没接入。**
    新：`cmd/server/main.go:75` `outbound.New(outbound.Deps{})` → `foundation/outbound/outbound.go:59,64-72,89,137-143` 默认 15s + 8MiB `http.Client.Timeout`/`LimitReader` 先截断；`provider/transport/internal/transport.go:17-20,96-104` 写 5m/64MiB 到不了（旧 `provider/transport/client.go:19-20,91` 5m/64MiB）。`assembly/workbench.go:111-114` 允许 `AllowInsecureChannelBaseURL=true` 保存 http 渠道（`channeladmin/channels/internal/channels.go:63-68`），但同 outbound 默认 `AllowInsecure=false`（`outbound.go:159-166`）执行统一失败。`workbench_worker.go:103-110` 只取 BaseURL/APIKey 并写死 `Authorization: Bearer`，HeadersJSON/SecretKey/ProxyURL/APIFormat 均不用；`channeladmin/store/store.go:101-113,122-156,287-303` 明文写读 api_key/secret_key/headers_json（旧 `channeladmin/channels.go:107-109,249-268,331-365` 加密；旧 `generation/protocol_auth.go:130-169,150-251` 按协议选鉴权）。旧 `NormalizeOutboundHeaders`（32 头/16KiB、禁 authorization/cookie/x-goog-api-key/x-canvas-*/x-forwarded-*，旧 `outbound/outbound.go:186-226`）无等价实现。

14. **【PR14】Assets 数值/边界退化（TTL、配额边界、只读保护、分片长度、转码判定、offload/熔断、三级查找、引用仲裁）。**
    - TTL：新 `assets/facade.go:87-90` `SignedURLTTL=1h`、`access/access.go:69-72` 同；旧 `storage/settings.go:15` 4h。
    - 配额边界：新 `quota/internal/logic.go:49-56` 日额 `>`、总容 `<=granted` 放行；旧 `storage/application_upload.go:155-156`、`repository/upload_reservations.go:64` 是 `>=` 拒。新 `quota/internal/logic.go:80-82` 把 reserved 算进 OverLimit 且 `overSince` 粘住（旧 `storage/quota.go:64-82` 只看 used、可回落）。
    - 只读清单：新 `surface/http/guard.go:57-92` 只放 GET/HEAD/OPTIONS，DELETE 与 `/assets/batch-delete` 等腾空间请求也 507；旧 `handler/storage_guard.go:12-68` 恒放 DELETE 及 `/auth/ /payments/ /wallet/ /admin/ /settings/ ...`、`/assets/batch-delete`、`/resources/access`、`/tasks/:id/cancel` 等。
    - 分片：新 `ingest/internal/geometry.go:26-52` 允许 `8MB±64KB`、末片随意；`ingest/ingest.go:189-207` 只查 MissingParts，不核 `ReceivedBytes==TotalSize` 仍记满额；旧 `handler/resource_upload_session.go:231-256,312-315` 每片精确长度并核总字节。
    - 转码：新 `probe/internal/mp4.go:127-130` 把 AV1/VP9/未知 fourcc/非 AAC/仅非 faststart 都判 NeedsTranscode；旧 `transcode/transcode.go:61-74` 仅 hvc1/hev1/mp4v。
    - offload：新 `facade.go:73-82`+`offload.go:224-257` 是 batch 32/lease 2m/统一 `2^n*15s`；旧 `offload_worker.go:20-54` 10 条/15m/固定 `[1m,5m,15m,30m,1h]` 后 2h、30s ticker。新 `offload/internal/breaker.go:17-20,51-63` 全局一把 key、Canceled 也计数、仅成功加预算（`offload.go:160-196`）；旧 `generated_fallback.go:56-57,79-118` 按 provider/endpoint/bucket 分 key、排除 Canceled、按 pending/processing/failed 求和。
    - 存储查找：新 `access/access.go:169` 固定 `storageSetting(ctx,"")`，而 `assembly/slice1.go:730-737` 对空 id 返 false、`slice1.go:767-774` UserHistory 恒空 → 永远只走 system；旧 `assets/resource/oss.go:42-98` 三级回退且与资源位置精确匹配才保留 CDN（新 `access/internal/descriptor.go:181-193` 改成三层互不一致就清）。
    - 引用仲裁：新 `deletion/deletion.go:196-222` 任一 `Referenced=true` 整批 ErrReferenced；旧 `assets/lifecycle.go:76-87,130-188` 只剔共享资源继续。且 `assembly/slice1.go:716-721` 注入的 `noReferences{}` 恒 false，运行期引用仲裁等于永不拦截。

15. **【PR14】Identity 数值/边界退化（Cookie 名/TTL/Secure、显示名、白名单、验证码窗口、头像、防枚举、会话快照）。**
    新：`identity/session/session.go:42-45,87-100` 名改 `bashart_session`、默认落 `internal/logic.go:18-23` 的 24h、无条件 Secure（旧 `auth/auth.go:22-24` `open_ai_canvas_session`/30d，`handler/auth.go:479-489` 按 TLS 或 X-Forwarded-Proto 置 Secure）；`identity/module.go:666-672` 无 40 runes 显示名截断（旧 `auth/auth.go:530-539`）；`assembly/slice1.go:584-615` EmailAllowed 缺 key/空数组全放行、接受 `sub.allowed`（旧 `auth/email.go:31-41` 默认九域、`:379-405` 最多 100 并校验、`:416-430` 精确匹配）；`verification/internal/logic.go:28-35,190-224` 滚动 TTL、cooldown key 含 channel（旧 `auth/verification.go:169-175` UTC 日/小时 key）；`avatar/internal/image.go:44-103` 收 GIF、按比例 fit（旧 `auth/avatar.go:146-191` 仅 PNG/JPEG、居中裁方）；`identity/module.go:369-396` 不存在账号先返 ErrUnauthenticated、错码不统一（旧 `auth/password_reset.go:43-59,108-158` 静默成功记 skipped）；`verification/verification.go:97-153` 对一切合法目标发真码（旧 `auth/verification.go:116-135,183-185` 未知账号发假 ticket、只对已验证联系人发真）；`identity/store/store.go:176-211,217-234` Update/Issue 不比较 Status/PasswordHash/Email 快照（旧 `repository/account.go:30-87` 事务锁行比对）。
    ❓ `bind`/重认证：旧 `auth/account.go:70-82` 无密码用户要求 5m reauth（`repository/account.go:16,83,138-150`、`auth/linuxdo.go:162-180`），`auth/verification.go:107-114` 的 bind 只认密码；新 `identity/module.go:314-335` ChangePassword 无条件 Verify 当前密码、`340-364` ChangeEmail 只兑码不验 session/credential_hash，无 LinuxDo reauth 分支、无 bind purpose（`verification/purposes.go:10-17`）→ 旧行为两套都缺。

16. **【PR14】审计脱敏/事务性、Policy Settings CAS/类型校验退化。**
    新：`audit/journal/internal/logic.go:13-47` Summary 只 trim+长度校验不脱敏；metadata 走 `redact.Scrub` 仅按 key（`foundation/redact/redact.go:97-107`），值内 token 保留；`audit/api/contract.go:20-29` 无 Reason/RequestID/TraceID；`audit/journal/journal.go:49-62` 固定独立 `store.Insert` 无事务上下文（旧 `audit/audit.go:128-147,164-198` 全量脱敏、事务内 Writer）。`policysettings/module.go:79-110` 直接 `Values.Set`，无 revision/CompareAndSwap/Delete tombstone；`api/deps.go:29-42` 的 Validate 在 `assembly/slice1.go:243-247` 从未注入；`policysettings/store/store.go:102-113,150-155` ON CONFLICT 无条件覆盖（旧 `policysettings/load.go:23-60`、`definition.go:41-53`）。

17. **【PR14】`RouteAttempt.Advance` 同态早退 nil 绕 CAS，把“别人已抢占”当成功。**
    新：`logicalmodel/attempts/internal/attempts.go:68-76` 在 `state==attempt.DispatchState` 直接 `return attempt,nil`，随后才状态转换/Update；`:74-79` 的 accepted 需 ProviderRequestID 校验也被绕过。旧 `logicalmodel/runtime_attempts.go:89-98` 只有 CAS 成功者继续，失败者 RouteDispatchUncertain。（该模块仍整体未接线，见 🟡。）

18. **【PR14】logicalmodel Revision 非原子递增、归档不查在途、用户组渠道不校验存在性、provider 细节不兼容。**
    新：`logicalmodel/store/store.go:298-325` 先 SELECT revision_sequence 再应用算 +1 后 INSERT（旧 `repository/logical_models.go:435-452` 原子 `revision_sequence+1`）；`:259-269` ArchiveModel 无条件 UPDATE（旧 `:471-499` 拒在途）；`logicalmodel/module.go:535-549`、`store/store.go:657-679` 接受任意不存在的渠道 ID（旧 `access/modelaccess/groups_validation.go:46-57` 校验）；`protocol/manifest/internal/manifest.go:81-112,154-159` 缺 apiVersion/scopes 校验并静默补 `"canvas"`；`provider/video/internal/video.go:121-142,405-425` 的 MiniMax `/v1` 与 Veo `operations%2F` 和旧 `protocol/builtin.go:357-426` 不一致。

19. **【PR14】Workbench 语义退化：tool.Kind 可错配、PUT 未知 ID 会 upsert、更新不可变/字段长度丢失、公共读取未鉴权且 feature 开关只挡管理员。**
    新：`modules/workbench/catalog/catalog.go:182-204,233-255`（不存在 ID 当新建、不校验 Kind/ToolID 不可变）、`:166,220`（只判 name 非空；旧 `workbench/service.go:497,545` 有 name≤120/description≤12000，`:235-237,316-318` 禁改 kind/ToolID）；`modules/workbench/module.go:129-135`（仅 tool 存在时验 options 名、无 tool 全跳过）；`surface/http/handler.go:55-56,99-106` ListTools 未鉴权、忽略 kind、永远 includeDisabled=false（旧 `handler/workbench.go:47-53`、`repository/workbench.go:19`）；`governance/governance.go:56-70` 的 feature 只在 RequireAdmin 内（旧 `workbench/features.go:13-18`、`service.go:145-151`）；`module.go:297-299` 无条件要求 prompt（旧 `workbench/tasks.go:112-114,439-444`）；`assembly/workbench_adapters.go:295-315` 引用门只查归属+kind、不查 ready（旧 `workbench/tasks.go:159-161`）；`/api/models` 连 disabled 逻辑模型也返回（`logicalmodel/surface/http/handler.go:46-48`、`store/store.go:188-195`；旧 `handler/logical_models.go:14-25` 按用户组过滤并重算分组价）。

20. **【PR14/需拍板】任务取消拼写由 `cancelled` 改为 `canceled`，旧客户端契约不一致。**
    新：`capability/task/store/store.go:449-453,471-472`、`api/contract.go:250-256`；旧 `model/models.go:46` 枚举 `cancelled`；`view/view.go:82` 同时兼容两种拼写掩盖了偏差。

### B. 后续/需主控拍板

- **生产时区配置化是“死配置”**：`cmd/server/infra/config.go:47-49,65,115-126` 读 `BASHART_TIMEZONE` 默认 Asia/Shanghai，但唯一使用是 `main.go:123` 启动日志；`foundation/clock/clock.go:59-77` 的 LoadLocation/Zone 无生产调用。旧 `billing/application_consumption.go:18`、`payment/reconciliation.go:13-16` 硬编码 Asia/Shanghai；新无消费日报（后续分片），时区/是否允许环境切换需拍板。
- **`/api/models` 免登录与返回内部 RouteID/ChannelModelID** 属绿地新注释/规范主动选择（`logicalmodel/surface/http/handler.go:46-72`），但旧 `handler/logical_models.go:14-25` 是按认证用户组过滤并折算价；至少 disabled 行与内部 ID 是否允许暴露需确认。
- **旧仓有但蒸馏台账未逐条列**（渠道健康报表、批量调价乐观版本、admin 读路由）见 ❌B，归后续分片。

---

## 3. 🟡 已实现但未接入运行时/路由（含已知暂缓）

`cmd/server/main.go:111` 只有唯一后台 goroutine `go graph.Worker.Run(ctx, time.Second)`；`assembly/workbench_worker.go:50-72` 的 Run 只 `RunOnce`+`ProcessRefunds`。

| 能力（已实现，新仓证据） | 旧仓要求 / 未接线事实 |
|---|---|
| `RouteAttempt` Start/Advance/Recover（`logicalmodel/module.go:553-565`、`attempts/internal/attempts.go:43-142`、`store/store.go:700-786`） | 旧 `logicalmodel/runtime_attempts.go:19-99`；仅 contracttest/wiring 调，`WorkerRuntime`（`assembly/workbench_worker.go:33-48`）无 logicalmodel 依赖，create（`:115-147`）从不 Start/Recover，`route_run` 插入后从不递增 |
| `QuoteTask`（`task/module.go:63-66`、`intake/intake.go:148-187`） | 旧 `handler/logical_models.go:45-60`；无 HTTP 路由，仅 contracttest 调 |
| `ApplyRetryCap`（`task/module.go:76-80`、`retry/retry.go:43-73`） | 无 HTTP/worker 调用；仅 e2e 负例调 |
| `ResultSink`/`SinkRouter`（`taskadapters/sink.go:14-16,30-54`） | 旧 `task/worker_delivery.go:100-189`；仅测试构造，worker 不调 |
| 删除 outbox `RetryDeletions`（`assets/module.go:244-247`、`deletion/deletion.go:150-191`、`facade.go:61-68` 数值对） | 旧 `assets/resource/deletion_worker.go:19-42`（15s/32/2m/`2^(min(attempts-1,8))*15s`）；无 ticker/生产 caller，常量和退避公式正确只体现在测试 |
| offload `DrainOffloads`/`OffloadLocal`/breaker（`assets/module.go:249-257`、`offload/offload.go:148-269`、`breaker.go:23-68`） | 旧 `offload_worker.go:20-54`、`generated_fallback.go:44-57`；无循环、无调用，且 worker 写失败不调 Fallback（❌20） |
| `BackfillProbe`（`assets/module.go:259-263`、`probe/probe.go:83-95`） | 无启动调用；且拿租约后为空壳（❌19） |
| identity 邮箱日志 90d Sweep（`identity/module.go:202-209`、`retention/retention.go:60-77`、`window.go:6-13`） | 旧 `auth/email_admin.go:14-15,102-104`、`billing/application_consumption.go:95`；全库无调用 |
| billing `Patrol` 15m 巡检（`billing/module.go:342-346`、`order/order.go:138-154`） | 旧 `billing/application_review.go:32-54`；全库无 `.Patrol(` 调用，15m 告警只在测试 |
| 支付 `Reconcile`/`CreateOrder`/返佣 Bind/Commission（`billing/module.go:270-290,332-340`、`payment/payment.go:196-235`、`referral/referral.go:78-139`） | 仅测试；HTTP 无 checkout/create-order/referral 路由；`ExportCSV` 间接 Reconcile 还会踩同日唯一索引（⚠12）；`payment.credit` 不调返佣 |
| 渠道 api_call_logs 写入 `Log`（`channeladmin/module.go:448-463`、`calllog/calllog.go:26-50`） | 旧 `provider/transport/call_log.go:24-49`；worker `workbench_worker.go:123-129,204-208` 从不调 `channels.Log`，无生产行；新 DTO 缺 RequestKind/ProviderRequestID/usage（`channeladmin/api/contract.go:142-159`） |
| 用户组/分组价、渠道价档进实际报价（`assembly/workbench_preflight.go:82,155` 硬编码 `"default"`；`:146-171` 只查 logical PriceSKUs；`channeladmin/module.go:433-440` MatchPriceTier 仅测试） | 旧 `logicalmodel/runtime_attempts.go:287-300,440-445` 按真实 UserID 取组；旧 `logicalmodel/quote.go:321-346` 按 ChannelModel PriceTiers/PricePolicy 选档；`task/api/contract.go:99-112` 的 `PrepareRequest.UserID` 从不被 taskPreparer.Prepare 读；`workbench_preflight.go:293-330` 的 unitPrice 压平输入/输出/缓存价，丢 BillingMode/PricePolicy/PriceConfigured |
| generation `ProfileCache` 与 GEN-01 导出辅助（`generation/module.go:88-114` 但 `assembly/workbench.go:144` `Deps{}` Cache nil；`assembly/workbench_preflight.go:108-121` 只调 NormalizeReferenceRole+Freeze，不调 ParseReferences/ReferenceGroupKey/DeriveVideoOperation `generation/module.go:49-66`） | `submission/internal/submission.go:88-128` 另有一套 deriveOperation；Cache 三方法在运行时报 ErrCapabilityUnavailable；GEN-01 导出规则不是实际入口 |
| `protocol/manifest` 声明式装载（`protocol/module.go:16-33` 支持 Deps.Manifests；`assembly/workbench.go:139-142` 只传 Adapters） | 旧 `protocol/manifest.go:94-149`；生产永远只装内置表，manifest 仅 contracttest 用 |
| `taskWake`（`assembly/workbench_adapters.go:205-210` 只 Publish `bashart:task:wake`） | `worker.Run`（`workbench_worker.go:51-72`）从不订阅，固定 idle 睡眠轮询；旧 `task/application/worker.go:15-20` 2s ticker+WakeChannel |
| 旧 admin/产品/支付读面（`billing/surface/http/handler.go:53-75` 只 8 case；channeladmin/logicalmodel HTTP 无 admin GET） | 旧 `handler/payment.go:299-453`、`handler/workbench.go:79-95`、`handler/finance_*`；新管理读面不可闭环；`ListTools(includeDisabled=true)`/UpdateChannelEnabled 有服务无 HTTP |
| 内置工具/预设 seed（`00010_workbench.sql` 只有 DDL；assembly/cmd 无 EnsureBuiltinCatalog） | 旧 `workbench/seed.go:32-51`、`cmd/server/bootstrap/prepare.go:33`；新库 `GET /api/workbench/tools` 初始为空 |

**🟡 [已知暂缓]（Slice1 暂缓壳 / W1 延后，不计 PR14 缺失）**
- **`yingce.payment/v1` 进程 RPC + `15s×20` 通知/关单轮询**：`assembly/slice1.go:400,448-462` 仍是 `noGateway{}`；旧 `payment/rpc.go`、`payment/app_worker.go:10-56`；文档 `01:78`。
- **`/api/ai/custom` 中转与 `ModelProbe` 在线测模**：文档 `02:80`；旧 `/api/ai/models` 是自定义渠道探测，属此延后，不报 `/api/models` 缺失。
- **assets/probe 远程 8MB head 拉取（60s read timeout）+ 真实 ffmpeg 驱动**：新 `assets/facade.go:92-98` 仅纯 Go 三常量，`probe.go` 只收 []byte；旧 `transcode/types.go:10-16`、`transcode/transcode.go:156-187`。
- **`localfs.FreeBytes` 宿主机 statfs**：新 `cmd/server/infra/localfs.go:155-167` 返注入常量；`main.go:70,237-248` 需手工 env `BASHART_STORAGE_FREE_BUDGET_BYTES`，否则 `offload.Fallback` 的 FreeBytes 永远失败；旧 `generated_fallback.go:147-149`。
- **ffmpeg/上传预算 ❓**：旧 ffmpeg 自身无固定超时，只有 `ProbeTimeout=20s`；真正存在的是生成直传 OSS 的 `generatedUploadBudget(size)=min(1m+floor(size/MB)*1s,10m)`（`assets/resource/generated_fallback.go:62-67`）与 `resourceOffloadUploadTimeout=10m`（`offload_worker.go:24`）；新两个预算都无定义、无对应超时。
- **旧仓有但蒸馏台账未逐条列的渠道健康报表、批量调价、admin 读路由**：见 ❌B，建议排后续分片，不算 PR14 阻断。

---

## 4. ✅ 已完整复现汇总表（局部通过，不代表整包等价）

| 包 / 域 | 已核实复现（旧→新） |
|---|---|
| `foundation/outbound` 核心 SSRF | http(s)/userinfo、私网/loopback/link-local/组播/CGNAT/保留/NAT64 拒绝、Dial 时逐地址 DNS 校验、默认禁重定向：旧 `outbound/outbound.go:405-511` → 新 `foundation/outbound/outbound.go:147-287`（生产默认 15s/8MiB 偏差 ⚠13） |
| `foundation/{redact,id,clock,errclass}` | 脱敏 URL/Secret/Scrub、UUIDv7/v4、错误分类 HTTP/Retryable：新 `foundation/redact/redact.go:28-107`、`id/id.go:41-163`、`errclass/errclass.go:50-137`；`sseframe`/`toolapi` 编解码/限长有（旧 `eventbus/frame/sse.go:17-165`→新 `sseframe.go:65-139`）但未接线 |
| `identity/credentials` | 用户名 `^[a-zA-Z0-9_-]{3,32}$`、密码 ≥8 runes 且 ≤72 UTF-8 字节：旧 `auth/auth.go:26,574-579`、`auth/account.go:122-128` → 新 `identity/credentials/internal/rules.go:6,39-46`、`credentials.go:38-75` |
| `identity/avatar` 与 `verification` 常量 | 头像 5MiB/16,000,000 像素/512 PNG：旧 `auth/avatar.go:24-26,146-191` → 新 `identity/avatar/internal/image.go:18-57,60-82`；验证码 10m/5 次/60s/5 时/20 日：旧 `auth/verification.go:142,169-175` → 新 `verification/internal/logic.go:22-35`；retention 90d/lease5m：旧 `auth/email_admin.go:14-15` → 新 `retention/internal/window.go:6-13` |
| `identity` fail-closed 与 PublicAuthUser | scope 拒未知 kind/跨 owner/超 100/未知能力/过期：旧 `authz/registry.go:57-103`、`scope_registry.go:63-151` → 新 `identity/scopeauthz/internal/policy.go:25-146`、`scopeauthz.go:77-94`；`PublicAuthUser` 无绑定返空、有绑定返真实 provider/subject：新 `identity/module.go:501-518`（修掉旧硬编码缺陷） |
| `billing/pricing` 基础 | `CreditScale=1_000_000`、`DefaultMultiplierBPS=10_000`、`MaxMultiplierBPS=1<<40`：旧 `billing/facade.go:78`、`credit/policy.go:39` → 新 `billing/pricing/pricing.go:22-39`；`TextTokens=(runes+3)/4`：旧 `billing/order/estimates.go:130-158` → 新 `pricing/internal/logic.go:32-38`；Seedance 基础 `ceil(millis*pixels*24/1_024_000)`+10% ceil：旧 `billing/video/tokens.go:74-86` → 新 `pricing/internal/logic.go:60-84`（仅基础式子通过） |
| `billing/wallet` | `"income"` 七类齐全（旧缺陷五类见 `repository/finance.go:92-114`）：新 `billing/wallet/internal/logic.go:50-59`；兑换码 32 位 hex、批量 1..5000、金额>0：旧 `credit/wallet.go:189-219` → 新 `wallet/internal/logic.go:41-42,173-219`；`Ledger.Apply` 账户行锁+查重+条件余额+version+1+同事务流水：旧 `repository/finance_billing.go:20-71` → 新 `billing/store/store.go:118-194`；分页上限 100：新 `wallet/internal/logic.go:149-163` |
| `billing/order` 五态与阈值 | 五态 `reserved/running/settled/refunded/uncertain`：旧 `model/models.go:105-109` → 新 `billing/order/internal/logic.go:15-22`；15m/40m 默认与按 capability 注入：旧 `billing/order/refund.go:23-24`+`repository/finance_billing_queries.go:74` → 新 `billing/api/contract.go:33-40,276-294`；reserve/settle/refund 账本正负号：新 `internal/logic.go:138-173`；唯一 `(user_id,idempotency_key)`：`00005_billing.sql:64-66`、`store/store.go:834-838` |
| `billing/payment`/refund 安全底座 | `MaxActiveOrdersPerUser=5`：旧 `payment/service.go:15-16` → 新 `payment/payment.go:16-23,120-127`；回调 1MB 双层：旧 `handler/payment.go:18,177-178` → 新 `billing/surface/http/handler.go:19-21,274-287`；库存扣减/订单同事务+行锁回退 stock+1：新 `billing/store/store.go:501-606`；五态退款仅失败/取消且无恢复、`!MediaRestored`：旧 `repository/finance_billing_queries.go:70-77` → 新 `refund/internal/logic.go:15-18,33-41`；退避已落注入 KV 且成功清：新 `refund/refund.go:146-153,183-186`、`assembly/slice1.go:421-446`；退款、账户、流水正负号与剩余额度：新 `refund/internal/logic.go:44-60`；**自动退款 `ScanRefunds→ApplyRefund` 确实由 worker 循环真调**：旧 `billing/application_auto_refund.go:49-66` → 新 `workbench_worker.go:50-71,394-410` |
| `billing/referral` | 佣金向下取整数值正确（旧 `referral/service.go:399-405` → 新 `referral/internal/logic.go:30-41`）；自返佣在直接入参被拒（`internal/logic.go:55-71`）；订单级 reference 唯一（`:23-25`）；但未与支付联动、不同事务（⚠/🟡） |
| `task/store` 提交原子与幂等 | Reserve（billing order）+tasks+binding+idempotency 同 `*sql.Tx`，冲突回滚后重读赢家：旧 `repository/repository_task_controlplane.go:74-113` → 新 `task/store/store.go:128-239`、`assembly/workbench_adapters.go:109-144`；同键同指纹回放/异指纹拒收：新 `store.go:105-125,140-155` |
| `task/execution` Fence 与 epoch | FenceClaimed 返回 `(Lease,error)` 且失败中止（不再有 fenced=false 继续）：旧 `task/worker_delivery.go:34-68,86-98` → 新 `execution/execution.go:77-125`；ClaimNext JOIN binding 无 Legacy 无绑定路径：新 `store.go:320-335`；MarkAccepted/FinishTask WHERE lease_owner=+control_epoch=+status='running'：`store.go:431-487`；每次写前重新 Fence：`execution.go:140-189` |
| `generation/submission` | 未知 profile/未知 option/非法 operation 均拒，无 fail-open：新 `generation/submission/internal/submission.go:23-85`；宽高面积最大相对漂移≤2.5%：`:211-258`，`api/contract.go:19`；冻结深拷贝+capability version+SHA-256 fingerprint：`:65-85,337-356` |
| `generation/polling` 纯状态机 | 默认 30s/1h、NotFound 3、Malformed 3、DownloadTries 3；非视频声明式 2500ms/NotFound 1；连续正常重置计数；ProviderRequestID 非空 `ShouldCreate=false`：旧 `generation/polling/poll.go:55-75`、`protocol_result.go:59-83` → 新 `generation/polling/internal/polling.go:20-107`（仅纯函数通过；运行时偏差 ⚠6、状态未持久化） |
| `logicalmodel` 组/路由/revision | 分组倍率 `(0,1_000_000]`、override`[0,...]`、合并 clamp `[1,1<<40]`：旧 `access/modelaccess/groups_validation.go:32-35,88-97` → 新 `logicalmodel/group/internal/group.go:27-61,79-113`；`"default"` 不可删不可改 code：旧 `groups_admin.go:112-125` → 新 `logicalmodel/module.go:424-472`；路由按组允许渠道/enabled/weight、priority 降序选：旧 `runtime_attempts.go:287-300` → 新 `routing/internal/routing.go:37-109`；Revision 追加切换 active 不原地改：新 `store/store.go:296-330`（并发/归档偏差 ⚠18） |
| `channeladmin` 展示安全 | `ChannelSnapshot=Channel` 白名单不含 APIKey/SecretKey/HeadersJSON：新 `channeladmin/api/contract.go:15-37`；`channelSelect` 永不选密文列：新 `store/store.go:222-224,286-303`；BaseURL 拒 userinfo/query/fragment/非 http(s)、ProxyURL 语法+可选白名单：旧 `channeladmin/channels.go` → 新 `channels/internal/channels.go:54-98`；calllog DTO 无 headers/raw URL、错误摘要做 URL/secret 字段剥离：`calllog/internal/calllog.go:21-50`（明文落库/头清洗缺失另列 ⚠13） |
| `protocol`/`provider` 注册表 | 显式内置枚举、无 `provider/text/task.go` 回退链：旧 `provider/text/task.go` → 新 `provider/module.go:23-57`、`text/internal/text.go:22-30`、`workbench_worker.go:99-101`；Registry New 后不可变、重复 ID/alias 冲突拒、List 尊 enabled/Unavailable/category/surface：新 `protocol/registry/internal/registry.go:23-108`；worker 真实用 protocol.Resolve 并 ExecuteProtocol（`workbench_worker.go:99-157,198-208`） |
| `modules/workbench` 批次与治理端口 | batch 8..64 `[A-Za-z0-9_-]`、count1..20、0≤index<count：旧 `workbench/tasks.go:40-54` → 新 `modules/workbench/batch/batch.go:22-44`；`(user_id,batch_id,batch_index)` 部分唯一索引：新 `00010_workbench.sql:59-64`；同 hash replay / 异 hash ErrBatchConflict + 并发回读赢家：新 `batch/batch.go:46-55`、`module.go:81-93,175-177,194-215`；`governance/` 只持 Access/Resources/Features/Audit 四窄接口，无本地实现：`governance/governance.go:14-52`；注入真实 identity.Authorize（live status/admin）、assets.Resource、policysettings.Get、auditSink，非 allow-all：`assembly/workbench_adapters.go:270-340,39-51` |
| `migrations` | `main.go:52-54` → `assembly/workbench.go:69-71` → `migrations.Apply` 嵌入 00001..00010 全部 SQL，`schema_migrations` 幂等，ownership 全登记：`migrations/migrations.go:21-63,85-157`；SQLite/PG 占位符重绑定：`billing/store/internal/query/query.go:26-57` 等 |

---

**建议 PR14 最小回补顺序**：① `Billing.Provider` 注入使进程可启动 + `/billing`、`/admin/audit`、`/admin/settings` 鉴权；② 计费终态矩阵、Token 实际用量结算、自动退款过滤/退避/开关/游标；③ `RouteAttempt` 接入 + 修同态 CAS、控制 grant TTL、worker 续约/并发；④ 任务/资产 HTTP 面与配额、资产容量记账、删除/offload/identity sweep/billing Patrol 调度；⑤ 身份验证/注册策略/OIDC 校验/自定义 Header 与出站上限。其余见上“后续分片”。

---

以下仅补完 ✅ 已复现汇总表剩余内容（不新增调查）：

| 包 / 域 | 已核实复现（旧 → 新） |
|---|---|
| `billing/pricing` 基础 | `CreditScale=1_000_000`、`DefaultMultiplierBPS=10_000`、`MaxMultiplierBPS=1<<40`：旧 `billing/facade.go:78`、`credit/policy.go:39` → 新 `billing/pricing/pricing.go:22-39`；`TextTokens=(runes+3)/4`：旧 `billing/order/estimates.go:130-158` → 新 `pricing/internal/logic.go:32-38`；Seedance 基础公式 +10%：旧 `billing/video/tokens.go:74-86` → 新 `pricing/internal/logic.go:60-84`（仅基础式子通过，边界偏差见 ⚠9） |
| `billing/wallet` | `"income"` 七类齐全：新 `billing/wallet/internal/logic.go:50-59`（旧缺陷五类 `repository/finance.go:92-114`）；兑换码 32 位 hex、批量 1..5000：旧 `credit/wallet.go:189-219` → 新 `wallet/internal/logic.go:41-42,173-219`；`Ledger.Apply` 行锁+查重+条件余额+version+1+流水同事务：旧 `repository/finance_billing.go:20-71` → 新 `billing/store/store.go:118-194` |
| `billing/order` | 五态 `reserved/running/settled/refunded/uncertain`：旧 `model/models.go:105-109` → 新 `billing/order/internal/logic.go:15-22`；15m/40m 默认与按 capability 注入：旧 `billing/order/refund.go:23-24`、`repository/finance_billing_queries.go:74` → 新 `billing/api/contract.go:33-40,276-294`；账本正负号：`internal/logic.go:138-173` |
| `billing/payment`/refund | `MaxActiveOrdersPerUser=5`：旧 `payment/service.go:15-16` → 新 `payment/payment.go:16-23,120-127`；回调 1MB：旧 `handler/payment.go:18,177-178` → 新 `billing/surface/http/handler.go:19-21,274-287`；库存回退 stock+1：新 `billing/store/store.go:501-606`；退款只挑 failed/cancelled 且无媒体恢复：旧 `repository/finance_billing_queries.go:70-77` → 新 `refund/internal/logic.go:15-18,33-41`；退避落注入 KV 且成功清：新 `refund/refund.go:146-153,183-186`、`assembly/slice1.go:421-446`；`ScanRefunds→ApplyRefund` 确由 worker 循环真调：旧 `billing/application_auto_refund.go:49-66` → 新 `workbench_worker.go:50-71,394-410` |
| `billing/referral` | 佣金向下取整正确：旧 `referral/service.go:399-405` → 新 `referral/internal/logic.go:30-41`；自返佣在直接入参被拒：`:55-71`（未与支付联动，见 ⚠11） |
| `task/store` 提交原子与幂等 | Reserve+task+binding+idempotency 同 `*sql.Tx`，冲突回滚重读赢家：旧 `repository/repository_task_controlplane.go:74-113` → 新 `capability/task/store/store.go:128-239`、`assembly/workbench_adapters.go:109-144`；同键同指纹回放/异指纹拒收：`store.go:105-125,140-155` |
| `task/execution` Fence | `FenceClaimed` 返回 `(Lease,error)` 失败中止（不再 fenced=false 继续）：旧 `task/worker_delivery.go:34-68,86-98` → 新 `execution/execution.go:77-125`；ClaimNext JOIN binding 无 Legacy：`store.go:320-335`；写前重 Fence + WHERE lease_owner/epoch：`execution.go:140-189`、`store.go:431-487` |
| `generation/submission` | 未知 profile/选项/操作均拒无 fail-open：新 `generation/submission/internal/submission.go:23-85`；宽高面积最大相对漂移≤2.5%：`:211-258`、`api/contract.go:19`；深拷贝冻结+version+fingerprint：`:65-85,337-356` |
| `generation/polling` 纯状态机 | 30s/1h、NotFound 3、Malformed 3、DownloadTries 3；非视频声明式 2500ms/NotFound 1；ProviderRequestID 非空 `ShouldCreate=false`：旧 `generation/polling/poll.go:55-75`、`protocol_result.go:59-83` → 新 `generation/polling/internal/polling.go:20-107`（仅纯函数通过，运行时偏差见 ⚠6） |
| `logicalmodel` | 分组倍率 `(0,1_000_000]`、合并 clamp `[1,1<<40]`：旧 `access/modelaccess/groups_validation.go:32-35,88-97` → 新 `logicalmodel/group/internal/group.go:27-61,79-113`；`default` 不可删不可改 code：旧 `groups_admin.go:112-125` → 新 `logicalmodel/module.go:424-472`；按组可access渠道/权重选路：旧 `runtime_attempts.go:287-300` → 新 `routing/internal/routing.go:37-109`；Revision 追加不原地改：新 `store/store.go:296-330` |
| `channeladmin` 展示安全 | `ChannelSnapshot` 白名单不含密钥/Headers：新 `channeladmin/api/contract.go:15-37`、`store/store.go:222-224,286-303`；BaseURL 拒 userinfo/query/fragment；ProxyURL 语法+可选白名单：新 `channels/internal/channels.go:54-98`；calllog DTO 无 headers/raw URL、错误摘要脱敏：`calllog/internal/calllog.go:21-50`（明文落库/头清洗缺失见 ⚠13） |
| `protocol`/`provider` 注册表 | 显式内置枚举、无 `provider/text/task.go` 回退链：旧 `provider/text/task.go` → 新 `provider/module.go:23-57`、`text/internal/text.go:22-30`、`workbench_worker.go:99-101`；Registry 冻结不可变、重名/alias 冲突拒、List 尊 enabled/category/surface：新 `protocol/registry/internal/registry.go:23-108`；worker 真正 Resolve 并 ExecuteProtocol：`workbench_worker.go:99-157,198-208` |
| `modules/workbench` | batch 8..64、count1..20、0≤index<count：旧 `workbench/tasks.go:40-54` → 新 `batch/batch.go:22-44`；`(user_id,batch_id,batch_index)` 部分唯一索引：新 `00010_workbench.sql:59-64`；同 hash replay/异 hash ErrBatchConflict+并发回读：新 `batch.go:46-55`、`module.go:81-93,175-177,194-215`；governance 只持四窄接口、assembly 注入真实 identity/assets/policy/audit 非 allow-all：`governance/governance.go:14-52`、`assembly/workbench_adapters.go:270-340,39-51` |
| `migrations` | `main.go:52-54` → `assembly/workbench.go:69-71` → 嵌入 00001..00010 全部 SQL、`schema_migrations` 幂等、ownership 全登记：`migrations/migrations.go:21-63,85-157`；PG/SQLite 占位符重绑定：`billing/store/internal/query/query.go:26-57` 等 |