# `application/application_legacy_4.go`

> 域：creationplatform · 角色：结果回写（节点 metadata）校验的入口与递归查找 · 迁移判断：明确退役 · 代码量：约 67 行

## 1. 角色（承担什么）

CreationRun 画布提交里，允许“由生成结果回写节点 metadata”的例外：`validateCreationResultMetadata` 校验回写是否来自真实成功任务与该任务生成的真实资源，且字段值只来自结果；`creationResultContains` 是递归深比较查找。被 `canvas_diff.go:103`（`validateExistingNode` 的“仅 metadata 变化”分支）调用。

## 2. 业务逻辑（可验证的事实）

- ✅ `validateCreationResultMetadata(repo, userID, runID, nodeID, before, after)`（`:10-44`）：
  - `taskID` 取 `after["taskId"]`，否则 `after["generationTaskId"]`；空 → 409 “结果回写缺少真实任务”；
  - `validateCreationResultBinding`（`result_metadata.go:10-31`）：扫描该 run 的 `CreationSubmissions`，要求存在 `TaskID != nil && *TaskID == taskID` 且 `Request.Input["nodeId"] == nodeID` 的提交项；否则 409 “任务不属于当前创作节点”；
  - `TaskForUser(userID, taskID)`（归属）；`task.Status != succeeded` → 409 “生成任务尚未成功”；
  - 解 `task.ResultJSON`；`storageKey` 必须 `strings.HasPrefix(..., "resource:")` 且 `creationResultContains(result, ["storageKey"], storageKey)` 为真（结果 JSON 里确有该 storageKey）；否则 409 “回写素材不是任务生成资源”；
  - `ResourceForUser(userID, trimPrefix(storageKey))`；`status != ready` → 409 “任务资源尚未就绪”；
  - 最后 `validateCreationResultFields`（`result_metadata.go:32-80`）逐字段校验（见该文件 L2）。
- ✅ `creationResultContains(value, keys, want)`（`:46-67`）：递归遍历 `map[string]any`/`[]any`；命中任一 key 且 `reflect.DeepEqual(child, want)` → true。**只做深比较，不限制深度/规模**（结果 JSON 可能很大，但受任务结果大小约束）。
- 注意顺序：binding 校验（提交项↔节点）→ 任务归属/状态 → 结果含 storageKey → 资源归属/就绪 → 字段白名单。任何一步失败都 409。
- ⚠️ `validateCreationResultBinding` 只看 `request.Input["nodeId"]`，而 `submission_scope.go:29-33` 取 nodeID 时兼容 `metadata.nodeId`；两处口径不一致：若提交项只写了 `metadata.nodeId`，`validateCreationSubmissionScope` 能过，但回写绑定校验会找不到 → 409。❓ 需统一 nodeID 提取。

## 3. 连接（谁用它 / 它用什么）

- 上游：`canvas_diff.go:103-105`（`validateExistingNode` 在“除 metadata 外都与预期一致”时调用）；`validation_api.go:46-55`（导出 `ValidateResultMetadata` 包装）；`application_legacy_3.go` 的 `commitCreationCanvas` 链。
- 下游：`RunTx`（`CreationSubmissions`、`TaskForUser`、`ResourceForUser`、`AssetsForUserIDs`）、`model`、`assets.DocumentReferences`（经 `result_metadata.go:64`）、`json`/`reflect`。
- 跨域边：`creationplatform → task`（成功任务/结果）、`→ assets`（资源/资产文档引用）。绿地：CreationRun 退役；AI 评图/结果回写归 `modules/critique`/Canvas 2.0 outputs/Agent SDK；任务结果与资源归属校验可在 `task`/`canvas` 写核复用其“真实来源”原则。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用（安全原则）：**回写的任务必须是当前 run 的提交项、当前节点的任务；必须 succeeded；回写的资源必须在任务结果里出现、属于该用户且 ready**——防止伪造“生成结果”写入画布或引用他人/非结果资源。这条原则在任何“结果回写”能力里都该保留。
- 反例：用 `reflect.DeepEqual` 对任意 JSON 深比较；字段白名单与结果 key 映射写死在 `result_metadata.go:49-79`；nodeID 提取口径与 `submission_scope` 不一致；错误全部 409，不区分“任务不存在/未成功/资源未就绪”。
- 反例：这套校验之所以存在，是因为画布写与任务完成是两条链（提交/执行/用户同步画布），必须事后证明“写回的内容来自真实任务”；Canvas 2.0 用 `outputs` 指针 + `task`/`assets` 的正式结果契约可以消除这种事后猜 JSON 的校验。
- 语境：它属于 CPF-02/CPF-03（画布文档寄存 CP、CreationRun 混居）的派生规则，随 CreationRun 退役；但“写回必须可溯源自真实任务”应作为 `modules/critique`/Canvas 2.0 output 写核的验收点。

## 5. 绿地重写落点（What if rewriting）

- 落点：**退役**（不迁 `canvas/creationrun`）；对应产品面：AI 评图 → `modules/critique`（评图报告指纹与归属）；节点结果回写 → Canvas 2.0 的 `outputs`/字段写入（经 `Write.Apply` 由服务端/agent 写入，不经用户提交整份文档）；任务结果 → `task`/`assets` 的结果契约。
- 保留为验收原则：写回的（task, resource, asset）必须可溯源到当前 owner 的真实成功任务；资源归属/就绪校验在 `assets`/`task` 端口；不再用 `reflect.DeepEqual` 猜 JSON 形状。
- 最小测试（新流程）：用别的任务/别人的资源写回 → 拒；未成功任务 → 拒；结果不含该资源 → 拒；资源未就绪 → 拒；合法资源 → 通过。

## 6. 证据

- `backend/internal/creationplatform/application/application_legacy_4.go:10-44` — 回写入口的 5 步校验。
- `backend/internal/creationplatform/application/application_legacy_4.go:46-67` — 递归深比较。
- `backend/internal/creationplatform/application/result_metadata.go:10-80` — binding/字段白名单。
- `backend/internal/creationplatform/application/canvas_diff.go:97-106` — 唯一调用点（节点仅 metadata 变化）。
- `backend/internal/creationplatform/application/submission_scope.go:27-33` — nodeID 提取口径差异。
