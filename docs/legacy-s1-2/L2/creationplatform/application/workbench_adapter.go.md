# `application/workbench_adapter.go`

> 域：creationplatform · 角色：`WorkbenchPort` 的旧实现（直接持 repository、电商门、任务列表 owner） · 迁移判断：明确退役 · 代码量：约 85 行

## 1. 角色（承担什么）

`Workbench` 结构实现 `WorkbenchPort`（`application/generation_contract.go:50-55`）：把工作台任务的解析/功能位/归属/列表委托给 `workbench` 包与 `task` 运行时，但自己直接持有 `*repository.Repository` 与延迟求值的 `Ecommerce func() EcommerceGate`、`Tasks func() TaskSummaryOwner`，用来绕开组合顺序。

## 2. 业务逻辑（可验证的事实）

- ✅ 端口：`EcommerceGate{RequireOwnedEcommerceProject; RequireTaskGenerationFeaturesRaw}`（`:12-16`）；`TaskSummaryOwner{TasksWithOptions(user, taskapp.TaskListOptions) ([]taskmod.Summary,error)}`（`:18-21`）。
- ✅ `WorkbenchOptions{Repository *repository.Repository; Ecommerce func() EcommerceGate; Tasks func() TaskSummaryOwner}`（`:25-29`）；`Workbench` 存这三个（`:31-36`）；`NewWorkbench` 三者任一 nil → `ErrApplicationUnavailable`（`:40-45`）。
- ✅ `RequireOwnedEcommerceProject`（`:47-56`）：取延迟 `Ecommerce()` 的门；nil → unavailable；调 `RequireOwnedEcommerceProject`。→ **ecommerce 已退役，此方法随 `WorkbenchPort` 删除**（`distilled/04 §3.1`）。
- ✅ `RequireTaskGenerationFeaturesRaw`（`:58-67`）：同上转发功能位校验。
- ✅ `ResolveWorkbenchTask`（`:69-74`）：`workbench.New(w.repo, nil, nil).ResolveTask(userID, req)`——**每次调用都 new 一个 workbench 服务**，并直接传 `*repository.Repository`；`workbench.New` 的另外两个依赖传 nil（旧 API 的宽松构造）；`w.repo == nil` → unavailable。
- ✅ `WorkbenchTasks`（`:76-85`）：取延迟 `Tasks()` owner（task 运行时）；`TasksWithOptions(userID, TaskListOptions{Limit: limit, ActiveOnly: activeOnly, WorkbenchKind: kind})`。→ 任务列表由 task 运行时过滤（`WorkbenchKind` + active），CP 只转发。
- ⚠️ 整个文件是“为兼容而存在的薄适配”：CP 生成运行时需要工作台能力，但工作台服务在别处构造，于是用三层函数闭包（`Ecommerce func()`, `Tasks func()`, `Runtime func()` 等）+ 直接 repository 解决组合顺序；`workbench.New(w.repo, nil, nil)` 每调用一次新建，无法共享缓存/配置。
- ⚠️ 身份：`ResolveWorkbenchTask(userID, req)` 只按 userID（不是 principal）解析工具/预设；旧 `workbench.ResolveTask` 内部按 user 过滤工具归属/可见性（推断），但无显式 principal/role。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/creation_runtime.go:64-68`（构造 `cpapp.NewWorkbench`，注入 repo、`svc.EcommerceAgentRuntime`、`svc.TaskApplication`）；`generation_runtime.go:21,29`（作为 `GenerationOptions.Workbench`）→ `workbench.go:20-33,57`。
- 下游：`repository.Repository`（传进 `workbench.New`）；`workbench.New(...).ResolveTask`；`taskapp.TaskListOptions`；`taskmod.Summary`；`taskapp.TasksWithOptions`（经 `TaskSummaryOwner`）。
- 跨域边：`creationplatform → workbench`（解析）、`→ ecommerce`（项目归属/功能位）、`→ task`（列表/active 过滤）、`→ repository`（直接持有）。绿地：无对应；`modules/workbench` 自己通过 `api.Deps` 的 `Store/Tasks/Access/Resources/Features/Audit`（≤4/6 字段的窄端口，见新仓 `modules/workbench/module.go:28-36`）消费；ecommerce 门删除。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：CP 的适配器直接拿 `*repository.Repository` 并每次 `workbench.New(repo,nil,nil)`——既破坏封装，也无法注入配置；`func() EcommerceGate`/`func() TaskSummaryOwner` 的延迟闭包正是 G4 禁止的“后置注入”风格。
- 反例：ecommerce 项目/功能位方法混进 `WorkbenchPort`；ecommerce 退役后该端口一半方法成为死代码。
- 可复用：`TasksWithOptions(userID, {Limit, ActiveOnly, WorkbenchKind})` 的列表过滤语义（工作台按 kind + active 查任务）——新仓 `modules/workbench/views` 通过 `api.Tasks` 读任务列表，需保留 kind/active/limit 语义（❓ 核对新仓 `views` 是否支持 `ActiveOnly`）。
- 反例：`ResolveWorkbenchTask` 不返回解析所用工具/预设的版本快照；同请求并发解析可能看到不同工具配置（旧 `TaskResolution` 里已带 Tool/Preset/Operation/Parameters，算部分缓解）。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**。`modules/workbench`：`module.go` 直接持有 `catalog`/`batch`/`governance`/`views` 与 `api.Deps` 窄端口；`governance` 只消费 `audit`/`assets`/`policysettings`（或 features）端口，不自持 gate（圣经 `04 §2.2`）；ecommerce 项目/功能位不再存在。
- 保留：任务列表按 `workbench_kind` + active + limit 的过滤（如果 UI 仍需要）；工具/预设解析的 user 归属；功能位（若有）由 `policysettings` 端口。
- 最小测试：两用户工具/预设隔离；activeOnly 过滤；limit 边界；无 ecommerce 字段/字符串。

## 6. 证据

- `backend/internal/creationplatform/application/workbench_adapter.go:12-45` — 端口、选项、构造。
- `backend/internal/creationplatform/application/workbench_adapter.go:47-85` — 归属/功能位/解析/列表转发。
- `backend/internal/creationplatform/application/generation_contract.go:50-55` — `WorkbenchPort` 定义（含 ecommerce 方法）。
- `backend/cmd/server/bootstrap/creation_runtime.go:64-68` — 组合根装配。
- 新仓对照：`modules/workbench/module.go:28-58`（窄依赖与子包）；`modules/workbench/views/views.go`。
