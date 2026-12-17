# Slice 4 边界裁定补充（Agent 管理面与 Context Provider）

> 性质：对 PR12 `domain-package-discipline-2026-12-14.md` 的 Slice 4 补充裁定，随 `02-slice4-agent-sdk-v2-alignment.md` 使用。
> 目标仓：`D:\DevProjects\bashArt-greenfield`。旧仓只读参考。

## 裁定 1：统一面板管理 API

**结论**：管理 API 归 `capability/agent/surface/http`；不新增顶层 `surface/` 组合层。

- `/agent/conversations`、`/agent/runs` 的路由、鉴权上下文、请求解码、响应信封、SSE 全部在 `capability/agent/surface/http`。
- `capability/agent/surface/http` 只 import `capability/agent/api` 与 `capability/agent` 门面；**不得 import 任何 `modules/**` 或兄弟能力包实现**。
- 面板需要的跨域展示字段（剧集标题、画布名、模型显示名）通过 `capability/agent/api/deps.go` 的窄端口注入，由 `assembly/agent.go` 用对应域的 `api` 适配：
  ```go
  type Deps struct {
      ScopeView func(ctx context.Context, ref ScopeRef) (ScopeView, error)
      ModelView func(ctx context.Context, modelID string) (ModelView, error)
  }
  ```
- 不新建 `backend/surface/`；若投影逻辑膨胀，在 `capability/agent/surface/http` 内部拆文件/子包，不拆新顶层。
- `assembly` 只做端口适配与注入，不在 HTTP 请求路径里承载业务编排。

**理由**：保持五类顶层；避免第二个“认识全世界”的聚合容器；`agent` 拥有自己的管理面，跨域只经窄端口。

## 裁定 2：Agent Context Provider

**结论**：混合方案。

- `capability/agentcontext` 是唯一 runner：Provider 接口、执行顺序、预算、去重、Fragment 合并都在这里；**不得 import `modules/**`**。
- `modules/<域>/surface/agent/context` 实现 `agentcontext.Provider`：只依赖本域窄端口 + `capability/agentcontext/api`，不拥有 runner、不排序、不预算、不去重。
- `assembly/agent.go` 只做注册：把各域 `surface/agent/context` 的 Provider 加入本次 run 的 provider 列表。
- 纪律扩展：`surface/agent/` 允许 `{tools, command, context}` 三个同级目录；`context` 只实现 `agentcontext.Provider`，不是第四种门面。
- 业务域 context provider 读取画布/剧集/资产时，使用 `api/deps.go` 窄端口（如 `CanvasReviewSource`），由 `assembly` 注入；不得直接 import canvas/critique 内部或 store。
- `canvascommand` 运行时（plan/execute/gate）归 `agent` 侧；若域内保留词汇/字段声明形状则落 `modules/canvas/surface/agent/command/`，与 `tools/`、`context/` 同级互不 import。

**理由**：业务事实留在业务域，runner 只有一份；避免 `agentcontext` 反向依赖 modules，也避免 assembly 承载上下文业务逻辑。

## 裁定 3：Critique 报告/输入指纹归属

**结论**：`modules/critique` 自有 store；canvas 节点只允许保存不透明 `reportId` 引用（如 UI 需要），不保存报告正文/JSON。

- 表/存储（建议，最终以 Slice 4 migration 为准）：
  - `critique_reports(id, owner_user_id, source_scope_type, source_scope_id, source_object_id, source_version, input_fingerprint, rubric_version, status, created_at, updated_at)`
  - `critique_report_versions(report_id, version, payload_json, created_at)`（不可变版本；payload 只含报告/问题/建议，不含图片/URL/Cookie）
  - `critique_rubric_versions(version, payload_json, created_at)`（rubric 可追溯）
- `SourceRef` 由 critique 自己的 `api` 定义：`{ScopeType, ScopeID, ObjectID, Version, Kind}`；不 import canvas 节点类型。
- 过期判定：`input_fingerprint`（图片/输入摘要）+ `source_version` + `rubric_version` 任一变化即标记报告过期；重新批改产生新版本，不覆盖旧版本。
- 访问：报告读取/写入只经 `modules/critique/api`；`surface/agent/tools`、`surface/agent/context` 与 `surface/http` 都走同一 API；跨账号/跨 scope 由 critique 按 owner/scope fail closed。
- canvas 侧不新增报告字段；若节点 UI 需要显示“已批改”，只存 `reportId` 引用，读报告时调 critique API。禁止把报告 JSON、问题列表、grounding 坐标塞进 canvas node/slot 字段。
- 不新建独立队列/服务；第一版报告生成复用 `task`/`generation` 的普通任务（如需要），critique 只持有报告与 rubric 数据。

**理由**：报告是 critique 的业务产物，版本/指纹/rubric 生命周期与 canvas 节点编辑生命周期不同；塞进 canvas 节点会导致节点模型膨胀、版本冲突和跨域写入。

## 守卫补充（Slice 4）

1. `capability/agent/**` 不得 import `modules/**`、`capability/{tools,skills}/**` 的实现；只可 import `foundation/toolapi`、`capability/agentcontext/api`、`capability/agentreceipt/api` 等纯契约。
2. `capability/agent/surface/http` 不得 import `modules/**`；跨域字段必须经 `api/deps.go`。
3. `modules/<域>/surface/agent/context` 不得 import 兄弟域；不得包含 runner/排序/预算/去重。
4. `assembly/**` 是唯一同时 import `capability/agent` 与各域 provider 实现的位置。
5. 不存在 `backend/surface/**` 顶层；出现即失败。
6. `surface/agent/context` 只实现 `agentcontext.Provider`；不得导出工具名/schema（工具仍在 `surface/agent/tools`）。

## 对旧 M6 的影响

- 旧 `handler/agent_management.go` + `cmd/server/agent_management.go` 的拆分在新仓收敛为 `capability/agent/surface/http` + `assembly/agent.go`，不再有 handler/cmd 两层转发。
- 旧 `agentmanagement` 的持久化/worker/dispatcher 行为作为参考，重写进 `capability/agent/store` 与 `capability/agent/{session,message,run,...}`；不复制目录。
- 旧 `agentcontext` 的 ProviderRunner/预算/去重行为作为参考，重写进 `capability/agentcontext`；业务 provider 落到各域 `surface/agent/context`。

## 裁定状态

Slice 4 边界已全部裁定：管理 API、Context Provider、Critique 报告/输入指纹归属均已落定。后续实现按本文件与 `02-slice4-agent-sdk-v2-alignment.md` 执行。
# R02b 归属变更（2026-12-17，已实施）：`capability/agent`、`capability/agentcontext` 与 `/internal-agent` 归属已退役，现行边界见 [04-r02b-agent-worker-process-migration.md](04-r02b-agent-worker-process-migration.md)。

