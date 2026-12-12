# 通用业务域事件总线：门面 + 实现子模块 + 契约规则 + 架构守卫（提案）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：「后端至少有 4 处各写一遍 SSE 游标」与 `app/task_text_stream.go`、`app/agent_wake_notify.go` 路径；`internal/app` 已删除，`eventbus/frame` 现由 6 个 handler 文件消费，API 为 `WriteSSE`/`NewSSEWriter`/`ReadCursor`（无 `WriteComment`）。
> 已过时：`canvas-realtime-client.ts` 等裸连接示例；现由 `services/event-bus/{sse,ws}-transport` 统一，`eslint` 禁裸 `EventSource`/`WebSocket`。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 2026-12-05。状态：**只读侦察 + 可评审提案**，未改生产代码、未提交、未 push。
> 基线 HEAD `f840ae65b`（`replay-4ai-base`）。方法：3 路只读子 agent（后端推送形态 / 前端契约 / 守卫机制）+ 主 agent 交叉复核；codegraph 已 sync（373 文件变更），用 `query/explore/callers/impact` 辅助取证。
> 用户构想（本文要验证并收敛）：事件总线不只 canvas 用，ecommerce/drama 等都能用；总线立门面、下挂 SSE 等实现子模块；把业务域前后端信息交互按总线规则固定下来，配架构守卫让新业务域包开发更规范简单。

> **施工状态回填（2026-12-06）**：本文档作为 PR189 侦察基线纳入施工（施工合同 §1 PR189 行：「已合并文档不等于已实施」；合同入库文档 `pr189-implementation-contract.md` §11 登记为 R4）；头部「**只读侦察 + 可评审提案**」状态措辞按原文保留。本提案尚未经 E0 契约裁决落库定稿，引用本文 §1–§3 草案须先过施工合同对应阶段的审查与独立复审。
>
> **双基线**：原侦察基线 HEAD `f840ae65b`（`replay-4ai-base`）不在本仓库对象库中，本机无法复核，仅作历史基线登记。现施工基线为 `6a19bbe6a31d24ab56f75b7bada559a4d99f4005`（分支 `codex/pr189-implementation`；根 `VERSION` 现值 `v1.8.3(1b6d378)`）。
>
> **回填裁决登记（来源=PR189 施工合同；编号对应合同入库文档 §11 裁决登记）**：
> ① Agent wake 纳入/排除冲突统一为**本轮排除**——§0 第 3 条、§2 前端红线、§3 反模式警告中「不碰 Agent 事件体系」的红线表述原样保留；§1 表中 wake SSE「是（订阅层）」的归类按本裁决以排除为准执行（来源：合同 §7；合同 §4 并规定通用事件层不解释 Agent wake；入库文档 §11 登记为 R1）。
> ② 确认水位至少含 canvasId、documentEpoch、eventSeq、revision 四要素，收到通知只更新目标水位、投影完整安装后才推进确认水位（来源：合同 §6）；游标在通用层为不透明值，canvas revision/eventSeq 与 task 文本 sequence 的含义由各域定义（来源：合同 §4）——本文 §1 Envelope 草案与 §2 Cursor/契约草案定稿时以此为准（入库文档 §4/§6 固化同一语义，Envelope 完整字段表待 D1 确认）。
> ③ B6 字节冻结**已退役，不复活**，行为合同继续测试；本文相关排除表述原样保留（来源：合同 §7；入库文档 §11 登记为 R2）。
>
> **后续施工**：按施工合同入库文档 `docs/design/pr189-implementation-contract.md` 的 §9 阶段表（D0–D5）施工与独立复审（来源：施工合同 §8 阶段划分；入库文档 §9 阶段表与 §9.3 独立复审纪律，D0 文档亦须复审，§11 登记为 R3）；§0/§2/§3/§5 红线表述（不碰 Agent 事件、不造第二 route、既有 post-commit notifier 为单条业务发布路径）原样保留。

## 0. 结论先行

**可行，但要收窄抽象边界**：能统一的只有**根能力**（传输帧 / 游标续传 / 订阅与扇出 / scope / 去重 / 心跳 / 埋点）；**业务语义**（事件名、payload 结构、post-commit 事务语义、AI delta 流、Agent wake）必须留在各域包，不能塞进门面。若把语义也吞掉，会与已定稿的统一 CRUD `Receipt.Changes` 单条投递 route 冲突，等于造第二套 route。

三条支撑事实：
1. **重复真实存在**：后端至少有 4 处各写一遍 SSE 游标（`routes.go:298-383`、`agent.go:456-532`、`agent_wake_stream.go:24-153`、`ecommerce_agent_stream_routes.go:15-89`）；前端至少 5 处各写一遍退避/watchdog/scope key（`canvas-realtime-client.ts:100,201`、`agent.ts:263,390`、`sdk/agent/client.ts:164,246`、`task-center.ts:289`、`canvas-sync-polling.ts:41`）。codegraph：`observeGenerationTaskStatus` impact=33、`subscribeCanvasRealtime` impact=13、`getActiveUserScope` impact=396——事件名与 scope 散落是模块化收益的直接证据。
2. **守卫机制成熟可复用**：`architecture/package_roles.go:5-37`（新包登记角色）、`check.go:309-332`（AST fileFindings）、`baseline.json` + `baseline_changes.go:29-66`（存量"只删不增"冻结）、`canvas_s1_contract_test.go:45-95`（AST 字符串/SelectorExpr 扫描 + 目录白名单先例）已具备落地一条新守卫的全部零件。前端 `web/eslint.config.js` 可用 `no-restricted-syntax` + 自定义规则；`web/src/lib/event-bus/`、`web/src/services/event-bus/` 目前不存在，是干净新建。
3. **不碰的红线**：Agent SSE/wake 与 B6 保护带（已退役、改行为测试兜底，见 `canvas-sync-three-surface-facade-view.md:71`）排除；`Receipt.Changes` 仍留 `canvas/commands → notifier` 单条 route，总线只做投递通道。

## 1. 后端：多域推送形态归类（子 agent A）

| 推送点 | 文件:行号 | 归类 | 纳入总线 | 重复能力 | codegraph 证据 |
| --- | --- | --- | --- | --- | --- |
| agent 运行 SSE | `handler/agent.go:456-532` | a+b（token 流+事件） | 仅 event；snapshot 不入 | 游标/心跳/写帧 | `taskTextEventCursor→registerAgentEventStreamRoute` |
| task 文本 SSE | `handler/routes.go:171-205,298-383` | a（token delta） | 是（传输层） | 游标/去重/心跳 | `taskTextEventCursor→RegisterTaskRoutes`；`streamTaskTextEvents→CachedTaskTextReplay` |
| delta 批量落库 | `app/task_text_stream.go:14-90`、`cloud_agent_stream.go:15-82` | a | 源，不是总线 | 批量/降级 | `newCloudAgentStreamPublisher→taskTextStreamPublisher` |
| wake SSE + hub | `handler/agent_wake_stream.go:24-153`、`app/agent_wake_notify.go:23-260` | c（唤醒信号） | 是（订阅层） | scope/订阅/水位/溢出 | `firstAgentCursor→agentWakeStream`；`agentWakeStream→AgentWakeSubscription` |
| 电商 agent SSE | `handler/ecommerce_agent_stream_routes.go:15-89` | a/c | 仅传输 | 心跳/取消 | `registerEcommerceAgentStreamRoutes→GenerateEcommerceAgent` |
| canvas WS/changed | `canvas/realtime.go:48-61,158-194,234-334`；`repository/canvas_change_notifications.go:28-100` | b（状态变更） | 是（扇出层） | Redis 扇出/会话/去重 | `CanvasChanged→PublishCanvasChange→publish`；`RecordCanvasChange→commitCreateDocument` |
| 自定义/系统代理 | `handler/custom_proxy.go:135-149,211-239`、`system_proxy_stream.go:30-70` | d（上游透传） | 否 | 仅 flush/限流 | `proxySystemRequestPath→streamSystemProxyResponse` |
| drama/电商下载 | `handler/drama_routes.go:32-43`、`ecommerce_skill_catalog_routes.go:13-38` | d（文件流） | 否 | 仅 flush | `registerDramaExportRoutes→streamDramaArchive` |

归类说明：**a=AI token 增量流、b=业务状态变更事件、c=唤醒/控制信号、d=上游透传或文件流**。只有 a/b/c 的部分机制值得进总线，d 完全排除。

### 门面接口草案（`backend/internal/eventbus/`）

> **已被实现取代（2026-12-11）**：本节草案的 `Scope{Type,ID}` 与缺 `Revision` 的 `Envelope` 已作废。实际契约见 `backend/internal/eventbus/contract/types.go`：`Scope{User,Domain,ID,Epoch}` + `Envelope{ID,Type,Scope,Seq,Revision,Payload}`；规范说明见 `docs/design/event-layer-contract.md` §3。

```go
package eventbus

type Scope struct{ Type, ID string }
type Envelope struct {
    ID, Type string
    Scope    Scope
    Seq      int64
    Payload  json.RawMessage
}
type Publisher interface { Publish(ctx context.Context, env Envelope) error }
type Subscriber interface { Subscribe(ctx context.Context, s Scope, after int64) (<-chan Envelope, func(), error) }
type EventBus interface { Publisher; Subscriber }
type Transport interface {
    ServeSSE(http.ResponseWriter, *http.Request, Subscriber)
    ServeWS(http.ResponseWriter, *http.Request, Subscriber)
}
```

实现子模块边界：SSE 管帧格式 / `Last-Event-ID` / 心跳；WS 管 room / ping / 自源过滤；Redis 管跨实例扇出。域语义留域包。

**关键约束**（子 agent A 亲核）：
- post-commit 语义必须走 `canvas_change_notifications.go:84-100` + `app/service.go:189-192`，事件不能在事务未提交时发出；
- task 回放缓存是进程级（`text_replay_cache.go:17-51`），canvas 才用 Redis（`realtime.go:234-248`）——总线要同时支持两种扇出，不能强制 Redis；
- 两种游标优先级不同：`routes.go:298-320` 取 max，`internal_agent.go:456-464` header 优先——门面必须显式定义游标合并策略，不能默认统一；
- 按 `AGENTS.md:61-65`，新包登记 `eventbus: domain` 于 `package_roles.go:5`，handler 仅经 `service/aliases_eventbus.go` 再导出。

## 2. 前端：统一契约可行性（子 agent B）

| 域 | 事件 client 文件:行号 | 传输 | 游标/去重/scope | 散落重复点 | codegraph 证据 |
| --- | --- | --- | --- | --- | --- |
| canvas | `services/canvas-realtime.ts:5-39`；`canvas-realtime-client.ts:60-250` | WS | 无 cursor；`revision>state.change.revision`；`keyFor=JSON.stringify([scope,canvasId])`；1008 停连 | 45s watchdog、`500*2^n` 退避、changes 解析不消费 | `createCanvasRealtimeClient` impact=13；`subscribeCanvasRealtime` 3 生产调用 |
| agent | `services/api/agent.ts:238-397`；`sdk/agent/client.ts:142-252` | SSE fetch | `?after`+`Last-Event-ID`；`runId+seq>cursor` | SSE parser 两套、退避/重试两套 | `consumeTaskTextStream` impact=7、callers=agent/task |
| task | `services/api/task-center.ts:243-344,531-624` | SSE + 轮询 | `?after`；`sequence>lastEventId`；`entry.scope` | 订阅退避 `2s*2^n`、终态再 GET | `createGenerationTaskSubscriptionService` callees=9/impact=4 |
| ecommerce | `services/ecommerce-session.ts:18-41,73-90`；`pages/ecommerce/index.tsx:644` | 本地 Set + REST | 无 cursor；scope 入参；revision 比较 | 无 SSE client | `subscribeEcommerceWorkspace` impact=5 |
| drama/shortplay | `pages/projects/detail.tsx:108`；`api/drama-agent.ts:6`；`conversation-controller.ts:915` | 复用 Agent SDK + task | 无自有 client | 域内无独立游标 | `getActiveUserScope` impact=396 |
| 通用通知 | `generation-completion-tracker.ts:6-60`；`generation-success-notifier.tsx:109-132` | EventTarget/Set + 10s 轮询 | `announcedTaskIds`+scope；600ms 合批 | `wallet:updated` 12 处派发 | `observeGenerationTaskStatus` impact=33 |

### 契约草案

```ts
type Scope = { user: string; domain: "canvas"|"agent"|"task"|"ecommerce"|"drama"|"notify"; id?: string; epoch?: string };
type EventEnvelope<T=unknown> = { type: string; scope: Scope; eventId: string; seq: number; revision?: number; payload: T };
type Cursor = { seq: number; revision?: number; eventId?: string };
interface EventBusClient {
  subscribe(s: Scope, type: string, h: (e: EventEnvelope) => void): () => void;
  unsubscribe(s: Scope, type: string, h: (e: EventEnvelope) => void): void;
  replaySince(s: Scope, c: Cursor): Promise<void>;
  getCursor(s: Scope): Cursor;
}
const scopeKey = (s: Scope) => JSON.stringify([s.user, s.domain, s.id ?? "", s.epoch ?? ""]);
// SSE 子模块：after/Last-Event-ID/45s watchdog/退避；
// WS：连接保活+revision 单调+replay；
// EventTarget：同标签 Set/CustomEvent，禁止伪装成跨标签可靠传输。
```

目录落点（`AGENTS.md` §3 前端）：门面/类型/纯 normalize 放 `web/src/lib/event-bus/`，SSE/WS/EventTarget 副作用放 `web/src/services/event-bus/`。两目录当前不存在，干净新建。

**前端红线**：
- `Receipt.Changes` 后端已发（`canvas/realtime.go:180-192`）、前端解析却不消费（`canvas-realtime-client.ts:14,166`）、仍按 revision 拉全量（`user-data-sync.ts:449-452`）——总线可承载 changes，但**业务合并规则不进门面**（这是上一份性能报告 P0 的前置条件）；
- Redis publish 失败仅告警（`canvas/realtime.go:245-247`），客户端靠轮询兜底——这是**协议缺口**，总线规则应要求"扇出失败必须可检测 + 可 replay"，否则仍要轮询；
- 账号切换需统一失效：canvas 关连接（`canvas-realtime.ts:18-22`）、task abort（`task-center.ts:307-311`）、Agent transport 守卫（`agent-panel-host.tsx:41-54`）、资源 generation+scope 校验（`resources.ts:422-425`）——`scopeKey` 必须纳入 epoch/generation。

## 3. 架构守卫设计（子 agent C）

可静态判定的规则（AST / ESLint 信号），语义正确性只能靠契约测试：

| 规则 | AST/ESLint 信号 | 判定性 | 存量豁免 | 依据 |
| --- | --- | --- | --- | --- |
| 域包/后端推送入口必须经门面 | gin route + `text/event-stream` + `Fprintf("data:")`/`Publish` | 静态 | 精确 ID 冻结后只删不增 | `handler/routes.go:322-382`、`ecommerce_agent_stream_routes.go:28,45` |
| 禁止域包自拼 SSE/WS | `BasicLit "text/event-stream"`、`websocket.Accept`、`fmt.Fprintf` | 静态 | AI delta、上游透传、canvas WS 白名单 | `app/task_text_stream.go:33,85`、`custom_proxy.go:143`、`realtime.go:14-44` |
| Envelope 契约 | struct tag 必含 `type/scope/seq/eventId` | 静态；语义需评审 | 初始冻结 | `responsibilities.go:19-57`、`sdk/agent/contract.ts:43-50` |
| 禁止散落硬编码事件名 | `Event{Event:"..."}` 或字面量传 `write` | 静态 | 白名单常量 | `ecommerce_agent_stream_routes.go:42,71,87` |
| 新包登记 | `packageRoles` | 静态 | 无 | `package_roles.go:5-37` |
| 语义正确/去重/续传 | 无纯 AST 信号 | 需测试 | 全部 | `canvas_s1_contract_test.go:51-93` |
| 前端禁直连 | `new EventSource/WebSocket`、`fetch` + `Accept:text/event-stream` | 静态 | 精确路径豁免 | `web/eslint.config.js:46-62` |

**Go 守卫骨架**（仅草案，落 `check.go:309-332` 的 `fileFindings`：
```
if isDomainPushEntry(src) && !calls(eventbus.Publish) -> finding
if hasLit("text/event-stream") || hasDomainEventLit()  -> finding
if !hasFields(Envelope, "type","scope","seq","eventId") -> finding
```
基线用 `baseline_changes.go:29-66` 的"只删不增"策略：存量先精确登记 ID → 只许删除不许新增。

**ESLint 草案**（`web/eslint.config.js`）：`no-restricted-syntax` 拦 `NewExpression[callee.name=/^(EventSource|WebSocket)$/]`；自定义 `local/no-direct-domain-stream` 拦带 SSE `Accept` 的 fetch，强制走 `@/lib/event-bus`。

**反模式警告**：守卫只管结构，语义靠契约测试；否则会逼出"为过守卫套壳"的形式主义。Agent SSE/wake 与 B6 保护带排除（用户明确 agent 除外）。

## 4. 落地顺序（每期独立可验证）

| 期 | 动作 | 收口闸门 |
| --- | --- | --- |
| E0 · 契约裁决 | 确定 Envelope 必填字段、游标合并策略、扇出失败可检测/replay 要求；排除清单（Agent/B6/上游透传/文件流） | 提案定稿，零生产改动 |
| E1 · 门面落地 | 后端 `internal/eventbus`（domain 角色登记）、前端 `lib/event-bus` + `services/event-bus` 三实现子模块；补契约测试 | 单测覆盖 Envelope 字段与游标策略；不接任何域 |
| E2 · 首个域迁移 | 选 canvas 为样板：把 `canvas_changed` 投递接到总线（仍保留 `Receipt.Changes` 单 route），前端 WS client 改走门面 | 现有 realtime 测试全绿；P0 性能前置（changes 消费）不回退 |
| E3 · 扩展域 | ecommerce SSE、task text stream 的**传输层**迁入门面；drama 复用 Agent SDK 不改语义 | 各域契约测试全绿；行为零变化 |
| E4 · 开守卫 | 后端 AST 规则 + 前端 ESLint 规则上线，存量精确登记基线 | 新域包不接门面则门禁红；存量基线只删不增 |

**E2 与上一份性能报告的依赖**：性能报告 P0「前端接 `Receipt.Changes` + 按需读投影」是 E2 的前置业务条件——总线只提供通道，业务侧仍要先能消费 changes，否则迁到总线也还是全量拉。

> **E↔D 映射（2026-12-06 回填）**：本节 E0–E4 与施工合同 D0–D5 的对应关系合同未明示，映射待 D0 审查确认；阶段划分、收口闸门与独立复审一律以施工合同入库文档 `docs/design/pr189-implementation-contract.md` §9 阶段表（D0–D5 与独立复审）为准。

## 5. 与既有裁决的关系

- **不推翻 A1/B1/C1/D1/C'①**：总线是投递通道层，不改 CRUD 内核、不改 agent 读账本前置门、不改低频大批次策略。
- **不造第二 route**：`Receipt.Changes` 仍由内核产出、notifier 投递，总线只是它的承载通道；禁止在总线里再做一遍 diff/shrink/covers。
- **与事件总线档案的关系**：`canvas-sync-freshness-event-bus-design.md`（已退役调研档案）§3.7 曾提议 `canvas-event-bus.ts` + `service/aliases_canvas_events.go`，当时因与统一 CRUD 单 route 冲突被合并；本文把它抬升为跨业务域基础设施，但严格限定在"传输 + 订阅语义"层，语义不进门面，不构成复活冲突。
- **回填裁决登记（2026-12-06）**：本轮回填另登记三条施工合同裁决——① Agent wake 纳入/排除冲突统一为本轮排除（来源：合同 §7）；② 确认水位至少含 canvasId/documentEpoch/eventSeq/revision 四要素、游标在通用层为不透明值（来源：合同 §4/§6）；③ B6 字节冻结已退役不复活、行为合同继续测试（来源：合同 §7）。编号对应合同入库文档 §11：①=R1、③=R2；②为语义口径，见入库文档 §4/§6。详见文首「施工状态回填」。

## 6. 边界声明

三路子 agent 与主 agent 全程只读：未改任何生产代码、配置、测试或设计文档；未 git add / commit / push。对并发 session 的 `docs/design/local-first-agent-product-plan.md`（M）及其余 untracked 文档仅读取。codegraph 临时证据未入库。
