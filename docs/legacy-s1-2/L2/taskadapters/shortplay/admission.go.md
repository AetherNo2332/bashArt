# `shortplay/admission.go`

> 域：taskadapters · 角色：shortplay 提交准入（先铸 grant→事务内写绑定，历史） · 迁移判断：明确退役 · 代码量：约 59 行

## 1. 角色（承担什么）

在 shortplay 消费域做提交前准入：`Admission.Submit` 先 `PrepareBinding`（取 Principal→`GrantTaskTarget`→返回写 binding 的事务内 effect），再调 `Host.CreateTaskWithCommit(userID, raw, 合并 effect)`，在同一任务创建事务里先写 `TaskControlBinding` 再执行短剧自己的 effect（`backend/internal/taskadapters/shortplay/admission.go:13-63`）。

## 2. 业务逻辑（可验证的事实——不迁入）

- ✅ `Host` 三方法：`TaskPrincipal(userID)`、`GrantTaskTarget(ctx, principal, TargetRef)`、`CreateTaskWithCommit(userID, raw, TaskCreatedEffect)`（`:14-18`）。
- ✅ `Submit`：Host 或 effect 为 nil→`errors.New("shortplay: task creation host is not configured")`；先 `PrepareBinding`；事务 effect 内 tx 为 nil 报错；先 `bindingEffect(tx, task)` 成功再 `effect(tx, task)`，任一失败整事务回滚（`:22-39`）。
- ✅ `PrepareBinding`：Host nil→错误；`TaskPrincipal`→`GrantTaskTarget(context.Background(), principal, Target(shortplayID))`；effect 内 `Binding(task, grant, time.Now())` 后 `tx.CreateTaskControlBinding(binding)`（`:42-63`）。
- 注意 `PrepareBinding` 用 `context.Background()` 丢掉了调用方 ctx；`time.Now()` 不可注入（测试/时钟不可控）。
- 🛠️ 退役：PR13 `distilled/04` §三.2：shortplay 彻底退役，不建域/6 张表，独有资产收录与音色样本也不迁入 drama。

## 3. 连接（谁用它 / 它用什么）

- 历史上游：shortplay 提交路径（`app`/`shortplay_job_recovery.go`）；`AdmissionHost` 由 app 实现。
- 历史下游：`task.TargetRef`、`identity.Grant`、`model.Task`、`shortplay.Binding/CreationTxPort`。
- 绿地：无 shortplay 边。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用直觉：授权先于创建；绑定写入与业务写入同一事务；两步 effect 失败整体回滚。
- 病灶：① 适配器承担业务提交编排（先授权→建任务→写绑定→短剧 job effect），超出“只做适配器”；② 用 `context.Background()` 与 `time.Now()` 破坏上下文/时钟纪律；③ 旧 task 控制面允许调用方自行 `GrantTaskTarget` + `tx.CreateTaskControlBinding`，是绿地 TSK-01 要废除的双轨结构。

## 5. 绿地重写落点（What if rewriting）

- 驳回，不迁。
- 通用原则：`task.SubmitForPrincipal` 唯一提交门面内部完成授权→Preflight→Reserve→tasks/bindings/idempotency 单事务；消费域不再能和不应自行写绑定。

## 6. 证据

- `backend/internal/taskadapters/shortplay/admission.go:14-63` — 全文。
- PR13 `docs/distilled/04-drama-workbench-ark-retired.md` §三.2；`docs/greenfield/04-slice2-w1bc-spec.md` §2.1 TSK-01。
