# `application/task_intent_validation.go`

> 域：creationplatform · 角色：智能创作任务意图校验（受管模型/类型-模式一致/单产物/参考图一致/解析规格一致） · 迁移判断：收敛合并 · 代码量：约 72 行

## 1. 角色（承担什么）

CreationRun 提交项的“输入合法性”入口：只允许后端受管模型（逻辑模型或系统渠道）、拒绝 RunningHub/文本回放、白名单裁剪 config、校验任务类型与 `mode/prompt` 一致、媒体任务禁 `agentRequests`、`count` 必须为 1、禁 mask；并把 `referenceImages` 与画布节点逐一比对；最后校验“解析出的规格”与请求一致。

## 2. 业务逻辑（可验证的事实）

- ✅ `validateCreationTaskIntent(req)`（`:8-24`）：
  - `req.LogicalModelID == "" && config["channelId"] trim == ""` → 400 “智能创作目前仅支持后端受管模型，请在原入口使用其他渠道”；
  - `isUnsupportedCreationRouteRequest(req)` → 400 “智能创作不支持本机、工作流或文本回放任务”（`application.go:177-188`：`RouteKind=="workflow"`，或无 channel 的 RunningHub interface，或 `text.IsReplayRequest`）；
  - **`safeConfig = creationSafeConfig(config)`**（白名单 16 键，`application_legacy_1.go:225-233`），把 `req.Input["config"]` 替换为 safeConfig——**丢弃前端 sentinel 凭据/未知字段**；注释：“System selectors are the only authority; discard frontend sentinel credentials”（`:16`）；
  - `validateCreationJSON(req)`（1MB+密钥扫描，`application_legacy_1.go:101-140`）；
  - 返回 `validateCreationTaskShape(req, safeConfig)`。
- ✅ `validateCreationTaskShape(req, config)`（`:25-43`）：
  - `req.Type` 只允 `text/canvas_text/canvas_image/canvas_video`；→ `expectedMode` 映射 `{text→text, canvas_text→text, canvas_image→image, canvas_video→video}`（`:26-29`）；
  - `stringValue(req.Input["mode"]) == expectedMode` 且 `TrimSpace(stringValue(req.Input["prompt"])) == TrimSpace(req.Prompt)`，否则 400 “任务类型、模式和实际提示词必须一致”（`:30-32`）；
  - `expectedMode != "text"` 且 `req.Input["agentRequests"] != nil` → 400 “媒体任务不允许携带独立模型协议请求”（`:33-35`）；
  - `config["count"]` 非空且 != `"1"` → 400 “每个获批执行项只能生成一个产物”（`:36-38`）；
  - `req.Input["mask"] != nil` → 400 “本期智能创作暂不支持蒙版任务”（`:39-41`）。
- ✅ `validateCreationImageReferences(userID, req)`（`:44-64`）：读 `req.ProjectID` 的 `CanvasDocument` → `nodes`；对 `req.Input["referenceImages"]` 的每一项：`ref` 的 `id` 对应节点必须存在、`node["type"]=="image"`、`metadata["status"]=="success"`、`ref["storageKey"]==metadata["storageKey"]`，否则 409 “参考素材已变化或尚未就绪”。→ 参考图必须是该画布已成功的 image 节点且内容键一致（防客户端替换）。
- ✅ `validateResolvedCreationSpec(config, resolved)`（`:65-72`）：对 `size, videoSeconds, vquality, quality, count`：`requested` 非空时与 `resolved[key]` 必须 `EqualFold`；否则 409 “模型解析后的生成规格与请求不同，请调整方案后重新报价”。→ 防“请求 A 规格、实际按 B 规格计价/生成”。
- ❓ `expectedMode` 与 `capability` 的映射决定了 `TaskType`（`canvas_*`）；注意 `text` 允许 `req.Type=="text"`（非 canvas 前缀），但 `TaskType(CapabilityText)` 生成 `canvas_text`，`prepareCreationTask` 里 `taskReq.Type` 直接用 `TaskType(req.Capability)`（`generation_runtime_rules.go:58-59`）→ 两条路径对文本任务类型命名可能不同（`text` vs `canvas_text`）。绿地 TSK-03 统一。
- ⚠️ `config["count"]` 只与 `"1"` 字符串比较；若为数字 1（JSON number），`stringValue` 会变 `"1"`（`fmt.Sprint`）→ 通过；`1.0` 会 `"1"`? `json.Unmarshal` into `map[string]any` gives float64(1) → `fmt.Sprint` = "1" → pass; 但 `1.5` → "1.5" → fail。细节依赖 JSON 类型。
- ⚠️ “后端受管模型”的判定用 `LogicalModelID != "" || config.channelId != ""`，但 `config.channelId` 来自 `safeConfig` 前的原始 config（`:10` 在 `:17` 之前）——即未 patch 的 channelId 也可通过；随后 `safeConfig` 保留 channelId，没问题。但 `safeConfig` 未保留 `logicalModelId`（它在 `req.LogicalModelID` 顶层，不在 config），OK。

## 3. 连接（谁用它 / 它用什么）

- 上游：`application_legacy_1.go:235-273` `prepareCreationTask`（CreationRun 准备/重算报价/执行前，4 处）；`legacy_2.go` 经 `prepareCreationTask` 间接。
- 下游：`application.go`（`isUnsupportedCreationRouteRequest`/`creationSafeConfig`/`validateCreationJSON`）、`canvasDocument`、`creationObjects`、`creationConflict`、`canvas`（`CanvasDocument`）、`RunTx`。
- 跨域边：`creationplatform → task`（受管模型/类型/单产物语义 → `task` intake/`generation`）、`→ canvas`（参考图节点一致性）。绿地：`task/intake.ValidateSubmission`（principal/键/consumer）→ preflight（`generation` 能力/规格 → `logicalmodel` 路由 → `billing` 报价）；`safeConfig` 白名单/JSON 扫描应交 `canvas`/`task` 输入净化（❓ 是否已覆盖）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用（安全/一致性精度）：① 只允许受管模型，拒绝 RunningHub/文本回放/自定义渠道；② 前端 config 白名单裁剪（只保留 system selector 字段）；③ 任务类型↔mode↔prompt 三者一致；④ 单执行项只产一个产物；⑤ 参考图必须对应画布已成功节点且 storageKey 一致；⑥ 解析规格必须与请求一致；⑦ 禁 mask（本期）。
- 反例：这些校验是 CreationRun 特有的（“获批执行项”/“画布节点”），但其中“输入净化/模型来源/单产物/规格一致”是 task 预检的通用不变量；绿地应上移/拆到 `task/intake` + `generation/submission`，不要留在 canvas 会话层。
- 反例：`validateCreationImageReferences` 从画布文档读节点状态来校验参考（CP→canvas 读），并把“参考图是否被篡改”的判断放在会话层；绿地参考归属/就绪由 `assets`/`generation` 校验，画布节点与资产的关系由 canvas 投影。
- ❓ `validateApprovedCreationSpec`（`submission_scope.go`）与 `validateResolvedCreationSpec`（本文件）重复校验 `size/videoSeconds/vquality/quality`：一个比批准方案，一个比解析结果；两处缺 `count`（前者），后者含 `count`。绿地合并到一次预检。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/task/intake`（`SubmitForPrincipal` 内的 `ValidateSubmission` + `Preflight`）与 `capability/generation/submission`（能力/规格校验）、`capability/task/retry`、`capability/task/view`；CreationRun 层退役。
- 保留：以上 7 条安全/一致性规则（作为 task 预检/输入净化的回归用例）；`count=1` 的单产物约束（workbench 的 `count` 限制在 `modules/workbench` 的 batch：一次一个任务；`catalog`/参数白名单在校验）。
- 改变：不再以 “ApprovedProposal/执行项” 为校验上下文；`task` 的 `Intent` 无 `count`/`agentRequests` 字段（新仓的结构化 `Parameters` + `Options` 白名单在 `generation`/`workbench` 校验）；不允许的字段在 `api` 层就不存在（而不是 400 字符串）。
- 最小测试：未知模型/缺失 profile fail-closed；请求规格≠解析规格 → 拒；`count=2` → 拒；媒体带 agentRequests/mask → 拒；参考图非 image/未成功/storageKey 不一致 → 拒；前端凭据字段被丢弃不进库。

## 6. 证据

- `backend/internal/creationplatform/application/task_intent_validation.go:8-24` — 受管模型、拒绝工作流/回放、safeConfig。
- `backend/internal/creationplatform/application/task_intent_validation.go:25-43` — 类型/模式/prompt/单产物/agentRequests/mask。
- `backend/internal/creationplatform/application/task_intent_validation.go:44-72` — 参考图与画布一致、解析规格一致。
- `backend/internal/creationplatform/application/application_legacy_1.go:225-233` — safeConfig 白名单。
- `backend/internal/creationplatform/application/application_legacy_1.go:177-188` — 不支持路由判定。
