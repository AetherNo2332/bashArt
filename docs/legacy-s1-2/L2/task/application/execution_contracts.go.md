# `application/execution_contracts.go`

> 域：task · 角色：worker 执行依赖与 Runtime 入口（旧 application） · 迁移判断：收敛合并 · 代码量：约 121 行

## 1. 角色（承担什么）

旧 application worker 的依赖声明与 Runtime 配置入口：把 TaskStore 之外再加 7 方法的 WorkerStore、12 字段 ExecutionEffects、7 方法 WorkerHost 注入 workerRuntime；对组合根暴露 Start/ProcessTask/ClaimWorkerTask/ProcessClaimedTask。

## 2. 业务逻辑（可验证的事实）

- ✅ `ConfigureWorker`：Store、Host 非 nil，MaxSlots>0；effects 12 个函数（DecryptInput/ProcessGeneration/Timeline/ResumeMedia/FinishMedia/PersistResourceResult/FinalizeCharacter/MarkBillingRunning/BillingReview/ProtocolFacts/ResolveConfig/WakeAfterTask）全部非 nil，否则 `ErrUnavailable`（`execution_contracts.go:78-90`）。
- ✅ `Start(ctx)`：`host.RunLoop(func(workerCtx){worker.start(workerCtx)})`；失败返回 ErrUnavailable（`:91-99`）。
- ✅ `ProcessTask` 委托 `worker.processTask`（`:105-110`）；`ClaimWorkerTask` 委托 `worker.claim`（`:114-119`）；`ProcessClaimedTask` 调 `worker.processClaimedTask(claim.Task, slot, worker.finisher(claim))`（`:121-126`）。
- `WorkerStore` 同时嵌 `taskmod.WorkerBindingRepository` 与 Claim/Renew/Release/UpdateProgress/RouteAttempts/DeferRunning 等（`:12-20`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/worker.go`、`worker_execution.go`、`worker_result.go`、`worker_polling.go`；下游：bootstrap 提供的 `WorkerHost`（信号量/并发/worker id/RunLoop/RunTask/ExecutionContext 等）与 `ExecutionEffects`。跨域边：task execution → provider/generation/billing（经 effects 闭包）。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：`ExecutionEffects` 12 函数 + `WorkerHost` 7 方法都是依赖袋（远超 G4 的 ≤4）；`WorkerHost` 把“信号量/并发/上下文/RunLoop/WorkerID/AgentOperation”全部塞进 task execution，使执行层依赖整个平台运行环境；`WorkerStore` 再次暴露 repository 形状。做得好：`ConfigureWorker` 全依赖 fail-closed；`Start` 只在 host 接受后才起循环；`ClaimWorkerTask/ProcessClaimedTask` 让宿主可驱动与调度器同一围栏路径（避免第二个 worker 实现）——这个“单一路径”思想应保留。

## 5. 绿地重写落点（What if rewriting）

绿地 `capability/task/execution` 已收敛：`Deps{Store, Billing, Now}`；`ClaimNext/FenceClaimed/MarkAccepted/CompleteClaimed/FailClaimed` 是唯一受控写面；worker 循环由 assembly/taskadapters 的 worker runtime 驱动（`ClaimNext`→`FenceClaimed`→执行→`CompleteClaimed`）。`api.Store` 的 claim/finish 方法自身做 epoch+worker 条件写；task 不需要 `WorkerHost`/`WakeChannel`。

## 6. 证据

`backend/internal/task/application/execution_contracts.go:12-38,39-63,78-126`；对照新仓 `capability/task/execution/execution.go` 与 `api/deps.go`。
