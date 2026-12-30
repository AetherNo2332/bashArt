# 存档：压缩前 AGENTS.md 全文快照（2026-12-25）

> **性质**：历史存档（只读参照），不是现行施工纪律。现行纪律见根 `AGENTS.md`（10–15KB 判据摘要 + 指针）；当前状态见 `docs/design/gen2/Current.md`。
> **本文件保留什么**：2026-12-25 压缩前 AGENTS.md 的全文（133KB / 713 行），含全部时态记录——「已落地 / 已结项 / 【旧·病灶】/ 口径出入 / 提交哈希 / 2026-12-2x 日期 / 各行号证据指针」。
> **怎么用**：判据口径以现行 `AGENTS.md` 与 `docs/design/gen2/` 原文为准；本文件里的行号、提交哈希是**当时快照**，随代码漂移即失效、需重核（`文件:行` 以实读为准）。文中出现的单个规则 id 只作证据指针，**规则清单唯一真源**是 `backend/scripts/arch/rule.go` 的 `rules()`（`go run ./scripts/arch --list-rules`）与 `web/scripts/guard.mjs` 的 `HARD_RULES` / `ADVISORY_RULES`。
> **归档时点**：压缩 AGENTS.md 的同批提交（2026-12-25）。

---
# AGENTS.md

本文件是 bashArt 的设计定稿施工摘要（源自 bashcanvas greenfield 重写，迁入），**所有自动施工 agent 开工前必须先读**。用户当前指令优先于本文件；本文件优先于个人习惯。所有结论应能回溯到代码、配置、测试或 `docs/design/gen2/` 的设计定稿，不用历史印象替代现状。

> **与 `backend/ARCHITECTURE.md` 的分工（迁入对齐 2026-12-15；导出预算口径 2026-12-16 统一）**：本文件给**全局设计判据与各业务域边界**；`backend/ARCHITECTURE.md` 给 **`capability/*` / `foundation/*` 的实现契约与 G1–G8 静态守卫**。二者冲突时：架构守卫口径以 `backend/ARCHITECTURE.md` 为准，设计意图以本文件 + `docs/design/gen2/` 为准。**能力包导出预算口径已于 2026-12-16 在 本文件 / `backend/ARCHITECTURE.md` / `docs/design/gen2/domain-package-discipline-2026-12-14.md` 三处统一：数量阈值对 capability 与 modules 一律只观测、不判红；此处已统一，不再有冲突。**（**2026-12-22 追加**：性质白名单已按**实现口径**拆成「对所有域硬判」与「capability 专属硬判（`modules/` 放行）」两张清单——见下一条与 `backend/ARCHITECTURE.md` 的「分层口径」段。）
>
> **守卫分层口径（2026-12-16 统一；2026-12-22 按实现口径拆成两张清单）**：判据分**性质**与**数量**两类。**性质白名单不是一张表，是两张**——
> - **对所有域（capability 与 modules）一致硬判**：`api/` 种类白名单（接口/DTO/常量/错误分类；ORM 不外泄）、不变量子包**必须有**唯一门面文件 `<sub>.go`、域根 `facade.go` 零分支零状态、目录黑名单、声明单一真源、禁 `init` / `SetXxx` 后置注入、禁裸事务令牌、跨域只走 `api/` 契约边、IO 隔离、测试无 `t.Skip`。
> - **capability 专属硬判（`modules/` 放行）**：`api/` 禁导出函数、不变量子包**门面外禁导出**、**恰好一个 `New(deps)`** 与 `New(Deps)` 形状、**门面零兄弟 import**、`api/deps.go` 端口仅组合根引用、域根包级 `var` 只允许 `Err*`（`modules/` 可持不可变声明表与类型化错误哨兵）。**放行证据**：`backend/scripts/arch/g1_export_surface.go:89`（api 禁导出函数）、`:127`（门面外禁导出）、`:145`（恰好一个 New）、`g4_no_global_state.go:50`（New 形状）、`g3_deps_refs.go:53`（deps 端口仅组合根）、`g5_subpackage_discipline.go:214`（门面零兄弟 import）。
> - **数量只是观测阈值**：`40/12/10/3/1` 这类**数量只是观测阈值（advisory / 评审触发线），不再是能力包的准入硬门**：超线只 `arch: observe` 报告，评审需解释"涉及几条不变量 / 几条能力轴"，**不判红**（见 §2.1）；`modules/*` 同路径。**func 字段依赖袋只作 observe、不判红**（`backend/scripts/arch/g4_no_global_state.go:109`）。
> - **规则清单只从注册表派生**（后端 `backend/scripts/arch/rule.go:59` 的 `rules()`；前端 `web/scripts/guard.mjs` 的 `HARD_RULES` / `ADVISORY_RULES`）：本文件与 `backend/ARCHITECTURE.md` 都不维护第二份规则 id 清单；文中出现的单个 id 只作证据指针（带 `文件:行`）。

**真相源**：`docs/design/gen2/` 是设计定稿（目标态），本文件是它的施工摘要。二者冲突时以 `docs/design/gen2/` 原文为准，并回来修订本文件。

---

## 1. 项目定位与硬边界

bashArt 是影策类产品的**全新项目（greenfield）重写**：AI 影视 / 短剧 / 图片视频创作工作台，含画布、Agent、素材、任务、生成链路。

**边界（不得让渡）**：

1. **老仓库 `open-ai-canvas-pr3` 只读侦察。** 只用来回答"哪些功能要做、哪些做法会出事"；不修改、不迁移、不兼容、不双写、不复制其目录结构与 baseline。任何"顺手把老代码搬过来"的改动视为违规。
2. **项目未上线 cutover，没有存量。** 一律不写 legacy 兼容层、不双读、不加 `deprecated` 再导出、不留过渡期开关。直接改真实实现，并同批更新调用方、类型和测试。
3. **不做 E2E / RUM / SSR / 预渲染正文。** 没有稳定路由与真实页面时，浏览器自动化只会制造假证据。加载时序用 Network / Performance API 手工取证，功能用窄测试 + 契约测试验收。
4. **不复刻 canvas1 的历史形态。** 菜单式迁移禁令：不得因为"老项目里有"就默认保留；每一项都要能回答"它属于本域哪条不变量"，答不上就是能力包该收的东西。

---

## 2. 目标仓库形状

> 目标态，随施工逐批落地；未建目录不代表放弃，建之前先回答它属于哪一类。

```text
cmd/server/          组装根：唯一"认识全世界"的地方
assembly/            跨域装配，按用例一文件；私有 deps，不外泄
modules/<域>/        业务域包：canvas、creation、drama、ecommerce、workbench…（shortplay 已退役，统一由 drama 承担）
capability/<x>/      能力包：authz、billing、assets、storagequota（存储配额：基础容量+grants 账本+预约/确认/释放+宽限只读，唯一账本归它；不建 capability/storage）、task、generation、eventbus、audit、logicalmodel、provider、policysettings、skills、tools、agentgateway（审批 / 令牌 / 归属校验能力轴；2026-12-23 已按标准能力包形状落地，见 §3.1）
foundation/          无业务语义：identity（纯类型）、errors、帧/协议基础件
web/                 前端 SPA（见 §7）
docs/design/gen2/           设计定稿
```

**写域纪律**：同一文件同一时间只能有一个 owner；写域不重叠才能并行。**不同施工面必须交给不同子 agent 施工**，各自只负责自己写域的一部分，完成后立即 `git commit`（细则见 §10）。共享文件（`AGENTS.md`、`docs/**`、`go.mod`、`cmd/server/**`、`assembly/**`、守卫脚本与白名单、根配置）只由集成者修改，子 agent 只在自己写域内动。

## 2.1 判据总则：按性质判，不按数字判

结构问题只按性质判。**方法数、符号数、接口数、行数、字段数本身不是判据**；出现"第二个同类项"只是信号，而"同类"必须是下表某一条，否则不构成拆分理由：

| 判据 | 问什么 | 命中即 |
| --- | --- | --- |
| **一条能力轴** | 这个端口 / 门面 / 模块是否只守一条不变量、一种失败语义、一类消费者需求？ | 出现第二条轴 → 拆 |
| **可伪造性** | 单测里我要不要伪造它？ | 要（IO / 状态 / 生命周期 / 多实现）→ 端口边；不要（纯值 / 纯函数）→ 门面边 |
| **归属唯一** | 同一份数据、规则或派生事实有没有第二个写者？ | 有 → 先定 owner 或合并；没有自己不变量的搬运层不许建 |
| **第二份实现** | 这里是否在重写某个能力包的规则（算钱、判权限、幂等键、游标/帧、模型能力、URL 与参数键表）？ | 是 → 回流能力包，域内不复制 |
| **声明单一真源** | 这个形状是否已有声明（字段表、操作面声明、`api/deps.go`、tool spec、装配清单）？ | 有 → 从声明派生；另写一份等价清单即失败 |

**唯一保留的位置型判据：目录名黑名单**（2026-12-22 显式豁免，不留暗张力）。本节说「位置 / 层级不是判据」，指的是**代码放在哪一层、拆成几个文件、目录层级多深**；**目录名黑名单**（`domain` / `application` / `adapters` / `ports` / `shared` / `common` / `pkg` / `utils`）判的是**目录名的语义**（技术分层桶 / 共享桶），不是放置位置，因此**明确保留**为位置型判据，对所有域一致生效（后端递归任意深度扫描；**前端锚点 = 真实域根 / 包根**【已裁决·A】——锚点集合、两档作用域、顶层清单硬门与待登记项见 §6「目录黑名单（前端）」行）。除此之外：**「放在 `internal/` 还是子包根」「一个子包拆几个文件」「目录层级深浅」一律不是判据**（§10.1 第三步）。

**声明驱动**：字段声明、操作面声明、端口声明、工具声明、装配清单是唯一源；代码、守卫、类型、工具 schema、前端候选枚举全部从声明派生，不手写镜像。

**跨端清单**：跨语言 / 跨包的清单必须走三件套——①唯一真源 ②字节稳定的生成命令 ③陈旧检查 + 禁手写守卫。
缺任一条就登记为债，不许"先手写，以后上 codegen"（那不算债务条目）。当前台账：`docs/design/gen2/declaration-ledger.md`；
节点字段的落地样例见 `docs/design/gen2/canvas2/02-node-model.md §5.1`。**已登记的跨端声明镜像**（三件套现状见 `docs/design/gen2/declaration-ledger.md` §2 台账）：① 节点字段声明链（真源 `backend/modules/canvas/node` → 生成物 `web/src/features/canvas/model/generated/node-declarations.json` → 逐字节陈旧检查 `backend/modules/canvas/node/declgen_test.go` → 禁手写守卫 `web/scripts/guard.mjs` 的 `declaration-mirror`）；② **drama 限额表**（真源 `backend/modules/drama/api/contract.go` 里带 `Limits fixed by the Drama plan` 标记的 const 块 → 生成物 `web/src/features/drama/model/generated/drama-limits.json` → 逐字节陈旧检查 `backend/modules/drama/api/declgen_test.go` 的 `TestDramaLimitsArtifactCurrent` → 禁手写守卫 `web/scripts/guard.mjs` 的 `handwritten-limit-mirror`，键名运行时从生成物派生）。

**声明要覆盖"怎么用"**（2026-12-15）：只声明"有哪些字段"不够——消费方一旦需要"这个字段用什么控件编辑、怎么展示、
用哪条文案"，缺这层就只能靠字段名字面量判断，第二份清单随即长出来。因此声明的判据是：**消费方需要区分的每一种行为，
要么来自声明，要么来自该消费方自己的单份策略表**；出现 `key === '<字段名>'`、key→文案映射表、key→控件映射表即为第二份清单，
按跨端清单三件套处理。样例：`Field.Control` 与 `Kind` 并列，面板分区/控件/标签全部从 `Domain × Control × Writers` 派生。

**数字的三种合法用法**（除此之外不得用数字判结构）：

1. **观测阈值**——复杂度、并发、超时、体积、baseline 条数：超线触发解释与评审，不直接判违规；
2. **事实与规模**——历史行数、消费方清单、节点与域个数；
3. **显式举例**——"第二个导出 interface 通常意味着它既当需求方又当提供方"。举例必须同时给出性质解释，并且写成"通常意味着"，不得写成硬门。

**过程侧施工指引**（怎么一次写对、拆分必做项、失败语义写法、提交前自检）：见 §10.1–§10.5。本节只翻译判据，不新增判据。

---

## 3. 后端：域包级 R1–R6

依赖并集膨胀不是"人不自律"，而是**旧结构允许**。纪律的目标是给"加"装上阻力，让它在编译期或脚本里失败。

| 编号 | 规则 | 检查手段 |
| --- | --- | --- |
| **R1** | 域包唯一出口 `api/`，只导出 ①接口 ②DTO 值类型 ③常量 ④错误分类。禁导出实体、GORM model、repository、内部 struct、可变全局。数量阈值（40/12 等）对 capability 与 modules 均为**观测**，非准入硬门 | AST 扫 `api/` 顶层导出：**种类白名单硬判**；数量只 `arch: observe`（见 §2.1），不作闸门 |
| **R2** | 需要外部能力时在 `api/deps.go` 自己声明端口（一条能力轴一个接口），由 `assembly/` 注入；禁 import 别域实现、禁直读对方表/model | `deps.go` 接口只允许 `assembly/` 引用 |
| **R3** | 跨域只发只读快照 DTO / 事件 DTO；禁 `repository.Repository`、`*gorm.DB`、共享 ORM model 当域间载体 | 域签名出现 `repository.` / `gorm.` 即失败；`api/` 类型不得带 ORM tag |
| **R4** | 每个域包单独 `go build` / `go test`，理想可拆独立 module。一旦必须 import 另一域的实现，就是切分错误，不是"耦合度高" | CI matrix 逐域构建，不混跑 `./...` |
| **R5** | 契约测试固定放 `api/contracttest/`，导出 `Run(t, New)`，由消费方在自己单测里调用；只依赖 `api/` 的接口与 DTO | 目录存在 + 消费方调用；覆盖率按接口方法数算 |
| **R6** | schema 归所有权域；别的域不建它的表、不写它的列；迁移按域前缀集中；跨域不建外键，改走 DTO 与事件 | 迁移文件名前缀 ↔ 域包映射；跨域 FK 即失败 |

**R3 的物理落点**：没有"共享表"就没有"共享 repository"。

### 3.1 薄厚原则：业务域薄、能力包厚

- **能力包**：提供泛化的单次能力，以及**这次能力自己的**单价、计价、扣减、退款边界与账本落账。不关心业务上为什么跑它。
- **业务域包**：只做**领域语义映射 + 编排**——哪几次能力、什么顺序、什么条件下组合；失败处理与补偿顺序。
- **判据**：域内出现"某个能力的实现，或它那笔钱怎么算"就是越界；出现"A 之后才能 B、C 失败要退 A"就是本分。
- **一句话记法**：**顺序与补偿是本分，单价与账本是越界。**

三条机械判据：①"第二个域也需要它吗"→ 是就回能力包；②域内自己算钱 / 自己判权限（含 owner、tenant 归属）/ 自己拼资源 URL / 自己做幂等键 / 自己推模型能力 → **立即违规**；③`api/deps.go` 里出现与某能力包同义的接口 → 别名到它或删掉，不许两份等价契约并行。

能力包族与禁止自造的类似物：

| 能力包 | 该提供 | 域内常见越界形态 |
| --- | --- | --- |
| `authz` | 判权限、owner / tenant 归属、target 授权（fail-closed） | `if user.Role == "admin"`；从请求正文 / metadata / 持久记录反推 owner；自拼 `OwnerScope` |
| `billing` | 计价规则与唯一账本写（`Quote` / `Charge` / `Refund`） | `price := tokens * unitPrice`；自开账本表；自划退款边界 |
| `assets`（媒体资产能力层，**能力包而非业务域**；定位见 `docs/design/gen2/assets-capability-positioning-2026-12-22.md`） | 媒体文件生命周期与业务表达：上传/ingest、probe 元数据、catalog/版本/pin、引用校验与删除保护、deletion/offload 任务、访问 URL 签发与投递（attachment/Content-Type/Range）、存储位置快照与写入路由/按位置解析、格式与媒体事实列；只经自身 `api/deps.go` 窄端口消费 storagequota/task/authz 并由 `assembly/` 注入；对象访问只经注入的 ObjectStore/LocationResolver 端口 | 把业务编排（多能力顺序/补偿）塞进 assets；把对象存储驱动/厂商签名（归 `cmd/server/infra`）、容量/配额/账本/容量策略（归 `storagequota`）、价格/订单/退款（归 billing/payment）、鉴权判定（归 authz/identity）塞回 assets；自算配额或自建第二份策略/账本；直读别域表；自拼 URL；直连 infra 驱动 |
| `storagequota`（存储配额能力包，2026-12-22 从 assets 独立，见 `docs/design/gen2/storage-quota-capability-2026-12-22.md`） | 存储容量这一条能力轴的合同与唯一账本：基础容量 + 容量策略子包（policy：默认/分组/用户覆盖，可被 policysettings 持久化配置）、多行 grants 账本（source/order/product/bytes/时长/起止/撤销/幂等 reference_key）、有效容量=基础+生效账本（+策略覆盖）、净已用/超额/宽限 7 天/只读判定、预约/确认/释放（upload reserve/complete/delete、日预算、单文件上限）、管理/用户读模型；不 import assets，净口径排除经注入 `UsageExclusion` | 在 assets 里算配额/开账本表；在 storagequota 里读媒体资源事实（经端口）；第二份容量策略或两套账本；把配额 DTO 下沉 foundation |
| `task` | 幂等键、租约、状态机、重试/取消、结果路由 | 自己的 `op_id` 表、`lease_id` 心跳、重试计数、cancel 标记 |
| `generation` | 提交冻结（依据 `logicalmodel` 的能力规格）、执行与上游调用；**比 canvas 更底层，不与 canvas 直连** | 自判"模型支不支持 image"；自冻结快照；自连 provider |
| `eventbus` | 发布/订阅、`Event{OwnerScope,Stream,Sequence,Payload}`、游标 | 手搓 SSE 帧；自维护 `Last-Event-ID`；开通知表当总线 |
| `logicalmodel` + `provider` | 模型目录、模型能力规格与默认值、渠道清单、协议 adapter 注册表（**模型内容唯一来源**） | 自维护"模型 ID → 渠道/价格/能力"映射；第二份渠道清单 |
| `policysettings` | 通用 KV 持久化（revision CAS + 同事务审计 + fail-closed 快照）+ 只读 key 目录；只保留自身拥有的 4 个站点级键（`feature_availability` / `site_appearance` / `drawing_engine` / `response_interception`）；**策略设定（键、DTO、默认值、校验、语义）归各能力包自身 `api/` 或 `policy` 子包**（OD-2026-12-23-13；`docs/design/gen2/admin-settings-capability-policy-2026-12-23.md`） | 读 `os.Getenv` 判限额；自开 `feature_flags` 表；把消费方策略 DTO/默认/校验放进 policysettings；新增 `runtime_policy` 引用或第二份策略 key 字面量 |
| `mail` | 出站投递（transport `Sender`）、收件域名白名单准入（`EmailAllowed`，fail-closed）、投递日志 `email_logs` 唯一写与 90 天保留（lease 下清理） | 域内自调 SMTP；自写 `email_logs`；自判域名白名单；自做 90 天清理 |
| `skills` + `tools` | skill 目录、工具契约与调用、catalog 制品 | 域内第二份工具清单；按字符串路由工具 |
| `agentgateway`（2026-12-23 已按标准能力包形状落地） | 审批 / 令牌 / 归属校验这条能力轴的合同与实现（会话、审批、幂等、owner 校验）；**已落地形状**：`api/` 契约面（`contract.go` / `deps.go` / `errors.go` / `contracttest/`）+ 域根 `facade.go` + `module.go` + 不变量子包 `token/`（凭证轴：HS256 编解码 + 平台认证顺序 + 归属规则）+ `surface/http/` 适配面（handler / approval / ownercheck / platform） | 域根直握 HTTP 传输与 `ServeHTTP`；把外部网关代理逻辑当能力包规则自造第二份 |

**【已落地·2026-12-23】`capability/agentgateway` 的归属**（原 2026-12-22 登记的【待裁定】项已由实现取代；落地形态与被放弃的口径详见 `docs/design/gen2/open-decisions-2026-12-23.md` 的 OD-2026-12-23-01）：

- **【旧·病灶】（整改前的事实，保留作历史）**：该包**没有** `api/`、**没有** `facade.go`、**没有** `module.go`；域根 5 个生产 `.go` 全部 import `net/http`（整改前快照 `b68910e6b^`：`backend/capability/agentgateway/approval.go:10`、`config.go:13`、`gateway.go:11`、`ownercheck.go:7`、`tokens.go:10`），`backend/capability/agentgateway/gateway.go:180`（同快照）直接实现 `ServeHTTP`——**域根即 IO 适配面**。
- **已落地形态**（提交 `b68910e6b`）：按**口径 ①（补齐为标准能力包）**落地——`api/` 契约面（`contract.go` / `deps.go` / `errors.go` / `contracttest/`）+ 域根 `facade.go` + `module.go` + 新不变量子包 `token/`（凭证轴：HS256 编解码 + 平台认证顺序 + 归属规则）+ `surface/http/` 适配面（handler / approval / ownercheck / platform）。**域根 5 个生产 `.go` 全部迁走**，域根生产代码**不再 import `net/http`**（HTTP 只在 `surface/http/`）。**行为变更：无**（路由、状态码、请求/响应体形状、头白名单与剥离、审批 decide 四步语义、归属校验语义、TTL 默认值逐字保留）。**被放弃的口径 ②**（整体移出 `capability/`）——该包确在做能力包的事（审批、令牌、归属校验）且持有自有的表与语句（`backend/capability/agentgateway/operations/store/store.go:16`），缺的是**形状**而非**归属**。
- **导出面与接线**：有意建立新契约面（`api.Config` / `api.DelegationClaims` / `api.ApprovalClaims` / `api.ApprovalTarget` / `api.ApprovalBinding` / `api.ApprovalExpiry` / `api.PlatformError` / `api.OwnerIdentity` / `api.Deps` / `api.ErrApprovalExpired` / 三个状态常量 / `token` 子包导出），既有对外符号经 `facade.go` 别名与单行转发**保持可用**；`New(agentgateway.Deps{…})` → `New(agentgatewayapi.Deps{…})`（`Deps` 落在 `api/deps.go`，受 G3「端口仅组合根引用」约束，`facade` 不能别名）。**同域边已登记**：`agentgateway . token`（提交 `02154f348`，`backend/scripts/arch/dag.txt:64`）。**IO 名册仍不登记它**：整改后域根是**无 IO 的纯聚合**，IO 只在 `surface/http` 适配层（结构性排除）；登记适配层包名 `http` 会误伤各域的 surface——若将来确有域内 `internal/` 直连其 IO，应登记**能力根包名** `agentgateway`，不是 `http`。

**通用层准入判据**（新增抽象 / 门面 / 导出 interface 必须先过这一关，按性质判，不数调用方）：命中任一即可进通用层——① 该能力自有的、必须单点守护的不变量（幂等键唯一、账本单写、游标单调）；② 同一协议被多个域以相同形状消费（同构协议本身就是判据）；③ 真实复用且不携带任一消费方私有语义。

- 拒绝：不命中任何准入项；只服务单一消费者却夹带它的私有语义；"先加个门面，以后可能有人用"的预留式抽象；**只增不删的抽象**——新增门面必须回答"删掉或合并了哪一个"。

### 3.2 持久化样板与消费包边界（2026-12-19 收口：方言下沉 `foundation/sqldb`）

- **foundation 只放纯层/执行面**：`foundation/tx` 的 `Tx`/`Rows`/`DB`（`DB` = `Exec`/`Query`/`Atomic(func(Tx) error)`）与 `foundation/sqltext` 的 `Dialect`/`Rebind`/`Placeholders`/`IsUniqueViolation`；**唯一方言感知执行面是 `foundation/sqldb`**（`Open(conn *sql.DB, dialect)` 冻结方言，`*DB`/`*Tx` 实现 `tx.DB`/`tx.Tx` 并在 Exec/Query 内部自动 `Rebind`；pure codec：`BoolArg`/`BoolDecode`/`TimeText`/`NullableTime`/`ParseTimeText`/`EscapeLike`/`LockRow`/`TimeAfter`/`TimeBefore`/`IsUniqueViolation`/`DialectOf`）。G2 对 `foundation/` 的 `database/sql` 禁令改为白名单：**仅 `foundation/sqldb` 允许 import `database/sql`**；其余 foundation 包维持禁令，不建 `foundation/dbstorage`、`sqlkit` 或通用 Repository。`foundation/httpx` 收口后端 HTTP 纯字节层（`WriteJSON`/`WriteError`/`DecodeJSON`/`ParseIntDefault`/`ParsePageParams`/`ClassifiedCode`/`CSV 渲染与公式注入净化`），错误分类哨兵分支、`requireAdmin`、分页默认/clamp、嵌套信封留调用点。
- **store 不再有本地适配器模板**：删除各 store 的 `WrapSQL`/`sqlDB`/`sqlTx`、`Deps.Dialect` 与本地方言校验/别名常量，也禁止 store 直调 `sqltext.Rebind` 或自写 bool/time/锁方言分支（守卫 `G5-template`/`G5-rebind`/`G5-dialect` 硬红；唯一白名单：PG 专属 `pg_advisory_xact_lock` 调用点与 project 行锁双路径带 `//arch:allow-dialect-branch:` D4 特例注解，不下沉）。store 只声明 `Deps{DB tx.DB; ...}`，需要方言时 `sqldb.DialectOf(handle)`，语句写可移植 `?` 交句柄执行一次 Rebind；多语句写只用 `s.db.Atomic(ctx, func(tx tx.Tx) error { ... })`，无 `Begin`/`InTx`/`Commit`/`Rollback`、无嵌套 `Atomic`。历史时间列布局不动（D2）：承重定宽写入（assets/project/identity/mail/audit 等）保留注释清楚的最小本地写 formatter，读取统一走 `sqldb.ParseTimeText`。
- **数据库句柄只在装配根打开**：`assembly/` 在构造根按配置方言 `sqldb.Open(db, dialect)` 一次并共享句柄给同池 store；store 测试夹具用 `sqldb.Open(db, "sqlite")`，`pg_live` 用 `"postgres"`。`migrations/` runner 保持独立（D5）。
- **能力类代码严格放对应 capability 包**：authz/billing/task/assets/eventbus/generation/policysettings 等规则与表只归各自 `capability/*`；**业务域/消费包（如 `modules/canvas`）只留业务语义与编排**，不新建通用 DB/存储层、不复制别的 capability 规则；能力缺口改对应 capability 的 `api/` 合同与实现，再由 `assembly/` 注入。模块自己的 `store/` 只写本域表并同守规则；`canvas_commands` 的 `op_id` 只服务 canvas Command 语义，不扩成通用 task 幂等/租约。
- 细则与迁移对照：`docs/design/gen2/store-adapter-onboarding-2026-12-16.md`（2026-12-19 裁决变更节）；守卫口径：`backend/ARCHITECTURE.md`「Store 适配器归属与模板」。

### 3.3 消费包与能力包对齐（2026-12-17 裁决）

**消费端优先对齐能力包公开契约：能力包是供多个消费包共同使用的高层基座，消费包（`modules/*`）应适配能力包，而不是让能力包为单一消费方改形，也不在 `assembly/` 另造翻译 / 投影 / 缓存接线层。** 能力包对外暴露的能力不够时，**扩展的是能力包自己的 `api/` 合同与实现**（例如 canvas 等业务域消费生成侧 DTO 遇到缺口 → 扩生成侧/对应能力包的能力），不得在消费包另造等价类型，也不得把 `assets` 这样的业务能力包 DTO 下沉 `foundation/`。

判例 canvas ↔ identity：`Principal` / `AccessRequest` / `Capability` 是**业务中立的身份纯值词汇**，下沉 `foundation/identity`，`modules/canvas/api` 与 `capability/identity/api` 双方别名同一类型；`canvasapi.Authorizer` 与 `TargetAuthorizer.Authorize` 逐字一致，`identity.Module` 零适配器直注，`assembly/canvas.go` 用 `var _ canvasapi.Authorizer = (*identity.Module)(nil)` 固定。`foundation/` 只收业务中立纯值 / 底层公共契约（identity 词汇、`tx` / `sqltext` 纯层；更底层、被多消费方共用的 generation 侧共享契约才是候选），**不是 capability DTO 的投放处——assets 等能力包 DTO 留在各自 `api/`**。

对齐优先级，能上就不下：

1. **消费端对齐能力包契约（首选）**：端口语义、方法形状与 DTO 归属对齐能力包公开契约；能力不够先扩能力包 `api/` 合同与实现，再由 `assembly/` 注入。如 `assets` 还须提供按 scope（`canvasId` / project / `userId` 等）查询归属的能力；具体怎么 scope 由对应编排处决定，assets 不自认业务对象。
2. **零适配器直注**：能力包 `Module` 方法集已满足消费包端口时直接注入，并在 `assembly/` 加编译期断言；只有业务中立纯值词汇才考虑下沉 `foundation/<轴>` 并由两侧别名（identity 判例）。**禁止把 `assets` 等能力包 DTO 搬进 `foundation`。**
3. **薄转发端口**：能力包 DTO 留在能力包 `api/`，消费包在 `api/deps.go` 只声明自有类型窄端口，`assembly/` 只做 DTO 映射与单行转发；适配器里不得重算能力规则（计费 / 权限 / 幂等键 / URL 签发 / 模型能力事实），也不得加投影器、Grant 翻译或 TTL 缓存——那等于第二份实现或第二层接线器。
4. **反向消费（不建端口）**：能力包是消费方时，消费包只提供稳定门面。**`generation` 不直接与 canvas 相连**：后期 canvas 只通过 `task` 提交生成任务，`generation` 更底层（由 task / worker 驱动），canvas 不建出向 generation 端口。

- **模型内容口径**：模型目录、模型能力规格与默认值事实来自 `logicalmodel`（`Directory` / `Revision.CapabilitySpecJSON` / `DefaultOptionsJSON`）；`generation` 只消费规格做提交冻结与执行，不拥有模型目录。文档与代码统一按此口径。
- **禁止**：端口与能力包合同同义却另造等价类型；同一语义出现两份契约；在 `assembly/` 用适配器补能力包缺口；把业务能力包 DTO 下沉 foundation。
- **守卫**：`scripts/arch` 专项对齐检查**只提示方法、不判红**（`arch: observe: capability alignment: …`）：端口方法集与某能力包 `Module` 签名一致时提示直注 + 编译期断言；与某能力包 `api/` 合同接口同形时提示消费端对齐该能力包契约（DTO 留能力包、不足扩能力包、assembly 仅薄转发），不提示下沉 foundation；不匹配则静默。真正硬门仍是 G2 依赖方向、G3 端口引用面与 `api/` 种类白名单。

---

## 4. 后端：子包级 S1–S6 与目录形状

域包内部**不分 `domain/` / `application/` / `adapters/` 三层**，采用平铺子包。域根只允许三类条目：

```text
modules/<域>/
├── api/              # contract.go / deps.go / dto.go / errors.go / contracttest/
├── facade.go         # 只许别名 / 常量 / 单行转发（S4）
├── module.go         # New(deps) (*Module, error)，域的唯一构造函数
├── node/             # 不变量子包（平铺，名字 = 它拥有的那条不变量）
│   ├── node.go       # 门面：唯一门面文件（构造 + 本不变量的操作集转发）
│   ├── <轴>.go      # 一轴一文件：子包内按能力轴拆分的文件（modules 侧合法；判据是轴归属，不是文件数）
│   └── internal/…    # 实体、用例、算法
├── slot/  view/  write/  read/  edge/  submission/  refs/ …
├── store/            # 持久适配，单独一层，不属于 adapters/
└── surface/          # 适配面子包，一消费者一目录
    ├── http/
    └── agent/{tools,command}/
```

域根禁止出现 `domain/`、`application/`、`adapters/`、`ports/`、`shared/`、`common/`、`pkg/`、`utils/`。新增目录先回答：它是不变量子包、`store/`、还是 `surface/<消费者>/`？三者都不是，它不配占域级目录。

| 编号 | 规则 | 违规形态 |
| --- | --- | --- |
| **S1** | 一个子包**有一个门面** `<sub>.go`（唯一构造入口 + 本不变量的操作集 + 必要值类型）；子包内**可按能力轴拆多个文件（一轴一文件——判据是轴归属，不是文件数）**；导出方法与 interface 必须同属一条能力轴、一种失败语义。**capability 侧门面外禁导出；`modules/` 侧允许每轴一文件**（守卫口径 `backend/scripts/arch/g1_export_surface.go:127`） | 跨轴导出、双向 interface（既当需求方又当提供方）、第二个构造函数、门面里出现分支或业务规则 |
| **S2** | 内脏全部放 `<sub>/internal/**`，由 Go 编译器隔离，兄弟包 import 直接编译失败 | 把实现摊在子包根，兄弟互读 |
| **S3** | 禁建 `internal/shared` / `common` / `pkg` / `utils`。值对象归值域子包（如 `node`），出域形状由拥有它的子包声明 + `api/dto` 别名 | 用"共享包"代替值对象 |
| **S4** | `facade.go` 只许别名 / 聚合嵌入 / 常量 / 单行转发：无 `if` / `switch` / 循环，无可变状态，无生命周期与缓存 | 门面里写业务、加"顺手"便利方法 |
| **S5** | `New(deps Deps) (*T, error)` 是唯一构造入口；`Deps` 字段数 = 真实外部能力条数；禁依赖袋、变参、可选依赖 | `New(repo, admin, access, features)` |
| **S6** | 改一个子包，同域其他子包文件命中 = 0（`api/` DTO 变更需显式标注"契约变更"）；命中的唯一例外写进 PR 说明 | "读面被写核拉动" |

### 4.1 门面边 vs 端口边（同域子包之间）

只问一句：**"单测里我需要伪造它吗？"**

- **不要 fake** → **门面边**：在 `internal/` 实现里 import 兄弟门面 `<sub>.go`，只调它对本不变量的操作，只在函数内临时使用。
- **要 fake**（有 IO、有状态、有生命周期、需注入失败路径、多实现）→ **端口边**：在自己 `Deps` 声明一条能力轴上的窄接口或函数值，由装配注入。

三条红线（两种边都成立）：**门面文件不 import 兄弟**（**capability 专属硬判**：`backend/scripts/arch/g5_subpackage_discipline.go:214` 的 `!isCapability` 短路对 `modules/` 放行）、**`T` 的字段不持有兄弟实例**、**内脏（`internal/`）不外露**。另禁类型断言穿透（`x.(*other.T)`）。

分层粒度：门面文件 `<sub>.go` 零兄弟 import（只校验 deps + 转发；**capability 专属**，`modules/` 放行）→ `internal/` 按 DAG 白名单在函数内临时 import → 状态层任何位置都不持有兄弟实例。三层同时成立。

**DAG 白名单模板**（canvas2 已验证，其他域照此形状自定并写进守卫）：

> **模板边与「门面零兄弟 import」不在同一层级，不冲突**：模板里的 `view→node`、`read→view`、`refs→node,slot` 等是**同域门面边**——落在 `internal/` 实现里（函数内临时 import）是白名单内的合法形态；落在 `modules/` 子包根门面上时，capability 专属的「门面零兄弟 import」硬判对 `modules/` 放行。模板回答的是「**哪条同域边合法**」，不是「门面可以随便 import 兄弟」。

```text
允许： view→node,store  slot→node  refs→node,slot  edge→node,slot
       submission→node,view,refs  write→node,slot,refs,store  read→view,submission,edge,store
       lifecycle→（无兄弟边，仅 api）  subscribe→（无兄弟边，仅 api）
       resourceref→node  writeback→node
禁止： view→write/submission/read   submission→write   node→任何同域子包
       store→业务子包/node   refs→edge/view/write   任意子包→facade.go / 兄弟 internal
```

**本模板是形态示例，登记真源是 `backend/scripts/arch/dag.txt`。** 该文件现登记 25 条同域边（`identity` 与 `billing` 各 1 条 + `canvas` 23 条），表头作用域已从「`internal/` code」扩到「`internal/` 代码域 + 子包根域」（`backend/scripts/arch/dag.txt:4-8`）——**子包根→兄弟的边现已被硬判**：仓库级 G5（`backend/scripts/arch/g5_subpackage_discipline.go:363` 查真源）、仓库级 observe 通道与 canvas 域内守卫（`backend/modules/canvas/internal/archguard/archguard_test.go:37` 读同一份登记表）读的是**同一张表**，**登记表缺失即 fail-closed 判红**（提交 `538cf6c85`）。模板里的 `slot→node` 已是**生产边**（槽位 Kind 词表归位声明轴，提交 `5fe0fca24`），登记条目在 `backend/scripts/arch/dag.txt:63`——模板只是形态示例，**不是边表**，增删边只改登记表。

> **【已落地·2026-12-23】§4.1 模板与实际 DAG 的对齐**：原两条候选口径中采用**口径 ①**（改文档对齐现状 + 指明登记真源），并把 canvas 的实际同域边**逐条登记进唯一真源** `backend/scripts/arch/dag.txt`（提交 `538cf6c85`）。模板此前缺 `write→refs`、缺 `read→view`，缺 `resourceref` / `writeback` / `subscribe` / `lifecycle` 四个子包——这些形态现已作为 canvas 的**登记边**落在真源里（`backend/scripts/arch/dag.txt:29-62`）。`writeback → write` 是**生产边**（提交 `22c0cd2c9` 引入：`backend/modules/canvas/writeback/writeback.go:22` 的 `"bashart/backend/modules/canvas/write"`），此前「只出现在测试文件」的记述**已被证伪，在此订正**；它现已登记（`backend/scripts/arch/dag.txt:53`）。`subscribe → write` 仍**只出现在测试文件**（`backend/modules/canvas/subscribe/subscribe_test.go:14`）——测试文件不参与同域边硬判（`backend/modules/canvas/internal/archguard/archguard_test.go:611` 的 `isTestFile`），该边**未登记、也未被判红**。

> **【已结项·2026-12-23】canvas 域内的第二份同域邻接表 + 新增生产边无处登记**：提交 `538cf6c85` 已把**真源收敛到 `backend/scripts/arch/dag.txt` 一份**——canvas 域内那份平行邻接表（Go 侧的 `importWhitelist` map）**整块删除**（不是改名、不是换形），域内守卫改为从仓库级登记表读取，**缺失即 fail-closed 判红、坏行也判红**（`backend/modules/canvas/internal/archguard/archguard_test.go:35` 的 `sharedDAG` 读 `scripts/arch/dag.txt`，`:37` 定位登记表）。真源表头作用域已扩到「`internal/` 代码域 + 子包根域」，canvas 新增 23 条同域边、连同原有 2 条共 25 条（`backend/scripts/arch/dag.txt:29-62`）。**一个表三个消费者**：仓库级 G5 硬判（`backend/scripts/arch/g5_subpackage_discipline.go:363`）、仓库级 observe 通道（`backend/scripts/arch/g5_observe_advisory.go:361`）、canvas 域内守卫（`backend/modules/canvas/internal/archguard/archguard_test.go:96`）。台账 **DEBT-CANVAS-AX-05** 随之结项（`docs/design/gen2/technical-debt-ledger.md`）。

白名单内的边 = 允许门面边；白名单外的兄弟能力不是"不能用"，而是必须走端口边。

> **2026-12-17 裁决新增 `constraint` 子包**（节点参考/关联关系字段的声明驱动纯求值引擎）：`constraint→node,slot`，`write→node,slot,constraint,store`；`view/read/refs/submission/edge` 不 import `constraint`。规则声明仍在 `node`（`Field.Ref` + `offers`），`slot` 只做槽位值模型。详见 `docs/design/gen2/canvas-reference-constraint-module-2026-12-17.md`。

其他子包约束：子包**不得缓存跨请求状态**（显式声明的缓存子包除外）；`T` 字段只能在 `New` 内初始化且是不可变引用；默认方法可并发调用，非并发安全必须在 `New` 上方注释声明；错误只返分类化错误，底层错误必须 `fmt.Errorf("%w: …", ErrXxx)` wrap 后再返回，调用方用 `errors.Is` 判类型，不解析字符串。**错误卫生另有机器硬门**（后端；行为描述与落点见 `backend/ARCHITECTURE.md`「G1–G8 之外的同族硬判」段）：禁对 `*.Error()` 做字符串匹配、禁直接 `err ==/!= Err*` 判哨兵；调 `errclass.Code` 的域，其 `api/errors.go` 的 `Err*` 哨兵必须由 `errclass.*` 构造（裸 `errors.New` 会让 `errclass.Code` 返回空串）。

---

## 5. 三种边：只有三个实现边落点

| 边 | 定义 | 允许去哪 |
| --- | --- | --- |
| **契约边** | A 只 import B 的 `api/` | 跨域唯一合法边；同域子包之间不走契约边 |
| **注入边** | 装配层把 B 的实现适配成 A 声明的接口，作为构造参数交给 A | 只在 `assembly/`、本域 `surface/`、本域 `store/` |
| **实现边** | A 直接 import B 的实现或用 B 的具体类型（`B.New()`、`*B.Module`） | **只有三个落点**：`assembly/`、`surface/`、`store/` |

一句话：**契约边是"我要什么"，注入边是"谁来满足"，实现边是"我知道你是谁"**——前两个能拆，第三个拆不动，所以实现边不许进任何业务代码。不设 `adapters/` 大杂烩目录：什么都往里的适配目录半年后就会长成第四种 Host。

**端口只收自有类型**：端口参数里不得出现 `task.Input`、`generation.Input`、`eventbus.Frame` 这类外部类型；外部能力泛化后要改的只有适配器。**例外（§3.3 对齐）**：仅业务中立纯值词汇已下沉 `foundation/<轴>` 时，消费包与能力包双方别名同一类型不属于"外部类型"（identity 判例）；**能力包业务 DTO（assets 等）留在能力包 `api/`，不下沉 foundation**。也禁"按消费方分支"的 switch 改变写语义（`Surface` 只用于回执标注与事件，不作权限依据）。

**接线只统一字节布局**：`Envelope` / 帧格式 / 序列化可跨 adapter 共用；"不可解析 / 不支持 / 已失效"等失败语义必须留在各域调用点，不得为了"统一"压成单一 `ErrInvalid`。

---

## 6. 守卫：第一天就有，零 baseline

新项目没有存量，也就没有豁免。阈值只能通过显式 PR 修改，并写明"为什么这个数字必须变大"；做不到的登记债务条目，不写"以后会重构"。

| 检查 | 拦什么 |
| --- | --- |
| 导出面形态 | 导出符号按能力轴归类：跨轴导出、双向 interface（既当需求方又当提供方）、第二个构造函数、门面内有分支或业务规则 → 失败；符号 / 方法 / 接口计数只出报告，不作闸门 |
| `New` / `Deps` 形态 | `New` 只有 1 个参数且为本包 `Deps`、禁变参 / 可选依赖（**capability 专属**：`backend/scripts/arch/g4_no_global_state.go:50` 的 `strict` 闸门）；`Deps` 每个 interface 只含一条外部能力轴；禁 `init` 后置注入 / `SetXxx` 注入（**所有域**）；**func 字段依赖袋只作 observe**——评审触发线，**不判红**（`backend/scripts/arch/g4_no_global_state.go:109`） |
| 声明完整性 | 字段表、操作面声明、IO 能力名册、装配清单与实际实现一致；同一形状出现第二份等价清单 → 失败 |
| 跨端清单生成链 | 清单两边各写一份；生成物与真源不一致；前端出现 `path:` 字面量；`ui/` 或 `model/` 出现 key→文案/控件映射表或 `key === '<声明字段名>'` 分派 → 失败 | `go test ./node`（逐字节陈旧检查）+ `web/scripts/guard.mjs` 的 `declaration-mirror` |
| 同域 import 白名单 | 子包 `internal/` 只能 import DAG 白名单内的兄弟门面；门面文件零兄弟 import（**capability 专属**，`modules/` 放行） |
| 门面边 / 端口边分流 + **IO 能力名册** | `Deps` 若是兄弟纯值类型 → 应改门面边；`T` 字段若是兄弟具名类型 → 两种边都禁；名册内的 IO 门面（碰库、网络、账本、上游者）被直接 import 调用 → 失败。**名册成员（共 11 个；真源 `backend/scripts/arch/g5_subpackage_discipline.go:36` 的 `ioRoster()`）**：`store` / `billing` / `assets` / `task` / `generation` / `audit` / `eventbus` / `policysettings` / `identity` / `db` / `sql`。**名册是硬接线**：`internal/` 直接 import 名册上的能力即红；**DAG 登记不能授权 IO 能力**（登记进 `backend/scripts/arch/dag.txt` 也不豁免）；**新增 IO 包必须同步登记名册**，否则漏判的是新增项。**【覆盖面缺口·如实登记】** `payment` / `mail` / `provider` / `protocol` / `storagequota` / `channeladmin` / `announcements` / `logicalmodel` / `affiliate`等 IO 能力包**当前不在名册**，其 `internal/` 直连 IO 只由 DAG 白名单兜底、不受名册硬接线。**`agentgateway` 不在名册不是覆盖面缺口**：整改后其域根是无 IO 的纯聚合（IO 只在 `surface/http/` 适配面），结构性排除在名册之外；若将来其 `internal/` 直连 IO，应登记**能力根包名** `agentgateway`（不是 `http`）——见 §3.1 与 `docs/design/gen2/open-decisions-2026-12-23.md` 的 OD-2026-12-23-01 |
| 跨域 import 图 | 只允许 `A → B/api`；禁 `A → B` 的任何非 `api/` 子包 |
| 禁轮询（前端 G37 / 后端 G8，2026-12-17 追加） | **进度/状态变化一律消费 eventbus / SSE 订阅，不做定时拉取**。前端生产代码 `setInterval` / `refetchInterval` / 自递归 `setTimeout` 即红（roster 只收纯本地 UI 时钟：`app/auth-scene/hooks/use-verification-countdown.ts`）；后端 `capability/`、`modules/` 非测试文件 `time.NewTicker/Tick/After/NewTimer/AfterFunc` 即红（唯一 roster：`capability/generation/polling/` 上游 provider 状态轮询机）。`foundation/`、`assembly/`、`migrations/`、测试文件不在后端规则范围 |
| 消费包-能力包对齐（advisory） | 消费包端口与能力包 `Module` 方法集同形 → 提示直注 + 编译期断言；与能力包 `api/` 合同接口同形 → 提示消费端对齐该能力包契约（DTO 留能力包、不足扩能力包、assembly 仅薄转发；**不提示下沉 foundation**）；只出 `arch: observe` 方法提示，不判红 |
| blast radius | 命中兄弟子包 = 0；命中 `api/` = 需标注 |
| 单包可构建 | 每域独立 job `go build && go test ./modules/<x>/...`；能力包同理 |
| 目录黑名单（后端） | 域根无技术分层目录；子包内无 `shared` / `common` / `pkg` / `utils`；**递归任意深度**扫描（`backend/scripts/arch/g5_subpackage_discipline.go:149` 的 `g5BlacklistDirs`） |
| 目录黑名单（前端） | **任意深度档·已落地**（2026-12-22 首批 `006005178`；**2026-12-23 起 8 名全部 `scope: 'any'`**，提交 `eba2b3ab6`）：**一份声明、同一批 8 个目录名**（`domain` / `application` / `adapters` / `ports` / `shared` / `common` / `pkg` / `utils`，**未增删改名、无豁免名单**），每条一条作用域——现全部 `any` 档（**域根 + 子包内任意深度**都判；声明在 `web/scripts/guard.mjs:1941` 的 `FORBIDDEN_DIRS`，递归 walk 在 `:2049` 的 `walkForbiddenDirs`，命中判定在 `:2054`）。**【已裁决·A】锚点 = 真实域根 / 包根**（2026-12-22 用户拍板；实现提交 `da8a38987`）：① **锚点集合** = `features/<x>/`（业务域层）+ `capabilities/<x>/`（能力包层）+ **显式登记的** `app/auth-scene/`（§7.12 把它与业务域同等看待）；域根集合**声明驱动**——标了 `role: 'domain-root-parent'` 的层，其**每个一级子目录**各算一个域根 / 包根（**扫描派生，不硬编码名字清单**），声明在 `web/scripts/guard.mjs:1970` 的 `SRC_LAYERS`、派生在 `:2029-2044`。② **架构自身登记的分层位置不按目录名判红**：`web/src/shared/`（§7.1 登记的合法层）、`services/`、`lib/`、`foundation/`、`i18n/`、`styles/`、`app/`（整体，含 `app/adapters/`；§7.12「适配器只落 `app/`（或 `services/`）」条）、`capabilities/`（整体）；`features/*` 可依赖 `shared` 与 `foundation` 端口类型见 §7.13 的依赖方向条。③ **新增硬门**：`web/src/` 下一级目录**必须属于已登记的分层清单**（`app` / `capabilities` / `features` / `foundation` / `i18n` / `lib` / `services` / `shared` / `styles`，**`contracts` 已从清单删除**），清单外的目录即红（防止新增顶层目录绕过全部 G8 检查）；清单**与锚点集合同源**——由 `web/scripts/guard.mjs:1970` 的**同一份** `SRC_LAYERS` 派生（清单名派生在 `:1997`，硬门在 `:2000-2013`），不手抄两份。④ **`web/src/contracts/` 该目录已不存在，守卫侧登记**已清理**：原规划外单文件层唯一文件 `drama-limits.ts` 已归位 drama 域并改读后端生成物（提交 `6568f5444`），归属随之裁定为**并入对应域**；**守卫侧登记已删除**（提交 `8086195f5`）——`SRC_LAYERS`（`web/scripts/guard.mjs:1970`）里已无 `contracts` 条目。**该目录若被重建，`G41` 直接判红**（顶层目录必须属于已登记分层清单；硬门 `web/scripts/guard.mjs:2000-2013`，报告点 `:2009`），**无豁免**；**`G41a`（待裁定层 observe）机制保留**（observe 通道 `web/scripts/guard.mjs:2015-2026`，登记于 advisory 表 `:223`），当前清单**无待裁定层**故不触发——**登记 ≠ 豁免**，但此处已无登记项。⑤ **零业务代码迁移、零 import 改写**（这是改锚点与加顶层清单带来的性质，不是重命名消名）；**G8 扩锚点后新增命中存量目录 0 个**。⑥ **原「把 4 条 `scope: 'root'` 改成 `'any'`」的候选口径已消解**：该端口声明目录已先行消名为 `web/src/features/admin/model/axes/`（提交 `eba2b3ab6`），不再命中 `ports` 黑名单名；目录形态登记在 `web/scripts/guard.mjs:1013` 的 `PORT_AREA_NAMES.dir`，G8 夹具见 `web/scripts/guard.test.ts:1028-1029`（`model/axes/` 不判红）与 `:1039-1045`（`model/adapters/` 任意深度判红） |
| 前端 feature 入口 | 只允许 `import "@/features/x"`（`index.ts`），禁 `@/features/x/internal/*` |
| 子包文件级性质判定 | 子包根（非 `internal/`）不得 import `net/http`——**唯一豁免是传输中立的 `http.SameSite*` 值引用**，按该文件实际选择器判定，不按路径或文件名猜；生产 `.go` 的 **SQL 语句字面量只住 `store/`**（豁免 `store/`、`surface/`、`migrations/`、生成器目录与测试文件）；命名像生成物的文件（`generated.go` / `*_gen.go` / `zz_generated*.go`）必须带 `// Code generated … DO NOT EDIT.` 标记，否则等于允许「手写的第二份生成真源」。**已知缺口**：语句常量住在 `store/`、但**引用与执行仍留在不变量层**这一形态**尚未被覆盖**，登记为待补守卫（细节见 `backend/ARCHITECTURE.md`） |
| 同域邻接表唯一真源 | 唯一真源是 `backend/scripts/arch/dag.txt`；包内不得另建等价邻接表。**已落地（提交 `538cf6c85`）**：该表现登记 25 条同域边（`identity` 与 `billing` 各 1 条 + `canvas` 23 条），表头作用域已从「`internal/` code」扩到「`internal/` 代码域 + 子包根域」（`backend/scripts/arch/dag.txt:4-8`），**子包根→兄弟的边已被硬判**；canvas 域内那份**平行邻接表已整块删除**（Go 侧 `importWhitelist` map），域内守卫改为读**同一份**仓库级登记表（`backend/modules/canvas/internal/archguard/archguard_test.go:35`），**缺失即 fail-closed 判红、坏行也判红**。**一个表三个消费者**：仓库级 G5 硬判、仓库级 observe 通道、canvas 域内守卫。**语义收紧（如实登记）**：旧白名单预授权但**未被使用**的 `read → node` 不再预授权（`read` 实际只依赖 `api` 与 `view`），未登记的同域 import 依旧判红。**代价（如实登记）**：canvas 域内守卫现在依赖仓库级数据文件 `scripts/arch/dag.txt`——整目录单独外协时须把登记表一并带走，否则守卫 fail-closed 判红（这是「只有一份真源」的必然代价；另一条路就是留两份表＝本轮修掉的违规）。台账 **DEBT-CANVAS-AX-05** 与 `D-TIGHT-05` 随之结项 |
| 子包 observe 通道（只报不拦） | `G5-OBS-*` 六类**迁移面候选**：子包门面轴归属 / 域根 `module.go` 轴归属 / 一文件多能力轴候选 / 域根多余根级文件 / 一文件多轴（子包根第二门面文件）/ 同域边未登记与第二份邻接表。措辞一律「候选」，**永不产生 Finding、永不改退出码**；id 唯一真源是 `backend/scripts/arch/g5_observe_advisory.go:53-60` 的常量块，后端每次运行都跑（`backend/scripts/arch/main.go:70`）。**判据统一为「词表口径」**（`g5_observe_advisory.go:27-33`）：同一 union 的并列词项（`Domain` / `Kind` / `Control` / `OptionsSource` / `RefKind`）**算一条轴**，只有承载**多于一条互不相同**的业务能力轴（各有独立失败语义 / 独立生命周期 / 独立具名状态字段）才报——**文件内部的引用连通性不是判据**。**四条轴规则按「角色」分区**（`g5_observe_advisory.go:35-43`）：门面 → `SUB-FACADE` / 子包其余文件 → `SECOND-FACADE` / 域根 `module.go` → `MODULE-PURITY` / 其余生产文件 → `MULTI-AXIS`，**同一文件只由一条轴规则报告**。**命中面（2026-12-22 实跑 `go run ./scripts/arch`）**：`SUB-FACADE` 78 / `MULTI-AXIS` 3 / `DOMAIN-FILES` 11 / `DAG-SOURCE` 17；`SECOND-FACADE` 与 `MODULE-PURITY` 为 **0**——**这是「判据窄 + 作用域窄」的正常结果，不是坏掉的规则**（前者作用域排除门面文件、当前唯一混两词表的生产文件恰好是门面；后者作用域只有域根 `module.go`，而域根只声明 Deps / handle 记录、永不含词表） |
| 轴声明 observe 通道（只报不拦，2026-12-23） | 轴归属的**唯一登记处 = 承载单元的文件头**：`// axis: <轴ID> | root: <锚符号>`（`// axis: none` 亦为合法声明）。**不建中心映射表**——那与文件头构成第二份真源（§2.1）；包文档里的「文件 → 轴」清单同样禁止。**判定单位两套**：capability 不变量子包**一子包一轴**（声明写在门面 `<sub>.go`，子包内其它生产文件不另声明）；modules 域内实现文件与 `api/` 契约面**一文件一轴**。实现 `backend/scripts/arch/g5_axis_declaration.go`，id 唯一真源是 `backend/scripts/arch/g5_observe_advisory.go` 的常量块。六类**迁移面候选**：声明缺失（含写了但解析不了）/ 同一轴被多个单元声明 / 锚符号不在本单元（capability 锚 scope = 门面包，**不含 `internal/`**）/ **同一包内**锚符号被两个轴声明（**跨包同名不报**）/ 一个文件写了多条声明 / **新增 api 契约文件缺声明**（`G5-OBS-AXIS-API-UNDECLARED`；存量冻结清单 `backend/scripts/arch/api-axis-legacy.txt` 内的存量 api 文件不报）。措辞一律「候选」，**永不产生 Finding、永不改退出码**；判据全是性质，条数只作命中面统计。**`api/` 目录只校验已有声明行、存量缺声明不报、不判红**——**存量冻结不硬拆、增量一轴一文件（新增 api 文件须带 `// axis:` 行或 `// axis: none`）、机会式偿还**（2026-12-23 拍板，落地 OD-2026-12-23-09 裁定 3 / 4；分流取证清单见 `docs/design/gen2/api-contract-axis-split-2026-12-23.md`，其 §一 ~ §四 是取证记录，不是待办 backlog） |
| G1–G8 之外的同族硬判 | 出站 URL 校验 / 脱敏词表 / SQL 表归属 / 错误卫生四类硬判，以及 2026-12-23 追加的 policysettings 消费方契约冻结 / 策略 key 单一真源 / `runtime_policy` 引用冻结三条**已实现且会判红**，但不在「八条守卫」表内；**id 与判据的唯一真源是 `backend/scripts/arch/rule.go:59` 的 `rules()`**，行为描述、落点与三份冻结台账指针见 `backend/ARCHITECTURE.md`「G1–G8 之外的同族硬判」段（规则 id 不在本文件维护第二份清单） |
| 后端守卫运行入口（呈现口径） | `go run ./scripts/arch` 跑静态扫描；**G7 未传 `--isolated` 时在扫描表里印 `SKIPPED (--isolated runs it)` 而不是 `0`**（`backend/scripts/arch/rule.go:107` 的 `ruleStatus`）——G7 要逐包起 `go build` + `go test -race`，静态扫描跑不了，**没跑 ≠ 跑过且通过**；`--isolated` 才真跑并印真实计数（目标数按 `--scope` 过滤后再打印，`backend/scripts/arch/main.go:80`）。**规则清单从注册表派生**：`go run ./scripts/arch --list-rules` 打印注册表里的规则行后退出（`backend/scripts/arch/rule.go:120` 的 `listRulesLines`），**没有第二份手写 id 清单** |
| 元测试纪律 | 新增硬判规则必须自带「写错即红、删掉即绿」夹具，缺夹具即元测试红；**规则清单只从注册表派生**（后端 `backend/scripts/arch/rule.go` 的 `rules()`，前端 `web/scripts/guard.mjs` 的 `HARD_RULES`）——文档、注释与测试都不许手写第二份规则 id 清单 |
| 跨端数值清单镜像（`handwritten-limit-mirror`，**硬判**） | 跨端数值清单（限额表）的唯一真源是**后端生成物**；前端出现「**生成物派生键名 → 字面量数值**」的对象属性赋值即红（= 手写了第二份清单）。属性读取（`limits.maxConcurrency`）、解构 / 函数调用 / 模板串里的键名、字符串里出现的键名**不算**；生成物本体与 `generated/**` 下的文件**不算**。**键名集合运行时从生成物现场读出**——**守卫里不写死任何键名 / 数值** | 登记（硬判表）`web/scripts/guard.mjs:208`；使用处 `:1879`；键名派生 `:294`（`CROSS_END_LIMIT_ARTIFACTS`）→ `:302`（`CROSS_END_LIMIT_KEYS`），形态判定 `:324`（`LIMIT_ASSIGN_RE`）/ `:332`（`codeView`）/ `:396`（`findHandwrittenLimitAssignments`）；元测试 `web/scripts/guard.test.ts:1148`，负例夹具 `web/scripts/fixtures/violations/src/features/beta/model/handwritten-limits.ts` |
| 生成镜像 eol 覆盖（`G42`，**观测·不判红**） | 核对 `web/src` 下**实际存在**的 `generated/` 目录是否都被根 `.gitattributes` 的 `eol=lf` 规则覆盖；漏配 → Windows 上逐字节陈旧检查会误红。**只报告，不改 `.gitattributes`**（根配置是集成者的写域）；**advisory 不阻塞退出码**——要升硬门需另开批次 | 登记（advisory 表）`web/scripts/guard.mjs:224`；实现段 `:2071`；报告点 `:2162` / `:2184`；本条为 advisory 观测，**未带元测试夹具**（「缺夹具即元测试红」只对硬判生效） |

**IO 能力名册是显式清单**，新增 IO 门面必须同步登记，否则守卫会漏判。每个子包至少要有一条门面边用例 + 一条端口边 fake `Deps` 用例，证明两种边都写得出来、写错会红。`t.Skip` 即登记债务，不许静默放行。

---

## 7. 前端纪律

### 7.1 目录：按不变量切，不按技术层切

```text
src/
├── app/                 # 装配层：唯一认识全世界，按用例切文件；业务模块永不 import 它
├── features/            # 按业务不变量切域；域内再按不变量切子模块
│   └── canvas/{ui,hooks,model,api,messages/,index.ts}
├── shared/              # 无业务语义的端口 / 纯函数 / 注册表 / DTO
├── services/{api,<副作用>}/   # wire 合同 + IO 能力名册；不依赖 JSX / 路由 / UI 库
├── lib/                 # 纯函数、协议转换、设计 token
├── stores/              # 【规划存在、实现不存在】最小原子真源；真源实际落在各域 `model/store*.ts`（归属待裁定，见 `docs/design/gen2/open-decisions-2026-12-23.md` 的 OD-2026-12-23-04）
├── contracts/           # 【已删除·2026-12-23】原规划外单文件层；drama-limits.ts 已归位 drama 域并改读后端生成物（`6568f5444`），此行仅留痕
└── i18n/                # 唯一运行时内核 + codegen 注册表 + 门禁
```

域切分（12 域）：业务域 `canvas` / `creation` / `drama` / `ecommerce` / `workbench`；横切能力域 `agent` / `assets` / `tasks` / `skills` / `account` / `admin`；基础内核 `i18n` / `services` / `shared` / `lib`；装配层 `app/`（含 `app/auth-scene/`）。`shortplay` 已退役（2026-12-20 裁决，统一由 `drama` 承担），`skills` 与 `plugins` 合域，`admin` 按配置对象分组而非按页面切。

**【部分已裁定·2026-12-23】前端两个规划目录的归属现状**：`web/src/contracts/` **已裁定并落地**——原规划外单文件层的唯一文件 `drama-limits.ts` 已归位 drama 域并改读后端生成物（提交 `6568f5444`），**该目录已不存在**（归属口径 = 原四条候选里的①「并入对应 feature / 域」）；**守卫侧登记已清理**（提交 `8086195f5`）：`SRC_LAYERS`（`web/scripts/guard.mjs:1970`）里已无 `contracts` 条目——**该目录若被重建，`G41` 直接判红，无豁免**；`G41a`（待裁定层 observe）机制保留，但当前清单无待裁定层故不触发。`web/src/stores/` **仍待裁定**——它与 `contracts/` 同段登记的「规划存在、实现不存在」状态未变（各域真源实际落在各域 `model/store*.ts`，如 `web/src/features/canvas/model/` 下的 store 分片），**本轮不单方面裁定**，候选口径与倾向登记在 `docs/design/gen2/open-decisions-2026-12-23.md` 的 OD-2026-12-23-04，由集成者拍板后回填。**本文不另建未决清单表**，跨域未决项统一以该文件为载体。

### 7.2 feature 内部六层

```text
ui/ ──▶ hooks/ ──▶ model/ ──▶ lib 类型
 └────▶ api/ ──▶ services/api（wire 适配，端口边）
 └────▶ messages/（文案，纯数据）
index.ts ── 门面：只再导出窄接口
```

| 子模块 | 可依赖 | 禁止 |
| --- | --- | --- |
| `ui/` | 本域 `hooks/model/api/messages`、`shared` | 跨域 `ui`、直接 `services/api` |
| `hooks/` | 本域 `model/api`、`services` | 本域 `ui`（反向）、跨域 |
| `model/` | `lib`、`i18n` 类型 | `ui` / `hooks` / `api`（保持纯） |
| `api/` | `services/api`、本域 `model` | 业务规则、第三方协议细节 |
| `messages/` | 无 | 逻辑、跨域 import |
| `index.ts` | 本域各层 | 内联实现、业务逻辑 |

### 7.3 跨域依赖：门面边 vs 端口边

同样只问"单测要不要 mock 它"。

- **门面边**：直接 import 兄弟 feature 的 `index.ts`，只用其导出的纯类型 / 纯函数 / 常量，只在函数体内用（如 `canvas` 读 `assets` 的 DTO）。
- **端口边**：在自己模块声明 interface / props，由 `app/` 注入。**IO 能力名册**：`fetch` / `localStorage` / 路由跳转 / 媒体 SDK / 第三方 API 出现在业务模块即判端口边。
- **禁止**：`features/B/ui/xxx` 这类深层路径；capability 域之间直接 import（统一经 `shared` 端口 + `app/` 装配）。

### 7.4 真源 / 视图 / 投影

- 真源最小化为不可再分的原子（服务端实体、表单字段原子、`entity` 归一化切片）；视图 = selector / 派生 selector / 渲染结果；**派生视图不写回真源**，不存"整份文档 / 整份表单快照"造成双真相。
- 选中态、手工连线、临时高亮是**本地投影**，不入库、不进导出、换设备不保证还原；服务端事实才是真相。
- 跨域引用经**一个**归一模块收敛成标准 ID / DTO，各 feature 不重复解析。
- **唯一读取口径**：配置默认值只经单一门面按固定顺序合并，禁止散落 `?? 'default'` 硬编码；协议下发即事实源，不在前端另写常量表。

### 7.5 技术栈（已裁决，不再讨论）

- **基础**：React 19 + TypeScript strict + Vite；路由集中在 `app/router*`，页面不自建路由守卫。
- **UI**：**Radix + shadcn 通吃工作台与高密度后台**，不引入 Ant Design，也没有"后台切 AntD"的例外。表格 `TanStack Table`，表单 `react-hook-form` + `zod`，图标只用 `lucide-react`，样式 Tailwind 4 + CSS 变量 token。**禁止**：先 AntD 起量以后换、shadcn 为主后台偷引 AntD、保留"整体切 AntD"的开关。
- **统一设计系统 + 深浅双主题（2026-12-14 裁决）**：全应用（canvas、workbench、drama、后台）只有一套 token，落在 `web/src/styles.css`（`:root` light / `.dark` dark / `@theme` 导出），画布语义变量同文件以 `--canvas-*` 前缀追加；主题状态只由 `app/providers/theme-provider.tsx` 持有（`light` / `dark` / `system`），首屏用 `index.html` 内联脚本防闪。**禁止**：feature 自建主题 store 或第二套变量、组件里手写主题分支（只用 `dark:` 变体与 token）、`data-theme` 与 `.dark` 两套机制并存、主题切换 reload 页面。切换主题不得丢画布状态（草稿、缩放、选中）。动效统一用 `motion` + CSS，不引第二套动效库。
- **2026-12-19 视觉框架 1:1 移植与最终裁定（直接用户指令）**：允许自托管 Fontsource 字体、`tw-animate-css` 的 CSS keyframes、以及为 legacy 控件所需的 `class-variance-authority` / `clsx` / `tailwind-merge` / `radix-ui`；仍不引第二套 JS 动效引擎。**最终裁定**：① **不引入 `antd` / `@ant-design/*`**，统一用 Radix 原语（含真 `Select`、`Slider`、`Tabs`、`Table` 等）+ `cva` 补齐控件；② **不保留右下角悬浮 Agent 球**（面板仅保留宿主快捷键 `Ctrl/⌘+J` 与显式入口）；③ **不开放第三方品牌/厂商/头像图标库例外**（不引 `@lobehub/icons`、`@ant-design/icons`、`@dicebear/*`），仅使用 `lucide-react` + 可配置的品牌 logo 资源；④ 批准基于现有 `motion` + `--bc-*` token 重写 Aceternity 质感原语（`SpotlightSurface`、`HoverBorderGradient`、`CometCard`、`FloatingDock`）并将 `motion`（`LazyMotion(domAnimation, strict)` + `MotionConfig reducedMotion="user"`）扩至顶栏/首页/Agent/欢迎页；⑤ 重型专项引擎（TipTap、CodeMirror、Streamdown/Shiki、Recharts、Vidstack、Three/R3F、Pixi-Live2D、Excalidraw/tldraw）暂不预装，待对应真实业务端口落地时按需动态 `import()`，不进首屏；⑥ **1:1 视觉验收基准定为 `legacy dark` vs `target dark`**（同时保留 target 的 `light` / `dark` / `system` 三档切换）。主题动画只在 `app/providers/theme-runtime.ts` / `theme-provider.tsx` 内编排，不新增第二套主题状态；架构、IO、i18n、Query 隔离与 G37 禁轮询规则原样保留。
- **状态**：服务端态归 `TanStack Query`（key 带 user scope）；跨 feature UI 态归 `Zustand`；大对象/草稿归 `localforage`，小配置归 `localStorage`，三者不互换。UI 必须区分"本地已存"与"服务端已存"。
- **HTTP**：单一 `http` 门面统一解包信封；页面不 `axios.create`、不访问 `.data.data`；失败按机器可读 `reason` 分支；取消语义保留。
- **依赖准入四问**：谁消费（真实复用且不携带业务私有语义，或全应用基础设施）？为什么不能手写？谁维护（CLI 不进 dependencies）？静态成本（不进首屏 modulepreload 图，体积进基线）？新增依赖必须同批提交台账与体积对比。
- **编辑器**：富文本 tiptap、代码/JSON CodeMirror，按字段类型分派，同一场景不得并存两套。

### 7.6 资源与加载

- **唯一稳定 HTML**：只有一个 `index.html`，只含 meta、paint 前主题脚本、critical CSS、`<div id="root">`、启动脚本。首屏黑底 + 发丝进度，避免白屏闪烁。
- hash 产物 + vendor 分组，不设递归合并 vendor group；T0–T5 分级加载，**字节下载与 API 提前，模块求值仍在 gate 后**；当前路由优先，非当前路由延后或按画布态取消。
- 重型运行时（ffmpeg / mediapipe / live2d / 引擎）一律**交互或可见性触发**，禁止入口 `preload="auto"`；画布内核不 import 引擎具名类型。
- 失败恢复的捕获面覆盖 JS chunk、CSS、`<link>`、`<img>`，保留一次性守卫，chunk 失败不得循环重试。
- 部署层只给能力清单（hash 不变性、入口、深链回退），不在代码里假设具体厂商配置。

### 7.7 i18n

- 全应用**唯一**运行时内核（`src/i18n/`）：单一 locale 状态、`changeLocale` 唯一入口、chunk 加载器、`Intl` 格式化、`t()` 唯一出口。feature 不得自建第二个实例或自造 locale 状态。
- 文案随 feature 共置 `features/<域>/messages/<locale>.ts`，构建期 codegen 汇成唯一注册表（key 联合类型 + chunk 清单 + 对齐校验），运行时按"当前语言 × 当前区域 × 当前域"分发。
- **禁止模块级 `translate()`**（入口 gate 无法取消的根因）；文案与格式化在渲染期求值。
- **语言切换无 reload**：经 `languageChanged` 原地重渲染，页面状态（含画布、未提交表单）保留；目标语言 chunk 失败维持原语言并提示。
- 门禁零豁免：裸 key、模块级 `translate()`、缺 key、全语言聚合模块被生产 import、新增硬编码中文字面量未登记基线 → CI 红。缺 key 直接显示 key 字符串（`fallbackLng: false`），同步 `t()`。

### 7.8 画布重交互

- 手势期只跑**交互帧**并走帧预算调度，不在手势中逐帧提交；同帧脏区提交，只在手势结束/批次收尾落库。
- 性能档位 `auto` / `balanced` / `performance` 三档，切换必须带可见 `reason` 且允许用户手动回退。
- 冷热分区：cold 壳保留节点 `Handle` 与 hooks（装配结构不丢），`pinned` 节点强制留 hot 区。
- 媒体分类型队列：图片并发 4、视频 1、音频 1；每槽位 30s 超时释放（运行期资源阈值，报警与调度用，不作结构判据）；`pointerdown` / `focus` 可抢占；视频离屏暂停但保留用户播放意图。
- 变更事件带 `final` 批次收尾标志，按批次渲染；冲突 UI 一律给三项动作（采用服务端版本 / 保留本地草稿重试 / 导出未保存草稿），三项都二次确认 + `flight ref` 防重复提交。

### 7.9 每批收尾

类型检查 + 窄测试 + build + 全部守卫 + 体积对比。不跑全量、不做 E2E、不把未验证项写成"已通过"。**改一个 feature，其余 feature 应零命中**（`git diff` 前缀映射），例外须显式标"契约变更"。

### 7.10 单一职责：禁止一文件多职能（2026-12-14 裁决）

**诊断**：老项目的巨型文件不是"写得长"，而是**一个文件里混入了多种代码职能**。`pages/canvas/project.tsx`（3971 行 / 228KB）同时承担页面骨架装配、Provider 编排（resize motion / overlay）、左面板与短剧侧栏的条件编排、编辑器外壳、视口与节点渲染、手势与快捷键、取数与同步状态。行数只是这个结果的体温计，砍行数治不了病。

因此本规则**不设行数闸门**（按 §2.1，行数不是结构判据，只作观测），拦的是**职能混用**：

1. **一层一文件**：一个文件只属于 §7.2 六层中的一层（`ui` / `hooks` / `model` / `api` / `messages` / `index`）。跨层即红，与多少行无关。
2. **禁共现（按"对"判，机械可查）**：同一文件出现下列任意一对，即判"一文件多职能"——
   - JSX + IO（`fetch` / `localforage` / `localStorage` / 媒体 SDK）：容器与视图混居
   - JSX + 全局事件监听（`addEventListener('keydown' | 'pointermove' | …)` / `ResizeObserver` / `IntersectionObserver`）：交互规则混进视图
   - JSX + 状态仓创建（`create(` / `createStore(`）：真源与视图混居
   - JSX + 契约校验（`z.object(` / 手写 validator）：校验规则混进视图
   - JSX + 文案表（成组 locale 字面量）：文案混进视图
   - `model/` 文件 + React import；`api/` 文件 + 业务规则分支（成套 `reason ===` 编排）
   - 页面装配文件 + 具体业务规则（页面只做装配：路由、Provider、布局槽位）
3. **一个文件一个主导出 + 一套规则**：同文件可以放私有子组件（同一条不变量的呈现细节），但**不允许第二套业务规则**——第二个取数入口、第二套校验、第二套默认值合并、第二套快捷键/工具表，都算混入。
4. **拆分按不变量**：判据是"这个文件里有几条互不相干的能力/失败语义"，不是"切到 N 行"。禁止拆成 `components/`、`helpers/`、`part2` 这类碎片群——那只是把一锅混装分装成很多小锅，每锅还是混的。
5. **大小只做体检，不做闸门**：守卫输出 top-10 文件规模报告（行数/字节）；> 400 行的文件在评审里被点名解释"它承担了几条不变量、为什么不拆"，但**数字本身不使 CI 失败**。
6. **`ui/` 不得成为第二个 `model/`**（2026-12-22 裁决）：hook / 持久化 / 领域判定不得留在视图层——视图层只做呈现与接线，取数走 `api/` 或注入端口，领域判定走 `model/`，文案走 `messages/`。视图层一旦开始算领域结论，同一条结论就有了第二个产地（面板、命令、守卫三处会各自漂移）。**与第 1、2 条的关系**：第 1、2 条管**层归属**，本条管**层内职责**——`ui/` 文件里出现持久化或领域判定，即使仍在 `ui/` 层，也判「职能混用」。
7. **域内标签轴唯一 owner 在该域 `model/labels.ts`**（2026-12-22 裁决）：域内自有枚举（任务状态、素材类型、短剧阶段等）的 key→文案映射**允许存在**，但**只能有一份**，位置在该域 `model/labels.ts`；不得在 `ui/` / `hooks/` / `api/` 各留一份。当前三个域已统一：`web/src/features/drama/model/labels.ts`、`web/src/features/tasks/model/labels.ts`、`web/src/features/assets/model/labels.ts`；`ui/` 里的 key→文案表已清零。
8. **域内自有枚举表 vs 跨端声明镜像**（2026-12-22 裁决，与 `docs/design/gen2/declaration-ledger.md` §8.1 一致）：判据一句话——问「**这份清单的另一个产地，是不是跨语言 / 跨包的同一份形状**」。是 → **跨端声明镜像**，**禁止手写**，必须走三件套（唯一真源 → 字节稳定生成命令 → 陈旧检查 + 禁手写守卫）；否 → **域内自有枚举表**，单一 owner 即可（第 7 条）。两者不得混谈：前者是跨语言同一形状的镜像，后者是该域自己的枚举与文案对应关系。
9. **【待施工】`app/auth-scene/` 纳入层判定**（2026-12-22 登记，裁决前不写成已生效）：`web/src/app/auth-scene/` 已具备完整的 `ui/` / `hooks/` / `model/` / `api/` / `messages/` 五层，但守卫的层归属表 `web/scripts/guard.mjs:518`（`LAYER_OF`）**只登记了 `app/auth-scene/messages/` 一条**（`web/scripts/guard.mjs:522`），因此**本节第 1、2 条对 `app/auth-scene/` 不生效**。两条候选口径——① 把 `app/auth-scene/` 的五层补进层归属表（与 `features/<x>/` 同口径）；② 认定 `app/` 装配层不受本节约束，但补一条「`app/` 内也不许跨层混装」的专用判据。**倾向 ①**（§7.12 已把 `app/auth-scene` 与 13 个域同等看待，层归属表漏登记它与该条直接矛盾）；**倾向不是裁决**，本轮只登记为待施工。

**守卫落点**：`web/scripts/guard.mjs` 增加 `single-responsibility` 检查（上述禁共现对 + 层归属 + 主导出唯一），失败输出"文件 → 命中哪一对 → 行号"；`file-size` 只保留为报告项。每一对都要有"写错就红、删掉即绿"的夹具。

### 7.11 浮层「点外面收起」统一模式（2026-12-16 裁决）

所有**自定义浮层**（节点面板、右键菜单及后续任何弹出类组件）的「点击外部即收起」只走一个 hook：
`web/src/shared/hooks/use-dismiss-on-outside.ts`。新增浮层不许再自己 `window.addEventListener('pointerdown', …)`。

- **唯一窗口监听**：hook 内部挂一条捕获阶段 `pointerdown`，`active` 时挂、关闭即卸；调用方只回答
  `active` + `inside`（算作浮层内部的 CSS 选择器，命中自身/祖先即放行）+ `onDismiss`。
- **`inside` 用 `data-*` 标记声明**，不用元素引用或分支判断：浮层容器各自带 `data-<浮层名>`，
  锚点用 `data-node-id="<id>"`；浮层里 portal 出去的 Radix 内容统一并入 `RADIX_PORTAL_SELECTOR`
  （否则点 Select/Dropdown 选项会误关宿主浮层）。
- **Radix 自带DismissableLayer 的浮层**（Dialog / Dropdown / Select / Tooltip）不接这个 hook——
  它们已有原生外部点击关闭，禁止二次挂监听。
- **浮层特有收起条件不塞进通用 hook**：如右键菜单的 Escape / resize / wheel（坐标失真），
  留在消费方自己的 `useEffect` 里。通用 hook 只守「点外面」这一条不变量。
- **判定归属**：`close()` 语义属弹层开合 hook（如 `useNodePanel` / `useCanvasContextMenu`），
  页面装配层只接线、不写关闭监听（与 §7.10「JSX 不装全局监听」一致）。

### 7.12 前端域包与能力包同等解耦（2026-12-17 裁决）

前端的 13 个域 / `app/auth-scene` 与后端 `modules/*`、`capability/*` 同一纪律：**域包自持全部类型、规则、文案与端口声明，域间完全解耦，且必须满足 §7 的严格架构**。

- **跨域只有两条边**：① 门面边——`@/features/<x>` 只再导出的纯类型 / 纯常量 / 纯函数（只读、不夹带业务私有语义）；② 端口边——在本域 `model/ports.ts` 声明接口，由 `app/` 装配注入。**禁止** import 另一域的实现、hook、store、页面、messages 或 `services/*` 实现；禁止深层路径。
- **端口按能力轴切分，不打包依赖袋**：一条能力轴一个端口接口（如模型目录 / 能力探测、素材引用、生成提交、任务进度订阅、积分报价、账号作用域）。禁止一个 `XxxPorts` 把多条轴混进同一接口，也禁止用整域单个 `available` 布尔决定整域启停——**可用性按端口 / 能力轴表达**，以支持能力包逐个接通。**【守卫口径】这两条当前是 observe、不判红**（`web/scripts/guard.mjs` 的 `ADVISORY_RULES`）：它们**仍是施工指引**（本轮端口按轴拆分即依此口径），但**机器硬门只有 G21 端口类型纯洁与 G40 `shared/` 禁端口轴**。端口参数与返回值只收本域自有类型，不引用别域类型或后端能力包类型。
- **写操作返回可分类结果**（机器可读 reason / typed error），不得用 `boolean` / `null` 含糊表达失败。**【守卫口径】该条当前是 observe、不判红**（`web/scripts/guard.mjs` 的 `ADVISORY_RULES`）：它**仍是施工指引**（§10.3 按轴表达失败语义即依此），**机器硬门只有 G21 / G40**。导航 / 路由 / 存储 / 媒体 / 网络等 IO 一律走 `app/` 注入的端口或回调（如 `onNavigate`、`pickRefs`），**不得混进 generation 等能力端口**，也不得在 feature 内直接读 `window.location` / router。
- **适配器只落 `app/`（或 `services/`）**：把后端能力包适配成本域端口；换后端能力包只改适配器，不改域包。「顺序与补偿是域的本分，单价与账本、权限判定、幂等键、模型能力探测是能力包的越界」这条后端判据同样适用于前端；域内出现能力包规则的第二份实现即违规。
- **守卫口径与 §2.1 一致**：按性质、依赖方向、端口轴归属判（写错就红、删掉即绿，附夹具），不以端口数、接口数、文件数、行数等数量设闸门。

### 7.13 前端基础包 / 能力包与后端对齐（2026-12-17 裁决）

前端也要像后端一样把「无业务基础包」与「能力包」抽出来，业务域包（`features/<域>`，对应后端 `modules/*` 的业务消费域）只做编排与语义映射，后续接线直接对齐后端能力包边界（如 `identity`），不为前端另造第二套合同、也不让后端为前端再写一套复杂接线器。

- **基础包 `web/src/foundation/`（无业务语义，对应后端 `foundation/*`）**：只放纯类型、端口声明与浏览器侧唯一适配器（如统一设备 IO、HTTP 信封解包、本地存储、错误分类、ID/时钟）。不 import 任何 `features/*` / `capabilities/*` 业务语义；浏览器 API 只允许出现在 foundation 的适配器实现与已登记的单域私有观测适配点（IO 名册）里。
- **设备 IO：跨域同源原语进 `foundation/device`，单域私有观测留域内（2026-12-17 收紧）**：
  - **进 `foundation/device`**：被多个域以相同形状消费、无业务私有语义的宿主原语——`clipboard`、对象 URL / Blob 下载（`URL.createObjectURL`/`revokeObjectURL`、`document.createElement` 下载）、`visibilityState`、窗口尺寸 / `devicePixelRatio` 等。按轴拆窄接口（如 clipboard / download+objectUrl / visibility / viewport，不做万能 `Device` 服务），foundation 只提供纯类型 + 唯一浏览器适配器；`app/` 挂 provider 并以 `useDevice()` 注入（或等价注入点），feature 在 hook 内取用、测试替换 provider 即可伪造，不做跨组件 prop drilling 或全局 mock。
  - **只收原语，不收业务动作**：设备端口只做 I/O 原语，不含 toast / i18n 文案 / 重试 / 权限提示；「何时复制、何时 revoke、复制后提示什么」等编排与生命周期留在各 feature hook。
  - **热路径约束**：canvas 等逐帧阶段禁止每帧调 hook / 读 context；基础数据在初始化或 resize 边界读一次并缓存，或由运行时装配时一次性注入。
  - **不进通用端口**：单域私有且带性能/语义约束的设备观测（如 canvas 帧探针的 dpr / `getComputedStyle` / `MutationObserver`）留在所属域自己的端口 / 模块，不塞进 foundation；主题态由 theme provider 订阅，不直接读 `classList`。
  - **守卫**：浏览器/设备 API 只允许出现在 `foundation/device` 唯一浏览器适配器与已登记的单域私有观测适配点（IO 名册），其余 feature / hook 直连按性质报红（存量清零后由 advisory 转硬判）；不设数量闸门。
- **能力包 `web/src/capabilities/<name>/`（与后端 `backend/capability/*` 同名同边界）**：如 `identity`、`assets`、`billing`、`generation`、`task`、`logicalmodel` + `provider`、`policysettings`、`audit`、`channeladmin`。前端能力包只含：与后端能力面一致的合同 DTO / 错误分类、客户端端口接口、真实适配器（调对应后端接口）与窄测；不含页面 JSX、不含业务域语义。横切 UI 域（`features/assets`、`features/account`、`features/tasks` 等）只是能力包的消费方，不重复实现能力规则。
- **域包对齐**：`features/<域>/model/ports.ts` 的端口按能力轴与后端能力包对外面一一对应；适配器只做 DTO 与错误分类翻译，不新增领域外语义；换后端能力包实现只改 `app/` 适配器或对应 capability 包，不改域包与页面。端口参数/返回值仍只收本域自有类型，不直接引用后端/能力包类型。
- **依赖方向**：`app/` → `capabilities/*` / `features/*` / `foundation/*`；`features/*` → 自家门面 + `shared` + `foundation` 端口类型（经注入）；`capabilities/*` → `foundation/*`；禁止 `foundation` 反向依赖，禁止能力包之间互相 import 实现（跨能力走 `app/` 注入），禁止 feature 直接调能力包适配器实现。守卫以「依赖方向 + 职责边界」判，不设数量闸门。

### 7.14 跨 feature 深引用、`shared/` 端口轴与规则清单纪律（2026-12-22 裁决）

三条都是**性质判据**，不设任何数量闸门（§2.1）；**规则清单只从注册表派生，本节不复制任何规则 id 清单**。

1. **跨 feature 深引用只经门面出口**：一个检测器覆盖三形态——静态别名深路径、动态 `import('@/features/<x>/<sub>')`、相对路径跨 feature 深路径。**静态别名形态仍由既有的深导入检查报出**（守卫生效时同一处不双报），动态与相对形态由跨 feature 深引用检查报出。同 feature 内部引用不算跨域；`features/<y>` 与 `features/<y>/index` 是门面出口，放行。
2. **`shared/**` 不得声明端口轴**：端口轴真源在 `foundation/<axis>/ports.ts`。端口形态 = interface 成员全是函数型成员（零数据属性），或成员全是同文件端口 interface 的引用（端口轴聚合）；React Context 形态显式排除。**形态是端口但命名未按 `*Port(s)` / `ports.ts` 约定的，只 observe 不硬判**——命名未按约定 ≠ 端口轴，这是**观测**，不是豁免。
3. **规则 id 清单不得手写第二份**：前端注册表是 `web/scripts/guard.mjs` 的 `HARD_RULES` / `ADVISORY_RULES`（**唯一真源**），守卫自测从守卫自身的 `--list-rules` 输出派生规则清单；**新增硬判规则若缺夹具 → 元测试红**，夹具报出的未登记规则 id 同样红。文档、注释与测试里都不许再抄一份 id 列表。

**守卫落点**：前端注册表 `web/scripts/guard.mjs`（`HARD_RULES` / `ADVISORY_RULES` 两张表）；元测试 `web/scripts/guard.test.ts`（从 `--list-rules` 派生清单、逐条硬判规则必须有夹具覆盖）。口径全文见 `docs/design/gen2/frontend-greenfield-construction-standard-2026-12-14.md` §6.11。

### 7.15 管理员配置注册表完整性与策略入口冻结（2026-12-23 裁决，G43 / G44）

依据 `docs/design/gen2/open-decisions-2026-12-23.md` 的 OD-2026-12-23-13 与 `docs/design/gen2/admin-settings-capability-policy-2026-12-23.md`：`runtime_policy` 聚合键退场、各能力包自持策略，前端 admin 在 B4 重整前先冻结入口。两条都是**性质判据**，不设数量闸门；**规则清单唯一真源仍是 `web/scripts/guard.mjs` 的 `HARD_RULES` / `ADVISORY_RULES`**，本节不复制规则 id 清单，只给证据指针（`文件:行` 以实读为准，漂移即重核）。

- **G43 管理员配置注册表完整性**：扫 `web/src/features/admin/model/configs/registry.ts` 的导出表 `ADMIN_CONFIGS`，每条声明的 `id` 与 `route` 模板必须各自全局唯一（只认字符串字面量，可靠静态判定）。疑似重复对（`logs`/`overview`、`login-logs`/`email-logs`、`access`/`email`、`storage`/`storage-access`、`workbench-tools`/`pose-library`）实读均为不同路径，不是别名 / 重定向；注册表不维护老地址重定向，故按 route 模板字面值判唯一。落点：登记（硬判表）`web/scripts/guard.mjs:219`；实现 `:1505`（判据注释 `:118-122`）；夹具用例 `web/scripts/guard.test.ts:1396`。
- **G44 管理员策略入口冻结（OD-2026-12-23-13，待 B4 收口）**：两侧——
  1. registry 侧：`ADMIN_CONFIGS` 新增条目出现 `policyKey === 'runtime_policy'`，或 `fields` 仅含单个 `kind: 'json'` 文本域承载复合策略 → 判红；存量 legacy 清单 `ADMIN_POLICY_ENTRY_LEGACY` 只含 `runtime-policy`（`web/scripts/guard.mjs:1311`），清单外一律视为新增。
  2. adapter 侧：`web/src/app/adapters/admin-capability-ports.ts` 的 `mapperFor` 按策略 key 分支的硬编码形状映射冻结——注释（`web/scripts/guard.mjs:126-129`）自述静态判定边界为 `case '<key>':` 与 `scope === '<key>'` 两种显式分支，**实际实现只扫函数体里的 `case '<key>':`（`:1573`），`scope ===` 形态未实现**（以代码为准；补该形态需另开批次）。存量 legacy 为 6 个 key：`storage.system` / `allow_user_s3` / `auto_refund_enabled` / `response_interception` / `runtime_policy` / `site_appearance`（`web/scripts/guard.mjs:1316-1323`）；清单外新增 key→形状映射即红。
  - 落点：登记 `web/scripts/guard.mjs:220`；实现 `:1534`（registry 侧）/ `:1564`（adapter 侧，判据注释 `:123-129`）；夹具用例 `web/scripts/guard.test.ts:1439`。
  - **B4 义务**：`runtime_policy` 页/键与 `RUNTIME_POLICY_MAPPER`/`mapperFor` 删除后，同步移除 `ADMIN_POLICY_ENTRY_LEGACY` 的 `runtime-policy` 与 `ADMIN_POLICY_MAPPER_LEGACY` 的 6 个 key（legacy 清空即全量冻结）；元测试 `web/scripts/guard.test.ts:1572` 要求每条硬判规则都有夹具覆盖。

---

## 8. canvas2 模块合同（前后端共同遵守）

**字段是唯一真源，节点是字段的装配视图。** 没有 Document 对象、没有整份保存、没有快照差分、没有 `planner`。`materializer` / `mediaversions` 不保留：回写作业归 `task`，资产注册归 `assets`，媒体版本退化为节点 `outputs[]` + `currentOutputId` 字段 + 一条 CAS 规则。

### 8.1 对外只有三个门面

```go
type Read interface {
    Canvas(ctx, p identity.Principal, canvasID string) (View, error)     // view 装配，所有读方共用
    History(ctx, p identity.Principal, canvasID string, cur Cursor) (Page, error)
}
type Write interface {
    Apply(ctx, p identity.Principal, cmd Command) (Receipt, error)
}
type Subscribe interface {
    Changes(ctx, p identity.Principal, canvasID string, cur Cursor) (<-chan Change, error)
}
```

`SubmissionView` 由独立 `submission` 包装配，只有 `generation` 读；不与 `view` 合并——一个面向 UI，一个面向提交，合并会被两条方向相反的调用拉动。

**Command 是唯一写形状，也是 op 的线格式**：一条 `Command` = 一个 op = 一次 `Write.Apply`，分配一个 `OpID` 与一个画布级 `revision`。`Surface`（user | program | agent）三个操作面**同级**——同一条写路径、同一套字段声明校验、同一个回执与冲突语义；差异只写在各面的声明里（可写字段、词汇表来源、agent 审批环节），写核不出现 `if surface == ...` 改变写语义。一条 op 内的字段动作 `Op` 只有 `set` / `unset`，`unset` 即删除该字段行。**没有"整份保存"入口，没有"文档计划"入口**；写面不接受 `edges`，出现即报错。

### 8.2 已定死的语义

- **幂等**：同 `OpID` 且 `Command` 体一致 → 返回原回执（原 `revision` + 原 `changes[]`）；同 `OpID` 体不同 → 拒绝 `operation_id_reused`，不静默当成功。
- **字段归属以声明为准**：`node` 的字段表是唯一声明源，`Readers` 标可见面、`Writers` 标可写面。未声明给某面的字段被写入 → `invalid_command`，不裁剪、不忽略。运行域字段在声明里 `Writers=[program]`，不另设运行域 key 黑名单；结构字段（`x` / `y` / `width` / `height` / `locked` / `scopeId`）默认只归属 `user` 与 `program`，agent 要编辑就显式加进该字段声明。
- **变更权威分离**：订阅事件是安装变更的**唯一权威**；回执 `changes[]` 仅作 ACK / 水位提示；幂等重放不伪造新 `changes`、不带新时间戳。
- **游标**：`nextCursor` 不透明，客户端不得解析、不得当水位；零事件 ≠ 已追平，必须核对权威 head；游标失效/reset 时明确"从快照冷启动或报错"，不静默从头重放。
- **越权读**统一 404 + `reason=entity_deleted`（不用 403，避免存在性侧信道）；权限仍由 `Authorizer` 判。
- **并发与覆盖（2026-12-14 改判）**：同一 `(nodeId, path)` 的多来源写入按服务端到达顺序 **LWW 覆盖**——不拒绝、不合并、不回退；定序权威是画布 `revision`，客户端不得自行推断。`BaseVersion` 降级为观测值，只在客户端做本地未确认保护，不再作拒绝条件。`conflicts[]` 只表达两类事：①你的写入已被后来者覆盖（`superseded`，事后通知，不改变已发生的写入）；②结构不变量冲突（写入已删节点、`scopeId` 归属移动、运行态 `currentOutputId` 指针 CAS）。不做 OT/CRDT、不逐字符合并、不做光标/presence。
- **参考/关联关系字段的约束检测（2026-12-17 裁决）**：规则唯一真源是 `node` 的字段声明 `Field.Ref *RefSpec`（参考字段 `references` / 归属字段 `scopeId`）与类型级 `offers`（节点作为引用源可提供的槽位 Kind）；槽位值模型归 `slot`；域内纯求值引擎 `modules/canvas/constraint` 只按声明求值（零 IO、无节点类型/字段名分支，唯一内置的是跨类型一致的图不变量：自连/重复/成环/源节点存在未删/`offers` 匹配/容器目标）。写入走唯一入口 `FieldWrite{Path:"references"}`（连线落槽位 = 写目标节点槽位，不另设 `Command.slots` 第二条入口）；`write.plan` 在静态 `Validate` 之后、组事务之前按「快照 + 本命令写后态」一次批量求值，违规整条命令拒绝不落库——声明合同类 `invalid_command`，图不变量类 `conflict` + `ConflictRef`（`scopeId` 沿用 `ConflictScope`）；原 `checkScope` 规则体迁入引擎。模型能力、资产版本/输出/临时素材留提交期 `refs`/`generation`；`asset` 源归属等外部事实经 `api/deps.go` 窄端口注入，未接前 fail-closed 并记债务；`@mention` 归提示词路径与 `refs`，不并入本模块。前端只读同一份 `node-declarations.json` v3 生成物（字段 `ref` 块 + 类型 `offers`）做本地预检，不建第二份清单、不开运行期约束接口；预检失败直接打回不发命令，服务端写核仍是唯一权威。**2026-12-17 二次裁决**：`image` 不接受 `media.video`/`media.audio`、`audio` 不接受 `media.audio`，`Max` 参考旧项目已上线口径（`image`/`video` 不限、`audio`=1、`draw`=1、`convert`=1）；槽位通路单一且原生强泛用（唯一入口 `FieldWrite{Path:"references"}`，`Command.slots[]`/`SlotWrite[]` 脚手架删除）；`asset` 源本轮 fail-closed（`Sources` 先只给 `node`/`literal`，债务 W-07）；`@mention` 解析（2026-12-17 原口径「独立解析器」；**2026-12-23 裁决改判**：属引用归一轴、不作为独立能力轴，落地为 `refs` 包内文件级拆分、**未**新建独立子包）、`write` 写提示词时调用并复用 `invalid_command`+子码、`constraint` 不感知；**不存在纯视觉边**（边只从字段解析，连线 = 写 `references` 槽位，`visualEdges`/本地自由视觉边删除）。不建 capability、不下沉 foundation。**2026-12-17 四次裁决**：`scope` 类槽位禁止实现、明确不开放（「把一整个 submap 整组作为输入」是禁止功能；单个 `node` 作为输入才是真的，`frame` / `submap` 只用于结构化整理，**禁止作为输入/输出**）；所有类型 `Accept` 不含 `scope`，`offers` 不列 `submap` / `frame` 为引用源；容器合法性校验（`RefScope{ContainerTarget:true}`）仍只服务 `scopeId` 归属字段，不产生输入槽位。详见 `docs/design/gen2/canvas-reference-constraint-module-2026-12-17.md`。

### 8.3 引用归一：只有一个模块

```text
canvas2 refs :  槽位 / @ / 资产 → ref1..N（画布语义最后一站）
generation   :  ref1..N + settings + capability → provider payload
task         :  只存 ref1..N + 冻结 settings + fingerprint
```

- 槽位统一：参考节点、`@mention`、资产绑定走同一个 slot；槽位只有 `Kind` / `Label` / `Role` / `Source` 四字段，**不支持槽位级覆盖**，生成参数只在节点上。
- **`@mention` 归属（2026-12-23 裁决，已落地）**：`@mention` **属引用归一轴，不作为独立能力轴**——不得自带规则、失败语义族或声明真源。落地形态是 `refs` **包内文件级拆分**（`refs.go` 导出面 / `normalize.go` 归一轴 / `mention.go` @ 解析**子集**），**未新建独立子包**；失败语义复用归一（`invalid_command` + `mention_unresolved`）。见 `docs/design/gen2/technical-debt-ledger.md` DEBT-CANVAS-AX-03（提交 `a7d39686f`）。
- 两层分离：编辑层（画布字段）只存**意图**（参考哪个节点、哪个资产的哪个版本、prompt、ratio）；快照层（task）存**事实**（实际用了哪张图、哪段音频、提交那一刻的 ratio）。画布不存解析结果，快照不回写画布。
- 连线只是**投影**：不落库、不做真源；写入时物化成槽位，`refs` 不读 `edge`。**不存在纯视觉边**（2026-12-17 裁决）：边只反映 node 间关系、从字段解析而来；前端连线只为人直观，唯一语义是「连线 = 写目标节点 `references` 槽位」，`visualEdges`/本地自由视觉边删除（见 `04-connection-projection.md` §3）。
- **容器不是输入/输出源**（2026-12-17 四次裁决）：`frame` / `submap` 只用于结构化整理（子节点经 `scopeId` 归属），禁止作为引用源、禁止整组作为输入/输出；`scope` 类槽位禁止实现。`refs` / `submission` / `generation` 不得出现 submap/frame 整组展开为输入的路径。

### 8.4 提交路径与端口

```text
前端 → POST /tasks → task → worker → generation.Engine.Execute
```

画布不在这条写路径里：只提供 `submission` 只读视图，并用 `Write.Apply`（`Surface=program`）把 `lastTaskId` / `status` 等运行态写回。**canvas 不直接连接 `generation`：后期 canvas 只通过 `task` 提交生成任务，`generation` 更底层（由 task / worker 驱动）；canvas 不认识 provider、不下载媒体。** 模型目录、能力规格与默认值事实来自 `logicalmodel`。

两条硬边界：

- **`task` 是泛化接口**：只认 `foundation/submission.Submission`（`Kind` + 内容 + 有序设定 + `ref1..N` + `fingerprint`），不认识 node / slot / edge / 坐标 / 画布 `revision`，不按业务 `Kind` 分支；同一合同服务 canvas、workbench、drama、ecommerce。
- **画布语义不出域**：能力组合顺序、失败补偿、槽位校验、`@` 解析、引用归一全部留在 `modules/canvas`；出域结构体（含 JSON tag）出现 `nodeId` / `slotId` / `canvasId` / `scopeId` / `edge` 即失败。快照只进 task、不回写画布。

端口只收自有类型：`ModelCatalog` / `ChangeSink` / `AssetResolver` / `Authorizer` / `Store`，实现方分别是 `logicalmodel` / `eventbus` / `assets` / `identity` / `repository`，能力包 DTO 留在能力包 `api/`（不下沉 foundation），泛化后只改适配器；能零适配器直注就不写适配器（§3.3）。`Authorizer` 走单一授权轴 `Authorize(action, target)`（`action` = read / write），不拆成 `CanRead` / `CanWrite` 两方法。

---

## 9. Agent SDK 2.0 边界

- **业务方只注册工具和上下文提供器。** Agent 团队维护 Go 门面、每轮执行规则与 TypeScript Worker。接入新业务的验收标准是：只增加业务侧注册与实现，Agent 内核与 Worker 均无需修改。
- **Agent 内核不得 import 具体业务域**，不得按业务名、工具名或对象字段选择实现。业务侧依赖 `agent/sdk` 与自身域服务。
- **Runtime 禁止接回 `bootstrap.Host`**：`cmd/server` 只在启动时装配；禁方法值、闭包、全局查找或新的聚合对象间接取回 Host。
- **会话定位**：`Owner + ScopeType + ScopeID + DefinitionID`，同集合多个 `SessionID`，每个会话多个 `Run`；定义版本与工具目录在每次运行开始时**冻结**，恢复时找不到匹配版本即停止执行。
- **首条消息才落库**：首次进入/新建只显示空白草稿，不建记录、不分配 Worker、不产生费用；首次发送时原子地创建会话并接收首条消息，重试复用同一结果。
- **工具合同**：`Execute[In, Out]` + `sdk.Call`（可信主体、已授权作用域、运行 ID、稳定操作 ID）。模型只能填 `In`；Schema 由具名类型生成，拒绝非类型化 map、未知字段；业务函数只返回类型化结果或可分类错误。注册期即拒绝版本重复、工具同名、占用保留名、缺执行器、无效策略；注册后目录只读。
- **上下文提供器**：`Turn` 是只读快照，选择信息只作定位、不授予访问权；提供器可重试，必须无写入副作用；必需项缺失或超预算即停该步并记录原因；授权失败中止本次访问。
- **面板唯一 UI**：一套完整面板 + 多适配器声明差异；禁止各域复制消息列表、输入器、历史、队列。业务页面只传作用域与选择，不调会话接口、不存 `SessionID`、不连 `/internal-agent`。

---

## 10. 施工与验证纪律

- **并行施工面分派（强制）**：一次施工包含多个互不重叠的施工面（不同域包 / 能力包 / feature / 独立文档等）时，**必须把不同施工面交给不同子 agent 并行施工**，每个子 agent 只负责其中一个面，禁止由单个 agent 串行包办全部施工面。施工面按写域切分且必须互不重叠；共享文件（`AGENTS.md`、`docs/**`、`go.mod`、`cmd/server/**`、`assembly/**`、守卫脚本与白名单、根配置）不划给子 agent，只由集成者修改。
- **施工后立即提交**：每个子 agent 完成自己施工面（实现 + 同批测试 + 窄验证/守卫）后，必须**立即 `git commit`**，只提交自己写域内的文件（不得带上他人改动或无关文件），提交信息遵守 `<type>(<scope>): <业务模块> - <变更摘要>`。禁止把未提交改动留给后续批次或他人代交。存在依赖顺序时，被依赖的面先完成并提交，依赖方基于该 commit 继续；集成者最后处理共享文件并提交。
- **只跑窄测试**：限定到单文件、单包或 `-run <用例>`；禁止 `go test ./...`、无参全量脚本。全量分区由 CI 承担，本地全量既慢又会把无关红灯混进结论。
- **验证必须针对真实实现**：优先专项测试、类型检查、项目 build 或真实路由验收；独立 HTML、静态仿制页面、脱离应用状态的截图不能作为"通过"的证据。
- **数据库双目标验收**：**SQLite 与 PostgreSQL 都是支持目标**。SQLite 只用于快速单测/本地开发，**不能代替 PostgreSQL 验收**；凡是涉及 SQL、store、迁移、事务、并发或回滚的变更，必须对真实 PostgreSQL 实例跑通（当前测试 VM / `BASHART_TEST_PG_DSN`，`pg_live` 实测），并同时保留对应的 SQLite 测试。至少覆盖：迁移 `ApplyDialect` 两次幂等、真实表往返、并发与唯一约束、事务回滚、以及 PG 专用语句（`FOR UPDATE`/advisory lock）门控。**只过 SQLite 或方言 fake（pgFake/语句断言）不得宣称 PostgreSQL 兼容或任务完成**；报告/PR 必须给出现场 PG live 结果及其证据路径。
- **代码/测试命名不带波次标签**：`W0`–`W5` 只是 `docs/superpowers/plans/**` 与过程报告里的施工批次编号，**不得进入 `backend/**` 的文件名、测试文件名、测试函数名，也不进入类型/helper 等源码标识符**。文件按所属域 + 行为/不变量命名（例如 `registration_wiring_test.go`、`billing_backfill_test.go`、`offload_recovery_sqlite_test.go`），测试按被测行为命名（例如 `TestBilling_WalletHTTPRoutes`）。注释不以波次编号作为唯一解释；需要回溯历史时引用对应计划/评审文档。已发现的波次命名视为命名债，当批清理并同步引用。
- **测试是交付的一部分**：实现搬到哪里，覆盖它的测试就搬到哪里；契约变更时断言、fixture 与负例同批更新；门面收窄或旧路径删除时旧测试同批改写或删除并写明理由。"测试不在本次范围"不是合法口径。
- **三次失败就停手**：同类失败连续三次时记录现象、已排除项与新假设，再切换路径或请用户决策。
- **不做顺手跨模块改**：不为"统一风格"改动无关模块、依赖、格式或他人未提交的修改；改动前先看 `git status`。
- **决策台账与时态标记**：`【旧·病灶】` 只说明错在哪（带证据、只读）；`【新·目标】` 写重写后的形态；【已裁决】冻结不再讨论；【待裁定】倾向意见不得当裁决引用。改判要写清新目标、理由、被放弃的目标、回到旧选项的条件。
- **债务口径**：每条债务必须有 ID、证据路径、根因、归属、影响路径、临时方案、硬/软门禁、退出条件、负责人。硬门禁（安全边界、owner 归属、跨账号隔离、幂等、租约、计费/退款、数据完整性、密钥脱敏）触及即必须绿，不得用 skip、放宽断言或只跑 happy path 转绿。**"以后会重构"不是债务条目。**
- **反模式（发现即停）**：消费者点补、控制面业务化、先迁后补、归属散落、默认放行、测试消音、无账红灯、以窄测试冒充全量通过、局部过度打磨、无用户要求的 legacy 兜底。
- **提交信息**：`<type>(<scope>): <业务模块> - <变更摘要>`，`type` 取 `feat|fix|refactor|perf|docs|test|build|ci|chore|revert`。
- **安全**：用户 API Key 只存浏览器本地，日志、错误上报、URL、持久任务正文不得写入敏感 URL、Cookie 或密钥；默认拒绝本机、私网与链路本地上游，可信开发主机只能精确放行。

### 10.1 过程侧：一轴一文件怎么写对（预防侧施工指引）

> **本节是过程侧（预防）**，§6 守卫是结果侧（发现）：**照本节写就一次写对；写错了守卫报红，再回来按本节返工**。本节**不新增判据**，只把 §2.1 的判据翻译成可照着做的步骤。判据口径仍以 §2.1 与 `docs/design/gen2/subpackage-discipline-tightening-2026-12-22.md` 为准。

**第一步：把「一条轴」认出来。** 判据是**这条规则 / 事实归哪个实体、哪种失败语义**（§2.1「一条能力轴」行），**不是**行数、方法数、符号数、文件数：

1. 列出这个文件里的每个导出符号（函数 / 类型 / 常量 / 方法），在每个符号旁写下它的**归属实体**；
2. 归属不同 → 不同轴；归属相同 → 同一轴；
3. 同一个文件里出现两个归属 → 该文件承载两条轴 → 拆。

- **反例（实证）**：`backend/modules/canvas/node/node.go` 拆分前 1128 行，同一个文件同时承载**声明 / 字段 / 设置 / 规则**四条轴（拆分前的文件见提交 `6fd673454^`）。
- **正例（实证）**：拆后每个文件只回答一个问题「我拥有哪条轴」，由各承载文件在文件头自行声明（`backend/modules/canvas/node/vocabulary.go:1` 起）；`backend/modules/canvas/node/vocabulary.go:1` 起只承载**字段词汇轴**（一条字段用哪些词描述自己），`declarations.go` 只承载**节点类型登记轴**。

**第二步：认平行联合成员——同一 union 的并列取值算一条轴（本轮最易踩的坑）。**

`Domain` / `Kind` / `Control` / `OptionsSource` / `RefKind` 是**同一个字段声明 union 的并列取值维度**，共同回答同一句话、面向同一类消费方 → **算一条轴**，不按枚举个数拆成五个文件。实证：`backend/modules/canvas/node/vocabulary.go:3-5` 明写「它们是同一个联合里的平行成员」；`backend/modules/canvas/node/node.go:11` 把五支合列为「字段词汇轴」一条。

- 一句话判据：**并列取值 vs 并列实体**。同一 union 的并列取值 = 一条轴；分属不同实体的事实 = 两条轴。
- 前端同口径实证：`web/src/features/drama/model/rules.ts:5-12` 的 8 个子模块按**实体**分（projects / episodes / cast / draft / inbox / lifecycle / prompt / errors），而同域的 `labels.ts` / `types.ts` 明确声明归属 labels / types，**不属于任何规则子模块**（`rules.ts:15-16`）。

**第三步：决定落点——落点不设门，只看「一个文件是否只承载一条轴」。**

- 放 `<sub>/internal/**` 还是放子包根**都不是违规**：§4 `S2` 要求的是「内脏放 `internal/`」，不是「一条轴的文件必须放哪」。
- **`modules/` 域：一个子包内多个导出文件是合法形态**——「导出必须统一经 `<sub>.go`」的硬判**只对 `capability/` 生效**：`backend/scripts/arch/g1_export_surface.go:127` 的 `!isCapability(pkg.Rel)` 条件直接跳过非能力包子包，注释即明证（`:130-132`：「A business feature's subpackage may spread its exports across files (e.g. node.go + declarations.go); only capability facades force everything through <sub>.go」）。
- **`capability/` 域仍要求导出统一经 `<sub>.go`**（同一处判定）——不要拿 `modules/` 的自由形态去要求能力包。
- 前端同口径实证：`web/src/features/admin/model/ports.ts:4`（形状自述）与 `:5-8`（21 条轴清单）、`:9`（各轴契约声明在 `./axes/` 同名文件）——聚合文件只做再导出、不再声明方法（目录形态 `model/axes/` 由 `model/ports/` 消名而来，提交 `eba2b3ab6`）。

**第四步：文件名按轴的语义命名。**

- 名字必须能回答「我拥有哪条轴」：`vocabulary.go` / `field.go` / `declarations.go` / `reference.go` / `output.go` / `settings.go`（实证目录 `backend/modules/canvas/node/`）。
- **禁止技术形态名**：`part2.go` / `helpers.go` / `utils.go` / `misc.go`（与 §7.10 第 4 条「禁止拆成 `components/`、`helpers/`、`part2` 这类碎片群」同口径；目录层的 `utils` / `common` 黑名单见 §4）。
- **禁止波次编号进文件名**：§10 既有「代码 / 测试命名不带波次标签」在**子包文件层**的延伸——`W0`–`W5` 之类施工批次编号不得进任何文件名、测试名或标识符。
- **文件头写机器可读的轴声明——这是轴归属的唯一登记处**：`// axis: <轴ID> | root: <锚符号>`，写在文件**首个注释块的第一行**（同一文件只允许一条）。
  - `<轴ID>`：kebab-case 语义名、域限定。判定单位两套规则：
    - **capability 不变量子包 = 一条轴（子包/门面级）**：轴ID = `<能力包>.<子包目录名>`（如 `billing.order`）；声明写在子包门面 `<sub>.go` 的文件头；同子包内其它生产文件是同轴实现，不另声明。
    - **modules 域内实现文件与 `api/` 契约面 = 一条轴一个文件（文件级）**：轴ID = `<域>.<scope>.<slug>`（如 `canvas.node.field`、`billing.api.catalog`）；声明写在该文件自己的文件头。**`api/` 契约面的这条判定仅对新增文件生效**——存量 api 文件冻结、不硬拆（见下文「`api/` 契约面」条）。
  - `<锚符号>`：本单元内的锚（真实存在的类型/常量），必须定义在本单元内；本单元确实无锚符号时写 `root: none`（该单元跳过锚符号交叉检查）。
  - **不再另建「轴 → 文件」映射表**：那种表与文件头构成第二份真源（§2.1）。**禁止在包文档里再列「哪个文件承载哪条轴」的清单**（`backend/modules/canvas/node/node.go` 旧有的逐文件轴清单已删）；散文职责描述保留，但**不再用「本文件拥有 X 轴」重复认领**——认领只由 `// axis:` 行承担。
  - **守卫侧一律 observe，不硬判**：声明缺失、同一轴被多处声明、锚符号不在本单元、同一包内锚符号被两个轴声明、一个文件写了多条声明——都是**迁移面报告**（`arch: observe`），**不判红、不改退出码、也不要求当场拆分**；拆分与否由域负责人按 §2.1 判据自行决定（登记 ≠ 豁免，observe ≠ 已违规）。**跨包同名锚符号不是冲突**（不同包的同名类型是不同符号；锚归属唯一性只在包内成立），不报。
  - **`api/` 契约面 = 存量冻结 · 不硬拆 · 增量一轴一文件**（2026-12-23 用户拍板，落地 OD-2026-12-23-09 裁定 3 / 4）：api 目录**只校验已有声明行、存量缺声明不报、不判红**；**新增 api 文件缺声明会进 observe**（`G5-OBS-AXIS-API-UNDECLARED`，存量冻结清单 `backend/scripts/arch/api-axis-legacy.txt`，只报不判红）；**现有 `api/` 文件保持原样、不硬拆**——理由：api 包是纯声明面，把 `contract.go` 拆成多个文件**不改包边界、import 面、可见性，对运行时零影响**，收益只是 review 体验的边际改善；而成本是 17 个域、~130–140 个新文件，且含非纯搬迁硬点（drama 限额表真源就是 `modules/drama/api/contract.go` 的 const 块并接前端生成物与禁手写守卫，见 `declaration-ledger.md`；provider 17 个类型由 `capability/provider/contract_mirror_test.go` 锁结构一致；canvas `Cursor` 类型与 `dto.go` 编解码跨文件耦合；`contracttest/` 引用面未核；基线构建未跑）。**新增** api 文件一律一轴一文件并在文件头带 `// axis:` 行；存量文件**机会式偿还**——某域下次真要动那个文件时顺手按轴拆，**不排期、不专门动**。存量分流取证与轴边界参考见 `docs/design/gen2/api-contract-axis-split-2026-12-23.md`（该清单 §零 是上述裁定的载体；§一 ~ §四 的「建议拆成 / 置信度 / 易先拆的 5 个」是取证记录与机会式偿还时的参考，**不是待办 backlog、不是排期依据**，守卫不据此判红、也不按欠账条数考核）。**不随冻结的三类**（与拆不拆文件无关，另立项）：**接口级混轴**（billing `OrderManager` / `Wallet` 挂兑换码方法、workbench `Service` 同时目录读 + 提交写、project `Service` 同时本域 CRUD 与资产关联）、**跨包等价契约**（`policysettings` 与 `storagequota` 两份容量策略契约须先裁真源）、**错放在端口面的业务 DTO**（`modules/drama/api/deps.go` 混入的业务轴 DTO，成本低收益明确，可单独做）。

**第五步：聚合门面怎么留。**

- 后端范本：`backend/modules/canvas/node/node.go`（子包门面；各能力轴由同子包各承载文件在文件头自行声明 `// axis:`，包文档不再列「文件 → 轴」映射清单），函数体只有单行转发：`func Fields(nodeType string) ([]Field, bool) { return declaredFields(nodeType) }`。
- 前端范本：`web/src/features/admin/model/ports.ts:1-23`（文件头自述本文件拥有哪条轴与形状）+ `:25` 起的再导出（只做聚合与再导出，不再声明方法）与 `web/src/features/drama/model/rules.ts:1-17`（只聚合再导出，不含实现、不含分支）。

### 10.2 过程侧：拆分必做项与禁止项

**必做项（每条都要能自证，证据写进提交说明）**

1. **导出面零变更**：拆分前后逐个比对导出符号集合——**名字 + 类型全文（含结构体字段与 tag）+ 常量值 + 方法接收者**——证明集合一致；消费方的 import 路径**不得**因拆分而变。
   - 本轮实证（`backend/modules/canvas/node/`）：按 AST 抽取导出面（函数 / 类型 / 常量 / 变量 / 方法接收者 / 结构体字段与 tag / 常量值），**拆分前 252 项 → 拆分后 252 项，逐项比对差异 0**。
2. **行为等价**：函数体 AST 逐字比对；任何改名、收窄、等价改写都要逐条说明——「逐字一致」不是默认成立，要证。
3. **测试跟随**：被测规则搬到哪，测试搬到哪；断言、fixture、负例同批更新；**不得删测试消音**；**原来没有覆盖的轴必须补上**（至少主路径 + 一个失败路径）。
   - 实证：`backend/modules/canvas/node/` 每个轴文件配一个同名 `_test.go`（`vocabulary_test.go` / `field_test.go` / `declarations_test.go` / `reference_test.go` / `output_test.go` / `declarationguard_test.go`）。
4. **拆分不得降低检查覆盖**（本轮刚暴露的真实教训，写死）：
   - 实证：把端口声明从 `web/src/features/admin/model/ports.ts` 拆到 `model/ports/*.ts` 之后，守卫的扫描正则 `PORT_FILE_RE`（提交 `f0aef63b9` 的 `web/scripts/guard.mjs` 第 842 行）只匹配单文件 `features/<x>/(model|api)/ports.ts`，拆分后的轴文件**一个都不匹配**，该 advisory 项的命中数从 **69 条掉到 6 条**，**admin 域的 63 条观测静默消失**（判定分支在同提交同文件第 1381 行）。**该缺口已补**（提交 `eba2b3ab6`）：端口声明区形态改由 `PORT_AREA_NAMES`（`web/scripts/guard.mjs:877`）一处登记，单文件与目录两种形态的扫描面由 `:901-917` 派生，admin 域现行目录形态为 `model/axes/`（登记项 `:881`）。
   - 结论：**「拆进子目录」曾是一条免检通道**。因此——拆分**前**必须确认相关规则的**扫描范围覆盖新落点**；拆分**后**必须复跑守卫并**对比条数**，条数变化必须有解释。
   - 附加：这类项是 advisory（只观测不判红），沉默**不会**让 CI 红——所以「复跑 + 对比条数」是**人工必做项**，不能指望守卫自己喊。
   - **【已落地·2026-12-23】** 前端端口扫描范围已补全（提交 `eba2b3ab6`）：端口声明区形态登记化，目录形态登记为 `axes`（`web/scripts/guard.mjs:1013`），扫描面由 `:1019-1050` 派生。**本节其余 `web/scripts/guard.mjs` 行号均指提交 `f0aef63b9` 的快照**（历史教训取证），现行状态以本条与 `web/scripts/guard.mjs` 实读为准。
5. **包级共享可变状态必须精确还原**：任何改动**包级共享可变状态**（包级 map / slice / 单例）的测试，必须**逐项还原**（改过的条目逐项写回、新增的键逐个删掉），**不得依赖文件执行顺序**。
   - 本轮实证：canvas node 拆分暴露出一个**既有**测试隔离 bug——旧写法 `saved := declarations; defer func(){ declarations = saved }()` 保存的是**映射头**，而表内容是**就地改写**的，头还在、内容已被污染；原布局下靠文件执行顺序侥幸不暴露，拆分后暴露。修法是逐项还原 `saved := declarations["image"]`（`backend/modules/canvas/node/declarationguard_test.go:23-24`），新增键用 `defer delete(offers, "html")`（`:51-53`）。
6. **声明生成链不动**：涉及生成物（如节点声明生成物）的包，拆分**不得手改生成物**、不得引入第二份声明镜像；拆分后必须复跑**逐字节陈旧检查**（`backend/modules/canvas/node/declgen_test.go:137` 的 `TestDeclarationArtifactCurrent`）。
7. **不越界**：需要改其它子包 / 其它域 / 别人写域的改动，**不越界**；列出阻塞点与最小改法交集成者（§10「并行施工面分派」）。

**禁止项**：删测试消音；放宽断言或只跑 happy path 转绿（§10「债务口径」）；手写生成物；写声明清单的第二份副本；为拆分顺手改无关模块（§10「不做顺手跨模块改」）。

### 10.3 过程侧：失败语义按轴表达

**裸 `| null` 是类型偷懒，不是失败语义**：它让「实体不存在」与「请求失败」不可区分（§7.12「写操作返回可分类结果（机器可读 reason / typed error），不得用 `boolean` / `null` 含糊表达失败」）。

按**该轴的真实语义**三选一，**不得机械统一形状**（本节 `web/src/features/admin/**` 的行号均为**现行**状态；端口目录已于提交 `eba2b3ab6` 由 `model/ports/` 消名为 `model/axes/`）：

| 该轴的真实语义 | 写法 | 实证 |
| --- | --- | --- |
| **没有**「实体缺失」语义（列表返回空就是空，失败即抛错） | 直接返回 `Promise<T[]>`，不用 null | `web/src/features/admin/model/axes/audit.ts:20-23`：两条读轴直接返回非 null，失败抛错 |
| **有**多种失败语义 | 返回**判别联合**（机器可读 reason / typed error） | §7.12 |
| null 表示「本轴未接通 / 读失败」 | **具名化**：导出该轴的 `XxxUnavailable` 类型，把语义写成**轴级声明** | `web/src/features/admin/model/axes/user.ts:29`（`export type UserUnavailable = null`）+ 文件头「可用性表达」段（`:8`） |

- 本轮实证（**收窄已落地**，提交 `17e52cc82`；提交 `f0aef63b9` 时的迁移面统计是**历史数字，不是判据**）：20 个列表读轴收窄为非 null、36 个 null 具名化；当时**9 条轴因冻结消费方受阻未收窄**——mock 以 `| null` 声明、`=== null` 判定，收窄需与该消费文件同批处理（收窄依据留痕见 `web/src/features/admin/model/axes/user.ts:12`；冻结消费方示例 `web/src/features/admin/ui/panes/users-pane.mount.test.tsx`）。**现行状态**：`web/src/features/admin/model/axes/` 下仅 `shared.ts:12` 的 `revision: number | null` 是协议固有的可选值，不是「实体缺失」语义。
- **受阻时怎么办**：列清**阻塞点**与**最小改法**交集成者；**不许**为了让类型通过而把 `=== null` 改成恒真 / 恒假骗过检查（§10「债务口径」：不得用 skip、放宽断言或只跑 happy path 转绿）。
- **【已落地·2026-12-23】** admin 域端口失败语义按轴收窄已落地（提交 `17e52cc82`）：端口声明里不再出现裸 `| null`，未接通语义由各轴具名的 `XxxUnavailable` 承载（见上表第三行）。

### 10.4 过程侧：提交前自检清单

- [ ] 读过 `AGENTS.md` 相关小节（§2.1 判据总则 + 本节），开工前就位。
- [ ] 每个新文件能回答「我拥有哪一条轴」；文件名按轴的语义命名，无技术形态名、无波次编号；文件头已写 `// axis: <轴ID> | root: <锚符号>` 声明行。
- [ ] 同一 union 的平行联合成员没有被拆成多个文件。
- [ ] 导出面零变更已自证（逐项比对结果写进提交说明）。
- [ ] 守卫复跑通过，且**条数变化有解释**（拆分前后各跑一次，对比输出）。
- [ ] 未引入任何以数量为判据的规则（行数 / 方法数 / 文件数 / 符号数 / 接口数）。
- [ ] 未手写生成物、未写声明清单的第二份副本。
- [ ] 测试跟随到位：无删测试消音；原本没有覆盖的轴补了主路径 + 失败路径。
- [ ] 改动包级共享可变状态的测试已逐项还原，不依赖文件执行顺序。
- [ ] 越界改动已列清单交集成者，没有顺手改别人写域。

### 10.5 本节与既有章节的关系（不新增判据）

| 既有章节 | 与本节的关系 |
| --- | --- |
| §2.1 判据总则 | **判据的唯一来源**；本节只把它翻译成过程侧步骤，不新增、不放宽任何判据 |
| §4 `S1`–`S6` / §4.1 | 结果侧约束，**不推翻**。只有一处需要说清：`S1` 的「一个子包一个 `<sub>.go`」指**门面唯一**（唯一构造入口 + 本不变量的操作集），**不是「一个子包只能有一个导出文件」**；`modules/` 域一个子包内多个导出文件合法（守卫口径 `backend/scripts/arch/g1_export_surface.go:127`），`capability/` 域导出仍须统一经 `<sub>.go` |
| §6 守卫表 | **发现机制**；本节是**预防机制**，不能替代守卫——本节每条尽量配了守卫落点指针 |
| §7.10 第 4 条 | 「拆分按不变量」的前端口径，与 §10.1 同源同口径 |
| §7.12 | 「写操作返回可分类结果」的失败语义口径，与 §10.3 同源同口径 |
| §10 既有条款 | 「代码 / 测试命名不带波次标签」「只跑窄测试」「测试是交付的一部分」「不做顺手跨模块改」与 §10.2 同源，**只加长不替换** |

**规则清单仍然只从注册表派生**：后端 `backend/scripts/arch/rule.go:59` 的 `rules()`，前端 `web/scripts/guard.mjs:171` 的 `HARD_RULES` 与 `:213` 的 `ADVISORY_RULES`。**本节不复制任何规则 id 清单**；文中出现的单个规则 id 只作证据指针（带 `文件:行`），不构成清单。

**数字在本节只作统计**（本轮拆分的轴数、条数、命中面），**不构成判据或阈值**（§2.1「数字的三种合法用法」）。

**【口径出入·已于 2026-12-22 统一】** 顶部「守卫分层口径」条与 `backend/ARCHITECTURE.md` 的 G1 条曾把「`api/` 禁导出函数」「门面外禁导出」「恰好一个 `New(deps)`」「门面零兄弟 import」「`api/deps.go` 端口仅组合根引用」写成对**所有域**一致硬判；实际实现**只对 `capability/` 生效**（`backend/scripts/arch/g1_export_surface.go:89` / `:127` / `:145`、`g4_no_global_state.go:50`、`g3_deps_refs.go:53`、`g5_subpackage_discipline.go:214`），`modules/` 放行。该出入**已由 2026-12-22 的文档口径统一批次按实现口径拆成两张清单**：顶部口径条与 `backend/ARCHITECTURE.md`「分层口径」段现在都分列「对所有域硬判」与「capability 专属硬判（`modules/` 放行）」，与本节 §10.1 第三步一致。

---

## 11. 文档索引（`docs/design/gen2/`）

| 文档 | 读它回答什么 |
| --- | --- |
| `domain-package-discipline-2026-12-14.md` | 域包 R1–R6、子包 S1–S6 与 §4A 可执行细则、三种边、扩展点、退化检测、边界判定台账、第一天做/不做 |
| `frontend-greenfield-construction-standard-2026-12-14.md` | 前端技术栈裁决、资源与加载时序、i18n、严格架构与守卫、13 域切分、分批 P0–P5 |
| `declaration-ledger.md` | 跨端清单台账：三件套准入、当前每条清单的真源/生成物/守卫/欠账——**已登记跨端声明镜像两条**：canvas 节点字段声明链（`declaration-mirror`）与 **drama 限额表**（真源 `backend/modules/drama/api/contract.go` 的限额 const 块 → 生成物 `web/src/features/drama/model/generated/drama-limits.json` → 逐字节陈旧检查 + 禁手写守卫 `web/scripts/guard.mjs` 的 `handwritten-limit-mirror`），后者 2026-12-23 已收敛 |
| `technical-debt-ledger.md` | 技术债务台账（**只收 canvas 跨子包轴散居分析**挖出的条目；范围声明见该文第 4 行）：DEBT-CANVAS-AX-01 ~ AX-05 各条的现象 / 证据 / 影响面 / 候选口径与状态——**AX-01 = outputs 写入非原子**（仍为【待裁定 + 待修】，需域负责人拍板）；**AX-02 = 槽位 Kind 词表两份**（已裁定并落地：词表真源归 `node`、方向 `slot → node`）；**AX-03 = @mention 解析器归属**（已结项，提交 `a7d39686f`：@mention 属引用归一轴、不作为独立能力轴；落地为 `refs` **包内文件级拆分**——`refs.go` 导出面 / `normalize.go` 归一轴 / `mention.go` @ 解析子集，**未**新建独立子包；**导出面零变化**、同域边无变化）；**AX-04 = 节点能力派生与生成提交承载判定分轴**（已结项，提交 `6af9d0668`：承载判据改取声明表事实——该类型是否声明模型选择字段；`offers` 回归「引用源能力」单一语义；新增声明表自洽规则 fail-closed；**导出面零变化**，声明面未改故前端镜像字节一致）；**AX-05 = 同域邻接登记真源收敛**（已结项，提交 `538cf6c85`：唯一真源 `dag.txt` 增列 canvas 子包根→兄弟边、canvas 域内平行邻接表删除），与本文 §4.1 的对应条目、D-TIGHT-05 同批结项。**跨域未决项不在本台账**，见下一行 |
| `open-decisions-2026-12-23.md` | **本轮跨域未决项的唯一清单载体**（与 `technical-debt-ledger.md` 分工：后者只收 canvas 域内已定位缺陷）：共 12 条（`OD-2026-12-23-01` ~ `OD-2026-12-23-12`，末条是指向台账 DEBT-CANVAS-AX-01 的指针行），每条固定给出编号 / 事项 / 现象与证据（`文件:行`，逐条实读核对）/ 候选口径并列 / 倾向（显式标注为倾向 + 拍板人）/ 当前阻塞的施工批次 / 结项条件 / 关联提交；其中 **01–03、09 与 10 为已结项**（agentgateway 归属、`web/src/contracts/` 归属与守卫登记清理、admin `model/ports`→`model/axes` 与 G8 任意深度档、**轴归属声明真源（口径 ①′：文件头自述为唯一登记处，中心映射表方案已推翻；守卫侧只 observe 不硬判）**、生成镜像 eol 覆盖守卫 `G42`），04–08 为**待裁定**、11 为**观察项**；09 的第二阶段产物（api 契约面存量分流清单）见 `api-contract-axis-split-2026-12-23.md` |
| `api-contract-axis-split-2026-12-23.md` | **api 契约面按能力轴拆分的存量分流清单 + 存量冻结裁定**（OD-2026-12-23-09 的第二阶段产物）：**§零 裁定 = 存量冻结 · 不硬拆 · 增量一轴一文件 · 机会式偿还**（新增 api 文件缺声明由 observe `G5-OBS-AXIS-API-UNDECLARED` 提示，存量冻结清单 `backend/scripts/arch/api-axis-legacy.txt`；§一 ~ §四 是取证记录与参考，**不是待办 backlog**；接口级混轴 / 跨包等价契约 / 错放的业务 DTO 三类另立项）；判定单位 = api 文件级，已落地范式取自 assets / identity / affiliate 三包；逐域给出「当前承载的轴 → 建议拆成」与置信度，含各域 `deps.go` 溢出顺带清理项、欠账规模汇总、易先拆的 5 个、以及**三条仓库级待裁口径**（文件命名 kebab-vs-连写 / provider 镜像是否跟随拆分 / 容量策略真源归属 —— 仍待裁） |
| `subpackage-discipline-tightening-2026-12-22.md` | 子包纪律收紧：判据总则（禁/许的判据）、「单文件尽量小」的可判定翻译、前后端规则清单（硬判 / observe）、零 baseline 原则、迁移批次与前置裁决、改判台账 |
| `canvas2/README.md` | canvas2 为什么另起、范围、首批节点、决策台账 |
| `canvas2/01-module-map.md` | 分包、依赖 DAG、端口、数据表、与外部关系 |
| `canvas2/02-node-model.md` | 三层字段、四域、节点类型、生成字段、版本与并发 |
| `canvas2/03-asset-bindings.md` | 槽位统一模型、三层槽位、校验、版本钉住 |
| `canvas2/04-connection-projection.md` | 连线=投影，视觉边只在前端 |
| `canvas2/05-facades-and-consumers.md` | 三个门面、消费方清单、命令合同精确语义 |
| `canvas2/06-cutover.md` | 冻结、并存、第一刀、测试策略、退出条件、回滚 |
| `canvas2/07-reference-resolution.md` | `refs` 归一：三个入口 → `ref1..N` 与失败语义 |
| `canvas2/08-settings-fields-and-defaults.md` | 切模型保留/回退规则、默认值唯一读取口径（提案） |
| `canvas2/09-frontend-local-development.md` | canvas2 模块本地施工：三门面接入、第一刀、fake 边界、验收清单 |
| `canvas-reference-constraint-module-2026-12-17.md` | 【已裁决】节点参考/关联关系字段检测：`node` `RefSpec`/`offers` 声明真源、`slot` 值模型、`constraint` 纯求值引擎、`write.plan` 挂点与错误分类、生成物 v3、前端预检与连线打回、DAG 与施工顺序、5 个开放项 |
| `store-adapter-onboarding-2026-12-16.md` | Store 适配器接入：`tx.DB`/`sqltext` 纯层、本地 `WrapSQL` 模板、事务写法、assembly 接线、canvas 消费包边界与验收清单 |
| `consumer-capability-alignment-2026-12-17.md` | 消费包与能力包对齐裁决：消费端优先对齐能力包、能力不够扩能力包、能力包 DTO 不下沉 foundation、零适配器直注 / 薄转发端口 / 反向消费、assets scope 查询要求、模型目录归 logicalmodel、advisory 对齐守卫口径 |
| `agent-sdk-v2.md` | Agent 门面、谁维护什么、会话规则、每轮执行规则、授权审批 |
| `agent-sdk-v2-interfaces.md` | 包边界、工具/上下文合同、面板管理 API、`sdkapp` 生产桥、守卫 |
| `2026-12-14-agent-session-management.md` | 面板协议冻结、会话持久化、M0–M6 施工排程 |
| `creationplatform-decommission-decision-2026-12-12.md` | 消费方清单、A/B/C 判定、能力包补口、不投入清单 |
| `creationplatform-external-facade-decision-2026-12-12.md` | 薄层门面边界、迁移顺序、防回涨守卫 |

---

## 协作与施工纪律（三层派工 / 多 agent 施工，2026-12-24 硬约束）

适用：任何由总控 agent 派发的多面/多波次施工。与 §10 写域纪律并行生效。

1. **三层派工**：任何面、任何波次一律「**总控 → 面控 agent → 施工子 agent**」。总控先任命面控主 agent，由面控接该面裁定、把该面拆成窄写域施工子 agent（同一文件只归一个子 agent）、盯进度、处理卡点、汇总并复跑本面验收；**总控不直派施工子 agent**。
2. **集成专项化**：集成者工作单设「**专项集成 agent**」统一 owner——`assembly/**`、`cmd/**`、`scripts/arch/**` 与守卫、`web/scripts/guard*.mjs`、声明三件套、根配置，以及按包显式路径的 git 提交；总控只任命与监督确认。
3. **移交落档**：需移交专项会话 / 外部环境 / 排除面的事项必须落进**专项移交文档**（`admin-handoff-*.md` 类：对象、现状、需求、证据、验收·退出条件、状态），不得在裁定表里口头悬置；裁定表与待办表只留指针。
4. **先合同后并行**：跨包接口形状（金额类型、`referenceKey` 入参、DTO 字段、端口方法集）必须在裁定/合同阶段钉死再并行施工；否则必出事后「跨包端口对齐」返工。
5. **上下文纪律**：施工子 agent 只带本面裁定行 + 相关文件清单 + 验收命令，不重复灌全量背景文档；文档状态只在**单一总账**更新一次；子 agent 验收按包跑（`go test ./capability/<pkg>/...` + `arch --scope`），全量 `go build ./...` / `arch` 只在跨包集成时跑一次。
6. **写域纪律**（引用 §10 与 §2）：共享文件单 owner、子 agent 禁 git 写（不 add/commit/rebase/reset/checkout/stash）、不新建 `*.md`、不碰排除面（agent/skills 族、model/logicalmodel/channel/provider-catalog/model-defaults、channeladmin 写域、workbench/drama/ecommerce 等）；无兼容层/双读/deprecated/过渡开关。
7. **面控 checkpoint**：面过宽或久未产出可验证交付时，总控要求面控/施工立刻 checkpoint（保留工作区改动、停扩展、按模板回报已完成项+未完成项+拆分建议），再由面控拆窄重派，不硬扛。
8. **文档 owner**：账本/移交类文档由总控指定的「账本文档面控」统一维护（唯一写域 `docs/**`），其他 agent 只回报不改。
