# L1 · generation（capability/generation）

> 映射：`internal/generation`（含 `polling/`、`imageop/`）+ creationplatform 的载荷/操作推导 → `capability/generation` ｜ 旧源码：`backend/internal/generation/**`（49 文件 / 8,228 非空行）｜ 基线：pr10@1b8377ae5 ｜ 圣经：PR13 `docs/greenfield/04-slice2-w1bc-spec.md` §1.4、`docs/greenfield/05-gen2-impact-and-legacy-distillation.md`、`docs/distilled/02-task-generation-models.md`、`docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md` §3.2

## 0. 结论卡

- **它是什么**：旧“生成引擎”包——把渠道模型能力声明收敛成可路由/可报价的规格，校验任务输入与参考素材，推导图片/视频操作名，冻结提交参数；并通过声明式协议适配器完成 create→poll→result、分离式排队回查、断点恢复、取消对账、结果下载与错误分类。旧包同时还是 task/provider 之间的执行编排宿主。
- **它不是什么**：不是任务状态机/控制面（`tasks`、`task_control_bindings`、幂等、计费在 `task`/`billing`）；不是协议传输层（`protocol` 只做纯翻译，旧 `provider/transport` 才发 HTTP）；不持有 SQL 表（旧包无 `database/sql`、无 repository 直连，只经注入端口）。
- **最重要的不变量**：① 轮询 `30s` 间隔 / `1h` 超时 / miss·malformed·download 各 `3` 次；非视频 `2500ms` / `MaxNotFoundMisses=1`；分离轮询最长 `48h`、队列延迟 `15s→30s→1m→2m`。② 图像像素/比例漂移容差 `2.5%`（旧实现是比例叉积公式，greenfield 是宽/高/面积三向相对差——❓见 §8）。③ 显式预设 `(tier, ratio) → (W,H,size)`，缺失/不匹配即拒，不猜。④ 幂等 create 最多 `3` 次且仅 429/5xx/瞬态、退避 `max(n*10s, Retry-After)`；恢复时 `ProviderRequestID != ""` 跳过 create 直接 poll。⑤ 只有“明确 4xx 且非 408/425/429”才能判 `ProviderRejectedSubmission`，其余计费走 uncertain。
- **最危险的旧病**：能力缺失 **fail-open**（`task_capability.go:518-524`、`:199-201`、`:368`、`:396`；`task_capability_image.go:46-50`；`capability_spec.go:52`；`types.go:360`）；角色盲的视频操作推导（`media_operation.go:20-45`）；进程内阻塞轮询（`polling/poll.go:105-200`）与 `context.WithValue` 传依赖/Effects（`execution_context.go`）；全局可变协议注册表 + 读环境/磁盘（`registry.go`）；HTTP/凭据/签名混入领域（`protocol_auth.go`、`protocol_runtime.go`、`protocol_result.go`）。
- **第一优先落地切片**：`submission`（能力规格匹配、fail-closed、冻结快照）→ `reference`+`operation`（GEN-01/02/03）→ `polling`（持久状态机）→ `store`（能力快照缓存）→ `api/surface`（只读契约）。greenfield 当前已落这五个子包，缺 `surface/http`（见 §7）。

## 1. 业务域与边界（Purpose & boundary）

**为谁解决什么问题**：为 `task` 的提交前校验/冻结与执行期轮询提供无状态的“生成规则”；为 `logicalmodel` 的路由/报价提供能力规格与操作名；为 `channeladmin` 提供能力配置的默认/校验规则；为 `provider`/`protocol` 提供参考引用与请求语义（旧实现还直接执行）。

**入口**：
- 旧入口 1：`task` worker 调 `Engine.Execute`（`backend/cmd/server/bootstrap/task_worker.go:41`）→ prompt/config/style/preflight/validate/hydrate→`RunMode`。
- 旧入口 2：`logicalmodel` 的 `TaskValidator` 适配（`backend/internal/logicalmodel/runtime_bridge.go:74-96`）在路由/报价前做输入能力校验（`runtime_attempts.go:311,450`、`runtime_quote.go:31`）。
- 旧入口 3：`channeladmin` 保存/归一能力（14 个文件 import generation）、`logicalmodel` 构建 `CapabilitySpec`（`runtime_catalog.go:122,183`、`source.go:156`）、`canvas`/`workbench` 调操作推导与规格投影。
- 旧入口 4：`provider/transport` 的视频轮询（`video.go:86,202,288`）与错误/进度/取消映射。

**子域分工（旧文件）**：
1. **能力规格与校验**（约 30 文件）：`capability_*.go`、`task_capability*.go`、`types.go`——目录、默认、归一、阈值、图片参数袋、尺寸预设、视图、保存期校验、任务准入。
2. **执行与协议 runtime**（约 15 文件）：`engine.go`、`deps.go`、`execution_context.go`、`protocol_*.go`、`registry.go`、`cancellation.go`、`progress.go`、`errors.go`、`resource_placeholders.go`、`agent_placeholders.go`、`text_streaming.go`、`workflow_*.go`。
3. **轮询**：`polling/poll.go`、`polling/errors.go`、平台 `transport_*.go`。
4. **操作推导**：`operation.go`、`imageop/operation.go`、`media_operation.go`；旧 CP 的 `creationplatform/operation.go`（`DeriveVideoOperation`、`ReferenceGroupKey`）与 `references.go`（`NormalizeReferenceRole`、`ReferencesFromTaskInput`）是 GEN-01/02/03 的历史对照，不属于本域文件但业务要并回。
5. **端口与桥**：`deps.go`、`submission.go`、`terminal_error.go`、`workflow_runner.go`。

## 2. 业务对象、术语与不变量（Domain model）

### 2.1 核心对象

- **`Input`**（`types.go:24-44`）：一次生成的最小输入——`mode`（text/image/video/audio）、`prompt`、`config`、三类参考媒体、文本历史、`mask`、`metadata`、`AgentRequests`、`TextOptions`、运行时 capability/回调字段（`json:"-"`）。
- **`Config`**（`types.go:77-114`）：渠道/模型/协议/凭据/媒体传输/生成参数/工作流字段/能力配置的混合体。
- **`ModelCapabilityConfig`**（`types.go:152-158`）：渠道模型能力的持久化形状——`Text`/`Image`/`Video` + `MediaTransport` + `Version`；`CapabilitySpec`（`capability_spec.go:21-29`）是给路由/准入/报价用的投影（`operations/inputs/options/imageSize/imageParameters`）。
- **`ReferenceInput{Kind, Role, ID}`**（greenfield 新合同，旧仓无）：`Kind ∈ image|video|audio`，`Role` 归一为 `first_frame`/`last_frame`/其余原样；`ReferenceGroupKey` 把 kind 映射到任务输入的 `referenceImages/referenceVideos/referenceAudios`。
- **`Media`**（`types.go:126-140`）：`ID/Name/Type/DataURL/URL/StorageKey/Role/SlotKey/MimeType/Bytes/Width/Height/DurationMs`。
- **`PollState`**（greenfield `api/contract.go`）：`Capability/Declarative/ProviderRequestID/Status/Done/Attempts/NotFoundMisses/MalformedResponses/Max*/Interval/Timeout/StartedAt/NextPollAt`——把旧循环里的所有可变计数变成可持久化快照。
- **`FrozenSubmission`**（greenfield）：`Capability/Model/Operation/Resolution/Width/Height/PixelCount/References/Options/Spec/CapabilityVersion/Fingerprint`——提交时冻结，后续改目录不影响已提交任务。

### 2.2 硬阈值与公式（证据）

| 规则 | 数值/语义 | 证据 |
|---|---|---|
| 轮询默认 | 间隔 `30s`；无 deadline 时总超时 `1h`；`MaxNotFoundMisses=3`、`MaxMalformedResponses=3`、`MaxDownloadTries=3` | `polling/poll.go:16-20,54-75`；`protocol_result.go:59-84` |
| 非视频声明式轮询 | `2500ms`、`MaxNotFoundMisses=1`、`MaxDownloadTries=3`、`RetryTransient=false`，瞬态限额 `CANVAS_ASYNC_POLL_TRANSIENT_RETRIES`（默认 0，上限 10） | `protocol_result.go:76-83`、`protocol_runtime.go:22-31` |
| 分离式回查 | 最长 `48h`；基础延迟 `15s`；`queueAhead>20→30s`、`>100→1m`、`>500→2m`；记录 nextPollAt=now+15s | `protocol_result.go:19-57`、`protocol_runtime.go:512-517` |
| 下载/HTTP 兜底 | 出站 HTTP 超时 `5m`、响应上限 `64MiB`；视频结果下载最多 `3` 次；非视频媒体下载另 3 次、间隔 1s/2s | `protocol_result.go:19-25,224-312` |
| 幂等 create | `IdempotentCreateMaxAttempts=3`；仅 HTTP 429/≥500 或瞬态传输错误重试；退避 `max(attempt*10s, Retry-After)`；仅 `Manifest.IdempotentCreate` | `protocol_runtime.go:284-326` |
| 图像漂移 | 旧：`|W*h−H*w|*1000 > h*w*25`（比例叉积 2.5%）；greenfield：宽、高、面积各自相对预设 ≤ `2.5% + 1e-12` | `capability_validate_image.go:155-162`；greenfield `submission/internal/submission.go` `withinTolerance` |
| 视频比例 | 精确匹配或 `WxH` 比值与声明比例误差 `<1%` | `capability_rules.go:194-231` |
| 图片预设边界（legacy） | 长边 `≤3840`、长短边比 `≤3:1`、像素 `[655360, 8294400]`；预设比例 `≤100000`、tier `1k/1.5k/2k/4k` | `capability_validate_image.go:77-170` |
| GPT-image-2 自定义尺寸 | 宽高均为 `16` 倍数、长边 `≤3840`、比例 `≤3:1`、像素 `[655360, 8294400]` | `task_capability_image.go:433-489` |
| 文本能力 | 上下文 `[4096, 10000000]`；最大输出 `[256,1000000]` 且 `<` 上下文；提示词 `1–1000000`；引用 `0–100` | `capability_rules.go:29-49` |
| 图片能力 | `PromptMaxChars 1–1000000`；`MaxImages 0–100`；`MaxOutputs 1–100`；默认 `16 图/30MB/32000 字符/15 张` | `capability_validate_image.go:44-55`；`capability_defaults.go:16-25` |
| 视频能力 | 时长 range `1–3600s`/enum `≤100` 个；`MinImages≤MaxImages`、`≤100`；处理源时长默认 `180s`、FPS 可选 `15–120`（1–16 个） | `capability_rules.go:51-106`；`capability_validate_video.go:20-59` |
| 文本/默认视频 | 文本默认 `128000` 上下文/`16384` 输出/streaming=true；视频默认 `1–15s` 步长 1 默认 6、`480p..2160p` 默认 `720p`、9 图/30MB | `capability_defaults.go:156-171` |
| 媒体默认上传上限 | OpenAI 图片 1K/2K/4K 预设；Kemei 3 档 × 8 比例精确像素；Ark/NewAPI 3 视频/3 音频、视频 200MB/15s、音频 15MB/15s | `capability_defaults.go:31-79,179-220`；`capability_kemei.go:8-26` |
| 音频目录 | OpenAI 13 音色/6 格式；豆包 4 格式、默认 `zh_female_shuangkuaisisi_moon_bigtts`；语速 `0.25–4` 步长 `0.05` | `capability_catalog.go:145-150` |
| 进度 | `progress/percent/percentage/completion` 等键，深度 ≤8，值 `0–100`，未带 `%` 且 `0<v<1` 时 ×100，四舍五入 | `progress.go:10-112` |
| 超长提示词 | 按 UTF-8 runes 计、不自动截断；Grok 图片按字节 `8000`；视频默认 `8000` runes | `task_capability.go:444-476`；`task_capability_image.go:90-109` |

### 2.3 状态/枚举语义

- **协议状态**：`pending/processing/succeeded/failed/cancelled`（`protocol.Status`）；`succeeded/`无输出→`ErrProtocolResultNotReady`；`failed/cancelled`→`TerminalError` 终态；未知状态在一次性查询时显式报错（`protocol_runtime.go:408-436`）。
- **取消结果**：`pending/confirmed/succeeded/failed`；`confirmed|failed → refund`、`succeeded → settle`、`pending → wait`（`cancellation.go:22-27`；`provider/cancellation.go:22-30`）。
- **提交判定**：`ProviderRejectedSubmission` 仅对其余 4xx 为真；408/425/429/5xx/非 HTTP 全 false（`submission.go:10-27`）。
- **轮询计数**：malformed 与 notFound 互斥计数、互相清零；成功查询清零全部；`Retrying` 仅首次进入重试通知一次，恢复通知一次（`polling/poll.go:105-177`）。

## 3. 文件地图（按角色聚类，覆盖 49 文件）

### 3.1 能力规格/校验/任务准入（30）

| 角色 | 文件（L2） |
|---|---|
| 类型与基础归一 | [types.go](../L2/generation/types.go.md)、[errors.go](../L2/generation/errors.go.md)、[capability_argument.go](../L2/generation/capability_argument.go.md) |
| 目录与默认 | [capability_catalog.go](../L2/generation/capability_catalog.go.md)、[capability_defaults.go](../L2/generation/capability_defaults.go.md)、[capability_kemei.go](../L2/generation/capability_kemei.go.md) |
| 规格投影/匹配 | [capability_spec.go](../L2/generation/capability_spec.go.md)、[capability_match.go](../L2/generation/capability_match.go.md)、[capability_view.go](../L2/generation/capability_view.go.md)、[capability_normalize_spec.go](../L2/generation/capability_normalize_spec.go.md) |
| 能力配置归一/校验 | [capability_normalize.go](../L2/generation/capability_normalize.go.md)、[capability_rules.go](../L2/generation/capability_rules.go.md)、[capability_validate_image.go](../L2/generation/capability_validate_image.go.md)、[capability_validate_video.go](../L2/generation/capability_validate_video.go.md) |
| 图片参数袋/尺寸 | [capability_image_admission.go](../L2/generation/capability_image_admission.go.md)、[capability_image_config.go](../L2/generation/capability_image_config.go.md)、[capability_image_parameters.go](../L2/generation/capability_image_parameters.go.md)、[capability_image_size.go](../L2/generation/capability_image_size.go.md)、[capability_legacy_request.go](../L2/generation/capability_legacy_request.go.md) |
| AutoDL 特例 | [capability_screen_spec.go](../L2/generation/capability_screen_spec.go.md)、[capability_screen_apply.go](../L2/generation/capability_screen_apply.go.md) |
| 任务边界准入 | [task_capability.go](../L2/generation/task_capability.go.md)、[task_capability_image.go](../L2/generation/task_capability_image.go.md)、[task_capability_video.go](../L2/generation/task_capability_video.go.md) |

> 这一簇是旧包最值得保留也最需要重写的部分：阈值/匹配/预设是业务精度；`TaskValidator` 的宿主回调与 fail-open 是病灶。**god 文件**：`capability_rules.go`（407 行，阈值+特例+旧投影+表）、`task_capability.go`（548 行，6 条分派路径）、`capability_catalog.go`（278 行，选项+音色数据）。

### 3.2 执行编排与协议 runtime（15）

| 角色 | 文件（L2） |
|---|---|
| 编排入口 | [engine.go](../L2/generation/engine.go.md)、[deps.go](../L2/generation/deps.go.md)、[execution_context.go](../L2/generation/execution_context.go.md)、[doc.go](../L2/generation/doc.go.md) |
| 协议执行 | [protocol_runtime.go](../L2/generation/protocol_runtime.go.md)、[protocol_request.go](../L2/generation/protocol_request.go.md)、[protocol_result.go](../L2/generation/protocol_result.go.md)、[protocol_auth.go](../L2/generation/protocol_auth.go.md) |
| 注册与取消 | [registry.go](../L2/generation/registry.go.md)、[cancellation.go](../L2/generation/cancellation.go.md) |
| 结果/错误/进度 | [progress.go](../L2/generation/progress.go.md)、[submission.go](../L2/generation/submission.go.md)、[terminal_error.go](../L2/generation/terminal_error.go.md) |
| 占位/流式/工作流桥 | [resource_placeholders.go](../L2/generation/resource_placeholders.go.md)、[agent_placeholders.go](../L2/generation/agent_placeholders.go.md)、[text_streaming.go](../L2/generation/text_streaming.go.md)、[workflow_field.go](../L2/generation/workflow_field.go.md)、[workflow_runner.go](../L2/generation/workflow_runner.go.md) |

> 全部应视为“从 generation 迁出”的候选：HTTP/凭据/签名/下载/取消 → `capability/provider`；调度/恢复/进度/终态/流式持久化 → `capability/task`；工作流（RunningHub）不在 W1，延后/退役。

### 3.3 轮询与操作推导（6）

| 角色 | 文件（L2） |
|---|---|
| 轮询核心 | [polling/poll.go](../L2/generation/polling/poll.go.md)、[polling/errors.go](../L2/generation/polling/errors.go.md) |
| 平台传输分类 | [polling/transport_other.go](../L2/generation/polling/transport_other.go.md)、[polling/transport_windows.go](../L2/generation/polling/transport_windows.go.md) |
| 操作推导 | [operation.go](../L2/generation/operation.go.md)、[imageop/operation.go](../L2/generation/imageop/operation.go.md)、[media_operation.go](../L2/generation/media_operation.go.md) |

> 轮询是旧包中**最应该保留数值、最应该重写承载**的一块；操作推导是 GEN-01/02/03 的改判重点，旧 generation 只有角色盲的 `SelectVideoOperation`，`DeriveVideoOperation`/`ParseTaskReferences`/`ReferenceGroupKey` 在旧 CP（`creationplatform/operation.go:19-66`、`references.go:151-205`）。

## 4. 主要业务流程

### 4.1 渠道模型能力保存/归一（管理端）

`channeladmin` 保存 `capability_config_json` → `generation.DecodeModelCapabilityConfig`（空值 = 未声明）→ `NormalizeModelCapabilityConfigWith` 按 capability：
① text：补 streaming/128000/16384→`ValidateTextCapabilityConfig`→宿主 `NormalizeThinking`；
② image：有 registry 图片参数合同→`ResolveImageCapabilityParameters`（导入旧字段→参数表→投影旧字段）/否则旧 quality→resolution 投影+`ResolutionUsesQuality`+补缺失预设→`ValidateImageCapabilityConfig`（2.5% 漂移等）→默认档位×比例校验；
③ video：Agnes/autodl 特例 →`ValidateVideoCapabilityConfig`（引用/时长/默认值/操作/处理配置）。
（证据：`capability_normalize.go:20-127`、`capability_image_config.go`、`capability_validate_image.go`、`capability_validate_video.go`、`capability_rules.go`。）

**投影到路由/报价**：`CapabilitySpecFromModelCapabilityConfig`（`capability_spec.go:49-169`）把 profile 投影为 `CapabilitySpec`；`logicalmodel/runtime_catalog.go:122,183`、`source.go:156`、`task/application/creation_system_selection.go:53` 消费；`logicalmodel/runtime_bridge.go:47-56` 归一/解码规格。

**失败路径**：未知能力/缺子配置→`BadAuthRequest`（`capability_spec.go:55-80`）；归一失败→字符串 400；但 `NormalizeModelCapabilityConfigWith` 对未知 capability 返回 `nil,nil`（fail-open，需改）。

### 4.2 任务提交/预检（旧 `TaskValidator`）

触发：`logicalmodel` 在选路/报价前调 `s.validateTaskCapability(input)`（`runtime_attempts.go:311,450`、`runtime_quote.go:31`、`runtime_bridge.go:86-96`）→`TaskValidator.ValidateTaskCapability(raw)`（`task_capability.go:96-117`）：
1. 严格单 JSON 对象（尾随内容拒绝，但反序列化失败被 `return nil` 吞掉，`:197-203`）。
2. `mode=text`：`ValidateThinking(level)`→`CapabilityArgumentError("thinkingLevel")`；`ValidateTextTaskReferences`（workflow 接口或仅有图/视频限制；系统渠道查 profile；无 profile 用空引用限制，`:344-402`）。
3. 非 text/image/video/audio：直接放行（`:217-221`）。
4. workflow 接口：只校验提示词长度+`ValidateWorkflow`（`:223-233`）。
5. `audio`：直接放行（`:235-241`）。
6. 渠道 ID 优先 `Config.ChannelID`，否则从 BaseURL 反推 `SystemChannelIDFromBaseURL`（`:131-185,243-255`）；空→自定义渠道分支→**视频缺 profile 且非 Agnes 直接 `return nil`（:`518-524`）**、Agnes 用默认、图片用默认并信任输入里的 `CapabilityConfig`（`:478-514`）。
7. 系统渠道：`Lookup(channelID, ChannelModelKey(config))`→失败“当前系统渠道模型未配置或已停用”；image→`validateManagedImage`（归一→补预设→`validateImageTaskWithResolvedSize`）；video→decode/normalize→`ApplyAutoDLVideoScreenSpec`+`ApplyFixedVideoResolution`→`ValidateVideoTask`（`:257-342`）。
8. 校验可回写 size/参数（`validateImageTaskWithResolvedSize`、`validateManagedVideo`）——**失败时也返回被修改的输入**（`:110-115`）。

**失败路径**：任何缺 profile/未知模型/反序列化失败/无渠道都可能被放行（见 §6）。PR13 锁定：全部改 fail-closed，返回 `ErrCapabilityUnsupported`/`ErrCapabilityUnavailable`。

### 4.3 操作推导与参考解析（GEN-01/02/03）

**旧 generation**：只有 `DeriveImageOperation(imageCount)`（`operation.go:7`、`imageop/operation.go:9-14`）和 `SelectVideoOperation(operations, defaultOperation, images, videos, audios)`（`media_operation.go:20-45`，角色盲）；`task_capability_video.go:153-167` 又内嵌一份“有图→image_to_video 否则 DefaultOperation”的默认推导；`ProtocolImageReferences` 用 metadata 的 `videoStartFrameNodeId/videoEndFrameNodeId` 传首尾帧提示（`protocol_request.go:271-287`）。
**旧 CP 的对照**（不在 L2）：`DeriveVideoOperation([]ReferenceResource)`：有视频/非首尾帧图→`reference_to_video`；仅首/尾帧→`image_to_video`；仅音频→`audio_to_video`；无→`text_to_video`（`creationplatform/operation.go:40-66`）；`ReferenceGroupKey(kind)`（`:19-30`）；`NormalizeReferenceRole`（`first-frame/first_frame→first_frame`、`last-frame/last_frame→last_frame`，`references.go:151-160`）；`ReferencesFromTaskInput` 读 `referenceImages/Videos/Audios`+`mask`（`references.go:177-205`）。
**绿地新合同**（PR13 04 §1.4、decommission §3.2）：
- `DeriveVideoOperation(refs []ReferenceInput, allowed []string) (string, error)`：严格区分 `first_frame`/`last_frame`/`reference`；首尾帧→`image_to_video`、普通参考图/视频→`reference_to_video`、仅音频→`audio_to_video`、无参考→`text_to_video`；不在 `allowed` 或 profile 为空→显式错误（greenfield `operation` 已有负例测试）。
- `ParseTaskReferences(raw json.RawMessage) ([]ReferenceInput, error)`、`NormalizeReferenceRole`、`ReferenceGroupKey(ReferenceInput) string`。
- 旧实现必须标 🛠️：`SelectVideoOperation` 不再作为公开合同（只可作内部实现）；`task_capability_video` 的默认操作分支与 `media_operation` 的候选选择应被 GEN-01 取代。

### 4.4 声明式 create → poll → result（旧执行主链）

1. `Engine.Execute`：decode → preparePrompt/ResolveConfig → text 能力/流式 → workflow 分支 → style → `ValidatePreFlight` → 能力校验（恢复跳过水合）→`RunMode`（`engine.go:66-105`）。
2. `RunMode`：非 legacy 且 adapter 为声明式→`RunProtocolAdapterTaskWithPolicy`（`engine.go:132-144`）。
3. 若 `resumedProviderRequestID != ""`：不 create，直接把该 ID 作为 taskID 进入 poll（detached 时 `InitialDelay=0`）（`protocol_runtime.go:92-108`）。
4. create：`PrepareProtocolCreateRequest` 注入 `idempotencyKey`（submissionKey 或 UUID）、按 adapter 上传参考素材、`BuildCreate`、传输约束校验；`ExecuteIdempotentProtocolCreate`（最多 3 次）→`ParseProtocolCreateResult`（`TaskID` 可从 `id/task_id/taskId/request_id/name`+`data` 抽）。
5. 结果分支：failed/cancelled→`TerminalError`+`RecordTerminalFailure`；succeeded→即时收口（有 Poll 且未就绪则转轮询）；无 taskID→报错；detached→记录 `nextPollAt=now+15s` 并返回 `StatePendingError{Detached,Stage,PollDelay}`；否则拿到 taskID。
6. poll：`polling.Run` 循环 `BuildPoll→执行→ParsePoll`；succeeded→结果收口（`ErrProtocolResultNotReady` 且宽限内继续等）；failed/cancelled→终态失败；detached→pending（带 stage/queueAhead）；其他→继续。计数/退避见 §2.2。
7. 结果：`FinishProtocolAdapterResult`：有输出→`FinishProtocolResult`；无输出且有 `ResultEndpoint`→下载清单/二进制（视频走 `polling.Download` 3 次）；JSON 清单→`ParsePoll` 校验；否则包装 dataURL；`FinishProtocolResult`：text→`TextResultOutput`；media→先 `RecoverProtocolMedia`（已接管），否则逐引用下载→`MediaResultOutput`。
8. 失败：`TranslatePollError` 将 HTTP/decode/circuit 适配为 polling 分类；不可重试/计数耗尽/超时→错误；`ProviderRejectedSubmission` 供计费判“明确拒绝”。

### 4.5 分离式排队回查 / 懒惰结果

- `ProtocolDetachedPolling` 要求 adapter `DetachedPolling=true` 且 mode ∈ {video,image}（`protocol_result.go:30-33`）。
- 首次 create 后若未完成：`RecordDetachedProviderTask(ctx, taskID, now+15s)`；返回 `StatePendingError` 携带 stage（截 120 runes）和按 `queueAhead` 计算的 `PollDelay`（`protocol_result.go:35-57`）。
- 任务侧按 `nextPollAt` 回查（旧 `DetachedProviderTaskMaxAge=48h` 限制最大年龄）；结果晚到用 `protocol.LateResultWait` 宽限继续等（PR13 distilled：`LateResultGrace=2m` / 24 次，属 protocol 包）。
- 旧实现把“等待”交给进程内 `polling.Run` + `StatePendingError`；绿地改为 `PollState` 持久化 + `NextPollAt`，由 task worker 调度。

### 4.6 取消与对账

`SupportsCancellation`：内置（Gemini Veo、Volcengine Ark 视频）或声明式 `DetachedPolling && Cancel!="" && Poll!=""`（`cancellation.go:29-51`）→`CancelProviderTask`（内置硬编码/声明式 `BuildCancel`）→`QueryProviderCancellation`（内置 Gemini/Ark 查询或声明式 `BuildPoll+ParsePoll`）→映射 `pending/confirmed/succeeded/failed`→`provider.CancellationActionFor`：confirmed/failed→Refund、succeeded→Settle、其余→Wait（`provider/cancellation.go:22-30`）。
**绿地**：取消动作全部走 `protocol.Adapter`（provider 实现）；`task/application/provider_cancellation` 负责调度与计费裁定；generation 不认具体协议。

### 4.7 错误/进度/预算边界

- `HTTPError` 文案矩阵（524 特殊提示、400/422 附明细、401/403 语音资源开通提示、402/404/408/429/5xx）；`ErrorDetail` 敏感词过滤+1500 runes；`PayloadErrorCategory` 归类；多帧 JSON 业务失败识别（`errors.go`）。
- 进度：`ProgressFromResponse` 从响应猜键（0–100，分数→百分）→`Engine.SyncProgress`→`TaskProgress`（`progress.go`）；provider transport 观测后调用（`bootstrap/provider_transport_effects.go:58`）。
- 提交失败：`ProviderRejectedSubmission`（`submission.go`）供 task/billing 做退款 vs uncertain；仅非 408/425/429 的 4xx 可视为明确拒绝。
- 恢复：`ExecutionProviderRequestID` 优先恢复 ID；`SubmissionKey`/幂等键；`RecordDetachedProviderTask` 缺失时静默成功（旧病）。

## 5. 包与包之间的连接（Connections）

### 5.1 入边（谁调用 generation）

| 来源域 | 契约/调用点 | 说明 |
|---|---|---|
| `task` | `task_worker.go:41` `Engine.Execute(ExecuteRequest{...})`；`task/application/generation_ports.go` 实现进度/生命周期/持久化端口；`execution.go:82-84`、`media_storage.go:137`、`worker_result.go`、`provider_recovery.go`、`video_poll_policy.go` | 旧任务 worker 是生成执行的总入口；generation 的 `TaskLifecycleHook/BillingHooks/MediaPersister` 由 task 实现 |
| `logicalmodel` | `runtime_bridge.go:74-96`（`TaskValidator{Lookup: repo.ChannelModelByKey,...}`）；`runtime_catalog.go:122,183`、`source.go:156`（`CapabilitySpecFromModelCapabilityConfig`）；`runtime_bridge.go:47-56`（`Normalize/DecodeCapabilitySpec`）；`quote.go:431,528`（`DeriveImageOperation`） | 路由/报价依赖 generation 的能力规格、操作名与入参校验；旧 `Lookup` 让 generation 回调查 `channel_models` |
| `channeladmin` | 14 个文件 import generation：`runtime_adapters.go:41-54`（`CatalogFetcher` 用 Engine 抓目录）、`runtime_capability.go`、`runtime_projection.go`、`models.go`、`media_transport_read.go`、`types.go` 等 | 管理端能力默认/归一/校验/投影；能力 JSON 存 `channel_models.capability_config_json` |
| `provider` | 56 个文件 import generation：`transport/generation_ports.go`（Config/Media/Capability 校验端口实现）、`transport/client.go:139`、`transport/video.go`、`text/*`、`legacymedia/*`、`cancellation.go:22-30` | **反向依赖**：provider 适配器读 generation 的 `Input/Config/ModelCapabilityConfig`、调用 `CapabilitySpec/ApplyChannelCapabilityDefaults/ProgressFromResponse` 等 |
| `taskadapters` | `lifecycle/hosts.go`、`media/provider.go`、`terminal/terminal.go`、`worker/host.go:66` | 实现生命周期/终态识别/媒体端口 |
| `creationplatform`（待拆） | `application/application_projection.go:46`（`ResolveResourcePlaceholders`）、`generation_runtime_rules.go` | 旧 `PlatformSubmission`/`GenerationRuntime` 待拆除；其 `DeriveVideoOperation/ReferenceGroupKey/ReferencesFromTaskInput` 业务并入 generation（GEN-01/02/03） |
| `canvas`/`drama`/`workbench` | `canvas/agentadapter/runops/video.go:44,64`、`runops/projection.go:72`、`mediaflow/media_support.go:209`、`media_defaults.go:62`；`drama/application_models.go:155`；`workbench/tasks.go` 等 | 消费操作推导、能力规格、默认值、尺寸校验 |

### 5.2 出边（generation 依赖谁）

- `protocol`（17 个文件）：`Adapter/Registry/GenerationRequest/RequestSpec/Result/ImageParameter/Status/Manifest*`——generation 的全部协议/轮询状态语义来自 protocol。
- `outbound`（4）：`ValidateOutboundURL`、`ApplyOutboundHeaders`、`OutboundHTTPClient`、`OutboundHeader`（HTTP 兜底/SSRF/脱敏头）。
- `kernel`（24）：`AppError/BadAuthRequest/NewModelError/TruncateRunes/FirstNonEmpty/FirstJSONString/DefaultString` 等。
- `model`（16）：`ChannelInterfaceType` 枚举（大量协议/模型名判断）。
- `redact`（1）：`UserText` 错误脱敏。
- 第三方：`volc-sdk-golang/base`（Volcengine V4 签名）。
- **无 SQL/repository**：imports 里没有 `database/sql`、`repository`、`service`、`app`；端口由注入。

### 5.3 数据所有权与共享载体（旧）

- generation **不拥有表**；它读写的“数据”都在入参/出参：能力配置由 `channeladmin` 存 `channel_models.capability_config_json`；路由规格由 `logicalmodel` 存 `logical_model_revisions.capability_spec_json`；任务输入/输出在 `tasks.input_json/result_json`；文本增量在 `task_text_deltas`；调用日志在 `api_call_logs`（由 provider/task 写）；`provider_request_id` 在 `tasks`/账单。
- 跨界载体：`*generation.Input/Config/ModelCapabilityConfig` 结构体直接跨 task/logicalmodel/channeladmin/provider；`protocol.GenerationRequest` 跨 provider；`CapabilitySpec` 跨 logicalmodel→task；`errors.HTTPError/TerminalError/CancellationOutcome` 跨 provider/task。
- 绿地（PR13 04 §1.4）：`migrations/00008_generation.sql` 仅轻量 `generation_capability_cache`（不可变 profile 缓存）；**无跨域 FK**；冻结快照 `FrozenSubmission` 由 `task` 同事务随任务落库（或 generation cache 只读），不是第二任务真相。

### 5.4 可画入 02 连接图的边

```text
channeladmin --保存/校验能力--> generation(capability spec/validate)
logicalmodel --路由/报价/规格匹配--> generation(capability spec / operation / Freeze)
task --Preflight/冻结/轮询状态机--> generation(submission / reference / operation / polling)
task --参照 profile/缓存--> generation(store)
assembly --注入 Registry/Fetch/Cache--> generation / provider / protocol
generation --纯规则/状态机--> (无 DB、无 HTTP、无全局)
provider --协议翻译/执行/下载/取消--> protocol.Adapter; provider 不再 import generation 类型
```

## 6. 旧实现的架构病灶（反面教材）

1. **能力缺失 fail-open（最高优先）**：`task_capability.go:518-524` 视频缺 profile 且非 Agnes→`return nil`；`:199-203` JSON 反序列化失败→`return nil`；`:360-368` 无渠道且无 profile→放行；`:396` 无 profile 用空引用限制；`task_capability_image.go:46-50` `ValidateImageTask(nil)→nil`；`capability_spec.go:51-54` audio 返回空规格无约束；`types.go:359-362` `ImageParameterSupported(nil)=true`。**为什么不改会怎样**：未知模型/缺 profile/被篡改的 `CapabilityConfig` 都能绕过能力约束执行并可能计费；PR13 04 §1.4 明确要求 `ErrCapabilityUnsupported/ErrCapabilityUnavailable`。✅ 保留校验维度，🛠️ 全部改拒。
2. **god 文件与职责混合**：`task_capability.go`（548 行）是 6 路分派 + 4 个宿主回调 + 默认兜底 + 输入回写；`capability_rules.go`（407 行）混合阈值/模型特例/旧投影/查表；`protocol_runtime.go`（495 行）混合 HTTP 执行/上传/幂等/轮询/恢复/错误；`engine.go`（230 行）把 prompt/style/stream/workflow/validation/media 全串起。绿地按 `submission`/`operation`/`reference`/`polling` 纯函数拆，执行交 task/provider。
3. **角色盲操作推导三处漂移**：`media_operation.go:20-45`、`task_capability_video.go:153-167`、旧 CP `operation.go:40-66`（+ workbench 第四处 `tasks.go:244`、canvas runops/mediaflow）。GEN-01 明确改判：以 `ReferenceInput{Kind,Role,ID}` 为唯一输入，首尾帧→`image_to_video`，普通参考→`reference_to_video`。旧 `SelectVideoOperation` 不能作为公开合同保留。
4. **依赖袋过肥与兼容层**：`deps.go` 19 字段 + `ExecutionHost` 聚合 + `withCompatibilityHost`；`execution_context.go` 把 `Effects{Engine,Transport,Lifecycle,...}` 塞进 `context.WithValue`；`errors.go` 再开一套 context 键（requestKind/submissionKey/resumedID）。违反 G4（禁 context 传依赖、依赖袋 ≤4）；绿地零 context 依赖、`api.Deps` 仅 `Cache`。
5. **全局可变注册表 + 环境/文件系统**：`registry.go:17-20,141-213` `sync.Mutex` + 全局 loaded 标志 + `CANVAS_OFFICIAL_PLUGIN_DIR`/`os.ReadDir`/`os.ReadFile` + cwd 向上 8 层；`protocol_runtime.go:22-31` 读 `CANVAS_ASYNC_POLL_TRANSIENT_RETRIES`。违反 G4/G5，且多实例行为不一致、加载失败静默为空表。绿地由 `capability/protocol` 显式构造并冻结 Registry，`assembly` 注入。
6. **HTTP/凭据/签名/下载混入领域**：`protocol_auth.go` 读 `Config.APIKey/SecretKey` 并就 `*http.Request` 写头/签名/引入火山 SDK；`protocol_runtime.go:450-490` 直接 `http.NewRequestWithContext`；`protocol_result.go:258-312` 自带 SSRF/5m/64MB 兜底客户端；`polling` import `net/http`/`net/url` 判断 HTTP 状态。与“出站只经注入中性 Fetch、internal 禁 net/http、凭据不进 domain”冲突。
7. **进程内阻塞轮询与状态只活在 goroutine 内存**：`polling/poll.go:105-200` 睡 30s 循环至 1h；计数 `notFoundMisses/malformedResponses/retrying` 仅在栈上；恢复靠外部重建，多实例/重启难；`DetachedProviderTaskMaxAge=48h` 常量与 task 调度分散。绿地 `PollState` 持久化 + `NextPollAt`，worker 按 tick 推进（greenfield `assembly/workbench_worker.go:212-242`）。
8. **信任任务输入里的能力画像/渠道身份**：`Config.CapabilityConfig`（`types.go:106`）可被任务输入反序列化，`validateCustomChannelTaskCapability` 直接采用（`task_capability.go:484-488,516`）；`SystemChannelIDFromBaseURL` 从 URL 反推渠道（`:131-185`）。绿地 profile 只能来自 channeladmin 目录/冻结快照。
9. **错误类型/双轨字段/默认值多份**：`CapabilityArgumentError` 与 `ImageParameterAdmissionError` 两套；`CapabilityConfig` 具名与 `imageParameters` 两轨；`NormalizeVideoResolution`（types）与 `NormalizeModelRequestOption`（match）两套；视频轮询默认在 `protocol_result.go` 与 `task/application/video_poll_policy.go` 两处；`DefaultModelCapabilityConfigForModel` 同时造三套默认。绿地一处定义、单向投影。
10. **旧包与 provider 反向依赖**：provider 56 个文件 import generation（类型/默认值/校验/取消结果/进度），而 generation 又调 provider 端口；逻辑上 provider（适配器）应只依赖 protocol api，generation 只做规则。绿地以 `protocol.Adapter` 解耦，provider 不再 import generation。
11. **“保留 Host/registry 兼容”给测试开后门**：`Deps.Host` 明言仅旧测试夹具；`registry.go:215-245` 12 个未导出别名；`capability_screen_apply`、旧 `imageop` 都因旧依赖方向存在。绿地删。

**旧仓做对了什么**（应保留）：能力规格投影/匹配的统一口径（`CapabilitySpec`+`MatchOptionConstraint`）；显式预设映射与 2.5% 容差；参数袋准入（required/canonical/支持值提示）；轮询失败计数/重置/限次/退避/Retry-After/Transient 分类；`ProviderRejectedSubmission` 的退款保守边界；终态 vs uncertain 的区分；`TerminalError` 的“上游已明确失败”语义；资源占位白名单、不持久化内嵌；大量错误脱敏与截断；`GetUserSafeMessage` 文案矩阵。

## 7. 绿地怎么落地（按圣经 + ARCHITECTURE.md）

### 7.1 目标形状（greenfield 已有，符合 PR13 04 §1.4）

```text
backend/capability/generation/
├── api/            contract.go（ReferenceInput/CapabilitySpec/SubmissionRequest/FrozenSubmission/PollState/PollObservation/Engine 接口）、deps.go（仅 Cache 端口）、errors.go（ErrCapabilityUnsupported/ErrCapabilityUnavailable/ErrOperationUnsupported/ErrResolutionMismatch/ErrInvalidReferences…）、contracttest
├── operation/      DeriveVideoOperation（GEN-01，角色感知）+ DeriveImageOperation；internal/ 纯算法
├── reference/      ParseTaskReferences / NormalizeReferenceRole / ReferenceGroupKey（GEN-02/03）
├── submission/     Freeze：profile 必填/操作允许/引用上下限/选项约束/分辨率匹配与 2.5% 容差/深拷贝+指纹；internal 纯算法
├── polling/        Start/Observe：30s/1h/3/3/3、2500ms/1、NextPollAt 持久状态机
├── store/          generation_capability_cache（不可变 profile 缓存；SQLite/PG 实库测试）
├── module.go       New(api.Deps) 冻结纯规则对象
└── facade.go       api 别名 + 常量
```

- 现有实现：`operation/internal`、`reference/internal`、`submission/internal`、`polling/internal`、`store`、`api/contracttest`、`module_test.go` 已有；**`surface/http` 尚未建**（PR13 04 §1.4 表所有权只要求轻量缓存/无状态引擎，W1 无管理 HTTP 需求时可不建；若需读能力缓存再加只读面，且不得从 `store` 直连业务 SQL）。
- 映射：旧 `capability_spec.go`+`capability_match.go`+`capability_view.go` → `submission`（规格/匹配/冻结）；旧 `operation.go`+`imageop`+`media_operation.go` → `operation` + `submission` 的默认操作；旧 CP `operation.go`/`references.go` → `operation`+`reference`；旧 `polling/poll.go` → `polling` 状态机（阈值沿用、承载重写）；旧 `capability_*_validate`/`capability_image_*` 的可保留规则 → `submission`（若 W1 仅简化 profile，则按 greenfield 的 `CapabilitySpec` 字段范围决定，见 §8）；旧 `store` 对应 greenfield `store`。
- 不该搬进 `capability/generation` 的：`protocol_auth.go`、`protocol_runtime.go` 的 HTTP/上传/幂等 create、`protocol_result.go` 的下载/兜底 HTTP、`cancellation.go` 的内置协议分支、`registry.go`、`workflow_field.go`/`workflow_runner.go`、`text_streaming.go`、`progress.go`、`agent_placeholders.go` 的协议信封、`execution_context.go`、`deps.go` 的 19 端口、`engine.go` 的主编排。它们分别归 `capability/provider`（协议/HTTP/签名/取消/下载/工作流/流式）、`capability/task`（worker/调度/恢复/进度/终态/幂等/计费裁定）、`capability/protocol`（Registry/adapter 定义）、`foundation/outbound`（Fetch/SSRF/瞬态分类）。

### 7.2 必须保留 / 必须重写

- **保留（✅）**：能力阈值与枚举（文本/图片/视频/音频目录）；显式预设匹配；`InactiveCapabilityOptionValue` 语义；动作/时长/比例/输入约束；轮询计数/上限/退避/分离延迟；`ProviderRejectedSubmission` 边界；终态 vs uncertain；资源占位白名单；错误脱敏；幂等 create 3 次/恢复直 poll（语义迁移到 provider/task 实现）。
- **改判（🛠️）**：缺 profile/未知模型/未知 capability/audio 空规格/输入反序列化失败 → 一律错误（`ErrCapabilityUnsupported`/`ErrCapabilityUnavailable`）；`SelectVideoOperation` 角色盲 → `DeriveVideoOperation` 角色感知（GEN-01）；`task_capability_video` 默认操作分支删除；旧 `DeriveVideoOperation`（CP）统一到 `operation`；内置 Gemini/Ark 取消 → adapter；global registry → 注入冻结；默认值 → 仅管理端模板/种子；`Config` 去凭据；`context.WithValue` 传依赖 → 显式参数；进程内 sleep 循环 → 持久 `PollState`；legacy 回退链 → 删除（PR13 distilled 02 §四）；`workflow_*`/`screen_*` W1 延后，归 provider/工作流适配。
- **❓ 待确认**：2.5% 的定义差异（见 §8）；`LateResultGrace 2m/24 次`、`48h` 在 greenfield `polling` 中没有字段/常量——若 W1 需要分离式轮询，须补 `Detached`/`LateResultWait` 或由 task 调度策略声明；`TransientRetryLimit`/`RetryTransient` 两开关是否在绿地里等价保留；`CapabilitySpec` 现只含 `Resolutions`，旧 `imageParameters`/`quality`/`transparentBackground`/`size presets` 是否属 W1（若是，api 需扩展）。

### 7.3 接入 assembly 的方式

- `assembly` 构造 `generation.New(generationapi.Deps{Cache: ...})`；不造 Host/全局单例。
- `assembly/workbench_preflight.go:117` 调 `generation.Freeze(&spec, SubmissionRequest{...})`，在 `task` 提交事务前持有 `FrozenSubmission`（随 task 冻结落库，PR13 04 §1.4）。
- `assembly/workbench_worker.go:212-242` 调 `StartPolling/ObservePolling`，按 `NextPollAt` 调度；provider 的 adapter 只返回 `PollObservation`。
- `assembly/slice2a_wiring_test.go:124` 经 `api/contracttest.Run(t, generation.New)`；`module_test.go` 覆盖 contract、reference/operation/2.5% 容差。
- 只读 profile 缓存由 `store` 实现 `api.ProfileCache`，`assembly` 注入；快照不含凭据。

### 7.4 推荐顺序与最小验收

1. **fail-closed 合同**：`Freeze(nil)`/缺 spec/未知 capability/缺 operations/未知选项/缺输入约束/分辨率不匹配全部拒绝（greenfield `submission_test.go` 已有 `TestFreeze_NeverFailsOpen`、`TestFreeze_ResolutionDriftOverTwoPointFivePercentFailsClosed`）。先固化负例。
2. **GEN-01/02/03**：`operation` 角色感知表测（greenfield `TestDeriveVideoOperation_RoleAwareTable`、`_DisallowedAndEmptyProfileFailClosed`）；`reference` 的任务输入形状/数组/非法形状/角色折叠（`reference_test.go` 已有）；确认输入形状覆盖 `referenceImages/Videos/Audios` + mask/slotKey。
3. **polling 状态机**：`TestStart_DefaultsAndResumeRule`、`TestObserve_TracksMissLimitsAndResetsOnSuccess`、`TestObserve_MalformedLimitTimeoutAndDone` 已有；补 2500ms/非视频 1 miss、分离 48h/15s..2m、恢复 `ProviderRequestID!=""` 直 poll、下载重试与终态。
4. **冻结核对**：`FrozenSubmission` 深拷贝、指纹含 Spec/References/Options/Width/Height/CapabilityVersion、版本不可变；确认 task 同一事务持久化。
5. **不变量回归**：旧业务表（§2.2）迁成表驱动测试；灰度上线对比旧实现（尤其 2.5% 容差、时长/比例、选项别名）。
6. **共享契约**：`api/contracttest.Run` + `go test -race` + `scripts/arch/check.ps1` G1–G7。

## 8. 开放问题 / 冲突 / legacy-main 对照

### 8.1 ❓ 待确认（编码前核对）

1. **2.5% 容差定义分歧**：旧 `capability_validate_image.go:155-162` 比较的是 `|declared_W*h − H*declared_w|/(h*w) ≤2.5%`（比例叉积）；greenfield `submission/internal/submission.go` 的 `withinTolerance` 是宽、高、面积三向相对差各自 ≤2.5%。两者在极端尺寸/不同比例集下可能给出不同结果。PR13 只写“≤2.5%”——需确认采用哪一种（或都需满足）；旧测试 `task_capability_resolved_size_test.go` 未覆盖容差边界，新测试 `TestFreeze_ResolutionDriftOverTwoPointFivePercentFailsClosed` 只测“超 2.5% 拒绝”，未锁边界。
2. **48h / LateResultGrace 2m·24 次在绿地何处**：旧 `DetachedProviderTaskMaxAge=48h` 只在 generation 声明（`protocol_result.go:22`），`LateResultWait` 在 protocol 包；greenfield `polling` 无 detached 字段/48h 常量，`PollState.Timeout` 由调用方设。需确认 W1 是否需要分离式轮询；若需要，task 调度如何设 48h/15s..2m/2m·24 次。
3. **非视频 fail-fast 与 TransientRetryLimit**：旧默认 `RetryTransient=false` + `TransientRetryLimit=0`（环境变量），notFound 第一次即败；greenfield `Observe` 是否等价（`PollObservation.NotFound` 是否直接受 `MaxNotFoundMisses=1` 约束）？环境变量策略改为 `policysettings` 还是不做？
4. **旧图片参数袋是否属 W1**：旧 `capability_image_admission/parameters/size/config` 与 `task_capability_image` 有大量 size preset、quality/transparentBackground、`imageParameters` 支持；greenfield `api.CapabilitySpec` 只有 `Operations/Inputs/Options/Resolutions`，`SubmissionRequest` 无 imageParameters 字段。需确认 W1 是否缩减、还是 `api` 应扩（否则 2.5% 预设/档位/参数验证的旧精度会丢）。`capability_defaults.go` 大量协议特例（Grok/Kemei/Gemini/...）同样待定落点（provider manifest vs channeladmin 种子）。
5. **FrozenSubmission 的持久化**：greenfield `migrations/00008_generation.sql` 只建 `generation_capability_cache`，`store` 只做 cache；旧包不落表。PR13 04 §1.4 说“可随提交快照 DTO 交 task 同事务落库”——需核对 greenfield `00009_task.sql`/task 是否已有列或 JSON 存 `FrozenSubmission`，否则“冻结”只在请求内、重启丢失。
6. **取消/恢复在 greenfield 的归属**：greenfield generation 无 cancellation 接口；需确认 `capability/provider`/`task` 是否实现旧 `CancellationOutcome`（pending/confirmed/succeeded/failed）与 `succeeded→settle`；PR13 只保留“有 ProviderRequestID 走异步取消核对”的语义。旧 `provider_cancellation.go` 最多 41 次、5s ticker 等阈值是否在 task 保留（distilled 02 提及“供应商取消核对最多 41 次”）。
7. **超时/错误读取**：`TaskProgress` 进度提取在 greenfield 没有对应合同（`PollObservation` 只有 Done/Status/NotFound/Malformed）；旧任务进度 UI 是否仍需要、放 provider 还是 task？
8. **GPT-image-2 自定义像素 / groove/kemei 等模型名特例**：旧代码按 `modelName` 前缀/包含判定（`task_capability_image.go:174`、`capability_defaults.go:80`、`types.go:347-356`）；greenfield 若只按 profile/operation，不再按模型名——需确认这些特例是否通过 channeladmin profile 种子表达。
9. **旧 `TaskValidator` 的 `Lookup` 契约**：greenfield 里 profile 由谁取、如何在 `logicalmodel` 路由前拿到（`task.Preflight` 取 `channeladmin.Directory`/`logicalmodel` 选路结果→`generation.Freeze`）；旧顺序是 logicalmodel 先 validate 再选路，绿地 `TargetAuthorizer→Preflight` 顺序（TSK-01）要求先授权；需核对新调用链（greenfield `assembly/workbench_preflight.go` 是从 spec 直接 Freeze）。

### 8.2 圣经 vs 旧码冲突（已按圣经记 🛠️）

- **fail-open**：旧 `task_capability.go:518-524` 等 vs PR13 04 §1.4 “禁止 fail-open；未知模型/缺失 capability profile 必须 `ErrCapabilityUnsupported`/`ErrCapabilityUnavailable`” → 改判。
- **操作推导**：旧 `media_operation.go:20-45` 角色盲 vs GEN-01（首尾帧→`image_to_video`）→ 改判。
- **GEN-03 等级**：`creationplatform-decommission` §3.2 标 GEN-03“可延后”，但 PR13 `greenfield/04` §1.4 要求 GEN-01/02/03 并落地；以 greenfield 为准（greenfield 已实现 `ReferenceGroupKey`），记录此差异。
- **legacy 执行**：旧 `engine.go:135-152` `LegacyDispatcher`/`ShouldUseLegacyMode` 回退 vs PR13 distilled 02 §四“删除 Legacy 无绑定领取模式与 provider/text 硬编码回退链，统一走 protocol.Registry 单轴装配” → 退役。
- **全局注册表**：旧 `registry.go` 全局回退 vs PR13 04 §1.3 “无运行时全局可变单例，Registry 实例 module.New 构造并冻结” → 退役。
- **轮询承载**：旧进程内 loop vs greenfield 多实例/持久状态机（PR13 04 §1.4 要求 `polling/` 状态机；greenfield `PollState` 含 `NextPollAt`）→ 结构重写，阈值沿用。
- **creationplatform**：旧 generation 与 CP 的参考/操作双真相；CP 整体退役，GEN-01/02/03 并入 generation；旧 CP 文件不迁。

### 8.3 legacy-main 对照（`legacy-main@e86c28e64`）

- legacy-main `backend/internal/generation` 只有 **19 个非测试文件**（`cancellation.go`、`deps.go`、`doc.go`、`engine.go`、`errors.go`、`progress.go`、`protocol_auth.go`、`protocol_request.go`、`protocol_result.go`、`protocol_runtime.go`、`registry.go`、`terminal_error.go`、`types.go`、`workflow_field.go` + `polling/{errors,poll,transport_other,transport_windows}.go`），**没有** `capability_*.go`（30 个能力文件）、`task_capability*.go`、`workflow_runner.go`、`submission.go`、`resource_placeholders.go`、`agent_placeholders.go`、`execution_context.go`、`operation.go`；`types.go` 553 行 vs pr10 564 行。
- 说明：能力规格/默认/校验/任务准入整个子系统（capability 30 文件）是 pr10 相对 legacy-main 新增；不能写成“legacy-main 也有、新仓缺”。`polling/poll.go`（365 行）、`polling/errors.go`（90 行）两线相同；`cancellation.go`/`protocol_result.go` 等基本一致（pr10 多 1-6 行）。legacy-main 的 generation 仍是“执行引擎”，pr10 是在其上加了能力层（导致 49 文件/8228 行）。
- 本轮以 pr10@1b8377ae5 为准；legacy-main 可用于核对“轮询/取消/协议结果”这些老语义是否更早存在（是），但能力合同/默认值/任务校验只在 pr10。

### 8.4 范围异常 / 工具备注

- 49 个 L2 文件全部存在且非空（`L2/generation/**`），TSV 49 行 + 表头，`relpath` 与 `source-files.tsv` 的 generation 集合完全一致。`source-files.tsv` 的 `lines` 是**非空行**口径（如 `types.go` 非空 509 / 物理 564），L2 的“代码量”沿用该口径，证据行号是物理行号。
- `Media_operation.go` 的 `ApplyMediaCatalogDefaults`、`imageop` 的 `DeriveImageOperation` 在 `creationplatform` 被直接引用；`creationplatform` 退役后这些调用方（canvas/workbench）改从 `capability/generation/api` 取，不保留旧 CP 副本。
- `grep` 未在 generation 包内找到 `DeriveVideoOperation`/`ParseTaskReferences`/`ReferenceGroupKey`/`ReferenceInput`（GEN-01..03 在 pr10 尚未落地，只在 CP 有旧形态）；绿地的实现是新增合同，不是“搬迁旧函数”。
