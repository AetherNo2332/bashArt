# provider/text 补漏 B（14 顶层文件）— 主控合成 L1 用 notes

> 范围：仅以下 14 个 L2（不含 `text/geminicache/`、不含已有文档、未改任何源码/圣经）。
> 基线 pr10@1b8377ae5；圣经：PR13 `greenfield/04-slice2-w1bc-spec.md:64-71`、`distilled/02-task-generation-models.md:29-30,77-78`。
> 结论按 ✅沿用 / 🛠️改判退役 / ❓待确认；本 notes 中坐标均为 `backend/internal/provider/text/...`（除注明外）。

## 1. 14 篇 L2 与一句话业务摘要

| 文件 | 角色一句话 | 迁移判断 |
|---|---|---|
| `agent.go` | canonical 协议中立请求校验 + 展开为 Chat/Responses/Claude/Gemini 四线请求体（工具提及还原、并行工具、媒体块） | 保留并重写 / 收敛合并 |
| `agent_claude.go` | Chat 形状 → Claude Messages 请求体（system 缓存、thinking 块、tool_use/tool_result） | 收敛合并 |
| `agent_payload.go` | Agent 非流式响应解析（三协议）+ `NormalizeAgentToolChoice` 兼容改写 | 保留重写 / 收敛合并 |
| `generation_ports.go` | provider/text 反向实现 generation 的 4 个窄端口（提示词准备、流式、协议执行、结果后处理） | 收敛合并（接线层） |
| `generation_streaming.go` | 判定是否开启文本流 + 绑定增量持久化路径（replay/agent 两条）+ cleanup | 保留并重写 |
| `publisher.go` | 流式增量内存缓冲 + 2KiB/500ms 批量落库，失败禁用不使生成失败 | 收敛合并（迁 task） |
| `replay.go` | 文本回放规则：24h/7d 保留、1000 条上限、终态、succeeded 才取 FinalText、缓存计量 | 收敛合并（应归 task） |
| `request_compatibility.go` | 回退谓词（404/405/501）+ 两个 Agent 兼容错误关键字判定 | 回退明确退役；兼容判定改判 |
| `stream.go` | 旧整包 SSE 解析、增量文本 delta 解析、正文/推理提取、200 内错误识别、Agent 流门面 | 收敛合并 / 旧整包解析退役 |
| `wire_context.go` | 思考线格式解析（三内置 + 声明式元数据 + Gemini 路径；空接口默认 Responses） | 保留并重写（注册表驱动） |
| `wire_image.go` | 看图发送副本压缩（32MB 硬顶、1568/256、q80/45/0.97、透明优先 PNG 再铺白 JPEG） | 保留并重写（迁图片准备） |
| `wire_thinking.go` | 思考参数写入请求体 + 同协议思考块回传 + Claude 工具循环缺块检测 | 保留并重写 / 回传归 agent 会话 |
| `wire_usage.go` | 流式 usage 开关与拒收检测、usage→Pi 字段投影、输出上限字段与取小 | 保留并重写 |
| `wire.go` | 思考能力配置域：6 档/意图/模式/开关/强度、13 预设、归一校验、计划解析、Legacy 兜底、`WireForProtocol` | 保留并重写（拆三处） |

## 2. 关键业务不变量（坐标）

1. **回退触发条件很窄**：`ShouldFallbackTextToChat` 仅 `generation.HTTPError` 且状态 ∈ {404,405,501}（`request_compatibility.go:10-23`），唯一生产调用 `task.go:37`；502/503/504 不换协议。PR13 已判整条“Responses→Chat”回退退役（`greenfield/04:70`、`distilled/02:78`）——🛠️ 不得恢复。
2. **canonical Agent 校验**：消息必须非空；`function_call` 要 `call_id`+`name`+字符串 `arguments`；role 仅 system/user/assistant/tool，`tool` 要字符串 `tool_call_id` 与字符串 content；内容 part 仅 text/image_url/file_url（file 还要 name+mimeType）；tool_choice 仅 `"auto"`/`"required"`/`{type:"function",name}`（`agent.go:74-149,474-502`）。
3. **并行工具调用恒开**：Chat/Responses 请求体固定 `parallel_tool_calls: true`；`prompt_cache_key` 仅非 Claude 且非空才写（`agent.go:247-253`，另 `:283-286`）。
4. **工具提及可读化且可逆**：`@[tool:type:ID:label:icon]` 只对 label `PathUnescape`，再把控制字符与 `% : ] " \` 重新 `%XX` 转义（`agent.go:15-38`）；动机是 Kiro 等 Claude 中转把百分号编码中文标签当非法工具参数名 400。
5. **Claude 形状**：`max_tokens` 默认 4096；system 合并（`\n\n`）+ ephemeral cache；最后一个 tool 加 cache；assistant 带 tool_calls 时 content = `reasoning_blocks`（必须最前、原样带签名）+ `tool_use`；tool→user `tool_result`（`agent_claude.go:11-75`）。⚠️ 同轮正文在带 tool_calls 时被丢弃（`:35-48`）。
6. **Agent 响应解析**：Claude 空正文且无 tool_use 报错；Responses `failed/cancelled` 报“这一步没有完成”；Responses 工具 id 取 `call_id` 否则 `id`；Chat 只取 `choices[0]` 且不校验空正文（`agent_payload.go:35-121`）。
7. **工具选择归一**：三协议空 tools → 删 `tools`+`tool_choice`；chat 且（thinking 或 choice=="auto"）→ 删 `tool_choice`；claude 且 thinking 且强制 choice → 强制 `auto`（`agent_payload.go:132-149`）。
8. **SSE/正文/错误识别**：整包解析按 `\r?\n\r?\n` 语义按行 event/data、`[DONE]`、`event:error`、200 体内 `code!=0` 或 `error.message` → `PayloadError`（`stream.go:18-95,208-220`）；`FirstRawString` **不 trim**（token 开头空格），`FirstNonEmpty` trim（`:315-334`）；`AttachPiUsage` 空即不写（`:356-361`）。
9. **Agent 流状态机已在 protocol**：`AgentStreamParser` 只是 `protocol.TextAgentStreamParser` 的薄包装，`ValidatePayload`/`ParseCompleted` 由 `runner.go:46-56` 注入（`stream.go:363-419`；`protocol/text_agent_stream_parser.go:116`）。
10. **文本回放**：成功保留 24h、失败/取消草稿 7d；`LoadReplay` 先 snapshot 后 `ReplayDeltas(after, 1000)`；终态仅 succeeded/failed/cancelled；仅 succeeded 从 `{"text":...}` 取 FinalText；缓存键含 userID+游标；`input.replay==true`（bool 或大小写不敏感字符串）为前端自管存档任务、**不进 worker**（`replay.go:16-21,63-140`）。
11. **流开关**：仅 `options.Present && Mode=="text" && strings.HasPrefix(taskType,"canvas_text")`；`Requested/Supported` nil 视为 true；按 `options.Agent` 分两条持久化路径（replay 需 `ReplayAvailable`+`AppendTask`；agent 需 `AgentAvailable`+`AppendAgent`），不可用报注入的 `ErrReplayUnavailable` 否则 `ErrExecutionUnavailable`；输出 kind `assistant_delta`，agent 另加 `reasoning_delta`；cleanup 先 reasoning 后 output（`generation_streaming.go:27-74`；bootstrap `generation_runtime.go:297-314`）。
12. **Publisher**：≥2048B 立即刷、否则 500ms 定时刷；Close 刷尾；append 失败 `disabled` + warn，后续丢弃且不影响生成；空串/nil/关闭后 Publish 忽略（`publisher.go:10-11,32-88`）。
13. **思考写入**：Claude 无条件删 `temperature/top_p/top_k`；关闭写法四种；预算 `Budgets[level]` 优先，否则 limit×(.1/.2/.4/.6/.8)，地板 1024；`OutputLimit` 取 body 三字段/`generationConfig.maxOutputTokens`/入参/16384；Claude `max_tokens` 要 > budget 且优先留 1024（`wire_thinking.go:13-133,253-268`）。
14. **思考同协议回传**：结果记 `reasoningWire`；`CanonicalAssistantReasoning` Claude 写 `reasoning_blocks`+`reasoning_wire`、Chat 写 `reasoning_content`+`reasoning_wire`；`AttachCanonicalAgentReasoning` 只回传同 wire，跨协议丢弃；Claude 工具循环缺同协议块由 `ClaudeToolLoopMissingThinking` 检测（`wire_thinking.go:169-251`）。
15. **配置校验**：6 档顺序（off<minimal<low<medium<high<max）；toggle 恰 2 档且含 off、always 不含 off、levels≥2 档；effort-none 需 effort、budget-zero 需 budget；预算每档 ≥1024 且 < maxOutputTokens；gemini-level 仅 gemini、model-suffix 禁 gemini、gemini 且 intensity=none 必须 always；字段只许白名单（`wire.go:84-112,180-339,519-533`）。
16. **档位解析**：空/auto→Default；deep→最高非 off 非 max 档；off 但模型不能关→最低开启档；否则就近、等距取低、开启请求不归 off；配置 none/无档→`""`（`wire.go:416-475`）。
17. **Legacy 兜底**：模型未声明思考能力时 chat/responses 与 claude 各有 toggle off/medium 默认 off 的默认配置，其它 wire `ModeNone`（`wire.go:390-412`）——❓是否与新仓能力 fail-closed 冲突需裁决。
18. **线格式解析**：内置三接口直映；其余走声明式 `Metadata().TextWire/AgentWire`，再 Gemini 路径兜底；空 legacy 接口 → Responses；未知 → `""`（`wire_context.go:29-57`；`wire.go:537-573`）。
19. **usage**：流式 chat 补 `stream_options.include_usage=true`；400/422 且响应体含 `stream_options|include_usage` → 去字段重试一次；投影按 Claude/其它/Gemini 三套别名，缺项不补零；**非 Claude** 时 `input = max(input-cacheRead,0)`；`CloudAgentOutputTokens` 取三个来源中最小正值，全 0 不限制（`wire_usage.go:12-114,186-211`）。
20. **图片**：上限 0/未超限不解码；32MiB 硬顶、1568 最长边、256 下限、q80 探针、质量地板 45、步进比 0.97、每档 ×3/4；透明图先 PNG 再铺白转 JPEG；压不回/不比原图小则原样；只改发送副本（`wire_image.go:29-136,144-224`）。
21. **四个 generation 端口**：`PromptPreparation`（非 video 且 operation 非空才编译模板；prompt 空跳过 mention；`ErrExecutionUnavailable`）、`ResultPostProcessor`（先 Workbench 归一化，再模板校验）、`Streaming`、`LateProtocol`（`Get func() *Runner` 延迟定位）（`generation_ports.go:20-102`；消费接口 `generation/deps.go:60-110,140-149`）。

## 3. 旧架构反例（供 L1“病灶”节）

1. **隐式兜底分散在四处且相互独立**：`task.go:16-24` default→`RunLegacyTextTask`、`agent.go:180-182` default→Chat、`agent_payload.go:26-32` default→Chat 解析、`stream.go:50-63,184-205,223-243` default→Chat 提取；再加 `wire_context.go:54-56` 空接口→Responses 与 `wire.go:390-412` Legacy 思考默认。绿地必须 `protocol.Registry.Resolve` 单轴、未知 fail-closed。
2. **隐藏兼容重试链**：`task_agent.go:103-135`（strict→tool_choice auto→删 tool_choice；claude 强制 auto）+ `request_compatibility.go:25-55` 的英文子串判定；`ShouldFallbackTextToChat` 是 `task.go:27-47` 双端点请求/双失败的开关。重试无幂等提示，且会静默改变工具约束。
3. **静默降级/吞错**：`agent_claude.go:94-101` 非法 arguments→`{}`、`:111-112` `none→auto`、`:35-48` 丢正文；`stream.go:173-179` 增量解析吞坏 JSON、不调 `ValidatePayload`、无视 `event:error`（与整包 `:41-49` 行为漂移）；`generation_ports.go:20-47` 缺回调统一 `ErrExecutionUnavailable`；`wire_thinking.go:20-23,43-46,52-55` 写失败返回 false 不报错。
4. **重复实现/两套模型**：`stream.go` 的 per-protocol delta 逻辑写两遍（整包 vs 增量）；`task/application/replay_contracts.go:52` 另有 `ReplayCacheKey`/`TextReplayResult`，`text.ReplayCacheKey` 仅测试用；`text` 的 `Config` 是 `generation.TextThinkingConfig` 别名但规则在 provider（`wire.go:56-61`）。
5. **归属错位**：回放规则（task 域）在 `replay.go`；增量持久化批处理（task/agent 流的存储）在 `publisher.go`/`generation_streaming.go`；图片压缩（视觉媒体准备）在 `wire_image.go`；思考产品档位/预设/后台校验在 `wire.go`；提示词模板编译/tool mention 展开/工作台归一化经端口塞给 provider（`generation_ports.go`）。结果是 channeladmin/agent/drama/ecommerceagent/handler 等反向依赖 provider/text 的产品词表（`channeladmin/runtime_capability.go:26,74`、`agent/context/policy_compiler.go:58-72`、`drama/settings.go:85,97`、`handler/auth.go:319,458`）。
6. **薄壳/跨层桥**：`generation_ports.go:66-78` 的 `LateProtocol.Get` 服务定位器为绕构造环；`stream.go:363-428` 对 protocol 解析器的转发门面；`request_compatibility.go:25-39` `IsAgentParallelToolCallsCompatibilityError` 在非测试代码中无调用点；`wire_usage.go:167-183` `ProjectProviderUsage`、`wire_thinking.go:182-194` `ReasoningPassback`/`DecodeReasoningPassback`、`CanonicalAssistantReasoning` 非测试代码无调用点（❓可能测试/外部/bridge 使用）。
7. **无类型 map + 约定键**：`agent*.go`/`wire*.go`/`stream.go` 全用 `map[string]interface{}`，键名（`reasoning_wire`、`reasoning_blocks`、`reasoning_content`、`reasoningWire`、`toolCalls`、`reasoningBlocks`）跨文件散布；`setField` 遇非 map 中间节点静默覆盖（`wire_thinking.go:135-147`）；`Presets()` 浅拷贝内部 slice/map 可被外部改（`wire.go:145-151`）。
8. **进程内/环境式状态**：`Presets()` 包级 map；`WireForProtocol/ThinkingWire` 依赖 `generation.DeclarativeProtocolAdapterForContext(ctx,...)`；`Publisher` 定时器+锁（每流两套、跨 kind 顺序不保证）；`ClaudeToolLoopMissingThinking` 等规则依赖调用方在 map 上维护 wire 标记。
9. **旧函数已无生产调用**：`ParseTextEventStream`、`NewStreamingTextDeltaParser`、`StreamingTextDelta`、`ExtractTextPayload`、`StreamContentText`、`FirstRawString` 等在快照非测试代码无调用点（`rg`），疑为旧装配/测试保留的导出面；迁移时不应默认全保留。

## 4. 绿地落点（`capability/provider/text` 与相邻域）

- **provider/text 只留**：三协议 `protocol.Adapter` 的 `BuildCreate`/`ParseCreate`（+ 可选 `AgentAdapter`/流式 facet），按协议拆文件、typed DTO；canonical→wire 转换属协议内核（可放 `capability/protocol` 或 `provider/text/<wire>/internal`）；流式只输出 typed delta 事件（output/reasoning）。
- **上移 generation/task**：文本回放（`replay.go` 全部规则+SSE 游标），增量批处理/持久化（`publisher.go` + `generation_streaming.go` 的存储部分），Agent 会话思考回传状态与 `PassReasoning`（`wire_thinking.go:169-251`），Agent 停止原因分类（`agent_payload.go` 的 `StopReasonHooks` 反注入），提示词模板/提及/工作台后处理用例（`generation_ports.go` 的两个 adapter）。
- **归 protocol/channeladmin**：`WireForProtocol`/`ThinkingWire`/Gemini 路径识别 → `Registry.Resolve` + `Adapter.Metadata` 元数据（typed wire）；思考配置预设/归一校验 → `capability/channeladmin`（或共享能力包），`Plan` 解析/per-wire 字段白名单 → `provider/text/.../thinking/internal` 纯函数。
- **归共享媒体准备**：`wire_image.go` → provider 共享 `imageprep`（text/agent/transport 共用），`32MB/1568/256/q80/45/0.97` 与透明/铺白策略保留为纯算法；错误文案归 surface。
- **删除**：所有隐式协议回退（`task.go` Legacy 链、`request_compatibility.ShouldFallbackTextToChat`）、Agent 兼容重试链与英文字串错误判定、`LateProtocol` 服务定位、空 tools/auto tool_choice 的隐藏改写、重复 SSE 解析器、无调用点的旧导出面。
- **验收最小点**：表驱动三协议 Build/Parse（system/图片/视频/thinking/usage/tool_choice）；canonical 校验全拒绝路径；思考配置矩阵 + 档位解析 + 预算边界；SSE 跨 chunk/`[DONE]`/error/200 体内错误；回放 24h/7d+1000 条+终态；usage 三协议投影与 input−cacheRead；图片压缩边界；未知协议/未知 wire 显式报错且**只发一次上游请求**。

## 5. ❓ 待主控核实/裁决

1. `request_compatibility.go` 两个 Agent 谓词与 `task_agent.go:103-135` 的自动重试是否符合 PR13“统一传输形状但保留领域失败语义”（`greenfield/05:28`）——建议 L1 明确列为 🛠️ 退役/重建为显式兼容策略。
2. `LegacyConfig`（`wire.go:390-412`）给未声明思考能力的模型默认思考行为，是否违背新仓“能力缺失 fail-closed”（`greenfield/04:78` 针对 capability）——需裁决是保留兼容默认为能力声明还是改显式报错。
3. `replay.go` 的 `ReplayComplete` 不把 `submission_uncertain` 算终态、`TaskResultText` 仅认顶层 `text`、`after` 无上限/无 hasMore、`text.ReplayCacheKey` 与 `task/application` 重复——正确口径待 task 域确认。
4. `wire_usage.go:106-112` 非 Claude 的 `input-cacheRead` 扣减对 Gemini `usageMetadata.promptTokenCount`（是否含缓存）的影响；多 payload 逐指标后者覆盖、`mergeUsagePayload` base 优先的不一致。
5. `agent_claude.go:35-48` 带 tool_calls 丢正文、`:111-112` `none→auto`、`:94-101` 非法 arguments→`{}` 是否为有意的线上兼容（有测试？`agent_*` 无测试文件）；绿地若严格化需确认不破坏已有模型行为。
6. `stream.go` 多个导出函数在非测试代码无调用点（是否外部/已废弃）；`wire_usage.go` `ProjectProviderUsage`、`wire_thinking.go` `ReasoningPassback/DecodeReasoningPassback/CanonicalAssistantReasoning`、`request_compatibility.go` `IsAgentParallelToolCallsCompatibilityError` 同问。
7. `generation_ports.go` 的端口归属（提示词/后处理是否应由 task/generation 直接编排）与 `LateProtocol.Get` 构造环在新仓如何消除，需对照 `assembly` 现状。
8. `publisher.go` 内存/顺序语义（append 持锁阻塞流回调、双 publisher 跨 kind 无序）在绿地是否需要更强保证；PR13 `distilled/02:29-30` 只给了 1000 条/24h/7d/750ms/15s 口径，未覆盖批量阈值。
9. `wire_context.go:54-56` 空接口默认 Responses 与新旧 `InterfaceType` 迁移（`LegacyAliases`）的边界，需与 `protocol` 域作者对齐。
