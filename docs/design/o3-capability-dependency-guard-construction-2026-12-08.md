# O3 能力包依赖方向守卫（Capability / Business Domain / Agent 三分法）施工方案

> **现状校正（2026-12-11）**：本文的 O3 守卫设计已落地为 `internal/architecture` 的 `capability_dependency` / `_new` / `_stale` / `_target*` 规则，债务基线 `capability_dependency_baseline.json`（target=64，只能降）。
> 角色模型已从文中「保留 `app` 角色」演进为 `package_roles.go` 的登记制：foundation 13 包 / capability 43 / business_domain 11 / agent 5，未登记的新顶层包直接失败（`package_classification`）；`app` 角色已随目录删除而消失。
> 子包继承顶层角色；能力包内部子包分层按不变式各自决定，不存在统一模板。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 日期：2026-12-08
> 分支：`codex/phase2-o3-de`（基线 `c231578e6`）
> 上游约束：[agent-cloudagent-capability-split-audit-2026-12-07.md](./agent-cloudagent-capability-split-audit-2026-12-07.md) §9.4（O3 / O5）、§11.7、§12.4–§12.5（F3 / F4 / F5）
> 现状守卫：[backend/internal/architecture/package_roles.go](../../backend/internal/architecture/package_roles.go)、[backend/internal/architecture/check.go](../../backend/internal/architecture/check.go)、[backend/cmd/check-architecture-baseline/main.go](../../backend/cmd/check-architecture-baseline/main.go)

---

## 1. 目标与边界

当前 `backend/internal/architecture/check.go` 与 `package_roles.go` 只识别 `"handler" | "service" | "app" | "repository" | "model" | "database" | "domain"`，将所有领域包、能力包与 Agent 包混同为 `"domain"`。这导致两类高危回流在架构层**无法被自动拦截**：

1. **能力包 → 业务域回流**：例如 `task`、`ark`、`logicalmodel` 等通用能力包直接 `import` `platform`、`canvas`、`creationplatform` 或 `repository`，后续拆包只会把旧耦合搬到新包里。
2. **能力包 / Agent 包 → 业务域或应用层耦合**：在 F5（三分法）落盘 `backend/internal/agent/` 与专题 D 拆出 `drama` / `shortplay` / `ecommerce*` / `creationplatform` 之前，若不先立 O3 守卫，专题 D/E 并行施工会出现大量跨向依赖或新违例。

本方案将 O3 拆为**独立前置切片（Stage 0）**，在专题 D/E 任何新代码合入前先落盘编译期 AST 守卫与基线棘轮。

---

## 2. 依赖方向矩阵与三分法角色模型

遵循 `7722c3c63` §9.4.1 与 §12.5（F5），将原泛 `"domain"` 显式细分为三类业务语义角色（保留现有 `"app"` / `"handler"` / `"service"` / `"repository"` / `"model"` / `"database"` 不变；2026-12-11 补记：`app` 角色已随 `internal/app` 删除而消失）：

| 角色标识 | 中文定义 | 代表一级包 / 目录（现有 + 规划） | 允许依赖 | 禁止依赖（AST 硬门禁） |
| --- | --- | --- | --- | --- |
| `foundation` / `protocol` | 基础设施、公共错误与协议契约 | `apierr`, `architecture`, `buildinfo`, `config`, `correlation`, `kernel`, `logging`, `model`, `observability`, `outbound`, `protocol`, `redact`, `retrypolicy`, `storage` | 同层基础包 / `model` | 任何 `capability`、`business_domain`、`agent`、`repository`、`database`、`app`、`service`、`handler` |
| `capability` | 平台通用能力包（无特定产品线语义） | `access`, `analytics`, `appearance`, `ark`, `assets`, `audit`, `auth`, `authz`, `billing`, `channeladmin`, `durablejob`, `emailidentity`, `emailtpl`, `generation`, `hostupdate`, `identity`, `inspirations`, `jianying`, `logicalmodel`, `payment`, `policysettings`, `poselibrary`, `production`, `prompts`, `provider`, `providercatalog`, `skills`, `sms`, `systeminfo`, `task`, `taskadapters`, `taskcenter`, `timeline`, `tools`, `transcode`, `updaterclient`, `workbench` | `foundation` / `protocol` / 同层 `capability`（受既有 `taskModuleImportViolation` 约束） | **`business_domain`**、**`agent`**、**`repository`**（除 baseline）、`database`、`app`、`service`、`handler` |
| `agent` | 第三顶级目录：通用 Agent 运行时、上下文、记忆与协议收敛层 | `agent`（F5 新目录）及既有过渡包 `agentcontext`, `agentmemory`, `agentprofiles`, `agentreceipt` | `foundation` / `protocol`、`capability` | **`business_domain`**、`app`、`service`、`handler`（注：根规则包继续沿用 `agentmemory` 不得回流 `repository` 的既有单测，且 **`agent` 目录对 `capability_dependency_baseline.json` 零豁免**） |
| `business_domain` | 垂直产品业务域包 | `canvas`, `canvascommand`, `creationplatform`, `drama`（专题 D1 新建）, `ecommerceagent`, `ecommercecatalog`, `ecommerceknowledge`, `ecommerceskills`, `platform`, `shortplay` | `foundation` / `protocol`、`capability`、`agent`（仅需调用 Agent 能力时） | 其他互不相干的 `business_domain`（按白名单显式声明，默认禁止横向互引）、**`repository` / `database` 之外直写见既有 `model_write`**、`app`、`service`、`handler`；且保留 `canvas/commands -> task` 既有隔离 |
| `composition` | 装配根与传输层 | `cmd/*`、`handler`、`service`、`app`（持续清零） | `business_domain`、`agent`、`capability`、`repository`、`database` | 既有 `handler -> app/repository/database` 禁令维持 |

> [!IMPORTANT]
> **关于 `taskadapters/*` 的特殊位置**：`internal/taskadapters/canvas`、`internal/taskadapters/drama`、`internal/taskadapters/shortplay`、`internal/taskadapters/ecommerce`、`internal/taskadapters/taskcenter` 目前被归入 `taskadapters` 子包。在 `7722c3c63` §9.4.3 基线测算中，`task` 家族的跨层违例集中体现在 `internal/task/...` 直连 `repository`/`platform`/`canvas`。专题 D 完成端口注入与 adapter 归位后，`taskadapters/<domain>` 应只允许反向被对应域或 `cmd/server` 装配，不可让 `internal/task` 核心反向 `import` `internal/taskadapters/*` 或任何 `business_domain`。

---

## 3. 代码落点与规则设计

### 3.1 `backend/internal/architecture/package_roles.go`

1. **避免破坏既有 `layerViolation` 测试语义**：
   - 新增精细角色字段或映射 `packageDomainRoles`（或保留 `packageRoles` 对 `"handler"/"service"/"app"/"repository"/"model"/"database"` 的判定并新增 `capabilityRoles` / `domainClassificationOf(pkg)` 辅助函数），确保 [package_roles_test.go](../../backend/internal/architecture/package_roles_test.go) 中对 `layer` 分类的断言全部兼容，同时为 `packageClassificationFindings` 新增未分类新包检查：**凡在 `internal/<top>` 下新建的一级包，必须在 `packageRoles`（含 `capability` / `agent` / `business_domain` / `foundation`）中显式注册，否则直接报 `unclassified_package`（无 baseline 豁免）**。
2. **显式清单（必须覆盖当前 62 个一级包 + F5/D1 规划包）**：
   - 将当前 `package_roles.go` 中 `"domain"` 拆分为：`"capability"`、`"business_domain"`、`"agent"`、`"foundation"`（四类在现有 `layerViolation` 中仍统一享受原 `"domain"` 的上下层待遇，保持零行为回归）。
   - 同时确认波 A 已暴露的直接回流点：
     - `logicalmodel/quote.go:11,432,529` 导入 `creationplatform` 并仅调用 `cp.DeriveImageOperation(intent.Inputs["image"])`。**处理方式**：在 D4 或 O3 同步修复时将该纯函数迁至 `internal/generation`（`logicalmodel` 已导入 `generation`）或 `protocol`/`kernel`（由 `creationplatform` 复用或包装），立即归零该 `capability -> business_domain` 违例，无需为其写入 baseline。

### 3.2 `backend/internal/architecture/check.go`

在 `(s *scanner) dependencyFindings(src *source)` 中新增 **O3 方向检查函数 `capabilityDependencyFindings(src *source)`**：

1. **包解析**：复用现有 `internalPackageName` 提取 `fromTop`（`internal/` 下一级包名，同时保留子包全路径用于精确 Rule ID，如 `internal/task/controlplane.go -> internal/repository`）。
2. **触发条件**：
   - 当 `fromRole == "capability"` 且 `toTop` 属于 `"business_domain"`、`"agent"` 或 `"repository"` 时，发射 Finding：
     - Rule：`"capability_dependency"`
     - ID 格式：`<src.path>-><toPkg>`（与既有 `dependency` / `baseline_changes.go` 风格对齐，可单条收敛）
     - Detail：说明 `capability package <fromTop> must not import <toRole> package <toPkg>`
   - 当 `fromRole == "agent"` 且 `toTop` 属于 `"business_domain"` 时，发射 Finding：
     - Rule：`"agent_domain_dependency"`
     - ID 格式：`<src.path>-><toPkg>`
     - Detail：说明 `agent package <fromTop> must not import business_domain package <toPkg>`
3. **棘轮（Baseline）机制**：
   - 新增独立基线文件：`backend/internal/architecture/capability_dependency_baseline.json`。
   - **独立 Check / Filter 约定**：
     - 为了不污染现有 `baseline.json`（文件/函数/圈复杂度基线），`CheckCapabilityDependencies(root string, baseline CapabilityDependencyBaseline)`（或由 `CheckWithOptions` 驱动）独立读取 `capability_dependency_baseline.json`。
     - **严禁 `internal/agent/...` 写入基线**：Decode/Validate 阶段若检测到 ID 以 `internal/agent/` 开头或属于新增包 `drama`/`agent`，直接报错退出（强制 `agent` 与新拆包 **0 存量负债**）。
     - **只减不增（Ratchet）**：沿用 `app_shrink.go` 的思路：若代码已消除某条存量违例而 JSON 仍保留该条目，发出 `capability_dependency_stale` 错误，逼迫每次清理同步删减 JSON；若出现不在 JSON 中的新条目，直接失败。

### 3.3 `backend/cmd/check-architecture-baseline/main.go`

扩展现有架构 CLI 检查器：

1. 读取 `backend/internal/architecture/capability_dependency_baseline.json`。
2. 每次 CI 执行 `go run ./cmd/check-architecture-baseline --base origin/main` 时，同时校对：
   - 既有 `baseline.json`（禁止新增）
   - 既有 `app_shrink_baseline.json`（只减不增）
   - 新增 `capability_dependency_baseline.json`（只减不增 + 不许 stale + 禁止 `internal/agent/` 条目）
3. 支持 `--write-capability-baseline`（仅限初始化或清理后刷新，配合 PR diff review）避免手工拼 JSON 出错。

---

## 4. 已知 46 条存量基线的台账分类与清零归属

依据 `7722c3c63` §9.4.3 实测与本次工作树复核（`ark` 7 处、`task` / `task/canvasbinding` 39 处；`tools`、`provider`、`billing`、`agentprofiles` 为 0）：

| 违例来源包 | 违例目标分布 | 数量 | 归属处理批次 | 目标处理方式 |
| --- | --- | ---: | --- | --- |
| `internal/ark` (`admin.go`, `groups.go`, `overview.go`, `service.go`, `sessions.go`) | `repository` (5), `platform` (2) | 7 | **Phase 2 · Capability 解耦微切**（可并行 D 后置） | 将 `ark` 查询改为 Port 接口由 `cmd/server` / `handler` 注入；`platform` 常量/能力下沉至 `protocol` 或 Port |
| `internal/task` + `internal/task/canvasbinding` | `repository`, `platform`, `canvas/commands`, `canvas/mediaversions` | 39 | **专题 D0 (`task` 控制面收尾)** | `task/canvasbinding`（含 `materializer.go` 等，即遗留债务 `T1B` / `ID-08 materializer` 关联部分）迁回 `canvas` 或 `taskadapters/canvas`；`task` 核心改为面向 `TaskStore` / `ArtifactSink` 接口，由 `cmd/server` 注入具体实现 |
| `internal/logicalmodel/quote.go` | `creationplatform` (`DeriveImageOperation`) | 1（新建 D4 前必清） | **专题 O3 随手修 / D4 前置** | 将 `DeriveImageOperation(int) string` 下沉至 `internal/generation`，`creationplatform` 改做薄别名或透传调用，`logicalmodel` 彻底移除 `creationplatform` import |

> [!NOTE]
> 上表中的具体精确条目数量以 `Stage 0` 落盘后运行一次生成器实际扫描 `c231578e6`（或解耦 `logicalmodel -> creationplatform` 后 HEAD）为准；生成器产出确定列表后，PR diff 中须人工逐条核对无新增未登记项。

---

## 5. 验证门禁与交付标准（Stage 0）

Stage 0 合入分支 `codex/phase2-o3-de` 前必须全部通过：

1. `cd backend && go test -count=1 ./internal/architecture/... ./cmd/check-architecture-baseline/...` —— 必须覆盖：
   - `capability` 导入 `business_domain` / `agent` / `repository` 被拒
   - `agent` 导入 `business_domain` 被拒
   - 新增未分类 `internal/<pkg>` 被拒
   - `capability_dependency_baseline.json` 中出现 `stale` 条目或 `internal/agent/*` 条目时报错
   - 移除 `logicalmodel/quote.go` 对 `creationplatform` 依赖后，新增 `TestLogicalModelHasNoDomainImports` 单测并通过
2. `cd backend && go run ./cmd/check-architecture-baseline --base origin/main` —— exit 0。
3. `cd backend && go build -p 1 ./... && go vet ./...` —— exit 0。
4. `git diff --check` —— 无空白错误。
