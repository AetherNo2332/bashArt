# `protocol/image_parameters.go`

> 域：protocol · 角色：图片参数契约、校验、渠道收窄与请求绑定 · 迁移判断：保留并重写 · 代码量：约 313 行

## 1. 角色（承担什么）

图片输入参数的“插件声明 / 渠道可编辑配置 / 实际请求”三层契约：`ImageParameter` 定义与 `ValidateImageParameters`、`ResolveImageParameters`（渠道只可收窄）、`ApplyImageParameters`（把用户值映射到 `GenerationRequest` 的固定字段或 `providerOptions.<provider>.<name>`）。注释明确：绑定只在 provider 边界解释；名称/值绝不从模型显示名推断。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`ImageParameter` 字段：name/label/type/description/values/min/max/step/maxLength/default/required/pricing/binding/encoding/models/enabled；`IsEnabled()` = Enabled 为 nil 或 true；`AppliesTo(model)` = Models 空或包含去 `models/` 前缀后的 model（`image_parameters.go:15-37`）。
- ✅ 沿用：`ValidateImageParameters`：name 匹配 `^[A-Za-z][A-Za-z0-9_]{0,63}$`、唯一、Label 非空；`Encoding` 仅允许 `bound=="aspectRatio"` 且 `pixels|ratio`；Type 只允许 string/number/integer/boolean；Min/Max/Step 必须有限、Min≤Max、Step>0、MaxLength≥0；Binding 非空时必须合法且唯一；每个 enum 值必须被 `Accepts`（忽略枚举约束）；Default 非 nil 时必须被 `Accepts`（`image_parameters.go:39-78`）。
- ✅ 沿用：`Accepts(value)`：nil 仅 required=false 接受；string 需 string 且 rune 数 ≤MaxLength；boolean 需 bool；number/integer 需数字（有限；integer 必须无小数）；Min/Max；Step：`steps=(number-base)/step`，base=Min 或 0，`|steps-round(steps)| ≤ 1e-8`；枚举时字符串**大小写不敏感**比较、数字/布尔严格；未知 type 拒绝（`image_parameters.go:82-126`）。
- ✅ 沿用：`CanonicalValue`：字符串枚举命中时返回声明写法（如用户输入 `1k` → 声明 `1K`），非 string 原样（`image_parameters.go:128-141`）。
- ✅ 沿用：合法 Binding：`aspectRatio|resolution|quality|imageCount|transparentBackground`，或 `providerOptions.<合法 providerID>.<参数名>`（`image_parameters.go:178-185`）。
- ✅ 沿用：`ResolveImageParameters(definitions, configured, model)`（渠道只可收窄，不可扩权）：先校验 definitions；configured 按 name 去重；按 `AppliesTo` 过滤；对每个同名 setting：只取 `Enabled`、`Values`、`Min`、`Max`、`Step`、`Default`（label/type/pricing/binding 永远来自插件）；关闭 required → 报错；`Values` 非 nil 时每个值必须被 definition 接受，且“enabled 且 definition 有 enum 但 setting 给空数组”→报错；`Min < def.Min` 报错；`Max > def.Max` 报错；`Step` 报错条件：不是 `def.Step` 的整数倍（`|ratio-round|>1e-8`）或 `< def.Step`；若定义有 Step 且最终有 Min，Min 必须与 base（def.Min 或 0）对齐到 def.Step；`Default` 取自 setting；未知 name 且 enabled → 报错（disabled 的未知项忽略）；最后再整体 `ValidateImageParameters`（`image_parameters.go:187-261`）。
- ✅ 沿用：`ApplyImageParameters(request, definitions)`：仅 `Capability=="image"` 且 `ImageParameters != nil` 才处理；allowed 按 `AppliesTo(request.Model)`；`ProviderOptions`/`Extra` 缺省建空；对每个用户值：name 未声明或 `!Accepts` → 报错 `unsupported image parameter <name>`；nil 跳过（保留 false/0）；按 Binding 写入：`aspectRatio`→`request.AspectRatio`（fmt.Sprint）、`resolution`→Resolution、`quality`→Quality、`imageCount`→取数字转 int、`transparentBackground`→`request.Extra["transparentBackground"]`（字符串）、`providerOptions.<p>.<k>`→写入 `ProviderOptions[p][k]`；无绑定报错（`image_parameters.go:263-313`）。
- 测试断言：`image_parameters_test.go` 4 个 Test 覆盖“限制不能扩张、大小写枚举回写声明值、Gemini resolution 独立于过期 quality”。

## 3. 连接（谁用它 / 它用什么）

- 上游：`generation/capability_image_config.go:10` 调 `ResolveImageParameters`（模型编辑/校验时）；`generation/protocol_request.go:149` 调 `NormalizeImageParameterValues`（见 `request_values.go`）；`manifest_adapter.go:64` 调 `ApplyImageParameters`；`channeladmin/models.go` 经能力归一校验 `ImageParameters`；`logicalmodel/image_parameter_projection.go` 投影到模型选项；`plugincenter` manifest 校验。
- 下游：`encoding/json`、`fmt`、`math`、`regexp`、`slices`、`strings`。
- 跨域边：`channeladmin/logicalmodel → protocol`（参数定义/收窄后的投影）；`generation → protocol`（校验/绑定）；`provider` 经 manifest 使用。

## 4. 反思（旧实现的反面教材或可复用内核）

- 强业务内核，值得保留：三层约束（插件声明 → 渠道收窄 → 用户值绑定），以及“渠道不可扩权”的全套不等式（min/max/step/枚举/默认值）；大小写不敏感枚举回写声明值；false/0 保留；`providerOptions` 命名空间隔离。这些是“插件参数安全”的线上精度，丢了会允许渠道把参数扩到上游不接受的范围，或让用户注入任意 providerOptions。
- 位置问题：`ImageParameter` 同时被插件、模型配置、generation 使用；旧仓把它放在 protocol 导致 `channeladmin`/`logicalmodel`/`generation` 都 import protocol（合理但说明它更像“共享能力契约”）。绿地 `capability/protocol` 契约里已无 `ImageParameter`（只有 `GenerationRequest.ImageParameters map[string]any`），需要确认 W1 的图片参数收窄/校验落在哪里（`capability/generation` 的 options 或 channeladmin 的模型配置）——不要丢。
- 隐式规则：`Resolve` 的 `Values` 空数组语义（enabled+definition 有枚举→错，否则清空枚举）、`Step` 整除与 Min 对齐的 1e-8 容差、`Default` 不校验是否仍满足收窄后约束（最后 `ValidateImageParameters` 会 Accepts 检查，所以会报错）——都需保留并测试。
- 旧 `NormalizeImageParameterValues` 删除 `size` 字段（见 `request_values.go:33-45`）：尺寸只通过 aspectRatio 由路由换算，这是一个易被忽略的旧规则。

## 5. 绿地重写落点（What if rewriting）

- 落点：把“参数校验/收窄”放 `capability/generation`（options/capability 校验）或 `capability/channeladmin` 的模型配置校验（纯公式放子包 `internal/`）；`ApplyImageParameters` 的“值 → 请求字段/providerOptions”绑定可留在 `capability/provider/image` 或 generation 的请求构造；不落 `capability/protocol` 核心（PR13 04 §1.3 未列 ImageParameter）。
- 保留：上述全部校验/收窄规则与边界；`providerOptions.<id>.<name>` 绑定；大小写枚举回写；`AppliesTo` 的 `models/` 前缀处理；仅 image 能力生效；nil 保留；未知参数报错。
- 改变：`ImageParameter` 类型从 protocol 迁出（避免 protocol 变成模型配置契约）；`Values []any` 与 `Min/Max/Step *float64` 保留（需支持数字枚举）；错误文本带插件/参数名与约束；`Pricing` 仅由插件声明（渠道不可改）的规则明确落测试。
- 最小测试点：非法 name/type/binding/encoding/bounds/default；渠道 min/max/step 越界与对齐；枚举扩权拒绝、空枚举语义；大小写回写；unknown name enabled/disabled；非 image 能力不处理；false/0 保留；providerOptions 写入命名空间；`models/` 前缀。

## 6. 证据

- `backend/internal/protocol/image_parameters.go:15-78` — 类型与声明校验。
- `backend/internal/protocol/image_parameters.go:82-185` — 接受规则/Binding。
- `backend/internal/protocol/image_parameters.go:187-261` — 渠道收窄。
- `backend/internal/protocol/image_parameters.go:263-313` — 应用绑定。
- `backend/internal/generation/capability_image_config.go:10` — Resolve 调用。
- `backend/internal/protocol/manifest_adapter.go:64` — Apply 调用。
- `backend/internal/protocol/image_parameters_test.go` — 4 个测试。
