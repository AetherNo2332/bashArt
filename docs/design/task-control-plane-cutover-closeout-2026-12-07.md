# `task` 控制面 0→1 收口与 CI 基线修绿记录（2026-12-07）

> **现状校正（2026-12-11）**：本文是 2026-12-07 的收口与修绿记录，验证命令中的 `./internal/app` 已不可执行（该目录于 step 18 删除）。
> 文中「以 CI 同款四片结果为准」的验收口径失效：`scripts/go-test-shard.mjs` 仍按 `./internal/app` 取测试列表，`go list ./internal/app` 会报 directory not found；四 app 分片不能再作为有效验收依据。
> 「`canvas` 首个真实消费者接入控制面」的结论仍然成立，消费侧现为 `internal/taskadapters/canvas`。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 仓库：`AetherNo2332/bashArt`
> PR：`#4`
> 起点（Wave C 收口）：`7861d1ad810b8f7e54b3d645eef0e5d6eead5ee2`
> Stage 1 全绿基线：`6a9f72d0a88fd144b4e979652c742b66b1e20b91`（`<GREEN_HEAD>`）
> Stage 2 代码基线：`5c5b806c5963d39f67de4d44a5a234cef1227c0e`
> 集成分支：`codex/wave0-baseline`
> 状态：Stage 1 两处 CI 基线红灯已修；`canvas` 首个真实消费者已接入控制面；默认本地提交，不 push。

## 1. Stage 1：CI 基线红灯修复

| 子项 | 分支 | 提交 | 结果 |
| --- | --- | --- | --- |
| FIX-MIGRATION | `codex/fix-ci-migration` | `d2dffdf0d`（合入 `dd2ba572d`） | `baseTableMigrations` 在 `tasks` 后补 `task_control_bindings`、`task_idempotency`；`TestMigrationListCoversInitializedSchema` 由失败转 PASS |
| FIX-WEB-HARNESS | `codex/fix-ci-web-harness` | `1e5bd1189`（合入 `6a9f72d0a`） | 两份 harness 先引入真实 `@/services/user-data-sync` 再覆写，补齐 `runCanvasEventCatchUp`，不再用不完整对象遮蔽模块 |

- `go test -count=1 ./cmd/migrate-sqlite-postgres`：PASS。
- 3 个 PostgreSQL 迁移集成用例因本机无 `CANVAS_TEST_POSTGRES_DSN` / PostgreSQL 服务而 skip；未写成通过，需在具备建库权限的环境复跑。
- `bun test test/agent-panel-visibility.test.tsx test/cloud-agent-panel-sync.test.ts`：2 pass / 0 fail。
- `bun run typecheck`：exit 0。
- `bun test` 全量未在本地重跑；CI 原有 `3 fail / 1 error` 中，两份面板测试与 1 个 unhandled error 已由上述修复覆盖，其余失败未宣称清零。

## 2. Stage 2：`canvas` 控制面垂直闭环

严格串行提交（分支 `codex/task-control-canvas`，合入 `5c5b806c5`）：

| 分片 | 提交 | 内容 |
| --- | --- | --- |
| S1（T1b） | `672bbaf77` | `canvas` 提交声明 `TargetRef{canvas, CanvasID}` 与 `Consumer: canvas`；`TaskPrincipal(userID)` 统一主体；`GrantForTarget` 铸造 grant；`NewControlBinding` 构造 binding；`CommitPreparedTask` 同事务写 `task_control_bindings`；legacy 无 `control` 不写 binding |
| 装配 | `2e9432888` | `cmd/server` 在 `newTaskRuntime` 后 `svc.SetTaskControl(taskRuntime.Control)` |
| S2（T2） | `71615a587` | `FinishClaimed` 移除 `allow ConsumerKind` 与 `"canvas"` 硬编码，按 binding 的 `ConsumerKind` 经 `SinkRouter.Route` 分发；nil binding/未注册 consumer/非终态全部 fail closed |
| S3（T3） | `aaa4e1421` | `identity/worker` 新增 `task.*` HMAC 签名 grant；`ControlService.ClaimNext` 校验 worker grant 与 consumer 集；`ClaimNextControlTask` 用 `EXISTS` 过滤完整 binding，遗留无 binding 行不再中断领取 |
| S4（I1+I2+T4） | `036e9f701` | `canvas_storyboard_split` 两处 `OwnerScopes()` 改 `TaskPrincipal`；`canvas_bridge`、`creation_canvas`、`canvas_storyboard_split`、`canvas/host` 的空 `ServiceOptions{}` 改为严格构造/deny-all；删除零生产调用的 `processNextTask` |

### 2.1 关键契约

- `canvasbinding.TaskRequest` 新增 `CanvasID`，由 `Submit`/`SubmitPrevis` 从 `req.Command.CanvasID` 显式赋值，禁止从 `ProjectID` 反推。
- `canvasbinding.PreparedTask.ControlBinding` 承载同一事务写入的 binding；nil 表示 legacy。
- `app.CreateTaskRequest.control` 仅包内可见；`app.Service.SetTaskControl` 注入窄 `GrantForTarget` 接口。
- `identity/worker.TaskGrants`：`task.<payload>.<hmac>`，payload 为 `{workerId, consumers, expires}`；key < 32 字节、空 worker/consumers、过期、篡改全部 fail closed。
- `task.TaskWorkerAuthorizer` 为窄接口；`ControlOptions.Workers` 未装配时仅 `ClaimNext` fail closed，不影响 Submit/Get/Cancel/Retry。

## 3. 债务状态

### 3.1 本波关闭

| 债务 | 状态 | 证据 |
| --- | --- | --- |
| `TASK-DELIVERY-02` | 代码层关闭 | `FinishClaimed` 不再带 `allow`；按 binding 路由；新增非 canvas、未注册 consumer、nil binding 负例 |
| `TASK-WORKER-01` | 代码层关闭 | `ClaimNext` 只接受签名 worker grant；无 grant/无效/过期 fail closed |
| `TASK-WORKER-02` | 代码层关闭 | `ClaimNextControlTask` 按 `consumer_kind` 过滤并 `EXISTS` 完整 binding；混合队列测试证明遗留行不阻塞 |
| `TASK-CONTROL-WIRING-01`（canvas 段） | 关闭 | canvas 提交同事务写 `tasks` + `task_control_bindings`；跨账号/授权失败不落 task 行 |
| `ID-08`（app canvas 段） | 关闭 | `rg "OwnerScopes\(\)" internal/app/` 为 0；storyboard split 与 bridge/creation canvas 改用 `TaskPrincipal` |
| `ADAPTER-01`（列出的 4 个调用点） | 关闭 | `rg "ServiceOptions\{\}" internal/` 生产代码为 0；事务内用同一 `tx` 严格构造 |

### 3.2 仍开放（移交专题 D / 后续 R6）

| 债务 | 影响 | 退出条件 |
| --- | --- | --- |
| `TASK-CONTROL-WIRING-01`（drama/shortplay/ecommerce/cloud agent 段） | 上述消费者仍走 legacy `CreateTask`，不写 binding | 逐域接入 `control` spec 与同事务 binding |
| `TASK-DELIVERY-01`（生产投递） | app worker 仍 `ClaimNextTask` + `FenceClaimed`；控制面 `ClaimNext` 无生产调用 | 切换到控制面领取，并完成真实链路验收 |
| `TASK-WORKER-GRANT-01`（新） | task grant 的生产签发/轮换入口未装配；`ControlOptions.Workers` 为 nil 时 `ClaimNext` fail closed | 组合根装配独立 task-worker 密钥与签发流程，不复用 Agent 内部 token |
| `T1B-STORYBOARD-01` | canvas 拆镜 frozen 路径事务外构造无 `CanvasID` 的请求，不产生 binding | 冻结请求写入 `CanvasID`，或对“有 CanvasID 但无 binding”fail closed |
| `T1B-PREVIS-01` | 服务端预演渲染已下线，`SubmitPrevis` 的 CanvasID 仅传递 | 保持下线或补冻结请求绑定 |
| `ID-08`（materializer） | `task/canvasbinding/materializer_lease.go` 仍有 `OwnerScopes()` | materializer 改读 authz 铸造主体 |
| `ADAPTER-01`（其他宽松取用） | app 内仍有 `CanvasCommandServices()` 宽松取用点 | 逐点改为严格构造；fallback 保持 deny-all |
| `TASK-COMPOSEROOT-02` | `CanvasTaskResultSink` 内部私有 SinkRouter 未清 | R6e/R6f 组合根收口 |

## 4. 验证结果

在合并后的 `codex/wave0-baseline` 执行：

| 命令 | 结果 |
| --- | --- |
| `cd backend && go build -p 1 ./...` | 通过，`exit=0` |
| `cd backend && go vet ./...` | 通过，`exit=0` |
| `go test -count=1 ./internal/architecture ./internal/identity/... ./internal/authz/... ./internal/canvas/... ./internal/task/... ./internal/taskadapters/canvas/... ./internal/taskcenter/...` | 全部 `ok` |
| `go test -count=1 ./internal/repository -run 'Control\|Binding\|Canvas\|Claim\|Worker\|Grant'` | `ok` |
| `go test -count=1 ./internal/app -run 'Canvas\|Storyboard\|TaskWorker\|CreationCanvas\|TaskControl'`（S4 工作树） | `ok 86.3s`（`./internal/app` 已于 step 18 删除，该命令不再可执行）；集成层全量由下方四片覆盖 |
| `node scripts/go-test-shard.mjs 1..4` | 4/4 `exit=0`（每片 `-timeout=20m`） |
| `rg "ServiceOptions\{\}" internal/` | 生产代码 0 条（仅测试） |
| `rg "OwnerScopes\(\)" internal/app/` | 0 条 |
| `git diff --check` | 通过 |

## 5. 边界与未验证项

- 未跑真实 PostgreSQL：`SKIP LOCKED`、迁移重复/回滚、混合队列的 PG 版本均未实测。
- 未跑真实数据库端到端：canvas 提交→worker 领取→终态→sink 物化的生产链路仍需在真实 PostgreSQL/Redis 环境验收。
- 未跑真实模型/Worker/浏览器：本波只验证控制面契约、事务和路由。
- `internal/app` 全量测试未单进程跑完；以 CI 同款四片结果为准（2026-12-11 失效：分片脚本仍指向已删除的 `./internal/app`）。
- Wave D（drama/shortplay/ecommerce/project/creation）与 Wave E（cloud_agent）未提前接入。
