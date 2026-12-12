# canvas 统一动作行为模块：设计定稿

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：「与 `internal/app` 拆空写域隔离」的排程理由；`internal/app` 已删除。
> 已过时：`canvas-action-coordinator.ts` 的接线预期；P4 的 coordinator 门面至今无生产消费者，见 `canvas-n6-p4-decisions-and-upstream-diff-convergence-2026-12-10.md`。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 状态：**设计定稿（U1–U5 已裁决，进入施工）；定稿轮只读文档、未改代码、未 commit / push**。2026-12-09。
> 触发：用户已裁决「方向成立 → 先出文档 → 审完施工」，并对 §7 五点逐项拍板（见 §7 定稿 + §7.1 边界裁决）。本文是「字段粒度单一事实源」走到头的答案，不是新开一条写核。
> **U1–U5 裁决结论**：U1 `CanvasCommandEvent` 增 `ActionJSON` 列（落在 `models_canvas_commands.go:56-64` 的 `canvas_command_events` 表，与 `EventJSON` 同行同事务）；U2 复用 `CanvasSnapshot` 改语义、不建新表；U3 Browser **必须**落 action 意图（不补 ActorHistory，ActorHistory 仅 undo 游标）；U4 后端 P1/P2 先行、前端 P3 并行、P4 硬等 D2 PASS；U5 undo 保持纯前端交互态，日志仅供审计回看。
> 依据：`canvas-truth-copy-retirement-gate-review-2026-12-09.md`（门槛/§1.3 口径矛盾/§3 写域隔离）、`frontend-write-aggregation-vs-truth-copy-2026-12-09.md`（§2/§3/§4/§5/§8）、`canvas-structured-source-cutover-plan.md`（R1–R4/§1.3/v115-116）、`canvas-crud-kernel-final-decisions.md`（A1/Inverse/CAS）、`canvas-unified-crud-facade-plan.md`（A1/B1/C1/D1）、`canvas-frontend-event-consumption.md`（D2 三态/退场/D2 未 PASS）、`AGENTS.md` §3。
> 侦察：history-s1 / d2-rebase / backend-action / frontend-action 四份只读侦察结论直接采用，关键 `file:line` 已抽查复核（见 §8）。

## 0. 结论先行

| # | 结论 | 证据等级 |
| --- | --- | --- |
| K1 | **统一动作行为模块成立**。但它不是「再造一个 CRUD 内核」，而是**升格现有 `commands.Service`**：在其上加一层 `Action`（动作意图）→ `EffectSet`（副作用集）→ `Project`（读投影）的语义层，唯一写核仍是 `commands.Service.Execute/CommitDocument`（`commands/service.go:587`、`commands/document_commit.go:63`）。 | 侦察 backend-action + 源码抽查 |
| K2 | **落地前置缺两块**：① 现有 `CanvasCommandEvent.EventJSON` 存的是 Receipt（`models_canvas_commands.go:56-64`，`:62` EventJSON），不是 action 意图；② Browser 写**不落** `CanvasActorHistory`（`:65-79`），回放链不自足。补齐之前只能产出 `EffectSet`，不能宣称「完整 append-only action 日志」。 | 侦察 backend-action + gate-review §1.3 |
| K3 | **与方案 A/B/C 的关系**：本设计是「字段粒度单一事实源 + 三面 adaptor」方向走到尽头后，把三套动作重复、双写核、三套历史机制、ChangeSet 四重拷贝一次性收口的答案；方案 A（局部删 `acknowledgedProjects`/rebase）只是退场链上的**局部补丁**，不解决动作语义分裂。 | 推论（基于 K1/K2 + cutover-plan §3 刀 1–4） |
| K4 | **后端可先行、前端须等 D2 PASS**：后端写域在 `canvas/commands/` + model/migration，与 `internal/app` 拆空物理隔离（gate-review §3:90-94）；前端 coordinator 接线必须等 D2 复审 PASS（`canvas-frontend-event-consumption.md:4`），之前保留 baseline 兼容分支。 | gate-review §3/§4 + 侦察 d2-rebase |

**边界一句话**：`handler/app adapter → commands(Action/EffectSet) → repository/model/capability/fieldsource/snapshots`；禁 `commands → app/service`；不建顶层包、不新增 app 生产文件（`AGENTS.md:62-65`）。

## 1. 用户事实核实：四层形态

| 层 | 形态 | 证据（已抽查） |
| --- | --- | --- |
| 前端内存 store | 仍是**全量数组** `nodes: CanvasNodeData[]` | `web/src/stores/canvas/use-canvas-store.ts:35` |
| 写回协议 | 已**字段粒度**：`buildCanvasOperations` 产出 `patch_node`（字段 patch/before）/`set_field`/`create_node` | `web/src/services/user-data-sync.ts:1310`（`:1341` create、`:1351` patch、`:1382` set_field） |
| 后端字段行真相 | 直接消费字段信封 `CanvasOperation{Field,Value,Patch,Before}` | `backend/internal/canvas/operations.go:35-46`（`:40` Field、`:42` Patch、`:43` Before） |
| 历史快照遗留 | 整份 JSON 仅剩 `CanvasSnapshot.PayloadJSON` 一处 | `backend/internal/model/models_canvas_history.go:15`；`handler/canvas_history.go:40` 原样返回；`canvas/canvas_history.go:129,139-143` 整份 upsert |

**为何这让统一模块比方案 A 更顺**：主线已字段化，动作的最小单元天然是「字段操作集合」——`Action{Ops}` 与 `CanvasOperation[]`、`commands.Operation[]`（`commands/contracts.go:57-102`）、`Receipt.Changes` 同构。方案 A 只在字段流之上删副本，仍需为每类动作各自维护 dirty/timer/回执；统一模块收口后，dirty 判断、聚合窗口、幂等键、ChangeSet 转译都变成 `Action` 的一个入口（`submitAction`）与一次转译（`applyCanvasChangeSet`，`web/src/lib/canvas/canvas-changes.ts:93`）。整份 JSON 仅历史一处遗留，使历史归并（§4）成为唯一需要「投影例外」的点，而不是全链路改造。

## 2. 现状全景（四表）

### 2.1 动作抽象三套重复

| 写核入口 | 请求类型 | 动作载体 | 面 | 证据 |
| --- | --- | --- | --- | --- |
| operations 写核 | `CanvasOperationsRequest` | `CanvasOperation{Type,ID,Field,Patch,Before}` | browser | `operations.go:22-46` |
| commands 写核 | `Command` | `Operation{...}`（含 drawing/previs/timeline 子操作） | agent / task | `commands/contracts.go:57-102,132-141` |
| 整份提交 | `DocumentCommitRequest` | `DocumentCommitMutation`/`PlanResult` | browser（另一条） | `commands/document_commit.go:20-51,179` |

### 2.2 副作用双写核

| 编排者 | 职责 | 证据 |
| --- | --- | --- |
| `commands.Service.persist` | 字段行 + version + history + event + receipt 同事务 | `commands/service.go:587-677` |
| `document_commit.*Artifacts` | browser 另一套快照/字段/事件/回执编排 | `commands/document_commit.go:284-354,416-483`（`:357` ChangesJSON） |

### 2.3 三套「记录过去」

| 机制 | 存什么 | 缺口 | 证据 |
| --- | --- | --- | --- |
| `CanvasCommandEvent` | Receipt（`EventJSON`）append-only | **存结果不存 action 意图** | `models_canvas_commands.go:56-64` |
| `CanvasActorHistory` | Forward/Inverse + state 游标 | **Browser 写不落**，非自足回放 | `models_canvas_commands.go:65-79`（`:75-76` Forward/InverseJSON） |
| `CanvasSnapshot` | 整份 `PayloadJSON`，5min 节流/最多 20 条 | 非字段行、跨 revision 不可局部读 | `models_canvas_history.go:15`；gate-review §1.2:39 |

### 2.4 ChangeSet 四重拷贝

| 段 | 形态 | 证据 |
| --- | --- | --- |
| ① `PlanResult` → ② `Receipt.Changes` | 内核变更集 | `commands/contracts.go:182-193`（侦察单源） |
| ③ `EventJSON` / `ActorHistory` | 写库 JSON | `models_canvas_commands.go:53,62,75-76` |
| ④ `ChangesJSON` / WS | 投递 | `commands/field_persist.go:357`、`canvas/realtime.go:180-193`（`:181-192`） |

**判定**：四表共同指向一个根因——「动作意图」从未成为一等公民，只在每条链里以 Receipt/ChangeSet 形态重复落地。统一 `Action` 是把这个缺失的一等公民补上，不是合并存储表。

## 3. 统一模块设计

### 3.1 后端核心类型草案（精化侦察草案）

```go
type Action struct {
    ID                     string            // 幂等键：对应 MutationID/OperationID
    Kind                   ActionKind        // create/patch/set_field/remove/order/undo/agent/event
    Actor                  string            // surface: browser|agent|system
    BaseRevision           int64             // CAS 基线
    ExpectedEntityVersions map[string]int64  // 实体级 CAS
    Ops                    []Operation       // 复用 commands.Operation，不另造操作枚举
    InteractionOnly        bool              // 交互态，不落真相、不进事件日志
}

type EffectSet struct {
    FieldRows     []FieldRowMutation  // 唯一写核落库产物
    VersionBump   map[string]int64
    Event         *CanvasCommandEvent // 携带 ActionJSON + Receipt
    Receipt       Receipt             // 复用既有回执
    SnapshotRef   *int64              // 仅基线锚点，不新增真相表
    Notification  *ChangeNotification // 走原 canvasChangeNotifier
}

func Apply(a Action, baseline Document) (EffectSet, error) // 唯一 Mutate 语义
func Project(b Document, e EffectSet) Document             // 纯投影，读侧复核
```

`Apply` 只产 effect、不建新真相表；`Project` 是 `AssembleDocument`（`fieldsource/assemble.go:65-66`）的增量包装，供 D2 消费链与历史回看共用。Inverse 用途=history/undo/审计，**不喂前端合并**（`canvas-crud-kernel-final-decisions.md` §4:113）。

### 3.2 包边界与依赖方向

```
backend/internal/canvas/commands/
  ├─ action.go              ← Action/EffectSet/Apply/Project（新文件，≤600 行）
  ├─ effects.go             ← EffectSet 落库编排，复用 persist/service.go:587
  └─ history_projection.go  ← Action 日志 + 基线投影，稳定后再抽 effects 子包
        ↓ 单向 import
repository / model / capability / fieldsource / snapshots
```
禁 `commands → app/service`；不建顶层包、不新增 app 生产文件（`AGENTS.md:62-65`）。`service.go:732`、`planner.go:631`、`upstream_pure.go:4205` 已在基线，**不得增长、不新增 baseline 条目**（`AGENTS.md:64`）。

### 3.3 前端动作层候选边界

| 文件 | 职责 | 证据/约束 |
| --- | --- | --- |
| `web/src/lib/canvas/canvas-actions/`（新） | 纯逻辑：类型 + reducer + Operation/ChangeSet 转译；不持 store | 避开并发写集（`user-data-sync.ts`、`project.tsx`、`canvas-text-editor-modal.tsx` 均在改） |
| `web/src/services/canvas-action-coordinator.ts`（新） | 副作用：聚合窗口 + 提交编排 + 门面接线 | 经 lifecycle patch 缝（`use-canvas-project-lifecycle.ts:437-441`）接线，不持 store |

核心类型：`CanvasAction{kind, canvasId, nodeId?, payload, origin: editor|drag|connection|agent|event|undo, interactionOnly?, lease?}`；入口 `submitAction()`；effect 统一经 `applyCanvasChangeSet`（`canvas-changes.ts:93`）+ `normalizeCanvasProject`，不造第二套规范化。不新增端点（`AGENTS.md:110`、D2-14）。

### 3.4 前后端对接（不新增端点）

| 方向 | 通道 | 对接点 |
| --- | --- | --- |
| 前端 → 后端 | 现有 operations 端点 | `CanvasOperation[]` ↔ `commands.Operation[]`（`operations.go:35-46` ↔ `contracts.go:57-102`） |
| 后端 → 前端 | 原 `canvasChangeNotifier` / WS | `Receipt.Changes` → `ChangesJSON` → `applyCanvasChangeSet`（`field_persist.go:357`、`realtime.go:180-193`、`canvas-changes.ts:93`） |

`Action` 是内部语义层，不进 HTTP 协议；wire 形态仍是既有 operations/ChangeSet，避免新增路由与 openapi 基线变动（`AGENTS.md:78`）。

## 4. 历史归并路径（含 §1.3 口径裁决）

### 4.1 目标形态与裁决

| 机制 | 归并后定位 | 裁决 |
| --- | --- | --- |
| `CanvasCommandEvent` | 升为 **append-only action 日志**（增 `ActionJSON` 存动作意图，保留 Receipt） | 采纳为唯一事实日志 |
| `CanvasActorHistory` | **退化为 undo 游标**（Forward/Inverse 仅供撤销/审计回看） | 不再承担跨 revision 读 |
| `CanvasSnapshot` | 收敛为**少量显式基线**（按 revision 锚点，存 assemble 投影来源，不存整份业务真相） | 保留表、改语义 |

**§1.3 口径矛盾裁决**：不新建 `canvas_document_snapshots` 表（侦察确认该表全库不存在，gate-review §1.3:47-49）。`cutover-plan` §1.3:57 修订为——「历史跨 revision 读 = **显式基线 + append-only action 日志重放**；`canvas_fields`/`canvas_entities` 只承担当前态，不承担跨 revision 多版本读」。这样既不虚构一张表，又给历史读一个可 assemble 的合法目标，而非「历史永远是整份 JSON 例外」。

### 4.2 直面两个缺口

| 缺口 | 补齐方案 | 依赖 |
| --- | --- | --- |
| `EventJSON` 是 Receipt 非 action 意图（`models_canvas_commands.go:62`） | `CanvasCommandEvent` 增 `ActionJSON` 列（v120 迁移），与 Receipt 同行 append-only；schema 版本化交 §7 裁决 | model + migration，写域与 app 拆空隔离 |
| Browser 写不落 `CanvasActorHistory`（`:65-79`） | 统一后 browser 经 `Action` 层落 action 日志（落**意图**，不是补 Forward/Inverse）；Browser undo（上限 10，`use-canvas-operation-history.ts:233`）保持交互态本地，不进日志 | 前端 P4 接线，须 D2 PASS 后 |

补齐后，历史读 = 显式基线 + `ActionJSON` 重放（需要时 `Project` 复核）；`PayloadJSON` 可在 P5 退役（gate-review §4 步骤 1 的裁决前置由此满足）。

## 5. 分刀施工计划

| 刀 | 目标 | 写域文件清单（新增为主） | 验收 | 依赖 |
| --- | --- | --- | --- | --- |
| **P0** 裁决 | 定 §4.1 三选一与 §7 全部裁决点，回写 cutover-plan §1.3:57 | 本设计文档 + cutover-plan（负责人统一改） | 裁决落档 | — |
| **P1** 后端语义层 | `Action`/`EffectSet`/`Apply`/`Project` | `commands/action.go`、`effects.go`、`history_projection.go` | `go test ./internal/canvas/commands` + 守卫（文件≤600/函数≤120/复杂度≤20）；基线三文件零增长 | P0 |
| **P2** 日志缺口补齐 | action 日志列 + Browser 落库 | `model/models_canvas_commands.go` + v120 migration + `commands/field_persist.go` | 迁移可重放/fail-closed；append-only 单测 | P1 |
| **P3** 前端纯逻辑层 | 类型/reducer/转译 | `web/src/lib/canvas/canvas-actions/`（新） | `bun test` 定向 + typecheck | P0（可与 P1/P2 **并行**） |
| **P4** 前端接线 | coordinator + 门面，删 ack/rebase 三门槛 | `web/src/services/canvas-action-coordinator.ts`（新）+ lifecycle patch 缝 | typecheck + `bun run test`；D2 三态/交错矩阵不回退 | P3 + **D2 PASS** |
| **P5** 历史读切换 | 历史详情/恢复改基线+action 重放，`PayloadJSON` 退役 | `handler/canvas_history.go`、`canvas/canvas_history.go`、S1 契约守卫扩快照 | `handler/canvas_history.go:40` 不再整份返回；守卫绿 | P2 |
| **P6** 旧机制退场 | ActorHistory 退化、EventJSON 语义归位、dirty/timer 样板收敛 | `commands/document_commit.go`、`user-data-sync.ts`（负责人合并） | 契约测试 + 全量 CI 绿 | P4 + P5 |

**串行/并行**：P1‖P3 并行；P2←P1；P4←P3 且硬依赖 D2 PASS；P5←P2；P6←P4∧P5。后端 P1/P2/P5 全程与 `internal/app` 拆空并行（写域不重叠，gate-review §3:90-94）；P6 涉及并发写集，**只在负责人合并窗口执行**，避开 web i18n / `user-data-sync.ts` / `project.tsx` 未提交改动。

## 6. 契约风险核对矩阵

| 契约 | 本设计落点 | 判定 |
| --- | --- | --- |
| S1 唯一真相源 | `Apply` 只产 `EffectSet`，不建新真相表；§4 基线是投影锚点非业务真相 | 合规（前提：P5 真退役 PayloadJSON） |
| Inverse 不喂前端 | Inverse 仅 history/undo/审计（`canvas-crud-kernel-final-decisions.md:113`） | 合规 |
| A1 复用 commands.Service | 升格 `commands.Service`，不平行写核（`service.go:587`） | 合规 |
| B1 读账本留 adapter | 不进 `Action`；agent adapter 经 `FreshnessPort` 注入 | 合规 |
| D1 走原 `canvasChangeNotifier` | `EffectSet.Notification` 复用，不新增 route（`realtime.go:180-193`） | 合规 |
| C1 低频大批次 | 前端窗口策略不变，不放宽 16ms（门面 plan §6 C1） | 合规 |
| app 拆空不新增生产文件 | 全部新文件落 `commands/` 与 web 新目录（`AGENTS.md:62-65`） | 合规 |
| 前端① 确认基线只能由事件配对域持有 | 统一层不碰 `yingce:canvas-event-confirm-*` 两键（`canvas-event-consumer.ts:246-254`） | 合规（硬约束） |
| 前端② drag/viewport/draft 标 `interactionOnly` 本地聚合 | `CanvasAction.interactionOnly`；viewport 已隔离（`user-data-sync.ts:906-909`） | 合规（前提：draft 从业务 store 移回交互态） |
| 前端③ mutationId 重试不换键、ACK 仅等值匹配 | `Action.ID`=原 mutationId；D2 I-2/I-5（`canvas-frontend-event-consumption.md:77,109`） | 合规 |

## 7. 裁决定稿（U1–U5，用户已拍板）

| # | 裁决 | 定稿结论 | 关键理由 / 落点 |
| --- | --- | --- | --- |
| U1 | action 日志 schema 版本化 | **增 `ActionJSON` 列**（不是新建 `canvas_action_log`） | 落在 `canvas_command_events`（`models_canvas_commands.go:56-64`），与 `EventJSON` 同行、同 `Sequence`、同事务；避免 action 与 Receipt 分表带来的跨表一致性缺口（第五重拷贝）。存量行 `ActionJSON` 为空时读侧降级到 `EventJSON`（`events_public.go:226-231`）。迁移走 GORM AutoMigrate 加列（`migrations_agent.go:108`），v120 接 v119 之后。 |
| U2 | 历史基线表定位 | **复用 `CanvasSnapshot` 改语义**，不新建 `canvas_document_snapshots` | 该表全库不存在（侦察确认，gate-review §1.3:47-49）；基线是投影锚点、非第二真相表。 |
| U3 | Browser 是否补落 `CanvasActorHistory` | **不补；Browser 必须落 action 意图日志**，`CanvasActorHistory` 仅退化为 undo 游标 | 用户裁决「真相全在后端，新设备登录只需同步成后端真相」——Browser 写若不落 action 意图，跨设备同步缺一半记录，故 U3 从「可选优化」升为**必要前提**。现状 `SaveActorHistory` 只在 Agent 路径 `service.go:666`、Browser `document_commit.go:409` 只落 Receipt，P2 必须补齐。 |
| U4 | 前后端刀次先后 | 后端 P1/P2 先行、前端 P3 并行、**P4 硬等 D2 PASS** | 与 `internal/app` 拆空写域隔离（gate-review §3:90-94）；P6 只在负责人合并窗口做。 |
| U5 | undo 归属 | **undo 纯前端交互态**，日志仅供审计回看 | 前端 undo 栈是内存 snapshot（`use-canvas-operation-history.ts` 的 `CanvasSnapshot` + `applyCanvasOperations`；另一套 `lib/timeline/editor-history.ts:11-12` 属 timeline 编辑器），undo 产出的 operations 经 `sameCanvasContent` 去重 + `mutationId` 幂等后本身就是一条 action（ActionJSON 记提交意图），**不需给 undo 单立日志语义**。曾考虑的「业务 undo 另落新 action」为过度表述，已收回。 |

### 7.1 边界裁决：真相在后端 ≠ 前端无状态

用户裁决原文要点：**虽然真相在后端，前端确实持有前端特色的信息与状态，并把操作聚合（含去重等）后再传后端**。这与定稿口径一致——`canvas-patch-retirement-operation-surface.md:26` 原文「前端不一定持有副本……带读写操作请求聚合的一个操作面」，`:30`「不持有业务真相副本，**但持有高频交互态**」，§2 把写聚合层判为保留不动。三层归属如下：

| 层 | 归属 | 证据 | 进 ActionJSON？ |
| --- | --- | --- | --- |
| 业务真相 | 后端字段行 + action 日志 | `canvas_fields`；`canvas_command_events`（`models_canvas_commands.go:56-64`） | 记经聚合去重后提交的那一次 action 意图 |
| 前端操作面状态（交互态 + 写聚合/去重） | **前端保留，刻意不上传** | undo 栈 `use-canvas-operation-history.ts`、`lib/timeline/editor-history.ts:11-12`；去重 `sameCanvasContent`（`user-data-sync.ts:297,402` 等十余处）；幂等 `mutationId`（`:124,518`）；debounce/draft 400ms | **不入**——一条 action = 一次提交，不是一次用户手势；去重前中间态不进日志 |
| 未上传媒体字节 | 前端唯一真相 | `image-storage.ts:78-100` 的 `pendingRemoteUpload` + 同幂等键续传 | **不入** ActionJSON |

**实现约束（由此节锁定）**：ActionJSON 的记录点 = **聚合去重后的提交时刻**，与 Receipt 同行同事务（U1）。前端的交互态/聚合层原样保留，P3/P4 只收口提交入口，不下沉前端状态到后端、也不把中间态灌进日志。

## 8. 证据等级与边界声明

| 等级 | 内容 |
| --- | --- |
| 已抽查复核（本轮只读） | `use-canvas-store.ts:35`、`user-data-sync.ts:1310,1341,1351,1382`、`operations.go:35-46`、`models_canvas_history.go:15`、`handler/canvas_history.go:40`、`canvas/canvas_history.go:129,139-143`、`fieldsource/assemble.go:65-66`、`commands/contracts.go:57,132-141`、`commands/service.go:587`、`commands/document_commit.go:20,284,416`、`models_canvas_commands.go:56-79`、`field_persist.go:357`、`realtime.go:180-193`、`canvas-changes.ts:93`、`canvas-event-consumer.ts:246-254`、基线三文件行数（732/631/4205） |
| 侦察单源（施工前二次核对） | 动作全景、timer/dirty 十余处行号、ChangeSet ①→② 段（`contracts.go:182-193`）、四类读投影完整调用链、迁移号分布、D2 消费链细节 |
| 需实测 | D2 复审修复项与交错 15 例；基线+重放投影正确性；写后冲突率/数据丢失面；守卫全量 |
| 用户已裁决（2026-12-09） | §7 U1–U5 + §7.1 三层边界；裁决理由见 §7 表 |
| 待施工二次核对 | U1 `ActionJSON` 落 `canvas_command_events` 的迁移写法（AutoMigrate 加列 vs 手写 v120）需 P2 agent 按 `migrations_agent.go:108` 现状确认；U3 Browser 落 action 意图的具体事务缝（`document_commit.go:409` 与 `service.go:641` 对齐） |

**边界**：定稿轮**只读代码**，仅修改本 md（状态、§7 定稿、§7.1 边界、§8 声明）；未改任何生产代码/测试/配置，未 commit / push。写域复核：`git status --short` 基线含 web i18n / `main.tsx` / `project.tsx` / `user-data-sync.ts` / `canvas-text-editor-modal.tsx` 等并发改动，`backend/internal/app`、`commands/`、`model/`、`database/` 全干净（`internal/app` 外部在动），本轮一律未碰。**下一轮施工按 §5 分刀派发，写域零重叠、避开并发改动**。
