# 字段行原生化写/冲突设计（替代"删前端 rebase"路线）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：「不触碰 `backend/internal/app/*`」的写域隔离前提；`internal/app` 已删除，隔离对象改为 `backend/internal/agent/**`。
> 仍有效：字段行原生化、`idCounters` max 合并、确认水位属前端本地进度的判定。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

日期：2026-12-09；方向裁决补充：2026-12-10
状态：专项设计定稿 + 用户方向裁决（前端字段级引擎 + 纯前端撤销 + 后端只记录）
适用：D2 退场第 3/4 项重排、Action 行为模块 P4 前置修订、撤销/前进机制归属

> **2026-12-10 用户方向裁决（覆盖 §7 原待裁决项）**：既然后端是 node 字段级引擎，前端也做成字段级引擎——撤销/前进、聚合上传都按字段粒度；聚合上传的是收敛后的字段终态（`甲:C,乙:A`），不是 `A→B→C` 操作序列；只做前端级撤回，不做 git 式全量多粒度历史记录体系；后端可以记录，但不做撤销等复杂操作。此方向与 U5（设计文档 `:184`）"undo 纯前端交互态，日志仅供审计回看"一致，是对它的强化与具体化，见 §7。

---

## 0. 一句话结论

画布变成字段行后，**"整份副本 + 三方 rebase + 临时 batch"这套机制的地基已经消失**：后端写核原生具备字段主键隔离、revision 单调、字段级 CAS、批量幂等、字段级 delta 事件。正确的退场不是"等 Action 空壳层补齐能力再删前端"，而是**前后端都做成字段级引擎**——后端用字段行原生能力裁决，前端按字段粒度做聚合上传（收敛终态）与撤销/前进（纯本地交互态）。冲突按"不相交 / 同字段"分层：不相交交字段行原生（绝大多数），同字段走字段级 CAS 409 重算终态。**不做 git 式多粒度历史体系**：后端只记录（ActionJSON 日志、快照回看），撤销纯前端。前端临时 batch 中后端已有对应物的部分逐项删除。

---

## 1. 为什么原路线走不通（问题重述）

上一轮已核实：`backend/internal/canvas/commands/effects.go:10-11` 注释原文"P1 不接线、不提供实现，生产调用链保持一字不改"。`Apply` / `ActionToCommand` / `PersistAction` 只在 `*_test.go` 与历史重放（`history_projection.go:195`）调用。**Action 层是空壳语义层**，等它补齐 5 项能力再删前端 rebase，等于等一个尚不存在的能力——方向错了。

真正在生产写核里跑的是字段行链路，它比 Action 空壳层强得多。本设计只依赖字段行写核已经存在的能力，不引入新的抽象层。

---

## 2. 字段行写核已有的原生能力（侦察 + 复核确认）

| 能力 | 实现 file:line | 语义 | 直接消解前端什么 |
|---|---|---|---|
| 叶子字段主键 | `model/models_canvas_commands.go:35-44` | PK=(canvas_id, epoch, entity_key, path) | **整份 rebase 的地基**：改 A 字段不碰 B 字段，不相交编辑天然无冲突 |
| revision 单调 upsert | `repository/canvas_field_source.go:173-186` | `ON CONFLICT ... WHERE canvas_fields.commit_revision <= EXCLUDED.commit_revision`，`CreateInBatches(...,200)` | 迟到写丢弃 = 删除不复活 + 后端自带幂等顺序 |
| 实体 CAS + Generation | `canvas_field_source.go:103-139,152-171` | `WHERE version=? AND deleted=false`，RowsAffected≠1 判冲突 | 生死围栏，前端无需维护删除副本 |
| 字段级 CAS | `commands/field_merge.go:94-153` | `validateFieldBaselines` 逐字段比对 before，不一致 `entity_version_conflict`(409)，整批不落库 | 冲突检测下沉服务端；前端不必整份三方合并来"发现"冲突 |
| 批量 + 幂等 | `canvas/operations.go:22-57`、`operations_apply.go:34-60,110-138` | MutationID digest 去重、`≤500 op` 单事务、`TryCreateCanvasMutationReceipt` + digest 校验 | 前端"攒 ≤500 op batch"和"自攒 ACK"冗余 |
| receipt / 回执去重 | `commands/contracts.go:33-48`、`service.go:473-586,689-732` | 同行落 EventJSON+ActionJSON，receipt 存 resultJSON | 前端 ACK 可直接消费后端回执 |
| 字段级 delta 事件 | `commands/contracts.go:167-182`（`ChangeSet{Entities,Fields,NodeOrder,...}`）、`commands/events_public.go:63-76` | 事件带 `changes`，非整份 project（reset 例外） | 前端可按字段精确安装，不必整份 project 比较 |
| ChangeSet 应用 | `web/src/lib/canvas/canvas-changes.ts:93-180` | 实体按 id、字段按顶层键应用 | 已存在的前端 delta 应用器，`installCanvasProjectionEvent` 多数安装逻辑可改走它 |
| 引用重投影 | `references/reconcile.go:49-173`、`commands/planner.go:153` | 按声明重建边 + 环检测 + 去重；写侧 `operations.go:442-443,466-467` 拒悬空 | 引用完整性"服务端真相"已具备 |
| task 时间戳单调 | `canvas/operations.go:230-298,370-412` | taskId 围栏 + 仅较新时间戳落盘 | task 裁决部分具备 |
| ETag/304 | `handler/user_data_canvas.go:57-62` | 条件请求已支持 | 整份核对可保留但不必每次全量 |
| 节点租约 | `canvas/edit_leases.go:43-80` | 编辑锁（与前端配对锁不同层） | 可辅助但不能替前端 Web Lock |

复核命令：
```
grep -n "commit_revision <= EXCLUDED\|OnConflict\|CreateInBatches" backend/internal/repository/canvas_field_source.go
grep -n "FieldBaselines\|entity_version_conflict\|validateFieldBaselines" backend/internal/canvas/commands/field_merge.go
grep -n "MutationID\|TryCreateCanvasMutationReceipt\|len(req.Operations) > 500" backend/internal/canvas/operations_apply.go
grep -n "type ChangeSet\|type EntityChange\|type FieldChange" backend/internal/canvas/commands/contracts.go
```

---

## 3. 冲突语义分层（本设计的地基）

整份 JSON 时代只有一个冲突模型：**整份文档两人同时改 → 整份三方 rebase**。字段行时代要拆成两层，绝大多数场景根本不进冲突处理：

### 3.1 不相交编辑（disjoint，绝大多数）

- 场景：标签 A 改节点 1 标题、标签 B 改节点 2 背景；或 Agent 写 generation 字段、用户改文本字段。
- 字段行行为：两种子情况都由后端原生覆盖，**无冲突、无 409、无需 rebase**：
  1. 不同 `(entity_key, path)` → 不同字段行，各自 upsert，互不可见。
  2. 同字段但 `commit_revision` 单调递增 → 后写直接覆盖前写（LWW），`WHERE commit_revision <= EXCLUDED` 保证不乱序。
- 前端：按 `ChangeSet` 字段级 delta 安装（`canvas-changes.ts` 已是现成应用器），删掉整份 project 比较与整份本地副本。

### 3.2 同字段冲突（same field，少数）

- 场景：两个标签同时改同一段富文本、同一 counter。
- 字段行行为：字段级 CAS（`field_merge.go:94-153`）比对 before，不一致返回 `entity_version_conflict`(409)，**整批不落库**（`field_merge_test.go:117,261` 已验证）。先提交者赢。
- 前端：不再做整份 rebase，只做**字段级重试**——用 409 带回的服务端新基线，重算冲突字段的 delta 再提交。

> 关键：分层后，前端 rebase 的触发面从"每次安装投影"收缩到"仅 409 冲突字段"。这就是退场能拿到的核心收益。

---

## 4. rebase 五项职责的落点重排

前端 `canvas-sync-rebase.ts:11-110` 的五项正确性，逐项重新归属：

| 职责 | 字段行后端现状 | 新落点 | 缺口 / 补齐（最小） | 归属 |
|---|---|---|---|---|
| ①富文本字段级合并 | 字段级 CAS 拦截 409；patch 是整字段值，无字符级 merge（`field_merge.go:94-153`） | 不相交段落走字段 patch；同段落冲突走 409 + 前端**单字段** merge 重试 | 若要求"无感合并"，保留 `mergeCanvasRichText` 但从整份 rebase 中剥离为单字段修复器；若接受提示重试，可不补 | 前端降级 / 协议裁决 |
| ②idCounters 高水位 | `set_field` 整值 before CAS，无 max 守卫（`operations.go:492-523`） | 后端原生 `max(before,local,remote)` | 后端 set_field 加 max 合并（counter 字段白名单）；前端重试取 max | **后端补**（小） |
| ③引用连接投影 | 写侧重投影 + 悬空边拒绝已具备（`reconcile.go:49-173`、`operations.go:442-443`） | 后端权威；读侧 `assemble.go:175-195 buildOrderedCollection` 需补端点存在过滤 | 读侧加"两端节点存在"过滤 | **后端补**（小） |
| ④task 绑定/结果裁决 | 仅 `taskUpdatedAt` 单调（`operations.go:230-298`） | 服务端真相；前端不再裁决 | 补 task 绑定/结果字段的时间戳/版本裁决 | **后端补**（中） |
| ⑤删除不被迟到编辑复活 | revision 单调 + 多层 Deleted/Generation 已具备（`canvas_field_source.go:173-186`） | 后端原生，已闭合 | 无 | 已具备 |

**结论**：5 项中 1 项已闭合（⑤）、1 项需协议裁决（①）、3 项后端小到中量补齐（②③④）。补齐这 3 项后，前端 rebase 可以安全降级为"字段级冲突修复器"。

---

## 5. 前端 batch/journal 机制处置表

| 前端机制 | 后端现成对应 | 判定 | 依据 / 说明 |
|---|---|---|---|
| 攒 ≤500 op 提交 | `operations_apply.go:35` 上限仍在、单事务 `document_commit.go:88-116` | **可删攒批逻辑** | 后端已单事务原子提交；前端可即时发单请求，服务端分片 |
| 自攒 ACK / sentMutationIds | `contracts.go:33-48`、`events_public.go:67-91`、receipt resultJSON | **可简化** | 写响应回 Receipt 后，ACK 直接消费后端回执；需补"写响应回 Receipt"（当前 `handler/user_data_canvas.go:133` 仅回 id） |
| MutationID 恒定重放键 | `operations_apply.go:115-134` digest 去重 | **可简化（不可删）** | 后端 receipt 幂等，但前端仍需稳定 ID 做网络重试去重；语义从"重放键"简化为"请求去重键" |
| 自算水位 / 双键确认基线 | `events_public.go:82-91`、`repository/canvas_events_read.go:14-50`（全局 seq） | **可简化，不可全删** | 后端有全局 seq，但前端"确认位点"是本地消费进度，字段行不替代（见 §6） |
| 整份 GET / ETag-304 核对 | `handler/user_data_canvas.go:57-62` | **可降频** | ETag 已支持；改字段级 delta 后不必每次整份 GET |
| 草稿 journal（本地未确认编辑） | 无对应 | **必须留** | 是"本地草稿真相"，后端无此状态；删了丢未同步编辑 |
| 跨标签 Web Lock + 配对双键 CAS | `edit_leases.go:43-80`（不同层） | **必须留** | EditLease 不保护本地配对写；Web Lock 是浏览器级互斥 |
| LEGACY 键 `yingce:canvas-confirmed-baselines` | 无对应 | **必须留（退役最后一步）** | 历史基线隔离，待整条新链稳定后单独退役 |

补齐清单（后端，只描述）：① 写响应回 Receipt；② 服务端 confirm-checkpoint + CAS（可选，简化前端双键）；③ 放宽 500 op 上限或服务端分片；④ 事件页条件读。

---

## 6. install 谓词 9 字段在字段行下的处置

`install-canvas-projection-event.ts:22,119-160` 的页级谓词（第 2 项已纳管 viewport 为第 9 字段）：

| 字段 | 字段行下是否仍需页级保护 | 依据 |
|---|---|---|
| nodes | 实体按 id delta 安装；**同 id 本地草稿仍需保护** | ChangeSet `Entities[]` 带 id（`contracts.go:167-172`）；`canvas-changes.ts:93-180` 已按 id 应用 |
| connections | 同 nodes | 同上；引用完整性由后端 reconcile 保证 |
| chatSessions | 顶层字段 delta 足够；脏数组需保护 | `Fields map[string]FieldChange` |
| activeChatId / canvasAppearance / backgroundMode / showImageInfo / referenceFieldsVersion | 顶层字段 delta 足够；仅"本地已改同字段"需保护 | 标量按值比；不相交字段天然不冲突 |
| viewport | **不进权威比较，始终保留本地** | `canvas-content.ts:5-15`、`user_data.go:310-316` 已将 viewport 排除内容哈希 |

**判定**：install 谓词可从"整份 project 比较 + 9 字段合并"降级为"按 ChangeSet delta 安装 + 仅保护本地脏字段"。`installCanvasProjectionEvent` 的多数逻辑可改走现成的 `canvas-changes.ts` 应用器。

**但双键确认基线不可由字段行替代**：`canvas-event-consumer.ts:246-257,974-1010` 的确认水位是本地消费进度（"我看到哪一条事件了"），字段行模型没有这个状态。这条留在前端，只做简化（单水位替代双键哈希 CAS，若后端补 confirm-checkpoint）。

冲突默认值：渲染态本地未确认编辑赢（`install...:50-52`、`user-data-sync.ts:531-543`）；确认基线恒为远端纯 P；提交时由后端实体 CAS / 字段 CAS 裁决（`canvas_field_source.go:118-132`、`operations_apply.go:83-88`）。

---

## 7. 前端字段级引擎 + 撤销归属（用户 2026-12-10 定稿）

### 7.1 用户的方向裁决

> 既然后端已是 node 字段级引擎，前端也做成字段级引擎：撤销/前进、聚合上传都按字段粒度。例：node1 的甲字段 A→B→C、新增乙=A，前端聚合后只上传收敛终态 `{甲:C, 乙:A}`，不是 `A→B→C` 序列；之后仍能继续改某字段。前端支持撤销/前进即可（有界步数，见 §7.6）；不做后端的历史重放/全量多粒度历史体系；后端可以记录，但不做撤销等复杂操作。

**2026-12-10 补充澄清**：用户进一步明确——"支持撤销/前进并非不能做 git 式历史，因为要支持步数回调；libtv 支持动作撤销与恢复撤销，但只保留最近 50 步，50 步前成为确定 snapshot 不可撤销态"。即：**有界步数的撤销栈是要做的（前端、有限窗口 + 更早状态固化为不可撤销快照）**；被拒绝的只是**后端无界的 Action 逐步重放历史体系**。这一区分已落入 §7.2 与 §7.6。

### 7.2 概念澄清（三件事不是一回事）

| 概念 | 实际所指 | 用户方向 |
|---|---|---|
| **三个门面** | 前端编辑面 / agent 编辑面 / 程序性编辑面三个**编辑入口**（`canvas-json-source-three-surface-facade-plan.md:11,16`），与历史无关 | 不动——这是编辑入口边界，不是历史体系 |
| **有界撤销/前进（undo/redo，Ctrl+Z）** | 纯前端交互态：`use-canvas-history.ts:81-186`（实体 patch 栈 180ms/50 步，`slice(-49)` 丢弃最旧）、`use-canvas-operation-history.ts`（Agent 批次快照 10 步）；同类先例 `lib/timeline/editor-history.ts:7,22-26`（200 步全量快照，超限 shift） | **要做，保留前端**：有限窗口内可逐步回退/前进，超窗状态固化为不可撤销基线。按字段级引擎改造（见 §7.3/§7.6），后端不参与 |
| **后端 git 式多粒度历史体系** | `CanvasActorHistory` Forward/Inverse + 显式基线 + Action 逐步重放（`commands/history_projection.go:168-204`、`history_replay_adapter.go:17-36`、`canvas_history.go:120-194`） | **不做/冻结**：用户要的撤销是**前端有界栈**，不是后端无界重放；且 `Apply`/重放从未接生产写核（只测试与历史读调用） |

**与既有裁决一致性**：U5（`canvas-unified-action-behavior-module-design-2026-12-09.md:184`）已定"undo 纯前端交互态，日志仅供审计回看"；P5 历史读路径（`handler/canvas_history.go:38-52`）服务的是**历史快照抽屉的只读回看/恢复**，不是 undo 按钮——二者不冲突。用户方向是对 U5 的强化，不需要推翻既有裁决。

### 7.3 前端字段级引擎的落地边界（侦察实证）

| 维度 | 当前形态（file:line） | 用户方向要求 | 差距 |
|---|---|---|---|
| 上传粒度 | `buildCanvasOperations` 已是"基线→终态"字段 diff（`patch_node`/`set_field`），journal 内是操作序列（`user-data-sync.ts:1299-1375`） | 上传收敛字段终态 | **已基本具备**：需把 journal 语义从"操作序列"明确为"字段终态"，去重按字段路径而非 op 序列 |
| 撤销粒度 | 实体 before/after patch、Agent 批次整快照（`use-canvas-history.ts:147-186`） | 字段级撤销/前进 | **需改造**：patch 从实体级降到字段级；自由撤销栈保留前端内存 |
| store 粒度 | 整份 `CanvasProject` + 整 node 数组（`use-canvas-store.ts:21-46`） | 字段级引擎 | **可选深化**：字段级 diff 已够用，store 不必强拆成字段 Map（避免过度设计） |
| 富文本 draft | `canvas-text-draft-queue.ts` 已是字段级终态聚合 | 保持 | 已符合，无需改 |

### 7.4 冲突协议（替代原 A/B 裁决）

用户方向实质是"字段级引擎 + 字段终态上传"，因此冲突处理不再是"A 纯 409 vs B 单字段 merge"二选一，而是：

- **不相交字段**：字段行原生并发，无冲突（§3.1）——绝大多数场景。
- **同字段**：字段级 CAS 409（`field_merge.go:94-153`），前端作为字段级引擎可基于新基线**重算该字段终态**后重提。富文本的字符级无感合并降级为**可选增强**，不是退场前置——用户明确优先"字段级终态聚合 + 简单可靠"，不优先无感合并。
- **结论**：原推荐的方案 B（单字段 merge 修复器）不再是硬前置，转为可选增强；退场不被它阻塞。

### 7.5 后端取舍（用户"可记录、不做撤销"）

| 后端产物 | 性质 | 判定 | 依据 |
|---|---|---|---|
| `ActionJSON` 列 + 双写点（v120） | append-only 提交意图记录 | **保留** | 正是"后端可以记录"；`document_commit.go:407,483` 生产写 |
| `ChangeSet` / `CanvasCommandEvent` | 字段级事件投递 | **保留** | 字段级 delta 是前端引擎的消费输入 |
| `CanvasSnapshot` + `PayloadJSON`（5min/20条） | 历史快照**只读回看/恢复** | **保留** | 历史抽屉产品功能，非 undo；用户未要求删 |
| `CanvasActorHistory` Forward/Inverse | undo 游标/重放素材 | **冻结为只记录** | 生产写仍在（`service.go:666`），但不接撤销 API；`commands/history.go` 的 Undo/Redo 仅测试调用、无 HTTP 路由 |
| `commands/history_projection.go` / `history_replay_adapter.go` | 后端 Action 逐步重放 | **冻结（明确）** | 用户要的是前端有界撤销栈、不是后端无界重放；且未接生产写核，冻结零成本 |
| `effects.go` 未接线 port / `MergeEffects` | 重放聚合 | **收缩** | 全无生产调用 |
| v121 `BaselineJSON` | 重放基线 | **随 P5 历史读保留** | 服务快照详情投影，非撤销；若后续连历史投影一起砍再一并裁决 |

### 7.6 有界撤销栈设计（libtv 模式，前端）

用户明确要撤销/前进，且接受"有界窗口 + 更早状态固化"的 libtv 模式。这不是 git 式后端历史，而是**前端有界快照栈**：

| 要素 | libtv（用户举例） | 仓库内先例 | canvas 落地 |
|---|---|---|---|
| 撤销单位 | 动作（action） | timeline `editor-history.ts`：全量 `TimelineProject` 快照；canvas `use-canvas-history.ts`：`CanvasHistoryPatch` | **字段级 patch**（用户方向），比整份快照轻、比动作序列稳 |
| 步数上限 | 最近 50 步 | timeline 200 步、canvas 50 步（`slice(-49)`） | 沿用可配置上限（默认 50，与现 canvas 一致） |
| 超窗处理 | 50 步前成为确定 snapshot 不可撤销 | timeline `undoStack.shift()` 丢最旧；canvas `slice(-49)` 同 | 窗口滑出即**固化为不可撤销基线**——该状态已是后端确认真相，前端不再保留其撤销路径 |
| 前进（redo） | 恢复撤销 | timeline `redoStack`；canvas `future` 栈 | 对称 redo 栈；产生新编辑时清空 redo（新分支） |
| 与同步的关系 | 本地交互能力 | 撤销产出经 `sameCanvasContent` 去重 + `mutationId` 幂等后作为一次提交（U5） | 撤销/前进走同一字段级上传链路（§7.3），不新增后端语义 |

**结论**：撤销/前进明确要做，落在前端有界 patch 栈；步数回调通过有限栈自然支持，超出窗口的状态固化到后端确认基线（不可撤销）——这与"后端只记录、不做撤销"完全一致。无需 git 式后端历史体系。

---

## 8. 退场路线重排（替代原第 3/4 项）

原计划"后端 Action 补齐 5 项 → 删前端 rebase"作废。新路线（每步可独立验证、可回退；已按用户 2026-12-10"前端字段级引擎"方向调整）：

| 步 | 工作项 | 层 | 前置 | 完成标准 |
|---|---|---|---|---|
| N1 | 补 3 项后端能力：idCounters max、读侧悬空过滤、task 结果裁决（侦察确认 3 项均为真缺口；落点见 §11.2） | 后端 | 无 | 后端单测覆盖三项；不改前端 |
| N2 | 写响应回 Receipt（真缺口，落点见 §11.2）；~~事件页条件读~~（已有 since-seq 增量，跳过）；~~500 op 放宽~~（风险>收益，维持并由前端分片） | 后端 | 无 | 写响应含 receipt 且 digest 重放一致；批量上限不再约束前端节奏 |
| N3 | 前端 install/event 改走 `canvas-changes.ts` 字段级 delta，删整份 project 比较 | 前端 | N2 | 15 例矩阵不退化；viewport/草稿保护保留 |
| N4 | 前端撤销/前进改造为**字段级 patch 栈**（`use-canvas-history.ts`，由实体级降字段级）；journal 语义确认/收敛为"字段终态"（`甲:C,乙:A`） | 前端 | N1 ∧ N3 | 用户示例场景端到端：A→B→C+新增乙只上传终态；字段级 undo/redo 逐步回退正确 |
| N5 | 删前端 batch 冗余（攒批/自攒 ACK/自算水位/整份 GET），保留草稿 journal + Web Lock | 前端 | N2 ∧ N4 | hydrate 耗时下降可量化；草稿不丢 |
| N6 | 退役 acknowledgedProjects / LEGACY 键 / 配对双键（若 N2 补了服务端 checkpoint） | 前端+后端 | N5 ∧ 稳定期 | 旧链符号 grep 归零 |
| N7（可选独立线） | 冻结后端 git 式历史重放：`history_projection.go`/`history_replay_adapter.go`/`effects.go` 未接线部分保持冻结、不接撤销 API；后端 ActionJSON 只记录不重放。**前端有界撤销栈（libtv 模式，§7.6）不在冻结范围——明确要做** | 后端 | 用户已裁决 | 零生产行为变化；仅收缩死代码/标注冻结 |

依赖：N1/N2 可并行（纯后端）；N3→N4→N5→N6 串行。N7 是独立的"不做复杂历史"收口，与 N1-N6 无强依赖、可随时单独裁决。原 §7 的 A/B 裁决点已由用户方向解除——同字段无感合并降为可选增强，不阻塞退场。

---

## 9. 与主 agent 既有裁决的一致性

- 不触碰 `backend/internal/app/*`（外部正在拆空）——N1/N2 全部落在域包 `canvas/`、`repository/`、`handler/`，与 app 拆空无交集（PR10 复核已确认这些路径 diff 全空）。
- 不动 Action 层空壳（P1-P3 产物保留独立演进），本设计不依赖它。
- P4 前置（`docs/design/canvas-unified-action-behavior-module-design-2026-12-09.md:155`）需补一条："后端字段行写核具备 idCounters max / 读侧悬空过滤 / task 裁决 + 字段级 CAS 409 协议"（施工前修订）。
- 前端并发写集（`main.tsx`、`i18n/*`、`project.tsx`）不在本设计施工范围。

---

## 10. 证据附录（可复核）

```
# 字段行主键 / 单调 upsert
grep -n "primaryKey\|commit_revision <= EXCLUDED\|CreateInBatches" backend/internal/model/models_canvas_commands.go backend/internal/repository/canvas_field_source.go
# 字段级 CAS / 409
grep -n "validateFieldBaselines\|entity_version_conflict" backend/internal/canvas/commands/field_merge.go
# 批量幂等 / receipt
grep -n "MutationID\|TryCreateCanvasMutationReceipt\|len(req.Operations)" backend/internal/canvas/operations_apply.go
# ChangeSet 粒度
grep -n "type ChangeSet\|type EntityChange\|type FieldChange" backend/internal/canvas/commands/contracts.go
# 引用 / task / 读侧
grep -n "Reconcile(\|taskUpdatedAt\|buildOrderedCollection" backend/internal/canvas/references/reconcile.go backend/internal/canvas/operations.go backend/internal/repository/canvas_field_source_reads.go
# 前端 delta 应用器 / 双键
grep -n "applyCanvasChangeSet\|installCanvasProjectionEvent" web/src/lib/canvas/canvas-changes.ts web/src/pages/canvas/install-canvas-projection-event.ts
grep -n "confirm-checkpoint\|checkpoint" web/src/services/canvas-event-consumer.ts
```

---

## 11. 前端整份重算 vs 后端字段引擎：不匹配面与施工清单（三路侦察定稿 2026-12-10）

### 11.1 不匹配面清单（前端残留的"整份 JSON 重算"）

用户指令：老前端基于整份 JSON 重算是落后的，后端字段引擎支持架构简化。侦察确认残留**集中而非零散**，主战场 `user-data-sync` / `install` / `rebase`；写回 diff 已字段化。

| 前端位置 | file:line | 整份重算形态 | 后端字段引擎对应能力 | 可简化成 | 收益 |
|---|---|---|---|---|---|
| 整份 GET / hash / rebase / 基线 | `user-data-sync.ts:265-293,386,401-439,512-543,579-621,1497-1546,1876-1907` | sameCanvasContent 整份比、canvasContentHash、整份 rebase、LEGACY 基线 | `commands/contracts.go:176-182` + `events_public.go:67-91` + `field_merge.go:94-153` + `canvas_field_source.go:173-186` | 字段 delta 安装 + 409 字段级重试 | 高 |
| install 9 字段谓词 | `install-canvas-projection-event.ts:43-90,119-160` | 9 字段 canonicalize + 整份比较 | `contracts.go:167-182`（ChangeSet）+ `canvas-changes.ts:93-180`（已按 id/字段应用） | 按 ChangeSet 安装，仅护本地脏字段 | 高 |
| 整份三方 rebase | `canvas-sync-rebase.ts:49-110` | 整份 mergeCanvasText/RichText + id 高水位 + 引用投影 | `field_merge.go:94-153` + `references/reconcile.go:49-173` + N1 后端补齐 | 删整份 rebase，留单字段修复（可选） | 高 |
| 撤销栈实体 patch | `use-canvas-history.ts:89-186` | 整实体 before/after + setNodes 整体替换 | 字段级终态引擎（§7.6） | 字段 patch 栈 | 中 |
| 写回 diff | `user-data-sync.ts:1255-1375`（`buildCanvasOperations`） | **已字段化**（`:1340 patch_node`/`:1371 set_field`）；仅 prepared 构造是整份 | `operations.go:59-90` | 无冗余，保持 | 低 |

**合理整份（不误伤）**：`canvas-export.ts:31`（导出本就整份）、历史抽屉 `:66`、bootstrap `:518`（引导读）、登录 hydrate `:775-855` 保留；ETag（`handler/user_data_canvas.go:57-62`）降频兜底。
**store 结论**：`use-canvas-store.ts:21-46,797` 整份 project **不字段化**——字段 diff 层（`diffCanvasObject`/`buildCanvasOperations`）已够，强拆字段 Map 是过度设计。

### 11.2 N1/N2 后端补齐精确落点（侦察定稿）

侦察确认 N1 三项全是真缺口、N2 仅 Receipt 是真缺口：

| 项 | 判定 | 落点 | 改法 | 风险 |
|---|---|---|---|---|
| N1-1 idCounters max | 真缺口：`set_field` 整值 CAS 无 max（`operations.go:492-523`；白名单 `:16`）；前端 `mergeSequentialCounters` 逐 prefix 保高水位（`canvas-node-id.ts:50-60`） | `operations.go:515-523` | 仅 `op.Field=="idCounters"`：解析 before/current/value 为 `{prefix:number}`，逐 key 取 max 写回；digest 靠 receipt 拦重放 | 中：勿放宽其他字段 CAS |
| N1-2 读侧悬空过滤 | 真缺口：`assemble.go:135` 经 `:175-195 buildOrderedCollection` 只排序不验端点；写侧仅 operations 路径拒悬空（`operations.go:442,466`），legacy/整份写入不闭合 | `fieldsource/assemble.go:134-136` | 组装 connItems 后按 nodeItems 过滤 `fromNodeId/toNodeId` 再 build；同前端 `canvas-sync-rebase.ts:99,108` 口径 | 低：同步 order 过滤 |
| N1-3 task 结果裁决 | 真缺口：仅 `taskUpdatedAt` 单调（`operations.go:230-298,370-408`），task 结果字段（status/content/storageKey/assetId/richText）走普通 CAS 无版本裁决 | `operations.go:230-298,370-412` | 扩 fenced 合并：taskId fence 命中时对 `task*`+结果字段按 taskUpdatedAt 新版覆盖（同前端 `:80-91`）；rebind 仍严格 CAS | 中：勿放松无围栏 legacy |
| N2-4 写响应回 Receipt | 真缺口：`handler/user_data_canvas.go:133` 仅回 `{project,mutationId}`；Receipt 结构（`contracts.go:33-48`）+ 落库已有，无 GET 路径 | `operations_apply.go:60,74,158-168` + `handler/user_data_canvas.go:133` | CommitDocument 返回的 Receipt 写入响应新增 `receipt` 字段；**字段口径后续收窄到 `events_public.go` 的 `CanvasEvent` 白名单，见 `canvas-write-receipt-canvas-event-chain-design-2026-12-10.md` D1/D2** | 低：加字段向后兼容；勿回传 inverse/内部 CAS 字段 |
| ~~N2-5 事件条件读~~ | 无需：`canvas_events_read.go` 已有 since-seq 增量（`after`+`epoch`+水位），ETag 收益低 | — | 跳过 | — |
| ~~N2-6 放宽 500~~ | 收益不足：单事务 + 5MB body + 全局锁，放宽风险>收益 | — | 维持，前端分片 | — |

并行性：N1 三项 + N2-4 写集不重叠（operations.go / assemble.go / operations_apply.go+user_data_canvas.go），**四项可并行**；全程避开 `app/*`。

### 11.3 N4 前端字段级撤销栈精确改造清单（侦察定稿）

- **journal 终态：已具备**——`buildCanvasOperations` 已是 base→终态字段 diff，用户示例（甲 A→B→C + 新增乙=A）**当前就只产一条 `{甲:C,乙:A}` patch_node**；N4 仅"确认语义 + 去 repair 的序列假设（`user-data-sync.ts:154-194`）"，不改上传链路。
- **有界栈 + 固化：已具备**——canvas `slice(-49)`=50 步、`future=[]` 清 redo、undo/redo 对称完整、超窗丢弃即固化；仅缺显式"步数回调/snapshot"API。
- **撤销上传链路：无需调整**——`sameCanvasContent` 去重 + mutationId 幂等（`user-data-sync.ts:1790-1791`）已在；before 取 `acknowledgedProjects` 已确认基线，**不是**回退字段值。
- **Agent 快照栈并存不统一**——`use-canvas-operation-history.ts:233,332-356`（10 步整快照）用于原子批次撤销，与字段级逐步撤销用途不同，保持独立。

字段级 patch 栈改造（按顺序）：
1. `CanvasHistoryPatch`（`use-canvas-history.ts:19-44`）：标量保留 `ValuePatch`，nodes/connections/chatSessions 改 `FieldPatch[]={id,patch,before,beforeOrder?,afterOrder?}`，复用 `diffCanvasObject` 的 `{patch,previous}` 形态。
2. `createCanvasHistoryPatch`（`:212-244`）：用 `diffCanvasObject` 逐实体算字段 diff，空 diff 跳过，保留顺序检测。
3. 删/改 `createEntityPatch`（`:224-244`）：整对象→字段集合。
4. `applyCanvasHistoryPatch` + `applyEntityPatch`（`:246-270`）：按 path 写回（需 dotted-path set，服务端已有 `metadata.taskUpdatedAt` 先例 `operations.go:1335`）。
5. `undoCanvas`/`redoCanvas`（`:147-161`）签名不变；注意 `:138-142` 的 180ms 异步解锁时机。
6. 补测试：`use-canvas-history` 目前无专测，需补字段级 undo/redo/50 步 + 用户示例终态断言。

### 11.4 施工优先级（收益高 + 风险低优先）

| 优先 | 项 | 理由 |
|---|---|---|
| P0 | N1 三项 + N2-4（后端，可并行） | 真缺口、纯后端、避开 app、为前端删 rebase 铺路 |
| P0 | N3（install 改 ChangeSet delta） | 收益最高、15 例矩阵可守 |
| P1 | N4 字段级撤销栈 | 需改造 patch 层，但 journal/有界栈已具备，中风险 |
| P1 | 删整份 rebase / 整份比较（并入 N3/N5） | 依赖 N1+P0 前端 |
| P2 | N5/N6 退役旧链 | 需稳定期观察 |
| 独立 | N7 冻结后端重放 | 用户已裁决，零生产行为变化 |

## 12. WebSocket 单动作上传 + 后端统一队列：裁决为不做（2026-12-10，三路侦察）

用户设想：前端 canvas 改用 WebSocket、按**单动作粒度**直传后端，后端建统一队列收三面动作→去重→单次落库一批，以降低 DB 压力；并补充裁决"**前端去重自己发的就够了**"。三路只读侦察 + 主 agent 逐条复核，结论：**不新建 WS 写通道、不改单动作粒度、不建后端动作队列**。

### 12.1 关键事实（全部 file:line 复核）

| 事实 | 证据 | 后果 |
|---|---|---|
| canvas 前端**已经在用 WS** | `/canvas-projects/:id/realtime`，`handler/canvas_realtime.go:14,34`；前端 `canvas-realtime-client.ts:25,178` | 不是"改用 WS"，是复用既有连接 |
| 现有 WS 写通道**只接受 `presence`** | `canvas_realtime.go:64`：`count > 80 || message.Type != "presence" || ...` → `StatusPolicyViolation` 断连 | 业务动作帧直接被拒；要传动作必须新建写协议 |
| WS 有 80/s 闸 + 32KB 读限 | `canvas_realtime.go:39,64` | 去掉 draft debounce 后每键一条会撞闸断连 |
| WS 当前只传信号，数据走 HTTP | `canvas-realtime-client.ts:19` 事件类型只 presence/invalidate/canvas_changed/agent；`canvas_changed` 只带 revision(`:178`)，具体数据走 `canvas_events.go:32` 分页 GET | WS 是"通知"不是"数据通道" |
| CAS before 取**上次 ACK 权威基线** | `user-data-sync.ts:322,402,582` `acknowledgedProjects.get(id)`；`field_merge.go:145-148` 逐字段比 | 单动作取上一动作中间值必 409 |
| 前端 draft 400ms 聚合 | `canvas-text-draft-queue.ts:4,59-68` | 单动作粒度与之冲突 |
| **三面早已收敛同一写核** | `CommitDocument`：`user_data.go:286`(前端)/`agent_canvas_runtime.go:135`(agent)/`shortplay/persistence/canvas.go:34,76`(程序性) | 统一收敛点已存在，不需队列来"统一" |
| 后端已有双去重键 + 单事务批量落库 | mutationId+digest（`models_canvas_sync.go:25-33`、`operations_apply.go:115-133`）、operationId+canonical（`service.go:209,494`）、≤500 op/事务（`operations_apply.go:35`）、`CreateInBatches(...,200)`（`canvas_field_source.go:103-185`） | 去重/批量能力现成 |
| 命令事件流已是 append-only 骨架 | `CanvasCommandEvent(...sequence,event_json,action_json)`（`models_canvas_commands.go:56-65`），提交同产 event（`document_commit.go:407-416,483-493`） | 日志/订阅骨架现成，但每次提交一条，非批量 flush |

### 12.2 为什么"搬到后端"不降压（对照表）

| 维度 | 前端聚合（现状，保留） | WS 单动作 + 后端队列（设想） | 判定 |
|---|---|---|---|
| DB 写入次数 | 已折叠字段终态→一次 HTTP→一次 commit（`user-data-sync.ts:1299,807`） | 每动作入队，折叠才降、不折叠反增 | 后端**不天然更少** |
| 后端 CPU | 收一批、校验一次 | 每动作 N× 反序列化+鉴权+校验+入队 | 前端方案更低 |
| 网络消息 | 1 HTTP/批 | 20–60 WS 帧/s（入口帧率↑约百倍） | 前端方案更低 |
| 去重覆盖 | 前端自己的 mutationId（用户裁决：够用） | 可跨三面，但**三面无高频重叠证据**（设计 §3.1 场景是 agent 写 generation、用户写文本，不相交） | 独有价值≈0 |
| 一致性 | 同步 ACK、CAS 明确、单 ID | 异步 ACK、pending/重放/顺序、N ID | 前端更简单 |
| 复杂度 | 已成型 | 新写协议+折叠+flush+幂等+持久队列+背压+多实例恢复 | 后端中高成本 |

净判定：现状（前端聚合 + HTTP）在 DB 写入、后端 CPU、网络、一致性、复杂度五项上均不劣于设想；设想唯一理论收益"跨三面去重"被"高频重叠无证据 + 用户裁决前端自去重够用"抵消。

### 12.3 裁决与保留项

- **不做**：WS 写通道、单动作上传、后端统一动作队列、跨三面折叠。理由：无降压收益、有结构性冲突（WS 只收 presence）、成本高。
- **保留**：前端字段级聚合 + mutationId 去重 + HTTP 批量提交 + 三面共用 `CommitDocument` 写核 + 双去重键 + 单事务批量落库（全部现成）。
- **WS 仍可用于读侧优化**（属 N2 范畴，非本裁决否定的对象）：`canvas_changed` 已带 revision 信号，可评估让 WS 顺带推送字段级 ChangeSet delta、减少分页 GET；但这是"通知通道加数据"，不是"动作上传改单粒度"，不触碰本节结论。
- **重启/扩容断连风暴**是 WS 既有风险（`nginx.conf:119-129` 单 upstream 无粘性；Redis pub/sub 跨实例 fanout 已在 `realtime.go:99-114,234-248`），维持现状不新增此风险。
