# `lifecycle_rules.go`

> 域：task · 角色：重试/取消的终态与计费资格规则 · 迁移判断：保留并重写 · 代码量：约 62 行

## 1. 角色（承担什么）

几组生命周期纯规则：判断任务来源、是否已触达上游、用户能否取消、重试时能否释放旧账单。

## 2. 业务逻辑（可验证的事实）

- ✅ `HasAgentOrigin`：`input.metadata.source=="cloud_agent"`（`lifecycle_rules.go:12-19`）。
- ✅ `UpstreamSubmitted`：ProviderRequestID 非空 或 MediaStage 非空 或 `StageAllowsUserCancellation` 为假（`:23-25`）。
- ✅ `StageAllowsUserCancellation`：stage 空→仅 queued；`queued`/`等待队列调度`→true；`后端接管任务`/`正在准备创作`→queued/running；其余 false（`:28-39`）。
- ✅ `AuthorizeRetryBillingRelease`：有 MediaRecovery/Result/TextDraft、providerCancelStatus=requested/uncertain、诊断为 `result_persistence_failed`/retryClass `recover_result` → `ErrTaskBillingReview`；有成功计费调用 → review；诊断为 `not_submitted` 且无 providerRequestID → 允许；否则需 `BillingOrderHasTerminalFailure`，否则 review（`:43-67`）。

## 3. 连接（谁用它 / 它用什么）

上游：`cancel.go:62`、`retry.go:110`（作为 repo 回调）；下游：`repository.Repository`。跨域边：task → billing 证据（订单/调用日志）。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：重试释放不是“failed 就退”，而是同时看旧执行诊断与“无成功计费调用”，防重复扣费/丢弃已生成作品——必须保留的业务精度。问题：规则以“函数 + repository”形式存在，直接读两张账单表，无法纯单测；stage 用中文文案做白名单（`等待队列调度` 等），文案一改即失效。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/retry/internal` 的纯决策（输入诊断与账单事实，输出 allow/review）与 `execution/internal` 的 `StageAllowsUserCancellation`。stage 改枚举 code；最小测试：not_submitted+无成功调用→允许；有 result/media/成功调用→review。

## 6. 证据

`backend/internal/task/lifecycle_rules.go:12-67`；调用点 `backend/internal/task/cancel.go:62`、`backend/internal/task/retry.go:110`。
