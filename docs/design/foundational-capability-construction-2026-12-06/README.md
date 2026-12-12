# 基础能力施工分工编排（2026-12-06）

> **现状校正（2026-12-11）**：本文是 2026-12-06 的施工编排快照，「S1/S5/S3/S2 已落地首批、S8 起仍为规划」为当时状态。当前对应包均已存在：`apierr`、`correlation`、`redact`、`durablejob`、`assets`、`config`、`policysettings`、`observability`、`eventbus`、`eventsync`、`logging`；`internal/app` 已删除（step 18，`9aada8da2`）。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)；验证口径见 [验证手册](../verification-playbook-2026-12-11.md)。

> 上位总纲：[基础能力前置总纲](../foundational-capability-prerequisites.md)
> 侦察文档组：[基础能力缺口侦察文档组](../foundational-capability-recon-2026-12-06/README.md)
> 断点报告：[基础能力线断点报告（2026-12-06）](BREAKPOINT-2026-12-06.md)
> 基线：`pr3` / `codex/pr3-takeover` / `91c22d89d`；当前断点 HEAD 见 [断点报告](BREAKPOINT-2026-12-06.md)
> 状态：S1/S5/S3/S2 四个基础能力面已落地首批代码并完成窄检查，等待汇总阶段提交；S8 起仍为规划。

## 1. 分工原则

施工按“面”拆，不按“文件多寡”拆。每个面必须满足：

- 有唯一施工文档和唯一 owner；
- 同一时刻只允许一个施工 session 活跃，其余 session 保持 idle；不允许并行起多个 worktree 抢同一基线；
- 公共契约先冻结接口，下一面必须基于已落地接口施工，不得各自 stub 一套同名契约；
- 一个面可以只跑自己的窄验证；全量测试、构建和跨包 sweep 留给汇总阶段；
- task 控制面与 identity/authz 由外部并发轨道负责，本文档组不修改其内部文件。

### 1.1 串行执行裁决（2026-12-06）

- 串行施工后不再用“独占写域”人为切割面与面。各面文档里的写域只表示**主要落点与交接范围**，不是文件锁。
- 如果本面必须跨范围接线，可以做最小改动，但必须在完成报告中列出跨面路径、原因和交接接口；不得借机重写别的面。
- 任何 session 都不得覆盖、回滚、清理其他会话或外部轨道的未提交改动。开工前先看 `git status --short`，把非本面改动视为只读。
- 一个 session 完成本面当前阶段后立即停止并报告；主控审查 diff 和窄检查结果后，才唤醒下一面。
- 所有 session 统一在 `F:\Trae projects\open-ai-canvas-pr3` 施工；不要在自己默认的 `G:\...` worktree 里另起一份。

### 1.2 每个 session 的开停报告

开工前必须报告：

```powershell
Set-Location 'F:\Trae projects\open-ai-canvas-pr3'
git rev-parse --show-toplevel
git rev-parse HEAD
git status --short
```

结束时必须报告：

1. 起始 HEAD 与结束时 HEAD；
2. 改动路径，以及其中哪些属于跨面接线；
3. 真实执行的窄检查命令和结果；未跑就写未跑，不把“未跑”写成通过；
4. 未完成项、技术债、需要下一面消费的接口；
5. 是否触碰外部 task/identity 轨道或他人未提交文件（正常应为“未触碰”）。

## 2. 面与文档

| 面 | 施工文档 | 主要落点（范围提示，非锁） | 主要依赖 | 串行序号 |
| --- | --- | --- | --- | --- |
| S1 API 错误/reason/重试 | [01-api-error-retry.md](01-api-error-retry.md) | `backend/internal/apierr`、`backend/internal/retrypolicy`（分类 + 纯退避）、后端 reason 注册表、相关 OpenAPI/契约测试 | 无（先冻结 surface 和 reason） | 1 |
| S5 配置/策略/feature | [05-config-policy.md](05-config-policy.md) | `backend/internal/config`、`backend/internal/policysettings`、`platform` 的 policy snapshot/feature descriptor | 无；identity 的 model access policy 为外部邻接 | 2 |
| S3 持久作业原语 | [03-durablejob.md](03-durablejob.md) | `backend/internal/durablejob`、SQLite/PostgreSQL 条件更新适配 | S1 的纯退避接口；task 只作为未来消费者 | 3 |
| S2 关联/审计/脱敏 | [02-correlation-audit-redaction.md](02-correlation-audit-redaction.md) | `backend/internal/correlation`、`backend/internal/audit`、`backend/internal/redact`、`logging` 字段合同 | S1 的错误投影接口 | 4 |
| S8 插件权限宿主 | [08-plugin-permission.md](08-plugin-permission.md) | 后端 `protocol` 插件 manifest/权限、前端 plugin host/registry 权限执行 | 无；与 Agent 工具权限分开 | 5 |
| S9a Web 能力与 scope | [09-web-capability-scope.md](09-web-capability-scope.md) | `web/src/components/auth`、路由/导航 feature gate、`web/src/lib/user-scope*`、query key、API error presenter | S1 的 reason 契约、S5 的 feature 契约 | 6 |
| S4 资源引用/生命周期 | [04-resource-lifecycle.md](04-resource-lifecycle.md) | `backend/internal/assets` 的引用/生命周期面、资源删除协调、representation resolver | S3 的 job 原语；媒体投递既有计划 | 7 |
| S6 Agent 运行时能力 | [06-agent-runtime.md](06-agent-runtime.md) | `backend/internal/agentprofiles`、Agent 域权限/工具元数据、`agentreceipt` 的上游元数据 | S1/S5 的合同接口；不碰通用 authz | 8 |
| S7 可观测性/TaskLog | [07-observability-tasklog.md](07-observability-tasklog.md) | `backend/internal/observability` 发射面、TaskLog 结构化事件 | S2 的 correlation | 9 |
| S9b Web 展示与生命周期 | [10-web-presentation.md](10-web-presentation.md) | `web/src/lib/generation-task-display.ts`、Agent presentation、resource presentation、本机 runtime client | S4/S6/S1 的契约 | 10 |
| S10 薄工具/协议辅助 | [11-backend-shared-utilities.md](11-backend-shared-utilities.md) | handler 分页 helper、明确语义的 Go helper、随机 ID 生成、storage 删除分派扩展 | S1/S4 的接口；media 计划 | 11 |

## 3. 串行施工顺序

同一时刻只唤醒一个 session；上一面完成、主控审查 diff 和窄检查结果后，才进入下一面。

### 3.1 进度看板

| 面 | 状态 | 起始 HEAD | 主控复核 | 备注 |
| --- | --- | --- | --- | --- |
| S1 API 错误/reason/重试 | 完成（合同 + handler 消费） | `2a49d16ad` | `go test ./internal/retrypolicy ./internal/apierr`、`go test ./internal/handler -run 'TestFail\|TestWriteProjection\|TestOpenAPI'`、`go test ./internal/architecture`、`go vet`、`gofmt -l` 全通过 | 前端 union/presenter、canvas/Agent 桥接迁移、队列退避替换列为后续债务 |
| S5 配置/策略/feature | 完成（合同 + platform 消费） | `b751cd1ba` | `go test ./internal/config ./internal/policysettings ./internal/platform ./internal/kernel ./internal/apierr`、`go test ./internal/handler -run 'Feature\|Welcome\|AgentWorkspace\|InternalAgent'`、`go test ./internal/app -run 'FeatureAvailability\|Feature\|RuntimePolicy\|AgentScheduler'`、`go test ./internal/architecture`、`go vet`、`gofmt -l` 全通过 | 主控补登记 `feature_unknown`/`feature_disabled`；D1 数据层（SystemSetting.Revision/CAS）仍待外部轨道 |
| S3 持久作业原语 | 完成（原语 + SQLite 契约） | `827416222` | `go test ./internal/durablejob -count=1`、`go test -race ./internal/durablejob -count=1`、`go vet ./internal/durablejob`、`gofmt -l`、`go test ./internal/architecture` 全通过 | PostgreSQL `SKIP LOCKED`/`ReapExpired` 无 DSN 未实跑；`ClaimNext` 四次重试无退避列为债务 |
| S2 关联/审计/脱敏 | 完成（合同 + 渠道/恢复路径消费） | `34a243c53`（开工），`b9882f52f`（收口） | `go test ./internal/correlation ./internal/audit ./internal/redact ./internal/logging ./internal/platform ./internal/generation ./internal/task/runtime`、`go test ./internal/handler -run 'TestRequestCorrelation\|TestCustomProxy\|TestSystemChannel\|TestFail'`、`go test ./internal/app -run 'TestSystemChannel\|TestProviderTaskRecovery\|TestTaskMediaRecovery\|TestDiagnostics\|TestCloudAgentObservability\|TestCanvasStoryboardSplit'`、`go build ./cmd/server`、`go vet`、`gofmt -l` 全通过 | 审计列未扩，关联字段暂存 metadata 保留键；旧 `appendAdminAudit` 调用点仍待迁移（2026-12-07 复核 32 个文件 53 处） |
| S8 插件权限宿主 | 待开工 | - | - | 独立 |
| S9a Web 能力与 scope | 待开工 | - | - | 消费 S1 reason、S5 feature |
| S4 资源引用/生命周期 | 待开工 | - | - | 消费 S3 |
| S6 Agent 运行时能力 | 待开工 | - | - | 消费 S1/S5 |
| S7 可观测性/TaskLog | 待开工 | - | - | 消费 S2 |
| S9b Web 展示与生命周期 | 待开工 | - | - | 消费 S1/S4/S6 |
| S10 薄工具/协议辅助 | 待开工 | - | - | 收口 |

### 3.2 S1 冻结给后续面的接口

- 退避：`retrypolicy.CappedExponentialDelay(attempt, base, cap, jitter, randFloat)`、`EffectiveDelay(backoff, retryAfter)`、`ParseRetryAfter(value, now)`；参数由调用方传入，包内不读 env。
- 判定：`retrypolicy.Decide(operation, Facts) Decision`；四结论 `not_submitted/retryable/retryable_uncertain/terminal`，`Retryable` 仅前两者为 true。
- 投影：`apierr.Project/ProjectWithDetails/ProjectWithDecision/CanvasProjection/AgentProjection`；wire 字段 `reasonSurface`、`retryDisposition`、`retryable`、`retryAfterMs`。
- 注册表：`apierr.Lookup/Validate/Snapshot`；新增 reason 必须登记，跨 surface 共享需双向 `SharedWith`。
- 依赖边界：`retrypolicy` 仅标准库；`apierr` 仅标准库 + `kernel` + `creationplatform`。

### 3.3 S5 冻结给后续面的接口

- `config.FromOS()` / `config.Load(getenv)`：typed deployment config；`Secret` 默认脱敏，`Deployment.AgentCapability()` 派生 token/worker 可用性。
- `policysettings.Definition[T]` / `Registry` / `Load` / `Save` / `Reset` / `Store`：严格解码、默认合并、validate/normalize hook、revision CAS、同事务 audit。
- `platform.FeatureDescriptors()` / `FeatureCatalogEntry`：14 个 feature 的唯一目录，含 `kind`、`defaultEnabled`、`enforcement`、`enabled`、`revision`。
- `platform.Snapshot(ctx, SnapshotFresh|SnapshotCached)` / `PolicySnapshot` / `WithPolicySnapshot` / `PolicySnapshotFrom`：runtime policy + feature 的一致性读取；强路径用 `SnapshotFresh`。
- 新错误 reason：`feature_unknown`（400）、`feature_disabled`（403），已登记 HTTP surface。
- 依赖边界：`config`、`policysettings` 均为叶子包，只依赖标准库；`platform` 消费它们，不反向依赖业务域。
- 已知债务：D1 数据层未落地，生产写入仍 last-write-wins，`PolicySnapshot.Revision` 暂为 0；`welcomeEnabled` 尚无 descriptor；model access 留给 AUTHZ-01。

### 3.4 S3 冻结给后续面的接口

- 包边界：`backend/internal/durablejob` 只依赖标准库和 GORM；不 import task、identity、authz、app、repository、model 或任何业务域。生产表仍归消费者所有。
- 表描述：`durablejob.Table` 用 `Columns` + `Statuses` + `OrderBy` 映射消费者自己的表。必填列 `id`、`status`、`attempts`、`lease_owner`、`lease_expires_at`、`claim_token`、`claim_epoch`、`updated_at`；可选 `next_attempt_at`、`finished_at`、`last_error_code`、`last_error`。
- 生命周期：`New(db)` 接受数据库或已开启事务；`Claim`/`ClaimNext` 原子写 owner、token、epoch、expiry 并 `attempts+1`；`Renew` 只延长租约；`Update` 在租约内写业务列；`Retry` 写 `next_attempt_at` 与错误；`Finish`/`Fail` 做终态 CAS；`ReapExpired` 回收过期 running 行。
-  fencing：所有续租、更新、重试和终态写入都要求 `JobID + Owner + Token + Epoch` 匹配当前行；token/epoch 只用于机械互斥，不能当作用户授权或租户归属证明。
- 时间与退避：所有操作由调用方传入 UTC `now`；原语内部不调用 `time.Now()`。退避只接收调用方算好的 `nextAttemptAt`，不复制 S1 的 `retrypolicy` 公式。
- 终态幂等：同一租约重复写同一终态返回 nil；不同终态返回 `ErrTerminalConflict`。`Retry` 首次成功后重复调用不重写 `next_attempt_at`。
- 事务组合：`SwitchResourceToObjectStorage` 等业务切换必须与 `Finish(done)` 同事务，或按 token/epoch 二次校验；不能先切业务状态再无条件清租约。
- 已知债务：PostgreSQL `FOR UPDATE SKIP LOCKED` 与 `ReapExpired` 原始 SQL 仅由构建保证，无 DSN 时测试跳过；`ClaimNext` 遇到并发抢锁固定重试 4 次且无退避。S4 消费时应补 PostgreSQL 实跑证据。

### 3.5 S2 冻结给后续面的接口

- `correlation`：`IDs{RequestID,TraceID}`、`NewRequestID`、`NewTraceID`、`NormalizeTraceID`、`NormalizeIDs`、`WithRequest(ctx, IDs)`、`IDsFrom(ctx)`、`IDs.Missing()`。handler 中间件只负责写入，业务层只读；缺失时由 `logging.WithRequestContext` 补 ID，业务代码不自行生成。
- `audit`：`Action`、`TargetType`、`Reason`、`Event`、`Metadata`、`NewEvent(...).WithSummary/WithReason/WithCorrelation/WithMetadata`、`Event.Validate`、`SafeSummary`、`SafeMetadataJSON`、`Record`、`Writer`、`WithAudit(ctx, writer, event)`。审计写入失败必须作为操作错误返回，禁止 `_ =` 丢弃。
- `redact`：统一占位符 `redact.Placeholder = "[REDACTED]"`；`Text`、`UserText`（保留 `[链接已隐藏]`/`[地址已隐藏]` 展示别名）、`URL`、`DSN`、`Query`、`Headers`、`HeaderValue`、`Body`、`BodyString`、`NewStream(...).Push`。日志/审计只用 `Text` 系列，用户文案才用 `UserText`。
- `logging`：`Field*` 字段常量（`request_id`、`trace_id`、`task_id`、`run_id`、`provider_request_id`、`channel_id`、`user_id`、`action`、`target_type`、`target_id`、`error_type`、`error_code`、`retryable`、`duration_ms`、`status`、`method`、`path`）、`WithRequestContext`、`RequestAttrs`、`SafeError`、`SafeExcerpt`、`Error`。字段名只能引用常量，不再散写字符串。
- 关联存储：`repository.WriteAudit` 把 `Reason`/`RequestID`/`TraceID` 暂存到 `metadata` 的 `audit_reason`/`audit_request_id`/`audit_trace_id` 保留键。schema owner 扩 `AdminAuditEvent` 列后必须改为直接写列并删除保留键，查询/导出要同时容忍两种形态。
- 已知债务：`AdminAuditEvent` 未加 `Reason`/`RequestID`/`TraceID` 列（迁移未落地）；旧 `appendAdminAudit` 调用点未迁移到 typed `audit.WithAudit`（2026-12-07 复核：`rg -n 'appendAdminAudit\(' backend/internal/app --glob '!*_test.go'` → 32 个文件 53 处；全后端含非 app 为 37 文件 61 处）；`logging.Field*`/`SafeError` 目前只有包内消费者，业务调用点尚未批量迁移；`canvas_storyboard_split.go` 仍有 `context.Background()` 兜底。

### 阶段 A：合同冻结

1. S1 API 错误/reason/重试
2. S5 配置/策略/feature
3. S3 持久作业原语（消费 S1 的纯退避接口）
4. S2 关联/审计/脱敏（消费 S1 的错误投影）
5. S8 插件权限宿主
6. S9a Web 能力与 scope（消费 S1 reason 与 S5 feature）

阶段 A 每个面只要求契约可消费、至少一个真实消费者或页面验证通过；不要求全量迁移。

### 阶段 B：消费者接入

7. S4 资源引用/生命周期（消费 S3）
8. S6 Agent 运行时能力（消费 S1/S5）
9. S7 可观测性/TaskLog（消费 S2）
10. S9b Web 展示与生命周期（消费 S1/S4/S6）

### 阶段 C：低风险收口

11. S10 薄工具/协议辅助
12. 各面旧路径删除、bridge 退场、baseline 下调

## 4. 串行协作规则

- 只允许一个 session 活跃；不要并行创建 worktree，不要让多个面同时改同一基线。
- 每个 session 先读本面施工文档、上位总纲和上一面的交接报告，再开始动手。
- 面间写域不再设锁。跨面接线可以做最小改动，但必须登记，不能把“顺手修复”扩成别的面的重构。
- 外部 task 控制面、identity/authz 轨道的未提交文件只读；不得 stage、commit、回滚或清理。
- 不修改 `backend/internal/app` 作为新能力落点；新能力放 `backend/internal/<capability>`，`app` 只保留组合根和迁移期 bridge。
- 新顶层包必须登记 `backend/internal/architecture/package_roles.go`；baseline 只减不增。
- 不跑全量测试、全仓 build、跨包 sweep；只跑本面受影响窄检查。全量验证留到汇总阶段。
- 不 commit、不 push、不创建分支，除非用户明确要求。
- 完成本面当前阶段即停止，不主动接下一面；由主控唤醒。

### 4.1 Session 唤醒模板

```text
现在轮到你施工。只允许你一个 session 活跃，其他面保持 idle。

施工目录：F:\Trae projects\open-ai-canvas-pr3
本面施工文档：docs/design/foundational-capability-construction-2026-12-06/<本面文档>.md

开工前执行并报告：
  Set-Location 'F:\Trae projects\open-ai-canvas-pr3'
  git rev-parse --show-toplevel
  git rev-parse HEAD
  git status --short

规则：
1. 串行施工，不限制面间写域；跨面接线必须最小并在报告中列出。
2. 不覆盖、不回滚、不清理其他会话或外部 task/identity 轨道的未提交改动。
3. 新能力不得放 internal/app；新顶层包登记 package_roles.go，baseline 只减不增。
4. 只跑本面窄检查；不跑全量 test/build/sweep。
5. 不 commit、不 push、不创建分支。
6. 完成本面当前阶段后停止，报告起始 HEAD、改动路径、真实命令与结果、未完成项/技术债、交接接口。
```

## 5. 文档格式要求

每个面的施工文档至少包含：

1. 目标、非目标、主要落点、外部保护路径、必要跨面接线；
2. 依赖与接口冻结点；
3. 3–6 个原子施工切片（每片列出涉及路径、改动、退出条件、回退）；
4. 消费者迁移顺序和旧路径删除条件；
5. 硬门禁/软门禁，以及后续要跑的窄检查命令（规划阶段不执行）；
6. 与其他面的交接点、串行顺序和汇总阶段责任。

## 6. 验证口径

本轮只写规划文档：不运行 `go test`、`bun test`、`bun run build`、`bun run types:check`、lint、迁移或浏览器验收。文档中的命令是后续施工/汇总阶段的门禁清单，不是本轮已通过证据。

