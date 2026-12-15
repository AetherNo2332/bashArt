# `worker/host.go`

> 域：taskadapters · 角色：进程 worker 原语→taskapp.WorkerHost 的函数选项适配 · 迁移判断：收敛合并 · 代码量：约 62 行

## 1. 角色（承担什么）

`host` 实现 `taskapp.WorkerHost`：把 `RunLoop/RunTask/AcquireSlot/Concurrency/Wake/WakeChannel/WorkerID/WithTask/AgentOperation/AgentTimeoutMessage/ChannelSlotFailure` 组装成 worker 运行所需的宿主端口；`ExecutionContext` 在任务执行前注入 task 上下文并保留生成执行元数据中的 `SubmissionKey`（`backend/internal/taskadapters/worker/host.go:15-69`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `NewHost` 必需项：`RunLoop/RunTask/AcquireSlot/Concurrency/Wake/WakeChannel/WorkerID/WithTask/ChannelSlotFailure` 任一 nil→`taskapp.ErrUnavailable`；`AgentOperation` 与 `AgentTimeoutMessage` 可缺省（nil 时 `AgentOperation` 返回 false、消息为空串）（`:36-41,52-59`）。
- ✅ `ExecutionContext(ctx, t)`：先 `generation.ExecutionFromContext(ctx)` 取现有 metadata；再 `WithTask(ctx, t)`；若 metadata.SubmissionKey 非空，重新取 `generation.ExecutionFromContext(ctx)`，把 `SubmissionKey` 写回并 `generation.WithExecutionMetadata(ctx,next)`；返回 ctx（`:60-68`）。即 `WithTask` 可能重建 execution metadata，必须保留原 SubmissionKey。
- ✅ 其余方法直接转发选项函数；`AcquireSlot(ctx, limit)` 返回 `WorkerLease`；`Concurrency()` 返回 `(int,error)`；`WakeChannel()` 返回 `<-chan struct{}`（`:43-59`）。
- 关联规则（在 task 侧，不在此文件）：worker `2s` ticker + Wake 领取、`15s` 续约 `45s` 租约、本地信号量受 `ConcurrencyLimit` 限制（PR13 `distilled/02` §二.1/4）；`FenceClaimed` 失败必须中止（TSK 修复，不属本适配器）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/task_worker.go:15` 装配 `NewHost` 注入 `taskapp.WorkerDependencies.Host`（`task/application/execution_contracts.go:26-38,57-59`）。
- 下游：`generation.ExecutionFromContext/WithExecutionMetadata`、`model.Task`、`taskapp.WorkerHost/WorkerLease`。
- 跨域边：`task worker runtime → worker host → 进程/信号量/唤醒通道 + generation 执行上下文`；worker 是 task 的执行端，不是独立业务域。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：必需回调全量校验、显式失败而非半启动；`ExecutionContext` 保留 SubmissionKey 的细节（防 `WithTask` 清空生成幂等键）有业务价值。
- 病灶：11 字段函数选项袋再次违反 G4；`RunLoop/RunTask/AcquireSlot/Concurrency/Wake` 是进程/并发原语（单机信号量、内存 wake），与“多实例 DB 租约 + 分布式槽”的绿地承载不符，不能原样搬；`ExecutionContext` 用 context 值传执行元数据，隐蔽且跨层。
- 部分职责（`AgentOperation`/`AgentTimeoutMessage`）把 agent 特殊超时策略塞进 worker 宿主，绿地 agent 走独立 Slice 4 合同。

## 5. 绿地重写落点（What if rewriting）

- 落点：`assembly` 用 task 的窄端口（`WorkerRuntime`/`SlotLease`/`WakeSignal`）注入；`capability/task` 的 worker 循环接收 `Concurrency`, `LeaseTTL/Renew` 等配置而非 11 个函数。不保留 `taskadapters/worker`。
- 保留：并发上限可配置、slot 获取失败与 channel slot failure 的区分、Wake 唤醒、ExecutionContext 保留 submission key、`AgentOperation` 超时策略的输入。
- 改变：单机 `RunTask/RunLoop` 原语改由 `assembly` 用受控 goroutine 池/分布式租约实现；`AgentTimeoutMessage` 移出 worker；依赖 ≤4 个接口字段。
- 最小测试：缺必需依赖→构造错误；AcquireSlot false/err 分支；ExecutionContext 在 WithTask 重建 metadata 后仍保留 SubmissionKey；两次唤醒不丢任务；多实例并发拿同一任务只有一个成功（task 侧测试）。

## 6. 证据

- `backend/internal/taskadapters/worker/host.go:16-41` — 选项与构造校验。
- `backend/internal/taskadapters/worker/host.go:43-69` — 转发与 ExecutionContext。
- `backend/internal/task/application/execution_contracts.go:26-38` — 被适配的 `WorkerHost`。
- `backend/cmd/server/bootstrap/task_worker.go:15` — 装配。
