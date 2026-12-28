# AGENTS.md

bashArt greenfield 重写的**稳定判据摘要 + 指针**。真相源 `docs/design/gen2/`（冲突以原文为准）；当前状态 `docs/design/gen2/Current.md`；守卫口径 `backend/ARCHITECTURE.md`；历史时态记录（旧判据、口径出入、提交哈希）在 `docs/design/gen2/Archive/`。保持 10–20KB；用户指令优先；结论须能回溯到代码 / 测试 / 原文。

## 1. 五条硬边界（不得让渡；每轮施工 / 派工上下文必须带入）
1. 老仓库 `open-ai-canvas` 只读侦察（**唯一参照树**；`open-ai-canvas-pr3` 及同族分支不再作为参照）：不修改、不迁移、不兼容、不双写、不复制其目录与 baseline。
2. 未上线 freshcut、无存量：**不做 legacy 兜底与兼容**——不写兼容层 / 兜底分支 / 双读双写 / 新旧字段并存、不加 `deprecated`、不留过渡开关、不保留旧类型旧路径；直接改真实实现并同批更新调用方 / 类型 / 测试，不另立「另案」挂起。
3. 不做 E2E / RUM / SSR / 预渲染正文：加载时序用 Network / Performance API 取证；功能用窄测试 + 契约测试。
4. 不复刻 canvas1 / 老站形态：每项都要回答「它属于本域哪条不变量」。对齐老项目（含管理面功能缺口）只对齐可观察行为与能力，不复刻老仓表结构 / wire 命名 / 字段搬运；缺口以契约裁决进入，不预建无消费字段。
5. **数值口径统一**：金额 / 微积分 / 数量 / 基点一律 `int64`，唯一口径贯穿 DTO / 端口 / 存储 / wire；禁用 `big.Int` / `float64` / 多类型并存 / 类型分支判断，不写 `big.Int↔int64` 桥接或投影转换；`*int64` 只留给业务上真实存在的「未知」语义（如未知成本）；int64 运算用 checked 算术 fail-closed，溢出不得静默截断。

## 2. 仓库形状与判据总则
`cmd/server/` 组装根 · `assembly/` 跨域装配 · `modules/<域>/` 业务域 · `capability/<x>/` 能力包（见 `backend/ARCHITECTURE.md`）· `foundation/` 无业务语义（identity、errors、tx、sqltext、sqldb、httpx 等）· `web/` 前端 · `docs/design/gen2/` 定稿。
**写域纪律**：同一文件同一时间只有一个 owner；并行施工面按写域切分、互不重叠；只按显式路径提交自己写域。

### 2.1 判据总则：按性质判，不按数字判
方法数、符号数、接口数、行数、字段数本身不是判据；「出现第二个同类项」只是信号，「同类」须命中下表：

| 判据 | 问什么 | 命中即 |
| --- | --- | --- |
| 一条能力轴 | 是否只守一条不变量、一种失败语义、一类消费者？ | 出现第二条轴 → 拆 |
| 可伪造性 | 单测要不要伪造它？ | 要（IO/状态/生命周期/多实现）→ 端口边；不要 → 门面边 |
| 归属唯一 | 同一数据 / 规则 / 派生事实有没有第二个写者？ | 有 → 定 owner 或合并；无不变量的搬运层不建 |
| 第二份实现 | 是否重写能力包规则（钱 / 权限 / 幂等键 / 游标帧 / 模型能力 / URL 键表）？ | 是 → 回流能力包 |
| 声明单一真源 | 该形状是否已有声明（字段表 / 操作面 / deps / tool spec / 装配清单）？ | 有 → 从声明派生；另写等价清单即失败 |

- 唯一位置型判据：**目录名黑名单** `domain` `application` `adapters` `ports` `shared` `common` `pkg` `utils`（前后端域根 / 包根 + 任意深度）；其余放置问题不是判据。
- 数字只三种合法用法：观测阈值（超线评审，不判红）/ 事实与规模 / 举例须写「通常意味着」。**生产文件 >800 行、文档体积、历史标记**只 observe。
- 声明驱动：字段 / 操作面 / 端口 / 工具 / 装配清单是唯一源，代码与守卫派生。跨端清单三件套＝唯一真源 → 字节稳定生成 → 陈旧检查 + 禁手写守卫，缺一登记 `declaration-ledger.md`；`key === '<字段名>'` 与 key→文案 / 控件表即第二份清单。

## 3. 后端：域包级 R1–R6

| | 规则 |
| --- | --- |
| R1 | 域包唯一出口 `api/`，只导出接口 / DTO 值类型 / 常量 / 错误分类；禁实体、GORM model、repository、内部 struct、可变全局。种类白名单硬判，数量只 observe |
| R2 | 外部能力在 `api/deps.go` 声明端口（一轴一接口），`assembly/` 注入；禁 import 别域实现、禁直读对方表 / model |
| R3 | 跨域只发只读快照 DTO / 事件 DTO；禁 repository、`*gorm.DB`、共享 ORM model 当载体 |
| R4 | 每域单独 `go build` / `go test`；需 import 别域实现即切分错误 |
| R5 | 契约测试放 `api/contracttest/`，导出 `Run(t, New)`，消费方单测调用，只依赖 `api/` |
| R6 | schema 归所有权域；不建别域表 / 列；迁移按域前缀；跨域不建外键，走 DTO 与事件 |

**3.1 薄厚原则**：能力包提供泛化单次能力 + 自身单价 / 计价 / 扣减 / 退款与账本；业务域只做语义映射与编排。**顺序与补偿是本分，单价与账本是越界。** 三判据：第二个域也需要 → 回能力包；域内算钱 / 判权限 / 拼 URL / 做幂等键 / 推模型能力 → 违规；`deps.go` 与能力包同义接口 → 别名或删。`policysettings` 只做通用 KV（revision CAS + 同事务审计）+ 站点级只读 key 目录，**策略设定归各能力包自身**；包边界见 `backend/ARCHITECTURE.md`。
**3.2 持久化**：唯一方言执行面 `foundation/sqldb`（自动 Rebind）；store 只声明 `Deps{DB tx.DB}`，写 `?`，多语句只用 `Atomic`；无本地 `WrapSQL` / `Rebind` / 方言分支（D4 注解除外）；DB 句柄只在装配根打开。细则 `store-adapter-onboarding-2026-12-16.md`。
**3.3 对齐能力包**：消费端对齐能力包契约（不够先扩能力包 `api/`）→ 零适配器直注 + 编译期断言 → 别名转发端口（`type X = 提供方api.X`，DTO 留提供方 `api/`）→ 反向消费。禁同义等价类型、同形副本、`assembly/` 另造翻译 / 缓存、业务能力包 DTO 下沉 `foundation/`。**同形形状四类判定（X13）**：① 同一事实同字段集 → 单一 owner 声明 + 别处 `type X = ownerapi.X`（消费端口直接引用 owner `api` DTO）；② 业务中立纯值 → `foundation/<轴>` 单源 + 双方别名；③ 语义不同（seam：事务回调 / 价格快照 / 解密值）→ 换语义名另立类型，映射只在 `assembly/` / `surface/`，禁同名或自称镜像；④ 读面子集 → 端口返 owner 全量类型，窄化只在边界（HTTP 响应 / 前端从生成物派生）。禁跨 api 包同名不同形；禁只做同形字段搬运的投影 / 适配层（必须有语义映射或错误映射）。
**3.4 契约演进顺序**：字段集合裁决 → 单一真源 DTO / 声明 → 守卫固化 → 实现重构（迁移 / store / 适配器）。未完成字段集合裁决不得先写搬运层；对外 HTTP DTO 字段必须有显式 snake_case `json` tag（旧导出信封例外须登记）；JSON 列在领域层解析，`api` 不出 `*JSON string`；金额口径裁决后统一，不扩大分裂；跨端 `contracts` 由后端声明生成，禁前端手写镜像（登记 `declaration-ledger.md`）。契约缺口与现状见 `adapter-contract-alignment-2026-12-25.md`。

## 4. 子包级 S1–S6 与目录形状
域内不分 `domain/` / `application/` / `adapters/`，平铺子包。域根只允许：`api/`、`facade.go`、`module.go`、不变量子包 `<sub>/`（门面 `<sub>.go` + `internal/**`）、`store/`、`surface/<消费者>/`。

| | 规则 |
| --- | --- |
| S1 | 一子包一门面 `<sub>.go`（唯一构造入口 + 本不变量操作集）；可按轴拆多文件（一轴一文件）；导出同属一条轴、一种失败语义。capability 门面外禁导出；modules 每轴一文件 |
| S2 | 内脏全部 `<sub>/internal/**`，兄弟包 import 编译失败 |
| S3 | 禁建 `internal/shared` / `common` / `pkg` / `utils`；值对象归值域子包，出域形状 `api/dto` 别名 |
| S4 | `facade.go` 只许别名 / 聚合嵌入 / 常量 / 单行转发：无 `if` / `switch` / 循环、无可变状态 |
| S5 | `New(deps Deps)` 唯一构造入口；`Deps` 字段数 = 真实外部能力条数；禁依赖袋 / 变参 / 可选依赖 / `init` / `SetXxx` 后置注入 |
| S6 | 改一子包，同域其他子包文件命中 = 0（`api/` 变更须标「契约变更」） |

**分层口径（实现为准）**：所有域硬判——`api/` 种类白名单、子包唯一门面、`facade.go` 零分支、目录黑名单、声明单一真源、禁 `init` / 后置注入、跨域只走 `api/`、IO 隔离、测试无 `t.Skip`；capability 专属（`modules/` 放行）——`api/` 禁导出函数、门面外禁导出、恰好一个 `New(deps)`、门面零兄弟 import、`deps.go` 仅组合根引用、域根 `var` 只允许 `Err*`。
**4.1 门面边 vs 端口边**：只问「单测要不要伪造」——不要 → 门面边（`internal/` 函数内临时 import 兄弟门面）；要（IO / 状态 / 生命周期 / 多实现）→ 端口边（`Deps` 窄接口）。红线：门面不 import 兄弟（capability 专属）、`T` 不持兄弟实例、内脏不外露、禁类型断言穿透。**同域邻接唯一真源 `backend/scripts/arch/dag.txt`**（缺失 fail-closed；不授权 IO 名册）；**轴归属唯一登记处＝文件头 `// axis: <轴ID> | root: <锚符号>`**（不建中心映射表；只 observe）。

## 5. 三种边（只有三个实现边落点）
- 契约边：A 只 import B 的 `api/`（跨域唯一合法边；同域子包之间不走）。
- 注入边：装配层把 B 实现适配成 A 声明接口（只在 `assembly/`、本域 `surface/`、本域 `store/`）。
- 实现边：直接 import B 实现或具体类型（**只有** `assembly/`、`surface/`、`store/`，不进业务代码）。
端口签名引用提供方 `api` DTO（跨域经契约边 `A → B/api`；保留本域导出名时用 `type X = 提供方api.X` 别名，不在消费端口另声明同形类型）；业务中立纯值词汇下沉 `foundation/`；禁按消费方分支改变写语义。

## 6. 守卫：零 baseline，规则清单只从注册表派生
- **规则 id / 判据唯一真源＝两张注册表**：`backend/scripts/arch/rule.go` 的 `rules()`（`go run ./scripts/arch --list-rules`）与 `web/scripts/guard.mjs` 的 `HARD_RULES` / `ADVISORY_RULES`；AGENTS.md、docs、注释、测试都不写第二份 id 清单。
- **零 baseline**：无新增存量豁免；守卫所需的冻结清单与公共路由理由集中登记在 `backend/scripts/arch/guard-ledger.txt`（单一分节台账，只禁新增，随显式 PR 说明理由）；阈值只能显式 PR 修改并说明理由，否则登记债务（要素见 §10）。
- **硬判 vs 观测**：硬判「写错即红、删掉即绿」并自带夹具（缺夹具即元测试红）；数量类只 observe / advisory，不产生 Finding、不改退出码（行数、符号数、文档体积、历史标记）。G1–G8、IO 名册、store 模板、错误卫生见 `backend/ARCHITECTURE.md`；前端守卫见 `frontend-greenfield-construction-standard-2026-12-14.md` §6。
- 要点：feature 入口只许 `import "@/features/x"`；禁轮询（进度走 eventbus / SSE；`setInterval` / `refetchInterval` / `time.NewTicker|Tick|After|NewTimer|AfterFunc` 即红，仅 `capability/generation/polling/` 与本地 UI 时钟除外）；错误只返分类化错误（`%w` + `errors.Is`，禁字符串匹配）；改一域其余命中 0，`api/` 变更标「契约变更」。

## 7. 前端纪律（摘要；细则 `frontend-greenfield-construction-standard-2026-12-14.md`）
- 7.1–7.4：按不变量切域（`app/` `features/` `capabilities/` `foundation/` `shared/` `services/` `lib/` `i18n/`；顶层目录须已登记）；feature 六层 `ui/→hooks/→model/→api/→messages/` + `index.ts` 门面；跨域仅门面边（`@/features/<x>`）与端口边（`model/ports.ts`、`model/axes/`，`app/` 注入）；真源最小原子，派生视图不写回，本地投影不入库。
- 7.5–7.9：React 19 + TS strict + Vite；Radix + shadcn + Tailwind 4 + 唯一 token（`styles.css`）；禁 AntD / 第二套图标库；TanStack Query / Zustand / localforage / localStorage 不互换；单一 `http` 门面；i18n 唯一内核 + codegen 注册表，禁模块级 `translate()`。
- 7.10：**不设行数闸门**，拦职能混用——一层一文件；禁共现（JSX+IO / 监听 / 状态仓 / 校验 / 文案表、`model/`+React、`api/`+业务分支、页面+业务规则）；一文件一主导出一套规则；禁 `components/` `helpers/` `part2`；`ui/` 不得成第二个 `model/`；域内标签轴唯一 owner 在该域 `model/labels.ts`；跨端同形状清单禁手写。
- 7.11–7.15：浮层「点外面收起」唯一 hook `use-dismiss-on-outside.ts`；域包与能力包同等解耦（端口按轴切、适配器只落 `app/`、`foundation/device` 只收宿主原语）；跨 feature 深引用只经门面出口；`shared/**` 不声明端口轴；`ADMIN_CONFIGS` id / route 唯一、策略入口冻结（`runtime_policy` 退场）。

## 8. canvas2 合同（要点；全文 `canvas2/`、`canvas-reference-constraint-module-2026-12-17.md`）
字段是唯一真源、节点是字段装配视图（无 Document / 整份保存 / 快照差分 / planner）。三门面 `Read` / `Write` / `Subscribe`，`SubmissionView` 只给 generation；**Command 是唯一写形状**（1 op = 1 OpID + 1 画布 revision），`Surface`（user | program | agent）同级同路径，动作 `set` / `unset`，不收 `edges`。同 OpID 同体回原回执、异体 `operation_id_reused`；字段归属以 `node` 声明为准；订阅事件是变更唯一权威；越权读 404 `entity_deleted`；同 `(nodeId, path)` LWW；引用归一只有 `refs`；连线只是投影。路径：前端 → `POST /tasks` → task → worker → generation（canvas 只给只读 submission 并 `Surface=program` 写回；**不认识 provider、不下载媒体**）；`task` 只认 `foundation/submission.Submission`；画布语义不出域。

## 9. Agent SDK 2.0（全文 `agent-sdk-v2*.md`）
业务方只注册工具与上下文提供器；内核不 import 业务域、Runtime 不接回 `bootstrap.Host`；会话每轮冻结定义版本与工具目录、首条消息才落库；工具合同 `Execute[In,Out]` + `sdk.Call`；面板唯一 UI。

## 10. 施工与验证纪律
- **变更分档派工**：**A 档机械变更**（纯改名 / 别名 / 注释 / 测试跟随，不改 wire 语义）单 agent 直做 + 窄测 + 集成一笔提交，不设面控；**B 档契约 / 语义变更**保留面控复核；**C 档迁移 / 安全 / 钱**保留全流程 + PG（涉 SQL / 迁移 / 事务 / 并发 / 回滚须真实 PG `BASHART_TEST_PG_DSN`，保留 SQLite 测试）。三层派工：总控 → 面控 agent → 施工子 agent（总控不直派）；**集成专项化**：共享文件（`assembly/**`、`cmd/**`、`scripts/arch/**`、守卫、声明三件套、根配置）与 git 提交归专项集成 agent，只 `git add -- <路径>`（禁 `git add -A`）；**写域纪律**：同文件只归一个子 agent，不碰别人写域与未提交改动，不顺手跨模块改；**移交落档** `admin-handoff-*.md`、**先合同后并行**、**面控 checkpoint**、**文档 owner** 归账本 owner。
- **契约缺口回报**：施工中发现字段 / 命名 / 类型 / 表结构不对齐，不得在消费端私自补字段、搬运或兼容；立即在汇报与台账登记（缺口、owner、影响面、建议裁决），由总控 / 账本 owner 裁决后再改。**按类派工**：纯改名按写域整组；表结构变更按「表 + 全部消费方」一个纵向 owner；其他按写域切片；共享文件与生成物串行。
- **裁决与账本口径**：低风险裁决默认按建议执行并记账；只有改 wire 语义 / 钱 / 权限 / 数据模型留给用户拍板。新 H-FOLLOW 必须二选一标记：「阻塞」（写明阻塞谁与解阻条件）或「冻结池 + 波次」（写明触发波次 / 条件）；每波必须净收口——未收口项必须转阻塞或冻结池，不留悬空。**账本单一真源**：状态详述只在 `admin-handoff-2026-12-24.md`；`Current.md` 只留一行基线 / 指针；其余文档（`pending-dispatch`、rulings、`declaration-ledger` 等）只放指针或各自 owner 范围，不复制第二份状态抄本。**advisory**（same-name / 投影观察等）不单开波，随集成槽顺手处理或只登记；不因 advisory 阻塞收口。
- **只跑窄测试**（单文件 / 单包 / `-run`）；禁 `go test ./...`；槽内只跑窄测；`go build ./...`、`go run ./scripts/arch --quiet`、`--decl`、前端 `typecheck` + `guard`、`go test ./assembly/...` 只在波收口由集成面跑一次；三次同类失败停手并记录。
- **验证纪律（测试写法）**：
  - **新测试默认外部测试包**（`package <x>_test`）+ 只经**公开接口**（`api/` 契约、门面、HTTP / surface 边界）；测**私有状态**必须在断言旁**注明所守不变量**（哪条、为何公开面覆盖不到）。
  - **结构计数类断言**（表 / 迁移 / 路由 / job / 常量条数等）须注明「**锁的是数据事实而非行为**」，以**名称集合 / 关键不变量**为准，测试名不随数量改名；数量变化只更新期望集合。
  - 每子包至少一条门面边用例 + 一条端口边 fake `Deps` 用例；`t.Skip` 即登记债务；测试是交付的一部分（搬迁跟随、契约变更同批改断言 / fixture / 负例、禁删测试消音、禁只跑 happy path）。
  - 验证针对真实实现；SQLite 与 PostgreSQL 双目标，涉 SQL / store / 迁移 / 事务 / 并发 / 回滚必须真实 PG（`BASHART_TEST_PG_DSN`，`pg_live`）并保留 SQLite 测试。
  - 命名不带波次标签（`W0`–`W5`）；禁轮询、错误卫生见 §6。
- **债务口径**：每条有 ID / 证据 / 根因 / 归属 / 门禁 / 退出条件 / 负责人；硬门禁（安全边界、owner、隔离、幂等、租约、计费 / 退款、数据完整性、密钥）触及即绿。**安全**：API Key 只存浏览器本地；日志 / 上报 / URL 不写敏感信息；默认拒本机、私网与链路本地上游。
- **定位走 CodeGraph**：符号 / 调用链 / 影响面优先 `explore` / `node` / `callers` / `impact`——先 `& 'F:/npm/codegraph.ps1' sync '<仓库绝对路径>'` 再查；本仓库及 `open-ai-canvas`、`open-ai-canvas-pr3` 均有 `.codegraph/` 索引，回退 grep / glob 前须说明原因（详见全局 `AGENTS.md` 的 CodeGraph 条款）。
- **过程侧指引**：见 `subpackage-discipline-tightening-2026-12-22.md` 与 `Archive/AGENTS-full-snapshot-2026-12-25.md` §10。
- **提交信息**：`<type>(<scope>): <业务模块> - <变更摘要>`。**文档纪律**：本文件保持 10–20KB；当前状态进 `docs/design/gen2/Current.md`；历史时态记录（旧判据、口径出入、提交哈希）进 `Archive/` 或既有台账。

## 11. 索引（`docs/design/gen2/`）
`Current.md`（热档）· `adapter-contract-alignment-2026-12-25.md` · `domain-package-discipline-2026-12-14.md` · `frontend-greenfield-construction-standard-2026-12-14.md` · `subpackage-discipline-tightening-2026-12-22.md` · `declaration-ledger.md` · `technical-debt-ledger.md` · `open-decisions-2026-12-23.md` · `admin-rulings-2026-12-24.md` / `admin-handoff-2026-12-24.md` · `opt-ledger-2026-12-25/README.md` · `canvas2/` · `canvas-reference-constraint-module-2026-12-17.md` · `agent-sdk-v2*.md` · `Archive/`（历史存档）。