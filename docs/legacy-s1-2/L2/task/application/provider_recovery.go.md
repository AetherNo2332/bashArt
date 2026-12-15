# `application/provider_recovery.go`

> 域：task · 角色：管理员人工查询/转存失败视频并恢复结算 · 迁移判断：保留并重写 · 代码量：约 500 行

## 1. 角色（承担什么）

运维级人工恢复：按 API 调用日志定位失败视频任务，向供应商查询结果或管理员给 URL 转存，保存结果、恢复计费（已退款先恢复）、登记产物；含批量查询与审计。约 500 行。

## 2. 业务逻辑（可验证的事实）

- ✅ `QueryFailedVideoTask`：owner 读任务 → `queryFailedVideoTask`；`AdminQueryFailedVideoTask`：RequireAdmin→log→校 `capability==video` 且 log.TaskID 非空→task→`task.UserID==log.UserID`；已 succeeded 直接返回 recovered；请求的 providerRequestID 可覆盖（否则用 log 的）；audit 记录 outcome/recovered/providerStatus/error（截 500，脱敏）（`provider_recovery.go:48-123`）。
- ✅ `AdminRecoverVideoByURL`：RequireAdmin；`adminRecoveryTask`（capability video/logn task 归属一致）；URL 只许有效 http/https（host 非空）；`ClaimFailedTaskProviderRecovery(taskID, "", "manual-recovery:"+NewID(), 10m)`（冲突→409）；`stageManualRecoveryVideo` 用 ingestor.ReadManualVideo 限 `GeneratedFileMB+1`；保存完成→`settleRecoveredBilling`→失败 MarkUncertain→`RegisterOutput`→结果；审计记录脱敏 URL；租约 defer release（`:125-241`）。
- ✅ `settleRecoveredBilling`：无订单→nil；订单不存在→错；已 settled→nil；refunded→`RestoreRefundedBilling`；否则先 `SettleVideo`（若 handled）再 `SettleBilling`（`:341-363`）。
- ✅ `queryFailedVideoTask`：`prepareVideoRecovery`（仅 failed、无 MediaRecoveryJSON、是 canvas_video/video_*、有 providerRequestID、订单归属一致、解密 input）；`manual-recovery:` 租约 10m；执行查询（`providerTaskRecoveryContext` = WithoutCancel + 10m 超时）；有结果→保存完成；保存失败→MarkUncertain；成功→恢复结算（失败 MarkUncertain）；`RegisterOutput` 失败报“已恢复并扣费但登记失败”；失败/未完成返回状态（`:386-475,493-530`）。
- ✅ `AdminBatchQueryFailedVideoTasks`：去重非空 logIDs；并发 4（semaphore）；非 video 记 Skipped；逐项审计；结果 Success/Failed/Skipped 计数（`:243-313`）。

## 3. 连接（谁用它 / 它用什么）

上游：管理端 HTTP；下游：`repository`（APICallLog/ClaimFailedTaskProviderRecovery/ReleaseTaskProviderRecovery/BillingOrder/Task）、`assets.MediaIngestor`、billing、audit、generation。跨域边：task execution → provider/query、assets、billing、audit。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：人工恢复有独立租约（10m，防并发重复恢复）、按 log→task 双归属校验、URL 只许 http/https、恢复流程“保存→结算→登记”顺序且在结算失败时转 uncertain、已退款先 Restore 再 Settle（避免直接二次扣费）、审计记录脱敏。问题：同样把 assets 下载/入库与 billing 操作写在 task 500 行里；`manual-recovery:` 租约用 task.LeaseOwner 字段冒充 worker lease（语义混用）；批量 goroutine + audit 锁复杂。绿地：任务状态/计费部分留 execution；查询 provider 与下载入库分属 provider/assets；审计走 audit api。

## 5. 绿地重写落点（What if rewriting）

拆：`capability/task/execution` 提供管理员“重新推进任务到终态”的命令（校验归属/状态/租约，调用 provider 查询端口→结果落库→完成/失败）；下载/转存归 `capability/assets`；`provider` 查询归 `capability/provider`/`generation`；audit 走 `audit.api`。已退款恢复结算规则保留并转成纯决策 + billing 端口（Restore 后 Settle）。

## 6. 证据

`backend/internal/task/application/provider_recovery.go:23-46,48-123,125-241,243-313,315-363,386-475,493-530`。
