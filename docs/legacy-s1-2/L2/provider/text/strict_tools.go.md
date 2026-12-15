# `text/strict_tools.go`

> 域：provider · 角色：严格工具（strict tools）请求体开关与回退剥离 · 迁移判断：改判修订 · 代码量：约 43 行

## 1. 角色（承担什么）

两个纯函数：`ApplyStrictTools` 给请求体里每个 `tools[].function` 打上 `strict: true`；`StripStrictTools` 在“上游不支持 strict”时把所有 `function.strict` 删掉并报告是否变更。属于请求兼容性整形。

## 2. 业务逻辑（可验证的事实）

- ✅ `ApplyStrictTools(body, enabled)`：`enabled=false` 或 `body==nil` 或 `tools` 不是非空 `[]interface{}` → 不做任何事；对每项取 `map[string]interface{}` 的 `function`，存在则设 `function["strict"]=true`（`strict_tools.go:3-19`）。
- ✅ `StripStrictTools(body)`：`body==nil` / `tools` 类型不符 → 返回 false；逐项删除存在的 `function["strict"]`，只要删过一个就返回 true（`strict_tools.go:22-43`）。
- ✅ 消费方式：`task_agent.go:64` 先打 strict；请求失败且 `input.TextOptions.StrictTools` 为真且 `Host.StrictToolsCompatibilityError(err)` 为真时，复制 body、`StripStrictTools` 后**重试一次**，并 `Host.RememberStrictToolsRejected(channelID, channelModelKey)`（`task_agent.go:105-112`）。
- ❓ `StrictToolsCompatibilityError` 的判定与 `RememberStrictToolsRejected` 的学习/存储语义在 `Host`（bootstrap）里，本文件看不到；兼容状态是否按渠道-模型全局缓存、是否有 TTL，见 `runner.go` 的 `Host` 字段与 bootstrap。
- ❓ 自动降级会退回非 strict 工具调用；对需要保证 schema 严格性的业务，这是**静默削弱契约**，需确认哪些协议/模型允许降级。

## 3. 连接（谁用它 / 它用什么）

- 上游：`Runner` 通过 `Host.ApplyStrictTools` / `Host.StripStrictTools` 函数字段调用（`runner.go:24-25`）；`task_agent.go:64,106` 与 `task_declarative_agent.go:37` 使用；`cmd/server/bootstrap/cloud_agent_stream.go:224-225` 绑定包函数。
- 下游：无 IO；只操纵 `map[string]interface{}`。
- 跨域边：`bootstrap → provider/text`（兼容性策略与“记住拒绝”状态在 bootstrap/Host 中）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：strict 标记的精确作用范围（只改 `tools[].function.strict`，不碰顶层）；剥离逻辑幂等且报告 changed。
- 反例：自动回退 + 全局/进程内“记住该渠道模型拒绝 strict”是隐藏的降级与可变状态：同进程内不同请求行为漂移，多实例不一致，且静默降低工具 schema 保证。`StripStrictTools` 移除的是安全/正确性约束，不是格式兼容。
- 反例：兼容性判定/记忆在 `Host` 回调里，文本包看不到状态归属，测试无法覆盖真实降级路径。

## 5. 绿地重写落点（What if rewriting）

- 落点：纯函数归 `capability/provider/text/internal`；兼容性策略属于模型/渠道能力声明的“请求兼容”子包（可在 `capability/provider` 的请求兼容模块），不允许隐式 HTTP 重试降级。
- 必须改变：把“是否支持 strict”变成显式的渠道能力/请求选项决策（由 task 在首次调用前决定或显式返回错误）；删除进程内记忆状态，若必须缓存则按 G4 落 DB/Redis 并由注入端口管理。按 PR13 新口径，失败语义不得被传输层吞掉（`greenfield/05-gen2-impact-and-legacy-distillation.md:28`）。
- 最小测试点：空 body、无 tools、非 map、已有 strict、删除后二次调用 changed=false；strict=false 不改；降级不被自动触发（或按显式策略返回可解释错误）。

## 6. 证据

- `backend/internal/provider/text/strict_tools.go:3-43` — 施加/剥离两个函数。
- `backend/internal/provider/text/task_agent.go:64,105-112` — strict 自动降级重试与 `RememberStrictToolsRejected`。
- `backend/internal/provider/text/task_declarative_agent.go:37` — 声明式 agent 也施加 strict。
- `backend/internal/provider/text/runner.go:24-25` — Host 函数字段。
