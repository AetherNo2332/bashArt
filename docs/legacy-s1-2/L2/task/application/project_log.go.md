# `application/project_log.go`

> 域：task · 角色：任务日志附项目归属/截断与写库 · 迁移判断：收敛合并 · 代码量：约 27 行

## 1. 角色（承担什么）

任务日志写入辅助：有 taskID 时补 trace/request 关联，payload 截断，再交给端口持久化。

## 2. 业务逻辑（可验证的事实）

- ✅ `Task`/`Append` 任一为 nil → ErrUnavailable（`application/project_log.go:15-18`）。
- ✅ taskID 非空时尝试 `ports.Task(taskID)`，成功才取 TraceID/RequestID，失败不阻止写日志（best effort）（`:19-24`）。
- ✅ `Append` 写 `model.TaskLog{ID: kernel.NewID(), UserID, TaskID, TraceID, RequestID, Level, Message, Payload: TruncateLogPayload(detail, 4000)}`（`:25-29`）。
- ✅ `TruncateLogPayload` 按 **UTF-8 字节** 截断并回退到合法边界，附“原始长度 N 字符”尾巴（`application/execution.go:136-145`）；上限 4000 字节。

## 3. 连接（谁用它 / 它用什么）

上游：组合根/旧 app 写项目日志；下游：`ProjectLogPorts`（Task 查询 + Append）、`TruncateLogPayload`。跨域边：task 日志 → project log。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：日志读取失败不阻断写入；关联 ID 尽力而为；UTF-8 安全截断且注明原长。问题：日志 payload 按 4000 字节截断但 task 的 `Log` 调用到处传任意字符串/错误原文（可能含 URL/密钥）——日志安全由调用者负责，无统一脱敏；`AppendProjectLog` 在 task 包但日志表属项目域。绿地由 task 的 store/view 记录结构化日志 + 统一安全过滤，项目日志由消费域自己写。

## 5. 绿地重写落点（What if rewriting）

日志写入并入 `capability/task/store`（task_logs 表）或 `view`；trace/request 关联由执行上下文注入；不再暴露 `ProjectLogPorts` 给 app。统一脱敏（redact）后再截断。

## 6. 证据

`backend/internal/task/application/project_log.go:8-30`；`application/execution.go:136-145`；`PR13 docs/distilled/02-task-generation-models.md:59`（日志失败不回滚终态）。
