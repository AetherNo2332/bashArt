# `text/doc.go`

> 域：provider · 角色：包级职责声明（边界文档） · 迁移判断：收敛合并 · 代码量：约 23 行

## 1. 角色（承担什么）

`text` 包的包注释，声明它只拥有文本生成的**线格式规则**：请求/响应投影、thinking 链、流式 usage、SSE 与 agent 流解析、@mention 规范化、文本回放读规则。同时声明它不是传输层：不发网络请求、不开 DB、不碰 task 状态；重试/租约/计费/HTTP/SSRF/媒体存储都留在别的域。

## 2. 业务逻辑（可验证的事实）

- 声明的职责：`thinking`/`usage` 规则投影到请求/响应 map；流解析消费调用方交进来的字节并通过回调报 delta；agent 请求展开把协议中立的 canonical request 变成各 wire 请求体；replay 只经 `ReplayStore` 端口读，不 import repository/task（`doc.go:1-17`）。
- 声明的非目标：task 状态机、重试、租约、计费、cloud agent 会话、HTTP 客户端、SSRF 策略、媒体存储（`doc.go:19-22`）。
- ❓ 声明与实现不完全一致：包内 `task.go`/`task_agent.go`/`task_stream.go`/`task_create.go` 实际编排了“构造请求 → 经 `Host` 回调 POST → 解析响应 → 组装结果”的执行流程，`SubmitProtocolCreate` 还走 `Host.ExecuteProtocol`（`task.go:14`、`task_agent.go:88`、`task_stream.go:18,62,83`、`task_create.go:28,38`）。所以“text 只回答如何编解码”是**目标**而不是现状；迁移判断以现状为准。

## 3. 连接（谁用它 / 它用什么）

- 上游：包整体被旧仓 `cmd/server/bootstrap`（`generation_dispatch.go`、`host_1.go`、`cloud_agent_stream.go`）与 `ecommerceagent/application/agent_provider.go` 消费。
- 下游：实际 import 了 `generation`、`model`、`protocol`、`outbound`（仅 geminicache）、`kernel` 与 `analytics`（`runtime_runner.go`），并不是注释宣称的“纯线格式”。
- 跨域边：`provider/text ↔ generation`（请求/结果类型、压缩、dataURL、replay 端口类型）、`provider/text → protocol`（RequestSpec/Adapter 形状）、`provider/text → kernel`（错误分类）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：把“文本线格式规则”与“执行/状态/计费”分开的**意图**是正确的，也是绿地 `capability/provider/text` 只做协议适配、task 拥有执行生命周期的雏形。
- 反例：注释承诺 transport-free / 不碰 task，但包内实际存在 `Runner` 执行编排（含 HTTP 回调、取消、strict-tools 回退、缓存 agent 执行）并直接依赖 `generation` 的业务类型。文档边界大于实现边界，是旧包“大而全”的来源：后来者按 `doc.go` 以为可以单独复用，实际上必须装配整个 `Host`。
- 反例：包级职责靠注释声明，没有编译器边界。绿地要用 G2/G5（import 图 + `internal/` 禁 `net/http`、禁兄弟具名类型）把这类承诺变成门禁。

## 5. 绿地重写落点（What if rewriting）

- 落点：保留 `capability/provider/text/` 作为文本协议适配子包（`chat-completion` / `openai-response` / `claude-api` 三协议），纯线格式与解析放 `text/internal`；执行只用注入的中性 `Fetch` 端口，不 import `capability/generation` 内部类型。
- 必须改变：把注释里的“非目标”真正落到依赖图上——执行/重试/取消/回放存储归 `capability/task` 与 `capability/generation`，`text` 不再持有 `Runner`/`Host` 编排。协议选择走 `capability/protocol` 单轴注册表，不再有硬编码回退链（PR13 `greenfield/04-slice2-w1bc-spec.md` §1.3、`distilled/02-task-generation-models.md:78`）。
- 最小测试点：`capability/provider/text` 的 import 集不含 `capability/task` 内部与 `net/http`；表驱动覆盖三协议的 Build/Parse + 流式 delta。

## 6. 证据

- `backend/internal/provider/text/doc.go:1-23` — 职责与非目标声明。
- `backend/internal/provider/text/task.go:14`、`task_agent.go:88`、`task_stream.go:18,62,83`、`task_create.go:28,38` — 包内实际执行/传输调用，与注释边界不一致。
- `backend/internal/provider/text/runtime_runner.go:6-8` — 对 `analytics`、`generation`、`protocol` 的依赖。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md:64-71` — 绿地 `capability/provider` 子包与 `protocol.Adapter` 形状。
