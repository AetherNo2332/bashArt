# `image_openai.go`

> 域：provider · 角色：图片旧协议总入口 + OpenAI Images（JSON/表单/蒙版编辑）适配器 · 迁移判断：保留并重写 · 代码量：约 149 行

## 1. 角色（承担什么）

`RunImageTask` 是旧图片生成的总路由：校验 OpenAI 图片输入 → 声明式适配器优先 → Grok/即梦/方舟/Gemini 分支 → 其余按 OpenAI Images 处理。同文件实现 OpenAI 的 JSON 文生图与 multipart 图生图/蒙版编辑两条请求路径，是旧 `InterfaceType` 字符串分派的枢纽。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：入口顺序：**先**若 `InterfaceType == ChannelInterfaceOpenAIImage` 调 `ValidateOpenAIImageInput`（即便后面走声明式也会校验）；再查 `generation.DeclarativeProtocolAdapterForContext`，命中走 `RunDeclarative`；再依次分派 Grok（`ChannelInterfaceGrokImage`）、即梦（`ChannelInterfaceVolcengineJiMengImage`）、方舟（`model.IsVolcengineArkImageProtocol`）、Gemini（`ChannelInterfaceGeminiImage`）；都不匹配走下方 OpenAI 通用路径（`image_openai.go:16-36`）。
- ✅ 沿用：OpenAI 通用路径的蒙版强校验：`Mask != nil` 时，若 `InterfaceType != ChannelInterfaceOpenAIImage` 报“当前渠道未声明 OpenAI Images 编辑协议，已拒绝可能忽略蒙版的整图重绘”；若 `ReferenceImages` 为空报“蒙版编辑必须提供与蒙版同尺寸的源图片”（`:37-46`）。即**协议不明确时拒绝而非静默整图重绘**。
- ✅ 沿用：`ValidateOpenAIImageInput`：蒙版必须有参考图；`Size` 空或 `auto` 跳过；否则 `NormalizePixelSize` 后必须能拆成两个正整数 `WxH`，否则“图片尺寸无效：请选择支持的宽高比或填写正整数像素尺寸，如 1024x1024”。特例（硬编码）：BaseURL 主机为 `api.ddcat.pronhubcn.com` 时宽或高 >4096 报“ddcat 图片尺寸超过上游限制…”（`:60-80`）。
- ✅ 沿用：无参考图且无蒙版 → `postOpenAIImageJSON` POST `/images/generations`；有参考图或蒙版 → `postOpenAIImageForm` multipart POST `/images/edits`（`:47-52`）。
- ✅ 沿用：两路径共享的字段规则：`model`、`prompt=withSystemPrompt(...)`、`n=1`；`response_format` 仅当能力 profile 显式声明 `b64_json|url` 才传（`ConfiguredImageResponseFormat`）；`output_format=png` 仅当 `ImageParameterSupported(profile,"output_format")`（profile 为 nil 视为支持）；`background=transparent` 仅当能力支持且 `Config.TransparentBackground=="true"`；`quality` 仅当能力支持且非空非 `auto`，值经 `provider.NormalizeImageQuality`（1k→low/2k→medium/4k→high）；尺寸走 `ImageSizeParameterWithTier(profile, Size, ImageResolution)`（`:82-149`）。
- ✅ 沿用：multipart 的 `image` 字段按参考图顺序各写一份文件 part（`mediaBytes` 取字节、`ProviderMediaFilename(media.ID,mimeType)` 生成文件名、Content-Type 为 MIME）；`mask` 同理；Content-Type 为 `writer.FormDataContentType()`（`:103-116`；`request_values.go:27-40`）。
- ✅ 沿用：响应统一交给 `ImageDataURLs` 解析 `generation.ImageResponse`（`b64_json`/`url`）并入库（`:53-57`）。
- ❓ 待确认：未知/空 `InterfaceType` 会落到 OpenAI 通用路径（仅在带蒙版时检查协议声明），属于**隐式兜底 openai**；绿地应显式 `protocolID → adapter`，未知协议 fail-closed。
- ❓ 待确认：`api.ddcat.pronhubcn.com` 的特判是第三方中转的硬编码例外；换算后的像素漂移是否满足圣经 2.5% 容差、以及是否保留该上游特例需主控/能力规格确认。

## 3. 连接（谁用它 / 它用什么）

- 上游：`bootstrap/generation_runtime.go:262-267` 的 `RunImage` 回调 → `r.legacy.RunImageTask`；`generation/engine.go` 的旧模式执行。测试通过 `legacy_step16_provider_contracts_test.go:98` 暴露 `ValidateOpenAIImageInput`。
- 下游：`model`（各 `ChannelInterface*` 常量、`IsVolcengineArkImageProtocol`）、`provider`（`NormalizeImageQuality`、`ProviderMediaFilename` 等）、`generation`（`Input/Config/ImageCapabilityConfig/ImageResponse`、`NormalizePixelSize/ConfiguredImageResponseFormat/ImageParameterSupported` 等）、同包 `ImageSizeParameterWithTier`、`writeField/writeMediaPart/mediaBytes`、`ImageDataURLs`。
- 跨域边：`provider/legacymedia → generation/model`。`RunImageTask` 的按 `InterfaceType` 字符串链式 if 是旧路由形态，绿地应由 `protocol.Registry.Resolve(id)` 选择适配器。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：**协议分派靠 if 链 + `InterfaceType` 字符串**（Grok/即梦/方舟/Gemini/否则 OpenAI），且末尾默认分支是隐式 OpenAI——新协议接入要改路由函数，未知协议被当成 OpenAI 发出去；与圣经“单轴协议注册表、显式 Resolve”冲突。声明式优先的短路顺序也说明这里同时承担了新/旧双轨选择，职责过重。
- 反例：第三方域名 `api.ddcat.pronhubcn.com` 与 4096 上限硬编码在验证函数里；这对旧中转是业务精度，但不应写进 `provider` 内核（应交能力/渠道配置）。
- 反例：`ImageParameterSupported(profile,"output_format")` 对 nil profile 返回 true，于是未声明能力的模型也会被送 `output_format=png`；`ImageQualitySupported`/`ImageTransparentBackgroundSupported` 同样 nil→true，属于 fail-open 的能力默认。绿地要求“缺失 capability profile 必须显式报错”，不能沿用。
- 反例：文件内 `ValidateOpenAIImageInput` 只在 OpenAI `InterfaceType` 时调用（`:17-21`），其他分支的尺寸/蒙版校验各自为政（Ark、Grok、Gemini、即梦各写一份），校验口径碎片化。
- 可复用内核：蒙版编辑的“协议未声明即拒绝 + 必须有源图”是重要安全语义；能力开关控制 `response_format/output_format/background/quality/size` 的字段裁剪；OpenAI 文生图 JSON 与图生图/蒙版 multipart 的路径分叉；`withSystemPrompt` 统一系统提示词；`ImageSizeParameterWithTier` 的“按声明分辨率档位选同比例预设”规则（`video_options.go:38-62`）。
- 最小测试点：蒙版+非 OpenAI 接口拒绝；空参考图+蒙版拒绝；`Size` 非法报错；ddcat >4096 拒绝；JSON/表单路径与字段裁剪；`background=transparent` 只在声明支持时出现；未知 `InterfaceType` 的 fail-closed。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/image/` 的 OpenAI Images 适配器（`BuildCreate` 产出 JSON 或 multipart 的 `RequestSpec`，`ParseCreate` 解析 `ImageResponse`）；路由由 `protocol.Registry` + `protocolID` 决定，不再有 `RunImageTask` 总入口。
- 必须保留：蒙版不得退化的强校验与文案；`/images/generations` vs `/images/edits` 分叉；能力声明驱动的可选字段；尺寸正整数校验；`SystemPrompt` 拼接；响应 `b64_json|url` 两形态。
- 必须改变：删除 if 链和隐式 OpenAI 默认；`ddcat` 特例上移到渠道/能力配置；nil profile 不再默认支持，即缺失能力 fail-closed（圣经 §1.4）；不 import `generation/model` 领域包，改用协议自有 DTO/中性 transport；multipart 构建与大小限制归 `transport`。
- 最小测试点：上述各条 + 2 张参考图+蒙版的 multipart part 顺序/Content-Type/文件名；`auto` 省略尺寸；未知协议不下发请求。

## 6. 证据

- `backend/internal/provider/legacymedia/image_openai.go:16-58` — 总路由、声明式优先、蒙版强校验、JSON/表单分叉、响应解析。
- `backend/internal/provider/legacymedia/image_openai.go:60-80` — OpenAI 输入校验、ddcat 4096 特例。
- `backend/internal/provider/legacymedia/image_openai.go:82-149` — multipart 与 JSON 字段构造与能力开关。
- `backend/internal/provider/legacymedia/video_options.go:9-62` — 能力支持默认值与尺寸档位选择。
- `backend/internal/provider/legacymedia/request_values.go:12-40` — 提示词拼接、字节读取、multipart part。
- `backend/internal/generation/types.go:359-391` — `ImageParameterSupported/ConfiguredImageResponseFormat/GrokImageResponseFormat`。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.3, §1.4` — `provider/image` 单轴注册表与 fail-closed。
