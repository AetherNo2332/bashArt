# 画布与后端能力的职责边界

2026-12-16 · Slice 3 · 适用于 `modules/canvas`、其他消费业务包、能力提供方、装配层与前端联调。

**消费业务包内禁止任何直读直写，包括自有业务数据。** 画布定义业务规则、声明所需端口并编排调用。数据访问由包外提供方实现，`assembly` 负责注入。判断一段代码能否放进 Canvas，先看它是在决定一条画布操作的含义，还是在操作底层资源。

## 1. 先确定谁能接触数据

| 位置 | 可以做 | 禁止做 |
| --- | --- | --- |
| 消费业务包 `modules/canvas/**` | 校验命令，计算变更，调用注入的窄端口，使用返回的业务 DTO | 包内任何目录直接读写表、缓存、文件、对象存储、消息通道或外部服务。对 `canvas_*` 也无例外 |
| 包外画布持久化实现 | 通过专用端口提供一致快照、历史、版本比较与原子提交 | 把 SQL、数据库连接、事务句柄、ORM 实体或通用查询器交给消费方 |
| 通用能力提供方 | 在自身边界内执行授权、资源解析、计费、任务管理、事件追加等操作 | 为画布特判节点类型、直接更新画布表或绕过别的能力合同 |
| `assembly` | 构造依赖、适配类型、把端口接到提供方公开合同 | 在接线代码里写 SQL、拼 Redis 键、直接发频道、手写授权或补偿规则 |
| HTTP 与前端 | 调用公开业务入口，转换协议、管理连接和展示状态 | 绕过业务门面访问存储或总线，依据客户端传值决定身份、权限或费用 |

**端口必须限制操作本身。** 把 `Query`、`Exec`、`Get(key)`、`Set(key, value)`、裸 HTTP 客户端或任意 topic 发布器包装成接口注入，仍属于直读直写。只读查询、统计、历史追赶、批处理、故障补偿同样适用。缺能力时由提供方扩展合同和实现，消费方不得临时旁路。

**与旧文档的差异。** [AGENTS §3.2](../../AGENTS.md)、[Store 接入规范 §4](../design/gen2/store-adapter-onboarding-2026-12-16.md) 及[施工总图 Slice 3](00-overall-construction-map.md) 曾允许域内 `store/` 操作自有表。本次边界收紧后，`modules/canvas/store` 也不能保留直接 IO 实现。画布仍定义 `canvas_canvases`、`canvas_nodes`、`canvas_fields`、`canvas_commands` 对应的业务语义。持久化实现移出消费包，具体包路径、迁移归属和守卫调整待定。旧目录和既有 PR 仅用于定位迁移工作。

## 2. 两条调用链和一条通知链

```mermaid
flowchart TB
  UI[画布前端] -->|快照、命令、订阅| HTTP[Canvas HTTP API]
  HTTP --> C[Canvas Read / Write / Subscribe]
  C -->|Authorizer| Auth[身份与授权能力]
  C -->|专用持久化端口| P[包外画布持久化实现]
  P --> DB[(画布数据与命令历史)]
  C -->|ChangeSink 发布已提交变化| B[Event Bus]
  B -->|ChangeSource 订阅与回放| C
  C -->|已授权的 Change| HTTP
  HTTP -->|SSE| UI
  UI -->|提交生成| T[任务 API]
  T -->|经适配器读取提交视图| C
  T --> Task[Task]
  Task --> Worker[Worker]
  Worker --> G[Generation / Provider]
  Task -->|结果投递| W[画布回写适配器]
  W -->|Write.Apply · program| C
```

图中箭头表示调用或数据流。跨包 IO 边都经过端口和装配适配，图中省略了重复的适配器。原图可对照 [后端模块](https://github.com/AetherNo2332/bashArt/blob/2b4f20a4b56f85244938d30391215c7b41c09eb7/docs/build/diagrams/01-backend-modules.png)、[前端模块](https://github.com/AetherNo2332/bashArt/blob/2b4f20a4b56f85244938d30391215c7b41c09eb7/docs/build/diagrams/02-frontend-modules.png) 和 [写入与订阅](https://github.com/AetherNo2332/bashArt/blob/2b4f20a4b56f85244938d30391215c7b41c09eb7/docs/build/diagrams/03-write-subscribe-flow.png)。原图中的 Store 按第 1 节拆分。

### 编辑一个节点

1. 浏览器向 Canvas HTTP API 提交命令。服务端从可信会话取得 `Principal`，从路径取得画布 ID，浏览器入口固定为 `user`。`Surface` 不能授予权限。
2. Canvas 经 `Authorizer` 请求目标授权，再按字段声明检查 `Writers`、结构归属和版本。`user`、`program`、`agent` 共用 `Write.Apply`。
3. Canvas 提交带预期版本和操作标识的变更。包外提供方在同一事务内完成条件检查、节点与字段变更、画布版本推进和回执保存。相同 `opId` 同内容返回原回执，异内容返回 `operation_id_reused`。拒绝或幂等重放不产生新变化。
4. 只有已提交的变化可发布。HTTP 回执确认命令与水位。前端按 `Subscribe.Changes` 安装增量，即使 SSE 先于回执抵达也只应用一次。

### 在画布上点击生成

前端通过注入的任务端口调用任务 API，设计入口为 `POST /tasks`。提交适配器经授权读取 Canvas 的只读 `submission` 视图。Canvas 把槽位、`@` 和资产引用归一成 `ref1..N`，不调用 Task 或 Generation，不设 `TaskSubmitter`。

Generation 校验能力并冻结内容、设定、引用和指纹。Task 持有冻结事实并调度 Worker。结果由回写适配器用稳定 `opId` 调用 `Write.Apply(program)`，更新运行态和输出引用。回写失败由 Task 重投回写作业，不能再次请求上游生成。若用户已换选结果，旧任务按指针版本条件追加输出，不抢占当前选择。

依据见 [Canvas 模块图](../design/gen2/canvas2/01-module-map.md)、[门面与消费方 §1–4](../design/gen2/canvas2/05-facades-and-consumers.md) 和 [前端接入 §3](../design/gen2/canvas2/09-frontend-local-development.md)。

## 3. 功能缺口交给谁

| 功能 | Canvas 或前端负责 | 包外提供方负责 |
| --- | --- | --- |
| 打开画布、列出项目画布 | 项目侧经画布读门面取摘要，画布定义视图与生命周期语义 | 身份能力建立主体，授权能力判定目标访问和归属，持久化端口提供一致数据 |
| 创建、删除、拖动、批量编辑 | 前端做选区和几何预览，手势结束提交。Canvas 校验节点、字段、容器互斥和级联 | 持久化提供方原子应用变更，保存操作回执和版本 |
| 字段覆盖、撤销、历史 | Canvas 定义字段按服务端到达顺序覆盖、结构冲突及反向操作规则。前端保留草稿 | 持久化提供方按约束提交、读历史。事件回放不充当用户版本恢复 |
| 连线、槽位、引用 | 视觉线仅在前端。Canvas 校验槽位、解析引用、派生语义边，拒收 `edges` 写入 | Assets 解析可读资产及固定版本，提供元数据。Storage 负责对象访问 |
| 图片、视频、音频预览和下载 | Canvas 保存资产引用和输出选择，前端负责预览与播放 | Assets / Storage 校验访问、签发地址、读取媒体。画布不拼 URL、不下载媒体 |
| 切换模型、比例、尺寸 | Canvas 按模型能力决定设定保留或回退，维护 `sizeSource` | 模型目录与 Generation 提供能力事实和提交校验。能力不可用时显式失败 |
| 报价、提交、进度、取消、退款 | 前端经任务端口操作，画布仅展示回写的节点状态 | Task 管理受理、幂等、租约、状态、重试和结果投递。Billing 统一计价与账本写入 |
| 多端同步与断线恢复 | Canvas 定义 `Change`、授权范围、业务版本和恢复结果。前端管理订阅、草稿及安装 | Event Bus 提供持久追加、流隔离、单调序列、续传、回放和缺口报告 |
| Agent 修改画布 | Canvas 按 `Readers` 裁剪视图，按 `Writers` 校验命令 | Agent 负责上下文、工具调用和审批，经同一画布门面操作 |

## 4. API、Event Bus 和 SSE 如何对齐

HTTP API 面向调用方，Go `api/` 定义包的公开合同。SSE 是 HTTP 上的流式响应。前端只订阅授权后的业务流。下表对应 [PR #22 前端客户端](https://github.com/AetherNo2332/bashArt/blob/2b4f20a4b56f85244938d30391215c7b41c09eb7/web/src/services/api/canvas.ts) 的预期路径，未表示服务端已挂载。

| HTTP 入口 | 业务门面与返回值 | 关键约束 |
| --- | --- | --- |
| `GET /api/canvases/{id}` | `Read.Canvas`，返回快照与 `revision` | 约定能从该快照无遗漏续读的位置。空节点列表返回 `[]` |
| `POST /api/canvases/{id}/commands` | `Write.Apply`，返回 `revision`、`changes[]`、`conflicts[]` | 回执仅作确认和水位提示，不能二次应用增量 |
| `GET /api/canvases/{id}/head` | 经授权查询画布已提交的 `revision` | 具体读端口待对齐。禁止用事件流尾部代替业务水位 |
| `GET /api/canvases/{id}/changes?after=…` | `Subscribe.Changes`，经 `ChangeSource` 输出 SSE | 按账号和画布隔离。越权读与不存在统一 `404 / entity_deleted`，在打开流前判定 |

- **Canvas** 定义类型化 `Change` 和发布时机。授权结果决定可用范围，适配器映射到 `OwnerScope` 和命名流。不能信任请求正文中的 owner 或 topic。
- **Event Bus** 维护流内 `Sequence` 和不透明游标。提供持久日志、订阅、回放及显式缺口。禁止任意 topic、无类型载荷、命令派发、跨域编排和任务退避。单进程缓存或 Redis Pub/Sub 唤醒不能独立承担历史恢复。
- **传输层** 由业务 HTTP 入口管理会话、取消和连接。通用 SSE 适配复用 [sseframe](../../backend/foundation/sseframe/sseframe.go) 处理帧。业务包不自建协议，前端不另建总线。
- **前端** 只透传游标，不从中推算 `revision`。按连续且完整的业务变化推进已安装位置。遇到缺口停止推进，续读失败或收到 reset 时重新取快照或显式报错。零事件不能证明追平，需核对画布 head。

例如画布已提交到 105，事件流只发布了截至画布版本 103 的变化，客户端已安装到 102。此时读取流尾只能追到 103。即使连接正常也不能显示已同步到 105。这里的 103 表示事件载荷携带的业务版本，与总线序号没有数值等价关系。

依据见 [域包纪律 §6.3](../design/gen2/domain-package-discipline-2026-12-14.md) 和 [Canvas 合同 §1.1](../design/gen2/canvas2/05-facades-and-consumers.md)。

## 5. 实施差距与联调顺序

以下为 2026-12-16 的静态核对，按固定提交区分各自进度。

| 基线 | 可复用部分 | 仍需交付 |
| --- | --- | --- |
| [main · a34a36d](https://github.com/AetherNo2332/bashArt/tree/a34a36d9628039da0f375712f622e77129b7cb60/backend) | Identity、Assets、Billing、Generation、SSE 基础帧 | Canvas 业务接入、包外画布持久化、通用 Event Bus 及装配 |
| [PR #21 · 3e293e8](https://github.com/AetherNo2332/bashArt/tree/3e293e8e952a579081e1d66fe057ee8a60b06813/backend) | Task、Worker、Workbench 提交链 | 对接画布提交视图、目标授权、结果路由和回写。工作台路由不能直接替代画布接入 |
| [PR #22 · 2b4f20a](https://github.com/AetherNo2332/bashArt/tree/2b4f20a4b56f85244938d30391215c7b41c09eb7/backend/modules/canvas) | 读写、命令历史、前端客户端及订阅声明 | 移出包内 SQL 实现，补齐 HTTP、订阅与引用。替换[固定 KV 频道](https://github.com/AetherNo2332/bashArt/blob/2b4f20a4b56f85244938d30391215c7b41c09eb7/backend/assembly/canvas.go#L25)，处理[发布失败被忽略](https://github.com/AetherNo2332/bashArt/blob/2b4f20a4b56f85244938d30391215c7b41c09eb7/backend/modules/canvas/write/write.go#L423)的问题 |

### 需要先约定的合同

1. **持久化**。确定包外实现归属、专用查询和条件提交合同、迁移与守卫范围。以“读取授权快照、按版本提交变更、查询原回执”为能力粒度，不给消费包通用数据操作权限。
2. **提交后漏发**。持久化提供方需保留可恢复的提交事实，发布适配器经端口补发，Event Bus 约定重复追加的处理方式。复用命令历史或采用事务发件箱仍待选择。消费包不得扫描表补发。
3. **快照切换到订阅**。约定快照对应的续读位置、重复帧和批次 `final` 的处理，确保取快照与建立订阅之间的提交可追回。统一快照与增量的字段分组、字段版本、`unset`、空数组及错误体。

### 联调验收顺序

- [ ] **依赖边界**。消费包内无直接 IO、裸事务、通用查询器或跨域存储访问。替换端口实现无需改变画布规则。
- [ ] **文本编辑**。两个会话打开同一画布，编辑后都只安装一次。相同命令重放不增加版本，错误命令不产生事件，其他账号无法读取或订阅。
- [ ] **故障恢复**。覆盖提交后发布失败、跨实例重连、事件缺口、游标失效和切换账号。无静默丢失、错误推进或旧会话污染。
- [ ] **单图生成**。验证授权读取、引用冻结、报价、受理、资产落地和程序回写。重投回写不重复生成或计费，迟到结果不覆盖用户新选择。
