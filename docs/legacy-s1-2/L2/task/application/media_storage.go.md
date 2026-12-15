# `application/media_storage.go`

> 域：task · 角色：媒体暂存/下载/存储/配额预留与重写 · 迁移判断：收敛合并 · 代码量：约 299 行

## 1. 角色（承担什么）

媒体落盘基础设施：暂存目录预算与回收、下载（经 ingestor）、图像/视频探测、配额预留与提交、资源写入（对象存储/本地兜底）、重写已有资源、清理。约 300 行。

## 2. 业务逻辑（可验证的事实）

- ✅ 暂存预算 512MiB（`mediaStagingBudget`）、TTL 24h、被未完成 checkpoint 引用可保留至 7d（`mediaStagingRetainedTTL`）；`newMediaTemp` 用全局 `mediaStagingMu` 扫描 `dataDir/media-staging/result-*`：过期且未被引用则删；`limit<=0` 或 >预算报错；`used > budget-limit` → `errMediaStagingFull`；创建文件并 `Truncate(limit)` 预占稀疏空间（`application/media_storage.go:28-95`）。
- ✅ `stageInlineMedia`：空→“上游返回空作品”；写文件+Sync；失败移除；返回 basename（`:97-118`）。
- ✅ `stageRemoteMedia`：取 Policy；proxy 优先执行元数据、否则按 ChannelID 查 `ChannelProxy`；`ingestor.Stage(URL, mode, source, Limit=min(GeneratedFileMB,512MiB), MaximumDuration, StallTimeout, Allocate=newMediaTemp, Observe=recordMediaDownload, StatusError→generation.HTTPError)`（`:121-145`）。
- ✅ `mediaUploadKey`：sha256(`task-media:<taskID>:<index>`) 稳定对象键，重试复用不产孤儿（`:150-154`）。
- ✅ `storeTaskMediaFile`：Lstat/Open/Stat 必须 regular；`inspectStagedMedia`（image DecodeConfig，WebP/AVIF 验魔数；audio/video 经 `transcode.ProbeFile` 取时长，视频取宽高）；`ReserveGeneratedResourceQuota(user,size)`→`StoreResourceWithWriter`（WriteRequest 含 uploadKey）或 `rewriteStagedResource`；成功 `CommitUserUploadQuota`；失败 defer `ReleaseUserUploadQuota`（`:158-208`）。
- ✅ `cleanupMediaCheckpointFiles` 删暂存；`referencedMediaStagingNames` 分页 500 查未完成 checkpoint，查询失败时把全部视为被引用（宁多占不误删）（`:214-255`）。
- ✅ `inspectStagedMedia` 视频宽高未知保持 0 不造数；`rewriteStagedResource` 要求 user/size/mime 一致，失败标 ResourceStatusFailed 并保存最近错误（`:258-317`）。

## 3. 连接（谁用它 / 它用什么）

上游：`media_recovery.go`（materializeMediaItem）、`media_download_checkpoint.go`；下游：`MediaResourcePort/MediaQuotaPort`、`assets/resource`、`storage`、`transcode`、`repository`。跨域边：task → assets/storage/transcode。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：暂存预算用稀疏 Truncate 预留防并发超卖；清理前查被引用且查询失败保守保留；uploadKey 确定性；配额先 Reserve 后 Commit、失败 Release；WebP/AVIF 魔数校验防“MIME 头不可信”；同步不伪造宽高/时长（缺时长进费用核对）。问题：这些全在 task application 并依赖本地 dataDir/全局 Mutex（单机假设），多实例下暂存/预算不共享；task 变成媒体基础设施宿主。绿地归 assets（共享 DB/对象存储状态），task 不需要 dataDir。

## 5. 绿地重写落点（What if rewriting）

整体迁 `capability/assets`（staging/download/storage/quota 全局预算需 DB/Redis，非进程内 mutex）。task 只保留执行状态与引用；恢复流程通过 assets api 调用。保留：稳定 uploadKey、先预留再写入、失败释放、保守清理、内容校验。最小测试：并发预算不超卖（多实例）；uploadKey 重试复用；损坏图片拒。

## 6. 证据

`backend/internal/task/application/media_storage.go:28-95,97-145,150-208,214-255,258-317`；常量 `PR13 docs/distilled/02-task-generation-models.md:28`（媒体恢复窗口）。
