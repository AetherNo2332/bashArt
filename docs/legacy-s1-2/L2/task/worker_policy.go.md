# `worker_policy.go`

> 域：task · 角色：执行超时策略与进度语义 · 迁移判断：收敛合并 · 代码量：约 43 行

## 1. 角色（承担什么）

按任务类型把运行策略换算成执行墙钟，并声明哪些类型的进度必须由上游返回（不能本地编百分比）。

## 2. 业务逻辑（可验证的事实）

- ✅ `ExecutionTimeoutWithPolicy`：`canvas_video`/`video_` → `max(VideoTimeoutMinutes, 5m)`；`canvas_image`→ImageTimeoutMinutes；`canvas_audio`→AudioTimeoutMinutes；`canvas_text`→TextTimeoutMinutes；`TaskTypeTimelineTranscription`→20m；`TaskTypeTimelineRender`→60m；默认 DefaultTimeoutMinutes（`worker_policy.go:13-32`）。
- ✅ `UsesUpstreamReportedProgress`：仅 `canvas_image`、`canvas_video`、`video_*`（`:35-37`）。
- ✅ `TimeoutMessage`：视频/图片/其它三类提示（`:40-48`）。
- 与 `application/worker_polling.go:119-142` 的 `ExecutionTimeout` 是两份几乎相同的实现（后者还含 Agent 单步超时）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/worker_polling.go` 用 `ExecutionTimeout` 平行实现；下游：`platform.RuntimeTaskPolicy`、model。跨域边：task execution → policysettings 超时配置。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：超时公式在顶层与 application 各一份（`worker_policy.go` vs `worker_polling.go:119-142`），典型的双轨膨胀；`platform.RuntimeTaskPolicy` 类型渗入 task 让 task 不能脱离平台配置编译。内核：视频至少 5m、时间线 20m/60m、进度以上游为准（防伪进度）是边界精度。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/execution/internal/timeouts.go`：只接受 task 自己的 `Timeouts` 小结构（由 policysettings api 适配）；删除双实现；`UsesUpstreamReportedProgress` 作为执行层纯函数保留（执行进度更新用）。最小测试：video 2m 配置仍给 5m；timeline 两值；agent 单步覆盖。

## 6. 证据

`backend/internal/task/worker_policy.go:13-48`；平行实现 `backend/internal/task/application/worker_polling.go:115-142`；阈值 `PR13 docs/distilled/02-task-generation-models.md:27`。
