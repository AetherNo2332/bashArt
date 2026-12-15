# `runtime.go`

> 域：channeladmin · 角色：Runtime 组合壳（嵌入 Service、后置改写 legacy deps、方法遮蔽） · 迁移判断：仅作反例 · 代码量：约 80 行

## 1. 角色（承担什么）

旧包在 `Service` 之上再包一层 `Runtime`：嵌入 `*Service` 并把 `Legacy` 指向同一实例，持有 `repo *runtimeStore` 与 `ports RuntimeDependencies`。`NewRuntime(legacy, deps)` 校验 legacy/deps 后，**把 9 个函数回调写进 `legacy.deps`**（能力规范化、价档规范化/摘要/校验、参考视频计费、协议注册表、目录失效、能力解码），从而让 `Service` 的旧方法在运行时改走新端口。这是「同一个域两套实现共用一个 Service、构造后改写依赖」的桥接核心。

## 2. 业务逻辑（可验证的事实）

- ✅ `Runtime` 结构（10-15）：`*Service` 嵌入；`Legacy *Service`（注释：与构造时传入的是同一实例）；`repo *runtimeStore`；`ports RuntimeDependencies`。
- ✅ `NewRuntime`（17-42）：`legacy == nil || legacy.repo == nil` → `ErrRuntimeUnavailable`；legacy 的 `EncryptSecret/DecryptSecret/RuntimePolicy/StorageUsage/SanitizeTaskNote` 任一 nil → `ErrRuntimeUnavailable`；`ScreenSpec/Pricing/Store/Registry/Routes/ModelTests/Catalog` 任一为 nil（含 typed nil）→ `ErrRuntimeUnavailable`；`deps.Registry.ProtocolRegistry() == nil` → `ErrRuntimeUnavailable`。
- ✅ 后置注入（33-40）：`legacy.deps.ProtocolRegistry = deps.Registry.ProtocolRegistry`；`InvalidateRouteCatalog = deps.Routes.InvalidateRouteCatalog`；`DecodeCapability = DecodeModelCapabilityConfig`；`NormalizeCapabilityForModel = runtime.normalizeModelCapabilityConfigForModel`；`NormalizePriceTiers = runtime.normalizeChannelModelPriceTiers`；`ApplyPriceTierSummary = runtime.applyChannelModelPriceTierSummary`；`ValidateTierCapabilities = runtime.validateChannelModelTierCapabilities`；`ApplyReferenceVideoBilling = applyChannelModelReferenceVideoBilling`（9 个赋值，含前面 ProtocolRegistry/Invalidate/Decode）。
- ✅ 方法遮蔽（44-80）：`protocolRegistry()` 从 `ports.Registry` 取（nil 判断）；`invalidateRouteCatalog()` 走 `ports.Routes`；`RequireAdmin(actor)` 在基类校验后再要求 `s.repo != nil && s.Legacy != nil`，否则 `ErrRuntimeUnavailable`；`AdminSystemChannelPage(actor, query)` 委托 `Legacy.AdminSystemChannelPage(actor, keyword, status, page, limit)`；`normalizeChannelModelContract` 用 `s.protocolRegistry()` 调 `NormalizeChannelModelContractWithRegistry`（nil registry → `ErrRuntimeUnavailable`）；`adminSystemChannel(id)` 委托 `Legacy.AdminSystemChannel`。
- ✅ 效果：同一个 `Service` 实例既可能被当作 legacy（直接 `channeladmin.New(repo, deps)`）用，也可能被 `Runtime` 包装后启用新能力（价档/能力/协议批量/调价/排序/目录/测模）；**是否走新逻辑取决于是否经过 `NewRuntime`**。测试/装配若只构造 `Service`，行为会退化（`deps.NormalizePriceTiers == nil` → 保存模型报 500）。
- ✅ 组合根装配：`cmd/server/bootstrap/channel_runtime.go:11-20` 先 `legacy := channeladmin.New(repo, legacyDeps)` 再 `channeladmin.NewRuntime(legacy, RuntimeDependencies{...})`。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/channel_runtime.go`；所有 `Runtime.*` 方法（runtime_tiers / runtime_reprice / runtime_protocol_batch / runtime_order / runtime_catalog* / runtime_model_probe / runtime_projection / runtime_exports）。
- 下游：`Service`（旧用例）、`runtimeStore`、`RuntimeDependencies`（`runtime_ports.go`）。
- 02 边：`channeladmin` 内部两种形态（Service vs Runtime）；对外仍是同一包。绿地 `module.New` 一次性构造，无此二态。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：**构造后改写 `legacy.deps`**（33-40）是典型的隐藏全局顺序/数据竞争源：若 `Service` 已被并发使用后再 `NewRuntime`，deps 字段读写无同步；测试中同一 `Service` 在不同用例被不同 Runtime 包装会互相覆盖。绿地 `module.New(api.Deps)` 只构造一次、只读不可变。
- 病灶：`Runtime` 嵌入 `*Service` 并保留 `Legacy` 同指针，方法集由 Go 的遮蔽规则决定（`RequireAdmin`、`protocolRegistry`、`invalidateRouteCatalog`、`adminSystemChannel` 被遮蔽，其它旧方法走 `Service` 的 `s.deps`）——阅读时必须知道「哪些方法被 Runtime 覆盖」，极难推理；绿地不存在这种两层同名。
- 病灶：`RequireAdmin` 被遮蔽成「基类校验 + runtime 非空检查」，而 `platform_access.go`/`accounts/ports.go` 用的是包级 `RequireAdmin`，权限语义可出现差异（`Runtime.RequireAdmin` 与原版不同错误面）。
- 病灶：`NewRuntime` 逐个检查 legacy 5 个 deps 与 7 个端口，说明依赖无法在编译期保证；绿地用接口构造参数 + 构造函数校验。
- 可复用内核：分层装配的动机（legacy 用例与运行时新增能力共用数据）可以理解；绿地以「同一 `module` 内的私有 helper / 子包门面」达到同样效果，而不是两套方法。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**。`capability/channeladmin/module.go` 一次性 `New(api.Deps)` 构造所有子包（channels / pricingtier / calllog / store / surface）；`api.Deps` 只含真正 IO 端口；纯规则不再经 legacy deps 回调。若迁移期需要旧接口兼容，由 `api` 的少量方法显式转发，不在域内保留第二实现。
- 必须保留：构造期校验依赖（缺失即返回错误，不 panic、不 fail-open）。
- 必须改变：无 `Runtime`/`Legacy` 双态；无构造后写 deps；无方法遮蔽。
- 最小测试点：`module.New` 缺依赖返回错误；所有 Admin 方法走同一依赖注入；并发测试（race）下无共享可变态写入。

## 6. 证据

- `backend/internal/channeladmin/runtime.go:10-15` — Runtime 结构（嵌入 + Legacy 同实例）。
- `backend/internal/channeladmin/runtime.go:17-42` — 构造校验与 9 个 deps 后置注入。
- `backend/internal/channeladmin/runtime.go:44-80` — 方法遮蔽与方法集差异。
- `backend/cmd/server/bootstrap/channel_runtime.go:11-20` — 组合根两段式构造。
- `backend/internal/channeladmin/service.go:18-41` — 旧 Deps 函数字段与 `New`。
