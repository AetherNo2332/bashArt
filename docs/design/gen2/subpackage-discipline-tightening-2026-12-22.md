# 子包纪律收紧：按性质判的落地口径（2026-12-22 裁决）

> **本文性质**：本文是 2026-12-22 一轮「子包纪律收紧」的裁决记录与落地口径。**设计意图以本文为准**；实现契约口径以 `backend/ARCHITECTURE.md` 为准；纪律摘要以根 `AGENTS.md` 为准。三者冲突时按根 `AGENTS.md` 顶部的分工条款回改本文。
>
> **标记约定**：`【旧·病灶】` / `【新·目标】` / `【已裁决】` / `【待裁定】`（同 `AGENTS.md §10`「决策台账与时态标记」）。倾向意见不得当裁决引用。
>
> **规则清单口径**：本文**不复制任何规则 id 清单**。后端规则注册表是 `backend/scripts/arch/rule.go:59` 的 `rules()`，前端是 `web/scripts/guard.mjs:171` 的 `HARD_RULES` 与 `web/scripts/guard.mjs:213` 的 `ADVISORY_RULES`；两者都是**唯一真源**。本文只按性质描述每条纪律，并在「守卫落点」列给出**注册表行号指针**。
>
> **数字口径**：本文出现的所有数字都是**当前命中面的统计**，用于说明迁移规模，**不构成任何判据或阈值**（判据总则见根 `AGENTS.md §2.1`）。
>
> **证据口径**：文中 `文件:行` 均指向本轮施工时的仓库状态（HEAD 含 `2eb48fb25` 与 `e1682ec97` 两次守卫提交）。

---

## 0. 一句话

「单文件尽量小」不是行数问题，是**职责类别混装**问题；本轮把这条直觉翻译成可机械判定的**性质判据**，并把后端与前端的守卫按「硬判 / observe」两层落位——**硬判零豁免，observe 只报不拦**。

---

## 1. 【新·目标】判据总则：为什么按性质判，不按数字判

### 1.1 【已裁决】禁止作为判据的东西

以下量**本身不构成任何违规**：文件行数、目录文件数、导出符号数、导出接口数、导出方法数、目录层级深度、标识符长度、命名长度。

判据依据：根 `AGENTS.md §2.1`「方法数、符号数、接口数、行数、字段数本身不是判据；出现『第二个同类项』只是信号，而『同类』必须是下表某一条，否则不构成拆分理由」。后端侧同口径见 `backend/ARCHITECTURE.md:43`（分层口径：性质白名单分「对所有域硬判」与「capability 专属硬判」两张清单、数量阈值一律 `arch: observe`）。

### 1.2 【已裁决】允许作为判据的性质清单

| 判据 | 问什么 | 命中即 | 本轮落点 |
| --- | --- | --- | --- |
| **能力轴归属唯一** | 这个端口 / 门面 / 文件是否只守一条不变量、一种失败语义 | 出现第二条轴 → 拆 | §3.3 observe「一文件多能力轴候选」 |
| **职责类别混装** | 一个文件是否同时拥有两种职责类别 | 拆 | §2 三条性质判据 |
| **依赖方向越界** | 依赖是否越过归属层（IO 名册 / 层归属表 / 契约边） | 红 | §3.2 硬判、§4.2 硬判 |
| **声明单点** | 同一形状是否已有声明（字段表 / 操作面声明 / 端口声明 / 装配清单 / 生成物） | 从声明派生；另写一份等价清单即失败 | §3.4、§4.5 |
| **第二份清单** | 同一串 key / 枚举 / 文案映射在仓库里出现两次 | 红或 observe | §3.4、§4.5 |
| **技术形态目录** | 目录是否按**形态**（controls / dialogs / panes / adapters）而非**不变量**分组 | 改名或改挂 | §6 待裁定 T5 |

### 1.3 【已裁决】「第二个同类项」只是信号

出现第二个导出 interface、第二个门面文件、第二个目录分组，都只是**信号**：必须能回答「它归哪条不变量」，答不上就既不是拆分理由、也不是豁免理由（根 `AGENTS.md §2.1`）。因此本文每条 observe 规则的措辞都用「**候选**」，不用「违规」。

---

## 2. 【新·目标】「单文件尽量小」的可判定翻译

### 2.1 三条性质判据

| # | 判据 | 判定方式 | 归红 / 归观察 |
| --- | --- | --- | --- |
| **A** | **一个文件不得同时拥有两种职责类别** | 该文件内的导入与声明是否同时指向两类职责（视图呈现 / 领域判定 / 持久化 / 端口声明 / 文案表 / 装配） | 硬判 |
| **B** | **`ui/` 不得成为第二个 `model/`** | 视图层文件里是否出现持久化、领域判定、状态真源创建 | 硬判 |
| **C** | **一个 `model/` 文件不得承载互不相关实体的规则** | 判据是「**这条规则归哪个实体**」，**不是导出条数**；同一文件里的规则若分属互不相关的实体 → 拆 | observe（候选） |

### 2.2 反例 / 正例

- 反例 A：一个前端页面文件同时持有「取数 + 领域判定分支 + 文案表」；一个后端子包门面文件同时持有「事务编排 + 业务分支 + 直接打日志」。
- 正例 A：领域判定下沉到 `model/`，取数走 `api/`，文案走 `messages/`，视图只做呈现与接线。
- 反例 B：`ui/` 里直接 `localStorage` 读写、或在 JSX 里写 `status === 'done'` 这类领域判定。
- 正例 B：`ui/` 只渲染 `model/` 已算好的派生值。
- 反例 C：`drama/model/rules.ts` 同时承载「项目筛选规则」与「提示词快照读取规则」——两者分属不同实体。
- 正例 C（已落地形态）：`web/src/features/drama/model/` 已按不变量拆为 `projects.rules.ts` / `episodes.rules.ts` / `cast.rules.ts` / `draft.rules.ts` / `inbox.rules.ts` / `lifecycle.rules.ts` / `prompt.rules.ts` / `errors.rules.ts`；`web/src/features/drama/model/rules.ts:1-16` 自述为「只聚合各不变量子模块的再导出，不含实现、不含分支」的**纯门面**。

### 2.3 【已裁决】为什么这条不是行数判据

行数是体温计，不是病灶。砍行数治不了「一个文件混装多种代码职能」；反之，一个短文件照样可以混装两种职责。因此本文全部判据都写成「**哪两种职责同时出现**」或「**这条规则归哪个实体**」，不写「超过 N 行」。

---

## 3. 【新·目标】后端规则清单

### 3.1 【已裁决】规则注册表是唯一真源

- 后端注册表：`backend/scripts/arch/rule.go:59` 的 `rules()`。**本文不复制它的内容**；规则增删只改注册表，不改本文。
- 【已裁决】**元测试纪律**：注册在 `rules()` 里、且不在 `backend/scripts/arch/rule.go:92` 的 `preSubpackageRuleIDs` 白名单里的硬判规则，**必须**自带一条「写错即红、删掉即绿」的夹具；否则 `backend/scripts/arch/g5_subpackage_props_test.go:172` 的 `TestHardRules_EveryHardRuleHasFixture` 失败。该测试同时反向检查「有夹具但没注册的规则 id」（`g5_subpackage_props_test.go:188`），防止注册表与实现漂移。
- 【已裁决】**零 baseline**：守卫输出里没有 baseline 文件、没有 ignore 列表（`backend/scripts/arch/main.go:18`）。

### 3.2 硬判规则（性质判据，命中即红）

| 判据（性质） | 作用对象 | 守卫落点（注册表指针） | 当前命中面（统计） |
| --- | --- | --- | --- |
| **IO 能力名册必须真正参与判定**——名册上的能力只能经注入端口到达，不得被 `internal/` 直接 import | `internal/` 文件 | `rule.go:75`；判定实现 `backend/scripts/arch/g5_subpackage_props.go:39`，名册本体 `backend/scripts/arch/g5_subpackage_discipline.go:36` | 0（`go run ./scripts/arch` 全绿） |
| **子包根不得持有 HTTP 传输**——唯一豁免是传输中立的 `http.SameSite*` 值引用（按选择器判定，不按路径或文件名） | 不变量子包根文件 | `rule.go:76`；实现 `g5_subpackage_props.go:86`、豁免判定 `g5_subpackage_props.go:113` | 0 |
| **裸 SQL 只能住在 `store/`**——不变量层只经 `Deps` 收值，不携带语句 | 除 `store/` / `surface/` / `migrations/` / 生成器目录外的生产文件 | `rule.go:77`；实现 `g5_subpackage_props.go:159`、作用域 `g5_subpackage_props.go:181` | 0 |
| **生成物必须声明它的生成器**——命名像生成物却没有 `// Code generated … DO NOT EDIT.` 标记，即「手写的第二份生成真源」 | 文件名为 `generated.go` / `*_gen.go` / `zz_generated*` 的文件 | `rule.go:78`；实现 `g5_subpackage_props.go:218`、标记正则 `g5_subpackage_props.go:204` | 0 |

**当前后端整体守卫状态**（2026-12-22 实跑 `go run ./scripts/arch`）：`OK (0 findings, no baseline, no exemptions)`；上述四条新硬判规则各自报 0。**observe 通道另有命中面**（只报不拦、永不改退出码），量级见 `go run ./scripts/arch` 输出的 `G5-OBS-*` 行——判据与六类命中面见 §3.3 与 §3.3.1。**扫描表里 G7 印 `SKIPPED (--isolated runs it)` 而不是 `0`**（未传 `--isolated` 时）：G7 要逐包起 `go build` + `go test -race`，静态扫描跑不了，**没跑 ≠ 跑过且通过**——传 `--isolated` 才印真实计数。**规则清单从注册表派生**：`go run ./scripts/arch --list-rules` 打印注册表里的规则行后退出（`backend/scripts/arch/rule.go:120` 的 `listRulesLines`），**没有第二份手写 id 清单**。

> **重要口径修正**：`ioRoster()`（`backend/scripts/arch/g5_subpackage_discipline.go:36`）在 `2eb48fb25` 之前是**零调用点**（名册只是注释里的清单，`detailIOPort` 文案早已写好但未接线）；`2eb48fb25` 已把它接进 `g5_subpackage_props.go:74`。**本文按当前状态记述**：名册已是硬接线，不是「登记即生效」的待办。

### 3.3 observe 规则（只报不拦，措辞一律用「候选」）

| 判据（性质） | 作用对象 | 现状缺口 | 守卫落点 |
| --- | --- | --- | --- |
| **子包门面轴归属**——不变量子包的 `<sub>.go` 只承载**一条**能力轴，且门面自己不持有具名状态字段（门面是面，不是状态持有者） | 不变量子包根文件 | **当前纯度硬判只对域根 `facade.go` 生效**：`backend/scripts/arch/g5_subpackage_discipline.go:63` 的条件是 `sf.Name == "facade.go"`；`g5_subpackage_discipline.go:176` 的 `g5FacadePurity` 因此看不到不变量子包 `<sub>.go` 里的分支与状态字段 | **已接入 observe 通道（只报不拦）**：id `g5_observe_advisory.go:54`（`G5-OBS-SUB-FACADE`），判定 `g5_observe_advisory.go:125`；**判据是轴归属，不是放置位置**（门面在 `internal/` 还是子包根一律不作判据）；**命中面 78 条**（2026-12-22 实跑 `go run ./scripts/arch`） |
| **域根 `module.go` 轴归属**——域根 `module.go` 只承载**一条**能力轴（域根只做装配与转发） | 域根 `module.go` | `module.go` 属域根第三类条目，不在 `facade.go` 纯度判定范围内 | **已接入 observe 通道（只报不拦）**：id `g5_observe_advisory.go:55`（`G5-OBS-MODULE-PURITY`），判定 `g5_observe_advisory.go:167`；**命中面 0 条——这是「判据窄 + 作用域窄」的正常结果，不是坏掉的规则**：作用域只有域根 `module.go`，而域根只声明 Deps / handle（记录），永不含词表 |
| **一文件多能力轴候选**——**词表口径**：一个文件里若只是**同一 union 的并列词项**（`Domain` / `Kind` / `Control` / `OptionsSource` / `RefKind` 这类共享词汇域）**不算多轴混装**；只有当一个文件承载**多于一条互不相同的业务能力轴**（各有独立失败语义 / 独立生命周期 / 独立具名状态字段）才报。**文件内部的引用连通性不是判据**——词表与它描述的记录形状是**两个**词表、不是两个轴 | 域内生产文件（按**角色**分区，见 §3.3.1） | 硬判尚未建立（**已不是「无任何守卫」**） | **已接入 observe 通道（只报不拦）**：id `g5_observe_advisory.go:56`（`G5-OBS-MULTI-AXIS`），判定 `g5_observe_advisory.go:199`；判据与模型见 `g5_observe_advisory.go:27-33`（词表口径）与 `:524-547`（值域声明轴 / 记录轴两个词表模型）；**命中面 3 条**（2026-12-22 实跑）：`backend/capability/logicalmodel/api/contract.go`、`backend/modules/canvas/api/contract.go`、`backend/modules/canvas/api/errors.go`——各持有一份词表 + 记录形状 |
| **域根多余根级文件**——域根只允许 `api/` + `facade.go` + `module.go` | 域根 `*.go` | 命中面（统计）：`backend/capability/agentgateway/` 根级 `approval.go` / `config.go` / `gateway.go` / `ownercheck.go` / `tokens.go`（且该域**无** `api/`、**无** `facade.go`、**无** `module.go`）；`backend/capability/identity/` 根级 `admin.go` / `controlgrant.go`；`backend/capability/policysettings/` 根级 `storageconfig.go`；`backend/modules/drama/` 根级 `cuts.go` / `jobs.go` / `packages.go` | **已接入 observe 通道（只报不拦）**：id `g5_observe_advisory.go:57`（`G5-OBS-DOMAIN-FILES`），判定 `g5_observe_advisory.go:234`；**命中面 11 条**（2026-12-22 实跑，与本行登记的文件清单一致） |
| **一文件多轴（子包根第二门面文件）**——子包根里非 `<sub>.go` 的生产文件**只承载一条轴**；**判据是轴归属，不是「有没有声明」**（子包根有第二个文件本身不违规，多轴才被记为候选） | 不变量子包根生产文件 | 硬判尚未建立；当前 `g5SubFacade`（`backend/scripts/arch/g5_subpackage_discipline.go:205`）只对**非**门面文件拦「导出函数」，且**仅 capability 生效** | **已接入 observe 通道（只报不拦）**：id `g5_observe_advisory.go:58`（`G5-OBS-SECOND-FACADE`），判定 `g5_observe_advisory.go:268`；**命中面 0 条——这是「判据窄 + 作用域窄」的正常结果，不是坏掉的规则**：作用域**排除了门面文件**，而当前唯一混两词表的生产文件恰好是门面（该文件改由 `SUB-FACADE` 报） |
| **同域 DAG 边未登记** | 同域兄弟 import 边 | 登记真源是 `backend/scripts/arch/dag.txt`；**已落地（提交 `538cf6c85`）**——该表现登记 25 条同域边（`identity` 与 `billing` 各 1 条 + `canvas` 23 条），表头作用域已从「`internal/` code」扩到「`internal/` 代码域 + 子包根域」，**子包根→兄弟的边已被硬判**；canvas 域内那份**平行邻接表已整块删除**，域内守卫改读同一份登记表（`backend/modules/canvas/internal/archguard/archguard_test.go:35`），**缺失即 fail-closed 判红、坏行也判红** | **已接入 observe 通道（只报不拦）**：id `g5_observe_advisory.go:59`（`G5-OBS-DAG-SOURCE`），判定 `g5_observe_advisory.go:361`（同域边未登记）与 `:374`（第二份邻接表 `observeSecondAdjacencyTables`）；**命中面 17 条**（2026-12-22 实跑）；登记口径见 §6 T2（**已结项**） |

### 3.3.1 【已裁决】四条轴规则按「角色」分区：同一文件只由一条轴规则报告

2026-12-22 起，四条轴规则（`SUB-FACADE` / `SECOND-FACADE` / `MODULE-PURITY` / `MULTI-AXIS`）**共用一条判据**（词表口径，`backend/scripts/arch/g5_observe_advisory.go:27-33`），并把一个 `capability/` / `modules/` 包的生产文件按**角色**分区（`g5_observe_advisory.go:35-43`）：

| 角色 | 由哪条轴规则报告 |
| --- | --- |
| 不变量子包门面 `<sub>.go` | `G5-OBS-SUB-FACADE` |
| 不变量子包内其余生产文件 | `G5-OBS-SECOND-FACADE` |
| 域根 `module.go` | `G5-OBS-MODULE-PURITY` |
| 其余生产文件（`api/` / `store/` / `surface/` 与域根的额外文件） | `G5-OBS-MULTI-AXIS` |

**同一文件只由一条轴规则报告，不再被两条规则重复报**——旧口径下「一个文件可能同时命中多条 observe」的表述**已作废**。**放置位置不是判据**：文件在 `internal/` 还是子包根，与它属于哪条轴无关（`g5_observe_advisory.go:45-48`）。

### 3.4 【已裁决】声明单点与第二份清单（后端侧）

- **SQL 语句字面量**只允许住在 `store/`；不变量层经 `Deps` 收值（`rule.go:77`）。
- **生成物**必须带生成器标记（`rule.go:78`），且必须有逐字节陈旧检查（见 `docs/design/gen2/declaration-ledger.md` §2 台账）。
- 【已裁决·已落地】**同域邻接表唯一真源是 `backend/scripts/arch/dag.txt`**：包内不得另建一份等价邻接表。**已落地（提交 `538cf6c85`）**：canvas 域内那份与 `dag.txt` 平行的 `importWhitelist` map **整块删除**，域内守卫改为读仓库级同一份登记表（`backend/modules/canvas/internal/archguard/archguard_test.go:35`），**缺失即 fail-closed 判红**；真源现登记 25 条同域边，表头作用域已扩到「`internal/` 代码域 + 子包根域」。落地细节见 §6 T2。

---

## 4. 【新·目标】前端规则清单

### 4.1 【已裁决】规则注册表是唯一真源 + 元测试纪律

- 前端注册表：`web/scripts/guard.mjs:171` 的 `HARD_RULES`（硬判）与 `web/scripts/guard.mjs:213` 的 `ADVISORY_RULES`（只观测）。**本文不复制其内容**。
- 【已裁决】规则清单**从注册表派生**：`web/scripts/guard.mjs:227` 的 `--list-rules` 输出 JSON；`web/scripts/guard.test.ts:27-34` 的 `runGuardList()` 读它，`web/scripts/guard.test.ts:1396` 的元测试要求**每条硬判规则都有夹具或用例覆盖**，并反向检查夹具报出的规则 id 必须已登记。
- 【已裁决】新增硬判规则若缺夹具 → 元测试红；**规则清单不得在文档或测试里手写第二份**。
- 当前前端守卫状态（2026-12-22 实跑 `node scripts/guard.mjs`）：通过，退出码 0；跨 feature 深引用与 `shared/` 端口轴两条硬判的当前命中面均为 0；**G8 目录名黑名单的递归扩展新增命中存量目录 0 个**（`web/src/features/**` 下当前不存在 `shared` / `common` / `pkg` / `utils` 目录），G8 命中面仍为 0。

### 4.2 硬判规则

| 判据（性质） | 作用对象 | 守卫落点（注册表指针） | 当前命中面（统计） |
| --- | --- | --- | --- |
| **跨 feature 深引用**——跨域依赖只经 `@/features/<x>` 门面出口；一个检测器覆盖三形态：静态别名深路径（由既有深导入检查报告，不重复报）、动态 `import()`、相对路径跨 feature 深路径 | `features/**` 与 `app/**` | `web/scripts/guard.mjs:191`；实现 `guard.mjs:1320` | 0 |
| **`shared/**` 不得声明端口轴**——端口轴真源在 `foundation/<axis>/ports.ts`；端口形态 = interface 成员全是函数型成员，或全是同文件端口 interface 的引用；React Context 形态排除 | `web/src/shared/**` | `web/scripts/guard.mjs:192`；实现 `guard.mjs:1530`、形态判定 `guard.mjs:1053-1109` | 0 |
| **目录名黑名单**——**同一份 8 名声明**（`domain` / `application` / `adapters` / `ports` / `shared` / `common` / `pkg` / `utils`）——**【已取代·2026-12-23】8 名全部 `scope: 'any'`**（域根 + 子包内**任意深度**都判，提交 `eba2b3ab6`；原 `root` 档（技术分层桶）与 `any` 档（共享桶）的两档划分**已消解**）；判的是**目录名的语义**，不是放置位置 | `features/<x>/` + `capabilities/<x>/` + **显式登记的** `app/auth-scene/`——**锚点 = 真实域根 / 包根**【已裁决·A】；域根集合**声明驱动**（每个一级目录各算一个域根，**不硬编码名字清单**）；架构自身登记的分层位置（`shared/` / `services/` / `lib/` / `foundation/` / `i18n/` / `styles/` / `app/` 含 `app/adapters/` / `capabilities/`）**不按目录名判红**；**新增硬门**：`web/src/` 下一级目录须属于已登记的分层清单，清单外即红，**【已取代·2026-12-23】`web/src/contracts/` 的【待裁定】登记已删除**（提交 `8086195f5`；该目录若被重建由 `G41` **直接判红、无豁免**，`G41a` 机制保留但当前无待裁定层）；**零业务代码迁移、零 import 改写**；`features/<x>/model/ports` 属 depth≥2 形态目录缺口，**扩锚点解决不了**，归 D-TIGHT-09 另裁（原记的 `model/{ports,adapters}` 一侧中，**`adapters` 一侧已消名**为不变量目录 `model/run-request/`，提交 `3240c816b`，目录已不存在；**`ports` 一侧已消名**为能力轴声明面 `model/axes/`，提交 `eba2b3ab6`，**该侧已消解**）；**「8 名任意深度全禁」候选口径已裁决并落地**（提交 `eba2b3ab6`；口径见根 `AGENTS.md §6`「目录黑名单（前端）」行） | 注册表 `web/scripts/guard.mjs:171`；声明 `guard.mjs:1941` 的 `FORBIDDEN_DIRS`、递归 walk `guard.mjs:2049`、扫描根 `guard.mjs:146`、锚点集合派生 `guard.mjs:2029-2044`；元测试夹具 `web/scripts/guard.test.ts:1028-1029` | 0（递归扩展与扩锚点后新增命中存量目录 0 个） |

### 4.3 observe 规则

| 判据（性质） | 作用对象 | 守卫落点 | 当前命中面（统计） |
| --- | --- | --- | --- |
| **`shared/` 内疑似端口轴 interface**（形态是端口，但命名未按 `*Port(s)` / `ports.ts` 约定） | `web/src/shared/**` | `web/scripts/guard.mjs:222`（advisory） | 0 |
| **读方法返回 null 联合**（区分「实体缺失」与「请求失败」的能力缺口） | 各域 `model/ports.ts` | advisory 通道 | 命中面集中在 `web/src/features/admin/model/ports.ts`；`web/src/features/drama/model/ports.ts:57` 亦有命中 |
| **端口轴混合**——一个端口 interface 同时承载多条能力轴 | 各域 `model/ports.ts` | advisory 通道 | 命中面：`web/src/features/drama/model/ports.ts` 仍混装项目读 / 剧集读 / 设定读 / 收件箱 / 队列 / 模型目录 / 报价 / 写命令 / 页面 DI 集合 |

### 4.4 【已裁决】`ui/` 不得成为第二个 `model/`

- **规则**：hook / 持久化 / 领域判定不得留在视图层。视图层只做呈现与接线；取数走 `api/` 或注入端口；领域判定走 `model/`；文案走 `messages/`。
- **理由**：视图层一旦开始算领域结论，同一条结论就有了第二个产地；面板、命令、守卫三处会各自漂移。
- **现状**：三个域的标签轴现已统一落在各域 `model/labels.ts`：`web/src/features/drama/model/labels.ts:1-20`（`errorKeys` / `stageKeys` 等分区映射）、`web/src/features/tasks/model/labels.ts`、`web/src/features/assets/model/labels.ts`（tasks / assets 两域由 `b920c73f2` 从 `ui/` 迁入，并各带一份 `model/labels.test.ts`）；`ui/` 里的 key→文案表已清零。
- **裁决**：`ui/` 不得再出现 key→文案表；新增枚举标签一律落该域 `model/labels.ts`，并保持**单一 owner**。

### 4.5 【已裁决】`model/` 标签轴唯一 owner + 两类「清单」的区分口径

- **域内自有枚举标签表**（tasks / assets / drama 的 `model/labels.ts`）：**允许存在**，但必须**单一 owner 在该域 `model/labels.ts`**；不得在 `ui/`、`hooks/`、`api/` 各留一份。
- **跨端声明镜像**（后端声明在前端的镜像，如节点字段声明）：**禁止手写**，必须走生成链（唯一真源 → 字节稳定生成命令 → 陈旧检查 + 禁手写守卫）。
- **两者不得混谈**：前者是**该域自己的**枚举文案，属域内策略表；后者是**跨语言同一形状**的镜像，必须由后端声明派生。判据是「**这份清单的另一个产地是不是跨语言/跨包的同一份形状**」——是 → 走生成链；否 → 单一 owner 的域内策略表。
- 口径同步位置：`docs/design/gen2/declaration-ledger.md` §2 台账。

---

## 5. 【已裁决】零 baseline 原则

1. **命中就迁移修复，不开豁免名单**。新项目没有存量，也就没有豁免的理由（根 `AGENTS.md §6`）。
2. **迁移成本高的先走 observe 通道量化，再转硬判**。observe ≠ 豁免：observe 通道只是把「当前命中面」量化出来，**不构成放行**；转硬判的时点由命中面清零决定，不由时间表决定。
3. **不设数字阈值**。observe 通道的输出是命中面统计，不是「低于 N 条就放过」的门槛。
4. **债务要写全**：ID / 证据路径 / 根因 / 归属 / 影响路径 / 临时方案 / 硬门禁 or 软门禁 / 退出条件 / 负责人。**「以后会重构」不是债务条目**（根 `AGENTS.md §10`）。
5. **硬门禁不得用 skip、放宽断言或只跑 happy path 转绿**。

---

## 6. 【待裁定】迁移批次与前置裁决

以下五项**本轮不单方面裁定**，需集成者拍板；本文给出倾向与理由，倾向**不得当裁决引用**。

### T1 · `capability/agentgateway` 的归属

- **【旧·病灶】**：该包**没有** `api/`、**没有** `facade.go`、**没有** `module.go`；域根 5 个生产 `.go` 文件全部直接 import `net/http`（`backend/capability/agentgateway/approval.go:10`、`config.go:13`、`gateway.go:11`、`ownercheck.go:7`、`tokens.go:10`），`backend/capability/agentgateway/gateway.go:180` 直接实现 `ServeHTTP`——**域根即 IO 适配面**。
- **【旧·病灶】**：它**不在**根 `AGENTS.md §2` 的目标仓库形状清单里，也**不在** `AGENTS.md §3.1` 的能力包族表里。
- **【待裁定】**：三选一——① 补齐为标准能力包形状（`api/` 契约面 + `module.go` + `surface/http/` 适配面），并把它登记进 `AGENTS.md §2` / `§3.1` 的清单；② 判定它不是能力包（是基础设施 / 外部网关代理），迁出 `capability/`；③ 保留现状并显式登记为已知例外（**与零 baseline 原则冲突，需写明为什么**）。
- **倾向**：①。理由：它是「对外提供一条 HTTP 通路的能力」，有明确不变量（会话 / 审批 / 幂等 / owner 校验），且已被 `backend/capability/agentgateway/operations/store/store.go:16,22,28` 持有自有的表与语句，具备能力包的全部要件；缺的是**形状**，不是**归属**。

### T2 · `AGENTS.md §4.1` 的 canvas DAG 模板与实际 DAG 对齐

- **【旧·病灶】**：`AGENTS.md §4.1` 的「DAG 白名单模板」与实际不符——模板缺 `write→refs`、缺 `read→view`；且 `writeback` / `subscribe` / `resourceref` / `lifecycle` 四个子包**根本不在模板里**（实测 `modules/canvas` 有 15 条子包↔子包边）。
- **【旧·病灶】**：`AGENTS.md §4.1` 的模板与 canvas 域内的平行邻接表（Go 侧的 `importWhitelist` map）**不是同一张表**，后者更全（该表已随提交 `538cf6c85` 整块删除）。
- **【已结项·2026-12-23】**：原两条候选口径采用**① 改文档对齐现状 + 指明登记真源**，并把 canvas 的实际同域边**逐条登记进唯一真源** `backend/scripts/arch/dag.txt`（提交 `538cf6c85`）：表头作用域从「`internal/` code」扩到「`internal/` 代码域 + 子包根域」（`backend/scripts/arch/dag.txt:4-8`），canvas 新增 23 条登记边、连同原有 2 条共 25 条（`backend/scripts/arch/dag.txt:29-62`）；canvas 域内的平行邻接表**整块删除**，域内守卫改为读同一份登记表（`backend/modules/canvas/internal/archguard/archguard_test.go:35`），**缺失即 fail-closed 判红、坏行也判红**。**一个表三个消费者**：仓库级 G5 硬判（`backend/scripts/arch/g5_subpackage_discipline.go:363`）、仓库级 observe 通道（`backend/scripts/arch/g5_observe_advisory.go:361`）、canvas 域内守卫（`backend/modules/canvas/internal/archguard/archguard_test.go:96`）。**语义收紧**：旧白名单预授权但**未被使用**的 `read → node` 不再预授权（`read` 实际只依赖 `api` 与 `view`），未登记的同域 import 依旧判红。**代价（如实登记）**：canvas 域内守卫现在依赖仓库级数据文件 `scripts/arch/dag.txt`，整目录单独外协时须把登记表一并带走，否则守卫 fail-closed 判红——这是「只有一份真源」的必然代价（另一条路就是留两份表＝本轮修掉的违规）。
- **附带（已落地）**：`AGENTS.md §4.1` 的模板已补「本模板是形态示例，不是登记真源；登记真源是 `backend/scripts/arch/dag.txt`」。
- **附带（2026-12-22 已补）**：该节另补了两句口径——「模板边与『门面零兄弟 import』不在同一层级」与「『门面零兄弟 import』是 **capability 专属**硬判、`modules/` 放行」，消除该节内部的自相矛盾（见 `AGENTS.md §4.1` 与 `backend/ARCHITECTURE.md` 分层口径段）。

### T3 · `modules/` 侧 23 个不变量子包补 `internal/` 骨架

- **【旧·病灶】**：`modules/` 侧 23 个不变量子包**全部没有 `internal/`**（实测：`modules/canvas` 12 个、`modules/drama` 7 个、`modules/workbench` 4 个，**无一有 `internal/`**），门面即实现，没有可下沉的脏；`capability/` 侧 78 个子包中 57 个已有 `internal/`。
- **【旧·病灶】**：这直接导致 §3.3 的「子包门面纯度」observe 与「一文件多能力轴候选」observe **在 `modules/` 侧看不到可下沉边界**——门面既是实现又是公开面。
- **【待裁定】**：① 先补 `internal/` 骨架（纯目录迁移，行为不变）再转硬判；② 先转 observe 量化再补骨架；③ 对 `modules/` 侧放宽（能力包专属约束不放行到 modules）。
- **倾向**：①。理由：`AGENTS.md §4` 的 `S2`（「内脏全部放 `<sub>/internal/**`，由 Go 编译器隔离」）对 `modules/` 与 `capability/` 一致；而且**骨架先立、守卫后接**，是让 observe 通道有可观测边界的前提。

### T4 · `web/src/app/auth-scene/` 纳入层判定

- **【旧·病灶】**：`web/src/app/auth-scene/` 有 47 个文件、完整的 `ui/` `hooks/` `model/` `api/` `messages/` 五层；但守卫的层归属表 `web/scripts/guard.mjs:518-523` **只登记了 `app/auth-scene/messages/`**（`web/scripts/guard.mjs:522`），因此 §7.10「一层一文件」对它**不生效**；且 `web/src/app/auth-scene/ui/index.ts` 是再导出桶。
- **【待裁定】**：① 把 `app/auth-scene/` 的五个层补进层归属表（与 `features/<x>/` 同口径）；② 认定 `app/` 装配层不受 §7.10 约束（层归属表只覆盖 `features/`），但补一条「`app/` 内也不许出现跨层混装」的专用判据；③ 现状豁免。
- **倾向**：①。理由：`AGENTS.md §7.12` 已把 `app/auth-scene` 与 13 个域**同等**看待（明写「前端的 13 个域 / `app/auth-scene` 与后端 `modules/*`、`capability/*` 同一纪律」）；层归属表漏登记它，与该条直接矛盾。

### T5 · 技术形态目录改名 / 改挂

- **【旧·病灶】**：按**形态**而非不变量分组的目录（命中面统计）：`web/src/features/admin/ui/` 下的 `controls`（2 文件）/ `dialogs`（17）/ `panes`（9）/ `promoter`（5）/ `user-detail`（12）；`web/src/features/account/ui/` 下的 `controls`（2）/ `panes`（13）；`web/src/features/agent/model/run-request`（7 文件；原 `model/adapters` 形态目录已消名，提交 `3240c816b`）。既有守卫只扫 feature **根**一层，`depth≥2` 的这些目录**零覆盖**（**该覆盖状态已被下一条「现状更新」翻转**，此处只作历史记录）。
- **【现状更新·2026-12-22 已翻转】**：G8 已从「只扫域根一层」改为**递归任意深度**（`web/scripts/guard.mjs:2049` 的 `walkForbiddenDirs`），但**作用域分两档**：`root` 档（`domain` / `application` / `adapters` / `ports`）**仍只判域根直接子目录**，`any` 档（`shared` / `common` / `pkg` / `utils`）域根 + 子包内任意深度都判。**【已取代·2026-12-23】两档划分已消解**——8 名全部 `scope: 'any'`（提交 `eba2b3ab6`）。因此上一条里各目录的未覆盖面**换了一种性质**：**形态目录名（`controls` / `dialogs` / `panes` / `promoter` / `user-detail`）根本不在黑名单内，任意深度仍零覆盖**（未覆盖面从「深度未扫」变成「名字不在黑名单」）。原记的 `web/src/features/agent/model/adapters`（`adapters` **在**黑名单内、但属 `root` 档）**已消名**为不变量目录 `web/src/features/agent/model/run-request/`（提交 `3240c816b`，目录已不存在）——该侧的「形态目录债务」就此消解，**不再**是「切成 8 名任意深度全禁」会命中的位置。
- **【已裁决·A·2026-12-22】G8 锚点 = 真实域根 / 包根**：锚点集合 = `features/<x>/`（业务域层）+ `capabilities/<x>/`（能力包层）+ **显式登记的** `app/auth-scene/`（§7.12 把它与业务域同等看待）；域根集合**声明驱动**——标了 `role: 'domain-root-parent'` 的层，其**每个一级子目录**各算一个域根 / 包根（**扫描派生，不得硬编码名字清单**；声明在 `web/scripts/guard.mjs:1970` 的 `SRC_LAYERS`，派生在 `:2029-2044`）。**架构自身登记的分层位置不按目录名判红**：`web/src/shared/`、`services/`、`lib/`、`foundation/`、`i18n/`、`styles/`、`app/`（整体，含 `app/adapters/`）、`capabilities/`（整体）。**新增硬门**：`web/src/` 下一级目录必须属于已登记的分层清单（`app` / `capabilities` / `features` / `foundation` / `i18n` / `lib` / `services` / `shared` / `styles`——**`contracts` 已删除登记**），清单外的目录即红（防止新增顶层目录绕过全部 G8 检查）；清单**与锚点集合同源**（由同一份 `SRC_LAYERS` 派生，不手抄两份）。**【已取代·2026-12-23】`web/src/contracts/` 的【待裁定】登记已删除**（提交 `8086195f5`）：目录本身已不存在（提交 `6568f5444`，归位 drama 域并改读后端生成物），若被重建由 `G41` **直接判红、无豁免**；`G41a`（待裁定层 observe）**机制保留**（`web/scripts/guard.mjs:2015-2026`），当前清单无待裁定层故不触发——「**架构登记的合法位置**」与「**对既有违规的豁免**」是两类，措辞不得混；「**架构登记的合法位置**」与「**对既有违规的豁免**」是两类，措辞不得混。**零业务代码迁移、零 import 改写**（这是改锚点与加顶层清单带来的性质，不是重命名消名）；**扩锚点后新增命中存量目录 0 个**。**本裁决不覆盖 depth≥2 的形态目录缺口**：`web/src/features/<x>/model/ports` 相对域根仍是 depth≥2，**扩锚点解决不了**，仍归 D-TIGHT-09 另裁（原记的 `model/{ports,adapters}` 一侧中，**`adapters` 一侧已消名**为不变量目录 `model/run-request/`，提交 `3240c816b`；**`ports` 一侧亦已消名**为能力轴声明面 `model/axes/`，提交 `eba2b3ab6`，**该侧已消解**）。实现提交：`da8a38987`；**【已取代·2026-12-23】**「4 条 `scope: 'root'` 切 `'any'`」候选口径**已裁决并落地**（提交 `eba2b3ab6`），`contracts` 登记清理由提交 `8086195f5` 落地——见 `docs/design/gen2/open-decisions-2026-12-23.md` 的 OD-2026-12-23-02 / OD-2026-12-23-03（均已结项）。
- **【待裁定】**：① 改名为不变量名（每个目录回答「它拥有哪条不变量」）；② 保持形态目录但登记为「渲染原语库」并给出准入判据（只许无业务语义的展示原语）；③ 逐域重新分层。
- **倾向**：② + ① 混合：纯展示原语（如 `controls/`）可保留形态名，但必须逐目录回答「这里有没有业务语义」；带业务语义的（如 `user-detail/`、`panes/`）改为不变量名或迁到域的 `model/` 侧。理由：形态目录本身不是病灶，**形态目录里混业务语义**才是；一刀切改名会引发大面积无意义 diff。
- **【已消解·2026-12-23】**：原「把 G8 的 4 条 `scope: 'root'` 改成 `'any'`」（8 个目录名任意深度全禁＝照抄后端口径）候选口径**已裁决并落地**——切换点是 `web/scripts/guard.mjs:1941` 的 `FORBIDDEN_DIRS` 声明，**现 8 名全为 `scope: 'any'`**（提交 `eba2b3ab6`）。**切换前置亦已消解**：① `web/src/features/admin/model/ports/` 已消名为能力轴声明面 `web/src/features/admin/model/axes/`（提交 `eba2b3ab6`；目录形态登记 `web/scripts/guard.mjs:1013`，G8 元测试夹具 `web/scripts/guard.test.ts:1028-1029` 断言该形态不判红），**不再命中 `ports` 黑名单名**；② `web/src/features/agent/model/adapters` 早前已消名为 `web/src/features/agent/model/run-request/`（提交 `3240c816b`）。**本条不再是待裁定项**——见 `docs/design/gen2/open-decisions-2026-12-23.md` 的 OD-2026-12-23-03（已结项）。

---

## 7. 改判台账

| ID | 【旧·病灶】 | 【新·目标】 | 状态 |
| --- | --- | --- | --- |
| D-TIGHT-01 | IO 能力名册只是注释里的清单，`ioRoster()` 零调用点，`detailIOPort` 文案写好但未接线 | 名册是**硬接线**：名册上的能力只能经注入端口到达，`internal/` 直接 import 即红 | 【已裁决】2026-12-22（`2eb48fb25` 已实现并接进 `g5_subpackage_props.go:74`） |
| D-TIGHT-02 | 门面纯度判定只对域根 `facade.go` 生效，不变量子包 `<sub>.go` 的分支不在守卫视野内 | 不变量子包门面与域根门面同口径判纯度（先 observe 通道量化） | 【已裁决】2026-12-22（**observe 阶段已实现并接入**，落点 `g5_observe_advisory.go:54`，判定 `:125`（命中面 78 条）；**转硬判的时点由命中面清零决定，不设数字阈值**，见 §3.3） |
| D-TIGHT-03 | 裸 SQL 检查只查 `import "database/sql"`，走 `foundation/sqldb` + `tx.Tx` 的语句字面量可绕过 | SQL **语句字面量**只允许住在 `store/`；不变量层经 `Deps` 收值 | 【已裁决】2026-12-22（`rule.go:77` 已实现） |
| D-TIGHT-04 | 命名像生成物的文件可以不声明生成器，等于允许「手写的第二份生成真源」 | 生成物必须带 `// Code generated … DO NOT EDIT.` 标记 | 【已裁决】2026-12-22（`rule.go:78` 已实现） |
| D-TIGHT-05 | 同域邻接表双份：登记真源 `dag.txt` 仅 2 条边，canvas 域内 `internal/archguard` 另有一份平行表 | 同域邻接表唯一真源是 `backend/scripts/arch/dag.txt`；包内不得另建等价邻接表 | **【已结项】** 2026-12-23（提交 `538cf6c85`）：唯一真源增列 canvas 子包根→兄弟边（表头作用域已从「`internal/` code」扩到「`internal/` 代码域 + 子包根域」，canvas 23 条 + 原有 2 条共 25 条），canvas 域内**平行邻接表整块删除**，域内守卫改读同一份登记表（`backend/modules/canvas/internal/archguard/archguard_test.go:35`），**缺失即 fail-closed 判红、坏行也判红**；**一个表三个消费者**（仓库级 G5 硬判 / 仓库级 observe / canvas 域内守卫）。**语义收紧**：旧白名单预授权但未被使用的 `read → node` 不再预授权。**代价（如实登记）**：域内守卫依赖仓库级数据文件 `scripts/arch/dag.txt`，整目录单独外协时须把登记表一并带走。台账 **DEBT-CANVAS-AX-05** 随之结项 |
| D-TIGHT-06 | `capability/agentgateway` 不在能力包清单里，且没有 `api/` / `facade.go` / `module.go`，域根直握 `net/http` | 要么补齐为标准能力包形状并登记进清单，要么迁出 `capability/`，要么显式登记为例外 | 【待裁定】见 §6 T1 |
| D-TIGHT-07 | `modules/` 侧 23 个不变量子包无 `internal/`，门面即实现 | 先补 `internal/` 骨架（纯迁移、行为不变），再让 observe 通道有可观测边界 | 【待裁定】见 §6 T3 |
| D-TIGHT-08 | `app/auth-scene/` 五层齐全却不在守卫层归属表内，§7.10 对其不生效 | 补进层归属表，与 `features/<x>/` 同口径 | 【待裁定】见 §6 T4 |
| D-TIGHT-09 | 前端形态目录（`admin/ui/{controls,dialogs,panes,promoter,user-detail}` 等）按形态分组且零覆盖 | 逐目录回答「有无业务语义」：无 → 保留形态名并登记准入判据；有 → 改不变量名或迁 `model/` | 【待裁定】见 §6 T5；**前端侧已消解两项**：`web/src/features/agent/model/adapters` 已消名为不变量目录 `web/src/features/agent/model/run-request/`（提交 `3240c816b`，目录已不存在），原「形态目录」债务就此消解；**`web/src/features/admin/model/ports` 亦已消名**为能力轴声明面 `web/src/features/admin/model/axes/`（提交 `eba2b3ab6`），**不再命中 `ports` 黑名单名**——原「剩余前置」**已消解**（切换点 `web/scripts/guard.mjs:1941` 的 `FORBIDDEN_DIRS` 声明，现 8 名全为 `scope: 'any'`，提交 `eba2b3ab6`；见 §6 T5 与 `docs/design/gen2/open-decisions-2026-12-23.md` 的 OD-2026-12-23-03，已结项）。**「逐目录回答有无业务语义」这一形态目录部分仍待裁定**；**A 档锚点整改不覆盖本条**——depth≥2 的形态目录缺口**扩锚点解决不了**，仍归本条另裁 |
| D-TIGHT-10 | 域内自有枚举标签表住在 `ui/`（tasks / assets），与 drama 的 `model/labels.ts` 形状不一致 | 域内自有枚举表**单一 owner 在该域 `model/labels.ts`**；跨端声明镜像才走生成链 | 【已裁决】2026-12-22（口径见 §4.5 与 `declaration-ledger.md` §2）；**落地已完成**：`b920c73f2` 把 tasks / assets 的标签表迁入各域 `model/labels.ts` |
| D-TIGHT-11 | `web/size-baseline.json` 无任何脚本消费，文档提到的 `web/scripts/size-baseline.mjs` 不存在 | 体积**数值**只进报告、不作闸门；体积检查由 `web/scripts/bundle-guard.mjs` 承担且它**查结构不查数字** | 【已裁决】2026-12-22（文档修正见 `web/README.md`、`web/DEPENDENCIES.md`） |
| D-TIGHT-12 | `AGENTS.md §7.1` 规划的 `web/src/stores/` 不存在；`web/src/contracts/` 是规划外的单文件层 | 真源在各域 `model/store*.ts`；`contracts/` 的归属待裁决 | 【待裁定】见 `frontend-greenfield-construction-standard-2026-12-14.md` §6.2；**【已取代·2026-12-23】`contracts/` 一侧已结项**：目录已不存在（提交 `6568f5444`，归位 drama 域并改读后端生成物），守卫侧【待裁定】登记亦已删除（提交 `8086195f5`；若被重建由 `G41` 判红、无豁免，`G41a` 机制保留）——见 `docs/design/gen2/open-decisions-2026-12-23.md` 的 OD-2026-12-23-02（已结项）。**`stores/` 一侧仍待裁定**（见该文件 OD-2026-12-23-04） |

---

## 8. 相关文档

| 文档 | 本文与之的关系 |
| --- | --- |
| `docs/design/gen2/domain-package-discipline-2026-12-14.md` | §4A 可执行细则的所在；本文 §3 的后端口径已并入该文 §4A.1 / §4A.13 / §4.2 / §7 |
| `docs/design/gen2/frontend-greenfield-construction-standard-2026-12-14.md` | 前端口径所在；本文 §4 的前端口径已并入该文 §6.2 / §6.7 / §6.11 |
| `docs/design/gen2/declaration-ledger.md` | 跨端清单台账；本文 §4.5 的两类清单区分口径已并入该文 §2 |
| `backend/ARCHITECTURE.md` | `capability/*` / `foundation/*` 的实现契约与守卫口径；本文 §3 与其一致，冲突以其为准 |
