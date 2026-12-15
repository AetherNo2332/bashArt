# Slice 1 W0 施工进度与验收记录（2026-12-15）

**状态：W0 已完成，等待主控 review。W1 未开工（等 review 通过后再展开 W1 详细计划）。**

- 目标：`F:\bashart\backend`
- 起点基线：`F:\bashart\.s1-w0-baseline\backend`（230 文件 + `sha256-manifest.txt`；非 git checkout）
- 账本：`F:\bashart\.superpowers\sdd\slice1-w0\progress.md`
- 全量 diff：`F:\bashart\.superpowers\sdd\slice1-w0\w0-full.diff`（22 文件，199,368 bytes）
- 各 Task 的 brief/report/review：同目录 `task-0{1..4}-*.md`；逐步验收输出：`w0-gate-test.log`/`w0-gate-arch.log`/`w0-gate-vet.log`/`w0-gate-build.log`
- 计划：`docs/superpowers/plans/2026-12-15-slice1-business-backfill-master.md`（W0）
- 变更总览：**22 文件 = 15 MODIFIED + 7 ADDED，0 DELETED；`go.mod` / `go.sum` 未变、无新依赖**

## W0 验收（原计划 Task 0.5 的四条）

- [x] `cd F:\bashart\backend; go test -race -count=1 ./...` → **exit 0：79 ok / 0 FAIL / 0 SKIP / 0 DATA RACE**（`w0-gate-test.log`）
- [x] `go run ./scripts/arch` → **`arch: OK (0 findings, no baseline, no exemptions)`**，G1–G7 全 0（`w0-gate-arch.log`）
- [x] 集成检查可用（用任务 0.3/0.4 的真实 SQLite 测试 + 0.2 的启动测试）：
  - `TestRun_RealSQLiteAppliesMigrationsBeforeServing`（`cmd/server/main_test.go`）：`LoadConfig`（sqlite + temp DSN + Redis addr 仅构造 + `BASHART_BILLING_PROVIDER` 缺省 disabled）→ `applyMigrations` → `BuildSlice1` → 真 `run()` 路径通过到 listen；并回查 ledger/表。
  - `TestAdminSurfaces_AnonymousAndSpoofedRequestsAreForbidden` / `TestAdminSurfaces_NonAdminSessionIsForbidden` / `TestBillingSurfaces_AnonymousRequestsAreRefused`（`assembly/admin_surface_test.go`、`billing_surface_test.go`）：真实 SQLite + 真 identity session → 匿名 `POST /admin/audit`、`GET /admin/settings`、`GET /billing/recon/export` 都 403；`/healthz` 200 由 `TestSlice1_AssemblesWithoutAnyGlobalHost` 断言。
  - 说明：没有另起常驻 server 进程 smoke（需要的真实 Redis 未启）；用真实 SQLite/真 identity 的 HTTP tests 覆盖了同一路由。
- [x] 本文件记录：每步勾选 + 命令 + 输出摘要。
- [x] 另跑了 `go vet ./...` exit 0、`go build ./...` exit 0。

## Task 0.1 `Billing.Provider` 注入 — ✅ 完成，review clean

- [x] `Config.BillingProvider` + env `BASHART_BILLING_PROVIDER`（缺省/空白 → `"disabled"`；`Validate` 要求非空）
- [x] `main.go` 的 `Slice1Deps` 注入 `Billing: assembly.BillingDeps{Provider: cfg.BillingProvider}`
- [x] wiring 负例表加 `no billing provider` → 断言 error 含 `Deps.Provider is required`（原表没有，补上）
- [x] `cmd/server/infra/config_test.go`：`TestLoadConfig_BillingProviderDefaultsToDisabled`、`...FromEnv`、`...WhitespaceFallsBackToDisabled`、`TestConfig_ValidateRequiresBillingProvider`
- 实现人：`w0-t01-impl`；评审 `w0-t01-review`：**Spec ✅ / Quality Approved / Critical 0 / Important 0**；2 minor（真实启动正例留 0.2，已由 0.2 覆盖；Validate 空白 nit）。
- 文件：`cmd/server/infra/config.go`、`cmd/server/main.go`、`cmd/server/infra/config_test.go`(new)、`assembly/slice1_wiring_test.go`

## Task 0.2 migration runner 方言 + 并发幂等 + 启动调用 — ✅ 完成，review clean

- [x] 新增 `migrations.ApplyDialect(ctx, db, dialect)`；保留 `Apply(ctx,db)` 为 SQLite 便捷入口（5 个 store sqlite test 未改）
- [x] PG ledger INSERT rebind 为 `$1,$2,$3`；PG 用 `pg_advisory_xact_lock(hashtext('bashart:schema_migrations'))` + READ COMMITTED + 重读 ledger
- [x] SQLite 每迁移一事务 + ledger 唯一键冲突重读视为已应用 + SQLITE_BUSY/LOCKED 有界重试
- [x] `migrations_test.go` 硬编码 `len(all)==5`/末版 `00005`/`COUNT(*)==5` 全改为 `migrations.All()` 推导
- [x] `cmd/server/main.go` 在 `OpenDatabase` 后、`BuildSlice1` 前调 `applyMigrations(ctx, db, cfg.Database.Driver)`；新增 `cmd/server/main_test.go` 真实临时 SQLite 验证 ledger/表/二次调用
- [x] 新测试：`TestLedgerInsert_RebindsPostgresPlaceholders`、`TestApply_ConcurrentStartsIdempotent`、`TestApplySQLite_RetriesWhileAnotherWriterHoldsTheLock`、`TestApplySQLite_LedgerConflictIsTreatedAsApplied`、`TestApplyDialect_Postgres...`（fake driver）等
- [x] 并发/竞态：`go test -race -count=1 ./...` 全绿；评审复跑 `-count=25`、`-race -count=5` 稳定
- 实现人：`w0-t02-impl`；评审 `w0-t02-review`：**Spec ✅ / Quality Approved / C0 / I0**；minor 5（启动测试只断终点、busy 测试 sleep、sqlite 错误分类靠文案、ARCHITECTURE 旧行、rebind 非字面量感知）均非阻塞。
- **Ruling（已记 ledger）**：G2 cmd 分支漏 `ClassMigrations`，与 ARCHITECTURE “migrations 作为 schema 资产允许被引用”冲突；批准 `ClassCmd` 允许清单 += `ClassMigrations`（不是 baseline/豁免），加 `TestG2_CMDMayImportMigrationsForTheBootStep` 正/负例，并澄清 ARCHITECTURE 文案。只放宽该一条边；capability→modules 等禁令未动。
- 残余风险：真实 PostgreSQL 未连（本机无 PG）；PG 分支是 fake driver/语句级单测，按 brief 留给 CI/本地 PG 复核。
- 文件：`migrations/migrations.go`、`migrations_test.go`、`migrations_postgres_test.go`(new)、`cmd/server/main.go`、`main_test.go`(new)、`scripts/arch/g2_import_graph.go`、`scripts/arch/arch_test.go`、`ARCHITECTURE.md`

## Task 0.3 `/admin/audit` + `/admin/settings` 管理员会话 — ✅ 完成，review clean

- [x] 两 surface 的 `Deps.Authorize` 必填；`New(nil)` 报错；`ServeHTTP` 入口（方法 switch 之前）对所有方法/路径鉴权；失败 → 403 `audit.forbidden` / `policysettings.forbidden`
- [x] policysettings 删除 `X-Actor-Id` 信任；GET 也要 admin；audit POST `entry.ActorUserID = actor` 覆盖 body，`CreatedAt = time.Time{}`（journal 用服务端时钟）
- [x] `assembly/admin_auth.go`：`adminActor(identity)` 取 Bearer 或 session Cookie → `ResolveSession` → 只放 `Role=="admin"` 或 capabilities 含 admin → UserID；nil identity fail-closed
- [x] wiring 两条旧 503 断言改 403（`:271-273`）；旧 handler tests 全部随 Authorize 更新，不删断言；加伪造 `X-Actor-Id` 不生效用例
- [x] 新 `assembly/admin_surface_test.go`：真实 SQLite + `migrations.ApplyDialect` + 真 identity Register 首管理员 → cookie 200/201；匿名、第二注册非 admin、伪造头 403；body actor 被覆盖、body created_at 被忽略
- 实现人：`w0-t03-impl`；评审 `w0-t03-review`：**Spec ✅ / Quality Approved / C0 / I0**；4 minor（死库测试覆盖变窄、未显式测非 GET、Bearer 无效→cookie 未测、session 过期未集成）。
- 文件：`capability/audit/surface/http/handler.go`+`handler_test.go`、`capability/policysettings/surface/http/handler.go`+`handler_test.go`、`assembly/slice1.go`、`assembly/slice1_wiring_test.go`；new `assembly/admin_auth.go`、`admin_auth_test.go`、`admin_surface_test.go`

## Task 0.4 billing HTTP 挂载 + 可信 principal 鉴权 — ✅ 完成，review clean

- [x] `billing/surface/http.Deps` 加 `UserID`、`AdminActor`；`New` 对 nil 报错
- [x] `GET /billing/ledger`：登录必需；query `user_id` 缺省=自己，别人 403（admin 读他人 ledger 也 403，按 brief self-only）；匿名 401
- [x] `POST /billing/orders`：reserve 自用，替别人需 admin；`running|settle|uncertain|resolve|refund` 只 admin；refund/resolve 的 actor 只用 `AdminActor`，忽略 body `actor_user_id`（字段保留兼容但未读）
- [x] export admin（匿名 403）；**`POST /billing/pay/notify` 仍公开**，不调用 UserID/AdminActor
- [x] `BuildSlice1` 构造 billing surface（同一 module）并 `Routes.Handle("/billing/", handler)`；复用 0.3 `adminActor` / `sessionUserID`
- [x] 旧 `billing/.../handler_test.go` 10 个测试名全保留并加强；新增 `TestBillingHTTP_*` 9 个 + 真实 SQLite `assembly/billing_surface_test.go` 5 个（匿名/跨 user/非 admin/admin export/公开 notify）
- 实现人：`w0-t04-impl`；评审 `w0-t04-review`：**Spec ✅ / Quality Approved / C0 / I0**；5 minor（匿名订单 admin action 取 401、坏 body 先解码后鉴权、`-run 'Billing|Admin'` 不选旧 `TestServeHTTP_*` 名字、真 export 只验到 503、`actor_user_id` 保留但未读）。
- 文件：`capability/billing/surface/http/handler.go`+`handler_test.go`、`assembly/slice1.go`、`assembly/slice1_wiring_test.go`、`assembly/admin_surface_test.go`（仅 helper 加 db 字段）；new `assembly/billing_surface_test.go`

## 变更文件清单（相对 baseline，22 文件）

**ADDED (7)**：`assembly/admin_auth.go`、`assembly/admin_auth_test.go`、`assembly/admin_surface_test.go`、`assembly/billing_surface_test.go`、`cmd/server/infra/config_test.go`、`cmd/server/main_test.go`、`migrations/migrations_postgres_test.go`

**MODIFIED (15)**：`ARCHITECTURE.md`、`assembly/slice1.go`、`assembly/slice1_wiring_test.go`、`capability/audit/surface/http/handler.go`、`capability/audit/surface/http/handler_test.go`、`capability/policysettings/surface/http/handler.go`、`capability/policysettings/surface/http/handler_test.go`、`capability/billing/surface/http/handler.go`、`capability/billing/surface/http/handler_test.go`、`cmd/server/infra/config.go`、`cmd/server/main.go`、`migrations/migrations.go`、`migrations/migrations_test.go`、`scripts/arch/g2_import_graph.go`、`scripts/arch/arch_test.go`

## 待主控 review 的入口

1. 全量 diff：`F:\bashart\.superpowers\sdd\slice1-w0\w0-full.diff`（或 `w0-*` 同目录的 4 份 task review）
2. 各 task 评审：`task-01-review.md` … `task-04-review.md`（全部 Spec ✅ / Approved）
3. 运行：`cd F:\bashart\backend; go test -race -count=1 ./...`、`go run ./scripts/arch`
4. **下一刀（W1）未开始**：W1 需先把 roadmap 展开成 `docs/superpowers/plans/2026-12-15-slice1-w1-billing.md` 详细计划，再派子代理。等主控 review 之后才进入 W1。
