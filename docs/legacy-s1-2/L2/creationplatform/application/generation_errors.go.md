# `application/generation_errors.go`

> 域：creationplatform · 角色：生成/提交链路的错误归一（kernel/model/repository → CP Error） · 迁移判断：收敛合并 · 代码量：约 82 行

## 1. 角色（承担什么）

`PlatformError` 把 task/模型/仓储/kernel 的错误收敛为 CP 的稳定 `Error`；`PlatformActionError` 把任务控制面的 4xx 归为 `action_not_allowed`；`ErrBillingChargeLimit` 是费用上限的哨兵。它是 `generation.go`/`gateway.go`/`store`/`handler` 之间错误链的过滤器。

## 2. 业务逻辑（可验证的事实）

- ✅ `ErrBillingChargeLimit`（`:8`）——仓储/下单侧“超过费用上限”的哨兵，被 `platformRepositoryError` 映射为 `cost_limit_exceeded`（`:46-47`）。
- ✅ `PlatformError(err)`（`:10-36`）：
  1. nil → nil；已是 CP `Error` → 原样；
  2. `*kernel.ModelError`：`ErrCodeModelCapabilityNotSupported`、`ErrCodeModelPriceNotConfigured` → `CodeModelNotSupported`；其余 → `CodeModelUnavailable`（`:17-25`）；→ 模型/价格不可用必须明确报错（不是 500）。
  3. `platformRepositoryError`（`:38-50`）：`ErrInsufficientCredits→CodeInsufficientCredits`；`ErrActiveTaskLimit→CodeActiveTaskLimit`；`ErrLogicalModelUnavailable→CodeModelUnavailable`；`ErrBillingChargeLimit→CodeCostLimitExceeded`；
  4. `*kernel.AppError`（`:52-70`）：`401→unauthorized`；`403 + Reason==kernel.ReasonQuotaExceeded → insufficient_credits`；`403→forbidden`；`404→not_found`；`503→unavailable`；`429→active_task_limit`；其他 `400..499→invalid_request`；
  5. 其余原样返回（未知错误 → handler 走 `failService`，不泄露原文）。
- ✅ `PlatformActionError`（`:72-82`）：nil → nil；`*kernel.AppError` 且 4xx → `CodeActionNotAllowed`（Message 原样）；否则 `PlatformError`。
- ✅ 语义保留点：`ErrLogicalModelUnavailable` → `model_unavailable`（400 invalid_model_selection）；`ErrActiveTaskLimit` → 429 retryable；`ErrInsufficientCredits` → 403 quota_exceeded；`ErrBillingChargeLimit` → 400 failed_precondition；模型能力不支持 vs 模型不可用分开。
- ⚠️ 映射是“从 kernel 的 HTTP 状态反推 CP code”，因此同一个 403 依据 `Reason` 区分积分不足；这依赖 kernel 的 Reason 常量与旧仓储哨兵。绿地各域 `Err*` 应直接携带语义，不靠 status 反推。
- ❓ `PlatformError` 对 `ErrRunNotFound`/CP `AsError` 不处理（CP 的 `Error` 已短路）；对 `ErrReferenceNotFound` 也不映射（由上层 `creationError` 或 `hydrate` 特判转 400）；同一种“资源不存在”在不同入口得到不同 code（`reference_unavailable`/`invalid_request`/`not_found`）——❓ 统一语义由绿地 `generation/reference` + `assets` 决定。

## 3. 连接（谁用它 / 它用什么）

- 上游：`generation_runtime.go:81,141,152,154`；`generation_runtime_rules.go:138,141,141,189,204,219,247`；`store/platform_reads.go:111,122`；`store/control.go:34,39,44`；`handler/creation_platform.go:166` 经 `service.CreationPlatformError`。
- 下游：`kernel`（`AppError/ModelError/ReasonQuotaExceeded`）、`errors`、`creationplatform/application` 的 `Err*` 哨兵（`application.go:17-22`）、`errors.go` 的 `NewError`。
- 跨域边：`creationplatform → task`（ActiveTaskLimit/LogicalModelUnavailable 哨兵）、`→ provider`（模型错误，经 kernel）、`→ logicalmodel`（逻辑模型不可用）。绿地：错误由 `task`/`generation`/`billing` 的 `api/errors.go` + `foundation/errclass` 表达，surface 映射 HTTP。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：错误类别→HTTP 的对照表（401/403/404/409/429/503/400）与“配额不足优先级高于普通 403”；模型能力不支持 vs 模型不可用的区分；未知错误交 surface 不泄露原文。
- 反例：CP 应用层再定义一套错误映射，依赖 kernel 的 HTTP status 与 Reason 常量；与 `errors.go` 的默认表重复；`PlatformActionError` 把 4xx 全部压成 `action_not_allowed` 丢失原因。
- 反例：同一错误在不同层多次包装（repository → CPApp → kernel → CP Error → apierr），且 `errors.Is` 语义在每层重新解释（`store/errors.go` 的 `repositoryError`）。
- 与 decommission 的关联：TSK-01/TSK-02 要求“ApplyRetryCap 缺记录/无授权上限/无有效账单 fail-closed 并返回可识别错误（建议 `billing_pending_review` 语义）”（§8.6）。新仓 `task/retry` 用 `ErrRetryCapUnavailable`/`ErrChargeLimitExceeded` 等显式错误（`capability/task/retry/retry.go`），不再走 CP 的 `PlatformError`。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除本文件**；各域 `api/errors.go` 定义 `Err*`（如 `ErrRetryCapUnavailable`、`ErrChargeLimitExceeded`、`ErrCapabilityUnsupported`、`ErrCapabilityUnavailable`、`ErrFingerprintMismatch`、`ErrQuoteExpired`），`surface/http` 统一映射状态码 + reason；`foundation/errclass` 承担 kind/code 包装。
- 保留：语义映射（配额不足 403；并发上限 429 retryable；模型不可用 400；能力不支持 vs 不可用；未知 500 不泄露）；控制面 4xx 保留具体原因而不是一律 `action_not_allowed`。
- 最小测试：`errors.Is(err, ErrInsufficientCredits)`→403；`ErrActiveTaskLimit`→429 retryable；模型能力不支持→`ErrCapabilityUnsupported`；`ApplyRetryCap` 缺记录→`ErrRetryCapUnavailable` 而非 nil；未知错误→500 且不泄露原文。

## 6. 证据

- `backend/internal/creationplatform/application/generation_errors.go:8-36` — `ErrBillingChargeLimit` 与 `PlatformError` 主干。
- `backend/internal/creationplatform/application/generation_errors.go:38-70` — 仓储哨兵与 AppError 状态映射。
- `backend/internal/creationplatform/application/generation_errors.go:72-82` — `PlatformActionError`。
- `backend/internal/creationplatform/store/control.go:32-45` — 控制面错误消费。
- 新仓对照：`capability/task/api/errors.go`、`capability/generation/api/errors.go`、`capability/task/retry/retry.go:43-71`。
