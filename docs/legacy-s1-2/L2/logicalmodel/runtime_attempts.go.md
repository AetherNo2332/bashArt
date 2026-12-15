# `runtime_attempts.go`

> 域：logicalmodel · 角色：RouteAttempt 生命周期与防重派发 · 迁移判断：保留并重写 · 代码量：约 534 行

## 1. 角色（承担什么）
旧包最重要的运行时文件：在任务执行前创建/复用/恢复 `RouteAttempt`，用 `DispatchState` 四态做派发围栏；失败时切到下一条线路并原子换价；对归档模型的历史任务按快照重试；结束尝试时写终态与不确定态。它是 PR13 `distilled/02` 与 `greenfield/04 §1.2` 明确点名的“防重复派发”内核。

## 2. 业务逻辑（可验证的事实）
- ✅ 创建（`runtime_attempts.go:19-33`）：`ID=ATTEMPT…`、`RouteRun=task.RouteRun`、`AttemptNumber` 递增、`Status="selected"`、`DispatchState="not_sent"`、记录逻辑模型/revision/route/channel model/channel；尝试引用的是**创建时的快照**。
- ✅ 开始/恢复（`runtime_attempts.go:35-65`）按 `(taskID, routeRun)` 取已有尝试，只看最后一条：
  - `not_sent` → 复用该条（不新建、不重复编号）；
  - `accepted`/`submission_unknown` → `recoverSubmittedRouteAttempt`；
  - `rejected_no_job` → 无逻辑模型（直连）则报“上游已拒绝本次请求…”，否则切下一条线路；
  - 无尝试：无逻辑模型 → `CreateDirectAttempt`；否则按任务已选快照解析；解析失败 → 切下一条线路。
- ✅ 恢复语义（`runtime_attempts.go:67-87`）：
  - `ProviderRequestID` 为空且尝试/任务都没有 → 若 `accepted` 报“上游已接受请求，但没有可恢复的任务 ID”；否则报“上一次提交结果不明确，为避免重复扣费已停止自动重发”——均为 `RouteDispatchUncertain`；
  - 任务缺 `ProviderRequestID` 而尝试有 → 回填任务并由 `UpdateTaskProviderState` 持久化；
  - `submission_unknown` 且有 ProviderRequestID → 视为 `accepted` 并保存。
- ✅ 派发围栏（`runtime_attempts.go:89-99`）：仅当本地 `DispatchState=="not_sent"` 时调用存储 `MarkRouteAttemptDispatching`；存储层做条件更新 `WHERE id=? AND dispatch_state='not_sent'`，行数≠1 → 冲突；任何失败都归一为“提交状态未能独占确认，为避免重复扣费已停止自动重发”的 `routeDispatchUncertainError`。成功后置 `Status="dispatching"`、`DispatchState="submission_unknown"`。**过期 worker 无法二次派发**（`repository/logical_models.go:253-263`）。
- ✅ 终态（`runtime_attempts.go:531-558`）：成功 → `Status="succeeded"`、`DispatchState="accepted"`；失败 → `Status="failed"`，`FailureMessage` 截断 1000 rune，`FailureCode` 取 `FailureFacts.Code`；若 `ProviderRequestID!=""` → `accepted`；否则 `SafeRejection==true` → `rejected_no_job`；否则 `submission_unknown`。保存终态失败只记日志（不回滚已提交任务终态）。
- ✅ 失败切线（`runtime_attempts.go:378-424`）：仅当 `LogicalModelID!=""`、尝试非 nil、`DispatchState=="rejected_no_job"`，且错误不是 `context.Canceled/DeadlineExceeded` 时：按失败码标记线路健康并切下一条。阻断规则：
  - `upstream_401`/`upstream_403` → key `channel:<id>`，10 分钟；
  - `upstream_404` → key `channel-model:<id>`，10 分钟；
  - `upstream_429` → key `channel:<id>`，30 秒；若 `FailureFacts.RetryAfter>0` 用其值；
  - 先写本地 map（Redis 不可用降级），若 coordinator 启用则 200ms 超时写分布式 health，失败仅日志。
- ✅ 切线选择（`runtime_attempts.go:287-301,201-239`）：读取 `UserAccess`，排除已尝试 RouteID；在候选内按 `eligibleLogicalRoutes`（只留最高 priority 池）；加权抽取；要求逻辑模型能力匹配；`channel` 策略要求存在价格档；`Defaults` 合并；失败则“当前模型暂时无法满足这组输入和参数”。
- ✅ 切线事务（`runtime_attempts.go:336-376` + `repository/logical_models.go:281-398`）：
  - 先 `validateTaskCapability`、`protectTaskSecrets`；`channel` 策略且已有账单时生成替换订单：幂等键 `route-switch:<taskID>:<routeID>`，**按原订单 `CreatedAt` 计价**（保留分时 Token 规则的时段），`PricedAt=current.CreatedAt`；
  - 存储事务：条件更新任务 `status=running AND route_id=expected`（CAS），同步 `channel_model_id/input_json`；若有账单，锁订单并校验 `validateBillingChargeLimit`（**备用线路报价不得超过原授权上限**）；按 `replacement-reserved` 差额调整账户可用/预留并写流水；更新账单价格、成本快照、参考视频用量、公式 token 等；
  - 错误映射：`ErrInsufficientCredits` → “模型服务价格发生变化，当前积分余额不足”；`ErrBillingChargeLimit` → 409 “备用线路报价超过已批准费用上限，未切换线路；请重新确认生成报价”；其余向上；
  - 事务成功后才更新内存 `task.RouteID/ChannelModelID/InputJSON` 并清空 `ProviderRequestID`。
- ✅ 归档重试（`runtime_attempts.go:426-529`）：模型已归档时**不走公开目录**，必须用任务快照 `LogicalModelID/RevisionID/RouteID/ChannelModelID` 齐全；校验归档状态、revision 归属、线路属于该 revision 且同 channel model 且启用/权重大于 0、渠道模型启用、系统渠道存在；再校验产品与线路能力、channel 价格已配置；任一失败给明确“无法重试”错误。非归档时按当前目录重新解析（可能换到新 revision/线路）。
- ⚠️ `Attempts > 1 && ProviderRequestID == ""` 的判定**不在本文件**：它在 `task/application/provider_submission.go:28-29`，调用 `logicalmodel.NewRouteDispatchUncertain(...)`。逻辑模型只提供错误身份（`runtime_dispatch_error.go`）。
- ✅ `RouteRun` 仅用户主动重试递增：`repository/finance.go:244`（`route_run = route_run + 1`，且仅 failed/cancelled 可重试，`finance.go:223-225`）；租约恢复不递增（`model/models_task.go:54-55` 注释）。

## 3. 连接（谁用它 / 它用什么）
- 上游：`task/application/worker_execution.go:135-137`（`BeginTaskRouteAttempt`，错误为 uncertain 时标记 preparation failure 且“上游未发出”）、`provider_submission.go:28-35`（直连任务创建 attempt 1）、`task` 重试/切线路径；经 `runtime_billing_exports.go:67-109` 导出。
- 下游：`StorePort`（前 32 方法中的 attempt/task/billing/order/route/channel 读写）、`DecryptTaskInputJSON`、`ProtectTaskSecrets`、`EstimateTaskBilling`、`UserAccess`、`FailureFacts`、`Coordinator`、`billing`、`kernel`、`task`。
- 跨域边：`logicalmodel/attempts` 拥有 RouteAttempt 状态机与不确定判定；`task` 拥有 Task 行与终态/计费结算；`billing` 拥有金额与订单（切线差额更新在 store 事务内）；`channeladmin` 拥有渠道启用/价格档；`identity`/`group` 提供访问。

## 4. 反思（旧实现的反面教材或可复用内核）
- **必须保留的内核**：`not_sent → submission_unknown → accepted | rejected_no_job` 四态；条件更新 CAS 的派发围栏；恢复时“有 provider id 才能续、否则显式不确定不重发”；只有 `rejected_no_job && SafeRejection && 非 ctx 取消/超时` 才允许切线；切线保留原授权上限；`route_run` 只手动重试递增；归档重试只走快照。
- 反面 1：业务不变量和基础设施全揉在一个 534 行文件（加锁、redis、日志、HTTP 状态码 `creationConflict(409)`、task 修改），绿地必须按 `attempts`（状态机/纯规则）与 `store`（CAS SQL）分开。
- 反面 2：`runtime_attempts.go:179-198` 直接解密任务输入、解析 JSON 再调 `validateTaskCapability/protectTaskSecrets`（generation/task 职责）；绿地 `logicalmodel/attempts` 不应解密/校验任务载荷，切线应由 `task` 编排、`routing` 返回新候选。
- 反面 3：health 阻断在 `logicalmodel` 里（channel 健康本属于 `channeladmin` 或路由策略），并用本地 map + Redis 200ms 写、读失败 fail-open；绿地应明确健康状态的 owner 与注入端口（如果 W1 需要）。
- 反面 4：失败码是字符串（`upstream_401` 等）与时长硬编码；绿地应 typed code 常量 + 策略表。
- 反面 5：`NextRouteAttemptAfterFailure` 是“尝试 + 切线”混合；`runtime_attempts.go:370` 在替换订单时同时依赖 `taskmod.CapabilityFromTaskType`（反向 import task）。
- 反面 6：`FinishTaskRouteAttempt` 保存失败只日志；终态与 attempt 可能短暂不一致，绿地需给出对账/重试语义（至少可观测）。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/attempts/`：`attempts.go` 门面（`Start/Advance/Recover` 等 ≤3 导出方法）+ `internal/` 纯状态机（四态迁移、终态推导、uncertain 判定、`Attempts>1 && ProviderRequestID==""` 规则）；`store/` 实现条件更新 `WHERE dispatch_state='not_sent'` 与 `(task_id, route_run, attempt_number)` 唯一及 CAS 切线事务；路由健康与切线候选交 `routing`。
- 要保留的语义（全部列在上）：四态、恢复、CAS、终态映射、失败码→阻断时长、原授权上限、`RouteRun` 语义、归档快照重试。
- 必须改变的做法：attempts 不 import `task`/`billing`/`channeladmin` 具体实现；不解析任务密文；不在领域包写 `log`；时间/随机/健康经端口注入；`RouteRun` 递增只由 `task` 用户重试触发，attempts 只读。
- 最小测试点（负例优先）：
  - 两个 worker 同时对同一 `not_sent` 调 `MarkDispatching`，仅一个成功，另一个得到 `ErrRouteDispatchUncertain`；
  - `attempts=2, providerRequestID=""` → 不确定错误，不得发上游；
  - `submission_unknown + provider id` → 恢复为 accepted 且不重发；
  - `accepted + 无 provider id` → 不确定；
  - `rejected_no_job + SafeRejection` → 切线；`ctx canceled` 不切线；
  - 切线替换价超原上限 → 拒绝且不切；余额不足 → 拒绝；
  - 归档任务重试：缺任一只读快照字段/线路失效 → 明确失败；有效快照 → 成功；
  - `route_run` 恢复不递增，用户重试递增 1。

## 6. 证据
- `backend/internal/logicalmodel/runtime_attempts.go:19-99` — 创建/开始/恢复/派发围栏。
- `backend/internal/logicalmodel/runtime_attempts.go:178-239,287-301` — 切线选择与候选。
- `backend/internal/logicalmodel/runtime_attempts.go:336-424` — 切线事务、错误映射、失败码阻断。
- `backend/internal/logicalmodel/runtime_attempts.go:426-558` — 归档重试与终态。
- `backend/internal/repository/logical_models.go:253-263` — `MarkRouteAttemptDispatching` 条件更新 CAS。
- `backend/internal/repository/logical_models.go:281-398` — `SwitchTaskLogicalRoute` 事务与授权上限。
- `backend/internal/repository/finance.go:223-244` — 用户重试才 `route_run + 1`。
- `backend/internal/task/application/provider_submission.go:28-35` — `Attempts > 1 && ProviderRequestID == ""` 判定在 task。
- `backend/internal/task/application/worker_execution.go:135-137` — 调用与不确定错误的处理。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.2；`PR13 docs/distilled/02-task-generation-models.md` 二.2/五。
