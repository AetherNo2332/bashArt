# 粗台账 04 · 平台质量（2026-12-25）

> 范围：可观测性与审计覆盖、资源边界、测试可信度、死面与过度抽象、生命周期与启动顺序、文档态漂移六簇的平台质量粗记账。
> 口径：粗记账；每条 ≤5 行（1 行标题 + 4 行字段）；状态一律 `待分诊`；不含修复方案。

## OPT-P-01 · 可观测性与审计覆盖
- 现象：写操作是否都落事件/审计、request id 是否贯穿请求到日志与审计、`errclass` → HTTP 状态码/错误码映射是否唯一，覆盖面待测。
- 线索：`backend/capability/audit/`（journal/store/surface/http）、`backend/capability/observability/`、`backend/foundation/requestmeta/`、`backend/foundation/httpx/httpx.go:90` `ClassifiedCode`（`errclass.Code`）；守卫 G5-AUDIT-VOCAB（审计词表引用 `foundation/audit` 常量）；审计词表等既有债务见既有台账：`docs/design/gen2/admin-rulings-2026-12-24.md` §7 债务表。
- 候选扫描方式：按写操作面（surface/http + 回写/worker 落账路径）清点事件发布与审计落账点；核对 request id 中间件 → 日志/审计/事件透传；核对 HTTP 错误码映射只经 `errclass` 分类哨兵一处派生。
- 状态：部分成立
- 分诊：部分成立 — 关联 id/错误码主干已单点化并有守卫（REQID-01 已销、G8-error-hygiene），但写面审计/事件覆盖面未逐项清点（详见 [triage-04-platform-quality.md#OPT-P-01](../Archive/opt-ledger-2026-12-25/triage-04-platform-quality.md#OPT-P-01)）

## OPT-P-02 · 资源边界
- 现象：查询是否缺 LIMIT/分页、是否存在 N+1 查询、热点行锁、超大 payload 读写，实际命中待测。
- 线索：`backend/**/store/` 查询语句与 `surface/http` 请求/响应体；方言与锁下沉在 `foundation/sqldb` / `foundation/sqltext`；守卫 G5-SQL-SINK（SQL 字面量只住 `store/`）、G6-sql-owner（表归属）；未跑全仓扫描，命中数待测。
- 候选扫描方式：静态清点 store 查询是否带 LIMIT/分页与批量加载；按循环内查库、行锁语句（`FOR UPDATE` / advisory lock）、单请求体/响应体体积上限做图查询与统计候选。
- 状态：部分成立
- 分诊：部分成立 — 分页 LIMIT/页长 clamp、请求体上限、D4 行锁注解实读有界；N+1 与后台全表扫描无静态清点（详见 [triage-04-platform-quality.md#OPT-P-02](../Archive/opt-ledger-2026-12-25/triage-04-platform-quality.md#OPT-P-02)）

## OPT-P-03 · 测试可信度
- 现象：fake 与真 store 覆盖面、SQLite/PG 方言分叉、`pglive` 用例依赖外部 DSN 是否可跑、测试是否锁定真实语义，待测。
- 线索：`backend/modules/*/api/contracttest/` 与各 store 测试（fake Store / sqlite 夹具）、`backend/**/pg_live_*_test.go`（需外部 PG DSN）；方言下沉 `foundation/sqldb`，守卫 G5-dialect / G5-dialect-string / G5-dialect-rawn；G7 隔离构建 + race 测试（`--isolated`）；未实测用例数与通过率，待测。
- 候选扫描方式：按包清点 contracttest/fake 覆盖的接口方法；比对 sqlite 与 pg_live 用例形状分叉；核对 pglive 用例在缺 DSN 时的跳过/告警行为；fake 与真库行为一致性抽样核对。
- 状态：部分成立
- 分诊：部分成立 — contracttest/pg_live 标签门/t.Skip 禁令/G7 race 机制已覆盖；fake-真库一致性与覆盖率未度量（详见 [triage-04-platform-quality.md#OPT-P-03](../Archive/opt-ledger-2026-12-25/triage-04-platform-quality.md#OPT-P-03)）

## OPT-P-04 · 死面与过度抽象
- 现象：单实现接口、零引用的 `api/` 导出是否堆积；注意 Go 引用边未补全前，「零引用」不可作判据（呼应 01 台账的图可信基线）。
- 线索：`backend/**/api/` 导出符号；守卫 G1（api 种类白名单 + 门面纯度 + 唯一 New，符号计数仅 observe）、G3（deps 端口仅组合根引用）；引用边可信度以 01 台账登记的图可信基线为准，本条只记候选面，不据此判红。
- 候选扫描方式：在引用图可信基线之上，做单实现接口与零引用 api 导出的候选清单；先核对图数据完整性（生成命令/陈旧检查），再谈死面判定。
- 状态：不成立
- 分诊：不成立 — G1 符号计数仅 observe 不判红，零引用判定依赖 01 簇图可信基线，当前不可作判据（详见 [triage-04-platform-quality.md#OPT-P-04](../Archive/opt-ledger-2026-12-25/triage-04-platform-quality.md#OPT-P-04)）

## OPT-P-05 · 生命周期、启动顺序与文档态漂移
- 现象：assembly fan-out 的后端包规模、worker 启停与 graceful shutdown、迁移顺序，以及 `AGENTS.md` rule id 指针与注册表是否漂移，待测。
- 线索：`backend/cmd/server/main.go`（`signal.NotifyContext`、`applyMigrations`、`graph.Worker.Run` / `RunAdditionalWorkers`、`server.Shutdown` 与 `ShutdownTimeout`）、`backend/assembly/`；规则注册表唯一真源 `backend/scripts/arch/rule.go:59` `rules()`，清单以 `go run ./scripts/arch --list-rules` 为准；AGENTS.md 中 rule id 指针仅作证据指针；assembly fan-out 包数按任务方口径记 128，实测待测。
- 候选扫描方式：清点启动/关停顺序（迁移 → 装配 → worker → HTTP → 关停收尾）与 worker 生命周期绑定；比对 AGENTS.md 指针 id 与注册表 `rules()` 条目，登记漂移项；不跑全仓长命令。
- 状态：部分成立
- 分诊：部分成立 — 启动/迁移/关停主干连贯有界；worker goroutine 未 join 即关 DB/Redis；规则注册表唯一真源、指针未发现漂移（含数字修正：128 → 345 目录/65 文件）（详见 [triage-04-platform-quality.md#OPT-P-05](../Archive/opt-ledger-2026-12-25/triage-04-platform-quality.md#OPT-P-05)）
