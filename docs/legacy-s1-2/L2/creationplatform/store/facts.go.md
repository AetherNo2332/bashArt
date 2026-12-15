# `store/facts.go`

> 域：creationplatform · 角色：持久化行 → 合同事实的映射（状态 / 错误脱敏 / 结果提取） · 迁移判断：收敛合并 · 代码量：约 151 行

## 1. 角色（承担什么）

CP 读面的“翻译层”：把 `model.PlatformSubmission/Task/BillingOrder/PlatformTaskEvent` 行映射为 `facts.go` 的投影输入（`SubmissionFacts`/`TaskFacts`/`BillingFacts`/`EventFacts`），并从 `result_json` 提取文本与稳定资源事实。文件头注释明确：投影规则在 `creationplatform` 内，这里只解释数据库枚举与结果 JSON，不重复状态机（`store/facts.go:1-5`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `SubmissionFacts`（`:22-30`）：`BusinessJSON` 解码为 `BusinessRef`（解码失败忽略 → 零值）；`Capability` 直接 `cp.Capability(record.Capability)`；带 `TaskID/Fingerprint/MaxChargeSet/MaxChargeMicrocredits`。
- ✅ `TaskFacts`（`:32-42`）：
  - `MediaRecoveryPending = task.MediaRecoveryJSON != ""`；
  - `MediaStageCompleted = task.MediaStage == "completed"`；
  - `UpstreamSubmitted = taskmod.UpstreamSubmitted(&task)`（复用 task 域判定，说明“是否已提交上游”语义由 task 拥有）；
  - `ProviderCancelRequested = task.ProviderCancelStatus == "requested"`；
  - `ContentModerationFailure = provider.IsContentModerationFailure(task.Error)`（内容审核失败由 provider 判定）；
  - `ErrorMessage = taskmod.SanitizeUserVisibleError(task.Error)`（错误文本先脱敏再进快照）；
  - `Result = Result(task)`；`BillingOrderID = task.BillingOrderID`。
- ✅ `TaskState`（`:44-62`）：`queued/running/succeeded/failed/cancelled/submission_uncertain→uncertain`，**其余→`unknown`**（之后 `facts.ExecutionFor` 把 `unknown` 当 `running`，双保险）。
- ✅ `BillingFacts`（`:64-70`）：`State` 直接 cast；`AmountMicrocredits`、`ActualMicrocredits`（= `ActualAmountMicrocredits`）、`RefundedMicrocredits`（= `RefundedAmountMicrocredits`）。
- ✅ `BillingOrderState`（`:72-88`）：`""→unknown`；`reserved/running/settled/refunded`；**其余（含 uncertain 与未来值）→ `uncertain`**（随后 `BillingSummaryFor` 会投影为 `pending_review`）。
- ✅ `EventFacts`（`:90-103`）：`Position` 为 nil 时 0；`State` 从 `row.TaskStatus` 经 `TaskState`（注：若事件行 `TaskStatus` 是合同值 `succeeded` 等，`TaskState` 只认 `model.TaskStatus` 值——需要与写侧一致，❓）；`MediaRecoveryPending=row.MediaPending`、`MediaStageCompleted=row.MediaStage=="completed"`；`HasResources`；`Billing` 从 `row.BillingStatus` 经 `BillingOrderState`；`OccurredAt = time.UnixMilli(row.OccurredAtMs).UTC()`。
- ✅ `Result(task)`（`:105-143`）：
  - `ResultJSON` 空或非法 → `nil`；
  - `Text = text.TaskResultText(task.ResultJSON)`（复用 provider/text 的提取）；
  - 递归遍历 JSON，凡 map 中 `resourceId` 非空即收集为 `ResourceRef`（按 id 去重，保留首次）；`Kind = assets.NormalizeResourceKind("", mime)`；`MimeType`；`Bytes`/`Width`/`Height`/`DurationMs` 用 `assets.IntValue`；
  - 无文本且无资源 → `nil`。
  - **只透出资源 ID/类型/尺寸/字节/时长，不透出 URL、上游请求或受保护配置**（`:105`）。
- ❓ 结果提取只认 `resourceId` 字段：旧任务结果里若有 `storageKey`/`url` 形态的资源但没 `resourceId`，快照不会列出（`creationResultContains` 还认 `storageKey`）；绿地由 task 结果投影统一定义资源提取字段，需确认与 provider/generation 的 result 形状对齐。

## 3. 连接（谁用它 / 它用什么）

- 上游：`store/platform_reads.go:20-62,86-103`（把行 → 合同事实）；`store/platform_reads.go:139-145`（资源查询）配合 `ReferenceService`。
- 下游：`model`、`taskmod`（`UpstreamSubmitted`/`SanitizeUserVisibleError`）、`provider.IsContentModerationFailure`、`provider/text.TaskResultText`、`assets.NormalizeResourceKind/IntValue`——**store 层跨域调用 task/provider/assets 的辅助函数**。
- 跨域边：`creationplatform → task`（上游提交判定/错误脱敏）、`→ provider`（审核失败/文本提取）、`→ assets`（资源类型/数值）。绿地：`capability/task/store` 与 `view` 承接（`capability/task/view` 负责投影，资源大小/类型归 assets 端口）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：状态/费用枚举的“未知→安全默认”（任务 unknown 按 running；账单 unknown→pending_review）；错误文本先脱敏再进快照；内容审核失败/上游已提交/供应商取消中这些 bool 对动作门禁的意义；结果只透出稳定资源事实、URL 由授权接口另取。
- 问题：事实映射层（store）调用 task/provider/assets 的判定函数，导致“谁拥有投影规则”模糊（facts.go 说规则在 CP，但 `UpstreamSubmitted`/`IsContentModerationFailure` 在别域）；拆壳时这些调用点要逐条确认归属。
- 问题：`Result` 的“递归找 resourceId”是对任意结果 JSON 的形状推断，脆弱；绿地应让 generation/provider 产出结构化 `resources`，而不是读端猜测。
- ❓ `EventFacts` 的 `TaskStatus` 期望的到底是 `model` 值还是合同值：写入侧 `repository/creation_platform_events.go:30` 写 `string(task.Status)`（model 值），读取侧 `TaskState(model.TaskStatus(row.TaskStatus))` 一致；但触发器写入的 `TaskStatus` 也应是 model 值（见 `models_creation_platform_events.go:3`）——需以触发器 SQL 核对。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/task/view`（投影 `Execution/Billing/Resources/Actions/Error`，含 `charging` 未知表达）+ `capability/task/store`（读任务/订单/资源事实）+ `capability/assets`（资源 Kind/尺寸解析端口）。结果提取归 `capability/task` 读面或 `provider` 结果契约（结构化 `resources`），不再由 CP store 递归猜 JSON。
- 保留：task unknown→running；账单未知→`pending_review` 且 `charged` nil；错误脱敏；审核失败/上游提交标志；仅暴露稳定资源事实。
- 改变：`UpstreamSubmitted`/审核失败判定改由 task 读面自己持有或经 `api` 端口；`Result` 提取改为读结构化资源；事件映射取决于事件流是否保留（见 L1 §8 ❓）。
- 最小测试：`ResultJSON` 含 url/请求密钥时不泄露；两个 `resourceId` 去重；空结果→nil；`submission_uncertain`→`uncertain`；未知任务状态→running；`MediaStage=="completed"` 才结束交付中。

## 6. 证据

- `backend/internal/creationplatform/store/facts.go:22-42` — 提交/任务事实映射（含跨域判定）。
- `backend/internal/creationplatform/store/facts.go:44-88` — 三组状态映射与未知默认。
- `backend/internal/creationplatform/store/facts.go:90-103` — 事件事实。
- `backend/internal/creationplatform/store/facts.go:105-143` — 结果提取与去重。
- `backend/internal/creationplatform/store/platform_reads.go:53-73` — 谁调用这些映射。
