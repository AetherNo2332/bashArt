# affiliate × payment 合并记录（2026-12-18）

> 本文是 `feat/affiliate-extraction` 与 `feat/payment-extraction` 合入
> `feat/canvas-greenfield-capability-wiring` 的施工记录。仅本地提交，未 push、未合远端 main。
> 合并结果同时保留两条能力包边界：
> `capability/affiliate`（推广绑定/返佣规则/自有三表）与
> `capability/payment`（充值下单/回调收件箱/对账/关单/自有五表）；
> `capability/billing` 只保留账本、usage 订单、定价、退款、redeem、钱包与 `CreditTopup`/`CreditCommission` 入口。

## 1. 提交拓扑

基线：主分支 HEAD `11dd1fb7dcbe006e70cb55b9206ea19735904c35`（`11dd1fb7d`，
其前为 mail `8445ff6c0`、canvas `ba2a32cd1`）。

| 提交 | 类型 | 父提交 | 说明 |
| --- | --- | --- | --- |
| `14f9d460a718a6b741d17e84b80f940063d7587e`（`14f9d460a`） | merge commit | `11dd1fb7d` + `bbfe48c9539f4f636626c085539886e5958c04bf` | 合入 `feat/affiliate-extraction`（`bbfe48c95`），保留其完整提交历史 |
| `50f4384ef727451c409bbdb51dd50036c6e46b33`（`50f4384ef`） | merge commit | `14f9d460a` + `d670fa01ff6f29e6c74c67607cdc4a28600fa8df` | 合入 `feat/payment-extraction`（`d670fa01f`），保留其完整提交历史 |
| 本文档所在提交 | docs commit | `50f4384ef` | 仅落档本合并记录与两份抽取记录的状态注记（单独提交，不混入 merge commit） |

payment 线的历史子线已 cherry-pick 进 `feat/payment-extraction`，原提交分别为：
`feat/payment-tests` @`acc972adc6fb85c7cac8923c32b5eaa9efa78948`（→ `ef4fd635a`）、
`feat/payment-web` @`1d8abcf57da3199c6532e2a64bcebdce549e2b00`（→ `f29c956d4`）、
`feat/payment-wiring` @`3bf1228ac754749b08888ea446e4fc34edf6b918`（→ `15c77af39`）。
`git cherry -v feat/payment-extraction <branch>` 对三条分支均返回 `-`（已被等价合入）。

集成分支与 worktree：`feat/affiliate-payment-integration`，
`F:\Trae projects\bashArt-greenfield-wt-integration`。

## 2. 冲突处理清单

### 2.1 迁移编号、所有权与建表清单

- `backend/migrations/00005_billing.sql`：合并后只保留 billing 自身
  `credit_accounts` / `credit_ledger_entries` / `billing_orders` / `redeem_batches` / `redeem_codes`
  及索引；删除旧 payment 五表/死表与旧 referral 三表（payment 归 `00048_payment.sql`，
  referral 归 `00047_affiliate.sql`）；头注释同步说明迁移去向。
- `backend/migrations/00046_payment.sql` → **`00048_payment.sql`**：主分支已有
  `00046_mail.sql`，affiliate 已占 `00047_affiliate.sql`；重命名并更新文件头说明。
- 删除 `00011_billing.sql`、`00014_billing.sql`（列变更已折叠进 `00048_payment.sql`）。
- `backend/migrations/ownership.txt`：billing 仅 5 表（同上）；新增
  `affiliate_profiles` / `affiliate_bindings` / `affiliate_commissions` → `affiliate`；
  `topup_products` / `payment_orders` / `payment_notifications` /
  `payment_reconciliation_runs` / `payment_reconciliation_items` → `payment`；
  无 `model_pricings` / `payment_provider_configs` / `referral_*`。
- `backend/migrations/migrations_test.go`：建表清单自动合并后核对为上述全部表，`go test ./migrations/...` 通过。

### 2.2 `capability/billing` 与 `capability/payment` 合同/实现

- `billing/api/contract.go`：保留 affiliate 的 `CommissionCreditRequest` /
  `CommissionCreditResult` / `CommissionCreditor` 与 payment 的 `TopupEntry` /
  `TopupResult`、`Thresholds` 及钱包/订单/定价/退款契约；移除旧
  `Pay`/`PaymentOrder`/`Product`/`Notification`/`ReconcileReport`/`TopupPaidEvent`；
  `Wallet` 保持 5 方法（已无 `BindReferral`）。
- `billing/api/deps.go`：`Deps` 收敛为
  `Ledger` / `Orders` / `Patrol` / `Backoff` / `Shop` / `Audit` / `Now` / `NewID` / `Thresholds` / `Facts`；
  移除 payment 相关端口（`Payments`/`Gateway`/`TopupPaid`/`Profiles`/`Provider`）。
- `billing/module.go`：字段收敛为 `pricing` / `wallet` / `orders` / `orderStore` /
  `refunds` / `ledger` / `audit` / `newID`；保留 `CreditTopup`（`m.ledger.Apply`，
  entry_type=`payment_topup`，reference 幂等）与 `CreditCommission`（转发 wallet）；
  移除 `CommissionForOrder`、`topupPaidAdapter` 与旧 payment 字段。
- `billing/store/store.go`：删除遗留 payment 方法/SQL 与 referral 方法/SQL，只留
  billing 账本/订单/巡检/兑换码 SQL。
- `billing/api/contracttest/contracttest.go`：保留 billing 自身 Quoter/OrderManager/
  Wallet/Patrol 契约（19 用例、七类收入过滤含 `payment_topup|referral_commission`），
  `contract_shape_is_stable` 的 Wallet 方法数为 5；移除 payment/referral 引用。
- 删除已完成迁移的旧实现/测试文件（`git rm`）：
  `billing/payment/payment.go`、`billing/payment/payment_test.go`、
  `billing/payment/internal/logic_test.go`、
  `billing/store/billing_backfill_sqlite_test.go`、`billing/store/notify_retry_sqlite_test.go`、
  `billing/notify_retry_test.go`、`billing/referral/internal/logic.go`、
  `billing/referral/referral.go`、`billing/referral/referral_test.go`、`billing/referral/internal/logic_test.go`、
  `assembly/maintenance_notify_test.go`、`assembly/billing_backfill_test.go`。
- `billing/store/store_test.go` / `sqlite_test.go` / `audit_hooks_sqlite_test.go` /
  `surface/http/handler_test.go`：删除旧 payment/referral 专属测试块并同步 deps 构造。
- 从被删除的 `assembly/billing_backfill_test.go` 中抢救 billing 自身 3 个真库真 HTTP 测试到
  新文件 `backend/assembly/billing_wallet_surface_test.go`：
  `TestBilling_OrdersOwnerOrAdmin`、`TestBilling_UsageSettleWireDoesNotZeroTheCharge`、
  `TestBilling_WalletHTTPRoutes`（均通过）。
- payment 侧合同收紧：`payment/api/contract.go` 的 `CommissionRequest` 精简为
  `ReferredUserID` / `OrderID` / `BaseMicrocredits`（去掉旧 `ReferrerUserID`/`ReferenceKey`），
  `checkout/checkout.go` 同步构造；payment 仍不 import billing/affiliate。

### 2.3 `assembly` 装配与测试语义整合

- `assembly/slice1.go`：imports 同时保留 mail 与 payment（另加 `affiliateapi`）；
  `Slice1` 字段 `Audit/Policy/Mail/Assets/Identity/Billing/Affiliate/Payment/Canvas/Routes`；
  `BuildSlice1` 中先建 billing，再 `wireAffiliate(..., billingModule)` 并给 identity 晚绑定
  `binderSlot.set(affiliateModule)`，随后 `wirePayment(..., billingModule, affiliateModule)`；
  `wireBilling` 去掉 `topupPaid` 与旧 payment 字段；`wirePayment` 注入
  `Creditor: billingCreditor{billingModule}` 与 `Commissions: affiliateCommissionSink{affiliateModule}`；
  新增 `affiliateCommissionSink` 调 `affiliate.Module.CommissionForOrder`。
- `assembly/affiliate.go`：删除废弃的 `affiliateTopupHook`（billing 已无 `TopupPaid` 端口）；
  保留 `affiliateRegistrationBinder` 晚绑定槽位、`affiliateLedger`、`affiliatePromoters`、
  `affiliatePolicy`、`wireAffiliate`。
- `assembly/maintenance.go` / `maintenance_jobs_test.go`：任务改指 payment 的
  关过期单 / 对账 / 通知重试；测试构造 billing deps 时删掉 `Payments/Gateway/TopupPaid` 与 `Profiles`。
- `assembly/email_policy_internal_test.go`：`wireIdentity` 参数签名同步（mail + binder slot）。
- 路由保留：payment 挂 `/billing/pay/notify`、`/billing/recon/export`（exact 路由优先于
  billing prefix mux），affiliate 挂 `/affiliate/`，billing 挂 `/billing/`。
- 重写 `assembly/affiliate_surface_test.go` 的 `TestAffiliate_PaymentCommissionEndToEnd`：
  使用真实 `payment.Module` + payment store + billing store/module + affiliate store/module；
  本地适配器 `affiliateCreditorAdapter`（`paymentapi.TopupCredit` → `billingapi.TopupEntry` →
  `billing.CreditTopup`）、`affiliateCommissionAdapter`（`paymentapi.CommissionRequest` →
  `affiliate.CommissionForOrder`，支持失败注入）、`affiliateTestGateway`。验证：首次佣金失败但
  topup 已入账（付款人 500、佣金 0、ledger 1）；回调重放自愈入账一次（推荐人 75bp、佣金 75、
  `affiliate_commissions` 1、ledger 2）；再次重放与直接 `CommissionForOrder` 不双记。

### 2.4 前端 admin / adapters / i18n

- `web/src/features/admin/model/ports.ts`：保留 `listAffiliateCommissions`，新增
  `exportPaymentReconciliationCsv(day, signal?)`，移除旧 `getReferralOverview`（现由
  `features/affiliate` 端口承载）。
- `unavailable-ports.ts`：补 `listAffiliateCommissions: emptyPage` 与
  `exportPaymentReconciliationCsv: nullBlob`；`payment-admin-ports.ts` 仅映射 exportCsv。
- `web/src/app/routes/route-modules.ts`：`AdminPage` 并行加载 policysettings/assets/affiliate/payment
  四个 runtime，注入 `createAdminCapabilityPorts(policySettings.appPolicySettingsAdapter,
  assets.appAssetsAdapter, affiliateRuntime.appAffiliateAdapter,
  createPaymentAdminPorts(paymentRuntime.appPaymentAdapter, module.createUnavailableAdminPorts()))`。
- `web/src/app/adapters/admin-capability-ports.ts`：保持合并后的 4 参签名；`adapters.test.ts`
  合并 policysettings/assets 与 payment 两段用例，为 4 参调用补 affiliate 假对象，payment 断言保留
  exportCsv 且以 `listAffiliateCommissions` fallback 替换旧 `getReferralOverview`。
- `web/src/i18n/generated/registry.ts`：`bun run i18n:gen` 重生成后
  `bun run i18n:check` 一致（**2203 keys × 2 locales**）；两份抽取记录里旧的 2204 为分支当时记录，
  以合并后生成数为准。

## 3. 合并后验证证据（真实执行）

执行目录：`F:\Trae projects\bashArt-greenfield-wt-integration`（合并提交 `50f4384ef` 内容；
`go` 在 `backend/`，`bun` 在 `web/`）。

| 命令 | 真实结果 |
| --- | --- |
| `go build ./...` | exit 0 |
| `go vet ./...` | exit 0 |
| `go test -count=1 ./capability/billing/... ./capability/payment/... ./capability/affiliate/... ./capability/identity/... ./migrations/...` | 全部 `ok`（billing/payment/affiliate/identity 各包与 migrations 均通过） |
| `go test -count=1 ./assembly/...` | `ok bashart/backend/assembly 59.019s`、`ok bashart/backend/assembly/contracttest 0.112s` |
| `go test -count=1 ./scripts/arch/...` | `ok`（1.121s） |
| `go test -race -count=1 ./capability/payment/... ./capability/affiliate/...` | 全部 `ok`，无 DATA RACE |
| `go test -tags pg_live -run '^$' ./assembly/...` | 编译通过（`no tests to run`）；**无 `BASHART_TEST_PG_DSN`，未执行真实 PostgreSQL 用例** |
| `go run ./scripts/arch` | exit 1，仅 2 条既有仓库基线（非本合并引入）：G2 `cmd/export-agent-tool-schema/main.go:16` 引 `agent/route`；G8 `capability/agent/surface/http/ops.go:372` 使用 `time.After`。G1/G3/G4/G5/G6/G7 均 0；advisory 仅观测项（如 `capability/payment/checkout` 导出 6 方法） |
| `bun run typecheck`（`web/`，先 `bun install --frozen-lockfile`） | exit 0 |
| `bun run guard` | 通过（797 文件），仅既有 warning/advisory |
| `bun test --isolate src/app/adapters/adapters.test.ts src/capabilities/payment src/capabilities/affiliate src/features/admin src/features/affiliate src/app/routes` | 65 pass / 0 fail / 599 expect / 12 files |
| `bun run i18n:gen` → `bun run i18n:check` | 生成一致（2203 keys × 2 locales） |
| `bun run build` | 成功（`✓ built in 1.91s`）；`web/dist/` 已删除且未入库，`node_modules` 未入库 |

未执行项（不写通过）：Web 全量 `bun test --isolate`、`bun run size`、`bun run verify`、真实 PG live 用例。
`web/dist` 在合并 worktree 清理，避免产物入库。

## 4. 主工作区落位与 WIP 状态

主工作区：`F:\Trae projects\bashArt-greenfield`，分支
`feat/canvas-greenfield-capability-wiring`（原 HEAD `11dd1fb7d`，含 38 个真实 WIP 文件修改与 5 个
untracked 路径）。

1. **备份（未提交、未丢弃）**：
   - 备份目录：`C:\Users\YF\AppData\Local\Doubao\User Data\Default\.doubao\agent_mode\workspace\bashart-main-wip-backup-20261218`
   - `tracked-wip.patch`（`git diff --binary` 全量补丁）、`tracked-files.txt`（39 个含行尾噪声的文件路径）、
     `tracked/`（39 个文件完整副本）、`untracked/`（`.codegraph/`、`web/dist/` 与 3 个源/测试文件副本）、
     `stash-oid.txt`。
   - 暂存用 stash：`4c75c444a5a329be824f06b980f4a203feb11ce5`（已 `stash pop` 恢复；备份目录仍可兜底）。
2. **对齐**：主工作区 `git merge --ff-only feat/affiliate-payment-integration`（`11dd1fb7d..50f4384ef`），
   未使用 reset；原 tracked WIP 先 stash，随后 `git stash pop` 恢复。
3. **WIP 冲突/恢复结果**：
   - 原 39 个 tracked diff 中 1 个（`backend/assembly/task_workbench_contract_test.go`）仅为 CRLF 行尾差异、
     内容逐行相等，不构成语义 WIP；恢复后 `git diff --name-only` 为 38 个文件，与真实 WIP 数量一致。
   - 唯一有语义交集的 `web/src/i18n/generated/registry.ts`：`stash pop` 自动合并后运行
     `bun run i18n:gen` 重生成，新分支 2203 键 + WIP 24 键 = **2227 keys × 2 locales**；
     `bun run i18n:check` 通过；对合并后 HEAD 的 diff 为 24 insertions / 0 deletions，
     原 WIP 新增键（如 `agent.composer.add`、`canvas.nodePanel.text.*`）全部保留。
   - 5 个 untracked 路径（`.codegraph/`、`web/dist/`、
     `web/src/app/providers/canvas-session.loading.test.ts`、
     `web/src/features/canvas/ui/text-node-editor-modal.mount.test.tsx`、
     `web/src/features/canvas/ui/text-node-editor-modal.tsx`）始终留在原地并已备份，未丢失。
4. **未提交 WIP**：主工作区保持 38 个 tracked 修改 + 5 个 untracked，全部未 stage、未提交、未丢弃；
   本文档以独立 docs commit 落在集成分支后，主工作区再以 `--ff-only` 纳入该 docs commit（不改 WIP）。
   `git status --short` 无 staged 项、无 modify/delete 丢失。

## 5. Worktree 清理

- 已移除（三条历史 payment worktree，移除前 `git status --short` 均为空且 `git cherry -v` 均为 `-`）：
  - `F:\Trae projects\bashArt-greenfield-wt-payment-tests`（分支 `feat/payment-tests` @`acc972adc`）
  - `F:\Trae projects\bashArt-greenfield-wt-payment-web`（分支 `feat/payment-web` @`1d8abcf57`）
  - `F:\Trae projects\bashArt-greenfield-wt-payment-wiring`（分支 `feat/payment-wiring` @`3bf1228ac`）
- 保留：
  - `F:\Trae projects\bashArt-greenfield-wt-affiliate`（源分支 `feat/affiliate-extraction` @`bbfe48c95`）
  - `F:\Trae projects\bashArt-greenfield-wt-payment`（源分支 `feat/payment-extraction` @`d670fa01f`）
  - `F:\Trae projects\bashArt-greenfield-wt-integration`（集成分支 `feat/affiliate-payment-integration`）
  - 三条历史分支 ref 保留作为审计指针（worktree 已删；如后续确认不再需要可单独删除本地分支）。

## 6. 遗留 / 未验证

1. 未 push、未合远端 main（按用户要求仅本地提交）；主当前分支最终 HEAD 为
   `feat/affiliate-payment-integration` 的 docs commit（见最终汇报）。
2. 真实 PostgreSQL `pg_live` 用例未执行（仅 `-tags pg_live` 编译通过，缺 `BASHART_TEST_PG_DSN`）。
3. 未跑 Web 全量单测、`bun run size`、`bun run verify`；已跑列出的窄测/守卫/构建。
4. `go run ./scripts/arch` 仍有 2 条仓库既有基线失败（G2 `cmd/export-agent-tool-schema/main.go:16`、
   G8 `capability/agent/surface/http/ops.go:372`），非本次合并引入；本次未修改守卫白名单或放行。
5. payment 的 admin 导出端口已接通但暂无 UI 触发点；`listPayments` 等仍为 fallback 空态；
   affiliate 概览/记录后端端点仍未定义，前端保持 unavailable 空态。
6. 主工作区 WIP（canvas/agent/visibility-guard 等 38 文件）仍待其 owner 自行提交，本任务未提交、
   未改写其语义（仅 `registry.ts` 按合并后源文案重新生成以保持 WIP 键 + 合并新增键）。
7. `web/src/i18n/generated/registry.ts` 在 Windows 下的 CRLF/LF 逐字节生成器基线问题仍存在；
   本合并以 `i18n:gen` 后 `i18n:check` 一致为准。