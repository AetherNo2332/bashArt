# `text/dispatch.go`

> 域：provider · 角色：文本任务统一分派顺序（用例编排） · 迁移判断：收敛合并 · 代码量：约 57 行（不含测试）

## 1. 角色（承担什么）

用 `DispatchHooks`（`Plan`/`PostProcess`/`Validate` 三个回调）把“产品域规划批次”和“受保护提示词模板校验”挡在文本 provider 之外，同时规定文本任务唯一的执行顺序：agent 资源展开 → 可选 Plan → 普通文本执行 → 后处理 → 模板结果校验。属于用例编排层。

## 2. 业务逻辑（可验证的事实）

- ✅ 顺序固定（`dispatch.go:22-56`）：
  1. `input.AgentRequests != nil` → `generation.ResolveAgentResourcePlaceholders(input, true)`，再 `r.RunAgentToolTask(ctx, resolved)`，**直接返回**（跳过 Plan/PostProcess/Validate，`dispatch.go:23-29`）；
  2. 否则若 `hooks.Plan != nil`，调用它；`handled == true` 时跳过 `RunTextTask`，否则 `RunTextTask`（`dispatch.go:30-45`）；
  3. `PostProcess(userID, input, result)` 就地改 result（`dispatch.go:46-50`）；
  4. 仅当 `promptTemplateOperation != ""` 且 `hooks.Validate != nil` 时校验（`dispatch.go:51-55`）。
- ❓ `Plan` 的语义是“产品域规划批次”，即普通文本任务返回 `handled=false`；具体哪些产品/模板走 Plan/PostProcess/Validate 由 bootstrap 装配的 hooks 决定，不在本文件。
- ⚠️ 观察：agent 分支直接 return，受保护模板校验对 agent 结果不执行；若未来模板任务可能带 `AgentRequests`，这是顺序漏洞，需确认（`dispatch.go:23-29` vs `51-55`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/generation_dispatch.go:29` 调用 `s.text.DispatchTask(...)` 并注入 `text.DispatchHooks`（`generation_dispatch.go:20-40`）。
- 下游：`generation.ResolveAgentResourcePlaceholders`、`r.RunAgentToolTask`、`r.RunTextTask`（`runner.go`）以及调用方回调。
- 跨域边：`bootstrap/assembly → provider/text`（用例编排入口）；`provider/text → generation`（输入类型与占位符解析）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：一个 provider 包里的“分派器”用三个函数回调把产品分支、后处理、模板校验反向注入，形成典型依赖倒置 + 依赖袋；调用顺序是本域业务规则，却由外部回调决定是否生效，难以测试和推理。
- 反例：agent 分支提前返回绕过后续校验，说明“唯一分派顺序”只是注释承诺，没有结构保证。
- 可复用内核：优先级本身（agent 专用路径 > 产品规划 > 普通文本 > 后处理 > 模板契约校验）是业务事实，绿地要在 task/生成用例层显式表达。

## 5. 绿地重写落点（What if rewriting）

- 落点：不放在协议适配器 `capability/provider/text`。应落在 `capability/task` 的文本执行用例（或 `capability/generation` 提交/执行编排）里，用显式分支与类型化结果表达同一优先级；provider 只提供 adapter。
- 必须改变：把三个回调换成装配层注入的窄端口（或 task 直接按操作路由）；agent 路径若也受模板契约保护，补上校验或明确豁免。
- 最小测试点：四条顺序断言（agent 短路；Plan handled 时不执行 RunTextTask；PostProcess 被调用；promptTemplateOperation 非空才 Validate）。

## 6. 证据

- `backend/internal/provider/text/dispatch.go:9-17` — `DispatchHooks` 三回调与语义注释。
- `backend/internal/provider/text/dispatch.go:22-56` — 分派顺序与提前返回。
- `backend/cmd/server/bootstrap/generation_dispatch.go:20-40` — 唯一调用方与 hooks 注入。
