# bashArt (Greenfield)

全新架构重写的 **bashArt** 主仓（原 v1 代码基线已完整归档于远端分支 `legacy/main`）。

本仓当前承载 **Slice 1 后端**：在 `backend/` 里以域包/能力包纪律重建 audit / policysettings / identity / assets / billing 五个核心能力，并把 W1 账务主链做完整（token 分档结算、ChargeLimit/差额退、整笔退与 Restore、订单+流水同事务、支付回调/对账/导出、D3 自动退款、钱包 HTTP/返佣与 assembly 接线）。同一工作分支也包含了并行的 identity 主链（注册验证码/邮件、OIDC、CAS/频控）与 assets 配额链（配额账/分片完整性/目录写侧/probe/offload）回补。

> **入口文档**：HTTP 接口与错误约定见 [docs/API.md](docs/API.md)；后端实现契约与 G1–G8 守卫见 [backend/ARCHITECTURE.md](backend/ARCHITECTURE.md)；全局施工纪律见 [AGENTS.md](AGENTS.md)；Sliver 1 总图见 [docs/greenfield/00-overall-construction-map.md](docs/greenfield/00-overall-construction-map.md)。

## 仓库结构

- `backend/`：Go 模块 `bashart/backend`（Go 1.26 / `pgx/v5` + `modernc.org/sqlite` + `x/crypto`）
  - `cmd/server/` — 进程壳：配置加载/Database/Redis/local SMTP/HTTP 服务；只做装配与生命周期
  - `assembly/` — 唯一组合根（`BuildSlice1`）：能力包构造、鉴权适配、HTTP 挂载
  - `capability/{audit,policysettings,identity,assets,billing}/` — 可复用能力包，`api/` 是唯一对外契约
  - `foundation/` — 无业务语义的基础件（errclass、id、outbound、redact、sseframe、toolapi、clock）
  - `migrations/` — 唯一 schema 来源（`00001..00011` 嵌入 SQL；PG 事务级 advisory lock + SQLite 幂等）
  - `scripts/arch/` — G1–G8 静态/隔离构建守卫（PR15 分层：capability 严格；未来 modules 只做纯性质检查）
- `docs/` — API、设计定稿、Slice 1 回补计划/审计/S2 映射
- `AGENTS.md` — 自动施工 agent 的全局判据与纪律

## 快速验证

```powershell
Set-Location backend
go test ./... -count=1
go test -race ./... -count=1
go run ./scripts/arch
go vet ./...
```

### Web Drama 能力包

Drama 前端通过 `web/src/capabilities/drama/` 访问后端真实接口，路由装配位于
`web/src/app/adapters/`。请求体遵循 `backend/modules/drama/api/contract.go` 的
snake_case 字段，并保留后端的 `draft`、`running`、`paused`、`completed` 工作状态与
`script`、`prompt`、`confirm`、`video`、`render`、`done` 六阶段推进模型。

登录并开启 `drama.enabled` 后，从 `/projects/new` 创建作品。正文按单独一行的
`---` 分章。创建、导入、自动分集依次提交，后两步出错时可从提示进入已有作品继续处理。
制作台支持带版本号保存设置、开始、暂停、继续制作和手动派发、核对回执、推进作品。
单集页展示镜头、提示词和成片版本，按制作模式确认样片或本集。生成依赖后端任务与已有素材。
本批没有接入剧本或分镜编辑、生成任务入队、合成和导出。

在 `web/` 目录执行前端门禁。

```bash
bun run i18n:gen
bun run verify
```

要求：**SQLite 与 PostgreSQL 都是支持目标**。SQLite 测试是快速门禁，**不等于 PG 可用**；任何 SQL/store/迁移/事务/并发改动必须在真实 PostgreSQL 跑 `pg_live`（见下）。本分支提交前已在 VM `canvas-vm3`（PostgreSQL 17）真实跑过完整 `go test ./...`、`go test -race ./...` 与全部 `pg_live`。

### 真实 PostgreSQL live

```powershell
# 专用测试库；live 测试会 DROP SCHEMA public CASCADE 并重新 Apply 全部迁移，勿指向业务库
$env:BASHART_TEST_PG_DSN = 'postgres://<user>:<pass>@127.0.0.1:5432/bashart_slice1_test?sslmode=disable'
go test -tags pg_live -p 1 ./assembly -run '^TestPG_Live' -count=1 -v
go test -tags pg_live -p 1 ./capability/assets/store -run '^TestPG_Live' -count=1 -v
```

覆盖：迁移 `ApplyDialect` 连续两次幂等、真实表 round-trip、OIDC subject 的无 NUL PG round-trip、并发异 key 退款、ledger 失败注入回滚、settle 带差额的账本整页校验（含 `entry_seq` 排序）、`PaidOn` 亚秒日界、`PerUserLimit` 并发，以及 assets 目录/探测/offload/引用删除端到端。

## 运行服务（显式 env，不是“默认配置”）

服务默认没有可直接启动的 Redis / DB DSN；至少给出以下变量（配置读取见 `cmd/server/infra/config.go` 与 `cmd/server/main.go`）：

| 变量 | 说明 |
|---|---|
| `BASHART_HTTP_ADDR` | 默认 `:8080` |
| `BASHART_DB_DRIVER` | 默认 `postgres`（`sqlite` 仅本地/测试；生产用 `postgres`→`pgx`） |
| `BASHART_DB_DSN` | PG 连接串 / SQLite 路径 |
| `BASHART_REDIS_ADDR` 等 | Redis 地址与凭据（配额、会话、退避、锁等共享状态） |
| `BASHART_BILLING_PROVIDER` | 默认 `disabled`（fail-closed 网关） |
| `BASHART_BILLING_REVIEW_STALE_AFTER` / `BASHART_BILLING_AUTO_REFUND_CUTOFF` | billing 两个时钟，默认 15m / 40m；非正/非法 duration 启动失败 |
| `BASHART_TIMEZONE` | 业务日时区（默认 `Asia/Shanghai`），maintenance 对账/`PaidOn`/业务日边界；非法时区启动失败 |
| `BASHART_GRANT_KEYS` / `BASHART_ACCEPTED_GRANT_KEYS` / `BASHART_DESCRIPTOR_KEY` | **必填 stable key**：grant keys 为逗号分隔 hex（每个 ≥32B），descriptor 为 64 hex；缺失/非法启动失败，不再每进程随机 |
| `BASHART_CREDENTIAL_KEY` | **必填 64 hex（32 字节）**：持久化凭据（当前为 `mail_config` 的 SMTP 密码）的 AES-256-GCM 加密 key；缺失/非法启动失败 |
| `BASHART_SMTP_HOST/PORT/USERNAME/PASSWORD/FROM` | 仅作首次启动引导默认：DB 无 `mail_config` 行时写入一次；运行时真源是后台 `mail_config`（未启用/缺失→邮件 503）；部分配置启动失败 |
| `BASHART_OAUTH_PROVIDERS_JSON` | OAuth/OIDC providers 数组；OIDC 必须同时给 `issuer`+`jwks_url`，可带 `client_secret`（脱敏） |
| `BASHART_STORAGE_LOCAL_ROOT` / `BASHART_STORAGE_FREE_BUDGET_BYTES` | 本地对象存储根与磁盘预算 |

启动顺序：`LoadConfig` → stable-key 检查 → `OpenDatabase` → `migrations.ApplyDialect` → Redis/local objects → `assembly.BuildSlice1`（含 policysettings seed）→ maintenance runtime → `http.Server`。任一配置/ports 不完整 fail-closed；完整接口见 [docs/API.md](docs/API.md)。

## Docker Compose

仓库根目录提供面向当前 greenfield 架构的源码构建 Compose 配置，入口文件是 `docker-compose.yml`，配套说明见 [`docs/deployment/docker-compose.md`](docs/deployment/docker-compose.md)。它包含 PostgreSQL、Redis、Backend、Node Agent、Agent schema migration 和 Web 网关。

首次启动时复制 `.env.example` 为 `.env`，替换所有 `replace-with-*` 值，再执行：

```powershell
Copy-Item .env.example .env
docker compose config
docker compose build
docker compose up -d
docker compose ps
```

Backend 会在启动时执行内置数据库迁移。Agent 使用独立数据卷，并由一次性 `agent-migrate` 服务执行 Agent schema migration。Backend 的对象文件默认写入 `/data/objects`，PostgreSQL、Redis、Backend 对象和 Agent 数据分别使用独立 Compose volume。

Web 网关把前端使用的 `/api/identity/`、`/api/assets/`、`/api/billing/` 和受支持的 `/api/admin/` 路径转发到当前 Backend 路由，同时保留 Vite `/assets/` 静态资源路径。SSE 反向代理关闭缓冲并保留长读取超时。

生产环境还需要固定镜像来源、备份 PostgreSQL、为 Agent 使用独立 PostgreSQL migration 角色，并配置真实的 SMTP、OAuth、对象存储和支付 provider。当前 `BASHART_BILLING_PROVIDER=disabled` 只适合无支付 provider 的验证环境。

## W1 账务回补（本分支主体）

- **W1-A**：`api.SettleRequest`（usage token/duration；caller 不报金额）；token 四档价格、video output-only、`per_second` duration、`fixed` 按订单；`ChargeLimit` 截断/超限；差额 `max(R−A,0)` ledger 退款、supplement 从 available 补扣；`UsageAvailable` 区分正常 usage 与管理 declared override。
- **W1-B**：`OrderManager.Order` 读模型；**D6 整笔退** + caller `idempotency_key`（`order:<id>:refund:<key>`）；`Restore` admin-only（重算 usage、从 available 扣、`Refunded=R−A`、清退款字段）。
- **W1-C**：`Orders.CommitNew` / `CommitTransition` 把订单行与所有 ledger 行放**同一 DB 事务**：条件 UPDATE 先行防并发；异 key 并发退款仅一笔生效；`LedgerEntry` 保存 signed `available/reserved` delta，`VerifyChain` 按存储 delta 验链；`entry_seq` 保证 settle 两行在 UUIDv7 同毫秒下顺序确定。
- **W1-D**：`HandleNotify` 校验 amount/currency/非空 `trade_no`；`CommitPaid` 原子入账 + `(provider,trade_no)` 部分唯一索引；同日 Reconcile upsert；>10000 返回 429 拒绝；CSV 注入中和；通知重试规则；过期关单；双向对账 `missing_local`。
- **W1-E**：D3 自动退款矩阵（`reserved/uncertain` 有 failed/cancelled 证据免 40m；`running` 满 cutoff）；Incident 排除；`auto_refund_enabled` 的 assembly resolver（缺失/非法→disabled）；持久退避 attempt 2m→1h；100/页 `(created_at,id)` 游标。
- **W1-F**：`/billing/account|ledger|redeem|admin/grant|admin/redeem-batches|orders|orders/{id}|referral/bind|pay/notify|recon/export`；`usage_settle` 与 legacy `settle` 双语义、admin-only `restore`、`reserve` 仅 admin（防用户自报价格快照）；返佣经端口支付后入账；policysettings thresholds resolver。
- **W0 基础**：`BASHART_BILLING_PROVIDER` 注入、启动迁移 `ApplyDialect`（PG advisory lock / SQLite 幂等）、`/admin/audit`、`/admin/settings` 与 billing HTTP 的 admin 鉴权。

## 并行回补（同分支，已被 W1 引用）

- **W2 identity**：注册验证码+terms+`sms_email_registration` 门禁、EmailVerifiedAt、改邮/重置 reauth 绑定；OIDC JWKS/id_token 验签、nonce、`__Host-bashart-oidc-state`、`issuer\x1fbase64url(sub)`、OAuthProviders DTO `client_secret` 安全解码；`Update`/`Issue` 快照 CAS、KV 频控、统一 reset 429/body。
- **W3 assets**：配额账（Reserve/Consume/Release、四条 ingest 路径、CommitResource 单事务、删除回收 used、GrantStorage、granted=0 不再无限、chunk 完整性、过期续用）；catalog 写侧/owner scope；有界 `ReadHead` probe、offload 预算/清理；引用感知删除；**HTTP 面**（quota、upload reserve/chunk/complete/release、register、probe、resolve + `?d=` 解码、资源 DELETE、catalog folder/asset/version/representation/pin、admin quota/grant/retry/offload/backfill）及写 guard 的 GET/DELETE 豁免。
- **W4 治理与运行时**：`foundation/tx` neutral 事务 seam + `audit.Recorder.AppendTx/InsertTx`；**admin-gated billing 订单写全部同事务审计**（`AdminReserve`/`AdminMarkRunning`/`AdminSettle`/`AdminMarkUncertain` + `Restore`/`Refund`，连同既有 `AdminGrant`/`AdminResolve`/`CreateRedeemBatch`，以及 policysettings.Set、assets.DeleteResources；audit 失败回滚、非 admin/校验失败无幽灵审计；摘要 500 rune、文本/metadata 脱敏；`api.OrderManager` 8→12 方法显式扩展；自动退款系统动作不写 admin audit）；policysettings 构造期 key 目录/validator/revision CAS/409/`SeedDefaults`/删无订阅者 Version 广播；maintenance runtime（**9 个 job**：identity sweep、assets retry/drain/probe、billing patrol/auto-refund/close-expired/reconcile、**billing_notify_retry 15s**；每 job 独立 lease/timeout/backoff，main 启停）；`payment_notifications` durable inbox + 15s×20 重试（migration `00014_billing.sql`：provider_order_id；成功→processed，耗尽/不可重试→exhausted）；启动 stable keys fail-closed；`PaidOn` 按配置业务日边界（含真实 DST 23h/25h 日测试）；EmailAllowed 策略缺失/非法 fail-closed；停机 lease release 脱离取消 ctx。
- **W4 债务收口**：AUDIT-1、DEBT-W4-NOTIFY-RETRY、W4-M1/M2/M3 已修复并验证；仅 `SEED-1`（topup_products/referral_profiles 默认种子）仍等产品值。详见 `docs/superpowers/plans/2026-12-16-w4-debt-register.md`。
- **Store 适配器收口（2026-12-16，PR18）**：`foundation/sqltext` 收口纯 `Dialect`/`Rebind`/`Placeholders`（migrations 第 6 份私有 rebind 一并删除）；`foundation/tx.DB` 统一 `Exec/Query/Atomic(func(tx.Tx) error)`；billing/assets/identity/policysettings/audit 5 个 store 去掉本地 `DB`/`Tx` 形状与重复 Rebind，保留各自规范的本地 `WrapSQL`/`sqlDB`/`sqlTx` 适配器（**G2 不开例外，不建 `foundation/dbstorage`/共享 sqlkit**）；接入文档：`docs/design/gen2/store-adapter-onboarding-2026-12-16.md`（纯层/适配器归属、事务模板、assembly 接线、canvas 消费包边界与验收清单）。
- **W5 S1→S2 契约**：identity 24h 控制 Grant（target kind/id/owner/epoch + read/write 绑定、Issue/Verify/Revoke、KV 撤销 marker、不建表；worker 5m grant 分离）；billing `ReserveRequest.Then` 单事务 seam（S2 在回调通过 `tx.Tx` 写 task/binding/idempotency；失败同事务回滚；replay 不执行回调）；assets `ResourceManager.Resource`（owner 读）与 `PutBytes`（服务端字节入库/结果登记；配额拒无字节/无行，upload_key 幂等）；policysettings 4 个 S2 key（workbench image/video、task timeout/max concurrency）经 `Deps.Keys` 构造期注入；`assembly/contracttest` api-only 假消费者 + import 守卫；W5-6 12 条 P0 回归表（6 已承载 / 5 W5 交付 / **P0-5 报价明确移出 W5-X**）。
- **W5-X 报价收口（PR19，`16273d4`）**：`billing.Quoter` 单入口 `Quote` 覆盖 token/fixed/per_second、image（ImageCount 1..20）、`fixed_request` alias→`fixed`、`PriceCurrency`/`CurrencyRateMicrocredits` 快照回显；`Quote` 带 canonical mode/quantity/unit/currency 快照；真实 SQLite 证明 quote=hold=settle；W5 回归表 P0-5 关闭，S2 生图/按秒不再需要自算价。
- **S2 Batch 2A（PR20，基于 PR19/W5-X）**：`capability/{channeladmin,logicalmodel,protocol,provider,generation}` 五包落地；迁移 `00015–00017` + ownership 12 表；三 store 按 PR18 规范用 `tx.DB/Atomic(tx.Tx)/单参 WrapSQL/sqltext`；`assembly/slice2a_wiring_test.go`（真 Slice1 + 真 SQLite + mock 上游 create/poll）与 `assembly/pg_live_s2a_test.go`（PG17：迁移幂等、12 表、三 store、部分唯一索引、Revisions/Attempts、两处 trigger 回滚）通过；GEN-01/02/03、2.5% 容差、RouteAttempt 防重复派发均有测试。仅 Batch 2A；`task`/`taskadapters`/`modules/workbench`/HTTP/E2E 留 Batch 2B。
- 更细的已接受债务/后置门禁见 `docs/superpowers/plans` 与各 `.superpowers/sdd/slice1-*` 报告（工作区证据）。

## 验证结论与已知边界（诚实版）

- 本分支最终全量（W4 债务收口后，2026-12-16，PG17 VM，head `4c83086`）：本地与 VM `go test ./...`、VM `go test -race ./...`、`go run ./scripts/arch` 0 findings、`go vet ./...`；VM `pg_live` — assembly **15/15**（W4/W5 契约 + admin order audit `TestPG_Live_AdminOrderAuditSameTx` + notify retry `TestPG_Live_NotifyRetry`/`...ConcurrentSameEvent`、ReserveThen、AssetsOwnerReadPutBytes、audit/CAS/rollback、PaidOn 业务日、并发退款等）、policysettings 3/3、assets 1/1，全部 PASS。W5 独立 review PASS；W4 debt closeout 见上。
- 已知后置：真实 `yingce.payment/v1` provider 未接（`disabled` fail-closed）；`storage` 商品下单 fail-closed、实际 storage grant 等 assets additive/expiring grant 端口；`topup_products`/`referral_profiles` seed 未做（待产品目录，R2）；跨域 task/provider Facts 尚未注入（当前 `noEvidence`，自动退款 scan 暂 0 candidates）；自动退款/过期关单/对账/通知重试已由 maintenance 调度，但自动退款仍无 admin audit（system 动作，未定义系统审计规范）；T2.6 的 cookie 名/TTL、白名单上限、验证码窗口、头像裁方、停用 admin 补选等（Sweep 调度已由 W4 maintenance 承担）；assets 真视频转码、远端 8MB head 读端口、`allow_user_s3` 消费；`noReferences` 换真实 RefChecker 仍在 S2/3 集成轮。
- `dev-dashboard.html` 与 `scripts/dev-dashboard-server.mjs` 是本地看板资产，不属于本后端 PR 的交付。

## 文档索引

- [HTTP API 参考](docs/API.md)
- [W5-6 S2 契约回归表](docs/superpowers/plans/2026-12-16-w5-s2-contract-regression.md) · [W5 计划](docs/superpowers/plans/2026-12-16-w5-contracts-plan.md)
- [后端架构与守卫契约](backend/ARCHITECTURE.md)
- [施工纪律 AGENTS](AGENTS.md)
- [整体施工 Map](docs/greenfield/00-overall-construction-map.md)
- [Slice 1 第一分片规范](docs/greenfield/01-slice-day0-and-w1a-spec.md)
- [Slice 2 规范](docs/greenfield/04-slice2-w1bc-spec.md)
- [Slice 4 对齐稿](docs/greenfield/02-slice4-agent-sdk-v2-alignment.md) · [边界裁决](docs/greenfield/03-slice4-boundary-decisions.md)
- [Gen2 架构定稿](docs/greenfield/00-overall-construction-map.md#一已锁定的全局裁决所有分片必须无条件遵守)
