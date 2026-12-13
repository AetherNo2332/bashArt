# 03 节点与资产绑定：统一槽位模型

## 1. 一句话

节点上所有「外面来的东西」都是**槽位（slot）**。参考节点、账号资产、`@mention`、首尾帧，都只是槽位的一种来源或一种角色，不再各有一套字段。

## 2. 结构

```go
type Slots map[string]Slot // key 即槽位 ID（"ref-1"），提示词里的 @ 别名指向它

type Slot struct {
    Kind   SlotKind    // media.image / media.video / media.audio / character / scope / text
    Label  string      // "参考图 1"，@ 别名
    Role   string      // "" | first_frame | last_frame | start_frame | style
    Source SlotSource  // 三选一，不可为空
}

type SlotSource struct {
    Type         SourceType // node | asset | literal | empty
    NodeID       string     // node：引用同一画布内的节点
    AssetID      string     // asset：账号资产
    AssetVersion int        // asset：钉住版本；node 不钉
    Literal      string     // literal：文本或 URL
}
```

槽位只有这四个字段，**不带任何生成参数**（参数只在节点上，见 `02-node-model.md` §5.1）。另外三件事不属于槽位：

- `ID` 是 map 的 key，不是字段；
- 槽位没有独立版本，变更随节点 `version` 递增；
- 是否必填由 capability 声明（例如 `video` 声明「至少 1 个媒体槽」），不是每个槽位的属性。

不变量：

1. 一个槽位只有一个来源；一个来源可以被多个槽位引用（同一张图既是首帧又是风格参考）。
2. 槽位是节点字段的一部分，随节点版本递增。
3. 槽位不是连线：**连线由槽位投影出来，反向不成立。**

## 3. 三类槽位

| 类别 | Kind | 来源 | 说明 |
| --- | --- | --- | --- |
| 媒体输入 | `media.image` / `media.video` / `media.audio` | node / asset / literal | 生成输入、转换输入、底图 |
| 角色与声音 | `character` | asset + `AssetVersion` | 形象图、三视图、声音是同一资产的不同 facet；设定文本也从这里取 |
| 结构输入 | `scope` | `scopeId` | 把一个 submap 整组作为输入；只对 `video` 开放 |

首帧 / 尾帧 / 起始帧不是独立分组，而是媒体槽的 `Role`。这与 canvas1 的双通道（`referenceImages[].role` + `metadata.videoStartFrameNodeId`）不同，canvas2 只保留 `Role`。

## 4. `@mention` 的归属

- 画布内 `@参考图1`：**只是槽位别名**。解析顺序 `Label` → `ID`，解析到槽位后再由 `Source` 决定真实来源。
- 解析在**写入时**完成：提示词引用了不存在的槽位 → 写请求直接失败。不留到提交、不留到 worker。
- 工具 / 技能 `@mention`（现在由 `task.MentionHost` 解析）**不属于画布**，由提交层处理。两者共用「@」符号但走不同解析器，互不兜底。

## 5. 校验

| 时机 | 校验什么 | 失败语义 |
| --- | --- | --- |
| 写槽位 | Kind 是否被该节点接受；数量是否超上限；`node` 源是否在同一画布；`asset` 源是否属于当前账号；`scope` 源是否存在 | 写请求失败，槽位不落库 |
| 写提示词 | 每个 `@` 是否能解析到槽位 | 写请求失败 |
| 引用归一（创建 task 前，`refs`） | 源是否仍可解析（节点未删、资产版本未变、literal 可读） | `stale_binding` / `invalid_reference`，不入队、不扣费 |
| 提交（`generation`） | 模型能力（数量、时长、比例） | `capability_unsupported`，不入队、不扣费 |
| 运行态 | 不参与上述任何校验 | — |

## 6. 版本钉住与失效

- `asset` 源记录 `AssetVersion`。提交时资产已升版 → 返回 `stale_binding`，**不静默换新版**，由用户确认后重绑。
- `node` 源不钉版本（节点是活的，改内容就改内容）。
- 源节点被删 → 槽位保留 `Label`，`Source.Type` 置 `empty`；提示词里的 `@` 仍可解析但提交报错。不自动改指向、不静默删除槽位。
- 槽位删除后，提示词里对应 `@` 在下次写入时报错。

## 7. 与 canvas1 的归并表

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

## 8. 槽位之后：归一成 `ref1..N`

槽位是画布内的形状，不是给 `task` 的形状。创建任务前，`refs` 把槽位（连同 `@` 与资产版本）归一成有序的 `ref1..N`，从这一刻起画布语义结束。规则、排序、去重、失败语义见 `07-reference-resolution.md`。本节只管槽位怎么定义与校验，不重复那份合同。
