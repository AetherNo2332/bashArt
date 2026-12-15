# `application/media_runtime.go`

> 域：task · 角色：MediaRuntime 对外桥接/别名导出（旧桥） · 迁移判断：仅作反例 · 代码量：约 186 行

## 1. 角色（承担什么）

旧 `MediaRuntime` 的兼容桥：把内部函数以 `var` 别名导出（`MediaStageLabel=mediaStageLabel`、`MediaUploadKey=mediaUploadKey`、`RetryableMediaRecovery=retryableMediaRecovery`、`MediaDownloadLogError=…`、`ErrMediaStagingFull=…`、`MediaStagingBudget=…` 等），并提供一批 `*Raw` 方法（RecoverProtocolMediaRaw/ResumeTaskMediaRaw/FinishTaskMediaRecovery…）给外部调用方与测试用。

## 2. 业务逻辑（可验证的事实）

- 包装/别名：`DecodeCheckpoint/SaveMediaCheckpoint/RecoverProtocolMediaRaw/ResumeTaskMediaRaw/HandleMediaRecoveryFailure/FinishTaskMediaRecovery/StoreTaskMediaFile/CleanupMediaCheckpointFiles/MediaTaskProject/MediaTempPath/StageInlineMedia/NewMediaTemp/DownloadTaskMediaRaw/MaterializeTaskMediaRaw/SettleRecoveredBilling/ConfigureDownloadTimeouts`（`application/media_runtime.go:63-196`）。
- ✅ 真实规则：`RecoverProtocolMediaRaw` 从执行元数据取任务副本（保留 worker lease owner）→`recoverProtocolMedia`→marshal；`FinishTaskMediaRecovery` 有 cause→handle，无 cause→decode→finish；`resolveProviderConfig` 经 resolve 回写 Config；`sealTaskMedia` 用签名 key `assets.SealTaskMedia`；`decodeMediaWire` 严格 trailing-token；下载超时可配（`:37-61,72-196`）。
- 别名导出把内部实现细节（stage label、upload key、budget）变成事实上的公开面。

## 3. 连接（谁用它 / 它用什么）

上游：bootstrap 旧接线、测试、generation 回调；下游：`MediaRuntime` 实现。跨域边：task application 的“公开面”由这里拼出，无 API 边界。

## 4. 反思（旧实现的反面教材或可复用内核）

典型反例：① `var X = internalX` 别名导出（为兼容旧调用方/测试）让“内部函数”变公共契约，重写/改签名提心吊胆；② `*Raw` 方法把 JSON 编解码错误边界散布到调用方；③ 与诸多旧文件（worker_execution、generation_ports）互相缠绕，使 task 不能独立 build。绿地禁止这类 bridge/var 别名，只经 `capability/task/api`；需要测试就测子包公开门面或 internal 单测。

## 5. 绿地重写落点（What if rewriting）

不迁移任何别名/Raw 桥。`capability/task/api` 为唯一导出面；内部恢复逻辑为 `<sub>/internal`（同一模块内测试）；assembly 适配 JSON/HTTP 边界。若旧调用方需要这些能力，改为 assets api 的正式方法。

## 6. 证据

`backend/internal/task/application/media_runtime.go:63-196`（尤其 `:131-133,163-170` 的 var 别名）；对照 ARCHITECTURE G1/G5。
