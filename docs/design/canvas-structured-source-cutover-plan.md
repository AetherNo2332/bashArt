# 结构化真相源切换总流程：R1–R4 裁决 + 先真相源后内核后三面

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：文中 `app/cloud_agent_*` 与 `internal/app` 路径；`internal/app` 已删除，写核在 `backend/internal/canvas/commands`，三面适配在 `backend/internal/agent/**`。
> 仍有效：R1–R4 裁决（字段行真相源、JSON 降为导出投影）。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 状态：**裁决定稿，施工流程已排程**。2026-12-03。本文是画布真相源从「整份 `payload_json`」切换到「S1 字段行表」的**总施工入口**。
> 上游裁决依据：`canvas-structured-source-evaluation.md`（评估，含改造面/复用度/粒度论证）。
> 关联现行文档：`canvas-unified-crud-facade-plan.md`（A1/B1/C1/D1）、`canvas-crud-kernel-final-decisions.md`（task 独立 / C'① / 两链开销）、`canvas-crud-kernel-audit.md`、`canvas-crud-db-write-optimization.md`、`canvas-json-source-three-surface-facade-plan.md`（三面门面）、`canvas-sync-three-surface-facade-view.md`（变更集投递形态）、`canvas-patch-retirement-operation-surface.md`（patch 退役 + 前端操作面定稿）。
> 证据基于 HEAD `14403c71f` 只读侦察（两名只读子 agent + 主 agent 复核）；未改生产代码、未提交、未 push。

---

## 0. 结论先行

**用户 2026-12-03 裁决 R1–R4 全部采纳，并按用户新增顺序洞察重排施工链路**：

| 裁决 | 结果 |
| --- | --- |
| **R1 真相源形态** | 正式废弃「整份 `canvas_projects.payload_json` 为唯一真相源」；真相源改为 **S1 字段行表**（结构化、可局部编辑） |
| **R2 粒度** | **S1 字段行**：`canvas_fields(entity_key, path, value_json, commit_revision)` + `canvas_entities(version, generation, deleted)`；**CAS 保持实体级**（不造字段级 version 表） |
| **R3 JSON 投影边界** | JSON 降为导出投影：**前端 GET / 历史 / 分享 / 备份继续读 assemble 投影**；写路径 / B1 读账本 / patch 生成**直读字段行** |
| **R4 迁移策略** | pre-launch **直接迁移、不留兼容层、不保留 `payload_json` 列**；assemble 按需重建投影 |

**核心顺序洞察（用户原话）**：*"这个真相源变更甚至先于内核的重构和切换，内核完成后就是三面 adaptor 的统一"*。即：

```
真相源切换（字段行落盘 + 迁移） → 内核重构收口（唯一 Mutate / Receipt.Changes 原生变更集投递） → 三面 adaptor 统一（前端=操作面，不持业务真相副本；交互态留前端）
> **patch 口径修正（2026-12-03 追加，见 `canvas-patch-retirement-operation-surface.md`）**：patch 生成层（Agent diff/shrink/covers）与合并层（前端三方合并）均退役，只保留「字段变更集投递」作为内核原语——字段行写入天然携带变更集，前端不持副本则无可合并对象。下文刀 2/3/4 已按此修正。
```

这与先前 C0–C5 顺序（内核先行）**相反**——先前提案的 `C1 browser 迁入` 现在整体后移到真相源落地之后。理由：如果先在整份 JSON 上把三面迁进内核，随后又要改内核 `persist` 落盘为字段行，等于把同一处内核改两遍；直接在内核层一次换成字段行，三面 adapter 只需对接最终形态。

**数据库结论**：项目是**默认 SQLite + 服务器 Postgres 双驱动**（复核 `database.go:23-43`、`go.mod:13,25-26,28`、`docker-compose.yml:13`/`docker-compose.server.yml:43`）。字段行表**优先接 SQLite**（本地默认部署、WAL+busy_timeout 已配），用 GORM model + 双方言 DDL 保持 Postgres 一致可用；多实例/服务器部署走 Postgres。

---

## 1. 字段行概念模型（R2 落地规范）

### 1.1 key 规范

四元组 `(canvas_id, epoch, entity_key, path)`，唯一性/主键即此四元组（epoch 必须入键，否则跨 epoch 恢复冲突）。

| 组成 | 形态 | 现成对应物（证据） |
| --- | --- | --- |
| `entity_key` | `node:<id>` / `connection:<id>` / `project:<field>` | 现网实体键就是这三种（`commands/service.go:90-96`；顺序字段 `project:nodeOrder`/`project:connectionOrder` 见 `host_mutation.go:115-123`） |
| `path` | 点分叶路径，如 `metadata.content` | `diffCanvasObject` 递归产叶路径（`operations.go:120-169`）；`capability.PatchField.Path` 按 `.` 拆写回（`descriptor.go:200-221`）；`setCanvasPath` 可逆写回（`operations.go:172-197`，`null` 删键） |
| `value_json` | 每叶一行的 JSON 值 | `CanvasOperation.Patch/Before` 即 `map[string]json.RawMessage`（`operations.go:35-46`） |
| `epoch` | 复用 `CanvasDocumentEpoch.Epoch` | `models_canvas_commands.go:5-12`、`service.go:530-532` |
| `commit_revision` | **可见性栅栏**（新增，见 §4.1 风险 1） | revision 自增点 `service.go:632` |

### 1.2 整节点重建 / 删除

- **整节点重建** = 同一事务内删除该 `entity_key` 的旧字段行 + 全量 re-insert；`canvas_entities.version/generation` 递增（generation 语义沿用 `models_canvas_commands.go:13-20`、重置逻辑 `repository/canvas_commands.go:48-74`）。
- **删除** = `canvas_entities.deleted=true` + 删除该实体字段行；`deleted` 标志必须保留（区分「从未存在」与「已删除需延续 generation」，字段行 tombstone 保证栅栏证据不丢）。
- **顺序** = `project:nodeOrder` / `project:connectionOrder` 字段行（`Diff` 产 `NodeOrder/ConnectionOrder`，`planner.go:289-295`）。
- **before 不作存储列**：由 `Inverse` 从旧字段行产出——但 `Receipt` 当前无 `Inverse`（`contracts.go:33-47`），`PlanResult.Inverse` 已有（`:182-193`）。**C'① 的 `Receipt.Inverse` 是本切换的硬前置**（见 §3 刀 2）。

### 1.3 assemble 算法（投影重建）

1. 在活跃事务内以 `(canvas_id, epoch)` 读取当前活跃世代最新已提交状态（历史快照仍由 `canvas_document_snapshots` / `CanvasActorHistory` 承担，`canvas_fields` / `canvas_entities` 不承担跨 revision 多版本读）。
2. `SELECT entity_key, path, value_json FROM canvas_fields WHERE canvas_id=? AND epoch=? AND deleted=0 ORDER BY entity_key, path`（同时过滤已软删除实体；`commit_revision` 仅作更新单调守卫与诊断列，不再用 `commit_revision <= :snapshot_rev` 过滤原地覆盖行，避免后续更新覆盖 `commit_revision` 导致旧快照读漏字段）。
3. 按 `entity_key` 分组，按可逆解路径段（普通键保持 `metadata.content` 点分形式，含 `.` / `~` / 空串段做逃逸编码）逐段写回嵌套 map；`deleted=0` 且 `value_json="null"` 写为显式 JSON `null`，`deleted=1` 跳过。
4. `node:*`/`connection:*` → 数组；顺序取 `project:nodeOrder` / `project:connectionOrder` 字段行；其余顶层字段 → `project:<field>`（边界 `planner.go:297-308`）。
5. 附 row 列元数据（title/revision/updatedAt/viewport）——现状已视作列投影（`cloud_agent_canvas_events.go:281-283`、`:302`）。

复杂度 `O(F·L)`（F=可见字段行、L=平均 path 段数），与现状整份反序列化 `O(S)` 同量级，但可只装配目标实体。

---

## 2. 三面协调机制（字段行粒度下）

### 2.1 写链统一

三面不再各自落盘：各自 adapter 把请求翻译成同一 `Command`，由 `commands.Service.Execute`（唯一 Mutate：进程锁 + 单事务 + 幂等 + 实体 CAS + `Receipt.Changes/Inverse`）把字段 patch 原子写入字段行。

| 面 | 写入路径 | 读回路径 |
| --- | --- | --- |
| browser | operations 的 `Patch/Before` → translate 成字段行 patch；`ExpectedEntityVersions` 由实体 version 映射 | 操作面不持业务真相副本、无三方合并；拿 `Receipt.Changes` + 通知按需刷新局部视图 / 按需 GET assemble 投影（`user-data-sync.ts:1781` 固定全量回读与 `complete=false` 回退链一并退役） |
| agent | bash canvas 写走内核 + B1 前置门（作为后端面子集另行治理） | 账本 / 变更集直读字段行；`ls -l`/`cat` 按 `entity_key` 单实体装配或读投影 |
| program | 走后端全能力面 `actor=system`，source 随 Command 进内核 | 同后端读面边界 |

### 2.2 R3 读边界具体划线

| 路径 | 读字段行 | 读 assemble 投影 | 理由 |
| --- | --- | --- | --- |
| 写前 CAS / version 校验 | ✅ | ✗ | version/generation 本就是实体行 |
| B1 读账本指纹 | ✅ | ✗ | 账本即字段指纹，语义变更核心 |
| patch 生成 / Inverse | ✅ | ✗ | 字段变更天然产出 patch |
| `ls -l`/`cat` 主体 | 可选（单实体装配） | ✅ 默认 | 低频读，需完整 FS 视图 |
| GET / 历史 / 分享 / 备份 | ✗ | ✅ | R3 明确投影消费方 |

### 2.3 并发 CAS 取舍

| 选项 | 判断 |
| --- | --- |
| 实体级 CAS（主路径） | 同实体不同字段并发会冲突重放，但复用 `CanvasEntityVersion`、正确性/撤销最简单，符合 C1 低频大批次 |
| 字段级 CAS（有条件） | 复用已有 `fieldMerges` 钩子（`service.go:454-456`）+ 非结构字段判定（`field_merge.go:155-170`）；拓扑/顺序/`generationSpec` 等结构字段仍走实体级 |
| 乐观合并 | 与结构字段互依赖、generationSpec 镜像写耦合，风险最高，不推荐（canvas 生成合同 cutover 后平铺镜像键已删除，镜像写耦合不再存在；结构字段互依赖风险仍在） |

### 2.4 patch 与账本口径

- **patch envelope**：`surface`←adapter；`seq`←`epoch.EventSeq`/`CanvasCommandEvent.Sequence`；`mutationId`←`MutationID→OperationID`；`complete`←内核结构覆盖判定（C'① 后抽为纯函数）；`origin`←`write-response|sse|websocket`。
- **B1 账本改字段指纹**：指纹单元 `(entity_key,path)→hash(value_json)` 按实体聚合；`Edges`←`connection:*` 拓扑投影；`Globals`←`project:*`（含顺序）；账本带 `snapshot_commit_revision`，先比 revision 上界再比字段指纹；口径版本升级（旧账本一律 fail-closed，`cloud_agent_read_ledger.go:72` 现为 6）。门仍在 agent adapter 前置（`FreshnessPort` 注入、不进内核）。

---

## 3. 全链路施工流程（主轴：先真相源 → 后内核 → 再三面）

fresh cutover：一步切换、不建兼容层/双写/开关、回退靠 git（`canvas-unified-crud-facade-plan.md:75`）。四刀切分，每刀独立闸门。

| 刀 | 主题 | 动作 | 验证闸门 |
| --- | --- | --- | --- |
| **刀 1** | 真相源 DDL + 迁移（R1/R2 落地，不拆编译） | 新增 `canvas_fields`/`canvas_entities` GORM model + `v115` migration；一次性展开脚本 + `assemble` 逐字段对拍；双驱动 CRUD 仓储；**此 PR 暂留 `payload_json` 列保证主干持续可编可测** | 全部画布 `assemble` JSON 与原 payload 逐字段相等；字段行数/实体数可解释；迁移事务可重放且 fail-closed |
| **刀 2** | 内核 `persist` 切换（真相源落地内核） | `state()` 改读字段行装配 doc；`persist()` 改字段 patch 落盘，entity version/receipt/event 同事务；补 `Receipt.Inverse`（用途=history/undo/审计，不再喂前端合并）；对外 `Command`/`Receipt` 协议不变。**不新建 patch 投影模块**——`Receipt.Changes`（`service.go:600-605`）本就是字段变更集，写入时天然产出 | commands 测试全绿；幂等/CAS/undo/redo 行为不变；写后 GET 投影一致；无第二套写链 |
| **刀 3** | 内核重构收口 | `ExecuteHost` 通用化为 task 写端口；清理绕过命令层的 3 处整份写（`cloud_agent_media.go:611-635`、`cloud_agent_undo.go:90`、`canvas_bridge.go:341`）；**退役 Agent patch 生成层**：`cloudAgentObjectChanges`/`cloudAgentShrinkChange`/`cloudAgentPatchCoversDocument`（`cloud_agent_canvas_events.go:20-97,267-292`）随整份 JSON 一起删除，128KB 事件上限压力消失 | 守卫测试：所有画布写经 `Execute`/`ExecuteHost`；生成层符号零命中；actor history 三份 JSON 不变 |
| **刀 4** | 两主面与 Agent 子集统一 + 删列（R4 收口） | 先统一两个主面：browser operations→Command（MutationID→OperationID）+ 前端切操作面，program actor=system；Agent 作为后端子集另行接入（同一内核写锁窗口内做 B1 字段指纹读账本 + `ExpectedEntityVersions` + 审批门）；post-commit 唯一通道改走 `canvasChangeNotifier`（删未接线的 `AfterCommit`）投递 `Receipt.Changes`（带 `surface`/`origin`/`seq`/`mutationId`）；确认全仓零直接读写 `PayloadJSON` 后**物理删除 `canvas_projects.payload_json` 列** | 契约测试 `agentFields ⊆ programFields`（写准入 + 读面收窄）；`ls -l/cat` 行为不变；前端业务副本/rebase/三方合并符号零命中；所有面均产变更集；全链路 CI 绿 |

**与旧 C0–C5 的映射**：刀 1 = 新增（旧提案无，本次因 R1 提前）；刀 2 ↔ 旧 C2（agent 迁入）但落点不同——旧 C2 是在整份 JSON 上迁 agent，刀 2 是直接把内核落盘换成字段行；刀 3 ↔ 旧 C0-C1 契约收敛 + 退役 Agent patch 生成层（旧 C4「patch 公共化」被拆散：投递部分归刀 4 的变更集投递，生成部分直接删除）；刀 4 ↔ 旧 C1/C3/C5（三面迁入 + 前端改操作面 + 去全量 GET/三方合并）。**旧 C 编号作为阶段号仍可引用，但施工顺序按本表刀 1→4。**

**读写优化的连锁收益（用户 2026-12-03 补充）**：字段行真相源下，过去被整份 `payload_json` 工作副本强制的绕行**整体消失**——内核 `state()` 不必每笔整份反序列化（`service.go:75-83`）、`persist()` 不必整份序列化回写（`:636,645`）、`SaveAgentCanvasWrite` 不必为 CAS 再读整份（`:188`）、Agent patch 不必 before/after 全文 diff（`cloud_agent_canvas_events.go:99-153`）、`cloudAgentPatchCoversDocument` 全量对账退役（`:267-292`）、前端写后固定全量 GET 退役（`user-data-sync.ts:1781`）。这不是「削三处写放大」而是结构性消除 O(S) 文档绕行；注意 history/event/receipt/version/lease 多表写是语义必需，不随字段行消失（详见 `canvas-crud-db-write-optimization.md` §3.5）。这些收益随刀 1–2 一起发生，不单列优化提交。

**过渡说明**：不保留对外持久双写/兼容层。内核计算层短期保留「整份 Document 内存视图」由字段行 assemble 提供——这与「继续落盘 payload_json」是两回事；唯一读旧 payload 发生在刀 1 迁移脚本内、事务中、随切一起发布，不算兼容层。回退靠 git + 迁移前 DB 备份。

---

## 4. 字段行表接入 sqlite / postgres

### 4.1 现状（已复核）

默认 SQLite（WAL + busy_timeout=5000，`database.go:26`）；服务器部署 Postgres（`docker-compose.server.yml:43`）；已有双方言迁移工具（`cmd/migrate-sqlite-postgres/main.go:24-59`）；批量写 `CreateInBatches(...,200)`（`repository/canvas_commands.go:48-74,117-141`）、upsert 先例（同处 `clause.OnConflict{UpdateAll:true}`）、PG 行锁先例（`canvas_history.go:104-106`）、PG advisory xact lock（`migrations.go:760`）。

### 4.2 DDL（双方言）

```sql
-- SQLite（postgres 同名表，类型用 varchar/bigint/boolean/timestamptz，deleted 用 bool）
CREATE TABLE canvas_entities (
  canvas_id TEXT NOT NULL, epoch TEXT NOT NULL,
  entity_key TEXT NOT NULL,            -- node:<id>/connection:<id>/project:<field>
  version INTEGER NOT NULL, generation INTEGER NOT NULL DEFAULT 0,
  deleted INTEGER NOT NULL DEFAULT 0, commit_revision INTEGER NOT NULL, updated_at TEXT NOT NULL,
  PRIMARY KEY (canvas_id, epoch, entity_key)
);
CREATE INDEX idx_canvas_entities_visible ON canvas_entities (canvas_id, epoch, commit_revision);

CREATE TABLE canvas_fields (
  canvas_id TEXT NOT NULL, epoch TEXT NOT NULL, entity_key TEXT NOT NULL,
  path TEXT NOT NULL,                  -- 点分叶路径 metadata.content
  value_json TEXT NOT NULL,            -- 用 TEXT 不用 jsonb：canonical JSON 是字节级身份（幂等比对依赖，service.go:43,515-540）
  deleted INTEGER NOT NULL DEFAULT 0, commit_revision INTEGER NOT NULL, operation_id TEXT,
  PRIMARY KEY (canvas_id, epoch, entity_key, path)
);
CREATE INDEX idx_canvas_fields_visible ON canvas_fields (canvas_id, epoch, commit_revision);
CREATE INDEX idx_canvas_fields_entity  ON canvas_fields (canvas_id, epoch, entity_key);
```

`value_json` 选 TEXT 而非 jsonb：现有 `payload_json` 即 `gorm:"type:text"`（`models_project.go:400-408`），jsonb 会规范化键序/数值格式，破坏逐字段对拍与 canonical 幂等。

### 4.3 并发 / CAS SQL（两方言同构）

```sql
-- ① 实体级 CAS（事务内先做，RowsAffected/RETURNING 必须为 1）
UPDATE canvas_entities SET version=:new_rev, commit_revision=:rev, deleted=false, updated_at=now()
 WHERE canvas_id=:cid AND epoch=:ep AND entity_key=:key AND version=:expected AND deleted=false;
-- ② 字段行批量 upsert（同事务、同 commit_revision，批量 200；含 deleted=EXCLUDED.deleted 且用 <= 兼容同 revision 先删后写）
INSERT INTO canvas_fields (canvas_id,epoch,entity_key,path,value_json,deleted,commit_revision,operation_id)
VALUES (...) ON CONFLICT (canvas_id,epoch,entity_key,path) DO UPDATE
   SET value_json=EXCLUDED.value_json, deleted=EXCLUDED.deleted, commit_revision=EXCLUDED.commit_revision, operation_id=EXCLUDED.operation_id
 WHERE canvas_fields.commit_revision <= EXCLUDED.commit_revision;
-- ③ assemble 可见性读（活跃世代最新已提交状态，WHERE canvas_id=? AND epoch=? AND deleted=0）
```

SQLite 库级单写者，多实例共享文件不可靠；服务器部署走 Postgres（MVCC + 行锁 + `idle_in_transaction_session_timeout` 兜底）。

### 4.4 迁移（R4）

一次性展开脚本作为新 migration 版本 **`v115`**（当前 `main` `54ceacceb` 最高已为 `114`，因 PR #163 引入 `agent_canvas_mutation_revision_anchors`）：事务内读 `canvas_projects(id,user_id,payload_json,revision)` → 补充缺失的 `CanvasDocumentEpoch` → 递归展开叶路径 → 写实体行（继承已有 `canvas_entity_versions` 的 `version/generation`，缺失则取 `row.Revision`）+ 字段行（`commit_revision=row.Revision`）→ **assemble 与原 payload 逐字段对拍**（`jsonEqual`，`operations.go:549`）→ 不一致回滚整批（fail-closed）→ **全链切换完成后在收尾阶段物理删除 `payload_json` 列**，GET/历史/分享/备份读 assemble 投影。pre-launch 数据少，可单事务全量完成；新表纳入 `database.Models()`、`MigrateCanvasCommands` 与 `verifyMigrationCoverage`（`cmd/migrate-sqlite-postgres/main.go`）。

---

## 5. 风险表

| # | 风险 | 紧迫度 | 处置 |
| --- | --- | --- | --- |
| 1 | 跨 revision 可见性：reader 跨两次 commit 读到半更新字段行 | 高 | `commit_revision` 列 + `snapshot_rev` 上界 + tombstone 不物理删；并发写单测 |
| 2 | 旁路整份写破坏真相源 | 高 | 刀 3 收口 3 处旁路；守卫测试断言所有写经内核 |
| 3 | `Receipt` 缺 Inverse（C'① 硬前置） | 高 | 刀 2 补 `Receipt.Inverse`，撤销/回执单测覆盖 |
| 4 | 字段行数膨胀（节点×字段） | 中高 | 按 entity 批量 upsert（200）；主键索引；tombstone 低频压缩；按需装配可见实体 |
| 5 | assemble 读放大 | 中 | 按 revision 缓存投影；GET 沿用 ETag（`user_data.go:526-532`）；单实体装配可选 |
| 6 | 实体级 CAS 使同实体不同字段互阻 | 中 | 主路径实体级；非结构字段走字段基线合并；实测冲突率后再扩 |
| 7 | B1 账本口径漂移 | 中 | 口径版本升级；旧账本 fail-closed；门仍在 agent adapter |
| 8 | SQLite 多实例共享文件 | 中（多实例） | 单机 SQLite；服务器 Postgres |

---

## 6. 边界声明

本文只改本设计文档 + `canvas-structured-source-evaluation.md` 状态行；未改生产代码、未改其他现行文档、未提交、未 push。`local-first-agent-product-plan.md` 当前为并发 session 的 M 状态，其真相源表述由对方新增，本文**未触碰**该文件。子 agent 侦察全程只读，工作区并发 session 的 `cloud_agent_canvas_command*.go` 未碰。
