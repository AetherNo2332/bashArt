# `protocol/adapter.go`

> 域：protocol · 角色：协议翻译端口 + 可选能力 facet · 迁移判断：保留并重写 · 代码量：约 98 行

## 1. 角色（承担什么）

整个 protocol 域的唯一端口定义：`Adapter` 负责把平台请求翻译成上游请求规格，再把上游响应解析回平台结果；它属于“端口/纯类型”层，不是执行器。文件同时声明五个可选 facet 与一个全方法不可用的占位适配器 `UnavailableAdapter`。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`Adapter` 只有 6 个方法：`Metadata`、`BuildCreate`、`ParseCreate`、`BuildPoll`、`ParsePoll`、`BuildCancel`（`adapter.go:7-14`）；文件头注释明确“adapter 只拥有协议翻译；凭据、出站安全、轮询租约、计费、结果下载与任务恢复都归宿主”（`adapter.go:5-6`）。
- ✅ 沿用：`RequestAwareCreateParser.ParseCreateWithRequest(ctx, GenerationRequest, body)` 是可选面——create 解析需要回看原请求（如宿主幂等键、`audioFormat`）时使用（`adapter.go:16-18`；调用点 `generation/protocol_runtime.go:361-366`）。
- ✅ 沿用：`AgentAdapter` 提供 `BuildAgent`/`ParseAgent`，`AgentCapability.AgentAvailable()` 用来区分“真的声明了 agent 操作的声明式 provider”与“仅为满足 Go 方法集而嵌入的共享实现”（`adapter.go:20-34`）。
- ✅ 沿用：`ResultAdapter.BuildResult` + `ResultCapability.ResultAvailable()` 用于“任务成功但上游不返回公开媒体 URL，需要凭证再取一次二进制结果”的协议（`adapter.go:36-44`）。
- ✅ 沿用：`MediaUploadAdapter` 三个方法 `UploadKinds`/`BuildUpload`/`ParseUpload`；`UploadKinds` 为空表示没有上传前置步骤（`adapter.go:46-52`）。`MediaReference` 在创建前被换成上游素材 ID（宿主写回 `Metadata[MediaUploadIDKey]`，见 `manifest_request.go:376-378`）。
- ✅ 沿用：`AgentRequestContext{BaseURL, Model, Request map[string]any}`、`AgentToolCall{ID,Name,Arguments,ThoughtSignature}`、`AgentResult{Text,Reasoning,ToolCalls,Usage}` 是 host 与 agent 线之间的 DTO（`adapter.go:54-72`）。
- ✅ 沿用：`UnavailableAdapter` 的 5 个翻译方法全部返回 `unavailable(a.Info)`（`UnavailableError{Protocol, Reason}`），用于“已登记但当前不可用/加载失败”的占位，使 `List(..., includeUnavailable=true)` 与 `Resolve` 仍能给出原因（`adapter.go:74-98`；`registry.go:88-107`；`errors.go:5-19`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`generation` 通过 `protocol.Adapter` 执行声明式任务（`generation/protocol_runtime.go:93-108, 207-226`）；`provider/{text,image,video,audio}` 在绿地实现它；`channeladmin` 通过 `Metadata()` 做目录与能力校验；`plugincenter` 装载并包装成 adapter。
- 下游：本文件只 import `context`，不依赖任何其它包。
- 跨域边：`provider → protocol/api`（实现 Adapter 及各 facet）；`generation → protocol`（调用六方法 + 可选面）；`channeladmin → protocol`（读元数据）。这三条应进 02 连接图。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：端口的职责注释、六方法 + 可选 facet 的“窄主端口 + 能力探测”形状，正是 PR13 `domain-package-discipline` §6.2 点名“旧仓恰好长对的一处”；绿地 `capability/protocol/api/contract.go:194-250` 直接继承了它。
- 小病灶：`AgentResult.Usage`、`AgentRequestContext.Request` 是裸 `map[string]any`，协议边界缺类型（旧仓自己的 architecture 规则 `untyped_protocol_map` 也把导出 map 视为需审批项，见 `internal/architecture/ast.go:87` 与 `check_test.go:64-65`）。
- 能力探测靠运行时类型断言（`AgentCapability`/`ResultCapability`）而不是把 facet 组合成独立接口值：`manifestAdapter` 永远满足 `AgentAdapter` 方法集，才需要额外的 `AgentAvailable()` 兜底；这是“一个 struct 实现所有可选方法”的副作用，绿地宜按 provider 子包各自只实现需要的能力。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/protocol/api/contract.go`（类型别名面）+ `capability/provider/<axis>/`（各 adapter 实现）。
- 保留：六方法签名、四个 facet 名词、`UnavailableAdapter` 语义（绿地用 `ErrUnavailable` 哨兵 + api 错误类型承载，见 `capability/protocol/api/errors.go`）。
- 改变：不要让一个 manifest struct 同时实现全部可选面；`AgentCapability`/`ResultCapability` 的“方法集兼容性探针”可由 provider 侧显式能力位取代。G1 要求 api/ 不导出函数、类型用别名即可。
- 最小测试点：`Api.ContractTest` 验证 Adapter 六方法可调用；每个 facet 的“未实现即不可用”负例；`UnavailableAdapter` 所有方法返回可识别错误。

## 6. 证据

- `backend/internal/protocol/adapter.go:5-14` — 端口职责与六方法。
- `backend/internal/protocol/adapter.go:16-52` — 可选 facet 定义与注释。
- `backend/internal/protocol/adapter.go:74-98` — `UnavailableAdapter` 全方法失败。
- `backend/internal/protocol/errors.go:5-19` — `UnavailableError`。
- `backend/internal/generation/protocol_runtime.go:93-108, 361-366` — 宿主按六方法与可选面调用。
- `backend/internal/architecture/ast.go:87` — 旧仓对导出协议 map 的规则。
