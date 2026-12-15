# `transport/call_log.go`

> 域：provider · 角色：API 调用日志投影（状态/计费/视频秒数） · 迁移判断：收敛合并 · 代码量：约 120 行

## 1. 角色（承担什么）

把一次 transport 观测（`generation.RequestObservation`）投影成持久化调用日志 `model.ApiCallLog`，并判断失败是否来自渠道槽。通过 `CallLogPorts` 注入平台侧的请求体读取、脱敏与槽失败明细，注释称“保持 transport 不 import 业务域”。属于“可观测性投影”层，但直接构造 `model` 持久化 DTO。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`CallLogBuilder.Build(metadata, observation)`：`observation.Request == nil || URL == nil` → 返回零日志 + false（`call_log.go:33-37`）。
- ✅ 沿用：`requestOutcome`：默认 `succeeded`；`err != nil` 或状态码不在 `[200,300)` → `failed`，错误明细由 `requestErrorDetails`；否则若 `provider.ResponseBusinessFailure(responseBody)` 命中 → `failed` 并取业务 code/message（`:75-92`）。即 **HTTP 200 里的业务失败也记 failed**。
- ✅ 沿用：`requestErrorDetails`：`context.Canceled` → `("request_cancelled","任务取消，中断上游请求")`；`context.DeadlineExceeded` → `("upstream_timeout","等待上游响应超时")`；其他错误取 `("[空code]", provider.SafeLogError(err))`（`:109-120`）。
- ✅ 沿用：`requestKind` 优先取 `generation.ExecutionRequestKind(ctx)`，为空回退 `provider.RequestKind(method, path)`（`:87-90`）。
- ✅ 沿用：`callLogFor` 字段：`Source="backend-task"`；`APIFormat` 默认 `"openai"`，请求头有 `x-goog-api-key` 则 `"gemini"`；`Billable = provider.RequestIsBillable(method, requestKind)`；`DurationMs = time.Since(startedAt).Milliseconds()`；`UpstreamURL = scheme://host + path`（**不含 query**，避免 query 中密钥入日志）；`RequestBody` 经注入 `RequestPayload`，`ResponseBody` 经注入 `SanitizePayload`（`call_log.go:52-73`）。
- ✅ 沿用：渠道槽失败：`SlotFailureDetails(observation.Err)` 返回非空 code 时，置 `channelSlotFailure=true` 并覆盖日志的 `ErrorCode/Error`（`:40-47`）。
- ✅ 沿用：视频秒数 `applyCallLogVideoSeconds`：仅 `requestKind=="create" && metadata.Capability=="video"` 才写；优先 `metadata.VideoSeconds`（>0）；否则若模型名含 `seedance` 或路径含 `/contents/generations/tasks` → `5`，其他默认 `6`（`:94-107`）。
- ❓ 待确认：`VideoSeconds` 的 5/6 兜底是“按模型名/路径猜默认时长”，可能与实际请求时长不一致（计费/统计口径）；绿地应优先取冻结请求里的 duration，猜值仅作最终兜底并标注。`DurationMs` 用 `time.Since`（真实时钟）而非观测里的结束时间，重放/测试需固定时钟。

## 3. 连接（谁用它 / 它用什么）

- 上游：transport 执行链路在每次上游调用后调用 `Build`，把 `model.ApiCallLog` 落库（`api_call_logs`）；调用方按返回 bool 判槽失败。
- 下游：`generation.ExecutionMetadata`/`RequestObservation`/`ExecutionRequestKind`、`model.ApiCallLog`/`ApiCallStatus`、`provider.RequestIsBillable`/`RequestKind`/`ResponseBusinessFailure`/`SafeLogError`；注入回调。
- 跨域边：`transport → generation/model/provider` 与 `tools/workflow` 无关；日志表所有权在旧 `model`/task 侧，绿地应归 `task` 或 `generation` 的审计/观测子包。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：注释说“Keep no business-domain import”，但文件实际 import `generation`、`model`、`provider` 并直接构造 `model.ApiCallLog`（持久化 DTO）；`CallLogPorts` 用 3 个函数字段做注入（G4 依赖袋+后置注入味道）。真正的投影应在 generation/task 的观测子包，transport 只提供原始观测。
- 反例：`APIFormat` 用“请求头是否有 `x-goog-api-key`”反推（`:54-56`），是隐式嗅探而非由调用方传声明；`Source="backend-task"` 硬编码，其他来源（Agent/代理）无法复用。
- 可复用内核：**日志安全**（UpstreamURL 不含 query、请求/响应体经注入脱敏、错误只留归类文本或状态码）是硬不变量；HTTP 200 业务失败记 failed；取消/超时用稳定错误码；`Billable` 由方法+请求种类决定；视频 create 的秒数优先取真实值、seedance 5s/其他 6s 的默认口径（计费历史）。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation`（或 `task`）的调用日志/观测子包投影 `api_call_logs`；`capability/provider/transport` 只产出结构化 `ResponseObservation{RequestSpec, StatusCode, Duration, BodyRef, ErrKind}`，不做日志落库字段拼装、不 import `model`。
- 保留：200 业务失败记 failed；取消/超时的稳定 code 与文案；query 不入日志；body 脱敏；billable 规则；渠道槽失败覆盖；视频秒数优先真实值。
- 改变：`APIFormat`、`Source`、`RequestKind` 由调用方/协议声明传入而非嗅探/硬编码；时钟经注入；持久化 DTO 归 store；3 个函数字段改窄端口接口。
- 最小测试点：status/err/业务失败三态；取消/超时码；URL 不含 query；body 脱敏回调被调；槽失败覆盖；视频秒数优先/默认 5/6；DurationMs 用注入时钟。

## 6. 证据

- `backend/internal/provider/transport/call_log.go:15-30` — `CallLogPorts`（3 函数字段）与 Builder 注释。
- `backend/internal/provider/transport/call_log.go:33-50` — `Build` 主流程与槽失败。
- `backend/internal/provider/transport/call_log.go:52-73` — `callLogFor` 字段、脱敏、URL 去 query。
- `backend/internal/provider/transport/call_log.go:75-92` — 成功/失败/业务失败判定与 requestKind 回退。
- `backend/internal/provider/transport/call_log.go:94-120` — 视频秒数默认与错误明细。
- `backend/internal/provider/transport/call_log.go:10-12` — import `generation`/`model`/`provider`（与注释矛盾）。
