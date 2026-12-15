# `store/platform_reads.go`

> 域：creationplatform · 角色：提交/任务/事件/账户/资源读端口适配（`*repository.Repository`） · 迁移判断：收敛合并 · 代码量：约 145 行

## 1. 角色（承担什么）

`ports.go` 五组读端口在旧仓储上的实现：`Submissions`（幂等记录）、`Tasks`（revision/任务事实/订单）、`Events`（事件/水位）、`Accounts`（余额/按业务汇总）、`Resources`（参考资源）。全部直接把 `*repository.Repository` 当读模型，是 TSK-04 读面的数据来源。

## 2. 业务逻辑（可验证的事实）

- ✅ `Submissions`（`:13-40`）：`SubmissionForTask(userID,taskID)` → `repo.PlatformSubmissionForTask`（按 user+task）；`SubmissionByKey(userID,application,key)` → `repo.PlatformSubmissionByKey`；`gorm.ErrRecordNotFound` → `(zero,false,nil)`（“不存在不是错误”，`ports.go:27`）。
- ✅ `Tasks`（`:42-73`）：
  - `Revision(taskID)` → `repo.PlatformTaskRevision`（该任务事件的最大 position；无事件 → 0，`repository/creation_platform_events.go:86-93`）。**不带 userID**，归属由调用方 `SubmissionForTask` 保证。
  - `FactsForUser(userID,taskID)` → `repo.TaskForUser`（按 user），notfound → `(zero,false,nil)`，再 `TaskFacts(*task)`。
  - `BillingOrder(orderID)` → `repo.BillingOrder`（不按 user），notfound → `(zero,false,nil)`，再 `BillingFacts`。订单归属由任务上的 `BillingOrderID` 保证；若任务行被串改可能跨用户读订单（❓ 依赖 `TaskForUser` 先校验）。
- ✅ `Events`（`:75-99`）：`Watermarks()` → `repo.PlatformEventWatermarks()`（`current`、`prunedBefore`）；`Events(scope)` → `repo.PlatformEvents(PlatformEventQuery{UserID,TaskID,Application,ProjectRef,After,Limit})`。仓储查询带 `user_id`（`repository/creation_platform_events.go:63`）→ 按用户隔离。
- ✅ `Accounts`（`:101-129`）：
  - `Balance(userID)` → `repo.CreditAccount(userID)` → 错误经 `cpapp.PlatformError`；映射 `AvailableMicrocredits`/`ReservedMicrocredits`。
  - `BillingAggregate(userID, application, projectID)` → `repo.PlatformBillingTotals`：以 `platform_submissions AS ps` JOIN `tasks t` LEFT JOIN `billing_orders bo ON bo.task_id=t.id`，条件 `ps.user_id=? AND ps.application=?`，projectID 非空再加 `ps.project_ref=?`；`TaskCount=COUNT(DISTINCT ps.id)`；`reserved = SUM(CASE WHEN bo.id=t.billing_order_id AND bo.status NOT IN (settled,refunded) THEN bo.amount ELSE 0)`；`charged = SUM(CASE WHEN bo.status=settled THEN bo.actual ELSE 0)`；`refunded = SUM(bo.refunded_amount)`；`pendingReviewCount = SUM(CASE WHEN bo.status=uncertain THEN 1 ELSE 0)`（`repository/creation_platform.go:46-74`）。
  - ⚠️ 汇总以 `platform_submissions` 为事实表：只有经 CP 提交的任务才被计入；task 自有路径（不经 CP）或画布直接 `InsertPlatformSubmission` 的任务口径不同（见 L1 §5）。`reserved` 不含 settled/refunded 的单；`refunded` 却对**所有** join 行求和（含未退款的 0）——按字段语义没问题，但“已退款的订单仍可能保留 amount”需与 `BillingSummaryFor` 的 `RefundedMicrocredits` 语义一致（旧 `BillingFacts.RefundedMicrocredits = order.RefundedAmountMicrocredits`）。❓ 用例未逐项断言。
- ✅ `Resources`（`:131-145`）：`ResourceForUser(userID,resourceID)` → `repo.ResourceForUser`；notfound → `cp.ErrReferenceNotFound`；其他错误原样。
- ✅ 所有读端口的 `PlatformError` 归一在 `Accounts` 上显式做，其他点直接 return（`Submissions`/`Tasks`/`Events` 不包）——错误分类不一致。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/creation_runtime.go:33-36`（`NewSubmissions/NewTasks/NewEvents/NewAccounts`）、`:74`（`NewResources`）；`service.go` 的 `ExistingSubmission/snapshot/Events/Balance/BillingAggregate`；`references.go` 的 `ReferenceService`。
- 下游：`repository`（`PlatformSubmissionForTask/ByKey`、`PlatformTaskRevision`、`TaskForUser`、`BillingOrder`、`PlatformEventWatermarks/Events`、`CreditAccount`、`PlatformBillingTotals`、`ResourceForUser`）、`model`；`store/facts.go`、`store/errors.go`。
- 跨域边：`creationplatform → repository`（读模型）、`→ model`、`→ billing`（订单/账户/汇总表）、`→ assets`（资源表）、`→ task`（tasks 表/事件）。绿地读面分散到：`capability/task/store`（任务/幂等/事件？）、`capability/billing/store`（订单/账户/汇总）、`capability/assets/store`（资源）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：读端口直接持有整个 `*repository.Repository`，跨 5 个域的表（platform_submissions、tasks、billing_orders、platform_task_events、resources、credit_accounts）在一个 store 文件里被读；所有权完全不清。`BillingOrder`/`Revision` 不按 user 过滤则把安全押在调用顺序上。
- 可复用：不存在不是 error 的 `(facts, found, err)` 约定；`BillingAggregate` 以业务归属汇总时把冻结/实收/退款/待核对分列——若绿地需要按 consumer/target 汇总费用，这个字段语义值得保留（表从 `platform_submissions` 改成 `task_idempotency` + `tasks`/`billing_orders`）。
- 问题：`PlatformBillingTotals` 依赖 `platform_submissions.application/project_ref`；TSK-02 删掉 CP 提交表后，等价汇总应基于 `tasks.application/business_ref` 或 `task_idempotency`，需要迁移口径（❓ 圣经未提账单汇总去处，列入 L1 §8）。
- 注意 `Resources` 映射 `ErrReferenceNotFound` 是合理用法（与 `store/generation.go` 的误用不同）。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/task/store`（任务行/幂等记录/事件若保留）、`capability/task/view`（事实 → 快照）、`capability/billing/store`（订单/余额/汇总）、`capability/assets/store`（资源）；统一经 `assembly` 注入窄端口，禁止跨域 repository。
- 保留：按用户过滤；`(found)` 分离；订单/任务 notfound 不外泄；汇总分列冻结/实收/退款/待核对。
- 改变：`BillingAggregate` 的业务归属维度改为 task 的 `application/business_ref`（或删除该读面，按旧引擎退役见 L1 §8）；`Revision`/`BillingOrder` 的查询也带 owner 条件；错误统一 `errclass` 映射。
- 最小测试：两用户互查任务/订单/资源 → notfound；余额仅返回本人；汇总的 reserved 不含 settled/refunded；按 application+project 过滤正确；资源 notfound → `ErrReferenceUnavailable`。

## 6. 证据

- `backend/internal/creationplatform/store/platform_reads.go:13-40` — 提交记录读。
- `backend/internal/creationplatform/store/platform_reads.go:42-73` — 任务/revision/订单读。
- `backend/internal/creationplatform/store/platform_reads.go:75-129` — 事件/余额/汇总读。
- `backend/internal/creationplatform/store/platform_reads.go:131-145` — 资源读与 notfound 归一。
- `backend/internal/repository/creation_platform.go:46-74` — `PlatformBillingTotals` 的 SQL 口径。
- `backend/internal/repository/creation_platform_events.go:78-93` — 水位与 revision。
