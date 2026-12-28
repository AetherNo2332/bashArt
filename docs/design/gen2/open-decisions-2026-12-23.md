# 跨域未决清单（open decisions，2026-12-23）

> 状态：**未决清单，不是裁决**。本文是**本轮跨域未决项的唯一清单载体**——每条固定给出：编号、事项、现象/证据（文件:行，逐条实读核对）、候选口径（并列，不预设裁决）、倾向（标注为倾向、须注明拍板人）、当前阻塞了哪批施工、结项条件、关联提交。
> **为什么单独立这份文件**：`docs/design/gen2/technical-debt-ledger.md` 第 3 行自述「本文只收录 canvas 跨子包轴散居分析挖出的条目」；把 drama / 前端分层 / admin 形态名 / stores 归属等跨域未决项写进去会破坏它自己的范围声明，等于在既有台账里塞第二份不相干的清单。故本文与该台账**分工明确、互不重叠**。
> **与其它台账的关系**：canvas 域内轴散居类债务见 `technical-debt-ledger.md`（DEBT-CANVAS-AX-01 ~ AX-05）；跨端清单台账见 `declaration-ledger.md`；拍板范式见 `debt-rulings-2026-12-21.md`。本文**不复制**它们的条目内容，只在必要时做**一行指针**。
> **纪律**：每条「倾向」都标注为倾向，裁决权归「须拍板人」栏列出的人；**倾向不是裁决**。§2.1 判据总则（`AGENTS.md`）是唯一判据来源，本文不新增判据。

## 0. 本清单的读法

- **编号**：`OD-2026-12-23-nn`。`OD` = open decision；日期固定为本轮盘点日，编号不复用、不回收。
- **状态词**：**待裁定** = 缺陷/缺口已坐实，修法或归属需责任人先拍板；**已结项** = 实现与文档口径均已落地，本条不再跟踪；**待施工** = 口径已定、施工未开始；**观察项** = 已登记的形态事实，**不单方面裁定**，仅供后续评审取用。（原「已落地·守卫侧未清理」一词随 OD-2026-12-23-02 结项而**不再有使用者**，按「无使用者即移除」的约定已从本词表删除；该形态若再次出现，须在新增使用者时一并补回该词。）**2026-12-24 回填词**：**已落盘待接线** = 后端实现 / 契约已落盘，assembly 接线、前端消费或回归待收口；**已落盘待前端** = 后端已落、前端波次待派；**移交 channel 专项** = 归属 channel / 上游专项会话，本批不派写；**维持默认** = 经用户确认沿用集成者默认口径，不再上抛。
- **证据纪律**：每条证据都带 `文件:行`，**逐条实读核对**（2026-12-23 核对）；行号以核对时的仓库状态为准，行号漂移即失效，需重新核对。
- **不按数量判**：条目只描述**性质**（两份清单 / 归属散居 / 守卫缺位 / 形态事实），不描述行数、文件数、符号数。

---

## OD-2026-12-23-01 · `capability/agentgateway` 的归属——已结项

### 事项

该能力包此前登记为【待裁定】（归属候选：① 补齐为标准能力包；② 整体移出 `capability/`）。本轮它**已按口径 ① 落地**，AGENTS.md 的三处口径（§2 目标仓库形状、§3.1 能力包表、§3.1 专段）**已回填**（提交 `b0622477d`）。本条**已结项**，**不是待裁定**。

### 现象 / 证据（逐条实读核对）

**已落地形态**（提交 `b68910e6b`）：

- `backend/capability/agentgateway/api/contract.go:1-11` — `api/` 包自述：「the contract lives in api/, the credential rules in token/, the operation journal in operations/ and the HTTP transport in surface/http」。
- `backend/capability/agentgateway/facade.go:1-13` — 域根包自述：「The domain root is a thin aggregate」；同文件 `:22-30` 是类型别名（`DelegationClaims` / `ApprovalClaims` / `ApprovalTarget` / `ApprovalBinding` / `ApprovalExpiry` / `PlatformError` / `Config`），`:32-56` 是常量别名，`:58-100` 是**单行转发**（`return token.SignToken(...)` 等）。
- `backend/capability/agentgateway/module.go:36` — `func New(deps api.Deps) (*Module, error)`：域根唯一构造入口，形状为 `New(Deps)`（其上 `:33-35` 是构造期 fail-closed 的自述注释）。
- `backend/capability/agentgateway/token/token.go:1-11` — 新不变量子包 `token/`（凭证轴）：「owns one invariant: a caller may only act under a credential the capability itself signed, and a caller may only act on what it owns」；同文件 `:95` `SignToken`、`:251` `AuthenticatePlatform`（平台认证顺序）、`:284` `RequireDelegatedOwner`（归属规则）。
- `backend/capability/agentgateway/surface/http/handler.go:18` — HTTP 适配面在 `surface/http/`：`"net/http"` 只出现在 `surface/http/` 下（`grep -r "net/http" backend/capability/agentgateway` 命中 13 处，**全部**在 `surface/http/`）。
- `backend/capability/agentgateway/api/deps.go:17-31` — `OwnerIdentity` 端口与 `Deps` 结构体落在 `api/deps.go`（G3 要求端口仅组合根引用，故 `facade` 不能别名 `Deps`）。
- `backend/assembly/agentworker_wiring.go:155` — 组合根注入形态：`agentgateway.New(agentgatewayapi.Deps{`。
- `backend/capability/agentgateway/api/contracttest/contracttest.go:78` — `func Run[T any](t *testing.T, newModule func(api.Deps) (T, error))`：契约测试按 §R5 落在 `api/contracttest/`。

**整改前的旧形态**（提交 `b68910e6b` 的父提交快照，保留作历史）：

- `b68910e6b^:backend/capability/agentgateway/approval.go:10`、`config.go:13`、`gateway.go:11`、`ownercheck.go:7`、`tokens.go:10` — 域根 5 个生产 `.go` **全部** import `net/http`。
- `b68910e6b^:backend/capability/agentgateway/gateway.go:180` — `func (g *AgentWorkerGateway) ServeHTTP(w http.ResponseWriter, r *http.Request)`：域根直接实现 `ServeHTTP`——**域根即 IO 适配面**。
- `b68910e6b^:backend/capability/agentgateway/gateway.go:25` / `:43` — 旧域根类型 `AgentWorkerGateway` 与 `func New(deps Deps) (*AgentWorkerGateway, error)`。

**同域边登记**：

- `backend/scripts/arch/dag.txt:64` — `agentgateway . token`：域根 → `token` 的同域邻接边已登记（提交 `02154f348`）。

**IO 名册现状**：

- `backend/scripts/arch/g5_subpackage_discipline.go:36` — `func ioRoster()` 是 IO 能力名册的唯一真源，当前 11 个成员：`store` / `billing` / `assets` / `task` / `generation` / `audit` / `eventbus` / `policysettings` / `identity` / `db` / `sql`——**不含 `agentgateway`**。
- `backend/scripts/arch/g5_subpackage_props.go:65-77` — `rosterSibling` 的判定：只有「被 import 的**兄弟**包」且**包名**在名册里才判红。

### 候选口径

- **口径 ①（实际采用）**：保留在 `capability/`，按标准能力包形状落地——`api/` 契约面 + 域根 `facade.go` + `module.go` + 不变量子包 `token/` + `surface/http/` 适配面。
- **口径 ②（被放弃）**：整体移出 `capability/`（判为基础设施 / 外部网关代理）。**放弃理由**：该包确实在做能力包的事（审批、令牌、归属校验），且持有自有的表与语句（`backend/capability/agentgateway/operations/store/store.go:16` 是自有语句常量），具备能力包要件；缺的是**形状**，不是**归属**。

### 倾向

不适用——口径 ① **已落地**，无待拍板项。**文档口径回填已完成**（提交 `b0622477d`），本条**已结项**。

### 当前阻塞了哪批施工

无。落地已完成（`b68910e6b` + `02154f348`），文档口径亦已回填（`b0622477d`），本条**已结项**。

### 结项条件

AGENTS.md 三处口径回填完毕（§2 清单、§3.1 表、§3.1 专段）即结项。**已满足**（提交 `b0622477d`）——本条已结项。

### 关联提交

- `b68910e6b` — `refactor(agentgateway): 代理网关 - 域根 IO 适配面整改为 api 契约面 + module + surface/http 标准能力包形状`。
- `02154f348` — `fix(arch): agentgateway - 补登 域根→token 同域邻接边到 dag.txt 登记表`。
- `b0622477d` — `docs(arch): 架构口径 - agentgateway 归属落地回填与跨域未决项清单载体新建`（本条口径回填：AGENTS.md §2 目标仓库形状、§3.1 能力包表、§3.1 专段、§6 IO 名册行已改为「已落地」并附本条提交号）。

---

## OD-2026-12-23-02 · `web/src/contracts/` 的归属——已结项

### 事项

该顶层目录此前登记为【待裁定】（四条候选口径并列）。本轮**已裁定并入 drama 域**（口径 ①，走跨端声明三件套），前端手抄件已删、**目录已不存在**；**守卫侧登记也已清理**（提交 `8086195f5`：`SRC_LAYERS` 里的 `contracts` 条目已整条删除）。本条**已结项**。

### 现象 / 证据（逐条实读核对）

**已落地形态**（提交 `6568f5444`）：

- `web/src/contracts/` — **目录已不存在**（提交 `6568f5444` 删除了唯一文件 `web/src/contracts/drama-limits.ts`；该提交后目录为空并已消失；`Test-Path web/src/contracts` 返回 `False`）。
- `web/src/features/drama/model/limits.ts:1` — 前端限额表改为**只读后端生成物**：`import artifact from './generated/drama-limits.json'`；同文件 `:24` — `export const DRAMA_LIMITS: DramaLimits = artifact`（导出面与生成物逐项一致，不筛键、不改值、不加默认值）。
- `web/src/features/drama/model/limits.ts:3-17` — 文件头写明三件套：真源是后端 `modules/drama/api` 里带 `Limits fixed by the Drama plan` 标记的 const 块，由 `api/declgen_test.go` 单向生成；前端**不得手写任何限额数值**。
- `backend/modules/drama/api/contract.go:31` — 后端真源的 const 块标记注释 `// Limits fixed by the Drama plan.`。
- `backend/modules/drama/api/declgen_test.go:36` — `const limitsBlockMarker = "Limits fixed by the Drama plan"`：生成器按**文档注释标记**圈定 const 块（不按常量名硬选）。
- `backend/modules/drama/api/declgen_test.go:40` — `const limitsArtifactRelPath = "../../../../web/src/features/drama/model/generated/drama-limits.json"`：生成物出口路径。
- `backend/modules/drama/api/declgen_test.go:259` — `func TestDramaLimitsArtifactCurrent(t *testing.T)`：逐字节陈旧检查。
- `web/src/features/drama/model/limits.test.ts` — 前端侧窄测（随同批新增）。

**守卫侧已清理**（提交 `8086195f5`）：

- `web/scripts/guard.mjs:1970` — `SRC_LAYERS` 的声明位置；**清单里已无 `contracts` 条目**（原 `status: 'pending-decision'` 条目已整条删除）。
- `web/scripts/guard.mjs:2000-2013` — `G41` 顶层分层清单硬门（报告点 `:2009`）：清单外顶层目录即红。**`web/src/contracts/` 若被重建 → 直接判红，无豁免**。
- `web/scripts/guard.mjs:2015-2026` — `G41a` 待裁定层 observe 通道：**机制保留**（登记于 advisory 表 `:223`），当前清单**无待裁定层**故不触发。
- `web/scripts/guard.test.ts:1130` — 元测试用例已改为「G41 待裁定层已裁定：contracts/ 不再是登记层，清单外顶层目录即红（G41a 机制保留）」，并断言输出 `not.toContain('G41a')`。

**三件套第三件（禁手写守卫）同批落地**：

- `web/scripts/guard.mjs:1879` — `handwritten-limit-mirror` 使用处：前端出现「生成物派生键名 → 字面量数值」的对象属性赋值即红。
- `web/scripts/guard.mjs:294` — `CROSS_END_LIMIT_ARTIFACTS`：登记 drama 限额表生成物 `src/features/drama/model/generated/drama-limits.json`（**位置事实登记，不登记任何键名 / 数值**）；键名运行时派生（`:302` 的 `CROSS_END_LIMIT_KEYS`）。
- `web/scripts/guard.test.ts:1148` — 元测试：手写限额表即红、改读生成物即绿；负例夹具 `web/scripts/fixtures/violations/src/features/beta/model/handwritten-limits.ts`。

### 候选口径

- **口径 ①（已裁定并落地）**：并入 drama 域 + 走跨端声明三件套（后端 `modules/drama/api/contract.go` 为唯一真源 → 前端生成物 → 逐字节陈旧检查 + 禁手写守卫）。
- **口径 ②（被放弃）**：升为跨域 contracts 层（`services/api/`）——被放弃，因为该表是 **drama 域专属**，其它 feature/capability 零消费。
- **口径 ③（被放弃）**：归 `foundation/`——被放弃，因为该表带 drama 业务语义，不属「无业务语义纯合同」。
- **口径 ④（被放弃）**：保留顶层但补准入判据——被放弃，因为顶层单文件层就是「规划外层」，保留即保留一个无消费方的空层。

### 倾向

不适用——口径 ① **已由用户于 2026-12-23 裁定并落地**。**依据**：该表是 drama 域专属、其它 feature/capability 零消费（消费点全部在 `web/src/features/drama/`）；且它是后端限额表的**未登记手抄**（`web/src/contracts/drama-limits.ts` 手写 13 个键，而后端真源生成物 `web/src/features/drama/model/generated/drama-limits.json` 有 21 个键——两份不等，手抄件是缺了 8 项的**不完整副本**）。

### 当前阻塞了哪批施工

无。落地已完成（`6568f5444`），**守卫侧清理亦已完成**（`8086195f5`）；跨端声明三件套三件齐备（唯一真源 → 生成物 → 逐字节陈旧检查 + 禁手写守卫），本条**已结项**。

### 结项条件

B2b 落地：`web/scripts/guard.mjs` 的 `SRC_LAYERS` 中 `contracts` 条目移除（或改 `status`），`web/scripts/guard.test.ts:1130` 的用例相应更新，AGENTS.md §6「目录黑名单（前端）」与 §7.1 的 `contracts` 层描述同步订正。**已满足**——守卫侧（`8086195f5`）与文档口径回填（本批 `docs(arch)` 提交）均已落地；本条**已结项**。

### 关联提交

- `6568f5444` — `refactor(drama): 短剧 - 限额表归位 drama 域并改读后端生成物，删除前端手抄 contracts 层`。
- `1bce84fc4` — `feat(drama): 短剧 - 限额表跨端声明生成器与陈旧守卫`（后端真源与生成器）。
- `b0622477d` — `docs(arch): 架构口径 - agentgateway 归属落地回填与跨域未决项清单载体新建`（本条口径回填的**中间态**：AGENTS.md §7.1 目录树与 `contracts/` 段、§6「目录黑名单（前端）」行当时按「已落地·守卫侧未清理」口径订正——该中间态已被 `8086195f5` 取代）。
- `8086195f5` — `feat(web): 前端守卫 - 拦截手写跨端数值清单并清理已裁定的 contracts 层登记`（守卫侧清理：`SRC_LAYERS` 删 `contracts` 条目、重建目录由 `G41` 直接判红无豁免、`G41a` 机制保留；同批新增 `handwritten-limit-mirror` 硬判与 `G42` advisory）。
- 本批 `docs(arch)` 提交 — 文档口径回填：AGENTS.md §6「目录黑名单（前端）」行、§7.1 `contracts` 段、§2.1 跨端清单登记、§11 文档索引，与本条同步订正。

---

## OD-2026-12-23-03 · `web/src/features/admin/model/ports` 形态名与 G8 任意深度档——已结项

### 事项

G8 目录名黑名单的 `scope: 'root'` → `'any'` 切换，前提是**先裁决**「一轴一文件端口声明目录用哪个目录名」。本轮**已裁定并落地**：admin 域的端口声明目录由 `ports/` **改名为 `axes/`**（消名，不再命中黑名单名），同时 G8 切换到任意深度档。

**口径已定、提交已发生**，AGENTS.md §6「目录黑名单（前端）」条目原写着旧路径与「未裁决」表述，**已按落地现实回填**（提交 `b0622477d`）——本条**已结项**。

### 现象 / 证据（逐条实读核对）

**已落地形态**（提交 `eba2b3ab6`）：

- `web/src/features/admin/model/axes/` — 目录存在，共 22 个轴文件（提交前为 `model/ports/` 的 22 个文件，改名为纯 rename，`git show --stat eba2b3ab6` 显示 22 个文件均 0 行变化）。
- `web/src/features/admin/model/ports.ts:25-46` — 聚合文件改为从 `./axes/<轴>` 导入；同文件 `:9` 文件头写明「每条轴的端口契约声明在 ./axes/ 下的同名文件（目录 = 能力轴声明面：一个文件一条轴）」。
- `web/scripts/guard.mjs:1009` — `const PORT_AREA_NAMES = {`：端口声明区的**单处登记**，扫描范围 / 锚点语义 / G20 文案全部从它派生，不按域的具体路径硬编码（同文件 `:1013` 是目录形态登记项 `dir: ['axes']`）。
- `web/scripts/guard.mjs:1941-1950` — `FORBIDDEN_DIRS`：8 个黑名单名**全部**为 `scope: 'any'`（原先 `domain` / `application` / `adapters` / `ports` 四条是 `scope: 'root'`）——**切换已发生**。
- `web/scripts/guard.mjs:2048-2049` — `forbiddenDirs` / `walkForbiddenDirs`：判定改读登记项的 `scope`。
- `web/scripts/guard.mjs:2054` — 命中条件 `rule && (depth === 0 || rule.scope === 'any')`。
- `web/scripts/guard.test.ts:1028-1029` — 元测试夹具：「⑥ 域内合法形态：model/axes/（一轴一文件的端口声明目录形态，目录名见 PORT_AREA_NAMES 登记）不判红 → 绿。」
- `web/scripts/guard.test.ts:667-669` — G21 端口声明区目录名登记驱动的用例，夹具路径 `features/admin/model/axes/audit.ts`。
- `web/scripts/guard.test.ts:555-557` — 「端口声明在子目录下仍被扫描：model/axes/<轴>.ts 的 G24/G24b/G22a 照常生效，删掉即绿」。

**改名后仓库内黑名单目录名的实际存量**（`Get-ChildItem -Recurse -Directory web/src -Include 'ports','domain','application','adapters','shared','common','pkg','utils'` 命中）：

- `web/src/app/adapters` — §7.12 登记的**装配位置**（`web/scripts/guard.mjs:1979` 的 `registeredAssemblyDirs: ['adapters']`），不是域内分层桶。
- `web/src/shared` — §7.1 登记的**合法层**。
- `web/src/features/admin/model/axes`、`web/src/features/agent/model/configs`、`web/src/features/agent/model/run-request` — **均不在** 8 名黑名单内。

### 候选口径

- **口径 ①（实际采用）**：端口声明目录改用**不在黑名单内**的语义名（`axes/`，即「能力轴声明面」），同时把 G8 全部 8 名切到任意深度档——**改名 + 切档同批落地**，避免「切档后才命中既有合法形态」。
- **口径 ②（被放弃）**：保留 `ports/` 目录名，改为给 G8 加例外名单——被放弃，因为例外名单是「已知违规仍放过」，与 §6「零 baseline」冲突，且改一次名即可消解。

### 倾向

不适用——口径 ① **已落地**（提交 `eba2b3ab6`）。**实际提交号以集成者回填为准**（本条记的是该提交已发生，落地形态已实读核对）。

### 当前阻塞了哪批施工

无施工阻塞。原阻塞的是 **AGENTS.md 文档口径**：§6「目录黑名单（前端）」条目原写 `scope: 'root'` 两档、旧路径 `web/src/features/admin/model/ports/`，并标「【候选口径·未裁决】…本批不做该切换」——**与已落地的现实相反**，已订正（提交 `b0622477d`）。

### 结项条件

AGENTS.md §6 该条目与 §10.1 / §10.3 的相关实证路径引用全部订正为 `axes/` 与「任意深度档」，即结项。**已满足**（提交 `b0622477d`）——本条已结项。

### 关联提交

- `eba2b3ab6` — `refactor(web): admin 端口声明目录消名（ports/→axes/）+ 端口声明区登记化 + G8 任意深度`。
- `3240c816b` — `adapters` 一侧已消名为不变量目录 `model/run-request/`（另一侧的先例，形态名由「技术分层名」改为「不变量语义名」）。
- `b0622477d` — `docs(arch): 架构口径 - agentgateway 归属落地回填与跨域未决项清单载体新建`（本条口径回填：AGENTS.md §6「目录黑名单（前端）」行、§10.1 第二/五步、§10.3 失败语义表的路径与行号引用已订正为 `axes/` 与「任意深度档」）。

---

## OD-2026-12-23-04 · `web/src/stores/` 的归属——待裁定

### 事项

`web/src/stores/` 在 §7.1 的目标目录树里是**规划位置**，但**实现不存在**——各域真源实际落在各域 `model/store*.ts`。是否补建该顶层目录、以及顶层树里这条该保留还是删除，属**待裁定**。

### 现象 / 证据（逐条实读核对）

- `AGENTS.md:289` — 目标目录树里该行标注「【规划存在、实现不存在】最小原子真源；真源实际落在各域 `model/store*.ts`」。
- `web/src/stores` — **目录不存在**（`Test-Path web/src/stores` 返回 `False`）。
- `web/src/features/agent/model/store.ts:1` — `import { create } from 'zustand'`：agent 域的真源是域内 `model/store.ts`（同目录另有 `store-conversation.ts` / `store-data.ts` / `store-layout.ts` / `store-surface.ts` 四个分片）。
- `web/src/features/canvas/model/store.ts:1` — 同形态：canvas 域真源也在域内 `model/store.ts`（另有 `store-conflicts.ts` / `store-drafts.ts` / `store-models.ts` / `store-notices.ts` / `store-session.ts` / `store-ui.ts`）。

### 候选口径

- **口径 ①**：删掉目标树里的 `stores/` 行——**承认现状**（真源就在各域 `model/`，顶层目录没有消费方，建了就是空目录）。
- **口径 ②**：保留 `stores/` 并补建——作为跨域共享的最小原子真源。代价：当前**没有任何消费方**跨域读 store；先建后用是「预留式抽象」。
- **口径 ③**：保留 `stores/` 行但只作为「规划位置」长期挂账，注明实现落在各域——即现状写法，但措辞要改成明示「不打算建」。

### 倾向

**倾向口径 ①**（删掉目标树里的该行，或改写为明示「真源在各域 `model/store*.ts`，不设顶层目录」）。理由：§2.1「声明单一真源」+「归属唯一」——真源已唯一落在各域，顶层再建一份即第二份；且无消费方。**倾向不是裁决**。

### 当前阻塞了哪批施工

不阻塞具体施工面；但目标目录树（§7.1）是前端新批次「往哪放」的参照，挂着一条**规划存在、实现不存在**的位置会让后续批次反复犹豫。

### 结项条件

责任人拍板后：§7.1 目标目录树同步订正，且若选口径 ② 则需同时给出首个真实消费方（否则仍应回到口径 ①）。

### 关联提交

无（纯口径项，尚未施工）。

- **状态（2026-12-24 回填）**：暂缓（不动 drama / workbench 面；`stores/` 归属随同批前端判据收口），本轮不施工，随 drama / workbench 面重设计批次再裁定。

---

## OD-2026-12-23-05 · 前端 `capabilities/{drama,project,workbench}` 三个包无后端 capability 对应物——待裁定

### 事项

`AGENTS.md` §7.13 写明「能力包 `web/src/capabilities/<name>/`（与后端 `backend/capability/*` **同名同边界**）」。但前端 `capabilities/` 实有 18 个包，其中 `drama` / `project` / `workbench` 三个**在后端 `backend/capability/` 没有同名对应物**——后端它们是**业务域**（`backend/modules/`）。这三个包是「前端自造能力包」还是「后端业务域的前端投影」，需**待裁定**。

### 现象 / 证据（逐条实读核对）

- `AGENTS.md:433` — §7.13 的口径原文：「能力包 `web/src/capabilities/<name>/`（与后端 `backend/capability/*` 同名同边界）」。
- `web/src/capabilities` — 实有 **18** 个子目录：`affiliate` / `agent` / `announcements` / `assets` / `audit` / `billing` / `channeladmin` / `drama` / `identity` / `logicalmodel` / `mail` / `payment` / `policysettings` / `project` / `protocol` / `storage-quota` / `task` / `workbench`。
- `backend/capability` — 实有 **18** 个子目录：`affiliate` / `agentgateway` / `announcements` / `assets` / `audit` / `billing` / `channeladmin` / `eventbus` / `generation` / `identity` / `logicalmodel` / `mail` / `payment` / `policysettings` / `protocol` / `provider` / `storagequota` / `task`。
- **集合差**（逐一比对两个目录列表）：前端独有 = `agent` / `drama` / `project` / `storage-quota` / `workbench`；后端独有 = `agentgateway` / `eventbus` / `generation` / `provider` / `storagequota`。
- `backend/modules/drama/module.go:1` — `package drama`：后端 drama 是**业务域**（`modules/`），不是能力包。
- `backend/modules/project/module.go:1` — `package project`：同上。
- `backend/modules/workbench/module.go:1` — `package workbench`：同上。
- `web/src/capabilities/drama/contract.ts:7` — `export interface DramaWorkSettings`：该包持有一份 **drama 业务域**的 wire 合同（业务语义，非能力语义）。

**命名差异的两处旁证**（同属「同名同边界」口径的偏差，一并登记，不单方面裁定）：

- `web/src/capabilities/agent/` vs `backend/capability/agentgateway/` — 同一边界、**名字不同**。
- `web/src/capabilities/storage-quota/` vs `backend/capability/storagequota/` — 同一边界、**连字符写法不同**。

### 候选口径

- **口径 ①**：承认前端 `capabilities/` 层存在「业务域投影」这一类包——把 §7.13 的口径从「同名同边界」改为「同名同边界**或**明确登记的前端业务域投影」，并逐个登记这三个包。
- **口径 ②**：把这三个包迁出 `capabilities/`，改放 `features/`（前端能力包层只保留与后端 capability 一一对应的包）。代价：前端能力包层失去跨域复用的合同出口。
- **口径 ③**：后端补建 `capability/drama` / `capability/project` / `capability/workbench`。代价：把业务域抬成能力包，违反 §3.1「业务域薄、能力包厚」——**不推荐**。
- **口径 ④**：§7.13 的「同名同边界」口径收紧为**硬约束**，并把 `agent` / `storage-quota` 的命名差异一并改齐。代价：改名波及 import 与文档引用面。

### 倾向

**倾向口径 ①**（把「业务域投影」显式登记为前端能力包层的一种合法形态，并同时登记 `agent` / `storage-quota` 的命名偏差）。理由：前端能力包层的职责是「与后端能力面一致的合同 DTO + 客户端端口 + 适配器」，而 `capabilities/drama` 持的正是 drama 域的 wire 合同——它的**消费方跨域**（装配层 `web/src/app/adapters/drama-capability-ports.ts:1` 从 `@/capabilities/drama` 取 `DramaAdapter`），放 `features/` 会让装配层反向依赖业务域门面。**倾向不是裁决**。

### 当前阻塞了哪批施工

不阻塞具体施工面；阻塞的是**「前端能力包层能放什么」这一判据的确定性**——口径不落，下一批新增前端包时无法判断该放 `capabilities/` 还是 `features/`。

### 结项条件

责任人拍板后：§7.13 口径同步订正，且三个（实为五个：含命名偏差）包逐个登记或改齐。

### 关联提交

无（纯口径项，尚未施工）。

- **状态（2026-12-24 回填）**：暂缓（不动 drama / workbench 面），本轮不施工；随 drama / workbench 面重设计批次再裁定。

---

## OD-2026-12-23-06 · `capabilities/drama` 存在两套重叠的 wire 合同——待裁定

### 事项

前端 drama 能力包内 `contract.ts` 与 `contracts.ts` **各写一遍**同名同形状的 wire 合同——这是**第二份清单**。两份谁是真源、另一份如何处置，需**待裁定**（处置方向与 OD-2026-12-23-05 的口径联动）。

### 现象 / 证据（逐条实读核对）

**`web/src/capabilities/drama/contract.ts` 的导出面**（`grep -n "^export"` 实读）：

- `:1` `DramaWorkStatus`、`:2` `DramaWorkMode`、`:3` `DramaStage`、`:4` `DramaConfirmScope`、`:5` `DramaEpisodeStatus`
- `:7` `DramaWorkSettings`、`:15` `DramaWork`、`:25` `DramaChapterSummary`、`:31` `DramaEpisode`、`:44` `DramaWorkDetail`
- `:49` `CreateWorkInput`、`:58` `ImportChapterInput`、`:62` `DramaDispatchResult`、`:67` `DramaJobResultOutcome`、`:75` `DramaWorkAdvance`、`:80` `DramaCut`、`:86` `DramaEpisodeContext`、`:94` `DramaEpisodeSelection`
- `:99` `DramaAdapter`（聚合端口）
- `:143` `DramaErrorCode`、`:155` `DramaError`、`:162` `DramaApiError`

**`web/src/capabilities/drama/contracts.ts` 的导出面**（`grep -n "^export"` 实读）：

- `:9` `DramaWorkSettings`、`:18` `DramaWorkDTO`、`:29` `DramaChapterSummaryDTO`、`:36` `DramaEpisodeDTO`、`:53` `DramaWorkDetailDTO`
- `:59` `DramaCreateWorkRequest`、`:69` `DramaUpdateSettingsRequest`、`:75` `DramaChapterInput`、`:80` `DramaImportChaptersRequest`、`:86` `DramaImportResultDTO`、`:92` `DramaAutoSplitRequest`、`:97` `DramaCreateEpisodesRequest`、`:102` `DramaEpisodeContextDTO`
- `:121` `DramaError`

**重叠项**（两份各写一遍、形状等价或近似等价）：

| 形状 | `contract.ts` | `contracts.ts` |
| --- | --- | --- |
| 工作设定 | `:7` `DramaWorkSettings` | `:9` `DramaWorkSettings`（同名） |
| 工作 DTO | `:15` `DramaWork` | `:18` `DramaWorkDTO` |
| 章节摘要 | `:25` `DramaChapterSummary` | `:29` `DramaChapterSummaryDTO` |
| 剧集 | `:31` `DramaEpisode` | `:36` `DramaEpisodeDTO` |
| 工作详情 | `:44` `DramaWorkDetail` | `:53` `DramaWorkDetailDTO` |
| 创建请求 | `:49` `CreateWorkInput` | `:59` `DramaCreateWorkRequest` |
| 章节输入 | `:58` `ImportChapterInput` | `:75` `DramaChapterInput` |
| 剧集上下文 | `:86` `DramaEpisodeContext` | `:102` `DramaEpisodeContextDTO` |
| 错误信封 | `:155` `DramaError`（`kind: DramaErrorCode`） | `:121` `DramaError`（`kind` 为裸字面量联合） |

**三处已存在的形状漂移**（说明这不是「同一份的两个副本」，而是**两份各自演化的清单**）：

- `web/src/capabilities/drama/contracts.ts:45-47` — `confirmed_fingerprint?` / `confirmed_at?` / `prompt_fingerprint?` 三字段**只存在于** `contracts.ts` 的 `DramaEpisodeDTO`；`contract.ts:31-43` 的 `DramaEpisode` 没有这三个字段。
- `web/src/capabilities/drama/contracts.ts:63` — `mode: string`（**未收窄**）；而 `contract.ts:11` / `:53` 的 `mode` 是具名的 `DramaWorkMode` 联合类型。
- `web/src/capabilities/drama/contract.ts:143-154` — `DramaErrorCode` 是 `'drama.unauthenticated' | 'drama.denied' | ...`（**带 `drama.` 前缀**）；`contracts.ts:122-133` 的 `kind` 是 `'unauthenticated' | 'too_large' | ...`（**无前缀**）。同一错误分类，两套拼写。

**消费面**（决定哪一份是活的那一份）：

- `web/src/capabilities/drama/index.ts:1-3` — 包门面只再导出 `./adapter` 与 `./contract`：`export { createDramaAdapter, isDramaFeatureDisabled, type DramaAdapterDeps } from './adapter'`、`export { DramaApiError } from './contract'`、`export type * from './contract'`。**`contracts.ts` 未进包门面。**
- `web/src/app/adapters/drama-capability-ports.ts:1` — 装配层取 `import type { DramaAdapter, DramaWork, DramaEpisode as ApiEpisode } from '@/capabilities/drama'`（走包门面 → 即 `contract.ts` 一侧）。
- `web/src/features/drama/model/types.ts:2` — 业务域取 `DramaWorkSettings` 等（同样走包门面 → `contract.ts` 一侧）。
- `web/src/capabilities/drama/ports.ts:1-12` — **唯一** import `./contracts` 的地方（`from './contracts'`）。

### 候选口径

- **口径 ①**：以 `contract.ts` 为唯一真源（它已是活的那一份：包门面与两个消费方都走它），`contracts.ts` 整块删除或降级为内部实现。代价：`ports.ts` 需改指 `./contract`。
- **口径 ②**：以 `contracts.ts` 为唯一真源，`contract.ts` 删除。代价：包门面与两个消费方的 import 路径要改；且 `contracts.ts` 的 `mode: string` 与无前缀错误码**比 `contract.ts` 弱**——真源选它等于把收窄成果倒回去。
- **口径 ③**：两份都留，但把 `contracts.ts` 明确降级为「请求 DTO 子集」并改名以示区别。代价：仍是两份清单，只是加了免责声明——**不推荐**。

### 倾向

**倾向口径 ①**（`contract.ts` 为唯一真源）。理由：① 它是活的那一份（包门面 + 装配层 + 业务域三处消费都走它）；② 它的错误分类**带域前缀**（`drama.*`）、`mode` **具名收窄**，与 §2.1「声明单一真源 + 同一串 key 不得出现两次」一致；③ `contracts.ts` 当前**只被同包内一个死端口引用**（见 OD-2026-12-23-07），删除面极小。**倾向不是裁决**。

### 当前阻塞了哪批施工

不阻塞具体施工面；阻塞的是**「前端 drama 的 wire 合同真源在哪」**——不定真源，下一次改字段就会继续两边各改一半。

### 结项条件

拍板后：一份删除、另一份保留为唯一真源，`ports.ts` 的 import 改指真源，且**全仓 grep 不再出现第二份**同名形状；前端类型检查与窄测通过。

### 关联提交

无（纯口径项，尚未施工）。

- **状态（2026-12-24 回填）**：暂缓（不动 drama / workbench 面），本轮不施工；随 drama / workbench 面重设计批次再裁定。

---

## OD-2026-12-23-07 · `capabilities/drama/ports.ts` 的 `DramaApiPort` 全仓无引用——待裁定

### 事项

`web/src/capabilities/drama/ports.ts` 声明的 `DramaApiPort`（14 个方法）在**全仓无任何引用**——是**死端口声明**。删还是接，需**待裁定**（与 OD-2026-12-23-06 的处置联动：它正是 `contracts.ts` 的唯一消费者）。

### 现象 / 证据（逐条实读核对）

- `web/src/capabilities/drama/ports.ts:14` — `export interface DramaApiPort {`：声明起点；同接口方法见 `:15`（`listWorks`）、`:16`（`createWork`）、`:17`（`getWork`）、`:19`（`updateSettings`）、`:22`（`bindProject`）、`:25`（`importChapters`）、`:32`（`autoSplitEpisodes`）、`:38`（`createEpisodes`）、`:43`（`listEpisodes`）、`:45`（`getEpisodeContext`）、`:46`（`start`）、`:47`（`pause`）、`:48`（`resume`）。
- `web/src/capabilities/drama/ports.ts:1-12` — 该文件的全部 import 都来自 `./contracts`（`DramaAutoSplitRequest` / `DramaCreateEpisodesRequest` / `DramaCreateWorkRequest` / `DramaEpisodeContextDTO` / `DramaEpisodeDTO` / `DramaImportChaptersRequest` / `DramaImportResultDTO` / `DramaUpdateSettingsRequest` / `DramaWorkDetailDTO` / `DramaWorkDTO`）——**它正是 `contracts.ts` 的唯一消费者**。
- **全仓引用核对**：`grep -rn "DramaApiPort"` 在**整个仓库**只命中 **1 处**——`web/src/capabilities/drama/ports.ts:14` 自身的声明。**无任何 import、无任何实现、无任何消费方。**
- `grep -rn "capabilities/drama/ports"` — **0 命中**（无人按路径引用该文件）。
- `web/src/capabilities/drama/index.ts:1-3` — 包门面**未**再导出 `./ports`（只导出 `./adapter` 与 `./contract`）——该端口**没有出口**。

### 候选口径

- **口径 ①**：**删除** `ports.ts`（连带 `contracts.ts` 若按 OD-06 口径 ① 一并处置）。理由：14 个方法的端口没有任何实现也没有消费者，是纯死声明。
- **口径 ②**：**接线**——把 `DramaApiPort` 变成装配层实际注入的端口（当前 `web/src/app/adapters/drama-capability-ports.ts:1` 实现的是 `DramaAdapter` 形状）。代价：接口形状与既有 `DramaAdapter`（`web/src/capabilities/drama/contract.ts:99-143`）**不同构**，等于**第二份端口**——与 §2.1「声明单一真源」冲突。
- **口径 ③**：保留但标注为「预留端口」。**不推荐**：§3.1「通用层准入判据」的拒绝项明列「只服务单一消费者却夹带它的私有语义」「预留式抽象」。

### 倾向

**倾向口径 ①（删除）**。理由：全仓零引用 + 无出口 + 无实现；且它是 `contracts.ts` 唯一消费者——删掉它，OD-2026-12-23-06 的「第二份清单」问题**一并消解**。**倾向不是裁决**。

### 当前阻塞了哪批施工

不阻塞具体施工面；阻塞的是**「前端 drama 的端口声明真源在哪」**——现有两套端口（`DramaAdapter` 与 `DramaApiPort`）形状不同构，必有一套是多余的。

### 结项条件

拍板后：要么删除（并核 `grep -rn "DramaApiPort"` 归零），要么接线（并核 `grep -rn "DramaApiPort"` 有实现方 + 消费方，且与 `DramaAdapter` 不构成两份等价端口）。

### 关联提交

无（纯口径项，尚未施工）。

- **状态（2026-12-24 回填）**：暂缓（不动 drama / workbench 面），本轮不施工；随 drama / workbench 面重设计批次再裁定。

---


## OD-2026-12-23-08 · 跨端声明镜像的「陈旧检查」没有 CI 执行者——待裁定

### 事项

跨端声明三件套的第三件是「陈旧检查」。后端与前端两侧的检查都**已实现**，但**仓库没有 CI 配置**，这些检查**没有自动执行者**——只在开发者本地手动跑时才生效。是否引入 CI 执行者、由谁维护，需**待裁定**。

### 现象 / 证据（逐条实读核对）

- **仓库无 CI 配置**：`Test-Path .github` 返回 `False`；`Get-ChildItem -Recurse -Include *.yml,*.yaml` 在仓库根下只命中 `docker-compose.yml`（**不是** CI 定义）；无 `.gitlab-ci.yml` / `Jenkinsfile` / `Makefile`。
- `backend/modules/canvas/node/declgen_test.go:137` — `func TestDeclarationArtifactCurrent(t *testing.T)`：canvas 节点声明生成物的逐字节陈旧检查（真源常量块 → 生成物）。
- `backend/modules/canvas/node/declgen_test.go:27` — `const artifactRelPath = ../../../../web/src/features/canvas/model/generated/node-declarations.json`：生成物出口。
- `backend/modules/drama/api/declgen_test.go:259` — `func TestDramaLimitsArtifactCurrent(t *testing.T)`：drama 限额表生成物的逐字节陈旧检查。
- `backend/modules/drama/api/declgen_test.go:40` — `const limitsArtifactRelPath = ../../../../web/src/features/drama/model/generated/drama-limits.json`。
- `web/scripts/guard.mjs:207` — 前端侧的镜像声明规则条目 `declaration-mirror`（字段清单唯一真源／后端声明生成物）。
- `web/scripts/guard.mjs:267` / `:279` — 前端守卫读同一生成物 `src/features/canvas/model/generated/node-declarations.json`。
- `web/package.json:16` — `verify` 脚本：本地全量校验（i18n:check + typecheck + test + build + guard + size）。它**要人手动跑**。

### 候选口径

- **口径 ①**：引入 CI（GitHub Actions 或等价），把「后端 `go test` + 前端 `bun run verify`」列为必需检查。代价：需要 CI 平台与凭据决策（仓库当前无 `.github/`）。
- **口径 ②**：不引入 CI，改为**提交前钩子**（pre-commit / pre-push）跑窄检查。代价：钩子可被 `--no-verify` 绕过，强度弱于 CI。
- **口径 ③**：维持现状（本地手动），但把「跑陈旧检查」写进**提交前自检清单**（`AGENTS.md` §10.4 已有该位）。代价：仍是**人**是执行者，闸门强度取决于自律——这是当前状态。

### 倾向

**倾向口径 ①**（引入 CI 并把两侧陈旧检查列为必需）。理由：§2.1「跨端清单三件套」的第③件要求「陈旧检查 + 禁手写守卫」，**检查若不自动执行就等于没有闸门**；且 `.gitattributes:9-10` 的注释已自述这个风险（「闸门只在作者机器上绿，等于没有闸门」）。**倾向不是裁决**。

### 当前阻塞了哪批施工

不阻塞具体施工面；阻塞的是**「跨端声明三件套才算闭环」这一判据的可信度**——三件套的第③件目前只有名义上的执行者。

### 结项条件

责任人拍板后：CI 配置落地且**能在一次提交上跑红**（夹具：故意改坏生成物 → CI 报红）；两侧陈旧检查都进 CI 的必需项。

### 关联提交

- `21ff52d41` — `fix(gitattributes): 跨端声明镜像 - 固定生成物行尾为 LF，使逐字节陈旧检查在全新 Windows clone 上恒绿`（其注释记录了「闸门只在作者机器上绿」的风险）。

- **状态（2026-12-24 回填）**：按既有 `guards.yml` 销项——CI 已落地，两侧陈旧检查经 `.github/workflows/guards.yml` 执行；本 OD 不再待裁定。

---

## OD-2026-12-23-09 · 轴归属判据仍是语法代理，缺「轴 → 承载文件」声明真源——已结项

### 事项

「一轴一文件」是 §10.1 的核心判据。当前后端 observe 通道的轴归属判据是**语法代理**（靠「词表 + 记录形状」的语法特征近似），一个文件混**两条记录形状轴**不会被报出来。缺一份**机器可读的「轴 → 承载文件」声明真源**——这是该判据的下一层基础设施，**待立项**。

### 现象 / 证据（逐条实读核对）

- `backend/scripts/arch/g5_observe_advisory.go:530-538` — 判据的现行定义：「A vocabulary is the language one axis speaks」；值域声明轴 = 带自有值集合的具名标量类型；记录轴 = 其余类型声明；「One file owns at most one vocabulary of each kind, so a file that owns both carries two axes」。
- `backend/scripts/arch/g5_observe_advisory.go:545-546` — 两个词表种类常量：`axisValueVocabulary`（值域声明轴）/ `axisRecordVocabulary`（记录轴）。
- `backend/scripts/arch/g5_observe_advisory.go:602-606` — 归属的实现：`kind := axisRecordVocabulary`（非值域类型一律归记录轴）、`axis := axisID{owner: sf.Rel, kind: kind}`。
- `backend/scripts/arch/g5_observe_advisory.go:218` — 命中条件 `if len(rep.carried) < 2 { continue }`：一个文件**只**被算作携带一条记录轴时**不报**——**两条记录形状轴混在一个文件里，因同属「记录轴」这一 kind 而被合并成一条，不触发报告**。
- `backend/scripts/arch/g5_observe_advisory.go:199` — `func observeMultiAxisFiles(p *Project)`：多轴报告的入口（只报、不拦）。
- `backend/scripts/arch/g5_observe_advisory.go:594` — `func buildPackageVocabulary(pkg *Package)`：按**包**建词表索引（`axisOf` 按**声明名**索引，`owner` 记的是**文件**）。
- `backend/scripts/arch/g5_observe_advisory.go:629` — `func attributeFileAxes(idx *packageVocabulary, sf *SourceFile)`：按文件归轴。
- **无声明真源**：`backend/scripts/arch/` 目录下**没有**任何「轴 → 承载文件」的声明文件（该目录 36 个文件已逐个列出核对：唯一的声明型数据文件是 `dag.txt`——同域**邻接**表真源，不是轴归属表）；全仓 `grep` 亦未命中任何轴映射声明（`axisMap` / `axis-map` / `axis_manifest` 等均 0 命中）。

### 候选口径

- **口径 ①**：新增一份**机器可读的「轴 → 承载文件」声明真源**（每个域声明自己的轴与承载文件），observe 通道改为**按声明比对**（文件里出现的轴不在声明表 → 报）。代价：各域要补声明。
- **口径 ①′（实际采用·口径 ① 的变体）**：声明真源**不另建表**，改为**由承载单元自己在文件头自述**——`// axis: <轴ID> | root: <锚符号>`。observe 通道读**文件头**而不是读表。
- **口径 ②**：不新增声明表，改为**细化语法代理**——把「记录轴」按**声明名分组**再判（同一 kind 内多组即多轴）。代价：仍是语法近似，轴的语义靠猜。
- **口径 ③**：维持现状（observe 通道的语法代理 + 人工评审）。代价：§10.1 第四步「文件名按轴的语义命名」这条**人工必做项**没有机械支撑。

### 倾向 → 裁定（2026-12-23 用户拍板，四项全部取 A）

1. **判定单位** = 子包/门面级（capability 一子包一轴）+ 文件级（modules 一轴一文件）两套规则。**理由**：纯文件级会把 modules 侧「一子包多轴分文件」的合法形态全误报，等于自造假阳性。
2. **声明真源形态** = **文件头声明即真源**（口径 ①′）。**中心映射表方案被推翻**——它与文件头构成第二份真源（§2.1「声明单一真源」）。**代价如实登记**：文件头是**自证**，能证明「说了什么」，不能证明「是不是真」；它把「漏写」变红、把混轴变人工复核触发，不是他证。
3. **`api/` 契约面是否纳入** = 纳入，但**先分流存量再上机械判据（两阶段）**。**理由**：立即硬判会让守卫一开就红一片，看起来像守卫回归，违反 §10.4「条数变化有解释」。
4. **守卫强度** = **只 observe 不硬判**。**理由（用户原话）**：「可以不硬判，不然需要硬拆，observe 能指出就行」——硬判会迫使当场硬拆，而拆分与否应由域负责人按 §2.1 判据决定。

**口径 ①′ 相对口径 ① 的关键差异**：不新增中心映射表，改由**承载单元自己在文件头自述**。因此**包文档里的「文件 → 轴」清单必须删除且不得替换为新清单**（`backend/modules/canvas/node/node.go` 旧有的 8 行逐文件轴清单已删）。散文职责描述保留，但**不再用「本文件拥有 X 轴」重复认领**——认领只由 `// axis:` 行承担。

### 已落地形态

- **声明行格式**（唯一）：`// axis: <轴ID> | root: <锚符号>`，写在文件**首个注释块的第一行**（同一文件只允许一条）；`// axis: none` 是合法声明（表示本单元不承载业务轴）。
- **两套判定单位**：capability 不变量子包**一子包一轴**（轴 ID = `<能力包>.<子包目录名>`，声明写在门面 `<sub>.go`，子包内其它生产文件是同轴实现、不另声明）；modules 域内实现文件与 `api/` 契约面**一文件一轴**（轴 ID = `<域>.<scope>.<slug>`，声明写在文件自己的文件头）。
- **锚符号**：必须是本单元内真实存在的类型/常量；capability 子包的锚 scope 是**门面包**（不含 `internal/**`）——锚是本单元对外可见的实体；本单元确实无锚时写 `root: none`。
- **守卫**：`backend/scripts/arch/g5_axis_declaration.go`，六类迁移面（声明缺失 / 同一轴被多个单元声明 / 锚符号不在本单元 / 同一包内锚符号被两个轴声明 / 一个文件写了多条声明 / **新增 api 契约文件缺声明**（`G5-OBS-AXIS-API-UNDECLARED`，存量冻结清单 `backend/scripts/arch/api-axis-legacy.txt`））。**跨包同名锚符号不报**（不同包的同名类型是不同符号）。**永不产生 Finding、永不改退出码**。
- **`api/` 两阶段**：api 目录**只校验已有声明行、存量缺声明不报**（冻结清单 `backend/scripts/arch/api-axis-legacy.txt`）；新增 api 文件缺声明报 `G5-OBS-AXIS-API-UNDECLARED`（只 observe）；存量分流清单见 `docs/design/gen2/api-contract-axis-split-2026-12-23.md`。

### 当前阻塞了哪批施工

无。本条**已结项**。

### 结项条件

立项并落地：声明真源存在 + observe 通道读它 + 夹具证明「一个文件混两条记录形状轴」会被报出（**记号**：报告条数变化要有解释，同 §10.2 第 4 条）。**已满足**——声明真源 = 文件头自述，observe 通道读文件头，夹具覆盖六类迁移面且**只 observe 不判红**。本条**已结项**。

### 关联提交

- `a7d39686f` — `refactor(canvas): 画布 - @mention 解析归位引用归一轴，refs 包按一轴一文件拆分`（一轴一文件判据的首次大范围落地）。
- `f20c70af6` — `feat(arch): 架构守卫 - 轴声明 observe 规则与夹具`（守卫侧：六类迁移面 + 9 个夹具用例）。
- `9a2a5c23c` — `docs(capability): 能力包 - A-L 域不变量子包补轴声明行`（capability A–L 域 32 个子包门面）。
- `cef4e4c31` — `docs(capability): 能力包 - assets/identity/affiliate 的 api 契约面补轴声明行`（已拆轴三域 api 面 52 个文件）。
- `e91133094` — `docs(capability): 能力包 - M-Z 域不变量子包补轴声明行`（capability M–Z 域 45 个子包门面）。
- `2a95e372c` — `docs(modules): 业务模块 - 域内生产文件补轴声明行并删逐文件轴清单`（modules 域 38 个生产文件；`backend/modules/canvas/node/node.go` 的 8 行「文件 → 轴」清单已删，改为指向文件头声明）。
- `docs/design/gen2/api-contract-axis-split-2026-12-23.md` — api 契约面存量分流清单（本条第二阶段产物）。

---

## OD-2026-12-23-10 · 跨端声明镜像生成物缺「eol 规则」守卫——已结项

### 事项

根 `.gitattributes` 用**逐条路径规则**固定生成镜像的行尾（`text eol=lf`）。将来若**新增**一个生成镜像目录而忘记补 `.gitattributes` 规则，逐字节陈旧检查在 Windows 上会**误红**。本轮**已按口径 ① 落地守卫 `G42`**（advisory 观测：**只报告，不改 `.gitattributes`**）。本条**已结项**。

### 现象 / 证据（逐条实读核对）

- `.gitattributes:1-13` — 根级文件自述：「作用域严格限定在「生成物路径」，本文件不含任何全局行尾规则」；「在 Windows 全新 clone 上 git 会把索引里的 LF 落成 CRLF，逐字节检查必然误红 —— 闸门只在作者机器上绿，等于没有闸门」。
- `.gitattributes:15` — `/web/src/features/**/generated/*.json text eol=lf`：**唯一一条**覆盖 features 生成物的规则。
- `.gitattributes:16` — `/web/src/i18n/generated/** text eol=lf`：**唯一一条**覆盖 i18n 生成物的规则。
- **全仓共 2 条规则**，而仓库内的生成镜像有 4 个文件、跨 3 个目录：`web/src/features/canvas/model/generated/node-declarations.json`、`web/src/features/drama/model/generated/drama-limits.json`、`web/src/i18n/generated/boot-messages.json`、`web/src/i18n/generated/registry.ts`。
- `web/src/features/drama/model/generated/drama-limits.json` — 落在 `.gitattributes:15` 的 `features/**/generated/*.json` 通配内（**已覆盖**）。
- `web/src/features/canvas/model/generated/node-declarations.json` — 同上（**已覆盖**）。
- `web/src/i18n/generated/boot-messages.json` 与 `web/src/i18n/generated/registry.ts` — 落在 `.gitattributes:16` 的 `i18n/generated/**` 内（**已覆盖**）。
- **【已落地·2026-12-23】守卫 `G42`**（提交 `8086195f5`）：登记（advisory 表）`web/scripts/guard.mjs:224`；实现段 `:2071`；判定口径——`web/src` 下**实际存在**的 `generated/` 目录（`:2145` 的 `collectGeneratedDirs`）逐文件核对根 `.gitattributes` 的 `eol=lf` 规则（`:2125` 的 `loadLfRules`）；报告点 `:2162`（仓库根 `.gitattributes` 未找到）与 `:2184`（生成镜像未被覆盖）。**当前实测无漏配**——仓库现有 4 个生成镜像文件全部落在 `.gitattributes:15` / `:16` 两条规则内。

### 候选口径

- **口径 ①**：加一条**守卫**：扫描仓库内所有生成镜像路径，逐个断言 `.gitattributes` 有覆盖它的规则（缺一条即红）。代价：需定义「什么算生成镜像」的判据（当前靠路径约定 `generated/`）。
- **口径 ②**：把 `.gitattributes` 规则改成**按通配覆盖全部生成目录**（如 `**/generated/** text eol=lf`），新增目录自动覆盖。代价：通配面过宽，可能命中非生成物目录；且需确认 gitattributes 通配语法在本仓库的匹配行为。
- **口径 ③**：维持现状（逐条登记 + 评审时人工核对）。代价：新目录漏补即在 Windows clone 上误红——**正是 `.gitattributes:9-10` 自述的那个失败模式**。

### 倾向

不适用——口径 ① **已落地**（提交 `8086195f5`），无待拍板项。**残留边界（如实登记）**：`G42` 是 **advisory 观测**，漏配**不阻塞退出码**，只进观测清单；**若将来要把它升为硬门，需另开批次**（并需补「新增生成镜像目录未补 eol 规则」的失败夹具）。这是**已知边界**，不否定本条结项。

### 当前阻塞了哪批施工

无。守卫已落地（`8086195f5`），文档口径已回填；本条**已结项**。

### 结项条件

拍板后：守卫落地（任一口径）+ 夹具证明「新增一个未登记的生成镜像目录会被报出」。**守卫落地已满足**（`8086195f5` 落地 `G42`，判定面覆盖 `web/src` 下全部 `generated/` 目录）。**夹具一项未做**——`G42` 是 advisory 观测，而守卫自测的元测试只对**硬判**规则强制夹具覆盖（`web/scripts/guard.test.ts:1396`），故按「advisory 不阻塞」结项，并把「未升硬门、未带夹具」作为**如实登记的残留边界**（见「倾向」节）。

### 关联提交

- `21ff52d41` — `fix(gitattributes): 跨端声明镜像 - 固定生成物行尾为 LF，使逐字节陈旧检查在全新 Windows clone 上恒绿`（当前这 2 条规则的来源）。
- `8086195f5` — `feat(web): 前端守卫 - 拦截手写跨端数值清单并清理已裁定的 contracts 层登记`（落地 `G42` advisory 守卫：登记 `web/scripts/guard.mjs:224`、实现段 `:2071`）。

---

## OD-2026-12-23-11 · `web/src/features/agent/model/configs/` 按内容分组的目录——观察项（不单方面裁定）

### 事项

该目录按**内容**（platform / canvas / drama）分组，而不是按**不变量**分组。它**不在** 8 名目录黑名单内（`configs` 非黑名单名），所以**不判红**。但按形态看它是「按内容分组而非按不变量」的目录。**登记为观察项，不单方面裁定**。

### 现象 / 证据（逐条实读核对）

- `web/src/features/agent/model/configs/` — 目录存在，4 个文件：`platform.ts` / `canvas.ts` / `drama.ts` / `index.ts`。
- `web/src/features/agent/model/configs/index.ts:1-4` — 聚合文件按**内容**导入三个模块：`import { canvasPanelConfig } from ./canvas`、`import { dramaPanelConfig } from ./drama`、`import { platformPanelConfig, platformPanelDeclaration } from ./platform`。
- `web/src/features/agent/model/configs/index.ts:7-11` — `registerBuiltinAgentPanelConfigs()`：注册 platform / canvas / drama 三份内置静态配置。
- `web/src/features/agent/model/configs/platform.ts:5` — `export const platformPanelDeclaration: AgentPanelDeclaration`；同文件 `:14` — `export const platformPanelConfig: AgentPanelConfig`。
- `web/src/features/agent/model/configs/canvas.ts:5` — `export const canvasPanelConfig: AgentPanelConfig`。
- `web/src/features/agent/model/configs/drama.ts:5` — `export const dramaPanelConfig: AgentPanelConfig`。
- `AGENTS.md:58` — 8 名目录黑名单：`domain` / `application` / `adapters` / `ports` / `shared` / `common` / `pkg` / `utils`——**`configs` 不在其中**，故不判红。
- **对照的合法形态**：`web/src/features/agent/model/run-request/`（不变量目录：运行请求轴，提交 `3240c816b` 消名而来）与 `web/src/features/admin/model/axes/`（能力轴声明面，提交 `eba2b3ab6`）——两者都是**按不变量**命名。

### 候选口径

- **口径 ①**：视为**合法形态**，不需动作——三份 panel 配置是**三条不同的轴**（platform / canvas / drama 各自的助手面板配置），一个文件一条轴，符合 §10.1「一轴一文件」。
- **口径 ②**：视为**按内容分组**，应改为按不变量重排（目录名与轴名对齐）。代价：三份配置本身已是一轴一文件，目录层再分组属**位置**问题——按 §2.1「位置/层级不是判据」，本条**不构成违规**。
- **口径 ③**：保持观察，不动。

### 倾向

**倾向口径 ① / ③（不动作）**。理由：§2.1 明写「『放在 `internal/` 还是子包根』『一个子包拆几个文件』『目录层级深浅』一律不是判据」；目录**名**也只在黑名单内才判。且三份文件的内部形态（一条轴一个文件）本就符合 §10.1。**倾向不是裁决**，且**本条明确不单方面裁定**。

### 当前阻塞了哪批施工

不阻塞任何施工面。**纯观察项**：供后续「按内容 vs 按不变量」的目录形态评审取用。

### 结项条件

无需结项动作。若后续评审认为「按内容分组的目录」本身应是形态问题，则升级为独立口径项再裁。

### 关联提交

无（观察项，无施工）。

---

## OD-2026-12-23-12 · canvas `outputs` 写入非原子（缺基线的 LWW 整体覆盖）

**一行指针**：本条详录在 `docs/design/gen2/technical-debt-ledger.md` 的 **DEBT-CANVAS-AX-01**（现象 / 证据 / 影响面 / 建议处置 / 状态「待裁定 + 待修」/ 关联提交），**本文不复制其内容**。

- 关联提交：`22c0cd2c9`、`6fd673454`（详见该台账条目）。
- 本文收录理由：它是本轮盘点中**唯一**一条状态为「待裁定 + 待修」且**需要责任人拍板**的 canvas 域条目，与本文其余「跨域口径」条目并列跟踪；**条目本体不在本文**。

---

## OD-2026-12-23-13 · 管理员设置面与 `runtime_policy` 聚合键归属——已裁决

### 事项

管理员设置面的归属存在两种口径：设定留在 `policysettings` 集中管理，还是各能力包自持、前端只做接线整合。新项目 `policysettings` 仍携带 `runtime_policy` 聚合键与多条业务键（注册/登录、workbench/task、affiliate、`storage.quota_policy`、`storage.system` 等），前端 `web/src/features/admin` 仍保留 `RUNTIME_POLICY_MAPPER`/`mapperFor` 硬编码 key→形状；同时相对老项目存在一批管理设置功能缺口。2026-12-23 用户拍板：**「设定本身留在各能力包，前端只做接线整合，方便在一个页面里集成各能力包设置」**，`runtime_policy` 聚合键退场、不做兼容层。本条登记五条裁定、52 字段 owner 映射、缺口登记与施工批次；**详录见 `docs/design/gen2/admin-settings-capability-policy-2026-12-23.md`**。

### 现象 / 证据（逐条实读核对）

- `backend/capability/policysettings/module.go:106-129` — 内置键目录在构造期冻结，含 `auto_refund_enabled`、`email_domain_whitelist`、`allow_user_s3`、注册/登录/LinuxDO 键、`workbench.*`/`task.*`、`runtime_policy` 等业务键；键常量见 `backend/capability/policysettings/api/contract.go:85-157`。
- `backend/capability/policysettings/api/contract.go:112-117` — `KeyRuntimePolicy` 聚合键；`backend/capability/policysettings/policy/policy.go:222-229`（四组空对象默认）、`:283-305`（仅结构与负值校验）、`:129-134`（`RuntimePolicyView`）、`:327-337`（仅投影 `request.upstream_request_timeout_seconds`，`:333`）。
- `backend/capability/policysettings/api/contract.go:358-388` 与 `policy/policy.go:341-455` — `storage.quota_policy` 在 policysettings 侧的同形 DTO 与第二套默认/规范化/校验；真源在 `backend/capability/storagequota/api/contract.go:171-179` 与 `backend/capability/storagequota/policy/internal/logic.go:143`；两侧映射 `backend/assembly/quota_policy_adapter.go:15-94`。
- `backend/assembly/workbench.go:215-221` — 新项目目前唯一消费 `runtime_policy` 的字段 `request.upstream_request_timeout_seconds`；`backend/assembly/slice1.go:1256`（`auto_refund_enabled`）、`:620`（`email_domain_whitelist`）、`backend/assembly/s2_settings.go:18-39`（workbench/drama 开关；task 旧键 KeySpec 已由提交 `045ad4591` 移除）、`backend/assembly/affiliate.go:39-57`（affiliate 键）为业务键消费点。
- `web/src/app/adapters/admin-capability-ports.ts:695-727` — `RUNTIME_POLICY_MAPPER`/`mapperFor` 的 key→形状硬编码；`web/src/features/admin/model/configs/registry.ts:115-123,860-871` — `runtime-policy` 原始 JSON 表单页；`registry.ts:55-308` — 字段元数据仍手写在框架层。
- `web/src/capabilities/storage-quota/ports.ts:23-50` — storage-quota 前端包无 policy 端口（后端已有 `GET/PUT /storage-quota/admin/policy`、`POST .../reset`，`backend/capability/storagequota/surface/http/handler.go:115-140,264,276,301`）。（基线取证时状态；B2 已于提交 `6bd04457c` 落地 `StorageQuotaPolicyAdminPort` 与 `/admin/settings/storage-quota` 页面，见本节「当前阻塞了哪批施工」与「关联提交」。）
- `web/src/features/admin/model/configs/registry.ts` 共 17 个 gap 占位对象（`:396-406`、`:585-594`、`:696-704`、`:719-727`、`:731-739`、`:743-755`、`:759-767`、`:771-779`、`:785-794`、`:798-806`、`:810-818`、`:822-830`、`:885-896`、`:946-956`、`:995-1007`、`:1011-1020`、`:1071-1079`）；49 条配置对象 route 全部唯一（`web/src/features/admin/model/configs/registry.test.ts:8-10`）。
- 老项目 `F:/Trae projects/open-ai-canvas-pr3`：`backend/internal/platform/runtime_policy.go:73-159` — `RuntimePolicySetting` 52 字段；老页 `web/src/pages/admin/settings/runtime-policy-settings-page.tsx:24-133,136-165` — 7 分区 51 渲染字段（差 `agentMaxSessions`，结构体 `:110-112` 自述仅兼容保留）；`libtv-settings-page.tsx:8,15`、`agent-settings-page.tsx:12-17`、`web/src/services/api/admin-agent-settings.ts:12-23` 为老项目独有设置面。
- `docs/build/2026-12-19-admin-settings-gap-landing.md:20-31,224-239` — 十域矩阵与仍开债务；`docs/design/gen2/declaration-ledger.md:12-21,25-44,129-141` — 跨端声明三件套、台账与 DEBT-DECL-01。
- **B3 三包与前端守卫落地状态（2026-12-23 实读）**：task / identity / assets 三包已各自落地自持策略键与 `policy` 不变量子包——`task.policy`（`backend/capability/task/api/policy.go:10`，`task/module.go:260-292`）、`identity.policy`（`backend/capability/identity/api/policy.go:11`，`identity/module.go:1381-1405`）、`assets.policy`（`backend/capability/assets/api/policy.go:12`，`assets/module.go:1255-1270`）；前端守卫 G43/G44 已落地（`web/scripts/guard.mjs:219-220` 登记、`:1505` / `:1534` / `:1564` 实现，`web/scripts/guard.test.ts:1396` / `:1439` 夹具），提交 `bc5a02517`。assembly 接线的消费点已由提交 `045ad4591` 切换（见本节「当前阻塞了哪批施工」）；task `active_task_limit`、identity `email_code_per_hour` / `login_ip_per_ten_minutes` 与 assets 运行时消费仍未接执行点；旧键常量与 policysettings 侧 `runtime_policy` 删除待 policysettings owner 清理。

### 候选口径与用户拍板

- **口径 ①（被否决）**：设定继续集中留在 `policysettings`，各能力包只读它；`runtime_policy` 保留并逐步补字段。
- **口径 ②（被否决）**：过渡期双读（`runtime_policy` 与各包自有策略并存）或保留兼容层。
- **口径 ③（用户拍板）**：设定本身留在各能力包（策略键、DTO、默认值、校验、消费语义）；`policysettings` 收敛为通用持久化（KV + revision CAS + 同事务审计 + fail-closed 快照 + 只读目录元数据）；前端只做接线整合，在一个页面里按能力包分组集成设置；`runtime_policy` 聚合键退场、不做兼容层（`AGENTS.md:24` 未上线无存量、禁兼容层）。

**五条裁定（2026-12-23 用户拍板，原文口径不变）**：

1. **策略归属**：`policysettings` 只保留 `feature_availability`、`site_appearance`、`drawing_engine`、`response_interception`；`auto_refund_enabled`→billing、`email_domain_whitelist`→mail、`allow_user_s3`→assets、注册/登录/LinuxDO 键→identity、`workbench.*`/`task.*`→workbench/task、`affiliate.*`→affiliate、`storage.quota_policy` 真源→storagequota（删除同形 DTO 与第二套默认/校验）；`storage.system`/`storage.setting.*` 存储位置暂留 policysettings，DTO/校验/自检结论归 assets/infra，驱动实现留 `cmd/server/infra`（`AGENTS.md:111`）。
2. **作用域**：`policysettings` 保持全局单一作用域，**明确拒绝** user/tenant scope；用户级差异归 storagequota overrides、logicalmodel system/user。
3. **`runtime_policy` 退场**：先迁后删；52 字段逐个 owner 映射（resource→storagequota/各对象 owner/assets；storage 5 项→assets 策略；task：`workerConcurrency`/`activeTaskLimit`→task、`channelConcurrency`/`channelCircuitFailureCount`/`channelCircuitOpenSeconds`→provider、类型超时→task（从 `task.execution_timeout_seconds` 升级）、`storyboardTimeoutMinutes` 删除、Agent 7 项不迁不预建、`agentMaxSessions` 删除；request：4 注册/登录频控→identity、5 写入频控→各写入方 owner（执行器另行裁定）、relay 8+2 项→generation/provider 不预建）；新项目自有 `request.upstream_request_timeout_seconds` 随退场迁 provider。
4. **前端三层**：包层 `web/src/capabilities/<pkg>`（策略 contracts/ports/adapter + 字段元数据）；框架层 `web/src/features/admin`（删 `RUNTIME_POLICY_MAPPER`/`mapperFor` 这类 key→形状硬编码）；整合层「资源与策略」按能力包分组；先迁后删；gap 占位页按「不复刻菜单」（`AGENTS.md:26`）接通对应能力包策略或删除。
5. **目录读面**：`GET /admin/settings/catalog` 只读目录（`key/kind/default/prefix/owner?`），永不返回 value、不泄露 storage 凭证；精确匹配目录路径优先于 `GET /admin/settings/{key}`，`catalog` 列为保留键；目录只从构造期冻结目录派生、不调用 `Values.Get`；跨端声明按 `declaration-ledger.md` 三件套登记（暂以运行时目录为真源须补登，转 B6/集成者）。

### 当前阻塞了哪批施工

- **B1**（后端 policysettings 只读目录端点，`backend/capability/policysettings/**`）与 **B2**（前端 storage-quota 策略端口+页面，`web/src/capabilities/storage-quota/**`、`web/src/features/admin/**`、`web/src/app/adapters/**`）：**已落地**——B1 提交 `8ac0acefe`（`GET /admin/settings/catalog`、`KeyDescriptor`、`KeySpec.Owner`；目录测试见 `backend/capability/policysettings/surface/http/handler_test.go:522,664`、`module_test.go:1373`）；B2 提交 `6bd04457c`（`StorageQuotaPolicyAdminPort`、`/admin/settings/storage-quota` 专用面板，CAS/reset；当前为专用面板 + 自带表单求值，字段级控件元数据仍需各包声明，属过渡态）。
- **B3**（task / identity / assets 能力包自持策略）：**三包已落地**——task 提交 `c7f0cf703`、identity 提交 `bc5a02517`（该提交实际同时含 10 个 `backend/capability/identity/**` 文件与前端 G43/G44 守卫，并行暂存区混入）、assets 提交 `afacae859`。**B2 前端测试补齐**已落地（提交 `cc5a2d050`：存储配额策略页测试，修复 StrictMode 加载与极小 GB 回读）。**前端 E/F 守卫 G43/G44** 已落地（提交 `bc5a02517`：`web/scripts/guard.mjs:219-220` 登记，`:1505` G43 / `:1534,1564` G44；`web/scripts/guard.test.ts:1396,1439` 夹具；`node scripts/guard.mjs` 1077 文件通过，`bun test scripts/guard.test.ts` 44 pass）。
- **后端 A/B/C 守卫**：**已落地**（提交 `c26d158fa`，`feat(arch): 守卫 - policysettings 消费方契约冻结/策略键单一真源/runtime_policy 冻结三条 hard 规则`）：三条 hard 规则 `G5-PS-API-FREEZE` / `G5-PS-KEY-SOURCE` / `G5-PS-RUNTIME-FREEZE` 登记在 `backend/scripts/arch/rule.go:79-81`，实现 `backend/scripts/arch/g5_policysettings.go:126` / `:243` / `:646`，冻结台账 `backend/scripts/arch/policysettings-consumer-legacy.txt` / `policysettings-key-legacy.txt` / `runtime-policy-allowlist.txt`，夹具 `backend/scripts/arch/g5_subpackage_props_test.go:160` / `:192` / `:228`（`newHardRuleFixtures` `:258-266`）；该提交只含上述 6 个 `backend/scripts/arch/**` 文件，未混入并行暂存文件。
- **B4**（前端 admin 重整、删 `runtime_policy` 页/mapper、gap 页处理）：**已落地（提交 `a0bc94c7a`）**——删 `runtime-policy` 页、`RUNTIME_POLICY_MAPPER` 与 `mapperFor` 的 `runtime_policy` 分支、4 个已退役 ecommerce 占位与空 E 组，`ADMIN_POLICY_ENTRY_LEGACY` 清空、`ADMIN_POLICY_MAPPER_LEGACY` 余 5 key；`bun run verify` 退出 0、`bun test scripts/guard.test.ts` 44 pass。**B5**（缺口补齐批次）、**B6**（文档口径回写，含 G12/G14 出处待集成者确认、`declaration-ledger.md` 补登）：**待开始**，后端守卫与 assembly 接线均已落地，可派发。
- **assembly 接线与迁移**：**已落地（提交 `045ad4591`）**——组合根 `capabilityPolicySettingSpecs()`（`backend/assembly/policy_document_adapter.go:23-29`）注册 `task.policy` / `identity.policy` / `assets.policy` 三条 json KeySpec（无 `Default`，默认值/归一化/校验留各能力包 `policy` 子包），经 `backend/assembly/slice1.go:568` 注入 `policysettings.Deps.Keys`；`taskPolicyStore`（`policy_document_adapter.go:76`）/`identityPolicyStore`（`:101`）/`assetsPolicyStore`（`:126`）薄 JSON + revision CAS 适配器分别注入 task（`backend/assembly/workbench.go:256`）、identity（`slice1.go:699`）、assets（`slice1.go:777`）；`backend/assembly/s2_settings.go:18-39` 移除 `task.max_concurrency` / `task.execution_timeout_seconds` 旧 KeySpec，worker 并发与按任务类型执行超时改读 task 模块策略（`backend/assembly/workbench_worker.go:72-73,104-116,227-239,280-286`），超时策略不可用时 `RunOnce` 改为 `r.fail` 结束已 claim 任务。已关闭：task 旧键 KeySpec 与 worker 读取已切到 `task.policy`。**仍开清理项**：`policysettings` 旧键常量 `KeyTaskExecutionTimeoutSeconds` / `KeyTaskMaxConcurrency`（`backend/capability/policysettings/api/contract.go:111,115`）与守卫 legacy 台账 `backend/scripts/arch/policysettings-consumer-legacy.txt:34-35` 待 policysettings owner 同步清理/收缩；policysettings 侧 `runtime_policy`（`api/contract.go:121`、`module.go:120,522-535`、`policy/policy.go:107,132,222,283,327`）与 `backend/scripts/arch/runtime-policy-allowlist.txt` 退场待 policysettings owner 清理；task `active_task_limit`、identity `email_code_per_hour` / `login_ip_per_ten_minutes` 仍未接执行点，assets 仅注入端口、运行时消费未切换（详见 `docs/design/gen2/admin-settings-capability-policy-2026-12-23.md` §5.1）。

### 结项条件

- B1~B6 按 `docs/design/gen2/admin-settings-capability-policy-2026-12-23.md` 第 5~6 节的写域与验收标准闭环：`runtime_policy` 键/类型/默认/校验/读取/前端页/mapper 在全部 owner 迁移后删除，无兼容层、无双读、无过渡开关（退场后 `backend/scripts/arch/runtime-policy-allowlist.txt` 与 policysettings 两份 legacy 台账的存量项同步清零，三条 `G5-PS-*` 硬规则保持 0 findings）；`policysettings` 只保留通用持久化与 4 个站点级键；`GET /admin/settings/catalog` 有测试断言无 `value`、无凭证、路径冲突规则；storagequota 策略前端端口与页面接通；第 4 节缺口逐项闭环或有明确「不迁/删除」裁定。
- 验证：后端 `cd backend && go test ./...` 与 `go run ./scripts/arch --quiet` 0 findings；前端 `cd web && bun run i18n:gen && bun run verify`；SQL/迁移改动补 PG live（`BASHART_TEST_PG_DSN`）。
- 文档回写：`declaration-ledger.md` 补登目录跨端声明（**已完成**，2026-12-23）；G12/G14 口径**裁定为无出处、删除该要求**（本仓 `docs/design/gen2/`、`docs/build/` 实读均无编号定义）。

### 关联提交

- `64a618d51` — `docs(design): 管理员设置面与 runtime_policy 聚合键归属裁定登记（OD-2026-12-23-13）`（本条与 `docs/design/gen2/admin-settings-capability-policy-2026-12-23.md` 的裁定登记提交）。
- `8ac0acefe` — `feat(policysettings): 管理员只读 key 目录端点 GET /admin/settings/catalog - KeyDescriptor 投影与目录测试`（B1：`KeyDescriptor`、`KeySpec.Owner`、`GET /admin/settings/catalog` 与目录/路径冲突测试）。
- `6bd04457c` — `feat(admin): 接通存储配额策略管理页（storage-quota policy）`（B2：`StorageQuotaPolicyAdminPort`、`/admin/settings/storage-quota` 专用面板与 CAS/reset；字段级控件元数据仍待各包声明，属过渡态）。
- `21186d212` — `docs(design): 管理员设置面裁定 - 回填 B1/B2 落地事实与关联提交哈希`（上一批文档回填：B1/B2 落地事实与关联提交）。
- `cc5a2d050` — `test(admin): 补存储配额策略页测试，修复 StrictMode 加载与极小 GB 回读`（B2 前端测试补齐）。
- `afacae859` — `feat(assets): 自持运行时策略键 assets.policy 与 policy 不变量子包`（B3：assets 策略键与 `policy` 子包）。
- `c7f0cf703` — `feat(task): task 能力包自持 runtime 策略（task.policy 键 + policy 不变量子包）`（B3：task 策略键与 `policy` 子包）。
- `bc5a02517` — `feat(web): 前端守卫 - 管理员配置注册表完整性与策略入口冻结（G43/G44）`（前端 E/F 守卫 G43/G44 落地；**该提交实际同时含 10 个 `backend/capability/identity/**` 文件——并行暂存区混入，identity 策略落地即在此提交内**）。
- `c26d158fa` — `feat(arch): 守卫 - policysettings 消费方契约冻结/策略键单一真源/runtime_policy 冻结三条 hard 规则`（后端守卫 A/B/C 已落地：`G5-PS-API-FREEZE` / `G5-PS-KEY-SOURCE` / `G5-PS-RUNTIME-FREEZE`，均为 hard 存量冻结规则，详见「当前阻塞了哪批施工」）。
- `045ad4591` — `feat(assembly): 组合根注册 capability/task/identity/assets 策略键并接入 policysettings 持久化适配器`（assembly 接线落地：三条 json KeySpec 注册、三包持久化适配器注入、worker 改读 task 策略、`s2_settings.go` 移除旧键 KeySpec）。
- B4 提交：`a0bc94c7a` — `refactor(admin): 退场 runtime_policy 页与映射，清理已退役 ecommerce 占位`。
- 三包管理员策略端点：`e4f7a315b`（assets `GET/PUT /assets/admin/policy` + `.../reset`）、`c32f24406`（identity `GET/PUT /identity/admin/policy` + `.../reset`，`Deps.Policy` 必填）、`a3ac89edb`（task `GET/PUT /admin/policy` + `POST /admin/policy/reset`）。
- provider 策略：`7febabf14` — `feat(provider): 自持出站请求超时策略 provider.policy（替代 runtime_policy.request 读取）`（`upstream_request_timeout_seconds` 默认 300、`[10,600]`；无 HTTP 端点）。
- assembly 收口：`47093e4ae` — `feat(assembly): 收口 identity/assets/task 策略注入与 provider.policy 接线，卸载 runtime_policy 读取`（恢复 `go test ./assembly/...` 全绿，`runtime-policy-allowlist.txt` 删 `assembly/workbench.go`）。
- 交接文档：`4db384e44` — `docs(build): 管理员设置面迁移交接与后续待办`（`docs/build/2026-12-23-admin-settings-handoff.md`）。
- policysettings 退场：`7ce653664` — `refactor(policysettings): 退场 runtime_policy 聚合键与旧 task 键常量`（allowlist 归零）。
- quota 同形 DTO 退场：`bbebd9324` — `refactor(policysettings): 退场 storage.quota_policy 同形 DTO，真源归 storagequota`。
- 前端 task 策略页：`81e8069ca` — `feat(admin-web): task.policy 管理员策略页`。
- 前端 identity 策略页：`64d7aefcc` — `feat(admin-web): identity.policy 管理员策略页`。
- 前端 assets 策略页：`c06daab68` — `feat(admin-web): assets.policy 管理员策略页`。
- 前端测试去竞态：`cf26062f4` — `test(drama): 消除全量并发下 use-drama-studio 用例的固定 sleep 竞态`。
- B5/B6 施工提交：待完成后回填。

---

## OD-2026-12-23-14 · 管理员手动恢复 / 救援媒体写轴是否上线前必须——后端已提交·assembly 已收口；api-logs 部分移交 channel 专项（2026-12-24 二次回填）

- **事项**：老仓日志台账提供「补扣 / 免除后重新保存媒体 + 重查上游任务」的管理员救援动作；本仓是否需要在重新上线前具备同等能力。
- **现象 / 证据**：本仓 `task` 不变量：退款后的媒体恢复任务不可重跑（`backend/capability/task/api/errors.go` `ErrMediaRecoveryRefunded`、`task/retry/retry.go:126`）；greenfield 未上线、无存量待救；`channeladmin` 只持只读日志台账（`channeladmin/api/analytics.go:63-74`）。恢复写涉及 task 重入队 + billing 补扣 / 免除 + assets 重新登记 + provider 重查四件事。
- **裁定（2026-12-24）**：**要做，对齐老项目**（不关闭）。三端点手动恢复 + 批量恢复 + 媒体恢复与老项目产品形态对齐。
- **落地范围**：落在 `channeladmin`（api-logs 路由 / 投影 / 查询 / UI）的部分移交 channel 专项会话；本轮做——
  - `task`：退款任务重跑语义改为「可重跑但必须带 billing 决策（补扣 / 免除）且幂等」，并提供 `AdminRecoverMedia` / 批量恢复 admin 写面；
  - `billing`：`AdminRestoreCharge` 补扣 / `AdminWaive` 免除，账本唯一写者仍在 billing；
  - `assets`：管理员媒体救援 `AdminSalvage`（转存 / 重新封存 + 登记 + 幂等）。
  - `generation` / `provider` / `channel` / `logicalmodel` / `model-defaults` 不动；「重查上游任务」移交 channel / 上游专项会话。
- **2026-12-24 状态回填（二次回填）**：后端写面已落盘·已提交（波次 1；task `AdminRecoverMedia` / `RecoverMediaBatch`、billing `AdminRestoreCharge` / `AdminWaive`、assets `AdminSalvage`，迁移 `00088_task.sql`；`00089` 复用既有列未建）；assembly 接线随 `5f8a87513` 收口，回归验收由集成者完成。channeladmin 侧（api-logs 路由 / 投影 / 查询 / 恢复动作 UI / 日志详情抽屉动作 / Operation 词表）与「重查上游任务」**移交 channel 专项**会话收口。
- **移交指针（2026-12-24）**：api-logs 侧移交条目逐条现状 / 证据 / 验收 / 状态见 `docs/design/gen2/admin-handoff-2026-12-24.md` H-CHANNEL 组。
- **结项条件**：后端写面回归验收（assembly 接线已收口）；专项会话收口 api-logs 侧。

## OD-2026-12-23-15 · 活动类 KPI（DAU/WAU/MAU、活跃天数、Agent 消息数、画布活跃天数）事实源归属——维持默认（2026-12-24）

- **事项**：greenfield 无活动事件台账；`identity` 仅落 `last_login_at`。概览 / 用户活动表的活跃类指标是否要建、归谁建。
- **现象 / 证据**：`migrations/00003_identity.sql` 无按日 / 事件表；`channeladmin` 只有 `api_call_logs`；用 calllog 按日 distinct 冒充「登录活跃」属假值。
- **裁定（2026-12-24）**：**维持默认口径（2026-12-24 用户确认）**：本批不补、登记缺口，活动类 KPI 不渲染。仍可另立项。
- **2026-12-24 状态回填**：**维持默认**，已确认；无后端 / 前端施工。退出：活动事件台账另立项建设后回填。
- **结项条件**：维持默认，已确认。

## OD-2026-12-23-16 · 外观品牌素材是否开放「本仓上传 + 匿名公开投递边」——维持默认（2026-12-24）

- **事项**：`site_appearance` 的 logo / 登录视频 / 封面当前只有 URL 字符串；是否要同老仓那样支持本仓上传并由 assets 提供公开投递。
- **现象 / 证据**：`policysettings` 无上传 / 投递端点；`assets` 全部 auth-first（匿名 401 有既有测试锁定），无匿名公开投递边；老仓可上传。
- **裁定（2026-12-24）**：**维持默认口径（2026-12-24 用户确认）**：维持 URL 字符串模型，不建匿名公开投递边。
- **2026-12-24 状态回填**：**维持默认**，已确认；无后端 / 前端施工。若将来开放上传与匿名投递边，另立 OD 裁定。
- **结项条件**：维持默认，已确认。

## OD-2026-12-23-17 · 注册赠送 / 签到赠送激励是否要做——后端已提交·assembly 已收口；前端波次 2 施工中（2026-12-24 二次回填）

- **事项**：老仓有注册赠送积分、签到赠送积分与倍率表；本仓是否补。
- **现象 / 证据**：gen2 无注册 / 签到赠送定稿；`identity` 注册链路无 grant seam；`billing` ledger 词汇保留 `signup_bonus` / `checkin_bonus` 枚举但无写入入口；旧「全局默认倍率 + 模型独立倍率表」已被 `logicalmodel` 用户组 `RatioBasisPoints` + `ModelOverridesJSON` 取代（明确不迁）。
- **裁定（2026-12-24）**：**要做，归营销。**
  - 唯一写域 = 营销能力包 `backend/capability/affiliate/**`（不新建第二个营销包）；新不变量子包 `affiliate/bonus/`（注册赠送 + 每日签到赠送）。
  - 策略键 `affiliate.signup_bonus` / `affiliate.checkin_bonus`：affiliate 自持 `api/policy.go` + policy 子包，admin `GET/PUT /affiliate/admin/policy` + reset。
  - 用户侧：`POST /affiliate/checkin`（同日幂等，唯一约束 user_id+date）+ `GET /affiliate/bonus`。
  - 注册赠送经 identity 注册链路的 `SignupHook` 窄端口触发（assembly 注入 affiliate，失败不阻塞注册，幂等 reference_key `signup:<userId>`）。
  - 账本写入一律经 billing（affiliate 不算钱、不写账本表）；迁移 `00087_affiliate.sql`。
  - 旧「全局默认倍率表 + 模型独立倍率表不迁」口径保留。**2026-12-26 列口径修订**：旧倍率表仍不迁，不因列许可复活。
- **2026-12-24 状态回填（二次回填）**：**后端已落盘·已提交（波次 1）**——affiliate/bonus（`bonus/` 子包、两策略键、签到 / 注册赠送、迁移 `00087_affiliate.sql`）已落盘；`SignupHook` 与 billing 账本端口、bonus KeySpec 已随 assembly 接线收口（`5f8a87513`）；前端消费波次 2 施工中（营销面 / 用户与分组面；用户侧签到 / 奖励入口归 account 面，见 handoff H-ACCOUNT-03）。
- **结项条件**：前端波次 2 落地并回归；专项会话收口 channeladmin 侧（本条不阻塞）。

## OD-2026-12-23-18 · 推广中心「邀请充值金额 / 后台充值金额列」是否展示——后端已提交；前端波次 2 施工中（2026-12-24 二次回填）

- **事项**：概览「邀请充值金额」卡片与后台佣金列表「充值金额」列是否要；当前 `rechargeAmount` 为硬编码 0 假值。
- **现象 / 证据**：本金是 `payment` / `billing` 事实，`affiliate` 只持返佣事实（`affiliate/api/referral.go:14-15` 注释口径）；当前硬编码 0（`features/affiliate/model/types.ts:14`、`affiliate-feature-ports.ts:37-38`）。
- **裁定（2026-12-24）**：**要做，归营销。**
  - 本金事实仍归 payment/billing，affiliate 不落本金账本列。**2026-12-26 列口径修订**：本金 owner 仍归 payment/billing，只读端口 / 无第二写者边界不变；是否落时点快照列按 §11.3 与模块解耦口径裁决。
  - payment/billing 暴露只读按 referrer 聚合端口（如 `TotalsByReferrer(userID) (cents)` 与 `OrderPrincipalByIDs(orderIDs) map[orderID]cents`）；affiliate `api/deps.go` 声明窄端口、assembly 注入。
  - 组合投影到用户概览 stats（`recharge_amount_cents`）与后台佣金行（`recharge_cents`，读时批量，不落库）。
  - 到账积分 `order_credits_microcredits` 与比例 `rate_bps` 仍落 affiliate 行快照（`00082_affiliate.sql`）。
  - 脱敏名称沿用 identity 只读目录端口（用户面 `首字符+**`，后台全名）。
- **2026-12-24 状态回填（二次回填）**：**后端已落盘·已提交（波次 1）**——payment 只读按 referrer 聚合端口（`OrderPrincipalByIDs` / `OrderPrincipalByUserIDs`）与 affiliate 读时投影后端已落盘，assembly 注入已收口；前端波次 2 投影列随营销面施工中。
- **结项条件**：前端波次 2 展示列落地并回归（assembly 接线已收口）。

> **范围硬约束（OD-14 ~ OD-18 共同）**：agent/skills 系列不碰；model/logicalmodel/channel/provider-catalog/model-defaults 及 channeladmin、api-logs/analytics 写域整块移交 channel 专项会话；总裁定表见 `docs/design/gen2/admin-rulings-2026-12-24.md`。

---

## OD-2026-12-23-19 · 波 1 施工回报：billing 金额边界校验 helper 的归属与去重（pricing / wallet 各一份；是否上移 `foundation/`）——已裁定（2026-12-27）· 已销·已关闭（口径 C，波 2 `a8c34bc73` + `b189c5a31`）

- **事项**：A5-04 金额 `int64` 上限与边界校验的落点。§7.2 选项 A 字面写「金额语义（非负 + 上限）由 billing 能力包在 `api/` 收口」，但波 1 施工中 `G1` 禁 `api/` 导出函数、`G5 DAG` 仅登记 `order→pricing` 边（无 `wallet→pricing` 边），校验最终落在 `billing/pricing` 与 `billing/wallet/internal` 两处各一份。需裁定 helper 的唯一归属。
- **现象 / 证据（逐条实读，2026-12-27）**：
  - `backend/capability/billing/api/money.go:18` — `const MaxMicrocredits = math.MaxInt64`（上限常量落 `api/`，无导出函数，符合 G1）。
  - `backend/capability/billing/pricing/pricing.go:98,103` — `CheckNonNegativeMicrocredits` / `CheckSignedMicrocredits` 门面转发，实现 `billing/pricing/internal/logic.go:118,132`。
  - `backend/capability/billing/wallet/internal/logic.go:282,295` — 同名语义另一份 `ValidateNonNegativeMicrocredits` / `ValidateSignedMicrocredits`。
  - 施工偏离来源：`adapter-contract-alignment-2026-12-25.md` §7.2（L95、L103）；提交 `f59bed513`（波 1 billing 槽回报）。
- **候选口径（并列，不预设）**：
  - A 维持两轴各一份：边界校验贴各自入口（pricing 计价结果 / wallet 入账），不改 DAG、不动 `api/`。
  - B 上移 `foundation/` 纯值包（如 `foundation/money`）：单份 checked 算术 + 边界校验，billing 各轴共享；需新增 `foundation` 包并评审「纯值词汇可下沉」边界（§3.3 / §5）。
  - C 登记 `billing wallet → pricing` 边（`backend/scripts/arch/dag.txt`），wallet 复用 `pricing` 已导出校验，删本包重复实现。
- **倾向**：倾向 C（同包内已有公开校验，登记一条 DAG 边即可去重，不新增 `foundation` 包、不在 `api/` 导出函数）；须 billing owner 与集成面拍板人确认。
- **当前阻塞了哪批施工**：无施工阻塞；仅重复实现 / 债务消项待口径。移交登记见 `admin-handoff-2026-12-24.md` H-FOLLOW-13。
- **结项条件**：拍板后按口径收敛为单份实现，`go test ./capability/billing/... -count=1` 与 `go run ./scripts/arch --quiet` 绿；本条移入拍板文档。
- **关联提交**：`f59bed513`（billing 契约 + 上限常量 + 边界校验）。
- **裁定（2026-12-27，用户拍板）**：**C** —— 登记 `billing wallet → pricing` 的 DAG 边（`backend/scripts/arch/dag.txt`），wallet 复用 `pricing` 已导出的边界校验（`CheckNonNegativeMicrocredits` / `CheckSignedMicrocredits`），删本包重复实现；不在 `api/` 导出函数、不新建 `foundation` 包。裁定正文见 `debt-rulings-2026-12-21.md` §7（2026-12-27 拍板段）；施工见波 2 槽 3（wallet 侧去重）与槽 4（DAG 边）；`admin-handoff-2026-12-24.md` H-FOLLOW-13 状态随裁定移交施工。
- **结项条件（裁定后）**：DAG 边登记 + wallet 重复校验删除 + `go test ./capability/billing/... -count=1` 与 `go run ./scripts/arch --quiet` 绿。
- **施工收口（2026-12-27 波 2）**：槽 3 `a8c34bc73` 删 wallet 重复校验改调 `pricing.CheckNonNegativeMicrocredits` / `CheckSignedMicrocredits`（`billing/wallet/internal/logic.go:282-283,297`）；槽 4 `b189c5a31` 加 `dag.txt:30` `billing wallet pricing`；`go test ./capability/billing/... -count=1`、`go run ./scripts/arch --quiet`（0 findings）、`--decl` 全绿。本条结项。

## OD-2026-12-23-20 · 波 1 施工回报：`runtime_policy` 退场后策略键「只登记不执行」的残余口径（R-06）——已裁定（2026-12-27）· 已销·已关闭（口径 C，波 2 复核收口）

- **事项**：OD-13 收口（`runtime_policy` 聚合键退场、`runtime-policy-allowlist.txt` 为空，`7ce653664`）之后，哪些策略键保留为正式策略并须有执行点、哪些属「只登记不执行」，尚无书面口径。销项核对记 R-06「待确认」。
- **现象 / 证据（逐条实读，2026-12-27）**：
  - `backend/capability/identity/rate_policy_test.go:117,189` — `email_code_per_hour` / `login_ip_per_ten_minutes` 已有执行点与专项测试（`identity/module.go:59,592,701` 引用）；已有消费与测试。
  - `backend/capability/task/api/policy.go:50` — `ActiveTaskLimit int json:"active_task_limit"`（常量 `:24-26`）；执行点消费待复核。
  - `backend/capability/assets/**` 内未搜到 policy reader / 策略消费引用（2026-12-27 实读；assets 运行时消费待核）。
- **候选口径（并列，不预设）**：
  - A 三处均保留为正式策略并确认 / 补齐执行点（identity 转「已收口」，task、assets 补执行点或补证）。
  - B 只登记不执行者在策略目录 / 注释显式标注「只登记不执行」，不删除、不补执行点。
  - C 逐键裁决：identity 两键按证据转已收口；task `active_task_limit` 与 assets 运行时消费先复核后分别定。
- **倾向**：倾向 C（identity 两键已有执行点测试，不重复开施工；task / assets 待 owner 复核后裁定）；须用户 / 对应 owner 确认。
- **当前阻塞了哪批施工**：无施工阻塞（R-06 为待确认清理项）。移交登记见 `admin-handoff-2026-12-24.md` H-FOLLOW-12。
- **结项条件**：每个保留键有执行点或书面标注「只登记不执行」，或键被删除；OD-13 台账同步。
- **关联提交**：`7ce653664`（`runtime-policy-allowlist.txt` 清空）；`open-decisions-2026-12-23.md` OD-13 已结项记录。
- **裁定（2026-12-27，用户拍板）**：**C 逐键裁** —— identity `email_code_per_hour` / `login_ip_per_ten_minutes` 按已有执行点测试转已收口（`backend/capability/identity/rate_policy_test.go:117,189`）；task `active_task_limit` 与 assets 运行时消费先复核执行点后分别定；只登记不执行者在目录 / 注释显式标注「只登记不执行」。裁定正文见 `debt-rulings-2026-12-21.md` §7；施工见波 2 槽 1（identity 证据）/ 槽 2（task 复核）+ 集成面（assets 复核）。
- **结项条件（裁定后）**：identity 两键记录已收口；task / assets 执行点复核结论落账；只登记不执行项获标注。
- **施工 / 复核收口（2026-12-27 波 2）**：三键逐键复核完毕，均有真实执行点，无「只登记不执行」项——identity `email_code_per_hour`（`identity/module.go:599,634`）、`login_ip_per_ten_minutes`（`module.go:520,715`），测试 `rate_policy_test.go:122,161,193,229`；task `active_task_limit`（`task/intake/intake.go:147,299-313`，`store/store.go:868` `ActiveCount`，测试 `intake_test.go:499,519,556,599`）；assets 运行时消费（`assembly/slice1.go:846,878-913` `StorageTuning`、`assembly/maintenance.go:405-423` recycle-bin retention、`assets/access/access.go:76-81,114` TTL 默认回落）。状态回写 `admin-handoff-2026-12-24.md` H-FOLLOW-12；本条结项。

## OD-2026-12-23-21 · OPT-I-06 声明式路由表 + assembly 薄包装（R-01）——已裁定（2026-12-27）· 不立项，只登记债务（维持债务登记，不销项）

- **事项**：`opt-ledger-2026-12-25/02-implicit-invariants-structural.md:41-45` 的 OPT-I-06（四条未决点：声明表位置、78 处 `Routes.Handle` 迁移、`G5-ROUTE-AUTH` 改派生、73 个 assembly 测试夹具跟随）。
- **裁定（2026-12-27，用户拍板 A）**：**不立项，只登记债务**；`G5-ROUTE-AUTH` 维持现状硬判（`backend/scripts/arch/rule.go` 注册表不变），route 注册继续在 `backend/assembly/*.go`。
- **2026-12-28 更新注记**：用户裁定 `G5-ROUTE-AUTH` 降回 advisory，仅保留 `G5-OBS-ROUTE-AUTH` 观测通道与 `backend/scripts/arch/route-auth-public.txt` 公共路由理由台账；理由为守卫自维护成本偏高（1471 行 AST 扫描需跟随路由写法演进）；DAG / route 注册不立项的债务裁定本身不变。
- **债务登记**：本条即债务登记行（开放项：收益小、扩散大，无排期；如未来重新评估，须重新走裁定）。裁定正文见 `debt-rulings-2026-12-21.md` §7。
- **关联证据**：`docs/design/gen2/opt-ledger-2026-12-25/02-implicit-invariants-structural.md:41-45`、`README.md:41`。

---

## 附：本文与既有台账的关系

- 本文**只收跨域未决项**；canvas 域内轴散居类债务在 `technical-debt-ledger.md`（DEBT-CANVAS-AX-01 ~ AX-05），跨端清单台账在 `declaration-ledger.md`，拍板范式在 `debt-rulings-2026-12-21.md`。**互不重叠、不复制。**
- OD-2026-12-23-12 是**唯一**对既有台账的指针行（指向 DEBT-CANVAS-AX-01）。
- 已结项条目（OD-01 / OD-02 / OD-03 / OD-10）留在本文**只为记录回填过程与被放弃的口径**；**待裁定项的裁决一旦作出，应移入 `debt-rulings-` 系列的拍板文档**，本文相应条目改为结项状态。
