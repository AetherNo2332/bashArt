# foundation / 基础层抽取复盘 × PostgreSQL/SQLite 双模式下沉研究（2026-12-19）

> 性质：只读调研与方案写作（初稿）。**实施状态：本报告推荐的 D1–D7 决策已全部采纳并完成施工（2026-12-19），落地记录、提交链、测试证据与未验证债务见文末 §10 与 `docs/build/impl/2026-12-19-foundation-sink/README.md`；文中"现状/建议"描述保留为施工前基线，不代表当前代码形态。**
> 唯一产出文件：本报告。
> 主题：A) 复盘上一轮 8 lane 施工中可抽到 foundation/基础层的候选；B) 双数据库方言处理下沉、高层包保持薄的设计方案。

## 0. 摘要与推荐结论

### 0.1 环境与基准事实（先于一切结论）

- 任务给定基准为 HEAD `131b2f56d`、分支 `feat/canvas-greenfield-capability-wiring`；实际工作树 HEAD 为 `78a181d4beff797e24145f65823853f3fd979b14`，分支 `feat/admin-settings-gap-integration`（`feat/canvas-greenfield-capability-wiring` 指向同一提交），`131b2f56d` 是其祖先提交。本报告所有行号均对应当前 HEAD `78a181d4b` 的真实代码，未引旧记忆行号。
- PG 实库 DSN（`BASHART_TEST_PG_DSN`）本机未设置；所有 SQL 目前仅经 SQLite 实库测试覆盖，`pg_live_*_test.go` 在无 DSN 时不执行。这一事实影响 B 部分对 PG 风险与验证深度的评估（见 §6.4、§7）。
- 现状：后端共 **19 个 store 包**（14 个 capability + 5 个 modules，清单见 §6.1），每个都自带 `WrapSQL/sqlDB/sqlTx` 本地适配器、方言校验与 `sqltext.Rebind` 调用；时间/bool/行锁/LIKE 转义等方言分支在 store 内重复 10–19 份不等。
- 治理约束（不可越过）：`foundation/` 不得 import `database/sql`（`backend/scripts/arch/g2_import_graph.go:59-66`）；foundation 不得依赖业务能力包（同文件 `:75-79`）；§3.1 通用层准入三条判据（`AGENTS.md:88-115`）；§5 接线只统一字节布局、失败语义留调用点（`AGENTS.md:200-215`）；store-adapter-onboarding 当前裁决为「不建 foundation DB 适配、本地 WrapSQL 模板」（`docs/design/gen2/store-adapter-onboarding-2026-12-16.md:1-40,118-151`）。

### 0.2 A 部分一句话结论

| 候选类别 | 结论 | 要点 |
| --- | --- | --- |
| 本地 `WrapSQL/sqlDB/sqlTx` 适配器模板（19 份） | **抽** | 纯字节/连接适配，无私有语义，多域同构协议，命中判据②③；是 B 方案的核心承载。 |
| 方言字段 + 直接 `Rebind` 分派（19 份） | **抽** | 方言词汇已在 `foundation/sqltext`，执行面应包装进新基础包，store 不再持有 dialect 分支。 |
| 时间编码/解析（约 19 处，3–4 种布局变体） | **部分抽** | 抽 codec 纯函数与默认实现；历史列布局差异（定宽 vs 变宽）不在本轮强制收敛，新列统一规范（见 §4.2）。 |
| bool 编码/解码（PG native bool / SQLite 0/1；多态解码） | **抽** | 同构方言规则，无私有语义；并入新基础包 codec。 |
| 行锁 `FOR UPDATE` 追加 | **抽** | 方言规则同构；`pg_advisory_xact_lock` 是 PG 专用并发原语，**保留调用点/特例包**，不下沉。 |
| LIKE 通配符转义（2 处实现、6 处未转义） | **部分抽** | 抽 `EscapeLike` 纯函数；未转义调用点属缺陷补齐，不单列抽象。 |
| 时间范围比较子句（`::timestamptz` / `julianday`） | **部分抽** | 方言原生函数分派同构，作为基础包的特例比较子句 API；语义绑定列类型，保留在数据层。 |
| 分页 LIMIT/OFFSET 拼接、rows affected 判定、唯一约束判定 | **部分抽/不抽** | 唯一约束判定已有 `sqltext.IsUniqueViolation`；分页默认值（20/100）属业务语义留调用点；rows affected 已由 `Exec` 返回值承担，无需新抽象。 |
| JSON/数组列编码（parts_json / title_runs / metadata） | **不抽** | 各域 DTO 形状不同，携带私有语义，命中判据③排除项。 |
| HTTP 写出/解码/分页解析/CSV 序列化与公式注入净化 | **部分抽** | 纯字节层（writeJSON/writeError/解码/分页/CSV 行净化）可下沉；`writeClassified` 的 sentinel 分支与 `requireAdmin` actor 解析是业务语义，留调用点。 |
| 前端 `joinUrl`（11 份字节一致）、数值/字符串归一（3 份）、Notice/EmptyState/FieldRow（2–3 份） | **抽** | 无业务语义同构件；`StatCard/StatusBadge` 仅 admin 在用，属预留，**不抽**。 |

### 0.3 B 部分一句话结论

**值得做，但建议分阶段、窄口放开。** 推荐新增一个基础包 `foundation/sqldb`（命名见 §8 决策点 1）：承载 `*sql.DB` 注入、方言感知执行（自动 Rebind）、`tx.DB/tx.Tx` 包装实现与一组纯函数 codec（Bool/Time/NullTime/EscapeLike/LockRow/时间比较子句）。**保留** `foundation/sqltext`（纯文本词汇与唯一约束判定）与 `foundation/tx`（中性端口），三者关系见 §3.4。G2 对 `foundation/` 的 `database/sql` 禁令改为**白名单**：仅 `foundation/sqldb` 允许 import `database/sql`。迁移 runner（`migrations/`）**保持独立**，不并入 sqldb。

预计工作量：基础包 + 守卫/文档约 4–5 人日；19 个 store 分批迁移约 13–18 人日；合计 **17–23 人日**（粗估，见 §7）。PG 实库验证是当前最大盲区，建议在有 DSN 的环境补一轮 `pg_live` 再宣告完成。

---

## 1. 方法与判据

### 1.1 核查方式

- 逐文件 Read/Grep 后端 store、surface、foundation、assembly、守卫脚本与迁移；前端 `web/src/foundation`、`web/src/capabilities`、`web/src/app/adapters`、`web/src/features`。
- 每条候选给出：证据 `path:line`、复用面（实际消费文件）、按 `AGENTS.md §3.1`（`AGENTS.md:88-115`）三条判据的命中情况、建议归属、取舍结论与理由。
- 静态推断（未跑构建/测试验证行为）的结论在文中标注「静态推断」。

### 1.2 准入判据（来自 `AGENTS.md:88-115`）

1. **自有且须单点守护的不变量**：被多份复制会破坏一致性、必须唯一来源的规则。
2. **多个域以相同形状消费的同构协议**：接口/形状在不同域重复出现且可互换。
3. **真实复用且不携带消费方私有语义**：抽走后不残留某域的专有名词、专有校验或私有 DTO 形状。
- 拒绝：预留式抽象、只增不删、「以后可能有人用」；也拒绝把业务失败语义（错误分类、鉴权判定、默认值）一并下沉（`AGENTS.md:200-215`）。

### 1.3 已读治理输入

- `AGENTS.md` §2.1 判据总则（`:42-72`）、§3.1 薄厚原则与通用层准入（`:88-115`）、§3.2 持久化样板（`:116-141`）、§4 子包纪律（`:142-199`）、§5 接线字节布局（`:200-215`）、§6 守卫（`:216-239`）、§7.12/§7.13 前端边界（`:367-393`）、§10 施工纪律（`:470-486`）。
- `backend/ARCHITECTURE.md`：G1–G8、Store 适配器归属与模板、双数据库硬要求、已登记取舍（`backend/ARCHITECTURE.md:1-260`，本报告引用具体段落在 §3、§5 给出）。
- `docs/design/gen2/store-adapter-onboarding-2026-12-16.md` §1 当前裁决（`:1-40`）、§2 本地模板（`:42-116`）、§7 FAQ 与退出条件（`:118-151`）。
- `docs/build/impl/2026-12-19-admin-settings-gap/README.md`（8 lane 新增/扩展的 store、子包、HTTP surface、前端 adapter 清单，`:1-220`）。
- `docs/design/gen2/declaration-ledger.md` §1 三件套准入、§2 台账（`:12-40`）。

---

## 2. A 部分现状盘点与候选决策矩阵

### 2.1 后端 store 间重复（候选 A1）

#### 2.1.1 本地 `WrapSQL/sqlDB/sqlTx` 适配器模板

**现状证据**：19 个 store 包各自定义 `sqlDB`（持有 `*sql.DB`）、`sqlTx`（持有 `*sql.Tx`）与导出的 `WrapSQL`，把 `database/sql` 包装成 `tx.DB/tx.Tx` 中性端口。代表位置：

- `backend/capability/audit/store/store.go:187-225`（注释自述「foundation may not import database/sql, so each store owns this small adapter」）
- `backend/capability/announcements/store/store.go`（模板同构，`:10` import `database/sql`）
- `backend/capability/affiliate/store/store.go:12`
- `backend/capability/agentgateway/operations/store/store.go:16-65`（最简形态：仅适配器，store 内不持 SQL 语句）
- `backend/capability/assets/store/store.go:10`
- `backend/capability/billing/store/store.go:18`
- `backend/capability/channeladmin/store/store.go:7,797`
- `backend/capability/generation/store/store.go:8,129`
- `backend/capability/identity/store/store.go:14,655`
- `backend/capability/logicalmodel/store/store.go:8,843`
- `backend/capability/mail/store/store.go:9,320`
- `backend/capability/payment/store/store.go:16`
- `backend/capability/policysettings/store/store.go:14,266`
- `backend/capability/task/store/store.go:10,1008`
- `backend/modules/workbench/store/store.go:432-438`（注释自述同上）
- `backend/modules/project/store/store.go`
- `backend/modules/canvas/store/store.go`
- `backend/modules/drama/store/store.go`
- `backend/modules/critique/store/store.go`

**复用面**：19 个 store 包 + 全部 `assembly/*` 接线点（`assembly/affiliate.go:181-182`、`assembly/announcements.go:39-40`、`assembly/canvas.go:97-98`、`assembly/agentworker_tools.go:57` 等，Grep `WrapSQL|Dialect` 共 133 处）。

**判据命中**：① 单点守护：适配器形状一旦改变（如加指标、加连接校验），19 份要同步；② 同构协议：`sqlDB.Exec/Query/Atomic`、`sqlTx.Exec/Query` 签名完全一致；③ 无私有语义：适配器不含任何业务名词。**三条全部命中。**

**结论：抽。** 承载到新基础包 `foundation/sqldb`（§3）。这是当前重复度最高、风险最低的一块。

#### 2.1.2 方言字段校验与直接 `Rebind` 分派

**现状证据**：每个 store 持有 `dialect Dialect` 字段，`New` 内做空值默认 `Postgres` + 白名单校验，每条语句执行前调 `sqltext.Rebind(stmt, string(s.dialect))`。

- 校验样板：`audit/store/store.go:52-55`、`affiliate/store/store.go:68-71`、`mail/store/store.go:49-60`、`canvas/store/store.go:61-68`、`workbench/store/store.go:52-55`、`project/store/store.go:50-53` 等。
- Rebind 直调：`audit/store/store.go:81,107,149`、`mail/store/store.go:68,77`、`assets/store/store.go:77,81,94,98`、`canvas/store/store.go:74`、`billing/store/internal/query/query.go:27`（`LockRow` 内）。
- 方言词汇别名样板：`mail/store/store.go:22-27`、`assets`、`task` 等各自 `Postgres = sqltext.Postgres / SQLite = sqltext.SQLite`。

**复用面**：19 个 store。

**判据命中**：② 同构；③ 无私有语义；① 方言/占位符规则是须单点守护的不变量。

**结论：抽（执行面）。** Rebind 规则本身已在 `foundation/sqltext`（`sqltext.go:29-46`），不需要再写一份；下沉目标是让 store 不再自己持 dialect 字段、不再自己调 Rebind——由 `sqldb` 包装句柄在 `Exec/Query` 内部完成。

#### 2.1.3 时间编码 / 解析

**现状证据**：时间戳以 TEXT 列存储，各 store 自写 `timestamp/ts/stamp/timeText/Time` 与 `parseTime/parseStamp/ParseTimestamp`。布局存在 **4 种变体**：

| 布局变体 | 证据 | 位置 |
| --- | --- | --- |
| RFC3339Nano 变宽 | `billing/store/internal/query/query.go:52-66`、`affiliate/store/store.go:420,432`、`workbench/store/store.go:83,89`、`critique/store/store.go:84,91`、`drama/store/store.go:84,90`、`project/store/store.go:74`、`task/store/store.go:74,82`、`generation/store/store.go:59,118`、`payment/store/internal/query/query.go:52,64`、`policysettings/store/store.go:252,256`、`logicalmodel/store/store.go:75,93`、`channeladmin/store/store.go:67,78`、`announcements/store/store.go:641,654` | 多数派 |
| 定宽 9 位纳秒（固定宽，保证字符串比较有序） | `assets/store/internal/query/query.go:20-34`；`audit/store/store.go:246,248`（写定宽 9 位，读 `:130` 用 RFC3339Nano 兼容解析） | assets、audit；注释明确变宽会破坏同秒内 `>`/`<=` 比较（`assets/query.go:15-19`） |
| 定宽 3 位毫秒 | `identity/store/internal/query/query.go:15-33`、`mail/store/store.go:301-314`（先试 `2006-01-02T15:04:05.000Z` 再回退 RFC3339Nano） | identity、mail |
| 可空时间（零值写 NULL / 空串） | `assets/store/store.go:102-107` `nullableTS`、`identity/store/internal/query/query.go:28-33` `NullableTime`、`logicalmodel/store/store.go:82,100`、`channeladmin/store/store.go:85` | 可空列分支 |

**复用面**：19 个 store 中 17 个直接含时间编解码（canvas 无时间列；个别纯 KV 读取除外，见 §6.1 表）。

**判据命中**：② 同构（输入 `time.Time` / 输出字符串或反之，空值规则一致）；③ 基本无私有语义，但**布局选择是一种语义契约**（定宽才可做字符串比较，变宽必须走原生时间函数——见 §2.1.7）。

**结论：部分抽。**
- 抽：`TimeText/ParseTimeText/NullableTime` 纯函数 codec 与默认（变宽 RFC3339Nano）实现；可空分支入 codec。
- 不抽：历史列布局不在本轮强制改写（assets 定宽 9 位、identity/mail 定宽 3 位各有兼容读取路径）；新列统一规范见 §4.2。
- 风险提示：若把所有读取强行换成同一布局，可能破坏 assets/identity 依赖字符串比较的查询，属行为变更，须单列验收。

#### 2.1.4 bool 编码 / 解码

**现状证据**：PG 布尔列拒绝整数绑定（须 native bool），SQLite 走 0/1 affinity；读取侧还要兼容 bool / int64 / int32 / int / []byte / string 多态。

- 编码（按方言分派）：`billing/store/internal/query/query.go:69-80` `Bool(value, dialect)`；`identity/store/internal/query/query.go:72-87` `BoolInt/BoolParam`；`workbench/store/store.go:425-430` `boolTrue()`（PG 返 `TRUE`、SQLite 返 `1`）；`announcements/store/store.go:634` `boolArg`。
- 解码（多态）：`identity/store/internal/query/query.go:48-69` `Bool(value any)`（bool/int/int32/int/[]byte/string 全分支）。

**复用面**：billing、identity、workbench、announcements；其余 store 的 bool 列多以 INTEGER 0/1 直存直读（§4.1 列出现状混用）。

**判据命中**：② 同构方言规则；③ 无私有语义。

**结论：抽。** 并入新基础包 codec（`BoolArg/BoolDecode`）；多态解码已在 identity 内成型，可作为唯一参考实现上收。

#### 2.1.5 行锁 / 事务级咨询锁

**现状证据**：

- `FOR UPDATE` 行锁（PG 专属，SQLite 单写者序列化、无行锁）：
  - `billing/store/internal/query/query.go:19-32` `LockRow(statement, dialect)`（Rebind 后 PG 追加 ` FOR UPDATE`）；
  - `assets/store/store.go:86-91` `forUpdate()`；
  - `task/store/store.go:578-580`（`forUpdate && dialect == Postgres`）；
  - `project/store/store.go:225-236` `lockProject`（PG 走 `SELECT ... FOR UPDATE`，SQLite 走 no-op `UPDATE` 抢写锁）；
  - `payment/store/store.go:107` 调 `LockRow`。
- `pg_advisory_xact_lock`（PG 专用并发原语，SQLite 无对应物）：
  - `identity/store/store.go:140-145`（建首账号前的事务级咨询锁，锁号 `7301`）；
  - `payment/store/store.go:470-485`（同型咨询锁）；
  - `migrations.go:203` 迁移器自身也用 PG advisory lock（属 runner 内部，见 §4.1）。

**判据命中**：
- `FOR UPDATE` 追加规则：② 同构方言规则，③ 无私有语义 → **抽**（`LockRow` 并入基础包）。
- advisory xact lock：是 PG 专属并发控制语义，锁号、持锁范围、与业务临界区的对应关系属调用点不变量 → **不抽，保留调用点**；可在基础包留一个方言判定辅助（是否 PG），但不开「通用咨询锁」抽象。

#### 2.1.6 LIKE 通配符转义

**现状证据**：

- 已转义：`payment/store/internal/query/query.go:67-70` `EscapeLike`（与语句里 `ESCAPE '\'` 配对，`payment/store/queries.go:77-78`）；`channeladmin/store/calllog_store.go:62-71` `escapeLike`。
- **未转义（通配符注入面，静态推断为缺陷）**：`announcements/store/store.go:540,557`、`assets/store/store.go:327`、`billing/store/queries.go:263`、`mail/store/store.go:202`、`identity/store/admin.go:107`、`audit/store/internal/query/query.go:45`。这些 `LIKE ?` 直接把用户关键词拼进模式，`%`/`_` 不被转义。

**判据命中**：② 纯字符串函数同构；③ 无私有语义。

**结论：部分抽。** `EscapeLike` 上收为基础包纯函数；未转义调用点在迁移批次里补齐转义（属缺陷修复，不是抽象收益，单列工作量与回归用例）。

#### 2.1.7 时间范围比较子句（方言原生函数）

**现状证据**：变宽文本时间无法直接做字符串区间比较，各方言调原生函数：

- `task/store/store.go:350-362` `timeAfter/timeBefore`：PG `(col)::timestamptz > (?::timestamptz)`；SQLite `julianday(col) > julianday(?)`。
- 对照：assets 用定宽布局后，直接字符串比较即可（`assets/store/internal/query/query.go:15-19`）。

**判据命中**：② 同构分派；③ 比较表达式绑定「列是 TEXT 时间戳」这一数据层语义，不涉业务规则。

**结论：部分抽。** 作为基础包的特例比较子句构造器（`TimeAfter/TimeBefore`）上收；但它是数据层方言能力，不进 api/contracttest 等业务面。

#### 2.1.8 唯一约束判定 / rows affected / 分页拼接 / JSON 列编码

- **唯一约束判定**：已有 `foundation/sqltext.IsUniqueViolation`，经结构化接口（`pgconn.PgError.SQLState()` / sqlite `Error.Code()`）判定，不读错误文本（`sqltext.go:84-100`）。各 store 复用它即可，**无需新抽象**；待核查各 store 是否还有自写的字符串匹配判定（本轮未逐一点名，列入 §9 未覆盖项）。
- **rows affected**：`Exec` 返回 `(int64, error)`，影响行数由调用点判读；无重复模板，**不抽**。
- **分页 LIMIT/OFFSET 拼接**：语句尾缀 `ORDER BY ... LIMIT ? OFFSET ?` 在多处重复（`audit/store/store.go:184`、`assets/store/sql.go:31` 等），但默认页/页大小上限（20/100）属业务语义（见 §2.3）。纯子句拼接可入基础包，默认值留调用点 → **部分抽**。
- **JSON/数组列编码**：`assets` parts_json、`announcements` title_runs、`audit` metadata_json、`logicalmodel` 等，DTO 形状各域不同（`assets/store/internal/query/query.go:39-80`），**不抽**。

### 2.2 新施工子包边界核查（候选 A2）

上一轮 8 lane 新增/扩展的子包（`docs/build/impl/2026-12-19-admin-settings-gap/README.md` §5）：

- `policysettings/policy`（写不变量）、`policysettings/snapshot`（读投影）；
- `announcements/announcement`、`announcements/banner`；
- `mail/config`、`mail/delivery`、`mail/retention`；
- `channeladmin/calllog`、`channeladmin/channels`、`channeladmin/pricingtier`。

**核查结论（静态阅读）**：

1. **整体边界合规**：facade 只持有不可变 Deps、转发到 internal 规则；`policy/policy.go:21-45` 窄端口 + 冻结字段；`snapshot/internal/logic.go:24-112` 纯读取规则（缺失键/空值/null 失败闭合）；`mail/config/config.go:23-31` 纯值包无 IO；`banner/banner.go:21-45` 窄 store 端口注入。未发现「门面带兄弟 import」「内脏外露」的结构性违例。
2. **债务/违例 1（非 store 包泄漏 `database/sql`）**：
   - `announcements/banner/banner.go:9` import `database/sql`，`:214` 用 `errors.Is(err, sql.ErrNoRows)`；
   - `announcements/announcement/announcement.go:9` import `database/sql`，`:229` 同型判定。
   - 按 §4/G5 纪律，`database/sql` 只应在 store/（或显式事务端口）出现；facade 直接判 `sql.ErrNoRows` 是把驱动级错误透进了不变量层。**正确形态**：store 端口把 `sql.ErrNoRows` 翻译成能力分类错误（如 `api.ErrNotFound`），facade 只 `errors.Is` 能力哨兵。
   - 守卫缺口：G5 目前只在 `internal/`（`g5_subpackage_discipline.go:339-341`）与子包测试（`:482-483`）禁 `database/sql`，**子包根文件（facade）import `database/sql` 未被拦截**，这是本轮发现的守卫盲区（见 §5.2）。
3. **同构读取器（不上收）**：`policy/internal/logic.go:18-30` `DecodeStrict`/`RuneLength`；`snapshot/internal/logic.go:40-92` `Bool/Int64/Strings/String` 读取器。两者错误哨兵绑定本域 `api.ErrMissingKey/ErrInvalidKey/ErrInvalidValue`，携带域内错误语义，按判据③不上收；同域内若要复用，应留在 `policysettings` 能力包内合并，不进 foundation。
4. **三 lane 键目录/读取器结构**：policysettings 的 policy（写）/snapshot（读）/store（KV）分层清晰；未发现跨 capability 复制的规则条目（键清单、枚举字面量）。

### 2.3 HTTP surface 间重复（候选 A3）

**现状证据**（Grep `func decode|writeJSON|writeError|writeClassified|parseIntDefault|parseAdminPagination|writeCSV`，后端 16 个 http 处理器包）：

| 重复件 | 证据（代表） | 性质 | 取舍 |
| --- | --- | --- | --- |
| `writeJSON`（置 Content-Type、WriteHeader、Encode） | `audit/surface/http/handler.go:171-175`、`billing/surface/http/handler.go:929`、`payment/surface/http/handler.go:577`、`announcements/surface/http/handler.go:495`、`mail/surface/http/handler.go:294`、`workbench/surface/http/handler.go:285` 等 | 纯字节编码，无私有语义 | **抽**（纯字节层） |
| `writeError`（`{code,message}` 体） | `audit/handler.go:167-169`、`affiliate/handler.go:274`、`billing/handler.go:925` 等 | 同上 | **抽** |
| `decode/decodeJSON`（读 body、限制/校验） | `audit` 邻包、`billing/handler.go:788`、`project/handler.go:433`、`workbench/handler.go:241`、`mail/handler.go:242`、`channeladmin/handler.go:181`、`identity/handler.go:587`、`announcements/handler.go:454`、`canvas/handler.go:269`、`logicalmodel/handler.go:204` | 字节解析同构；个别带 optional/空体语义分支 | **部分抽**：公共解码抽走；可选体/宽容校验分支留调用点 |
| `writeClassified`（错误→状态/码） | `audit/handler.go:147-156`、`affiliate/handler.go:254`、`billing/handler.go:875`、`payment/handler.go:546`、`identity/handler.go:609` 等 | **混合**：sentinel→分类分支是业务语义；`errclass.ClassOf(err).HTTPStatus()` 回退与 `classifiedCode` 取码是纯规则（`audit/handler.go:154,160-165`） | **部分抽**：`classifiedCode` 辅助与 errclass 回退抽走；各域 sentinel 分支留调用点（§5 失败语义不留调用点之外） |
| `parseIntDefault` | `mail/handler.go:258-267` | 纯数值解析，无私有语义 | **抽** |
| `parseAdminPagination`（页/页大小，下限 1、上限 100） | `assets/handler.go:823-850` | 解析同构；**默认值与上限是业务语义** | **部分抽**：解析函数抽走；默认 20 / 上限 100 留调用点配置 |
| `requireAdmin`（解析管理员 actor） | `billing/handler.go:861-873`、`payment/handler.go:532-544` | 依赖身份端口/会话，是业务接线 | **不抽** |
| CSV 序列化 + 公式注入净化 | 净化实现：`payment/records/records.go:157-189` `renderCSV/csvField`（剥离前导空格/控制符/BOM，中和 `= + - @ \t \r`）；`payment/surface/http/handler.go:525` `writeCSV`（响应头）；`channeladmin/surface/http/calllogs.go:52-80` 另一套 CSV 写出（**未做公式注入净化**，静态推断为缺口） | 行序列化/净化是纯字节规则；列定义与表头是业务 | **部分抽**：共享 CSV 写出器（含净化 + 行上限）下沉；列/表头留调用点；channeladmin 补齐净化 |

**判据备注**：按 `AGENTS.md §5`（`:200-215`），下沉只统一字节布局（JSON 体形状、CSV 转义、分页数字解析）；错误分类结果、鉴权 actor、业务默认值必须留在调用点。

### 2.4 前端可抽件（候选 A4）

**现状盘点**：`web/src/foundation/` 已有 `http/`（`requestJson/HttpError/FetchLike`，`web/src/foundation/http/http.ts:1-90`）、`device/`、`storage/`、`result/`（`Result/ok/err`，`result.ts:6-14`）。能力 adapter 已统一走 `foundation/http`（11 个 adapter import，Grep `@/foundation/http`）。

| 候选 | 证据 | 复用面 | 取舍 |
| --- | --- | --- | --- |
| `joinUrl(baseUrl, path)` 尾斜杠拼接 | 11 个 adapter 字节一致：`announcements/adapter.ts:35`、`affiliate/adapter.ts:44`、`audit/adapter.ts:32`、`assets/adapter.ts:68`、`billing/adapter.ts:51`、`channeladmin/adapter.ts:118`、`identity/adapter.ts:68`、`logicalmodel/adapter.ts:30`、`mail/adapter.ts:74`、`payment/adapter.ts:40`、`policysettings/adapter.ts:39`（函数体均为 `base.replace(/\/$/,'') + path`） | 11 adapter | **抽** 进 `foundation/http` |
| 数值归一 `toFiniteNumber/finite` | `app/adapters/admin-capability-ports.ts:515`、`app/adapters/billing-admin-ports.ts:28`、`app/adapters/affiliate-feature-ports.ts:18`（同构：`Number.isFinite` 否则 0） | 3 处 | **抽**（纯函数，可入 foundation/result 或 adapters 公共工具） |
| `asString/asBoolean` | `admin-capability-ports.ts:84-90` | 局部 | 随上一条一并抽，若复用面不再扩大则不强推 |
| ISO 时间→epoch 毫秒 `epoch` | `affiliate-feature-ports.ts:22` 邻段 | 局部 | 同上 |
| Notice / EmptyState / FieldRow 控件 | 三份副本：`features/account/ui/controls/`、`features/admin/ui/controls/`、`features/affiliate/ui/controls/`。FieldRow 字节一致（account/admin 0 行差异）；Notice 差 5 行、EmptyState 差 9 行（样式 token 微调，形状相同） | account/admin/affiliate 三域 | **抽** 到 `web/src/shared/ui/`（现有 `shared/ui/` 已是跨域控件归属，`shared/ui/button.tsx` 等被多 feature 消费） |
| StatCard / StatusBadge | 仅 `features/admin/ui/controls/`（`stat-card.tsx`、`status-badge.tsx`） | 单域 | **不抽**：当前复用面为一，属预留；待第二域出现再上收 |
| adapter `HttpError`→业务错误码映射 | 各 adapter `classify` 块（如 `announcements/adapter.ts:100-120`） | 11 adapter | **不抽**：码表是业务语义，按 §7.12/7.13 跨域只走端口边 |
| i18n / 错误文案 | 走既有 `messages/*` 与 i18n:gen 机制（declaration-ledger `:35`） | 全前端 | 不新增基础层，沿用现机制 |

**边界提醒**：前端跨域共享只允许落在 `shared/`（UI 原语）或 `foundation/`（无 React、无 IO 原语）；禁止 capability 间直接依赖（`AGENTS.md:367-393`）。

### 2.5 候选决策矩阵总表

| ID | 候选 | 证据（代表） | 复用面 | 判据命中 | 建议归属 | 结论 | 风险/工作量 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| A1-1 | 本地 `WrapSQL/sqlDB/sqlTx` 模板 | audit `:187-225`；operations `:16-65`；workbench `:432-438` | 19 store + assembly | ①②③ | `foundation/sqldb` | **抽** | 低；适配器形状固定，替换机械 |
| A1-2 | dialect 字段 + 直调 Rebind | audit `:52-55,81`；mail `:49-60,68` | 19 store | ②③① | `foundation/sqldb`（规则留 `sqltext`） | **抽** | 低；注意接线点 Deps 形状过渡 |
| A1-3 | 时间编解码 | billing query `:52-66`；assets query `:20-34`；identity query `:15-33`；mail `:301-314` | 17 store | ②③（布局是语义） | `foundation/sqldb` codec；布局规范见 §4.2 | **部分抽** | 中；历史列布局不可强改 |
| A1-4 | bool 编码/解码 | billing query `:69-80`；identity query `:48-87`；workbench `:425-430` | 4+ store | ②③ | `foundation/sqldb` codec | **抽** | 低；多态解码以 identity 为准 |
| A1-5a | `FOR UPDATE` 追加 | billing query `:19-32`；assets `:86-91`；task `:578`；project `:225` | 5 store | ②③ | `foundation/sqldb` | **抽** | 低；SQLite 返空串行为不变 |
| A1-5b | `pg_advisory_xact_lock` | identity `:140-145`；payment `:470-485` | 2 store | ①（PG 专属并发不变量） | 保留调用点 | **不抽** | —；可留方言判定辅助 |
| A1-6 | LIKE 转义 | payment query `:67-70`；channeladmin `:69-71`；未转义 6 处（§2.1.6） | 2 已用 + 6 待补 | ②③ | `foundation/sqldb`/`sqltext` 纯函数 | **部分抽** | 低；补转义需回归关键词搜索 |
| A1-7 | 时间范围比较子句 | task `:350-362` | 1 store（范式可复用） | ②③ | `foundation/sqldb` 特例 API | **部分抽** | 中；语义绑定列类型 |
| A1-8a | 唯一约束判定 | `sqltext.go:84-100` | 全 store | 已在基础层 | `foundation/sqltext` | 维持 | 核查是否有自写文本判定 |
| A1-8b | 分页子句拼接 | audit `:184`；assets sql `:31` | 多 store | ②（默认值不抽） | 基础包纯拼接 / 调用点默认值 | **部分抽** | 低 |
| A1-8c | JSON/数组列编码 | assets query `:39-80` | 多域 | ③排除 | 各能力包内 | **不抽** | — |
| A2-1 | 子包 facade 泄漏 `sql.ErrNoRows` | banner `:9,214`；announcement `:9,229` | 2 文件 | ① 应单点归分类错误 | store 端口翻译 / 能力 api | **修（债务）** | 低；随 G5 补守卫 |
| A2-2 | 同构读取器（policy/snapshot） | policy/internal `:18-30`；snapshot/internal `:40-92` | 同 capability | ③排除（域内错误哨兵） | 能力包内合并 | **不上收** | — |
| A3-1 | writeJSON/writeError | audit `:167-175`；billing `:925-929` 等 | 16 处理器 | ②③ | `foundation/httpx`（纯字节层） | **抽** | 低 |
| A3-2 | decode/decodeJSON | billing `:788`；project `:433`；mail `:242` 等 | 12+ 处理器 | ②（宽容分支不抽） | `foundation/httpx` | **部分抽** | 低-中 |
| A3-3 | writeClassified sentinel 分支 | audit `:147-156`；billing `:875` | 16 处理器 | ③排除（业务语义） | 调用点；`classifiedCode` 辅助可抽 | **部分抽** | 低 |
| A3-4 | parseIntDefault / 分页解析 | mail `:258-267`；assets `:823-850` | 多处理器 | ②（默认值不抽） | `foundation/httpx` | **部分抽** | 低 |
| A3-5 | requireAdmin actor 解析 | billing `:861-873`；payment `:532-544` | 2 处理器 | ③排除（业务接线） | 调用点 | **不抽** | — |
| A3-6 | CSV 写出 + 公式净化 | payment/records `:157-189`；calllogs `:52-80` | 2 域 | ②③（列定义不抽） | `foundation/httpx` CSV 写出器 | **部分抽** | 中；channeladmin 补净化 |
| A4-1 | `joinUrl` | 11 adapter（§2.4） | 11 adapter | ②③ | `foundation/http` | **抽** | 低 |
| A4-2 | 数值/字符串/时间归一 | admin-ports `:84,515`；billing-ports `:28`；affiliate-ports `:18` | 3 处 | ②③ | `foundation/result` 或 adapters 公共工具 | **抽** | 低 |
| A4-3 | Notice/EmptyState/FieldRow | account/admin/affiliate `controls/` | 3 域 | ②③ | `web/src/shared/ui` | **抽** | 低；先对齐 5/9 行样式差 |
| A4-4 | StatCard/StatusBadge | admin `controls/` | 单域 | 预留 | 保留 admin | **不抽** | — |
| A4-5 | adapter 错误码映射 | announcements adapter `:100-120` | 11 adapter | ③排除 | 调用点 | **不抽** | — |

---

## 3. B 部分目标分层与 API 草案

### 3.1 现状矛盾与设计约束

**矛盾陈述**：

- G2 明确 `foundation/` 不得 import `database/sql`（`g2_import_graph.go:59-66`）；`store-adapter-onboarding §1/§7` 明确不建 foundation DB 适配、各 store 保留本地 WrapSQL 模板（`store-adapter-onboarding-2026-12-16.md:1-40,118-151`）。
- 但每个 store 都在重复：方言分派、本地适配器模板、bool/时间/锁/转义 codec（§2.1）。矛盾的根源是「**中性端口 `tx.DB/tx.Tx` 不携带方言**」（`foundation/tx/tx.go:14-45`），导致方言信息只能下沉到每个 store 自己持有。

**不可越过的约束**：

1. foundation 仍不得依赖任何业务能力包/模块/assembly/cmd（`g2_import_graph.go:75-79`）。
2. 中性端口 `tx.Tx/tx.DB` 的形状不能要求业务侧认知 `*sql.Tx/*sql.DB`（`tx/tx.go:1-5`）。
3. 双数据库硬要求不变：PostgreSQL + SQLite 都必须能跑（`backend/ARCHITECTURE.md` 双库段）；SQLite 实库测试是当前唯一回归网。
4. 跨能力写同一事务的原子性不被破坏：审计/任务等 Then 回调与业务写共一个事务（`billing/api/deps.go:36,73,85,128,147`；`foundation/audit/audit.go:33-35`）。

### 3.2 推荐包切分

**新增 `backend/foundation/sqldb`**（命名备选见 §8 决策点 1），一条能力轴：「标准库 SQL 连接的方言感知执行面」。职责：

1. 接收已打开的 `*sql.DB`（连接由 cmd/infra 注入，sqldb 不做 `sql.Open`、不注册 driver）；
2. 校验并冻结方言；
3. 包装成实现 `tx.DB` 的句柄，`Exec/Query/Atomic` 内部自动 Rebind；
4. 提供一组纯函数 codec（Bool/Time/NullTime/EscapeLike/LockRow/时间比较子句），纯函数部分不触驱动；
5. 暴露方言判定辅助（是否 PG），但不提供通用咨询锁抽象。

**保持不变**：

- `foundation/sqltext`：纯文本词汇（`Dialect`、`Rebind`、`Placeholders`、`IsUniqueViolation`），不依赖 `database/sql`（`sqltext.go:1-101`）。
- `foundation/tx`：中性端口 `Tx/DB/Rows`，不含驱动、不含方言（`tx.go:14-45`）。

**依赖方向**（单向，无环）：

```
foundation/sqldb  ──►  foundation/tx        （实现其 DB/Tx 端口）
                  ──►  foundation/sqltext   （方言词汇、Rebind、唯一约束判定）
                  ──►  stdlib database/sql （仅本包白名单内）
capability/*/store, modules/*/store  ──►  foundation/sqldb + foundation/tx + 本域 api
```

sqldb 不 import 任何 `capability/`、`modules/`、`assembly/`、`migrations/`；不 import ORM/Redis（沿用 G2 既有禁项，`g2_import_graph.go:61`）。

### 3.3 API 草案（静态设计，未落地）

```go
// Package sqldb 是标准库 SQL 连接的方言感知执行面。
// 它实现 foundation/tx 的 DB/Tx 端口；store 只拿到中性句柄，
// 不再自己持有 dialect 字段、不再自己调 Rebind。
package sqldb

import (
    "context"
    "database/sql"
    "time"

    "bashart/backend/foundation/sqltext"
    "bashart/backend/foundation/tx"
)

// Dialect 复用 sqltext 词汇，避免第二份方言枚举。
type Dialect = sqltext.Dialect

// DB 持有连接池与方言，实现 tx.DB。
type DB struct {
    conn    *sql.DB
    dialect sqltext.Dialect
}

// Open 注入已打开的连接池并冻结方言；空方言默认 Postgres（与现样板一致），
// 未知方言返回错误。不做 driver 注册、不读环境变量。
func Open(conn *sql.DB, dialect string) (*DB, error)

// Dialect 返回冻结方言（只读）。
func (db *DB) Dialect() Dialect

// Exec/Query 内部自动 Rebind；语句仍用可移植 `?` 占位。
func (db *DB) Exec(ctx context.Context, statement string, args ...any) (int64, error)
func (db *DB) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error)

// Atomic 开事务，闭包收到的仍是中性 tx.Tx（包装句柄）。
func (db *DB) Atomic(ctx context.Context, fn func(tx.Tx) error) error

// Tx 包装 *sql.Tx 与方言，实现 tx.Tx。
type Tx struct {
    tx      *sql.Tx
    dialect sqltext.Dialect
}
func (t *Tx) Exec(ctx context.Context, statement string, args ...any) (int64, error)
func (t *Tx) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error)

// ---- 纯函数 codec（不触驱动，可在 contracttest/纯单测覆盖） ----

// BoolArg 按方言绑定布尔：PG 收 native bool，SQLite 收 0/1。
func BoolArg(value bool, d Dialect) any

// BoolDecode 兼容 bool/int/int32/int/[]byte/string 多态读取（以 identity 现状为准）。
func BoolDecode(value any) (bool, error)

// TimeText 写 TEXT 时间戳（默认变宽 RFC3339Nano；零值写空串）。
func TimeText(at time.Time) string

// NullableTime 可空时间：零值写 nil（SQL NULL）。
func NullableTime(at time.Time) any

// ParseTimeText 读 TEXT 时间戳；空串返零值。
func ParseTimeText(raw string) (time.Time, error)

// EscapeLike 转义 LIKE 通配符 % _ 与反斜杠。
func EscapeLike(value string) string

// LockRow 临界读语句：Rebind 后 PG 追加 " FOR UPDATE"，SQLite 返空串。
func LockRow(statement string, d Dialect) string

// TimeAfter/TimeBefore 生成时间区间比较子句（方言原生函数分派）。
// 仅用于 TEXT 时间戳列；定宽布局的列可直接字符串比较，不必走这里。
func TimeAfter(column string, d Dialect) string
func TimeBefore(column string, d Dialect) string

// IsUniqueViolation 直接复用 sqltext，不第二份判定。
func IsUniqueViolation(err error) bool { return sqltext.IsUniqueViolation(err) }
```

**错误分类**：执行错误不外泄驱动类型；唯一约束判定走 `sqltext.IsUniqueViolation`；`sql.ErrNoRows` 由 store 端口翻译成能力分类错误（`api.ErrNotFound` 等），不上浮到 facade（修 A2-1 债务）。

**DTO**：sqldb 不定义业务 DTO；`Entry/Row` 等仍归各域 api。

### 3.4 与 `tx` / `sqltext` 的合并或删除关系

按 AGENTS「新增抽象必须回答删掉或合并了哪一个」：

| 既有包 | 处置 | 理由 |
| --- | --- | --- |
| `foundation/sqltext` | **保留，不合并** | 已是纯文本层、无驱动；sqldb 复用其 `Dialect/Rebind/Placeholders/IsUniqueViolation`。合并会把纯文本规则重新拖回驱动侧，违背现有分层注释（`sqltext.go:1-5`）。 |
| `foundation/tx` | **保留端口，不删** | 中性 `Tx/DB/Rows` 是跨能力回调的契约（`tx.go:30-40`）；sqldb 是其标准库实现，二者是「端口 / 实现」关系。 |
| 各 store 本地 `WrapSQL/sqlDB/sqlTx` | **删除**（迁移完成后） | 被 `sqldb.Open` 取代；§2.1.1 的 19 份模板是本轮明确要删掉的重复件。 |
| 各 store 本地 dialect 校验/别名样板 | **删除** | 方言校验上收 `sqldb.Open`；别名常量保留一个批次兼容，随后去掉。 |
| 各 store 内自写 Bool/Time/EscapeLike/LockRow 私有副本 | **删除** | 被 sqldb codec 取代；域内独有形状（如 parts_json 编码）保留。 |

### 3.5 跨能力事务回调与 Then 正确性

**现状链路**（静态阅读）：

1. 业务 store 经 `Atomic` 开事务；闭包内写本域行；
2. Then 回调 / `audit.Sink.AppendTx(ctx, txn, entry)` 收到中性 `tx.Tx`（`foundation/audit/audit.go:33-35`；`billing/api/deps.go:36`）；
3. 审计 journal 经 `store.InsertTx(ctx, txn, entry)` 用同一 `tx.Tx` 追加（`audit/store/store.go:69-74`）；
4. 回调失败则整体回滚（`audit/store/store.go:66-68` 注释）。

**包装后的保持要点**：

- **回调参数仍是 `tx.Tx` 端口**，不是 `*sql.Tx`；包装句柄 `*sqldb.Tx` 满足该接口，能力侧/审计侧无需感知方言。
- **避免双重 Rebind**：业务侧语句用可移植 `?`；Rebind 只在 `sqldb.Tx.Exec/Query` 内部做一次。回调链路不得再调 `sqltext.Rebind`（现状 store 内直调 Rebind 随迁移去掉，§2.1.2）。
- **原子性**：同一 `*sql.Tx` 上的多域写入共享 commit/rollback；包装层不另开连接、不缓存语句句柄。
- **嵌套 Atomic 禁令维持**：闭包内不得再 `Atomic`/Begin/Commit/Rollback（`tx.go:32-37`）；G5 对事务令牌的拦截继续生效（`g5_subpackage_discipline.go:427-437`）。
- **跨能力写同一事务**：审计追加、任务 `InsertSubmitted`（`task/api/deps.go:68`）等既有接缝不变；合同测试（`contracttest` 内存双实现）保持通过。

### 3.6 测试模板与注入过渡

**现状**：store 测试打开真实 SQLite 文件/内存库，`migrations.ApplyDialect` 建表，再 `store.New(Deps{DB: WrapSQL(db), Dialect: ...})`（如 `audit/store/store_sqlite_test.go`、`assembly/*_sqlite_test.go`）。

**过渡设计**：

- 阶段 0：`sqldb.Open(db, "sqlite")` 产出 `tx.DB`；store 构造签名暂保留 `Deps.DB tx.DB` 与 `Deps.Dialect`（兼容旧接线），内部优先从 DB 句柄取方言。
- 阶段 1：逐 store 切到 `sqldb`，测试夹具把 `WrapSQL(db)` 换成 `sqldb.Open(db, dialect)`；`pg_live_*_test.go` 注入 `sqldb.Open(db, "postgres")`。
- 阶段 2（收尾）：store 去掉 `Deps.Dialect` 字段与本地方言校验；assembly 接线统一传 `sqldb` 句柄。
- 纯 codec 走不触库的单测；执行面走 SQLite 实库；PG 行为在有 DSN 的环境跑 `pg_live`（§6.4）。

---

## 4. schema / 迁移 / 语义约定

### 4.1 迁移 runner 归属

- 现状：`backend/migrations/migrations.go` 自带方言解析（`parseDialect :120-127`）、PG/SQLite 计划（`planFor :148-159`）、PG advisory lock（`:203`）、SQLite 重试退避（`:237-258,423-429`），直接收 `*sql.DB`。
- **建议：保持独立，不并入 sqldb。** runner 职责是 DDL 部署（版本台账、幂等、并发起迁），与 store 执行面是两类问题；它可以复用 `sqltext` 方言词汇，但不成为 `sqldb` 的消费者。
- 理由：并入会让基础包背负 DDL 生命周期与重试策略，违反「一条能力轴一个包」；且 runner 在 cmd 启动最早阶段运行（G2 对 cmd 可达 migrations 的既有规则，`g2_import_graph.go:87-90`）。

### 4.2 布尔列规范（现状混用清查）

**现状**（Grep `BOOLEAN|INTEGER` on migrations）：

- `BOOLEAN NOT NULL DEFAULT ...`：identity `00003_identity.sql:21,70`；billing `00005_billing.sql:51`、`00006_billing.sql:17`；channeladmin `00015_channeladmin.sql:9,49,50,81,85,86`；logicalmodel `00016_logicalmodel.sql:12,54,78,126`；workbench `00019_workbench.sql:16,35`；task `00018_task.sql:98` 等。
- INTEGER 0/1 布尔语义：announcements `00066_announcements.sql` `pinned INTEGER NOT NULL DEFAULT 0`；mail `00054_mail.sql` `enabled INTEGER NOT NULL DEFAULT 0`；assets `00010_assets.sql:17,18` `fast_start/needs_transcode`；project `00021_project.sql:11` `write_claims`；drama `00032_drama.sql:62` `applied`。

**建议约定**：

1. **新表布尔列统一 `BOOLEAN`**；历史 INTEGER 0/1 列不动 DDL，由 `BoolDecode` 兼容读取。
2. 不做一次性 BOOLEAN↔INTEGER 迁移（双库 DDL 差异 + 无 PG 实库验证，风险高）；新列规范写入 §3.2 持久化样板文档。
3. 守卫建议：静态扫描新 migration，布尔语义列名（`is_/enabled/_flag/pinned` 等）若用 INTEGER 给出提示（非硬红，先债后台账）。

### 4.3 时间戳 TEXT 约定

**现状**：变宽 RFC3339Nano 多数派；assets 定宽 9 位（`assets/query.go:20`）；identity/mail 定宽 3 位（`identity/query.go:15`、`mail/store.go:312`）。

**建议约定**：

1. **新列**：UTC、定宽 RFC3339 纳秒（与 assets 现状一致），保证字典序 == 时间序，可做文本区间比较。
2. **历史列**：读取路径兼容变宽与定宽（`ParseTimeText` 双格式）；写入不强制回灌重写。
3. 可空时间列：零值写 NULL（`NullableTime`），非空列零值写空串（现状两种都有，新列选 NULL 语义并在文档写明）。

### 4.4 LIKE 大小写语义

- 现状查询全用 `LIKE`（无 `ILIKE`/`NOCASE` 出现在 DDL；Grep migrations 无命中）。PG `LIKE` 区分大小写，SQLite `LIKE` 对 ASCII 不区分——**跨方言大小写行为不一致**，属隐性语义差。
- 建议在基础层/文档显式定义：搜索匹配统一走 `lower(col) LIKE lower(?)` 形态（跨方言等价），或由调用点明确接受差异；新增 `ILIKE/NOCASE` 用法须评审。守卫可扫描新语句中的 `ILIKE|NOCASE`。

### 4.5 其他方言注意点（清单，供后续迁移核对）

- **部分唯一索引**：PG 部分索引 `WHERE ...` 与 SQLite 部分索引语法差异；现有迁移未见到跨方言冲突点，迁移时逐条核对。
- **`ALTER TABLE` 加列**：`00054_mail.sql:30-33` 已用 `ALTER TABLE ... ADD COLUMN`；双库兼容写法（带默认值、不可空约束）保持现状。
- **`ON CONFLICT ... DO UPDATE`**：PG/SQLite 都支持，占位符 Rebind 后需核对 `excluded.` 列引用（assets `sql.go:101-132,149-159,180-194`）。
- **`COALESCE/SUM/MAX`**：跨方言一致，无方言分支。

---

## 5. 守卫与文档改动清单（只写建议，不改原文）

### 5.1 守卫脚本现状

- G2 导入图：foundation 禁 `gorm.io/go-redis/redis/database/sql`（`g2_import_graph.go:59-66`）；foundation 禁依赖 capability/modules/assembly/cmd（`:75-79`）。
- G5 子包纪律：internal/ 禁 `database/sql`（`:339-341`）；子包测试禁 `database/sql`（`:482-483`）；事务令牌/Begin/Commit/Rollback 拦截（`:427-437`）。
- G7 独立构建：按包隔离编译 + race（`g7_isolated_build.go:1-60`）；入口 `check.ps1:16-31`（静态守卫 → 守卫自测 → G7 隔离构建）。
- G3 端口引用限制、G6 迁移归属、G8 错误卫生：本轮未改动，新基础包须同样通过。

### 5.2 建议新增/调整的机械守卫（按性质：写错就红，不设数字闸门）

| # | 守卫 | 落点 | 规则 |
| --- | --- | --- | --- |
| G-1 | foundation `database/sql` 白名单 | `g2_import_graph.go:59-66` | 仅 `foundation/sqldb` 允许 import `database/sql`；其余 foundation 包维持禁令。自测夹具补：sqldb 内合法、其它 foundation 包内非法。 |
| G-2 | 非 store 包禁 `database/sql` | G5（扩 `g5InternalImports` 同级规则） | capability/modules 中，非 `store/`、非 `surface/` 文件不得 import `database/sql`；修 banner/announcement 漏检（A2-1）。过渡批次内 store 包自身豁免。 |
| G-3 | 禁本地适配器模板 | 新 G 规则（或 G5） | 业务代码（非 sqldb）不得定义名为 `WrapSQL/sqlDB/sqlTx` 的类型/函数；编译器/ AST 扫描命名声明。 |
| G-4 | 禁 store 内直接 Rebind 分派 | 新 G 规则 | store 非测试代码不得直接调 `sqltext.Rebind`（执行走 sqldb 句柄）；`sqltext` 纯文本函数仍可被 sqldb 与纯查询构造器使用。 |
| G-5 | 禁自写 bool/time 方言分派 | 新 G 规则 | store 内不得出现 `dialect == Postgres` 形态的 bool/time 分支（锁/时间比较子句改走 sqldb API）；特例（advisory lock）列入白名单注释。 |
| G-6 | 新增 migration 布尔/时间列规范提示 | G6 邻接 | 静态提示非硬红：布尔语义列用 INTEGER、时间列布局非定宽，记入债台。 |
| G-7 | LIKE 大小写/转义扫描 | 新 G 规则 | 新增语句出现 `ILIKE/NOCASE` 须显式标注；`LIKE ?` 关键词未走 `EscapeLike` 给提示（先债后台账，避免一次性红一片）。 |

### 5.3 文档同步建议（拟修改要点，不改原文）

| 文档 | 拟更新要点 |
| --- | --- |
| `AGENTS.md §3.2 持久化样板`（`:116-141`） | 改写：store 持久化样板从「本地 WrapSQL 模板 + 自持方言」改为「注入 `sqldb` 句柄；codec 走基础包；ErrNoRows 由端口翻译」；补充布尔/时间列规范（§4.2/4.3）。 |
| `backend/ARCHITECTURE.md` | G2 段注明 `database/sql` 白名单仅 `foundation/sqldb`；Store 适配器归属段更新为 sqldb 标准库实现；双库硬要求补「PG 实库验证未覆盖」现状注记。 |
| `docs/design/gen2/store-adapter-onboarding-2026-12-16.md` §1/§7 | 登记裁决变更：从「不建 foundation DB 适配、本地模板」改为「建 `foundation/sqldb` 执行面，本地模板删除」；写明退出条件（19 store 迁移完成、G-1..G-5 绿、pg_live 通过）。 |
| `docs/design/gen2/declaration-ledger.md` §2 | 登记一条：方言/codec 复用为单源（sqldb），不涉及跨语言 codegen；若未来第三语言接 SQL，再走三件套。 |
| 债务/ADR | 补 A2-1（facade 泄漏 sql.ErrNoRows）、channeladmin CSV 未净化、6 处 LIKE 未转义三条债务及退出条件。 |

---

## 6. store 改造清单与分批施工计划

### 6.1 19 个 store 清单与难度分类

难度口径：**简单** = 仅适配器/方言模板替换，无复杂事务回调；**中** = 含时间/bool/锁/多表查询，无跨能力 Then；**高** = 含 PG 专用锁、复杂账本/租约、跨能力事务回调。

| # | store 路径 | 方言分支点（证据） | 时间 | bool | 锁/咨询锁 | 转义 | 难度 | 首批 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | `backend/capability/audit/store` | `store.go:52-55,81,107,149` | `:130,246,248` | — | — | 未转义 `query.go:45` | 简单 | 是 |
| 2 | `backend/capability/affiliate/store` | `store.go:68-71` | `:420,432` | — | — | — | 简单 | 是 |
| 3 | `backend/capability/agentgateway/operations/store` | `store.go:16-65`（仅适配器，无方言字段） | — | — | — | — | 简单 | 是 |
| 4 | `backend/capability/generation/store` | `store.go:46-56` | `:59,118` | — | — | — | 简单 | 是 |
| 5 | `backend/capability/policysettings/store` | `store.go:63-66,80,122,130` | `:252,256` | — | — | — | 简单 | 是 |
| 6 | `backend/modules/canvas/store` | `store.go:61-68,74` | — | — | — | — | 简单 | 是 |
| 7 | `backend/capability/announcements/store` | `store.go:55-58` | `:641,648,654` | `:634` | — | 未转义 `:540,557` | 中 | 批次 2 |
| 8 | `backend/capability/channeladmin/store` | `store.go:7`；`calllog_store.go` | `:67,78,85` | — | — | `:69-71` 已转义 | 中 | 批次 2 |
| 9 | `backend/capability/logicalmodel/store` | `store.go:8,843` | `:75,82,93,100` | — | — | — | 中 | 批次 2 |
| 10 | `backend/capability/mail/store` | `store.go:49-60,68` | `:301-314` | — | — | 未转义 `:202` | 中 | 批次 2 |
| 11 | `backend/modules/workbench/store` | `store.go:52-55` | `:83,89` | `:425-430` | — | — | 中 | 批次 2 |
| 12 | `backend/modules/project/store` | `store.go:50-53` | `:74` | — | `:225-236` 双路径 | — | 中-高 | 批次 2/3 |
| 13 | `backend/modules/drama/store` | `store.go:54-57` | `:84,90` | — | — | — | 中 | 批次 2 |
| 14 | `backend/modules/critique/store` | `store.go` | `:84,91` | — | — | — | 中 | 批次 2 |
| 15 | `backend/capability/assets/store` | `store.go:77,81,94,98` | query `:20-34`；`store.go:102-107` | — | `:86-91` | 未转义 `:327` | 中-高 | 批次 2/3 |
| 16 | `backend/capability/billing/store` | `store.go:18`；query `:27` | query `:52-66` | query `:69-80` | query `:19-32` `LockRow` | 未转义 `queries.go:263` | 高 | 批次 3 |
| 17 | `backend/capability/payment/store` | `store.go:16` | query `:52,64` | — | `:107` `LockRow`；`:470-485` advisory | query `:67-70` | 高 | 批次 3 |
| 18 | `backend/capability/identity/store` | `store.go:14,655` | query `:15-33` | query `:48-87` | `:140-145` advisory | 未转义 `admin.go:107` | 高 | 批次 3 |
| 19 | `backend/capability/task/store` | `store.go:10,1008` | `:74,82` | — | `:578-580`；`InsertSubmitted` tx 回调 | — | 高 | 批次 3 |

### 6.2 分批与验收门槛

**阶段 0：基础包落地（不接线旧 store）**
- 建 `foundation/sqldb`：`Open/Exec/Query/Atomic/Tx` + codec 纯函数；SQLite 实库冒烟；纯函数单测。
- 门槛：`go test ./foundation/...` 绿；G2/G5 自测补夹具；旧 store 行为零变化。
- 退出条件：基础包 API 冻结评审通过。

**批次 1：简单 store 模板迁移**（#1-6）
- 替换 `WrapSQL` → `sqldb.Open`；去掉本地 Rebind 直调；时间/bool 若有则切 codec。
- 门槛：每 store SQLite 实库测试绿；`check.ps1` 全门绿；接线点 assembly 同步。
- 退出条件：6 个 store 无本地适配器模板残留。

**批次 2：中难度 store**（#7-14，+15 部分）
- 时间/bool/锁/分页切基础 API；补齐 LIKE 转义（announcements/mail/identity/assets/billing 未转义点随各自批次修）。
- 门槛：同上；新列布尔/时间规范落到对应 migration（若本批涉及改表）。

**批次 3：高难度 store**（#16-19，+15、#12 收尾）
- 账本/租约/咨询锁/跨能力 Then 回调逐一切换；保持事务原子性测试（reserve-then、audit InsertTx）。
- 门槛：SQLite 全绿；`pg_live` 在有 DSN 环境跑通（§6.4）；G-3/G-4/G-5 守卫无红。

**收尾**
- 删除 store 本地 `Deps.Dialect` 字段与别名常量；assembly 统一传句柄；文档/台账更新（§5.3）。

### 6.3 assembly 接线改动

- 现状：每接线点 `xxxstore.WrapSQL(db)` + `xxxstore.Dialect(dialect)`（`assembly/affiliate.go:181-182` 等 133 处）。
- 目标：一处 `db := sqldb.Open(rawDB, cfg.SQLDialect)`，各 store 收同一 `tx.DB` 句柄；过渡批次允许双参并存。
- 注：`agentgateway` journal 由 `NewAgentWorkerOperationJournal(sd.DB, sd.SQLDialect, cfg.Now)` 构造（`assembly/agentworker_wiring.go:188`），随 #3 切换。

### 6.4 测试与 PG 验证现状

- 本机 `BASHART_TEST_PG_DSN` 未设置；`pg_live_*_test.go` 带 `pg_live` build tag / DSN 判定（如 `assembly/pg_live_billing_test.go:28-32`），无 DSN 不执行。
- 本轮所有 SQL 行为结论仅经 SQLite 实库覆盖；**PG 侧占位符、布尔绑定、`FOR UPDATE`、advisory lock、`ON CONFLICT`、部分索引的真实行为未在本机验证**。
- 建议：批次 3 完成后，在有 DSN 的 VM/环境跑全套 `pg_live`；未跑通前，B 部分结论标注「PG 行为静态推断」。

### 6.5 明确先不动的特例

| 对象 | 理由 |
| --- | --- |
| `migrations/` runner（DDL 部署、重试、PG advisory 起迁锁） | 职责独立，§4.1；不并入 sqldb。 |
| 两个 `pg_advisory_xact_lock`（identity 首账号、payment 订单号） | PG 专属并发原语，锁号与临界区是调用点不变量（A1-5b）。 |
| `generation` 能力配置缓存投影（纯 KV 缓存，语义简单） | 随批次 1 机械迁移，不特殊设计。 |
| 各域 JSON/parts/title_runs 列编码 | 私有 DTO 形状，不上收（A1-8c）。 |
| 前端 StatCard/StatusBadge | 单域预留，不抽（A4-4）。 |

---

## 7. 风险 / 回滚 / 工作量

### 7.1 主要风险

1. **PG 实库盲区（最高）**：SQLite 单写者序列化掩盖了行锁、并发占位符、布尔绑定的 PG 差异；本机无 DSN，回归网不覆盖 PG。缓解：批次 3 后强制 `pg_live` 环境验证；advisory lock 维持现状不改语义。
2. **时间布局兼容**：强切 codec 可能破坏依赖定宽字符串比较的查询（assets/identity）。缓解：codec 双格式读取；历史列不回灌；新列规范单列。
3. **事务回调回归**：Then/InsertTx 跨能力写最易在包装句柄上出问题（双重 Rebind、句柄错位）。缓解：合同测试 + 现有 reserve-then/audit 事务测试保持绿；回调参数类型不变。
4. **守卫误报**：新 G-3/G-4/G-5 初期可能扫出历史残留一片。缓解：先债后台账、分批转硬红；白名单注释特例。
5. **接线双参过渡**：`Deps.DB` 与 `Deps.Dialect` 并存期易出现方言来源不一致。缓解：句柄单一来源，过渡期单测断言句柄方言与 Deps.Dialect 一致。

### 7.2 回滚策略

- 每批次独立 PR；基础包与旧 store 并存，旧 store 可回退本地模板。
- 句柄构造点集中在 assembly；回滚即把 `sqldb.Open` 换回 `WrapSQL`（签名兼容期内改动面小）。
- 不改 DDL 数据格式，回滚不涉及数据迁移；codec 变更对存储字节无写入格式破坏（新列规范仅约束新列）。

### 7.3 工作量粗估（静态推断，未含 PG 环境调试）

| 阶段 | 内容 | 估算 |
| --- | --- | --- |
| 阶段 0 | sqldb 基础包 + 纯函数 codec + 夹具/自测 | 2–3 人日 |
| 批次 1 | 6 个简单 store | 2–3 人日 |
| 批次 2 | 8 个中难度 store | 5–7 人日 |
| 批次 3 | 5 个高难度 store | 4–6 人日 |
| 守卫 + 文档 + 台账 | G-1..G-7、AGENTS/ARCHITECTURE/onboarding/ledger 更新 | 1.5–2 人日 |
| PG 实库验证（待 DSN 环境） | 跑 pg_live、修差异 | 1–2 人日（不确定度高） |
| **合计** | | **17–23 人日** |

---

## 8. 待用户拍板决策点

| # | 决策点 | 选项 | 推荐 |
| --- | --- | --- | --- |
| D1 | 新基础包命名/切法 | a) `foundation/sqldb`（SQL 执行面）；b) `foundation/dialect`（方言包，codec 入内）；c) `foundation/dbadapter`；d) 不建包，只抽纯函数到 `sqltext` | **a) `foundation/sqldb`**：职责单一（标准库连接执行面），与 `sqltext`（纯文本）、`tx`（端口）边界清晰。 |
| D2 | 历史时间列是否一次性收敛为定宽 | a) 本轮只抽 codec、历史列不动；b) 连带 DDL/数据回灌统一布局 | **a)**：无 PG 实库验证，风险高；新列定宽，历史双格式读取。 |
| D3 | 后端 HTTP 纯字节层是否一并下沉 foundation | a) 下沉 `foundation/httpx`（writeJSON/writeError/解码/分页/CSV 写出）；b) 本轮只做 SQL 侧，HTTP 留待下一轮 | **a)**：重复面明确（16 处理器）、纯字节无业务语义；可与 SQL 侧分两 PR，避免耦合。 |
| D4 | advisory lock 是否下沉 | a) 不下沉，保留调用点；b) 抽象通用咨询锁 API | **a)**：PG 专属并发语义，抽象收益低。 |
| D5 | migrations runner 是否并入 sqldb | a) 保持独立；b) 并入 | **a)**：DDL 部署职责与执行面分离（§4.1）。 |
| D6 | 新守卫上线节奏 | a) 一次性全硬红；b) 先提示/债后台账，分批转硬红 | **b)**：避免迁移期误报阻塞；G-1（白名单）与 G-3（禁本地模板）可先硬红，其余分批。 |
| D7 | 前端三控件（Notice/EmptyState/FieldRow）归属 | a) 移 `shared/ui`；b) 留各 feature 副本 | **a)**：形状同构、第三域复用在即；先对齐 5/9 行样式差再合并。 |

---

## 9. 附录

### 9.1 证据索引（按主题）

- 中性端口：`backend/foundation/tx/tx.go:14-45`
- 纯文本方言层：`backend/foundation/sqltext/sqltext.go:17-46,50-63,84-100`
- 跨能力审计回调：`backend/foundation/audit/audit.go:33-35`；`backend/capability/audit/store/store.go:66-74`
- Then 回调端口：`backend/capability/billing/api/deps.go:36,73,85,128,147,150`；`backend/capability/task/api/deps.go:42,68`
- G2 禁令：`backend/scripts/arch/g2_import_graph.go:59-66,75-79,87-90`
- G5 纪律：`backend/scripts/arch/g5_subpackage_discipline.go:339-341,427-437,482-483`
- G7/入口：`backend/scripts/arch/g7_isolated_build.go`；`backend/scripts/arch/check.ps1:16-31`
- 迁移 runner：`backend/migrations/migrations.go:120-127,148-159,180-258`
- 前端 HTTP 基础：`web/src/foundation/http/http.ts:1-90`；结果类型 `web/src/foundation/result/result.ts:6-14`
- 前端重复控件：`web/src/features/{account,admin,affiliate}/ui/controls/`

### 9.2 核查覆盖清单

**已核查 store（19/19）**：audit、affiliate、agentgateway/operations、announcements、assets、billing、channeladmin、generation、identity、logicalmodel、mail、payment、policysettings、task（capability 14）；workbench、project、canvas、drama、critique（modules 5）。

**已核查 HTTP 处理器**：audit、affiliate、announcements、assets、billing、canvas、channeladmin、critique、drama、identity、logicalmodel、mail、payment、policysettings、project、workbench（16 包）；CSV 写出：payment/records、channeladmin/calllogs。

**已核查前端**：`foundation/{http,device,storage,result}`；11 个 capability adapter；`app/adapters` 三个归一工具；`features/{admin,account,affiliate}` controls；`shared/ui` 现有控件清单。

**已读治理文档**：AGENTS.md §2.1/3.1/3.2/4/5/6/7.12/7.13/10；backend/ARCHITECTURE.md；store-adapter-onboarding §1/2/7；declaration-ledger §1/2；8-lane impl README 与 L0 索引。

### 9.3 未覆盖 / 待补核查项

1. 各 store 是否存在自写的唯一约束字符串匹配判定（未逐一点名；统一以 `sqltext.IsUniqueViolation` 为准，迁移批次复核）。
2. `g6_migration_ownership.go` 迁移归属规则细节（本轮未展开；新 sqldb 包不持有 migration，预期不冲突）。
3. 前端 i18n key 重复映射、错误文案映射表（沿用现机制，未逐文件比对）。
4. `infra.OpenDatabase` 驱动归一与 DSN 解析（cmd 侧，本轮未读；接线时复核方言词汇一致性）。
5. PG 实库行为：占位符、布尔绑定、`FOR UPDATE`、advisory lock、`ON CONFLICT`、部分索引——本机无 DSN，全部为静态推断，待 `pg_live` 环境验证。
6. 8-lane 各分域报告（`01..10`）的逐条债务编号与本报告 A2/A3 候选的对应关系，仅以 impl README §5 总表为准，未逐条回溯。

---

## 10. 实施状态（2026-12-19 落地后更新）

> 本节由落地总协调追加，记录实际施工结果、与报告的偏差、提交链与未验证债务；详细总表见 `docs/build/impl/2026-12-19-foundation-sink/README.md`。§1–§9 正文保留为施工前基线。

### 10.1 决策落地（用户采纳全部推荐列）

| 决策 | 落地结果 |
| --- | --- |
| D1 `foundation/sqldb` | 已建 `backend/foundation/sqldb/{sqldb.go,codec.go,sqldb_test.go}`：`Open`、`*DB`/`*Tx`（自动 Rebind，实现 `tx.DB`/`tx.Tx`）、`DialectOf`、`BoolArg/BoolDecode/TimeText/NullableTime/ParseTimeText/EscapeLike/LockRow/TimeAfter/TimeBefore/IsUniqueViolation`；G2 白名单仅 `foundation/sqldb` 可 import `database/sql` |
| D2 只抽 codec、历史时间列不动 | 已落地：assets/project/audit/agentgateway operations 保留定宽 9 位纳秒写 formatter，identity/mail 保留定宽 3 位毫秒写 formatter（均带不变量注释）；读取统一 `sqldb.ParseTimeText`；其余 store 时间走 `sqldb.TimeText/NullableTime` |
| D3 `foundation/httpx` 单独提交 | 已建 `backend/foundation/httpx/{httpx.go,query.go,csv.go,httpx_test.go}` 并单独提交；16 个 surface 分组迁移；保留 writeClassified sentinel 分支、requireAdmin、分页默认/clamp、原始 body 透传、drama 嵌套信封、canvas 5 参错误；channeladmin CSV 补公式注入净化 |
| D4 advisory lock 不下沉 | identity `CreateFirstAdmin`、payment `lockReconciliationDay` 保留调用点，`Atomic` 事务内 + `sqldb.DialectOf(txn)==sqldb.Postgres` 门控 + D4 注释；G5-dialect 注解白名单 |
| D5 migrations runner 独立 | `migrations/` 未动；`sqltext.Rebind` 仅 `foundation/sqldb` 与 `migrations/` 两处合法 |
| D6 守卫先硬红白名单+禁本地模板，其余分批 | 已落地硬红：G2 白名单、`g5SQLOutsideAdapter`（非 store/surface 禁 `database/sql`）、`G5-template`（禁 `WrapSQL/sqlDB/sqlTx`）、`G5-rebind`（禁 store 侧 `sqltext.Rebind`）、`G5-dialect`（禁 store 方言常量比较/裸 `FOR UPDATE`，仅 `//arch:allow-dialect-branch:` 注解白名单）；`g5_like_advisory.go` 为 LIKE 观测（不判红）。G-6 迁移列规范提示未实现（留债） |
| D7 前端移 `shared/ui` | 已落地：`joinUrl` 上收 `web/src/foundation/http`（11 adapter）；`toFiniteNumber` 入新 `web/src/foundation/normalize`（3 处 adapter ports）；`Notice/EmptyState/FieldRow` 上收 `web/src/shared/ui` 并保留 variant/radius 对齐；`StatCard/StatusBadge` 保留 admin；`asString/asBoolean/epoch` 与其他 feature 异构 EmptyState 未上收（留债） |

### 10.2 施工实际与报告偏差 / 新增发现

- `sqldb.LockRow(statement, d)` 最终实现为**只返回后缀**（PG `" FOR UPDATE"`、非 PG `""`），调用方 `stmt + sqldb.LockRow(stmt, d)` 后交句柄；另新增 `sqldb.DialectOf(handle any) Dialect` 供 store 取句柄携带方言（`*DB`/`*Tx`；无方言替身回退 Postgres）。
- `Deps.Dialect` 字段与 `New` 方言校验随阶段 1 直接删除（无需兼容批次）；store 测试夹具统一 `sqldb.Open(db,"sqlite")`、`pg_live` 用 `"postgres"`；assembly 在 `BuildSlice1`/`BuildWorkbench`/`BuildPlatform` 根各打开一个共享句柄。
- **INTEGER 布尔语义列不能套 `BoolArg`**（PG 拒原生 bool 绑定 INTEGER）：canvas `canvas_nodes.deleted`、assets `fast_start/needs_transcode`、announcements `pinned`、mail `enabled` 保留本地 0/1 桥并注释；`BOOLEAN` 列（workbench/billing/payment/channeladmin/logicalmodel/identity 等）走 `sqldb.BoolArg/BoolDecode`。
- LIKE 未转义点全部修复（audit、announcements×2、mail、assets、billing、identity；payment/channeladmin 原已转义改走 `sqldb.EscapeLike` + `ESCAPE '\'`），并补 SQLite 字面 `%`/`_` 断言与 `g5_like_advisory` 观测（当前 0 条）。
- announcements 阶段 0 修复 A2-1：store 6 处 `sql.ErrNoRows` 改译 `api.ErrNotFound`，`announcement.go`/`banner.go` 移除 `database/sql`，`storeErr` 只匹配能力哨兵。
- `billing/store/pg_live_unique_conflict_test.go` 在基线即无法编译（引用 payment 专属 API），已删除并把 PG 唯一冲突覆盖按 payment 真实 API 重建为 `payment/store/pg_live_unique_conflict_test.go`。
- `capability/agentgateway/operations/store` 现仅为 doc-only 接缝壳（无导出符号）；assembly 已不再引用，可后续清理（留债）。
- billing/payment store 各保留一个私有恒等 `func (s *S) sql(statement string) string { return statement }` 以少改 ~60 个调用点（无方言行为，留债）。
- HTTP 纯字节层迁移登记的行为收紧：mail/logicalmodel/channeladmin/drama 原解码不拒尾随数据，现经 `httpx.DecodeJSON` 拒尾随（400）；affiliate/announcements 原 `io.LimitReader` 静默截断超限，现超限报错（仍映射既有 400 信封）；drama 嵌套错误信封与无 charset 的 `application/json` CT 保留未切；payment `decodeDayBody` 落在 `max..max+1` 的 body 行为由 LimitReader 失败改为 MaxBytesReader 超限，错误信封均为 400 `payment.body`。
- 方案守卫编号与仓库既有 G3/G4/G5 撞号，落地规则 ID 改为 `G5-template`/`G5-rebind`/`G5-dialect`（`scripts/arch/g5_dialect_sink.go`）与 `g5_like_advisory.go`；新增 13 个自测夹具（`g5_dialect_sink_test.go`），无 baseline/豁免/t.Skip。

### 10.3 提交链（本轮，基线 `78a181d4b` 之后）

- 阶段 0：`3deec9083` feat(foundation): add sqldb dialect-aware execution face；`9b4d694d9` feat(arch): whitelist sqldb for database/sql and tighten G5 adapter discipline；`73965abae` fix(announcements): store translates not-found, facades drop database/sql；`0f94353df` feat(foundation): expose sqldb.DialectOf handle dialect lookup
- 阶段 2b：`80e83fb4f` refactor(web): shared 收敛 - 上收 joinUrl/toFiniteNumber 与 Notice/EmptyState/FieldRow
- 阶段 1 store 迁移：`e45572799` canvas/workbench；`fa07490a7` identity/task；`24ff1f3eb` project/drama/critique；`ea5fd5fbd` audit/affiliate/agentgateway/generation/policysettings；`13bbe6509` announcements/channeladmin/logicalmodel/mail；`f3696b57f` assets/billing/payment
- 阶段 1b 装配：`5ffc7fba5` refactor(assembly): sqldb 接线
- 阶段 2a HTTP：`df0cd5b57` feat(foundation): httpx；`6fa8c6b56` audit/affiliate/announcements/assets；`ceeffb845` channeladmin/identity/logicalmodel/mail；`1efaeac2f` canvas/critique/drama/project/workbench；`2b52960b4` billing/payment/policysettings
- 阶段 3 守卫：`e39988177` feat(arch): dialect sink guards；文档/台账更新见随后文档提交

### 10.4 验证与未验证债务（如实登记）

- 已通过（本机，无 PG DSN）：`go build ./...`、`go vet ./...`、`go vet -tags pg_live ./...`、`go run ./scripts/arch --quiet`（0 findings，无 baseline/无豁免）、`go test -race -count=1 ./scripts/arch/... ./foundation/...`、`go test -race -count=1 ./assembly/...`（httpx 迁移后复跑 396.3s ok）、`go test -count=1 ./capability/... ./modules/...`（最终全量复查全部 ok）、各包分组 `go test -race -count=1`（19 store 所属全部 capability/modules、httpx、16 surface）；前端 `bun run typecheck`、`i18n:gen`、`i18n:check`、`lint`、全量 `bun test --isolate` 1074 pass、`bun run build`。
- **PG 实库未验证**：`BASHART_TEST_PG_DSN` 未设置；所有 `pg_live` 仅经 `go vet -tags pg_live` 编译确认，PG 路径（原生 bool、`$n` Rebind、`FOR UPDATE`、advisory lock、唯一冲突 SQLSTATE 23505、定宽时间文本字典序）未对真实 PostgreSQL 执行——属必须补验的未验证债务，不得宣称 PG 通过。
- 观察到的既有偶发：`modules/critique/store` 的 `TestSQLite_ReportReplayIgnoresClockAndConcurrentSameID` 在一次全量并行跑中出现过偶发失败、单跑通过（与本轮改动无直接关系，登记为 flake 债，见 impl README 债务表）。
- 其他留债：G-6 迁移列规范提示未实现；`agentgateway/operations/store` 空壳未清理；billing/payment 恒等 `sql()` helper 未内联；前端 `asString/asBoolean/epoch` 与异构 `EmptyState` 未上收；HTTP 行为收紧（尾随/超限）无专门边界测试（除 channeladmin CSV 净化新增测试）。
