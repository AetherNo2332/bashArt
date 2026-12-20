# Slice 4 对齐：Agent SDK 2.0（Greenfield）

> 状态：设计对齐稿，先于代码。目标仓 `D:\DevProjects\bashArt-greenfield`；旧仓 `D:/DevProjects/pr10-agent-sdk-v2` 只读参考。
> 依据：`docs/greenfield/00-overall-construction-map.md`、PR12 `domain-package-discipline-2026-12-14.md` §6.4/§9.4、`01-slice-day0-and-w1a-spec.md`。
> 原则：不复制旧仓目录/依赖边；只复现行为与精度。Slice 1/2/3 未就绪前不改它们的包。

## 1. 已锁定边界

- Route A 绿地重写；后端五类顶层：`cmd/`、`assembly/`、`modules/`、`capability/`、`foundation/` + `migrations/`。
- 无 `bootstrap.Host`、`internal/service`、`handler/repository/model` 四大泥球、`platform` 治理壳、`canvas/agentadapter`。
- `cloud_agent_holding` 彻底弃用：每个模型步按预算直接预留，使用标准 `task`/`billing` 状态机。
- `CreationRun` / `creationplatform` / `/platform/v1` 不建；创意交互与点评由 Canvas 2.0 + Agent SDK 2.0 + `modules/critique` 承接。
- `ecommerce*`、`shortplay` 全体退役，不挂任何 agent tool/surface。
- 多实例无状态：审批账本、回执、消息队列、SSE 断线恢复全部 DB/Redis；禁止进程内可变状态（含 `ReplayWindow`）。
- 工具三平面：`foundation/toolapi`（纯契约）→ 归属包 `surface/agent/tools`（实现）→ `assembly/agent.go`（唯一装配清单）；`agent` 只做只读路由表、审计、能力快照、Run 生命周期。
- 面板管理 API 归 `capability/agent/surface/http`；跨域展示字段只经 `api/deps.go` 窄端口，由 `assembly` 注入；**不新增顶层 `surface/`**。
- Agent context 采用混合方案：`capability/agentcontext` 唯一 runner；`modules/<域>/surface/agent/context` 实现 `agentcontext.Provider`；`assembly/agent.go` 注册；纪律扩展 `surface/agent/{tools,command,context}`。
- `canvascommand` 最新定性（PR12 §9.4 更新）：是 **`agent` 操作面之上的命令组合层**（把批量命令拆成普通 op 经 `Surface=agent` 走 `canvas.Write.Apply` 同一条写路径）；**plan / execute / gate 运行时状态、审批闸门与断线恢复归 `agent` 侧**，域内只留声明形状与词汇映射（或若词汇亦归 agent 则域内不建 `command/`）。

## 2. 目标包树（Slice 4）

```text
contracts/
  agentprotocol/                 # Go/TS 唯一共享 JSON Schema：/internal-agent 帧、tool catalog、SSE 事件
backend/
  foundation/toolapi/            # Slice 1 已占位；本波只补契约，不建第二份
  capability/tools/              # 平台通用工具：time/search/file/workspace/http/memory
  capability/skills/             # skill 定义/版本/allowlist；只认工具全限定名
  capability/agentcontext/       # 唯一 Provider runner：接口/顺序/预算/去重；不 import modules
  capability/agentmemory/        # 长期记忆纯规则 + store
  capability/agentprofiles/      # 业务 Agent Profile 声明/校验
  capability/agentreceipt/       # 回执纯契约/投影（不写账本）
  capability/agent/              # Go Agent 运行时：session/message/run/approval/receipt/route/audit/snapshot
    api/{contract,deps,dto,errors}.go
    api/contracttest/
    facade.go
    module.go                    # New(api.Deps) (*Module, error)
    session/                     # 会话生命周期、首发送、续聊、归档/删除
    message/                     # 面板消息、队列、撤回、编辑/暂停
    run/                         # Run 创建/领取/事件/取消/审批
    approval/                    # DB 级审批账本
    receipt/                     # DB 级回执账本
    route/                       # 装配期只读 map[toolapi.Name]toolapi.Provider + 审计
    snapshot/                    # 运行/能力快照
    store/                       # DB/Redis 适配（唯一可开事务的位置）
    surface/http/                # 管理 API + SSE；跨域展示字段经 api/deps.go 窄端口，assembly 注入
  modules/drama/
    api/
    module.go
    surface/agent/tools/         # 剧集读工具（只读，不挂 shortplay）
  modules/critique/
    api/
    module.go
    surface/agent/tools/         # 创意点评工具（如需）
    surface/agent/context/       # agentcontext.Provider 实现；不拥有 runner
  modules/canvas/
    surface/agent/tools/         # canvas 工具
    surface/agent/command/       # 仅留声明/词汇形状（或为空位，运行时编排归 agent 侧）
  assembly/
    agent.go                     # 唯一装配清单：providers := []toolapi.Provider{...}
    agent_billing.go             # task/billing/agent 的注入
agent/                           # Node 22 TS Pi Worker（根目录）
  src/worker/{session,tools,model}.ts
  src/server.ts
  harness/TOOL_SCHEMA.json
```

> 待定：Go Agent 运行时放 `capability/agent` 还是 `modules/agent`。本文按 `capability/agent` 设计：它不拥有业务写入权，只做运行控制与路由；若最终裁定为 `modules/agent`，只改顶层目录，不改契约。

## 3. 核心契约

### 3.1 `foundation/toolapi`（Slice 1 已占位）

严格按 PR12 §6.4.3：`Name`、`Approval`、`Spec`、`CostHint`、`RunRef`、`PrincipalView`、`Call`、`Content`、`CostRecord`、`Result`、`ErrorClass`、`Provider`。
- `PrincipalView` 只是 auth 铸造后的转发载体；归属包 `Invoke` 仍要按 owner/租约/scope fail-closed 复核。
- `wire.go` 只放 `/internal-agent` 帧编解码；`contracts/agentprotocol` 放 JSON Schema，CI 与 `agent/harness/TOOL_SCHEMA.json` 逐字节比对。
- 不新增第二份工具名/工具 schema/路由表。

### 3.2 `capability/agent` 管理 API

对外只承诺 `api/`，面板管理面建议沿用旧 M0/M2 的三门面，但按新纪律重命名/收敛：

```go
type Sessions interface {
    List(ctx, ListSessionsRequest) (SessionPage, error)
    Get(ctx, SessionKey) (Session, error)
    History(ctx, HistoryRequest) (RunPage, error)
    Rename(ctx, RenameRequest) (Session, error)
    Archive(ctx, SessionKey) (Session, error)
    Delete(ctx, SessionKey) (DeleteResult, error)
}
type Messages interface {
    Send(ctx, SendRequest) (SendResult, error)       // 首发无 RunID；续聊带 SessionID
    Queue(ctx, SessionKey) (Queue, error)
    Withdraw(ctx, WithdrawRequest) (WithdrawResult, error)
    UpdateQueue(ctx, QueueUpdateRequest) (Queue, error)
    EditQueuedMessage(ctx, QueueEditRequest) (QueuedMessage, error)
}
type Runs interface {
    Get(ctx, RunKey) (Run, error)
    Subscribe(ctx, SubscribeRequest) (Subscription, error) // 数字 seq；终态关闭
    Decide(ctx, DecideRequest) (DecideResult, error)
    Cancel(ctx, CancelRequest) (CancelResult, error)
}
```

- `SendRequest` 只含 scope、可选 sessionId、idempotencyKey、text、有序 selections、模型/技能/预算/队列模式等现有字段；身份/定义绝不来自 wire。
- `DefinitionResolver` 仍是服务端端口；`canvas`/`platform` 未启用时返回 `scope_not_enabled`，不伪造定义。
- `Run` 含展示字段（model/skills/permissionMode/canvasId/dramaEpisodeId/eventCount/cleanupPending/approval/latestSeq），事件不内嵌；SSE 是唯一事件源。

### 3.3 `contracts/agentprotocol`

- `/internal-agent` claim/renew/cancel/snapshot/model-step/tool-batch/tool-advance/compaction/events 帧的 JSON Schema。
- Go 与 TS 共用；`scripts/export-agent-tool-schema` 离线导出 `agent/harness/TOOL_SCHEMA.json`，零 DB/零 Host。
- 破坏性变更才 bump SchemaVersion；纯新增不 bump。

## 4. 工具三平面与装配

1. **契约平面**：`foundation/toolapi` 纯类型 + `contracts/agentprotocol` schema。
2. **实现平面**：
   - 平台通用：`capability/tools`（`Tools() []toolapi.Spec` + `Invoke`）。
   - 业务域：`modules/<domain>/surface/agent/tools`（与 `command/` 同级，互不 import）。
   - `capability/skills` 只存 skill 定义/版本/allowlist，工具以全限定名字符串引用。
3. **装配平面**：`assembly/agent.go` 显式 `providers := []toolapi.Provider{platform.New(...), dramaTools.New(...), canvasTools.New(...)}`；`capability/agent/route` 在装配期构建只读 `map[toolapi.Name]Provider`，之后只读。
4. **运行期**：worker 只带 run 租约回调 `/internal-agent`；`agent` 按工具名路由 + 审计；实际执行/身份校验/配额/写路径在归属包。
5. **禁止**：`init()`、可写全局 map、目录/插件扫描、agent 内实现工具、归属包 `api/` 导出工具类型、skill import 域代码、第二份 catalog、进程级可变 catalog。

## 5. 计费与生命周期（无 holding）

- **每个模型步**：`agent/run` 在调用上游前通过 `capability/task` 创建/领取一个标准任务，`capability/billing.Quote/Reserve` 直接预留该步预算；上游返回后 `Settle`；失败/取消按 `Refund`。不再有首步占位、`holding` 状态、置换校验。
- **LLM token 成本**：`agent` 持有上游连接与 usage，调用 `billing` 记账；业务域/工具不自算账本。
- **工具资源成本**：归属包在 `Result.Cost` 提供金额与归属，`billing` 落账；归属包不写账本。
- **生命周期**：`task` 拥有幂等键、租约、状态机、重试/取消、结果路由；`agent` 只消费其 `api/`，不自建 op/lease/cancel 表。
- **订单**：15m 滞留告警、40m 自动退款/管理核查门槛由 `billing` 统一；`income` 含 `payment_topup`/`referral_commission`。

## 6. 会话、队列、SSE、审批、回执

- **首发送**：一个事务写会话（仅首发）、队列控制行、首条消息、去重键；提交后才调度；不创建 Run。
- **续聊**：按持久 SessionID/定义绑定；旧会话保持原定义，不静默重绑。
- **队列**：面板消息 `kind='panel'`；编辑/暂停/撤回/提升均 revision CAS；暂停后 claim 必须原子拒绝，除非显式 promoted。
- **SSE**：`foundation/sseframe` 编码；游标为数字 `seq > after`；初始/更新/终态 `run_snapshot`；终态关闭；`Last-Event-ID` 严格续读。
- **审批/回执**：DB 级 `ApprovalLedger`/`ReceiptJournal`；键绑定 run/operation/target/定义/工具版本/owner/call hash；写工具先 intent 后副作用；恢复先 `Pending()` 再重派发；跨账号拒绝。
- **多实例**：所有队列/审批/回执/SSE 状态落 DB/Redis；禁止 `ReplayWindow`/进程内 map。

## 7. Canvas 2.0 / Drama / Critique

- **Canvas 2.0**：`modules/canvas` 拥有 `Read/Write/Subscribe` 三门面；切模型保留/回退在写核（`write`+`node`）完成，能力不可用 `capability_unavailable`，持久化 `settings.sizeSource`；Agent 只消费写核回执 `changes[]`（`reason=capability_reconcile`），不自建默认表/回退逻辑。
- **Canvas tools**：`modules/canvas/surface/agent/tools`；读/写/布局/资产绑定按 `toolapi` 归属；写工具审批 gate 在 canvas 写核/归属包。
- **Canvas command**：只预留 `modules/canvas/surface/agent/command/`，与 `tools/` 同级、互不 import；本波不写词汇/审批实现。
- **Drama**：`modules/drama` 消费 `task`/`billing`/`assets`/`canvas` `api/`；工具在 `surface/agent/tools`；无 shortplay 逻辑。
- **Critique**：`modules/critique` 承接点评/创意交互；工具/上下文按同一三平面接入。

### 7.1 Critique 与 Canvas 2.0 的边界背景

**产品形态（旧方案证据，只读参考）**：`ai-art-critique-solution.md` 把“AI 审美批改”定义为画布里的视觉质检员：输入图片 + 可选创作意图，输出结构化批改报告、问题位置和下一步修改动作；默认不改原图，第一版不做修正版生成、不部署本地 grounding 模型、不新建队列/DB/后端服务。当前实现是前端多阶段 pipeline（Scene Router + 4 个窄 Reviewer + Aggregator + Grounding + Verification + Prompt Writer，最多 9 次模型调用）。

**Canvas 2.0 契约（PR11 §05）**：

```go
type Read interface {
    Canvas(ctx, p identity.Principal, canvasID string) (View, error)
    History(ctx, p identity.Principal, canvasID string, cur Cursor) (Page, error)
}
type Write interface {
    Apply(ctx, p identity.Principal, cmd Command) (Receipt, error)
}
type Subscribe interface {
    Changes(ctx, p identity.Principal, canvasID string, cur Cursor) (<-chan Change, error)
}
```

`Command` 带 `Surface`（`user|program|agent`，agent 暂只预留）、`OpID`、`BaseRevision`、`Creates/Deletes/Patches/Slots`；`Receipt` 返回 `revision`、`changes[]`、`conflicts[]`，没有整份保存/文档计划入口。`Surface` 只标注来源，不是权限；权限仍由 Authorizer 判。

**边界建议**：

| 关注点 | 归属 | 禁止 |
| --- | --- | --- |
| 图片/资产读取 | `capability/assets` + `modules/canvas.Read` | critique 自己拼 URL、读 canvas store、直接解析节点内部 |
| 批改报告/问题/版本 | `modules/critique` 自有 store（报告、输入指纹、rubric 版本） | 写进 canvas 节点内部字段或第二套节点模型 |
| 画布标注/修正建议落图 | 仅经 `modules/canvas.Write.Apply`（`Surface=agent`，写工具审批） | critique 直接改 canvas node/slot/edge；绕过 approval gate |
| 模型调用 | `capability/generation`/`provider`（现有云端多模态/grounding 能力） | critique 自建第二套模型客户端/渠道表/计价 |
| Agent 工具 | `modules/critique/surface/agent/tools`（只读报告、发起批改、生成建议） | 工具实现在 `capability/agent`；工具名/schema 在 critique `api/` 导出 |
| Agent 上下文 | `capability/agentcontext` 唯一 runner + `modules/critique/surface/agent/context` 实现 `agentcontext.Provider`；`assembly/agent.go` 注册 | provider 自己跑 runner/排序/预算；`agentcontext` 反向 import modules；provider 直接 import canvas/critique 内部；页面传 owner/session |

**对齐时点**：

1. **S4.0（现在）**：冻结 `modules/critique/api` 的窄端口 `CanvasReviewSource`（读 `View`/资产/历史）与 `CritiqueStore`，只用 fake 实现；不 import canvas 内部。
2. **Slice 3 结束、Canvas 2.0 `api/` 冻结后**：在 `assembly/agent.go` 把真实 `canvas.Read`/`assets` 注入 critique；若 critique 只做图片批改，可提前用 `assets` + `generation` 并行，不依赖 canvas。
3. **S4.3 工具装配前**：确定 critique 的 context provider 落点（见待裁定 #4），并完成 tool schema/审批 gate 对齐；此时才允许接入 canvas 标注写路径。
4. **S5**：画布节点/弹窗/报告 UI 接入；不在 Slice 4 写前端。

**风险**：把 9 次前端模型调用迁到后端会改变成本/延迟与流式体验；Grounding 仍是模型自报坐标，需要独立复核/降级为 global；批改报告版本与输入指纹必须持久化，否则图片变化后无法判断报告过期。第一版不建议新建独立队列/服务，先复用 `task`/`generation` 的普通任务。

- **退役**：`ecommerce*`、`shortplay`、`creationplatform`、`/platform/v1`、旧 `canvas/agentadapter` 不建、不挂。

## 8. 旧 M0–M6 资产处置

| 旧资产 | 处置 |
| --- | --- |
| `agent/management` DTO/三门面/错误/游标 | **行为参考**，重写为 `capability/agent/api`；不复制包路径 |
| M1 会话/队列/首发事务、v123 会话表 | **行为参考**；新仓用新 migrations/表，按新 schema 重建 |
| M2 可信身份/定义解析/生命周期 | **行为参考**；改为 `capability/identity` + `capability/agent`，不 import 旧 authz |
| M4 `sdkapp` RunStarter/Executor/ProviderTurn/审批回执 | **行为参考**；新仓放 `capability/agent` + `capability/tools` + `capability/agentreceipt` |
| M6a 持久审批/回执、worker、dispatcher、ProviderTurn | **行为参考**；DB 表/队列/恢复逻辑重写进 `capability/agent/store` |
| M6b 短剧只读 adapter/兼容定义/回退 | **行为参考**；新仓 `modules/drama/surface/agent/tools`，不保留旧回退分支 |
| M6c Run DTO/SSE/队列编辑/删除清道夫/scope_not_enabled | **行为参考**；新仓重写；未提交的 janitor/claim 修复也作为行为参考 |
| Worker 三块 `worker/{session,tools,model}` + guard | **可直接迁移布局**到新仓 `agent/src/worker`；guard 改为新仓 `scripts/arch` 规则 |
| `bootstrap.Host`、`handler/service/repository/model`、`canvas/agentadapter`、`platform`、`creationplatform`、`holding` | **丢弃**，不迁入 |
| `ecommerce*`、`shortplay`、`previs/director`、`materializer/mediaversions` | **丢弃** |

## 9. 验收门禁（Slice 4）

- 每包独立 `go build ./... && go test -race ./...`；`scripts/arch/` 零豁免全绿；无 baseline/skip/todo。
- `contracts/agentprotocol` 与 `agent/harness/TOOL_SCHEMA.json` 逐字节 CI 比对；skill 工具名装配期解析。
- 真实 Pi Worker + 确定性模型：面板首发无 Run → 排队 → Worker 领取 → 模型步 → 工具 → 审批 → 回执 → 计费 → 终态；断线重连/晚到事件/跨账号/重复批准/重启恢复。
- 多实例：两个 backend 实例 + Redis/DB，审批/回执/队列/SSE 不依赖单机内存。
- Canvas2/08：切模型能力不可用 fail closed，`sizeSource` 持久化，Agent 只消费回执。
- 无 `cloud_agent_holding`、无 `CreationRun`、无 shortplay/ecommerce agent surface。

## 10. 施工顺序（依赖）

- **S4.0（现在可做）**：与 dsh 对齐 `foundation/toolapi` + `contracts/agentprotocol` 契约；只写文档/契约，不改 Slice 1 实现。
- **S4.1**：`capability/agent` api/store/session/message/run/approval/receipt/route/snapshot + contracttest。
- **S4.2**：`agent/src/worker/{session,tools,model}` + `contracts/agentprotocol` 帧 + schema 导出。
- **S4.3**：`assembly/agent.go` 显式 providers；`capability/tools`、`capability/skills`、`modules/drama/surface/agent/tools`、`modules/critique`。
- **S4.4**：按步 task/billing、SSE 终态、队列编辑/暂停、删除清道夫、canvas2/08 回执消费。
- **S4.5**：真实跨进程验收 + 多实例 + 制品 CI + 全量 arch。

## 11. 已裁定 / 待裁定

已裁定：

1. Go Agent 运行时放 **`capability/agent`**。
2. 每模型步一个 **task**，直接按步 `billing.Reserve/Settle/Refund`。
3. `capability/agentmemory` 持久化**并入 agent store**，不单建 memory 存储层。
4. `modules/critique` 的边界背景与对齐时点见 §7.1：S4.0 只冻结 `CanvasReviewSource`/`CritiqueStore` 端口；Slice 3 Canvas2 `api/` 冻结后、S4.3 工具装配前接真实 Canvas Read/Write。
5. 面板管理 API 归 `capability/agent/surface/http`；跨域展示字段只经 `api/deps.go` 窄端口，`assembly` 注入；**不新增顶层 `surface/`**。
6. Critique context 采用混合方案：`capability/agentcontext` 唯一 runner；`modules/critique/surface/agent/context` 实现 `agentcontext.Provider`；`assembly/agent.go` 注册；纪律扩展 `surface/agent/{tools,command,context}`。
7. Critique 的批改报告/输入指纹归 `modules/critique` 自有 store；canvas 节点只允许保存不透明 `reportId` 引用（如 UI 需要），不保存报告正文/JSON；报告按 source version + input fingerprint + rubric version 版本化。

仍待裁定：无（Slice 4 边界已全部裁定）。

## 12. 与 dsh 的协作

- Slice 1 正在实施 `foundation/toolapi`、`capability/identity/billing`、`scripts/arch`；本稿只冻结契约，不改其实现。
- Slice 4 开工前需要 Slice 1 的 `foundation/toolapi`/identity/billing 与 Slice 2 的 `task`/`generation` 可用；在此之前只做契约/设计/测试骨架，不写依赖实现。
- 旧仓 M6c 的两个未提交修复（停用账号清道夫、pause/claim 竞态）作为行为参考，新仓实现时直接按新契约重写，不 cherry-pick 旧目录。
# R02b 归属变更（2026-12-17，已实施）：本文的 `capability/agent` Go 运行时、`/internal-agent` 帧与 `agentcontext` 唯一 runner 归属已被 [04-r02b-agent-worker-process-migration.md](04-r02b-agent-worker-process-migration.md) 取代。现行：Node/Pi Worker 独占 Agent 管理/调度/12 表存储，Go 只保留 `/agent/*` 网关与 `/internal/platform/agent/v1/*` 平台权力；旧包与帧路由已退役。
