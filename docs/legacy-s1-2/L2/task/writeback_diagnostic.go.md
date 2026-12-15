# `writeback_diagnostic.go`

> 域：task · 角色：写回诊断合并 · 迁移判断：保留并重写 · 代码量：约 41 行

## 1. 角色（承担什么）

把 canvas 写回结果（成功/冲突/失败与安全消息）合并进任务的 `ExecutionDiagnosticJSON`，不改执行阶段已有事实。

## 2. 业务逻辑（可验证的事实）

- ✅ 若已有诊断，读取后只设置 `WritebackOutcome/Reason/NodeID`，`WritebackMessage` 先清空；cause 非空时经调用方 `safeMessage` 后再 `SafeTaskDiagnosticMessage` 清洗（`writeback_diagnostic.go:13-44`）。
- ✅ 若没有诊断，则造 `Code="task_terminal", Phase="completion", TaskSubmitted=true, SubmissionOutcome=SubmissionOutcome(value), RetryClass="none", DiagnosticID=value.ID`；failed/cancelled 时 `SafeMessage=SafeMediaTaskError`（`:17-30`）。
- ✅ 更新 `value.ExecutionDiagnosticJSON` 与 `value.Diagnostic`。

## 3. 连接（谁用它 / 它用什么）

上游：canvas 写回/材料化回调（消费域）；下游：model、`task/runtime`。跨域边：canvas → task 诊断字段（应通过 taskadapters/api 或只由 task 自己的视图暴露）。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：写回事实不覆盖执行事实、安全消息双重清洗、缺诊断也留稳定基底。问题：诊断 JSON 的 schema 横跨 task 与 canvas，写回事实被塞进 task 的任务诊断，两个域都改同一 JSON 字段；绿色应让写回状态属于 canvas 自己的投影，task 诊断只保留执行/计费事实。

## 5. 绿地重写落点（What if rewriting）

若保留于 task：落 `view/internal/diagnostic.go`，作为纯合并函数输入/输出 `api.Diagnostic`；更推荐写回归 canvas 域，task `Snapshot` 只给 `Actions`（如“重试保存”）与资源。最小测试：已有执行事实不被覆盖；cause 中 URL 被清洗。

## 6. 证据

`backend/internal/task/writeback_diagnostic.go:13-44`；相关诊断读取 `diagnostic.go:203-217`。
