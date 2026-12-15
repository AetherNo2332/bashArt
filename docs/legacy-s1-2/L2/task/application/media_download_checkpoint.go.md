# `application/media_download_checkpoint.go`

> 域：task · 角色：媒体暂存恢复：缺失则重下 · 迁移判断：收敛合并 · 代码量：约 34 行

## 1. 角色（承担什么）

媒体恢复的下载步骤：检查暂存文件是否还在；不在就用检查点里的上游 URL 重新下载，并把更新后的 TempName/MIME 写回加密检查点。

## 2. 业务逻辑（可验证的事实）

- ✅ `mediaTempPath(TempName)` 存在且为 regular→直接返回（`application/media_download_checkpoint.go:13-17`）。
- ✅ 文件不存在且 `Reference.URL==""` → `mediaRecoveryError{stage:"download"}` “暂存结果已过期且上游没有可重新下载的地址”（`:18-20`）。
- ✅ 下载前先 `saveMediaCheckpoint(...,"download")`；`resolveProviderConfig`；`stageRemoteMedia`；成功后更新 `item.TempName/MIMEType` 并再次保存 checkpoint（`:21-36`）。
- 错误包装 `mediaRecoveryError{stage:"download", retryable: retryableMediaRecovery(err)}`（`:29-31`）。

## 3. 连接（谁用它 / 它用什么）

上游：`media_recovery.go:472-508` 的 `materializeMediaItem`；下游：`stageRemoteMedia`（`media_storage.go:121-145`）、`saveMediaCheckpoint`（加密写任务）。跨域边：task → assets 下载/暂存。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：stage 前先写 checkpoint，失败后可凭 URL 重下；缓存文件优先避免重复下载；URL 缺失时明确不可恢复而不是猜。问题：检查点（加密 JSON 里含 TempName 临时文件名）与本地文件系统耦合，task 状态里含基础设施路径名；多实例部署时 TempName 只在原节点有效——旧单机假设。绿地以资源/对象存储为恢复源（checkpoint 只存 resourceId/URL 引用），暂存不是跨实例真相。

## 5. 绿地重写落点（What if rewriting）

归 `capability/assets` 的下载/暂存实现；task 的恢复状态只记录 `MediaRecovery` 阶段与引用；不要在多实例任务表里存节点本地 temp 文件名。保留“失败前先落 checkpoint”“URL 无则不可恢复”的语义。

## 6. 证据

`backend/internal/task/application/media_download_checkpoint.go:12-37`；调用 `media_recovery.go:472-508`。
