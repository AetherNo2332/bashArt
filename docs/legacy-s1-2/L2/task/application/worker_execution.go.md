# `application/worker_execution.go`

> 域：task · 角色：worker 处理已领取任务（租约续期/分支执行/进度） · 迁移判断：保留并重写 · 代码量：约 145 行

## 1. 角色（承担什么）

旧 worker 执行主循环的单任务入口：起租约续期 goroutine（全局槽+任务租约）→取消回查→timeline 本地→媒体恢复→解密输入→功能/渠道策略→路由执行；`dispatchClaimed` 负责进度更新、创建/开始 route attempt、mark billing running、ExecuteRoute。`ProcessClaimedTask` 暴露给宿主。

## 2. 业务逻辑（可验证的事实）

- ✅ 执行 ctx 超时=`executionTimeout(task, policy.Timeouts)`；续租 ticker 15s，`LeaseRenewContext`（WithoutCancel+5s）先 `globalSlot.Renew` 再 `RenewTaskLease(taskID,leaseOwner,45s)`；失败→leaseLost 通道并 cancel 执行 ctx（`worker_execution.go:23-53`）。
- ✅ 任务取消回查：领取与注册 ctx 之间可能已被取消，重读 `store.Task` 若 cancelled → `HandleAlreadyCancelled` 收尾（`:55-64`）。
- ✅ 分支：timeline transcribe/render → `effects.Timeline`（不经数据/计费）；`MediaRecoveryJSON!=""` → `ResumeMedia`→`FinishMedia`（`:66-76`）。
- ✅ 解密 input → `enforceClaimedTaskFeaturePolicy` → `enforceClaimedTaskChannelPolicy`（`worker_policy.go`）→ `dispatchClaimed`（`:80-98`）；`leaseLost` 在 dispatch 后检查（`:99-103`）→ `finishExecution`（`:104`）。
- ✅ `dispatchClaimed`：默认 stage“调用生成模型”35%；`UsesUpstreamReportedProgress` 类型→“作品创作中”/0%（不伪造进度）；恢复任务保留原 stage/progress；`UpdateTaskProgressForLease` 失败即失败（不调用上游）；`BeginTaskRouteAttempt` 失败→`MarkPreparationFailure`（uncertain 依 `IsRouteDispatchUncertain`）；`MarkBillingRunning` 失败→若已有 ProviderRequestID/账单需 review/attempt accepted|submission_unknown 则 uncertain，否则退款（`:113-151`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/worker.go:74-90`（startClaim→processClaimedTask）、`execution_contracts.go:121-126`；下游：`WorkerStore`、`WorkerHost`、`ExecutionEffects`、`models`（RouteAttempt）、generation。跨域边：task execution → provider/generation、billing、logicalmodel。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：租约失败优先于执行超时（leaseLost 通道 + cancel）；续租独立 ctx；取消窗口重读；媒体恢复先于普通执行；计费 prepare 失败时按“是否已触达上游”判 uncertain/refund；进度不伪造。问题：这是 task 里又一段 150 行编排，依赖 7 方法 Host + 12 函数 Effects；`UpdateTaskProgressForLease` 是旧 repository 语义；进度/阶段用中文字符串；与顶层 worker 逻辑重叠。

## 5. 绿地重写落点（What if rewriting）

绿地 `capability/task/execution`：`ClaimNext → FenceClaimed → 执行（消费域/adapter）→ MarkAccepted（provider 接收）→ CompleteClaimed/FailClaimed`；租约心跳与任务执行分离（worker runtime 管理，DB lease 续期 15s/45s 保留）；task 只做状态条件写与 epoch 校验。把进度/阶段枚举化；“准备失败→未触达上游退款，否则 uncertain”规则保留在 `FailClaimed`/准备失败路径。

## 6. 证据

`backend/internal/task/application/worker_execution.go:14-53,55-64,66-76,80-104,113-151`；`PR13 docs/distilled/02-task-generation-models.md:25,50`。
