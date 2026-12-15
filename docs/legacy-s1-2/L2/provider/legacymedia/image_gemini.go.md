# `image_gemini.go`

> 域：provider · 角色：Gemini Images 适配器（多模态 parts + inlineData 解析） · 迁移判断：保留并重写 · 代码量：约 128 行

## 1. 角色（承担什么）

`RunGeminiImageTask` 手写旧协议：把提示词与参考图转成 Gemini `generateContent` 的 `contents[].parts[]` 多模态请求，调用 `/models/{model}:generateContent`，再从 `candidates[].content.parts[]` 的 `inlineData`/`fileData` 提取图片引用，交给 `FinishImageResult` 统一入库。属于“厂商协议翻译 + 响应解析”层。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：硬限制三项——`Mask != nil` 拒绝（“Gemini Images 不支持蒙版编辑，请移除蒙版后重试”）；`ReferenceVideos` 或 `ReferenceAudios` 非空拒绝（“不支持参考视频或音频”）；提示词与参考图都为空时报“请求缺少提示词或参考图”（`image_gemini.go:18-38`）。即 Gemini 图片只走 text + reference images。
- ✅ 沿用：parts 顺序：先 `strings.TrimSpace(Prompt)` 非空则 `{Text}`，再按 `ReferenceImages` 顺序每张读原始字节→`{InlineData:{MIMEType,Data:base64}}`；读取失败包“读取 Gemini Images 参考图失败”（`:25-35`）。
- ✅ 沿用：`GeminiImageBytes` 用 `mediaBytes`（优先 `DataURL` 否则 `URL`，经 `provider.DecodeDataURLMedia`）取数据；`http.DetectContentType` 必须 `image/`，否则“参考图片 MIME 类型无效”；声明 MIME 为 `image/*` 则用声明值，否则用探测值（`:81-94`）。
- ✅ 沿用：请求体 `contents:[{role:"user",parts}]`、`generationConfig.responseModalities=["TEXT","IMAGE"]`、`generationConfig.imageConfig` 由 `GeminiImageConfigFor` 生成；`SystemPrompt` 非空时写入 `systemInstruction`（`:39-48`）。
- ✅ 沿用：`GeminiImageConfigFor` 规则：`Config.Size` 非空、非 `auto` 且**恰好含一个冒号**时作为 `aspectRatio`（不校验比例值是否合法）；分辨率取 `FirstNonEmpty(ImageResolution, Quality)` 转小写：`low|1k→1K`、`medium|2k→2K`、`high|4k→4K`，其余不设 `imageSize`；比例与尺寸都为空时返回 nil（不发送 imageConfig）（`:61-79`）。
- ✅ 沿用：请求路径 `/models/{url.PathEscape(model)}:generateContent`，经 `PostGeminiJSON` 发送；返回解析失败直接报错（`:49-58`）。
- ✅ 沿用：`GeminiImageReferences` 遍历 `candidates[].content.parts[]`：优先 `inlineData`/`inline_data`，`data` 去空白非空才收；MIME 取 `mimeType|mime_type` 缺省 `image/png`，`mime.ParseMediaType` 失败或非 `image/` → “Gemini Images 返回了非图片 MIME 类型”；组装为 `data:{mime};base64,{encoded}` 的 `MediaReference`；否则看 `fileData.fileUri|file_uri`，非空则 `ImageURLReference(fileURL)`（`:96-127`）。
- ❓ 待确认：解析失败/被安全策略拦截（`candidates` 为空、`promptFeedback.blockReason`、`finishReason=SAFETY`）时本文件不报具体原因，只返回空引用，最终由 `FinishImageResult` 报“接口返回的图片数量无效”；是否需要在绿地解析出 blocked 原因并映射为业务错误待定。
- ✅ 事实（安全边界在后续层）：`fileUri` 直接当 URL 交给 `ImageURLReference`，本文件不校验 scheme；后续 `FinishLegacyImageResult` → `StagedImageReader` → `assets.MediaIngestor.ReadImage` 会做 `outbound.ValidateOutboundURLForAPI`、URL ≤16384、大小/`image/*` 校验（`assets/provider_media_ingest.go:44-78`）。即**校验存在但发生在下游**，本函数单独看是 fail-open 的 `ImageURLReference`。

## 3. 连接（谁用它 / 它用什么）

- 上游：`image_openai.go:34-36` 在 `InterfaceType == ChannelInterfaceGeminiImage` 时调用 `r.RunGeminiImageTask`（声明式适配器已先短路）；经 `RunImageTask` 由 bootstrap 的 `RunImage` 回调进入。
- 下游：`generation`（`Input/Config/Media/ImageResponse`、`StringField/DataURL`）、`kernel`（`FirstNonEmpty`）、`protocol.MediaReference`、`provider`（`GeminiImageRequest/GeminiImageContentPart/GeminiImageInlineData/GeminiImageConfig/DecodeDataURLMedia`）、同包 `mediaBytes/ImageURLReference/FinishImageResult`。
- 跨域边：`provider/legacymedia → generation/protocol` 的直接依赖；绿地为 `provider/image` 的 Gemini 适配器，用自身 DTO，不 import generation。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：适配器内直接构造 `provider.GeminiImageRequest` 等 DTO 并把响应塞进 `map[string]interface{}` 再手工 `type assert`（`GeminiImageReferences` 大量 `_, _ = ...` 忽略类型断言失败），坏响应会静默变成“0 张图”；绿地应为强类型响应结构 + 显式失败（未知/空 candidates 给出原因）。
- 反例：`fileUri` 来自上游响应却未做 URL 安全校验；如果上游被劫持或返回内网地址，下载路径存在 SSRF 风险（见 `staged_image.go`）。同时 `aspectRatio` 只校验“一个冒号”，不校验合法比例枚举，非法值会原样发上游。
- 可复用内核：仅允许 text + image（拒绝视频/音频/蒙版）；`inlineData`/`inline_data` 与 `mimeType`/`mime_type` 双命名兼容；MIME 缺省 PNG 但必须 `image/*` 才收；参考图声明 MIME 信任但以内容探测兜底；prompt 为空但有参考图也允许（图生图）；`responseModalities` 固定 LANGUAGE+IMAGE 的语义。
- 参考角色：本文件把所有 `ReferenceImages` 平铺成 parts 里的图片，没有“首帧/尾帧/参考”角色区分；若绿地 Gemini 图像支持角色，需由 `generation` 的 `ReferenceInput.Role` 决定（GEN-01..03），不能继承旧 `ReferenceImages` 的“一袋图”。
- 结构：`GeminiImageConfigFor`、`GeminiImageBytes`、`GeminiImageReferences` 三个纯函数已具备可测内核，绿地可平移进 `image` 适配器包内 `internal` 并保留表驱动测试。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/image/` 的 Gemini 适配器（`protocol.Adapter`：BuildCreate 生成 `generateContent` 的 `RequestSpec`，ParseCreate/ParsePoll 解析 inline/file 引用）；比例/分辨率映射为纯函数可单测。
- 必须保留：三种硬拒绝（蒙版、参考视频/音频、空输入）；parts 顺序与 base64 inlineData；`responseModalities`；MIME 白名单与默认 PNG；inline_data 兼容命名。
- 必须改变：强类型响应解析并显式报 blocked/空候选；不 import `generation`/`protocol` 的领域类型（用自身 DTO 或 transport 类型）；`fileUri` 只接受受信任的下载路径并走统一 SSRF 校验；参考图按 role 处理。
- 最小测试点：`inlineData` 与 `inline_data` 两形态；非图片 MIME 拒绝；空 candidates 行为；`Size="16:9"` → aspectRatio、`Size="16:9:1"` 忽略；`low/2k/high` 映射；文件引用解析。

## 6. 证据

- `backend/internal/provider/legacymedia/image_gemini.go:18-59` — 入口拒绝项、parts 构造、请求体与路径。
- `backend/internal/provider/legacymedia/image_gemini.go:61-79` — imageConfig 比例/分辨率映射。
- `backend/internal/provider/legacymedia/image_gemini.go:81-94` — 参考图字节与 MIME 校验。
- `backend/internal/provider/legacymedia/image_gemini.go:96-128` — 响应候选解析与 status/blocked 缺口。
- `backend/internal/provider/legacymedia/image_openai.go:22-36` — 路由进入 Gemini 分支。
- `backend/internal/provider/legacymedia/image_result.go:32-61` — 引用后续入库与数量校验。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.3` — `provider/image` 内置适配器（Gemini）。
