# Phase 2 · Stage 2 进度记录（2026-12-08）

> **现状校正（2026-12-11）**：本文是 Stage 2 未完成时的进度快照，「Stage 2 未完成」不再成立（后续由 step 16/18 收口）。
> 文中 `node scripts/go-test-shard.mjs 1..4` 与 `./internal/app` 全量测试已失效：`internal/app` 目录已删除，分片脚本仍按 `./internal/app` 取测试列表，`go list ./internal/app` 会报 directory not found。当前验证口径见 verification-playbook-2026-12-11.md。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 分支：`codex/phase2-o3-de` · 起点 `82296f82b` · 工作树 `D:\DevProjects\bashArt\.waves\phase2-o3-de`
> 状态：**Stage 2 未完成**，尚未达到可提交 GPT 审核的里程碑；Stage 3 未开始。

## 1. 已完成切片

| 切片 | 结果 |
| --- | --- |
| W-E2 · ark | `internal/ark` 剩余 2 条 O3 清零；`cmd/server/ark_store.go` 58 方法适配器 + 组合根注入 |
| W-E2 · task materializer | `task/canvasbinding` 物化实现迁入 `internal/canvas/materializer`；消除 8 条 O3 + 6 条 size 基线 |
| W-E2 · capability C | provider vision、tools websearch、logicalmodel selection、generation media operation 下沉；vision 文件行数下调 |
| W-E2 · canvas | 新建 `internal/canvas/agentadapter`（CanvasContextPort/ToolExecutorPort/审批/投影/路径/字段编解码）；10 个 canvas app 文件收窄 |
| W-E2 · previs/storyboard | 新建 `internal/canvas/storyboard`，补齐 `internal/canvas/previs`；3 个 app 文件删除 |
| W-E1 · agent 根 | 新建 `internal/agent` 根 + `context`/`memory`/`profiles`/`receipt`；A1–A6 子包 `runtime`/`pi`/`conversation`/`tool`/`capability`/`preset`/`skill`/`prewarm`/`interjection`/`read`/`scheduler`/`queue`/`watchdog`/`worker`/`workspace` 落地；旧四包保留薄兼容门面 |
| W-D5 · drama | app 30 → 25（删除 billing/dispatch/looks/contracts/segment_contracts）；handler 改窄接口；新增 target/materializer 契约 |
| W-D5 · shortplay | app 14 → 12；`AssetWriter`/`ResolveResultJob` 下沉；提交侧 binding 同事务写入 |
| W-D5 · ecommerce | app 34 → 29；import/reviewed/skills/planning/settings/reference 下沉；adapter runtime builder |
| W-D5 · creation/project | app 20 → 18；`creationplatform/gateway` + `store`、`project/folders`/`candidate` |
| W-E1 · A1–A6 | `internal/agent/{runtime,pi,conversation,tool,capability,preset,skill,prewarm,interjection,read,scheduler,queue,watchdog,worker,workspace}` 落地；`internal/agent` 对 business_domain/repository/app 零 import |
| W-D5 · binding | drama/ecommerce 提交 `GrantForTarget` + 同事务 `task_control_bindings`；drama `PendingMaterializer` 换真实 `DramaTaskResultApplier`；ecommerce 统一 `RegisterTarget`/`BuildResultSink`；app `service.go` 旧 ecommerce 装配字段清理 |

## 2. 账目变化

- `internal/app` 生产文件：**603 → 546**。
- `capability_dependency_baseline.json`：**66 条**（Stage 2 起点 76；ark 2、task 8 消除）。
- `app_shrink_baseline.json`：546 条（按 HEAD 刷新）。
- 新增 `internal/agent` 根角色与 `InAgentScope` 纳管。

## 3. 验证

| 命令 | 结果 |
| --- | --- |
| `go build -p 1 ./...` | 通过，`exit=0` |
| `go vet ./...` | 通过，`exit=0` |
| `go run ./cmd/check-architecture-baseline --base origin/main` | 通过 |
| `node scripts/go-test-shard.mjs 1..4` | **未重跑**（用户决策：全量回归暂缓，后续统一修）；BIND 在决策前于本批工作树跑过 `./internal/app` 全量 PASS（1181s） |
| `git diff --check` | 通过 |
| 各领域目标测试（agent/ark/canvas/drama/shortplay/ecommerce*/creationplatform/project/task） | 已通过 |

## 4. 未完成（Stage 2 剩余）

- W-E1 A 方向：`internal/agent` 的 A1–A6 子包已落地（纯规则/DTO/端口），但约 127 个 `cloud_*`/`agent_*` app 文件仍保留 Service/repository 编排；A5 剩余 8 个业务绑定文件、canvas/previs/storyboard/media 业务簇仍在 app。
- W-D5 剩余：drama 25、shortplay 1、ecommerce 24、creation/project 9 个 app 文件仍含 repo/事务/任务编排；`app` 546，距 ~224 目标尚远。
- `TASK-CONTROL-WIRING-01`：drama/shortplay/ecommerce 提交同事务 binding 已落地；生产领取默认仍 legacy，cloud agent 段仍开放。
- `cmd/server`：drama/ecommerce materializer 已接真实 applier/sink；`TASK-COMPOSEROOT-02` 剩余旧访问器清理。
- Stage 3：`handler` 772 处 `service.`、`service/aliases_*` 639 处 `app.`、224 个 app 壳文件均未处理。

## 5. 结论

**用户决策（2026-12-08）**：本轮**不跑全量回归**，全量测试与遗留修复后续统一处理；不得把未跑的全量写成通过。当前进度以 `go build ./internal/... ./cmd/server`、目标专项测试与架构守卫为准。

Stage 2 的 W-E2 已基本完成，W-E1 已落地 agent 根与 A1–A6 大部分子包，W-D5 只完成各域第一批清理。当前 **546 个 app 文件**，不具备提交 GPT Stage 2 `[PASS]` 的条件；未向 GPT 发送里程碑消息。下一批应继续：
1. `internal/agent` A1–A6 分批迁移（127 文件）；
2. drama/ecommerce 提交 binding 与 materializer 装配；
3. 各域剩余 app 文件清零至 ~224；
4. 再进入 Stage 3。

## 6. 第三批（app 584 → 546）

用户授权连续删旧后，六条 worktree 并行：

| 切片 | 删除 app 生产文件 | 结果 |
| --- | ---: | --- |
| shortplay | 10 | internal/shortplay/service_* + persistence.Store；仅剩 shortplay_assets.go 组合接线 |
| cloud agent runtime | 15 | vision/reference/conversation/memory/media 等死壳并入能力包 |
| ecommerce | 5 | download/import/sync/bundle/taxonomy 下沉；剩 24 个 |
| creation/project | 4 | adapter/models/references/shot 下沉；剩 9 个 |
| canvas | 4 | 4 个死转发/旧 preset 删除 |
| drama | 0 | 结构性阻塞（见下） |

- app：584 → **546**；capability 基线保持 **66**；`app_shrink` 546。
- 新增 internal/shortplay/service.go、service_*.go、persistence.Store；ecommerce knowledge/service.go；project service.go/shots.go。

### 精确阻塞（不凑数）

- drama 25 个文件：service.go 的 4 个 drama 字段与 startDramaScheduler、handler/project.go 的 `registerDramaRoutes(r, svc)`、cmd/server 装配、5 条 baseline 冻结，均在子 agent 写域外。
- 其余域剩余文件同样依赖 *app.Service 私有运行态（cloudAgentRuntime、cloudAgentCall、CloudAgentRequest、媒体批次、模型目录）与冻结 baseline；直接删除会破坏编译或触发 stale_baseline。
- 继续清零需要 Coordinator 级改造：service.go/cmd/server/handler 改直连域服务、删除/下调 baseline、并允许 internal/dramaruntime 等新包登记。当前未执行，未用假删或放宽门禁替代。
