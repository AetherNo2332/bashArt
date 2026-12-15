# `application/application_contract.go`

> 域：creationplatform · 角色：CreationRun 的应用层端口/选项（`RunTx`/`RunStore`/`CanvasAccess`/`TaskPreparer` 等） · 迁移判断：明确退役 · 代码量：约 113 行

## 1. 角色（承担什么）

`Application` 的依赖契约：`TaskRequest`/`Admission`/`PreparedTask`（与 task 应用层重复的提交类型）、`TaskPreparer`/`SecretProtector`/`RunPolicy`、17 方法的 `RunTx` 与 22 方法的 `RunStore`、`CanvasAccess`、`ApplicationOptions`。它规定 CreationRun 用例需要哪些外部能力，也是 CP 对 `repository.Repository` 的“端口化”伪装。

## 2. 业务逻辑（可验证的事实）

- ✅ `TaskRequest`（`:14-30`）：`ProjectID/Type/Operation/Prompt/Provider/Model/LogicalModelID/RouteKind/IdempotencyKey/ClientOperationID/Input(json.RawMessage)/TraceID(-)/RequestID(-)/WorkbenchKind(-)`。**字段级重复** `taskapp.TaskIntent`（decommission R3：`task/application/request.go:14-85` 与 CP 的 `TaskRequest/Admission/PreparedTask` 重复）。
- ✅ `Admission{ID,MaxCharge,AgentRunID,GenerationID,ApprovalID,Status,Stage}`（`:32-40`）重复 `taskapp.Admission`；`PreparedTask{Task,Order,Routed,PinnedRoute,ChannelID,ChannelModelID,ChannelModel,ChannelUpdatedAt,ModelUpdatedAt}`（`:42-52`）重复 task 预检产物。
- ✅ `TaskPreparer`（`:54-56`）：`PrepareCreationTask(string, TaskRequest, *Admission, string) (PreparedTask,error)`；`SecretProtector`（`:58-60`）：`ProtectTaskSecretsRaw(json.RawMessage)`；`RunPolicy`（`:62-64`）：`RuntimePolicy() (platform.RuntimePolicySetting,error)`。
- ✅ `RunTx`（`:66-85`）17 个方法横跨：CreationSubmission CRUD（4）、CanvasProject/Document（2）、CreationPriceSignature（1）、TaskForUser（1）、ResourceForUser/AssetsForUserIDs（2）、SystemChannel/ChannelModelByKey（2）、存储校验（2）、`CommitCreationTask`（1）、`CreateCreationCanvas`/`SaveCreationCanvas`（2）。它同时是“仓储事务作用域”（注释：`RunTx is scoped to the repository's existing creation mutation transaction.`）。
- ✅ `RunStore`（`:87-94`）= `RunTx` + `CreationRun/CreationRuns/CreationRunByClientKey/CreateCreationRun/MutateCreationRun`（22 方法）。
- ✅ `CanvasAccess`（`:96-99`）：`TaskPrincipal(userID) (identity.Principal,error)`（铸造画布写 principal）与 `ValidateCanvasMediaAssets(userID, doc)`（调用 canvas 的媒体资产校验）。
- ✅ `ApplicationOptions`（`:101-112`）：`Store/Prepare/Secrets/Policy/Canvas/Locker/References/Wake` + `Worker interface{ GoLoop(func(context.Context)) bool }`。**`Worker` 字段在本包内未被使用**（`NewApplication` 也没检查），属残留配置。
- ⚠️ `Admission.ID` 在旧代码里是否对应 agent run/approval 的准入元组？`task_ports.go:56-58` 逐字段映射到 `taskapp.Admission`，说明它是“外部准入（agent/生成/审批）的携带位”。绿地 `task/api` 的 `Submission` 用 `ConsumerKind/WorkbenchKind/Target/IdempotencyKey/OperationID/Metadata`，不再带 `Admission` 结构（agent 走自己的 admission）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`application.go`（`Application` 字段/`NewApplication`）、`application_legacy_1..4.go`、`run_actions.go`、`generation_contract.go`（同名 `ResolvedSubmission` 另文件）、`store/creation_store.go`（实现 `RunStore`/`RunTx`）。
- 下游：`identity`、`logicalmodel`、`model`、`platform`、`context/sync/time/json`；`TaskPreparer` 由 `adapters/task_ports.go` 实现，`SecretProtector`/`RunPolicy` 由 `Host` 实现。
- 跨域边：`creationplatform/application → identity/logicalmodel/task/model/platform`。绿地无需这组端口：`task` 的 `api.Submission`/`Intent`/`Handle` 与 `SubmitForPrincipal` 取代 `TaskRequest/Admission/PreparedTask`（TSK-01）；`canvas` 侧用 `Write`/`Snapshot` 自己的端口。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：`RunTx` 把“会话、画布、任务、价格、资源、渠道、配额、提交”全塞进一个事务接口，导致任何 store 实现必须跨 10+ 表（`store/creation_store.go`）；这不是端口隔离，只是把 `repository.Repository` 换了个名字。
- 反例：`TaskRequest/Admission/PreparedTask` 与 task 的 `TaskIntent/Admission` 重复；两层各自的字段还会漂移（例如 `TaskRequest` 有 `Provider`/`ProjectID`，`taskapp.TaskIntent` 也有一份）。
- 反例：`ApplicationOptions.Worker` 未被使用（死配置）；`Locker sync.Locker` 暴露进程内锁。
- 可取：`RunTx is scoped to the repository's existing creation mutation transaction` 说明作者想让多次写共享一个事务——绿地用单事务 `SubmitForPrincipal` 达成，不需要把事务句柄暴露给应用层。
- 去重参照：decommission §8.1 指出 `ControlService.Submit` 与 `Runtime.PrepareTask/CommitTask` 之间缺一个门面，最后选择 `Runtime.SubmitForPrincipal`（TSK-01）而非再叠一层 CP 类型。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**（CreationRun 退役）。对应类型归位：
  - `TaskRequest/Admission/PreparedTask` → `capability/task/api` 的 `Intent`/`Submission`/`Handle`/`Prepared`（已有）；
  - `RunTx/RunStore` → 无对应；任务提交走 `task/intake.SubmitForPrincipal` 的单事务，画布写走 Canvas 2.0 的 `Write.Apply`；
  - `CanvasAccess` → `canvas` 自己的写核/授权；
  - `ApplicationOptions` → 各 `module.New(api.Deps)`（G3/G4，窄注入，≤4 个 func 字段）。
- 最小测试：`SubmitForPrincipal` 单事务提交（预留+任务+binding+idempotency）失败全回滚；`Control` 必填；无 `sync.Locker`（并发由 DB 唯一键/租约保证）。

## 6. 证据

- `backend/internal/creationplatform/application/application_contract.go:14-64` — 与 task 重复的请求/准入/预检类型与 3 个端口。
- `backend/internal/creationplatform/application/application_contract.go:66-94` — 17 方法 `RunTx` 与 22 方法 `RunStore`。
- `backend/internal/creationplatform/application/application_contract.go:96-112` — `CanvasAccess` 与 `ApplicationOptions`（含未用 `Worker`）。
- `backend/internal/task/application/request.go:14-85` — 重复的 `TaskIntent`/`Admission`/`SubmissionAuthority`（decommission R3）。
- 圣经：`PR13 docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md` §0 R3、§3.1 TSK-01。
