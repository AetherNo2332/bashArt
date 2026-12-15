# `models.go`

> 域：channeladmin · 角色：渠道模型 CRUD、契约校验与初始同步（核心用例） · 迁移判断：保留并重写 · 代码量：约 482 行

## 1. 角色（承担什么）

渠道模型（`channel_models`）的管理用例：标签/描述/展示名校验，模型标识与协议契约规范化，能力配置规范化，价格档规范化与摘要回填，批量软删与引用保护，渠道创建时按 `ModelsJSON` 同步初始模型，以及价格档 `providerModelKey` 跟随。属于「用例编排 + 不变量校验」，仍直接操作 `repository.Repository` 并通过 `deps` 函数字段委托给 pricingtier/generation。

## 2. 业务逻辑（可验证的事实）

- ✅ 标签：最多 **5** 个；`text` 去空白后 **1–12 rune**；同文不得重复；`color` 只允许 `purple|blue|green|gold|orange|pink`（19-42）。
- ✅ 描述去空白后 **≤500 rune**；`channelLabel` 去空白，**等于 `providerModelKey` 时归一为空**，长度 **≤80 rune**；`displayName` 为空时落「未分类」；`icon` 去空白（126-149、207-214）。
- ✅ 模型契约（`NormalizeChannelModelContractWithRegistry`，284-309）：`modelKey` 必填、`providerModelKey` 缺省等于 `modelKey`、二者都去掉 `models/` 前缀；`capability` 小写去空白必填；`protocol` 必须能 `registry.Resolve` 到 adapter，且 `Metadata().Enabled == true`、`UnavailableReason == ""`；adapter 声明了 `Categories[0]` 时 capacity 必须等于它，否则报「模型能力与请求协议不匹配」；若 `generation.ProtocolAuthUsesSecretKey(adapter.Auth)`，渠道必须同时配置非空 `APIKey` 与 `SecretKey`（否则要求先去渠道配置）。
- ✅ 同一渠道内模型唯一性按**未删除记录（含禁用）**检查：`ChannelModelByKeyIncludingDisabled(channelID, modelKey)` 命中且 `ID != 当前编辑 ID` → 400「该渠道已存在模型 …，请直接编辑已有模型」（150-156）。
- ✅ 能力配置规范化：仅 `text|image|video` 走 `deps.NormalizeCapabilityForModel`（带 registry）；其它 capability 保存时清空 `CapabilityConfigJSON` 并把 `CapabilityVersion=0`（157-166、249-271）。更新时仅当编码后的配置字符串变化才 `CapabilityVersion++`（266-268）。
- ✅ 保存（`SaveAdminChannelModel`）：`RequireAdmin` → 准备 draft（校验 + 价格档规范化 + 币种规范化）→ 应用 draft。更新已有模型时 `PriceVersion++`；新建 `PriceVersion=1`、`Enabled=true`、`PriceCurrency` 默认 `credits`；`PriceCurrency` 只接受 `credits|USD|CNY`，其余 400「计价货币只支持积分、USD 或 CNY」（`service.go:82-93`，187-247）。
- ✅ 价格档摘要回填 + 参考视频计费校验 + 档位能力校验依次执行后才落库；保存成功后失效路由目录并 `SyncChannelModelNames`（225-246）。**`ApplyPriceTierSummary` 会把模型标量价格按「默认档」重写**（见 `runtime_tiers.go:277-304`）。
- ✅ 删除（322-369）：`DeleteAdminChannelModels` 接受 1..**100** 个去空白且去重的模型 ID（`NormalizeAdminChannelModelDeleteIDs`，371-389）；要求全部属于该渠道的未删除模型，否则 400「所选渠道模型中存在已删除或不属于当前渠道的记录，请刷新后重试」；仓储返回 `ErrChannelModelInUse` 时 400「…仍被前台模型供应线路或进行中任务使用，本次未删除任何模型」——**引用保护：被 logicalmodel 路由或进行中任务引用的模型不可删**；成功后失效路由目录。
- ✅ 初始模型同步（`syncInitialChannelModelsWith`，395-437）：按渠道 `ModelsJSON` 去重、去 `models/` 前缀；命中 `RetiredModelsJSON`（忽略大小写、去 `models/`）的跳过；已有记录保持；缺失的新建为「禁用、`fixed_request`、`PriceConfigured=false`、价格 0、`priceVersion=1`、显示名未分类」；**不在期望集合中的旧模型被禁用**，只有从启用变禁用时才 `PriceVersion++`。新建模型默认不启用、不自动定价（防自动发现绕过定价边界）。
- ✅ 首次读取兜底：`AdminChannelModels` 若渠道没有任何模型记录，会按 `ModelsJSON` 初始化一次（465-478）；返回前对每条模型做能力配置规范化（仅用于返回展示，失败则跳过该条，不阻断列表，74-91）。
- ✅ `EnsureSystemChannelModels`（启动期兜底，44-61）：系统渠道无模型记录时按 `ModelsJSON` 同步。
- ✅ 价格档 `ProviderModelKey` 跟随：更新时若 `providerModelKey` 变化，所有原 `providerModelKey` 等于旧值（去 `models/`）的档同步改为新值（439-447）。
- ✅ `SystemChannelModel(channelID, modelKey)` 去空白并去 `models/` 前缀后按 `(channelID, modelKey)` 查（95-97）；`SystemChannelHasProtocol` 只统计启用模型（99-110）。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧 handler 的渠道模型管理路由（`finance.go`、`finance_model_import_routes.go`、`finance_model_mutation_routes.go`）、`transfer.go` 导入、`health`（通过 `AdminChannelModels` / `ChannelModelJSON`）。
- 下游：`repository`（`channel_models`、`channel_model_price_tiers`、`model_channels`）、`deps.NormalizeCapabilityForModel` / `DecodeCapability` / `NormalizePriceTiers` / `ApplyPriceTierSummary` / `ValidateTierCapabilities` / `ApplyReferenceVideoBilling`、`protocol.Registry` 解析、`generation.ProtocolAuthUsesSecretKey`、`audit`（本文件不写，见反思）。
- 02 边：`channeladmin → logicalmodel` 的**删除引用保护**是反向依赖（旧仓由 repository 检查前台路由引用，见 `DeleteChannelModels`）；`channeladmin → protocol/generation` 做协议与能力规范化。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：`models.go` 把「模型 CRUD 用例」与「价格档规范化（`runtime_tiers.go`）」「能力规范化（`runtime_capability.go`）」「能力校验（`generation`/`logicalmodel`）」纠缠在 `Service` 的 13 个函数字段上；`New(repo, Deps{})` 允许缺依赖构造，缺失时才报 500「模型能力校验未配置」/「渠道模型价格校验未配置」/「渠道模型价格策略未配置」（158-160、167-169、222-224），错误发现晚。
- 病灶：**保存/删除用例本身没有写管理员审计**（`SaveAdminChannelModel`、`DeleteAdminChannelModels` 均无 `audit.WithAudit`），而 PR13 §1.1 要求「所有管理写经 audit 记账」。绿地把审计作为 Admin 用例的必选依赖而非可空 deps；这是旧→新的明确缺口 ❓（也可能由旧 handler 层另记，需核对）。
- 病灶：`AdminChannelModels` 在展示路径顺手做能力规范化且吞掉 decode/normalize 错误（79-85），读接口带副作用；应移到 `pricingtier/channels` 的纯函数或在保存时固化。
- 病灶：模型唯一性依赖 DB 部分唯一索引 `(channel_id, model_key) WHERE deleted_at IS NULL`，但应用层用「含禁用」查询做冲突检查，二者一致；绿地要保留部分唯一索引并把冲突映射为稳定错误码而非中文文案。
- 可复用内核：删除的「全部属于当前渠道 + 引用保护 + 本次不删任何」原子语义；新模型默认禁用、默认未定价；`RetiredModelsJSON` 防止目录重新发现已合并 SKU；`models/` 前缀归一；能力/价格版本自增只在内容变化时；默认档摘要回填。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/channeladmin/pricingtier/internal`（标签/价格档/能力校验的纯规则）、`capability/channeladmin/channels`（模型契约校验）、`capability/channeladmin/module.go`（保存/删除用例编排与审计）、`capability/channeladmin/store/`（`channel_models`、`channel_model_price_tiers` 同 store ownership）。价格校验纯函数应留在 `pricingtier`，不要再经 `billing`/`logicalmodel` 回调（ABI 依赖倒挂）。
- 必须保留：标签 5/12/颜色白名单；描述 500、channelLabel 80；协议必须启用且能力匹配；`ProtocolAuthUsesSecretKey` 要求双密钥；同渠道模型唯一（含禁用）冲突；批量删除 1..100 且引用保护整批拒；新模型默认禁用未定价；`RetiredModelsJSON`；能力/价格版本只在变更时递增；摘要默认档语义。
- 必须改变：拆掉 `Deps` 函数字段，改为 `api.Deps` 明确端口（`audit.Recorder` + `pricingtier` 纯函数 + 可选 generation 规范化端口）；保存/删除必须审计；读路径不吞错；错误用 `api/errors.go` 稳定分类而非中文串。
- 最小测试点：标签/描述边界负例；协议未启用/能力不匹配/缺 SecretKey；同 key 冲突（含禁用）；批量删 100/101、跨渠道 ID、被路由引用；`ModelsJSON` 同步的新建禁用、移出即禁用、Retired 跳过；能力未变不升版本。

## 6. 证据

- `backend/internal/channeladmin/models.go:19-42` — 标签规则。
- `backend/internal/channeladmin/models.go:126-185` — draft 准备：标签/描述/契约/冲突/能力规范化。
- `backend/internal/channeladmin/models.go:187-247` — 应用 draft：版本、币种、摘要、参考视频、能力校验、保存。
- `backend/internal/channeladmin/models.go:284-309` — 模型契约与协议鉴权要求。
- `backend/internal/channeladmin/models.go:322-389` — 批量删除、归属校验、引用保护、100 上限。
- `backend/internal/channeladmin/models.go:395-437` — 初始模型同步与退役键跳过。
- `backend/internal/repository/finance_channel_models.go:252-313` — `DeleteChannelModels` 的引用保护实现（相邻文件，仅作证据）。
