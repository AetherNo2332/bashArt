# `transport/video_request.go`

> 域：provider · 角色：视频协议请求体构造（Seedance / Agent Plan 载荷与帧角色推断） · 迁移判断：收敛合并 · 代码量：约 215 行

## 1. 角色（承担什么）

旧仓把 **视频协议翻译**（不是传输）写在 `transport`：为 Seedance Videos API 与 Agent Plan（`/contents/generations/tasks`）构造请求体，处理参考图/视频/音频的 URL 取值、首尾帧排序与角色判定、能力开关（生成音频/水印）默认值，以及解析上游错误文案。调用方是 `transport/video.go`；其字段最终落到 `provider.SeedanceVideosRequest` / `provider.SeedanceAgentPlanRequest` 线上 DTO。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`seedanceContent`（`video_request.go:12-43`）按内容顺序组装 Agent Plan 的 `content`：非空 prompt → `{"type":"text"}`；参考图 → `image_url` + `role=videoImageRole(...)`；参考视频 → `video_url` + `role="reference_video"`；参考音频 → `audio_url` + `role="reference_audio"`；`mediaReferenceURL` 失败即返回；`content` 为空 → “请输入视频提示词或连接参考素材”。
- ✅ 沿用：`mediaReferenceURL`（`:202-212`）：`media.URL` 为公网 URL（`provider.IsPublicMediaURL`）/ `asset://` / `data:` 时直接用；否则用非空 `media.DataURL`；都没有 → “参考素材需要公网 URL、asset:// 素材 ID 或 data URL”。
- ✅ 沿用：`ShouldSendNewAPIVideoImages`（`:45-51`）：`Metadata == nil` → `true`；`metadata["videoEditOperation"] == "text_to_video"` → `false`；其他 → `true`。
- ✅ 沿用：能力开关（`:53-59`）：`VideoCapability == nil` 视为支持（音频/水印均 true）；否则仅当 `GenerateAudio.Supported` / `Watermark.Supported` 才下发字段。❓ 该“能力缺失=视为支持”的默认放行与绿地 GEN 能力缺失 fail-closed 的方向可能冲突，编码前需对照绿地能力契约确认是“选项默认值”还是“能力门禁”。
- ✅ 沿用：`SeedanceVideosRequestBody`（`:65-124`）：有参考视频或音频但**没有参考图** → 拒绝（“Seedance 参考视频或参考音频需要同时连接至少 1 张主参考图”）；`Model`、`Prompt`、`AspectRatio=NormalizeSeedanceVideosRatio(Size)`、`Duration=NormalizeSeedanceVideosDuration(VideoSeconds)`；支持音频时 `GenerateAudio` 取 `ParseBool(VideoGenerateAudio, true)`（默认 true）（`:75-78`）。
- ✅ 沿用：图片落位顺序（`:79-100`）：参考图 URL 由 `provider.OpenAIImageInputURL` 得到；若 `videoEditOperation=="reference_to_video"` → 全部进 `ReferenceImageURLs`；否则若 `videoFrameImageURLs` 非空 → 进 `ImageURLs`（首帧、尾帧、其余参考图排序）；否则首图进 `ImageURL`、其余进 `ReferenceImageURLs`。参考视频/音频 URL 由 `legacymedia.SeedanceVideosMediaURL` 得到（`:101-122`）。
- ✅ 沿用：`videoImageRoleOrDefault`（`:146-160`）：显式 `image.Role` 为 `first_frame`/`last_frame` 优先；`reference_to_video` 时一律 `reference_image`；否则 `metadata.videoStartFrameNodeId` / `videoEndFrameNodeId` 与 `image.ID` 匹配时分别判首/尾帧；否则用返回值 fallback（`videoImageRole` 为 `reference_image`）。
- ✅ 沿用：`videoFrameImageURLs`（`:162-200`）：`reference_to_video` 返回 nil；首/尾帧 node id 都空返回 nil；已配置的帧 image.ID 必须出现在参考图里，否则报“已配置的%s参考图未包含在视频请求中”；输出按首帧、尾帧、其余未用图排序（保持 JSON 视频协议结构化帧语义）。
- ✅ 沿用：`seedanceErrorMessage`（`:214-230`）：`state["error"]` 的 `code`/`message` 拼为 `code：message`（或仅 message）；否则取 `state["error_code"]`；都没有返回空串。
- ✅ 沿用：`NewAPIVideoPromptText`/`SeedancePromptText`/`SeedanceVideosPromptText` 均为 `strings.TrimSpace(input.Prompt)`；`seedanceVideosBody` 是 `SeedanceVideosRequestBody` → `provider.RequestAsMap` 的薄包装（`:61-63,126-140`）。
- 🛠️ 相关圣经改判：绿地 `GEN-01` 要求 `DeriveVideoOperation` 严格区分首帧 `first_frame` / 尾帧 `last_frame` / `reference`，`GEN-02/03` 要求统一的 `ParseTaskReferences` / `NormalizeReferenceRole` / `ReferenceGroupKey`（PR13 `greenfield/04-slice2-w1bc-spec.md §1.4`）。旧文件按 `Role` + metadata node id + `videoEditOperation` 三处推断角色/操作，是分散且易错判的旧口径；绿地应把角色/操作推导收敛到 generation，适配器只消费规范化后的引用。

## 3. 连接（谁用它 / 它用什么）

- 上游：`transport/video.go` 的 `runSeedanceVideosTask`（`:183`）、`runSeedanceAgentPlanVideoTask`（`:247`）、`createVideo` 经 `grokVideoBody` 间接用 `ShouldSendNewAPIVideoImages`。
- 下游：`generation`（`Input`/`Media`/`StringField`/`ParseBool`/`Upstream*` 类型）、`provider`（`SeedanceVideosRequest`/`SeedanceAgentPlanRequest`、`OpenAIImageInputURL`、`IsPublicMediaURL`、`RequestAsMap`）、`provider/legacymedia`（比例/秒数归一、媒体 URL）、`kernel`（仅经类型使用）。
- 跨域边：`generation(tool/task 产出的 media 角色与 metadata) → transport/video_request → provider wire DTO`；绿地这条边应拆成 `generation(引用规范化) → protocol.BuildCreate(适配器)`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：这是**协议请求构造**，却位于 `provider/transport`，并依赖 `provider/legacymedia`（旧媒体适配包）与 `provider` 的 wire 类型；绿地协议翻译应属 `capability/protocol` 的 `BuildCreate` 或 `capability/provider/video` 适配器，`transport` 只搬运已构造的 `RequestSpec`（`greenfield/04 §1.3`）。
- 反例：首尾帧语义同时由 `image.Role`、`videoEditOperation`、`videoStartFrameNodeId`/`videoEndFrameNodeId`、以及数组位置暗示——多源真相同步靠调用方；绿地 GEN-01 已改判为单一 `DeriveVideoOperation` + 规范化 role。
- 反例：`videoCapabilitySupportsAudio/Watermark` 在 capability 为 nil 时默认“支持”（fail-open 倾向）；`GenerateAudio` 默认 true、`Watermark` 默认 false 是产品默认，但缺能力声明时仍下发选项是否安全需对照绿地 fail-closed 规则。
- 可复用内核：Seedance 有参考视频/音频时强制至少一张主参考图；`reference_to_video` 与首尾帧两套语义不可混用；配置的帧必须能在请求参考图中找到（缺则显式失败）；参考素材只接受公网 URL/`asset://`/`data:`，否则报错；Agent Plan 与 Videos API 的默认字段默认值（音频 true、水印 false、比例/时长归一）属需保留的协议精度。

## 5. 绿地重写落点（What if rewriting）

- 落点：请求体构造进 `capability/provider/video`（Seedance/Ark/Grok 等适配器的 `BuildCreate`）或 `capability/protocol` 的翻译层；`capability/provider/transport` 不感知 Seedance 字段、不 import `legacymedia`。角色/操作规范化归 `capability/generation`（GEN-01..03）。
- 保留语义：Seedance 参考视频/音频需主参考图；`reference_to_video` 全量进 `reference_image_urls`、首尾帧走 `image_urls` 排序；配置帧缺失报错；参考素材 URL 白名单（公网/`asset://`/`data:`）；Agent Plan 音频默认 true、水印默认 false；Grok 默认 6 秒；错误码拼接规则。
- 必须改变：角色判定只消费 generation 规范化后的引用；去掉 `legacymedia`；能力缺失不再隐式放行（与绿地 GEN fail-closed 对齐，若确认是产品默认需显式声明）；请求构造可脱离 `generation.Input` 全量对象、以纯输入结构单测。
- 最小测试点：参考视频无图拒绝；`reference_to_video` vs 首尾帧两分支；首帧+尾帧+普通图排序；帧 id 不在参考图报错；`text_to_video` 不发送参考图；音频/水印开关三态（capability nil / unsupported / true）；`mediaReferenceURL` 四类取值与错误；错误消息拼接。

## 6. 证据

- `backend/internal/provider/transport/video_request.go:12-51` — `seedanceContent`、`ShouldSendNewAPIVideoImages`。
- `backend/internal/provider/transport/video_request.go:53-124` — 能力开关与 `SeedanceVideosRequestBody` 全流程。
- `backend/internal/provider/transport/video_request.go:142-200` — 角色判定与帧排序。
- `backend/internal/provider/transport/video_request.go:202-230` — 素材 URL 规则与错误提取。
- `backend/internal/provider/transport/video.go:183,247` — 两个调用点。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.3–1.4` — provider 适配器形态与 GEN-01..03 改判。
