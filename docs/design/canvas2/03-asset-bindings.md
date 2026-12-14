# 03 节点与资产绑定：统一槽位模型

## 1. 一句话

节点上所有「外面来的东西」都是**槽位（slot）**。参考节点、账号资产、`@mention`、首尾帧，都只是槽位的一种来源或一种角色，不再各有一套字段。

## 2. 两层：编辑层与提交快照

槽位本身分两层，混淆这两层会导致「画布上存了解析结果」或「快照回写成了可编辑字段」，两种都是 canvas1 踩过的坑。

| 层 | 归谁 | 存什么 | 是否落画布 | 是否可变 |
| --- | --- | --- | --- | --- |
| **编辑层（draft）** | canvas | 意图：参考**哪个节点**、用**哪个账号资产的哪个版本**、`prompt`、`ratio` / `size` / `seed` / `model` | 是（`canvas_fields`） | 是，字段级 CRUD |
| **提交快照** | task | 事实：这次实际用的是**哪张图**（asset + version）、哪段音频、提交那一刻的 `ratio`、冻结后的 prompt、`fingerprint` | 否 | 否，任务私有且不可变 |
| 运行态 | task 回写 | 结果的追加与采纳：`outputs[]`、`currentOutputId`、`lastTaskId`、`status` | 是（只由 program 写） | 追加；改指向受 CAS 约束 |

三条不变量：

1. **编辑层只存指向与意图，不存解析结果。** 画布里永远没有「这次用的是 `asset_abc@v3` 的 URL」这种字段——那属于快照。节点源写成 `NodeID`，资产源写成 `AssetID + AssetVersion`，都只是意图。
2. **快照不回写画布。** 冻结值只在任务详情里读，不在画布留只读影子字段，也不成为下一次提交的默认值（默认值来自编辑层的当前设定）。
3. **同名不同层，是两份数据。** `ratio` 在编辑层是「我现在选的」，在快照里是「那次提交用的」。用户改了画布上的 `ratio` 不会追溯修改已提交任务的快照；已提交任务也不锁住画布上的 `ratio`。

具体到「参考的到底哪张图」：

- 编辑层写的是 `Source=node, NodeID=image-7`——它只说「参考 7 号节点」。
- 7 号节点可能有多个 `outputs[]`，编辑层**不指定取哪一张**。
- 提交时 `refs` 取该节点的 `currentOutputId`，把它折算成具体的 asset + version 写进快照。这就是「提交那一刻是哪张图」。
- 要固定某一张、不让后续生成替换它，应改用 `Source=asset` 并把那张图对应的版本钉住，而不是给 node 源加一个「output 索引」——那会让槽位从四字段长出第五个字段。

## 3. 结构

```go
type Slots map[string]Slot // key 即槽位 ID（"ref-1"），提示词里的 @ 别名指向它

type Slot struct {
    Kind   SlotKind    // media.image / media.video / media.audio / character / scope / text
    Label  string      // "参考图 1"，@ 别名
    Role   string      // "" | first_frame | last_frame | start_frame | style
    Source SlotSource  // node | asset | literal；源失效后由写核置 empty，不自动改指向
}

type SlotSource struct {
    Type         SourceType // node | asset | literal | empty
    NodeID       string     // node：引用同一画布内的节点
    AssetID      string     // asset：账号资产
    AssetVersion int        // asset：钉住版本；node 不钉
    Literal      string     // literal：文本或 URL
}
```

槽位只有这四个字段，**不带任何生成参数**（参数只在节点上，见 `02-node-model.md` §5.1）。槽位内部字段不是节点字段，**不进 `02` §5 的字段声明表**，也不参与写面按面的字段校验。另外三件事不属于槽位：

- `ID` 是 map 的 key，不是字段；
- 槽位没有独立版本，变更随节点 `version` 递增；
- 是否必填由 capability 声明（例如 `video` 声明「至少 1 个媒体槽」），不是每个槽位的属性。

不变量：

1. 一个槽位只有一个来源；一个来源可以被多个槽位引用（同一张图既是首帧又是风格参考）。
2. 槽位是节点字段的一部分，随节点版本递增。
3. 槽位不是连线：**连线由槽位投影出来，反向不成立。**

## 4. 三类槽位

| 类别 | Kind | 来源 | 说明 |
| --- | --- | --- | --- |
| 媒体输入 | `media.image` / `media.video` / `media.audio` | node / asset / literal | 生成输入、转换输入、底图 |
| 角色与声音 | `character` | asset + `AssetVersion` | 形象图、三视图、声音是同一资产的不同 facet；设定文本也从这里取 |
| 结构输入 | `scope` | `scopeId` | 把一个 submap 整组作为输入；只对 `video` 开放 |

首帧 / 尾帧 / 起始帧不是独立分组，而是媒体槽的 `Role`。这与 canvas1 的双通道（`referenceImages[].role` + `metadata.videoStartFrameNodeId`）不同，canvas2 只保留 `Role`。

## 5. `@mention` 的归属

- 画布内 `@参考图1`：**只是槽位别名**。解析顺序 `Label` → `ID`，解析到槽位后再由 `Source` 决定真实来源。
- 解析在**写入时**完成：提示词引用了不存在的槽位 → 写请求直接失败。不留到提交、不留到 worker。
- 工具 / 技能 `@mention`（现在由 `task.MentionHost` 解析）**不属于画布**，由提交层处理。两者共用「@」符号但走不同解析器，互不兜底。

## 6. 校验

| 时机 | 层 | 校验什么 | 失败语义 |
| --- | --- | --- | --- |
| 写槽位 | 编辑层 | Kind 是否被该节点接受；数量是否超上限；`node` 源是否在同一画布；`asset` 源是否属于当前账号；`scope` 源是否存在 | 写请求失败，槽位不落库 |
| 写提示词 | 编辑层 | 每个 `@` 是否能解析到槽位 | 写请求失败 |
| 引用归一（创建 task 前，`refs`） | 快照层 | 源是否仍可解析（节点未删、资产版本未变、literal 可读） | `stale_binding` / `invalid_reference`，不入队、不扣费 |
| 提交（`generation`） | 快照层 | 模型能力（数量、时长、比例） | `capability_unsupported`，不入队、不扣费 |
| 运行态 | 回写 | 不参与上述任何校验 | — |

## 7. 版本钉住与失效

- `asset` 源在**编辑层**记录 `AssetVersion`，表达「我要的是这个资产的这个版本」。提交时再核对一次：资产已升版 → 返回 `stale_binding`，**不静默换新版**，由用户确认后重绑，重绑改的是编辑层。
- `node` 源在编辑层**不钉版本**（节点是活的，改内容就改内容）；提交时取该节点当时的 `currentOutputId` 折算成具体 asset + version 写进快照（见 §2）。
- 源节点被删 → 槽位保留 `Label`，`Source.Type` 置 `empty`；提示词里的 `@` 仍可解析但提交报错。不自动改指向、不静默删除槽位。
- 槽位删除后，提示词里对应 `@` 在下次写入时报错。

## 8. 与 canvas1 的归并表

| canvas1 机制 | canvas2 |
| --- | --- |
| `metadata.referenceNodeIds` | `slots[]`，`Kind=media.*`、`Source=node` |
| `metadata.inputBindings` | `slots[]`，`Role=first_frame/last_frame/...` |
| `generationSettings.referenceBindings`（本次实际绑定） | **不是槽位**：属于提交快照，归 task，不回写画布 |
| `assetBindings`、角色卡的 `imageReference` / `audioReference` | `slots[]`，`Kind=character`、`Source=asset+version` |
| `batch-table` 的 `@参考图N` 列 | 不做（行表退役） |
| 工具 `@mention` | 提交层，不属于画布 |
| `connection` 连线 | 投影结果，不是输入来源；连线在写入时物化为槽位 |
| 四处各算一遍的引用解析 | `refs` 一处（见 `07`） |

四个机制合成一个之后，画布层只剩一种「输入」概念：`slots`（暴露面 key 是 `references`）。

## 9. 槽位之后：归一成 `ref1..N`

槽位是画布内的形状，不是给 `task` 的形状。创建任务前，`refs` 把槽位（连同 `@` 与资产版本）归一成有序的 `ref1..N`，从这一刻起画布语义结束。规则、排序、去重、失败语义见 `07-reference-resolution.md`。本节只管槽位怎么定义与校验，不重复那份合同。
