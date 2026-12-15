# `runtime_router.go`

> 域：logicalmodel · 角色：路由目录缓存、候选筛选与加权限定选路 · 迁移判断：保留并重写 · 代码量：约 307 行

## 1. 角色（承担什么）
真实选路主流程 + 路由目录缓存：把启用模型/revision/线路/系统渠道载入内存快照（带 30s TTL、5 分钟最大陈旧、2 秒失败冷却、分布式版本）；按 `access` 可见性、能力匹配、启用/权重、健康阻断与价格档筛出候选，只保留最高 `priority` 池；执行加权抽取并返回 `RoutedModel`；提供管理端路由诊断。是“priority + weighted + 分组权限”的落点。

## 2. 业务逻辑（可验证的事实）
- ✅ 缓存/失效（`runtime_router.go:15-49,51-141,143-189`）：
  - 进程内快照 `{LoadedAt, CatalogVersion, Models, Ordered}`；命中条件：`now-LoadedAt < 30s` 且版本等于当前版本；
  - `invalidateRouteCatalog`：清空本地快照、本地版本 +1、清重试时间/错误；coordinator 存在时 2s 超时 `BumpRouteCatalogVersion`（失败仅日志）；清 version read cache；
  - 版本读取：coordinator 禁用 → 本地版本；启用 → `VersionCachePort.Get(ctx, "route-catalog-version", loader)`，loader 调 `coordinator.RouteCatalogVersion`（失败记日志返回 err）；读取错误 → 回退本地版本；
  - 刷新：单飞互斥；失败记录错误并设 2 秒冷却；冷却期内若仍有同版本快照且未超过 5 分钟 → 继续用旧快照，否则返回错误；首次加载失败明确报错。
- ✅ 载入（`runtime_router.go:191-321`）：`LogicalModels(false)`（不含禁用）→ `LogicalModelGraphs(items,false)` → 启用系统渠道集合；单模型若 revision 缺失、能力 spec 解码失败、默认值解码失败 → 记录日志并**从目录跳过**；线路仅保留：渠道模型存在且 enabled、所属系统渠道 enabled、价格策略合格（unified+token 需协议支持；channel 需 `HasActivePriceTier`）、能力 spec 可解；`ProductSpec` 合并启用线路预设；`Defaults` 解码归一。
- ✅ 解析（`runtime_router.go:323-385`）：
  1. 取快照，按 id 查模型；不存在 → “所选模型不可用”；
  2. `ResolveIntent`（默认合并 + 图片尺寸归一）；若声明图片参数则 `ResolveImageParameterValues`（必填校验）；
  3. `MatchCapability(ProductSpec, intent)` 失败 → `CapabilityMismatchError`；
  4. `eligibleLogicalRoutes(access, routes, intent, nil, channel)`；为空 → “当前模型暂时无法满足这组输入和参数”；
  5. `weightedRoute(eligible)`；channel 策略必须有 `PriceTierForIntent` 档位，否则“尚未配置所选规格的价格”；
  6. 返回快照的 revision/route/channel model/capability spec/defaults/intent/price tier。
- ✅ 候选筛选（`runtime_router.go:387-437`）：跳过 `!Enabled || Weight<=0 || tried[id] || blocked`；`access != nil` 时要求 `allowsChannel(ChannelID)`；`MatchCapability(routeSpec, intent)` 必须通过；`requirePriceTier` 时必须有匹配价格档；**只保留 `Priority == maxPriority`**（遇到更高 priority 清空之前候选）；保持输入顺序。
- ✅ 健康阻断（`runtime_router.go:439-507`）：键 `channel:<channelID>`、`channel-model:<channelModelID>`、`route:<routeID>`；本地 map 命中未过期 → blocked，过期删除；再问 coordinator（每键 200ms 超时）；**分布式读取错误只记日志并当作未阻断（fail-open）**。
- ✅ 诊断（`runtime_router.go:509-541`）：对全部线路（含未匹配/被阻断）输出状态与原因，池优先级取满足 enabled/weight>0/matched/!blocked 的最高 priority；按 priority 降序稳定排序。
- 缓存安全和并发：`routeCatalogMu` 读写锁、`routeCatalogRefreshMu` 单飞；`logicalRouteBlocked` 因会删过期项而用写锁（注释 `:445`）；refresh 失败有 2s 冷却防风暴（`runtime_cache_failure_test.go` 覆盖）。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_exports.go`（`ResolveLogicalModelRaw` 等）、`runtime_read_exports.go`、`runtime_state_wire.go`（`ResolveTaskLogicalModelStateRaw`）、`runtime_quote.go`（`quoteLogicalModel` → `resolveLogicalModel`）、`runtime_management.go`（仿真）、`runtime_attempts.go`（按快照重解析不经过这里）。
- 下游：`StorePort`（逻辑模型/图/渠道模型/系统渠道）、`CoordinatorPort`、`VersionCachePort`、`Access`（`allowsChannel`）、`generation`（能力解码）、`quote.go`/`catalog.go`（价格档/能力合并）。
- 跨域边：`routing` 需读 `channeladmin` 的渠道/模型启用与 `group` 的可见性；绿地把这些事实经窄端口 `api.Deps`（或 `channeladmin/api.Directory`）注入，缓存/版本/健康状态落 DB/Redis 端口。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：单飞刷新 + 冷却防风暴；“失败时可在 5 分钟内用同版本旧快照”的可用性取舍；**只取最高 priority 池**、加权只在同池；候选 `tried` 排除用于切线；分组不可见即候选淘汰；channel 策略必须有价格档；管理诊断包含被淘汰原因。
- 反面 1：进程内 `routeCatalog`、`routeCatalogVersion`、`routeHealthBlocked`、`modelAvailabilityCache` 都是不可多实例共享的状态；跨实例靠“版本号 + Redis health”绕行，且版本读取失败回退本地、health 读取失败 fail-open → 多实例下可能一台用旧目录、一台不阻断。PR13 核心口径要求此类状态落 DB/Redis；绿地应把版本/健康交给存储或缓存端口，进程内只做可失效的只读缓存。
- 反面 2：`logicalRouteBlocked` 每次请求对每条线路做最多 3 次 Redis 读（每键 200ms 超时），批量路由时放大延迟；绿地应批量读取或存储一次过滤。
- 反面 3：`runtime_router.go:280-311` 把渠道模型启用、价格档资格、能力 spec 解码都塞进目录缓存载入，缓存成为“半个通道目录”；渠道目录变更必须由 channeladmin 失效，否则陈旧。
- 反面 4：`loadRouteCatalog` 对单模型损坏静默跳过（日志），新任务会表现为“模型不可用”；对读路径合理，但应返回可观测诊断。
- 反面 5：错误文案与 `kernel.BadAuthRequest` 混用，没有 typed `ErrNoRoute`/`ErrModelUnavailable`（`errors.go` 里的 `ErrNoAvailableRoute` 并未使用）。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/routing/`：`routing.go` 门面（`Resolve/Candidates/Select` 等）+ `internal/` 纯筛选/加权/诊断；`catalog` 提供 revision/能力合同；`store` 提供带渠道启用/分组条件的候选查询（或经端口）；健康/目录版本端口由 `assembly` 注入。`api` 只暴露 `ResolvedRoute`/`RouteCandidate`。
- 要保留的语义：最高 priority 池内加权；分组可见性；能力匹配；channel 价格档要求；`tried` 排除；目录版本失效（多实例）；失败冷却；诊断原因。
- 必须改变的做法：不用进程内 map 作为权威版本/健康；`logicalmodel` 不直接扫描 `api_call_logs`、不直接决定渠道启用（由 channeladmin 提供）；不提供 raw JSON 导出；`Access` 闭包袋改为 typed `GroupGrant`。
- 最小测试点：多线路不同 priority/weight 的候选与抽取；分组禁选渠道；能力不匹配淘汰；channel 无价格档淘汰；`tried` 排除；目录版本变化触发重载；刷新失败冷却与旧快照可用窗口；多实例（两个模块共享 store）失效一致性。

## 6. 证据
- `backend/internal/logicalmodel/runtime_router.go:15-141` — 失效、快照 TTL/陈旧/冷却、单飞刷新。
- `backend/internal/logicalmodel/runtime_router.go:143-189` — 分布式版本读取与回退。
- `backend/internal/logicalmodel/runtime_router.go:191-321` — 目录载入与单模型隔离。
- `backend/internal/logicalmodel/runtime_router.go:323-437` — 解析主流程与候选池。
- `backend/internal/logicalmodel/runtime_router.go:439-541` — 健康阻断（fail-open）与诊断。
- `backend/internal/logicalmodel/runtime_cache_failure_test.go` — 刷新失败/失效场景测试。
