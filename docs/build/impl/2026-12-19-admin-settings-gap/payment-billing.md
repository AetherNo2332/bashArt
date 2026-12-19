# payment-billing lane 报告（2026-12-19 admin-settings-gap）

- Worktree：`F:\Trae projects\bashArt-greenfield-wt-payment-billing`
- 分支：`feat/admin-payment-billing`（基线 `742cee216`）
- 基线日期：2026-12-19（Asia/Shanghai）
- 范围：侦察报告 `04-billing-payment.md` P1 + 设计裁决 `payment-admin-write-surface-2026-12-18.md` 全部已裁决项；迁移号段 `00063–00065`（与 identity-access / logs-feedback / appearance 等 lane 的号段不冲突；基线现有最大迁移为 `00050`，`00051–00062` 归属其他 lane，本 lane 未占用）。

## 1. 状态（如实）

**本轮未落地业务代码增量。** 本轮完成的是：共同简报 / 侦察报告 / 两份设计文档的通读、基线代码对齐研判、以及 mandated 验证命令在基线上的证据采集。后端三个能力（payment / billing / affiliate）与前端 capabilities / admin 装配的现状已逐处核对，缺口清单见第 4 节。

> 说明：本 lane 原计划按子模块拆并行实现（payment 写面+CSV、billing 兑换码/订单/核对、affiliate 读面、前端 capabilities、admin/用户侧接线）。会话预算内未能在保证“可编译 + 窄测通过”的前提下完成后端合同/store/HTTP/装配/迁移与前端适配器的闭环，故**不提交半成品代码**，避免把不可编译或未验证的改动合入集成基线。下文缺口即下一轮需要承接的实现面。

### 1.1 基线已落地（核对确认，非本轮新增）

- **后端 payment**
  - `api.AdminWrite` 三动作已就位：`RunReconciliation`（手工对账）、`QueryOrder`（查单）、`CloseOrder`（关单）；Actor 来自会话解析并二次校验；审计在同一事务内落库（`AdvanceThen` / `RecordReconciliationThen`）。
  - `api.AdminRead` 读面已就位：订单分页、对账批次分页、批次明细分页。
  - Gateway `Query` 按设计 **fail-closed**：未接渠道 / 传输失败返回 `ErrGatewayUnavailable`，订单保持 pending；未造假渠道实现（对应裁决 D-1）。
  - 既有对账日 CSV 导出：`Pay.ExportCSV(day)` + `GET /payment/admin/reconciliations/export?day=`。
- **后端 billing**
  - 兑换码批次 / 单码列表读面：`ListRedeemBatches`、`ListRedeemCodes`；单订单读 `Order(orderID)`；单条管理员核对 `AdminResolve`。
  - 管理员额度流水 `AdminLedger`、`CreateRedeemBatch`、`AdminGrant` 等已就位。
- **后端 affiliate**
  - 绑定 `Bind`、佣金记录 `Commission` / `CommissionForOrder`、设置 `Settings`、佣金分页 `ListCommissions` 已就位。
- **前端**
  - 能力包 `capabilities/payment`、`capabilities/billing`、`capabilities/affiliate` 的合同 / 端口 / 适配器与窄测已存在（32 条窄测通过）。
  - admin 装配链已在 `app/routes/route-modules.ts` 组合：`createBillingAdminPorts` → `createPaymentAdminPorts` → `createAdminCapabilityPorts`（policySettings / assets / affiliate），回退为 `createUnavailableAdminPorts()`。
  - admin `payments` 配置已挂“导出对账 CSV”动作（intent `exportPaymentReconciliation`）；`redemption-codes` 的禁用 / 新建批次、`credit-operations` 的退款按钮在 registry 中仍为 `disabled: true`。

## 2. 提交哈希

- 基线：`742cee216`（docs(recon) 04-billing-payment）。
- 本轮：**无业务代码提交**；仅本报告随分支提交。未合并、未推送、未触碰主 worktree 或其他 lane。

## 3. 测试证据（基线实跑）

| 命令 | 结果 |
| --- | --- |
| `go build ./...`（backend） | 通过，无编译错误 |
| `go test ./capability/payment/... ./capability/billing/... ./capability/affiliate/...` | 全部通过（既有 SQLite 实库窄测） |
| `go run ./scripts/arch --quiet` | `arch: OK (0 findings, no baseline, no exemptions)`；其余为 observe 提示（子包导出计数 / 能力对齐建议），非准入失败 |
| `bun run typecheck`（web） | 通过（`tsc --noEmit --pretty false` 无报错） |
| `bun run lint`（`node scripts/guard.mjs`） | 通过（822 文件，guard 通过） |
| `bun test --isolate src/capabilities/payment src/capabilities/billing src/capabilities/affiliate src/app/adapters` | 32 pass / 0 fail，111 expect() |
| `bun run i18n:check` | **基线漂移，未通过**：`boot-messages.json` 与 app 文案不一致；i18n 注册表镜像与源文案生成结果不一致（疑手改 / 格式漂移）。需先 `bun run i18n:gen` 再 check；该项为既有债务，非本轮引入 |
| `bun run build` | 本轮未执行（typecheck 已过；build 留待实现闭环后复跑） |

### 3.1 未验证环境（如实登记）

- **PG 实库 DSN 本机未设置**：所有涉 SQL 变动均应写 SQLite 实库窄测（沿用现有 `store/sqlite_test.go` 模式），PG 路径未在本机验证。既有未验证债务（如设计 / 落地文档登记的 `00049` 等）继续挂账，未在本轮补验。
- 并发 / 幂等 / 回滚适用项：基线既有测试覆盖；新增写路径需补“条件更新 + 同事务审计 + 回滚”窄测。

## 4. 遗留债务 / 待裁决（下一轮承接清单）

### 4.1 后端 payment — 三条扩展 CSV 导出（设计 §2.2，尚未落地）

落点（按设计，不造假渠道）：
- 合同：新增 `api.AdminExport`（订单 / 对账批次 / 对账明细三类导出），或在 `AdminRead` 旁扩展导出轴；导出筛选复用现有 `OrderQuery` / `ReconciliationQuery` / `ReconciliationItemQuery`。
- store：现有分页查询抽 where 构造，新增不分页导出查询（受 `MaxExportRows` 上限约束）；CSV 字段防公式注入（复用现有 `RenderCSV` 规则）。
- HTTP：`GET /payment/admin/orders/export`、`GET /payment/admin/reconciliations/runs/export`、`GET /payment/admin/reconciliations/items/export`；Actor 仍由会话解析，请求体不得携带 actor。
- module / 装配：`Module` 转发；`assembly/slice1.go` 接线；合同测试 `contracttest.go` 补导出轴断言。
- 待裁决：三条导出的列名 / 文件名 / 空态回执口径（`Blob | null` vs 空 CSV）需与前端动作口径对齐。

### 4.2 后端 billing — 兑换码禁用 / 订单 admin 读 / 批量核对（P1，尚未落地）

- **兑换码禁用（批次 + 单码，含审计）**
  - 迁移 `00063_billing.sql`：`redeem_batches` / `redeem_codes` 增 `disabled`（及 `disabled_at` / `disabled_by`）列；未兑换码可禁用，已兑换码拒绝禁用（返回 `ErrIllegalTransition` / `ErrInvalidRequest`）。
  - store：条件更新 `DisableBatch` / `DisableCode`（已兑换 / 已禁用为零命中）；审计走 `Then` 同事务落库。
  - 合同 / module / HTTP：`DisableRedeemBatch`、`DisableRedeemCode`；`POST /billing/admin/redeem-batches/{id}/disable`、`POST /billing/admin/redeem-codes/{id}/disable`。
  - 单码明细读：补 `GetRedeemCode`（按 id / code），现有 `ListRedeemCodes` 保留分页。
- **`billing_orders` admin 读**：补管理员订单列表（状态 / 能力 / 用户关键字 / 时间区间筛选 + 分页），store 查询与 `OrderQuery` 校验；单订单读 `Order` 已存在。
- **批量核对**：`AdminResolveBatch`（按订单 id 列表逐条套用现有 `AdminResolve` 规则，逐条记审计，返回每单 `settled / refunded / skipped / error` 摘要；不得一条失败整批回滚，也不得静默跳过）。HTTP：`POST /billing/admin/orders/resolve-batch`。
- 待裁决：批量核对的上限条数、部分成功回执形态、与既有 `AdminResolve` 幂等键的关系。

### 4.3 后端 affiliate — 概览 / 邀请人 / 本人返佣读面（P1，尚未落地）

- **概览**：推广码 + 绑定状态 + 累计 / 待结算佣金 + 邀请人数等聚合读（读 `affiliate_bindings` / `affiliate_commissions`，按 00047 schema 现有列）。
- **邀请人（邀请列表）**：被邀请用户分页 + 绑定状态 + 佣金汇总。
- **本人返佣**：当前用户自己的佣金明细分页（与后台 `ListCommissions` 区分调用方）。
- 落点：`api` 读端口 → store 聚合查询 → facade → HTTP 路由 → module / 装配；窄测覆盖空态 / 分页 / 金额 big.Int 解码。
- 待裁决：佣金“待结算 / 已结算”状态枚举与前端字段映射；概览是否含时段筛选。

### 4.4 前端 — 能力包扩包 / admin 接线 / 用户侧（尚未闭环）

- **能力包**：`payment` / `billing` / `affiliate` 的 `contracts.ts` / `ports.ts` / `adapter.ts` 补 §4.1–4.3 对应端口与编码解码；适配器窄测补分类错误、AbortSignal 透传、空值字段不下发。
- **admin**：
  - `redemption-codes` 禁用按钮由 `disabled: true` 启用，接真实 adapter；`newBatch` / 退款按钮按后端就绪度决定启用或继续挂账。
  - 对账明细抽屉、订单 / 批次 / 明细导出动作；`admin-capability-ports.ts` 与 `payment-admin-ports.ts` / `billing-admin-ports.ts` 补真实方法，`unavailable-ports.ts` 移除已接项（回退仅保留确实未接通的轴）。
  - registry 动作 intent 与端口方法名一一对应；表单 / 抽屉遵守声明式框架，不直连 services。
- **用户侧**：
  - wallet（充值 / 钱包历史 / 订单）：按报告优先级接通余额、流水、订单读面。
  - 推广中心（`features/affiliate` / `ReferralPage`）：当前 `route-modules.ts:79-82` 仍用 `createUnavailableAffiliatePorts()`，需接真实 affiliate 适配器（概览 / 邀请人 / 本人返佣）。
- **i18n**：文案走 `messages/{zh-CN,en-US}` + `i18n:gen`，禁硬编码中文；大额 big.Int 字段按设计口径做精度展示（微信用 / 分单位换算，不用 float64 渲染）。
- 待裁决：admin 各动作的二次确认弹窗口径（对账触发 / 禁用 / 核对）与后端互斥 / 审计要求对齐。

## 5. 共享文件冲突点（集成合并时需协调）

后端：
- `backend/capability/payment/api/{contract.go,deps.go}`、`store/queries.go`、`surface/http/handler.go`、`module.go`、`assembly/slice1.go`、`contracttest.go`：导出轴扩包。
- `backend/capability/billing/api/{contract.go,deps.go}`、`store/{store.go,queries.go}`、`records/records.go`、`order/order.go`、`surface/http/handler.go`、`module.go`、`assembly/slice1.go`：禁用 / 订单读 / 批量核对。
- `backend/capability/affiliate/api/contract.go`、`store/store.go`、facade、`surface/http/handler.go`、`module.go`、装配：概览 / 邀请人 / 本人返佣。
- 迁移：`00063_billing.sql`、`00064_payment.sql`、`00065_affiliate.sql`（号段本 lane 独占；如某能力无 schema 变更，对应文件可不用，不得占用其他 lane 号段）。

前端：
- `web/src/features/admin/model/configs/registry.ts`（动作启用 / intent / 端口名）。
- `web/src/app/routes/route-modules.ts`（admin 装配链、`ReferralPage` 真实适配器注入）。
- `web/src/app/adapters/{admin-capability-ports,payment-admin-ports,billing-admin-ports}.ts`。
- `web/src/features/admin/api/unavailable-ports.ts`（已接项移除）。
- `web/src/capabilities/{payment,billing,affiliate}/{contracts,ports,adapter}.ts` 及对应 `adapter.test.ts`。
- `web/src/features/affiliate/**`、`web/src/features/account/**`（用户侧 wallet / 推广中心接线）。
- i18n：`web/src/i18n/generated/registry.ts`、各 feature `messages/{zh-CN,en-US}.ts`（生成产物随 `i18n:gen` 更新，不手改）。

## 6. 设计裁决对齐说明（write-surface-2026-12-18）

- 裁决 #1（渠道 fail-closed，D-1）：基线 Gateway `Query` 已按此实现；未接渠道 / 传输失败不造假“已付”，订单保持 pending。
- 裁决 #2（审计同事务，D-2）：基线写路径审计随 `AdvanceThen` / `RecordReconciliationThen` / 既有 `ApplyThen` 同事务提交或回滚；无状态变化的动作不写审计行。
- 裁决 #10（商品 / 渠道 / 设置 CSV 不迁入本写面）：本 lane **不**迁移商品、渠道、设置类导出；三条扩展导出仅落在订单 / 对账批次 / 对账明细。
- 二次确认 / 互斥 / 审计：手工对账的二次确认与互斥口径按已裁决实现（会话 actor、day-keyed upsert 幂等）；前端确认弹窗与批量核对互斥待 §4.4 落地时对齐。

## 7. 下一步建议（交接给集成者 / 下一轮）

1. 先落后端 §4.2（billing P1：禁用 + 订单读 + 批量核对），补 SQLite 实库窄测与合同测试，`go build` / `arch` / 三能力 `go test` 全绿。
2. 再落 §4.1 payment 三 CSV 导出与 §4.3 affiliate 读面。
3. 前端按能力包 → admin 装配 → 用户侧顺序接线；每步跑 `typecheck` / 窄测 / `lint` / `i18n:check`（先 gen）/ `build`。
4. PG 实库 DSN 就绪后补 PG 路径验证，并回销 §3.1 登记的未验证债务。
