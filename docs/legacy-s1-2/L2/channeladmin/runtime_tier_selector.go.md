# `runtime_tier_selector.go`

> 域：channeladmin · 角色：价格档选择器规范化（纯规则 + 参数选择器） · 迁移判断：保留并重写 · 代码量：约 181 行

## 1. 角色（承担什么）

把管理端提交的「价格档选择器」（`selector map[string]string` + `resolution` + `videoSeconds`）规范化为可比较、可唯一化的形态，并返回派生的 `resolution` / `videoSeconds`。图片模型走「能力参数选择器」分支（`normalizeParameterTierSelector`），其它模型走固定字段白名单分支。它决定 `SelectorKey` 的规范形态，是价档唯一性/匹配的根基。

## 2. 业务逻辑（可验证的事实）

- ✅ **图片参数模式**：当 `capability=="image"` 且能力配置的 `Image.Parameters != nil`：拒绝 `VideoSeconds != 0` 或 `Resolution` 非空且非 `*`（400「图片价格不接受视频规格」）；逐项去空白、空键/空值/`*` 丢弃；同名重复报错；随后交给 `Pricing.ValidateImagePriceSelector` 校验并把规范化结果**回写**到 selector map；返回 `resolution="*"`, `videoSeconds=0`（85-104；回写见 `runtime_helpers.go:60-81`）。
- ✅ **通用模式**（10-47）：入参 `selector` 每项 trim，空键/空值跳过；`normalizeTierSelectorField` 按 key 归一；同 key 冲突报 400「价格档存在重复规格条件：<key>」；然后 `completeTierSelector` 补全并校验 capability 约束；返回 `resolution = selector["vquality"]`（缺省 `*`），`videoSeconds = atoi(selector["videoSeconds"])`（缺省 0，忽略错误）。
- ✅ **字段归一规则**（49-83）：
  - `operation` → 小写；
  - `quality` / `imageResolution` / `size` → 小写，`auto|any → *`；
  - `resoluton`（历史错拼）→ key 改 `imageResolution`，值小写，`auto|any → *`；
  - `vquality` → `normalizeChannelModelTierResolution`（`*|any|空 → *`，否则经 `NormalizeModelRequestOption("vquality", …)` 归一后小写）；
  - `resolution` → 小写（兼容图片标准字段与历史拼写分支）；
  - `videoSeconds` / `imageCount` → 非负整数（`strconv.Atoi`；错误或 `<0` 报 400；`==0` 返回 skip=true 即丢弃该项）；
  - `videoGenerateAudio` / `fpsBand` → 仅视频，走 `normalizeVideoSelectorField`；`videoGenerateAudio` 允许 `true|false|*`（`*` 丢弃）；`fpsBand` 允许 `le30|le60|le120|*`（`*` 丢弃）；
  - 其它未知 key：`capability != image` 一律 400「价格档不支持规格字段：<key>」；`image` 时放行（由图片参数校验兜底）。
- ✅ **补全**（106-122）：视频模型：若 selector 无 `vquality`，用 `input.Resolution` 归一后非 `*` 则写入；若无 `videoSeconds` 且 `input.VideoSeconds > 0` 写入十进制；非视频：`input.Resolution` 归一后非 `*` → 400「非视频模型不能使用视频分辨率价格档」；`input.VideoSeconds != 0` → 400「非视频模型不能使用视频时长价格档」；最后 `validateTierSelectorCapability`。
- ✅ **能力约束**（162-181）：`quality`/`size` 仅 image；`vquality` 仅 video；`resolution` 仅 image；`videoSeconds` 仅 video；`imageCount` 仅 video；违反分别报对应 400。
- ✅ 归一结果（selector key/value）是 `model.CanonicalSKUSelector` 的唯一输入，因此**归一顺序与丢弃规则变化会直接改变 `SelectorKey`**，属于必须沿用的兼容规则。

## 3. 连接（谁用它 / 它用什么）

- 上游：`runtime_tiers.go:119`（`normalizeChannelModelPriceTiers`）、`runtime_exports.go:110-124`（`NormalizeTierSelectorRaw` 桥，供 cmd 适配器）。
- 下游：`kernel.BadAuthRequest`、`protocol.ImageParameter`、`s.ports.Pricing.ValidateImagePriceSelector`（经 `runtime_helpers.go:60-81`）。
- 02 边：`channeladmin → logicalmodel`（图片参数选择器合法性，旧仓经 `adapters.PricingValidator` → `logicalmodel.ValidateImageParameterPriceSelector`）；绿地把参数定义/校验收进 pricingtier 自己（`ImageParameter` 类型可从 protocol 包导入）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：纯字符串规则做成 `*Runtime` 方法，只为了调用 `s.validateImageParameterPriceSelector`（走 `s.ports.Pricing`）；绿地应为 `pricingtier/internal` 纯函数，图片参数 schema 以参数传入。
- 病灶：隐式兼容历史错拼 `resoluton` 和 `quality` 在旧协议下当分辨率值用的规则（在 `runtime_tiers.go:63-81`），有注释但无测试；绿地需保留还是废止应作为迁移决策 ❓（涉及历史数据 `selector_key` 的匹配）。
- 病灶：`selector` 同时接受「map 里的 `vquality`」和顶层 `resolution`，非视频又接受 `imageResolution` 与 `resolution` 两种 key，易产生同义不同 key 的重复档；绿地规范成单一 key 集合，并给历史 key 明确迁移映射。
- 可复用内核：`auto|any|*` 统一成 `*`；空值丢弃；`0` 数量丢弃；`*` 音频/帧率条件丢弃；字段-能力白名单；重复键冲突；视频从顶层字段补全。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/channeladmin/pricingtier/internal/selector.go`（纯函数 `NormalizeSelector` / `CompleteSelector` / `ValidateSelectorCapability`），`pricingtier` 根只导出 `New` 与 ≤3 个方法。
- 必须保留：`operation` 小写、`auto/any/*` 归一、`videoSeconds`/`imageCount` 非负、`videoGenerateAudio`/`fpsBand` 枚举、字段-能力白名单、重复键报 400、图片参数模式不接受视频规格。
- 必须改变：不再依赖 `Runtime`/`Pricing` 端口；错拼兼容与历史 key 只在迁移/读旧数据时处理，不进入新写入路径（若保留需在 L1 开放问题里定）。
- 最小测试点：表驱动覆盖每个字段与非法值；`*`/`auto`/`any`/空；`0` 丢弃；`resolution` 顶层补全；非视频带 `vquality`、视频带 `quality` 的拒绝；图片参数模式下 `resolution:"1k"` 拒绝；重复键冲突。

## 6. 证据

- `backend/internal/channeladmin/runtime_tier_selector.go:10-47` — 通用入口与冲突/派生字段。
- `backend/internal/channeladmin/runtime_tier_selector.go:49-83` — 字段归一与白名单。
- `backend/internal/channeladmin/runtime_tier_selector.go:85-104` — 图片参数选择器分支。
- `backend/internal/channeladmin/runtime_tier_selector.go:106-122` — 补全与 capability 约束。
- `backend/internal/channeladmin/runtime_tier_selector.go:124-181` — 计数/视频字段归一与 capability 校验。
- `backend/internal/channeladmin/runtime_helpers.go:60-81` — 图片选择器校验端口调用与回写。
