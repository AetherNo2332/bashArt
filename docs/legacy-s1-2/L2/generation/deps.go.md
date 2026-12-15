# `deps.go`

> 域：generation · 角色：执行端口依赖袋（含弃用的聚合 Host）· 迁移判断：仅作反例 · 代码量：约 170 行（非空）

## 1. 角色（承担什么）

定义 generation 执行所需的窄端口接口与 `Deps` 结构：媒体解析/进度/计费钩子/渠道限流/媒体落库/出站 Transport/生命周期/提示词/流式/工作流/配置解析/风格/能力校验/媒体准备/协议执行/遗留分派/文本后处理，以及协议 `Registry`。注释声明“本包不持有 Service，不回环 internal/service 或 internal/app”（`:130-131`）。

## 2. 业务逻辑（可验证的事实）

- 无独立业务公式；它定义的是端口契约（`deps.go:12-153`）。
- ✅ 端口：`MediaResolver.HydrateGenerationMedia`、`TaskProgress.SyncProviderTaskProgress/Log`、`BillingHooks.MarkBillingUncertain/Settle/Refund/RestoreRefunded`、`ChannelLimiter.AcquireChannelSlot/RecordChannelResult`、`MediaPersister.PersistGeneratedMediaResult`、`Transport.Do/DoWithConsumer/DownloadExternal/DownloadBinary`、`TaskLifecycleHook`（恢复 ID/幂等键/分离任务/终态失败/媒体恢复/默认视频轮询策略）、`PromptPreparer`、`TextStreamingConfigurer`、`WorkflowRunner`、`ConfigResolver`、`StyleProfileApplier`、`CapabilityValidator`、`MediaPreparation`、`ProtocolTextExecutor`、`LegacyDispatcher`、`TextResultPostProcessor`。
- ✅ `Deps` 共 19 个字段（含 `Host ExecutionHost`）。
- ✅ `ExecutionHost` 是“过渡期聚合端口”，注释明确“生产组合根已按关注点注入……仅为既有测试夹具保留兼容入口，新代码不得依赖”（`:112-128`）；`withCompatibilityHost` 把 Host 的 12 个方法投影到窄端口，显式窄端口优先（`:155-192`）。
- ✅ 计费钩子四动作（uncertain/settle/refund/restoreRefunded）说明终态裁定边界在 generation 之外（`task`/`billing`）；generation 只上报事实。
- ❓ `Deps.Registry` 与 `RegistryFn` 双入口（`RegistryFn` 每次解析、`Registry` 静态）导致行为依赖注入方式；旧 `registry.go` 还会回退全局。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧 `cmd/server/bootstrap/generation_bootstrap.go:42` 用 `execution.generationPorts()` 构造；测试夹具空间用 `Deps.Host`；`provider/transport` 与 `provider/text` 实现这些端口；`task/application` 实现生命周期/进度/持久化。
- 下游：`polling.Policy`、`protocol`（Registry/Request/Result）。
- 跨域边：`generation → task`（Billing/TaskProgress/Lifecycle）、`generation → provider`（Transport/Config/Protocol/Media）、`generation → assets`（MediaPersister/Hydrator，经注入）；所有端口由 `assembly` 注入。绿地对应 `capability/generation/api.Deps` 只保留 ≤4 个端口。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：把“执行副作用”按关注点拆成端口、generation 不直接依赖 repository/service，方向是对的；计费四动作的边界清晰。
- 反例：**依赖袋过大**（19 字段、17 接口 + 1 弃用 Host），违反新仓 G4“依赖袋 ≤4 个函数字段”；且很多端口是“把整个旧 service 拆成回调”——如 `PromptPreparer/StyleProfileApplier/TextStreamingConfigurer` 是宿主实现细节，不属于生成规则。
- 反例：保留 `Host ExecutionHost` 过渡聚合与 `withCompatibilityHost` 兼容层（`:112-192`），正是被否决的“聚合依赖袋”残影；旧测试夹具决定了生产结构。
- 反例：`Transport` 接口签名直接接收 `*http.Request`（`:43-48`），把 HTTP 类型暴露给 generation 领域，与 G5“internal 禁 net/http”冲突。
- 反例：`Registry`/`RegistryFn` 双形态 + 全局回退，使“协议可用性”不确定。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/api/deps.go`（最多 4 个窄端口：如 `ProfileSource`/`Cache`/`Clock`；实际上绿地的 generation 是无状态纯引擎，`api.Deps` 当前仅有 `Cache`）+ `assembly` 注入；执行副作用全部归 `capability/task`（生命周期/进度/计费）与 `capability/provider`（HTTP/协议/配置/媒体）。
- 保留：计费四动作、生命周期“恢复 ID/幂等键/分离任务/终态失败”的事实语义（转由 task 拥有）。
- 改变：删 Host 与兼容投影；Transport 不暴露 `*http.Request`（用中性 `Fetch` 类型）；Registry 单实例注入；不为旧测试保留后门。
- 最小测试：`api.Deps` 字段数≤4；assembly 可构造无环；generation 单测不依赖任何 service。

## 6. 证据

- `backend/internal/generation/deps.go:12-129` — 端口定义。
- `backend/internal/generation/deps.go:130-192` — Deps 与兼容 Host。
- 装配点：`backend/cmd/server/bootstrap/generation_bootstrap.go:42`。
