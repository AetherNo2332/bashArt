# `runtime_order.go`

> 域：channeladmin · 角色：渠道/渠道模型全量排序的读与乐观并发保存 · 迁移判断：保留并重写 · 代码量：约 63 行

## 1. 角色（承担什么）

管理端拖动排序：`AdminChannelOrder(channelID)` 读取排序列表（`channelID==""` 读系统渠道顺序；否则读该渠道的模型顺序）；`SaveAdminChannelOrder` 提交完整新顺序 + 客户端看到的旧顺序 `expectedIds`，仓储在事务内比对后写入 `sort_order = index`，拒绝过期快照。属于渠道/模型展示顺序的写用例。

## 2. 业务逻辑（可验证的事实）

- ✅ 读取（20-46）：`RequireAdmin`；`channelID==""` → `SystemChannels(true)`（含禁用）返回 `{id, name, enabled}`；否则先 `AdminSystemChannel(channelID)` 确认存在，再取 `ChannelModels(channelID, true)` 返回 `{id, firstNonEmpty(displayName, modelKey), enabled}`。
- ✅ 保存（48-62）：`RequireAdmin`；`ids == nil` 或 `expectedIds == nil` 或 `len(ids) > 10000` → 400「请重新加载完整排序列表」；调用 `repo.SaveChannelOrder(channelID, ids, expectedIds)`：`ErrOrderChanged` → HTTP **409**（保留 err 文案）；成功后 `invalidateRouteCatalog()`。
- ✅ 仓储语义（`repository/channel_order.go:14-61`，旧 `channelstore` 把它映射为 `channeladmin.ErrOrderChanged`，`runtime_store.go:233-235`）：事务内按 `sort_order asc, created_at asc, id asc` 取当前 ID 列表，`slices.Equal(current, expected)` 且 `len(ids)==len(current)`，否则 `ErrChannelOrderChanged`；`ids` 必须是 `current` 的排列（任一未知/重复都会导致 `allowed` 未清空或数量不符 → 冲突）；通过后按新顺序逐条写 `sort_order = 下标`；`channelID != ""` 时先锁渠道行（`lockSystemChannelForModelMutation`）、事务末尾 `refreshChannelModelNames`；PostgreSQL 路径先 `FOR UPDATE` 按 id 锁再重读顺序防「读到旧快照」。
- ✅ 后果：排序变化会改变渠道 `ModelsJSON` 中的模型顺序（模型名刷新）与模型 `sort_order`（等于列表下标，从 0 开始）；旧值 `0..999999` 的语义是「散列排序值」，最终被全量排序归一为下标。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧 handler 的排序路由（`ChannelOrderRequest{IDs, ExpectedIDs}`）。
- 下游：`repo.SystemChannels / AdminSystemChannel / ChannelModels / SaveChannelOrder`；`invalidateRouteCatalog`。
- 02 边：排序影响 `logicalmodel`/前台目录的展示顺序，旧仓以进程内 `InvalidateRouteCatalog` 通知；绿地需共享失效或 DB 版本。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：用「先全量读、再全量提交」做乐观并发，`expectedIds` 由客户端回传；在渠道极多（>10000）时不支持，且把顺序语义（`sort_order=index`）与 `0..999999` 单条编辑排序语义混用（`presentation.go:56-61` 允许 0..999999，单条改值可能与全量排序冲突）。
- 病灶：`SaveChannelOrder` 成功后只失效目录，无审计（排序变更未记 `admin_audit_events`）；绿地的 Admin 写要求审计。
- 可复用内核：完整旧快照比对（不是逐条 CAS）+ 全量重排；冲突 409；`channelID==""` 与模型排序共用同一存储接口；PG 先 `FOR UPDATE` 再读的顺序一致性处理；成功后刷新 `ModelsJSON` 名称顺序。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/channeladmin/module.go`（Admin 排序用例 + 审计）、`store/`（事务比对旧快照、写 `sort_order=index`、刷新模型名）、`surface/http`（409 映射）。若保留单条 `sortOrder` 编辑，需定义与全量排序统一的排序键模型（建议只留一种）。
- 必须保留：`expectedIds` 全量比对；冲突 409；`>10000` 拒绝；`channelID` 空/非空的两种目标；成功后失效目录；`ids` 长度必须等于当前列表。
- 必须改变：补审计（旧/新顺序摘要或 hash）；统一排序语义；去掉 `Runtime`/JSON 桥。
- 最小测试点：过期 `expectedIds` → 409 且不写；重复/缺 ID → 409；`nil` 切片 → 400；10001 → 400；并发两管理员只有一个成功；排序后 `ModelsJSON` 顺序刷新。

## 6. 证据

- `backend/internal/channeladmin/runtime_order.go:20-46` — 排序列表读取。
- `backend/internal/channeladmin/runtime_order.go:48-62` — 保存入参、409 映射、失效目录。
- `backend/internal/repository/channel_order.go:14-61` — 旧快照比对、排列校验、写 `sort_order=index`、PG 锁序。
- `backend/internal/repository/channelstore/runtime_store.go:36-39` — 错误哨兵映射（相邻证据）。
