# `drama/target.go`

> 域：taskadapters · 角色：drama 的 Target/Submission/ControlBinding 形状构造器 · 迁移判断：收敛合并 · 代码量：约 50 行

## 1. 角色（承担什么）

把 `projectID` 映射成 `task.TargetRef{Kind:"drama_project", ID:trim(projectID)}`，构造 drama consumer 的 `task.Submission`，并在 `GrantForTarget` 之后用 `task.NewControlBinding` 组装持久绑定行。它只做形状映射与同元组校验，不铸造 Grant。

## 2. 业务逻辑（可验证的事实）

- ✅ `Target`：空 ID 原样保留（由控制面 fail-closed 拒绝），只做 `TrimSpace`（`backend/internal/taskadapters/drama/target.go:25-27`）。
- ✅ `Submission`：`Kind/Target/Consumer=drama/Spec/Idempotency`，不携带 owner（`:32-40`）。
- ✅ `Binding`：grant target 必须 `drama_project` 且 ID 非空；`taskRow` 非空且 ID 非空；`taskRow.ProjectID == grant.Target.ID`；否则 `ErrTargetForbidden`/`ErrTaskRowRequired`；最终 `task.NewControlBinding(taskRow, grant.Owner, grant.Target, ConsumerDrama, grant, now)`（`:46-56`）。
- ⚠️ 只比对 `ProjectID`，不独立验证 grant 已被 `ControlService.GrantForTarget` 铸造（类型上仅靠调用方纪律）。

## 3. 连接（谁用它 / 它用什么）

- 上游：drama 提交路径 `app.persistDramaTask`（`doc.go:29-32`：与 task/DramaJob 同事务写 target/consumer/grant/epoch 与 binding）；`target_test.go` 4 个测试。
- 下游：`task.TargetRef/Submission/NewControlBinding`、`identity.Grant`、`model.Task`。
- 跨域边：`drama app → taskadapters/drama.Target/Submission/Binding → task`（创建绑定）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：`taskRow.ProjectID == grant.Target.ID` 的同元组校验、空 ID 保留交给控制面拒绝。
- 病灶：在绿地 TSK-01 里 `task.SubmitForPrincipal` 单事务同时写 tasks/bindings/idempotency，**绑定构造不再由消费域 adapter 负责**；本文件的 `Binding` 属旧“消费方自己拼绑定”的过渡形态，继续保留会留出无绑定/错绑定的旁路（`DRAMA-ADAPTER-02`）。
- `KindDramaProject`/`ConsumerDrama` 在 adapter 与 `internal/drama` 双边各写一份，靠测试钉死，无单一来源。

## 5. 绿地重写落点（What if rewriting）

- 落点：`modules/drama` 只构造 `task/api` 的 `Target`/`Submission` 输入并调用 `SubmitForPrincipal`；绑定由 `capability/task` 内部事务构造（TSK-01），删除 adapter 的 `Binding`。
- 保留：target 映射（去空格、空 ID 不兜底）、consumer 常量、同元组语义。
- 改变：target kind/consumer 唯一来源放 `task/api`（或 drama 的 api 常量经 task 注册）；禁止消费方直写 `task_control_bindings`。
- 最小测试：空 projectID 交给控制面被拒；缺 taskRow 拒绝；ProjectID 与 grant target 不一致拒绝；Submission 的 consumer/target 正确。

## 6. 证据

- `backend/internal/taskadapters/drama/target.go:21-56` — 全文。
- `backend/internal/taskadapters/drama/target_test.go` — `TestTargetAndSubmissionUseDramaConsumer`、`TestBindingBuildsControlRowForDramaProject`、`TestBindingFailsClosed`、`TestDramaTargetLiteralsMatchDomainContract`。
- `backend/internal/taskadapters/drama/doc.go:24-38` — 装配与无绑定旁路债。
