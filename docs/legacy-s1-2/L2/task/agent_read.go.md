# `agent_read.go`

> 域：task · 角色：Agent 读任务诊断（作用域隔离） · 迁移判断：收敛合并 · 代码量：约 105 行

## 1. 角色（承担什么）

给 Agent 工具读任务事实的入口，不写库。读取 `AgentReadPort`，校验调用参数、任务归属与业务作用域，返回诊断 JSON 加 `status`/`text`。

## 2. 业务逻辑（可验证的事实）

- ✅ `decodeTaskReadObject`：只接受单个 JSON 对象，`DisallowUnknownFields`，禁止尾随 JSON（`agent_read.go:80-98`）。
- ✅ 作用域：先要求 `value.ProjectID == scope.ID`；`scope.Isolated` 时，有 `AgentRunID` 走 `runScope` 反查 `(kind,id)` 必须匹配；无 AgentRunID 仅 `scope.Type=="canvas"` 可走 `AgentTaskCanvas` 且 owner+canvas 匹配（`agent_read.go:43-61`）。不通过统一报“不能读取其他业务对象的任务”。
- ✅ 输出 `status` 与 `text`（从 ResultJSON 提取并截断 4000 runes），诊断来自 port（`agent_read.go:62-75`）。
- ✅ 空 port / typed-nil 拒绝（`agent_read.go:100-110`）。

## 3. 连接（谁用它 / 它用什么）

上游：Agent 工具层（`task_get` 等）；下游：`AgentReadPort`（组合根实现：归属读取、诊断、canvas 归属查询）与 `provider/text.TaskResultText`。跨域边：Agent 工具 → task 诊断读面。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：task 直接 import `provider/text` 做文本提取；`AgentReadScope`/`runScope` 这类 Agent 业务作用域类型进入 task 公共包，任务核心认识 Agent 与 canvas。内核：严格参数单对象 + 双重归属（owner+业务域）校验值得保留。

## 5. 绿地重写落点（What if rewriting）

任务事实投影放 `capability/task/view`；Agent 作用域检查放 `capability/taskadapters`（或 agent 侧）——消费域只拿 owner-scoped snapshot 再自行判 run/canvas 归属。task 不依赖 provider/text。最小断言：跨 project、跨 run、跨 canvas 三路径均拒绝；未知字段/尾随 JSON 拒绝。

## 6. 证据

`backend/internal/task/agent_read.go:26-75,80-110`；调用方在 `backend/internal/agent/**`（相邻域，不建 L2）。
