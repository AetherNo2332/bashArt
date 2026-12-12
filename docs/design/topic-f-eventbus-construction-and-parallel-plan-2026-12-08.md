# 专题 F · `eventbus` 通用事件通道施工与并行隔离方案

> **现状校正（2026-12-11）**：本文是 eventbus 施工方案，文中引用的 `backend/internal/app/service.go`、`app/agent_wake_notify.go`、`app/text_replay_cache.go` 等坐标已失效（`internal/app` 已删除）。
> 对应实现现分布在 `internal/eventbus/{bus,contract,frame,transport}`、`internal/task/application/replay_cache.go` 与 `cmd/server/bootstrap/`；eventbus 的竖切四层是各能力包内部子包**互不相同**的一个实例，不是全仓模板。
> 「canvas WS + Redis 发布点」叙述仍成立，只是宿主接线位置改为 `cmd/server/bootstrap`。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 日期：2026-12-08
> 分支：`codex/topic-f-eventbus`（工作树 `D:\DevProjects\bashArt\.waves\topic-f-eventbus`，基线 `c231578e6`）
> 上游依据整理自：
> - 终审裁决：[agent-cloudagent-capability-split-audit-2026-12-07.md §12.5](./agent-cloudagent-capability-split-audit-2026-12-07.md)（`7722c3c63`，定位与边界）
> - 施工合同：[pr189-implementation-contract.md](./pr189-implementation-contract.md)（D0–D5、三大“不新造”红线）
> - 原始提案：[universal-event-bus-module-proposal.md](./universal-event-bus-module-proposal.md)（E0–E4 方案、codegraph 取证与接口草案）

---

## 1. 一句话定位：统一通道 ≠ 统一语义

按 `7722c3c63` §12.4–§12.5 的终审定位，**`eventbus` 是“基础能力层 / 统一通道”（F5 中的 `capability` 能力包）**，不是第三个业务引擎：

| 层级 | `eventbus` 能力包负责什么 | 各域 / `agent` 保留什么（严禁吞并） |
| --- | --- | --- |
| **传输与帧格式** | 统一发布/订阅接口、SSE 帧与心跳、WS room/ping/自源过滤、进程/Redis 可插拔扇出 | 业务 HTTP 路径、鉴权授权、上游代理流（`custom_proxy.go` / `system_proxy_stream.go`）、导出文件流（`drama_routes.go` 等） |
| **订阅治理与游标** | `Scope`（含 `user/domain/id/epoch`）隔离、显式游标合并策略（max vs header 优先）、去重窗口、扇出失败可检测 + `replaySince`、45s watchdog 与退避策略 | **游标业务含义**（`revision`/`eventSeq` vs `task` text `sequence`）、确认水位推进时机 |
| **事件语义与写核** | **一律不碰**：总线仅投递不透明 `Envelope` | `Receipt.Changes` 产出、diff/shrink/covers、post-commit notifier 事务边界、Agent wake 语义、Task 状态机、画布投影与草稿保护 |

**三条红线（源自 PR189 施工合同 §2）**：
1. **不新造第二真相源**：唯一业务真相在服务端结构化字段行；浏览器只持确认缓存 / 待提交操作 / 在途请求与确认水位。
2. **不新造第二发布 route**：既有 post-commit notifier 仍是唯一业务发布路径，总线只替换传输承载通道。
3. **不新造第二张事件表**：持久恢复继续复用 `CanvasCommandEvent` 等域内既有事件表，总线只负责在线扇出与短窗回放机制。

---

## 2. 现状实盘坐标与痛点清单（基于 `c231578e6` 复核）

PR #4 + Wave A/B/C 合入后，以下重复机制仍在各域独立实现：

### 2.1 后端传输与游标散落点
- **canvas WS + Redis**：`backend/internal/canvas/realtime.go:162-171`（`PublishCanvasChange`）、`backend/internal/app/service.go:258`（历史路径；该目录已删除，post-commit 通知触发点现随宿主接线在 `cmd/server/bootstrap/`）；Redis pub/sub 失败仅日志告警，靠客户端低频核对兜底。
- **task 文本 SSE + 进程缓存**：`backend/internal/handler/routes.go:266-327`（`after` / `Last-Event-ID` 双解析取策略 + SSE 写帧）与 `backend/internal/app/text_replay_cache.go:28`（历史路径；`CachedTaskTextReplay` 现为 `internal/task/application/replay_cache.go`）。
- **agent 运行/内部/唤醒 SSE**：
  - `backend/internal/handler/agent.go:25,456-478`（`registerAgentEventStreamRoute`：`Last-Event-ID` / `?after=`）
  - `backend/internal/handler/internal_agent.go:457`（`Last-Event-ID` header 优先）
  - `backend/internal/handler/agent_wake_stream.go:31-40` 与 `backend/internal/app/agent_wake_notify.go:97-99`（历史路径；现随 Agent 唤醒接线在 `cmd/server/bootstrap/` 与 `internal/agent/**`）
- **电商 agent SSE**：`backend/internal/handler/ecommerce_agent_stream_routes.go:15-28`（独立 SSE 心跳与取消）。
- **明确排除（不入总线）**：`handler/custom_proxy.go`、`handler/system_proxy_stream.go`（上游 SSE 透传）、`handler/drama_routes.go`、`handler/ecommerce_skill_catalog_routes.go`（静态/归档下载流）。

### 2.2 前端传输、退避与作用域散落点
- **canvas WS client**：`web/src/services/canvas-realtime.ts:3-13`、`web/src/services/canvas-realtime-client.ts:60-107`（45s watchdog、指数退避、`subscribeCanvasRealtime` 多处复用）。
- **agent SSE fetch**：`web/src/services/api/agent.ts:276,310`、`web/src/sdk/agent/client.ts:172`（重复 `Last-Event-ID` 头部构造与 `consumeTaskTextStream` 解析调用）。
- **task 订阅与流解析**：`web/src/services/api/task-center.ts:274-368,640`（`createGenerationTaskSubscriptionService` 含退避与 `consumeTaskTextStream`）。
- **通用代次与账号切换**：各订阅点各写一套 abort / 关连逻辑；亟需统一纳管进 `Scope.epoch`（账号/画布/会话切换立即失活旧监听）。
- **现成守卫入口**：`web/eslint.config.js`（Babel TS parser，已有 `no-restricted-imports` 与 `no-restricted-syntax`）。

---

## 3. 并行安全分波计划：Wave F1（立即可做）→ Wave F2（前端）→ Wave F3（合流后端与守卫）

为确保本分支（`codex/topic-f-eventbus`）与正在推进的 **`codex/phase2-o3-de`**（O3 守卫 + 专题 D 业务域拆包 + 专题 E `internal/agent/` 与 `app` 清零）**写集零打架**，严格按以下三波推进：

### Wave F1 · 纯新增基座层（100% 零写集冲突，立刻开工）

**目标**：立住能力层包与前后端独立核心模块，写齐契约测试；**暂不修改**后端 `handler/`、`app/`、`service/`、`cmd/server/` 及 `canvas/` 现有代码。

1. **后端新增 `backend/internal/eventbus/`**：
   - `types.go` / `contract.go`：`Scope{User, Domain, ID, Epoch}`、`Envelope{ID, Type, Scope, Seq, Revision, Payload json.RawMessage}`、`Cursor` 与显式 `CursorMergePolicy`（支持 `CursorMax` 与 `CursorHeaderFirst`，严禁隐式吞并）。
   - `bus.go`：`Publisher`、`Subscriber`、`EventBus`、`ReplaySource`、`PublishResult`（要求广播失败显式可测，不静默吞错）。
   - `memory_bus.go` / `replay_window.go`：进程内扇出 + 有界序号回放窗口 + 去重/溢出背压语义（供 task / wake / 单测复用）。
   - `redis_fanout.go`（可选接口适配器）：注入轻量 pub/sub 接口，**不直接 `import` `repository` / `database` / `business_domain` / `agent` / `app` / `service` / `handler`**（完全满足 Phase 2 O3 守卫零违例标准）。
   - `sse.go` & `ws.go`：通用 HTTP SSE 传输（统一 `text/event-stream; charset=utf-8`、心跳、断线游标解析、`Last-Event-ID` 输出）与通用 WS room/ping/自源过滤传输原语。
   - **架构角色登记**：在 `backend/internal/architecture/package_roles.go` 为 `eventbus` 登记包角色（`c231578e6` 基线兼容 `"domain"`；并入 O3 后映射为 `"capability"`）。
   - **单测**：`bus_test.go`、`cursor_test.go`、`sse_test.go`、`ws_test.go`（覆盖乱序/去重/双游标策略/心跳/取消关闭无泄漏/扇出失败降级信号）。

2. **前端新增 `web/src/lib/event-bus/` 与 `web/src/services/event-bus/`**：
   - `web/src/lib/event-bus/`（纯类型与无副作用核心）：
     - `contracts.ts`：`Scope`、`EventEnvelope<T>`、`Cursor`、`EventBusClient` 接口。
     - `scope.ts`：`scopeKey(scope)`、`isSameScope`、`EpochGuard`（代次切换即失效旧回调）。
     - `cursor.ts` & `dedup.ts`：单调 seq/revision 比较与幂等去重窗口。
   - `web/src/services/event-bus/`（副作用传输实现）：
     - `sse-transport.ts`：统一 fetch SSE（`Accept: text/event-stream`、`?after`/`Last-Event-ID`、复用/收敛增量解析、45s watchdog、指数退避 + 抖动）。
     - `ws-transport.ts`：统一 WS 保活、重连退避、replay 钩子。
     - `local-bus.ts`：同标签页 `EventTarget` / `Set`（明确标注仅限标签内 UI 同步，禁伪装跨标签可靠传输）。
     - `index.ts`：组合 `createEventBusClient`。
   - **单测**：`web/test/event-bus/*.test.ts`（`bun test` 全绿 + `bun run typecheck` 通过）。

---

### Wave F2 · 前端消费端接入（可选顺带推进，零后端冲突）

由于 Phase 2（D/E）改动集中在 `backend/`，`web/` 当前无写集冲突。在 F1 门禁全绿且人工复核前端行为等价后，可渐进迁移：

1. 将 `web/src/services/canvas-realtime-client.ts` 与 `canvas-realtime.ts` 的重连/watchdog/epoch 生命周期收归 `services/event-bus/ws-transport.ts`，**画布 `Receipt.Changes` 解析与确认水位推进逻辑保留在 canvas 域**。
2. 将 `web/src/sdk/agent/client.ts`、`web/src/services/api/agent.ts`、`web/src/services/api/task-center.ts` 的 SSE fetch + 游标续传 + 退避逻辑收归 `services/event-bus/sse-transport.ts`。
3. 验证 `bun run typecheck`、`bun run lint` 与受影响 `bun test` 用例。

---

### Wave F3 · 合流 Phase 2 后的后端接线与双端架构守卫（严禁在 Stage 2/3 前动手）

**触发前提**：`codex/phase2-o3-de` 完成 Stage 2/3（即 `handler` 窄接口、`app` 清零与 `cmd/server` 直接装配稳定之后），将 `codex/topic-f-eventbus` rebase/merge 到最新集成分支再做最后收口：

1. **后端能力消费替换（对应原 E2–E3）**：
   - `internal/canvas/realtime.go` 底层 room/Redis 扇出切换为 `internal/eventbus`，保留 `PublishCanvasChange` + `Receipt.Changes` post-commit 入口；
   - `handler/routes.go`（task 文本 SSE）、`handler/ecommerce_agent_stream_routes.go`、`handler/agent.go`（event SSE 帧与游标）统一调用 `eventbus` SSE 原语（业务 snapshot、Agent wake 语义与 `CachedTaskTextReplay` 数据源留原域/`agent`）；
   - 由 `cmd/server` 组合根统一装配 `eventbus` 实例注入各域/handler。
2. **双端架构守卫上线（对应原 E4）**：
   - `backend/internal/architecture/check.go`：对 `internal/eventbus` 锁死 `"capability"` O3 规则（零业务域/agent/repository 依赖）；同时新增 SSE/WS 直连基线冻结（只删不增，排除显式代理与导出流白名单）。
   - `web/eslint.config.js`：补充 `NewExpression[callee.name=/^(EventSource|WebSocket)$/]` 与非 `services/event-bus/` 内的 `Accept: text/event-stream` fetch 限制（存量路径按 `files/ignores` 或豁免表只删不增）。

---

## 4. Subagent 团队协作写集矩阵（如派发 F1 多人并行）

Wave F1 本身即可 2 路甚至 3 路零重叠并发：

| Worktree / Agent 角色 | 独占可写目录（严禁越界） | 验收命令 |
| --- | --- | --- |
| **F1-Go (`backend-bus`)** | `backend/internal/eventbus/**`（Coordinator 集成时在 `package_roles.go` 补 1 行） | `cd backend && go test -count=1 ./internal/eventbus/... ./internal/architecture/...` |
| **F1-Web (`frontend-bus`)** | `web/src/lib/event-bus/**`, `web/src/services/event-bus/**`, `web/test/event-bus/**` | `cd web && bun test test/event-bus && bun run typecheck` |
| **Coordinator（集成验收）** | `backend/internal/architecture/package_roles.go`、合并验证、文档更新 | `go build -p 1 ./... && go vet ./... && go run ./cmd/check-architecture-baseline --base origin/main && git diff --check` |

> [!IMPORTANT]
> **O3 自检清单**：在 `c231578e6` 基线上开发的 `backend/internal/eventbus` 必须预先保证 `go list -f '{{.Imports}}' ./internal/eventbus/...` 中 **0 条**指向 `canvas` / `drama` / `shortplay` / `ecommerce*` / `platform` / `creationplatform` / `agent*` / `repository` / `database` / `app` / `service` / `handler`。如此合并进 `codex/phase2-o3-de` 时无需任何改动即可直接过 O3 守卫。
