# `ecommerce/runtime.go`

> 域：taskadapters · 角色：ecommerce target registry / sink 工厂（历史） · 迁移判断：明确退役 · 代码量：约 43 行

## 1. 角色（承担什么）

装配助手：`BuildTargetRegistry` 新建 `authz.Registry` 并 `RegisterTarget` 注册 ecommerce authorizer；`RegisterTarget` 调 `NewAuthorizer` 后 `registry.RegisterTarget(KindEcommerceProject, ...)`；`BuildResultSink` 新建 `ResultSink` + `taskmod.NewSinkRouter()` 并 `sink.Register(router)`，返回 sink 与 router（`backend/internal/taskadapters/ecommerce/runtime.go:10-48`）。

## 2. 业务逻辑（可验证的事实——不迁入）

- `BuildTargetRegistry`：`NewAuthorizer` 失败（nil repo）返回错误；不会返回半装配 registry（`:13-19`）。
- `RegisterTarget`：registry 为 nil→`ErrUnavailable`；否则注册到 `ecommerce_project` 键（`:24-33`）。
- `BuildResultSink`：构造失败返回 `nil,nil,err`；注册失败返回 `nil,nil,err`；成功返回 `(*ResultSink, *taskmod.SinkRouter, nil)`（`:38-48`）。
- 每个 builder 都新建 registry/router，而注释又要求“组合根只持有一个 registry”；两者可能产生多 registry/多 router 的装配分叉（`:22-23` vs `:14,43`）。
- 🛠️ 退役：ecommerce 域不重建；此工厂不迁。

## 3. 连接（谁用它 / 它用什么）

- 历史上游：`cmd/server/bootstrap/ecommerce_bootstrap.go:21`、`repository/taskstore/runtime.go:17`；`ecommerce/authorizer_test.go`/`sink_test.go` 用 builder 测试。
- 历史下游：`authz.Registry`、`task.SinkRouter`、本包 authorizer/sink。
- 绿地：无。

## 4. 反思（旧实现的反面教材或可复用内核）

- “构造时校验依赖、失败不返回半装配对象”值得保留。
- 病灶：工厂各自 new registry + 注释要求单 registry 的冲突，正是旧组合根分散装配的典型；绿地由 `assembly` 一处构造并注入，不提供 `Build*` 工厂。

## 5. 绿地重写落点（What if rewriting）

- 驳回，不迁。
- 通用替代：`assembly` 用 `api.Deps` 一次性构造 `taskadapters.NewTargetAuthorizer`/`NewSinkRouter` 并注册所有**现存** consumer；不为每个域造 `Build*` 函数。

## 6. 证据

- `backend/internal/taskadapters/ecommerce/runtime.go:13-48` — 全文。
- `backend/cmd/server/bootstrap/ecommerce_bootstrap.go:21`、`backend/internal/repository/taskstore/runtime.go:17` — 装配引用。
