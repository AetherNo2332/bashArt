# `application/replay_service.go`

> 域：task · 角色：文本回放服务（完成/追加增量/读/归并/清理/统计/循环） · 迁移判断：收敛合并 · 代码量：约 142 行

## 1. 角色（承担什么）

文本持久化任务的回放服务：完成、追加文本增量、读取回放、终态归并保留期、定时清理、管理员统计与清理循环。

## 2. 业务逻辑（可验证的事实）

- ✅ `NewReplayService`：Store/Cache 非 nil，Effects 的 RequireAdmin/Log/RunLoop 非 nil，否则 ErrReplayUnavailable（`application/replay_service.go:34-39`）。
- ✅ `CompleteTextReplayTask`：content 空→400；字节 >2MiB→“文本内容过大”；校 owner 任务存在；写 `{"mode":"text","text":content}`；`CompleteReplay` false→400“已结束或不属于你”；`FinalizeTaskTextReplay(succeeded)` 失败只记日志；返回最新任务（`:40-69`）。
- ✅ `AppendTaskTextDelta`：owner 任务；`CapabilityFromTaskType(type)` 必须 `text`；空→400；字节 >64KiB→400；`AppendTextDelta` 过期=now+ReplayDraftRetention、Limits；`ErrReplayQuota`→400；`ErrReplayClosed`→400 已结束不能写（`:70-93`）。
- ✅ `TaskTextReplay`→`text.LoadReplay`→DTO；`FinalizeTaskTextReplay`：failed/cancelled 保留 `ReplayDraftRetention`(7d)，否则 `ReplaySuccessRetention`(24h)；`CompactTextDeltas(taskID, expiry, keep)`；`ErrReplayNotFound` 忽略（`:94-112`）。
- ✅ `CleanupTaskTextReplay`；`AdminTextReplayStats` 需 RequireAdmin；`Start`：RunLoop 内先清理一次，然后 `time.NewTicker(1h)` 清理（`:113-145`）。

## 3. 连接（谁用它 / 它用什么）

上游：HTTP 文本任务完成/增量/读/管理统计；下游：`ReplayStore`（repository text deltas）、`ReplayCache`、`text.LoadReplay`。跨域边：task → provider/text、repository。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：文本上限/配额/保留期（成功 24h、失败取消 7d）与 1h 清理；只允许 text capability 写增量；终态归并失败不回滚任务。问题：回放服务与 task 控制/媒体/创建混在同一 application 包；`Start` 用组合根 `RunLoop`（旧 worker 生命周期）；`CapabilityFromTaskType` 猜能力。独立成域更清楚。

## 5. 绿地重写落点（What if rewriting）

不在 task Slice 2 实现；独立 `capability/textreplay`（或 provider/text 的持久回放服务）复用这些上限/保留期/归并规则。`Cleanup` 用分布式租约（多实例）。

## 6. 证据

`backend/internal/task/application/replay_service.go:17-39,40-69,70-93,94-112,113-145`；保留期见 `PR13 docs/distilled/02-task-generation-models.md:30`。
