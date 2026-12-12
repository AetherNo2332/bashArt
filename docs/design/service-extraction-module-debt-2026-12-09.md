# service 从 app 拆出：模块债务清单与批次建议（2026-12-09）

> **现状校正（2026-12-11）**：本文是 `CM-MIG-BE-01` 的模块侧展开，批次建议已由 step 16/18 执行完毕。
> 文中「`backend/internal/app/<主题>*.go`」作为待迁对象的表述已失效：该目录已删除，残留的宿主适配在 `cmd/server/bootstrap/`（受 G5–G8 棘轮约束），规则实现已进 `internal/task`、`internal/provider`、`internal/agent` 等包。
> 债务状态机的登记口径仍以 capability-consumer-migration-debt-2026-12-09.md 为准（该文同样带现状校正）。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> **性质**：债务登记 + 批次建议。**不改生产代码、不改基线、不派发施工**。
> **证据基线**：HEAD `86fc8bbf3`；四路取证见 [侦察报告](service-extraction-recon-2026-12-09.md)，范式见 [施工手册](service-extraction-host-port-playbook-2026-12-09.md)。
> **与既有债务表的关系**：本文是 `CM-MIG-BE-01`（service 别名改指）的**模块侧展开**，不替代 [消费者迁移债务登记](capability-consumer-migration-debt-2026-12-09.md)。所有 `CM-*` 条目的状态机、销账规则、基线互引仍以该文为准；本文只给「哪些主题先做、需要什么 Port、怎么验收」。

---

## 0. 结论先行

| 结论 | 落地口径 |
| --- | --- |
| 剩余 11 个主题中 `ent` 无生产文件，其余 10 个**都不能只翻别名** | 每个主题至少有一个 `s.repo` / 宿主状态访问；先按主题落 Port，再翻别名 |
| `cloud_agent_*` 是绝对大头 | 238 文件 / 56,524 行 / 819 处 `s.<lower>` / 122 文件命中基础设施；单独成最后一批，复用 B5 口径 |
| `channel` 是耦合枢纽 | 被 admin (24) / model (17) / provider (6) 调用，共约 50 次；channel ↔ admin 必须协同，不能按文件并行 |
| `agent_task` 最小、最适合做第一批样板 | 1 文件 / 23 行 / 1 处 `s.repo.TaskForUser`；可先落 `TaskLookupPort` 验证整条流程 |
| `drama` 有唯一 `*gorm.DB` 直传样本 | `drama_actions.go:243` 把 GORM 过滤回调传给仓储，必须先收口成 `FilterPort`/`StoreTxPort` |
| 前置 Port 共 7 类 | `TaskLookupPort`、`StoreTxPort`、`ChannelAdminPort`、`ProtocolRegistryPort`、`RouteCatalogInvalidator`、`CoordinatorPort`、`StoragePolicyPort` |
| **补：零 Port 预热批先于 W0** | `aliases_funcs.go` 约 20 条纯底座函数已可直指 `kernel`/`outbound`/`generation`，零宿主依赖、零 Port；属于三层分类的 `foundation` 层，见侦察报告 §1.1 |

---

### 0.1 补充批次 W0-pre：零 Port 预热（2026-12-09 追问）

针对「底层 service 已有独立模块」的追问，补一个**先于 W0 的零风险预热批**：不建新模块、不抽 Port，只把纯底座函数的别名目标从 `app.X` 改指已存在的底层包。

| 项 | 内容 |
| --- | --- |
| 范围 | `aliases_funcs.go` 里错误/出站/能力规则类纯函数（`NewAppError`/`BadAuthRequest`/`ValidateOutboundURL`/`DecodeModelCapabilityConfig` 等约 20 条）；`aliases_consts.go` 的 `Code*`/`Reason*` 常量 |
| 目标包 | `kernel`（错误码/AppError）、`outbound`（出站 URL/HTTP client）、`generation`（能力规则，已有 3 条先例 `:24,26-28`） |
| 为什么零 Port | 这些是纯函数与常量，无 `*Service` 字段、无 GORM/Redis/事务宿主；`app/` 对应文件已是薄壳转发（侦察报告 §1.1） |
| 动作 | 只翻 service 别名目标 → 删 app 薄壳中对应转发 → 同 PR 收基线；handler 零改动 |
| 验收 | `go build ./...` + `go test ./internal/service ./internal/kernel ./internal/outbound ./internal/generation` + 架构守卫绿；`app.` 引用数单调下降 |
| 与 CM 债务表关系 | 属 `CM-BE-01`（service 别名改指）的一部分；不新建债务条目，仅在销账时标注「foundation 直指」 |

**纪律不变**：即使零 Port，「翻别名 + 删 app 薄壳 + 收基线」仍须同一提交（施工手册 §2 动作 6 / §4 错配表）。

---

## 1. 规模与强绑定总表

计数口径：`backend/internal/app/<prefix>*.go` 生产文件（排除 `_test.go`、`service.go`）。

| 主题 | 文件 | 行 | `s.<lower>` | 全部 selector | 基础设施命中文件 | 主要宿主字段 |
| --- | ---: | ---: | ---: | ---: | ---: | --- |
| ecommerce | 24 | 5,182 | 234 | 302 | 20 | `repo` / `dataDir` |
| agent_task | 1 | 23 | 1 | 1 | 1 | `repo` |
| channel | 13 | 1,778 | 60 | 73 | 6 | `channelAdmin()` / `protocolRegistry()` / `repo` |
| admin | 13 | 2,691 | 175 | 215 | 8 | `agentSkillDefaultsMu` / `adminModelHealthCache` / `coordinator` |
| model | 10 | 3,592 | 152 | 157 | 5 | `routeCatalogMu` / `coordinator` / `modelAvailabilityCache` |
| payment | 9 | 1,517 | 151 | 172 | 7 | `paymentRegistry` / `paymentCreditHooks()` / `repo` |
| cloud_agent_* | 238 | 56,524 | 819 | 882 | 122 | `repo` / `storageMu` / `piAgentLeasedRun` |
| provider | 35 | 6,569 | 157 | 173 | 12 | `generationEngine()` / `geminiCacheLocks` / `arkService()` |
| drama | 25 | 8,370 | 522 | 553 | 23 | `repo` / `dramaForUser` / `coordinator.AcquireWithWait` |
| ent | 0 | 0 | 0 | 0 | 0 | 无生产文件，待核对是否已改名/迁移 |
| resource | 9 | 1,984 | 192 | 201 | 7 | `ossSettingForResource` / retry / quota 回退 |
| **合计** | **377** | **88,230** | **2,463** | **2,729** | **211** | — |

基础设施命中分型：`db.Transaction` 字面量 0；`*gorm.DB` 仅 drama 2 文件；`redis` 仅 admin/model/provider；其余为 `repo.` / `Repository`。

---

## 2. 强绑定样本与四类判定

分类：`(a)` 仓储窄端口可替代；`(b)` 宿主状态随域包搬迁；`(c)` 必须留宿主由 cmd 注入；`(d)` 死代码/重复可删。本轮**未发现 (d)**。

| 主题 | 坐标:字段 | 作用 | 类 |
| --- | --- | --- | --- |
| ecommerce | `ecommerce.go:24:s.repo.Transaction` | 把 `*repository.Repository` 传给域服务事务适配器 | (a) 需 `StoreTxPort` |
| ecommerce | `ecommerce_skill_install.go:33:s.dataDir` | 安装器读本地文件系统 | (c) |
| agent_task | `agent_task_admission.go:15:s.repo.TaskForUser` | 任务归属查询 | (a) `TaskLookupPort` |
| agent_task | `agent_task_admission.go:11:cloudAgentTaskForAdmissionID` | 与 cloud_agent 共享准入 ID 规则 | (b) |
| channel | `channel_models.go:20:s.channelAdmin()` | 渠道模型管理转发到宿主聚合 | (b/c) |
| channel | `channel_models.go:52:s.protocolRegistry()` | 协议注册表注入规范化 | (c) |
| channel | `channel_models_catalog.go:58:s.invalidateRouteCatalog()` | 失效宿主路由目录缓存 | (c) |
| admin | `admin_agent_skill_defaults.go:136:s.agentSkillDefaultsMu` | 进程内锁 + `repo.ReplaceAgentSkillDefaults` | (b) |
| admin | `admin_channel_model_health.go:102:s.adminModelHealthCache` | 健康报告缓存 | (b) |
| admin | `admin_system_performance.go:108:s.coordinator.Redis()` | 直接 Redis Ping/DBSize/Info/清键 | (c) |
| model | `model_router.go:92:s.coordinator.HasRedis` | 分布式路由版本读缓存开关 | (b/c) |
| model | `model_router.go:21:s.routeCatalogMu` | 路由目录锁 | (b) |
| model | `model_availability.go:51:s.modelAvailabilityCache` | 可用性短缓存 | (b) |
| payment | `payment.go:130:s.repo.PaymentOrderByIdempotency` | 幂等订单查询 | (a) |
| payment | `payment.go:296:s.paymentRegistry.Get` | 支付插件注册表 | (c) |
| payment | `payment.go:300:s.paymentCreditHooks()` | 支付成功后信用钩子 | (c) |
| cloud_agent_* | `cloud_agent_canvas_cli.go:209:s.repo.MutateCloudAgent` | 乐观 Revision 事务写 | (a/c) |
| cloud_agent_* | `cloud_agent_generations.go:216:s.storageMu` | 生成结果写宿主存储锁 | (b) |
| cloud_agent_* | `cloud_agent_pi_bridge.go:167:s.piAgentLeasedRun` | PI 租约运行态 | (b/c) |
| provider | `provider.go:37:s.generationEngine()` | 生成执行引擎 | (b/c) |
| provider | `provider_gemini_cache.go:188:s.geminiCacheLocks` | Gemini 缓存锁 map | (b) |
| provider | `provider_ark_private_assets.go:60:s.arkService()` | Ark 私有素材服务 | (c) |
| drama | `drama_actions.go:243:s.repo.CancelQueuedDramaJobs(...*gorm.DB...)` | GORM 过滤回调传入仓储 | (a/c) 需 `FilterPort`，不可别名化 |
| drama | `drama_actions.go:15:s.dramaForUser` | 项目归属/权限复合读取 | (b) |
| drama | `drama_editing.go:173:s.coordinator.AcquireWithWait` | 分布式项目租约 | (c) |
| resource | `resource_access.go:72:s.ossSettingForResource` | OSS/运行时策略解析 | (c) |
| resource | `resource_offload_worker.go:103:s.retryResourceOffload` | 离载重试调度 | (b) |
| resource | `resource_store.go:71:s.releaseUserUploadQuota` | 上传配额回退 | (b/c) |

**读法**：(a) 类可经 [施工手册](service-extraction-host-port-playbook-2026-12-09.md) §2 动作 2–3 解掉；(b) 类要判断状态是否真被多消费者共享——是则留宿主，否则随域包搬；(c) 类必须在 cmd/server 注入，不能搬进域包。

---

## 3. Port 候选清单

| Port | 解掉的样本 | 定义侧建议 | 实现/注入位置 |
| --- | --- | --- | --- |
| `TaskLookupPort` | `agent_task_admission.go:15` | 能力侧（task） | cmd 用 repo 适配，参照 `task.TaskReadStore` |
| `StoreTxPort` | `ecommerce.go:24`、`payment.go:130`、`cloud_agent_canvas_cli.go:209` | 能力侧 | cmd 适配器，参照 `ark_store.go:14-22` |
| `ChannelAdminPort` | `channel_models.go:20`、admin→channel 24 处 | 消费侧或 cmd 侧 | cmd/server 注入唯一 channel 实例；channel ↔ admin 协同 |
| `ProtocolRegistryPort` | `channel_models.go:52` | 能力侧（protocol） | cmd 注入，禁 app 自造注册表 |
| `RouteCatalogInvalidator` | `channel_models_catalog.go:58`、`model_router.go:21,92` | 消费侧单方法 | 宿主持缓存，域包只发失效信号 |
| `CoordinatorPort` | `admin_system_performance.go:108`、`drama_editing.go:173` | 能力侧 | cmd 注入 Redis/coordinator；GORM 事务句柄不出 cmd |
| `StoragePolicyPort` | `resource_access.go:72`、`resource_store.go:71` | 能力侧 | cmd 注入 OSS/配额策略，参照 media 四类出口 |
| `FilterPort`（drama 专用） | `drama_actions.go:243` | 能力侧 | 把 GORM 回调换成语义化过滤条件 |
| `GenerationEnginePort` | `provider.go:37` | 消费侧 | 域包只认生成能力，不认 `app.Service.generation` |
| `LeasePort`（cloud_agent 专用） | `cloud_agent_pi_bridge.go:167` | 能力侧 | cmd 注入租约权威，nil 时 fail-closed |

**总原则**：Port 签名不含 `*Service` / GORM / Redis；能单方法不聚合；业务语义互不透明。

---

## 4. 耦合热点与并行判据

取证：对目标文件 grep 主题函数调用 `grep -HnoE '\b(admin|channel|model|payment|provider|resource|drama|cloudAgent|ecommerce|agentTask)[A-Z][A-Za-z0-9_]*\s*\('`。

| 方向 | 次数 | 代表坐标 |
| --- | ---: | --- |
| admin → channel | 24 | `admin.go:154:channelFromRequest` |
| model → channel | 17 | `model_catalog.go:171:channelModelMatchesIntent` |
| cloud_agent_* → agent_task | 7 | `cloud_agent_pi_arguments.go:92:agentTaskProjectID` |
| cloud_agent_* → model | 6 | `cloud_agent_model_catalog_view.go:129:modelSpecInt` |
| provider → channel | 6 | `provider.go:132:channelAPIFormatForProtocol` |
| channel → admin | 5 | `channel_models_catalog.go:16:adminSystemChannel` |

按被调主题汇总：channel ≈ 50 次最高，resource 10、cloud_agent_* 9、model 8、admin 7、provider 6。另有非函数调用耦合：`s.channelAdmin()`（admin 16 / channel 10），`s.repo`（drama 270 / cloud_agent 248 / ecommerce 87）。

| 判据 | 主题 |
| --- | --- |
| 可先做（样板） | `agent_task`（最小，1 文件）；随后 `ecommerce`（已有域包） |
| 可并行（各自 Port 就位后） | `payment`、`provider`、`resource` |
| 必须协同 | `channel` ↔ `admin`（双向调用 + 共享渠道模型） |
| 最后做 | `model`（共享路由缓存）、`cloud_agent_*`（238 文件）、`drama`（GORM 回调 + 租约） |

---

## 5. 批次建议（对齐 B1–B5 与 CM-MIG-BE-01）

| 批 | 覆盖主题 | 前置 | 本批动作 | 退出条件 |
| --- | --- | --- | --- | --- |
| W0（样板） | `agent_task` | `TaskLookupPort` 落地 | 1 文件迁 `internal/agenttask`（或既有 task 域私有子包）；翻 `aliases_agent*.go` 相关别名；删 app 文件；收基线 | 编译绿；守卫绿；`app.` 数下降可复算；债务表 `CM-BE-01` 对应坐标标记已复核 |
| W1 | `ecommerce`、`payment` | `StoreTxPort` 落地 | 24+9 文件按域包迁；`ecommerce.go:24`、`payment.go:130` 走 Port；`dataDir` 由 cmd 注入 | 域包窄测绿；无 `*repository.Repository` 出现在域包；别名与 app 实现同提交收口 |
| W2 | `channel` + `admin` | 两者协同设计 `ChannelAdminPort` / `ProtocolRegistryPort` | 13+13 文件同批改；routeCatalog 失效走单方法 Port；Redis ping 走 `CoordinatorPort` | 双向调用 24+5 处改经门面；无新增 O3；相关 handler 测试绿 |
| W3 | `provider`、`resource` | W1/W2 的门面就位 | 35+9 文件；`generationEngine()` 改 `GenerationEnginePort`；OSS/配额走 `StoragePolicyPort` | `geminiCacheLocks` 留宿主；域包不 import app；bridge 计数下降 |
| W4 | `model` | W2 的 routeCatalog 判据稳定 | 10 文件；`routeCatalogMu` / `modelAvailabilityCache` 留宿主，读走 Port | 缓存版本号不漂移；无 GORM/Redis 出现在域包 |
| W5 | `drama` | `FilterPort` / `LeasePort` 落地 | 25 文件；`drama_actions.go:243` 的 GORM 回调换语义化过滤 | `*gorm.DB` 从域包消失；租约/幂等/迟到结果测试绿 |
| W6（最大头） | `cloud_agent_*` | B1–B5 门面全部进生产 | 238 文件按 B5 口径分片；`s.repo` 248 处、`storageMu` / PI 租约按状态归属处理 | 域包可窄跑；`app/service.go` 从 `backendShared` 移除；app 生产文件数单调降到 target |

**批次纪律**：同一时刻只允许一批写代码（[app 拆解波次台账](app-dismantling-waves-2026-12-07.md) §「同一时刻只允许一波」）；共享门面/DTO 或 baseline 文件的分片严格串行；每批按 [施工手册](service-extraction-host-port-playbook-2026-12-09.md) §5 跑窄测，推送前跑全量。

---

## 6. 验收三项同时满足

1. **债务表清零**：本批覆盖的 `CM-*` 条目状态 = `已销账`，带 commit + 日期；未清零项写明阻塞原因留在表内。
2. **守卫绿**：`go run ./cmd/check-architecture-baseline --base <SHA>` exit 0；app-shrink 无新增文件、target 单调下降；O3 allowance 同步删除无 stale；service 全包仍只有别名/常量/直接再导出。
3. **影响面复核留痕**：施工前 `codegraph impact <symbol>` 输出与本表坐标对账；差异补登记后再迁。禁止按 grep 结果直接施工。

---

## 7. 风险与待核对

| 风险 | 证据 / 影响 | 处置 |
| --- | --- | --- |
| 「bridge 17→0」前提不成立 | HEAD 17，可见 worktree 16–18，无 0 | 在目标分支重取 `ls backend/internal/app/*_bridge.go \| wc -l`；不以转述为完成证据 |
| `ent` 无文件 | 实测 0 生产文件 | 核对是否已改名/迁移；若确为残留命名，从本表移除而非补臆造文件 |
| 行号漂移 | 本表坐标为 HEAD `86fc8bbf3` 快照 | 施工前逐条复核；审计快照与实测并列，不择一覆盖 |
| cloud_agent_* 过大 | 238 文件 / 56,524 行 | 只按 B5 分片；不新设中间层接住编排；复用既有 task/canvas/generation 门面 |
| 双真相遗留 | 别名改了 app 实现还在，守卫不自动红 | 同 PR 删实现 + 收基线；专项批次结束前 bridge 清零 |
| 域包反向依赖 | 若新 Port 落点未分类或回 import app | `package_classification` / `layerViolation` 硬红，不可基线豁免 |
| 并发写集 | 其他 session 正在改 `web/**` 与 docs/design 其他文件 | 本批次只写 `backend/internal/<域>`、`service/aliases_*`、`cmd/server`、两份基线；前端文件一律不碰 |

---

## 8. 边界声明

1. 本文是登记与建议，未改生产代码、配置、测试、三份基线；未 add/commit/push。
2. 债务条目事实源是 [消费者迁移债务登记](capability-consumer-migration-debt-2026-12-09.md)，本文只做模块展开；不复制基线内容。
3. 所有坐标与计数为 HEAD `86fc8bbf3` 当前快照，需专项批次复核；「待核对」项不得据以推断完成度。
4. 本文不授权新开施工批次；实际排期由用户裁决。
