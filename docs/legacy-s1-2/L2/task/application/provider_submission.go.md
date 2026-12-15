# `application/provider_submission.go`

> 域：task · 角色：直连任务尝试创建与路由失败分类 · 迁移判断：收敛合并 · 代码量：约 67 行

## 1. 角色（承担什么）

旧逻辑模型直连/回退路径的 RouteAttempt 创建与失败分类：为没有 route attempt 的任务补一条 attempt；把错误归成 logicalmodel.FailureFacts（安全拒绝/不确定/重试）。

## 2. 业务逻辑（可验证的事实）

- ✅ `CreateDirectAttempt`：t.Attempts>1 且 `ProviderRequestID==""` → `RouteDispatchUncertain("旧任务已尝试执行但缺少提交记录，为避免重复扣费已停止自动重发")`（`provider_submission.go:24-30`）。
- ✅ 构造 attempt：ID=`NextPrefixedID("ATTEMPT")`，TaskID，RouteRun，AttemptNumber=1，ChannelModelID，Status="selected"，DispatchState="not_sent"，StartedAt=now；若 t.ProviderRequestID 非空→填入并 `DispatchState="accepted"`（`:31-43`）。
- ✅ `RouteFailureFactsWithAdmission`：默认 `{Code:"submission_unknown", Message: FailureMessage(err)}`；admission.Code 非空→code=该值、`SafeRejection=true`；若 err 是 `provider.HTTPError`：code 仍为 unknown 时改 `upstream_<status>`；带 RetryAfter；401/403/404/429 → `SafeRejection=true`（`:46-73`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/execution_contracts.go` 的 `RouteModelPort`/`ModelPort.BeginTaskRouteAttempt` 旧实现、组合根；下游：`AttemptStore`（NextPrefixedID/CreateRouteAttempt）、`logicalmodel`、`provider.HTTPError`。跨域边：task execution → logicalmodel（route attempt 状态机）。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：`Attempts>1 && ProviderRequestID==""` 直接判 dispatch uncertain 停止自动重发（防过期 worker 重复创建上游任务/重复扣费）；401/403/404/429 视为明确未接单（可安全换路由/退款）。问题：`RouteFailureFacts` 的 401/403 视为 safe rejection 可能过宽（上游可能在鉴权失败前已建任务？）；attempt 状态机与 `DispatchState` 字符串在 logicalmodel 与 task 两处出现，属于旧双轨（distilled 02:42 的 `RouteAttempt` 应由 logicalmodel 拥有）。绿地把 `FailureFacts` 归 logicalmodel，task 只消费“可安全重试/不明确”判定。

## 5. 绿地重写落点（What if rewriting）

归 `capability/logicalmodel` 的 `RouteAttempt`/`FailureFacts`；task execution 通过窄端口读 attempt 状态并决定结束/重试；保留“缺提交记录的历史尝试不得自动重发”“明确未接单才可切路由”的判定。

## 6. 证据

`backend/internal/task/application/provider_submission.go:12-73`；`PR13 docs/distilled/02-task-generation-models.md:42`（Attempts>1 && ProviderRequestID=="" → RouteDispatchUncertain）。
