# `canvasbinding/service.go`

> 域：task · 角色：画布任务提交编排（旧版 consumer 适配） · 迁移判断：明确退役 · 代码量：约 349 行

## 1. 角色（承担什么）

旧 task canvasbinding 的 Service：把一次画布“生成请求”转成 task 提交，并维护 `CanvasTaskBinding`（含媒体版本 Begin）、资源引用、回执读取。是画布消费域与 task 控制面之间的适配层（约 350 行）。

## 2. 业务逻辑（可验证的事实）

- ✅ `Submit` 入口校验：`p.HasScope("generation.submit")` 且 Role!=viewer；禁止 `Command.Operations`；Prompt 非空且 ≤200,000 字节；Mode ∈ text/image/video/audio；Intent ∈ ""|create|new_version（`canvasbinding/service.go:79-94`）。
- ✅ `ExecuteHostPolicy` 事务内：目标节点存在；`validateConsumer`（node/batch/storyboard/batch_document/storyboard_document 与节点类型/模式/行/输出绑定校验，见 structured.go）；`PrepareStoryboardInput` 回调；`validateActiveTarget`；`OutputNodeID` 必须存在且 type==mode；媒体版本 `ScopeForNode`+`CheckAdmission`；`ValidateReferences`；`captureEmotion`（image node）；`batch_document`：`PrepareBatchDocument` 取输入节点集；`storyboard_document`：服务端由 `PlanStoryboardSplitScope`+`BuildStoryboardSplitPrompt` 组装 prompt（客户端只给修改意见/镜头数/时长/skillContext），删除 `storyboardSplit` metadata、标 `canvasConsumer=storyboard_document`；写 metadata canvasId/nodeId/documentEpoch（`:96-219`）。
- ✅ 调 `submitter.Prepare(ctx,p,serverTask)`；要求 Task.ID 非空、UserID==owner、Status==queued；`ProjectID,CanvasID = taskCanvasScope(canvasID)`（双写画布 ID，迁移期双读）；`submitter.Commit(ctx,tx,prepared)`；写 `CanvasTaskBinding`（taskID/owner/canvas/epoch/actor/client/operation/targetNode/mode/consumerJSON/ResultContext/OriginalContent，CreatedAt）；`batch_document`/`storyboard_document` 的 ResultContext；媒体版本 `Begin(target, task, nodes)` 写 MediaVersionJSON；`InsertCanvasTaskBinding`；从 input+emotionJSON 收集 resource 引用写 `SaveCanvasTaskResource`；`setPending` 标节点/行 loading（媒体版本类型只在 batch/storyboard 标旧节点，另读 output）；输出节点绑定；返回 doc+reads（`:209-300`）。
- ✅ 事务外：taskID 为空（幂等回放）按 operation 查已有 binding；`fresh` 才 `submitter.Wake()`；返回 TaskHandle{TaskID,Receipt}（`:302-315`）。
- ✅ `ReadSubmission`：`commands.GetReceipt(owner,canvas,epoch,client,op)`；无 binding→`receipt_missing`；`mediaversions.BindingBase` 得 ResultVersionID（`:57-71`）。
- ✅ `taskCanvasScope`：ProjectID 与 CanvasID 都写 canvasID（过渡双写）（`:73-77`）。

## 3. 连接（谁用它 / 它用什么）

上游：画布 HTTP/预演、任务回执读；下游：`commands.Service`（ExecuteHostPolicy/ValidateReferences/PrepareBatchDocument/…）、`mediaversions`、`repository`（CanvasTaskBinding/ActiveCanvasTaskBindings/SaveCanvasTaskResource/…）、`TaskSubmitter.Prepare/Commit/Wake`、`assets`。跨域边：task canvasbinding → canvas 命令与版本、assets、billing（经 submitter）。

## 4. 反思（旧实现的反面教材或可复用内核）

旧架构病灶（最集中）：① 画布提交编排 350 行放在 task 包内的 canvasbinding 子包（本应属 canvas 消费域）；② 直接调 `repository.Repository` 与 canvas `commands`/`mediaversions`，import 方向倒挂；③ 用 `TaskSubmitter.Prepare/Commit`（旧两段式）而非单一 `SubmitForPrincipal`，使控制绑定/幂等/配额/计费在 PreparedTask 里拼，且 `PreparedTask.ControlBinding` 允许 nil = Legacy 无绑定；④ 提交同时改画布文档 pending/metadata/资源引用/媒体版本，一事务跨 task+canvas 两域；⑤ 回执/幂等/绑定三套真相（commands receipt、CanvasTaskBinding、task control binding）。做得好：服务端权威 prompt、引用鉴权与读集、媒体版本 Begin 冻结提交意图、写回目标/输入占用与 pending 状态、幂等回执——这些画布业务精度应保留，但归属 canvas 域。

## 5. 绿地重写落点（What if rewriting）

整包退役，迁 `capability/canvas` 的提交用例：canvas 组装 `api.Submission{Target:canvas, ConsumerKind:"canvas", WorkbenchKind:"canvas", IdempotencyKey, Intent{Capability,Model,Prompt,References,Options,…}}` 调 `capability/task` 的 `SubmitForPrincipal`；在 canvas 自己的事务/回执里更新节点 pending、媒体版本 Begin、binding、资源引用（或 ctx 内 after-commit）；写回用 canvas 实现的 `ResultSink`。task 不再有 canvasbinding。保留：权限 scope、无附带 ops、prompt 上限 200k、模式/意图校验、引用鉴权、服务端 prompt、媒体版本冻结、回执幂等。

## 6. 证据

`backend/internal/task/canvasbinding/service.go:18-46,57-77,79-315`；`structured.go:8-89`；`active_target.go:12-30`；TSK-01 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:95-100`、`creationplatform-decommission…:418-431`。
