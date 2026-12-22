# 01 模块图与依赖方向

## 1. 包结构

```
backend/internal/canvas2/
├── node/        节点类型与字段声明（唯一声明源）+ 字段级写入与校验（FieldWrite / Validate）
├── view/        字段行 → 节点视图（读模型装配）+ 字段版本区间
├── slot/        槽位值模型：Kind/Label/Role/Source 四字段与 Parse/Encode（值形状）；Kind 取值词表归声明轴 `node`（本包按符号引用）
├── constraint/  参考/关联字段约束求值：按 node 声明 `Field.Ref` 求值的纯引擎（无 IO、无类型分支；2026-12-17 裁决新增）
├── edge/        连线投影（只读，不落库）
├── refs/        引用归一：槽位 + @ + 资产 → ref1..N（画布语义的最后一站；`@mention` 属引用归一轴，不作为独立能力轴——2026-12-23 裁决；落地为**包内文件级拆分**：`refs.go` 导出面 + `normalize.go` 归一轴 + `mention.go` @ 解析子集，**未**新建独立子包——提交 `a7d39686f`）
├── submission/  提交视图（只读）：内容 + 设定 + ref1..N，供 task 提交生成任务读取（canvas 不直接连 generation）；并先判该节点类型**是否承载生成提交**——不承载即以 `not_submittable` 拒绝（判据取自 `node` 声明表事实，非 `offers` 引用源能力，见 `02` §5.1 补记）
├── write/       提交内核：幂等、CAS、回执、变更集
├── read/        读面：文档、历史
├── port/        端口接口（model catalog / eventbus / assets / authz）
└── facade.go    三个门面的聚合出口（只有别名与接口，不含逻辑）
```

不设 `canvas2/agentadapter`：agent 面的 **op 形状先冻结**（`Surface=agent` 与 `user` / `program` 同级映射到同一 `Write.Apply`），工具目录、上下文组装与批量命令编排待 `agent` 重构完成后，作为 `canvas2/surface/agent` 适配接入，本批不建目录。

`view` 与 `submission` 保持两个包，不合并：`view` 装配节点视图（UI、`refs`、`submission` 都读），`submission` 装配提交载荷（只有 task 提交/冻结链读；canvas 不直接调用 generation）。合并后 `view` 会被两条方向相反的调用拉动，职责变糊；多一个包换一条清楚的不变式，值得。

## 2. 依赖方向

```
                 facade.go（别名 + 接口，不含逻辑）
        ┌───────────────┼────────────────┐
        ▼               ▼                ▼
     write            read          submission
        │               │                │
        │               ▼                ▼
        │           view               refs
        ▼               │                │
      slot ◄────────────┘          constraint ──► node, slot
        │                                │
        ▼                                ▼
      node ◄─────────────────────────────┘
        ▲
        │  edge（只读投影；write / refs 都不消费它）

     write / read / submission ──► port（接口） ◄── adapters（在 cmd/server 接线）
     写核另依赖 constraint（写后态一次批量求值；见 canvas-reference-constraint-module-2026-12-17.md）
```

硬约束：

1. `node` 只依赖 `model` / `identity` 这类 foundation 包，不依赖 canvas2 内其他包。
2. `view`、`slot`、`edge` 只向下依赖 `node`，彼此不互相 import（`edge` 同时要 node + slot 时，由调用方传入已解析的 slot，不反向依赖 `slot` 的实现）。`slot → node` 现已是**生产边**（槽位 Kind 词表归位声明轴，提交 `5fe0fca24`），登记条目在唯一真源 `backend/scripts/arch/dag.txt:63`。
3. `write`、`read` 可以依赖 `node`、`view`、`slot`、`refs`，但**不得依赖 `edge`**（投影不是写路径输入，也不是解析输入）。
3a. `constraint`（2026-12-17 裁决新增）只依赖 `node` 与 `slot`；`write` 额外依赖 `constraint`（纯门面边，写核不写规则）；`view` / `read` / `refs` / `submission` / `edge` 不 import `constraint`。细则见 `docs/design/gen2/canvas-reference-constraint-module-2026-12-17.md`。
4. `refs` 只依赖 `node` 与 `slot`：它是"槽位 → ref1..N"的唯一实现，不得 import `edge` / `view` / `write`（详见 `07`）。
5. `submission` 只能经 `refs` 得到引用，不得自己再解析一遍槽位或提示词里的 `@`。
6. 任何 canvas2 子包**不得** import `internal/task`、`internal/generation`、`internal/assets`、`internal/eventbus`、`internal/creationplatform`。
7. 持久化只经 `write.Store` / `read.Store` 端口，实现放 `adapters`，不在域包里写 GORM。

## 3. 端口

| 端口 | 方向 | 方法（canvas2 自有类型） | 现在谁实现 |
| --- | --- | --- | --- |
| `ModelCatalog` | 出 | `Capabilities(ctx, modelID) (Capability, error)` | `logicalmodel` 的模型目录与能力规格（模型内容唯一来源；`generation` 只消费规格做冻结） |
| `ChangeSink` | 出 | `Publish(ctx, Change)` | `eventbus` / `eventsync` |
| `AssetResolver` | 出 | `Resolve(ctx, AssetRef) (Asset, error)` | `assets`（DTO 留 `capability/assets/api`；按 scope 查询归属由 assets 提供、调用处编排 scope） |
| `Authorizer` | 出 | `Authorize(ctx, Principal, action, TargetRef) (Grant, error)` | `identity`（`authz` 纯类型下沉 `foundation/identity`，零适配直注） |
| `Store` | 出 | 字段行读写 / 事务 | `repository` |

没有 `TaskSubmitter` 端口：画布提交走 `handler → POST /tasks → task → generation`；canvas 后期只通过 `task` 提交生成任务，不直接连接 `generation`（`generation` 更底层，由 task / worker 驱动）；canvas2 不组装 wire payload。

## 4. 数据形态

| 表 | 角色 |
| --- | --- |
| `canvas_canvases` | 画布元信息 + `revision` / `epoch` |
| `canvas_nodes` | 节点身份与类型（`id`、`canvas_id`、`type`、`scope_id`、`version`） |
| `canvas_fields` | **唯一内容真源**：`(node_id, path, value, version)` |
| `canvas_commands` | 回执与幂等：`op_id`、`actor`、`surface`、`base_revision`、`status` |
| `canvas_assets_binding` | 资产槽位的版本钉住（可选，见 03） |

表前缀跟随域包名：模块是 `canvas`，前缀就是 `canvas_*`。"2.0"是代际称呼，不是持久化身份（施工计划 §2 已按此裁决）。本目录仍叫 `canvas2/` 只是历史目录名。

**没有 edges 表**，也没有 document JSON 列。视图每次由 `view` 装配；需要性能时装配结果进缓存，不回写数据库。

前端不持有画布数据，也不持有字段清单：`web/src/features/canvas/model/generated/node-declarations.json`
由 `node` 声明表生成（构建产物，不是数据表；生成链与陈旧检查见 02 §5.1）。

## 5. 与外部的关系

```
web ──HTTP──► handler ──► canvas2 façade ──► 域包 ──► port
                                                      ▲
agent（形状先定，通道后接）                             │
                                                      │
task / generation / eventbus / assets / authz ──► adapters
```

三个操作面同级：`user`（前端）、`program`（回写）、`agent` 都经同一 `Write.Apply` 写画布，差异只在各自声明的可写字段与词汇表。

- `handler` 只认 `facade` 暴露的三个接口，不 import 子包。
- `task`、`shortplay`、`project` 这些消费方也只认门面（见 05）。
- `adapters` 是唯一同时认识 canvas2 与外部能力包的地方，随外部能力包泛化而改，改动不进入域包。

## 6. 从 canvas1 的取用原则

| canvas2 包 | 来源 |
| --- | --- |
| `node` | 新写；字段清单可对照 `capability/builtin.go` 重排，不搬 Descriptor 结构 |
| `view` | 新写；只做"字段行 → 节点视图 + 字段版本区间"，不搬 canvas1 的 Document/快照差分 |
| `slot` | 新写（canvas1 没有统一模型）：槽位值模型 `Slot{Kind,Label,Role,Source}` 与解析（`slot.Parse/Encode`）；**Kind 取值词表归声明轴 `node`**（`node.SlotKind*` 常量 + `node.IsSlotKind`），本包按符号引用、不另写一份枚举 |
| `constraint` | 新写（2026-12-17 裁决）：节点参考/关联关系字段的声明驱动纯求值引擎；规则来自 `node` 的 `Field.Ref` / `offers`，替代 canvas1 `connection.Validate` + `references.reconcile` + 前端镜像的四处校验；写核在 `plan` 内调用，违规整条拒绝（见 `canvas-reference-constraint-module-2026-12-17.md`） |
| `edge` | 新写；`canvas/connection` 只作输入格式参考 |
| `submission` | 参考 `canvas/references` 的解析思路，新写；只产出视图，不做冻结 |
| `refs` | 新写：`references` / `connection` / `referenceBindings` / `MentionHost` 四处解析的替代品，产出 `ref1..N` |
| `write` | 参考 `commands/document_commit.go` 的 CAS 与回执语义，新写 |
| `read` | 参考 `canvas/user_data` 的读面形状，新写 |

明确不搬：`planner`、`upstream_pure.go`、`agentadapter/*`、`legacymigrate`、`references/migrate.go`、`storyboard` 行表逻辑。

## 7. 两个包不进入 canvas2：`materializer`、`mediaversions`

先说它们在 canvas1 干什么，再说为什么消失。

**`materializer`（约 1.4k 行）** 是"任务结果写回画布"的编排层，一个 `Materialize` 里同时做五件事：

| 它做的 | canvas2 归谁 |
| --- | --- |
| 持久化回写作业（`CanvasMaterializationJob`），崩溃后只重试命令、不重发 provider 请求 | `task` 控制面的作业与重试（画布只是被写的一方） |
| outputs 先注册成资产，再应用到画布 | `assets` 注册 + 一次 `Write.Apply`（`Surface=program`） |
| 媒体版本结算（调 `mediaversions`） | 节点 `outputs[]` / `currentOutputId` 字段 + CAS（见 `02` §2） |
| previs 场景结果写回 | 不做（previs 不在 canvas2） |
| 主机确认、结束"接单不确定"等待（`ResolveUncertainty`） | `task` 侧的提交确认，与画布无关 |

**`mediaversions`（约 900 行）** 维护节点的媒体版本：版本列表、`currentVersionId`、输出归属与几何、A→B→A 采用封锁，以及"节点被删了又用同一 id 重建"的纪元/代际双守卫。

canvas2 里它退化成一个数组字段加一条规则：`outputs[]` append 永远允许，改 `currentOutputId` 要带 `BaseVersion`，不一致就只追加。守卫的存在前提也消失了——canvas2 节点 id 不复用。

结论：**两个包都不保留，也不设等价物。** 它们服务的"文档 + 快照 + 版本结算"是一体的：一旦字段行是唯一真源、写回只是一次字段写入，这层编排就没有立足点。canvas2 里剩下的只有 `Write.Apply` 的幂等（`opId`）与 CAS，其余都在 `task` 与 `assets`。

同一逻辑也解释了为什么 `view` 不叫 `document`：canvas1 的 `document` 是"整份文档 + 差分 + 快照"的中心对象，canvas2 没有这个对象，只有字段行和由字段装配出来的视图。
