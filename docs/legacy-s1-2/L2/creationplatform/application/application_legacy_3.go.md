# `application/application_legacy_3.go`

> 域：creationplatform · 角色：创作方案 op 校验 / 画布快照 / 建画布 / 画布提交 diff 校验 · 迁移判断：明确退役 · 代码量：约 316 行

## 1. 角色（承担什么）

CreationRun 的“画布”部分：`validateCreationOps` 校验模型给出的方案操作（add_node/update_node/connect_nodes/select_nodes）；`creationApprovalBaseline` 计算更新节点的批准基线；`creationCanvasSnapshot` 读画布快照与 hash；`createRunCanvas` 新建/复用画布；`commitCreationCanvas` 把用户同步的画布文档按“已批准方案”做逐字段 diff 校验后提交；`creationObjects`/`creationAddedNode`/`validateCreationCanvasDiff` 为 diff 规则。它是 decommission 所称“CP 里 39% 其实是 canvas 规则”的主要载体（CPF-02）。

## 2. 业务逻辑（可验证的事实）

- ✅ `validateCreationOps(ops)`（`:31-70`）：`len` 须在 1..100（400 “方案必须包含 1 到 100 项明确画布操作”）；`validateCreationJSON(ops)`（1MB+密钥扫描）；ID 去重；仅允许：
  - `add_node`：`ID` 非空且不重复；`NodeType` 必须在 `canvas/capability.BuiltinRegistry().Resolve` 中（“该节点类型不在本期创作范围”）；
  - `update_node`：`ID` 非空；`Patch` 键只允许 `title|position|width|height|metadata`（“方案包含不支持的节点更新字段”）；
  - `connect_nodes`：`ID/FromNodeID/ToNodeID` 均非空；
  - `select_nodes`：放行；
  - 其余类型 → 400 “创作方案仅允许新增、连线、更新和选择节点”。
  - 注意：不校验 `connect_nodes` 的 `ID` 唯一/端点存在（在 diff 阶段才用新节点集校验）；`select_nodes` 无字段校验。
- ✅ `mergeCreationMaps(left,right)`（`:71-80`）：浅合并（right 覆盖 left），新 map，不改输入。
- ✅ `creationDocument(raw)`（`:81-88`）：`json.Unmarshal` 成 map；`doc==nil && err==nil`（如 `null`）→ 400 “画布文档格式无效”。
- ✅ `creationApprovalBaseline(raw, ops)`（`:90-129`）：对每个 `update_node`：节点必须存在（否则 409 “待修改节点不存在”）；baseline 记录 `id` + 被 patch 的非 metadata 字段的**旧值**；metadata 只记录 `merge(patch.metadata, op.Metadata)` 覆盖到的 key 的旧值；返回 `{"nodes":[...]}` 的 JSON 字符串。再 `validateCreationJSON`（基线也不许有密钥）；`add_node`/`connect_nodes` 不生成基线。
- ✅ `creationCanvasSnapshot(userID, id)`（`:130-140`）：读 run → 读 `CanvasDocument(user, run.CanvasID)`（经 `canvasDocument` 解 map）→ `{"document": doc, "snapshotHash": creationHash(doc)}`。不含 run 状态；不做 guard/成员校验（store 的 `CanvasProjectForUser` 按 owner）。
- ✅ `createRunCanvas(userID, id, req)`（`:141-183`）：`TaskPrincipal(userID)` → 锁 → 事务：
  - `validateCreationGuard`；`run.Status ∈ {paused,cancelled}` → 409 “请先恢复创作任务”；`run.ApprovedAt == nil` → 409 “请先确认方案”；
  - 若 `run.CanvasID != ""`：验证 `CanvasProjectForUser` 仍存在 → 409 “已关联画布失效，请核对后继续”；已存在则返回 `{run, canvasId}`（幂等，不新建）；
  - 否则 `cid=NewID()`；`emptyCreationCanvas(cid, now)`；`ValidateCanvasStorage(user, creating=true, len(raw))`；`CreateCreationCanvas(principal, cid, "智能创作", raw)`；`run.CanvasID=cid`；`Revision++`；`Status="waiting_canvas"`；返回 `{run, canvasId}`。
- ✅ `commitCreationCanvas(userID, id, req)`（`:184-236`）：锁 →
  - `canvas.ValidateSyncedPayload(req.Document, "画布")`（canvas 域同步载荷校验）；`validateCreationJSON(req.Document)`；`canvas.ValidateCanvasMediaAssets(userID, req.Document)`；解 `doc`；
  - 事务：guard；`Status ∈ {paused,cancelled}` 拒；`ApprovedAt == nil` → 409 “当前方案尚未批准”；读当前画布 `canvas, _, before`；**`creationHash(before) != req.ExpectedSnapshotHash` → 409 “画布已变化，请重新读取后核对”**；反解 `ApprovedOperationsJSON` → `validateCreationCanvasDiff(repo, userID, run, before, doc, ops)`；
  - `ValidateCanvasStorage(user, creating=false, len(req.Document)-len(previousRaw))`（差量，可为负）；`SaveCreationCanvas(canvas, previousRaw, req.Document)`；返回 `{"snapshotHash": hash(doc)}`。
  - ⚠️ 提交的文档必须与当前画布 hash 匹配（乐观并发），并满足批准方案 diff；最终写由 `store.SaveCreationCanvas` 再次用 `commands` 的 revision CAS。
- ✅ `creationObjects(value)`（`:237-255`）：值必须是 `[]any`（否则 400 “画布节点或连线格式无效”）；每项 map 且 `id` 非空**唯一**（否则 400 “画布对象 ID 缺失或重复”）；返回 `id→map`。
- ✅ `validateCreationCanvasDiff(repo, userID, run, before, after, ops)`（`:256-284`）：若 `run.ApprovedCanvasJSON != ""` → 解出基线节点；`validateCreationDocumentFields(before,after)`；`d.readObjects(before,after)`；`d.indexOperations(ops)`；对所有旧节点 `validateExistingNode`；`validateAddedNodes`；`validateEdges`（规则见 `canvas_diff.go`）。
- ✅ `creationAddedNode(op)`（`:286-316`）：默认 `width=340, height=240, title="Note"`；`BuiltinRegistry().Resolve(op.NodeType)` 命中则用 `DefaultWidth/DefaultHeight/Label`；默认 metadata `{"content":"","status":"idle"}`，命中且 `op.Metadata==nil` 时用 `capability.Metadata("")`；`op.Width/Height/Title` 覆盖；`position` 取 `op.Position` 否则 `{x,y}`（`op.X/Y` 或 0）；返回 `{id,type,title,position,width,height,metadata(merge)}`。
- ⚠️ 节点默认值/元数据来自 `canvas/capability` 的 `BuiltinRegistry()`（全局单例）——CP 应用层直接读 canvas 的全局注册表；绿地 G4 禁包级全局状态，Canvas 2.0 的节点类型/默认值应由 canvas 自己持有、经端口提供。
- ⚠️ `createRunCanvas` 的“已存在直接返回”不检查 `run.ApprovedAt` 之外的状态（如 `waiting_canvas` 之后是否可重入）；幂等靠 `run.CanvasID` 已写。

## 3. 连接（谁用它 / 它用什么）

- 上游：`application_api.go`（CreateRunCanvas/CommitCreationCanvas/CreationCanvasSnapshot）；`run_actions.go`（`approveCreationProposal` 调 `creationApprovalBaselineForCanvas` → `creationApprovalBaseline`）；`application_legacy_2.go`（`checkCreationPriceSignature` 等无关）；`validation_api.go`（导出的 `ApprovalBaseline/ValidateCanvasDiff/ValidateOperations` 包装这些函数）。
- 下游：`canvas/capability.BuiltinRegistry`（`Resolve`/`Metadata`/`DefaultWidth` 等）；`canvas.ValidateSyncedPayload`；`RunTx`（`CanvasProjectForUser`、`CanvasDocument`、`ValidateCanvasStorage`、`CreateCreationCanvas`、`SaveCreationCanvas`）；`canvas/references.Version`（经 `projection.emptyCreationCanvas`）；`kernel`。
- 跨域边：`creationplatform → canvas`（能力注册表/同步载荷校验/媒体资产校验/命令写入）。绿地：这些规则归 Canvas 2.0（`Write.Apply`/字段级 LWW/结构 CAS/`outputs` 指针 CAS）；`createRunCanvas` 归 canvas 的建画布用例。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用（若 Canvas 2.0 需要对照）：① 方案 op 的 1..100 上限与类型白名单；② 新增节点默认值/元数据来自节点能力声明（不是前端硬编码）；③ 批准基线只记被改字段旧值；④ “画布提交必须与批准方案逐字段一致、手工编辑要重新确认”的严格程度；⑤ `ExpectedSnapshotHash` + revision CAS 的乐观并发；⑥ 删除/修改已有连线一律拒。
- 反例（为何不可原样搬）：这套“文档级 diff vs 批准 ops”的整个模型被 **Canvas 2.0 的字段级 LWW + `Command=op` 三面同级**取代（`PR13 docs/greenfield/05` §二 Slice 3）。新口径：同一 `(nodeId, path)` 后到覆盖前到，`BaseVersion` 降为观测值，`revision_mismatch` 只限 `creates`/`deletes` 等结构操作；不再有“手工编辑检测/批准范围白名单”这一整套。**因此本文件的 diff 规则是 🛠️ 已改判退役，不是“待迁移规则”**（decommission §2.3 的“回流 canvas”也被 05/README §三 取代）。
- 反例：CP 应用层直接 `canvas/capability.BuiltinRegistry()` 全局单例、调 `canvas.ValidateSyncedPayload`/`ValidateCanvasMediaAssets`，让 canvas 的规则/注册表反过来依赖 CP 的 op 结构（`CreationCanvasOp`）；拆壳时这些函数要么搬到 canvas、要么改签名。
- 反例：`createRunCanvas` / `commitCreationCanvas` 都在 `sync.Locker` 下运行，多实例无效；真正并发安全靠 `ExpectedRevision`（store 层）。

## 5. 绿地重写落点（What if rewriting）

- 落点：**整体退役**（不迁 `canvas/creationrun`；`PR13 docs/README.md §三`）；对应能力归 **Canvas 2.0**：节点/结构写入走 `Write.Apply`（`Command=op`，三面同级）、字段级 LWW、结构/引用 CAS、`outputs` 指针 CAS、未授权/已删统一 404；节点类型/默认值归 canvas 的声明表（`canvas2/08`）；建画布归 canvas 用例。
- 保留为“要对齐的点”：建画布默认字段、节点默认尺寸/标题、`ExpectedSnapshotHash`→新 `BaseVersion` 观测语义、并发写只允许一个成功（新：字段级 LWW 后不同字段可并发、结构操作 CAS）。
- 必须丢弃：`validateCreationCanvasDiff`/`validateCreationManualEdits`/`validateExistingNode` 这套批准白名单 diff；`ApprovedCanvasJSON` 基线；`select_nodes`；`sync.Locker`；`BuiltinRegistry()` 从 CP 调用。
- 最小测试（Canvas 2.0 侧）：并发改不同字段均成功（LWW）；并发 `creates`/`deletes` 只有一个成功；agent 默认不能改结构字段；结构字段/设置字段按声明表写入；`outputs` 指针 CAS。

## 6. 证据

- `backend/internal/creationplatform/application/application_legacy_3.go:31-70` — 方案 op 白名单与上限/ID 规则。
- `backend/internal/creationplatform/application/application_legacy_3.go:90-129` — 批准基线。
- `backend/internal/creationplatform/application/application_legacy_3.go:130-183` — 快照与建画布。
- `backend/internal/creationplatform/application/application_legacy_3.go:184-236` — 画布提交与 ExpectedSnapshotHash。
- `backend/internal/creationplatform/application/application_legacy_3.go:237-316` — 对象校验、diff 入口、节点默认值。
- `backend/internal/canvas/application/document_raw.go:14-32` — canvas 侧反向委托 CP 的 `DomainObjectsRaw/DocumentRaw/AddedNodeRaw` 与绑定回填。
- 圣经：`PR13 docs/greenfield/05-gen2-impact-and-legacy-distillation.md` §二 Slice 3；`PR13 docs/README.md §三`（CreationRun 退役）。
