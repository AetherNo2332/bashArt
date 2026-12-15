# `protocol.go`

> 域：provider · 角色：厂商协议请求 DTO 集合 + 通用小工具 · 迁移判断：收敛合并 · 代码量：约 105 行

## 1. 角色（承担什么）

provider 根包的“杂项协议形状”文件：包注释声明 provider 汇总供应商协议 DTO、错误语义、URL/请求规则与媒体输入约束（`protocol.go:1`）；内含两个通用小工具与 Seedance/Grok/Gemini 的请求体结构。属于协议 DTO/纯类型层，是旧仓把多厂商 DTO 堆在同一个根包的典型。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`RequestAsMap(value)` 先 `json.Marshal` 再 `json.Unmarshal` 成 `map[string]any`，用于把结构化请求交给协议执行层；两步任一失败即返回 err（`protocol.go:10-21`）。
- ✅ 沿用：`ProgressFromResponse(responseBody)` 委托 `generation.ProgressFromResponse`，只从已成功创建/查询的响应体提取进度（返回 `(int, bool)`）（`:23-26`）。
- ✅ 沿用（协议字段事实）：`SeedanceVideosRequest`：`model/prompt/aspect_ratio/duration/generate_audio?/image_url?/reference_image_urls?/image_urls?/reference_videos?/reference_audios?`（`:28-40`）；`GrokImageRequest`：`model/prompt/image?/n/response_format?/aspect_ratio?/resolution?`，`GrokImageInput{URL}`（`:42-57`）；`GeminiImageRequest`：`contents[]`、`systemInstruction?`、`generationConfig{responseModalities[], imageConfig?{aspectRatio?, imageSize?}}`，part 为 `text` 或 `inlineData{mimeType,data}`（`:59-94`）；`SeedanceAgentPlanRequest`：`model/content[]/ratio/resolution/duration/generate_audio?/watermark?`（`:96-105`）。
- ✅ 沿用：`SeedanceAgentPlanRequest.Content` 是 `[]map[string]interface{}`（未类型化的多模态内容数组），`Watermark *bool`、`GenerateAudio *bool` 用指针区分“未传/显式 false”（`:99-104`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：provider 的 text/image/video/audio 适配器在构建创建请求时使用这些 DTO；`RequestAsMap` 被协议执行层用来把 DTO 变通用对象。
- 下游：`encoding/json`、`generation`（进度提取）；无 IO。
- 跨域边：`provider` 内部 + `generation` 进度读取；这些 DTO 是上游协议形状，不构成跨域契约。绿地里协议 DTO 应归 `capability/provider/<axis>`（或 protocol 适配器）私有。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：把 Seedance（视频）、Grok（图片）、Gemini（图片）、方舟 Agent Plan（视频）四套厂商请求体塞在一个 `protocol.go`，没有按能力轴隔离；任何一个厂商字段变更都会改这个共享文件，正是 PR13 要求“按能力轴隔离、全部实现 `protocol.Adapter`”的原因。
- 反例：`SeedanceAgentPlanRequest.Content` 用 `[]map[string]interface{}`，丢掉了 `reference_image`/`reference_video` 等结构化角色信息，与圣经 GEN-01（参考角色感知，严格区分 first_frame/last_frame/reference）冲突——绿地的视频操作推导必须结构化引用，不能再靠无类型 map 传递。
- 反例：`RequestAsMap` 的 round-trip 会把 `int` 变 `float64`、丢失类型与校验；绿地的 `RequestSpec` 应持有已类型化 body，而不是 JSON 往返转 map。
- 可复用内核：各请求体字段名（`aspect_ratio` vs `ratio`、`image_config.imageSize`、`responseModalities`、`generate_audio` 指针语义）是上游协议的已验证事实，迁移时对照 manifest/表驱动测试逐字段保留。

## 5. 绿地重写落点（What if rewriting）

- 落点：按轴拆进 `capability/provider/video`（Seedance/Ark Plan）、`capability/provider/image`（Grok/Gemini）的适配器内部类型（不导出到 `api`，G1 限制）；`protocol` 只保留 `RequestSpec/BuildCreate` 等翻译契约，不承载厂商 DTO。
- 保留：上述字段名、omitempty 与 `*bool` 的三态语义、Gemini inlineData base64 形状、模型/比例/时长/音频字段。
- 改变：不再有根包共享 `protocol.go`；去掉 `RequestAsMap` 的 JSON round-trip；视频引用改用 `ReferenceInput{Kind,Role,ID}`（GEN-01/02）结构化推导后再渲染进厂商字段。
- 最小测试点：每个适配器 `BuildCreate` 的 JSON golden（字段名/omitempty/指针三态）；进度提取只对成功响应生效；引用角色→厂商字段的 golden。

## 6. 证据

- `backend/internal/provider/protocol.go:1` — 包职责注释。
- `backend/internal/provider/protocol.go:10-26` — `RequestAsMap` 与 `ProgressFromResponse`。
- `backend/internal/provider/protocol.go:28-57` — Seedance 视频与 Grok 图片请求 DTO。
- `backend/internal/provider/protocol.go:59-94` — Gemini 图片请求 DTO 与 inlineData。
- `backend/internal/provider/protocol.go:96-105` — 方舟 Agent Plan 视频请求 DTO（含无类型 Content）。
- `backend/internal/provider/protocol_test.go`（若存在）— DTO 序列化断言。
