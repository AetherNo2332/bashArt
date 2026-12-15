# `application/workbench_api.go`

> 域：creationplatform · 角色：工作台请求投影的导出包装（`WorkbenchTaskRequest`/`WorkbenchPlatformRequest`） · 迁移判断：明确退役 · 代码量：约 21 行

## 1. 角色（承担什么）

把 `workbenchTaskRequest`/`workbenchPlatformRequest`（`workbench.go:60-122`）以“只投影不提交”的形式导出，供旧工作台/画布/agent 适配器复用同一套参数与模型选择策略（`workbench_adapter` 的端口与 `GenerationRuntime` 的私有 policy 共用）。

## 2. 业务逻辑（可验证的事实）

- ✅ `WorkbenchTaskRequest(userID, projectID, req workbench.TaskInput, resolved *workbench.TaskResolution, traceID, requestID)`（`:10-15`）：`s.ready()` → `workbenchTaskRequest(...)` 返回 `TaskRequest`（含 `Input` raw、`RouteKind`、`WorkbenchKind`、Model 兜底、metadata/槽位）——不提交、不落库。
- ✅ `WorkbenchPlatformRequest(projectID, req, resolved)`（`:19-21`）：直接调 `workbenchPlatformRequest` 返回 `cp.GenerationRequest`——不提交，不需要 `GenerationRuntime` 已装配。
- ✅ 两者把“工作台解析结果 → 平台请求/任务意图”的转换复用给“提交”和“预览/审批”两条路径；`WorkbenchPlatformRequest` 仍带 `Business.Application:"ecommerce"`、`ProjectID` 等字段（`workbench.go:117-120`）。
- ⚠️ 这是旧壳“私有函数变导出端口”的典型：为了让别的包复用，就在 CP 里加两个导出 wrapper，而非把纯转换函数放 workbench/generation；新仓 `modules/workbench` 内部自有 `resolved → Intent` 转换，不需要 CP 导出。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧工作台/审批/画布适配（`grep` 快照生产代码未见明确调用点；`cmd/server/bootstrap` 测试/旧适配引用可能，❓ 以实际调用为准）；`workbench.go` 同文件函数。
- 下游：`workbench.go` 的 `workbenchTaskRequest`/`workbenchPlatformRequest`；`workbench` 包类型、`cp` 类型。
- 跨域边：`creationplatform → workbench`（输入/解析类型），`→ generation`（GenerationRequest 形状）。绿地：归 `modules/workbench`；`generation` 只接收解析后的能力/参数；不再导出 CP 的 `Workbench*Request`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：转换函数同时服务“提交”与“预览”，被拆成内部 + 两个导出 wrapper，且 `WorkbenchPlatformRequest` 不要求运行时已装配（与 `WorkbenchTaskRequest` 行为不一致——一个要 `ready()`，一个不要）。
- 可复用：无独立规则；其背后的参数/参考/模型选择规则见 `workbench.go` 的 L2。
- 变化：`GenerationRequest`/`TaskRequest` 双形状的转换在新仓不存在：`modules/workbench` 直接构造 `task/api.Submission{Intent,...}`（`modules/workbench` 的 `api.TaskSubmission` + assembly adapter），不需要 CP。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**。预览/审批若需“只投影不提交”，由 `modules/workbench` 的 `catalog.Resolve` + `task.QuoteTask`（TSK-05）完成；`api.Tasks` 窄端口只暴露 `Submit`/`Quote`/`List`。
- 保留：解析结果到任务意图的同一转换（提交与预览共用，不两套）。
- 最小测试：预览不创建任务/不冻结；提交与预览对同一解析得到同一 intent/价格；无 ecommerce 字段。

## 6. 证据

- `backend/internal/creationplatform/application/workbench_api.go:8-21` — 两个导出 wrapper。
- `backend/internal/creationplatform/application/workbench.go:60-122` — 背后的转换实现。
- `backend/internal/creationplatform/application/generation_contract.go:50-55` — `WorkbenchPort`（同一组能力的旧端口）。
