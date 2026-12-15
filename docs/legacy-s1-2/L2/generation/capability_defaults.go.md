# `capability_defaults.go`

> 域：generation · 角色：按协议/模型名的默认能力画像与像素预设表 · 迁移判断：改判修订 · 代码量：约 224 行（非空）

## 1. 角色（承担什么）

为没有保存能力 JSON 的渠道模型提供“新建默认值/历史兼容”画像：文本/图片/视频的默认上限、按协议特例（OpenAI、Kemei Seedream、Grok、Ark、即梦、Gemini）与按模型名的修正；并含 OpenAI 图片 `1K/2K/4K` 像素换算表。

## 2. 业务逻辑（可验证的事实）

- ✅ 默认文本：`streaming=true`、上下文 `128000`、`maxOutputTokens=16384`、`PromptMaxChars=32000`；注意默认**不**开启视觉（注释明确由管理员按真实能力开启）（`capability_defaults.go:156-159`）。
- ✅ 默认图片：`PromptMaxChars=32000`、`MaxImages=16`、`MaxImageBytes=30MB`、`MaskSupported=true`、尺寸 `Parameter=size/AllowCustom=true`、质量 `auto|low|medium|high` 默认 `auto`、`MaxOutputs=15`（`:16-25`）。
- ✅ 特例：`openai-image` 自带 10 比例 × 3 档（1k/2k/4k）预设（如 `1:1→1024x1024/2048x2048/2880x2880`、`16:9→1824x1024/2752x1536/3840x2160`）（`:27-30,103-140`）；`km-kemei-seedream` 图片上限 10、禁蒙版、分辨率 `1k/1.5k/2k` 默认 `2k`、只出 1 张；Grok 图片 1 张、`aspect_ratio` 枚举、分辨率 `1k/2k`；Ark 图片禁 quality/透明/响应格式；Gemini 图片最多 4 张、`aspect_ratio` 含 auto、`ResolutionUsesQuality=true`（`:31-79`）。
- ✅ 默认视频：`PromptMaxChars=8000`、最多 9 图/30MB、时长 range `1–15` 步长 1 默认 6、比例 `16:9/9:16/1:1/4:3/3:4/21:9` 默认 16:9、分辨率 `480p..2160p` 默认 `720p`、操作 `text_to_video|image_to_video` 默认 text_to_video（`:160-171`）。
- ✅ 视频特例：即梦 `{5,10}` 默认 5、仅 720p；Veo `{4,6,8}` 默认 6、720p/1080p；Ark/Ark Plan 增 `reference_to_video|audio_to_video`、3 视频/3 音频、200MB/15MB、时长 15s、开启音频；NewAPI Channel1/2 类似；Novita 仅 1 图 10MB、1080p；MiniMax/metaso-h3 时长 4–30、`768P/2K`；Agnes 走特例；`volcengine-mediakit-enhance-video` 仅单源视频、上限 180s、操作 `enhance`（`:172-233`）。
- 🛠️ **默认值只能用于管理端“新建模板/迁移空配置”，绝不能作为运行时缺失 profile 的回退**。旧 `task_capability.go:518-524` 对非 Agnes 视频缺失 profile 直接 `return nil`、对 Agnes 回退默认；`task_capability.go:283-289` 图片缺失也用默认——PR13 greenfield 04 §1.4 锁定“未知模型/缺失 capability profile 必须 `ErrCapabilityUnsupported/Unavailable` fail-closed”，旧行为改判。
- ❓ `DefaultModelCapabilityConfigForModel` 同时构造 Text+Image+Video 三套默认（`:156-234`），即便能力是 video 也带图片默认；旧调用方靠“只用对应字段”区分，容易误用。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task_capability.go` 的管理/自定义路径、`capability_normalize.go`（素材默认）、`channeladmin` 新建模型默认、`providercatalog` 归一化、`logicalmodel` 能力规格。
- 下游：`kernel.FirstNonEmpty`、`model` 接口枚举、本包 `ApplyModelSpecificVideoCapability`、`kemeiSeedreamImagePresets`。
- 跨域边：channeladmin 管理端“模型能力模板” → logicalmodel 路由规格 → task 预检；绿地默认模板归 `channeladmin`（或生成器的只读 seed），generation 运行时只接收已冻结 profile。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：协议特例阈值是旧仓真实渠道打磨值（图片 30MB、视频 9 图/3 视频/200MB 等），是能力目录的种子数据。
- 反例：**默认画像被当成 fail-open 兜底**（Agnes/图片旧路径/自定义渠道），未知模型因此悄悄按默认约束执行；必须改为显式模板 vs 运行时拒绝。
- 反例：按模型名包含判断特例（`grok-imagine-image`）与按协议 switch 混用，渠道新增/改名即漏；应由渠道模型显式声明 profile，默认只在创建时落库。
- `defaultImageSizeValues()` 返回 39 个尺寸与 `openAIImageDefaultSizeTable` 重复维护，靠校验保证一致；绿地应数据驱动（一张表派生 values+presets）。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/channeladmin`（新建渠道模型的能力默认模板/种子数据，落 `channel_models.capability_config_json`）+ `capability/generation/submission` 只读默认常量（如需要默认值测试）。
- 保留：阈值与预设数据、协议特例表；改变：移除运行时 fallback 入口；把“模型名特例”转成显式 profile 字段。
- 最小测试：缺失 profile 时 Freeze/Validate 返回 `ErrCapabilityUnsupported/Unavailable`；默认模板生成后经 `NormalizeCapabilitySpec` 通过；OpenAI 预设与尺寸值一致。

## 6. 证据

- `backend/internal/generation/capability_defaults.go:16-92` — 图片默认与协议特例。
- `backend/internal/generation/capability_defaults.go:103-140` — OpenAI 像素表与展开。
- `backend/internal/generation/capability_defaults.go:156-234` — 文本/视频默认与协议特例。
- 相关：`backend/internal/generation/task_capability.go:283-289,518-528`（默认兜底/fail-open）。
