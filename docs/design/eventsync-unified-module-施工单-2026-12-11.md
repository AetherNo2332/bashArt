# 统一事件同步模块（EventSync）施工单（2026-12-11）

> 状态：**可派发**。基线 HEAD `8dd6e52a4`（分支 `codex/local-changes-bundle-pr9`）。本单为 2026-12-11 新开批次，与此前 canvas 施工单相互独立。
> 目标：把"服务端 → 消费端同步不漏事件"的对齐能力抽成**后端通用能力门面 + 前端通用模块**，供 canvas 及其他需要前后端对齐的业务域复用，收敛当前 canvas 消费侧三套重复的"相等性判定"。
> 论证纪律：结论只从本仓库代码、测试、既有裁决 + 子 agent 工业方案调研（官方文档）推出；外部产品对标不作为裁决依据。
> 派发纪律：每批自 commit（显式列路径 + 中文 message + 报 hash）、默认不 push；遇"未列消费者 / 无法干净分离 / 契约冲突"停下报告，不扩大写集、不强行提交。

---

## 0. 结论先行（为什么是这个方案）

子 agent 工业调研（强证据：microservices.io Transactional Outbox、Debezium PG connector、Kafka delivery semantics、Notion/Slack/Stripe cursor、WHATWG SSE Last-Event-ID、Martin Fowler Event Sourcing）给出的共识：

**不漏事件 = 事务化日志 + 单调位点 + 消费端持久 cursor + at-least-once 重放 + 幂等消费 + snapshot 冷启动 + watermark 判定追平。** 不是多套内容相等性探测。

对照本仓库的**决定性发现**——三套基础设施已存在，本单是"接线 + 补缺口"，不是"从零造模块"：

| 既有设施 | 位置 | 现状 | 本单动作 |
| --- | --- | --- | --- |
| 后端通用事件能力包 `eventbus`（capability 角色已登记） | `backend/internal/eventbus/{contract,frame,bus,transport}` + `facade.go` | **能力齐备、业务接线为零**（`composition_guard_test.go` 外无业务 import） | 复用其 `Envelope`/`Cursor`/`ReplayWindow`/`ErrReplayGap` 语义，**不另造事件总线** |
| 前端事件总线客户端 | `web/src/lib/event-bus/{contracts,cursor,dedup,scope}.ts`、`web/src/services/event-bus/*` | 已被 agent/task-center/canvas-realtime 使用；`cursor.ts` 已有 `compareCursor`/`mergeCursorMax`/`cursorFromEnvelope` | 复用为前端 cursor 基座，在其上建"持久化事件链对齐模块" |
| canvas 权威事件链（唯一真相源） | `canvas_command_events`（Sequence/Epoch/EventJSON）、`document_epochs`（EventSeq）、`repository.CommandEvents` / `CanvasEventsWatermark`、`handler/canvas_events.go` | 完整可用；receipt/event 同源同行（`commands/action.go:143`） | **保持为唯一持久化事件链，禁止新建第二张事件表** |

因此本单严格延续既有三条红线（见 `universal-event-bus-module-proposal.md` / `topic-f-eventbus-construction-and-parallel-plan-2026-12-08.md` / `eventbus-layered-subpackages-construction-plan-2026-12-08.md`）：

1. **不新造第二真相源**——业务真相在服务端结构化字段行；浏览器只持确认缓存 + 在途操作 + 水位。
2. **不新造第二发布 route**——既有 post-commit notifier 仍是唯一发布路径；本单只做"读侧重放/对齐"门面。
3. **不新造第二张事件表**——持久恢复复用 `CanvasCommandEvent` 等域内既有表；eventbus 只做在线扇出/短窗回放，不做持久化。

**本单真正补的缺口**：当前 `eventbus.ReplayWindow` 是**内存短窗**（进程重启即失），而消费端持久对齐需要的是**可持久化、可查 head/gap、可 snapshot 冷启动**的事件链读面。canvas 已有这套链但没有抽成通用门面；其他业务域（agent 运行事件、task 状态、media 生成）各自重造 cursor/水位逻辑。本单把"持久化事件链 + cursor 续传 + gap 检测 + snapshot 冷启动"抽成公共门面，后端挂到既有 read 链，前端挂到既有 `lib/event-bus/cursor`。

---

## 1. 范围与批次划分（串行，S1 → S2 → S3）

| 批次 | 内容 | 依赖 | 可独立验收 |
| --- | --- | --- | --- |
| **S1** 后端 `eventsync` 能力门面 | 通用"持久化事件链读面"契约 + cursor/watermark/gap/snapshot 类型；适配既有 repository（不建新表、不改写链） | 无 | 是 |
| **S2** 前端 `createEventSync<T>` 通用模块 | 复用 `lib/event-bus/cursor`，实现"三层水位 + cursor 续传 + gap 早退 + snapshot 回退"的领域无关编排 | S1 类型（TS 侧镜像定义） | 是 |
| **S3** canvas 域接入 + probe 降级 | canvas 事件读面改用 S1 门面、消费改调 S2 模块；authority-probe 的 30s 内容重核对降级（前提见 §3） | S1+S2 | 是 |

> **重要**：S3 的 probe 降级有硬前提（服务端能证明事件无缺口）。若前提未满足，S3 只做"接线到统一门面"，**不删 probe**——见 §3 硬约束。不要为了"看起来收敛了"而强行删安全检查。

---

## 2. S1：后端 `eventsync` 能力门面

### 2.1 精确写集（仅新增，不改既有写链）

| 路径 | 动作 | 说明 |
| --- | --- | --- |
| `backend/internal/eventsync/doc.go` | 新建 | 包定位：持久化事件链的**只读对齐门面**；不发布、不写库、不解释 payload 语义 |
| `backend/internal/eventsync/contract.go` | 新建 | 通用类型：`Envelope`、`Cursor`、`Watermark`、`Page`、`Snapshot`；与 `eventbus/contract` 的 `Envelope`/`Cursor` **别名复用**，不另定义同构类型 |
| `backend/internal/eventsync/facade.go` | 新建 | 门面接口 `Log`（见 §2.2）；域无关，只认 `Namespace/Scope/Subject` |
| `backend/internal/eventsync/cursor.go` | 新建 | cursor 归一化 / 比较 / max 合并（对齐前端 `lib/event-bus/cursor.ts` 语义：seq 优先、revision 次之、非法 cursor 归零） |
| `backend/internal/architecture/package_roles.go` | 改 1 行 | 把 `"eventsync"` 登记为 `roleCapability`（新增 internal 顶层包必须先分类，否则架构守卫拒收） |
| `backend/internal/eventsync/*_test.go` | 新建 | cursor 比较/合并、gap 判定、watermark 覆盖判定的单元测试 |

### 2.2 门面接口草案（领域无关；payload 不透明）

```go
package eventsync

// Envelope / Cursor 复用 eventbus/contract 的同名类型（别名），保证前后端契约同源。
type Envelope = contract.Envelope   // ID/Type/Scope/Seq/Revision/Payload
type Cursor   = contract.Cursor

// Watermark 是对齐判定所需的权威水位；字段语义由各域填充，门面不解释。
type Watermark struct {
    ScopeKey     string // 隔离键（User|Domain|ID|Epoch）
    HeadSeq      int64  // 当前最大 seq（target）
    EarliestSeq  int64  // 当前可追溯下界
    ConfirmedSeq int64  // ack 水位
    Epoch        string // 世代；只等值比较，不解析/排序
    Gap          bool   // cursor < EarliestSeq-1 → 必须 snapshot reset
}

// Log 是持久化事件链的只读门面。适配器由各域注入，门面不绑定 canvas。
type Log interface {
    ReadAfter(ctx context.Context, q ReadQuery) (Page, error) // events + hasMore + watermark
    Head(ctx context.Context, key ScopeKey) (Watermark, error)
    Snapshot(ctx context.Context, q SnapshotQuery) (Snapshot, error)
}
```

### 2.3 关键约束

- **不定义 `Append` / `Ack` 写入方法**：本单是读侧对齐门面，写入仍在各域原有写核（`UpsertCanvasProject` 等）。Ack 的水位推进留前端持久化 + 下次 `ReadAfter(after=cursor)` 隐式表达，不引入服务端 ack 表（避免新造状态真相源）。
- **适配器复用既有查询**：canvas 适配器内部调 `repository.CommandEvents` + `CanvasEventsWatermark`，不改这两个函数、不新增 SQL 表。
- **gap 判定复用既有语义**：对齐 `commands/events_public.go` 的 `CatchUpState`（`contiguous`/`epochMismatch`/`missingOrStale`/`resetRequired`）与 `eventbus.ErrReplayGap`——cursor 落后于 earliest 就返回 reset 信号，绝不假装追平。
- **架构守卫**：新增包先登记 capability；门面不得 import `app`/`service`/`repository`（适配器子包可 import repository，根门面只认接口）。

### 2.4 验收

1. `cd backend && go test ./internal/eventsync/... -count=1` 全绿。
2. `cd backend && go test ./internal/architecture/... -count=1` 全绿（新包已登记、依赖方向合规）。
3. `go vet ./internal/eventsync/...` 干净。
4. 全仓确认：`eventsync` 根门面无 `app`/`service`/`repository` import；无新建事件表迁移文件。

---

## 3. S2：前端 `createEventSync<T>` 通用模块

### 3.1 精确写集（仅新增）

| 路径 | 动作 | 说明 |
| --- | --- | --- |
| `web/src/lib/event-sync/contracts.ts` | 新建 | TS 侧 `Cursor`/`Watermark`/`Page`/`Snapshot`/`ReduceResult` 类型，与 S1 后端契约镜像（注释指向后端文件） |
| `web/src/lib/event-sync/cursor.ts` | 新建 | 直接 re-export `lib/event-bus/cursor` 的 `compareCursor`/`mergeCursorMax`/`cursorFromEnvelope`，不重写 |
| `web/src/lib/event-sync/factory.ts` | 新建 | `createEventSync<T>({domain, subject, schemaVersion, log, reduce, snapshotProvider, onReset, batchMs, maxPages})` |
| `web/src/lib/event-sync/index.ts` | 新建 | 公共导出 |
| `web/src/lib/event-sync/*.test.ts` | 新建 | cursor 续传、gap 早退、snapshot 回退、batch 合并单测 |

### 3.2 模块契约（领域无关编排）

```ts
createEventSync<T>({
  domain, subject, schemaVersion,
  log: { readAfter(cursor): Promise<Page<T>>; head(): Promise<Watermark>; snapshot(): Promise<Snapshot> },
  reduce: (baseline: T, event: Envelope<T>) => T,   // 域注入：如何把事件应用到基线
  snapshotProvider: () => Promise<T>,                // 域注入：冷启动/reset 基线
  onReset?: (reason: string) => void,
  batchMs?: number, maxPages?: number,
})
// 对外：start() / resume(cursor) / checkFreshness(): {target, confirmed, caughtUp, gap, resetRequired}
//       / fallbackToSnapshot(reason) / onEvent(fn)
```

### 3.3 关键约束（把 canvas 三套机制的通用部分参数化，业务部分留在域内）

- **三层水位语义固化到通用层**：`observed` 只做进度提示（内存）、`target` 取所有来源 max、`confirmed` 仅在 apply + persist 成功后推进。这是工业共识，不是 canvas 特例。
- **reset 只比 epoch 等值/切换，不解析排序**——沿用 `canvas-event-consumer.ts` 的 R5-E 裁决。
- **业务语义不进通用层**：事件名、payload 结构、草稿保护、diff/shrink/covers、审批——全部留在域注入的 `reduce`/`snapshotProvider`。这与 eventbus "统一通道≠统一语义"定位一致。
- **cursor 基座复用**：不重写比较/合并逻辑，直接 re-export `lib/event-bus/cursor.ts`。

### 3.4 验收

1. `cd web && bun run typecheck` 0 error。
2. `cd web && bun test src/lib/event-sync` 全绿。
3. 通用层无 import canvas store / canvas 类型 / `previs` 模块（架构边界，同 `components/agent` 纪律）。

---

## 4. S3：canvas 后端读面适配（**首派复核后收窄**）

> **范围变更**：原"canvas 消费前端接入 + probe 降级"经首派实证不可行（见 §4.1 三处阻断），收窄为"后端读面适配器 + probe 保留"。消费侧收敛目标另立专题，见 §4.4。

### 4.1 精确写集（**2026-12-11 首派复核后修订**）

> 首派 S3 按纪律停下，实证三处结构性阻断，均属本单设计错误，非施工问题。修订如下：

| 阻断 | 实证 | 修订裁决 |
| --- | --- | --- |
| ① 适配器放 `eventsync/adapters/` 违反架构硬规则 | `architecture/check.go:399-408` capability 禁 import repository；eventsync 在 `package_roles.go:48` 登记为 capability | **适配器移到 business_domain 侧**：新建 `backend/internal/canvas/eventsync_adapter.go`（canvas 是 business_domain，可 import repository + eventsync 门面）。eventsync 根包保持纯契约，零 repository 依赖。 |
| ② S2 的 gap/catchUp 判定未导出，canvas 无法复用 | `factory.ts:257` 的 `gapFlag` 是局部状态，`gap/catchUp` 判定内聚在 `createEventSync` 内部 | **S3 不复用 S2 的编排**，只复用 `lib/event-sync/cursor.ts`（re-export 自 event-bus）的纯函数。canvas 的 gap/水位判定保留自己的实现，S2 模块本批不与 canvas 接线。 |
| ③ S2 批量锁外 persist 与 canvas 按页锁内 CAS 不可叠加；reduce 纯函数无法表达 ignoredDetails 分类 | `factory.ts:164-199` vs `consumer.ts:1003-1023`、`955-970` | **canvas 消费编排本批不动**。S2 通用模块定位为"供新增业务域从零接入的轻量方案"，canvas 这类已有复杂消费编排的域不强行迁移（见 §4.4 重定位）。 |

**修订后的 S3 写集（收窄为后端适配器 + 可选 probe 降级）**：

| 路径 | 动作 | 说明 |
| --- | --- | --- |
| `backend/internal/canvas/eventsync_adapter.go` | 新建 | canvas 适配器（business_domain 侧）：内部调 `repository.CommandEvents` + `CanvasEventsWatermark`，把 `CanvasEventPage` 映射为 `eventsync.Page/Watermark`；不改 repository/canvas 既有函数；遵守 business_domain 依赖规则 |
| `backend/internal/canvas/eventsync_adapter_test.go` | 新建 | 映射正确性 + gap 判定测试 |
| `web/src/services/canvas-event-authority-probe.ts` | **不改**（见 §4.2） | 首派实证 probe 兼"通知丢失兜底"、与 gap 判定正交、属 D2-10' 产品节奏，保留 |

### 4.4 通用模块与 canvas 的关系（重定位，避免误接）

- **S2 `createEventSync`** 定位为**新增业务域从零接入的轻量对齐方案**（agent 运行、media 状态、task 进度等尚无复杂消费编排的域）。
- **canvas** 已有 71KB 成熟消费编排（三层水位 + 配对锁 + 按页 CAS + ignoredDetails 分类），其复杂度是**真实业务语义**，不是可抽取的通用机制；本单**不迁移 canvas 消费逻辑**，只新增一个后端适配器让 canvas 的读面**能被通用门面表达**（供未来其他消费者/工具复用），前端消费链保持原样。
- 因此本单不实现"消费侧三套收敛为一套"的终极目标——该目标需要 canvas 消费编排整体重写，风险与收益不匹配，另立专题评估。本单交付的是**通用能力底座 + 后端读面适配**，为后续域提供可复用设施。

### 4.2 硬前提：probe 能否降级取决于服务端"可自证完整"

子 agent 裁决明确：**authority-probe 的 30s 内容核对，只有在服务端能证明事件链无缺口时才可删**。当前 `CanvasCommandEvent` 按 `eventSeq` 单事务递增写入（`canvas_command_projection.go:55,178`），理论可证连续，但**服务端尚未对外暴露 `earliestSeq` / `gap` 判定**。因此：

- ✅ 若 S1 门面 + canvas 适配器已能返回可信 `Watermark{Gap, EarliestSeq, HeadSeq}`，且测试证明 gap 判定正确 → probe 的"内容重核对"可降级，只留 freshness 触发。
- ❌ 若 gap 判定不可信（如事件有清理/回退窗口未对齐） → **保留 probe**，本批只做接线到统一门面，报告缺口交主 agent 裁决。

### 4.3 验收

1. `cd backend && go test ./internal/eventsync/... ./internal/canvas/... -count=1` 全绿。
2. `cd web && bun run typecheck` 0 error；canvas 事件相关 test 全绿。
3. 事件链端到端：连续 seq 消费正确；制造 gap（cursor < earliest）时触发 snapshot reset 而非假装追平。
4. `git diff --check` 干净。

---

## 5. 不可碰清单（违反即破坏既有安全契约）

1. **既有事件链与写核**：`canvas_command_projection.go`、`canvas_commands.go`、`commands/action.go`（receipt/event 同源同行）、`UpsertCanvasProject` 事务投影——只读复用，不改。
2. **既有 eventbus 能力包**：`backend/internal/eventbus/**`、`web/src/lib/event-bus/**`、`web/src/services/event-bus/**`——复用契约/别名，不重写、不改其内部。
3. **客户动作撤销**：`commands/history.go`、`use-canvas-operation-history.ts`、前端撤销栈——与事件同步无关，不碰。
4. **写路径 fail-closed 新鲜度校验**：各写工具的 `stale_snapshot` / `snapshotHash` 校验——安全契约，不碰。
5. **domain_ports / handler 路由**：`GET /canvas-projects/:id/events` 公共读面——保持兼容，不改路由与 DTO 结构。
6. **architecture baseline.json**：新增 eventsync 包只登记角色，**不动存量 baseline 条目**。
7. **并发 session 写集**：`docs/design/pr9-step18-final-composition.md`——全程不碰。
8. **不改文档**：文档由主 agent 负责，子 agent 只改代码。

---

## 6. 派发纪律

- 三批**串行**（S1 → S2 → S3），每批单独 commit；S3 依赖 S1/S2 完成并验收。
- 每批完成后：`git add` 显式列出改动路径（禁 `git add -A`/`git add .`）+ 中文 message + 报 hash；**默认不 push**。
- 遇以下情形**停下报告**：① 发现本单未列的消费者；② gap 判定与 probe 降级无法干净分离；③ 新包登记与 architecture 守卫冲突；④ DTO 兼容被破坏。
- 每批报告：改动文件清单、每项验收实际输出、commit hash、未决问题。

---

## 7. 证据索引

工业方案（子 agent 2026-12-11 调研，官方文档）：
- Transactional Outbox: https://microservices.io/patterns/data/transactional-outbox.html
- Debezium PG CDC: https://debezium.io/documentation/reference/stable/connectors/postgresql.html
- Kafka delivery semantics: https://kafka.apache.org/44/design/design/#message-delivery-semantics
- Cursor 分页: https://developers.notion.com/reference/pagination 、https://api.slack.com/methods/conversations.history 、https://docs.stripe.com/webhooks
- SSE Last-Event-ID: https://html.spec.whatwg.org/multipage/server-sent-events.html
- Event Sourcing snapshot: https://martinfowler.com/eaaDev/EventSourcing.html

本仓库既有裁决：
- `docs/design/universal-event-bus-module-proposal.md`（三红线、根能力 vs 业务语义）
- `docs/design/topic-f-eventbus-construction-and-parallel-plan-2026-12-08.md`（统一通道≠统一语义）
- `docs/design/eventbus-layered-subpackages-construction-plan-2026-12-08.md`（contract/frame/bus/transport 分层、能力齐备接线为零）
- `docs/design/canvas-command-events-public-read.md`、`canvas-frontend-event-consumption.md`（水位/配对/ack 既有裁决）
