# `execution_context.go`

> 域：generation · 角色：把执行元数据与副作用端口塞进 context 的载体 · 迁移判断：仅作反例 · 代码量：约 98 行（非空）

## 1. 角色（承担什么）

定义 `ExecutionMetadata`（用户/任务/追踪/订单/计费模式/能力/操作/渠道/代理/模型/请求阶段/上游 ID/幂等键/视频秒数/并发上限/任务快照）、`RequestObservation`（请求、开始时间、状态码、响应体、错误）与 `Effects`（Engine/HTTP/Transport/Lifecycle/媒体恢复/抑制副作用），通过 `context.WithValue` 跨层传递；`WithExecution/ExecutionFromContext/WithExecutionMetadata/WithoutExecutionEffects/WithExecutionRequestKind/Execution*` 为读写入口。

## 2. 业务逻辑（可验证的事实）

- ✅ 事实语义：`ExecutionMetadata` 是“恢复用执行快照”，`Effects` 只含执行域端口；`RequestObservation` 保留原始错误链与响应字节（`:16-61`）。
- ✅ `ExecutionProviderRequestID` 优先取 context 的恢复 ID，否则 metadata.ProviderRequestID（`:98-104`）——对应“ProviderRequestID!='' 跳过创建”规则。
- ✅ `WithoutExecutionEffects` 置 `SuppressTransportEffects=true`（供 Ark 独立控制面抑制审计/计量副作用）（`:86-88`）。
- ✅ `WithExecutionRequestKind` 同时更新 requestKind 的 context 值与 metadata（`:106-114`）。
- ❓ `SuppressTransportEffects` 只置一个 bool，真正是否生效由 `provider/transport` 读取；属于隐式全局开关。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task/application/execution.go:82-84`、`taskadapters/worker/host.go:66`、`task/application/media_storage.go:137`、`provider/transport/client.go:139`、`provider/transport/video.go:98,107,215,223,304`、`provider/text/geminicache/*`、`tools/workflow/application/runtime.go:184`。
- 下游：`model.Task`、`http.Request`、`Transport/Lifecycle/TransportEffects` 接口。
- 跨域边：**task → provider transport → generation context → 各端口** 的隐式传递链；绿地应由 `task` 显式构造 `provider.Request`（含请求阶段/任务 ID/追踪 ID），由 `provider` 读，不进入 generation。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：`ExecutionMetadata` 的字段集合（TaskID/TraceID/BillingOrderID/ChannelID/ProviderRequestID/SubmissionKey/RequestKind/VideoSeconds 等）是恢复与审计需要的业务事实，应保留为显式结构体。
- 反例：**用 context 传递依赖与副作用端口**（`Effects{Engine,HTTP,Transport,Lifecycle,...}`），直接违反 G4“禁 context.WithValue 传依赖”，并造成调用图不可见（谁读了 Effects 要全局搜索）。
- 反例：两套 context 事实并存——`errors.go` 的 `WithRequestKind/WithSubmissionKey/WithResumedProviderRequestID` 与这里的 `ExecutionMetadata.RequestKind/SubmissionKey/ProviderRequestID` 各自覆盖；`ExecutionRequestKind` 要合并两套（`:90-96`），说明混乱。
- 反例：`ExecutionMetadata.Task *model.Task` 把整个持久化模型塞进执行上下文，跨层可改；绿地只传 ID 与不可变视图。
- 反例：`RequestObservation` 含完整 `Body []byte`，可被审计端口拿去存敏感内容；绿地脱敏在落点前做。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/task`（执行上下文 `Execution{TaskID, TraceID, ...}` 作为显式参数传给 worker/结果写回）+ `capability/provider`（`Request{TaskID, RequestKind, IdempotencyKey, ResumedProviderRequestID}`）。
- 保留：字段语义、恢复优先规则、请求阶段枚举、副作用抑制意图（改显式选项）。
- 改变：完全删除 `context.WithValue` 传依赖；不传 `*model.Task`；响应体在观测端口前脱敏/截断；请求阶段只用一套。
- 最小测试：provider 请求带入 `ResumedProviderRequestID` 时 worker 跳过创建；`RequestKind` 在日志/审计中正确；无 context 依赖的纯函数可直接调用。

## 6. 证据

- `backend/internal/generation/execution_context.go:14-61` — 元数据与 Effects。
- `backend/internal/generation/execution_context.go:69-114` — context 读写与 request-kind。
- 调用点：`backend/internal/task/application/execution.go:82-84`、`backend/internal/provider/transport/client.go:139`、`backend/internal/provider/transport/video.go:98`。
