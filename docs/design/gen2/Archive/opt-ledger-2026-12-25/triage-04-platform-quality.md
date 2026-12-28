> **归档头**：原路径 `docs/design/gen2/opt-ledger-2026-12-25/triage-04-platform-quality.md`；归档日期 2026-12-28；历史分诊过程稿（只读参照）。
> **现行入口**：[`../README.md`](../README.md)（Archive 现行入口索引）；本台账现行结论入口见 [`../../opt-ledger-2026-12-25/README.md`](../../opt-ledger-2026-12-25/README.md)。
> **说明**：正文原样迁移，判断与证据保留当时口径，不作为现行判据。

# 分诊 04 · 平台质量（2026-12-25）

> 输入：04-platform-quality.md（OPT-P-01…05）。结论四选一：真问题 / 部分成立 / 不成立 / 需裁定；证据为只读实读。

## OPT-P-01 · 可观测性与审计覆盖
- 结论：部分成立
- 依据：关联 id 与错误码两条主干已单点化并被既有机制覆盖——request/trace id 由唯一 HTTP 入口中间件绑定到 ctx（`assembly.RequestMetaHandler`），写线从 `requestmeta.From(ctx)` 取值；审计落账在 `Append/AppendTx` 单点 attachRequestMeta 补齐关联 id（旧 journal 兜底已退役，债务 DEBT-ADMIN-REQID-01 已关闭·已销）；errclass 的 Class→HTTPStatus 映射唯一落在 `errclass.go`，`httpx.ClassifiedCode` 只做纯兜底，错误卫生由 G8-error-hygiene 守卫。**限定条件**：台账所指「写操作是否都落事件/审计」的全仓覆盖面没有清点清单或守卫——实读 eventbus Publish 仅 logicalmodel/canvas 等少数写面引用，审计 Recorder 消费方集中在 identity/billing/assets/announcements/channeladmin/affiliate/policysettings/project/workbench/task/payment 等面，其余写面是否应落审计/事件未逐项核对；这是观测级缺口，不是已触发的正确性缺陷。
- 证据：`backend/cmd/server/main.go:284`；`backend/capability/audit/module.go:40`、`backend/capability/audit/module.go:47`、`backend/capability/audit/module.go:58`；`backend/foundation/requestmeta/requestmeta.go:46`、`backend/foundation/requestmeta/requestmeta.go:51`；`backend/foundation/errclass/errclass.go:51`、`backend/foundation/errclass/errclass.go:124`；`backend/foundation/httpx/httpx.go:90`；`backend/scripts/arch/rule.go:87`；`docs/design/gen2/admin-rulings-2026-12-24.md:340`（DEBT-ADMIN-REQID-01 已关闭）；只读命令 `Get-ChildItem -Recurse -Include *.go backend\capability,backend\modules | Where-Object { $_.Name -notmatch '_test\.go$' } | Select-String -Pattern 'eventbus|Publish\(' | Group-Object Path`（命中 12 个生产文件）
- 影响面：identity、billing、assets、announcements、channeladmin、affiliate、policysettings、project、workbench、task、payment 等审计消费面；canvas/drama 等其余写面的事件/审计归属待清点
- 建议归属：audit / observability 能力包 + arch 守卫观察面
- 优先级：P2

## OPT-P-02 · 资源边界
- 结论：部分成立
- 依据：台账担心的三类高危项实读基本有界——①分页列表带 LIMIT 且页长有 clamp：project 列表 `limit` 钳到 `MaxPageSize` 后 `LIMIT ?`，task 列表先校验 `page_size ∈ [1, MaxTaskPageSize]` 再 `LIMIT ? OFFSET ?`；②请求体读写经 `httpx.DecodeJSON` + `http.MaxBytesReader` 设 maxBytes，36 个 surface/http 生产 handler 的 JSON 解码均走带上限的 `decodeJSON`/`DecodeJSON`；③热点行锁为刻意保留的方言特例：identity/payment 的 `pg_advisory_xact_lock` 与 FOR UPDATE 路径带 `//arch:allow-dialect-branch: D4` 注解，归 G5-dialect 白名单。**残余**：N+1 查询（循环内查库）与维护/admin 全表扫描（如 channeladmin/model_channels 全表、worker 回收扫描）没有静态清点，也没有 LIMIT/N+1 专项守卫；抽样未发现失控的用户侧大列表。
- 证据：`backend/modules/project/store/store.go:277`、`backend/modules/project/store/store.go:295`；`backend/capability/task/store/store.go:900`、`backend/capability/task/store/store.go:950`；`backend/foundation/httpx/httpx.go:66`；`backend/capability/identity/store/store.go:167`；`backend/capability/payment/store/store.go:458`；`backend/scripts/arch/rule.go:70`（G5-dialect）、`backend/scripts/arch/rule.go:77`（G5-SQL-SINK）、`backend/scripts/arch/rule.go:86`（G6-sql-owner）
- 影响面：各域 `store/` 查询语句与 `surface/http` 请求/响应体；worker/maintenance 与 admin 后台扫描路径
- 建议归属：store 层 + arch 守卫观察面
- 优先级：P2

## OPT-P-03 · 测试可信度
- 结论：部分成立
- 依据：可信度主干由既有机制覆盖——23 个 `api/contracttest/` 目录钉住消费方契约；pg_live 用例由 `//go:build pg_live` 标签门控，缺 `BASHART_TEST_PG_DSN` 时 `t.Fatal` 明确失败、不静默跳过（SQLite 套件才是常态闸门）；`t.Skip` 被测试卫生守卫禁止（跳过的不变量须登记债务）；G7 隔离逐包构建 + `-race`；bool/time/锁/占位符方言下沉 `foundation/sqldb`/`sqltext`，G5-dialect 族守卫。**残余**：fake store 与真库行为一致性未逐接口抽样度量；pg_live 仅在显式 tag + DSN 下运行，未统计用例数与通过率；contracttest 覆盖到的接口方法数未做清单化核对。
- 证据：只读命令 `(Get-ChildItem -Recurse -Directory -Filter contracttest backend).Count`（23）；`backend/capability/assets/store/pg_live_assets_test.go:1`、`backend/capability/assets/store/pg_live_assets_test.go:49`；`backend/scripts/arch/rule.go:88`（G7 isolated-build）、`backend/scripts/arch/rule.go:70`（G5-dialect）；`backend/scripts/arch/g5_observe_advisory.go` 同族测试卫生守卫 `detailTestSkip`
- 影响面：各 capability/modules 的 store 夹具、contracttest、pg_live 用例；G7 隔离构建目标集
- 建议归属：各域测试面 + G7 隔离构建/守卫面
- 优先级：P2

## OPT-P-04 · 死面与过度抽象
- 结论：不成立
- 依据：G1 对 api/符号数、接口数、子包符号/方法/接口数一律只发 `arch: observe` 不判红（40/12/10/3/1 是观测阈值而非准入硬门）；G5-OBS 通道也只报候选面、永不产生 Finding。台账自身已注明「Go 引用边未补全前，零引用不可作判据」——单实现接口/零引用 api 导出的判定依赖引用图可信基线（归 01 簇），当前基线未补齐前不能据此判死面；仓库不存在 unused-export 专项守卫属于当前设计取舍，而非应补未补的硬缺口。
- 证据：`backend/scripts/arch/rule.go:61`（G1 export counts advisory）；`backend/scripts/arch/g1_export_surface.go:48`、`backend/scripts/arch/g1_export_surface.go:67`（observe 非 Finding）；`backend/scripts/arch/g5_observe_advisory.go:54`、`backend/scripts/arch/g5_observe_advisory.go:69`（G5-OBS 只报不拦）
- 影响面：—
- 建议归属：—
- 优先级：—

## OPT-P-05 · 生命周期、启动顺序与文档态漂移
- 结论：部分成立
- 依据：启动/迁移顺序与关停主干连贯——配置与密钥校验先于 DB，`applyMigrations` 在 `BuildPlatform` 之前；HTTP 先 `server.Shutdown`（`ShutdownTimeout` 有界），再 `stopMaintenance`（独立有界等待），DB/Redis defer 收尾。**实读缺口**：`graph.Worker.Run` 与 `graph.RunAdditionalWorkers` 以 detached goroutine 启动（main 未持有句柄），`Platform` 侧没有 Wait/Stop/Join 方法，main 关停流程只等待 maintenance，未 join 这两个 worker 即进入 DB/Redis defer 关闭；worker 内部 `wg.Wait` 只在 `Run` 返回后才生效，信号取消后在途任务可能被提前切断。**文档态**：规则清单以 `rule.go:rules()` 注册表为唯一真源、`--list-rules` 派生，AGENTS.md 已声明文中 id 仅作证据指针、不维护第二份清单；前端 G21/G37/G40/G41/G43/G44/G47 均在 `web/scripts/guard.mjs` 登记，未发现后端指针 id 落在注册表之外；残留仅为指针行号未做机器校验。**修正：原记「assembly fan-out 128 个后端包」→ 实读 backend 下含生产 .go 的目录 345 个、assembly 生产 .go 文件 65 个，128 这个口径无法按静态目录命令复现。**
- 证据：`backend/cmd/server/main.go:89`、`backend/cmd/server/main.go:242`、`backend/cmd/server/main.go:276`、`backend/cmd/server/main.go:277`、`backend/cmd/server/main.go:315`、`backend/cmd/server/main.go:322`；`backend/assembly/platform.go:255`（仅 RunAdditionalWorkers，无 Wait/Stop）；`backend/scripts/arch/rule.go:59`、`backend/scripts/arch/rule.go:144`；`web/scripts/guard.mjs:214`、`web/scripts/guard.mjs:224`；只读命令 `(Get-ChildItem -Recurse -Directory backend | Where-Object { Get-ChildItem $_.FullName -Filter *.go -File | Where-Object { $_.Name -notmatch '_test\.go$' } }).Count`（345）；`(Get-ChildItem -Recurse -Filter *.go backend\assembly | Where-Object { $_.Name -notmatch '_test\.go$' }).Count`（65）
- 影响面：`cmd/server` 进程壳、`assembly` 装配根、Workbench/Canvas/Drama 三个 worker 与 maintenance runtime
- 建议归属：cmd/server 装配根 + assembly
- 优先级：P2
