# Canvas 2.0 设计定稿

本目录只放 **canvas2 的目标设计**，不是现状描述。现状以 `docs/design/architecture-current-state-2026-12-11.md` 为准；两者冲突时，现状看那份，方向看本目录。

## 1. 为什么另起一套

不是「重构太慢」，是三处结构成本在持续复利：

| 成本 | 现状证据 |
| --- | --- |
| 同一规则两份实现 | `commands/native_previs.go` 与 `agentadapter/previs` 各维护一套 previs 字段规则 |
| 写路径三条并存 | 浏览器 operations、整份保存、Agent 文档提交都进 `CommitDocument`，但 `planner` + `upstream_pure.go`（约 4.1k 行）仍在做文档级差分 |
| 暴露层吃掉六成代码 | `backend/internal/canvas` 78.9k 生产行中，`agentadapter/*` 约 47.6k |

结论：**新建 `canvas2`，只做域内核与对外门面；不整体搬运 canvas1。**

## 2. 范围

### 做

- 节点字段级 CRUD：字段是唯一真源，节点是字段的装配视图。
- 节点与资产槽位一套统一模型：参考节点、`@mention`、asset 绑定走同一个 slot。
- 连线只做投影与前端工具，不落库、不做真源。
- 对外三个门面：读、写、订阅；消费方只经窄接口接入。
- 引用只归一一次：连线、`@mention`、资产绑定由 `refs` 一个模块收敛成 `ref1..N`，出画布只剩编号、角色、媒体（见 `07`）。
- 对 `generation` / `eventbus` / `assets` 只依赖端口；与 `task` 的关系是「它读我的提交视图、我接收它的运行态回写」，画布不进提交写路径。

### 不做

- **Agent 面分批接入**：`agent` 是与 `user`、`program` **同级**的第三个操作面，本批只冻结 op 形状、字段白名单与门面接入位置；tool catalog、上下文组装与批量命令编排（建立在 agent 操作面之上）随 `agent` 重构批次落地，不提前建空包（见 `05-facades-and-consumers.md` §5）。
- **previs / director 系节点**：不做。
- **行表节点**（`script` / `batch-table` / storyboard rows）：不做。
- **分享、协同编辑类实时协作（光标 / presence / 逐字符合并）、legacy 迁移**：不做。**多来源同字段写入按服务端到达顺序覆盖（字段级 LWW）属于基础写入语义，不是协同编辑**，首个版本就要有。
- **旧画布兼容**：项目未上线 cutover，不做兼容层、不做双读。

## 3. 节点清单（首批）

| 类型 | 定位 | 可生成 |
| --- | --- | --- |
| `text` | 正文、提示词、草稿 | 否 |
| `draw` | 绘图记录与图片载体 | 否（后续可接图片生成） |
| `image` | 单张图片，与 `video` / `audio` 同构 | 是 |
| `video` | 视频片段 | 是 |
| `audio` | 音频素材 | 是 |
| `convert` | 媒体转换（输入 1 路，输出新资产） | 否（由转换服务执行） |
| `frame` | 背板 / 视觉分区；可携带 `scopeId` 承担归属 | 否 |
| `submap` | 子画布容器与作用域 | 否 |

`frame` 与 `submap` 都只是「节点上有一个 `scopeId`」，核心不建模目录树，也不做路径寻址。Agent 侧看到的目录结构是 surface 之上的一层转译，不代表底层是目录制。

两者**互斥且不嵌套**：一个节点最多一个 `scopeId`，只能指向 `frame` 或 `submap` 之一；容器自身不再带 `scopeId`；两种容器不能互相归属。详见 `02-node-model.md` §4。


## 4. 文档索引

| 文档 | 内容 |
| --- | --- |
| `01-module-map.md` | 分包、依赖方向、端口、外部关系 |
| `02-node-model.md` | 节点类型、四域字段、生成字段、版本与并发 |
| `03-asset-bindings.md` | slot 统一模型、@mention 归属、校验时机 |
| `04-connection-projection.md` | 边=投影，视觉边只在前端 |
| `05-facades-and-consumers.md` | 三个门面、六个消费方、外部能力包端口 |
| `06-cutover.md` | 冻结、并存、第一刀、验收与回滚 |
| `07-reference-resolution.md` | `refs` 引用归一：三个入口 → `ref1..N`，画布语义的边界 |
| `08-settings-fields-and-defaults.md` | 设定字段切模型保留/回退规则、默认值唯一读取口径（提案，待裁定） |
| `09-frontend-local-development.md` | 新项目 canvas2 模块本地施工说明：三门面接入、第一刀步骤、fake 边界、写集边界与验收清单 |

节点参考/关联关系字段检测模块（`constraint` 引擎、`Field.Ref`/`offers` 声明、写核挂点、生成物 v3、前端预检与连线打回）见 `../canvas-reference-constraint-module-2026-12-17.md`【已裁决 2026-12-17】。

新项目前端总纲另见 `../frontend-greenfield-construction-standard-2026-12-14.md`，canvas2 模块前端施工见 `09-frontend-local-development.md`。**两份文档都是全新项目施工单**：本目录 `01`–`08` 是老项目设计稿，只作思想参考；老项目代码只读侦察（功能实现 + 错误做法），不修改、不迁移、不兼容、不双写。项目尚未开发，不做 E2E。总纲 §9 两项已裁决（2026-12-14）：语言切换无 reload（禁模块级 `translate()`）、Radix + shadcn 通吃工作台与后台（含后台，不引入 AntD），canvas2 模块同样适用。

## 5. 决策台账

已定：

- 字段级真源；节点是装配结果，不是独立写入口。
- 字段三层：画布信息字段（结构 + 内容，含可编辑 `prompt`）/ 生成设定字段（`ratio` 等，**同样持久化**）/ 提交快照（只在 task，不落画布）。沿用 `canvas-node-data-model-2026-12-12.md` 的四域与扁平暴露面。
- `image` 保留，与 `video` / `audio` 同构。
- `frame` 可携带 `scopeId` 承担归属；核心仍是一层扁平 `scopeId`，不建模目录树。
- 边不落库，只投影。
- **存储作用域（2026-12-16 补）**：所有存储——服务端字段行与前端本地投影——一律按 **(账号 scope, canvasId) 复合键**隔离；node 记录与边都不得跨 canvasId 命中。投影态（派生边 + 视觉边）生命周期绑定画布会话：关闭即清，重载由字段/槽位重新解析，不跨会话残留。详见 `04-connection-projection.md` §5。
- 槽位统一：参考节点 = 槽位来源之一，不是另一套机制。
- 对外只经门面，不穿层 import 子包。
- 外部能力包只经端口，端口由 canvas2 定义、外部实现。
- **不支持槽位级覆盖**：槽位只有 `Kind` / `Label` / `Role` / `Source` 四个字段，生成参数只在节点上；需要按参考图调参时用具名字段扩展（见 `02-node-model.md` §5.1）。
- **引用归一只有一个模块**：`refs` 把槽位 / `@` / 资产版本收敛成 `ref1..N`，画布语义到此为止。连线不是第四种来源——它在写入时物化成槽位，`refs` 不读 `edge`（见 `07`）。
- **槽位与提交快照分两层**：编辑层（画布字段）只存意图——参考哪个节点、用哪个资产的哪个版本、prompt、ratio；快照层（task）存事实——这次实际用的是哪张图、哪段音频、提交那一刻的 ratio。画布不存解析结果，快照不回写画布（见 `03` §2）。
- **模块按字段粒度命名，不沿用文档差分的词**：`document` 改名 `view`（字段行 → 节点视图），门面方法 `Read.Canvas` 返回 `View`。canvas2 没有 Document 对象，也没有快照差分、planner、整份保存。
- **`materializer` / `mediaversions` 不保留**：回写作业归 `task`、资产注册归 `assets`、媒体版本退化成 `outputs[]` + `currentOutputId` 字段加一条 CAS 规则（见 `01` §7）。
- **`view` 与 `submission` 不合并**：前者装配节点视图（所有人读），后者装配提交载荷（只有 `generation` 读）。合并会让 `view` 同时被 UI 读面和提交路径拉动，职责重新变糊；宁可多一个包，也不让提交语义渗进通用读面。
- **幂等与变更权威（2026-12-14 定）**：同 `OpID` 且 `Command` 体一致才返回原回执，体不同则拒绝 `operation_id_reused`（不静默当成功）；回执 `changes[]` 仅作 ACK / 水位提示，**订阅事件才是安装的唯一权威**（见 `05-facades-and-consumers.md` §1.1）。
- **字段级 LWW 并发（2026-12-14 改判）**：同一 `(nodeId, path)` 的多来源写入不拒绝、不合并，按服务端到达顺序覆盖；`BaseVersion` 降为观测值，`conflicts[]` 只报 `superseded` 与结构冲突（删除-编辑、`scopeId` 移动、指针 CAS）；不做 OT/CRDT、不做光标/presence（见 `05-facades-and-consumers.md` §1.1、`02-node-model.md` §6）。
- **结构判据按性质、不按数字（2026-12-14 裁决）**：端口、子包门面、`api/`、前端模块该不该拆，只看能力轴、失败语义、fake 边界、归属唯一、第二份实现与声明单一真源；方法数与符号数只作观测报告。判据总则见 `AGENTS.md` §2.1。
- **op 与操作面（2026-12-14 裁决）**：op 是画布后端唯一操作单位（一条 `Command` = 一次 `Write.Apply`）；`user` / `program` / `agent` 三面同级；批量命令编排建立在 agent 操作面**之上**，产出仍是普通 op，不构成第二条写通道（见 `05` §1 / §5）。
- **节点字段含结构字段，按面声明（2026-12-14 裁决）**：`x` / `y` / `width` / `height` / `locked` / `scopeId` 与内容、设定字段同入一张字段声明表；每个字段声明 `Readers` / `Writers`，结构字段默认不进 agent 操作面，agent 要编辑就显式加入（见 `02` §5）。
- **表前缀 `canvas_*`（2026-12-14 裁决）**：跟随域包名，不用 `canvas2_*`；本目录名 `canvas2/` 只是历史目录名。
- **参考/关联关系字段的检测模块（2026-12-17 裁决）**：规则唯一真源在 `node`（`Field.Ref *RefSpec` + 类型级 `offers`），槽位值模型在 `slot`，纯求值引擎为域内新子包 `constraint`（只按声明求值、零 IO、无类型分支）；`write.plan` 按写后态批量求值、违规整条拒绝（声明合同类 `invalid_command`、图不变量类 `conflict` + `ConflictRef`）；连线 = 写目标节点 `references` 字段（唯一写入口，取消 `slots[]` 第二入口）；前端只读同一份 `node-declarations.json` v3 生成物做本地预检、失败打回不发命令，服务端仍是唯一权威；不建 capability/foundation。详见 `../canvas-reference-constraint-module-2026-12-17.md`。
- **参考/关联约束二次裁决（2026-12-17）**：`image` 不接受 `media.video`/`media.audio`、`audio` 不接受 `media.audio`，`Max` 参考旧项目已上线口径（`image`/`video` 不限、`audio`=1、`draw`=1、`convert`=1）；槽位通路单一且原生强泛用（旧项目 slot/inputBindings 只读调研见设计文档 §11）；`asset` 源本轮 fail-closed（`Sources` 先 `node`/`literal`，债务 W-07）；`@mention` 独立解析器、`constraint` 不感知；**不存在纯视觉边**（`04` §3，`visualEdges`/本地自由视觉边删除）。

- **参考/关联约束三次 + 四次裁决（2026-12-17，见设计文档 §11.5）**：① `RoleCaps` 本批不加；② 面板拖拽排序 = 前端投影与操作入口，顺序真源在后端（`07` §6）；③ `literal` 仅限文本（只用于 `Kind=text`，媒体只走 `node`/`asset`，`03` §3/§4）；④ 本轮不为行作用域引用预留特殊形状；⑤ `scope` 类槽位禁止实现、明确不开放（「submap 整组作为输入」是禁止功能；`frame`/`submap` 只做结构化整理、禁止作为输入/输出，`Accept` 不含 `scope`、`offers` 不列；`RefScope` 只服务 `scopeId` 归属字段）（2026-12-17 四次裁决，设计文档 §11.5-5 / §4.2）。

暂无待裁定项。
