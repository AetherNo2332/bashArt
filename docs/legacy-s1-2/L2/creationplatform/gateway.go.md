# `gateway.go`

> 域：creationplatform · 角色：`Platform` 的 Submit/Quote/Models 实现 + GenerationGateway 端口 · 迁移判断：收敛合并 · 代码量：约 104 行

## 1. 角色（承担什么）

旧壳的“门面实现”：`Service.Submit/Quote/Models` 三个入口做身份、合同校验、application 归一、幂等查重，再委托 `GenerationGateway`（组合根实现）做真实的模型解析/计价/落库。它把对外合同与生成执行之间的边界钉在 `PrepareSubmission/QuoteFor/ModelCatalogFor` 三个方法上。

## 2. 业务逻辑（可验证的事实）

- ✅ `Submit`（`gateway.go:21-52`）：`RequireCaller`（空 UserID → unauthorized）→ `req.Validate()` → `NormalizeApplication` → `ExistingSubmission(user, application, key, fingerprint)` 查幂等：命中同内容直接回放（`Replayed=true`），异内容 `idempotency_conflict` → `generation == nil` → `CodeUnavailable`（未装配生成网关 fail closed）→ `PrepareSubmission` → 失败时 `replayAfterConflict` 再查一次幂等（**同键并发赢家可能已提交**；同内容回放，异内容返回冲突；无赢家才返回原错误）→ 用返回的 `taskID` 读快照 → 返回 `SubmitReceipt{Snapshot}`（`Replayed` 默认 false）。
- ✅ `Quote`（`:54-72`）：`RequireCaller` → 若 `IdempotencyKey` 为空临时填 `"quote"` → `Validate`（所以 quote 时幂等键可省）→ `NormalizeApplication` → 未装配 → `QuoteFor`。**报价不落库、不冻结、不派发**（`:54`）。
- ✅ `Models`（`:74-86`）：`RequireCaller` → 能力必须 `Valid`（否则 invalid_request）→ 未装配 → `ModelCatalogFor`；目录可见性按用户分组由生成网关决定。
- ✅ `Submit` 的幂等作用域在 CP 是 `(userID, application, idempotencyKey)`；判重先于生成/授权/计价（`:33-38`）——即**先查旧记录、不校验归属/价格即可回放**。回放返回的是原任务快照，不再校验 `Cost`/模型是否仍可用（指纹里含 `Cost`，若带新 `quoteHash` 则直接冲突）。
- ⚠️ **授权顺序**：`Service.Submit` 不调用 `TargetAuthorizer`，也不验证 `BusinessRef` 的归属；它只校验 `Caller.UserID` 非空与 `application` 在白名单。目标对象归属由调用方（`canvas` 等）或 task 的 `PrepareTask` 承担；这正是 decommission §8.4/§8.5 要求 `SubmitForPrincipal` 必须先 `TargetAuthorizer.Authorize`/铸 grant、再路由报价的原因。🛠️ **TSK-01 改判**：授权绝对先于 Preflight/报价（圣经 `04-slice2-w1bc-spec.md §2.1`）。
- ✅ `replayAfterConflict`（`:88-95`）/`derefReceipt`（`:97-102`）：并发失败后的回放语义；`var _ Platform = (*Service)(nil)` 编译期断言（`:104`）。
- ❓ 幂等冲突处理在 `Submit` 与 `SubmitResolved` 各有一份（`generation_runtime_rules.go:92-108,240-248`），`replayAfterConflict` 与 `replayConcurrentWinner` 逻辑近似但错误映射不同（一个原样返回 cause，一个 `PlatformError(cause)`）；两套回补容易漂移。🛠️ 随 TSK-02 归一。

## 3. 连接（谁用它 / 它用什么）

- 上游：`handler/creation_platform.go`（`/api/platform/v1/generations`、`/quotes`、`/models`）；`cmd/server/bootstrap/creation_runtime.go:33-36` 构造 `cp.Service` 并把 `gen` 注入 `generationSlot`。
- 下游：`ports.go` 的 `SubmissionStore`/`TaskStore`/`TaskControl`/`AccountStore`；`generation` 端口 `PrepareSubmission/QuoteFor/ModelCatalogFor`（`:12-19`），组合根由 `Application.CreateWorkbenchTask`/`GenerationRuntime` 满足。
- 跨域边：`creationplatform → task`（Prepare/Commit 与绑定/幂等记录）、`→ logicalmodel/billing`（经 gateway）、`→ workbench`（经 `GenerationRuntime.SubmitResolved` 并非本文件）。绿地：`Submit` → `task/intake.SubmitForPrincipal`；`Quote` → `task.QuoteTask`；`Models` → `logicalmodel` 目录 + `channeladmin`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 做对：提交/报价/目录三个入口共用校验与幂等回放；“未装配 fail closed”；并发冲突后按指纹回放赢家；`Quote` 不冻结不落库。
- 问题：`Submit` 把“幂等查重”放在授权/计价之前，且回放直接返回快照——与 TSK-01 “先授权”顺序冲突；`BusinessRef` 只做字符串标签却作为幂等键的一部分（`application`），业务归属不是授权凭证这一点在注释里承认，但没有对应授权步骤。
- 问题：错误映射两套（`replayAfterConflict` vs `replayConcurrentWinner`）；回放与快照读又走 `GenerationGateway` 之外的 `Service.snapshot`，职责在 `Service`/`GenerationRuntime` 间来回穿。
- 问题：`Submit` 之后还要再读一次快照（`:47`），而 `SubmitResolved` 返回任务行 + `replayed`，两条提交路径返回形状不同。

## 5. 绿地重写落点（What if rewriting）

- 落点：本文件删除。三入口分别落到 `capability/task/intake`（`SubmitForPrincipal`，TSK-01）、`capability/task` 的 `QuoteTask`（TSK-05）、`capability/logicalmodel`（模型目录）。
- 保留：空身份拒绝、合同校验、幂等命中同内容回放/异内容冲突、未装配 fail closed、并发冲突后回放赢家。
- 改变：授权先于 Preflight（TSK-01 顺序：validatePrincipal → authorize/grant → preflight（generation+logicalmodel+billing）→ protect secrets → 单事务 commit → Wake）；幂等键归 `task_idempotency` 唯一表；返回 `api.Handle{TaskID,OrderID,Status,Replayed}`，快照另走 `Snapshot`（TSK-04）。
- 最小测试：未授权目标在路由/报价前被拒（可用 Quoter 调用计数验证）；并发同键同内容只建一个任务；同键异指纹 `ErrFingerprintMismatch`；`/platform/v1` 路由不存在（404）。

## 6. 证据

- `backend/internal/creationplatform/gateway.go:12-19` — `GenerationGateway` 三方法。
- `backend/internal/creationplatform/gateway.go:21-52` — Submit 的校验/幂等/回放顺序。
- `backend/internal/creationplatform/gateway.go:54-86` — Quote（不落库、默认 key）与 Models。
- `backend/internal/creationplatform/gateway.go:88-102` — 并发回补。
- 圣经：`PR13 docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md` §3.1 TSK-01、§8.5；`PR13 docs/greenfield/04-slice2-w1bc-spec.md` §2.1。
