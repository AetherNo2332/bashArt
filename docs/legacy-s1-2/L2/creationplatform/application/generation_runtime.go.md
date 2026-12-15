# `application/generation_runtime.go`

> 域：creationplatform · 角色：`GenerationRuntime` 外壳（目录/准备/提交/重试上限/switches）与 `ApplyRetryCap` 漏洞 · 迁移判断：改判修订 · 代码量：约 190 行

## 1. 角色（承担什么）

CP 的另一半（与 `Application` 并列）：`GenerationRuntime` 承载 `/api/platform/v1` 的生成路径与业务适配器的 `SubmitResolved`。字段包括 `store/prepare/commit/catalog/references/secrets/core/workbench`；方法提供目录查询、把 `GenerationRequest` 转 `TaskRequest`、准备与提交、参考 hydrate，以及 **`ApplyRetryCap`（重试费用上限）**。

## 2. 业务逻辑（可验证的事实）

- ✅ `NewGenerationRuntime`（`:24-31`）检查 8 个依赖非 nil（`missing()`），否则 `ErrApplicationUnavailable`；`ready()` 每次再查（`:33-43`）。
- ✅ `configOptionValue`（`:45-54`）：`string`/`json.Number` 原样转字符串，其他 `fmt.Sprint`。用于把参数值写进任务输入 config。
- ✅ `submissionFingerprint(in)`（`:56-70`）：`in.Fingerprint != ""` 直接用；否则解 `in.Request.Input` → `taskmod.NormalizeInput` → `taskmod.Fingerprint(taskmod.FingerprintInput{ProjectID,Type,Operation,Prompt,Provider,Model,LogicalModelID,RouteKind,Input})`。→ **第三套指纹**（`GenerationRequest.Fingerprint` 的 sha256 整结构 vs 这里的 task 指纹 vs task 自己的 `SubmissionFingerprint`）；若调用方不传 `Fingerprint`，同一逻辑提交在不同入口可能得到不同指纹。🛠️ 随 TSK-02 归一为 task 唯一指纹。
- ✅ `prepareSubmission(in)`（`:72-87`）：`in.Prepare != nil` 用私有钩子，否则 `p.prepare.PrepareCreationTask(in.UserID, in.Request, nil, "")`；错误 → `PlatformError`；`Task == nil` → `ErrApplicationUnavailable`。→ 不传 admission/canvasId。
- ✅ `commitSubmission(in, task, order, record)`（`:89-97`）：先 `protectPreparedTask(task)`；`in.Commit != nil` 用私有钩子；否则 `p.commit.CommitCreationPlatformTask(task, order, record, in.DramaJob)`。
- ✅ `commitPlatformTask`（`:99-104`）：`protectPreparedTask` → `CommitCreationPlatformTask(..., nil)`（普通平台提交无 drama）。
- ✅ `protectPreparedTask(task)`（`:106-116`）：`secrets.ProtectTaskSecretsRaw(task.InputJSON)` → 覆盖 `task.InputJSON`；nil task → `ErrApplicationUnavailable`。
- ✅ `ModelCatalogFor`（`:118-123`）：`catalog.CreationModelCatalog(userID, capability)`。
- ✅ `PlatformTaskRequestRaw(user, raw)`（`:125-140`）：解 `GenerationRequest` → `platformTaskRequest` → 返回 `TaskRequest`（`Input` 重新 marshal 成 `json.RawMessage`）。workbench 用它把 `GenerationRequest` 转成任务意图（`workbench.go:66`）。
- ✅ `HydrateTaskMediaReferencesRaw`（`:142-157`）：解 input map → `references.HydrateTaskMediaReferences`；CP Error → `kernel.BadAuthRequest(msg)`；否则 `creationError`；返回 re-marshal 的 raw。
- ✅ `LoadOwnedReadyResource`（`:159-164`）：转 `references.LoadOwnedReadyResource`。
- 🔴 **`ApplyRetryCap`（`:166-186`，安全漏洞，被圣经点名）**：
  - `ready()`；
  - `record, err := store.PlatformSubmissionForTask(user, task.ID)`；
  - **`errors.Is(err, ErrReferenceNotFound) || (err == nil && !record.MaxChargeSet)` → `return nil`（放行，等于无上限）**（`:171-173`）；
  - 其他 err 返回；**`order == nil` → `return nil`（放行）**（`:177-179`）；
  - `!WithinCostLimit(order.AmountMicrocredits, &record.MaxChargeMicrocredits)` → `CodeCostLimitExceeded` “当前价格超过提交时授权的费用上限，未重试、未冻结”（`:180-182`）；
  - 否则 `order.ChargeLimitSet=true; order.ChargeLimitMicrocredits=record.MaxChargeMicrocredits; task.AuthorizedChargeMicrocredits=record.MaxChargeMicrocredits`（`:183-184`）。
  - → **🛠️ 圣经改判**：记录缺失、`MaxChargeSet==false`、或无有效账单必须 **fail-closed**（返回可识别错误，建议 `billing_pending_review` 语义），不得 `return nil`（decommission §8.6 修项 2；圣经 `04-slice2-w1bc-spec.md §2.1`）。新仓 `capability/task/retry.ApplyRetryCap` 已按 fail-closed 实现（含 `found=false`/`!maxChargeSet`/无 orderID/order 不一致/已退款拒绝）。
  - ⚠️ 旧实现还会把 `task.AuthorizedChargeMicrocredits` 覆盖为提交时上限（即使本次报价更小）；绿地以返回的 `maxCharge` 为上限并单独校验本次报价。
- ✅ `NormalizeAdapterApplication`（`:188-190`）：`adapterApplication(strings.TrimSpace(value))`（额外允许 `"tasks"`，见 `generation_runtime_rules.go:65-70`）。
- ⚠️ `GenerationRuntime` 是第二个 god object：8 个依赖、既有目录又有准备/提交/参考/重试上限；`ApplyRetryCap` 放在生成运行时（而非 task）导致 task 重试链反向依赖 CP（`bootstrap/task_lifecycle.go:35-41`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/creation_runtime.go:72-79`（`NewGenerationRuntime`，注入 `TaskPorts`、`cpstore.NewGeneration`、`ModelCatalogAdapter`、`cp.NewReferenceService`、`svc`、`core`、`workbench`）；`handler/workbench_ports.go` → `Host.CreationGeneration.CreateWorkbenchTask`；`bootstrap/task_core.go:80-82`（`SubmitResolved`）；`bootstrap/task_lifecycle.go:35-41`（`ApplyRetryCap`）；`drama/platform_task_adapter.go`（`SubmitResolved`）；`canvas/application/storyboard.go`（经 `cpapp.CreationQuoteFor` 不直接）。
- 下游：`store/generation.go`（`GenerationStore`）、`adapters/task_ports.go`（`TaskPreparer`/`GenerationCommitter`）、`application/model_catalog.go`、`references.go`、`secrets`、`generation/imageop`（经 operation）、`task`（`NormalizeInput`/`Fingerprint`）、`kernel`、`model`。
- 跨域边：`creationplatform → task`（指纹/准备/提交/重试上限）、`→ logicalmodel`（目录/价格签名）、`→ generation`（参数/操作）、`→ workbench`（端口）；`task → creationplatform`（`SubmitResolved` 回调、`ApplyRetryCap` 回调）。绿地：`ApplyRetryCap`→`task/retry`；目录→`logicalmodel`/`channeladmin`；`SubmitResolved`→退役；`ApplyRetryCap` 在 task 内部读 `task_idempotency`，不再反向依赖。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例（最严重）：`ApplyRetryCap` 三处 fail-open（记录缺失 / 未设上限 / 无 order）——旧重试链“查不到授权上限就按无上限”；且该函数是 task 重试的 `RetryHost` 回调，拆 CP 时若不先迁进 task 就会失去唯一上限来源（decommission §8.6）。
- 反例：`SubmissionFingerprint` 三套口径；`PlatformTaskRequestRaw` 与 `workbenchTaskRequest` 都做 `GenerationRequest→TaskRequest` 转换（职责重叠）；`load` 目录 + 重试上限 + 参考 hydrate 全塞一个运行时。
- 可复用：提交前 `protectPreparedTask`（secret 脱敏）；`configOptionValue` 保 `json.Number` 文本；`store.PlatformSubmissionForTask` 失败时区分“无记录”与“其他错误”的意识（只是用错哨兵）。
- 改动判据：`ApplyRetryCap` 的“有上限才允许重试、超限即拒”的意图正确；错在 fail-open 与寄存 CP。新仓 `retry` 应保留“上限存在、账单有效、金额≤上限”的正向条件，并把所有缺失情况归为拒绝。

## 5. 绿地重写落点（What if rewriting）

- 落点（按职责拆分）：
  - `ApplyRetryCap` → `capability/task/retry`（**已落**，fail-closed）；读取 `task_idempotency` 的 `max_charge_set/max_charge_microcredits` + `billing_order_id`；`billing.Order` 校验归属/状态；`requested > max` → `ErrChargeLimitExceeded`。
  - 目录 `ModelCatalogFor` → `capability/logicalmodel`（目录/分组/可见性）+ `channeladmin`（渠道/价格/并发）。
  - 参考 `LoadOwnedReadyResource`/`HydrateTaskMediaReferencesRaw` → `generation/reference` + `task` 预检（`assets` 端口）。
  - `PlatformTaskRequestRaw` 的参数映射 → `generation/submission` 或 `task/intake` 预检（GEN 的能力/规格校验）。
  - `SubmitResolved` → 退役（TSK-01/02）；`ProtectTaskSecretsRaw` → `task/intake` 的步骤 4。
- 保留：`protectPreparedTask` 的脱敏时机（预检后、提交前）；`json.Number` 保真；重试“上限+账单+金额”三重校验；超限不创建任务/不冻结。
- 最小测试：`ApplyRetryCap` 无记录→拒、`maxChargeSet=false`→拒、无账单→拒、账单已退款→拒、超限→拒、`amount==max`→允许；提交后输入不含明文凭据；发票/重试同键不重复扣。

## 6. 证据

- `backend/internal/creationplatform/application/generation_runtime.go:13-43` — 运行时字段与依赖检查。
- `backend/internal/creationplatform/application/generation_runtime.go:56-116` — 指纹、prepare/commit、脱敏。
- `backend/internal/creationplatform/application/generation_runtime.go:125-164` — 请求转换、参考 hydrate。
- `backend/internal/creationplatform/application/generation_runtime.go:166-186` — **`ApplyRetryCap` 三处 fail-open**。
- `backend/cmd/server/bootstrap/task_lifecycle.go:35-41` — task 重试链回调 CP。
- 圣经：`PR13 docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md` §8.6 修项 2；`PR13 docs/greenfield/04-slice2-w1bc-spec.md §2.1`（TSK-02 与 `ApplyRetryCap` fail-closed）。
- 新仓对照：`capability/task/retry/retry.go:43-71`。
