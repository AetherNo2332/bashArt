# `text/wire_context.go`

> 域：provider · 角色：按接口类型/声明式适配器解析“思考线格式”（text wire / agent wire）· 迁移判断：保留并重写（改为注册表元数据驱动）· 代码量：约 58 行

## 1. 角色（承担什么）

三个解析函数把 `InterfaceType` + 声明式适配器元数据映射成“文本线格式”字符串（chat-completion / responses / claude-api / gemini / 插件声明的 wire），供思考参数写入、Agent 请求构造与声明式任务选择使用。它不写请求、不校验配置，只决定“按哪条线的规则写思考参数”。

## 2. 业务逻辑（可验证的事实）

- ✅ `DeclaredTextWire(ctx, interfaceType)`：`generation.DeclarativeProtocolAdapterForContext(ctx, interfaceType)` 命中则返回 `adapter.Metadata().TextWire`，否则 `""`（`:11-17`）。`DeclaredAgentWire` 同形状返回 `Metadata().AgentWire`（`:19-25`）。
- ✅ `ThinkingWire(ctx, interfaceType, agent)`（`:29-57`）：
  1. 三个内置接口硬编码优先：`chat-completion`→`protocol.TextWireChatCompletion`；`openai-response`→`TextWireResponses`；`claude-api`→`TextWireClaude`（`:30-37`）；
  2. 其余走声明式：`agent=true` 取 `DeclaredAgentWire`，否则 `DeclaredTextWire`；非空即返回（`:38-44`）；
  3. 仍为空但适配器存在：取 `Metadata().Create`（agent 为 `Metadata().Agent`）的 `protocol.OperationPath`，若 `IsGeminiGenerateContentPath(path)` → `WireGemini`（`:45-53`）；
  4. `interfaceType == ""` → **`protocol.TextWireResponses`**（注释：空 legacy interface 保留 Responses 默认，`:27-28,54-56`）；
  5. 其它未知接口 → `""`（调用方按“不写思考参数”处理）。
- ✅ 设计意图（注释 `:27-28`）：从“声明的操作”解析线格式，而不是从插件 ID 猜格式。
- ❓ 返回 `""` 与“不支持思考”无法区分；`(ctx, interfaceType)` 查适配器的路径依赖上下文里的注册表（`DeclarativeProtocolAdapterForContext` 的实现不在本文件）；空接口回退 Responses 属旧默认，与 PR13“三协议显式统一、禁止隐式回退”方向相反（`greenfield/04-slice2-w1bc-spec.md:70`），绿地应让空/未知接口显式报错。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task_create.go:14,18`（普通文本任务：`DeclaredTextWire`、`ThinkingWire(...,false)`）；`task_agent.go:16`（Agent：`ThinkingWire(..., true)`）；`task_declarative_agent.go:16,45`（`DeclaredAgentWire`、`ThinkingWire(..., true)`）；`wire.go` 内部在 `ThinkingWire` 同包使用。
- 下游：`generation.DeclarativeProtocolAdapterForContext`（声明式适配器注册表，含 `Metadata().TextWire/AgentWire/Create/Agent`）、`protocol`（`TextWire*` 常量、`OperationPath`）、`model`（`ChannelInterface*`）。
- 跨域边：`provider/text → generation`（声明式适配器元数据）；`provider/text → protocol`（线格式枚举）；`provider/text → model`（接口枚举）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：“按声明的元数据解析、不从 ID 猜测”的方向是对的；`Metadata().TextWire/AgentWire` 优先、路径兜底识别 Gemini；agent 与 text 两条 wire 分开解析，反映 Agent 线可能与普通文本线不同的真实情况。
- 反例：同一概念三套字符串（`model.ChannelInterface*`、`protocol.TextWire*`、本地 `WireGemini`）在本函数里混用并做类型转换；解析结果靠 `""` 表示失败/不支持；内置三协议是硬编码 switch，而不是注册表 `Resolve` 的元数据；空接口默认 Responses 是遗留默认，正是 PR13 要消灭的隐式回退来源之一。
- 反例：`DeclarativeProtocolAdapterForContext` 是 context 携带/查找适配器的环境式依赖，`ThinkingWire` 作为包级函数到处被调用，难以单测（需构造 ctx 与注册表）。

## 5. 绿地重写落点（What if rewriting）

- 落点：线格式解析归 `capability/protocol` 的 `Registry.Resolve(interfaceType)`：`Adapter.Metadata()` 直接带 text/agent wire（或 adapter 类型化能力），`capability/provider/text` 从解析出的 adapter 读元数据；`ThinkingWire` 不再作为自由函数存在。
- 必须改变：空接口/未知接口显式报错（不默认 Responses）；线格式用 typed enum；解析不再依赖 context，而是构造期显式传入的注册表；“gemini 路径识别”作为 adapter 元数据的一部分，而非 provider/text 的路径后缀嗅探。
- 要保留：按“声明式操作”而非插件 ID 推断；text/agent 两种 wire 可不同。
- 最小测试点：三内置接口 + 声明式 TextWire/AgentWire + 仅 Create 路径为 Gemini + 空接口 + 未知接口 的解析表；agent=true/false 切换；未知返回显式错误。

## 6. 证据

- `backend/internal/provider/text/wire_context.go:11-25` — `DeclaredTextWire`/`DeclaredAgentWire`。
- `backend/internal/provider/text/wire_context.go:27-58` — `ThinkingWire` 全部分支与空接口默认。
- `backend/internal/provider/text/task_create.go:14-18`、`task_agent.go:16`、`task_declarative_agent.go:16,45` — 调用点。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md:64-71` — 单轴协议注册表、三协议显式统一。
