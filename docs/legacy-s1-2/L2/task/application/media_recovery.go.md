# `application/media_recovery.go`

> 域：task · 角色：媒体恢复主流程（检查点/重试/管理员恢复/补扣决定） · 迁移判断：保留并重写 · 代码量：约 497 行

## 1. 角色（承担什么）

媒体任务“上游已出作品，但下载/上传/登记失败”的恢复主流程：检查点（加密）、延迟重试、手动/管理员重新排队、补扣决定、完成后的结算与清理。约 500 行。

## 2. 业务逻辑（可验证的事实）

- ✅ `decodeMediaCheckpoint`：解密 → 解码 → 校验 `1<=len(Items)<=32` 且 mode∈{image,video,audio}，否则“作品恢复信息无效”（`media_recovery.go:52-65`）。
- ✅ `recoverProtocolMedia`：仅 running；refs 数量 1..32 否则 checkpoint 失败；已有 checkpoint→resume；browser 直传计划优先；每项 URL>16_384 拒；inline dataURL：解码后大小 ≤ `min(GeneratedFileMB, 512MiB)` 且 mime 前缀=mode+"/"，写入暂存而非存 base64；建 checkpoint 存 "download" → `materializeTaskMedia`（`:79-131`）。
- ✅ `materializeTaskMedia`：非阻塞占 `slots`（2 并发，满→retryable `errMediaRecoveryBusy`）；逐项 `materializeMediaItem`：已按 uploadKey 找到 ready 资源则复用；否则 `ensureStagedCheckpoint`→`storeTaskMediaFile`；成功后 item.ResourceID=resource.ID，先清 TempName 并 save checkpoint("register")，再删暂存文件；结果按 mode 组装 images/audios/audio/video（`:149-202`）。
- ✅ 重试：`retryableMediaRecovery`：staging full、RetryableMediaDownload/DeadlineExceeded、storage transient、HTTP 429/408/5xx（`:207-220`）。
- ✅ `handleMediaRecoveryFailure`：要求 latest 仍 running 且 LeaseOwner 一致（否则 ErrMediaStateConflict）；`errMediaRecoveryBusy` 且 StartedAt<20m→延后 5s；可重试且 Attempts<4 且 <20m 窗口→`delay=[15s,1m,3m,10m][attempts]+rand(0..5s)`（或 max(RetryAfter≤10m)），Attempts++、存 checkpoint、`DeferRunningTaskForProviderPoll`；否则存 checkpoint → `ResultPersistenceFailure`；**不退款、不重新生成**（`:224-264`）。
- ✅ 用户 `RecoverTaskMedia`：draining 拒；owner 读；无 checkpoint→400；queued/running/succeeded→直接返回；仅 failed 可恢复；项目校验；`validateUserMediaRecoveryBilling`；`prepareManualMediaRetry`（3 次/1 分钟）；加密 checkpoint → `RequeueTaskMediaRecovery`（`:266-309`）。
- ✅ 管理员 `AdminRecoverTaskMedia`：`RequireAdmin`；draining 拒；按 log 定位并校归属；adminRecoveryBilling（refunded 需 charge/waive）；重置 `Attempts=0, StartedAt=now, RefundedBilling=决定`；重新排队；写 audit（成功/失败原因/元数据脱敏）（`:314-384`）。
- ✅ 完成：`finishTaskMediaRecovery`：`FinalizeTurnaround`→`SaveMediaCompletion`→`logMediaStage`→失败转 handle；成功取 `refundedMediaSettlement`→清理暂存→`MediaSuccess(task,settle)`（`:412-436`）。
- ✅ `refundedMediaSettlement`：订单非 refunded→常规结算；refunded：`charge`→`settleRecoveredBilling`（RestoreRefunded→Settle）并记日志；`waive`→记日志不扣；空→warn“已交付但未自动补扣”（`:438-470`）。**圣经锁定：已退款禁止自动二次扣费**。

## 3. 连接（谁用它 / 它用什么）

上游：worker 的 `ResumeMedia`/`FinishMedia`、`RecoverTaskMedia`/`AdminRecoverTaskMedia` HTTP、generation 的恢复回调；下游：`MediaStore`、`MediaResourcePort`、`MediaQuotaPort`、`Storage`/`assets`、billing、audit、protocol。跨域边：task → assets/billing/audit。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：恢复窗口与退避公式（4 次、[15s,1m,3m,10m]、+0..5s jitter、20m 总窗）、已生成作品的恢复不重生成/不自动退、管理员 charge|waive 显式、成功后先落“资源已持久”再删暂存（崩溃不丢唯一副本）——这些是媒体域的线上打磨精度。问题：约 500 行 god service 同时管状态机、下载、加密、storage、audit、billing；且全挂在 task application 而非 assets；`mediaStageLabel`/`mediaRecoveryError` 文案与内部 stage 耦合；TempName 本地文件假设单机。绿地：恢复状态/退避决定是纯规则；实际下载入库/资源登记归 assets；task 只推进阶段（deferred/complete/fail）与计费决定。

## 5. 绿地重写落点（What if rewriting）

拆：`capability/task/execution/internal/recovery.go` 拥有 `MediaRecovery` 状态机（attempts、20m 窗口、退避序列、manual 3/1min、charge/waive 决策消费）与“不重生成”规则；下载/暂存/入库/清理/交付归 `capability/assets`（ResultSink/端口）。常量落 `policysettings` 可配。最小测试：第 4 次失败后不再自动重试→failed 待人工；已退款无决定不补扣；busy 20m 内延后 5s。

## 6. 证据

`backend/internal/task/application/media_recovery.go:48-65,79-131,149-202,207-264,266-309,314-384,412-470`；`media_recovery_admission.go:13-90`；PR13 `docs/distilled/02-task-generation-models.md:58`、`docs/greenfield/04-slice2-w1bc-spec.md:106`。
