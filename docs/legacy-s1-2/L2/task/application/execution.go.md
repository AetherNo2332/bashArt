# `application/execution.go`

> 域：task · 角色：任务执行分派与路由尝试循环（RouteExecutor） · 迁移判断：保留并重写 · 代码量：约 151 行

## 1. 角色（承担什么）

task application 的执行编排：`processTask` 按任务类型选择 generation 执行，`RouteExecutor` 负责“尝试/切换备用路由/记录尝试结果”的循环；另有 `RefreshTaskProviderState` 与日志/失败消息辅助。

## 2. 业务逻辑（可验证的事实）

- ✅ `processTask`：`ValidateType` → 解密 input → `ExecutionContext` → `canvas_*` 四类或 `video_*`（需 `executableVideo`）→ `effects.ProcessGeneration`；否则“任务类型没有可用的执行分支”（`application/execution.go:17-39`）。
- ✅ `RouteExecutor.Execute` 循环：`MarkRouteAttemptDispatching(attempt)`（失败→break）→ 把 `SubmissionKey=provider.SubmissionKey(taskID, attemptID)` 放进执行元数据 → `Process` → `Refresh(t)`（失败直接返回）→ 若 err 是 `*MediaRecoveryError`：`FinishTaskRouteAttempt(attempt,t,nil)`、`ProviderSucceeded=true`、return（不再弹性重试/退款）；否则 `FinishTaskRouteAttempt` → 成功 break → 失败则 `NextRouteAttemptAfterFailure`，有 next 就换 `t.RouteID` 与 attempt，没有就 break；最终 `ProviderSucceeded = err==nil`（`:70-114`）。
- ✅ `RefreshTaskProviderState`：重读任务，非空 ProviderRequestID 覆盖，同步 PollStage/NextPollAt/providerCancel 全部字段（`:115-135`）。
- ✅ `TruncateLogPayload` 按字节截断但回退到 UTF-8 合法边界并注明原长度（`:136-145`）；`FailureMessage`：Speech 资源拒绝→特定文案，否则 `SanitizeUserVisibleError` 截 2000（`:146-154`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/worker_execution.go:146`、`execution_contracts.go:44`；下游：`ModelPort`（RouteAttempt 状态机）、`processTask`→generation、provider。跨域边：task execution → logicalmodel（attempt/dispatch state）、provider/generation。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：`MediaRecoveryError` 必须在路由层被识别为“上游已成功、只是本地保存失败”，从而不触发备用路由/退款——这是防二次生成的业务边界；执行元数据带 submission key 让 provider 侧幂等；备用路由仅在“上游未创建任务”时切换（`NextRouteAttemptAfterFailure` 的语义由 logicalmodel 保证）。问题：`RouteExecutor` 在 task 里重实现了“尝试循环/ dispatch state”，与 logicalmodel 的 `RouteAttempt`/`NextRouteAttemptAfterFailure` 状态机跨域交织；执行成功后仍“break”而未显式标记 finance。

## 5. 绿地重写落点（What if rewriting）

绿地 `capability/task/execution` 保留受控执行循环：`MarkAccepted`（provider 接受）→ 终态 `CompleteClaimed/FailClaimed`；备用路由与 `route_attempts` 状态机归 logicalmodel（task 通过 adapter 调用其 api），task 只记录最终 routing 与结果。保留“已开工（provider 接受/恢复媒体）不得切路由或退款”的判定。最小测试：media recovery error 不换路由、provider 成功但保存失败→uncertain 不退款。

## 6. 证据

`backend/internal/task/application/execution.go:17-39,70-114,115-154`；相关 `logicalmodel/runtime_attempts.go`（相邻域）。
