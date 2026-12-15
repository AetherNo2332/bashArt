# `diagnostic.go`

> 域：task · 角色：模型可读任务诊断事实投影（含 canvas 写回） · 迁移判断：收敛合并 · 代码量：约 268 行

## 1. 角色（承担什么）

给 Agent/画布读的“任务事实回执”。把持久化 task（错误、诊断 JSON、计费）拼成稳定 map，并附带 canvas 写回状态。

## 2. 业务逻辑（可验证的事实）

- ✅ `ChargeState`：settled / refunded / pending(reserved|running) / uncertain / unknown 五类（`diagnostic.go:51-64`）。
- ✅ `Diagnostic(nil)` 返回 unavailable；base 含 taskStatus、taskSubmitted=true、SubmissionOutcome；优先 `ExecutionDiagnostic`；无诊断时失败/取消给 `SafeMediaTaskError`（`:67-113,203-217`）。
- ✅ billing 仅当 `order.UserID==task.UserID` 且 taskID 兼容才读，否则返回零值且 `StateAvailable=false`（`:115-136`）。
- ✅ `SubmissionOutcome`：有 ProviderRequestID→accepted；queued→queued；running→submitted；三终态→completed；其他→unknown（`:220-237`）。
- ✅ 安全：`SafeMediaTaskError` 拒 URL/凭据/换行，≤240 runes；`SafeUserMessage` 额外拒内部路径/SQL/堆栈（`:239-279`）。
- ✅ canvas writeback：`CanvasTaskBinding(taskID)` 校 owner 后读 `ResultContextJSON`→splitResult、`CanvasMaterialization`→state/outcome、`mediaversions.BindingBase`→targetNodeId/versionId/adopted，再读 document 取 currentMediaVersionId（`:155-186`）。

## 3. 连接（谁用它 / 它用什么）

上游：`agent_read.go`、task 读面、canvas 诊断；下游：`repository.Repository`（BillingOrder / CanvasTaskBinding / CanvasMaterialization / CanvasDocumentMap）、`canvas/commands`、`canvas/mediaversions`。跨域边：task → billing、canvas（越界直读）。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：task 直接 import `canvas/commands` 与 `canvas/mediaversions`，并调 repo 读画布文档——import 方向倒挂、task 与画布命令/版本模型强耦合，换消费域或独立 build 就崩。做得好：安全文案白名单、billing 归属双校验、未知状态不称“已扣费”。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/view`：`Snapshot` 只组合 `Execution{Status,Stage,Progress}`、`Billing{Status,Amount,Charged,Refunded}`、`Resources[]`、`Actions[]`（TSK-04）；诊断字段保留并安全过滤；canvas 写回事实交 `capability/canvas` 投影或 `taskadapters`，不把 canvas repo 带进 task。最小测试：跨 owner not found；order 不一致报错；URL/堆栈脱敏。

## 6. 证据

`backend/internal/task/diagnostic.go:51-64,115-186,239-279`；TSK-04 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:103`；`PR13 docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md:150`。
