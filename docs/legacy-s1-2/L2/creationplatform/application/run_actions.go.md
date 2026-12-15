# `application/run_actions.go`

> 域：creationplatform · 角色：CreationRun 会话动作（claim/heartbeat/release/save/proposal-approve/proposal-invalidate）与 45s 租约 · 迁移判断：明确退役 · 代码量：约 135 行

## 1. 角色（承担什么）

`applyCreationRunAction` 是 CreationRun 的状态机动作分发：`claim` 夺取执行权（epoch+1，45s lease）、`heartbeat` 续租、`release` 释放、`save` 保存会话状态、`proposal-approve` 批准方案（hash/基线/撤销旧提交项）、`proposal-invalidate` 撤销批准。它由 `application_legacy_1.go:196-223` 的 `changeCreationRun` 在事务内调用。

## 2. 业务逻辑（可验证的事实）

- ✅ `applyCreationRunAction(repo, userID, id, run, action, req, now)`（`:13-37`）：`claim` **先于 guard**（`:14-16`，因为旧执行者可能已过期/换人）；其余动作必须先 `validateCreationGuard`（`:17-19`）。注释：终态动作/精确重放故意跳过 revision 与存储计量（`:11-12`）。
- ✅ `claimCreationRun`（`:38-47`）：`req.Owner` 非空且 `len<=120`；`req.ExpectedEpoch == run.ExecutionEpoch`（否则 409 “执行代次已变化”）；`run.ExecutionEpoch++`；`run.ExecutionOwner = req.Owner`；`LeaseExpiresAt = now+45s`。
  - ⚠️ **不检查旧租约是否已过期**：只要 `ExpectedEpoch` 等于当前 epoch，第二个客户端即可递增 epoch 抢占（旧 owner 的 guard 会因 epoch 不符失败）。是否能抢占取决于调用方是否知道当前 epoch（`getCreationRun` 会返回 `executionEpoch`）。这是“协作式接管”，不是严格互斥；多实例下也无 DB 条件更新（`MutateCreationRun` 事务内写）。❓ 是否允许“当前持有者未过期也被接管”未文档化。
- ✅ `heartbeat`（`:21-24`）：`LeaseExpiresAt = now+45s`；返回 `{leaseExpiresAt}`。
- ✅ `release`（`:25-27`）：`LeaseExpiresAt = nil`；返回 `{released:true}`。
- ✅ `saveCreationRun`（`:48-65`）：`req.Revision == run.Revision` 否则 `ErrCreationConflict`（409）；`validateCreationJSON(req.State)`；`req.Status` 必须在白名单 `idle|running|waiting_answer|waiting_proposal|waiting_canvas|waiting_payment|waiting_task|paused|completed|cancelled` 且非空（400 “创作状态无效”）；`run.Status == "cancelled" && req.Status != "cancelled"` → 409 “已取消会话不能继续执行”；写 `StateJSON` 与 `Status`。
- ✅ `approveCreationProposal`（`:66-103`）：`req.Revision == run.Revision && req.ProposalVersion > 0` 否则 `ErrCreationConflict`；`validateCreationOps`；`validateCreationJSON(req.Proposal)`；`validateProposalResources`（`:104-122`：每个 op 的 `Metadata["storageKey"]` 非空时必须 `resource:` 前缀 + 归属当前用户 + `ready`，否则 400）；`hash = creationHash([req.Proposal, req.Ops])`；
  - 若 `req.ProposalVersion <= run.ApprovedProposalVersion`：**精确重放**（同版本且同 hash）→ 返回 terminal=true + run 输出（不递增 revision/不写存储/不重算基线）；否则 `ErrCreationConflict`；
  - `repo.RevokeCreationSubmissions(id)`（撤销该会话全部提交项）；写 `ApprovedOperationsJSON`、`ApprovedProposalVersion`、`ApprovedProposalHash`、`ApprovedAt=now`；清 `ApprovedCanvasJSON`；若 `run.CanvasID != ""` → `creationApprovalBaselineForCanvas` 计算基线写入 `ApprovedCanvasJSON`（`application_projection.go:16-22`）。
- ✅ `invalidateCreationProposal`（`:123-135`）：`req.Revision == run.Revision` 否则 conflict；`RevokeCreationSubmissions(id)`；清空 `ApprovedAt/ApprovedProposalHash/ApprovedOperationsJSON/ApprovedCanvasJSON`。
- ⚠️ 提案批准是一个大动作：撤销所有提交项 + 重算基线 + 清空画布基线；若基线计算失败（节点不存在等）整事务回滚（`MutateCreationRun` 事务）。`approveCreationProposal` 返回 `terminal=true` 时 revision 不递增，意味着精确重放也不递增，保证幂等。
- ⚠️ `validateProposalResources` 只看 `op.Metadata["storageKey"]`（不看 `op.Patch["metadata"]["storageKey"]`）——若资源通过 `update_node` 的 patch 传入就不校验。❓ 可能是漏洞/未覆盖路径。
- ⚠️ 45s 租约 `time.Now()` 多次直接取（非注入时钟），不好测；心跳续租与 claim/guard 都在同一 `locker` 下。

## 3. 连接（谁用它 / 它用什么）

- 上游：`application_legacy_1.go:196-223` `changeCreationRun`（`save`/`proposal-approve`/`proposal-invalidate` 会加锁）；`application_api.go:19-32` `ChangeCreationRun(userID,id,action,req)`。
- 下游：`RunTx`（`RevokeCreationSubmissions`）、`creationApprovalBaselineForCanvas`、`creationHash`、`kernel`、`model`、`json/time`。
- 跨域边：`creationplatform → canvas`（`storageKey`/`resource:` 资源校验 + 批准基线 + 画布）；`→ assets`（资源归属/就绪）。绿地：会话状态机/审批/租约归 Agent SDK 2.0（`RunGrant`、`RunLease`、`ApprovalLedger`）；画布归属校验/`outputs` 归 Canvas 2.0。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：`ExpectedEpoch` 乐观并发；`Revision` CAS；`claim` 递增 epoch；`heartbeat` 45s 续租；`release`；提案精确重放；批准新版本撤销全部旧提交项；`cancelled` 不可恢复为其它状态；状态白名单。
- 反例：`claim` 不校验租约过期 → 任何人都能“抢走”执行权（只要拿到当前 epoch）；作为“协作式单写者”可以，作为互斥/安全控制不够。新仓 Agent SDK 的 `RunLease` 有 HMAC 与过期时间，应以此为鉴。
- 反例：状态白名单用字符串拼接匹配（`strings.Contains("|idle|...|", "|"+status+"|")`，`:55`），魔法字符串列表；`ApprovedAt`/`ApprovedProposalVersion`/`ApprovedCanvasJSON` 多字段需保持同步，无状态机约束；`validateProposalResources` 只看 op.Metadata 不看 Patch metadata。
- 反例：approve/invalidate 与 save 共用一个 `changeCreationRun` 锁，终态动作跳过 revision/存储计量，规则散在 `run_actions.go` + `legacy_1.go` + `legacy_2.go` 三处。
- 产品语义（值得对照 Agent SDK 审批）：提案版本/hash 固定、新版本撤销旧提交项、精确重放、45s 执行权、执行权 owner/epoch 与请求绑定——这些是“人在环路里批准 → 执行”的成熟流程精度；新仓由 Agent SDK 审批/`RunGrant` 承载，不迁 CP 实现。

## 5. 绿地重写落点（What if rewriting）

- 落点：**整体退役**（CreationRun 退役）。对应能力：Agent SDK 2.0 的会话/审批/租约（`docs/greenfield/02-slice4-agent-sdk-v2-alignment.md`、`03-slice4-boundary-decisions.md`；`ApprovalLedger`、`RunLease`、`RunGrant`）；Canvas 2.0 的写核（结构/引用 CAS、字段级 LWW）；`modules/critique` 的评图报告。
- 保留为回归点：epoch/revision CAS；heartbeat 续租 + 过期拒绝；精确重放不重复副作用；新版本撤销旧提交；`cancelled` 不可复活；资源引用必须 `resource:` 且 owned+ready。
- 改变：不新建 `creation_runs`/`creation_submissions` 表；租约/审批用新仓数据库级/共享存储实现（多实例）；状态机枚举进 `api` 常量；资源校验在 `assets`/`canvas` 端口。
- 最小测试（新流程）：并发 claim 只有一个 epoch 有效（或按设计可接管但旧持有者被 fence）；heartbeat 过期后写被拒；同版本同 hash 提案重放不重复撤销；新版本撤销旧提交；越权资源被拒。

## 6. 证据

- `backend/internal/creationplatform/application/run_actions.go:13-47` — 动作分发、claim/lease。
- `backend/internal/creationplatform/application/run_actions.go:48-65` — save 的状态与 revision 约束。
- `backend/internal/creationplatform/application/run_actions.go:66-122` — 提案批准、精确重放、资源校验。
- `backend/internal/creationplatform/application/run_actions.go:123-135` — 提案撤销。
- `backend/internal/creationplatform/application/application_legacy_1.go:95-100,196-223` — guard 与变更入口。
- 圣经：`PR13 docs/README.md §三`；`PR13 docs/greenfield/02-slice4-agent-sdk-v2-alignment.md`（Agent SDK 租约/审批）。
