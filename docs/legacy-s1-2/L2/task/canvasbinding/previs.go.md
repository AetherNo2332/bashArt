# `canvasbinding/previs.go`

> 域：task · 角色：白模预演提交（画布场景渲染任务） · 迁移判断：明确退役 · 代码量：约 88 行

## 1. 角色（承担什么）

画布预演（previs render）任务的提交用例：校验场景状态与输入资源，经 `TaskSubmitter.Prepare/Commit` 建任务，写 canvas task binding、资源引用，并把场景的 `renderTaskId/renderTaskStatus` 标为 queued。

## 2. 业务逻辑（可验证的事实）

- ✅ 权限：`HasScope("generation.submit")` 且 Role!=viewer，否则 permission_denied；禁止 `req.Command.Operations`（不能夹带画布操作）（`previs.go:14-19`）。
- ✅ `ExecuteHostPolicy(..., "task_submit", ...)` 内：`PrevisScene(doc,sceneID)` 存在；`renderTaskStatus` 非 queued/running/submission_uncertain（防重复预演）；`PreparePrevisRender`；每个输入资源存在、ready、0<Size≤64MiB；JSON 序列化 ≤4MiB；`Prepare(TaskRequest{Mode:"previs", Type:TaskTypePrevisRender, Prompt:"白模预演", CanvasID, Input})`；校验 prepared 非空/owner/queued；ProjectID=CanvasID、CanvasID=CanvasID；`Commit`；写 `CanvasTaskBinding`（Mode previs, ConsumerJSON `{"kind":"previs"}`, ResultContext=raw）与资源引用；场景写 renderTaskId/renderTaskStatus=queued；reads 加 `project:previsScenes`（`:20-75`）。
- ✅ 重复提交：`id` 为空时按 `(owner,canvas,epoch,client,operation)` 查已有 binding；fresh 才 Wake（`:79-89`）。

## 3. 连接（谁用它 / 它用什么）

上游：画布预演 HTTP；下游：`commands.ExecuteHostPolicy/PreparePrevisRender/PrevisScene`、`TaskSubmitter`、repository（binding/resources）、assets。跨域边：task canvasbinding → canvas 命令/文档。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：在途预演互斥（场景状态防双提交）、输入资源大小/状态校验、预演输入 4MiB 上限、幂等回执、不改普通画布操作的边界。问题：又是 canvas 提交用例写在 task 包；用 `TaskSubmitter.Prepare/Commit`（旧两段式）而非 `SubmitForPrincipal`，控制绑定/provider 配额如何进入由 PreparedTask 决定；场景状态写入与任务创建跨事务（同 `ExecuteHostPolicy` 事务）。绿地由 canvas 调 `SubmitForPrincipal` 并在自己的事务/回执里更新场景。

## 5. 绿地重写落点（What if rewriting）

迁 `capability/canvas`（预演子域）：输入准备/资源校验/场景状态由 canvas 做；调用 task `SubmitForPrincipal`（Target=canvas、Consumer=canvas/previs、TaskType 由 capability+operation 派生）；task 不需要知道 PrevisScene。

## 6. 证据

`backend/internal/task/canvasbinding/previs.go:13-90`；依赖 `commands.PreparePrevisRender` 等 canvas 命令（相邻域）。
