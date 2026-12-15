# Slice 1 绿地业务逻辑回补 Implementation Plan（总图）

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.
>
> 本文件是**总图 + 可立即开工的 W0 施工单**。W1–W5 给出文件、接口、行为验收点；每个 wave 开工前，由执行人按 `writing-plans` 的同一格式把该 wave 展开成带 checkbox 的独立计划（`docs/superpowers/plans/2026-12-15-slice1-w<N>-*.md`），再动代码。

**Goal:** 把 `F:\bashart\backend` 的 Slice 1 从"纯函数/契约测试通过、生产装不起来"推进到：能启动、管理面有鉴权、按实际用量结算且账实一致、identity 主链闭环、assets 配额账闭环、审计/策略可治理，并给 Slice 2 提供能承载它的契约。

**Architecture:** 五个 capability 的所有权边界不动：跨域只走 `api/`，所有 IO 经 `api.Deps` 注入，`assembly/` 是唯一组合根，不建 `Host`。纯规则放 `<sub>/internal`；store 是唯一可以开事务的地方。所有修复必须同时过 G1–G7（零 baseline、零豁免）。

**Tech Stack:** Go（`backend/go.mod` go 1.26；本机 go1.27.1）、`database/sql` + `modernc.org/sqlite` / `pgx/v5`、Redis RESP 客户端、`math/big`、`httptest`。

**Spec:**
- `docs/greenfield/01-slice-day0-and-w1a-spec.md`（§4.1–4.5、§6，**S1 唯一功能规格**）
- `docs/greenfield/00-overall-construction-map.md`（Day0、多实例、计费口径）
- `docs/legacy-s1-2/README.md`、`04-executive-summary.md`、`03-landing-playbook.md`（S2 消费面）
- 缺口底账：`s1-greenfield-business-logic-gap-2026-12-15.md` + `.s1-gap/{billing,identity,assets,governance,s2-contracts}.md`
- 旧行为：`.ref-snapshot/pr10-1b8377ae5/backend/internal/…`

## Global Constraints

- **零豁免**：`cd F:\bashart\backend; go run ./scripts/arch` → `arch: OK (0 findings, no baseline, no exemptions)`；`go test -race -count=1 ./...` 全 PASS。任何 `t.Skip` / baseline / 白名单都不行（G5 会拦）。
- **跨域只能 import `…/api`**；`api/deps.go` 只允许 assembly / 同包 module / 同包 api 引用（G3）。新增端口放子包自己的窄接口，不能从别域拿实现。
- **`New(Deps) (T,error)` 是唯一构造器**；无 `init`、无可变包级 var、无 `Option`/`SetXxx` 后置注入；Deps 里函数字段 ≤4（G4）。
- **迁移**：`backend/migrations/NNNNN_<capability>.sql`，在 `migrations/ownership.txt` 登记，表不得跨域 `REFERENCES`/`FOREIGN KEY`（G6）。已有 00001–00005，**新列用新编号文件，不改已提交的 00001–00005**。
- **金额**：全 `math/big.Int` 微积分，`CreditScale=1_000_000`；`cumulative refund <= Reserved-Actual`；`ChargeLimit` 生效时受上限约束；不得引入 float。**按 D2 已确认的旧仓口径**：token 结算 `actual > reserved` 的 `supplement` 从 available 补扣（available 不足→失败/uncertain），per_second 超 ChargeLimit→报错；`Actual<=Reserved` 的原 §4.5 字面不变量按此拍板修订。
- **规格数值**：72B UTF-8 密码；`"income"` 7 类；15m 巡检 / 40m 自动退款默认值；`MaxActiveOrdersPerUser=5`；`TextTokens=(runes+3)/4`（ceil）；Seedance `ceil(millis*pixels*24/1_024_000)` 再 +10%；`MaxOutputTokens` 默认 4096 / 上限 131072；`MaxPageLimit=100`；7 天超容宽限；分片 TTL 90m、8MB±64KB、32 活跃会话。
- **不改范围**：不要写 Slice 2 的 task/generation/logicalmodel/channeladmin/provider/workbench 代码；不复活 `creationplatform` / `ecommerce` / `shortplay` / `/api/creation-runs` / `/platform/v1`；`yingce.payment/v1` 进程插件、`/api/ai/custom`、`ModelProbe` 仍延后（有真实 Gateway 前用注入 fake 做测试，不造支付渠道）。
- **当前目录不是 git checkout**：开工前先保留 `F:\bashart\backend` 的基线副本/哈希清单；每个 Task 一个 diff。计划里的 commit 步骤在仓库有 git 后用。

## G1/G4 预算（写 API 前先读，fresh-context 评审已核）

| 位置 | 当前占用 | 结论 |
|---|---:|---|
| `capability/billing/api` | 39/40 导出符号，12/12 interface | 最多再加 1 个非 interface 顶层符号；**不能再加 interface** |
| `capability/identity/api` | 40/40，12/12 | 已满；**不得**新增顶层符号/interface，只能改已有 interface 或 DTO 字段 |
| `capability/assets/api` | 37/40，12/12 | interface 已满，最多 3 个普通符号 |
| `billing/api.Deps` | 4/4 函数字段（Now/NewID/Thresholds/Facts） | **不能再加第 5 个 func 字段**（G4） |
| `billing/pricing` facade | 9/10 符号、3/3 导出方法 | 不能再加导出方法；分档价走已有 `QuoteRequest`/`Quote` 字段与内部函数 |
| `assets/catalog` facade | 3/3 导出方法 | 不能直接加方法；新能力必须换形（合并/拆新子包并同步删旧导出） |

**硬规则（每个 API 修改任务都要跑一遍 `go run ./scripts/arch` 证明 0 findings）：**

- 优先给**已有 interface** 加方法、给**已有 DTO** 加字段（不增加顶层导出符号）。例如：订单读模型加到 `OrderManager`；`Usage` 字段加到 `Order`/`QuoteRequest`/`Quote`；不要再造 `OrderReader`、`ResourceReader` 这种第 13 个 interface。
- 若必须新增顶层类型（`Usage` / `SettleRequest` / `ControlGrant`）：同一提交里必须从该 `api` 删掉/合并等量已有导出，并在任务里写明改前→改后计数。**不许**改 guard 或加 baseline。
- `auto_refund_enabled` 的注入不能新增函数字段：经已有的 `Thresholds` resolver（assembly 读 policysettings 填值）或已有 port 传；否则改 Thresholds 结构 / 调整函数字段的分配，但总量 ≤4。
- `policysettings` 的 key 目录不能是运行时全局 registry（G4 无全局状态/后置注入）：应是**构造期不可变输入**（assembly 构造时把 key 定义+validator+默认值传进 `New`），不能 `RegisterKey`。
- **迁移 runner 本身不是 guard 豁免对象**：当前 `migrations.Apply` 的 `schema_migrations` INSERT 用 `?`，默认 pgx 的 `$n` 会失败；且没有多实例争用保护（两个实例同时启动会撞 `schema_migrations` 主键）。0.2 先修它（见下）。

## Review Focus（这几个输入先给它们写"必须失败"的测试）

1. **order insert 成功、ledger apply 失败**（或反序）→ 必须整笔回滚：`TestReserve_RollbackLeavesNoOrderAndNoHold`（真实 SQLite，不是 fake）。
2. **同一 `reference_key` / 同一 callback 并发重放** → 只入账一次，同值 settle 幂等、不同值报错：`TestSettle_ReplaySameActualIsIdempotent`、`TestHandleNotify_TradeNoReplayCreditsOnce`。
3. **`actual < reserved` / `actual > ChargeLimit` / per_second 超限 / `settled→refunded`** → token 低于预留：差额自动退且状态仍是 `settled`；token 超 ChargeLimit：截到上限；per_second 超限：报错→uncertain；settled 不再变 refunded。对应 W1：`TestSettle_ActualBelowHoldReleasesDifference`、`TestSettle_CapsAtChargeLimitAndRefundsDifference`、`TestSettle_AudioOverLimitRequiresReview`、`TestCanTransition_SettledToRefundedIsRefused`。
4. **匿名 / 普通用户 / 伪造 `X-Actor-Id` / body `actor_user_id`** → admin 面 403；ledger 只能读自己；refund/export 只能管理员；服务端 actor 必须覆盖请求体：W0 `TestSlice1_AdminSurfacesRequireAdminSessionAndUseSessionActor`、W0 `TestBillingSurface_*Forbidden`。
5. **并发写会话/密码** → 并发登录不得把刚改的 `password_hash` 写回旧值（快照 CAS）：W2 `TestChangePassword_ConcurrentLoginCannotRestoreOldHash`。
6. **legacy DB 上跑新迁移** → 旧行 usage 列 NULL（**不是回填 0**）+ `usage_available=false`；`Settle` 必须 fail-closed，不能把未知 usage 当 0 算出免费成功：W1 `TestSettle_LegacyUsageMissingFailsClosed`（真实 SQLite + 手写旧行）。
7. **granted=0 的真实用户**（不是 fake `1<<40`）→ 不能把 0 当无限制；拒绝后不得新增 resource/移动字节/增 used：W3 `TestIngest_RefusesOverQuota`、`TestGrantedZero_DoesNotAllowAll`。
8. **真实 store 行而不是 fake** → W1/W3 至少各一个真实 SQLite 文件级测试，断言 DB 行数/余额/额度列，不能只用 `zeroDB` / `memKV` / fake quota 过。

## 先拍板（❓ → 建议默认；未答复按默认走，但落码前写进计划）

> **主控确认（2026-12-15）**：**D2 按旧仓分模式**（token 截断+差额/补扣，per_second 超限报错）；**D3 按旧仓候选条件**；**D5 支付运行面归 S1**；**D6 方案 A 整笔退 + caller 幂等键 + Restore admin-only**（细则另见 `2026-12-15-slice1-d6-refund-restore.md`）。其余 D1/D4/D7–D12 未单独回复，按默认。

| # | 决定 | 建议默认 | 阻塞 |
|---|---|---|---|
| D1 | 是否允许 S1.1 对 S1 的 api/表做加法式修改（给 S2 补契约） | **允许**：只做加法、向后兼容；否则 S2 只能自算价/读别域表，违反 ownership | W1/W5 |
| D2 | ChargeLimit 口径（§4.5 "截断" vs §6 "超扣报错"） | **已确认：按旧仓分模式**（`repository/finance_billing.go:156-328`）：`token` 路径 `actual=min(usage算出的钱, ChargeLimit)` 截断，差额 `max(reserved-actual,0)` 退、`supplement=max(actual-reserved,0)` 从 available 补扣（available 不足→失败/uncertain）；`per_second` 超限直接报错（uncertain/人工）；`fixed` 按订单金额。**不要统一截断**。这是对 §4.5 字面 `Actual<=Reserved` 的拍板修订，W1 文档记录 | W1 |
| D3 | 40m 门槛范围 | 旧查询条件是 `(status=reserved OR uncertain OR (status=running AND updated_at<now-40m))` **且** task failed/cancelled **且** 无 media_recovery **且** 无 `result_persistence_failed`。结论：reserved/uncertain 不设 40m（但要有失败/取消证据），running 满 40m 才可；`Incident` 必须扩字段 `ResultPersistenceFailed` / `ProviderSucceeded`（或等价） | W1 |
| D4 | Seedance 未知时长/分辨率 | 时长 15000ms 来自 `01:158`（原文只说"未知参考时长"）；分辨率 1024×1024 来自现行 `QuoteRequest` 注释与 `pricing/internal/logic.go:22-24,59`，非 §4.5 明文；旧参考视频在 `internal/billing/video/reference.go`。可保留现行口径，但要写进规格并补参考视频计费 | W1 |
| D5 | 支付运行面 S1 范围：真实 `yingce.payment/v1` 插件延后，其余通知重试`15s×20` / 过期关单 / T+1 对账 / 双向对账是否 S1 做 | **只延后真实插件 ABI**。其余 S1 做并落测试：通知重试、过期关单、同日多次 Reconcile/Export 幂等（现 `payment_reconciliation_runs(day)` 唯一索引会失败）、>10000 拒绝（不得静默截断）、CSV 注入（去空白/BOM 后再判）、金额/币种/tradeNo 对账、补发。若主控要整个支付运行面延后，就明确写"S2 依赖"并从 Tasks 移除 | W1 |
| D6 | 部分退款 / Restore 语义（**已确认：方案 A；细则见 `2026-12-15-slice1-d6-refund-restore.md`**） | **只做整笔退**（`Refund` 退完 `R-A-F`，`refunded`=全额退完；`settled→refunded` 删除；差额退计入 Refunded + 流水）；`Refund` 带 **caller 幂等键**（`order:<id>:refund:<key>`）；`Restore` **仅 admin** charge、按 usage 重算、从 available 扣并须足额；不做部分退款（方案 B 不做） | W1 |
| D7 | 审计原子性 | **同事务优先，但先定义 neutral tx/Writer**（不能把 `*sql.Tx` 裸露进 api；W4 计划先定 tx 形状）。做不到时用"追加后置+可补偿"，不得静默丢审计 | W4 |
| D8 | 动态开关 key 所有权 | **构造期不可变 key 目录**（不是运行时 registry）：`policysettings.New` 接受 key 定义（validator/default），domain 在 assembly 构造期传入；`billing/api.Deps` 已 4/4 函数字段，开关经 `Thresholds` resolver / 已有 port 走 | W4 |
| D9 | 控制 Grant 归属与 TTL | 旧 TTL 24h 有据（`taskadapters/canvas/authorizer.go:61`、`drama/authorizer.go:63`）；但 `identity/api` 已 40/40，**不能新增导出类型**，控制 Grant 必须复用现有 `Grant`/`Claims`（扩字段）或合并等量符号；worker claim 仍 5–10m | W5 |
| D10 | 商品权益是否保留 storage/限购 | **保留**（旧仓有），无产品裁定前不要把商品模型缩成仅积分 | W1 |
| D11 | 资产结果登记归属 | `capability/assets` 提供 `PutBytes` / `RegisterFromURL` / 暂存；`assembly` 不允许绕过 assets 直接 `objects.Put`。接口受 G1 约束：加在已有 interface 上或先腾符号预算 | W3/W5 |
| D12 | 用户存储 history（三级回退的第 2 级） | schema 没有 user storage setting id/history 的数据源（`00004_assets.sql:89-101`）：要么 W3 前补表/字段并指定 owner，要么明确删掉第 2 级、S1 只走 System，不能留"真查询"空话 | W3 |

---

## 施工波次（依赖、写域、退出条件）

| Wave | 目标 | 写域（可并行的写集） | 退出条件 |
|---|---|---|---|
| **W0** | 进程能启动；管理面/计费面有鉴权；迁移自动执行 | `cmd/server/**`, `assembly/**`, `capability/{audit,policysettings,billing}/surface/http/**` | `BuildSlice1` 以生产默认配置成功；新库自动建表；匿名 admin 403；全量 race PASS |
| **W1** | billing 账实一致（usage、ChargeLimit、差额、原子性、回调、退款、auto-refund） | `capability/billing/**`, `migrations/0000x_billing*.sql`, **assembly integration task**（switch/Thresholds/路由） | 下列 W1 验收 + 展开后的全量 `go test -race -count=1 ./...` 全绿 |
| **W2** | identity 主链闭环（注册验证、邮件、OAuth、reauth、CAS） | `capability/identity/**`, `migrations/*identity*`, `cmd/server/infra`(mail), **assembly integration** + `cmd/server/main.go` | W2 验收 + 全量 race 全绿 |
| **W3** | assets 配额账、目录、chunk、probe/transcode、HTTP 入口 | `capability/assets/**`, `migrations/*assets*`, **assembly integration**（`userStorageLookup`/路由）+ `cmd/server/main.go` | W3 验收 + 全量 race 全绿 |
| **W4** | 治理：审计业务接入/同事务、policysettings 校验/CAS/key 目录、配置生效、后台循环 | `capability/audit/**`, `capability/policysettings/**`, `migrations/**`（若加列）, `assembly/maintenance.go`, `cmd/server/**` | 治理验收测试全绿；进程每次启动跑 maintenance |
| **W5** | S1→S2 契约包（Order 读模型、控制 Grant、事务 seam、assets 读模型/字节入库、设置目录） | 对应 capability 的 `api/**` + store + assembly 注入 | `docs/legacy-s1-2` 消费点无 blocker；S2 可按 api 实现 |

**并行纪律（按 fresh-context 评审修订）**：

- W0 必须先做完。之后 W1/W2/W3 的**能力包内部**代码可以并行（写域分别为 `capability/billing/**`、`identity/**`、`assets/**`）；但**每个 wave 都有一个显式 `assembly integration` task**（W1: switch/Thresholds；W2: MailSender/OIDC config；W3: assets 路由/userStorageLookup）和 `cmd/server` 改动，这些共享文件由同一个写者按 wave 串行收口，**不能**假定"assembly 只在 W0/W4 改"。
- 每个 wave 都要写 `migrations`（W1/W2/W3/W4 的写域已加入）并登记 `ownership.txt`；`migrations/**` 也只有一个写者串行。
- **W1–W5 只是 roadmap，不是可直接施工的 detailed plan**：每波开工前，执行人必须按 `writing-plans` 把该波拆成 task 级独立计划（Files / Interfaces / 失败测试 / 命令 / 期望 / 旧测试同步改动），否则不准写码。W0 是唯一已经展开到 task 级的。
- W5 的 api 改动要等对应域的 W1/W2/W3 store 改动稳定后再起。每个 wave 收尾都跑同一组总门禁：`go test -race -count=1 ./...` 与 `go run ./scripts/arch`。

**参考实现（只抄思路，不整体 cherry-pick）**：`D:\DevProjects\bashArt-greenfield` 的 `0742b4e`（admin/billing 鉴权 + Provider 注入）、`b9fce08`（`assembly/maintenance.go` 的 maintenance runtime）已把其中部分修法做过一遍；它携带 Slice 2 目录，**不能**整 commit 复制。复制到本快照后必须重核行号并重跑本快照的守卫。

---

## W0 — 可启动 + 可鉴权（现在就能开工）

> 预计 1 个工作日；写域只在 `cmd/server` / `assembly` / 三个 `surface/http`。做完这一波，下面的 W1–W3 才谈得上验收。

### Task 0.1 `Billing.Provider` 注入，`BuildSlice1` 在生产默认配置下成功

**Files:**
- Modify `backend/cmd/server/infra/config.go`（`Config` 加 `BillingProvider string`）
- Modify `backend/cmd/server/main.go`（`Slice1Deps` 加 `Billing: assembly.BillingDeps{Provider: cfg.BillingProvider}`）
- Test: `backend/cmd/server/infra/config_test.go`（新） / `backend/assembly/slice1_wiring_test.go`

**Interfaces:**
- Produces: env `BASHART_BILLING_PROVIDER`（缺省 `"disabled"`；非空）→ `Config.BillingProvider` → `Slice1Deps.Billing.Provider` → `billing.New` → `payment.New`。
- 不允许把 provider 默认值写进 capability；`noGateway{}` 仍让真实支付调用 fail-closed。
- `LoadConfig` 的签名保持 `func LoadConfig(lookup func(string) string) (Config, error)`；测试用闭包 `func(k string) string {…}`，不是 `mapLookup` 类型。

Steps:
- [ ] 写失败测试 `TestLoadConfig_BillingProviderDefaultsToDisabled`：`LoadConfig(func(string) string { return "" })` → `cfg.BillingProvider=="disabled"`；`TestLoadConfig_BillingProviderFromEnv`：lookup 返回 `"test-provider"` 时同值。Run：`go test ./cmd/server/infra -run BillingProvider` → FAIL（field 不存在）。
- [ ] 给 `Config` 加字段、`LoadConfig` 读取、`Validate` 要求非空；测试 PASS。
- [ ] `main.go` 在 `BuildSlice1` 的 `Slice1Deps` 把 `Billing` 填上；往 `assembly/slice1_wiring_test.go:236-255` 的 `TestSlice1_WiringFailsClosedOnMissingPorts` 负例表加 `{"no billing provider", func(d *assembly.Slice1Deps) { d.Billing.Provider = "" }}`，断言 `BuildSlice1` 返回的 error 含 `Deps.Provider is required`。**原负例表没有 no-provider 用例**，不能假设已被覆盖。正例里 `Provider:"test-provider"` 保留。
- [ ] 写 `assembly` 的"生产形状能构造"正例时**不能用 `testDeps` 的 `zeroDB`/`memKV` 当可启动证据**：用真实 SQLite（临时文件 + `migrations.ApplyDialect`）或放到 0.2 的 `cmd/server/main_test.go` 里建图；把"默认配置"的定义写清：DB/Redis 连接参数要显式给 env（`BASHART_DB_DRIVER=sqlite`、`BASHART_DB_DSN=<file>`、`BASHART_REDIS_ADDR`），其余用 LoadConfig 默认值。
- [ ] `go test ./cmd/server/infra ./assembly -run 'BillingProvider|WiringFailsClosed'` PASS。
- [ ] Commit: `fix(slice1): inject billing provider from server config`

### Task 0.2 migration runner：方言 + 并发 + 启动调用（新库自动建表、可重入）

**Files:**
- Modify `backend/migrations/migrations.go` + `migrations_test.go`（新增 `ApplyDialect`、方言 rebind、并发幂等）
- Modify `backend/cmd/server/main.go`（`OpenDatabase` 成功后、`BuildSlice1` 前调 `migrations.ApplyDialect(ctx, db, cfg.Database.Driver)`）
- Test: `backend/cmd/server/main_test.go`（新，真实 SQLite 临时文件，`modernc.org/sqlite`）

**Interfaces:**
- `migrations.Apply(ctx, db)` 保留为 SQLite 测试便捷入口；新增 `ApplyDialect(ctx context.Context, db *sql.DB, dialect string) error`，main 走后者（`cfg.Database.Driver` 是 `"postgres"`/`"sqlite"` 的 config 词表）。当前 `migrations.go:145-148` 的 `INSERT ... VALUES (?, ?, ?)` 在 pgx 的 `$n` 下必失败——**先修这一条，再谈启动**。
- 多实例：Postgres 用事务级 advisory lock（`SELECT pg_advisory_xact_lock(hashtext('bashart:schema_migrations'))`）后重读 ledger；SQLite 捕获 `schema_migrations` 唯一键冲突后重读并视为已应用。把所选序列化和重试写进注释 + 测试。
- `migrations_test.go` 不得再硬编码 `len(all)==5` / 末版本 `00005` / `COUNT(*)==5`：全部改为从 `migrations.All()` 推导（W1 之后会加 00006+）。

Steps:
- [ ] 写失败测试：对 postgres 方言的 ledger insert 断言绑定是 `$1,$2,$3`（不出现 `?`；pgx 真库由 CI/本地 PG 再核一次）；保留现有 SQLite Apply 回归。Run：`go test ./migrations` → FAIL。
- [ ] 实现 `ApplyDialect` + 方言 rebind；把 `migrations_test.go` 的硬编码改成 `All()` 推导；`go test ./migrations` PASS。
- [ ] 加 `TestApply_ConcurrentStartsIdempotent`：同一 SQLite 文件两个独立连接并发 `ApplyDialect` → 都无错、每个 version 恰好 1 行；PG advisory lock 路径至少 SQL/选择分支单测。
- [ ] `main.go` 调用 `ApplyDialect(ctx, db, cfg.Database.Driver)`；加 `applyMigrations` 供 `cmd/server/main_test.go` 用真实临时 SQLite 验证：`schema_migrations` 含 `migrations.All()` 的全部 version、五张表存在、第二次调用不报错。
- [ ] `go test ./cmd/server/... ./migrations` PASS。
- [ ] Commit: `fix(slice1): apply migrations during server startup`

### Task 0.3 `/admin/audit` 与 `/admin/settings` 必须有管理员会话

**Files:**
- Modify `backend/capability/audit/surface/http/handler.go` / `handler_test.go`
- Modify `backend/capability/policysettings/surface/http/handler.go` / `handler_test.go`
- Modify `backend/assembly/slice1.go` / `slice1_wiring_test.go`（或新 `assembly/admin_auth.go`）
- Test: 新 `assembly/admin_surface_test.go`（真实 SQLite：先 `Register` 首个管理员拿 session cookie，再打 `/admin/settings` / `/admin/audit`）

**Interfaces:**
- `audit/surface/http.Deps` 新增 `Authorize func(context.Context, *http.Request) (string, error)`；`New` 对 nil 返回 error；`ServeHTTP` 先调用，失败/空 actor → `403 {"code":"audit.forbidden"}`；
- `policysettings/surface/http.Deps` 同样新增 `Authorize func(context.Context, *http.Request) (string, error)`；删除 `X-Actor-Id` 的读取；GET 也要过鉴权（当前是匿名可读）；
- `assembly` 的 `adminActor(identityModule)`：从 `Authorization: Bearer` 或 `session.CookieName` Cookie 拿 token → `identity.ResolveSession` → 只放 `Role=="admin"`（或 `Capabilities` 含 admin）→ 返回 UserID；
- audit POST：`entry.ActorUserID = actor`（覆盖 body），`entry.CreatedAt = time.Time{}`（让 journal 用服务端 now），不得让 body 的 actor/时间生效。

Steps:
- [ ] 在 `capability/audit/surface/http/handler_test.go` 的 `newHandler`（:37-43 附近）注入 `Authorize`；原有 `TestServeHTTP_*` 的匿名请求改成"带 authorize 的 admin 请求"，并新增：`Authorize==nil` → `New` 报错；无 auth → 403；非 admin → 403；admin → 200/201；body 带 `actor_user_id:"evil"` 时入库 actor 是 session user；body 带 `created_at` 被忽略。
- [ ] 在 `capability/policysettings/surface/http/handler_test.go` 的 `newHandler`（:51-57）同样注入 `Authorize`；改 `TestServeHTTP_WritesOneSetting`（:128-129）不再用 `X-Actor-Id`，并加"伪造 `X-Actor-Id: admin` 不覆盖 session actor"的负例；GET 现在也要 admin，旧匿名 GET 用例改 403。
- [ ] 实现两处 Deps/校验，修改 assembly 构造顺序（先 `var identityModule *identity.Module`，闭包引用它；identity 构造后赋值）。`New` 对 nil `Authorize` 返回 error。
- [ ] 把 `assembly/slice1_wiring_test.go:271-273` 里 **两条** 旧断言（匿名 `POST /admin/audit` → 503 **和** 匿名 `GET /admin/settings` → 503）都改 403；`:276-277` 的 assets 401/404 不改。新增真实 SQLite 的 admin 正例（注册首管理员→cookie→ `GET/PUT /admin/settings` 200；匿名→403）。
- [ ] `go test ./capability/audit/... ./capability/policysettings/... ./assembly/...` PASS。
- [ ] Commit: `fix(slice1): require admin session for audit and settings surfaces`

### Task 0.4 挂载 billing HTTP，并且只用可信 principal

**Files:**
- Modify `backend/capability/billing/surface/http/handler.go` / `handler_test.go`
- Modify `backend/assembly/slice1.go` / `slice1_wiring_test.go`（挂 `/billing/`）
- 新 `assembly/billing_surface_test.go`（可并入 admin_surface_test）

**Interfaces:**
- `billing/surface/http.Deps` 新增 `UserID func(*http.Request) (string, bool)`、`AdminActor func(*http.Request) (string, error)`；`New` nil → error（fail-closed）。
- 路由策略：
  - `GET /billing/ledger`：必须登录；query `user_id` 只能是自己（不传默认自己）→ 别人 403；
  - `POST /billing/orders` `action=reserve`：登录用户只能 reserve 自己；替别人需 admin；`running|settle|uncertain|resolve|refund` 只 admin；`refund`/`resolve` 的 actor 取 admin，不用 body `actor_user_id`；
  - `GET /billing/recon/export`：admin；`POST /billing/pay/notify` 仍公开（Gateway 验签）。
- `BuildSlice1` 用 `billingsurface.New(...)` 构造并 `Routes.Handle("/billing/", handler)`；返回的 `billingModule` 同时给 `Slice1.Billing`。

Steps:
- [ ] `billing/surface/http/handler_test.go:110-287` 的 `New(Deps{Wallet/Orders/Pay})` 全部要加 `UserID`/`AdminActor`（否则 `New` 报错）；把每个正例请求改成带 fake caller。新增：匿名 ledger → 401；跨 user → 403；匿名 export → 403；admin export → 200/404；body `actor_user_id` 伪造不生效；`POST /billing/pay/notify` 的公开测试保持无鉴权通过。
- [ ] **ledger 行为变化**：`handler.go:68-72` 当前无 query `user_id` 就 400；改成默认取登录 caller 后，旧 `TestServeHTTP_LedgerRejectsBadPagination` 第一条（无 user_id 期望 400）必须同步改。`user_id` 传了别人仍 403。
- [ ] 实现 Deps 鉴权、连接 assembly（与 0.3 共用 adminActor / sessionUserID 的 token 提取）；`New` 对 nil `UserID`/`AdminActor` 报错。
- [ ] `go test ./capability/billing/surface/http ./assembly -run 'Billing|Admin'` PASS；匿名不再能访问任何 `/billing/`。
- [ ] Commit: `fix(slice1): mount billing HTTP behind authenticated caller and admin gates`

### Task 0.5 W0 收口：只做总门禁与证据记录

- [ ] 跑 `cd F:\bashart\backend; go test -race -count=1 ./...` → 全 PASS。
- [ ] 跑 `go run ./scripts/arch` → `arch: OK (0 findings, no baseline, no exemptions)`。
- [ ] 集成检查（用**明确的 env 列表**，不是"默认配置"）：`BASHART_DB_DRIVER=sqlite`、`BASHART_DB_DSN=<temp file>`、`BASHART_REDIS_ADDR=<real addr>`、`BASHART_BILLING_PROVIDER=disabled` 时 `LoadConfig` → `migrations.ApplyDialect` → `BuildSlice1` 成功；`/healthz` 200；匿名 `POST /admin/audit`、`GET /admin/settings`、`GET /billing/recon/export` → 403。默认 `postgres`+空 DSN+空 Redis 不能作为可启动环境，别写进验收。
- [ ] 完成 `docs/superpowers/plans/2026-12-15-slice1-w0-progress.md`：每步勾选 + 命令 + 关键输出（PASS 行、arch 0 findings、具体断言名）。
- [ ] 记录 diff 摘要到 `docs/superpowers/plans/2026-12-15-slice1-w0-progress.md`（每步勾选 + 命令输出）。

**W0 退出定义**：服务能在空 SQLite 上启动并建表；未登录用户对 `/admin/*`、`/billing/*` 不再有任何写入/管理员读权限；没有引入 G1–G7 finding；原 5 项预置验收测试仍通过。

---

## W1 — billing 账实一致（W0 后；开工前必须先展开 W1 详细计划）

> **先展开，再写码。** 本节是 roadmap；W1 开工前按 `writing-plans` 产出 `docs/superpowers/plans/2026-12-15-slice1-w1-billing.md`：每个 task 要有 Files / Interfaces / 先失败测试 / 命令 / 期望 / 必须同步改的旧测试。**G1 预算**：`billing/api` 已是 39/40 符号、12/12 interface；`billing/api.Deps` 已 4/4 函数字段；`pricing` facade 已 9/10 符号、3/3 方法。任何新增顶层类型必须合并等量旧符号；**不能新增第 13 个 interface 或第 5 个 func 字段**。

### 结算语义表（D2 + D6；W1 计划的第一页，先按这个写，改要拍板）

| BillingMode | 实际金额 | 超 ChargeLimit | 差额 | 补扣 | 状态 |
|---|---|---|---|---|---|
| `token` | 实际 usage 四档算价 | `min(actual, limit)` 截断 | `refund=max(reserved-actual,0)`，**计 `RefundedMicrocredits` + 写 `order_refund` 流水** | `supplement=max(actual-reserved,0)` 从 available 扣 | `settled` |
| `per_second` / 音频实测 | 实测时长×单价×倍率 | `actual > limit` → 报错（→ uncertain / 人工），**不截断** | `refund=max(reserved-actual,0)` 同上 | supplement 同上 | `settled`（未超限时） |
| `fixed` | 订单金额 | `validateLimit` 超限 → 报错 | 0 | 0 | `settled` |

- `Settle`：先按 mode 计算/截断；token 若 `actual > reserved` 走 `supplement`（available 不足→失败/uncertain），`per_second` 超 ChargeLimit→报错。差额 `max(reserved-actual,0)` 在 Settle 同一事务内退完，订单保持 `settled`（旧 `finance_billing.go:188-243`）。
- `CanTransition` 删 `settled→refunded`；`settled` 后普通 `Refund` 拒绝。部分退款只在 settle 前；每次退款必须用 **caller 提供的幂等键** 或 **事务内分配的 `refund_seq`**（W1 计划二选一写死，不许 read-then-write）。
- 重放：同值 `Settle` 幂等、不同值报错；`reference` 不能所有退款共用一根 key。
- **legacy**：新迁移的 usage 列保留 NULL + `usage_available=false`，**不得回填 0**。`Settle` 对 `usage_available=false` 必须 fail-closed（除非显式走旧价格快照的金额分支并经拍板）。对应 `TestSettle_LegacyUsageMissingFailsClosed`。
- `Incident` 必须扩成能表达旧查询排除条件：至少 `ResultPersistenceFailed bool`、`ProviderSucceeded bool`（或等价 `RefundSafe`）。D3 的候选条件是：`reserved`/`uncertain` 免 40m 但需 failed/cancelled 证据；`running` 的 `updated_at` 满 40m；无 media recovery；无 `result_persistence_failed`；旧取消拼写 `cancelled` 兼容。

### Tasks（按此顺序，每项单提交）

1. **T1.1 Usage + legacy 标记**（api/store/新 migration）：不给 api 新增 interface；`Order` 等现有 DTO 加字段（usage 快照、`UsageAvailable`、价格快照读字段）。新迁移保留 NULL、新增 `usage_available`（或 source）列。测试：`TestSettleUsage_ComputeTextTiers`、`TestSettleUsage_VideoUsesOutputOnly`、`TestQuoteSnapshot_RoundTrips`、`TestSettle_LegacyUsageMissingFailsClosed`。
2. **T1.2 分档计价 + 结算矩阵**（pricing internal + order internal）：input/cached/cache-write/output 四档价走现有 `QuoteRequest`/`Quote` 字段与已有 `QuoteText`/`QuoteVideo`（不新增 facade 方法）；`order.settle` 按上表；token 低于预留差额退（写 refund 流水 + `RefundedMicrocredits` + 保持 settled）；token 超限截断；per_second 超限报错→uncertain。测试：`TestSettle_CapsAtChargeLimitAndRefundsDifference`、`TestSettle_ActualBelowHoldReleasesDifference`、`TestSettle_AudioOverLimitRequiresReview`、`TestCanTransition_SettledToRefundedIsRefused`。
3. **T1.3 订单读模型 + Restore**：把 `Order(ctx,id)` 加到已有 `OrderManager`（**不新造 OrderReader**，见 G1）；`Order` 加 Snapshot 所需字段；`Restore` 加到已有 interface（或 `AdminResolve action=charge`），仅 admin、重算、保留已退金额、受 ChargeLimit。测试：`TestOrderRead_ReturnsSnapshot`、`TestRestore_RequiresAdminAndRecomputesWithinChargeLimit`、`TestRefund_SecondPartialIsApplied`。
4. **T1.4 原子写**（`billing/store`）：把 insert/订单状态更新/ledger.apply 合到 store 内的一个事务方法（Reserve/Settle/Refund/Credit/Redeem/Referral 各自组合），**不在这一波做外部 tx seam**（W5）。真实 SQLite 故障注入测试：`TestReserve_RollbackLeavesNoOrderAndNoHold`、`TestSettle_OrderWriteFailureLeavesLedgerUntouched`、`TestRefund_ConcurrentTwiceAppliesOnce`。
5. **T1.5 支付回调 + 对账**：只新增真正缺的字段（`TradeNo`、`PaymentOrder.PaidCents`、`payment_orders.pay_url` 列等；`Notification.PaidCents`/`Currency`、`PaymentOrder.Currency`、`PaymentOrder.PayURL` 字段已存在，别重复加；`payment_notifications` 表已存在）。`HandleNotify` 校验 amount/currency/非空唯一 tradeNo；同日多次 Reconcile/Export（现 `payment_reconciliation_runs(day)` 唯一索引会报错）幂等；>10000 拒绝不静默截断；CSV 注入先 trim/BOM/控制符；通知重试 15s×20、过期关单、收件箱、双向对账/补发（D5）；商品 storage 权益（D10）。测试：`TestHandleNotify_RejectsAmountMismatch`、`TestHandleNotify_RejectsCurrencyMismatch`、`TestHandleNotify_TradeNoReplayCreditsOnce`、`TestReconcile_TwiceSameDay`、`TestExport_RejectsOver10000Rows`、`TestExportCSV_LeadingWhitespaceFormulaNeutralized`、`TestNotifyRetry_AtMost20Attempts`。
6. **T1.6 自动退款**：`auto_refund_enabled` 经 `Thresholds` resolver 或已有 port（不新增 func 字段）；D3 矩阵（reserved/uncertain 免 40m、running 满 40m）＋ `Incident` 新字段排除；**退避 attempt/delay 必须持久化**（只改 `Load` 过期返回 false 会把 delay 重置到 base；旧仓是进程内 map 保留 attempt 计数）；扫描 `(created_at,id)` 游标 100 条、单笔超时。测试：`TestScan_OnlyRunningWaits40m`、`TestScan_UsesAutoRefundSwitch`、`TestScan_IncidentExclusions`、`TestScan_CursorDoesNotStarve`、`TestBackoff_DoublesFrom2mTo1h`。
7. **T1.7 钱包/HTTP/返佣**：补 `GET /billing/account`、`POST /billing/redeem`、admin grant/batch、export 等缺的 S1 路由；返佣接 bind 与 payment credit（端口注入，不跨域直读）。测试：匿名/跨用户/非 admin 负例；返佣一次、自返拒、income 仍 7 类。
8. **W1 assembly integration task**：`assembly/slice1.go`：阈值 resolver 从 policysettings 读开关、注入新 `Facts` 空实现/契约；串起 store 新依赖。这一 task 和 1–7 一样单独验收。

**W1 必须同步改的旧测试（评审已核，别等全量红）**：

- `billing/order/order_test.go`：`TestSettle_AboveTheChargeLimitIsRefused`（:323）、`TestSettle_AboveTheHoldIsRefusedAndWritesNothing`（:306）、`TestRefund_AboveTheRemainingHoldIsRefused`（:341）、`TestTransitions_AllowTheDocumentedPath`（:378-397，现断言 `settled→refunded` 合法）。
- `billing/api/contracttest/contracttest.go`：`reserve_and_settle_move_the_balance_once`（:549-579，旧期望 available=600/reserved=150 → 新差额退后 `available=750/reserved=0`）、`settle_above_the_hold_is_refused`（:641-657）、`refund_above_the_remainder_is_refused`（:659-677）。
- `billing/order/internal/logic_test.go`（CheckSettle/CheckRefund 表）、`billing/refund/refund_test.go`（15m/40m）。
- `migrations/migrations_test.go`：`len(all)==5` / 末版本 `00005` / `COUNT(*)==5` → 从 `migrations.All()` 推导。
- W0 已改的 billing assembly/HTTP 测试随新行为再改。

**W1 退出**：上述测试存在且 PASS；**全量** `go test -race -count=1 ./...` PASS；`go run ./scripts/arch` 0 findings；`assembly` 的 SQLite 集成测试能按 ID 取到 Snapshot 所需的 Billing 字段。

---

## W2 — identity 主链（W0 后；开工前先展开 W2 详细计划）

> **G1 预算**：`identity/api` 已是 40/40 导出符号、12/12 interface（评审已核）——**不得新增顶层符号/interface**。注册与 OIDC 的请求字段尽量加到已有 DTO 字段上；新能力用已有 interface 的新方法。**接口变化（如 `Register` 签名）会破坏调用点，W2 计划必须一次列清**：`identity/api/contracttest/contracttest.go:45,72,88,117,120,173` 六处、`identity_test.go` 多处、`surface/http/handler_test.go` 的 `fakeAuth.Register`，以及 W0 新写的 `assembly/admin_surface_test.go`。首选保留旧 `Register` 方法并新增带 ticket 的入口（interface 方法不计顶层导出符号），不改旧签名。
>
> **写域补全**：W2 也要写 `migrations/`（`oauth_states` 目前没有 nonce 列，`00003_identity.sql:61-73`；`api.Provider` 没有 issuer/JWKS 字段），以及 `cmd/server/infra`（SMTP 配置）与 assembly integration。

1. **T2.1 注册闭环**：注册要验证码/`acceptedTerms`、受 `sms_email_registration` 开关约束（缺失按 fail-closed 或拍板）；邮箱验证通过才置 `EmailVerifiedAt`；`verify_email` 可发可兑。测试：`TestRegister_RequiresEmailCodeAndTerms`、`TestRegister_VerifyEmailSetsTimestamp`、`TestRegister_RespectsRegistrationSwitch`。旧 `Register` 调用点按上面的清单改。
2. **T2.2 邮件/SMS 端口**：`cmd/server/infra` 加 SMTP 配置+`MailSender`，`main.go` 传给 `IdentityDeps.MailSender`（`assembly/slice1.go:89` 已有字段）；未配置 transport 时 `RequestCode` 明确 503。测试：假 mail transport 走完 `RequestCode→LoginWithCode`。
3. **T2.3 改邮/重置 reauth 与验证码绑定**：验证码行写 `user_id/session_id/credential_hash`（`verification.Request` 加字段），`ChangeEmail`/`ResetPassword` 校验 reauth（当前密码或 `reeauthenticated_at` 5m 窗口），未绑定的码拒绝。测试：`TestChangeEmail_RequiresReauthAndBoundCode`、`TestResetPassword_NoAccountEnumeration`。
4. **T2.4 OIDC ID Token + state Cookie**：校验 `id_token` 的签名（JWKS）/iss/aud/nonce/exp（注入 JWKS fetch）；`email_verified` 未 true 不建号；subject 归一 `issuer\x00sub`；surface 的 `beginOAuth` 设 `__Host-…-oidc-state` HttpOnly/Secure/SameSite=Lax/maxAge=600，`completeOAuth` 常量时间比较，缺失/过期拒。新增 `oauth_states.nonce` 迁移列；`Provider` 加 issuer/JWKS 字段（字段不加顶层符号）。测试：`TestBeginOAuth_SetsStateCookie`、`TestCompleteOAuth_StateMismatchRejected`、`TestOIDC_RejectsInvalidIDTokenSignature`、`TestOIDC_UnverifiedEmailDoesNotCreateAccount`。
5. **T2.5 写会话/凭据快照 CAS + 频控 + 枚举**：store `Update`/`Issue` 比较 `Status/PasswordHash/Email` 快照（乐观锁或行锁）；改密后并发登录不能回写旧 hash。登录/注册/改密加 KV 计数器频控；`ResetPassword` 先兑码后查账号、未知账号统一假成功；未知账号 request code 发假 ticket。测试：`TestChangePassword_ConcurrentLoginCannotRestoreOldHash`、`TestLogin_RateLimited`、`TestResetPassword_NoEnumeration`。
6. **T2.6 逐条 P2（不是 catch-all，必须每条一个测试或明确移出本轮）**：cookie 名/TTL、白名单默认与大小上限、验证码窗口、头像 PNG/JPEG 居中裁方；停用 admin 补选口径暂不阻塞。`Sweep` 调度归 W4 maintenance。
7. **W2 assembly integration task**：`main.go` 传 `MailSender`；OIDC provider 配置表/新字段解析进 `OAuthProviders`；`cmd/server/infra` 新配置加载。独立验收。

**W2 必须同步改的旧测试**：`identity/api/contracttest/contracttest.go`（上面六处 Register 调用）、`identity/identity_test.go` 的 Register 用法、`capability/identity/surface/http/handler_test.go` 的 fakeAuth、W0 的 `assembly/admin_surface_test.go`；OAuth/state 的旧纯函数测试随新参数改。

**W2 退出**：以上测试与现有 identity 测试全 PASS；`go test -race ./capability/identity/... ./assembly/...` PASS；`go run ./scripts/arch` 0 findings；`TestRegister_RequiresEmailCodeAndTerms`、`TestOIDC_RejectsInvalidIDTokenSignature` 至少两条走 HTTP 层（不是只测 pure internal）。

---

## W3 — assets 配额账与素材链（W0 后；开工前先展开 W3 详细计划）

> **G1 预算**：`assets/api` 37/40 符号、12/12 interface（不能再加 interface）；`assets/catalog` facade 已 3/3 导出方法。想给 `AssetCatalog` 加 `AddVersion`/`AddRepresentation`/`CreateFolder` 会直接超 G1：W3 计划必须先定换形方案（合并现有方法、拆新子包并同 commit 删旧导出、或把写侧放 store 内部而 `Pin` 从 store 读）。**不许**改 guard。
>
> **写域补全**：`capability/assets/**` + `migrations/`（Grant 表已存在但无写入；如需字段加新迁移）+ `assembly` integration（`userStorageLookup` 在 `slice1.go:728-732`、assets 路由在 `:192`）+ `cmd/server/main.go`。D12 先拍板：user storage history 没有数据源（`00004_assets.sql:89-101`）——要么补表/字段，要么删第二级、S1 只走 System；不能写"真查询"。

1. **T3.1 配额账**：`ReserveUpload→Reservation` 要 Consume / Release；**所有 ingest 写路径都要过 `QuotaChecker.CanWrite`**；`CommitUsage` 与 `InsertResource` 同事务；删除回收 `used_bytes`、清 `over_limit_since`；`user_storage_grants` 有写入路径（Grant 端口 / admin API）；`granted=0` 不再当无限（按默认额度/已用明确，先写决策）。测试：`TestIngest_RefusesOverQuota`（拒绝后**断言没有新增 resource、used 不增、无字节移动**）、`TestReservation_ConsumedExactlyOnce`、`TestDeleteReclaimsUsedBytes`、`TestGrantedZero_DoesNotAllowAll`、`TestCommitUsageAndResourceInsertAtomic`。
2. **T3.2 素材目录写侧**：按上面的 G1 换形后，`Pin` 能成功；`Get` owner 校验；测试：`TestPin_AfterAddVersion`、`TestCatalog_OwnerScoped`。
3. **T3.3 chunk 完整性**：`CompleteChunk` 核 `ReceivedBytes==TotalSize`，`TotalSize=0` 拒；过期会话清理、同 `upload_key` 可重开、32 上限原子；残片清理。测试：`TestCompleteChunk_RejectsIncompleteBytes`、`TestExpiredSession_IsCleanedAndKeyReusable`。
4. **T3.4 probe/transcode/offload/存储**：`NeedsTranscode` 改回仅 `hvc1/hev1/mp4v`；`BackfillProbe` 真做读 DB→Probe→更新；32MB 图片 / 远端 8MB head / 转码按 S1 范围；存储回退按 D12；`allow_user_s3`；offload 预算按实际占盘、熔断不绕预算、成功后 `SwitchResourceToObjectStorage`。测试：`TestProbe_BackfillUpdatesRows`、`TestStorageLookup_ThreeLevels`（仅当 D12 补表才留）、`TestOffload_SwitchesResourceLocation`。
5. **T3.5 assets HTTP**：`capability/assets/surface/http` 加 upload/reserve/chunk/complete/register/delete/resolve/catalog handlers，`assembly` 挂 `/assets/...`；`?d=` token 解码端点；DELETE 不被只读 guard 误伤（超容后允许删）。测试：匿名 401；owner 只能删/读自己的；超容后 DELETE 可用；resolve 出去的 URL 可解码。
6. **T3.6 引用仲裁**：`noReferences` 换真实 `RefChecker`（Slice 2/3 域注入），删除遇引用按旧语义只剔共享、其余继续；`RetryDeletions/DrainOffloads/BackfillProbe` 由 W4 maintenance 调用。
7. **W3 assembly integration task**：`assembly/slice1.go` 路由 + `userStorageLookup`；`cmd/server` 改动。独立验收。

**W3 必须同步改的"假额度"旧用例（评审已核的确实位置）**：`assets/api/contracttest/contracttest.go:573,615`、`assets/module_test.go:65`、`assets/quota/quota_test.go:172,187,207,251`、`assets/quota/internal/logic_test.go:35`（`no_grant_means_unlimited`）、`assets/store/store_sqlite_test.go:862`。`assets/surface/http/guard_test.go:15-25` 只有 `fakeQuota{status:...}`（不是 granted 字面量）。这些要改成有限 grant（例如 1000 字节，经 `Grant` 写路径）或明确默认额度数值。

**W3 退出**：`go test -race ./capability/assets/... ./assembly/...` 与**全量** `go test -race -count=1 ./...` PASS；`TestIngest_RefusesOverQuota`、`TestDeleteReclaimsUsedBytes`、`TestProbe_BackfillUpdatesRows`、`TestCommitUsageAndResourceInsertAtomic` 全绿（其中 atomic/quota 两个必须跑真实 SQLite store，不能只 fake）；`arch` 0 findings。

---

## W4 — 治理 + 运行时（W1–W3 后；开工前先展开 W4 详细计划）

> **写域**：`capability/audit/**`、`capability/policysettings/**`、`migrations/**`（审计 new columns/表若加，登记 `ownership.txt`）、`assembly/maintenance.go`、`cmd/server/**`。
>
> **先定 tx 形状，再写 T4.1**：不能把 `*sql.Tx` 裸露进 `api/`（G3/G5 与跨域边界）。W4 计划第一件事是决定一个 neutral 的 tx 句柄/Writer 契约（例如 audit 的 `Writer` 接受业务域自己声明的 opaque tx 值，或 audit 提供一个只能由其 store 实现的回调端口），写清谁能构造、哪个包实现、失败如何回滚；**做不到就明确选"追加后置+补偿"**，不能把"同事务优先"当没定义接口的许诺。

1. **T4.1 audit 可被业务写**：按已定 tx 形状，加 `Writer` 或 `Recorder.AppendTx`（注意 G1：audit/api 的预算未核，先 `go run ./scripts/arch` 量过再加）；`billing.AdminGrant/AdminResolve/CreateRedeemBatch`、`policysettings.Set`、`assets.DeleteResources`、identity 管理动作接 audit（端口注入，不跨域直读）；`assembly` 注入。测试：`TestAdminGrant_WritesAuditInSameTx`、`TestPolicysettingsSet_WritesAudit`、`TestAuditRedactsSessionToken`、`TestAuditSummary500RunesTruncate`。
2. **T4.2 policysettings**：`Validate` 注入（**构造期不可变 key 定义表**：key + validator + default，不是运行时 `RegisterKey` 全局表）；`Set` 加 revision/CAS（`WHERE version/updated_at`），并发冲突报错；`Delete`/tombstone 或恢复默认（可选）；缺 key 时的消费方 fail-closed。测试：`TestSet_RejectsWrongType`、`TestSet_ConcurrentRevisionConflict`、`TestSettings_CustomKeyDefinitionAccepted`。
3. **T4.3 配置真正生效**：`BASHART_TIMEZONE` 注入 clock（日报/对账用）；15m/40m 阈值配置入口；`BASHART_GRANT_KEYS` / `BASHART_DESCRIPTOR_KEY` 未设时不能每进程随机（至少显式拒绝/启动失败，或从持久化配置读取）；`policysettings`/`topup_products`/`referral_profiles` 默认种子；`Version` 广播有订阅者或删掉误导。测试：`TestServer_RejectsMissingStableKeysInProd`、`TestThresholdsFromConfig`、`TestSeedProducts`。
4. **T4.4 maintenance（补全 job 列表）**：`assembly/maintenance.go` 落 `MaintenanceRuntime.RunOnce/Run`；`main.go` 启动 `go graph.Maintenance.Run(ctx)`。每个 job 写频率、lease key、超时、一次失败后的退避、测试：
   - identity `Sweep`（90d）1h；assets `RetryDeletions` 15s、`DrainOffloads` 30s、`BackfillProbe`（启动一次 + 周期）；
   - billing `Patrol` 15m（只统计/告警）；`ScanRefunds` 在 W1 后接（`Facts` 仍由 S2 填，没有真 Facts 前不会退任何单）；
   - W1 T1.5 的支付通知重试（15s×20）/过期关单/T+1 对账/导出若届时仍 lie 在表里，也必须由 maintenance 调，不能"实现无人调度"；不做的在 D5 明确移出 S1。
   - 每 job 独立 lease；出错只报不热循环。测试：`TestMaintenanceRuntime_RunOnceContinuesAfterFailure`、`TestMaintenanceRuntime_StopOnContextCancel`。
5. **T4.5 audit 脱敏细节**：`redact.Scrub` 识别 `session_token` 等含 token 的 key；audit `summary` 按 rune 截断 500 并脱敏、不收 raw body 的敏感值；Entry 加 `Reason/RequestID/TraceID`（需要新迁移列就放 W4 的 `migrations/**` 写域并登记 ownership.txt）。

**W4 退出**：治理四条正向（管理员写→audit 行出现；非 admin 403；policysettings 错类型拒；maintenance 在 `main` 中启动并至少跑一次）；全量 race + `arch` 0 findings。

---

## W5 — S1→S2 契约包（S1 内部完成且稳定后；roadmap）

> **G1 已满，W5 不能按旧稿造新类型**：`billing/api` 39/40、12/12 interface；`identity/api` 40/40、12/12；`assets/api` 37/40、12/12。**不要**新增 `OrderReader` / `ResourceReader` / `ControlGrant` / `ControlTarget` 这些顶层名字或第 13 个 interface。优先给已有 interface 加方法、给已有 DTO（`AccessRequest`/`Grant`/`Claims`/`Order`/`OrderManager`/`ResourceManager`）加字段。若真必须新增类型，同 commit 合并/删除等量导出并让 `go run ./scripts/arch` 0 findings。
>
> **验收要能编译**：每条契约配一个 fake consumer 测试（放 `assembly` 或有关 `api/contracttest`；`TestFakeConsumer_<行为>`），证明 S2 消费者只 import `…/api` 就能表达该行为，而不是在文档上写"可承载"。

1. **T5.1 billing 读模型**：把 `Order(ctx,id)` 加到已有 `OrderManager`（不要 `OrderReader`）；返回足够表达 `Billing{Status, Amount, Charged, Refunded}` + ChargeLimit + UncertainReason；`ApplyRetryCap` 可读；fake consumer 测试 `TestFakeConsumer_TaskSnapshotBilling`。
2. **T5.2 控制 Grant**：复用现有 `Grant`/`Claims` 扩字段（或同量换符号）；把 target `{Kind,ID,OwnerUserID,Epoch}` 加到现有 `AccessRequest`/授权接口（不新造 `ControlTarget`）；`IssueControlGrant` 作为已有 `TargetAuthorizer`/`WorkerGrantManager` 的新方法；实体归属 resolver 由 assembly 注入（消费域 api 提供，S1 不加 interface）。TTL 24h 按 D9；worker claim 仍 5–10m。fake consumer：`TestFakeConsumer_ControlGrantBoundToTargetEpoch`。
3. **T5.3 事务 seam**：把 W4 定的 neutral tx 形状用于 `billing.Reserve`（或 `ReserveInTx`）；让 task 单事务可以 `Reserve + task + binding + idempotency`；audit TxWriter 同形。fake consumer：`TestFakeConsumer_ReserveJoinsCallerTransaction`、`TestFakeConsumer_AuditJoinsBusinessTx`。
4. **T5.4 assets 读/入库**：在已有 `ResourceManager`/`AssetCatalog` 上按 owner 读 resource（校验 owner/kind/ready），`PutBytes`/暂存/`RegisterFromURL` 为 task 结果登记与媒体恢复提供入口（不再让 assembly 直接 `objects.Put`）。不要新增 `ResourceReader` interface。fake consumer：`TestFakeConsumer_TaskRegistersResultThroughAssets`。
5. **T5.5 settings key 目录**：沿用 W4 的构造期不可变 key 定义表（`workbench.image/video`、task 超时/并发…）；S2 在 assembly 构造期传入。测试：`TestFakeConsumer_WorkbenchSwitchAccepted`。
6. **T5.6 可勾选回归表**：对 `s2-contracts.md` 的 12 条 P0 逐条列 `状态(已承载/已拍板移出) + api 坐标 + fake consumer 测试名`；TSK-01..05、Snapshot Billing、ApplyRetryCap、workbench governance、assets 引用、事务 reserve；每条有可执行检查项，不再用"无 blocker"作主观验收。

**W5 退出**：`s2-contracts.md` 的每条 P0 要么有上面命名的 fake consumer 测试/evidence、要么在决策表里明确移出并写原因；`go test -race -count=1 ./...` 与 `go run ./scripts/arch` 全绿；**不改任何 S2 域代码**。

---

## 验收与证据（所有 wave 共用）

```powershell
cd F:\bashart\backend
go test -race -count=1 ./...
go run ./scripts/arch
go build ./...
```

- G1–G7 必须 `arch: OK (0 findings, no baseline, no exemptions)`。
- 每个 Task 结束在计划文件里勾选并写：命令 + 关键输出（PASS / 0 findings / 具体断言名）。
- 任何测试若需要"超容/已超限/过期"这类状态，必须用真实 store 行构造，不能用 `granted:1<<40` 之类的假值绕过；实际位置见 W3 的"假额度旧用例"清单（不在 `guard_test`）。
- W1/W3 至少各有一个**真实 SQLite 文件级**测试（`t.TempDir()` 文件 + `migrations.ApplyDialect`），不能用 `zeroDB`/`memKV`/fake quota 过。
- 本计划**不承诺**"补完所有 P2/数值偏差"就算完：W1–W5 的退出只认上面的行为测试，不认"单测原来的还绿"。

## Self-review 记录（写完后的 fresh pass）

独立评审：`docs/superpowers/plans/2026-12-15-slice1-backfill-critique.md`（fresh-context subagent，已核对源码/guard：当前 `go run ./scripts/arch` = `arch: OK (0 findings, no baseline, no exemptions)`）。

评审的 13 条必改已在**本版**并入并改写了：

- 加了 G1/G4 预算表（api 预算、pricing/catalog 方法已满、billing Deps 4/4 函数字段）——W1/W2/W3/W5 不再裸加新 interface/类型/方法。
- 0.2 改为先修 migration 方言 rebind（PG `$n`）+ 并发幂等，再在 main 调用（`migrations.ApplyDialect`）；迁移测试改为 `migrations.All()` 推导，不再硬编码 5。
- 0.1 负例补齐（原负例表没有 no-provider）；0.1/0.5 把"默认配置 + SQLite"改成明确的 env 列表，不再声称 LoadConfig 默认值能直接起（默认 postgres、空 DSN、空 Redis）。
- 0.3/0.4 把三个 surface handler 旧测试、`X-Actor-Id`、ledger 无 `user_id`、notify 公开路径、wiring test 的 **两条** 503 断言写进各自 Steps；0.5 只留总门禁+记录。
- 决策表更新：D2 分模式（token 截断 / per_second 报错）、D3 旧查询四条条件完整、D4 出处修正、D5 明确要测的支付面、D6 差额/Refunded/幂等键/状态、D7 tx 先定形、D8 构造期 key 目录、D9 不新增类型、D12 user history；新增了"incident 必须扩 ResultPersistenceFailed/ProviderSucceeded"。
- W1 加了结算语义表；T1.1 legacy 不回填 0/fail-closed；列出需要同步改的旧 contracttest/order/internal/refund/migrations_test；T1.5 按真实 schema 校正（已有 PaidCents/Currency/PayURL 字段，缺 TradeNo 等）并补对账/导出测试；T1.6 退避需持久化 attempt、不是只改 Load。
- W2 加了 G1 预算、Register 调用点/旧测试清单、OIDC nonce 迁移列与 Provider 字段、写域补 migrations/infra/assembly。
- W3 加了 G1 catalog 3/3 的换形要求、D12、真实的 `1<<40` 位置清单、真实 SQLite 原子验收。
- W4 加了 migrations 写域、先定 tx 形状、maintenance job 完整列表（含支付重试/对账/BackfillProbe）。
- W5 不造 `OrderReader`/`ResourceReader`/`ControlGrant` 等新类型，加 fake consumer 编译验收 + P0 可勾选回归表。
- 并行纪律改写：W1–W3 的 capability 内部可并行，但每个 wave 有显式 assembly integration task；W1–W5 明确是 roadmap，**每波开工前先按 writing-plans 展开成 task 级计划**。

仍未闭的假设（评审"没时间查的点"）：未起 PostgreSQL/Redis 做真实端到端；D5/D10 等产品口径等待拍板；W1–W5 的测试名尚未逐条与旧仓核对。**开工前第一件事**：主控确认 D1–D12，再按 W0 Task 0.1 开始（W0 已可执行）。
