# `transport/video.go`

> 域：provider · 角色：旧手写视频运行时（协议路由→创建/恢复→轮询→下载结果） · 迁移判断：收敛合并（拆解后仅保留传输） · 代码量：约 423 行

## 1. 角色（承担什么）

`VideoRuntime` 是旧仓“非声明式视频接口”的**手写执行器**：按接口类型路由（官方声明式适配器优先 → Ark Agent Plan → Seedance Videos → OpenAI/Grok 风格），负责创建任务、恢复时不重复创建、轮询状态、下载结果为 `dataUrl`。它把协议翻译（`video_request.go` 与内联的 `grokVideoBody`/multipart）、任务状态机、结果下载全放在 `transport`。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`VideoRuntime{Client *Client; Engine *generation.Engine; Policy func() polling.Policy}`；`Run` 要求三者非 nil，`RunWithPolicy` 不要求 `Policy`；均调 `runVideoTaskWithPolicy` 并把结果 map `json.Marshal` 成 `json.RawMessage`（`video.go:25-50`）。
- ✅ 沿用：**协议路由顺序**（`:55-77`）：`input.Mode` 空则补 `"video"`；`EnsureOfficialProtocolAdapter` 后若 `DeclarativeProtocolAdapterForContext` 命中 → `Engine.RunProtocolAdapterTaskWithPolicy`；接口是官方声明式视频但无适配器 → 直接报 “<label> 视频插件未安装”（**不退回手写协议**，注释明确这是协议边界）；否则 `IsArkPlanVideoConfig` → Agent Plan 分支；`IsSeedanceVideoConfig` → Seedance 分支；OpenAI 风格接口带参考视频/音频 → 拒绝并提示切换渠道（`:75-77`）。
- ✅ 沿用：通用 OpenAI 风格分支（`:78-118`）：`ExecutionProviderRequestID(ctx)` 非空则跳过创建，否则 `createVideo`；`polling.Run` 每轮 `GET /videos/{id}`，解包 `data`；状态 `completed|succeeded|success|done` → 先找 `newAPIVideoResultURL`：有则 `DownloadExternal(kind="download", config, url)` 并经 `polling.Download` 重试，无则 `DownloadBinary(kind="download", "/videos/"+id+"/content")`；结果均为 `{mode:"video", video:{dataUrl, mimeType}}`；`failed|cancelled` → “视频生成失败”；其余返回空 Outcome 继续轮询。
- ✅ 沿用：`newAPIVideoResultURL`（`:121-145`）：在 `data`/`result`/`video` 子对象最多下钻 2 层；`allowResultURL` 仅对嵌套对象开启（额外读 `result_url`/`resultUrl`），始终读 `video_url`/`videoUrl`/`url`；**只接受 `provider.IsPublicMediaURL` 的地址**。
- ✅ 沿用：Grok 请求体 `grokVideoBody`（`:147-175`）：`seconds` 默认 `"6"`，非正整数回退 6；`duration` 为 int、`seconds` 为字符串；`size` 经 `NormalizeVideoSize` 非空才带；`ShouldSendNewAPIVideoImages` 且有参考图时写 `image`（首张）与 `images`（全部），图片 URL 由 `OpenAIImageInputURL` 生成。
- ✅ 沿用：Seedance Videos 分支（`:177-235`）：恢复合同——`ExecutionProviderRequestID` 非空**只查询不重新 create**（注释：否则会产生第二个计费任务）；`POST /videos`（`SeedanceVideosRequestBody`）后解包 `data`，`FirstJSONString(created,"id","task_id")`；轮询 `GET /videos/{id}`；`completed|succeeded` → 取 `video_url` 外部下载，否则回退 `DownloadBinary("/videos/{id}/content")`（失败文案“Seedance 任务成功但未返回视频 URL，备用内容下载失败”）；`failed|cancelled|expired` → `seedanceErrorMessage` 缺省 “Seedance 视频生成失败”。
- ✅ 沿用：Agent Plan 分支（`:237-316`）：`providerName` 默认 Seedance，`IsVolcengineArkVideoProtocol` 时为“火山方舟”；同样“已有 provider id 只查询”；`seedanceContent` 构造 content；**Ark 视频协议下把所有 `image_url` 角色强制改为 `reference_image`**；body 含 `Model/Content/Ratio=NormalizeSeedanceRatio(Size)/Resolution=NormalizeSeedanceResolution(VQuality, Model)/Duration=NormalizeSeedanceDuration(VideoSeconds)`；音频开关默认 true、水印默认 false（仅在能力支持时下发）；`POST /contents/generations/tasks`，轮询 `GET /contents/generations/tasks/{id}`；`succeeded` 必须取到 `content.video_url`（缺失即报错）；`failed|cancelled|expired` → 报错；其余 pending。
- ✅ 沿用：`postJSON`/`postForm`/`getJSON`（`:318-343`）：用 `http.NewRequestWithContext` + `provider.APIURL` 组请求，`Authorization: Bearer <APIKey>` + `outbound.ApplyOutboundHeaders(config.Headers)`，经 `decodeJSONResponse` → `Client.Do`；`getExternalBinary` 用空 `generation.Config{}` 调 `DownloadExternal`（**不带 provider 凭据**）。
- ✅ 沿用：multipart 辅助（`:347-400`）：`writeField` 忽略 `WriteField` 错误；`writeMediaPart` 用 `mediaBytes`（优先 `DataURL`，否则 `URL`，经 `provider.DecodeDataURLMedia`）与 `provider.ProviderMediaFilename` 生成 part；`mediaBytes` 实际只接受可解码的 data URL。
- ✅ 沿用：`createVideo`（`:402-460`）：Grok → JSON `POST /videos`；否则 multipart：`model`、`prompt`、`seconds`（默认 `"6"`）、`size`（归一非空才带）、`resolution_name`（`VideoResolutionNameRequest` 非空才带）、`preset="normal"`、`ShouldSendNewAPIVideoImages` 时逐图 `input_reference[]`；任务 id 先查顶层 `id/request_id/task_id`，再查 `data` 下同名字段，否则 “视频接口没有返回任务 ID”。
- 🛠️ 圣经冲突：旧仓在 `transport` 内保留了一套**手写视频协议链**（Grok/Seedance/Agent Plan/OpenAI 视频）；PR13 `distilled/02` 明确删除旧硬编码回退链、统一走 `protocol.Registry` 单轴装配，视频由 Ark/Veo/MiniMax/NewAPI 等适配器（`greenfield/04 §1.3`）实现 `BuildCreate/ParseCreate/BuildPoll/ParsePoll/BuildCancel`。本文件只能作为“旧行为反例与不变量来源”，不能作为绿地结构。

## 3. 连接（谁用它 / 它用什么）

- 上游：bootstrap 装配 `generation_bootstrap.go:37-43` 并设 `execution.video`；`generation_runtime.go:106,186` 调 `video.Run(ctx, input)`；仅测试直接调 `RunWithPolicy`（`legacy_step16_provider_runtime_test.go:321-322`）。
- 下游：`transport/client.go`（`Do`/`DownloadExternal`/`DownloadBinary`、`decodeJSONResponse`）、`transport/video_request.go`、`generation`（`Input`/`Config`、`Engine.RunProtocolAdapterTaskWithPolicy`、`ExecutionProviderRequestID`、`EnsureOfficialProtocolAdapter`/`DeclarativeProtocolAdapterForContext`/`OfficialDeclarativeVideoInterface`、`DataURL`、`WithExecutionRequestKind`）、`generation/polling`（`Run`/`Download`/`Policy`）、`provider`（`APIURL`、`IsSeedanceVideoConfig`/`IsArkPlanVideoConfig`/`IsGrokVideoConfig`、`OpenAIImageInputURL`、`DecodeDataURLMedia` 等）、`provider/legacymedia`、`model`、`kernel`、`outbound`、`net/http`。
- 跨域边：`generation engine/video 端口（bootstrap 注入）→ transport.VideoRuntime → {protocol 适配器(官方声明式) | 手写视频协议 | generation/polling | transport.Client}`；绿地里这条链应拆为 `generation/polling` 状态机 → `protocol.Adapter` 翻译 → `provider/transport.Fetch` 执行。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例（最大）：**handwritten 协议+轮询+下载全在 transport**，`video.go` import `net/http`、`net/textproto`、`mime/multipart`、`generation/polling`、`legacymedia`、`model`、`kernel`——违反 G5（`internal/` 禁 `net/http`）。它和 `transport/config.go`、`generation_ports.go` 一起说明旧 `transport` 不是传输层而是“视频执行宿主”。
- 反例：路由靠接口类型字符串 + `IsSeedanceVideoConfig`/`IsArkPlanVideoConfig` 等布尔判定，官方声明式接口的“缺适配器直接失败”虽对，但混合了硬编码分支；PR13 要求纯 `protocol.Adapter` 单轴。`video.go:56-57` 的注释本身承认这是“协议边界”而非传输职责。
- 反例：`postForm`/`postJSON` 在 transport 里重复 `Authorization: Bearer` 与 `ApplyOutboundHeaders`（与 `client.DownloadBinary` 重复）；`writeField` 吞掉错误；`getExternalBinary` 传空 Config 依赖 `DownloadExternal` 的凭据隔离；`polling.Policy` 通过 `func()` 取值（后置注入）。
- 可复用内核（业务不变量）：**恢复时 `ProviderRequestID` 非空绝不重新 create**（防双计费）；create 后 poll/download 任一失败不得降级为“成功无内容”；`completed/succeeded` 分支下载失败保留失败语义；结果 URL 只信公网地址且下钻有限；官方声明式接口无适配器时 fail-closed（不得偷退回手写协议）；参考视频/音频与 OpenAI 风格接口不兼容要明确拒绝；Grok 默认 6 秒；Seedance 音频默认 true、水印默认 false；Agent Plan 成功必须有 `content.video_url`；下载请求标 `kind="download"` 以便效果端口区分；外部结果下载不带 provider 凭据。

## 5. 绿地重写落点（What if rewriting）

- 落点：**拆解收敛**。协议翻译 → `capability/provider/video`（或 protocol 适配器 `BuildCreate/ParseCreate/BuildPoll/ParsePoll/BuildCancel`）；轮询状态机（30s/1h、MaxNotFoundMisses=3、MaxMalformedResponses=3、MaxDownloadTries=3）→ `capability/generation/polling`；任务/结果下载 → `generation` 的结果处理；`capability/provider/transport` 只按 `RequestSpec` 经 `foundation/outbound.Fetch` 发请求、返回响应/错误（G5，无 `net/http`、无 `polling`、无 `legacymedia`）。
- 保留语义：恢复不重发；官方接口缺适配器 fail-closed；完成态必须拿到可下载结果，下载失败即失败；结果 URL 白名单；默认时长/音频/水印；Seedance 主参考图约束；Agent Plan 视频 URL 必需；外部下载不带凭据；`kind="download"` 的观察分类；失败/过期状态映射。
- 必须改变：删除手写协议链与 `VideoRuntime` 这个“视频宿主”；路由靠 `protocol.Registry.Resolve`；`net/http` 构建请求上移至内核/适配器输出 `RequestSpec`，由 transport 执行；`func() polling.Policy` 改为显式注入的只读策略；`writeField` 不得吞错。
- 最小测试点：恢复场景（有 provider id）断言不发 create；create 失败不进入 poll；poll 完成但下载失败返回失败；结果 URL 非公网被忽略回退 content 下载；官方接口无适配器报错而非走手写分支；参考视频+OpenAI 风格拒绝；Grok/Seedance/Agent Plan 请求体字段与默认值（表驱动 httptest）；`kind="download"` 与取消/错误传播。

## 6. 证据

- `backend/internal/provider/transport/video.go:25-77` — 运行时结构、路由顺序与官方适配器 fail-closed。
- `backend/internal/provider/transport/video.go:78-145` — 通用视频创建/轮询/下载与结果 URL 提取。
- `backend/internal/provider/transport/video.go:147-235` — Grok 请求体、Seedance 恢复+轮询+下载。
- `backend/internal/provider/transport/video.go:237-316` — Agent Plan 创建/恢复/轮询。
- `backend/internal/provider/transport/video.go:318-400` — 请求构造、外部下载与 multipart。
- `backend/internal/provider/transport/video.go:402-460` — `createVideo` 两分支与任务 id 提取。
- `backend/cmd/server/bootstrap/generation_bootstrap.go:37-43`、`generation_runtime.go:106,186` — 装配与调用点。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.3`、`distilled/02-task-generation-models.md:28,78` — 轮询常量与删除硬编码回退链的改判。
