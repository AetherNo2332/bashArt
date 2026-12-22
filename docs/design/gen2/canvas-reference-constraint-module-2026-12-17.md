# 节点参考与关联关系字段检测模块（字段约束）设计定稿（2026-12-17）

> 状态：**【已裁决 · 已施工（2026-12-17，批次 ①②③ 落地）】**（本文件定边界、声明形状与接入点；施工落地事实见 §2 第 2/3/4 条与 §9）。
> 口径：本文件内所有"落点 / 声明 / 挂点 / 错误分类 / 前端读取 / 连线打回 / 不做"均为已裁决项，不再以提案或倾向口径引用；§10 为 2026-12-17 二次裁决记录（原五项开放项已全部落定），§11 为槽位通路只读调研结论与泛用性裁决（§11.5 为 2026-12-17 三次 + 四次裁决落定的 5 条细则，全部已定稿）。
> 旧项目侦察证据：`open-ai-canvas-pr3`（只读）；关键路径见 §1。
>
> 关联文档索引：`canvas2/01-module-map.md`（分包与 DAG）、`02-node-model.md`（字段声明与生成链）、`03-asset-bindings.md`（槽位模型与校验时机）、`04-connection-projection.md`（连线=投影）、`07-reference-resolution.md`（提交期 `refs` 归一）、`declaration-ledger.md` §2/§7（跨端清单台账）、`AGENTS.md` §4（DAG 模板）、§8（canvas2 模块合同）、§11（文档索引）。

## 1. 老项目事实（只读核对）

| 事项 | 老实现 | 证据（相对 `open-ai-canvas-pr3/`） |
| --- | --- | --- |
| 机制不是一处，而是**四条并行链** | `references`（字段声明解析）、`connection`（图连线准入）、`generationSettings.referenceBindings`（本次冻结绑定）、`task.MentionHost`（工具 `@`）；前端再镜像一遍 | 新仓 `docs/design/gen2/canvas2/07-reference-resolution.md:9`；旧仓 `backend/internal/canvas/references/*`、`connection/*`、`contract/generation.go`、`task/mentions.go` |
| 规则声明源是**两份手维护重叠表** | capability 注册表描述符 `ConnectionPolicy{AcceptedInputKinds, MaxInputCount, CanGraphSource/Target, CanReference…}` + 内嵌 `connection/builtin.json`（`inputKind/mode/blocked/acceptedInputKinds/acceptedSourceTypes`）；`AcceptedInputKinds` 两边都写，`Mode` 只在 JSON，`MaxInputCount` 只在注册表 | `backend/internal/canvas/capability/descriptor.go:22-31`、`capability/builtin.go:36-44`、`connection/policy.go:15-22`、`connection/builtin.json:1-15` |
| 检测的不变量（共约 44 条） | 图连线：端点存在/自连、类型注册/blocked、handle 合法、重复边、目标接受来源类别、最大输入数、mode 兼容（`connection/policy.go:81-147`）；字段引用解析：来源存在/类型/媒体/角色/容量/歧义、首尾帧/遮罩须图片、全局 100 条上限（`references/resolve.go:285-325`）；文档 reconcile：**DFS 环检测 `reference_cycle`**（`references/reconcile.go:93-125`）；提交期：资源归属 `resource_not_owned`、节点已删 `entity_deleted`、临时素材 `transientId`、合同形状（`references/generation_validation.go:26-41`、`commands/references_admission.go:11-36`、`contract/generation.go:173-197`） | 同左 |
| 触发点 | 编辑期命令 `Plan` 里先跑 reconcile（含环检测），再走连线专项 `connection.Validate`；前端拖线时先跑本地策略 `canvasConnectionError`，失败 toast 拒绝、不写字段；接受后把连接写进目标节点 `inputBindings`（字段投影） | `commands/planner.go:144-153`、`commands/upstream_pure.go:3832-3869`、`web/src/pages/canvas/use-canvas-connection-controller.ts:248-257`、`web/src/lib/canvas/canvas-connection-policy.ts:13-59`、`web/src/lib/canvas/canvas-reference-fields.ts:242-287` |
| 前端「读取后端机制」的做法 | **不是运行期回查后端**：后端导出器在构建期生成三份 golden JSON，`go generate` 生成 TS 合同；前端静态 import（`capability-manifest.ts` 等）并在本地镜像一遍规则（含第二份 DFS 环检测）；golden 由后端测试逐字节守卫 | `backend/cmd/export-canvas-capability-schema/main.go:25-42`、`backend/internal/canvas/contract/generate/main.go:11-14`、`capability/manifest_golden_guard_test.go:88-122`、`web/src/lib/canvas/capability-manifest.ts:20-22,350-387`、`canvas-reference-fields.ts:242-261` |
| 病灶 | 同一件事算四遍；规则两处声明；准入三层叠加（编辑 / 提交 / 模型能力）且时机切不清；以「边」为输入（canvas2 无边缘真源）；handle 规则多处硬编码；前端手写第二份模型容量口径；自由边绕过字段准入；图连线阶段不查环 | `07-reference-resolution.md:9`；旧仓 `connection/policy.go:99-109`、`resolve.go:193-205` 与 `mutation.go:561-573` 重复角色-类型表 |

结论（已裁决前提）：老项目确有"节点参考/关联关系字段在修改时检测"的能力，但**规则声明、求值引擎、前端镜像、提交期能力校验全揉在一起**；新架构保留能力、拆掉耦合，不搬代码与表结构。

## 2. 新架构的硬前提（本次核对的事实）

1. 新口径里**没有边真源**：连线是槽位的投影；「连线 = 写目标节点的槽位字段（暴露 key `references` → 存储 `slots`）」——`canvas2/04` §1、`03` §8、`07` §3。
2. **后端已落地（2026-12-17 批次 ①②）**：`node` 已有 `RefSpec`/`Field.Ref`/`offers` 与 `references`（`Path="slots"`）、`scopeId`（`RefScope{ContainerTarget:true}`）声明；`slot` 纯值包；`constraint` 纯求值引擎；`write.plan` 已接入（`checkScope` 规则体迁入引擎，新增 `ConflictRef="ref_conflict"`）；`api.Command` 无 `slots`（唯一写入口 `FieldWrite{Path:"references"}`）。`convert` 节点类型尚未建字段表，其 `references` 声明随 `convert` 类型落地时补。
3. **前端已落地（2026-12-17 批次 ③）**：`SlotWrite[]`/`Command.slots[]` 脚手架已删除；`model/field-declarations.ts` 为 v3 适配器（`slotDeclarationFor` / `offeredKindOfType` / `acceptsSlotKind`）；`model/constraint-slots.ts` / `constraint-fields.ts` 为纯预检；`model/commands.ts` 写槽位走 `FieldWrite{Path:"references"}`；`use-connection-drag.ts` 连线 = 写 `references` 槽位（预检失败打回、不留边痕迹）；`visualEdges`/本地视觉边存储已删除；`registry.ts` 不再手写 `acceptsSlotKinds`；派生边由节点槽位纯投影。
4. 声明生成链已收敛为 **v3**：`backend/modules/canvas/node/declgen_test.go`（`artifactVersion=3`，逐字节陈旧检查）→ `web/src/features/canvas/model/generated/node-declarations.json`（类型 `offers` + 字段 `ref` 块）→ `model/field-declarations.ts` 适配器；守卫在 `web/scripts/guard.mjs` `declaration-mirror`（含禁手写接受关系表、禁 `node.type === '<类型>'` 分派）与 `backend/modules/canvas/internal/archguard`；台账 `declaration-ledger.md` §2。

## 3. 【已裁决】模块分层与归属（解耦方式）

**一句话：规则只写在 `node` 声明里；引擎只按声明求值；`write` 只负责在写事务里调用并把违规翻译成分类错误；前端只读同一份声明的生成物做本地预检，服务端仍是唯一权威。**

| 层 | 落点 | 拥有什么 | 不拥有什么 |
| --- | --- | --- | --- |
| 规则声明 | `backend/modules/canvas/node`（现有包，不新建） | 字段上的 `Field.Ref *RefSpec`（参考/关联字段约束）；类型级 `offers`（某类型节点作为引用源能提供的槽位 Kind，与现有 `containerTypes` 同形） | 不跨节点求值 |
| 槽位值模型 | `backend/modules/canvas/slot`（`01-module-map.md` 已规划） | `Slot{Kind,Label,Role,Source}` 四字段与 `Parse/Encode`（仅四字段；未知字段、槽位带生成参数 → 拒）；**Kind 取值词表归声明轴 `node`**（`backend/modules/canvas/node/reference.go:31-39` 的 `SlotKind*` 常量、`backend/modules/canvas/node/node.go:55` 的 `IsSlotKind`），本包按符号引用、不另写一份枚举 | 不做跨节点判定 |
| 求值引擎（本次新增） | `backend/modules/canvas/constraint`（平铺不变量子包） | 纯函数 `Check(Env, []Pending) []Violation`：按声明校验参考/关联字段的写入期不变量；**唯一**内置规则是跨类型一致的图不变量（§4.3） | 不碰 store / IO / 权限 / 模型能力 / 资产归属；不含任何节点类型名或字段名分支 |
| 写核 | `backend/modules/canvas/write` | 在 `plan` 中收集待判动作、喂引擎、翻译错误、整条拒绝；**删掉**自己的 `checkScope` 规则体（`write.go:366-394`） | 不写规则清单 |
| 前端 | `web/src/features/canvas/model`（纯 model 层） | 读生成物 v3 的适配器 + 纯预检函数；hook 接线；UI 只展示 | 不复制服务端权限/归属/模型能力/CAS；不手写类型分派 |

**裁决：不进 capability / foundation，不并入 write / node：**

- 不进 `capability/*`：§3.1 通用层准入三条（自有单点不变量 / 多域同构协议 / 真复用）均不命中；规则携带 canvas 节点类型语义，§8.4 明令「槽位校验、引用解析留在 `modules/canvas`」。建能力包属"只服务单一消费者却夹带私有语义"的预留抽象。
- 不进 `foundation/*`：带业务语义，§3.3 禁止业务能力 DTO/规则下沉。
- 不并入 `write`：写核负责编排与幂等/CAS；把规则求值摊进写核会重新长出一份散落清单（正是老项目病灶）。
- 不并入 `node`：`node` 是纯声明表（"字段是什么"）；求值要读快照做跨节点判定（"一次写入判什么"）是另一条能力轴，按 S1 拆包。

**DAG（已裁决；与 `01-module-map.md` §2 白名单、`AGENTS.md` §4 模板对齐）：**

```text
node        → api
slot        → 标准库 + 声明轴 node（按符号引用槽位 Kind 词表；同域边 `slot → node` 已登记于 `backend/scripts/arch/dag.txt:63`）
constraint  → api, node, slot
write       → api, node, slot, constraint, store
view/read/refs/submission/edge  → 不 import constraint
```

- `constraint` 被 `write` 以**门面边**调用（纯值纯函数，单测不需要伪造）。
- 将来若需要资产归属/版本等外部事实，走**端口边**：端口在 `api/deps.go`，`write` 预解析成事实喂引擎，引擎仍零 IO（见 §5.5）。
- 无环：`node` 不反向依赖任何子包。

## 4. 【已裁决】声明形状（唯一真源在 `node`）

### 4.1 Go 声明形状（定稿）

```go
// 放在 node 包，随 Field 一起成为唯一声明源。
type RefKind string

const (
    RefSlot  RefKind = "slot"  // 参考字段：暴露 key references → 存储 slots
    RefScope RefKind = "scope" // 归属关联字段：scopeId → 容器
)

// RefSpec 是字段上的参考/关联约束；nil 表示普通值字段，引擎跳过。
type RefSpec struct {
    Kind            RefKind
    Accept          []string // 仅 RefSlot：可接受的槽位 Kind（media.image / media.video / media.audio / character / text；`scope` 槽位已禁止，不开放）
    Sources         []string // 仅 RefSlot：允许的 Source.Type（node / asset / literal）；空 = 不限
    Roles           []string // 仅 RefSlot：允许的 Role（"" 表示无角色）；空 = 不限
    Max             int      // 仅 RefSlot：槽位数上限；0 = 不限
    ContainerTarget bool     // 仅 RefScope：目标必须是 frame / submap 容器
}

type Field struct {
    // …现有 Key/Path/Domain/Kind/Control/Values/Default/Required/Readers/Writers…
    Ref *RefSpec // 非 nil 即参考/关联字段，写入期由 constraint 引擎按它求值
}
```

类型级「可提供的槽位 Kind」与现有 `containerTypes` 同形，放同一个声明文件并纳入 `node.Check()` 交叉校验：

```go
// offers: 节点类型 → 它作为引用源能提供的槽位 Kind；未列出 = 不能被引用。
var offers = map[string]string{
    "text": "text", "draw": "media.image", "image": "media.image",
    "video": "media.video", "audio": "media.audio",
}
```

### 4.2 各类型声明（2026-12-17 二次裁决定稿；与 `02` §4 已对齐）

| 类型 | `references` 字段（`RefSlot`） | `scopeId` 字段 | `offers` |
| --- | --- | --- | --- |
| `text` | 无（`text` 只作 `offers` 的引用源 Kind） | `RefScope{ContainerTarget:true}` | `text` |
| `draw` | `Accept=[media.image]`, `Max=1` | 同上 | `media.image` |
| `image` | `Accept=[character, media.image, text]`, `Max=0`（不限；**不接受** `media.video` / `media.audio`） | 同上 | `media.image` |
| `video` | `Accept=[character, media.image, media.video, media.audio, text]`, `Roles=["", first_frame, last_frame, start_frame, style]`, `Max=0`（不限） | 同上 | `media.video` |
| `audio` | `Accept=[character, text]`, `Max=1`（**不接受** `media.audio`） | 同上 | `media.audio` |
| `convert`（字段表未声明，随批次补） | `Accept=[media.image, media.video]`, 固定 1 | 同上 | 不列（不能作为引用源） |
| `frame` / `submap` | 无 | 无（现状硬规则不变） | 不列（不能被引用；容器只做结构化整理，**禁止作为输入/输出**） |

- 裁决依据：`image` 不接受 `media.video` / `media.audio`；`audio` 不接受 `media.audio`；`Max` 参考旧项目已上线口径（`open-ai-canvas-pr3/backend/internal/canvas/capability/builtin.go:36-44` 的 `AcceptedInputKinds` / `MaxInputCount`：`image`/`video` 不限、`audio`=1；`connection/policy.go:133-146` 的 mode 规则同向）。
- **`Sources` 裁决**：本轮只给 `["node","literal"]`；`asset` 源写入本轮 fail-closed 直接拒绝（`invalid_command`），等 `assets` 归属查询端口接入后再把 `asset` 加入 `Sources`（见 §5.5、§10-3、债务 `W-07`）。**`literal` 仅限文本**：literal 源只允许用于 `Kind=text` 槽位，不得承接 `media.*` 媒体槽位（媒体只走 `node`；`asset` 待 W-07 放开后才加入 `Sources`/生效）；`03` §3/§4 已同步。
- **`scope` 类槽位禁止（2026-12-17 四次裁决，定稿）**：**「把一整个 submap（子画布/子模组）整组作为输入」是禁止实现的功能**。单个 `node` 作为输入才是真的；`frame` 与 `submap` 只用于结构化整理，**禁止做输入输出**。因此：**`scope` 类槽位明确不开放、且禁止实现**（不是"暂不开放"），任何类型 `Accept` 不含 `scope`；`offers` 不列 `submap` / `frame` 为引用源；`03` §4 原"只对 `video` 开放"口径作废，改为禁止/不适用。与 `RefScope`（`scopeId` 归属字段）区分清楚：容器合法性校验**仍只服务 `scopeId` 字段**（`RefScope{ContainerTarget:true}`，判断归属目标是不是 frame/submap），不产生任何输入槽位，也不代表容器可作为引用源。声明轴 `node` 的槽位 Kind 词表（`node.SlotKind*`）不含 `scope`（`03` §3 已同步）。
- **代码已同步（2026-12-17 批次 ③）**：`web/src/features/canvas/model/registry.ts` 的 `acceptsSlotKinds` 已删除，`ui/node-prompt-panel.tsx` 改从 `slotDeclarationFor(type)?.accept?.length` 派生；`02` §4 文字已按本裁决修订。

声明写法沿用现有构造辅助函数风格（`contentField` / `settingField`）；`references` 字段 `Kind=json`、`Control=none`（不由普通设置面板编辑）、`Domain=content`、`Readers/Writers` 按 §5 口径给 `user/program/agent`。**槽位内部字段（Kind/Label/Role/Source）不进字段表**（`03` §3），由 `slot.Parse` + `constraint` 校验；`references` 这个暴露 key 本身进字段表（`02` §3 映射表），所以写入走统一 `FieldWrite`。

`node.Check()` 追加声明自洽校验：`Max ≥ 0`；`Accept/Roles/Sources` 取值在已知词表内；`ContainerTarget` 只允许与 `RefScope` 搭配；`RefSlot` 字段 `Kind` 必须是 `KindJSON`；`offers` 每个类型都有字段表、值在槽位 Kind 词表内；`RefScope` 与现有「容器类型不带 scopeId、非容器必须带 scopeId」交叉规则合并；**承载生成提交的类型（声明了模型选择字段 `optionsFrom=modelCatalog`）必须在 `offers` 登记媒体槽位 Kind**（`media.image` / `media.video` / `media.audio`）——错配即在装配期拒绝启动（fail-closed）。

> **2026-12-23 补记（DEBT-CANVAS-AX-04 结项，提交 `6af9d0668`）**：`offers` 的语义**只有一条**——「本类型作为引用源能提供什么槽位 Kind」。它**不再**兼作「生成提交承载」的判据：承载判据来自**声明表事实**（该类型是否声明了模型选择字段），实现在 `backend/modules/canvas/node/declarations.go` 的 `carriesGeneration` / `declaresModelSelection`；生成能力名（image / video / audio）仍从该类型提供的媒体槽位 Kind 取。`draw` 登记 `media.image` 本身正确（笔迹可被引用为图像），只是它**不承载**生成提交——提交侧因此在早期以 `not_submittable` 拒绝，而不是拖到模型为空才以 `model_missing` 挡下（后者答非所问）。新增的自洽规则即用于防止这两条轴再次静默漂移。

### 4.3 写入期 vs 提交期（不越界，已裁决）

| 时机 / 归属 | 判什么 |
| --- | --- |
| **写入期 · `constraint` 引擎（同一次写事务的快照 + 本命令写后态）** | ① 声明合同（违规 `invalid_command`，无 `conflicts[]`）：槽位值形状（只四字段、无生成参数、枚举合法；`scope` Kind 不存在）、槽位 `Kind` ∈ 目标 `Accept`、`Role` ∈ `Roles`（`Roles` 非空时）、`Source.Type` ∈ `Sources`（本轮 `asset` fail-closed 拒绝；`literal` 仅限 `Kind=text`）、源类型 `offers` 必须等于槽位 `Kind`（声明合同不符）、槽位数 ≤ `Max`；② 图/状态不变量（**引擎内置、跨类型一致、不按节点类型分支**；违规 `conflict` + `ConflictRef`）：`node` 源必须存在于同画布且未软删、不能指向自身、同 `(Kind, 源身份, Role)` 不重复、`node` 源边不成环（DFS）；③ `scopeId` 目标必须存在未删且是容器（沿用 `ConflictScope`） |
| **提交期 · `refs` / `generation`（写核不判）** | 源节点 `currentOutputId` 是否存在、资产版本是否过期（`stale_binding`）、资产归属 scope 复核、模型能力（数量/时长/比例 → `capability_unsupported`）、临时素材未解析（`invalid_reference`） |
| **编辑期 · 前端（提示非门禁）** | 按声明做本地预检与能力水位标注（`02` §5 补充裁决：标注不拒绝写入；真正的写入拒绝仍只有后端静态校验这一级） |

## 5. 【已裁决】写核接入与语义

### 5.1 唯一写入口：`references` 字段写（收敛前端 `slots[]` 脚手架）

- 规范形状：`FieldWrite{NodeID: 目标节点, Path: "references", Op: set|unset, Value: 槽位 map JSON}`（`unset` = 清空槽位字段）。连线落点 = 向目标节点写一个 `Source=node` 的槽位（`07` §3）。
- 前端现有 `Command.slots: SlotWrite[]`（`model/types.ts:128-131`、`http-transport.ts:224`）不得成为第二条写入口。**同批收敛**：前端槽位写入统一改走 `fieldWrites` 的 `references`（`addSlotCommand` 内部产出一条 `FieldWrite`），`slots[]` 脚手架删除；后端 `api.Command` 不新增 `slots` 字段。写面出现 `edges` 仍直接报错（现状不变）。细则见 §10-2。

### 5.2 `plan` 内挂点（`write/write.go`）

1. `checkShape`（命令形状）不变。
2. `Creates` / `FieldWrites` 循环里保留现状的字段存在性、面可写性、`Field.Validate`（静态形状）。
3. **新增**：所有 `Creates` 初始字段与 `FieldWrites` 收集完后、组装 `txNodes/changes` 之前，把待判动作交给引擎**一次批量求值**，依据「快照 + 本命令写后态」：
   - 同命令里"先删槽位 A 再绑槽位 B"按写后态判（不在循环里用旧快照逐条判，避免误报超限 / 重复）；
   - `Creates` 用服务端分配后的新节点 id 参与（新节点不可能被同命令里的其他节点引用——引用需要已知 id）；
   - `unset` 同入求值（清空不违反 `Max`；`Min` 写入期不判，必填属提交期）。
4. 违规 → 返回 `api.Error`，**整条命令拒绝、不落库**；通过 → 原流程提交。
5. 现有 `checkScope`（`write.go:366-394`）规则体迁入引擎 `RefScope` 求值并删除旧函数，行为等价（容器不带 scopeId、目标存在未删、必须是 frame/submap）。

**与 LWW / 幂等 / 冲突的关系：**

- LWW 只放松"同 `(nodeId, path)` 基线不符"的拒绝；结构不变量不放宽。约束违规整条拒绝；`superseded` 仍是事后通知，两类事不混。
- `bodyHash(cmd)` 在重试循环前已计算（`write.go:69`），引擎不改命令体、不影响幂等；同 `OpID` 重放返回原回执。
- 引擎只读 `snap` + 命令动作，不额外读库；违规时不调用 `Commit`，无部分应用。

### 5.3 错误分类

| 违规 | reason | `conflicts[]` |
| --- | --- | --- |
| 槽位形状不合法 / Kind 不被目标接受 / Role 或 Source 越界 / 超 `Max` / 源类型 `offers` 与槽位 Kind 不符 | `invalid_command`（声明合同类） | 否 |
| 自连 / 成环 / 重复来源 / 源节点不存在或已删 | `conflict` | 是，新增 `ConflictRef`（`ConflictType = "ref_conflict"`） |
| `scopeId` 目标非法（沿用现状） | `conflict` | 是，沿用 `ConflictScope` |
| 同命令既删又写 / 节点已软删 | `invalid_command` / `entity_deleted`（沿用现状） | 否 |

不新造大分类、不解析字符串；前端按机器可读 `reason` + conflict `type` 分支。

### 5.4 引擎输入（纯值、无端口）

```go
type Env struct {
    Nodes  map[string]api.NodeRecord
    Fields map[string]map[string]api.FieldRecord // nodeID → path → 字段行
}
type Pending struct {
    NodeID string; Type string; Key string; Op api.FieldOp; Value json.RawMessage
}
type Violation struct {
    NodeID string; Path string; Code string; Reason api.Reason; Conflict *api.Conflict; Msg string
}
func Check(env Env, pending []Pending) []Violation // 空切片 = 全部通过
```

- 声明来自 `node.FieldOf(type, key).Ref` 与 `node.OfferedKind(type)`；槽位值由 `slot` 包解析。
- 引擎无状态、无缓存、无 IO；`constraint` 命中现有"业务代码禁 IO import"守卫。

### 5.5 延后接入的外部事实（端口边）

`03` §6 要求写槽位时判「`asset` 源是否归属当前 scope」。这需要 `assets` 能力包的归属查询，属外部事实，**不在纯引擎内**。`assets` 合同定型（本仓现有债务已记 `AssetResolver` 待接）后在 `api/deps.go` 声明窄端口（一条能力轴），由 `assembly/` 注入，`write` 先把资产事实解析成 `Env` 补充字段再喂引擎；端口未接前不做前端伪造、不放行也不冒充已校验——缺端口时按 fail-closed 拒绝 `asset` 源的写入，并在债务表登记退出条件（细则见 §10-3）。

## 6. 【已裁决】前端读取机制（跨端清单三件套，沿用现有链）

**不做运行期约束接口**（老项目也是构建期静态生成物；运行期权威是写核回执）。沿用同一条链：

```text
backend/modules/canvas/node（Field.Ref + offers）
  └─ UPDATE_NODE_DECLARATIONS=1 go test ./node -run TestDeclarationArtifactCurrent
       ▼
web/src/features/canvas/model/generated/node-declarations.json   （version 2 → 3）
       ▼ 只读 import
model/field-declarations.ts  →  model/constraint-slots.ts / constraint-fields.ts（纯预检）
```

生成物 v3 形状（只增不改，向后兼容 v2 字段段；序列化稳定性规则不变：类型字典序、字段声明序、omitempty、两空格、末尾换行、无时间戳）：

```json
{
  "version": 3,
  "types": [
    {
      "type": "video", "container": false,
      "offers": "media.video",
      "fields": [
        { "key": "references", "path": "slots", "domain": "content", "kind": "json", "control": "none",
          "readers": ["user","agent"], "writers": ["user","program","agent"],
          "ref": { "kind": "slot", "accept": ["character","media.image","media.video","media.audio","text"],
                   "sources": ["node","literal"], "roles": ["","first_frame","last_frame","start_frame","style"],
                   "max": 0 } }
      ]
    }
  ]
}
```

- 槽位合同放在**字段的 `ref` 块**里，不另起「类型级 slots 块」——同一事实只出现一次，前端 `slotDeclarationFor(type)` 从字段声明里按 `ref.kind === 'slot'` 查找，不在前端出现字段名字面量分派。
- 前端适配器新增：`slotDeclarationFor(type)`、`offeredKindOfType(type)`、`acceptsSlotKind(type, kind)`；未声明 → `undefined`，调用方 fail-closed（不猜）。
- 纯预检（`model/constraint-slots.ts`）：`evaluateSlotBinding({source, target, targetSlots, candidate})` 只镜像 §4.3 写入期可本地判定的项：`self_loop` / `target_missing_or_deleted` / `node_locked`（按现有锁定语义）/ `slot_kind_not_accepted` / `offered_kind_unknown` / `slot_limit_reached` / `duplicate_source` / `cycle` / `role_not_allowed` / `source_type_not_allowed`。未知类型、缺声明 → `{ok:false, reason}`。
- 纯预检（`model/constraint-fields.ts`）：`evaluateFieldWrite(type, key, value, surface)`：字段未声明 / 面不可写 / 枚举非法 / 必填为空，全部从生成物派生（`isWritableField` 已有，不复制）。
- **守卫扩展（`guard.mjs` 的 `declaration-mirror`）**：适配器必须 import 生成物；禁 `path:` 字面量；新增两条——`model/`、`ui/` 内不得手写 `acceptKinds` / 接受关系映射表；不得出现 `type === '<节点类型>'` 之类按类型字面量分派（与现有 `key === '<字段名>'` 同族）。配违规夹具，写错就红、删掉即绿。
- **台账登记（已落）**：`declaration-ledger.md` §2 新增「参考/关联约束声明」行与 §7 第三轮收敛记录；「节点 UI 描述」行的 `acceptsSlotKinds` 按本裁决收回声明（`registry.ts` 只留图标/尺寸/比例锁/`createFields`/`editableContent` 等纯 UI 策略），随同批施工收敛。

## 7. 【已裁决】前端连线打回链路（预检失败不发命令）

| 阶段 | 行为 |
| --- | --- |
| 起拖（`use-connection-drag.onPortPointerDown`） | 记录源节点/端口/原点；解析源节点 `offeredKindOfType`；未知类型允许起拖，候选预检会 fail-closed |
| 悬停候选（帧任务 `writeSurface`，不逐帧提交） | `findSnapTarget` 几何命中 → 对候选跑 `evaluateSlotBinding`：`ok` → 可落点高亮；`ok:false` → 禁用/弱化并保留 reason；未命中 → `targetNodeId=null` |
| 松手落点（`endDraft`） | 预检失败：清空草稿，**不构造 Command、不写视觉边、不发请求**，经 `onReject(reason)` 提示；预检通过：构造写 `references` 字段的槽位命令（`addSlotCommand`，`surface=user`，一个 op 一个 `opId`）→ `use-canvas-commands` 的 `guard/submit` 提交；落空白：静默取消 |
| 服务端回执 | 成功：走现有 `applyReceipt`，派生边由视图重算（`04` §2）；拒绝：现有 `mapTransportError → failPending + pushConflict` 路径回滚乐观态，按服务端 reason 出 `canvas.error.<reason>` 文案 |
| 非连线字段修改 | 面板改字段 / 槽位增删在提交前共用同一预检入口（`evaluateFieldWrite` / `evaluateSlotBinding`），UI 组件不写规则 |

- 预检 reason 与服务端 `ReasonCode` **分两族**：本地 precheck 码只做 UX 分类（`canvas.connection.reject.*` 文案 key，渲染期 `useT()` 求值，不做模块级 `translate()`）；服务端拒绝走既有冲突条/文案，不混。
- 本地预检通过 ≠ 服务端接受；权限、资产归属、模型能力、并发 CAS 仍只在服务端判。
- **不存在纯视觉边（2026-12-17 二次裁决）**：边只反映 node 间关系、从字段解析而来；前端连线只为人直观地连，没有任何"只画线"的语义。全应用只保留「连线 = 写目标节点 `references` 槽位」一条语义；`visualEdges` / 本地自由视觉边存储（`localforage` 视觉边、`DEBT-C-07` 方向）**删除**；预检失败即打回、不留任何边痕迹。`04-connection-projection.md` 已同步改写，代码改动归施工批次 3（见 §10-5）。

## 8. 测试与守卫清单（窄测）

- `node`：`RefSpec` 声明期负例（`Max<0`、非法 Accept/Role/Source、`ContainerTarget` 配 `RefSlot`、`RefSlot` 非 JSON kind、`offers` 未登记类型）；`TestDeclarationArtifactCurrent` 自动覆盖 v3 逐字节陈旧检查。
- `slot`：四字段解析正负例（缺字段、多字段、生成参数出现在槽位、非法枚举、源形状）。
- `constraint`：纯函数正负例覆盖 §5.3 每一行；写后态合并（同命令先解绑再绑定）；成环/自连/重复/缺失/已删；`RefScope` 迁移等价用例；零 IO 守卫。
- `write`：连线写槽位违规 → 整条拒绝、回执不落库；幂等重放不受影响；`superseded` 路径不变；原 `checkScope` 用例全绿。
- `archguard`：DAG 白名单登记 `slot`、`constraint` 及其允许边；写核 / 引擎无节点类型字面量分支；`constraint`/`slot` 禁 IO；声明完整性调扩展后的 `node.Check()`。
- 前端：`constraint-slots.test.ts` / `constraint-fields.test.ts` 每个 reason 一负例 + 正例 + 未知类型 fail-closed；`commands.test.ts` 槽位命令形状；`use-connection-drag` hook 测（合法落点提交 / 非法落点无命令且收到 reason / 空白取消）；`field-declarations.test.ts` v3 形状；`guard.mjs` 夹具。

## 9. 【已裁决】施工顺序与不做

**施工顺序（批次号不进代码名，见 `AGENTS.md` §10）**：
1. **声明 + 槽位字段**：`RefSpec`/`offers`/`node.Check()`；`references`（`→slots`）字段进 `node.declarations`；`slot` 值模型；生成物升 v3 + 前端适配器；写核先接受 `references` 字段写入（静态形状）。
2. **引擎 + 写核接入**：新建 `constraint`；`checkScope` 迁入；`plan` 挂点；`ConflictRef`；契约测试；archguard 白名单与分支守卫。
3. **前端预检 + 连线落槽位**：`constraint-slots/fields`、`addSlotCommand`（走 `references` 字段写）、`use-connection-drag` 预检与打回、文案；收敛 `registry.ts` 的 `acceptsSlotKinds` 与 `Command.slots[]` 脚手架。
4. **外部资产事实**：`assets` 合同定型后加窄端口做 `asset` 源归属/版本事实；提交期 `refs`/`generation` 按既有合同接入。

**明确不做**：不做边表 / 边上字段 / 写边入口；不做 OT/CRDT；不做第二份手写规则清单（后端引擎无类型分支、前端无类型分派）；不以运行期接口拉约束；不在写核判模型能力/资产版本/输出非空；不建能力包 / 不下沉 foundation；不搬旧仓 `connection/builtin.json`/`policy.go`/`references/*` 代码与表结构；不做 E2E。

## 10. 【已裁决】开放项（2026-12-17 二次裁决，全部落定）

> 原五项开放项经用户二次裁决全部定稿；以下为裁决记录与代码待同步标注，不再作为开放项引用。

1. **`references` 的 `Accept` / `Max` 词表（已定稿）**：`image` **不接受** `media.video` / `media.audio`；`audio` **不接受** `media.audio`；`Max` 参考旧项目已上线口径（`image`/`video` 不限 `0`，`audio`=1，`draw`=1，`convert`=1）；`text` 无槽位。词表进 `node` 声明 `Field.Ref`/`offers`（见 §4.2，`02` §4 已同步）。**代码已同步（批次 ③）**：`registry.ts` 的 `acceptsSlotKinds` 已删除，前端接受关系改由生成物 v3 派生。
2. **槽位通路收敛（已定稿：单一通路且原生强泛用）**：全应用只有 `FieldWrite{Path:"references"}` 一条槽位写通路；`Command.slots[]` / `SlotWrite[]` 脚手架删除（`05` 的 `Command` 定义已同步去掉 `Slots`；前端 `types.ts` / `http-transport.ts` / `commands.ts` 的 `slots` 与 wire 命令 `slots` 已在批次 ③ 删除）。旧项目 slot/inputBindings/referenceBindings 的只读调研结论与泛用性方案见 §11。
3. **`asset` 源归属写期校验（已裁决：选 A，本轮 fail-closed）**：`asset` 源写入直接拒绝（`invalid_command`）；声明 `Sources` 本轮只给 `["node","literal"]`；等 `assets` 归属查询端口接入后再放开。债务条目已登记 `docs/build/canvas-external-capability-wiring-debt-2026-12-15.md` 的 **W-07**（证据/根因/归属/临时方案/退出条件）。端口合同定型后才在 `api/deps.go` 声明窄端口 + `assembly/` 注入 + `contracttest` fake。
4. **`@mention` 解析（2026-12-23 裁决：属引用归一轴，不作为独立能力轴）**：@mention 与引用归一是同一条线上的相关功能，**不作为与引用归一并列的独立能力轴**——不得自带自己的规则、失败语义族或声明真源；**允许在引用归一轴内部拆一个很细的子包承载 @mention 相关代码**，该子包必须自述为引用归一轴的子集 / 子不变量。当前实现（已按裁决落地，提交 `a7d39686f`）：@mention 解析留在 `refs` 包内，按一轴一文件拆分为 `refs/normalize.go`（引用归一轴）与 `refs/mention.go`（**引用归一轴的 @ 解析子集，非第二条轴**），`refs/refs.go` 收为导出面（`ParseMentions` 见 `backend/modules/canvas/refs/refs.go:48`、`ValidateMentions` 见 `:53`，均为单行转发）；实现见 `refs/mention.go:36` 的 `parseMentions`、`:93` 的 `validateMentions`、`:99` 的 `expandPrompt`。本轮**未**新建独立子包；若将来拆出独立子包，仍须自述为引用归一轴的子集 / 子不变量。`write` 在写提示词字段时调用并复用 `invalid_command` + 子码（`backend/modules/canvas/api/errors.go:42`）；`constraint` 引擎不感知 `@`、不解析提示词文本。`@` 归一仍只在 `refs`（`07` §9）。
5. **纯视觉边（已裁决：不存在纯视觉边）**：边只反映 node 间关系、从字段解析而来；前端连线只为人直观，只保留「连线 = 写目标节点 `references` 槽位」一条语义。`visualEdges` / 本地自由视觉边（`localforage` 视觉边存储、`DEBT-C-07`）**删除**；`04-connection-projection.md` 已按此改写。**代码已同步（批次 ③）**：`use-connection-drag.ts`、`model/connections.ts` / `use-canvas-commands.ts` 的 `visualEdges` 写入与本地存储已删除，连线松手通过预检后提交写 `references` 的 `FieldWrite`。

## 11. 槽位通路调研结论（2026-12-17，旧仓只读）与泛用性裁决

> 调研对象：`open-ai-canvas-pr3`（只读）。结论：**单一通路（唯一写入口 `FieldWrite{Path:"references"}` + 一份槽位 map + `constraint` 引擎按 `node` 声明求值）原生足以覆盖旧项目全部引用输入形态，不拆多个引用字段、不加槽位级属性。**

### 11.1 旧仓的引用输入形态（并行通道 → 新槽位）

旧仓同一节点上并存多种互不相同的引用通道（典型视频节点同时持有 `referenceNodeIds` + `referenceTextNodeIds` + 首尾帧标量 + `inputBindings`；分镜行再叠加 `assetBindings` + `characters`），但它们拆解后只差**三个维度：来源身份（node/asset/literal）、槽位 Kind（media.image/video/audio/character/text；`scope` 属结构输入槽位、已禁止实现）、Role（`""`/first_frame/last_frame/start_frame/style 等）**——新槽位四字段 `Kind/Label/Role/Source` 已全部承载。

| 旧机制（证据在旧仓） | 新槽位形状 |
| --- | --- |
| `metadata.referenceNodeIds`（平铺媒体参考数组，`relation/projection.go:56-71`）+ `metadata.inputBindings[]`（`{id,nodeId,resourceId,transientId,mediaType,role,order,resolution}`，`capability/structured.go:15-17`、`references/resolve.go:109-126`） | `slots` 槽位 map（`Kind=media.*`、`Source=node`，`Role` 区分普通参考/首尾帧/遮罩）；不再是平铺字段 |
| `metadata.referenceTextNodeIds`（`relation/projection.go:58,81-89`） | `Kind=text` 槽位（`Role=source-text`，如声明允许） |
| `metadata.videoStartFrameNodeId` / `videoEndFrameNodeId` 首尾帧标量（`relation/projection.go:43,147-159`） | 槽位 `Role=first_frame` / `last_frame`（不再有标量字段） |
| 分镜行 `row.assetBindings[]` / `row.characters[]`（`capability/rows.go:18-19`、`resolve.go:178-225`） | `Kind=character` 槽位（`Source=asset + AssetVersion`）；行作用域本身退役（见 §11.4-5） |
| 批量表行 `row.inputNodeIds[]`（图上限 10，`resolve.go:237-239`） | 行表退役，不做 |
| 角色卡 `imageReference` / `audioReference`（`builtin.go:135`、`read_projection.go:55-57`） | 同一角色资产的 facet，归 `Kind=character` 槽位（`Source=asset+version`） |
| `generationSettings.referenceBindings[]`（本次冻结，`contract/generation.go:83-102`） | **不是槽位**：提交快照，归 task，不回写画布 |
| 提示词侧 `referenceImages/Videos/Audios` 分组（`storyboard/prompt.go:12`） | 提交期 provider 映射，归 `generation`，不是画布通路 |
| 连线 | 投影结果；写入时物化成 `Source=node` 槽位（`FieldWrite{Path:"references"}`） |

### 11.2 为什么「一份 `references` + role」就够（不拆多引用字段）

- **拆字段（旧仓路线）**：每加一种输入语义就加一条平铺字段、一套投影规则、一份前端清单——旧仓 1.1 的十余种形态即后果，且写入口/去重键/排序键/提交归一重复处理。**不搬**。
- **单 map + role（已裁决）**：唯一写入口 `references`；声明集中一个 `Field.Ref` 块；引擎一次批量求值；`refs` 只归一份有序列表；新增来源类别/角色只改声明，不动通路。
- **槽位不持久化顺序号**：旧仓 `Order` / `priority` 不搬；顺序由 `refs` 的 `(roleRank, label, kind, sourceKey, version)` 全序派生（`07` §6），`roleRank` 来自声明，避免第二份顺序真源。
- **来源形状不扩字段**：`Source` 的 `node / asset+version / literal / empty` 已覆盖旧仓 `nodeId / resourceId / transientId` 三选一（`contract/generation.go:177-182`）；旧 `resolution: latest/snapshot` 策略由「`asset` 钉版本 + `node` 取当前输出」覆盖（`03` §7），槽位不再保留该字段。
- **Label 自动命名 / `@` 别名**：沿用 `Slot.Label`；命名计数规则是前端 UI 策略（纯函数，不进声明/引擎）；`@` 解析独立（§10-4）。

### 11.3 声明 vs 引擎的边界（不让 Accept/role 变成新特例硬编码）

| 维度 | 归属 |
| --- | --- |
| `Accept`（可接受 Kind）、`Sources`（本轮 `node`/`literal`，literal 仅文本）、`Roles`、`Max`、`offers`、role 排序 Rank | `node` 声明（`Field.Ref` + `offers`，生成物 v3 派生） |
| `RoleCaps`（按 role 的分角色上限，可选扩展点） | 声明（仅当出现「首帧≤1、尾帧≤1、风格参考 N」这类需求时在 `RefSpec` 增可选字段并进 v3；旧仓唯一先例是 `workbench/tasks.go:153-158` 首尾帧各 ≤1，当前总量 `Max` 已够，见 §11.4-1） |
| 源节点存在未删、禁自连、`(Kind, 源身份, Role)` 不重复、node 源边不成环（DFS，吸收旧仓 `references/reconcile.go:93-125`）、`scopeId` 容器目标 | `constraint` 引擎内置，跨类型一致、无类型/字段名分支（`offers` 与槽位 `Kind` 不符按声明合同 `invalid_command`，§5.3） |
| 资产归属/版本过期、模型能力（数量/时长/比例）、临时素材解析 | 提交期 `refs` / `generation`（引擎不判） |

### 11.4 吸收 / 不搬

| 旧仓做法（证据在旧仓） | 裁决 |
| --- | --- |
| 结构化绑定 `{来源, mediaType, role, order}` 形状（`contract/generation.go:83-92`） | **吸收思路**（抽象成槽位 `Kind/Role/Source`，字段名/枚举不照搬） |
| role 区分首尾帧/遮罩/文本源/普通参考；角色卡同资产多 facet | **吸收**（`Slot.Role` + `Kind=character`，角色白名单进声明） |
| 声明驱动字段合同 + 构建期生成物 → 前端静态读取 + 逐字节守卫（旧 `capability/manifest*.go`） | **吸收为方法**（`Field.Ref` + `node.Check()` + v3 + `declaration-mirror`） |
| 声明输入的 DFS 环检测（`references/reconcile.go:93-125`）、重复键 `(Kind, 源, Role)`（`resolve.go:262-282`） | **吸收**为 `constraint` 内置图不变量 / `07` §5 去重键 |
| `connection/builtin.json` 第二份表；`connection/policy.go` / `manual.go` 的 mode switch；平铺 `referenceNodeIds`/`referenceTextNodeIds`/首尾帧标量；行 `assetBindings.priority` 权重；前端硬编码覆盖清单与第二份容量口径（`canvas-connection-policy.ts`）、前端手写 DFS 环检测（`canvas-reference-fields.ts:242-261`）；自由视觉边 | **不搬**（规则回 `node` 声明；跨类型不变量归引擎；槽位四字段不加第五属性；前端只读生成物；不存在纯视觉边） |

### 11.5 细则裁决（2026-12-17 三次裁决 + 四次裁决；全部已定稿）

1. **`RoleCaps`**：【已裁决】本批**不加**。旧仓首尾帧各 ≤1 是唯一分角色上限证据；当前总量 `Max` 已够，出现第二个分角色容量场景时再在声明侧补可选 `RoleCaps`（进 v3），不加进槽位字段。
2. **面板拖拽排序**：【已裁决】允许拖拽排序，但它是**前端的投影与操作入口**：拖拽结果必须经 `FieldWrite{Path:"references"}` 写回后端（后端校验并落槽位），**顺序真源在后端**——持久槽位数据 + 声明排序键，由 `refs` 按 `(roleRank, label, kind, sourceKey, version)` 全序派生（`07` §6）；槽位仍为四字段（不加 `order` 字段），前端不保留第二份顺序真源、不写本地顺序存储。
3. **`literal` 源**：【已裁决】**仅限文本**。literal 只允许用于 `Kind=text` 槽位，不得承接 `media.*` 媒体槽位（媒体只走 `node`/`asset`）；`03` §3/§4 已同步。
4. **行作用域引用**：【已裁决】本轮 canvas 槽位通路**不为行作用域预留特殊形状**；分镜行 / 批量行随 drama / shortplay 域另行建模。
5. **`scope` 类槽位**：【已裁决·四次裁决】**禁止实现、明确不开放**（不是"暂不开放待需求"）。单个 `node` 作为输入才是真的；`frame` / `submap` 只用于结构化整理，**禁止作为输入/输出**——"把一整个 submap 整组作为输入"是禁止功能。`03` §4 原"结构输入 `scope` 只对 `video` 开放"口径作废改为禁止/不适用；所有类型 `Accept` 不含 `scope`，`offers` 不列 `submap`/`frame`；容器合法性校验只服务 `scopeId` 归属字段（`RefScope{ContainerTarget:true}`），不产生输入槽位。前端/后端/`refs`/`generation` 均不得出现 submap/frame 整组展开为输入的路径。