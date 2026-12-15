# `types.go`

> 域：generation · 角色：核心输入/能力/配置类型与基础归一化 · 迁移判断：改判修订 · 代码量：约 509 行（非空）

## 1. 角色（承担什么）

generation 域的公共数据模型：统一生成输入 `Input`、执行配置 `Config`、媒体 `Media`、四类模型能力声明（`ModelCapabilityConfig` 及其 Text/Image/Video 子结构）、以及一批跨域共用的归一化小函数（分辨率、像素尺寸、data URL、MIME、渠道模型键）。它是旧包最核心的“合同文件”，但同时也承载了运行时配置与凭据字段。

## 2. 业务逻辑（可验证的事实）

- ✅ `Input` 是画布/工作台统一入参：`mode/prompt/config/referenceImages/Videos/Audios/textHistory/mask/metadata/agentRequests/textOptions`；`StreamText/MaxOutputTokens/OnTextDelta/OnReasoningDelta/VideoCapability` 等运行时字段 `json:"-"` 不落库（`types.go:24-44`）。
- ✅ `Config` 同时含渠道/模型选择字段（`ChannelID/ChannelModelKey/PriceTierID/ProviderModelKey/Model/InterfaceType/APIFormat/BaseURL`）与**凭据**（`APIKey/SecretKey`），还含可选 `CapabilityConfig`（可由任务输入反序列化）与工作流配置（`types.go:77-114`）。
- ✅ 能力声明不含供应商字段名：文本阈值 `ContextWindowTokens/MaxOutputTokens/References/Thinking`；图片 `Parameters/References/Size/Resolution/Quality/MaxOutputs`；视频 `References/Duration/Ratios/Resolutions/Operations/Default*/GenerateAudio/Watermark/Processing/FixedScreenSpec`（`types.go:151-319`）。
- ✅ 视频处理常量：FPS 策略 `keep_source|user_select`，源视频上限默认 `180` 秒，处理操作 `enhance`，协议 `volcengine-mediakit-enhance-video`，视频提示词默认上限 `8000`（`types.go:272-279`）。
- ✅ `NormalizePixelSize` 固定比例→像素表：`1:1→1024x1024`、`3:2→1536x1024`、`2:3→1024x1536`、`4:3→1360x1024`、`3:4→1024x1360`、`16:9→1824x1024`、`9:16→1024x1824`、`21:9→2352x1008`；`auto`/空返回空（`types.go:393-421`）。
- ✅ `NormalizeVideoResolution`：`""/auto/medium/high→720p`、`low→480p`、`4k→2160p`、`2k→1440p`、其余补 `p`；`VideoResolutionNameRequest` 对 `auto/default/medium/high` 返回空（走模型默认）（`types.go:423-466`）。
- ✅ `IsSeedanceVideoConfig` 以模型名包含 `seedance`/`doubao-seedance` 或 Ark Plan 判定；`IsGrokVideoConfig` 以模型名包含 `grok` 判定（`types.go:339-356`）。
- ✅ `ChannelModelKey` 取 `ChannelModelKey` 优先于 `Model`，并去掉 `models/` 前缀（`types.go:542-545`）。`ChannelAPIFormatForProtocol`：Gemini 两类→`gemini`、Claude→`claude`、空→渠道默认、其余→`openai`（`types.go:552-564`）。
- ❓ `ImageParameterSupported(nil)` 返回 `true`（`types.go:359-362`）——缺失图片 profile 时静默放行 `response_format/output_format` 校验，是 fail-open 的一处小口子，绿地须改为缺 profile 即拒。
- ✅ `DataURL`/`DecodeDataURL` 约定 `data:<mime>;base64,...`；`NormalizedMediaMimeType` 仅当声明为空或 `application/octet-stream` 时用 `http.DetectContentType` 兜底（`types.go:513-540`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task` 的输入/执行适配、`logicalmodel` 路由与报价、`channeladmin` 能力编辑、`provider` 适配器大量引用这些类型；`creationplatform` 也直接消费（待拆）。
- 下游：仅 `kernel`（错误/字符串工具）、`model`（渠道接口枚举）、`outbound`（Header 类型）、`protocol`（`ImageParameter`）。
- 跨域边：`generation` 的 `Input/Config/ModelCapabilityConfig` 是 `task ⇄ generation ⇄ logicalmodel ⇄ channeladmin ⇄ provider` 的事实共享载体；绿地应把这些类型收回各自 `api`，不再互相穿透结构体。

## 4. 反思（旧实现的反面教材或可复用内核）

- **凭据混入领域类型**：`Config.APIKey/SecretKey/BaseURL` 使一份“生成输入”同时是渠道凭据载体，容易随日志/快照/错误链路扩散（`types.go:85-87`）。绿地：`generation` 只见 capability/请求事实，凭据只在 `capability/provider` 与 `assembly` 解析（与 PR13 “凭据不进 domain”一致）。
- **`CapabilityConfig` 可来自任务输入**（`types.go:106`）且 `validateCustomChannelTaskCapability` 直接信它（见 `task_capability.go:478-546`）：客户端可伪造能力画像绕过约束。绿地必须只从渠道模型/目录取 profile。
- **模型名魔法判定**：`strings.Contains(model, "seedance"/"grok")` 决定执行分支（`types.go:347-356`）；新模型改名即掉分支。绿地应由 capability profile 的 `operations`/`protocol` 声明驱动。
- 可复用：`Input/VideoCapabilityConfig` 字段语义与四类能力声明是旧仓打磨出的合同，可作 `capability/generation/api` 的字段来源，但要拆掉凭据与 transport 细节。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/api`（纯 request/capability 类型）+ `capability/generation/submission`（约束投影）；`Input/Config` 的传输字段拆分：渠道/凭据/HTTP 归 `capability/provider` 与 `assembly`。
- 保留：能力声明的字段语义、分辨率/像素归一化表、MIME 约定。
- 改变：去掉 `CapabilityConfig` 入参信任；`ImageParameterSupported(nil)=true` 改 fail-closed；`net/http` 的 `DetectContentType` 移到 `foundation/outbound` 或 provider。
- 最小测试：缺 profile 的 `response_format` 拒绝；`auto/medium/high` 不被当作显式分辨率；`models/` 前缀剥离；`NormalizePixelSize` 表逐项。

## 6. 证据

- `backend/internal/generation/types.go:24-114` — Input/Config 字段与凭据。
- `backend/internal/generation/types.go:151-319` — 四类能力声明与视频处理常量。
- `backend/internal/generation/types.go:339-466` — 模型名判定、像素/分辨率归一化。
- `backend/internal/generation/types.go:513-564` — data URL/MIME/渠道键/APIFormat。
- 相关：`backend/internal/generation/task_capability.go:478-546`（信任输入 profile）、`backend/internal/provider/transport/generation_ports.go:11-20`（provider 反向引用 generation 类型）。
