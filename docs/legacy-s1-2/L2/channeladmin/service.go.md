# `service.go`

> 域：channeladmin · 角色：Service/Deps 基础定义 + 管理员校验 + 分页/货币/能力小工具 · 迁移判断：收敛合并 · 代码量：约 106 行

## 1. 角色（承担什么）

旧包的「基础层」：`Deps` 13 个函数字段（跨域能力依赖袋）、`Service{repo *repository.Repository, deps Deps}`、`New(repo, deps)`、包级 `RequireAdmin`、`normalizeAdminPage`、`channelModelNames`、`firstNonEmpty`、`normalizeCapability`、`normalizePriceCurrency`、`invalidateRouteCatalog`、`protocolRegistry` 兜底。它定义了整个旧域的构造与公共规则。

## 2. 业务逻辑（可验证的事实）

- ✅ `Deps`（18-32）13 个函数字段：`EncryptSecret`、`DecryptSecret`、`InvalidateRouteCatalog`、`DecodeCapability`、`NormalizeCapabilityForModel`、`ProtocolRegistry`、`NormalizePriceTiers`、`ApplyPriceTierSummary`、`ValidateTierCapabilities`、`ApplyReferenceVideoBilling`、`RuntimePolicy`、`StorageUsage`、`SanitizeTaskNote`。注释说明：这些是「组合根迁移期仍由 app 拥有的跨域能力」，渠道域从不 import app。
- ✅ `Service`（34-37）直接持有 `*repository.Repository`（跨表写入 `model_channels`/`channel_models`/`channel_model_price_tiers`/`system_settings`/`admin_audit_events` 等）与 `deps`。`New(repo, deps)` 不做任何非空校验，返回 `*Service`（39-41）。
- ✅ `RequireAdmin(user)`（43-51）：`user == nil` → `kernel.Unauthorized("请先登录")`（401）；`user.Role != model.UserRoleAdmin` → `kernel.Forbidden("需要管理员权限")`（403）；测试断言见 `platform_access_test.go:46-59`。
- ✅ `normalizeAdminPage(page, limit)`（53-61）：`page<=0 → 1`；`limit<=0 || limit>100 → 20`。被 `channels.go`、`audit.go`、`admin_pagination.go` 复用。
- ✅ `channelModelNames(channel)`（63-67）：`json.Unmarshal(channel.ModelsJSON, &[]string)`，**忽略错误**，再 `kernel.UniqueNonEmpty`。因此坏 JSON 被当作空模型列表，不报错。
- ✅ `firstNonEmpty(values...)`（69-76）：返回第一个 `TrimSpace != ""` 的原值（不 trim 返回值）；用于 `providerModelKey` 兜底 `modelKey`、`DisplayName` 兜底 `ModelKey`、`PriceCurrency` 兜底。
- ✅ `normalizeCapability`（78-80）：`strings.ToLower(strings.TrimSpace(value))`。
- ✅ `normalizePriceCurrency`（82-93）：去空白转大写，`""|"CREDITS" → "credits"`、`"USD" → "usd"`、`"CNY" → "cny"`，其它 400「计价货币只支持积分、USD 或 CNY」。`model.PriceCurrencyCredits="credits"`（`model/models_user_group.go:11`）。
- ✅ `invalidateRouteCatalog`（95-99）：`s != nil && s.deps.InvalidateRouteCatalog != nil` 才调用——**依赖缺失时静默跳过**（fail-open 于缓存失效）。
- ✅ `protocolRegistry`（101-106）：`deps.ProtocolRegistry != nil` 用它，否则回退 `protocol.Builtins()`——旧仓的全局内置注册表兜底；绿地要求 registry 由 module 持有并冻结，无全局默认。

## 3. 连接（谁用它 / 它用什么）

- 上游：整个 `channeladmin` 包（`channels.go`、`models.go`、`audit.go`、`runtime.go` 等）以及 `accounts`/`auditview`/`health`（用 `channeladmin.RequireAdmin`）。
- 下游：`repository.Repository`、`generation`、`kernel`、`model`、`platform`、`protocol`（`protocol.Builtins`）。
- 02 边：`channeladmin → identity/auth`（管理员角色判断，旧仓直接读 `model.User.Role`）；`channeladmin → generation`（能力类型与规范化）；`channeladmin → protocol`（注册表）；`channeladmin → platform`（RuntimePolicy、policy 类型）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：**13 个函数字段的依赖袋**（`Deps`）与「直接 `*repository.Repository`」并存：既不是干净的端口注入，也没有领域边界；任何跨域逻辑都通过「组合根塞函数」解决。绿地 `api.Deps` 限制 ≤4 函数字段，跨域只能 `→ 对方 api`；除 store 外不应持有 `*repository`。
- 病灶：`RequireAdmin` 放在 channeladmin（它属于身份/授权域）；`platform_access.go` 的 Host 也把它当平台治理；`accounts`/`auditview`/`health` 都 `channeladmin.RequireAdmin`——授权规则被渠道域「顺手拥有」，导致 `accounts`（用户管理）反向依赖 channeladmin。绿地管理员角色校验归 `identity`（`TargetAuthorizer` 或 admin gate）；`channeladmin` 的 Admin 用例要求 `actor` 为管理员由 `api`/surface 的鉴权中间件保证。
- 病灶：`New` 无校验 + `invalidateRouteCatalog` 静默跳过 + `protocol.Builtins()` 全局兜底 → 依赖缺失时行为悄然退化；绿地构造期 fail-closed。
- 病灶：`channelModelNames` 吞掉 JSON 错误；`firstNonEmpty` 返回未 trim 的原值（而调用方常已 trim，容易不一致）。
- 可复用内核：`RequireAdmin` 的 401/403 语义与文案；分页 `1..100 / 默认 20`；币种白名单；`normalizeCapability` 小写。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/channeladmin/module.go`（唯一 `New(api.Deps)` + 构造校验）、`channels`/`pricingtier` 各自 internal 的工具（分页/币种/空值兜底放各自用到的地方或 `api` 纯函数）；`RequireAdmin` 归 `capability/identity`（admin gate 或 `TargetAuthorizer`）。
- 必须保留：401/403 语义；分页边界（1 起、limit 默认 20、最大 100）；币种白名单；capability 小写归一。
- 必须改变：去 `Deps` 函数袋与 `repository.Repository` 直连；去 `protocol.Builtins()` 兜底；`channelModelNames` 解析失败要报错（坏数据不能当空）；目录失效不再静默跳过（应经版本号/事件，缺失依赖即构造失败）。
- 最小测试点：401/403；分页 0/1/100/101；币种 4 种输入；坏 `ModelsJSON` 报错而非空集；模块缺 deps 构造失败。

## 6. 证据

- `backend/internal/channeladmin/service.go:18-41` — 13 函数字段 `Deps` 与 `Service`/`New`。
- `backend/internal/channeladmin/service.go:43-61` — `RequireAdmin` 与分页边界。
- `backend/internal/channeladmin/service.go:63-93` — 模型名解析、首非空、能力/币种归一。
- `backend/internal/channeladmin/service.go:95-106` — 静默失效目录与 `protocol.Builtins` 兜底。
- `backend/internal/channeladmin/platform_access_test.go:46-59` — 401/403 断言。
- `backend/internal/model/models_user_group.go:11` — `PriceCurrencyCredits = "credits"`。
