# `application/request.go`

> 域：task · 角色：application 提交契约（TaskIntent/Admission/Preparation/Control/SubmissionAuthority/ResolvedSubmission） · 迁移判断：收敛合并 · 代码量：约 79 行

## 1. 角色（承担什么）

旧 application 的输入/授权/准备契约：客户端意图 `TaskIntent`、Agent 准入 `Admission`、进程内路由准备 `Preparation`、控制目标 `Control`、提交权威 `SubmissionAuthority`、`PreparedTask`/`ResolvedSubmission` 与授权者接口。

## 2. 业务逻辑（可验证的事实）

- `TaskIntent`：ProjectID/Type/Operation/Prompt/Provider/Model/LogicalModelID/RouteKind/IdempotencyKey/ClientOperationID/Input(RawMessage)/TraceID/RequestID（后两者 json:"-"）（`application/request.go:13-28`）。
- `Admission`：ID/MaxCharge/AgentRunID/GenerationID/ApprovalID/Status/Stage（Agent 特有）。
- `Preparation`：Order、Routed、PinnedRoute、ChannelID/ChannelModelID/ChannelModel、UpdatedAt（进程内准备态，不入库）（`:42-49`）。
- `Control{Target,Consumer}`；`SubmissionAuthority{Admission,Preparation,Control,WorkbenchKind,AfterTaskCreate,CallerHoldsStorageMu}` 全部 json:"-"，**不可从 HTTP 解码**（`:51-73`）。
- `PreparedTask{Task,Preparation}`；`ResolvedSubmission{UserID,Key,Fingerprint,ObjectID,Intent,Prepare,Commit}` 把 Prepare/Commit 回调交给组合根的 `SubmitResolved`（`:75-85`）；`ControlGrantor{TaskPrincipal,GrantForTarget}`（`:87-90`）。
- ⚠️ `ResolvedSubmission` 的回调签名 `Prepare()`/`Commit()` 让幂等/回放判定留在了组合根（`effects.SubmitResolved`），task 自身不能保证“同键同指纹回放/单事务”。

## 3. 连接（谁用它 / 它用什么）

上游：`application/creation.go`、`application/idempotency.go`、`application/creation_route.go`（写 Preparation）；下游：无（类型）。跨域边：task → 组合根 `effects.SubmitResolved`。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：`SubmissionAuthority` 不进 JSON，防止客户端伪造 Agent 上限/控制绑定——这是权限边界的正确做法；`Preparation` 明确进程内。问题：`TaskIntent` 与顶层 `task.Submission`/`task.Spec` 重复表达同一件事（两套提交 DTO）；`Preparation` 含 `*model.BillingOrder`/`PinnedRoute` 等跨域可变指针，作为 HTTP 边界外的“信任袋”容易漏传（如 `Control` 可空）；`ResolvedSubmission` 把事务/幂等回调下放给调用方，导致双真相。

## 5. 绿地重写落点（What if rewriting）

新仓 `capability/task/api/contract.go` 的 `Intent`/`Submission`/`Prepared` 已合并：Intent 显式 capability/model/prompt/width/height/resolution/references/options/MaxCharge；Submission 带 Target/ConsumerKind/WorkbenchKind/Application/BusinessRef/IdempotencyKey/ClientID/OperationID；Prepared 冻结 task_type/capability/routing/plan/charge。删除 `Admission`（Agent 预算走 Submission.MaxChargeMicrocredits + 幂等记录上限）与 `ResolvedSubmission` 回调；`Control` 必填由 intake 校验。

## 6. 证据

`backend/internal/task/application/request.go:13-95`；新仓对照 `capability/task/api/contract.go`（Intent/Submission/Prepared）。
