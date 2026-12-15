# `health/channel_admin.go`

> 域：channeladmin（health 子包） · 角色：健康适配器（渠道模型原始 JSON 投影 + 委托 AdminChannelModels） · 迁移判断：收敛合并（模型健康非 W1） · 代码量：约 90 行

## 1. 角色（承担什么）

`ChannelAdminAdapter` 把 `*channeladmin.Service`、仓储侧 `ChannelModelReader`（`ChannelModelJSON(channel, id)`）、`SyncChannelModelNames` 回调、`InvalidateRouteCatalog` 回调拼成 `health.ChannelAdminPort`：提供 `AdminChannelModelsRaw(actor, id)`（管理员校验 + 取渠道模型 + 转成含成本字段的 JSON 投影）、`SyncChannelModelNames(id)`、`InvalidateRouteCatalog()`、`ChannelModelRaw(channel, id)`；并提供 `ChannelModelJSON(item)` 这个**把 JSON-hidden 的 `PriceTiers`/`CostPricing` 显式带出的投影**。它是旧健康域与 channeladmin 之间的适配文件。

## 2. 业务逻辑（可验证的事实）

- ✅ `ChannelModelReader`（13-15）：`ChannelModelJSON(channelID, modelID) (json.RawMessage, error)`。
- ✅ `ChannelAdminAdapterOptions`（17-22）：`Domain *channeladmin.Service`、`Models ChannelModelReader`、`SyncChannelModelNames func(string) error`、`InvalidateRouteCatalog func()`。
- ✅ 构造（35-48）：四者任一缺失 → 503「模型健康服务未配置」。
- ✅ `AdminChannelModelsRaw(actor, id)`（50-64）：调 `domain.AdminChannelModels(actor, id)`（该函数**内部已 `RequireAdmin`** 并做能力配置规范化）；逐条 `ChannelModelJSON(item)` → `[]json.RawMessage`。
- ✅ `SyncChannelModelNames(id)` / `InvalidateRouteCatalog()`（66-68）：直接调回调；`ChannelModelRaw(channel, id)`（70-72）→ `models.ChannelModelJSON`。
- ✅ `ChannelModelJSON(item)`（76-85）：把 `item` 与每个 tier 的 `CostPricing` 显式包成 `{"model.ChannelModel", "priceTiers":[{tier, "costPricing": ...}]}` 的 JSON；因为 `model.ChannelModelPriceTier.CostPricing` 标了 `json:"-"`（`model/models_channel.go:90`），默认序列化会丢成本；本函数用于**管理员鉴权后的健康/管理投影**（注释 74-75：「含 JSON-hidden tier costs」）。`channelModelPriceTier` 嵌入 tier 再加 `costPricing` 字段（87-90）。
- ✅ 健康模块的 `AdminAllChannelModels`（`health/service.go:83-106`）用它拉全渠道模型并合并 `channelName/channelEnabled`；`ChannelModelRaw` 用于启停接口返回单模型原始投影。
- ✅ 风险点：`ChannelModelJSON` 输出**成本价**（上游成本），只应给管理员；它依赖调用方鉴权，本函数本身不鉴权（导出函数，任意包可调）——❓ 需确认没有泄漏到非管理 DTO。

## 3. 连接（谁用它 / 它用什么）

- 上游：`health/service.go`（`AdminAllChannelModels`、`SetAdminChannelModelEnabled`）、`cmd/server/bootstrap/admin_bootstrap.go:136`（`health.NewChannelAdminAdapter`）。
- 下游：`channeladmin.Service.AdminChannelModels`、`ChannelModelReader`（旧 `adminstore` 实现）、`model.ChannelModel` / `model.ChannelModelPriceTier` / `model.CreditCostPricing`。
- 02 边：`health/observability → channeladmin`（模型列表与原始投影）；另外 `health` 已 import `channeladmin`（`RequireAdmin`、类型），反向又由 channeladmin 装配 adapter——旧包之间的环形关系。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：健康适配器放在 `channeladmin/health`，但又 import `channeladmin` 与 `health` 无关的仓储读取接口；`AdminChannelModelsRaw` 再次触发 `AdminChannelModels` 的能力规范化（写读路径副作用）；`ChannelModelJSON` 导出且无鉴权，靠调用方自觉。
- 病灶：`ChannelModelJSON` 手工复制嵌入结构只为带出 `json:"-"` 的成本字段，是「JSON 隐藏字段要人工补投影」的又一例（同 `runtime_store.go`）；绿地让管理投影显式定义字段并做权限分层（成本仅管理员）。
- 可复用内核：成本价只在管理员投影出现、且要显式构造；渠道模型列表要带所属渠道名/启用状态（`health/service.go:107-127` 的 raw JSON 合并，避免数字变 float64）；模型健康/启停仍要求管理员。

## 5. 绿地重写落点（What if rewriting）

- 落点：**模型健康/启停不在 PR13 §1.1 的 W1 `channeladmin` 子包清单**（channels/pricingtier/calllog/store/surface/http），W1 不落；若后续要做可观测/健康，归 `capability/channeladmin` 的只读 `surface/http`（管理员投影显式含成本字段）或独立 observability/analytics 读模型，不在 channeladmin 内放 `health` 子包。
- 必须保留（若恢复）：管理员才可看成本；模型列表带渠道名/启用；原始 JSON 合并时不做 float64 中转。
- 必须改变：不导出无鉴权的 raw 投影函数；成本字段显式走管理员 DTO；不在渠道管理包内做健康适配。
- 最小测试点（若恢复）：非管理员看不到成本；管理员看到成本；列表合并保留大整数精度。

## 6. 证据

- `backend/internal/channeladmin/health/channel_admin.go:13-48` — 端口/选项/构造校验。
- `backend/internal/channeladmin/health/channel_admin.go:50-72` — 原始投影与回调转发。
- `backend/internal/channeladmin/health/channel_admin.go:74-90` — `ChannelModelJSON` 带出成本字段。
- `backend/internal/model/models_channel.go:84-119` — 价档与 `CostPricing json:"-"`。
- `backend/internal/channeladmin/health/service.go:83-127` — 使用方（全渠道列表/合并）。
- `backend/cmd/server/bootstrap/admin_bootstrap.go:136` — 装配点。
