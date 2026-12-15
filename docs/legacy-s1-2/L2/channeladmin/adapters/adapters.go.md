# `adapters/adapters.go`

> 域：channeladmin（adapters 子包） · 角色：组合根侧端口实现（billing 计价校验 + logicalmodel 图片选择器 + AutoDL 屏幕规格） · 迁移判断：仅作反例（拆归依赖域/assembly） · 代码量：约 79 行

## 1. 角色（承担什么）

子包注释（1-4）：放「需要依赖那些本身 import channeladmin 的能力包（billing tests and sms）」的端口实现，避免 import cycle。具体两类：`PricingValidator` 实现 `channeladmin.PricingValidationPort`（委托 `billing.ValidateCreditCostPricing` / `ValidateTokenPrices` 与 `logicalmodel.ValidateImageParameterPriceSelector`）；`ScreenSpecNormalizer` + `NormalizeVideoScreenSpec` 实现 `channeladmin.ScreenSpecPort`（读官方 `autodl-comfyui.yingce-plugin` 包并调 `generation.NormalizeAutoDLVideoScreenSpec`）。是旧仓「循环依赖用适配器包绕开」的物证。

## 2. 业务逻辑（可验证的事实）

- ✅ `PricingValidator`（20-47）：
  - `ValidateCreditCostPricing(capability, mode, cost)` → `billing.ValidateCreditCostPricing`；
  - `ValidateTokenPrices(capability, input, output, cached, write)` → `billing.ValidateTokenPrices`；
  - `ValidateImagePriceSelector(schema, raw)`：用 `channeladmin.DecodeSnapshot` 严格解 `schema → []protocol.ImageParameter`、`raw → map[string]string`；调 `logicalmodel.ValidateImageParameterPriceSelector(parameters, selector)`；返回重新 `json.Marshal(selector)`。
- ✅ `ScreenSpecNormalizer`（49-78）：
  - `NormalizeVideoScreenSpec(raw, modelKey)` → `NormalizeVideoScreenSpec`；
  - `NormalizeVideoScreenSpec`：严格解 `raw → *generation.VideoCapabilityConfig`；`plugincenter.OfficialPluginPackageDir()` 取官方插件目录（失败 → 400「无法读取 AutoDL 工作流规格」）；`plugincenter.InspectOfficialPluginPackage(filepath.Join(dir, "autodl-comfyui.yingce-plugin"))`（失败同文案）；`generation.NormalizeAutoDLVideoScreenSpec(profile, modelKey, pkg.Info.Manifest.Contributes.Workflows)`；返回 JSON。
- ✅ 无独立业务规则，规则在 billing/logicalmodel/generation/plugincenter；此文件只做「类型/注册表/依赖桥接」。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/channel_runtime.go:16-20` 装配 `Pricing: adapters.PricingValidator{}`、`ScreenSpec: adapters.ScreenSpecNormalizer{}`；`must` 由 `channeladmin.NewRuntime` 注入 `deps`。
- 下游：`billing`（`ValidateCreditCostPricing`、`ValidateTokenPrices`）、`logicalmodel`（`ValidateImageParameterPriceSelector`）、`generation`（`NormalizeAutoDLVideoScreenSpec`、`VideoCapabilityConfig`）、`plugincenter`（官方插件包读取）、`protocol.ImageParameter`。
- 02 边：`channeladmin → billing`（成本/售价校验）、`channeladmin → logicalmodel`（图片参数选择器）、`channeladmin → plugincenter`（AutoDL 工作流元数据）——**全部是反向的「上层能力被渠道管理调用」**，是依赖倒挂的根源。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：因 `billing`/`logicalmodel` 可能（测试或未来）import `channeladmin`，作者用 `adapters` 子包绕 import cycle（注释直言）；这说明边界方向错了：价格校验纯规则不应由 `billing`/`logicalmodel` 拥有再回灌给 `channeladmin`。绿地按 PR13 §1.1 把 `pricingtier` 的纯校验放回 `channeladmin` 自己（微积分 int64 / big.Int 表达），不再 import `billing` 内部；图片参数选择器校验若依赖 logicalmodel 的类型，则 `logicalmodel/api` 提供纯函数或由 `channeladmin` 自己校验参数 schema。
- 病灶：`ScreenSpecNormalizer` 在保存渠道模型时读本地插件目录 `autodl-comfyui.yingce-plugin`——渠道配置校验依赖插件安装状态；插件缺失/损坏时无法保存模型（400）。绿地若 W1 保留 AutoDL 屏幕规格，应将其作为 `generation` 的能力配置规范化（经 `api` 端口），不直接读插件目录；否则删除该依赖。
- 病灶：`adapters` 里 `PricingValidator` 用 `channeladmin.DecodeSnapshot`（runtime_store 的严格解码）做 raw 入参；绿地去 raw 后不需要。
- 可复用内核：端口实现放组合根/assembly 而非领域内是合理的（依赖倒置）；`PricingValidator` 把「成本价校验」「Token 价格校验」「图片参数选择器」三类规则分开；`ScreenSpecNormalizer` 坏数据返回 400 而非 500。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除** `channeladmin/adapters`。价格校验规则：`capability/channeladmin/pricingtier/internal` 纯函数（`billing` 若也要用同口径，把纯公式下沉 `foundation` 或由 `billing/api` 暴露纯计算包，`channeladmin` 只引用允许的对方 `api`）；AutoDL 屏幕规格：`capability/generation` 的 `NormalizeCapability` 端口（由 `api.Deps` 注入）；`assembly` 负责把真实实现接上。
- 必须保留：三类价格校验的边界（Token 价格非负/参考视频成对/图片选择器必须匹配参数枚举）；AutoDL 屏幕规格按工作流定义归一且失败 400；依赖注入而非域内 import 上层。
- 必须改变：不建绕环 adapter 子包；`channeladmin` 不 import `billing`/`logicalmodel`/`plugincenter` 内部；去掉 raw 解码桥。
- 最小测试点：图片参数选择器合法/非法；成本价与 Token 价边界；AutoDL 插件缺失/坏包 → 400；端口缺实现 → 构造失败（不是运行时 500）。

## 6. 证据

- `backend/internal/channeladmin/adapters/adapters.go:1-4` — 子包动机（绕 import cycle）。
- `backend/internal/channeladmin/adapters/adapters.go:20-47` — `PricingValidator` 三个方法。
- `backend/internal/channeladmin/adapters/adapters.go:49-78` — AutoDL 屏幕规格归一与插件目录依赖。
- `backend/cmd/server/bootstrap/channel_runtime.go:16-20` — 装配点。
- `backend/internal/channeladmin/runtime_ports.go:57-65` — `PricingValidationPort`/`ScreenSpecPort` 定义。
