# `text/wire_usage.go`

> 域：provider · 角色：用量（usage）投影到 Pi 字段 + 流式 usage 开关 + 输出上限取值 · 迁移判断：保留并重写（拆为 usage 归因与输出上限）· 代码量：约 212 行

## 1. 角色（承担什么）

三类“用量相关”的线格式规则：
1. **流式 usage 开关**：给 Token 计费的 Chat Completions 流式请求补 `stream_options.include_usage=true`，并识别上游明确拒收该字段的错误（400/422）；
2. **usage 投影**：把 Claude / OpenAI 兼容 / Gemini 及嵌套响应体（`response`/`message`）的上报值映射成 Pi 字段 `input/output/cacheRead/cacheWrite/totalTokens`，**缺失保持未知、不补零**（注释：计费仍走单独持久化的 API 调用日志，`:53-54`）；
3. **输出上限**：`OutputLimitField` 与 `CloudAgentOutputTokens`（策略/文本选项/模型能力三者取最小非零）。

## 2. 业务逻辑（可验证的事实）

- ✅ `EnsureChatCompletionStreamUsageRequest(data)`（`:12-25`）：解析 JSON；`stream` 非 true → 原样返回；否则补 `stream_options.include_usage=true` 再序列化。注释：非流式保持原样、不改变普通接口合同（`:10-11`）。生产调用点是 `handler/auth.go:319`（经 `service.aliases_funcs.go:49` 别名）。
- ✅ `EnsureChatCompletionStreamUsage(payload)`（`:28-40`）：若已有 `stream_options` 必须是 JSON 对象，否则报“stream_options 必须是 JSON 对象”；写入 `include_usage=true` 后回填。**自身不检查 `stream`**，调用方需已判定流式（`task_create.go:43`、`task_agent.go` 相关、`task_stream.go:53`、`task_declarative_agent.go:71`）。
- ✅ `StreamUsageOptionRejectedResponse(statusCode, body)`（`:45-51`）：仅 `400` 或 `422`；响应体小写后含 `"stream_options"` 或 `"include_usage"` → true。注释：部分 OpenAI 兼容上游严格 schema 校验多出字段直接 400/422，被拒请求未进入生成，**去掉该字段重试一次不会重复计费**（`:42-44`）。`task_stream.go:81-98` 据此在 `ExecuteTextWireStream` 里去掉 `stream_options` 重试一次（仅 chat-completion wire）。
- ✅ `ProjectPiUsage(payloads, protocol)`（`:55-114`）：逐 payload 合并 `response` 子对象与 `message` 子对象（`mergeUsagePayload`：**base 已有键优先**，extra 只补缺，`:116-127`）；再读 `usage`/`usageMetadata`：
  - `claude-api`：`input←input_tokens`；`output←output_tokens`；`cacheRead←cache_read_input_tokens`；`cacheWrite←cache_creation_input_tokens | cache_creation_tokens`；`totalTokens←total_tokens`（`:70-75,92-94`）。
  - 其它（OpenAI 兼容）：`input←input_tokens | prompt_tokens`；`output←output_tokens | completion_tokens`；`totalTokens←total_tokens`；`cacheRead←cached_tokens | cache_read_input_tokens | prompt_cache_hit_tokens`；`cacheWrite←cache_write_tokens | cache_creation_input_tokens | cache_creation_tokens`；再读 `input_tokens_details.cached_tokens/cache_read_input_tokens` 与 `prompt_tokens_details.*` 覆盖 `cacheRead`（`:76-91`）。
  - Gemini `usageMetadata`：`input←promptTokenCount`；`output←candidatesTokenCount`；`cacheRead←cachedContentTokenCount`；`totalTokens←totalTokenCount`（`:96-101`）。
  - 最后：**非 Claude** 且 `input` 与 `cacheRead` 都有值时 `input = max(input - cacheRead, 0)`——OpenAI 兼容的 input 含缓存命中时拆分剔除，Claude 的 `input_tokens` 本就不含缓存故不扣（`:106-112`）。无任何用量 → nil；只写真实上报的指标，缺项不补 0。
- ✅ `firstInt64Value` 接受 `float64`/`int64`/`json.Number`（字符串不算）；按 key 顺序返回首个可识别数值（`:135-148`）。`ProjectManifestUsage` 只取声明式供应商显式给出的 Pi 形状五字段（`:152-163`）；`ProjectProviderUsage` 先尝试 Pi 形状，否则包成 `{"usage": values}` 走 `ProjectPiUsage`（`:167-183`）。
- ✅ `OutputLimitField(protocol)`：`responses` → `max_output_tokens`，其它 → `max_tokens`（`:186-191`）。
- ✅ `CloudAgentOutputTokens(policy, textOption, capability)`（`:201-211`）：忽略 ≤0；返回所有正值的**最小值**；全为 0 → 0（不限制，上游按剩余上下文放行）。注释强调三条来源语义不同（策略上限 / 文本选项 / 模型物理上限），不能“谁先谁赢”（`:193-200`）。`task_agent.go:72` 的 `AgentOutputTokens` 直接转调。
- ❓ `ProjectProviderUsage` 在快照非测试代码中无调用点（疑为声明式 adapter 导出 API）；多个 payload 时每项指标**后者覆盖前者**（`assignUsageValue` 无条件写），混合协议 payload 的合并顺序影响结果；`input - cacheRead` 的归一是否会与下游展示/统计口径重复扣减，需对照 Pi 侧消费核验。

## 3. 连接（谁用它 / 它用什么）

- 上游：`agent_payload.go:25`（`AttachPiUsage(result, ProjectPiUsage([payload], protocolID))`）；`runner.go:42`（`ProjectPiUsage(r.Host.ResponsePayloads(body), wire)`）；`task_stream.go:76`、`task_result.go:25`（`ProjectManifestUsage` → `AttachPiUsage`）；`task_declarative_agent.go:86,106`；`task_create.go:43`、`task_stream.go:53,71`、`task_declarative_agent.go:71`（`EnsureChatCompletionStreamUsage`）；`task_stream.go:84-98`（`StreamUsageOptionRejectedResponse`）；`task_agent.go:63,72,79`（`OutputLimitField`/`CloudAgentOutputTokens`）；`handler/auth.go:319,458`（经 `service` 别名）。
- 下游：`stream.go` 的 `AttachPiUsage`（仅非空写 `usage`）、`generation.PayloadError`/`HTTPError`（重试判定）、`protocol` 无直接依赖；纯标准库映射。
- 跨域边：`provider/text → handler/service`（代理路径补 stream_options、识别 400/422）；usage 投影是 `provider/text ↔ agent 运行时/Pi` 的字段契约（`input/output/cacheRead/cacheWrite/totalTokens`），计费不在本文件。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：usage 的**来源优先级与归一规则**是业务精度——Claude 与 OpenAI 兼容输入口径不同（是否含缓存）、Gemini 的 `usageMetadata` 别名、`input_tokens_details/prompt_tokens_details` 的缓存拆分、缺项保持未知、`CloudAgentOutputTokens` 取最小非零；必须保留为测得到的纯函数。
- 反例：别名表是“把所有见过的供应商字段都试一遍”的启发式（`cacheRead` 一次列 3 个 key），且协议只按 `"claude-api"` 二分（其余全当 OpenAI 兼容）——Gemini 也被当作“非 Claude”走 input-cacheRead 扣减，其 `usageMetadata` 的 `promptTokenCount` 是否含缓存仍需 ❓。
- 反例：`ensureChatCompletionStreamUsage` 用 `stream_options` 这一 OpenAI 专属字段，却放在文本线格式总文件里；识别拒收靠 400/422 响应体英文子串（类似 `request_compatibility.go`）；重试一次虽然注释说不重复计费（请求未进入生成），但仍是隐式重发，需在绿地用“能力协商/可观测降级”替代或显式记录。
- 反例：输出上限（策略/能力）与 usage 投影两个无关关注点被塞进同一文件；`ProjectPiUsage` 的多 payload 覆盖顺序、`mergeUsagePayload` 的“base 优先”与逐项“后者覆盖”规则不一致，容易在嵌套响应（`response`/`message`）上出现难推理的结果。

## 5. 绿地重写落点（What if rewriting）

- 落点：usage 归一放 `capability/provider/text/usage/internal`（按协议/供应商 profile 的纯映射 + typed `Usage` 结构），由模型能力声明选择 profile，而不是 if `protocol=="claude-api"`；输出上限 `CloudAgentOutputTokens` 属 `capability/generation` 或 `task` 的预算策略（策略×能力取小），不属于 provider/text；`OutputLimitField` 归协议适配器元数据。
- 必须改变：用 typed `Usage`（含 `Known` 标记/指针）表达未知；多 payload 合并策略显式定义（同指标取首/取末/取最大）；`input - cacheRead` 的归一口径写进契约并有测试；拒收识别改为 typed 错误（见 `request_compatibility.go.md`）；流式 usage 开关作为适配器能力声明。
- 要保留：Claude/OpenAI/Gemini 三套字段别名与拆分；缺失不补零；`CloudAgentOutputTokens` 取正最小值、全 0 不限制；400/422 且提及字段时仅重发一次。
- 最小测试点：三协议 usage 样本（含嵌套 `response`/`message`、`input_tokens_details`）→ Pi 字段；非 Claude 的 input/cacheRead 扣减（含 cacheRead>input 夹到 0）；空/部分/字符串值不写；`ProjectManifestUsage` 只取五字段；`CloudAgentOutputTokens` 九宫格；`stream_options` 非对象报错与非流式原样。

## 6. 证据

- `backend/internal/provider/text/wire_usage.go:10-51` — 流式 usage 开关与 400/422 拒收识别。
- `backend/internal/provider/text/wire_usage.go:53-114` — `ProjectPiUsage` 全部分支与 input 扣减。
- `backend/internal/provider/text/wire_usage.go:116-183` — 合并、数值识别、Manifest/Provider 投影。
- `backend/internal/provider/text/wire_usage.go:185-212` — 输出上限字段与 `CloudAgentOutputTokens`。
- `backend/internal/provider/text/task_stream.go:81-98`、`handler/auth.go:319,458` — 重试与代理调用点。
