# `cancellation.go`

> 域：generation · 角色：上游取消与取消后状态核对（内置 Gemini Veo/Ark + 声明式）· 迁移判断：改判修订 · 代码量：约 224 行（非空）

## 1. 角色（承担什么）

判断哪些协议支持安全取消；`CancelProviderTask` 向供应商发取消；`QueryProviderCancellation` 查询取消后的上游终态并归一为 `CancellationOutcome`（pending/confirmed/succeeded/failed）。内置手写支持仅 Gemini Veo 与火山方舟视频；声明式支持要求 `DetachedPolling && Cancel != "" && Poll != ""`。

## 2. 业务逻辑（可验证的事实）

- ✅ `SupportsBuiltInCancellation`：仅 `gemini-veo` 与 Volcengine Ark 视频协议；`SupportsCancellation` 加上声明式适配器条件；`declarativeCancellationAdapter` 要求 `DetachedPolling && Cancel!="" && Poll!=""`（`cancellation.go:22-51`）。
- ✅ `CancelProviderTask`：内置→`cancelBuiltInProviderTask`；否则声明式→`adapter.BuildCancel(PollContext)`→执行；都不支持→“当前上游协议不支持取消”（`:53-71`）。
- ✅ `QueryProviderCancellation`：内置→对应查询；否则声明式→`BuildPoll`→执行→`ParsePoll`→`mapDeclarativeCancellationState`；不支持→错误（`:73-99`）。
- ✅ 状态映射：`cancelled→confirmed`、`succeeded→succeeded`、`failed→failed`、其他→`pending`；label：failed 用 message/status、confirmed/succeeded 用 status、pending 用 stage/status（`:101-124`）。
- ✅ 内置 Gemini Veo 取消：`POST /<id>:cancel`（`x-goog-api-key`）；查询 `GET /<id>`：`done=false`→pending running；`done=true` 且 `error` 的 code 为 `1`/`1.0` 或 message 含 `cancel`→confirmed；其他 error→failed；无 error→succeeded（`:126-206`）。
- ✅ 内置 Ark 取消：`DELETE /contents/generations/tasks/{id}`（Bearer）；空响应体或合法 JSON 视为成功，非空非 JSON 报“上游取消接口返回了无法识别的内容”；查询 `GET .../tasks/{id}`：`cancelled/canceled→confirmed`、`succeeded/completed→succeeded`、`failed/expired→failed`、`queued/running/processing/pending→pending`、其他→pending+原始状态（`:208-239`）。
- ✅ 声明式取消请求/查询复用 `ProtocolRequestFromInput` 构造 `PollContext`。
- ❓ 内置取消路径绕过 `Transport` 端口直接 `new http.Request` + `doBinary`，且硬编码两条协议；绿地应全部由 `protocol.Adapter` 的 `BuildCancel/ParsePoll` 表达，generation 不做内置特例。
- ❓ `QueryProviderCancellation` 返回的 `succeeded` 在旧 `provider.CancellationActionFor` 里映射为“按完成结算”（`provider/cancellation.go:22-30`），即取消请求发出后上游仍成功时要结算而不是退款——绿地 billing 裁定需保留此语义（PR13 取消核对：有 ProviderRequestID 走异步取消核对）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task/application/provider_cancellation.go`（旧取消核对循环：5s ticker、最多 41 次等，在 task 域）、`provider/cancellation.go`（`CancellationActionFor(outcome)` → Wait/Refund/Settle）。
- 下游：`protocol.Adapter`（BuildCancel/BuildPoll/ParsePoll）、`outbound`、`model` 接口枚举、`kernel`。
- 跨域边：**task 取消核对 → generation 取消接口 → provider 上游** → 结果回 `task`/`billing` 裁定；绿地：取消动作由 `capability/provider` 的 adapter 执行，`capability/task` 调度/落库，generation 只保留 `CancellationOutcome` 语义（或由 task 定义）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：`SupportsCancellation` 的三条件（分离式 + 支持 cancel + 支持 poll）、“先取消再轮询确认”的语义、四态映射、`succeeded` 不退款而结算、Gemini 用 `error.code=1` 表取消、Ark DELETE 幂等可空响应、声明式状态映射。
- 反例：**内置协议特例硬编码在 generation**（Gemini/Ark 的 URL/头/状态解析），又直接构造 HTTP 请求；绿地应由 provider adapter 统一实现 `BuildCancel`（manifest 能力声明），generation/task 不认具体协议。
- 反例：取消核对循环与计费动作在 task/provider，取消 HTTP 与状态查询在 generation，任务状态合法性散落三处；绿地集中到 provider（执行）+ task（调度/裁定）。
- 反例：`QueryProviderCancellation` 对未知 Ark 状态返回 pending；而终止条件（最多 41 次）在 task；绿地需明确“未知/持续 pending”的最终归类。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider`（adapter 的 BuildCancel/BuildPoll/ParsePoll + 内置 Gemini/Ark 实现迁入 provider）、`capability/task`（取消核对调度/计费裁定）、`capability/generation` 只需 `CancellationOutcome` 枚举值或由 task 定义（可不保留本文件）。
- 保留：四态与 label、声明式三条件、Gemini error-code 判定、Ark 状态映射与空响应容忍、`succeeded→settle` 的计费语义（与 task/billing 联测）。
- 改变：删除内置协议分支与直连 HTTP；取消与状态查询全走 adapter；generation 不依赖 `model` 枚举；`provider.CancellationActionFor` 的映射归 billing/task。
- 最小测试：仅分离式+cancel+poll 的声明式支持取消；四态映射；Gemini cancel error→confirmed、其他 error→failed、无 error→succeeded；Ark 空响应成功、非 JSON 失败；succeeded→settle、confirmed/failed→refund、pending→wait。

## 6. 证据

- `backend/internal/generation/cancellation.go:20-51` — 结果枚举与支持判定。
- `backend/internal/generation/cancellation.go:53-124` — 取消/查询与声明式映射。
- `backend/internal/generation/cancellation.go:126-239` — 内置 Gemini/Ark 取消与查询。
- 消费：`backend/internal/provider/cancellation.go:22-30`、`backend/internal/task/application/provider_cancellation.go`。
