# 结构化真相源评估：JSON 降为导出投影

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：文中对 `internal/app` 与 `canvas_realtime.go` 的引用；两者均已不存在。
> 仍有效：R1–R4 评估结论本身（已采纳为现状）。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 状态：**裁决依据档案，R1–R4 已于 2026-12-03 采纳**。本文评估的设想——「重新约定一套数据结构，JSON 只作为画布导出时的投影，真相源从不可分割的 JSON 变成可局部编辑的结构化数据」——已被用户正式采纳，正式废弃旧裁决「真相源 = `canvas_projects.payload_json` 整份 JSON 文档」。
> **R1 废弃整份 JSON 真相源 / R2 粒度 S1 字段行（实体级 CAS）/ R3 JSON 仅导出投影（GET·历史·分享·备份读投影，写路径·账本·patch 直读字段行）/ R4 pre-launch 直接迁移、不留兼容层、不保留 `payload_json` 列**。
> **施工总入口见 `canvas-structured-source-cutover-plan.md`**（含真相源→内核→三面 adaptor 四刀顺序、字段行 DDL/迁移/B1 指纹口径/风险表）；本文保留为粒度论证与改造面证据档案，不再作为待裁决提案。
> 证据基于 HEAD `14403c71f` 只读侦察（两名只读子 agent + 主 agent 复核）；未改生产代码、未提交、未 push。

---

## 0. 结论先行

**可行，而且比「在整份 JSON 上做 DB 写优化」更彻底。** 关键理由不是理论优越，而是**代码现实已经站在这一侧**：

- 浏览器保存链的 `DiffCanvasDocuments` 已经在产**字段级叶路径 patch + before 值**（`operations.go:59-90,120-169`：`patch_node{Patch, Before}` 按 `metadata.content` 这类点分路径），只是后端 `applyCanvasOperations` 把它应用到整份 doc map 后再整份写回（`operations_apply.go:209`）。
- 实体级 CAS（`CanvasEntityVersion` + `checkVersions`，`models_canvas_commands.go:13-20`、`service.go:438-460`）、幂等回执（`CanvasCommandReceipt`）、写收口（`ExecuteHost`，`host_mutation.go:16-146`）全部现成。
- 计算层复用约 70%；真正要改的是**落盘语义**（把字段 patch 落到字段行而非整份 JSON），不是重造 diff/CAS/历史协议。

**代价必须如实说**：整份 JSON 目前是写/读/事件/校验四条路径的共同工作副本，生产代码里有 **约 75 处显式整份解析入口（app 层 `creationDocument(canvas.PayloadJSON)` 就 55 处，60+ 文件）**。这是主要改造面。好在 A1（复用内核）+ D1（一套 patch route）+ 三面门面化裁决已经提供了收敛点，不需要逐文件独立重写。

**推荐粒度**（需裁决）：
- **存储/写入 = 字段路径（leaf path）**，形如 `node:<id>#metadata.content`——复用现成 `diffCanvasObject`/`capability.PatchField.Path`。
- **CAS / version = 实体级**（`node:<id>` / `connection:<id>` / `project:<field>`）——复用现成 `CanvasEntityVersion`，不制造字段级 version 表爆炸。
- **事件 / 回执 / 历史 = operation 级 + Inverse**——`ChangeSet` 节点级可先沿用，后续细化。

**JSON 的降级定位**：只在「导出 / 历史快照 / 分享 / 备份 / 前端 GET 投影」时从结构化真相源 **assemble**，按 revision 版本戳校验，不做常规写路径的输入。低频消费几乎不用改。

---

## 1. 为什么这个转向能成立：整份 JSON 从来不是好的工作副本

| 现状事实 | 证据 |
| --- | --- |
| 命令内核每次写先整份 Unmarshal，再整份序列化回写 | `commands/service.go:75-83`（`state()`，调用点 `:133,526`）、`:636,645`（`canonical(plan.Document)` → `row.PayloadJSON`） |
| 浏览器保存的 operations 已经是字段级 patch + before | `operations.go:35-46`（`Patch`/`Before` map）、`:59-90`（`DiffCanvasDocuments`）、`:120-169`（`diffCanvasObject` 递归叶路径） |
| 但后端把它应用到整份 doc 再整份落库 | `operations_apply.go:178`（`applyCanvasOperations(payload, operations)`）、`:209` |
| Agent 读面（含 `ls -l`/`cat`）全是「整行 → 整份 map → 局部呈现」 | `cloud_agent_read_tool.go:142-156`、`cloud_agent_canvas_read.go:32-43`、`cloud_agent_read_ledger.go:120-142` |
| 写后前端固定全量回读 | `web/src/services/user-data-sync.ts:1781`（成功后 `getRemoteCanvasProject`）、`:1432`（冲突恢复） |

**结论**：现状是「用整份文档当工作副本 + 在它上面做局部语义」。局部语义已经存在（字段 patch、实体 version、Inverse），只有**存储形态**没跟上。用户设想本质是把已经存在的局部语义扶正为真相源，把整份 JSON 退回导出职责——方向自洽。

---

## 2. 三种候选数据结构（核心技术选择）

| 方案 | 真相源形态 | 局部性 | 复用度 | 代价 | 适配度 |
| --- | --- | --- | --- | --- | --- |
| **S1 字段行表（推荐）** | `canvas_fields(canvas_id, epoch, entity_key, path, value_json, before?, version)`；实体行 `canvas_entities(canvas_id, epoch, key, version, generation, deleted)`；节点/连线顺序单独存 | 字段级写入，实体级 CAS | 高：`diffCanvasObject` 产 patch；`capability.PatchField.Path` 是现成路径授权层（`descriptor.go:96,201-202`）；`checkVersions` 直接复用 | 字段行数 ≈ 节点数 × 字段数； Hollywood 式批量写需批次化；assemble 需按实体聚合 | **最符合「可局部编辑」诉求** |
| **S2 节点行表** | `canvas_nodes(canvas_id, node_id, doc_json, version, generation)` + `canvas_connections` + `project_fields` | 节点级写入（整节点 JSON） | 最高：`ChangeSet.Entities` 已是整节点（`planner.go:276-278`），`ApplyChanges` 直接对应 | 节点有 50+ 字段时仍写整节点，只比整份文档省 1/N；字段级并发合并不如 S1 | 过渡方案，省事但不彻底 |
| **S3 operation log（事件溯源）** | append-only `canvas_ops` 为真相源；状态从 log 重放物化 | operation 级 | 中：`CommandEvent`/`Receipt`/`Inverse` 现成，但需快照机制 | 重放成本、物化一致性、跨 epoch 归档；改造最重 | 理论最纯，落地最重 |

**建议 S1**（字段行 + 实体 version 行），理由：S1 正好复用浏览器已在用的字段级 patch 语义与 `capability` 字段路径授权层；S2 不解决"一个节点几十字段仍整节点写"；S3 引入重放复杂度，与 pre-launch 快速收敛不匹配。

**S1 的表结构与现有设施的对应关系**：

| 新表/列 | 现成对应物 | 证据 |
| --- | --- | --- |
| `entity_key, version, generation, deleted` | `CanvasEntityVersion` 原样升格（加内容列或配套内容表） | `models_canvas_commands.go:13-20` |
| `path, value_json` | `diffCanvasObject` 的 patch 键 + `capability.PatchField.Path` | `operations.go:120-169`；`descriptor.go:96,201-202` |
| `before` 值 | `CanvasOperation.Before` / `FieldBaseline{Exists,Value}` | `operations.go:43`；`contracts.go:120-123` |
| 写入 CAS | `checkVersions` + `FieldBaselines.validateFieldBaselines` | `service.go:438-460`；`field_merge.go:94-153` |
| 幂等 / 回执 | `CanvasCommandReceipt` + `Receipt.Changes`（需补 `Inverse`） | `service.go:533-540,675-689`；`contracts.go:33-47`（当前无 Inverse） |
| 写入收口 | `ExecuteHost` mutate 回调改为产出字段 patch | `host_mutation.go:16-146` |

---

## 3. 复用度清单：不要重造的现成抓手

来自第二份侦察（带证据）：

| 现成抓手 | 能否直接复用 | 需补什么 |
| --- | --- | --- |
| `diffCanvasObject` + `CanvasOperation.Patch/Before` 叶路径 diff | **直接复用为字段级存储单元** | 把 Patch/Before 从请求结构提升为持久行 |
| `capability.PatchField.Path` + `baselinePath` + `writePath` | 直接复用为字段路径授权/解析层 | 路径 → 字段行的映射与索引 |
| `SaveCommandVersions` + `checkVersions` + Generation CAS | **直接保留为实体级 CAS** | 内容行与 version 行同事务落盘 |
| `ExecuteHost` 单一写收口 | 升为唯一 patch route | mutate 契约改为产出字段 patch；6 处回调改造 |
| `ChangeSet` + `Diff` + `Inverse` + `ApplyChanges` | 作为事件/历史载荷沿用，**不能作存储** | `Inverse` 纳入 Receipt（当前只在 `PlanResult`，`contracts.go:187`，`Receipt` 无该字段）；Diff 从 patch 直接算 |
| `CanvasCommandReceipt` 幂等 + `CanvasCommandEvent` 事件序列 | 与存储形态解耦，沿用 | 事件 JSON 内 `Changes` 语义改字段级 |

**高工作量/需小心的三块**：
1. `references.Reconcile` 派生 edges（`reconcile.go:49-173`）：现在是隐式写 `next["connections"]`，字段级存储下必须显式化为「派生字段/派生实体 + 失效重算」，否则每次局部写都要重算整份连线。
2. `ApplyChanges`/`Diff` 目前输入是整份 doc（`planner.go:311-385`），要改成从字段 patch 直接算。
3. `cloud_agent_media.go:611-635`、`cloud_agent_undo.go:90`、`canvas_bridge.go:341` 等**绕过命令层的整份写**必须并入同一 patch route（D1），否则结构化真相源会被旁路写回破坏。

---

## 4. 改造面分级（第一份侦察的量化）

**大改（数据流重写）**：

| 模块 | 规模 | 收敛路径 |
| --- | --- | --- |
| `commands/service.go` 的 `state`/`persist` | 2 个核心函数（`:75-83,:630-654`） | 改落盘语义，diff/CAS 不动 |
| app 层 `creationDocument(canvas.PayloadJSON)` | **55 处 / 40+ 文件**（media/storyboard/previs/drawing/approval 等） | 按 A1 收敛为**一个内核适配点**，不是 55 处独立改 |
| 事件投影 / patch 校验 / 读账本 | `canvas_command_projection.go:27-49`、`cloud_agent_canvas_events.go:99-112,267-292`、`cloud_agent_read_ledger.go:120-142` | C'① 信任内核 diff 后可大幅瘦身 |
| Agent 读面 FS / 字段索引 | `cloud_agent_canvas_read.go:32-43`、`cloud_agent_canvas_path.go:41-46`、`cloud_agent_canvas_field_index.go:91,199-208` | 字段级真相源下反而可按需装配 |
| 历史 / 迁移 / 引用守卫 | `canvas_history.go:37-75,200-285`、`shot_migration.go`、`reference_migration.go` | 低频，改为「投影时 assemble」 |

**小改**：handler GET/ETag（`handler/user_data.go:524-548,695-723`，已有 `Omit("payload_json")` 先例 `canvas_live_reads.go:54`）；分享/快照出口（`canvas_share.go:223-249`、`handler/canvas_history.go:28-40`）；前端写后回读（`user-data-sync.ts:1781,1432`）。

**无需改（若 JSON 继续作对外投影）**：前端 store / rebase / operations 生成（`use-canvas-store.ts:20-90`、`user-data-sync.ts:1236-1291`、`canvas-sync-rebase.ts:49`）、OpenAPI 契约、能力卡声明。

**高频 vs 低频边界**：写路径（内核、事件投影、账本、patch 校验）是高频，必须改；导出/快照/分享/备份/迁移是低频，继续消费 assemble 出的投影 JSON 即可。

---

## 5. 对已定裁决的影响（哪些变简单、哪些要重裁）

| 已定裁决 | 在结构化真相源下 |
| --- | --- |
| **后端物理真源** | 不变——只是真源的形态从整份 JSON 变成结构化表 |
| **三面门面 / agent ⊆ program** | **更自然**：门面从「切整份 JSON 的字段」变成「选字段行/实体的可见性」，可断言性更强；`capability.Field` 仍是唯一字段语义声明 |
| **A1 复用 commands 内核** | 不变——内核继续是唯一 Mutate，只是 `persist` 落盘从整份 JSON 改为字段行；`Execute` 生产零调用问题（审计 P0）恰好在本轮一并解决 |
| **B1 读账本在 agent adapter** | **可能简化但不取消**：账本口径从「整份文档全档位指纹」（`cloud_agent_read_ledger.go:120-142`）变为「字段行指纹」，fail-closed 语义不变；仍需 adapter 前置门 |
| **C1 低频大批次** | 不变；字段级写入后写锁 `s.mu.Lock()` 的压力进一步下降 |
| **D1 一套 patch route** | **强化**：结构化写入天然产出字段级变更，patch 不必再靠 before/after diff，`cloudAgentPatchCoversDocument`（`:267-292`）全量对账可退役 |
| **C'① 信任内核 diff + Inverse 入 Receipt** | **更彻底**：Inverse 从字段 patch 天然产生，且必须补 `Receipt.Inverse`（当前缺失，`contracts.go:33-47`）；完整性安全阀从全量对账改为字段级单测 |
| **task 独立于画布 CRUD** | 不变——task 继续经 `ExecuteHost` 写端口用内核 |

**裁决结果（2026-12-03 用户已拍板，采纳本文全部建议）**：
1. **R1 真相源形态**：✅ 正式废弃「整份 JSON 唯一真相源」，改 S1 字段行表。
2. **R2 粒度**：✅ S1（字段行 + 实体级 CAS）；不采 S2 节点行 / S3 event log。
3. **R3 JSON 投影消费边界**：✅ 前端 GET / 历史 / 分享 / 备份读 assemble 投影；写路径 / B1 账本 / patch 直读字段行。
4. **R4 迁移策略**：✅ pre-launch 直接迁移、不留兼容层、**不保留 `payload_json` 列**（按需 assemble）。

落地顺序与 DDL/迁移/SQL/风险见 `canvas-structured-source-cutover-plan.md`；本文 §6 的 D0–D5 阶段编号已被该文档刀 1–4 取代（顺序改为「真相源先于内核、内核后三面 adaptor」）。

---

## 6. 推荐实施路径（假设 R1-R4 按建议裁决）

不建双写/兼容层（fresh cutover 纪律），在独立分支一次性切换，回退靠 git。

| 阶段 | 动作 | 闸门 |
| --- | --- | --- |
| **D0** | 裁决 R1-R4；定 `canvas_fields` / `canvas_entities` 表结构与 migrate 脚本；零生产改动 | 方案定稿 |
| **D1** | 内核 `persist` 改字段行落盘；`ExecuteHost` mutate 契约改产出字段 patch；补 `Receipt.Inverse` | 命令层测试全绿；幂等/CAS/undo 行为不变 |
| **D2** | 三面 adapter 接入：浏览器 operations 直落字段行、Agent bash canvas 写走内核、程序写走门面；清理 3 处整份写旁路 | 守卫测试：无绕开内核的画布写 |
| **D3** | 导出投影层：assemble(revisions) 供给 GET/历史/分享/备份；前端写后回读改为回执增量 apply（`user-data-sync.ts:1781` 退役） | 前端 rebase 测试全绿；写后 GET 归零 |
| **D4** | 读面/账本/patch 改用字段行：账本字段指纹、patch 从字段变更投影、`cloudAgentPatchCoversDocument` 退役 | Agent 读写测试全绿；`ls -l` 字段行为不变 |
| **D5** | 退役 `payload_json` 列与整份快照链；数据迁移脚本收口 | 全链路 CI 绿；迁移可重放 |

---

## 7. 一句话回答用户

你的方向成立，而且利用了现有代码的核心资产：**浏览器已经在发字段级 patch，内核已经有实体级 CAS，缺的只是把落盘从「整份 JSON」换成「字段行」**。代价是 app 层 55 处整份解析入口要收敛到一个门面——但 A1 + D1 的裁决已经为这次收敛铺好了路。需要先拍板 R1-R4 四个裁决，尤其是「字段级存储 + 实体级 CAS」这个粒度组合。

---

## 8. 边界声明

本文只读评估，未改生产代码/配置/测试/其他设计文档；未 git add / commit / push。工作区并发 session 对 `local-first-agent-product-plan.md` 等的改动未触碰。侦察事实来自 HEAD `14403c71f`，带 `文件:行号`；标注「推荐/建议/推测」的部分未经用户裁决。
