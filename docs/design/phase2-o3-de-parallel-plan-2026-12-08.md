# Phase 2 并行施工总图 · O3 守卫 + 专题 D + 专题 E + `app` 清零

> **现状校正（2026-12-11）**：本文是 Phase 2 的施工总图，「`app` 清零」目标已由 step 18 完成——`backend/internal/app` 已删除，`app_shrink_baseline.json` 为 `target: 0`、`files: []`。
> 文中「剩余 224 app 文件」「624 -> 0」是 2026-12-08 的进度值，不是现状。
> 角色划分现由 `package_roles.go` 登记（foundation 13 / capability 43 / business_domain 11 / agent 5）；能力包与 agent 包不得 import 业务域，债务登记在 `capability_dependency_baseline.json`（target=64）。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 日期：2026-12-08
> 分支：`codex/phase2-o3-de`（基线 `c231578e6`）
> 子方案：
> - [O3 能力包依赖方向守卫施工方案](./o3-capability-dependency-guard-construction-2026-12-08.md)
> - [专题 D · 业务域拆包、消费侧 Wiring 与 Task 控制面收尾](./topic-d-business-domain-extraction-and-wiring-2026-12-08.md)
> - [专题 E · 第三顶级目录 `backend/internal/agent/` 与 `app` 清零](./topic-e-agent-third-root-and-cloudagent-plan-2026-12-08.md)

---

## 1. 总阶段依赖拓扑（DAG）

严格遵循 `refactor-playbook` **“先立护栏与接口、再并行搬迁实现、最后统一切换组合根与批量删旧”** 的串并行节律：

```mermaid
flowchart LR
    S0["Stage 0 · O3 三分法守卫 + logicalmodel 去 creationplatform"]
    D0["Stage 1A · D0: task 收尾 / grant 装配 / ClaimNext 切流"]
    D1["Stage 1B · D1: internal/drama 拆包 (30 文件)"]
    D2["Stage 1C · D2: shortplay 补全 (14 文件)"]
    D3["Stage 1D · D3: ecommerce 收敛 (52 文件)"]
    D4["Stage 1E · D4: creationplatform + project (20 文件)"]
    E0["Stage 1F · E0: cloud_* 261 + agent_* 23 四向清点 + ark 7 条清零"]
    D5["Stage 2A · D5: handler 窄口 + service/aliases 改指"]
    E1["Stage 2B · E1/E2: 落盘 internal/agent + 业务适配器归位 domain"]
    E3["Stage 3 · E3: cmd/server 直装 + 剩余 224 app 文件清零 (624 -> 0)（2026-12-08 进度值；已由 step 18 完成）"]

    S0 --> D0
    S0 --> D1
    S0 --> D2
    S0 --> D3
    S0 --> D4
    S0 --> E0
    D0 --> D5
    D1 --> D5
    D2 --> D5
    D3 --> D5
    D4 --> D5
    E0 --> E1
    D0 --> E1
    D1 --> E1
    D5 --> E3
    E1 --> E3
```

---

## 2. 共享写集独占规则（防并行打架总规约）

根据多 Agent 并行实战教训（`refactor-playbook` §05），**以下文件严禁 Worker Worktree 直接修改，统一由 Coordinator（集成工作树）按波次顺序修改/刷新**：

| Coordinator 独占文件 | 冲突风险 | 收口方式 |
| --- | --- | --- |
| `backend/internal/architecture/package_roles.go` | 多人同时新增 `drama` / `agent` / `project` 导致 merge 冲突与漏注 | Stage 0 定型现有 62 包角色；Stage 1/2 新包名由 Coordinator 在合入前统一预注册 |
| `backend/internal/architecture/app_shrink_baseline.json` | 每次删 `app/*.go` 都要改同一个 JSON 排序数组 | Worker 只删文件或标记待删清单，**合入集成分支时由 Coordinator 统一刷新或批删** |
| `backend/internal/architecture/capability_dependency_baseline.json` | O3 棘轮 JSON 每次清违例都要扣减 | 同上，Coordinator 在 Stage 0 / D0 / E0 合入节点统一运行 `--write-capability-baseline` 并人工 diff |
| `backend/internal/service/aliases_types.go` / `aliases_consts.go` / `aliases_funcs.go` | 全仓 522 处转发集中在少数大别名文件 | Stage 1 期间只**切换消费点与按域独立 `aliases_<domain>.go`**；上述三大总别名文件留在 Stage 2/3 由 Coordinator 逐段统一清洗 |
| `backend/cmd/server/*.go` | 所有装配点汇聚于同一 main / container  wiring | 每个切片在自己的 package 内提供 `New...` 构造器；`cmd/server` 集中挂载在阶段集成节点完成 |
| `docs/design/*.md`、`docs/content/docs/progress/pending-test.mdx` | 并行写进同一台账必然产生结构冲突 | Worker 仅在回复汇报修改文件与测试证据，Coordinator 统一登记架构账 |

---

## 3. 各阶段执行包与 Worktree 写集矩阵

### Stage 0 · 单兵前置切片（Coordinator 直接落盘或 1 个 Worktree，合入后再放行 Stage 1）

- **唯一写集**：
  - `backend/internal/architecture/{package_roles.go,package_roles_test.go,check.go,check_test.go,capability_dependency_baseline.json}`
  - `backend/cmd/check-architecture-baseline/main.go`
  - `backend/internal/generation/*`（接收 `DeriveImageOperation`）+ `backend/internal/creationplatform/operation.go`（透传或复用）+ `backend/internal/logicalmodel/quote.go`（移除 `creationplatform` import）
- **合并标准**：`go test -count=1 ./internal/architecture/... ./cmd/check-architecture-baseline/... ./internal/logicalmodel/...` 全绿 + `--base origin/main` 0 错误。

### Stage 1 · 六线严格隔离并行切片（独立 `git worktree`）

| Worktree | 主责目标 | 允许写入目录 / 前缀（白名单） | 禁止触碰目录（红线） |
| --- | --- | --- | --- |
| **W-D0 (`task`)** | `TASK-DELIVERY-01`、`TASK-WORKER-GRANT-01`、`task/canvasbinding` 物化器归位、`ADAPTER-01` | `internal/task/**`, `internal/taskcenter/**`, `internal/taskadapters/**`, `internal/identity/worker*`, `internal/app/task*.go` | `drama*`, `shortplay*`, `ecommerce*`, `cloud_*`, `architecture/*` |
| **W-D1 (`drama`)** | `app/drama*` (30) → `internal/drama/**` + 接通 `taskadapters/drama` + `aliases_drama.go` | `internal/drama/**`, `internal/taskadapters/drama/**`, `internal/handler/drama*.go`, `internal/service/aliases_drama.go`, `internal/app/drama*.go` | `shortplay*`, `ecommerce*`, `cloud_*`, `logicalmodel/**` |
| **W-D2 (`shortplay`)** | `app/shortplay*` (14) → `internal/shortplay/**` + `taskadapters/shortplay` + `aliases_shortplay.go` | `internal/shortplay/**`, `internal/taskadapters/shortplay/**`, `internal/handler/shortplay*.go`, `internal/service/aliases_shortplay.go`, `internal/app/shortplay*.go` | `drama*`, `ecommerce*`, `cloud_*` |
| **W-D3 (`ecommerce`)** | `app/ecommerce*` (52) → `ecommerceagent`/`catalog`/`knowledge`/`skills` + `taskadapters/ecommerce` | `internal/ecommerce*/**`, `internal/taskadapters/ecommerce/**`, `internal/handler/ecommerce*.go`, `internal/service/ecommerce_agent_errors.go`, `internal/app/ecommerce*.go` | `drama*`, `shortplay*`, `cloud_*` |
| **W-D4 (`creation`)** | `app/creation*` (10) + `app/project*` (10) → `creationplatform` / `platform` + `aliases_creation_platform.go` | `internal/creationplatform/**`, `internal/handler/creation*.go`, `internal/handler/project*.go`, `internal/service/aliases_creation_platform.go`, `internal/app/creation*.go`, `internal/app/project*.go` | `logicalmodel/**`（已由 Stage 0 解耦），`drama*`, `cloud_*` |
| **W-E0 (`agent-audit`)** | 产出 261 `cloud_*` + 23 `agent_*` **逐文件四向分流清单（代码级引用扫描）** + 清理 `internal/ark` 7 条 O3 违例（仅改 `ark` 自身 Port 抽象） | `internal/ark/**`, `docs/design/cloud-agent-284-manifest-2026-12-08.md`（清单产物） | 不直接搬迁 `canvas`/`previs`/`storyboard` 实现，等待 Stage 2A/2B |

> [!TIP]
> **为什么 `W-D0` 先只改 Port，`cmd/server` 等集成时再连线？**
> 因为多线同时改 `cmd/server/main.go` 极易产生冲突。所有 Stage 1 Worker 均在各自领域包交付强类型 `Options` / `Deps` / `NewService(...)`，保留兼容签名或由 Coordinator 在合并集成节点统一装配 `cmd/server`，实现 0 合并冲突。

### Stage 2 · 收口合并、第三根目录落地与 Consumer Wiring

- **W-E1 (`internal/agent`)**：依据 Stage 1 `W-E0` 清单，在 Coordinator 预注册 `"agent": "agent"` 后，建 `backend/internal/agent/{runtime,pi,context,memory,profiles,receipt,queue,scheduler,tools}`，迁入**纯通用 Agent**（~100–120 文件），同步接入 `TASK-CONTROL-WIRING-01`（`cloud agent` 提交经 `ControlService`）。
- **W-E2 (`agent-domain-adapters`)**：将清单中属于**方向 B/C** 的 `cloud_agent_canvas*`(32)、`previs`(24)、`storyboard`(15)、`media`(17) 等分别迁入 `canvas` / `drama` / `generation` / `assets`，作为 Port 实现注入 `internal/agent`。
- **W-D5 (`consumer-wiring`)**：集中切换 `poselibrary` / `inspiration_feed` / `skill_curation` / `feedback` / `notifications` / `login_logs` / `profile` / `referral` 等独立 `aliases_*.go` 与 `handler`，消除所有散落业务胶水。

### Stage 3 · F3/F4 最终装配与 `internal/app` 归零（Coordinator + 窄清理批次）

1. 完成 `cmd/server` 全量直连（不再实例化巨型 `app.Service`）。
2. 收口 `handler`（211 文件）对剩余全局 alias 的引用，迁往对应新包。
3. 清理 `service/aliases_{types,consts,funcs,agent*}.go` 与剩余 **224** 个成熟能力域 `app/*.go` 遗留壳文件。
4. 运行 `check-architecture-baseline`，将 `app_shrink_baseline.json` 归 `0` 并锁死 `internal/app` 禁止回流规则。

---

## 4. 双层验证策略（防“窄测试假绿”与全量过慢冲突）

遵循 `refactor-playbook` §06 门禁原则：

1. **Worker 提交前（窄跑，10–30 秒级）**：
   - `go test -count=1 ./internal/<owned_pkg>/... ./internal/architecture/...`
   - 若修改涉及 `handler` / `taskadapters`，加跑 `./internal/handler/...` 或 `./internal/taskadapters/...`
2. **Coordinator 每合并一个 Stage 进入 `codex/phase2-o3-de`（宽跑，与 CI 完全一致）**：
   - `go build -p 1 ./...`
   - `go vet ./...`
   - `go run ./cmd/check-architecture-baseline --base origin/main`
   - `node scripts/go-test-shard.mjs 1..4`（4/4 全绿方允许开启下一 Stage，或同步推进前做冲突基准刷新）
   - `git diff --check`

---

## 5. 建议的首个执行动作

请按顺序启动：
1. **立即执行 Stage 0（O3 守卫 + `logicalmodel` 解耦）**：改动仅 ~8 个文件，1 个聚焦 PR/提交即可完成，为后续 D/E 多线并发建立不可绕过的自动化安全网。
2. Stage 0 全绿后，同步派发 **`W-D0` + `W-D1 (drama)` + `W-D3 (ecommerce)` + `W-E0 (ark + 284 文件代码级台账)`** 四条并发线。
