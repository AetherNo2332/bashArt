# `transfer.go`

> 域：channeladmin · 角色：系统渠道配置导出 / 导入（不含密钥） · 迁移判断：改判修订（W1 后续切片） · 代码量：约 221 行

## 1. 角色（承担什么）

管理端系统渠道配置的批量导出与导入：`ExportSystemChannels(actor, ids)` 生成 `yingce.system-channels` v1 文件（渠道基础配置 + 全部模型 + 价格档 + 能力配置 + 媒体传输策略，**不含 APIKey/SecretKey/Headers/ProxyURL**）；`ImportSystemChannels(actor, payload)` 按名称 upsert 渠道、逐模型保存并收集错误。属于运维/迁移能力，PR13 §1.1 的 W1 清单未包含，建议改判延后。

## 2. 业务逻辑（可验证的事实）

- ✅ 导出（17-60）：`RequireAdmin` → 取全部系统渠道（含禁用）；`ids` 非空时只导出命中的；构造 `{format:"yingce.system-channels", version:1, exportedAt:UTC now, channels:[]}`；每个渠道读取全部模型（含禁用）+ `channel_media_transport:<id>`；模型导出（62-103）字段：`modelKey/providerModelKey/displayName/channelLabel/tags/description/icon/capability/protocol/billingMode/五项价格/priceConfigured/enabled/capabilityConfig（解码后）/priceTiers（逐档含 selector、resolution、videoSeconds、providerModelKey、billingMode、售价、两种参考视频价、priceConfigured、enabled）/priceCurrency（缺省 credits）/referenceVideoBilling`；**导出结构（`types.go:151-165`）没有 APIKey/SecretKey/Headers/ProxyURL**，但保留 BaseURL。
  - 注意：**导出会带上成本**：`exportChannelModel` 对每个档赋值 `CostPricing`（80），而 `ChannelModelPriceTierRequest.CostPricing` 的 JSON 标签是 `json:"costPricing"`（`types.go:101`）、`CreditCostPricing` 的 8 个字段均有 JSON 标签（`model/credit_cost.go:5-15`），所以导出文件包含 `costPricing`（内部成本价）。旧导出只排除了密钥/请求头/代理，**没有排除成本**——绿地若做导出必须明确是否导出成本（建议不含或单独权限）。销售价与参考视频售价明确导出。
- ✅ 导入（105-168）：`RequireAdmin`；校验 `Format == "yingce.system-channels"`、`Version == 1`；`Channels` 非空且 **≤200**（`maxImportedSystemChannels`）；渠道名 trim 后非空且文件内唯一；每渠道模型数 **≤500**（`maxImportedChannelModels`）；按已有渠道名建 `byName`（同名取第一条）；
  - 逐渠道：`importSystemChannel`（170-194）：构造 `ChannelInput{MediaTransport, Name, BaseURL, SortOrder, UseGlobalConcurrency: limit<=0, ConcurrencyLimit}`；**已存在同名 → `UpdateSystemChannel`**（不修改密钥/模型列表，因为 `Models` 未传；`Enabled` 未传 → 保持原状态）；**新渠道 → 禁用态创建**（`disabled=false` 传入 → `Enabled=false`），创建成功后若文件带 `CatalogProviderID` 则 `UpdateSystemChannelCatalogProvider`（错误被忽略 `_ =`）；返回 `(channelID, created)`；
  - 逐模型：`importChannelModel`（196-217）：`modelKey` 去空白去 `models/` 前缀，空报错；按 `ChannelModelByKeyIncludingDisabled(channelID, modelKey)` 找现有 ID（未删除记录），调 `SaveAdminChannelModel(actor, channelID, existingID, imported.ChannelModelRequest)`；若导入的 `SortOrder` 与保存值不同且合法（0..999999）再 `UpdateChannelModelSort`；单渠道/单模型失败不中断，累计到 `result.Errors`；`SavedModels` 计数成功数；
  - 结束后 `invalidateRouteCatalog()`；返回 `{CreatedChannels, UpdatedChannels, SavedModels, Errors}`。
- ✅ 事务边界：渠道级与模型级**不在一个大事务**里；渠道创建是事务（`CreateImportedSystemChannel` → `createSystemChannel`），每个模型保存各自事务（`SaveAdminChannelModel`）；部分成功是设计语义（`Errors` 列表）。导入对已存在的渠道只更新 `Name/BaseURL/SortOrder/ConcurrencyLimit/MediaTransport`，**不会覆盖密钥/Enabled/模型列表**；对新建渠道不带密钥（所以导入后需管理员补 `APIKey`/`SecretKey`——文件本来也不导出密钥）。
- ✅ `MarshalSystemChannelExport`（219-221）：`json.MarshalIndent(value, "", "  ")`。
- 🛠️ W1 结论：PR13 §1.1 未把导出/导入列为 W1 子包能力；且它依赖 `Service` 全量模型保存逻辑（含能力/价格档校验）。建议**改判修订为后续切片**：保留「无密钥导出 + 禁用态导入 + 按名 upsert」的语义，但 W1 不实现；若实现须补审计（当前导出/导入均**无管理员审计**）。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧 handler 的管理端渠道导入/导出路由（`SystemChannelExport` 请求/响应体）。
- 下游：`repository.SystemChannels / ChannelModels / ChannelModelByKeyIncludingDisabled / UpdateSystemChannelCatalogProvider`、`channelMediaTransport`、`SaveAdminChannelModel`、`UpdateSystemChannel`、`CreateImportedSystemChannel`、`CreateSystemChannel` 事务、`generation` 能力解码、`audit`（仅创建/更新内部写，导入本身无）。
- 02 边：`channeladmin → logicalmodel` 无直接；导出模型/价档是前台目录的上游配置数据；导入后需 `invalidateRouteCatalog`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：导出/导入是大用例，**没有审计**、没有导出文件大小上限（仅随渠道/模型数间接受限）、没有版本迁移策略（只认 version 1）；导入同名渠道「更新」语义不覆盖 `Enabled`（文件中 `enabled` 字段对已存在渠道被忽略）——与直觉不符 ❓。
- 病灶：导入逐模型各自事务 + 错误收集，渠道已建但模型全失败时仍算「created」；没有回滚或 dry-run；`CatalogProviderID` 更新错误被吞（191）。
- 病灶：导出的 `SystemChannelExportChannel` 不含 `ProxyURL`/`Headers`，但含 `BaseURL`；导入时 `ChannelInput` 没传 `Headers`/`ProxyURL`/`APIKey`/`SecretKey` → 新渠道必然缺凭据与自定义头（需人工补），老渠道保留旧值。这些「不导出什么」需在绿地明确成文档。
- 可复用内核：导出**绝不包含密钥**（`ChannelExport` 字段集是证据）；导入新渠道默认禁用（避免导入即启用未经审核的 URL）；同名 upsert；1..200 渠道、每渠道 ≤500 模型；逐项错误收集 + 计数；`models/` 前缀归一；导入后失效目录；模型导入走同一套保存校验（价档/能力）。
- 若保留导出：旧导出包含 `costPricing`（成本价）；这是管理员导出文件的一部分（`transfer.go:80`、`types.go:100-118`、`model/credit_cost.go:5-15`），绿地要明确成本是否随导出/导入流转（建议只管理员、或剔除成本）。

## 5. 绿地重写落点（What if rewriting）

- 落点：**W1 不落**（作为后续切片）。若实现：放 `capability/channeladmin/surface/http`（导出/导入端点） + `module.go`（批量 upsert 用例 + 审计），store 提供批量写入/按名查询；导出 DTO 在 `api` 显式定义（无密钥/头/代理），版本号与上限常量随 `api` 导出；导入用「先校验整包 → 单事务/每渠道事务 + 错误报告」；导入文件不含凭据，故导入后渠道需管理员补密钥。
- 必须保留：格式名/版本校验；200/500 上限；渠道名非空唯一；无密钥字段；新建默认禁用；同名 upsert 不覆盖密钥；`models/` 前缀归一；错误收集不清空已成功项；导入后失效目录。
- 必须改变：补审计；补导出/导入大小上限；`CatalogProviderID` 更新错误不要吞；明确 `enabled` 对已存在渠道的语义（当前忽略，应显式文档/修复）；明确成本价是否导出。
- 最小测试点：坏 format/version；空 channels；>200；同名重复；>500 模型；已有渠道更新不动密钥/Enabled；新建禁用；模型 key 前缀；部分失败返回 errors 与 count；导出 JSON 无 `apiKey/secretKey/headers`。

## 6. 证据

- `backend/internal/channeladmin/transfer.go:17-60` — 导出入口与字段集。
- `backend/internal/channeladmin/transfer.go:62-103` — 单模型导出（价档/能力/币种）。
- `backend/internal/channeladmin/transfer.go:105-168` — 导入校验、错误收集与失效目录。
- `backend/internal/channeladmin/transfer.go:170-217` — 渠道 upsert 与模型导入。
- `backend/internal/channeladmin/types.go:137-172` — 导出常量与不含密钥的结构。
- `backend/internal/channeladmin/channels.go:91-140,237-298` — 导入复用的创建/更新路径。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.1 — W1 子包清单不含导出/导入。
