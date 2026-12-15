# `application/generation_contract.go`

> 域：creationplatform · 角色：生成运行时的端口/入参契约（`GenerationCommitter`/`GenerationStore`/`ResolvedSubmission`/`WorkbenchPort`） · 迁移判断：明确退役 · 代码量：约 59 行

## 1. 角色（承担什么）

`GenerationRuntime` 的依赖声明：`GenerationCommitter`（任务落库端口）、`GenerationStore`（价格签名/任务/提交记录读）、`ModelCatalogPort`（目录）、`ResolvedSubmission`（业务适配器已解析的提交入参）、`GenerationOptions`、`WorkbenchPort`、`RawReferences`。它是“业务适配器（workbench/drama/canvas）经 CP 提交已解析任务”的接口面。

## 2. 业务逻辑（可验证的事实）

- ✅ `GenerationCommitter`（`:10-14`）：`CommitCreationPlatformTask(task, order, submission, dramaJob) error`；注释：任务、订单、提交记录必须**原子提交**，先于审计/唤醒（`:10-11`）。
- ✅ `GenerationStore`（`:16-20`）：`PlatformPriceSignature(task, channelID, modelKey)`、`TaskForUser(user,id)`、`PlatformSubmissionForTask(user,id)`。
- ✅ `ModelCatalogPort`（`:22-24`）：`CreationModelCatalog(userID, Capability) (ModelCatalog,error)`。
- ✅ `ResolvedSubmission`（`:26-37`）：`UserID`、`Business BusinessRef`、`Key`（幂等键）、`Request TaskRequest`、`DramaJob *model.DramaJob`、`Prepare func() (PreparedTask,error)`（调用方私有准入钩子，绝不序列化）、`Commit func(task,order,submission,dramaJob) error`（私有提交钩子）、`Fingerprint string`（可选，空则由 `submissionFingerprint` 推导）。→ 这是 workbench / drama / task 自身“绕过 GenerationRequest 合同、直接交已解析任务”的后门。
- ✅ `GenerationOptions`（`:39-48`）：`Store/Prepare/Commit/Catalog/References/Secrets/Core/Workbench`——`Core *ContractService` 让 `GenerationRuntime.SubmitResolved` 能反查 CP 的幂等记录（`core.ExistingSubmission`）。
- ✅ `WorkbenchPort`（`:50-55`）：`RequireOwnedEcommerceProject`、`RequireTaskGenerationFeaturesRaw`、`ResolveWorkbenchTask`、`WorkbenchTasks`。**带 ecommerce 项目归属门槛**——`ecommerce` 已彻底退役（PR13 `distilled/04 §3.1`），该端口方法随退役删除；workbench 的其余能力归 `modules/workbench`。
- ✅ `RawReferences`（`:57-59`）：`HydrateTaskMediaReferencesRaw(user, raw)`（供外部对原始输入做 hydrate）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`application/generation_runtime.go`（构造/字段）、`generation_runtime_rules.go`（`SubmitResolved`/准备/提交）、`workbench.go`（`WorkbenchPort`）；`cmd/server/bootstrap/creation_runtime.go:72-75`（`GenerationOptions` 装配：Store=`cpstore.NewGeneration`、Prepare/Commit=`TaskPorts`、Catalog=`ModelCatalogAdapter`、References、Secrets=`svc`、Core=`cp.Service`、Workbench=`cpapp.NewWorkbench`）。
- 下游：`model`、`task`、`workbench`（`workbench.TaskInput/TaskResolution`）、`taskmod.Summary`。
- 跨域边：`creationplatform/application → task`（任务/摘要/提交）、`→ workbench`（输入/解析/列表）、`→ model`；`workbench → creationplatform/application`（经 GenerationRuntime）。绿地：`ResolvedSubmission` 退役；`task/intake.SubmitForPrincipal` 的统一 `Submission`/`Intent` 取代两条提交口径；`WorkbenchPort` 的电商方法删除，workbench 编排回到 `modules/workbench`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：一个 CP 生成运行时同时接受两条提交形态：`GenerationRequest`（合同）与 `ResolvedSubmission`（业务适配器私有 `Prepare/Commit` 闭包 + 任意 `Key` + `Fingerprint`）；后者让幂等/计费/归属规则散落在调用方闭包里，是 TSK-02 双真相的温床。
- 反例：`GenerationOptions` 里 `Core *ContractService` 是具体类型而非端口，且与 `Store` 重叠（`Core` 自己又持有 6 个端口），形成“运行时→服务→运行时”的循环依赖。
- 反例：`WorkbenchPort` 把 `RequireOwnedEcommerceProject` 混进通用工作台端口；ecommerce 退役后这是死代码但仍在类型里。
- 可取：`Prepare`/`Commit` 钩子注明“绝不序列化”，说明作者知道私有状态不能被客户端控制；绿地用 `SubmitForPrincipal` 的显式 `SubmitOptions`/`Admission` 取代闭包，且构造期校验必填。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**。`GenerationCommitter`/`GenerationStore` 的职责由 `task` 的提交事务与读面承接；`ResolvedSubmission` 是 TSK-01/02 要消除的“第二提交口径”；`ModelCatalogPort` 归 `logicalmodel`/`channeladmin`；`WorkbenchPort` 归 `modules/workbench` 自身（`api.Deps` 的 `Tasks`/`Store`/`Access`/`Resources`/`Features`/`Audit`）。
- 保留：提交前把 secret 脱敏、任务/订单/幂等记录同事务；业务适配器只传“已解析的 intent”，不传回调。
- 最小测试：submit 事务失败 → 任务/订单/幂等全不落；workbench 提交走统一 `task.SubmitForPrincipal`；不存在第二条 Resolved 提交入口（新仓 `intake` 只有 `Submit`）。

## 6. 证据

- `backend/internal/creationplatform/application/generation_contract.go:10-37` — 提交端口、读端口、`ResolvedSubmission` 私有钩子。
- `backend/internal/creationplatform/application/generation_contract.go:39-59` — 选项、`WorkbenchPort`（含 ecommerce 方法）、`RawReferences`。
- `backend/cmd/server/bootstrap/creation_runtime.go:72-75` — 组合根如何填 `GenerationOptions`。
- `backend/internal/creationplatform/application/workbench.go:14-48` — `WorkbenchPort` 的消费端（`ecommerce` 业务标签）。
- 圣经：`PR13 docs/distilled/04-drama-workbench-ark-retired.md §3.1`（ecommerce 退役）；`PR13 docs/greenfield/04-slice2-w1bc-spec.md §2.1`（TSK-01/02）。
