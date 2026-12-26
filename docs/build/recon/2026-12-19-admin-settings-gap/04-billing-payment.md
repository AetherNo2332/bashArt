# 04 · 计费 / 支付 / 运营（billing & payment）缺口侦察

> 侦察日期：2026-12-19
> 旧仓（只读参考）：`F:\Trae projects\open-ai-canvas`；当前仓：`F:\Trae projects\bashArt-greenfield`
> 范围：充值商品、支付渠道、充值订单、对账、人工调账、积分账本、兑换码、计费订单核对、注册/签到赠送、自动退款、推广返佣。
> 排除：drama / ecommerce / workbench 消费业务包与电商后台配置页，不纳入缺口结论。
> 方法：只读静态侦察，未跑构建/测试/install，未做 git 操作；结论以代码 + 路由/测试证据为准，宣传文档不计。

## 1. 旧页面功能与行为清单（旧仓前端）

旧仓管理端支付/积分运营分布在四个页面与若干复用组件；前端 API 集中在 `web/src/services/api/{payments,wallet,referral}.ts`。

### 1.1 充值与兑换页（支付渠道 / 商品 / 订单 / 对账）

- 文件：`web/src/pages/admin/payments/payments-page.tsx`
  - `AdminPaymentsPage`（L103），`activeTab` 默认 `"providers"`（L105）；页内三组状态：providers（L106）、products（L107）、orders（L126-141）。
  - 支付渠道管理：渠道抽屉 `providerDrawer`（L114）、保存 `providerSaving`（L115）、表单 `providerForm`（L116）。
  - 商品管理：商品抽屉 `productDrawer`（L118）、保存 `productSaving`（L119）、表单 `productForm`（L120）；销售策略 `saleStrategy`（L121）、商品类型 `kind`（L122）、容量时长模式（L123）、商品货币（L124）。
  - 充值订单列表：状态/关键词/渠道/时间字段/日期区间筛选（L132-136），订单动作 `orderActionId`（L141），筛选对象 `orderFilters`（L167-172）。
  - 对账三条 CSV 导出入口（L17-19 导入 `exportAdminPaymentOrders / Reconciliations / ReconciliationItems`）。
- API：`web/src/services/api/payments.ts`
  - 开放侧：渠道列表 L119-121、商品列表 L123-125、下单 L127-129、订单详情 L131-133、查单 L135-137、关单 L139-141、刷新收银台 L143-145、支付设置 L159-161。
  - 管理侧：渠道列表 L147-149、渠道配置保存 L151-153；商品列表 L175-177、创建 L188-190、更新 L192-194；订单列表 L203-205、查单 L207-209、关单 L211-213；对账触发 L252-254、对账批次列表 L256-258、对账明细 L260-262；订单 CSV L264-266、对账批次 CSV L268-270、对账明细 CSV L272-274。
  - 类型：`TopupProduct`（L31-57，含库存/周期/时段/上下架状态）、`AdminPaymentProvider`（L109-117，含版本、加密值、配置字段）、`PaymentSettings`（L157，默认货币 + USD/CNY 汇率）。

### 1.2 积分运营页（调账 / 计费订单核对 / 注册签到赠送 / 自动退款）

- 装配：`web/src/pages/admin/admin-route-pages.tsx`
  - `CreditOperationsPage`（L75-97）：页头动作包含 `BillingAutoRefundToggle`（L84）、「注册与签到赠送」按钮（L85-87）、「人工调账」按钮（L88-90）；主体 `CreditOperationsPanel`（L94）。
- 面板：`web/src/pages/admin/components/credit-operations-panel.tsx`
  - 操作类型 `CreditOperation = "policy" | "adjustment" | null`（L16）；计费订单核对动作 `BillingResolutionAction = "settle" | "refund"`（L22），单条/批量目标（L24）。
  - 状态：计费订单 `orders`（L36）、策略加载 `loadingPolicy`（L38）、策略保存 `savingPolicy`（L39）、调账中 `adjusting`（L40）、核对中 `resolving`（L41）、关键词/订单状态/分页（L42-47）、调账用户与搜索（L48-51）、待确认调账/策略表单（L52-53）、策略快照（L54-57）、勾选订单（L58）、核对目标（L59）、停止赠送 `stoppingGifts`（L60）。
  - 策略读取 L109-114；策略保存后回填 L187-190；「停止赠送」逻辑 L216-236（注册/签到赠送均为 0 时直接返回 L217）。
- 自动退款开关：`web/src/pages/admin/components/billing-auto-refund-toggle.tsx`
  - `BillingAutoRefundToggle`（L12）；状态 `enabled`（L14）、保存 `saving`（L16）；保存调用 `updateAdminBillingAutoRefund`（L39），成功回写开关与提示文案（L40-42）。
- API：`web/src/services/api/wallet.ts`
  - 钱包账户/流水 L299-301；兑换 L303-305；签到 L307-309；积分策略读 L311-313、写 L315-317；自动退款读 L321-323、写 L325-327；兑换码批次列表 L451-453、创建 L455-457、批次明细 L459-461、停用批次 L463-465、停用单码 L467-469；人工调账 L471-473；计费订单列表 L475-477、单条核对 L479-481、批量核对 L483-485。
  - 类型：`CreditPolicy`（L43-48，注册赠送、签到赠送、默认倍率、按模型倍率）；`BillingOrder`（L259-297，含用量、退款额、不确定/已解决状态与备注）。

### 1.3 兑换码页（批次 / 明细追踪 / 停用）

- 页面：`web/src/pages/admin/redemption-codes/redemption-codes-page.tsx`
  - 标题「兑换码」、描述「批次发放、核销状态与明细追踪」（L15-16）；创建按钮 `createBlocked` 守卫（L18）；主体懒加载 `RedemptionCodesPanel`（L7）。
- 面板：`web/src/pages/admin/components/redemption-codes-panel.tsx`；抽屉：`web/src/pages/admin/components/redemption-codes-modals.tsx`（按批次/单码停用与明文展示）。

### 1.4 推广中心（设置 / 返佣记录）

- 页面：`web/src/pages/admin/referral/referral-admin-page.tsx`
  - 返佣记录查询 L21；草稿与脏检查 L27（enabled/mode/commissionRateBasisPoints 任一变化即脏）；页头「推广中心」标题与描述 L45-46；「推广设置」卡片 L55-58（assigned 模式在用户管理里开启推广人开关）。
  - 设置项：总开关 `Switch` L84；开放方式 `mode`（全民推广 / 仅指定推广人）L89-99；返佣比例（万分比，表单值 = bps/100）L114-115；「返佣记录」卡片 L121-141（被邀请人、比例、返佣积分列 L132-136）。
- API：`web/src/services/api/referral.ts`
  - 开放侧：概览 L45-47、邀请人 L49-51、返佣记录 L53-55；管理侧：推广设置读 L57-59、写 L61-63、全站返佣记录 L65-67；推广链接生成 L70-72。
  - 类型：`ReferralSetting`（L5-11，enabled / mode / commissionRateBasisPoints）；`ReferralStats`（L13-19，邀请人数、付费邀请人数、返佣笔数、订单金额、返佣积分）；`ReferralOverview`（L21-26，推广码 + 模式 + 比例 + 统计）；`ReferralInvitee`（L28）。

> 旧仓用户侧（非后台）另有钱包/兑换/签到（wallet.ts L299-309）与推广概览/邀请人/返佣（referral.ts L45-55）；旧仓用户推广中心页面的具体文件路径本次未逐一确认，标注「待确认」。

## 2. 旧后端 HTTP 端点 / 服务 / 表

### 2.1 路由注册与 handler（旧仓 `backend/internal/handler/`）

#### 支付（`payment.go`）

- 开放组 `RegisterPaymentRoutes`（`payment.go:21`）：
  - `GET /payments/providers` L22；`GET /payments/products` L35；`POST /payments/orders` L48；`GET /payments/orders/:id` L69；`POST /payments/orders/:id/query` L82；`POST /payments/orders/:id/close` L98；`GET /payments/orders/:id/checkout` L114；`POST /payments/orders/:id/checkout/refresh` L127；`POST|GET /payments/notify/:providerId/:configId` L175-176；`GET /payments/return/:providerId` L177；`GET /payments/settings` L186。
  - 管理组 `admin := r.Group("/admin/payments")` L199：
    - `GET /admin/payments/settings` L201；`PUT /admin/payments/settings` L214。
    - `GET /admin/payments/providers` L232；`PUT /admin/payments/providers/:id/config` L245。
    - `GET /admin/payments/products` L263；`POST /admin/payments/products` L276；`PUT /admin/payments/products/:id` L294。
    - `GET /admin/payments/orders` L312；`POST /admin/payments/orders/:id/query` L330；`POST /admin/payments/orders/:id/close` L343。
    - `POST /admin/payments/reconciliations` L356；`GET /admin/payments/reconciliations` L374；`GET /admin/payments/reconciliations/:id/items` L392。
  - CSV 导出：`payment_export.go`（订单 / 对账批次 / 对账明细三条 `/export.csv`，前端调用点见 1.1）。
- 服务层：`backend/internal/app/payment.go`、`payment_order_create.go`、`payment_products.go`、`payment_providers.go`、`payment_settings.go`、`payment_reconciliation.go`、`payment_worker.go`、`payment_plugins.go`、`payment_export.go`；规则与缓存 `payment_runtime_cache_test.go` 等。

#### 钱包 / 积分 / 兑换码 / 计费订单（`wallet_routes.go`、`finance_billing_order_routes.go`、`finance_billing_setting_routes.go`、`finance_redemption_routes.go`）

- 钱包开放路由（`wallet_routes.go`）：`GET /wallet` L11；`POST /wallet/redeem` L29；`POST /wallet/checkin` L52。
- 计费订单核对（`finance_billing_order_routes.go`）：`POST /admin/users/:id/credits/adjust` L10；`GET /admin/billing-orders` L28；`POST /admin/billing-orders/batch-resolve` L46；`POST /admin/billing-orders/:id/resolve` L65。
- 积分策略 / 自动退款（`finance_billing_setting_routes.go`）：`GET /admin/settings/credits` L10；`PATCH /admin/settings/credits` L23；`GET /admin/settings/billing-auto-refund` L41；`PATCH /admin/settings/billing-auto-refund` L54。
- 兑换码（`finance_redemption_routes.go`）：`GET /admin/redeem-batches` L11；`POST /admin/redeem-batches` L29；`GET /admin/redeem-batches/:id/codes` L52；`POST /admin/redeem-batches/:id/disable` L71；`POST /admin/redeem-batches/:id/codes/:codeId/disable` L84。
- 服务层：`backend/internal/app/credit_policy.go`（注册/签到赠送、倍率策略）、`billing_auto_refund.go`（自动退款开关与截止时间）、`billing_review.go`、`finance.go`、`finance_redeem_test.go`（兑换码规则）；模型 `backend/internal/model/credit.go`、`models_finance.go`、`models_payment.go`、`models_referral.go`。

#### 推广返佣（`referral.go`）

- 开放侧：`GET /referral`（概览）L13；`GET /referral/invitees` L26；`GET /referral/commissions` L44。
- 管理侧：`GET /admin/settings/referral` L62；`PATCH /admin/settings/referral` L75；`GET /admin/referral/commissions` L93。
- 服务层：`backend/internal/app/referral.go`（推广码生成 L30-32、模式/比例校验 L83-91、策略读取 L93-99、默认策略 L79-81）；模型 `backend/internal/model/models_referral.go`；仓储 `backend/internal/repository/aliases_referral.go`。

### 2.2 数据模型 / 表（旧仓 GORM，模型内未覆写 `TableName()`，表名为 GORM 默认复数，具体拼写待确认）

- 积分账户与流水：`CreditAccount`、`CreditLedgerEntry`（`models_finance.go`，推断表 `credit_accounts` / `credit_ledger_entries`）；流水类型含 `redeem / payment_topup / admin_grant / consume / refund / admin_adjustment / signup_bonus / checkin_bonus / referral_commission`（`wallet.ts:17`）。
- 计费订单：`BillingOrder`（`models_finance.go` L87-103，推断表 `billing_orders`）。
- 兑换码：`RedeemBatch`（L105-118）、`RedeemCode`（L120-133，推断表 `redeem_batches` / `redeem_codes`；批次含明文 `CodesCipher`，单码 `CodeHash` + 后缀 `CodeSuffix`）。
- 充值商品 / 渠道配置 / 支付订单 / 通知 / 对账：`TopupProduct`、`PaymentProviderConfig`、`PaymentOrder`、通知与对账运行/明细模型（`models_payment.go`；推断表 `topup_products`、`payment_provider_configs`、`payment_orders`、`payment_notifications`、`payment_reconciliation_runs`、`payment_reconciliation_items`）。
- 推广：`ReferralProfile`（推广码）、`ReferralBinding`（注册归属）、`ReferralCommission`（`models_referral.go`；推断表 `referral_profiles` / `referral_bindings` / `referral_commissions`）。
- 系统设置：`system_settings`（key / JSON value），旧键：`credit_policy`（`credit_policy.go`）、`referral`（`referral.go:26`）、`payment_settings`（`payment_settings.go`）、`billing-auto-refund`（`billing_auto_refund.go`）。
- 模型定价 `ModelPricing`（`models_finance.go` L135-149）属渠道模型定价域，本报告不展开。

## 3. 当前实现状态逐项对照

> 判据：「已实现」= 后端有合同方法 + 落地路由 +（或）装配/测试证据；「半实现」= 表/读轴/部分接口在，写面、UI 或接线缺失；「缺失」= 无合同方法、无路由、无表或前端无对应端口。

### 3.1 积分账本 / 钱包

| 旧功能 | 当前状态 | 当前仓证据 |
| --- | --- | --- |
| 用户钱包账户 + 流水 | **已实现（后端）** | `backend/capability/billing/api/contract.go:210` `Account`；`:214` `Ledger`；HTTP `GET /billing/account`、`GET /billing/ledger`（`billing/surface/http/handler.go:78-87`）；表 `credit_accounts` / `credit_ledger_entries`（`migrations/00005_billing.sql`，`00007_billing.sql:32-34` 补 delta/seq 列） |
| 跨用户账本流水（管理筛选/分页） | **已实现（后端）** | `AdminRead.AdminLedger`（contract.go:227）；`GET /billing/admin/ledger`（handler.go:84-87）；web 能力包 `capabilities/billing/adapter.ts:154-160` 已接读轴 |
| 人工调账（admin grant / adjustment） | **半实现** | 后端 `Wallet.AdminGrant`（contract.go:217）+ `POST /billing/admin/grant`（handler.go:84,169）已落地；但前端 admin 端口无调账方法，`features/admin/model/ports.ts` 未声明，注册表 `credit-operations` 仅挂 `listCreditOperations`（`registry.ts:313-320`），调账表单/抽屉未接 |
| 用户兑换码（自助 redeem） | **半实现** | 后端 `Wallet.Redeem`（contract.go:215）+ `POST /billing/redeem`（handler.go:88 附近）；前端 `capabilities/billing/ports.ts` 无自助兑换端口，`features/account` 无钱包/兑换面板 |
| 签到（checkin）与签到赠送 | **缺失** | billing 合同无 checkin 方法、无签到入账规则；policysettings 目录无签到赠送键；ledger 类型词汇虽含 `signup_bonus/checkin_bonus`（contract.go:17-18 同类枚举），但无写入入口 |
| 注册赠送 | **缺失** | 同上：无策略读取/发放端口，无 `signup_bonus` 入账链路 |

### 3.2 兑换码

| 旧功能 | 当前状态 | 当前仓证据 |
| --- | --- | --- |
| 批次列表（管理） | **已实现** | `AdminRead.ListRedeemBatches`（contract.go:230）；`GET /billing/admin/redeem-batches`（handler.go:88-92）；web 适配器 `adapter.ts:162-171` |
| 批次明细（管理） | **已实现** | `AdminRead.ListRedeemCodes`（contract.go:234）；`GET /billing/admin/redeem-batches/:id/codes`（handler.go:93-99,179-183）；web 适配器 `adapter.ts:173-183` |
| 批次创建（管理写） | **半实现** | 后端 `Wallet.CreateRedeemBatch`（contract.go:216）+ `POST /billing/admin/redeem-batches`（handler.go:229-234）已落地；前端注册表 `redemption-codes` 的 `create` 动作 `disabled: true`（`registry.ts:332-335`），无创建抽屉接线 |
| 批次停用 / 单码停用 | **缺失** | billing 合同无 disable 方法；HTTP 无 `/disable` 路由；store 无停用 SQL；前端 `redemption-codes` 的 `disable` 动作 `disabled: true`（registry.ts:335 附近），后端合同亦未提供 |

### 3.3 计费订单核对（billing orders）

| 旧功能 | 当前状态 | 当前仓证据 |
| --- | --- | --- |
| 订单状态机（预留/运行/结算/退回/不确定/恢复/核对） | **已实现** | `OrderManager`（contract.go:107）：`Reserve` :114、`MarkRunning` :128、`Settle` :143、`Refund` :169、`MarkUncertain` :173、`Restore` :193、`AdminResolve` :205；HTTP `/billing/orders`、`/billing/orders/:id` 及动作（handler.go:90-96,443-544）；表 `billing_orders`（`00005_billing.sql`，`00006_billing.sql:16-28` 补用量/价格列） |
| 自动退款开关 | **已实现（经通用 settings）** | policysettings 键 `auto_refund_enabled`（`policysettings/api/contract.go:87`；`policysettings/module.go:104` 内建目录）；billing 阈值读取 `AutoRefundDisabled`（contract.go:719）；写面走通用 `GET /admin/settings`、`PUT /admin/settings/{key}`（`assembly/admin_surface.go`）；旧专用 `/admin/settings/billing-auto-refund` 前端开关未接 |
| 管理端计费订单列表（筛选/分页） | **缺失** | `AdminRead` 合同仅有账本/兑换码读轴（contract.go:223-235），无订单列表方法；HTTP 无管理列表路由；前端 `credit-operations` 无订单表格数据源 |
| 单条核对（settle / refund） | **半实现** | 后端 `AdminSettle` / `AdminRefund` 链路在（contract.go:151,169,205）；前端无订单核对动作接线，`credit-operations` 的 `refund` 动作 `disabled: true`（registry.ts:319） |
| 批量核对（batch-resolve） | **缺失** | 无批量 `AdminResolve` 合同方法；无批量路由；前端无批量勾选/提交 |

### 3.4 充值订单 / 支付渠道 / 商品 / 对账

| 旧功能 | 当前状态 | 当前仓证据 |
| --- | --- | --- |
| 下单、回调入账、按日对账 | **已实现** | `payment/api/contract.go:38-49`：`CreateOrder`、`HandleNotify`、`Reconcile`、`ExportCSV`；`POST /payment/notify`（`payment/surface/http/handler.go:165-191`）；表 `payment_orders` / `payment_notifications` / `payment_reconciliation_runs` / `payment_reconciliation_items`（`00048_payment.sql`、`00049_payment.sql`） |
| 管理订单列表（含筛选） | **半实现** | 后端 `AdminRead.ListOrders`（contract.go:56）+ `GET /payment/admin/orders`（handler.go:96,194）；`AdminQuery` 支持 status/keyword/provider/timeField/from/to（contract.go:99-108）；但前端 `payment-admin-ports.ts:29` 以空查询调用 `listOrders`，筛选 UI 与参数透传未接（缺口 D-6 类） |
| 管理查单 / 关单 / 手工对账 | **已实现（后端），前端未接** | 后端 `AdminWrite`（contract.go:74-92）：`RunReconciliation`、`QueryOrder`、`CloseOrder`；HTTP `POST /payment/admin/reconciliations`、`POST /payment/admin/orders/:id/query|close`（handler.go:106-112,123-146）；前端 `capabilities/payment/ports.ts` 无写轴端口，注册表 `payments` 仅挂 `listPayments` + 对账导出动作（registry.ts:287-294） |
| 对账批次列表 / 明细读轴 | **半实现** | 后端 `AdminRead.ListReconciliations` / `ListReconciliationItems`（contract.go:57-58）+ 路由（handler.go:99,115-118）；web 适配器有 `listReconciliationItems`（`capabilities/payment/ports.ts:41-45`）；但 admin 注册表 `payment-reconciliations` 无明细 `detail` 声明与抽屉 UI（registry.ts:296-305） |
| 对账按日 CSV 导出 | **已实现** | `Pay.ExportCSV`（contract.go:48）；`GET /payment/admin/reconciliations/export?day=`（handler.go:102）；前端适配器 `exportCsv(day)`（payment-admin-ports.ts 附近） |
| 订单 / 对账批次 / 对账明细三条扩展 CSV 导出 | **缺失** | payment 合同无对应 `AdminExport` 三方法；HTTP 无 `/export.csv` 三条路由；前端无 `exportOrders / exportRuns / exportItems` 端口。设计见 `docs/design/gen2/payment-admin-write-surface-2026-12-18.md` §2.2、§3.2（规划未落地） |
| 充值商品目录管理（CRUD、库存/周期/时段/上下架） | **半实现（仅表 + 单点读）** | 表 `topup_products`（`00048_payment.sql`）；store 按 ID 读商品（`payment/store/store.go:133` 附近）；合同无商品列表/创建/更新方法，HTTP 无 `/payment/admin/products` 路由；前端无商品配置对象 |
| 支付渠道配置管理（版本化、加密、启停） | **缺失** | 无渠道配置表（`00048/00049` 无 provider config 表）；合同无 provider 配置端口；`assembly/slice1.go:809-817` 的 Gateway 端口当前直接返回「no payment provider is configured」；前端无渠道配置面板 |
| 支付设置（默认货币、USD/CNY 汇率） | **缺失** | policysettings 内建目录无支付货币/汇率键（`policysettings/module.go:103-110`）；payment 合同无 settings 读/写端口；前端无支付设置表单 |

### 3.5 推广返佣

| 旧功能 | 当前状态 | 当前仓证据 |
| --- | --- | --- |
| 注册绑定（推广归属） | **已实现** | `Binder.Bind`（`affiliate/api/contract.go:139-141`）；`POST /affiliate/bind`（`affiliate/surface/http/handler.go:58`）；表 `affiliate_profiles` / `affiliate_bindings`（`00047_affiliate.sql`） |
| 推广策略读（enabled / mode / rate） | **已实现** | `SettingsReader.Settings`（contract.go:151-153）；`GET /affiliate/settings`（handler.go:60）；策略键经 assembly 注入自定义 KeySpec（`assembly/affiliate.go:38-58`：`affiliate.enabled / mode / rate_bps`） |
| 推广策略写（管理） | **已实现（经通用 settings PUT）** | 通用 `PUT /admin/settings/{key}`（`assembly/admin_surface.go`）；测试证据 `backend/assembly/affiliate_surface_test.go:103-118`（PUT `affiliate.enabled` / `affiliate.mode`，非法 mode 返回 400）；前端无推广设置表单，注册表 `referral` 仅挂 `listAffiliateCommissions`（registry.ts:338-347） |
| 全站返佣记录（管理） | **已实现** | `CommissionReader.ListCommissions`（contract.go:156-157）；`GET /affiliate/admin/commissions`（handler.go:62）；web 适配器 `adapter.ts:155-161`；装配 `assembly/affiliate.go:118-133` |
| 返佣入账（充值后积分返佣） | **已实现** | billing `CommissionCreditor.CreditCommission`（`billing/api/contract.go:332-333`）；payment 侧 `affiliateCommissionSink`（`assembly/slice1.go:851-860`）；表 `affiliate_commissions`（`00047_affiliate.sql`） |
| 用户推广概览（推广码 + 统计） | **缺失** | affiliate 合同无 Overview 方法；HTTP 无 `/affiliate/overview` 路由；前端 `features/affiliate/model/ports.ts` 的 `getReferralOverview` 未接真实适配器（空态返回） |
| 用户邀请人记录 | **缺失** | 合同无 Invitees 方法；HTTP 无 `/affiliate/invitees`；前端 `listReferralRecords` 未接 |
| 用户自己的返佣记录 | **缺失（前端）** | 后端仅有 admin 返佣读轴；无用户侧按本人过滤的返佣端点；前端对应端口未接 |

### 3.6 前端装配现状（当前仓 `web/src/`）

- 注册表 `features/admin/model/configs/registry.ts`：C 组现有配置对象 `payments`（:287-294）、`payment-reconciliations`（:296-305）、`credit-operations`（:307-320）、`redemption-codes`（:322-335）、`referral`（:338-347）；多数 `action` 标 `disabled: true`，缺创建/停用/调账/核对/设置表单声明。
- 端口 `features/admin/model/ports.ts`：已声明 `listPayments / listCreditOperations / listRedemptionCodes / listAffiliateCommissions / listPaymentReconciliations / exportPaymentReconciliationCsv`；未声明调账、兑换码创建/停用、订单核对、商品/渠道/支付设置、推广设置写、对账明细、订单/批次/明细导出。
- 装配 `app/adapters/admin-capability-ports.ts`：上述读轴中仅 `listAffiliateCommissions` 直连能力包；`listPayments / listCreditOperations / listRedemptionCodes / listPaymentReconciliations / exportPaymentReconciliationCsv` 回退 fallback（null）；`app/adapters/billing-admin-ports.ts`、`payment-admin-ports.ts` 提供部分读轴，但写动作未映射。
- 能力包：`capabilities/billing`（仅 admin 读轴适配器，`adapter.ts:150-195`）；`capabilities/payment`（对账 + admin 读轴，无写轴）；`capabilities/affiliate`（bind/settings/admin 佣金，无概览/邀请人）；`capabilities/policysettings`（通用策略读/写）。
- `features/account`：端口 `account/model/ports.ts` 无钱包、账本、兑换、签到、推广入口。

## 4. 缺口明细：Go 侧缺失包 / 子包（按 gen2 架构建议路径）

> gen2 判据（`AGENTS.md`、`backend/ARCHITECTURE.md`）：`capability/<x>/{api,<sub>,store,surface/http,module.go,facade.go}`；跨域只走 `api/`；策略值优先落 policysettings，不另建配置表；迁移按域前缀。

### 4.1 payment 域内扩（`backend/capability/payment/`）

1. **商品目录管理子包 `product/`（新子包）**
   - `api/`：新增 `ProductAdmin` 端口（`ListProducts / CreateProduct / UpdateProduct`，含 kind、金额、货币、积分/容量、库存、周期/限购、时段、上下架字段）。
   - `product/`：商品不变量与销售状态推导（售罄/未开始/已结束/不可购）。
   - `store/`：商品 CRUD SQL；现有 `topup_products` 列不足时补迁移（库存余量、周期限购、时段、上下架时间）。
   - `surface/http/`：`GET/POST /payment/admin/products`、`PUT /payment/admin/products/:id`；装配进 `payment.Module` 与 admin 鉴权守卫。
2. **渠道配置子包 `provider/`（新子包，新表）**
   - `api/`：`ProviderAdmin` 端口（`ListProviders / UpdateProviderConfig`，启停、关单时长、配置值、加密标记、版本）。
   - 新迁移：`payment_provider_configs`（版本号、加密配置、密钥是否已配置、更新人/时间）。
   - `store/`：配置读写 + 版本化；`Gateway` 端口（现 `slice1.go:809-817` 桩）注入真实配置解析；密钥加密复用现有 secret 端口，不落地文。
3. **支付设置（货币 / 汇率）—— 优先走 policysettings，不建配置表**。**2026-12-26 列口径**：旧默认 KV 路线；2026-12-26 列口径允许能力包内结构化配置列 / 索引，归属与策略形状待业务裁决。
   - 在 policysettings 目录注册 `payment.default_currency`（kind string）、`payment.usd_cny_rate`（kind string/decimal）；`payment` 经策略端口读取；管理写面复用通用 `PUT /admin/settings/{key}`。
   - 若需要独立校验域，可在 `payment/settings/` 放薄不变量子包，`api/` 加 `SettingsReader`。
4. **对账 / 订单导出与明细读轴补齐**
   - `api/records/`（或 payment 合同 `AdminExport`）：补 `ExportOrders / ExportRuns / ExportItems` 三方法；`store/` 补三段导出查询；`surface/http/` 补三条 `/export.csv` 路由（规则同 `payment-admin-write-surface-2026-12-18.md` §2.2）。
   - 对账明细读轴后端已在，缺的是接线（见第 5 节），不需要新后端包。
5. **Gateway 真实适配器（后续债务）**
   - `QueryOrder` / `CloseOrder` 的渠道侧调用当前依赖 Gateway 端口；D-1/D-2 渠道适配器落地前，管理写动作虽有合同与路由，渠道操作仍会返回 unavailable。

### 4.2 billing 域内扩（`backend/capability/billing/`）

1. **积分策略子包 `policy/`（新子包）**
   - `api/`：`CreditPolicyReader / CreditPolicyAdmin`（注册赠送、签到赠送、默认倍率、按模型倍率）；`Ledger` 侧补 `GrantSignupBonus / GrantCheckinBonus` 或由发放规则在注册/签到链路调用。
   - 策略键注册到 policysettings（如 `billing.credit_policy` JSON kind），经策略端口读写；不另建设置表。**2026-12-26 列口径**：旧默认 KV 路线；2026-12-26 列口径允许能力包内结构化配置列 / 索引，归属与策略形状待业务裁决。
   - `store/`：策略读取（若无专用表，直接走 policysettings store）；`surface/http/`：可复用通用 settings 路由，或在 `/billing/admin/settings/credits` 暴露薄包装。
2. **兑换码停用写面（并入现有 `redeem/` 或 `wallet/` 子包）**
   - `api/`：`AdminDisableBatch / AdminDisableCode`；`store/`：状态置 `disabled` 的 SQL（保留 `disabledCount` 统计口径）；`surface/http/`：`POST /billing/admin/redeem-batches/:id/disable`、`POST /billing/admin/redeem-batches/:id/codes/:codeId/disable`。
3. **管理端计费订单列表读轴（并入 `adminread/` 或 `order/` 子包）**
   - `api/AdminRead`：补 `ListOrders(query OrderQuery)`（状态/关键词/模型/场景/时间区间/分页）；`store/` 补列表查询；`surface/http/`：`GET /billing/admin/orders`。
4. **批量核对（并入 `order/` 子包）**
   - `api/OrderManager`：补 `AdminResolveBatch(actorUserID, ids, action, amount, note)`；事务内逐条状态机校验，返回成功数与逐条失败；`surface/http/`：`POST /billing/admin/orders/batch-resolve`。

### 4.3 affiliate 域内扩（`backend/capability/affiliate/`）

1. **概览 / 邀请人读轴（并入现有 `commission/` 或新 `profile/` 子包）**
   - `api/`：`OverviewReader`（`GetOverview`：推广码、模式、比例、统计；`ListInvitees`：被邀请人 + 注册时间；`ListOwnCommissions`：本人返佣记录）。
   - `store/`：统计聚合（邀请人数、付费邀请人数、返佣笔数、订单金额、返佣积分）与邀请人分页查询；复用 `affiliate_profiles / bindings / commissions` 表，必要时补统计索引。
   - `surface/http/`：`GET /affiliate/overview`、`GET /affiliate/invitees`、`GET /affiliate/commissions`（用户侧按本人过滤）。

### 4.4 迁移 / 端口 / 装配缺口清单

- 新迁移：`payment_provider_configs`（渠道配置）；按需补 `topup_products` 库存/策略列；`affiliate` 统计索引（若聚合查询需要）。
- 端口缺口：payment 商品/渠道/导出/设置端口；billing 策略/停用/订单列表/批量核对端口；affiliate 概览/邀请人端口。
- 装配缺口：上述新端口在 `assembly/slice1.go`（wireBilling / wirePayment）与 `assembly/affiliate.go` 注入；HTTP handler 挂载到现有 admin 鉴权守卫；跨域调用只走 `api/`（如 payment 返佣继续经 billing `CommissionCreditor`，不直写账本）。

## 5. 前端缺失实现与后端接线缺失

### 5.1 能力包（`web/src/capabilities/`）

1. **payment**
   - 缺 `PaymentAdminWritePort`：`runReconciliation / queryOrder / closeOrder` 的真实适配器（后端合同已落地，仅前端未加轴）。
   - 缺 `PaymentAdminExportPort`：`exportOrders / exportRuns / exportItems`（三条 CSV）；现有 `exportCsv(day)` 仅覆盖对账按日导出。
   - `listOrders` 需补筛选参数透传（status/keyword/provider/timeField/from/to），对齐 `AdminQuery`（payment contract.go:99-108）。
   - 补对账明细读轴在 admin 侧的取用（适配器 `listReconciliationItems` 已在）。
2. **billing**
   - 缺 admin 写轴适配器：`grantCredit / createRedeemBatch / disableBatch / disableCode / resolveOrder(单条/批量)`。
   - 缺自助钱包轴：`getAccount / getLedger / redeemCode`（后端 `/billing/account`、`/billing/ledger`、`/billing/redeem` 已在）。
3. **affiliate**
   - 缺 `getOverview / listInvitees / listOwnCommissions` 端口与适配器。
4. **policysettings**
   - 通用读写端口已在；缺的是把支付货币/汇率、积分策略、推广设置这些键映射成 admin 配置对象（见 5.2）。

### 5.2 admin 配置对象与端口（`web/src/features/admin/`）

- `registry.ts` 现有五个 C 组配置对象需补动作与数据源：
  - `payments`：补订单筛选表单、行内「查单 / 关单」动作、订单 CSV 导出；补商品 CRUD 标签页、渠道配置抽屉、支付设置表单（后端就绪前可保留 `disabled` 空态）。
  - `payment-reconciliations`：补「手工对账」触发动作、对账批次 CSV 导出、明细抽屉（detail 声明 + 明细表头）、明细 CSV 导出。
  - `credit-operations`：补人工调账表单/抽屉、计费订单表格（数据源接 `ListOrders`）、单条/批量核对动作、注册与签到赠送策略表单、自动退款开关（接 `auto_refund_enabled` 通用设置读写）。
  - `redemption-codes`：补批次创建抽屉、批次停用 / 单码停用动作。
  - `referral`：补推广设置表单（enabled / mode / rate，经通用 settings PUT）；返佣记录表已有读轴。
- `model/ports.ts`：按上述补 `adjustCredit / createRedeemBatch / disableRedeemBatch / disableRedeemCode / resolveOrder / resolveOrderBatch / listOrders / listOrderItems / exportOrders / exportRuns / exportItems / getPolicySetting / savePolicySetting` 等方法签名。
- `app/adapters/`：`admin-capability-ports.ts` 把新端口接到对应能力包适配器；`billing-admin-ports.ts`、`payment-admin-ports.ts` 补写动作与导出映射；未就绪的后端动作继续回退 fallback 空态，不造本地假成功。

### 5.3 用户侧（`web/src/features/account`、`features/affiliate`）

- `account`：补钱包余额、账本流水、兑换码入口与表单；签到入口待后端 checkin 链路落地后再接。
- `features/affiliate`：接推广概览（推广码 + 统计 + 推广链接）、邀请人列表、本人返佣记录；当前 `getReferralOverview / listReferralRecords` 均为空态。

## 6. 优先级 / 施工顺序与复用判断

### 6.1 建议顺序

- **P0 —— 后端已就绪、纯前端接线（低风险，先收口）**
  1. payment 管理写轴前端端口 + 动作接线：查单 / 关单 / 手工对账（后端 `AdminWrite` 已落地）。
  2. 对账明细读轴接入 admin 抽屉；订单筛选参数透传。
  3. billing admin 读轴在 admin 配置对象落地：跨用户账本、兑换码批次/明细表格数据源已通，补表格/抽屉接线。
- **P1 —— 后端补齐读轴与导出，复用现有规则**
  1. payment records 三条扩展 CSV 导出（订单 / 批次 / 明细）。
  2. billing `AdminRead.ListOrders` 管理订单列表 + 筛选；affiliate `OverviewReader` 概览/邀请人/本人返佣。
  3. 兑换码停用写面（批次/单码）。
- **P2 —— 新不变量子包 + 迁移**
  1. payment 商品目录 CRUD（新子包 + 表列补齐）。
  2. payment 渠道配置 CRUD（新表 + 版本化/加密 + Gateway 配置解析）。
  3. 支付设置（货币/汇率）与积分策略（注册/签到赠送/倍率）走 policysettings 键注册 + 薄子包；billing 补注册/签到入账规则。
  4. billing 批量核对；后端就绪后再接前端批量勾选 UI。
- **P3 —— 用户侧收口**
  1. 钱包/账本/兑换前端接线；2. 推广概览/邀请人/返佣前端接线；3. 签到链路待后端策略与发放规则落地后接。

### 6.2 复用与边界判断

- **账本唯一写者**：充值入账、返佣入账、人工调账、退款/恢复一律经 billing `Wallet / OrderManager / CommissionCreditor`，payment 与 affiliate 不直写账本（现状 `slice1.go:832-860` 已遵守）。
- **策略值落 policysettings**：自动退款开关已在目录；支付货币/汇率、积分策略、推广模式/比例均应注册为 policysettings KeySpec，复用通用 `GET/PUT /admin/settings/{key}`，不另建系统配置表。
- **CSV 唯一实现落 records**：对账与订单导出在 payment `records/internal/csv` 单一实现（设计 `payment-admin-write-surface-2026-12-18.md` §3.2），前端只做下载触发。
- **渠道网关适配器是独立债务**：商品/渠道配置管理落地后，`Gateway.Query / Close / Notify` 的真实渠道实现仍是后续事项；当前桩返回 unavailable（`slice1.go:809-817`）。
- **已裁决事项**：旧商品/渠道配置/支付设置写面在 `payment-admin-write-surface-2026-12-18.md` §1 明确「本次不迁、另立设计」；本报告将其列为缺口 P2，不视为已落地。

### 6.3 不确定 / 待确认项

- 旧仓 GORM 表名未在模型内覆写 `TableName()`，报告中表名为 GORM 默认复数推断，落地迁移前需对照旧库实际表名复核。
- 旧仓用户推广中心页面文件路径本次未逐一确认；用户侧钱包/推广的旧页面细节以 `services/api/{wallet,referral}.ts` 端点为准。
- 当前仓 `topup_products` 表是否已覆盖旧商品的库存余量、周期限购、时段上下架全部列，需在建商品 CRUD 时对照旧 `TopupProduct` 类型（payments.ts:31-57）逐字段核对。
