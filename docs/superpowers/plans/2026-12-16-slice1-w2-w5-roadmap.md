# Slice 1 W2–W5 Roadmap — W3 closeout → W4 governance/runtime → W5 S1→S2 contracts

- **Status**: **S1 merged + W5-X closed + S2 Batch 2A implemented (PR20)** — main `1cad155`；W5-X `16273d4`（PR19）；S2A `feat/s2a` 五包 + 00015–00017 + wiring/PG live；Batch 2B not started
- **Date**: 2026-12-16
- **PRD（需求真源）**: [2026-12-16-slice1-w2-w5-prd.md](./2026-12-16-slice1-w2-w5-prd.md)（`fea22a3`）
- **Master plan / 既有契约**: [2026-12-15-slice1-business-backfill-master.md](./2026-12-15-slice1-business-backfill-master.md)、[docs/API.md](../../API.md)、[backend/ARCHITECTURE.md](../../../backend/ARCHITECTURE.md)、[AGENTS.md](../../../AGENTS.md)
- **业务依据**: `docs/legacy-s1-2/`（只读业务底账；不把旧实现细节写回规范）
- **当前集成基线**: PR17 draft `feat/slice1-w1-billing-backfill` 当前 head `41a749c`（base `main` `faeea51`）。W1/W3/W4 已完成并通过 F1/F2；W2 accepted debts；W5 待开。
- **Dashboard**: 每个阶段开始/切换/验收时更新本会话 `.superpowers/dashboard/<session-id>.json`；只写自己的文件。

> 本文件是 task-level 执行计划，不是新 PRD。需求争议以 PRD / `docs/greenfield` 为准；若实现发现需要改变需求，先更新 PRD 并让用户确认，不静默改口。

---

## 1. 已锁定边界（执行时直接引用，不再讨论）

1. **范围**：W2 不重开（T2.6 等已接受债务继续后置）；W3 只做 **T3.5 assets HTTP** 与少量装配清理；W4 = policysettings / audit / maintenance / 配置种子；W5 = S1→S2 契约（不改 S2 域代码）。
2. **不做**：不实现/合入 S2 业务域；不恢复 `creationplatform` / ecommerce / shortplay / `Host` / gorm / gin / 进程内 map；不直接复制 legacy-main 的实现或其旧常量到新规范（PRD 已 pass 的 `docs/legacy-s1-2` 是需求来源）；W1 的已锁结算/退款/幂等语义不改。
3. **预算**：优先扩已有 DTO/接口；W5 不新增 `OrderReader` / `ResourceReader` / `ControlGrant` / `ControlTarget` 之类的顶层名字或第 13 个 interface；超预算必须同变更等量删除并 `arch` 0 findings。capability 继续严格 G1–G7（PR15 分层）。
4. **数据库**：SQLite + PostgreSQL 都是支持目标。SQL/store/迁移/事务/并发变更：真实 PG17 `pg_live` 必须过，SQLite 测试同时保留。**只过 SQLite / pgFake 不算 PG 验收**。
5. **命名**：代码/测试文件名、测试函数名、类型/helper 名不带 `W0–W5`；波次只存在 plan/report/commit/PR 文本。
6. **评审节奏**：W4 一次独立 review、W5 一次独立 review；W3 closeout 由 lead 验证后并入 W4 的 review 范围（不单开 review loop）。fix round 只处理阻塞项，minor 记债。
7. **评审/验收证据**：每个 task 在本文勾选并写命令+关键输出；看板同步 `updated_at`/`phase`/`tasks`/`gates`。失败连续 3 次停手报告。
8. **timebox**：Phase 0 ≤ 4h；Phase 1（W4）≤ 8h；Phase 2（W5）≤ 8h。到时未完成就汇报当前状态、缩范围或请用户重新授权，不在同批上无限延长。

---

## 2. 基线与状态

| wave | 已交付（在 PR17 基线） | 本 roadmap 的剩余 |
|---|---|---|
| W0 | 可启动、管理面鉴权、启动迁移、audit/policysettings 基础 | — |
| W1 | billing A–F、原子 ledger、整笔退/Restore、支付/对账、D3、钱包 HTTP；本地+VM full/race+PG live；review 后修复轮 | — |
| W2 | T2.1–T2.5 + SMTP/RegistrationGate/OIDC 集成；已评审 | 不开发；T2.6/低优先旧债务已接受。**W2 标 done (accepted debts)** |
| W3 | T3.1/T3.2/T3.3/T3.4 主体/T3.6 主体（配额账、catalog、bounded probe、offload、引用删除） | **T3.5 assets HTTP**（W3-C1）；少量装配清理（W3-C2）；`noReferences` 真 RefChecker/转码等仍后置 |
| W4 | 未开工 | W4-0 … W4-5（见 §4） |
| W5 | 未开工 | W5-1 … W5-6（见 §5） |

**当前 full-run 状态**：W1 final（2026-12-16）本地 `go test ./...` PASS；VM PG17 全量 `go test ./...` + `go test -race ./...` PASS；VM `pg_live` 6 assembly + assets store PASS；arch 0；vet 0。**下一次 full run 是 F1（W3 closeout 合入后）**，不是现在。

---

## 3. 并行调度（Lane / Phase / 写域）

### 3.1 分支与 worktree

- PR17 的分支 `feat/slice1-w1-billing-backfill`（`3e6fd3b`）是**集成基线**，不先合 main。
- 每个 lane 从集成基线切短分支/独立 worktree；完成后由 lead 顺序合并回 PR17 分支（或同基线新 integration branch 后更新 PR17 head）。**不要并行改同一分支**。
- 命名：`lane/w3-assets-http`、`lane/w4-plan`、`lane/w4-settings-audit`、`lane/w4-runtime`、`lane/w5-billing-grant`、`lane/w5-assets-settings`。
- 共享文件（`assembly/slice1.go`、`cmd/server/main.go` 的最终装配、`docs/API.md`/`README.md`/`AGENTS.md`、迁移编号、`backend/scripts/arch/**`）只在对应 phase 有**一个 writer**；无 owner 的 lane 不碰。
- 工作目录现状：lead 在 `F:\bashart`（main；不 push 本地 main）；PR17 worktree `F:\bashart-w1-pr` 只用于上一轮交付，不对它直接继续改；新 lane 用新 worktree。

### 3.2 Phase 表

| Phase | Lane | Tasks | 主写域 | Start 条件 | 结束 / Gate |
|---|---|---|---|---|---|
| **P0 – 现在** | `lane/w3-assets-http` | W3-C1, W3-C2 | `backend/capability/assets/**`；`backend/assembly/slice1.go` 的 assets 挂载段（P0 单写者） | PRD pass（现在） | W3 closeout 合并 → **F1** |
| **P0 – 现在（并行）** | `lane/w4-plan` | W4-0 | 仅 `docs/superpowers/plans/**`（只读审计 + 计划；不改代码） | PRD pass | W4-0 书面 tx 决策；并入 W4 开工 |
| **P1 – F1 后** | `lane/w4-settings-audit` | W4-1, W4-2（+ seed 定义） | `capability/policysettings/**`, `capability/audit/**`；业务域的 audit hook（仅必要行） | F1 绿 + W4-0 | W4 集成 → **F2** |
| **P1 – F1 后（并行）** | `lane/w4-runtime` | W4-3（+ W4-4 的 config/timezone 部分） | `assembly/maintenance.go`（新），`cmd/server/**`，必要的 maintenance helper | F1 绿 + W4-0 | W4 集成 → **F2** |
| **P1 – 集成** | lead | W4-4 seed/config 收口、W4-5、W4 review | `assembly/slice1.go`, `cmd/server` 最终装配、docs | W4-1/2/3 合入 | **F2** + W4 review |
| **P2 – F2 后** | `lane/w5-billing-grant` | W5-1, W5-2, W5-3 | `capability/billing/**`、`capability/identity/**`、`capability/audit/**`（W4 已定 tx 形状） | F2 绿 | W5 集成 → **F3** |
| **P2 – F2 后（并行）** | `lane/w5-assets-settings` | W5-4, W5-5 | `capability/assets/**`、`capability/policysettings/**` | F2 绿 | W5 集成 → **F3** |
| **P2 – 集成** | lead + regression lane（可并入 lead） | W5-6、W5 review | 测试/文档；`assembly/slice1.go`；`docs/API.md` 更新 | W5-1..5 可编译合入 | **F3** + PR17 ready / user review |

**并行上限**：P0 两个（1 code + 1 doc），P1 两个 code lane + lead integration，P2 两个 code lane + lead verification；不再多开。P0 的 `w4-plan` 不做源码改动；P1 的 runtime 不碰 policysettings/audit；settings-audit 不碰 maintenance/cmd。W3-C1 完成前，W4 code lane 不启动（避免 assembly 双写）。

### 3.3 依赖图

```text
NOW ── W3-C1 ── W3-C2 ── F1 ──┬── W4-1 ─┐
  └──── W4-0 (docs, parallel) └── W4-2 ─┼─ W4-4/5 (lead) ── F2 ──┬── W5-1..3 ─┐
                                  W4-3 ─┘                          └── W5-4..5 ─┼─ W5-6 ── F3
                                                                                 └─ W5 review
```

- W4-0（tx 形状 + audit/policysettings API 预算 + job 表 + 精确写域）先落盘中；它是 W4-1/2/3 的前置。
- W5-3 事务 seam 和 W5-2 control Grant 没有 W4-0/2 的 tx/audit 形状不得开工；W5 必须整体在 F2 后。
- W3-C2 是装配清理/tests，不是新功能；不阻塞 W3-C1 的 core 验收。

---

## 4. Task 展开 — Phase 0 / W3 closeout

### W3-C1 — assets HTTP surface（T3.5）

- **Status**: **DONE 2026-12-16** — `5fccd52`（lane `lane/w3-assets-http`，已 ff 合入 PR17 分支）。新增 `capability/assets/surface/http/handler.go`（caller + admin 路由）、guard DELETE 豁免、`Module.DecodeReadToken`；assembly 真实 mux 测试 `TestAssetsHTTP_*` + `TestSlice1_AssetsWriteUnauthenticated`。
- **Owner / lane**: `lane/w3-assets-http`
- **Depends**: none（现在可做）
- **Write scope**: `backend/capability/assets/**`（新 HTTP handler + tests），`backend/assembly/slice1.go` 的 assets 挂载段（本 phase 唯一 writer），必要时 assets 相关的 assembly 测试；不改 `api` 预算之外的新顶层类型。
- **Work**:
  1. 复用既有 assets `api`（`AssetCatalog`/`ResourceManager`/quota/probe/offload 端口），新增 HTTP surface：upload reserve/start、chunk、complete/register、delete、resolve（`?d=` token 解码端点）、catalog 写读与 pin/versions（按已存在的 assets API 能力做投影）。
  2. Auth-first：匿名 401；owner/管理员规则在 capability/HTTP 边界一致；所有错误用既有分类映射。
  3. upload/session 走已有 DB reservation/quota 语义，不引进程内 map；分片/超时/大小/并发上限使用新仓既有合同值（W3 已验证，不从 legacy 回抄）。
  4. DELETE 必须绕过只读 write guard（超容后仍可删除）；超配额 upload 一律无资源行、无 `used_bytes` 增量。
  5. 图片/视频 probe/offload/catalog endpoints 仅做已有规则的外露；不做真视频转码、不做远端 8MB head 读端口（后置）。
- **Acceptance**:
  - real SQLite + HTTP handler tests：`TestAssetsHTTP_RequiresAuth`、`TestAssetsHTTP_OwnerScoped`、`TestAssetsHTTP_UploadOverQuotaWritesNothing`、`TestAssetsHTTP_DeleteAllowedWhenOverLimit`、`TestAssetsHTTP_ChunkComplete`、`TestAssetsHTTP_ResolveDecodes`、`TestAssetsHTTP_CatalogOwnerScoped`（名字可微调，必须逐项有）。
  - 组合根 integration test：`assembly.BuildSlice1` 真实 mux 下 401/owner/delete/resolve 至少各一条；旧 `TestSlice1_AssetsWriteUnauthenticated` 的 401 仍成立，GET 非 API 路径不再被错误地 404 或误挡。
  - 若引入 SQL/新表：VM `pg_live` 必须覆盖并过。
  - `go test ./capability/assets/... ./assembly/... -count=1` PASS；`gofmt`/`go vet` 干净；`go run ./scripts/arch` 0 findings；`docs/API.md` 由 lead 更新（lane 给 endpoint 清单）。
- **Timebox**: 4h。到时只合并可运行部分，余项写明未完成。

### W3-C2 — W3 closeout cleanup

- **Status**: **DONE 2026-12-16** — 同 `5fccd52`：删除 `UserStorageSetting`/`userStorageLookup`/`assets2` 包装，`Slice1.Assets` 改为 `*assets.Module`；`noReferences` 真 RefChecker 仍按 PRD 后置债务。
- **Owner / lane**: `lane/w3-assets-http`（或 lead after W3-C1）
- **Depends**: W3-C1
- **Write scope**: `backend/assembly/**`（清理死字段/接线），assets tests 的补口；不扩大 W3 功能。
- **Work**: 清理 `UserStorageSetting` / `userStorageLookup` 等无消费路径的装配字段（确认引用为 0 再删）；核对 `noReferences`/RefChecker 的当前债务标明后置；检查 W3 的 fake granted 旧用例已按有限 grant 修正；写 W3 debt 清单（真实转码、远端 8MB head、`allow_user_s3` 消费、`UserStorageSetting` 清理等）。
- **Acceptance**: `go test ./capability/assets/... ./assembly/...` PASS；arch 0；无死字段引用；PRD/README 中的 out-of-scope 不出现“已实现”的假声明。
- **Timebox**: 1h（可与 W3-C1 收尾一起）。

### F1 — W3 closeout full gate（下一 full-run 检查点）

- **When**: W3-C1 与 W3-C2 合入 PR17 基线之后；W4 code lanes 启动之前。
- **Run**:
  1. `cd backend; go test ./... -count=1`
  2. `go run ./scripts/arch`
  3. `go vet ./...`（至少改动的 capability/assembly 包 + 全量 vet）
  4. 涉及 SQL/迁移的变更：VM 上传当前提交版并跑 `go test -tags pg_live -p 1 ./capability/assets/store -run '^TestPG_Live' -count=1 -v`（以及任何新增 assets pg_live 测试，例如 `./assembly`）。
  5. 写证据摘要：命令、PASS 输出、commit、未解决 debts。
- **Pass**: 0 fail / 0 findings / 新 SQL 的 pg_live 全 PASS；失败则本轮不进入 W4。
- **Update**: dashboard `phase`/`gates`/`updated_at`；roadmap 勾选。
- **F1 result (2026-12-16, commit `23f4b80`)**: 本地 `go test ./... -count=1` PASS、`arch` 0 findings、`vet` exit 0；VM 全量 PASS、assets `TestPG_Live_Assets` PASS、assembly `TestPG_Live` smoke PASS。日志 `.superpowers/sdd/slice1-w3/f1-local.log` / `f1-vm.log`。→ W4 code lanes can start.

---

## 5. Task 展开 — Phase 1 / W4 governance + runtime

> **W4 开工前必须由 W4-0 给出**：neutral tx 形状（不把 `*sql.Tx` 放 `api`）、audit/policysettings 的现有导出预算量测、精确 job 表与写域；否则不写 W4-1。
>
> **W4 implementation complete（2026-12-16）**：lanes `lane/w4-runtime` `0c3f245` + `lane/w4-settings-audit` `a0ce26d` merged; lead integration `234c480`; PG harness/test-only fixes `c01dab9`, `b9e202d`; stable-key fail-closed `41a749c`; docs `47339b3`; review follow-ups `5705c13`. F2 local full/race+arch+vet and VM full/race + **assembly 10/10, policysettings store 3/3, assets 1/1 `pg_live`** PASS. Independent W4 review: **PASS, 0 Critical**; its two Important items were closed by `5705c13` (real SQLite assembly audit positive+trigger rollback test, stale API wording) and the wave-labeled test file was renamed. Lead additions beyond the lane reports: `Slice1Deps.SkipPolicySeed` (test-only zeroDB wiring opt-out; production seeds by default), `SeedDefaults` call in BuildSlice1, `EmailAllowed` missing/invalid fail-closed, `BillingDeps.Location` + PaidOn business-day, startup stable-key gate. Known deviations/decisions remain W4 plan §9 (notify retry defer, seed products defer, 5 hooks, AUDIT-1, etc.).

### W4-0 — W4 详细计划 + tx 形状拍板（P0 并行，仅 docs）

- **Status**: **DONE 2026-12-16**（`w4-plan`）。产出 [2026-12-16-w4-governance-runtime-plan.md](./2026-12-16-w4-governance-runtime-plan.md)（D1-5 + 16 子任务 + lead decisions 在 plan §9）；不 commit 由 lead 收口。D1 推荐 `foundation/tx` Option B；D2 audit 11/2、policysettings 20/2、billing 40/12、identity 40/12、assets 38/12；D3 9 job（8 可调度，notify retry blocked）；D4 7 目录项；D5 5 hook。
- **Owner / lane**: `lane/w4-plan`（可由 lead 兼）
- **Depends**: none；但 W4-1/2/3 等它
- **Write scope**: `docs/superpowers/plans/2026-12-16-w4-governance-runtime-plan.md`（新）与本 roadmap 的 W4 勾选区；**不改代码**。
- **Work**:
  1. 量测 `audit/api`、`policysettings/api` 的导出预算，决定可加方法/字段而无需新顶层类型；把具体方案写进 W4 plan（包括是否加 audit `Writer`、`Recorder.AppendTx`、field names；若必须新增类型，列等量删除）。
  2. 选并写出一个 **neutral tx**：业务域怎么拿 audit writer？谁构造、哪个包实现、失败如何回滚、SQLite/PG 如何复用同一 store；如果不做同事务，明确“追加后置+requestID 补偿”的失败与恢复测试。
  3. 固定 maintenance job 表（name / interval / lease / timeout / first-run）与所有依赖的现有 capability method；固定 `policysettings` 构造期 key 定义表（keys/type/validator/default）与 audit 字段/summary 脱敏规范。
  4. 写出 W4-1..5 的精确文件写域、验收测试名、owner。对照 PRD Testing Decisions，不新增未列范围。
- **Acceptance**: plan 文件落地并列出 D1（tx）、D2（budget）、D3（job 表）、D4（key 表）、D5（审计覆盖清单）；lead + user 可读；没有模糊的“先写再说”。
- **Timebox**: 2h。

### W4-1 — policysettings validation + revision CAS + key catalog

- **Owner / lane**: `lane/w4-settings-audit`
- **Depends**: W4-0
- **Write scope**: `backend/capability/policysettings/**`（api 仅现有预算内的字段/方法；store/module/tests）；不碰 audit/maintenance。
- **Work**: 构造期不可变 key 定义（key + validator + default）；Set 严格类型/值域校验；`revision/CAS` 并发冲突分类错误；缺失 key/非法值消费方 fail-closed（`Get` 语义按现有接口保留，可加明确 optional）；已有 keys 全进目录：`auto_refund_enabled`、`email_domain_whitelist`、`allow_user_s3`、`sms_email_registration`、`workbench.enabled` 及 storage 前缀；validate/Set 的审计挂点按 W4-0 shape。
- **Acceptance**: `TestSet_RejectsWrongType`、`TestSet_ConcurrentRevisionConflict`、`TestSettings_CustomKeyDefinitionAccepted`（与 PRD 名称一致；可按 W4-0 调整但需映射）、真 SQLite；有 SQL/事务/并发则 VM PG live（若在 W4 job 中无新 SQL 也至少 assembly 真 PG smoke）；arch 0；不破坏 W2/W3 对 settings 的当前读取。
- **Timebox**: 3h。

### W4-2 — audit writer / coverage / redaction

- **Owner / lane**: `lane/w4-settings-audit`
- **Depends**: W4-0（tx shape）
- **Write scope**: `backend/capability/audit/**`；`capability/billing/**`, `capability/assets/**`, `capability/identity/**` 的 audit hook 最小行；`assembly` 注入由 lead 合并；不改其它业务规则。`policysettings` hook 由 W4-1 在自己的写域接。
- **Work**:
  1. 按 W4-0 实现业务写可用的 audit Writer/Tx 路径（若 W4-0 选追加后置，则实现补偿路径+测试）；失败则业务事务 rollback，或记录可重试的补偿（按决策）。
  2. 覆盖：billing AdminGrant / AdminResolve / CreateRedeemBatch；policysettings.Set；assets DeleteResources；identity 管理动作（实际有的）；保留 action/target/summary 现有形状兼容。
  3. `Reason/RequestID/TraceID` 字段（若需迁移列，走 W4-0 分配的 migration 编号并在 ownership 登记）；summary 500 rune 截断；`redact.Scrub` 覆盖 session_token/token/secret/api key；不记 raw sensitive body。
  4. 失败路径：非 admin 403 不写；事务回滚无审计；成功写恰好一次。
- **Acceptance**: `TestAdminGrant_WritesAuditInSameTx`、`TestPolicysettingsSet_WritesAudit`、`TestAuditRedactsSessionToken`、`TestAuditSummary500RunesTruncate` 及至少一条 rollback/no-ghost 测试；真实 SQLite；PG live 对 tx/audit 插入与 rollback；arch 0；旧 audit 测试不退化。
- **Timebox**: 4h（可与 W4-1 合计 4h lane timebox；若超出按 W4 计划缩）。

### W4-3 — maintenance runtime + job 调度

- **Owner / lane**: `lane/w4-runtime`
- **Depends**: W4-0；F1 已完成
- **Write scope**: `backend/assembly/maintenance.go`（新）；`backend/cmd/server/**` 的启动/停止；必要时各 capability 已公开的 maintenance helper 的调用封装（不在本 lane 写 capability 业务实现，缺 helper 回报 lead）。`assembly/slice1.go` 由 lead。
- **Work**:
  1. `MaintenanceRuntime.RunOnce/Run`（或 W4-0 定名），每 job 独立 lease/timeout/backoff；`ctx` cancel 干净退出；单 job 失败不影响其余，不热循环；描述每 job 的频率/lease/超时/首跑。
  2. 在 `main` 启动 `Maintenance.Run(ctx)`（构造/关闭顺序明确），优雅 shutdown；lease 走现有 store/Redis 能力，不造进程内锁。
  3. job 覆盖：identity Sweep (90d/1h)、assets RetryDeletions (15s)、DrainOffloads (30s)、BackfillProbe (启动+周期)、billing Patrol (15m，只统计/告警)、ScanRefunds、CloseExpiredOrders、Reconcile、payment notify retry 15s×20（W1-D 已有 helper/字段必须被真实调度；若 W1 helper 无法从 public 门面调用，在 W4-0 list 并补最小 re-export，不造假调度）。
  4. 明确哪些 job 依赖尚不存在的外部 Facts/配置并用 fail-closed 行为；不要写“已实现”而无调用。
- **Acceptance**: `TestMaintenanceRuntime_RunOnceContinuesAfterFailure`、`TestMaintenanceRuntime_StopOnContextCancel`、`TestMaintenanceRuntime_LeaseExclusion`（或等价）；至少一个 integration test 证明 `main`/graph 构建后会触发 job；由 W4-0 列的 job tests；`go test ./...` + `-race` 在 F2 覆盖；arch 0。
- **Timebox**: 4h。

### W4-4 — config / timezone / stable keys / seeds

- **Owner**: lead（config/timezone 由 runtime lane 准备，seeds 由 settings-audit lane 准备；若需改同一文件由 lead 合）
- **Depends**: W4-1/W4-2/W4-3；F1
- **Write scope**: `backend/cmd/server/**`（配置读取）、`backend/assembly/slice1.go`（注入）、`capability/policysettings/**`（seed 定义）、相关 tests；新迁移若需要由 W4-0 指定编号。
- **Work**: `BASHART_TIMEZONE` 注入用于日界/对账的 clock；15m/40m 等阈值配置入口；`BASHART_GRANT_KEYS`/`BASHART_DESCRIPTOR_KEY` 缺失 fail-closed（不允许每进程随机）；`policysettings` 默认、`topup_products`、`referral_profiles` 种子幂等且不覆盖管理员改值；W4-0 选的 `Version` 广播若无人消费则删误导线或接订阅者。
- **Acceptance**: `TestServer_RejectsMissingStableKeysInProd`、`TestThresholdsFromConfig`、`TestSeedProducts`、时区日界回归、seed 重复 run 不重复/不覆盖；PG live 若有 SQL。 
- **Timebox**: 3h。

### W4-5 — W4 integration + independent review + F2

- **Owner**: lead
- **Depends**: W4-1..4
- **Work**: 合并 lane；修 assembly 注入/写域冲突；更新 `docs/API.md`/README 中 settings/audit/maintenance 的可公开部分；triggers independent W4 review（一次，读 diff + plan + tests）；只修阻塞项；跑 F2；更新看板。
- **F2 gate**:
  - 本地：`go test ./... -count=1`、`go vet ./...`、`go run ./scripts/arch`、相关 `-race` 包（W4 涉及至少 audit/policysettings/billing）。
  - VM：上传当前 commit → `go test ./...`、`go test -race ./...`、全部 `pg_live`（assembly 现有及新增 + assets store）、W4 退出测试。
  - 证据：audit 行出现、非 admin 403、settings 错类型拒/CAS、maintenance 启动并至少各 job 一次。
  - 任何 fail 不进入 W5。
- **Timebox**: 2h + gate run。

---

## 6. Task 展开 — Phase 2 / W5 contracts

> W5 不实现 S2 域，不改 S2 代码；所有契约以 **只 import `…/api` 的 fake consumer 编译测试** 验收。具体接口方法名以 W5-0/W4-0 的预算表为准。

### W5-1 — billing read model 补齐（S2 snapshot）

- **Owner / lane**: `lane/w5-billing-grant`
- **Depends**: F2；W4
- **Write scope**: `backend/capability/billing/**`；测试。
- **Work**: 核对已有 `OrderManager.Order(ctx,id)` 能表达 `Billing{Status, Amount, Charged, Refunded}`、`ChargeLimit`、`UncertainReason`、`ApplyRetryCap` 可读/可调结果、usage/price snapshot；缺字段只给已有 DTO 加字段或已有 interface 加方法（不加新顶层类型）。契约层不暴露内部实体。
- **Acceptance**: `TestFakeConsumer_TaskSnapshotBilling`（只 import billing api 的测试），覆盖 charged/refunded/uncertain/应用 retry cap；W1 原测试全绿。
- **Timebox**: 2h。

### W5-2 — Control Grant（target+epoch, 24h）

- **Owner / lane**: `lane/w5-billing-grant`
- **Depends**: F2；W4
- **Write scope**: `backend/capability/identity/**` 的 grant DTO/接口 + 实现（或既有授权能力中负责 grant 的包），`assembly` 注入由 lead 合；tests。
- **Work**: 复用已有 `Grant/Claims` 和已有授权接口；增加 target `{Kind,ID,OwnerUserID,Epoch}`；TTL 默认 24h；capability 仅 `read|write`；owner 只允许 owner（无跨 owner）；subject/owner/target/epoch/capability 全绑定；验证过期、错误 target、epoch 不符、撤销；**与 5–10m worker claim grant 分离**。明确由谁签发（消费方 authorizer/assembly 装配）与撤销入口。
- **Acceptance**: `TestFakeConsumer_ControlGrantBoundToTargetEpoch` 覆盖正例 + 跨 target/epoch/过期/错误 capability/owner 负例；真实 SQLite 存储 round-trip；若涉及 SQL/事务则 VM PG live；arch 0。
- **Timebox**: 4h。

### W5-3 — neutral tx seam（task Reserve + audit 同事务）

- **Owner / lane**: `lane/w5-billing-grant`
- **Depends**: F2；W4-0/W4-2 的 tx 形状
- **Write scope**: `backend/capability/billing/**`, audit 相关四域接口，`assembly` 由 lead；tests。
- **Work**: 按 W4 neutral tx 形状给 billing 提供“加入调用方事务的 Reserve（或等价操作）”；让 S2 能在同一事务写 task + binding + idempotency + Reserve；audit Writer 用同一形状（复用 W4 已成）；错误/回滚测试覆盖（Reserve 失败不留 task，task 失败不冻费）；不把 `*sql.Tx` 放进 `api`。
- **Acceptance**: `TestFakeConsumer_ReserveJoinsCallerTransaction`、`TestFakeConsumer_AuditJoinsBusinessTx`；真实 SQLite 事务测试 + VM PG17 trigger 注入回滚；原有非 tx Reserve 路径不退化。
- **Timebox**: 4h。

### W5-4 — assets owner-aware read + result registration/recovery

- **Owner / lane**: `lane/w5-assets-settings`
- **Depends**: F2；W4
- **Write scope**: `backend/capability/assets/**`；测试。
- **Work**: 在已有 `ResourceManager`/`AssetCatalog` 加 owner-读 resource（kind/ready 校验）与 result 登记/媒体恢复入口；S2 不直接 `objects.Put`、不读 assets 表；复用现有 quota/commit/budget 规则；不新增 `ResourceReader` 顶层 interface。
- **Acceptance**: `TestFakeConsumer_TaskRegistersResultThroughAssets` 覆盖 owner 错/kind 错/未 ready/超配额拒绝；成功登记后配额/引用可见；真实 SQLite；VM PG live（如新 SQL）；原 W3 tests 全绿。
- **Timebox**: 3h。

### W5-5 — S2 settings key catalog

- **Owner / lane**: `lane/w5-assets-settings`
- **Depends**: F2；W4-1
- **Write scope**: `backend/capability/policysettings/**`、`assembly` 由 lead；tests。
- **Work**: 使用 W4 构造期 key 定义表为 S2 提供/文档化 key：workbench image/video、任务超时/并发等；S2 在 assembly 构造期传入；开关读失败 fail-closed；不新增全局注册表。
- **Acceptance**: `TestFakeConsumer_WorkbenchSwitchAccepted`；缺 key/错类型/关闭时行为；原 W4 测试不退化。
- **Timebox**: 1.5h。

### W5-6 — contract regression matrix + fake consumers + W5 review + F3

- **Owner**: lead（可配 verifier）
- **Depends**: W5-1..5 能编译后
- **Write scope**: `docs/`（`s2-contracts` 回归表/API/README）、`backend/assembly` 或相关 `contracttest` 的 fake consumer tests、计划勾选区；不改 S2 域代码。
- **Work**:
  1. 对 `s2-contracts.md` 12 条 P0 逐条列出：状态（已承载/明确移出）、api 坐标、fake consumer 测试名；每条给出可执行检查（非“无 blocker”主观结论）。若移出须写原因。
  2. W5 independent review（一次）只审 diff+PRD+contract 表；阻塞项只修阻塞。
  3. 更新 `docs/API.md` 中新增的 public contract；README 状态。
  4. F3 full gate（同 F2 + W5 fake consumer suite + 12 P0 表人工核对）；未通过不把 PR17 转 ready。
- **F3 gate**:
  - 本地 + VM：`go test ./...`、VM `go test -race ./...`、`go vet`、`arch` 0。
  - VM 全 `pg_live`：assembly（现 6 + W4/W5 新增）、assets store；任何 W5 SQL txn/control grant 新测试。
  - `go test ./assembly -run 'TestFakeConsumer' -v`（或 W5-6 指定包）全 PASS；12 P0 每条有测试坐标。
  - 证据写入 dashboard gates + PR body/README。
- **Timebox**: 3h + gate run。

---

## 7. Full-run Gate 总表

| Gate | 时点 | 本地 | VM | 通过标准 |
|---|---|---|---|---|
| **F1** | W3-C1/C2 合入 PR17，W4 开工前 | `go test ./... -count=1`; `arch`; `vet` | 仅涉及 SQL 的 assets `pg_live`（如无新 SQL 可仅做 smoke；有 SQL 必跑） | full PASS, arch 0, 新 pg_live PASS |
| **F2** | W4 全部合入，W5 开工前 | `go test ./...`, `arch`, `vet`, 相关 `-race` | `go test ./...`; `go test -race ./...`; 全 `pg_live`；W4 退出测试 | full/race PASS, arch 0, PG live 全 PASS |
| **F3** | W5 全部完成，PR17 ready 前 | 同 F2 + W5 fake consumers | 同 F2 + W5 SQL live + fake consumer suite | full/race PASS, arch 0, 12 P0 表逐条有证据 |

**原则**：不在每 Task 跑 `go test ./...`；编辑循环用受影响包（`go test ./capability/x/... ./assembly -run ...`）+ 必要局部 race。Gate 失败后停：不开下一 phase，先修根因再复跑。全量结果写进 roadmap 勾选区 + dashboard `gates`（含 commit、时间、命令、关键数字），并保留日志本地 `.superpowers/sdd/...`（不入 git）。 

---

## 8. 每次 Task/Phase 的收尾清单

- [ ] 实现 + 对应 tests（行为断言，不用 fake 代替真实 DB/tx 验收）
- [ ] 只改了约定写域；共享文件无冲突；无 `W0–W5` 出现在文件名/测试名/helper 名中
- [ ] `gofmt`、受影响包 `go test -count=1`、`go vet`、`go run ./scripts/arch`（0 findings）；涉及 SQL 的 PG live 证据
- [ ] 在本文对应 task 勾选并追加「Done: date/commit/commands/evidence」
- [ ] 更新本会话 dashboard JSON：`phase`、`paths_wip`、`paths_done`、`tasks`、`gates`、`updated_at`（别改他人 JSON）
- [ ] 需要 lead 集成/合并的事项写清楚；未完成项不谎称 done

---

## 9. 变更与决策记录（后续追加）

- 2026-12-16：PRD pass（`fea22a3`）；roadmap 落盘。W1 完成 @PR17 `3e6fd3b`；W2/W3 主体已在 PR17。
- 2026-12-16：W4-0 完成（`w4-plan`）→ [W4 plan](./2026-12-16-w4-governance-runtime-plan.md) §9 的 lead decisions：R1 notify retry defer / R2 topup+referral seeds defer / R3 defaults 接受 / R4 PaidOn 改业务日 / R5 只承诺 5 hook（余 7 个 admin 写为 AUDIT-1 debt）/ R8 删 Version 广播 / R9 Deps.Audit 必填。W4 code lane 仍等 F1。
- 2026-12-16：W3-C1/C2 done（`5fccd52`），PR17 文档同步（`23f4b80`）；**F1 PASS**（本地全量 + VM 全量 + assets/assembly PG live smoke）；开始 W4-1/2 与 W4-3 lanes。
- 2026-12-16：W4 lanes done（`0c3f245` runtime、`a0ce26d` governance），merge `ff0ac26`，lead integration `234c480`（audit/seed/email fail-closed/PaidOn 业务日/测试适配）。**F2 PASS**：local full+race+arch+vet；VM full+race；VM PG live assembly 10/10、policysettings 3/3、assets 1/1（PG harness seed 修复 `c01dab9`、Governance PG test seed 适配 `b9e202d`）。补 T4.1 stable-key fail-closed `41a749c`。独立 W4 review 进行中；F2 重跑在最新 head 上确认。
- 2026-12-16：W4 独立 review **PASS（0 Critical，2 Important）**；lead 以 `5705c13` 关闭两个 Important：补真实 SQLite assembly 级 `TestSlice1_GovernanceAuditWiredThroughRealGraph`（真实 Audit + 真 SQLite，成功写审计 + trigger 失败同事务回滚）、修 API docs 旧语义；并将 `w4_integration_test.go`→`governance_wiring_test.go`（无波次命名）。Final F2 @ `47339b3`（code `41a749c`）：local full+race+arch+vet PASS；VM full+race + PG live 10/10+3/3+1/1 PASS。W4 收口，下一步 W5。
- 2026-12-16：W5 lanes done（`5e9b1ce` identity、`6a559dc` billing、`42ca014` assets/settings）；lead 接线/假消费者 `ee8d566`、`05f90fd`、`e231845`、`d610c08`；W5-6 文档/回归表 `25327a0`；PG 测试修复/改名 `3c68e16`。**W5 独立 review PASS**（生产契约 0 Critical；3 个 lead PG 测试 Important 由 `3c68e16` 关闭）。**F3 PASS**：local full+race+arch+vet；VM full+race；VM PG17 `pg_live` assembly 12/12、policysettings 3/3、assets 1/1。W5 退出；PR17 仍 draft，等用户决定 S2 接入（先 `W5-X` 报价 + S2 adapter）。
- 2026-12-16：W5-6 回归表已落盘 `2026-12-16-w5-s2-contract-regression.md`（6 已承载 / 5 W5 交付 / P0-5 移出 `W5-X`）。
- 2026-12-16：**W4 debt closeout**（用户“直接开工”后）：M1/M2/M3 `bab2d5f`；AUDIT-1 lane `2e1a4e7`（merge `b1d85b4`，PG `dbabb6d`，OrderManager 8→12）；DEBT-W4-NOTIFY-RETRY lane `4c83086`（migration `00014_billing.sql`；maintenance 9 job；durable inbox 15s×20）。仅 `SEED-1` 仍 blocked（缺产品值）。**VM final @ `4c83086`**：full + race PASS；PG live assembly **15/15**、policy 3/3、assets 1/1 PASS；local full/arch/vet PASS。详见 `2026-12-16-w4-debt-register.md` §3。
- 2026-12-16：**PR17 → main** `9922d69`；**PR18** SQL plumbing → `1cad155`（`foundation/sqltext` + `tx.DB` + 5 store canonical；onboarding doc）。**W5-X** `feat/w5x-quote` `16273d4`（PR19）：`pricing.T` 单入口 `Quote`，image/fixed/per_second/currency 快照，`fixed_request`→`fixed`；contracttest 7 子测试 + `TestFakeConsumer_TaskQuoteImageFixedPerSecond` + 真 SQLite `TestQuote_ReservedAndSettledAmountsMatchOnRealSQLite`；W5 回归表 P0-5 关闭。S2 域代码未开始：按 `docs/greenfield/04-slice2-w1bc-spec.md` 分批，但须按当前 main 适配（现有 migration 到 00014，`modules/` 尚不存在；旧 `.s2-import` 仅为 pre-S1 参考）。
- 2026-12-16：**S2 Batch 2A**（`feat/s2a`，PR20，基于 PR19）：从 `.s2-import` 移植 `channeladmin/logicalmodel/protocol/provider/generation` 五包；迁移重排 `00015–00017` + ownership 12 表；三 store 规范化到 `tx.DB/Atomic(tx.Tx)/WrapSQL/sqltext`；`slice2a_wiring_test.go` 适配当前 S1（`Assets.Status`、policy seed、WrapSQL）；新增 `pg_live_s2a_test.go`。`arch` 0、local full/race、VM full/race、PG17 `PG_LIVE_S2A_OK` 通过。Batch 2B（task/taskadapters/modules workbench/HTTP/E2E）未开始。

---

## 10. 首三个可立即做的事（Start here）

1. **Spawn `lane/w3-assets-http`**：实现 W3-C1（先读 PRD §W3 + 当前 assets `api` 与 `surface/http` guard），按 W3-C1 acceptance 写测试；W3-C2 随后。
2. **Spawn `lane/w4-plan`（只读/只写 plan）**：产出 W4-0：neutral tx shape、预算量测、job 表、key 表、精确写域；不是写 W4 code。
3. Lead：准备 `lane/w3-assets-http` 的 worktree（基于 PR17 head），确认 dashboard 已更新（phase = PRD passed → W3-C1 + W4-0 running），等 lane 完成后走 F1。
