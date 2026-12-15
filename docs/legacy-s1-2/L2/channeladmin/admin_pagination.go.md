# `admin_pagination.go`

> 域：channeladmin · 角色：管理端分页边界导出薄壳 · 迁移判断：收敛合并 · 代码量：约 6 行

## 1. 角色（承担什么）

把 `service.go` 未导出的 `normalizeAdminPage` 包一层导出为 `NormalizeAdminPage(page, limit)`，供旧 handler 等外部复用同一分页边界。纯转发薄壳，属于纯类型/工具层。

## 2. 业务逻辑（可验证的事实）

- ✅ `NormalizeAdminPage(page, limit)` 直接返回 `normalizeAdminPage(page, limit)`（4-6）；规则在 `service.go:53-61`：`page <= 0 → 1`；`limit <= 0 || limit > 100 → 20`。
- 无其它规则、无错误返回。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧管理端 handler（列表分页参数归一）、其它管理域可能复用。
- 下游：`service.go` 的 `normalizeAdminPage`。
- 02 边：仅管理 API 的分页约定，不构成业务域连接。

## 4. 反思（旧实现的反面教材或可复用内核）

- 判断：删掉该文件，能力不消失——只是分页常量散到调用方。它是旧仓「导出内部小函数给外部」的典型薄壳（G1 导出面纪律要避免）；绿地不需要为分页单独导出函数，可放 `api` 常量或在各列表用例内部归一。
- 可复用内核：分页边界值本身（1 起、默认 20、最大 100）应作为统一约定保留（L1 已列）。

## 5. 绿地重写落点（What if rewriting）

- 落点：**收敛**到各域管理列表用例（或 `api` 的常量 `DefaultPageSize`/`MaxPageSize`）；不设单独的导出转发函数。
- 要保留的语义：`page<=0→1`、`limit<=0||>100→20`；最小测试点：0/负数/101/100 边界。
- 不建议在 `capability/channeladmin` 暴露此函数为公共 API（G1：`api` 禁导出函数）。

## 6. 证据

- `backend/internal/channeladmin/admin_pagination.go:4-6` — 导出转发。
- `backend/internal/channeladmin/service.go:53-61` — 实际边界规则。
- `backend/internal/channeladmin/audit.go:98,124,136` — 管理列表使用归一后的分页。
