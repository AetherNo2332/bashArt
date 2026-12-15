# `runtime_catalog_import.go`

> 域：channeladmin · 角色：渠道模型自动发现 / 预览 / 选择导入 · 迁移判断：改判修订（W1 不做） · 代码量：约 164 行

## 1. 角色（承担什么）

管理端「拉取/导入上游模型」的用例层：用**服务端保存的渠道凭据**访问上游 `/models`，把上游目录与当前渠道模型比对，生成待建清单；三个入口分别是「拉取并补齐缺失模型（默认禁用）」「只预览目录」「只导入管理员勾选且仍存在的模型」。属于管理员自定义渠道的运营辅助，W1 不落。

## 2. 业务逻辑（可验证的事实）

- ✅ `FetchAdminChannelModels`（13-62）：`RequireAdmin` → `adminSystemChannel(channelID)`（解密）→ 解析 `HeadersJSON` → 以保存的 `BaseURL/APIKey/APIFormat/Headers` 调 `FetchChannelModels`（**密钥不经过浏览器**，注释 25）→ 取该渠道全部（含禁用）模型，按 `channelModelCatalogKey(modelKey)`（trim + 去 `models/` + 小写）建已知集合 → `retiredChannelModelKeys(channel.RetiredModelsJSON)` → 上游返回中不在已知且不在 retired 的，每个生成 `MODEL` 前缀新 ID、`Enabled=false`、`BillingMode="fixed_request"`、`DisplayName="未分类"`、`PriceVersion=1`、`PriceConfigured` 默认 false → `repo.CreateMissingChannelModels(missing)` → `added>0` 才失效路由目录 → 返回 `{Models, Added}`。
- ✅ 边界：自动发现**不能绕过定价边界**：新模型一律禁用且未定价（注释 47）；已删除（软删）的模型仍可重新发现（只按未删除记录去重，注释 30）；`RetiredModelsJSON` 中的 SKU 永不重建。
- ✅ `PreviewAdminChannelModels`（64-70）：`RequireAdmin` → 只读取上游目录（`fetchAdminChannelModelCatalog`），**不写库**。
- ✅ `ImportAdminChannelModels`（72-148）：`RequireAdmin` → 取渠道（解密）→ 重新拉上游目录 → 校验：`selected` 非空、`<= 500`（400「单次最多导入 500 个模型」）；每个选中名去 `models/` 前缀和空白，按小写 catalog key 在上游目录中查找，找不到 → 400「所选模型不在上游模型目录中：<name>」；重复选中去重（保留上游 canonical 名）；`len(chosen)==0` → 400「请至少选择一个有效的模型」；
  - 过滤已有：按 `firstNonEmpty(ProviderModelKey, ModelKey)` 的 catalog key 建 known；retired 跳过；缺失的生成 `Enabled=false`、`fixed_request`、`PriceConfigured=false`、`PriceVersion=1` 模型（`MODEL` 前缀）→ `CreateMissingChannelModels` → `added>0` 才失效目录 → 返回 `{Models: chosen, Added}`。
- ✅ 三个入口都只操作**系统渠道**（`adminSystemChannel`）。`ImportAdminChannelModels` 的 `AdminChannelModelImportRequest{Models []string}` 与结果类型 `AdminChannelModelFetchResult{Models, Added}` 定义在 `types.go:120-127`。
- 🛠️ W1 范围：PR13 §1.1 锁定只做 system 渠道的**手动**管理；自定义渠道的目录拉取/自动发现不属于 W1；模型探测与自定义中转也不做。绿地不要恢复。
- ❓ 这些导入/拉取入口**未写管理员审计**（`CreateMissingChannelModels` 后只有 `invalidateRouteCatalog`）；若后续恢复必须补审计（记录来源目录、新增 key 列表）。旧 `channel_runtime` 的 `ENABLE_PROVIDER_PLUGINS` 也会在 `FetchChannelModelCatalog` 里叠加厂商目录（`runtime_catalog_plugin.go`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧 handler 的 `finance_model_import_routes.go`（`AdminChannelModelImportRequest`）、渠道管理端「拉取模型/导入」按钮路由。
- 下游：`FetchChannelModels` / `FetchChannelModelCatalog`（`runtime_catalog.go`）、`repo.AdminSystemChannel / ChannelModels / CreateMissingChannelModels`、`retiredChannelModelKeys` / `channelModelCatalogKey`（`models.go:449-463`）、`invalidateRouteCatalog`、`ParseOutboundHeadersJSON`（`runtime_helpers.go`）。
- 02 边：`channeladmin → providercatalog`（目录响应投影）、`channeladmin → outbound`；这些边随 W1 取消自定义渠道目录而整体延后。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：三个入口各自重新拉上游（导入还会再拉一遍），上游请求无缓存/频控，重试成本高；绿地若恢复应在用例层一次拉取后复用。
- 病灶：缺少审计与并发保护；`CreateMissingChannelModels` 与 `invalidateRouteCatalog` 之间无失败补偿；`ImportAdminChannelModels` 先拉目录后写库，两步之间上游变化可出现竞态（按目录名匹配，可接受）。
- 病灶：`unknown` 的 `providercatalog.NormalizeModelID` 归一与 `channelModelCatalogKey` 的 trim/小写两套 key 规则；绿地把「上游模型 ID 归一」收敛到一个纯函数，避免去重漏。
- 可复用内核：自动发现只建禁用未定价模型；`RetiredModelsJSON` 防复活；导入 500 上限；必须属于上游目录且为管理员显式勾选；服务端使用已保存凭据；错误不泄露 key。

## 5. 绿地重写落点（What if rewriting）

- 落点：**W1 不落**（无自定义渠道目录）。若后续恢复：`capability/channeladmin/channels/internal`（发现 diff：existing/retired/upstream → missing 的纯函数）+ `module.go`（Admin 用例 + 审计）+ 出站经 `foundation/outbound` 端口；不保留 `Runtime` 壳与 raw JSON store 桥。
- 必须保留（若恢复）：只建禁用未定价模型；retired 不复活；`models/` 前缀与大小写归一；导入 1..500、必须仍存在上游；服务端凭据；管理员权限；预览不写库。
- 必须改变：补审计；上游目录单次获取；幂等（并发重复导入唯一索引兜底）；错误码化。
- 最小测试点（若恢复）：上游多返回/少返回/改名；已有模型不重复建；retired 跳过；selected 含不存在模型必须整体拒绝；500/501 上限；预览零写入。

## 6. 证据

- `backend/internal/channeladmin/runtime_catalog_import.go:13-62` — 拉取并补齐缺失模型（默认禁用、retired 跳过、added>0 失效目录）。
- `backend/internal/channeladmin/runtime_catalog_import.go:64-70` — 预览不写库。
- `backend/internal/channeladmin/runtime_catalog_import.go:72-148` — 选择导入的校验、去重、上限与落库。
- `backend/internal/channeladmin/runtime_catalog_import.go:150-164` — 目录读取与密钥服务端使用。
- `backend/internal/channeladmin/models.go:449-463` — `retiredChannelModelKeys` / `channelModelCatalogKey` 规则。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.1 — W1 只做 system 渠道手动管理。
