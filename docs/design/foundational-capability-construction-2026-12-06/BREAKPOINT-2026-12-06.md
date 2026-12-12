# 基础能力线断点报告（2026-12-06）

> **现状校正（2026-12-11）**：本文是 2026-12-06 的断点报告，记录当时的 app-shrink 硬阻塞与解决过程。该阻塞已彻底结束：`internal/app` 于 step 18（`9aada8da2`）删除，`app_shrink_baseline.json` 为 `target:0` / `files:[]`，守卫规则 ID 为 `app_shrink_file_new` / `app_shrink_target`。文中冲突测量与 HEAD 坐标按史实保留。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)；验证口径见 [验证手册](../verification-playbook-2026-12-11.md)。

> 上位总纲：[基础能力前置总纲](../foundational-capability-prerequisites.md)
> 施工编排：[基础能力施工分工编排](README.md)
> 侦察文档组：[基础能力缺口侦察文档组](../foundational-capability-recon-2026-12-06/README.md)
> 范围：只覆盖 S1/S5/S3/S2 四个基础能力面。task 控制面与 identity/authz 由并行轨道负责，其断点另写，不并入本文。

## 0. 一句话结论

四个基础能力面（S1 错误/重试、S5 配置/策略、S3 持久作业、S2 关联/审计/脱敏）的合同与首批消费者已落地且窄检查全绿，8 个新包共 2983 行生产代码 + 1446 行测试，全部尚未提交。可以形成 draft PR 快照，但不能宣称可合并：`internal/app` 侧接线会撞上刚落地的 app-shrink 棘轮，这是本次断点唯一硬阻塞（2026-12-07 已解除，见 §4）。

## 1. 仓库与分支事实

| 项 | 值 |
| --- | --- |
| 工作树 | `F:\Trae projects\open-ai-canvas-pr3` |
| 分支 | `codex/pr3-takeover`（远端尚不存在同名分支） |
| 断点 HEAD | `808d2ef30`（`docs(refactor): 任务控制面 - 建立 PR3 交接断点与进度快照`） |
| 栈底 | `bashart/pr-3` = `827416222`（PR #3 `codex/pr189-implementation-r4` 的 head，仍是 draft） |
| 合并基 | `bashart/main` = `6a19bbe6a`（main 已全部包含在 HEAD 中，无落后提交） |
| 领先栈底 | 51 个提交，全部属于 task/identity 轨道 |
| 领先 main | 91 个提交 |
| 本线提交数 | 0（8 个新包全部未跟踪；展开后共 106 个文件：75 生产 + 30 测试 + 1 非 Go；其中 52 个已跟踪、54 个新增） |
| 工作区 | 161 项变更（138 tracked + 23 untracked，其中 1 项为 `.codegraph/`） |
| VERSION | `v1.8.3(ddd3741)`，落后于 HEAD `808d2ef`，PR 前必须重 bump |

说明：外部 task 轨道在本轮持续向同一工作树提交并重写共享文件。`package_roles.go` 曾被对方整体重写、覆盖掉本线的 6 个包登记，已补回；后续任何提交前必须重新核对 HEAD 与该文件。

配套断点：[Task 控制面重构交接断点（2026-12-06）](../task-control-plane-handoff-2026-12-06.md)。两份文档分工：那份记录 task/identity 轨道的控制面进度，本文只记录基础能力线（S1/S5/S3/S2）。

## 2. 本线交付清单

### 2.1 新增能力包（全部未跟踪）

| 包 | 文件数 | 生产行 | 测试行 | 职责 |
| --- | --- | --- | --- | --- |
| `backend/internal/apierr` | 7 | 443 | 196 | reason 注册表、安全错误投影、canvas/agent 投影 |
| `backend/internal/retrypolicy` | 6 | 181 | 124 | 纯退避公式、`Retry-After` 解析、可重试判定 |
| `backend/internal/config` | 6 | 471 | 157 | typed 部署配置、布尔/时长解析、脱敏 Secret |
| `backend/internal/policysettings` | 7 | 434 | 244 | typed 策略注册、严格解码、revision CAS 合同 |
| `backend/internal/durablejob` | 7 | 858 | 427 | claim/lease/renew/terminal CAS/过期回收 |
| `backend/internal/correlation` | 2 | 77 | 51 | request/trace ID 上下文合同 |
| `backend/internal/audit` | 2 | 183 | 86 | typed 审计事件、动作目录、事务写入端口 |
| `backend/internal/redact` | 6 | 336 | 161 | Header/Query/Body/Text/URL/DSN 统一脱敏 |
| 合计 | 43 | 2983 | 1446 | |

### 2.2 文件归属（展开后 106 个）

`git diff --stat`（52 个已跟踪文件）：1160 insertions / 614 deletions。按面归属：

| 面 | 文件数（已跟踪 + 新增） | 主要路径 |
| --- | --- | --- |
| S1 | 21（7 + 14） | `apierr/`、`retrypolicy/`、`handler/response.go`、`handler/creation_platform.go`、`handler/openapi.yaml`、`handler/response*_test.go`、`app/errors.go` |
| S5 | 22（4 + 18） | `config/`、`policysettings/`、`platform/feature_availability.go`、`platform/runtime_policy.go`、`platform/host.go`、`platform/feature_descriptor.go`、`platform/policy_snapshot.go`、`kernel/error_codes.go` |
| S3 | 7（0 + 7） | `durablejob/`；`architecture/package_roles.go` 是共享登记文件，计入 S1/S5/S2 的接线成本 |
| S2 | 56（41 + 15） | `correlation/`、`audit/`、`redact/`、`logging/`、`handler/request-context.go`、`handler/admin_*_routes.go`、`handler/custom_proxy.go`、`repository/audit_writer.go`、`platform/api_call_payload.go`、`task/runtime/redaction.go`、`generation/errors.go`、`app/` 下 20 余个接线点 |
| 共享 | 1 | `architecture/package_roles.go` |

### 2.3 各面完成度

| 面 | 状态 | 已交付 | 未交付 |
| --- | --- | --- | --- |
| S1 | 完成（合同 + handler 消费） | reason 注册表与校验、四类 retry 判定、wire 字段、OpenAPI 契约测试 | 前端 `presentApiError()` union（S9a）、canvas/Agent 桥接迁移、队列退避替换 |
| S5 | 完成（合同 + platform 消费） | typed config、policy registry、14 feature catalog、`SnapshotFresh/Cached` | D1 数据层（`SystemSetting.Revision` + CAS + 迁移）、`welcomeEnabled` descriptor |
| S3 | 完成（原语 + SQLite 契约） | 8 个生命周期操作、token/epoch fencing、SQLite 并发/过期接管测试 | PostgreSQL `SKIP LOCKED` 实跑（无 DSN，测试 skip）、`ClaimNext` 重试无退避 |
| S2 | 完成（合同 + 渠道/恢复路径消费） | correlation/audit/redact 三包、logging 字段与安全投影、4 条渠道 CRUD + 5 条恢复路径审计 | 审计表扩列（暂存 metadata 保留键）、旧 `appendAdminAudit` 调用点（2026-12-07 复核 32 文件 53 处）、`logging.Field*`/`SafeError` 业务侧迁移 |

## 3. 已执行的验证（真实结果）

全部为本线窄检查，未跑全量 `go test ./...`、未跑 web/docs build、未跑浏览器验收。

| 命令 | 结果 |
| --- | --- |
| `go test ./internal/apierr ./internal/retrypolicy ./internal/config ./internal/policysettings ./internal/durablejob -count=1` | ok（5 包） |
| `go test -race ./internal/durablejob -count=1` | ok |
| `go test ./internal/correlation ./internal/audit ./internal/redact -count=1` | ok（3 包） |
| `go test ./internal/logging ./internal/platform ./internal/generation ./internal/task/runtime -count=1` | ok（4 包） |
| `go test ./internal/handler -run 'TestRequestCorrelation\|TestCustomProxy\|TestSystemChannel\|TestFail' -count=1` | ok |
| `go test ./internal/app -run 'TestSystemChannel\|TestProviderTaskRecovery\|TestTaskMediaRecovery\|TestDiagnostics\|TestCloudAgentObservability\|TestCanvasStoryboardSplit' -count=1` | ok |
| `go build ./cmd/server` | 退出码 0 |
| `go vet`（本线全部包） | 无输出，退出码 0 |
| `gofmt -l`（本线全部改动文件） | 空 |
| 依赖方向检查（8 包 `go list -deps` 不得含 app/repository/handler/service/model/database/task/identity/authz） | 8 包全部 clean |
| `go test ./internal/architecture -run TestWorkspaceArchitecture -count=1` | ok（补回 `package_roles.go` 登记后） |
| `go test ./internal/architecture -count=1` | FAIL：`TestAppShrinkBaselineMatchesHEAD`，2 条 task 轨道文件冻结值超出（见 §4） |
| `TestStorePostgres` | SKIPPED：无 `CANVAS_TEST_POSTGRES_DSN`、无 Docker daemon |

## 4. 已解除：app-shrink 已改为软门禁（历史记录）

> 2026-12-07 更新：该硬阻塞已解除。`app_shrink` 现为纯文件清单门禁，只硬拦新增生产 `.go` 文件；行数、导出声明和测试文件都不参与判定。下文保留当时的冲突测量，作为为什么要放弃行数 KPI 的证据；当前可直接提交。

task 轨道当时落地的 `internal/architecture/app_shrink.go` 会从 git HEAD 归档（不是工作区）扫描 `internal/app`，并按 `app_shrink_baseline.json` 冻结每个文件的行数与导出声明数，只允许下降（该形态已于 2026-12-07 改为纯文件清单门禁）。

本线在 `internal/app` 有 30 个文件被修改，其中 **24 个净增长、合计 +485 行**（按 HEAD 归档口径，含测试文件）。超出量最大的：

| 文件 | 当前 | 冻结上限 | 超出 |
| --- | --- | --- | --- |
| `provider_task_recovery_test.go` | 292 | 137 | +155 |
| `provider_task_recovery.go` | 500 | 442 | +58 |
| `admin_channels.go` | 376 | 322 | +54 |
| `admin_channel_test.go` | 692 | 645 | +47 |
| `cloud_agent_storyboard_split.go` | 416 | 388 | +28 |
| `canvas_storyboard_split_test.go` | 301 | 277 | +24 |
| `task_media_recovery_test.go` | 464 | 445 | +19 |
| `channel_presentation.go` | 84 | 67 | +17 |
| `cloud_agent_runtime.go` | 578 | 564 | +14 |
| `task_media_recovery.go` | 582 | 570 | +12 |
| `errors_test.go` | 50 | 38 | +12 |
| `admin_audit.go` | 161 | 153 | +8 |
| `cloud_agent_conversation.go` | 508 | 501 | +7 |
| `channel_models.go` / `media_transport.go` | 510 / 115 | 505 / 110 | +5 / +5 |
| `cloud_agent_run_create.go` | 578 | 574 | +4 |

其余为 +1~+3 的小幅增长（`errors.go`、`canvas_storyboard_split.go`、`diagnostics_headers.go`、`canvas_task_submitter.go`、`cloud_agent.go`、`cloud_agent_run_state.go`、`channel_transfer.go`、`diagnostics_redaction_test.go`）。唯一净下降是 `diagnostics.go`（-85）。

按面归属：S2 有 22 个 app 文件增长、合计 +470 行；S1 有 2 个 app 文件增长、合计 +15 行（`errors.go`、`errors_test.go`）；S5 的接线都落在 `platform`/`kernel`，没有增长 app。也就是说，**即使只提交 S1，仍会触发 2 个 app 文件的行数超限**。

结论：只要本线照现状提交，`TestAppShrinkBaselineMatchesHEAD` 会再新增 24 条失败。当时视为架构硬门禁；现已降为 advisory。可选处理：

1. 把 correlation/audit/redact 接线从 `app` 迁到 `cmd/server` 或对应域包（正确但工作量大，属后续切片）；
2. 由 task 轨道决定是否对“迁移期接线”给受控豁免（需其 owner 同意，且不能变成长期增长通道）；
3. 本线先只提交 8 个新包 + 不增长 `app` 的接线，`app` 增长部分留到下一断点；S1 的 2 个 app 文件增长需逐行压回或把接线移到域包。

当前 `TestAppShrinkBaselineMatchesHEAD` 另有 2 条 task 轨道自身的红项（`cloud_agent_user_errors.go` 289>110、`task_output.go` 319>58），不属本线，由对方处理。

## 5. Draft PR 方案

### 5.1 分支与 base

- 推荐 stacked draft PR：`head = codex/pr3-takeover`，`base = codex/pr189-implementation-r4`（= `827416222`）。
- 理由：本线 48 个前置提交全部来自 PR #3 的栈，若直接对 `main` 开 PR，会把 canvas D0–D2 的未验收改动一并带入 review。
- 备选：若必须对 `main`，需在 PR 描述中显式标注“stacked on #3”，并等 #3 合并后再 rebase。

### 5.2 提交切分建议

按面拆成 4 个原子提交（顺序即依赖顺序），共享文件单独一个：

1. `feat(apierr): 基础能力 - 新增错误 reason 注册表与安全投影`（S1：2 包 + handler/openapi/app/errors 接线）
2. `feat(config): 基础能力 - 新增 typed 配置与策略快照`（S5：2 包 + platform/kernel 接线）
3. `feat(durablejob): 基础能力 - 新增持久作业 claim/lease/terminal 原语`（S3：1 包）
4. `feat(observability): 基础能力 - 新增关联 ID、审计与统一脱敏`（S2：3 包 + logging/handler/repository 接线）
5. `chore(architecture): 基础能力 - 登记新顶层包角色`（`package_roles.go`，或并入各面提交）

提交前必须重新 `git diff` 确认未混入 task 轨道文件；`package_roles.go` 只允许出现本线 6 个新 key。

### 5.3 PR 前必做

1. （已完成）app-shrink 已降为软门禁，不再阻断提交；参见 §4 的历史测量。
2. 重新 bump `VERSION` 为 `v1.8.3(<当前 HEAD 短 SHA>)`，并在 `CHANGELOG.md` 顶部补本线条目（与 task 轨道协调，避免互相覆盖）。当前 `VERSION` 为 `v1.8.3(ddd3741)`，而 HEAD 已是 `808d2ef`，需要重 bump。
3. 重新核对 `package_roles.go` 是否又被 task 轨道覆盖。
4. 按 AGENTS.md 跑 `bun scripts/verify-before-push.mjs --plan-only` 确认受影响检查集；推送前跑实际计划。
5. push 时按 AGENTS.md 的 TLS 处理：清 `HTTP_PROXY`/`HTTPS_PROXY`/`ALL_PROXY`，用 `git -c http.proxy= -c https.proxy= -c http.sslBackend=schannel -c http.schannelCheckRevoke=false push`。
6. 本机无 `gh`，PR 需用已登录浏览器的 compare URL 创建；创建后核对 `draft=true`。

## 6. 技术债登记（本线）

| ID | 债务 | 归属 |
| --- | --- | --- |
| D-S1-1 | 前端 `presentApiError()` 与 reason union 未做；平台 `details.retryable` 仍是过渡别名 | S9a |
| D-S1-2 | canvas/Agent 桥接仍用 `kernel.AppError` 投影，`AgentProjection` 无运行时消费者 | S6/S7 |
| D-S1-3 | 队列退避未替换为 `retrypolicy.CappedExponentialDelay`；`generation.ParseRetryAfter` 未替换 | S10 |
| D-S5-1 | D1 数据层缺失：`SystemSetting.Revision`、迁移、CAS 写入/删除；生产仍 last-write-wins，`PolicySnapshot.Revision=0` | 外部 D1 |
| D-S5-2 | `welcomeEnabled` 无 descriptor；model access policy 留 AUTHZ-01 | S9a / 外部 authz |
| D-S3-1 | PostgreSQL `SKIP LOCKED` 与 `ReapExpired` 原始 SQL 未实跑；`ClaimNext` 固定 4 次重试无退避 | S4 |
| D-S2-1 | `AdminAuditEvent` 未扩 `Reason/RequestID/TraceID` 列，关联字段暂存 metadata 保留键 | schema owner |
| D-S2-2 | 旧 `appendAdminAudit` 调用点未迁移到 typed `audit.WithAudit`；2026-12-07 复核为 `app` 内 32 文件 53 处（全后端 37 文件 61 处） | 后续切片 |
| D-S2-3 | `logging.Field*`/`SafeError` 尚无包外消费者；`canvas_storyboard_split.go` 仍有 `context.Background()` 兜底 | S7/S9b |
| D-ARCH-1 | 已解除：app-shrink 已降为软门禁，只硬拦新增生产文件 | 已完成 |

## 7. 交接给后续面

- S8：本线无依赖；插件权限可独立开工。
- S9a：消费 S1 的 wire 字段（`reasonSurface`/`retryDisposition`/`retryable`/`retryAfterMs`）与 S5 的 `FeatureDescriptors()`/`FeatureCatalogEntry`。
- S4：消费 S3 的 `durablejob.Table`/`ClaimNext`/`Renew`/`Update`/`Finish`/`Fail`/`Retry`；`internal/assets/**` 仍归 S4。
- S6：消费 S5 的 `SnapshotFresh`、`config.AgentCapability`、S1 的 `AgentProjection`。
- S7：消费 S2 的 `correlation.IDsFrom`、`redact.*`、`logging.Field*`/`SafeError`；不修改 `observability` 之外的 S2 合同。
- S9b：消费 S1 的 reason 与 S2 的 `redact.UserText`（用户可见占位符）。

## 8. 明确未做的事

- 未 commit、未 push、未建分支、未创建 PR。
- 未跑全量测试、未跑 web/docs build、未跑浏览器验收、未跑 `verify-before-push`。
- 未改 task/identity/authz 内部实现；未触碰其未提交文件。
- 未改 `AdminAuditEvent` 模型/迁移；未改 `docs/content/docs/**`。
- 未清理 `.codegraph/`、`request-logs/` 等外部侦察产物。

## 9. 交接执行人

按用户 2026-12-06 裁决，本断点之后的**提交切分、`VERSION` bump、`CHANGELOG` 条目、push 与 draft PR 创建全部交给 task 控制面会话**（负责 `docs/design/task-control-plane-handoff-2026-12-06.md` 的那条线）。本文档只负责把事实、边界、债务和 PR 方案交代清楚。

task 会话执行时需要注意：

1. 本线 8 个包仍在工作区未跟踪状态，`git add` 必须用精确路径，不要 `git add -A`。
2. `internal/architecture/package_roles.go` 是双方共享文件：只允许保留 `audit`/`config`/`correlation`/`durablejob`/`policysettings`/`redact` 六个新增 key，其余 task 轨道改动原样保留。
3. 提交前重新跑一次 §4 的 app-shrink 对比；硬规则只剩新增生产文件，若仅有 advisory 可直接提交，但要在 PR 描述里列出增长文件与为何不能先落域包。
4. 若把本线并入 task 轨道的断点提交，请在本文件顶部追加实际提交 SHA，便于回溯。
