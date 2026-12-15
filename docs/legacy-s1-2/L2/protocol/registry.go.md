# `protocol/registry.go`

> 域：protocol · 角色：适配器注册/解析/列举表 · 迁移判断：保留并重写 · 代码量：约 134 行

## 1. 角色（承担什么）

`Registry` 是“协议 ID → Adapter”的显式查找表，提供注册、注销、按 ID/别名解析、按 surface/capability/可用性列举，以及 `IsCapability`。它属于端口实现层，但旧实现自带 `sync.RWMutex` 与可变写方法，并对外暴露为运行中可改的对象。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：注册要求 adapter 非 nil，`Metadata().ID` 与 `Version` 去空白后都非空，否则报错；ID 重复报 `protocol adapter %q is already registered`（`registry.go:25-42`）。
- ✅ 沿用：`NewRegistry(adapters...)` 逐个 `Register`，任一失败整体失败（`registry.go:15-23`）。
- ✅ 沿用：`Get(id)` 精确匹配（trim 后）；`Resolve(id)` 先精确、再遍历所有 adapter 的 `Metadata().LegacyAliases`（trim 后比较）（`registry.go:65-86`）。
- ✅ 沿用：`List(surface, capability, includeUnavailable)`：`includeUnavailable=false` 时过滤 `!Enabled || UnavailableReason != ""`；capability 非空按 `Categories` 过滤；surface 非空按 `Scopes` 过滤；结果按 `ID` 升序（`registry.go:88-107`）。
- ✅ 沿用：`IsCapability(id, capability)` = 能 Resolve 且 `Enabled && UnavailableReason=="" && Categories` 含该能力（`registry.go:109-116`）。
- ✅ 沿用：`RegisterManifest(data)` = `LoadManifest` → `Register`，即 manifest 走同一条注册路径（`registry.go:57-63`）。
- ✅ 沿用：`Unregister(id)` 从内存表删除并返回是否存在；注释写明持久化由调用方负责（`registry.go:44-55`）。
- ❓ 旧实现未校验别名冲突：两个 adapter 可以声明同一 alias，`Resolve` 在 map 上遍历，命中哪个不确定（Go map 迭代随机）——同一合法输入可能解析出不同协议（`registry.go:76-85`）。绿地 registry 已补“ID 遮蔽别名 / 重复别名 / alias==id”校验。
- ❓ 注册时只改了局部 `metadata.ID` 的 trim 副本用于建键，存入的仍是原 adapter；其 `Metadata().ID` 可能带空白，`List` 返回的元数据与键不一致（`registry.go:29-40, 92`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`plugincenter` 每次 reload 新建 `protocol.NewRegistry()` 并逐个 `Register`（`plugincenter/reload.go:43-119`）；`generation` 通过 `protocol.Registry` 做 `Resolve`/`Get`（`generation/protocol_runtime.go:34-53`、`generation/registry.go:31-37`）；`channeladmin` 用 `List` 产出目录、用 `Resolve` 做能力归一（`channeladmin/catalog_application_0.go:52`、`channeladmin/models.go:82`）；`generation.ValidateInterfaceWithRegistry` 校验接口是否启用且支持模式（`protocol_runtime.go:33-53`）。
- 下游：只 import `fmt`、`sort`、`strings`、`sync`。
- 跨域边：`plugincenter → protocol.Registry`（装配/刷新）；`channeladmin → protocol.Registry`（读目录）；`generation → protocol.Registry`（执行期解析）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 核心形状对（`id→Adapter` 显式表、Resolve 精确优先、List 过滤），PR13 §6.2 点名沿用。
- 病灶一：**可变性**。`Registry` 同时是“发布给所有消费者的只读快照”和“可被 `Register`/`Unregister` 改写的活表”；`Unregister` 虽无生产调用点，但 API 面仍允许任意持有者改全局状态。PR13 04 §1.3 要求“每个 Registry 实例经 module.New 构造并冻结后只读消费”，绿地应只保留构造期构建。
- 病灶二：**别名解析不确定**。map 遍历 + 无冲突校验，见上。
- 病灶三：`Get`/`Resolve`/`List` 每次取 `Metadata()` 是值拷贝；但 adapter 本身可能返回含切片/映射的元数据，调用方若改 `Categories`/`Scopes` 可能反向污染（`Metadata` 非深拷贝）。绿地 registry 存 `[]api.Adapter` 同样按值取，但只读契约 + 不返回内部切片可缓解。
- 可复用点：`List` 的排序（ID 升序）保证目录稳定；`includeUnavailable` 的可用性定义（`Enabled && UnavailableReason==""`）应原样保留。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/protocol/registry/`（`registry.go` 门面 + `internal/registry.go` 纯表）；`module.New` 只用 `api.Deps{Adapters,Manifests}` 构造一次。
- 保留：精确→别名解析顺序、六种过滤/排序语义、重复 ID 报错、`IsCapability` 语义。
- 改变：删除 `Register`/`Unregister`/`RegisterManifest` 公开写方法；构造期直接校验别名冲突（当前绿地 `registry/internal/registry.go:24-63` 已做：ID 遮蔽别名、重复别名、alias==id 均报 `ErrDuplicateAdapter`）；空 `surface`/`capability` 视为不过滤（绿地已如此，旧实现空 capability 不过滤、空 surface 不过滤）。
- 最小测试点：重复 ID 拒绝、重复别名拒绝、ID 遮蔽别名拒绝、精确优先于别名、`List` 的可用性与过滤、`IsCapability` 对不可用/缺能力返回 false。

## 6. 证据

- `backend/internal/protocol/registry.go:15-42` — 构造与注册校验。
- `backend/internal/protocol/registry.go:65-116` — Get/Resolve/List/IsCapability。
- `backend/internal/protocol/builtin.go:68-90` — 全局 `Builtins()` 持有的共享 Registry。
- `backend/internal/plugincenter/reload.go:43-119` — reload 新建并注册。
- `backend/internal/generation/protocol_runtime.go:33-53` — 宿主用 Registry 校验接口。
- 绿地对照：`D:\DevProjects\bashArt-greenfield\backend\capability\protocol\registry\internal\registry.go:24-63`（只读构造 + 别名冲突校验）。
