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

**待裁定 + 待修**。退出条件涉及 canvas 域契约面与前端生成物，需**域负责人**拍板后再开工。

**关联提交**

- `22c0cd2c9` — 分析与注释（`refactor(canvas): 画布 - 运行域产出追加语义归位写核与字段键提为声明常量`）。
- `6fd673454` — node 一轴一文件拆分背景（`refactor(canvas): 画布节点域 - 按能力轴拆分 node.go 为一轴一文件`）。

---

## DEBT-CANVAS-AX-02 · 槽位 Kind 词表两份（node 与 slot 各持一份）

**现象**

`node` 的参考/关联约束轴与 `slot` 的槽位值模型各持一份**内容相同**的槽位 Kind 词表，两份互不派生、互不引用。

**证据**（逐条实读核对）

- `backend/modules/canvas/node/reference.go:23` — `var slotKinds = map[string]struct{}{`，取值 `media.image` / `media.video` / `media.audio` / `character` / `text`。
- `backend/modules/canvas/slot/slot.go:33` — `var slotKinds = map[string]struct{}{`，取值逐项相同。
- `backend/modules/canvas/node/reference.go:96` — node 侧消费点：`if _, ok := slotKinds[kind]; !ok`（校验 `RefSpec.Accept` 的取值合法性）。
- `backend/modules/canvas/slot/slot.go:111` — slot 侧消费点：`if _, ok := slotKinds[kind]; !ok`（校验运行时槽位对象的 `kind`）。
- `backend/modules/canvas/node/reference.go:6` — node 侧自述这三张表是「取值词表」；`backend/modules/canvas/node/vocabulary.go:6` 进一步声明「任何一层另写一份枚举，就是第二份词表」。
- `backend/modules/canvas/slot/slot.go:57` — slot 侧 `Kind` 字段注释同样把取值列全。
- `docs/design/gen2/declaration-ledger.md:31` — 台账已把「槽位 kind 等静态枚举」判为**已收敛**（唯一真源 = 节点声明表，随声明进生成物）。但那条收敛只覆盖**前端侧**，后端 `node`/`slot` 两份 Go 词表未被该行覆盖，也无守卫比对二者。

**违反的不变量或判据**

「声明单一真源」：`docs/design/gen2/declaration-ledger.md:53` 判据原文——「同一串 key / 枚举在仓库里出现两次 → 第二份清单」。后端两份 Go 词表是同一串取值的两次书写，且两份各自被真实校验逻辑消费（`:96` 与 `:111`），意味着**任何一侧增删取值，另一侧不会同步**，且两侧同时生效——取值集在运行期可能分裂成两套。

**影响面**

- 新增一种槽位 Kind 时，若只改一侧：声明侧接受而解析侧拒绝（或反之），表现为「前端能存、后端拒写」这类只在具体 Kind 上暴露的漂移。
- 两侧都是**校验入口**：一侧放过、另一侧拦下，错误分类与子码会因命中哪一侧而不同，排查成本高于普通清单漂移。
- 影响面限于 canvas 域内槽位 Kind 取值；当前两侧取值集合一致，**尚未**产生运行期分裂。

**建议处置**

先定真源归属，再谈收敛方向——这本身是待裁定项（见状态栏）。两种候选口径各自有代价：

- **口径 A（node 为真源，slot 反向引用）**：`slot` 依赖 `node`，与 canvas 域内既有边方向一致（`slot` 当前只依赖 `api`，见 `backend/modules/canvas/internal/archguard/archguard_test.go:33`），但会让纯值包 `slot` 依赖声明包 `node`，与 `slot` 当前「零 IO、纯值 + 纯函数」的定位有张力。
- **口径 B（node 反向依赖 slot）**：`node` 依赖纯值包 `slot`，方向上更符合「声明包不承载值模型」，但会新增一条同域边（见 DEBT-CANVAS-AX-05 的登记口径问题），且与 `backend/modules/canvas/internal/archguard/archguard_test.go:32` 中 `node` 当前只依赖 `api` 的形状不一致。

**状态**

**待裁定**。需**域负责人**拍板真源归属（口径 A / B，或第三口径如「下沉为 canvas 域共享值词汇包」）。倾向：口径 B（真源放纯值包 `slot`，`node` 引用它）——理由是 `slot` 已是槽位值模型的唯一 owner，且 `node` 的 `RefSpec.Accept` 语义上只是「引用了 slot 的取值域」，方向更符合「声明包不承载值模型」。**倾向不是裁决**；且本条与 DEBT-CANVAS-AX-05 强耦合（若选 B 需先登记新增同域边），两者的拍板顺序需一并确认。

**关联提交**

- `6fd673454` — node 一轴一文件拆分：`node` 侧的 `slotKinds` 由本提交从 `node.go` 迁入 `reference.go`。
- `435598075` — `slot` 侧词表的引入提交。

---

## DEBT-CANVAS-AX-03 · @mention 解析器归属散居（住在 refs，实为提示词解析轴）

**现象**

`@mention` 解析器住在 `refs` 包，但该解析器的语义属「提示词解析」轴，不是 `refs` 包的「引用生命周期」轴。

**证据**（逐条实读核对）

- `backend/modules/canvas/refs/refs.go:150` — `func ParseMentions(text string, slots map[string]slot.Slot) ([]Mention, error)`：纯文本 → 槽位命中的解析，输入是提示词正文。
- `backend/modules/canvas/refs/refs.go:207` — `func ValidateMentions(text string, slots map[string]slot.Slot) error`：同一解析器的校验入口。
- `backend/modules/canvas/refs/refs.go:214` — `func SlotsFromRaw(raw json.RawMessage) (map[string]slot.Slot, error)`：给 write 核用的薄封装（把 references 字段原值解析成槽位表）。
- `backend/modules/canvas/refs/refs.go:1` — `refs` 包自述：「画布引用归一的唯一模块：槽位 / @ 别名引用 / 资产 → ref1..N」——包的自有轴是**引用归一**。
- `backend/modules/canvas/refs/refs.go:421` — 引用归一路径（`expandPrompt`）内部调用 `ParseMentions(rawText, slots)`：解析器被**引用生命周期**复用。
- `backend/modules/canvas/write/write.go:468` / `:476` — 写核 2.6 段（`backend/modules/canvas/write/write.go:456` 注释为「提示词 @ 别名引用校验」）调用 `refs.SlotsFromRaw` / `refs.ValidateMentions`：**写核为提示词校验依赖了引用归一包**。
- `backend/modules/canvas/node/field.go:63` — 声明面的口径：「Mentions 标记提示词字段：写入与提交装配时按 @ 解析器校验 / 展开别名引用」——解析器的宿主字段域是**提示词**。
- `docs/design/gen2/canvas-reference-constraint-module-2026-12-17.md:269` — 2026-12-17 已裁决「选 A，独立解析器」，并明确「解析器独立（放 `refs` 或专门 `mention` 纯函数/子包）」——**当时就留了「或专门子包」这条未选的口径**，本题是它的延续。

**违反的不变量或判据**

「一条能力轴」（`AGENTS.md` §2.1 判据总则）：`refs` 包当前同时承载两条轴——引用生命周期归一（`Resolve` / `resolveSlot` / `nodeCurrentMedia`）与提示词文本解析（`ParseMentions` / `ValidateMentions`）。后者的输入是提示词正文与槽位别名，输出是命中区间，与「引用」这一不变量无关。

**影响面**

- 写核的提示词校验（`backend/modules/canvas/write/write.go:476`）经由引用归一包抵达，提示词校验的失败语义（`invalid_command` + `mention_unresolved`）与引用图不变量的失败语义（`conflict` + `stale_binding` / `invalid_reference`）在同一包内交织。
- 拆出独立子包会新增一条同域边（`write` → 新包），与 DEBT-CANVAS-AX-05 的登记口径问题耦合。
- 若维持现状，则 `refs` 包的「唯一模块」自述需要修正（它已不只是引用归一）。

**建议处置**

两个候选口径：

- **口径 A（维持现状，只修正自述）**：`refs` 包自述改为「引用归一 + 提示词 @ 解析」，并在包内按轴分文件（`refs` 域内允许一轴一文件）。代价最小，但「一条能力轴」判据上仍是一个包两条轴。
- **口径 B（拆出独立 mention 纯函数子包）**：解析器独立成包，`refs` 只留引用归一，`write` 与 `refs` 各自依赖该包。代价是新增同域边与一次装配面改动；收益是解析轴有独立 owner、可独立测试。

**状态**

**待裁定**。需**域负责人**拍板归属（口径 A / B）。倾向：口径 B——理由是 2026-12-17 裁决原文（`docs/design/gen2/canvas-reference-constraint-module-2026-12-17.md:269`）已把「或专门 `mention` 纯函数/子包」列为未选口径，且「一条能力轴」判据要求这条轴有独立 owner。**倾向不是裁决**；且本条若选 B，需与 DEBT-CANVAS-AX-05 一并确认新增同域边的登记。

**关联提交**

- `4290ad191` — `feat(canvas): 画布后端主干与订阅/提交/回写链路（阶段1+2）`：`ParseMentions` / `ValidateMentions` / `SlotsFromRaw` 的引入提交。

---

## DEBT-CANVAS-AX-04 · nodeCapabilityOf 判据语义与用途错配（draw 被判为可承载生成提交）

**现象**

`node` 的 `nodeCapabilityOf` 从 `offers` 派生生成能力，于是 `CapabilityOf("draw") == "image"`。`submission` 用它判断「是否承载生成提交」，draw 通过该判断，之后才以 `model_missing` 被挡——判据语义（能否作为引用源提供 media.image）与用途（是否承载生成提交）不是同一条轴。

**证据**（逐条实读核对）

- `backend/modules/canvas/node/declarations.go:115` — `var offers = map[string]string{`：`offers` 的语义是「节点类型 → 它**作为引用源**能提供的槽位 Kind」（`backend/modules/canvas/node/declarations.go:113` 注释原文）。
- `backend/modules/canvas/node/declarations.go:117` — `"draw": "media.image"`：draw 作为引用源可提供 media.image（笔迹可被引用为图像）。
- `backend/modules/canvas/node/declarations.go:131` — `func nodeCapabilityOf(nodeType string) (string, bool)`：函数自述「返回节点类型对应的生成能力（image / video / audio），**从 offers 声明派生**（media.image → image）」。
- `backend/modules/canvas/node/declarations.go:137` — `case offered == "media.image":` / `:138` `return "image", true`：draw 因此被判为具备 image 生成能力。
- `backend/modules/canvas/node/node.go:46` — 对外门面：`func CapabilityOf(nodeType string) (string, bool) { return nodeCapabilityOf(nodeType) }`。
- `backend/modules/canvas/submission/submission.go:86` — 用途点：`capability, ok := node.CapabilityOf(target.Type)`，命中失败才回「不承载生成提交」（`backend/modules/canvas/submission/submission.go:89`，`SubcodeNotSubmittable`）。draw 命中成功。
- `backend/modules/canvas/submission/submission.go:103` / `:105` — draw 实际被挡在更后面：`model` 为空 → `SubcodeModelMissing`。
- `backend/modules/canvas/node/declarations.go:26` — draw 的字段声明只有 `drawing`（`contentOpaqueField`）与 `references`（`referencesField`）加结构字段，**无 `modelSetting()`**（对比 image/video/audio 各自带 `modelSetting()`，`backend/modules/canvas/node/declarations.go:47` 等）。
- `backend/modules/canvas/node/declarations_test.go:234` / `:239` — 既有单测把「`draw` → `image`」**固定**为期望值：`TestCapabilityOfDerivesFromOffers` 的用例表含 `"draw": "image"`。即当前口径是被测试锁定的既有行为，不是偶然。

**违反的不变量或判据**

「一条能力轴」：`offers` 是**引用源能力**轴（能否被别的节点引用为某 Kind 的输入），`CapabilityOf` 被用作**生成提交承载**轴（能否被提交生成）。两轴共用一个派生函数，导致 draw 这类「可作为图像引用源、但本身不承载生成」的节点类型在前一道门被放行。判据与用途错配，非数量问题。

**影响面**

- 提交路径：draw 进入 `Assemble` 后才在 model 处被拒，用户侧拿到的是 `model_missing`（「没有选出模型」），而真实原因是该节点类型**不承载生成提交**——失败语义与根因不符，误导排查与产品提示。
- 派生口径本身：`offers` 一旦新增某类型到某 Kind，生成能力口径会**静默**跟着变（同一张表驱动两条轴）。
- 改动成本：改 `node` 的声明面必须同批重生成前端生成物——`backend/modules/canvas/node/declgen_test.go:27`（生成物路径）与 `:137`（`TestDeclarationArtifactCurrent` 逐字节陈旧检查）；前端侧对应守卫是 `web/scripts/guard.mjs:243` / `:255` 读同一生成物。故本条**不能与其它改动混做**。

**建议处置**

先拍板「生成能力是否该从 `offers` 派生」，再定实现：

- **口径 A（拆开两条轴）**：新增独立的「生成能力」声明来源（类型级、可显式声明或由具备 `modelSetting()` 的类型派生），`offers` 回归「引用源能力」单一语义；`CapabilityOf` 改从新来源派生。需重生成 `node-declarations.json`。
- **口径 B（保留派生，修正用途）**：`CapabilityOf` 保持从 `offers` 派生不动；改 `submission` 的判据——按「该类型是否声明了生成必需设定」判断是否承载生成提交，不再跨轴复用引用源能力。改动面小，但两条轴仍共用一张表的事实不变。

**状态**

**待裁定**。需**域负责人**拍板口径（A / B）；若选 A，还需**前端 owner**确认生成物重生成批次。**必须独立立项**：改 `node` 声明面要重生成 `node-declarations.json`，不能与其它改动混做。倾向：口径 B——理由是它不动声明面（免去生成物重生成与前端联动的独立批次），且把「是否承载生成提交」这一用途交回**提交域自己**的字段事实判定，而不是跨轴复用引用源能力。**倾向不是裁决**。

**关联提交**

- `6fd673454` — `refactor(canvas): 画布节点域 - 按能力轴拆分 node.go 为一轴一文件`：`nodeCapabilityOf` 由本提交从 `node.go` 迁入 `declarations.go`。
- `435598075` — `offers` 表与 `draw` 条目的引入提交。

---

## DEBT-CANVAS-AX-05 · 同域新边的登记真源未定（dag.txt 作用域与 canvas 平行邻接表）

**现象**

`backend/scripts/arch/dag.txt` 是同域邻接表的登记真源，但它当前登记的边只覆盖 `identity` 与 `billing` 两域、且表头自述作用域是 `internal/` code；本轮 canvas 拆分新增的同域边（`writeback → write`）**无处登记**。同时 `modules/canvas` 域内另有一份平行邻接表，与真源双份。

**证据**（逐条实读核对）

- `backend/scripts/arch/dag.txt:1` — 表头自述作用域：「Same-domain facade edges declared for **internal/** code (guard G5)」。
- `backend/scripts/arch/dag.txt:8` / `:13` — 全表登记的边：`identity scopeauthz principal` / `billing order pricing`，无任何 `canvas` 域的边。
- `backend/modules/canvas/writeback/writeback.go:22` — 本轮新增的生产同域边：`"bashart/backend/modules/canvas/write"`（`writeback` → `write`）。该边由本轮拆分引入（`writeback` 的追加语义归位写核）。
- `backend/modules/canvas/internal/archguard/archguard_test.go:29` — canvas 域内的**平行邻接表** `importWhitelist`，与 `dag.txt` 双份；其 `:51` 行已登记 `"writeback": {"api": true, "node": true, "write": true}`（即 canvas 域内已接受这条边）。
- `backend/scripts/arch/g5_observe_advisory.go:59` — observe 通道的规则 id `G5-OBS-DAG-SOURCE`（只报不拦）。
- `backend/scripts/arch/g5_observe_advisory.go:328` — 同域边未登记的判定点。
- `backend/scripts/arch/g5_observe_advisory.go:374` — 第二份邻接表的判定点 `observeSecondAdjacencyTables`。
- `backend/scripts/arch/g5_subpackage_discipline.go:363` — 硬判侧的用法：`if reason == "sibling" && dag[domain+" "+from+" "+Entry(rel)]`——真源只在**兄弟边**判定处被查。
- `AGENTS.md:206` / `:210` — §4.1 的 DAG 模板：`允许： view→node,store  slot→node  refs→node,slot  edge→node,slot` / `禁止： view→write/submission/read  submission→write  node→任何同域子包`。模板**不含** `writeback→write`。
- `AGENTS.md:214` — 模板自述：「本模板是形态示例，登记真源是 `backend/scripts/arch/dag.txt`。该文件当前只登记 2 条边……**子包根→兄弟的边尚未被硬判**。」
- `AGENTS.md:216` — 已有【待裁定】：「§4.1 模板与实际 DAG 的对齐」，并点名「`writeback→write` / `subscribe→write`（这两条目前**只出现在测试文件**：`backend/modules/canvas/writeback/writeback_test.go:13`、`backend/modules/canvas/subscribe/subscribe_test.go:14`）」。
- `docs/design/gen2/subpackage-discipline-tightening-2026-12-22.md:227` — D-TIGHT-05 已把「同域邻接表双份」登记为【待裁定】。
- **实测**：`cd backend && go run ./scripts/arch --scope modules/canvas` 输出中，`G5-OBS-DAG-SOURCE` 对 `modules/canvas/writeback/writeback.go -> modules/canvas/write` 报「not declared in scripts/arch/dag.txt」，并对 `modules/canvas/internal/archguard/archguard_test.go` 报「`importWhitelist` is a second same-domain adjacency table」。

**违反的不变量或判据**

「声明单一真源」：同域邻接表有两份（`dag.txt` 与 canvas 域内 `importWhitelist`），真源与实际生效的那份不是同一份。子包根→兄弟的边既不在真源里、也不被硬判覆盖——`AGENTS.md:214` 自述「子包根→兄弟的边尚未被硬判」，即新边的合规性当前**无任何机械判据**。

**影响面**

- 本轮新增的 `writeback → write` 是一条**生产**边（此前只有测试文件引用）。它当前既不在 `dag.txt`、也不在 `AGENTS.md:206` 的模板允许集里；`AGENTS.md:216` 把它记为「只出现在测试文件」——该描述已被本轮改动**证伪**（生产代码 `backend/modules/canvas/writeback/writeback.go:22` 现在就 import 它），需要随本条一并订正。
- canvas 域内 `importWhitelist` 是当前**实际生效**的邻接约束（域内 archguard 逐条比对），`dag.txt` 反而覆盖不到它——两份表的覆盖面相反。
- 若 DEBT-CANVAS-AX-02 / 03 拍板后需要新增同域边，本条未决前无法确定该登记到哪。

**建议处置**

三个候选口径（与既有 D-TIGHT-05 / T2 的登记口径是同一问题，本条提供 canvas 侧的具体落点）：

- **口径 A（扩真源作用域 + 收编平行表）**：`dag.txt` 表头作用域从 `internal/` 扩到「子包根→兄弟边」，canvas 域内 `importWhitelist` 删除或改为读真源。
- **口径 B（只收编平行表，先不动真源作用域）**：`dag.txt` 增列 canvas 的子包根→兄弟边（含本轮新增的 `writeback → write`），canvas 域内 `importWhitelist` 删除或改为读真源；`AGENTS.md:206` 模板补上这些边。
- **口径 C（维持双份，只补 observe）**：保留两份表，把 canvas 边补进 `dag.txt` 但不删除域内表，依赖 observe 通道持续暴露漂移。

**状态**

**待裁定**。需**域负责人**拍板登记口径（A / B / C），并与既有 D-TIGHT-05 / `AGENTS.md:216` 的待裁决定案一并落定。倾向：口径 B——理由是 `dag.txt` 已被定为唯一真源（`AGENTS.md:214`），且 D-TIGHT-05 的目标形态已是「同域邻接表唯一真源是 `backend/scripts/arch/dag.txt`；包内不得另建等价邻接表」；口径 B 只扩真源的**内容**不扩其作用域，风险小于口径 A。**倾向不是裁决**。

**关联提交**

- `22c0cd2c9` — `refactor(canvas): 画布 - 运行域产出追加语义归位写核与字段键提为声明常量`：新增 `writeback → write` 生产同域边。
- `186e139fbb` — canvas 域内 `importWhitelist` 平行邻接表的引入提交。

---

## 附：本文与既有台账的关系

- 本表**不重复**既有结论。`D-CANVAS-*`（节点类型批次）、`D-TIGHT-*`（子包纪律收紧）、`DEBT-PROTO-*`（协议）、`W-07`/`W-08`（外部能力接线）仍在各自原台账。
- DEBT-CANVAS-AX-05 与 `D-TIGHT-05`（`docs/design/gen2/subpackage-discipline-tightening-2026-12-22.md:227`）、`AGENTS.md:216` 是**同一议题的不同侧面**：D-TIGHT-05 记「双份邻接表」，本条记「本轮新增生产边无处登记」这一具体落点。两者应同批拍板。
- DEBT-CANVAS-AX-02 / 03 的裁定结果会**直接改变**同域边集合，故其拍板顺序建议排在 DEBT-CANVAS-AX-05 之前（或与之同批）。
