# `health/service.go`

> 域：channeladmin（health 子包） · 角色：模型健康查询服务（30s 进程内缓存）+ 跨渠道模型列表 + 模型启停 + 审计 · 迁移判断：保留并重写（部分改判：缓存去进程内） · 代码量：约 230 行

## 1. 角色（承担什么）

管理端「模型健康」与「全部渠道模型」读/写服务：`AdminAllChannelModels(actor)` 遍历全部系统渠道（含禁用）取模型原始 JSON 并合并 `channelName/channelEnabled`；`AdminChannelModelHealth(actor, channelID)` 基于最近 7 天调用日志（上限 5 万条）生成报告，带 **30 秒进程内缓存**，可按渠道过滤；`SetAdminChannelModelEnabled(actor, channelID, modelID, enabled)` 启停单模型（无法启用未配置能力/协议的模型），写审计并失效目录。依赖 `Store`（系统渠道/健康日志/模型状态/设置启用）、`ChannelAdminPort`、`AuditPort`。

## 2. 业务逻辑（可验证的事实）

- ✅ 常量（14-15）：`logLimit = 50_000`；`cacheTTL = 30 * time.Second`。
- ✅ 依赖与构造（17-76）：`Store`（`SystemChannels(bool)`、`AdminModelHealthLogs(from, to, channelIDs, limit)`、`ModelState(channelID, modelID)`、`SetChannelModelEnabled(channelID, modelID, enabled)`）；`ChannelAdminPort`（`AdminChannelModelsRaw`、`SyncChannelModelNames`、`InvalidateRouteCatalog`、`ChannelModelRaw`）；`AuditPort.AppendAdminAudit`；`New` → `ready()`：任一 nil/typed-nil → 503「模型健康服务未配置」。`authorize = channeladmin.RequireAdmin + ready`。
- ✅ `AdminAllChannelModels`（83-106）：`authorize` → `Store.SystemChannels(true)` → 每渠道 `Channels.AdminChannelModelsRaw(actor, channel.ID)`（内部 `RequireAdmin` + 能力规范化）→ `mergeChannelFields(item, channel)` 合并 `channelName`/`channelEnabled`；返回 `[]json.RawMessage`。合并用 `map[string]json.RawMessage` 只改键，不做 float64 中转（107-127）。
- ✅ `AdminChannelModelHealth`（128-147）：`authorize`；`cachedReport(time.Now().UTC())`；`channelID` trim 后为空返回整份报告；否则过滤 `Item.ChannelID == channelID` 并保留 `ComputedAt/Truncated`。
- ✅ `cachedReport`（148-170）：**进程内 `sync.Mutex` + 单指针缓存**；`s.cache != nil && now.Sub(s.cache.ComputedAt) < 30s` 直接返回同一指针；否则 `Store.SystemChannels(true)` 取 IDs → `AdminModelHealthLogs(now-7d, now, ids, 50000)` → `BuildReport(logs, now)` → `Truncated = len(logs) >= logLimit` → 存缓存返回。**注意：无缓存失效方法；启用/禁用模型后缓存的报告不立即失效**（旧缓存仍给旧数据最多 30s）；多实例各自缓存（最多 30s 不一致）。
- ✅ `SetAdminChannelModelEnabled`（171-214）：`authorize` → `Store.ModelState(channelID, trim(id))` → `Channels.ChannelModelRaw(channelID, item.ID)` 取原始投影 → **若当前状态已等于目标，直接返回 raw（幂等，无写入/审计）** → 若启用且 `Protocol == "" || Capability == ""` → 400「模型尚未配置能力与请求协议，请先编辑模型」→ `Store.SetChannelModelEnabled` → `InvalidateRouteCatalog` → `SyncChannelModelNames(channelID)` → 再 `InvalidateRouteCatalog`（注释：原 `syncLogicalModelsFromChannelModel` 只失效同一目录）→ 构造审计 metadata `{channelId, modelKey, enabled}`，action `channel_model.enable` / `channel_model.disable`，summary「启用/停用渠道模型 <modelKey>」，`AuditPort.AppendAdminAudit(actor, action, "channel_model", item.ID, summary, raw)` → 返回 `setEnabledField(rawItem, enabled)`（只改 `enabled` 字段的原始 JSON）。
- ✅ 失败边界：`Store.SetChannelModelEnabled` 成功但 `SyncChannelModelNames` 或 `Audit` 失败 → 返回 error 但状态已改（无事务/补偿）；缓存也未失效。❓ 绿地把这三步放同一事务或 outbox，并在提交后失效缓存。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧 handler 的管理端「全部模型/模型健康/启停模型」路由；`cmd/server/bootstrap/admin_bootstrap.go:136-140` 构造 `health.NewChannelAdminAdapter` 与 `health.New`。
- 下游：`Store`（旧 `adminstore`：`api_call_logs` 聚合、`channel_models.enabled` 读写）、`ChannelAdminPort`（→ `channeladmin.Service`）、`AuditPort`、`channeladmin.RequireAdmin`。
- 02 边：`channeladmin(calllog) → health`（读 `api_call_logs`）；`channeladmin → repository`（旧）；模型启停是渠道模型的管理写（应归 `channeladmin` 的 `Admin` 用例，旧仓放在 health 里越界）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：**模型启停是渠道模型管理写却住在 `health`**，并以 `channeladmin/health` 反向 import `channeladmin`（类型/`RequireAdmin`）→ 旧包的环形依赖；绿地把「启用/停用模型」归 `capability/channeladmin` 的 Admin 用例（PR13 §1.1 `Admin` 含模型 CRUD），health 只读报告。
- 病灶：**进程内缓存**（`sync.Mutex` + `*Report`）：多实例不一致、无失效、持锁期间查 DB 阻塞并发请求（`cachedReport` 在锁内做 IO，149-169）；绿地多实例状态不落进程内（或至少短 TTL + singleflight；缓存可由 Redis/共享读模型或直接聚合查询）。旧注释（47）承认「此缓存只有本 runtime 一个 owner」——旧架构成因。
- 病灶：启停写、目录失效、模型名同步、审计四步不在事务；第二步 `InvalidateRouteCatalog` 与第三步 `SyncChannelModelNames` 之间目录已被失效但名未同步，短暂不一致；审计失败后状态已变。
- 病灶：`AdminAllChannelModels` 逐渠道 N+1 调用 `AdminChannelModelsRaw`（每渠道一次 `AdminChannelModels` 查询 + 能力规范化），渠道多时慢；绿地用批量查询。
- 病灶：health 输出 raw JSON 并手工合并 `channelName/channelEnabled`；绿地用明确 DTO（含渠道名/启用/成本字段是否给管理员）。
- 可复用内核：启用前要求 `Protocol`/`Capability` 非空；状态未变幂等返回；启停写审计；`InvalidateRouteCatalog` + `SyncChannelModelNames` 后目录一致；健康报告 30s 级短时允许陈旧（不是关键数据）；`Truncated` 暴露采样截断；用 RawMessage 合并不经 float64（保大整数）。

## 5. 绿地重写落点（What if rewriting）

- 落点：**健康报告/全部模型列表不是 PR13 §1.1 W1 的 `channeladmin` 子包**；模型启停归 `capability/channeladmin`（`Admin` + `store` + `surface/http`）；健康聚合若 W2 实现，归独立读模型/观测域或 channeladmin 的只读 surface + `calllog` 查询；缓存不落进程内可变 map（若保留则用 Redis 短 TTL 或每次查询）。
- 必须保留：启用前能力/协议非空；幂等；审计；`InvalidateRouteCatalog` 与模型名同步；健康指标口径（见 `report.go`）；5 万条上限与 `Truncated`；管理员鉴权。
- 必须改变：启停迁回 channeladmin 管理写；缓存多实例一致/失效；事务化写 + 审计；批量查询替代 N+1；DTO 显式（含成本仅管理员）。
- 最小测试点：启停模型能力/协议缺失拒绝；状态不变幂等不写审计；启用后目录失效一次；审计失败失败语义；30s 缓存与失效；多实例读一致；列表合并大整数精度。

## 6. 证据

- `backend/internal/channeladmin/health/service.go:14-76` — 常量、端口与构造校验。
- `backend/internal/channeladmin/health/service.go:83-127` — 全渠道模型列表与 raw 合并。
- `backend/internal/channeladmin/health/service.go:128-170` — 健康查询与进程内缓存/5 万上限/Truncated。
- `backend/internal/channeladmin/health/service.go:171-214` — 启停、目录失效、模型名同步、审计、返回投影。
- `backend/internal/channeladmin/health/channel_admin.go:50-90` — 适配器与含成本投影。
- `backend/cmd/server/bootstrap/admin_bootstrap.go:136-140` — 装配点。
