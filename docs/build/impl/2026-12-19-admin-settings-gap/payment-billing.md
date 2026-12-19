# payment-billing lane 报告（2026-12-19 admin-settings-gap）

- Worktree：`F:\Trae projects\bashArt-greenfield-wt-payment-billing`
- 分支：`feat/admin-payment-billing`（基线 `742cee216`）
- 基线日期：2026-12-19（Asia/Shanghai）
- 范围：侦察报告 `04-billing-payment.md` P1 + 设计裁决 `payment-admin-write-surface-2026-12-18.md` 已裁决项；迁移号段 `00063–00065` 本 lane 独占。payment / affiliate 无 schema 变更，未占用 `00064` / `00065`；billing 仅落地 `00063_billing.sql`。

## 1. 状态（如实）

后端三能力（payment / billing / affiliate）读面、禁用写轴、批量核对与三条 CSV 导出已落地、提交并在本机 `go build` / 三能力 `go test` / `assembly` 测试 / `arch` 全绿。

前端两轮闭环：
- 三个能力包端口 / 合同 / 适配器 / 窄测；admin 装配翻译；ReferralPage 真实 affiliate 适配器接线（第一轮）。
- 第二轮补齐：billing 本人账户 / 流水读轴；account 页钱包余额 + 流水面板；对账批次明细抽屉与批次 / 明细 CSV 导出；兑换码批次 / 单码禁用写动作（行目标 + 二次确认弹窗，原因可留空）。

仍未闭环（详见第 4 节）：钱包流水仅首屏 20 条、未做“加载更多”分页；兑换码批次新建仍 disabled（后端无新建写面）；部分导出列名 / 回执口径与批量核对上限 / 枚举映射待裁决；PG 实库未在本机验证。

### 1.1 后端已落地

- **billing：兑换码批次 / 单码禁用 + 订单 admin 读 + 批量核对**
  - 迁移 `00063_billing.sql`：`redeem_batches` / `redeem_codes` 增 `disabled` / `disabled_at` / `disabled_by` 列与索引 `redeem_codes_batch_disabled_idx`；`migrations/ownership.txt` 已登记 `redeem_batches` / `redeem_codes`（billing）与 `affiliate_profiles` / `affiliate_bindings` / `affiliate_commissions`（affiliate）。
  - 合同：`OrderQuery` / `Order` / `OrderPage` / `ResolveItem` / `ResolveOutcome` / `ResolveBatchResult`；`AdminRead` 增 `GetRedeemCode` / `ListBillingOrders`；`OrderManager` 增 `AdminResolveBatch` / `DisableRedeemBatch` / `DisableRedeemCode`。`OrderFilter` DTO 留在 `contract.go`（G3：deps.go 类型不得被 store 引用）。
  - store：条件更新（已兑换 / 已禁用零命中）；审计与状态变更同一事务落库，审计回调失败整笔回滚；兑码条件 `claimCodeSQL` 追加 `AND disabled = FALSE`；已兑换码拒绝禁用。
  - contracttest：memory 实现新轴；形状断言 `OrderManager = 15`、`AdminRead = 5`。
  - HTTP：`POST /billing/admin/redeem-batches/{id}/disable`、`POST /billing/admin/redeem-codes/{id}/disable`、`POST /billing/admin/orders/resolve-batch`；读面 `GET /billing/admin/redeem-codes/{id}`、`GET /billing/admin/orders`。Actor 来自会话解析，请求体不携带 actor。
- **payment：三条扩展 CSV 导出**
  - 合同 `api.AdminExport`：`ExportOrdersCSV` / `ExportReconciliationsCSV` / `ExportItemsCSV` 返 `[]byte`；seam `Payments` 注入三导出；store 抽 `ordersWhere` 共享 where，导出查询受 `MaxExportRows = 10000` 上限约束；CSV 字段经 `renderCSV` / `formatTime` / `csvField` 防公式注入。
  - module 对齐 `_ api.AdminExport` 并转发；assembly `wirePayment` 注入 `AdminExport: module`。
  - HTTP：`GET /payment/admin/orders/export`、`GET /payment/admin/runs/export`、`GET /payment/admin/items/export?run_id=&result=`；既有按日报告 `GET /payment/admin/reconciliations/export?day=` 保留。
- **affiliate：概览 / 邀请人 / 本人返佣读面**
  - 合同：`ReferralStats` / `ReferralOverview` / `ReferralInvitee` / `ReferralInviteeQuery` / `ReferralInviteePage`；`OverviewReader` seam（`ProfileByUserID` / `Stats` / `Invitees` / `OwnCommissions`）。
  - store 投影 `affiliate_bindings` / `affiliate_commissions`（绑定数 / 付费邀请人数 / 佣金汇总 / 单邀请人汇总 / 本人返佣过滤）；module 转发并归一化分页。
  - HTTP：`GET /affiliate/overview`、`GET /affiliate/invitees`、`GET /affiliate/commissions`（调用者来自会话，不传 `user_id`）；assembly 注入 `Reader: store`。

### 1.2 前端已落地

- **能力包**（`web/src/capabilities/{payment,billing,affiliate}`）：
  - payment：`PaymentAdminExportPort`（orders / runs / items CSV）+ 读轴 `listReconciliationItems`；适配器按筛选拼 query 并封 `text/csv` Blob。
  - billing：批次 / 单码 `Disabled` / `DisabledAt` / `DisabledBy` 投影；`OrderQuery` / `Order` / `OrderPage` / `ResolveItem` / `ResolveOutcome` / `ResolveBatchResult`；端口拆 `BillingAdminOrderReadPort`（`listOrders` / `getRedeemCode`）、`BillingAdminWritePort`（`disableBatch` / `disableCode` / `resolveBatch`）与 `BillingSelfReadPort`（`account` / `ledger`）；适配器解包 `{batch}` / `{code}` 信封，POST 批量核对，解码本人 `/billing/account` `{account}` 与 `/billing/ledger` 小写 `{entries,total}` 信封。
  - affiliate：概览 / 邀请人 / 本人返佣合同与 `AffiliateOverviewReaderPort`；适配器打 `/affiliate/overview`、`/affiliate/invitees`、`/affiliate/commissions`。
  - 三包窄测覆盖：查询 / 分页参数编码、信封解包、错误分类映射、AbortSignal 透传、空值字段不下发。
- **admin 装配与域端口**：
  - `AdminPorts` 增 `listPaymentReconciliationItems(runId)`、`listRedeemCodes(batchId)`、`listBillingOrders()`、三导出 CSV、`disableRedemptionBatch` / `disableRedemptionCode`；`unavailable-ports.ts` 回退对未接通轴返空页 / `null` Blob / `unavailable` 写回执，不造假成功。
  - `payment-admin-ports.ts` / `billing-admin-ports.ts` 能力 pick 扩到新读 / 写轴并做行映射；分类化失败归一为 `null` 或 `AdminWriteResult`。
  - **对账明细抽屉**：`payment-reconciliations` 行打开抽屉，按 `runId` 拉 `listPaymentReconciliationItems`，含加载 / 空态 / 错误态；脚注“导出明细 CSV”调 `exportPaymentItemsCsv(runId)`；顶部“导出批次 CSV”调 `exportPaymentRunsCsv`。
  - **兑换码抽屉**：`redemption-codes` 批次行打开单码抽屉，按 `batchId` 拉 `listRedeemCodes`；头部“禁用批次”、行内“禁用单码”均经二次确认弹窗（原因可留空），写成功后重读父列表 / 抽屉，失败按回执落 Notice。
  - `use-admin-action.ts`：直接导出轴经设备下载；写轴分类化回执归一成功 / 失败 Notice；在途请求随卸载或重复触发 abort。
- **用户侧 account / wallet**：
  - `account-capability-ports.ts` 注入 billing 本人读轴；`AccountPorts` 增 `getWalletBalance()` / `getWalletLedger({limit,offset})`；`wallet` 分组接入左导航与 `WalletPane`，展示可用 / 预留积分与近期流水，空态 / 错误态显式区分；微积分 → 积分换算收敛在 `account/model/format.ts`（`microcreditsToCredits`），前端不持 big.Int 运算。
  - `affiliate-feature-ports.ts` 把能力 reader 投影成 `AffiliatePorts`（失败归一空态）；`route-modules.ts` 的 `ReferralPage` 注入真实 affiliate 适配器。

## 2. 提交哈希

- 基线：`742cee216`（docs(recon) 04-billing-payment）。
- 后端：
  - `4aa128902` feat(billing): admin redeem disable, order read and batch resolve
  - `905342d12` fix(billing): keep OrderFilter DTO in contract.go to satisfy G3 seam references
  - `cb4668003` feat(payment): admin CSV export for orders, reconciliation runs and items
  - `90f32f89a` feat(affiliate): user-side overview, invitee list and own-commission read surface
- 前端：
  - `084f300b5` feat(web/capabilities): expand payment/billing/affiliate ports, adapters and narrow tests
  - `ba617e405` feat(web/admin): wire payment/billing/affiliate admin ports and referral page adapter
  - `3f517620d` feat(web/billing): add self account and ledger read axis
  - `3c46a624c` feat(web/account): wire wallet balance and ledger to billing self read axis
  - `d94ca5b52` feat(web/admin): reconciliation detail drawer and redeem disable write actions
  - `abd8fc9d4` docs(admin-settings-gap): update payment-billing lane for wallet, drawer and disable closures
- i18n 生成产物 `registry.ts` / `boot-messages.json` 已随本轮生成并与 `i18n:check` 一致；未合并、未推送；`web/dist/` 为构建产物，未纳入提交。

## 3. 测试证据（本机实跑）

| 命令 | 结果 |
| --- | --- |
| `go build ./...`（backend） | 通过，无编译错误 |
| `go test -count=1 ./capability/payment/... ./capability/billing/... ./capability/affiliate/...` | 全部通过（既有 + 新增 SQLite 实库窄测） |
| `go test -count=1 ./assembly/...` | 通过（含 `affiliate_surface_test.go` 真实图 HTTP 路由与佣金端到端用例） |
| `go run ./scripts/arch --quiet` | `arch: OK (0 findings, no baseline, no exemptions)`；其余 observe 为子包导出计数 / 能力对齐建议，非准入失败 |
| `bun run typecheck`（web） | 通过（`tsc --noEmit --pretty false` 无报错） |
| 窄测 `bun test --isolate`（payment / billing / affiliate 能力包 + `app/adapters` + admin + account） | 119 pass / 0 fail，723 expect() |
| 全量 `bun test --isolate` | 1031 pass / 0 fail，9836 expect()（174 文件） |
| `bun run lint`（`node scripts/guard.mjs`） | 通过（826 文件）；剩余 G22a / G24 提示为基线既有债务，非本 lane 引入 |
| `bun run i18n:gen && bun run i18n:check` | 注册表一致（2271 keys × 2 locales） |
| `bun run build` | 通过，`dist/.vite/manifest.json` 生成；bundle 归属守卫随构建产物通过 |

### 3.1 后端窄测覆盖点（SQLite 实库）

- billing `store/disable_orders_sqlite_test.go`：
  - `TestSQLite_DisableBatchFlagsUnredeemedCodesAndIsIdempotent`：批次 / 未兑换码禁用幂等；
  - `TestSQLite_DisabledCodeCannotClaim`：已禁用码拒兑；
  - `TestSQLite_DisableAuditRollsBack`：审计回调失败同事务回滚，不落半状态；
  - `TestSQLite_ListBillingOrdersFilters`：订单 admin 列表筛选。
- payment `store/sqlite_test.go`：`TestSQLite_ExportMethodsReuseFiltersAndStayBounded`——三导出复用既有读筛选、受 `MaxExportRows` 行数上限约束、缺 `run_id` 拒兑。
- affiliate `store/sqlite_test.go`：`TestSQLite_OverviewInviteesAndOwnCommissions`——资料 / 统计聚合 / 邀请人分页 / 本人返佣过滤。

### 3.2 前端窄测覆盖点

- billing 适配器：`account` 解包 `{account}` 信封映射余额；`ledger` 编码 `limit/offset` 并解码小写 `{entries,total}` 信封。
- account 装配：`getWalletBalance` 微积分 → 积分换算（2 / 0.5）；`getWalletLedger` 字段映射（类型 / 金额 / 余额后 / 备注 / 参考键 / 订单号 / 时间）。
- admin 注册表 / 挂载：对账批次配置声明 `listPaymentReconciliationItems` 抽屉与 `exportRuns` 动作；批次行渲染明细入口；兑换码抽屉端口 / 行目标闭环。

### 3.3 未验证环境（如实登记）

- **PG 实库 DSN 本机未设置**：涉 SQL 变动仅以 SQLite 实库窄测覆盖；PG 路径（方言占位符、索引、big.Int 列读写）未在本机验证。
- 并发 / 幂等 / 回滚适用项：基线既有测试覆盖；新增禁用 / 导出路径按上述窄测落地，PG 复核留债。

## 4. 遗留债务 / 待裁决（下一轮承接清单）

### 4.1 钱包流水分页（首屏 20 条，未做“加载更多”）

- `WalletPane` 经 `getWalletLedger({limit:20, offset:0})` 拉首屏；抽屉 / 面板内未接 `offset` 累加、总条数与“加载更多”。
- 落点：account 域端口补分页状态 → 面板按 `total` 启用加载更多 / 翻页；空态与错误态沿用现有外壳。

### 4.2 对账明细 / 导出边界（抽屉已闭环，口径待裁决）

- 明细抽屉按 `runId` 拉 items；脚注导出当前批次明细 CSV；批次列表顶部导出 runs CSV。
- 待裁决：items 导出是否携带 `result` 筛选；runs / items CSV 列名、文件名、空态回执形态（`Blob | null` vs 空 CSV）；抽屉内是否需要批次级时间范围。

### 4.3 兑换码批次新建（写面未建，按钮 disabled）

- 批次 / 单码禁用已经抽屉 + 二次确认闭环；`newBatch` 动作仍 `disabled: true`，后端无新建兑换码写面（生成规则 / 有效期 / 额度 / 备注合同未固化）。
- 落点：后端建批次命令面 → 前端表单 / 二次确认 → 成功重读批次列表；与后端互斥 / 审计口径对齐。

### 4.4 待裁决合同口径（后端合同未固化，前端按最小投影）

- 批量核对上限条数与部分成功回执形态（`Outcomes` / `Settled` / `Refunded` / `Failed` / `Skipped` 计数与逐条 `Message`）。
- affiliate 待结算 / 已结算枚举与前端字段映射；概览是否含时段筛选。

### 4.5 二次确认 / 互斥 / 审计对齐

- 禁用二次确认弹窗已落地（原因可留空）；手工对账、批量核对的前端确认弹窗与后端互斥条件 / 同事务审计要求仍需逐条对齐；当前前端写轴只落分类化 Notice 回执，未做弹窗互斥锁。

## 5. 共享文件冲突点（集成合并时需协调）

后端：
- `backend/capability/payment/api/{contract.go,deps.go}`、`store/queries.go`、`surface/http/handler.go`、`module.go`、`assembly/slice1.go`、`api/contracttest/contracttest.go`：导出轴扩包。
- `backend/capability/billing/api/{contract.go,deps.go}`、`store/{store.go,queries.go}`、`records/records.go`、`surface/http/handler.go`、`module.go`、`assembly/slice1.go`：禁用 / 订单读 / 批量核对。
- `backend/capability/affiliate/api/contract.go`、`store/store.go`、facade、`surface/http/handler.go`、`module.go`、装配：概览 / 邀请人 / 本人返佣。
- 迁移：`00063_billing.sql` 已用；`00064_payment.sql`、`00065_affiliate.sql` 未占用（无 schema 变更，不得占用其他 lane 号段）。

前端：
- `web/src/features/admin/model/configs/registry.ts`（动作启用 / intent / 抽屉声明 / 端口名）。
- `web/src/app/routes/route-modules.ts`（admin 装配链、`SettingsPage` identity+billing 注入、`ReferralPage` 真实适配器注入）。
- `web/src/app/adapters/{admin-capability-ports,payment-admin-ports,billing-admin-ports,affiliate-feature-ports,account-capability-ports}.ts`。
- `web/src/features/admin/api/unavailable-ports.ts`（已接项移除，回退仅保留确实未接通轴）。
- `web/src/capabilities/{payment,billing,affiliate}/{contracts,ports,adapter}.ts` 及对应 `adapter.test.ts`。
- `web/src/features/account/**`（钱包面板 / 端口 / 换算 / 文案）、`web/src/features/affiliate/**`（用户侧返佣读面）。
- i18n：`web/src/i18n/generated/registry.ts`、各 feature `messages/{zh-CN,en-US}.ts`（生成产物随 `i18n:gen` 更新，不手改）。

## 6. 设计裁决对齐说明（write-surface-2026-12-18）

- 裁决 #1（渠道 fail-closed，D-1）：Gateway `Query` 未接渠道 / 传输失败返 `ErrGatewayUnavailable`，订单保持 pending；未造假渠道实现。
- 裁决 #2（审计同事务，D-2）：禁用 / 核对等写路径审计随同事务提交或回滚；无状态变化的动作不写审计行；审计回调失败整笔回滚（窄测覆盖）。
- 裁决 #10（商品 / 渠道 / 设置 CSV 不迁入本写面）：本 lane 仅落订单 / 对账批次 / 对账明细三条导出，不迁移商品、渠道、设置类导出。
- 二次确认 / 互斥 / 审计：手工对账按会话 actor、day-keyed upsert 幂等；前端禁用弹窗已落地，批量核对互斥待 4.5 对齐。

## 7. 下一步建议（交接给集成者 / 下一轮）

1. 补 4.1 钱包流水分页（offset 累加 / total / 加载更多）。
2. 建 4.3 兑换码批次新建写面（后端命令 + 前端表单 / 确认）。
3. 回销 4.2 / 4.4 待裁决口径：导出列名 / 文件名 / 空态回执、items 筛选、批量核对上限与部分成功形态、affiliate 枚举映射。
4. PG 实库 DSN 就绪后补 PG 路径验证，回销 3.1 / 3.3 登记的未验证债务。
