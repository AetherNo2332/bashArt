# 专题 F 续 · `eventbus` 分层子包、统一 SSE 心跳与双端规矩

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：状态行「后端拆包施工未实施」；`eventbus/{bus,contract,frame,transport}` 与 `eventsync`（无子包：`contract/cursor/classify/facade`）均已落地。
> 已过时：路径 A 消费者清单含 `canvas_realtime.go`（已不存在），且把 `ecommerce_agent_stream_routes.go` 计作已接入；该文件仍手写帧。
> 已过时：`go run ./cmd/check-architecture-baseline --base origin/main` 已改由 CI 架构守卫执行。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 日期：2026-12-08
> 状态：**命名与规矩已定稿；后端拆包施工未实施，前端门面与守卫已落地**。本文是后续后端拆分与前端适配的唯一契约来源。
> 基线：`928f26a07`（PR #6 `d0b6d626` + PR #7 `928f26a07` 已合流）
> 上游依据：`topic-f-eventbus-construction-and-parallel-plan-2026-12-08.md`（Wave F1/F2 已完成，F3 待触发）
> 本文只定义目标结构、命名、依赖方向、跨端契约与验收命令；不含代码改动。

---

## 1. 一句话定位

把当前扁平的 `backend/internal/eventbus/` 按**依赖层级**拆成四个子包 + 根包门面，让不同消费者按需引用不同层级的门面；同时把散落在各 handler 的心跳收敛到 `frame` 层的**单一事实源**；前端后续按同一套命名与依赖规矩适配。

拆分原则延续专题 F 终审定位：**统一通道 ≠ 统一语义**。子包分层只固化"传输帧面 / 总线语义面"的物理边界，不改变 Envelope 不透明投递、业务真相在服务端结构化字段、不新增发布 route / 事件表三条红线。

## 2. 命名决策（本次定稿）

四层命名取 `contract / frame / bus / transport`，根包 `eventbus` 做门面。命名即职责，且**双端可对齐**：

| 层名 | 职责 | 为什么不叫别的 |
| --- | --- | --- |
| `contract` | 跨端共享的数据结构：`Scope` / `Envelope` / `Cursor` / 合并策略 | 比 `core` 精确——这一层就是前后端必须字字对齐的"契约"，前端已有 `lib/event-bus/contracts.ts`，天然同名对齐；`core` 太泛，容易被塞进非契约逻辑 |
| `frame` | 线帧编解码 + 保活：SSE 帧序列化、`SSEWriter`（心跳 / 写超时 / Flush）、帧格式常量 | 比 `wire` 直观，且能表达"编解码"双向语义——后端写帧、前端读帧；`wire` 常被误解为整条传输层，与 `transport` 混淆 |
| `bus` | 总线语义：`Publisher`/`Subscriber`/`Subscription`、`MemoryBus`、`RedisFanout`、`ReplayWindow`、`DedupWindow` | 名称稳定，前端有轻量对应 `local-bus.ts` |
| `transport` | 面向 HTTP 的传输端点：`SSEHandler` / `ServeWS`（组合 frame + bus） | 前端已大量使用 `*-transport.ts`（客户端连接器），后端 `transport` 是服务端端点，两端同处传输层、角色对称，认知一致 |

一句话记法：**`contract` 定义数据，`frame` 定义字节，`bus` 定义分发，`transport` 把三者挂到 HTTP**。

## 3. 现状取证（基线 `928f26a07`，readonly）

### 3.1 能力已具备但接线为零

| 层 | 已有能力 | 关键坐标 |
| --- | --- | --- |
| 后端 SSE 原语 | 15s `: heartbeat`、10s 写超时、Flush、游标续传、`: connected`、`X-Accel-Buffering: no` | `eventbus/sse.go:14-19,110-156,197-269` |
| 后端 WS 原语 | 15s ping + `{"type":"heartbeat"}`、读循环、写超时 5s | `eventbus/ws.go:12-16,29-116` |
| 后端总线语义 | `Publisher`/`Subscriber`/`Subscription`、`MemoryBus`、`RedisFanout`、`ReplayWindow`/`DedupWindow`、显式游标策略 | `bus.go`、`memory_bus.go`、`redis_fanout.go`、`replay_window.go`、`contract.go` |
| 前端传输 | `createSSETransport`（45s watchdog + 指数退避 + 游标续传）、`createWSTransport`、组合门面 `createEventBusClient` | `web/src/services/event-bus/sse-transport.ts:86`、`ws-transport.ts:55`、`index.ts:48` |

**决定性事实**：全 backend **零 Go 文件 import `internal/eventbus`**——`NewSSEHandler` / `ServeWS` 只在 `eventbus/*_test.go` 内被调用，生产 handler 全部手写心跳。这是拆分的**最佳窗口**：无消费者迁移成本。

### 3.2 手写心跳散落点（待 Wave F3 收口）

| 端点 | 间隔 | 帧格式 | 坐标 |
| --- | --- | --- | --- |
| task 文本 SSE | 15s | `: heartbeat\n\n` | `handler/routes.go:305,321` |
| agent 运行 SSE | 1s tick / 15s idle | `: heartbeat\n\n` | `handler/agent.go:481,508` |
| agent 唤醒 SSE | 25s（poll 与 live 两条循环） | `: heartbeat\n\n` | `handler/agent_wake_stream.go:37,69` |
| 画布 WS | 15s | `{"type":"heartbeat"}` | `handler/canvas_realtime.go:70` |
| 电商 agent SSE | 15s 双态 | `: preparing` / `data: {"event":"PING"}` | `handler/ecommerce_agent_stream_routes.go:54-72` |

另有 4 类**明确排除、不入总线**的流，只有 Flush 无心跳：`custom_proxy.go`、`system_proxy_stream.go`（上游 SSE 透传）、`drama_routes.go`、`ecommerce_skill_catalog_routes.go`（导出下载）。依据 `topic-f-eventbus...md:41`。

### 3.3 拆分可行性证据

- `backend/internal/architecture/check.go:126-133` 的 `layerOf()` 取 `internal/` 后第一段：子包自动继承顶层 `eventbus` 的 `capability` 角色，**不触发** `package_classification` 未分类红线。
- 顶层 `eventbus` 已在 `package_roles.go:47` 登记为 `roleCapability`（PR #7 合流时补入），子包无需新增角色登记。
- capability 零 O3 债务约束天然满足：四个子包内容均为纯传输 / 类型 / 扇出接口，不依赖业务域 / `agent` / `repository` / `database` / `app` / `service` / `handler`。

## 4. 目标结构（后端）

```
backend/internal/eventbus/
├── contract/   Scope · Envelope · Cursor · CursorMergePolicy · 合并策略   （零依赖）
├── frame/      SSEFrame · SSEWriter（心跳/写超时/Flush） · 帧格式常量     （依赖 contract）
├── bus/        Publisher/Subscriber/Subscription · MemoryBus · RedisFanout
│               · ReplayWindow · DedupWindow                            （依赖 contract）
├── transport/  SSEHandler · ServeWS（组合 frame + bus）                 （依赖 contract+frame+bus）
├── facade.go   re-export 各层 + 组合构造（NewMemoryBus 等）                （依赖上列全部）
└── （现有 *_test.go 按归属迁入对应子包）
```

### 4.1 分层职责与门面消费者

| 子包 | 内容 | 依赖 | 门面消费者（谁 import 谁） |
| --- | --- | --- | --- |
| `contract` | `Scope` / `Envelope` / `Cursor` / `CursorMergePolicy`、`MergeCursor`、`CursorForEnvelope`、游标校验 | 零 | 所有层共享；发布方构造 Envelope |
| `frame` | `SSEFrame`、`WriteSSE`、`SSEWriter`（心跳 / 写超时 / Flush）、心跳帧格式与默认间隔常量 | contract | **排除流门面**：proxy / export 只拿心跳帧，不碰 pub/sub |
| `bus` | `Publisher` / `Subscriber` / `EventBus` / `ReplaySource` / `PublishResult` / `Subscription`、`MemoryBus`、`RedisFanout`、`ReplayWindow`、`DedupWindow`、`ErrReplayGap` / `ErrSubscriberOverflow` 等 | contract | **发布方门面**：post-commit notifier、进程内扇出 / 回放消费 |
| `transport` | `SSEHandler`（订阅 + 回放 + 去重 + 游标续传）、`ServeWS`（订阅 + ping + 读循环） | contract + frame + bus | **业务事件流门面**：task / agent / wake / 画布 WS |
| 根包 `eventbus` | re-export 各层导出符号 + 组合构造 | 上列全部 | 需要一次性拿全的调用方 |

**门面消费规矩**：只 import 满足需求的最薄一层，不越层拿能力。排除流只认 `frame`、发布方只认 `bus`、业务事件流只认 `transport`；根包仅给确实要一把拿全的组合场景。这条规矩双端通用。

### 4.2 为什么四层而非三层

若把 `frame` 并入 `transport`，排除流（proxy / export）为了发一个心跳帧就要 import 整条 `bus` 依赖链，违背"不同消费者消费不同层级门面"的初衷。独立 `frame` 让心跳格式（`: heartbeat\n\n`、15s、10s 写超时）**只在 frame 定义一次**，`SSEHandler` 与 4 个排除流共用——用包结构固化"心跳单一事实源"。

## 5. 前端适配规矩（后续前端开发按此对齐）

后端四层不是后端私有结构，而是**双端共享的分层契约**。前端不强制立刻物理重排目录，但后续新增 / 修改代码必须遵守下列映射、依赖与常量规矩。

### 5.1 四层映射（后端包 ↔ 前端现状 ↔ 前端规矩）

| 层 | 后端包 | 前端对应（现状） | 前端规矩 |
| --- | --- | --- | --- |
| `contract` | `eventbus/contract` | `lib/event-bus/{contracts,cursor,scope,dedup}.ts` | `EventScope` / `EventEnvelope` / `EventCursor` 等跨端类型**只在 `lib/event-bus/` 定义**；`services/` 不得自定义同构类型，只能 import |
| `frame` | `eventbus/frame` | `services/event-bus/sse-parser.ts`（读方向） | 帧解析与协议常量集中在 frame 门面；心跳帧由服务端发，**前端只读不写心跳**；注释帧（`:` 开头）一律忽略而非当业务事件 |
| `bus` | `eventbus/bus` | `services/event-bus/local-bus.ts`（轻量同标签分发） | 进程内分发走 local-bus；跨端订阅一律走 transport；非 `services/event-bus/` 不得自建分发器 |
| `transport` | `eventbus/transport` | `services/event-bus/{sse-transport,ws-transport}.ts` | 建连 / 退避 / watchdog / 游标续传**只在 transport 层**；业务侧只调 `createSSETransport` / `createWSTransport` / `createEventBusClient`，不重复实现重试 |

### 5.2 前端依赖方向（单向，成环即违规）

```
lib/event-bus/（contract，零副作用）
    ↑ 只能被 import，不 import services
services/event-bus/frame 门面（读帧 + 常量）
    ↑ 不 import transport / bus
services/event-bus/{bus,transport}
    ↑ transport 可组合 contract + frame + bus 概念
业务代码
    ↑ 只 import services/event-bus 的组合门面
```

- `lib/event-bus/` 保持纯逻辑（类型 + 游标 / 去重 / scope 算法），不引入任何副作用、不 import `services/`。
- `services/event-bus/index.ts` 是**唯一对外组合门面**（`createEventBusClient`、`createSSETransport`、`createWSTransport` 及契约常量均由它 re-export）；业务侧与跨页面 service 均不得绕过它直接 import `@/services/event-bus/*` 内部路径。
- `canvas-realtime-client.ts` 已是普通消费者：`createWSTransport` 从组合门面导入，WS 实例由 event-bus transport 创建；业务侧不再裸 `new WebSocket`。
- 新增 SSE 消费点：只允许 `createSSETransport`，不得再出现裸 `new EventSource` / `Accept: text/event-stream` 的裸 `fetch`（存量只删不增，与 §8 双端守卫一致）。

### 5.3 跨端常量契约（必须集中、必须对齐）

| 常量 | 后端定义处（frame） | 前端定义处（frame 门面） | 约束 |
| --- | --- | --- | --- |
| 心跳间隔 | 15s | 不生成（只读） | 服务端发帧；前端不主动发心跳 |
| 心跳帧格式 | `: heartbeat\n\n` | parser 忽略 `:` 注释行 | 格式锁定，改一处必须同步改契约测试 |
| 服务端写超时 | 10s | — | 仅后端 |
| 前端 watchdog | — | 45s（`sse-transport.ts:88`） | ≥ 3 × 心跳间隔，容忍连续丢 2 帧 |
| 前端建连超时 | — | = watchdog（45s） | 与 watchdog 同源，不单独散落 |
| 退避 | — | base 500ms / max 30s / jitter 0.2 | 只在 transport，业务侧不配 |
| 游标续传 | `after` 查询参数 + `Last-Event-ID` | 同（两处都带） | 双端字段名必须一致 |

**规矩**：这些默认值一端定义、一端对齐，禁止在业务代码里散落魔法数字。后端 `frame` 常量与前端 frame 门面常量通过契约测试锁定（共享一份 golden 帧样本 / 常量快照），任一侧改动都必须让双端测试同时通过。

### 5.4 Agent loop 真相边界（前端施工必须遵守）

**Agent loop 的运行态真相在后端**：Go 后端负责运行领取、状态机、权限、审批、计费、画布写入与版本裁决；Agent Worker 只经 `/internal-agent` 执行，浏览器不是运行时的必要参与者。前端断线、关闭标签页、跨标签并发都不改变后端 run 的推进。

| 面 | 前端职责 | 明确禁止 |
| --- | --- | --- |
| 交互 | 收集用户意图、参数、文件、模型选择 | 把本地编辑态当成 run/画布的最终真相 |
| 控制 | 发 `start / pause / resume / cancel / approve` 等命令，带 `commandId` / `runId` / 可选 `expectedRevision` | 在本地直接改写运行态并假定后端已接受 |
| 投影 | 消费 `snapshot + after cursor`、SSE/WS 事件、dedup、replay 后渲染 | 自建第二套事件分发、重试状态机或心跳裁决 |
| 体验 | optimistic UI、pending 态、动画、局部缓存 | 把 optimistic 态持久化成事实或反向覆盖后端版本 |

补充硬规矩：

1. **事件通道是投影通道，不是业务控制器**：SSE/WS 断线只触发重连与 `replaySince`，不重启 agent loop；心跳只证明通道存活，不证明业务存活。
2. **命令必须幂等**：所有控制命令由后端裁决并回执；同名 `commandId` 重复提交不能产生第二次执行。
3. **浏览器锁只解决同用户多标签重复提交**：`required=true` 的跨标签锁是生产强制门禁；`required=false` 只能在非关键路径降级，不能承担后端并发控制。
4. **前端状态 = 服务端快照 + 事件增量叠加**：本地 store 只是投影缓存；`revision` / `eventSeq` / `cursor` 冲突时一律以后端为准。
5. **代码消费面只有组合门面**：业务代码、页面组件和跨页面 service 只 import `@/services/event-bus`，不得 import `@/services/event-bus/sse-transport`、`@/services/event-bus/ws-transport`、`@/services/event-bus/constants` 等内部路径；测试可直连内部模块验证分层契约。

## 6. 依赖方向硬约束（后端，不可违反）

1. **单向、成环即失败**：`contract` → 无；`frame` → contract；`bus` → contract；`transport` → contract + frame + bus；根包 → 全部。`frame` **绝不 import `bus`**（否则排除流被拖入 pub/sub 依赖链）。
2. **包级私有符号归位**：当前 `nonNilContext`（`bus.go:164`、`redis_fanout.go:60`）、`defaultSubscriptionBuffer`（`memory_bus.go:9`、`redis_fanout.go:42`）、`defaultDedupCapacity` / `defaultReplayCapacity`（`memory_bus.go:10-11`）、`defaultReplayQueryLimit`（`replay_window.go:14`）被多文件共享。拆包后统一下沉 `contract`（导出常量）或按实际归属到 `bus`，禁止在多个子包重复定义同义常量。
3. **测试随代码迁移**：`bus_test.go`、`cursor_test.go`、`helpers_test.go`、`memory_bus` 相关测试、`redis_fanout_test.go`、`replay_window_test.go`、`sse_test.go`、`types_test.go`、`ws_test.go` 共 9 个文件，迁到对应子包并改 `package` 声明。
4. **不改业务语义**：`Envelope` 仍不透明；`Seq` / `Revision` 语义仍归域；不新增发布 route / 事件表；排除流仍不走总线。

## 7. 施工顺序（严格串行，每步过门禁再下一步）

| 批次 | 内容 | 验收命令 |
| --- | --- | --- |
| P0 · 建 contract | 迁 `types.go`、`contract.go` 到 `contract/`；私有常量下沉；测试迁入 | `cd backend && go test ./internal/eventbus/contract/...` |
| P1 · 建 bus | 迁 `bus.go`、`memory_bus.go`、`redis_fanout.go`、`replay_window.go` 到 `bus/`；改 import contract；测试迁入 | `go test ./internal/eventbus/bus/...` |
| P2 · 建 frame | 从 `sse.go` 抽出帧序列化 / `SSEWriter` / 心跳常量到 `frame/`；测试迁入 | `go test ./internal/eventbus/frame/...` |
| P3 · 建 transport | 迁 `SSEHandler` / `ServeWS` 到 `transport/`，组合 frame + bus；测试迁入 | `go test ./internal/eventbus/transport/...` |
| P4 · 门面收口 | 根包 `facade.go` re-export + 组合构造；删除旧扁平文件 | `go test ./internal/eventbus/...` |
| P5 · 架构门禁 | 确认子包角色继承、零依赖违例、基线无新增 | `go build ./... && go vet ./... && go test ./internal/architecture/... && git diff --check` |

### 7.1 心跳单一事实源（P2/P3 的核心是唯一的实质改动）

`frame.SSEWriter` 统一：帧序列化（id / event / retry / data / 空行）、`: heartbeat\n\n` 帧、15s 默认间隔、10s 写超时 + Flush + 清除 deadline。`transport.SSEHandler` 内部改用 `frame.SSEWriter` 写帧，`sse.go` 的 `writeRaw` / `writeFrame` 逻辑不重复实现。

## 8. 后续（不属于本拆分，Wave F3 触发后再做）

- **路径 A（业务事件流）**：`handler/routes.go`、`agent.go`、`agent_wake_stream.go`、`canvas_realtime.go`、`ecommerce_agent_stream_routes.go` 改调 `transport.SSEHandler` / `ServeWS`，删除手写 ticker。触发前提：Phase 2 Stage 2/3 完成（`handler` 窄接口、`app` 清零、`cmd/server` 直接装配稳定）——见 `topic-f-eventbus...md:93-104`。
- **路径 B（4 个排除流）**：`custom_proxy.go`、`system_proxy_stream.go`、`drama_routes.go`、`ecommerce_skill_catalog_routes.go` 用 `frame.SSEWriter` 补心跳（当前只有 Flush，长思考期可能触发 CDN ~100s 空闲断流）。不受 F3 前提约束，可与本拆分并行。
- **双端守卫**：`internal/architecture/check.go` 对 `eventbus` 锁死 capability 规则 + SSE/WS 直连基线冻结（白名单排除显式代理与导出流）；`web/eslint.config.js` 补 `EventSource`/`WebSocket` new、非 `services/event-bus/` 的 `Accept: text/event-stream` fetch 限制，以及业务代码 import `@/services/event-bus/*` 内部路径的限制，存量只删不增（与 §5.2、§5.4 前端规矩一致）。

## 9. 风险与边界

| 风险 | 规避 |
| --- | --- |
| 拆分过程中出现循环依赖 | 严格按 contract → frame/bus → transport 单向；frame 禁 import bus |
| 私有常量重复定义 | P0 统一下沉 contract，P1-P3 只允许引用不允许重定义 |
| 测试漏迁导致覆盖率假象 | 每批 `go test ./internal/eventbus/...` 核对测试数不减少 |
| 双端常量漂移 | §5.3 常量快照 + 契约测试，任一侧改动双端必须同时过 |
| 并发会话写集冲突 | 本拆分只碰 `backend/internal/eventbus/**` 与 `package_roles.go`（后者已就绪，预计无需改动）；不碰 `web/`、不碰并发会话正在改的 docs |
| F3 前提未到就动业务 handler | 本文明确路径 A 等 F3；本拆分只做包结构与 frame 心跳源，不改 handler |

## 10. 验收总清单

```bash
cd backend
go test -count=1 ./internal/eventbus/... ./internal/architecture/...
go build -p 1 ./...
go vet ./...
go run ./cmd/check-architecture-baseline --base origin/main
git diff --check
```

前端规矩（§5）落地时的验收（仅在前端实际适配后执行）：

```bash
cd web
bun run typecheck
bun run lint
bun test -- event-bus
```

## 11. Wave 1 实施记录

- 后端按 `contract`、`bus`、`frame`、`transport` 拆分，根包保留原导出。旧测试按职责迁移。双端从 `backend/internal/eventbus/frame/testdata/sse-contract.json` 校验心跳、游标和事件帧。
- 自定义渠道和系统渠道的 SSE 中转复用 `frame.SSEWriter`。仅在完整事件边界注入空闲心跳，心跳字节不参与上游响应额度或计费内容。
- `EB-W1-ZIP`：短剧和电商导出返回 `application/zip`，用共享 Writer 刷出响应头，归档流按 ZIP 线格式传输。若需处理 CDN 空闲中断，下载端点可采用归档预生成或下载链路专用超时。验收覆盖首字节延迟和可解压性。
- 前端新增门面检查和裸传输 ESLint 检查。已有模型请求头、Agent 游标适配及画布 WS 构造登记在 `web/scripts/browser-boundary-baseline.json`，后续只能减少。路径 A、E4 后端守卫按 §8 排期。
