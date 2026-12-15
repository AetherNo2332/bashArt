# `presentation.go`

> 域：channeladmin · 角色：渠道仅排序更新 + 渠道模型排序值更新 + 排序值边界 · 迁移判断：保留并重写 · 代码量：约 81 行

## 1. 角色（承担什么）

渠道管理端的「展示层」轻量写：`UpdateSystemChannel` 的 `presentationOnly` 分支（只改系统渠道 `sort_order`，不触碰渠道其他字段/密钥/模型）、`UpdateAdminChannelModelSort`（单模型排序值 write），以及 `validateChannelSortOrder` 的 `0..999999` 边界。属于展示编排写用例。

## 2. 业务逻辑（可验证的事实）

- ✅ `ChannelInput.presentationOnly()`（14-16）：当且仅当 `SortOrder != nil`，且 `Name/BaseURL/APIKey/SecretKey/ConcurrencyLimit/UseGlobalConcurrency/Models/Headers/Enabled/ProxyURL/MediaTransport` 全为空/nil 时为 true。注意：`SortOrder == nil` 时为 false（走常规更新）。
- ✅ `updateChannelPresentation`（18-54）：再次校验 `sortOrder`（若传）；构造审计事件 `ActionChannelUpdate`，summary「更新系统渠道排序」，metadata `{presentationOnly: true, sortOrder?}`；单事务 `repo.UpdateSystemChannelPresentation(id, sortOrder, now)` + `audit.WithAudit`；提交后 `invalidateRouteCatalog()`；重新读 `AdminSystemChannel` + 全部模型 → `publicChannel(*channel, true, items)` → decorate 媒体传输 → 返回。**不更新 `UpdatedAt` 以外的字段、不解密/不改密钥**。
- ✅ `validateChannelSortOrder`（56-61）：`value < 0 || value > 999999` → 400「排序值必须是 0-999999 的整数，数值越小越靠前」。这是渠道/模型单条排序值边界；与全量排序（`runtime_order.go` 写 `sort_order=index`）并存。
- ✅ `UpdateAdminChannelModelSort(actor, channelID, modelID, req)`（63-81）：`RequireAdmin`；`SortOrder == nil` → 400「请填写排序值」；校验 0..999999；`AdminSystemChannel(channelID)` 确认渠道存在；`repo.UpdateChannelModelSort(channelID, modelID, value, now)`；成功后 `invalidateRouteCatalog()`；**无审计**。
- ✅ 仓储 `UpdateSystemChannelPresentation` 只写 `sort_order` 与 `updated_at`（`repository/channel_presentation.go`）；模型排序同理（`repository/finance_channel_models.go` 内）。
- ✅ 与全量排序的语义冲突：全量排序把 `sort_order` 重写为 0..N-1 下标，单条编辑允许任意 0..999999；两者可能相互覆盖排序意图，属旧仓并存的两种排序模型 ❓。

## 3. 连接（谁用它 / 它用什么）

- 上游：`channels.go:241-243`（`UpdateSystemChannel` 的 presentationOnly 分流）；旧 handler 的渠道模型排序路由（`finance_model_mutation_routes.go` 用 `ChannelModelSortRequest`）。
- 下游：`repository.UpdateSystemChannelPresentation`、`repository.UpdateChannelModelSort`、`AdminSystemChannel`、`ChannelModels`、`audit.WithAudit`、`correlation`、`invalidateRouteCatalog`、`publicChannel`。
- 02 边：排序/展示影响前台目录顺序（logicalmodel/workbench 读 `ModelsJSON` 顺序）；旧仓用进程内目录失效。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：`presentationOnly` 用「哪些字段为空」判定语义（14-16），新增 `ChannelInput` 字段若忘记加入判定列表，会把「只改排序」误判成常规更新（会解密-重加密并触发模型同步）；绿地应改为显式命令类型（`UpdateChannelSort` vs `UpdateChannel`），不要靠零值嗅探。
- 病灶：模型排序与渠道排序都没有审计（`UpdateAdminChannelModelSort` 无 audit；`updateChannelPresentation` 有审计）；PR13 §1.1 要求所有管理写记审计。
- 病灶：两套排序语义（0..999999 单条 vs 全量 index）并存；旧 handler 也同时暴露两种；绿地只保留一种（建议全量排序，`sort_order` 由服务端定）。
- 可复用内核：仅排序更新不触碰密钥/模型（最小写）；排序值边界；成功后失效目录；审计 metadata 标 `presentationOnly`（可作为显式命令的可观测字段）。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/channeladmin/module.go`（显式 `UpdateChannelSort` / `UpdateChannelModelSort` 用例 + 审计）、`store/`（只写 `sort_order` 列）、`surface/http`（请求 DTO 只含排序字段）。若保留全量排序则单条排序不对外（内部使用）。
- 必须保留：仅排序不改其它字段；`0..999999` 边界（若单条保留）；渠道不存在/模型不属于渠道的错误；审计。
- 必须改变：显式命令替代零值嗅探；补审计；统一排序语义；去 `Service`/`Runtime` 双路径。
- 最小测试点：只传 `sortOrder` 时密钥与模型不变、只写排序列、写审计；传 `sortOrder` + 其它字段走常规更新；999999/1000000 边界；渠道不存在 404/400；模型不属于渠道拒绝。

## 6. 证据

- `backend/internal/channeladmin/presentation.go:14-16` — `presentationOnly` 零值判定。
- `backend/internal/channeladmin/presentation.go:18-54` — 仅排序更新 + 审计 + 失效目录。
- `backend/internal/channeladmin/presentation.go:56-61` — 排序值 0..999999。
- `backend/internal/channeladmin/presentation.go:63-81` — 模型排序更新（无审计）。
- `backend/internal/channeladmin/channels.go:241-243` — 分流调用点。
- `backend/internal/repository/channel_presentation.go:11` — 仓储实现（相邻证据）。
