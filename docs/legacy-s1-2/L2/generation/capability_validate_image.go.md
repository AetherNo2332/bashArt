# `capability_validate_image.go`

> 域：generation · 角色：图片能力配置的保存期校验与归一 · 迁移判断：保留并重写 · 代码量：约 180 行（非空）

## 1. 角色（承担什么）

校验并就地归一 `ImageCapabilityConfig`：响应格式默认值、引用/输出数量、size 参数语义与默认值、预设合法性（比例/像素/漂移/重复）、quality/resolution 默认值。它是管理端保存图片能力 JSON 前的最后一道门。

## 2. 业务逻辑（可验证的事实）

- ✅ `ResponseFormat`：支持时默认只能是 `auto`（空/auto 归一 auto）或 `b64_json/url`；不支持时强制 `auto`（`capability_validate_image.go:28-42`）。
- ✅ 引用上限：`PromptMaxChars ∈ [1,1000000]`；`MaxImages ∈ [0,100]`、`MaxImageBytes ≥0`；`MaxOutputs ∈ [1,100]`（`:44-55`）。
- ✅ size 参数：`none` → 清空 Values/Presets、默认 `auto`、AllowCustom=false；`size|aspect_ratio` → 非参数化线路必须有默认值；非 AllowCustom 时默认值必须在 Values；其他值拒绝（`:57-75`）。
- ✅ 预设校验：tier 非参数化只允许 `1k/1.5k/2k/4k`（参数化且启用分辨率时必须是允许值）；比例 `W:H` 正数且 ≤100000，非参数化还要求长短边比 ≤3:1；像素必须 `W,H>0 ≤100000` 且 `Size=="WxH"`；非参数化额外：长边 ≤3840、长短边比 ≤3:1、像素总数 `[655360, 8294400]`；比例漂移 >2.5% 拒绝；`tier+约分比例` 不能重复；预设的 size/ratio 必须出现在 Size.Values（AllowCustom 时自动补进）（`:77-170`）。
- ✅ 2.5% 漂移公式：`|W*h − H*w| * 1000 > h*w*25`（`:155-162`）；预设键 `tier:约分W:约分H`（`:164-170`）。
- ✅ quality/resolution：支持时非参数化线路必须有值且默认在值内；不支持时清空 Values、默认 `auto`；透明背景不支持时默认 false（`:172-193`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`capability_normalize.go:94-103`、`task_capability_image.go:12-36`（`ValidateImageCapabilityWithPresets`）、`channeladmin` 保存能力。
- 下游：本包 `ImageSizePreset`、`ImageSizeConfig`。
- 跨域边：`channeladmin` 能力编辑/保存 → 校验 → `channel_models.capability_config_json`；绿地该保存期校验归 `channeladmin` 调用 generation 纯校验函数，或整体放 channeladmin 但共享容差常量。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：阈值与 2.5% 容差、比例约分去重、`AllowCustom` 自动补值、默认值归属校验——都是旧仓画面尺寸精度的核心。
- 反例：校验函数**就地改写入参**（递归 normalize 默认值/补 Values），既校验又改写，调用方拿到的对象被修改；绿地校验与归一分离、纯函数返回新值。
- 反例：legacy（`Parameters==nil`）与参数化两套分支交织；`legacy` 布尔参数靠 `Parameters == nil` 判断，语义晦涩。
- 反例：错误都用 `kernel.BadAuthRequest` 字符串，难区分哪条 rule 失败；绿地应带字段/规则码。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission/internal`（`ValidateImageProfile` 纯函数；容差 `ResolutionToleranceBPS=250` 与 greenfield `submission` 共享）+ `capability/channeladmin` 保存期调用。
- 保留：全部数值边界、2.5% 漂移、预设与 Values 一致、默认值在值内、tier 限制。
- 改变：校验不改入参；legacy 分支在迁移后删除或显式标 `legacy=true`；错误带 field/rule。
- 最小测试：2.5% 边界（恰 2.5% 通过、略超拒绝）；重复预设拒绝；默认不在值内拒绝；`none` 清空；像素 655359/655360/8294400/8294401。

## 6. 证据

- `backend/internal/generation/capability_validate_image.go:12-75` — 入口、响应格式、引用、size 参数。
- `backend/internal/generation/capability_validate_image.go:77-193` — 预设/漂移/质量分辨率校验。
- 相关测试：`backend/internal/generation/task_capability_resolved_size_test.go`。
