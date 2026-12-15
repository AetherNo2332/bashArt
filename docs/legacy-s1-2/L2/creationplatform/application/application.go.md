# `application/application.go`

> 域：creationplatform · 角色：CreationRun 应用外壳（依赖、请求类型、JSON 校验入口、密钥保护） · 迁移判断：明确退役 · 代码量：约 204 行

## 1. 角色（承担什么）

`Application` 是 CreationRun（创作会话）用例的聚合根外壳：持有 `RunStore/TaskPreparer/SecretProtector/RunPolicy/CanvasAccess/Locker/References/Wake`，定义 `CreationRequest`/`CreationCanvasOp`（HTTP 兼容的 JSON 外观），提供解码、任务准备、密钥保护、参考 hydrate 与错误哨兵。它是旧壳 5184 行里 CreationRun 部分的入口对象（另有 `GenerationRuntime`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 6 个错误哨兵：`ErrApplicationUnavailable/ErrRunNotFound/ErrCreationConflict/ErrInsufficientCredits/ErrActiveTaskLimit/ErrLogicalModelUnavailable`（`:17-22`）。
- ✅ `Application` 字段：`store RunStore`、`prepare TaskPreparer`、`secrets SecretProtector`、`policy RunPolicy`、`canvas CanvasAccess`、`locker sync.Locker`、`references *ReferenceService`、`wake func()`（`:24-33`）。
- ✅ `NewApplication` 用 `missing(any)`（reflect 判 nil 指针/接口/map/slice/func/chan）检查 Store/Prepare/Secrets/Policy/Canvas/Locker/References；任一缺失 → `ErrApplicationUnavailable`；**不检查 Wake**（`:35-54`）。`ready()` 再次做同样检查（`:56-61`）。
- ✅ `CreationRequest` 是 HTTP 外观：`CreationGuard{ExecutionEpoch, Owner}`、`ClientKey`（≤120）、`CanvasID`、`Revision`、`ExpectedEpoch`、`State`（opaque JSON）、`Status`、`ProposalVersion`、`Proposal`、`Ops []CreationCanvasOp`、`ItemKey`、`Request TaskRequest`、`SubmissionIDs`、`SubmissionID`、`ExpectedSnapshotHash`、`Document`（`:63-81`）；`CreationCanvasOp` 含 `Type/ID/NodeType/Title/Position/X/Y/Width/Height/Metadata/Patch/From/To/FromHandle/ToHandle/IDs`（`:83-100`）。
- ✅ `decodeCreationRequest`（`:102-111`）：把 HTTP 外观 `json.Marshal`（此时 `TraceID`/`RequestID` 是 `json:"-"` 会丢）→ 解到内部 `creationRequest`（`Input` 变为 `map[string]any`），再把 `req.Request.TraceID/RequestID` 补回。**两次编码**保证 map 形态统一。
- ✅ `prepareTask`（`:123-139`）：`wire := request.TaskRequest`；`wire.Input = json.Marshal(request.Input)`；调 `s.prepare.PrepareCreationTask(userID, wire, nil, "")`；`value.Task == nil` → `ErrApplicationUnavailable`；把 `PreparedTask` 写回出参。**这里不传 admission、也不传 canvasID**（`Control` 不会建）。
- ✅ `protectTaskSecrets(input)`（`:141-162`）：`json.Marshal` → `secrets.ProtectTaskSecretsRaw` → 再 `json.Unmarshal` 回 map 并**清空原 map 再填回**（保证调用方持有的 map 被更新为脱敏后的内容）。
- ✅ `hydrateTaskMediaReferences`（`:164-170`）：`references.HydrateTaskMediaReferences`；若返回 CP `Error`，转 `kernel.BadAuthRequest(value.Message)`（400）；否则 `creationError`。
- ✅ `taskIntent = TaskRequest + Input map[string]any`（`:172-175`）。
- ✅ `isUnsupportedCreationRouteRequest`（`:177-183`）：`RouteKind == "workflow"` → 拒绝；否则 `unsupportedInput(config, input)`：`config.channelId` 为空且 `workflowtools.IsRunningHubInterface(config.interfaceType)`，或 `text.IsReplayRequest(input)` → 拒绝（智能创作不支持 RunningHub 工作流/文本回放/本机渠道）。→ `validateCreationTaskIntent` 调用（`task_intent_validation.go:13-15`）。
- ✅ `canvasDocument`（`:190-198`）：`store.CanvasDocument(userID,id)` 并解 JSON 成 map。
- ✅ `CreationConflict`（`&kernel.AppError{Status:409,Code:409}`）、`CreationError`、`CreationHash` 作为包级变量导出（`:200-204`），供 canvas 域反向调用（`canvas/application/storyboard.go:94,101` 等）。
- ⚠️ `sync.Locker`：多实例下进程内锁失效；`ready()` 用反射检查依赖，属旧式依赖袋；`Missing Wake` 不校验导致 `wake` 可能为 nil。
- ⚠️ 该文件 import `kernel/model/provider/text/task/tools/workflow`，是 CP 应用层把 task/provider/tools 拖进来的入口。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/creation_store.go:64-68`（`cp.NewApplication`）；`cmd/server/creation_http.go:11-...`（11 个 HTTP 端口方法都调 `Host.CreationApplication`）；`service/aliases_types.go:186-192`（7 个类型别名转发 `CreationCanvasOp/CreationDetail/CreationGuard/CreationQuote/CreationRequest/CreationRunOutput/CreationSubmissionOutput`）；`canvas/application/storyboard.go` 等用 `cpapp.CreationConflict/CreationError/CreationHash`。
- 下游：`application_contract.go`（接口）、`task/application`（经 `TaskPreparer` 适配器）、`secret`（`Host` 实现 `ProtectTaskSecretsRaw`）、`references.go`、`canvas/commands`（经 store）、`kernel`（错误）、`tools/workflow`、`provider/text`。
- 跨域边：`creationplatform/application → task`（Prepare）、`→ canvas`（store/commands + 故事板错误）、`→ provider/text`、`→ tools/workflow`；`canvas → creationplatform/application`（错误/哈希/故事板），**双向**。绿地：无 CreationRun → 该文件无对等落点；JSON 输入守卫/脱敏/预览可作为 `canvas`/`task` 各自职责。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：`Application` 是 god object 的根：8 个依赖里跨 5 个域；`sync.Locker` 把并发一致性放进程内；`missing()` 反射依赖检查是旧 `Host` 依赖袋的遗迹（G4 禁后置注入/依赖袋）。
- 反例：`CreationRequest` 把 HTTP JSON 外观直接塞进应用层（含 `Proposal`/`State`/`Document` 的 opaque `json.RawMessage`），应用层再 `Marshal→Unmarshal` 转换；绿地让 surface 做 DTO、域只持强类型。
- 可复用：`validateCreationJSON`（1MB + 密钥/内嵌 data:/签名 URL 扫描）保护“创作文档不能带凭据/临时 URL”的思路；`protectTaskSecrets` 在落库前脱敏；`isUnsupportedCreationRouteRequest` 把 RunningHub/文本回放挡在智能创作之外；hydrate 的 CP error → 400 映射。
- 注意：`CreationError` 把 `ErrInsufficientCredits/ErrActiveTaskLimit` 映射成 **400 `BadAuthRequest`**（`application_legacy_1.go:62-79`），把配额不足当参数错；绿地应保留“积分不足/并发上限”的 403/429 语义（新仓 billing/identity 有对应错误）。

## 5. 绿地重写落点（What if rewriting）

- 落点：**整体退役**——`PR13 docs/README.md §三` 明确新仓不建 `/api/creation-runs`，CreationRun 由 **Canvas 2.0 + Agent SDK 2.0 + modules/critique** 取代；本文件不迁任何包。`canvas` 若保留“创作会话/提案审批”的语义，应交 Agent SDK 的 run/approval 或 Canvas 2.0 的写核/快照，而不是新 CP。
- 保留其“守卫”价值的条目（交 `canvas`/`task` 复核）：① 创作 JSON ≤1MB 且拒绝 `apiKey/secretKey/authorization/cookie/headers/baseUrl/token/accessToken/refresh_token` 非空值、拒绝 `data:` 与 `X-Amz-Signature=`/`X-Tos-Signature=` 字符串（`application_legacy_1.go:101-140`）；② 落库前 `ProtectTaskSecretsRaw`（`task` 的 `Prepare`/提交面已有类似 `protect secrets`，圣经 §2.1 步骤 4）；③ 拒绝工作流/文本回放/非受管模型。
- 最小测试：超 1MB 或含密钥/`data:` 的文档被拒；脱敏后原 map 被替换；`RunningHub` 无 channel 被拒；无 `Control` 的提交不再可能（TSK-01 构造期校验）。

## 6. 证据

- `backend/internal/creationplatform/application/application.go:17-61` — 哨兵、字段、依赖检查。
- `backend/internal/creationplatform/application/application.go:63-111` — HTTP 外观与二次编解码。
- `backend/internal/creationplatform/application/application.go:123-198` — 准备/脱敏/hydrate/不支持路由判定。
- `backend/internal/creationplatform/application/application.go:200-204` — 导出哨兵与哈希（canvas 反向调用）。
- `backend/internal/creationplatform/application/application_legacy_1.go:101-140` — JSON 校验。
- 圣经：`PR13 docs/README.md §三`（CreationRun 退役）；`PR13 docs/distilled/04-drama-workbench-ark-retired.md §3.3`。
