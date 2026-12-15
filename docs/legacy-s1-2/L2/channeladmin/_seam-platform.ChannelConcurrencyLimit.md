# `_seam-platform.ChannelConcurrencyLimit`（旧门面 `platform.ChannelConcurrencyLimit`）

> 域：channeladmin（映射表点名的旧门面）· 角色：渠道并发上限的旧 `platform.Host` 读门面 · 迁移判断：保留语义、重写承载（归 `capability/channeladmin` 只读查询 + 执行侧并发槽） · 范围：不计入 40 个源文件 L2 清单

## 1. 角色（承担什么）

`platform.Host` 接口的第三个方法 `ChannelConcurrencyLimit(channelID string) (int, error)`：平台并发协调器在为一个渠道申请并发槽时，回调宿主读取**该渠道的并发上限覆盖值**。它没有独立实现文件，而是：
- 接口声明在 `backend/internal/platform/host.go:11-18`；
- 默认实现 `nopHost` 返回 `(0, nil)`（`platform/host.go:20-28`）；
- 真实实现是 `channeladmin.PlatformAccess.ChannelConcurrencyLimit`（`backend/internal/channeladmin/platform_access.go:56-67`）；
- 由组合根在 `platform.New(repo, coordinator, channeladmin.PlatformAccess{Store: repo})` 注入（`cmd/server/bootstrap/host_1.go:69`、`host_adapter_0.go:86`）。

PR13 `docs/design/gen2/domain-package-discipline-2026-12-14.md` 明确：`platform/host.go` 的 3 个方法（`RequireAdmin` / `AppendAudit` / `ChannelConcurrencyLimit`）横跨授权 / 审计 / 渠道并发，应分别拆到 `audit` / `authz` / `channeladmin`；`platform` 不应继续做治理壳。本文件只拆 `ChannelConcurrencyLimit` 这一条边。

## 2. 业务逻辑（可验证的事实）

- ✅ **接口与默认值**：`Host.ChannelConcurrencyLimit(channelID string) (int, error)`（`platform/host.go:17`）；`nopHost` 实现返回 `0, nil`（26-28），`platform.New` 在 host 为 nil 时使用 `nopHost{}`（39-42）——**默认是 fail-open 的「0 = 用全局」**。这是旧门面最大的风险点，绿地不得复制。
- ✅ **实现**（`platform_access.go:56-67`）：`Store` 为 nil/typed-nil → `ErrPlatformAccessUnavailable`（503「平台管理服务未配置」）；`Store.SystemChannel(channelID)` 出错原样返回；`channel == nil` → `ErrChannelNotFound`；否则返回 `channel.ConcurrencyLimit`。`SystemChannel` 的 SQL 条件为 `id=? AND scope='system' AND enabled=true`（`repository/repository_channels_settings.go:78-84`）——**只认启用中的系统渠道**；已禁用/不存在/非系统渠道都走错误路径。
- ✅ **取值语义**：`ConcurrencyLimit == 0` 表示「渠道未覆盖，使用全局并发」（`channels.go:406-408`：`useGlobalConcurrency=true` 写 0；`channels.go:409-415`：否则必须 `1..999`）。消费方只在 `channelLimit > 0` 时覆盖全局（`coordination.go:412-417`）。
- ✅ **消费链**（`platform/coordination.go:399-432` `AcquireChannelSlot`）：
  1. 读全局 `RuntimeConcurrencySetting().ChannelConcurrency`；读取失败 → `channelSlotError`「读取全局并发配置失败」；初值 = `defaultChannelConcurrencyLimit()`，即环境变量 `CANVAS_CHANNEL_CONCURRENCY`，缺省 **8**（`coordination.go:27,388-390`；`runtime_policy.go:211`）；
  2. `scope = strings.TrimSpace(channelID)` 非空时调用 `s.host.ChannelConcurrencyLimit(scope)`；出错 → `channelSlotError`「读取渠道并发配置失败：…」；
  3. `channelLimit > 0` 时校验边界：`MinChannelConcurrencyLimit=1`、`MaxChannelConcurrencyLimit=999`（`coordination.go:25-26`；`maxRuntimeConcurrency=999` 在 `runtime_policy.go:23`）；越界 → 错误「渠道并发配置超出 1-999 范围」；合法则 `limit = channelLimit`；
  4. `channelLimit == 0`（或返回 0 的默认）→ 用全局 `setting.ChannelConcurrency`；
  5. `channelID` 为空时 `scope = fallbackScope`；两者都空 → `channelSlotError`「渠道并发范围为空」；
  6. `Coordinator == nil` → `channelSlotError`「运行时协调器未初始化」；
  7. `Coordinator.AcquireWithWait(ctx, "channel:"+scope, limit, ttl)`（`coordination.go:271-…`，每 200ms 重试直到 ctx 或超时）；Redis 路径用按过期时间排序的 ZSET（`canvas:slots:channel:<id>`，acquire 脚本 `coordination.go:78-85`、`186-196`），本机无 Redis 用内存 map（`165-185`）；返回 `(release, limit, nil)`。
- ✅ **错误码**（`coordination.go:48-60` `ChannelSlotFailureDetails`）：`context.DeadlineExceeded` → `channel_concurrency_wait_timeout`；`context.Canceled` → `channel_concurrency_wait_cancelled`；其它（含读取渠道并发失败/范围为空/Redis 错误）→ `channel_concurrency_unavailable`。错误文案带 `channel <scope>，并发上限 <limit>`。
- ✅ **调用点**（共享同一渠道槽，防止同步代理与后台任务合计超过供应商上限）：
  - 同步系统代理：`handler/auth.go:338-347`，`runtime.AcquireChannelSlot(ctx, channel.ID, "", 36*time.Minute)`，失败映射上文的错误码并写调用日志、返回 503；注释明确「同步代理与后台任务必须共享渠道槽位」；
  - 生成传输层：`provider/transport/client.go:133-141`，`AcquireChannelSlot(ctx, runtime.channelID, slotID, runtime.requestTimeout+time.Minute)`，槽 ID 缺省 `custom:<host>`，结果写入执行元数据 `ConcurrencyLimit`；请求结束释放（`runtime.release`）；
  - 任务 worker / generation limiter：`task/application/generation_ports.go:188-216`，`GenerationChannelLimiter.AcquireChannelSlot` 的 TTL = `transport.HTTPTimeout + 1m`（有 ctx deadline 时取 `remaining + 1m`），`slotID` 缺省 `"custom"`；`generation/deps.go:33`、`generation/execution_context.go:40` 是依赖侧端口；
  - 单测：`platform_access_test.go:253-290` 断言返回渠道值、存储错误透传、缺失返回 `ErrChannelNotFound`（含空 ID）、未配置 503；`cmd/server/bootstrap/legacy_concurrency_settings_test.go:47-59` 验证渠道上限覆盖全局。

## 3. 连接（谁用它 / 它用什么）

- 出边（提供方）：`channeladmin.PlatformAccess` → `repository.SystemChannel` → `model_channels.concurrency_limit`（`scope='system' AND enabled=true`，`deleted_at IS NULL` 由 GORM 软删默认过滤）。
- 入边（消费方）：`platform.Service.AcquireChannelSlot` ← `handler/auth.go`（同步代理）、`provider/transport/client.go`（生成传输）、`task/application/generation_ports.go`（worker limiter）。
- 装配：`cmd/server/bootstrap/host_1.go:69`、`host_adapter_0.go:86` 把 `channeladmin.PlatformAccess{Store: repo}` 注入 `platform.New`。
- 02 连接图应记的边：
  - `capability/channeladmin (Directory/store) → capability/generation|worker`：按 `channelID` 读 `concurrency_limit`（只读，0=全局）；
  - `platform` 的并发槽/租约设施（Redis ZSET / TTL / 错误码）归执行侧（`generation` 或新的 worker/policy 能力），不再有 `platform.Host`；
  - `identity/audit` 的 `RequireAdmin`/`AppendAudit` 边从 `PlatformAccess` 拆出，不在本文件范围。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：**三职责门面**——`PlatformAccess` 同时是管理员校验、审计写入、渠道并发读取；`platform.Host` 是横跨授权/审计/渠道的依赖袋。绿地按 discipline 文档拆成 `identity` / `audit` / `channeladmin` 三条窄边。
- 病灶：**fail-open 默认**——`nopHost.ChannelConcurrencyLimit` 返回 `0,nil`（= 全局），`platform.New(nil,nil,nil)` 也可构造；渠道上限配置缺失时悄悄走全局，可能超过供应商上限。绿地应把「读不到上限」显式建模：要么 `0` 是明确「无覆盖」且只来自已加载的渠道配置，要么返回错误，不允许 nil 宿主。
- 病灶：**`enabled=true` 过滤语义**——`SystemChannel` 只查启用的系统渠道（`repository_channels_settings.go:78-84`）。渠道被禁用后，持旧 `channelID` 的在途任务/请求在 `AcquireChannelSlot` 会得到 `ErrChannelNotFound` → `channel_concurrency_unavailable`，可能一直失败而非回退全局；是否期望需确认 ❓（这是并发门面与渠道禁用状态耦合的点）。
- 病灶：`AcquireChannelSlot` 的 TTL 由调用方按 `requestTimeout+1m`（传输层）或 `36m`（同步代理）传入；槽的过期靠 Redis ZSET 时间戳清理，进程崩溃可自愈；但 `Coordinator.AcquireWithWait` 的 200ms 自旋与 `CoordinationTimeout=2s` 在高并发下对 Redis 有压力（可复用但需评估）。
- 病灶：全局默认 `8` 来自环境变量 `CANVAS_CHANNEL_CONCURRENCY`；`RuntimeConcurrencySetting` 可被管理员改（`platform/runtime_policy.go`）；渠道覆盖值来自 DB。两处上限来源 + 环境默认 = 三层优先级，绿地在 `policysettings`/assembly 里要写清优先级。
- 可复用内核：**渠道级并发上限覆盖全局（0=不覆盖）**；1..999 的有效范围；同步代理与后台任务共享同一 `channel:<id>` 槽；按过期时间 ZSET 防崩溃永久占槽；超时/取消/不可用三类错误码；等待超时而不是无限阻塞。
- 旧仓做对的：`ConcurrencyLimit` 是每渠道独立上限而非全局一刀切；worker 本地信号量 `MaxSlots=platform.MaxChannelConcurrencyLimit`（999）（`cmd/server/bootstrap/task_worker.go:118`），真正的供应商限制由渠道槽承担；`CLAUDE.md` 无（不引用）；测试覆盖了上限覆盖与错误。

## 5. 绿地重写落点（What if rewriting）

- **接管形态**（PR13 §1.1）：`capability/channeladmin/api` 的 `Directory` 已有 `Channel(ctx, id)` 返回含 `ConcurrencyLimit` 的 `Channel`；无需单独门面方法，读取方从 `Directory.Channel(id).ConcurrencyLimit` 取（0=全局）。执行侧并发槽由 `capability/generation`（或新的 worker/policy 能力）持有：Redis 租约/信号量（多实例）+ TTL（旧 `channel:<id>` 命名可保留，前缀由实现定）；`api.Deps` 注入只读 `Directory` 或窄的 `ConcurrencyLimitReader` 端口，**只读、无可变状态、不 import `platform`/`repository`**。
- **必须保留**：0=用全局、1..999 覆盖且越界拒绝；默认全局 8（迁到 `policysettings` 或 assembly 配置）；渠道上限优先于全局；同步入口与任务 worker 共享同一渠道槽；槽 TTL 与崩溃自愈；超时/取消/不可用错误码；等待有界（ctx）。
- **必须改变**：不再有 `platform.Host`/`PlatformAccess`；无 `nopHost` fail-open；不把 `RequireAdmin`/`AppendAudit` 留在并发读取结构上；禁 `os.Getenv` 于 capability（默认值由 assembly/config 注入）；已禁用渠道的语义要明确（建议：读上限与启用状态解耦——并发上限查询不过滤 `enabled`，由调度前校验决定是否可执行，避免在途任务被禁用渠道卡死 ❓ 需产品确认）。
- **最小验收/测试**：`concurrency_limit` 0 → 用全局；1/999 覆盖生效；1000 拒绝；渠道不存在/已禁用的行为（按新口径）；两个模块实例共享 Redis 槽总数不超限；租约过期自动释放；等待超时返回 `channel_concurrency_wait_timeout`；同步代理与 worker 并发合计 ≤ 渠道上限；`Directory.Channel` 不返回密钥。

## 6. 证据

- `backend/internal/platform/host.go:11-18` — `Host` 接口含 `ChannelConcurrencyLimit`。
- `backend/internal/platform/host.go:20-28` — `nopHost` 返回 `0,nil`（fail-open 默认）。
- `backend/internal/channeladmin/platform_access.go:56-67` — 真实实现（Store/SystemChannel/ConcurrencyLimit）。
- `backend/internal/channeladmin/channels.go:406-415` — `0=全局`、`1..999` 写入边界。
- `backend/internal/repository/repository_channels_settings.go:78-84` — `SystemChannel` 只查启用系统渠道。
- `backend/internal/platform/coordination.go:24-28,388-397` — 边界与默认 8（`CANVAS_CHANNEL_CONCURRENCY`）。
- `backend/internal/platform/coordination.go:399-432` — `AcquireChannelSlot` 读取渠道上限与校验/回退。
- `backend/internal/platform/coordination.go:48-60` — 错误码映射。
- `backend/internal/platform/runtime_policy.go:23,211` — `maxRuntimeConcurrency=999`、默认策略。
- `backend/internal/handler/auth.go:338-347` — 同步代理共享渠道槽（36m）。
- `backend/internal/provider/transport/client.go:133-141` — 生成传输获取渠道槽。
- `backend/internal/task/application/generation_ports.go:188-216` — worker/generation limiter 端口与 TTL。
- `backend/cmd/server/bootstrap/host_1.go:69`、`host_adapter_0.go:86` — 组合根注入 `PlatformAccess`。
- `backend/internal/channeladmin/platform_access_test.go:253-290` — 渠道并发读取的断言（含缺失/空 ID/未配置）。
- `PR13 docs/design/gen2/domain-package-discipline-2026-12-14.md` — `platform` 三分：`Host` 3 方法拆到 `audit`/`authz`/`channeladmin`。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.1 — `Admin` 接管 `ConcurrencyLimit` 读写。
