# `ecommerce/planning.go`

> 域：taskadapters · 角色：ecommerce 规划提交编排（admission→CreateTask，历史） · 迁移判断：明确退役 · 代码量：约 33 行

## 1. 角色（承担什么）

在 taskadapters 里做“业务准入 + 任务提交”编排：`CreatePlanningTask` 把 `taskapp.WireRequest.Input` marshal 成 raw，调用 `PlanningAdmission.PreparePlanningAdmission(userID, projectID, taskType, raw)` 做 ecommerce 的 feature/ownership/stage 校验，再拼 `TaskIntent` 调 `PlanningTaskCreator.CreateTask(userID, intent, SubmissionAuthority{})`。这是旧适配器夹带业务/提交流程的典型（`backend/internal/taskadapters/ecommerce/planning.go:10-38`）。

## 2. 业务逻辑（可验证的事实——不迁入）

- `admission==nil || creator==nil` → `taskapp.ErrUnavailable`（`:25-27`）。
- 准入先于任务创建：`PreparePlanningAdmission` 在 `CreateTask` 之前执行，可改写输入 raw（`:28-35`）。
- `TaskIntent` 逐字段搬运 Request 的 Type/Operation/Prompt/Provider/Model/LogicalModelID/RouteKind/IdempotencyKey/ClientOperationID/Input/TraceID/RequestID，`SubmissionAuthority` 为空（`:36-37`）。
- 无 ecommerce 专属 feature/ownership 判定本身（委托给 `PlanningAdmission`），但接口名与入口全部绑定 ecommerce planning 任务。
- 🛠️ 整文件退役；PR13 `distilled/04` §三.1：不建 ecommerce 域/适配器。

## 3. 连接（谁用它 / 它用什么）

- 历史上游：ecommerce planning 提交流程（`ecommerceagent`）；`PlanningAdmission` 由 ecommerce app 实现。
- 历史下游：`task/application.Runtime.CreateTask`、`taskapp.TaskIntent/SubmissionAuthority/WireRequest`、`model.Task`。
- 绿地：无。

## 4. 反思（旧实现的反面教材或可复用内核）

- 这里直接在 `taskadapters` 里编排“先准入再创建任务”，与 PR13 对 `capability/taskadapters` 的定性（只做 `TargetAuthorizer`/`ResultSink` 适配、不混业务规则）冲突；这类逻辑应归消费域 module + `task.SubmitForPrincipal`。
- `SubmissionAuthority{}` 为空，意味着绕过控制面授权/绑定（与 `ecommerce/authorizer.go` 的存在矛盾），是旧双轨提交的证据。

## 5. 绿地重写落点（What if rewriting）

- 驳回，不迁。
- 通用原则（非 ecommerce）：业务准入（feature/ownership/stage）留在消费域 module；任务提交只走 `task.SubmitForPrincipal`，由其统一完成授权→Preflight→计费预留→事务提交；适配器不编排。

## 6. 证据

- `backend/internal/taskadapters/ecommerce/planning.go:12-38` — 全文。
- `backend/internal/taskadapters/ecommerce/doc.go:26-32` — ECOMMERCE-BINDING-01 说明。
