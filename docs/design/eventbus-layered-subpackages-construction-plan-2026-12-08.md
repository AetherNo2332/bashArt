# 专题 F 续 · `eventbus` 分层子包与统一 SSE 心跳施工文档

> 日期：2026-12-08
> 状态：**施工文档，尚未实施**
> 基线：`928f26a07`（PR #6 `d0b6d626` + PR #7 `928f26a07` 已合流）
> 上游依据：`topic-f-eventbus-construction-and-parallel-plan-2026-12-08.md`（Wave F1/F2 已完成，F3 待触发）
> 本文只定义目标结构、依赖方向、迁移清单与验收命令；不含代码改动。

---

## 1. 一句话定位

把当前扁平的 `backend/internal/eventbus/` 按**依赖层级**拆成四个子包 + 根包门面，让不同消费者按需要引用不同层级的门面；同时把散落在各 handler 的心跳收敛到传输层的**单一事实源**。

拆分原则延续专题 F 的终审定位：**统一通道 ≠ 统一语义**。子包分层只固化"传输帧面 / 总线语义面"的物理边界，不改变 Envelope 不透明投递、业务真相在服务端结构化字段、不新增发布 route / 事件表三条红线。

## 2. 现状取证（基线 `928f26a07`，readonly）

### 2.1 能力已具备但接线为零

| 层 | 已有能力 | 关键坐标 |
| --- | --- | --- |
| 后端 SSE 原语 | 15s `: heartbeat`、10s 写超时、Flush、游标续传、`: connected`、`X-Accel-Buffering: no` | `eventbus/sse.go:14-19,110-156,197-269` |
| 后端 WS 原语 | 15s ping + `{"type":"heartbeat"}`、读循环、写超时 5s | `eventbus/ws.go:12-16,29-116` |
| 后端总线语义 | `Publisher`/`Subscriber`/`Subscription`、`MemoryBus`、`RedisFanout`、`ReplayWindow`/`DedupWindow`、显式游标策略 | `bus.go`、`memory_bus.go`、`redis_fanout.go`、`replay_window.go`、`contract.go` |
| 前端传输 | `createSSETransport`（45s watchdog + 指数退避 + 游标续传）、`createWSTransport`、组合门面 `createEventBusClient` | `web/src/services/event-bus/sse-transport.ts:86`、`ws-transport.ts:55`、`index.ts:48` |

**决定性事实**：全 backend **零 Go 文件 import `internal/eventbus`**——`NewSSEHandler` / `ServeWS` 只在 `eventbus/*_test.go` 内被调用，生产 handler 全部手写心跳。这是拆分的**最佳窗口**：无消费者迁移成本。

### 2.2 手写心跳散落点（待 Wave F3 收口）

| 端点 | 间隔 | 帧格式 | 坐标 |
| --- | --- | --- | --- |
| task 文本 SSE | 15s | `: heartbeat\n\n` | `handler/routes.go:305,321` |
| agent 运行 SSE | 1s tick / 15s idle | `: heartbeat\n\n` | `handler/agent.go:481,508` |
| agent 唤醒 SSE | 25s（poll 与 live 两条循环） | `: heartbeat\n\n` | `handler/agent_wake_stream.go:37,69` |
| 画布 WS | 15s | `{"type":"heartbeat"}` | `handler/canvas_realtime.go:70` |
| 电商 agent SSE | 15s 双态 | `: preparing` / `data: {"event":"PING"}` | `handler/ecommerce_agent_stream_routes.go:54-72` |

另有 4 类**明确排除、不入总线**的流，只有 Flush 无心跳：`custom_proxy.go`、`system_proxy_stream.go`（上游 SSE 透传）、`drama_routes.go`、`ecommerce_skill_catalog_routes.go`（导出下载）。依据 `topic-f-eventbus...md:41`。

### 2.3 拆分可行性证据

- `backend/internal/architecture/check.go:126-133` 的 `layerOf()` 取 `internal/` 后第一段：子包自动继承顶层 `eventbus` 的 `capability` 角色，**不触发** `package_classification` 未分类红线。
- 顶层 `eventbus` 已在 `package_roles.go:47` 登记为 `roleCapability`（PR #7 合流时补入），子包无需新增角色登记。
- capability 零 O3 债务约束天然满足：四个子包内容均为纯传输 / 类型 / 扇出接口，不依赖业务域 / `agent` / `repository` / `database` / `app` / `service` / `handler`。

## 3. 目标结构

```
backend/internal/eventbus/
├── core/       Scope · Envelope · Cursor · CursorMergePolicy · 合并策略     （零依赖）
├── wire/       WriteSSE · SSEWriter（心跳/写超时/Flush） · 帧格式常量       （依赖 core）
├── bus/        Publisher/Subscriber/Subscription · MemoryBus · RedisFanout
│               · ReplayWindow · DedupWindow                              （依赖 core）
├── transport/  SSEHandler · ServeWS（组合 wire + bus）                    （依赖 core+wire+bus）
├── facade.go   re-export 各层 + 组合构造（NewMemoryBus 等）                  （依赖上列全部）
└── （现有 *_test.go 按归属迁入对应子包）
```

### 3.1 分层职责与门面消费者

| 子包 | 内容 | 依赖 | 门面消费者 |
| --- | --- | --- | --- |
| `core` | `Scope` / `Envelope` / `Cursor` / `CursorMergePolicy`、`MergeCursor`、`CursorForEnvelope`、游标校验 | 零 | 所有层共享类型；发布方构造 Envelope |
| `wire` | `SSEFrame`、`WriteSSE`、`SSEWriter`（心跳 / 写超时 / Flush）、心跳帧格式与默认间隔常量 | core | **排除流门面**：proxy / export 只拿心跳帧，不碰 pub/sub |
| `bus` | `Publisher` / `Subscriber` / `EventBus` / `ReplaySource` / `PublishResult` / `Subscription`、`MemoryBus`、`RedisFanout`、`ReplayWindow`、`DedupWindow`、`ErrReplayGap` / `ErrSubscriberOverflow` 等 | core | **发布方门面**：post-commit notifier、进程内扇出 / 回放消费 |
| `transport` | `SSEHandler`（订阅 + 回放 + 去重 + 游标续传）、`ServeWS`（订阅 + ping + 读循环） | core + wire + bus | **业务事件流门面**：task / agent / wake / 画布 WS |
| 根包 `eventbus` | re-export 各层导出符号 + 组合构造 | 上列全部 | 需要一次性拿全的调用方 |

### 3.2 为什么四层而非三层

若把 `wire` 并入 `transport`，排除流（proxy / export）为了发一个心跳帧就要 import 整条 `bus` 依赖链，违背"不同消费者消费不同层级门面"的初衷。独立 `wire` 让心跳格式（`: heartbeat\n\n`、15s、10s 写超时）**只在 wire 定义一次**，`SSEHandler` 与 4 个排除流共用——用包结构固化"心跳单一事实源"。

### 3.3 与前端对称

前端已是同款哲学：`web/src/lib/event-bus/`（纯核心）+ `web/src/services/event-bus/`（副作用传输，`index.ts:48` 的 `createEventBusClient` 是组合门面）。后端拆完 `core/wire/bus/transport` + 根包门面，两端结构对称，降低认知成本。

## 4. 依赖方向硬约束（不可违反）

1. **单向、成环即失败**：`core` → 无；`wire` → core；`bus` → core；`transport` → core + wire + bus；根包 → 全部。`wire` **绝不 import `bus`**（否则排除流被拖入 pub/sub 依赖链）。
2. **包级私有符号归位**：当前 `nonNilContext`（`bus.go:164`、`redis_fanout.go:60`）、`defaultSubscriptionBuffer`（`memory_bus.go:9`、`redis_fanout.go:42`）、`defaultDedupCapacity` / `defaultReplayCapacity`（`memory_bus.go:10-11`）、`defaultReplayQueryLimit`（`replay_window.go:14`）被多文件共享。拆包后统一下沉 `core`（作为导出常量）或按实际归属到 `bus`，禁止在多个子包重复定义同义常量。
3. **测试随代码迁移**：`bus_test.go`、`cursor_test.go`、`helpers_test.go`、`memory_bus` 相关测试、`redis_fanout_test.go`、`replay_window_test.go`、`sse_test.go`、`types_test.go`、`ws_test.go` 共 9 个文件，迁到对应子包并改 `package` 声明。
4. **不改业务语义**：`Envelope` 仍不透明；`Seq` / `Revision` 语义仍归域；不新增发布 route / 事件表；排除流仍不走总线。

## 5. 施工顺序（严格串行，每步过门禁再下一步）

| 批次 | 内容 | 验收命令 |
| --- | --- | --- |
| P0 · 建 core | 迁 `types.go`、`contract.go` 到 `core/`；私有常量下沉；测试迁入 | `cd backend && go test ./internal/eventbus/core/...` |
| P1 · 建 bus | 迁 `bus.go`、`memory_bus.go`、`redis_fanout.go`、`replay_window.go` 到 `bus/`；改 import core；测试迁入 | `go test ./internal/eventbus/bus/...` |
| P2 · 建 wire | 从 `sse.go` 抽出帧序列化 / `SSEWriter` / 心跳常量到 `wire/`；测试迁入 | `go test ./internal/eventbus/wire/...` |
| P3 · 建 transport | 迁 `SSEHandler` / `ServeWS` 到 `transport/`，组合 wire + bus；测试迁入 | `go test ./internal/eventbus/transport/...` |
| P4 · 门面收口 | 根包 `facade.go` re-export + 组合构造；删除旧扁平文件 | `go test ./internal/eventbus/...` |
| P5 · 架构门禁 | 确认子包角色继承、零依赖违例、基线无新增 | `go build ./... && go vet ./... && go test ./internal/architecture/... && git diff --check` |

### 5.1 心跳单一事实源（P2/P3 的核心是唯一的实质改动）

`wire.SSEWriter` 统一：帧序列化（id / event / retry / data / 空行）、`: heartbeat\n\n` 帧、15s 默认间隔、10s 写超时 + Flush + 清除 deadline。`transport.SSEHandler` 内部改用 `wire.SSEWriter` 写帧，`sse.go` 的 `writeRaw` / `writeFrame` 逻辑不重复实现。

## 6. 后续（不属于本拆分，Wave F3 触发后再做）

- **路径 A（业务事件流）**：`handler/routes.go`、`agent.go`、`agent_wake_stream.go`、`canvas_realtime.go`、`ecommerce_agent_stream_routes.go` 改调 `transport.SSEHandler` / `ServeWS`，删除手写 ticker。触发前提：Phase 2 Stage 2/3 完成（`handler` 窄接口、`app` 清零、`cmd/server` 直接装配稳定）——见 `topic-f-eventbus...md:93-104`。
- **路径 B（4 个排除流）**：`custom_proxy.go`、`system_proxy_stream.go`、`drama_routes.go`、`ecommerce_skill_catalog_routes.go` 用 `wire.SSEWriter` 补心跳（当前只有 Flush，长思考期可能触发 CDN ~100s 空闲断流）。不受 F3 前提约束，可与本拆分并行。
- **双端守卫**：`internal/architecture/check.go` 对 `eventbus` 锁死 capability 规则 + SSE/WS 直连基线冻结（白名单排除显式代理与导出流）；`web/eslint.config.js` 补 `EventSource`/`WebSocket` new 与非 `services/event-bus/` 的 `Accept: text/event-stream` fetch 限制，存量只删不增。

## 7. 风险与边界

| 风险 | 规避 |
| --- | --- |
| 拆分过程中出现循环依赖 | 严格按 core → wire/bus → transport 单向；wire 禁 import bus |
| 私有常量重复定义 | P0 统一下沉 core，P1-P3 只允许引用不允许重定义 |
| 测试漏迁导致覆盖率假象 | 每批 `go test ./internal/eventbus/...` 核对测试数不减少 |
| 并发会话写集冲突 | 本拆分只碰 `backend/internal/eventbus/**` 与 `package_roles.go`（后者已就绪，预计无需改动）；不碰 `web/`、不碰并发会话正在改的 docs |
| F3 前提未到就动业务 handler | 本文明确路径 A 等 F3；本拆分只做包结构与 wire 心跳源，不改 handler |

## 8. 验收总清单

```bash
cd backend
go test -count=1 ./internal/eventbus/... ./internal/architecture/...
go build -p 1 ./...
go vet ./...
go run ./cmd/check-architecture-baseline --base origin/main
git diff --check
```

前端无改动（本拆分不涉及 `web/`），无需 `bun test` / `typecheck` / `lint`。
