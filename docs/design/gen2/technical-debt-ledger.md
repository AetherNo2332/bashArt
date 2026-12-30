# 技术债务台账（technical debt ledger）

> 状态：**台账，不是裁决**。本文只登记已定位的缺陷与待裁定项的候选口径；【待裁定】项的「倾向」不构成裁决，须由指定责任人拍板后才可施工。
> 范围：本文只收录 **canvas 跨子包轴散居分析** 挖出的条目。canvas 域内已有的其它债务（W-07 / W-08 / D-CANVAS-*）仍以各自原台账为准，本表不复制、不改写它们的结论。
> 关联：`docs/design/gen2/subpackage-discipline-tightening-2026-12-22.md`（D-TIGHT-05 / `6 T2）、`docs/design/gen2/declaration-ledger.md`（跨端清单台账）、`docs/design/gen2/debt-rulings-2026-12-21.md`（债务拍板裁决范式）、`backend/ARCHITECTURE.md`（守卫实现契约）。

## 0. 本台账的读法

- **编号**：`DEBT-CANVAS-AX-0n`。`AX` = 跨子包轴（axis）散居分析，与既有 `D-CANVAS-*`（节点类型批次）、`D-TIGHT-*`（子包纪律收紧）、`DEBT-PROTO-*`（协议）编号空间互不重叠。
- **每条固定给出**：现象 / 证据（`文件:行`，逐条实读核对）/ 违反的不变量或判据 / 影响面 / 建议处置 / 状态（待修 or 待裁定，需谁拍板）/ 关联提交。
- **状态词**：**待修** = 缺陷已坐实、可直接施工；**待裁定** = 缺陷已坐实但修法需责任人先拍板（附候选口径与倾向）；**待裁定 + 待修** = 修法需先拍板，拍板后仍需施工。
- **禁止把「倾向」写成裁决**：本文出现的每个「倾向」都标注为倾向，裁决权归「需谁拍板」栏列出的责任人。
- **不按数量判**：条目只描述**性质**（两份清单 / 判据语义与用途错配 / 归属散居 / 写入缺基线），不描述行数、文件数、符号数。

---

## DEBT-CANVAS-AX-01 · outputs 写入非原子（缺基线的 LWW 整体覆盖）

**现象**

outputs 字段写入是 LWW 整体覆盖；CAS 只覆盖指针 currentOutputId，outputs 没有基线保护。两个并发 task 终态回写同一节点时，后写者按自己的快照整体覆盖 outputs[]，静默丢掉先写者的产出，连 superseded 通知都不发。

**证据**（逐条实读核对）

- `backend/modules/canvas/writeback/writeback.go:159` — 代码内既有注释即本条缺口声明：「已知缺口（债务登记，本批不做 B2）：这条 outputs 写入**不带 BaseVersion**」。
- `backend/modules/canvas/writeback/writeback.go:164` — outputs 的写入体：`NodeID: nodeID, Path: node.KeyOutputs, Op: api.FieldOpSet, Value: raw(merged)`，**无 BaseVersion 字段**。
- `backend/modules/canvas/writeback/writeback.go:176` — 同一批命令里的指针写入**带**基线：`Value: raw(merged[len(existing)].ID), BaseVersion: pointerVersion`。同一条命令内两个字段的版本化待遇不同，即本条缺口的形状。
- `backend/modules/canvas/writeback/writeback.go:157` — `merged := write.AppendOutputs(existing, added)`：合并结果在**回写侧快照**上算好后作为整体值下发，写核不再重算。
- `backend/modules/canvas/writeback/writeback.go:75` / `:87` / `:101` — 回写侧先读快照（`:75`）→ 在该快照上算合并（`:87`）→ 才交写核（`:101`）；两个并发回写者各自基于**同一份**快照算出各自的 merged。
- `backend/modules/canvas/write/write.go:390` — 写核 2.5 段的职责声明：「outputs[] 形状、currentOutputId 指向与其改指向 CAS」。
- `backend/modules/canvas/write/write.go:422` — 2.5 段里 outputs 只过 `checkOutputsValue(writes[idx].fw.Value)`（形状校验），**无基线校验**。
- `backend/modules/canvas/write/write.go:431` — 同一段里 currentOutputId 才走基线：`!casAllows(fw.BaseVersion, existing.Version)`。
- `backend/modules/canvas/write/write.go:558` — 组装段的 superseded 判定条件是 `fw.BaseVersion > 0 && row.Version > fw.BaseVersion`；outputs 写入不带 BaseVersion，故**连 superseded 都不报**。
- `backend/modules/canvas/write/runtime.go:13` — 文件头已声明同一缺口：「上面的 CAS 只覆盖**指针** currentOutputId；outputs[] 的写入是 LWW 整体覆盖……修法要给契约面新增「追加」语义（api/dto.go + 前端生成物），属独立批次，由域负责人裁决。」
- `backend/modules/canvas/write/runtime.go:55` — `checkOutputsValue` 上方注释：「它只校验**形状**，不校验基线：outputs 的写入是 LWW 整体覆盖」。
- `backend/modules/canvas/api/contract.go:188` — 契约面口径：`BaseVersion` 是**观测值**，上送用于诊断与本地未确认保护，**不是拒绝条件**。故当前契约面根本没有「带基线的字段写入」这一动作。
- `backend/modules/canvas/api/contract.go:268` / `:274` — 冲突分类只有 `superseded`（事后通知）与 `pointer_cas`（指针改指向的结构性冲突）两种，**没有** outputs 追加冲突这一类。
- `backend/modules/canvas/README.md:44` — 「写入永远生效（LWW）」是当前被承认的语义；缺口在于 outputs 是**派生集合**，整体覆盖对它不成立。

**违反的不变量或判据**

「同一份派生事实唯一写者 + 版本化写入」被破：outputs 是派生集合（每次由既有集合 + 本批新增合并而来），却按**整体覆盖**语义写入，且不带基线——两个写者不是「谁后写谁赢」，而是「谁后写谁把对方的产出整段抹掉」。写核 2.5 段声明了 outputs 与指针两种职责，却只对后者实现了版本化。

**影响面**

同节点两次并发生成回写 → 前者产出（assetId / version / taskId）在节点上永久消失；指针有 CAS 故不会指错，但 outputs 是唯一索引，被覆盖的产出无法找回；用户侧表现为「生成结果丢失且无任何冲突提示」。

**复现思路（单测级）**

先在 program 面写入 outputs=[out-1] 并冻结 currentOutputId 行版本；构造两个不同 taskId/assetId 的终态回写，使其基于同一快照 revision 提交（假 Store 或真库双 goroutine 同时提交）；观察最终 outputs 只剩后写者一条，且 Receipt.Conflicts 中既无 pointer_cas 也无 superseded。
可用夹具：`backend/modules/canvas/api/contracttest/fake.go:168`（假 Store 的 revision CAS）、`backend/modules/canvas/writeback/writeback_test.go:109`（既有回写用例的装配方式）。

**建议处置**

不新增第二份合并实现。当前合并语义的唯一实现已在写核（`backend/modules/canvas/write/runtime.go:124` 的 `appendOutputs`，经 `backend/modules/canvas/write/write.go:38` 对外转发 `AppendOutputs`），修法应改**写核的写入语义**而不是在回写侧再补一层合并。

**退出条件（需域负责人裁决，记为 B2）**

给 outputs 引入「追加」语义而非整体覆盖——契约面（`api/dto.go` / `api/contract.go`）新增显式追加动作或带基线的字段写入，写核在基线不符时做 read-modify-write 重试或回报冲突（指针 CAS 式的 conflict），并同步前端生成物。B2 落地前行为保持现状。

**状态**

**已销·已关闭（已施工收口 2026-12-27，R-02 → B；波 2 槽 6，提交 `df9945bf7`）**。用户 2026-12-27 拍板 B：outputs 带基线写入 `BaseVersion` CAS，对齐指针 `:178` 口径（裁定正文 `debt-rulings-2026-12-21.md` §7）。LWW 尾巴（过期 outputs 仍追加生效、基线未在提交时冻结）单独接账为 `admin-handoff-2026-12-24.md` H-FOLLOW-15（待 canvas 域负责人裁；不重开本条）。

落地口径（施工后实读）：上方「证据」为**修前快照**，下列行号为修后状态——
- `backend/modules/canvas/writeback/writeback.go:135-137,169` — outputs `FieldWrite` 携带基线：`outputsBaseVersion = fieldVersion(snap, nodeID, nodeType, node.KeyOutputs)`（合并所依据的既有 `outputs[]` 行版本；`fieldVersion` 在 `:213-214`，无既有行则 0 = 未跟踪）。
- `backend/modules/canvas/write/runtime.go:12-13,52-56` — 缺口注释消项：outputs 带基线；基线过期（行版本 > BaseVersion）不阻止追加，按组装段通用 superseded 规则（`write.go:560`）在回执记 `ConflictSuperseded`（`Path=outputs`、带 serverVersion / clientBaseVersion）。
- `backend/modules/canvas/api/contract.go` 仅注释更新（`BaseVersion` / `ConflictSuperseded` 口径），**契约形状未变**，前端生成物无需跟随。
- 测试：`write/runtime_test.go` `TestRuntimeOutputsBaselineStaleReportsSuperseded`；`writeback/writeback_test.go` `TestApplyResultOutputsWriteCarriesBaseline`；既有指针 CAS 用例无回归。`go test ./modules/canvas/... -count=1` 全绿。

遗留（未在本次裁定内，不自动扩口）：过期 outputs 仍是 LWW 追加生效（只补事后 superseded 通知，未做「过期即拒绝」硬 CAS 或 read-modify-write 重试）；基线取自回写瞬间快照，未像指针那样在 `BusinessRef` / `SubmissionView` 提交时冻结——如需硬拒绝或跨 task 生命周期冻结，须域负责人另裁。PG live 状态：2026-12-19 记录时本机 `BASHART_TEST_PG_DSN` 未设；2026-12-27 起本机 PG 17 + `BASHART_TEST_PG_DSN`（用户级环境变量）已就绪，U-01 已收口（`admin-handoff-2026-12-24.md` §H-USER-01），canvas 涉 SQL 改动按需以 `go test -tags pg_live -p 1` 补跑。

**关联提交**

- `22c0cd2c9` — 分析与注释（`refactor(canvas): 画布 - 运行域产出追加语义归位写核与字段键提为声明常量`）。
- `6fd673454` — node 一轴一文件拆分背景（`refactor(canvas): 画布节点域 - 按能力轴拆分 node.go 为一轴一文件`）。
- `df9945bf7` — R-02 施工（`feat(canvas): 画布回写 - R-02 outputs 带基线写入 BaseVersion 与 superseded 通知`）。

---

## DEBT-CANVAS-AX-02 · 槽位 Kind 词表两份（node 与 slot 各持一份）

**现象**

**（落地前登记的病灶）** `node` 的参考/关联约束轴与 `slot` 的槽位值模型各持一份**内容相同**的槽位 Kind 词表，两份互不派生、互不引用。**已落地（2026-12-23）**：两份词表已收敛为一份，真源落在 `node` 声明轴，方向为 `slot → node`——详见状态栏。

**证据**（落地后实读核对，2026-12-23）

- `backend/modules/canvas/node/reference.go:31-39` — `SlotKindMediaImage` / `SlotKindMediaVideo` / `SlotKindMediaAudio` / `SlotKindCharacter` / `SlotKindText`：**唯一的槽位 Kind 词表**，落在声明轴（`node` 的参考/关联约束轴）。
- `backend/modules/canvas/node/reference.go:6` — node 侧自述该文件持有「取值词表」；同文件 `:43` 的 `isSlotKind` 是域内判定实现。
- `backend/modules/canvas/node/node.go:55` — `func IsSlotKind(kind string) bool { return isSlotKind(kind) }`：词表的**导出判定面**。
- `backend/modules/canvas/slot/slot.go:7` — slot 包自述：「槽位 Kind 的取值词表归声明轴（node）：本包按符号引用它判定 kind 合法性，不在本包另写一份枚举」。
- `backend/modules/canvas/slot/slot.go:28` — `const KindText = node.SlotKindText`：slot 侧按**符号引用**词表，不再自写枚举。
- `backend/modules/canvas/slot/slot.go:100` — `if !node.IsSlotKind(kind)`：slot 侧消费点改为符号引用（原 `slotKinds` map 已删除）。
- `backend/scripts/arch/dag.txt:63` — `canvas slot node`：新增同域边 `slot → node` 的登记条目。
- `docs/design/gen2/declaration-ledger.md:31` — 台账已把「槽位 kind 等静态枚举」判为**已收敛**（唯一真源 = 节点声明表，随声明进生成物）。那条收敛覆盖**前端侧**；后端侧的真源现落在 `node` 声明轴（上面的 `SlotKind*` 常量），与该行的方向一致。

**违反的不变量或判据**（以下三节记录**落地前**的病灶、影响面与候选口径，保留作历史；当前状态见状态栏）

「声明单一真源」：`docs/design/gen2/declaration-ledger.md:55` 判据原文——「同一串 key / 枚举在仓库里出现两次 → 第二份清单」。后端两份 Go 词表是同一串取值的两次书写，且两份各自被真实校验逻辑消费（`:96` 与 `:111`），意味着**任何一侧增删取值，另一侧不会同步**，且两侧同时生效——取值集在运行期可能分裂成两套。

**影响面**

- 新增一种槽位 Kind 时，若只改一侧：声明侧接受而解析侧拒绝（或反之），表现为「前端能存、后端拒写」这类只在具体 Kind 上暴露的漂移。
- 两侧都是**校验入口**：一侧放过、另一侧拦下，错误分类与子码会因命中哪一侧而不同，排查成本高于普通清单漂移。
- 影响面限于 canvas 域内槽位 Kind 取值；当前两侧取值集合一致，**尚未**产生运行期分裂。

**建议处置**

先定真源归属，再谈收敛方向——这本身是待裁定项（见状态栏）。两种候选口径各自有代价：

- **口径 A（node 为真源，slot 反向引用）**：`slot` 依赖 `node`，与 canvas 域内既有边方向一致（落地前 `slot` 只依赖 `api`），但会让纯值包 `slot` 依赖声明包 `node`，与 `slot` 当时「零 IO、纯值 + 纯函数」的定位有张力。
- **口径 B（node 反向依赖 slot）**：`node` 依赖纯值包 `slot`，方向上更符合「声明包不承载值模型」，但会新增一条同域边（见 DEBT-CANVAS-AX-05 的登记口径问题），且与落地前 `node` 只依赖 `api` 的形状不一致。

**状态**

**已裁定（2026-12-23）**：词表真源落 **`node`（声明轴）**，方向为 **`slot → node`**。

**台账原登记的倾向（口径 B：真源放纯值包 `slot`，`node` 反向引用它）被实际依赖方向证伪**——如实记录，不抹掉。按**实际依赖方向**裁决后落在 `node`，依据如下：

- `AGENTS.md` §4 的同域边模板**允许** `slot→node`、**禁止** `node→任何同域子包` ⇒ 真源放 `slot` 需要 `node→slot`，是模板明令禁止的边；
- 画布设计硬约束：`node` 只依赖 foundation、不依赖画布内其他包；`view` / `slot` / `edge` 只向下依赖 `node` ⇒ `slot→node` 是设计允许的方向（见 `docs/design/gen2/canvas2/01-module-map.md:49`）；
- 实际依赖方向：`node` 只 import `api`，域内既有同域边**全部指向 `node`** ⇒ `slot→node` 是同向扩展，不会反转域内边向；
- 无 import 环（`node → api`，`slot → node`）。

**落地**：提交 `5fe0fca24` 把词表真源归位声明轴（`SlotKind*` 常量 + `IsSlotKind` 判定面），`slot` 侧第二份枚举删除、消费改为符号引用；新增同域边 `slot → node` 已登记于 `backend/scripts/arch/dag.txt:63`（提交 `cfed68df0`）。节点声明生成物未变，前端生成物未重生成。

**残留（观察项，本条不记作已修）**：按 kind 分派的**字面量取值**仍是字面量（`refs` 包内文件级拆分后落在 `backend/modules/canvas/refs/normalize.go:244` / `:255` / `:311` / `:313` / `:315`；拆分前快照 `a7d39686f^` 的 `refs.go` 对应第 333 / 344 / 459 / 461 / 463 行）——它们不是词表定义点，只是消费侧用法，可进一步收敛为符号引用。

**关联提交**

- `5fe0fca24` — `refactor(canvas): 画布 - 槽位 Kind 词表真源归位声明轴，解析侧改为引用`：词表归位 `node`，`slot` 侧改符号引用，新增同域边 `slot → node`。
- `cfed68df0` — `fix(arch): 画布 - 补登 slot→node 同域邻接边到 dag.txt 登记表`：该边的登记条目（`backend/scripts/arch/dag.txt:63`）。
- `6fd673454` — node 一轴一文件拆分：`node` 侧的词表由本提交从 `node.go` 迁入 `reference.go`。
- `435598075` — `slot` 侧词表的引入提交。

---

## DEBT-CANVAS-AX-03 · @mention 解析器归属散居（落地前登记为「住在 refs，实为提示词解析轴」；已按 2026-12-23 裁决归位引用归一轴）

**现象**

**（落地前登记的病灶表述）** `@mention` 解析器住在 `refs` 包，当时的登记把它的语义判为「提示词解析」轴、**不是** `refs` 包的「引用生命周期」轴。**2026-12-23 用户裁决推翻了这一归轴前提**：@mention 与引用归一是同一条线上的相关功能（详见状态栏）。

**（已落地，2026-12-23）**：归属口径既已按裁决订正，落地形态取**包内文件级拆分**——`refs` 包按「一轴一文件」拆为**导出面** + **引用归一轴实现** + **@ 解析子集**三个文件，**未新建独立子包**（详见状态栏）。

**证据**（逐条实读核对）

**（落地前证据，2026-12-22 登记；行号对应拆分前快照 `a7d39686f^` 的 `backend/modules/canvas/refs/refs.go`，本次逐条复核命中）**

- `backend/modules/canvas/refs/refs.go:150` — `func ParseMentions(text string, slots map[string]slot.Slot) ([]Mention, error)`：纯文本 → 槽位命中的解析，输入是提示词正文。
- `backend/modules/canvas/refs/refs.go:207` — `func ValidateMentions(text string, slots map[string]slot.Slot) error`：同一解析器的校验入口。
- `backend/modules/canvas/refs/refs.go:214` — `func SlotsFromRaw(raw json.RawMessage) (map[string]slot.Slot, error)`：给 write 核用的薄封装（把 references 字段原值解析成槽位表）。
- `backend/modules/canvas/refs/refs.go:1` — `refs` 包自述：「画布引用归一的唯一模块：槽位 / @ 别名引用 / 资产 → ref1..N」——包的自有轴是**引用归一**。
- `backend/modules/canvas/refs/refs.go:421` — 引用归一路径（`expandPrompt`，拆分前位于 `:399`）内部调用 `ParseMentions(rawText, slots)`：解析器被**引用生命周期**复用。

**（落地后证据，2026-12-23 实读核对，提交 `a7d39686f`，逐条命中）**

- `backend/modules/canvas/refs/refs.go:17` — 包自述：「**本包只有一条能力轴：引用归一**……@ 解析**不是**与它并列的第二条轴，而是这条轴的一个子集：@ 别名就是槽位别名……它的失败语义复用归一（invalid_command + mention_unresolved），不另开子码族、不自带声明真源」。
- `backend/modules/canvas/refs/refs.go:22` — 「本文件是本子包的**导出面**：对外的包级函数都在这里，实现按能力轴分文件持有」；`:25` / `:26` 逐文件轴清单：`normalize.go` 引用归一轴 / `mention.go` 引用归一轴的 @ 解析**子集**（不是第二条轴）。
- `backend/modules/canvas/refs/refs.go:40` / `:49` / `:54` / `:61` — 4 个对外函数改为**只做一次转发**：`Resolve` → `normalize`、`ParseMentions` → `parseMentions`、`ValidateMentions` → `validateMentions`、`SlotsFromRaw` → `slotsFromRaw`（4 条转发分别位于 `:40` / `:49` / `:54` / `:61`）。
- `backend/modules/canvas/refs/normalize.go:1` — 文件自述「本文件拥有**引用归一轴**」；`:12` 「@ 解析不是另一条轴：它是这条轴的子集，住在 mention.go」；`:39` `normalize`；`:336` `slotsFromRaw`。
- `backend/modules/canvas/refs/mention.go:1` — 文件自述「本文件承载**引用归一轴的 @ 解析子集**——**不是**与引用归一并列的第二条能力轴」；`:4` 「失败语义也复用归一（invalid_command + mention_unresolved），不另开子码族」；`:5` 「槽位与别名的真源仍在 node 声明 + slot 值模型，本文件不自带声明真源」；`:24` `Mention`；`:36` `parseMentions`；`:93` `validateMentions`；`:99` `expandPrompt`；`:121` 展开路径调用 `parseMentions(rawText, slots)`。
- `backend/modules/canvas/write/write.go:468` / `:476` — 写核 2.6 段（`backend/modules/canvas/write/write.go:456` 注释为「提示词 @ 别名引用校验」）调用 `refs.SlotsFromRaw` / `refs.ValidateMentions`：**写核为提示词校验依赖了引用归一包**（拆分后调用点行号未变）。
- `backend/modules/canvas/submission/submission.go:97` — 提交装配调用 `refs.Resolve(snap, nodeID)`（`:96` 注释「引用归一 + 提示词展开走唯一模块 refs（@ 展开只在这里发生）」）：**第二个消费方**。
- `backend/modules/canvas/node/field.go:63` — 声明面的口径：「Mentions 标记提示词字段：写入与提交装配时按 @ 解析器校验 / 展开别名引用」——解析器的宿主字段域是**提示词**。
- `backend/modules/canvas/api/errors.go:42` — `SubcodeMentionUnresolved = "mention_unresolved"`：@ 解析失败复用归一的失败语义，未另开子码族。
- `backend/scripts/arch/dag.txt:36` / `:37` — `canvas refs node` / `canvas refs slot`：**同域边集合无变化**（拆分前后逐字节一致，未新增第二份邻接清单）。
- `docs/design/gen2/canvas-reference-constraint-module-2026-12-17.md:271` — 该行现载 **2026-12-23 裁决**：@mention 属引用归一轴、不作为独立能力轴，允许轴内拆细粒度子包；其前身是 2026-12-17 的「选 A，独立解析器（放 `refs` 或专门 `mention` 纯函数/子包）」——**当时就留了「或专门子包」这条未选的口径**，本题是它的延续。

**违反的不变量或判据**（以下三节记录**落地前**的归轴论证、影响面与候选口径，保留作历史；当前状态见状态栏）

「一条能力轴」（`AGENTS.md` §2.1 判据总则）：`refs` 包当前同时承载两条轴——引用生命周期归一（`Resolve` / `resolveSlot` / `nodeCurrentMedia`）与提示词文本解析（`ParseMentions` / `ValidateMentions`）。后者的输入是提示词正文与槽位别名，输出是命中区间，与「引用」这一不变量无关。

**影响面**

- 写核的提示词校验（`backend/modules/canvas/write/write.go:476`）经由引用归一包抵达，提示词校验的失败语义（`invalid_command` + `mention_unresolved`）与引用图不变量的失败语义（`conflict` + `stale_binding` / `invalid_reference`）在同一包内交织。
- 拆出独立子包会新增一条同域边（`write` → 新包），与 DEBT-CANVAS-AX-05 的登记口径问题耦合。
- 若维持现状，则 `refs` 包的「唯一模块」自述需要修正（它已不只是引用归一）。

**建议处置**

**（落地前登记的两个候选口径）**

- **口径 A（维持现状，只修正自述）**：`refs` 包自述改为「引用归一 + 提示词 @ 解析」，并在包内按轴分文件（`refs` 域内允许一轴一文件）。代价最小，但「一条能力轴」判据上仍是一个包两条轴。
- **口径 B（拆出独立 mention 纯函数子包）**：解析器独立成包，`refs` 只留引用归一，`write` 与 `refs` 各自依赖该包。代价是新增同域边与一次装配面改动；收益是解析轴有独立 owner、可独立测试。

**实际落地（口径 A 的「包内按轴分文件」+ 裁决的归轴订正，未取口径 B）**：用户裁决先推翻了「两条轴」的归轴前提（@mention 属引用归一轴），再在轴内取**包内文件级拆分**落地——**不新建独立子包**。口径 B 的独立 `mention/` 子包**未被采纳**。

**状态**

**已裁定（用户裁决，2026-12-23）**：**@mention 属引用归一轴，不作为独立能力轴；允许在轴内拆细粒度子包承载**。裁决原文两条合并生效——① 「@mention 确实和引用归一是一条线的相关功能。」② 「但也可以拆一个很细的子包。」

**台账原倾向（拆独立 `mention` 子包）已被用户裁决推翻**——如实记录，不抹掉。由此确定三条口径：

1. @mention **不作为与引用归一并列的独立能力轴**：不得自带自己的规则、失败语义族或声明真源，也不得在文档 / 台账里被登记成与引用归一**并列**的独立轴。
2. **允许轴内细粒度子包**：若拆，该子包必须自述为引用归一轴的**子集 / 子不变量**。
3. **失败语义仍复用引用归一**：@mention 解析失败复用 `invalid_command` + `mention_unresolved`（`backend/modules/canvas/api/errors.go:42`），不另开子码族。

**已结项（提交 `a7d39686f`，2026-12-23）**：本条原为【待裁定】（修法需责任人先拍板），现口径已定、代码已落地，两态一并解除。

**落地形态：包内文件级拆分（不是独立子包）**。裁决第 2 条允许「拆一个很细的子包」，实际落地取**更小的一步**——**不新建 `mention/` 子包**，而是在 `refs` 包**内部**按「一轴一文件」拆成三个文件：

| 文件 | 角色 | 关键符号 |
| --- | --- | --- |
| `backend/modules/canvas/refs/refs.go`（61 行） | **导出面**：对外的包级函数都在这里，实现按能力轴分文件持有 | `Resolve` / `ParseMentions` / `ValidateMentions` / `SlotsFromRaw`（4 个函数改为只做一次转发：`Resolve` / `SlotsFromRaw` 是字面单行，`ParseMentions` / `ValidateMentions` 是单条 return 转发） |
| `backend/modules/canvas/refs/normalize.go`（341 行） | **引用归一轴**实现 | `Result` / `normalize` / 快照索引 / 槽位解析 / `refKindOf` / `displayLabel` / `dedupeKey` / `slotsFromRaw` |
| `backend/modules/canvas/refs/mention.go`（155 行） | **引用归一轴的 @ 解析子集（非第二条轴）** | `Mention` / `parseMentions` / `validateMentions` / `expandPrompt` |

拆包前的 `backend/modules/canvas/refs/refs.go` 是单文件 **480 行**（拆分前快照 `a7d39686f^`），拆分后 `refs.go` 收为 **61 行**（该提交对 `refs.go` 的 diffstat「461」是**变更行数**，不是文件行数）。

**为何选「包内拆分」而非「独立子包」（硬理由）**：`ParseMentions` / `ValidateMentions` / `Resolve` 的消费方 `backend/modules/canvas/write/write.go:468` / `:476` 与 `backend/modules/canvas/submission/submission.go:97` **在本次施工写域之外**——迁到独立子包必须改这两个消费方（新增 import 与依赖边）→ 越界。包内拆文件可同时满足「不产生第二条轴 / 不改导出面 / 不新增同域边」三项约束。

**导出面零变化**：`refs` 包的对外符号集合拆分前后完全相同（6 个：`Result` / `Mention` / `Resolve` / `ParseMentions` / `ValidateMentions` / `SlotsFromRaw`；抽取比对 `missing=[]` / `extra=[]`）。17 个原声明体与落地后对应声明体**逐行**比对 `mismatch=0`——4 个原导出函数下沉为包内实现（`Resolve`→`normalize`、`ParseMentions`→`parseMentions`、`ValidateMentions`→`validateMentions`、`SlotsFromRaw`→`slotsFromRaw`），导出面同名转发补回，故对外形状零变化。

**同域边无变化**：`backend/scripts/arch/dag.txt` 字节未变（`canvas refs node` / `canvas refs slot` 仍是既有登记），未新增第二份邻接清单。

**变异测试**：临时移除 `canvas refs slot` 登记 → `TestSameDomainEdgesAreDeclared` **exit=1**，报 3 处（分别命中 `refs.go` / `normalize.go` / `mention.go`），arch 脚本同时出现 3 条 `G5-OBS-DAG-SOURCE`；字节级还原（sha256 与基线一致）后守卫回绿。

**关联提交**

- `a7d39686f` — `refactor(canvas): 画布 - @mention 解析归位引用归一轴，refs 包按一轴一文件拆分`：**本条结项的落地提交**（包内文件级拆分；未新建独立子包）。
- `4290ad191` — `feat(canvas): 画布后端主干与订阅/提交/回写链路（阶段1+2）`：`ParseMentions` / `ValidateMentions` / `SlotsFromRaw` 的引入提交。

---

## DEBT-CANVAS-AX-04 · nodeCapabilityOf 判据语义与用途错配（draw 被判为可承载生成提交）

**现象**

**（落地前登记的病灶）** `node` 的 `nodeCapabilityOf` 从 `offers` 派生生成能力，于是 `CapabilityOf("draw") == "image"`。`submission` 用它判断「是否承载生成提交」，draw 通过该判断，之后才以 `model_missing` 被挡——判据语义（能否作为引用源提供 media.image）与用途（是否承载生成提交）不是同一条轴。

**（实读细化，2026-12-23：原诊断被细化，不被抹掉）** 原诊断把病灶写成「`nodeCapabilityOf` 产出 `"image"`」这一**取值症状**。实读结论更精确一层：`draw` 在 `offers` 登记 `media.image` **本身完全正确**——`offers` 的语义就是「节点类型 → 它作为引用源能提供的槽位 Kind」，draw 的笔迹确实可被别的节点引用为图像，那个登记**未被本次修复改动**。真正错在**两条不同的轴共用了一个派生函数**：能力派生回答的是「这个 kind 对外**提供**哪种媒体能力」，提交侧要问的却是「这个 kind **自身**承不承载生成提交」（由生成侧事实决定）。draw 明明不承载生成，却因为共用同一个派生函数而通过了能力门。

**（放大器）** `offers` 一旦增删条目，会**静默**改写生成能力口径（同一张表驱动两条轴）——这才是病灶的结构性形状，不只是 draw 一个类型的取值问题。

**证据**

**（落地前证据，2026-12-22 登记；行号对应修复前快照 `6af9d0668^`，本次逐条复核命中）**

- `backend/modules/canvas/node/declarations.go:115` — `var offers = map[string]string{`：`offers` 的语义是「节点类型 → 它**作为引用源**能提供的槽位 Kind」（`:113` 注释原文）。
- `backend/modules/canvas/node/declarations.go:117` — `"draw": SlotKindMediaImage`（该常量 = `"media.image"`，见 `backend/modules/canvas/node/reference.go:31`）：draw 作为引用源可提供 media.image（笔迹可被引用为图像）。**该登记本身正确，本次修复未动**。
- `backend/modules/canvas/node/declarations.go:131` — `func nodeCapabilityOf(nodeType string) (string, bool)`：函数自述「返回节点类型对应的生成能力（image / video / audio），**从 offers 声明派生**（media.image → image）」。
- `backend/modules/canvas/node/declarations.go:137` / `:138` — `case offered == SlotKindMediaImage:` / `return "image", true`：draw 因此被判为具备 image 生成能力。
- `backend/modules/canvas/node/node.go:46` — 对外门面：`func CapabilityOf(nodeType string) (string, bool) { return nodeCapabilityOf(nodeType) }`。
- `backend/modules/canvas/submission/submission.go:86` — 用途点：`capability, ok := node.CapabilityOf(target.Type)`，命中失败才回「不承载生成提交」（`:89`，`SubcodeNotSubmittable`）。draw 命中成功。
- `backend/modules/canvas/submission/submission.go:103` / `:105` — draw 实际被挡在更后面：`model` 为空 → `SubcodeModelMissing`。
- `backend/modules/canvas/node/declarations.go:26` — draw 的字段声明只有 `drawing`（`contentOpaqueField`）与 `references`（`referencesField`）加结构字段，**无 `modelSetting()`**（对比 image/video/audio 各自带 `modelSetting()`，`:47` 等）。
- `backend/modules/canvas/node/declarations_test.go:234` / `:239` — 既有单测把「`draw` → `image`」**固定**为期望值：`TestCapabilityOfDerivesFromOffers` 的用例表含 `"draw": "image"`。即当时口径是被测试锁定的既有行为，不是偶然。

**（落地后证据，2026-12-23 实读核对，逐条命中）**

- `backend/modules/canvas/node/declarations.go:118` — `offers` 注释原文仍是「节点类型 → 它作为引用源能提供的槽位 Kind；未列出 = 不能被引用」；`:120` `var offers = map[string]string{`；`:122` `"draw": SlotKindMediaImage`——**该登记未被本次修复改动**（`offers` 回归单一语义）。
- `backend/modules/canvas/node/declarations.go:147` — `func nodeCapabilityOf(nodeType string) (string, bool)`：现自述「返回节点类型**承载的生成能力**」；`:148-150` **先判承载再取值**（`if !carriesGeneration(nodeType) { return "", false }`），`:151-162` 才从 `offers` 取能力名。
- `backend/modules/canvas/node/declarations.go:174` — `func carriesGeneration(nodeType string) bool`，`:175` `declaresModelSelection(declarations[nodeType])`：承载判据**来自声明表事实**（字段表里有没有模型选择字段）。
- `backend/modules/canvas/node/declarations.go:180` — `func declaresModelSelection(fields []Field) bool`，`:182` 判 `f.OptionsFrom == OptionsSourceModelCatalog`（常量见 `backend/modules/canvas/node/vocabulary.go:136`）。**未新建任何 kind 白名单 / 类型映射表**——判据来源是既有字段声明表。
- `backend/modules/canvas/node/declarationguard.go:85-102` — **新增的声明表自洽规则**：承载生成提交的类型必须在 `offers` 登记媒体槽位 Kind；`:95` 未登记即报错、`:100` 登记了非媒体 Kind 即报错，装配期 fail-closed。
- `backend/modules/canvas/node/node.go:50` — 对外门面 `func CapabilityOf(nodeType string) (string, bool)`；门面注释 `:44-49` 已写明判据来自声明面，而非「作为引用源能提供什么槽位 Kind」。
- `backend/modules/canvas/submission/submission.go:90` — 用途点 `capability, ok := node.CapabilityOf(target.Type)`；`:91-93` 不命中即 `invalid_command` + `SubcodeNotSubmittable`（`backend/modules/canvas/api/errors.go:48`）。draw 现在在这道门即被拒。
- `backend/modules/canvas/submission/submission.go:107-109` — `model` 为空 → `SubcodeModelMissing`（`backend/modules/canvas/api/errors.go:52`）：这道门现在**只有承载生成的 kind 才走得到**。
- 前端同源：`web/src/features/canvas/model/model-capability.ts:68` — `nodeTypeUsesModel(type)`；`web/src/features/canvas/model/field-declarations.ts:143` — `modelFieldDeclaration` 取 `optionsFrom === "modelCatalog"` 的字段。**与后端判据取自同一张声明表**，前后端不各立一份清单。
- 窄测（本次实跑通过）：`backend/modules/canvas/node/declarations_test.go:238` `TestCapabilityOfAnswersGenerationCarrier`（draw 不承载生成；text / frame / submap / convert 亦无能力）、`:269` `TestCapabilityOfFollowsModelFieldDeclaration`（判据来源锁定为「声明了模型选择字段」）、`backend/modules/canvas/node/declarationguard_test.go:276` `TestCheckRejectsGenerationCarrierWithoutMediaKind`（自洽规则 fail-closed）、`backend/modules/canvas/submission/submission_test.go:170` `TestAssembleRejectsDrawBeforeModelCheck`（draw 在能力门即拒，报 `not_submittable` 而非 `model_missing`）。
- （实现批次记录的反向对照）临时把承载门还原成旧派生 → 新测试失败且报出的正是本条描述的旧行为（`subcode = "model_missing"`，期望 `"not_submittable"`）；还原后全绿。

**违反的不变量或判据**

**（落地前登记；当前状态见状态栏）** 「一条能力轴」：`offers` 是**引用源能力**轴（能否被别的节点引用为某 Kind 的输入），`CapabilityOf` 被用作**生成提交承载**轴（能否被提交生成）。两轴共用一个派生函数，导致 draw 这类「可作为图像引用源、但本身不承载生成」的节点类型在前一道门被放行。判据与用途错配，非数量问题。

**影响面**

**（落地前登记）**

- 提交路径：draw 进入 `Assemble` 后才在 model 处被拒，用户侧拿到的是 `model_missing`（「没有选出模型」），而真实原因是该节点类型**不承载生成提交**——失败语义与根因不符，误导排查与产品提示。
- 派生口径本身：`offers` 一旦新增某类型到某 Kind，生成能力口径会**静默**跟着变（同一张表驱动两条轴）。
- 改动成本（当时的预估，已被实际落地证伪为不必要）：改 `node` 的声明面须同批重生成前端生成物——`backend/modules/canvas/node/declgen_test.go:27`（生成物路径）与 `:137`（`TestDeclarationArtifactCurrent` 逐字节陈旧检查）；前端侧对应守卫是 `web/scripts/guard.mjs:252` / `:264` 读同一生成物（规则 id `declaration-mirror` 在 `:194` / `:1638`）。**实际落地因判据取自既有声明表事实，声明面零变化，故无需重生成**（见状态栏）。

**建议处置**

**（落地前登记的两个候选口径）**

- **口径 A（拆开两条轴）**：新增独立的「生成能力」声明来源（类型级、可显式声明或由具备 `modelSetting()` 的类型派生），`offers` 回归「引用源能力」单一语义；`CapabilityOf` 改从新来源派生。需重生成 `node-declarations.json`。
- **口径 B（保留派生，修正用途）**：`CapabilityOf` 保持从 `offers` 派生不动；改 `submission` 的判据——按「该类型是否声明了生成必需设定」判断是否承载生成提交，不再跨轴复用引用源能力。改动面小，但两条轴仍共用一张表的事实不变。

**实际落地（拆轴 + 判据取自既有声明表事实）**：`offers` 回归「引用源能力」单一语义；**承载判定走声明表事实**（该类型是否声明了模型选择字段 `optionsFrom=modelCatalog`）；`CapabilityOf` 改为**先判承载、再取值**（能力名 image / video / audio 仍从该类型提供的媒体槽位 Kind 取）；新增声明表自洽规则做装配期 fail-closed。**未新建任何 kind 白名单 / 类型映射表**——口径 A「拆开两条轴」的目标达成，但判据来源不是新建的类型级声明表，故声明面零变化、生成物零重生成。

**状态**

**已结项（提交 `6af9d0668`，2026-12-23）**：本条原为【待裁定 + 待修】两态并存，现口径已定、修法已落地，两态一并解除。

**落点**：① 承载判据 = 声明表事实（`backend/modules/canvas/node/declarations.go:174` `carriesGeneration` → `:180` `declaresModelSelection`）；② `nodeCapabilityOf` 先判承载再取值（`:147-164`）；③ `offers` 回归「引用源能力」单一语义、登记未动（`:118-126`）；④ 新增声明表自洽规则、装配期 fail-closed（`backend/modules/canvas/node/declarationguard.go:85-102`）；⑤ 提交侧早期拒绝（`backend/modules/canvas/submission/submission.go:90-94`，`invalid_command` + `not_submittable`）；⑥ 前后端同一判据（后端 `node.CapabilityOf`，前端 `web/src/features/canvas/model/model-capability.ts:68` 的 `nodeTypeUsesModel`，同取 `optionsFrom=modelCatalog`）。

**导出面零变化**：`node` 与 `submission` 的全部非测试文件逐行比对 `^func [A-Z]` / `^type [A-Z]` / `^const [A-Z]`，修复前后 **IDENTICAL**（导出声明 20 项 → 20 项，无增无减；新增的两个函数 `carriesGeneration` / `declaresModelSelection` 均**未导出**）；`api/` 契约面未动。

**这是语义修复，不是导出面变更**（两者不可混写）：`node.CapabilityOf` 的**回答口径**被有意改动——由「从 `offers` 派生的媒体能力」改为「该类型承载的生成能力」。导出面（函数 / 类型 / 常量集合）零变化，`api/` 契约面零变化；变的是同一个函数**回答什么**。

**声明面未改 ⇒ 前端镜像字节稳定**：`declarations` / `offers` / `containerTypes` 三张表的字面量逐行比对，修复前后**完全一致**（合并抽取 85 行 → 85 行，无差异）；该提交**零 `web/**` 文件改动**，生成物 `web/src/features/canvas/model/generated/node-declarations.json` 的 diff 为 0 行。陈旧检查 `TestDeclarationArtifactCurrent` PASS——该用例把声明表现编出的生成物与磁盘上的生成物**逐字节比对**，故「重跑生成命令后字节一致」已被它直接证明。故本条**未触发**前端镜像重生成批次。

**原倾向未被采纳（如实记录，不抹掉）**：落地前的「倾向：口径 B」（不改 `CapabilityOf`，只改 `submission` 的判据）**未被采纳**——实际落地同时改了 `CapabilityOf` 的口径（即口径 A「拆开两条轴」的目标），但以既有声明表事实为判据来源，故不需要口径 A 设想的类型级声明表，也就不需要重生成生成物。

**风险登记（两条，低）**

1. **生成能力名仍取自该类型提供的媒体槽位 Kind**（`backend/modules/canvas/node/declarations.go:151-162`）。新增的自洽规则保证「承载生成提交的类型必须能提供媒体 Kind」（`backend/modules/canvas/node/declarationguard.go:85-102`），故能力名不会悬空；但若将来出现「生成模型与产出媒体不一致」的类型（例如某模型产出图像却对外登记 `media.video`），需**重新审视取值来源**——要么让模型与媒体登记对齐，要么把能力名改从生成侧事实派生。
2. **承载判据是「声明了模型选择字段」**（`optionsFrom=modelCatalog`）。若将来出现「能生成但无需选模型」的类型（固定模型节点），该判据**需扩展为显式类型级声明**——那属另一口径：会动声明面，须同批重生成前端镜像（`node-declarations.json`）并走前端 owner 的批次确认。

**关联提交**

- `6af9d0668` — `fix(canvas): 生成提交承载判据与引用源能力分轴（DEBT-CANVAS-AX-04）`：**本条结项的落地提交**。
- `6fd673454` — `refactor(canvas): 画布节点域 - 按能力轴拆分 node.go 为一轴一文件`：`nodeCapabilityOf` 由本提交从 `node.go` 迁入 `declarations.go`。
- `435598075` — `offers` 表与 `draw` 条目的引入提交。

---

## DEBT-CANVAS-AX-05 · 同域新边的登记真源未定（dag.txt 作用域与 canvas 平行邻接表）

**现象**

**（落地前登记的病灶）** `backend/scripts/arch/dag.txt` 是同域邻接表的登记真源，但当时登记的边只覆盖 `identity` 与 `billing` 两域、且表头自述作用域是 `internal/` code；canvas 拆分新增的同域边（`writeback → write`）**无处登记**。同时 `modules/canvas` 域内另有一份平行邻接表，与真源双份。**已结项（提交 `538cf6c85`）**：真源收敛为一份，canvas 的同域边已逐条登记，域内平行表已删除——详见状态栏。

**证据**（落地后实读核对，2026-12-23）

- `backend/scripts/arch/dag.txt:4-8` — 表头自述作用域：「the internal/ code scope … **and the invariant subpackage-root scope**」——作用域已从「`internal/` code」扩到「`internal/` 代码域 + 子包根域」。
- `backend/scripts/arch/dag.txt:10-18` — 表头写明「真源只有这一份，域内不得留副本」「`.` = 域根」「`api/` 契约包是结构规则、不在表内」。
- `backend/scripts/arch/dag.txt:29-62` — canvas 的 23 条登记边（含 `canvas writeback write`）。
- `backend/scripts/arch/dag.txt:22` / `:27` — `identity scopeauthz principal` / `billing order pricing`（原有两条边仍在）。
- `backend/modules/canvas/writeback/writeback.go:22` — 生产同域边：`"bashart/backend/modules/canvas/write"`（`writeback` → `write`），现已登记。
- `backend/modules/canvas/internal/archguard/archguard_test.go:35` — `func sharedDAG(...)`：域内守卫读**仓库级**登记表（域内不再有第二份邻接表）。
- `backend/modules/canvas/internal/archguard/archguard_test.go:37` — 登记表路径 `scripts/arch/dag.txt`；读不到即 `t.Fatalf`（**fail-closed**）。
- `backend/modules/canvas/internal/archguard/archguard_test.go:96` — `TestSameDomainEdgesAreDeclared`：同域边未登记即判红。
- `backend/modules/canvas/internal/archguard/archguard_test.go:119` — `sameDomainEdgeAllowed`：`api` 契约包按**结构规则**放行（域内任何包可 import），其余同域边逐条查登记表。
- `backend/scripts/arch/g5_observe_advisory.go:59` — observe 通道的规则 id `G5-OBS-DAG-SOURCE`（只报不拦）。
- `backend/scripts/arch/g5_observe_advisory.go:361` — 同域边未登记的判定点；`:374` 的 `observeSecondAdjacencyTables` 查第二份邻接表。
- `backend/scripts/arch/g5_subpackage_discipline.go:363` — 硬判侧的用法：`if reason == "sibling" && dag[domain+" "+from+" "+Entry(rel)]`——真源只在**兄弟边**判定处被查。
- `AGENTS.md:206` / `:210` — §4.1 的 DAG 模板（形态示例）：`允许： view→node,store  slot→node  refs→node,slot  edge→node,slot` / `禁止： … node→任何同域子包`。
- `AGENTS.md:214` — 模板自述：「本模板是形态示例，登记真源是 `backend/scripts/arch/dag.txt`」，并记明该表现登记 25 条边、**子包根→兄弟的边现已被硬判**。
- `AGENTS.md:216` — §4.1 的模板对齐条已标【已落地】：canvas 的实际同域边已逐条登记进真源（`writeback→write` 已登记）。
- **实测**：`cd backend && go test -count=1 ./modules/canvas/internal/archguard/...` 通过；域内守卫读的是仓库级登记表，登记表缺失即 fail-closed 判红。

**违反的不变量或判据**（以下三节记录**落地前**的病灶、影响面与候选口径，保留作历史；当前状态见状态栏）

「声明单一真源」：同域邻接表有两份（`dag.txt` 与 canvas 域内 `importWhitelist`），真源与实际生效的那份不是同一份。子包根→兄弟的边既不在真源里、也不被硬判覆盖——当时 `AGENTS.md` §4.1 的模板自述「子包根→兄弟的边尚未被硬判」，即新边的合规性**无任何机械判据**（该自述已随 `538cf6c85` 订正，见状态栏）。

**影响面**

- 本轮新增的 `writeback → write` 是一条**生产**边（此前只有测试文件引用）。它当时既不在 `dag.txt`、也不在 `AGENTS.md:206` 的模板允许集里；§4.1 当时把它记为「只出现在测试文件」——该描述已被本轮改动**证伪**（生产代码 `backend/modules/canvas/writeback/writeback.go:22` 现在就 import 它），需要随本条一并订正。
- canvas 域内 `importWhitelist` 是当前**实际生效**的邻接约束（域内 archguard 逐条比对），`dag.txt` 反而覆盖不到它——两份表的覆盖面相反。
- 若 DEBT-CANVAS-AX-02 / 03 拍板后需要新增同域边，本条未决前无法确定该登记到哪。

**建议处置**

三个候选口径（与既有 D-TIGHT-05 / T2 的登记口径是同一问题，本条提供 canvas 侧的具体落点）：

- **口径 A（扩真源作用域 + 收编平行表）**：`dag.txt` 表头作用域从 `internal/` 扩到「子包根→兄弟边」，canvas 域内 `importWhitelist` 删除或改为读真源。
- **口径 B（只收编平行表，先不动真源作用域）**：`dag.txt` 增列 canvas 的子包根→兄弟边（含本轮新增的 `writeback → write`），canvas 域内 `importWhitelist` 删除或改为读真源；`AGENTS.md:206` 模板补上这些边。
- **口径 C（维持双份，只补 observe）**：保留两份表，把 canvas 边补进 `dag.txt` 但不删除域内表，依赖 observe 通道持续暴露漂移。

**状态**

**已结项（提交 `538cf6c85`）**：采用**口径 B**——`backend/scripts/arch/dag.txt` 增列 canvas 子包根→兄弟边（含 `writeback → write`），canvas 域内平行邻接表**整块删除**、域内守卫改为读真源；`AGENTS.md §4.1` 的模板已指明登记真源（该模板是形态示例，不是登记真源）。

**台账原倾向（「口径 B 只扩真源的**内容**不扩其作用域」）已被实测证伪不可行**——如实记录，不抹掉：observe 通道只查 `dag.txt`，`writeback → write` 这条命中要消失**必须**在 `dag.txt` 登记。实际采用的是口径 B 中「增列 canvas 子包根→兄弟边」这一半，同时作用域从「`internal/` code」扩到「`internal/` 代码域 + 子包根域」（`backend/scripts/arch/dag.txt:4-8`）。

**落点**：① 唯一真源 = `backend/scripts/arch/dag.txt`（canvas 23 条 + `identity` / `billing` 各 1 条，共 25 条，`backend/scripts/arch/dag.txt:29-62`）；② 表头写明「真源只有这一份，域内不得留副本」「`.` = 域根」「`api/` 契约包是结构规则、不在表内」（`backend/scripts/arch/dag.txt:10-18`）；③ canvas 域内 Go 侧 `importWhitelist` 整块删除，域内守卫从仓库级登记表读取、**缺失即 fail-closed 判红**、坏行也判红（`backend/modules/canvas/internal/archguard/archguard_test.go:35` 的 `sharedDAG`、`:37` 定位登记表、`:96` 的 `TestSameDomainEdgesAreDeclared`）；④ **一个表三个消费者**：仓库级 G5 硬判（`backend/scripts/arch/g5_subpackage_discipline.go:363`）、仓库级 observe 通道（`backend/scripts/arch/g5_observe_advisory.go:361`）、canvas 域内守卫。

**一处语义收紧（如实登记）**：旧白名单预授权但**未被使用**的 `read → node` 不再预授权（`read` 实际只依赖 `api` 与 `view`），未登记的同域 import 依旧判红。

**新增待登记的事实·代价（如实写）**：canvas 域内守卫现在依赖仓库级数据文件 `scripts/arch/dag.txt`——整目录单独外协时须把登记表一并带走，否则守卫 fail-closed 判红。这是「只有一份真源」的必然代价（另一条路就是留两份表＝本轮要修的违规）。

**关联提交**

- `538cf6c85` — `refactor(arch): 画布 - 同域邻接登记真源收敛到 dag.txt，域内第二份邻接表删除`：**本条结项的落地提交**。
- `22c0cd2c9` — `refactor(canvas): 画布 - 运行域产出追加语义归位写核与字段键提为声明常量`：新增 `writeback → write` 生产同域边。
- `186e139fbb` — canvas 域内 `importWhitelist` 平行邻接表的引入提交（已随 `538cf6c85` 删除）。

---

## 附：本文与既有台账的关系

- 本表**不重复**既有结论。`D-CANVAS-*`（节点类型批次）、`D-TIGHT-*`（子包纪律收紧）、`DEBT-PROTO-*`（协议）、`W-07`/`W-08`（外部能力接线）仍在各自原台账。
- DEBT-CANVAS-AX-05 与 `D-TIGHT-05`（`docs/design/gen2/subpackage-discipline-tightening-2026-12-22.md:226`）、`AGENTS.md:216` 是**同一议题的不同侧面**：D-TIGHT-05 记「双份邻接表」，本条记「本轮新增生产边无处登记」这一具体落点——两者**已同批结项**（提交 `538cf6c85`）。
- DEBT-CANVAS-AX-02 已裁定并落地（词表真源归 `node`，新增同域边 `slot → node`，已登记）；DEBT-CANVAS-AX-03 已结项（@mention 属引用归一轴，不作为独立能力轴；落地为 `refs` **包内文件级拆分**，**未**新建独立子包——提交 `a7d39686f`；导出面零变化、同域边无变化）。两者与 AX-05 同属「登记真源与边集合」的同一批收口。
- **跨域未决项不在本台账**：本台账范围声明见本文第 4 行（只收 canvas 跨子包轴散居分析挖出的条目），故 drama / 前端 / admin / stores 等跨域未决项另立唯一清单载体 `docs/design/gen2/open-decisions-2026-12-23.md`（编号 `OD-2026-12-23-01` ~ `OD-2026-12-23-12`，每条含现象与证据、候选口径、倾向、阻塞批次、结项条件、关联提交）。两本的分工：本文 = canvas 域内已定位缺陷；该文件 = 本轮跨域口径未决项。
- **管理员面债务不进本台账（2026-12-24 确认）**：`DEBT-ADMIN-*` 条目（审计词表 / 投影往返 / 接线 / 声明三件套 / 限额 / sweep / 活动台账 / 引用计数等）统一登记在 `docs/design/gen2/admin-rulings-2026-12-24.md` §7 债务表；本台账范围仅限 canvas 跨子包轴，不为 admin 面开条目。
