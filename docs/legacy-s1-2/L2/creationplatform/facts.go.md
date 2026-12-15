# `facts.go`

> 域：creationplatform · 角色：执行/资源/费用/动作的投影规则（TSK-04 核心） · 迁移判断：收敛合并 · 代码量：约 244 行

## 1. 角色（承担什么）

把“提交记录 + 任务行事实 + 账单事实”投影成对外的 `TaskSnapshot`/`TaskEvent`：执行状态怎么映射、交付中的任务算不算成功、资源就绪怎么判断、账单怎么表达未知、当前允许哪些动作、失败用什么错误码。**没有 IO**，是旧壳里最值得保留的业务内核，也是 decommission 指定 TSK-04 的参照实现。

## 2. 业务逻辑（可验证的事实）

- ✅ 规范状态：`TaskState` 含 `queued/running/succeeded/failed/cancelled/uncertain/unknown`；`unknown` 按进行中处理（`facts.go:9-18`）；`BillingOrderState` 空值=`unknown`，其余 `reserved/running/settled/refunded/uncertain`（`:23-30`）。
- ✅ `mediaDelivering = MediaRecoveryPending && !MediaStageCompleted`（`:69-72`）：媒体恢复检查点只在上游成功后写入；`media_stage=completed` 才算交付完成。
- ✅ `ExecutionFor`（`:75-99`）：
  - `queued→queued`；`running` 且交付中 → **`succeeded`**（生成已成功，进度由资源轴表达），否则 `running`；
  - `succeeded→succeeded`；`cancelled→cancelled`；`uncertain→uncertain`；
  - `failed` 且交付中 → **`succeeded`**（失败的是交付不是生成），否则 `failed`；
  - 其余（含 `unknown`）→ `running`。
- ✅ `ResourcesFor`（`:102-112`）：交付中且任务 `failed` → `failed`；交付中 → `delivering`；执行 `succeeded` 且 `Result != nil` 且资源数 >0 → `ready`；否则 `none`。**执行、资源、费用三轴互不推导**。
- ✅ `BillingSummaryFor`（`:115-142`）：默认 `free`；`MaxChargeSet` 时给出 `AuthorizedMaxMicrocredits` 指针；无订单直接返回（仍可能是 `free`）；有订单则 `reserved=AmountMicrocredits`、`refunded=RefundedMicrocredits`；`reserved→reserved`、`running→running`、`settled→settled` 且 `charged=ActualMicrocredits`（指针）、`refunded→refunded`；**其余（`uncertain`、空串或未来未知状态）→ `pending_review`，`charged` 保持 nil 不填 0**（`:137-140`）。
- ✅ `ActionsFor`（`:145-166`）：
  - `queued`/`running` 且 `!UpstreamSubmitted` → 只给 `cancel`；已提交上游后**不再给** `cancel`（改为走供应商取消核对）。
  - `failed`/`cancelled`：若 `Resources==failed` → 仅当 `state==failed` 且账单不是 `refunded` 时给 `recover_media`（已退款媒体恢复禁止自动二次扣费）；否则（资源非 failed）若 `billing.pending_review` 或 `ProviderCancelRequested` 或 `ContentModerationFailure` → 不给动作；其余给 `retry`。
  - 推论：`refunded` + `ResourcesFailed` → 没有任何动作；`cancelled` + `ResourcesFailed` 也没有动作。
- ✅ `SnapshotFor`（`:169-186`）：填版本/任务/修订/能力/执行/阶段/进度/账单/业务；`Result` 只在 `ExecutionSucceeded` 时带上（`:178-180`）；`Error` 只在**原始状态** `failed` 或 `cancelled` 时构造（`:181-183`）——即“交付失败（执行 succeeded、资源 failed）”也有 Error。
- ✅ `taskError`（`:189-205`）错误码优先级：执行 `cancelled` → `action_not_allowed`；否则资源 `failed` → `media_delivery_failed`；否则账单 `pending_review` → `billing_pending_review`；否则 `internal` 且 **`Retryable=false`**（覆盖 `errors.go` 默认 true）。`Message` 用已脱敏的 `facts.ErrorMessage`。
- ✅ `TaskEventFor`（`:221-244`）：事件用同一套映射；`Revision=Position`；`BillingOrderUnknown`（空）→ `free`，否则用 `BillingSummaryFor` 状态；`HasResources` 决定 `ready`。
- ❓ `snapshot.Error` 对“已取消”用 `action_not_allowed` 而不是“cancelled”类错误，语义别扭但被合同枚举限制（无 `cancelled` 错误码）；绿地 `TaskSnapshot.Execution.Error` 是否保留此码需确认。
- ❓ 新仓 `capability/task/view` 现状与旧规则有差：新 `actionsFor` 对 `queued/running` 一律给 cancel、对 `failed/cancelled` 只在 `refunded` 时禁用 retry、无 `recover_media`；且新 `Snapshot` 要求必须有账单订单（`ErrBillingUnavailable`），旧允许免费任务（无订单 → `BillingFree`）。**这是新旧口径差，须主控确认是简化还是遗漏**（见 L1 §8）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`service.go` 的 `snapshot`/`Events` 调 `SnapshotFor`/`TaskEventFor`；`store/facts.go` 生产 `TaskFacts`/`BillingFacts`/`SubmissionFacts`/`EventFacts`；`service.go:186-189` 用 `ActionsFor` 做动作门禁。
- 下游：只用 `time` 与同包类型；`taskError` 用 `NewError`（`errors.go`）。
- 跨域边：`task` 读面（执行/动作/错误）← 输入来自 `billing`（订单状态）、`assets`（资源）、`provider`（内容审核失败判定，经 store 层）。绿地的 `task/view` 应拥有本文件的投影。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：三轴分离、“交付失败 ≠ 生成失败”、`charged` 未知不填 0、已退款媒体不自动恢复、按上游是否已提交决定能否直接取消、待核对/审核失败/供应商取消中不提供 retry——这些是线上打磨出的安全与账务语义，**绿地 TSK-04 不能简化掉**（新仓当前 `actionsFor` 已明显变薄，见上 ❓）。
- 问题：投影规则（应归 task 读面）与对外表达（`TaskSnapshot` 在 CP contract）绑在一个将被删除的壳；`taskError` 把 HTTP 语义（`action_not_allowed`）塞进任务错误。
- 问题：`TaskFacts` 的 `ProviderCancelRequested`/`ContentModerationFailure` 是跨域判定被压成 bool 塞进投影，来源在 `store/facts.go`（调 `taskmod.UpstreamSubmitted`、`provider.IsContentModerationFailure`）；绿地应由 task 读面在自己的 store 侧取这些事实，不要让调用方拼 bool。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/task/view`（`Snapshot` + 内部 `actionsFor`/投影）+ `capability/task/store`（事实读取与结果提取）。
- 保留：`mediaDelivering` 规则；执行/资源/费用关系；`ActionsFor` 全部条件；`taskError` 错误类别；`snapshot.Result` 仅执行成功时给出。
- 改变：`Action` 改成新仓 `api.Action{Name, Enabled, Reason}`（新仓已如此）；`TaskStateUnknown→running` 可保留 fail-safe；不再由 CP `Error` 承载，改 `api` 错误/Reason。
- 必须确认（编码前）：新仓 `actionsFor` 是否补回 `recover_media`、`UpstreamSubmitted` 取消限制、`pending_review`/供应商取消/审核失败禁 retry；无订单免费任务是否允许（旧允许，新 `view` 报 `ErrBillingUnavailable`）。
- 最小测试：`running+交付中 → execution=succeeded, resources=delivering`；`failed+交付中 → execution=succeeded, resources=failed, error=media_delivery_failed`，且退款后无 `recover_media`；`pending_review` 无 retry；`queued` 已提交上游无 cancel；无订单任务快照为 `free`。

## 6. 证据

- `backend/internal/creationplatform/facts.go:69-112` — 交付判定、执行与资源投影。
- `backend/internal/creationplatform/facts.go:115-142` — 账单摘要与未知态处理。
- `backend/internal/creationplatform/facts.go:145-166` — 动作门禁。
- `backend/internal/creationplatform/facts.go:169-205` — 快照组装与错误码。
- `backend/internal/creationplatform/facts.go:221-244` — 事件投影。
- `backend/internal/creationplatform/store/facts.go:33-42` — `TaskFacts` 的跨域输入（`UpstreamSubmitted`、内容审核失败、脱敏错误）。
- 新仓对照：`capability/task/view/view.go:43-92`（当前 actions 较旧规则薄）。
