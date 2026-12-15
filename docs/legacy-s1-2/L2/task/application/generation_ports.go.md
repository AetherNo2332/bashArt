# `application/generation_ports.go`

> 域：task · 角色：task→generation 的端口适配（进度/生命周期/持久化/渠道路由） · 迁移判断：收敛合并 · 代码量：约 205 行

## 1. 角色（承担什么）

把 task 的效果适配到 `generation` 的多个端口：进度更新、任务生命周期 hook（RecordProviderTask/TerminalFailure/NotifyPoll/…）、媒体持久化、渠道并发槽。旧 `application` 以此把 generation 嵌进 task worker。

## 2. 业务逻辑（可验证的事实）

- ✅ `GenerationProgress.SyncProviderTaskProgress`：从响应 body 取进度，有更新回调才写（`:28-34`）；`Log` 无 append 返回 `generation.ErrExecutionUnavailable`（`:36-41`）。
- ✅ `GenerationLifecycle.RecordProviderTask`：从执行元数据取 taskID；`UpdateTaskProviderState(taskID, providerTaskID, "accepted", &nextPollAt)`；有 BillingOrderID 再 `UpdateBillingProviderRequestID`（`:148-163`）。
- ✅ `RecordTerminalFailure`：用 metadata 造 probe（taskID/userID/channelID/capability/providerReqID），taskID 与 providerReqID 都空则跳过，否则 `MarkAPICallRootTerminalFailure`；失败仅标准 log（`:104-119`）。
- ✅ `NotifyPoll`：event=Recovered→info“已恢复”，否则 warn“查询暂时异常，将继续轮询原任务”（`:121-135`）。
- ✅ `RecoverProtocolMedia` 直接调 `legacymedia.RecoverProtocolMedia`；`DefaultVideoPollPolicy` 透传 opts；`GenerationPersister` 走 `PersistGeneratedMediaResultRaw` 再 `UseNumber` 反序列化；`GenerationChannelLimiter` 用平台槽 `AcquireChannelSlot(channelID, slotID, timeout)`（timeout=ctx 余量+1m 或 HTTPTimeout+1m），`RecordChannelResult(failed=!success)`（`:137-223`）。

## 3. 连接（谁用它 / 它用什么）

上游：bootstrap wiring 把这些 adapter 注入 `generation` 的 Lifecycle/Progress/Persister/Limiter 端口；下游：generation、polling、legacymedia、repository（经 State 接口）、platform 渠道槽。跨域边：task ↔ generation 双向适配，task → channeladmin/platform。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：task application 承担 generation 的端口实现与 legacymedia 回退（`RecoverProtocolMedia` 直接调旧媒体恢复），这是双轨最重的一处：generation 的语义（轮询/终态/退款）与 task 的计费/终态混在一起，`TerminalFailure` 日志只在 task 侧更新；`GenerationLifecycle` 9 方法 + effects 多个函数。做得好：执行元数据/`SubmissionKey` 贯通、provider task 写回同时带 billing order 的 providerRequestID、boot 仅 log 不失败。

## 5. 绿地重写落点（What if rewriting）

这些适配归 `capability/taskadapters`（或 assembly 的 generation↔task 适配文件）：task 暴露 `MarkAccepted/RecordProviderTask` 窄端口，generation 用它的 `ExecutionMetadata`/`BillingHooks`；`RecoverProtocolMedia` 的旧 legacymedia 回退应删除/替换为新 protocol 单轴（PR13 distilled 02:78-80）。task 核心只持 `Store/Billing/Now`，不 import generation/polling/legacymedia。

## 6. 证据

`backend/internal/task/application/generation_ports.go:23-41,45-77,104-146,148-186,189-232`；退役回退链 `PR13 docs/distilled/02-task-generation-models.md:78-80`。
