# `errors.go`

> 域：generation · 角色：上游错误的分类、脱敏文案与上下文事实 · 迁移判断：保留并重写 · 代码量：约 407 行（非空）

## 1. 角色（承担什么）

定义上游失败的稳定错误事实：`HTTPError`（含状态码/Retry-After）、`PayloadError`、`ResponseDecodeError`、`CircuitOpenError`、`StatePendingError`；把上游 JSON 里的业务失败与错误码抽出来；生成对用户安全的文案（脱敏、截断），并承载 request-kind/submission-key/resumed-provider-id 的 context 事实。

## 2. 业务逻辑（可验证的事实）

- ✅ `HTTPError.Error()` 分类：`400/422` 追加安全的上游明细；`401/403` 若命中火山语音 `requested resource not granted` 返回固定开通指引；`524` 特意提示“可能仍在执行并产生费用，请勿立即重试”；`402` 余额不足；`404` 模型/接口不存在；`408/504` 超时；`429` 频控或额度；`>=500` 暂时不可用（`errors.go:59-97`）。
- ✅ `ErrorDetail`：从 JSON 的 `error/message/msg/detail` 抽消息；丢弃 HTML/JSON 片段；命中余额、密钥、令牌、stack trace、prompt、URL 等敏感模式即返回空；最后 `redact.UserText` 并压成 `1500` runes（`errors.go:196-210`）。
- ✅ `ParseRetryAfter` 支持整数秒或 HTTP-date，过去时间返回 0（`errors.go:181-194`）。
- ✅ `PayloadErrorCategory` 把上游正文归类：真人形象/敏感内容、安全审核、工具消息不匹配、额度不足、模型无权限、思考模式不支持强制 `tool_choice`、参数非法（`errors.go:247-270`）。
- ✅ `ResponseBusinessFailure` 能逐帧扫描多帧 JSON；`BusinessFailure` 识别 `error` 对象、非零 `code`（`0/success/succeeded/ok` 视为成功，火山 `10000+success` 例外）与 `task_status in {failed,failure,error,expired}`（`errors.go:316-394`）。
- ✅ `FailureDetails` 取 `error/data/顶层` 的首个 `code` 与 `message/msg/fail_reason`，消息截 `500` runes；`NormalizedErrorCode` 截 `80` runes（`errors.go:291-314,396-423`）。
- ✅ `ConnectionError` 把 `io.EOF/ErrUnexpectedEOF` 转成“连接提前关闭，请先核对上游任务与扣费再重试”（`errors.go:173-179`）。`StatePendingError` 区分“仍在排队/生成（Detached）”与“状态尚未同步”，携带 `PollDelay/Stage`（`errors.go:107-123`）。
- ✅ `IsContentModerationFailure` 以 `sensitive_words_detected` 判定；`UserFacingErrorMessage` 对取消/超时/AppError/HTTPError 给稳定文案，其余给“连接模型服务失败”（`errors.go:425-450`）。
- ❓ context 里的 `WithRequestKind/WithSubmissionKey/WithResumedProviderRequestID` 是进程内传递协议事实；语义可保留（请求阶段/幂等键/恢复 ID），承载方式应改为显式参数（`errors.go:131-171`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`protocol_runtime`、`protocol_result`、`polling` 错误翻译、`provider` 错误映射（`provider/errors.go` 等）、`task` 执行/取消对账都依赖这些错误事实。
- 下游：`kernel.AppError`/`BadAuthRequest`、`redact.UserText`、`outbound`（`HTTPError` 由下载路径构造）。
- 跨域边：`generation` 的错误事实 → `provider`（HTTP 分类）→ `task`（终态/计费裁定）；`errors.go` 是“上游失败语义不吞”的旧实现核心，绿地应由 `capability/provider` 产出稳定错误、`capability/generation` 归类、`task` 裁定。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：脱敏/截断/分类矩阵是旧仓线上打磨的结果，尤其 `524` 提示与 `4xx rejection` 的区分（配合 `submission.go`）直接影响“退款 vs uncertain”。
- **错误按文本子串分类**（`containsAny("quota","insufficient",...)`）会误伤/漏判多语言上游；绿地应在 provider 适配器边界用结构化错误码映射，文本兜底仅作审计。
- **context 透传执行事实**（request kind/submission key/resumed id）违反无全局/显式依赖纪律，且与 `WithExecution` 的第二套 context 事实重叠（`execution_context.go`）；绿地改成 `RequestContext` 值参数（含 TaskID/TraceID/RequestKind/SubmissionKey/ProviderRequestID）。
- 错误文案里带 `上游：...` 与 `redact.UserText` 属于展示层，绿地可归 `foundation/redact` + provider 错误适配，避免 generation 直接依赖 `redact`（G2 允许 foundation，但职责应在适配层）。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/api/errors.go`（sentinel：`ErrCapabilityUnsupported`、`ErrCapabilityUnavailable`、`ErrProviderPending` 等）+ `capability/provider` 的错误映射（HTTP→结构化 code/retry-after/uncertainty）+ `foundation/redact`。
- 保留：状态码→用户文案矩阵、脱敏规则、1500/500/80 截断、524 特殊提示、多帧 JSON 业务失败识别。
- 改变：不把 `requestKind` 等放 context；分类以结构化 code 优先；`HTTPError` 的定义下沉到 provider/protocol，generation 只保留能力/轮询语义错误。
- 最小测试：524 文案与“不得立即重试”标记；含 `sk-xxx`/`authorization`/`<html>` 的正文被剔除；`PayloadBusinessFailure` 识别 `task_status=failed` 与火山 `10000` 成功；Retry-After 两种格式。

## 6. 证据

- `backend/internal/generation/errors.go:20-123` — 常量、敏感模式、HTTPError/StatePendingError。
- `backend/internal/generation/errors.go:131-270` — context 事实、Retry-After、ErrorDetail、分类。
- `backend/internal/generation/errors.go:291-450` — 业务失败识别、错误码/截断、用户文案。
- 相关测试：`backend/internal/generation/errors_progress_test.go`。
