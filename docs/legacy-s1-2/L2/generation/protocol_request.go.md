# `protocol_request.go`

> 域：generation · 角色：统一 Input → 协议请求映射、参考素材发送策略与水合策略 · 迁移判断：收敛合并 · 代码量：约 294 行（非空）

## 1. 角色（承担什么）

把 generation 的统一输入翻译成 `protocol.GenerationRequest`（模型/提示/图片/视频/音频/比例/分辨率/质量/时长/数量/操作/消息/供应商选项），并定义参考素材传输策略（`url/base64/inherit/protocol`）的校验、水合策略（是否需要公网 URL、是否优先 URL、遮罩例外）。

## 2. 业务逻辑（可验证的事实）

- ✅ 传输策略值只能是 `""/inherit/protocol/url/base64`；`ResolveReferenceMediaTransport`：子级空/inherit 用父级，`url/base64` 显式保留，`protocol` 及空最终解析为空（协议默认）（`protocol_request.go:14-53`）。
- ✅ `ValidateReferenceTransportProtocol`：显式策略仅用于非 text 且已安装声明式适配器；否则报“当前协议未声明可配置的 JSON 素材合同”；`ValidateMediaTransportRequest`：有上传文件或非 JSON content-type 时不允许显式覆盖（`:55-83`）。
- ✅ `ReferenceMediaPolicy`：`url` 且有 mask→拒绝（带遮罩图片编辑需文件）；`url`→RequireURL+PreferURL；`base64` 且 RequireURL→拒绝；否则 ForceBase64；其他值拒绝（`:85-107`）。
- ✅ 水合策略 `MediaHydrationPolicyFor`：默认 `PreferURL=ProviderPrefersMediaURLs`；NewAPI/Ark/MiniMax 等固定 `RequireURL/PreferURL=true`；manifest `RequiresPublicMediaURLs` 强制 URL；有 mask→都 false（`:109-126`）。
- ✅ `ProviderPrefersMediaURLs`：有 mask→false；列出的协议（chat/openai-response/claude/grok/ark image+video/xai/novita/minimax/newapi/doubao-tts…）→true；再按 `IsGrokVideoConfig/IsSeedanceVideoConfig/IsArkPlanVideoConfig`（`:128-144`）。
- ✅ `ProtocolRequestFromInput` 映射：`ProviderOptions` 仅当 `Config.ImageParameters==nil` 时读 `metadata.providerOptions`（按 namespace）；图片 `response_format` 由 `GrokImageResponseFormat`/`ConfiguredImageResponseFormat` 决定，存在则写入对应 namespace，否则删除；`Operation` 取 metadata `videoEditOperation` 优先、`videoOperation`；`Extra` 含 videoSeconds/audio*/count；`Inputs = Images+Videos+Audios`；文本历史只保留 user/assistant/system 且内容非空（`:146-232`）。
- ✅ 比例：image + openai-image 时 `NormalizePixelSize`；否则原样。分辨率：image 用 `ImageResolution`；video 优先 `VideoResolutionNameRequest(VideoCapability, vquality)`（声明写法），否则原样（`:183-202`）。
- ✅ 图片引用 `ProtocolImageReferences`：按顺序转 `MediaReference`，`Mask` 追加（kind=image，order=图片数）；用 `protocol.BuildImageReferences` 传 `VideoFrameHints{Operation, StartFrameID, EndFrameID}`（首尾帧提示来自 metadata）（`:271-287`）。
- ✅ `ProtocolMediaReferences` 调 `protocol.NormalizeMediaReferences`；单条映射把 ID/URL/DataURL/Role/MIME(优先 MimeType 后 Type)/Name/StorageKey/Bytes/Width/Height/DurationMs 归一（`:289-313`）。
- ❓ `applyProtocolProviderOptions` 仅对 Grok/OpenAI 图片处理 `response_format`；其他协议的 `providerOptions` 透传依赖 metadata；绿地应由协议 adapter 承担选项封装。
- ❓ 视频首尾帧提示只有 `StartFrameID/EndFrameID` 两个 metadata，而不是由 `ReferenceInput.Role` 驱动——GEN-01/02 改判后应改为 role 字段。

## 3. 连接（谁用它 / 它用什么）

- 上游：`protocol_runtime.go:94`（`RunProtocolAdapterTaskWithPolicy` 构造 request）、`cancellation.go:62,82`、`protocol_result.go`（request 用于结果清单解析）。
- 下游：`protocol.GenerationRequest/BuildImageReferences/NormalizeMediaReferences`、`kernel`、`model`。
- 跨域边：generation 输入 → protocol 请求；`provider` 适配器消费 `GenerationRequest`；绿地请求映射可由 `capability/generation/submission`（冻结请求）产出，`provider` 负责编码。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：参考素材传输策略的优先级（渠道→模型→协议默认）、mask 例外、显式 url/base64 的非法组合拒绝、协议文件上传限制、请求映射字段语义、首尾帧 hints。
- 反例：`ProviderPrefersMediaURLs` 按 20+ 协议枚举 + 模型名（grok/seedance）判定，硬编码协议清单；绿地由 adapter 元数据 `RequiresPublicMediaURLs`/编码声明。
- 反例：首尾帧语义靠 `Metadata` 字符串键（`videoStartFrameNodeId/EndFrameNodeId`）和 operation，而非引用角色；GEN-02 的 `ParseTaskReferences` 应统一。
- 反例：`providerOptions` 与 `imageParameters` 二选一（`Config.ImageParameters==nil`），两套参数通道并存，容易漏传/覆盖。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission`（请求规范化与冻结，产出带角色引用的中间请求）+ `capability/provider`（`BuildCreate` 编码、传输策略由 adapter metadata 声明）；`capability/generation/reference`（`ParseTaskReferences`/角色）。
- 保留：传输策略优先级与拒绝条件、mask 例外、请求映射字段、首尾帧语义（改由角色承载）。
- 改变：协议清单数据驱动；providerOptions 单通道；不读模型名魔法判定；不把 `GenerationRequest` 依赖 `protocol` 具体结构（可定义 generation api 请求类型）。
- 最小测试：url+mask 拒绝；base64+RequireURL 拒绝；inherit 解析；operation/视频时长/数量映射；首尾帧 role 进入请求 hints；`providerOptions` 仅按声明透传。

## 6. 证据

- `backend/internal/generation/protocol_request.go:14-144` — 传输策略与水合。
- `backend/internal/generation/protocol_request.go:146-232` — 请求映射与选项。
- `backend/internal/generation/protocol_request.go:271-313` — 引用与首尾帧 hints。
