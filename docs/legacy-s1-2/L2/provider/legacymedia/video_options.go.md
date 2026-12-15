# `video_options.go`

> 域：provider · 角色：图片/Seedance 参数归一默认值 + 纯计算杂项（被 transport 反向复用） · 迁移判断：收敛合并（拆回各轴） · 代码量：约 159 行

## 1. 角色（承担什么）

一个“参数选项”杂项文件，混放三组纯函数：(a) 图片能力开关与尺寸/档位选择（`ImageQualitySupported`、`ImageTransparentBackgroundSupported`、`ImageSizeParameter`、`ImageSizeParameterWithTier`）；(b) Seedance 视频尺寸/时长/比例/分辨率归一与 `IsAutomaticVideoResolution`；(c) `ImageDimensionGCD` 与 `ParseFloat`。它被 `image_openai.go`/`image_ark.go`/`audio.go` 调用，也被**另一个子包** `provider/transport/video.go`、`video_request.go` 调用，是 `legacymedia` 充当 transport 工具库的证据。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：图片能力开关：`ImageQualitySupported` 与 `ImageTransparentBackgroundSupported` 在 profile 为 nil 时返回 **true**（无能力配置=支持）；否则读 `Quality.Supported`/`TransparentBackground.Supported`（`video_options.go:9-15`）。
- ✅ 沿用：`ImageSizeParameter(profile,value)`：nil profile → `("size", NormalizePixelSize(value))`；`auto` → 不传；空 → 用 `profile.Size.Default`；`Size.Parameter=="size"` → `("size", NormalizePixelSize(v))`；`=="aspect_ratio"` → `("aspect_ratio", NormalizeImageAspectRatio(v))`；其他参数名 → 不传（`:17-36`）。
- ✅ 沿用：`ImageSizeParameterWithTier(profile,size,resolution)`：仅当 profile 非空、`DeclaredImageResolutionTier(resolution)` 非空、`Size.Parameter=="size"` 且 size 为空/`auto` 时：先从 `Size.Default`（或其归一比例）在 `Presets` 找默认比例，再找**同 tier 且同比例**的预设尺寸；没有就退而取同 tier 的第一个预设；都无则回落 `ImageSizeParameter`（`:38-62`）。
- ✅ 遗留事实：`ImageDimensionGCD` 用欧几里得算法求最大公约数，`left<1` 归一为 1（`:64-72`）——**全仓无调用方**（`generation/capability_match.go:277` 有同名私有副本）。`IsAutomaticVideoResolution` 把 `""|auto|default|medium|high` 判为自动（`:88-95`）——本包无调用方，`generation/capability_screen_apply.go:17`、`drama/settings.go:331` 各有独立副本。
- ✅ 沿用（Seedance 数值）：`NormalizeVideoSize`：空/auto→空；含 `x` 原样；`9:16|2:3|3:4` → `720x1280`；其余 → `1280x720`（`:74-86`）。
- ✅ 沿用（Seedance 数值）：`NormalizeSeedanceDuration`：`"-1"` → `-1`（哨兵值，透传给上游）；非数字或 ≤0 → 默认 `5` 秒；其余原值。`NormalizeSeedanceVideosDuration` 直接别名（`:97-110`）。
- ✅ 沿用（Seedance 数值）：`NormalizeSeedanceRatio`：空/auto/adaptive→`adaptive`；白名单 `16:9,9:16,1:1,4:3,3:4,21:9` 原样；其他→`adaptive`。`NormalizeSeedanceVideosRatio`：`adaptive` 时改 `16:9`（旧 `/videos` 不接受 adaptive）（`:112-131`）。
- ✅ 沿用（Seedance 数值）：`NormalizeSeedanceResolution`：去尾 `p`；`4k→2160`；白名单 `480/720/1080/2160` 之外：`low→480`、其余→`720`；输出 `+p`；模型名含 `fast` 时 1080/2160 夹到 `720p`（`:133-151`）。
- ✅ 沿用：`ParseFloat`：去空白解析；解析失败**或数值为 0** → 回退 `fallback`（`:153-159`）；被 `audio.go:35` 用作 `AudioSpeed` 默认 1（所以 `"0"` 也会变回 1）。
- ❓ 待确认：默认值 `5s`/`720p`/`adaptive`/`16:9`、`4k→2160p`、`fast→720p` 均硬编码在 provider；绿地应由能力 profile/manifest 声明“可选值+默认”，否则不同模型会被套同一默认。`NormalizeSeedanceRatio` 未知值静默变 `adaptive`、`NormalizeSeedanceResolution` 未知值静默变 `720p`，属于 fail-open 式降级。

## 3. 连接（谁用它 / 它用什么）

- 上游：`image_openai.go:94-100,136-142`、`image_ark.go:41`（图片能力/尺寸）；`audio.go:35`（`ParseFloat`）；`transport/video.go:159,261-263,419` 与 `transport/video_request.go:72-73`（Seedance 选项）；bootstrap 测试 `legacy_step16_provider_contracts_test.go:119` 直接引用 `ImageSizeParameterWithTier`。
- 下游：`generation`（`ImageCapabilityConfig`、`NormalizePixelSize/NormalizeImageAspectRatio/DeclaredImageResolutionTier/NormalizeDeclaredImageRatio`、`Config.ImageResolution/Quality`）、`strconv/strings`。
- 跨域边：`provider/transport → provider/legacymedia`（同域但跨子包反向依赖）；`provider/legacymedia → generation` 的类型与归一函数。绿地应各轴内聚，不保留此共享杂项包。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：**文件按“选项”而不是按轴/所有权聚类**：图片能力门控、Seedance 参数、通用数学函数混在一起；`transport`（视频请求构造）为了几个 normalize 反过来依赖 `legacymedia`，使一个本该被替换的旧包成为 transport 的依赖，影响后续删除 legacymedia。
- 反例：与 `generation` 重复实现（`NormalizeVideoResolution`/`IsAutomaticVideoResolution`/`imageDimensionGCD`），且已出现死代码（`ImageDimensionGCD`、`IsAutomaticVideoResolution`）——两份实现迟早漂移。
- 反例：nil profile → 能力“支持”的默认（fail-open）；未知 ratio/resolution 静默落到 `adaptive`/`720p`；`low` 与 `fast` 的夹取规则绑定具体模型名子串 `fast`——都是把厂商/模型知识硬编码进通用 provider。
- 可复用内核（要保留的业务规则）：Seedance `-1` 时长哨兵、默认 5 秒、比例白名单、分辨率白名单与 `4k→2160p`、fast 模型夹到 720p、旧 `/videos` 的 adaptive→16:9、竖屏尺寸→720x1280、`ImageSizeParameterWithTier` 的“默认比例 + 声明档位”选预设算法、声明能力开关控制可选字段。
- 最小测试点：`-1`/`0`/`abc` 时长；各比例白名单与未知→adaptive；`4k`/`low`/`1080p`/`fast` 分辨率；tier 预设选择（同比例优先、跨比例回落、缺失回落）；nil profile 行为（新口径应拒绝）。

## 5. 绿地重写落点（What if rewriting）

- 落点：拆三处——图片能力/尺寸映射 → `capability/provider/image/internal`（或能力规格在 `capability/generation`）；Seedance 视频选项 → `capability/provider/video/internal`（默认/枚举来自 manifest 或 capability profile）；`ParseFloat` → `audio` 适配器局部。`transport` 只依赖自身请求类型，不依赖 `legacymedia`。
- 必须保留：上述 Seedance 数值规则（作为能力声明的默认值/迁移时的兼容映射，逐条带测试）；`ImageSizeParameterWithTier` 的选预设算法；`ImageSizeParameter` 的 `size|aspect_ratio` 参数名映射。
- 必须改变：删除死代码与重复实现；nil profile fail-closed（圣经 §1.4）；未知枚举显式报错或按能力默认并在回执中体现，不静默降级；`fast`/`4k` 规则改为能力声明而非模型名猜。
- 最小测试点：上述各条 + 拆分后 `transport` 不再 import `legacymedia`（依赖守卫）。

## 6. 证据

- `backend/internal/provider/legacymedia/video_options.go:9-62` — 图片能力默认、尺寸参数与 tier 预设选择。
- `backend/internal/provider/legacymedia/video_options.go:64-95` — GCD 与 `IsAutomaticVideoResolution`（无调用方）。
- `backend/internal/provider/legacymedia/video_options.go:97-159` — Seedance 时长/比例/分辨率/尺寸默认与 `ParseFloat`。
- `backend/internal/provider/transport/video.go:159,261-263,419`、`video_request.go:72-73` — transport 跨子包复用。
- `backend/internal/generation/capability_match.go:277`、`capability_screen_apply.go:17`、`drama/settings.go:331` — 重复实现。
- `backend/cmd/server/bootstrap/legacy_step16_provider_contracts_test.go:119` — `ImageSizeParameterWithTier` 暴露面。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.3, §1.4` — 四轴 provider 与能力 fail-closed。
