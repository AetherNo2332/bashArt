# `application/application_legacy_2.go`

> 域：creationplatform · 角色：提交项准备/刷新报价/批准/执行（CreationRun 的 “报价→确认→执行” 主链） · 迁移判断：明确退役 · 代码量：约 380 行

## 1. 角色（承担什么）

CreationRun 最核心的三段事务流程：`prepareCreationSubmission`（为已批准方案的某个节点/执行项生成不可变“提交项”与报价）、`refreshCreationSubmission`（报价过期/改价时生成 `requote:<oldID>` 后继并撤销旧项）、`approveCreationSubmissions`（批量批准 1..20 项并复验价格）、`executeCreationSubmission`（批准项提交为真实任务，一次且仅一次）。所有写都在 `MutateCreationRun` 事务 + `locker` 内。

## 2. 业务逻辑（可验证的事实）

**范围校验** `validateCreationSubmissionScope(run, version, req)`（`:11-44`）：
- `run.Status ∈ {paused,cancelled,completed}` → 409 “请先恢复创作任务”；
- `req.Type ∈ {canvas_text,text}`（规划/文本任务）：`ProjectID` 非空时必须等于 `run.CanvasID`，否则不匹配；
- 媒体任务：`run.CanvasID != ""` 且 `req.ProjectID == run.CanvasID`，否则 409 “媒体任务必须提交到当前创作画布”；且必须 `ApprovedAt != nil`、`version == ApprovedProposalVersion`、`ApprovedProposalHash != ""`，否则 409 “请先确认当前方案”；
- 从 `ApprovedOperationsJSON` 找 `op.ID == nodeID`（nodeID 取 `Input["nodeId"]`，否则 `Input["metadata"]["nodeId"]`）且 `Type ∈ {add_node,update_node}` 的 op → `validateApprovedCreationIntent(op, req)`（`submission_scope.go`）；找不到 → 409 “任务节点不在已批准方案范围内”。

**准备** `prepareCreationSubmission`（`:45-98`）：
- `ItemKey` 必须非空且 `len<=160`（400 “缺少稳定执行项键”）；`ItemKey` 以 `requote:` 开头 → 400（保留给刷新接口）；
- 读 run → `validateCreationGuard` → `validateCreationSubmissionScope`；
- `buildCreationSubmission`：请求 JSON 归一（`Marshal→Unmarshal` 隔离可变 map）→ `prepareCreationTask` → **报价有效期 `now+5min`** → `CreationSubmission{ItemKey, ProposalVersion, ProposalHash=run.ApprovedProposalHash, RequestJSON, RequestHash=creationHash(normalized), QuoteJSON, PriceSignature, ExpiresAt}`；
- 在锁+事务内：再次 guard/scope；若已存在同 `ItemKey` 项：`RequestHash` 与 `ProposalVersion` 都相同 → 返回旧项（幂等）；任一不同 → `ErrCreationConflict`（409）；否则 `ValidateCreationStorage(false, len(RequestJSON)+len(QuoteJSON)+len(PriceSignature))` → 保存。
- → 同 `ItemKey` 同内容重投回放；改内容冲突；不同版本冲突。

**刷新报价** `refreshCreationSubmission`（`:122-213`）：
- 读 run → guard → 读旧 submission；`old.TaskID != nil` → 409 “任务已提交…不需要刷新报价”；
- 后继键 `requote:<old.ID>`；若已存在直接返回（幂等）；
- `old.RevokedAt != nil` → 409 “原方案已撤销…”；
- 反解 `old.RequestJSON`；用 `old.ProposalVersion` 做 scope 校验；`old.ProposalVersion>0 && old.ProposalHash != run.ApprovedProposalHash` → 409；重新 `buildCreationSubmission`（新 5 分钟报价）；
- 锁+事务内：再 guard；重读 fresh；`fresh.TaskID != nil` → 409；后继已存在 → 返回；`fresh.RevokedAt != nil` → 409；用 `fresh.ProposalVersion` 复核 scope；proposal version/hash 复核；存储增量校验；**`fresh.RevokedAt = now` 撤销旧项并保存旧项，再保存新项**（旧报价/批准保持不可变）。
- → 刷新是“撤销旧项 + 新建后继”，不是改旧项；旧项若已被提交或撤销则拒。

**批准** `approveCreationSubmissions`（`:215-275`）：
- `SubmissionIDs` 数量必须在 1..20（400 “请选择 1 到 20 项生成任务”）；
- 事务外先逐项 `prepareCreationTask` 重算当前价并比对 `creationQuoteFor(...).QuoteHash` 与存储的 `QuoteHash` 一致，否则 409 “报价已变化，请重新准备并确认”；
- 事务内：guard（`run.Revision` 必须等于请求 guard？注意 `validateCreationGuard` 只校验 owner/epoch/lease，**不校验 `req.Revision`**）→ 逐项：读 item；`RevokedAt != nil || !ExpiresAt.After(now)` → 409 “报价已过期或撤销”；scope；proposal hash；`checkCreationPriceSignature`（重算 `repo.CreationPriceSignature` 与 item.PriceSignature 比对，409 “模型或价格配置已更新，请重新确认”）；若 `ApprovedAt == nil` 设 `now` 并保存（已批准不重复写）；收集输出；返回 `{"submissions":[...]}`。
- 注意：批准**不递增 run.Revision**、不校验存储增量（只写 `ApprovedAt` 小字段）；`approve` 的请求参数带 `SubmissionIDs` 且走 `ApprovedProposalVersion` 约束。

**执行** `executeCreationSubmission`（`:289-380`）：
- 读 run → guard → 读 item；**若 `item.TaskID != nil` → 直接返回该任务（`TaskForUser`），不再创建**（幂等）；
- 反解请求 → scope 校验 → `prepareCreationTask`（重算）→ 报价 hash 比对（409 “报价已变化，请重新确认”）；
- `protectTaskSecrets(input)` 后写回 `task.InputJSON`；`task.CreationSubmissionID = &item.ID`；有 order 则 `task.BillingOrderID = order.ID`；
- `policy.RuntimePolicy()`；锁+事务内：再 guard；重读 fresh；**若 fresh.TaskID != nil 返回已存在的任务**；
- `fresh.ApprovedAt == nil || fresh.RevokedAt != nil || !fresh.ExpiresAt.After(now)` → 409 “任务尚未批准或报价已过期”；
- scope；proposal hash；`checkCreationPriceSignature(repo, task, signature)`；`repo.CommitCreationTask(task, order, policy)`（`store/creation_store.go:204-217`：`ValidateTaskQuota` + `CreateTaskWithCreditReservation/ActiveLimit`）；`fresh.TaskID = &task.ID`；保存 fresh。
- → **执行一次且仅一次**由“事务内 `TaskID` 指针检查 + 同一 `MutateCreationRun` 事务”保证；`TaskID` 在 `CreationSubmission` 上有唯一索引（`models_creation.go:29` 的 `TaskID *string ... uniqueIndex`）。

- ✅ `checkCreationPriceSignature(repo, task, want)`（`:276-288`）：反解 `task.InputJSON` 的 `config.channelId/model` → `repo.CreationPriceSignature(task, channelId, model)` → 与 want 比对，不一致 409 “模型或价格配置已更新，请重新确认”。
- ⚠️ 批准/执行前的“重算报价”依赖 `prepareCreationTask` 重新跑 `PrepareCreationTask`（不落库），说明“报价 = 预测的一次 Prepare”，任何路由/价格变化都通过 `CreationPriceSignature` 或 `QuoteHash` 拒绝；但**两次 Prepare 可能选到不同路线**（`PlatformPriceSignature` 为整逻辑模型签名，旧 5m 报价 hash 里用的是单次 `CreationPriceSignature` 而非 `PlatformPriceSignature`）。❓ 需确认旧系统渠道/逻辑模型下报价稳定性。

## 3. 连接（谁用它 / 它用什么）

- 上游：`application_api.go`（Prepare/Refresh/Approve/Execute 入口）；`application_legacy_1.go`（`prepareCreationTask`/`creationQuoteFor`/`creationHash`）；`submission_scope.go`（`validateApprovedCreationIntent`）；`run_actions.go`（`approveCreationProposal` 与 submission 批准独立）。
- 下游：`RunStore/RunTx`（`store/creation_store.go`：`CreationSubmission*`、`SaveCreationSubmission`、`RevokeCreationSubmissions`、`ValidateCreationStorage`、`CommitCreationTask`、`CreationPriceSignature`、`TaskForUser`）；`TaskPreparer`（`adapters/task_ports.go` → `taskapp.Runtime.PrepareTask`）；`secrets.ProtectTaskSecretsRaw`；`policy.RuntimePolicy`。
- 跨域边：`creationplatform → task`（Prepare/CreationTask/CommitCreationTask 两套落库）、`→ billing`（订单/价格签名）、`→ logicalmodel`（路由/价格）、`→ model`（任务/提交项）。绿地：整个“报价→批准→执行”链退役；`QuoteTask`（TSK-05）保留“先报价”、`SubmitForPrincipal`（TSK-01）保留“授权后提交”，批准/会话状态归 Agent SDK 2.0。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用（业务精度）：① 5 分钟报价 + 批准/执行前重算，价格变化即拒；② 同 `ItemKey` 同内容回放、改内容冲突；③ `requote:<oldID>` 后继 + 撤销旧项而不改旧项；④ 一次 1..20 项；⑤ 执行用 `TaskID` 指针 + 单事务做到恰好一次；⑥ `TaskID` 唯一索引；⑦ 提交前 secrets 脱敏 + `CreationSubmissionID` 回链。
- 反例：这段 380 行把“报价、审批、幂等、计费、存储配额、任务落库”全写在 CP 应用层，且每条都要在锁 + `MutateCreationRun` + 两次重读下手写一遍不变量；`locker` 只保进程内，真正并发安全靠 DB 唯一键与事务。绿地用 `SubmitForPrincipal` 的单事务 + `task_idempotency` 一张表替代。
- 反例：`CreationQuoteFor` 的 hash 含“本次随机选线的 amount/quantity/options”，而 `rules.go:79-81` 的注释明确“随机选线不能成为报价身份”；两套报价口径不一致（`BuildQuote` vs `creationQuoteFor`）。
- 反例：事务外重算价格 + 事务内再验签名的 TOCTOU 窗口由“读签名时 `clause.Locking{Strength:"SHARE"}`”（`repository/creation_platform.go:99`）缓解，但 CP 应用层并不知锁语义，依赖 repository 实现细节。
- 反例：批准接口“不递增 revision”，`validateCreationGuard` 也不校验 `req.Revision`，所以“批准时的会话 revision”并非 CAS；只有 `changeCreationRun` 的 save/proposal 才校验 `req.Revision == run.Revision`（`run_actions.go:49-50,67-69,124-125`）。语义不统一。

## 5. 绿地重写落点（What if rewriting）

- 落点：**整体退役**（`/api/creation-runs` 不建；CreationRun 由 Canvas 2.0 + Agent SDK 2.0 + `modules/critique` 取代）。
- 保留为对照/回归（交 `task` 与 Agent/Canvas 流程）：
  - `QuoteTask`（TSK-05）：先报价、不冻结、不落库；提交时带 `quoteHash`/价格签名，变更即 `quote_expired`/`conflict`；
  - `SubmitForPrincipal`（TSK-01）：同键同内容回放、异指纹冲突；`task_idempotency` 唯一表；一单一任务；
  - “一次 1..20 项”的批处理语义 → `modules/workbench` 的 batch（`1<=count<=20`、`(user,batch,index)` 唯一）或 Agent 的多步 run；
  - “先批准后执行” → Agent SDK 的审批闸门（`ApprovalLedger` / approval decision），不再用 `ApprovedProposalVersion + hash` 自建。
- 改变：不建 `CreationSubmission` 表/`/execute` 路由；价格签名/报价统一到 `billing.Quoter`（纯函数）+ `logicalmodel` 路由；配额用 `task` 准入，不再用 `ValidateCreationStorage` 的 canvas 桶。
- 最小测试（新流程类比）：报价后改价再提交被拒；重复执行同一项只建一个任务/只扣一次；同键异内容冲突；批准后撤销/重报价；并发 execute 只有一个成功。

## 6. 证据

- `backend/internal/creationplatform/application/application_legacy_2.go:11-44` — 提交项范围与媒体/画布/批准约束。
- `backend/internal/creationplatform/application/application_legacy_2.go:45-120` — prepare、5m 报价、同 ItemKey 幂等。
- `backend/internal/creationplatform/application/application_legacy_2.go:122-213` — requote 后继与撤销旧项。
- `backend/internal/creationplatform/application/application_legacy_2.go:215-288` — 批准 1..20 项、有效期/价格复核。
- `backend/internal/creationplatform/application/application_legacy_2.go:289-380` — execute 幂等与事务内落库。
- `backend/internal/model/models_creation.go:27-42` — `CreationSubmission` 列（ItemKey 唯一、TaskID 唯一、QuoteJSON、ProposalHash 等）。
- `backend/internal/creationplatform/store/creation_store.go:204-217` — `CommitCreationTask` 的第二套任务落库。
