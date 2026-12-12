# 前端「写侧聚合 vs 业务真相副本」边界专项

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：与 `internal/app` 拆空并行/隔离的写域判定；`internal/app` 已删除，写核在 `backend/internal/canvas/commands`。
> 仍有效：前端只持「确认缓存 + 在途操作 + 水位」的边界结论。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 状态：只读侦察 + 主 agent 复核，**未改生产代码、未 commit / push**。2026-12-09。
> 触发：用户裁决——「前端持有副本服务于：前端先管理前端该管的内容 + 一些 CRUD 前端聚合去重后再发后端」；并修正主 agent 上一轮把「业务真相副本退场」误述为「取消前端状态」的说法。
> 定稿依据：`canvas-patch-retirement-operation-surface.md` §1.1（交互态 vs 业务数据）、`canvas-structured-source-cutover-plan.md` 刀 4、`canvas-frontend-event-consumption.md` D2。

## 0. 结论先行

| # | 结论 | 证据等级 |
| --- | --- | --- |
| C1 | 用户的设计意图**就是仓库定稿口径**，不是推翻它：前端 = 带读写请求聚合的操作面；交互态与写聚合**保留**，业务真相副本 + 三方 rebase **退场**。主 agent 上轮「取消前端副本」的措辞作废。 | 文档定稿 + 源码直读 |
| C2 | 三层机制在当前代码里**确实并存**，但被糊在一条链路里——最核心的耦合点是 `pendingCanvasMutations` journal 同时装「待投递写请求」（应保留）与 `baseline` 确认基线（应退场）。 | 源码直读（主 agent 复核） |
| C3 | 判据在代码里**只在 viewport 一处被显式执行**（`user-data-sync.ts:906-909` 不排云端同步），其余靠命名约定；富文本 draft 每键写业务节点（`canvas-text-editor-modal.tsx:96-98`）是明确的边界越界。 | 源码直读（主 agent 复核） |
| C4 | 后端底座**已基本就绪**：字段行 S1 已落地并 drop 了 `canvas_projects.payload_json`（v115/116，主 agent 复核）。但**历史读投影仍存整份 JSON**（`models_canvas_history.go:15`、`handler/canvas_history.go:40`），且前端 D2 仍持 checkpoint/baseline——所以副本**现在还不能安全退场**。 | 源码直读（主 agent 复核） |
| C5 | R3 的定义必须改写：不是「拆分 hydrate 加速副本装载」，而是「拆分 journal 耦合、保留写聚合、让业务副本随后端读投影完备而退场」。 | 推论（基于 C1–C4） |

---

## 1. 定稿口径 vs 上一轮误述

`canvas-patch-retirement-operation-surface.md` §1.1 的判据一句话：**「这个信息丢了，画布业务内容会不会变？」**

| 类别 | 内容 | 文档判定 | 上轮误述 | 本轮校准 |
| --- | --- | --- | --- | --- |
| 交互态 | 草稿、选中/聚焦、拖拽临时位置、面板展开、未提交表单、undo 未提交段、光标/视口 | 保留，零内核交互 | 被归入「前端副本」 | **保留** |
| 业务 CRUD | 节点/连线字段值、增删、顺序 | 聚合后走内核，保留写侧聚合 | 未单独区分 | **保留并强化** |
| 业务真相副本 | store 整份画布 + 三方 rebase + 写后全量 GET | 退场（刀 4） | 被说成「取消前端状态」 | **退场，但需前置条件** |

一句话修正：**退场的是「副本」这个数据结构，不是「前端持有状态」这件事。**

---

## 2. 写侧聚合层（保留，不动）

| 机制 | 窗口 | flush 触发 | 失败 / 幂等 | 位置 |
| --- | --- | --- | --- | --- |
| editor debounce | 1500ms | 定时器 / `flushSave()` | `saveChain` 串行，失败保留 dirty | `web/src/stores/editor/editor-store.ts:21,74,98-105,200-206` |
| canvas 写队列 | journal 写入时 400ms，否则 0ms | `writeQueuedCanvasPersist()` / `flushCanvasStorePersistence()` | token + `journalTokens` 幂等；失败保留队列与 journal | `web/src/stores/canvas/use-canvas-store.ts:241,342,362,666-713` |
| asset 写队列 | 入队即写，latest-token 合并 | `writeQueuedAssetPersist()` / `flushAssetStorePersistence()` | `rebaseAssetSnapshot` 三方 + tombstone | `web/src/stores/use-asset-store.ts:114,169-178,180,209-229,250-269` |
| 远端自动保存 | 首队列起 5s，最长 1.2s 后发 | 定时器 / `saveRemoteUserDataNow()` | mutationId + journal 先落盘再发；重试 2/4/8/16/30s | `web/src/services/user-data-sync.ts:99-105,999-1016,1029-1039,1223,1417-1446` |
| 操作分批 | 500 op/批 | 前批回执后立即下一批 | 每批新 mutationId + 上批 revision 作 baseRevision | `web/src/services/canvas-mutation-batches.ts:4,22-41` |
| agent 刷新批处理 | `batchMs??40`，距上次刷新 ≥ `refreshIntervalMs??1000` | `flush()` | 失败 onError 并重排；realtime 健康时跳过 | `web/src/services/agent-canvas-sync.ts:43-73` |
| 事件追赶通知批 | 40ms，single-flight | 定时器 | 确认位点持久，失败续追 | `web/src/services/canvas-event-consumer.ts:263,711-735` |
| 其他 | presence 50ms（replaceable）/ 资源签发 100 条 16ms / viewport 本地 500ms | — | — | `canvas-realtime-client.ts:247-255`、`api/resources.ts:428-440`、`use-canvas-project-lifecycle.ts:444-463` |

**判断**：这一层是用户说的「CRUD 前端聚合去重后再发后端」的实体，是刻意设计、不该在副本退场时被顺带删除。注意 `editor-store.ts` 的 debounce 保存能力**在生产 `web/src` 无 `createEditorStore` 调用**，仅测试/Provider 使用——不要把它当成主链路。

---

## 3. 交互态层（保留，一处越界）

| 内容 | 存放 | 落盘 / 丢失后果 | 是否越界写后端 |
| --- | --- | --- | --- |
| 草稿文本 | `canvas-text-editor-modal.tsx:49-56` title/markdownContent | 组件态；关闭丢失 | **越界**：富文本 `onUpdate` 每键 `publish()`（`:96-98`）→ `project.tsx:3971-3977` 写节点 → lifecycle `:432-442` 写 store。仅靠 5s 窗口聚合，不是纯交互态 |
| 选中 / 聚焦 | `project.tsx:426-428`、`use-canvas-ui-store.ts:7-12` | useState / 内存，刷新即丢 | 否 |
| 拖拽临时位置 | `use-canvas-selection-controller.ts:104,223-295`、`use-canvas-render-model.ts:298-309` | 仅渲染偏移，松手才写节点 | 否，逐帧不写请求 |
| 面板展开 / dock | `canvas-node-prompt-panel.tsx:140-151`、`use-global-agent-store.ts:43-56,115-128` | 组件态；dock 写 localStorage 150ms | 否 |
| 未提交表单 | `canvas-character-reference-modal.tsx:68-74`、`canvas-asset-view.tsx:265`、`canvas-timeline-dialog.tsx:110-134` | 组件 draft + dirty，保存才提交 | 否 |
| undo 未提交段 | `use-canvas-operation-history.ts:233,283,333-353`、editor-store `:26,133` | 内存栈（上限 10），刷新丢 | 否 |
| 光标 / 视口 | `project.tsx:424,517`、`use-canvas-viewport-controller.ts:60-80` | viewport 本地落盘；`canvas-content.ts:4-15` 从内容哈希排除；rebase 保留本地值 `canvas-sync-rebase.ts:107` | **已显式隔离**：`user-data-sync.ts:906-909` viewport-only 不排云端同步（主 agent 复核） |

**唯一越界点**是富文本 draft 每键进业务 store。这不是「每帧打内核」（有 5s 聚合），但把交互态塞进了业务副本，导致 draft 参与 `sameCanvasContent` 脏判断与 rebase。整改方向：draft 留在组件/局部 store，blur 或提交点才翻译成节点写请求——对应文档 §1.1 的「单一转译函数」建议。

---

## 4. 业务真相副本 + rebase（退场对象）

| 机制 | 位置 | 职责 / 调用流程 |
| --- | --- | --- |
| `acknowledgedProjects` | `user-data-sync.ts:69,271-300,315-321,877,444,457,559,633,1557` | 确认基线；read/write/agent event/restore 全链路；dirty 判定 `:407,604,1710,1903` |
| `rebaseCanvasLocalEdits` | `lib/canvas/canvas-sync-rebase.ts:49-110`（字段/文本/富文本/顺序/task 绑定三方合并） | read `:423,431,433`、event `:552`、agent `:615`、reject `:1521,1551`、replay `:1786`、write 回执 `:1895`、统一包装 `:302-306` |
| `canvasContentHash` / `sameCanvasContent` | `lib/canvas/canvas-content.ts:18,50` | 脏判断、确认基线校验（主 agent 复核 `:1-18`） |
| asset 三方合并 | `lib/asset-storage-revision.ts:155-224` | 本地写 `use-asset-store.ts:159,378,385`、远端 read `:691`、生成写回 `user-data-sync.ts:1625` |
| 本地 IndexedDB 三方副本 | `lib/canvas/canvas-storage-revision.ts:386-407` | `use-canvas-store.ts:182,334,611`、journal 写前记录 `:82-117` |

---

## 5. 核心耦合：`pendingCanvasMutations` journal

类型定义 `web/src/services/user-data-sync.ts:70-81`（主 agent 逐字复核）：

```
request + remainingOperations   ← 应保留的「待投递写请求缓冲」
sentMutationIds / projectId / prepared / localPrepared / editVersions / editSession / createdAt
baseline / rebaseSource         ← 应退场的「业务真相副本」
```

| 维度 | 证据行号 |
| --- | --- |
| 落盘 key / 加载 / 持久化 / 账号重置 | `:83`、`:112-141`、`:252-262`、`:943` |
| `baseline` 写入 | `:321,825-832,1430-1433,1530-1540,1781-1808` |
| `baseline` 读取 | `:411,178-198,1831,1520` |
| `request` 写入 | `:133,1435-1440,35-41,1853-1865,1907-1908` |
| `request` 读取 / 重放 | `:521-524,1417-1446,1815-1828,1453-1463` |

**剥离 baseline 会破坏的语义**（按风险排序）：

1. 草稿保护 `:547`（journal 存在性可兜底，但 store ≠ 确认基线分支失去可信 base）
2. 账号切换 / 重载写回 `:321,825-832`（确认基线可能陈旧）
3. Agent 冲突重放 `:1430-1435,1520-1541`
4. 写后投影 gap `:1781-1808`
5. 空 patch / before 修复 `:178-198`

**命名混用**（文档 §1.1 建议显式 `draft*/pending*/committed*` 还未落地）：
- `pendingCanvasMutations` 同时装请求与确认基线（`:70-81`）
- `acknowledgedProjects` 实为 committed 基线却叫 acknowledged
- `draftProtected` 混合 journal/store 谓词（`:547`）
- `CanvasPersistenceJournal`（本地写前日志 `use-canvas-store.ts:82-92`）与远端 `canvas-mutation-journal` 同名
- 文本 draft 每键写业务节点（§3）

---

## 6. 后端就绪度（主 agent 复核后的校准）

侦察 agent 报告的三处路径偏差已修正：`contracts.go` 真实路径是 `backend/internal/canvas/commands/contracts.go`（不是 `backend/internal/canvas/contracts.go`）。

### 6.1 已落地

| 能力 | 证据 |
| --- | --- |
| 字段行 S1 真相源 | `migrations_zzzzzzzz_canvas_field_source.go:17-24,51-83`：v115 backfill 建 `canvas_entities/canvas_fields`，v116 `ALTER TABLE canvas_projects DROP COLUMN payload_json`（主 agent 逐行复核） |
| 统一 CRUD 内核 | `canvas/commands/contracts.go:33-48,132-141,176-194`；`service.go:473-500,536-642`；`planner.go:15,263-311`；批量 500 `batch_document.go:41-42,232-233` |
| 变更集投递（实际链是 notifier + **WebSocket**，非 SSE，也非 AfterCommit） | `field_persist.go:346-357` → `canvas_change_notifications.go:29-33,84-100` → `app/service.go:248-253` → `realtime.go:170-194` → `canvas_realtime.go:13-35`；`AfterCommit` 仅测试 `no_op_test.go:92,136` |
| GET / 备份读投影 | `backend/internal/canvas/user_data.go:209-247`、`handler/user_data.go:427-439,524-549`；分享 `canvas_share.go:123-136` |
| Agent checkpoint / recovery | `cloud_agent_checkpoint.go:111-144`、`cloud_agent_worker_recovery.go:249-260`（但 `durable_checkpoint` 的**生产接线**尚未证实） |

### 6.2 缺口（决定副本现在不能退场）

| 缺口 | 证据 | 影响 |
| --- | --- | --- |
| **历史读投影仍存整份 JSON** | `model/models_canvas_history.go:15` `PayloadJSON string gorm:"type:text;not null"`；`handler/canvas_history.go:40` 把它原样塞进 `project` 字段返回。v116 drop 的是 `canvas_projects.payload_json`，**历史表是另一列，未 S1 化** | 历史/分享回看仍依赖整份文档投影，前端无法只靠字段行渲染历史 |
| 前端 D2 仍持 checkpoint / baseline | `web/src/services/canvas-event-consumer.ts:843-959` | 事件消费没有替代 rebase，反而在事件侧新增了一份状态 |
| 前端 rebase 仍在主链路 | `web/src/services/user-data-sync.ts:305,423,552,615,1521,1786,1895` 等（§4） | 副本未退场 |
| 媒体字节边界仍成立 | `web/src/services/image-storage.ts:69-95` 前端 pending 上传；后端只存指针 | 这是**应保留的前端真相**，不应随副本一起退场 |
| durable_checkpoint 生产接线未证实 | 仅见结构定义与 recovery 调用 | 「浏览器退出 agent 仍继续」需要生产链路实证 |

---

## 7. 账号切换 / 新设备登录：现状与缺口

| 事实 | 位置 |
| --- | --- |
| 切号先 flush 本地队列再 reset 同步态 | `web/src/lib/user-session.ts:25-35` |
| 身份写入前重置内存、清空 agent 上下文 | `user-session.ts:55-99` |
| hydrate 串行等本地 4 读 + 6 rehydrate + 远端基线，注释明确安全语义 | `user-session.ts:81-86,101-133` |
| 同步态清空 / epoch 递增 | `user-data-sync.ts:923-954` |
| journal 与确认基线按 userId 分区 | `user-data-sync.ts:83-93,107-111,271-300` |
| 仍无纯投影渲染路径 | `use-canvas-project-lifecycle.ts:128-129` 等 `hydrated && sessionHydrated`；基线建立仍读本地缓存 `user-data-sync.ts:312-321,773-885`；dirty 依赖本地 `remoteContentHash` `:406-407,815`；事件确认位点依赖 scope 持久键 `canvas-event-consumer.ts:503-567` |

**对用户设想的判断**：「新设备登录只需同步成后端真相」的**后端业务状态**条件已接近具备（S1 + 内核 + WebSocket 投递 + GET/备份/分享投影），但**历史投影 S1 化**与**前端事件链去副本**是两道硬门槛；媒体字节的前端真相边界维持不变。

---

## 8. R3 改写建议（待用户裁决，本轮未施工）

| 原 R3 | 改写后 |
| --- | --- |
| 拆分 `auth-ready` / `data-ready`，加速副本装载（100–800ms 估算） | ① 保留写聚合与交互态；② 拆 `pendingCanvasMutations` 的 `request` 与 `baseline`，request 层独立成「投递缓冲」；③ 富文本 draft 从业务 store 移回交互态，blur 才转译；④ 等历史投影 S1 化 + D2 事件替代 rebase 后，再删 `acknowledgedProjects` / rebase 链路 |

**施工顺序硬约束**：② ③ 可先行（局部、低风险，不改数据语义）；① 的加速收益必须等 ④ 完成后才能安全拿到——否则就是给「前端持有副本」打补丁，与定稿方向相反。

### 最小就绪门槛（MVP，全部满足才谈副本退场）

1. 历史快照投影 S1 化（`CanvasSnapshot.PayloadJSON` 退役）
2. D2 事件消费链替代 rebase / 全量 GET，且确认位点不依赖本地副本
3. 媒体字节 pending 上传有独立补偿路径（当前 `image-storage.ts:69-95` 已具备雏形）
4. `durable_checkpoint` 生产接线实证

---

## 9. 证据等级与边界声明

- **主 agent 逐行复核**：`PendingCanvasMutation` 类型与 viewport 隔离、富文本 draft 每键写、交互字段排除、v115/116 迁移与 drop 列、历史快照 PayloadJSON 列与 handler 返回。
- **侦察 agent 单源（带 file:line，未逐行复核）**：§2 各聚合窗口精确行号、§3 交互态各组件位置、§4 rebase 各调用点、§6.1 内核与投递链行号、§7 切号与 hydrate 行号。施工前需按行号二次核对。
- **待实测 / 待后端确认**：剥离 baseline 后的冲突率与数据丢失面；R3 收益 100–800ms 仅为估算；内核 CAS/幂等是否覆盖多标签并发写；`durable_checkpoint` 是否生产接线。
- 本轮**只读**：未改生产代码 / 测试 / 配置，未碰并发 session 的 `t8-*`、i18n、`main.tsx` 等未提交改动，未 commit / push。

---

## 10. 配套门槛复核（第二批侦察）

本文 §8 列的第二批触发条件（历史投影 S1 化 + D2 事件替代 rebase）已于 2026-12-09 19:44 完成只读复核，**结论：两项均未满足，暂不删副本链路**。详见配套文档：

**[`canvas-truth-copy-retirement-gate-review-2026-12-09.md`](./canvas-truth-copy-retirement-gate-review-2026-12-09.md)**

含四类读投影 S1 化状态表、历史投影口径矛盾裁决点（`canvas_document_snapshots` 表不存在）、D2 未 PASS 证据、第一批门面收敛状态、以及与 `internal/app` 拆空的写域隔离判定。两份文档纳入同一专项体系。
