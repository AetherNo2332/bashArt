# Slice 1 W4 治理与运行时 — W4-0 可执行计划（D1–D5）

> 日期：2026-12-16 · lane：`lane/w4-plan`（只读设计 + 仅写本文件） · 基线：`main 7e8478e`（PRD/roadmap 已 pass；W3-C1 在 `F:\bashart-w3-http` 并行，尚未提交）
> 输入：`2026-12-16-slice1-w2-w5-prd.md`、`2026-12-16-slice1-w2-w5-roadmap.md` §5、`2026-12-15-slice1-business-backfill-master.md` W4 T4.1–T4.5 / W1 T1.5、`backend/ARCHITECTURE.md`、`AGENTS.md`、当前代码（本文件所有数字、行号、签名均来自 2026-12-16 的 code reading）。
> 约束：本文件不是代码；不修改 roadmap/PRD/代码/迁移。W4-0 的写域只有本文件（及可选 `.superpowers/sdd/slice1-w4/w4-plan-report.md`）。不从 `legacy-main` 抄行为/常量；旧 `docs` 的 flag 不作为现状。
>
> **导出预算口径更新（2026-12-16，覆盖下文 D2 中所有"上限/FAIL/不能再加"表述）**：本文 D2 的量测数字写于口径统一之前，仅作**事实规模 / 观测参考值**。现口径（见根 `AGENTS.md §2.1`、`backend/ARCHITECTURE.md`、`docs/design/gen2/domain-package-discipline-2026-12-14.md`）为：`40/12/10/3/1` 与 G4 `funcs>=5` 是 **advisory 观测阈值**，超线只 `arch: observe`、评审解释"几条不变量/几条能力轴"，**不判红、不再是能力包准入硬门**；硬判据只有种类白名单（ORM 不外泄、禁导出函数、门面唯一且零兄弟 import、恰好一个 `New(deps)`、一条能力轴一个 New）。因此下文"恰在上限/任何新增都会 FAIL/不能再加 interface/不得改预算"一律按"观测参考线，评审需解释"理解，**不再作为拒绝本计划方案的门禁**；`go run ./scripts/arch` 仍须 0 findings（种类白名单等性质判据不放松）。
>
> **TL;DR（给 lead）**
> - **D1 推荐 Option B**：新增 `backend/foundation/tx`：`tx.Tx{Exec,Query}` + `tx.Rows`（纯接口，无 `database/sql`）；**业务 store 仍拥有事务**，在既有 `Atomic` 闭包的**最后一步**调用 `then func(tx.Tx) error`；业务 Module 组 `audit.Entry` 并把 `m.audit.AppendTx(ctx, tx, entry)` 作为 `then` 传下去。审计失败 → 同一事务回滚；业务失败 → `then` 不被调 → 无幽灵审计。SQLite/PG 同一条代码路径。billing 三个 admin 写 + `policysettings.Set` + `assets.DeleteResources`（在 `DeleteResourceRow` 的同一事务内）全部走这条；不建 outbox，不做追加后置。备选 A（追加后置+requestID）与 C（调用方持有 `Runner`）写入 §1.2 对比，W5-3 复用 `tx.Tx` 再扩。
> - **D2**：`go run ./scripts/arch` 当前 0 findings。实测导出预算：`audit/api` **11 符号 / 2 接口**；`policysettings/api` **19 / 3**；`billing/api` **40 / 12（满）**；`identity/api` **40 / 12（满）**；`assets/api` **38 / 12**。方案只加方法/字段；`policysettings` 同批删 `Version` 广播（1 接口 + 2 符号）净抵消新增 `KeySpec`/`ErrRevisionConflict`/`KeyWorkbenchEnabled` → 20 / 2。billing、identity、assets 计数不变。
> - **D3**：**9 个 job 条目**（identity 1、assets 3、billing 5）；**8 个可用现有 public 方法真实调度**；**`billing_notify_retry` 阻塞**：`payment_notifications` 表 + `attempts/next_attempt_at/last_error` 列 + `internal.NextNotifyAttempt` 存在，但**没有任何 store 读写、没有 public 方法、`HandleNotify` 不写收件箱**——仅 re-export 不够，需要真实新代码，见 §3.3 与 §7-R1。
> - **D4**：**7 条目录项** = 6 个精确 key（`auto_refund_enabled`、`email_domain_whitelist`、`allow_user_s3`、`sms_email_registration`、`workbench.enabled`、`storage.system`）+ 1 个前缀族 `storage.setting.<id>`；`revision` 列 + `Set` 的 expected-revision CAS + `ErrRevisionConflict`；默认值/种子见 §4.3（其中 `auto_refund_enabled` 默认值与 `topup_products`/`referral_profiles` 种子内容**需 lead/用户拍板**，未拍板前按 §7 的建议默认执行或不做）。
> - **D5**：覆盖 **5 个 hook**（billing `AdminGrant` / `AdminResolve` / `CreateRedeemBatch`、`policysettings.Set`、`assets.DeleteResources`）；identity 当前**没有**管理写动作（0 hook）；`channeladmin`/`logicalmodel` 在本仓不存在（S2 域，0 hook）；摘要 500 rune 截断 + 文本脱敏 + metadata key 脱敏；`Entry` 加 `Reason/RequestID/TraceID`，迁移 `00012_audit.sql`。**未覆盖的 admin-gated billing 写**（reserve/running/settle/usage_settle/restore/refund/uncertain）与自动退款审计列为 §7-R5 待裁定 debt。
> - **W4 task**：5 个父任务（W4-1..W4-5）展开为 **16 个可领取子任务**（§6；T4.4 条件任务；W4-0 本文件已完成）；两条并行 lane 写域不重叠；`assembly/slice1.go`、`cmd/server/main.go`、`migrations/**` 为共享文件，按 §6.3 的单一 writer 规矩走。
> - **需拍板**：R1 notify retry 是否本批补实现；R2 `topup_products`/`referral_profiles` 种子值（PRD 未给、`legacy-s1-2` 无 billing 种子，本计划不编造）；R3 4 个开关默认值；R4 时区与 `PaidOn` UTC 日界的语义；R5 admin 审计覆盖边界；R8 删除 `Version` 广播；R9 `Audit` 依赖的 fail-closed 形态。

---

## 1. D1 — neutral tx 形状（W4-1/W4-2 的前置）

### 1.1 现状（code facts，决定方案边界）

- `audit`: `journal.Append` 先 `internal.Prepare`（校验/脱敏/时间/id）再 `store.Insert`；`store.S.Insert` 直接 `s.db.Exec(INSERT ...)`，`DB` 端口只有 `Exec/Query`，无事务概念。`Recorder = {Append, Query}`，`Journal = {Insert, Page}`。
- `billing`: 事务只在 **store** 里开。`billing/store.DB` 有 `Exec/Query/Atomic(ctx, fn func(DB) error)`；`sqlDB.Atomic` 用 `*sql.Tx` 并把它包成 `sqlTx{tx}` 传给闭包（`store.go:1256-1303`）。`wallet.grant` → `Ledger.Apply`；`wallet.batch` → `Shop.PublishBatch`；`order.Apply` 各分支 → `Orders.CommitNew` / `Orders.CommitTransition`（`order.go:271,417,500,607`）。`billing/api` 现为 **40 符号 / 12 接口（观测参考线，非硬门）**，`api.Deps` 已有 4 个函数字段（`Now/NewID/Thresholds/Facts`；G4 函数袋参考线 5，属 advisory 观测，新增字段只触发评审解释、不判红）。
- `policysettings`: `store.S.Set` 是一次 `INSERT ... ON CONFLICT DO UPDATE`，`DB` 端口只有 `Exec/Query`（**没有 Atomic**）；`system_settings` 无 revision 列。
- `assets`: `store.S.DeleteResourceRow` 用 `s.inTx(...)` 单事务删行 + 回收 `used_bytes`（`store.go:186` 起）；物理对象删除发生在事务**之前**（`deletion.Delete` 先 `objects.Delete` 再 `rows.DeleteResourceRow`）；行不存在时是 no-op。
- 没有跨 capacity 的 tx 抽象，没有 `foundation` 的 DB 包；G2 禁止 `foundation/` import `database/sql`，G5 禁止 capability `internal/` import `database/sql`，G1 禁止 `api/` 带 ORM/repository；**`*sql.Tx` 不能进任何 `api`**。

### 1.2 方案对比

| 维度 | **A. 追加后置 + requestID 补偿**（不推荐） | **B. store 拥有 tx + `tx.Tx` after-hook**（推荐） | **C. 调用方持有 Runner**（W5-3 目标） |
|---|---|---|---|
| 形状 | 业务先提交；成功后 `audit.Append`；失败写 outbox 重试 | 业务 store 的 `Atomic` 内先写业务，再 `then(tx)` 写 audit；共提交/共回滚 | 调用方（task/assembly）`runner.Within(func(tx){...})`，billing/audit/task 都接 `tx.Tx` |
| 原子性 | 无：业务 commit 与 audit append 之间进程崩溃 → 丢审计；outbox 无法证明业务是否成功 | **有**：audit 行与业务行同一 `*sql.Tx`；audit 失败即业务回滚 | 有，跨 capability 单事务 |
| 幽灵审计/漏审计 | 崩溃窗口必在；补偿 outbox 需要新表 + `Flush` job，且崩溃时无法判定业务结果 | 无幽灵；业务校验失败/非 admin 403 → `then` 不执行 → 0 行；成功恰好 1 行 | 有 |
| 对 W4-2 验收 | 改名 `..._WritesAuditAfterCommit` 并解释；PRD「同事务成功/回滚」验收不成立 | 直接满足 `TestAdminGrant_WritesAuditInSameTx` / rollback 测试 | 需先有 W4 的 `tx.Tx` + tx-aware 写入口 |
| 接口/预算 | 最少（surface 加 `Audit` 字段） | 给现存端口**加方法**（不改预算数字），billing/ audit 若干测试 fake 补方法 | 改所有写入入口签名；W4 时间盒不够 |
| 代码量/时间盒 | 1h 但交付的是弱保证 | W4-2 约 2.5–4h（视覆盖 hook 数） | > W4；W5-3 再做 |
| 适用 | 只有物理副作用无法入 DB 事务时的兜底 | 单数据库事务可覆盖的所有治理写（W4 全部 5 个 hook） | Reserve + task + binding + idempotency 同 tx（W5-3） |

**推荐 B**。A 仅在 lead 否决 B 时作为退路（此时必须在 W4-2 报告里写清崩溃窗口与改名的验收映射；本计划不把它当默认）。C 的 `tx.Tx` 与 B 完全同形；W5-3 在 B 之上加「调用方传 `tx.Tx` 的 Reserve 变体」即可，不需重设计。

### 1.3 推荐形状（Option B）

**① 新包 `backend/foundation/tx/tx.go`**（纯接口，stdlib 仅 `context`；不带函数/全局状态）：

```go
package tx

// Tx 是 store 事务句柄的中性视图：由 store 的 *sql.Tx 适配器实现，跨 capability 传递时只以这个接口出现。
type Tx interface {
	Exec(ctx context.Context, statement string, args ...any) (int64, error)
	Query(ctx context.Context, statement string, args ...any) (Rows, error)
}

type Rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close() error
}
```

- **谁实现**：各 store 现有的 `sqlTx`（billing/store `sqlTx`、assets/store 的 `inTx` 句柄、policysettings/store 新 `sqlTx`、audit/store 只消费不实现）。把各 store 自己的 `Rows` 接口改成 `type Rows = tx.Rows`（方法集相同），`DB` 就自然满足 `tx.Tx`；`Atomic` 闭包参数类型可以是 `DB` 或 `tx.Tx`（建议直接 `func(tx.Tx) error`，内部需要 `Atomic` 再断言/另存 helper，最简单是保留 `func(DB) error` 并把 `DB` 传进去——`DB` 满足 `tx.Tx`）。
- **谁构造**：业务 store 的 `Atomic`/`inTx`，即现有 `s.db.Atomic(...)`；调用方/业务 Module 从不 `Begin`；`*sql.Tx` 不出 store 包。
- **不是**：`context.WithValue`（G4 禁）、不是 `api` 里的 `Tx` 类型、不是包级状态。

**② audit 侧**（`audit/api` 不新增顶层符号/接口）：

- `api.Entry` 加 `Reason string`、`RequestID string`、`TraceID string`（json tag `reason` / `request_id` / `trace_id`）。
- `api.Recorder` 加方法 `AppendTx(ctx context.Context, tx tx.Tx, entry Entry) error`；`api.Journal` 加 `InsertTx(ctx context.Context, tx tx.Tx, entry Entry) error`（**方法不加 G1 符号数**）。
- `audit.Module.AppendTx` → `journal.T.AppendTx`（journal 第 3 个方法，达到 G1 ≤3 观测参考线，仅观测、非硬门）→ `store.S.InsertTx`，复用 `internal.Prepare` 同一套校验/脱敏/截断；`journal.Store` 加 `InsertTx`。
- `audit/store`：`Insert` 与 `InsertTx` 共用 `insert(ctx, execer, entry)`；新 SQL 列 `reason, request_id, trace_id`（占位符由 audit 自己的 `query.Rebind` 按 audit 的 dialect 重绑，tx 句柄不关心方言）。
- `Recorder` 的方法扩展只影响 2 个实现：`audit.Module`、`audit/surface/http/handler_test.go` 的 `fakeRecorder`（实测仅此一处 fake）。`api.Journal.InsertTx` 需要 `audit/api/contracttest` 的 `memoryJournal`（及 `journal` 测试里的 Store fake）补一个方法；真实实现是 `audit/store.S`。`audit/api/contracttest` 仍是只 import api 的 fake consumer。

**③ 业务端口**（只在既有接口上加方法 / 在既有 DTO 上加字段；不新增类型/接口）：

| 包 | 变更 |
|---|---|
| `billing/api/deps.go` | `Ledger` 加 `ApplyThen(ctx, entry, availableDelta, reservedDelta, then func(tx.Tx) error) (Account, bool, error)`；`Orders` 加 `CommitNewThen(...)`、`CommitTransitionThen(...)`；`Shop` 加 `PublishBatchThen(ctx, batch, then func(tx.Tx) error) error`；`Deps` 加字段 `Audit auditapi.Recorder`（import `audit/api`，跨域 → 对方 api，G2 允许；不是函数字段，G4 仍 4 个） |
| `billing/api/contract.go` | 既有 DTO 加字段：`WalletCommand.Then func(tx.Tx) error`、`WalletCommand.BatchID string`；`api.Wallet` / `api.OrderManager` **签名不变**（审计由 Module 自动带，HTTP 无感） |
| `billing/store` | 实现 4 个 `...Then`：在既有 `Atomic` 闭包里业务写成功后执行 `then(tx)`，其 error 原样返回 → `Atomic` rollback；原 `Apply/CommitNew/CommitTransition/PublishBatch` 变成 `...Then(..., nil)` 的单行委托 |
| `billing/wallet` | `grant` 调 `t.ledger.ApplyThen(..., cmd.Then)`；`batch` 用 `cmd.BatchID`（空则 `newID()`）并调 `t.shop.PublishBatchThen(ctx, batch, cmd.Then)`；**不 import auditapi**（回调由 Module 给） |
| `billing/order` | `order.Command` 加 `Then func(tx.Tx) error`；所有 `CommitTransition`/`CommitNew` 调用点在 `cmd.Then != nil` 时走 `...Then`（`reserve` 也走 `CommitNewThen`，无 Then 时 nil） |
| `billing/module.go` | `Module` 加 `audit auditapi.Recorder`、`newID func() (string, error)`；`AdminGrant` / `AdminResolve` / `CreateRedeemBatch` 组 `audit.Entry` 并构造 `Then` 闭包；`AdminResolve("refund")` 分支**直接**构造 `order.Command{Kind:"refund",..., Then: then, IdempotencyKey: adminRefundKey(...)}`，不走 `m.Refund`（否则丢 hook）；`New` 校验 `Deps.Audit != nil`（见 §7-R9） |
| `policysettings/api/deps.go` | `Values` 改为 `Set(ctx, setting Setting, expectedRevision int64, then func(tx.Tx) error) (Setting, error)` + 新 `Seed(ctx, setting Setting) (bool, error)`；`Deps` 加 `Audit auditapi.Recorder`、`Keys []KeySpec`；删 `Deps.Validate`、`Deps.Version`（见 D2/D4） |
| `policysettings/api/contract.go` | `Store.Set(ctx, actorID, key, rawJSON, expectedRevision) (Setting, error)`；`Setting` 加 `Revision int64`；`KeySpec` / `ErrRevisionConflict` / `KeyWorkbenchEnabled` |
| `policysettings/store` | `DB` 加 `Atomic(ctx, fn func(tx.Tx) error) error`（`WrapSQL` 实现；测试 fake 补）；`Set` 在 `Atomic` 内做 revision CAS + 读回 + `then(tx)`；`Seed` 用 `INSERT ... ON CONFLICT (key) DO NOTHING` |
| `assets/api/deps.go` | `Store` 加 `DeleteResourceRowThen(ctx, resourceID string, then func(tx.Tx) error) error`；`Deps` 加 `Audit auditapi.Recorder` |
| `assets/store` | `DeleteResourceRow` 重构出 `deleteResourceRow(ctx, id, then)`：行不存在 → no-op 且**不调 then**；删行 + 回收 used_bytes + `then(tx)` 在同一个 `inTx` 里；`DeleteResourceRow` = `...Then(nil)` |
| `assets/deletion` | `rows` 端口加 `DeleteResourceRowThen`；`T` 增加 `audit auditapi.Recorder`（Deps 加字段）；`Delete` 与 `RetryDue` 在物理删除成功后用新 `requestID` 组 Entry 并走 `DeleteResourceRowThen(..., func(tx){ return audit.AppendTx(...) })`；行已不存在（重试的 no-op 路径）不写第二条审计 |

**④ 调用链（billing AdminGrant 为例）**

```text
HTTP POST /billing/admin/grant
  → billing surface.requireAdmin  → actor （非 admin → 403，Module 不被调用 → 0 审计）
  → billing.Module.AdminGrant(ctx, actor, user, amount, memo)
       entry = {ActorUserID: actor, Action: "billing.admin_grant", TargetType: "billing_user",
                TargetID: user, Summary: "...", Reason: memo, RequestID: newID, TraceID: same, Metadata: {...}}
       then = func(txn tx.Tx) error { return m.audit.AppendTx(ctx, txn, entry) }
       cmd  = api.WalletCommand{Kind:"grant", ..., Then: then}
       → wallet.grant → Ledger.ApplyThen(ctx, ledgerEntry, amount, 0, then)
            → store.ApplyThen → s.db.Atomic(ctx, func(txn DB) error {
                   applyEntryTx(ctx, txn, ...)          // 业务写（账本+余额）
                   if then != nil { return then(txn) }  // audit INSERT（audit store 自己 Rebind）
               })                                        // 都成功 → commit；任一 error → rollback
  → 200 {account}
```

`AdminResolve`：`Module.AdminResolve` 组 entry → `order.Command{..., Then}` → `order.settle`/`order.refund` → `Orders.CommitTransitionThen`（业务行 + ledger entries + audit 同一事务）。`CreateRedeemBatch`：Module 先 `batchID := newID()` → entry.TargetID = batchID → `WalletCommand{BatchID: batchID, Then}` → `wallet.batch` → `Shop.PublishBatchThen`。`policysettings.Set`：`Values.Set(ctx, setting, expectedRevision, then)` → store `Atomic`: `INSERT ... ON CONFLICT DO NOTHING`（expected=0）或 `UPDATE ... WHERE key=? AND revision=?`（expected>0）→ 影响 0 行 → `ErrRevisionConflict` → 回滚；成功 → 读回 + `then(txn)` → commit；版本广播已被删除（D2/D4）。`assets.DeleteResources`：`deletion.Delete` → `objects.Delete` 成功后 `rows.DeleteResourceRowThen(..., then)`（行+used_bytes+audit 同一 tx），`then` 失败 → 该行不删 → 走既有 `FailDeletionJob` + 重试；`RetryDue` 用同一路径，行已删则 no-op 不重复审计。

**⑤ 失败/补偿语义**

- **业务失败**（校验错、幂等冲突、非法状态、非 admin 403）：`then` 不执行 → **无 audit 行**。
- **审计失败**（`AppendTx` 返回 `ErrStoreUnavailable`/校验错）：`then` 的 error 从 `Atomic` 返回 → 整个事务 rollback → 业务写**不落库**；billing/policy 返回 `ErrStoreUnavailable`（HTTP 503）；assets 把该 resource 记 Failed 并交给 outbox 重试（重试成功时在同一 tx 写审计）。**不存在部分提交**。
- **DB 事务提交失败**：业务与 audit 一起丢；调用方可重试。
- **audit 未接线**（`Deps.Audit == nil`）：`billing.New` / `policysettings.New` / `assets.New` 构造期拒绝（或治理写入口返回 classified error）→ fail-closed，不静默无审计。**这是建议默认**（§7-R9）。
- **崩溃**：同一 `*sql.Tx` 的原子性保证两者同生共死，无「业务已提交、审计未写」窗口。

**⑥ SQLite / PG 复用**

- 两库都是同一 `database/sql` `*sql.Tx`；billing `Atomic`、assets `inTx` 已按 dialect 工作。audit 的 `InsertTx` 只用 `tx.Exec`（一个 INSERT）；policysettings 新 `Atomic` 同理。方言差异只在各 store 自己的 `query.Rebind`/`LockRow`，`tx.Tx` 无关方言。
- 必须两库都验证：SQLite 单测（真实文件 + `migrations.ApplyDialect`）；PG17 `pg_live`（`BASHART_TEST_PG_DSN`，专用库）用 **trigger 注入 audit 失败**验证 rollback：SQLite `CREATE TRIGGER ... BEFORE INSERT ON admin_audit_events BEGIN SELECT RAISE(ABORT,'audit-fail'); END;`；PG `CREATE FUNCTION ... RAISE EXCEPTION` + `BEFORE INSERT` trigger（测试内创建/清理）。**不得以 SQLite/fake 代替 PG 验收**。

**⑦ G1 / G3 / G5 影响与迁移**

- G1：所有 `api` 包符号/接口数**不变**（见 D2 表；policysettings 是净 −1 接口）；`journal.T` 方法 2→3（上限 3）；不新增 interface；`foundation/tx` 不属 G1 范围。
- G3：`billing/api/deps.go` 新增字段的类型 `auditapi.Recorder` 声明在 `audit/api/contract.go`（不是 `audit/api/deps.go`），G3 只追踪 `deps.go` 导出的端口类型 → 不触发；`billing/api` 对 `foundation/tx` 的引用不是端口类型。跨域只走 `capability/audit/api`（G2 允许）。
- G5：`foundation/tx` 只 import `context`；无 `database/sql`、无 `Begin/Commit/Rollback` 名字的调用；store 仍是唯一事务持有者；`billing/wallet`、`billing/order` 不 import `auditapi`（回调经 `Command.Then`）；无 sibling 字段/断言；`journal` 仍 1 接口。
- 迁移（W4 分配编号，均为 ALTER 既有已登记表，**不新增表**、不改 `ownership.txt`）：
  - `backend/migrations/00012_audit.sql`：`admin_audit_events` 加 `reason TEXT NOT NULL DEFAULT ''`、`request_id TEXT NOT NULL DEFAULT ''`、`trace_id TEXT NOT NULL DEFAULT ''`；可选索引 `(request_id)`、`(trace_id)`。
  - `backend/migrations/00013_policysettings.sql`：`system_settings` 加 `revision BIGINT NOT NULL DEFAULT 1`。
  - 两文件都归 `lane/w4-settings-audit`（P1 唯一 migration writer）；路由/runner 现有 `migrations.ApplyDialect` 自动纳入（核对 `migrations_test.go` 的枚举/幂等断言）。
- **不做**：不加 `admin_audit_outbox` 表；不改 `audit_events` append-only 语义（仍无 UPDATE/DELETE 接口）；不把 `Tx` 放进 `api/deps.go` 或任何 `api` 导出类型（`tx.Tx` 只作为方法参数/回调类型出现在 `foundation/tx`，api 只引用它）。

### 1.4 精确测试名（D1 + 与 D5 共用）

- 单元/集成（SQLite 真实文件）：
  - `TestAuditStore_InsertTxCommitsAndRollsBackWithCaller`（audit/store：begin→InsertTx→commit 可见；rollback 不可见）
  - `TestAdminGrant_WritesAuditInSameTx`（assembly 真实 SQLite：POST `/billing/admin/grant` → credit 变动 + 恰好一条 action=`billing.admin_grant` 的 audit 行，actor/target/reason/request_id/trace_id 正确）
  - `TestAdminGrant_AuditFailureRollsBack`（SQLite trigger 使 audit INSERT 失败 → 请求失败、余额与账本无变化、audit 0 行）
  - `TestAdminResolve_WritesAuditInSameTx` / `TestAdminResolve_AuditFailureRollsBack`
  - `TestCreateRedeemBatch_WritesAuditInSameTx` / `TestCreateRedeemBatch_AuditFailureRollsBack`
  - `TestPolicysettingsSet_WritesAudit` / `TestPolicysettingsSet_AuditFailureRollsBack`（行值与 revision 都不变）
  - `TestDeleteResources_WritesAuditInSameTx` / `TestDeleteResources_AuditFailureKeepsResourceRow`（行仍在、used_bytes 未回收、该 id 在 Failed、无 audit 行）
  - `TestAdminGrant_NonAdminForbiddenWritesNoAudit`（HTTP 403 且 0 audit）
  - `TestAdminGrant_ValidationFailureWritesNoAudit`（负/零金额等 → 0 audit）
- PG17 `pg_live`（`backend/assembly/pg_live_governance_test.go`，`//go:build pg_live`）+ 可选 `audit/store` 的 `TestPG_Live_AuditAppendTx`：
  - `TestPG_Live_AdminGrantAuditSameTx`、`TestPG_Live_AdminGrantAuditFailureRollsBack`、`TestPG_Live_PolicysettingsSetAuditRollback`、`TestPG_Live_AssetsDeleteAuditRollback`。
- 运行命令：`cd backend; go test ./capability/audit/... ./capability/billing/... ./capability/assets/... ./capability/policysettings/... ./assembly/... -count=1`；`go test -race ./capability/audit/... ./capability/billing/... ./capability/assets/... ./capability/policysettings/... -count=1`；`go run ./scripts/arch`；VM：`go test -tags pg_live -p 1 ./assembly -run '^TestPG_Live_(AdminGrant|Policysettings|AssetsDelete)' -count=1 -v`。

### 1.5 若 lead 否决 B 的退路（不推荐，仅记录）

A 的最小可测形状：HTTP surface 持 `Audit` + `NewID`；业务成功后 `Append`；append 失败入 `admin_audit_outbox`（audit 新表 + `FlushAuditOutbox` maintenance job）；必须以 trigger 证明「业务成功、audit 首次失败、outbox 重试恰好补 1 行」，并明确写「业务 commit 后进程崩溃 → 审计缺失」窗口与 `TestAdminGrant_WritesAuditAfterCommit` 改名映射。W4-2 时间盒覆盖不了 outbox 表 + job + 重试测试，因此不推荐。

---

## 2. D2 — 预算量测（G1）

**量测方法**：`cd backend; go run ./scripts/arch`（当前输出 `arch: OK (0 findings...)`；数量超参考线只打 `arch: observe`、不判红）；同时用与 `scripts/arch/g1_export_surface.go` 相同口径（`exportedDecls`/`exportedInterfaces`，统计非 `_test.go` 文件）逐包计数。`api` 观测参考线 = 顶层导出 **40 符号 / 12 interface**（方法数、字段数、接口内方法数**不计**）；不变量子包 = 10 符号 / 3 导出方法 / 1 interface（均为 advisory）+ 恰好一个 `New`（硬判）。

### 2.1 当前数字与计划后数字

| api 包 | 现在（符号 / 接口） | 本计划后 | 新增/删除 | G1 |
|---|---:|---:|---|---|
| `capability/audit/api` | **11 / 2** | **11 / 2** | 只加 `Entry` 字段、`Recorder.AppendTx`、`Journal.InsertTx`（方法/字段不计符号）；不新增类型/接口 | 余 29 / 10 |
| `capability/policysettings/api` | **19 / 3** | **20 / 2** | +`KeySpec`、+`ErrRevisionConflict`、+`KeyWorkbenchEnabled`；−`VersionKey`、−`ErrVersionUnavailable`、−`Version` interface（同批删 `Deps.Version`/`VersionBroadcastEnabled`/广播实现，§7-R8） | 余 20 / 10 |
| `capability/billing/api` | **40 / 12** | **40 / 12** | **零新增顶层符号/接口**；只加接口方法（`Ledger.ApplyThen`、`Orders.CommitNewThen`、`Orders.CommitTransitionThen`、`Shop.PublishBatchThen`）、既有结构字段（`Deps.Audit`、`WalletCommand.Then`、`WalletCommand.BatchID`） | 已达参考线；再增顶层符号/接口会触发 `arch: observe` + 评审解释（非 FAIL） |
| `capability/identity/api` | **40 / 12** | **40 / 12** | 不改（无 identity 管理写 hook；Sweep 是 Module 既有方法，不是 api） | 已达参考线，不动 |
| `capability/assets/api` | **38 / 12** | **38 / 12** | 只加 `Store.DeleteResourceRowThen` 方法、`Deps.Audit` 字段 | 余 2 符号 / 0 接口（参考线）；新增 interface 触发观测 + 评审（非硬门） |

其他受 G1 约束处：`audit/journal` 不变量子包：导出 4 符号 / 方法 `Append,Query` → 加 `AppendTx` 后 **2→3 方法（到上限）** / 1 接口；`audit/store`、`policysettings/store`、`billing/store`、`assets/store` 不是不变量子包；`billing/wallet`、`billing/order` 等不变量子包**不改导出集合**（`order.Command` 加字段、wallet 不改签名）；`policysettings/snapshot` 不变；`foundation/tx` 不属 G1（G2 只 import stdlib；G7 独立 build/test）。

### 2.2 可复用 vs 必须新增

- **复用（不改形状）**：`audit.Entry/Filter/Recorder`（扩字段/方法）、`audit.Module`、`policysettings.Setting/Snapshot/Store`、`billing.Order/OrderManager/Wallet/Ledger/Orders/Shop/Pay/ReserveRequest/SettleRequest/WalletCommand`、`assets.Store/Resource/DeleteResult/DeletionJob`、`foundation/redact`（`Scrub`/`SensitiveValues`）、`foundation/errclass`（`ClassConflict`→409 已存在）、`foundation/clock`（`LoadLocation/Zone` 已存在）、`assembly.KV.Lease`（已存在，见 D3）。
- **必须新增**：
  1. `foundation/tx`（`Tx`, `Rows`）——新包；不是 `api` 预算；W5-3 复用。
  2. `policysettings/api`：`KeySpec` 类型、`ErrRevisionConflict`、`KeyWorkbenchEnabled` 常量（3 个符号）。**等量删除**：`VersionKey`、`ErrVersionUnavailable`（2 符号）、`Version` interface（1 接口）与 `Deps.Version`、`VersionBroadcastEnabled`、`policyVersionPublisher`、`TestSet_StoresAndPublishesExactlyOneVersionBump`/`TestNew_AcceptsTheDegradedTopology`/`TestSet_BroadcastFailureIsClassifiedButRowSurvives` 的广播断言。若 lead 不批准删除广播（§7-R8）：走 21 符号 / 3 接口（仍在 40 / 12 观测参考线内，不触发 observe），但保留无人消费的发布线。
  3. `audit/api`：无新符号（只加 `Entry.Reason/RequestID/TraceID` 字段与 2 个方法）。
  4. `billing/api`：无新符号（4 个接口方法 + 3 个字段）；`billing` 测试 fake 需补 `ApplyThen/CommitNewThen/CommitTransitionThen/PublishBatchThen`（实测实现点：`billing/api/contracttest`、`billing/order/order_test.go`、`billing/store/atomic_sqlite_test.go` 的 `barrierOrders`、`billing/wallet/wallet_test.go` 的 `fakeLedger/fakeShop`、`billing/payment/payment_test.go`、`billing/referral/referral_test.go`、`billing/store/ledger_order_sqlite_test.go` 的 stub）。
  5. `assets/api`：无新符号（1 个接口方法 + 1 个字段）；实现点：`assets/store`、`assets/api/contracttest` 的 `Fake`、`assets/deletion/deletion_test.go` 的 `fakeRows`。
  6. 迁移 2 个（`00012_audit.sql`、`00013_policysettings.sql`），仅 ALTER。
- **不得做**：不改 `scripts/arch/**` 预算/白名单；不在 `billing/api` 加 `Audit` 新接口（用 `auditapi.Recorder`）；不在 `assets/api` 加新接口；不新增依赖。

### 2.3 预算核对命令

```powershell
cd F:\bashart\backend
go run ./scripts/arch                       # 必须 0 findings
go run ./scripts/arch --scope capability/billing
go run ./scripts/arch --scope capability/audit
go run ./scripts/arch --scope capability/policysettings
go run ./scripts/arch --scope capability/assets
go vet ./...
```

（`scripts/arch` 只在超限时报错；W4 变更后若任何包计数超过上表，先跑 `go run ./scripts/arch` 看 finding，再按等量删除处理。）

---

## 3. D3 — maintenance job 表与运行时

### 3.1 Job 表（W4 定稿；9 条，8 条可真实调度）

所有 job：**启动后立即首跑一次**（`FirstRun=immediate`），随后按 interval 周期；每个 job 独立 goroutine + 独立 lease + 独立 timeout + 独立退避；`ctx` 取消即停。`now` 每次运行取注入 clock（`time.Now` 在 main；测试固定）。`owner` = runtime 构造时由 `NewID()` 生成的 `maint:<uuid>`，整个 runtime 生命周期不变（传 `RetryDeletions`/`DrainOffloads`/`BackfillProbe` 的 owner 参数）。

| # | Job 名 | 首跑 | interval | timeout | lease key（KV `Lease`） / TTL | 失败退避（本实例） | 依赖的现有 public 方法（调用点） | 参数/行为 |
|---:|---|---|---|---|---|---|---|---|
| 1 | `identity_sweep` | immediate | **1h** | 5m | `bashart:maintenance:identity_sweep` / 6m | base 10s ×2，cap = interval | `graph.Identity.Sweep(ctx, now)`（`identity/module.go:229`；内部还持 `bashart:identity:retention:sweep` 5m lease，90d cutoff） | 返回 `(deleted, skipped, err)`；`skipped` 不是错误；日志只记数字 |
| 2 | `assets_retry_deletions` | immediate | **15s** | 30s | `bashart:maintenance:assets_retry_deletions` / 1m | base 5s ×2，cap = interval | `graph.Assets.Module.RetryDeletions(ctx, owner, 32)`（`assets/module.go:525`） | limit = `assets.DeletionClaimBatch`（32）；内部对每 job 有 2m claim lease + 15s 背退避 |
| 3 | `assets_drain_offloads` | immediate | **30s** | 60s | `bashart:maintenance:assets_drain_offloads` / 2m | base 10s ×2，cap = interval | `graph.Assets.Module.DrainOffloads(ctx, owner, 32)`（`assets/module.go:535`） | limit = `assets.OffloadClaimBatch`（32）；内部 2m lease |
| 4 | `assets_backfill_probe` | immediate | **6h** | 10m | `bashart:maintenance:assets_backfill_probe` / 15m | base 30s ×2，cap = interval | `graph.Assets.Module.BackfillProbe(ctx, owner)`（`assets/module.go:541`；内部 `bashart:...:backfill` 10m lease） | 启动一次 + 周期；内部有界扫描 |
| 5 | `billing_patrol` | immediate | **15m** | 2m | `bashart:maintenance:billing_patrol` / 3m | base 10s ×2，cap = interval | `graph.Billing.Patrol(ctx, now)`（`billing/module.go:448`，`ReviewStale`，默认 15m 阈值） | **只统计/告警**（log `Count`），不写账/不改单 |
| 6 | `billing_auto_refund` | immediate | **1m** | 2m | `bashart:maintenance:billing_auto_refund` / 3m | base 10s ×2，cap = interval | `graph.Billing.ScanRefunds(ctx, now)`（`billing/module.go:455`）→ 对每个 candidate 调 `graph.Billing.ApplyRefund(ctx, refund.Request{OrderID, Microcredits, ActorUserID:"system:auto-refund", Reason:"auto refund: failed task", IdempotencyKey:""})`（`billing/module.go:462`；空 key → `auto:<orderID>`） | 开关 `auto_refund_enabled` 缺/假/非法 → `Thresholds.AutoRefundDisabled=true` → 无候选（既有 fail-closed）；单笔 `ApplyRefund` 已有 5m 超时/退避；失败不使整个 job 失败（逐笔 continue，记数） |
| 7 | `billing_close_expired` | immediate | **1m** | 1m | `bashart:maintenance:billing_close_expired` / 2m | base 10s ×2，cap = interval | `graph.Billing.CloseExpiredOrders(ctx, now, 32)`（`billing/module.go:470`；`PendingPaymentTTL=30m`） | limit 32；条件 `Advance(pending→closed)`；释放库存 |
| 8 | `billing_reconcile` | immediate | **1h** | 5m | `bashart:maintenance:billing_reconcile` / 6m | base 60s ×2，cap = interval | `graph.Billing.Reconcile(ctx, day)`（`billing/module.go:373`；`day = now.In(location).AddDate(0,0,-1).Format("2006-01-02")`，对账前一日；同日重复 Reconcile 幂等 upsert） | 只记 `Checked/Mismatched` 与 Items 数；`day` 的时区语义见 §7-R4 |
| 9 | `billing_notify_retry` | immediate | **15s** | 30s | `bashart:maintenance:billing_notify_retry` / 1m | base 5s ×2，cap = interval | **无可用 public 方法 → 本批不注册** | 见 §3.3；不造假调度 |

> 说明：`billing_patrol` / `billing_close_expired` / `billing_reconcile` / `billing_auto_refund` 的 interval 与 timeout 是 **W4-0 新定**（PRD 只锁 15m Patrol、90d/1h Sweep、15s RetryDeletions、30s DrainOffloads、notify 15s×20；不从 legacy-main 抄数）。`BackfillProbe` 的 6h 周期、ScanRefunds 1m、CloseExpired 1m、Reconcile 1h 可在 W4-3 内调整但需同步本节。
> lease 用 **`assembly.KV.Lease(ctx, key, ttl) (release func() error, ok bool, err error)`**（`assembly/slice1.go:54-62`；`cmd/server.kvAdapter.Lease` → `infra.Redis.TryAcquire` = Redis 原子获取）。取不到 lease（`ok=false`）→ 本轮 skip（不算失败）；`Lease` 返回 err → 记 job 失败 + 退避。**不需要新 lease 端口/新表**。job 内部已有 lease（identity/retry-deletions/offload/probe）与 runtime lease 叠加无害。
> 退避状态 = runtime 实例内 per-job `nextAllowed time.Time`（调度器状态，不是跨实例语义；正确性由 lease 保证）；成功清零；`now < nextAllowed` 的 tick 直接跳过 → 不热循环。**不**把退避存 KV（KV 只做 lease；多实例下每实例各自退避不影响「同一时刻最多一个执行」）。

### 3.2 Runtime 形状与 `main` 启动/关闭顺序

- 新文件 **`backend/assembly/maintenance.go`**：
  - `type Job struct { Name string; Interval, Timeout, LeaseTTL time.Duration; LeaseKey string; Run func(context.Context) error }`（1 个 func 字段，G4 ≤4）；
  - `type MaintenanceDeps struct { KV KV; Now func() time.Time; Location *time.Location; NewID func() (string, error) }`（2 个 func 字段）；
  - `func NewMaintenance(graph *Slice1, deps MaintenanceDeps) (*MaintenanceRuntime, error)`：校验非 nil、构造 8 个 job（`BuildMaintenanceJobs(graph, deps)` 私有）、生成本实例 owner。`MaintenanceRuntime`：`Run(ctx)`（启动全部 job goroutine：立即首跑 + ticker；`ctx.Done` → 取消各 job ctx、WaitGroup 等待后返回）、`RunOnce(ctx)`（按名字序顺序执行一轮，供测试/运维，不走 ticker 但**走 lease/timeout**）、`Jobs() []string`（名字列表，供集成测试断言 8 个都在）。
  - **不**把 `Maintenance` 字段塞进 `Slice1`（避免改 `assembly/slice1.go`；`main` 用 `*Slice1` + `NewMaintenance(graph, deps)`）。`graph.Assets.Module` 可通过 `graph.Assets.Module` 访问（字段导出，`assets2` 类型未导出但选择器可用）。
- **`backend/cmd/server/main.go`**（runtime lane 可改；W4-4 lead 也改 config）：
  1. `LoadConfig` 后：构建 `location, err := clock.Zone(cfg.Timezone, infra.DefaultTimezone)`（`foundation/clock`）；`Timezone` 已由 `LoadConfig` 校验非空 + `time.LoadLocation`（`infra/config.go:171`），但未注入任何边界计算。
  2. `graph, err := assembly.BuildSlice1(...)` 之后：`runCtx, cancelRun := context.WithCancel(ctx)`；`maint, err := assembly.NewMaintenance(graph, assembly.MaintenanceDeps{KV: kvAdapter{redis}, Now: time.Now, Location: location, NewID: randomID})`；`maintDone := make(chan struct{}); go func(){ defer close(maintDone); maint.Run(runCtx) }()`（放在 `ListenAndServe` goroutine 之前/同时）。
  3. 关闭：`ctx` 由 `signal.NotifyContext(SIGINT,SIGTERM)` 取消 → `server.Shutdown(shutdownCtx)`（HTTP 先停）→ 等 `maintDone` 或 `shutdownCtx.Done()` → 返回；defer 里 `cancelRun()`（早退路径）后再等 `maintDone`；defer 顺序保证 **maintenance 停 → Redis 关 → DB 关**（DB/Redis 的 `defer` 在 `main` 早段先注册，maintenance 的 defer 后注册 → LIFO 先执行）。任何 job 的 `ctx` 来自 `runCtx`，timeout 用 `context.WithTimeout(jobCtx, job.Timeout)`。
  4. `main.run()` 早退（SMTP/DB/迁移/构建失败）时尚未启动 maintenance；监听失败时 `cancelRun()` + 等 `maintDone` 再返回（避免 goroutine 在 DB 关闭后继续跑）。
- **测试**：`backend/assembly/maintenance_test.go`（fake KV/lease、fake jobs/真实 graph + SQLite）与 `backend/cmd/server/maintenance_wiring_test.go`（启动 helper `startMaintenance` 或等价，证明 `Run` 的立即首跑真的触发 job）。
  - `TestMaintenanceRuntime_RunOnceContinuesAfterFailure`（job A 返回 err，job B 仍执行；单 job 失败不拖垮其它）
  - `TestMaintenanceRuntime_StopOnContextCancel`（阻塞 job 在 cancel 后返回；无 goroutine 泄漏；Run 在超时内返回）
  - `TestMaintenanceRuntime_LeaseExclusion`（KV 已有 lease → job 任选不被调用；lease 释放后可运行；lease 获取 err → 记失败并退避）
  - `TestMaintenanceRuntime_FailureBacksOff`（连续失败后 `nextAllowed` 增长，tick 不被立刻再执行；成功后清零 → 不热循环）
  - `TestMaintenanceRuntime_RunsEachJobInitially`（Run 后首轮 8 个名字各至少一次）
  - `TestMaintenanceRuntime_JobTimeoutCancelsJob`（慢 job 在 timeout 被 cancel，不占住后续）
  - 逐 job 效果测试（真实 SQLite graph，选能造数据的）：
    - `TestMaintenance_IdentitySweepDeletesOldEmailLogs`（插 91d 邮件日志 → RunOnce → 删除；共享 lease 被占 → skip 不删）
    - `TestMaintenance_RetryDeletionsRuns`（seed 一条 failed deletion job → 调 job → 删除成功/计数）
    - `TestMaintenance_DrainOffloadsRuns`、`TestMaintenance_BackfillProbeRuns`（至少各一条观察到调用/效果；可复用 capability 既有 seed helper；不行则用窄 fake job 断言调用曲线）
    - `TestMaintenance_BillingAutoRefundScansAndApplies`（真实 SQLite + `Facts` 注入 failed 证据 → candidate → ApplyRefund 落账；开关关闭 → 0）
    - `TestMaintenance_CloseExpiredOrdersRuns`（pending > 30m → closed + 库存回滚）
    - `TestMaintenance_BillingReconcileUsesConfiguredTimezone`（Location=Asia/Shanghai，固定 now=UTC 16:30（= 次日 00:30）→ day 取本地前一日；断言 `Reconcile` 收到的 day；若做 PaidOn 日界修正则同时断言边界行）
    - `TestMaintenance_PatrolIsReadOnly`（Patrol 不改账/单，只 log count）
  - 集成：`TestStartMaintenance_TriggersJobAfterGraphBuild`（`cmd/server`：真实 `BuildSlice1` + 一个真实 job（如 close-expired）或注入 job；`start` 后等待 job 计数 ≥1；cancel 后退出）——满足 roadmap「至少一个 integration test 证明 main/graph 构建后会触发 job」；若 main 结构不便注入，则以 `NewMaintenance` + `Run` 的真实 graph 测试 + main 的 helper 单元测试覆盖。
- **验收命令**：`cd backend; go test ./assembly/... ./cmd/server/... -count=1`；`go test -race ./assembly/... -count=1`；`go test ./cmd/server/... -count=1`；`go run ./scripts/arch`；F2 全量由 lead 跑。

### 3.3 `billing_notify_retry` 的缺口（必须写清，不得造假调度）

**已有（W1-D）**：`migrations/00011_billing.sql` 给 `payment_notifications` 加了 `attempts INTEGER NOT NULL DEFAULT 0`、`next_attempt_at TEXT NOT NULL DEFAULT ''`、`last_error TEXT NOT NULL DEFAULT ''`（`payment_notifications` 本体在 `00005_billing.sql:149`，列含 `provider/provider_event_id/signature/raw_body/status/created_at`）；`billing/payment/internal/logic.go:51-57,115-125` 有 `NotifyRetryInterval=15s`、`MaxNotifyAttempts=20`、`NextNotifyAttempt(attempts, now)`（**internal**，`payment` 包未 re-export）；`TestSQLite_NotificationRetryColumns`、`TestNotifyRetry_AtMost20Attempts` 只测列与纯函数。

**缺**（code reading 实证）：
1. `payment_notifications` 没有任何 store 读写：全仓非测试代码除了 migration 没有任何 `payment_notifications` SQL；`HandleNotify` 的失败路径不写收件箱、不外抛可重试记录；`Payments` 端口（`billing/api/deps.go`）没有 `DueNotifications/RecordNotificationAttempt/MarkNotificationProcessed` 等方法。
2. `payment` 包没有 public `Retry`/`Due` 方法；`billing.Module` 没有 notify retry 方法；`NextNotifyAttempt` 不可从 assembly 调用（internal）。
3. 因此 **re-export 不够**；要让 job 真实调度，需要的最小新代码（若 lead 批准，建议作为独立 W4-6 / W5 前置，不塞进当前 W4-2/3 timebox）：
   - `api.Notification` 加字段 `Attempts int`、`NextAttemptAt time.Time`、`LastError string`（不加符号）；`api.Payments` 加 `DueNotifications(ctx, now, limit) ([]Notification, error)`、`RecordNotificationAttempt(ctx, notification, nextAt, lastError) error`、`MarkNotificationProcessed(ctx, id) error`（或等价）；`billing/store` 实现 3 条 SQL（`WHERE status='failed' AND attempts < 20 AND next_attempt_at <= ? ORDER BY next_attempt_at LIMIT ?` 等）；
   - `payment.T` 加 `RetryDue(ctx, now, limit)`：对每条 due 重放 `Gateway.Parse` + 现有 `HandleNotify` 逻辑（需要保存 `provider/provider_event_id/signature/raw_body` 足以重建 `Notification`），成功 → processed，失败 → attempts+1、`NextAttemptAt=NextNotifyAttempt(attempts, now)`、`LastError` 截断；20 次后不再 due；
   - `billing.Module` 暴露 `RetryPaymentNotifications(ctx, now, limit) (int, error)`；assembly job 调它；
   - 测试：`TestNotifyRetry_RetriesDueNotificationThenStopsAt20`、`TestNotifyRetry_MarksProcessedExactlyOnce`、`TestPG_Live_NotifyRetryDue` 等。
   - 另需处理：`HandleNotify` **首次**失败时谁写 `payment_notifications` 行（目前完全不写；要写的话在 `HandleNotify` 失败分支/入口写，`status` 用 `failed`/`received`，并与现有 `provider_event_id` 唯一索引配合）。这是 W1-D 未完成面的实情，需 lead 决定是否本轮补。

**W4-0 的建议**：W4 默认 **不注册** `billing_notify_retry` job；在 W4 报告/README 写「notify retry 未实现（缺 store/API，非 re-export 可解）→ 已登记 debt，需另立任务」；**不要**把 `NextNotifyAttempt` 的纯函数测试当成「已调度」。若 lead 要本批完成，须新增 W4-6（约 2–4h + PG live）并会把 W4 总时间盒推过 8h，需重新授权。

---

## 4. D4 — policysettings key 目录、revision CAS、fail-closed、seed

### 4.1 构造期不可变 key 目录（7 条）

`policysettings.New(api.Deps)` 在构造期把**内置目录**（`module.go` 私有 `builtinKeySpecs()`，不可变）与 `Deps.Keys` 合并成冻结表；构造后无 `RegisterKey`、无运行时注册、无包级可变表。`api.KeySpec`（新类型）：

```go
type KeySpec struct {
	Key      string   // 精确 key；Prefix=true 时为前缀（如 "storage.setting."）
	Prefix   bool     // 前缀族：Key 后的后缀按 id 规则校验
	Kind     string   // "bool" | "strings" | "int" | "json" | "storage"（内置按 Kind 校验；"storage" 需 bucket 非空）
	Default  json.RawMessage // nil = 无默认、不 seed；非 nil 必须过本 spec 校验
	Validate func(json.RawMessage) error // 可选附加校验（自定义 key 的类型/值域）
}
```

构造期校验：`Key` 非空/长度 ≤128/字符集（沿用 `isKeyByte`，前缀族允许末尾 `.`）；`Kind` 必须已知；非 Prefix 的 key 不可重复、不可覆盖内置；`Prefix=true` 仅允许内置（自定义前缀不支持，避免开放命名空间）；`Default` 若给出必须通过该 spec 的校验；`Validate` 若给出与内置校验两者都跑。

| key（目录项） | Kind | Default（seed） | 校验 | 当前/已知消费方 |
|---|---|---|---|---|
| `auto_refund_enabled`（`KeyAutoRefundEnabled`） | bool | **`false`**（建议；见 §7-R3） | JSON bool | `assembly.autoRefundEnabled`（`slice1.go:538-549`）：缺/非法/失败 → disabled（fail-closed，既有） |
| `email_domain_whitelist`（`KeyEmailDomainWhitelist`） | strings | **`[]`**（建议） | JSON 字符串数组；元素 trim 后非空（大小上限仍为 T2.6 accepted debt，本批不加） | `identityMail.EmailAllowed`（`slice1.go:739-768`）：**改为缺 key/非法 → 返回 error（fail-closed）**；存在且空数组 = 不限制（沿用当前语义，写进注释/README）；见 §7-R3 |
| `allow_user_s3`（`KeyAllowUserS3`） | bool | `false` | JSON bool | S1 **无消费**（accepted debt；只进目录/管理写） |
| `sms_email_registration`（`KeySMSEmailRegistration`） | bool | `false` | JSON bool | `RegistrationGate`（`slice1.go:297-303`）：缺 → false（closed）；非法 → error；既有 |
| `workbench.enabled`（新常量 `KeyWorkbenchEnabled`） | bool | `false` | JSON bool | S1 **无消费**（S2/W5-5 使用；只进目录） |
| `storage.system` | storage | 无（不 seed） | JSON 对象 `{bucket, endpoint?, cdn_base_url?}`；`bucket` 非空；未知字段拒绝 | `assembly.systemLookup`（`slice1.go:882-891`） |
| `storage.setting.<id>`（`Prefix=true`, Key=`storage.setting.`, 后接 `[a-z0-9_-]{1,64}`） | storage | 无（不 seed） | 同上 + id 规则（沿用 `isStorageSettingKey`） | `assembly.lookupFromPolicy(policy,"storage.setting.")`（`slice1.go:856-863`） |

- **7 条目录项** = 5 个业务开关常量（4 个既有 + `workbench.enabled`）+ `storage.system` + 1 个前缀族；`storage.*` 的 JSON 形状与 `assembly.storageSettingValue`（`bucket/endpoint/cdn_base_url`）一致，**单一真源**：校验器/默认值都在 `policysettings`；`assembly` 只解码。
- `Deps.Keys` 供 S2/W5-5 加 `workbench.image_enabled`/超时/并发等自定义 key（在 assembly 构造期传入）；不得覆盖内置 key；自定义 key 也必须带 `Kind`（或 `Validate` + `Kind:"json"`）。
- `Deps.Validate` **删除**：其唯一作用（全局附加校验）由 `KeySpec.Validate` 取代（单一校验入口）；`contracttest.Memory.Validate` 移除；`TestValidate_IsAnAdditionalGate` 改写成 `TestSettings_CustomKeyDefinitionAccepted` 的一部分。
- `Deps.Version` / `Version` 接口 / `VersionKey` / `VersionBroadcastEnabled` / `ErrVersionUnavailable` **建议删除**（无订阅者，§7-R8）；若保留则目录/计数按 §2.2 的 21/3。

### 4.2 Revision CAS 形状

- **DB**：`00013_policysettings.sql`：`ALTER TABLE system_settings ADD COLUMN revision BIGINT NOT NULL DEFAULT 1;`（既有行=1；SQLite/PG 同 DDL）。
- **DTO**：`api.Setting` 加 `Revision int64`（JSON 输出 `revision`）；`Get`/`Snapshot`/`Set`/`Seed` 均带 revision。
- **Store（外层）**：`Store.Set(ctx, actorID, key string, rawJSON json.RawMessage, expectedRevision int64) (Setting, error)`（替换原 3 参 `Set`；所有调用点：HTTP handler、assembly 测试、contracttest 一并改）。
  - `expectedRevision == 0`：**仅新建**。`INSERT INTO system_settings(key,value_json,updated_by,created_at,updated_at,revision) VALUES(...,1) ON CONFLICT (key) DO NOTHING`；`RowsAffected()==0` → `api.ErrRevisionConflict`（"键已存在，请带回当前 revision 重试"）。`ON CONFLICT DO NOTHING` 在 SQLite/PG 语义一致，无需解析驱动错误。
  - `expectedRevision > 0`：`UPDATE system_settings SET value_json=?, updated_by=?, updated_at=?, revision=revision+1 WHERE key=? AND revision=?`；`RowsAffected()==0` → `api.ErrRevisionConflict`（可能是没这行，也可能是 revision 过期；统一 conflict，不回显现状）；成功 → 读回该行（新 revision=expected+1）返回 `Setting`。
  - `expectedRevision < 0` → `api.ErrInvalidValue`（或新增 invalid 分类，不新增错误符号）。
  - 两条 SQL 都在**同一事务**里执行并附带审计（§1.3）：`DB.Atomic` 内写行 → `then(tx)` → commit；任一步失败 rollback。
- **Module**：`Set` 校验 → `Values.Set(ctx, setting, expectedRevision, then)` → 返回 `Setting`（含新 revision）→ 不再广播。
- **HTTP**：`PUT /admin/settings/{key}?expected_revision=N`（缺省 `0` = 仅新建；在 query 上，不破坏 raw JSON body 的既有形状）；200 返回 `{"status":"stored","key":key,"revision":N}`；`ErrRevisionConflict` → **409** `{"code":"policysettings.conflict","message":"setting revision is stale"}`（`errclass.ClassConflict` 已映射 409）；`expected_revision` 非整数/负 → 400。`GET /admin/settings?key=` 的 `settingBody` 加 `revision`。
- **并发**：两请求同带 revision=1 → 一个成功（revision→2），另一个 `RowsAffected()==0` → 409；SQLite 单写者串行化、PG 行锁由 UPDATE 条件保证（无需 `FOR UPDATE`/advisory lock）。
- **测试**：`TestSet_RejectsWrongType`、`TestSet_ConcurrentRevisionConflict`、`TestSettings_CustomKeyDefinitionAccepted`（PRD 名保留）；新增 `TestSet_CreateRequiresAbsentRow`、`TestSet_StaleRevisionConflicts`、`TestSet_RevisionIncrements`、`TestGet_ReturnsRevision`、`TestServeHTTP_WriteConflictIs409`、`TestPG_Live_PolicysettingsRevisionCAS`（VM PG17：并发两个同 revision 更新，恰一个成功；同 SQLite 文件并发亦一条成功）。

### 4.3 默认值与 seed

- 默认值 = 上表 `Default`。`Module.SeedDefaults(ctx) (int, error)`：对每个 `Default != nil` 的精确 key 调 `Values.Seed(ctx, setting)`（`INSERT ... ON CONFLICT (key) DO NOTHING`，`updated_by="system:seed"`，`revision=1`，`created_at/updated_at=Now`）；只补缺、**不覆盖**管理员改过的行（存在 → 0 行，不更新）；重复调用返回 0；并发多实例安全（唯一 PK + DO NOTHING）。
- 调用点：`assembly/slice1.go` 的 `wirePolicysettings` 之后 / `BuildSlice1` 内（lead 在 W4-4 接入，构造后、启动维护前）调一次 `policy.SeedDefaults(ctx)`；失败 → `BuildSlice1` 返回 error（fail-closed，不启动半配置服务）。测试：`TestSeedDefaults_IsIdempotentAndDoesNotOverwrite`（`Seed` 两次只插首个；管理员改值后 `Seed` 不再改）、`TestSeedDefaults_SeedsOnlyCatalogDefaults`（5 个 bool/strings 行、storage 不 seed）、`TestSlice1_SeedsPolicysettingsDefaults`（assembly 真实 SQLite）。
- `topup_products` / `referral_profiles`：**PRD 未给任何种子内容**（`docs/legacy-s1-2` 没有 billing 域文档；`grep topup_products|referral_profiles` 仅命中 migration 与 SQLite 测试）。本计划**不编造**商品（id/name/amount/price/stock…）或返佣比率（commission_bps 等）。建议：W4-4 只做 policysettings seed（上表）；`TestSeedProducts` **不实现**，作为 §7-R2 的待拍板项；若 lead 提供目录/比率，再在 W4-4 补 `billingstore` seed 方法（billing 无 public `Shop` 写；需 `billingstore.S` 新方法，assembly 调用；`api` 预算无需新增符号）与 `TestSeedProducts`。
- seed 不写审计（系统动作，非管理员动作）；`Seed` 不走 `Set` 的 CAS/审计。

### 4.4 缺失/非法 fail-closed 消费矩阵

| 消费方 | 缺失 | 非法（坏 JSON/错类型） | 备注 |
|---|---|---|---|
| `Feature(key)`/`List(key)`/`Limit(key)`（`module.go`） | `ErrMissingKey` | `ErrInvalidValue` | 既有行为；snapshot 已 fail-closed（`snapshot/internal`） |
| `autoRefundEnabled`（assembly） | → `false`/disabled | → `false`/disabled | 既有 fail-closed；开关默认 `false` 与 seed 一致 |
| `RegistrationGate`（assembly） | → `false`（closed） | → error（identity 侧 503/unavailable） | 既有；seed 后应存在 |
| `EmailAllowed`（assembly） | **改为 error（拒绝）** | **改为 error（拒绝）** | 现为缺 key→allow all（`slice1.go:745-747`）——W4 改 fail-closed；空数组仍=不限制 |
| `storageSettingByKey`（assembly） | `ok=false`（未配置，调用方走 fallback/失败） | error（`ClassInternal`） | 目录校验后新写入不会非法；旧坏行仍 fail-closed |
| `Store.Get`（HTTP 读） | `ErrMissingKey` → 404 | 原样返回 raw（`Get` 不做类型解析） | 既有语义保留 |

---

## 5. D5 — audit 覆盖、字段、脱敏与回滚

### 5.1 `Entry` 字段与存储（`00012_audit.sql`）

`api.Entry` 在现有 `ID/ActorUserID/Action/TargetType/TargetID/Summary/Metadata/CreatedAt` 上新增：
- `Reason string`（json `reason`）——管理员请求的说明（`memo`/`note`）；空允许；
- `RequestID string`（json `request_id`）——**每次治理动作由业务 Module 的 `NewID()` 生成的 UUIDv7**；审计查询/排障的关联键；`/admin/audit` POST 可由调用方提供；
- `TraceID string`（json `trace_id`）——S1 无跨进程 trace 传播：**无上游值时 = RequestID**（单动作即一条 trace）；`/admin/audit` POST 可带调用方 trace；不伪造 W3C trace。
- 校验（`internal.Prepare`）：`Reason` trim 后按摘要同规则 scrub + **500 rune** 截断；`RequestID/TraceID` trim，长度 ≤128（超长 → `ErrInvalidEntry`）；`Summary` 由「>512 字节拒绝」改为「trim + 文本脱敏 + 500 rune 截断（不截半个 rune）」；`Action ≤128`、`TargetType ≤64`、`TargetID ≤128` 既有不变。
- **脱敏文本规则**（`foundation/redact` 新增 `Text(string) string`；`journal/internal` 对 `Summary`、`Reason` 调用）：`Bearer <token>` → `Bearer [REDACTED]`；`(token|access_token|refresh_token|session_token|secret|client_secret|api_key|apikey|password|passwd|authorization|cookie)\s*[=:]\s*\S+` → `key=[REDACTED]`；`http(s)://…` 去 query/userinfo（可复用 `redact.URL`）；再截断 500 rune。
- **metadata key 脱敏**：`redact.Scrub`（assembly 已注入）为准；内置 fallback 与它统一：小写化并把 `-`/空格并成 `_`；命中 `authorization,cookie,password,passwd,secret,token,access_token,refresh_token,session_token,id_token,api_key,apikey,url,dsn,credential,credentials,private_key,client_secret,secret_key,api_secret` 或包含 `token`/`secret`/`password`/`credential` → `[REDACTED]`。`session_token` 现被 `redact.Scrub`（contains token）覆盖，但 audit 内置 fallback 的 `api_key` 集合与 `redact.Scrub` 不完全一致（如 `apikey`、`passwd`）——**统一为一个实现**（`foundation/redact.Scrub`），删除 audit 自己的第二份 `isSensitive` 列表（声明单一真源）。
- **不记**：raw request body、存储设置值（`storage.*` 的 bucket/endpoint/签名 URL）、API key/secret/签名、兑换码明文、支付回调 raw body；hooks 的 `Metadata` 只放金额/数量/状态类字段（见 5.2）。
- 迁移 `00012_audit.sql` 加 3 列（默认 `''`，既有行安全）；`INSERT`/`SELECT`/`Scan` 相应扩列；`store.Page` 往返新字段；`audit` 仍只有 `Insert`/`InsertTx`/`Page`，无 UPDATE/DELETE。

### 5.2 覆盖清单（5 个 hook；均在 W4-1/W4-2 lane 内，assembly 注入由 lead）

| # | 动作（hook 点） | Action | Target type / id | Actor | Summary（≤500 rune，自动截断） | Reason | Metadata（已脱敏键集；不含敏感值） | RequestID/TraceID |
|---:|---|---|---|---|---|---|---|---|---|
| 1 | billing `Module.AdminGrant`（`wallet.grant` → `Ledger.ApplyThen`） | `billing.admin_grant` | `billing_user` / `userID` | `actorUserID` | `admin grant <amount> microcredits to <userID>`（负数即扣减，金额带符号） | `memo` | `amount_microcredits`（字符串）、`user_id` | `newID()` / 同值 |
| 2 | billing `Module.AdminResolve`（`order.settle` 或 `order.refund` → `Orders.CommitTransitionThen`） | `billing.admin_resolve` | `billing_order` / `orderID` | `actorUserID` | `admin resolve <action> order <orderID> amount=<amount>` | `note` | `admin_action`（settle/refund）、`amount_microcredits`、`order_id` | 同上 |
| 3 | billing `Module.CreateRedeemBatch`（`wallet.batch` → `Shop.PublishBatchThen`） | `billing.redeem_batch_create` | `redeem_batch` / **预生成 batchID** | `actorUserID` | `create redeem batch <count> codes x <amount> microcredits` | `note` | `count`、`amount_microcredits`、`batch_id`（**不含 codes**） | 同上 |
| 4 | policysettings `Module.Set`（`Values.Set(..., then)`，含 CAS） | `policysettings.set` | `system_setting` / `key` | `actorID` | `set <key> revision <newRev>`（**不含 value**） | 空（API 无 reason 入参；字段存在） | `key`、`revision` | 同上 |
| 5 | assets `deletion.Delete`（`DeleteResourceRowThen` 同一事务；`RetryDue` 同路径） | `assets.resource_delete` | `asset_resource` / `resourceID` | `userID`（RetryDue 用 job.UserID） | `delete resource <resourceID>` | 空 | `resource_id`（可选 `size_bytes`） | 每次成功删行 1 个 `newID()` |

- **同一请求多资源 / 同事务**：`DeleteResources` 每个成功删行的 resource 各写一条（同一 operator 动作的多个 target 天然是独立行）；`batch` 的 `batchID` 在 Module 预生成并写入 `WalletCommand.BatchID`（`wallet.batch` 用传入值，空时自分）；`AdminResolve` 的 refund 分支不经 `Module.Refund`；`Module.AdminGrant`/`AdminResolve`/`CreateRedeemBatch` 的**直接 Module 调用**也审计（它们本就是 admin-only 方法；测试构造时用 fake audit）。
- **明确不覆盖（W4-2 不做，写 debt / 待 lead 裁定，§7-R5）**：
  - billing 其它 HTTP admin-gated 写：`reserve`、`running`、`settle`（`usage_settle` 走 `OrderManager.Settle`）、`restore`、`refund`（`Module.Refund`，与自动退款共用 → 需区分 actor）、`uncertain`；其中 `Restore`/`Refund` 可按同一 `Then` 机制补，但不在 PRD 点名的 3 项内，需 lead 裁定是否本批纳入。
  - 自动退款（maintenance `ApplyRefund`）：系统动作、非管理员动作 → 不写 admin audit（若要审计系统动作另立 action/actor 规范）。
  - 维护性删除重试（`RetryDeletions` 的 `DeleteResourceRowThen` 若由 `deletion.RetryDue` 触发 → 会写一条 actor=job.UserID 的 `assets.resource_delete`；这是有意让「最终真正删除」有审计，**不计为管理员动作**）。
  - identity：当前**没有任何管理员管理动作**（无 admin 用户管理/停用/改角色 surface；`Register`/`RegisterVerified` 的 bootstrap admin 是自助注册，不是 admin 写）；0 hook。`Sweep` 是维护 job，不是审计写。
  - `channeladmin` / `logicalmodel`：**本仓不存在**（`backend/capability` 仅 assets/audit/billing/identity/policysettings）；S2 落地时必须用同一 `auditapi.Recorder.AppendTx` 形状接入 —— 写进 W5/S2 合同，不是 W4 代码 debt。
  - `/admin/audit` POST 手工追加：保留（actor 被服务端覆盖，防伪造）；审计它本身会递归 → 不做审计。

### 5.3 精确测试名（D5）

- `TestAdminGrant_WritesAuditInSameTx`、`TestAdminResolve_WritesAuditInSameTx`、`TestCreateRedeemBatch_WritesAuditInSameTx`（+对应 `*_AuditFailureRollsBack` / `TestDeleteResources_AuditFailureKeepsResourceRow` / `TestPolicysettingsSet_AuditFailureRollsBack`）
- `TestPolicysettingsSet_WritesAudit`、`TestPolicysettingsSet_AuditRecordsNoValue`（摘要/metadata 不含 raw value）
- `TestAuditRedactsSessionToken`（metadata 含 `session_token`/`api_key`/`secret`/`password`/`authorization`/`cookie` → 全 `[REDACTED]`；`session_id`/`user_id` 等非敏感保留；`TestAuditRedactsSensitiveKeys` 可并入）
- `TestAuditSummary500RunesTruncate`（600 个汉字 → 500 rune、UTF-8 合法）
- `TestAuditSummaryRedactsInlineToken`（summary 含 `session_token=abc` / `Bearer x` → 脱敏）
- `TestAudit_NoGhostOnFailedBusinessWrite`（如 AdminGrant 非法金额/幂等冲突 → 0 audit）
- `TestBillingAdmin_NonAdminForbiddenWritesNoAudit`（HTTP 403 → 0 审计）
- `TestAuditEntry_RequestTraceReasonRoundTrip`（SQLite 实库写入/读回三列；`TestInsert_Page_RoundTripsEveryColumnOnARealDatabase` 扩列）
- `TestAuditPrepare_RejectsLongRequestID`、`TestAuditPrepare_TruncatesLongSummaryInsteadOfRejecting`（更新原 `TestPrepare_RequiresIdentityFields` 去掉「>512 拒绝」用例）
- `TestAuditStore_InsertTxCommitsAndRollsBackWithCaller`；PG：`TestPG_Live_AdminGrantAuditSameTx`、`TestPG_Live_AdminGrantAuditFailureRollsBack`。
- 回归：`audit/surface/http` 既有测试更新 fake `AppendTx` 后全绿；`TestServeHTTP_AppendsEntry` 支持新字段。

---

## 6. W4 task 拆分（5 个父任务 / 18 个可领取子任务）

### 6.1 总表

| 子任务 | 父 | Owner lane | 依赖 | 写域（精确） | 时间盒 | Done 判据（测试 / 命令） |
|---|---|---|---|---|---|---|
| **T2.1** neutral tx + audit 契约/store | W4-2 | `lane/w4-settings-audit` | W4-0；F1 | `backend/foundation/tx/**`（新）；`backend/capability/audit/**`；`backend/migrations/00012_audit.sql` | 1.5h | `go test ./foundation/tx ./capability/audit/... -count=1`；`TestAuditStore_InsertTxCommitsAndRollsBackWithCaller`、`TestAuditSummary500RunesTruncate`、`TestAuditRedactsSessionToken`、`TestAuditSummaryRedactsInlineToken`、`TestAuditEntry_RequestTraceReasonRoundTrip`；`arch` 0 |
| **T1.1** policysettings api/目录/CAS 类型 | W4-1 | 同 lane（串行先做） | W4-0 | `backend/capability/policysettings/api/**`；`policysettings/module.go`；`policysettings/store/**`；`backend/migrations/00013_policysettings.sql` | 1.5h | `go test ./capability/policysettings/... -count=1`；`TestSet_RejectsWrongType`、`TestSet_ConcurrentRevisionConflict`、`TestSettings_CustomKeyDefinitionAccepted`、`TestSeedDefaults_IsIdempotentAndDoesNotOverwrite`、`TestSet_CreateRequiresAbsentRow`、`TestGet_ReturnsRevision`；`arch` 0 |
| **T1.2** policysettings HTTP + audit hook | W4-1 | 同 lane | T1.1, T2.1 | `policysettings/surface/http/**`；`policysettings/module.go`（审计段）；`policysettings/api/deps.go`（`Audit` 字段） | 1h | `TestPolicysettingsSet_WritesAudit`、`TestPolicysettingsSet_AuditFailureRollsBack`、`TestServeHTTP_WriteConflictIs409`；`TestPolicysettingsSet_AuditRecordsNoValue`；`go test ./capability/policysettings/...` |
| **T1.3** policysettings PG live + fake 清理 | W4-1 | 同 lane | T1.1/T1.2 | `policysettings/store/pg_live_policysettings_test.go`（新，`pg_live` tag）；`policysettings/api/contracttest/**`；`policysettings/module_test.go`/`contract_test.go` | 0.5h | VM `go test -tags pg_live ./capability/policysettings/store -run '^TestPG_Live' -count=1 -v` 全 PASS；SQLite 并发冲突仍 PASS |
| **T2.2** billing 三 hook + 端口 | W4-2 | 同 lane | T2.1 | `capability/billing/api/{contract,deps}.go`；`billing/module.go`；`billing/wallet/wallet.go`；`billing/order/order.go`；`billing/store/store.go`；`billing/*_test.go`、`billing/api/contracttest/**`、`billing/*/*_test.go` 的 fakes | 2h | `TestAdminGrant_WritesAuditInSameTx`、`TestAdminResolve_WritesAuditInSameTx`、`TestCreateRedeemBatch_WritesAuditInSameTx` + 各自 `*_AuditFailureRollsBack`、`TestAdminGrant_NonAdminForbiddenWritesNoAudit`、`TestAdminGrant_ValidationFailureWritesNoAudit`；`go test ./capability/billing/... -count=1`；`-race` |
| **T2.3** assets delete hook | W4-2 | 同 lane | T2.1 | `capability/assets/api/deps.go`、`assets/module.go`、`assets/store/store.go`、`assets/deletion/deletion.go`、`assets/api/contracttest/**`、`assets/deletion/deletion_test.go` 的 fake | 1h | `TestDeleteResources_WritesAuditInSameTx`、`TestDeleteResources_AuditFailureKeepsResourceRow`；`go test ./capability/assets/... -count=1` |
| **T2.4** billing/assets PG live | W4-2 | 同 lane | T2.2/T2.3 | `backend/assembly/pg_live_governance_test.go`（新，`pg_live`） | 0.5h | VM `go test -tags pg_live -p 1 ./assembly -run '^TestPG_Live_(AdminGrant|Policysettings|AssetsDelete)' -count=1 -v` 全 PASS |
| **T3.1** maintenance runtime core | W4-3 | `lane/w4-runtime` | W4-0；F1 | `backend/assembly/maintenance.go`（新）；`backend/assembly/maintenance_test.go`（新） | 1.5h | `TestMaintenanceRuntime_RunOnceContinuesAfterFailure`、`_StopOnContextCancel`、`_LeaseExclusion`、`_FailureBacksOff`、`_RunsEachJobInitially`、`_JobTimeoutCancelsJob`；`go test ./assembly/... -count=1`；`arch` 0 |
| **T3.2** 8 个 job wiring | W4-3 | 同 lane | T3.1 | `backend/assembly/maintenance.go`；`backend/assembly/maintenance_jobs_test.go`（新） | 1.5h | 逐 job 测试名（§3.2）；`TestMaintenance_BillingAutoRefundScansAndApplies`、`TestMaintenance_CloseExpiredOrdersRuns`、`TestMaintenance_BillingReconcileUsesConfiguredTimezone`、`TestMaintenance_IdentitySweepDeletesOldEmailLogs`、`TestMaintenance_RetryDeletionsRuns`、`TestMaintenance_DrainOffloadsRuns`、`TestMaintenance_BackfillProbeRuns`、`TestMaintenance_PatrolIsReadOnly` |
| **T3.3** main 启停 + threshold/timezone 配置 | W4-3 | 同 lane | T3.1 | `backend/cmd/server/main.go`；`backend/cmd/server/infra/config.go`（+`config_test.go`）；`backend/cmd/server/maintenance_wiring_test.go`（新） | 1h | `go test ./cmd/server/... -count=1`；`TestMaintenanceRuntime_StartupTriggersJobAfterGraphBuild`（或等价 `TestStartMaintenance_...`）；`TestThresholdsFromConfig`；`TestLoadConfig_*`；`arch` 0 |
| **T3.4** runtime PG/全量窄回归 | W4-3 | 同 lane | T3.2/T3.3 | `backend/assembly/*_test.go` | 0.5h | `go test -race ./assembly/... ./cmd/server/... -count=1`；F2 全量由 lead |
| **T4.1** config/timezone/threshold 收口 + stable keys | W4-4 | lead（runtime lane 交 config 部分） | T3.3 | `backend/cmd/server/**`；`backend/assembly/slice1.go`（注入/seed 调用）；`backend/assembly/slice1_wiring_test.go` | 1.5h | `TestServer_RejectsMissingStableKeysInProd`（或 `TestLoadConfig_RejectsMissingStableKeys`）、`TestThresholdsFromConfig`、时间区日界回归；`go test ./cmd/server/... ./assembly/...` |
| **T4.2** policysettings seed 接线 + seed 测试 | W4-4 | lead | T1.1/T1.2 | `backend/assembly/slice1.go`（`wirePolicysettings`/`BuildSlice1` 调 `SeedDefaults`）；`assembly/slice1_wiring_test.go` | 0.5h | `TestSlice1_SeedsPolicysettingsDefaults`、`TestSeedDefaults_IsIdempotentAndDoesNotOverwrite`（assembly 级） |
| **T4.3** 依赖注入（Audit → billing/policy/assets） | W4-4 | lead | T2.2/T2.3/T1.2 | `backend/assembly/slice1.go`（`wireAudit`/`wirePolicysettings`/`wireBilling`/`wireAssets` 传 `Audit: auditModule`；`wirePolicysettings` 去掉 Version/kv 参数若 R8 通过）；`assembly/*_test.go` 的 2 个直接 `billing.New` 构造 | 0.5h | `TestSlice1_GovernanceAuditWired`（真实 SQLite：admin POST grant → audit 行出现；policy PUT → audit 行）；`go test ./assembly/... -count=1` 全绿 |
| **T4.4** topup/referral seed（条件任务） | W4-4 | lead | **R2 拍板** | `capability/billing/store/**`（seed 方法）、`assembly/slice1.go`、tests | 0.5–1h（若拍板） | `TestSeedProducts`；否则只写 debt 记录，不实现 |
| **T5.1** W4 集成 + independent review + F2 | W4-5 | lead | W4-1..4 | 合并 lane；`docs/API.md`/README；review 只修阻塞项 | 2h + gate | 本地 `go test ./... -count=1`、`go vet ./...`、`go run ./scripts/arch`、相关 `-race`；VM 全量 + 全部 `pg_live`；W4 退出测试（admin 写→audit 行、rollback 无审计、非 admin 403、settings 错类型 400/CAS 409、maintenance 启动实跑、时区/稳定 key、seed 幂等） |

> 子任务计数：T2.1–T2.4（4）+ T1.1–T1.3（3）+ T3.1–T3.4（4）+ T4.1–T4.4（4）+ T5.1（1）= **16 个可领取子任务**（T4.4 为 R2 条件任务）；另 W4-0（本文件）已完成。父任务为 W4-1..W4-5 五个。

### 6.2 并行/串行与时间盒

- **可并行**（F1 之后、W4-0 已落盘）：
  - `lane/w4-settings-audit`：按 **T2.1 → T1.1 → T1.2 → T2.2 → T2.3 → T1.3/T2.4** 串行（同一 worktree，单 writer；audit 契约必须先于 policy/billing hook，policy API 变更先于 billing 改 `Command`? 无跨域依赖，仅同 lane 顺序）。总时间盒 4h（roadmap lane 合计 4h；本计划实际估算 6–7h → 见 §7-R7 的裁剪顺序：先做 T2.1、T1.1/T1.2、T2.2 的 AdminGrant/AdminResolve，`CreateRedeemBatch`/assets/PG live 若到时未完成，**不报完成**、如实报告并顺延到 W4-5 前的 fix round）。
  - `lane/w4-runtime`：T3.1 → T3.2 → T3.3 → T3.4，与 settings-audit **完全并行**，写域不重叠：runtime 只写 `assembly/maintenance*.go`、`cmd/server/**`；不碰 policysettings/audit/billing/assets。`cmd/server/main.go` 的 maintenance 启动段与 W4-4 的 config 段同文件 → 由 runtime lane 写、lead 在 T4.1 复核/收口（同一 phase 的 `cmd/server` 只有 runtime lane 一个 writer，lead 只在合并后改）。
  - **不可并行**：`assembly/slice1.go`（lead 单 writer：T4.1–T4.4）、`migrations/**`（settings-audit lane 单 writer：T2.1/T1.1 两个文件）、`docs/API.md`/README（lead T5.1）、`backend/scripts/arch/**`（无人可改）。
- **依赖/门禁**：W4 任何 code lane 在 F1 绿后启动；`go run ./scripts/arch` 每次提交前必须 0；W4-0 必须先落盘（本文件）。F1 之前不改代码。
- **时间盒**：W4-1 3h（T1.1–T1.3 = 3h）；W4-2 4h（T2.1–T2.4 = 4.5h，roadmap 允许与 W4-1 合计 4h lane timebox → 实际按 §7-R7 裁剪）；W4-3 4h；W4-4 3h；W4-5 2h + gate。Phase 1 总 ≤8h（roadmap）；如超时汇报当前状态并缩范围。
- **打回条件**：`arch` 非 0；PG live 未跑/失败却宣称兼容；用 `TestNotifyRetry` 纯函数测试冒充 notify job 已调度；把 `Deps.Audit == nil` 时静默无审计当通过；改了 `scripts/arch` 预算/白名单。

### 6.3 共享文件与单一 writer

| 共享文件 | P1 writer | 说明 |
|---|---|---|
| `backend/assembly/slice1.go` | **lead**（T4.1–T4.3） | Audit 注入（audit→policy/billing/assets）、`SeedDefaults` 调用、`wirePolicysettings` 签名（若删 Version 则去掉 kv/publisher）、assembly 测试注入；lane 不碰 |
| `backend/cmd/server/main.go` | **`lane/w4-runtime`**（T3.3），lead 合并后 T4.1 复核 | maintenance 启停 + config 阈值/location 注入；W4-4 同文件改动由 lead 在 runtime 合并后做；若并行冲突，以 runtime 先合入为准 |
| `backend/cmd/server/infra/config.go` | `lane/w4-runtime`（T3.3） | thresholds env、Timezone Location；stable keys 校验可在 T4.1 由 lead 同文件收口（runtime 合并后） |
| `backend/migrations/**` | **`lane/w4-settings-audit`**（T2.1 `00012_audit.sql`；T1.1 `00013_policysettings.sql`） | 两个文件同 lane 单 writer；`ownership.txt` 不改（无新表）；lead 不另写迁移 |
| `backend/assembly/maintenance*.go` | `lane/w4-runtime` | 新文件；lead 不写 |
| `backend/cmd/server/maintenance_wiring_test.go` | `lane/w4-runtime` | 新文件 |
| `docs/API.md`、`README.md`、`AGENTS.md`、`docs/superpowers/plans/**` | **lead**（T5.1；本 W4-0 文件除外） | lane 只交清单 |
| `backend/scripts/arch/**` | 无人 | 不改 |
| `backend/assembly/billing_thresholds_internal_test.go`、`backend/assembly/registration_wiring_test.go` | **lead**（T4.1/T4.3） | 两处既有测试用 `policy.Set(ctx, actor, key, json.RawMessage(...))`（4 参）且**故意写错类型**（`"yes"` / `"not-a-boolean"`）来测读侧 fail-closed（`billing_thresholds_internal_test.go:68,76,94`；`registration_wiring_test.go:323,342`）。W4-1 后 `Set` 变为 5 参（+expectedRevision）且类型校验会拒绝错类型 → 该两处需改为：直接向 SQLite `system_settings` 写坏 JSON 行（raw SQL）来保留读侧 fail-closed 断言；合法写用新签名（首写 expected=0，再次写带当前 revision）。assembly 编译/语义恢复是 T4.3 的 done 判据。 |

---

## 7. 风险、未决与需 lead/用户拍板项

- **R1 — `billing_notify_retry` 不可调度（blocker，需拍板）**：§3.3 实证：表/列/internal helper 有，store 读写、public 方法、收件箱写入全无；仅 re-export 不够。**建议**：W4 把 job 列为 blocked/debt（不注册、不写"已调度"），另立任务；若要本批做，追加 W4-6（2–4h + PG live + inbox 写入时机/幂等），W4 总时间盒需重新授权。
- **R2 — `topup_products`/`referral_profiles` 种子值未定义（需拍板）**：PRD 要「默认种子幂等」但未给商品目录/返佣比率，`legacy-s1-2` 无 billing 域可依据；本计划不编造。**建议**：W4-4 只做 policysettings 5 条默认 seed；`TestSeedProducts` 不实现，等 lead 给目录后再做 T4.4（billing store seed 方法 + 真实 SQLite/PG 测试）。
- **R3 — 开关默认值与白名单语义（需拍板，未答复按建议）**：
  - `auto_refund_enabled` seed 默认建议 `false`（保持当前「缺失→disabled」；管理员显式开启后自动退款才跑）。若产品要「默认开」，改 true 并在 README 写清。
  - `email_domain_whitelist` 默认 `[]`；**空数组 = 不限制**（沿用现状）；**缺 key/非法 → error（fail-closed）**（当前缺 key→allow all，会被 W4 改掉；seed 后正常路径总有行）。若要求缺 key 也放行，则与 PRD fail-closed 冲突，需裁定。
  - `sms_email_registration=false`、`allow_user_s3=false`、`workbench.enabled=false`；`storage.*` 不 seed（未配置=未配置）。
- **R4 — `BASHART_TIMEZONE` 与 `PaidOn` 的 UTC 日界不一致（需拍板）**：当前 `config.Timezone` 仅校验+日志；`billing/store.PaidOn` 用 `substr(updated_at,1,10)` = **UTC 日**（`store.go:982-1013`），`Reconcile(day)` 的 `day` 由调用方给。W4 计划：maintenance `billing_reconcile` 用 `now.In(location).AddDate(0,0,-1).Format` 得业务日前一日；**若 `PaidOn` 仍按 UTC 日，两者在非 UTC 时区会错位**（如 Asia/Shanghai 00:00–08:00 的已付单归到前一天）。**建议**：W4-4 把 `PaidOn` 改为按业务日边界（`[local midnight, next local midnight)` 转 UTC）过滤——需要改 `Payments.PaidOn` 端口/ SQL（billing store；在 W4-4 lead 自己的时间盒/或转 W5-1），并加 `TestPG_Live_PaidOnUsesBusinessDay` + SQLite 等价；若时间盒不够，**退路 = maintenance Reconcile 暂用 UTC 日前一日**（那就只做到「时区进 clock/调度」，README 明确写未覆盖 on-call 语义）——不能让两套日界同时存在而不写清。
- **R5 — admin 审计覆盖边界（需拍板）**：PRD「全部补齐（至少 grant/resolve/redeem batch、policysettings set、assets delete、channeladmin/logicalmodel 管理写）」。当前仓 admin-gated billing 写还有 reserve/running/settle/usage_settle/restore/refund/uncertain（`billing/surface/http/handler.go:391-473`）；本计划仅覆盖点名的 3 项 + policy + assets。**建议**：W4-2 先做 5 项；把其余 7 个 admin 写列为 W4 debt（`AUDIT-1`），其中 `Restore` 可低成本纳入（同一 `Then` 机制），`Refund` 需区分 auto/HTTP actor。`channeladmin`/`logicalmodel` 当前不存在 → W5/S2 合同要求「管理写必须用 `auditapi.Recorder.AppendTx`」，不是 W4 可 hook。
- **R6 — identity 管理动作**：当前 identity **没有任何 admin 管理写**（无用户管理/停用/改角色 surface；首账号 bootstrap 是 `RegisterVerified` 自助路径）。W4-2 对 identity 0 hook；`Sweep` 走 maintenance。若 lead 认为 bootstrap 首 admin 也需审计，需另立 action 语义（本计划不做）。
- **R7 — W4-2 lane 4h 时间盒偏紧**：Option B 涉及 audit 契约、billing 4 个端口方法 + fakes、policysettings CAS、assets row-delete hook。裁剪顺序（到时未完成必须如实报）：① T2.1 audit 契约/store + T1.1 目录/CAS + T1.2 policy hook + T2.2 AdminGrant/AdminResolve；② CreateRedeemBatch + assets；③ PG live。不得把未实现的 hook 写成完成；F2 前补齐。
- **R8 — `Version` 广播删或接**：`policyVersionPublisher.Publish(ctx, VersionKey)` 走 Redis Publish，全仓无订阅者（code reading）；每次 `Set` 成功后发布但无效果。**建议删除**（净 −1 接口、−2 符号，正好抵消新增；减少误导）。若 lead 要保留，则 policysettings 预算为 21 符号/3 接口（仍合法），但需在 README 把「广播无人消费」写成已知事实；**不要**保留却暗示有消费者。
- **R9 — `Deps.Audit` 必填 vs 可选**：建议 `billing.New`/`policysettings.New`/`assets.New` 对 `Audit == nil` **构造期报错**（fail-closed），并要求 contracttest/fakes 提供 recorder stub；assembly 的 2 个直接 `billing.New` 测试构造由 lead T4.3 补 recorder。若为了 lane 期间保持 assembly 编译而选 optional：则 nil 时治理写必须返回 classified error（不能静默无审计），并由 `TestSlice1_GovernanceAuditWired` 兜底。推荐前者。
- **R10 — 验收环境**：F2 的 PG17 live（`BASHART_TEST_PG_DSN`，VM）是硬门禁（§1.3 ⑥）；本地 SQLite 一律保留对应测试。PG 不可用 → 报阻塞，不宣称通过。
- **R11 — 已接受、不在 W4 重开**：`allow_user_s3` 无消费（仅进目录）、T2.6 白名单上限/验证码窗口/cookie 等、`noReferences`、真视频转码、远端 head 读端口；`UserStorageSetting/userStorageLookup` 清理属 W3-C2；W5-3 才做 caller-owned transaction（本计划只给 `tx.Tx`）。

---

## 8. PRD/roadmap 验收名 → W4 本计划映射

| PRD/roadmap 名字 | 本计划落点 |
|---|---|
| `TestSet_RejectsWrongType` | T1.1（policysettings module/store + HTTP 400） |
| `TestSet_ConcurrentRevisionConflict` | T1.1（SQLite 真库并发；PG 版 `TestPG_Live_PolicysettingsRevisionCAS`） |
| `TestSettings_CustomKeyDefinitionAccepted` | T1.1（`Deps.Keys` 自定义 KeySpec；替代 `TestValidate_IsAnAdditionalGate`） |
| `TestAdminGrant_WritesAuditInSameTx` | T2.2（assembly 真实 SQLite；rollback 版 `TestAdminGrant_AuditFailureRollsBack`） |
| `TestPolicysettingsSet_WritesAudit` | T1.2（+ `_AuditFailureRollsBack`、`_AuditRecordsNoValue`） |
| `TestAuditRedactsSessionToken` | T2.1（`foundation/redact` + audit Prepare；metadata 与 inline 文本） |
| `TestAuditSummary500RunesTruncate` | T2.1 |
| `TestMaintenanceRuntime_RunOnceContinuesAfterFailure` / `_StopOnContextCancel` / `_LeaseExclusion` | T3.1 |
| 逐 job tests | T3.2（§3.2 列名） |
| 至少一条 main/graph 触发 job integration | T3.3（`TestMaintenanceRuntime_StartupTriggersJobAfterGraphBuild`） |
| `TestServer_RejectsMissingStableKeysInProd` | T4.1（当前无「生产」模式概念 → 建议**无条件**拒绝缺失/非法 `BASHART_GRANT_KEYS`/`BASHART_DESCRIPTOR_KEY`；如需 prod-only 需先定义 env 模式，见 §7） |
| `TestThresholdsFromConfig` | T3.3/T4.1（env 名见下） |
| `TestSeedProducts` | **不实现（R2 待拍板）**；映射为 debt 记录；`TestSeedDefaults_*` 覆盖 policysettings seed |
| 时区日界回归 | T3.3/T4.1（`TestMaintenance_BillingReconcileUsesConfiguredTimezone`；`PaidOn` 语义见 R4） |

**阈值入口形状（W4-0 固定）**：`cmd/server/infra/config.go` 解析两个 Go duration env，默认取 `billingapi` 常量，非法/非正 → `ErrInvalidConfig`（启动失败）：
- `BASHART_BILLING_REVIEW_STALE_AFTER`（默认 `15m` = `BillingReviewStaleAfter`）
- `BASHART_BILLING_AUTO_REFUND_CUTOFF`（默认 `40m` = `AutoRefundRunningCutoff`）

`main` 把它们组成 `BillingDeps.Thresholds = func(string) billingapi.Thresholds{ReviewStaleAfter: ..., AutoRefundCutoff: ...}`；`assembly.billingThresholds` 继续叠加 live 的 `auto_refund_enabled` 开关（`AutoRefundDisabled`）。per-capability 覆盖仍可经 `BillingDeps.Thresholds`（S1 未用）；不新增 policysettings key 来放时钟（避免与 R3 的目录/默认值混杂；若 W5 要动态调，另立）。

**稳定 key 形状**：`BASHART_GRANT_KEYS` 必填（逗号分隔 hex，每个 ≥32 字节）；`BASHART_ACCEPTED_GRANT_KEYS` 可选；`BASHART_DESCRIPTOR_KEY` 必填（64 hex = 32 字节）。缺/非法 → **启动失败**（不再每进程随机、不再仅 WARNING）。dev/test 也必须显式设置（或显式允许的测试 env 注入）；推荐不引入「production 模式」开关（当前 Config 无该概念）。若 lead 要保留本地便利性，必须显式新增 `BASHART_ALLOW_EPHEMERAL_KEYS=1` 且记录在 README/debt——默认拒绝。

---

## 9. Lead decisions（2026-12-16，W4-0 待决项裁定）

- **R1 — notify retry：defer（本批不注册该 job）**。`payment_notifications` 只有列/纯 helper，没有 Inbox 写入/store 读/公开重试方法；不能只 re-export 就宣称“已调度”。W4 不注册 `billing_notify_retry`，W4 exit 不包含它；登记 `DEBT-W4-NOTIFY-RETRY`，README/PR 必须明示。后续若要补，另立 W4-6（真实 inbox 写入/尝试/next_attempt 语义 + PG live），不塞进当前时间盒。
- **R2 — topup/referral 种子：defer T4.4**。PRD 未给商品目录/返佣比，`legacy-s1-2` 无 billing 域依据；不编造数字。W4-4 只做 policysettings seed（默认值见 R3）；`TestSeedProducts` 不在 W4 exit，待产品给目录后另开。
- **R3 — 默认值接受建议**：`auto_refund_enabled=false`；`email_domain_whitelist=[]` 表示不限制，但**缺 key/非法值消费端 fail-closed 拒绝**；`sms_email_registration=false`；`allow_user_s3=false`；`workbench.enabled=false`；`storage.*` 不 seed（`storage.system` 只在管理员写后存在）。这些进 W4 的 `SeedDefaults`/目录文档与测试。
- **R4 — 时区与 PaidOn：采用业务日边界，不混两套日界**。W4-4（lead）在配置的 `BASHART_TIMEZONE` 下定义业务日 `[local midnight, next local midnight)`，维护 Reconcile 用业务时区前一日；需要同步改 `PaidOn` 的日界实现/SQL + SQLite 回归 + VM `TestPG_Live_PaidOnUsesBusinessDay`，并更新 docs/API 的 day 语义。若时间盒内无法完成，则明确把 Reconcile 固定 UTC 日、文档写明，并登记 debt；不能一边按本地日前一日调用一边让 `PaidOn` 仍按 UTC 算。
- **R5 — admin 审计边界：本批只承诺点名的 5 个 hook**（billing AdminGrant / AdminResolve / CreateRedeemBatch、policysettings.Set、assets.DeleteResources）。其余 7 个 admin-gated billing 写（reserve/running/settle/usage_settle/restore/refund/uncertain）与自动退款审计记 `AUDIT-1` debt；不宣称“所有 admin 写已审计”。`channeladmin`/`logicalmodel` 当前不存在，W5/S2 合同要求其管理写用同一 audit tx 形状接入。若 5 项提前完成，可低成本补 Restore，但不得挤占 F2。
- **R6 — identity 0 hook 接受**：当前 identity 没有 admin 管理写；bootstrap 是自助注册，不额外造审计动作；Sweep 走 maintenance。
- **R7 — 时间盒按计划裁剪顺序执行**：W4-2 lane 4h；到点未完成则按 §6.2/§7 的顺序停手报告，不把未做 hook 报完成；F2 前补齐，否则 F2 不放行。W4 总时盒仍 ≤8h。
- **R8 — 删除 policysettings Version 广播**（无订阅者，净 −1 接口 −2 符号），同批采纳；README 不暗示有消费者。
- **R9 — `Deps.Audit` 必填（构造期 fail-closed）**：billing/policysettings/assets 的 `New` 在 Audit 为空时返回构造错误；contracttest/fake 必须提供 stub recorder；lead 在 T4.3 同步改既有 assembly 构造与两个故意写坏类型的旧测试（改为 raw SQL 写坏行）。
- **R10 — F2 的 VM PG17 live 是硬门禁**，不可用则报 blocked，不宣称通过。
- **R11 — 接受已登记债务，不在 W4 重开**：T2.6、`noReferences`、真视频转码、远端 head 读端口、`allow_user_s3` 无消费等；如与前文重复，以本节为准。
