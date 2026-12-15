# `ports.go`

> 域：creationplatform · 角色：平台入口接口与 5 组读/控制端口 · 迁移判断：明确退役 · 代码量：约 71 行

## 1. 角色（承担什么）

`Platform` 是旧壳对业务适配器/HTTP 暴露的 10 方法合同；其余 `SubmissionStore`/`TaskStore`/`EventStore`/`TaskControl`/`AccountStore` 把平台与持久化、任务控制面隔开，声明“查询必须带调用者身份，第二个返回值表示存在不是错误”。这是 CP 的端口层（端口方向正确，但实现全是 `*repository.Repository`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `Caller{UserID}` 是“受信任调用上下文注入的身份”；HTTP 从登录会话取，Go 编排用业务对象所有者；**身份从不来自请求体或 `BusinessRef`**（`ports.go:5-9`）。
- ✅ `Platform` 10 个方法一一对应 `/api/platform/v1` 10 条路由：`Models/Quote/Submit/Task/Events/Cancel/Retry/RecoverMedia/Balance/BillingAggregate`（`:11-23`；路由见 `handler/creation_platform.go:17-155`）。
- ✅ 读端口语义：查询一律带 `userID`，由实现负责按用户过滤；第二返回值是“存在”而非 error（`:25-27`）。
  - `SubmissionStore.SubmissionForTask(userID, taskID)`、`SubmissionByKey(userID, application, key)`（`:29-33`）；
  - `TaskStore.Revision(taskID)`（**不带 userID**，靠前置 `SubmissionForTask` 归属校验）、`FactsForUser(userID, taskID)`、`BillingOrder(orderID)`（同样不带 userID，靠任务上的 `BillingOrderID`）（`:35-40`）；
  - `EventStore.Watermarks()`、`Events(scope)`（`:42-56`）；
  - `TaskControl.Cancel/Retry/RecoverMedia(userID,taskID)` + `WakeDispatcher()`（`:58-65`）；
  - `AccountStore.Balance(userID)`、`BillingAggregate(userID, application, projectID)`（`:67-71`）。
- ❓ `TaskStore.Revision(taskID)` / `BillingOrder(orderID)` 没有 user 维度，越权读取由上层 `SubmissionForTask` 归属校验兜底；任何新调用方若绕过 `Service.snapshot` 直接调端口就能跨用户读。绿地读面应把 `userID` 收进查询条件（新仓 `task/view` 先 `ReadTask` 再比较 `UserID`，仍非 SQL 层过滤，但至少在 facade 校验）。
- ✅ `TaskControl` 只暴露合同允许的动作，不暴露状态机；实现仍做最终校验（`:58-60`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`handler/platform_ports.go:36-44`（`PlatformPorts.Creation cp.Platform`）；`cmd/server/bootstrap/creation_runtime.go:33-36` 用 `cpstore` 五个实现 + `GenerationGateway` 组装；`handler/creation_platform.go` 直接调 10 个方法。
- 下游：`store/platform_reads.go`（`Submissions/Tasks/Events/Accounts/Resources`）、`store/control.go`（`Control`）、`application` 的 `GenerationGateway`（`gateway.go:12-19`）。
- 跨域边：`creationplatform → task`（控制面动作、任务事实）、`→ billing`（订单/余额/汇总）、`→ repository`（经 store 适配）、`→ assets`（经 `Resources` 端口读 `model.Resource`）。读面在绿地归 `capability/task`（`view`/`store`）、`capability/billing`（`order`/`wallet` 读面）与 `capability/assets`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 做对的部分：端口按“读事实 / 读事件 / 控制动作 / 账户”拆分，比一个巨型 `Host` 好；`Caller` 明确“身份只来自注入”，避免从 `BusinessRef` 自证归属。
- 问题：`Platform` 把 10 个用例方法放在一个接口里（读、写、报价、事件、账户），任何消费方依赖整包；绿地 `task/api.ControlPlane` 只留 `SubmitForPrincipal/QuoteTask/Snapshot/TypeForCapability`，读/写/授权分面更清楚。
- 问题：端口实现仍直接吃 `*repository.Repository`（`store/*.go`），端口只是“换名”，没有真正解耦。
- 问题：`BillingOrder`/`Revision` 不过滤 user 的设计，安全依赖调用顺序（见上 ❓）。

## 5. 绿地重写落点（What if rewriting）

- 落点：删除本文件。`Platform` 的 10 个方法分别归：`Submit`/`Quote` → `capability/task` 的 `SubmitForPrincipal`/`QuoteTask`（TSK-01/05）；`Task` → `task.Snapshot`（TSK-04）；`Cancel/Retry/RecoverMedia` → `task` 控制面动词（`execution`/`retry`）；`Models` → `capability/logicalmodel` + `channeladmin` 目录；`Balance`/`BillingAggregate` → `capability/billing` 读面；`Events` → 待确认（见 L1 §8）。
- 保留：Caller 身份只来自注入、查询必须按 user 过滤、存在性返回与错误分离。
- 改变：端口不得再暴露别域 `repository` 类型；窄端口由 `module.Deps` 声明、`assembly` 注入（ARCHITECTURE G3）。
- 最小测试：越权 `taskID` 返回与不存在相同的 not_found；`TaskControl` 的拒绝映射；无 user 作用域的查询不能从外部触达。

## 6. 证据

- `backend/internal/creationplatform/ports.go:5-23` — Caller 与 `Platform` 10 方法。
- `backend/internal/creationplatform/ports.go:29-71` — 5 组端口与“身份来自调用者”的约束。
- `backend/internal/creationplatform/service.go:61-93` — 读面如何组合这些端口（先 `SubmissionForTask` 再读）。
- `backend/internal/handler/creation_platform.go:17-155` — 10 条路由与 `Platform` 方法的对应。
