# `request.go`

> 域：provider · 角色：出站请求鉴权/分类/文件名/data URL 工具 · 迁移判断：收敛合并 · 代码量：约 116 行

## 1. 角色（承担什么）

出站请求侧的纯工具：按 `APIFormat` 写鉴权头、媒体同源判断、按方法与路径给请求归类（create/poll/download/repair）、判断是否计费、`Retry-After` 解析、multipart 上传文件名清洗、data URL 解码。属于“HTTP 请求规则 + 计费分类”层，但直接操作 `net/http`。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`ApplyAuth(req, config)`：`APIFormat=="claude"` → 写 `x-api-key` + `anthropic-version: 2023-06-01`；`"gemini"` → `x-goog-api-key`；否则 `Authorization: Bearer <APIKey>`（`request.go:15-27`）。调用方负责先填 BaseURL/APIKey。
- ✅ 沿用：`SameProviderOrigin(baseURL, rawURL)`：两边都解析成功且 scheme/host 非空，scheme 与 host 大小写不敏感相等才为 true；只有同源才允许给媒体地址附渠道鉴权头（`:29-37`）。
- ✅ 沿用：`RequestKind(method, path)`：GET 且路径去尾斜杠后以 `/content` 结尾或含 `/download` → `download`，其他 GET → `poll`；非 GET 且路径含 `repair` → `repair`；其余 POST（含未知）→ `create`（`:39-51`）。未知 POST 默认创建是保守的计费归类。
- ✅ 沿用：`RequestIsBillable(method, kind)`：仅 POST 可能计费；`cancel`、`cache-create`、`cache-delete`、`upload` 四类不计费，其余 POST 计费（`:53-64`）。
- ✅ 沿用：`ParseRetryAfter(value, now)` 委托 `generation.ParseRetryAfter`（`:66-69`）。
- ✅ 沿用：`ProviderMediaFilename(id, mimeType)`：只保留 `[A-Za-z0-9_-]` 字符，最长 64 字节（`builder.Len()`），清洗后为空回退 `reference`；按 MIME 取 `mime.ExtensionsByType` 首个扩展名，无则 `.bin`；结果 `reference-<base><ext>`（`:71-96`）。
- ✅ 沿用：`DecodeDataURLMedia(value, mediaType)`：必须以 `data:` 开头（否则“后端任务队列需要 data URL 形式的本地参考素材”）；按逗号切 header/encoded（无逗号“data URL 格式错误”）；MIME 取分号前、去 `data:` 前缀；`base64.StdEncoding` 解码；MIME 为空回落传入 `mediaType`；返回 `(raw, NormalizedMediaMimeType(mime, raw), nil)`（`:98-116`）。
- ❓ 待确认：`DecodeDataURLMedia` 未限制解码后大小/未处理 URL-safe base64，编码异常时的错误原样返回（可能含底层细节）；绿地在 generation/transport 侧是否需要单素材大小上限需核对。

## 3. 连接（谁用它 / 它用什么）

- 上游：provider 的 text/image/video/audio 适配器构建请求时调 `ApplyAuth`、`RequestKind`、`ProviderMediaFilename`、`DecodeDataURLMedia`；`transport` 调用日志/计费统计依赖 `RequestKind`/`RequestIsBillable`；媒体下载用 `SameProviderOrigin` 决定是否带鉴权。
- 下游：`net/http`、`net/url`、`mime`、`encoding/base64`、`generation`（Retry-After、Config）。
- 跨域边：`provider` 内部 + `generation.Config`；计费分类（billable）实际是 `billing`/`generation` 的计费口径，却由 provider 定义，跨域归属错位。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：`ApplyAuth` 直接改 `*http.Request`，把 transport 细节写进 provider 根包；绿地 G5 禁止 `internal/`/不变量子包 import `net/http`，出站必须经中性 `Fetch` 端口 + `RequestSpec`（headers 作为数据），auth 头应成为 RequestSpec 的字段由一个显式 auth 策略生成。
- 反例：`RequestIsBillable` 把计费口径（哪些 POST 计费）放在 provider，且 `RequestKind` 靠路径子串猜（`/content`、`/download`、`repair`）——若厂商路径变化会错归类，计费/日志口径应与协议显式声明（manifest/请求种类）绑定。
- 反例：`ApplyAuth` 对未知 `APIFormat` 默认 Bearer，属 fail-open 的默认分支：拼错格式会静默发错误鉴权头；应显式枚举并拒绝未知格式。
- 可复用内核：`SameProviderOrigin` 的“仅同源带鉴权头”是防密钥泄露给第三方媒体域的关键不变量；`ProviderMediaFilename` 的字符白名单+64 上限阻断路径穿越/扩展注入；data URL 的 MIME 归一顺序；`RequestKind`/`RequestIsBillable` 的计费分类集合（cancel/cache/upload 不计费）。

## 5. 绿地重写落点（What if rewriting）

- 落点：auth 头生成/同源判断/文件名清洗/data URL 解码 → `capability/provider/transport`（中性 `RequestSpec` + `Fetch` 端口，纯 header 数据，不 import net/http）；计费分类 → `capability/generation`（或 task 调用日志）按请求种类声明；MIME/媒体处理 → transport 或 generation 输入校验。
- 保留：三种 APIFormat 的 header 名与 `anthropic-version` 值；同源才带鉴权；文件名白名单 64 上限；`reference-` 前缀；四类不计费 POST；未知 POST 视为 create 的保守口径；data URL 解码与 MIME 回退。
- 改变：未知 APIFormat 显式报错；`RequestKind` 不再靠路径子串，由适配器在 `Build*` 返回的请求种类给出；不直接改 `http.Request`。
- 最小测试点：三格式 header golden；跨域媒体不带鉴权；文件名穿越输入清洗到 64；计费/不计费种类表；data URL 缺前缀/无逗号/base64 非法。

## 6. 证据

- `backend/internal/provider/request.go:15-27` — `ApplyAuth` 三格式与默认 Bearer。
- `backend/internal/provider/request.go:29-37` — `SameProviderOrigin` 判定。
- `backend/internal/provider/request.go:39-64` — 请求归类与计费判定。
- `backend/internal/provider/request.go:66-69` — `ParseRetryAfter` 转发。
- `backend/internal/provider/request.go:71-96` — 上传文件名清洗与扩展名。
- `backend/internal/provider/request.go:98-116` — data URL 解码与 MIME 归一。
- `backend/internal/provider/request.go:3-13` — 直接 import `net/http` 与 `generation`。
