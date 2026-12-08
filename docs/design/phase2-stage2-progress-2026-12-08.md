# Phase 2 · Stage 2 进度记录（2026-12-08）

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
| W-E1 · agent 根 | 新建 `internal/agent` 根 + `context`/`memory`/`profiles`/`receipt`；四个旧包保留薄兼容门面 |
| W-D5 · drama | app 30 → 25（删除 billing/dispatch/looks/contracts/segment_contracts）；handler 改窄接口；新增 target/materializer 契约 |
| W-D5 · shortplay | app 14 → 12；`AssetWriter`/`ResolveResultJob` 下沉；提交侧 binding 同事务写入 |
| W-D5 · ecommerce | app 34 → 29；import/reviewed/skills/planning/settings/reference 下沉；adapter runtime builder |
| W-D5 · creation/project | app 20 → 18；`creationplatform/gateway` + `store`、`project/folders`/`candidate` |

## 2. 账目变化

- `internal/app` 生产文件：**603 → 589**。
- `capability_dependency_baseline.json`：**66 条**（Stage 2 起点 76；ark 2、task 8 消除）。
- `app_shrink_baseline.json`：589 条（按 HEAD 刷新）。
- 新增 `internal/agent` 根角色与 `InAgentScope` 纳管。

## 3. 验证

| 命令 | 结果 |
| --- | --- |
| `go build -p 1 ./...` | 通过，`exit=0` |
| `go vet ./...` | 通过，`exit=0` |
| `go run ./cmd/check-architecture-baseline --base origin/main` | 通过 |
| `node scripts/go-test-shard.mjs 1..4` | 4/4 `exit=0` |
| `git diff --check` | 通过 |
| 各领域目标测试（agent/ark/canvas/drama/shortplay/ecommerce*/creationplatform/project/task） | 已通过 |

## 4. 未完成（Stage 2 剩余）

- W-E1 A 方向：`cloud_*` 261 + `agent_*` 23 中约 127 个通用 Agent 文件尚未迁入 `internal/agent/{runtime,pi,queue,scheduler,tools,...}`；`cloud_*` 业务簇（canvas/previs/storyboard/media）仍有大量编排在 app。
- W-D5 剩余：drama 25、shortplay 12、ecommerce 29、creation/project 18 个 app 文件仍含 repo/事务/任务编排；`app` 589，距 ~224 目标尚远。
- `TASK-CONTROL-WIRING-01` 的 drama/shortplay/ecommerce 提交 binding 只完成 shortplay；drama/ecommerce 仍 legacy。
- `cmd/server` 仍有 `PendingMaterializer`（drama）与 ecommerce authorizer/sink 旧装配；`TASK-COMPOSEROOT-02` 未清。
- Stage 3：`handler` 772 处 `service.`、`service/aliases_*` 639 处 `app.`、224 个 app 壳文件均未处理。

## 5. 结论

Stage 2 的 W-E2 已基本完成，W-E1 只落地了 agent 根与四个过渡包，W-D5 只完成各域第一批清理。当前 **589 个 app 文件**，不具备提交 GPT Stage 2 `[PASS]` 的条件；未向 GPT 发送里程碑消息。下一批应继续：
1. `internal/agent` A1–A6 分批迁移（127 文件）；
2. drama/ecommerce 提交 binding 与 materializer 装配；
3. 各域剩余 app 文件清零至 ~224；
4. 再进入 Stage 3。
