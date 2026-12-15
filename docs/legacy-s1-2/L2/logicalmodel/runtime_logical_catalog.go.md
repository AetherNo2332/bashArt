# `runtime_logical_catalog.go`

> 域：logicalmodel · 角色：缓存目录 → 领域目录模型的转换/适配层 · 迁移判断：仅作反例 · 代码量：约 137 行

## 1. 角色（承担什么）
把路由目录缓存里的 `cachedLogicalModel` 转成 `CatalogModel`，再以 `Access`/`CreditPolicy` 为回调调 `BuildCatalog`，得到用户可见的逻辑模型列表；同时提供 `enabledLogicalRouteSpecs`、`capabilitySpecWithRoutePresets`、`domainRouteBlocked` 等桥函数，以及 `CapabilityMatch` 在 `logicalmodel` 与 `generation` 两套同名类型之间的转换（`domainCapabilityMatch`/`appSimulationResult`/`appModelRequestIntent` 等）。是历史“双类型体系”的转换层。

## 2. 业务逻辑（可验证的事实）
- `publicSystemLogicalModels`（`:9-21`）：取 `deps.SystemAccess()`（默认分组 + 绕过可见性）→ `publicLogicalModels`；仅系统/内部用。
- `publicLogicalModels`（`:23-110`）：`access==nil` → Unauthorized；取 `CreditPolicy` 与路由目录快照；按 `Ordered` 顺序把缓存项转 `CatalogModel`；调 `BuildCatalog`，注入：
  - `AllowsChannel: access.allowsChannel`；
  - `TierPrice`：`groupTierPricesWithPolicy(policy, access, channelModel, tier, channelModel.ModelKey)` → 返回 `TierPrice{Unit,Input,Output,Cached,CacheWrite,MultiplierBPS}`；
  - `ModelMultiplierBPS`: `access.pricing(credits, modelCode)`；
  - `RouteBlocked: s.domainRouteBlocked`；`ProjectImageSpec: EffectiveImageParameterSpec`；`Match` 包装 `MatchCapability(spec, appModelRequestIntent(intent))`。
- 转换函数（`:112-258`）：`domainCatalogModel`/`domainCatalogRoute` 直接字段拷贝；`enabledLogicalRouteSpecs` 先把缓存线路转 `CatalogRoute` 再取启用 spec；`domainCapabilityMatch` 与 `domainCapabilityIssues` 逐字段复制 `Reasons/Issues`；`appSimulationResult` 反向复制；`appModelRequestIntent` 深拷贝 `Inputs/Options/ReferenceVideoDurationsMs`。
- **这些转换没有新规则**；它存在的唯一原因是 `logicalmodel` 的 `CapabilitySpec/CapabilityMatch` 与 `generation` 同名类型（`types.go:11-17`）以及缓存类型不是领域类型。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_exports.go:131-160`（公开逻辑模型 raw 出口）、`runtime_state_wire.go:145-159`、`runtime_management.go:168-179`（仿真的正反转换）。
- 下游：`catalog.go`（`BuildCatalog`/`CapabilitySpecWithRoutePresets`/`EnabledLogicalRouteSpecs`）、`runtime_router.go`（`domainRouteBlocked`）、`runtime_bridge.go`（`groupTierPricesWithPolicy` 定义在 `runtime_billing_orders.go:245-259`）、`generation`。
- 跨域边：绿地不需要“domain↔app”双类型；`catalog` 用本域 typed 合同直接投影，调用方经 `logicalmodel/api`。

## 4. 反思（旧实现的反面教材或可复用内核）
- 反面 1：**重复类型导致 140 行纯拷贝**：`CapabilityMatch`/`CapabilityIssue`/`CapabilitySpec`/`Intent` 多次逐字段转换（`:169-256`），每加一个字段要改四处；这是最明确的“不要照搬”信号。绿地只保留一套 `api` 类型，内部 `internal` 直接使用或做一次轻量映射。
- 反面 2：用 5 个函数字段（`CatalogAccess` 3 个 + `CatalogOptions` 4 个实际共 7 个回调）把分组/价格/健康/能力全部倒灌给 `catalog.go`，调用方顺序决定正确性；绿地应传值/窄接口。
- 反面 3：`domainRouteBlocked` 把缓存线路转回 `CatalogRoute` 再调 `logicalRouteBlocked`（又一次拷贝）；`appSimulationResult` 再转回，形成“域→app→域”往返。
- 反面 4：`ModelMultiplierBPS` 每次 `BuildCatalog` 每个模型都调 `access.pricing`（可能查分组快照），效率低但 N 通常小；`TierPrice` 每条线路每档同样。
- 可取：`BuildCatalog` 的纯投影接口设计本身清晰（输入模型+访问规则+选项，输出 DTO）；若去掉重复类型，这是好形状。

## 5. 绿地重写落点（What if rewriting）
- 落点：不迁移。`capability/logicalmodel/catalog` 直接以 `api.LogicalModel/Revision/Route/PriceSKU/GroupGrant` 等 typed 值计算公开投影；`routing` 直接返回 `api.ResolvedRoute`；`surface/http` 输出 DTO。若需要“内部缓存类型”，只在 `routing/internal` 定义一次并直接实现所需字段，不跨层拷贝。
- 要保留的语义：`BuildCatalog` 的输入输出与顺序（`Ordered`）；分组定价/倍率回调所代表的规则（改由 typed `GroupGrant` + `billing` 定价 api）；系统级绕过可见性仅内部使用。
- 必须改变的做法：删除双类型别名与所有转换；不通过函数字段注依赖；不把 `generation` 同名类型搬来搬去。
- 最小测试点：目录顺序保持；分组倍率/可见性/阻断/意图匹配通过 typed 入口表驱动；删除转换层后行为不变（对照测试）。

## 6. 证据
- `backend/internal/logicalmodel/runtime_logical_catalog.go:23-110` — `publicLogicalModels` 与回调注入。
- `backend/internal/logicalmodel/runtime_logical_catalog.go:112-167` — 缓存→领域类型转换。
- `backend/internal/logicalmodel/runtime_logical_catalog.go:169-258` — 匹配/仿真/意图的反向拷贝。
- `backend/internal/logicalmodel/types.go:11-17` — `generation` 类型 alias（根因）。
