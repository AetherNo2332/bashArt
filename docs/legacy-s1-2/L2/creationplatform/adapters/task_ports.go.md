# `adapters/task_ports.go`

> 域：creationplatform · 角色：task 应用层 ↔ CP 的适配器/回调桥（`TaskPorts`、`SubmitResolved`） · 迁移判断：明确退役 · 代码量：约 131 行

## 1. 角色（承担什么）

旧壳与 `task/application` 之间唯一的适配器：把 `taskapp.Runtime` 的 `PrepareTask/CommitTask` 适配成 CP 的 `TaskPreparer`/`GenerationCommitter`（`TaskPorts`），并把 task 侧的 `taskapp.ResolvedSubmission` 反向转成 CP 的 `cpapp.ResolvedSubmission`（`SubmitResolved`）。它就是 decommission §8.1 描述的“CP 在 task 提交链中间接了一手”的关键节点。

## 2. 业务逻辑（可验证的事实）

- ✅ `TaskPorts{Runtime func() *taskapp.Runtime; Drama DramaTaskCommitter}`（`:26-29`）：`Runtime` 是**延迟求值的函数**（注释：creation runtime 可能在 task runtime 字段赋值前就组合好）；`owner()` 为 nil 返回 `taskapp.ErrUnavailable`（`:36-45`）。
- ✅ `PrepareCreationTask(user, req, admission, canvasID)`（`:50-64`）：构造 `SubmissionAuthority{WorkbenchKind: req.WorkbenchKind, Control: taskapp.CanvasControl(canvasID)}`；`admission != nil` 时把 CP 的 `Admission{ID,MaxCharge,AgentRunID,GenerationID,ApprovalID,Status,Stage}` 逐字段映射到 `taskapp.Admission`（`:56-58`）；调 `runtime.PrepareTask(user, TaskIntent{ProjectID,Type,Operation,Prompt,Provider,Model,LogicalModelID,RouteKind,IdempotencyKey,ClientOperationID,Input,TraceID,RequestID}, authority)`（`:59`）；返回字段映射后的 `cpapp.PreparedTask`（含 `Task/Order/Routed/PinnedRoute/ChannelID/ChannelModelID/ChannelModel/UpdatedAt`，`:112-131`）。
- ⚠️ **控制绑定丢失漏洞**：`PrepareCreationTask` 在 `Control` 里放了 `CanvasControl(canvasID)`（`:55`），但 `CommitCreationPlatformTask` 调 `runtime.CommitTask(t, order, submission, taskapp.SubmissionAuthority{})` 传**空 authority**（`:80`）→ `resolvedEffect` 拿不到 `a.Control`，`TaskControlBinding` 不会建（`task/application/idempotency.go:87-93`），只能由 canvas 在事务里自己补（`canvas/application/task_submission.go:173-198`）。decommission §8.6 修项 1：绿地 `creationrun` 构造期必须 fail-closed 要求 `Control` 非空 + `Target.Kind=="canvas"` + `Consumer=="canvas"`。
- ✅ `CommitCreationPlatformTask`（`:66-81`）：若带 `drama` 作业 → 走 `DramaTaskCommitter.PersistJobTask(drama, t, order, submission)`（短剧自己的领域事务与持久化，`:73-79`）；否则 `runtime.CommitTask`（`:80`）。
- ✅ `SubmitResolved(generation, req taskapp.ResolvedSubmission)`（`:83-110`）：`generation == nil || req.Prepare == nil || req.Commit == nil` → `ErrApplicationUnavailable`；把 task 的 `ResolvedSubmission` 映射成 `cpapp.ResolvedSubmission`：`Business = {Application:"tasks", ProjectID:intent.ProjectID, ObjectType:"task", ObjectID:req.ObjectID, OperationID:req.Key}`（`:94`）；`Prepare` 包一层 `preparedTask`（`:95-101`）；`Commit` 包一层并**拒绝与 drama job 组合**（`:102-107`，“resolved task request cannot combine private hooks with a drama job”）；走 `generation.SubmitResolved`（CP 侧的幂等/准入/冻结/事件/快照），返回 `(task, replayed, err)`。
- ⚠️ `SubmitResolved` 的意义是“task 自己的 `SubmitTask` 也要经 CP 去提交”：`task/application/idempotency.go:36-43` 的 `ResolvedSubmission` 回调 → `bootstrap/task_core.go:80-82` → 本文件 → `cpapp.GenerationRuntime.SubmitResolved` → 再回 `taskapp.Runtime.PrepareTask/CommitTask`。**task → CP → task 的循环调用链**（物理上在不同层，逻辑上环）。
- ❓ `preparedTask` 把 `taskapp` 的 `Routed`/`ChannelModel` 状态 JSON 重新解码为 `logicalmodel.RoutedModel`/`ChannelModel`（`:112-131`），CP 因此 import `logicalmodel`；属于“状态 JSON 双解码”，绿地没有这层（`task` 的快照/预检自己持有）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/creation_runtime.go:37`（`taskPorts` 作为 `GenerationRuntime` 的 `Prepare/Commit`）、`:65`（`Application` 的 `Prepare`）；`cmd/server/bootstrap/task_core.go:80-82`（`effects.SubmitResolved` → `creationadapter.SubmitResolved`）；`bootstrap/task_creation.go`（`creationadapter.TaskPorts`，见 decommission §1.3）。
- 下游：`task/application.Runtime.PrepareTask/CommitTask`、`taskapp.SubmissionAuthority/Admission`、`logicalmodel.DecodeRoutedState/ChannelModelFromState`、`model.DramaJob`；`cpapp.TaskRequest/PreparedTask`。
- 跨域边（**双向**）：`creationplatform → task/application`（Prepare/Commit）与 `task/application → creationplatform`（经 `Effects.SubmitResolved` 回调、`taskadapters` 生命周期 `ApplyRetryCap` 回调 `generation_runtime.go:166`）。拆壳后：`task` 只需 `SubmitForPrincipal`（TSK-01），适配层只保留 `taskadapters` 对 `TargetAuthorizer`/`ResultSink` 的适配（圣经 §2.1）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 这是“旧壳不可持续”的最直接证据：一个将被删除的包承担了 task 提交链的**回调实现**，于是 task 必须 import CP（`task/application/core_contracts.go:94` `SubmitResolved func`），CP 又 import task；任何一方的提交语义变化都会牵动对方，最终出现“两套幂等、两套 authority、控制绑定静默丢”的连锁问题（CPDT-02、CPF-01、§8.6 修项 1）。
- 返回类型映射本身没有错；错在**职责位置**：Prepare/Commit 本应只在 `task` 内部；CP 的 `TaskRequest/Admission/PreparedTask` 与 `taskapp.TaskIntent/Admission/SubmissionAuthority` 字段级重复（decommission R3），只是多了一层转换和漏洞。
- 做对：`Runtime func()` 延迟绑定解释是为了绕开组合顺序，反映“装配顺序依赖”是历史债；`PreparedTask` 的完整投影（Routed/PinnedRoute/ChannelModel）说明旧 task 预检的结果被 CP 复制了一份。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除本文件**。`capability/task/intake.SubmitForPrincipal`（TSK-01）成为唯一消费者提交门面：validatePrincipal → `TargetAuthorizer`/grant → preflight（generation 校验 + logicalmodel 路由 + billing 报价）→ protect secrets → 单事务（Reserve + tasks + task_control_bindings + task_idempotency）→ Wake（圣经 `04-slice2-w1bc-spec.md §2.1`）。`taskadapters` 只保留 `TargetAuthorizer`/`ResultSink` 适配器集合（§2.1 末），不放业务规则。
- 保留：准备阶段携带的 workbench kind / admission 元组必须原样落库；drama 的原子 job/task 提交语义保留在 drama 自己的事务（旧 `DramaTaskCommitter.PersistJobTask` 的业务含义），但由 drama 的 `ResultSink`/提交适配器对接，不再经 CP。
- 改变：`SubmissionAuthority` 由一个显式 `SubmitOptions`/`Admission` 入参构造，且 `Control` 必填、构造期 fail-closed；`CommitTask` 由 `SubmitForPrincipal` 内部调用，不暴露给调用方自备事务。
- 最小测试：`Control` 为空 → 构造失败；提交后 `task_control_bindings` 必有一行且 epoch 正确；`SubmitForPrincipal` 在未授权/越权时不会调用 Quoter/路由；同键同内容回放不重复扣费；drama 提交与 task 同事务。

## 6. 证据

- `backend/internal/creationplatform/adapters/task_ports.go:23-45` — `TaskPorts` 与延迟 `Runtime`。
- `backend/internal/creationplatform/adapters/task_ports.go:50-81` — Prepare 带 `Control`、Commit 传空 authority（漏洞）。
- `backend/internal/creationplatform/adapters/task_ports.go:83-110` — `SubmitResolved` 反向桥与 "tasks" 业务标签。
- `backend/internal/creationplatform/application/generation_runtime.go:166-186` — `ApplyRetryCap` 经 `taskadapters/lifecycle` 被 task 重试链调用（另一条回调）。
- `backend/cmd/server/bootstrap/task_core.go:80-82`、`backend/cmd/server/bootstrap/task_lifecycle.go:35-41` — 组合根如何把 task 回调接到 CP。
- 圣经：`PR13 docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md` §8.1、§8.6；`PR13 docs/greenfield/04-slice2-w1bc-spec.md` §2.1。
