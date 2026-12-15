# `application/wire_request.go`

> 域：task · 角色：客户端提交 wire DTO（未被 task 使用） · 迁移判断：明确退役 · 代码量：约 18 行

## 1. 角色（承担什么）

纯 wire DTO，字段与 `TaskIntent` 重复（ProjectID/Type/Operation/Prompt/Provider/Model/LogicalModelID/RouteKind/IdempotencyKey/ClientOperationID/Input）；`TraceID/RequestID` 标 `json:"-"`。

## 2. 业务逻辑（可验证的事实）

- 无业务规则。设计意图（注释）：只承载客户端意图，进程内提交权威另放且不可由 HTTP 解码（`application/wire_request.go:3-4`）。
- ❓ 旧仓内 task 包未见引用；只在旧 `internal/service/aliases_types.go:185` 被别名导出——说明它是历史 HTTP 层/服务别名层遗留类型，而非 task 实际入口。`TaskIntent` 才是 application 实际入参。

## 3. 连接（谁用它 / 它用什么）

无 task 内上下游；仅旧 service 别名层再导出。跨域边：无（死 DTO）。

## 4. 反思（旧实现的反面教材或可复用内核）

反例：同一提交意图有 `WireRequest`、`TaskIntent`、`task.Submission` 三套 DTO；本类型无人使用却留在包里，增加阅读成本、诱导后来者以为它是入口。`json:"-"` 的 Trace/Request 也说明它原本要从 HTTP 绑定但未被使用。

## 5. 绿地重写落点（What if rewriting）

删除，不迁移。新仓 `capability/task/api.Submission` + `Intent` 是唯一提交 DTO；HTTP 解码在 `surface/http` 或消费域 surface；Trace/Request 通过 `context`/请求头传入，不进契约 DTO。

## 6. 证据

`backend/internal/task/application/wire_request.go:1-18`；别名 `backend/internal/service/aliases_types.go:185`。
