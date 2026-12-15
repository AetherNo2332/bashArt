# `application/media_contracts.go`

> 域：task · 角色：媒体恢复/交付的端口与 MediaRuntime 依赖袋 · 迁移判断：收敛合并 · 代码量：约 180 行

## 1. 角色（承担什么）

`MediaRuntime` 的依赖声明与构造（媒体恢复、浏览器媒体、provider 人工恢复都挂在它上面）：Store/Resources/Quota/Billing/Lifecycle/Effects/Fallback/Ingestor/DataDir/下载超时 + 2 并发槽。

## 2. 业务逻辑（可验证的事实）

- ✅ `NewMediaRuntime`：Store/Resources/Quota/Billing/Lifecycle/Fallback/Ingestor 非 nil；effects 21 个函数（Policy/Encrypt/Decrypt/DecryptInput/SigningKey/RequireAdmin/IsDraining/Log/LogAPICall/RunTask/MediaProject/RegisterRecovered/AudioDuration/FinalizeTurnaround/RegisterOutput/SettleVideo/ResourceActivity/StartPlayback/ResolveConfig/HydrateProviderRequestID/PrepareVideoQuery）全非 nil；DataDir 非空；否则 `ErrMediaUnavailable`（`application/media_contracts.go:140-162`）。
- ✅ 下载默认超时：`DownloadMaxDuration=15m`、`DownloadStallTimeout=90s`（`:155-160`）；`slots=make(chan struct{},2)`（`:161`）。
- ✅ 错误哨兵：ErrMediaUnavailable/NotFound/StateConflict/ProviderRecoveryConflict/MediaCleaned/StillReferenced/CleanupChanged/BillingReview（`:18-25`）。
- ✅ `DecodeCheckpoint` 走 decodeMediaCheckpoint；`AudioOutputDurationMs`→effects.AudioDuration；`mediaTaskProject`→effects.MediaProject（`:163-184`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/media_recovery.go`、`media_assets.go`、`provider_recovery.go`；下游：repository（MediaStore 24 方法）、assets/resource、billing、storage、audit、protocol/generation。跨域边：task ↔ assets/billing/storage/provider 全部经这一个对象。

## 4. 反思（旧实现的反面教材或可复用内核）

反例：一个 `MediaRuntime` 依赖袋 21 函数 + 24 方法 Store + 多个大端口，是比 `CreationEffects` 更重的 god object；`MediaStore` 把 resources、projects、settings、audit 全部塞进一个接口；`Fallback/Ingestor` 是具体类型（非端口），task 直接依赖 assets 实现。绿地媒体恢复应是 assets 的恢复流程 + task 的 execution 状态机；否则 task 无法独立 build/测试。

## 5. 绿地重写落点（What if rewriting）

不迁此依赖袋：媒体恢复拆两份——`capability/assets` 拥有下载/暂存/入库/同步/清理（`MediaRuntime` 归 assets），`capability/task/execution` 只持“恢复检查点/重试/终态/计费决定”的状态规则与端口。task 侧端口不超过 4 个（Store/Billing/Now/Wake），媒体动作经 ResultSink/端口调用 assets api。

## 6. 证据

`backend/internal/task/application/media_contracts.go:18-25,27-77,80-127,140-184`。
