# `application/media_recovery_admission.go`

> 域：task · 角色：媒体恢复准入（用户/管理员计费与次数） · 迁移判断：保留并重写 · 代码量：约 85 行

## 1. 角色（承担什么）

媒体恢复（“作品已生成但保存失败”）的准入校验：用户自助恢复与管理员恢复各自的计费/次数门禁，以及按 API 调用日志定位任务。

## 2. 业务逻辑（可验证的事实）

- ✅ `validateUserMediaRecoveryBilling`：`CheckRetryEligibility`（`ErrMediaBillingReview` 可忽过）；订单存在时须 `order.UserID==task.UserID && order.TaskID==task.ID`；`order.Status==refunded` → 400“原任务已退款，请联系管理员处理作品，不会自动重新扣费”（`media_recovery_admission.go:13-30`）。
- ✅ `adminRecoveryBilling`：订单归属同校验；返回 billingStatus；若已退款，`refundedBilling` 必须是 `charge` 或 `waive`，否则 400“请选择恢复后补扣或免除扣费”；非退款订单清空 `refundedBilling`（`:32-53`）。
- ✅ `prepareManualMediaRetry`：`ManualAttempts>=3` → 400 上限；`time.Since(LastManualAt)<1m` → 400 至少间隔一分钟；通过后 `ManualAttempts++`、`LastManualAt=now`、`Attempts=len(mediaRecoveryDelays)=4`（重置自动窗口）（`:55-66`）。
- ✅ `adminMediaRecoveryTask(logID)`：取 APICallLog（missing→404）；无 TaskID→400；取 Task（missing→404）；`task.UserID != log.UserID` → 400 归属不一致（`:68-90`）。
- ✅ PR13 锁定：已退款任务的媒体恢复**禁止自动二次扣费**，必须管理员显式选 `charge`/`waive`（distilled/02:58）；本文件是这条规则的入口。

## 3. 连接（谁用它 / 它用什么）

上游：`media_recovery.go:289-307`（用户 RecoverTaskMedia）、`:314-384`（管理员）；下游：`MediaBillingPort.CheckRetryEligibility/BillingOrder`、`repository.APICallLog/Task`、errors。跨域边：task → billing（订单状态/归属）。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：规则清晰、边界数值明确（3 次/1 分钟/4 次自动窗口）、已退款必须显式决定，是圣经锁定口径的旧源码证据。问题：读订单/日志直接走 repo；`ErrMediaBillingReview` 在用户路径被“忽略”放行（只要不是 refunded），是否漏掉 uncertain 需核对：`CheckRetryEligibility` 对 uncertain 返回 ErrBillingReview，而这里 `errors.Is(err, ErrMediaBillingReview)` 则跳过，后续只拒 refunded → **uncertain 订单被允许恢复**，❓ 这可能违背“待核对不得自动退/扣”；绿地需改为 uncertain 需人工/拒绝。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/execution`（媒体恢复状态机）＋ `retry`/billing 端口：`ValidateMediaRecovery` 纯函数（入参订单状态/归属/次数/时间，输出 allow/deny/需管理员决定）；`charge|waive` 作为 `RecoveryDecision` 枚举；用户路径对 uncertain 应拒绝（登记 ❓）。最小测试：refunded 用户恢复拒、管理员无决定拒、charge/waive 放行、4 次上限、1 分钟间隔。

## 6. 证据

`backend/internal/task/application/media_recovery_admission.go:13-90`；`media_recovery.go:266-384,440-470`；PR13 `docs/distilled/02-task-generation-models.md:58`、`docs/greenfield/04-slice2-w1bc-spec.md:106`。
