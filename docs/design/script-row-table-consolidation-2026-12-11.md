# 行表节点收敛：script 成为唯一行表，batch-table 退役（2026-12-11）

> 状态：设计定稿，待施工。用户裁决已落：两者不映射到 submap，submap 与 script 并存各管各的。
> 前置判据：`docs/design/audit/11-storyboard-submap-equivalence.md`（在 `shortplay-clean-root` 分支，当前 HEAD 读不到，见 §9 P0）。

## 0. 一句话

`batch-table` 退役；`script` 保留为唯一行表节点，行 = 分类参考槽位 + 图片/视频两段提示词，
一行可同时产出一图一视频。连线不再是数据模型，行槽位是字段，边只是字段的渲染投影。

## 1. 目标与判据

### 1.1 用户裁决（原文要点）

1. `script` 不需要那么多固定语义列；shortplay 侧的分镜列是简化的。
2. `batch-table` 的「加列」等操作应废弃；它应成为一种标准格式的 script 节点：参考 asset 统一 + 一段 prompt，每行可自行管理参考 asset。
3. 参考素材除图片外还有参考音频、参考视频；**不同类别的槽位独立计算水位**。
4. 一镜出图和视频可以一行完成，行内同时有图片 prompt 和视频 prompt 字段。
5. `batch-table` 可选生图或生视频（表级），可考虑直接退役——它节约的是人的聚合操作时间，一行干的是一次 image/video 节点 generation 的活。
6. **连线校验已过时**：产品形态是字段驱动，边只是前端可渲染的一种投影，连线是投影反推的字段设置操作。
7. submap 与 script **两者并存，各管各的**。

### 1.2 判据

- 生产代码中 `batch-table` / `batchTable` 零命中。
- 行表不再拥有独立行状态机：状态从产出节点派生。
- 行表不再拥有行级连线句柄：槽位是字段，边由 `relation.Project` 投影。
- 各 baseline 只降不增。

## 2. 现状量化（侦察实测）

| 侧 | 规模 | 说明 |
| --- | --- | --- |
| 前端 batch-table 专属文件 | 13 文件 ≈ 2,251 行 | 全部 100% 专属 |
| 前端 script/storyboard 专属文件 | 15 文件 ≈ 2,788 行 | 全部 100% 专属 |
| 前端跨切面专属分支 | ≈ 1,000 行 | `project.tsx` ~120 / `use-canvas-connection-controller.ts` ~80 / `canvas-project-domain.ts` ~90 / `types/canvas.ts` ~250 |
| 前端共用编排 | 398 行 | `use-canvas-generation-batches.ts` 380 + `canvas-generation-batch.ts` 18 |
| 后端专属命名文件 | 53 文件 ≈ 8,437 行 | 见 §2.2 |

专属 : 通用 ≈ 15 : 1。

### 2.1 五处同构重复（不是产品差异，是各写一遍）

1. 虚拟滚动两套：`canvas-batch-window.ts`（阈值 20 / overscan 3）vs `canvas-storyboard-layout.ts` + `StoryboardWindowedRows`。
2. 输出节点布局公式四处：`canvas-batch-table-state.ts:53`、`use-canvas-storyboard.ts:121/230/403/479`。
3. 行状态文案两套：`canvas-batch-table-node.tsx:655` vs `canvas-script-node-parts.tsx`。
4. 渲染分派两层各写一次：`canvas-node-content.tsx:66-67` + `project.tsx:2660/2693` + `shared.tsx:263-264`。
5. 节点外壳三处开洞：`canvas-node.tsx:186`（最小高）/ `:352`（overflow-visible）/ `:484,487`（不渲染通用把手）。

### 2.2 后端关键面

| 面 | 规模 | 处置 |
| --- | --- | --- |
| `agentadapter/storyboard/**` | 13 文件 ≈ 2,400 | 收窄 |
| `agentadapter/runops/storyboard_*` | 9 文件 ≈ 1,000 | 收窄 |
| `agentadapter/mediaflow/storyboard_*` | 8 文件 ≈ 700 | 收窄 |
| `canvasruntime/canvas_batch_table.go` | 471 | 删 |
| `canvasruntime/canvas_table_state.go` | 439 | 删 |
| `commands/batch_document.go` | 358 | 改写为落 script 行 |
| `commands/storyboard_split*.go` | ≈ 670 | 保留（真实功能） |
| `application/storyboard.go` | 304 | 保留（计费边界） |
| `production/storyboard_import.go` | 280 | 改写为落 script 行 |
| `task/canvasbinding/**` | 446 | 整包删 |

### 2.3 已通用、无需重建的能力

- 批次调度：`use-canvas-generation-batches.ts`（enqueue/reconcile/retry/stop 全在一个 hook）。
- 导入导出：`canvas-export.ts` / `canvas-import-normalize.ts` / `canvas-import-media-remap.ts` / `canvas-submap-export.ts` 对两节点**零分支**——存储层不依赖节点类型。
- store 层：`stores/canvas/*` 六文件对两节点**零命中**。
- 生成链路：`generation` / `protocol` / `outbound` / `taskadapters/canvas` 对两节点**零命中**；服务端从无「一行一任务」扇出编排。
- 数据库：无专属表、无行级表、无节点类型列；行级路由以不透明 JSON 存 `CanvasTaskBinding.ConsumerJSON`。

## 3. 核心裁决：字段是真源，边是投影

`backend/internal/canvas/relation/projection.go:1-4` 包注释即现行裁决：

> Package relation is the single field-to-edge projection rule. It reads only node fields;
> persisted connections are a rendering cache and never a second source of truth.

`Project()`（`:48`）只读 `metadata.referenceNodeIds` / `videoStartFrameNodeId` / `videoEndFrameNodeId` / `referenceTextNodeIds`，
投影出确定性 ID 的边（`conn:r1:<to>:<from>`、`conn:frame:<field>:<to>:<from>`）。

`native_connections.go:126` 的 `row[field] = op.ToNodeID` 说明 `connect_nodes` 的实质就是**写字段**；
前端 `canvas-reference-fields.ts:203` 的 `projectReferenceConnections` 用 FNV-1a 从边键算确定性 ID，多端收敛不产生重复边。

`read_set.go:434-436` 明确写出该退役的东西：

> 行只有一类来源：节点字段投影。端点 + 产出它的字段就是一条事实，同一对端点换字段是不同事实。
> **带 handle 的结构边没有字段归属，随 Q-07 一起退役**；这里不扫描文档里的任何存量边。

### 3.1 现存矛盾：行句柄正是「没有字段归属的结构边」

`native_connections.go:8-60` 的 `nativeConnectionRow` 至今支持 4 种 relation 并写进文档 `connections` 数组：

| relation | 映射 | 问题 |
| --- | --- | --- |
| `batch-output` | `batchTable.rows[].outputNodeId` | 行表专属 |
| `storyboard-output` | `storyboard.rows[].imageNodeId` / `videoNodeId` | 行表专属 |
| `storyboard-asset-reference` | 反查唯一关联输出 | 行表专属 |
| `batch-input` | 只写边，不写字段 | 无字段归属 |

另有 `batch-text:` 前缀特判分支（`applyNativeBatchTextEdge` 直接改 `doc["connections"]`）。

### 3.2 结论：0 套句柄

```
槽位 = 字段        slots.image[2] = "image-7"
连线 = 投影        relation.Project() 从该字段渲染出一条边
拖线 = 写字段      拖到第 3 个图槽 → 写 slots.image[2]
```

`row:<id>` / `storyboard:context` / `batch-reference:<col>` / `batch-text:<col>` / `batch-cell:<id>` **全部删除**，一个不留。
`nativeConnectionRow` 整个函数删除；新模型没有行级 relation，只有字段路径。

校验位置随之从「连线校验」移到「字段写入校验」：写 `slots.image[2] = nodeId` 时校验来源 kind 与 caps。
`maxInputCount`（按 `fromNodeId` 去重总数）语义作废——`canvas-connection-policy.ts:70-90` 的 `connectionInputSummary`
已按 kind 累加 `imageCount/videoCount/audioCount/characterCount`，提升为字段写入校验即可。

## 4. 目标数据模型

```ts
type ScriptTable = {
  mode: "image" | "video" | "shot";   // 表级：只生图 / 只生视频 / 一镜出图+视频
  caps: { image: number; audio: number; video: number };  // 用户想要的槽位数
  rows: ScriptRow[];
  concurrency: number;
  visibleColumns: string[];            // 纯 UI 开关
  nextRowSeq: number;                  // 下一个自动分配的行序号，单调递增、删行不回退
};

type ScriptRow = {
  id: string;                          // row-N：行身份 = 幂等键
  slots: {                             // 字段即真源，无句柄
    image: (string | null)[];          // 长度 = caps.image
    audio: (string | null)[];          // 长度 = caps.audio
    video: (string | null)[];          // 长度 = caps.video
  };
  imagePrompt?: string;                // mode = image | shot
  videoPrompt?: string;                // mode = video | shot
  dialogue?: string;                   // mode = video | shot（台词/旁白）
  note?: string;                       // mode = video | shot（备注，不参与生成）
  durationSeconds?: number;            // mode = video | shot
  imageOutputNodeId?: string;          // 真实 image 节点
  videoOutputNodeId?: string;          // 真实 video 节点
  startFrameSlot?: number;             // 仅 video 模式：哪个 image 槽位当首帧
};
```

槽位按 kind 分组而非扁平数组，因为「按类独立水位」会传染到四处：槽位编号（`图片1/2/3` 与 `音频1` 是两套序号）、
字段写入校验、缩略图渲染形态（音频需播放器、视频需时长角标）、输入签名计算。

两条派生规则：

- **行 id 不复用**。`nextRowSeq` 是表级单调计数器，删行不回退；显式传 id（导入、恢复、迁移）不消耗计数器，
  唯一性由调用方负责。早期实现用「扫描现有行取最大序号 +1」，删掉末行后再加行会复用同一个 id——
  而 id 是幂等键（产出节点按它索引、旧任务可能迟到回写），复用会让两行共享同一个键。
- **切 mode 重置可见列**，不与旧勾选取交集。取交集只会剩下行号/参考素材/状态这类各模式共有的列，
  得到一个半残的表；重置是唯一可预测的结果。行数据、`caps`、并发与行序号全部保留——切 mode 不销毁行。

### 4.1 三种 mode 的产出

| mode | 提示词列 | 产出 | 首帧来源 |
| --- | --- | --- | --- |
| `image` | 图片提示词 | image 节点 | — |
| `video` | 视频提示词 | video 节点 | `startFrameSlot` 指定的 image 槽位，或上游图片节点 |
| `shot` | 图片 + 视频提示词 | image + video 节点 | 自动 = 本行图片产出 |

`shot` 模式等价于 submap storyboard 预制的核心语义（一镜 = 提示词 + 首帧 + 视频），但表达为一行而非一组节点。

### 4.2 列集 19 → 10（image 模式 5 列 / video 模式 8 列 / shot 模式 10 列）

| 列 | image | video | shot |
| --- | :-: | :-: | :-: |
| 行号 | ✓ | ✓ | ✓ |
| 参考素材（按 kind 分组槽位） | ✓ | ✓ | ✓ |
| 图片提示词 | ✓ | — | ✓ |
| 视频提示词 | — | ✓ | ✓ |
| 台词/旁白 | — | ✓ | ✓ |
| 备注 | — | ✓ | ✓ |
| 时长 | — | ✓ | ✓ |
| 图片产出 | ✓ | — | ✓ |
| 视频产出 | — | ✓ | ✓ |
| 状态 | ✓ | ✓ | ✓ |

台词与备注只在 video / shot 模式出现：台词进视频提示词组装，备注永不参与生成（对等 submap 模板的 `text-3` 与 `text-4`）。

### 4.3 19 列去向

| 现有列 | 去向 |
| --- | --- |
| `shotNumber` | 行序，非存储字段 |
| `durationSeconds` | 保留（`durationSeconds`） |
| `imageGenerationPrompt` | 保留（`imagePrompt`） |
| `videoMotionPrompt` | 保留（`videoPrompt`） |
| `dialogue` 台词 | 保留为独立列 `dialogue`，仅 video / shot 模式可见（对等模板 `text-3`） |
| （submap `text-4` 备注） | 新增为 `note` 列，仅 video / shot 模式可见，不参与生成（对等模板 `text-4`） |
| `plotDescription` 画面描述 | 并入图片提示词 |
| `motion` / `shotSize` / `camera` / `emotion` / `lightingAndAtmosphere` / `audioEffects` / `timeBeats` | 并入提示词自由文本 |
| `narrativeIntent` / `viewerPOV` / `performanceBlocking` / `continuityOut` / `negativePrompt` | 删（短剧镜头模板零对应） |
| `characters` / `assetBindings`（role/priority） | 改为参考槽位；**槽位序号即角色**，role 枚举整体消失 |
| `locked` / `mediaReview` / `previsSceneId` / `previsSnapshotUrl` / `sourceStartMs` / `sourceEndMs` / `keyframeTimeMs` | 删（预演台与视频拆解残留） |
| `imageNodeId` / `videoNodeId` | 改名为 `imageOutputNodeId` / `videoOutputNodeId` |
| `status` / `errorDetails` | 删（从产出节点派生） |

## 5. 水位三层（不产生第三份口径）

现有额度只有一份，在模型能力层：`web/src/lib/model-capabilities.ts:114-126` 的 `references: { maxImages, maxVideos, maxAudios }`。
默认 **9 / 0 / 0**（`:464-506`），ark / Seedance / minimax / metaso-h3 为 **9 / 3 / 3**（`:498-528`）；
后端镜像 `backend/internal/generation/capability_defaults.go:161,181`、`capability_rules.go:336-345`。
校验已分三次独立比较（`model-selection.ts:144-153`）。

| 层 | 作用 | 现状 |
| --- | --- | --- |
| 用户配置 `caps` | 这张表要几个槽位 | 新增 |
| 模型能力 `references.max*` | 当前模型能接受几个 | 已存在 |
| 字段写入校验 | 写入是否合法 | 要改（原连线校验） |

用户配 3 图但模型只支持 2 图时，第 3 槽标「当前模型不支持」，不让配置必然失败。

### 5.1 既有分叉：`maxInputCount` 曾有四个读取面（已收敛，2026-12-11）

同名字段曾在四处被读，语义不同。**已全部收敛为一条**，下面是收敛前的实况与收敛后的形态，用于防止回退。

**收敛前**

| # | 位置 | 语义 | 是否看声明 |
| --- | --- | --- | --- |
| ① | `capability/descriptor.go:30`、`manifest.go:76` | 声明式真源：audio=1（`builtin.go:43`）、panorama=1、colorgrade=1、media-conversion=1、compare=2（`editable.go:32-36`） | 是 |
| ② | `commands/upstream_pure.go:1105-1110` `canvasGraphMaxInputs` | `media-conversion` → 1，其余 → 0（0 = 不限制） | **否**，硬编码 |
| ③ | `connection/manual.go:70-76` `GraphInputLimit` | 与 ② 逐字相同的第二份拷贝 | **否**，硬编码 |
| ④ | `connection/builtin.json` 的 `maxInputCount:1` | `connection/policy.go` 读的是这份 JSON 的重复声明，**不是** ① | **否**，第二份声明 |

两个非显然事实（侦察时未发现，施工时核实）：

- **④ 是编辑器路径真正的数据来源**，而它藏在 `acceptedInputKinds` 分支内部。所以 audio / compare / panorama / colorgrade
  在编辑器路径**根本不检查上限**——不是"上限值不同"，是"校验代码走不到"。只删 ②③ 会留下这条沉默的洞。
- `0` 在这套代码里表示**不限制**，不是"零个输入"。所以硬编码分支对除 `media-conversion` 外的所有节点都等于放行。

**后果**：同一个 audio 节点，前端拖线受 1 限制、Agent 经工具连线不受限制——同一不变量的两套判定，
正是 AGENTS.md §10.1 禁止的形态。`connection/manual_test.go:57-61` 还把这个行为断言成「期望值」，
说明它不是疏漏，而是**两代实现并存**：① 是声明式新模型，②③④ 是它之前的临时闸门，新模型上线时没删旧闸门。

**收敛后（已落地）**

- 唯一读取函数 `connection.MaxInputCountForNode(nodeType, workflowKind)`（`manual.go:78`），
  走 `capability.BuiltinRegistry().ResolveNode`，因此能解析 `character` 这类 type+workflowKind 变体；
  未登记类型返回 0（不限制），与既有 `references/resolve.go`、前端 `capability-manifest.ts` 的口径一致。
- 三个消费方全部改读它：`policy.go:121`（编辑器矩阵）、`upstream_pure.go:3939`（画布命令 planner）、
  `canvas_tool_rules.go:110`（云端 Agent 工具）。
- 上限校验已**移出** `acceptedInputKinds` 分支：声明了上限但没声明接受类别的节点现在也受约束。
- `Trait.MaxInputCount` 字段与 `builtin.json` 的 `maxInputCount` 一并删除（全仓无其他读取点），消除第二份声明。
- `manual_test.go` 的固化断言改写为「与 capability 声明一致」，并覆盖 media-conversion / image / audio / compare /
  panorama / colorgrade 六种；`policy_test.go` 新增 `TestDeclaredInputLimitAppliesToEditorPath`，
  用 audio=1、compare=2 锁住"编辑器路径真的生效"，防分叉回归。
- `policy.go` 的 `Validate` 圈复杂度实测仍为 43，与 `baseline.json` 的 `max:43` 一致，无需下调。

**本次未做（刻意留到行槽位批次）**

- 语义仍是「上游来源节点去重后的**总数**上限」，**没有**改成按 kind 分档。按 kind 分档必须与 `ScriptTable.caps`
  和 `references.max{Images,Videos,Audios}` 同批落地，否则会先造出一份"按类"的孤立口径。
  也就是说 §5 的第三层水位（字段写入校验）落地时，`MaxInputCount` 要再演进一次——这是已知的、有意的两步走，
  不是遗漏。届时 `policy.go` 与两个调用点的校验都要改成按 kind 计数。
- `policy.go:117` 的 `batchText` 特判未动，随 batch-table 在 P3 一起消失。

**这条不是可选清理**：新模型的行槽位校验必须只有一个真源，否则槽位写入校验会立刻复制出第三份。

## 6. 槽位到生成请求：类型化直通，后端零改动

现状断裂点：`canvas-storyboard-materializer.ts:9-32` 的 `storyboardRowReferenceNodeIds` 把三类素材压成一个不分类型的 nodeId 集合，
只用于拼 prompt 里的「参考资产」文本（`:34-40`）；真正进请求的只有目标节点自己的入边。

后端早已按类型分档：

- `backend/internal/generation/types.go:23-43`：`Input` 含 `ReferenceImages` / `ReferenceVideos` / `ReferenceAudios` 三个独立数组 + `Mask`。
- `capability_spec.go:26-34`：`Inputs map[string]InputConstraint{Min,Max}`；`:135-137` video 按三类分别 add。
- `provider/transport/video_request.go:12-43`、`:101-122`：请求体分三路写 `image_urls` / `reference_videos` / `reference_audios`。
- `provider/transport/hydration.go:34`：按组分别 hydrate 与限流。

生成合同侧 `generation-contract.generated.ts:26-35` 的 `ReferenceBinding` 已含 `mediaType: image|video|audio|text`，
合同**不含数量上限**，校验只判枚举合法性与 role/mediaType 一致性（`generation-contract.ts:80-83`）。

因此新模型只需把 `slots.{image,audio,video}` 映射成 `referenceBindings` 的 `mediaType`，三个数组自然填满，生成链路一行不改。

### 6.1 前置缺口：audio 节点不吃参考音频

`capability/builtin.go:36-44`：image 接受 `text/image/character`；video 接受 `text/image/video/audio/character`；
audio 只接受 `character/text` 且 `maxInputCount: 1`。参考音频现由模型能力层放行（豆包 3 段，`model-selection.ts:44-46`）。
若「产音频的行」也要带参考音频槽位，需给 audio 的 `acceptedInputKinds` 加 `audio`。本方案不默认开启。

## 7. 任务与状态归属

行不存 `taskId` / `status` / `errorDetails`；状态从 `imageOutputNodeId` / `videoOutputNodeId` 派生。

### 7.1 删除 `internal/task/canvasbinding`

该包按 consumer kind 字符串分支（`batch` / `storyboard` / `batch_document` / `storyboard_document`）：
`structured.go:10,16,28,34,48,67` 与 `service.go` 七处，并 import `business_domain` 的 `canvas/commands`，
已登记 10 条依赖债（`capability_dependency_baseline.json:126-183`）。这违反 AGENTS.md §10.2「task 不得按消费者类型分支」。

新模型下行级任务身份消失，该包整体删除，10 条 baseline 依赖债同步下线。

`task` 核心本体（`contract.go`、`controlplane.go`）本就干净；`taskadapters/canvas/sink.go` 也干净。

### 7.2 保留「一次生成 → 整表写回」

拆镜、落表是真实产品功能（一次 list_analysis 文本任务 → 整张表）。按仓库裁决走 `ResultSink`，
适配器注册在 `cmd/server`，放 `taskadapters/script/`，照 `taskadapters/canvas/sink.go` 写。

**计费、幂等、租约、退款边界一行不改**——本来就绑在节点任务上。
`canvas/application/storyboard.go`（304 行）的报价签名与幂等回放必须保留，那是计费边界。

## 8. 输入真源与结果真源

- 行是**输入真源**：`imagePrompt` / `videoPrompt` / `slots` / `durationSeconds`。
- 产出节点是**结果真源**：`status` / 结果媒体 / `taskId`。
- 生成那一刻把行投影进节点 `generationSpec`；之后用**输入签名**比对「输入已变」。

输入签名机制 batch-table 已有实现：`canvas-batch-references.ts:217,220`（`batchRowInputSignature` / `batchRowInputChanged`）
+ `canvas-batch-input-signature.ts`（65 行 FNV-1a）。

**它不是废弃代码，而是与「字段→边」并列的第二条通用投影规则（行→节点）。** 提升为通用能力（普通节点也需要「输入变了，结果过期」），
不留在面板里。

## 9. 阶段

| 阶段 | 内容 | 并行性 |
| --- | --- | --- |
| P0 | **不整体搬回** `11-storyboard-submap-equivalence.md`：它属 `shortplay-clean-root`(713012ac1) 血统，描述的是行表已删的终态，本分支尚未到达，搬回会造出与代码矛盾的真源。改为把 `capability/builtin.go:63` 与 `legacy_cloud_agent_row_table_retirement_test.go:11` 的判据引用重指向本文档，并在 `architecture-current-state` 废弃叙述表登记两条 | 纯文档；**已完成**（2026-12-11，未提交，基线 HEAD `ca9e3f5ed`） |
| P1 | 新行模型 + 只读槽位表格（复用 script 壳） | 可与 P2 并行 |
| P2 | 写侧切换：行 patch、槽位字段写入、生成走通用批次 | 可与 P1 并行 |
| P3 | 删 batch-table 全链（前端 13 文件 + 后端 7 面 + 工具面） | **必须串行** |
| P4 | 删 `task/canvasbinding`，sink 迁 `taskadapters/script`；拆镜/落表改新模型 | **必须串行** |
| P5 | 文档、openapi、baseline 下调、i18n | 可并行 |

**P3 之后不得拆并行会话**：`canvas-node-content.tsx`、`builtin-nodes.tsx`、`project.tsx`、`upstream_pure.go` 是四个共同热点。
`docs/design/audit/13f-special-node-decoupling-batches.md` 已就同一批热点写下「两两共享三个热点，必须放进同一 worktree 串行」。

## 10. 删除清单

### 10.1 前端 batch-table（13 文件 ≈ 2,251 行，全删）

`canvas-batch-table-node.tsx`(632)、`use-canvas-batch-table.ts`(275)、`use-canvas-batch-references.tsx`(301)、
`canvas-batch-references.ts`(230)、`canvas-batch-table.ts`(211)、`canvas-batch-connection.ts`(171)、
`canvas-batch-table-state.ts`(124)、`canvas-batch-storyboard.ts`(102)、`batch-generation-settings-dialog.tsx`(90)、
`canvas-batch-input-snapshot.ts`(24)、`canvas-batch-input-signature.ts`(65)、`canvas-batch-window.ts`(16)、
`canvas-batch-row-equality.ts`(10)。

连带：`canvas-batch-storyboard.ts` 的 `FIELD_ALIASES`（按中文列名猜字段）；
`list-mode-generator.ts:390-433 / 477-510` 的「AI 表格 → batch-table」分支改为直接建 script 行。

### 10.2 前端 script 改写（2,788 → 目标 ≈ 1,000）

| 文件 | 现在 | 目标 |
| --- | --- | --- |
| `canvas-script-node.tsx` | 1042 | ~350 |
| `use-canvas-storyboard.ts` | 563 | ~200 |
| `canvas-storyboard-columns.ts` | 79 | 删（19 列枚举消失） |
| `canvas-storyboard-layout.ts` | 161 | ~40（并入通用虚拟滚动） |
| `storyboard-asset-picker-modal.tsx` + `storyboard-assets-cell.tsx` + `canvas-storyboard-text-cell.tsx` | 352 | 删 |
| `canvas-storyboard-progress.ts` + `-context.ts` + `-assets.ts` | 225 | 删（行状态派生） |
| `canvas-storyboard-materializer.ts` | 116 | 收窄为槽位边投影 |

### 10.3 后端删除

| 面 | 规模 |
| --- | --- |
| `capability/builtin.go` 的 `batch-table` 描述符 | ~30 |
| `capability/rows.go` 的 `BatchRowFields` / `BatchTableFields` | ~30 |
| `capability/storyboard_columns.go`（19 列 + 4 套历史默认列集） | 109 |
| `capability/editor_features.go` 批量来源校验 | ~35 |
| `commands/structured.go` 的 `editBatchTable`（复杂度 63、158 行） | ~158 |
| `upstream_pure.go` 的 `batchTableNodeFromDocument` / `validateCanvasBatchRowPatch` / batch-table 边校验 | ~90 |
| `agentadapter/canvasruntime/canvas_batch_table.go` | 471 |
| `agentadapter/canvasruntime/canvas_batch_catalog.go` | 61 |
| `agentadapter/canvasruntime/canvas_table_state.go` | 439 |
| `task/canvasbinding/**` | 446 |
| `native_connections.go` 的 `nativeConnectionRow` + 4 个 relation 分支 + `batch-text:` 特判 | 372 行中大部 |
| `references/reconcile.go` 的 `storyboard-context` / `storyboard-row` / `batch-row` 三种 scope | 收成一种行 scope |
| Agent 工具 `canvas_read_batch_table` / `canvas_edit_batch_table` | — |
| `CanvasConnection.relation` 的 4 个专属取值 + `storyboardRowId`（`types/canvas.ts:795-796`） | — |

### 10.4 后端收窄（不删）

`agentadapter/storyboard/**`（≈2,400）、`runops/storyboard_*`（≈1,000）、`mediaflow/storyboard_*`（≈700）：
行字段从 30+ 降到 8，大半字段校验 / 引用校验 / 资产绑定逻辑随之消失，粗估净删一半以上。
`production/storyboard_import.go`(280) 的 Markdown/JSON 分镜表解析改为直接落 script 行。

### 10.5 净账

- 前端：约 6,000 → 约 1,100 行。
- 后端：8,437 → 约 3,500 行。

## 11. 明确不动（用户裁决）

- `submap` 与 `script` **并存，各管各的**：`capability/submap.go`、`canvas-submap*.ts`、`submap-presets.json`、`submapworkflow/**`、`legacymigrate/shotapply.go` 全部保留。
- 拆镜（`application/storyboard.go`、`commands/storyboard_split*.go`、`handler/canvas_storyboard.go`、`POST /canvas-projects/:id/storyboard/split`）保留，只改落点。
- 通用批次调度、`taskadapters/canvas`、计费与幂等边界。
- `canvas` 域之外的 shortplay / drama 数据模型（`models_drama.go` 的 15 字段 `DramaShot` 属另一产品线）。

## 12. 风险

1. **存储迁移**：项目未上线（`11-...md` 记录「数据库里从来没有 storyboard 记录」），按仓库裁决走 fresh cutover，旧 `batchTable` / `storyboard.rows` 直接不解析，不写兼容层。
2. **拆镜是真实功能**，约 1,600 行不可净删；要迁成「生成表 → 实例化 N 行」，报价签名与幂等回放必须保住。
3. **分享视图**：`shared.tsx:263` 有 `SharedScriptNode`，表格若做成纯 UI 视图，分享画布看不到表格，需同批改。
4. **台词与备注**：已裁决保留为独立列，仅 video / shot 模式可见。submap 模板的 `text-3 台词/旁白` 与 `text-4 备注` 由此获得对等表达，本方案无信息丢失。
5. **既有分叉**（已收敛，见 §5.1）：`maxInputCount` 曾有四个读取面，其中三处是硬编码或重复声明；编辑器路径的上限校验
   还嵌在 `acceptedInputKinds` 分支内，对 audio / compare / panorama / colorgrade 实际不生效。现已统一到
   `connection.MaxInputCountForNode`。剩余一步（按 kind 分档）与行槽位校验同批做，见 §5.1 末段。
6. **`nextRowSeq` 是 `ScriptTable` 的必填字段**：接入持久化恢复后，从旧快照反序列化得到缺该字段的表会让
   `nextScriptRowId` 返回 `row-undefined`。恢复路径必须显式归一（建议按 `max(现存 row-N) + 1` 补齐），
   不在纯函数模块内兜底——静默兜底会把"快照结构变了"藏起来。
7. **`script-table/` 当前零生产消费者**：行为只由单测保证，接入画布 UI 前不算可用。按 AGENTS.md §11 口径，
   接入前须有不接入清单（谁将消费、何时接、不接的理由）。

## 13. 验收

- 生产代码 `batch-table` / `batchTable` / `BatchTable` 零命中。
- `web/scripts/canvas-capability-baseline.json` 与后端各 baseline **只降不增**。
- `bun run capability:check`、`go test -count=1 ./internal/architecture`、`bun scripts/verify-before-push.mjs`、submap preset parity 测试全绿。
- 硬门禁不打折：owner 归属与跨账号隔离、生成幂等、计费退款边界、数据完整性、密钥脱敏。
