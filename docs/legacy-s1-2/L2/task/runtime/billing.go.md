# `runtime/billing.go`

> 域：task · 角色：任务计费状态协调与待核对判定 · 迁移判断：保留并重写 · 代码量：约 142 行

## 1. 角色（承担什么）

旧 `task/runtime` 包只负责“任务生命周期内的计费状态迁移与核对策略”：把 task 的结算/退款/待核对转给 `BillingRepository`（finance 侧实现），并判断哪些失败必须人工核对而不是直接退款。

## 2. 业务逻辑（可验证的事实）

- ✅ 空订单 ID 时 MarkRunning/Settle/Restore/Refund/Uncertain 均为 no-op（`runtime/billing.go:38-43,46-51,76-97`）。
- ✅ `RefundBilling`/`MarkBillingUncertain` 原因先 `RedactUpstreamAddress` 再截 1000 runes（`:84-97`）。
- ✅ `SettleBillingWithAudioDuration`：repo 实现扩展接口则按时长结算，否则回退普通结算（`:63-73`）。
- ✅ `CheckRetryEligibility`：orderID 空→nil；读订单出错→错误；订单 nil→“任务计费订单不存在”；status `uncertain`→`ErrBillingReview`；否则 nil（`:103-118`）。→ “读不到订单不能当没有待核对”已在这里体现。
- ✅ `BillingFailureRequiresReview`：orderID 空→false；**非** `TerminalFailure`（上游明确终态）且消息含 524/timeout/超时/deadline/context canceled/connection reset/unexpected eof/broken pipe → true；订单读错/nil/uncertain→true；`TaskHasSuccessfulBillableCall` 读错或有成功调用→true；否则 false（`:129-145`）；`BillingFailureUncertain` 是上述字符串匹配（`:148-158`）。

## 3. 连接（谁用它 / 它用什么）

上游：`task/runtime/terminal.go`（HandleExecutionFailure 等）、`application` 的计费端口、`application/provider_cancellation.go`；下游：`BillingRepository`（MarkBillingRunning/SettleBillingOrder/RestoreRefundedBillingOrder/RefundBillingOrder/MarkBillingUncertain/BillingOrder/TaskHasSuccessfulBillableCall）、`protocol.Status`。跨域边：task execution → billing（订单/流水）；此文件是旧 `finance_billing` 之上的“任务侧裁定”。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：终态裁定集中在一个协调器；空订单 no-op；“上游明确失败终态”时不让 err 文案里的 timeout 触发 review（避免 524 等自述被误判）；读不到订单/已有成功计费调用→review——防重复扣费/误退款，是业务精度。问题：`task/runtime` 夹在 task 与 finance 之间，`BillingRepository` 7 方法由 finance repo 隐式实现，实际职责（订单状态机）应属 billing 域；错误判定靠字符串；`BillingCoordinator` 没有 ctx。绿地：任务侧只表达“这个终态要不要人工核对/退款/结算”的意图，用 `billing` api 的明确错误码（如 `ErrBillingReview`）判断，不解析文案。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/execution` 的计费端口适配：`MarkRunning/Settle/Refund/Uncertain` 调 `capability/billing/api`（Service）；“失败是否需人工”由 billing 返回分类（如订单 uncertain/已有成功调用）而 task 不做字符串匹配；`ErrBillingReview` 作为 `api.ErrBillingPendingReview` 映射。保留：空订单 no-op、读单失败/缺失/uncertain 不放行、成功计费调用后不自动退款、原因脱敏截 1000。

## 6. 证据

`backend/internal/task/runtime/billing.go:38-51,63-73,84-97,103-118,129-158`；调用 `runtime/terminal.go:185-189`、`application/provider_cancellation.go:104-145`。
