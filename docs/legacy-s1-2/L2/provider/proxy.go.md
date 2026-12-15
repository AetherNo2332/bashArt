# `proxy.go`

> 域：provider · 角色：系统代理（/api/ai/custom）路径与鉴权策略 · 迁移判断：明确退役 · 代码量：约 84 行

## 1. 角色（承担什么）

给旧“系统代理”入口（`/api/ai/custom`、`handler/system_proxy_request.go`）提供三件事：从已安装协议的 metadata 推出可代理的 POST 路径白名单；给代理请求写鉴权头（声明式协议走 protocol auth，内置接口走硬编码回退）；判断路径是否 chat-completion。属于“代理策略/兼容层”，依赖 `protocol`、`generation`、`model`、`net/http`。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`SystemProxyDeclaredPostPaths(id)`：解析协议 metadata；非 `Execution=="declarative"` 返回 nil；遍历 `metadata.Create` 与 `metadata.Agent` 的 `"METHOD /path"` 摘要，仅取 POST，经 `SystemProxyComparablePath` 归一后去重（`generation.ContainsCapabilityString`）返回（`proxy.go:27-43`）。
- ✅ 沿用：`SystemProxyComparablePath(path)`：删 `?`/`#` 之后内容；空或非 `/` 开头返回 `""`；有显式版本前缀则剥掉（`RequestAPIPathPrefix`）；去首尾斜杠后只剩 `/` 返回 `""`（`:44-60`）。用于把不同版本前缀的等价路径归一比较。
- ✅ 沿用：`ApplySystemProxyAuth(req, channel, id)`：req/channel 为 nil → `generation.ErrExecutionUnavailable`；若协议声明式且 `metadata.Auth.Type != ""` → `generation.ApplyProtocolAuth`（传 APIKey/SecretKey、`ChannelAPIFormatForProtocol(channel.APIFormat, id)`、`metadata.Auth`）；否则 `ApplySystemProxyBuiltinAuth`（`:61-70`）。
- ✅ 沿用（内置回退）：`ApplySystemProxyBuiltinAuth`：`GeminiVeo`/`GeminiImage` → `x-goog-api-key`；`ClaudeAPI` → `x-api-key` + `anthropic-version: 2023-06-01`；默认 `Authorization: Bearer`（`:71-81`）。
- ✅ 沿用：`SystemProxyChatCompletionPath(path)`：`protocol.TextWireForPath(path) == TextWireChatCompletion`，用于 token 计费代理只认 chat-completion 路径（`:82-84`；`handler/auth.go:318`）。
- 🛠️ 改判/退役：`/api/ai/custom` 代理是遗留路由，W1 暂缓且不收敛进 `task`（distilled/02 §四.3、§三.1“旧仓 handler/security.go 与 provider/proxy.go 另有硬编码代理白名单，需结合实际 channel_models 配置确认存活量”）；绿地不照搬本文件的 http.Request 鉴权实现与内置接口硬编码回退。

## 3. 连接（谁用它 / 它用什么）

- 上游：`handler/system_proxy_ports.go:35-38` 声明窄接口；`handler/system_proxy_request.go:26,36` 调用 `ApplySystemProxyAuth` 与 URL 拼接；`handler/auth.go:309,318` 用 `SystemProxyDeclaredPostPaths` 与 `SystemProxyChatCompletionPath` 做代理授权/计费判定。
- 下游：`protocol.Registry.Resolve → Metadata`、`generation.ApplyProtocolAuth`/`ChannelAPIFormatForProtocol`/`ErrExecutionUnavailable`/`ContainsCapabilityString`、`model.ChannelInterfaceType`、`net/http`。
- 跨域边：`handler → provider → protocol/generation`；绿地若恢复代理，应归 `capability/provider/transport` 的 auth 策略 + `protocol` 元数据，不应由 handler 直接拿 `*http.Request` 调 provider。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：`ProxyPolicy` 是带 `Registry func() *protocol.Registry` 函数字段的可变策略对象（`proxy.go:11`），靠运行时取 registry；与 `provider/registry.go` 的全局注册表一起构成“后置注入 + 全局状态”（G4 禁止）。
- 反例：两条鉴权路径并存——声明式走 `protocol.Metadata.Auth`，否则回退到内置 switch 的硬编码头。回退的默认分支是 Bearer，未知接口会静默按 OpenAI 格式发 key；且 `ApplySystemProxyAuth` 直接改 `*http.Request`，net/http 泄漏进 provider 根包（G5 禁）。
- 反例：路径白名单来自 metadata 摘要字符串的 `strings.Cut(" ")` 解析，依赖 `"METHOD /path"` 的隐式格式；`SystemProxyComparablePath` 又用一串版本前缀做剥离，和 `url.go` 的前缀表各维护一份，容易漂移。
- 可复用内核：只允许声明的 POST 路径被代理（白名单防任意路径转发/SSRF 的关键）；鉴权优先走协议声明、内置接口按已知格式补齐 `anthropic-version` 等头；chat-completion 才按 token 计费的判定；`req/channel == nil` 时 fail-closed 返回不可用。

## 5. 绿地重写落点（What if rewriting）

- 落点：**不迁入 W1**（`/api/ai/custom` 延后）。若未来恢复：路径白名单由 `protocol.Registry` 的 manifest 声明式生成，鉴权头由 `capability/provider/transport` 的 `RequestSpec.Auth` 策略生成；不写 `*http.Request`、不设 `ProxyPolicy` 函数字段、不依赖全局 registry。
- 保留：白名单只取协议声明的 POST create/agent 路径；同路径版本前缀归一比较；未知协议/缺失鉴权声明不得放行，不能默认 Bearer；chat-completion 判定。
- 改变：取消内置接口 switch 回退或将其改为协议 manifest 的 `Auth` 声明；白名单以结构化 `(method,path)` 列表提供；版本前缀表只在 transport 的 URL 归一处维护一份。
- 最小测试点：非 declarative 协议返回空；`Create`/`Agent` 摘要解析与去重；版本前缀归一（`/v1/...` vs `/v2/...`）；声明式 auth 优先、缺失时不回退默认 Bearer；nil 入参错误。

## 6. 证据

- `backend/internal/provider/proxy.go:11-26` — `ProxyPolicy` 函数字段与 metadata 解析。
- `backend/internal/provider/proxy.go:27-60` — 声明 POST 路径推导与 `SystemProxyComparablePath` 归一。
- `backend/internal/provider/proxy.go:61-81` — 鉴权双路径与内置回退。
- `backend/internal/provider/proxy.go:82-84` — chat-completion 路径判定。
- `backend/internal/handler/system_proxy_request.go:26,36` — 代理请求调用点（`*http.Request` 传入）。
- `backend/internal/handler/auth.go:309,318` — 白名单与计费判定调用点。
- `backend/cmd/server/bootstrap/legacy_system_proxy_protocol_test.go:23-73` — 路径白名单/鉴权/chat 判定断言。
- `PR13 docs/distilled/02-task-generation-models.md` §三.1、§四.3 — 代理白名单待确认、`/api/ai/custom` 延后。
