# `runtime_protocol_batch.go`

> 域：channeladmin · 角色：批量切换渠道模型协议（含能力重规范化、价格档适配校验） · 迁移判断：保留并重写 · 代码量：约 150 行

## 1. 角色（承担什么）

管理端「批量切换协议」用例：同一系统渠道内（单渠道入口）或跨系统渠道（全渠道入口）把若干渠道模型的 `Protocol` 改为目标协议，并按新协议重新规范化能力配置、校验价格档仍适用。整批原子，任何模型不适用则整批拒绝并提示需单独编辑。

## 2. 业务逻辑（可验证的事实）

- ✅ 批限：模型 ID 去空白去重后 **1..100** 个，否则 400「单次请选择 1 到 100 个渠道模型」（67-77）；跨渠道入口先对 ID 排序（`channelModelProtocolSortedKeys`）再取模型（79-86）。
- ✅ 单渠道入口：`RequireAdmin` → 取系统渠道（`AdminSystemChannel`；`ErrChannelNotFound` → 400「系统渠道不存在或已删除」）→ 取该渠道全部模型 → 以 `{channel.ID: channel}` 调用 `applyChannelModelsProtocol`（16-36）。
- ✅ 跨渠道入口：`RequireAdmin` → 取所选模型 → 取其 `ChannelID` 集合 → `SystemChannelsByIDs` 仅系统渠道 → 映射 channelID→channel → 同一应用函数（40-65）。
- ✅ 逐模型处理（90-128）：
  1. 只处理「被选中且所属渠道在允许集合中」的模型；所属渠道不在映射里的模型视为越权/无效，最后数量不符整批拒；
  2. 用 `NormalizeChannelModelContractWithRegistry(channel, {ModelKey, ProviderModelKey, Capability, Protocol: 目标协议})` 校验：目标协议必须启用、能力与协议匹配、若协议鉴权用 SecretKey 则渠道必须配置双密钥；失败 400「模型 <name>：<err>；本次未修改任何模型」；
  3. 对 `text|image|video`：解码现有 `CapabilityConfigJSON`（失败提示先单独编辑），用新协议重新 `normalizeModelCapabilityConfigForModel`（能力枚举可能随协议收窄），失败 400「模型 <name> 的能力配置不适用于新协议：…；请单独编辑该模型」；编码后若字符串变化则 `CapabilityVersion++`；
  4. 用新协议校验价格档（`validateChannelModelTierCapabilities`，图片/视频档位规格必须仍在能力范围内）；失败 400「模型 <name> 的价格档不适用于新协议：…；请单独编辑该模型」；
  5. 设置 `item.Protocol = protocol` 加入更新集；**保留原能力配置与价格档（仅重规范化）**，不改价格。
- ✅ 原子与并发：`len(updates) != len(selected)` → 400「所选渠道模型中存在已删除或不属于系统渠道的记录，请刷新后重试」；按 `ID` 升序排序后一次 `repo.UpdateChannelModelProtocols`（事务内按 `updated_at` 乐观锁更新 `protocol`、`capability_config_json`、`capability_version`；任一失败回滚并返回 `ErrPriceConflict` → 400「模型配置已被其他操作修改，请刷新后重试；本次未修改任何模型」）（129-138；仓储实现 `repository/channel_model_pricing.go:60-81`）。
- ✅ 成功后 `invalidateRouteCatalog()`；然后**按渠道分组写审计** `channel_model.batch_protocol`，元数据 `{channelId, protocol, modelKeys}`（139-148）。
- ❓ **审计在提交之后写**（145-147）：审计失败会返回 error，但协议与能力配置已经落库，调用方看到失败、状态已变；无补偿/无事务。绿地应把审计纳入同一事务（`audit.Recorder` 同 DB）或改成明确的 outbox/补偿。
- ❓ 对 `audio` capability：能力配置不重规范化（仅 text/image/video 分支），但价格档校验仍会跑（audio 走 `validateChannelModelTierCapabilities` 的 `capability != image/video → nil`）；需确认音频模型的协议切换是否要重算能力。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧 handler 的渠道模型批量操作路由（经 `Runtime`）；跨渠道模型管理视图。
- 下游：`repo.ChannelModelsByIDs / SystemChannelsByIDs / UpdateChannelModelProtocols`、`NormalizeChannelModelContractWithRegistry`（`models.go`）、`normalizeModelCapabilityConfigForModel`（`runtime_capability.go`）、`validateChannelModelTierCapabilities`（`runtime_tiers.go`）、`appendAdminAudit`（`runtime_helpers.go`）、`invalidateRouteCatalog`。
- 02 边：`channeladmin → protocol`（协议注册表能力/Categories/Auth）、`channeladmin → generation`（能力规范化）；审计写 `admin_audit_events`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：审计后置且不在事务内（见上）；「批次中有任一模型不适用 → 整批拒绝」的 UX 与「必须逐条单独编辑」提示是旧业务选择，绿地若要支持「部分成功」需另行设计，不能静默改。
- 病灶：协议切换会改写 `CapabilityConfigJSON`（可能是管理员手工调过的参数），并用字符串相等作为版本条件；能力规范化依赖 `generation` 内部函数，测试需要构造完整 registry/provider。绿地应把「协议是否兼容」做成纯函数（给定 capability config + target protocol → normalized config / error）。
- 病灶：同一批里既有「能力不适用」又有「价格档不适用」两类错误，文案直接拼 `err.Error()`；绿地应用稳定错误码（如 `channel_model_protocol_incompatible`）。
- 可复用内核：1..100 批限；跨渠道按所属渠道校验双密钥；能力按新协议重新规范化并仅变化时升 `CapabilityVersion`；价格档仍适用才允许切协议；整批全或无 + ID 排序 + `updated_at` 乐观锁；按渠道分组审计元数据。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/channeladmin/channels` 或 `pricingtier`（协议-能力-价档兼容性纯校验）、`module.go`（Admin 用例 + 审计同事务）、`store/`（乐观锁批量更新）。契约校验的 `protocol` 适配信息通过 `api.Deps` 的窄接口获取，不直接 import provider/generation 内部。
- 必须保留：批限 100、去重；目标协议必须启用且能力匹配、SecretKey 双密钥；能力重规范化并递增版本；价档在新协议下仍合法；整批原子；按 ID 排序；冲突错误；审计按渠道分组。
- 必须改变：审计与写同事务；错误码化；不复制 `Runtime` 壳；能力规范化可测。
- 最小测试点：0/101 个 ID；跨渠道混入非系统渠道模型；目标协议停用/不存在；能力不匹配；需 SecretKey 的协议但渠道缺 SecretKey；能力重规范化后变化才升版本；价档不适用拒绝；两个并发切换一成一败；审计内容。

## 6. 证据

- `backend/internal/channeladmin/runtime_protocol_batch.go:16-65` — 单渠道/跨渠道入口与系统渠道过滤。
- `backend/internal/channeladmin/runtime_protocol_batch.go:67-86` — 批限与排序。
- `backend/internal/channeladmin/runtime_protocol_batch.go:90-128` — 逐模型契约/能力/价档校验与协议改写。
- `backend/internal/channeladmin/runtime_protocol_batch.go:129-148` — 原子写入、错误映射、后置审计。
- `backend/internal/repository/channel_model_pricing.go:60-81` — 协议批量更新的乐观锁事务（相邻证据）。
