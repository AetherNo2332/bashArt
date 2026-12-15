# `protocol/result_rules.go`

> 域：protocol · 角色：结果合同拼装、结果就绪/迟到等待、媒体 URL 解析与下载重试分类 · 迁移判断：收敛合并 · 代码量：约 213 行

## 1. 角色（承担什么）

给 generation 用的结果策略 helper：把 `Result` 转成公开 output 合同（text/media）、判断“完成但媒体未到”是否可等、结果端点是否可用、相对 URL 解析、可重试下载错误分类；以及 `AppendQuery` 这类 URL 小工具。注释自称“不做持久化/流式副作用”，但它已决定输出 DTO 与轮询等待策略。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`AppendQuery(rawURL, values)`：解析 URL，保留原有 query，逐个 `Add`，`Encode` 后返回；空 values 原样返回（`result_rules.go:16-32`）。
- ✅ 沿用：`TextResultOutput(result)` → `{"mode":"text","text":Text}`，Reasoning 非空时加 `"reasoning"`（`result_rules.go:36-42`）。
- ✅ 沿用：`ResultMediaReferences(mode, result)`：image/video/audio 取对应列表；不支持 mode 报错；列表为空报“声明式协议已完成但没有返回媒体地址”（`result_rules.go:45-61`）。
- ✅ 沿用：`MediaResultOutput(mode, result, items)`：items 为空报错；每项编码为 `{"dataUrl":"data:<mime>;base64,...","mimeType"}`；image→`{"mode":"image","images":[...全部...]}`；video→`{"mode":"video","video": encoded[0]}`；audio→`{"mode":"audio","audio": encoded[0]}`；仅 video 时附加 `usage`（`AttachResultUsage`）；其它 mode 报错（`result_rules.go:63-104`）。
- ✅ 沿用：`ResultEndpoint(adapter)`：同时满足 `ResultAdapter` 且 `ResultCapability.ResultAvailable()` 才返回（`result_rules.go:106-112`）。
- ✅ 沿用：`ResultReady(mode, result, adapter)`：非 image/video/audio 直接 true；有对应内联输出 true；否则看 `ResultEndpoint` 是否存在（即“完成后可再取结果”也算就绪）（`result_rules.go:114-124`）；`ResultHasOutput`：text 需 trim 非空；image/video/audio 需对应列表非空（`result_rules.go:126-143`）。
- ✅ 沿用：**迟到结果窗口**：`LateResultGrace = 2*time.Minute`、`LateResultMaxPolls = 24`、`LateResultStage="上游已完成，等待结果地址"`；`LateResultWait.KeepWaiting(now)`：首次调用记 `since`，`polls++`，返回 `polls<=24 && now.Sub(since)<2m`（`result_rules.go:145-165`）。宿主 `generation/protocol_runtime.go:168, 187-195` 在 succeeded 但 Result 未就绪/`ErrProtocolResultNotReady` 时继续按此等待。
- ✅ 沿用：`ResolveResultMediaURLs(manifestURL, result)`：用 BaseURL 解析并 `ResolveReference` 每张图片/视频/音频的相对 URL（空 URL 跳过）；解析错误返回（`result_rules.go:167-187`）。
- ✅ 沿用：`RetryableMediaDownload(err)`：nil、`context.Canceled`、`context.DeadlineExceeded`→false；`net.Error` 且 Timeout/Temporary→true；错误文本小写后含 `tls handshake timeout`、`connection reset`、`unexpected eof`、`broken pipe`→true；其余 false（`result_rules.go:189-206`）。
- ✅ 沿用：`protocolDataURL(mime, data)`：空 mime→`application/octet-stream`；取 `;` 前部分拼 `data:<mime>;base64,<b64>`（`result_rules.go:208-213`）。
- 测试断言：`result_rules_test.go` 5 个 Test：相对 URL 解析、text/media 输出合同、ready/迟到等待、URL query 与下载重试分类、空媒体拒绝。

## 3. 连接（谁用它 / 它用什么）

- 上游：`generation/protocol_result.go:162`（`ResolveResultMediaURLs`）、`:190`（`TextResultOutput`）、`:212`（`MediaResultOutput`）、`:234`（`RetryableMediaDownload`）；`generation/protocol_runtime.go:157, 168, 188`（`ResultReady`/`LateResultWait`）；`task/application/media_recovery.go:211`（`RetryableMediaDownload`）；`analytics`/旧 `cmd/bootstrap` 测试引用；旧架构把 `MediaResultOutput`、`mediaReferencesFromManifestValue` 列入 media 白名单（`internal/architecture/media_allowances.go:10-11`）。
- 下游：`context`、`encoding/base64`、`errors`、`fmt`、`net`、`net/url`、`strings`、`time`。
- 跨域边：`generation → protocol`（结果合同与等待）；`task → protocol`（重试分类）；`assembly` 测试引用。

## 4. 反思（旧实现的反面教材或可复用内核）

- 业务值：迟到结果窗口 `2m/24 次` 与 `LateResultStage` 是 PR13 distilled/02 明确列出的行为（`distilled/02-task-generation-models.md:28`），必须保留，但归 `capability/generation/polling`（绿地的 polling 已有 30s/1h 等参数，需确认 2m/24 是否已落）；`ResultReady` 的“有独立 result 端点也算就绪”是真实协议形态（如需要鉴权下载的供应商）；`RetryableMediaDownload` 的取消/超时不重试是正确语义。
- 归属错位：`TextResultOutput`/`MediaResultOutput` 产出的是**公开任务结果 DTO**（`mode/text/images/video/audio/dataUrl`），并做 data URL 编码与 URL 重写——这是 generation 的结果投影/资产入库前形态，不是“协议翻译”。旧架构不得不为 `result_rules.go` 的两个函数开 `media.url-rewrite` 白名单（`architecture/media_allowances.go:7-11`），正说明它越了 media 边界。
- 重复：`MediaResultOutput` 的 video/audio 只取 `encoded[0]`，与 `ResultMediaReferences` 的“全部列表”语义不同；image 全取、video/audio 取首——这是旧输出合同，需明确保留还是改判（W1 多结果？）。
- 阈值命名 `LateResultGrace`/`MaxPolls` 在 protocol 包，而持续轮询与超时由 generation 控制；协议包不该知道“轮询几次”。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/polling`（LateResultGrace 2m / MaxPolls 24 / LateResultStage、ResultReady 判定、重试分类）；`capability/generation` 的结果投影（TextResultOutput/MediaResultOutput/dataURL 编码、相对 URL 解析）；`task` 的媒体恢复复用 generation 暴露的分类函数（不能 import protocol 的私有策略）。`capability/protocol` 只保留“Adapter 是否声明 ResultAdapter/ResultCapability”的查询（可放 api 纯函数）。
- 保留：2m/24 与 stage 文案；ResultReady 的端点兜底；ResolveResultMediaURLs 的相对 URL 解析；RetryableMediaDownload 的取消/超时/网络错误分类；`AppendQuery`。
- 改变：输出 DTO 归 generation 的 result/submission 投影；`AttachResultUsage` 只 video 的规则要确认是否保留；`MediaResultOutput` 的“video/audio 取首、image 全取”若改判要写明；`ResultEndpoint` 依赖 `ResultAvailable` 的类型断言可保留在 protocol api。
- 最小测试点：迟到窗口边界（24 次/2m 前）；succeeded 无媒体且无 result 端点→未就绪；有结果端点→就绪；相对 URL（含 query/fragment）；取消/超时不重试、EOF/connection reset 重试；output 合同形状；空媒体拒绝。

## 6. 证据

- `backend/internal/protocol/result_rules.go:36-104` — 结果合同拼装。
- `backend/internal/protocol/result_rules.go:106-165` — 就绪判定与迟到等待。
- `backend/internal/protocol/result_rules.go:167-213` — URL 解析/重试分类/data URL。
- `backend/internal/generation/protocol_result.go:162, 190, 212, 234` — 宿主调用。
- `backend/internal/generation/protocol_runtime.go:157, 168, 187-195` — 就绪/迟到等待调用。
- `backend/internal/architecture/media_allowances.go:7-11` — media 白名单为 protocol 开的例外。
- `PR13 docs/distilled/02-task-generation-models.md:28` — 2m/24 迟到结果窗口的台账。
