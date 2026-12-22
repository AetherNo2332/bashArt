# 07 引用归一：refs

## 1. 一句话

连线、`@mention`、资产绑定这三个入口，在 canvas2 内部收敛成一种东西：有序的 `ref1..N`。做这件事的**唯一模块**是 `refs`，它是画布语义的最后一站。出了它，`task` 与 `generation` 只看见编号、类型、角色、媒体，看不见节点、槽位、连线。

## 2. 为什么必须只有一个模块

canvas1 把同一件事算了四遍：`references`（参考节点 id）、`connection`（连线）、`generationSettings.referenceBindings`（本次实际绑定）、`task.MentionHost`（工具 `@`）。后果是同一张画布在两个通道里顺序不同、去重规则不同——`@参考图1` 在这次提交对得上，下一次对不上。

canvas2 的做法是：一个模块、一次解析、一份顺序。

## 3. 三个入口，不是三种数据结构

| 入口 | 用户看到的样子 | 到 `refs` 手里时 |
| --- | --- | --- |
| 连线 | 从图片节点拖到视频节点 | 写入时已物化成一条 `Source=node` 的槽位 |
| `@mention` | 提示词里打 `@参考图1` | 槽位别名，指向某个槽位 |
| 资产绑定 | 从账号资产里选一张图 / 一个声音 | `Source=asset` + `AssetVersion` |

不变量：**`refs` 只读槽位，不读 edge。**

连线如果不是先落成槽位、而是被 `refs` 当第四种来源，同一份引用就有两条真源：一条在槽位、一条在连线，删一个不删另一个。所以连线进入系统的唯一方式，是在写入时写一条 `Source=node` 的槽位；`04` 里 `edge` 由槽位投影出来，方向不反过来。

推论：给 `refs` 增加"再读一遍 edge 兜底"是反模式，不是健壮性。

## 4. 输出形状

```go
type Resolved struct {
    Refs  []Ref            // ref1..N：唯一进出 task 的形状
    Text  string           // prompt 已把 @Label 换成 [Label]
    Trace map[int]Origin   // 内部审计用，不出画布
}

type Ref struct {
    Index  int     // 1..N，连续、单调
    Kind   RefKind // image | video | audio | text
    Role   string  // "" | first_frame | last_frame | start_frame | style
    Media  Media   // AssetID + Version + URL；node 源已折算成本次实际输出
    Label  string  // 与 Text 里的占位一致，例如 "参考图1"
}
```

`Trace` 是唯一还知道 `nodeId` / `slotId` 的地方，只供画布侧日志与 UI 回显。序列化出去给 `task` 的只有 `Refs` 与 `Text`。

这里发生的是**从编辑层到快照层的转换**：入参是编辑层（槽位只说「参考哪个节点」「用哪个资产的哪个版本」），出参是快照层（`Media` 已经是这一张的具体 asset + version）。转换只允许发生一次、只在提交时——编辑层每次写入都解析一遍就等于把两层的含义混在一起。

`Label` 保留而不是丢弃，因为模型侧文本里的占位要能和列表对上；`Index` 才是排序与 provider 映射的依据。两者在同一个节点内必须一一对应，写入时保证 `Label` 唯一。

## 5. 「单调」的具体含义

1. **连续**：`1..N` 无空洞，`N == len(Refs)`；不做稀疏编号，不用节点 ID 当序号。
2. **确定**：排序键 `(roleRank, label, kind, sourceKey, version)` 是全序。同一份画布内容解析两次，字节相同、`fingerprint` 相同。
3. **不可重排**：消费方按 `Index` 读，不允许按 URL、文件大小或时间再排一次——那会让"参考图1"在一次重试里变成另一张。

去重键是 `(Kind, 来源身份, Role)`。同一张图既是首帧又是风格参考时，输出两条 `Ref`：这不是重复，是两个角色。

## 6. roleRank 从哪来

不写在 `refs` 里。`node` 的生成字段声明给每个 `Role` 一个 `Rank`（如 `first_frame=10`、`last_frame=20`、`start_frame=30`），`refs` 只按声明排序。模型换代、顺序要求变了，改声明，不动 `refs`。

**面板拖拽排序（2026-12-17 三次裁决）**：拖拽是前端的投影与操作入口——拖拽结果经 `FieldWrite{Path:"references"}` 写回后端，**顺序真源在后端**（持久槽位数据 + 上述排序键派生）；前端不保留第二份顺序真源，槽位不加 `order` 字段。

## 7. 失败语义：全部在创建 task 之前

| 情况 | 返回 | 谁判 |
| --- | --- | --- |
| 源节点已删、资产版本不存在 | `stale_binding` | `refs` |
| `literal` 不可解析 | `invalid_reference` | `refs` |
| 提示词里的 `@` 指向不存在的槽位 | 写入即失败 | `write`（见 `03` §4） |
| 数量 / 时长 / 比例超出模型能力 | `capability_unsupported` | `generation` |
| 节点类型**不承载生成提交**（如 `draw`——它是 `media.image` 引用源，却不承载生成） | `not_submittable` | `submission`（判据：该类型声明了模型选择字段，见 `02` §5.1 补记） |
| 承载生成提交但没选出模型 | `model_missing` | `submission` |

`refs` 不补空位、不吞掉坏引用、不静默降级：少一个就整体失败。让 worker 收到"第 3 张不存在"是最贵的失败方式。

## 8. 三条合同

```
canvas2 refs  :  画布语义 → ref1..N（唯一一站）
generation    :  ref1..N + settings + capability → provider payload
task          :  只存 ref1..N + 冻结 settings + fingerprint
```

生成参数（`ratio` / `size` / `seed`）**不经过** `refs`：它们在 `settings` 里，由 `generation` 直接读。`refs` 只搬媒体与文本，不解释模型。

## 9. 守卫

- `refs` 只依赖 `node` 与 `slot`；不得 import `edge`、`view`、`write`。
- 交给 `task` 的结构体不得出现 `nodeId` / `slotId` / `canvasId` / `scopeId` 字段名，沿用形状泄漏检查（出现即拒）。
- `@` 展开只允许在 `refs`；其它包出现"`@` + 字符串替换"视为第二实现。
- **`@mention` 解析是引用归一轴的子集，不是第二条轴（2026-12-23 裁决，已落地）**：包内按「一轴一文件」拆分——`refs.go` 导出面、`normalize.go` 归一轴、`mention.go` 承载 @ 解析**子集**（**未**新建独立子包）。`mention.go` 不自带声明真源，失败语义复用归一（`invalid_command` + `mention_unresolved`）。见 `../technical-debt-ledger.md` DEBT-CANVAS-AX-03（提交 `a7d39686f`）。
- **写入期约束不归 `refs`（2026-12-17 裁决，见 `canvas-reference-constraint-module-2026-12-17.md`）**：参考/关联关系字段的写入期校验（槽位形状、Kind/Role/Source/上限、自连/重复/成环、`scopeId` 容器目标）由域内纯引擎 `constraint` 按 `node` 声明 `Field.Ref` 求值，`write.plan` 在入事务前调用；`refs` / `submission` / `edge` 不 import `constraint`，也不重复这些检查。`refs` 只做提交前快照层的归一与失效判定（`stale_binding` / `invalid_reference`），与写入期约束分层不重叠。

## 10. 与 05 的关系

`05` §4 说"冻结与 wire payload 由 `generation` 做"，这一条不推翻它，只把它切细：**归一在 canvas2，映射在 generation**。`generation` 拿到的 `SubmissionView` 里已经是 `ref1..N`，它没有机会看见槽位结构，也就没有机会把画布语义带进 task。
