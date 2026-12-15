# L1 · provider（绿地 `capability/provider`：`text` / `image` / `video` / `audio` / `transport`）

> 映射：`backend/internal/provider/**`（pr10@1b8377ae5）｜76 个非测试 Go 文件（`_inventory/source-files.tsv` 9,398 非空行；PR13 `distilled/02` 含空行 10,080 LOC）｜旧形态：顶层 12 + `text/` 35（含 `geminicache/` 7）+ `transport/` 11 + `legacymedia/` 13 + `bailian/` 1 + `videoprocessing/` 4｜圣经：PR13 `greenfield/04-slice2-w1bc-spec.md` §1.3/§1.4、`greenfield/05-gen2-impact-and-legacy-distillation.md:28`、`distilled/02-task-generation-models.md:29-30,77-79`、`design/gen2/domain-package-discipline-2026-12-14.md` §6.2

## 0. 结论卡

- **它是什么**：旧 `provider` 是“生成执行侧的混合体”——厂商协议翻译（文本三线 + 图片/视频/音频旧执行器）+ 出站 HTTP 边界，再外加一批本不属于它的能力：文本回放与增量持久化、思考档位/预设、Gemini 显式 Prompt Cache 资源管理、视频处理准入与按秒结算、媒体水合/暂存/画风/目录插件。绿地里只有“**协议适配器 + 中性 transport**”留在 `capability/provider`。
- **它不是什么**：不是生成引擎（轮询/重试/超时状态机归 `capability/generation/polling`），不是任务控制面（回放、取消裁定、恢复、终态归 `capability/task`），不是计费（按实测时长结算归 `capability/billing`），不是目录/渠道/能力配置（`capability/channeladmin`），不是媒体库/对象存储（`capability/assets`），也不是提示词编译/画风注入/调用日志落库。旧 76 文件里真正长在 provider 的只是少数内核（§6、§7）。
- **最关键的 5 条不变量**：
  1. **文本三协议是唯一轴**：`chat-completion` / `openai-response` / `claude-api` 由 `protocol.Registry` 显式解析；未知协议/未知 wire 显式报错，不猜、不回退。旧 `text/task.go` 的 `default → RunLegacyTextTask` 与 `404/405/501 → Chat` 回退链已被 PR13 判退役（`greenfield/04:70`、`distilled/02:78`）。
  2. **出站硬边界**：超时 `5m`、响应上限 `64MB`（流式限读）、错误截断 `64KB`、发送前 URL 安全校验、凭据只发往受信目标；仅 `>=500`/网络错误算渠道失败，客户端取消不算，缓存管理请求不计熔断/槽位（`transport/client.go`）。
  3. **断点恢复不重发**：`ProviderRequestID != ""` 时跳过 create 只轮询；异步音频、Seedance 视频、即梦都遵守；create 成功但下载失败不得降级为成功（`legacymedia/audio.go:54-72`、`transport/video.go:78-85,96-112`、`jimeng.go:98-114`）。
  4. **协议语义精度不能丢**：SSE 帧/`[DONE]`/200 内业务错误、工具调用与思考块同协议回传、usage 三协议投影与 `input-cacheRead`、图片发送副本 `32MiB/1568/256/q80/45/0.97`、回放 `24h/7d/1000` 条（归 task）、图片结果 `1..32` 张。
  5. **媒体/处理边界**：素材必须归属本人且 `ready`；Seedance 有参考视频/音频时至少 1 张主参考图；视频处理 `180s`、`short∈[360,1080]`/`long≤1920`、`bitrate 10–150000`，且只对 `video+per_second` 订单按实测输出时长结算（归 generation/billing）。Gemini cache 若保留：按 user×凭据×渠道×模型×baseURL×apiFormat×headers×稳定前缀哈希，TTL `3600s`、余量 `30s`、门槛 `2048/4096`、404 恰好自愈 1 次。
- **最危险的旧病**（详见 §6）：① `provider → generation` **59 条** import（+ `logicalmodel` 2、`task` 2）的反向依赖；② 隐式兜底/兼容重试分散在 6 处（`task.go`、`agent.go`、`agent_payload.go`、`stream.go`、`wire_context.go`、`wire.go`）；③ `transport` 实为旧 Host（`TransportEffects` 5 方法 + `assets`/`storage`/`polling`/`legacymedia`）；④ 全局注册表 + 晚绑定（`provider/registry.go`、`bailian` 的 `sync.Once`+`os.Getenv`、`Normalizer func()`、`Host` 13 个函数字段、`legacymedia.Runtime` 18 个字段）；⑤ `videoprocessing` 夹带准入/预扣/结算；⑥ `geminicache` 把有 DB 行/分布式锁/远端资源的资源管理器塞进 `text`；⑦ fail-open 与未截断的错误体。
- **第一优先落地切片**：`capability/protocol/api` 的 `Adapter`/`Registry` 冻结 → `capability/provider/transport` 的 `RequestSpec → Fetch`（`5m/64MB/64KB`，`internal/` 不碰 `net/http`）→ `capability/provider/text` 三协议纯 Build/Parse + 流式 typed delta；随后 `image`（OpenAI/Gemini/Ark/Grok/JiMeng）→ `video`/`audio`；`geminicache`、`videoprocessing`、`bailian` 明确标 ❓/延后（§7.4）。

## 1. 业务域与边界（Purpose & boundary）

**为谁解决什么问题**：`generation` 执行一次已冻结的上游生成请求时，需要“把平台请求变成某厂商可发的 HTTP 形状、再把响应解析成平台 `Result`/错误”；`task` 的 worker 与媒体恢复经 `generation` 的端口间接触发它。旧入口不是 HTTP 路由，而是：`text.Dispatch`/`text.Runner`（`bootstrap/generation_dispatch.go:29`）、`legacymedia.Dispatch`/`Run*ImageTask`、`transport.VideoRuntime.RunWithPolicy`、`videoprocessing.Service.PrepareRaw`/`SettleVideoProcessingBilling`、`geminicache.Runtime.Prepare`/`Execute`、`text.LoadReplay`（task 调用）。绿地入口收缩为 `protocol.Adapter` 的六个方法 + 可选 facet（`requestAware`/`AgentAdapter`/`ResultAdapter`/`MediaUploadAdapter`），由 `generation` 经 `protocol.Registry` 调用。

**边界（绿地口径）**：

- `provider/{text,image,video,audio}`：只做**协议构造/解析**（BuildCreate/ParseCreate/BuildPoll/ParsePoll/BuildCancel + 可选 `RequestAwareCreateParser`/`AgentAdapter`/`ResultAdapter`/`MediaUploadAdapter` facet），输入输出是 `protocol` 的 `RequestSpec`/`Result` 与各厂商内部 DTO；不持有 DB、凭据、轮询租约、计费、媒体下载、任务状态。
- `provider/transport`：只执行“`RequestSpec` → 经中性 `Fetch` 端口发一次 HTTP → 限读 64MB/超时 5m/错误体 ≤64KB 并脱敏 → 返回响应或 typed 错误”。**不**读 `assets`、不写 `api_call_logs`、不做渠道槽位/熔断/画风/能力匹配/水合/视频路由。
- **明确不属 provider**：轮询状态机（30s/1h/3 miss 等）、`ProviderRequestID` 恢复判定、取消对账与退款裁定、结果下载与暂存、`api_call_logs` 归属、Prompt 模板/画风编译、渠道模型/价格档、视频处理准入与时长结算、文本回放存储。这些分别归 `generation`、`task`、`billing`、`channeladmin`、`assets`。

**旧目录分工**（与绿地四轴不是一一对应）：

| 旧目录 | 文件数 | 实际职责 | 绿地映射 |
|---|---:|---|---|
| 顶层 | 12 | 跨轴小工具：取消映射、错误别名、能力归一、模型目录插件端口/全局注册表、媒体/URL/大小工具、Seedance/Grok/Gemini 请求 DTO、`/api/ai/custom` 代理、视觉输入规则 | 拆到 `provider/transport`、`provider/{image,video}`、`generation`、`task`、`channeladmin`、`agent`；`registry.go`/`proxy.go` 退役/延后 |
| `text/` | 28 | 文本三协议构造/解析 + Agent canonical 展开 + 思考/usage/strict 规则 + SSE 解析 + 旧执行宿主/端口 + 回放/增量批处理 | 协议部分→`provider/text`；思考预设→`channeladmin`；SSE 解析/协议元数据→`protocol`；回放/批处理/分派→`task`；`Host`/`runner` 删除 |
| `text/geminicache/` | 7 | Gemini 官方显式 Prompt Cache 资源管理 + 执行装饰器（DB 行、远端资源、锁、404 自愈） | W1 待定 ❓；若做→`provider/text/internal/geminicache` + 注入 `Store`/`Lease`/`Fetch`，否则整体延后 |
| `transport/` | 11 | 出站客户端 + 配置解析、素材水合、能力校验、画风注入、调用日志、JSON 解码、旧视频宿主/请求体 | 只有 `client.go`/`json_response.go` 的内核→`provider/transport`；其余→`generation/submission`、`assets`、`calllog`；`video*`→`provider/video`+`generation/polling` |
| `legacymedia/` | 13 | 旧图片执行器（OpenAI/Gemini/Ark/Grok/即梦）+ 音频同步/异步执行器 + 图片结果解析 + 共享请求小工具 + 旧 `Runtime` 依赖袋 + 媒体暂存桥 + 视频选项/引用纯函数 | 图片/音频→`provider/{image,audio}`；结果解析→`image/internal`；选项/引用→各轴 `internal`；暂存→`assets`+`task`；`Runtime`/`generation_ports` 删除/上移 |
| `bailian/` | 1 | 百炼静态补充模型目录（22 条） | `channeladmin` 目录 enrichment 或 provider manifest；W1 延后 ❓ |
| `videoprocessing/` | 4 | 视频处理提交准入/输入改写、渠道模型查找、按实测时长结算、包根端口 | 准入→`generation/submission`；结算→`billing`；模型查找→`channeladmin`；`provider` 只留 `Metadata.Kind.IsProcessing`；W1 待定 ❓ |

> 旧 `provider/{text,image,video,audio}` 四轴目录**不存在**：用户表里的新仓形态。旧包实际是 `text/`、`transport/`、`legacymedia/`、`bailian/`、`videoprocessing/`、`text/geminicache/`；不能按新四轴目录去旧仓找同名文件（00 §4.2）。

## 2. 业务对象、术语与不变量（Domain model）

### 2.1 核心对象与术语

- **`protocol.Adapter`**（定义在 `capability/protocol`，provider 实现）：`Metadata`/`BuildCreate`/`ParseCreate`/`BuildPoll`/`ParsePoll`/`BuildCancel` + 可选 `RequestAwareCreateParser`/`AgentAdapter`/`ResultAdapter`/`MediaUploadAdapter`。provider 不持有注册表；`Registry` 由 `protocol` 实例化并只读消费（PR13 04 §1.3）。
- **`RequestSpec` / `Result`**：请求侧 method/path/headers/query/body/files/auth；结果侧 images/videos/audios/text/reasoning/usage。旧 provider 直接用 `generation.Input`/`generation.Config`/`generation.Media` 当请求类型（病灶 #2）；绿地用协议自有 DTO。
- **文本三线（wire）**：`chat-completion`、`openai-response`（wire 名 `responses`）、`claude-api`；`AgentAdapter` 另承载 canonical Agent 请求。`TextWire`/`AgentWire` 属 adapter 元数据；旧 `wire_context.go` 的“空接口→Responses”、未知接口→`""` 是隐式兜底。
- **canonical Agent 请求**：消息/`tool_calls`/`tool_choice`/`agent` 配置；`agent.go` 校验 role 仅 system/user/assistant/tool，内容 part 仅 text/image_url/file_url，`tool_choice` 仅 `"auto"`/`"required"`/`{type:"function",name}`；`parallel_tool_calls:true` 恒开；工具提及 `@[tool:type:ID:label:icon]` 可逆编码（`agent.go:15-38,74-149,247-253`）。
- **思考（thinking）**：档位 `off<minimal<low<medium<high<max`，13 个预设，模式/开关/强度/预算/输出上限的交叉校验；写入为**同协议**思考块（`reasoning_wire`），换协议丢弃；Claude 工具循环缺块可检测。旧规则在 `text/wire.go`+`wire_thinking.go`+`wire_validation.go`。
- **文本回放（replay）**：`ReplayDelta`/`ReplaySnapshot`/`ReplayStore`；`replay=true` 请求由前端直连模型流式生成、不进 worker；`Sequence` 为游标（`after`）。旧在 `provider/text/replay.go`，绿地归 `task`。
- **媒体引用与资源**：`Media{ID,URL,DataURL,Type,...}`；`resource:` 资产、签名 URL、`data:` 内联三种形态；`ready` 是唯一可读状态；`ResourceUsesObjectStorage` 把非 `local` 且非空 provider 视为对象存储。看图路径在 `Mode=="text"` 且 Agent Canonical/`edit=="layer-planning"` 时强制 `ImageOnly`（`transport/hydration.go:37-49`）。
- **参考角色（GEN-01..03）**：旧 `legacymedia` 13 文件**没有** `first_frame`/`last_frame`/`role` 字段，只消费平铺 `ReferenceImages/ReferenceVideos/ReferenceAudios`（`provider-legacy-notes.md` §6）；旧首尾帧错判不在本包（在 generation/task 的输入推导侧）。绿地必须由 `generation` 先产出 `ReferenceInput{Kind,Role,ID}`，provider 适配器按角色决定请求位置并拒绝非法角色组合（如不支持首尾帧的协议收到 `first_frame` 应显式失败）。
- **视频处理**：`metadata.videoProcessing` + `Kind.IsProcessing()`；`Handled/Prompt`；预扣字段 `videoSeconds`/`fpsBand`；终态按实测输出时长结算。**不是**普通生成：标记由服务端重写，客户端值不可信（`videoprocessing/admission.go:15-18,116`）。
- **错误族**：`HTTPError`（状态码/`Retry-After`/Body）、`PayloadError`（HTTP 200 内业务失败）、`ConnectionError`（提前断连→核对提示）、`ErrExecutionUnavailable`；审核失败文案/码来自 `task`；`SafeLogError` 只让 HTTPError 输出“上游 HTTP N”其余截 500 rune（`provider/errors.go:97-107`）。
- **取消动作**：`CancellationWait(0)` / `CancellationRefund` / `CancellationSettle`；由上游取消状态映射（`provider/cancellation.go:5-26`）。
- **确定性提交键**：`SubmissionKey(taskID, attemptID)=UUIDv5(NamespaceOID, taskID+":"+attemptID)`，任一空白→`""`；同 attempt 在重试/进程恢复后稳定（`provider/rules.go:11-18`）。

### 2.2 硬阈值与不变量（带证据）

| 主题 | 阈值 / 语义 | 证据（`backend/internal/provider/…`） |
|---|---|---|
| 出站 HTTP | 超时 `5m`；响应 `64MB`（流式 `LimitReader`，读块 32KB）；ctx 更早 deadline 取小；Content-Length 预检 | `transport/client.go:19-20,59-65,157-183` |
| 出站安全 | `outbound.ValidateOutboundURLForAPI` 先于发送；默认头/代理 client 由 `outbound`；外链素材同样校验 | `transport/client.go:45-51`；`transport/hydration.go:159-167` |
| 渠道失败判定 | 仅 `>=500` 或网络错误记渠道失败；客户端取消不算；`cache-create`/`cache-delete` 不记熔断/槽位/渠道结果 | `transport/client.go:70-75,123-125,184-192` |
| 凭据作用域 | `DownloadExternal` 只把 `ApplyAuth(config)` 头用于 `FetchProvider`；结果外链下载用空 Config；同源才带鉴权 | `transport/client.go:198-206`；`transport/video.go:344-346`；`provider/request.go:29-37` |
| 文本三协议 | `chat-completion`→`/chat/completions`、`openai-response`→`/responses`、`claude-api`→`/messages`；Claude `max_tokens` 缺省 4096、不支持视频 | `text/task.go:16-24,85-112`；`text/agent_claude.go:11-75` |
| 回退/重试（旧，退役） | `ShouldFallbackTextToChat` 仅 `HTTPError` 状态 ∈ {404,405,501}；Agent 自动 strict/tool_choice 重试链；502/503/504 不换协议 | `text/request_compatibility.go:10-23`；`text/task_agent.go:103-135` |
| SSE 与 200 内错误 | 帧按 `\r?\n\r?\n`、`event:`+多行 `data:`、`[DONE]`；`event:error`；200 内 `code!=0`/`error.message` 转 `PayloadError`；`FirstRawString` 不 trim | `text/stream.go:18-95,208-220,315-334` |
| 文本流开关与批处理 | 仅 `options.Present && Mode=="text" && taskType` 前缀 `canvas_text`；增量 ≥2048B 立刻刷否则 500ms；Close 刷尾；空串/关闭后忽略 | `text/generation_streaming.go:27-74`；`text/publisher.go:10-11,32-88` |
| 文本回放 | 成功保留 24h、失败/取消 7d；`after` 游标；单次 1000 条；终态仅 succeeded/failed/cancelled；仅 succeeded 取 `FinalText`；`replay=true` 不进 worker | `text/replay.go:16-21,63-140` |
| 思考配置 | 6 档顺序；13 预设；预算 `Budgets[level]` 优先否则 limit×(.1/.2/.4/.6/.8)，地板 1024，须 < maxOutputTokens；Claude `max_tokens` > budget 且优先留 1024；缺省输出上限 16384 | `text/wire.go:84-112,180-339,416-475`；`text/wire_thinking.go:13-133,253-268` |
| usage 投影 | 流式 chat 补 `stream_options.include_usage=true`；400/422 且响应体含字段时去字段重试一次（旧）；非 Claude `input=max(input-cacheRead,0)`；输出上限取三源最小正值、全 0 不限制 | `text/wire_usage.go:12-114,186-211` |
| 图片发送压缩 | 32MiB 硬顶、1568 最长边、256 下限、q80 探针、质量地板 45、步进 0.97、每档 ×3/4；透明优先 PNG 再铺白 JPEG；只改发送副本 | `text/wire_image.go:29-136,144-224` |
| 图片结果 | 1..32 张；远程下载总预算 `MaxResponseBytes`；先恢复后下载；`b64_json` 固定声明 PNG；`image/*` 且非空校验 | `legacymedia/image_result.go:13-61` |
| 图片协议 | Ark 像素区间 `[3686400,4624220]`；即梦 ≤14 张参考图、面积 `[1024²,4096²]`；Grok 仅 1 张可编辑、分辨率封顶 2k；Gemini 仅 text+图、拒蒙版/音视频 | `legacymedia/image_ark.go:13-16,66-104`；`jimeng.go:57-70,194-209`；`image_grok.go:39-66`；`image_gemini.go:18-38` |
| 视频默认/约束 | Seedance 有参考视频/音频时至少 1 张主参考图；Agent Plan 音频默认 true、水印 false；Grok 默认 6s；Seedance 音频默认 true | `transport/video_request.go:65-68,75-78,162-200`；`transport/video.go:148-152,269-272` |
| 视频恢复/结果 | provider id 非空只查询不重发；官方接口无适配器 fail-closed；结果 URL 仅公网且下钻 ≤2 层；下载失败不降级 | `transport/video.go:78-85,96-112,121-145,180-198,211-229,244-284` |
| 音频 | 默认 `mp3/alloy/speed=1`；异步断点恢复不重发；轮询 2500ms、无 ctx deadline 时 1h；结果三级（data URL→外链→`/content`）；签名校验（mp3 `ID3`/`0xFFE?`、wav `RIFF…WAVE` 等） | `legacymedia/audio.go:26-93,118-162,169-234` |
| 素材水合 | `ResourceForUser`+`ready`+MIME/大小校验；`RequireURL`/`ForceBase64`/`ExplicitTransport` 冲突拒绝；外链过 SSRF；读取上限 `min(uploadMB, MaxBytes)`；`ImageOnly` 按 `MaxImages/MaxImageBytes` 压缩内联 | `transport/hydration.go:37-49,79-86,159-196,198-222,247-262` |
| 取消映射 | Confirmed/Failed→Refund；Succeeded→Settle；其余/未知/空→Wait（默认，不得误判退款） | `provider/cancellation.go:5-26` |
| 视频处理准入 | 先清客户端 `metadata.videoProcessing`；仅 `mode=video`+`config.channelId/model`+`Kind.IsProcessing`；恰好 1 个归属本人、ready、video MIME 源视频；时长 >0 且 ≤180s；short∈[360,1080]、long≤1920；`seconds=ceil(ms/1000)`；fps `keep_source`≤30 / `user_select` ∈ {≤30,≤60,≤120}；bitrate 10–150000 整数 kbps | `videoprocessing/admission.go:15-18,48-58,96,116,131-153,155-160,183-196` |
| 处理结算 | 仅 `Capability=="video" && BillingMode=="per_second"`；输出资源 `DurationMs` 优先，否则 `usage.outputDurationSeconds×1000` 向上取整；缺时长 `handled=true,error` 不结算；无订单号不处理 | `videoprocessing/settlement.go:35-78` |
| Gemini cache | TTL `3600s`、可用余量 `30s`；token 门槛 `gemini-2.5`→2048 否则 4096，粗估 `(len(stable)+3)/4`；键 = `sha256(JSON{formatVersion:"v2",userID,credentialHash,channelID,model,baseURL,apiFormat,headers,stable})`；锁 750ms 等待/10s TTL/limit 1；404 四条件且恰好重试 1 次；只缓存 systemInstruction/tools/toolConfig | `text/geminicache/identity.go:16-18,20-37,39-67,69-82`；`contracts.go:15,19-20`；`lock.go:9-47`；`execute.go:11-31,79-91`；`wire.go:36-47` |
| 百炼目录 | 22 条静态模型；`ENABLE_PROVIDER_PLUGINS` 默认 false 时才注册；`Match` 仅按 host（`dashscope*.aliyuncs.com`、`maas.aliyuncs.com`） | `bailian/discovery.go`；`provider/interface.go`；`channeladmin/runtime_catalog_plugin.go:17-33,115-118` |

> 错误截断口径：PR13 04 §1.3 要求 `transport` 层“错误截断 64KB、安全头剥离与敏感词脱敏”；旧实现只在 `generation.ErrorDetail`（1500 rune）与 `provider.SafeLogError`（500 rune，`provider/errors.go:97-107`）截断，`HTTPError.Body` 与观察体可带完整响应（最大 64MB）。绿地必须把截断/脱敏前移到 transport（§6 第 9 条、§7）。

## 3. 文件地图（按旧目录聚类，覆盖全部 76 文件）

### 3.1 顶层 12

- **端口/目录**：[`interface.go`](../L2/provider/interface.go.md)（`ModelCatalogPlugin` 端口 + `DiscoveryConfig/Model/ProviderMetadata` DTO；收敛合并→`channeladmin` 目录，W1 延后）、[`registry.go`](../L2/provider/registry.go.md)（全局 `ModelCatalogPlugin` 注册表；明确退役）。
- **跨轴纯规则/兼容门面**：[`cancellation.go`](../L2/provider/cancellation.go.md)（上游取消状态→计费动作；归 `generation/polling`+`task`）、[`capability_normalization.go`](../L2/provider/capability_normalization.go.md)（能力归一兼容门面；归 `generation`）、[`errors.go`](../L2/provider/errors.go.md)（错误类型别名/文案转发；归 `generation/api`）、[`rules.go`](../L2/provider/rules.go.md)（`SubmissionKey`/价格档模型解析；归 `task`/`logicalmodel`）、[`media.go`](../L2/provider/media.go.md)（媒体 URL/协议形态判定）、[`request.go`](../L2/provider/request.go.md)（鉴权头/请求分类/文件名/dataURL）、[`url.go`](../L2/provider/url.go.md)（URL 版本前缀归一）、[`protocol.go`](../L2/provider/protocol.go.md)（Seedance/Grok/Gemini/Agent Plan 请求 DTO）、[`vision.go`](../L2/provider/vision.go.md)（视觉尺寸/分批/预算/签名；归 `agent`（Slice 4）与 `text` 输入规则）、[`proxy.go`](../L2/provider/proxy.go.md)（`/api/ai/custom` 代理路径/鉴权；明确退役，W1 延后）。

### 3.2 `text/` 35（含 `geminicache/` 7）

- **协议构造/解析（20）**：[`agent.go`](../L2/provider/text/agent.go.md)（canonical 校验 + 四线展开）、[`agent_claude.go`](../L2/provider/text/agent_claude.go.md)（Chat→Claude Messages）、[`agent_payload.go`](../L2/provider/text/agent_payload.go.md)（Agent 响应解析 + tool_choice 归一）、[`task.go`](../L2/provider/text/task.go.md)（文本分派 + 三协议构造 + 旧回退链）、[`task_agent.go`](../L2/provider/text/task_agent.go.md)（Agent 任务执行 + 兼容重试链）、[`task_content.go`](../L2/provider/text/task_content.go.md)（三协议历史/内容块）、[`task_create.go`](../L2/provider/text/task_create.go.md)（声明式文本 create + thinking/流式）、[`task_declarative_agent.go`](../L2/provider/text/task_declarative_agent.go.md)（声明式 Agent 路径）、[`task_result.go`](../L2/provider/text/task_result.go.md)（结果 DTO/usage 投影）、[`task_stream.go`](../L2/provider/text/task_stream.go.md)（文本执行 + SSE 组装）、[`stream.go`](../L2/provider/text/stream.go.md)（SSE/正文/错误解析 + 通用 map 助手）、[`wire.go`](../L2/provider/text/wire.go.md)（思考能力配置域）、[`wire_context.go`](../L2/provider/text/wire_context.go.md)（线格式解析）、[`wire_thinking.go`](../L2/provider/text/wire_thinking.go.md)（思考写入 + 同协议回传）、[`wire_usage.go`](../L2/provider/text/wire_usage.go.md)（usage 投影/流式开关/输出上限）、[`wire_validation.go`](../L2/provider/text/wire_validation.go.md)（校验错误分类）、[`strict_tools.go`](../L2/provider/text/strict_tools.go.md)（strict 开关/剥离）、[`request_compatibility.go`](../L2/provider/text/request_compatibility.go.md)（回退/兼容判定）、[`image_data_url.go`](../L2/provider/text/image_data_url.go.md)（dataURL 发送副本压缩）、[`wire_image.go`](../L2/provider/text/wire_image.go.md)（看图发送副本压缩）。
- **执行/装配/存储（8）**：[`doc.go`](../L2/provider/text/doc.go.md)（包级职责声明；声明与实现不符的反例）、[`dispatch.go`](../L2/provider/text/dispatch.go.md)（文本统一分派顺序）、[`runner.go`](../L2/provider/text/runner.go.md)（`Runner`+`Host` 13 函数字段；仅作反例）、[`runtime_runner.go`](../L2/provider/text/runtime_runner.go.md)（运行期覆盖 Host；仅作反例）、[`generation_ports.go`](../L2/provider/text/generation_ports.go.md)（实现 generation 四端口 + `LateProtocol.Get`）、[`generation_streaming.go`](../L2/provider/text/generation_streaming.go.md)（流式开关/增量路径）、[`publisher.go`](../L2/provider/text/publisher.go.md)（增量内存缓冲/批量落库）、[`replay.go`](../L2/provider/text/replay.go.md)（回放规则/缓存计量）。
- **`text/geminicache/`（7）**：[`contracts.go`](../L2/provider/text/geminicache/contracts.go.md)（常量/端口/`Runtime`）、[`create.go`](../L2/provider/text/geminicache/create.go.md)（取或建 + CAS）、[`execute.go`](../L2/provider/text/geminicache/execute.go.md)（执行装饰器 + 404 自愈）、[`identity.go`](../L2/provider/text/geminicache/identity.go.md)（身份哈希/资格/资源名校验）、[`lock.go`](../L2/provider/text/geminicache/lock.go.md)（进程内锁 + 分布式租约）、[`prepare.go`](../L2/provider/text/geminicache/prepare.go.md)（资格门 + 准备编排）、[`wire.go`](../L2/provider/text/geminicache/wire.go.md)（请求 JSON 保真拆装）。**W1 范围待定 ❓**。

### 3.3 `transport/` 11

- **出站/解码**：[`client.go`](../L2/provider/transport/client.go.md)（出站唯一执行边界；保留并重写）、[`json_response.go`](../L2/provider/transport/json_response.go.md)（JSON 解码 + 业务失败识别）、[`readiness.go`](../L2/provider/transport/readiness.go.md)（依赖就绪守卫；收敛合并）。
- **配置/素材/能力/画风/日志/端口桥**：[`config.go`](../L2/provider/transport/config.go.md)（10 步配置解析；→`generation/submission`）、[`hydration.go`](../L2/provider/transport/hydration.go.md)（素材水合；→`generation/submission`+`assets`）、[`capability.go`](../L2/provider/transport/capability.go.md)（能力校验/参数补齐；→`generation/submission`）、[`style.go`](../L2/provider/transport/style.go.md)（画风注入；→`generation/submission`）、[`call_log.go`](../L2/provider/transport/call_log.go.md)（调用日志投影；→`generation`/calllog）、[`generation_ports.go`](../L2/provider/transport/generation_ports.go.md)（实现 generation 端口桥；明确退役）。
- **旧视频宿主**：[`video.go`](../L2/provider/transport/video.go.md)（协议路由→创建/恢复→轮询→下载；收敛拆解）、[`video_request.go`](../L2/provider/transport/video_request.go.md)（Seedance/Agent Plan 请求体 + 帧角色推断；→`provider/video`）。

### 3.4 `legacymedia/` 13

- **图片执行器（6）**：[`image_openai.go`](../L2/provider/legacymedia/image_openai.go.md)（旧图片总入口 + OpenAI Images JSON/表单/蒙版）、[`image_ark.go`](../L2/provider/legacymedia/image_ark.go.md)（方舟像素区间/参考图）、[`image_gemini.go`](../L2/provider/legacymedia/image_gemini.go.md)（Gemini parts/inlineData）、[`image_grok.go`](../L2/provider/legacymedia/image_grok.go.md)（`aspect_ratio`/比例吸附）、[`jimeng.go`](../L2/provider/legacymedia/jimeng.go.md)（即梦签名异步）、[`image_result.go`](../L2/provider/legacymedia/image_result.go.md)（结果解析/恢复优先/预算）。
- **音频与共享（3）**：[`audio.go`](../L2/provider/legacymedia/audio.go.md)（同步 TTS + 异步任务）、[`request_values.go`](../L2/provider/legacymedia/request_values.go.md)（系统提示拼接/dataURL/multipart）、[`video_reference.go`](../L2/provider/legacymedia/video_reference.go.md)（Seedance 参考 URL 选择）。
- **旧编排/依赖袋/桥（4）**：[`generation_ports.go`](../L2/provider/legacymedia/generation_ports.go.md)（旧模式端口 + 选择/音频绑定/媒体恢复；改判上移）、[`runtime.go`](../L2/provider/legacymedia/runtime.go.md)（18 字段依赖袋；明确退役）、[`staged_image.go`](../L2/provider/legacymedia/staged_image.go.md)（下载→暂存→读取→删除桥；改判修订→`assets`/`task`）、[`video_options.go`](../L2/provider/legacymedia/video_options.go.md)（图片/Seedance 参数默认值；拆回各轴）。

### 3.5 `bailian/` 1 与 `videoprocessing/` 4

- [`bailian/discovery.go`](../L2/provider/bailian/discovery.go.md)（百炼静态补充模型目录 22 条；收敛合并→`channeladmin`；W1 延后 ❓）。
- [`videoprocessing/admission.go`](../L2/provider/videoprocessing/admission.go.md)（视频处理准入与输入改写）、[`channel_models.go`](../L2/provider/videoprocessing/channel_models.go.md)（渠道模型→processing 能力查找）、[`ports.go`](../L2/provider/videoprocessing/ports.go.md)（依赖端口/构造/`PrepareRaw`；明确退役）、[`settlement.go`](../L2/provider/videoprocessing/settlement.go.md)（按实测输出时长结算）。**W1 范围待定 ❓**，规则归 `generation/submission` 与 `billing`。

## 4. 主要业务流程

### 4.1 文本请求 / 流式 / 回放（`text/` + `task` 旧边界）

1. **触发**：worker 经 `generation` 文本执行器进入旧 `text.Dispatch`（`bootstrap/generation_dispatch.go:20-40`）；固定顺序为 agent 资源展开→`RunAgentToolTask` **直接返回**（跳过 Plan/PostProcess/Validate）→否则 `Plan`（`handled` 则跳过普通执行）→`RunTextTask`→`PostProcess`→仅当 `promptTemplateOperation != ""` 才 `Validate`（`text/dispatch.go:22-56`）。
2. **Agent 分支**：`agent.go` 校验 canonical（消息非空、role 白名单、`function_call` 需 `call_id`+`name`+字符串 `arguments`、`tool_choice` 三态）→展开成 Chat/Responses/Claude/Gemini 请求体；`task_agent.go` 优先声明式 agent adapter，否则默认 Chat、`openai-response`→Responses、`claude-api`→Messages；写 `model`、输出上限、strict、thinking、`NormalizeAgentToolChoice`。失败/工具选择/严格模式不兼容时，旧代码走自动重试链（strict→`tool_choice:"auto"`→删 `tool_choice`，并进程内记忆）——**🛠️ 退役**（`text/task_agent.go:35-135`）。
3. **普通文本**：`task.go` 三协议构造（system 处理、历史清洗、图/视频块、`max_tokens`/`max_output_tokens`、thinking 线）；Claude 缺省 4096 且视频直接报错。`task.go:16-24` 的 `default → RunLegacyTextTask`、失败时 `ShouldFallbackTextToChat`（仅 404/405/501）是**🛠️ 必须删除的旧回退链**（`request_compatibility.go:10-23`）。
4. **执行**：非流式 `Host.PostJSON`→`ParseAgentToolPayload`，`text==""` 报“文本接口没有返回内容”（`text/task_stream.go:13-30`）；流式强制 `stream:true`，chat 加 `stream_options.include_usage`，`event-stream` 走 `protocol.TextAgentStreamParser`（`runner.go:45-70`；`stream.go:363-419`），否则按 JSON 解析；Flush 后空文本报错；usage 挂 `AttachPiUsage`。
5. **流式开关/增量**：仅 `options.Present && Mode=="text" && taskType` 前缀 `canvas_text` 开启；按 `options.Agent` 分 replay/agent 两条持久化路径，可用性不足分别报 `ErrReplayUnavailable`/`ErrExecutionUnavailable`；`Publisher` 每 2KiB 或 500ms 批量落库，失败只 `disabled`+warn（不影响生成），cleanup 先 reasoning 后 output（`text/generation_streaming.go:27-74`、`publisher.go:10-11,32-88`）。
6. **回放**：`IsReplayRequest`（bool `true` 或大小写不敏感 `"true"`）→ 不进 worker；`LoadReplay` 先 snapshot 再 `ReplayDeltas(after,1000)`；`ReplayComplete` 仅 succeeded/failed/cancelled；仅 succeeded 从顶层 `{"text":...}` 取 `FinalText`；成功 24h、失败/取消 7d；缓存键含 userID+after；无 `hasMore`/`after` 上限（❓）。SSE 侧 `?after=`/`Last-Event-ID` 取大、按 `750ms` 轮询/`15s` 心跳（PR13 `distilled/02:29-30`，属 handler/task，不在 provider）。
7. **失败/取消/不确定**：未知协议/未知 wire 必须显式报错且**只发一次上游请求**；缺端口报 `ErrExecutionUnavailable`；状态机/重试/取消/`submission_uncertain` 均归 `task`，provider 只返回协议级结果。旧自动重试无幂等提示且静默改变工具约束（🛠️）。

### 4.2 图片 / 视频 / 音频媒体请求与轮询

1. **图片入口**（`legacymedia/image_openai.go:16-36`）：先对 `ChannelInterfaceOpenAIImage` 做 `ValidateOpenAIImageInput`（即使后续走声明式也会校验）；再查声明式 adapter → `RunDeclarative`；否则按 Grok→即梦→方舟→Gemini 分派，都不匹配走 OpenAI 通用路径（**隐式兜底**，绿地要显式 `protocolID→adapter`）。
2. **图片请求**：OpenAI 无参考图/蒙版→`POST /images/generations` JSON；有参考图或蒙版→multipart `/images/edits`（`image`/`mask`，文件名清洗 `[A-Za-z0-9_-]`≤64、`reference-` 前缀）；蒙版协议不明确时拒绝而非整图重绘；`b64_json`/`url` 只在能力声明时传。Ark/Gemini/Grok/即梦各有独立请求体与拒绝条件（§2 表）。
3. **图片结果**（`image_result.go:32-61`）：引用必须 1..32 张；**先** `RecoverProtocolMedia`（有加密检查点即返回，避免未持久化先下载），`handled` 则直接返回；否则本地下载，远程下载共享 `MaxResponseBytes` 预算；data URL 解码后 `image/*`+非空校验；输出 `{mode:"image",images:[{dataUrl,mimeType?}]}`。失败路径：远程下载失败直接失败；内嵌图片非法失败；`b64_json` 固定 PNG 不探测（❓）。
4. **视频旧宿主**（`transport/video.go`）：声明式 adapter 优先→官方接口无适配器时报“插件未安装” fail-closed→Ark Agent Plan→Seedance→OpenAI/Grok；创建前 `ExecutionProviderRequestID` 非空只查询/恢复，不 create；轮询 `polling.Run`（30s/1h/3 miss/3 malformed）与 `polling.Download`（3 次）；结果 URL 仅公网且最多下钻 2 层；create 成功但下载失败→失败（不降级）；Grok 表单 `input_reference[]`、默认 6s；Agent Plan 水印默认 false、音频默认 true。
5. **音频**（`legacymedia/audio.go`）：声明式 adapter 优先，否则同步 TTS `POST /audio/speech`（默认 mp3/alloy/speed=1，`instructions`）或 `AsyncAudio` 异步；异步先取 `ResumedProviderRequestID`，有值跳过创建；轮询 2500ms 至 `PollingDeadline`（默认 1h）；结果三级 `data:`→公网 URL→`/content`；签名/格式校验；无 `MaxNotFoundMisses`/`MaxMalformedResponses`，单次轮询出错直接返回（❓）。
6. **失败/不确定**：上游状态缺失/未知在吉梦有“`failed` 无分支→等到 1h 超时”的缺口（❓）；视频结果拒绝非公网 URL；下载失败不降级；`ProviderRequestID` 已存在时不得重新 create。绿地轮询与重试全归 `generation/polling`，provider 只做 `BuildCreate/ParseCreate/BuildPoll/ParsePoll/BuildCancel`。

### 4.3 transport 安全边界（旧 `transport/client.go` + `hydration.go`）

1. **prepare**：取 `min(ctx deadline, 5m)`；响应限额 `64MB`；非 `cache-*` 请求走渠道槽位（`requestTimeout+1m`）与熔断；`cache-create/delete` 跳过槽位/熔断/渠道结果。
2. **出站校验**：`outbound.ValidateOutboundURLForAPI(rawURL)` 先于发送；默认头/代理 client 由 `outbound` 统一；流式响应以 `LimitReader` 限读（不只信 Content-Length），读块 32KB。
3. **响应**：非 2xx 包 `HTTPError`（含 `Retry-After` 解析）；200 内业务失败由 `json_response.go`/`PayloadError` 识别；`ConnectionError` 把 EOF 转核对提示；错误体需在进 `HTTPError`/观察**之前**截断到 64KB 并脱敏（PR13 目标，旧实现缺失）。
4. **失败计入**：仅 `>=500`/网络错误记渠道失败；客户端取消不计；`recordProviderChannelResult` 旧代码忽略 `RecordChannelResult` 错误（`client.go:191`），绿地不得静默吞。
5. **下载凭据**：`DownloadExternal` 只对 `Ingestor.FetchProvider` 附加 `ApplyAuth` 头；结果外链下载用空 Config；`DownloadBinary` 直取 `/videos/.../content`；外部素材 URL 也过 SSRF。
6. **水合（非 transport 职责）**：`Hydrate` 按图/视频/音频三组套 `Config.MediaTransport`；text+Agent Canonical/`edit=="layer-planning"` 图片强制 `ImageOnly`（按模型 `MaxImages/MaxImageBytes` 校验并压缩内联）；`resource:`→`ResourceForUser` 归属、`ready`、MIME/大小；`RequireURL`/`PreferURL` 对象存储走签名 URL，否则内联；`ExplicitTransport=="url"` 必过 SSRF；`ForceBase64` 必须 `data:`；`RequireURL` 与内嵌 `data:` 冲突拒绝；读取上限 `min(ResourceUploadMB, MaxBytes)`；空图拒绝。

### 4.4 Gemini 显式 Prompt Cache 装饰

1. **触发**：仅 `InterfaceType=="gemini-generate-content"` 且**非流式**的声明式 Agent 路径（`task_declarative_agent.go:41-43,52`；流式提前返回不走缓存）；bootstrap 在 `text_gemini.go:45-58` 装配。
2. **资格门**：官方接口、body 为 JSON 对象、有稳定前缀、估算 token ≥ 门槛（`gemini-2.5` 2048，否则 4096）、执行上下文有非空 `UserID`（`geminicache/prepare.go:18-38`）。
3. **准备**：`Prepare` 无锁查可用行（`expireTime > now+30s`）；命中即把 `systemInstruction`/`tools`/`toolConfig` 从 body 删除并写 `cachedContent: resourceName`；未命中→750ms 内取锁→`getOrCreate`：复读→不可用则 best-effort 删远端→按 `resourceName` CAS 删行→创建（`ttl:"3600s"`）→`Upsert`；`Execute` 正常 1 次上游生成。
4. **并发**：进程内 per-key channel 锁 + 可选分布式租约 `AcquireWithWait(ctx,"gemini-agent-cache:"+key,1,10s)`（Postgres 多实例强制 `REDIS_URL`；`lock.go:22-46`）；10s 租约不续期；兜底是 DB `(user_id,cache_key)` 唯一键与 `resourceName` CAS 删除，`Upsert` 覆盖写。
5. **失败/自愈**：缓存是优化：prepare 错误/锁超时→warn 后用无缓存原请求；远端删除失败仅 warn；仅“官方接口+确实用了缓存+404 精确指向该 `cachedContents` 资源”才失效并**最多重试 1 次**（`execute.go:11-31,79-91`）。**旧缺陷**：`force=true` 只跳过快路径，`getOrCreate` 仍复用可用旧行；`Invalidate` 取锁失败静默 nil→唯一重试仍带失效资源名→再 404（§6.5）。

### 4.5 视频处理：提交准入 → 预扣 → 终态按实测结算

1. **入口**：`videoprocessing.PrepareRaw` → `prepareVideoProcessingTask`（task 创建前调用；`task/creation.go:118`）。**先无条件删**客户端 `metadata.videoProcessing`；仅当 `mode=="video"` 且有 `config.channelId/model` 且所选适配器 `Kind.IsProcessing()` 才处理（`admission.go:15-18,116`）。校验发生在 `task/creation.go:118`，早于 `prepareRoute`/授权/计价（`:135`），与 TSK-01“先 `TargetAuthorizer` 再路由报价”冲突（❓/需上移重排）。
2. **源视频**：恰好 1 个 `resource:` 源视频、归属本人、`ready`、video MIME、duration>0 且 ≤180s、`short∈[360,1080]` 且 `long≤1920`；`seconds=ceil(ms/1000)`；可信资源事实覆盖客户端 duration/width/height（`admission.go:48-58,96,131-153`）。
3. **选项归一**：fps 策略 `keep_source`（删 fps、按 ≤30 预扣）/`user_select`（整数且 ∈ FPSOptions，band ≤30/≤60/≤120）；`bitrate` 10–150000 整数 kbps；`bitrate_level∈{low,medium,high}`；其余选项剔除；只留本 providerOptions 命名空间；删 size/音频/水印；`prompt` 被替换为模型 `Name`（空则“视频处理”，+vquality）；`Handled`/`Prompt` 分离（`admission.go:155-196`、`ports.go:91-105`）。
4. **终态结算**：`SettleVideoProcessingBilling` 只对 `Capability=="video" && BillingMode=="per_second"` 订单；输出资源 `DurationMs` 优先，否则 `usage.outputDurationSeconds×1000` 向上取整；都缺→`(handled=true,error)` 不结算；无订单号不处理，非目标订单交回常规；失败 `(true,err)`；结算失败不回滚任务成功终态（`distilled/02:59`；`settlement.go:35-78`、`task/runtime/terminal.go:279-285`）。
5. **识别/失败缺口**：`taskIsVideoProcessing` 解密/解析失败均返回 false → 落回常规结算（fail-open ❓）；`channel_models.go` store 错延后、Resolve 未命中空结果、归一失败保留 selected 三层软失败，未知协议可能把处理任务当普通生成（❓）。

### 4.6 取消对账与错误语义

- 上游取消结果三值：`CancellationConfirmed`（已确认）/`CancellationFailed`（上游已失败）→ `Refund`；`CancellationSucceeded`（取消前已完成）→ `Settle`；其余/未知/空→`Wait`（默认），**不得误判退款**；`task/application/provider_cancellation.go:104` 是旧调用方（`provider/cancellation.go:18-26`、`rules_test.go:41-56`）。
- 错误：HTTP 200 体内的 `code!=0`/`error.message` 必须转 Provider 错误；`HTTPError` 仅 4xx/5xx；500+ 记渠道失败；`SafeLogError` 对 HTTPError 只留状态码；审核失败固定码/文案、不可直接重试；`ConnectionError` 转“请核对”提示（`provider/errors.go:14-107`）。
- 绿地：provider 只返回协议级取消状态/原始错误；退款/结算/重试裁定归 `generation`+`task`（G3/G5）。

## 5. 包与包之间的连接（Connections）

### 5.1 出边（旧 76 文件 import 的真实去向）

`_inventory/import-edges.tsv` 统计（`from=provider` 行）：

- **`generation` 59 条** = 顶层 56 + `generation/polling` 3（文件合计 59）：`errors.go` 6 个类型是 `generation.*` 别名；`capability_normalization.go` 组装 `generation.CapabilityNormalization` 并调 `text.*`；`legacymedia` 图片/音频/端口直接收 `generation.Input`/`Config`/`Media`/`ImageCapability`/`ImageResponse`，并调 `generation.DeclarativeProtocolAdapterForContext`、`ResolveAgentResourcePlaceholders`、`CompressImage`、`DataURL`、`polling.Run/Download`、`ExecutionFromContext`、`TransportEffects`；`transport/` 的 config/capability/style/hydration/call_log/client/video 同样依赖 generation 的类型与上下文；`text/` 的 runner/task/stream/wire/geminicache 依赖 generation 执行上下文、端口、错误类型。**这 59 条不是 59 个业务依赖，绝大多数是“共享类型 + 执行上下文 + 旧端口/检查点”被塞进 provider 的后果**。
- **`protocol` 19 条**：adapter 实现/请求构造/`RequestSpec`/协议元数据（`legacymedia/generation_ports.go`、`image_gemini.go`、`image_result.go`、`runtime.go`、`proxy.go`、`text/generation_ports.go`、`runner.go`、`runtime_runner.go`、`stream.go`、`task_agent.go`、`task_create.go`、`task_declarative_agent.go`、`task_stream.go`、`wire_context.go`、`wire_thinking.go`、`wire.go`、`transport/config.go`、`videoprocessing/channel_models.go`、`capability_normalization.go`）。方向本身是对的（adapter 实现 protocol），绿地保留此向并只允许 `protocol/api`。
- **`logicalmodel` 2 条**：`legacymedia/generation_ports.go` 用 `logicalmodel.DecodeStateJSON` 解媒体恢复 map；`videoprocessing/channel_models.go` 用 `logicalmodel.StateChannelWire` 包装 `ChannelModel` 以绕 `CapabilityConfigJSON json:"-"`。均为旧建模取巧，绿地不复制。
- **`task` 2 条**：`provider/errors.go` 引 `taskmod.ContentModerationErrorCode`/`IsContentModerationFailure`；`videoprocessing/settlement.go` 引 `task`（`taskIsVideoProcessing`）。绿地用 `task/api`/持久化字段替代，不让 provider import task。
- **自身 20 条**：域根↔`text` 3、`legacymedia` 2、根 15（`capability_normalization.go`→`provider/text`、`transport/hydration.go`→`provider/text`、`vision.go`→`provider/text`）；`transport/video*`→`legacymedia` 2；`bailian`→根。绿地四轴之间不互相 import，公共纯函数进 `provider/internal` 或 `protocol`。
- **范围外**：`model` 27、`kernel` 13、`outbound` 7、`assets` 2、`providercatalog` 2、`prompts` 1、`storage` 1、`tools/workflow` 1、`analytics` 1。绿地应消失：`model`/`kernel`/`outbound`/`assets`/`storage`/`prompts`/`tools/workflow`/`analytics` 不进 provider；`outbound` 仅由 `foundation/outbound` 经注入 `Fetch` 适配。

### 5.2 入边（谁依赖 provider）

- **范围内 19 个文件**：`channeladmin` 3（`runtime_capability.go`→`provider/text`；`runtime_catalog_plugin.go`→`provider`+`provider/bailian`；`runtime_helpers.go`→`provider`；4 条边）；`task` 13 个文件/15 条边（`application/execution.go`、`provider_submission.go`、`provider_cancellation.go`、`video_poll_policy.go`、`worker_polling.go`、`worker_result.go`→`provider`；`agent_read.go`、`input_rules.go`、`replay_cache.go`、`replay_contracts.go`、`replay_service.go`→`provider/text`；`generation_ports.go`→`legacymedia`+`transport`，其中 `:137-139` 直接调 `legacymedia.RecoverProtocolMedia`；`worker_polling.go:78-84` 用 `IsVolcengineJiMengProtocol` 判图片任务可续查；`execution_metadata.go`→`transport`）；`taskadapters/terminal/terminal.go` 1；`creationplatform/application/application.go`、`store/facts.go` 2。另有 `generation/engine.go:135-151` 反向驱动 `legacymedia.Dispatch.ShouldUseLegacyMode/RunLegacyMode`（`bootstrap/generation_runtime.go:257-286`、`generation_legacy_media.go:12-28` 装配）。
- **范围外 42 个文件**（`_inventory/domain-importers.tsv`）：`cmd/server/bootstrap` 18 个（`host_0/1`、`generation_bootstrap/runtime/text/legacy_media/consumers/dispatch`、`provider_http_transport`、`provider_transport_effects`、`text_gemini`、`media_runtime`、`task_terminal`、`prepare` 等——旧装配点全在这）；`cmd/internal/modelmigration` 1；`internal/agent` 6（`context/policy_compiler.go`、`runtime/checkpoint_validation.go`、`vision/*` 4）；`internal/canvas` 8（`agentadapter` 7：`vision_wire`、`tool_support`、`mediaflow` 4、`runops`；另 `canvas/application/task_admission`）；`ecommerceagent` 3；`ark`、`drama`、`repository/taskstore`、`service/aliases_funcs`、`timeline/render_0`、`tools/workflow/runtime` 各 1。
- **含义**：provider 是全仓耦合中心之一。`agent/vision`/`canvas` 直接 import `provider/text` 的 vision 规则与 `provider` 根，`ecommerceagent` 用图片 dataURL 压缩，产品域用回放/提示词规则——这些入口在绿地里应归各自 owner（`agent` 自己持有 vision 策略，`task` 持有回放，`generation` 持有图片准备），不再反向依赖 provider 内部。

### 5.3 数据所有权与跨界载体（旧）

- provider **几乎没有自己的表**：`geminicache` 经 `model`/`repository/cloud_agent.go` 读写 `cloud_agent_gemini_caches`（`(user_id,cache_key)` 唯一，v36 曾误设全局唯一、v37 才修正；`model/cloud_agent_gemini_cache.go:8-19`、`database/migrations.go:380-392`）；`transport/call_log.go` 投影 `api_call_logs`；`videoprocessing` 经注入 `BillingPort` 读写 `BillingOrder`；`legacymedia/staged_image.go` 用 task 的本地 `dataDir/media-staging` 文件；`replay` 读 task 的增量表（`ReplayStore` 由 caller 实现）；`api_call_logs`/`tasks` 都在别域。
- **跨域载体**：`context` 里塞着 `generation.ExecutionFromContext`（userID/taskID/effects/`ExecutionProviderRequestID`/`ResumedProviderRequestID`/provider request kind）；`Config` 里混着凭据、渠道、能力、媒体传输策略；`Media` 里同时有 `DataURL`/`URL`/`ID`/`Type`；`map[string]any` 里 `reasoning_wire`/`reasoning_blocks`/`toolCalls` 跨协议传递。这些都是旧耦合的通道。
- **绿地**：`provider` **不拥有业务表**。若 W1 纳入 Gemini cache，可建 `provider_gemini_caches`（`(user_id, cache_key)` 唯一、按 `expire_time` 索引、条件写 `(user_id,key,resource_name)`），否则延后；`transport` 只产结构化 `ResponseObservation`；`api_call_logs` 归 `generation`/calllog；`billing` 归 billing；`assets` 归 assets；不设跨域 FK。

### 5.4 可以画进 02 连接图的边（绿地建议）

- `capability/provider/{text,image,video,audio}` ──**implements**──▶ `capability/protocol/api`（`Adapter` 六方法 + 可选 facet；adapter 自身只 import `protocol/api` 与自己的 `internal`）
- `capability/provider/…` ──**uses**──▶ `capability/protocol/api`（`RequestSpec`/`Result`/adapter 契约） + `foundation/outbound`（经中性 `Fetch` 端口由 `assembly` 注入）——**仅此两类外部依赖**
- `capability/generation` ──**executes via**──▶ `protocol.Registry`（实例由 `assembly` 用 `provider` 的内置/manifest adapter 装配；`generation` 不 import `provider` 内部类型）
- `capability/generation/submission` ──**reads**──▶ `capability/channeladmin/api`（已归一能力/`Kind`）、`capability/assets/api`（素材归属/读取/签名 URL）、`capability/protocol/api`（adapter 元数据）；`provider` 不参与
- `capability/task` ──**owns**──▶ 文本回放/SSE 游标/增量持久化（旧 `provider/text/{replay,publisher,generation_streaming,dispatch}.go`）；──**calls**──▶ `capability/generation/api`、`capability/billing/api`（终态按实测时长结算）
- `capability/channeladmin` ──**uses**──▶ `capability/protocol/api`（manifest/能力/线格式元数据）；百炼静态目录作为其内部 enrichment（若保留）；**不** import `provider` 注册表
- `capability/provider/transport` ──**emits**──▶ `ResponseObservation`（status/时长/截断后的 body/错误类）供 `generation`/calllog 消费；不写日志表
- `capability/agent`（Slice 4）──▶ 自己持有 vision 策略；不再 import `provider` 根；仅经 `provider/text` 的公开输入约束（如发送副本上限）或共享 `imageprep` 纯函数
- `assembly` ──**constructs**──▶ `provider/module.New(deps{Fetch, Clock?, …})`、`protocol.Registry`、`generation` 执行器；`provider` 不 import `assembly`
- **禁边**：`provider → generation/task/billing/channeladmin/assets`；`generation → provider/*` 内部；`task → provider/text` 回放；`provider` 任何 `net/http`/`database/sql`/`os.Getenv`/`log.*`（G5）。

## 6. 旧实现的架构病灶（反面教材，逐条有证据）

1. **硬编码回退链 + 隐式默认分散六处**。`text/task.go:16-24`：非 chat/responses/claude 一律 `RunLegacyTextTask`；`text/request_compatibility.go:10-23`：仅 `HTTPError` 404/405/501→Chat 回退，唯一生产调用 `task.go:37`；`text/task_agent.go:103-135`：strict→`tool_choice:auto`→删 `tool_choice` 自动重试并记忆；`agent.go:180-182`、`agent_payload.go:26-32`、`stream.go:50-63,184-205,223-243` 的 `default→Chat`；`wire_context.go:54-56` 空接口→Responses；`wire.go:390-412` 未声明思考能力时的 Legacy 默认。PR13 明确“删除旧 `provider/text/task.go` 硬编码回退链、统一 `protocol.Registry` 单轴装配”（`distilled/02:78`；`greenfield/04:70`）。**危险**：未知协议静默换协议、hidden retry 改变工具约束且无幂等提示、失败语义被吞（`greenfield/05:28`）。
2. **`provider → generation` 反向依赖 59 条**。见 §5.1：`errors.go` 是 `generation.*` 别名；`text/runner.go`/`runtime_runner.go` 的 `Host` 绑 `generation` 执行上下文与端口；`transport/client.go` 依赖 `generation.TransportEffects`；`legacymedia/*` 以 `generation.Input/Config/Media` 为入参并调 `generation.DataURL/CompressImage`；`transport/video.go` import `generation/polling`；`geminicache` 读 `generation.ExecutionFromContext`。**为什么危险**：provider 无法独立编译/测试，generation 一改类型 provider 全挂；`provider` 被迫知道执行上下文/任务/计费；正是 02 图中最重的反边之一（`02-domain-connection-map.md:69-72,141`）。**若不改**：新仓继续环状依赖，G2/独立 build 失败。
3. **`transport` 不是 transport，是旧 Host 的一半**。`transport/client.go` 注入 `generation.TransportEffects`（5 方法把限额/熔断/槽位/调用观察塞进来）、`assets.MediaIngestor`、`storage`、`provider`；`hydration.go` 是素材策略编排（import `assets`/`generation`/`provider/text`/`model`）；`video.go` 是视频执行宿主（`net/http`、`mime/multipart`、`generation/polling`、`legacymedia`、`model`、`kernel`）；`config.go`/`capability.go`/`style.go`/`call_log.go`/`generation_ports.go` 全在 `transport` 里。**危险**：违反 G4/G5（`internal/` 禁 `net/http`、依赖袋 ≤4 字段），一个包同时做配置、能力、素材、画风、日志、视频路由；**若不改**：provider/transport 无法被四轴复用、测试必须起全栈。
4. **`videoprocessing` 夹带任务/计费**。`admission.go` 在 `task/creation.go:118` 的 `prepareInput` 里、早于 `prepareRoute`/授权/计价（`:135`）就按客户端 `channelId/model` 查模型并报资源/时长错误；`ports.go` 依赖袋含 `BillingPort` 与 `Decrypt func`；`settlement.go` import `task`；`channel_models.go` import `logicalmodel` 并手工包 `runtimeState` 绕 `json:"-"`。**危险**：TSK-01（先授权再路由报价）被破坏；provider 拥有计费/任务解密；`taskIsVideoProcessing` 解密失败返回 false 落回常规结算（fail-open）。**若不改**：越权模型探测、错误计费/漏结算。
5. **`geminicache` 跨域 + 多实例 + 404 自愈缺陷**。一个有 DB 行/远端资源/分布式锁的状态机塞进 `provider/text`，直接 import `model`/`outbound`/`generation`（`contracts.go:10-11`、`identity.go:12-13`、`prepare.go:9`）；`userID` 从 `ExecutionFromContext` 取、缺了静默不缓存（`:32-37`）；`Coordinator` 可空、10s 租约不续期、`Upsert` 覆盖写；**404 缺陷**：`force=true` 只跳过快路径，`getOrCreate` 仍复用“可用”旧行（`execute.go:82-91`+`prepare.go:58-76`+`create.go:14-20`）；`Invalidate` 取锁失败静默 nil（`execute.go:47-50`），唯一重试仍带同一失效资源名→必再 404；缓存管理 HTTP 直连 `transport.Client.Do` 绕过槽位/熔断/调用日志（`text_gemini.go:97-114`）；表无过期清理。**危险**：多实例/租约过期后孤儿/丢引用；自愈假成功。
6. **全局注册表/晚绑定/依赖袋**。`provider/registry.go:13-55` 包级可变 slice + RWMutex，`bailian` 经 `sync.Once`+`os.Getenv("ENABLE_PROVIDER_PLUGINS")` 启动时注册；`channel_models.go:28` 的 `Normalizer func()` 晚绑定（`media_runtime.go:10-12` 注释自认装配顺序）；`legacymedia/runtime.go` 18 个注入函数字段、`text/runner.go` 13 个 Host 字段 + `runtime_runner.go` 运行期覆盖（`ResponsePayloads` 还硬编码 analytics）；`transport/readiness.go` 用 reflect 做 nil 检查；`text/generation_ports.go:66-78` `LateProtocol.Get` 服务定位器绕构造环；`wire.go:145-151` `Presets()` 浅拷贝可改内部 map/slice。**危险**：违反 G4（无全局状态/禁后置注入/依赖袋 ≤4）；多实例/测试不可控；漏配 nil panic（`runtime.go` 多数方法不判 nil）。
7. **fail-open / 吞错叠加**。`transport/client.go:191` 忽略 `RecordChannelResult` 错误；`videoprocessing/channel_models.go` 三层软失败（store 错→延后、Resolve 不中→空结果不报错、归一/反序列化失败→保留 selected 无 Video）；`settlement.go` 解密/解析失败→false 走常规结算；`legacymedia/generation_ports.go:80-91` `ValidateAudioBinding` 只认 `[]interface{}`，其它形态直接跳过；`request_values.go:26` `writeField` 吞写错误；`text/wire_thinking.go:20-23,43-46,52-55` 写失败返回 false 不报错；`agent_claude.go:94-101` 非法 arguments→`{}`、`:111-112` `none→auto`、`:35-48` 带 tool_calls 丢正文；`stream.go:173-179` 增量解析吞坏 JSON、不校验 payload、无视 `event:error`。**危险**：错误被降级为“正常/部分成功”，账务与恢复语义失真。
8. **归属错位（本属别域的业务塞在 provider）**。文本回放/增量批处理（`text/replay.go`、`publisher.go`、`generation_streaming.go`）属 task；图片压缩（`wire_image.go`）属共享媒体准备；思考档位/预设/后台校验（`wire.go`）属 channeladmin/能力配置；提示词模板/mention/工作台归一化经端口反注入（`text/generation_ports.go`）；视觉策略（`vision.go`）属 agent；`request.go` 的 `RequestKind` 靠路径子串猜、未知 POST 默认 create；`style.go`/`capability.go`/`config.go`/`call_log.go` 属 generation/calllog。结果：`channeladmin`/`agent`/`drama`/`ecommerceagent`/`handler` 等反向依赖 `provider/text` 的产品词表（`channeladmin/runtime_capability.go:26,74`、`agent/context/policy_compiler.go:58-72`、`drama/settings.go:85,97`、`handler/auth.go:319,458`）。
9. **敏感信息与错误体边界**。`HTTPError.Body`/`RequestObservation.Body` 可带完整响应（最大 64MB），截断/脱敏只在 `generation.ErrorDetail`（1500 rune）与 `provider.SafeLogError`（500 rune，`provider/errors.go:97-107`）发生；`geminicache` 的 `sha256(APIKey)` 无盐落库、自定义头参与哈希且随 Config 传递（`identity.go:39-67`）；`interface.go` 的 `DiscoveryConfig.Headers` 携带可能含密钥的头；`bailian` 22 条静态模型无测试/无 schema、`APIPath`/`Metadata` 在校验合并时被调用方丢弃（`runtime_catalog_plugin.go:63-77`），且默认关闭。
10. **旧仓做对的（要保留的内核）**：`transport/client.go` 的超时/响应限读/URL 校验先于发送/凭据域/仅 5xx 记失败/取消不计/`Retry-After`；`legacymedia/audio.go` 与 `transport/video.go` 的断点恢复不重发、结果校验/白名单；`hydration.go` 的归属+ready+冲突拒绝+压缩内联策略；`image_openai.go` 的蒙版协议不明确时拒绝；`image_result.go` 的先恢复后下载与 1..32；`agent.go` 的 canonical 校验与工具提及可逆编码；`SSE` 帧语义（`FirstRawString` 不 trim、`[DONE]`、200 内错误）；`provider/cancellation.go` 的未知→Wait；`provider/rules.go` 的 UUIDv5 提交键；`geminicache` 的键维度/TTL/门槛/资源名白名单/降级不失败。

## 7. 绿地怎么落地（按圣经 + ARCHITECTURE.md）

### 7.1 目标形状

```text
capability/provider/
├── module.go                 # module.New(deps{Fetch, Clock?}) 构造各轴 adapter；无全局状态
├── text/                     # chat-completion / openai-response / claude-api 三个 protocol.Adapter
│   ├── internal/             # 纯 Build/Parse/SSE/usage/thinking patcher（表驱动测试）
│   ├── usage/internal/       # usage 归一（如需单独子包）
│   └── geminicache/internal/ # 仅当 W1 含 Gemini Agent（❓），否则延后
├── image/                    # OpenAI / Gemini / Ark / Grok / JiMeng 内置或 manifest adapter
│   └── internal/             # 比例/尺寸/像素区间、结果解析纯函数
├── video/                    # Ark / Veo / MiniMax / NewAPI 等；Seedance / Agent Plan 请求体
│   └── internal/
├── audio/                    # OpenAI TTS / AsyncAudio / Doubao TTS
│   └── internal/             # 音频签名/格式校验纯函数
└── transport/                # RequestSpec → Fetch：5m / 64MB / 64KB 截断 / 安全头 / typed errors
```

`provider` 不设 `registry`、不设 `api` 第二套 Adapter 契约（用 `protocol/api`）；四轴之间不互相 import；`internal/` 禁 `net/http`/`database/sql`/`os.Getenv`/`log.*`（G5）。`Fetch` 为中性端口（请求方法/URL/头/query/body/files/超时/响应上限），由 `assembly` 用 `foundation/outbound` 适配注入；`transport` 只负责超时/限读/截断/脱敏/错误分类。

### 7.2 旧 → 新映射（保留 / 重写 / 丢弃）

| 旧能力 | 绿地落点 | 处理 |
|---|---|---|
| 文本三协议 Build/Parse + Agent 展开 + SSE + 工具提及 + usage/思考写入 | `provider/text`（+ `protocol` 的 SSE/元数据） | **保留并重写**；强类型 DTO、按协议拆文件；**删**所有隐式回退/自动重试 |
| 文本回放、增量批处理、分派顺序 | `task` 的回放/文本执行用例；`generation` 的文本执行编排 | **上移**；provider 只暴露 `OnDelta(kind,text)` 回调与 typed 结果 |
| 思考配置档位/预设/交叉校验 | `channeladmin`（模型能力配置）或共享 thinking 包；per-wire 字段补丁留 `provider/text/internal` | **拆三处**；`LegacyConfig` 默认策略评审（❓ fail-closed） |
| 图片 5 家适配器（OpenAI/Gemini/Ark/Grok/JiMeng） | `provider/image` 内置或 manifest adapter；结果解析 `image/internal` | **保留并重写**；去隐式 OpenAI 兜底、去 ddcat 硬编码、`nil profile` fail-closed、像素比对齐 2.5% 容差 |
| 视频请求体/路由/结果 URL/默认值 | `provider/video` 的 `BuildCreate/ParseCreate/BuildPoll/ParsePoll/BuildCancel`；轮询/下载→`generation/polling` | **拆解收敛**；`VideoRuntime` 不再存在；恢复不重发/无适配器 fail-closed 保留 |
| 音频同步 TTS/异步任务/签名校验 | `provider/audio`（+ `audio/internal`） | **保留并重写**；轮询节奏/重复 miss 交 polling；未知状态 fail-closed |
| 出站 client/响应上限/错误/下载凭据域 | `provider/transport` + `foundation/outbound` | **保留并重写**；去 `TransportEffects`/assets/storage/polling；错误截断脱敏前移 |
| 配置解析/素材水合/能力校验/画风/调用日志/视频宿主 | `generation/submission`（配置/能力/水合/画风）、`assets/api`、calllog、`generation/polling` | **拆归**；transport 不参与 |
| 视频处理准入/预扣/模型查找/结算 | `generation/submission`（纯规则+校验）、`channeladmin/api`（已归一能力）、`billing`（按实测时长结算） | **拆归**；provider 只留 `Metadata.Kind.IsProcessing()`；W1 待定 ❓ |
| Gemini Prompt Cache | `provider/text/internal/geminicache` + 注入 `Store`/`Lease`/`Fetch`；表归 provider | **W1 待定 ❓**；若做，修 404 自愈/多实例/清理/审计 |
| 百炼目录 / `/api/ai/custom` 代理 | `channeladmin` 目录 enrichment / 延后 | **W1 延后 ❓**；不设全局注册表/环境开关 |
| `ModelCatalogPlugin`/`registry.go`/`Host`/`Runtime` 依赖袋/`generation_ports` 桥/`proxy.go` | 不迁 | **退役**（`proxy.go` 仅 W1 延后） |

### 7.3 接入 `assembly`、fail-closed 与可测试性

- `assembly` 按用例构造 `provider/module.New`：注入一个 `Fetch` 端口（`foundation/outbound` 实现）与只读能力/策略；`protocol.Registry` 用编译期枚举 + 声明式 manifest 构建、冻结后只读；`generation` 通过 `protocol/api` 调用 adapter，不 import provider 内部。
- **fail-closed**：未知 `protocolID`/未知 wire/缺失 capability profile/缺失必需依赖 → 构造期或调用期显式错误（`ErrCapabilityUnsupported`/`ErrCapabilityUnavailable`/`ErrExecutionUnavailable` 等），不默认 Chat/OpenAI/Responses、不静默降级；缺 `Fetch` 在构造期失败，不 nil panic。
- **错误与日志**：protocol/transport 各自定义 typed error（哨兵 + `errors.As`）；provider 不返回 `kernel`/`generation` 类型；HTTP 错误体在 transport 截断 64KB 并脱敏；敏感头（`authorization`/`cookie`/`x-goog-api-key`/`x-canvas-*`/`x-forwarded-*`）剥离，不发日志、不带 query token（`distilled/02:47`）。
- **可测试性**：每个 Builtin + Manifest adapter 都有表驱动 `httptest`/假响应解析与状态机单测（PR13 04 §1.3）；纯计算（请求体、解析、usage、thinking、图片尺寸/压缩、音频签名）放 `<axis>/internal` 无 DB/HTTP 可测；IO 经 fake `Fetch`；`protocol.Registry` 用假 registry 注入；G1–G7 对 `capability/provider` 孤立 build + `-race`（PR13 04 §1.3/验收）。
- **无全局状态**：无 `init()`/包级 var（只允许 `Err*`）/`sync.Once`/后置注入/`os.Getenv`/环境开关；多实例可变态只落 DB/Redis 且由 `assembly` 注入。

### 7.4 W1 范围 / 延后（必须显式标注）

- **W1 必做**：`provider/transport` 中性 `RequestSpec→Fetch`（5m/64MB/64KB/安全头/脱敏/typed error）；`provider/text` 三协议 adapter（`chat-completion`/`openai-response`/`claude-api`），无回退链；`provider/image` 常用内置/manifest（OpenAI/Gemini/Ark/Grok/JiMeng）；`provider/video` 的 adapter 与请求/解析；`provider/audio`（OpenAI/AsyncAudio 等）；按 PR13 04 §1.3。
- **明确延后 / 待裁决**：
  - `geminicache`（7 文件）：PR13 `greenfield/04 §1.3` 文本轴只列三协议，未列 Gemini `generateContent`；若 W1 不含 Gemini Agent → 整体**延后**，不能算 Batch 2A 已覆盖（❓ 见 §8）。
  - `videoprocessing`（4 文件）：`greenfield/`、`distilled/` 无“视频处理/videoprocessing/MediaKit”命中，**不在 W1 验收**；规则先拆到 generation/billing 设计，何时实现待裁决（❓）。
  - `bailian`（1 文件）：22 条静态模型无测试/无真实探测、默认关闭；W1 延后，若保留改 `channeladmin` manifest（❓）。
  - `/api/ai/custom`（`proxy.go`）：`distilled/02:64,78` 明确 W1 暂缓；`ModelProbe` 延后。
  - `vision.go`：属 Slice 4 `agent` 范畴，W1 不做；`text` 只保留输入约束。
  - 文本回放/增量批处理：属 `task`（W1-B/C 闭环里已规划），不在 provider 实现。

### 7.5 推荐顺序与最小验收

1. `protocol/api` 冻结 `Adapter`/facet/`RequestSpec`/`Result`/`Registry`（与 `protocol` 域并行对齐）→ `provider/transport`：`RequestSpec→Fetch`；**验收**：5m/64MB（Content-Length 与流式超限）、500 vs 4xx 失败记账、取消不记失败、ctx deadline、非法 URL、下载凭据域、错误体 64KB 截断与脱敏、`RecordChannelResult` 错误不被吞。
2. `provider/text`：三协议表驱动 Build/Parse（system/图/视频/thinking/usage/tool_choice）、SSE 跨 chunk/`[DONE]`/error/200 体内错误、空文本报错；**验收**：未知协议/未知 wire 显式报错且只发一次请求；无 Legacy 回退；strict/`tool_choice` 不再自动重试；`parallel_tool_calls`、工具提及、同协议思考回传、usage 三协议别名与 `input-cacheRead`。
3. `provider/image`：5 家 adapter + 结果解析；**验收**：蒙版/参考图拒绝矩阵、像素区间/比例档、1..32、下载预算、先恢复后下载、`b64_json` MIME 探测、无隐式 OpenAI 兜底、`nil profile` 拒绝。
4. `provider/video`+`provider/audio`：Seedance/Agent Plan/Grok/音频同步异步；**验收**：断点恢复不重发、官方接口缺 adapter fail-closed、结果 URL 白名单、下载失败不降级、默认值（6s/音频 true/水印 false）、Seedance 主参考图约束、音频签名与三级结果。
5. 延后项按裁决另开：geminicache、videoprocessing、bailian、proxy、vision。

## 8. 开放问题 / 冲突 / legacy-main 对照

### 8.1 ❓ 待确认（编码前核对）

1. **W1 范围**：`geminicache` 的 Gemini `generateContent` 声明式 Agent 路径是否在 Batch 2A 验收内（PR13 §1.3 未点名）；`videoprocessing`/`bailian` 是否完全不进 W1；`ModelProbe`/`/api/ai/custom` 明确延后（`distilled/02:64,78`）。
2. **`videoprocessing` 产品语义**：处理任务是否应保留用户自由 prompt——`admission.go:134-141` 用模型 `Name`（+vquality，空则“视频处理”）替换；`NormalizeOptionsRaw`/`ValidateSourceSize` 目前仅测试/别名引用（`bootstrap/legacy_step15_media_aliases_test.go:136,156`），绿地是否仍需导出。
3. **`videoprocessing` 软失败**：`channel_models.go:55-58` unknown protocol 返回空结果是否会被 channel admission 兜底；`settlement.go` 解密/解析失败→false 走常规结算是否有绕过 `PrepareVideoProcessing` 的创建/恢复路径；`taskIsVideoProcessing` 的 fail-open 必须改为 fails-closed 到待核对还是继续常规。
4. **`bailian` 目录**：22 条静态模型（`happyhorse-1.1-*`、`wan2.7-*-2026-*` 等）是否真实可用；`APIPath`/`Metadata` 被 caller 丢弃后保留哪些字段；是否只做 manifest；`ENABLE_PROVIDER_PLUGINS` 默认关闭下的可见性如何。
5. **`LegacyConfig` 与 fail-closed**：`wire.go:390-412` 给未声明思考能力的模型默认 toggle off/medium；这是保留兼容默认（能力声明）还是按新仓“能力缺失 fail-closed”改显式报错；`wire_context.go:54-56` 空接口→Responses 是否与 `InterfaceType` 迁移/`LegacyAliases` 冲突。
6. **旧自动兼容**：`agent_claude.go:35-48` 带 tool_calls 丢正文、`:111-112` `none→auto`、`:94-101` 非法 arguments→`{}` 是否有意线上兼容（`agent_*` 无测试）；`request_compatibility.go` 两个 Agent 谓词与 `task_agent.go:103-135` 自动重试是否符合 PR13；绿地若严格化是否破坏已有模型。
7. **文本回放口径**：`ReplayComplete` 不把 `submission_uncertain` 当终态；`TaskResultText` 只认顶层 `{"text":string}`；`after` 无上限/无 `hasMore`；`text.ReplayCacheKey` 与 `task/application/replay_contracts.go:52` 重复；`TextReplayResult` 归 task 后旧函数保留范围。
8. **usage**：`wire_usage.go:106-112` 非 Claude 的 `input-cacheRead` 对 Gemini `promptTokenCount` 是否含缓存的影响；多 payload 合并时后者覆盖 vs `mergeUsagePayload` base 优先；`StreamUsageOptionRejectedResponse` 的具体状态码/文本白名单（`task_stream.go:93-99`）——该自动重试改变后续 usage 记账。
9. **无生产调用点的旧导出**：`ParseTextEventStream`/`NewStreamingTextDeltaParser`/`StreamingTextDelta`/`ExtractTextPayload`/`StreamContentText`/`FirstRawString`、`ProjectProviderUsage`、`ReasoningPassback`/`DecodeReasoningPassback`/`CanonicalAssistantReasoning`、`IsAgentParallelToolCallsCompatibilityError`、`ImageDimensionGCD`/`IsAutomaticVideoResolution`（`video_options.go:64-95`）——测试/外部/已废弃，绿地不默认全保留。
10. **`publisher`/流式顺序**：append 持锁阻塞流回调、双 publisher 跨 kind 无序；PR13 只给 `1000 条/24h/7d/750ms/15s`，未覆盖 2KiB/500ms 批量阈值；绿地写入失败的可观测与跨 kind 顺序需定。
11. **geminicache 运维**：上游 `cachedContents.create` 是否接受仅 system/tools/toolConfig 无 contents；2048/4096 是否与 Google 真实最小值一致；10s 租约不续期/慢库是否可接受；`Coordinator` 是否必需；自定义头集合是否静态（含每请求变化头会让键每请求变化）；过期行/孤儿清理；无盐 `sha256(APIKey)` 是否改 HMAC；缓存管理 HTTP 是否应计入调用观测；404 分类器是否要求可解析 JSON+`error.status=="NOT_FOUND"`；`Warn` 无指标/`acquire` 压平错误类别。
12. **能力归一 owner**：`ChannelModel.CapabilityConfigJSON json:"-"` → `logicalmodel.StateChannelWire` 手工包装；`channeladmin/api` 应返回什么形状的已归一能力；`protocol.Registry` 是值注入还是端口；`videoprocessing/channel_models.go:28` 的 `Normalizer func()` 取消后由谁归一。
13. **`video.go` 路由边界**：`RunWithPolicy` 仅测试调用；`VideoRuntime` 在 `bootstrap/generation_runtime.go:106,186` 的实际路径与声明式插件如何共存；哪些接口/渠道仍走旧手写分支；`transport/video_request.go` 的角色推断（`image.Role`+`videoStartFrameNodeId`/`videoEndFrameNodeId`+`videoEditOperation`+数组位置）与 GEN-01 `ReferenceInput{Kind,Role,ID}` 的替换边界；`legacymedia` 13 文件无角色字段，旧首尾帧推导不在该包（`provider-legacy-notes.md` §6），需与 `generation`/`task` 作者对齐。
14. **像素/比例容差**：Ark 像素夹取、Grok 比例吸附、即梦面积区间/尺寸不传，是否与 `generation` 的 2.5% 像素漂移容差及 GEN 规则统一；未知分辨率/比例/尺寸静默不传（fail-open 式降级）是否改显式报错。
15. **旧凭证/日志**：`DecodeDataURLMedia` 无大小上限/不解 URL-safe base64；`SafeLogError` 之外 `RequestObservation.Body` 的截断责任；`geminicache` 自定义头不落库但参与 key；`interface.go` 的 `DiscoveryConfig.Headers` 脱敏。

### 8.2 圣经 vs 旧码冲突（已按圣经记 🛠️）

- **回退链必须删**：旧 `text/task.go` 的 `default → RunLegacyTextTask` 与 `404/405/501 → Chat` 由 `distilled/02:78`、`greenfield/04:70` 判退役；旧额外交付的 `LegacyConfig` 思考默认（`wire.go:390-412`）与“未知/空接口→Responses”（`wire_context.go:54-56`）同属隐式兜底家族，需按 fail-closed 评审，不能以“旧仓如此”恢复。
- **provider 不再依赖 generation 内部 / task / logicalmodel**：旧 59+2+2 条 import 与 02 图的“绿地推荐方向”（`02-domain-connection-map.md:141`）冲突，新仓只经 `protocol/api` + 注入 `Fetch`；旧 `errors.go` 别名、`capability_normalization.go` 桥、`generation_ports.go` 全部不迁。
- **错误截断 64KB/脱敏前移**：PR13 04 §1.3 是绿地硬要求，旧码在 `generation.ErrorDetail`（1500 rune）与 `provider.SafeLogError`（500 rune）截断且 `HTTPError.Body` 可到 64MB——是改判点，不是可选优化。
- **能力缺失 fail-closed**：PR13 04 §1.4（及验收）明确未知模型/缺失 capability profile 必须显式报错（`generation` 域 `task_capability.go:518-524` 的 fail-open 被点名）；provider 侧 `image_openai.go` 隐式 OpenAI 兜底、`image_grok.go` 未知比例/分辨率静默不传、`video_options.go` 未知值静默降级必须改显式错误或能力声明。
- **`transport` 文件里的大部分不是 transport**：`greenfield/04 §1.3` 要求 transport 只经中性 `Fetch` 执行 `RequestSpec`（响应 64MB、超时 5m、错误 64KB、安全头剥离与敏感词脱敏）；旧 `config.go`/`capability.go`/`style.go`/`call_log.go`/`hydration.go`/`generation_ports.go`/`video*.go` 均与这一定义冲突，按 §7 拆走。
- **四轴 vs 旧目录**：PR13 的 `provider/{text,image,video,audio}` 是目标形状；旧 `legacymedia/`、`transport/` 承载的图片/视频/音频能力按轴拆，不保留旧“手写执行器”形态；`videoprocessing`/`bailian`/`geminicache` 在圣经无落点，不得写成“已覆盖”。

### 8.3 legacy-main 对照（`legacy-main@e86c28e64`）

- 00 §3.1 与实测：`legacy-main/backend/internal/provider` 只有 **3 个 Go 文件**：`interface.go`、`registry.go`、`bailian/discovery.go`（顶层非测试 2 个 + bailian 1 个），**没有** pr10 的 `text/`、`transport/`、`legacymedia/`、`videoprocessing/`、`text/geminicache/`。因此本 L1 的 text/transport/media/缓存/处理结论只能以 pr10@1b8377ae5 为准；不能用 legacy-main 的“缺失”反推旧业务不存在，也不能把 legacy-main 行号当 pr10 证据。
- 可对照的只有：`legacy-main` 的模型目录补全插件（`ModelCatalogPlugin` + 全局 `Register`/`MatchProvider` + bailian 静态目录）与 pr10 `interface.go`/`registry.go`/`bailian/discovery.go` 三个同名文件；是否同一实现、开关与模型清单是否一致，需按两仓文件对比（❓）。`legacy-main` 的 `provider` 与 pr10 `text/transport` 等没有可比坐标。

### 8.4 证据缺口 / 工具备注

- `_inventory/` 现有四份 provider notes：`provider-legacy-notes.md`（`legacymedia/` 13 文件，另含与 transport/generation 的交叉说明）、`provider-transport-notes.md`（transport/bailian/videoprocessing 9 文件）、`provider-text-b-notes.md`（text 14 文件）、`provider-gemini-notes.md`（geminicache 7 文件）。顶层 12 与 text 其余 14 的证据来自各自 L2（已逐篇抽取 §2/§5）。`legacymedia` notes 补记：13 文件全部 import `generation`；全 provider 子树共 56 个非测试文件 import `generation`（legacymedia 13 + transport 11 + text 18 + 顶层 7 + videoprocessing 4 + geminicache 3），与 `import-edges.tsv` 顶层 56 + polling 3 的 59 条口径一致。
- 跨 notes 口径核对：`provider-legacy-notes` 的“56 个非测试文件 import generation”与 `import-edges.tsv` 的“59 条边（顶层 56 + `generation/polling` 3）”不矛盾（边/文件口径差异，polling 为 3 个文件）；现有 L2/notes 之间未发现其他硬矛盾。若汇总时发现某篇 L2 与本文不一致，应以逐文件 L2 的 `file:line` 为准并回报主控，不在本文静默选边。
- `bailian`、`geminicache`、`videoprocessing` 无 PR13 蒸馏/裁决命中；`bailian` 无测试、`geminicache` 仅 httptest 假响应、`videoprocessing` 的测试点来自 `runtime_test.go` 与 bootstrap 别名测试，上游真实约束未验证（❓）。
- 行数口径：`source-files.tsv` 9,398 是非空行；PR13 `distilled/02` 10,080 是含空行物理行（口径差，非漏文件，README 已说明）。
- 本 L1 只汇总现有 L2/notes，不改任何 L2/源码/圣经/其他 L1；`_inventory/provider-files.tsv` 逐行 `relpath` 与 `source-files.tsv` 的 provider 76 行一致（见该表表头与校验）。
