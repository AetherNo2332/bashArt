# `application/replay_cache.go`

> 域：task · 角色：文本回放读缓存与结果 DTO 复制 · 迁移判断：收敛合并 · 代码量：约 40 行

## 1. 角色（承担什么）

文本回放读路径的缓存适配：给 `ReplayService` 的 `CachedTaskTextReplay` 加 3s 超时，经 `ReplayCache.Get` 读或回源 `text.LoadReplay`，并克隆结果避免共享切片。

## 2. 业务逻辑（可验证的事实）

- ✅ `CachedTaskTextReplay`：`context.WithTimeout(ctx, 3s)`；cache.Get(key{userID,taskID,after}, loader)→loader 调 `text.LoadReplay` 并 `EstimateReplayBytes`；`ErrReplayCacheBusy`→503“任务状态查询繁忙，请稍后重试”（`application/replay_cache.go:12-27`）。
- ✅ 返回前浅拷结果并 `append([]model.TaskTextDelta(nil), value.Deltas...)` 克隆 deltas（`:28-30`）。
- ✅ `ClearReplayCache` 返回清空数量（`:32`）；`replayResult` 把 provider/text 的 ReplayResult 映射为 DTO（Deltas 逐项拷贝）（`:33-42`）。

## 3. 连接（谁用它 / 它用什么）

上游：HTTP 文本回放读（handler）→ ReplayService；下游：`ReplayCache`、`text.ReplayStore`、kernel 错误。跨域边：task → provider/text 回放。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：缓存读加独立 3s 超时、busy 明确 503 而非挂起、返回副本防调用方改共享缓存。问题：文本回放是独立业务，却在 task application 里与媒体/创建混放；缓存是进程内实现（`ReplayCache` 由组合根提供）旧单机假设。绿地把回放归独立能力（或其 provider/text 域），task slice 2 不实现。

## 5. 绿地重写落点（What if rewriting）

不迁入 task Slice 2；若后续要文本回放，落独立 `capability/textreplay`（或 provider/text 的读面），缓存多实例用 Redis，超时/503 语义保留。

## 6. 证据

`backend/internal/task/application/replay_cache.go:12-42`。
