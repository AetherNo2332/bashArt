# payment 能力包拆出（2026-12-18）

> 本文件是 payment 线拆出的施工记录与裁决。真相源仍为 `docs/design/gen2/` 定稿；
> 本文件只记录本线范围、决策、表与迁移、ownership 变更、测试证据与遗留项。
> 未改动公共台账与其他设计文件。
>
> **合并后状态注记（2026-12-18）**：本文件是 payment 分支独立施工时的历史记录，其中若干
> 名称/归属已被随后与 `feat/affiliate-extraction` 的合并取代：
> - 迁移 `00048_payment.sql` 合并后更名为 **`00048_payment.sql`**（`00046` 被主分支
>   `00046_mail.sql` 占用，`00047` 为 `00047_affiliate.sql`）；
> - 返佣（referral）规则、表与 HTTP 已归 `capability/affiliate`：`00005_billing.sql` 与
>   `ownership.txt` 不再含 `referral_*`，billing 只保留账本/usage 订单/定价/退款/redeem；
>   `billing.CommissionForOrder` 与 `billing.TopupPaid` 钩子已移除，佣金由 affiliate
>   `CommissionForOrder` 承担，payment `CommissionSink` 在 assembly 适配到 affiliate；
> - `assembly` 现同时接 mail/affiliate/payment，`payment` 仍不直接 import billing/affiliate；
> - 本文 §5/§7/§8 的测试输出与 key 数（2204）为当时分支记录；合并后生成数为 2203 keys × 2 locales。
>
> **2026-12-27 口径注（X13）**：文中 `billingCreditor`（`TopupCredit`→`TopupEntry`）/ `billingCommissionSink` 的「薄转发适配器」是历史状态；现行口径为 `type X = 提供方api.X` 别名，不再维持同形副本（见 `admin-rulings-2026-12-24.md` §1 X13 存量清项）。
> 合并冲突处理、最终验证与主工作区落位见 `affiliate-payment-integration-2026-12-18.md`。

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
- ~~referral 返佣资料与佣金行（`referral_profiles`、`referral_bindings`、`referral_commissions`）~~
  （payment 线独立施工时的临时归属；合并后已迁至 `capability/affiliate` / `00047_affiliate.sql`）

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

（合并后实际接线：`CommissionSink` 由 assembly 适配到 `affiliate.Module.CommissionForOrder`；
`CommissionRequest` 精简为 `ReferredUserID` / `OrderID` / `BaseMicrocredits`；billing 旧 referral
路径与 `TopupPaid` 端口已删除。）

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
  redeem 表及其索引（合并 affiliate 后 `referral_*` 三表也已移出至 `00047_affiliate.sql`）。
- `00011_billing.sql`：已删除。其 `payment_orders` / `payment_notifications` /
  `topup_products` 的列变更已折叠进 `00048_payment.sql`。
- `00014_billing.sql`：已删除。其 `payment_notifications.provider_order_id` 列已折叠进
  `00048_payment.sql`。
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

billing 表在合并后保持 `credit_accounts` / `credit_ledger_entries` / `billing_orders` /
`redeem_batches` / `redeem_codes`（`referral_*` 三表已归 `affiliate`，见顶部注记与
`affiliate-payment-integration-2026-12-18.md`）。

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

## 6. 遗留 / 未验证项（历史记录，已被 §7 checkpoint 交接取代）

> 本节描述的是上一轮（a512973e8 之前）的未完成状态；当前真实状态以 §7 为准。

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

## 7. WIP checkpoint 交接（2026-12-18，分支 feat/payment-extraction）

> 本节是交接给下一个短上下文子 agent 的真实状态。§6 为历史记录。所有命令在 worktree
> `F:\Trae projects\bashArt-greenfield-wt-payment` 内、后端根 `backend/` 执行；未 push、
> 未合 main；未碰主工作区 `F:\Trae projects\bashArt-greenfield` 与 `wt-affiliate`。

### 7.1 基线与提交

- 交接前基线 HEAD：`a512973e8706b8cc2866770ef528b6c4c43929a9`（短 `a512973e8`）。
- 本 checkpoint 为本地 WIP 提交；提交后实际 hash 见 §7.6 末尾回填。
- 上一轮已提交：`19472fa76`（迁移/ownership/api 合同）、`a512973e8`（payment internal 规则、store 适配器、门面 Module）。

### 7.2 已完成（本轮真实运行证据）

| 命令 | 真实结果 |
| --- | --- |
| `go build ./...` | exit 0（后端编译通过） |
| `go vet ./...` | exit 0（含测试文件静态检查通过） |
| `go test -count=1 ./capability/payment/...` | `ok`：module 0.627s、store 0.518s、surface/http 0.101s |
| `go test -count=1 ./capability/billing/...` | 全部 `ok`（含 store 19.455s） |
| `go test -count=1 ./assembly/...` | `ok`：assembly 63.516s、assembly/contracttest 0.096s |
| `go run ./scripts/arch` | **G6 migration-ownership 0 findings；G7 isolated-build 0 findings**；其余 findings 见 §7.5 |

payment 自有测试覆盖：下单回放幂等、回调入账一次且回放不二次入账、证据不匹配拒绝、
关闭回调关单、收件箱重试后入账一次、关过期单退库存、对账 matched/missing_order + CSV
表头与公式净化、两段式补偿重试不双记；store 侧 6 个 SQLite 真库用例（商品读取、
Create 预留库存幂等、Advance 关单退库存与非法转换、Expired/Active、对账同日替换、
收件箱 upsert/due/processed）。

### 7.3 写域文件清单（本轮改动，均在 `backend/`）

**billing 源码瘦身（modified）**

- `capability/billing/api/contract.go`：删 Pay 接口与 PaymentOrder/Product/Notification/ReconcileReport DTO；保留 CommissionRequest；新增入账落点 `TopupEntry{UserID,OrderID,ReferenceKey,AmountMicrocredits,Memo}` 与 `TopupResult{AvailableMicrocredits,AlreadyCredited}`。
- `capability/billing/api/deps.go`：删 Payments/Gateway 接口、Shop.Product 方法、Patrol.ActivePayments/RecordReconciliation、Deps.Payments/Gateway/Provider；Shop 仅留 PublishBatch/PublishBatchThen/ClaimCode。
- `capability/billing/api/errors.go`：删 ErrSignatureInvalid。
- `capability/billing/module.go`：删 payment 方法/字段；新增 `CreditTopup(ctx, TopupEntry)`（entry_type=`payment_topup`，reference key 幂等，重复返回 AlreadyCredited）与 `CommissionForOrder(ctx, orderID, referredUserID, base big.Int)` 转发 referral 门面。
- `capability/billing/store/store.go`：删全部 payment/对账 SQL 与扫描助手。
- `capability/billing/facade.go`：删 Pay 别名，包注释更新。
- `capability/billing/surface/http/handler.go`：删 Pay 字段/notify/export 路由。
- `capability/billing/api/contracttest/contracttest.go`：内存 fake 与 payment 用例瘦身。
- 测试同步清理：`store/store_test.go`、`store/sqlite_test.go`、`store/audit_hooks_sqlite_test.go`、`surface/http/handler_test.go`、`surface/http/admin_audit_test.go`。
- 四个 internal/logic.go（order/referral/refund/wallet）：各把 ErrSignatureInvalid 移出 StoreError sentinel 列表（1 行）。

**billing 删除（deleted）**

- `capability/billing/payment/` 整目录（internal/logic.go、logic_test.go、payment.go、payment_test.go）。
- `capability/billing/store/notifications.go`、`store/notify_retry_sqlite_test.go`、`store/billing_backfill_sqlite_test.go`。
- `capability/billing/notify_retry_test.go`。

**assembly（modified）**

- `assembly/slice1.go`：Slice1 加 `Payment *payment.Module`；`wirePayment` 建 store→module→handler；适配器 `paymentGateway`（fail-closed）、`billingCreditor`（TopupCredit→TopupEntry 薄转发）、`billingCommissionSink`（→CommissionForOrder）；exact 路由挂载优先于 billing prefix mux。
- `assembly/maintenance.go`：nil guard 加 Payment；`billing_close_expired`/`billing_reconcile`/`billing_notify_retry` 三任务改指 `graph.Payment`（job 名/lease key 保留 billing 前缀）。
- `assembly/maintenance_jobs_test.go`：剥 payment 用例，补回 mapBackoff/newMapBackoff 与 noopBillingAuditSink 测试替身。
- `assembly/billing_surface_test.go`：删 notify/export 用例，保留 declare-settle 辅助函数。
- `assembly/billing_refund_restore_test.go`：两个 restore 测试 fixture 补四个 token 价格（基线既有失败修复，见 §7.5）。

**assembly 删除（deleted）**

- `assembly/billing_backfill_test.go`、`assembly/maintenance_notify_test.go`（纯 payment 行为，迁入 payment 包）。

**payment 本轮新增（untracked，待随 checkpoint 提交）**

- `capability/payment/module_test.go`：8 个模块流程用例（package payment_test，真实 SQLite store + scriptedGateway/memoryCreditor/memoryCommission 替身）。
- `capability/payment/store/sqlite_test.go`：6 个 SQLite 真库用例。
- `capability/payment/surface/http/handler.go`（上一轮骨架已在 a512973e8；本轮补 `handler_test.go`）：notify/export 两条路由，admin gate，CSV 流式导出。
- 已在 a512973e8 落地：`api/{contract,deps,errors}.go`、`internal/logic.go`、`store/{store,notifications}.go`、`store/internal/query/query.go`、`payment.go`、`module.go`。

### 7.4 未完成清单（按三线）

**A. 测试迁移**

1. `assembly/pg_live_billing_test.go`（约 283/317/336 行）与 `assembly/pg_live_notify_retry_test.go`（全文件）仍引用已删 billing 支付类型/方法：`billingapi.PaymentOrder`/`billingapi.Notification`、`graph.Billing.CreateOrder`/`HandleNotify`、`store.DueNotifications`/`RecordNotificationFailure`。两文件带 `//go:build pg_live`，默认 build/vet/test 不编译、未阻塞默认编译；需迁到 payment module 类型与 `graph.Payment` 后在 pg_live runner 跑（需 PG 环境）。
2. payment 暂无独立 `contracttest/`；billing `api/contracttest` 已去掉 Pay/Shop/TopupProduct 相关用例。
3. 未跑 `go test -race`；G7 逐包独立 build/test 未手动复核（守卫脚本当前 0 findings 为其默认口径）。

**B. 装配合同**

1. 当前 assembly 用薄转发适配器：`billingCreditor`（TopupCredit→billing TopupEntry）、`billingCommissionSink`（→CommissionForOrder）。billing Module 先建、payment 注入持指针适配器，无循环依赖。
2. 未做零适配器直注；需复核 Creditor 端口形状与 billing `CreditTopup` 合同是否对齐（identity 判例：业务中立纯值才可下沉 foundation，能力包 DTO 留各自 api）。
3. 路由仍保留旧 wire 路径 `/billing/pay/notify`、`/billing/recon/export`；是否最终迁 `/payment/...` 取决于后端既有路由与前端消费面（前端目前无消费面，见 C）。

**C. 前端 admin**

1. `web/src` 现状：无 billing/payment 能力包前端代码；`web/src/capabilities/` 仅 assets、identity。
2. admin 存在占位配置组 `payments`（`features/admin/model/configs/registry.ts:268-278`，route `/admin/payments`），端口 `listPayments()` 由 `features/admin/api/unavailable-ports.ts:38` 的 `emptyPage` 兜底，**不是真实适配器**。
3. 待做：按 §7.12/§7.13 建 `web/src/capabilities/payment/`（合同 DTO/端口/真实适配器 + 窄测），接 admin `listPayments`；不得造假页。`features/account/ui/referral-page.tsx` 属 referral 线，不属本线。

### 7.5 已知失败 / 风险（守卫真实输出，不隐瞒）

- **G6 0、G7 0**（本次目标）。
- **基线既有（非本线引入，本线不处置）**：
  - G8 `capability/agent/surface/http/ops.go:372` `time.After`。
  - G2 `cmd/export-agent-tool-schema/main.go:16` import `agent/route`。
- **本线新增守卫发现（下一轮必修）**：
  - G1/G5：`capability/payment/internal` 没有 `<sub>.go` 门面文件；`logic.go` 直接导出 16 个纯函数（ValidateCreate/ValidateNotification/ValidateParsed/ValidatePaidEvidence/NextNotifyAttempt/Expired/ValidateDay/Classify/Item/Invalid/LimitExceeded/NotFound/StoreError 等），违反"只有 <sub>.go 可导出、其余落 internal/"。
  - G2：`module_test.go:15` 直接 import `capability/payment/store`（测试装配直连实现边，守卫判 illegal implementation edge）。
  - G3：`payment.go` 门面引用 `api/deps.go` 的 6 个端口接口（Payments/ShopProduct/Gateway/Patrol/Creditor/CommissionSink）与 `Deps`；G3 允许引用面仅 assembly/module.go/contracttest，门面持端口越界。
  - observe 级（不判红，既有 advisory）：`modules/project`、`modules/workbench` 的 AuditSink 与 logicalmodel/channeladmin Audit 同形。
- **两条 billing restore 测试**：`TestRestore_RequiresAdminAndRecomputesWithinChargeLimit`、`TestRestore_ReplayIsIdempotent` 在基线 a512973e8 即失败（`order: input token usage has no frozen input token price`）。本轮在 fixture 补 `InputTokenPrice/CachedTokenPrice/CacheWriteTokenPrice=1`（输出价 1，计费 ≥200 被 charge limit 截断到 200、退款 300，断言不变）；assembly 全量已通过。属基线既有问题的测试夹具修复，不是新行为。

### 7.6 接手后测试 checklist（逐条跑并留真实输出）

1. `go build ./...`、`go vet ./...`
2. `go test -count=1 ./capability/payment/... ./capability/billing/... ./assembly/...`
3. `go test -race`（可行范围；payment 回调/收件箱/对账两段式补偿路径优先）
4. `go test -count=1 ./migrations/...`
5. `go run ./scripts/arch`：记录 G6/G7 与本线新增 G1/G2/G3 清单；基线 G8/G2 两条如实标注。
6. pg_live tag 下编译并跑 `pg_live_billing_test.go`、`pg_live_notify_retry_test.go`（需 PG 环境；当前未跑）。

> checkpoint commit：本分支 `feat/payment-extraction` HEAD（即 `git log -1` 所示本次 WIP 提交；
> 基线前一提交为 `a512973e8`）。提交摘要含 "billing slim, payment module/store/surface, assembly wiring"。

### 7.7 未决问题

- 路由命名：旧 `/billing/pay/notify`、`/billing/recon/export` vs 新 `/payment/...`，待前端消费面确定后统一。
- billing `TopupEntry`/`TopupResult` 与 payment `TopupCredit`/`CreditResult` 是否可零适配器直注（参照 identity 判例）；当前为 assembly 薄转发适配器。

## 8. 三线收口与最终验证（2026-12-18）

> 旧长上下文 payment 子 agent 已按用户指示停止并结束；剩余工作拆给三个短上下文子 agent，在从 `2d93a2636`
> 建出的隔离 worktree 内按写域并行完成，随后由 organizer 依次 cherry-pick 回 `feat/payment-extraction`
> 并做集成后复验。仅本地提交，未 push、未合 main；未触碰主工作区与 `wt-affiliate`。

### 8.1 本分支提交序列

| 提交 | 来源分支（原提交） | 范围 |
| --- | --- | --- |
| `2d93a2636` | `feat/payment-extraction`（旧子 agent WIP checkpoint） | billing 瘦身、payment module/store/surface、assembly 接线、payment 窄测、§7 交接 |
| `ef4fd635a` | A 线 `feat/payment-tests`（`acc972adc`） | **测试与守卫卫生**：仅 `backend/capability/payment/**` |
| `15c77af39` | B 线 `feat/payment-wiring`（`3bf1228ac`） | **装配 / 合同 / pg_live 测试迁移**：`backend/assembly/**` + `payment/api/contracttest/**` |
| `f29c956d4` | C 线 `feat/payment-web`（`1d8abcf57`） | **前端 admin**：仅 `web/src/**` |
| 本节所在提交 | `feat/payment-extraction` | 仅本文档更新（§8 收口落档） |

### 8.2 A 线（测试与守卫卫生）已落地

- 旧 `payment/internal/logic.go` 平移为 `payment/checkout/` 不变量子包：`checkout/checkout.go` 为唯一门面（本地窄端口 + `New(deps Deps)` + 下单/回调入账/对账/重试清扫/关过期单/CSV 渲染），`checkout/internal/logic.go` 为纯规则内脏；根 `payment.go` 改为 `facade.go` 仅别名；`module.go` 仅装配 `api.Deps → checkout.Deps` 并转发，公开合同与 `New(deps api.Deps)` 不变。
- 删除旧 `internal/`、`payment.go`、根 `module_test.go`（G2/G3 违规 harness）；新增 `checkout/checkout_test.go`（fake 端口覆盖原模块全部流程）与 `checkout/internal/logic_test.go`（重试预算、过期窗口、对账分类、哨兵 wrap）。
- `store/sqlite_test.go` 补 `PaidOn` 业务日窗口真库用例；`ActivePayments` 从 payments 端口移除（属 patrol）。
- 覆盖确认：回调幂等入账与回放不二次入账/不重复记佣、收件箱首败入箱→清扫补发→二次清扫零重放、关过期单退库存/保留新单、对账 matched/missing_order 与 CSV 表头/公式净化/金额币种单号状态不匹配、两段式补偿首败挂起→重试落账一次不双记。billing/store 既有 SQLite 用例 40+ 全绿。

### 8.3 B 线（装配 / 合同 / 测试迁移）已落地

- 新建 `backend/capability/payment/api/contracttest/contracttest.go`：`Run[T any](t, newPayment)` 零 IO 内存 fake，7 个用例（下单/幂等重放、回调一次入账与回放不双扣、证据不符拒付、关单、对账 CSV 匹配/缺单+公式消毒、收件箱重试入账一次、关过期单释放库存）；`assembly/slice1_wiring_test.go` 已接入支付合同套件。
- `assembly/pg_live_billing_test.go`、`assembly/pg_live_notify_retry_test.go` 迁至 `paymentapi`/`paymentstore`/`graph.Payment`，删对已删 billing 支付类型的引用；`maintenance.go` 注释改指 payment（job/lease 名称保留 `billing_*` 前缀）。
- 复核结论：`wirePayment` 经 `WrapSQL` 注入 store，gateway 适配器 fail-closed（无 provider 时不打开支付/不拉结算）；`payment` 不 import `billing`/`affiliate`；`billingCreditor`/`billingCommissionSink` 仅做 DTO 映射、未重算任何能力规则，因两侧 DTO 为各自 `api/` 命名类型、按 §3.3 不能零适配器直注，薄转发为正确形状；**路由保留旧 wire 路径** `POST /billing/pay/notify`、`GET /billing/recon/export`（payment handler 自身模式、已有装配测试引用、前端暂无新消费面，不造无消费面路由）。
- `billing/api/contracttest` 复核已不含任何 payment 契约，只剩 billing 自身 Quoter/OrderManager/Wallet/Patrol。

### 8.4 C 线（前端 admin）已落地

- 检索确认真实端点：payment 后端只挂 `POST /billing/pay/notify`（provider 签名回调，浏览器不调用）与 `GET /billing/recon/export?day=YYYY-MM-DD`（admin 鉴权、返回 `text/csv` 字节流）；`api.Pay` 无 List 方法、无订单/账本/兑换码列表路由。因此 admin 的 `listPayments` / `listCreditOperations` / `listRedemptionCodes` 均无真实后端支撑，继续沿用 fallback 空态，**未造假页、未造假成功**。
- 新建 `web/src/capabilities/payment/`（`contracts.ts`/`ports.ts`/`adapter.ts`/`adapter.test.ts`/`index.ts`）：只做真实存在的对账 CSV 导出轴 `exportCsv({day}) → Blob`，走 `GET /billing/recon/export`，`credentials: include`、`AbortSignal` 透传、按 status/code 分类错误；不镜像未序列化的 `ReconcileReport` JSON DTO。
- 新建 `web/src/app/adapters/payment-runtime.ts`、`payment-admin-ports.ts`，接 admin 端口 `exportPaymentReconciliationCsv`（非真实端点轴沿用 fallback）；`route-modules.ts`/`features/admin/model/ports.ts`/`unavailable-ports.ts`/`adapters.test.ts` 同步。
- 遗留：admin 配置动作按钮目前无 action handler，导出 seam 端口已接通但暂无 UI 触发点；`exportPaymentReconciliationCsv` 返回 `Promise<Blob | null>` 带 1 条 advisory G24（与现有 `exportConversation` 先例一致）；待真实列表端点补齐后 `listPayments` 等才能出数。

### 8.5 集成后最终验证（真实输出，worktree `wt-payment`）

| 命令 | 真实结果 |
| --- | --- |
| `go build ./...` | exit 0 |
| `go vet ./...` | exit 0 |
| `go test -count=1 ./capability/payment/...` | 全部 `ok`：checkout 2.5s、checkout/internal 1.4s、store 3.1s、surface/http 1.3s（根/`api`/`api/contracttest` 无独立测试文件，contracttest 经 assembly 调用） |
| `go test -count=1 ./capability/billing/...` | 全部 `ok`（14 个含测试的包，store 23.7s） |
| `go test -race -count=1 ./capability/payment/...` | 全部 `ok`，无 DATA RACE（checkout 13.6s、store 27.8s、surface/http 12.1s、internal 2.5s） |
| `go test -count=1 ./assembly/... ./migrations/... ./scripts/arch/...` | 全部 `ok`：assembly 67.6s、assembly/contracttest 0.2s、migrations 3.2s、scripts/arch 0.1s |
| `go test -tags pg_live -count=1 -run '^$' ./assembly/...` | 编译通过 exit 0（`no tests to run`）；**无 `BASHART_TEST_PG_DSN`，未执行真实 PostgreSQL 用例**，SQLite 证据不等价 PG 验收 |
| `go run ./scripts/arch` | **G1=0、G3=0、G4=0、G5=0、G6=0、G7=0**；仅剩基线 2 条：G2 `cmd/export-agent-tool-schema/main.go:16`、G8 `capability/agent/surface/http/ops.go:372`（均非本线引入）；advisory 仅观测（含 `capability/payment/checkout` 导出 3 符号/6 方法，非闸门） |
| `bun run typecheck`（`web/`） | exit 0 |
| `bun run guard`（`web/`） | 通过（774 文件），无硬判 finding；仅既有 advisory G24/G22 等与 payment 导出端 1 条 advisory G24 |
| `bun test --isolate src/capabilities/payment/adapter.test.ts src/app/adapters/adapters.test.ts` | 14 pass / 0 fail，51 expect |
| `bun run build` | 成功（✓ built in 2.50s）；`dist/` 已清理，不入库；`node_modules` 不入库 |

- 已知基线问题（未在本线处理，如实登记）：Windows 本机 `bun run i18n:check` 因 worktree 签出 CRLF 与 LF 生成物逐字节漂移而失败（`2d93a2636` 基线即存在；`bun run i18n:gen` 后一致 2204 keys × 2 locales，未纳入提交）；全量 web 单测唯一失败同为该 i18n 逐字节检查；`modules/canvas/node` 声明生成物与 `cmd/export-agent-tool-schema` 的 `TOOL_SCHEMA.json` 过期、pg_live 基线既有 `notifyGateway` 未定义（B 线已随迁移重建夹具，当前 `-tags pg_live` 编译通过）。
- 仍未完成 / 下一步：真实 PG live 用例执行（需 PG 环境）；admin 导出动作 UI 触发点与 payment 真实列表读端点（需后端先扩合同）；路由 `/payment/...` 迁移（待消费面确定）；i18n 行尾基线问题；payment 分支与 affiliate 分支已于 2026-12-18 合入 `feat/canvas-greenfield-capability-wiring`（合并后 commit `50f4384ef`，冲突处理与验证见 `affiliate-payment-integration-2026-12-18.md`）。
