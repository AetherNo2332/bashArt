# `protocol/types.go`

> 域：protocol · 角色：协议 DTO、枚举与插件 Manifest wire 类型 · 迁移判断：改判修订 · 代码量：约 463 行

## 1. 角色（承担什么）

protocol 的公共类型层：能力/表面/状态枚举、`MediaReference`/`OutputOptions`/`GenerationRequest`/`RequestSpec`/`CreateResult`/`PollResult`/`Result`、`Metadata`、`Manifest` 全家族（provider、payment、SMS、workflow、canvas node、transform、command 等贡献），以及 `Manifest` 的自定义 JSON 编解码和 `RequestSpec.Validate`。它既是纯 DTO，也夹带了整套插件平台清单。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`Capability` 四值 `text|image|video|audio`（`types.go:8-16`）；`Surface` 五值 `admin.system-channel|user.custom-channel|canvas|creation|agent`（`types.go:18-27`）；`Status` 五值 `pending|processing|succeeded|failed|cancelled`（`types.go:29-37`）。
- ✅ 沿用：`MediaReference` 字段 `ID/URL/DataURL/Kind/Role/MIMEType/Name/Order/Weight/Metadata/Ephemeral`（`types.go:39-51`）；`OutputOptions` 为 provider 中立输出面（`Count/Duration/AspectRatio/Width/Height/Resolution/Quality/FPS/GenerateAudio/Watermark/Format/Options`，`types.go:56-69`）。
- ✅ 沿用：`GenerationRequest` 字段面覆盖 capability/model/prompt/instructions/messages/三类媒体 + inputs/输出参数/operation/output/providerOptions/imageParameters/extra（`types.go:78-109`）；`InterfaceType`/`BaseURL`/`LinePath` 标 `json:"-"`——是宿主解析出的线格式线索，不进上游 body、不序列化（`types.go:99-107`）。
- ✅ 沿用：`RequestSpec` = method/path/originPath/contentType/headers/query/body/files/auth（`types.go:124-134`）；`RequestFilePart` 引用 `MediaReference`（`types.go:136-141`）；`CreateResult`/`PollResult` 带 `Stage`/`QueueAhead`（-1 表上游未给），`Result` 带 `Images/Videos/Audios/Text/Reasoning/Usage`（`types.go:143-170`）。
- ✅ 沿用：`Metadata` 除展示/分类/作用域外，带执行约束：`Enabled`、`Installable`、`Execution`、`RequiresPublicMediaURLs`、`DetachedPolling`、`IdempotentCreate`、`UnavailableReason`、`Kind`（`generation|processing`）、`TextWire`/`AgentWire`、`Auth`（仅声明，不含密钥）、`LegacyAliases`（`types.go:181-215`）。
- ✅ 沿用：`ProviderKind.IsProcessing()` 仅 `processing` 为真，空值等同 `generation`（`types.go:220-226`）。
- ✅ 沿用：`Manifest` 自定义 JSON：wire 端字段为 `apiVersion,id,name,version,author,description,documentation,entry,surfaces,enabled,installable,runtime,permissions,configuration,contributes`；`author` ↔ `Metadata.Vendor`，`enabled` 缺省为 `true`（`types.go:258-308`）。`Metadata` 是不可序列化的内部投影，避免第二份 wire 格式（`types.go:256-257`）。
- ✅ 沿用：`ManifestContributions` 除 `Providers` 外还含 `SMSProviders/PaymentProviders/Workflows/CanvasNodes/Transforms/Commands/AssetSources/UsageObservers/AICapabilities/Agents/ImportExport`（`types.go:331-344`）——这是 plugin 平台清单，不是协议翻译。
- ✅ 沿用：`ManifestProvider` 声明 `create/upload/agent/poll/cancel/result/response/agentResponse/auth/parameters/imageParameters/validations`（`types.go:384-406`）；`ManifestAuth` 有 `type/field/secretField/header/prefix/query/username/service/region`，**无任何密钥值**（`types.go:408-418`）。
- ✅ 沿用：`RequestSpec.Validate()`：method 或 path 为空报错；`len(Files)>0` 时 `ContentType` 必须是 `multipart/form-data`（`types.go:455-463`）。
- ❓ 版本/兼容语义未在类型层表达：`Manifest.APIVersion` 仅由 `ValidateManifest` 接受 `yingce.plugin/v1|v2`（`manifest.go:277-279`）；两个版本共享同一 `Manifest` 结构，没有按版本分支解析。

## 3. 连接（谁用它 / 它用什么）

- 上游：全 protocol 包；`generation` 构造/消费（`protocol_runtime.go`、`protocol_request.go`、`protocol_result.go`）；`provider/*` 实现 DTO；`channeladmin` 读 `Metadata`；`plugincenter` 读写 `Manifest`。
- 下游：仅 `encoding/json`、`fmt`（`types.go:3-6`）。
- 跨域边：`protocol/api` 是 DTO 契约面；`channeladmin → protocol`（Metadata）、`logicalmodel → protocol`（`ImageParameter` 另见 `image_parameters.go`）、`plugincenter → protocol`（Manifest）、`payment → protocol.ManifestPaymentProvider`（`payment/types.go` 等）。

## 4. 反思（旧实现的反面教材或可复用内核）

- **God DTO 文件**：463 行里同时有“翻译端口需要的 DTO”（GenerationRequest/RequestSpec/Result/Adapter metadata 子集）、“插件生命周期/权限/运行时描述”（Runtime/Entry/Surfaces/Permissions/Configuration）、“支付/短信/工作流/画布节点贡献”。PR13 04 §1.3 把 protocol 收敛为纯翻译层；把这些全部留在 protocol 会让支付域、插件市场、画布域都反向依赖翻译包。
- `Metadata` 里大量 `json:"-"` 的派生字段（Create/Poll/Cancel/Auth/TextWire/…）既不是 wire，也不是翻译必需，是“manifest 归一化后的执行投影”；把执行投影塞进 DTO 使同一语义有两处来源（原 Manifest 与 Metadata）。
- 值得保留：`GenerationRequest` 的 `json:"-"` host 线索隔离、`OutputOptions` 中立输出、`ProviderKind` 区分生成/处理、`RequestSpec.Validate` 的两条硬校验（路径相对性另在 `manifest_values.go:45-48`）、`ManifestAuth` 不含密钥的纪律。
- `AgentToolCall` 的 `ThoughtSignature` 在 old `adapter.go:64` 是专用字段；旧 `AgentResult.Usage`/`GenerateRequest.Extra` 等自由 map 是“未知字段透传”的代价，绿地应在契约中明确哪些是保留键。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/protocol/api/contract.go`（DTO 与 `Adapter`/`Registry`/facet 接口；旧形态已有）；provider 专属的 wire 字段放 `capability/provider/<axis>` 内部类型。
- 保留：Capability/Surface/Status 枚举与值；MediaReference/OutputOptions/GenerationRequest/RequestSpec/Result；`OriginPath`；`RequestSpec.Validate` 的两条规则；`ManifestAuth` 只声明字段名；`QueueAhead`/`Stage` 如果 W1 仍需队列感知轮询要保留（当前绿地契约已省 `QueueAhead`，见开放问题）。
- 改变/剥离：`ManifestContributions` 的 payment/SMS/workflow/canvas/command 等贡献迁出 protocol（属于插件中心/支付域/画布域，W1 不建）；`Manifest` 只保留 provider 子集（id/version/name/vendor/categories/scopes/legacyAliases/enabled/execution/create/poll/cancel/response 等，当前绿地 `manifest/internal/manifest.go:44-79` 即此形）；`Metadata` 的派生执行字段不进对外 DTO，由 manifest 归一化在 internal 完成。
- 最小测试点：wire 往返 `author↔Vendor`、`enabled` 缺省 true；`RequestSpec.Validate` 负例；`ProviderKind` 投影；`GenerationRequest` 的 `json:"-"` 字段不出现在上游 body。

## 6. 证据

- `backend/internal/protocol/types.go:8-37` — 枚举。
- `backend/internal/protocol/types.go:78-161` — 请求/规格/响应 DTO。
- `backend/internal/protocol/types.go:172-254` — Parameter/Metadata/Manifest。
- `backend/internal/protocol/types.go:258-308` — Manifest JSON 往返。
- `backend/internal/protocol/types.go:331-418` — 贡献与 provider/auth 声明。
- `backend/internal/protocol/types.go:455-463` — `RequestSpec.Validate`。
