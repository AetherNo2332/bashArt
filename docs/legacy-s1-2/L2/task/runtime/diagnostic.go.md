# `runtime/diagnostic.go`

> 域：task · 角色：任务执行诊断写入与提交结果归类 · 迁移判断：收敛合并 · 代码量：约 47 行

## 1. 角色（承担什么）

任务诊断的写入与安全清洗：把一次执行失败归到 phase/code/outcome/retryClass 并写进 task 的 ExecutionDiagnosticJSON；判定提交结果（未发出/已接受/未知）。

## 2. 业务逻辑（可验证的事实）

- ✅ `SafeTaskDiagnosticMessage`：trim 空/非 UTF-8/含 CR LF NUL → “任务未完成，请在任务中心查看诊断”；含 http(s)/file/ftp、authorization/cookie/secret/token/api_key/apikey/x-api-key、/var/、/tmp/、反斜杠、stack trace/traceback/sql:/sqlite/postgres → 同固定文案；否则截 240 runes（`runtime/diagnostic.go:15-27`）。
- ✅ `RecordTaskDiagnostic(task, phase, code, outcome, retryClass, cause)`：若 cause 是 `*kernel.AppError` 且 Reason 非空则 code=Reason；`TaskSubmitted = outcome=="accepted" || outcome=="submitted"`；`SafeMessage=SafeTaskDiagnosticMessage(task.Error)`；写 `ExecutionDiagnosticJSON` 与 `task.Diagnostic`（`:30-41`）。
- ✅ `TaskSubmissionOutcome(task, notSent)`：notSent→`not_submitted`；ProviderRequestID 非空→`accepted`；否则 `unknown`（`:44-51`）。
- 与 `diagnostic.go` 的 `ChargeState/SubmissionOutcome` 一起构成模型可读事实；旧 `ExecutionDiagnostic` 读取时也会清洗/成功时清空 SafeMessage（`diagnostic.go:203-217`）。

## 3. 连接（谁用它 / 它用什么）

上游：`runtime/terminal.go`（MarkPreparationFailure/HandleExecutionFailure 等）、`cancel.go:71`；下游：model、kernel。跨域边：task execution → 诊断投影（view）。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：诊断字段结构化、安全清洗（拦 URL/凭据/内部路径/堆栈），AppError.Reason 优先保证业务错误码不被文案覆盖；`TaskSubmitted` 由 outcome 决定而非状态猜。问题：同样认知“诊断”的四个文件（`diagnostic.go`、`runtime/diagnostic.go`、`writeback_diagnostic.go`、`user_errors.go`）各管一段；`RetryClass` 文案（correct_input/reconcile_submission/recover_result/new_generation_authorization）是魔法字符串。绿地诊断属 execution 的事实 + view 的投影，用枚举。

## 5. 绿地重写落点（What if rewriting）

诊断事实归 `capability/task/execution/internal`（Record 纯写入，code/outcome/retryClass 枚举）；查询投影归 `view`；安全过滤统一在 view/surface（或 common redact）。保留 `not_submitted/accepted/unknown` 三态与 AppError.Reason 优先。

## 6. 证据

`backend/internal/task/runtime/diagnostic.go:15-51`；`diagnostic.go:203-217`；`runtime/terminal.go:110-114,167-179,237`。
