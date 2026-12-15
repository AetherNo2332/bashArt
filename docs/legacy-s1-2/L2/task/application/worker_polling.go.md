# `application/worker_polling.go`

> 域：task · 角色：延迟轮询/分离回查与执行超时 · 迁移判断：保留并重写 · 代码量：约 131 行

## 1. 角色（承担什么）

决定“上游任务还在跑/已分离”时是否释放 worker、延迟回查，以及按任务类型计算执行超时。

## 2. 业务逻辑（可验证的事实）

- `ShouldDefer`：`ResolveConfig`/`ProtocolFacts` 缺失→false；无 ProviderRequestID→false；`deferSignal`=DeadlineExceeded 或 StatePendingError 且 TaskID==providerRequestID；video 且非 detached 再按 `newAPIChannel2TaskSyncExpired` 判（超过 5m 不再 defer）；须成功解析 Input+ResolveConfig；协议声明 `DetachedPolling` → `StartedAt==nil || 总时长<DetachedProviderTaskMaxAge`；`detachedPending`→false；video→`videoProviderSupportsTaskResume(interface)`（声明式且 Poll 非空；或手写仅 NewAPIChannel2）且未超总时长；image（mode=image 或 canvas_image）→`imageProviderSupportsTaskResume`（JiMeng/workflow 或协议有 Poll）（`application/worker_polling.go:24-71`）。
- ✅ `newAPIChannel2TaskSyncMaxAge = 5m`（`:16-17`）；`newAPIChannel2TaskSyncExpired`：StartedAt nil→true；否则 now >= started+5m（`:104-113`）。
- ✅ `ExecutionTimeout`：Agent 且 AgentStepTimeoutSeconds>0 → 该秒数；video→max(VideoTimeoutMinutes,5m)；image/audio/text canvas→各自分钟；timeline transcription 20m；render 60m；默认；nil task→DefaultTimeoutMinutes（`:115-142`）。
- ✅ `protocolDetachedPolling`/`protocolSupportsTaskResume`/`videoProviderSupportsTaskResume`/`imageProviderSupportsTaskResume`：基于 `ProtocolFacts{DetachedPolling,Poll,Execution}` 与 legacymedia/workflow 判断（`:73-102`）。

## 3. 连接（谁用它 / 它用什么）

上游：`worker_result.go:71-100`（判断 defer）、`worker_execution.go:23`；下游：`Progress`/`ResolveConfig`/`ProtocolFacts`（effects）、generation、provider、legacymedia、model。跨域边：task execution → generation/provider 协议能力。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：区分“分离式轮询（detached）”与普通“按任务 ID 回查”；总等待上限统一 `DetachedProviderTaskMaxAge` 防无限回查；只有声明支持 poll 的协议才可恢复，手写协议仅 `NewAPIChannel2`（保守）；NewAPI Channel2 5 分钟同步上限。问题：这些是 provider/generation 的协议能力判定，却在 task；`interfaceType` 字符串/legacymedia 判断写死；`ExecutionTimeout` 与顶层 `worker_policy.go` 重复。

## 5. 绿地重写落点（What if rewriting）

超时公式归 task execution/internal（唯一一份，接 `Timeouts` 小结构）；defer/轮询能力判定归 `generation/polling` + `provider`（ProtocolFacts 由 protocol registry 提供）；task 只消费 `ShouldDefer` 结果并做 `DeferRunningTaskForProviderPoll`。保留总等待上限、仅声明 poll 可恢复的保守规则。

## 6. 证据

`backend/internal/task/application/worker_polling.go:16-17,24-71,73-102,104-142`；`PR13 docs/distilled/02-task-generation-models.md:27-28,48`（48h 分离上限/5m NewAPI）。
