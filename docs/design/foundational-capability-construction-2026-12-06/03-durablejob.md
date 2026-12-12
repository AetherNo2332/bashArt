# S3 持久作业原语施工文档（durablejob）

> **现状校正（2026-12-11）**：本文是 S3 施工合同快照。落地包为 `backend/internal/durablejob`，运行时 worker 在 `backend/internal/platform/worker_runtime.go`；`internal/app` 已删除（step 18，`9aada8da2`），文中 `app/task_worker.go` 等证据路径失效。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

> 上位总纲：[基础能力前置总纲](../foundational-capability-prerequisites.md)
> 侦察报告：[持久执行](../foundational-capability-recon-2026-12-06/03-execution-runtime.md)、[codegraph 交叉扫描](../foundational-capability-recon-2026-12-06/07-codegraph-crosscut.md)
> 施工编排：[基础能力施工分工编排](README.md)
> 串行裁决：本面主要落点不是文件锁；跨面接线可做最小改动并登记，完成本面当前阶段即停。
> 基线：`pr3` / `codex/pr3-takeover` / `827416222`
> 状态：施工规划文档。本轮只新增本文件，不改代码、不改业务表、不跑 test/build/lint/迁移/多实例实验。

## 1. 目标、非目标与边界

### 1.1 目标

建立一个窄的数据库持久作业原语，只负责后台 job 的领取、租约、续租、重试、终态和过期回收，不接管任何业务状态机。

必须提供的能力：

- `Claim` / `ClaimNext`：按条件领取一条 job，写入 claim token、claim epoch、lease owner、lease expiry，并把 attempts 加一。
- `Renew`：心跳续租；租约过期后旧 claim 必须续租失败。
- `Update`：在租约内做受 fencing 保护的字段写入；不改变状态、attempts 和租约到期时间。
- `Retry`：当前 claim 把 job 退回可重试状态，写 `next_attempt_at` 和错误信息；不增加 attempts。
- `Finish` / `Fail`：终态 CAS，只有当前 claim 能写；重复调用按幂等规则处理。
- `ReapExpired`：回收过期 lease，使 job 重新可领取；不推进 attempts，不做业务终态判断。
- 纯数据库方言适配：SQLite 条件更新、PostgreSQL `FOR UPDATE SKIP LOCKED` 与条件更新。

### 1.2 非目标

- 不新增通用 `jobs` / `durable_jobs` 表，不把短剧、支付、资源、drama、Agent 的 job 行迁移到第二张总表。
- 不拥有业务 payload、优先级、job kind、分池策略、错误分类、用户可见文案、最大重试次数和计费语义。
- 不定义 retry/backoff 公式。纯退避由 S1 的 `retrypolicy` 提供；本面只接收已经计算好的 `nextAttemptAt`。
- 不替换 task 控制面，不定义 task 状态机、task 身份、结果路由、task outbox 或 `ExecutionLease` 的业务含义。
- 不修改 `internal/app` 的能力实现。`internal/app` 只做组合根、worker 启动和依赖注入；新原语只能放 `backend/internal/durablejob`。
- 不在本面修改短剧、支付、资源、drama、Agent 的业务表、model、迁移或 worker。消费者迁移在后续切片执行。
- 不把 claim token 当作授权。它只做写入 fencing，不证明用户归属、租户归属或目标资源权限。

### 1.3 与 task 控制面的硬边界

task 控制面是外部独立轨道，拥有 `tasks` 表、task 状态机、`ExecutionLease`、结果路由和 task outbox。本面的定位是更底层的机械原语：

- task 可以消费 `durablejob` 的 claim/lease/terminal CAS，但 `ExecutionLease` 仍由 task 包铸造和校验，必须继续携带 owner、target、capability、epoch、expiry。
- `durablejob.Lease` 不是 task 的公共合同；handler、前端、Agent 和业务包不得直接拿它当 task 授权。
- 只有 task 包可以按 task 表调用 `durablejob`；其他消费者不得把工作写进 `tasks`，也不得借 `durablejob` 建第二套 task 队列。
- `durablejob` 不得 import `internal/task`、`internal/identity`、`internal/authz`、`internal/app`、`internal/repository`、`internal/model` 或任何业务域包。

## 2. 主要落点与保护路径

### 2.1 本面可写

| 路径 | 用途 |
| --- | --- |
| `backend/internal/durablejob/contract.go` | `Lease`、`Outcome`、`Assignment`、错误类型、公共接口 |
| `backend/internal/durablejob/table.go` | 表描述、列名/状态名校验、索引合同 |
| `backend/internal/durablejob/store.go` | `Claim`/`ClaimNext`/`Renew`/`Update`/`Retry`/`Finish`/`Fail`/`ReapExpired` 的公共流程 |
| `backend/internal/durablejob/dialect_sqlite.go` | SQLite 条件更新与事务内选行 |
| `backend/internal/durablejob/dialect_postgres.go` | PostgreSQL `FOR UPDATE SKIP LOCKED` 与条件更新 |
| `backend/internal/durablejob/*_test.go` | SQLite/PostgreSQL 契约、并发、过期接管、幂等负例 |

`durablejob` 包本身不建生产表。测试可以用临时 fixture 表，但不能把 fixture 表带进生产 schema。

### 2.2 本面禁改

- `backend/internal/app/**`：不新增能力实现、不新增子目录、不把 claim/lease 逻辑写进组合根。
- `backend/internal/model/**`、`backend/internal/database/**`：本面不新增业务列、不分配迁移版本、不改 `schema.go`。
- `backend/internal/repository/**`：本面不修改短剧、支付、资源、drama、Agent 的 repository；消费者迁移切片才改。
- `backend/internal/task/**`、`backend/internal/identity/**`、`backend/internal/authz/**`：外部轨道，本面只定义消费边界。
- `backend/internal/architecture/**`：新包登记和 raw claim SQL 守卫由架构面/汇总阶段处理，本面不直接改。
- `backend/internal/assets/**`：资源生命周期归 S4；本面只提供 job 原语，不碰引用仲裁、删除策略和 representation。
- `web/**`、`scripts/**`、`.github/**`、Compose/Dockerfile、根 README：本面不涉及。
- `docs/` 其他文件：本面只新增本施工文档；消费者迁移时由对应切片更新数据库/API 文档。

### 2.3 必须交接的文件

| 文件/动作 | 交接对象 | 说明 |
| --- | --- | --- |
| `backend/internal/architecture/package_roles.go` 增加 `durablejob` 分类 | 架构守卫面/汇总阶段 | 新顶层包不登记会被 `package_classification` 拦截。建议登记为 `domain`，与 `platform` 同层。 |
| 新增 `durablejob` 的 raw claim SQL 守卫 | 架构守卫面 | 禁止在 `repository`/`app` 新增 `FOR UPDATE SKIP LOCKED`、`lease_expires_at` 条件更新等绕过；只允许 `internal/durablejob` 和已登记消费者适配器。 |
| 消费者迁移版本号 | 汇总阶段 | 本面不占用 `schema_migrations` 版本；各消费者切片按汇总分配的版本新增列和索引。 |
| 消费者数据库文档 | 对应消费者切片 | 新增列、索引、状态（payment `dead`、resource deletion `done`）必须同步 `docs/content/docs/backend/backend-database.mdx`。 |

## 3. 依赖与接口冻结点

### 3.1 S1：纯 retry/backoff

S3 不定义、不复制 backoff 公式。`Retry` 只接收调用方算好的 `nextAttemptAt`：

```go
next := retrypolicy.Next(attempt, retryAfter) // S1 提供
err := store.Retry(ctx, table, lease, next, code, message, nil, now)
```

接口冻结要求：

- S1 负责 `attempt` 的起算语义、指数基数、cap、jitter、`Retry-After` 和“是否可重试”的分类。
- S3 只保证 attempts 在 claim 时加一；`Retry`/`ReapExpired`/`Finish`/`Fail` 不改 attempts。
- 消费者不得在调用 `Retry` 前再自行 `attempts+1`，否则会双计数。
- 如果 S1 尚未落地，S3 的测试可以使用固定 `nextAttemptAt` 或测试桩，但不得在 `durablejob` 里新增第二套 backoff。

### 3.2 数据库前置

- SQLite 必须通过 `database.Open` 打开，沿用 `_txlock=immediate`、`_busy_timeout=5000`、WAL。`durablejob` 的 SQLite claim 依赖 `BEGIN IMMEDIATE` 串行化写入；如果调用方自行打开 deferred 事务，并发测试会暴露 `database is locked`，不能作为生产配置。
- PostgreSQL 使用行级锁和 `FOR UPDATE SKIP LOCKED`。claim 事务只做选行和条件更新，不得在事务内做网络、对象存储或模型调用。
- 时间统一用 UTC，并由调用方传入 `now`。原语内部不调用 `time.Now()`，保证过期、接管和测试可复现。

### 3.3 公共接口（冻结草案）

```go
package durablejob

type Outcome string

const (
	OutcomeSucceeded Outcome = "succeeded"
	OutcomeFailed    Outcome = "failed"
	OutcomeCancelled Outcome = "cancelled"
)

type Columns struct {
	ID             string
	Status         string
	Attempts       string
	NextAttemptAt  string // optional
	LeaseOwner     string
	LeaseExpiresAt string
	ClaimToken     string
	ClaimEpoch     string
	UpdatedAt      string
	FinishedAt     string // optional
	LastErrorCode  string // optional
	LastError      string // optional
}

type Statuses struct {
	Claimable []string
	Running   string
	Retry     string
	Succeeded string // required only when Finish(success) is used
	Failed    string // required only when Fail is used
	Cancelled string // optional
}

type Table struct {
	Name    string
	Columns Columns
	Statuses Statuses
	OrderBy []string
}

type Lease struct {
	JobID     string
	Owner     string
	Token     string
	Epoch     int64
	Attempt   int
	ExpiresAt time.Time
}

type Assignment struct {
	Column string
	Value  any
}

type Filter func(*gorm.DB) *gorm.DB

type ClaimOptions struct {
	Owner    string
	LeaseTTL time.Duration
	Now      time.Time
	Filter   Filter // domain WHERE only; must not change order/limit
}

type Store struct {
	// db, dialect
}

func New(db *gorm.DB) (*Store, error)

func (s *Store) ClaimNext(ctx context.Context, table Table, opts ClaimOptions) (Lease, error)
func (s *Store) Claim(ctx context.Context, table Table, id string, opts ClaimOptions) (Lease, error)
func (s *Store) Renew(ctx context.Context, table Table, lease Lease, ttl time.Duration, now time.Time) (Lease, error)
func (s *Store) Update(ctx context.Context, table Table, lease Lease, fields []Assignment, filter Filter, now time.Time) error
func (s *Store) Retry(ctx context.Context, table Table, lease Lease, nextAttemptAt time.Time, code, message string, fields []Assignment, now time.Time) error
func (s *Store) Finish(ctx context.Context, table Table, lease Lease, outcome Outcome, fields []Assignment, now time.Time) error
func (s *Store) Fail(ctx context.Context, table Table, lease Lease, code, message string, fields []Assignment, now time.Time) error
func (s *Store) ReapExpired(ctx context.Context, table Table, now time.Time, limit int) (int, error)
```

`Update` 是六个重点操作之外的补充，但不可省：短剧需要在租约内写 `task_id`/`payload_json`，资源需要在同一事务里做最终切换，drama 需要字段级绑定。没有 `Update`，调用方只能绕开 fencing 或把业务字段塞进 `Renew`，两种都会破坏边界。

### 3.4 语义表

| 操作 | 前置条件 | 写入 | attempts | token/epoch | 幂等语义 |
| --- | --- | --- | --- | --- | --- |
| `ClaimNext` | 状态可领取，或 running 且 lease 过期；`next_attempt_at` 到期（若列存在）；业务 filter 匹配 | 状态改为 running；写 owner、token、epoch、expiry；attempts+1；清空 finished_at | +1 | 新 token；epoch+1 | 不幂等；调用方必须保存返回的 Lease。丢失 Lease 只能等租约过期。 |
| `Claim` | 同 `ClaimNext`，但固定 job ID | 同上 | +1 | 新 token；epoch+1 | 不幂等；用于支付 callback 立即处理等已知 ID 场景。 |
| `Renew` | 当前 token/epoch/owner 匹配；状态 running；lease 未过期 | 只延长 `lease_expires_at` 和 `updated_at` | 不变 | 不变 | 同一 lease 重复续租成功；过期后失败。 |
| `Update` | 同 `Renew`，并可附加业务 filter | 只写允许的业务列和 `updated_at` | 不变 | 不变 | 不是生命周期幂等 API；重复调用由业务 filter/读回判断。 |
| `Retry` | 同 `Renew` | 状态改为 retry 状态；写 `next_attempt_at`、错误码/文本；清空 lease owner/expiry | 不变 | 保留最后 claim 的 token/epoch | 第一次成功后，重复同 lease 调用返回 nil，不重写 `next_attempt_at`。 |
| `Finish` | 同 `Renew` | 状态改为 succeeded/cancelled；写 finished_at、结果字段；清空 lease | 不变 | 保留最后 claim 的 token/epoch | 同一终态重复调用返回 nil；不同终态返回 `ErrTerminalConflict`。 |
| `Fail` | 同 `Renew` | 状态改为 failed；写错误、finished_at、结果字段；清空 lease | 不变 | 保留最后 claim 的 token/epoch | 同 `Finish`。 |
| `ReapExpired` | 状态 running；`lease_expires_at <= now` | 状态改为 retry 状态；清空 lease；写 `lease_expired` 机械错误码；`next_attempt_at=now`（若列存在） | 不变 | 保留 token/epoch，等下一次 claim 递增 | 条件更新；重复调用返回 0，不重复写。 |

### 3.5 错误语义

| 错误 | 含义 | 调用方动作 |
| --- | --- | --- |
| `ErrNoJob` | `ClaimNext` 没有可领取行 | 正常退避/等待下一 tick |
| `ErrNotClaimable` | 指定 job 当前不可领取（已租、未到期、终态、filter 不匹配） | 不重试同一 ID；按业务决定等待或放弃 |
| `ErrStaleClaim` | token/epoch/owner 不匹配 | 立即停止本轮写入；不得覆盖新 claim |
| `ErrLeaseExpired` | 当前 claim 的 lease 已过期 | 立即停止；不得 Renew/Update/Retry/Finish/Fail |
| `ErrTerminalConflict` | 同一 claim 已写入不同终态，或终态行被另一 claim 改写 | 读回终态；不得覆盖 |
| `ErrUnsupportedOutcome` | Table 未配置该终态 | 配置错误；启动/测试期暴露 |
| `ErrInvalidTable` | 表名/列名/状态名非法或缺少必需列 | 启动/测试期暴露 |
| `ErrUnsupportedDialect` | 非 sqlite/postgres | 启动期失败，不静默降级 |

### 3.6 表描述示例

短剧：

```go
var shortplayJobs = durablejob.Table{
	Name: "shortplay_jobs",
	Columns: durablejob.Columns{
		ID:             "id",
		Status:         "status",
		Attempts:       "attempt",
		LeaseOwner:     "lease_owner",
		LeaseExpiresAt: "lease_expires_at",
		ClaimToken:     "claim_token",
		ClaimEpoch:     "claim_epoch",
		UpdatedAt:      "updated_at",
		FinishedAt:     "finished_at",
		LastError:      "last_error",
	},
	Statuses: durablejob.Statuses{
		Claimable: []string{"queued"},
		Running:   "running",
		Retry:     "queued",
		Succeeded: "succeeded",
		Failed:    "failed",
		Cancelled: "canceled",
	},
	OrderBy: []string{"created_at", "id"},
}
```

支付 inbox：

```go
var paymentInbox = durablejob.Table{
	Name: "payment_notifications",
	Columns: durablejob.Columns{
		ID:             "id",
		Status:         "status",
		Attempts:       "attempts",
		NextAttemptAt:  "next_attempt_at",
		LeaseOwner:     "lease_owner",
		LeaseExpiresAt: "lease_expires_at",
		ClaimToken:     "claim_token",
		ClaimEpoch:     "claim_epoch",
		UpdatedAt:      "updated_at",
		FinishedAt:     "processed_at",
		LastError:      "last_error",
	},
	Statuses: durablejob.Statuses{
		Claimable: []string{"pending", "failed"},
		Running:   "processing",
		Retry:     "failed",
		Succeeded: "processed",
		Failed:    "dead", // 新增终态；failed 仍是可重试状态
	},
	OrderBy: []string{"next_attempt_at", "created_at", "id"},
}
```

### 3.7 必需列与索引合同

所有采用该原语的 job 表必须具备：

- `id`：主键。
- `status`：状态列。
- `attempts`（或短剧的 `attempt`）：整数，claim 时原子加一。
- `lease_owner`：字符串，诊断用；fencing 不依赖它。
- `lease_expires_at`：可空时间。
- `claim_token`：随机 128-bit token 的十六进制/URL-safe 编码，建议 `size:64`。
- `claim_epoch`：int64，每次成功 claim 递增。
- `updated_at`：时间。
- 可选：`next_attempt_at`、`finished_at`、`last_error_code`、`last_error`。

建议索引：

- `(status, next_attempt_at, created_at)`：due 扫描。
- `(status, lease_expires_at)`：过期回收。
- 业务过滤列（如 `kind`、`project_id`）与 due 列的组合索引，由消费者按自己的查询补。

`durablejob.ValidateTable` 至少校验标识符、必需列和状态映射；消费者迁移测试再校验索引存在。

### 3.8 状态机

```text
claimable (pending/queued/failed)
  --Claim--> running (token, epoch, owner, lease)
  --Renew--> running (lease extended)
  --Update--> running (business fields only)
  --Retry--> claimable (next_attempt_at, lease cleared)
  --Finish--> succeeded/cancelled (terminal, token/epoch retained)
  --Fail--> failed (terminal, token/epoch retained)
  --lease expiry--> claimable (takeover; old token/epoch becomes stale)

running --ReapExpired--> claimable (lease_expired, lease cleared)
```

硬规则：

- 同一 job 任意时刻至多一个有效 claim。
- lease 过期后，旧 claim 的 `Renew`、`Update`、`Retry`、`Finish`、`Fail` 全部失败；不是等到新 claimant 接管才失败。
- 新 claim 成功后 epoch 必须递增；旧 token/epoch 永远不能写新状态。
- terminal 行不再可 claim；重复终态调用只允许同一 token/epoch 的幂等返回。

### 3.9 SQLite / PostgreSQL 差异

| 关注点 | SQLite | PostgreSQL |
| --- | --- | --- |
| 选行 | `BEGIN IMMEDIATE` 下先 `SELECT ... LIMIT 1`，再条件 `UPDATE ... WHERE id=? AND 可领取`；写事务串行化 | `SELECT ... FOR UPDATE SKIP LOCKED LIMIT 1`，再条件 `UPDATE ... WHERE id=? AND 可领取`；两个 claimant 拿到不同行 |
| 指定 ID claim | 条件 `UPDATE ... WHERE id=? AND 可领取` | 同左；不用 `SKIP LOCKED`，不可领取时返回 `ErrNotClaimable` |
| 过期接管 | `status=running AND (lease_expires_at IS NULL OR lease_expires_at <= now)` | 同左 |
| 时间比较 | 统一传 UTC `time.Time` 参数，不用 `CURRENT_TIMESTAMP` | 同左；列用 `timestamptz` 语义 |
| 行数判断 | `RowsAffected` | `RowsAffected`；可用 `RETURNING` 回读，但不能只依赖 `RETURNING` 判断业务冲突 |
| 并发失败 | busy/locked 由 `_busy_timeout` + immediate 事务处理；claim 事务要短 | 行锁等待由数据库处理；不要在 claim 事务内做网络 I/O |
| 索引 | 组合索引 + 条件更新 | 组合索引 + 部分索引可按消费者需要补 |

### 3.10 安全与归属边界

- `durablejob` 不接收 `userID` 作为授权依据；它只执行表描述上的机械条件。
- `Filter` 只允许业务谓词（`kind`、`project_id`、`attempts < max` 等），不得引用/覆盖 fencing 列，不得改变排序和分页。
- 全局 worker 可以跨用户领取，但业务副作用前必须由域服务重新校验资源归属、目标授权和当前策略。
- claim token/epoch 不是 capability，不得返回给浏览器或写入公开日志。
- `Assignment` 禁止写核心列（`id`、`status`、`attempts`、`next_attempt_at`、`lease_owner`、`lease_expires_at`、`claim_token`、`claim_epoch`、`updated_at`、`finished_at`、`last_error_code`、`last_error`、`created_at`），防止调用方绕开 CAS。

## 4. 原子施工切片

### S3-1：合同、表描述与校验

- 路径：`backend/internal/durablejob/contract.go`、`table.go`、`errors.go`、`table_test.go`。
- 改动：
  - 冻结 `Lease`、`Outcome`、`Assignment`、`Table`、`Columns`、`Statuses`、错误类型和公共方法签名。
  - 实现标识符校验（小写 snake_case）、必需列校验、状态映射校验、保留列校验。
  - 实现 `ValidateTable` 的纯逻辑部分；不连接数据库。
  - 明确 `Filter` 只加 WHERE、`Assignment` 不写核心列。
- 退出条件：
  - 非法表名/列名、缺必需列、空状态、保留列写入全部被测试拒绝。
  - `go test ./internal/durablejob -run 'Contract|Table' -count=1` 通过。
- 回退：删除包内文件；无 schema、无业务影响。

### S3-2：SQLite 条件更新适配

- 路径：`backend/internal/durablejob/store.go`、`dialect_sqlite.go`、`sqlite_test.go`。
- 改动：
  - 实现 `ClaimNext`/`Claim` 的 SQLite 事务内选行 + 条件更新。
  - 实现 `Renew`/`Update`/`Retry`/`Finish`/`Fail`/`ReapExpired` 的单条件 UPDATE。
  - 0 行时在同一事务内读回并分类 `ErrStaleClaim`/`ErrLeaseExpired`/`ErrTerminalConflict`。
  - attempts 只在 claim 成功时 +1；token 随机生成；epoch 原子 +1。
- 退出条件：
  - 两个 claimant 只有一个成功；第二个得到 `ErrNoJob` 或 `ErrNotClaimable`。
  - 过期后旧 lease 的 Renew/Update/Retry/Finish/Fail 全部失败；新 claim 可接管。
  - Finish/Fail/Retry 重复调用按幂等矩阵返回。
  - `go test ./internal/durablejob -run SQLite -count=1` 通过。
- 回退：删除 SQLite 适配文件；合同和测试保留。

### S3-3：PostgreSQL 条件更新适配

- 路径：`backend/internal/durablejob/dialect_postgres.go`、`postgres_test.go`。
- 改动：
  - 实现 `FOR UPDATE SKIP LOCKED` 选行；条件 UPDATE 仍带完整可领取谓词。
  - 与 SQLite 共用 `store.go` 的状态机、错误分类和幂等规则。
  - 使用隔离 schema 的测试夹具，避免污染 `canvas_event_integration` 的公共表。
- 退出条件：
  - 两个连接并发 claim 不拿同一行；指定 ID claim 只有一个成功。
  - 过期接管、旧 claim 写入失败、终态 CAS、ReapExpired 幂等与 SQLite 结果一致。
  - `CANVAS_TEST_POSTGRES_DSN` 已设置时 `go test ./internal/durablejob -run Postgres -count=1` 通过；CI 不得以未设置跳过当作通过。
- 回退：删除 PostgreSQL 适配文件；SQLite 合同不受影响。

### S3-4：不变量矩阵、消费者夹具与守卫交接

- 路径：`backend/internal/durablejob/invariants_test.go`、`fixture_test.go`、`README.md`（包内说明，可选）。
- 改动：
  - 建立跨方言的不变量矩阵：双 claimant、过期接管、旧 claim 写失败、attempts 只加一次、due 时间、terminal CAS、重复调用幂等、ReapExpired 幂等。
  - 提供测试夹具：创建最小 job 表、插入 claimable/running/terminal 行、模拟过期 lease。
  - 给出短剧、支付、资源、drama、Agent tool 的 `Table` 描述样例和迁移列清单。
  - 向架构面提交 raw claim SQL 守卫需求；本切片不直接改 `internal/architecture`。
- 退出条件：
  - 同一套表驱动测试在 SQLite/PostgreSQL 上通过。
  - 每个消费者样例的列名、状态映射、索引合同被测试覆盖。
  - 包内无业务 import；`go list -deps` 不出现 `internal/app`、`internal/repository`、`internal/model`、`internal/task`、`internal/identity`、`internal/authz`。
- 回退：删除测试夹具/样例；不改变运行时。

## 5. 消费者迁移顺序与禁改文件

迁移顺序按“价值/风险比”和依赖关系排列。每个消费者都先加可空列和索引，再切写路径，最后删除旧路径。迁移期间旧 worker 必须 drain，禁止新旧二进制混跑 token-only 写路径。

### 5.1 第一批：shortplay

为什么先做：

- 现有 `ClaimShortplayJob` 只有 `queued -> running` 条件更新，`FinishShortplayJob` 只按 id 写终态，缺 claim token/terminal CAS，范围小、负例清晰。
- 已有 `attempt`、dedupe key、task binding 和资产 CAS，适合作为第一个真实消费者。
- 需要验证两阶段流程：queued 领取并提交任务，running 等待结果时由轮询 worker 接管；这会同时验证 epoch 接管和 `Update` fencing。

改动范围：

- `backend/internal/model/models_shortplay.go`：给 `ShortplayJob` 增加 `lease_owner`、`lease_expires_at`、`claim_token`、`claim_epoch`；可选 `next_attempt_at`。
- `backend/internal/database/migrations_zzzzz_shortplay.go` 或汇总分配的新迁移：加列和 `(status, lease_expires_at)`、`(kind, status, created_at)` 索引。
- `backend/internal/repository/repository_shortplay_jobs.go`：`ClaimShortplayJob`、`RunningShortplayJob`、`FinishShortplayJob`、`FinishUnboundShortplayJob`、`FailOrphanedShortplayJob`、`ReleaseShortplayJob`、`LinkShortplayJobTaskIfEmpty` 改为消费 `durablejob`。
- `backend/internal/shortplay/**` 或 `backend/internal/taskadapters/shortplay/**`：放 `Table` 描述和 job lease 适配器；`internal/app/shortplay_*_worker.go` 只保留循环和 wiring。

关键行为：

- dispatcher 用 `ClaimNext` + filter `kind=? AND status=queued` 领取；创建任务后必须在同一事务内用 `Update` 写 `task_id`/`payload_json`，并带 claim lease。
- 轮询 worker 用 `ClaimNext` + filter `kind=? AND status=running AND COALESCE(task_id,'')<>''` 领取过期 lease；旧 dispatcher 的 token/epoch 立即失效。
- 终态 `Finish`/`Fail` 必须带 token/epoch；重复结果回放返回 nil，不覆盖已收口状态。
- `ReleaseShortplayJob` 映射为 `Retry`（nextAttemptAt=now，空错误码），不再直接改 status。
- 资产状态投影和 job 终态尽量同事务；如果跨表无法同事务，资产侧必须有自己的幂等/CAS，不得只靠 job 状态。

禁改文件：

- `backend/internal/durablejob/**`（只消费，不改原语）。
- `backend/internal/repository/payment.go`、`resource_offload.go`、`resource_deletion.go`、`repository_drama_queries.go`、`agent_scheduler.go`。
- `backend/internal/app/payment*.go`、`resource_*.go`、`drama_*.go`、`agent_*.go`。
- `backend/internal/task/**`、`backend/internal/identity/**`、`backend/internal/authz/**`。
- `web/**`、`internal/assets/**`。

旧路径删除条件：

- 三个 shortplay worker 都不再调用无 token 的 `ClaimShortplayJob`/`FinishShortplayJob`。
- `RunningShortplayJob` 无 lease 查询删除；`FinishShortplayJob` 的 `WHERE id=?` 删除。
- 至少一个发布周期内保留旧路径开关；确认无迟到 writer 后再删。

### 5.2 第二批：payment inbox

为什么第二：

- 支付 callback 与 15 秒 worker 可并发处理同一通知；现有 `CompletePaymentNotification`/`RetryPaymentNotification` 只按 id 更新，是高风险 fencing 缺口。
- 支付金额、验签、订单状态和幂等入账仍属于 payment 域；本切片只补 inbox claim/lease/terminal CAS。
- 需要新增 `processing` 状态和终态 `dead`（或 `exhausted`），否则 `failed` 同时承担“可重试”和“终态”会破坏状态机。

改动范围：

- `backend/internal/model/models_payment.go`：`PaymentNotification` 增加 `lease_owner`、`lease_expires_at`、`claim_token`、`claim_epoch`；状态增加 `processing` 和终态 `dead`。
- `backend/internal/repository/payment.go`：`PendingPaymentNotifications` 改为 `ClaimNext`；`CompletePaymentNotification`/`RetryPaymentNotification` 改为 token/epoch CAS；新增 `FailPaymentNotification` 写 `dead`。
- `backend/internal/app/payment.go`、`payment_worker.go`：callback 保存 inbox 后用 `Claim` 立即处理；worker 用 `ClaimNext`；并发失败方不再处理。
- `backend/internal/payment/inbox/**` 或等价域包：放 `Table` 描述和 inbox 适配器；`internal/app` 只 wiring。

关键行为：

- 唯一键 `(provider_id, provider_event_id)` 保留；重复通知仍只入一条 inbox。
- `Claim` 成功才允许 `applyPaymentResult`；`Finish(processed)` 必须带 token/epoch。
- `Retry(failed, next_attempt_at)` 不增加 attempts；attempts 只在 claim 时 +1。
- attempts 达到上限后，worker 先 claim，再 `Fail(dead)`；不能用 `failed` 作为终态。
- `applyPaymentResult` 与 inbox 终态尽量同事务；如果保留分开写，ledger 唯一引用仍是最后防线，且迟到 failed 不得回退 processed。

禁改文件：

- `backend/internal/durablejob/**`。
- 短剧、资源、drama、Agent 的 model/repository/worker 文件。
- `backend/internal/task/**`、`backend/internal/identity/**`、`backend/internal/authz/**`。
- `backend/internal/app/task_*.go`、`backend/internal/repository/repository_tasks.go`。
- `web/**`、支付渠道协议/验签/金额换算文件（只改 inbox 状态，不改支付业务）。

旧路径删除条件：

- callback 与 worker 都走 claim；`PendingPaymentNotifications` 的无 claim 扫描删除。
- `CompletePaymentNotification(id)`/`RetryPaymentNotification(id)` 的无 token 版本删除。
- `failed` 不再被当作终态；`dead` 的读路径和后台展示补齐。

### 5.3 第三批：resource offload/deletion

为什么第三：

- offload lease 15 分钟但没有 Renew，上传 10 分钟可能跨过 TTL；最终 `SwitchResourceToObjectStorage` 不对 claim 做 fencing。
- deletion lease 2 分钟，删除对象可能慢于 TTL；完成动作当前是删行，缺终态幂等。
- 需要验证长任务续租、跨表事务和对象删除幂等，复杂度高于 shortplay/payment。

归属说明：

- 本切片是 S3 与 S4 的联合切片：S3 提供原语和 job fencing；S4 拥有资源引用、删除仲裁、representation 和存储投递。S3 不修改 `internal/assets/**`。
- 文件冲突时，`internal/assets/**` 归 S4；`repository/resource_offload.go`、`resource_deletion.go` 和对应 worker 的 lease 改造由本切片与 S4 共同评审。

改动范围：

- `backend/internal/model/models_resource_offload.go`、`models_project.go`（`ResourceDeletionJob`）：增加 `claim_token`、`claim_epoch`；deletion 增加 `done` 终态（推荐）或受控删行终结。
- `backend/internal/repository/resource_offload.go`、`resource_deletion.go`：claim/retry/finish 改为 `durablejob`；offload 的 `SwitchResourceToObjectStorage` 与 `Finish` 同事务，或至少在资源切换条件中校验当前 job token/epoch。
- `backend/internal/app/resource_offload_worker.go`、`resource_deletion_worker.go`：按 lease/3 周期 Renew；上传/删除期间保持心跳；终态写入带 lease。
- 迁移：加列和 `(status, lease_expires_at)`、`(status, next_attempt_at, created_at)` 索引。

关键行为：

- offload 上传前 claim；上传中每 1/3 lease 续租；上传成功后在同一事务内 `Finish(done)` + 切换资源行。切换失败则回滚并 `Retry` 或取消。
- offload 的本地文件丢失仍走 `Fail(failed)`；资源行标记失败和 job 终态在同一事务或按幂等顺序执行。
- deletion 每 1/3 lease 续租；对象删除是幂等操作（不存在视为成功）；完成后 `Finish(done)`，延迟清理 done 行，而不是直接按 owner 删行。
- 旧 worker 的 owner-only `Finish`/`Complete` 必须删除；所有终态写都带 token/epoch。

禁改文件：

- `backend/internal/durablejob/**`。
- `backend/internal/assets/**`（S4 主要落点）。
- 短剧、支付、drama、Agent 的 model/repository/worker。
- `backend/internal/task/**`、`backend/internal/identity/**`、`backend/internal/authz/**`。
- 存储 provider 枚举、OSS 凭据读取和投递策略（归 storage/assets）。

旧路径删除条件：

- `ClaimNextResourceOffloadJob`/`ClaimNextResourceDeletionJob` 的手写方言 SQL 删除。
- `FinishResourceOffloadJob`/`RetryResourceOffloadJob` 的 owner-only 条件删除。
- `CompleteResourceDeletionJob` 的 owner-only 删行删除，改为 `Finish(done)` + 清理。
- `SwitchResourceToObjectStorage` 不再只按资源行条件切换；必须与 job lease 同事务或带 job token/epoch 子查询。

### 5.4 第四批：drama

为什么第四：

- drama 有项目级 2 分钟 Redis 锁、无续租，running/finished job 仍整行 `Save`；需要同时处理项目互斥和 job 字段级 CAS。
- 分池、优先级、等待原因和业务预算必须留在 drama 域，不能塞进 `durablejob`。

改动范围：

- `backend/internal/model/models_drama.go`：`DramaJob` 增加 `lease_owner`、`lease_expires_at`、`claim_token`、`claim_epoch`、`next_attempt_at`（可选）。
- `backend/internal/repository/repository_drama_queries.go`：`SaveDramaJob` 的整行写改为字段级 `Update`/`Retry`/`Finish`/`Fail`；`BindDramaJobTask` 增加 token/epoch；`RecordDramaJobCost` 用 lease + attempts_json 条件。
- `backend/internal/app/drama_orchestrator.go`、`drama_dispatch*.go`、`drama_task_persistence.go`：tick 期间续租项目锁；job 写入带 claim lease；终态不再整行 Save。
- 迁移：加列和 `(project_id, status, created_at)`、`(status, lease_expires_at)` 索引。

关键行为：

- 项目锁可以继续用 Redis `Coordinator`，但必须续租；如果改为数据库项目 lease，单独建 drama 域表，不要把项目行塞进 `durablejob` 的 job 表。
- job 派发、绑定 task、成本记录、成功/失败/取消都用当前 lease 的 token/epoch；迟到 writer 不得覆盖。
- `BindDramaJobTask` 保留 expected status/task_id，再叠加 token/epoch；`RecordDramaJobCost` 保留 attempts_json 乐观锁。
- 分池优先级、等待原因和预算仍在 drama 域；`Table.OrderBy` 只决定领取顺序，不解释业务优先级。

禁改文件：

- `backend/internal/durablejob/**`。
- 短剧、支付、资源、Agent 的 model/repository/worker。
- `backend/internal/task/**`、`backend/internal/identity/**`、`backend/internal/authz/**`。
- `backend/internal/app/drama_dispatch.go` 的分池策略（只加 lease 接线，不改策略）。
- `web/**`、计费/订单文件。

旧路径删除条件：

- running/finished 路径不再调用整行 `SaveDramaJob`。
- `BindDramaJobTask`/`RecordDramaJobCost` 的旧条件保留但必须叠加 lease；确认所有调用点迁移后删除无 lease 版本。
- 项目锁续租或数据库项目 lease 生效后，删除固定 TTL 无续租路径。

### 5.5 第五批：Agent tool operation

为什么最后：

- Agent tool op 已有 lease/renew 和审批/回执/wake 语义，改动容易影响 Agent 运行、审批和回执；应先让前四个消费者证明原语。
- 它需要 attempts、next_attempt_at、最大预算和 pending 重试；同时必须保留现有 45 秒 lease、审批和回执。

改动范围：

- `backend/internal/model/agent_scheduler.go`：`AgentToolOperation` 增加 `claim_token`、`claim_epoch`、`attempts`、`next_attempt_at`。
- `backend/internal/repository/agent_scheduler.go`：`ClaimAgentToolOperation`、`RenewAgentToolOperation`、`FinishAgentToolOperation` 改为 `durablejob`；`AgentToolOperations` 的无 claim 扫描删除或改为辅助查询。
- `backend/internal/app/agent_scheduler.go`：失败转 pending 改为 `Retry`，终态改为 `Finish`/`Fail`；`agentwake.Append` 与终态/重试同事务。
- 迁移：加列和 `(status, lease_expires_at)`、`(status, next_attempt_at)` 索引。

关键行为：

- 保留 45 秒 lease 和现有 renew；pending 重试使用 S1 的退避，attempts 由 claim 递增。
- 达到最大尝试次数后 `Fail(failed)`；工具业务失败分类、审批、回执和只读规则仍在 Agent 域。
- `agentwake.Append` 必须与 `Finish`/`Retry`/`Fail` 同事务，避免状态已变但 wake 丢失。
- 不重写 Agent message queue；它是正面参照（`dispatch_token`、revision、lease、attempts、next_attempt_at），不是本切片的迁移对象。

禁改文件：

- `backend/internal/durablejob/**`。
- `backend/internal/app/agent_message_dispatch.go`、`backend/internal/repository/agent_message_queue.go`（消息队列保持现状）。
- `backend/internal/identity/worker/**`、`backend/internal/agentreceipt/**`、`backend/internal/agentcontext/**`、`backend/internal/agentmemory/**`。
- `backend/internal/task/**`、`backend/internal/identity/**`、`backend/internal/authz/**`。
- 短剧、支付、资源、drama 的业务文件。
- `web/**`、Agent 前端展示。

旧路径删除条件：

- `ClaimAgentToolOperation`/`FinishAgentToolOperation` 的 owner-only 条件删除。
- `AgentToolOperations` 的无 claim 扫描删除，或降级为只读诊断。
- pending 固定 5 秒逻辑由 S1 退避替代；确认审批/回执/wake 测试通过后删除。

### 5.6 未来消费者：task 控制面

task 控制面由外部轨道负责，不在本面首批迁移：

- task 的 `ClaimNext` 应调用 `durablejob` 对 `tasks` 表做 claim，而不是继续手写 `SKIP LOCKED` 分支。
- `ExecutionLease` 包装 `durablejob.Lease`，并继续携带 owner、target、capability、epoch、expiry；`durablejob.Lease` 不直接暴露给 handler/前端。
- task 的取消、provider cancellation、outbox、计费和结果路由仍归 task；`durablejob` 不定义这些状态。
- task 迁移前，本面不得修改 `backend/internal/task/**`、`backend/internal/repository/repository_tasks.go`、`backend/internal/model/models_task.go`。

### 5.7 迁移批次总表

| 顺序 | 消费者 | 核心收益 | 主要风险 | 前置 |
| --- | --- | --- | --- | --- |
| 1 | shortplay | claim token + 终态 CAS；两阶段接管 | 旧 running 行无 lease；dispatcher/poller 交接 | S3-1/S3-2/S3-3 |
| 2 | payment inbox | callback/worker 单 claim；processed 不被迟到 failed 回退 | 新增 processing/dead 状态；旧 callback 混跑 | shortplay 验证 + 支付域评审 |
| 3 | resource offload/deletion | 长任务续租；最终切换/删除 fencing | 跨表事务；对象删除幂等；S4 文件归属 | payment 验证 + S4 协调 |
| 4 | drama | 项目锁续租；job 字段级 CAS | 整行 Save 调用点多；分池策略不能动 | resource 验证 |
| 5 | Agent tool op | attempts/next/max budget；终态与 wake 同事务 | 审批/回执/wake 语义 | drama 验证 + Agent 域评审 |
| 未来 | task | ExecutionLease 消费原语，去掉手写 claim | 外部轨道；授权/结果路由复杂 | task 控制面合同冻结 |

## 6. 硬门禁、软门禁与验证命令

### 6.1 硬门禁

| 门禁 | 证据要求 |
| --- | --- |
| 两个 claimant 只有一个成功 | SQLite/PostgreSQL 各一组双连接测试；同一 job 只能返回一个 Lease |
| 旧 claim 写入失败 | lease 过期后旧 token/epoch 的 Renew/Update/Retry/Finish/Fail 全部失败 |
| 过期接管不双写 | 新 claim 成功后旧 writer 不能改状态、payload、错误或终态 |
| terminal CAS | 只有当前 token/epoch 能写终态；不同终态不能互相覆盖 |
| 重复调用幂等 | Finish/Fail/Retry 同 lease 重复调用按矩阵返回；ReapExpired 重复调用返回 0 |
| attempts 只加一次 | claim 成功 +1；Retry/Reap/Finish/Fail 不变；消费者不再自行 +1 |
| due/next attempt | `next_attempt_at` 未到期不可领取；Retry 写入后按 due 生效 |
| payment 不双处理 | callback 与 worker 并发只有一个 claim；processed 不被迟到 failed 回退；dead 是唯一终态失败 |
| resource 切换一致 | offload 的 `Finish(done)` 与资源切换同事务或带 job token/epoch 条件 |
| drama 不整行覆盖 | running/finished 路径不再 `SaveDramaJob` 整行写 |
| Agent wake 一致 | tool op 终态/重试与 `agentwake.Append` 同事务 |
| 无第二套 task 控制面 | `durablejob` 不 import task/identity/authz；task 文件未在本面修改 |
| 架构落点 | 新包登记 `package_roles.go`；`internal/app` 无新增能力文件 |

### 6.2 软门禁

- 消费者迁移可以分批红/绿，但每条旧路径必须有债务 ID、owner、影响、退出阶段和退出条件。
- 不得删除断言、跳过过期/重复/双 claimant 负例、放宽 fail-closed 或用 happy path 代替。
- 未迁移消费者不要求一次全绿；但汇总阶段必须关闭所有软门禁债务。

### 6.3 窄检查命令（规划阶段不执行）

S3 本面：

```powershell
cd backend
gofmt -l internal/durablejob
go vet ./internal/durablejob
go test ./internal/durablejob -count=1
go test -race ./internal/durablejob -count=1
```

PostgreSQL：

```powershell
cd backend
$env:CANVAS_TEST_POSTGRES_DSN = '<isolated test dsn>'
go test ./internal/durablejob -run Postgres -count=1
```

架构守卫（新包登记后）：

```powershell
cd backend
go test -count=1 ./internal/architecture
```

消费者专项（按切片替换为具体测试名）：

```powershell
cd backend
go test ./internal/repository -run 'Shortplay.*(Claim|Finish|Lease)' -count=1
go test ./internal/repository -run 'Payment.*(Claim|Notification)' -count=1
go test ./internal/repository -run 'Resource.*(Offload|Deletion)' -count=1
go test ./internal/repository -run 'Drama.*Job' -count=1
go test ./internal/repository -run 'Agent.*ToolOperation' -count=1
```

汇总阶段（不在本面执行）：

```powershell
bun scripts/verify-before-push.mjs --base origin/main --mode full --plan-only
```

CI 必须实际设置 PostgreSQL DSN；`skip` 不能当作通过。S3 只跑本包和架构窄检查，不跑全量、不做多实例实验、不跑迁移回放；宽跑由汇总阶段统一调度。

## 7. 交接点与冲突规避

| 面/轨道 | 交接内容 | 冲突规避 |
| --- | --- | --- |
| S1 retrypolicy | `Retry` 的 `nextAttemptAt` 由 S1 计算；S3 不定义 backoff | 不新增 `durablejob/backoff.go`；消费者不双加 attempts |
| S2 correlation/audit | job 事件和审计由消费者发射；S3 不建第二日志出口 | 不在 `durablejob` 里写业务日志/审计 |
| S4 assets | resource offload/deletion 的业务仲裁、representation、删除策略归 S4 | S3 不修改 `internal/assets/**`；resource 切片联合评审 |
| S5 config/policy | 迁移开关、最大尝试次数、保留期由配置/域策略提供 | S3 不读 env、不定义默认策略 |
| S6 Agent runtime | Agent tool op 的审批、回执、工具能力归 Agent 域 | S3 只改 tool op 的 claim/attempt/terminal；不改 `agentreceipt` |
| S7 observability/TaskLog | `ReapExpired` 返回 count，消费者发指标/事件 | S3 不新增指标注册表 |
| 架构守卫 | 新包登记 + raw claim SQL 规则 | 架构面改 `internal/architecture/**`；S3 只提交需求 |
| 汇总阶段 | 迁移版本号、全量验证、baseline 下调 | 消费者切片不自行占用版本；汇总统一分配 |

## 8. 风险与回退

| 风险 | 处理 |
| --- | --- |
| 滚动发布期间旧二进制按 owner/id 写终态，绕过 token | 每个消费者迁移前 drain 旧 worker；禁止新旧二进制混跑 token-only 写路径。回退时先停新 worker，再回旧代码；列保留。 |
| SQLite `database is locked` | 使用 `database.Open` 的 immediate 事务；claim 事务只做选行/更新；不把网络 I/O 放进事务。 |
| PostgreSQL 长事务持锁 | claim 事务短；上传/模型调用在事务外；Renew 独立执行。 |
| attempts 双计数 | 统一 claim +1；删除消费者的 attempts+1；专项测试断言。 |
| payment `failed` 既重试又终态 | 新增 `dead` 终态；`failed` 只做可重试；读路径/后台展示同步。 |
| resource deletion 完成即删行 | 推荐增加 `done` 终态并延迟清理；如果坚持删行，必须提供受控的 token/epoch 删行终结操作，不能 owner-only delete。 |
| shortplay 两阶段 claim 造成旧 dispatcher 迟到写 | dispatcher 写 `task_id` 用 `Update` + filter；轮询 worker 接管后 epoch 递增；旧 token 写入失败。 |
| drama 项目锁和 job lease 混淆 | 项目锁继续用 Redis/Coordinator 并续租，或单独建项目 lease 表；不把项目行当 job。 |
| Agent tool 终态与 wake 分叉 | 同事务调用 `Finish`/`Retry`/`Fail` 和 `agentwake.Append`；失败整体回滚。 |
| 迁移回滚丢数据 | 只加可空列和索引，不删旧列；旧代码可忽略新列；回滚不 drop 列。 |

## 9. 完成定义

S3 本面完成需要同时满足：

- `backend/internal/durablejob` 合同、SQLite/PostgreSQL 适配、错误分类和表校验可编译。
- 双 claimant、过期接管、旧 claim 写失败、terminal CAS、重复调用幂等、attempts 语义、due 时间、ReapExpired 幂等在两种方言上通过。
- `durablejob` 无业务 import；`internal/app` 无新增能力文件；新包已登记 `package_roles.go`。
- shortplay 试点完成 claim token + 终态 CAS，并保留一个发布周期的回退开关。
- payment/resource/drama/Agent tool 的迁移清单、禁改文件、旧路径删除条件和债务 ID 已登记。
- 消费者迁移涉及的数据库列/索引/状态已同步 `backend-database.mdx`；本规划文档不冒充这些检查已执行。

