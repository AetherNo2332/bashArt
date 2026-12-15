# `errors.go`

> 域：provider · 角色：错误类型别名 + 错误文案/归类的转发门面 · 迁移判断：收敛合并 · 代码量：约 107 行

## 1. 角色（承担什么）

provider 根包对外的“错误语义门面”：用类型别名把 `generation` 的错误类型（`UpstreamError`、`PayloadError`、`HTTPError`、`ResponseDecodeError`、`CircuitOpenError`、`StatePendingError`）挂到 provider 名下，并把上游 payload 失败识别、错误码归一、脱敏明细、用户文案、日志文本等函数逐一转发给 `generation`/`task`。文件头注释给出口径：原始上游错误只进诊断与调用日志；对用户文案按类别归一，不泄露密钥、内部地址或冗长响应体（`errors.go:12-13`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：六个错误类型全部是 `generation.*` 的别名（`errors.go:14-21`），因此 `errors.As(err, &provider.HTTPError{})` 与 `generation.HTTPError` 是同一类型；JSON 字段/错误链语义由 generation 决定。
- ✅ 沿用：稳定错误码取 `taskmod.ContentModerationErrorCode`；审核失败固定文案“内容审核未通过，请修改提示词后重新生成；原任务不能直接重试”（`errors.go:23-30`）；火山语音资源未授权固定文案取 `generation.VolcengineSpeechResourceDeniedMessage`。
- ✅ 沿用：`FailureDetails`/`ResponseBusinessFailure`/`PayloadBusinessFailure` 识别 HTTP 200 体内的业务失败；`NormalizedErrorCode` 归一多种错误码形态；`ErrorDetail`/`ErrorWithDetail`/`AppendErrorDetail` 只提取安全消息字段并拼接；`PayloadErrorCategory`/`PayloadErrorMessage` 归类并给统一文案；`ConnectionError` 把上游提前断连转为核对提示（`errors.go:32-95`）——算法均在 `generation`，本文件不改写。
- ✅ 沿用：`IsContentModerationFailure(value)` 委托 `taskmod.IsContentModerationFailure`，审核判定归 task 域（`errors.go:52-55`）。
- ✅ 沿用：`SafeLogError(err)`：nil → `""`；`errors.As` 命中 `HTTPError` → 仅 `"上游 HTTP %d"`（只留状态码，不带响应体/URL）；其他错误取 `err.Error()` 经 `kernel.TruncateRunes(..., 500)` 截断到 500 字符（`errors.go:97-107`）。
- ❓ 待确认：审核失败文案与 `ContentModerationErrorCode` 的归属分叉（一个在 `task`，一个在 `generation`）说明分类逻辑横跨两域；绿地要选择唯一 owner（建议 `generation` 的失败分类 + task 引 api），不能两处各自维护。

## 3. 连接（谁用它 / 它用什么）

- 上游：provider 各适配器与 `transport` 用这些类型/函数做错误归类与用户文案；调用日志用 `SafeLogError`；调用方还包括 bootstrap/task 对 provider 错误的透传。
- 下游：`generation`（错误类型与全部错误算法）、`task`（审核错误码、审核判定）、`kernel`（runes 截断）。
- 跨域边：`provider → generation`、`provider → task` 双向倒挂：本应 `provider` 只做协议错误解析、`generation/task` 决定分类与文案，如今 provider 根包成了跨域错误的二传手。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：整份文件 20+ 个函数都是一行转发（`return generation.X(...)`），是典型的“薄壳+别名门面”；删掉它业务能力不消失，只会让调用方直接 import `generation`——它存在的唯一意义是避免旧调用方改 import，属于历史兼容负债。别名还让人误以为错误类型属于 provider。
- 反例：错误分类、用户文案、审核判定、日志截断四个职责分别来自 `generation`/`task`/`kernel`，全堆在 provider 根包；`ContentModerationErrorCode` 与 `IsContentModerationFailure` 还跨到 task，形成 `provider → task → provider` 的潜在循环依赖风险（绿地 G2 禁止）。
- 可复用内核：`SafeLogError` 的“HTTP 错误只留状态码、其他错误 500 runes 截断”、`ErrorWithDetail/AppendErrorDetail` 的“只取安全字段、按类别归一用户文案”是必须保留的安全不变量（PR13 要求错误脱敏、错误截断 64KB 的边界由 transport 承担，日志脱敏同源）。

## 5. 绿地重写落点（What if rewriting）

- 落点：错误类型与用户文案归 `capability/generation/api`（或 `generation/` 失败分类子包）；`provider/transport` 只暴露“协议级失败（HTTP 状态/响应体截断/业务失败码提取）”；`task` 的审核错误码放 `capability/task/api`，generation 引 task 的 api（G2 允许）。provider 不再有错误类型别名门面。
- 保留：HTTPError 日志只留状态码；日志文本 500 runes 上限；审核失败不可直接重试的文案与稳定码；HTTP 200 业务失败的识别；提前断连的核对提示。
- 改变：删除别名转发层；错误按域归位；“原始错误只进日志、用户只看归类文案”的原则写进 `api/errors.go` 的映射，而不是散在适配器。
- 最小测试点：`SafeLogError` 对 HTTPError 不泄露 body/URL；超长错误截到 500 runes；业务失败识别矩阵；审核失败文案与码一致。

## 6. 证据

- `backend/internal/provider/errors.go:12-21` — 脱敏口径注释与六个类型别名。
- `backend/internal/provider/errors.go:23-30` — 审核错误码/文案与火山语音提示。
- `backend/internal/provider/errors.go:32-95` — 全部错误识别/归类/文案转发。
- `backend/internal/provider/errors.go:97-107` — `SafeLogError` 的状态码-only 与 500 runes 截断。
- `backend/internal/provider/errors.go:7-9` — 反向 import `generation`/`kernel`/`task`。
- `backend/internal/provider/transport/call_log.go` — 调用日志侧对错误文本的使用（见该文件 L2）。
