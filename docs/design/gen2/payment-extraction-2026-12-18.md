# payment 能力包拆出（2026-12-18）

> 本文件是 payment 线拆出的施工记录与裁决。真相源仍为 `docs/design/gen2/` 定稿；
> 本文件只记录本线范围、决策、表与迁移、ownership 变更、测试证据与遗留项。
> 未改动公共台账与其他设计文件。

## 1. 范围

目标：把充值/支付相关的不变量从 `capability/billing` 拆到新建的
`capability/payment`（**capability**，不是 modules），并在拆包后消除跨 store 写库。

### 1.1 归属裁决

**billing 保留**

- 核心 wallet 账本（`credit_accounts`、`credit_ledger_entries`）
- usage 订单状态机：预扣 / 结算 / 退款 / 不确定（`billing_orders`）
- pricing 报价规则
- refund 自动补偿
- redeem 兑换码（`redeem_batches`、`redeem_codes`）
- referral 返佣资料与佣金行（`referral_profiles`、`referral_bindings`、`referral_commissions`）

**payment 拥有**

- `topup_products`：充值商品目录
- `payment_orders`：充值下单
- `payment_notifications`：网关回调收件箱（幂等 / 重试）
- `payment_reconciliation_runs` / `payment_reconciliation_items`：T+1 对账与 CSV 导出
- 关过期单与维护任务入口
- `/payment` surface（原 `/billing/pay/*`、`/billing/recon/export`）与 admin 支付充值面

### 1.2 本次落档的边界

`backend/capability/payment/api/` 已建立为 payment 对外合同边界：

- `Pay`：`CreateOrder` / `HandleNotify` / `Reconcile` / `ExportCSV`
- `Maintenance`：`RetryPaymentNotifications` / `CloseExpiredOrders`
- DTO：`PaymentOrder` / `Product` / `Notification` / `ReconcileReport`
- 端口：`Payments` / `ShopProduct` / `Gateway` / `Patrol` / `Creditor` / `CommissionSink`
- 合同错误哨兵：`ErrInvalidRequest` / `ErrIllegalTransition` / `ErrNotFound` /
  `ErrLimitExceeded` / `ErrSignatureInvalid` / `ErrStoreUnavailable`

payment DTO 不引用 billing api 类型；billing 适配器在 assembly 做 DTO 翻译。

## 2. 关键决策

### 2.1 跨表同事务不可再用：幂等入账合同

拆包后 payment 与 billing 不再共享一个 store，原
`Payments.CommitPaid`（在同一事务里写支付订单行 + 账本入账行）**不可再用**。

新链路（设计定型，见 `payment/api/contract.go` 的 `TopupCredit` / `CreditResult` /
`Creditor`）：

1. 回调先过证据校验（金额、币种、trade_no，见 `internal.ValidatePaidEvidence` 的既有规则）。
2. payment 经注入的 `Creditor.CreditTopup(ctx, TopupCredit)` 调 billing 账本入账。
   - 引用键固定为 `payment:<orderID>`；重复调用同一引用键返回**已入账结果**，
     绝不写第二行账本。
   - 入账能力归 billing；payment 不自算单价、不自写账本。
3. 入账成功后 payment 再 `Advance` 把订单从 `pending` 推进到 `paid`（条件更新）。
4. **重试与对账补记**：回调收件箱（`payment_notifications`）按既有 15s、最多 20 次
   重试契约重放；`Creditor` 的引用键幂等保证重放不双记。T+1 对账把 provider 结算与
   本地已付订单比对，`missing_credit` 类条目即“本地订单未入账”的补记信号；补记仍走
   同一个 `CreditTopup` 幂等入口。
5. 不再有跨 store 的单事务：入账与订单推进分别提交；靠引用键幂等 + 收件箱重试 +
   对账补记兜底，目标是**不双记、不丢账**。

> 注意：账单侧 `Creditor` 落点（billing api 暴露的幂等入账方法）尚待落地，见 §6 遗留。

### 2.2 返佣触发解耦：窄端口 / eventbus，不依赖新 affiliate 包

payment 内部不再直挂 referral adapter。改为经注入的 `CommissionSink.RecordCommission`
（合同 `CommissionRequest`）触发返佣：

- 本分支 assembly 把该端口适配到 billing 现有 referral 流程；
- 未来 affiliate 能力包只替换这层适配器，**不改 payment 端口**；
- payment 分支**不 import** 尚不存在的 affiliate 包（该线在另一 worktree 并行施工）。
- 现有 referral 代码不在本线搬迁；本线只切断 payment→referral 的直接依赖并改走端口/事件。

### 2.3 api.Shop 混轴拆分

原 billing `api.Shop` 同时混了兑换码（wallet 留用）与充值商品（payment 用）。拆包后：

- 兑换码端口（`PublishBatch` / `PublishBatchThen` / `ClaimCode`）归 billing；
- 商品端口（`Product`）归 payment，即 `payment/api.ShopProduct`。
- billing `api.Deps` 随之瘦身（支付/商品/网关/对账端口归还 payment 或入账方）。

### 2.4 公开面收敛

- 维护/巡检入口收敛为 `payment/api.Maintenance` 窄接口与 api DTO；
- Module 只实现对外合同接口，不外漏内部子包类型（不再返回
  `order.ReviewStats` / `refund.ScanResult` 这类内部结果类型）；
- 公告面只导出接口、DTO 值类型、常量、错误分类，不导出实体/ORM/可变全局。

### 2.5 前端边界

仓库 `web/src/capabilities/` 现状只有 `assets`、`identity`，**没有** billing/payment 前端代码，
因此本线不搬迁任何前端页面/适配器，也不为无消费面造假页。后续前端按 §7.12/§7.13：
`features/<域>/model/ports.ts` 端口与后端能力包对外合同一一对应，适配器只做 DTO 与
错误分类翻译；能力包 DTO 留在能力包，不下沉 foundation。

## 3. 表与迁移

### 3.1 新建迁移

`backend/migrations/00046_payment.sql`（owner = `payment`），含五张表与其既有索引：

- `topup_products`（含 `kind` / `storage_bytes` / `storage_days` / `per_user_limit`，
  这些原在 00011 的 ALTER 已折叠进建表语句）
- `payment_orders`（含 `trade_no` / `paid_cents` / `pay_url` 与对应唯一索引）
- `payment_notifications`（含 `attempts` / `next_attempt_at` / `last_error` /
  `provider_order_id`）
- `payment_reconciliation_runs`
- `payment_reconciliation_items`

### 3.2 调整 / 删除的迁移

- `00005_billing.sql`：移除支付五表与两张死表，仅保留 billing 账本、usage 订单、
  redeem、referral 表及其索引。
- `00011_billing.sql`：已删除。其 `payment_orders` / `payment_notifications` /
  `topup_products` 的列变更已折叠进 `00046_payment.sql`。
- `00014_billing.sql`：已删除。其 `payment_notifications.provider_order_id` 列已折叠进
  `00046_payment.sql`。
- 无跨域 `REFERENCES` / `FOREIGN KEY`（G6 复核 0 findings）。

### 3.3 死表核实证据

`model_pricings`、`payment_provider_configs`：

- 在 `backend/**/*.go` 全量检索，除 `migrations/migrations_test.go` 的建表清单外，
  **无任何 Go model / store / 业务引用**；
- `assembly/slice1.go` 与 `assembly/oauth_providers_internal_test.go` 里的
  `oauthProviderConfig` / `ProviderConfig` 是 identity OAuth 配置，与
  `payment_provider_configs` 无关；
- 仓库为 greenfield、无存量数据，故按无存量**删除**（未迁给其他 owner）。

## 4. ownership 变更

`backend/migrations/ownership.txt`：

| 表 | 旧 owner | 新 owner |
| --- | --- | --- |
| `topup_products` | billing | payment |
| `payment_orders` | billing | payment |
| `payment_notifications` | billing | payment |
| `payment_reconciliation_runs` | billing | payment |
| `payment_reconciliation_items` | billing | payment |
| `model_pricings` | billing | （删除） |
| `payment_provider_configs` | billing | （删除） |

billing 表保持 `credit_accounts` / `credit_ledger_entries` / `billing_orders` /
`redeem_batches` / `redeem_codes` / `referral_profiles` / `referral_bindings` /
`referral_commissions`。

`migrations_test.go` 的建表清单同步：移除两张死表，保留支付五表。

## 5. 测试证据

命令均在 worktree 内、分支 `feat/payment-extraction` 执行（未 push、未合 main）：

| 命令 | 结果 |
| --- | --- |
| `go build ./...` | exit 0（后端编译通过） |
| `go vet ./capability/payment/...` | exit 0（payment 包静态检查通过） |
| `go test -count=1 ./migrations/...` | `ok`（约 2.5s），建表 / 幂等 / 版本台账通过 |
| `go test -count=1 ./capability/billing/...` | 全部 `ok`（baseline，含其现存 payment 子包、store、order、refund、referral、wallet、surface） |
| `go test -count=1 ./scripts/arch/...` | exit 0（G1–G8 守卫通过，G6 迁移所有权 0 findings） |

> 说明：本轮 payment 侧新增的 `internal` / `store` / 门面 `T` / `Module` **尚无对应 Go 测试**；
> 它们随 `go build` 与 `go vet` 编译通过，但未被单测/契约测试/隔离构建（G7）验证，见 §6。
> billing 基线两条历史问题（`G8 ops.go` `time.After`、`G2 export-agent-tool-schema` 引入
> `agent/route`）本轮未复现 FAIL；若后续守卫报出，按基线既有问题处理，不计本线引入。

本轮改动文件：`migrations/00005_billing.sql`、`migrations/00046_payment.sql`、
删除 `00011_billing.sql`/`00014_billing.sql`、`migrations/ownership.txt`、
`migrations/migrations_test.go`，以及 `capability/payment/` 下新增
`api/{contract,deps,errors}.go`、`internal/logic.go`、`store/{store,notifications}.go`、
`store/internal/query/query.go`、`payment.go`、`module.go`。

前端：本线无 web 文件改动，未重跑 web typecheck（无受影响面）。

## 6. 遗留 / 未验证项（如实记录）

### 6.1 本轮已落地（编译 / vet / 守卫通过，缺测试）

- `capability/payment/internal/logic.go`：状态词表、品类、对账分类器、纯校验与重试时间表。
- `capability/payment/store/`：五表（`topup_products` / `payment_orders` /
  `payment_notifications` / `payment_reconciliation_runs` / `payment_reconciliation_items`）
  的独立 `WrapSQL` 适配器与收件箱方法；不共享 `sqlkit` / 通用 Repository。
- `capability/payment/payment.go`：根门面 `T`，下单 / 回调入账 / 对账 / 关单；
  入账经注入 `Creditor`、返佣经注入 `CommissionSink`，不 import affiliate。
- `capability/payment/module.go`：`Module` 实现 `api.Pay` + `api.Maintenance`，
  唯一构造 `New(deps api.Deps)`；收件箱重放、关过期单、CSV 转义落在 Module 层。

> 上述四组尚未写单测 / 契约测试；store 适配器未对真实（或 SQLite 迁移后）库跑过；
> 未做 race；G7 隔离独立 build 未验证。

### 6.2 尚未完成（下一轮）

1. **billing 物理瘦身未落地**：billing 仍保留其 `payment` 子包、支付 store 方法、
   `api.Deps` 支付/商品/网关/对账端口与 notify/export surface；`api.Shop` 兑换码/商品
   混轴的 Go 拆分未做。本轮对 billing 源码的试改已回退到 baseline，未在分支留下半截
   实现。
2. **入账合同账单侧落点**：billing api 需暴露 `Creditor` 对应的幂等入账方法
   （引用键 `payment:<orderID>`，重复返回已入账结果）；payment 侧经注入端口调用，
   账单侧落点尚未实现。
3. **装配接线**：`assembly/slice1.go` 尚未构建 payment Module；`Creditor` 注入
   billing 账本、`CommissionSink` 注入 referral 适配层待接；`maintenance.go` 的
   关过期单 / 对账 / 回调重试任务尚未从 `graph.Billing` 改指 payment。
4. **payment surface**：`/payment`（原 `/billing/pay/notify`、`/billing/recon/export`）
  与 admin 支付充值面尚未在 `capability/payment/surface/http` 落地；路由命名待按
   既有消费面确定。
5. **契约测试拆分**：billing `api/contracttest` 仍捆绑 `Pay`；需拆出 payment 契约测试，
   billing 侧只跑 Quoter/OrderManager/Wallet；原始 `billing/payment/*_test.go`、
   收件箱重试 / 对账补记 / 幂等不双记的用例尚未迁到 payment。
6. **assembly / store 测试迁移**：`billing_surface_test`、`maintenance_jobs_test`、
   `maintenance_notify_test`、`billing_backfill_test`、`notify_retry_sqlite_test.go`、
   `pg_live_*` 等仍按 billing 承载支付编写，待搬迁后同步；本轮未改这些测试。
7. **隔离构建（G7）/ race**：payment 完整包独立 build、race、逐域 job 待补齐。
8. **前端**：无现存支付/充值前端；后续按 §2.5 建能力包适配器，本线未造假页。

### 6.3 已知未验证

- payment store 适配器与门面的正确性：仅编译/静态检查通过，**无运行证据**。
- 回调重试 / 对账补记 / 幂等不双记不丢账：链路设计定型，但未被测试覆盖。
- billing 基线历史问题（G8 `ops.go`、G2 `export-agent-tool-schema`）不在本线处置范围。

### 阻塞与边界

- 未改动主工作区 `F:\Trae projects\bashArt-greenfield`（他人未提交 WIP）；全部操作在
  worktree `F:\Trae projects\bashArt-greenfield-wt-payment` 内。
- 未 push、未合 main；仅本地提交本线路径。
- 死表删除基于 greenfield 无存量前提；若后续发现存量数据，需改为迁移给真正 owner。
