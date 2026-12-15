# `runtime/generation_billing.go`

> 域：task · 角色：generation.BillingHooks 适配 · 迁移判断：收敛合并 · 代码量：约 35 行

## 1. 角色（承担什么）

把 `BillingCoordinator` 适配成 `generation.BillingHooks`（供 generation 轮询/终态回调调用）：把 generation 传来的 taskID 当作 billing orderID 用（空 providerRequestID）。

## 2. 业务逻辑（可验证的事实）

- ✅ 4 个方法：MarkBillingUncertain→coordinator.MarkBillingUncertain(taskID,reason)；Settle→SettleBilling(taskID, "")；Refund→RefundBilling(taskID,reason)；RestoreRefunded→RestoreRefundedBilling(taskID,reason)（`runtime/generation_billing.go:14-40`）。
- ✅ Coordinator nil→`generation.ErrExecutionUnavailable`；编译期断言实现 `generation.BillingHooks`（`:42`）。
- ⚠️ 参数名 `taskID` 实际被当作 **orderID** 传给 BillingCoordinator：需要调用方保证传的是 billing order ID。注释称“Empty provider request IDs preserve the existing task-level settlement contract”。

## 3. 连接（谁用它 / 它用什么）

上游：generation 的 Lifecycle/BillingHooks 调用（组合根把 `GenerationBilling{Coordinator}` 注入 generation）；下游：`BillingCoordinator`→finance repo。跨域边：task runtime ↔ generation。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：参数名为 taskID 却当 orderID 用，是语义错位/陷阱（若 generation 传 taskID 会去按 orderID 查）；且该适配让 generation 直接驱动 task 的计费协调器，绕开 task 的任务终态决策（谁决定“成功才结算”？）。绿地的计费结算应由 `capability/task/execution`（CompleteClaimed / FailClaimed）调用 billing api 完成，generation 只返回结果/错误；不用 `generation.BillingHooks` 反向控制任务计费。

## 5. 绿地重写落点（What if rewriting）

不迁移此适配。`execution` 终态写与计费结算同一编排（`CompleteClaimed` 结算、`FailClaimed` 不结算/40m 自动退款扫描）；generation/worker 只报告成功/失败，不直接调 billing。若需保留接口，明确参数为 `orderID` 并放在 taskadapters。

## 6. 证据

`backend/internal/task/runtime/generation_billing.go:10-42`；调用 `runtime/billing.go:46-97`；PR13 `docs/greenfield/04-slice2-w1bc-spec.md:106`（取消回调等统一简化）。
