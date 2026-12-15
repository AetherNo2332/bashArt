# `registry.go`

> 域：provider · 角色：模型目录插件全局注册表 · 迁移判断：明确退役 · 代码量：约 67 行

## 1. 角色（承担什么）

`ModelCatalogPlugin` 的进程级全局注册中心：包级 `globalRegistry` 加 `sync.RWMutex`，提供 `Register`（按 providerID 覆盖或追加）、`GetProvider`（按 ID 查）、`MatchProvider`（按注册顺序首个匹配的 baseURL/headers）、`ListProviders`（元数据列表）。属于“全局可变状态/注册中心”层，只服务模型目录补全，与服务协议适配器无关。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`Register` 以 `GetProviderID()` 去重：同 ID 覆盖原位置，新 ID 追加（`registry.go:15-28`）。
- ✅ 沿用：`MatchProvider` 严格按注册顺序遍历，命中第一个即返回；注释明确“避免 map 遍历导致多个厂商规则命中时结果不稳定”（`:43-55`）→ **注册顺序决定匹配优先级**。
- ✅ 沿用：`GetProvider` 按精确 ID 查找；`ListProviders` 返回注册顺序的 `ProviderMetadata` 切片（`:30-41,57-67`）。
- ✅ 沿用（并发）：所有读写持 `RWMutex`，切片本身是可变共享态。

## 3. 连接（谁用它 / 它用什么）

- 上游：`channeladmin/runtime_catalog_plugin.go` 在启动期 `Register(bailian.NewDiscovery())`，并在发现模型时调用 `GetProvider`/`MatchProvider`/`ListProviders`；`provider/interface.go` 的 `ModelCatalogPlugin` 是元素类型。
- 下游：只 import `sync`；插件实现 `bailian/discovery.go`。
- 跨域边：`channeladmin → provider`（全局注册表）；绿地里模型目录属 `channeladmin/catalog`，不需要在 provider 或任何包放全局注册表。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例（直击 G4）：包级 `var globalRegistry = &Registry{}` + `Register` 写全局，是 G4 明确禁止的“包级可变态 + 后置注入/Register 钩子”。它让插件装配顺序成为隐式全局状态：谁先 `init` 谁生效、测试之间互相污染、多实例不可隔离，且 `Register` 在运行期仍可被调用（无 freeze）。
- 反例：`provider` 的命名让人误以为这里注册的是 text/image/video/audio 协议适配器；实际只注册“模型目录补全插件”，且只有 bailian 一个实现。旧仓另有一套 `protocol.Registry` 才是协议注册表，两套 Registry 同名不同物，认知成本高。
- 反例：`MatchProvider` 依赖注册顺序 + 插件内部 baseURL/headers 匹配规则，优先级是隐式的；`ListProviders` 直接返回可被调用方修改的 `ProviderMetadata` 值（值拷贝，尚可）但 registry 自身永不冻结。
- 可复用内核：去重语义（同 providerID 覆盖）与“按稳定顺序匹配”的确定性要求值得保留；绿地的 `protocol.Registry` 是实例化后冻结只读的显式枚举，正是对这类全局注册表的替代。

## 5. 绿地重写落点（What if rewriting）

- 落点：**明确退役**。不设 `capability/provider/registry.go`、不设包级 registry；模型目录补全（若保留）落 `capability/channeladmin/catalog`，由 `capability/protocol` 的实例化 `Registry`/manifest 显式枚举，经 `assembly/module.New` 构造后只读消费（PR13 §1.3）。
- 保留：同 ID 覆盖与确定性顺序匹配的语义（可由显式有序 manifest/切片表达）。
- 改变：删除全局可变 registry、`Register`/`GetProvider`/`MatchProvider`/`ListProviders` 包函数；不提供运行期注册；装配在 `assembly` 显式完成，多实例各自持有只读快照。
- 最小测试点：构造后不可变；同 ID 覆盖/不同 ID 顺序确定；装配两次互不影响（无全局污染）；`Match` 只对显式配置生效。

## 6. 证据

- `backend/internal/provider/registry.go:7-13` — `Registry` 结构与包级 `globalRegistry`。
- `backend/internal/provider/registry.go:15-28` — `Register` 写全局、同 ID 覆盖。
- `backend/internal/provider/registry.go:30-55` — `GetProvider` 与按序 `MatchProvider`。
- `backend/internal/provider/registry.go:57-67` — `ListProviders`。
- `backend/internal/provider/interface.go:5-18` — 注册的元素类型 `ModelCatalogPlugin`。
- `backend/internal/channeladmin/runtime_catalog_plugin.go:17-33` — 唯一装配/使用方。
- `backend/internal/provider/bailian/discovery.go:35` — 唯一插件实现。
