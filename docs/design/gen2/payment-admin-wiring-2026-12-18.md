# admin 支付 / 账本 / 兑换码读面接线方案（2026-12-18）

> 范围：把 `affiliate-payment-integration` 遗留的三项收口——admin 导出无 UI 触发点、
> admin 支付 / 账本 / 兑换码列表空态（后端缺 List 合同与端点）、payment 路由命名未迁——
> 落到新项目 `capability/*` + `modules/*` + `web/src/capabilities/*` + `features/admin` 的
> 分包与端口架构上。老项目 `open-ai-canvas-pr3` 只读侦察，不迁代码、不迁 AntD 形态、
> 不建兼容层（AGENTS §1.2）。
>
> 现状依据：`payment-extraction-2026-12-18.md` §8.3/§8.4/§8.5、
> `affiliate-payment-integration-2026-12-18.md` §6、`docs/build/recon/2026-12-16-page-recon/06-admin.md`。

## 0. 落地状态（2026-12-18，全部 7 项裁决已执行）

> 代码现状清单（正文保留裁决依据与新老对照；历史路由仅作对照，不再挂载）。

- **迁移**：`backend/migrations/00049_payment.sql` 给 `payment_orders` 增 `paid_at` / `credited_at`（`TEXT NOT NULL DEFAULT ''`）。
- **后端 payment**：
  - `backend/capability/payment/api/contract.go`：`AdminRead`（`ListOrders(ctx, OrderQuery)` / `ListReconciliations(ctx, ReconciliationQuery)` / `ListReconciliationItems(ctx, ReconciliationItemQuery)`）+ `OrderQuery`（含 `TimeField`）/`OrderPage`/`ReconciliationQuery`/`ReconciliationRun`/`ReconciliationPage`/`ReconciliationItem`/`ReconciliationItemQuery`/`ReconciliationItemPage`；`PaymentOrder` 增 `PaidAt`/`CreditedAt`。
  - `backend/capability/payment/records/`（`records.go` + `internal/`）：入参归一校验门面；`backend/capability/payment/store/queries.go`：`ListOrders` / `ListReconciliations` / `ListReconciliationItems`；`backend/capability/payment/store/store.go`：`PaidOn` 改按 `COALESCE(NULLIF(paid_at, ''), updated_at)`，`Advance` 写 `paid_at`/`credited_at`；`backend/capability/payment/checkout/checkout.go`：`pending → paid` 推进时写 `paid_at`，`CreditedMicrocredits > 0` 同次写 `credited_at`（无积分商品留空；重放直接返回已有订单，不覆盖时间）。
  - `backend/capability/payment/module.go` 实现 `AdminRead` 并转发 `records`；`backend/capability/payment/surface/http/handler.go`：`Deps` 增 `Admin api.AdminRead` + `AdminActor`，路由 `POST /payment/notify`、`GET /payment/admin/orders`、`GET /payment/admin/reconciliations`、`GET /payment/admin/reconciliations/{run_id}/items`、`GET /payment/admin/reconciliations/export`，admin 路由先过 `requireAdmin`。
  - `backend/assembly/slice1.go`：`wirePayment` 把 `module` 同时注入 `Pay` 与 `Admin`，挂 `out.Routes.Handle("/payment/", paymentHandler)`；旧 `/billing/pay/notify`、`/billing/recon/export` exact 路由已删（404 断言见 `backend/assembly/slice1_wiring_test.go`、`backend/capability/payment/surface/http/handler_test.go`）。
- **后端 billing**：
  - `backend/capability/billing/api/contract.go`：`AdminRead`（`AdminLedger(ctx, LedgerQuery)` / `ListRedeemBatches(ctx, RedeemBatchQuery)` / `ListRedeemCodes(ctx, batchID string, RedeemCodeQuery)`）+ `LedgerQuery`/`LedgerFilter`/`LedgerPage`/`RedeemBatchQuery`/`RedeemBatchPage`/`RedeemCodeQuery`/`RedeemCode`/`RedeemCodePage`；`RedeemBatch` 扩展 `RedeemedCount`/`Status`（`Status` 由已核销数派生：全核销 `redeemed`，否则 `active`）。
  - `backend/capability/billing/records/`（`records.go` + `internal/`）：`Deps.ResolveFilter` 注入 `wallet.ResolveEntryFilter`（`entry_type=income` 聚合口径单一真源）；`backend/capability/billing/store/queries.go`：`EntriesAll`（入参 `api.LedgerFilter`）/`ListRedeemBatches`/`ListRedeemCodes`；`backend/capability/billing/module.go` 实现 `AdminRead` 转发；`backend/capability/billing/surface/http/handler.go`：`GET /billing/admin/ledger`、`GET /billing/admin/redeem-batches`（与既有 `POST` 按方法分派）、`GET /billing/admin/redeem-batches/{id}/codes`，均过 live admin `requireAdmin`。
  - `backend/assembly/slice1.go` `wireBilling` 注入 `Admin`。
- **前端能力包**：
  - `web/src/capabilities/payment/`：`contracts.ts` 增管理员读面 DTO（`PaymentOrder`/`OrderPage`/`ReconciliationRun`/`ReconciliationPage`/`ReconciliationItem`/`ReconciliationItemPage` 与查询类型；big.Int 字段沿用 `number | string`）；`ports.ts` 拆 `PaymentReconciliationPort.exportCsv → Promise<Blob>` 与 `PaymentAdminReadPort`；`adapter.ts` 改打 `/payment/admin/*`。
  - 新建 `web/src/capabilities/billing/`：`contracts.ts`/`ports.ts`（`BillingAdminReadPort`）/`adapter.ts`/`index.ts`/`adapter.test.ts`。
- **装配**：`web/src/app/adapters/payment-admin-ports.ts`（`listPayments`/`listPaymentReconciliations`/`exportPaymentReconciliationCsv`）、`web/src/app/adapters/billing-admin-ports.ts`（`listCreditOperations`/`listRedemptionCodes`）、`web/src/app/adapters/billing-runtime.ts`、`web/src/app/routes/route-modules.ts`（`policysettings / assets / affiliate → payment → billing → 未接通回退` 组合链）。
- **admin 声明驱动动作**：`features/admin/model/types.ts` `ConfigAction.intent` + `AdminActionIntent = 'exportPaymentReconciliation'`；`model/action.ts`（`validateExportDay`/`previousBusinessDay`/`exportReconciliationFilename`/`actionDisabled`）；`hooks/use-admin-action.ts`（唯一 intent 策略表，经 `useDevice().download` 的 `DownloadPort` 下载并即时 revoke）；`ui/export-reconciliation-dialog.tsx`；`ui/config-list.tsx` 按 intent 绑定；`configs/registry.ts` `payments` 增导出动作与 `payment-reconciliations` 配置对象（`/admin/payment-reconciliations`）；`messages/{zh-CN,en-US}.ts` 各增 19 key 并重生成 `web/src/i18n/generated/registry.ts`。

## 1. 现状（2026-12-18 方案落地前代码事实）

| 项 | 新项目现状 | 缺口 |
| --- | --- | --- |
| admin 导出触发 | `features/admin/ui/config-list.tsx` 只渲染按钮文字，未绑 `onClick`，无任何 action handler；`exportPaymentReconciliationCsv` 已从 `capabilities/payment` 经 `payment-admin-ports.ts` 注入 | 声明驱动的动作执行机制 + 日期输入 + Blob 下载落点 |
| 支付订单列表 | `payment/api.Pay` 只有 `CreateOrder/HandleNotify/Reconcile/ExportCSV`；`payment/store` 只有 `Product/Find/Advance/PaidOn/Expired/ActivePayments/RecordReconciliation` 与收件箱方法；HTTP 只有 `POST /billing/pay/notify`、`GET /billing/recon/export` | 缺 admin 读合同 + 分页查询 + 路由 |
| 账本列表 | `billing/api.Wallet.Ledger` 按 `userID` 查单用户，HTTP `/billing/ledger` 显式拒绝跨账号；`store.Entries` 只按单 `user_id` 过滤 | 缺跨用户 admin 读合同 + 端点 |
| 兑换码列表 | `billing` 只有 `CreateRedeemBatch`（`POST /billing/admin/redeem-batches`）与 `Redeem`，无批次 / 单码列表，无禁用 | 缺批次 / 码列表读合同 + 端点（禁用另属写轴） |
| 路由 | payment 挂 `POST /billing/pay/notify`、`GET /billing/recon/export`（assembly exact 路由优先于 billing 前缀 mux） | 未按能力归属收敛到 `/payment/*` |

## 2. 老项目 pr3 侦察（只取行为，不取形态）

依据：`docs/build/recon/2026-12-16-page-recon/06-admin.md` §2 组 C / §7，
`open-ai-canvas-pr3` `backend/internal/handler/payment.go`、`payment_export.go`、
`finance_redemption_routes.go`、`web/src/pages/admin/payments/`、`services/api/{payments,wallet}.ts`。

| 老能力 | 老 wire / 行为 | 新项目处置 |
| --- | --- | --- |
| 充值订单分页 | `GET /admin/payments/orders`，筛选 `status/keyword/providerId/timeField(created\|paid\|credited)/from/to`，`page/pageSize`（默认 30） | **采纳**，收窄到新表已有列（见 §3.1） |
| 对账批次 / 明细 | `GET /admin/payments/reconciliations`、`GET /admin/payments/reconciliations/:id/items?result=`、`POST /admin/payments/reconciliations` 手工触发 | 只做**读**；手工触发后端已有 `Reconcile` 用例但本轮不开放写面，记债务 |
| 对账 CSV（3 条） | `/admin/payments/orders/export.csv`、`/reconciliations/export.csv`、`/:id/items/export.csv`；`Blob` 错误体解析、`AbortSignal` 透传、`no-store` + `nosniff` + `Content-Disposition` | 现有按日导出即 `reconciliations` 轴；订单 CSV / 批次 CSV 记债务，不一次造全 |
| 商品 / 渠道配置 / 支付设置 / 关单 / 查单 | `admin/payments/providers\|products\|settings`、`orders/:id/query\|close` | 新项目无多 provider 插件与配置表（`payment_provider_configs` 已删），**不迁**；关过期单由 maintenance 负责 |
| 积分运营 | `GET /admin/billing-orders` + `resolve/batch-resolve` + `admin/users/:id/credits/adjust` + 积分策略 | 拆轴：**流水读** ← billing 跨用户账本；**人工调账** ← 已有 `POST /billing/admin/grant`；usage 订单 resolve 属订单状态机 admin 写面，另轴记债务 |
| 兑换码 | `GET/POST /admin/redeem-batches`、`GET /:id/codes`、`POST /:id/disable`、`POST /:id/codes/:codeId/disable` | 本轮只做**批次列表 + 单码列表**；创建已在新 billing `POST /billing/admin/redeem-batches`；禁用（批量 / 单码）另立写轴 |
| 导出 10000 行上限 | 后端报 `400 bad_request` JSON Blob 错误 | 保留分类错误，不吞成空文件 |

不照搬：老 `payments-page.tsx` 的多 tab + AntD Drawer/Form + 前端状态堆叠；
新 admin 走声明驱动配置对象（每个列表一个 `AdminConfig`），危险写操作二次确认。

## 3. 后端接线

### 3.1 payment：新增 admin 读轴 `api.AdminRead`

位置：`backend/capability/payment/api/contract.go` 追加接口与 DTO（DTO 留能力包 `api/`，不下沉 foundation）。

```go
// AdminRead is the administrator read model of the payment capability.
type AdminRead interface {
    ListOrders(ctx context.Context, query OrderQuery) (OrderPage, error)
    ListReconciliations(ctx context.Context, query ReconciliationQuery) (ReconciliationPage, error)
    ListReconciliationItems(ctx context.Context, query ReconciliationItemQuery) (ReconciliationItemPage, error)
}
```

- `OrderQuery{Status, Keyword, Provider, TimeField, From, To string; Page, PageSize int}`：
  - `status` 精确匹配 `payment_orders.status`；`provider` 精确匹配 `provider`；
  - `keyword` 命中 `id / trade_no / provider_order_id / user_id` 子串（`LIKE` 参数化，`ESCAPE '\'`）；
  - `time_field` 取 `created | paid | credited`（缺省 `created`），`from/to` 为 `YYYY-MM-DD` 闭区间
    （按 store 配置时区换算为 UTC half-open；解析失败 / `from > to` → `ErrInvalidRequest`；选 `paid`/`credited` 时排除该列为空的行）。
  - **已裁决并落地（1B）**：迁移 `00049_payment.sql` 给 `payment_orders` 补 `paid_at` / `credited_at` 两列；
    `checkout.credit` 在 `pending → paid` 推进时写 `paid_at`，商品 `CreditedMicrocredits > 0` 时同次写
    `credited_at`（无积分商品留空）；已 paid 的重放直接返回原单，不重写时间戳。`PaidOn` 改按
    `COALESCE(NULLIF(paid_at, ''), updated_at)` 判定业务日（空值回退 `updated_at` 兼容本轮前写入的行）。
- DTO：`OrderPage{Orders []PaymentOrder, Total int64, Page, PageSize int}`（行复用 `PaymentOrder`，含 `PaidAt`/`CreditedAt`）；
  `ReconciliationQuery{Status, From, To string; Page, PageSize int}` → `ReconciliationPage{Runs []ReconciliationRun, Total, Page, PageSize}`，
  `ReconciliationRun{ID, Day, Status string; Checked, Mismatched int64; CreatedAt time.Time}`；
  `ReconciliationItem{ID, RunID, PaymentOrderID, Kind, Detail string; CreatedAt time.Time}`，
  `ReconciliationItemQuery{RunID, Result string; Page, PageSize int}` → `ReconciliationItemPage{Items []ReconciliationItem, Total, Page, PageSize}`，
  `Result` 按 `kind` 精确过滤（空 = 全部；`RunID` 必填）。分页默认 30、上限 100（常量 `DefaultPageSize/MaxPageSize`，非法 → `ErrInvalidRequest`）。
- 落点（AGENTS §4 S1–S6）：
  - `payment/records/`：不变量子包，`records.go` 唯一门面（`New(deps)` + 上面三个方法，只做入参校验与 store 调用，`internal/` 放归一/错误映射）；
  - `payment/store/queries.go`：`ListOrders / ListReconciliations / ListReconciliationItems`（参数化 SQL + `Total` 计数，复用现有 `lock/rebind` 模板与 `pagination`/`dayBound`）；`store/store.go` 同步 `PaidOn`/`Advance`/行扫描的 `paid_at`/`credited_at` 列；
  - `payment/module.go`：实现 `api.AdminRead` 并转发 `records`；
  - `payment/surface/http/handler.go`：`Deps` 加 `Admin api.AdminRead` 与 `AdminActor`（nil 则 `New` 失败），全部 admin 路由先过 `requireAdmin`。
- 路由（新 canonical，`surface/http` 内按路径前缀分发）：
  - `GET /payment/admin/orders`
  - `GET /payment/admin/reconciliations`
  - `GET /payment/admin/reconciliations/{run_id}/items?result=&page=&page_size=`
  - `GET /payment/admin/reconciliations/export?day=YYYY-MM-DD`（原 `/billing/recon/export`）
  - `POST /payment/notify`（原 `/billing/pay/notify`，provider 回调）
- assembly：`out.Routes.Handle("/payment/", paymentHandler)`；删除两条旧 exact 路由，`payment/api` 不变
  （`Pay` 仍是 `Module` 实现，新增 `AdminRead` 实现）。

### 3.2 billing：新增 admin 读轴 `api.AdminRead`

`billing/api/contract.go` 追加（与 `Wallet` 分轴，避免把"查自己"与"运营查全站"混进同一接口）：

```go
type AdminRead interface {
    AdminLedger(ctx context.Context, query LedgerQuery) (LedgerPage, error)
    ListRedeemBatches(ctx context.Context, query RedeemBatchQuery) (RedeemBatchPage, error)
    ListRedeemCodes(ctx context.Context, batchID string, query RedeemCodeQuery) (RedeemCodePage, error)
}
```

- `LedgerQuery{UserID, EntryType, From, To string; Page, PageSize int}`：跨用户，`entry_type`
  沿用 `"income"` 聚合语义或精确类型（与 `Wallet.Ledger` 同口径：`records` 只声明
  `ResolveFilter func(string) []string`，由 `module.go` 注入 `wallet.ResolveEntryFilter`，规则留在 billing/wallet，不复制类型清单）；
  `From/To` 为 `created_at` 业务日闭区间；`LedgerPage{Entries []LedgerEntry, Total int64, Page, PageSize int}`。
- `RedeemBatch{ID, CreatedBy string; Count, RedeemedCount int; Status string; Microcredits big.Int; Note string; CreatedAt time.Time; Codes []string}`：
  admin 列表读出 `RedeemedCount` 与派生 `Status`（`redeemed` 当 `RedeemedCount == Count`，否则 `active`；`Codes` 为空），
  创建路径 `Status=active` 且 `Codes` 带新生成码；
  `RedeemCode{ID, BatchID, Code string; AmountMicrocredits big.Int; Status string; RedeemedBy string; RedeemedAt, CreatedAt time.Time}`
  （`Status` 派生：`redeemed` / `unredeemed`）。
- store 新增（`billing/store/queries.go`）：`EntriesAll(ctx, api.LedgerFilter, limit, offset)`
  （跨用户 + `user_id`/`entry_types`/`created_at` 过滤 + 计数）、`ListRedeemBatches`（`LEFT JOIN redeem_codes` 统计已核销数 + 派生状态过滤）、
  `ListRedeemCodes`（批次内码列表 + 派生状态过滤；未知批次返回空页不造行）；分页默认 30、上限 100。
- 落点：`billing/records/`（门面 `records.go` + `internal/` 归一校验，`Deps.ResolveFilter` 注入）+ `billing/module.go` 实现并转发 `AdminRead` + `billing/surface/http`：
  - `GET /billing/admin/ledger?user_id=&entry_type=&from=&to=&page=&page_size=`
  - `GET /billing/admin/redeem-batches?status=&page=&page_size=`（与已有 `POST` 同路径按方法分派）
  - `GET /billing/admin/redeem-batches/{id}/codes?status=&page=&page_size=`
- 写轴复用现状：人工调账用已有 `POST /billing/admin/grant`；创建批次用已有 `POST /billing/admin/redeem-batches`；
  禁用批次 / 单码不在本轮（需新增 `api.Wallet` 写方法与审计，不提前造假）。

### 3.3 守卫对照

- 不建通用 Repository / sqlkit（§3.2）：查询 SQL 只落各自 `store/`；不收 `repository.*` / `*gorm.DB`（R3）。
- 不改 `api/deps.go` 之外契约；DTO 留 `capability/*/api`，`assembly` 只做组装与单行转发（§3.3）。
- 不新增跨域 FK、不跨表建表；payment 仍不 import billing / affiliate。

## 4. 前端接线

### 4.1 能力包

- `web/src/capabilities/payment/`：
  - `contracts.ts` 增加列表 DTO 纯类型（`PaymentOrder / OrderPage / ReconciliationRun / ReconciliationPage / ReconciliationItem / ReconciliationItemPage` 与 `OrderQuery / ReconciliationQuery / ReconciliationItemQuery`，字段名与后端 PascalCase JSON 逐字一致，金额保持后端字段语义、big.Int 字段沿用 `number | string`，不在前端换算）；
  - `ports.ts` 拆轴：`PaymentReconciliationPort.exportCsv`（改 `Promise<Blob>`，失败抛分类错误）+
    `PaymentAdminReadPort{ listOrders(query, signal?), listReconciliations(query, signal?), listReconciliationItems(runId, query, signal?) }`；
  - `adapter.ts` 改打 `/payment/admin/...`，沿用 `credentials:'include'`、`AbortSignal`、`classify()`；
    `adapter.test.ts` 同步路径与错误分类用例。
- 新建 `web/src/capabilities/billing/`（与后端 `capability/billing` 同名同边界，§7.13）：
  - `contracts.ts` / `ports.ts`（`BillingAdminReadPort{ adminLedger(query), redeemBatches(query), redeemCodes(batchId, query) }`）/
    `adapter.ts`（`/billing/admin/ledger`、`/billing/admin/redeem-batches`…）/ `index.ts` / `adapter.test.ts`。
  - 不建前端 `billing` 规则（不算钱、不判权限、不生成码）。

### 4.2 app 装配

- `app/adapters/payment-admin-ports.ts`（`createPaymentAdminPorts`）：除 `exportPaymentReconciliationCsv`（把能力包分类化失败归一为 `null`）外，
  `listPayments ← payment.listOrders`、`listPaymentReconciliations ← payment.listReconciliations`；`rows` 映射只做字段改名：
  `order ← ID`、`user ← UserID`、`amount ← AmountCents + Currency`、`status ← Status`、`time ← CreatedAt`（对账行：`day/checked/mismatched/status/time`）。
- `app/adapters/billing-admin-ports.ts`（`createBillingAdminPorts`）：`listCreditOperations ← adminLedger`（列 user/kind/amount/status/time + reference/memo/orderId/actor）；
  `listRedemptionCodes ← redeemBatches`（列 code←批次 ID、note、amount、status、time，附 count/redeemedCount）；单码明细 `redeemCodes` 走独立读轴留第二轮。
- `app/adapters/billing-runtime.ts` 导出 `appBillingAdapter` 单例（`createCapabilityRuntime()`），与 `payment-runtime.ts` 同形。
  组合链在 `route-modules.ts`（`AdminPage` lazy 装配）里按「policysettings / assets / affiliate → payment → billing → 未接通回退」逐层包
  `fallback`，不合并成依赖袋。
- 新增 payload 行键与 `features/admin/model/configs/registry.ts` 列声明对齐；`unavailable-ports.ts` 保持全部返回
  空页 / `nullBlob`，真实 adapter 永不返回假数据。

### 4.3 admin 声明驱动动作（导出 UI 触发点）

问题根因：`ConfigAction` 只声明按钮外观，没有"动作意图"字段，渲染层只能渲染死按钮。
按 §2.1「声明要覆盖怎么用」在声明里补**行为类型**，消费方只有一份策略表：

- `features/admin/model/types.ts`：`ConfigAction` 追加 `intent?: AdminActionIntent`；
  `AdminActionIntent = 'exportPaymentReconciliation'`（联合类型随需扩展，禁止 string 兜底）。
- 注册表：`payments` 配置加动作
  `{ key: 'exportReconciliation', labelKey: 'admin.action.exportReconciliation', variant: 'outline', intent: 'exportPaymentReconciliation' }`。
- `features/admin/model/action.ts`：纯函数（无 React / IO）：`validateExportDay`（`empty` / `invalid` / 合法返回 `null`）、
  `previousBusinessDay`（本地昨天，T+1 默认）、`exportReconciliationFilename`（`reconciliation-<day>.csv`）、
  `actionDisabled`（不可用 / 声明禁用 / 无 intent 一律禁用）。
- `features/admin/hooks/use-admin-action.ts`：**唯一** `intent → 处理逻辑` 策略表（switch 穷举，无 `key ===` 文案/控件映射）；
  `exportPaymentReconciliation` 流程：打开日期对话框（默认昨天，本地校验 `YYYY-MM-DD`）→
  调用 `ports.exportPaymentReconciliationCsv(day, signal)` → `Blob !== null` 时经 `useDevice().download`（`foundation/device` `DownloadPort`）的
  `createObjectUrl` / `triggerDownload` / `revokeObjectUrl` 触发下载（文件名 `reconciliation-<day>.csv`，对象 URL 用后即 revoke）→
  `null` / 异常在 `Notice` 展示，不落假文件。组件卸载 / 再次确认时 abort，过期结果按 `signal.aborted` 丢弃。
- `features/admin/ui/export-reconciliation-dialog.tsx`：纯展示对话框（`shared/ui/dialog` 的 `ConfirmDialog` + `shared/ui/input` 的 `Input`，
  按 `ExportDayError` 取 i18n key），不直接发 IO、不碰下载 API。
- `features/admin/ui/config-list.tsx`：按钮 `onClick` 只在 `action.intent !== undefined && !disabled` 时绑定（`disabled = actionDisabled(action, unavailable)`）；
  未声明 intent 的动作保持禁用（存量占位动作不用逐个删，但不再有"可点无响应"）。
- 状态 / 提示复用 `Notice`；不新增全局事件监听、不在 JSX 里发 IO（§7.10）。

### 4.4 admin 列表 / 配置对象补齐

- `payments`（C 组）：`listPayments` 已接通真实订单行（`/admin/payments`，列 order/user/amount/status/time，导出动作已接 intent）；
  新增配置对象 `payment-reconciliations`（route `/admin/payment-reconciliations`，kind `list`，port `listPaymentReconciliations`，
  列：day / checked / mismatched / status / time，无写动作），已同步 `AdminPorts`、`unavailable-ports`、装配与消息 key。
- `credit-operations`：`listCreditOperations` ← 跨用户账本流水（列 user / kind / amount / status / time 对齐 `LedgerEntry`）；
  `refund` 动作仍禁用到订单 admin 写面落地。
- `redemption-codes`：`listRedemptionCodes` ← 兑换码批次列表（列 code 展示批次 ID、amount、status、time，行附 note/count/redeemedCount）；
  批次展开单码明细做第二轮，禁用 / 新建批次动作保持禁用。
- i18n：`features/admin/messages/{zh-CN,en-US}.ts` 各增 19 个 key（导出动作、对账列、对话框 / 校验错误 / 提示、`payment-reconciliations` 标题描述），
  已 `bun run i18n:gen` 重生成 `web/src/i18n/generated/registry.ts`，`bun run i18n:check` 一致。
- 关于 G24 advisory：`AdminPorts.exportPaymentReconciliationCsv` 的 `Promise<Blob | null>` 是"未接通回退"语义，
  1 条 advisory 与 `exportConversation` 先例一致；能力包端口本身改为 `Promise<Blob>`（失败抛分类错误），
  不为了消 advisory 改域端口契约。

## 5. 新老 wire 对照与路由裁决

| 语义 | 老 pr3 | 新 canonical | 处置 |
| --- | --- | --- | --- |
| provider 回调 | `POST /payments/notify/:providerId/:configId` | `POST /payment/notify` | 新建，无旧兼容 |
| 对账导出 | `GET /admin/payments/reconciliations/export.csv` | `GET /payment/admin/reconciliations/export?day=` | 从 `/billing/recon/export` 迁名，同批删旧路由 |
| 订单列表 | `GET /admin/payments/orders` | `GET /payment/admin/orders` | 新增 |
| 对账批次 / 明细 | `GET /admin/payments/reconciliations[/:id/items]` | `GET /payment/admin/reconciliations[/{run_id}/items]` | 新增 |
| 账本流水 | `GET /wallet`（单用户）/ admin billing-orders | `GET /billing/admin/ledger` | 新增（跨用户读轴） |
| 兑换码批次 / 单码 | `GET /admin/redeem-batches[/:id/codes]` | `GET /billing/admin/redeem-batches[/{id}/codes]` | 新增（POST 同路径已有） |
| 人工调账 | `POST /admin/users/:id/credits/adjust` | `POST /billing/admin/grant` | 已有，不搬 |

路由裁决依据：消费面已由本方案确定（admin 前端能力包 + 装配），greenfield 无存量回调配置，
按 AGENTS §1.2 直接迁移并在同一批更新 `assembly/slice1.go`、`payment/surface/http`、
`capabilities/payment/adapter.ts`、对应测试与文档，**不留 alias / 双写 / 过渡开关**。

## 6. 施工顺序与验证

1. **后端 payment 读轴**：`payment/api`（AdminRead+DTO）→ `payment/records` → `payment/store` 查询
   → `payment/module` 转发 → `payment/surface/http` 路由与测试 → `assembly/slice1.go` 改路由前缀。
2. **后端 billing 读轴**：`billing/api`（AdminRead+DTO）→ `billing/records` → `billing/store` 查询
   → `billing/module` → `billing/surface/http` 路由与测试。
3. **前端能力包**：`capabilities/payment` 扩轴与改路由 → 新建 `capabilities/billing`（各带 adapter 窄测）。
4. **前端 admin**：`ConfigAction.intent` + `use-admin-action` + 导出对话框 / 下载接线；
   `payment-admin-ports.ts` 接通 `listPayments`；新增 `billing-admin-ports.ts` 接通 `listCreditOperations`
   / `listRedemptionCodes`；`route-modules.ts`、`unavailable-ports.ts`、`adapters.test.ts`、i18n 同步。
5. **验证**：`go build ./...`、`go vet ./...`、
   `go test -count=1 ./capability/payment/... ./capability/billing/... ./capability/affiliate/... ./assembly/...`、
   `go run ./scripts/arch`（不新增 findings；既有 2 条 G2 `cmd/export-agent-tool-schema` 与 G8 `capability/agent/surface/http/ops.go` 除外）；
   `bun run typecheck`、`bun run guard`、
   `bun test --isolate src/capabilities/payment src/capabilities/billing src/app/adapters src/features/admin`、
   `bun run i18n:check`、`bun run build`。
   守卫夹具按"写错就红、删掉即绿"补（新增配置动作 intent 缺失、adapter 误造默认值等）。

## 7. 裁决结果（2026-12-18）与遗留债务台账

用户逐项拍板：**1B / 2A / 3A / 4A / 5A / 6A / 7A**——补 `paid_at/credited_at` 迁移；
`credit-operations` 绑跨用户账本流水；路由全部迁 `/payment/*` 并删旧路由；本轮只做读面；
只做按日对账 CSV 的 UI 触发点；新增 `payment-reconciliations` 配置对象；兑换码一行一批次。
以下债务按「新项目落点 ↔ 老项目 pr3 对应功能位置」登记，后续接续时直接按图索骥。

| 债务 | 新项目欠什么（落点） | 老项目 pr3 对应功能在哪块 |
| --- | --- | --- |
| 订单 CSV / 对账批次 CSV 导出 | `payment/api.AdminRead` 只有按日对账 `ExportCSV`；订单 / 批次筛选导出合同未建（上限沿用 `MaxExportRows`） | `backend/internal/handler/payment_export.go` `registerPaymentExportRoutes`（`/orders/export.csv`、`/reconciliations/export.csv`、`/reconciliations/:id/items/export.csv`）；`backend/internal/payment/export.go` `OrderCSVRows` / `ReconciliationCSVRows` / `ReconciliationItemCSVRows` / `CheckExportSize`；前端 `web/src/services/api/payments.ts` `exportAdminPaymentOrders/Reconciliations/ReconciliationItems`，测试 `web/test/payment-export.test.ts` |
| 手工触发对账 | `payment/api.Pay.Reconcile` 已存在但无 admin HTTP 触发面与二次确认 | `backend/internal/handler/payment.go` `admin.POST("/reconciliations")`；前端 `web/src/services/api/payments.ts` `runAdminPaymentReconciliation`，UI `web/src/pages/admin/payments/payments-page.tsx` 对账 tab |
| 订单查单 / 关单写面 | payment 无 admin 写合同（`CloseExpiredOrders` 仅维护任务） | `backend/internal/handler/payment.go` `admin.POST("/orders/:id/query\|close")`；前端 `web/src/services/api/payments.ts` `queryAdminPaymentOrder` / `closeAdminPaymentOrder` |
| 对账明细第二轮 UI | 后端 `AdminRead.ListReconciliationItems` 已给；admin 前端尚无明细抽屉 / 页 | `backend/internal/handler/payment.go` `admin.GET("/reconciliations/:id/items")`；前端 `web/src/services/api/payments.ts` `listAdminPaymentReconciliationItems`，UI `payments-page.tsx` 明细抽屉 |
| 兑换码禁用（批次 / 单码） | billing 只有创建批次与核销写轴，无禁用写方法 + 审计 | `backend/internal/handler/finance_redemption_routes.go` `POST /admin/redeem-batches/:id/disable`、`POST /:id/codes/:codeId/disable`；前端 `web/src/services/api/wallet.ts` `disableAdminRedeemBatch` / `disableAdminRedeemCode`，UI `web/src/pages/admin/components/redemption-codes-panel.tsx`、`redemption-codes-modals.tsx` |
| 兑换码单码明细第二轮 UI | 后端 `AdminRead.ListRedeemCodes` 已给；admin 页仍一行一批次 | `backend/internal/handler/finance_redemption_routes.go` `GET /admin/redeem-batches/:id/codes`；前端 `wallet.ts` `listAdminRedeemBatchCodes`，UI `redemption-codes-modals.tsx` |
| usage 订单 admin 列表 / resolve / 退款 / 自动退款开关 | 无 `billing_orders` admin 读轴与 resolve 写合同（现 `credit-operations` 已绑账本流水，不混订单状态机） | `backend/internal/handler/finance_billing_order_routes.go`（`GET /admin/billing-orders`、`POST /:id/resolve`、`POST /batch-resolve`）；前端 `web/src/services/api/wallet.ts` `listAdminBillingOrders` / `resolveAdminBillingOrder(s)`，UI `web/src/pages/admin/components/credit-operations-panel.tsx`、`billing-auto-refund-toggle.tsx` |
| 商品 / 渠道配置 / 支付设置 / 关单动作 | 新项目无多 provider 插件与配置表（`payment_provider_configs` 已删），不迁；商品目录管理未建合同 | `backend/internal/handler/payment.go` `admin.GET/PUT /providers`、`admin.GET/POST/PUT /products`、`admin.GET/PUT /settings`；前端 `web/src/services/api/payments.ts` `listAdminPaymentProviders` / `updateAdminPaymentProvider` / `listAdminTopupProducts` / `createAdminTopupProduct` / `updateAdminTopupProduct` / `updateAdminPaymentSettings`，UI `payments-page.tsx` 渠道 / 商品 tab |
| payment 新列 / 迁移 `00049` 的 PostgreSQL 实库（`pg_live`）验证 | `backend/migrations/00049_payment.sql` 新增 `paid_at`/`credited_at` 与 `backend/capability/payment/store/{queries.go,store.go}` 的时间列筛选 / `PaidOn` 回退仅由 SQLite 用例覆盖；`-tags pg_live` 编译通过但无 `BASHART_TEST_PG_DSN`，PG 实库迁移与查询未执行 | 老项目 PG 迁移/集成测试在 `backend/cmd/migrate-sqlite-postgres/migration_integration_test.go`（仅参照，不迁） |
| 前端 big.Int 字段精度 | `web/src/capabilities/{payment,billing}/contracts.ts` 的 big.Int 金额沿用 `number \| string`；`web/src/app/adapters/billing-admin-ports.ts` 的 `toFiniteNumber` 归一为有限数（无法解析归 0）仅用于展示，超大额超过 `Number.MAX_SAFE_INTEGER` 会丢精度，与既有 `web/src/app/adapters/admin-capability-ports.ts` 同口径 | 老项目 `web/src/services/api/wallet.ts`（`amountMicrocredits: number` 等直接以 number 承载）、`web/src/services/api/payments.ts`（`amountFen: number`） |