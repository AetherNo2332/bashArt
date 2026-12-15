# `retry.go`

> 域：task · 角色：重试写命令（状态/账单/能力校验 → CAS 重新入队） · 迁移判断：改判修订 · 代码量：约 145 行

## 1. 角色（承担什么）

旧顶层 `Retryer`：用户重试失败/取消任务。依赖 `repository.Repository` 与 `RetryHost`（组合根效果），按固定顺序校验后以 CAS 重新入队并换新账单。

## 2. 业务逻辑（可验证的事实）

- 顺序：维护态 503（先于 repo）→ `TaskForUser` → `ValidateRetryState` → `CheckRetryEligibility`（`ErrTaskBillingReview`→“上一次调用费用仍在核对中”）→ 审核失败禁重试（“修改提示词后重新生成”）→ 解密 input → `RequireTaskFeatures` → `PrepareLogicalRetry` → `RequireCustomChannels` → `CappedRetryBillingOrder` → `ActiveTaskLimit` → `EnsureProjectActive` → `RetryTaskWithBilling(..., AuthorizeRetryBillingRelease)` CAS → 日志（`retry.go:55-116`）。
- ✅ `ValidateRetryState`：有 MediaRecoveryJSON→“作品已生成，请使用重试保存”；submission_uncertain→拒；`CreationSubmissionID!=nil`→409“智能创作重做需要新的报价批准”；Agent 来源/`cloud_agent*`/GenerationID→拒；只允许 failed/cancelled（否则报内部错）；`ProviderCancelStatus==requested`→拒（`:119-139`）。
- ✅ `retryWriteError`：画布任务需新版本→409 `canvas_task_retry_requires_new_version`；账单待核对/积分不足/活跃上限/NOT retryable→400 用户文案（`:141-156`）。
- 🛠️ **`ApplyRetryCap` 不在本包**：实现在 `creationplatform/application/generation_runtime.go:166-179`，读不到 `PlatformSubmission` 或 `MaxChargeSet==false` 直接 `return nil`，`order==nil` 也 `return nil`，是 fail-open 漏洞。PR13 已改判：迁移到 task，缺记录/无上限/无有效账单必须 fail-closed（04:101；decommission:412-416）；绿地的 `retry.ApplyRetryCap` 已按此实现（`capability/task/retry/retry.go`）。
- 🛠️ 旧流程里的 `CreationSubmissionID` 分支、“智能创作重做”属 creationplatform 语义，随 CP 退役；`CappedRetryBillingOrder`（按提交上限截断）的规则要由新 `ApplyRetryCap` 承接。

## 3. 连接（谁用它 / 它用什么）

上游：HTTP/app 重试入口（`application/lifecycle.go:54-66` → LifecyclePort.Retry）；下游：repository（TaskForUser / RetryTaskWithBilling / 账单查询）、`RetryHost`（billing/feature/logicalmodel/project 效果）。跨域边：task retry → billing（上限/资格）→ 新账单预留 → intake。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：重试逻辑在 task 顶层 `Retryer`、app `lifecycle.go`、CP `GenerationRuntime.ApplyRetryCap` 与 `taskadapters/lifecycle/hosts.go:29` 四处缝合；`RetryHost` 10 函数依赖袋；最关键的费用上限检查住在将被拆除的 CP，且 fail-open。做得好：先校验旧账单是否仍在核对、审核失败禁重试、按旧执行诊断授权释放账单（`AuthorizeRetryBillingRelease`），这些边界必须保留。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/retry`：`ApplyRetryCap` fail-closed（缺记录/无上限/无有效订单/订单不属于任务/已退款非媒体恢复→报错；请求额>上限→`ErrChargeLimitExceeded`；请求>订单 ChargeLimit→拒绝）；重试资格由 `retry` 规则 + `billing.Order` 端口决定；重试用新授权重新走 `SubmitForPrincipal`（新幂等键与预算校验，旧实现要求 Agent/创作重试回原对话/新报价）。最小测试：4 种 fail-closed 分支 + 超上限拒绝 + 已退款媒体恢复拒绝。

## 6. 证据

`backend/internal/task/retry.go:55-156`；`backend/internal/task/application/lifecycle_rules.go:43-67`；漏洞 `backend/internal/creationplatform/application/generation_runtime.go:166-179`；改判 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:101`、`creationplatform-decommission…:412-416`；适配 `backend/internal/taskadapters/lifecycle/hosts.go:29`。
