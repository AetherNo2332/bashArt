# S2 Batch 2A 施工记录与验收（2026-12-16）

> **范围**：只做 Batch 2A —— `capability/{channeladmin,logicalmodel,protocol,provider,generation}` + 迁移 + `assembly/slice2a_wiring_test.go`。不做 `task` / `taskadapters` / `modules/workbench` / W1 全线 HTTP/E2E（Batch 2B）。
>
> **基线**：`main` `1cad155`（S1 + PR18 SQL plumbing）；本分支 `feat/s2a` 叠在 PR19 `feat/w5x-quote` `9ed3b50` 上（Batch 2A 需要 W5-X 的 quote 契约；PR19 合并后本 PR 可作为纯 2A diff）。

## 1. 来源与当前化适配

旧快照 `F:\bashart\.s2-import\backend`（pre-S1 的完整 S2 参考实现）里 Batch 2A 五包**业务代码与测试自洽**（在旧快照内 `go test ./capability/{channeladmin,logicalmodel,protocol,provider,generation}/...` 全绿）且几乎自包含；因此本批采用“移植五包 + 按当前 S1/PR18 规范适配”，不是从零重写，也不把旧 `.s2-import` 的旧 S1 实现带进来。

| 适配项 | 处理 |
|---|---|
| migration 编号 | 旧 `00006–00008` 已被 S1/W4 占用 → 改名为 `00015_channeladmin.sql`、`00016_logicalmodel.sql`、`00017_generation.sql`；`migrations/ownership.txt` 登记 12 张表（channeladmin 4、logicalmodel 7、generation 1） |
| 三个 S2 store 的 DB/事务形状 | 按 `docs/design/gen2/store-adapter-onboarding-2026-12-16.md` 规范化：`Dialect = sqltext.Dialect`、`Deps.DB/S.db tx.DB`、`sqltext.Rebind` 替代本地 rebind、`s.db.Atomic(ctx, func(txn tx.Tx) error)` 替代 `BeginTx/Commit/Rollback`、单参 `WrapSQL(*sql.DB) tx.DB` 本地 canonical 适配器；SQLite tests 改用 `WrapSQL(db)` |
| channeladmin store | `DeleteChannel` / `DeleteChannelModel` 两处事务改 `Atomic(tx.Tx)`；`exec` 返回 `(int64,error)`；scan helper 用 `tx.Rows` |
| logicalmodel store | `PublishRevision` / `DeleteGroup` / `ReplaceGroupChannels` 三处事务改 `Atomic(tx.Tx)`；`QueryRowContext` 改 `tx.Query` + single-row helper（`Scan` 内关闭 rows，无行 `sql.ErrNoRows`）；新增 SQLite trigger 回滚测试 |
| generation store | 仅缓存表；`Put/Get/Latest` 改 `tx.DB.Exec/Query` + `tx.Rows`；`ON CONFLICT` SQL 保持不变 |
| `assembly/slice2a_wiring_test.go` | 旧快照适配到当前 S1：`slice1.Assets.Module.Status` → `slice1.Assets.Status`；`slice1Deps.SkipPolicySeed=false`（当前 `testDeps` 默认跳过 seed，而 register 需要 default 邮箱策略）；store 构造改 `WrapSQL(db)`；旧 `testDeps` 其余由当前 S1 test helper 提供 |
| 新 PG live | `assembly/pg_live_s2a_test.go`：迁移 00015–00017 两次幂等、12 表、三 store 实际 SQL（部分唯一索引、Revisions、Group/Attempts、缓存 upsert）、`channeladmin.DeleteChannel` 与 `logicalmodel.PublishRevision` 的 PG trigger 回滚 |

没有改 S1 生产契约（除了 PR19 的 W5-X 已在基线）；没有把旧 `.s2-import` 的 billing/identity/assets 旧实现引入当前 main；没有新增 `modules/`。

## 2. 交付清单

- `backend/capability/channeladmin/**`：api（Directory/Admin/CallLogger/Credentials）、channels、pricingtier、calllog、store、surface/http、contracttest、module；`00015_channeladmin.sql`。
- `backend/capability/logicalmodel/**`：api（Directory/Admin/Router/Groups/Attempts）、catalog、routing、group、attempts、store、surface/http、contracttest、module；`00016_logicalmodel.sql`。
- `backend/capability/protocol/**`：api（Adapter/Registry/可选 facet）、manifest、registry、module；纯翻译层，无 DB/凭据/计费。
- `backend/capability/provider/**`：api + text/image/video/audio 内置与 manifest 适配器 + transport（注入中性 Fetch）；无全局注册表。
- `backend/capability/generation/**`：api（GEN-01/02/03、Engine）、operation、reference、submission、polling、store、module；`00017_generation.sql`。
- `backend/assembly/slice2a_wiring_test.go`、`backend/assembly/pg_live_s2a_test.go`。

## 3. Batch 2A 验收对照

| 门禁 | 结果 / 证据 |
|---|---|
| `go run ./scripts/arch` G1–G7 0 findings（含 5 新包 isolated build/race） | **PASS**：`arch: OK (0 findings, no baseline, no exemptions)`；G7 对 5 个新 capability 与内部子包逐个 isolated build/race |
| 5 包 `go test ./capability/<pkg>/... -count=1` / `-race` | **PASS**：原移植测试（channeladmin 13 个顶层测试、logicalmodel 15、protocol 8、provider 13、generation 15）+ store 规范化新增 trigger 回滚测试；本地与 VM 均跑 |
| `api/contracttest.Run` + 装配联动 | **PASS**：`TestSlice2A_ContractSuites`（channeladmin/logicalmodel/protocol/provider/generation 各自 contracttest）与 `TestSlice2A_EndToEndWiringWithSlice1`（真 Slice1 + 真 SQLite + mock 上游 create/poll 闭环） |
| 迁移 SQLite + 真 PG | **PASS**：SQLite：5 包全部 store 实库测试经真实 `migrations.Apply`（17 个迁移）；VM PG17：`TestPG_Live_S2AStores` → `PG_LIVE_S2A_OK migrations=17 tables=12 ...`，迁移二次应用幂等、真实部分唯一索引、Revisions/Attempts、两处 trigger 回滚 |
| GEN-01 首尾帧/参考角色感知 | **PASS**：`TestDeriveVideoOperation_RoleAwareTable` / `_DisallowedAndEmptyProfileFailClosed`；GEN-02/03：`TestParseTaskReferences_*`、`TestNormalizeReferenceRole_KeepsUnknownRolesTrimmed` |
| 2.5% 分辨率容差 / fail-closed | **PASS**：`TestFreeze_ResolutionDriftOverTwoPointFivePercentFailsClosed`、`TestFreeze_NeverFailsOpen`、`TestFreeze_ResolvesResolutionWithinToleranceAndCopies` |
| RouteAttempt 防重复派发 | **PASS**：`TestAdvance_OnlyLegalTransitionsAndAcceptedNeedsProviderID`、`TestRecover_StaleWorkerUncertaintyRule`、`TestStore_PartialUniqueIndexesAndAttemptReplay` + PG live stale `UpdateAttempt`（`ErrConflict`+`ErrRouteDispatchUncertain`） |
| 管理写审计 | 旧 2A code 通过注入 `audit` sink（`slice2AAuditSink` 适配当前 `audit.api.Recorder`）；`TestSlice2A_EndToEndWiringWithSlice1` 验证 `channel.create` 落到 Slice1 audit ledger；各 surface 测试验证未认证/未授权在写前拒绝 |

## 4. 不在本批（Batch 2B 前提）

- `capability/task`、`capability/taskadapters`、`modules/workbench`、`00018+` task/workbench 迁移、`assembly/workbench.go`、`cmd/server` 全线 HTTP、进程内 E2E。
- P1-3 worker claim grant 形状仍待 S2 worker 接入设计；W5 的 control grant / reserve Then / PutBytes / policysettings keys / audit AppendTx 均已就绪。
- S2 接入 adapter 事项（big.Int→S2 数字、target owner/epoch resolver + `Deps.Scopes`、task store `tx.Tx`、replay `wrote`+fingerprint、PutBytes 结果登记、audit.AppendTx）在 Batch 2B 的 task/workbench 代码里完成。

## 5. 验证命令与证据

```text
cd F:\bashart-s2a\backend
go run ./scripts/arch
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
go test -tags pg_live -p 1 ./assembly -run '^TestPG_Live_S2AStores$' -count=1 -v   # VM PG17
```

证据目录：`F:\bashart\.superpowers\sdd\s2a\`（`baseline-full.log`、`local-full.log`、`local-arch.log`、`pg-live.log`、`vm-final.log`、channel/generation 与 logicalmodel 的 store 报告）。
