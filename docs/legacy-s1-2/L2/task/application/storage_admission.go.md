# `application/storage_admission.go`

> 域：task · 角色：存储配额与配额内创建（加锁/任务落库/成功保存配额） · 迁移判断：保留并重写 · 代码量：约 191 行

## 1. 角色（承担什么）

旧 application 的存储/任务配额准入与落库：进程内 `StorageLock` 串行化创建；存储容量、结构化/日上传余量、任务数据增长检查；`createWithinQuota` 与成功完成时的配额计算与项目/资源登记回调。

## 2. 业务逻辑（可验证的事实）

- ✅ `ProducesStoredFile`：`canvas_image/canvas_video/canvas_audio` 或 `video_*`（`application/storage_admission.go:15-21`）。
- ✅ `requireStorage`：`held` 则直接 locked；否则 `TryLock` 成功→locked；失败（已有创建）→只查 stored（不带 pending）防死锁（`:22-45`）。
- ✅ `requireStorageLocked`：不产生存储文件→nil；`StoredLimit(user, StoredFileGB)`；`stored+pending >= limit` → `StorageCapacityExceeded`（`validateStoredCapacity`）；结构化（AssetBytes+CanvasBytes > StructuredDataMB，asset 数≥AssetCount）；UTC 日 `DailyUploadBytes`，若 `DailyUploadMB - daily <= GeneratedFileMB` → 拒“日上传额度不足以容纳一个最大生成文件”（`:46-76,77-82`）。
- ✅ `createWithinQuota`：非 held 时 `r.lock.Lock`；`CommitTransactionTask(store,t,order,p,effect,record)`；成功后 `effects.Wake()`（`:109-122`）——注意 wake 在事务提交之后。
- ✅ `SaveTaskCompletionWithinStorageQuota`：Policy→加锁→usage；`delta = len(result)+len(publicInput)-len(ResultJSON)-len(InputJSON)+canvasOps 结果长度`；增长/结构化校验；构造 completed（succeeded/100%/ResultJSON/PublicInput/CompletedAt）；`completionRegistration`：有 MediaRecovery 或 input 含 `project_asset_image` 时 `MediaStage="completed"` 并注册 `FinalizeProjectImage`/`RegisterRecoveredOutputs`（事务内）；`SaveCompletion(&completed, t.Status, results, register)`（`:126-196`）。
- ⚠️ `r.lock` 是进程内 `sync.Locker`（`StorageLock`）：多实例下不共享，创建配额/存储门槛可能被并发突破；这是旧单机假设。绿地的约束要用 DB 事务/条件更新/分布式锁。
- ⚠️ `completionRegistration` 用 `strings.Contains(original.InputJSON,"project_asset_image")` 作为业务开关（旧兼容），绿地把素材登记结构化。

## 3. 连接（谁用它 / 它用什么）

上游：`application/creation.go:156`（persistTask）、`application/idempotency.go:65`（CommitTask）、`application/execution_contracts.go`（success/complete）；下游：`TaskStore`、`CompletionTxPort`（FinalizeProjectImage/RegisterRecoveredOutputs）、`platform`、assets。跨域边：task → 存储配额、assets 素材登记。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：先锁再查配额（防并发超卖），失败回退不带 pending 避免自锁；`stored+pending >= limit` 严格边界；日上传余量必须能容纳一个最大生成文件；delta 计入公开后输入与 ops；成功完成与项目/素材登记同事务；wake 在提交后。问题：进程内锁（多实例失效）、锁+DB 两层、`SaveTaskCompletion` 与 `TerminalCoordinator.HandleSuccess`/`createWithinQuota` 多处重复计算；`project_asset_image` 字符串开关是业务逻辑藏进 JSON 文本。绿地 task 的配额计数应作为提交事务的一部分（条件插入/行锁）或由 billing/assets 的限额端口保证。

## 5. 绿地重写落点（What if rewriting）

配额规则纯函数化放 `intake/internal/quota.go`；落库由 `store.Submit` 单事务保证（同键唯一、活跃数/存储条件在事务内）；成功保存由 `execution.CompleteClaimed` 一次条件写（epoch+lease 校验）并在同事务触发资源登记/计费结算端口。删除进程内 `StorageLock`；`StorageUsage` 查询归 store；多实例用 DB/Redis 锁或条件更新。

## 6. 证据

`backend/internal/task/application/storage_admission.go:15-45,46-82,109-122,126-196`；`PR13 docs/distilled/02-task-generation-models.md:21-23`；`application/transaction_admission.go:19-34`、`application/core_contracts.go:66-69`（StorageLock）。
