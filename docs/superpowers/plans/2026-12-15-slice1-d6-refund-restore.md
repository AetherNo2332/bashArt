# D6 详细说明：退款 / 差额退款 / Restore（2026-12-15）

> **主控已确认（2026-12-15）**：选方案 **A 整笔退**；幂等键由 **caller 提供**；Restore **仅 admin**（admin-only）。不做部分退款（方案 B 不采用）。
> 关联：`2026-12-15-slice1-business-backfill-master.md` 的 D2/D6、W1 T1.2/T1.3/T1.6。
> 记号：R = Reserved（提交时预留），A = Actual（结算后的实际），F = Refunded（累计已退）；可退余额 = R − A − F。
> 本文只解释 D6 的题面与建议，确认后写进 W1 详细计划再动代码。

## 0. 先看现状：为什么 D6 不是一句"退款"就完事

- 当前接口是 `OrderManager.Refund(ctx, orderID, amountMicrocredits, actorUserID, reason)`（`billing/api/contract.go:59-60`），**没有幂等键**。
- 当前 `order.refund`（`billing/order/order.go:318-356`）：
  - 先读订单 → 判迁移（允许 `reserved/running/uncertain/settled/refunded` 都可以进 `refunded`）→ 判 `amount <= R-A-F`；
  - 写一条 ledger，reference **固定是 `order:<id>:refund`** → 第二次部分退款时 `ledger.Apply` 判重直接 no-op；
  - 然后才把 `status` 置 `refunded`、`F += amount`。
- 所以现在既不能"累计部分退"（第二次静默 no-op），也不能"整单退"（第一次之后状态已终态）；`settled` 还能变 `refunded`，会把 S2 的 `BillingSnapshot` 从"已成功结算"读成"已退款"。
- 旧仓 `refundBillingOrder`（`repository/finance_billing.go:615-660`）**只做整笔退**：`refunded` → 幂等；`settled` → 报错 "requires a manual refund"；否则 `available += order.AmountMicrocredits`、`reserved -= order.AmountMicrocredits`、`refunded_amount = order.AmountMicrocredits`、status `refunded`。它没有部分退款。
- 旧仓 `RestoreRefundedBillingOrder`（`:414-531`）只在 `status=refunded` 时可做：按 usage 重算实际（token）并用 ChargeLimit 截断，**从 available 直接扣**（原预留已退回了），`status=settled`、`actual=重算值`、`refunded_amount=max(R-actual,0)`、清 `refunded_at`；`settled` 再调是幂等成功；否则 state conflict。

## 1. D2 已确认后，D6 的直接推论

D2 已确认（2026-12-15）：token 超 ChargeLimit 截断，差额 `max(R-A,0)` 退，token 的 `supplement=max(A-R,0)` 从 available 补扣（available 不足→失败/uncertain），per_second 超限报错。

因此：

1. **Settle 的差额退款要记账**：写 `order_refund` 流水（`available += R-A`），`F += R-A`，订单**仍为 `settled`**。此后 `R-A-F = 0`，**没有可退余额**。
2. **`settled` 之后普通 `Refund` 必须拒绝**：删掉状态机里的 `settled→refunded`。`settled` 是终态。
3. **`refunded` 也只表示"已全额退完"**（`F = R-A`），不是"部分退过"。
4. 因此 `Refund` 只发生在**结算前**（`reserved/running/uncertain`，且按 D3 的退款候选条件）。

## 2. D6 需要你拍的三件事

### ① 退多少：整笔退，还是允许部分退款？

**方案 A（推荐，对齐旧仓）：只做整笔退**
- `Refund` 的 `amount` 必须等于 `R-A-F`（当前还没结算时就是 R）；不等于 → `ErrInvalidRequest`/`ErrRefundExceeds`，不写任何账。
- 一笔退完 → `F=R-A`、`status=refunded`、写一条 `order_refund` 流水。
- 好处：`refunded` 的语义干净（= 全额退款），S2 的 `Snapshot.Billing{Status,Amount,Charged,Refunded}` 可以直接用；不需要引入 "partially_refunded" 这种新状态（在现有 5 态中没有位置）。
- 例：R=1000、A=0、F=0、running → `Refund(1000)` → F=1000、status=refunded。

**方案 B：保留"任意部分退"（要做就得把规则补全）**
- 必须回答：第一次退 300 后 `status` 是什么？
  - 若继续放着 `refunded`：它就不再等于"全额退款"，S2/自动退款/重试会用错状态；
  - 若保持 `running`（直到全额才 refunded）：等于允许"边跑边退"，任务继续、最后还能 settle —— 需要处理已退的 300 与新 actual 的抵扣关系（Settle 算的差额必须以 `R-A-F` 为上限），这是新业务，旧仓没有。
  - 还要引入"部分退款也可以再次发起"的状态迁移；现有 5 态没有单独 `partially_refunded`。
- 结论：除非产品明确要"部分退款/部分补偿"这个功能，否则不建议 B。如果只是"给用户一点补偿"，更简单的做法是走调整类入口或等任务失败后整笔退。

### ② 幂等怎么做（防止重试退两次）

现状：`Refund` 没有幂等键；同一个 HTTP 请求超时重发就会写第二笔（如果我们只把固定 reference 的 bug 修了的话）。

**方案 A（推荐）：caller 提供幂等键**
- `Refund` 多带 `idempotencyKey string`（或等价 parameter；方法签名变更不增加 G1 的导出符号数；调用点、contracttest 同步改）。
- 账本 reference：`order:<id>:refund:<idempotencyKey>`（唯一索引兜底）。
- 语义：同 key 同参数 → 返回原结果、不再退钱；同 key 不同参数 → `ErrConflict`/`ErrInvalidRequest`；新 key → 按当前可退余额判，允许新的退款。
- Settle 的差额退款是系统内部固定一次：reference `order:<id>:settle-refund`，不走 caller key。

**方案 B（备选）：服务端事务内分配 `refund_seq`**
- 在订单行锁里 `next = last_seq+1`，reference `order:<id>:refund:<next>`。能防止并发重复编号，但**不能**防止"同一请求因超时被重试"——第二次重试也拿到一个新 seq，会再退一笔。只有调用方永远不重试才好用，不推荐。
- 如选 B，必须说明所有调用者都非重试语义。

### ③ Restore（已退款但上游其实成功时的人工补扣）怎么算

沿用旧仓 `RestoreRefundedBillingOrder` 的语义，但新仓要写清楚：

- **谁能触发**：只有管理员路径。建议做 `OrderManager.Restore(ctx, actor, orderID)` 或复用 `AdminResolve(action="charge")`；普通用户不能。`waive`/空值（不 charge）→ 保持 `refunded`，绝不自动补扣。
- **前提**：仅 `status=refunded`；`settled` 再调是幂等成功；其它状态 → conflict。`refunded` 的订单任务已失败，后来拿到上游成功/媒体恢复证据，才由管理员显式 charge。
- **扣多少**：不信任调用方金额，按同一套结算公式重算：token 用 usage，per_second 用实测时长，fixed 按订单金额；再受 `ChargeLimit` 限制。算不出来（缺 usage / 缺时长）→ 拒绝，不盲扣。
- **从哪扣**：当初退款已经把 R 退回 available（`reserved` 也回了），Restore **不再重新 reserve**，而是直接 `available -= A`。**必须检查 available ≥ A**；不足 → 拒绝，订单保持 `refunded`（不能把余额扣成负）。这是对旧仓实现「直接减 available、未显式判足额」的绿地补强（旧仓的负值风险要修）。
- **状态/字段**：`status=settled`、`Actual=A`、`Refunded=R-A`（差额仍体现为已退）、`settled_at=now`、`refunded_at` 清空；写一条 `order_consume` 流水（amount=-A、availableDelta=-A、reservedDelta=0）。
- **幂等**：已 `settled` → 直接返回成功，不再扣。并发两个 admin 请求 → 只有一个成功（状态条件更新）。
- **per_second/音频**：重算需要实际时长；没有就保持 refunded 返回错误，不能按预留额盲扣。

## 3. 建议的 D6 整套默认（可按这个确认）

1. **整笔退**：只退 `R-A-F`；`settled` 后不得 `Refund`；`refunded` 只表示全额退完；状态机删除 `settled→refunded`；`Restore` 是唯一把 `refunded` 变回 `settled` 的入口（仅 admin charge）。
2. **`Refund` 带 caller 幂等键**：`order:<id>:refund:<key>` 唯一；同 key 同参幂等、不同参冲突；Settle 的差额用内部固定 reference `order:<id>:settle-refund`。
3. **Restore 按上节**：仅 admin、重算不改信调用方金额、available 扣款并须足额、`Actual`/`Refunded` field 重写、`refunded_at` 清空、幂等。
4. 结算差额退款计入 `RefundedMicrocredits` 并写 `order_refund` 流水；订单仍 `settled`。

如果你只回一句「D6 按建议」，W1 的详细计划就按这套写：改动集中在 `billing/api/contract.go`（Refund 签名/idempotency）、`billing/order/internal/logic.go`（状态矩阵、CheckRefund）、`billing/order/order.go`（refund/settle/restore）、`billing/store`（退款 reference 唯一）、以及现有 `TestTransitions_AllowTheDocumentedPath` / contracttest 的 `reserve_and_settle_move_the_balance_once` 等旧断言。
