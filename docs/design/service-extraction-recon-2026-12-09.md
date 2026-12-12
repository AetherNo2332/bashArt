# service 从 app 拆出：四路侦察报告（2026-12-09）

> **现状校正（2026-12-11）**：本文是 service 拆出的侦察快照，结论已被 step 18 兑现——`internal/service` 现直接别名到域包/能力包门面（`aliases_types.go`、`aliases_funcs.go`、`aliases_consts.go` 等 16 个文件），不再有 `app.X` 别名目标。
> 文中「app 生产文件 546 / target 546」「12-07 审计 624/625」「12-09 债务表 589」「剩余强绑定 377 个生产文件」全部是历史计数：`internal/app` 已删除，`app_shrink_baseline.json` 为 `target: 0`、`files: []`。
> 「service 是 handler 的稳定导入面、0 个 func 的纯别名层」这一定性仍然成立。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> **性质**：只读侦察汇总。**不改生产代码、不改任何基线、不迁消费者、不派发施工**。
> **证据基线**：HEAD `86fc8bbf3`，分支 `codex/local-changes-bundle-pr9`，工作区 `F:/Trae projects/open-ai-canvas-pr3`。取证用 Glob/Grep/Read + git，四路子 agent 并行、写域互不重叠。
> **并发边界**：工作区另有 `web/**`（i18n / canvas 懒加载）等未提交改动属其他 session，本文全程未读未写；其他 worktree 仅只读计数 bridge，未修改。
> **上游口径**：[app 拆空规划](app-composition-root-cutover-plan.md) B1–B5、[拆除与抽包顺序裁决](app-teardown-vs-extraction-ordering.md)、[消费者迁移债务登记](capability-consumer-migration-debt-2026-12-09.md)（`CM-BE-00/01/02`）、[架构守卫](../../AGENTS.md) §3。本文只补「service 这一层怎么先拆」的证据，不重开裁决、不重复维护债务表。
> **取证方式**：四路只读子 agent（service 别名层 / 组合根与端口范式 / 剩余强绑定模块 / 守卫与验收），结论由主 agent 抽样复核（HEAD、bridge 数、service 行数与 `app.` 数、app 生产文件数、两份 baseline target）。

---

## 0. 结论先行

| # | 结论 |
| --- | --- |
| 1 | 「拆 service」**不是**拆 `backend/internal/service/` 这 22 个文件。它是 handler 的稳定导入面、0 个 `func` 的纯别名层；真正的动作是把每条 `app.X` 别名的**目标**换成域包符号，再删掉 app 里的原实现。 |
| 2 | 阻塞点不是别名本身，而是 `backend/internal/app/service.go:41` 的 `Service` 结构体：它同时是宿主状态容器（mutex / wake channel / map / 缓存 / 协调器）和域实例容器；剩余主题直接访问 `s.repo`、`s.coordinator.Redis()`、`s.*Mu` 等，**只翻别名编译不过、语义也不对**。 |
| 3 | 当前 HEAD 实测 `service` 22 文件 / 849 行 / 0 `func` / **620** 处 `app.` / **700** 条别名（620 指向 app、80 已指向域包）；巨面是 `aliases_types.go:317:Service = app.Service`，被 138 个 handler 文件以 `service.Service` 引用 217 次。 |
| 4 | 用户转述的「前 9 步把 17 个 `*_bridge.go` 消到 0」**在当前可见代码里不成立**：HEAD `86fc8bbf3` 有 17 个生产 bridge，其他 worktree 16–18 个，没有一个是 0。这是另一条线上的进度陈述，不能作为本文证据基线，必须到对方工作树重取。 |
| 5 | 剩余强绑定主题合计 **377 个生产文件 / 88,230 行**：`cloud_agent_*` 238 文件 / 56,524 行是绝对大头；`ent` 无生产文件；其余 10 个主题均存在 `s.repo` 或宿主状态访问，**无一能只靠翻别名完成**。 |
| 6 | 守卫侧：app-shrink 基线 546/546、O3 基线 66/66 都卡在 target 上；`internal/service` 被当作门面全包检查（禁 `func`/计算初始化/新类型）；新增 app 门面文件会被 app-shrink 硬拦。迁移必须与基线删除/下调**同 PR**。 |
| 7 | 正确顺序是 **Port → 域包 → cmd 注入 → 翻别名 → 删 app 实现 → 收基线**，其中「翻别名」和「删实现/收基线」在同一提交。先翻别名会编译失败；翻了不删实现则守卫不会自动红，但会留下第二份真相。 |
| 8 | 已有可复用范式样本：`taskControlGrantor`（消费侧单方法 Port）、`task.TaskReadStore` + `ControlPlane`（能力侧仓储 Port）、`ark.Store` + `cmd/server/ark_store.go`（cmd 侧适配器，目标态）。 |

---

## 1. 三个被混为一谈的对象

| 对象 | 实际是什么 | 本文口径 |
| --- | --- | --- |
| `internal/service` | 22 个文件、849 行、0 个 `func` 声明、700 条别名；handler 唯一业务导入面 | **稳定导入面**，不是业务实现，不是组合根；终态别名直指域包或删除 |
| `app.Service` | `backend/internal/app/service.go:41-149` 的巨型结构体，约 110 字段；mutex/Once、wake channel、map、缓存、协调器、域实例混在一起 | **迁移债务宿主**，不是可复用底座；Port 化后宿主状态留守 cmd/app，业务规则随域包搬走 |
| 窄 Port | 消费侧或能力侧定义的接口（如 `taskControlGrantor`、`ark.Store`），签名不含 `*Service`/GORM/Redis | **解宿主的唯一手段**；实现放 cmd/server，由组合根注入 |

一句话：`service` 这一层只是「指针」，`app.Service` 是「被指的那坨状态」，Port 是「把指针拆细」的工具。把指针改名不叫拆包。

### 1.1 补充：底层 service 已有独立模块，不需要另建（2026-12-09 追问）

针对「有些 service 是否适合作为项目底层本身的 service 单独成模块」的追问，结论是：**这类模块仓库里已经存在，而且分两层；`internal/service` 本身不该成为它**。

| 层 | 包（`backend/internal/architecture/package_roles.go:35-55`） | 现状 | 是否需要 Port |
| --- | --- | --- | --- |
| `foundation`（纯底座） | `apierr`/`kernel`/`outbound`/`config`/`protocol`/`storage`/`observability`/`logging`/`retrypolicy` 等 14 个 | 纯函数已抽走，`app/` 只剩薄壳（`app/outbound_alias.go`、`app/error_codes.go`、`app/errors.go` 全是 `= X` 或单 return 转发） | ❌ 零 Port，别名直指即可 |
| `capability`（平台级能力） | `auth`/`sms`/`skills`/`prompts`/`tools`/`generation`/`payment`/`billing`/`providercatalog`/`canvas` 等约 30 个 | 已是独立包、各有 `New()`；病在 `app/service.go:271-282` 用 `xxxHost{svc}` 包装注入宿主 | ⚠️ 去 wrapper + cmd 注入 |
| `business_domain`（业务域） | `drama`/`ecommerce`/`project`/`platform`/`shortplay` 等 | 真业务编排，不属于底层 | ✅ 必须 Port |

证据：`aliases_funcs.go:24,26-28` 的 `DecodeModelCapabilityConfig`/`Default*` 已改指 `generation`，`aliases_types.go` 多处已改指 `channeladmin`/`ark`/`drama`——这 80 条就是「别名直指底层模块」的成品样本，是 620 条待迁的模板。

**反模式警告**：把 `internal/service` 做成能持有实例、能初始化的「底层 service 模块」会撞 `responsibilities.go:19-56`（全包禁 `func`/计算初始化/新类型），并把 handler 门面变成第二组合根，与 app 拆空方向相反。`service` 终态是**指向**这些底层模块的别名，不是底层模块本身。

---

## 2. service 别名层实测

### 2.1 规模与口径漂移

| 指标 | 当前 HEAD `86fc8bbf3` | 历史口径 | 差异解释 |
| --- | ---: | --- | --- |
| 生产文件 | 22 | 22 | 一致 |
| 总行数 | 849 | 827（12-05 快照） | +22 行；期间新增别名文件/条目 |
| `func` 声明 | 0 | 0 | 一致，符合门面规则 |
| `app.` 引用 | **620** | 686 / 652 / 621 | `621 → 620` 由 `b31bd68cb` 删除 `CreationPlatformFor` 解释：`aliases_creation_platform.go:8`；更早的 686/652 属不同快照 |
| 别名总数 | **700** = app 620 + 域包 80 | 679（12-05 快照） | 口径不同：当前把 `type` / 分组 `var` / 显式 `var` 都计入，共 +9 |
| `grep -hE '= *app\.'` | 619 | — | 与 620 差 1 是正则口径（不覆盖某类声明），不择一覆盖 |

取证命令（在仓库根执行）：

```bash
find backend/internal/service -name '*.go' | wc -l
wc -l backend/internal/service/*.go | tail -1
grep -RInE '^func ' backend/internal/service | wc -l
grep -Rho 'app\.' backend/internal/service | wc -l
grep -hE '= *app\.' backend/internal/service/aliases_*.go | wc -l
```

### 2.2 已指向域包的 80 条（可复用的成功样本）

| 目标域包 | 条数 | 证据 |
| --- | ---: | --- |
| drama | 30 | `aliases_drama.go:10-30` |
| generation | 17 | `aliases_types.go:197-201,221,233,374-375,409-412`；`aliases_funcs.go:24,26-28` |
| shortplay | 11 | `aliases_shortplay.go:8-18` |
| channeladmin | 11 | `aliases_types.go:45,49-51,75,77,135-136,139,144-145` |
| ark | 5 | `aliases_types.go:96-100` |
| model | 4 | `aliases_feedback.go:9-12` |
| tools / repository | 2 | `aliases_agent_tool_catalog.go:8`；`aliases_feedback.go:17` |

这 80 条证明「翻别名」的机制本身是通的；卡住的是剩下 620 条背后的宿主状态。

### 2.3 仍指向 app 的 620 条分布

| 文件 | 条数 | 文件 | 条数 |
| --- | ---: | --- | ---: |
| `aliases_types.go` | 374 | `aliases_consts.go` | 87 |
| `aliases_funcs.go` | 61 | `aliases_agent.go` | 26 |
| `aliases_agent_memory.go` | 13 | `aliases_pose_library.go` | 12 |
| `aliases_profile.go` / `login_logs.go` / `message_queue.go` | 各 6 | `aliases_canvas_realtime.go` / `aliases_drama.go` / `aliases_referral.go` / `aliases_notifications.go` | 各 4 |
| 其余 6 个文件 | 各 1–3 | — | — |

按符号名主题词（计数重叠）：agent 125 / canvas 93 / admin 89 / resource 76 / model 74 / payment 51 / task 16 / ecommerce 15 / drama 5。

### 2.4 handler 消费形态与巨面

| 指标 | 实测 | 证据 |
| --- | ---: | --- |
| `service.Service` 引用 | 217 次 / 138 个 handler 文件 | `aliases_types.go:317:Service = app.Service` |
| `svc.X(` 方法调用 | 843 次 / 156 文件 | Top：`Close` 21 文件/22 次、`RequireAdmin` 11/16、`StartWorker`/`StopWorker` 7/7 |
| `service.` 类型引用 | 588 | 另：常量 78、var 调用 166（含 `New` 43）、var 值 2 |
| 构造入口 | `aliases_funcs.go:44:New = app.New`，43 处 / 39 文件 | handler 经此拿到整个宿主，是巨面根源 |

代表坐标：`handler/admin_agent_skill_defaults.go:11`、`handler/admin_login_log_routes.go:34`、`handler/agent_platform_http_test.go:48`。

**判读**：`service.Service` 一条别名就暴露了整个宿主。只要它还在，handler 就能绕过任何域包门面直接摸到 `app.Service` 的全部字段。因此「service 拆分」的实质是**先把巨面切成按能力的窄端口，再逐条翻别名**；这与 [CM-BE-02](capability-consumer-migration-debt-2026-12-09.md) 的「handler 换窄端口」是同一件事的两侧。

---

## 3. 组合根与宿主状态实测

### 3.1 调用链（当前真实现状）

```
main.go:42:run
  └─ main.go:78:newAppService(repo, dataDir)
       └─ cmd/server/media_ingest.go:12-16:service.New + ConfigureMediaIngestor
            └─ app/service.go:203:New → :248:newService（装配全在后者）
                 ├─ :249-253 Coordinator / RealtimeHub / 变更通知
                 ├─ :254-260 plugin / payment
                 ├─ :261-263 Service 字面量与 map/channel 初始化
                 ├─ :264-269 quota 回调 + 5 个 task 协调器
                 ├─ :270 GenerationEngine() → generation_engine.go:8-15 懒构造
                 ├─ :271-282 域实例注入
                 └─ :284 CanvasCommandServices()
  └─ main.go:92,170-184:prepareTaskServices
       ├─ :174 ConfigureArkStore(newArkStore(repo))
       ├─ :180 SetTaskWorkerDelivery
       ├─ :181 SetTaskControl(taskRuntime.Control)
       └─ :182 handler.ConfigureTaskCenter(taskRuntime.Center)
```

`cmd/server` 共 8 个 `.go`（5 生产 + 3 测试），不是历史文档说的 7 个：`ark_store.go`、`main.go`、`media_ingest.go`、`system_status.go`、`task_runtime.go` 为生产文件。

### 3.2 `app.Service` 字段分类（`service.go:41-149`）

| 组 | 代表字段 | 归属判定 |
| --- | --- | --- |
| 同步原语 | `:43:generationOnce`、`:46:cancelMu`、`:51:storageMu`、`:80:routeCatalogMu`、`:108:agentSkillDefaultsMu` | 留宿主 |
| 唤醒通道/工作集 | `:54:taskDispatcherWake`、`:56:agentConflictStreak`、`:59:activeCancels`、`:60:pendingStorage`、`:109:agentToolWake` | 留宿主 |
| 缓存/路由版本 | `:62:storageStatusCache`、`:82:routeCatalog`、`:87:routeHealthBlocked`、`:91-94:*ReadCache`、`:135:modelAvailabilityCache` | 留宿主（或改由 Port 读取） |
| 协调器/事务宿主 | `:44:repo`、`:63:coordinator`、`:65-69:task*Coordinator`、`:74:taskControl`、`:89:updateManager`、`:120-122:canvasResultSink/Router` | 留宿主；`:74` 已是单方法窄端口 |
| 测试/运行钩子 | `:50:billingAutoRefund`、`:118-119:canvasCommandMode/Err`、`:140-144:drama*Hook/Runner` | 留宿主 |
| 域实例 | `:97:skills`…`:105:workbench`、`:116:canvasCommands`、`:123-124:observability*`、`:132:providerCatalog` | 多数在 `newService` 用 `xxxHost{svc}` 包装（`:273-277`），仍是**宿主绑定域实例**，不是纯域对象 |

**唯一显式窄端口字段**是 `:74:taskControl taskControlGrantor`。这说明范式已被验证，但尚未推广。

### 3.3 三个真实 Port 样本

| 样本 | Port 定义 | 实现/注入 | 判读 |
| --- | --- | --- | --- |
| `taskControlGrantor` | `app/canvas_task_submitter.go:25-27`，单方法 `GrantForTarget` | `task/control_binding.go:85` 实现；`cmd/server/main.go:181:SetTaskControl` 注入；nil 时 fail-closed | **消费侧定义**的范本，app 只需一个方法，不摸 coordinator/repo |
| `task.TaskReadStore` / `ControlPlane` | `task/store.go:24-30`、`:35-39`；`task/contract.go:229-236`（只收 `identity.Principal`） | `*repository.Repository` 结构化满足（`store.go:5-8` 明确不 import repository）；`task/service.go:13-19:New(repo)` | **能力侧定义**，owner 过滤与回填留 task 域 |
| `ark.Store` | `ark/service.go:27` | `cmd/server/ark_store.go:14-22`（`var _ ark.Store` 断言）+ `:24-38` 错误哨兵映射；`main.go:174` 直装 | **目标态**：仓储/GORM 留在 cmd，app 不参与 |

对照：`canvas.Host`（`canvas/host.go:14-27`，13 个宿主方法）由 `app/canvas_bridge.go:44:canvasHost` 实现、`generation.Deps`（`generation/deps.go:76-88`，聚合 8 端口）由 `app/generation_bridge.go:16-28` 实现——**Port 已在能力侧，但注入点还在 app**，属过渡态。

### 3.4 「17 个 bridge → 0」取证结果

当前 HEAD 生产 `backend/internal/app/*_bridge.go` **恰好 17 个**：

`auth` / `canvas` / `canvas_events` / `cloud_agent_canvas_shell` / `cloud_agent_pi` / `generation` / `generation_registry` / `inspiration_feed` / `notifications` / `platform` / `pose_library` / `prompts` / `skill_curation` / `skills` / `submap_preset` / `tools` / `workbench`。

其他可见 worktree 计数：

| worktree | HEAD | bridge 数 |
| --- | --- | ---: |
| `replay-4ai-base` | `d2a9b092a` | 17 |
| `codex/w1-generation-ark` | `6485fee33` | 18 |
| `codex/w3-channel-admin` | `c3f94cea9` | 18 |
| `migrate-4ai-capability` / `fullcore` | `782e8117d` | 16 |
| `codex/assets-access-split` | `cfdb876f0` | 17 |

**结论**：没有任何可见 worktree 达到 0。用户转述的「17→0」可能是另一条未合入/未可见的工作树进度，或把「前 9 步计划消化」记成了已完成。[消费者迁移债务登记](capability-consumer-migration-debt-2026-12-09.md) §5.3 只规定「专项批次结束前所有桥必须清零」，是规则而非完成证据。写施工计划时必须先在目标分支重取 `ls backend/internal/app/*_bridge.go | wc -l`。

现存 bridge 形态不一：纯别名+单 return（`skill_curation_bridge.go:8-16`，16 行）、兼容门面（`agentcontext/compat.go`、`agentmemory/compat.go`）、真实 host 适配器（`canvas_bridge.go:21-42` + `:44`）、Engine 构造适配（`generation_bridge.go:16-28`，`generation.NewEngine` 生产调用在 `:18`）。注意 [app 拆空规划](app-composition-root-cutover-plan.md):91 记「`NewEngine` 生产调用 0」已与当前 `:18` 矛盾，属历史快照。

---

## 4. 剩余强绑定主题实测

总量：**377 个生产文件 / 88,230 行**；`ent` 无生产文件；除 `ent` 外每个主题都有 `s.repo` 或宿主状态/锁/协调器访问。

| 主题 | 文件数 | 行数 | `s.<lower>` 访问 | 基础设施命中文件 | 代表坐标 |
| --- | ---: | ---: | ---: | ---: | --- |
| ecommerce | 24 | 5,182 | 234 | 20 | `ecommerce.go:24:s.repo.Transaction` |
| agent_task | 1 | 23 | 1 | 1 | `agent_task_admission.go:15:s.repo.TaskForUser` |
| channel | 13 | 1,778 | 60 | 6 | `channel_models.go:74:s.repo.SyncChannelModelNames` |
| admin | 13 | 2,691 | 175 | 8 | `admin_system_performance.go:108:s.coordinator.Redis` |
| model | 10 | 3,592 | 152 | 5 | `model_router.go:92:s.coordinator.HasRedis` |
| payment | 9 | 1,517 | 151 | 7 | `payment.go:130:s.repo.PaymentOrderByIdempotency` |
| cloud_agent_* | 238 | 56,524 | 819 | 122 | `cloud_agent_canvas_cli.go:209:s.repo.MutateCloudAgent` |
| provider | 35 | 6,569 | 157 | 12 | `provider.go:37:s.generationEngine` |
| drama | 25 | 8,370 | 522 | 23 | `drama_actions.go:243:*gorm.DB` |
| resource | 9 | 1,984 | 192 | 7 | `resource.go:23:s.repo.Resources` |
| ent | 0 | 0 | 0 | 0 | 无生产文件 |

基础设施命中分型：`db.Transaction` 字面量 0；`*gorm.DB` 仅 drama 2 文件；`redis` 仅 admin/model/provider；主要是 `repo.` / `Repository`。

代表强绑定样本与分类见 [模块拆分债务清单](service-extraction-module-debt-2026-12-09.md) §2。耦合热点：`channel` 被调约 50 次最高（admin→channel 24、model→channel 17、provider→channel 6），其次 resource 10、cloud_agent 9、model 8；`s.repo` 访问 drama 270 / cloud_agent 248 / ecommerce 87。

---

## 5. 守卫实测

| 守卫 | 规则 | 证据 | 失败条件 |
| --- | --- | --- | --- |
| app-shrink | 只看生产文件清单；新增未登记 `.go` 或超 target 硬红；删文件/目标过松仅告警；基线只能删条目/降 target | `architecture/app_shrink.go:141-178,209-264,278-313` | `app_shrink_file_new` |
| service 门面 | 全包禁 `func`/`init`/计算初始化/新类型，只允许别名、常量、直接再导出 | `architecture/responsibilities.go:19-56,92-118`；负例 `:45-63` | 责任规则违规 |
| facadeFiles | 精确路径登记；当前仅 `internal/app/cloud_agent_memory_document_api.go` | `responsibilities.go:9-27`；`app_shrink.go:226-233` | 新增 app 门面文件即使登记也会被 app-shrink 拦，须复用基线内已有路径 |
| package_roles | 新顶层包未分类即红、不可豁免；子包继承角色 | `package_roles.go:28-103`；`check.go:141-158` | `package_classification` |
| O3 | 未登记 import / stale allowance / 超 target 硬红；新增、抬高、删 target 也红 | `check.go:231-297,348-369`；`target.go:49-95,100-117` | `capability_dependency_stale` 等 |
| 依赖方向 | handler 不得 import app/repository/database/GORM/SQL；repository/域包不得回头 import handler/service/app；model 不 import 上层 | `check.go:135-158,539-563`；`responsibilities.go:149-163` | `layerViolation`，不可基线豁免 |

当前基线：`app_shrink_baseline.json` files=546 / target=546；`capability_dependency_baseline.json` allowances=66 / target=66；O3 中涉及 `/service/` 或 `/app/` 的条目 **0** 条（O3 只扫 capability/agent 源，service/app 角色不在扫描源内）。

**关键判定**：架构守卫是 AST 扫描、不做类型检查（`check.go:1-5`）。

- 只翻别名且 `domain.X` 不存在 → 守卫未必红，但 `go build`/`go test` 编译失败。
- 别名形态必须是 `type X = domain.X` / 合法常量/直接再导出；写成 `var x = domain.New()` 或 `func X()` 即红。
- app 原文件删了、别名没改 → 编译失败；app-shrink 给 stale 告警，删基线条目后消除。
- 别名改了、app 原实现还在 → 守卫不会因「重复遗留实现」自动红；若同时删了基线条目但文件仍在 → `app_shrink_file_new` 红；文件变短但 `baseline.json` 未降 → `stale_baseline` 红。
- 若目标域包 import business_domain/agent/repository，会产生新 O3 违例，不能加基线，只能改依赖。

---

## 6. 与既有文档的关系与矛盾消解

| 事项 | 既有说法 | 本次实测 | 处理 |
| --- | --- | --- | --- |
| `generation.NewEngine` 生产调用 | `app-composition-root-cutover-plan.md:91` 记 0 | `app/generation_bridge.go:18` 有 1 处 | 历史快照；施工前在目标分支重取 |
| `main.go:78` 装配 | 同文档 `:28,59` 记 `service.New(repo,dataDir)` | 当前是 `newAppService(repo,dataDir)`，间接调用 `service.New` | 历史快照 |
| app 生产文件 | 12-07 审计 624/625，12-09 债务表 589 | 546，target 546（历史计数；2026-12-11 现为 target 0 / files []） | 并列登记，不改写审计结论 |
| service `app.` 数 | 686 / 652 / 621 | 620（另一正则 619） | 口径漂移，全部保留 |
| bridge 数 | 用户转述「17→0」 | HEAD 17，可见 worktree 16–18 | **待对方工作树核对**，不作为本文基线 |
| 「22 文件」 | 12-09 债务表有时指债务条目 | service 生产文件确为 22 | 同数字不同语义，勿混用 |

**去重纪律**：分工见 [施工手册](service-extraction-host-port-playbook-2026-12-09.md)（怎么做）与 [模块债务清单](service-extraction-module-debt-2026-12-09.md)（哪些先做）。债务条目与基线 ID 仍以 [消费者迁移债务登记](capability-consumer-migration-debt-2026-12-09.md) 为唯一事实源，本文只按 `CM-BE-00/01/02` 交叉引用。

---

## 7. 边界声明

1. 本文是侦察汇总，不改生产代码、配置、测试、三份基线或 `AGENTS.md`；未 add/commit/push。
2. 四路子 agent 均只读，写域互不重叠；主 agent 对 HEAD、bridge 数、service 规模、app 文件数、两份 baseline 做了独立复核。
3. 其他主题的行号与计数均为 HEAD `86fc8bbf3` 当前快照；施工前必须在目标分支复核。
4. 「17→0」「ent」等无法在当前代码证实的陈述一律标「待核对」，未据以推断完成度。
