# backend/ 施工约定（Slice 1 · 第二轮复审后口径）

本文件是 `capability/*` 与 `foundation/*` 的实现契约。**代码不合规时守卫会直接非零退出**，没有 baseline、没有 ignore 列表、没有 t.Skip。

```text
backend/
├── go.mod                       module bashart/backend（go 1.26；pgx/v5 + modernc.org/sqlite + x/crypto）
├── cmd/server/                  main.go + infra/（config / database / redis RESP / localfs / drivers）
├── assembly/                    唯一组合根；slice1.go + slice1_wiring_test.go
├── capability/<pkg>/
│   ├── api/                     contract.go / deps.go / errors.go / contracttest/（禁导出函数）
│   ├── facade.go                仅别名 + 常量（零分支、零命名结构体字段）
│   ├── module.go                唯一 `func New(deps api.Deps) (*Module, error)`
│   ├── <sub>/                   平铺不变量子包：**只有 `<sub>.go` 可导出类型/函数/接口**
│   │   ├── <sub>.go             唯一门面：New + 本不变量的操作集（种类白名单硬判；符号/方法/interface 数量仅 advisory 观测）
│   │   ├── <sub>_test.go        必须有（守卫强制）
│   │   ├── ports.go 等          只允许导出 const / Err sentinel
│   │   └── internal/            算法与内脏；禁 database/sql、禁起 HTTP server
│   ├── store/                   SQL 适配（Deps.DB tx.DB，由 assembly 注入 foundation/sqldb 句柄）+ 真实 SQLite 实库测试
│   └── surface/http/            对外投影（可 import net/http、可 log；纯字节层走 foundation/httpx）
├── foundation/                  纯类型/协议/执行面：tx、sqltext、sqldb、httpx、errclass、identity、outbound…
├── migrations/                  migrations.go（embed + Apply）+ 00001..00005 + ownership.txt
└── scripts/arch/                G1–G8 守卫 + 自测 + check.ps1/check.sh + dag.txt
```

> 上面的 `capability/<pkg>/` 形状与 `<sub>` 约束**只对能力包生效**（`modules/<域>/` 的对应形状与放行清单见「八条守卫」段的分层口径）。

## 一键验证

```powershell
cd backend
pwsh -File .\scripts\arch\check.ps1                       # 守卫 + 自测 + G7 逐包 build/test -race
go run ./scripts/arch --scope capability/x                 # 只报本包
go run ./scripts/arch --list-rules                         # 打印注册表里的规则行（派生自 rules()）后退出
go test -race -count=1 ./...                               # 全量（含真实 SQLite 迁移与 store 实库测试）
```

> **G7 只在 `--isolated` 下真实执行（2026-12-22 登记；同日改判为显式 SKIPPED 呈现）**：隔离构建要**逐包起 `go build` + `go test -race`**，静态扫描做不了，所以进程内那半边**恒返回 `nil` 是设计如此**（`backend/scripts/arch/g7_isolated_build.go:24` 的 `g7IsolatedBuildReport`），真正执行在 `backend/scripts/arch/main.go:73-92` 的 `--isolated` 分支。**真缺陷在呈现**：过去扫描表把 G7 印成 `0`，读起来像「跑过且通过」。**现口径**：未传 `--isolated` 时印 `SKIPPED (--isolated runs it)`（`backend/scripts/arch/rule.go:107` 的 `ruleStatus`），传了才印真实计数，且**目标数按 `--scope` 过滤后再打印**（`backend/scripts/arch/main.go:80`）。**推荐入口**：`pwsh -File .\scripts\arch\check.ps1`（默认带 `--isolated`）或显式 `go run ./scripts/arch --isolated`；只跑默认入口时，G7 一律按「未执行」解读。
>
> **规则清单从注册表派生（2026-12-22 新增 `--list-rules`）**：`go run ./scripts/arch --list-rules` 打印注册表里的规则行后退出（flag 在 `backend/scripts/arch/main.go:24`，渲染在 `backend/scripts/arch/rule.go:120` 的 `listRulesLines`——逐条取自 `rules()`，**没有写任何 id 清单**），与注册表**逐 id 比对一致**。

> **【旧·病灶】流水线缺失（2026-12-22 登记）**：仓库内**没有 `.github/` 目录，也没有任何 CI workflow**（实测 `.github/**` 零命中）。因此各处**声明陈旧检查目前只能靠人跑**：canvas 节点声明生成物（`backend/modules/canvas/node/declgen_test.go:137` `TestDeclarationArtifactCurrent`）、provider 协议合同镜像（`backend/capability/provider/contract_mirror_test.go:15` `TestProviderContractMirrorsProtocolAPI`）、Agent 工具 schema（`backend/scripts/export-agent-tool-schema/main_test.go:13` `TestCommittedToolSchemaIsCurrent`）、后台配置对象注册表（`web/src/features/admin/model/configs/registry.ts`，含支付渠道配置对象，配套 `registry.test.ts`）、i18n 注册表（`web/scripts/gen-i18n.test.ts` 走 `scripts/gen-i18n.mjs --check`）、前端守卫自测（`web/scripts/guard.test.ts`）——**检查本身都在，逐字节检查也都在**，缺的只是**自动触发它们的流水线**。这是**流水线欠账**、不是检查欠账。

## 八条守卫（第二轮复审后已收紧；G8 禁轮询 2026-12-17 追加）

> **分层口径（2026-12-16 导出预算口径统一；三处文档一致）**：判据分**性质**与**数量**两类，**不再按 capability/modules 分档决定数字是否判红**。
> - **性质白名单硬判据分两张清单（2026-12-22 按实现口径拆分）**——
>   - **对所有域（capability 与 modules）一致生效**：`api/` 种类白名单（接口/DTO/常量/错误分类；ORM 不外泄）、不变量子包**必须存在**唯一门面文件 `<sub>.go`、域根 `facade.go` 零分支/零状态、禁 init/`SetXxx` 后置注入、IO 隔离、测试无 t.Skip、目录黑名单、声明单一真源、禁裸事务令牌。
>   - **capability 专属硬判（`modules/` 放行）**：`api/` 禁导出函数、不变量子包**门面外禁导出**、**恰好一个 `New(deps)`** 与 `New(Deps)` 形状、**门面零兄弟 import**、`api/deps.go` 端口仅组合根引用、域根包级 `var` 只允许 `Err*`。放行证据：`g1_export_surface.go:89` / `:127` / `:145`、`g4_no_global_state.go:50`、`g3_deps_refs.go:53`、`g5_subpackage_discipline.go:214`。
> - **数量阈值（`40/12/10/3/1` 导出计数、G4 `≥5` 函数字段袋）对所有域一律降级为 `arch: observe` 观测**（advisory / 评审触发线），**不再是能力包的准入硬门**：超线只报告，评审需解释"涉及几条不变量 / 几条能力轴"，**不判红**。常量保留为"观测参考值"。
> - 仅在**能力包专属的形式/端口/事务约束**上对 modules 放行：`api/` 允许导出纯函数、`api/deps.go` 端口可由本域子包引用、子包门面允许兄弟依赖、**子包门面外允许导出（每轴一文件）**、**不强制恰好一个 `New(deps)`（业务子包可无构造器）**、域内声明表与自定义错误哨兵可置于包级、经注入 Store 端口的 `Commit(ctx, tx)` 不算裸事务令牌。
>
> 判据依据见根 `AGENTS.md §2.1`「按性质判，不按数字判」与 `docs/design/gen2/domain-package-discipline-2026-12-14.md`。G2 依赖方向、G6 schema owner、G7 独立构建对所有域一致。

| 守卫 | 判定（性质白名单对所有域硬性；数量阈值对所有域一律 `arch: observe`、不判红） |
| --- | --- |
| G1 `export-surface` | `api/`：**种类白名单硬判**（接口/DTO/常量/错误分类；**禁导出函数〔contracttest 除外〕，capability 专属**〔`g1_export_surface.go:89`；`modules/` 的 `api/` 可导出纯函数 / reason 读取器〕、禁 GORM/repository）；导出数量（参考值 ≤40 符号 / ≤12 interface）仅 advisory 观测。**不变量子包：统计根目录全部非测试 .go 文件**——硬判**存在**唯一 `<sub>.go` 门面（所有域）；**capability 专属**：非 `<sub>.go` 只允许导出 const 与 `Err*`〔`g1_export_surface.go:127`；`modules/` 放行，一个子包可按能力轴拆多个导出文件〕、`New` 恰好一个〔`g1_export_surface.go:145`〕、`module.go` 只允许一个 `New`（硬判）；**数量（参考值 ≤10 符号 / ≤3 导出方法 / ≤1 interface）仅 advisory 观测** |
| G2 `import-graph` | 跨域只能 `→ 对方/api`（含 `api/ → 对方 api/` 契约边：`api/` 可 import 另一域的 `api/` 子树，消费端口直接引用提供方 `api` DTO，AGENTS §3.3/§5；仍禁 `api/` import 另一域非 `api/` 实现包、本域非 `api/`、`capability/` 的 `api/` 不 import `modules/`）；`capability/` 不 import `modules/`；不得 import `assembly/`、`cmd/`；`foundation/` 只 import 标准库/foundation（禁 gorm/redis；**`database/sql` 仅白名单 `foundation/sqldb`**，其余 foundation 包仍禁）；`cmd/` 只 import `assembly/`、`foundation/`、`migrations/`（启动时执行迁移）、自身；`assembly/` 不 import `cmd/`；**禁 dot import**；`migrations/` 作为 schema 资产允许被引用 |
| G3 `deps-refs` | `api/deps.go` 接口只能被 `assembly/`、本域 `module.go`、本域 `api/**` 引用；子包可声明自己的窄端口接口，但其签名引用提供方 `api` DTO 或 `type X = 提供方api.X` 别名，**不另声明同形类型**（X13）。**（capability 专属）**「端口仅组合根可引用」这条硬判**只对 `capability/` 生效**〔`g3_deps_refs.go:53` 的 `strict := strings.HasPrefix(domain, "capability/")`〕；`modules/` 的本域子包（read / write / view）可直接消费本域已声明端口 |
| G4 `no-global-state` | 禁 `init`；包级 `var` 只允许 `Err* = errors.New(...)`（modules 另见分层口径）；禁 `sync.Once/OnceFunc/OnceValue/OnceValues`、`context.WithValue` 传依赖、`SetXxx` 后置注入、`With*/Inject*/Register*` 构造钩子（surface/store 除外）——以上性质硬判；函数袋（≥5 个函数字段，含命名 func 类型）为数量近似，**仅 advisory 观测、不判红**；**`New` 必须 `func New(deps Deps) (T, error)`（capability 专属**〔`g4_no_global_state.go:50` 的 `strict` 闸门〕**）**；子包/`module.go` 禁第二个 `New*` 构造器（capability 专属） |
| G5 `subpackage-discipline` | 目录黑名单（递归任意深度，`g5_subpackage_discipline.go:149` 的 `g5BlacklistDirs`）；**前端口径见根 `AGENTS.md §6`「目录黑名单（前端）」行**——前端是同一份 8 名声明、分 `root` / `any` 两档作用域；**锚点 = 真实域根 / 包根**【已裁决·A】（实现提交 `da8a38987`）：`features/<x>/` + `capabilities/<x>/` + 显式登记的 `app/auth-scene/`，域根集合**声明驱动**（每个一级目录各算一个域根，不硬编码名字清单）；架构自身登记的分层位置（`shared/` / `services/` / `lib/` / `foundation/` / `i18n/` / `styles/` / `app/` 含 `app/adapters/` / `capabilities/`）**不按目录名判红**；**新增硬门**：`web/src/` 下一级目录须属于已登记的分层清单（清单外即红；`web/src/contracts/` 须**显式登记为【待裁定】层**——**显式声明，不是 baseline 豁免**）；**零业务代码迁移、零 import 改写**；`facade.go` 零分支/零命名字段；`<sub>.go` 零兄弟 import（**capability 专属**〔`g5_subpackage_discipline.go:214`〕，`modules/` 放行，子包门面可按 DAG 组合兄弟）；**结构体字段（含嵌入、`[]T`/`map[K]V`/`*T`/泛型）禁兄弟具名类型，覆盖 `internal/`**；`internal/` 只允许 标准库 + `foundation/` + `migrations/` + 本域 `api/` + 自身子树（同域门面边必须在 `scripts/arch/dag.txt` 登记），**禁 `database/sql`**，**禁 `net/http`（含仅用类型的写法）**：出口只经注入的 `Fetch` 中性端口；**事务令牌链式检测**（`t.deps.DB.Begin()` 也拦）；非 store/surface 禁 `log.`/`fmt.Print*`；`capability/`,`modules/` 禁 `os.Getenv`/`os.ReadFile`/`flag.`/`viper.`；**每个 capability 不变量子包必须有 `<sub>_test.go`**（**capability 专属**〔`g5_subpackage_discipline.go:94` 的 `!isCapability` 闸门〕；`modules/` 侧**不强制**，测试要求见根 `AGENTS.md §10`「测试是交付的一部分」）；子包测试（含 `internal/`）禁 `database/sql`、`net/http(/*)`、`httptest`、`net`、`t.Skip/Skipf/SkipNow`。**SQL 方言下沉守卫（2026-12-19，`g5_dialect_sink.go`）**：capability/modules 生产文件（含 `*/store/**`）除 `*/surface/**` 外禁 `database/sql`（`g5SQLOutsideAdapter`；store 过渡豁免已于 2026-12-21 收紧，全部 store 改用 `foundation/sqldb` 的 `NullString`/`NullFloat64`/`ErrNoRows` 封装）；`G5-template` 禁在 `foundation/sqldb` 之外声明 `WrapSQL`/`sqlDB`/`sqlTx`；`G5-rebind` 禁 capability/modules 生产文件调用 `sqltext.Rebind`（仅 `foundation/sqldb` 与 `migrations/` 可用）；`G5-dialect` 禁 `*/store/**` 与 `sqldb/sqltext.Postgres/SQLite` 常量比较或 SQL 字面量裸写 `FOR UPDATE`（`sqldb.DialectOf` 传参合法；白名单仅带 `//arch:allow-dialect-branch: <reason>` 注解的分支：identity/payment 的 D4 advisory lock 与 project 行锁双路径）；另有 `g5_like_advisory.go` 的 LIKE 未转义 advisory 观测（不判红）。**换皮/单一真源守卫（2026-12-20，`g5_reskin.go` + `g5_unique_sink.go`）**：`G5-dialect-string` 禁 store 内手打 `"postgres"`/`"sqlite"` 字符串字面量比较（同 `//arch:allow-dialect-branch:` 白名单）；`G5-dialect-rawn` 禁生产 SQL 字面量裸写 `$n`（SQL 样字面量 + `$<digits>`，同样注解可豁免）；`G5-rebind-reskin` 禁 `foundation/sqltext` 之外任何文件复刻 `'$'` + `strconv.Itoa/FormatInt` 的 rebind 形状（改名副本也拦）；`G5-unique-sink` 固定唯一冲突判定单一 owner 为 `foundation/sqltext`，`foundation/sqldb.IsUniqueViolation` 只能是到它的纯委托，其余域禁 `SQLState()`/`"23505"`/`2067`/`1555` 驱动码判定。**子包文件级性质判定（2026-12-22，`g5_subpackage_props.go`）**：`G5-IO-ROSTER`（`rule.go:75`）——IO 能力名册是**硬接线**：`internal/` 直接 import 名册上的能力即红，**DAG 登记不能授权 IO 能力**（登记进 `dag.txt` 也不豁免；名册本体 `g5_subpackage_discipline.go:36`，判定 `g5_subpackage_props.go:39`/`:50`/`:65`）；`G5-SUB-HTTP`（`rule.go:76`）——不变量子包根不得 import `net/http`，**唯一豁免是传输中立的 `http.SameSite*` 值引用**，按该文件实际选择器判定、不按路径或文件名猜（`g5_subpackage_props.go:86`/`:113`）；`G5-SQL-SINK`（`rule.go:77`）——生产 `.go` 的 **SQL 语句字面量只住 `store/`**，不变量层经 `Deps` 收值（豁免 `store/`、`surface/`、`migrations/`、生成器目录与测试文件；`g5_subpackage_props.go:159`/`:181`）；`G5-GEN-MARK`（`rule.go:78`）——文件名像生成物（`generated.go` / `*_gen.go` / `zz_generated*.go`）却没有 `// Code generated … DO NOT EDIT.` 标记即红（标记正则 `g5_subpackage_props.go:204`，判定 `:218`）。**已知缺口（登记为待补，不是已覆盖）**：SQL 语句常量住在 `store/`、但**引用与执行仍留在不变量层**这一形态**尚未被覆盖**——`backend/capability/agentgateway/operations/operations.go:116` 直接引用 `backend/capability/agentgateway/operations/store/store.go:16` 的语句常量（`:22` / `:28` 同理）；现有 `G5-SQL-SINK` 只管**语句字面量落在哪**，不管**不变量层引用语句常量**。**门面纯度的现状（不得误读覆盖面）**：纯度判定**当前只对文件名为 `facade.go` 的域根门面生效**（`g5_subpackage_discipline.go:63` 的 `sf.Name == "facade.go"`，判定体 `:176`）；**不变量子包 `<sub>.go` 的纯度走 observe 通道，尚未硬判**（见「已登记的取舍」第 9 条）。**同域邻接表唯一真源**：唯一真源是 `scripts/arch/dag.txt`，包内不得另建等价邻接表；**已落地（提交 `538cf6c85`）**——该表现登记 25 条同域边（`identity` 与 `billing` 各 1 条 + `canvas` 23 条），表头作用域已从「`internal/` code」扩到「`internal/` 代码域 + 子包根域」（`backend/scripts/arch/dag.txt:4-8`），**子包根→兄弟的边已被硬判**；canvas 域内那份**平行邻接表已整块删除**，域内守卫改为读**同一份**仓库级登记表（`backend/modules/canvas/internal/archguard/archguard_test.go:35`），**缺失即 fail-closed 判红、坏行也判红**；**一个表三个消费者**（仓库级 G5 硬判 / 仓库级 observe / canvas 域内守卫）。**语义收紧**：旧白名单预授权但未被使用的 `read → node` 不再预授权。**代价（如实登记）**：域内守卫依赖仓库级数据文件 `scripts/arch/dag.txt`，整目录单独外协时须把登记表一并带走，否则守卫 fail-closed 判红 |
| G6 `migration-ownership` | `NNNNN_<capability|domain>.sql` → `capability/x` 或 `modules/x` 必须存在；表必须在 `migrations/ownership.txt` 登记且 owner 一致；正则在整文件上匹配 `references` / `foreign key`（跨行也能抓） |
| G7 `isolated-build` | 逐个 `foundation/*`、`capability/*`、`modules/*` 独立 `go build` + `go test -race`；**只在 `--isolated` 下真跑**，默认扫描表印 `SKIPPED (--isolated runs it)` 而非 `0`（`backend/scripts/arch/rule.go:107`） |
| G8 `no-polling` | `capability/`、`modules/` 非测试文件禁 `time.NewTicker` / `time.Tick` / `time.After` / `time.NewTimer` / `time.AfterFunc` 定时轮询循环——进度/状态变化经 `eventbus` 发布/订阅（SSE 推送），不靠定时拉取；唯一 roster：`capability/generation/polling/`（上游 provider 状态轮询机，见 `docs/greenfield/04-slice2-w1bc-spec.md §1.4`）。`foundation/`（`foundation/clock` 原语）、`assembly/`（进程级维护调度）、`migrations/`、`*_test.go`（测试超时）不在范围内 |

## G1–G8 之外的同族硬判（2026-12-22 登记；2026-12-23 追加 policysettings / runtime_policy 三条，同日再追加跨包消费索引一条）

「八条守卫」表列的是 **G1–G8 八个主规则**；注册表里还有**同族硬判**——它们**已实现、命中即红**，此前**零文档记载**（agent 按本文施工会撞红却查不到依据）。**id 与判据的唯一真源是 `backend/scripts/arch/rule.go:59` 的 `rules()`**；下表**只按行为描述**（让施工者知道自己会撞什么），**本文不维护第二份 id 清单**——规则增删只改注册表：

| 行为（判据） | 触发面 | 落点 |
| --- | --- | --- |
| **出站 URL 校验必须走 `foundation/outbound`**：手写 `url.Parse` 并取 `.Scheme` / `.User` / `.Hostname()` 做校验的函数即红（`surface/http` 除外——它解析的是**入站**请求 URL，不是出站目标） | capability / modules 生产代码 | 注册表条目 `rule.go:63`；实现 `backend/scripts/arch/g2_import_graph.go:201`（`g2Outbound`） |
| **脱敏词表只有一份**：`regexp.Compile` / `regexp.MustCompile` 的**字面量**里不得自带第二份凭据词表（应走 `foundation/redact`） | capability / modules 生产代码 | 注册表条目 `rule.go:64`；实现 `backend/scripts/arch/g2_import_graph.go:411`（`g2Redact`） |
| **域生产代码的 SQL 只许命名本域拥有的表**：SQL 里出现的表名必须登记在 `migrations/ownership.txt` 且 owner 与该域一致 | capability / modules 生产代码 | 注册表条目 `rule.go:83`；实现 `backend/scripts/arch/g6_migration_ownership.go:213`（`g6SQLOwner`） |
| **错误卫生**：禁对 `*.Error()` 做字符串匹配、禁直接 `err ==/!= Err*` 判哨兵；调 `errclass.Code` 的域（capability 与 modules 的 surface 一视同仁），其 `api/errors.go` 的 `Err*` 哨兵必须由 `errclass.*` 构造（裸 `errors.New` 会让 `errclass.Code` 返回空串） | capability / modules 生产代码 | 注册表条目 `rule.go:84`；实现 `backend/scripts/arch/g8_error_hygiene.go:34`（`g8ErrorHygiene`） |
| **policysettings 消费方契约冻结**（hard · 存量冻结）：`capability/policysettings/api` 只允许导出通用 KV / 持久化端口 / key 目录词汇（`Deps` / `Store` / `Values` / `Snapshot` / `CredentialCodec` / `KeySpec` / `Setting` / `KeyDescriptor` 与常量 `MaxSnapshotKeys`，`g5_policysettings.go:46-60`）；其它导出类型/常量未登记在 `scripts/arch/guard-ledger.txt` 的 `policysettings-consumer-legacy` 节即红；与其它 `capability/*/api` / `modules/*/api` 同名导出类型直接红并点名冲突包（`g5_policysettings.go:145-147`） | `capability/policysettings/api` 导出面 | 注册表条目 `rule.go:79`；实现 `backend/scripts/arch/g5_policysettings.go:126`（`g5PSAPIFreeze`）；冻结台账 `backend/scripts/arch/guard-ledger.txt` 的 `policysettings-consumer-legacy` 节（`type` / `const` 逐条注 owner / batch）；夹具 `backend/scripts/arch/g5_subpackage_props_test.go:160` |
| **自定义策略 key 单一真源**（hard · 存量冻结）：`assembly/**` 里每个 `KeySpec{Key: ...}` 的 key 必须解析为某 `capability/*/api` 或 `modules/*/api` 中**唯一一个**导出的 `Key*` / `SettingKey*` 字符串常量；policysettings 外来内置键（`Owner` 非 policysettings）、存量自定义 key、`assembly/**` 的 `storage.system` / `storage.setting.*` 字面量只允许台账存量；`capability/**` / `modules/**` 生产代码（policysettings 自身除外）禁裸字符串读写已知策略 key（`g5_policysettings.go:243-282`） | `assembly/**` 的 `KeySpec`、policysettings `builtinKeySpecs`、`capability/**` / `modules/**` 生产代码 | 注册表条目 `rule.go:80`；实现 `backend/scripts/arch/g5_policysettings.go:243`（`g5PSKeySource`，字面量扫描 `:578` / `:612`）；冻结台账 `backend/scripts/arch/guard-ledger.txt` 的 `policysettings-key-legacy` 节（`builtin` / `custom` / `literal`）；夹具 `backend/scripts/arch/g5_subpackage_props_test.go:192` |
| **`runtime_policy` 引用冻结不增长**（hard · 存量冻结，退场中）：非 `scripts/` 包的生产 `.go`（测试文件不在扫描面）出现含 `RuntimePolicy` 的标识符或含 `runtime_policy` 的字符串字面量即红，除非文件已登记 allowlist；`runtime_policy` 按 OD-2026-12-23-13 退场，先迁后删、不得新增引用 | `capability/**`、`modules/**`、`assembly/**` 等非 `scripts/` 包的生产文件 | 注册表条目 `rule.go:81`；实现 `backend/scripts/arch/g5_policysettings.go:646`（`g5PSRuntimeFreeze`）；冻结 allowlist `backend/scripts/arch/guard-ledger.txt` 的 `runtime-policy-allowlist` 节（4 个文件：`assembly/workbench.go`、`capability/policysettings/api/contract.go`、`capability/policysettings/module.go`、`capability/policysettings/policy/policy.go`）；夹具 `backend/scripts/arch/g5_subpackage_props_test.go:228` |
| **策略 key 的跨包消费关系冻结**（hard · 存量冻结，台账双向校验）：由于 key 只能由属主 `api/` 常量引用（见上一条），`(key, 消费域)` 边可从 AST 计算——消费包对属主 `api/` 包的 selector 引用即一条边；算出的边未登记在台账即红（新增跨包消费必须显式改台账，即一次 review 门），台账里有但已无代码引用的行同样红（不得留死账）。属主自消费不算跨包关系、`_test.go` 不在扫描面、`scripts/` 包豁免 | `capability/**`、`modules/**`、`assembly/**`、`cmd/**` 的生产文件的 selector 引用 | 注册表条目 `rule.go:82`；实现 `backend/scripts/arch/g5_policysettings.go:753`（`g5PSConsumerIndex`）；冻结台账 `backend/scripts/arch/guard-ledger.txt` 的 `policysettings-consumers` 节（`<key> <consumer-domain>` 逐条）；夹具 `backend/scripts/arch/g5_subpackage_props_test.go:255` |

| **跨 api 包 wire DTO 同形镜像**（X13 ①）：仅限 capability/modules 的 `api/` 包生产文件（排除 `deps.go`、`contracttest`、类型别名声明 `type X = ...`）；带至少一个显式 `json` tag 的导出 struct（wire DTO）若在另一个 `api/` 包声明了完全相同的导出字段集合（字段名+类型，≥5 字段），每个参与声明各记一条 Finding。同一事实只保留一个 owner 声明，其余包用 `type X = ownerapi.X` 别名直引；零 tag 的 struct 属 seam 候选，不在此硬判，走 `contract-shape-advisory` observe | capability / modules `api/` 导出 wire DTO | 注册表条目（`rule.go` 的 `rules()`）；实现 `backend/scripts/arch/contract_shape_advisory.go`（`g5DuplicateWireShape`）；夹具 `backend/scripts/arch/contract_shape_advisory_test.go` |

> 上述规则（其中 2026-12-23 追加的三条提交 `c26d158fa`，消费索引一条同日随后追加）与 G1–G8 走**同一条注册表**、同一套元测试夹具纪律（新增硬判规则缺「写错即红、删掉即绿」夹具即元测试红，见下节）。**它们不是可选检查**：命中即红，退出码非零。

> **G2 已覆盖 policysettings 跨能力 import，不重复设规则**：`capability/policysettings` 引用其它能力包只能走 → 对方 `api/`（跨域边判定 `backend/scripts/arch/g2_import_graph.go:139-145`；注册表条目 `rule.go:62`）。上述四条只冻结 policysettings 导出契约、策略 key 来源、`runtime_policy` 引用与跨包消费索引，均为 hard · 存量冻结规则，台账只减不增。

## 元测试纪律（2026-12-22）

**新增硬判规则必须自带「写错即红、删掉即绿」夹具，违反即元测试红。**

- **后端**：注册在 `backend/scripts/arch/rule.go:59` 的 `rules()` 里、且**不在** `backend/scripts/arch/rule.go:95` 的 `preSubpackageRuleIDs` 白名单里的硬判规则，**必须**有夹具；否则 `backend/scripts/arch/g5_subpackage_props_test.go:272` 的 `TestHardRules_EveryHardRuleHasFixture` 失败。该测试同时反向检查「有夹具但没注册的规则 id」，防止注册表与实现漂移。
- **前端**：规则清单从 `web/scripts/guard.mjs` 的 `HARD_RULES` / `ADVISORY_RULES`（**唯一真源**）派生（`--list-rules` 输出 JSON）；`web/scripts/guard.test.ts` 的元测试要求**每条硬判规则都有夹具或用例覆盖**，并反向检查夹具报出的规则 id 必须已登记。
- **规则清单只从注册表派生**——文档、注释与测试里都不许手写第二份规则 id 清单（那会立刻变成第二份真源并漂移）。守卫的 `report()` / `observe()` 遇到未登记的 id 会在收尾时报出来。

## 消费包-能力包对齐（advisory 守卫，2026-12-17）

口径见根 `AGENTS.md §3.3` 与 `docs/design/gen2/consumer-capability-alignment-2026-12-17.md`：消费端优先对齐能力包公开契约（能力包是供多个消费包共同使用的高层基座），能力不够就扩展能力包自己的 `api/` 合同与实现；能力包 DTO 留在各自 `api/`，**不下沉 `foundation/`**（`foundation/` 只收业务中立纯值 / 底层公共契约；identity 词汇、以及更底层被多消费方共用的 generation 侧共享契约才是候选）。能零适配器直注就不写翻译 / 投影 / 缓存接线层（判例：canvas ↔ identity，`foundation/identity` + `assembly/canvas.go` 编译期断言）。跨能力同形形状按 X13 四类判定处置（同一事实→owner 别名 / 业务中立纯值→`foundation` 单源 / 语义不同→换语义名另立 + 仅 `assembly` 语义映射 / 读面子集→边界派生），禁止新造同形副本（AGENTS §3.3）。`generation` 不直接与 canvas 相连：后期 canvas 只经 `task` 提交生成任务，`generation` 更底层；模型目录、能力规格与默认值事实来自 `logicalmodel`。`scripts/arch` 在 G1–G8 之外额外运行**不判红**的对齐提示（`align_advisory.go`）：扫描每个 `modules/<d>/api/deps.go` 的导出端口接口，与 `capability/<x>` 根包 `Module` 的导出方法集、`capability/<x>/api/contract.go` 的导出合同接口比对方法名与参数 / 返回个数。

- 命中能力包 `Module`：输出 `arch: observe: capability alignment: …`，提示直接注入并在 `assembly/` 加 `var _ <consumerapi>.<Port> = (*<capability>.Module)(nil)` 编译期断言；已有断言则标注 `compile-time assertion present`。
- 命中能力包 `api/` 合同接口（形状同形）：提示消费端对齐该能力包契约——DTO 留在能力包 `api/`、能力不足先扩能力包合同与实现、`assembly/` 只做别名直传与语义 / 错误映射（不做同形字段搬运；X13）；**不再提示将 DTO 下沉 foundation**。
- 该检查**永不产生 Finding、不改变退出码**；它是方法提示，不是准入闸门。实际判红仍是 G1–G8 的性质守卫。

## codegraph 调研 advisory 守卫（2026-12-21）

`scripts/arch` 在 G1–G8 之外额外运行三条**不判红**的观测守卫（`idem_hash_advisory.go`、`object_key_advisory.go`、`path_traversal_advisory.go`），输出统一为 `arch: observe: <advisory-id>: ...`，**永不 append Finding、不改退出码**：

| advisory | 扫描范围 | 观测内容 | 评审方向 / 为何不硬判 |
| --- | --- | --- | --- |
| `idem-hash-advisory` | capability/modules 生产代码（`foundation/id` 自身豁免） | 裸 `crypto/sha256.Sum256`/`New` 出现在 key / fingerprint / idempotency 语境 | 是否收敛到 `foundation/id.HashHex`（长度前缀、单一真源）；PKCE challenge、session id、ETag、HMAC 输入等域私有语义与 assembly 内容寻址派生是合法用法，硬判会误伤，故仅提示 |
| `object-key-advisory` | capability/modules 生产代码（assembly 不在范围） | 自拼 object key / 手建签名 URL（字符串含 `X-Amz`/`signature=`/`presign` 等，或路径式 key 片段） | 是否走 `capability/assets` 面；assembly 自拼 key 是合法 content-addressable 派生，故仅提示 |
| `path-traversal-advisory` | capability/modules + `cmd/server/infra`（`cmd/server/infra/objectkey.go` 单一 helper 豁免） | 手写 `strings.Contains(key, "..")`、`seg == ".."` 等穿越校验 | 是否统一到 `cmd/server/infra` 的 `validateObjectKey` 单一 helper，防二次实现语义漂移；helper 文件自身豁免 |

三条均配自测夹具（`advisory_guards_test.go`）：命中点必须能被 `arch: observe:` 观测到，豁免点必须静默；`TestAdvisories_NeverProduceFindings` 断言三条同时命中时硬判仍为 0 findings、退出码不变。

**contract-shape advisory（2026-12-25 登记，2026-12-27 X13 改分类降噪）**：`scripts/arch` 额外运行一条不判红的观测（`contract_shape_advisory.go`），只扫 capability/modules 的 `api/` 生产文件（排除 `deps.go` 与 `contracttest`；类型别名声明不参与形状比较）：① wire DTO（带显式 `json` tag 的导出 struct）里缺显式 `json` tag 的导出字段报缺口提示；② 零 `json` tag 的导出 struct 视为 seam 候选——文档注释带 `// seam: <owner> / <原因>` 的静默，零 tag 无标注的报「未标注 seam 候选 (unannotated seam candidate)」observe；③ api DTO 的原始 JSON 文本字段（`*JSON string`）与 `big.Int` 字段提示不变；④ 跨 `api/` 包**同名不同形**的导出类型（struct / interface，非别名，X13 本轮实测 30 组，3 对镜像改别名后 28 组）只报 observe（`same-name api type ...`，X13 四类判定后续清理，本轮不判红）。同形 wire DTO 的硬判见上文「G1–G8 之外的同族硬判」表；夹具见 `advisory_guards_test.go` 与 `contract_shape_advisory_test.go`。

## Store 适配器归属与模板（2026-12-19 收口：`foundation/sqldb`）

- **唯一方言感知执行面是 `foundation/sqldb`**：`sqldb.Open(conn *sql.DB, dialect string) (*DB, error)` 冻结方言（空串默认 postgres，未知方言 `ErrUnknownDialect`）；`*DB` 实现 `tx.DB`、`*Tx` 实现 `tx.Tx`，`Exec/Query` 内部自动做一次 `sqltext.Rebind`，调用方只写 `?`；`Atomic(ctx, func(tx tx.Tx) error)` 回调收到携带方言的事务句柄。纯函数 codec：`BoolArg`/`BoolDecode`、`TimeText`/`NullableTime`/`ParseTimeText`、`EscapeLike`、`LockRow`（仅返回后缀 `" FOR UPDATE"`/`""`）、`TimeAfter`/`TimeBefore`、`IsUniqueViolation`、`DialectOf(handle)`。`foundation/tx`（中性端口）与 `foundation/sqltext`（纯文本词汇/唯一约束判定）保留；`migrations/` runner 保持独立，不并入 sqldb（D5）。
- **store 不再保留本地适配器模板**：各 store 的 `WrapSQL`/`sqlDB`/`sqlTx`、`Deps.Dialect`、方言白名单校验与本地 `Dialect/Postgres/SQLite` 别名常量已全部删除，禁止恢复（守卫 G-3/G-4/G-5 硬红）。`Deps` 只声明 `DB tx.DB`（+ 真实时钟/ID 等依赖），`New` 仅校验 DB 非空；需要方言时 `sqldb.DialectOf(s.db)`/`sqldb.DialectOf(txn)`。`sqltext.Rebind` 只允许 `foundation/sqldb` 与 `migrations/` 调用；`sqltext.Placeholders` 等纯片段构造仍可用。
- **方言差异只经 sqldb codec 表达**：bool 参数 `sqldb.BoolArg`（PG 原生 bool、SQLite `int64(0/1)`；**DDL 为 INTEGER 的列**如 canvas `deleted`、assets `fast_start/needs_transcode`、announcements `pinned`、mail `enabled` 保留 0/1 本地桥，勿绑原生 bool）；时间读 `sqldb.ParseTimeText`；LIKE 关键字统一 `sqldb.EscapeLike` 且 SQL 带 `ESCAPE '\'`；行锁 `stmt + sqldb.LockRow(stmt, d)` 整句交句柄。
- **历史时间列布局不动（D2）**：承重定宽写入布局（assets 定宽 9 位纳秒、project 定宽 9 位纳秒、identity 定宽 3 位毫秒、mail 定宽 3 位毫秒、audit/agentgateway operations 定宽 9 位纳秒）保留最小且注释清楚的本地写 formatter；读取统一 `sqldb.ParseTimeText`（兼容变宽 RFC3339Nano、9 位、3 位毫秒）。新列时间写 `sqldb.TimeText`。
- **PG 专属 `pg_advisory_xact_lock` 不下沉（D4）**：仅保留在两处调用点（identity `CreateFirstAdmin`、payment `lockReconciliationDay`），必须在 `Atomic` 事务内、以 `sqldb.DialectOf(txn) == sqldb.Postgres` 门控并带 D4 特例注解；SQLite 路径绝不发出该语句。
- **事务只有一种形状**：`Deps.DB tx.DB`，多语句写一律 `s.db.Atomic(ctx, func(tx tx.Tx) error { ... })`；不暴露 `Begin`/`InTx`/`Commit`/`Rollback`，不嵌套 `Atomic`，`tx.Tx` 不逃出回调。业务 helper 需要事务时接 `tx.Tx`（跨能力回调 `Then`/`AppendTx` 仍收到中性 `tx.Tx`，实为 `*sqldb.Tx`，不得二次 Rebind）。
- **装配根持有句柄**：`assembly/` 在 `BuildSlice1`/`BuildWorkbench`/`BuildPlatform` 根按配置方言 `sqldb.Open(db, dialect)` 打开并共享句柄给同池 store，错误按 `errclass` 内部错误包装；store 测试夹具用 `sqldb.Open(db, "sqlite")`，`pg_live` 用 `"postgres"`。
- **能力归属**：capability 规则与表只归对应 `capability/*` 包；`modules/*` 是业务域/消费包，只留本域业务语义与编排，不自造通用 DB/存储抽象、不复制别的 capability 规则；模块自己的 `store/` 只写本域表并遵守同一规则。缺口改对应 capability 包的 `api/` 合同与实现，再由 `assembly/` 注入端口。
- **当前验证状态（2026-12-27 更新，U-01 已收口）**：本机 PostgreSQL 17 就绪（`127.0.0.1:5432`，专用测试库 `bashart_slice1_test`），`BASHART_TEST_PG_DSN` 已设为**用户级环境变量**（机器级 / CI 未设，新进程继承）；`pg_live` 用例带 `//go:build pg_live`，常规 `go test` 不会编译它们，按需显式运行：`go test -tags pg_live -p 1 <包> -run '^TestPG_Live' -count=1`（测试会重建 `public` schema，只能指向专用测试库；缺 DSN 时 `t.Fatal`，不静默跳过）。已实测 PASS：`./migrations`（含 00080/00081/00083/00097）、`./capability/feedback/...`、`./capability/storagequota/store`、`./capability/payment/store`（退款例）、`./assembly` 两例；其余包未逐一全量跑，涉 SQL 变更时按需补跑。证据见 `admin-handoff-2026-12-24.md` H-USER-01 与 `Current.md`；2026-12-19 首轮无 DSN 的登记见 `docs/build/impl/2026-12-19-foundation-sink/README.md`（历史记录）。

## HTTP surface 纯字节层：`foundation/httpx`（2026-12-19，D3）

- 16 个 `surface/http` 的重复字节规则下沉 `foundation/httpx`（无业务依赖、无 `database/sql`、仅标准库 + `foundation/errclass`）：`WriteJSON`/`WriteError`（扁平 `{"code","message"}` 信封）、`DecodeJSON`（有界 `MaxBytesReader` + `DisallowUnknownFields` + 拒尾随 `ErrTrailingData`，`IsTooLarge` 判超限）、`ParseIntDefault`/`ParsePageParams`（不做范围 clamp）、`ClassifiedCode(err, fallback)`、`SanitizeCSVField`/`RenderCSV`（公式注入净化 + 行上限 `ErrTooManyRows`）/`WriteCSV`。
- **留调用点的业务语义**：`writeClassified` 的 sentinel→status/code/message 分支、`requireAdmin` actor 解析、分页默认/clamp/非负规则、原始 body 透传（policysettings、payment notify）、可选体 EOF 宽容分支（assets/project/critique）、嵌套错误信封与附加字段（drama `{"error":{...}}` 且 CT 无 charset；canvas 5 参 `writeError` 的 `reason`/`subcode`/`conflicts`）。
- 已修安全缺口：channeladmin `calllogs` CSV 导出改走 `httpx.RenderCSV`，补齐公式注入净化（`= + - @` 前缀与含 `\t\r\n` 字段加单引号前缀）；payment `records`/`checkout` 两份重复 `renderCSV/csvField` 上收 httpx。
- 已登记行为收紧：mail/logicalmodel/channeladmin/drama 原解码不校验尾随，现经 `DecodeJSON` 拒尾随（400）；affiliate/announcements 原 `io.LimitReader` 静默截断超限，现超限报错（仍映射既有 400 信封）。

## 真实数据库约定（第二轮新增）

- 驱动只在 `cmd/server/infra/drivers.go` 链接：`pgx/v5/stdlib`（注册 `pgx`）、`modernc.org/sqlite`（注册 `sqlite`，纯 Go 无 cgo）。`OpenDatabase` 把 `postgres*` 归一为 `pgx`、`sqlite3` 归一为 `sqlite`。
- 迁移是唯一建表来源：`migrations.ApplyDialect(ctx, db, dialect)` 读 `//go:embed *.sql`，用 `schema_migrations` 账本保证幂等；DDL 本身也用 `IF NOT EXISTS`，失败可重试。`migrations.Apply(ctx, db)` 是 SQLite 测试便捷入口。服务端在 `OpenDatabase` 成功后、`BuildSlice1` 前调用 `ApplyDialect(ctx, db, cfg.Database.Driver)`：Postgres 用事务级 advisory lock 后重读账本，SQLite 捕获账本唯一键冲突后重读并视作已应用（busy/locked 有界重试）。
- **每个 store 的实库测试**必须真跑迁移，模板：

```go
sqlDB, _ := sql.Open("sqlite", ":memory:")   // blank import modernc.org/sqlite
sqlDB.SetMaxOpenConns(1)                     // :memory: 是 per-connection
defer sqlDB.Close()
if err := migrations.Apply(context.Background(), sqlDB); err != nil { t.Fatal(err) }
handle, err := sqldb.Open(sqlDB, "sqlite")   // 唯一方言感知执行面，自动 Rebind
if err != nil { t.Fatal(err) }
store, _ := New(Deps{DB: handle, Now: fixedClock})
```

- **唯一索引必须是部分索引**：可空业务键（`email`、`username`、`upload_key`、`idempotency_key`、`reference_key`、`provider_event_id`、`code`）统一 `WHERE <col> <> ''`，PG 与 SQLite 都支持；空串不再互撞。
- PG 专用语句（`FOR UPDATE` 经 `sqldb.LockRow`、`pg_advisory_xact_lock` 仅限 D4 白名单调用点）必须按 `sqldb.DialectOf(handle)` 门控，SQLite 路径不得出现；两条路径都要有语句级测试。
- 关键字 LIKE 一律 `sqldb.EscapeLike` 并带 `ESCAPE '\'`；时间比较（可变宽列）用 `sqldb.TimeAfter/TimeBefore`，定宽承重列保留原字符串比较。

## 双数据库硬要求（SQLite + PostgreSQL，2026-12-15）

**SQLite 和 PostgreSQL 都是支持目标。SQLite 通过只是快速单测通过，不等于 PostgreSQL 可用；SQLite-only 测试或方言 fake（pgFake / 仅语句检查）不得作为 PostgreSQL 验收证据，也不得据此宣称任务完成。**

1. 任何碰 SQL、store、迁移、事务、并发、锁、唯一约束、回滚的变更，合并前必须对**真实 PostgreSQL 实例**跑通；同时保留对应 SQLite 测试。
2. PG live 最低覆盖：`migrations.ApplyDialect(ctx, db, "postgres")` 空 schema 连续两次（幂等）；真实表 round-trip（含 BOOLEAN/BIGINT/部分唯一索引/`ON CONFLICT`）；并发唯一/条件 UPDATE 竞争（READ COMMITTED）；事务失败回滚（例如 trigger 注入中断 ledger 行）；`FOR UPDATE` / `pg_advisory_xact_lock` 路径；任何新列的 `ALTER TABLE`。当前统一用 `pg_live` build tag（`BASHART_TEST_PG_DSN` 指向专用测试库，测试自行重建 schema），并在 `F:\bashart\.superpowers\sdd\pg-live\2026-12-15-report.md` 留现场输出。
3. **不得写 SQLite-only 兼容性捷径**：新 SQL 用 `?` 占位交 `foundation/sqldb` 句柄执行（内部 `sqltext.Rebind` 一次），或经 `sqldb` codec（`BoolArg`/`LockRow`/`TimeAfter`/`TimeBefore`/`EscapeLike`）显式表达方言差异；store 不得直调 `sqltext.Rebind` 或自写 bool/time/锁方言分支（G-4/G-5 硬红）。布尔参数走 `sqldb.BoolArg`（PG 原生 bool，不要把 0/1 绑到 PG BOOLEAN；DDL 为 INTEGER 的列保留 0/1 本地桥）、不得把 NUL 写进 PG `TEXT`（例如 OIDC subject 用 `issuer + 0x1f + base64url(sub)`）；`LIMIT -1`、`INSERT OR IGNORE`、`datetime()` 等 SQLite 特有写法在 PG 分支禁用。
4. 每次内存/本地开发库在被旧迁移版本应用过、且迁移内容已变更时，必须**重建 schema**（迁移账本不会重放同版本）；VM `bashart_slice1_test` 的 PG 测试通过 `DROP SCHEMA public CASCADE` + Apply 重建。
5. 验证输出必须写进任务报告（命令、PG 版本、通过的 `pg_live` 测试名与关键输出），仅说“SQLite 全绿”不合格。

## 命名约定：代码/测试不带波次标签（2026-12-15）

- `W0`–`W5` 是 `docs/superpowers/plans/**` 与过程报告中的施工批次索引，**不是代码命名的一部分**：不得用于 `backend/**` 的文件名、测试文件名、测试函数名、类型/helper 等标识符。
- 文件按所属域 + 行为/不变量命名（如 `registration_wiring_test.go`、`assets_workflow_sqlite_test.go`、`offload_recovery_sqlite_test.go`、`billing_backfill_test.go`、`billing_thresholds_internal_test.go`），测试函数按被测行为命名（`TestBilling_WalletHTTPRoutes`、`TestPG_Live_Assets` 等）。注释不以波次编号作为唯一解释。
- 重命名必须同批更新测试/引用并复跑 `go test ./...`；发现仍带 `W0–W5` 的文件名/测试名视为命名债，随批清理，不新增。

## 已登记的取舍（不是豁免）

1. `errclass.New` 改名 `NewError`（G4 的 `New(Deps)` 规则）。
2. `cmd/` 不直接 import 能力包：provider 表等配置解析收进 `assembly`。
3. `identity/api.Deps.Fetch` 用中性 `OutboundRequest`（响应沿用 `foundation/outbound.Response`）：HTTP 细节只留在 `foundation/outbound` 与装配层，因此 `internal/` 可以完全禁掉 `net/http`。
4. `outbound.Policy` 默认**忽略** `HTTP(S)_PROXY`（防止环境代理绕过 SSRF 校验与窥探流量）；只允许显式 `ProxyURL`（代理地址被信任、直接拨号），`AllowEnvironmentProxy` 为显式可选的降级开关。
5. `scripts/arch/dag.txt` 是同域门面边的**邻接表声明**（非 baseline）：未登记的同域 `internal → sibling` import 直接红；**已落地（提交 `538cf6c85`）**——该表现登记 25 条同域边（`identity` 与 `billing` 各 1 条 + `canvas` 23 条），表头作用域已扩到「`internal/` 代码域 + 子包根域」，**子包根→兄弟的边也已硬判**（canvas 域内守卫读同一份登记表，缺失即 fail-closed 判红）。
6. `billing` 的计价是纯函数（`pricing` 零端口），价格档由调用方解析后经 `QuoteRequest` 传入；`model_pricings`/`payment_provider_configs` 的适配属 `Gateway` 适配器（装配层），不进 `api/`（接口/DTO 种类白名单之故；interface 计数已到参考线，仅观测、非硬门）。
7. **store `database/sql` 过渡豁免已收紧（2026-12-20 登记，2026-12-21 实施）**：原先 `*/store/**` 生产文件可直接 `import "database/sql"`，但**仅限值类型与哨兵** `sql.NullString`/`sql.NullFloat64`/`sql.ErrNoRows`（`capability/announcements`、`capability/channeladmin`、`capability/logicalmodel`、`modules/drama`、`modules/project`、`modules/workbench` 共 7 处 store），均非方言逻辑。Wave 1 已把这 9 个 store 生产文件全部迁到 `foundation/sqldb` 的 `NullString`/`NullFloat64`/`ErrNoRows` 封装，`g5SQLOutsideAdapter` 同步移除 store 豁免：**`capability/`、`modules/` 所有生产代码（含 `*/store/**`）一律禁 `import "database/sql"`，仅 `*/surface/**` 保留驱动接线豁免**（`foundation/sqldb`、`assembly/`、`cmd/` 本就不在 G5 扫描范围）。方言决策仍由 `sqldb` codec 承担，`G5-dialect`/`G5-dialect-string`/`G5-dialect-rawn`/`G5-rebind`/`G5-rebind-reskin` 对 store 同样硬判。
8. **唯一冲突判定单一 owner（2026-12-20 登记）**：`sqltext.IsUniqueViolation` 是唯一实现（驱动码 `23505`/`2067`/`1555` 只在此文件出现），`sqldb.IsUniqueViolation` 是其在 `foundation/sqldb` codec 面上的一行纯委托（`return sqltext.IsUniqueViolation(err)`），不是 §2.1「第二份实现」——它不含自己的规则。`G5-unique-sink` 把该不变量执行化：禁止 `foundation/sqltext` 之外再出现驱动码判定或第二个非委托的 `IsUniqueViolation` 函数体。把两个公开名字合并为一个会改动 foundation API 与 `capability/identity`、`capability/payment` 两处调用点，属对外契约变更，本轮只登记不实施。
9. **子包 / 文件级 observe 通道（2026-12-22 登记并已实现；observe ≠ 豁免）**：`scripts/arch` 的 observe 通道量化六类**迁移面**——它们**不是已豁免**，也**不是已判红**，只是把当前命中面量化出来（观测规则 id 的唯一真源是 `backend/scripts/arch/g5_observe_advisory.go:53-60` 的常量块；每次运行都跑，`backend/scripts/arch/main.go:70`）。**判据统一为「词表口径」**（2026-12-22 改判，见 `backend/scripts/arch/g5_observe_advisory.go:27-33`）：能力词表 = 文件声明的**共享词汇域**；**同一 union 的并列词项算一条轴**，**文件内部的引用连通性不作为判据**——词表与它描述的记录形状是**两个词表**（值域声明轴 / 记录轴，模型见 `g5_observe_advisory.go:524-547`）。**放置位置不是判据**（`g5_observe_advisory.go:45-48`）：**不看分支、不看文件数、不看放置位置**，只看「这份声明说的是不是同一条能力轴」。六类：**① 子包门面轴归属**：不变量子包 `<sub>.go` 承载**多于一条**能力轴，或门面自己持有具名状态字段（门面是面，不是状态持有者）；**② 域根 `module.go` 轴归属**：域根 `module.go` 承载**多于一条**能力轴（域根只做装配与转发）；**③ 一文件多能力轴候选**：一个文件承载**多于一条互不相同的业务能力轴**（各有独立失败语义 / 独立生命周期 / 独立具名状态字段）——**同一 union 的并列词项**（`Domain` / `Kind` / `Control` / `OptionsSource` / `RefKind`）**算一条轴**，措辞一律用「候选」，不用「违规」；**④ 域根多余根级文件**：域根除 `api/` + `facade.go` + `module.go` 外还有非测试 `.go`；**⑤ 一文件多轴（子包根第二门面文件）**：子包根里非 `<sub>.go` 的生产文件承载**多于一条**能力轴——**判据是轴归属，不是「有没有声明」**（子包根有第二个文件本身不违规，多轴才被记为候选）；**⑥ 同域 DAG 边未登记**：同域子包根→兄弟 import 边未在 `dag.txt` 登记，或包内出现第二份邻接表声明。**① ② ③ ⑤ 按「角色」分区**（`backend/scripts/arch/g5_observe_advisory.go:35-43`）：门面 → `SUB-FACADE` / 子包其余文件 → `SECOND-FACADE` / 域根 `module.go` → `MODULE-PURITY` / 其余生产文件 → `MULTI-AXIS`——**同一文件只由一条轴规则报告**，旧口径下「一个文件可能同时命中多条 observe」的表述已作废。**命中面（2026-12-22 实跑 `go run ./scripts/arch`）**：`SUB-FACADE` 78 / `MULTI-AXIS` 3（`backend/capability/logicalmodel/api/contract.go`、`backend/modules/canvas/api/contract.go`、`backend/modules/canvas/api/errors.go`——各持有一份词表 + 记录形状）/ `DOMAIN-FILES` 11 / `DAG-SOURCE` 17；`SECOND-FACADE` 与 `MODULE-PURITY` 为 **0**——**这是「判据窄 + 作用域窄」的正常结果，不是坏掉的规则**（前者作用域排除门面文件、当前唯一混两词表的生产文件恰好是门面；后者作用域只有域根 `module.go`，而域根只声明 Deps / handle 记录、永不含词表）。**observe ≠ 豁免**：observe 只量化迁移面，转硬判的时点由命中面清零决定，**不设数字阈值**；该通道**永不产生 Finding、永不改退出码**。
10. **门面纯度覆盖面（2026-12-22 登记）**：纯度判定当前**只对文件名为 `facade.go` 的域根门面生效**（`g5_subpackage_discipline.go:63`）；不变量子包 `<sub>.go` 的纯度走 observe 通道（见第 9 条①），**尚未硬判**。本条是覆盖面的如实登记，不得被读成「不变量子包门面纯度已受硬判保护」。
11. **轴声明 observe 通道（2026-12-23 登记并已实现，提交 `f20c70af6`；observe ≠ 豁免）**：轴归属的**唯一登记处是承载单元自己的文件头**——`// axis: <轴ID> | root: <锚符号>`（唯一格式；`// axis: none` 亦为合法声明，表示本单元不承载业务轴）。**没有中心映射表**——那种表与文件头构成第二份真源（根 `AGENTS.md` §2.1「声明单一真源」），包文档里的「文件 → 轴」清单同样禁止（`backend/modules/canvas/node/node.go` 旧有的逐文件轴清单已删）。**判定单位两套**：capability 不变量子包**一子包一轴**（声明写在门面 `<sub>.go`，子包内其它生产文件是同轴实现、不另声明）；modules 域内实现文件与 `api/` 契约面**一文件一轴**（声明写在文件自己的文件头）。实现见 `backend/scripts/arch/g5_axis_declaration.go`（观测 id 的唯一真源是 `backend/scripts/arch/g5_observe_advisory.go` 的常量块；每次运行都跑，`backend/scripts/arch/main.go`）。六类**迁移面**（措辞一律「候选」）：**① 声明缺失**：承载单元没有**可读**的声明行（含「写了但解析不了」，api 面同样计入）；**② 同一轴被多个单元声明**（轴 ID 全局判定，同轴跨文件共用同一 ID 是合法形态，由本条报告而不要求拆分）；**③ 锚符号不在本单元**：锚必须在单元 scope 内真实存在——capability 子包的 scope 是**门面包**（`pkg.Files`，**不含 `internal/**`**，锚是本单元对外可见的实体），modules 文件的 scope 是该文件自身；**④ 锚符号归属不唯一**：**同一包内**两个不同轴声明同一锚符号（**跨包同名不报**——不同包的同名类型是不同符号）；**⑤ 一个文件写了多于一条声明**；**⑥ 新增 api 契约文件缺声明**（`G5-OBS-AXIS-API-UNDECLARED`：不在存量冻结清单 `backend/scripts/arch/guard-ledger.txt` 的 `api-axis-legacy` 节的新 api 文件无声明行即报，清单内存量 api 文件不报）。**硬限制**：该通道**永不产生 Finding、永不改退出码**；**不按数量判**——判据全是性质（声明在不在、声明唯一不唯一、锚真不真、锚归不归一），条数变化只作命中面统计。**`api/` 目录只校验已有声明行、存量缺声明不报、不判红**——**存量冻结不硬拆、增量一轴一文件（新增 api 文件须带 `// axis:` 行或 `// axis: none`）、机会式偿还**；新增 api 文件缺声明由第⑥类 observe 提示（2026-12-23 拍板；分流取证清单见 `docs/design/gen2/api-contract-axis-split-2026-12-23.md`，其 §一 ~ §四 不是待办 backlog）。**登记 ≠ 豁免**：observe 只量化迁移面，转硬判的时点由命中面清零决定，**不设数字阈值**。

## 关键行为落测（施工单 §6.3）

| 要求 | 测试 |
| --- | --- |
| 72 字节 UTF-8 密码双路拒绝 | `identity.TestRegisterAndChangePassword_RejectOverlongUTF8Password` |
| 改密后旧会话全失效（一次端口调用） | `identity.TestChangePassword_RevokesEverySessionInOnePortCall` |
| 授权 fail-closed | `identity.TestAuthorize_FailsClosed` |
| `PublicAuthUser` 真实 provider | `identity.TestPublicAuthUser_ReportsTheRealProvider` |
| 首管理员并发只成功 1 个 | `identity.TestRegister_FirstAdminIsSerializedByTheStore` |
| 空路由/NoRoute 超容仍拒（507） | `assets.TestGuard_RejectsEmptyRouteWriteWhenGraceExpired` / `_RejectsWriteThatMatchesNoRoute` |
| 物理删除失败保留 DB 行 + failed 作业 | `assets.TestDelete_KeepsRowAndWritesFailedJobWhenPhysicalDeleteFails` |
| 被引用资产不可删 | `assets.TestDelete_RefusesReferencedResourceAndNeverTouchesStorage` |
| 两实例共享配额/分片会话 | `assets.TestTwoInstancesShareQuotaAndChunkSessions` |
| `"income"` 7 类（含 payment_topup/referral_commission） | `billing/wallet.TestLedger_IncomeFilterReturnsTheSevenCreditTypes` |
| 15m 巡检 / 40m 自动退款 | `billing/order.TestReviewStale_CountsEveryOrderPastThePatrolClockButRefundDoesNot`、`billing/refund.TestScan_PicksOnlyOrdersPastTheAutoRefundCutoff` |
| 幂等重放只记账一次 | `billing/order.TestReserve_SameIdempotencyKeyConcurrentlyChargesOnce`、`billing/payment.TestHandleNotify_SameCallbackConcurrentlyCreditsOnce` |
| 超扣/超退阻断 | `billing/order.TestSettle_AboveTheHoldIsRefusedAndWritesNothing` 等 |
| `big.Int` 精算 | `billing/pricing/internal.TestQuoteText_ExactMicrocredits` / `TestQuoteVideo_ExactMicrocredits` |
| 多实例只读共享端口 | `policysettings.TestTwoModulesShareOnlyThePort` |
