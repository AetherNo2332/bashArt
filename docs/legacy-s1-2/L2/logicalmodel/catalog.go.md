# `catalog.go`

> 域：logicalmodel · 角色：公开目录投影（可见性/价格/可用性/能力合并） · 迁移判断：保留并重写 · 代码量：约 542 行

## 1. 角色（承担什么）
把持久化的逻辑模型 + revision + 线路 + 渠道模型（`CatalogModel`）投影成用户可见的 `[]PublicLogicalModel`。它做分组渠道过滤、channel/unified 两种定价策略的价格投影、可用性判定（覆盖度 + 健康线路 + 意图匹配）、图片能力预设合并、`LegacyModelIDs` 归一化、列表展示价格计算。是目录读路径的核心不变量文件。

## 2. 业务逻辑（可验证的事实）
- ✅ 目录构建（`catalog.go:36-57`）：逐模型 `groupCatalogModel`；分组失败则跳过；不可见跳过；算 `available`；带 `Intent` 时再要求产品能力匹配且至少一条线路能承接该意图（不匹配则整个模型不出现）。
- ✅ 分组可见性（`catalog.go:59-87`）：`AllowsChannel(channelID)` 过滤线路；过滤后无线路且原本有线路 → 模型不可见；原本就无线路 → 保留（再按可用性判定）。`pricePolicy=channel` 时每条线路的渠道价格档按 `TierPrice` 换算；某档换算失败则整条线路丢弃。
- ✅ 价格策略：
  - `channel`：逻辑模型自身价格清零，直接展示渠道档位；每档生效价 = 输入价 × 分组倍率（`applyTierPrice`，`catalog.go:115-125`；倍率用 BPS，默认 10000）。
  - `unified`：逻辑模型五个价格字段 × `ModelMultiplierBPS(modelCode)`（`catalog.go:127-148`）；倍率 ≤0 时用 10000。
- ✅ 目录 `available`（`catalog.go:150-154`）：至少有一条启用且 `Weight>0` 的线路，且 `ValidateProductSpecWithinRoutes(产品能力, 启用线路能力) == nil`，且存在健康线路（未 blocked）。意图匹配（`catalog.go:156-185`）：还要求某条启用/有权重/未 blocked 线路 `MatchCapability` 成功，channel 策略下还要有兼容价格档。
- ✅ 能力投影（`catalog.go:203-237`）：`CapabilitySpecWithRoutePresets` 把启用线路的参数预设并入产品能力；图片场景若有线路声明 `ImageParameters`，走 `projectImageSpec`（另一文件）；`capabilityProfiles` 按 `CapabilityFingerprint` 去重并保留启用且有权的线路档；`PublicPriceTiers` 仅 channel 策略，按 `selectorKey+billingMode+五价格` 去重，仅 `Enabled && PriceConfigured`，图片参数档需通过 `ValidateImageParameterPriceSelector`。
- ✅ `LegacyModelIDs`：JSON 解码失败返回空数组；去空白、去空、去重、保序（`catalog.go:300-320`）。它只是旧 SKU → 新模型家族的目录兼容映射，任务/尝试/账单仍锁定 ID 快照（`model/models_logical_model.go:35-37`）。
- ✅ SKU 匹配（`catalog.go:472-516`）：tier selector 中 `quality` 若是 `1k/1.5k/2k/4k` 且无 `resolution` 则迁到 `resolution`；空 selector 回退用 `Resolution`/`VideoSeconds` 组成 `vquality`/`videoSeconds`。`MatchSKUSelector` 要求所有非空非 `*` 的 tier 键都相等，命中数即得分；特例：请求 `1.5k` 可匹配期望 `1k` 或 `2k`（Seedream 兼容）。
- ✅ 展示价格（`catalog.go:539-582`）：channel 策略 0 档 → `未配置`；1 档且价>0 → 返回该价；多档 → `按渠道规格计费`。unified：fixed_request/per_second 且 unit>0 → 数值（per_second 标签 `按秒`）；token 且 input/output 任一>0 → `按 Token`；否则 `未配置`。`TierDisplayPrice`：fixed/per_second 取 unit，token 优先 output 再 input。
- ✅ 能力覆盖合并：`CapabilitySpecWithRoutePresets` 对非图片或有图片合约的输入，把通配符选项值并入线路值，并合并 `ImageSize` 预设（`catalog.go:336-458`）：预设去重键 `Tier:Ratio:Size`，`AllowCustom` 取或，参数名优先 `aspect_ratio`；`CapabilityFingerprint` 先规范排序再序列化，避免顺序差异导致重复 profile。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_logical_catalog.go:23-110`（`publicLogicalModels` 用 `BuildCatalog` 并注入 group 可见性、`TierPrice`、`ModelMultiplierBPS`、`RouteBlocked`）；`runtime_management.go:168-179`（仿真）；`service.go:495-510`（管理视图重建）。
- 下游：`generation` 的 `CapabilitySpec`/`MatchCapability` 规则（`coverage.go`）、`model`（价格档/Legacy 字段）、`protocol` 图片参数。
- 跨域边：目录读契约 `/api/models`（绿地为 `surface/http`）；价格倍率来自分组（`group`），渠道价格档与启用状态来自 `channeladmin`，健康/阻断来自路由（`routing`）。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：可见性→定价→可用性→展示价这一整条决策链，以及“展示价与可用档位同源，不回落旧标量价”的纪律（`runtime_catalog.go:110`）必须保留。
- 反面 1：纯投影函数依赖闭包 `CatalogAccess`（三个函数字段）与 `CatalogOptions`（四个函数字段），把分组、价格、阻断、图片投影全部外置成回调，业务顺序藏在调用方 `runtime_logical_catalog.go`；绿地要用窄接口/值对象，避免闭包袋。
- 反面 2：同文件塞入 SKU 选择器、图片预设合并、展示价、Legacy 解码四类规则，职责混杂；`catalog.go` 与 `quote.go` 的 SKU/分辨率逻辑重复（`quote.go:386-516`）。
- 反面 3：`groupCatalogModel` 对 `TierPrice` 错误直接丢线路、`BuildCatalog` 对分组错误静默 `continue`，目录会“悄悄少模型”；管理端另有 `ConfigurationError` 才暴露原因。读路径隔离可以接受，但写路径必须 fail-closed，且应可观测。
- 反面 4：`EffectiveCatalogPrice` 遇溢出/非法倍率返回原价（`quote.go:562-571`），展示价可能低于真实收费，属于应显式失败的案例。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/catalog/internal`（纯投影：可见性过滤、可用性、`LegacyModelIDs`、能力合并、展示价）；`routing/internal`（SKU selector 匹配/分辨率归类）；`catalog/catalog.go` 门面 + `api` DTO；`surface/http` 只做 `/api/models` 投影。
- 要保留的语义：两种 pricePolicy 的定价差、最高池/健康可用性、图片参数与预设合并、1.5k 兼容、Legacy 只做目录映射、`priceLabel` 文案与枚举。
- 必须改变的做法：删除 `CatalogAccess/CatalogOptions` 闭包袋，改为 `CatalogView{Access group.Grant, PriceTiers ...}` + 窄端口；SKU 规则只留一份；总价计算交 `billing.Quoter`，目录只展示价格事实。
- 最小测试点：分组过滤后模型隐藏/保留；channel 与 unified 价格倍率；意图过滤；多档展示价；`LegacyModelIDs` 去重；图片预设合并顺序与 1.5k 匹配。

## 6. 证据
- `backend/internal/logicalmodel/catalog.go:36-87` — 目录构建、分组可见性与分组定价入口。
- `backend/internal/logicalmodel/catalog.go:150-201` — 可用性、意图匹配、健康线路。
- `backend/internal/logicalmodel/catalog.go:203-298` — 能力/档案/价格档/展示价投影。
- `backend/internal/logicalmodel/catalog.go:300-346,415-458` — Legacy ID 与能力预设合并。
- `backend/internal/logicalmodel/catalog.go:472-582` — SKU 匹配、1.5k 兼容、展示价。
- `backend/internal/logicalmodel/runtime_logical_catalog.go:23-110` — 实际调用与回调注入点。
- `backend/internal/model/models_logical_model.go:35-39` — LegacyModelIDs 语义注释。
