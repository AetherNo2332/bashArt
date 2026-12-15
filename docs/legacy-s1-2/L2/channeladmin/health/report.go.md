# `health/report.go`

> 域：channeladmin（health 子包） · 角色：渠道模型健康报告纯计算（24h/7d 成功率、P95、最近 10 次） · 迁移判断：保留并重写（非 W1；若保留作纯读模型） · 代码量：约 119 行

## 1. 角色（承担什么）

把调用日志 `[]model.ApiCallLog` 聚合成 `AdminChannelModelHealthReport`：按 `(ChannelID, Model)` 分组，算 24h 请求/成功/失败、24h/7d 成功率、24h P95 耗时、最近 10 次结果序列（时间正序，最右最新）、最近失败时间与错误码、最近调用时间；输出按 `(ChannelID, ModelKey)` 排序。纯函数 `BuildReport(logs, now)`，不碰 DB/HTTP。

## 2. 业务逻辑（可验证的事实）

- ✅ 输入约定（注释 39）：`logs` 必须**按时间倒序**（最新在前）；`now` 由调用方给（UTC）。`adminModelHealthRecentLimit = 10`（12）。
- ✅ 分组键 `availabilityKey{channelID, modelKey}`（14）；`log.ChannelID` / `log.Model` 直接作 key（未 trim/未归一）。
- ✅ 统计规则（40-101）：
  - `Requests7d`：所有传入日志（调用方限定 7 天窗口）；成功 = `log.Status == model.ApiCallStatusSucceeded`（`"succeeded"`）；`success7d` 只用于算 7d 成功率；
  - `LastCalledAt`：遍历到的**第一条**日志时间（因倒序 = 最新一次），UTC；
  - `RecentResults`：按倒序遍历取前 10 条 success 布尔，最后**反转**成时间正序（86-88），最右为最新；
  - `LastFailedAt` / `LastErrorCode`：第一条失败日志（最新失败）的时间（UTC）；错误码取 `firstNonEmpty(log.ErrorCode, statusCodeErrorCode(log.StatusCode))`，后者为 `"HTTP <StatusCode>"`（>0 时）；
  - 24h 子集：`CreatedAt >= now.Add(-24*time.Hour)` 的日志计入 `Requests24h`、`Succeeded24h`/`Failed24h`、`durations`（用于 P95）；窗口边界按 `Before(dayAgo)` 排除（等于 dayAgo 的算入 24h，72-74）；
  - `SuccessRate24h/7d`：`*float64`，0..1；无样本（total==0）为 `nil`（`optionalFraction`，103-110）；
  - `P95DurationMs24h`：对 24h `DurationMs` 调 `analytics.Percentile(values, 0.95)`（119）；没有样本时由 Percentile 返回（需核对，可能是 0）；
  - `Items` 最终按 `ChannelID` 升序、再 `ModelKey` 升序；`ComputedAt = now`；`Truncated` 由调用方设置（`health/service.go:167`）。
- ✅ 报告结构（15-36）：`AdminChannelModelHealth{ChannelID, ModelKey, Requests24h, Succeeded24h, Failed24h, SuccessRate24h, Requests7d, SuccessRate7d, P95DurationMs24h, RecentResults, LastErrorCode, LastFailedAt, LastCalledAt}`；`AdminChannelModelHealthReport{Items, ComputedAt, Truncated}`。
- ✅ 报告只含 channelID + modelKey，不含渠道名/启用状态；调用方（`health/service.go:83-127`）另做合并。`Truncated` 语义（34-35）：7 天记录超过读取上限时只覆盖最新部分（上限 `logLimit=50000`，`health/service.go:14,167`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`health/service.go:166`（`cachedReport` 调 `BuildReport(logs, now)`）。
- 下游：`model.ApiCallLog`、`model.ApiCallStatusSucceeded`、`analytics.Percentile`、`kernel.FirstNonEmpty`、`strconv`。
- 02 边：`channeladmin(calllog) → health/report`（调用日志读模型）；调用日志表 `api_call_logs` 是 channeladmin 的 `CallLogger`/`CallLogger` 业务所有权（PR13 §1.1 表 `api_call_logs`），健康报告是它的下游读模型。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：依赖「传入日志必须倒序」的隐含契约（注释写明但类型不保）；若调用方 sort 变了结果会错。绿地要么在函数内显式排序（代价小），要么用有序类型/游标查询保证。
- 病灶：`Requests7d` 实际上是「传入日志条数」，7 天窗口靠调用方 SQL 限制；`Truncated` 只说明是否触顶而非真实总数；24h 成功率与 7d 成功率的时间边界取决于 `now`（非 UTC？调用方传 `time.Now().UTC()`）。
- 病灶：按 `channelID + model` 分组会让同一模型在「改过 model key/合并」后分组漂移；P95 对小于 20 样本用插值方法需与 `analytics.Percentile` 口径一致（外部函数）。
- 可复用内核：24h/7d 双窗口、无样本返回 `nil` 而非 0；最近 10 次正序输出；最近失败错误码回退 `"HTTP <code>"`；稳定排序；`Truncated` 显式暴露采样截断；纯计算无 IO 易测。

## 5. 绿地重写落点（What if rewriting）

- 落点：**不在 PR13 §1.1 W1 的 `channeladmin` 子包清单**；W1 先把 `calllog`（写入 + 脱敏）落好，健康报告/聚合可作为后续 `analytics` 读模型或管理端只读 surface 的纯函数。若恢复：放 `capability/channeladmin` 之外的读模型，或 `channeladmin/calllog/internal` 的纯聚合 + `surface/http`；不得直接依赖其它域 repo。
- 必须保留：24h/7d 窗口与阈值、成功率 nil 语义、P95、最近 10 条正序、最近失败错误码回退、稳定排序、Truncated。
- 必须改变：不依赖隐式输入顺序（内部排序或类型保证）；窗口时间由参数传入（可测）；明确 P95 算法与样本量；分组键归一。
- 最小测试点：空日志；仅 24h 外；边界 `now-24h`；失败取最新且错误码回退；最近 10 条顺序；无样本成功率 nil；两渠道排序。

## 6. 证据

- `backend/internal/channeladmin/health/report.go:12-36` — 常量与报告结构。
- `backend/internal/channeladmin/health/report.go:39-101` — 聚合规则（分组、窗口、最近结果反转、失败码、排序）。
- `backend/internal/channeladmin/health/report.go:103-119` — 成功率 nil 与错误码/百分位。
- `backend/internal/channeladmin/health/service.go:14-15,148-170` — 读取上限、7 天窗口与 `Truncated` 设置。
