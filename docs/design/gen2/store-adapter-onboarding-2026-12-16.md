# Store 适配器接入文档（2026-12-16 收口；2026-12-19 裁决变更：`foundation/sqldb`）

> 面向：`modules/canvas` 及后续任何拥有自有表的 `*/store`（业务域 store 或 capability store）的施工与评审。
>
> **2026-12-19 裁决变更**：19 个 store 已全部迁到 `foundation/sqldb` 执行面，删除各 store 本地 `WrapSQL`/`sqlDB`/`sqlTx` 模板与 `Deps.Dialect`。G2 的 `database/sql` 禁令改为白名单：仅 `foundation/sqldb` 可 import `database/sql`。新建 store 不再复制旧模板；旧模板现已由 `G5-template`/`G5-rebind`/`G5-dialect` 硬红守卫（`backend/scripts/arch/g5_dialect_sink.go`）禁止恢复。设计与研究报告见 `docs/build/recon/2026-12-19-foundation-dialect-sink-research.md`，落地记录见 `docs/build/impl/2026-12-19-foundation-sink/README.md`。
>
> 历史沿革：2026-12-16 先把 SQL 纯规则收口到 `foundation/tx` + `foundation/sqltext` 与 `Atomic(tx.Tx)`；当时因 G2 禁令未设 foundation DB 包，接受了每 store 约 30 行本地适配器作为边界成本。2026-12-19 重新裁决：方言感知执行面收口 `foundation/sqldb`，本地模板删除，`migrations/` runner 保持独立（D5），`pg_advisory_xact_lock` 不下沉（D4），历史时间列布局不动（D2）。

## 1. 先定边界：谁能写什么

| 角色 | 位置 | 可以放 | 不能放 |
|---|---|---|---|
| 纯协议/纯文本（共享） | `foundation/tx`、`foundation/sqltext` | `Tx`/`Rows`/`DB` 中性端口；`Dialect`、`Postgres/SQLite`、`Rebind`、`Placeholders`、`IsUniqueViolation` | 任何 `database/sql`/驱动、连接/事务实现、业务规则 |
| 方言感知执行面（唯一） | `foundation/sqldb` | `Open(*sql.DB, dialect)` 冻结方言；`*DB`/`*Tx` 实现 `tx.DB`/`tx.Tx` 并在 Exec/Query 内部自动 `Rebind`；纯 codec：`BoolArg`/`BoolDecode`/`TimeText`/`NullableTime`/`ParseTimeText`/`EscapeLike`/`LockRow`/`TimeAfter`/`TimeBefore`/`IsUniqueViolation`/`DialectOf` | 注册驱动、`sql.Open`、读环境变量、业务 DTO/规则 |
| capability 包 | `capability/<x>/{api,store,...}` | 该能力自己的规则、表、SQL（只写 `?` 占位与 sqldb codec） | 别的能力的规则/表；本地 `WrapSQL/sqlDB/sqlTx`；`Deps.Dialect`；直调 `sqltext.Rebind`；自写 bool/time/锁方言分支 |
| 业务域/消费包（如 `modules/canvas`） | `modules/<域>/{node,write,read,...,store}` | 本域的**业务语义 + 编排**；本域表的 SQL（同一 store 规则） | 通用 DB/storage 抽象、本地适配器模板、其他 capability 的规则、跨域表 SQL |
| 装配 | `assembly/` | 在构造根 `sqldb.Open(db, dialect)` 一次并共享句柄给同池 store；注入端口与顺序/补偿 | SQL、业务规则、按 store 重复 `sqldb.Open` 造成方言漂移 |

三条硬规则：

1. **`database/sql` 只在白名单落点出现**：`foundation/sqldb`（唯一 foundation 例外）、各 `*/store`（仅限驱动类型如 `sql.ErrNoRows`/`sql.NullString` 与测试夹具打开 `*sql.DB`）、`cmd/` 驱动注册、`migrations/`；`capability/modules` 非 store/surface 生产文件禁 `database/sql`（G-2）。
2. **禁本地适配器模板与 Rebind 分派**：业务代码（含 store）不得声明 `WrapSQL/sqlDB/sqlTx`（G-3），不得调用 `sqltext.Rebind`（G-4，仅 `foundation/sqldb` 与 `migrations/` 合法），`*/store/**` 不得自写方言比较分支或本地 bool/time/锁方言 helper（G-5，白名单仅带 D4 注解的 `pg_advisory_xact_lock` 调用点与 project 行锁双路径）。
3. **能力类代码严格放在对应 capability 包**。canvas 之类的消费包只保留画布域语义和编排；需要 `authz`、`billing`、`task`、`assets`、`eventbus`、`generation`、`policysettings` 等规则时走该 capability 的 `api/` + 端口注入，不在 canvas 里写第二份。

## 2. 目标形态（一个 store 的最小骨架）

```
modules/<域>/store/
  store.go        # Deps{DB tx.DB; ...} / S / New / 业务 SQL 与写法（只写 ? 占位）
  internal/query/ # 该域纯 SQL 构建 helper（不得 Rebind、不得按方言分派 bool/time/锁）
  *_sqlite_test.go
```

### 2.1 Deps 与方言

```go
import (
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

type Deps struct {
	DB tx.DB
	// Now / NewID / Location 等真实依赖按本 store 需要保留
}

type S struct {
	db tx.DB
	// 不再有 dialect 字段
}
```

- `Deps` 只保留 `DB tx.DB`（及真实外部依赖）；`New(deps)` 仅校验 DB 非空，不再做方言默认/白名单校验（方言由 `sqldb.Open` 冻结并拒绝未知值）。
- 需要方言时用 `sqldb.DialectOf(s.db)` 或 `sqldb.DialectOf(txn)`（`*sqldb.DB`/`*sqldb.Tx` 携带方言；测试替身回退 Postgres）。不再有本地 `Dialect/Postgres/SQLite` 别名常量与 `S.dialect` 字段。
- `tx.DB` 是唯一的事务根端口；`Deps.DB` 与 `S.db` 都用它。

### 2.2 本地适配器模板已删除（历史说明）

旧版本要求每个 store 在文件尾部实现 `sqlDB/sqlTx/WrapSQL`。**2026-12-19 起删除**：行为已上收 `foundation/sqldb`，`assembly/` 与测试夹具改为 `sqldb.Open`。G-3 硬红禁止任何业务包重新声明 `WrapSQL`/`sqlDB`/`sqlTx`。

### 2.3 SQL 文本与方言规则

```go
statement := `... WHERE id = ? AND created_at >= ?` // 只写可移植 ?
rows, err := s.db.Query(ctx, statement, id, sqldb.TimeText(since))
locked := selectRowSQL + sqldb.LockRow(selectRowSQL, sqldb.DialectOf(txn))
in := "entry_type IN (" + sqltext.Placeholders(len(values)) + ")"
```

- 占位符只写 `?`，执行由句柄内部经 `sqltext.Rebind` 自动转换一次（PG `$1..`、SQLite 原样）；store / 查询构造器不得再调 `Rebind`（G-4）。`sqltext.Placeholders` 仍可用于纯片段构造。
- 方言差异只经 sqldb codec 表达：
  - bool 参数：`sqldb.BoolArg(v, sqldb.DialectOf(handle))`（PG 原生 bool、SQLite `int64(0/1)`）；读：`sqldb.BoolDecode(raw)`。**注意列类型**：DDL 为 `BOOLEAN` 的列才用 `BoolArg`；DDL 为 `INTEGER` 的布尔语义列（canvas `deleted`、assets `fast_start/needs_transcode`、announcements `pinned`、mail `enabled`）保留 0/1 本地桥并注释。
  - 时间：默认 `sqldb.TimeText` / `sqldb.NullableTime` 写、`sqldb.ParseTimeText` 读；**承重定宽写入布局**（assets/project/audit/agentgateway operations 定宽 9 位纳秒、identity/mail 定宽 3 位毫秒）保留最小且注释清楚的本地写 formatter（字符串字典序排序/比较不变量，D2），读取统一走 `sqldb.ParseTimeText`。
  - 行锁：`stmt + sqldb.LockRow(stmt, d)` 整句交句柄；`LockRow` 自身只返回后缀（PG `" FOR UPDATE"`，非 PG `""`），SQLite 路径绝不可出现 `FOR UPDATE`。
  - LIKE：关键字 `sqldb.EscapeLike` 转义（`\ % _`），SQL 必须带 `ESCAPE '\'`。
  - 时间区间（可变宽列）：`sqldb.TimeAfter(col, d)` / `sqldb.TimeBefore(col, d)`；列名只传常量 schema 名。
  - 唯一冲突：`sqldb.IsUniqueViolation(err)`（委托 `sqltext`，不写第二份判定）。
- **`pg_advisory_xact_lock` 特例（D4）**：不下沉。仅允许在 `Atomic` 事务内、以 `sqldb.DialectOf(txn) == sqldb.Postgres` 门控并带 D4 特例注释的调用点（identity `CreateFirstAdmin`、payment `lockReconciliationDay`）；SQLite 路径绝不发出该语句。
- **store 内不得自写 bool/time/锁方言分支**（G-5）；若确有合法方言分支（如 project 行锁双路径），用显式机械注解 `//arch:allow-dialect-branch: <reason>` 并评审。

### 2.4 事务写法

```go
err := s.db.Atomic(ctx, func(tx tx.Tx) error {
	if _, err := tx.Exec(ctx, updateSQL, args...); err != nil { // 只写 ?
		return err
	}
	// 需要跨能力同事务追加（audit AppendTx / 调用方 Then）就用这里的 tx（实为 *sqldb.Tx，携带方言）
	return nil
})
```

- 一次多语句原子写只在 `s.db.Atomic` 里完成；闭包持有 `tx.Tx`，**不得把 `tx.Tx` 存字段、返回、传进别的 goroutine 或带出闭包**。
- 闭包返回非 nil → rollback；返回 nil → commit。不要在闭包里自己 Commit/Rollback；**不要嵌套 Atomic**。
- 跨能力回调（`Then`、`audit.AppendTx`、task `InsertSubmitted`）收到的仍是中性 `tx.Tx`；语句只写 `?`，不得二次 Rebind。
- `Rows` 必须在同一事务/连接的查询内及时 `Close`；SQLite 单连接下不要把未关的 cursor 带进下一次查询。

### 2.5 Assembly 接线

```go
// assembly/（不在业务包内）：在构造根一次打开、共享句柄
handle, err := sqldb.Open(db, dialect) // 空串默认 postgres；错误按 errclass 内部错误包装
if err != nil { return nil, errclass.Wrap(errclass.ClassInternal, "assembly.database", "open sqldb handle failed", err) }

billingStore, err := billingstore.New(billingstore.Deps{
	DB:  handle,
	Now: now,
})
```

- `sqldb.Open` 只在 `assembly/` 构造根（以及测试夹具）调用；同一 `*sql.DB` 连接池的多个 store 共享一个句柄。
- 测试夹具：SQLite 用 `sqldb.Open(db, "sqlite")`，`pg_live` 用 `sqldb.Open(db, "postgres")`。

## 3. 旧形状 → 新形状（变更对照）

| 2026-12-16 形状 | 2026-12-19 之后 |
|---|---|
| 每个 store 尾部 `sqlDB/sqlTx/WrapSQL(conn *sql.DB) tx.DB` 本地模板 | 删除；`foundation/sqldb.Open` 提供 `*DB`/`*Tx` 实现 `tx.DB`/`tx.Tx` |
| `Deps.Dialect` + `S.dialect` + 本地 `Dialect/Postgres/SQLite` 别名 + `New` 方言白名单校验 | `Deps` 仅 `DB tx.DB`；方言由句柄携带，`sqldb.DialectOf(handle)` 读取；未知方言由 `sqldb.Open` 返回 `ErrUnknownDialect` |
| 每条 SQL 经 `sqltext.Rebind(stmt, string(s.dialect))`（`s.sql(...)` 包装） | 语句只写 `?` 直传句柄，句柄内部 Rebind 一次 |
| 本地 `Bool/BoolDecode/timeText/parseTime/escapeLike/LockRow/timeAfter/timeBefore` 副本 | `sqldb.BoolArg/BoolDecode/TimeText/NullableTime/ParseTimeText/EscapeLike/LockRow/TimeAfter/TimeBefore/IsUniqueViolation` |
| `LockRow(stmt, dialect)` 返回完整语句（含 Rebind） | `sqldb.LockRow(stmt, d)` 只返回后缀；调用方 `stmt + ...` 交句柄 |
| 本地 `EscapeLike` + 部分语句漏 `ESCAPE '\'` | 统一 `sqldb.EscapeLike` + `ESCAPE '\'`（已修 audit/announcements/mail/assets/billing/identity 全部未转义点） |
| `pg_advisory_xact_lock` 由本地 dialect 开关分派 | 调用点保留（D4 白名单），`sqldb.DialectOf(txn) == sqldb.Postgres` 门控 + 注释 |
| `Deps{DB: store.WrapSQL(db), Dialect: store.Dialect(dialect)}` | `handle, _ := sqldb.Open(db, dialect)`；`Deps{DB: handle}` |
| 测试夹具 `WrapSQL(sqlDB)` + `Dialect: SQLite` | `sqldb.Open(sqlDB, "sqlite")`；`pg_live` 用 `"postgres"` |
| 部分子包 facade 判 `sql.ErrNoRows` | store 端口翻译为能力分类错误（`api.ErrNotFound`）；facade 只 `errors.Is` 能力哨兵 |

## 4. `modules/canvas` 的接入边界（消费包）

### 4.1 留在 canvas（业务语义 + 编排）

- `node` / `slot` / `view` / `refs` / `edge` 投影 / `submission` / `write` / `read` / `constraint` 等画布域语义；字段级校验与写入、节点/槽位模型。
- `canvas_canvases` / `canvas_nodes` / `canvas_fields` / `canvas_commands` 四张表；**revision CAS**、Command 的 `op_id` 回执/比较、一致读快照等 Command 语义。
- 对端口调用的顺序与失败补偿；跨域调用的编排。
- 自己的 `store/`：仅 `canvas_*` 表 SQL（`?` 占位 + sqldb codec）+ `Deps{DB tx.DB}`；不保留本地适配器模板（已随 2026-12-19 迁移删除）。

### 4.2 不放 canvas（去对应 capability 包）

- **通用 DB/storage 抽象**：`dbstorage`、共享 `WrapSQL`、通用 `Repository`、通用事务框架；不导出给 canvas 其他子包复用。
- `authz` 判定/owner 归属；`billing` 计价/账本/退款；`task` 的提交幂等/租约/状态机/重试；`assets` 元数据/URL/版本钉住/按 scope（`canvasId` / project / `userId` 等）查询归属（scope 语义由调用处编排）；`eventbus` 游标/SSE；`logicalmodel` 模型目录与能力规格/默认值；`generation` 提交冻结/执行；`policysettings` 策略读取；其他域表的 SQL。
- 如果某个规则会被第二个域需要：先加到**对应 capability 的 `api/` 合同**并在该 capability 内实现，canvas 通过端口消费；**不在 canvas 保留第二份实现**。
- `canvas_commands` 的 `op_id` 只服务画布 Command 的 CAS/回执语义，不扩成通用 task 幂等/租约/重试表；task 的提交幂等仍在 `task`。

### 4.3 给 canvas 实施者的一句话

> 你只做 `modules/canvas` 的业务语义与编排；画布四表与写核不变量留在 canvas。不要新建共享存储层或复制其他 capability 规则；持久化只允许自身四表的 `store/`（`Deps{DB tx.DB}`，语句写 `?`，方言差异用 `sqldb` codec）。跨域能力走端口注入，缺口在对应 capability 包补。guard 不开例外。

## 5. 验收 / Review Checklist

### 5.1 新 store 代码

- [ ] `Deps.DB` 是 `tx.DB`，没有 `Deps.Dialect`/`S.dialect`/本地 `DB`/`Tx` 接口/方言别名；需要方言用 `sqldb.DialectOf(handle)`。
- [ ] 没有本地 `WrapSQL/sqlDB/sqlTx`（G-3 红）；不调用 `sqltext.Rebind`（G-4 红）；不自写 bool/time/锁方言分支（G-5 红）。
- [ ] 多语句写只用 `s.db.Atomic` + `tx.Tx`；没有 `Begin`/`InTx`/`Commit`/`Rollback` 暴露，没有嵌套 `Atomic`，`tx.Tx` 不逃出闭包。
- [ ] SQL 只写 `?`；IN 用 `sqltext.Placeholders`；bool/时间/锁/LIKE/时间区间按 §2.3 走 sqldb codec；LIKE 带 `ESCAPE '\'`；`INTEGER` 布尔语义列保留 0/1；定宽历史时间布局保留时注释理由。
- [ ] 只写本域/本 capability 的表；不读别的 capability 的表；跨域经 `api/` 端口注入。
- [ ] 若补能力缺口：改的是对应 capability 包（合同 + 实现 + 测试），不是 canvas 或别的消费包。

### 5.2 测试与守卫

- [ ] 真实 SQLite（真实 migrations）覆盖新 store 的成功、失败、回滚/幂等/边界；不用进程 map 或方言 fake 冒充。
- [ ] 凡触 SQL/store/事务/迁移/并发/回滚，**必须**在有 DSN 环境对真实 PostgreSQL 跑 `pg_live`（`BASHART_TEST_PG_DSN`）并通过，同时保留 SQLite 测试；本机自 2026-12-27 起 PG 17 + `BASHART_TEST_PG_DSN`（用户级环境变量）已就绪、U-01 已收口，按需 `go test -tags pg_live -p 1 <包> -run '^TestPG_Live' -count=1` 实跑（2026-12-19 首轮无 DSN、仅编译验证属历史记录）。
- [ ] `go run ./scripts/arch` 0 findings；G1–G8 与 G-2/G-3/G-4/G-5 硬红；`foundation/` 仅 `foundation/sqldb` 可 import `database/sql`；没有 `foundation/dbstorage`、`sqlkit`、共享 `WrapSQL` 的新包。
- [ ] `go vet`、`gofmt`、`git diff --check`；后端文件名/测试名/标识符不带波次标签。
- [ ] 消费包 review：capability 规则清单为空（见 §4.2）；canvas 的 store 仅 `canvas_*` SQL + sqldb codec。

## 6. 参考实现（2026-12-19 收口）

- 中性端口：`backend/foundation/tx/tx.go`（`Tx`/`Rows`/`DB`）。
- 纯文本层：`backend/foundation/sqltext/sqltext.go`（`Dialect`/`Rebind`/`Placeholders`/`IsUniqueViolation`）。
- 方言执行面与 codec：`backend/foundation/sqldb/{sqldb.go,codec.go}`（`Open`/`Exec`/`Query`/`Atomic`/`DialectOf`/`BoolArg`/`BoolDecode`/`TimeText`/`NullableTime`/`ParseTimeText`/`EscapeLike`/`LockRow`/`TimeAfter`/`TimeBefore`/`IsUniqueViolation`）。
- 装配接线样板：`backend/assembly/slice1.go`、`workbench.go`、`platform.go`（构造根一次 `sqldb.Open` 并共享）。
- 守卫口径：`backend/ARCHITECTURE.md` G2/G5 与「Store 适配器归属与模板」；`backend/scripts/arch/g5_subpackage_discipline.go` / `g2_import_graph.go`。

## 7. 常见问题

**Q：为什么现在可以建 `foundation/sqldb`，而 2026-12-16 说不建 `foundation/dbstorage`？**
A：2026-12-19 重新裁决（研究报告 D1）：19 个 store 的本地适配器模板已证实是同构重复件；G2 改为白名单后，`foundation/sqldb` 是唯一的方言感知执行面，职责单一（标准库连接执行面 + 纯 codec），不承载业务 DTO/规则，也不做自动迁移/驱动注册/环境读取。`foundation/dbstorage`、`sqlkit`、通用 Repository 仍禁止。

**Q：能不能再新建一个 `capability/dbstorage` 统一 DB 适配？**
A：不行。DB 适配不是业务能力轴，没有自己的不变量；`api/` 不允许导出构造函数，且跨域只能 import 对方 `api/`。它会同时破坏 G1/G2 的边界，还把技术层塞进能力包。能力类代码只留在对应 capability 包。

**Q：我的 store 能直接 import `database/sql` 吗？**
A：只能用于驱动类型/错误哨兵（如 `sql.ErrNoRows` 在 store 内翻译为能力分类错误）与测试打开 `*sql.DB`；不得定义 `sqlDB/sqlTx/WrapSQL` 适配器。非 store/surface 生产文件禁 `database/sql`（G-2）。

**Q：为什么 `LockRow` 只返回后缀，不返回完整语句？**
A：Rebind 由句柄内部完成且只能做一次。`LockRow(stmt, d)` 只按方言决定追加 `" FOR UPDATE"`（PG）或空串（非 PG）；调用方拼接后整句交句柄，不再 Rebind。

**Q：`pg_advisory_xact_lock` 为什么不下沉？**
A：PG 专属并发原语，抽象通用咨询锁收益低（D4）。保留在 identity/payment 两处 `Atomic` 事务内调用点，按 `sqldb.DialectOf(txn) == sqldb.Postgres` 门控并带 D4 特例注解；G-5 白名单只认该注解。

**Q：为什么有的 store 还留本地时间 formatter / 0-1 bool 桥？**
A：历史列布局与列类型是磁盘不变量（D2）：定宽时间文本支撑字符串字典序排序/范围比较；`INTEGER` 布尔语义列不能绑定 PG 原生 bool。保留最小、命名清楚、带注释的本地写 formatter/桥；读路径按列类型走 `sqldb.ParseTimeText`/`sqldb.BoolDecode`（或本地 0/1 读取）。不要顺手改历史列布局。

**Q：我的 module 需要事务/幂等/鉴权，能自己写吗？**
A：幂等/租约/状态机归 `task`（画布 Command 自己的 revision/op 回执语义除外）；鉴权归 `authz`；计价账本归 `billing`；素材归 `assets`；事件归 `eventbus`。在消费包写这些 = 第二份实现。需要新能力时改对应 capability 的合同/实现，再由 assembly 注入端口。

**Q：为什么 `Atomic` 回调给 `tx.Tx` 而不是 `DB`？**
A：事务归 store 自己拥有；闭包只需要 Exec/Query，不能自己 commit/rollback，也不应再开嵌套事务。需要跨能力同事务时，通过调用方传入的 `tx.Tx`（如 `Then` / `AppendTx`）加入同一事务。