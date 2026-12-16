# S4 · Task 消费方窄端口与 assembly 适配可行性核对（只读 `feat/s2b@3e293e8`）

日期：2026-12-17 · 执行：lead（dsh）· 核对对象：`F:\bashart-s2b\backend\capability\task`（未改、未 cherry-pick、未合入 main）。
结论先说：**s2b 的 Task 已具备可复用的「已领取任务 → fence → 计费结算」骨架，但现有公开面不足以让 Agent Worker 安全接入。** 直接调用 `*task.Module.ClaimNext` 会误领其它消费方的任务；缺少 fenced renew；取消/失败退款语义需 Task 所有者确认。不能靠 fake 或 adapter 绕过这些语义。

## 1. 现在真实存在的接口

### 1.1 `capability/task/api/contract.go`（公开契约）

- `ControlPlane`：`SubmitForPrincipal(ctx, Principal, Submission) (Handle,error)`、`QuoteTask`、`Snapshot`、`TypeForCapability`。
- `Store`（实现端口，不是 worker 端口）：`ClaimNext(ctx, workerID, now, lease) (Claim,bool,error)`、`LoadExecution`、`MarkAccepted`、`FinishTask`、`ReleaseLease` … **没有 Renew**。
- 租约 DTO：`Lease{TaskID,WorkerID,UserID,BillingOrderID,ConsumerKind,TargetKind,TargetID,Epoch,ExpiresAt,GrantExpiresAt,AuthorizedMicrocredits}`；`Claim{Lease, Task ExecutionTask}`；`ExecutionTask` 带 `ConsumerKind/Capability/Operation`、`InputJSON/PlanJSON`、`BillingOrderID`、`GrantID/GrantSubject/GrantExpiresAt`、`BindingEpoch/TaskEpoch`、`LeaseOwner/LeaseExpiresAt`。
- `Completion{Status, ResultJSON, Error, Usage{InputTokens,OutputTokens,CachedTokens,CacheWriteTokens,ActualDurationMillis}, Resources}`；`Usage` 是测量值，结算金额由 billing 按冻结报价算。

### 1.2 `*task.Module`（具体门面，不在 `api` 接口里）

`ClaimNext(ctx,workerID,lease time.Duration)`、`FenceClaimed(ctx,taskID,workerID)`、`MarkAccepted(ctx,lease,providerRequestID)`、`CompleteClaimed(ctx,lease,completion)`、`FailClaimed(ctx,lease,status,reason)`、`TaskFactForOrder` 等（`module.go`）。`CompleteClaimed` → `execution.Apply(kind=complete)` → `FenceClaimed` → `billing.Settle(order, usage)` → `store.FinishTask` 终态（`execution.go:145-179`）。**已接计费，Agent 不得对同一 order 再结算。**

`FailClaimed` → `Apply(kind=fail)` → `FenceClaimed` → `store` 写 failed/canceled 终态，**不调用 billing**；注释明确"billing order remains in-flight for the 40 minute auto-refund scan"（`module.go:108-118`，`execution.go:181+`）。**Agent 也不能再发一次退款**，否则可能与 40 分钟扫描重复退款；未决账单的可查状态应引用 Task/Billing 权威，不自建 holding 账本。**注意：40 分钟只是 Billing 的扫描资格窗口，并非"必定退款"**——是否退、退多少由 Billing 的状态机与扫描裁决；Agent 不得把它当退款保证。**G6 还必须覆盖恢复点**：`CompleteClaimed` 内部是先 `billing.Settle(order, usage)` 成功、再 `store.FinishTask`；两者之间中断时（进程/DB 失败）Settle 已落账但 task 仍 running/未终态。接管/renew/再次 Complete 必须幂等，不得重复 Settle；需要 Task/Billing 的恢复用例证明 `Settle 成功 + FinishTask 失败` 后可从权威 order 状态收敛，不重复扣费。该用例归 T27/T35，当前只登记，不实现。

`FenceClaimed` 校验 durable binding、binding epoch == task epoch、live lease、grant（`execution.go:77+`）。所有 Apply 都重新 fence；旧租约/旧 worker 会被释放并返回错误（`ErrLeaseLost/ErrLeaseInvalid`）。

### 1.3 `store.ClaimNext` 的真实行为（关键风险）

`capability/task/store/store.go:299-389`：

```sql
SELECT ... FROM tasks t JOIN task_control_bindings b ...
WHERE t.status = 'queued' OR (t.status = 'running' AND t.lease_expires_at IS NOT NULL)
ORDER BY t.created_at LIMIT 50
```

- 候选只要求"有绑定 + queued 或 running 过期 + bindingEpoch==taskEpoch>0 + grant 未过期 + owner_kind='user' + BillingOrderID 非空"。
- **没有按 `consumer_kind`、`capability`、task type 或 worker 类别过滤**。任何拿到 `*task.Module` 的 Worker 都会领到最早的 queued 任务——即 canvas/workbench/其他消费方的生成任务也会被 Agent Worker 领走并执行。这是 hard 安全/正确性风险，不能作为 Agent 的领取入口。
- **双向隔离**：`assembly/workbench_worker.go:119` 同样调用无范围的 `ClaimNext(ctx, r.workerID, r.lease)`。所以同一张 task 队列表上，Agent Worker 会领走 Workbench/生成任务，Workbench Worker 也会领走 Agent 的 Run/模型步任务；两侧都必须按各自执行范围过滤，不能只给 Agent 加过滤。
- **过滤必须发生在 SQL `LIMIT 50` 之前**：当前 SQL 先 `ORDER BY t.created_at LIMIT 50` 再在 Go 里逐条跳过 running 未过期/epoch 不匹配/grant 过期的候选。若只在外层过滤，最早的 50 条长期未过期任务会把后面真正可领取的任务全部挡住（饥饿）。新的 claim 查询必须先按 `consumer_kind`/执行范围与可领取条件筛选，再取前 N 条。

## 2. 缺口（归 S2 Task，按重要性）

| 编号 | 缺口 | 证据 | 需求 / 消费者 |
| --- | --- | --- | --- |
| TASK-G1 | **无消费方隔离的领取**：`ClaimNext` 无 consumer/capability 过滤 | `store.go:302-389` | Agent Worker 需要只领 `agent` 运转的 task，Workbench Worker 也需只领其范围；绝不能互领 canvas/generation 等其它消费方的任务。建议 `api` 暴露 `ClaimScoped(ctx, ClaimScope{ConsumerKind,Capability,TaskType}, workerID, lease)`，filter 进 SQL（`consumer_kind=? AND capability=?`），**且过滤在 `LIMIT 50` 之前**；或提供等价专用 worker 队列。归属：S2 Task |
| TASK-G2 | **无 fenced 续租**：`api.Store` 无 Renew，Module 无 renew；租约只在 Claim 时 `now+lease` 固定，不能延长 | `api/deps.go` Store 方法表；`module.go` 方法表 | T15 租约包装要续租；需要 `RenewClaimed(ctx, lease) (Lease,error)`：条件更新 `lease_expires_at`，校验 owner/worker/epoch/status=running/grant 仍有效，旧 epoch 返回 `ErrLeaseLost`。归属：S2 Task |
| TASK-G3 | **用户/Agent 请求的取消入口缺失**：只有持有 worker lease 才能 `FailClaimed(status=canceled)`；公共面没有取消命令 | `api.ControlPlane` 无 Cancel；`module.go:F111` | T12 `/internal-agent` 的 cancel 与 T28 Cancel 需要 owner 发起、原子地：置 cancel_requested/取消 queued、令在途 worker 下次 renew/step 看到取消、与 complete 竞争仅一个终态；当前没有这个 API。归属：S2 Task |
| TASK-G4 | **Run 租约 vs 模型步 Task 租约未区分** | Task 只有一种通用 task，payload 是 capability prompt 等生成语义；`Task.TypeForCapability` 单一规则 | 02 §5 要求每个模型步一个标准 task 走 Reserve/Settle；T09 又要求 Run 创建/领取/执行主体复核沿用 Task 租约。同一 workerID 若两种 Task 都进同一个 `ClaimNext`，Run 租约与 step 租约可能互相认领。需要 Task 所有者冻结：任务族/`consumer_kind` 或 `task_type` 区分 run-level 与 step-level，各自 claim scope 与 DTO；Agent 不私造类型表 |
| TASK-G5 | **Agent 侧创建模型步 Task 的入口未证明**：`SubmitForPrincipal` 要 `Principal` + `Authorizer`（grant）+ `Preparer`（生成规格/报价）；Agent 模型步不是媒体生成规格 | `api.Intent`/`Prepared`/`Preparer` 语义（API `PrepareRequest` 有 Prompt/Model/Capability/References）；`module.go` Submit | T27 每模型步 Quote/Reserve/Settle：需要 Task 提供面向 LLM 步的提交/计价路径（或注入 `capability="agent.model_step"` 的 Prepared/Quote 策略），且不得复用媒体生成校验。归属：S2 Task + Billing + LogicalModel + Generation |
| TASK-G6 | **失败/取消后的退款权威冲突风险**：`FailClaimed` 留 order 给 billing 40 分钟自动退款扫描（仅扫描资格，非必退）；若 Agent 再回调 `billing.Refund` 可能双重退款/`errors.Is` 语义不明。另需 `Settle` 成功但 `FinishTask` 失败时的恢复幂等 | `module.go:108-118`；AGENTS §3.1 单一账本写 | T27 必须二选一：Agent 包装 Task 的退款路径且 Billing 幂等保证只退一次；或 Agent 仅记录/等待 billing 扫描并暴露可查状态。需要 Billing 确认幂等键/状态机后再定，不在 Agent 自建 holding/退款边界；并保留 "Settle 成功 + FinishTask 失败" 恢复用例（T27/T35）证明不重复 Settle |
| TASK-G7 | **价格/用量单位**：`api.Usage` 是 token/duration；`Task` 的 Reservation 快照来自 `ReserveSnapshot`（图片/视频计价字段） | `api/contract.go` `ReserveSnapshot` 字段是视频/像素/图片等 | 每一模型步的 token 用量如何映射到 billing 的 Quote/Settle（cache write/cached/input/output 四类 token 的单价）需 S2 Task+Billing 提供/确认；Agent 不自算金额 |

## 3. 可行的 assembly 适配形状（提案，未实现）

`capability/agent/api.Leases`（已冻结的消费方窄端口，T04）：

```go
type Leases interface {
    Claim(ctx, workerID string, slotsFree int) (LeaseGrant, bool, error)
    Renew(ctx, grant LeaseGrant) (LeaseGrant, error)
    Release(ctx, grant LeaseGrant) error
}
```

在 `assembly/agent.go`（唯一装配点）由 Task 的**新窄端口**适配：

- `AgentLeaseGrant` 映射自 Task `api.Lease`：`RunID/LeaseID/Fence` 分别用 Agent 自己的 run/lease 标识？或直接复用 Task 的 `TaskID/WorkerID/Epoch`，由 agent store 建 run↔task 绑定。**映射必须在 Task 新增 `api.ClaimScoped` 之后由两边共同冻结，当前不猜。**
- Claim 必须先限定消费方：`ClaimScoped(scope{ConsumerKind:"agent", Capability:"agent.model_step"}, workerID, lease)`；Run-level 租约用独立 scope，不得混在一个调用里。
- `Renew` → Task `RenewClaimed`（待新增）。
- `Release` → 可用现有 `store.ReleaseLease` 的 fenced 语义，但应通过 `api` 暴露（当前 `api.Store` 方法不是给消费方的公开端口）。
- Agent **不**直接调 `CompleteClaimed` 结算两次：模型步 Task 的终态结算只由 Task `CompleteClaimed`（Settle）或 `FailClaimed`（leave to refund scan）之一推进；Agent 的 `ReceiptJournal` 只记录业务工具意图/回执，不记模型步账本。
- 若 Task 短期不新增，Agent 无法安全 claim；按 02 §12 停在契约/设计/测试骨架，不写「假 Task」生产实现。

## 4. 本次动作

- 只读核对，**未修改** `F:\bashart-s2b` 或任何 Task 文件，未 cherry-pick。
- 已向发起会话回传缺口，需 S2 Task 所有者裁定 TASK-G1..G7 并合入 main 后，A 才解除；A 解除后 T09/T12/T15/T27/T30/T35 才能做真实验收。
- 仍可独立推进：Worker T14/T16/T17/T18/T20 的纯协议/编排（仅依赖 T03），T22 离线 catalog、T23 skills/profiles、T24 agentcontext runner（不含 memory store 部分）。
