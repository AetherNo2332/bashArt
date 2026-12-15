# provider · transport / bailian / videoprocessing 补漏笔记（9 文件）

> 范围：`backend/internal/provider/{transport/client.go,transport/hydration.go,transport/video_request.go,transport/video.go,bailian/discovery.go,videoprocessing/admission.go,videoprocessing/channel_models.go,videoprocessing/ports.go,videoprocessing/settlement.go}`｜基线 pr10@1b8377ae5｜供 `L1/provider.md` 合成。
> L2 九篇：`L2/provider/{transport,bailian,videoprocessing}/<file>.go.md`。圣经依据：PR13 `greenfield/04-slice2-w1bc-spec.md §1.3`（provider 四轴 + transport 中性 Fetch）、`distilled/02-task-generation-models.md:28,31-32,47,58-59,78`；PR13 未点名 `videoprocessing`/`bailian` 模型目录，按源码 + ❓ 处理。

## 一、9 文件业务摘要

- **transport/client.go — 出站 HTTP 唯一边界**。`Client{Effects generation.TransportEffects; Ingestor}`；`HTTPTimeout=5m`、`MaxResponseBytes=64MB`；`Do/DoWithConsumer`：`prepare`（ctx deadline 取小、响应限额、熔断、渠道槽位 `requestTimeout+1m`、cache-management 跳过）→ `ValidateOutboundURLForAPI` → 默认头 → `OutboundHTTPClientWithProxy` → 流式限读 → 非 2xx 包 `HTTPError`（含 `Retry-After`）。`DownloadExternal` 只把 provider 凭据发给 `Ingestor.FetchProvider`，`DownloadBinary` 直取 `/videos/.../content`；`ReadResponseBody` 供流式/有界下载共用。
- **transport/hydration.go — 参考素材水合**。`Hydrate` 按图片/视频/音频三组套 `Config.MediaTransport` 策略；`Mode=="text"` 且 Agent Canonical / `edit=="layer-planning"` 时图片组强制 `ImageOnly`（按 `MaxImages`/`MaxImageBytes` 校验并 `text.CompressImage` 压缩后内联）。`HydrateMedia`：`resource:` → `ResourceForUser` 归属读取、`ready`/MIME/大小校验；`RequireURL || (PreferURL && 对象存储)` 走签名 URL，否则读字节内联；`ExplicitTransport=="url"` 外链必过 SSRF，`ForceBase64` 必须有 `data:`，`RequireURL` 与内嵌 `data:` 冲突拒绝。
- **transport/video_request.go — 视频协议请求体**。Seedance Videos（`SeedanceVideosRequestBody`）与 Agent Plan（`seedanceContent`）载荷；有参考视频/音频时强制至少 1 张主参考图；图片落位三分支（`reference_to_video`→`referenceImageURLs`；有首/尾帧→`imageURLs` 按首、尾、其余排序；否则首图 `imageURL` + 其余 `referenceImageURLs`）；角色由 `image.Role`/metadata node id/`videoEditOperation` 多源推断；音频默认 true、水印默认 false；素材 URL 仅公网/`asset://`/`data:`。
- **transport/video.go — 旧手写视频运行时**。`VideoRuntime{Client,Engine,Policy}` 路由：官方声明式适配器（`Engine.RunProtocolAdapterTaskWithPolicy`）→ 无适配器直接 “插件未安装” fail-closed → Ark Agent Plan → Seedance → OpenAI/Grok；创建/恢复（有 provider id 只查询不重发）→ `polling.Run`/`polling.Download` → `dataUrl` 结果；`newAPIVideoResultURL` 最多下钻 2 层只收公网地址；`createVideo`（Grok JSON / multipart `input_reference[]`）；`postJSON/postForm/getJSON` 在 transport 内直用 `net/http`。
- **bailian/discovery.go — 百炼补充模型目录插件**。`Match` 仅按 host（`dashscope*.aliyuncs.com`、`maas.aliyuncs.com` 及子域）；`AdditionalModels` 返回 22 条静态 `provider.Model`（video/image、APIPath、generation_mode(s)/duration/resolution/deprecated 等 Metadata）按 ID 去重；**无 HTTP、无密钥、无测试**。仅 `ENABLE_PROVIDER_PLUGINS=true|1` 时经 `provider.Register` 全局注册表被 channeladmin 合并；默认 false；调用方实际只取 ID/DisplayName/Capability/EndpointTypes。
- **videoprocessing/admission.go — 视频处理提交准入**。`PrepareRaw→prepareVideoProcessingTask`：无条件删客户端 `metadata.videoProcessing`；仅 `mode==video` 且有 `config.channelId/model` 且所选适配器 `Kind.IsProcessing()` 时处理；要求恰好 1 个 `resource:` 源视频、归属本人、`ready`、video MIME、时长>0 且 ≤`maxSourceSeconds`（默认 180）、分辨率 short∈[360,1080] 且 long≤1920；`seconds=ceil(durationMs/1000)`；fps 策略 `keep_source`（删 fps，按 le30 预扣）/`user_select`（整数且在 FPSOptions，band ≤30/≤60/≤120）；`bitrate` 10–150000 整数 kbps、`bitrate_level`∈{low,medium,high}，其余选项剔除；只留本 providerOptions 命名空间；删 size/音频/水印；可信资源覆盖客户端 duration/width/height；prompt=模型名（+`（vquality）`）。
- **videoprocessing/channel_models.go — 渠道模型查找适配**。`ChannelModelByKey` → `registry.Resolve(Protocol)` → `Metadata().Kind.IsProcessing()`；processing 时用 `logicalmodel.StateChannelWire` 包装 `ChannelModel`（因 `CapabilityConfigJSON` 是 `json:"-"`）再经 `Normalizer func()` 归一、反序列化取 `Video`。store 错→`DeferModelLookupError`；解析不到协议→空结果不报错；归一/反序列化失败→保留 selected 无 Video。
- **videoprocessing/ports.go — 包根端口/入口**。`ModelLookup`/`ResourceReader`/`BillingPort`（`BillingOrder` + `SettleBillingWithAudioDuration`）、`Dependencies{3 接口 + Decrypt func}`、`Service`、`New`（reflect `isNil` 防 typed nil）、`PrepareRaw`（`UseNumber` 保大整数、拒绝尾随 JSON、返回 `{Input,Prompt,Handled}`）、`NormalizeOptionsRaw`、`ValidateSourceSize`。
- **videoprocessing/settlement.go — 视频处理按实测时长结算**。`taskIsVideoProcessing` 解密 InputJSON 读 `metadata.videoProcessing`（任何失败→false）；`VideoProcessingOutputDurationMs` 先取输出资源 `DurationMs`，否则 `usage.outputDurationSeconds*1000` 向上取整，均缺→`(0,true,error)`；`SettleVideoProcessingBilling` 仅对 `Capability=="video" && BillingMode=="per_second"` 订单结算，无订单号不处理，非目标订单交回常规结算，失败 `(true,err)`。

## 二、关键不变量（坐标）

1. 出站硬边界：超时 5m、响应 64MB（按流式 `LimitReader` 执行，不只信 Content-Length）、读块 32KB：`transport/client.go:19-20,59-65,157-183`。
2. 出站前必过 `outbound.ValidateOutboundURLForAPI`；默认头/代理 client 由 `outbound` 统一：`transport/client.go:45-51`；外部素材 URL 同样要过：`transport/hydration.go:159-167`。
3. 凭据作用域：`DownloadExternal` 只把 `ApplyAuth(config)` 头用于 `FetchProvider`，结果外链下载用空 Config：`client.go:198-206`、`video.go:344-346`；测试 `client_test.go:94-122`。
4. 渠道失败判定：仅 `>=500` 或网络错误记失败；客户端取消不算渠道失败；`cache-create/delete` 不记熔断/槽位/渠道结果：`client.go:70-75,123-125,184-192`。
5. 素材归属与状态：`ResourceForUser(userID,id)`/`OpenResource(userID,id)` + `Status=="ready"`：`hydration.go:79-86,106-110,198-222`。
6. 看图必须真实像素：`ImageOnly` 时按模型 `MaxImages`/`MaxImageBytes` 校验并压缩后内联，`PreferURL`+对象存储被 `ErrImageLimitNeedsPixels` 拒绝：`hydration.go:37-49,205-220,247-262`。
7. 读取上限 `min(ResourceUploadMB, MaxBytes)`；ImageOnly 只受 `text.ImageCompressionMaxInput` 硬顶：`hydration.go:185-196`。
8. 外链策略冲突：`url`+mask 拒绝、`url` 强制公网 URL、`base64` 与 `RequireURL` 冲突拒绝、`RequireURL` 禁内嵌 `data:`：`hydration.go:159-183`、`generation/protocol_request.go:85-107`。
9. 视频恢复不重发：`ExecutionProviderRequestID` 非空只查询不 create：`video.go:78-85,180-198,244-284`；create 后下载失败不降级为成功：`video.go:96-112,211-229`。
10. 结果 URL 仅公网地址且下钻 ≤2 层：`video.go:121-145`；Seedance 主参考图约束：`video_request.go:65-68`；首帧/尾帧/其余排序：`:162-200`。
11. 默认值：Grok 6s（`video.go:148-152`）、Seedance 音频 true（`video_request.go:75-78`）、Agent Plan 水印 false（`video.go:269-272`）、keep_source fps 档 le30（`admission.go:155-160`）。
12. 准入边界：`metadata.videoProcessing` 先清后由服务端重写（`admission.go:15-18,116`）；恰好 1 个源视频、拒参考图/音频（`admission.go:48-58`）；180s 上限（`generation/capability_rules.go:108-114`）；分辨率 short 360–1080/long≤1920（`admission.go:144-153`）；`seconds=ceil(ms/1000)`（`:96`）；bitrate 10–150000（`:196`）；选项白名单（`:183-189`）；可信资源覆盖客户端声明（`:131-132`）。
13. 结算：仅 `video+per_second`；输出资源时长优先，`outputDurationSeconds` 向上取整毫秒；缺时长 `handled=true+error` 不结算：`settlement.go:35-78`、`runtime_test.go:90-103`；终态调用 `task/runtime/terminal.go:279-285`。
14. 原始输入保真：`UseNumber` 保留 >2^53 整数、拒绝尾随 JSON：`ports.go:91-105`、`runtime_test.go:40-52`。

## 三、反例（旧架构病灶，逐条有据）

1. **transport 不是传输层**：`client.go` 依赖 `generation.TransportEffects`（5 方法把限额/熔断/槽位/调用观察塞进来）、`assets.MediaIngestor`、`storage`、`provider`；`hydration.go` 是素材策略编排（import `assets`/`generation`/`provider/text`/`model`）；`video.go` 是“视频执行宿主”（import `net/http`、`mime/multipart`、`generation/polling`、`legacymedia`、`model`、`kernel`）——违反 G4/G5，`transport` 实质是旧 Host 的一部分。
2. **协议翻译散落 transport**：`video_request.go` 是 Seedance/Agent Plan 的请求构造（依赖 `legacymedia` 与 `provider` wire DTO），`video.go` 内联 `grokVideoBody`/multipart；PR13 要求 `protocol.Adapter` 的 `BuildCreate/ParseCreate/BuildPoll/ParsePoll/BuildCancel` 单轴装配（`greenfield/04 §1.3`、`distilled/02:78`）。
3. **多源角色/操作真相**：`image.Role` + `videoStartFrameNodeId/videoEndFrameNodeId` + `videoEditOperation` + 数组位置共同决定首尾帧语义（`video_request.go:142-200`），与 GEN-01 的 `DeriveVideoOperation`/`first_frame|last_frame|reference` 单一来源改判冲突。
4. **错误体未在边界截断/脱敏**：`HTTPError.Body` 与 `RequestObservation.Body` 可带完整响应（最大 64MB）；脱敏/截断发生在 `generation.ErrorDetail`（1500 rune）、`SafeLogError`（500 rune）（`provider/errors.go:97-107`），绿地 64KB 错误截断应前移到 transport。
5. **吞错/软失败叠加**：`recordProviderChannelResult` 忽略 `RecordChannelResult` 错误（`client.go:191`）；`channel_models.go` 的 store 错→延后、Resolve 不中→空、归一失败→selected-only 三层软失败；`settlement.go` 解密/解析失败→false 把应“按实测时长结算”的任务放回常规结算（fail-open 风险）。
6. **provider 夹带业务**：`videoprocessing` 同时做提交准入（task 创建前）、资源归属校验、prompt 生成、预扣输入、渠道模型查询、按秒结算；import `task`（`settlement.go:10`）与 `logicalmodel`（`channel_models.go:7`），是 `02` 中 `provider → task` 反向依赖来源；结算与订单能力/计费模式判定应在 billing。
7. **后置注入/全局状态**：`ChannelModelLookupOptions.Normalizer func()` late-bound（`channel_models.go:28`，`media_runtime.go:10-12` 注释自认装配顺序）；`bailian` 经包级 `globalRegistry` + `sync.Once` + `os.Getenv("ENABLE_PROVIDER_PLUGINS")` 启停（`provider/registry.go:13-55`、`runtime_catalog_plugin.go:15-21,115-118`），违反 G4。
8. **建模取巧**：`channel_models.go:64-72` 手工包 `runtimeState` 绕开 `ChannelModel.CapabilityConfigJSON` 的 `json:"-"`；`admission.go` 以 `map[string]any` 键魔法（`vquality`/`fpsBand`/`providerOptions`）改写输入；`services` 依赖袋含 `Decrypt func` 与 `BillingPort` 两职责。
9. **静态目录不可验证**：`bailian` 22 条手写模型（含未来日期/未证实 ID），无测试、无 schema；`APIPath`/`Metadata` 在校验合并时被调用方丢弃（`runtime_catalog_plugin.go:63-77`），却在默认关闭的开关后才生效。
10. **校验顺序**：`admission.go` 在 `task/creation.go:118` 的 `prepareInput` 按客户端 `channelId/model` 查模型并报资源/时长错误，**早于** `prepareRoute`/授权/计价（`:135`）；与 TSK-01 “`TargetAuthorizer` 先于路由报价”冲突，绿地上移后须重排。

## 四、绿地落点（若重写）

- **`capability/provider/transport`（保留并重写）**：只保留 `client.go` 的可复用内核——`RequestSpec` → 经 `foundation/outbound` 中性 `Fetch` 执行；超时 5m、响应上限 64MB（流式）、错误截断 64KB、安全头剥离/敏感词脱敏、`Retry-After`、`ConnectionError`、取消不计渠道失败；**去掉** `generation.TransportEffects`/`ExecutionFromContext`/`assets.MediaIngestor`/`storage`/`polling`/`legacymedia`/`net/http`。渠道槽位/熔断/调用日志归 generation/channeladmin/calllog 各自拥有、`assembly` 注入；`DownloadExternal/Binary` 收敛为适配器输出 `RequestSpec`/`Fetch`。
- **`capability/provider/{video,image,audio}` + `capability/protocol`（收敛合并）**：`video_request.go` 的 Seedance/Agent Plan/Grok 载荷、`video.go` 的状态集合/结果 URL 下钻/默认值迁为适配器的 `BuildCreate/BuildPoll/ParsePoll`；轮询状态机、重试、下载归 `capability/generation/polling`；`VideoRuntime` 这个“视频宿主”不再存在。`hydration.go` 的素材准备归 `capability/generation` 的提交/媒体准备子包，经 `assets/api` 窄端口读资源，transport 只收已解析的内联字节/URL。
- **`capability/channeladmin` + manifest（收敛合并）**：`bailian` 静态补充目录改为声明式 manifest（带 schema 校验与来源/可信度），作为拉取 `/models` 后的可选 enrichment；不设包级 `provider.Register`/`sync.Once`/`os.Getenv`；`Match` 复用统一安全 URL 解析结果。
- **`capability/generation` + `capability/billing`（拆归，`videoprocessing` 不迁入 provider）**：纯规则（源视频约束、180s、分辨率、`ceil(ms/1000)`、fps 档、bitrate 白名单、选项过滤）→ generation 提交前校验 `internal/`（表驱动测试）；编排走 `channeladmin/api`（已归一的模型能力 + `Kind`）、`protocol` 只读 registry、`assets/api`，放在授权之后；按实测输出时长结算 → billing 用例，由 task 终态经 `billing/api` 窄端口调用；识别处理任务用持久化字段/操作类型，不在终态重解密输入；`provider` 只保留适配器 `Metadata.Kind.IsProcessing()` 能力声明。
- **验收/回归**：`client` 的超限（Content-Length 与流式）、500 vs 4xx、取消不记失败、ctx deadline、非法 URL、下载凭据域、错误体截断；`hydration` 越权、非 ready、超限压缩、url SSRF、base64/RequireURL 冲突；`video` 恢复不重发、官方接口缺适配器 fail-closed、下载失败不降级、非公网结果 URL 回退；`admission` 标记清除、源视频 0/2 条、时长 179/180/181s、分辨率边界、fps/bitrate 边界与白名单；`settlement` 资源时长优先、usage 向上取整、缺时长不结算、非 per_second 订单交回常规；`bailian` 域名矩阵与 manifest schema。

## 五、❓（编码前必须核对）

1. **`videoprocessing` 在 PR13 无落点**：`greenfield/`、`distilled/` 全文无“视频处理/videoprocessing/MediaKit”命中；`02-domain-connection-map.md:72` 只笼统写“旧 legacymedia、videoprocessing 的媒体/视频能力在新 provider/{image,video,audio} 按能力轴拆”。准入/结算归 generation+billing 还是 W1 暂缓，需主控/圣经裁决确认，不可默默当已覆盖。
2. **处理类任务是否保留自由 prompt**：`admission.go:134-141` 用模型 `Name`（+vquality）替换用户 prompt；模型 `Name` 为空回落“视频处理”。产品语义需确认。
3. **`bailian` 目录可用性**：22 条静态模型（`happyhorse-1.1-*`、`wan2.7-*-2026-*` 等）无测试、无探测；`APIPath`/`Metadata` 被 caller 丢弃；`ENABLE_PROVIDER_PLUGINS` 默认 false 时整能力不可见。绿地是否保留、保留哪些条目、是否只做 manifest，需核对真实上游。
4. **unknown protocol 静默非处理**：`channel_models.go:55-58` `Resolve` 未命中返回空 `selected`，导致视频处理任务可能被当普通生成；需确认 channel admission 会不会兜底报错。
5. **`settlement` fail-open**：`taskIsVideoProcessing` 解密/解析失败返回 false → 常规结算；是否有不经 `PrepareVideoProcessing` 的创建/恢复路径可绕过 `videoProcessing` 标记（admission 只在 task `prepareInput` 清除）。
6. **`NormalizeOptionsRaw`/`ValidateSourceSize` 的调用面**：当前仅 bootstrap 测试/别名引用（`bootstrap/legacy_step15_media_aliases_test.go:136,156`、`legacy_step15_runtime_test.go:204`）；绿地是否仍需导出需确认。
7. **渠道模型能力归一的 owner**：`ChannelModel.CapabilityConfigJSON json:"-"` + `logicalmodel.StateChannelWire` 的现状下，channeladmin/api 应返回什么形状的归一能力、`protocol.Registry` 是值注入还是 port，需与 channeladmin/protocol 两域文档对齐。
8. **`video.go` 的路由边界与测试**：`RunWithPolicy` 仅测试调用；`VideoRuntime` 在 bootstrap `generation_runtime.go:106,186` 的 video 执行路径如何与声明式插件共存（哪些接口仍走旧手写分支）需对照 protocol 域与真实渠道清单确认。
