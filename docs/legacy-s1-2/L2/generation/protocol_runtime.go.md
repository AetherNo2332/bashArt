# `protocol_runtime.go`

> 域：generation · 角色：声明式协议执行运行时（create → poll → 结果、上传、幂等 create、恢复/分离）· 迁移判断：改判修订 · 代码量：约 495 行（非空）

## 1. 角色（承担什么）

旧 generation 的声明式协议执行器：校验接口是否已安装/启用/支持模式；构造并执行 create（注入幂等键、上传参考媒体、按 manifest 建请求）；解析 create 得到任务 ID/即时结果；轮询（`polling.Run`）；对瞬时错误做幂等 create 重试；分离式任务记录下一次回查时间并返回 pending；恢复时跳过 create 直接 poll；查询/取消任务；在 `Engine` 上直接构造/鉴权/执行 HTTP。

## 2. 业务逻辑（可验证的事实）

- ✅ `AsyncPollTransientRetries` 读环境变量 `CANVAS_ASYNC_POLL_TRANSIENT_RETRIES`，非法/≤0→0，上限 `10`（`protocol_runtime.go:22-31`）。
- ✅ `ValidateInterfaceWithRegistry`：空 interfaceType→通过；registry nil/未解析→“接口类型 X 未安装”；`!Enabled` 或有 `UnavailableReason`→不可用；mode 非空且不在 Metadata.Categories→“不支持 X 生成”（`:33-67`）。
- ✅ `RunProtocolAdapterTaskWithPolicy`：`request=ProtocolRequestFromInput`；`taskID=resumedProviderRequestID(ctx)`；`detached=ProtocolDetachedPolling`。无 taskID→先开始（可能即时完成/失败/分离 pending/拿到 ID）；有 taskID（恢复）→若 detached 则 `InitialDelay=0`；最后 `pollDeclarativeTask`（`:92-108`）。
- ✅ `startDeclarativeTask`：幂等键缺失用 UUID；`PrepareProtocolCreateRequest` 先上传再 `BuildCreate` 再校验传输；**text 模式**走 `FinishDeclarativeTextCreate` 直接结束；非 text 用 `ExecuteIdempotentProtocolCreate`（`IdempotentCreateMaxAttempts=3`，仅 HTTP 429/≥500 或瞬态传输错误可重试；退避 `max(attempt*10s, Retry-After)`；仅当 `adapter.Metadata().IdempotentCreate`）；解析 create：创建返回 failed/cancelled→记终态失败；succeeded→尝试即时收口；无 taskID→报错“声明式协议创建请求没有返回任务 ID”；分离式→记录 taskID（`RecordDetachedProviderTask`，nextPollAt=now+15s）并返回 pending（stage 默认 succeeded→`LateResultStage`）（`:110-153,285-326`）。
- ✅ 上传：`MediaUploadAdapter.UploadKinds` 允许的种类，按 `kind+"\x00"+value` 缓存上传结果；写 `protocol.MediaUploadIDKey` 到 metadata；上传失败报“上传参考素材失败”（`:230-282`）。
- ✅ 即时收口 `tryFinishImmediateCreate`：有 taskID 且 adapter 有 Poll 且结果未就绪→不即时完成，转轮询；`FinishProtocolAdapterResult` 返回 `ErrProtocolResultNotReady` 且有 Poll→转轮询；否则完成（`:155-165`）。
- ✅ 轮询 `pollDeclarativeTask`：每轮 `BuildPoll`→执行→`ParsePoll`；状态含新 taskID 则更新；`succeeded` 时若结果未就绪或 `ErrProtocolResultNotReady` 且延迟宽限仍可等（`protocol.LateResultWait`）→继续空 outcome；failed/cancelled→终态失败；分离式→pending（带 stage/queueAhead）；其他→继续（`:167-204`）。
- ✅ 幂等 create 重试：`retryableIdempotentCreate`=HTTP 429 或 ≥500 或瞬态传输；`retryAfterDuration` 取 HTTP Retry-After（`:312-326`）。
- ✅ 文本 create：`FinishDeclarativeTextCreate`：若有流式结果→直接收口；否则解析 create；taskID 可由 `ExtractProviderTaskID` 从 `id/task_id/taskId/request_id/name`（含 `data` 嵌套）抽；failed/cancelled 终态失败；succeeded 或有 Text→收口；否则 pending（`:328-359,386-406`）。
- ✅ `QueryProtocolVideoTask`（一次性查询恢复）：BuildPoll→执行→ParsePoll；succeeded→收口；failed/cancelled→终态失败；pending/processing→返回 `(nil, status, nil)`；其他→“未知状态”错误（`:408-436`）。
- ✅ 执行 HTTP：`ExecuteProtocolBinaryRequestWithConsumer` 校验 spec→编码 body（媒体引用按需下载）→URL→`http.NewRequestWithContext`→Content-Type→spec.Headers→`outbound.ApplyOutboundHeaders`→`ApplyProtocolAuth`；有 consumer→设 `Accept: text/event-stream` 走 `Transport.DoWithConsumer`；否则 `doBinary`（`:438-490`）。
- ✅ 恢复 ID/幂等键优先从 context 取，再走 Lifecycle 端口（`:492-510`）。
- ✅ `recordDetachedTask`：nextPollAt=now+`DetachedProviderPollDelay`(15s)；无 Lifecycle→不记录（静默成功）；`recordAndBuildTerminalFailure`：空消息补“上游返回失败状态”，调 `RecordTerminalFailure`，返回 `TerminalError`（`:512-529`）。
- 🛠️ 与 PR13 冲突：旧 runtime 在 generation 里直接执行 HTTP 与上传/下载，绿地应归 `capability/provider`（协议 adapter 只做纯翻译），编排/调度归 `capability/task` worker；`Legacy` 回退链退役（PR13 distilled 02 §四）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`engine.go:132-154`、`protocol_runtime.go` 自身的取消/恢复、`provider/transport/video.go`（视频查询/恢复可能调用 `QueryProtocolVideoTask`）。
- 下游：`protocol.Adapter`/`MediaUploadAdapter`/`ResultEndpoint`/`AgentAdapter`、`polling`、`outbound`、`kernel`、Lifecycle/Transport 端口。
- 跨域边：**generation 运行时 → provider 协议实现 + 出站 HTTP**；task worker → Engine.Execute → 此 runtime。绿地：provider 提供 `BuildCreate/ParseCreate/BuildPoll/ParsePoll` 纯翻译与执行，task worker 驱动 `generation` 的 `PollState` 状态机。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：create→poll→download 状态语义、即时结果收口、幂等 create 仅对幂等协议重试且最多 3 次、429/5xx/瞬态才重试且尊重 Retry-After、分离式 pending 与 stage、恢复跳过 create、未知状态拒绝、上传去重缓存。
- 反例：**500 行 God runtime** 混合协议调用/HTTP/上传/重试/轮询/恢复/通知/错误翻译，且 `Engine` 依赖 17 个端口；绿地应拆到 provider（翻译+HTTP）、generation/polling（状态机）、task（调度/恢复）。
- 反例：`os.Getenv("CANVAS_ASYNC_POLL_TRANSIENT_RETRIES")` 直接在领域包读环境变量（`:22-31`），违反 G5“capability 禁 os.Getenv”，且策略随进程而变；绿地归 `policysettings`/assembly 配置。
- 反例：恢复/幂等/请求阶段放 context 或 Lifecycle 回调二选一（`:492-510`），语义双源。
- 反例：`recordDetachedTask` 在端口缺失时静默成功，导致“上游已接收但未记录”无法被发现；绿地应 fail-closed/返回错误。
- 反例：直接 `net/http` + `standalone` 兜底（`doBinary`→`standaloneHTTPBinary`）绕过“统一 Fetch 端口”；绿地 internal 禁 `net/http`。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider`（协议 adapter 的纯 Build/Parse + `Fetch` 执行 + 上传）、`capability/generation/polling`（状态迁移/计数/NextPollAt）、`capability/task`（worker 调度、幂等、恢复、下载重试、终态记录）。`capability/generation` 不保留此文件。
- 保留：幂等 create 3 次与退避、分离式 pending/15s 与队列延迟、恢复直 poll、即时结果、未知状态拒绝、上传去重、错误翻译。
- 改变：去除 HTTP/环境变量/context 依赖；端口缺失不静默；`LateResultWait` 宽限与 48h 上限明确归 task 调度；`IdempotentCreateMaxAttempts` 单一来源。
- 最小测试（迁移到 provider/task 后）：幂等 create 仅 429/5xx 重试且最多 3 次；分离式记录 nextPollAt；恢复不重复 create；未知状态报错；上传同素材只传一次；即时 succeeded 收口。

## 6. 证据

- `backend/internal/generation/protocol_runtime.go:22-108` — 环境变量、接口校验、入口。
- `backend/internal/generation/protocol_runtime.go:110-204` — create/poll 主流程。
- `backend/internal/generation/protocol_runtime.go:206-326` — 上传、幂等 create、重试判定。
- `backend/internal/generation/protocol_runtime.go:328-529` — 文本 create、任务 ID 提取、HTTP 执行、恢复/分离/终态。
