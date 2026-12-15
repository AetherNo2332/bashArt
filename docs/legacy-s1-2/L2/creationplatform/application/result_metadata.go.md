# `application/result_metadata.go`

> 域：creationplatform · 角色：结果回写字段白名单与归属校验（提交项↔任务↔资源↔资产） · 迁移判断：明确退役 · 代码量：约 80 行

## 1. 角色（承担什么）

`validateCreationResultMetadata` 的字段级校验：绑定提交项、要求任务成功、结果含该资源、资源 ready 后，只允许节点 metadata 中特定的 8 个 key 被改为“来自真实结果”的值；其余 key 一律拒。`validateCreationResultBinding` 负责“任务属于当前 run 的当前节点”；`validateCreationResultFields`/`validateCreationResultField` 负责逐字段白名单。

## 2. 业务逻辑（可验证的事实）

- ✅ `validateCreationResultBinding(repo, userID, runID, nodeID, taskID)`（`:10-31`）：遍历 `CreationSubmissions(userID, runID)`；某个提交项 `TaskID != nil && *TaskID == taskID` 且 `request.Input["nodeId"] == nodeID` 才算找到；否则 409 “任务不属于当前创作节点”。
- ✅ `validateCreationResultFields(repo, userID, taskID, storageKey, resource, result, before, after)`（`:32-48`）：
  - `before` 的每个 key 必须在 `after` 中存在，否则 409 “结果回写不能移除已有字段”；
  - 对 `after` 中与 `before` 不相等的每个 key，调 `validateCreationResultField`。
- ✅ `validateCreationResultField`（`:49-80`）允许被改动的 key：
  - `taskId` / `generationTaskId`：值必须 `== taskID`（否则 409 “任务引用不匹配”）；
  - `status`：值必须 `== "success"`（否则 “结果状态不匹配”）；
  - `assetId`：`AssetsForUserIDs(userID, []string{value})` 必须恰好返回 1 条，且 `assets.DocumentReferences(item.PayloadJSON, map[string]struct{}{resource.ID:{}})` 为真（资源 ID 出现在该资产文档引用里），否则 “素材记录不属于任务结果资源”；
  - `content`/`storageKey`/`naturalWidth`/`naturalHeight`/`durationMs`/`bytes`/`mimeType`：先与派生 `resourceValue` 精确比较（`content = "/api/resources/"+id+"/file"`、`storageKey`、`naturalWidth=float64(Width)`、`naturalHeight=float64(Height)`、`durationMs=float64(DurationMs)`、`bytes=float64(Size)`、`mimeType`），相等通过；否则要求该值出现在 `task.Result` JSON 中对应 key 集合里（`content→url,imageUrl,videoUrl,content`；`storageKey→storageKey`；`naturalWidth→width,naturalWidth`；`naturalHeight→height,naturalHeight`；`durationMs→durationMs`；`bytes→bytes,size`；`mimeType→mimeType`），否则 409 “回写资源字段不属于真实任务结果”；
  - 其他任何 key → 409 “结果回写试图修改手工字段”。
- ⚠️ 这相当于“节点 metadata 回写只能改：任务引用、状态、资产引用、资源字段；值必须是服务端派生或结果里出现过的”。但 `assetId` 校验用的是 `assets.DocumentReferences`（检查 asset payload 是否引用 resource），说明结果写入还会关联一个“素材记录”（`Asset`），链路是 task result → resource → asset → node metadata。
- ⚠️ `assetId` 只要求 `len(items)==1` 且 payload 引用该 resource；**不校验该 asset 属于当前 user**（`AssetsForUserIDs(userID, ...)` 是按 user 查的，因此等价于归属校验，OK）。
- ⚠️ `content` 允许结果是 `url`/`imageUrl`/`videoUrl` 等，但 resource 的访问地址应为授权接口（`contract.go:218`），这里把 `/api/resources/<id>/file` 作为 content 派生值；若结果 JSON 含旧 URL，则直接作为 content 写入 metadata → 可能把临时 URL 写进画布（虽然 `validateCreationJSON` 会拒 `data:` 与签名 URL，普通 CDN URL 不拒）。❓ 安全/脱敏确认。

## 3. 连接（谁用它 / 它用什么）

- 上游：`canvas_diff.go:103-105`（节点“仅 metadata 变化”分支）→ `application_legacy_4.go:10-44` → 本文件；`validation_api.go:46-55`。
- 下游：`RunTx`（`CreationSubmissions`、`TaskForUser`、`ResourceForUser`、`AssetsForUserIDs`）；`assets.DocumentReferences`；`reflect`/`json`。
- 跨域边：`creationplatform → task`（成功任务/结果）、`→ assets`（资源/资产引用）。绿地：CreationRun 退役；结果写回归 Canvas 2.0 `outputs`/任务结果契约；可溯源校验在 `task`/`assets` 读面。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用原则：“回写的任务/资源/资产必须来自本 run 的该节点、成功任务、结果中出现、属主正确且就绪”；只允许白名单字段、不允许删字段；值必须服务端派生或结果中出现。
- 反例：字段映射是硬编码 switch；每加一种资源元数据就要改 CP；`assetId`/`content`/`storageKey` 等字段同时存在但语义重叠（`content` 允许旧 URL）；`result` JSON 形状靠 `creationResultContains` 猜；`nodeID` 提取口径与 `submission_scope.go` 不一致。
- 反例：校验需要 `RunTx`（仓储事务对象）作为参数，导致纯规则无法单测，只能连着 DB 测。
- 与圣经：CPF-02/03 → 随 CreationRun 退役；但“写回可溯源”是 `modules/critique`/Canvas 2.0 outputs 的验收点，不要因为删文件而丢掉该安全性质。

## 5. 绿地重写落点（What if rewriting）

- 落点：**退役**（不迁 `canvas/creationrun`）。语义去向：AI 评图/结果写回 → `modules/critique`（报告指纹与归属、真实任务结果）；节点 outputs → Canvas 2.0 `outputs` 指针 CAS；任务结果/资源 → `task`/`assets` 契约。
- 保留（验收用例）：用非当前 run 的提交项/节点 → 拒；未成功任务 → 拒；结果不含该资源 → 拒；资源未就绪/非 owner → 拒；修改白名单外字段/删除字段 → 拒；合法回写 → 通过。
- 最小测试：`task.status != succeeded` 拒；`assetId` 引用的 asset 不引用该 resource → 拒；`status != "success"` 拒；`bytes` 与结果/派生不符 → 拒。

## 6. 证据

- `backend/internal/creationplatform/application/result_metadata.go:10-31` — 提交项/节点绑定。
- `backend/internal/creationplatform/application/result_metadata.go:32-48` — 不允许移除字段、逐字段变更校验。
- `backend/internal/creationplatform/application/result_metadata.go:49-80` — 字段白名单、派生值与结果 key 匹配。
- `backend/internal/creationplatform/application/application_legacy_4.go:10-44` — 任务成功/结果含 storageKey/资源就绪。
- `backend/internal/creationplatform/application/canvas_diff.go:97-106` — 调用上下文。
