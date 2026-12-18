# 05 门面与对外消费

## 1. 三个门面

canvas2 对外只暴露三个接口，`facade.go` 里只有类型别名与聚合，不含逻辑：

`Read` 的两个方法分别落在两个包：`Canvas` 由 `view` 装配节点视图（所有读方共用），`SubmissionView` 由 `submission` 装配提交载荷（只有 task 提交/冻结链读；canvas 不直接连 generation）。两者不合并成一个包——一个面向 UI，一个面向提交，合起来会被两条方向相反的调用拉动。

```go
type Read interface {
    Canvas(ctx context.Context, p identity.Principal, canvasID string) (View, error)
    History(ctx context.Context, p identity.Principal, canvasID string, cur Cursor) (Page, error)
}

type Write interface {
    Apply(ctx context.Context, p identity.Principal, cmd Command) (Receipt, error)
}

type Subscribe interface {
    Changes(ctx context.Context, p identity.Principal, canvasID string, cur Cursor) (<-chan Change, error)
}
```

`Command` 是唯一写形状（即 op 的线格式：一条 Command = 一个 op = 一次 `Write.Apply`）：

```go
type Command struct {
    Surface      Surface // user | program | agent：三面同级，只作来源标注
    OpID         string  // 幂等键
    BaseRevision int64
    Creates      []NodeCreate
    Deletes      []string
    FieldWrites  []FieldWrite // {NodeID, Path, Value, BaseVersion}；Path 必须是字段声明里的 key
    // 槽位不设独立写字段（2026-12-17 裁决）：写 FieldWrites 的 Path "references"（见 03 §8 与 canvas-reference-constraint-module-2026-12-17.md）
}
```

三个操作面 `user` / `program` / `agent` 在写路径、校验、回执与冲突语义上**同级**：都走同一个 `Write.Apply`、同一套字段声明校验、同一个 `Receipt` 与 `Change` 形状。不同级的只有各面自己的声明——可写字段集合（`Writers`）、词汇表来源（前端命令构造 / 回写作业 / 工具声明）、以及 agent 面的审批环节。这些差异写在声明里，不写成写核内的 `if surface == ...` 分支。

`FieldWrites` 的每个 `Path` 必须在该节点类型的字段声明表内，且命令 `Surface` ∈ 该字段 `Writers`（`02` §5）；否则 `invalid_command`，整条命令不落库，不裁剪也不忽略。

**槽位 / 参考字段写入（2026-12-17 裁决，见 `canvas-reference-constraint-module-2026-12-17.md`）**：槽位是节点字段的一部分，唯一写入口是 `FieldWrites` 的 `Path: "references"`（暴露 key `references` → 存储 `slots`）；`Command` 不设 `Slots []SlotWrite` 第二入口（前端既有 `slots[]` 脚手架同批收敛）。写入期参考/关联约束由域内纯引擎 `constraint` 按 `node` 声明 `Field.Ref *RefSpec` 与类型级 `offers` 求值，`write.plan` 在静态 `Validate` 之后、组事务之前按「快照 + 本命令写后态」一次批量求值；违规整条拒绝不落库：声明合同类 `invalid_command`，自连/重复/成环/源节点缺失为 `conflict` + 新增 `ConflictRef`（`ConflictType="ref_conflict"`），`scopeId` 目标非法沿用 `ConflictScope`。`refs` 提交期归一与 `generation` 能力校验不在此列。

`Receipt` 返回 `revision`、`changes[]`、`conflicts[]`。**没有「整份保存」入口，没有「文档计划」入口。**

## 1.1 命令合同精确语义

> 补充（2026-12-14）：以下把 §1 的 Receipt / Subscribe 原则收敛为实现必须定死的语义；不新增门面形状，不推翻已有裁决。

**幂等 acceptance 判定**

| 情形 | 结果 |
| --- | --- |
| 同 `OpID` 且 `Command` 体一致 | 不重复写入，返回原回执（原 `revision` 与原 `changes[]`） |
| 同 `OpID` 但 `Command` 体不同 | 拒绝并返回 `operation_id_reused`，不静默当成功 |

**并发与覆盖（字段级 LWW）**

| 情形 | 结果 |
| --- | --- |
| 同一 `(nodeId, path)` 多来源写入 | 按服务端到达顺序覆盖，后到者生效；不合并、不拒绝、不回退 |
| `BaseVersion` 与当前不一致 | 不阻断写入：回执返回实际生效的 `fieldVersion`，被覆盖方在 `conflicts[]` 收到 `superseded`（事后通知） |
| 写入已软删节点 | `entity_deleted`，不复活节点 |
| `scopeId` 归属移动 | 受 frame / submap 互斥与不嵌套约束，违规拒绝 |
| 运行态 `currentOutputId` 改指向 | 带 `BaseVersion` 做 CAS，不一致只追加、不改指向 |

> 定序权威是画布 `revision`（单调），客户端不得自行推断。不做 OT / CRDT、逐字符合并、光标与 presence；两人同改同一段文本会丢失一方输入，这是 LWW 的固有代价（见 `README.md` §2 与 `docs/build/canvas-construction-plan-2026-12-14.md` §5.7）。

**回执 changes 与订阅 changes 的权威分离**

| 来源 | 角色 |
| --- | --- |
| 订阅事件 `Subscribe.Changes` | 安装变更的唯一权威，前端据此落库 |
| 回执 `changes[]` | 仅作 ACK / 水位提示，不作为安装依据 |
| 幂等重放 | 不伪造新的 `changes`，不带新的时间戳 |

**Cursor 语义（`Subscribe.Changes`）**

| 规则 | 内容 |
| --- | --- |
| `nextCursor` 不透明 | 客户端不得解析，不得当水位使用 |
| 零事件 ≠ 已追平 | 必须核对权威 head 才算追平 |
| 游标失效 / reset | 前端明确行为：从快照冷启动或报错，不静默从头重放 |

**越权响应口径**

| 规则 | 内容 |
| --- | --- |
| 越权读 | 统一返回 404 + `reason=entity_deleted`，不用 403，避免资源存在性侧信道 |
| 权限判定 | 仍由 `Authorizer` 判；此处只统一响应形状 |

## 2. 消费方

| 消费方 | 现在怎么接 | canvas2 只给 | 说明 |
| --- | --- | --- | --- |
| `handler`（HTTP） | import `canvas` 根包 | `Read` + `Write` + `Subscribe` | 每个 endpoint 取最小接口，不持有三合一对象 |
| `project/adapters` | import `canvas` 根包 | `Read` | 项目侧只列画布、读标题与缩略信息 |
| `shortplay/persistence` | import `canvas/commands` | `Write.Apply` | 短剧回写走同一写核，`Surface=program` |
| `task`（回写） | import `canvas/commands` + `mediaversions` | `Write.Apply` + `Read` | 结果回写与不确定性收尾；`mediaversions` 并入节点字段，不再有独立包 |
| `task/canvasbinding` | import `canvas/commands` + `mediaversions` | `Read`（视图 + 提交视图） | 方向反转：它读画布、写 task，不再让 canvas 依赖 task |
| `task/canvasbinding/generate` | 同上 | `submission` 视图（`ref1..N`） | 归一在 canvas2，协议映射在 generation |
| `web` | 经 handler | 三个门面 | 不直连任何子包 |
| `agent` | 现在走 `agentadapter` | 预留 `Surface=agent` | **形状先定、实现后接**：冻结 op 形状与字段白名单（agent 面读视图按字段声明 `Readers` 裁剪，结构字段不下放）；工具目录、上下文组装与命令编排随 agent 重构批次落地，本批不建目录 |

约束：

1. 消费方不得 import `canvas2/node`、`canvas2/view` 等子包，只能 import 根包门面。
2. 每个消费方按需取单方法接口（Go 结构化接口），不共享一个「大 Service」。
3. `Surface` 只进回执与事件，用于区分写入来源，不作为权限依据；权限仍由 `Authorizer` 判。**字段级归属由字段声明的 `Writers` 判**（`02` §5），两者不是一回事：前者判"能不能写这块画布"，后者判"这个字段属于哪个操作面"。

## 3. 与外部能力包的边界

外部能力包会继续泛化，所以 canvas2 的端口**只收自有类型**：

| 端口 | canvas2 定义 | 外部实现 | 泛化后要改的只有 |
| --- | --- | --- | --- |
| `ModelCatalog` | `Capabilities(modelID)` | `logicalmodel` 模型目录与能力规格 | 适配器 |
| `ChangeSink` | `Publish(Change)` | `eventbus` / `eventsync` | 适配器 |
| `AssetResolver` | `Resolve(AssetRef)` | `assets`（DTO 留能力包；按 scope 查询归属由 assets 提供，scope 语义由调用处编排） | 适配器 |
| `Authorizer` | `Authorize(Principal, action, TargetRef)` | `identity` | 无（签名稳定）；读判定与写判定同属一条授权轴，不拆成两个方法 |
| `Store` | 字段行 CRUD + 事务 | `repository` | 仓储实现 |

能力包是供多个消费包共同使用的高层基座：消费端优先对齐能力包公开契约；能力不够时扩展能力包自己的 `api/` 合同与实现；能力包 DTO 留在能力包 `api/`，**不下沉 `foundation/`**（见 `docs/design/gen2/consumer-capability-alignment-2026-12-17.md`）。

禁止：

- 端口参数里出现 `task.Input`、`generation.Input`、`eventbus.Frame` 这类外部类型。
- canvas2 里出现「按消费方分支」的 switch（`if surface == ...` 只允许出现在回执标注，不允许改变写语义）。字段存在性与面可写性判断由 `node` 的字段声明纯函数查表完成，写核只编排。
- 把 `assets` 等能力包业务 DTO 下沉 `foundation/`；或在 `assembly/` 写翻译 / 投影 / TTL 缓存接线层。

## 4. 生成提交：归一在画布，映射在 generation

提交路径按 2026-12-12 定稿执行：

```
前端 → POST /tasks → task → worker → generation.Engine.Execute
```

画布不在这条写路径里，只提供两样东西：

1. `submission` 视图（只读）：`{ 内容草稿, 设定, ref1..N }`；
2. `Write.Apply` 用于把 `lastTaskId`、`status` 等运行态写回（`Surface=program`，只由回写调用）。

三段合同，边界在 `refs`：

```
canvas2 refs  :  槽位 / @ / 资产 → ref1..N（画布语义最后一站，见 07）
generation    :  ref1..N + settings + capability → provider payload
task          :  只存 ref1..N + 冻结 settings + fingerprint
```

冻结、`fingerprint`、wire payload 渲染由 `task` 提交链驱动 `generation` 完成（`generation` 不直接连接 canvas，只消费只读提交视图 / 任务快照），不回写画布。能力校验（数量、时长、比例）也在这一步做，失败即返回，不入队、不扣费；模型能力事实来自 `logicalmodel` 的能力规格。

它读到的 `SubmissionView` 里已经没有任何 `nodeId` / `slotId` / 连线 / 坐标，所以它没有机会把画布语义带进 `task`；反过来，`task` 也不可能靠字段名反推画布结构。

canvas2 不直接调用 `generation`、不认识 provider、不下载媒体；生成任务只经 `task` 提交（`前端 → POST /tasks → task → generation`）。`generation` 更底层，由 task / worker 驱动。

## 5. Agent 面（形状先定，实现后接）

`agent` 不是"以后可能有的枚举值"，而是与 `user`、`program` **同级**的第三个操作面：同一写路径、同一字段声明校验、同一回执与冲突语义。本批只冻结形状，不写实现：

- `Surface` 三方显式声明：`user` / `program` / `agent`；每个面能发什么 op、能写哪些字段由**字段声明的 `Writers`** 表达，不由写核分支表达。
- 一次工具调用 = 一条 `Command` = 一次 `Write.Apply`，带稳定 `OpID`、画布基准版本与各字段版本；一条 Command 内允许多节点字段写入（批量编辑就是多个 `fieldWrites`，不是另开通道）。
- agent 面读视图按 `Readers` 裁剪：结构字段（坐标、`locked`、`scopeId`）默认不进 agent 上下文；agent 要编辑某个结构字段，就在该字段声明里加入 `agent`。

继续缓：tool catalog 具体清单、上下文组装、审批闸门与读账本、以及**建立在 agent 操作面之上**的批量命令编排（`plan` / `execute` / `gate` 的运行时状态归 agent 侧，不留在 canvas 域）。本批不建 `surface/agent/` 目录、不建命令台账、不预留第二条写通道。这样 canvas2 不会因为 Agent 的形态未定而卡住，也不会先写一版再推翻。
