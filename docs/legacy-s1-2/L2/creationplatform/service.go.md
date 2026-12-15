# `service.go`

> 域：creationplatform · 角色：`Platform` 合同实现：快照读取、事件游标、动作门禁、额度汇总 · 迁移判断：收敛合并 · 代码量：约 236 行

## 1. 角色（承担什么）

`Service` 是 CP 的“读面/控制面门面”：`ExistingSubmission`（幂等回放）、`Task`（快照）、`Events`（游标分页 + 重同步）、`Cancel/Retry/RecoverMedia`（先按快照动作门禁再转发 `TaskControl`）、`Balance`/`BillingAggregate`。写/报价/目录在 `gateway.go`。它是 TSK-04 的“读面”和 TSK-05 之外的行动入口。

## 2. 业务逻辑（可验证的事实）

- ✅ 常量：`MaxEventPageLimit = 200`（单页上限，也是默认值）；`EventRetention = 7*24h`（事件保留 7 天，更早由后台清理）（`service.go:10-15`）。
- ✅ `Service` 仅 6 个端口：`submissions/tasks/events/control/accounts/generation`；`NewService` 装配，`GenerationGateway` 缺失时 Submit/Quote/Models fail closed（`:17-31`）。
- ✅ `ExistingSubmission(user, application, key, fingerprint)`（`:33-51`）：`SubmissionByKey` 查不到 → `nil,nil` 继续创建；指纹不同 → `idempotency_conflict`；相同 → 读原任务快照，返回 `SubmitReceipt{Snapshot, Replayed:true}`。
- ✅ `Task`（`:53-59`）：`RequireCaller` → `snapshot(normalize(taskID))`；**只有经平台提交且属于调用者的任务可读**，其余一律 `not_found`（`:53`、`:61-68`）。
- ✅ `snapshot` 的读取顺序（`:61-93`）：先 `SubmissionForTask(user, taskID)`（不存在 → not_found）→ **先读 `Revision` 再读 `FactsForUser`**（注释：状态只会比 revision 新不会更旧；反过来会把旧状态配新 revision，让续读永久错过终态，`:69-70`）→ 读任务事实（`FactsForUser` 再按 user 过滤，找不到 → not_found）→ 有 `BillingOrderID` 才读订单（`BillingOrder` 不存在时 `order=nil`，不报错）→ `SnapshotFor`。→ **TSK-04 的快照语义**：归属校验、revision 先于状态、订单缺失可容忍（`BillingSummaryFor` 会输出 free/still reserved 等）。
- ✅ `Events`（`:95-141`）：
  - `parseCursor`：空 → 0；非整数或负数 → `invalid_request`（`:147-157`）。
  - scope：给了 `taskID` 就用任务；否则必须能 `NormalizeApplication`（未登记 → `invalid_request` "按任务或 application 读取事件"），并带 `projectID`（`:104-110`）。
  - `Limit <=0` 或 `>200` → 200（`:111-113`）。
  - 读 `Watermarks` 得 `current, prunedBefore`；**`after < prunedBefore` → `resyncPage(current)`**（空事件、`NextCursor=current`、`ResyncRequired=true`）——包括从头（0）读，因为中间事件可能已删（`:114-122`）。
  - 读事件后再看一次水位；若清理发生在两次读取之间、`after < prunedBefore` 也返回 resync（`:127-134`）。
  - 正常分页：`Events` 按 position 升序（repository），`NextCursor` 初始 `after`、逐行更新为 `row.Position`；`TaskEventFor(row)`（`:135-140`）。
  - `resyncPage`（`:143-145`）：`Events: []`、`NextCursor=strconv(current)`、`ResyncRequired: true`。
- ✅ 动作入口（`:159-216`）：
  - `Cancel/Retry/RecoverMedia` 统一走 `runAction`：`RequireCaller` → 取快照 → `snapshot.Allows(action)` 不通过则 `action_not_allowed`（**特例**：`retry` 且账单 `pending_review` → `billing_pending_review`）→ 调 `TaskControl`（Cancel/Retry/RecoverMedia）→ 再读一次快照返回。
  - `Retry` 与 `RecoverMedia` 成功后调 `WakeDispatcher()`；`Cancel` 不调（`:197-215`）。
  - `applyAction` 未知 action → `action_not_allowed`（`:213-214`）。
- ✅ `Balance`（`:218-224`）：`RequireCaller` → `accounts.Balance(userID)`（可用/冻结微积分）。
- ✅ `BillingAggregate`（`:226-236`）：`RequireCaller` → `NormalizeApplication`（未登记 → invalid_request）→ `accounts.BillingAggregate(userID, app, trim(projectID))`。
- ⚠️ 动作门禁是“先读后做”的乐观检查：快照与执行之间状态会变，最终校验在 `TaskControl`（`ports.go:58-59` 也这么写）；这不是错误，但意味着 `Allows` 是 UX 提示，不是并发安全保证。
- ❓ 事件流（`Events` + `platform_task_events` 触发器 + 7d 保留 + 水位/重同步）在绿地没有明确落点：新仓 `capability/task` 当前没有事件/游标面（`api.TaskSnapshot` 无 revision，`view` 无 Events）。是否被 SSE/Agent SDK 取代或需在 `task` 补回，见 L1 §8。

## 3. 连接（谁用它 / 它用什么）

- 上游：`gateway.go`（同 `Service` 的 Submit/Quote/Models）；`handler/creation_platform.go:100-155` 调 `Task/Events/Cancel/Retry/RecoverMedia/Balance/BillingAggregate`；`cmd/server/bootstrap/creation_runtime.go:33-36` 组装。
- 下游：`ports.go` 的 5 个读/控制端口 + `gateway.go` 的 `GenerationGateway`；`facts.go`（`SnapshotFor`/`TaskEventFor`/`Action`）；`errors.go`。
- 跨域边：`task`（任务/控制/事件）、`billing`（余额/订单/汇总）、`assets`（资源引用）、`repository`（经 `store`）。绿地：`Task`→`task.Snapshot`；`Cancel/Retry/RecoverMedia`→`task` 控制面；`Balance/BillingAggregate`→`billing` 读面；`Events`→❓；`Submit`→`task.SubmitForPrincipal`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 做对：读面“先归属后读、revision 先读”的并发一致性说明；事件游标两次水位校验 + resync 语义；动作先门禁后控制、控制面仍最终校验；`Retry/RecoverMedia` 后才 Wake。
- 问题：读、控制、事件、账户都塞在一个 `Service`（并靠 `GenerationGateway` 反向补写），单一 `Platform` 接口让每个消费者都依赖全部能力；绿地已拆成 `task/api.ControlPlane`（4 方法）+ 各域读面。
- 问题：`Events` 的“事件流 + 游标 + resync + 7d 保留”是整套产品面（`/platform/v1/events`），但新仓没有任何对应裁决/落点——这正是“删壳”时容易把能力一起删掉的典型；需要在 L1 明确列 ❓ 交主控裁决，而不是默不作声地丢。
- 问题：`Cancel` 不允许已提交上游的任务取消（`ActionsFor` 不给 cancel），但路由仍可达；最终由 `TaskControl` 的状态机裁决。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/task`（`view.Snapshot` 取代 `Task`/`snapshot`；`retry.ApplyRetryCap` + control 面取代 `runAction` 的 retry；`intake.SubmitForPrincipal` 取代 `Submit`）；`capability/billing`（balance/aggregate 读面）；`Events` 待定。
- 保留：`not_found` 不泄露存在性；先归属后读；revision 先于事实；`Limit` 上限 200；`after < prunedBefore → resync`；先门禁后控制、控制面最终校验；`retry` 在 `pending_review` 时返回可识别错误（`billing_pending_review`）。
- 改变：不再有 `Platform` 融合接口；`Balance`/`BillingAggregate` 由 billing 自己的 `api` 提供；事件若保留，应由 `task` 拥有（`task_events` 表/游标），不再搭在 CP 壳上。
- 最小测试：越权 task → not_found；`Limit=201→200`、`Limit=0→200`；`after=0` 且已有清理 → `ResyncRequired=true`、`NextCursor=current`；读后清理越界 → resync；`retry` on `pending_review` → 不允许；`retry` 成功后 Wake 被调用；`cancel` 不 Wake。

## 6. 证据

- `backend/internal/creationplatform/service.go:10-31` — 常量与 `Service` 端口。
- `backend/internal/creationplatform/service.go:33-93` — 幂等回放、`Task`/`snapshot` 与读取顺序。
- `backend/internal/creationplatform/service.go:95-157` — 事件游标、水位与 resync。
- `backend/internal/creationplatform/service.go:159-236` — 动作门禁与转发、余额/汇总。
- `backend/internal/creationplatform/facts.go:145-166` — `ActionsFor`（`runAction` 的门禁来源）。
- 新仓对照：`capability/task/api/contract.go:137-160`（无事件/revision）、`capability/task/view/view.go:43-92`（无 Events）。
