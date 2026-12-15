# `application/video_poll_policy.go`

> 域：task · 角色：视频轮询策略与错误翻译 · 迁移判断：收敛合并 · 代码量：约 54 行

## 1. 角色（承担什么）

构造视频任务的 provider 轮询策略并翻译错误：复用 generation/polling 常量与类型，把 task 侧 `MediaRecoveryError`、HTTPError、ResponseDecodeError、CircuitOpenError、渠道槽失败映射成 polling 信号。

## 2. 业务逻辑（可验证的事实）

- ✅ `VideoPollPolicy`：InitialDelay/Interval=`polling.DefaultInterval`、MaxNotFoundMisses=3、MaxMalformedResponses=3、MaxDownloadTries=3、RetryTransient=true、Sleep=SleepContext、Notify=notifyVideoPollEvent（`application/video_poll_policy.go:14-28`）。
- ✅ `translateVideoPollError`：`*MediaRecoveryError`→`UnretryableSignal`（已出作品但保存失败不能当轮到失败）；`provider.HTTPError`→`HTTPStatusError`（带 status/body/RetryAfter）；`provider.ResponseDecodeError`→`polling.ResponseDecodeError`；`provider.CircuitOpenError`→`RetryableSignal`；`channelSlotFailure(err)`→`RetryableSignal`；其他原样（`:30-51`）。
- ✅ `notifyVideoPollEvent`：取执行元数据里的 Lifecycle.NotifyPoll；缺上下文/回调静默（`:53-59`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/generation_ports.go:141-146`（DefaultVideoPollPolicy）与 `application/worker_polling.go`；下游：`generation/polling`（默认常量）、`provider` 错误类型、`generation.ExecutionFromContext`。跨域边：task → generation/polling/provider。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：一类关键分类——`MediaRecoveryError` 必须 Unretryable（停止对已出结果任务继续创建/轮询、转保存恢复）；HTTP 状态错误携带 RetryAfter；熔断/渠道槽是可重试信号。问题：轮询策略/错误翻译属于 generation/polling 能力，却在 task application；`DefaultInterval` 等阈值随 generation 域走，task 不能独立定阈值（旧 `polling.Run` 默认 30s/1h、2500ms 等）。

## 5. 绿地重写落点（What if rewriting）

迁 `capability/generation/polling`：轮询策略由 generation 的调用方配置；task `execution` 只给 `execution_timeout` 与“已出结果不再重派”的判定。保留错误分类语义（MediaRecoveryError→Unretryable；429/5xx→可重试；4xx→不可）在 provider/generation 的 error taxonomy。

## 6. 证据

`backend/internal/task/application/video_poll_policy.go:14-59`；`PR13 docs/distilled/02-task-generation-models.md:28`（polling 默认 30s/1h、MaxNotFoundMisses=3 等）。
