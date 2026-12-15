# `application/workbench.go`

> 域：creationplatform · 角色：工作台任务创建/列表（经 CP 解析、批次幂等、ecommerce 归属门槛） · 迁移判断：改判修订 · 代码量：约 122 行

## 1. 角色（承担什么）

`GenerationRuntime` 的工作台用例：`CreateWorkbenchTask` 接收 `workbench.TaskInput`，做电商项目归属/功能位/类型校验 → 调 `workbench.ResolveTask` 解析工具/预设 → 生成 `GenerationRequest` 并转成 `TaskRequest` → 用批次/请求幂等键构造 `ResolvedSubmission` → `SubmitResolved`；`WorkbenchTasks` 列任务。它是 decommission 判定“workbench 平台请求适配归 workbench、B 类缺口 TSK-03/GEN-01/03”的旧实现。

## 2. 业务逻辑（可验证的事实）

- ✅ `CreateWorkbenchTask(userID, req workbench.TaskInput, traceID, requestID)`（`:14-48`）：
  - `ready()`；`projectID := trim(req.EcommerceProjectID)`；非空 → `RequireOwnedEcommerceProject(userID, projectID)`（电商项目归属；🛠️ **ecommerce 已彻底退役**，圣经 `distilled/04 §3.1`，此门槛/字段不再建）；
  - `RequireTaskGenerationFeaturesRaw(userID, projectID, "canvas_"+req.Kind, "", req.Kind, nil)`（功能位；taskType 用 `"canvas_"+kind`，即 TSK-03 的命名规则在 CP 之外再次手写）；
  - `req.Kind` 只允许 `workbench.KindImage` / `KindVideo`，否则 400 “工作台类型无效”；
  - `resolved := workbench.ResolveWorkbenchTask(userID, req)`；`taskReq := workbenchTaskRequest(...)`；
  - `submission := ResolvedSubmission{UserID, Request: taskReq, Business: {Application:"ecommerce", ProjectID: projectID, ObjectType:"workbench_"+kind, ObjectID: toolID}}`（`:38`）；
  - **批次幂等键**（`:39-45`）：若 `req.Batch != nil && workbench.ValidTaskBatch(batch.ID, batch.Index, batch.Count)`（`8..64` 位 `[A-Za-z0-9_-]`、`1<=count<=20`、`0<=index<count`）→ `operation = fmt.Sprintf("%s:%d", batch.ID, batch.Index)`；`submission.Key = "workbench:"+operation`；`Business.ProjectID = batch.ID`；`Business.OperationID = operation`；
    - 否则若 `req.IdempotencyKey` 非空 → `Key = "workbench:req:"+key`；`OperationID = key`；
    - 无效批次（如非法格式）**不报错**，而是落到请求幂等/自动键分支（`:40`）——❓ 非法批次应直接拒还是回退，旧行为是回退。
  - `task, _, err := s.SubmitResolved(submission)`；返回 task。
  - 注意：批次 `OperationID` 用 `batchID:index`、`ProjectID` 覆盖为 `batch.ID`（不是 ecommerce 项目），Business 的 ProjectRef 变成批次 ID；`ObjectType="workbench_"+kind`、`ObjectID=toolID`。
- ✅ `WorkbenchTasks(userID, kind, activeOnly, limit)`（`:50-58`）：`ready()`；kind 仅 image/video；`workbench.WorkbenchTasks(userID, kind, activeOnly, limit)` → `WorkbenchTasks` 端口 → `owner.TasksWithOptions(userID, TaskListOptions{Limit, ActiveOnly, WorkbenchKind: kind})`（`workbench_adapter.go:76-85`）。
- ✅ `workbenchTaskRequest(s, userID, projectID, req, resolved, traceID, requestID)`（`:60-87`）：
  - `platformReq := workbenchPlatformRequest(projectID, req, resolved)`；
  - `platformReq.TraceID = traceID` → `s.PlatformTaskRequestRaw(userID, marshalRaw(platformReq))`（复用 `GenerationRequest→TaskRequest` 映射：参数白名单/文本/参考物化/视频操作）；
  - 解 `taskReq.Input` map → `workbench.ApplyMetadataAndSlots(input, projectID, req, resolved)`（写工具/预设/槽位 metadata）→ 回 marshal；
  - `taskReq.ProjectID = projectID`；`RequestID`；`RouteKind = "logical_model"`（若 `platformReq.Model.LogicalModelID == ""` 则 `"system_channel"`，`:78-81`）；
  - `WorkbenchKind = req.Kind`；`if taskReq.Model == ""` → `resolved.Model`（`:83-85`）。
- ✅ `workbenchPlatformRequest(projectID, req, resolved)`（`:89-122`）：
  - `resolved == nil` → 400 “工作台任务解析失败”；
  - `params := workbench.PlatformParameters(req.Kind, resolved.Parameters)`（平台参数白名单/改名）；
  - `refs` 逐个复制 `cp.ReferenceResource{ResourceID,Kind,Role}`；
  - 选择：`LogicalModelID = trim(resolved.LogicalModelID)`；空则必须 `ChannelID` + `Model` 都非空，否则 400 “所选系统模型不可用”；`ModelSelection` 二选一；
  - 返回 `GenerationRequest{ContractVersion:1, Capability:req.Kind, Operation:resolved.Operation, Model:selection, Prompt:resolved.Prompt, Parameters:params, References:refs, Business:{Application:"ecommerce", ProjectID:projectID, ObjectType:"workbench_"+kind, ObjectID:req.ToolID}}`（`:113-121`）。**未设 IdempotencyKey**（由 `CreateWorkbenchTask` 的 `ResolvedSubmission.Key` 承担），`Cost` 未设。
- ⚠️ 批次幂等语义：同一 `(batch.ID, batch.Index)` 用同一 Key `workbench:<id>:<index>`；内容变化时靠 `SubmitResolved` 的指纹比对 → `idempotency_conflict`（同键异指纹）；同内容 → 回放原任务。绿地的 `modules/workbench` 保留该语义（`workbench_submissions (user_id,batch_id,batch_index)` 唯一 + `request_hash`，圣经 `04 §2.2`；新仓 `modules/workbench/module.go:96-113` 先查 `SubmissionByBatch` 再 `batch.Decide(existing.RequestHash, hash)`，并用同一 `workbench:<batchID>:<index>` 作为 `IdempotencyKey`）。
- ⚠️ 旧代码用 `req.EcommerceProjectID` 作为 `ProjectID` 且在 Business.ProjectID 上覆盖为批次 ID；新仓 workbench 已无 ecommerce 项目字段（`api.TaskRequest` 无该字段），应去掉任何 `ecommerce`/`RequireOwnedEcommerceProject` 痕迹。
- ⚠️ `workbenchApp` 的 `TaskType`：旧 `workbench/tasks.go:236` 用 `cp.TaskType(cp.Capability(req.Kind))`（`canvas_image`/`canvas_video`）；新仓 `task.TypeForCapability` 唯一（TSK-03）。
- ❓ `req.Batch` 无效时静默回退（`:40`）；新仓 `batch.Validate` 在提交前直接拒绝非法批次（`module.go:74-76`），即行为已改（更严格）。确认是否为有意的改判（应为 ✅ 改判）。
- ❓ `RequireTaskGenerationFeaturesRaw` 用 `taskType="canvas_"+kind` 作为功能位判定键；新仓 `modules/workbench` 的 `governance` 用 `features` 端口（`docs/greenfield/04 §2.2`），具体 feature 键需对齐。

## 3. 连接（谁用它 / 它用什么）

- 上游：`handler/workbench_ports.go:21`（`CreateWorkbenchTask`）；`handler/workbench.go:37`（`POST /api/workbench/tasks`）；`cmd/server/bootstrap/creation_runtime.go` 注入 `Workbench`（`cpapp.NewWorkbench`）；`Host.CreationGeneration`。
- 下游：`workbench` 域（`ResolveWorkbenchTask`/`PlatformParameters`/`ApplyMetadataAndSlots`/`ValidTaskBatch`/`WorkbenchTasks`/`TaskResolution`/`TaskInput`）、`generation_runtime.go`/`generation_runtime_rules.go`（`PlatformTaskRequestRaw`/`SubmitResolved`）、`task`（`taskmod.Summary`）、`kernel`、`model`。
- 跨域边：`creationplatform → workbench`（解析/参数/槽位/批次校验）、`→ ecommerce`（项目归属/功能位，**退役**）、`→ task`（提交/列表）、`→ generation`（参数/Capability）；`handler/workbench.go → CP`。绿地：全部归 `modules/workbench`（`catalog`/`batch`/`views`/`governance`/`surface/http`），提交经 `task.SubmitForPrincipal`（`workbench` 的 `api.Deps.Tasks`），不再经 CP。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用（业务精度）：① 工作台只接受 image/video；② 批次键 `workbench:<batchID>:<index>` 与请求键 `workbench:req:<idempotencyKey>`；③ 同批同序同内容回放、改内容冲突；④ 路由判定 `logical_model` vs `system_channel`；⑤ 解析出 tool/preset → 参数白名单 → `PlatformParameters` → 槽位 metadata；⑥ 模型选择二选一、缺系统模型即 400；⑦ 使用 `GenerationRequest→TaskRequest` 的统一参数映射（文本/参考/视频操作）。
- 反例：工作台的业务规则（批次/解析/槽位/功能位/归属）被放进 CP 的生成运行时，通过 `WorkbenchPort` 反调 `workbench` 包（CP ↔ workbench 双向）；ecommerce 项目门槛与 `Application:"ecommerce"` 硬编码；非法批次静默回退；`TaskType="canvas_"+kind` 手写第三份。
- 反例：`CreateWorkbenchTask` 同时做“解析、参数校验、归属、功能位、幂等键、提交”，是典型的跨域编排被塞进 CP；新仓 `modules/workbench.Module.Submit` 把 catalog/batch/governance 分开，提交交 `api.Tasks`（窄端口）。
- 与圣经：ecommerce 退役（distilled/04 §3.1）；TSK-03（类型命名）、GEN-01/03（参考角色/分组）已迁 generation；workbench 批次/目录归 `modules/workbench`（`04 §2.2`）。

## 5. 绿地重写落点（What if rewriting）

- 落点：**`modules/workbench`**（已落）：`module.go` 的 `Submit`/`Create` 负责 principal 校验、`catalog.Resolve`、`batch.Validate`、`governance.CheckReferences`、参数合并/白名单、prompt 模板、幂等键、`api.Tasks.Submit`、写批次槽位；`store` 自持 `workbench_submissions`（`(user_id,batch_id,batch_index)` 唯一，`request_hash`）；`views` 只读投影。
- 保留：批次键 `workbench:<batchID>:<index>`；请求键（新仓对非批次用 `workbench:auto:<hash>`，旧用 `workbench:req:<key>` 或自动 `auto:` —— ∃ 语义差，需确认：旧 `workbench:req:<key>` 仅在有 `IdempotencyKey` 时；新仓用 hash 自动键。是否保持外部可见？❓）；同批同序同内容回放/异内容冲突；tool/preset 解析与参数白名单；逻辑/系统路由区分；模型二选一。
- 删除：`ecommerce` 项目门槛/`Application:"ecommerce"`/`RequireOwnedEcommerceProject`（圣经明文）；`WorkbenchPort`；`CreateWorkbenchTask`/`WorkbenchTasks`（旧 CP 入口）。
- 最小测试：合法批次 8..64 位/`1..20`/`0<=index<count`；同批同序同请求回放同 taskID、改 prompt 冲突；非法批次 400；ecommerce 字符串零命中；tool/preset 参数不在声明 options 内拒；无 `logical_model` 且缺 channel→拒；视频参考角色→GEN-01/03。

## 6. 证据

- `backend/internal/creationplatform/application/workbench.go:14-48` — `CreateWorkbenchTask`（ecommerce 门槛、批次键、SubmitResolved）。
- `backend/internal/creationplatform/application/workbench.go:50-87` — 列表与任务请求转换。
- `backend/internal/creationplatform/application/workbench.go:89-122` — `workbenchPlatformRequest`（参数/参考/模型选择/业务标签）。
- `backend/internal/creationplatform/application/workbench_adapter.go:47-85` — 归属/功能位/解析/列表的旧适配。
- `backend/internal/workbench/tasks.go:220-244` — 旧工作台对 `ReferenceGroupKey/TaskType/DeriveVideoOperation` 的依赖。
- 新仓对照：`modules/workbench/module.go:65-175`（Submit/批次幂等/键）；`modules/workbench/batch/batch.go`。
- 圣经：`PR13 docs/greenfield/04-slice2-w1bc-spec.md §2.2`；`PR13 docs/distilled/04-drama-workbench-ark-retired.md §2, §3.1`。
