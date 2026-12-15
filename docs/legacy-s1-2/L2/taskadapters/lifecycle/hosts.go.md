# `lifecycle/hosts.go`

> 域：taskadapters · 角色：task 重试/取消宿主端口适配（回调袋→RetryHost/CancelHost） · 迁移判断：收敛合并 · 代码量：约 131 行

## 1. 角色（承担什么）

把组合根提供的一组能力函数适配成 `task.RetryHost` 与 `task.CancelHost`。文件自述“只做 wire adaptation 与重试/取消宿主协议”，但实际包含渠道判定、逻辑模型状态合并、重试计费上限等规则；是旧 `bootstrap.Host` 回调袋的产物（`backend/internal/taskadapters/lifecycle/hosts.go:1-4`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 重试宿主（`RetryOptions` 11 个函数字段，`:22-38`）：
  - `RequireTaskFeatures`：把 `map[string]any` marshal 成 raw 再调上层（`:49-55`）。
  - `PrepareLogicalRetry`：marshal input→调 `PrepareLogicalRetry(t,raw)`→若返回 raw 非空，用 `logicalmodel.DecodeStateJSON` 解码为 map，**先 `clear(input)` 再回填**；即使 `retryErr != nil` 也先合并再返回该错误（`:56-73`）。
  - `RequireCustomChannels`：取 `input["config"]` 的 `channelId/apiKey/baseUrl/interfaceType`；若 `workflowtools.IsRunningHubInterface(interfaceType)` 或 `channelId != ""` 或 `generation.SystemChannelIDFromBaseURL(baseUrl) != ""` 或 `baseUrl==""` 或 `apiKey==""` → 直接放行；否则才调用 `RequireCustomChannels()`（`:74-84`）。这把“哪些输入算自定义渠道”的规则从任务控制面塞进了 adapter。
  - `CappedRetryBillingOrder`：marshal input→`RetryBillingOrder(user,t,raw)`→再 `ApplyRetryCap(user,t,order)`；上限校验错误原样返回（`:85-95`）。🛠️ 遵守 TSK-02 的修法：`ApplyRetryCap` 读不到记录/`MaxChargeSet==false`/无有效账单必须 fail-closed，不能 `return nil`（PR13 `greenfield/04` §2.1 TSK-02）。
  - `ActiveTaskLimit`、`EnsureProjectActive`、`CheckRetryEligibility`、`Log` 直接透传（`:96-103`）。
- ✅ 取消宿主（`CancelOptions` 7 个函数字段，`:107-124`）：所有方法必须幂等（取消收尾发生在 DB 终态之后）；`FinalizeTextReplay` 在 Replay resolver 为 nil 或返回 nil 时→`taskapp.ErrReplayUnavailable`；`RunWorkerTask` 委托 `RunTask`；`RequestProviderCancellation`/`RefundBilling`/`MarkBillingUncertain` 直接转发（`:126-143`）。
- ✅ 构造：`NewRetryHost`/`NewCancelHost` 只是包一层，无 nil 校验；任一回调缺失会在运行期 nil panic（`RetryOptions` 无 validate）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/task_lifecycle.go:11` 构造两个 host 注入 task 的 Retryer/Canceller（经 `task.RetryHost`/`task.CancelHost` 接口）。
- 下游：`task`（接口）、`task/application`（ReplayService/ErrReplayUnavailable）、`generation`（SystemChannelIDFromBaseURL）、`logicalmodel.DecodeStateJSON`、`tools/workflow.IsRunningHubInterface`、`model.Task/BillingOrder`。
- 跨域边：`task 重试/取消 → lifecycle host → generation/logicalmodel/provider 取消/计费`；task 通过宿主端口回跳组合根。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：`FinalizeTextReplay` 的“未接 replay 即错误”fail-closed；`CappedRetryBillingOrder` 把上限判定放在账单生成之后、返回之前；取消全部幂等的要求。
- 病灶：① 11+7 个函数字段的依赖袋远超 G4 的 ≤4 约束，依赖关系不可见、无法构造期校验；② `Replay func() *ReplayService` 是后置解析（late binding / 后置注入），G4 禁止；③ `RequireCustomChannels` 把渠道策略藏在适配器，且默认放行零散条件易漏；④ 取消/重试的计费与退款承接仍经回调绕回 app，而非由 task 的端口直接表达；⑤ `ApplyRetryCap` 的 fail-closed 必须在 task 内实现，不能靠 adapter 约定。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/task` 内部 `retry`/`cancel` 子域的端口 + `assembly` 注入的窄接口（如 `RetryBilling { Order; Cap }`、`ProviderCancellation`、`ReplayFinalizer` 等）；**不保留** `taskadapters/lifecycle` 包。
- 保留：重试收费上限顺序、逻辑重试状态回填、取消幂等、replay 未接即错误、外部取消/退款/uncertain 三种收尾。
- 必须改变：用 ≤4 方法的窄接口代替函数袋；移除 lazy resolver；把“哪些配置算自定义渠道”移到 `generation`/`provider` 的输入校验；`ApplyRetryCap` 在 task 内 fail-closed；`RefundBilling`/`MarkBillingUncertain` 的 orderID 语义统一为 task 的 billing order 引用。
- 最小测试：同键重试计费只记一次且超上限拒绝；缺账单/无上限记录拒绝；`PrepareLogicalRetry` 错误时仍不丢原错误；replay 缺失返回明确错误；重复取消幂等；取消后 provider cancel/refund/uncertain 各自只调一次。

## 6. 证据

- `backend/internal/taskadapters/lifecycle/hosts.go:22-103` — RetryOptions 与全部方法。
- `backend/internal/taskadapters/lifecycle/hosts.go:74-95` — 自定义渠道规则与重试上限链。
- `backend/internal/taskadapters/lifecycle/hosts.go:107-143` — CancelOptions 与全部方法。
- `backend/internal/task/retry.go:29-41`、`backend/internal/task/cancel.go:13-22` — 被适配的端口。
- 消费：`backend/cmd/server/bootstrap/task_lifecycle.go:11`。
