# S1/S2 缺口 × legacy-main Codegraph 初核（2026-12-15）

## 基线

- 旧仓：`F:\bashart\legacy-main`，`legacy/main` = `e86c28e64535096ee6e678ba414988640892b9b8`，工作区干净。
- Codegraph 3.5.0：`status` 为 fresh / 6599 files；`orient --budget small` 成功，native semantic，无降级。
- 绿地：`feat/slice2-w1bc` = `128e5eb`（已含 0742b4e / b9fce08 / 128e5eb 三批修复）。
- 重要基线差异：`e86c28e64` 是先前审计所用 `D:\DevProjects\pr10-agent-sdk-v2` HEAD `1b8377ae5` 的祖先；同一历史下 `git rev-list --left-right --count e86c...1b837` = `0 909`。因此上一份报告里少数只出现在 1b837 的路径/抽象，不能直接当作 `legacy-main` 的证据。

## 一、已在 legacy-main 明确找到对应实现（缺口成立）

| 缺口 | legacy-main 证据（Codegraph 定位 + 源码行） |
|---|---|
| `/api/tasks` 与创建限流 / 16MB 体上限 | `CreateTask`：`backend/internal/app/task_creation.go:34`；`handleCreateTaskRoute`：`backend/internal/handler/routes.go:18-29`（`currentUser`、`tasks:<userID>` 限流、`16<<20` MaxBytesReader）；默认 `TaskCreatePerMinute=30`：`backend/internal/platform/runtime_policy.go:230-232`；路由 `POST /tasks` 注册于 `routes.go:69`。 |
| 任务列表/详情、重试、取消、文本回放路由 | `backend/internal/handler/routes.go:116-262`：`GET /tasks`、`GET /tasks/:id`、`POST /tasks/:id/text-deltas`、`GET /tasks/:id/text-deltas`、`GET /tasks/:id/text-events`、`POST /tasks/:id/retry`、`POST /tasks/:id/recover-media`、`POST /tasks/:id/cancel`、`POST /tasks/:id/text-replay-complete`。 |
| 任务/存储准入配额 | `backend/internal/app/storage_quota.go:37-67`（`createTaskWithinStorageQuota` → `CreateTaskWithCreditReservation` 同事务/ActiveTaskLimit）；`backend/internal/task/quota.go:17-59`（Structured/任务条数/历史增长/日志配额）；`backend/internal/app/task_idempotency.go:109-119` 把 `policy.Task.ActiveTaskLimit` 传入 `PersistAdmitted`。 |
| 上传配额预留/消费/释放 | `backend/internal/app/upload_quota.go:14-48`（`reserveUserUploadQuota`、`reserveChunkedUploadQuota`、`ReserveChunkUploadSession`）；`upload_quota.go:70-80`（`saveResourceWithinStorageLimit`）；调用点 `resource_store.go:67,75,137,201,209`、`task_media_storage.go:368`、`resource_generated.go:99`。 |
| 计费终态裁定矩阵 | `BillingFailureRequiresReview`：`backend/internal/task/runtime/billing.go:126-145`；`backend/internal/task/runtime/terminal.go:104-128`（准备失败→退款或待核对）、`:132-196`（执行失败按 `providerSucceeded`/`BillingFailureRequiresReview` 判 uncertain vs 退款）、`:221-249`（上游成功但结果保存失败→`result_persistence_failed`→uncertain）。 |
| Token 实际用量分档结算 / ChargeLimit / 差额 | `backend/internal/repository/finance_billing.go:156-243`（`settleBillingOrder`：token branch 调 `tokenSettlementUsage`/`tokenUsageAmount`，`chargeCapped` 截断，`refund=max(reserved-actual,0)`、`supplement=max(actual-reserved,0)`，同一事务写订单/账户/流水）；`tokenUsageAmount` 符号在 `finance_billing.go:664`；`TokenBillingAmount` 在 `backend/internal/kernel/token_billing.go:19`。 |
| 取消 + provider_cancellation | 取消路由：`handler/routes.go:250-262`；旧取消逻辑：`backend/internal/app/task_lifecycle.go:100`（`cancelTask`）/`backend/internal/task/cancel.go:130`；`startProviderCancellationReconciliation`：`backend/internal/app/provider_task_cancellation.go:33-54`（5s ticker，1m lease，最多 41 次由同文件 `:17-20` 给出）。 |
| Media recovery 及退避 | `backend/internal/app/task_media_recovery.go:21-44`（checkpoint 关键/`mediaRecoveryDelays = {15s,1m,3m,10m}`，`max 32 items` 见 `decodeMediaCheckpoint :74`）；`repository/task_media_recovery.go:25`（`RequeueTaskMediaRecovery`）；测试 `app/task_media_recovery_test.go:58-385`（重启后续传/租约/不换路由/音频多次结果）。 |
| 文本增量、SSE、回放清理 | `backend/internal/handler/routes.go:151-205`；`CreateTextReplay`：`backend/internal/task/textreplay.go:37`；`CompleteTextReplayTask`、`CleanupTaskTextReplay`、`CachedTaskTextReplay`：`backend/internal/app/text_replay.go:56,139`、`text_replay_cache.go:27`。 |
| Worker 租约、续租、并发槽 | `backend/internal/app/task_worker.go:24,50-125,149-176`：`workerSlotLeaseDuration=1m`，全局 `"workers"` slot，claim `45s`，每 `15s` 续租，`leaseLost` 选择优先；`:61-73` 有本地并发槽与全局 slot。 |
| 渠道自定义 Header 规范化 | `NormalizeOutboundHeaders`：`backend/internal/outbound/outbound.go:188`；真实调用点 `backend/internal/app/channel_model_catalog.go:124`、`backend/internal/app/provider.go:71`；旧测试 `outbound_test.go:68-92` 覆盖允许自定义 user-agent 与拒绝重复/危险头。 |
| 自动退款存在（具体边界待单独对照） | `BillingAutoRefundSetting` / `AdminBillingAutoRefundSetting`：`backend/internal/app/billing_auto_refund.go:28,50`；测试 `billing_auto_refund_test.go:15,67,81,150,167`（默认关、管理员、backoff、失败不推进游标等）。 |

## 二、上一份审计中需要按 legacy-main 纠正的条目

1. **“旧幂等 KeyHash 是八段复合哈希”不成立于 legacy-main。**
   - legacy-main：`backend/internal/task/idempotency.go:17-30` 的 `SubmissionKey` 只做优先级（explicit → clientOperationID → metadata.clientOperationId）与 160-rune 上限；`backend/internal/repository/creation_platform.go:37-43` 的查询作用域是 `(user_id, application, idempotency_key)`；`backend/internal/app/creation_platform_billing.go:23-39` 用 fingerprint 判同键异内容。
   - 因此不要把 `task/controlplane.go:463-473` 的八段 hash 写成 legacy-main 事实。绿地仍有的真实差异是：新实现只哈希 `userID+key`、丢掉 `application` 作用域、要求显式 key、并且回放前先走授权/报价（旧实现在 `app/creation_platform_adapter.go:43-52` 先 `existingPlatformSubmission` 再 prepare）。这三条需用绿地新代码再准确落项。
2. **`TargetAuthorizer` / `ResultSink` / `SinkRouter` 及“5 分钟未验签 TaskGrant”不是 legacy-main 的旧实现。**
   - Codegraph symbol 搜索在 legacy-main 没有找到这些符号；`backend/internal/taskadapters/canvas/authorizer.go`、`sink.go`、`backend/internal/task/controlplane.go` 在 e86c 也不存在。它们是先前 `1b8377ae` 分支或绿地新设计中的抽象。
   - 不能把“旧仓有此业务要求”归给 legacy-main。仍可作为**新设计自身的正确性/安全检查项**（尤其 5 分钟过期导致排队不可领取），但需单独标注归属，不应算旧行为回补。
3. **旧 `GetTextReplay`/`ReplayService` 的命名不适用于 legacy-main。** 文本回放功能存在，入口是 `task/textreplay.go`、`app/text_replay.go`、`app/text_replay_cache.go`；不要因符号名不同误判缺失。
4. **1b837 的 `task/application/*`、`taskadapters/*` 路径在 e86c 未采用。** legacy-main 的等价实现大多在 `backend/internal/app/task_*.go`、`backend/internal/task/*.go`。后续对账必须以 legacy-main 的实际路径重新标注旧证据行号。

## 三、下一步建议

1. 以本表“缺口成立”项为优先：先做任务 HTTP 面（含限流/16MB）、termination/refund 与 token settlement（资金最高风险），再 cancel/media recovery/text replay；其余数值偏差逐条按 legacy-main 实际行为重新核对，禁止直接搬 1b837 的报告行号。
2. 新设计中独有但造成真实运行故障的项（例如控制 grant 过期/未验签、TargetAuthorizer/ResultSink）单列“新架构自检”，不混入“旧仓业务回补”；等主控决定是否保留该抽象后再改。
3. 本轮仍是只读核对，未修改 `legacy-main`，未改绿地代码。
