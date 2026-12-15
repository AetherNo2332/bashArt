# `protocol/manifest_adapter.go`

> 域：protocol · 角色：声明式 manifest 的运行期 Adapter 实现 · 迁移判断：保留并重写 · 代码量：约 588 行

## 1. 角色（承担什么）

把一份已校验/归一化的 `Manifest` 变成 `Adapter`：`manifestAdapter` 实现 create/poll/cancel/upload/result/agent 全部面，负责请求组装、create/poll 解析、媒体提取、二进制/流式 JSON 音频解码，以及按请求校验表达式。它是“manifest 引擎”的运行期主体。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`AgentAvailable` = `Agent != nil && AgentResponse != nil`；`ResultAvailable` = `ResultOperation != nil`；`UploadKinds` 返回 upload 声明的 kinds（`manifest_adapter.go:24-35`）。
- ✅ 沿用：`BuildUpload` 把当前单个 media 投影进 env `{"media": mediaValues[0]}` 后构建 upload 请求；`ParseUpload` 读响应对象、按 `Upload.ID` 表达式取素材 ID，为空报“上游素材上传没有返回素材 ID”（`manifest_adapter.go:37-58`）。
- ✅ 沿用：`BuildCreate` 先 `ApplyImageParameters`、再 `validateManifestRequest`（validations），再 `buildManifestOperation(Create, Auth, request, "")`；无 `Contributes.Providers` 报错（`manifest_adapter.go:60-72`）。
- ✅ 沿用：`BuildAgent` 把 agent 请求包成 `GenerationRequest{Model, Extra:{"agent": c.Request}}`；`ParseAgent` 取 `TextPaths`/`ReasoningPaths`，`Usage` 表达式求值后 `manifestObject`，`ToolCallsPath` 数组逐项取 ID/Name/Args（Args 允许对象→JSON 文本），签名按声明路径取首个非空 string；Name 为空丢弃、ID 为空用 `call_<sha256(body#index) 前 8 字节>`；`ToolCallsPath` 空则直接返回（`manifest_adapter.go:74-130`）。
- ✅ 沿用：`ParseCreate` → `ParseCreateWithRequest`：`StreamedJSONAudio` 分支先走流式音频（格式取 `request.Extra["audioFormat"]`）；`BinaryPayload` 分支把整包当单个媒体；否则 `decodeObject` 后 `parse(payload, PollContext{Model: request.Model, Request: request})`（`manifest_adapter.go:132-153`）。
- ✅ 沿用：流式 JSON 音频：总大小上限 **64 MiB**；既支持连续 JSON 对象也支持 `data:` 行；`code/status_code/statusCode` 非空且不是 `0/ok/success/succeeded` 时按失败返回（message 取 `message/msg/error.message`，缺省“上游返回失败状态”）；音频取 `data/audio/audio.data`（支持标准与 Raw base64）；usage 取 `usage`；无音频数据报错；MIME：`wav→audio/wav`、`ogg_opus/ogg→audio/ogg`、`pcm→audio/pcm`、其余 `audio/mpeg`；结果 `StatusSucceeded` + `Audios` 单个 data URL（`manifest_adapter.go:155-248`）。
- ✅ 沿用：`binaryPayloadCreateResult`：空体报错；`detectBinaryPayloadMime` 后按 `resultKind` 放 Images/Videos/Audios；非 image/video/audio 报错（`manifest_adapter.go:276-294`）。
- ✅ 沿用：`BuildPoll/BuildCancel/BuildResult`：缺对应操作报错；poll/cancel/result 把 `request.Model` 置为 `c.Model` 后按模板构建，`taskId` 用 `c.TaskID`（`manifest_adapter.go:296-330`）。
- ✅ 沿用：`parse(payload, c)` 的顺序与回退：env = `{response, taskId, baseUrl(去尾斜杠), request}`；TaskID：模板 → `TaskIDPaths` 首字符串 → `c.TaskID`；Status：模板 → `StatusPaths` → `NormalizeStatus` → 缺省 `pending`；Message：模板 → `MessagePaths`；任一 `ErrorPaths` 命中（`manifestError`）→ 强制 `failed`；Stage 模板；QueueAhead 模板求值后 `max(0,int)`，缺省 -1（`manifest_adapter.go:332-366`；`manifest.go:560-598`）。
- ✅ 沿用：`Result`：Text/Reasoning 模板→paths；Images/Videos/Audios 模板（`manifestResponseMedia`）；Usage 模板；再按旧 `ResultURLPaths`+`ResultPaths` 追加（默认 Kind 用 `ResultKind`，`image`/`audio` 之外**默认按 video**）；若状态仍 pending 但已有 text/媒体 → 置 `succeeded`；若结果全空 → `Result=nil`（`manifest_adapter.go:367-407`）。
- ✅ 沿用：`validateManifestRequest`：env 只有 `request`；逐条 `Assert` 求值，表达式错误→“协议参数校验表达式错误”；truthy 不成立→返回 `rule.Message`（`manifest_adapter.go:409-424`）。
- ✅ 沿用：`manifestResponseString`：模板求值错误→返回空串（静默）；值按数组归一后逐项 trim 再拼接；`manifestResponseMedia` 求值错误→返回 nil（静默）（`manifest_adapter.go:426-453`）。
- ✅ 沿用：`mediaReferencesFromManifestValue`：字符串 data:→DataURL 否则 URL；map 取 `id/url/dataUrl/kind/role/mimeType/name/order/weight/ephemeral`，URL 回退 `file_url/fileUrl/image_url/imageUrl/video_url/videoUrl/audio_url/audioUrl/uri`，DataURL 回退 `data_url/b64_json`；裸 base64 按 kind/hint 补 `data:<mime>;base64,`；URL 与 DataURL 都空则丢（`manifest_adapter.go:455-535`）。
- ✅ 沿用：`mediaPathValues`：字符串值若含 Markdown 图片 `![...](url)` 提取多个 URL；含 `<video ... src=...>` 提取；否则整体作为 URL；数组取 string 或对象的 `url/file_url/fileUrl/video_url/videoUrl/image_url/imageUrl`（`manifest_adapter.go:537-588`）。
- ❓ 静默回退：响应模板求值失败被吞成空/缺字段；状态未知→pending；`ResultKind` 未知→video；`manifestError` 用字符串白名单判断（`""/"0"/"ok"/"success"/"succeeded"/"true"` 与数值 0 视为无错，其余任何非零/非空/对象都算错）——语义靠约定，不是强类型错误。
- ❓ `decodeJSONFrames`：先尝试连续 `json.Decoder`（读到 EOF 直接返回）；解码失败才按行/`data:` 回退；二者混排时行为取决于首个失败位置（`manifest_adapter.go:202-235`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`manifest.go:253-267` 的 `loadDeclarativeManifest(Provider)` 返回 `manifestAdapter`；`plugincenter/reload.go:85` 装载；`generation` 通过 `Adapter` 六方法 + `RequestAwareCreateParser`/`AgentAdapter`/`AgentCapability`/`ResultAdapter`/`MediaUploadAdapter` 调用。
- 下游：仅标准库（bytes/context/crypto/sha256/base64/json/fmt/io/regexp/strings）；复用同包 `expression.go`、`manifest_request.go`、`manifest_values.go`、`image_parameters.go`、`binary_payload_mime.go`、`manifest.go`。
- 跨域边：`plugincenter → protocol.manifestAdapter`（装载）；`generation → Adapter`（执行）；`provider` 若以 manifest 形态提供协议则经此。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：声明式协议的主干（模板→请求、路径映射→响应、错误路径→failed、媒体提取、结果就绪推断、流式音频/二进制响应）覆盖了大量真实上游，且有 70+ 官方包与大量表驱动测试（`official_catalog_test.go` 27 个 Test）。PR13 04 §1.3 要求“编译期注册 + 声明式 JSON manifest 加载”，方向保留。
- 太胖：588 行单文件承载 7 类适配面 + 8 种媒体来源 + 3 种响应形态（JSON/二进制/流式音频）+ 文本/图片/视频/音频全部能力。绿地 `capability/protocol/manifest/internal/manifest.go` 约 491 行只保留基础模板 + `statusMap`，是更小的起点；若需 streamed/binary/agent 能力再按需加。
- 关键风险是**错误静默**：响应模板/usage/media 表达式错误被吞；未知状态当 pending；未知 `ResultKind` 当 video。对“上游返回错误但 HTTP 2xx”的场景，只能依赖 `ErrorPaths` 正确定义；一旦 manifest 写错，表现为“卡在 pending / 无结果 / 结果变成视频”，排障成本高。绿地应把解析失败显式化为错误（至少未知 resultKind、模板求值失败），并对旧 70+ manifest 做兼容开关评估。
- 媒体提取的兼容启发（Markdown 图片、HTML video、`b64_json`、`image_url` 等）是线上现实，但也是隐藏魔法；应表驱动并注明来源协议。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/protocol/manifest/`（当前绿地：`manifest.go` 门面 + `internal/manifest.go`）；重能力（streamed JSON audio、binary、tool-calls）如 W1 需要，优先落在 `capability/provider/audio|text` 的专用适配器，而不是把 manifest 引擎扩成通用解释器。
- 保留：create/poll/cancel/upload/result/agent 的响应解析语义；错误路径强制 failed；pending+有结果→succeeded 的兼容推断（若保留须有测试）；媒体 URL/data URL 归一；`ResultReady` 与迟到结果等待的衔接（见 `result_rules.go`）。
- 改变：解析失败不静默（模板错误、未知 resultKind、非 media 二进制）；去掉 `TaskID` 空回退 `c.TaskID` 的隐式行为或明确注释；`QueueAhead`/`Stage` 是否保留取决于 generation 是否需要队列退避（当前绿地契约未带 QueueAhead）；`MediaUploadAdapter` 上传步骤需按 04 §1.3 的 facet 保留。
- 最小测试点：模板请求路径/头/query/body；响应错误路径→failed；媒体模板/旧路径；pending+结果→succeeded；空结果→Result nil；流式音频业务错误/拼接；二进制 MIME；tool call 合成 ID；上传解析。

## 6. 证据

- `backend/internal/protocol/manifest_adapter.go:24-72` — 能力探针/上传/创建前置校验。
- `backend/internal/protocol/manifest_adapter.go:74-153` — agent 与 create 分支。
- `backend/internal/protocol/manifest_adapter.go:155-248` — 流式 JSON 音频。
- `backend/internal/protocol/manifest_adapter.go:296-424` — poll/cancel/result 与 parse/校验。
- `backend/internal/protocol/manifest_adapter.go:426-588` — 响应字符串/媒体提取/旧媒体路径。
- `backend/internal/protocol/official_catalog_test.go` — 官方 manifest 协议的表驱动断言（27 个 Test）。
- 绿地对照：`capability/protocol/manifest/internal/manifest.go:44-113`（精简 document 形状）。
