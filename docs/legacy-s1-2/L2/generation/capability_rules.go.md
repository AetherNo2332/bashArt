# `capability_rules.go`

> 域：generation · 角色：能力规则（校验阈值、时长/比例、别名、模型特例、旧投影）· 迁移判断：保留并重写 · 代码量：约 407 行（非空）

## 1. 角色（承担什么）

能力声明的“规则总集”：文本/视频处理/视频时长/比例/分辨率/选项别名的校验与判定，视频模型特例（Agnes 2.5），OpenAI 像素默认表查询，旧 quality→resolution 投影。文件头自述是“模型能力的单一真相”（`:1-3`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 文本能力：`ContextWindowTokens ∈ [4096, 10000000]`；`MaxOutputTokens ∈ [256,1000000]` 且 **< ContextWindow**；`PromptMaxChars ∈ [1,1000000]`；图片/视频引用数 `[0,100]`；字节上限 ≥0（`capability_rules.go:29-49`）。
- ✅ 视频处理：`FPSPolicy=keep_source` 不允许 FPSOptions；`user_select` 需 `1–16` 个、`15–120` 且不重复；`MaxSourceSeconds ∈ [0,180]`（默认 180）（`:51-79`）。
- ✅ 视频时长：`range`: `1≤Min≤Max≤3600`、`Step≥1`、`Default∈[Min,Max]` 且 `(Default-Min)%Step==0`；`enum`: `1–100` 个唯一值、`1–3600`、Default 必在 Values（`:81-106`）。
- ✅ 时长判定：enum 精确包含；range `Min≤s≤Max` 且 `(s-Min)%Step==0`；`VideoDurationSpan` 把 >3 个等差枚举描述为区间，否则列出所有值（最多 100 个）（`:135-192`）。
- ✅ 视频比例 `VideoRatioAllowed`：先大小写不敏感精确匹配；否则把 `WxH` 解析为比值，允许与声明比例误差 `<1%`（`|a−b|/b < 0.01`）（`:194-231`）。
- ✅ `NormalizeResolution` 去 `p`、`2k→1440p`、`4k→2160p`、其余补 `p`（`:233-244`）；`CanonicalCapabilityOptionName` 别名 `duration→videoSeconds、aspectRatio→size、resolution→vquality`（`:279-292`）。
- ✅ `IsCapabilityOptionFor` 完全由 `capability_catalog` 派生，text 恒 false；`IsProviderCapabilityOption` 检查 image/video/audio（`:302-323`）。
- ✅ Agnes 2.5 特例：`agnes-video-2.5`：最多 9 图/3 视频/3 音频、视频 200MB/15s、音频 15MB/15s、时长 4–12 默认 5、比例 6 档、分辨率 `720P/960P/2K` 默认 720P、生成音频/水印关闭、操作含 4 种；`-flash`：最多 5 图、0 视频、仅 720P（`:325-363`）。
- ✅ 旧图片 quality 投影 `NormalizeLegacyImageResolutionConfig`：仅当 Resolution 不支持、Quality 支持，且全部 quality 值都在协议允许档位（Grok `1k/2k`、agnes-image `1k/2k/4k`、km-kemei-seedream `1k/1.5k/2k`）时才投影为 Resolution；只改内存（`:395-437`）。
- ✅ `OpenAIImageDefaultPixelSize` 用 `openAIImageDefaultSizeTable` 的 `ratio × {1k,2k,4k}` 精确查表（`:365-393`）。
- ❓ 时长上限两套：能力校验 3600s，目录 `durationSeconds` 86400s，视频处理源时长默认 180s；绿地需明确不同语义（用户选择时长 vs 源视频时长）并统一目录上限。

## 3. 连接（谁用它 / 它用什么）

- 上游：`capability_validate_image/video`、`capability_spec`、`capability_view`、`capability_defaults`、`capability_normalize`、`task_capability_video`、`logicalmodel` 路由/报价（通过 generation）。
- 下游：`capability_catalog`、`kernel`、`model`、`capability_image_size`（OpenAI 表）、`capability_match`（别名规则）。
- 跨域边：`channeladmin` 保存能力时用这些阈值；`logicalmodel` 路由匹配用别名/时长判定；绿地 `capability/generation/submission` 应拥有这些纯规则，channeladmin 经 `api` 或共享 `submission` 纯函数。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：全部数值阈值、枚举上限、1% 比例容差、`(s-Min)%Step`、Agnes 特例、旧投影条件——是必须保留的精度内核。
- 反例：**一个文件 400+ 行混合“校验阈值/模型特例/旧数据迁移/表查询/别名”**，是 god-rule 文件；绿地按 `submission` 的“validator/alias/preset”拆小函数。
- 反例：`ApplyModelSpecificVideoCapability` 按模型名特例 + `strings.Contains` 协议判断，且特例常量与默认表重复；绿地用显式 profile 覆盖而非模型名分支。
- 反例：`normalizeSpecOptions` 的别名映射依赖这里的函数，`capability_match` 也有一份归一；存在两份相似逻辑。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission/internal`（`duration.go`、`ratio.go`、`options.go`、`presets.go` 等纯函数）+ `capability/generation/api` 常量；模型特例数据归 `channeladmin` 种子/profile。
- 保留：所有数值窗口、容差、别名、旧投影的“条件不满足即不动”。
- 改变：拆文件/拆函数；模型特例数据化；目录与校验上限统一；去掉 `model` 协议名判断（由 profile 显式声明）。
- 最小测试：边界值（4095/4096/10000000；MaxOutput≥Context 拒；duration 3600/3601；`(6-4)%3≠0` 拒）；比例 1% 边界；`duration` 别名归一；Agnes flash 0 视频。

## 6. 证据

- `backend/internal/generation/capability_rules.go:29-106` — 文本/视频处理/时长校验。
- `backend/internal/generation/capability_rules.go:135-244` — 时长/比例/分辨率。
- `backend/internal/generation/capability_rules.go:279-363` — 别名、选项归属、Agnes 特例。
- `backend/internal/generation/capability_rules.go:365-437` — OpenAI 表与旧投影。
