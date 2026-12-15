# `workflow_runner.go`

> 域：generation · 角色：工作流匹配/执行回调适配为 `WorkflowRunner` 端口 · 迁移判断：收敛合并 · 代码量：约 18 行（非空）

## 1. 角色（承担什么）

`WorkflowFunc` 用两个函数字段 `Match`/`Run` 实现 `WorkflowRunner` 接口：`IsWorkflowInterface` 调 Match，`RunWorkflow` 调 Run；Run 为空时返回 `ErrExecutionUnavailable`。注释说明它只是组合根回调的适配，不是新聚合对象（`:3-6`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 无独立业务规则：`Match==nil` → false；`Run==nil` → `ErrExecutionUnavailable`；否则转发（`workflow_runner.go:7-23`）。
- ✅ 编译期断言 `var _ WorkflowRunner = WorkflowFunc{}`。

## 3. 连接（谁用它 / 它用什么）

- 上游：组合根 `generationPorts` 注入 `Deps.Workflow`；`Engine.runsWorkflow/RunMode` 使用。
- 下游：`ErrExecutionUnavailable`（`execution_context.go:14`）。
- 跨域边：generation → 组合根工作流运行时（`tools/workflow/application`）；绿地由 `capability/provider` 的 workflow 适配或 task 直接编排，不经 generation。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：函数适配器的最小形态（避免 generation import 工作流实现）。
- 反例：本质是“回调袋”模式的一环；`Match`/`Run` 的真值由组合根在运行时决定，engine 无法在编译期保证工作流端口完整；绿地若保留工作流，应有显式接口/注册表，而非函数回调。

## 5. 绿地重写落点（What if rewriting）

- 落点：随 RunningHub 工作流一起延后或归 `capability/provider`；generation 不需要此文件。
- 保留：若保留工作流，保留“接口匹配 + 执行”语义；改变：不通过 generation 的回调端口。
- 最小测试（若迁）：Run 为空失败；Match 透传。

## 6. 证据

- `backend/internal/generation/workflow_runner.go:7-23` — 全部实现。
- 使用：`backend/internal/generation/engine.go:86-88,114-116,150-152`。
