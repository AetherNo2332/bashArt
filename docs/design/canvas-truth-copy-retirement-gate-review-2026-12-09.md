# 前端业务真相副本退场：门槛复核（第二批侦察）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：§3「`backend/internal/app/` 当前未提交改动」等拆空并行判定；`internal/app` 已删除。
> 仍有效：四处语义（草稿保护/账号切换写回/agent 冲突重放/写后 gap）仍不可强删。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 状态：**只读侦察 + 主 agent 复核结论**，2026-12-09 19:44。未改任何文件、未 commit / push。
> 性质：`frontend-write-aggregation-vs-truth-copy-2026-12-09.md` 的**配套门槛复核**，纳入同一专项体系。第一批（journal 解耦 + draft 归位）已施工，本文复核第二批（删 `acknowledgedProjects`/rebase + 拿 hydrate 加速收益）的触发条件。
> 侦察 agent：history-s1-scout（历史投影）、d2-rebase-scout（D2 事件链）；主 agent 逐条复核关键证据。

## 0. 结论先行

**第二批触发条件均未满足，现在不能删业务副本链路、不能拿 R3 加速收益。** 两项各有一处硬阻塞，且其中一处是设计文档内部的口径矛盾——需先裁决再施工。

| 门槛 | 判定 | 硬阻塞 | 归属 |
| --- | --- | --- | --- |
| ① 历史投影 S1 化 | **未满足** | 历史快照详情/恢复仍读整份 `PayloadJSON`；且**目标表 `canvas_document_snapshots` 不存在**，文档口径自相矛盾 | 后端（需先定口径） |
| ② D2 事件替代 rebase | **未满足** | D2 复审**未 PASS**（`canvas-frontend-event-consumption.md:4`），rebase/ack/LEGACY 基线/全量 GET 仍在主链路 | 前端为主 + 后端确认位点 |
| 前置准备（第一批） | **已完成** | journal request/baseline 结构解耦 + 单一门面已就位，退场改门面即可 | — |

---

## 1. 门槛①：历史投影 S1 化（未满足）

### 1.1 四类读投影现状

| 读路径 | 判定 | handler / service 证据 |
| --- | --- | --- |
| 当前画布 GET | **已 S1 化** | `handler/user_data.go:524-548` → `canvas/user_data.go:241-247` → `repository/canvas_field_source_reads.go:75-81`；响应 `data.project` |
| 分享 GET | **已 S1 化** | `handler/canvas_share.go:61-74` → `canvas/canvas_share.go:123-136` |
| 备份导出 | **已 S1 化** | `handler/user_data.go:427-439` → `canvas/user_data.go:60-69,209-222` |
| **历史快照详情/恢复** | **未 S1 化** | `handler/canvas_history.go:34-40` → `canvas/canvas_history.go:101-111,129,139-143`：读 `PayloadJSON` 整份 JSON 再 upsert |

统一 assemble 函数：`backend/internal/canvas/fieldsource/assemble.go:65-66` `AssembleDocument`，已被前三类读路径调用，**未接入历史读**。

### 1.2 表结构与写入侧

| 项 | 现状 | 证据 |
| --- | --- | --- |
| `CanvasSnapshot.PayloadJSON` | **仍在**，无字段行投影列 | `model/models_canvas_history.go:6-19`，`:15` 为整份 JSON |
| 历史 S1 迁移 | **无** | 最高迁移 v119（`migrations_zzzzzzzzzz_resource_storage_accounting.go:11`）；v115/116 只处理 `canvas_projects`（`migrations_zzzzzzzz_canvas_field_source.go:20-21,69`） |
| S1 契约守卫 | **不覆盖快照** | `architecture/canvas_s1_contract_test.go:14-17,101-129` 只断言 `CanvasProject` |
| 写入侧 | S1 字段行 assemble → 整份 JSON 落列 | `canvas/snapshots/history.go:205,220-225`；Agent `agent_history.go:15-24`；命令层 `commands/document_commit.go:345`；用户保存 `user_data.go:286-334` |

### 1.3 口径矛盾（需裁决，本轮不越权）

`canvas-structured-source-cutover-plan.md` §1.3:57 写：

> 历史快照仍由 `canvas_document_snapshots` / `CanvasActorHistory` 承担，`canvas_fields` / `canvas_entities` 不承担跨 revision 多版本读。

但侦察确认：
- `canvas_document_snapshots` 表**不存在**（全库 `rg` 无命中）
- `CanvasActorHistory`（`models_canvas_commands.go:65-75`）只有 Forward / Inverse **审计语义**，不是可读的完整文档投影

**结论**：历史投影的目标形态在定稿文档内部就不一致。S1 化施工前必须先裁决——是新建 `canvas_document_snapshots` 字段行快照表，还是扩展 `CanvasActorHistory` 支持 assemble，还是让历史快照继续存整份 JSON 但明确"历史是 JSON 投影的合法例外"。这是后端设计决策，不在本专项（前端退场）的裁决范围。

---

## 2. 门槛②：D2 事件替代 rebase（未满足）

### 2.1 D2 状态

`canvas-frontend-event-consumption.md:4` 明确：**"实现已按设计实施，当前处于整阶段独立复审的修复轮（BLOCKED→修复→复核），D2 未 PASS"**，仍有 R5/R6、15 例、恢复计量等待办。

### 2.2 消费链已落地，但为「共存态」

| 环节 | 证据 |
| --- | --- |
| WS → 通知 | `canvas-realtime-client.ts:178-193` → `use-canvas-project-lifecycle.ts:406-414` → `canvas-event-consumer.ts:692-735` |
| 追赶 / 应用 | `consumeCanvasEvents` `:744-774` → `runCatchUp` `:837-1019` → `getCanvasEventPage` `:890-894` → `applyCanvasChangeSet` `:924-943` |
| 落 store | `persist.commit`（acceptProjection seam）`:971-991` → `user-data-sync.ts:533-560` → `useCanvasStore.setState` `:550` |
| React | `use-canvas-project-lifecycle.ts:298-330` → `install-canvas-projection-event.ts:97-150` → `setNodes/setConnections` `:323-329` |

事件侧已按 ChangeSet 安装、无常规全量 GET；**但**安装侧仍以本地确认基线为构造基，草稿路径仍 `rebaseCanvasLocalEdits`（`user-data-sync.ts:539-548`），全量 GET 仍在 bootstrap/reset/load/agent/reconcile（`:386,529,590,1508,1887`）。

### 2.3 副本链路残留（不能删）

`user-data-sync.ts` 中 `acknowledgedProjects` / `rebaseCanvasLocalEdits` / `canvasContentHash` / `sameCanvasContent` 仍在 read/write/agent event/restore/reject/replay 全链路（侦察表见当日工作日志）。D2 自己仍持久化两代 baseline（`canvas-event-consumer.ts:69-72,371-428`），确认位点仍依赖本地 scope 键（`:246-257,318-345`），LEGACY 基线键仍读写（`user-data-sync.ts:78-80,263-293`）。

### 2.4 第一批门面状态（好消息）

`lib/canvas/canvas-mutation-journal-shape.ts` 暴露 6 个门面（`:34-58`），`user-data-sync.ts:30` 已接入，使用点 `:125,315,406,1425-1428,1515,1802,1825` 等；**baseline 组字段无直接读写残留**。`setMutationBaseline` 生产未用。

**结构已收敛，语义未退场**——将来退场只需改门面，但现在强删会破坏四处语义：草稿保护、账号切换写回、agent 冲突重放、写后投影 gap。

---

## 3. 后端可先行切片（与 app 拆空零冲突）

用户指出外部后端重构正在做 `internal/app` 拆空。本轮复核确认：

| 检查项 | 结果 |
| --- | --- |
| `backend/internal/app/` 当前未提交改动 | **无**（外部重构尚未落盘，或已提交） |
| 历史投影相关文件的 git 状态 | **全部干净** |
| 历史投影代码对 `internal/app` 的依赖 | **零 import**（`canvas/snapshots`、`canvas_history.go`、`agent_history.go`、`handler/canvas_history.go` 均无 `internal/app` import） |

**判定**：历史投影 S1 化的写域（model + migrations + canvas/snapshot + handler）与 app 拆空**物理隔离**，可并行施工。但**口径未定是前置阻塞**——必须先定 `canvas_document_snapshots` vs `CanvasActorHistory` vs "历史 JSON 例外" 三选一，才能动手。

---

## 4. 裁决与安全路径

| 步骤 | 内容 | 归属 |
| --- | --- | --- |
| 0 | **先裁决历史投影口径**（三选一），落实到 `canvas-structured-source-cutover-plan.md` 的修订 | 后端设计 |
| 1 | 历史快照 S1 化：新表/扩展 + v120 迁移 + 写入侧 + 读侧 assemble + S1 契约守卫扩到快照 | 后端施工 |
| 2 | D2 复审 PASS、确认位点去本地副本依赖 | 前端为主 |
| 3 | 把页面级字段保护（`install-canvas-projection-event.ts:97-150`）提升为草稿保护唯一承担者并实测 | 前端 |
| 4 | 删 store 层 `acknowledgedProjects` / rebase，拿 hydrate 加速收益 | 前端（改门面即可） |

步骤 1 与步骤 2 可并行（写域不重叠）；步骤 3 必须在 1、2 都完成后才安全；步骤 4 是最后一步。

---

## 5. 证据等级与边界

- **主 agent 逐行复核**：`models_canvas_history.go:15` PayloadJSON 列、`handler/canvas_history.go:40` 返回、`snapshots/history.go:220-225` 写入、cutover-plan §1.3:57 口径、`canvas_document_snapshots` 表不存在、D2 未 PASS 状态、门面接入点。
- **侦察 agent 单源（带 file:line，施工前二次核对）**：四类读投影完整调用链、迁移号分布、D2 消费链细节、残留调用点全表。
- **需实测 / 待后端确认**：历史投影口径裁决；事件 value 同构；`durable_checkpoint` 生产接线；D2 复审修复项；剥离副本后的 hydrate 加速收益与数据丢失率。
- 本轮**只读**：未改生产代码 / 测试 / 配置，未碰并发 session 改动，未 commit / push。
