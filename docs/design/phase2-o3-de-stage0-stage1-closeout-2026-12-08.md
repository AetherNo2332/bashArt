# Phase 2 · Stage 0 + Stage 1 收口记录（2026-12-08）

> **现状校正（2026-12-11）**：本文是 Stage 0/1 的收口快照，记录的 `app_shrink_baseline.json` 计数（624 → 606）已被后续波次覆盖，现为 `target: 0`、`files: []`。
> O3 守卫的结论仍然成立并已落地：`capability_dependency` 系列规则现拦截 capability/agent 包 import 业务域，债务在 `capability_dependency_baseline.json`（target=64，只能降）。
> 「Stage 2/3 未执行」是当时状态；后续已由 step 16/18 完成。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 仓库：`AetherNo2332/bashArt`
> PR：`#4`
> 集成工作树：`D:\DevProjects\bashArt\.waves\phase2-o3-de`
> 集成分支：`codex/phase2-o3-de`
> 起点：`2941f104338406ceeec082d1f91b8ad04e2e6a8d`
> Stage 0 HEAD：`c519729b358b4703b310e3d302b15eead444374d`（`<STAGE0_HEAD>`）
> Stage 1 基线：`218d78a9b2c2f6dc72aeab88329d3fe2b97ecc2d`（含 `drama`/`project` 预注册）
> 状态：O3 安全网已落盘；专题 D 五个切片与专题 E0 已合入；**Stage 2/3 未执行**；默认本地提交，不 push。

## 1. Stage 0：O3 能力包依赖方向守卫

提交 `c519729b3`：

- `package_roles.go` 将原 `"domain"` 拆为 `foundation` / `capability` / `business_domain` / `agent` 四类，覆盖当前 69 个一级包；保留 `handler/service/app/repository/model/database` 特殊角色。
- `packageClassificationFindings` 继续硬拦未注册新包；`packageRoleOf` / `isCapabilityRole` 为唯一角色查询入口。
- `check.go` 新增 `capability_dependency` 与 `agent_domain_dependency` 规则；`capability_dependency_baseline.json` 采用独立棘轮（只减不增、stale 必删、`internal/agent/*` 与 `internal/drama/*` 零豁免）。
- CLI `cmd/check-architecture-baseline` 读取并校验新基线，新增 `--write-capability-baseline`；`--base origin/main` 在首次引入时只查当前树，避免把存量误报为新增。
- `logicalmodel` 移除 `creationplatform` import；`DeriveImageOperation` 下沉到 `internal/generation/imageop`，根 `generation` 与 `creationplatform` 透传。**偏差**：因 `creationplatform -> generation -> ... -> apierr -> creationplatform` 既有环，未直接落在根 `generation`，已登记 `O3-GENERATION-CYCLE-01`。
- 初始 capability 基线 **83 条**（`task` 40、`channeladmin` 8、`skills` 7、`ark` 7、`auth` 7 等）；`logicalmodel` 为 0。

验证：`go test ./internal/architecture/... ./cmd/check-architecture-baseline/... ./internal/logicalmodel/...`、`go run ./cmd/check-architecture-baseline --base origin/main`、`go build -p 1 ./...` 全绿。

## 2. Stage 1：专题 D/E 并行切片

六条隔离 worktree，统一基线 `218d78a9b`；按到达顺序合入：

| 切片 | 分支/提交 | 交付 |
| --- | --- | --- |
| W-E0 | `f1bbec30f` | `internal/ark` 7 条 O3 中 5 条清零（Store/Policy 端口）；`docs/design/cloud-agent-284-manifest-2026-12-08.md`：284 文件四向清单（A 127 / B 113 / C 36 / D 8） |
| W-D2 | `0e14dd4a7` | `internal/shortplay` 新增 settings/asset_derived/task_params/job_state/workbench_service；`taskadapters/shortplay` Target/Binding/LeaseMaterializer；生产 SinkRouter 已接真实 materializer |
| W-D1 | `a2a0f79fc` | 新建 `internal/drama`（16 文件）：settings/model 规则、单集状态机、分镜段规则、分集合并、估算、DTO、Store/TaskTrigger/Grantor 端口；`taskadapters/drama` 契约 |
| W-D0 | `d7b403114` | `task.WorkerClaim`（legacy/control 显式切换、grant 失败不回落）、`identity/worker` task grant 签发/刷新/轮换、`task.TaskReadStore` 窄端口、`taskadapters/workergrant`；`cmd/server` 已装配（默认 legacy，`CANVAS_TASK_CLAIM_MODE=control` 启用） |
| W-D4 | `a41b739d5` | `creationplatform` 合同/规则/事实/Port 收口；新建 `internal/project` 纯规则（工作流、资产分类、文件夹树、角色负载、预览）；app 侧委托 |
| W-D3 | `a09ff87e6` | 18 个 `app/ecommerce*.go` 迁出到 `ecommerceagent`/`catalog`/`knowledge`/`skills`；`taskadapters/ecommerce/binding.go`；app 52 → 34 文件 |

合并后 Coordinator 动作：
- `capability_dependency_baseline.json` 83 → **76**（ark 5、task 2；无新增）。
- `app_shrink_baseline.json` 624 → **606**（2026-12-08 快照；ecommerce 18 个文件删除，按 HEAD 重新生成。2026-12-11 现为 target 0 / files []）。
- `baseline.json`：`project.go:file_lines` 658→651、`UpdateProject:complexity` 25→24、删除 `project_workflow.go:file_lines`。
- `cmd/server`：短剧 materializer 接线；task control claim / worker grant 装配（默认 legacy）。
- `.env.example`：新增 `CANVAS_TASK_CLAIM_MODE`、`CANVAS_TASK_WORKER_GRANT_KEY`、`CANVAS_TASK_WORKER_ID`、`CANVAS_TASK_WORKER_CONSUMERS`、`CANVAS_TASK_WORKER_GRANT_TTL`、`CANVAS_TASK_WORKER_GRANT_ACCEPTED_KEYS` 说明。

## 3. 债务状态

### 3.1 本波关闭/推进

- `TASK-DELIVERY-01`：`WorkerClaim` 代码 + `cmd/server` 装配完成；默认 legacy，control 模式需显式 env 与独立 grant key。
- `TASK-WORKER-GRANT-01`：`identity/worker` 签发/刷新/轮换 + `workergrant.Verifier` + `cmd/server` 装配完成。
- `TASK-WORKER-01/02`：保持关闭。
- `SHORTPLAY-ADAPTER-01`：生产 SinkRouter 已接 `LeaseMaterializer`。
- `ARK-O3-01`：7 条中 5 条关闭，剩 2 条。
- `ID-08 materializer`：`task` 核心 Store 端口已收窄 2 条；`canvasbinding` 物化器仍待 canvas 写域切片。
- `D4-DEBT-05`：3 条 baseline 已下调/删除。

### 3.2 仍开放

| 债务 | 影响 | 退出条件 |
| --- | --- | --- |
| `ARK-O3-01` | `ark/service.go` 仍 import `repository`/`platform`（app 兼容别名） | `cmd/server` ark Store 适配器 + `app/ark_portraits.go` 改注入 |
| `TASK-CLAIM-WIRING-01` | control 模式已装配但无真实 PG/Redis 端到端灰度 | 混合队列 + 终态 SinkRouter 的真实环境验收 |
| `TASK-CLAIM-OWNER-01` | 同进程并发领取共用 grant workerID | per-claim 实例 token 或强制每进程唯一 workerID 的部署说明 |
| `TASK-GRANT-MULTIWORKER-01` | 共享 key 时其它 workerID token 可验签 | 每 worker 独立 key 或验签侧 expected workerID |
| `O3-TASK-MATERIALIZER-PORT-01` | `task/canvasbinding` 仍有 23 条 commands/mediaversions/repository | 由持有 `internal/canvas/**` 的后续切片收回物化器 |
| `DRAMA-APP-01/STORE-01/SUBMIT-01/MATERIALIZER-01` | drama 能力筛选、Store 适配、提交 binding、真实 materializer 仍在 app | 专题 D 后续切片 |
| `SHORTPLAY-ADAPTER-02/MATERIALIZER-01` | 提交仍 `CreateTask` 直写、materializer 刚接线待真实链路 | 单事务 binding + 真实链路验收 |
| `ECOMMERCE-D3-*` | catalog/knowledge/skills Store、检索/导入/技能安装、settings、真实 materializer、cmd/server authorizer/sink/binding | 专题 D 后续切片 |
| `D4-DEBT-01..04` | Submit/Quote/Models、project CRUD、handler/alias 指针、画布 CreationRun 归属 | Stage 2/3 |
| `CLOUD-MANIFEST-01..04` | A 127、canvas 24 文件归属、C media 17 端口、D task_enqueue 契约 | Stage 2 E1/E2 |
| `O3-GENERATION-CYCLE-01` | `generation` 与 `creationplatform`/`apierr` 既有环，`DeriveImageOperation` 落 `generation/imageop` | 拆 `apierr -> creationplatform` 后回根 `generation` |
| Stage 2/3 | `internal/agent/` 未建；`internal/app` 606 → 0 未执行 | 按 `topic-e` / `phase2` 计划继续 |

## 4. 验证结果

在合入 Stage 1 后的 `codex/phase2-o3-de` 执行：

| 命令 | 结果 |
| --- | --- |
| `cd backend && go build -p 1 ./...` | 通过，`exit=0` |
| `cd backend && go vet ./...` | 通过，`exit=0` |
| `go test -count=1 ./internal/architecture` | 通过 |
| `go run ./cmd/check-architecture-baseline --base origin/main` | 通过（app_shrink 606、capability 76） |
| 各领域目标测试（drama/shortplay/ecommerce*/creationplatform/project/task/taskadapters/ark） | 全部通过 |
| `node scripts/go-test-shard.mjs 1..4` | 4/4 `exit=0`（每片 `-timeout=20m`） |
| `git diff --check` | 通过 |

未验证：真实 PostgreSQL/Redis、真实模型/Worker、浏览器/管理端；`internal/app` 单进程全量未跑，以 CI 四片为准。

## 5. 结论与下一步

- Stage 0 安全网成立：新包未分类、capability 回流业务域/Agent/repository、Agent→业务域、基线 stale/新增均会被自动拦截。
- Stage 1 已把 `drama`、`shortplay`、`ecommerce*`、`creationplatform`/`project`、`task` 收尾与 `ark` 的**包/契约/端口/纯规则**落地；`internal/app` 仅 ecommerce 删除 18 文件，剩余 606。
- 尚未进入 Stage 2（`internal/agent/` 落地、E1/E2 适配器归位、D5 consumer wiring）与 Stage 3（`cmd/server` 直装、`app` 清零）。按用户裁决，可先阶段验收；继续推进需按 `topic-e` 与 `phase2` 计划开启下一批 worktree。
