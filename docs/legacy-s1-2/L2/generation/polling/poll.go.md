# `polling/poll.go`

> 域：generation · 角色：上游异步任务轮询循环（等待/错误分类计数/退避/下载重试）· 迁移判断：保留并重写 · 代码量：约 345 行（非空）

## 1. 角色（承担什么）

generation 的轮询归属：`Run` 循环调用注入的 query 直到完成、不可重试或计数/时间耗尽；`Download` 重试结果下载；`Retryable` 把错误分类为可重试/未就绪；`TaskNotReady` 从 400/404 响应体识别 `task_not_exist/task_not_found`；`IsTransientTransport` 识别连接中断。它不读 CloudAgent runtime 或完整 Service（`:1-3`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 默认值：间隔 `30s`、总超时 `1h`（ctx 无 deadline 时）；`MaxNotFoundMisses=3`、`MaxMalformedResponses=3`、`MaxDownloadTries=3`（`polling/poll.go:16-20,54-75`）。
- ✅ `Run`：先睡 `InitialDelay`（首次可 0），再 query；错误经 `Translate` 适配。`RetryTransient=true`（视频默认）：不可重试→立即返回；malformed 计数达 3 或 notFound 计数达 3→返回；其他可重试错误重置两类计数；首次重试发 `Retrying` 通知，恢复成功发 `Recovered`。成功查询重置 miss/malformed/transient 计数，`nextDelay=Interval`。`outcome.Done`→返回结果（`:105-177`）。
- ✅ `RetryTransient=false`（非视频默认）：只有可重试且非 notFound/malformed、且 `transientFailures < TransientRetryLimit` 才继续；退避 `max(min(interval<<(n-1), 4*interval), Retry-After)`；0 表示保持 fail-fast（`:125-133,46-48`）。
- ✅ `Retryable` 分类：ctx 取消或 `DownloadError`/`UnretryableSignal`→不重试；`RetryableSignal`/malformed/`io.ErrUnexpectedEOF`/`io.ErrClosedPipe`/`DeadlineExceeded`→可重试（非 notFound）；`HTTPStatusError`：`TaskNotReady` 或 404→可重试且 notFound，`408/409/425/429`→可重试非 notFound，其他仅 ≥500 可重试；传输层：`IsTransientTransport`（url/op error 且 EOF/ECONNRESET/ECONNABORTED/EPIPE，Windows 另含 WSA* 与 ERROR_BROKEN_PIPE）或 `net.Error` 的 timeout/temporary（`:202-252,355-365`）。
- ✅ `TaskNotReady` 仅对 400/404 且响应体是 JSON、`error/data/顶层` 的 `code/message/msg/fail_reason` 命中 `task_not_exist/task_not_found/task not exist/task not found`；空体/其他状态不当作未就绪，避免把鉴权/限流/网关故障误判（`:271-296`）。
- ✅ `Download`：最多 3 次；不可重试或耗尽→`DownloadError`；每次间隔 `max(Interval, Retry-After)`（`:179-200`）。
- ✅ 轮询超时：循环后在 `ctx.Err()` 非空时返回其错误，否则返回 `context.DeadlineExceeded`（`:172-176`）。
- 🛠️ **承载方式改判**：旧实现是进程内 sleep 循环（可达 1h），持任务 goroutine/租约；绿地 `capability/generation/polling` 是**可持久化状态机**（greenfield `PollState{NextPollAt, NotFounded/Malformed counters, Interval, Timeout}` + `Observe`），由 task worker 每次 tick 推进，不阻塞、可多实例、重启可续。阈值与计数语义 ✅ 沿用，执行结构 🔁 重写。
- ✅ detached 轮询参数（调用方策略）：`DetachedProviderTaskMaxAge=48h`、基础延迟 `15s`、排队>20→30s、>100→1m、>500→2m（`protocol_result.go:22-57`）。
- ✅ 非视频异步：间隔 `2500ms`、`MaxNotFoundMisses=1`、`MaxDownloadTries=3`、`RetryTransient=false`，临时错误限额由环境变量 `CANVAS_ASYNC_POLL_TRANSIENT_RETRIES`（默认 0，上限 10）决定（`protocol_result.go:76-83`、`protocol_runtime.go:22-31`）。
- ✅ 视频默认：间隔/初始 30s、3/3/3、`RetryTransient=true`、错误翻译器（`protocol_result.go:60-75`；真实默认由 task 的 `DefaultVideoPollPolicy` 提供）。
- ❓ `RetryTransient=false` 与 `TransientRetryLimit` 的交互：限额只对“非 notFound/malformed 的可重试错误”计数；连续 notFound 即使配置了 transient 限额也会立即失败（因为 `if !retry || notFound ... return`）——非视频 `MaxNotFoundMisses=1` 即第一次未命中就失败。绿地状态机需保持这一语义。

## 3. 连接（谁用它 / 它用什么）

- 上游：`protocol_runtime.go:167-204`（声明式轮询调用 `polling.Run`）、`protocol_result.go:137-145,215-222`（视频下载用 `polling.Download`）、`provider/transport/video.go:86,202,288`（内置视频轮询也用 `polling.Run`）、`task/application/video_poll_policy.go`（默认策略）。
- 下游：仅 stdlib + 平台文件 `isTransientSocketError`；`Notify`/`Sleep`/`Translate` 由调用方注入。
- 跨域边：`protocol_result` 提供策略，`provider/transport/video` 与 generation 声明式 runtime 共用此循环；绿地 `generation/polling` 状态机被 `task` worker 调用，provider 只提供一次 query 结果。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：失败计数/重置/上限、notFound 与 malformed 分轨、Transient 退避公式、Retry-After、下载最多 3、TaskNotReady 的 JSON 错误码判定、传输层连接中断识别、`Recovered/Retrying` 通知。
- 反例：**阻塞式循环**最长 1h 且依赖进程存活/ctx 不丢；多实例、重启恢复、租约续期都被绑死在 goroutine 上（与 greenfield “多实例无状态”冲突）。
- 反例：polling 包 import `net/http`、`net`、`net/url`，并直接判断 HTTP 状态与响应体，越过“纯归属”边界；绿地 polling 状态机不感知 HTTP。
- 反例：`RetryTransient` 与 `TransientRetryLimit` 两个开关语义重叠（一个 bool、一个仅在 bool=false 生效的限额），容易配错；绿地以显式策略字段（mode: fail-fast/limited/transient）表达。
- 反例：`protocol_result.go` 默认策略与 `task/application/video_poll_policy.go` 各自构造一份视频策略（视频默认值两处），需统一。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/polling`（greenfield 已有 `Start/Observe`，`PollState` 持久化字段）；`capability/task` worker 负责按 `NextPollAt` 调度与重试；`capability/provider` 负责一次 query 与错误→observation 分类。
- 保留：30s/1h、3/3/3、2500ms/1、detached 48h 与 15s..2m 退避、Transient 退避公式、Retry-After、计数重置与并发上限、notFound/malformed 语义。
- 改变：进程内 sleep 循环 → 持久 `PollState` + `NextPollAt`；由 task 调度，重启/多实例可续；不 import net/http；默认策略单一来源；`TransientRetryLimit` 显式化。
- 最小测试（greenfield 已有部分）：连续 3 次 notFound/malformed 达上限；成功重置；done 返回；超时；malformed 与 notFound 互不累计；非视频 2500ms 与 1 次 miss；断点恢复 `ProviderRequestID!=""` 时 `InitialDelay=0` 直接 Observe。

## 6. 证据

- `backend/internal/generation/polling/poll.go:16-75` — 默认值/策略。
- `backend/internal/generation/polling/poll.go:105-200` — Run 循环与 Download。
- `backend/internal/generation/polling/poll.go:202-365` — 分类、notReady、传输错误。
- `backend/internal/generation/protocol_result.go:19-84` — 策略与常量（48h/15s/2500ms/3 次）。
- 相关测试：`backend/internal/generation/polling/poll_test.go`。
