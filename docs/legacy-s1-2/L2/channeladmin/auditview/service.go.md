# `auditview/service.go`

> 域：channeladmin（auditview 子包） · 角色：管理审计查看服务（鉴权 + 转发端口） · 迁移判断：仅作反例（收敛入 audit/管理后台） · 代码量：约 62 行

## 1. 角色（承担什么）

`auditview.Service` 包裹 `ChannelAdminPort`：`AdminUserDetail`、`AdminUserLedger`、`AdminUserTasks`、`AdminUserAuditEvents` 四个管理端查看方法，每个方法先 `authorize(actor)`（`channeladmin.RequireAdmin` + 端口就绪）再转发给端口。端口 `ChannelAdminPort`（11-16）定义四个方法（两个返回 `json.RawMessage`）。纯鉴权薄壳 + 转发。

## 2. 业务逻辑（可验证的事实）

- ✅ `ChannelAdminPort`（11-16）：`AdminUserDetail(*model.User, string) (json.RawMessage, error)`；`AdminUserLedger(*model.User, string, string, int, int) (*channeladmin.WalletSummary, error)`；`AdminUserTasks(*model.User, string, int, int) (json.RawMessage, error)`；`AdminUserAuditEvents(*model.User, string, int, int) (json.RawMessage, error)`。
- ✅ `New(port)`（19）：只保存端口并 `ready()`；`ready()`（20-32）：`s == nil || s.port == nil` → 503「管理审计服务未配置」；用 `reflect` 判 typed-nil。
- ✅ `authorize(actor)`（33-38）：`channeladmin.RequireAdmin(actor)`（401/403）→ `ready()`。
- ✅ 四个方法（39-62）：授权后直接转发 `s.port.AdminUserDetail / AdminUserLedger / AdminUserTasks / AdminUserAuditEvents`；无任何业务规则。
- ✅ 合计：本服务只是「管理员门禁 + 转发」；真正的查询在 `channeladmin.Service`（`audit.go:45-139`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧 handler 的管理端「用户详情/账本/任务/审计」路由；`cmd/server/bootstrap/admin_bootstrap.go` 构造。
- 下游：`channeladmin.RequireAdmin`、`ChannelAdminPort` 实现（`auditview.AuditAdapter` → `channeladmin.Service`）。
- 02 边：管理端审计查看；与 channeladmin 强耦合。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：鉴权已在 `channeladmin.Service` 的每个方法里做了一遍（`audit.go:45-139` 全部 `RequireAdmin`），`auditview.Service` 又做一遍——**双重授权**；任一层漏掉都会改变语义，且冗余。
- 病灶：四个方法都只转发且其中两个返回 raw JSON；`reflect` typed-nil 检查是构造期不严格的补丁。
- 病灶：这个「审计查看」服务实际还查用户详情/账本/任务，命名 mislead；业务归属应是各域的管理读面。
- 可复用内核（若保留管理审计查看）：管理员门禁 + 依赖就绪；查询端口由上层定义（依赖倒置）；错误原样传播。绿地把门禁放 surface（中间件/统一 admin gate），service 只做查询组合。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**。管理审计查看归 `capability/audit` 的管理查询 `api`/surface；用户详情/账本/任务分别归 identity/billing/task；管理后台聚合在 `modules/admin` 或 cmd surface 组合。鉴权统一由 `identity` 的 admin gate / `TargetAuthorizer` 在 surface 完成一次。
- 必须保留：管理员才能查看；无权限 401/403；依赖缺失构造失败；查询结果类型明确。
- 必须改变：去双重鉴权、去 raw JSON、去纯转发壳；不在 channeladmin 里提供用户/账本/任务查询。
- 最小测试点：非管理员 403 / 未登录 401；缺端口 503；查询结果字段完整。

## 6. 证据

- `backend/internal/channeladmin/auditview/service.go:11-16` — 端口定义。
- `backend/internal/channeladmin/auditview/service.go:19-38` — 构造校验与授权。
- `backend/internal/channeladmin/auditview/service.go:39-62` — 四个转发方法。
- `backend/internal/channeladmin/audit.go:45-139` — 真实查询实现（且已各自 RequireAdmin）。
- `backend/internal/channeladmin/auditview/adapter.go:25-50` — 端口实现（另一方向）。
