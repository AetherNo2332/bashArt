# `text/runner.go`

> 域：provider · 角色：Runner + Host 依赖袋（传输/策略回调装配面） · 迁移判断：仅作反例（Host）/ 保留并重写（解析辅助） · 代码量：约 71 行

## 1. 角色（承担什么）

定义 `Host`（13 个函数字段 + `StopReasons` 钩子）与 `Runner{Host}`；`Runner` 用 Host 提供的传输与策略效果组合文本线格式规则，本身不持有仓储、路由、canvas 状态或 Agent runtime（注释 `runner.go:31-35`）。另带三个解析辅助：`ParseAgentToolPayload`、`ProviderPiUsageFromBody`、`NewAgentParser`。

## 2. 业务逻辑（可验证的事实）

- `Host` 字段（`runner.go:14-29`）：`PostJSON`、`PostStream`、`ExecuteProtocol`、`ExecuteStream`、`DeclarativeTask`、`ExecuteCachedAgent`、`ImageInputURL`、`VideoInputURL`、`ResponsePayloads`、`ApplyStrictTools`、`StripStrictTools`、`StrictToolsCompatibilityError`、`RememberStrictToolsRejected`、`StopReasons`（共 13 个函数字段 + 1 个结构钩子）。
- ✅ `ParseAgentToolPayload(payload, wire)` → `ParseAgentPayload(payload, wire, r.Host.StopReasons)`（`runner.go:37-39`）。
- ✅ `ProviderPiUsageFromBody(body, wire)` → `ProjectPiUsage(r.Host.ResponsePayloads(body), wire)`（`runner.go:41-43`）。
- ✅ `NewAgentParser(wire, emit, emitReasoning)`：构造 `AgentStreamOptions{Wire, EmitText, EmitReasoning, ValidatePayload, ParseCompleted}`；`ValidatePayload` 先 `DecodeRawPayload` 再 `ValidatePayload(payload)`；`ParseCompleted` 用 `completedPayload`：解码 → `ParseAgentToolPayload` → `json.Marshal` 回 raw（`runner.go:45-70`）。
- ❓ Host 各字段的具体实现在 `cmd/server/bootstrap`（`host_1.go`、`cloud_agent_stream.go` 等）与 `runtime_runner.go`；本文件只声明形状。
- ❓ 注释说“Input 和 Config 保持 typed，运行时回调与私有传输设置不得跨边界序列化”；是否所有 Host 字段都满足该约束要看 bootstrap。

## 3. 连接（谁用它 / 它用什么）

- 上游：`dispatch.go`、`task.go`、`task_agent.go`、`task_stream.go`、`task_create.go`、`task_declarative_agent.go` 全部以 `r Runner` 方法形式使用 Host；bootstrap 构造 `text.Host`/`NewRuntimeRunner`。
- 下游：`generation`（Config/Input/Media）、`protocol`（RequestSpec）、`agent_payload.go`/`wire_usage.go`/`stream.go` 的实现函数、`agent.go` 的 `AgentStreamOptions`。
- 跨域边：`bootstrap/assembly → provider/text`（装配 Host）；`provider/text → generation`（入参类型）；`provider/text → protocol`（执行契约）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：典型 **Host 依赖袋**——13 个函数字段 + 1 个钩子结构，把传输（PostJSON/PostStream/Execute*）、媒体 URL 解析、响应 payload 投影、strict 兼容判定与进程内记忆全部塞进一个结构；违反绿地 G4（依赖袋 ≤4 函数字段、禁后置注入）。
- 反例：`Host` 名为“host 提供的传输与策略效果”，实际承载了业务策略（strict 降级、是否 remember）与可变态，导致 `Runner` 的行为依赖装配方实现，单测必须手工伪造一堆回调（见 `runner_test.go:39`）。
- 反例：`Runner` 为值接收者但 Host 含闭包，可被 `runtime_runner.go` 复制后覆盖部分字段；没有编译期保证“必须全部设置”，漏配会在运行时空指针 panic。
- 可复用内核：`NewAgentParser` 把流式解析的 payload 校验/完成态二次解析统一注入，保证文本与 Agent 共用一套 SSE 语义；`ProviderPiUsageFromBody` 把 usage 投影集中一处。

## 5. 绿地重写落点（What if rewriting）

- 落点：删除 `Host` 整体。`capability/provider/text` 子包只接收：①各协议适配器；②中性的 `Fetch`/流式执行端口（`assembly` 用 `foundation/outbound` 适配注入）；③少量纯解析选项（如 stop reason 表）。"strict 兼容判定/记忆"属独立请求兼容策略模块，不放进文本适配器。
- 必须改变：依赖袋拆成窄接口（每个接口 1–2 方法）；禁运行时覆盖字段的 `NewRuntimeRunner`；解析辅助（payload 校验、usage 投影）做成纯函数 + 注入的选项，不依赖 Host。
- 最小测试点：`NewAgentParser` 对三种 wire 的 emit text/reasoning 与 completed 二次解析；usage 投影与 stop reason 映射；端口缺省/失败返回错误（无 nil panic）。

## 6. 证据

- `backend/internal/provider/text/runner.go:11-35` — Host 字段与 Runner 定义。
- `backend/internal/provider/text/runner.go:37-70` — 三个解析辅助。
- `backend/internal/provider/text/runner_test.go:39` — 测试需手工伪造 `Host.ExecuteCachedAgent`。
- `backend/internal/provider/text/runtime_runner.go:28-40` — 构造期覆盖 Host 字段。
