# Store 适配器接入文档（2026-12-16 收口）

> 面向：`modules/canvas` 及后续任何拥有自有表的 `*/store`（业务域 store 或 capability store）的施工与评审。
>
> 2026-12-16 先完成独立重构：把 SQL 样板中的**纯规则**收口到 `foundation/tx` + `foundation/sqltext`，把 5 个 capability store 的 `DB`/事务形状统一为 `tx.DB` + `Atomic(func(tx.Tx) error)`。**没有开 G2 例外**：`foundation` 仍不 import `database/sql`，不建 `foundation/dbstorage`，也没有共享的 `WrapSQL`。

## 1. 先定边界：谁能写什么

| 角色 | 位置 | 可以放 | 不能放 |
|---|---|---|---|
| 纯协议/纯文本（共享） | `foundation/tx`、`foundation/sqltext` | `Tx`、`Rows`、`DB`（`Exec/Query/Atomic(func(Tx) error)`）；`Dialect`、`Postgres/SQLite`、`Rebind`、`Placeholders` | 任何 `database/sql`/驱动、连接/事务实现、`WrapSQL`、业务规则 |
| capability 包 | `capability/<x>/{api,store,...}` | 该能力自己的规则、表、SQL，以及**本 store 内**的规范适配器 | 别的能力的规则/表；把 DB 适配器导出给其他 capability/module 复用 |
| 业务域/消费包（如 `modules/canvas`） | `modules/<域>/{node,write,read,...,store}` | 本域的**业务语义 + 编排**；本域 `canvas_*` 表的 SQL 与规范本地适配器 | 通用 DB/storage 抽象、其他 capability 的规则、跨域表 SQL |
| 装配 | `assembly/` | 把各 store 实现注入端口；调用 `WrapSQL`；组装顺序/补偿由业务域表达 | SQL、业务规则 |

三条硬规则：

1. **`database/sql` 只在各自 `*/store` 的本地适配器里出现**（`cmd/` 驱动注册、`migrations/` 除外，按原架构）。
2. **`WrapSQL` 不跨 store 共享**：不是 `foundation`，也不是一个新的 capability。没有 `foundation/dbstorage`、`sqlkit`、`capability/sqlstore` 之类的通用 DB 包。
3. **能力类代码严格放在对应 capability 包**。canvas 之类的消费包只保留画布域语义和编排；需要 `authz`、`billing`、`task`、`assets`、`eventbus`、`generation`、`policysettings` 等规则时走该 capability 的 `api/` + 端口注入，不在 canvas 里写第二份。

> 为什么不开例外：`backend/ARCHITECTURE.md` 的 G2 规定 `foundation/` 只 import 标准库/foundation，并明确禁 `database/sql`；capability/module 跨域只能 import 对方 `api/`，不能 import 新的顶层共享包。把 `WrapSQL` 放进 `foundation` 会破坏纯层，另起顶层包也过不了守卫。所以接受每个自有表 store 自己保留约 30 行的本地适配器——这是边界成本，不是可复用能力代码。

## 2. 目标形态（一个 store 的最小骨架）

```
modules/<域>/store/
  store.go        # Deps / S / New / 业务 SQL/写法 + 文件尾部本地适配器模板
  internal/query/ # 该域纯 SQL 构建 helper（不得再有 Rebind/Dialect 副本）
  *_sqlite_test.go
```

### 2.1 Deps 与 Dialect

```go
import (
	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
)

// Dialect 是共享纯词表，只做包内别名，使本 store 的 Deps 表面保持可读。
type Dialect = sqltext.Dialect

const (
	Postgres = sqltext.Postgres
	SQLite   = sqltext.SQLite
)

type Deps struct {
	DB      tx.DB
	Dialect Dialect
	// Now / 其他真实依赖按本 store 需要保留
}

type S struct {
	db      tx.DB
	dialect Dialect
	// ...
}
```

- 不再声明本地 `type DB interface`、`type Tx interface`、`type Rows interface`（需要短名可 `type Rows = tx.Rows` 别名）。
- `tx.DB` 是唯一的事务根端口；`Deps.DB` 与 `S.db` 都用它。
- 所有新 store 的 `Dialect` 只别名 `foundation/sqltext.Dialect`，常量也只别名 `sqltext.Postgres/SQLite`。

### 2.2 文件尾部的本地适配器（固定模板，只属于本 store）

```go
// sqlDB adapts *sql.DB to the neutral store port. It is local by design:
// foundation may not import database/sql, so each store owns this small
// adapter (see backend/ARCHITECTURE.md).
type sqlDB struct{ conn *sql.DB }

// WrapSQL adapts a standard library connection pool to the store port.
func WrapSQL(conn *sql.DB) tx.DB { return &sqlDB{conn: conn} }

func (s *sqlDB) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	res, err := s.conn.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *sqlDB) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.conn.QueryContext(ctx, statement, args...)
}

func (s *sqlDB) Atomic(ctx context.Context, fn func(tx.Tx) error) error {
	txn, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(&sqlTx{tx: txn}); err != nil {
		_ = txn.Rollback()
		return err
	}
	return txn.Commit()
}

type sqlTx struct{ tx *sql.Tx }

func (s *sqlTx) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	res, err := s.tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *sqlTx) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.tx.QueryContext(ctx, statement, args...)
}
```

规则：

- `WrapSQL` **只接受 `*sql.DB`**（不再有死的 `Dialect` 参数；方言由 store 的 `Dialect` 字段决定）。
- 不导出 `sqlDB`/`sqlTx`，不把 `DB`/`Tx` 暴露给其他包；不提供 `Begin`/`InTx`/`Commit`/`Rollback` 给业务代码。
- 不要在这一模板里加业务逻辑、表名、仓储接口；它就是 `database/sql` → `foundation/tx` 的机械桥。
- 不复制到别的 store 当“库”使用；每个 store 各自保留这段模板。

### 2.3 SQL 文本规则：只用 `foundation/sqltext`

```go
statement := sqltext.Rebind(raw, string(s.dialect)) // PG: ? -> $1..；SQLite: 原样
in := "entry_type IN (" + sqltext.Placeholders(len(values)) + ")"
```

- 新 SQL 写可移植 `?`，经 `sqltext.Rebind` 后交驱动；**不要再在 store 的 `internal/query` 里写 Rebind 副本**。
- 方言常量用 `sqltext.Postgres/SQLite` 的别名；`FOR UPDATE`、布尔参数等方言差异仍由各 store 自己的 query helper 按 dialect 门控，不能泄漏到 SQLite。
- `Rebind` 是词法替换：字符串字面量里的 `?` 也会被改写（既有契约，见 `foundation/sqltext` 注释）；不要放要保留的字面问号。

### 2.4 事务写法

```go
err := s.db.Atomic(ctx, func(tx tx.Tx) error {
	if _, err := tx.Exec(ctx, s.sql(updateSQL), args...); err != nil {
		return err
	}
	// 需要跨能力同事务追加（例如 audit AppendTx / 调用方 Then）就使用这里的 tx。
	return nil
})
```

- 一次多语句原子写只在 `s.db.Atomic` 里完成；闭包持有 `tx.Tx`，**不得把 `tx.Tx` 存字段、返回、传进别的 goroutine 或带出闭包**。
- 闭包返回非 nil → adapter rollback；返回 nil → commit。不要在闭包里自己 Commit/Rollback。
- **不要嵌套 Atomic**：旧形状里 billing 的 `sqlTx.Atomic` join 语义已删除；需要复用逻辑时把 helper 改成接受 `tx.Tx`，在同一 `Atomic` 内调用。
- 单语句读写直接用 `s.db.Exec/Query`；当需要与另一 capability 的写（audit、task 的 `Then` 等）组成一个单元时，在 `order.Command.Then` / 业务回调里拿到调用方的 `tx.Tx`，再用该 `tx` 执行本 store 的已绑定语句或 `audit.AppendTx`。
- `Rows` 必须在同一事务/连接的查询内及时 `Close`；SQLite 单连接下不要把未关的 cursor 带进下一次查询。

### 2.5 Assembly 接线

```go
// assembly/（不在业务包内）
billingStore, err := billingstore.New(billingstore.Deps{
	DB:      billingstore.WrapSQL(db),
	Dialect: billingstore.Dialect(dialect),
	Now:     now,
})
```

- `WrapSQL` 只在 `assembly`（以及 test 自己的真实 SQLite 构造 helper）中调用；业务代码只见 `tx.DB`/端口。
- 业务域自己的 store 也按此装配：`Deps{DB: store.WrapSQL(db), Dialect: store.Dialect(dialect), ...}`。

## 3. 从旧形状迁移（Batch A/B 的变更对照）

| 旧（Batch A/B 之前） | 新（2026-12-16 之后） |
|---|---|
| 每个 store 各自 `type DB interface`，5 种 `Atomic`/`Begin`/`InTx` 形状 | `foundation/tx.DB`；唯一事务入口 `Atomic(ctx, func(tx.Tx) error)` |
| billing `Atomic(ctx, func(DB) error)` + `sqlTx.Atomic` join | `Atomic(ctx, func(tx.Tx) error)`；无嵌套 Atomic |
| assets `DB.Begin` + 自定义 `Tx` 的 `Commit/Rollback` + `inTx` | `s.db.Atomic`；helper 改 `tx.Tx`；无 `Tx`/`Begin` |
| identity `DB.InTx` + 本地 `Tx` + 本地 `Rows` | `s.db.Atomic` + `tx.Rows` |
| audit 仅 `DB{Exec,Query}`、无事务开启入口 | `Deps.DB tx.DB`（adapter 提供 `Atomic`）；`InsertTx(tx.Tx)` 保留 |
| `WrapSQL(conn, Dialect)`（参数多被丢弃/闲置） | `WrapSQL(conn *sql.DB) tx.DB` |
| 5 个 `internal/query.Rebind` + migrations 1 个 `rebind` + 5 组方言常量 | 唯一 `foundation/sqltext.Rebind` + `Dialect`/`Postgres`/`SQLite` + `Placeholders` |
| 各 store `type Dialect string` 独立声明 | `type Dialect = sqltext.Dialect` + 常量别名 |

## 4. `modules/canvas` 的接入边界（消费包）

### 4.1 留在 canvas（业务语义 + 编排）

- `node` / `slot` / `view` / `refs` / `edge` 投影 / `submission` / `write` / `read` 等画布域语义；字段级校验与写入、节点/槽位模型。
- `canvas_canvases` / `canvas_nodes` / `canvas_fields` / `canvas_commands` 四张表；**revision CAS**、Command 的 `op_id` 回执/比较、一致读快照等 Command 语义。
- 对端口调用的顺序与失败补偿；跨域调用的编排。
- 自己的 `store/`：仅 `canvas_*` 表 SQL + 第 2 节的规范本地适配器（未导出、不供其他域用）。

### 4.2 不放 canvas（去对应 capability 包）

- **通用 DB/storage 抽象**：`dbstorage`、共享 `WrapSQL`、通用 `Repository`、通用事务框架；不导出给 canvas 其他子包复用。
- `authz` 判定/owner 归属；`billing` 计价/账本/退款；`task` 的提交幂等/租约/状态机/重试；`assets` 元数据/URL/版本钉住/按 scope（`canvasId` / project / `userId` 等）查询归属（scope 语义由调用处编排）；`eventbus` 游标/SSE；`logicalmodel` 模型目录与能力规格/默认值；`generation` 提交冻结/执行；`policysettings` 策略读取；其他域表的 SQL。
- 如果某个规则会被第二个域需要：先加到**对应 capability 的 `api/` 合同**并在该 capability 内实现，canvas 通过端口消费；**不在 canvas 保留第二份实现**。
- `canvas_commands` 的 `op_id` 只服务画布 Command 的 CAS/回执语义，不扩成通用 task 幂等/租约/重试表；task 的提交幂等仍在 `task`。

### 4.3 给 canvas 实施者的一句话

> 你只做 `modules/canvas` 的业务语义与编排；画布四表与写核不变量留在 canvas。不要新建共享存储层或复制其他 capability 规则；持久化只允许自身四表的 `store/` + 规范本地适配器。跨域能力走端口注入，缺口在对应 capability 包补。guard 不开例外。

## 5. 验收 / Review Checklist

### 5.1 新 store 代码

- [ ] `Deps.DB` 是 `tx.DB`，没有本地 `DB`/`Tx` 接口；`Dialect` 是 `sqltext.Dialect` 别名，常量为 `sqltext` 别名。
- [ ] 文件尾部是第 2.2 节模板的 `sqlDB/sqlTx/WrapSQL`；`WrapSQL` 只接收 `*sql.DB`；没有导出 DB 类型/通用 helper。
- [ ] 多语句写只用 `s.db.Atomic` + `tx.Tx`；没有 `Begin`/`InTx`/`Commit`/`Rollback` 暴露，没有嵌套 `Atomic`，`tx.Tx` 不逃出闭包。
- [ ] SQL 用 `?` + `sqltext.Rebind`；IN 用 `sqltext.Placeholders`；没有本地 `Rebind`/方言常量副本。
- [ ] 只写本域/本 capability 的表；不读别的 capability 的表；跨域经 `api/` 端口注入。
- [ ] 若补能力缺口：改的是对应 capability 包（合同 + 实现 + 测试），不是 canvas 或别的消费包。

### 5.2 测试与守卫

- [ ] 真实 SQLite（真实 migrations）覆盖新 store 的成功、失败、回滚/幂等/边界；不用进程 map 或方言 fake 冒充。
- [ ] 凡触 SQL/store/事务/迁移/并发/回滚，**必须**用 VM 真 PostgreSQL 17 跑 `pg_live`（`BASHART_TEST_PG_DSN` 专用库）并通过，同时保留 SQLite 测试。
- [ ] `go run ./scripts/arch` 0 findings；不改/不放宽 G1–G7；没有 `foundation/dbstorage`、`sqlkit`、共享 `WrapSQL` 的新包。
- [ ] `go vet`、`gofmt`、`git diff --check`；后端文件名/测试名/标识符不带波次标签。
- [ ] 消费包 review：capability 规则清单为空（见 §4.2）；canvas 的 store 仅 `canvas_*` SQL + 规范本地适配器。

## 6. 参考实现（已收口）

- 纯层：`backend/foundation/tx/tx.go`（`Tx`/`Rows`/`DB`）、`backend/foundation/sqltext/sqltext.go`（`Dialect`/`Rebind`/`Placeholders`）。
- 5 个 store 已统一为 `tx.DB` + `Atomic(tx.Tx)` + 单参 `WrapSQL`：`capability/{billing,assets,identity,policysettings,audit}/store/store.go`。
- 守卫口径：`backend/ARCHITECTURE.md` G2/G5（`foundation` 不 import `database/sql`；没有例外）。

## 7. 常见问题

**Q：为什么不把 `WrapSQL` 收到 `foundation/dbstorage`？**
A：G2 明确禁 `foundation/` import `database/sql`；capability/module 也不能 import 新顶层共享包。我们选择不开例外：每个 store 的本地适配器保留（约 30 行），共享的只是 `tx.DB` 接口与纯 `sqltext`。

**Q：能不能新建一个 `capability/dbstorage` 统一 DB 适配？**
A：不行。DB 适配不是业务能力轴，没有自己的不变量；`api/` 不允许导出构造函数，且跨域只能 import 对方 `api/`。它会同时破坏 G1/G2 的边界，还把技术层塞进能力包。能力类代码只留在对应 capability 包。

**Q：我的 module 需要事务/幂等/鉴权，能自己写吗？**
A：幂等/租约/状态机归 `task`（画布 Command 自己的 revision/op 回执语义除外）；鉴权归 `authz`；计价账本归 `billing`；素材归 `assets`；事件归 `eventbus`。在消费包写这些 = 第二份实现。需要新能力时改对应 capability 的合同/实现，再由 assembly 注入端口。

**Q：为什么 `Atomic` 回调给 `tx.Tx` 而不是 `DB`？**
A：事务归 store 自己拥有；闭包只需要 Exec/Query，不能自己 commit/rollback，也不应再开嵌套事务。需要跨能力同事务时，通过调用方传入的 `tx.Tx`（如 `Then` / `AppendTx`）加入同一事务。
