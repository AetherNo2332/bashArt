# `polling/errors.go`

> 域：generation · 角色：轮询的稳定错误事实（HTTP/decode/可重试/不可重试/下载耗尽）· 迁移判断：保留并重写 · 代码量：约 74 行（非空）

## 1. 角色（承担什么）

定义 polling 包用于分类的稳定错误事实：`HTTPStatusError`（StatusCode/Status/Body/RetryAfter/Cause）、`ResponseDecodeError`、`RetryableSignal`、`UnretryableSignal`、`DownloadError`。文件头强调：polling 只读协议字段判定“未就绪”，不解析展示文案恢复业务类别（`:1-4`）；也不读 runtime/Service。

## 2. 业务逻辑（可验证的事实）

- ✅ `HTTPStatusError` 携带状态码、响应体、Retry-After 与原始 cause；`Error()` 优先 cause/Status/`provider HTTP N`（`polling/errors.go:14-32`）。
- ✅ `ResponseDecodeError` 表示响应体损坏（非法 JSON/截断），连续超限后放弃（`:34-46`）。
- ✅ `RetryableSignal`（调用方已判定可重试，如渠道熔断/槽位临时降级）与 `UnretryableSignal`（已接管/不可重试）优先于传输层启发式分类（`:48-75`）。
- ✅ `DownloadError` 表示结果下载重试耗尽，轮询遇到它不再重试；文案带 taskID（`:77-90`）。
- ❓ 错误类型都导出但 `Error` 不返回业务文案，只作分类事实；绿地 polling 纯状态机不需要这些 HTTP 类型（由 provider 适配为 `PollObservation`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`polling/poll.go` 的分类逻辑、`protocol_result.go:86-101`（`TranslatePollError` 把 generation 的 `HTTPError/ResponseDecodeError/CircuitOpenError` 映射为这些事实）、`task/application/video_poll_policy.go` 等。
- 下游：仅 stdlib（fmt/strings/time）。
- 跨域边：provider/transport 的错误 → generation `TranslatePollError` → polling 分类；绿地 provider 把 HTTP 结果转成 `PollObservation{NotFound,Malformed,Done}`，generation 的 `polling` 只做状态转移，不再持有 HTTP 错误类型。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：“调用方信号优先于启发式”“下载耗尽不可再轮询”“decode 损坏单独计数”这些分类语义要保留。
- 反例：polling 包认识 HTTP 状态/响应体（`HTTPStatusError.Body`）与 RetryAfter，所谓“纯轮询归属”仍与 HTTP 强耦合；绿地 polling 纯状态机只接收分类后的 observation（greenfield `PollObservation`）。
- 反例：`RetryableSignal/UnretryableSignal` 依赖 `errors.As` 的包装链，调用方必须知道包装层级；绿地显式 error kind。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/polling`（纯状态机已接收 `PollObservation`，见 greenfield `api.PollObservation`）；HTTP 错误分类/Retry-After 归 `capability/provider`。
- 保留：decode 损坏/未命中/临时错误/终态的信号语义（映射为 observation 分类与计数器）。
- 改变：不把 HTTP 类型带进 generation；不依赖错误包装链；`DownloadError` 属于 provider 下载重试，移出。
- 最小测试：连续 malformed 达到 3 放弃；notFound 连续 3 放弃；成功重置计数；download 耗尽不再轮询（迁移 `poll_test.go` 的对应断言）。

## 6. 证据

- `backend/internal/generation/polling/errors.go:14-90` — 五类错误事实。
- 映射来源：`backend/internal/generation/protocol_result.go:86-101`。
- 相关测试：`backend/internal/generation/polling/poll_test.go`。
