# 跨端清单台账（declaration ledger）

## 0. 为什么有这份文件

canvas 节点字段表曾经有两份：后端 `modules/canvas/node` 的 `declarations`，前端
`web/src/features/canvas/model/field-declarations.ts`。两份清单之间没有编译器，漂移只表现为
"前端能存、后端拒写"，而且每加一个节点类型要改两处、没有任何守卫比对（`13-canvas-gap-vs-gen2.md` B3）。

这不是一次手误，而是**清单类事实没有准入规则**。本文件做两件事：给跨端清单定一条准入门槛，
并把当前所有跨端清单登记在一处，谁欠着、欠到什么时候，一眼能看到。

## 1. 三件套准入（缺一即债）

任何"要在两个语言 / 两个包里同时出现"的清单，必须同时具备：

1. **唯一真源**：一个代码位置，其余全是派生；真源之外不允许出现 `path:`、key 列表、枚举字面量。
2. **生成命令**：可重复、字节稳定（类型排序 + 字段声明序 + 忽略环境与时间）。
3. **陈旧检查 + 禁手写守卫**：生成物与真源不一致即红；再加一条机械判据，能识别"有人又手写了一份"。

缺任一条，就必须登记到 §2 的台账，写清退出条件；**"以后上 codegen"不是合法登记理由**
（`AGENTS.md §10`：以后会重构不是债务条目）。

## 2. 台账

| 清单 | 唯一真源 | 生成物 | 陈旧检查 | 禁手写守卫 | 状态 |
| --- | --- | --- | --- | --- | --- |
| 节点字段声明 + 容器归属 | `modules/canvas/node`（`declarations` / `containerTypes`） | `web/src/features/canvas/model/generated/node-declarations.json` | `node/declgen_test.go` 的 `TestDeclarationArtifactCurrent`（逐字节） | `guard.mjs` 的 `declaration-mirror`（禁 `path:` 字面量 + 必须 import 生成物） | **已收敛 2026-12-15** |
| 字段控件形状（`Control`） | 同上，`Field.Control` 与 `Kind` 并列 | 同生成物 v2（每条字段带 `control`） | 同上 | 同上 + 后端声明加载期相容性校验（`TestControlCompatibility`） | **已收敛 2026-12-15（v2）** |
| 字段标签文案 key | 约定 `canvas.field.<扁平 key>`，从声明派生 | `features/canvas/messages/*.ts` + `src/i18n/generated/**` | `bun run i18n:gen`：声明字段缺标签 key 即红 | `guard.mjs`：禁 `canvas.nodePanel.field.*` 这类 key→文案映射表 | **已收敛 2026-12-15** |
| 面板分区与可编辑性 | 声明 `Domain` × `Control` × `Writers` | 不生成（派生函数） | `model/panel-fields.test.ts` | `guard.mjs`：禁 `key === '<声明字段名>'` 这类按字段名分派 | **已收敛 2026-12-15**（`model/panel-fields.ts` 唯一口径） |
| `ratio` / 槽位 kind 等静态枚举 | 节点声明表的 `Values` | 随字段声明进入同一生成物 | 同上 | 同上 | **已收敛**（随字段表） |
| **参考/关联字段约束声明**（`Field.Ref *RefSpec` + 类型级 `offers`） | `modules/canvas/node`（`Field.Ref`：`references` 槽位约束 / `scopeId` 容器归属；`offers`：节点类型可提供的槽位 Kind） | 同生成物升 **v3**：字段带 `ref` 块（`kind/accept/sources/roles/max/containerTarget`）+ 类型带 `offers` | `node/declgen_test.go` 的 `TestDeclarationArtifactCurrent`（逐字节） | `guard.mjs` `declaration-mirror` 扩展：禁手写接受关系表 / 禁 `type === '<节点类型>'` 字面量分派 | **【已裁决】2026-12-17，随槽位字段同批施工**（见 `canvas-reference-constraint-module-2026-12-17.md`） |
| 前端节点类型联合（`KnownNodeType` / `KNOWN_TYPES`） | 语义上应来自生成物的 `types[].type` | 未生成 | `field-declarations.test.ts` 只断言 `CREATABLE ⊆ 生成物`、`生成物 ⊆ KNOWN_TYPES` | 无 | **欠**：D-CANVAS-09 |
| 节点 UI 描述（图标 / 默认尺寸 / `createFields` / `acceptsSlotKinds`） | 前端 `model/registry.ts` | 不生成 | `field-declarations.test.ts`：`createFields` ⊆ `user` 可写、creatable ⊆ 生成物 | 无 | **允许单份（仅纯 UI 策略）**：这是 UI 策略，不是领域合同；但必须被测试绑在生成物上。**2026-12-17 裁决：`acceptsSlotKinds` 中的槽位接受关系属领域合同，收回声明表 / 生成物 v3 的 `ref` 块，registry 只留图标/尺寸/比例锁/`createFields`/`editableContent`，随约束模块同批收敛**（见 `canvas-reference-constraint-module-2026-12-17.md` §6） |
| i18n key | `features/*/messages/<locale>.ts` | `src/i18n/generated/**` | `i18n:check` | 裸 key / 模块级 `translate()` 守卫 | 已收敛（既有机制） |
| Agent 工具目录 | `tools` / `skills` 能力包 | catalog 制品 | 契约测试 | 域内第二份工具清单 | 未建（能力包未到） |
| 订阅事件 / 帧格式 | `capability/eventbus` + `foundation/sseframe` | 无 | 未建 | 手搓 SSE 帧守卫 | **欠（DEBT-EVENTBUS-01，2026-12-18 PR #24）**：阶段 1 仅落地进程内唤醒总线（`Topic string` + `Payload []byte`，无 `OwnerScope`/`Sequence`/`Cursor`/持久化/`api/contracttest/`、无跨实例 Redis fanout）；多实例前需补齐背板与契约测试 |
| Agent Worker v1 跨端清单（R02b） | `contracts/agentworker/v1/`（Go/TS 各自已收口单源） | 仅 `cases.json` 向量 | 缺 manifest codegen 陈旧检查 | 无 | **欠（DEBT-R02B-01，见 `2026-12-18-r02b-consolidation-ruling.md` §6）**：升级 v2 或新增第 3 个业务域 scope 前补齐三件套 |
| **协议能力规格声明**（ratios/resolutions/voices/Control/Kind…） | `capability/protocol/manifests/*.json`（首批 4 协议；值域唯一真源） | `manifests/generated.go` 的 `Documents()` 函数内字面量（`gen` 确定性生成，无包级 var 过 G4） | `generated_test.go` 逐字节比对磁盘 json 与 `Documents()` | 前端不固化值域——运行时随 `/admin/protocols` 下发；前端 `protocol === '<字面量>'` / key→控件映射表由 `guard.mjs` 禁 | **已收敛 2026-12-21**（首批 4 协议）；待补 9 个见 DEBT-PROTO-02，L3 消费侧见 DEBT-PROTO-03（`model-protocol-alignment-2026-12-21.md` §8）；**2026-12-21 裁决**：newapi 全 profile 建模（扩 schema 支持 body DSL + 多候选响应 fallback），见 `debt-rulings-2026-12-21.md` §1 |
| 跨域 DTO | 各域 `api/dto.go` | 不生成（Go 单语言） | 编译器 | R3 守卫 | 天然收敛 |

## 3. 新增一条清单时怎么走

1. 先问"能不能只写一处"：同语言 → 直接用，不建清单；跨语言 → 走三件套。
2. 确实不能生成（例如 UI 策略、运行时插件目录）：登记本表，写明**为什么不能生成**与**退出条件**。
3. PR 里贴台账行或债务 ID；没有登记的新清单，评审直接打回。

## 4. 判据（比流程更好记）

- 前端出现 `path:` 字面量 → 第二份清单。
- 同一串 key / 枚举在仓库里出现两次 → 第二份清单。
- "改一处没红" → 守卫没覆盖，补守卫，别补注释。

## 5. 本轮证据

- 收敛前：`node/node.go:263` 只有 `text`；`field-declarations.ts:6-8` 自述"这里就是唯一清单"。
- 收敛后：改 `node` 声明表不重生成 → `go test ./node` 红；前端手写 `path:` → `guard.mjs` 红。
- 施工规格：`docs/build/canvas-node-types-batch-2026-12-15.md` §9（方案）、§10（债务 D-CANVAS-01..09）。

## 6. 第二轮收敛（2026-12-15，控件形状）

第一批只收敛了"字段有哪些"，没收敛"怎么编辑"，于是面板长出了第二份清单：`FIELD_LABEL_KEYS`
十五条 key→文案、`multiline = key === 'prompt' || 'content'`、两份 `EDITABLE_STRUCTURAL_KEYS`、
两处重复的可写过滤、以及按常量 420 估算宽度的锚点夹取（真实宽度是 `clamp(320px,22vw,640px)`）。

收口方式与第一批同构：**把"怎么编辑"也变成声明的一部分**，而不是前端约定。

| 事实 | 收敛前 | 收敛后 |
| --- | --- | --- |
| 控件形状 | 只能挤进 `Kind`，`content` 与 `title` 都算 `string`，靠字段名判断 | `Field.Control`（`text/longtext/number/select/switch/none`），加载期校验与 `Kind` 相容 |
| 可编辑性 | 两份 `EDITABLE_STRUCTURAL_KEYS` 白名单 | `control !== 'none'` + `writers` 含 `user`，一处 `panelFieldsFor` |
| 字段标签 | `FIELD_LABEL_KEYS` 15 条 + `unknown` 兜底 | 约定 `canvas.field.<key>`，`i18n:gen` 对照声明硬校验 |
| 改一个字段文案 | 2 处（映射表 + messages） | 1 处（messages 单条） |
| 加一个字段 | 3 处（声明、标签表、可能的 `multiline` 判断） | 1 处（声明）+ 重生成；缺标签立即红 |

判据从"禁止 `path:` 字面量"扩成三条，全部可机械检查：**出现 `path:` 字面量**、**出现 key→文案映射表**、
**出现 `key === '<声明字段名>'` 分派**——命中任一即第二份清单。
证据：`guard.mjs` 的 `declaration-mirror` 与夹具 `features/beta/{model,ui}/bad-field-*`；
后端 `TestControlCompatibility` / `TestDeclaredControlShapes`；生成物升 v2（见 `canvas2/02-node-model.md` §5.1）。

## 7. 第三轮收敛（2026-12-17，参考/关联字段约束）

【已裁决】节点参考与关联关系字段的检测规则不再各写一份（老项目 `capability` 注册表 + `connection/builtin.json` 两份重叠表；前端 `canvas-connection-policy.ts` / `canvas-reference-fields.ts` 本地镜像）：

| 事实 | 唯一真源 | 生成物 / 消费方 | 陈旧检查 + 禁手写守卫 |
| --- | --- | --- | --- |
| 字段级参考/关联约束（`references` 槽位接受 Kind / Source / Role / 上限；`scopeId` 容器目标） | `modules/canvas/node` 的 `Field.Ref *RefSpec`（`canvas2/02` §5.1 声明表） | 生成物 v3 字段 `ref` 块 → 前端 `field-declarations.ts` 适配器 → `model/constraint-slots.ts` / `constraint-fields.ts` 纯预检 | `TestDeclarationArtifactCurrent` 逐字节；`declaration-mirror` 禁手写接受表 |
| 节点类型作为引用源可提供的槽位 Kind | `modules/canvas/node` 的类型级 `offers`（与 `containerTypes` 同形） | 生成物 v3 类型 `offers` → 适配器 `offeredKindOfType` | 同上 |
| 约束求值（写入期图不变量 + 声明合同） | `modules/canvas/constraint` 纯引擎（只按声明求值，无类型分支）；写入期权威 `write.plan` | 前端只镜像静态声明项做预检（失败打回不发命令），不替代服务端 | `archguard` 白名单 + 无类型字面量分支 + 零 IO |

完整设计（模块归属、DAG、声明形状、写核挂点、错误分类、前端读取与连线打回、施工顺序、开放项）见 `canvas-reference-constraint-module-2026-12-17.md`。判据同步追加：前端 `model/`、`ui/` 出现手写 `acceptKinds` / 接受关系映射表，或出现 `type === '<节点类型>'` 字面量分派 → 第二份清单。

**2026-12-17 二次裁决**：`Accept`/`Max` 词表已定稿（设计文档 §4.2 / §10-1，`canvas2/02` §4 已对齐；`registry.ts` 的 `acceptsSlotKinds` 已在批次 ③ 收回声明并删除；生成物已升 v3；`Command.slots[]`/`SlotWrite[]` 与 `visualEdges` 已删除）；槽位通路单一（`Command.slots[]` 删除）；`asset` 源本轮 fail-closed（`Sources` 先 `node`/`literal`，债务 W-07）；`@mention` 独立解析器；不存在纯视觉边。**2026-12-17 三次裁决**（设计文档 §11.5）：`RoleCaps` 本批不加；面板拖拽排序为前端投影+操作入口、顺序真源在后端；`literal` 源仅限文本（只用于 `text` 槽位，媒体走 `node`/`asset`）；本轮不为行作用域引用预留特殊形状；`scope` 类槽位开放范围（后于四次裁决定为禁止实现）。**2026-12-17 四次裁决**（设计文档 §4.2 / §11.5-5）：`scope` 类槽位禁止实现、明确不开放——`frame`/`submap` 只做结构化整理，禁止作为输入/输出；所有类型 `Accept` 不含 `scope`，`offers` 不列 `submap`/`frame`；`RefScope` 容器目标校验仍只服务 `scopeId` 归属字段。