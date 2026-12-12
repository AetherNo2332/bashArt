# 画布 CRUD 内核的 DB 写负担优化空间

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：`app/cloud_agent_storyboard_recovery.go:80,141` 等行号与路径；`internal/app` 已删除。
> 仍有效：写 DB 负担的分层结论（内核事务、字段行 upsert）。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 状态：**只读分析，未实施**。2026-12-03。本文回答「commands 内核能否降低写 DB 的负担」，是 `canvas-crud-kernel-audit.md` / `canvas-crud-kernel-final-decisions.md` 的写成本专项。**顺序已改为真相源先于内核、内核后三面 adaptor，见 cutover-plan 刀 1–4**。
> 前提裁决：A1 复用 `commands.Service.Execute`、B1 读账本在 agent adapter、C1 低频大批次、C'① 信任内核 diff 且 Inverse 纳入 Receipt —— 四项**未被 R1–R4 推翻**。真相源形态已变：**R1–R4 废弃「整份 `canvas_projects.payload_json` 为唯一真相源」，改为 S1 字段行表**（`canvas_fields` + `canvas_entities`）；JSON 降为导出投影（GET / 历史 / 分享 / 备份读 assemble，写路径 / B1 账本 / patch 直读字段行），R4 不保留 `payload_json` 列，详见 `canvas-structured-source-cutover-plan.md`。（旧裁决（已被 R1–R4 覆盖）：真相源 = `canvas_projects.payload_json` 整份 JSON 文档、后端物理真源。）
> 所有结论带 `文件:行号` 证据；区分「代码事实」「量化推算」「需裁决」。当前 HEAD `14403c71f`，工作区有并发 session 改动，本文未碰。

---

## 0. 结论先行

**能优化，且 R1–R4 后主 payload 写本身也改了形态。** 一次 `Execute` 写 8 类数据。旧裁决（已被 R1–R4 覆盖）：唯一不可削的是 `canvas_projects.payload_json` 整份 UPDATE，理由是「整份 JSON 文档是唯一真相源」的形态决定。**R1–R4 已推翻该旧裁决：此写改为 S1 字段行写入（字段行批量 upsert + 实体级 CAS），原「整份 payload 写不可削、推翻裁决不推荐」的否决理由作废。** 可削的是其余 7 类里的三处结构性放大（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan）：

1. **`SaveCommandResources` 全删全插**（`repository/canvas_commands.go:117-141`）：每次 DELETE 全部 current 行 + 重新 INSERT 全部 current + 重插全部 history（`OnConflict DoNothing`）。current 是「全量覆盖」，history 是 append-only 却每次重插——两者都可改差量，写量从 O(R) 降到 O(ΔR)。
2. **`SaveAgentCanvasWrite` 重复读整份 payload**（`:188` `CanvasProjectForUser`）：`persist` 入口已持有 before 文档与 row（`service.go:631`），写端口为 CAS/lease/quota 又读一次整份 payload 并反序列化。可改为只读 revision 等 CAS 必需列。（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan）
3. **`InsertCommandReceipt` 存整份请求 body**（`service.go:686`、`repository/canvas_commands.go:86-87`）：`CanonicalJSON` 是整份 Command body，用于「同 OperationID 不同 body」的冲突检测（`:536`、`:163`、`:87` 等 6 处）。可改存摘要（需裁决，属行为改变）。

**不能削的**：payload 整份写（**旧裁决（已被 R1–R4 覆盖）**，R1–R4 后改为字段行写入、原否决理由作废）、revision CAS、account+canvas 双锁、lease/quota 检查、command event、actor history（`Inverse` 已按 C'① 纳入，是 undo/redo 语义）、document snapshot（已 5 分钟间隔 + 20 条上限，不是每次写）。（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan）

**一句话**：内核相对整份写回链的优势在 CPU/读次数（见 `canvas-crud-kernel-final-decisions.md`），**不在落库写放大**；本次优化能把附属表写放大压下去，但两链在迁移后共享这份收益。

---

## 1. 一次 Execute 的完整写清单（代码事实）

入口 `service.go:630-729 persist()`，事务包裹于 `service.go:511-628 Execute()`（`CommandTransaction`）。

| # | 写操作 | 定义位置 | 单次数据量 | 读前置 | 语义 | 可削性 |
| --- | --- | --- | --- | --- | --- | --- |
| ① | `CaptureDocumentHistory` → `CaptureCanvasSnapshot` | `canvas/agent_history.go:11-25`；`repository/canvas_history.go:84+` | 整份快照，**但只在 5min 间隔到期或 force reason 时写**（`canvas_history.go:23-24,93`） | 查最后快照 `id/revision/created_at`（`:89`）；校验资源 ready（`:103`） | 历史/恢复 | **已节流**，非瓶颈；O(S) 引用收集仍在每次执行（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan） |
| ② | `SaveCommandVersions` | `repository/canvas_commands.go:48-74` | N 行（N=变更实体数），批次 200 | `CommandVersions` 读该 canvas+epoch 全部行（`:60`） | entity 级 CAS + generation 继承 | **可削**：去掉前置全表读 |
| ③ | `FenceChangedMediaOutputOwners` | `repository/canvas_media_ownership.go:12` | 变更媒体数 | before/after nodes 已在内存 | 媒体归属围栏 | 语义必需，量小 |
| ④ | `InsertCommandReceipt` | `repository/canvas_commands.go:86-87`；赋值 `service.go:686` | **整份请求 body**（CanonicalJSON）+ 整份回执（ReceiptJSON） | `CommandReceipt(key)` 幂等读（`:536`） | 幂等重放 + body 冲突检测 | **可削（需裁决）**：body 改摘要 |
| ⑤ | `SaveAgentCanvasWrite` | `repository/canvas_commands.go:180-233` | **整份 payload UPDATE**（`:205-206`）+ 1 event INSERT（`:223`）+ notification（`:215`） | **整份 payload 读**（`:188`）+ 双锁（`:185`）+ lease（`:199`）+ quota（`:202`） | 真相源写入 + 同步通知 | 旧裁决（已被 R1–R4 覆盖）：payload 整份写不可削；**R1–R4 已推翻，改为 S1 字段行写入，原否决理由作废**；前置读可削（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan） |
| ⑥ | `SaveCommandEpoch` | `repository/canvas_commands.go:36-37` | 1 行 | 无 | epoch/EventSeq 持久化 | 必需 |
| ⑦ | `SaveCommandResources` | `repository/canvas_commands.go:117-141` | **DELETE 全部 current + INSERT 全部 current + 重插全部 history** | 无 | 资源引用索引（current/history） | **明显可削**：改差量 |
| ⑧ | `SaveActorHistory` | `repository/canvas_commands.go:97-98`；赋值 `service.go:717` | forward + inverse + expected 三份 JSON（变更级，非整份） | 无 | undo/redo（C'① 要求 inverse） | 语义必需 |

### 1.1 事务与锁的附加成本

- `Execute` 持有 `s.mu` 进程级单例锁（`service.go:30,519`），跨画布串行；DB 侧另有 `LockCanvasWrite`（account 行 → canvas 行，`canvas_commands.go:185`）。**两把锁叠**：内核锁是 Go 进程内，DB 锁是跨实例正确性兜底。
- 8 类写在**同一事务**（`CommandTransaction`），所以不是 8 次 commit，而是 8+ 条 SQL round-trip 共用一次 commit。SQLite 本地影响小；若切 PostgreSQL，round-trip 数才成为主导。
- 代码同时兼容 SQLite 与 PostgreSQL（如 `repository/canvas_history.go:104-106`、`account.go:24` 的方言分支）。

---

## 2. 三处结构性写放大的证据与改法

### 2.1 `SaveCommandResources`：全量覆盖 + append-only 表被重插

**现状**（`repository/canvas_commands.go:117-141`）：

```go
// 无条件删除所有 current 行，再按当前文档引用全量重建
r.db.Where("canvas_id = ? AND kind = ?", canvasID, "current").Delete(...)
for _, id := range current { rows = append(..., Kind:"current", ...) }
for _, id := range history { rows = append(..., Kind:"history", ...) }   // 每次重插全部历史
return r.db.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, 200)
```

调用点 4 处：`service.go:234`（create）、`:701`（persist）、`history.go:365`（undo）、`canvas_command_projection.go:200`（浏览器投影）。

**放大来源**：
- current 每次写 O(R_curr) DELETE + O(R_curr) INSERT，实际只变了 ΔR 个引用。
- history 是 append-only（同一 operationID 的引用集合不变），却每次全量重插，靠 `DoNothing` 吞冲突——**冲突本身就是一次写尝试**，DB 侧仍要索引查找 + 丢弃。

**改法（低风险，纯工程）**：
1. current：算出 `before` 与 `after` 的引用差集，只 DELETE 消失的、只 INSERT 新增的；或保留全量 upsert 但只在差集非空时执行。
2. history：按 `operationID` 记录已写入标记，本轮只 INSERT 新增 operationID 的引用；同一 op 重放直接跳过。
3. 保留现有 `OnConflict{DoNothing}` 作为并发兜底，不移除。

**收益**：写量 O(R) → O(ΔR)。R 通常远小于 S（文档字节），但在多资产画布上可能有几十到上百引用。

### 2.2 `SaveAgentCanvasWrite`：重复读整份 payload（R1–R4 前现状；R1–R4 后写路径直读字段行，详见 cutover-plan）

**现状**：`persist` 在 `service.go:631` 已做 `prior := *row`，`plan.Document` 也在内存；但 `SaveAgentCanvasWrite`（`canvas_commands.go:188`）又调 `CanvasProjectForUser` 读整份 `payload_json` 得到 `current`（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan），用于：
- revision CAS（`:195-198`）
- lease 检查 `checkCanvasEditLeasesFor(current, after, ...)`（`:199`）
- quota 检查 `checkCanvasWriteQuota(current, after)`（`:202`）
- 最终 UPDATE 的 `WHERE revision = expected`（`:205`）

**放大来源**：一次额外的 O(S) 读 + JSON 反序列化，每笔写都发生（不像 snapshot 有节流）（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan）。

**改法（需小心的语义保持）**：
1. revision CAS 只需 `SELECT revision, updated_at, title FROM canvas_projects WHERE id=?`——不读 payload。
2. lease 检查需要 current 的哪些字段？查 `checkCanvasEditLeasesFor` 实现后按需选择列（若只需 metadata 的子集，可窄投影）。
3. quota 检查若需要 payload 大小，可用 `length(payload_json)` 在 SQL 侧算，不取回正文。
4. 最保守版本：只把 `SELECT *` 改成显式列清单，行为零变化。

**收益**：每笔写少一次 O(S) 读与反序列化，与前次审计「内核省 2 次 payload 读」（`canvas-crud-kernel-audit.md`）的结论同源——这里是把源码里那次仍存在的读也削掉。

### 2.3 Receipt 的 `CanonicalJSON`：整份请求体

**现状**：`service.go:686` 把 `body`（整份 Command 的 canonical JSON）存入 `CanvasCommandReceipt.CanonicalJSON`。消费者是幂等冲突检测：

| 位置 | 用途 |
| --- | --- |
| `commands/service.go:536` | 同 key 重放时比对 body，不同则 `operation_id_reused` |
| `commands/service.go:163` / `:242` | create 路径同类检测 |
| `commands/history.go:87,288` | undo/redo 幂等 |
| `commands/host_mutation.go:58` | host 写幂等 |
| `app/cloud_agent_storyboard_recovery.go:80,141` | 分镜恢复幂等 |

**改法（需裁决，属行为改变）**：存 `sha256(body)` + body 长度，冲突检测改比摘要。理论碰撞概率可忽略，但：
- 旧数据迁移需要回填摘要或保留双列过渡（与 fresh cutover 纪律冲突，需明确)；
- 摘要丢失了「body 具体哪里不同」的诊断信息。

**收益**：receipt 表从 O(S_body) 降到 O(1)，在整份回翻译成 Command 的场景下 body 可能不小。但注意 `ReceiptJSON` 含 `Changes`（变更级），本身不是整份文档。

**判断**：优先级低于 2.1/2.2，且属行为改变，建议单列裁决，不混进 C1。

---

## 3. 不可削项（不要为了省 DB 而动）

| 项 | 为什么不能削 |
| --- | --- |
| ~~`payload_json` 整份 UPDATE~~（R1–R4 后改为 S1 字段行写入） | **R1–R4 已推翻旧裁决**：旧裁决（已被 R1–R4 覆盖）为「真相源形态决定（整份 JSON 文档为唯一真相源）；改增量存储要动前端同步、history、restore，且推翻已定裁决」。新口径：此写改为字段行写入，原否决理由作废；GET / 历史 / 分享 / 备份读 assemble 投影，详见 cutover-plan |
| `LockCanvasWrite` 双锁（account + canvas） | 跨实例正确性 + quota/run 状态串行（`canvas_commands.go:170-173` 注释明确锁序，防死锁） |
| revision CAS（`WHERE revision = expected`，`:205`） | 并发写正确性的最后防线；也是多实例下唯一有效的 CAS |
| lease / quota 检查（`:199,202`） | 编辑占用与配额语义，安全相关 |
| CommandEvent INSERT（`:219-226`） | 跨端同步的事件源；D1 下 patch 从回执投影，事件不能丢 |
| `SaveActorHistory` + Inverse | C'① 已裁决 Inverse 纳入回执；undo/redo 语义必需 |
| document snapshot 的 O(S) 收集 | 已有 5min 间隔 + 20 条上限（`canvas_history.go:23-24`）；且资源 ready 校验是数据完整性，不是可省开销 |

---

## 3.5 R1–R4 后：从「削三处放大」升级为「整份文档绕行整体消失」（2026-12-03 用户补充）

用户洞察：*"真相源变成字段行级别，内核的读写优化相当于可以更彻底了，因为不需要总是绕去一份 json 完整文档了"*。这条成立，且把本文 §2 的三处局部优化抬升为结构性消除——**前提变了：过去所有读写都被迫经过 `canvas_projects.payload_json` 整份工作副本，字段行真相源下这个副本不再是必经之路**。

| 绕行点 | R1–R4 前的被迫绕行 | R1–R4 后（字段行真相源） | 性质 |
| --- | --- | --- | --- |
| 内核 `state()` 读 | 每笔写先整份 `Unmarshal(payload_json)`（`service.go:75-83`，调用点 `:133,526`） | 直接读字段行 / 实体行装配文档；写路径 CAS 连装配都不要，直接读 `canvas_entities.version` | 消除 O(S) 反序列化 |
| 内核 `persist()` 写 | `canonical(plan.Document)` 整份序列化回写（`:636,645`） | 只 upsert 变更字段行 + 实体行（cutover-plan §4.3 SQL） | O(S) → O(Δ) |
| `SaveAgentCanvasWrite` 前置读 | 为 CAS/lease/quota 又读一次整份 payload（`:188`） | revision 窄列 + 字段行/实体行直读，整份读消失 | 消除重复 O(S) 读 |
| patch 生成（Agent 特例） | before/after 整份 diff + `cloudAgentShrinkChange`（`cloud_agent_canvas_events.go:99-153`） | 从变更字段行天然投影 + Inverse，全文 diff 退役 | 消除 before/after O(S) 遍历 |
| `cloudAgentPatchCoversDocument` | 服务端二次全量对账（`:267-292`） | C'① 信任内核 diff，完整性降为字段级纯函数 | 消除全量对账 |
| 幂等回执 body | 整份 Command body 存 `CanonicalJSON`（`:686`），6 处全文比对 | 摘要/变更集比对（需单独裁决，撞 fresh cutover） | O(S) → O(1) |
| 前端写后 | 固定全量 GET（`user-data-sync.ts:1781`） | 回执 `Changes+Inverse` apply，GET 仅兜底 | 出口字节按 Δ 而非 S |

**关键推论**：本文 §2 列的 P1a/P1b/P2 是「在整份 JSON 前提下把绕行削薄」，字段行后其中**三项直接消失**（前置整份读、整份回写、before/after diff），不再是优化项而是切换产物（刀 1–2 的副产物）；只剩 resources 差量化（P1a，与真相源形态无关，仍需做）、versions 前置全表读（P2）、receipt 摘要（P2，需裁决）三项是切换后仍独立的优化。

**与 DB 写放大的关系要如实区分**：字段行并不自动消除「一次 Execute 写多张表」的事实（history/event/receipt/version/lease 仍写）——这些是语义必需，是否合并属于 §3「不可削项」。字段行消除的是**「每类写都附带一份整份 payload 的读或序列化」**这一层放大。所以准确说法是：**结构性消除的是 O(S) 文档绕行，不是所有写放大**。

**落点**：这些消除随 cutover-plan 刀 1（迁移 + DDL）和刀 2（内核 `state()`/`persist()` 切换）一起发生，不单列优化提交；P1a resources 差量化可在刀 1 前独立先做（与真相源无关）。不推翻 A1/B1/C1/D1/C'①。

---

## 4. 三档优化清单（按对 C1 开工的紧迫度）

> **顺序已改为真相源先于内核、内核后三面 adaptor，见 cutover-plan 刀 1–4**；下表「建议时机」列的 C1/C2 为旧阶段号，施工按刀 1→4 重新对齐（C1 browser 迁入整体后移到真相源落地之后）。

| 档 | 优化 | 收益 | 风险 | 建议时机 |
| --- | --- | --- | --- | --- |
| **P1a** | `SaveCommandResources` current 差量化 + history 只插新增 | O(R) → O(ΔR) 写 | 低：差集算法需覆盖 undo/restore/create 四个调用点 | C1 之前或同期（独立提交） |
| **P1b** | `SaveAgentCanvasWrite` 前置读改窄列投影 | 每笔少一次 O(S) 读 | 低：需先核实 lease/quota 所需列 | C1 同期 |
| **P2** | `SaveCommandVersions` 去掉前置全表读 | 每笔少一次 O(N) 读 | 中：generation 继承逻辑在 `canvas_commands.go:66-71`，改 SQL 表达要保语义 | C2 之后 |
| **P2** | Receipt body 改摘要 | receipt 表 O(1) | 中高：行为改变 + 旧数据迁移，撞 fresh cutover 纪律 | 单独裁决后再排 |
| **P3** | payload 改增量存储（operations log + 物化视图） | 写放大 O(S) → O(Δ) | 原否决理由（极高：推翻真相源裁决，动前端同步/history/restore）已作废——**R1–R4 已推翻旧裁决，该写改为字段行写入**；新形态收益/风险按 cutover-plan 刀 1–2 重新评估（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan） | **R1–R4 后不再适用（旧裁决「不推荐」作废）** |

---

## 5. 与已定裁决的关系

- **不推翻 A1/B1/C1/D1/C'①**：三项优化都在内核内部或 repository 层，不改门面协议、不改 adapter 归属、不改前端频率策略。
- **强化 A1 的落地价值**：迁移后只有一条写链，这些优化只做一次；若两链并存则每链都要做（这是 D1 合并的又一理由）。
- **B1 前置门不受影响**：读账本仍在 adapter，本文动的是写端口的 DB 读，两者不冲突。
- **C'① 的 Inverse 保留**：actor history 三份 JSON 不动。

---

## 6. 可回溯命令

```bash
# 一次 Execute 的写清单
grep -n "tx\.\|SaveCommand\|InsertCommand\|CaptureDocumentHistory\|FenceChanged" backend/internal/canvas/commands/service.go | sed -n '/630/,$p'

# 写函数定义
grep -rn "func .*CaptureDocumentHistory\|func .*SaveAgentCanvasWrite\|func .*InsertCommandReceipt\|func .*SaveCommandVersions\|func .*SaveCommandResources\|func .*SaveCommandEpoch\|func .*SaveActorHistory" backend/internal --include=*.go | grep -v _test.go

# receipt body 消费者
grep -rn "CanonicalJSON" backend/internal --include=*.go | grep -v _test.go

# 快照节流
grep -rn "canvasHistoryInterval\|canvasHistoryLimit\|canvasHistoryForceCapture" backend/internal/canvas --include=*.go | grep -v _test.go
```

---

## 7. 边界声明

本文只读分析，未改任何生产代码、配置、测试或其他设计文档；未 git add / commit / push。工作区并发 session 对 `local-first-agent-product-plan.md` 等的改动未触碰。三项可削优化若要落地，需按 P1a → P1b → P2 分提交，每提交带行为测试（尤其 resources 差集的四个调用点）。
