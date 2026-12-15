# L1 · protocol（绿地 `capability/protocol`）

> 映射：`backend/internal/protocol`（pr10@1b8377ae5）｜27 个非测试 Go 文件（快照实测 6,747 行；`_inventory/source-files.tsv` 记 6,331 行，见 §8 口径异常）｜圣经：`PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.3、`docs/design/gen2/domain-package-discipline-2026-12-14.md` §6.2、`docs/distilled/02-task-generation-models.md`、`docs/greenfield/05-gen2-impact-and-legacy-distillation.md`

## 0. 结论卡

- **它是什么**：协议翻译能力包——“平台 `GenerationRequest` → 上游 HTTP `RequestSpec`（method/path/headers/query/body/files）→ 上游响应 → 统一 `Status`/`Result`”的纯翻译层，附带一个显式的 `Registry` 和一套声明式 JSON manifest 引擎（+ 13 个 Go 内置适配器）。PR13 §1.3 继承 `adapter.go`/`registry.go` 的成熟形状。
- **它不是什么**：不持有凭据与鉴权（`generation/protocol_auth.go` 按 `ManifestAuth` 声明写入 Bearer/SigV4/TC3/Volcengine-V4），不发起 HTTP（`generation` 的 `ExecuteProtocol*` 用宿主 Transport 执行），不持轮询租约/超时/计费/结果下载/任务恢复（`generation`、`task` 拥有）。核实：旧包 27 个非测试文件只 import **标准库**，无内部包、无 DB、无 `net/http.Client`；唯一“字节层”入口 `EncodeRequestBody` 通过注入的 `FileLoader` 回调取文件字节。
- **但它没有完全守住这层**：9 个文件属于插件平台/支付/打包而非翻译——支付/SMS/工作流/画布节点贡献（`types.go`、`manifest.go`）、插件 zip 容器（`package.go`）、支付 RPC 可执行件（`payment_rpc.go`）、支付方式目录校验（`manifest_payment_methods.go`）、内嵌产品文档（`documentation.go`）；这正是绿地必须砍掉/迁出的部分。
- **最关键的 6 条业务不变量**：① Adapter 六方法 + 4 个可选 facet，协议只做翻译（`adapter.go`）；② `Registry` 精确 ID → `LegacyAliases` 解析、`List(surface, capability, includeUnavailable)` 过滤并稳定排序；③ 上游状态词表唯一来源 `NormalizeStatus`（5 状态 + 未知空串），错误路径强制 `failed`；④ 图片参数“插件声明 → 渠道只可收窄 → 用户值只可绑定已声明目标”的不等式护栏；⑤ 声明式 manifest 的硬校验（能力/作用域、processing、upload、agent/poll/detached、方法/内容类型、路径相对性）与 `providerOptions.<providerID>` 命名空间；⑥ 迟到结果 `2m / 24 次`、结果就绪判定与媒体下载重试分类（`result_rules.go`，归 generation）；文本三线流式终止双判与工具参数完整 JSON。
- **最危险的旧病**：`Builtins()` 进程级全局单例 + 懒初始化 + panic，`Registry` 暴露 `Register/Unregister` 且别名冲突不校验（map 遍历不确定）；`manifest` 表达式是 700+ 行小语言、响应侧求值错误静默吞掉、`interpolateManifestString` 无迭代上限；`result_rules.go` 在 protocol 里拼公开输出 DTO 并重写媒体 URL（旧架构需给它开 media 白名单）。
- **第一优先落地切片**：`api` 契约（Adapter+facet+DTO+Registry 接口）→ 只读 `registry`（别名冲突校验）→ 最小 `manifest` → `provider/{text,image,video,audio}` 内置 adapters → `generation` 的 result/polling 承接旧 `result_rules` 语义。

## 1. 业务域与边界（Purpose & boundary）

**为谁解决什么问题**：为 `generation` 执行层、`channeladmin` 目录/能力校验、`provider` 四轴实现者、`plugincenter` 插件装载提供“与厂商对话的形状”与“选哪个协议”的答案。上游厂商的 URL 路径、请求体、鉴权头名、响应字段、状态词、媒体地址形态都被吸收在 adapter / manifest 中；调用方只看到平台 DTO 与 `RequestSpec`。

**入口**（均非 HTTP）：`Adapter` 六方法 + 可选面（被 `generation` 调用）；`Registry.Resolve/List/IsCapability`（被 `generation`/`channeladmin`/`bootstrap` 调用）；`ParsePluginPackage`/`LoadInstalledProviders`/`LoadManifest`/`ValidateManifest`（被 `plugincenter`/`generation` 回退加载调用）；纯函数（`NormalizeStatus`、`ResolveImageParameters`、`ApplyImageParameters`、`BuildImageReferences`、`EncodeRequestBody`、`ResultReady`/`LateResultWait` 等）。

**旧仓分类 vs 绿地分类**：旧 `internal/architecture/package_roles.go:31-38` 把 `protocol` 归为 **foundation**（“shared infrastructure / error / protocol / build contracts”），所以支付、短信、插件包、文档都能名正言顺依赖/塞入它；绿地把它明确为 **capability/protocol**（PR13 04 §1.4 五包联动之一），职责按 §1.3 锁死为纯翻译层。这是本域最重要的边界修正。

**子域分工（旧形态）**：
1. 端口与注册表：`adapter.go`、`registry.go`、`registry_port.go`、`errors.go`、`types.go`。
2. 声明式 manifest 引擎：`manifest.go`、`manifest_adapter.go`、`manifest_request.go`、`expression.go`、`expression_operators.go`、`manifest_text.go`、`manifest_message_content.go`、`manifest_values.go`（+越界的 `manifest_payment_methods.go`）。
3. 程序化内置适配器：`builtin.go`、`builtin_agnes.go`、`builtin_media_values.go`、`textwire.go`。
4. 请求/媒体 shaping helper：`request_body.go`、`request_values.go`、`image_parameters.go`。
5. 结果策略：`result_rules.go`、`binary_payload_mime.go`。
6. 文本流式状态机：`text_agent_stream_parser.go`。
7. 插件平台残留：`package.go`、`documentation.go`、`payment_rpc.go`。

**旧形态与新四轴的关系**：旧 `protocol` 没有 `provider/{text,image,video,audio}` 目录；旧 `provider` 包是模型目录/传输/旧媒体执行（`text/`、`transport/`、`legacymedia/`、`bailian/` 等）。旧 Go 内置 adapter 只有文本三线 + 10 个视频（含 Agnes）；图片/音频/大部分文本协议由 **≥70 个官方声明式 `.yingce-plugin` 包**（`official_catalog_test.go:19-26`）经 manifest 引擎提供。绿地把“谁实现 Adapter”归 `capability/provider` 四轴子包（PR13 04 §1.3），protocol 只留端口/注册表/manifest——**旧的 `builtin.go` 是 `provider` 的前身，不是 protocol 的核心**。

## 2. 业务对象、术语与不变量（Domain model）

**枚举（`types.go:8-37`，`builtin.go:669-684`）**
- `Capability`：`text | image | video | audio`（4）。`Surface`：`admin.system-channel | user.custom-channel | canvas | creation | agent`（5；绿地 W1 只保留 `admin.system-channel`）。
- `Status`：`pending | processing | succeeded | failed | cancelled`（5）。`NormalizeStatus` 词表：pending=`queued/pending/created/submitted/in_queue/task_status_queued`；processing=`running/processing/in_progress/executing/task_status_running/task_status_processing`；succeeded=`succeeded/success/completed/complete/done/task_status_succeed`；cancelled=`cancelled/canceled/aborted`；failed=`failed/failure/error/expired/task_status_failed`；未知→`""`。这是上游状态到平台状态的**唯一来源**，调用日志旁路也复用（`analytics/api_logs.go:417`）。
- `ProviderKind`：`generation`（空值等同）| `processing`（处理类，如画质增强/字幕擦除/插帧）；processing 必须恰好 1 个非 text 媒体能力（`types.go:217-226`，`manifest.go:324-332`）。
- 文本线：`chat-completion`（路径后缀 `/chat/completions`）、`responses`（`/responses`）、`claude-api`（`/messages`）（`textwire.go:8-41`）。注意 `responses` ≠ adapter ID `openai-response`。

**关键 DTO**
- `GenerationRequest`：`capability/model/prompt/instructions/messages/inputs/images/videos/audios/duration/aspectRatio/resolution/quality/generateAudio/watermark/imageCount/operation/output/providerOptions/imageParameters/extra` + 三个 `json:"-"` 宿主线索 `InterfaceType/BaseURL/LinePath`（`types.go:78-109`）。
- `RequestSpec`：`method/path/originPath/contentType/headers/query/body/files/auth`；`OriginPath=true` 表示路径覆盖 Base URL 的原 path（Agnes 的 `/agnesapi` 用）；`Validate`：method/path 非空、有 Files 必须 multipart（`types.go:124-141, 455-463`）。
- `CreateResult`/`PollResult`：`taskId/status/result/message/stage/queueAhead`（`queueAhead=-1` 表上游未给；分离轮询据此拉长间隔）；`Result`：`images/videos/audios/text/reasoning/usage`（`types.go:143-170`）。
- `Metadata`：`id/version/name/vendor/description/categories/scopes/parameters/imageParameters/create/agent/poll/cancel/contentType/documentation/legacyAliases/enabled/installable/execution/requiresPublicMediaURLs/detachedPolling/idempotentCreate/unavailableReason/kind/textWire/agentWire/auth`（`types.go:181-215`）；其中 `Create/Poll/...` 是 `METHOD PATH` 投影，`TextWire/AgentWire` 仅 text 计算，`Auth` 只声明字段名不含密钥。
- 媒体角色：`first_frame`/`last_frame`/`reference_image`/`edit_source`/`mask`/`reference_video`/`reference_audio`（`request_values.go:88-164`，`builtin.go:772-806`）；`MediaReference.Metadata["uploadId"]` 承载上传前置步骤返回的上游素材 ID（`manifest_request.go:376-378`，`generation/protocol_runtime.go:263-281`）。
- `ImageParameter`（`image_parameters.go:15-32`）：`name` 正则 `^[A-Za-z][A-Za-z0-9_]{0,63}$`；类型 `string|number|integer|boolean`；合法 `binding`=`aspectRatio|resolution|quality|imageCount|transparentBackground|providerOptions.<providerID>.<name>`；`encoding` 仅 `aspectRatio` 且 `pixels|ratio`。
- `Manifest`（`types.go:232-254`）：`apiVersion`（`yingce.plugin/v1|v2`）、`runtime{backend,backendEntry,web}`、`configuration.fields[]`、`permissions`、`contributes{providers,paymentProviders,smsProviders,workflows,canvasNodes,transforms,commands,assetSources,usageObservers,aiCapabilities,agents,importExport}`。**这是插件平台清单，不是协议翻译 DTO**；绿地的 manifest 已收敛为 provider 子集（`manifest/internal/manifest.go:44-79`）。

**硬阈值/不变量（带坐标）**

| 规则 | 值 / 语义 | 证据 |
|---|---|---|
| Adapter 注册 | ID、Version trim 后非空；ID 重复拒；无别名冲突校验 | `registry.go:25-42, 76-85` |
| Registry 过滤 | `includeUnavailable=false` → `Enabled && UnavailableReason==""`；结果按 ID 升序 | `registry.go:88-107` |
| 内置别名 | claude-api→`anthropic-messages,claude-messages`；newapi→`openai-video,openai-videos`；newapi-channel-2→`newapi-video-generations` | `builtin.go:180,195,229` |
| 图片参数 step | `|(v-base)/step-round| ≤ 1e-8`，base=Min 或 0；渠道 Step 必须 ≥def.Step 且整除 | `image_parameters.go:104-113, 234-249` |
| 渠道收窄 | Min≥def.Min、Max≤def.Max、Values⊆def.Values、Required 不得关闭、未知 enabled 参数拒 | `image_parameters.go:200-259` |
| 迟到结果 | `LateResultGrace=2m`，`LateResultMaxPolls=24`，stage“上游已完成，等待结果地址” | `result_rules.go:145-165` |
| 签名/工具 | 结果需 terminalEvent 或 `[DONE]`；工具 args 必须完整 JSON；空=“{}”；空文本且无 toolcall 报错 | `text_agent_stream_parser.go:363-451` |
| manifest 校验 | 至少一项贡献；Backend ∈ `""|declarative|rpc|wasm|trusted-backend|host:*`；method ∈ GET/POST/DELETE/PUT；contentType ∈ json/multipart/form-urlencoded/octet-stream | `manifest.go:269-394, 535-558` |
| 插件包上限 | 整包 48 MiB；manifest 512 KiB；≤256 文件；单条目 ≤16 MiB；允许根 `web/ backend/ assets/ docs/ README.md LICENSE manifest.json` | `package.go:14-20, 146-155` |
| 流式 JSON 音频 | 总大小 ≤64 MiB；`wav/ogg_opus|ogg/pcm` 映射；否则 `audio/mpeg` | `manifest_adapter.go:159, 237-248` |
| MP3 嗅探 | ID3 或 0xFF 帧同步 + 合法 layer/bitrate/sampleRate → `audio/mpeg` | `binary_payload_mime.go:12-34` |
| Agnes | seconds 4..12；720P/960P/2K；Flash 仅 720P、≤5 图、不支持视频；V2.0 `num_frames=((d*fps-1+4)/8)*8+1` 上限 441、fps 默认 24（1..60） | `builtin_agnes.go:97-121, 228-247` |
| 视频硬限 | Ark ≤9 图/3 视频/3 音频且纯音频拒绝；xAI 不得混用首尾帧与参考图、最多 1 起始图；Gemini/Novita 拒绝 reference_image | `builtin.go:276-338, 357-395` |

## 3. 文件地图（按角色聚类）

**A. 端口 / 注册表 / DTO（5）**
| 文件 | 角色 | 判断 | L2 |
|---|---|---|---|
| `adapter.go` | `Adapter` 六方法 + 4 个可选 facet + `UnavailableAdapter` | 保留并重写 | [adapter.go.md](../L2/protocol/adapter.go.md) |
| `registry.go` | ID→Adapter 表；Resolve/List/IsCapability | 保留并重写（去可变性） | [registry.go.md](../L2/protocol/registry.go.md) |
| `registry_port.go` | 1 方法快照端口（pr10 新增） | 收敛合并（不需要） | [registry_port.go.md](../L2/protocol/registry_port.go.md) |
| `errors.go` | `UnavailableError` | 保留并重写（哨兵化） | [errors.go.md](../L2/protocol/errors.go.md) |
| `types.go` | 全量 DTO/枚举/Manifest wire | 改判修订（剥离插件平台） | [types.go.md](../L2/protocol/types.go.md) |

**B. 声明式 manifest 引擎（9）**
| 文件 | 角色 | 判断 | L2 |
|---|---|---|---|
| `manifest.go` | 清单校验、provider 归一化、加载入口（含支付/短信校验） | 改判修订 | [manifest.go.md](../L2/protocol/manifest.go.md) |
| `manifest_adapter.go` | manifest → Adapter 运行期实现（create/poll/upload/result/agent、流式音频、二进制） | 保留并重写 | [manifest_adapter.go.md](../L2/protocol/manifest_adapter.go.md) |
| `manifest_request.go` | 操作求值、平台请求投影、旧 fields/transform | 改判修订 | [manifest_request.go.md](../L2/protocol/manifest_request.go.md) |
| `expression.go` | `$` 算子求值器（661 行） | 改判修订（绿地已收成模板） | [expression.go.md](../L2/protocol/expression.go.md) |
| `expression_operators.go` | 动态 `$ref`、`$urlEncode`、`$randomInt` | 改判修订 | [expression_operators.go.md](../L2/protocol/expression_operators.go.md) |
| `manifest_text.go` | 文本消息 parts/媒体校验/format 表 | 收敛合并（→provider/text） | [manifest_text.go.md](../L2/protocol/manifest_text.go.md) |
| `manifest_message_content.go` | 按 Claude/OpenAI 线构造 user content | 收敛合并（→provider/text） | [manifest_message_content.go.md](../L2/protocol/manifest_message_content.go.md) |
| `manifest_values.go` | 路径/值/标识符纯 helper | 保留并重写 | [manifest_values.go.md](../L2/protocol/manifest_values.go.md) |
| `manifest_payment_methods.go` | 支付方式目录校验 | **明确退役**（迁支付域） | [manifest_payment_methods.go.md](../L2/protocol/manifest_payment_methods.go.md) |

**C. 内置适配器与文本线（4）**
| 文件 | 角色 | 判断 | L2 |
|---|---|---|---|
| `builtin.go` | 13 个内置 adapter + 通用解析 + `NormalizeStatus` + 全局 `Builtins()`（807 行） | 改判修订（拆 provider 轴、删全局） | [builtin.go.md](../L2/protocol/builtin.go.md) |
| `builtin_agnes.go` | Agnes 视频 v2.0/2.5/Flash | 保留并重写（→provider/video） | [builtin_agnes.go.md](../L2/protocol/builtin_agnes.go.md) |
| `builtin_media_values.go` | 媒体值/data URL 小工具 | 收敛合并 | [builtin_media_values.go.md](../L2/protocol/builtin_media_values.go.md) |
| `textwire.go` | 文本线常量与路径/BaseURL 识别 | 收敛合并（→provider/text） | [textwire.go.md](../L2/protocol/textwire.go.md) |

**D. 请求/媒体/参数 shaping（3）**
| 文件 | 角色 | 判断 | L2 |
|---|---|---|---|
| `request_body.go` | JSON/form/multipart/二进制编码（FileLoader 回调） | 收敛合并（→provider/transport） | [request_body.go.md](../L2/protocol/request_body.go.md) |
| `request_values.go` | 媒体输入归一 + 首尾帧/参考图 role | 改判修订（→generation/reference，GEN-01） | [request_values.go.md](../L2/protocol/request_values.go.md) |
| `image_parameters.go` | 图片参数契约/收窄/绑定（313 行） | 保留并重写（→generation/options） | [image_parameters.go.md](../L2/protocol/image_parameters.go.md) |

**E. 结果策略（2）**
| 文件 | 角色 | 判断 | L2 |
|---|---|---|---|
| `result_rules.go` | 结果合同拼装、ready/迟到等待、URL 解析、重试分类 | 收敛合并（→generation polling/result） | [result_rules.go.md](../L2/protocol/result_rules.go.md) |
| `binary_payload_mime.go` | 同步二进制 MIME 嗅探（MP3 特判） | 收敛合并（→provider/audio） | [binary_payload_mime.go.md](../L2/protocol/binary_payload_mime.go.md) |

**F. 文本流式解析（1）**
| 文件 | 角色 | 判断 | L2 |
|---|---|---|---|
| `text_agent_stream_parser.go` | 三线 SSE 状态机（584 行） | 保留并重写（→provider/text） | [text_agent_stream_parser.go.md](../L2/protocol/text_agent_stream_parser.go.md) |

**G. 插件平台残留（3）**
| 文件 | 角色 | 判断 | L2 |
|---|---|---|---|
| `package.go` | 插件 zip 容器安全校验（197 行） | **明确退役**（迁插件管理） | [package.go.md](../L2/protocol/package.go.md) |
| `documentation.go` | 内嵌 `docs/*.md` 渲染与宿主合同 | 收敛合并（→文档投影） | [documentation.go.md](../L2/protocol/documentation.go.md) |
| `payment_rpc.go` | 支付 RPC 可执行件候选/存在性 | **明确退役**（迁支付域） | [payment_rpc.go.md](../L2/protocol/payment_rpc.go.md) |

**门面（facade）**：`Adapter`/四个 facet/`Registry`（`adapter.go`、`registry.go`）。**内脏**：`manifest_*`、`expression*`、`builtin*`、`text_agent_stream_parser`、`image_parameters`、`request_*`、`result_rules`。**旧架构病灶**：全局 `Builtins()`、可变 `Registry`、插件平台/支付/文档混入、表达式小语言、协议内拼结果 DTO。

## 4. 主要业务流程（编号步骤）

### 4.1 装载与注册（两条路径）
1. **官方/上传插件**：`plugincenter.reload()` 读 `plugin_registry`（`reload.go:16-41`）→ 逐个 JSON 解码 manifest → 对"支付上传插件"做来源/后端限制（`reload.go:54-84`）→ `protocol.LoadInstalledProviders(raw, nil)`（`reload.go:85`）→ `ValidateManifest` → `normalizeManifestForProvider` → 返回 `manifestAdapter` 或 `UnavailableAdapter`（加载失败时 `reload.go:86-92`）→ `registry.Register(...)`（`reload.go:105-110`）→ 发布 `c.registry`（`reload.go:119`）。
2. **内置**：任意消费者首次调 `protocol.Builtins()` → 惰性 `NewRegistry(13 个 adapter)`；失败 panic（`builtin.go:68-90`）。`channeladmin`/`generation` 在无注入 registry 时回退到它（`channeladmin/service.go:105`；`generation/protocol_runtime.go:60-63`）。
3. **解析/列举**：`ValidateInterfaceWithRegistry` → `registry.Resolve(interfaceType)` → 检查 `Enabled && UnavailableReason==""` 与 `Categories` 含 mode（`generation/protocol_runtime.go:33-53`）；`channeladmin` 目录用 `List(surface, capability, includeUnavailable)`（`channeladmin` runtime 经 `ProtocolRegistryPort`）。
4. **失败**：manifest 校验失败 → `UnavailableAdapter{UnavailableReason}` 仍登记（可见但不可用）；重复 ID → `Register` 报错（reload 记录 `record.Error`）；解析不到 → 返回错误/“未安装”。

### 4.2 声明式 create → 执行 → poll → result（宿主侧编排，protocol 侧只翻译）
1. `generation.RunDeclarative` 取 `DeclarativeProtocolAdapterForContext`（要求 `Metadata.Execution=="declarative"`，`generation/registry.go:116-122`）→ `ProtocolRequestFromInput` 构造 `GenerationRequest` → `PrepareProtocolCreateRequest`：注入 `Extra["idempotencyKey"]`、`UploadProtocolMedia`（若有 `MediaUploadAdapter`，按 kinds 逐个 `BuildUpload`→宿主执行→`ParseUpload`→写 `Metadata["uploadId"]`）、`adapter.BuildCreate` → `ValidateMediaTransportRequest`（`generation/protocol_runtime.go:207-272`）。
2. 宿主 `ExecuteProtocolBinaryRequestWithConsumer`：`spec.Validate` → `EncodeRequestBody(spec, FileLoader)` → `ProtocolRequestURL(BaseURL, spec)`（`OriginPath` 特判）→ `http.NewRequest` → 写 `spec.Headers`、`outbound.ApplyOutboundHeaders`、`ApplyProtocolAuth`（按 `spec.Auth` 声明）→ 宿主 Transport 执行（`generation/protocol_runtime.go:438-483`）。**protocol 不碰凭据/网络**。
3. `ParseProtocolCreateResult`：`RequestAwareCreateParser` 优先，否则 `ParseCreate`；任务 ID 为空再从 body 提取（`generation/protocol_runtime.go:361-406`）。
4. 状态分支：`failed/cancelled` → 宿主记录终态失败；`succeeded` → `tryFinishImmediateCreate`（`ResultReady` 或可轮询/等待）；`taskId==""` → 报“创建请求没有返回任务 ID”；`DetachedPolling` → 记 detached 任务并返回 pending（`generation/protocol_runtime.go:110-165`）。
5. 轮询：`polling.Run`（30s/1h 等策略在 generation）→ 每轮 `BuildPoll` → 宿主执行 → `ParsePoll`；`succeeded` 但结果未就绪 → `LateResultWait.KeepWaiting(now)`（≤24 次且 <2m）继续，否则 `FinishProtocolAdapterResult`（`generation/protocol_runtime.go:167-204`）；`failed/cancelled` → 宿主终态失败；`pending/processing` 继续（detached 则返回等待）。
6. 结果：`ResolveResultMediaURLs`（相对 URL 解析）→ `TextResultOutput`/`MediaResultOutput`（输出合同）→ 宿主 `task` 下载/入库/计费。`ResultAdapter` 存在时宿主另发 `BuildResult` 请求取二进制结果（`generation/protocol_result.go:162-234`）。
7. **失败/补偿边界**：响应非 JSON → `decodeObject` 报 `protocol response is not JSON`（`builtin.go:686-692`）；模板求值失败在请求侧报错、**响应侧静默为空**（`manifest_adapter.go:426-453`）；上游错误路径命中 → `StatusFailed`；宿主在 `succeeded` 无媒体时最多等 2m/24 次；计费/退款/任务终态由 `task`/`billing` 决定，protocol 只给状态和结果。

### 4.3 清单表达式求值（request 侧）
1. `manifestRequestValues(request)` 生成 `request` 视图（含 messages/媒体/output/extra；text 时附 textMessages/textInput）（`manifest_request.go:224-309`）。
2. `buildManifestOperationWithEnv`：env={`request`,`taskId`}+extra（不覆盖）→（旧 fields 或新 body）→ path（`{{taskId}}`/`{{model}}` 转义 + `{{}}` 插值 + `isRelativePath` 终检）→ headers/query/files/contentType → `RequestSpec`（`manifest_request.go:21-87`）。
3. 任何表达式错误 → 包成 `evaluate request ...` 返回；未知 `$operator` 报错；数字键对象→数组由 `normalizeManifestValue` 完成。

### 4.4 清单 create/poll 响应解析（response 侧）
1. `ParseCreateWithRequest`：`StreamedJSONAudio` → `streamedJSONAudioCreateResult`；`BinaryPayload` → `binaryPayloadCreateResult`；否则 `decodeObject` → `parse`（`manifest_adapter.go:132-153`）。
2. `parse`：taskId（模板→paths→c.TaskID）、status（模板→paths→NormalizeStatus→pending）、message、error paths→failed、stage、queueAhead（默认 -1）→ text/reasoning/媒体（模板→旧 paths）→ usage → 若仍 pending 且有结果→succeeded → 空结果置 nil（`manifest_adapter.go:332-407`）。
3. 失败路径：body 非 JSON → 报错；模板错误→空值；媒体 URL/data URL 都空→丢；`resultKind` 未知→按 video；流式音频业务 code≠0 → error。

### 4.5 图片参数：解析 → 收窄 → 绑定
1. manifest 声明 → `ValidateImageParameters`（名称/类型/binding/边界/枚举/默认值）（`image_parameters.go:41-78`）。
2. 渠道配置 → `ResolveImageParameters(defs, configured, model)`：只可收窄（Enabled/Values/Min/Max/Step/Default），越权报错；未知 enabled 拒绝（`image_parameters.go:187-261`）。
3. 请求带 `imageParameters` → `ApplyImageParameters`：仅 image 能力；未知/不接受拒绝；false/0 保留；按 binding 写 `AspectRatio/Resolution/Quality/ImageCount/Extra["transparentBackground"]/ProviderOptions[p][k]`（`image_parameters.go:263-313`）。`NormalizeImageParameterValues` 另外会去掉 `size` 键（`request_values.go:33-45`）。

### 4.6 文本三线流式解析（旧 `provider/text` 使用）
`Consume(mime, chunk)` 追加 buffer（仅 `event-stream`）→ 按 `\r?\n\r?\n` 切帧 → 帧内 `event:`/`data:` → `[DONE]` 或 JSON → 默认 payload 错误校验 → 按 wire 分派 Chat/Responses/Claude 事件 → 增量 `EmitText/EmitReasoning` → `Flush` → `Result()` 校验“有终止事实、工具参数完整 JSON、非空内容”并输出 agent 结果 JSON；`StopReason` 归一表与 `terminalEventSeen/stopReasonPresent/streamDoneSeen/reasoningWire` 一同返回（`text_agent_stream_parser.go:59-132, 348-451, 534-583`）。

### 4.7 旧插件包安装与支付 RPC（将被退役的流程）
上传 `.yingce-plugin` → `ParsePluginPackage`（zip 上限/路径白名单/符号链接/manifest/运行入口）→ `ValidateManifest` → 摘要落盘 + 写 registry → `reload()`；支付插件在 reload 中校验 `runtime.backend=rpc`、摘要、`MaterializePaymentBackendFromPackage`（`PaymentRPCBackendCandidates` 找平台可执行件）→ `payment.NewRPCProvider`（`plugincenter/reload.go:120-193`，`package.go:157-196`，`payment_rpc.go`）。W1 无插件中心/支付 RPC，整体退役。

## 5. 包与包之间的连接（Connections）

**入边（谁调用 protocol）**
- `generation`：`protocol_runtime.go`（`RunDeclarative`/`PrepareProtocolCreateRequest`/`UploadProtocolMedia`/`ParseCreate`/轮询/`ExecuteProtocolRequest`）、`protocol_request.go`（`GenerationRequest` 组装、`BuildImageReferences`/`NormalizeMediaInput`/`NormalizeImageParameterValues`）、`protocol_auth.go`（`ManifestAuth` 凭据/签名）、`protocol_result.go`（`ResolveResultMediaURLs`/`TextResultOutput`/`MediaResultOutput`/`RetryableMediaDownload`）、`registry.go`（`LoadOfficialFallbackRegistry`、`Execution=="declarative"`、`WithProtocolRegistry` context 快照）、`capability_image_config.go`（`ResolveImageParameters`）；`engine.go`/`errors_progress_test.go` 等。
- `provider`：`text/*`（`TextAgentStreamParser`/`TextWire`/`GenerationRequest`/`RequestSpec`/`ManifestAuth`）、`legacymedia/*`、`transport/config.go`、`videoprocessing`、`proxy.go`、`capability_normalization.go`（实现/消费 Adapter 与 DTO）。
- `channeladmin`：`service.go:95-105` 回退 `Builtins()`；`catalog_application_0.go:52`、`models.go:82,161,258,312`、`runtime_exports.go:53,96` 经 `ProtocolRegistryPort`/`Resolve`/`List` 做目录、能力归一与模型契约。
- `plugincenter`：`runtime.go`（启动装载/官方包）、`reload.go`（构建 registry、支付/短信限制）、`registry.go`（安装/校验/快照）、`official_packages.go`、`payment_runtime.go`、`application/management_0.go`。
- `payment`：`providers.go:248`（`ValidPaymentMethodID`）、`rpc.go:236`（`PaymentRPCBackendCandidates`）、`types.go`/`app_providers.go`（`ManifestPaymentProvider`）；`sms` 类似消费 `ManifestSMSProvider`。
- `logicalmodel`：`source.go`/`runtime_bridge.go`/`quote.go`/`coverage.go`/`image_parameter_projection.go` 读 `Metadata`/`ImageParameter`。
- `task`：`media.go`、`application/media_runtime.go`/`media_recovery.go`/`media_assets.go` 用 `RetryableMediaDownload`/`MediaReference`；`runtime/billing.go` 读 `metadata`/状态。
- `analytics/api_logs.go:417`：`NormalizeStatus`。
- `handler/plugin.go`、`cmd/server/bootstrap/*`：装配与 HTTP 投影（`ProtocolRegistryPort` 注入）。

**出边（protocol 用什么）**
- **非测试代码只 import 标准库**（逐文件核对：无 `yingce/backend/internal/...`、无 `database/sql`、无 gorm/redis、无 `net/http.Client`；`net/http` 仅用于 `MethodGet/Post/...` 常量与 `http.DetectContentType`）。
- 字节获取只经注入回调：`request_body.go` 的 `FileLoader`；宿主实现见 `generation/protocol_runtime.go:486-490`（`ProtocolMediaBytes`，负责网络/SSRF/大小）。
- 无 SQL 表；不拥有任何持久化数据。`plugincenter` 拥有 `plugin_registry.json` 与插件包文件（`plugincenter/registry.go:215-280`）；`generation`/`task` 拥有任务、轮询、ProviderRequestID；`channeladmin` 拥有渠道/模型配置。

**数据所有权与跨界载体**
- protocol 拥有：`Adapter`/`Registry`/`Manifest`/`RequestSpec`/`GenerationRequest`/`CreateResult`/`PollResult`/`Result`/`Metadata` 类型与注册逻辑；`docs/*.md` 资产（旧）。
- 跨界载体：`GenerationRequest`（generation→adapter）、`RequestSpec`（adapter→generation 执行）、`CreateResult/PollResult`（adapter→generation）、`Metadata`（registry→channeladmin/generation）、`Manifest` bytes（plugincenter→protocol）、`ImageParameter`（channeladmin/logicalmodel→generation→adapter）。

**可画进 02 连接图的边**
- `generation → protocol`：Adapter 六方法 + facet、Registry、`result_rules`/`image_parameters`/`request_values` 纯函数（旧）。
- `provider/{text,image,video,audio} → protocol/api`：实现 Adapter（绿地）；旧 `provider/* → protocol` 同上。
- `channeladmin → protocol`：Registry 读目录/能力（经只读接口）。
- `plugincenter → protocol`：Manifest 校验/装载（旧；W1 无插件中心则退役）。
- `payment → protocol`：旧支付 manifest/RPC 后端（退役）。
- `logicalmodel → protocol`：旧 `ImageParameter` 投影（若迁 generation 则改为 `logicalmodel → generation/api`）。
- `task → protocol`：旧媒体重试分类（应改为 `task → generation` 的公开纯函数或各自实现）。
- `assembly → protocol`：`module.New(api.Deps{Adapters, Manifests})` + `provider.Module.Adapters()`（绿地当前 `assembly/workbench.go:164`、`slice2a_wiring_test.go:238`）。
- 反向：**protocol 不 import 任何业务域**（旧/绿地一致）；绿地为纯 leaf capability。

**时序关系**：`channeladmin`（目录/能力）与 `plugincenter`（装载）在启动/管理期先于 `generation` 执行；`generation` 在任务执行期按每任务取 registry 快照（旧 `WithProtocolRegistry(ctx)`）并调用 adapter；`task` 在终态/媒体恢复期读结果；`analytics` 事后用状态词表。无协议层事件/共享状态。

## 6. 旧实现的架构病灶与反思（反面教材，逐条有证据）

1. **进程级全局可变单例 + 懒初始化 + panic**：`builtinRegistry`/`builtinRegistryMu` 包级 var，`Builtins()` 首次调用构造并 `panic`（`builtin.go:68-90`）；任何拿到 `*Registry` 的代码都能 `Register/Unregister` 改共享表（`registry.go:25-55`）。违反 PR13 G4（`ARCHITECTURE.md:42`：禁包级可变 var/`sync.Once`/后置注入），且让测试/多次启动/插件热载互相污染。若不改：同一进程内“内置协议”可能被中途改写、不可复现。
2. **别名解析无冲突校验、map 遍历不确定**：两个 adapter 可声明同一 alias，`Resolve` 在 `r.adapters` map 上遍历（`registry.go:76-85`），命中结果随机；`IsCapability`/解析错误也会随之不稳定。绿地 `registry/internal/registry.go:42-57` 已用 `byAlias` + 冲突校验修复。
3. **`protocol` 被当作插件平台/支付基础包**：`types.go:331-344` 的 SMS/Payment/Workflow/CanvasNodes/Transforms/Commands/ImportExport 贡献；`manifest.go:269-434` 校验 CheckoutMode/过期策略/支付通知状态；`package.go` 整个 zip 插件容器；`payment_rpc.go` 支付可执行件；`manifest_payment_methods.go` 支付方式；`documentation.go` 内嵌产品文档。根因是旧 `package_roles.go:31-38` 把 `protocol` 归 foundation。后果：支付域/插件中心/文档/解析器的变更都要动 protocol，协议包成为变更磁场；绿地把它们迁出（W1 无插件市场）。
4. **声明式协议长成一门无预算的小语言**：`expression.go` 661 行 + `expression_operators.go` 67 行，30+ 算子、4 套引用/模板语法（`${}`、`{{}}`、旧 `fields`+transform、`$` 算子）；无深度/节点/输出/迭代上限；`$randomInt` 用全局随机；响应侧求值错误被 `manifestResponseString/Media/Usage` 静默吞掉（`manifest_adapter.go:426-453, 381-383`）；未知 `ResultKind` 默认按 video（`manifest_adapter.go:389-397`）；`manifestError` 靠字符串白名单判定（`manifest.go:560-598`）。后果：写错 manifest 表现为“卡 pending/无结果/结果变视频”，排障难；恶意/失控表达式可放大资源。绿地已收成 `{{var}}` 模板（`manifest/internal/manifest.go:285-367`），是全量保留还是兼容旧包需拍板（见 §8）。
5. **在 protocol 里拼公开结果 DTO 并重写媒体 URL**：`result_rules.go:36-104, 167-213` 产出 `{mode,text,images,video,audio,dataUrl,usage}` 并做相对 URL 解析；旧架构为此给 protocol 开两条 media 白名单（`architecture/media_allowances.go:7-11`，且 `architecture/check_test.go:64-65` 把 `request_body.go` 列为不许的协议 map 示例）。这是 generation 的结果投影/资产入库前形态，不是翻译。
6. **多套装载/回退与隐式契约**：`Builtins()`、`RegisterManifest`、`LoadManifest`、`LoadInstalledPlugin`、`LoadInstalledProviders`、`generation.LoadOfficialFallbackRegistry`、`plugincenter.reload` 至少 6 条装载路径；`generation` 用 `Metadata.Execution=="declarative"` 字符串决定执行分支（`generation/registry.go:51,118,130`），`ProtocolRegistryPort` 只是“可变表的只读承诺”（`registry_port.go:3-8`）。绿地应只留 `module.New(Adapters, Manifests)` 一条构造路径。
7. **旧仓做对了什么**（必须承认）：`Adapter` 六方法 + 可选 facet 的单轴端口（PR13 §6.2 点名沿用）；显式 `id→Adapter` 注册表 + 精确优先别名 + `List` 过滤排序；`UnavailableAdapter`/`UnavailableReason` 的“可见的不可用”；`NormalizeStatus` 单一状态词表；`ManifestAuth` 只声明不持密钥 + 宿主 `ApplyProtocolAuth` 独立执行；`FileLoader` 回调把网络/SSRF/大小留在宿主；图片参数的“渠道只可收窄”护栏；`LateResultGrace=2m/24` 等迟到结果精度；插件包的上限/路径白名单/符号链接拒绝（若未来仍需）。

## 7. 绿地怎么落地（按圣经 + ARCHITECTURE.md）

**当前绿地实际落点（本轮查看 `D:\DevProjects\bashArt-greenfield` @ `feat/slice2-w1bc`）**
```text
capability/protocol/
├── api/contract.go        # Capability/Surface/Status 枚举、MediaReference/OutputOptions/GenerationRequest/RequestSpec/Result/CreateResult/PollResult/Metadata/Agent*、Adapter + 4 facets + OptionCapability、Registry 只读接口（250 行）
├── api/deps.go            # Deps{Adapters []Adapter; Manifests [][]byte}（无端口、无 Hook）
├── api/errors.go          # ErrInvalidMetadata/ErrDuplicateAdapter/ErrInvalidManifest…
├── api/contracttest/      # 契约测试 + DepsWithManifests
├── module.go              # 唯一 New(api.Deps)（解析 manifests → registry.New → 冻结），仅 Resolve/List/IsCapability
├── facade.go              # 类型别名 + 常量（零分支）
├── registry/registry.go + internal/registry.go   # 只读表：byID/byAlias/all；构造期校验重复 ID/别名/遮蔽；List 空过滤=全部；ID 排序（127 行）
└── manifest/manifest.go + internal/manifest.go   # 精简 manifest：document{apiVersion,id,version,name,vendor,description,categories,scopes,legacyAliases,enabled,execution,create,poll,cancel,response{...statusMap...}}；`{{var}}` 模板替换 + 路径取值 + media 提取（约 491 行）
```
- 与 PR13 04 §1.3 对照：✅ `Adapter` + facets（`RequestAwareCreateParser`/`AgentAdapter`/`AgentCapability`/`ResultAdapter`/`ResultCapability`/`MediaUploadAdapter`）齐全；✅ `Registry` 不可变、`Resolve` 含 `LegacyAliases`、`List(surface, capability, includeUnavailable)`；✅ `module.New` 构造并冻结、无全局单例；✅ 纯翻译、不持凭据/DB/计费/租约。⚠️ `Surface` 当前只定义 `admin.system-channel`；`api.Metadata` 未带 `QueueAhead`/`Auth` 等旧投影字段（provider 自有）；`assembly` 目前只传 `provider.Module.Adapters()`（`assembly/workbench.go:164`），**Manifests 未在生产装配使用**；`OptionCapability` 是绿地新增（旧无）。
- 与旧文件对应：旧 `adapter.go`/`errors.go`/`types.go` 的核心 → `api/contract.go`；旧 `registry.go` → `registry/`；旧 `manifest.go`（provider 子集）→ `manifest/`；旧 `manifest_adapter.go` 的 create/poll/cancel/response 解析 → 绿地 manifest adapter（已简化）。**旧 `builtin*`/`expression*`/`image_parameters`/`request_body`/`request_values`/`result_rules`/`text_agent_stream_parser`/`manifest_text`/`manifest_message_content`/`package`/`payment_rpc`/`documentation`/`manifest_payment_methods` 在绿地 protocol 不落**，按下面分流。

**业务内核必须保留（按归属）**
| 旧语义 | 绿地归属 | 说明 |
|---|---|---|
| Adapter 六方法 + 4 facets、`UnavailableAdapter` 语义、`RequestSpec.Validate` | `capability/protocol/api`（已落） | 保留 PR13 §1.3 形状；`Unavailable` 用哨兵错误 |
| 显式注册/别名/精确优先/List 过滤排序/IsCapability | `capability/protocol/registry`（已落） | 别名冲突必须构造期拒（旧缺） |
| manifest provider 校验 + 声明式加载 | `capability/protocol/manifest`（已落精简） | 旧 70+ 包兼容性 ❓ |
| `NormalizeStatus` 词表 | `capability/provider`（共享纯函数） | 唯一来源，调用日志复用；不要留在 protocol（绿地已无） |
| 文本三线 wire 判定 + 三线流式状态机 + Claude/OpenAI 多模态消息编码 | `capability/provider/text` | 旧 `textwire.go`/`text_agent_stream_parser.go`/`manifest_text.go`/`manifest_message_content.go`；PR13 04 §1.3 要求 text 统一三线、严禁旧 fallback 链 |
| 13 个内置（文本三线/视频/Agnes）及其硬边界、默认值 | `capability/provider/{text,image,video,audio}` | 04 §1.3 列 image OpenAI/Gemini/Ark/Grok/JiMeng，video Ark/Veo/MiniMax/NewAPI，audio OpenAI/AsyncAudio/Doubao TTS；Agnes/xAI/Novita/即梦等按现有 provider 轴评估 |
| 图片参数声明/收窄/绑定 | `capability/generation`（options/capability 校验）+ 渠道模型配置 | 旧 `image_parameters.go`；W1 不得丢“渠道只可收窄”护栏 |
| 参考媒体角色/顺序 | `capability/generation/reference` + `operation`（GEN-01..03） | 旧 `request_values.go` 的 role 猜测被 GEN-01 显式推导替代 |
| 请求字节编码（JSON/form/multipart/二进制、文件名清洗、FileLoader） | `capability/provider/transport` | 旧 `request_body.go`；绿地 transport 当前不支持 multipart（`transport/internal/transport.go:93-94`），如 W1 需要须补 |
| 结果就绪/迟到等待 2m/24、相对 URL 解析、下载重试分类、输出合同 | `capability/generation/polling` + 结果投影；`task` 复用其公开分类 | 旧 `result_rules.go`；2m/24 与 stage 文案见 distilled/02:28 |
| `binaryPayload`/`streamedJsonAudio`/MP3 嗅探 | `capability/provider/audio`（+ text 如需流式） | 旧 `binary_payload_mime.go`/`manifest_adapter.go` 对应分支 |
| 插件包/支付/文档/支付方式 | 不落（W1 无插件市场、无 RPC 支付） | 若未来恢复：`modules/pluginadmin`、`capability/payment`、文档构建 |

**接入 `assembly` 的方式**：`assembly/workbench.go:164` 已用 `protocol.New(protocolapi.Deps{Adapters: providerModule.Adapters()})`；保持窄注入、不建 Host。若启用 manifest：`Deps.Manifests` 由 assembly 从配置/官方包读取后传入，在 `New` 内一次性解析校验；插件热更新应由 assembly 重建 `Module` 并原子替换只读 `Registry`，不在 protocol 加 `Register`。

**最小验收/测试**
- `capability/protocol` 独立 `go test -race` + `api/contracttest.Run`（`assembly/slice2a_wiring_test.go:118`）；G1–G7 `check.ps1` 0 findings。
- 注册表：重复 ID、重复别名、ID 遮蔽别名、alias==id 拒绝（绿地 `registry_test.go`）；`Resolve` 精确优先；`List` 三类过滤 + includeUnavailable + 排序；空过滤=全部。
- manifest：必填/枚举/路径/方法/状态映射；`{{var}}` 注入；媒体提取；错误路径→failed。
- provider：三线请求形状与响应解析；流式状态机三线；Claude/OpenAI 图片块；视频硬限制表驱动；Agnes 数值边界。
- generation：2m/24 迟到等待、ResultReady、相对 URL、重试分类、图片参数收窄不等式、GEN-01 角色推导。
- 负例：非 JSON 响应、缺任务 ID、成功无结果、未知字段、非法 data URL、非法图片参数、别名冲突。

**推荐实现顺序（切片）**
1. `protocol/api` + `registry`（当前已落，补别名冲突/空过滤/排序测试）→ 2. `manifest` 最小版（当前已落，补错误路径/状态映射/媒体测试；决定是否要旧表达式兼容）→ 3. `provider/{text,image,video,audio}` 实现 Adapter 与硬限制（含旧 `builtin_*` 迁移；text 流式状态机）→ 4. `generation` 承接 `result_rules`/`image_parameters`/`request_values` 语义与 polling 2m/24 → 5. `assembly` 注入 + 契约/端到端假 HTTP 闭环 → 6. 最后评估旧 70+ 官方 manifest 是否需要兼容层（若不需要则彻底删表达式引擎）。

## 8. 开放问题 / 冲突 / legacy-main 对照

**口径异常（工具/清单）**
- `_inventory/source-files.tsv` 的 protocol `lines` 合计 **6,331**（README 表同），但快照实测（`Get-Content` 非测试 .go）为 **6,747**，与 `distilled/02-task-generation-models.md:10` 的 6,747 一致；逐文件 bytes 与 `source-files.tsv` 完全相符。判断：清单 lines 列口径偏旧/误算（可能按 CRLF 或旧版本统计），**relpath 集合与 bytes 无误**，本套文档行数采用实测值。未修改 `source-files.tsv`（范围外）。
- `official_catalog_test.go` 引用仓库根 `plugin-packages/*.yingce-plugin`（≥70 个，测试断言 `len(paths) >= 70`，`official_catalog_test.go:19-26`），快照只含 `backend/`，该目录不在快照内；因此“旧 70+ 官方 manifest 实际用了哪些算子/facet”无法从快照核实 → 见下。

**❓ 需要编码前核实**
1. **声明式引擎的范围**：旧官方包 ≥70 个依赖 `expression.go` 的全量算子/旧 `fields`+transform/`textMessages`/`textInput`/上传/result/agent/streamed/binary 中的哪些能力？绿地当前 manifest 只有 `{{var}}` 模板 + 路径 + `statusMap`。W1 是否要兼容旧官方包（若兼容，运算子/兼容层工作量与安全预算必须单列）；若不兼容，需产品确认旧插件资产退役。**建议**：W1 以 PR13 04 §1.3 列出的内置 provider 轴为主，manifest 只保留最小形态（绿地现状），把“旧 70+ manifest 兼容”列为明确不在 W1 范围。
2. **`interpolateManifestString` 自引用死循环**：`expression.go:499-514` 的 `for {}` 无上限；若模板替换值含 `{{...}}` 可能不终止。需构造复现（路径模板引用 `{{request.prompt}}` 且 prompt 为 `{{request.prompt}}`）并决定修复（单遍/上限）。
3. **`ValidateManifest` 不强制 Documentation**：`builtin_test.go:449-462` 因 `APIVersion:"v1"` 被拒而通过，测试名误导；`official_catalog_test.go:48-55` 与 `builtin_test.go:487-510` 才是真正文档约束。绿地精简 manifest 是否要求文档/描述，需按产品口径定。
4. **`manifestError` 字符串白名单 / `ResultKind` 默认 video / 未知状态→pending**：均是静默兜底；绿地 manifest 有 `statusMap` 后应明确“未知状态报错 vs pending”，以及 `ResultKind` 必填。需与 provider 适配器作者对齐。
5. **绿地契约字段缺口**：`api.CreateResult/PollResult` 无 `QueueAhead`（旧用于 detached 队列退避，`types.go:150-160`、`manifest.go:64-65`），`api.Metadata` 无 `Auth`/`TextWire`/`AgentWire`/`ImageParameters`/`Parameters`。provider 当前自持这些能力（`capability/provider/api/contract.go`）；若 generation 需要按 `QueueAhead` 退避或按 `Auth` 校验渠道配置，需补契约或由 provider 暴露只读查询。**需 provider/generation 作者确认**。
6. **`Surface` 收敛**：旧 5 个 surface；绿地只 `admin.system-channel`。W1 只做 System 渠道（04 §1.1），`user.custom-channel`/`canvas`/`creation`/`agent` 是否在后续切片恢复、恢复时 `List` 过滤语义需预留。`List` 空过滤=全部的行为已在绿地 registry（`registry/internal/registry.go:83,118`）确定。
7. **`providerOptions.<providerID>` 命名空间与 `ImageParameter` 归属**：绿地 `capability/generation` 尚无 image parameter 子包；旧 `image_parameters.go` 的收窄/绑定语义若未承接，会丢 P1 级护栏。需 generation/channeladmin 作者确认落点。
8. **`text_agent_stream_parser` 的去向**：绿地 `capability/provider/text` 目前无 SSE 解析代码（`foundation/sseframe` 只做编码/游标，`sseframe.go:1-3`）；旧 584 行三线状态机是必须保留的业务精度，W1 文本流式若不在范围，需登记为后续切片，不能当“已覆盖”。
9. **`request_body.go` multipart**：绿地 `provider/transport/internal/transport.go:93-94` 明确拒绝 multipart；旧 OpenAI Videos/Images Edit 等用 multipart。若 W1 要这些协议，transport 需补 multipart（而非回退 protocol）。
10. **`manifest_adapter.parse` 的 `TaskID` 空回退 `c.TaskID`、`Result` 空→nil、`stage`/`queueAhead` 语义**：绿地 manifest 未实现 `queueAhead`/`stage`/`agent`/`upload`/`result`；需按 W1 协议清单确认是否补。

**legacy-main 对照**
- `F:\bashart\legacy-main\backend\internal\protocol` 有 **26** 个非测试 `.go`；与 pr10 同名的 26 个文件**逐字节相同**（SHA-256 比对 0 差异），pr10 仅新增 `registry_port.go`（8 行）。因此本域业务语义在两条基线一致；`registry_port.go` 是 pr10 为“运行时快照读”加的端口（对应插件热载/`plugincenter` 形态），legacy-main 没有该形态——**不要把 `ProtocolRegistryPort` 当成旧 main 的业务回补项**。

**跨域待主控确认**
- `plugincenter` 不在 S1–S2 域清单内；它对 protocol 的依赖（`ParsePluginPackage`/`LoadInstalledProviders`/`RegisterManifest`/`payment_rpc`/`documentation`）在 W1 无落点。若主控的 02 连接图仍画 `plugincenter → protocol`，应标注“旧插件中心，W1 不建；相关 protocol 文件明确退役”。`sms` 域同理（旧 `ManifestSMSProvider` 校验在 protocol）。
