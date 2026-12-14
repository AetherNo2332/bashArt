# 02 节点与字段模型

本文件沿用 `docs/design/canvas-node-data-model-2026-12-12.md`（四域分层 + 扁平暴露面）的裁决，只补 canvas2 的落法。

## 1. 三层：什么持久化，什么不持久化

| 层 | 归属 | 是否落画布 | 内容 |
| --- | --- | --- | --- |
| **画布信息字段** | canvas | 是（`canvas2_fields`） | 结构（`type` / 几何 / `scopeId` / `locked`）+ 内容（`prompt` 草稿、`content`、`count`） |
| **生成设定字段** | canvas | 是（`canvas2_fields`，`settings.*`） | `model`、`ratio`、`size`、`duration`、`seed`、`quality` 等；**可反复编辑的持久属性**，不是冻结合同 |
| **提交快照** | task | 否 | 冻结后的 prompt、冻结的 settings、本次实际绑定的媒体（具体 asset + version）、`fingerprint`；只在任务详情里读 |

关键点：`ratio` 这类生成字段**进持久化**，因为它们是人选、可改、要回显的画布属性；而「这次提交用了什么」属于 task，不回写画布，也不在画布留只读影子字段。

同一件事在槽位上更明显：画布存的是「参考 7 号节点」「用 asset-a 的 v3」，**不存**「这次实际用的是 asset-a@v3 的哪张图」。解析结果只进快照。两层的数据边界与不等价性见 `03-asset-bindings.md` §2。

`buildGenerationSubmission`（唯一冻结函数）按 2026-12-12 定稿由 `generation` 实现，只读 canvas 门面；canvas2 **不写冻结逻辑**，也不保存冻结结果。

## 2. 四域到三层的映射

| 域 | 对应层 | 谁能写 |
| --- | --- | --- |
| 结构域 | 画布信息字段 | 写核（人 / 程序） |
| 内容域 | 画布信息字段 | 写核 |
| 设定域（`settings`） | 生成设定字段 | 写核（按 capability 枚举） |
| 运行域（`status` / `progress` / `error` / `outputs[]` / `currentOutputId` / `lastTaskId`） | task 回写 | **只由回写写**，人和 Agent 只读 |

运行域是硬边界：写请求里出现运行域 key 一律拒绝，不做「忽略」。

`outputs[]` 就是节点的结果历史：回写 append 一条，`currentOutputId` 指向被采纳的那条。canvas1 为这件事单独有一个 `mediaversions` 包（版本列表 + 输出归属 + A→B→A 采用封锁 + 纪元/代际双守卫），canvas2 认为它就是一个数组字段加一条 CAS 规则：

1. 追加永远允许；改 `currentOutputId` 要带 `BaseVersion`，与提交时冻结的版本不一致就只追加、不改指向。不需要 `blocked` 状态机——「曾经换过又换回来」在版本号上是可见的。
2. 没有「删掉再重建同一个 id」，因为节点 id 不复用（删除是软删，重建是新 id）。纪元守卫在这里没有成立的前提。

## 3. 暴露面扁平，存储路径是代码侧细节

写请求的 patch key 是扁平业务字段：

```
prompt、content、count、ratio、size、duration、seed、model、references
```

最多一层浅嵌套（`settings.*`）。**不暴露** `content.prompt` / `settings.options.ratio` 这类内部路径。

内部映射只有一张表，放在 `node` 包：

| 暴露 key | 存储路径 |
| --- | --- |
| `prompt` | `content.prompt` |
| `count` | `content.count` |
| `ratio` | `settings.ratio` |
| `size` | `settings.size` |
| `model` | `settings.model` |
| `references` | `slots`（见 03） |

canvas1 的教训：扁平键的翻译表（`LegacyNodeOptionKeys`）曾被当成迁移残留误删，结果前端与 Agent 的设置写入同时失效。canvas2 里这张表是**正式合同**，不是兼容层。

## 4. 节点类型

| 类型 | 内容字段 | 生成设定 | 槽位 | 作用域 |
| --- | --- | --- | --- | --- |
| `text` | `content` | 无 | 无 | 可属 `frame` / `submap` |
| `draw` | `drawing`（笔画） | 无 | 0..1 图片（底图） | 同上 |
| `image` | `prompt`、`count` | model / ratio / size / count / seed | 0..N 媒体 | 同上 |
| `video` | `prompt`、`count` | model / ratio / duration / count / seed | 0..N 媒体，可带 `Role` | 同上 |
| `audio` | `prompt`、`count` | model / duration / count / seed | 0..1（文本或音频） | 同上 |
| `convert` | `conversion`（操作 + 参数） | 无 | 固定 1（图片 / 视频） | 同上 |
| `frame` | 无（`title` 可有） | 无 | 无 | **可自持 `scopeId`**，成为子节点的归属 |
| `submap` | 无 | 无 | 无 | **必须持 `scopeId`** |

`image`、`video`、`audio` 三者同构：同一个生成节点形状，只是 `ratio` 与 `duration` 的适用性不同，由 capability 声明谁必填。

`frame` 的 `scopeId` 只表示「这些节点的归属指向这个 frame」，节点上仍是一层扁平 `scopeId`，不是树、不做路径寻址、不做父链遍历。Agent 看到的目录视图是 surface 之上的转译，底层没有目录表。

`frame` 与 `submap` 的作用域规则（硬约束）：

1. 一个节点最多一个 `scopeId`，只能指向一个 `frame` 或一个 `submap`。
2. `frame` 与 `submap` 自身**不带** `scopeId`，因此不存在嵌套。
3. 同一个子节点不能既属于某个 `frame` 又属于某个 `submap`；两种容器也不互相归属。
4. 违反以上任一条的写请求直接拒绝，不做自动改归属或静默丢弃。

## 5. 生成字段的声明与校验

生成字段声明在 `node` 包，来源是模型能力目录：

```go
type SettingField struct {
    Key      string   // "ratio"
    Path     string   // "settings.ratio"
    Kind     Kind     // enum / number / string
    Values   []string // 静态枚举：1:1、16:9、9:16
    Required bool     // image/video 的 ratio 必填；audio 不适用
}
```

两级校验，时机不同：

- **写入时**只校验静态枚举与类型。
- **提交时**由 `generation` 用模型能力校验（数量、时长、比例是否真支持），失败在入队前返回，不入队、不扣费。

canvas1 是「入队后由 worker 失败」，canvas2 把这个失败提前到提交前。

> 补充（2026-12-14）：**编辑期按 kind 的能力水位提示——是标注，不是第三级拒绝**。用户多配的槽位或生成参数，在编辑期即可按引用 kind 标注「当前模型不支持」，但照常写入、不丢用户意图；能力是否真的不支持仍只在提交期由 `generation` 硬判定，不把失败拖到 worker。
>
> | 环节 | 做什么 | 拒绝写入？ |
> | --- | --- | --- |
> | 编辑期（前端 / 只读 view） | 按引用 kind 的能力水位，把多配的槽位/生成参数标为「当前模型不支持」，原值保留 | 否 |
> | 写入时 | 静态枚举与类型校验（第一级） | 仅静态不合规时拒绝 |
> | 提交时 | `generation` 按模型能力硬校验（第二级） | 是（入队前返回） |
>
> 与上述两级机制共存：编辑期只做提示/标注，不设门禁——既不把「能力不支持」升级为写入拒绝，也不替代提交期硬校验；两级校验的时机与分工不变。

### 5.1 结论：不支持槽位级覆盖

- 槽位只有 `Kind` / `Label` / `Role` / `Source` 四个字段，**不带任何生成参数**。
- 生成参数（`ratio` / `size` / `duration` / `seed` / `model`…）只在节点上，一个节点一套值。
- 写请求若在槽位上携带生成参数，直接拒绝，不做合并、不做忽略。
- 快照只记录一套生效参数；`fingerprint` 对节点参数与 `ref1..N` 取值（归一规则见 `07`）。
- 将来某个模型确实提供按参考图粒度的控制（权重、裁剪、区域），以**具名字段**扩展（如 `slot.influence`），并在同批补快照与 `fingerprint` 规则；不引入通用覆盖表。

## 6. 版本与并发

- `canvas2_nodes.version`：节点级单调版本，任何字段变更 +1。
- `canvas2_fields.version`：字段级版本，用于同字段并发。
- 写请求带 `baseVersion`；不匹配返回 `conflict`，前端刷新后重放，不做自动合并。
- 跨节点批量操作（整理、复制、删除 scope）用画布级 `revision` + 单事务。

## 7. 删除与作用域

- 节点软删；字段行随节点软删，不物理清理。
- 删除 `frame` / `submap` 时，其 `scopeId` 下的子节点一并软删，不做自动上提；因为不嵌套，级联只有一层。
- 子节点不能跨 `scopeId` 移动后遗留旧归属；移动是一次字段写（`scopeId`），不是删除重建。
- 引用被删节点的槽位置为失效（见 03 §6），不静默丢弃。

## 8. 与 canvas1 的差异

| 项 | canvas1 | canvas2 |
| --- | --- | --- |
| 真源 | 文档 JSON + 字段行双份 | 只有字段行 |
| 写入 | operations / 整份保存 / 文档提交三路 | 一条 patch 路径 |
| prompt | `composerContent` / `prompt` / spec 三处 | 一个 `content.prompt`（草稿） |
| 生成设定 | `generationSpec` 被当快照读 | `settings.*`，明确是画布属性 |
| 运行态 | 34 个字段摊在 metadata | 独立分区，只读 |
| 行表 | `script` / `batch-table` | 不做 |
| 目录 | 无 | 一层 `scopeId`，不建模树 |
