# `protocol/manifest_message_content.go`

> 域：protocol · 角色：按线格式构造文本 user content（含图片/视频/音频块） · 迁移判断：收敛合并 · 代码量：约 49 行

## 1. 角色（承担什么）

`manifestUserContent(request)`：把 `Prompt`、`Images`、`Videos`、`Audios` 组装成文本请求的 user content 数组；并按“是否 Claude 线”把图片块写成 Anthropic 的 `{type:"image", source:{base64|url}}` 或 OpenAI 的 `image_url`。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：Prompt 去空白非空时先放 `{type:"text", text:Prompt}`（`manifest_message_content.go:5-9`）。
- ✅ 沿用：Claude 线判定：`request.InterfaceType == TextWireClaude` 直接真；否则仅当 `Capability=="text"` 时用 `TextWireForPath(request.LinePath)=="claude-api"` 或 `AnthropicWireForBaseURL(request.BaseURL)` 回退（覆盖“渠道 api_format 标成 openai 但实际打 /messages”的兼容场景）（`manifest_message_content.go:10-18`）。
- ✅ 沿用：每张图片取 URL 优先、DataURL 其次；空跳过。Claude 线：先 `{type:"url", url:val}`，若 val 是 data URL 且能拆成 `data:<mime>;base64,<data>` 则改 `{type:"base64", media_type, data}`；非 Claude 线：`{type:"image_url", image_url:{url:val}}`（`manifest_message_content.go:19-35`）。
- ✅ 沿用：视频→`{type:"video_url", video_url:{url}}`；音频→`{type:"audio_url", audio_url:{url}}`（不区分线）（`manifest_message_content.go:36-47`）。
- ✅ 沿用：输出会被 `manifestRequestValues` 使用：有 `userContent` 时追加 `{role:"user", content: ...}`；若只有一条 text 且没有 Images/Videos/Audios，则 content 退化为纯 `request.Prompt` 字符串（`manifest_request.go:227-248`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`manifest_request.go:228` 的 `manifestRequestValues` 调 `manifestUserContent`；进而进入请求 env 的 `request.messages`，被 manifest 模板读取。
- 下游：只 import `strings`；复用 `defaultValue`、`manifestSplitDataURL`、`TextWireForPath`、`AnthropicWireForBaseURL`。
- 跨域边：文本协议（Claude/OpenAI 兼容）多模态请求形状；`generation` 注入 `InterfaceType`/`LinePath`/`BaseURL`（`generation/protocol_request.go`，旧仓 host 侧）供判断。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：Anthropic 与 OpenAI 的 image 块形状差异是真实坑（Anthropic 拒绝 `image_url`，注释举例 HTTP 422 unknown variant）；用 `InterfaceType` 优先、路径/BaseURL 回退的三级判定有线上背景（`manifest_message_content.go:10-18`）。
- 问题：这段“协议线多模态消息编码”与 `provider/text` 的多模态归一（绿地方向）职责重叠——同一个“把平台媒体变成上游 content 块”的规则会有 manifest 版与 text 适配器版两套；且依赖 host 注入的非序列化字段（InterfaceType/LinePath/BaseURL）作为隐式输入，独立可测性差。
- `AnthropicWireForBaseURL` 的宽子串判定会在此处放大误判后果（整条消息被按 Claude 发）；绿地应以显式 wire/interface 为唯一依据。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text`（各线多模态消息编码）；旧职责并入 text 轴，manifest 只负责模板占位。
- 保留：Claude 线图片 `source:base64|url`、其他线 `image_url`；data URL 拆 mime+base64；视频/音频 `video_url`/`audio_url`；空媒体跳过。
- 改变：不读 `InterfaceType`/`LinePath`/`BaseURL` 隐藏字段做全局猜测，改为 text 适配器构造时确定的 kind/wire；不再被 `manifestUserContent` 与 provider 重复实现；`gs://` 等非 http(s) 媒体在此不校验（由 `manifest_text.go` 校验），绿地统一在输入校验处拒绝。
- 最小测试点：Claude 线 data URL→base64 块、http URL→url 块；OpenAI 线 `image_url`；Chat 多图顺序；视频/音频块；仅文本时 content 退化为字符串；空 URL 跳过。

## 6. 证据

- `backend/internal/protocol/manifest_message_content.go:5-49` — 全部实现。
- `backend/internal/protocol/manifest_request.go:227-248` — `manifestRequestValues` 的使用。
- `backend/internal/protocol/manifest_request_test.go` — `TestManifestRequestClaudeWireImageBlocks`、`TestManifestRequestOpenAIWireImageBlocks`、`TestManifestRequestClaudeWireByBaseURLFallback`。
- `backend/internal/protocol/manifest_text.go:196-210` — 另一侧的媒体 URL 校验（`gs` 也允许）。
