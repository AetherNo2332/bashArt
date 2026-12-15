# `capability_match.go`

> 域：generation · 角色：能力选项匹配原语（相等/范围/步长/比例/档位）· 迁移判断：保留并重写 · 代码量：约 269 行（非空）

## 1. 角色（承担什么）

路由、准入、报价共用的“值是否满足能力规格”原语：能力类型归一、请求选项归一（清晰度别名）、`InactiveCapabilityOptionValue`（未请求判定）、`MatchOptionConstraint`（值集/范围/步长/`*`）、图片 `(tier, ratio)` 预设匹配、标量比较与比例约分。

## 2. 业务逻辑（可验证的事实）

- ✅ `NormalizeCapability` 仅接受 `text/image/video/audio`，其余返回空（`capability_match.go:14-22`）。
- ✅ `NormalizeModelRequestOption`：`quality/size/imageResolution` 小写去空格；`vquality` 归一 `low/480/480p→480p`、`720→720p`、`2k/1440→1440p`、`4k/2160→2160p`，其余数字补 `p`（支持 768P/960P 等）（`:24-59`）。
- ✅ `InactiveCapabilityOptionValue`：`nil`、`false`、空串、数值 0 视为未请求；`quality/imageResolution` 的 `auto/any` 也算未请求；其余非空/true/非零即真实要求（`:71-95`）。
- ✅ `MatchOptionConstraint`：有 `Values` 时逐项比较（`*` 通配）；否则要求数值在 `[Min,Max]` 内，且 `Step` 从 `Min` 起算 `(value-Min)/Step` 接近整数（容差 `1e-9`）（`:97-125`）。
- ✅ `CapabilityImageSizePresetMatches`：用 `imageSize.presets` 显式 `(tier, ratio/size)` 匹配；tier 来源：无 `ImageParameters` 时用 `quality`；独立 `imageResolution` 存在时用它（auto/any/空则直接不匹配）；不做宽高数值相似度推断（`:127-151`）。
- ✅ `CapabilityOptionValuesEqual` 对 `vquality` 去 `p` 后比较，使 `720p/720/720P` 等价；其余用 `NormalizedScalar`（string→lower/trim、bool、数字、JSON fallback）（`:162-193`）。
- ✅ `DeclaredImageSizePreset`：value 为空/`auto` 不匹配；有 `:` 时按约分比例匹配，否则按精确 `Size`；tier 非空时要求 preset.Tier 相同；`NormalizeDeclaredImageRatio` 用 GCD 约分（如 `1360x1024→85:64`）（`:217-285`）。
- ✅ `NumericScalar` 支持 float/int/json.Number/数字字符串（`:195-215`）。
- ❓ `InactiveCapabilityOptionValue` 把 `bool false` 当“未请求”，意味着视频 `videoGenerateAudio=false` 不参与路由约束；若模型强制开启音频则此值会被忽略。编码前核对 false 是否应作为显式要求。

## 3. 连接（谁用它 / 它用什么）

- 上游：`capability_view.Accepts/AcceptsWithOptions`、`capability_spec`（`imageSize`）、`logicalmodel` 路由/报价（选项匹配）、`task` 选路。
- 下游：仅 stdlib（`encoding/json/math/strconv/strings`）。
- 跨域边：`logicalmodel` 用 generation 的匹配原语判断“模型/价格档能否满足请求选项”；绿地应把这些匹配规则收进 `capability/generation/submission`，`logicalmodel` 经 `generation/api` 调用，避免复制相等判断。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：`*` 通配、`auto/any/空/false/0` 的“未请求”语义、vquality 别名、步长从 Min 起算、显式预设不猜尺寸——都是必须保留的边界精度。
- 反例：`InactiveCapabilityOptionValue` 的 `false` 语义可能让显式 `false` 被忽略（见上）；绿地用 `optional` 值类型区分 absent 与 false。
- 反例：`NormalizeModelRequestOption` 与 `NormalizeVideoResolution`（types.go）两套清晰度归一，规则略不同（`4k→2160p` 等）；绿地只留一套。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission/internal`（选项/预设匹配纯函数）+ 供 `logicalmodel/routing` 调用的 `api` 能力视图/函数。
- 保留：上述通配/未请求/别名/步长/显式预设语义；`2.5%` 容差由 `submission.Freeze` 承担（已有绿测）。
- 改变：区分“缺省”与“显式 false/0”；统一清晰度归一；避免 `imageParameters` 与旧字段双轨匹配。
- 最小测试：`*` 接受任意；step 非整除拒绝（如 min=1,step=2,value=2）；`auto` 不构成约束；vquality `1080/1080p/1080P` 等价；错误 tier 的 preset 不匹配。

## 6. 证据

- `backend/internal/generation/capability_match.go:14-125` — 归一、未请求判定、约束匹配。
- `backend/internal/generation/capability_match.go:127-215` — 图片预设、值相等、标量。
- `backend/internal/generation/capability_match.go:217-285` — 预设/比例约分。
- 相关测试：`backend/internal/generation/capability_view_test.go`、`capability_catalog_test.go`。
