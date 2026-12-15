# 02 · 域包连接总图（Domain Connection Map）

> **读法**：本图先讲**旧实现里真实存在的依赖边**（证据：被拆的 414 个非测试 `.go` 的 import 声明 + 关键调用点），再讲**绿地里这些边应该怎么改向/改形**。旧箭头 ≠ 新架构的授权图。绿地的最终约束来自 PR13 圣经与 `backend/ARCHITECTURE.md` 的 G1–G7。

## 1. 测量口径（可复算）

- 取样：`_inventory/source-files.tsv` 的 414 个非测试 `.go`（`pr10@1b8377ae5` 只读快照），读取每个文件的 `import` 声明，保留以 `yingce/backend/` 开头的内部路径。
- 产物：`_inventory/import-edges.tsv`（`from` 域 / `import` / `edges` = 源文件→目标 import 的去重条数 / `files` 示例）；`_inventory/domain-importers.tsv`（全快照的非测试 `.go` 中，**范围外**哪些文件 import 了本域）。
- 这是**静态结构边**，不是调用次数、不是数据流证明。业务含义仍要回到 L1/L2 的坐标与源码；codegraph 用来查符号、依赖与引用。
- 不要把本表的数字误读为运行时权重；“59 条 provider→generation import”说的是旧代码的耦合面很宽。

### 1.1 范围域矩阵（旧实现，非测试 import 条数）

| from ↓ to → | channeladmin | logicalmodel | modelaccess | protocol | provider | generation | task | taskadapters | workbench | creationplatform |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| channeladmin | 6 | 1 | – | 11 | 4 | 14 | – | – | – | – |
| logicalmodel | – | – | – | 5 | – | 19 | 3 | – | – | – |
| modelaccess | – | 1 | – | – | – | – | – | – | – | – |
| protocol | – | – | – | – | – | – | – | – | – | – |
| provider | – | 2 | – | 19 | 20 | 59 | 2 | – | – | – |
| generation | – | – | – | 17 | – | 4 | – | – | – | – |
| task | – | 12 | – | 6 | 15 | 24 | 29 | – | 2 | 1 |
| taskadapters | – | 2 | – | 1 | 1 | 4 | 27 | – | – | – |
| workbench | – | – | – | – | – | – | – | – | – | 1 |
| creationplatform | – | 3 | – | – | 3 | 3 | 10 | – | 4 | 16 |

> “–”= 本范围内的非测试源码没有该 import；不代表运行时没有数据关系。`provider` 行的 4 是 `provider` 顶层+`provider/bailian` 1+`provider/text` 1 的合计；`task` 行的 `provider` 15 含 `provider/text` 5、`provider/legacymedia` 2、`provider/transport` 2；`generation` 24 含 `generation/polling` 2。

### 1.2 明显的旧依赖病灶：环

从矩阵可直接看出的环（**同一范围、非测试生产源码**）：

1. `logicalmodel → task`（3 条：`intent_input.go`、`runtime_attempts.go`、`runtime_billing_orders.go`）且 `task → logicalmodel`（12 条）。路由/尝试与任务控制面互相 import。
2. `task → provider`（15 条）且 `provider → task`（2 条：`provider/errors.go`、`videoprocessing/settlement.go`）。适配器与任务状态机互相知道。
3. `task → creationplatform`（1 条：`task/idempotency.go`）且 `creationplatform → task`（10 条，含 `task/application` 2 条）。**控制面还要引用要拆除的旧壳**。
4. `task → workbench`（2 条：`task/output.go`、`task/public_task.go`）、`workbench → creationplatform`（1 条：`workbench/tasks.go`）、`creationplatform → workbench`（4 条）→ `task → workbench → creationplatform → task` 三角环；`creationplatform ↔ workbench` 是 2 环。
5. `channeladmin → logicalmodel`（1 条：`channeladmin/adapters/adapters.go`）与 `modelaccess → logicalmodel` 是单向接入，但 `channeladmin` 同时 import `generation` 14 / `protocol` 11 / `provider` 4；**目录域反过来依赖执行/协议/运输域**，把目录、能力、运输搅在一起。

> 结论：旧结构不是干净的 DAG。绿地 G2 的“跨域只准 `→ 对方/api`”与 G3 的端口注入不能靠搬 import 实现；必须重新决定**谁拥有规则、谁只做翻译、谁只经契约**。

## 2. 旧连接的业务含义（每个域的出边 / 入边）

以下“出边”是旧代码的 import 事实；“为什么”以各域 L1 第 5 节与 L2 证据为准。

### 2.1 `channeladmin`（40 文件；新落点 `capability/channeladmin`）

- **出边**：`generation` 14（渠道模型的能力/参数格式校验与投影）、`protocol` 11（适配器/manifest 枚举、请求构造元数据）、`provider` 4（具体 provider 内置能力、bailian、text）、`logicalmodel` 1（`adapters/adapters.go`）。
- **范围外重要依赖**：`model` 34、`kernel` 28、`outbound` 6、`repository` 5、`providercatalog` 6、`audit` 3、`platform` 3、`analytics` 1、`auth` 1、`billing` 1、`plugincenter` 1。说明旧目录把 DTO、审计、外呼、仓储都拉进来了。
- **范围外入边（谁 import 它）**：54 个文件，主要是 `cmd/server/bootstrap`（27）、`internal/repository/adminstore`/`channelstore`、`internal/assets/adminstorage`、`handler/finance_ports.go`、`systeminfo/admin_ports.go`、`announcement/contracts.go` 等——旧装配/HTTP/管理端直接拿它的类型与函数。
- **业务连接**：渠道模型目录是“模型能力 + 价格档 + 渠道配置 + 调用日志 + 健康探测”的汇合点。绿地 `Directory / Admin / CallLogger` 是只读目录/管理写/脱敏调用日志三个面，**不应**继续把 provider 协议实现或生成校验的内部类型带进 `api`。

### 2.2 `logicalmodel` + `access/modelaccess`（39 + 9；新落点 `capability/logicalmodel`）

- **出边**：`generation` 19（模型能力/规格视图、图参投影、报价需要的规格）、`protocol` 5（覆盖/能力枚举）、`task` 3（route attempt 的 task 引用、意图输入、计费订单桥）；范围外 `model` 28、`billing` 10（价格/倍率/计费）、`kernel` 19、`task`(见上)、`providercatalog` 2、`logging` 1。
- **`modelaccess`（9 文件）**：`logicalmodel` 1（`model_access.go`）、`model` 6、`kernel` 4、`identity` 1、`authz` 1、`billing` 1。它是分组可见性/倍率/管理读写的入口，绿地把 groups 归 `logicalmodel/group` 等，不再让“access”成为单独命名域。
- **范围外入边**：`logicalmodel` 65 个 importer，重头是 `internal/canvas/agentadapter`（27）、`cmd/server/bootstrap`（19）、`internal/repo…modelstore`、drama/agent 的 model port；`modelaccess` 14 个，含 `canvas/agentadapter`（4）、`authz/taskprincipal`、`repository/accessstore`。
- **业务连接**：**渠道目录（channeladmin）→ 逻辑模型发布（不可变 Revision/路由/价格档）→ 路由选择 → 任务报价**。旧 `logicalmodel` 反向依赖 `task` 来拿尝试/计费载体，是绿地里应切断的点；`RouteAttempt` 是新 `logicalmodel/api` 自己的模型（PR13 spec §1.2）。
- **绿地推荐方向**：`capability/logicalmodel → capability/channeladmin/api`（只读 Directory，查可得渠道/模型/价档）+ `capability/billing/pricing` 的纯公式 + `capability/protocol/api` 的元数据形状（若必须）；**不 import `capability/task`**。`task → logicalmodel/api` 只走报价/路由契约。

### 2.3 `protocol`（27 文件；新落点 `capability/protocol`）

- **出边（范围内）**：**无**，而且 27 个非测试文件**只 import 标准库**（零 `yingce/backend/internal/...` 依赖）；核心价值就是纯翻译层——与圣经“纯翻译层，不持凭据/DB/计费/轮询租约”一致。
- **范围外入边**：30 个 importer；`cmd/server/bootstrap` 5、`canvas/agentadapter` 4、`plugincenter/application` 2、`analytics/recording` 2、`plugincenter/*`、`handler/plugin.go`、`payment/rpc.go`、`tools/workflow` 等。
- **业务连接**：`protocol` 定义 `Adapter`（Metadata/BuildCreate/ParseCreate/BuildPoll/ParsePoll/BuildCancel）与 facet/Registry/manifest，被 `generation`、`provider`、`task`（间接）、`channeladmin` 用来做**协议形状**。绿地里它是被下游 `→ protocol/api` 的叶，不反向 import 业务域。
- **注意**：旧 `provider` 还有 19 条 `→ protocol` import（好方向：adapter 实现 protocol），但 `generation` 17 条、`channeladmin` 11 条、`logicalmodel` 5 条、`task` 6 条也 import 它——新仓的跨域只能 import `capability/protocol/api`；`protocol` 里旧实现若引用了 `model`/`kernel` 之外东西要逐文件看 L2 的“病灶”节。

### 2.4 `provider`（76 文件；新落点 `capability/provider`）

- **出边**：`generation` 59（`provider` 顶层 + `generation/polling` 3）、`protocol` 19、`logicalmodel` 2、`task` 2；自身 `provider` 20（顶层↔text/bailian 等）。范围外 `model` 27、`kernel` 13、`outbound` 7、`assets` 2、`providercatalog` 2、`prompts` 1、`storage` 1、`tools/workflow` 1。`provider` 的 `text/`、`legacymedia/`、`videoprocessing/`、`bailian/`、`transport/` 都在同一个旧域里。
- **范围外入边**：42 个 importer；`cmd/server/bootstrap` 18、`canvas/agentadapter` 7、`agent/vision` 4、`agent/runtime`、`timeline/application`、`repository/taskstore` 等。
- **业务连接**：旧 provider 不只是“出站 HTTP 适配器”，它 import generation 59 条（生成规格/轮询/能力归一化）与 logicalmodel/task；video/legacymedia 与 execution/settlement 交叉。**这是旧结构最重的耦合点之一**。绿地 `capability/provider` 下按 `text/image/video/audio/transport` 分轴，只依赖 `protocol/api` + 中性 `Fetch` 端口（由 `assembly` 注入）；不依赖 `generation`/`task` 的内部实现。`provider/text/task.go` 的硬编码回退链在绿地删除，统一走 `protocol.Registry`（PR13 distilled/02 §四.3）。
- **旧→新映射**：旧 `text/` 的 vendor 适配实现对应新 `provider/text`；旧 `legacymedia/`、`videoprocessing/` 的媒体/视频能力在新 `provider/{image,video,audio}` 按能力轴拆；旧 `transport/` 对应新 `provider/transport`（中性 `Fetch`，`64MB`/`5m`/错误截断 `64KB`）。

### 2.5 `generation`（49 文件；新落点 `capability/generation`）

- **范围内出边**：仅 `protocol` 17 条（+自身 `generation/polling` 3、`imageop` 1）。范围外：`kernel` 24、`model` 16、`outbound` 4、`redact` 1。旧 generation 反而是依赖最干净的一个——只依赖协议形状、model DTO、基础设施。
- **范围外入边**：103 个 importer，重头 `canvas/agentadapter` 28、`cmd/server/bootstrap` 23、`tools/workflow` 10、`agent/context` 8、`agent/runlife` 4、`plugincenter`、`ark`、`ecommerceagent` 等；它是被众多消费域依赖的“规格/轮询内核”。
- **业务连接**：`generation` 负责**能力规格/匹配 → 冻结提交 → 轮询状态机/进度/终态**；`logicalmodel`、`channeladmin`、`provider`、`task` 都读它的规格或调用它。绿地的 `generation/api` 应暴露这些纯计算/状态机的契约；`task` 经它做 Preflight；`provider` 不应反向 import 它的内部实现。
- **绿地推荐方向**：`capability/task → capability/generation/api`；`capability/logicalmodel → generation/api`（规格读模型，不反向）；`capability/provider` 不依赖 `generation`（如果旧实现有共享的枚举，用 `protocol/api` 或自己的 api 表达）。`creationplatform/operation.go → generation/imageop` 的残余边随旧壳拆除归并到 generation。

### 2.6 `task`（91 文件；新落点 `capability/task`）+ `taskadapters`（34；新落点 `capability/taskadapters`）

- **范围出边**：`generation` 24、`provider` 15、`logicalmodel` 12、`protocol` 6、`workbench` 2、`creationplatform` 1；内部 `task` 29（含 application/runtime/canvasbinding 的自引）。范围外：`model` 67、`kernel` 32、`assets` 16、`identity` 13、`repository` 13、`platform` 4、`audit` 3、`authz` 2、`billing` 1、`redact` 3、`storage` 3、`transcode` 1、`canvas/commands` 9、`canvas/mediaversions` 3、`tools/workflow` 1、`analytics` 1 等。
- **taskadapters 出边**：`task` 27（其中 `task/application` 9、`task/runtime` 2）、`identity` 14（+ `identity/worker` 1）、`authz` 4、`generation` 4、`logicalmodel` 2、`protocol` 1、`provider` 1；范围外 `model` 22、`repository` 1、`kernel` 6。`taskadapters` **直接 import 旧 task 的 application 层**（9 条），这是旧耦合；绿地 `capability/taskadapters` 只允许依赖 `task/api`（和消费域 api），不得碰 `task` 的内部用例包。
- **范围外入边**：`task` 105 个 importer，重头 `cmd/server/bootstrap` 38、`canvas/agentadapter` 15、`repository/taskstore` 11、`canvas/application` 9、`project/application` 4、`timeline/application` 3、`taskcenter/service.go` 1……；`taskadapters` 22 个 importer（`bootstrap` 13、`canvas/agentadapter` 2、`ecommerceagent/application` 2、`taskstore` 2、`taskcenter/service.go` 1、`repo/taskstore` 等）。
- **业务连接（最重要）**：
  - 提交：`workbench`/其他消费方或 HTTP → `task` 控制面（授权 → Preflight：`generation` 规格 + `logicalmodel` 路由/报价 + `billing` 预留）→ 原子写 `tasks` + `task_control_bindings` + `task_idempotency` → worker 领取/租约。
  - 执行：`task` → `provider`/`protocol` 执行请求、→ `generation/polling` 轮询；取消/恢复/媒体恢复都经过 task 状态机。
  - 结果写回：`taskadapters`（canvas/drama/taskcenter/…的 TargetAuthorizer / ResultSink 等）接在 task 与消费域之间；旧 `taskadapters` 混入 `ecommerce`、`shortplay`、`task/application` 直接 import，绿地里旧消费域退役、适配器要瘦身。
  - `task ↔ workbench`、`task ↔ creationplatform` 的旧环见 §1.2；绿地里 `workbench` 只走 `capability/task/api` 提交（Batch 2B，`POST /api/workbench/tasks`），不再通过 `creationplatform`。
- **task 内部**：`task/application/` 44 文件是旧平台时代的大用例层（含 PlatformSubmission/worker/refund/传媒等）；新 `capability/task` 的子包规划（PR13 spec §2.1 + API）应把它收敛到 intake/execution/retry/store/view 等可测不变量子包。L2 中会逐文件点名哪些是已弃用的旧壳、哪些是仍需保留的行为。

### 2.7 `workbench`（8 文件；新落点 `modules/workbench`）

- **范围出边**：仅 `creationplatform` 1（`workbench/tasks.go`）；范围外 `model` 5、`kernel` 4、`repository` 2。**范围入边**：`task` 2（`output.go`/`public_task.go` 反引 workbench——又一个回边）、`creationplatform` 4；范围外 importer 8 个（`project/application` 3、`bootstrap` 1、`handler/workbench{,_ports}.go`、`cmd/server/domain_routes.go`、`assets/library` 1）。
- **业务连接**：旧 workbench 是工具目录/项目视图/批次任务提交，写入 `workbench_*` 表，经由 `creationplatform` 转给 task。绿地 `modules/workbench` 是垂直业务域（`catalog/batch/views/governance/store/surface/http`）：批次幂等键 `(user_id, batch_id, batch_index)` 落到自己的表，提交走 `capability/task/api`；**不再出现 `ecommerce` 标签、`RequireOwnedEcommerceProject`、`BusinessRef{Application:"ecommerce"}`**。`task → workbench` 的旧边绿地里应消除（task 不应知道垂直业务域）；由 workbench 单向消费 task。

### 2.8 `creationplatform`（41 文件；**待拆除**）

- **范围出边**：`task` 10（+ `task/application` 2）、`workbench` 4、`logicalmodel` 3、`generation` 3（+ `imageop` 1）、`provider` 3（`provider/text` 2）；自身 16。范围外：`model` 22、`kernel` 13、`repository` 5、`identity` 2、`assets` 2、`canvas/*` 各 1、`tools/workflow` 1、`analytics` 1、`platform` 3。
- **范围外入边**：39 个 importer；`canvas/agentadapter` 13、`bootstrap` 8、`canvas/application` 6、`handler/routes.go` + `handler/creation_platform.go` + `cmd/server/creation_http.go` 等 HTTP 路由、`drama/platform_submission.go`、`shortplay/service_image.go`、`canvas/platform_submission.go`、`service/aliases_creation_platform.go` 等。
- **业务连接**：它是旧系统的“中央协调壳”：`application/` 调 task 控制面、workbench、logicalmodel、generation、provider；`store/` 持有旧的平台提交/幂等记录；`operation.go`/`references.go`/`rules.go` 承担载荷/操作推导；`adapters/task_ports.go` 把 task 端口接进壳。**这就是所有环的枢纽**。
- **绿地**：不建该包。去向见 `L1/creationplatform.md` 与 PR13 decommission 文档：`SubmitForPrincipal`/幂等/快照→`task`；能力/载荷/操作/参考角色→`generation`；报价/账务→`billing`；批次与目录→`modules/workbench`；HTTP `/platform/v1`、`CreationRun`、`/api/creation-runs` 不建；`ecommerce`/`shortplay` 不迁（圣经总索引第三节）。旧 `gateway.go`/`facts.go`/`store` 等文件在 L2 要逐一点名“业务归谁 / 还是直接删”。

## 3. 绿地的目标连接（建议方向，不是对现状的声明）

> 约束来自 PR13 `docs/greenfield/04-slice2-w1bc-spec.md` 与 `backend/ARCHITECTURE.md` G1–G7：**跨域只允许 import 对方 `api/`（G2），`api/deps.go` 只由 `assembly`/同域 `module.go`/本域 `api` 引用（G3），没有全局 `Host`/后置注入（G4）。** 图里的箭头 = 允许/推荐的消费方向。

```text
                         ┌─────────────────────────────────────────────┐
                         │                    assembly                 │
                         │  slice1.go · slice2a · workbench.go（唯一组合根）│
                         └──────┬───────────┬───────────────┬──────────┘
                                │ 注入窄端口/构造   │               │
        ┌───────────────────────▼──┐    ┌───▼─────────────────┐     │
        │ capability/channeladmin  │    │ capability/task     │     │
        │ Directory/Admin/CallLog  │◄───┤ 控制面/快照/提交      │     │
        └──────────┬───────────────┘    └──┬─────┬─────┬──────┘     │
                   │ 只读目录              │     │     │ generation/api
                   ▼                       │     │     ▼             │
        ┌──────────────────────────┐       │     │  capability/generation
        │ capability/logicalmodel  │◄──────┘     │  (能力/冻结/轮询)
        │ catalog/routing/group/   │  报价/路由   │     │ protocol/api
        │ attempts/store/surface   │─────────────┘     ▼
        └──────────┬───────────────┘         capability/protocol (纯翻译契约)
                   │ billing/pricing（纯公式）
        ┌──────────▼───────────────┐
        │ capability/provider      │  text/image/video/audio/transport
        │ 仅 adapter + 中性 Fetch   │──► protocol/api, foundation/outbound
        └──────────────────────────┘

        modules/workbench ──► capability/task/api（提交/读快照）；governance 仅消费 audit/assets/policysettings 端口
        capability/taskadapters ──► capability/task/api（TargetAuthorizer / ResultSink 适配器，不持业务规则）
        foundation/*（纯类型/SSE 帧/出站/脱敏/错误类）◄── 所有域（只能向 foundation）
        cmd/server ──► assembly（唯一组装入口）
```

**四条要记牢的改向**：

1. **把“对 task 的反向依赖”从 logicalmodel / provider / workbench 拿掉**：任务状态与尝试状态的所有权归 task；路由尝试的模型归 logicalmodel 的契约；provider 只翻译/运输，不 import task 的结算/错误包内部。旧 `logicalmodel → task`、`provider → task`、`task → workbench` 全部不应出现在新 import 图里。
2. **provider 不再依赖 generation 的内部实现**（旧 59 条 import）：能力规格/校验归 generation，provider 只认 `protocol/api` 的形状与自己的四轴子包；需要共享枚举就在 `protocol/api`/`foundation` 中表达，不能为了少写类型而 import 对方内部。
3. **taskadapters 只做适配器**：只能依赖 `task/api` + 消费域 `api`；禁止再 import 旧 `task/application`、`task/runtime`（旧 11 条）。适配器持有的业务判断必须回到所属域。
4. **workbench 是唯一的垂直业务域样例**：`modules/workbench → capability/task/api`；不 import creationplatform、不 import 另一个 module；`task` 不知道 workbench。`creationplatform` 包从新图中**消失**，所有业务按 §2.8 归位。`ecommerce`、`shortplay` 不建。

**数据所有权（绿地表 ownership）与连接的对应**（摘自 PR13 spec；详细字段见各域 L1）：

- `channeladmin`：`model_channels`、`channel_models`、`channel_model_price_tiers`、`api_call_logs`（系统渠道、价档、脱敏调用日志）。
- `logicalmodel`：`logical_models`、`logical_model_revisions`、`logical_model_routes`、`logical_model_price_skus`、`route_attempts`、`user_groups`、`user_group_channels`。
- `task`：`tasks`、`task_control_bindings`、`task_idempotency`、`task_text_deltas`、`task_logs`（仅唯一幂等账本；不再有 `PlatformSubmission` 双表）。
- `workbench`：`workbench_tools`、`workbench_presets`、`workbench_submissions`（`(user_id,batch_id,batch_index)` 唯一）。
- `generation`：按 PR13 spec 可仅保留轻量缓存/无独立表（以最终迁移为准）；`protocol`/`provider`/`taskadapters` 无自有业务表。
- 跨域**不能**再用 `internal/model` 共享 DTO、`internal/repository` 穿透别的域；每个域用自己 `api` 类型 + 自己的 store；表间跨域关系不设 DB 外键（G6 / ownership.txt）。

**跨域入口对应的旧入口（用于回归对照）**：

| 新域 | 旧业务入口/代表符号（需回 L1/L2 核对） |
|---|---|
| task | `SubmitForPrincipal`、`QuoteTask`、`Snapshot`、`TypeForCapability`、worker 领取/续租/结果写回、取消/重试、media recovery |
| logicalmodel | 目录/Revision 发布、`Route` 选择、分组倍率、`RouteAttempt` 派发确认 |
| channeladmin | `Directory` 查渠道/模型/价档、`Admin` 管理写 + 审计、`CallLogger` 写脱敏日志、`ChannelConcurrencyLimit` 门面 |
| generation | 能力规格匹配（2.5%）、参考角色推导、冻结提交、轮询状态机 |
| provider/protocol | Adapter 的 Build/Parse 契约与每协议入参/出参、取消、错误分类、传输限制 |
| taskadapters | 消费域授权与结果写回适配（canvas/drama/taskcenter/worker 等旧实现） |
| workbench | 批次规则、同批同序幂等、工具/预设目录/视图 |

## 4. 未解 / 需交叉核对

- 本图只从**非测试源码 import**计算，测试文件对跨域的依赖未计入。旧 `cmd/server/bootstrap` 等装配层的大量 import 说明“旧装配把所有包直接绑在一起”；新装配需按 PR13 spec §2.3 的 `assembly/workbench.go` 一用例一文件、窄注入。
- 业务边“谁在什么时候调谁”的细节要看 L1 第 4 节的流程与 L2 的调用点；本图不是排程/事务图。
- `provider → generation` 的 59 条 import 中可能包含只为类型复用/历史迁移的引用；逐文件的“反思/落点”会区分“真实依赖要保留成端口”还是“只因旧代码放在一起”。主控会在收齐 L1/L2 后回填本节的冲突/修正。
- 未见到的 `legacy-main` 对照（它没有这些包）见 `00-scope-and-baseline.md §3.1`：不要把本图的包名/边说成 legacy-main 旧行为。
