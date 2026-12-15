# `media.go`

> 域：task · 角色：媒体恢复检查点数据模型 · 迁移判断：收敛合并 · 代码量：约 33 行

## 1. 角色（承担什么）

媒体任务中断恢复的持久检查点类型与常量；无行为逻辑。`RefundedBilling` 是管理员对已退款订单的计费决定。

## 2. 业务逻辑（可验证的事实）

- ✅ `MediaCheckpoint`：Mode、Items[]、StartedAt、Attempts、ManualAttempts、LastManualAt、`RefundedBilling`（`charge` / `waive`）；为空时已退款订单恢复成功也不自动补扣（`media.go:11-21`）。
- ✅ `MediaCheckpointItem`：Reference、TempName、MIMEType、ResourceID（`:24-29`）。
- ✅ 常量 `RefundedBillingCharge="charge"`、`RefundedBillingWaive="waive"`（`:31-34`）；`GenerationMediaAssetID=assets.GenerationOutputID(taskID,index)`（`:37-39`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/media_recovery.go:28-35` type alias、`media_recovery_admission.go:43-44`；下游：`assets`。跨域边：task 契约 → assets ID 规则（应归 assets api）。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：检查点结构放 task 根、实现却在 application，靠 alias 相连；`TempName` 等暂存实现细节混进模型；`GenerationMediaAssetID` 反向依赖 assets 的 ID 规则。内核：“已退款订单必须管理员显式 charge/waive，默认不自动扣费”是 PR13 锁定语义（distilled/02:58），枚举与语义必须保留。

## 5. 绿地重写落点（What if rewriting）

检查点与枚举落 `capability/task/execution/internal`（不向消费域导出），`api` 只暴露 `MediaRecovery` 状态摘要；素材 ID 规则归 assets。最小测试：refunded+空决定→不补扣；charge→补扣；waive→免除。

## 6. 证据

`backend/internal/task/media.go:11-39`；`application/media_recovery_admission.go:32-53`；`application/media_recovery.go:438-469`；`PR13 docs/distilled/02-task-generation-models.md:58`、`PR13 docs/greenfield/04-slice2-w1bc-spec.md:106`。
