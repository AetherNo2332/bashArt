# affiliate 线拆出落档（2026-12-18）

分支 `feat/affiliate-extraction` · worktree `F:\Trae projects\bashArt-greenfield-wt-affiliate` · 基线 `ba2a32cd1`
（主工作区 `F:\Trae projects\bashArt-greenfield` 未触碰；未 push、未合 main）

> **合并后状态注记（2026-12-18）**：本文件是 affiliate 分支独立施工时的历史记录。合并后
> `billing.TopupPaidEvent` / `billing.Module.CommissionForOrder` 已随 payment 能力包拆出而移除；
> 返佣触发由 payment 回调成功后的 `CommissionSink` 经 assembly 适配到
> `affiliate.Module.CommissionForOrder`（`CommissionRequest{ReferredUserID,OrderID,BaseMicrocredits}`），
> billing 只保留 `CreditCommission` 入账合同。被删除的 `assembly/billing_backfill_test.go` 中
> billing 自身 3 个 HTTP 测试已抢救到 `assembly/billing_wallet_surface_test.go`；payment 端到端佣金
> 验证以重写后的 `TestAffiliate_PaymentCommissionEndToEnd` 为准（真实 payment + billing + affiliate）。
> 合并后 i18n 生成数为 2203 keys × 2 locales（本文 §4 的 2204 为分支当时记录）。
> 冲突处理、验证与主工作区落位见 `affiliate-payment-integration-2026-12-18.md`。

## 1. 范围与结论

把 refer / 推广 从 `capability/billing`、`features/account`、`app/auth-scene`、`features/admin` 拆成独立能力包与独立前端域：

- 后端新增 `backend/capability/affiliate`（绑定 / 返佣规则 / 自有 store / HTTP surface / 迁移 00047），
  billing 删除 `referral` 子包与引用表、只保留账本与退款/订单，并通过公开合同 `CommissionCreditor` 承接返佣入账；
- identity 增加注册携带推广码的窄端口与 `Profile.IsPromoter`，不 import affiliate；
- assembly 真实接线：policysettings 注册 `affiliate.enabled / affiliate.mode / affiliate.rate_bps`；
  `wireAffiliate` 构建 store / module / HTTP handler 并挂 `/affiliate/`；identity 与 billing 通过 late-binding 窄端口槽位接收 affiliate 实现；
- 前端新增 `web/src/capabilities/affiliate`（wire 合同 / 三轴端口 / HTTP 适配器 / 推广码归一化单一真源）
  与 `web/src/features/affiliate`（ReferralPage、hooks、文案域 `affiliate.referral.*`），`/referral` 路由归 `affiliate` 域；
- auth-scene 注册路径真正调用 `/identity/register` 并携带 `referral_code`；
- admin 推广配置（`/admin/referral`）经 `capabilities/affiliate` 后台佣金读轴接真实端口。

## 2. 后端改动

### 2.1 迁移与所有权

- 新建 `backend/migrations/00047_affiliate.sql`：`affiliate_profiles` / `affiliate_bindings` / `affiliate_commissions`
  三表与索引（索引名 `idx_affiliate_*`）。
- `backend/migrations/00005_billing.sql`：删除原 `referral_*` 三表（保留 billing 账本 / 订单 / redeem 等）。
- `backend/migrations/ownership.txt`：三表 owner 改为 `affiliate`。
- `backend/migrations/migrations_test.go`：建表清单同步为 `affiliate_*`。

### 2.2 新能力包 `backend/capability/affiliate`

| 路径 | 内容 |
| --- | --- |
| `api/contract.go` | 策略键 `affiliate.enabled` / `affiliate.mode`（`all`/`assigned`）/ `affiliate.rate_bps`（上限 5000，默认 1000）；`ReferencePrefix="referral_commission:"`；DTO `Settings/BindRequest/CommissionRequest/CommissionForOrderRequest/CommissionAmount/CreditRequest/CreditResult/CommissionRecord/CommissionQuery/CommissionPage`；合同 `Binder/Commissioner/SettingsReader/CommissionReader` |
| `api/deps.go` | 端口 `Profiles/Commissions/CreditLedger/Policy/Promoters` 与 `Deps{Profiles,Commissions,Ledger,Policy,Promoters,Now,NewID}` |
| `api/errors.go` | `ErrInvalidRequest/ErrNotFound/ErrStoreUnavailable` |
| `binding/` | 绑定不变量：`NormalizeCode = strings.ToLower(strings.TrimSpace(code))`；未知码 `ErrNotFound`、自绑/改绑 `ErrInvalidRequest`、同推广者重复绑定幂等；含 fake 端口单测 |
| `commission/` | 返佣规则：读取 `Policy.AffiliateSettings`；`enabled=false`、未绑定、自绑、`rate<=0` 为 no-op；`assigned` 模式要求 `Promoters.IsPromoter`；金额 `floor(base*bps/10000)`；先落 commission 行再调 `CreditLedger.CreditCommission`（参考键 `referral_commission:<orderID>` 幂等）；含 fake 端口单测 |
| `store/` | 独立 `WrapSQL` 模板（本地 `sqlDB/sqlTx`），仅碰 affiliate 三表；Lookup/Bind/Binding/Record/Page；SQLite 真库迁移测试 |
| `module.go` / `facade.go` | `Module` 实现 `api.Binder/Commissioner/SettingsReader/CommissionReader`；唯一 `New(api.Deps)`；facade 只别名与常量 |
| `surface/http/` | `POST /affiliate/bind`（取 session 调用者为 referred user）、`GET /affiliate/settings`、`GET /affiliate/admin/commissions`（需 AdminActor）；错误分类映射 400/401/403/404/503；含 handler 单测 |

### 2.3 billing 侧清理与公开合同

- `billing/api/contract.go`：`Wallet` 删除 `BindReferral`；新增 `CommissionCreditRequest/CommissionCreditResult/CommissionCreditor` 与 `TopupPaidEvent`；删除 `CommissionRequest`。
- `billing/api/deps.go`：删除 `Profiles` 端口；新增 `TopupPaid` 端口（`TopupPaid(ctx, TopupPaidEvent) error`）。
- `billing/wallet`：新增 `CreditCommission(ctx, api.CommissionCreditRequest)`，走内部 ledger.Apply，entry type `referral_commission`（钱包流水标签留在账本侧），参考键唯一幂等。
- `billing/payment/payment.go`：原 `referrals` 钩子改成 `topupPaid{TopupPaid(...)}`；付款回调/重放每次交付触发该 at-least-once 钩子（消费者按 order id 幂等）。
- `billing/module.go`：删除 referral 依赖与 `BindReferral`；新增 `topupPaidAdapter` 适配 `api.TopupPaid` → `payment.Deps.TopupPaid`；`CreditCommission` 单行转发 wallet。
- `billing/store`：删除 referral SQL 方法/常量与对应旧测；`billing/surface/http` 删除 `/billing/referral/bind`。
- 删除 `backend/capability/billing/referral/`。

### 2.4 identity 侧

- `identity/api/deps.go`：新增可选 `PromoterBinder` 端口与 `Deps.PromoterBinder`。
- `identity/api/contract.go`：`Authenticator` 新增 `RegisterVerifiedWithReferral(..., referralCode string)`；`Profile` 新增 `IsPromoter bool`。
- `identity/module.go`：`RegisterVerified` 委托 `registerVerified(..., "")`；两个创建成功分支（bootstrap 与普通注册）在签发 session 前调用 `bindPromoterBestEffort`（nil / 空码跳过，失败忽略，best-effort）；`project()` 填充 `IsPromoter`。
- `identity/surface/http`：register body 接受 `referral_code` 并调用 `RegisterVerifiedWithReferral`；handler 测试 fake 同步。

### 2.5 assembly 接线（`backend/assembly/affiliate.go` + `slice1.go`）

- `affiliateSettingSpecs()` 注册三键到 policysettings：`bool` default `false`；`json` mode default `"all"` + 校验只允许 `all`/`assigned`；`int` rate default `1000` + 范围 0..5000。
- 适配器：`affiliatePolicy`（读 policysettings 快照，缺失/畸形/越界 fail-closed 为 disabled/all/0）；
  `affiliateLedger`（affiliate `CreditLedger` → billing `CreditCommission`，不重算规则）；
  `affiliatePromoters`（读 identity `Profile.IsPromoter`）；
  `affiliateRegistrationBinder` 与 `affiliateTopupHook` 为 late-binding 窄端口槽位（先建 identity/billing，再建 affiliate，BuildSlice1 返回前绑定，带 RWMutex）；
  `wireAffiliate` 构建 store/module/http，挂 `/affiliate/`。
- 编译期断言：`affiliate.Module` 实现四条合同；`billing.Module` 实现 `billingapi.CommissionCreditor`。
- `Slice1` 增加 `Affiliate *affiliate.Module`；`wirePolicysettings` keys 追加 affiliate 三键；`wireIdentity` 接收 `PromoterBinder`；`wireBilling` 接收 `TopupPaid`。
- `billing/api/contracttest`：Pay 契约由 referral 绑定测试改为 `payment_reports_paid_topup_on_every_delivery`（at-least-once 钩子 + 入账一次），`Wallet` 方法数期望 6→5；`assembly/billing_backfill_test.go` 的 referral 用例改写为 paid top-up 钩子失败重放自愈 / 重放触发用例；`maintenance_jobs_test` / `notify_retry_sqlite_test` 等构造点同步到 `TopupPaid`。

### 2.6 新增 assembly 集成测试（`assembly/affiliate_surface_test.go`）

- `TestAffiliate_HTTPRoutesOverRealGraph`：真实 SQLite + `BuildSlice1` 全图，覆盖 `/affiliate/settings` 默认值、匿名 bind 401、`" PROMO "` 归一绑定与重放、自绑 400、未知码 404、admin 佣金列表 403/200、`/admin/settings/affiliate.enabled`、非法 mode 400 / 合法 `"assigned"` 生效。
- `TestAffiliate_PaymentCommissionEndToEnd`：真实 billing store + affiliate store + 两模块，按 assembly 同形注入（top-up hook + commission ledger 端口）；首次回调注入钩子失败 → 付款人 topup 500 保持、推荐人 0、commission 0、ledger 仅 1；重放回调自愈 → 推荐人 75、commission 1、ledger 2；再次回调与直接重放 `CommissionForOrder` 均不双记；ledger 出现 `referral_commission` 且参考键前缀正确。
- `TestAffiliate_RegistrationWithReferralBindsThroughSlot`：真实组合根上首账号注册携带 `" PROMO "` → `affiliate_bindings` 绑定成功；`users.is_promoter` 置位后 identity `Profile.IsPromoter` 映射为 true。

## 3. 前端改动

### 3.1 `web/src/capabilities/affiliate/`

- `contracts.ts`：wire DTO（`AffiliateBindRequest/AffiliateBindResult/AffiliateSettings/AffiliateCommissionRecord/AffiliateCommissionPage`，json 字段与后端一致）；
  `normalizeReferralCode`（去空白转小写，唯一真源）与 `isReferralCodeValid`（`REFERRAL_CODE_MAX_LENGTH=16`，`[A-Za-z0-9_-]+`）；错误分类类型。
- `ports.ts`：三轴端口 `AffiliateBindPort` / `AffiliateSettingsPort` / `AffiliateAdminPort`。
- `adapter.ts`：`createAffiliateAdapter({baseUrl, fetchImpl})` 调 `/affiliate/bind`、`/affiliate/settings`、`/affiliate/admin/commissions`，`credentials: 'include'`，透传 AbortSignal，按 code/status 分类错误（保留原始 code）。
- `index.ts`：只再导出。

### 3.2 `web/src/features/affiliate/`

- 从 `features/account` 迁出：`ui/referral-page.tsx`、`hooks/use-referral.ts`、`hooks/use-copy-text.ts`（剪贴板经 `useDevice` 端口，复制语义与 2s 复位留在 hook）、`ui/controls/{empty-state,notice}.tsx`、`model/format.ts`、`model/types.ts`、`model/ports.ts`、`api/unavailable.ts`、`index.ts`。
- 文案域名 `affiliate.referral.*`（`messages/zh-CN.ts` / `en-US.ts`，21 键）从 account 迁移并重新生成 i18n registry。
- 概览 / 记录端点后端尚未对齐：端口保持 `getReferralOverview/getReferralRecords`，装配注入 `createUnavailableAffiliatePorts()`，页面对不可用渲染空态，不造假数据。

### 3.3 account / routes / auth / admin

- `features/account`：删除 ReferralPage / use-referral / use-copy-text 与 referral 类型/端口/回退/文案/门面导出；挂载测试只保留 SettingsPage。
- 路由：`FeatureKey` 增 `affiliate`；`/referral → affiliate`；`route-loaders` 加 `affiliate` loader/文案域；`route-prefetch-core` 增 `affiliate`；`route-modules` 的 `ReferralPage` 从 `features/affiliate` 加载并注入回退端口；`app/routes/affiliate-route.tsx` 新建，`account-route.tsx` 仅留 SettingsRoute；`router.tsx` handle.feature 改 `affiliate`。
- auth-scene：`AuthPorts` 新增 `register(RegisterInput)`（`RegisterInput` 含 account/email/password/emailCode/referralCode/agreementAccepted）；`identity-auth-ports` 实现 register 调 `/identity/register`（`display_name=account`、`email_code`、`accepted_terms`、`referral_code=normalizeReferralCode(...)`）；`auth-scene/model/referral.ts` 改为再导出 `@/capabilities/affiliate` 单源（不再大写）；`auth-login-form` 在 register 模式走 `ports.register`，未接入回退返回 unavailable；`identity/contracts.ts` RegisterRequest 增 `referral_code?`。
- admin：`AdminPorts.getReferralOverview` 改为 `listAffiliateCommissions(): Promise<AdminListPage<AdminRow> | null>`，registry 端口指向该轴，`use-admin-data` 去掉旧 record 分支；`app/adapters/admin-capability-ports.ts` 把 `CommissionPage` 映射为 `AdminRow`（user=`referrer → referred`、kind=reference_key、amount、time）；`route-modules` 的 `AdminPage` 注入 `createAdminCapabilityPorts(appAffiliateAdapter, createUnavailableAdminPorts())`。
- 钱包流水 `referral_commission` 标签保留在账本/钱包侧（billing wallet 未改名）。

## 4. 测试与守卫证据（真实结果）

工作目录 `F:\Trae projects\bashArt-greenfield-wt-affiliate`。

| 命令 | 真实结果 |
| --- | --- |
| `backend: go build ./...` | exit 0 |
| `backend: go vet ./...` | exit 0 |
| `backend: go test -count=1 ./capability/affiliate/... ./capability/identity/... ./capability/billing/... ./migrations/...` | 全部 `ok`（billing 含 contracttest/payment/store/wallet/surface；identity ok；migrations ok） |
| `backend: go test -count=1 ./assembly/ -run 'TestAffiliate|TestBilling_(WalletHTTPRoutes|TopupPaid|PerUserLimit)'` | 全部通过（含 3 个新增 affiliate 集成测试） |
| `backend: go test -count=1 ./assembly/` | 2 个失败均为 `billing_refund_restore_test.go` 的既有 restore 用例（`TestRestore_RequiresAdminAndRecomputesWithinChargeLimit`、`TestRestore_ReplayIsIdempotent`，报 `input token usage has no frozen input token price`），涉及文件未在本线改动；其余通过 |
| `backend: go run ./scripts/arch` | affiliate/payment 相关守卫通过（G6 0 findings）；另有 2 条仓库既有基线 FAIL：`agent/surface/http/ops.go:372` `time.After`（G8）、`cmd/export-agent-tool-schema/main.go:16` 引 `agent/route`（G2），两文件未改动 |
| `web: bun run typecheck` | exit 0 |
| `web: bun run i18n:check` | 一致（2204 keys × 2 locales） |
| `web: bun run guard` | 通过（784 文件；仅既有 warning/advisory） |
| `web: bun test --isolate src/app/adapters/adapters.test.ts src/app/auth-scene/model/referral.test.ts src/features/affiliate/ui/referral-page.mount.test.tsx src/features/account/ui/account-page.mount.test.tsx src/app/routes/route-paths.test.ts` | 全部通过（含 register 传 `referral_code: 'promo-1'` 单测） |
| `web: bun run build` + `bun test --isolate scripts/bundle-guard.test.ts` + `bun run size` | 构建成功；bundle guard 6/6 通过；size 守卫 B1/B2/B3 通过（`features/affiliate` 独立 chunk / zh-CN 文案 chunk） |
| `web: bun test --isolate`（全量） | 903 pass，唯一失败为 `bundle-guard.test.ts`「真实产物零违规」（因先跑测试时尚未 build，缺 `dist/.vite/manifest.json`）；执行 `bun run build` 后该文件 6/6 通过 |

## 5. 遗留 / 未验证项（如实）

1. `GET /affiliate/overview`、`GET /affiliate/records` 后端端点未定义，前端推广中心概览/记录消费面仍走 `createUnavailableAffiliatePorts()` 空态；未造假页。
2. 后台"生成推广者 / 设置返佣比例"写接口与 admin 推广设置编辑页未在本次范围（前端 admin referral 当前只读佣金列表；policysettings 三键已可由现有 admin settings 端点读写，集成测试已覆盖）。
3. `capability/affiliate/api/contracttest/` 未新建（后端合同测试目前以模块单测 + assembly 真库集成测试覆盖）。
4. 前端 `bun test --isolate` 全量在未 build 时因 bundle-guard 缺 manifest 失败属工具链前置条件，不影响已 build 后结果。
5. 两处基线既有失败（Go arch G8/G2 与 assembly billing refund restore 两测）未修，不属本线范围。