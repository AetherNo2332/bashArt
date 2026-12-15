# `application/model_catalog.go`

> 域：creationplatform · 角色：模型目录投影（系统渠道 + 逻辑模型，按分组可见/能力过滤/功能位） · 迁移判断：收敛合并 · 代码量：约 96 行

## 1. 角色（承担什么）

`ModelCatalogAdapter` 实现 `ModelCatalogPort`：给定 `userID` 与 `Capability`，调用 `logicalmodel` 的分组访问与目录状态（系统渠道目录 + 逻辑模型目录，经 `FeatureFrontendModels` 功能位），投影成 CP 的 `ModelCatalog`/`ModelOption`（含可提交的 `ModelSelection`）。它只是目录读面，不负责价格计算或路由选择。

## 2. 业务逻辑（可验证的事实）

- ✅ `ModelCatalogSource`（`:17-22`）：四个函数字段——`UserAccess(userID)`、`SystemChannelCatalogStateRaw(access,intent)`、`LogicalModelsStateRaw(access,intent)`、`FeatureEnabled(feature)`；`NewModelCatalog` 四者任一 nil → `ErrApplicationUnavailable`（`:30-36`）。`ModelCatalogAdapter` 实现 `ModelCatalogPort`（`:28`）。
- ✅ `CreationModelCatalog(userID, capability)`（`:38-96`）：
  - `access := UserAccess(userID)`（用户分组访问）；`intent = json({capability})`；
  - `raw := SystemChannelCatalogStateRaw(access, intent)` → `logicalmodel.DecodeCatalogState` → `channels.Channels`/`channel.Models`；
  - 对每个 channel model：`analytics.NormalizeCapability(item.Capability) != string(capability)` → 跳过（能力过滤用公共归一 `analytics.NormalizeCapability`，不是 `Capability.Valid`）；
  - `label = FirstNonEmpty(item.DisplayName, item.ModelKey)`；若 `channel.DisplayName/Name` 非空 → `label = channelName + " 路 " + label`（“XX 路 模型名”）；
  - append `ModelOption{Selection:{ChannelID: channel.ID, ModelKey: item.ModelKey}, Capability: capability, Label: label, BillingMode: item.PricingMode, Available: item.Available}`（`:59-73`）。
  - 功能位：`frontend, err := FeatureEnabled(platform.FeatureFrontendModels)`；`err != nil || !frontend` → **直接返回系统渠道目录（逻辑模型不加）及 err**（`:74-77`）——注意 err != nil 时返回的是“部分目录 + err”，调用方会拿到 err；`!frontend` 时仅系统渠道目录（无 err）。
  - 若启用：`LogicalModelsStateRaw(access,intent)` → `logicalmodel.DecodeStateJSON(raw,&[]PublicLogicalModel)`；按 `NormalizeCapability(item.Capability) == string(capability)` 过滤；append `ModelOption{Selection:{LogicalModelID: item.ID}, Capability, Label: FirstNonEmpty(item.Name, item.Code), BillingMode: item.BillingMode, Available: true}`（`:78-95`）。
  - → **目录 = 系统渠道模型（在前）+ 逻辑模型（功能位开启时）**；逻辑模型条目 `Available` 恒 true；系统渠道条目 `Available` 取 `item.Available`；`BillingMode` 来自各自定价模式。
- ⚠️ 功能位关闭时逻辑模型不可见；失败时（`FeatureEnabled` 返回 err）仍返回系统渠道目录 + err，调用方通常因 err 失败，不会展示部分目录（行为可接受但需确认）。
- ⚠️ `BillingMode` 字段来自 `item.PricingMode`（系统渠道）与 `item.BillingMode`（逻辑模型）——两个名字不同的来源被投影为同一个字段；绿地 `logicalmodel`/`channeladmin` 应统一。
- ✅ 技能/渠道过滤/分组折扣不在这里：`access` 由 `logicalmodel` 的 `UserAccess` 决定（分组可见性/价格由 logicalmodel 拥有，`:14-16` 注释）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/creation_runtime.go:38-63`（构造 `ModelCatalogSource`：`svc.ModelUserAccess`、`svc.ModelRuntime.PublicSystemChannelCatalogStateRaw`、`PublicLogicalModelsStateRaw`、`svc.Platform().FeatureEnabled`）；`generation_runtime.go:118-123`；`gateway.go:74-86`（`/platform/v1/models`）。
- 下游：`logicalmodel`（`Access`、`DecodeCatalogState`、`DecodeStateJSON`、`PublicLogicalModel`/`CatalogState`）、`analytics.NormalizeCapability`、`kernel.FirstNonEmpty`、`platform.FeatureFrontendModels`、`cp.ModelOption/ModelSelection`。
- 跨域边：`creationplatform → logicalmodel`（目录/分组/可见性）、`→ platform`（功能位）、`→ channeladmin`（系统渠道/模型数据，经 logicalmodel 目录）。绿地：模型目录归 `capability/logicalmodel`（前台 `/api/models` 只读目录）与 `channeladmin`（系统渠道/模型/价格档只读）；`ModelCatalogPort` 退役。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：目录只投影不报价；能力过滤用归一化后的 capability；逻辑模型默认可用、系统渠道带 `Available`；分组可见性由 `UserAccess` 决定（不是 CP 自己算）；功能位控制逻辑模型是否展示。
- 反例：把“系统渠道目录 + 逻辑模型目录 + 功能位”拼在 CP 的生成运行时里，形成第二套目录投影（与 `logicalmodel` 的公开目录 `/api/models` 并存）；字段名 `PricingMode` vs `BillingMode` 混用；`Available=true` 对逻辑模型硬编码（不检查其路由可用性？）。绿地 W1 只落 `logical_model + system_channel`，目录由 `logicalmodel` 自己的 `surface/http` 提供，`channeladmin` 负责系统渠道模型；CP 不再拼目录。
- 反例：`analytics.NormalizeCapability` 与 `generation.NormalizeCapability` 是两份能力归一函数（旧仓“能力集合第二份”CPDT-04 的延伸）；绿地 `generation` 为唯一来源。
- 注意：功能位 `FeatureFrontendModels` 对应前台模型可见性；W1 已把 logicalmodel 作为一等目录（`docs/greenfield/04 §1.2`），是否还需要该功能位由 `policysettings`/`logicalmodel` 决定（❓）。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/logicalmodel/catalog` + `capability/logicalmodel/surface/http`（前台 `/api/models` 只读目录，含 `Revision`/路由/价格 SKU）；`capability/channeladmin` 的 `Directory`（系统渠道模型/价格档/`Available`）；`generation` 的 `NormalizeCapability` 唯一来源。`task` 不需目录方法（`SubmitForPrincipal` 的 model 由调用方给；预检解析）。
- 保留：分组可见性由 logicalmodel 决定；能力过滤；系统渠道在前/逻辑模型在后的展示顺序（如产品需要）；`Available` 语义；功能位控制（若仍需要）。
- 改变：删除 `ModelCatalogPort`/`ModelCatalog`/`ModelOption` 这套 CP 类型；统一 `BillingMode` 字段名；不再用 analytics 的能力归一；逻辑模型条目可用性由 revision/路由状态计算。
- 最小测试：能力过滤；分组不可见渠道不出现；功能位关闭时只出系统渠道；逻辑模型 `Available` 取实际可用性；DTO 不含密钥/内部字段（`ChannelSnapshot` 不出 APIKey，见 `04 §1.1`）。

## 6. 证据

- `backend/internal/creationplatform/application/model_catalog.go:14-36` — 来源端口与构造。
- `backend/internal/creationplatform/application/model_catalog.go:38-73` — 系统渠道目录投影。
- `backend/internal/creationplatform/application/model_catalog.go:74-96` — 功能位与逻辑模型投影。
- `backend/cmd/server/bootstrap/creation_runtime.go:38-63` — 组合根如何把 logicalmodel 目录接进 CP。
- 圣经：`PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.2`（logicalmodel 目录/前台 `/api/models`）。
