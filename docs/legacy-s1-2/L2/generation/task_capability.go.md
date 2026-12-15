# `task_capability.go`

> 域：generation · 角色：任务输入边界的能力校验适配器（TaskValidator）· 迁移判断：改判修订 · 代码量：约 308 行（非空）

## 1. 角色（承担什么）

任务提交/预检时的能力校验桥：把任务输入 JSON → `Input`，按 `mode` 分派（text thinking/引用、workflow 校验、image/video 能力校验、audio 直通）；通过注入的 `Lookup` 查渠道模型能力事实、`Normalize` 调归一化、`ValidateThinking/ValidateWorkflow` 调宿主校验。是旧 generation 与 task/logicalmodel 的耦合点。

## 2. 业务逻辑（可验证的事实）

- ✅ `ValidateTaskCapability(raw)`：严格要求单个 JSON 对象（多帧/尾随内容报“任务输入格式无效”）；校验可**就地修改**输入（size/参数归一），无论成功失败都返回修改后的 JSON（`:92-117`）。
- ✅ `mode=text`：校验 thinking 级别→`CapabilityArgumentError("thinkingLevel","unsupported_value")`；再校验文本引用（`:205-215`）。
- ✅ `mode` 非 text/image/video/audio（例如空）直接放行（`:217-221`）——❓ 未识别的 mode 不在 generation 拒绝；绿地在 capability 入口应 `ErrCapabilityUnsupported`。
- ✅ workflow 接口（`runninghub-workflow-image/video/audio`、`runninghub`）：只校验提示词长度与 `ValidateWorkflow`，不做能力画像校验（`:223-233`）。
- ✅ `audio`：直接放行（专用能力表只覆盖 image/video）（`:235-241`）。
- ✅ 渠道 ID：优先 `Config.ChannelID`；否则从 `BaseURL` 解析系统渠道 ID（`SystemChannelIDFromBaseURL`：按 `/api/ai/system/`、`/api/` 从后往前取，排除 `v1/v1beta/v2/v3/plan/ai`，且不能含多余 slash）；仍为空 → 自定义渠道路径（`:243-255,131-185`）。
- ✅ 系统渠道：`Lookup(channelID, ChannelModelKey(config))` 查不到/出错 → `当前系统渠道模型未配置或已停用`；image→`validateManagedImage`、否则→`validateManagedVideo`（`:257-270`）。
- ✅ 管理图片：归一化失败→“能力参数无效”；用 `DefaultImageCapabilityConfig` 兜底再被 profile 覆盖；`ApplyModelSpecificImageCapability`；旧线路补预设；`ImageSizePresetReadyError` 缺失即拒；最后 `validateImageTaskWithResolvedSize`（`:273-309`）。
- ✅ 管理视频：profile 解码失败/缺 Video→拒；归一化失败→拒；`ApplyAutoDLVideoScreenSpec`、`ApplyFixedVideoResolution`；回写 size/vquality 到输入；`ValidateVideoTask`（`:311-342`）。
- ✅ 文本引用：无图片/视频或 workflow 接口→通过；渠道为空时：有 `Config.CapabilityConfig.Text` 则按其引用限制，否则**通过**；系统渠道查不到→拒；profile 空/缺 Text→用空 `TextReferenceConfig{}` 限制（只允许无图无视频）；否则按 profile（`:344-402`）。
- ✅ `ValidateTextReferenceLimits`：有图但 MaxImages≤0→拒；有视频但 MaxVideos≤0→拒；超数量拒；超字节拒（`:404-442`）。`ValidateModelPromptLength` 按 runes 计，超长不截断并报实际字符数（`:458-476`）。
- 🛠️ **fail-open 集中地（PR13 点名）**：自定义视频缺 `CapabilityConfig/Video` 且非 Agnes 时 `return nil`（`:516-524`）；Agnes 则回退 `DefaultModelCapabilityConfigForModel`（`:526`）；自定义图片用 `DefaultImageCapabilityConfig` 兜底（`:480-488`）；`config==nil` 时按任务输入中的 `CapabilityConfig` 信任（`:484-488,516`）；输入反序列化失败 `return nil`（`:197-203`）；文本缺能力时放行（`:360-368`）；无渠道时放行（`:251-253` 走自定义分支）。
- 🛠️ 以上与 greenfield 04 §1.4“禁止 fail-open；未知模型/缺失 capability profile 必须 `ErrCapabilityUnsupported/Unavailable`”直接冲突，绿地全部改判为拒绝。

## 3. 连接（谁用它 / 它用什么）

- 上游：`logicalmodel/runtime_bridge.go:74-96` 创建 `TaskValidator{Lookup: repo.ChannelModelByKey,...}` 并调用 `ValidateTaskCapability`；`logicalmodel/runtime_attempts.go:311,450`、`runtime_quote.go:31`、`runtime_exports.go:105` 经此校验后替换输入。
- 下游：`capability_image_*`、`capability_validate_*`、`capability_rules`、`kernel`、`model`。
- 跨域边：**logicalmodel → generation（Lookup 回调查 `channel_models`）→ 归一化**；`task` 预检依赖 logicalmodel 的 validate 包装。绿地：能力校验归 `capability/generation/submission` 纯函数，profile 由 `task`/`assembly` 从 channeladmin 目录取后传入；不能反过来由 generation 通过回调查库。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：入参边界校验顺序（thinking→引用→能力→尺寸→参数）、尾随 JSON 拒绝、按 runes 报超长且不截断、错误带字段、system 渠道 vs 自定义渠道的区分意图。
- 反例：**God Validator**：一个结构 4 个函数字段（Lookup/Normalize/ValidateThinking/ValidateWorkflow），分派 6 条路径，依赖宿主；`Lookup` 回调穿透到 repository（`logicalmodel/runtime_bridge.go:74-83`）。
- 反例：fail-open 六处（见上）使未知模型/缺失 profile 静默通过；`ValidateTaskCapability` 校验失败仍把修改后的输入返回（`:110-115`），调用方若忽略错误会把半归一化输入落库。
- 反例：`SystemChannelIDFromBaseURL` 从 URL 反推渠道 ID（`:131-185`），把“BaseURL 格式”当业务身份，极易误判。
- 反例：`validateTaskCapability` 反序列化失败直接 `return nil`（`:197-203`），完全吞错。
- 反例：`normalize` 通过 JSON 编解码往返模型配置（`:42-61`）；`normalized` 固定按 "image" 归一（`:63-72`），无法复用视频。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission`（`ValidateRequest(profile, request)` / `Freeze` 纯函数）+ `capability/task` 的 `Preflight`（取 profile → 调 generation → 返回 `ErrCapabilityUnsupported/Unavailable`）；`capability/logicalmodel` 只负责选路/报价，不再持有 TaskValidator。
- 保留：JSON 严格解码、thinking/引用/数量/字节/提示词 runes、尺寸解析回写、workflow 提示词长度。
- 改变：删掉 Lookup/Normalize/ValidateThinking/ValidateWorkflow 回调，改为显式入参（profile、normalized option 定义）；所有 fail-open 改 fail-closed；不再从 BaseURL 反推渠道；不支持 mode → `ErrCapabilityUnsupported`；错误不返回半成品输入（返回 error 或新值）。
- 最小测试：未知 mode 拒绝；缺 profile（image/video/text）拒绝；`CapabilityConfig` 三元组缺失拒绝；非法 JSON 拒绝；超长提示词报实际字符数；有图但 MaxImages=0 拒绝。

## 6. 证据

- `backend/internal/generation/task_capability.go:96-185` — 入口、严格解码、渠道 ID 反推。
- `backend/internal/generation/task_capability.go:187-342` — 分派与托管图片/视频校验。
- `backend/internal/generation/task_capability.go:344-476` — 文本引用与提示词长度。
- `backend/internal/generation/task_capability.go:478-548` — 自定义渠道与 fail-open（518-524）。
- 调用点：`backend/internal/logicalmodel/runtime_bridge.go:74-96`、`runtime_quote.go:31`。
