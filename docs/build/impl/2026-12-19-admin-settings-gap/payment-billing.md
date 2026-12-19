# payment-billing lane 报告（2026-12-19 admin-settings-gap）

- Worktree：`F:\Trae projects\bashArt-greenfield-wt-payment-billing`
- 分支：`feat/admin-payment-billing`（基线 `742cee216`）
- 基线日期：2026-12-19（Asia/Shanghai）
- 范围：侦察报告 `04-billing-payment.md` P1 + 设计裁决 `payment-admin-write-surface-2026-12-18.md` 已裁决项；迁移号段 `00063–00065` 本 lane 独占。payment / affiliate 无 schema 变更，未占用 `00064` / `00065`；billing 仅落地 `00063_billing.sql`。

## 1. 状态（如实）

后端三能力（payment / billing / affiliate）读面、禁用写轴、批量核对与三条 CSV 导出已全部落地、提交并在本机 `go build` / 三能力 `go test` / `assembly` 测试 / `arch` 全绿；前端三个能力包端口 / 合同 / 适配器 / 窄测、admin 装配翻译、ReferralPage 真实适配器接线已落地并通过 typecheck / 窄测 / lint / i18n check / build。

未闭环部分（详见第 4 节）：用户侧 account/wallet 本人读面未接；对账明细抽屉与行选择 UI 未建；兑换码禁用按钮缺目标选择 / 二次确认上下文，registry 中保持禁用；部分导出列名 / 回执口径仍待裁决；PG 实库未在本机验证。

### 1.1 后端已落地（本轮新增）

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

### 1.2 前端已落地（本轮新增）

- **能力包**（`web/src/capabilities/{payment,billing,affiliate}`）：
  - payment：`PaymentAdminExportPort`（orders / runs / items CSV）+ 读轴 `listReconciliationItems`；适配器按筛选拼 query 并封 `text/csv` Blob。
  - billing：批次 / 单码 `Disabled` / `DisabledAt` / `DisabledBy` 投影；`OrderQuery` / `Order` / `OrderPage` / `ResolveItem` / `ResolveOutcome` / `ResolveBatchResult`；端口拆 `BillingAdminOrderReadPort`（`listOrders` / `getRedeemCode`）与 `BillingAdminWritePort`（`disableBatch` / `disableCode` / `resolveBatch`）；适配器解包 `{batch}` / `{code}` 信封，POST 批量核对。
  - affiliate：概览 / 邀请人 / 本人返佣合同与 `AffiliateOverviewReaderPort`；适配器打 `/affiliate/overview`、`/affiliate/invitees`、`/affiliate/commissions`。
  - 三包窄测覆盖：查询 / 分页参数编码、信封解包、错误分类映射、AbortSignal 透传、空值字段不下发。
- **admin 装配与域端口**：
  - `AdminPorts` 增 `listPaymentReconciliationItems(runId)`、`listBillingOrders()`、三导出 CSV、`disableRedemptionBatch` / `disableRedemptionCode`；`unavailable-ports.ts` 回退对未接通轴返空页 / `null` Blob / `unavailable` 写回执，不造假成功。
  - `payment-admin-ports.ts` / `billing-admin-ports.ts` 能力 pick 扩到新读 / 写轴并做行映射；分类化失败归一为 `null` 或 `AdminWriteResult`。
  - registry：`payments` 挂 `exportOrders` 直接导出动作（intent `exportPaymentOrders`）；`redemption-codes` 禁用动作、对账批次 / 明细导出按钮因缺行选择 / 抽屉上下文保持禁用（见第 4 节债务）。
  - `use-admin-action.ts`：直接导出轴（无日期对话框）经设备下载，`null` / 异常落 Notice；在途请求随卸载或重复触发 abort。
  - 用户侧：`affiliate-feature-ports.ts` 把能力 reader 投影成 `AffiliatePorts`（失败归一空态）；`route-modules.ts` 的 `ReferralPage` 由 `createUnavailableAffiliatePorts()` 改为注入真实 affiliate 适配器。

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
- 未合并、未推送；`web/dist/` 为构建产物，未纳入提交。

## 3. 测试证据（本机实跑）

| 命令 | 结果 |
| --- | --- |
| `go build ./...`（backend） | 通过，无编译错误 |
| `go test -count=1 ./capability/payment/... ./capability/billing/... ./capability/affiliate/...` | 全部通过（既有 + 新增 SQLite 实库窄测） |
| `go test -count=1 ./assembly/...` | 通过（含 `affiliate_surface_test.go` 真实图 HTTP 路由与佣金端到端用例） |
| `go run ./scripts/arch --quiet` | `arch: OK (0 findings, no baseline, no exemptions)`；其余 observe 为子包导出计数 / 能力对齐建议，非准入失败 |
| `bun run typecheck`（web） | 通过（`tsc --noEmit --pretty false` 无报错） |
| 窄测 `bun test --isolate`（payment / billing / affiliate 能力包 + `app/adapters` + admin hooks） | 52 pass / 0 fail，176 expect() |
| 全量 `bun test --isolate` | 1029 pass / 0 fail，9773 expect()（174 文件） |
| `bun run lint`（`node scripts/guard.mjs`） | 通过（824 文件）；剩余 G22a / G24 / G24b 提示为基线既有债务，非本 lane 引入 |
| `bun run i18n:gen && bun run i18n:check` | 注册表一致（2247 keys × 2 locales） |
| `bun run build` | 通过，`dist/.vite/manifest.json` 生成；bundle 归属守卫随构建产物通过 |

### 3.1 后端窄测覆盖点（SQLite 实库）

- billing `store/disable_orders_sqlite_test.go`：
  - `TestSQLite_DisableBatchFlagsUnredeemedCodesAndIsIdempotent`：批次 / 未兑换码禁用幂等；
  - `TestSQLite_DisabledCodeCannotClaim`：已禁用码拒兑；
  - `TestSQLite_DisableAuditRollsBack`：审计回调失败同事务回滚，不落半状态；
  - `TestSQLite_ListBillingOrdersFilters`：订单 admin 列表筛选。
- payment `store/sqlite_test.go`：`TestSQLite_ExportMethodsReuseFiltersAndStayBounded`——三导出复用既有读筛选、受 `MaxExportRows` 行数上限约束、缺 `run_id` 拒兑。
- affiliate `store/sqlite_test.go`：`TestSQLite_OverviewInviteesAndOwnCommissions`——资料 / 统计聚合 / 邀请人分页 / 本人返佣过滤。

### 3.2 未验证环境（如实登记）

- **PG 实库 DSN 本机未设置**：涉 SQL 变动仅以 SQLite 实库窄测覆盖；PG 路径（方言占位符、索引、big.Int 列读写）未在本机验证。
- 并发 / 幂等 / 回滚适用项：基线既有测试覆盖；新增禁用 / 导出路径按上述窄测落地，PG 复核留债。

## 4. 遗留债务 / 待裁决（下一轮承接清单）

### 4.1 用户侧 account / wallet 读面（未接线）

- billing 能力适配器尚未暴露本人 `/billing/account`、`/billing/ledger` 读端口；`AccountPorts` 现有方法不含余额 / 流水 / 钱包历史，账号页钱包展示仍在回退空态。
- 落点：billing 能力包补 self 账户 / 流水端口 → 装配到 account 域端口 → account 页接真实适配器；金额 big.Int 按设计口径做精度展示，禁止 float64 渲染。

### 4.2 对账明细抽屉与行选择 UI（端口就绪，UI 未建）

- `listPaymentReconciliationItems(runId)` 端口与适配器已就绪；明细抽屉组件未挂载，列表缺行选择上下文。
- `exportPaymentItems` 动作当前回退不可用提示；`/payment/admin/runs/export`、`/payment/admin/items/export` 两条导出按钮未在 registry 暴露，待抽屉 + 选择 UI 落地后启用。
- 落点：明细抽屉声明式挂载 → 选中批次 `runId` 调 items 读轴 / 导出 → registry 补 runs / items 动作与 intent 闭环。

### 4.3 兑换码禁用动作上下文（写轴闭环，按钮保持禁用）

- 能力写方法 `disableBatch` / `disableCode` 与 admin 域端口已闭环；`redemption-codes` 的禁用按钮缺目标 id 行选择 / 二次确认 UI，registry 中保持 `disabled: true`，不造假禁用链路。
- 落点：行选择 + 二次确认弹窗 → 调禁用端口 → 成功 / 失败 Notice 回执；与后端互斥 / 审计口径对齐（见 4.5）。

### 4.4 待裁决合同口径（后端合同未固化，前端按最小投影）

- 三条导出的列名 / 文件名 / 空态回执口径（`Blob | null` vs 空 CSV）。
- 批量核对上限条数与部分成功回执形态（`Outcomes` / `Settled` / `Refunded` / `Failed` / `Skipped` 计数与逐条 `Message`）。
- affiliate 待结算 / 已结算枚举与前端字段映射；概览是否含时段筛选。

### 4.5 二次确认 / 互斥 / 审计对齐

- 手工对账二次确认、禁用、批量核对的前端确认弹窗口径，需与后端互斥条件 / 同事务审计要求逐条对齐；当前前端仅落 Notice 回执，未做弹窗互斥。

## 5. 共享文件冲突点（集成合并时需协调）

后端：
- `backend/capability/payment/api/{contract.go,deps.go}`、`store/queries.go`、`surface/http/handler.go`、`module.go`、`assembly/slice1.go`、`api/contracttest/contracttest.go`：导出轴扩包。
- `backend/capability/billing/api/{contract.go,deps.go}`、`store/{store.go,queries.go}`、`records/records.go`、`surface/http/handler.go`、`module.go`、`assembly/slice1.go`：禁用 / 订单读 / 批量核对。
- `backend/capability/affiliate/api/contract.go`、`store/store.go`、facade、`surface/http/handler.go`、`module.go`、装配：概览 / 邀请人 / 本人返佣。
- 迁移：`00063_billing.sql` 已用；`00064_payment.sql`、`00065_affiliate.sql` 未占用（无 schema 变更，不得占用其他 lane 号段）。

前端：
- `web/src/features/admin/model/configs/registry.ts`（动作启用 / intent / 端口名）。
- `web/src/app/routes/route-modules.ts`（admin 装配链、`ReferralPage` 真实适配器注入）。
- `web/src/app/adapters/{admin-capability-ports,payment-admin-ports,billing-admin-ports,affiliate-feature-ports}.ts`。
- `web/src/features/admin/api/unavailable-ports.ts`（已接项移除，回退仅保留确实未接通轴）。
- `web/src/capabilities/{payment,billing,affiliate}/{contracts,ports,adapter}.ts` 及对应 `adapter.test.ts`。
- `web/src/features/affiliate/**`、`web/src/features/account/**`（用户侧 wallet 接线为下一轮）。
- i18n：`web/src/i18n/generated/registry.ts`、各 feature `messages/{zh-CN,en-US}.ts`（生成产物随 `i18n:gen` 更新，不手改）。

## 6. 设计裁决对齐说明（write-surface-2026-12-18）

- 裁决 #1（渠道 fail-closed，D-1）：Gateway `Query` 未接渠道 / 传输失败返 `ErrGatewayUnavailable`，订单保持 pending；未造假渠道实现。
- 裁决 #2（审计同事务，D-2）：禁用 / 核对等写路径审计随同事务提交或回滚；无状态变化的动作不写审计行；审计回调失败整笔回滚（窄测覆盖）。
- 裁决 #10（商品 / 渠道 / 设置 CSV 不迁入本写面）：本 lane 仅落订单 / 对账批次 / 对账明细三条导出，不迁移商品、渠道、设置类导出。
- 二次确认 / 互斥 / 审计：手工对账按会话 actor、day-keyed upsert 幂等；前端确认弹窗与批量核对互斥待 4.5 落地对齐。

## 7. 下一步建议（交接给集成者 / 下一轮）

1. 接 4.1 用户侧 wallet：billing self 账户 / 流水端口 → account 域装配 → 账号页真实适配器。
2. 接 4.2 对账明细抽屉 + 行选择，启用 runs / items CSV 导出动作；接 4.3 禁用按钮的目标选择与二次确认。
3. 回销 4.4 待裁决口径：导出列名 / 文件名 / 空态回执、批量核对上限与部分成功形态、affiliate 枚举映射。
4. PG 实库 DSN 就绪后补 PG 路径验证，回销 3.1 / 3.2 登记的未验证债务。
