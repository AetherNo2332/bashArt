# `store/generation.go`

> 域：creationplatform · 角色：`GenerationStore` 读适配（价格签名 / 任务行 / 提交记录） · 迁移判断：收敛合并 · 代码量：约 34 行

## 1. 角色（承担什么）

为 CP 的生成运行时提供 3 个走仓储的读口：`PlatformPriceSignature`、`TaskForUser`、`PlatformSubmissionForTask`。其中 `PlatformSubmissionForTask` 服务于 `ApplyRetryCap`，是“重试上限能从提交记录读回来”的唯一入口。

## 2. 业务逻辑（可验证的事实）

- ✅ `GenerationStore` 接口（`application/generation_contract.go:16-20`）的三方法在此实现（`store/generation.go:20-33`）：
  - `PlatformPriceSignature(task, channelID, modelKey)` → `repo.PlatformPriceSignature`（`:20-22`）：逻辑模型对整模型签名，系统渠道走 `CreationPriceSignature`（`repository/creation_platform.go:92-141`）。
  - `TaskForUser(userID,id)` → `repo.TaskForUser`（`:24-26`）。
  - `PlatformSubmissionForTask(user, id)` → 仓储查 `(user_id, task_id)`；`gorm.ErrRecordNotFound` **映射成 `cp.ErrReferenceNotFound`**（`:28-34`）。这个“查不到提交记录”的哨兵正是 `ApplyRetryCap` 里被误当“无上限”的依据（`generation_runtime.go:170-173`）。
- ⚠️ 这三个读口的语义都合理，但 `PlatformSubmissionForTask` 返回的是旧提交记录（`model.PlatformSubmission`），而不是新仓的 `task_idempotency` 行；`ApplyRetryCap` 读它取 `MaxChargeSet/MaxChargeMicrocredits`（`generation_runtime.go:170-184`）。TSK-02 要求重试上限随提交记录并入 `task_idempotency` 的 `max_charge_set/max_charge_microcredits`（圣经 `04-slice2-w1bc-spec.md §2.1`），绿地的 `task/retry` 改为从 `task_idempotency` 读，并在缺记录/未设上限/无有效账单时 **fail-closed**（新仓 `capability/task/retry` 已实现）。
- ❓ 映射成 `ErrReferenceNotFound` 是误用：这是“提交记录不存在”，却复用了参考素材的错误名，导致 `ApplyRetryCap` 用一个“参考资源错误”做分支（`generation_runtime.go:171`）。绿地应以 `ErrRetryCapUnavailable` / “记录缺失”语义单独表达。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/creation_runtime.go:73`（`NewGenerationRuntime` 的 `Store`）；`GenerationRuntime` 的 `ApplyRetryCap`（`generation_runtime.go:166-186`）、`quoteFor`（`generation_runtime_rules.go:186-198`）、`replayedTask`（`:112-121`）。
- 下游：`repository.Repository`（`PlatformPriceSignature`/`TaskForUser`/`PlatformSubmissionForTask`）；`creationplatform` 与 `creationplatform/application`。
- 跨域边：`creationplatform → repository`（价格签名计算、任务行、提交记录）；绿地里价格签名归 `logicalmodel`/`billing`，任务行归 `task/store`，幂等记录归 `task/store`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：把“重试上限”存在 CP 的 `PlatformSubmission` 上，而 `TaskIdempotency` 另存一套（CPF-01 授权上限双存储）；重试链为了读上限必须反向调 CP（`taskadapters/lifecycle` → `ApplyRetryCap`）→ CP 拆掉后重试失去唯一上限来源（decommission §8.6 修项 2）。
- 反例：用 `ErrReferenceNotFound` 表达“提交记录不存在”，是哨兵误用；
- 可复用：价格签名“整逻辑模型而非单线路”的语义（避免同价多线路误判过期，`repository/creation_platform.go:92-94`）；`TaskForUser` 的 user 维度约束；重试上限读取必须按 `(user, task)` 查。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/task/retry`（`ApplyRetryCap` 读 `task_idempotency`：`max_charge_set/max_charge_microcredits` + `billing_order_id`；缺任一 → `ErrRetryCapUnavailable`，`capability/task/retry/retry.go:43-71`）；`capability/task/store`（按 user 读任务）；`capability/logicalmodel` + `billing`（价格签名/报价档）。
- 保留：重试上限来自提交时授权（不再“无上限”）；价格签名覆盖同价多线路；读任务必须按 user。
- 改变：缺失/未授权上限/无账单/账单归属不符/已退款 一律 fail-closed（新仓 `retry.go` 已按此实现）；不再有 `ErrReferenceNotFound` 的误用。
- 最小测试：无 `task_idempotency` 行 → `ErrRetryCapUnavailable`；`max_charge_set=false` → 拒；`order=` nil → 拒；报价 > 上限 → `ErrChargeLimitExceeded`；`amount == max` 允许。

## 6. 证据

- `backend/internal/creationplatform/store/generation.go:13-34` — 三个读口与 not-found 映射。
- `backend/internal/creationplatform/application/generation_contract.go:16-20` — `GenerationStore` 接口。
- `backend/internal/creationplatform/application/generation_runtime.go:166-186` — `ApplyRetryCap`（旧 fail-open）。
- `backend/cmd/server/bootstrap/task_lifecycle.go:35-41` — task 重试链回调 CP `ApplyRetryCap`。
- 新仓对照：`capability/task/retry/retry.go:43-71`（fail-closed 实现）。
