# L1 · logicalmodel（`capability/logicalmodel`）

> 映射：旧 `backend/internal/logicalmodel`（39 文件）+ `backend/internal/access/modelaccess`（9 文件），共 48 文件 / 7,886 行（`_inventory/source-files.tsv` 非空行口径）｜ 基线：`pr10@1b8377ae5` 快照 ｜ 圣经：PR13 `docs/distilled/02-task-generation-models.md`、`docs/greenfield/04-slice2-w1bc-spec.md §1.2`、`docs/greenfield/05-gen2-impact-and-legacy-distillation.md` ｜ 绿地落点：`capability/logicalmodel`（spike 按 §1.2：`catalog/routing/group/attempts/store/surface/http` + `api`）

## 0. 结论卡

- **它是什么**：逻辑模型（前台模型）的**目录与卖法**——不可变能力 `Revision`、系统渠道线路的覆盖度校验、用户分组可见性与倍率/币种、`pricePolicy`（channel/unified）价格投影、priority + weighted 选路、`RouteAttempt` 派发记录与防重、审批 `PinnedRoute` 一致性。`modelaccess` 是它的分组可见性/定价策略来源（另混入了账号→principal 映射）。
- **它不是什么**：不是 HTTP handler，不是渠道/价格档的 owner（`channeladmin`），不是金额/订单/预留的 owner（`billing`），不是供应商调用或任务控制面（`task`/`provider`）。这是 `doc.go:1-6` 自己写的非目标，也是绿地必须守住的边界。
- **最重要的 5 条不变量**：
  1. **发布不可变 revision + 旧任务锁 RevisionID**：每次保存必新建 revision，版本号由 DB 原子 `revision_sequence + 1` 分配；任务/尝试/账单锁定创建时 `LogicalModelRevisionID`，目录改版/归档不影响历史（`repository/logical_models.go:435-468`；`model/models_logical_model.go:35-39`）。
  2. **分组可见性 + 倍率/币种**：分组倍率 `(0, 1_000_000]` BPS（=0.0001..100×）；综合倍率 `[1, 1<<40]`，逐步向上取整；`default` 不可删；缺组默认回退**只**对 default 补种，其他失败关闭；管理员**只绕过可见性、不绕过价格**（`groups_validation.go:32-37`；`groups_read.go:193-275`；`policy.go:69-110`）。
  3. **线路选择**：只取 enabled 且 weight>0、未阻断、分组可见、`MatchCapability` 通过、channel 策略有匹配价格档的线路；**先取最高 priority 池，再在池内按 weight 无偏抽取**（`runtime_router.go:387-437`；`runtime_weighted_route.go:8-40`）。
  4. **RouteAttempt 防重派发**：`RouteRun` 仅用户主动重试递增（`repository/finance.go:244`，仅 failed/cancelled 可重试）；`DispatchState` 四态 `not_sent → submission_unknown → accepted | rejected_no_job`；`MarkDispatching` 是条件更新 `WHERE dispatch_state='not_sent'`（`repository/logical_models.go:253-263`）；恢复时无 ProviderRequestID 或 `Attempts>1 && ProviderRequestID==""` 必须 **显式不确定 `RouteDispatchUncertain`，绝不自动重发**（`runtime_attempts.go:67-99`；`task/application/provider_submission.go:28-29`）。
  5. **审批后不漂移**：`PinnedRoute` 绑定 revision/route/channel model/price tier，任一变化返回 409“刷新报价并重新批准；未提交任务”，且备用线路换价不得超过原授权上限（`runtime_pinned.go:57-131`；`repository/logical_models.go:312-326`）。
- **最危险的旧病**：包声明“纯能力”，实际 25+ 个 `runtime_*` 文件把 Host 依赖袋（19 函数字段）、30 方法 StorePort、进程内路由/健康/可用性/分组缓存、账单建单/预留、任务密文与切线、审计、Raw JSON 状态线全部塞进来；**金额与计费公式在 `logicalmodel` 和 `billing` 各写一遍**；**分组缓存只在本实例失效**。
- **第一优先落地切片**：`catalog`（revision/覆盖度/价格投影）→ `routing`（最高池+加权+分组）→ `attempts`（四态/不确定/CAS）→ `group`（倍率/可见性/不可删 default）→ `store` + `surface/http`；报价金额、订单、evaluate/预留归 `billing.Quoter`/`OrderManager`。

## 1. 业务域与边界（Purpose & boundary）

**为谁解决什么问题**：给三类人用——(a) 管理员配置“前台可卖的模型、它的能力范围、走哪些系统渠道模型、谁看得见、打几折”；(b) 用户/画布/Agent 查目录、拿报价、选模型；(c) 任务执行器在提交前把 `(逻辑模型, revision, route, channel model, price tier)` 锁成快照，执行中不漂移。它把“目录事实”翻译成“可执行、可计费、可追溯的选路”。

**入口（旧）**：
- HTTP 管理端：逻辑模型 CRUD/归档/仿真、用户分组 CRUD（经旧 `service`/Host → `runtime_exports.go` Raw 出口 / `modelaccess` GroupService）。
- 用户读路径：`ModelCatalogForUserRaw` / `PublicLogicalModelsForUserRaw` / `Quote*`；`drama`、Agent 媒体、画布经旧 raw/state 端口读。
- 任务路径：`task/application` 在 `Preflight`/worker 中调用 `ResolveTaskLogicalModel*`、`BeginTaskRouteAttempt`、`MarkRouteAttemptDispatching`、`NextRouteAttemptAfterFailure`、`FinishTaskRouteAttempt`、`PrepareLogicalTaskRetryRaw`、`ApplyRoutedProviderSelectionRaw`。
- 管理仿真：`SimulateLogicalModelRouteRaw`。

**包内子域分工（旧文件的真实分工，不是目录）**：
| 子域 | 旧文件（代表） | 绿地子包 |
|---|---|---|
| 能力合同/覆盖/匹配 | `coverage.go`、`catalog.go`、`image_parameter_projection.go` | `catalog/internal`、`routing/internal` |
| 目录/价格投影 | `catalog.go`、`runtime_catalog*.go`、`source.go`、`service.go` | `catalog` + `surface/http` |
| 选路/加权/健康/目录版本 | `runtime_router.go`、`runtime_weighted_route.go`、`types.go`(SimulateRoute) | `routing` |
| 派发记录/恢复/切线 | `runtime_attempts.go`、`runtime_dispatch_error.go` | `attempts` + `store` |
| 分组可见性/倍率/币种 | `modelaccess/groups_*.go`、`policy.go`、`account.go` | `group`（+ `identity`） |
| 管理写 bündle/审计 | `service.go`、`runtime_management.go` | `module.go` + `store` + `surface/http` |
| 旧运行时桥/状态线/Raw | `runtime.go`、`runtime_ports.go`、`runtime_bridge.go`、`runtime_exports.go`、`runtime_read_exports.go`、`runtime_billing_exports.go`、`runtime_state_wire.go`、`runtime_wire.go`、`state_codec.go`、`runtime_store.go`、`channel_capability_view.go`、`model_access.go`、`management_runtime.go`、`coordinator_adapter.go` | **不迁移**（反例） |

## 2. 业务对象、术语与不变量（Domain model）

### 2.1 对象与字段语义
- **LogicalModel**（`model/models_logical_model.go:13-42`）：`code`（部分唯一 `WHERE archived_at IS NULL`）；`name`（≤120 rune）；`capability`（text/image/video/audio）；`enabled`、`sort_order`；`revision_sequence`（DB 原子递增的已分配版本号）、`active_revision_id`；`source_channel_model_id`（来源投影）；`price_policy`=`channel|unified`；`billing_mode`=`fixed_request|per_second|token`；微积分价格五字段；`legacy_model_ids_json`（仅目录兼容映射）；`archived_at`（仅隐藏目录，不删历史）。
- **LogicalModelRevision**（`:44-53`）：`(logical_model_id, version)` 唯一；`capability_spec_json`、`default_options_json`、`created_by`、`created_at`；**不可变**。
- **LogicalModelRoute**（`:55-64`）：`(logical_model_revision_id, channel_model_id)` 唯一；`enabled`、`priority`（int，越高越先）、`weight`（仅同池内按权分流；启用线路必须 >0，负数禁止）。
- **RouteAttempt**（`:66-83`）：`(task_id, route_run, attempt_number)` 唯一；`status`（`selected/dispatching/succeeded/failed`）；`dispatch_state`（四态）；`provider_request_id`（≤160）；`failure_code/message`（message≤1000 rune）；`started_at/completed_at`。
- **PinnedRoute**（`runtime.go:141-151`）：`LogicalModelID/LogicalModelRevisionID/RouteID/ChannelModelID/PriceTierID`。
- **用户分组**（`model/models_user_group.go`；`groups_validation.go`）：`code` 正则 `^[a-z0-9][a-z0-9_-]{0,39}$`、创建后不可改；`name`≤80 rune、`description`≤500、`badge_label`≤16、`badge_style∈{none,vip,svip}`；`ratio_basis_points`∈`(0, 1_000_000]`；`points_per_usd/points_per_cny`∈`[0, 1_000_000×CreditScale]`；`all_channels`；`model_overrides_json` ≤500 项；`default` 不可删；用户 `user_group=""` 归 default。默认种子：ratio=10000（1×）、USD=7 积分、CNY=1 积分、all_channels=true（`groups_read.go:74-96`；`groups_read.go:13-20`）。

### 2.2 硬阈值与公式（必须保留）
| 规则 | 数值/公式 | 证据 |
|---|---|---|
| 逻辑模型 code | `^[a-z0-9][a-z0-9._-]{1,79}$`（2–80） | `service.go:16,97-99` |
| 名称 | 1–120 rune | `service.go:100-102` |
| 线路权重 | 启用 bundle+启用线路：weight>0；任何情况 weight≥0；线路不可重复、只能系统渠道模型、能力一致 | `service.go:287-355` |
| 分组倍率 | `(0, 1_000_000]` BPS（0.0001–100×） | `groups_validation.go:32-34`；`groups_read.go:15` |
| 综合倍率 | 分组 × 模型覆盖（>0），逐步 ceil(`(r*v+9999)/10000`)，clamp `[1, 1<<40]` | `policy.go:69-110` |
| 默认分组种子 | 1×，7 credits/USD，1 credit/CNY，全渠道 | `groups_read.go:18-19,86-90` |
| 统一价 token 上限 | 每百万 token ≤ 1,000,000 积分；video 的 input/cached/cacheWrite 必须 0 | `service.go:203-215` |
| 报价入参 | 参考素材每类 0–128；参考视频时长数量=视频数；时长 1ms–1h | `quote.go:55-77` |
| 金额 | `(unit*qty*BPS + 9999)/10000`（向上取整）；溢出/负值拒绝 | `quote.go:130-146` |
| 图片分辨率档 | Seedream 8 个固定尺寸→1.5k；否则 ≤2,000,000→1k、≤5,000,000→2k、≤8,294,400→4k | `quote.go:455-475` |
| 价格档匹配 | `Enabled && PriceConfigured`；selector 全键匹配（`*` 通配）；1.5k 可匹配 1k/2k；最高命中数胜 | `quote.go:321-347`；`catalog.go:493-516` |
| 覆盖度 | 输入区间并集必须连续；离散区间 ≤10000 点逐点，否则区间+步长代数；浮点容差 1e-9 | `coverage.go:77-244` |
| 目录可用 | 产品覆盖度通过 + 至少一条健康（enabled/weight>0/未阻断）线路；带 intent 还要意图匹配（channel 需价格档） | `catalog.go:150-201` |
| 可用性指标 | UTC 7 天趋势、24h 率、样本≥10 才给率、最近 10 次、30s 缓存；additive 不影响目录 | `runtime_availability.go:9-205`；`runtime.go:167` |
| 目录缓存 | TTL 30s；失败冷却 2s；旧快照最多陈旧 5m；分布式版本键 `route-catalog-version` | `runtime_router.go:51-189` |
| 路由健康阻断 | 401/403→channel 10m；404→channel-model 10m；429→channel 30s 或 RetryAfter | `runtime_attempts.go:393-424` |
| 失败码→dispatch | 成功→accepted；失败时有 ProviderRequestID→accepted，否则 SafeRejection→rejected_no_job，否则 submission_unknown | `runtime_attempts.go:531-558` |
| 归档 | 有 queued/running/submission_uncertain 任务→拒；来源投影模型→拒；只置 archived_at+enabled=false | `runtime_management.go:92-110`；`repository/logical_models.go:471-507` |

### 2.3 关键枚举/语义
- `price_policy`：`channel`（跟随渠道价格档，逻辑模型价清零、billingMode 强制 fixed_request）| `unified`（用逻辑模型标价 + 分组倍率，**不叠加全局积分策略倍率**，`runtime_billing_orders.go:102`）。
- `billing_mode`：`fixed_request`（数量=1）| `per_second`（仅 video/audio，数量>0）| `token`（仅 text/video；video 仅输出计费）。
- `DispatchState`：`not_sent`（尚未派发）→ `submission_unknown`（CAS 成功占位，上游结果未知）→ `accepted`（有 ProviderRequestID 或成功）| `rejected_no_job`（可证明上游未接到任务，安全拒绝）。**只有 `rejected_no_job` 且非 ctx 取消/超时才能切线**。
- `FailureFacts{Code, Message, SafeRejection, RetryAfter}`：`SafeRejection=true` 才允许把失败标为 rejected_no_job（`runtime_ports.go:118-122`）。

## 3. 文件地图（按角色聚类）

**A. 纯能力规则 / 不变量（保留并重写）**
- [coverage.go](../L2/logicalmodel/coverage.go.md) — 覆盖度校验、`MatchCapability`、标签。
- [catalog.go](../L2/logicalmodel/catalog.go.md) — 目录构建、可见性/价格/可用性/意图、Legacy、预设合并、展示价。
- [quote.go](../L2/logicalmodel/quote.go.md) — 报价公式、SKU/价格档、分辨率归类（**金额部分收敛到 billing**）。
- [image_parameter_projection.go](../L2/logicalmodel/image_parameter_projection.go.md) — 跨线路图片参数合并。
- [intent_input.go](../L2/logicalmodel/intent_input.go.md) — 任务输入→Intent、图片尺寸归一（**去掉 task import**）。
- [source.go](../L2/logicalmodel/source.go.md) — 来源渠道模型投影、默认值、价格档收窄。
- [service.go](../L2/logicalmodel/service.go.md) — 保存校验、revision/线路构建、管理可用性诊断。
- [types.go](../L2/logicalmodel/types.go.md) — DTO/Intent/仿真（拆 api 与 routing/internal）。
- [errors.go](../L2/logicalmodel/errors.go.md)、[doc.go](../L2/logicalmodel/doc.go.md)、[capability_argument.go](../L2/logicalmodel/capability_argument.go.md)、[selection.go](../L2/logicalmodel/selection.go.md)、[runtime_dispatch_error.go](../L2/logicalmodel/runtime_dispatch_error.go.md)。

**B. 路由/派发用例（行为保留，结构重写）**
- [runtime_router.go](../L2/logicalmodel/runtime_router.go.md) — 目录缓存/版本/健康、候选池、解析。
- [runtime_weighted_route.go](../L2/logicalmodel/runtime_weighted_route.go.md) — 同池加权。
- [runtime_selection.go](../L2/logicalmodel/runtime_selection.go.md) — 选中线路→执行参数（供应商字段剥离/权威注入）。
- [runtime_pinned.go](../L2/logicalmodel/runtime_pinned.go.md) — PinnedRoute 一致性。
- [runtime_attempts.go](../L2/logicalmodel/runtime_attempts.go.md) — RouteAttempt 生命周期/恢复/切线/归档重试。
- [runtime_management.go](../L2/logicalmodel/runtime_management.go.md) — 管理保存/归档/仿真。
- [runtime_catalog.go](../L2/logicalmodel/runtime_catalog.go.md)、[runtime_catalog_pricing.go](../L2/logicalmodel/runtime_catalog_pricing.go.md) — 渠道目录脱敏投影与分组定价。
- [runtime_quote.go](../L2/logicalmodel/runtime_quote.go.md)、[runtime_billing_orders.go](../L2/logicalmodel/runtime_billing_orders.go.md)、[runtime_availability.go](../L2/logicalmodel/runtime_availability.go.md) — **收敛**：报价/账单/可用性分别归 billing、channeladmin。

**C. 旧架构桥/壳（仅作反例，不迁移）**
- [runtime.go](../L2/logicalmodel/runtime.go.md)（god Runtime/缓存/别名）、[runtime_ports.go](../L2/logicalmodel/runtime_ports.go.md)（30 方法 StorePort + 19 函数字段 + Access 闭包）、[runtime_bridge.go](../L2/logicalmodel/runtime_bridge.go.md)（能力/任务/密文/审计/估费桥）、[runtime_store.go](../L2/logicalmodel/runtime_store.go.md)（ctx 存字段/JSON 解码）、[runtime_logical_catalog.go](../L2/logicalmodel/runtime_logical_catalog.go.md)（双类型拷贝）、[runtime_state_wire.go](../L2/logicalmodel/runtime_state_wire.go.md)、[runtime_wire.go](../L2/logicalmodel/runtime_wire.go.md)、[state_codec.go](../L2/logicalmodel/state_codec.go.md)、[channel_capability_view.go](../L2/logicalmodel/channel_capability_view.go.md)、[model_access.go](../L2/logicalmodel/model_access.go.md)、[management_runtime.go](../L2/logicalmodel/management_runtime.go.md)、[coordinator_adapter.go](../L2/logicalmodel/coordinator_adapter.go.md)、[runtime_exports.go](../L2/logicalmodel/runtime_exports.go.md)、[runtime_read_exports.go](../L2/logicalmodel/runtime_read_exports.go.md)、[runtime_billing_exports.go](../L2/logicalmodel/runtime_billing_exports.go.md)。

**D. modelaccess（9 文件）**
- [groups_read.go](../L2/modelaccess/groups_read.go.md)、[groups_validation.go](../L2/modelaccess/groups_validation.go.md)、[groups_admin.go](../L2/modelaccess/groups_admin.go.md)、[groups_store_access.go](../L2/modelaccess/groups_store_access.go.md) — 保留并重写 → `logicalmodel/group` + `store`。
- [groups_ports.go](../L2/modelaccess/groups_ports.go.md)、[model_access.go](../L2/modelaccess/model_access.go.md) — Host/闭包桥，反例。
- [policy.go](../L2/modelaccess/policy.go.md) — 未接线重复策略，**明确退役**（规则归 `billing.GroupPricing`）。
- [account.go](../L2/modelaccess/account.go.md) — 账号→principal，收敛到 `identity`。
- [doc.go](../L2/modelaccess/doc.go.md) — 包声明，收敛。

## 4. 主要业务流程

### 4.1 管理保存 → 不可变 revision → 目录失效
1. `RequireAdmin`（`runtime_management.go:24-30`）→ `PrepareBundle`（`service.go:64-91`）：校验字段/价格策略/线路/能力/默认值；分配 `REVISION` ID；图片对账；启用校验（至少一条启用线路、覆盖度、channel 结算覆盖）。
2. `SaveLogicalModelBundle` 单事务（`repository/logical_models.go:401-468`）：create/update 模型行 → `revision_sequence = revision_sequence + 1` → 回读新序号写 `Revision.Version` → 插 revision → 插 routes → 更新 `active_revision_id`。**旧 revision 与旧 routes 保留**；任务快照仍指向旧 revision。
3. 提交后 `invalidateRouteCatalog()`：本地快照清空、版本+1、通知 coordinator、清版本缓存（`runtime_router.go:15-49`）；其他实例在下一次请求读分布式版本后重载（`runtime_router.go:143-189`）。
4. 审计 `logical_model.create|update`（meta revisionId/routeCount）；返回 `AdminModel`。⚠️ 审计不在事务内（`runtime_management.go:42-56`）。
5. 失败路径：校验失败不落库；存储失败返回错误；审计失败保存已生效（旧缺陷，绿地审计同事务）。
6. 归档（`runtime_management.go:64-128` + `repository/logical_models.go:471-507`）：管理员 → 禁止来源投影模型 → 事务（行锁、检查在途任务、置 archived_at/enabled=false、写审计）→ 失效目录；在途/来源错误分别返回明确消息；历史任务仍可读/按快照重试。

### 4.2 目录/报价读路径（用户侧）
1. `UserAccess(userID)` → 用户 + 分组（`groups_read.go:205-221`）→ `ByPassVisibility = (role==admin)`；缺组失败关闭（default 可自动补种）。
2. 路由目录快照（`runtime_router.go:51-141`）：未过期同版本直接返回；否则单飞重载（启用逻辑模型 → 图 → 渠道模型/系统渠道 → 每模型 spec/defaults/启用线路）；单模型损坏跳过并告警；目录可短暂陈旧 ≤5m。
3. `publicLogicalModels(access, intent)`（`runtime_logical_catalog.go:23-110` → `catalog.go:36-57`）：按 `Ordered` 顺序；`groupCatalogModel` 过滤分组不可见渠道（原本有线路却全被过滤 → 隐藏）；channel 策略线路档按分组定价换算；unified 价 × 分组倍率；`catalogAvailable`/`intentAvailability`；有 intent 则要求产品匹配且存在可承接线路；输出 `Available`、展示价、价格档、能力 profiles、默认参数。
4. 报价（`runtime_quote.go`）：`ValidateQuoteIntent` → 解析（`resolveLogicalModel` 或渠道选择）→ 合并默认值 → 估算 token/数量 → channel：按选中档 `QuoteChannel`；unified：`BillingAmount(分组倍率)`；返回 `LogicalModelQuote{Estimated, VideoTokenEstimate, ReferenceVideo}`。**路径要求与提交一致**（能力/默认值/价格档/分组）。
5. 失败：无模型 → `所选模型不可用`；能力不符 → `CapabilityMismatchError`（field/issue/message）；候选为空 → `当前模型暂时无法满足这组输入和参数`；channel 无档 → `当前模型尚未配置所选规格的价格`；分组无权 → `ModelCatalogMismatch`。

### 4.3 任务选路（Preflight/创建）
1. `task` 提交（PR13 TSK-01）：**先 `TargetAuthorizer` 授权**，再 `Preflight`：generation 规格校验 + logicalmodel 路由 + `billing.Quoter` 报价与授权上限（PR13 §2.1）。
2. `ResolveTaskLogicalModel*`（`runtime_exports.go:60-87`）：普通 → `resolveLogicalModel`（`runtime_router.go:323-385`）：`ResolveIntent`（合并默认值 + 图片尺寸归一）→ 图片参数必填校验 → 产品 `MatchCapability` → `eligibleLogicalRoutes`（enabled/weight>0/未 tried/未阻断/分组可见/线路能力匹配/channel 需价格档 → 只留最高 priority 池）→ `weightedRoute`（拒绝采样）→ channel 选 `PriceTierForIntent` 档 → 返回 revision/route/channelModel/capability/defaults/intent/priceTier。
3. pinned → `resolvePinnedLogicalModel`（`runtime_pinned.go`）：revision/route/channelModel/priceTier 必须与批准时一致，否则 409、未提交任务。
4. 任务快照写入 `task`（`task/application/creation.go:100-108`）：`LogicalModelID/RevisionID/RouteID/ChannelModelID/RouteRun/Model/Provider`；`RouteRun` 初始为 `p.Routing.Run`（0/1 由创建路径决定）。
5. `ApplyRoutedProviderSelectionRaw`（`runtime_selection.go`）把选中线路写成执行 config：剥客户端供应商字段，注入服务端 channel/model/protocol/providerModelKey/priceTierId；`task` 后续经 `protectTaskSecrets` 入库（旧逻辑在 bridge）。

### 4.4 RouteAttempt 派发 → 恢复 → 失败切线（含最重要的失败路径）
1. **准备**：worker 调 `BeginTaskRouteAttempt(task)`（`runtime_attempts.go:35-65`），按 `(task_id, route_run)` 取尝试：
   - 无尝试且有逻辑模型：按任务快照 `selectedTaskRouteSnapshot`（route 属于 revision、同 channel model、channel model/系统渠道启用、revision 归属正确）解析 `routedModelForTaskSelection`（能力可解、未阻断、价格已配置、token 支持）；失败 → 切下一条线路；成功 → 新建 attempt（`selected/not_sent`，attemptNumber=len+1）。
   - 已有最新尝试：`not_sent` 复用；`accepted/submission_unknown` → 恢复；`rejected_no_job` → 切下一条（直连无逻辑模型则报拒绝）。
2. **派发围栏**：`MarkRouteAttemptDispatching`（`runtime_attempts.go:89-99`）→ 存储 CAS `not_sent→submission_unknown`（`repository/logical_models.go:253-263`）；失败 → `routeDispatchUncertainError`“提交状态未能独占确认，为避免重复扣费已停止自动重发”；成功后本地置 `dispatching/submission_unknown`。
3. **恢复**（`runtime_attempts.go:67-87`）：`accepted/submission_unknown` 且任务/尝试都没有 `ProviderRequestID` → 显式 `RouteDispatchUncertain`（accepted 无 id 文案单独区分）；任务缺而尝试有 → 回填 `task.ProviderRequestID` 并 `UpdateTaskProviderState`；`submission_unknown` 有 provider id → 标 `accepted` 并保存。**不重新创建上游任务**（断点恢复靠 provider id）。
4. **终态**（`:531-558`）：成功→`succeeded/accepted`；失败→`failed`，message 截 1000 rune，code 取 FailureFacts；有 ProviderRequestID→`accepted`；否则 SafeRejection→`rejected_no_job`；否则 `submission_unknown`。终态保存失败只记日志。
5. **失败切线**（`:378-424`）：仅 `rejected_no_job` 且非 ctx 取消/超时 → 按失败码阻断健康（401/403 channel 10m；404 channel-model 10m；429 channel 30s 或 RetryAfter）→ 读尝试 → `switchTaskToNextRoute`。
6. **切线选择/事务**（`:201-239,336-376` + `repository/logical_models.go:281-398`）：排除已 tried 的 route；最高池/加权；要求产品能力匹配、channel 有档；构造替换账单（幂等键 `route-switch:<taskID>:<routeID>`，**按原订单 CreatedAt 计价**，保持分时规则）；单事务 CAS 更新任务（`status=running AND route_id=expected`）+ 换 input/channel model + 锁账单 + 校验**原授权上限**（超出→`ErrBillingChargeLimit`→409 不切）+ 按差额调整预留/写流水 + 更新成本/参考视频/token 快照；成功后更新内存、清 `ProviderRequestID`；余额不足→提示；**事务失败不切换**。
7. **用户重试**（`repository/finance.go:223-244`）：只 failed/cancelled 可重试，`route_run+1`，重置 provider id/lease/账单等；归档模型重试（`runtime_attempts.go:426-529`）只走任务快照（五个字段齐全 + 线路/渠道启用 + 能力匹配 + 价格已配置），非归档则按当前目录重新解析。
8. **旧缺陷**：`Attempts>1 && ProviderRequestID==""` 的附加护栏在 `task/application/provider_submission.go:28-29`（直连/历史任务路径），不在 attempts 内；绿地应把判定收到 attempts 纯函数，`task` 只调用。

### 4.5 分组管理/定价
1. 管理员创建/更新/删除（`groups_admin.go`）：`RequireAdmin` → code 规则/唯一（创建）/不可改（更新）→ `applyUserGroupRequest`（`groups_validation.go`：名称/说明/徽章/倍率/币种/覆盖项/渠道存在性）→ `SaveUserGroupWithChannels` 事务（整组替换绑定）→ `Invalidate()`（仅本实例）→ 审计；删除：default 禁删、在用户组禁删（空编码用户归 default）。
2. 访问：`UserAccess(userID)` → `AccessForUser` → 分组快照（30s 缓存；缺组失败关闭）→ `GroupAccess{bypass=admin}`；`AllowsChannel`：admin/allChannels/绑定列表；`Pricing(currency, modelKeys...)`：先校验币种 → 按 modelKeys 找首个 override → `billing.GroupPricing`（倍率/币种）。
3. 目录/账单在使用点取同一 `Pricing`：目录价格换算（`runtime_catalog_pricing.go`）与账单（`runtime_billing_orders.go`）都通过 `access.pricing`/`groupTierPrices`；统一价只乘分组倍率。
4. 失败：非法覆盖 JSON → 错误；币种非法 → 定价错误；无权限渠道 → `ModelCatalogMismatch`；用户不存在 → Unauthorized。

### 4.6 管理仿真
`SimulateLogicalModelRouteRaw`（`runtime_management.go:144-179`）→ 管理员 → 路由目录快照（仅未禁用模型）→ `SimulateRoute`：合并默认值 → 产品 `MatchCapability` → 每条线路 `{enabled, matched, blocked, inPool}` → 池优先级取 enabled/weight>0/matched/!blocked 的最高 priority；按 priority 降序输出。**不做加权抽取、不校验价格档**（与真实选路差异，管理员解释候选时需知）。

## 5. 包与包之间的连接（Connections）

**入边（谁依赖我）**
| 上游 | 经什么契约 | 用途 |
|---|---|---|
| `handler` / 旧 `service` Host | 旧 raw 出口：`ModelCatalogForUserRaw`、`PublicLogicalModelsForUserRaw`、`Quote*Raw`、`Admin*Raw`、`SimulateLogicalModelRouteRaw`、GroupService Raw | HTTP 目录/报价/管理/分组 |
| `task/application` | `ResolveTaskLogicalModel*`、`Begin/Mark/Finish/NextRouteAttempt*`、`PrepareLogicalTaskRetryRaw`、`ApplyRoutedProviderSelectionRaw`、`TaskBillingOrderRaw` | 提交选路、worker 派发/恢复/切线/重试、账单 |
| `generation` | `CapabilitySpec`/`ModelCapabilityConfig`/`TaskValidator`/`MatchOptionConstraint` 等（旧直接 import） | 能力合同/规格校验 |
| `drama` / Agent 媒体 / 画布 | `logicalmodel.Intent/PublicLogicalModel/MatchCapability` + `DecodeRouteCatalogState/DecodeRoutedState`（旧 state wire） | 模型列表、成本预估、选路 |
| `canvas/events` | `modelaccess.AccountFacts` | 账号→authz |
| 旧 bootstrap | 构造 `Runtime`/`ManagementRuntime`/`GroupService`/`AccessProjector` | 装配 |
| 管理 HTTP | 分组/逻辑模型 CRUD | 配置 |

**出边（我用谁）**
- `channeladmin`：系统渠道/渠道模型/价格档/启用状态/`HasActivePriceTier`/`PriceConfigured`/`ValidatePriceTierPrice`；旧包直接读 `ChannelModel`/`CapabilityConfigJSON`/`PriceTiers`；保存渠道模型只失效路由目录（`channeladmin/runtime_tiers.go:86-93`），不会自动改前台模型。
- `billing`：`GroupPricing`/`TierPricesWithPolicy`/`CreditAmount`/`QuoteChannel`/`QuoteUnified`/`ReserveBillingOrder`/`EstimateTaskBillingTokens`/`SnapshotCreditCost`。绿地金额/订单/预留/结算唯一归 billing。
- `generation`：能力规格归一/解码、`MatchCapability` 依赖的 `MatchOptionConstraint`/`NormalizedScalar`/`CapabilityImageSizePresetMatches`、`ImageParameterDefaults`/`ResolveImageParameterValues`、`TaskValidator`、`DeriveImageOperation`、`CapabilitySpecFromModelCapabilityConfig`。
- `identity`/`authz`：分组读取用户（`User.UserGroup/Role`）、`AccountFacts`（仅 canvas 用）；旧 `GroupHost.RequireAdmin` 来自 `channeladmin.PlatformAccess`。
- `audit`：`AppendAdminAuditRaw`/`NewAdminAuditEvent`（旧 host 函数；归档审计事件入事务）。
- `providercatalog`：目录/可用性响应类型（旧 alias）；绿地不需要。
- 存储表（旧）：`logical_models`、`logical_model_revisions`、`logical_model_routes`、`logical_model_price_skus`（**旧代码未使用**，仅 model 定义）、`route_attempts`、`user_groups`、`user_group_channels`、`users`（读 user_group/role）；还读 `tasks`（归档在途、切线路 CAS、快照校验）、`billing_orders`/`credit_accounts`/`credit_ledger_entries`（建单/切线差额）、`api_call_logs`（可用性）、`system_channels`/`channel_models`/`channel_model_price_tiers`（渠道事实）、`admin_audit_events`（归档）。**绿地按 §1.2 的 00007 表集合更正所有权**。

**给 02 连接图的边（建议）**
- `channeladmin → logicalmodel`：渠道模型/价格档/系统渠道**事实**（经 `channeladmin/api.Directory`）；`logicalmodel` 不写渠道表；渠道保存后失效逻辑模型路由目录/缓存（或版本号）。
- `logicalmodel → billing`：选路结果（route + priceTier + 计费方式/单价）→ `billing.Quoter` 计算/预留；**反向不成立**（billing 不需要读 logicalmodel 表）。
- `logicalmodel → identity/group`：分组快照/用户角色；`identity` 不依赖 logicalmodel；admin 判定由 surface/identity 负责。
- `logicalmodel → generation`：能力合同规范化/规格校验（或反向由 generation 调 logicalmodel Match，需按最终合同 owner 定，见 §8）。
- `task ↔ logicalmodel`：`task` 调 `Router.Resolve/ResolvePinned`、`Attempts.Start/Advance/Recover`；`logicalmodel` 只返回结果，不 import task。
- `logicalmodel → audit`：管理写审计。
- `logicalmodel → channeladmin`：**不再**读 `api_call_logs`；可用性若保留，由 `channeladmin/calllog` 提供读模型给 `surface`。
- `drama/agent` → `logicalmodel/api`：目录/选路/报价（经 typed api，不再 state wire）。

## 6. 旧实现的架构病灶（反面教材）

1. **声明与实现相反**：`doc.go:1-6` 说“不建单、不直连 DB、不做 task 编排”，`runtime_billing_orders.go:130-176`、`runtime_attempts.go:336-353`、`runtime_management.go:24-62`、`runtime_availability.go:24` 却在做这些。→ 绿地以子包/端口纪律落实，而非注释。**旧 code 做对的**：非目标清单本身准确，应作为新包边界。
2. **God Runtime + 依赖袋（G4/G2 违反）**：`Runtime` 持 19 字段依赖、30 方法 StorePort、4 组进程内缓存/锁；`Access` 三闭包 + `ResolveSelection` 回调 task；`reflect` 判 nil（`runtime_ports.go:29-182`、`runtime.go:14-46`）。→ 每子包 ≤3 导出方法、窄端口、typed 值。
3. **Raw JSON 状态线代替契约**：`runtime_exports.go`、`runtime_read_exports.go`、`runtime_billing_exports.go`、`runtime_state_wire.go`、`runtime_wire.go`、`state_codec.go`、`channel_capability_view.go`、`model_access.go` 为保留 `json:"-"` 字段而重建第二套 wire（`runtimeState`/Hidden 数组）；把进程内 cache 类型（`CatalogSnapshot`/`CachedLogicalModel`）导出给 drama；跨域必须“先堆 state 再喂回来”。→ typed api + store 显式列；**旧 code 做对的**：拒绝从公开 DTO 反向重建（`model_access.go:29-31`）这个原则保留。
4. **进程内可变态不可多实例**：路由目录/版本/健康/可用性/分组快照全在内存（`runtime.go:14-46`、`runtime_router.go:15-189,439-507`、`groups_read.go:107-150`）；分组缓存失效只清本实例 → 多实例最长 30s 用旧可见性/倍率；健康读失败 fail-open、版本读失败回退本地 → 实例间不一致。→ 落 DB/Redis 或用共享版本/缓存；失败策略显式化。
5. **金额/计费所有权重复**：`quote.go:130-166,562-571` 与 `runtime_billing_orders.go` 在 logicalmodel 里再实现 `CreditAmount/TokenEstimateAmount`、渠道/统一报价、预留，和 `billing` 的 `CreditAmount/GroupPricing/Quote*` 两套；`modelaccess/policy.go` 又是第三套倍率（且未接线）。→ 唯一 `billing` 实现；logicalmodel 只给价格事实。
6. **跨域反向依赖/环**：`logicalmodel` import `internal/task`（`intent_input.go:8`、`runtime_billing_orders.go:12`）与 `internal/billing`（公式）、`internal/generation`（类型/算法）、`providercatalog`；`task/application` 又 import `logicalmodel`；`modelaccess → logicalmodel → Access.ResolveSelection → task`（`foundation_bootstrap.go:35-39`）。→ 绿地向内依赖只到 foundation/api；跨域经 `api`。
7. **失败语义混用/吞错**：`kernel.BadAuthRequest`/中文串/`409`/`Err*` 混用；`EffectiveCatalogPrice` 吞溢出返回原价；`weightedRoute` 熵失败回退第一条；`BuildCatalog` 丢分组失败模型；`logicalRouteBlocked` 分布式读失败当未阻断；`FinishTaskRouteAttempt` 保存失败只日志；读路径隔离坏模型可接受但需诊断。→ typed 错误 + 显式 available/diagnostics；安全/计费相关失败必须 fail-closed。
8. **审计与写不一致**：管理保存/创建/更新/删除在写提交后审计（`runtime_management.go:42-56`、`groups_admin.go:74-81,102-108,126-133`），审计失败报错但已生效；归档却把审计放事务（`repository/logical_models.go:500-503`）。→ 统一事务/outbox。
9. **ecommerce/代理/过期范围残留**：`runtime_catalog.go:157-167`、`runtime_exports.go:225-230`、`runtime_billing_orders.go:261-264,217-243`（ecommerce 草稿与代理预留）。→ `ecommerce` 彻底退役（PR13 distilled/04 §三.1）；`/api/ai/custom` 与 `ModelProxy` W1 延后（PR13 05 §二/README §三）。
10. **非纯包做日志/HTTP/全局约定**：`image_parameter_projection.go:4,26`、`runtime_attempts.go:8,421,556`、`runtime_router.go:5,115` 在内部 `log.Printf`；`creationConflict` 造 409；`logging.Every` 进程节流。→ G5 禁 `log.`/`net/http`，观测经端口。
11. **过渡包未收口**：`access/modelaccess` 仅 `AccountFacts` 有跨包消费者；`policy.go` 未接线；group 两条访问路径（缓存 vs 快照）；`doc.go` 自称纯策略却含 CRUD/存储/缓存。→ 按能力归位到 `logicalmodel/group` 与 `identity`。
12. **管理解析旁路**：`ManagementRuntime.ResolveLogicalModelStateRaw` 用 `nil access` 绕过可见性（`management_runtime.go:60-76`）；若误接用户路径会越权。→ 系统级/用户级 API 分开。

**旧仓做对了什么（必须保留）**：不可变 revision + DB 原子序号；任务锁 RevisionID；`DispatchState` 四态 + CAS 围栏 + 显式不确定；只 `rejected_no_job` 切线 + 原授权上限；`PinnedRoute` 五绑定；最高 priority 池内无偏加权；分组倍率上限/默认组不可删/管理员仅旁路可见性/缺组失败关闭；目录展示价与有效档同源、渠道名脱敏、单坏模型隔离；分析指标 additive 失败不阻塞目录。

## 7. 绿地怎么落地（按圣经 + ARCHITECTURE.md）

### 7.1 目标形状（PR13 §1.2 + 现有绿地骨架）
```text
capability/logicalmodel/
  api/{contract.go,deps.go,errors.go,contracttest/}   # Directory/Admin/Router/Groups/Attempts/Audit + typed DTO
  module.go  facade.go                                # 唯一 New(Deps)；api.Deps = Store/Audit/Now/NewID（≤4 func 字段）
  catalog/{catalog.go,ports.go,internal/}             # revision/覆盖度/目录投影/价格展示/来源投影/图片参数合并
  routing/{routing.go,ports.go,internal/}             # 最高池+加权、能力匹配、SKU/价格档、PinnedRoute、执行参数投影
  group/{group.go,ports.go,internal/}                 # 分组 CRUD/校验/默认种子、GroupPolicy、可见性/倍率/币种
  attempts/{attempts.go,ports.go,internal/}           # RouteAttempt 状态机、不确定判定、恢复规则
  store/                                              # 00007 表、bundle 事务、revision 原子序号、CAS 派发、切线事务
  surface/http/                                       # /api/models 只读目录、管理路由、分组管理、报价代理（调用 billing.Quoter）
migrations/00007_logicalmodel.sql                     # logical_models/revisions/routes/price_skus/route_attempts/user_groups/user_group_channels
```
- **表所有权**：`migrations/00007_logicalmodel.sql`（PR13 §1.2 列 7 张 + ownership.txt）；不建跨域 FK；`channel_models`/`channel_model_price_tiers`/`system_channels` 归 `channeladmin`（00006），`api_call_logs` 归 `channeladmin/calllog`；`billing_orders` 归 `billing`。`logical_model_price_skus` 表在旧码**无运行时使用**，绿地若启用须明确 selector 语义（❓§8）。
- **跨域端口**：`api.Deps` 只保留 Store/Audit/Now/NewID；`channeladmin/api.Directory` 提供渠道/价格档/系统渠道/启用状态（由 `assembly` 注入 adapter 或 store 查询端口）；`billing.Quoter` 由 `task` 调用，不反向注入 logicalmodel；`identity` 负责 admin 判定/用户事实；`audit.Recorder` 窄接口。禁止 Host、函数字段袋、`ResolveSelection` 回调、Raw/state wire。
- **状态**：revision/route/SKU/attempt/group 落 SQLite/PG（store）；路由目录缓存可为读-through（版本存 DB/Redis，经端口）；**健康阻断若保留必须共享（DB/Redis 带 TTL）或明确延期**；分组缓存不得只在进程内失效（安全相关）。
- **并发**：`MarkDispatching` 条件更新 + 行数校验；`PublishRevision` 在事务内 `revision_sequence = revision_sequence + 1`；归档与“任务创建引用 active revision”用行锁/条件更新串行；切线 CAS + 账单差额同事务；SQLite 用 `SetMaxOpenConns(1)` 做真实迁移测试。

### 7.2 必须保留/必须重写/丢弃（三分法落点）
- **✅ 保留**：§2.2 全表；`DispatchState` 四态与 `RouteRun` 语义；不可变 revision/旧任务锁 RevisionID/归档只隐藏目录；Pinned 五绑定；分组倍率/币种/默认种子/不可删 default/admin 仅可见性；最高 priority 池 + 加权；渠道名脱敏/展示价同源/单坏模型隔离；`SafeRejection`/`RetryAfter` 失败分类；原授权上限。
- **🛠️ 改判/退役**：`ecommerce*`（`newEcommerceBillingDraft`、`ecommerceChannelModelMatchesIntent`）删除；`/api/ai/custom`/代理计费（W1 延后，不迁入 task）；`selectionId` 不进 W1（Slice 4 Agent）；`api_call_logs` 可用性不进 logicalmodel（若保留归 channeladmin）；分组/模型进程内自有权状态清掉；`modelaccess/policy.go` 退役；金额公式从 logicalmodel 移除（归 billing）。
- **🔁 结构重写**：Raw/state wire → typed api；Host/闭包袋 → 窄端口 + `assembly`；进程内缓存 → store/共享版本；`runtime_attempts` 解密/任务校验/切线辅助 → 纯状态机 + store，切线编排归 `task`；双类型 `CapabilitySpec` → 单套合同。
- **❓ 待确认**：见 §8。

### 7.3 接入 `assembly` 与验收
- `assembly` 用窄注入构造 `logicalmodel.Module`（Store/Audit/Now/NewID + 渠道/分组/计费端口），`cmd/server` 只挂 `surface/http`；`api/contracttest.Run` 覆盖 Directory/Admin/Router/Groups/Attempts。
- 最小验收（真库/纯函数）：
  1. revision：并发保存序号单调；旧 revision/旧任务快照可读；归档后在途任务拒删但历史可读；
  2. 覆盖度：区间并集/离散/连续/通配/auto-any/图片参数/输入上下限；目录可用与意图匹配；
  3. 选路：最高 priority 池、权重分布/单候选、分组不可见淘汰、channel 无价格档淘汰、tried 排除、目录版本失效（两实例）；
  4. attempts：同 `not_sent` 并发只有一方 CAS 成功；`accepted/submission_unknown` 无 provider id → uncertain；`attempts=2, provider=""` → uncertain 不重发；`rejected_no_job && SafeRejection` → 切线；ctx 取消不切；切线超原授权上限拒绝；`route_run` 仅用户重试 +1；
  5. pinned：revision/route/channel model/tier 任一变化 409；unified 带 tier 拒绝；
  6. group：倍率/币种/种子/上限/不可删 default/在用不可删/空编码归 default/admin 仅旁路可见/缺组 403；多实例写后一致；
  7. 报价：与提交同解析链（用 `billing.Quoter`）；统一价只乘分组倍率；参考视频/token 估算；报价无副作用；
  8. 安全：客户端供应商字段被剥离、`interfaceType` 以服务端为准；渠道名不泄漏；公开 DTO 不含密钥/隐藏字段。
- 推荐顺序：`catalog`（revision/覆盖度/价格投影）→ `group`（校验/策略）→ `routing`（筛选/加权/pin）→ `attempts`（状态机/CAS）→ `store`+`surface/http` → `assembly` 联动（`channeladmin → logicalmodel → protocol/provider → generation`，PR13 §1.4 的 `slice2a_wiring_test`）。

## 8. 开放问题 / 冲突 / legacy-main 对照

**❓ 待确认（编码前必须核对）**
1. **`Attempts > 1 && ProviderRequestID == ""` 的 owner**：PR13 §1.2 把它写在 logicalmodel/attempts 下，但旧实现判定在 `task/application/provider_submission.go:28-29`，logicalmodel 只提供错误构造与恢复路径。绿地应确认由 `attempts` 纯函数统一判定并在 `task` 派发前调用；`recover` 路径也复用，避免两处文案/条件漂移。
2. **`logical_model_price_skus` 无旧行为可抄**：旧 model 有 `LogicalModelPriceSKU`（`models_logical_model.go:85-106`），但生产代码零引用；旧 unified 直接用 `logical_models` 标量价。PR13 §1.2 列入了该表。绿地若启用 SKU selector（`selector_key/selector_json/priority`），语义需新确认，不能声称“沿用旧实现”。
3. **报价/金额归属**：旧 `quote.go` 自己算金额并造 `BillingOrder`；PR13 §2.1 要求 `billing.Quoter`。需确认统一价“只叠加分组倍率、不叠加全局积分政策倍率”（`runtime_billing_orders.go:102`）在 billing 的 `QuoteUnified` 中保留；价格档选择（logicalmodel）与金额（billing）的接口形状。
4. **可用性指标是否进 W1**：PR13 §1.2 未列；旧实现读 `api_call_logs`（channeladmin 表）、30s 缓存、additive。若 W1 的 `/api/models` 要展示，归 `channeladmin/calllog` 读模型；否则延后并标注。
5. **`selection.go` 的归属**：self-contained `selectionId` 服务 Agent 媒体工具（Slice 4），W1 不实现；Slice 4 时归 `capability/agent` 还是 logicalmodel 的签名契约，需确认。
6. **路由健康阻断是否保留**：旧在 `logicalmodel` 用本地 map + Redis、读失败 fail-open、401/403/404/429 时长硬编码；PR13 §1.2 只点名 priority+weighted+分组权限，未提健康阻断。若保留，owner/共享存储/fail-closed 策略（尤其 401/403/404 是否继续自动切线路）需确认。
7. **来源投影语义**：`channeladmin/runtime_tiers.go:86-93` 明确“保存渠道模型不得自动改前台模型，只失效目录”，但 `ApplySource` 支持带 `SourceChannelModelID` 的显式来源投影（`service.go:127-144`）。绿地要确认是管理员显式“从系统模型创建/重置”还是保留自动映射；`source_channel_model_id` 是否唯一。
8. **图片参数类型冲突语义**：`image_parameter_projection.go:24-44` 对同名参数类型冲突只 `log.Printf` 并丢弃参数。是产品语义（合并只保留兼容参数）还是历史妥协？绿地应返回诊断或改成失败关闭，需产品确认。
9. **`CapabilitySpec` 合同 owner**：旧 `logicalmodel` alias `generation.CapabilitySpec` 又在 `runtime_logical_catalog.go` 双向转换；绿地 `logicalmodel` 与 `generation` 谁定义/归一该合同、谁调谁匹配需定版（G2 只允许 `→ 对方/api`），否则两边规则会漂移。
10. **`EffectiveCatalogPrice` / `effectiveCatalogPrice` 吞错**：`CreditAmount` 失败时返回原价（`quote.go:562-571`、`runtime_catalog_pricing.go:69-78`）；且 `runtime_catalog_pricing` 在 `TierPricesWithPolicy` 后再乘 `MultiplierBPS`，存在双乘疑点——须用 `billing` 定价测试核对“一次还是两次”。
11. **`PinnedRoute` 与新增更高优线路**：pinned 只在当前 `eligibleLogicalRoutes` 的最高池里找（`runtime_pinned.go:99-107`）；批准后若管理员新增更高 priority 线路，旧批准会 409。是期望的强约束还是要按“已批准线路仍可用”放宽，需确认；另价格档只比 ID 不比版本。
12. **`GroupStore.SystemChannelsByIDs` 跨表**：分组 store 直接读 `channeladmin` 的系统渠道（`groups_validation.go:50-57`）；绿化需确认渠道存在性由 `channeladmin/api` 还是 group 读侧端口校验（G6 ownership）。
13. **分组默认分组的 `SystemAccess`**：用于目录/能力探测（`runtime_logical_catalog.go:9-21`）但注释说不能用于账单；`ModelSystemAccess` 同样按 default 分组定价。绿地需把“系统目录价”与“计费分组价”类型分开，避免误用。
14. **`modelaccess` 与 `legacy-main` 对照**：`legacy-main@e86c` 没有 `logicalmodel`/`access/modelaccess` 目录；等价逻辑散在 `legacy-main/backend/internal/app/logical_model_billing.go`、`logical_model_quote.go`、`logical_model_source.go`、`logical_models_catalog.go`、`logical_models_coverage.go`、`logical_models.go`、`app/user_groups.go`（只读了文件存在性，未逐行比对）。可确认 pr10 是把 app 层拆成能力包的重构，但两者坐标不可混用；legacy-main 的旧行号不作为本套证据。
15. **范围异常**：`_inventory/source-files.tsv` 的 `lines` 是**非空行**（catalog.go 542 vs 文件 593 行）；本套“代码量”沿用 inventory 口径。`logicalmodel` 的 39 个非测试文件里有 13 个是旧架构桥/壳；若按“纯业务文件”计，实际业务内核集中在约 17 个文件，其余是 runtime/导出/状态线。

**圣经 vs 旧码冲突（须显式保留裁决）**
- 旧码在 logicalmodel 建单/预留/结算 → PR13 §2.1 规定 `billing.Quoter` 报价、`OrderManager.Reserve` 与 tasks 同事务；**绿地不得在 logicalmodel 建单**。
- 旧码存在 `ecommerce*` → PR13 distilled/04 §三.1 彻底退役；**不迁移**。
- 旧码 `/api/ai/custom` 代理计费 → PR13 README §三 / 05 已锁定 W1 先落 `logical_model + system_channel`，custom/ModelProbe 延后；**W1 不做**。
- 旧码 Agent `selectionId` → Slice 4 Agent，**W1 不做**。
- 旧码 `FenceClaimed`/`ApplyRetryCap`/`GEN-01..03` 等不在本域，但其“fail-closed”原则同样适用于本域的权限/计费/不确定路径；`RouteAttempt` 相关须与 task 的 `SubmitForPrincipal` 顺序一致（授权先于路由报价）。

**证据缺口**
- 旧逻辑模型 `user_group` 分配写入（`RequireExistingUserGroup`）的 HTTP/管理端调用点未逐一追读（在 channeladmin 用户管理）；本域只覆盖 `RequireExistingUserGroup` 的行为。
- 旧 `logical_model_price_skus` 无使用者，无旧行为证据。
- `runtime_availability` 与 `/api/models` 的 HTTP 路由接线未逐一核对（handler 不在本域 L2 范围）；本文只记录其聚合语义。
- 旧 `logicalmodel` 测试 10 个文件、`modelaccess` 1 个文件；关键断言列入各 L2 证据（如 `runtime_legacy_rules_test.go`、`logicalmodel_test.go`、`model_access_test.go`、`runtime_state_wire_test.go`、`groups_snapshot_test.go`）。
