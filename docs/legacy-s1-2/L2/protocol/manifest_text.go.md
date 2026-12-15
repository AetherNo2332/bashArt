# `protocol/manifest_text.go`

> 域：protocol · 角色：声明式文本消息的归一化投影（parts/textInput）与媒体校验 · 迁移判断：收敛合并 · 代码量：约 264 行

## 1. 角色（承担什么）

为 manifest 文本协议提供“增量文本视图”：`manifestTextValues(messages, request)` 返回 `textMessages`（每条含 role、规范化 parts、拼接 text）与 `textInput`（所有 parts、types、invalidCount、remote 计数）。它解析多种消息块形态（OpenAI/Claude/Responses/input_audio）、校验 data URL 与远程 URL、按 MIME 给 format。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：先 `manifestTextCurrentMessages`：当请求带 Images/Videos/Audios/Inputs 时，重建最后一条 user 消息：Prompt 文本 + 各媒体按 `image_url/video_url/audio_url` 块（仅 Inputs 时按 `kind` 决定；未知 kind 产生 `unknown` 块）；若原最后 user 消息已是“当前”形态则替换，否则追加（`manifest_text.go:81-116`）。
- ✅ 沿用：对每条消息：content 做 JSON round-trip 归一（失败→`{type:"unknown"}`）；数组逐个 `manifestTextPart`，每 part 保留 `raw`；若 part 非 inline 且无 mimeType，可用 `mediaTypes`（从请求各媒体组的 URL/DataURL→MIMEType）补 MIME，解析失败或与 part type 前缀不符则 `valid=false`（`manifest_text.go:28-52`）。
- ✅ 沿用：part 解析：字符串→text；`type` 为 `text/input_text/output_text` 取 `text`（须 string）；`image_url/input_image`→image、`video_url/input_video`→video、`audio_url`→audio，取 `{url}` 或字符串；`image/video/audio` 块支持 `source.type=base64`（拼 data URL）或 `url`；`input_audio` 按 format `mp3→audio/mpeg`、`wav→audio/wav` 拼 data URL；未知→`unknown, valid=false`（`manifest_text.go:118-175`）。
- ✅ 沿用：`manifestTextMediaPart`：data URL 必须 `;base64`、`mime.ParseMediaType` 成功且 MIME 前缀==kind、base64 **严格解码**成功且非空→valid，记录 mimeType/data/format；否则按 URL：`url.Parse` 成功、`Host != ""`、无 Userinfo、scheme ∈ `http|https|gs` 才 valid；若块给 `mimeType` 必须解析成功且前缀匹配；**本投影绝不抓取媒体**（注释：访问与归属由宿主负责）（`manifest_text.go:177-211`）。
- ✅ 沿用：`manifestTextMediaFormat`：image jpeg/png/gif/webp；audio mpeg/wav/ogg/flac/mp4/aac/webm；video mp4/webm/quicktime→mov/mpeg/mkv/avi/flv/3gpp→three_gp；未知空（`manifest_text.go:222-264`）。
- ✅ 沿用：统计：`types` 去重出现顺序；`invalidCount` 逐 part 计；`remoteImage/Video/AudioCount` 仅对非 inline 媒体计（`manifest_text.go:27, 55-78`）。
- 测试断言：`manifest_text_test.go` 覆盖历史保留、当前参考素材、逐 part 校验（`TestManifestTextProjectionPreservesHistoryAndMedia` 等）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`manifest_request.go:281-284`：仅当 `request.Capability==text` 时调用，写入 `request.textMessages`/`request.textInput` 供 manifest 模板使用（旧 1.0 兼容；新插件用 `request.messages`）。
- 下游：`encoding/base64`、`json`、`mime`、`net/url`、`strings`；复用 `manifestArray`/`manifestString`/`manifestSplitDataURL`/`defaultValue`。
- 跨域边：文本协议 manifest 与 `provider/text` 的媒体输入归一重叠；生态上属“text 轴”。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：媒体 URL/data URL 的校验规则（拒绝 userinfo、仅 http/https/gs、严格 base64、MIME 前缀匹配）比“只看非空”严谨；这套规则应与 provider/text 共享而不是各写一份。
- 重复：与 `provider/text` 的输入归一、`manifest_message_content.go` 的输出组装、`manifest_adapter.go` 的媒体提取构成三套“媒体→块/值”转换；`gs://` 只在 `manifest_text.go` 放行，而 `manifest_message_content.go` 直接透传任意字符串——同一请求在两套视图下合法性不同（一个 valid=false，一个照发）。
- 增量视图的定位：注释说是 additive view、不影响 legacy messages/provider-native Agent；但新增 `textMessages/textInput` 会让 manifest 作者面临“读 `messages` 还是 `textMessages`”两套语义，旧 70+ 包可能依赖其中一套，是资产而非纯粹的好设计。
- 观测 `invalidCount`/`remote*Count` 只在投影里统计，host 是否据此拒绝请求由 manifest 校验表达式决定；若不使用统计字段，非法媒体不会被拦。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text`（统一文本输入归一/媒体校验）；manifest 不再维护平行文本投影，或在兼容层内复用 text 轴的归一结果。
- 保留：媒体校验规则（严格 base64、MIME 前缀、URL scheme/host/userinfo、gs 是否允许需确认）；多种历史 content 块兼容（`text/input_text/output_text`、`image_url/input_image`、`source.base64|url`、`input_audio`）；format 映射表。
- 改变：只保留一套文本 part 归一；`manifest_message_content` 与本文件对同一媒体给出一致判定；不在 protocol 内放 264 行文本归一（provider/text 为该轴所有者，PR13 04 §1.3）。
- 最小测试点：三类线块形态；data URL 严格 base64/MIME 前缀；远程 URL 拒绝 userinfo、非 http(s)/gs；历史消息保留 + 当前媒体替换；format 映射；invalid/remote 计数。

## 6. 证据

- `backend/internal/protocol/manifest_text.go:13-79` — 主投影与统计。
- `backend/internal/protocol/manifest_text.go:81-175` — 当前消息重建与 part 解析。
- `backend/internal/protocol/manifest_text.go:177-264` — 媒体校验与 format 表。
- `backend/internal/protocol/manifest_request.go:280-284` — 仅 text 调用。
- `backend/internal/protocol/manifest_request_test.go` — Claude/OpenAI 块与 BaseURL 回退测试。
- `backend/internal/protocol/manifest_text_test.go` — 投影三测试。
