# 05 门面与对外消费

## 1. 三个门面

canvas2 对外只暴露三个接口，`facade.go` 里只有类型别名与聚合，不含逻辑：

`Read` 的两个方法分别落在两个包：`Canvas` 由 `view` 装配节点视图（所有读方共用），`SubmissionView` 由 `submission` 装配提交载荷（只有 `generation` 读）。两者不合并成一个包——一个面向 UI，一个面向提交，合起来会被两条方向相反的调用拉动。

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

`Command` 是唯一写形状：

```go
type Command struct {
    Surface      Surface // user | program | agent（agent 预留）
    OpID         string  // 幂等键
    BaseRevision int64
    Creates      []NodeCreate
    Deletes      []string
    Patches      []FieldPatch // {NodeID, Path, Value, BaseVersion}
    Slots        []SlotPatch  // 见 03
}
```

`Receipt` 返回 `revision`、`changes[]`、`conflicts[]`。**没有「整份保存」入口，没有「文档计划」入口。**

## 1.1 命令合同精确语义

> 补充（2026-12-14）：以下把 §1 的 Receipt / Subscribe 原则收敛为实现必须定死的语义；不新增门面形状，不推翻已有裁决。

**幂等 acceptance 判定**

| 情形 | 结果 |
| --- | --- |
| 同 `OpID` 且 `Command` 体一致 | 不重复写入，返回原回执（原 `revision` 与原 `changes[]`） |
| 同 `OpID` 但 `Command` 体不同 | 拒绝并返回 `operation_id_reused`，不静默当成功 |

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
| `agent` | 现在走 `agentadapter` | 预留 `Surface=agent` | **暂缓**，只保留枚举值与 surface 维度 |

约束：

1. 消费方不得 import `canvas2/node`、`canvas2/view` 等子包，只能 import 根包门面。
2. 每个消费方按需取单方法接口（Go 结构化接口），不共享一个「大 Service」。
3. `Surface` 只进回执与事件，用于区分写入来源，不作为权限依据；权限仍由 `Authorizer` 判。

## 3. 与外部能力包的边界

外部能力包会继续泛化，所以 canvas2 的端口**只收自有类型**：

| 端口 | canvas2 定义 | 外部实现 | 泛化后要改的只有 |
| --- | --- | --- | --- |
| `ModelCatalog` | `Capabilities(modelID)` | `generation` 模型目录 | 适配器 |
| `ChangeSink` | `Publish(Change)` | `eventbus` / `eventsync` | 适配器 |
| `AssetResolver` | `Resolve(AssetRef)` | `assets` | 适配器 |
| `Authorizer` | `CanWrite(Principal, CanvasID)` | `authz` | 无（签名稳定） |
| `Store` | 字段行 CRUD + 事务 | `repository` | 仓储实现 |

禁止：

- 端口参数里出现 `task.Input`、`generation.Input`、`eventbus.Frame` 这类外部类型。
- canvas2 里出现「按消费方分支」的 switch（`if surface == ...` 只允许出现在回执标注，不允许改变写语义）。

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

冻结、`fingerprint`、wire payload 渲染由 `generation` 的 `buildGenerationSubmission` 完成，它只读 canvas 门面，不回写画布。能力校验（数量、时长、比例）也在这一步做，失败即返回，不入队、不扣费。

它读到的 `SubmissionView` 里已经没有任何 `nodeId` / `slotId` / 连线 / 坐标，所以它没有机会把画布语义带进 `task`；反过来，`task` 也不可能靠字段名反推画布结构。

canvas2 不调用 `task`、不调用 `generation`、不认识 provider、不下载媒体。

## 5. Agent（暂缓）

只预留两件事，不写实现：

- `Surface` 枚举里的 `agent` 值；
- `Command` 对「一次多节点 patch」的支持（Agent 的批量编辑形态）。

tool catalog、上下文组装、审批与读账本等 `agent` 重构完成后再定，不在本目录展开。这样 canvas2 不会因为 Agent 的形态未定而卡住，也不会先写一版再推翻。
