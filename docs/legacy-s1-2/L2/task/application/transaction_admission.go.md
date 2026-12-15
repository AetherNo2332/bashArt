# `application/transaction_admission.go`

> 域：task · 角色：事务内任务准入提交（配额 + CreateAdmittedTask） · 迁移判断：收敛合并 · 代码量：约 31 行

## 1. 角色（承担什么）

给“已开启事务”的调用方用的准入提交：在同一事务里查用量、校验任务条数与增长、调用 `CreateAdmittedTask`；不自己开事务、不 wake（由调用方在提交后 wake）。

## 2. 业务逻辑（可验证的事实）

- ✅ `TransactionTaskStore`：`UserStorageUsage(string)` 与 `CreateAdmittedTask(task,order,activeLimit,effect,record)`（`application/transaction_admission.go:11-14`）。
- ✅ `CommitTransactionTask`：store 非 nil、task 非 nil；查 usage；`TaskCount >= p.Resource.TaskCount` → 拒绝“任务历史已达 N 条上限”；`validateGrowth(usage, len(Prompt)+len(InputJSON)+len(Error), p.Resource)`（TaskDataGB）；`CreateAdmittedTask(t,order,p.ActiveTaskLimit,effect,record)`（`:19-34`）。
- 约定：调用方持有存储锁与事务；本函数不打开外层事务、不在提交前 wake（`:16-18`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/storage_admission.go:109-122`（createWithinQuota）、Agent 事务路径（组合根）；下游：`TransactionTaskStore`→repository `CreateAdmittedTask`（应写入 order/task/PlatformSubmission/effect→binding）。跨域边：task → billing 预留（由 effect/record 携带）。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：把“配额校验 + 落库”放进调用方事务，wake 延后到提交后，避免“未提交先唤醒 worker”。问题：同一落库动作存在 `CommitTransactionTask`、`createWithinQuota`、顶层 `PersistAdmitted` 三份；`CreateAdmittedTask` 的 effect/record 仍把 billing 预留与 PlatformSubmission 交给 repo 适配层，事务边界实际在组合根而非 task `store`。绿地由 `task/store` 自己拥有 Submit 事务：Reserve（billing 端口）+ 插 tasks/binding/idempotency + outbox/wake；不让消费域持锁编排。

## 5. 绿地重写落点（What if rewriting）

并入 `capability/task/store` 的 `Submit(draft)`：事务内校验配额/活跃数/任务数据增长（增长可直接计入 summary/limit），写三表，返回 handle；Wake 由 intake 在提交成功后调用（失败不影响持久结果）。不再有“调用方持锁 + 调用 CommitTransactionTask”的协议。

## 6. 证据

`backend/internal/task/application/transaction_admission.go:11-34`；调用 `application/storage_admission.go:109-122`；TSK-01 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:100`。
