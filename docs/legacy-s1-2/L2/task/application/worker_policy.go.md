# `application/worker_policy.go`

> 域：task · 角色：执行前功能/渠道策略复查（已提交任务保留轮询） · 迁移判断：收敛合并 · 代码量：约 55 行

## 1. 角色（承担什么）

领取任务后、真正调用上游前的复查：功能开关是否仍开、自定义渠道是否仍允许；已提交的任务不因开关关闭而中断轮询/结果保存。

## 2. 业务逻辑（可验证的事实）

- ✅ `enforceClaimedTaskFeaturePolicy`：仅当 `ProviderRequestID==""` 且 PollStage 不是 accepted/poll 时 `RequireFeatures`；失败→读 RouteAttempts，若任一 attempt `accepted`/`submission_unknown` 则不处理（保持原轮询/结果路径）；否则 `uncertain = BillingReview(...)`，若 `len(attempts)==0 && RouteRun<=1 && Attempts>1` 也 uncertain → `MarkPreparationFailure("功能暂未开放", …, uncertain, "功能已关闭，上游请求未发出")`（`worker_policy.go:9-37`）。
- ✅ `enforceClaimedTaskChannelPolicy`：`RequireCustomChannels` 失败→同样查 attempts；`uncertain = readErr!=nil || ProviderRequestID!="" || BillingReview`，attempt accepted/unknown 也 uncertain，无 attempts 且旧任务（RouteRun<=1,Attempts>1）也 uncertain → `MarkPreparationFailure("渠道不可用", …, "自定义渠道已关闭，上游请求未发出")`（`:39-57`）。

## 3. 连接（谁用它 / 它用什么）

上游：`worker_execution.go:88-93`；下游：`effects.RequireFeatures/RequireCustomChannels/BillingReview`、`store.RouteAttempts`、`terminal.MarkPreparationFailure`。跨域边：task execution → policysettings（功能）、billing（review）。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：复查不粗暴打断“已提交上游”的任务（可能已在生成/已扣费），只有未提交的可退款；旧任务无 attempt 记录时保守判 uncertain（防丢已提交费用）。问题：`RequireCustomChannels` 的自定义渠道是 W1 延后能力；规则与 `dispatchClaimed` 准备失败逻辑重复；依赖 attempts 读模型（logicalmodel 表）穿进 task。

## 5. 绿地重写落点（What if rewriting）

规则纯函数化：输入（providerRequestID, pollStage, attempts summary, routeRun, attemptsCount, billingReview）→ `submitted / not_submitted(reason)`；`execution` 据此决定 FailClaimed（uncertain/refund）或继续轮询。`RequireFeatures` 作为注入的 `PolicyGate` 端口；删除自定义渠道分支。

## 6. 证据

`backend/internal/task/application/worker_policy.go:9-37,39-57`；调用 `worker_execution.go:88-93`。
