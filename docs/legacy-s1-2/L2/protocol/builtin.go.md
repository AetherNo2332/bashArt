# `protocol/builtin.go`

> 域：protocol · 角色：13 个内置适配器 + 通用响应解析 + 状态词表 + 全局 Builtins 单例 · 迁移判断：改判修订 · 代码量：约 807 行

## 1. 角色（承担什么）

旧仓“随宿主二进制发版”的协议适配器工厂集合与共用解析器：文本三线（chat-completion/openai-response/claude-api）与视频适配器注册（newapi、newapi-channel-1/2、xai-video、volcengine-ark-video、volcengine-jimeng-video、gemini-veo、novita-video、minimax-video；`agnes-video` 也在 `Builtins()` 里注册，但其工厂在 `builtin_agnes.go`）。另有 `NormalizeStatus`、`Builtins()` 全局单例、`BundledManifest`。图片/音频/其余文本协议不在 Go 内置里，而由官方声明式插件包提供（见 L1 §7 与 `official_catalog_test.go:19-69`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`builtinAdapter` 用五个函数字段（create/parseCreate/poll/parsePoll/cancel）装配 `Adapter`；缺函数时返回 `unavailable`，缺 cancel 返回“不支持取消”（`builtin.go:14-66`）。
- ✅ 沿用：`Builtins()` 在互斥锁下惰性构造一次性全局注册表，含 13 个 adapter；构造失败直接 `panic`（`builtin.go:68-90`）。**这是旧实现明确的全局可变单例病灶**，见 §4。
- ✅ 沿用：`metadata()` 统一默认：Version `1.0.0`、全 5 个 surface、Enabled/Installable true；text 能力时由 `TextWireForOperation(create)` 算 TextWire（`builtin.go:107-117`）。
- ✅ 沿用：文本三线规则：chat-completion `POST /v1/chat/completions`，默认一条 user message，`mergeExtra` 只允许 `messages/temperature/top_p/max_tokens/stream/tools/response_format` 覆盖（`builtin.go:138-153`）；openai-response `POST /v1/responses`，默认 `input=prompt`，允许 `input/instructions/temperature/top_p/max_output_tokens/stream/tools/text`（`builtin.go:155-171`）；claude-api `POST /v1/messages`，强制 `max_tokens=4096` 默认与 `anthropic-version: 2023-06-01` 头，允许 `max_tokens/system/messages/temperature/top_p/top_k/tools/tool_choice/stream`（`builtin.go:173-191`）；三条线均为同步 `StatusSucceeded` 并解析 text/usage。
- ✅ 沿用：视频内置的默认值与硬限制：
  - `newapi`（OpenAI Videos）：`POST /v1/videos` multipart，`duration` 以字符串 `seconds` 发、`aspectRatio` 以 `size` 发、images → `input_reference`（`builtin.go:193-210`）。
  - `newapi-channel-1`：`POST /v1/videos` JSON，media 数组按 `reference_image/reference_video/reference_voice` 类型拼装，`parameters` 默认 `resolution=720P、ratio=16:9、duration=5`（`builtin.go:250-274`）。
  - `newapi-channel-2`：`POST /v1/video/generations` JSON，`seconds` 默认 `"6"`、`aspect_ratio` 默认 `16:9`，图片/视频/音频分别进 `image_urls/video_urls/audio_urls`（`builtin.go:227-248`）。
  - `xai-video`：默认 `duration=6、aspect_ratio=16:9、resolution=720p`；**不能同时混用首尾帧与角色参考图**；最多 1 张起始图、不支持尾帧；仅 1 张未指定角色图→`image`，多张→`reference_images`（`builtin.go:276-307`）。
  - `volcengine-ark-video`：**最多 9 图 / 3 视频 / 3 音频**；有音频但无图无视频时拒绝“纯音频或文本+音频”；默认 `ratio=16:9、resolution=720p、duration=5`（`builtin.go:309-338`）。
  - `volcengine-jimeng-video`：create `POST CVSync2AsyncSubmitTask` / poll `POST CVSync2AsyncGetResult`，`req_key=model`、`task_id`；`Auth` 声明 `volcengine-v4`（服务 cv、region cn-north-1、apiKey+secretKey）（`builtin.go:340-355`）。
  - `gemini-veo`：`POST /v1beta/models/{model}:predictLongRunning`，poll `GET /v1beta/operations/...`（无前缀补 `operations/`）；**拒绝 `reference_image` 角色参考图**；只取第一张图作为 `inlineData`（`dataMIME`/`dataPayload` 解析 data URL）（`builtin.go:357-380`）。
  - `novita-video`：默认 `duration=5、aspect_ratio=16:9`；拒绝 `reference_image`；只发第一张图为 `image_url`（`builtin.go:382-395`）。
  - `minimax-video`：`POST /v2/video_generation`，content 数组带 `role`，默认 `duration=6`，allow-list 合并 extra `model/prompt/duration/content/resolution/aspect_ratio`（`builtin.go:397-415`）。
- ✅ 沿用：`NormalizeStatus` 是上游状态词表唯一来源：pending=`queued/pending/created/submitted/in_queue/task_status_queued`；processing=`running/processing/in_progress/executing/task_status_running/task_status_processing`；succeeded=`succeeded/success/completed/complete/done/task_status_succeed`；cancelled=`cancelled/canceled/aborted`；failed=`failed/failure/error/expired/task_status_failed`；未知返回空字符串（`builtin.go:667-684`）。宿主旁路（如调用日志）复用同一词表（`analytics/api_logs.go:417`）。
- ✅ 沿用：`parseAsyncCreate` 依次从 `id/task_id/taskId/request_id`、`task.*`、`data.*` 取任务 ID 与状态，取不到 ID 报错，状态缺省 `pending`（`builtin.go:592-610`）；`parseAsyncMediaPoll` 合并 `task`/`data` 后从 `<kind>s`、`data`、`<kind>`、`content`、`<kind>_url/<kind>Url/result_url/url`（video 另加 `object`）收媒体，状态缺省 `processing`；succeeded 但无媒体时 Result=nil（`builtin.go:612-657`）。
- ✅ 沿用：`parseGeminiVeoPoll`：`error` → failed；`done=false` → processing；`done=true` 从 `generateVideoResponse/generatedVideos/...` 提取 URL，无视频时 `StatusSucceeded` 且 Result=nil；`parseGeminiVeoCreate` 用 `name` 作 task id（`builtin.go:534-590`）。
- ✅ 沿用：`parseImageResponse`（b64 补 `data:image/png;base64,`）、`parseAudioResponse`、`parseJiMengCreate/Poll` 等辅助解析仍在文件内（部分无内置 adapter 直接使用，供旧调用或测试）（`builtin.go:497-532, 659-665`）。
- ✅ 沿用（有风险）：`LegacyAliases` 三组：claude-api → `anthropic-messages, claude-messages`；newapi(OpenAI Videos) → `openai-video, openai-videos`；newapi-channel-2 → `newapi-video-generations`（`builtin.go:180, 195, 229`）。
- ❓ `BundledManifest(id)` 只对 `manifestAdapter` 生效，内置 Go adapter 返回 false（`builtin.go:92-105`）；bundled 官方 manifest 由 installer 生成，不在源码内。

## 3. 连接（谁用它 / 它用什么）

- 上游：`channeladmin/service.go:95-105` 在无注入时回退 `protocol.Builtins()`；`generation/protocol_runtime.go:58-65` 无 registry 时回退 `Builtins()`（独立校验）；`generation/registry.go` 另有官方插件回退加载；测试大量直连 `Builtins()`。
- 下游：`net/http`（方法常量）、`net/url`、`strconv`、`strings`、`sync`、`encoding/json`；同包 `expression`/`manifest` 辅助函数不直接调用（除 `NormalizeStatus` 等）。
- 跨域边：`channeladmin → protocol.Builtins`（目录/默认回退）；`generation → protocol.Builtins`（执行回退）；`analytics → protocol.NormalizeStatus`（状态归一）。

## 4. 反思（旧实现的反面教材或可复用内核）

1. **全局单例 + 懒初始化 + panic**：`builtinRegistry` / `builtinRegistryMu` 包级 var、`Builtins()` 首次调用时构造、失败 panic（`builtin.go:68-90`）。违反 PR13 G4“无全局状态”（`ARCHITECTURE.md:42`）；任何包都能拿到共享 `*Registry` 并调用 `Register/Unregister` 改全局行为；测试之间也会互相污染。绿地必须改为 `assembly` 显式注入、`module.New` 一次冻结。
2. **一个文件混 10+ 厂商协议**：807 行里既有通用解析器又有每个厂商的默认值/边界；新增/改一个 provider 要在同一文件里动多处，PR13 04 §1.3 要求按 `provider/{text,image,video,audio}` 能力轴隔离。旧 `official_catalog_test.go:22-26` 显示图片/音频/大量文本协议已迁到声明式 manifest 包，本文件的 Go 内置只剩文本+视频；继续扩充内置会让迁移停滞。
3. **静默默认值**：`newapi-channel-1` 默认 720P/16:9/5s、xai 默认 6s、ark 5s、minimax 6s、novita 5s；这些是厂商真实默认还是历史猜测需要逐条保留或改判（绿地 `provider/video` 当前实现可对照）。默认值藏在协议翻译层而不是请求显式字段时，调用日志无法区分“用户要的”与“适配器补的”。
4. **`parseAsyncMediaPoll` 的宽松兜底**：从 `url`/`object` 等通用键直接抓媒体、状态缺省 processing；上游返回词表外状态（如 `paused`）会被当 processing 一直轮询到超时，需明确这是设计选择还是缺口（`builtin.go:616-627`）。
5. 可复用内核：`NormalizeStatus` 单一词表（注释明确要求宿主旁路复用，`builtin.go:667-669`）；`parseAsyncCreate` 的多层嵌套 ID 提取顺序；文本三线的 allow-list 合并 extra；这些都是线上兼容性打磨。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text`（三线）、`capability/provider/video`（10 个视频内置按 04 §1.3 用 Ark/Veo/MiniMax/NewAPI 等轴重写）、`capability/provider/audio|image`（manifest 或内置，W1 以 PR13 列出的常用项为准）。`capability/protocol` 只留端口/registry/manifest。
- 保留：`NormalizeStatus` 的完整词表与唯一来源（可移 `capability/provider` 共用或 `protocol` 纯函数）；三线请求形状与 `anthropic-version`；各厂商硬限制（xAI 混用、Ark 9/3/3 与纯音频禁止、Gemini/Novita 拒绝参考图、Agnes 见 L2）；alias 表（若历史数据需要）。
- 改变：删除 `Builtins()` 全局；删除 `panic`；不再有“内置 + manifest + 官方插件回退”三套回退路径（`protocol.Builtins`、`generation.LoadOfficialFallbackRegistry`、assert `Execution==declarative`）；厂商默认值显式化并进测试；`metadata()` 全 surface 默认改为只给 W1 需要的 surface。
- 最小测试点：每条线/每个视频适配器的请求形状与解析；硬限制负例；`NormalizeStatus` 全词表（含未知为空）；alias 解析；无全局状态（`Builtins` 不存在，`grep`/G4 检查）。

## 6. 证据

- `backend/internal/protocol/builtin.go:68-105` — 全局 Builtins/BundledManifest。
- `backend/internal/protocol/builtin.go:138-191` — 文本三线。
- `backend/internal/protocol/builtin.go:193-415` — 视频内置全部形状与限制。
- `backend/internal/protocol/builtin.go:459-665` — 响应解析器。
- `backend/internal/protocol/builtin.go:667-684` — `NormalizeStatus` 词表。
- `backend/internal/protocol/official_catalog_test.go:19-69` — 官方包 ≥70 个、图片/音频/文本已迁 manifest。
- `backend/internal/protocol/builtin_test.go:11-59` — 内置目录断言与“已迁出协议不得留宿主机内置”。
- `backend/internal/analytics/api_logs.go:417` — 宿主复用状态词表。
