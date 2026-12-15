# `canvasbinding/materialization_status.go`

> 域：task · 角色：画布写回（材料化）状态读取与重试 · 迁移判断：明确退役 · 代码量：约 45 行

## 1. 角色（承担什么）

画布结果写回（材料化）运维读面与重试入口：返回 TaskID/state/outcome/message/attempts/nextAttemptAt；重试写回。

## 2. 业务逻辑（可验证的事实）

- ✅ `ReadMaterialization`：`CanvasTaskBinding(id)` 失败或 `OwnerID!=p.OwnerID` → 统一 `entity_deleted`（不泄露存在）；`commands.ReadSnapshot(p, canvasID)` 校验读权限；无 job→`{State:"waiting"}`；有→字段映射（`materialization_status.go:19-35`）。
- ✅ `RetryMaterialization`：`Role=="viewer"` 或 `!HasScope("canvas.write")` → permission_denied；先 Read；`Materialize(ctx,id)`；失败且 ctx 未取消→`RecordCanvasMaterializationFailure(id)`（`:36-48`）。

## 3. 连接（谁用它 / 它用什么）

上游：画布/管理端 HTTP；下游：`repository.CanvasTaskBinding/CanvasMaterialization/RecordCanvasMaterializationFailure`、`commands.Service.ReadSnapshot`、`s.Materialize`（materializer.go）。跨域边：task canvasbinding → canvas 权限/快照/仓储。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：owner+canvas 读权限双校验、跨 owner 统一 entity_deleted、viewer 禁止写回重试、失败记录 attempt。问题：这是画布域写回运维能力（canvas 快照/权限/材料化任务），却依赖 task canvasbinding 的 Service 和 repo；task 不该知道 CanvasMaterialization/ReadSnapshot。

## 5. 绿地重写落点（What if rewriting）

迁 `capability/canvas`（材料化/写回子域）：状态读取/重试属 canvas；task 的 `ResultSink` 只负责把终态结果投递给 canvas 写回端口。

## 6. 证据

`backend/internal/task/canvasbinding/materialization_status.go:10-48`；调用 `canvasbinding/materializer.go:18-44`。
