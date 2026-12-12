# 专题 D · 业务域拆包、消费侧 Wiring 与 Task 控制面收尾施工方案

> **现状校正（2026-12-11）**：本文是专题 D 的施工方案，「截至 `c231578e6`，`backend/internal/app` 仍存留 624 个生产文件」是 2026-12-08 快照。
> `internal/app` 已于 step 18（`9aada8da2`）删除；文中「app 文件预留映射口 / app 分片」的验证手段随之失效。
> 拆包结论已落地：业务域现为 11 个包 / 730 个生产文件（`canvas`、`drama`、`shortplay`、`ecommerce*`、`project`、`creationplatform`、`platform`、`canvascommand`），能力包 43 个 / 700 文件。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 日期：2026-12-08
> 分支：`codex/phase2-o3-de`（基线 `c231578e6`）
> 前置依赖：**O3 能力包依赖方向守卫（Stage 0）合入后执行**
> 上游依据：[task-control-plane-cutover-closeout-2026-12-07.md](./task-control-plane-cutover-closeout-2026-12-07.md)、[agent-cloudagent-capability-split-audit-2026-12-07.md](./agent-cloudagent-capability-split-audit-2026-12-07.md) §11–§12

---

## 1. 范围与定位

波 A / B / C 已完成通用能力（`billing`、`ark`、`tools`、`provider`、`agentcontext`、`agentmemory`、`agentprofiles` 等）与 `task` 控制面 `canvas` 段的 0→1 闭环；截至 `c231578e6`，`backend/internal/app` 仍存留 **624**（历史值；该目录已于 step 18 删除）个生产 `.go` 文件，其中三大垂直业务域与创作/项目域文件及消费侧胶水占比如下：

| 专题切片 | 涉及 `internal/app` 存量 | 目标核心域包（已建 / 待建） | 相关 `taskadapters` | 相关 `internal/service` 别名 |
| --- | --- | --- | --- | --- |
| **D0 · `task` 收尾** | `app/task*` (21 生产文件) + `app/canvas*` (10) | `internal/task`、`internal/taskcenter`、`internal/canvas`（123 生产文件）、`internal/canvascommand`（6） | `taskadapters/canvas` | `aliases_canvas_realtime.go` (4) |
| **D1 · `drama`** | `app/drama*` (30 生产文件，9,274 行) | **新建 `internal/drama`**（须在 `package_roles.go` 注册为 `business_domain`） | `taskadapters/drama` | `aliases_drama.go` (24) |
| **D2 · `shortplay`** | `app/shortplay*` (14 生产文件，4,011 行) | `internal/shortplay`（已有 12 生产文件，补齐应用编排与契约） | `taskadapters/shortplay` | `aliases_shortplay.go` (11) |
| **D3 · `ecommerce`** | `app/ecommerce*` (52 生产文件，9,855 行) | `internal/ecommerceagent` (26)、`ecommercecatalog` (3)、`ecommerceknowledge` (2)、`ecommerceskills` (6) | `taskadapters/ecommerce` | `ecommerce_agent_errors.go` (1) |
| **D4 · `creation` + `project`** | `app/creation*` (10 生产文件，2,907 行) + `app/project*` (10 生产文件，4,241 行) | `internal/creationplatform`（已有 4 生产文件）+ 按项目归属评估 `internal/platform` / `internal/drama` / `internal/project` | 复用对应目标域 adapter | `aliases_creation_platform.go` (2) |
| **D5 · 通用消费侧 Wiring** | 其余散落域胶水（`pose`/`inspiration`/`skill`/`feedback`/`notifications`/`login_logs`/`profile`/`referral` 等） | 已存在领域包：`poselibrary`、`inspirations`、`skills`、`platform`、`identity`、`generation`、`workflow` | — | `aliases_{pose_library,inspiration_feed,skill_curation,feedback,notifications,login_logs,profile,referral}.go` 等 |

> [!IMPORTANT]
> 本专题坚持 **`refactor-playbook` P3 落点原则**：只抽“真实存在多域/多端复用，或本身即独立产品子系统（如 `drama`/`shortplay`/`ecommerce*`）”的代码；不按前缀机械 1:1 建包。同时遵守 O3（业务域只能单向依赖 `capability` / `agent` / `foundation`，不得形成环形回引）。
> **F1 口径更新（2026-12-09）**：旧 F1 的“工具平台超集、`TOOL_SCHEMA.json` 唯一事实源”已被 [域级裁决](./domain-level-tool-schema-variants-2026-12-09.md) 取代——平台全集不存在，改为每业务域一份 tool 全集、域下事务按域选级、允许域级 schema 变体。`drama`/`ecommerce*` 等域拆包时，tool 全集与 schema 变体声明归各自域包；通用注册 / 编译机制仍归 `internal/agent/`，O3 方向不变。tool 体系改造是后续独立施工批次，本专题不据此改代码。

---

## 2. D0 · Task 控制面闭环收尾与遗留债务清零

承接 [task-control-plane-cutover-closeout-2026-12-07.md](./task-control-plane-cutover-closeout-2026-12-07.md) 明确移交的开放债务：

1. **`TASK-CONTROL-WIRING-01`（剩余四域接入 `task_control_bindings`）**：
   - 将 `drama`、`shortplay`、`ecommerce`（及专题 E 收口 `cloud agent` 触发路径）的任务提交路径统一改为：**单事务内同时写入 `tasks` + `task_control_bindings`**，强制携带 `identity.TaskPrincipal(userID)` 与 `GrantForTarget` / `NewControlBinding`，彻底消除仅靠传统轮询表而不进 `ControlService` 的旁路提交。
2. **`TASK-DELIVERY-01`（生产领取切换至 `ControlService.ClaimNext`）**：
   - 现状：生产 worker 领取仍走旧 `ClaimNextTask + FenceClaimed`；`ControlService.ClaimNext` 与 `ClaimNextControlTask`（`EXISTS` 跳过无 binding 遗留行）已具备但未替代生产入口。
   - 改造：保留双轨灰度周期或按 consumer 开关切换到 `ControlService.ClaimNext`，确保每条带 binding 的任务都走统一 `SinkRouter` 投递终态；待存量旧任务排空后移除旧领取逻辑。
3. **`TASK-WORKER-GRANT-01`（Task Grant 生产签发与轮换装配）**：
   - 现状：`Workers` 为 nil 时 `ClaimNext` fail closed，且尚未装配真实 worker grant 的签发与密钥轮换。
   - 改造：在 `cmd/server` 与内部 worker 启动器中补齐 `identity/worker` 的 `task.*` 签名 grant 签发/刷新与配置校验（fail-closed 前提下提供明确的本地/集成环境装配入口，避免盲目复用 Agent 内部 token）。
4. **`ID-08 materializer` / `T1B-STORYBOARD-01` / `T1B-PREVIS-01` / `ADAPTER-01` / `TASK-COMPOSEROOT-02`**：
   - 清点 `internal/task/canvasbinding` 中直接依赖 `canvas/commands`、`canvas/mediaversions` 与 `repository` 的物化器（构成 O3 `capability_dependency_baseline.json` 中 `task` 系 39 条存量违例的主要来源）。
   - **归位原则**：`task` 核心仅定义 `ControlTaskSink` / `MaterializerPort` 与通用生命周期；`canvasbinding/materializer.go` 及分镜/预演相关物化动作收归 `internal/canvas`（或 `internal/taskadapters/canvas` 经由 `cmd/server` 注册到 `SinkRouter`），与 `app/task*`（21 文件）一并消减。
   - `ADAPTER-01`：对 `drama`、`shortplay`、`ecommerce` 消费点逐一收紧为显式强类型 Port，消除宽松 map/可选 nil 回退。
   - `TASK-COMPOSEROOT-02`：所有 `ControlService` 与 `SinkRouter` 的装配收口至 `cmd/server` 组合根。

---

## 3. D1–D4 · 垂直业务域拆包设计

### 3.1 D1 · `drama` 域（新建 `backend/internal/drama/`）

- **现状**：`internal/app/drama*.go` 共 30 个生产文件（9,274 行）；`internal/taskadapters/drama` 已存在；`internal/service/aliases_drama.go` 持有 24 处 `app.` 类型/函数转发。
- **切分步骤**：
  1. **Coordinator 先注册包角色**：在 `backend/internal/architecture/package_roles.go` 注册 `"drama": "business_domain"`（同步决定若存在可跨文件拆包，严禁在无注册的情况下提交新包）。
  2. **按职责拆子文件而非巨型单文件**（严守 600 行 / 120 行函数 / 圈复杂度 ≤ 20 门禁）：
     - 项目/剧集与分集领域模型、状态机（先纯规则，不带 `repository`）
     - 分镜 / 角色 / 场景 / 预演资产与编排规则
     - 窄 Store Port（`Store` / `Tx` 接口）与任务触发 Port（调用 `task` 控制面提交，符合 O3）
  3. **Task 闭环**：接通 `taskadapters/drama` 的 `authorizer` / `materializer` / `sink`，完成 `drama` 段的 `TASK-CONTROL-WIRING-01`。
  4. **切换与删旧**：`internal/service/aliases_drama.go` 与 `internal/handler/drama*.go` 改指 `internal/drama`，待全仓库零引用 `app.Drama*` 后一次性删除对应 `app/drama*.go` 并同步扣减 `app_shrink_baseline.json`。

### 3.2 D2 · `shortplay` 域（补全 `backend/internal/shortplay/`）

- **现状**：`internal/shortplay` 已有 12 个生产文件，`internal/taskadapters/shortplay` 已存在，`internal/app/shortplay*.go` 仍余 14 个生产文件（4,011 行），`service/aliases_shortplay.go` 有 11 处 `app.` 引用。
- **切分步骤**：
  1. 盘点 `app/shortplay*.go` 中剩余的编排与存储胶水，凡属短剧领域状态流转、资产衍生与任务参数组装的，全部下沉至 `internal/shortplay`（通过窄 Store / Billing / Task / Storage 接口解耦 `repository`）。
  2. 接通 `taskadapters/shortplay` 到 `ControlService` 与 `SinkRouter`（完成 `shortplay` 段 `TASK-CONTROL-WIRING-01`）。
  3. 切换 `handler` 与 `service/aliases_shortplay.go`，删除 `app/shortplay*.go` 并扣减 `app_shrink_baseline.json`。

### 3.3 D3 · `ecommerce` 域（收敛至既有 `ecommerce*` 包族）

- **现状**：已有 `ecommerceagent` (26)、`ecommercecatalog` (3)、`ecommerceknowledge` (2)、`ecommerceskills` (6) 四个领域包及 `taskadapters/ecommerce`；但 `internal/app/ecommerce*.go` 仍有 52 个生产文件（9,855 行）—— 是专题 D 体量最大块。
- **架构约束（防重复、防环形）**：
  - 依据 `package_roles.go` 现有清单，这 4 个包统一标为 `business_domain`。
  - 先画清四包依赖单向关系：`ecommercecatalog` / `ecommerceknowledge` / `ecommerceskills`（领域知识/商品/技能定义）← 被 `ecommerceagent` 消费；**禁止底层目录包反向 `import ecommerceagent`**。
  - 对照 `52` 个 `app/ecommerce*.go` 文件做前置分类（复用阶段检查清单）：
    - 属商品/知识库/技能 CRUD 与检索规则 → 分别入 `ecommercecatalog` / `ecommerceknowledge` / `ecommerceskills`。
    - 属电商 Agent 运行与任务工作流编排 → 通用调度/Pi/工具能力对齐 **F1 / 专题 E `internal/agent`**；纯电商业务 Prompt、商品选品策略与报告生成入 `ecommerceagent`（禁止将纯通用 Agent 调度重新写一遍）。
    - 接通 `taskadapters/ecommerce` 的 `TASK-CONTROL-WIRING-01`。
  - 完成 `service/ecommerce_agent_errors.go` 与 `handler/ecommerce*.go` 切指针，批删 `app/ecommerce*.go`。

### 3.4 D4 · `creation` + `project` 域（`creationplatform` 收口 + `logicalmodel` 前置解耦）

- **现状**：`app/creation*` 10 文件（2,907 行）、`app/project*` 10 文件（4,241 行）；`internal/creationplatform` 已有 4 文件；`service/aliases_creation_platform.go` 有 2 处 `app.` 引用。
- **关键依赖清障（已在实测中锁定）**：
  - `internal/logicalmodel/quote.go:11,432,529` 导入 `creationplatform` 并调用 `cp.DeriveImageOperation(intent.Inputs["image"])`。
  - 在 O3 规则下，`logicalmodel` 是 `capability`，`creationplatform` 是 `business_domain`。**D4 开始前必须在 Stage 0 将 `DeriveImageOperation` 下沉至 `internal/generation`（`logicalmodel` 已导入）或基础包**，断开 `logicalmodel -> creationplatform` 反向依赖后，`creationplatform` 方可合法消费 `logicalmodel` / `generation` / `billing`。
- **`project*` 归属核查**：
  - 逐一检查 `app/project*.go`（10 文件）：若偏平台通用工作区/工程壳层与配额归属 `internal/platform`；若强绑定剧本/资产树则入对应业务域（或独立轻量 `internal/project`），不在模糊状态硬建新包。

---

## 4. D5 · Consumer Side Wiring 与 `service` / `handler` 减负顺序

结合 `backend/internal/handler/`（211 个文件）与 `backend/internal/service/`（共 **652** 处 `app.` 别名引用，其中 `aliases_types.go` 374、`aliases_consts.go` 87、`aliases_funcs.go` 61、`aliases_agent*.go` 50 等）：

1. **先替换消费点再删文件（严禁“边拆边破编译”）**：
   - 每个切片内部按：`领域包就绪` → `cmd/server 直接注入` → `handler` 窄接口改造 → `service/aliases_*.go` 改指新包（或由 `handler` 直连，逐步消减透传别名） → **检查 `rg "app\.<Symbol>" backend/` 归零** → 批量删除该切片 `app/*.go` 并更新 `app_shrink_baseline.json`。
2. **`TASK-WORKER-GRANT-01` / 平台剩余包 Wiring**：
   - 将波 A/B/C 已就绪但前端/handler 仍经由 `app` 透传的 `poselibrary` (12 别名)、`login_logs` (6)、`profile` (6)、`notifications` (4)、`referral` (4)、`feedback` (3)、`skill_curation` (2)、`inspiration_feed` (1) 等薄胶水，随对应切片统一切指领域包，为专题 E 全量清零 `internal/app` 铺平路面。

---

## 5. 专题 D 分层验收门禁

每个切片（D0 / D1 / D2 / D3 / D4 / D5）合入集成分支时必须满足：

1. **架构与方向门禁**：
   - `go test -count=1 ./internal/architecture/...` 通过
   - `go run ./cmd/check-architecture-baseline --base origin/main` 通过（`capability_dependency_baseline.json` 与 `app_shrink_baseline.json` 均只减不增）
2. **领域与 Task 控制面精准测试**：
   - `go test -count=1 ./internal/drama/... ./internal/shortplay/... ./internal/ecommerceagent/... ./internal/ecommercecatalog/... ./internal/ecommerceknowledge/... ./internal/ecommerceskills/... ./internal/creationplatform/... ./internal/task/... ./internal/taskadapters/...` 全部 PASS
3. **全仓构建、静态分析与分片测试**：
   - `go build -p 1 ./... && go vet ./...` exit 0
   - `node scripts/go-test-shard.mjs 1..4` 4/4 exit 0（与 CI 相同 `-timeout=20m`）
   - `git diff --check` 通过
