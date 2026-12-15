# `auditview/adapter.go`

> 域：channeladmin（auditview 子包） · 角色：审计/管理查询端口适配器（纯转发 + JSON marshal） · 迁移判断：仅作反例（删除） · 代码量：约 50 行

## 1. 角色（承担什么）

把 `*channeladmin.Service` 适配成 `auditview.ChannelAdminPort` 与其它管理域的 append 审计端口：`AuditAdapter` 持有 `domain *channeladmin.Service`，实现 `AppendAdminAudit`、`AdminUserDetail`、`AdminUserLedger`、`AdminUserTasks`、`AdminUserAuditEvents` 五个方法；构造要求 domain 非 nil（503「管理审计服务未配置」）。注释（11-13）称「一个运行时必须只构造一个 adapter 并传给所有管理域，保证审计写入单一所有者」。

## 2. 业务逻辑（可验证的事实）

- ✅ `NewAuditAdapter(domain)`（18-23）：domain nil → 503「管理审计服务未配置」。
- ✅ `AppendAdminAudit(actor, action, target, id, summary, raw json.RawMessage)`（25-27）：直接转 `domain.AppendAdminAudit`（→ `NewAdminAuditEvent` 脱敏/截断 → `repo.AppendAdminAudit`）。
- ✅ `AdminUserDetail`（29-31）→ `marshalJSON(domain.AdminUserDetail(...))`（结果转 `json.RawMessage`）；`AdminUserLedger`（33-35）→ 直接返回 `*channeladmin.WalletSummary`；`AdminUserTasks`（37-39）、`AdminUserAuditEvents`（41-43）→ `marshalJSON(...)`。
- ✅ `marshalJSON[T]`（45-50）：err != nil 返回 nil,err；否则 `json.Marshal(value)`。
- ✅ 无业务判断（除 nil 校验）；纯粹类型适配/序列化。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/admin_bootstrap.go:105-108`：`audit, err := auditview.NewAuditAdapter(o.ChannelAdmin)`；然后传给 `modelaccess`/`appearance`/`plugin` 等（作为它们的 append 审计端口）与 `auditview.New(audit)`。
- 下游：`channeladmin.Service.AppendAdminAudit / AdminUserDetail / AdminUserLedger / AdminUserTasks / AdminUserAuditEvents`、`kernel`、`model`。
- 02 边：`auditview ⇄ channeladmin`（管理审计与用户详情查询）；另有 `appearance/modelaccess/... → auditview`（借它写审计）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：纯转发适配器存在的唯一理由是 `channeladmin.Service` 的方法签名（返回具体类型）与端口（返回 `json.RawMessage`）不匹配；绿地统一接口类型，不需要 adapter。
- 病灶：一个「审计适配器」还实现了 `AdminUserDetail/Ledger/Tasks/AuditEvents`（不是审计写入，是用户详情查询）——命名与职责不符；且 `AdminUserDetail/Tasks/AuditEvents` 返回 raw JSON 而非 `api` 类型。
- 病灶：注释要求「全运行时只构造一个 adapter 并传给所有管理域」，这是隐含的全局单例约定，靠人守；绿地无此约束（每个域注入自己的 `audit.Recorder` 端口即可）。
- 可复用内核：构造期非空校验；错误原样传播（不吞）；审计单一所有者理念（所有写经一个 `audit`）。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**。`capability/audit` 提供 `Recorder`；各管理域（identity/appearance/...）注入 `audit.Recorder`；用户详情等查询归 identity/billing/task/audit 各域管理端 surface（消费各自 `api`），不需要跨域 adapter。
- 必须保留：所有管理写经单一审计所有者；审计脱敏/截断（在 audit 实现内）；错误传播。
- 必须改变：去纯转发 adapter；查询返回强类型 api DTO；不在 channeladmin 起「审计适配器」。
- 最小测试点：审计写入失败传播；管理写都产生一条审计；无 raw JSON 出口。

## 6. 证据

- `backend/internal/channeladmin/auditview/adapter.go:11-27` — 适配器职责与构造校验。
- `backend/internal/channeladmin/auditview/adapter.go:29-50` — 五个转发方法。
- `backend/cmd/server/bootstrap/admin_bootstrap.go:105-140` — 装配点。
- `backend/internal/channeladmin/auditview/service.go:11-16` — `ChannelAdminPort` 定义。
