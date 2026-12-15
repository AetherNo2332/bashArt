# `application/worker_result.go`

> 域：task · 角色：执行结果收尾（成功保存/失败矩阵/延迟回查） · 迁移判断：保留并重写 · 代码量：约 119 行

## 1. 角色（承担什么）

worker 拿到路由结果后的收尾：成功保存结果并结算；失败/延迟/取消分别走终态矩阵；`finishExecutionError` 处理 defer 轮询、超时、detached 过期与计费。

## 2. 业务逻辑（可验证的事实）

- ✅ `finishExecution`：重读 latest 同步 MediaRecovery/ProviderRequestID/PollStage；若 MediaRecovery 非空或 err 是 `*MediaRecoveryError` → `FinishMedia(task,result,err)`（转媒体恢复，不走模型失败）；否则成功时 `PersistResourceResult`→`FinalizeCharacter`；出错→`finishExecutionError`；重读任务若已 cancelled→`HandleCancelledResult`；`SaveTaskCompletionWithinStorageQuota` 失败→`HandleResultPersistenceFailure`；成功→`HandleSuccess`（`worker_result.go:17-54`）。
- ✅ `finishExecutionError`：`channelSlotFailedBeforeRequest = host.ChannelSlotFailure(err)`；先看 `leaseLost`（若已丢租约就返回 leaseErr，不再保存/结算）；解密 input，`ShouldDefer` 为真→`DeferRunningTaskForProviderPoll(taskID,owner,stage,delay)`（默认 15s；pendingErr.Detached 可带 PollDelay；不重复写日志）；成功 defer 返回 nil（`:55-100`）。
- ✅ `StatePendingError.Detached` 且超时/过期→改写“上游任务等待超过 N 小时…请渠道确认”；`NewAPIChannel2` 过期→改写提示；`context.DeadlineExceeded`/ctx deadline→Agent 操作给步骤超时文案，否则 `taskmod.TimeoutMessage(type)`；最后 `HandleExecutionFailure(task, err, providerSucceeded, channelSlotFailedBeforeRequest)`（`:101-117`）。

## 3. 连接（谁用它 / 它用什么）

上游：`worker_execution.go:104`；下游：`ExecutionEffects.PersistResourceResult/FinalizeCharacter/PersistResourceResult`、`store.DeferRunningTaskForProviderPoll/SaveCompletion`、`TerminalCoordinator.HandleExecutionFailure/HandleSuccess/HandleCancelledResult`、assets（素材登记）、billing。跨域边：task → assets（保存）、billing（终态）。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：租约丢失优先于 deadline（旧 worker 不再保存上游结果）；媒体恢复错误优先于普通失败；成功前再重读取消（防止“用户已取消但迟到结果写成功”）；保存失败→计费 uncertain 而不是退款；delayed provider poll 释放执行位。问题：成功路径把“保存结果/项目登记/角色定稿/浏览器媒体/计费结算”全串在一个 100+ 行函数里；取消/失败/成功三套最终矩阵散在 terminal/application 两处。绿地统一 `CompleteClaimed/FailClaimed` 的终态语义，保存与登记归 assets/ResultSink。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/execution`：`finishExecution` 拆成纯决策（成功/取消/失败/延迟/uncertain）与条件写；`CompleteClaimed`（succeeded + 结算 + 写资源引用）与 `FailClaimed`（failed/canceled + 不结算；40 分钟自动退款扫描兜底——见新仓 module 注释）。保留：取消重读、租约丢失优先、保存失败→uncertain、媒体恢复优先、defer 总窗。

## 6. 证据

`backend/internal/task/application/worker_result.go:17-54,55-100,101-117`；`terminal.HandleExecutionFailure` `runtime/terminal.go:132-196`；新仓 `capability/task/module.go` CompleteClaimed/FailClaimed。
