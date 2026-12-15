# `application/creation_system_selection.go`

> 域：task · 角色：系统渠道/模型选择合法性校验与价档选择 · 迁移判断：收敛合并 · 代码量：约 81 行

## 1. 角色（承担什么）

系统渠道路由的“可选项读取与合法性”：读系统渠道与渠道模型，校验访问与启用，构建能力规格并验证 intent，选出有效价档。

## 2. 业务逻辑（可验证的事实）

- ✅ `loadSystemChannelSelection`：要求 `config.channelId` 与 `config.model`（去 `models/` 前缀）；渠道必须存在、Enabled、`Scope==system`；`access.AllowsChannel(channelID)` 否则 `ModelCatalogMismatch`；模型存在、Enabled、Protocol 非空；错误全用 `kernel.InvalidModelSelection`（`:13-49`）。
- ✅ `systemCapabilitySpec`：非 audio 才从 `ModelCapabilityConfig` 构建 `CapabilitySpec`；audio 返回 nil（`:50-61`）。
- ✅ `validateSystemIntent`：intent capability 必须等于 channelModel.Capability；非 audio 必须匹配 `logicalmodel.MatchCapability`（`:62-76`）。
- ✅ `systemPriceTier`：先按 `pricingIntent` 找价档，找不到回退到 `intent`；仍无 或 `!billing.ValidatePriceTierPrice(...)` → `ModelPriceNotConfigured`（`:77-91`）。

## 3. 连接（谁用它 / 它用什么）

上游：`creation_system_route.go:12`、`creation_system_route.go:28-45`；下游：`store`（SystemChannel/ChannelModelState）、`logicalmodel.Access`、`generation`、`billing`。跨域边：task → logicalmodel access/价档、billing。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：渠道/模型/协议/分组访问四重校验、价档按“pricingIntent 优先回退 intent”且必须通过价格校验（无价不报价不提交）。问题：又一处把 logicalmodel 的目录访问与 billing 的价档校验写进 task；`Access` 在任务提交时读取，报价与提交之间若模型改配，需要靠 `Preparation`/`PinnedRoute` 冻结——系统渠道的冻结字段由 `recordPreparedSystemChannel` 写，但其失效/更新校验分散。

## 5. 绿地重写落点（What if rewriting）

归 logicalmodel（选择/访问/价档）与 generation（能力规格匹配），在 `Preparer` 的 `Prepare` 中完成并冻结；task 不 import `logicalmodel.Access`/`billing`。若需“报价锁定”，由 Prepared 携带 revision/价档 ID 进 task 行（`route_id/pricing` 等）。

## 6. 证据

`backend/internal/task/application/creation_system_selection.go:13-49,50-61,62-76,77-91`；`PR13 docs/greenfield/04-slice2-w1bc-spec.md:95-100`。
