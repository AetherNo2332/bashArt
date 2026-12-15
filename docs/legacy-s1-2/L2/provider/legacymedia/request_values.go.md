# `request_values.go`

> 域：provider · 角色：请求构造共享小工具（系统提示词拼接/media 字节/multipart part） · 迁移判断：收敛合并 · 代码量：约 41 行

## 1. 角色（承担什么）

四个无状态辅助函数：`withSystemPrompt` 统一拼系统提示词；`mediaBytes` 把 `generation.Media` 解成字节+MIME；`writeField`/`writeMediaPart` 写 multipart 表单字段与素材文件 part。被 OpenAI 图片表单、Gemini、即梦与音频之外的图片路径共用，属于“请求编码工具”层。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`withSystemPrompt`：`SystemPrompt` 去空白；空则原样返回 `prompt`；非空则 `system + "\n\n" + prompt`。所有图片适配器（Ark/Grok/OpenAI/即梦）提示词都走它，保证同一拼接语义（`request_values.go:12-18`；测试 `legacy_provider_test.go:1205-1207`）。
- ✅ 沿用：`mediaBytes`：优先 `media.DataURL`，为空才取 `media.URL`；交给 `provider.DecodeDataURLMedia(value, media.Type)`。**该函数只接受 `data:` URL**——非 `data:` 报“后端任务队列需要 data URL 形式的本地参考素材”，解析 `data:<mime>;base64,<data>`，MIME 为空时回落到 `media.Type` 并做 `NormalizedMediaMimeType` 归一（`:19-25`；`provider/request.go:99-116`）。
- ✅ 沿用（差异事实）：因此 **OpenAI 表单编辑、Gemini 参考图、即梦参考图都只收 data URL 参考图**；而 Ark（`provider.OpenAIImageInputURL`）与 Grok 接受公网 URL。同一 `ReferenceImages` 跨适配器输入策略不一致，是真实的遗留行为。
- ✅ 沿用：`writeMediaPart`：`mediaBytes` 取字节；`Content-Disposition: form-data; name=<字段>; filename=<ProviderMediaFilename(media.ID,mimeType)>`；`Content-Type=<mime>`；写原始字节。`ProviderMediaFilename` 只保留 `[A-Za-z0-9_-]`、截断 64 字符、按 MIME 查扩展名缺省 `.bin`，防路径/扩展注入（`request_values.go:27-40`；`provider/request.go:72-96`）。
- ❓ 事实（缺陷）：`writeField` 用 `_ = writer.WriteField(...)` **吞掉写错误**（`:26`）；写失败会在后续 `writer.Close()`/发送阶段才暴露，错误归因不清。

## 3. 连接（谁用它 / 它用什么）

- 上游：`image_openai.go:85-111,125-128`（form 字段与 image/mask part）；`image_gemini.go:82`（`mediaBytes`）；`jimeng.go:63`（`mediaBytes`）；`image_ark.go:36`、`image_grok.go:32`（`withSystemPrompt`）。
- 下游：`mime`、`mime/multipart`、`net/textproto`、`generation`（`Media/Config`）、`provider`（`DecodeDataURLMedia/ProviderMediaFilename`）。
- 跨域边：`provider/legacymedia → provider`（同域共享）；这些 helper 目前留在 `legacymedia`，使 `transport` 等其他子包不易复用。绿地为 `provider/transport` 的 multipart/请求编码能力。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：**两种参考图输入策略并存且不可见**：`OpenAIImageInputURL` 收 http(s)，`mediaBytes` 只收 data URL；调用方把同一素材传给不同适配器会得到不同错误，输入校验没有统一契约。绿地应在 `generation` 输入契约里统一“参考素材必须是啥形态”，适配器按能力声明做转换或明确拒绝。
- 反例：写错误被吞（`_ =`）；multipart 文件句柄/内存缓冲全在内存 `bytes.Buffer`（`image_openai.go:83`），大图多张会放大内存，无水印/大小校验；multipart 构建属传输层，应迁 `transport`。
- 可复用内核：`SystemPrompt + "\n\n" + Prompt` 的固定拼接；`data:` 解析的严格性（格式错/base64 错/非 data: 均显式报错）；安全文件名生成（字符白名单、长度上限、MIME 扩展名）；part 的 `Content-Disposition`/`Content-Type` 形状。
- 最小测试点：`SystemPrompt` 空白/非空；`data:` 大小写与坏 base64；非 data URL 拒绝；文件名注入（`../`、超长、中文）清洗；`writeField` 错误不再被吞。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/transport` 的请求编码（multipart builder、安全文件名、字段写入错误传播）；`provider/image|video|audio` 各自内部的提示词/素材适配纯函数；参考素材形态校验归 `capability/generation/submission` 的输入冻结。
- 必须保留：系统提示词拼接；安全文件名；data URL 严格解析；multipart 字段名（`image`/`mask`）与 Content-Type。
- 必须改变：不再有“部分适配器收 URL、部分只收 data URL”的隐性差异；错误不吞；multipart 不依赖 `generation.Media/Config` 领域类型；不做整图内存缓冲前先明确大小上限与流式写入。
- 最小测试点：`mediaBytes` 对 http URL 的显式错误；文件名清洗；`SystemPrompt` 拼接；part 头字段。

## 6. 证据

- `backend/internal/provider/legacymedia/request_values.go:12-40` — 四个 helper 的全部行为。
- `backend/internal/provider/request.go:72-116` — `ProviderMediaFilename` 与 `DecodeDataURLMedia` 的清洗/严格解析。
- `backend/internal/provider/legacymedia/image_openai.go:82-118` — multipart 表单使用方式与内存 `bytes.Buffer`。
- `backend/internal/provider/legacymedia/image_gemini.go:81-94`、`jimeng.go:60-70` — `mediaBytes` 的 data-URL-only 影响面。
- `backend/internal/provider/legacymedia/image_ark.go:50-57`、`image_grok.go:91-96` — 接受公网 URL 的对照路径。
- `backend/cmd/server/bootstrap/legacy_provider_test.go:1205-1207` — 提示词拼接断言。
