# `transport/hydration.go`

> 域：provider · 角色：参考素材水合（资源归属校验→内联字节/签名 URL/外链策略→看图压缩） · 迁移判断：保留并重写 · 代码量：约 248 行

## 1. 角色（承担什么）

`MediaHydrator`：把 `generation.Input` 的参考图片/视频/音频与遮罩变成协议可发送的形态——校验资源归属，按渠道/模型媒体传输策略与协议要求决定“签名 URL / 内联 data URL / 保留外部链接”，并在“看图/图层规划”场景把真实像素按模型单图上限压缩后内联。它是**素材领域与 provider 协议之间的策略编排**，旧仓放在 transport；`Ready()` 在 `readiness.go:25`。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：依赖 `MediaStore.ResourceForUser(userID, resourceID)`、`MediaSource.OpenResource/ProviderResourceURL/ResourceUploadLimitMB`（`hydration.go:17-28`）；未就绪或 input nil → `generation.ErrExecutionUnavailable`（`:31-33`）。
- ✅ 沿用：`Hydrate`（`:30-70`）按 `ReferenceImages/ReferenceVideos/ReferenceAudios` 三组处理：
  - **内联看图特例**：`input.Mode == "text"` 且（`AgentRequests.Canonical != nil` 或 `metadata["edit"] == "layer-planning"`）时，第一组改用 `{ImageOnly: true}`；若 `CapabilityConfig.Text.References` 的 `MaxImages` 被超过 → 报错；`MaxBytes = MaxImageBytes`（`:37-49`）；
  - 否则非内联看图且有素材时，取 `Config.MediaTransport()` 的 image/video/audio 模式，经 `generation.ReferenceMediaPolicy(policy, mode, mask!=nil && 第一组)` 合并策略（`:51-59`）；
  - 逐条 `HydrateMedia`，最后遮罩用**原始** `policy` 水合（`:60-68`）。
- ✅ 沿用：`HydrateMedia`（`:72-142`）：`StorageKey` 非 `resource:` 前缀 → 只走外部链接策略（`:76-78,159-183`）；否则取 `resourceID`，`Store.ResourceForUser(userID, id)`（归属校验；失败文案“读取任务参考资源失败”，`:79-83`）。
- ✅ 沿用：资源校验 `validateProviderMediaResource`（`:198-222`）：`Status` 非 `ready` 拒绝；`ImageOnly` 要求 `image/` MIME；`ImageOnly` 下仅当 `text.ImageRejectable(MaxBytes)` 且原始大小 > `text.ImageCompressionMaxInput` 才在读取前拒绝（否则压缩后再核）；非 `ImageOnly` 且 `MaxBytes>0 && Size>MaxBytes` 拒绝；`ImageOnly && PreferURL && 对象存储` → `text.ErrImageLimitNeedsPixels`（强制必须读字节）。
- ✅ 沿用：交付形态（`:87-101`）：`useObjectURL = RequireURL || (PreferURL && resourceUsesObjectStorage(resource))` → `Source.ProviderResourceURL(resource, time.Time{})` 写 `media.URL`、清 `DataURL`，并回填 MimeType/Bytes/Width/Height/DurationMs。
- ✅ 沿用：内联路径（`:102-141`）：非强制内联时，若原 `DataURL` 已是 `data:` 则**保留**（`retainProviderInlineMedia`，`:144-146`）；否则 `Source.OpenResource(userID, id)` 取字节（归属校验），用 `providerMediaReadLimit(uploadMB, policy)` 限读：`Megabytes(uploadMB)`，非 ImageOnly 再取 `min(·, MaxBytes)`，ImageOnly 取 `min(·, text.ImageCompressionMaxInput)`（`:185-196`）；`io.ReadAll(LimitReader(limit+1))` 超限报错；ImageOnly 空内容报错；MIME 由声明值 + 字节嗅探归一；`prepareInlinePixels` 在 ImageOnly 下 `text.CompressImage(data, mime, MaxBytes)`，压缩后仍超限则拒绝（`:247-262`）；写 `DataURL`，ImageOnly 或 ForceBase64 时清 `URL`，回填元数据。
- ✅ 沿用：外部素材策略 `hydrateExternalProviderMedia`（`:159-183`）：`ExplicitTransport=="url"` 要求非空且非 `data:` 的 URL，并过 `outbound.ValidateOutboundURLForAPI`（SSRF）、清 `DataURL`；`ForceBase64` 要求 `data:` 并清 `URL`；`RequireURL` 且 `DataURL` 为 `data:` 时拒绝（“JSON 视频协议的参考素材不能使用内嵌数据”）；否则原样放行。
- ✅ 沿用：`referenceMediaPolicy`（`:224-241`）只复制 6 个策略字段（ForceBase64/ExplicitTransport/RequireURL/PreferURL/ImageOnly/MaxBytes）委托 `generation.ReferenceMediaPolicy`；其规则来自 `generation/protocol_request.go:85-107`：`url` 模式带遮罩拒绝、强制 URL；`base64` 模式与 RequireURL 冲突拒绝；未知模式拒绝。
- ❓ 待确认：`ImageRejectable` / `ImageCompressionMaxInput` / `CompressImage` 的精确阈值在 `provider/text`；`Hydrate` 对 `input.Mask` 用原始 `policy` 而非组策略（`:66-68`），是否有意需与 `generation.MediaHydrationPolicyFor` 对照（`protocol_request.go:121-124` 对 Mask 清 RequireURL/PreferURL）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`transport/generation_ports.go` 的 `MediaHydrator.HydrateGenerationMedia`（`:17-18`，`{PreferURL: preferURL}`）与 `MediaPreparation.HydrateAndPrepareMedia`（`:69-73`，完整 policy）；由 `generation/engine.go:242` 经 `MediaHydrationPolicyFor` 产生策略后调用。
- 下游：`generation`（Input/Media/MediaHydrationPolicy/ReferenceMediaPolicy/DataURL/StringField）、`model.Resource`、`provider`（`ResourceUsesObjectStorage`、`NormalizedMediaMimeType`）、`outbound.ValidateOutboundURLForAPI`、`provider/text`（`CompressImage`、`ImageRejectable`、`ImageCompressionMaxInput`）、`kernel`；实际资源/URL 能力由 `assets` 侧实现 `MediaStore`/`MediaSource` 后注入。
- 跨域边：`generation → provider/transport.MediaHydrator → assets(资源归属/打开/签名 URL)`；绿地里这是 `generation` 的素材准备用例，资产读取应走 `assets/api` 端口，不应属于 provider transport。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：素材水合是**生成/资产领域用例**（归属校验、模型图片上限、压缩、传输策略），却放在 `provider/transport` 并 import `assets`、`generation`、`provider/text`、`model`、`outbound`——transport 既做策略又做 IO，`generation_ports.go` 再用适配壳把它接回 generation，形成“transport 实现 generation 端口、generation 又定义策略函数”的双向耦合。
- 反例：`MediaStore`/`MediaSource` 是直接吃 `*model.Resource` 持久化 DTO 的宽接口（4 方法），且 `ProviderResourceURL(resource, time.Time{})` 传零值时间，签名 URL 的有效期/时钟由实现决定、接口未表达；绿地把资源读取收窄为 assets api 的不透明引用与显式 TTL。
- 反例：`ImageOnly` 场景靠 `provider/text` 的压缩函数与常量（`ImageCompressionMaxInput`、`ImageRejectable`）跨层拼装，`providerMediaReadLimit` 与 `validateProviderMediaResource` 两处阈值必须同步，容易漂移；`hydrateExternalProviderMedia` 对 `ExplicitTransport` 只认 `"url"`、`ForceBase64` 优先于 `RequireURL` 的隐式顺序也是脆弱点。
- 可复用内核（**安全/业务边界**）：资源必须按 `userID` 做归属读取（`ResourceForUser`/`OpenResource(userID, id)`）；状态 `ready` 才可用；看图必须内联真实像素且压缩到模型单图上限（URL 交付会让上游拿原图、压缩与上限失效）；外部素材在 `url` 模式必须过 SSRF 校验；`RequireURL` 与内嵌 `data:` 冲突要拒绝；`data:` 保留只对允许内联的普通任务生效；读取上限取 `min(uploadMB, policy.MaxBytes)` 防内存放大；空图拒绝。
- ❓ 反例/缺口：`retainProviderInlineMedia` 会保留客户端带来的 `data:`，此时未校验其所属资源与大小是否与模型上限一致（仅当时 `MaxBytes` 被 `providerMediaReadLimit` 绕过）——需确认该路径是否只经可信上游/是否要重新按资源校验。

## 5. 绿地重写落点（What if rewriting）

- 落点：素材准备归 `capability/generation`（如 `generation/submission` 或 `media` 子包）或 `capability/assets` 的素材读取端口；`capability/provider/transport` 只接收已经解析好的内联字节/URL 放入 `RequestSpec`，不读资源、不做压缩（G5）。资源归属/签名 URL 经 `assets/api` 窄端口注入（G3），`outbound` 只保留 URL 安全校验。
- 保留语义：三组素材分策略；内联看图（text + Agent Canonical / layer-planning）必须 `ImageOnly` 并按模型 `MaxImages/MaxImageBytes` 校验+压缩；`ready` 门禁与归属校验；对象存储优先签名 URL、否则内联；`RequireURL`/`ForceBase64`/`ExplicitTransport` 冲突拒绝；外链过 SSRF；读取上限 `min(uploadMB, MaxBytes)`；空图拒绝。
- 必须改变：从 transport 移出；`MediaStore`/`MediaSource` 改为 assets api 窄端口（不出 `model.Resource`）；压缩阈值由 generation 的模型能力配置拥有、单一来源；`data:` 保留路径补齐归属/大小校验；策略合成集中到 generation 的纯函数并可表驱动测试。
- 最小测试点：非 `ready` 拒绝；越权 `userID` 读取失败；ImageOnly 非图片拒绝、超 `MaxImages` 拒绝、超限图压缩后通过、压缩不到则拒；url 模式外链 SSRF 拒绝、`data:` 拒绝；base64+RequireURL 冲突拒绝；对象存储 `PreferURL` 走签名 URL；`UploadLimitMB`/`MaxBytes` 取小；读取超限拒绝。

## 6. 证据

- `backend/internal/provider/transport/hydration.go:17-69` — 依赖接口、`Hydrate` 分组与内联看图特例、遮罩处理。
- `backend/internal/provider/transport/hydration.go:72-142` — `HydrateMedia` 归属读取、URL/内联、压缩与回填。
- `backend/internal/provider/transport/hydration.go:144-196` — 保留内嵌、外链策略、读取上限。
- `backend/internal/provider/transport/hydration.go:198-262` — 资源校验、策略委托、`prepareInlinePixels`。
- `backend/internal/generation/protocol_request.go:85-126` — `ReferenceMediaPolicy` 与 `MediaHydrationPolicyFor` 的规则。
- `backend/internal/provider/transport/generation_ports.go:17-18,69-73` — 调用入口。
- `backend/internal/provider/transport/readiness.go:25` — `Ready()`。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.3` — 媒体/视频请求归 transport 中性执行的重写口径。
