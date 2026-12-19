# 基础层抽取 + PostgreSQL/SQLite 方言下沉 · 落地总表（2026-12-19）

> 依据：`docs/build/recon/2026-12-19-foundation-dialect-sink-research.md`（D1–D7 全部采纳推荐列）。
> 范围：阶段 0 `foundation/sqldb` 与守卫白名单；阶段 1 全部 19 个 store 迁到 sqldb + assembly 统一接线 + LIKE 转义/CSV 净化/ErrNoRows 缺陷修复；阶段 2 `foundation/httpx` 收口 HTTP 纯字节层（D3）、前端 shared 收敛（D7）；阶段 3 守卫硬红（G5-template/G5-rebind/G5-dialect + LIKE 观测）、文档/台账/研究报告状态更新与验收。
> 基线：`78a181d4b`（分支 `feat/admin-settings-gap-integration`）。本机 `BASHART_TEST_PG_DSN` 未设置：**PG 实库路径未验证，仅 `go vet -tags pg_live` 编译确认**。

## 1. 决策落地总览

| # | 决策 | 落地 | 证据/位置 |
| --- | --- | --- | --- |
| D1 | `foundation/sqldb` 执行面 + codec | 已落地；G2 白名单仅 `foundation/sqldb` 可 import `database/sql` | `backend/foundation/sqldb/{sqldb.go,codec.go,sqldb_test.go}`；`scripts/arch/g2_import_graph.go`；提交 `3deec9083`/`0f94353df`/`9b4d694d9` |
| D2 | 只抽 codec，历史时间列布局不动 | 已落地：定宽写 formatter 保留并注释（assets/project/audit/agentgateway operations 9 位纳秒；identity/mail 3 位毫秒），读统一 `sqldb.ParseTimeText`；其余走 `TimeText/NullableTime` | 各 store `store.go` / `internal/query`；`foundation/sqldb/codec.go` |
| D3 | `foundation/httpx` 单独提交 | 已落地并单独提交；16 surface 迁移；channeladmin CSV 补净化 | `backend/foundation/httpx/*`（`df0cd5b57`）；surface 迁移提交 `6fa8c6b56`/`ceeffb845`/`1efaeac2f`/`2b52960b4` |
| D4 | advisory lock 不下沉 | identity/payment 两处调用点保留，事务内 + `sqldb.DialectOf(txn)==sqldb.Postgres` 门控 + D4 注释；G5-dialect 注解白名单 | `capability/identity/store/store.go:120-129`；`capability/payment/store/store.go:454-463` |
| D5 | migrations runner 独立 | `migrations/` 未改；`sqltext.Rebind` 仅 `foundation/sqldb` 与 `migrations/` 合法 | `migrations/migrations.go:136,138`；`G5-rebind` |
| D6 | 守卫先硬红白名单+禁本地模板，其余分批 | 硬红：G2 白名单、`g5SQLOutsideAdapter`、`G5-template`、`G5-rebind`、`G5-dialect`；LIKE 观测（不判红）；G-6 未实现留债 | `backend/scripts/arch/{g2_import_graph.go,g5_subpackage_discipline.go,g5_dialect_sink.go,g5_like_advisory.go,g5_dialect_sink_test.go}`（`9b4d694d9`/`e39988177`） |
| D7 | 前端三控件移 `shared/ui` | 已落地：`joinUrl`、`toFiniteNumber`、`Notice/EmptyState/FieldRow` 上收；`StatCard/StatusBadge` 留 admin | `web/src/foundation/http`、`web/src/foundation/normalize`、`web/src/shared/ui`（`80e83fb4f`） |

## 2. 每模块总表（改动 / 提交 / 测试证据 / 遗留 / 未验证）

| 模块 | 改动 | 提交 | 测试证据（本机） | 遗留 / 未验证 |
| --- | --- | --- | --- | --- |
| foundation/sqldb（阶段 0） | 新增 `sqldb.go`/`codec.go`/`sqldb_test.go`：`Open`/`*DB`/`*Tx`（自动 Rebind）/`Atomic`/`DialectOf` + Bool/Time/NullableTime/ParseTimeText/EscapeLike/LockRow/TimeAfter/TimeBefore/IsUniqueViolation；`LockRow` 只返回后缀 | `3deec9083`、`0f94353df` | `go test -race -count=1 ./foundation/...` ok；`sqldb` 含 SQLite 内存库冒烟与 codec 双方言用例 | PG 实库未验证（原生 bool/timestamptz 强转/FOR UPDATE/23505） |
| arch 守卫（阶段 0/3） | G2 白名单 `foundation/sqldb`；G5 `g5SQLOutsideAdapter`；新增 `G5-template`/`G5-rebind`/`G5-dialect` + `g5_like_advisory` 观测；13 个自测夹具；3 处合法方言分支加 `//arch:allow-dialect-branch:` 注解 | `9b4d694d9`、`e39988177` | `go test -race -count=1 ./scripts/arch/...` ok；`go run ./scripts/arch --quiet` → `arch: OK (0 findings, no baseline, no exemptions)`；LIKE 观测 0 条 | G-6 迁移列规范提示未实现（advisory 债）；G5-dialect 仅静态抓方言常量比较与裸 `FOR UPDATE`（不穷举手写 0/1/时间串分派）；LIKE 观测为文件级启发式 |
| announcements 缺陷修（阶段 0） | store 6 处 `sql.ErrNoRows` → `api.ErrNotFound`；`announcement.go`/`banner.go` 去 `database/sql`；`storeErr` 只匹配能力哨兵；新增 `TestSQLite_MissingRowReturnsNotFound` | `73965abae` | `go test -count=1 ./capability/announcements/...` ok（阶段 1 重新迁移后仍绿） | 门面分类语义保持；`MarkRead` upsert 零影响分支 SQLite 下仍不触发（既有行为） |
| audit | store 去本地适配器/Rebind/dialect，接 sqldb；时间保留定宽 9 位纳秒写 formatter、读 `ParseTimeText`；修 `metadata_json LIKE` 转义；surface 切 WriteJSON/WriteError/ClassifiedCode/DecodeJSON，保留 writeClassified sentinel 分支与专属文案 | `ea5fd5fbd`、`6fa8c6b56` | `go build/vet/vet -tags pg_live` 与 `go test -race -count=1 ./capability/audit/...` ok（store 45.7s，surface 1.2s） | PG 未验证；仅 `pg_live` 编译 |
| affiliate | store 去本地模板/别名/Rebind，时间走 `TimeText/ParseTimeText`；surface 切 WriteJSON/WriteError/DecodeJSON/ParsePageParams，分页范围校验（1..MaxPageSize）留调用点，classify 回显分支保留；新增尾随/畸形体测试 | `ea5fd5fbd`、`6fa8c6b56` | `go test -race -count=1 ./capability/affiliate/...` ok（store 9.6s） | PG 未验证；超限由静默截断改为 400 拒绝（行为收紧登记） |
| agentgateway/operations | store 去本地模板/Rebind/dialect，时间保留定宽 9 位写 formatter；`operations.go` 去 `Dialect` 开关改传 sqldb 句柄；`operations/store` 成 doc-only 接缝壳 | `ea5fd5fbd` | `go test -race -count=1 ./capability/agentgateway/...` ok（operations/store 18.4s） | `operations/store` 空壳可清理（债）；PG 未验证 |
| generation | store 去本地模板/别名/Rebind，时间走 sqldb；删 Rebind 专属单测；无 bool/LIKE 差异 | `ea5fd5fbd` | `go test -race -count=1 ./capability/generation/...` ok（store 4.5s） | PG 未验证 |
| policysettings | store 去本地模板/别名/Rebind，时间走 sqldb，保留 `sqltext.Placeholders` 纯片段；surface 只切 WriteJSON/WriteError，原始 body 透传与非负校验保留 | `ea5fd5fbd`、`2b52960b4` | `go test -race -count=1 ./capability/policysettings/...` ok（store 60.8s，surface 2.3s） | PG 未验证 |
| canvas（module） | store 去本地模板/Rebind/dialect；`directory.go` 直传句柄；`deleted` 为 INTEGER 列保留 int 0/1；surface decodeJSON→DecodeJSON、writeJSON→WriteJSON；5 参 `writeError` 与 reason/subcode/conflicts 保留；测试夹具改 sqldb.Open | `e45572799`、`1efaeac2f` | `go test -race -count=1 ./modules/canvas/...` ok（store 54.7s，surface 14.7s） | PG 未验证（deleted INTEGER 路径仅静态编译+SQLite）；5 参错误信封未上收（域内线格式） |
| workbench（module） | store 去本地模板/Rebind/bool/time helper；`enabled` BOOLEAN 列走 BoolArg/BoolDecode；时间走 TimeText/ParseTimeText；surface decode→DecodeJSON、写出→httpx；writeClassified 码表保留 | `e45572799`、`1efaeac2f` | `go test -race -count=1 ./modules/workbench/...` ok（store 11.1s，surface 2.4s） | PG 未验证；limit/offset 显式 400 校验保留 |
| project（module） | store 去本地模板/Rebind/dialect；行锁双路径 `stmt+sqldb.LockRow`（PG）/no-op UPDATE（SQLite）带注解；时间保留定宽 9 位纳秒写 formatter、读 ParseTimeText；surface decode→DecodeJSON（optional EOF 分支保留）、写出→httpx，writeClassified 消息策略保留 | `24ff1f3eb`、`1efaeac2f` | `go test -race -count=1 ./modules/project/...` ok（store 225–302s，surface 4.6–6.5s） | PG 未验证；定宽时间布局保留原因见注释 |
| drama（module） | store 去本地模板/Rebind/别名；时间走 sqldb TimeText/ParseTimeText；surface `decodeBody`→DecodeJSON（超限映射 413），嵌套 `{"error":{...}}` 信封与无 charset CT 保留未切 | `24ff1f3eb`、`1efaeac2f` | `go test -race -count=1 ./modules/drama/...` ok（store 13.2s，surface 31–41s） | PG 未验证；尾随数据由宽容改为拒绝（400，登记）；drama 线格式差异保留 |
| critique（module） | store 去本地模板/Rebind/别名；时间走 sqldb；surface 严格 decode→DecodeJSON、decodeOptional 宽容分支保留、写出→httpx，sentinel 表保留 | `24ff1f3eb`、`1efaeac2f` | `go test -race -count=1 ./modules/critique/...` ok（store 22.5s，surface 4.8–6.5s） | PG 未验证；`TestSQLite_ReportReplayIgnoresClockAndConcurrentSameID` 曾在一次全量并行跑中偶发失败、单跑通过（既有 flake 债） |
| channeladmin | store 去本地模板/Rebind/别名，BOOLEAN 列走 BoolArg/BoolDecode，calllog LIKE 走 EscapeLike+`ESCAPE '\'`；surface 写出/解码→httpx（IsTooLarge→413 映射），`parseIntParam` 非负规则留调用点；**`calllogs` CSV 改 `httpx.RenderCSV` 补公式注入净化** + `TestCallLogCSVExportSanitizesFormulaFields` | `13bbe6509`、`ceeffb845` | `go test -race -count=1 ./capability/channeladmin/...` ok（surface 1.1–2.5s，store 18.5s） | PG 未验证；CSV 行上限沿用无限（`RenderCSV(rows,0)`）；尾随拒绝收紧（400） |
| identity | store 去本地模板/Rebind/别名；bool 多态→sqldb BoolArg/BoolDecode；时间保留定宽 3 位毫秒写 formatter、读 ParseTimeText；`CreateFirstAdmin` advisory lock 保留（D4 注解）；修 admin LIKE 转义；surface decode→DecodeJSON 保留 `api.ErrInvalid` 包装，classifiedStatus/Message 表保留；`register_flow_test` 改 sqldb.Open | `fa07490a7`、`ceeffb845` | `go test -race -count=1 ./capability/identity/...` ok（store 57–69s，surface 81–99s）；`go vet -tags pg_live` ok（含 unique_conflict pg_live 用例） | PG 未验证 |
| logicalmodel | store 去本地模板/Rebind/别名，BOOLEAN 列走 BoolArg/BoolDecode，nullableTS 走 `NullableTime/ParseTimeText`；surface 写出→httpx、解码→DecodeJSON（413 映射），writeResultStatus 保留 | `13bbe6509`、`ceeffb845` | `go test -race -count=1 ./capability/logicalmodel/...` ok（store 12.9s，surface 1.1–2.3s） | PG 未验证；尾随拒绝收紧（400） |
| mail | store 去本地模板/Rebind/别名，时间保留定宽 3 位毫秒写 formatter、读 ParseTimeText，修 logWhere LIKE 转义；`enabled` INTEGER 保留 0/1 桥；surface 解码→DecodeJSON（16KiB 上限映射 413）、ParseIntDefault、写出→httpx，默认 500 分类策略保留 | `13bbe6509`、`ceeffb845` | `go test -race -count=1 ./capability/mail/...` ok（store 12.4s，surface 1.1–2.4s） | PG 未验证；尾随拒绝收紧（400） |
| assets | store 去本地模板/Rebind/dialect；时间定宽 9 位纳秒写 formatter 保留、`ParseTimestamp` 委托 `ParseTimeText`；`FOR UPDATE`→`stmt+LockRow`（2 处）；修 adminResourceWhere LIKE；INTEGER 布尔列 `fast_start/needs_transcode` 保留 0/1 桥；surface 写出→httpx、decodeJSON/decodeOptionalJSON→DecodeJSON（可选 EOF 保留）、parseAdminPagination 默认/clamp 留调用点，sentinel 表保留 | `f3696b57f`、`6fa8c6b56` | `go test -race -count=1 ./capability/assets/...` ok（store 159–169s，surface 1.1s） | PG 未验证；超限改为 400 拒绝（收紧登记） |
| billing | store 去本地模板/Rebind/dialect；LockRow→sqldb 后缀拼接；BOOLEAN 列 BoolArg、时间 TimeText/ParseTimeText；修 ordersWhere LIKE 转义；付款锁读/订单锁读保留；surface 写出/解码→httpx，writeClassified、requireAdmin、limit/offset 语义保留；`pg_live_unique_conflict_test.go` 游离坏文件删除（重建到 payment） | `f3696b57f`、`2b52960b4` | `go test -race -count=1 ./capability/billing/...` ok（store 213–261s，surface 2.9s） | PG 未验证；保留恒等 `s.sql()` helper（债）；空码错误体行为保持原 `errclass.Code` |
| payment | store 去本地模板/Rebind/dialect；LockRow 5 处改后缀拼接（含 notifications）；advisory lock 保留（D4 注解）；BOOLEAN 列 BoolArg；时间 TimeText/ParseTimeText；`EscapeLike` 上收；`records`/`checkout` 两份 renderCSV/csvField 上收 `httpx.RenderCSV/SanitizeCSVField`，WriteCSV 改 httpx；`decodeDayBody`→DecodeJSON 映射既有 400 文案；`notify` 原始 body 透传与 requireAdmin 保留；重建 `payment/store/pg_live_unique_conflict_test.go` | `f3696b57f`、`2b52960b4` | `go test -race -count=1 ./capability/payment/...` ok（store 61.8s，checkout/records 1.18s，surface 1.15s）；`go vet -tags pg_live` ok | PG 未验证；恒等 `s.sql()` helper（债）；`decodeDayBody` 边界路径行为微调（仍 400 `payment.body`） |
| task | store 去本地模板/Rebind/dialect；`timeAfter/timeBefore`→`sqldb.TimeAfter/TimeBefore`；`FOR UPDATE`→`stmt+LockRow`；时间走 TimeText/ParseTimeText；删 `control_dialect_test.go`（只测旧 helper）；事务回调 `Then/InsertSubmitted` 中性端口保持 | `fa07490a7` | `go test -race -count=1 ./capability/task/...` ok（store 87.3s） | PG 未验证 |
| assembly | 7 个生产文件 + 15 个测试文件：`BuildSlice1`/`BuildWorkbench`/`BuildPlatform` 根各 `sqldb.Open` 一次并共享句柄；删除 40 处 `WrapSQL`、39 处 `Dialect:`、20 处 `store.Dialect(...)`、21 处常量引用、1 处 `operations.Dialect`；补 `notifyGateway.Query` 缺失 fake 方法 | `5ffc7fba5` | `go build ./...`、`go vet ./...`、`go vet -tags pg_live ./...`、`go run ./scripts/arch --quiet` 均绿；`go test -race -count=1 ./assembly/...` ok（399.1s，无 race/FAIL） | PG pg_live 用例未实跑（无 DSN） |
| foundation/httpx（阶段 2a） | 新增 `httpx.go`（WriteJSON/WriteError/DecodeJSON/IsTooLarge/ClassifiedCode）、`query.go`（ParseIntDefault/ParsePageParams）、`csv.go`（SanitizeCSVField/RenderCSV/WriteCSV）、`httpx_test.go`（16 用例） | `df0cd5b57` | `go test -race -count=1 ./foundation/httpx/...` ok（2.05s）；`go build ./...`、`go run ./scripts/arch --quiet` ok | 行为收紧登记；`classifiedCode` 空码 fallback 差异留调用点保留原值 |
| HTTP surfaces（16 包，阶段 2a） | audit/affiliate/announcements/assets；billing/payment/policysettings；channeladmin/identity/logicalmodel/mail；canvas/critique/drama/project/workbench 迁到 httpx（详见上表各行） | `6fa8c6b56`、`2b52960b4`、`ceeffb845`、`1efaeac2f` | 各组 `go build`/`go vet` + `go test -race -count=1` 对应 capability/modules 全 ok；surface/http 组后复跑均 ok | 线格式差异（drama/canvas）保留；尾随/超限收紧无专门测试（除新增尾随/CSV 用例）；未做跨端线格式比对 |
| web 前端（阶段 2b） | `joinUrl` 上收 `foundation/http`（11 adapter + 门面/测试）；新增 `foundation/normalize`（`toFiniteNumber`，3 处 adapter ports）；`Notice/EmptyState/FieldRow` 上收 `shared/ui`（radius/variant 对齐 5/9 行差异；删除 8 个 feature 副本；25 个消费方改 import）；保留 `StatCard/StatusBadge/SettingsCard` | `80e83fb4f`（55 文件） | `bun run typecheck` 0 错误；`bun run i18n:gen`/`i18n:check` 2500 keys ok；`bun run lint` 872 文件通过；`bun test --isolate` 全量 1074 pass / 0 fail（182 文件）；`bun run build` 1.35s | `asString`/`asBoolean`/`epoch` 未上收（单处复用，留债）；shortplay/tasks/ecommerce/skills/canvas 异构 EmptyState 保留本地；`web/dist` 未提交 |
| 文档/台账（阶段 3） | 更新 `AGENTS.md §3.2`、`backend/ARCHITECTURE.md`（G2/G5 口径、Store 适配器归属与模板、HTTP surface 段、真实数据库约定、双库要求）、`docs/design/gen2/store-adapter-onboarding-2026-12-16.md`（2026-12-19 裁决变更版）、研究报告 §10 实施状态、本 README 台账；`foundation/tx` 注释更新 | 随文档提交（见 `git log`） | 文档审阅；`go run ./scripts/arch --quiet` 0 findings | 无 |

## 3. 债务台账（遗留 / 未验证 / 退出条件）

| ID | 债务 | 类型 | 证据/位置 | 退出条件 |
| --- | --- | --- | --- | --- |
| DEBT-PG-SINK-01 | **PG 实库未验证**：原生 bool 绑定、`$n` Rebind、`FOR UPDATE`、advisory lock、唯一冲突 23505、定宽时间文本字典序、`timestamptz` 强转、`julianday` 比较 | 未验证（高） | 本机 `BASHART_TEST_PG_DSN` 未设置；`pg_live` 仅 `go vet` 编译 | 在有 DSN 环境跑 `pg_live` 全套（identity/payment/policysettings/project/drama/critique/canvas/audit/assets/billing/assembly…）+ 记录 PG 版本、测试名与输出后关闭 |
| DEBT-ARCH-01 | G-6 迁移布尔/时间列规范提示（advisory）未实现 | 守卫覆盖 | 报告 §5.2 G-6 | 在 `scripts/arch` 增加非失败观测扫描 migration 列名/类型并出报告 |
| DEBT-ARCH-02 | G5-dialect 只抓方言常量比较与裸 `FOR UPDATE`，手写 0/1/时间串分派不可机械穷举；LIKE 观测为文件级启发式 | 守卫边界 | `g5_dialect_sink.go`、`g5_like_advisory.go` | 评审关注；后续按需扩充 AST 规则并补夹具 |
| DEBT-STORE-01 | billing/payment 各留恒等 `func (s *S) sql(statement string) string { return statement }`（无方言行为） | 代码整洁 | `capability/{billing,payment}/store/store.go` | 内联调用点并删除该 helper（~60 处） |
| DEBT-STORE-02 | `capability/agentgateway/operations/store` 为空 doc-only 接缝壳 | 代码整洁 | `capability/agentgateway/operations/store/store.go` | 确认无引用后删除包或恢复真实职责 |
| DEBT-HTTP-01 | HTTP 解码收紧（尾随拒绝、超限拒绝）仅部分包补边界断言；drama/canvas 域内信封差异保留 | 测试覆盖/线格式 | 各 `surface/http` | 为 mail/logicalmodel/channeladmin/drama/affiliate/announcements 补尾随/超限用例；跨端线格式评审确认 |
| DEBT-WEB-01 | `asString`/`asBoolean`/`epoch` 未上收；shortplay/tasks/ecommerce/skills/canvas 异构 EmptyState 保留本地 | 局部重复 | `web/src/app/adapters/*`、各 feature controls | 出现第二处真实复用时再入 `foundation/normalize` / `shared/ui` 并补测试 |
| DEBT-FLAKE-01 | `modules/critique/store.TestSQLite_ReportReplayIgnoresClockAndConcurrentSameID` 曾在全量并行跑中偶发失败，单跑通过 | 测试稳定性 | `modules/critique/store/store_sqlite_test.go` | 复现并消除时序/并发不确定性（固定时钟/连接池调度） |
| DEBT-HTTP-CSV-01 | `httpx.SanitizeCSVField` 公式前缀集合沿用旧实现 `= + - @`（未含 `%` 等），首字节索引对多字节首字符与 rune 语义有偏差 | 规则忠实移植 | `foundation/httpx/csv.go` | 安全评审确认是否扩充前缀集并按 rune 语义修正 |

## 4. 验收命令与最终复跑结果（文档提交前于 HEAD `6aa6b9f8b` 复跑）

| 命令（`backend/`） | 最终结果 |
| --- | --- |
| `go build ./...` | exit 0 |
| `go vet ./...` | exit 0 |
| `go vet -tags pg_live ./...` | exit 0（仅编译确认，不执行 PG 用例） |
| `go run ./scripts/arch --quiet` | `arch: OK (0 findings, no baseline, no exemptions)`，exit 0（仅存量 advisory 观测） |
| `go test -race -count=1 ./scripts/arch/... ./foundation/...` | 全部 ok（arch 1.2s、httpx 1.2s、sqldb 1.2s、tx/sqltext 等 15 包） |
| `go test -race -count=1 ./assembly/...`（httpx 迁移后复跑） | `ok bashart/backend/assembly 396.347s`；`ok bashart/backend/assembly/contracttest 1.115s`，无 race/FAIL |
| `go test -count=1 ./capability/... ./modules/...`（最终全量复查） | 全部 ok（无 FAIL；各 store/surface/子包全绿） |
| `git diff --check` | 干净（仅剩 3 个 web 测试文件既有 LF/CRLF 工作区提示，非本轮内容改动、未提交） |

前端（`web/`，由阶段 2b 交付记录，本轮未再改动）：`bun run typecheck` 0 错误；`bun run i18n:gen`/`i18n:check` 2500 keys 一致；`bun run lint` 872 文件通过；`bun test --isolate` 全量 1074 pass / 0 fail（182 文件）；`bun run build` 1.35s 成功。

> 说明：`go test ./...` 不作为唯一证据；PG 未验证项不得以 SQLite 结果替代。`web/dist/`、`.codegraph/` 为未跟踪产物，未纳入提交。本轮新增提交链共 19 个（含文档提交 `6aa6b9f8b`），基线 `78a181d4b`。