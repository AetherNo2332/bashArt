# `submission.go`

> 域：generation · 角色：上游提交失败的“明确拒绝”判定（用于退款 vs uncertain）· 迁移判断：保留并重写 · 代码量：约 21 行（非空）

## 1. 角色（承担什么）

`ProviderRejectedSubmission(err)` 判断一次上游提交错误是否表示“供应商明确拒绝、未接单”——只对 4xx 成立，且排除仍可能已产生费用的 `408 Request Timeout`、`425 Too Early`、`429 Too Many Requests`；非 `HTTPError` 一律 false。它服务于计费终态裁定（PR13 distilled：准备失败若未触达上游退款，否则 uncertain）。

## 2. 业务逻辑（可验证的事实）

- ✅ 仅 `errors.As(err, &HTTPError)` 才继续；否则 false（超时/断线/未知错误不视为明确拒绝）（`submission.go:10-27`）。
- ✅ `408/425/429` → false（仍可能已被上游接受/计费）；其余 `400 ≤ status < 500` → true；5xx/其他 → false（`:16-24`）。
- ✅ 这是“退款资格”的保守边界：只有明确拒绝才可退款，其余走 uncertain（需要人工/对账）。
- ❓ `HTTPError` 是 value 类型（`var upstream HTTPError`），若调用方用指针包装（`*HTTPError`）则 `errors.As` 也能匹配（实现了 error 的值类型可被 `*T` 匹配？`errors.As` 目标为 `*HTTPError` 会匹配 `HTTPError` 值或可赋值的类型；旧实现返回 value），需确认所有错误构造为值。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧 `creationplatform/application/generation_errors.go` 等提交/计费路径（grep 在当前快照未见外部直接调用 `ProviderRejectedSubmission`，可能经别名或已迁入 task 逻辑）；`task/application/provider_recovery.go`、`worker_result.go` 的计费裁定语义对应。
- 下游：`HTTPError`（本包 errors.go）。
- 跨域边：**generation 提交错误 → billing 退款/uncertain 裁定**；绿地：provider 给出结构化 `SubmissionOutcome{Rejected, Uncertain}`，由 `capability/task` 与 `billing` 裁定；不要把“是否退款”写进 generation。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：**极重要的边界**——`429/425/408` 不能当明确拒绝，5xx 不能，超时/断线不能；只有其余 4xx 才可退款。这是旧仓防“上游已接单却退款”的精度内核，必须沿用。
- 反例：用 `HTTPError` 的 status 直接判断，没有独立的 outcome 枚举；调用方必须知道 generation 的错误类型；绿地应由 provider 明确给出 `Rejected`/`Uncertain` 结果（Gen2 端口不吞失败语义）。
- 反例：本文件只有 21 行却把关键计费语义散落在 generation 根；绿地归 `submission`（或 billing 裁定输入）并配负例测试。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission`（`SubmissionOutcome` 分类）或 `capability/provider`（`SubmitResult`）+ `capability/task`/`billing` 的终态裁定消费；`api` 暴露 `ProviderRejected(err) bool` 语义。
- 保留：408/425/429 与 5xx/超时/断线都不算明确拒绝；只有其余 4xx 算。
- 改变：以结构化 outcome 替代对 `HTTPError` 类型的判断；补全“上游是否已接单”的过程状态（DispatchState）协同。
- 最小测试：400/401/403/404/422→rejected；408/425/429→false；500/502/524→false；非 HTTP 错误→false；退款/uncertain 表驱动（与 billing 裁定联测）。

## 6. 证据

- `backend/internal/generation/submission.go:10-27` — 判定逻辑。
- 圣经：PR13 `docs/distilled/02-task-generation-models.md` §二.5（计费终态裁定矩阵）、PR13 `docs/greenfield/04-slice2-w1bc-spec.md` §2.1（失败上游响应触发自动退款与 40m 门槛）。
