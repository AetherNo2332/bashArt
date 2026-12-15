# `application/creation.go`

> 域：task · 角色：Runtime 创建任务用例（Prepare/Commit/预授权封顶/落库） · 迁移判断：改判修订 · 代码量：约 183 行

## 1. 角色（承担什么）

旧 application 层的创建主流程（与顶层 `task/creation.go` Preflight 配合）：准备期（可返回不落库 PreparedTask）与提交期（落库+billing 预留），并处理 Agent 的 MaxCharge 上限与 admission 形态。

## 2. 业务逻辑（可验证的事实）

- ✅ `CreateTask`：若 `Preparation==nil && Admission==nil` 且幂等 key 非空→`submitResolved`；否则 `createTask`（`application/creation.go:12-26`）。
- ✅ `PrepareTask`：总是构造新 `Preparation`（保留传入的 PinnedRoute）并 `createTask`；`createTask` 若 `Preparation!=nil` 返回任务但**不落库**，把订单写入 `Preparation.Order`（`:27-38,73-82`）。
- ✅ `createTask` 顺序：decodeObject → 非 Admission 下 `cloud_agent*`/input.cloudAgent 拒绝（“Agent 任务必须通过 Agent 接口创建”）→ Draining 503 → `task.Creator.Preflight` → text replay→`createReplayTask` → `newAdmittedTask`（status=queued,stage=等待队列调度,progress=5，Admission 可覆写 ID/status/stage/agentRun/generation/approval；Routing 写 logical/revision/route/channelModel/routeRun/model/provider）→ 权限/报价 `TaskBillingOrderRaw` → `applyAdmissionCeiling` → 落库 `persistTask` 或 return Prepared（`:39-110`）。
- ✅ `applyAdmissionCeiling`：Admission 且 order 非空时，报价 `AmountMicrocredits > MaxCharge` → 400“超过本轮 Agent 积分上限，尚未创建任务或扣费”；只允许 `fixed_request/per_second/token` 三种计费方式；设 `order.ChargeLimitSet=true`、`ChargeLimit=Amount`、`task.AuthorizedChargeMicrocredits=Amount`（`:111-127`）。
- ✅ `persistTask`：取 Policy；无 `AfterTaskCreate` 时用 `DefaultCreateEffect`；补 clientOperationID；**ProtectSecrets 后再 marshal**；`createWithinQuota(t,order,policy,effect,nil,false)`；错误先 `MapCreateError`，Admission 非空时再查 `AdmissionTask(userID,admission)` 返回既有任务；成功后 `RecordActivity+Log`（`:128-169`）；`recordCreation` 对 text_replay/timeline 有不同日志文案（`:170-184`）。
- 🛠️ PR13 TSK-01/02 改判：提交必须单一入口 `SubmitForPrincipal`，且顺序为 授权（TargetAuthorizer）→ Preflight（generation/logicalmodel/billing）→ ProtectTaskSecrets → 单事务（Reserve + tasks + binding + idempotency + Wake）；本文件的 `Prepare`/`Commit` 两段式仅保留给内部 Quote/提交实现，不暴露给消费者；`PlatformSubmission` 双表双真相取消（`creationplatform-decommission…:433-444`、04:100-101）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/idempotency.go:23-45`（`submitResolved` 的 Prepare/Commit 回调）、`application/local_submission.go`、`application/creation_preflight.go`；下游：`task.Creator`、`models.TaskBillingOrderRaw/Resolve…`、`effects.*`、`store.CreateAdmittedTask`、billing（订单草稿/预留）。跨域边：task intake → billing.Reserve、workspace 归属、logicalmodel 路由、generation 规格。

## 4. 反思（旧实现的反面教材或可复用内核）

旧架构病灶：① `PrepareTask` 与 `CommitTask` 让调用方自行编排事务，多个消费域（canvas/agent/drama）各自拼，导致 `CreationSubmissionID`、`Admission`、`PlatformSubmission`、`AfterTaskCreate` 多套授权/归属机制并存；② `applyAdmissionCeiling` 只在 Agent Admission 场景设 charge limit，普通提交靠 `ChargeLimitMicrocredits` 截断，限额“单点”分散（CPF-01；decommission:415）；③ ecommerce/creative 分支混入；④ `persistTask` 用 Admission 幂等回放，而幂等主键/keyhash 在另一层；⑤ 错误映射 MapCreateError 由组合根注入。做得好：准备期不落库、提交期 ProtectSecrets 后单对象；Agent 超预算明确“未创建任务或扣费”；text replay 不进 worker。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/intake`：`SubmitForPrincipal(ctx, principal, submission)` 内部完成 authorize→preflight→protect→store.Submit（单事务 Reserve+tasks+binding+idempotency+Wake）。`QuoteTask` 只走 preflight 不落库/不预留（TSK-05）。不再有 `Admission`/`PlatformSubmission`；业务归属用 submission 的 `Application/BusinessRef` 与 consumer 列表示；单次授权上限落 `task_idempotency.max_charge_*`（04:92）。`MaxChargeMicrocredits` 超限由 intake 在 preflight 后比较。

## 6. 证据

`backend/internal/task/application/creation.go:12-38,39-110,111-127,128-184`；TSK-01/02 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:95-101`；`creationplatform-decommission…:412-416,433-444`。
