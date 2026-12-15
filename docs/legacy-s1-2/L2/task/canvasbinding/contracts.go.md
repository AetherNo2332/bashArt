# `canvasbinding/contracts.go`

> 域：task · 角色：画布任务提交/材料化契约 · 迁移判断：明确退役 · 代码量：约 85 行

## 1. 角色（承担什么）

旧 task 包内的画布消费适配契约：画布提交请求/消费者描述/句柄；`TaskSubmitter`（Prepare/Commit/Wake）与 `MaterializerPort`/`MaterializerFactory`（画布材料化引擎）。

## 2. 业务逻辑（可验证的事实）

- 类型：`TaskRequest{Mode,Type,Operation,Prompt,LogicalModelID,Input,CanvasID}`（CanvasID 显式控制目标，不从 ProjectID 推）；`Consumer{Kind,RowID,ColumnID,Field,OutputNodeID,RowIDs}`（RowIDs 仅 storyboard_document 局部重拆）；`SubmitRequest{Intent,Command,TargetNodeID,Task,Consumer}`；`TaskHandle{TaskID,VersionID,Receipt}`；`PrevisSubmitRequest`；`PreparedTask{Task,BillingOrder,ActiveTaskLimit,ChannelID,ChannelUpdatedAt,ModelUpdatedAt,ControlBinding}`（`:13-62`）。
- ✅ `TaskSubmitter`：`Prepare(ctx, principal, TaskRequest) (PreparedTask,error)`、`Commit(ctx, repo, PreparedTask) error`、`Wake()`（`:63-67`）。
- ✅ `MaterializerPort`：`Materialize/DrainMaterializations/MaterializeLeased(ctx, task.ExecutionLease)`；`MaterializerFactory func(*repository.Repository,*commands.Service,MaterializerOptions) MaterializerPort`（`:80-90`）。注释说明：引擎由 canvas 域实现，task 只持契约，组合根注入。
- ⚠️ 构造仍依赖 `*repository.Repository`/`*commands.Service` 具体类型，task 与 canvas 域类型互相引用。

## 3. 连接（谁用它 / 它用什么）

上游：`canvasbinding/service.go`、`materializer.go`、`previs.go`；下游：`canvas/commands`、`canvas/mediaversions`、`identity`、`model`、`task`、`repository`。跨域边：task ↔ canvas（双向类型依赖）。

## 4. 反思（旧实现的反面教材或可复用内核）

反例：这是“把画布消费域的实现拉进 task 包”的桥：契约里出现 `commands.Command/Receipt/Document`、`repository.Repository`、`commands.Service`、`model.BillingOrder`、`ControlBinding` 等；`TaskSubmitter.Prepare/Commit` 又把旧两段式提交暴露给 canvas，使 canvas 的提交路径与 task 的 `SubmitForPrincipal` 分叉。绿地下 canvas 是消费域：调用 task `api.ControlPlane.SubmitForPrincipal`，结果写回由 canvas 的 `ResultSink`（taskadapters）完成；不需要 canvasbinding 子包。

## 5. 绿地重写落点（What if rewriting）

不迁移。`MaterializerPort` 的“画布材料化”归 `capability/canvas`；task 只保留 `api.Authorizer`/`ResultSink` 端口，由 taskadapters 适配 canvas。`PreparedTask/TaskSubmitter` 被 `SubmitForPrincipal` + `api.Prepared` 取代（提交内部契约不进公共 api）。

## 6. 证据

`backend/internal/task/canvasbinding/contracts.go:13-90`；TSK-01 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:95-100`。
