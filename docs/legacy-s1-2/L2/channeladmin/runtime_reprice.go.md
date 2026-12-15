# `runtime_reprice.go`

> 域：channeladmin · 角色：批量调价（单渠道 / 跨系统渠道，乐观版本） · 迁移判断：保留并重写 · 代码量：约 183 行

## 1. 角色（承担什么）

管理端「调价」用例：只修改渠道模型价格档的**销售价**，不碰成本、可用性、能力配置或协议。支持单渠道（`RepriceAdminChannelModels`）与跨渠道统一视图（`RepriceAdminAllChannelModels`）两个入口，使用 `PriceVersion` 乐观并发，整批一个事务提交，任何一条不合法则一条都不改。

## 2. 业务逻辑（可验证的事实）

- ✅ 入参：`ChannelModelRepriceRequest{ModelID, PriceVersion, PriceTiers[{ID, PriceVersion, Prices map[string]*int64}]}`（13-23）。`RepriceAdminChannelModels`：`RequireAdmin` → 校验系统渠道存在 → 规范化请求 → 取该渠道全部（含禁用）模型 → `applyChannelModelReprice`（26-42）。
- ✅ 跨渠道入口：`RequireAdmin` → 规范化 → 按 ID 取模型 → 取其所属渠道，仅保留 `SystemChannelsByIDs` 命中的**系统渠道**模型（非系统渠道的请求会被过滤，最终因数量不足报错）→ 同一 `applyChannelModelReprice`（46-81）。
- ✅ 请求边界（83-96）：模型数 **1..100**，超出报「单次请选择 1 到 100 个渠道模型」；`ModelID` 去空白后非空、不可重复、`PriceVersion >= 1`，否则 400「渠道模型 ID 或价格版本无效，且模型不能重复」。
- ✅ 模型版本校验：提交的 `PriceVersion` 必须等于当前模型 `PriceVersion`，否则 400「模型价格已变化，请刷新后重新调价；本次未修改任何价格」（106-108）。
- ✅ 档位版本校验：`PriceTiers` 中的 `ID` 非空且不可重复；遍历**启用的**档位，每个都必须出现在提交里且 `PriceVersion` 相等，否则 400「规格价格已变化或提交不完整，请刷新后重新调价」（109-130）；最后要求 `active != 0 && active == len(tiers)`，即「必须提交全部启用档、不得夹带禁用/无效档」，否则 400「模型 … 的规格提交不完整或包含无效规格；本次未修改任何价格」（131-133）。
- ✅ 价格字段白名单（152-177）：档位必须 `ID != ""`、`PriceConfigured == true` 且 `CostPricing.Configured == true`，否则 400「请先保存完整的规格成本价和销售价配置」；先重新校验成本价（`validateCreditCostPricing`）；`prices` 的键必须恰好等于当前计费方式允许的集合：
  - `token`：`{"outputTokenPriceMicrocredits"}`，非视频再加 `input/cached/cacheWrite` 三个（4 个）；视频 token 只允许 `output`；
  - 其它（`fixed_request`/`per_second`）：仅 `{"unitPriceMicrocredits"}`；
  - 键集合数量必须完全匹配（多/少都 400「必须提交当前计费方式的全部销售价，且不能包含其他字段」）；值非空、`>=0`、`<= 9_007_199_254_740_991`（2^53−1，JSON 安全整数上限），否则「销售价缺失或超出有效范围」；写入后再次 `validateChannelModelTierPricing` 校验（178-182）。
- ✅ 只改售价：不写成本、不写启用状态、不写能力；每个模型处理完调用 `applyChannelModelPriceTierSummary` 按默认档回填模型标量售价（134-135）。
- ✅ 原子性：所选模型必须全部命中（`len(updates) != len(selected)` → 400「所选模型已删除或不属于系统渠道，请刷新后重试」）；更新前按 `ID` 升序排序以固定加锁顺序（140-141）；`repo.UpdateChannelModelSalePrices` 在单事务内逐条按 `price_version + updated_at` 乐观条件更新，失败返回 `ErrPriceConflict` → 映射 400「模型价格已被其他操作修改，请刷新后重试；本次未修改任何价格」（142-147）。仓储实现：只写售价列 + `price_version=old+1`，任一 `RowsAffected != 1` 整事务回滚（`repository/channel_model_pricing.go:13-58`）。
- ✅ 成功后 `invalidateRouteCatalog()`，返回更新模型数（148-149）。
- ❓ **没有写管理员审计**：本文件（以及 `SaveAdminChannelModel`）没有任何 audit 调用；PR13 §1.1 要求「所有管理写经 audit 记账」。绿地必须补 `audit.Recorder`，记录调价前后值（不能只记模型 ID）。
- ❓ 限价 2^53−1 与「价格单位微积分」的换算：`PriceCurrency` 为 `USD|CNY` 时价格是「百万分之一货币单位」，换算由 billing/分组负责；调价入口不校验币种，需在绿地确认。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧 handler 的财务/渠道模型调价路由（经 `Runtime`）；跨渠道视图。
- 下游：`repo.ChannelModels / ChannelModelsByIDs / SystemChannelsByIDs / UpdateChannelModelSalePrices`（runtimeStore 封装并映射 `ErrPriceConflict`）、`PricingValidationPort.ValidateCreditCostPricing`、`validateChannelModelTierPricing` / `applyChannelModelPriceTierSummary`（`runtime_tiers.go`）、`invalidateRouteCatalog`（路由目录失效）。
- 02 边：`channeladmin → billing`（成本价校验）；调价影响 `logicalmodel` 报价/路由所用的渠道模型价格——旧仓通过进程内 `InvalidateRouteCatalog` 通知，绿地应走 DB/缓存版本号或事件。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：跨渠道入口把「系统渠道过滤」与「请求数量核对」分两处做（74-80、137-139），语义绕；绿地 store 查询直接带 `scope='system'` 过滤，减少中间态。
- 病灶：缺审计（见上）是明确合规缺口；另外 `RepriceAdminChannelModels` 校验渠道存在但最终以「所选模型已删除或不属于系统渠道」兜底，错误文案可能误导。
- 病灶：用 `map[string]*int64` 做请求体，nil 值/多余键靠手写校验；绿地可改为按计费方式区分的强类型 DTO（`FixedOrPerSecondPrices` / `TokenPrices`），减少非法组合。
- 病灶：`invalidateRouteCatalog` 是进程内回调，多实例下其他实例缓存不会失效——旧仓此点依赖缓存 TTL；绿地需共享失效（DB `price_version` 比较或 Redis 版本）。
- 可复用内核：只改售价不改成本；1..100 批限；模型 + 档位双版本乐观锁；全量启用档必填、禁带禁用档；字段白名单与 2^53−1；按 ID 排序固定锁序；整批全或无；冲突 400（可讨论改 409，旧码是 400）。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/channeladmin/pricingtier`（调价输入规范化/字段白名单纯函数）、`store/`（事务 + 版本条件更新）、`module.go`（Admin 用例 + 审计）、`surface/http`（管理路由与错误映射）。跨渠道调价若保留，用同一 store 方法 + `scope='system'` 条件。
- 必须保留：只改售价；模型/档位双版本校验；启用档全量提交；字段按计费方式白名单；2^53−1 上限；成本必须已配置；全或无事务；锁序排序；冲突可重试语义；调价后摘要回填。
- 必须改变：补审计；`invalidateRouteCatalog` 改为共享版本（或 DB 读时校验 `price_version`）；可选：冲突映射 409（旧码 400，需在 api/errors 里定）；去掉 `Runtime` 壳与 `s.repo` 直连。
- 最小测试点：1/100/101 个模型；重复模型 ID；旧 `priceVersion`；漏一个启用档/夹带禁用档；BillingMode 与 prices 键集合不匹配（含视频 token 只许 output）；负数/2^53 边界；并发两次调价一成一败；成本未配置拒绝；成功返回数=请求数；审计记录前后价格。

## 6. 证据

- `backend/internal/channeladmin/runtime_reprice.go:26-42` — 单渠道调价入口。
- `backend/internal/channeladmin/runtime_reprice.go:46-81` — 跨渠道调价与 system 过滤。
- `backend/internal/channeladmin/runtime_reprice.go:83-96` — 1..100 与请求去重/版本下限。
- `backend/internal/channeladmin/runtime_reprice.go:99-150` — 版本校验、启用档全量、摘要、锁序、提交、错误映射。
- `backend/internal/channeladmin/runtime_reprice.go:152-182` — 字段白名单、范围、成本校验。
- `backend/internal/repository/channel_model_pricing.go:13-58` — 乐观锁事务实现（相邻证据）。
- `backend/internal/repository/channelstore/runtime_store.go:36-39` — 错误哨兵映射（相邻证据）。
