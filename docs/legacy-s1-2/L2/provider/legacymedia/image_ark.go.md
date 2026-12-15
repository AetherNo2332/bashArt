# `image_ark.go`

> 域：provider · 角色：火山方舟图片适配器（像素区间归一 + 参考图请求） · 迁移判断：保留并重写 · 代码量：约 105 行

## 1. 角色（承担什么）

`VolcengineArkImageTask` 的手写旧协议实现：把 `generation.Input` 翻译成 `/images/generations` JSON 请求体（模型、提示词、n、b64_json、水印关闭、尺寸、参考图 `image`），并在 `size` 参数下把像素总数夹到方舟允许区间。属于“厂商适配器 + 纯计算”层。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`RunVolcengineArkImageTask` 先拒绝蒙版（`input.Mask != nil` → “火山方舟图片协议不支持蒙版编辑，请移除蒙版后重试”），再构造 body、POST `/images/generations` 解析 `generation.ImageResponse`，最后交给 `ImageDataURLs` 统一暂存/入库（`image_ark.go:18-31`）。**不支持蒙版时显式失败**，不退化为整图重绘。
- ✅ 沿用：请求体固定 `model`、`prompt = withSystemPrompt(config.Prompt)`、`n=1`、`response_format="b64_json"`、`watermark=false`（`:33-40`）。
- ✅ 沿用：尺寸走 `ImageSizeParameter(ImageCapability, Config.Size)`：能力缺省（nil profile）返回 `size + NormalizePixelSize(value)`；有 profile 时按 `Size.Parameter` 取 `size|aspect_ratio`，`auto` 不传，空值回落到 `profile.Size.Default`；仅当 key 为 `size` 时再经 `NormalizeVolcengineArkImageSize` 归一（`:41-46`；`video_options.go:17-36`）。
- ✅ 沿用（硬数值）：方舟图片像素区间 `[3686400, 4624220]`（约 1920²–2150²）。已在区间内的尺寸原样返回；低于下限按 `ceil` 放大到下限、高于上限按 `floor` 缩到上限，缩放系数 `sqrt(target/pixels)`，宽高各自 `/2` 取整后再 `*2` 保证偶数；随后循环按 2 像素调整（宽高谁大调谁）直到落入区间（`:13-16,66-104`）。
- ✅ 沿用：参考图用 `provider.OpenAIImageInputURL(image)` 转成 URL/data URL（只接受 `data:image/` 或 http(s)，其他 `data:` 报 MIME 无效）；**1 张写标量 `body["image"]`，多张写数组**；0 张不传 `image`（`:47-63`）。注意旧 `Media` 里同时有 `DataURL` 与 `URL` 时的优先级由 `OpenAIImageInputURL` 决定（`media.go:55-72`）。
- ❓ 待确认：`NormalizeVolcengineArkImageSize` 把目标比例强缩到像素区间时只调宽高 ±2，若尺寸极端细长，可能改变宽高比且循环上界由 `width>2 && height>2` 保证终止；是否需要保留原始比例（例如不做此夹取，改由能力层声明）须在绿地对齐 `generation` 的 2.5% 像素漂移容差规则。
- ❓ 待确认：`VolcengineArkImageBody` 对未知 `ImageSizeParameter` key（如 profile 配置成非 size/aspect_ratio）静默不传尺寸；`NormalizePixelSize` 失败时返回原串，是否会导致上游拒参由调用层兜底。

## 3. 连接（谁用它 / 它用什么）

- 上游：`image_openai.go:31-33` 的 `RunImageTask` 在 `model.IsVolcengineArkImageProtocol(InterfaceType)` 时调用 `r.RunVolcengineArkImageTask`（声明式适配器优先已在 `:22-24` 短路）；`bootstrap/generation_runtime.go:262-267` 经 `legacy.RunImageTask` 进入。
- 下游：`generation`（`Input/Config/ImageResponse/ImageCapabilityConfig`、`NormalizePixelSize`、`withSystemPrompt` 同包）、`provider.OpenAIImageInputURL`、同包 `ImageSizeParameter`、`ImageDataURLs`。
- 跨域边：`generation → provider/legacymedia`（旧图执行）；`provider/legacymedia → generation`（类型与尺寸纯函数）。绿地应为 `generation → provider/image` 的适配器调用，不反向依赖。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：**厂商像素规则硬编码在 provider 文件里**（3686400/4624220 与夹取算法），`generation` 已有“分辨率与像素漂移 ≤2.5%”的统一能力匹配规则，两套像素规则分散且可能互相打架；绿地应把“档位→像素”放能力/规格层，适配器只做枚举映射或使用显式能力值。
- 反例：该文件只覆盖 **参考图**（`ReferenceImages`）路径，没有区分参考图的角色（首帧/尾帧/reference，GEN-01..03）；旧 `Input` 只有平铺的 `ReferenceImages/ReferenceVideos/ReferenceAudios`，参考角色丢失风险在 provider 层无法纠正。绿地输入必须是带 `Role` 的 `ReferenceInput`，图片适配器只接受 role 合法的引用。
- 反例：`watermark=false` 固定写死、`n=1` 固定写死，没有从配置/能力读取；厂商特有字段（watermark）混在通用 body 构造中，未来变更需改代码。
- 可复用内核：显式拒绝蒙版而非忽略；`image` 单张标量/多张数组的请求形状；尺寸归一保持偶数的思路；提示词统一 `SystemPrompt + "\n\n" + Prompt` 拼接（`request_values.go:12-18`）这一业务约定在各适配器一致。
- 最小测试点：像素区间边界（3686400、4624220、各 ±1）；偶数保持；极大/极小尺寸循环终止；1 张/多张参考图 body 形状；`auto` 不传 size；蒙版拒绝。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/image/` 内 Ark 适配器（实现 `protocol.Adapter` 的 `BuildCreate/ParseCreate`，或 manifest 驱动的请求模板）；尺寸映射归 `capability/generation` 能力规格/`image` 适配器内部纯函数，并配表驱动测试。
- 必须保留：像素区间夹取语义（作为 Ark 能力声明的约束）、蒙版拒绝、b64_json + watermark=false 默认、`image` 单/多张形状、参考图 URL 形态校验。
- 必须改变：不再 import `generation`（用自身请求/响应 DTO + 中性 `transport.RequestSpec`）；不把 `*generation.Input` 当参数；参考图按 role 过滤/校验（GEN-01..03）；不静默丢弃未知尺寸参数，未知值应显式报错。
- 最小测试点：上述边界 + `RequestSpec` 无凭据泄漏；`ImageCapability` 缺失时 fail-closed（圣经禁止 fail-open）。

## 6. 证据

- `backend/internal/provider/legacymedia/image_ark.go:13-16,66-104` — 像素常量与夹取算法。
- `backend/internal/provider/legacymedia/image_ark.go:18-64` — 蒙版拒绝、body 构造、参考图单/多张与 URL 转换。
- `backend/internal/provider/legacymedia/video_options.go:17-36` — `ImageSizeParameter` 的 profile/auto/default 规则。
- `backend/internal/provider/legacymedia/request_values.go:12-18` — 系统提示词拼接。
- `backend/internal/provider/legacymedia/image_openai.go:22-36` — 声明式优先与 Ark 分支路由。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.3, §1.4` — `provider/image` 与 2.5% 容差/GEN 规则。
