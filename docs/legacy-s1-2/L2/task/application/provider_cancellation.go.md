# `application/provider_cancellation.go`

> 域：task · 角色：上游取消请求与确认对账循环 · 迁移判断：保留并重写 · 代码量：约 154 行

## 1. 角色（承担什么）

已取消任务的“上游取消”异步流程：发取消请求 → 轮询对账直到确认/失败/终态。独立 `cancellationRuntime` 后台循环。

## 2. 业务逻辑（可验证的事实）

- ✅ 常量：租约 1m、最多 41 次（`application/provider_cancellation.go:14-15`）；循环 5s ticker，`ClaimNextTaskProviderCancellation("provider-cancel:"+workerID, 1m)`，每任务 30s 处理超时（`:17-41`）。
- ✅ `request`：Hydrate；有 ProviderRequestID 写回 provider state；`ClaimTaskProviderCancellation`（冲突视为幂等成功）；无 ID→uncertain“无法发送取消请求”；解析 InputConfig 失败/协议不支持→uncertain；30s 取消调用（WithoutCancel）；失败→uncertain；成功仅记“等待确认”（`:43-81`）。
- ✅ `reconcile`：attempts≥41→uncertain；查上游；查询出错且接近上限→uncertain，否则 30s 后重试；`CancellationActionFor(outcome)`：`Confirmed+Refund`→退款；成功后仅确认；`Settle`（上游已完成）→结算并写 `ProviderCancelStatusUncertain`，结算失败再 MarkUncertain；`Failed+Refund`→退款并 uncertain；其他→15s 后重试（`:83-146`）。
- ✅ `deferCancellation` 30s 后重试；`markUncertain`：写 `ProviderCancelStatusUncertain` + `MarkBillingUncertain`，即使计费更新失败也记日志并返回错误（`:148-164`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/cancellation_contracts.go`（Configure/Start）+ `cancel.go:108-124` → `requestUpstreamCancellation` → `RequestProviderCancellation`；下游：`CancellationStore`（claim/update）、provider `Cancel/Query`（经 effects）、billing。跨域边：task execution → provider、billing。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：取消确认的终局矩阵有明确边界：确认取消→退款；上游已完成→结算（费用不白扣）；上游已失败→退款；不支持/无 ID/不明→uncertain 进人工；attempt 上限 41 防无限轮询。问题：后台循环在 task application 用租约+轮询实现（旧单机 worker 模型），`ProviderCancelStatusRequested→Confirmed/Uncertain` 多分支写在 150 行 switch；多实例会争抢 1m 租约（靠 repository）。绿地取消对账属 execution 的状态机；可保留全部结果分支与重试上限，调度由 worker runtime 统一。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/execution/internal/cancel_reconcile.go`：状态机 `provider_cancel_status` + 动作矩阵纯函数（输入 outcome/action/attempts，输出 refund/settle/uncertain/retry-delay）；provider 取消/查询经窄端口；attempts 上限与租约由 store/worker 管理。最小测试：confirmed→refund；settle→settle+uncertain；failed→refund；unknown→15s；≥41→uncertain。

## 6. 证据

`backend/internal/task/application/provider_cancellation.go:14-41,43-81,83-146,148-164`；`application/cancellation_contracts.go:13-29,67-85`；`cancel.go:108-124`。
