# `platform_access.go`

> 域：channeladmin · 角色：旧 `platform.Host` 门面实现（RequireAdmin / AppendAudit / ChannelConcurrencyLimit） · 迁移判断：保留并重写（拆归） · 代码量：约 68 行

## 1. 角色（承担什么）

`PlatformAccess` 是旧的「平台治理宿主要求」在本域的适配器：实现 `platform.Host` 的 `RequireAdmin`、`AppendAudit`（另有 `AppendAdminAuditRaw`、`NewAdminAuditRaw`），并实现**映射表点名的旧门面 `ChannelConcurrencyLimit`**——按 `channelID` 读系统渠道的 `concurrency_limit` 给平台并发槽使用。它同时被用来冒充 `appearance`/`group`/`plugin`/`storage` 等域的管理员校验与审计端口（`cmd/server/bootstrap` 多处 `channeladmin.PlatformAccess{Store: svc.repo}`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 端口 `PlatformStore`（13-16）：`AppendAdminAudit(*model.AdminAuditEvent) error`；`SystemChannel(string) (*model.ModelChannel, error)`。
- ✅ `ErrPlatformAccessUnavailable`（20）：503「平台管理服务未配置」；`AppendAudit` 与 `ChannelConcurrencyLimit` 在 `Store` 为 nil/typed-nil 时返回它（fail-closed）。
- ✅ `RequireAdmin(user)`（28-30）：直接委托包级 `channeladmin.RequireAdmin`（nil→401、非 admin→403）。
- ✅ `AppendAudit(actor, action, targetType, targetID, summary, metadata)`（32-41）：`NewAdminAuditEvent(actor, …)` 构造（actor nil→401；metadata JSON→`redact.BodyString("application/json", …)`；summary `redact.Text` 后截断 500 rune；trim action/target；`kernel.NewID()`；`time.Now()`，见 `audit.go:23-39`）→ 调 `Store.AppendAdminAudit`。测试断言：`platform_access_test.go:61-118`（摘要 501 rune 截成 500、metadata 保留、nil actor 不落库、编码失败/存储失败传播）。
- ✅ `NewAdminAuditRaw`/`AppendAdminAuditRaw`（43-54）：把 raw JSON metadata 透传（`AppendAudit` 的 metadata 参数为 `json.RawMessage` 时 `json.Marshal` 会按原始 JSON 编码，保持嵌套形状）。
- ✅ **`ChannelConcurrencyLimit(channelID)`（56-67）**：`Store` 空 → 503；`Store.SystemChannel(channelID)`（**只返回 `scope='system' AND enabled=true` 的渠道**，`repository_channels_settings.go:78-84`）→ 出错原样返回；`nil` → `ErrChannelNotFound`；否则返回 `channel.ConcurrencyLimit`。注意：值 `0` 是合法返回，语义 = 「渠道未覆盖，用全局并发」（消费方判断 `>0` 才覆盖）。
- ✅ 消费方：`platform.Service.AcquireChannelSlot`（`platform/coordination.go:399-432`）：先读全局 `RuntimeConcurrencySetting().ChannelConcurrency`（默认 `CANVAS_CHANNEL_CONCURRENCY`，缺省 **8**，`coordination.go:27,388-390`）；`scope != ""` 时调 `host.ChannelConcurrencyLimit(scope)`；`channelLimit > 0` 时校验 `1..999`（`maxRuntimeConcurrency=999`，`runtime_policy.go:23`、`coordination.go:25-26`）并覆盖全局；`channelLimit == 0` 或 `scope == ""` 用全局；超范围返回错误（文案「渠道并发配置超出 1-999 范围」）；然后 `Coordinator.AcquireWithWait(ctx, "channel:"+scope, limit, ttl)`（Redis ZSET 槽，本地 map 兜底）。
- ✅ 装点（组合根）：`cmd/server/bootstrap/host_1.go:69`、`host_adapter_0.go:86` 把 `channeladmin.PlatformAccess{Store: repo}` 作为 `platform.Host` 注入；`appearance_runtime.go:63,67`、`foundation_bootstrap.go:30`、`plugin_runtime.go:37`、`model_bootstrap.go:54`、`storage_runtime.go:29` 等大量域拿它当管理门禁/审计端口。
- ✅ 失败语义：`ChannelConcurrencyLimit` 不存在/已禁用渠道 → `ErrChannelNotFound` → `AcquireChannelSlot` 包装为 `channelSlotError`「读取渠道并发配置失败：…」；错误码由 `platform.ChannelSlotFailureDetails`（`coordination.go:48-60`）映射 `channel_concurrency_unavailable` / `wait_timeout` / `wait_cancelled`。

## 3. 连接（谁用它 / 它用什么）

- 上游：`platform.New(repo, coordinator, channeladmin.PlatformAccess{…})`（`platform/host.go:14-18` 的 `Host` 接口）；`appearance`、`modelaccess/groups`、`plugincenter`、`storage`、`audit` 等管理端口；测试 `platform_access_test.go`。
- 下游：`repository.Repository.SystemChannel / AppendAdminAudit`、`model.AdminAuditEvent`、`redact`、`platform`（作为 `Host` 实现）。`platform_access.go` 自身只 import `kernel`/`model`/`encoding/json`，不 import `platform`（鸭子类型实现）。
- 02 边（重要）：`platform → channeladmin`（平台并发协调读取渠道并发上限）；`identity/audit/... → platform.Host` 经 `channeladmin.PlatformAccess` 实现。绿地拆为：**渠道并发上限读取归 `capability/channeladmin/api`（Directory 或专用 `Concurrency` 读取）**；`RequireAdmin` 归 `identity`；`AppendAudit` 归 `audit`；`platform` 的调度/并发协调归新的 worker/policy 能力（或 generation 的并发槽实现）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：**一个结构承担三种职责**（管理员校验、审计写入、渠道并发读取），被几乎所有域当「万能 Host」用——PR13 `domain-package-discipline` 明确指出 `platform/host.go` 的 3 个方法横跨授权/审计/渠道并发，应拆到 `audit`/`authz`/`channeladmin`。绿地必须拆，不保留 `Host`。
- 病灶：`RequireAdmin` 只是转发 `channeladmin.RequireAdmin`，让用户管理/外观/插件等域反向依赖 channeladmin；`AppendAudit` 与 `audit.go` 的 `Service.AppendAdminAudit` 是两套入口（一套直接 `repo.AppendAdminAudit`，一套 `Service`），语义/脱敏需人工对齐。
- 病灶：`ChannelConcurrencyLimit` 只查 `SystemChannel`（启用），已禁用/不存在的渠道让 `AcquireChannelSlot` 直接报错而非回退全局（`coordination.go:408-411`）——如果任务持有一个已禁用渠道的 ID，可能一直失败；需确认这是期望语义 ❓（旧测试 `platform_access_test.go:253-290` 只测存在/缺失/失败/未配置）。
- 病灶：`nopHost`（`platform/host.go:20-28`）的 `ChannelConcurrencyLimit` 返回 `(0, nil)`（= 用全局）而 `RequireAdmin` 恒 nil、`AppendAudit` 恒 nil——**默认宿主 fail-open**；`platform.New` 在 host==nil 时用 `nopHost{}`（`host.go:39-42`）。绿地的依赖必须显式且失败关闭。
- 可复用内核：`ChannelConcurrencyLimit` 的只读语义（0=全局、1..999 覆盖、>0 才生效）；并发槽按 `channel:<scope>` 命名并在 Redis 用过期 ZSET 防崩溃永久占槽（`coordination.go:186-196`）；`ChannelSlotFailureDetails` 的错误码分类；`AcquireChannelSlot` 同时服务同步代理与后台任务（`handler/auth.go:338-339` 注释：共享槽位避免两条入口共同超过供应商上限）。
- 旧仓做对的：`ConcurrencyLimit` 是渠道级上限而非全局限额；后台 worker 的 `MaxSlots=platform.MaxChannelConcurrencyLimit`（`cmd/server/bootstrap/task_worker.go:118`）说明本地信号量是 999 上限、真正限制靠渠道槽。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/channeladmin/api` 的 `Directory`（PR13 §1.1 已定义只读查询）提供「按 ID 读渠道并发上限」或由 `store` 读 `channels(channel_id).concurrency_limit`；执行侧并发槽归 `capability/generation` 或新的 worker 能力（Redis 租约/信号量），通过 `api.Deps` 注入的窄端口读取；`RequireAdmin` 归 `capability/identity`（`TargetAuthorizer`/admin gate）；`AppendAudit` 归 `capability/audit` `Recorder`。
- 必须保留：`concurrency_limit` 语义（0 = 全局；有效覆盖 `1..999`）；平台默认全局 `CANVAS_CHANNEL_CONCURRENCY=8`（可作为配置默认值迁到 `policysettings`/assembly）；渠道越界配置需拒绝；槽位命名与 TTL 防泄漏；同步代理与后台任务共享同一渠道槽（如两者都保留）。
- 必须改变：不再有 `platform.Host`/`PlatformAccess` 万能门面；并发槽与渠道域解耦（channeladmin 只拥有「上限值」，调度/租约归执行侧）；`nopHost` 式 fail-open 禁止；`ChannelConcurrencyLimit` 的 `enabled` 过滤语义（只查启用渠道）需明确为 `ErrNotFound` 还是回退全局 ❓。
- 最小测试点：0/1/999/1000 边界；渠道不存在/已禁用的错误语义；不存在时是否回退全局；两个实例共享 Redis 槽不超限；租约过期自动释放；`ErrChannelNotFound` 映射到 `channel_concurrency_unavailable`。

## 6. 证据

- `backend/internal/channeladmin/platform_access.go:13-41` — `PlatformStore`、`RequireAdmin`、`AppendAudit`。
- `backend/internal/channeladmin/platform_access.go:43-67` — raw 审计与 `ChannelConcurrencyLimit` 实现。
- `backend/internal/channeladmin/audit.go:23-39` — 审计脱敏/截断规则。
- `backend/internal/platform/host.go:11-28` — `Host` 接口与 `nopHost`（并发读返回 0）。
- `backend/internal/platform/coordination.go:24-28,388-432` — 并发边界、全局默认 8、`AcquireChannelSlot` 取渠道上限与 1..999 校验。
- `backend/internal/platform/runtime_policy.go:23,211` — `maxRuntimeConcurrency=999`、默认策略。
- `backend/internal/platform/coordination.go:48-60` — 并发槽错误码映射。
- `backend/internal/handler/auth.go:338-346` — 同步代理使用渠道槽（共享）。
- `backend/internal/provider/transport/client.go:133-141` — 生成传输使用渠道槽。
- `backend/internal/task/application/generation_ports.go:188-216` — worker 渠道槽端口与超时。
- `backend/internal/channeladmin/platform_access_test.go:46-59,253-290` — 权限与并发读取断言。
- `backend/cmd/server/bootstrap/host_1.go:69` — `PlatformAccess` 装配为平台 Host。
