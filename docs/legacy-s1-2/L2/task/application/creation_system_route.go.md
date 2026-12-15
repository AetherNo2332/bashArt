# `application/creation_system_route.go`

> 域：task · 角色：系统渠道路由解析与 provider 选择回写 · 迁移判断：收敛合并 · 代码量：约 73 行

## 1. 角色（承担什么）

系统渠道（非逻辑模型）路由的完整解析流程：读渠道/模型/访问组 → 能力配置归一 → 参数/屏幕 → intent 校验 → 计算价档 → 回写 config 并记 Preparation。

## 2. 业务逻辑（可验证的事实）

- ✅ 流程：`loadSystemChannelSelection` → `systemConfig` → `normalizedCapability` → `normalizeSystemScreen` → `systemCapabilitySpec` → `ApplyChannelCapabilityDefaults` → `resolveSystemImageParameters` → `systemSelectionIntent` → `validateSystemIntent` → `systemPricingIntent` → `systemPriceTier` → `applySystemProviderSelection` → `recordPreparedSystemChannel`（`creation_system_route.go:11-50`）。
- ✅ `systemSelectionIntent`：写回 `config`；`capabilityOptions` 从 config 抽（仅声明项）；`IntentFromTaskInput`；image 时 `NormalizeImageSizeIntent` 并同步 capabilityOptions/config（`:53-72`）。
- ✅ `applySystemProviderSelection`：写 channelId/model/channelModelKey/**priceTierId**/providerModelKey（价档优先，其次 channelModel，再次 modelKey）/interfaceType（协议）/apiFormat（由 channel.APIFormat+协议算）（`:74-81`）。

## 3. 连接（谁用它 / 它用什么）

上游：`creation_route.go:36-41`；下游：`loadSystemChannelSelection`/`systemCapabilitySpec`/`validateSystemIntent`/`systemPriceTier`（`creation_system_selection.go`）、generation、logicalmodel、billing.ValidatePriceTierPrice。跨域边：task → logicalmodel（价档）+ billing。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：价档必须通过 `ValidatePriceTierPrice`，无价直接 `ModelPriceNotConfigured`（不允许无价下单）；provider 选择字段由服务端写回。问题：任务域直接做“渠道选择 + 能力规格 + 价档匹配”，这是 logicalmodel/generation 的责任；该流程与前台模型流程（prepareLogicalRoute）是两条平行实现，参数求解/计价顺序稍有差异就可能报价与提交不一致。

## 5. 绿地重写落点（What if rewriting）

由 logicalmodel/generation 的 `Preparer` 统一两条路由（logical_model 与 system_channel），输出同一 `Prepared` 结构；task intake 只校验 `Prepared.ChargeMicrocredits>0` 与 `<= MaxCharge`（新仓 intake 已有），并把路由字段冻结进 task。删除 task 内重复的价档/能力匹配。

## 6. 证据

`backend/internal/task/application/creation_system_route.go:11-50,53-72,74-81`；`creation_system_selection.go:13-91`。
