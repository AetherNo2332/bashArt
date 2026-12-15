# `canvasbinding/materializer.go`

> 域：task · 角色：画布材料化门面（转发 canvas 引擎） · 迁移判断：明确退役 · 代码量：约 44 行

## 1. 角色（承担什么）

旧 task canvasbinding 对画布材料化引擎的薄门面：注入 `MaterializerPort` 后转发三个入口；未注入时 `ErrMaterializerUnwired`（fail-closed，不假装写回成功）。

## 2. 业务逻辑（可验证的事实）

- ✅ `materializerPort`：s nil 或 engine nil → `ErrMaterializerUnwired`（`materializer.go:46-51`）。
- ✅ `Materialize(ctx,taskID)`/`DrainMaterializations(ctx)` 直接转发。
- ✅ `MaterializeLeased(ctx, lease task.ExecutionLease)`：Sink 面向入口，权限只来自 lease；注释称 canvas 材料化器会再对 control binding/canvas binding 校验后才写（`:35-44`）。

## 3. 连接（谁用它 / 它用什么）

上游：`canvasbinding/materialization_status.go:43`、task 的 ResultSink（消费域写回）；下游：`MaterializerPort`（canvas 域实现，经 `MaterializerFactory` 注入）。跨域边：task ↔ canvas 材料化。

## 4. 反思（旧实现的反面教材或可复用内核）

做得对：未注入引擎时 fail-closed（不静默“写回成功”）；`MaterializeLeased` 以 lease 为唯一授权并让 canvas 侧再校验。问题：门面留在 task 包导致 task 仍引用 canvas 的 `MaterializerFactory`/`commands.Service`/`repository.Repository`（在 contracts.go）；材料化本质是 canvas 的 ResultSink 实现，应直接在 canvas / taskadapters。

## 5. 绿地重写落点（What if rewriting）

删除此门面。canvas 实现 `taskapi.ResultSink`（`Deliver(ctx, lease, envelope)`），由 taskadapters 注册；写回状态/重试归 canvas；task 不 import canvas。

## 6. 证据

`backend/internal/task/canvasbinding/materializer.go:13-51`；契约 `canvasbinding/contracts.go:80-90`。
