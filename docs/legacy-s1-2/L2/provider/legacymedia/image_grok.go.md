# `image_grok.go`

> 域：provider · 角色：Grok 图片适配器（aspect_ratio 协议 + 尺寸/比例启发式映射） · 迁移判断：保留并重写 · 代码量：约 138 行

## 1. 角色（承担什么）

Grok 图片的手写旧协议：文生图 POST `/images/generations`，带 1 张参考图时改走 `/images/edits`。它把统一的 `Config.Size` 与 `ImageResolution/Quality` 转换成 xAI Imagine 的 `aspect_ratio`/`resolution` 字段，是“厂商参数映射”最重的一个图片适配器。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`RunGrokImageTask` 调 `GrokImageRequestBody` 得到 body+path，`PostJSON` 发请求，解析 `generation.ImageResponse` 后交给 `ImageDataURLs`（`image_grok.go:14-24`）。
- ✅ 沿用：请求体：`Model`、`Prompt=withSystemPrompt(...)`、`N=1`、`ResponseFormat=generation.GrokImageResponseFormat(ImageCapability)`、`AspectRatio=NormalizeGrokImageAspectRatio(Config.Size)`、`Resolution=NormalizeGrokImageResolution(FirstNonEmpty(ImageResolution,Quality))`；注释明确**只发 `aspect_ratio`、不发 `size`**，否则会被上游按 OpenAI 枚举校验拒绝（`:30-38`）。
- ✅ 沿用：蒙版拒绝“Grok 图片协议不支持蒙版编辑...” （`:27-29`）。参考图 0 张 → `/images/generations`；**恰好 1 张**才允许 → `/images/edits` 并写 `Image.URL`，>1 张报“Grok 图片编辑只支持 1 张参考图，当前连接了 N 张”（`:39-50`）。
- ✅ 沿用：参考图 URL `GrokImageInputURL`：`media.URL` 去空白后是 public http(s) 就用它；否则交给 `provider.OpenAIImageInputURL(media)`（data:image 或 http(s) 可接受）（`:91-96`）。
- ✅ 沿用（硬数值）：`NormalizeGrokImageResolution`：空/`auto` → 空；`1k|low|standard` → `1k`；`2k|medium|hd|high|4k` → `2k`（xAI Imagine 通常最高 2k，>2k 夹到 2k）；其他值 → 空（`:53-66`）。
- ✅ 沿用（硬数值）：允许直通的 `aspect_ratio` 枚举：`1:1, 3:4, 4:3, 9:16, 16:9, 2:3, 3:2, 9:19.5, 19.5:9, 1:2, 2:1`；`×` 归一成 `x`；空/`auto`/无法解析的 `WxH` 返回空（`:68-89,98-104`）。
- ✅ 沿用：像素 `WxH` 转比例 `grokDimensionRatio`：精确交叉相乘优先，否则按宽容区间吸附——`1.7≤r≤1.8→16:9`、`1/1.8≤r≤1/1.7→9:16`、`1.2<r<1.4→4:3`、`0.7<r<0.85→3:4`；扩展分支 `0.6≤r<0.72→2:3`、`1.35<r<1.6→3:2`、`0.45<r<0.55→1:2`、`1.85<r<2.2→2:1`；都不中时 `w>h→16:9` 否则 `9:16`（`:106-137`）。`w==h` 直接 `1:1`（`:85-87`）。
- ❓ 待确认：边界值存在“空档”（如 `r∈[1.4,1.7)`、`r∈(0.85,1.2]`、`r=0.6` 以下）会落到默认 `16:9/9:16`，可能把 5:7、7:5 等近似比例改写成差异较大的比例；且 `9:19.5` 等枚举只可直通、不可由像素映射得到。绿地对齐 generation 侧 2.5% 像素容差时需明确“比例吸附”是否仍保留。
- ❓ 待确认：`NormalizeGrokImageResolution` 对未知值返回空（静默不传 resolution），`NormalizeGrokImageAspectRatio` 对非法尺寸返回空（静默不传比例）；属于 fail-open 式降级，绿地是否显式报错需核对。

## 3. 连接（谁用它 / 它用什么）

- 上游：`image_openai.go:25-27` 在 `InterfaceType == ChannelInterfaceGrokImage` 时调用 `r.RunGrokImageTask`（声明式适配器优先短路）。
- 下游：`generation`（`Input/Config/ImageResponse`、`GrokImageResponseFormat`、`StringField` 等）、`kernel.FirstNonEmpty`、`provider`（`GrokImageRequest/GrokImageInput`、`IsPublicMediaURL`、`OpenAIImageInputURL`）、同包 `withSystemPrompt/ImageDataURLs`。
- 跨域边：`provider/legacymedia → generation` 反向依赖；绿地落 `capability/provider/image` 的 Grok 适配器，不 import generation。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：**用量化区间猜比例**替代显式能力枚举。`Config.Size` 是用户/模型声明的离散尺寸，按像素比吸附成 11 个比例中的一种会静默改变构图意图；且映射表是硬编码的，不能从 capability profile 读取。绿地应让能力规格声明允许的 `aspect_ratio` 档位，适配器只做“声明尺寸 → 档位”的精确匹配，未知即拒绝。
- 反例：Grok 编辑限制“只支持 1 张参考图”分散在适配器里，`Input.ReferenceImages` 又没有角色语义；如果同一输入在绿地同时有首帧/参考图，必须由 `generation` 的操作推导（GEN-01）先决定是否允许该组合，而不是让 provider 报数组长度。
- 反例：`9:19.5` 这种比例字符串是字符串魔法值，`allowedGrokRatio` 与 `grokDimensionRatio` 两张表分离且无统一枚举，容易漂移。
- 可复用内核：只发 `aspect_ratio` 不发 `size` 的上游兼容性知识（注释给出了原因，是真实的踩坑经验）；resolution 上限 2k 的夹取；1 张参考图走 `/images/edits` 的路径分叉；比例枚举白名单与 `×` 字符归一。
- 最小测试点：`NormalizeGrokImageResolution` 各分支（含 4k→2k、未知→空）；比例枚举直通、`1024x1024→1:1`、`1920x1080→16:9`、边界 1.7/1.8/1.2/1.4/0.7/0.85；2 张参考图报错；`/images/edits` body 形状。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/image/` 的 Grok 适配器（`protocol.Adapter`），比例/分辨率映射放同包 `internal` 纯函数；允许的 ratio 枚举来自 `channel_models.capability_config`/能力 profile，不硬编码在适配器。
- 必须保留：`aspect_ratio` 优先且不发 `size`；2k 上限；1 张参考图走 edits、多张拒绝；枚举值与 `×` 归一；未知值不再静默透传（fail-closed）。
- 必须改变：删掉像素比区间吸附或改为严格档位映射（需与圣经 2.5% 容差口径统一）；不 import `generation`；参考图角色由 generation 推导后再进适配器。
- 最小测试点：上面列出的边界表 + 请求 DTO 中不出现 `size` 字段；未知 `Size`/resolution 的显式错误；无参考图/1 张/2 张三条路径。

## 6. 证据

- `backend/internal/provider/legacymedia/image_grok.go:14-51` — 入口、请求体字段、路径分叉与参考图数量限制。
- `backend/internal/provider/legacymedia/image_grok.go:53-89` — 分辨率映射、比例直通/解析、`w==h`。
- `backend/internal/provider/legacymedia/image_grok.go:91-137` — 参考图 URL、允许比例枚举与像素比吸附。
- `backend/internal/provider/legacymedia/image_openai.go:25-27` — 分支路由。
- `backend/internal/generation/types.go:383` — `GrokImageResponseFormat` 能力读取（被本文件调用）。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.3, §1.4` — `provider/image` 与能力匹配/像素容差。
