# `application/canvas_diff.go`

> 域：creationplatform · 角色：批准方案约束下的画布提交 diff 校验（节点/连线/手工编辑/结果回写） · 迁移判断：明确退役 · 代码量：约 165 行

## 1. 角色（承担什么）

`commitCreationCanvas` 的核心校验器：把“当前画布 before → 提交 after”与 `ApprovedOperationsJSON` 逐项对照，只允许批准过的新增/更新/连线，禁止删除/改旧连线/改未批准字段；对仅 metadata 变化且对应结果回写的情况放行（`validateCreationResultMetadata`）。它是 CPF-02 “画布文档规则寄存 CP”的集中体现。

## 2. 业务逻辑（可验证的事实）

- ✅ `validateCreationDocumentFields(before, after)`（`:13-28`）：顶层字段除 `nodes`、`connections`、`updatedAt` 外必须 `DeepEqual`（否则 409 “画布提交修改了方案外内容”）；`after` 的新增顶层字段（除 `updatedAt`）也拒（“包含方案外字段”）。
- ✅ `readObjects`（`:29-44`）：before/after 的 `nodes` 与 `connections` 都必须是合法对象数组（`creationObjects`：`[]any`，每项 map，`id` 非空且唯一）。
- ✅ `indexOperations(ops)`（`:45-62`）：`add_node→add[id]`；`update_node→updates[id]`（同一 id 可多次）；`connect_nodes→edges[id]`；`add/update` 的 id 标 `approved[id]=true`。
- ✅ `validateExistingNode(repo,userID,runID,id,old)`（`:63-107`）：
  - `next == nil` → 409 “不允许删除已有节点”；`DeepEqual(old,next)` → 通过（未改）；
  - 构造 `expected` = old 浅拷贝 + 合并所有 `updates[id]`：对每个 op，若 `baselineNodes[id]` 存在 → `validateCreationManualEdits(old, metadata, baseline, op)`；应用 `op.Patch`（`metadata` 合并，其余字段覆盖）再 `mergeCreationMaps(metadata, op.Metadata)`；`expected["metadata"]=metadata`；
  - 若 `expected == next` → 通过；若 `!approved[id]` → 409 “不能修改方案外节点”；
  - 只允许“除 metadata 外与 expected 相同 + metadata 由结果回写”分支：`withoutMeta = next + metadata=metadata`；`DeepEqual(expected, withoutMeta)` 不成立 → 409 “节点字段超出批准范围”；否则 `validateCreationResultMetadata(repo, userID, runID, id, metadata, actualMeta)`（真实成功任务/资源；`application_legacy_4.go`）。
  - → 未批准节点不能改；已批准节点的字段必须严格等于“旧值 + 批准 patch”；只有 metadata 可进一步由结果回写。
- ✅ `validateCreationManualEdits(old, metadata, baseline, op)`（`:108-125`）：对 `op.Patch` 的每个非 metadata 键：`old[key]` 必须等于 `baseline[key]` 或等于 `op.Patch` 的目标值，否则 409 “节点已被手工编辑，请重新确认修改范围”；对 `merge(patchMeta, op.Metadata)` 的每个 metadata 键：`metadata[key]` 必须等于 `baselineMeta[key]` 或目标值，否则 409 “节点内容已被手工编辑，请重新确认”。→ 防止用户在提案后手工改了节点、批准 patch 覆盖其内容。
- ✅ `validateAddedNodes`（`:126-141`）：对 `newNodes` 中每个不在 `oldNodes` 的节点：必须有批准 `add[id]`（否则 409 “节点未获方案批准”）；且必须 `DeepEqual(creationAddedNode(op), node)`（否则 409 “新增节点参数与批准方案不同”）。
- ✅ `validateEdges`（`:142-167`）：`oldEdges` 每个都必须与 `newEdges[id]` `DeepEqual`（不允许修改/删除已有连线，否则 409 “不允许修改或删除已有连线”）；`newEdges` 中新增的必须有批准 `connect` op（否则 409 “连线未获批准”）；期望边为 `{id, fromNodeId, toNodeId}` + 可选 `fromHandleId/toHandleId`，必须 `DeepEqual` 且两端节点存在于 `newNodes`（否则 409 “连线参数与批准范围不同”）。
- ⚠️ 规则隐含假设：`after` 不允许重排节点/连线（数组顺序不影响 map 比较，故重排其实可通过——因为用 map 比较；但 `addedNodes`/`edges` 比较是 map 按 id，所以顺序无关）；节点“移动”必须由批准 update patch 的 `position` 明确给出；`metadata` 的回写必须匹配结果。
- ⚠️ 全量 `reflect.DeepEqual` 比较整份对象：浮点/数字类型差异（`json.Number` vs `float64`）可能导致误判——`commitCreationCanvas` 的 `doc` 来自 `creationDocument(string(req.Document))`（`json.Unmarshal`→float64），而 `ApprovedOperationsJSON` 的 op 来自 `[]creationCanvasOp`（`X/Y *float64`、`Position map[string]any`，也 float64）。两边都由 encoding/json 解出，类型一致。但 `creationAddedNode` 构造的数值是 `float64` 字面量，与 `before/after` 解码一致；若客户端数字写成整数（`340`）→ float64(340)，仍 DeepEqual。基本一致，但 `json.Number` 参与时（`canvas_raw.go` 的 `UseNumber` 仅用于 Raw 校验，不用于这里）会不同——需确认 `DomainObjectsRaw` 后的消费路径。
- ⚠️ 这套 diff 是 Canvas 2.0 明确取代的（字段级 LWW，不再文档级 diff / 审批白名单）。🛠️ 不可作为绿地实现迁移。

## 3. 连接（谁用它 / 它用什么）

- 上游：`application_legacy_3.go:256-284` `validateCreationCanvasDiff`（`commitCreationCanvas` 调）；`validation_api.go:31-45` `ValidateCanvasDiff` 导出包装。
- 下游：`creationObjects`、`creationAddedNode`、`mergeCreationMaps`（`legacy_3.go`）、`validateCreationResultMetadata`（`legacy_4.go`）、`RunTx`（`AssetsForUserIDs`/`ResourceForUser`/`TaskForUser` 经结果回写）。
- 跨域边：`creationplatform → canvas`（文档结构/节点/边语义 + 能力默认值）；`→ task/assets`（结果回写）。绿地：全部退役；Canvas 2.0 的字段级 LWW/结构 CAS/outputs 指针 CAS 取代。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用（仅作 Canvas 2.0 对照）：① 未批准不能改（写权限来源）；② 不删节点/不改旧连线（结构变更保守）；③ 结果回写必须可溯源；④ 手工编辑冲突要重新确认（乐观检测）。
- 反例（为何不可持续）：整份文档 diff + 全量 `DeepEqual` 对每个写操作做 O(文档大小) 比对、字段白名单硬编码在 switch 里；任何新节点字段/连线字段都要改 CP；`ApprovedCanvasJSON` 基线却只记 update 字段旧值；把 canvas 的写核语义放进将被删除的包，导致 `canvas/application/document_raw.go` 反向依赖 CP。
- 与圣经冲突：PR13 `docs/greenfield/05` §二 Slice 3 已锁定“**三面同级**：user/program/agent 通过同一 `Write.Apply` 落同一条 `Command=op`，不再有文档级差分与 planner；字段级 LWW；`revision_mismatch` 仅限 `creates`/`deletes` 等结构操作”。→ 本文件 165 行的 diff 白名单是 🛠️ 已改判退役，不做“回流 canvas”。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除/退役**。Canvas 2.0：`canvas` 域的 `Write.Apply`（`Command=op`，字段级 LWW，结构/引用 CAS，`outputs` 指针 CAS，未授权/已删 404 墓碑）；`outputs` 写回由服务端/agent 按声明表完成；任务/资源归属经 `task`/`assets` 端口。
- 保留为测试思想：并发写不同字段都成功（LWW）；并发 `creates/deletes` 仅一个成功；agent 默认不能改结构字段；未声明字段写入被拒；`outputs` 指针 CAS。
- 最小测试（canvas 侧）：未批准来源不再有“批准”概念（用 scope/授权替代）；写未声明字段 → 拒；写 `x/y` 需声明可写；result 指针只能指向本人真实资源。

## 6. 证据

- `backend/internal/creationplatform/application/canvas_diff.go:13-62` — 顶层字段约束、对象读取、op 索引。
- `backend/internal/creationplatform/application/canvas_diff.go:63-125` — 既有节点/手工编辑/结果回写分支。
- `backend/internal/creationplatform/application/canvas_diff.go:126-167` — 新增节点/连线规则。
- `backend/internal/creationplatform/application/application_legacy_3.go:256-284` — diff 入口。
- 圣经：`PR13 docs/greenfield/05-gen2-impact-and-legacy-distillation.md` §二 Slice 3（三面同级/字段级 LWW/结构 CAS 取代文档级 diff）。
