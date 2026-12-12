# Wave 0 基线红灯对照记录（2026-12-07）

> **现状校正（2026-12-11）**：本文件是历史施工快照，保留当时的批次、数字与证据，不再作为现状依据。
> 「`internal/app` 是迁移债务容器 / 待清零 / 现有 624 个生产文件」已被 step 18（提交 `9aada8da2`）推翻：`backend/internal/app` 目录已删除，`app_shrink_baseline.json` 现为 `{"version":2,"target":0,"files":[]}`，语义是「不得再出现该目录的生产文件」。
> 「service 是 app 的别名层」同样失效：`internal/service` 现直接别名到域包与能力包门面（`aliases_*.go` 共 16 个文件）。
> 角色划分改由 `backend/internal/architecture/package_roles.go` 登记：foundation 13 包 / 115 文件、capability 43 / 700、business_domain 11 / 730、agent 5 / 247；未登记的新顶层包直接失败。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 仓库：`AetherNo2332/bashArt`
> PR：`#4`
> 基线：`codex/pr3-takeover` / `319d401dcc24e4978523deda850f1d3398dbb2c6`
> 工作树：`D:\DevProjects\bashArt\.waves\wave0-baseline`

## 1. 本地干净工作树结果

| 检查 | 命令 | 结果 |
| --- | --- | --- |
| 构建 | `go build -p 1 ./...` | 通过，退出码 0，约 396 秒 |
| 架构守卫 | `go test -count=1 ./internal/architecture` | 通过，`ok yingce/backend/internal/architecture 8.092s` |
| 基线差额检查 | `go run ./cmd/check-architecture-baseline --base 319d401dcc24e4978523deda850f1d3398dbb2c6` | 失败，4 条既有 `baseline_change` 发现 |
| `app` 文件清单 | 读取 `app_shrink_baseline.json` | 624 条（2026-12-07 历史值；现为 target 0 / files []），符合 PR 基线 |

`check-architecture-baseline` 的失败项均来自既有 `baseline-moves.json` 证据，与 Wave A 写域无关：

- `internal/timeline/render_plan.go:func:BuildRenderFFmpegArgs:complexity`：来自 `internal/app/timeline_render_plan.go:func:buildRenderFFmpegArgs:complexity` 的迁移证据无效，源函数仍存在。
- `internal/billing/video/tokens.go:func:ArkVideoBillingDimensions:complexity`：来自 `internal/app/video_token_billing.go:func:arkVideoBillingDimensions:complexity` 的迁移证据无效，源函数仍存在。
- 上述两项分别产生 `invalid move` 与 `missing move evidence`，合计 4 条 finding。

CI 日志中的 `backend:baseline` 通过，说明该 job 未覆盖上述手工基线差额检查；Wave A 合并时仍需保留此红灯记录，不把 `check-architecture-baseline` 的新失败误判为 Wave A 回归。

## 2. CI Run 47767438885 基线红灯

| Job | 结论 | 已知失败 |
| --- | --- | --- |
| `Web checks` | 失败 | `web:test`：3821 pass / 7 skip / 3 fail / 1 error；3831 tests，568 files |
| `Backend tests (rest)` | 失败 | `backend:full`：4 个迁移测试失败 |
| `Backend checks` | 失败 | 汇总阶段因 `backend:full` 失败而失败，无独立新失败 |

### 2.1 Backend 基线红灯

失败包：`yingce/backend/cmd/migrate-sqlite-postgres`

| 测试 | 真实失败原因 |
| --- | --- |
| `TestMigrationListCoversInitializedSchema` | `initialized schema table missing from copy list: task_control_bindings`、`task_idempotency` |
| `TestMigrationFreshPostgresAndRepeat` | 第二次迁移拒绝执行：`PostgreSQL public schema 与当前模型清单不一致，缺少表：，额外表：task_control_bindings, task_idempotency` |
| `TestMigrationLaggingSequenceRepeatsAfterReconciliation` | 同一 schema 清单不一致，额外表为 `task_control_bindings, task_idempotency` |
| `TestMigrationCLIReportsOnlyCommittedSuccess` | CLI 第二次运行退出码 1，原因同上 |

归属：迁移源清单/初始化 schema 与当前模型清单尚未对齐。属于既有基线红灯，不在 Wave A 修复范围。

### 2.2 Web 基线红灯

| 测试文件 | 真实失败原因 |
| --- | --- |
| `web/test/agent-panel-visibility.test.tsx` | 测试 harness 依赖 `runCanvasEventCatchUp`，但 `web/src/services/user-data-sync.ts` 未导出该符号 |
| `web/test/cloud-agent-panel-sync.test.ts` | 同一缺失；此外临时依赖桩 `dependencies.ts` 未导出 `isSessionScopeActive` |

表现为 2 个失败用例加 1 个未处理错误（unhandled error between tests）。属于既有前端测试依赖桩/导出漂移，不在 Wave A 修复范围。

## 3. Wave A 红灯纪律

- 上表所有失败均视为 `<WAVE0_HEAD>` 既有红灯，不计入 A1/A2/A3 回归。
- Wave A 各子分支不得通过修改消费者、放宽断言、删除测试或改动迁移逻辑来“撞绿”上述红灯。
- 每次合入只需证明：无新增失败、架构守卫通过、构建通过、目标包测试通过。
- `check-architecture-baseline` 的 4 条既有 finding 单独登记为基线噪声，待后续专题清理；Wave A 不扩大该问题。
