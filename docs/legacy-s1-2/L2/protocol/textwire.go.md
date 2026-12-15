# `protocol/textwire.go`

> 域：protocol · 角色：文本线格式识别（路径/BaseURL 启发） · 迁移判断：收敛合并 · 代码量：约 77 行

## 1. 角色（承担什么）

定义宿主能流式解析、能补思考参数/工具选择/用量统计的三种“文本线”标识，并用端点路径/操作摘要/BaseURL 形态把上游归到其中一种；识别不出则返回空，表示“完全按插件自己的映射处理”。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：常量三种线：`TextWireChatCompletion="chat-completion"`、`TextWireResponses="responses"`、`TextWireClaude="claude-api"`（`textwire.go:8-12`）。注意 `TextWireResponses` 的值是 `responses`，而内置 adapter 的 ID 是 `openai-response`——两者不是同一个键，宿主判断的是线格式而不是协议 ID。
- ✅ 沿用：`TextWireForPath`：先转小写、去 `?`/`#` 之后、去尾部 `/`；后缀 `/chat/completions` → chat-completion；`/responses` → responses；`/messages` → claude-api；否则空（`textwire.go:16-32`）。
- ✅ 沿用：`TextWireForOperation("METHOD /path")` 只在方法为 `POST`（大小写不敏感）时识别；缺方法/路径返回空（`textwire.go:35-41`）。
- ✅ 沿用：`OperationPath` 从操作摘要切出路径（`textwire.go:44-50`）。
- ✅ 沿用：`AnthropicWireForBaseURL`：BaseURL 含 `api.anthropic.com`，或含 `/anthropic`、`/claude` 子串即按 Anthropic Messages 线（含中转 `.../anthropic`、`/anthropic/v1`、`/claude`）；空或 OpenAI 系（`/v1`、`/openai` 前缀）不受影响（`textwire.go:52-68`）。
- ✅ 沿用：`hasCapability` 简单包含判断（`textwire.go:70-77`）。
- ✅ 沿用：`metadata()`（`builtin.go:111-116`）与 manifest 归一化（`manifest.go:489-495`）只在 capability 含 text 时计算 `TextWire`（及 `AgentWire`）；非文本协议不计算。
- ❓ `AnthropicWireForBaseURL` 是子串启发：任何包含 `/claude` 或 `/anthropic` 的合法代理路径都会命中；测试覆盖了 DeepSeek `/anthropic` 与 OpenAI 系不受影响（`manifest_request_test.go` 的 `TestAnthropicWireForBaseURL`），但无法证明对任意自定义路径无误判。

## 3. 连接（谁用它 / 它用什么）

- 上游：`builtin.go:114`（内置文本 adapter 计算 TextWire）、`manifest.go:489-495`（manifest 投影）、`manifest_message_content.go:14-18`（Claude 图片块判定）、`provider/text` 的线上下文判定会读 `Metadata().TextWire`/`AgentWire` 与 `GenerationRequest.InterfaceType`/`LinePath`/`BaseURL`。
- 下游：只 import `strings`。
- 跨域边：`provider/text → protocol` 读线与 metadata；`generation` 把 `InterfaceType`/`LinePath`/`BaseURL` 注入 `GenerationRequest` 供判断（`generation/protocol_request.go`，旧仓 host 侧）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：“按路径识别线格式 + 识别不出就返回空（不猜、走插件映射）”是保守且正确的默认；只认 POST 也避免把查询/删除误判。
- 病灶：`AnthropicWireForBaseURL` 的字符串包含判断是隐式协议嗅探，会让“看起来像 Claude 的任意网关”被强制套上 Anthropic 的 image 块/线行为；一旦误判会把正常 OpenAI 请求变成 422 或反向。绿地应优先使用显式 `InterfaceType`/`TextWire`，BaseURL 启发只能作为兼容兜底（并加注释与测试）。
- 常量与 adapter ID 命名不统一（`responses` vs `openai-response`），宿主与 adapter 需要两套映射，容易错配。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text`（线格式常量、路径识别、Anthropic 兼容判定）；`capability/protocol/api` 不保留 wire 常量，避免“协议翻译”与“文本执行”两层混淆。
- 保留：三条线标识与路径后缀规则；只认 POST；识别不出返回空；`hasCapability` 式“仅 text 计算 wire”的约束。
- 改变：把 `responses` 与 `openai-response` 统一成 provider/text 的单一枚举（或明确 alias 表）；把 Anthropic 嗅探收窄为“显式 wire=claude 或 LinePath 后缀=/messages 或 BaseURL 精确 host=`api.anthropic.com`”，去掉泛化的 `/claude`、`/anthropic` 子串（或仅作为可配置的兼容开关）。
- 最小测试点：`/v1/chat/completions`、`/v1/responses`、`/v1/messages`（带 query、尾斜杠、大写）；`GET` 不识别；OpenAI 系不受 Anthropic 启发影响；已知中转路径 `/anthropic` 的正例。

## 6. 证据

- `backend/internal/protocol/textwire.go:8-41` — 常量与路径/操作识别。
- `backend/internal/protocol/textwire.go:52-68` — BaseURL 启发。
- `backend/internal/protocol/builtin.go:111-116` — 内置 metadata 计算 TextWire。
- `backend/internal/protocol/manifest.go:489-495` — manifest 仅 text 计算 TextWire/AgentWire。
- `backend/internal/protocol/manifest_message_content.go:14-18` — 用 InterfaceType/LinePath/BaseURL 判 Claude 线。
- 测试：`backend/internal/protocol/textwire_test.go`（3 个 Test）。
