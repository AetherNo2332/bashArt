# provider/legacymedia 补漏笔记（供 L1/provider.md 合成）

> 范围：`pr10@1b8377ae5` 的 `backend/internal/provider/legacymedia/` 全部 **13 个非测试 .go**（另有 1 个测试 `video_reference_test.go`，只作证据）。配套 L2：`L2/provider/legacymedia/<文件名>.go.md` 共 13 篇。
> 性质：只读研究；不改源码/快照/圣经/既有 provider 文档。坐标均为 `backend/internal/...:line`（物理行号）。

## 0. 一句话结论

`legacymedia` 不是“独立 provider 包”，而是旧 `generation` 的 **legacy-mode 媒体执行器**：13 个文件全部 import `generation`（全 provider 子树共 56 个非测试文件 import generation：legacymedia 13 + transport 11 + text 18 + provider 7 + videoprocessing 4 + text/geminicache 3），由 `generation.LegacyDispatcher` 反向驱动，方法挂在 18 字段的 `Runtime` 依赖袋上，装配点集中在 `bootstrap`。它承载了 Ark/Gemini/Grok/OpenAI Images/即梦的旧手写图片协议、OpenAI 同步 + 异步音频、Seedance 素材/选项纯函数，以及旧图片结果的“下载→暂存→删除”桥。

## 1. 文件地图（13 篇 L2 已写）

| 文件 | 角色 | 迁移判断 |
|---|---|---|
| `audio.go` | 同步 `/audio/speech` + 异步 `/audio/tasks` 轮询、结果下载与音频签名校验 | 保留并重写 |
| `generation_ports.go` | `Dispatch` 实现 `generation.LegacyDispatcher`；`SelectLegacy`/音频绑定/1h deadline/媒体恢复 | 改判修订（端口上移） |
| `image_ark.go` | 方舟图片：`image` 参考数组、像素区间 `[3686400,4624220]` 夹取 | 保留并重写 |
| `image_gemini.go` | Gemini Images：text+inlineData parts、`imageConfig`、候选解析 | 保留并重写 |
| `image_grok.go` | Grok 图片：仅 `aspect_ratio`（禁 `size`）、1 张参考图走 edits、比例吸附 | 保留并重写 |
| `image_openai.go` | 图片旧协议总入口（if 链）+ OpenAI JSON/multipart/蒙版编辑 | 保留并重写 |
| `image_result.go` | `b64_json/url`→引用；恢复优先；1..32 张；远程字节预算；结果形状 | 保留并重写 |
| `jimeng.go` | 即梦 CV 异步：AK/SK 签名、提交/轮询、`image_urls`+`binary_data_base64` | 保留并重写 |
| `request_values.go` | `withSystemPrompt`、`mediaBytes`（仅 data URL）、multipart part/安全文件名 | 收敛合并 |
| `runtime.go` | 18 个注入函数字段的 `Runtime` 依赖袋 | 明确退役（仅作反例） |
| `staged_image.go` | `StagedImageReader`：下载→task 暂存→打开读取→删临时文件 | 改判修订（职责上移） |
| `video_options.go` | 图片能力开关/尺寸档位、Seedance 尺寸/时长/比例/分辨率默认、`ParseFloat` | 收敛合并（拆回各轴） |
| `video_reference.go` | Seedance `/videos` 参考素材 URL 选择（data URL 优先/公网 URL 回落） | 收敛合并 |

## 2. 连接与边界（给 02 连接图）

- 入边：`bootstrap/generation_runtime.go:257-286` 装配 `Dispatch` 并注入 `RunImage/RunVideo/RunAudio/RunText`；`bootstrap/generation_legacy_media.go:12-28` 装配 `Runtime`；`generation/engine.go:135-151` 调 `ShouldUseLegacyMode/RunLegacyMode`；`task/application/generation_ports.go:137-139` 直接用 `legacymedia.RecoverProtocolMedia`；`task/application/worker_polling.go:78-84` 用 `IsVolcengineJiMengProtocol` 判图片任务可续查；`transport/video.go:159,261-263,419` 与 `transport/video_request.go:72-73,103,114` 反向复用 `video_options.go`/`video_reference.go`。
- 出边：`generation`（全部 13 文件）、`generation/polling`、`protocol`、`logicalmodel`（`DecodeStateJSON`）、`model`（InterfaceType 常量）、`kernel`、`assets`（`MediaIngestor`）、`task/application` 的窄接口（`StagedImageMedia`）、`outbound`（默认头/签名辅助）、外部 `volc-sdk-golang/base`。
- 所有权事实：媒体暂存/检查点/清理归 `task/application`（`MediaRuntime`）；下载安全/入库归 `assets.MediaIngestor`；凭据来自 `generation.Config`（`bootstrap` 装配）。`legacymedia` 只是借用者，绿地不应把这三样留在 provider。

## 3. 关键业务不变量（含坐标，供 L1 摘录）

1. **声明式优先、旧手写回退**：音频入口先看 `DeclarativeProtocolAdapterForContext`（`audio.go:20-22`）；图片总入口先校验 OpenAI 输入再走声明式短路，再按 InterfaceType 分派（`image_openai.go:16-36`）。
2. **音频默认与校验**：`format=mp3`、`voice=alloy`、`speed=1`；`AudioSpeed` 解析失败或 0 回退 1（`audio.go:26-39`、`video_options.go:153-159`）；结果必须通过“空→类型拒 json/text/image/video→MIME 声明/探测/格式回退→签名匹配”（`audio.go:169-215`）；格式→MIME 白名单 `wav/opus/aac/flac/pcm/mp3`（`:217-234`）。
3. **异步音频**：`ResumedProviderRequestID` 非空跳过创建（`audio.go:54-73`）；轮询间隔 `2500ms`、默认 deadline `1h`（`:74-93`、`generation_ports.go:93-99`）；失败状态 `failed|cancelled|canceled|expired|error` 即失败；结果依次取 `data:`（受 `GeneratedFileLimit`）、公网 URL（`GetExternalBinary`）、`/audio/tasks/{id}/content`（`audio.go:118-162`）。
4. **Ark 像素硬区间**：`[3686400, 4624220]`，区间外按 `sqrt(target/pixels)` 缩放、`/2` 取整再 `*2` 保持偶数，并 ±2 像素循环拉回区间（`image_ark.go:13-16,66-104`）；固定 `n=1, response_format=b64_json, watermark=false`；参考图 1 张标量/多张数组（`:33-63`）；不支持蒙版（`:19-21`）。
5. **Grok 参数映射**：只发 `aspect_ratio`+`resolution`，**禁发 `size`**（`image_grok.go:30-38`；测试 `legacy_provider_test.go:1559-1562`）；比例白名单 11 项，像素比按宽区间吸附（`768x1152→2:3`、`540x1080→1:2` 等，`image_grok.go:98-137`）；分辨率 `4k|high→2k` 夹取（`:53-66`）；>1 张参考图拒绝、1 张走 `/images/edits`（`:39-50`）。
6. **Gemini 只收 text+图**：拒绝蒙版/参考视频/参考音频；parts 先文本后内联图，`responseModalities=["TEXT","IMAGE"]`；`Size` 恰含一个冒号才作 `aspectRatio`；`low|1k→1K`、`medium|2k→2K`、`high|4k→4K`；返回 `inlineData`（缺省 `image/png`）或 `fileData.fileUri`，MIME 非 `image/*` 报错（`image_gemini.go:18-127`）。
7. **OpenAI 蒙版强校验**：`Mask != nil` 时非 OpenAI 接口报“未声明 OpenAI Images 编辑协议…拒绝可能忽略蒙版的整图重绘”，且必须有参考图（`image_openai.go:37-46,60-63`）；无参考/无蒙版 POST JSON `/images/generations`，有参考或蒙版走 multipart `/images/edits`（`:47-52,82-149`）；可选字段受能力 profile 控制（`output_format=png`、`background=transparent`、`quality`、`size` 档位，`video_options.go:9-62`）。
8. **即梦签名异步**：`Action=CVSync2AsyncSubmitTask/CVSync2AsyncGetResult`、`Version=2022-08-31`、Region `cn-north-1`、Service `cv`、成功码 `code==10000`（`jimeng.go:21-25,128-170`）；参考图 ≤14 张（base64 数组）；尺寸面积 `[1024², 4096²]` 否则不传宽高（`:57-70,194-209`）； `not_found|expired` 即失效失败；轮询 `3s`、默认 1h（`:76-96`）；结果 `image_urls` + `binary_data_base64` 双源（`:172-192`）；task 侧据此支持断点续查（`worker_polling.go:78-84`）。
9. **旧模式选择与角色绑定**：`SelectLegacy` 只挑 `image+OpenAI` 或 `text+(AgentRequests｜batchable)`；batchable 注入 `ecommercePlanningBatchable`（`generation_ports.go:61-78`、`generation_runtime.go:257-261`）；`ValidateAudioBinding` 有 `resolvedCharacterVersions` 非空时要求 `resolvedCharacterVoiceKey == AudioVoice`（`generation_ports.go:80-91`）。
10. **图片结果**：引用数 `1..32`；先 `RecoverProtocolMedia`（存在 URL 时）命中则不下载；远程下载共享 `MaxResponseBytes` 预算、内嵌 data URL 不占预算；内嵌必须 `image/*` 非空（`image_result.go:32-61`）。
11. **Seedance 选项**：`-1` 时长哨兵、非法/≤0→5 秒；比例白名单→否则 `adaptive`，旧 `/videos` 的 `adaptive→16:9`；分辨率白名单 `480/720/1080/2160`、`4k→2160`、`low→480`、其余 `720`、模型含 `fast` 时 1080/2160 夹到 `720p`；竖屏尺寸→`720x1280`（`video_options.go:74-151`）。
12. **暂存安全边界**：`StagedImageReader` 经 `MediaIngestor.ReadImage` 校验 URL≤16384、`ValidateOutboundURLForAPI`、`limit`、非 `text/*` 且 `image/*`（`staged_image.go:28-57`、`assets/provider_media_ingest.go:44-78`）；task 侧暂存预算 `512MB`、TTL `24h`/被引用保留 `7d`、进程内锁（`task/application/media_storage.go:28-95`）。

## 4. 反例（旧架构病灶，逐条给 L1 用）

1. **import 方向倒挂（核心）**：`provider` 反过来实现 `generation.LegacyDispatcher`、调 `logicalmodel.DecodeStateJSON`、import `model`/`protocol`/`task` 状态；`generation_ports.go`、`image_result.go` 的 `RecoverProtocolMedia` 把“恢复/检查点”概念带进协议层（`generation_ports.go:1-14,101-125`、`image_result.go:32-38`）。
2. **18 字段依赖袋**：`Runtime` 公开可变、无构造/校验，漏配在 `audio.go:43` 等直接 panic；测试另拼一份（`runtime.go:14-33`、`bootstrap/legacy_step16_provider_legacy_test.go:67-80`）。
3. **旧 `Mode`/字符串路由**：`RunImageTask` if 链以 `InterfaceType` 字符串分派且末尾隐式回落 OpenAI（`image_openai.go:16-36`）；`SelectLegacy` 用 `Mode=="image"`+OpenAI 判旧模式，`ecommercePlanningBatchable` 注入的电商资格按圣经 `ecommerce` 退役必须删（`generation_ports.go:63-78`、`bootstrap/generation_runtime.go:258-261`）。
4. **fail-open 能力默认**：图片能力 helper 对 nil profile 返回“支持”（`video_options.go:9-15`）；`generation.ImageParameterSupported(nil,...)` 也返回 true（`generation/types.go:359-367`）；与圣经 §1.4“缺失 capability profile 必须显式报错、禁止 fail-open”冲突，标 🛠️。
5. **重复/死代码**：`ImageDimensionGCD`、`IsAutomaticVideoResolution` 在 legacymedia 无调用方；`generation/capability_match.go:277`、`capability_screen_apply.go:17`、`drama/settings.go:331` 各有副本；`video_options.go` 同时被 `transport` 跨子包依赖，导致旧包无法删除。
6. **厂商特例硬编码**：`api.ddcat.pronhubcn.com` 宽高>4096 拒绝（`image_openai.go:75-78`）、`watermark=false`（`image_ark.go:39`）、`fast` 模型名子串夹 720p（`video_options.go:147`）——真实踩坑知识应上移为能力/渠道声明，而非留在 provider 内核。
7. **输入策略不一致**：OpenAI 表单/Gemini/即梦只收 `data:` 参考图（`request_values.go:19-25`、`provider/request.go:99-116`），Ark/Grok 收公网 URL；`SeedanceVideosMediaURL` 任何 `data:` MIME 都放行且大小写敏感（`video_reference.go:12-21`、`video_reference_test.go:16-22`）；`IsPublicMediaURL` 名不副实只判 scheme（`provider/media.go:12-16`）。
8. **结果内联与恢复耦合**：`images` 以 base64 dataUrl 内联进 `map[string]interface{}` 结果（`image_result.go:42-61`）；`b64_json` 固定假定 PNG；数据 URL 不占 `MaxResponseBytes`；应改成资产引用（`assets` 所有）+ 结果 DTO。
9. **暂存读者删文件 / 多实例**：`StagedImageReader` 在 provider 里 `os.Open/os.Remove`、依赖 task 本地 `dataDir/media-staging` 与进程内 `sync.Mutex`、`512MB` 本机预算（`staged_image.go:32-56`、`task/application/media_storage.go:28-95`、`media_recovery.go:405-410`）：跨实例读不到、预算超卖、并发读者重复删除、重试要重下。绿地应归 assets/task 的共享存储 + 租约/TTL。
10. **签名/HTTP 在协议层**：即梦自己构造 `*http.Request`、强置 BaseURL `Path="/"`、用 `APIKey/SecretKey` 调 volc SDK 签名并绕过 `transport.Fetch` 的响应限额/错误分类（`jimeng.go:128-156`）；与 §1.3“适配器经中性 Fetch 执行 RequestSpec”冲突（🛠️）。
11. **轮询没有统一状态机**：audio/jimeng 各自 `for time.Now().Before(deadline)`，无 `MaxNotFoundMisses/MaxMalformedResponses` 计数，单次 poll 错误直接返回；即梦只认 `done/not_found/expired`，`failed` 会等到 1h 超时（`jimeng.go:81-96`）；音频 `status==""` 且有 URL 即判成功（`audio.go:112-116`）；没有取消上游调用（仅 `SleepContext`/ctx），也没有 `submission_unknown` 语义（那些在 `RouteAttempt/task` 层）。
12. **解析过宽/静默**：Gemini 用 `_, _ =` 忽略类型断言，空 candidates 只剩“图片数量无效”（`image_gemini.go:96-127`）；Grok/Seedance 未知枚举静默变 `adaptive/720p/空`（`image_grok.go:53-66`、`video_options.go:112-151`）；`writeField` 吞写错误（`request_values.go:26`）；`ValidateAudioBinding` 只认 `[]interface{}` 一种 metadata 形态（`generation_ports.go:83-89`）。

## 5. 绿地落点（按新轴）

- **`capability/provider/{image,video,audio}`**：每个内置协议一个 `protocol.Adapter`（`BuildCreate/ParseCreate/BuildPoll/ParseCancel` + 可选 `ResultAdapter`），由 `protocol.Registry` 显式 `Resolve(id)`；不再有 `RunImageTask` if 链/`Mode`/`LegacyDispatcher`。`transport` 持有 multipart、JSON、`Fetch`（响应上限 `64MB`、超时 `5m`、错误截断 `64KB`、敏感头剥离）；适配器只产出 `RequestSpec`/自身 DTO，**不 import `generation/logicalmodel/model/task/assets`**，无凭据日志。
- **`capability/generation`**：`GEN-01..03` 参考角色（`ReferenceInput{Kind,Role}`、`ParseTaskReferences`、`NormalizeReferenceRole`、`ReferenceGroupKey`）在输入冻结/操作推导层先做；能力匹配 `2.5%` 像素容差、缺失 profile fail-closed；`polling/` 统一 30s/1h、not-found/malformed/download-tries 各 3、非视频 `2500ms`/not-found 1、断点恢复 `ProviderRequestID!=""` 跳过创建；`submission/` 冻结。旧 `RecoverProtocolMedia`/`FinishImageResult` 的“先检查点后物化”应由 generation 结果端口 + task 检查点实现。
- **`capability/task`**：任务检查点/租约/`FenceClaimed` 失败中止/取消核对（最多 41 次、5s ticker）/媒体恢复 `[15s,1m,3m,10m]`/已退款不自动二次扣费；旧 `StagedImageReader` 的“读后删除”不再由 provider 承担。
- **`capability/assets`**：远程媒体下载统一 SSRF（`ValidateOutboundURLForAPI`）、大小上限、MIME/内容校验、暂存/对象存储、TTL 清理；媒体资源引用进 `TaskSnapshot.Resources`，不再把 base64 写进任务结果 JSON。
- **`capability/channeladmin`**：厂商能力声明（Ark 像素区间、Grok 比例枚举与 2k 上限、Seedance 分辨率/时长白名单、ddcat 4096 特例、图片来源是否允许公网 URL）落能力 profile/view；`jimeng` 的 AK/SK 必填契约已有测试（`legacy_protocol_secret_key_test.go:74-86`）。
- **必须退役**：`Dispatch/SelectLegacy`、`Runtime`、`LegacyDispatcher`、旧 `RunImageTask` 总入口、`ecommercePlanningBatchable` 资格、`SelectLegacy` 的旧模式判定；`audio.go`/`jimeng.go`/各 image 适配器的**能力**保留并重写为内置 adapter，不是删掉能力。

## 6. GEN-01..03 与参考角色（专项）

- 本包 13 个文件**没有** `first_frame`/`last_frame`/`role` 字段或判断：全部沿用 `generation.Input` 的平铺 `ReferenceImages/ReferenceVideos/ReferenceAudios`。Ark 把多张 `ReferenceImages` 混合成 `image` 数组（`image_ark.go:47-63`），Gemini 按数组顺序拼 parts（`image_gemini.go:25-35`），Grok 只允许 1 张（`image_grok.go:42-44`），即梦最多 14 张（`jimeng.go:57-70`）；`SeedanceVideosMediaURL` 只按“URL 能否用”选择，不分首尾帧/reference（`video_reference.go:12-22`）。
- 结论：旧首尾帧错当 `reference_to_video` 的推导**不在 legacymedia**（在旧 generation/task 的输入推导侧，需由 generation/transport 文档核对）；但本包无法纠正错误角色：只要上层把首帧塞进 `ReferenceImages`，Ark/Gemini 就会当参考图送。绿地必须让 `generation` 先产出带 `Role` 的 `ReferenceInput`（GEN-01..03），provider 适配器按角色决定请求位置，拒绝非法角色组合（如不支持首尾帧的协议收到 `first_frame` 应显式失败）。

## 7. ❓ 待确认 / 冲突（编码前核对）

1. **轮询节奏**：audio `2500ms`、jimeng `3s` 是否对齐圣经“非视频声明式 `2500ms`”还是各自保留？须明确旧手写协议的节奏是否进 `polling` 配置；`not_found/malformed` 计数是否统一（旧循环没有）。
2. **失败状态映射**：即梦 `failed` 等状态目前等到超时；音频 `status==""`+URL 判成功；绿地是否全部改 fail-closed 并映射统一错误码？（推断：应改）
3. **参考素材形态**：新 `provider` 是否允许公网 URL 参考图（Ark/Grok 旧行为）还是统一 data/资产引用？`mediaBytes` 只收 data URL 与 `OpenAIImageInputURL` 收 URL 的差异要由 `generation` 输入契约收口。
4. **能力缺失/未知枚举**：旧 nil profile 默认“支持”与旧比例/分辨率静默降级，均与圣经 §1.4 fail-closed 冲突（🛠️）；需确认新能力 profile 的必填字段与迁移兜底。
5. **像素/比例规则归属**：Ark 像素区间夹取、Grok 像素比吸附与圣经“2.5% 分辨率/像素漂移容差”的关系（是能力声明约束还是请求归一）需 generation 能力规格拍口径。
6. **`api.ddcat.pronhubcn.com` 4096 特例**：保留为渠道配置/能力声明还是随旧中转退役？属第三方中转知识。
7. **暂存多实例**：本地 `dataDir/media-staging` + 进程内 `sync.Mutex` + 读后删除在绿地必须被共享存储/租约/TTL 取代；`512MB` 预算、`24h/7d` TTL 是否沿用需 task/assets 确认。
8. **即梦签名/BaseURL**：签名端口放 `transport` 还是各 adapter？旧实现覆盖 BaseURL `Path="/"`（`:137`）是否会破坏配置了路径的中转，需确认 endpoint 契约。
9. **`IsAutomaticVideoResolution`/`ImageDimensionGCD`**：确认无外部调用（本仓 grep 仅定义）后可删；`drama` 的独立同名语义不同（`drama/settings.go:331`）。
10. **音频/即梦的定位**：它们是旧 `legacy` 模式下的唯一实现，绿地应作为 `audio/`、`image/` 内置适配器重写（不是随 Legacy 模式退役）；但 `Dispatch/RunLegacyMode` 本体退役。
11. **b64_json 假设 PNG / 结果内联**：是否允许新结果只在 `assets` 落引用；旧内联形状是否需兼容迁移期任务结果。
12. **跨文档交叉**：旧首尾帧在 `transport/video*` 或 `generation` 的推导（非本包）；`transport` 反向依赖 `legacymedia`（`video.go`/`video_request.go`）拆分时需与 transport 作者对齐。

## 8. 自检

- 13 篇 L2 路径：`L2/provider/legacymedia/{audio,generation_ports,image_ark,image_gemini,image_grok,image_openai,image_result,jimeng,request_values,runtime,staged_image,video_options,video_reference}.go.md`，均含 6 节。
- 未改动任何既有 provider L2、L1、README/00/01/02/03、源码/快照/圣经；未写 `L1/provider.md`。
- 本笔记仅覆盖 lead 指定的 13 文件；`provider/api`、`provider/transport`、`provider/text` 由各自作者负责，本文只记边。
