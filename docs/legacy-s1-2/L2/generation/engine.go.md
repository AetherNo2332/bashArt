# `engine.go`

> 域：generation · 角色：生成执行编排入口（decode → prompt → config → streaming → workflow → preflight → capability → hydrate → mode）· 迁移判断：改判修订 · 代码量：约 230 行（非空）

## 1. 角色（承担什么）

`Engine` 是旧 generation 的执行门面：`Execute` 串起输入解码、提示词与渠道配置解析、文本流式配置、工作流分支、风格合并、预检、能力校验、媒体水合、按模式分派（声明式适配器或遗留执行器）；`ValidatePreFlight` 检查 Gemini Agent 约束、BaseURL/APIKey/Model 非空、协议已安装且支持模式、签名协议 SecretKey 非空、参考传输方式合法。

## 2. 业务逻辑（可验证的事实）

- ✅ `Execute` 顺序固定（`engine.go:66-105`）：① `withRegistry`（context 注入协议表）② 解码输入 ③ `PreparePrompt` + 必填 prompt + `ResolveConfig` ④ `applyTextExecutionCapabilities`（text 时 MaxOutputTokens、CapabilityMaxOutputTokens）⑤ 配置流式并 defer cleanup ⑥ 工作流接口→`RunWorkflow` ⑦ 仅 image 且有 metadata 时合并风格 ⑧ `ValidatePreFlight` ⑨ 能力/资产校验（恢复任务 `ProviderRequestID!=""` 时 `skipHydration=true`，跳过媒体水合）⑩ `RunMode`。
- ✅ `RunMode`：`ShouldUseLegacyMode` 为真→遗留；声明式适配器存在且 mode ∈ {image,video,audio,text}→`RunProtocolAdapterTaskWithPolicy`（mode=text 成功后 `PostProcessTextResult`）；视频接口在官方清单但插件未装→“X 视频插件未安装”；否则遗留；都没有→“未配置模式 X 的兼容执行器”（`:132-154`）。
- ✅ `ValidatePreFlight`：`APIFormat=="gemini"` 且非 GeminiVeo/GeminiImage 时，必须有 `AgentRequests` 且有声明式 Agent adapter，否则拒绝；BaseURL/APIKey/Model 任一为空→拒绝；`ValidateInterfaceWithRegistry`（已安装、启用、可用、能力类别匹配 mode）；签名协议（`ProtocolAuthUsesSecretKey`）缺 SecretKey→报明确错误；非恢复任务校验参考传输；恢复任务跳过传输校验（`:156-178`）。
- ✅ `decodeExecuteInput`：`ParsedInput` 优先否则 `RawInput` JSON；prompt 为空用 `FallbackPrompt`；mode 为空且 TaskType 前缀 `video_` → mode=video（`:190-206`）。
- ✅ `prepareInputAndConfig`：无 Prompt 端口则跳过；prompt 仍为空→`prompt is required`；无 Config 端口则跳过（`:208-228`）。
- ✅ 工作流判断 `IsWorkflowInterface`：`runninghub-workflow-image/video/audio`、`runninghub`（`:180-188`）。
- ✅ 恢复跳过媒体水合依据 `resumedProviderRequestID(ctx)`（context 或 Lifecycle 端口）；这对应 PR13 断点恢复规则“ProviderRequestID != "" 时跳过创建直接 Poll”（`:95-103`）。
- ❓ `RunMode` 对“官方视频接口但未装插件”的清单（`OfficialDeclarativeVideoInterface`）与回退 `LoadOfficialFallbackRegistry` 耦合；绿地由 `protocol.Registry.Resolve` 统一判定，不应靠静态清单。
- ❓ `Profile` 的 `CapabilityConfig` 在此可能由输入带入，`ValidatePreFlight` 不校验其来源；由 `task_capability` 承担，存在信任边界问题（见 `task_capability.go`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/task_worker.go:41`（worker 执行任务时 `Engine().Execute(...)`）；测试夹具；`channeladmin/runtime_adapters.go:41-54`（`CatalogFetcher` 取 Engine 抓目录）；`provider/transport/video.go`（poll 调 `Engine`）。
- 下游：全部 `Deps` 端口、`protocol.Registry`、`model`。
- 跨域边：**task worker → generation.Execute → provider/transport + protocol + prompt/style 宿主**；这是旧“生成引擎内嵌完整执行编排”的核心边。绿地：worker 归 `capability/task`，generation 只提供纯 `Freeze/ObservePolling`，provider 负责协议请求。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：预检顺序（配置非空→协议可用→签名凭据→参考传输）、恢复时跳过水合/创建、模式分派、流式 cleanup——都是“执行前检查”的业务顺序，可迁移到 task 的 Preflight/Worker。
- 反例：**Engine 是 god orchestrator**：把 prompt/style/stream/workflow/config/media/validation/协议/后处理全部串起，宿主回调 19 个端口，导致 generation 与 task/provider 双向耦合（provider 又 import generation 56 个文件）。
- 反例：`RunMode` 既执行声明式 HTTP 又回退遗留手写协议（`LegacyDispatcher`），与 PR13 “删除 Legacy 无绑定领取模式 / provider/text 硬编码回退链，统一走 protocol.Registry 单轴装配”冲突；绿地应明确 🛠️ 退役 legacy 分支。
- 反例：`ProtocolRegistry` 三级回退（`RegistryFn`→`Registry`→全局 `LoadOfficialFallbackRegistry`，`:35-49`）使同一个 Engine 的协议集不确定。
- 反例：`withRegistry` 往 context 塞依赖（`:59-64`），违反 G4。
- 反例：公开可变字段 `ExecuteRequest.ParsedInput` 指针与 JSON 双入口，调用方可能传入已部分修改的权威输入。

## 5. 绿地重写落点（What if rewriting）

- 落点：执行编排归 `capability/task`（worker/preflight）与 `capability/provider`（协议调用）；generation 只保留纯规则与状态机，通过 `api.Engine`（`Freeze/StartPolling/ObservePolling/DeriveVideoOperation/ParseReferences`）被调用（greenfield 当前即此形）。
- 保留：预检顺序与“配置/协议/凭据缺失即拒绝”；恢复任务跳过创建/水合的语义（在 task worker 实现）；workflow 提示词限制；Gemini Agent 约束（若保留）。
- 改变：删 `Engine` 总编排与 context 注入；删 legacy 分派；不再在 generation 里发 HTTP；协议可用性只由注入的 `protocol.Registry` 决定；失败不再返回半成品。
- 最小测试：`ValidatePreFlight` 各失败分支（迁移到 task 后测）；恢复任务不重复创建（worker 测）；未知协议/未知模式拒绝；声明式成功→后处理（若保留）。

## 6. 证据

- `backend/internal/generation/engine.go:66-130` — 执行主链、流式、工作流、风格、能力校验。
- `backend/internal/generation/engine.go:132-188` — 模式分派、预检、工作流清单。
- `backend/internal/generation/engine.go:190-250` — 解码、配置、文本能力、媒体准备。
- 入口：`backend/cmd/server/bootstrap/task_worker.go:41`。
