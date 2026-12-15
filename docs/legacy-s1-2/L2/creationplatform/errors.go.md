# `errors.go`

> 域：creationplatform · 角色：平台错误码目录与 HTTP 映射 · 迁移判断：明确退役 · 代码量：约 93 行

## 1. 角色（承担什么）

旧壳的稳定机器可读错误：17 个 `ErrorCode`、`Error{Code,Reason,Message,Retryable,TaskID,RequestID}`，以及 code → `reason`/HTTP 状态/可重试的默认表；`AsError` 供 handler/apierr 判断是否已是平台错误。它是 `/api/platform/v1` 响应信封 reason 的直接来源。

## 2. 业务逻辑（可验证的事实）

- 错误码共 17 个：`invalid_request/unauthorized/forbidden/not_found/model_unavailable/model_not_supported/reference_unavailable/insufficient_credits/cost_limit_exceeded/quote_expired/idempotency_conflict/active_task_limit/action_not_allowed/billing_pending_review/media_delivery_failed/unavailable/internal`（`errors.go:8-26`）。
- 默认映射（code → reason / status / retryable）：

| code | reason | HTTP | retryable |
|---|---|---|---|
| invalid_request | invalid_argument | 400 | false |
| unauthorized | unauthorized | 401 | false |
| forbidden | forbidden | 403 | false |
| not_found | not_found | 404 | false |
| model_unavailable | invalid_model_selection | 400 | false |
| model_not_supported | model_capability_not_supported | 400 | false |
| reference_unavailable | failed_precondition | 400 | false |
| insufficient_credits | quota_exceeded | 403 | false |
| cost_limit_exceeded | failed_precondition | 400 | false |
| quote_expired | conflict | 409 | false |
| idempotency_conflict | conflict | 409 | false |
| active_task_limit | rate_limited | 429 | **true** |
| action_not_allowed | failed_precondition | 409 | false |
| billing_pending_review | failed_precondition | 409 | false |
| media_delivery_failed | failed_precondition | 409 | **true** |
| unavailable | unavailable | 503 | **true** |
| internal | internal | 500 | **true** |

（`errors.go:45-67`）

- `NewError` 未知 code 回退 `internal` 的默认值（`:70-76`）；`HTTPStatus` 未知 code 返回 500（`:79-84`）；`AsError` 用 `errors.As`（`:87-93`）。
- 只有 4 个错误默认可重试：`active_task_limit`、`media_delivery_failed`、`unavailable`、`internal`（`:61,64,65,66`）。
- ❓ 一处自相矛盾：`facts.go` 的 `taskError` 对 `CodeInternal` 又把 `Retryable` 强制设为 `false`（`facts.go:199-203`），与 `errors.go` 默认 `true` 不同；两处谁对未文档化。
- ✅ `Error` 携带 `TaskID` 与 `RequestID`（`:29-36`），handler 的 `failPlatform` 还会补 `requestId`/`retryable` 到 details（`handler/creation_platform.go:170-190`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`handler/creation_platform.go`（`failPlatform` → `service.CreationPlatformError` → `apierr.Project`）；`handler/response.go`、`handler/routes.go`、`apierr/project.go`（`cp.AsError` 分支）；`creationplatform/gateway.go`、`rules.go`、`service.go`、`facts.go`、`application` 实时构造。
- 下游：仅 `errors` 标准库；`apierr.Project` 负责最终信封（见 `handler/creation_platform.go:166-180`）。
- 跨域边：旧 CP 错误码 → `apierr`；绿地里错误由各 `capability/*/api` 的 `Err*` 定义，`surface/http` 映射，**不存在全局 CP code**。

## 4. 反思（旧实现的反面教材或可复用内核）

- 问题：一整套 HTTP 语义（status/reason）塞在领域根包的错误表里，使领域错误与对外协议耦合；`Error` 同时承担 domain error 与 wire error。`apierr.Project` 又做了第二遍映射（`apierr/project.go:86`），职责重叠。
- 问题：`retryable` 默认值与 `facts.go` 特判冲突，靠调用方记忆；绿地应以错误类型 `Err*` 分类，由 surface 一处映射重试语义。
- 内核：区分“参数错/权限/配额/价格上限/幂等冲突/动作不允许/待核对/交付失败”这些拒绝类别，以及 `retryable` 只给暂时性错误——这一分类值得在新域 `api/errors.go` 保留为语义，不要保留 `Code*` 名字。
- 旧仓已有 `foundation/errclass`（绿地）可承担 `kind + code + message` 的统一错误分类，不需要第二套 `ErrorCode`。

## 5. 绿地重写落点（What if rewriting）

- 落点：删除本文件；各域在 `capability/task/api/errors.go`、`capability/generation/api/errors.go`、`capability/billing/api/errors.go` 定义 `Err*`；HTTP 状态与 reason 放 `capability/*/surface/http`（或统一 `foundation/errclass` + surface 映射）。
- 保留语义：`billing_pending_review` 与 `media_delivery_failed` 必须可区分；`active_task_limit` 限流可重试；`quote_expired`（价格/规格变化）与 `idempotency_conflict` 都是 409 但语义不同；越权/不存在统一不泄露存在性。
- 最小测试：`errors.Is` 分类；同一业务错误经 surface 后 status/reason 正确；`internal` 不泄露原文。
- 关联圣经：TSK-01 的授权失败、`ApplyRetryCap` 的 `billing_pending_review` 语义（decommission §8.6）；`/platform/v1` 整体退役（PR13 docs/README §三）。

## 6. 证据

- `backend/internal/creationplatform/errors.go:8-67` — 错误码与默认映射表。
- `backend/internal/creationplatform/errors.go:69-93` — 构造、HTTPStatus、AsError。
- `backend/internal/creationplatform/facts.go:188-205` — `taskError` 对 `internal` 的 retryable 特判。
- `backend/internal/handler/creation_platform.go:163-194` — handler 侧的错误信封映射。
- `backend/internal/apierr/project.go:86` — `cp.AsError` 分支（随 CP 删除）。
