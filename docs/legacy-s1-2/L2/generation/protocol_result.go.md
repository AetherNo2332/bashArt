# `protocol_result.go`

> 域：generation · 角色：轮询策略常量、分离式延迟、结果下载与输出归一 · 迁移判断：保留并重写 · 代码量：约 310 行（非空）

## 1. 角色（承担什么）

声明式协议结果的收口：给默认轮询策略（视频 30s/3/3/3，非视频 2500ms/1/3、Transient 限额）；判定分离式轮询与排队延迟；把 `protocol.Result` 归一为任务输出（文本或图片/视频/音频 media，下载 dataURL 或按 `ResultEndpoint` 拉取清单/二进制）；错误翻译与兜底 HTTP（SSRF 校验、5m 超时、64MB 上限）。

## 2. 业务逻辑（可验证的事实）

- ✅ 常量：HTTP 超时 `5m`、响应上限 `64MiB`、分离任务最长 `48h`、基础轮询延迟 `15s`、幂等创建最多 `3` 次；`ErrProtocolResultNotReady` 表示完成但清单无媒体地址（`protocol_result.go:19-28`）。
- ✅ `ProtocolDetachedPolling(adapter, mode)`：仅当 adapter `DetachedPolling` 且 mode 为 video/image（`：30-33`）。
- ✅ `DetachedProtocolPending(taskID, stage, queueAhead)` → `StatePendingError{Detached:true, Stage（截 120 runes）, PollDelay}`；`DetachedPollDelay`：queueAhead >500→2m，>100→1m，>20→30s，否则 15s（`:35-57`）。
- ✅ `DeclarativePollPolicy`：视频→若注入 Lifecycle 用 `DefaultVideoPollPolicy()`，否则 30s/3/3/3/RetryTransient=true；非视频→`2500ms`、`MaxNotFoundMisses=1`、`MaxDownloadTries=3`、`TransientRetryLimit=asyncTransientRetries`（`:59-84`）。
- ✅ `TranslatePollError`：`HTTPError→polling.HTTPStatusError`；`ResponseDecodeError→polling.ResponseDecodeError`；`CircuitOpenError→polling.RetryableSignal`；其余原样（`:86-101`）。
- ✅ 结果收口：有输出→直接 `FinishProtocolResult`；否则若有 `ResultEndpoint`→`BuildResult` 下载（`polling.Download` 仅视频，最多 3 次；其他一次）；空内容报错；`application/json`/`+json`→解析清单（`ParsePoll`，failed/cancelled→终态失败；无输出→`ErrProtocolResultNotReady`；解析相对 URL→`FinishProtocolResult`）；非 JSON→包装为 dataURL 结果（按 mode 放 Images/Videos/Audios）；未知 mode 报错（`:103-182`）。
- ✅ `FinishProtocolResult`：nil 结果报错；text→`TextResultOutput`；media→`ResultMediaReferences`；有 Lifecycle 则先尝试 `RecoverProtocolMedia`（已接管→返回，成功时附 usage）；否则逐个下载（视频走 `polling.Download`）→`MediaResultOutput`；下载失败直接返回（`:184-222`）。
- ✅ 媒体下载：`ProtocolMediaBytes` 最多 3 次，间隔 1s、2s（与视频 `polling.Download` 独立），仅 `protocol.RetryableMediaDownload` 才重试；`DataURL` 直接解码；URL 走 `downloadExternalBinary`（同源带 Auth）；空 URL 报错（`:224-256`）。
- ✅ 兜底 `standaloneHTTPBinary`：每次 `outbound.ValidateOutboundURL`（SSRF）、默认头、超时取 min(5m, ctx deadline)、读 `64MiB+1` 判超限、非 2xx→`HTTPError`（含 RetryAfter）、连接 EOF→`ConnectionError`（`:280-312`）。
- ✅ `decodeJSONResponse`：MIME 非 JSON 且内容非合法 JSON→`ResponseDecodeError`；`PayloadBusinessFailure` 或 `error.message`→`PayloadError`（`:314-331`）。
- ✅ `DetachedProviderTaskMaxAge=48h` 是任务分离回查的最大年龄；实际 `DefaultVideoPollPolicy` 在 `task/application/video_poll_policy.go` 定义（需与 48h 对齐）。
- ❓ 非视频 `MaxMalformedResponses` 未设置→`polling.Normalize` 补 3；即非视频默认 malformed 3 次、notFound 1 次；`TransientRetryLimit` 默认来自环境变量。

## 3. 连接（谁用它 / 它用什么）

- 上游：`protocol_runtime.go`（`DeclarativePollPolicy/FinishProtocolAdapterResult/FinishProtocolResult/downloadExternalBinary`）、`queryProtocolVideoTask`（一次性查询）、`polling`（Download/Run）。
- 下游：`protocol.Result/ResultEndpoint/ResultMediaReferences/MediaResultOutput/TextResultOutput`、`outbound`、`polling`、`kernel`。
- 跨域边：协议结果 → 任务输出/资产持久化（经 Lifecycle/MediaPersister）；**generation 直接做下载 HTTP** 是旧结构；绿地下载由 `capability/provider` 执行，generation 只做结果状态/事件。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：轮询默认策略与常量、分离式排队延迟分段、结果就绪判定、清单→媒体引用、下载重试与 SSRF/64MB/5m 兜底、错误翻译。
- 反例：**generation 里直接 new `http.Request` + 兜底 HTTP 客户端**（`standaloneHTTPBinary`），与“出站只能经注入 `Fetch/Transport`”的绿地纪律冲突；且 `outbound.ValidateOutboundURL` 兜底是安全底线，不能散落在领域包。
- 反例：结果下载有 3 套重试（`polling.Download` 视频、`ProtocolMediaBytes` 3 次 1s/2s、`ExecuteIdempotentProtocolCreate` 3 次），策略分散易不一致。
- 反例：`DeclarativePollPolicy` 视频默认“若 Lifecycle 注入则问它”，使默认规则在 task 与 generation 两处（`task/application/video_poll_policy.go`）。
- 反例：结果 JSON 清单被再次 `ParsePoll` 复用，语义上“结果清单”与“poll 状态”耦合。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/polling`（默认策略常量/状态机，`2500ms/1/3`、30s/1h/3/3/3）；`capability/task`（调度、下载重试与最终输出写回）；`capability/provider`（结果清单解析/下载/HTTP 兜底/SSRF）；`capability/generation` 不含 `net/http`。
- 保留：48h/15s..2m、64MiB、5m、3 次、`ErrProtocolResultNotReady`、`TranslatePollError` 语义（改为 observation 分类）。
- 改变：下载/HTTP 全移 provider；重试策略单一（按 capability 声明）；默认策略单来源；视频/非视频差异数据化。
- 最小测试：分离延迟分段；非视频 2500ms/1；视频 30s/1h；下载 3 次后报错；响应超 64MiB 拒绝；非 JSON 拒绝；JSON 清单失败/无媒体就绪处理。

## 6. 证据

- `backend/internal/generation/protocol_result.go:19-101` — 常量、分离、默认策略、翻译。
- `backend/internal/generation/protocol_result.go:103-222` — 结果下载与收口。
- `backend/internal/generation/protocol_result.go:224-331` — 媒体下载、兜底 HTTP、JSON 解码。
