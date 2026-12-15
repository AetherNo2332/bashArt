# `audio.go`

> 域：provider · 角色：音频生成旧协议执行器（同步 TTS + 异步任务） · 迁移判断：保留并重写 · 代码量：约 234 行

## 1. 角色（承担什么）

`legacymedia` 包中最完整的音频适配器：既有 OpenAI 风格同步 `/audio/speech`，也有轮询式 `/audio/tasks` 异步音频（含断点恢复、状态判定、结果下载与 MIME/签名校验）。它不直接持有 HTTP 客户端，而是经 `Runtime` 注入的 `PostJSON/GetJSON/PostBinary/GetBinary/GetExternalBinary` 效果函数发请求，属于“协议执行 + 结果校验”层。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：入口先看 `generation.DeclarativeProtocolAdapterForContext(ctx, InterfaceType)`，存在声明式适配器就走 `RunDeclarative`；否则才走旧手写音频协议（`audio.go:19-22`）。这是“声明式优先、旧协议回退”的双轨。
- ✅ 沿用：默认参数 `format="mp3"`、`voice="alloy"`、`speed=1`；`AudioSpeed` 非空时用 `ParseFloat(...,1)` 覆盖；`AudioInstructions` 非空映射为 `instructions`（`:26-39`）。请求体 `{model,input,voice,response_format,speed[,instructions]}`。
- ✅ 沿用：仅 `InterfaceType == ChannelInterfaceAsyncAudio` 走异步；其余 POST `/audio/speech` 取二进制，随后 `ValidateGeneratedAudio`，成功返回 `{mode:"audio",audio:{dataUrl,mimeType,format}}`（`:40-51`）。
- ✅ 沿用：异步创建前先取 `ResumedProviderRequestID(ctx)`；有值则**跳过创建直接轮询**（断点恢复不重发），无值才 POST `/audio/tasks`，并从响应 `id|task_id|request_id` 提取任务 ID；缺失/空值分别报“任务 ID 无效”/“没有返回任务 ID”（`:54-72`）。这对应圣经“`ProviderRequestID != ""` 时跳过创建直接进 `Poll`”。
- ✅ 沿用：`AsyncAudioPayload` 把 `data|result|output` 嵌套对象展开，并用外层同名字段补齐内层缺键（`:95-110`）；成功判定 `done==true` 或状态 ∈ `completed|succeeded|success|done`，或状态为空且有结果 URL（`:112-116`）。
- ✅ 沿用：轮询循环到 `PollingDeadline(ctx)`（无 ctx deadline 时默认 1h），每轮带 `WithProviderRequestKind(ctx,"poll")` GET `/audio/tasks/{id}`；状态 ∈ `failed|cancelled|canceled|expired|error` 立即失败并附上游错误信息；间隔 `2500ms` 且用 `polling.SleepContext` 支持取消；超出 deadline 报超时（`:74-93`、`generation_ports.go:93-99`）。**没有** `MaxNotFoundMisses`/`MaxMalformedResponses` 计数，单次轮询出错直接返回 ❓。
- ✅ 沿用：结果来源三级优先：`data:` URL（解码并校验 `GeneratedFileLimit` 上限）→ `IsPublicMediaURL` 则 `GetExternalBinary`（request kind=`download`）→ 否则用配置 GET `/audio/tasks/{id}/content`（`:118-146`）。候选 URL 字段按 `audio_url,audioUrl,result_url,resultUrl,output_url,outputUrl,url,data` 及嵌套 `audio/data/result/output` 递归查找，且只接受 `data:` 或 `http(s)` 前缀（`:148-162`）。
- ✅ 沿用：`ValidateGeneratedAudio`：空内容拒；`http.DetectContentType` 判为 json/text/image/video 直接拒“非音频内容”；MIME 取 `declared audio/*` → `detected audio/*` → 格式回退（仅当 declared 为空或 `application/octet-stream`）；最后必须通过签名匹配（`:169-215`）。签名：pcm/l16 非空；mp3 `ID3` 或 `0xFFE?` 帧同步；wav `RIFF....WAVE`；ogg/opus `OggS`；flac `fLaC`；aac `ADIF` 或 `0xFFF?` 帧同步；未知类型一律 false。
- ✅ 沿用：格式→MIME 白名单 `wav→audio/wav, opus→audio/opus, aac→audio/aac, flac→audio/flac, pcm→audio/pcm, mp3→audio/mpeg`，未知空（`:217-234`）。
- ✅ 事实（安全边界在注入方）：本文件对 URL 只判 `http(s)` 前缀（`provider/media.go:12-16` 的 `IsPublicMediaURL` 同样只判 scheme），但注入的 `GetExternalBinary` 实际走 `bootstrap/provider_http_transport.go:113-119` → `transport.Client.DownloadExternal` → `assets.MediaIngestor.FetchProvider`，后者先 `outbound.ValidateOutboundURLForAPI(rawURL)`、只对与 BaseURL 同源的请求释放凭据、并要求服务端暂存（`assets/provider_media_ingest.go:18-40`）。因此 SSRF 校验不缺失，但**依赖装配正确**，本文件自身无防线；`GeneratedFileLimit` 只显式约束 `data:` 结果，远程下载上限由 transport 的效果限额决定 ❓。

## 3. 连接（谁用它 / 它用什么）

- 上游：`bootstrap/generation_runtime.go:280-285` 把 `r.legacy.RunAudioTask` 注入 `legacymedia.Dispatch.RunAudio`；`bootstrap/generation_legacy_media.go:12-28` 构造 `Runtime`（注入 `PostJSON/GetJSON/PostBinary/GetBinary/GetExternalBinary`、`PollingDeadline`、`ResumedProviderRequestID`、`WithProviderRequestKind`、`GeneratedFileLimit` 等）。
- 下游：`generation`（`Input/Config/DeclarativeProtocolAdapterForContext/DataURL/DecodeDataURL/StringField`）、`generation/polling.SleepContext`、`kernel`（默认值/浮点解析）、`model.ChannelInterfaceAsyncAudio`、`provider.IsPublicMediaURL/FailureDetails`。
- 跨域边：`generation → provider/legacymedia`（旧模式执行端口）与 `provider/legacymedia → generation`（直接 import 领域包）形成双向耦合，应在绿地拆直。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：**结果 URL 来自上游任意 JSON 字段**（`audio_url/url/data/...` 递归）后再下载，等于把“上游响应内容”当可信下载来源；本文件只做 `http(s)` 前缀判断，SSRF/限额/同源凭据释放全靠注入的 `GetExternalBinary` 链（`assets.FetchProvider`）。绿地应把校验收口在统一的 transport 下载端口，并显式限制大小与 `Content-Type`，而不是依赖调用方记得走安全实现。
- 反例：`AsyncAudioPayload` 的字段同名回填、“成功状态枚举 5 个 + 空状态有 URL 即成功”是经验式宽容解析；`status==""` 判成功会让尚未完成但带 `url` 的响应被当成终态。绿地应把状态机写死并 fail-closed，未知状态不得当成功。
- 反例：轮询循环不统计 not-found / malformed 次数，单次 404 直接失败，与圣经 `MaxNotFoundMisses=3`/`MaxMalformedResponses=3` 的声明式轮询机不一致；且 `SleepContext` 失败（取消）直接透传，没有“取消需向上游核对”的语义，本文件也没有 cancel 调用。
- 可复用内核：`ValidateGeneratedAudio` 的“空/类型/签名三层校验 + 声明优先、格式回退”是真实业务精度（防上游返 JSON 错误体被当音频入库）；`data:` 结果同样受 `GeneratedFileLimit` 上限约束；断点恢复跳过创建、轮询按 request kind 标记、`2500ms` 非视频节奏都应保留到新 `audio` 适配器或 `polling`。
- 结构：`Runtime` 是 18 个函数字段的“依赖袋”，字段多且互不约束；新绿地应按 G4 收敛为 `transport.Fetch` + 少量窄端口（限额、执行上下文），避免再造一个万能 Runtime。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/audio/` 的 OpenAI 同步 TTS 与异步音频适配器（声明的 `protocol.Adapter`，BuildCreate/BuildPoll/BuildCancel + `ResultAdapter`），模型 `audio` 轴；轮询节奏交给 `capability/generation/polling`（`2500ms`、not-found/malformed 计数）；结果校验（空/类型/签名）作为 `audio/internal` 纯函数并配表驱动测试。
- 必须保留：默认 `mp3/alloy/speed=1`、`instructions` 映射；断点恢复跳过创建；终态错误枚举与中文错误；结果三级来源与大小上限；音频签名白名单与格式回退。
- 必须改变：不再 import `generation`（旧 `provider → generation` 反依赖）；丢弃 `Runtime` 依赖袋；未知状态/空状态 fail-closed；下载走统一出站安全端口；取消走 `protocol.BuildCancel` 与任务取消核对，不在轮询里静默返回。
- 最小测试点：同步 `/audio/speech` 返回 JSON 错误体被拒；mp3 ID3/帧同步两分支；`status==""` 带 URL 的响应行为；`GeneratedFileLimit` 超限；断点恢复不重复 POST；`failed/expired` 映射与超时。

## 6. 证据

- `backend/internal/provider/legacymedia/audio.go:19-52` — 声明式分流、默认参数、同步 TTS 与返回形状。
- `backend/internal/provider/legacymedia/audio.go:54-116` — 异步创建/断点恢复/轮询/状态判定/嵌套解包。
- `backend/internal/provider/legacymedia/audio.go:118-167` — 结果三级下载、大小上限、候选 URL 与错误文案。
- `backend/internal/provider/legacymedia/audio.go:169-234` — 音频内容校验、签名匹配、格式 MIME 表。
- `backend/internal/provider/legacymedia/generation_ports.go:93-99` — 默认 1h 轮询 deadline。
- `backend/cmd/server/bootstrap/generation_runtime.go:280-285`、`generation_legacy_media.go:12-28` — 装配与端口注入。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.3` — `audio/`（OpenAI/AsyncAudio/Doubao TTS）落点。
