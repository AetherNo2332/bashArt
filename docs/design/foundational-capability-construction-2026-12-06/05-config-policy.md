# S5 施工：配置、策略设置与 Feature 快照

> **现状校正（2026-12-11）**：本文是 S5 施工合同快照。落地包为 `backend/internal/config`、`backend/internal/policysettings`（含 `responseinterception`、`secret`、`websearch`）、`backend/internal/storage/settingsapp`；`internal/app` 已删除（step 18，`9aada8da2`）。§迁移编号「不得占用 v75 及之后 Agent 保留段」已被 v78 取代：fork Agent 运行时迁移固定为 v78（`migrations_agent.go`，checksum `sha256:fork-agent-runtime-v78-20261029`），新迁移在其后编号。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

> 上位总纲：[基础能力前置总纲](../foundational-capability-prerequisites.md)
> 施工编排：[基础能力施工分工编排](README.md)
> 串行裁决：本面主要落点不是文件锁；跨面接线可做最小改动并登记，完成本面当前阶段即停。
> 侦察依据：[配置与策略](../foundational-capability-recon-2026-12-06/01-config-and-policy.md)、[前端平台](../foundational-capability-recon-2026-12-06/05-frontend-platform.md)
> 基线：`pr3` / `codex/pr3-takeover` / `827416222`；当前工作树 HEAD 为 `4d637f17d`，施工前按路径和符号复核行号。
> 状态：施工规划；本轮只新增本文档，不修改生产代码、不跑 test/build/lint/迁移。

## 1. 目标、非目标与主要落点

### 1.1 目标

把“同一部署配置、同一 `system_settings`、同一 feature 判定、同一请求内策略版本”收口成可消费的窄合同：

1. `backend/internal/config` 提供 typed deployment config、统一 bool/duration 解析、启动期校验和派生能力状态。
2. `backend/internal/policysettings` 提供按 key 注册的类型、默认值、严格解码、validate hook、revision/CAS 和同事务审计入口。
3. 扩展现有 `platform.FeatureAvailability`，用 `FeatureDescriptor` 区分 `visibility` 与 `capability`；能力型 flag 必须有后端执行点。
4. 在请求/任务边界提供 `PolicySnapshot`，一次加载 RuntimePolicy 与 FeatureAvailability，并显式选择 `fresh` 或 `cached`。
5. 先让 `platform` 自身成为真实消费者，再按清单迁移 bootstrap、Agent、auth、task、app 和前端；不要求一次性迁移全部 76 处 env 读取。

### 1.2 非目标

- 不抽通用 entitlement/quota engine；积分、通知、账单、存储配额继续各自拥有账本、幂等键和业务校验。
- 不合并 `CreditPolicy` 与 user group 定价；现有 `groupTierPricesWithPolicy` 的组合关系保留。
- 不实现 model access policy。按用户/分组的模型可见性属于外部 identity/authz 轨道的 `AUTHZ-01`，S5 只定义它与 `PolicySnapshot` 的边界。
- 不新建第二套 feature gate；扩展 `platform.FeatureAvailability`，不替换它。
- 不在 `backend/internal/app/...` 下新增任何能力包、子目录或公共 DTO。
- 不把 `internal/config` 做成全局 service locator；它是启动期 typed loader，不是运行时业务上下文。
- 不把 provider 特定错误、drama 分池、ecommerce 批次策略搬进 config/policysettings。
- 本轮不写前端、handler、repository、model、database、auth、outbound、providercatalog、generation 的代码。

### 1.3 主要落点

| 路径 | 允许的改动 |
| --- | --- |
| `backend/internal/config/**` | 新建 typed deployment config 包、解析器、校验器、能力派生和单元测试 |
| `backend/internal/policysettings/**` | 新建 policy settings registry、严格解码、默认值、validate hook、revision/CAS 合同和测试 |
| `backend/internal/platform/feature_availability.go` | 接入 descriptor、policysettings 和 feature 快照读路径 |
| `backend/internal/platform/runtime_policy.go` | 接入 policysettings、快照读路径，保留现有策略类型与校验语义 |
| `backend/internal/platform/feature_descriptor.go` | 同面新增：descriptor 类型、注册表和校验 |
| `backend/internal/platform/policy_snapshot.go` | 同面新增：`PolicySnapshot`、`SnapshotMode`、context helper |
| `backend/internal/platform/runtime_policy_validate.go` | 同面新增：从 564 行的 `runtime_policy.go` 拆出校验，避免越过 600 行上限并下调 `validateRuntimePolicy` 基线 |
| `backend/internal/platform/policy_settings_store.go` | 同面新增：`policysettings.Store` 的 repository 适配器 |

`internal/app` 只允许在后续集成阶段做装配和旧路径 bridge，且不得新增能力实现、领域规则、公共 DTO 或 `internal/app/...` 子包。本文中的 `cmd/server`、handler、repository、model、database、auth、outbound、providercatalog、generation、web 改动全部列为交接或消费者迁移，不计入 S5 主要落点。

## 2. 现状证据与施工含义

| 现状 | 代码证据 | 施工含义 |
| --- | --- | --- |
| Agent 内部 token 有三套判定 | `backend/cmd/server/main.go` 只判断空；`backend/internal/handler/internal_agent.go` 要求 `len(secret) >= 32` 才挂载；`backend/internal/app/agent_scheduler_policy.go` 只按非空设置 `Configured` | 1–31 字符 token 会让路由不挂载，但可用性面板仍显示“已配置”；必须由 `config.AgentCapability` 统一派生 |
| bool 至少三套语义 | `cmd/server` 用 `strconv.ParseBool`；`auth/registration.go` 接受 `1/true/yes`；`outbound/outbound.go` 接受 `1/true/yes`；`providercatalog/source.go` 只接受 `1` | 需要统一 parser，非法值启动失败，不能按调用点各自解释 |
| duration 分散 | `cmd/server` 的 `envDuration` 只接受 Go duration；`platform/runtime_policy.go` 的 Agent 超时用整数秒环境变量；日志慢请求阈值另有 parser | typed config 区分 `time.Duration` 与 `int seconds`，字段名表达单位，不靠调用点猜 |
| `system_settings` 读取各自实现 | `platform/feature_availability.go`、`platform/runtime_policy.go`、`app/credit_policy.go`、`auth/registration.go` 都自行 `json.Unmarshal` | 统一严格解码、默认值合并、validate hook；domain 保留自己的类型和业务校验 |
| 写入是 last-write-wins，审计在保存后 | `platform/feature_availability.go`、`platform/runtime_policy.go`、`app/credit_policy.go` 都是先 `SaveSystemSetting` 再 `appendAdminAudit` | 改为 revision/CAS；保存与审计同事务；冲突返回 409 和当前 revision |
| `FeatureAvailability` 混合可见性与能力 | 同一结构混放 welcome/taskCenter/inspiration 与 credits/customChannels/ecommerce；`inspirationSourcesVisible` 只在 `web/src/pages/inspirations/index.tsx` 隐藏，公开 feed 仍返回 `sourceId/sourceUrl` | descriptor 必须区分 `visibility` 与 `capability`；可见性也可能需要后端裁剪，不能只做 UI 隐藏 |
| 同一 admission 多次读策略 | `backend/internal/app/task_creation.go` 创建任务时多次调用 `RuntimePolicy()`；`backend/internal/task/creation.go` 先取 `ActiveTaskLimit` 再取 `RequireStorageCapacity` | `PolicySnapshot` 在请求/任务边界加载一次，强路径 `fresh`，UI 路径显式 `cached` |
| 2 秒缓存与“强校验直读 DB”不一致 | `platform/host.go` 的 `BoundedReadCache` TTL 为 2 秒；`RuntimePolicy()` 默认走缓存；文档写强校验直读 DB | 缓存必须显式选择；强路径不能悄悄复用 cached 结果 |
| `runtime_policy.go` 接近架构上限 | 当前 564 行；`validateRuntimePolicy` 在 `architecture/baseline.json` 登记为 124 行、复杂度 67 | 新增快照/注册逻辑前先拆校验文件；改善后下调或删除基线，不新增例外 |
| 现有测试存在未知字段 | `backend/internal/handler/agent_workspace_test.go` 向 `feature_availability` 写入 `agentSubagentsEnabled`，当前结构没有该字段 | 严格解码后该 fixture 会失败；这是预期负例，迁移时修正 fixture 或补真实 descriptor，不能放宽 strict decode |

## 3. 目标合同

### 3.1 `internal/config`：typed deployment config

`internal/config` 是叶子包，只依赖标准库；不 import `app`、`handler`、`repository`、`database`、`model` 或 `platform`。

```go
type Deployment struct {
    Server   ServerConfig
    Database DatabaseConfig
    Agent    AgentConfig
    Provider ProviderConfig
    Media    MediaConfig
    Updater  UpdaterConfig
}

type Capability struct {
    Enabled bool
    Reason  string
}

type AgentCapability struct {
    Capability
    InternalTokenConfigured bool
    WorkerBootstrap         string // absent | configured
}

type Secret string

func Load(getenv func(string) string) (Deployment, error)
func FromOS() (Deployment, error) // 唯一调用 os.Getenv 的入口
func (d Deployment) Validate() error
```

字段分组至少覆盖 `.env.example` 中已有、且当前有真实消费者的配置：

| 分组 | 首批字段 |
| --- | --- |
| `Server` | `CANVAS_BACKEND_DATA_DIR`、`CANVAS_BACKEND_ADDR`、`CANVAS_AUTO_MIGRATE`、`CANVAS_SHUTDOWN_TIMEOUT`、`CANVAS_CORS_ORIGINS` |
| `Database` | `CANVAS_DATABASE_DRIVER`、`DATABASE_URL` |
| `Agent` | `CANVAS_AGENT_INTERNAL_TOKEN`、`CANVAS_AGENT_WORKER_ID`、`CANVAS_AGENT_WORKER_TOKEN`、`CANVAS_AGENT_WORKER_USER_ID`、`CANVAS_AGENT_CONCURRENCY`、`CANVAS_AGENT_MAX_SESSIONS`、`CANVAS_AGENT_MAX_SESSIONS_PER_USER`、`CANVAS_AGENT_MAX_SESSIONS_PER_CANVAS`、`CANVAS_AGENT_HARNESS_DIR`、`CANVAS_AGENT_STEP_MAX_OUTPUT_TOKENS`、`CANVAS_AGENT_STEP_TIMEOUT_SECONDS`、`CANVAS_AGENT_DIRECTOR_PREVIEW_TIMEOUT`、`CANVAS_AGENT_SDK_BUSINESS_DISABLED` |
| `Provider` | `ENABLE_PROVIDER_PLUGINS`、`CANVAS_PROVIDER_CATALOG_DISABLED`、`CANVAS_OFFICIAL_PLUGIN_DIR`、`CANVAS_ASYNC_POLL_TRANSIENT_RETRIES`、`CANVAS_ALLOW_PRIVATE_UPSTREAMS`、`CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` |
| `Media` | `CANVAS_PUBLIC_BASE_URL`、`CANVAS_WHISPER_BASE_URL`、`CANVAS_FFMPEG_PATH` |
| `Updater` | `CANVAS_UPDATER_TOKEN`、`CANVAS_UPDATER_SOCKET`、`CANVAS_UPDATER_SOCKET_DIR` |

解析规则：

- bool：去空白、大小写不敏感，只接受 `1/0`、`true/false`、`yes/no`、`on/off`；其他值返回带 key 的 `ValidationError`。空值使用字段默认值。
- duration：使用 `time.ParseDuration`；空值使用默认值；`0` 只允许在字段语义明确允许“关闭”时通过；负值一律拒绝。字段名带 `_SECONDS`、`_MINUTES` 的保留整数语义，不强行改成 duration。
- secret：`Secret` 的 `String()` 与 `slog.LogValue()` 必须脱敏；不得放入公开 DTO 或可逆序列化结构；校验错误只报告 key 和原因，不回显值。
- 配置包内的环境变量只在 `Load`/`FromOS` 中读取一次；`FromOS` 是 config 包的唯一 raw env 入口。`logging.ConfigFromEnv` 作为启动期已有 typed parser 暂留为 bootstrap 例外，后续由 logging owner 复用 `config` 的 bool/duration 语义。

启动期校验：

| 条件 | 结果 |
| --- | --- |
| `CANVAS_AGENT_INTERNAL_TOKEN` 为空或仅空白 | `Agent.Enabled=false`，reason `agent_internal_token_missing`；`/internal-agent` 不挂载 |
| token 有首尾空白、或长度 1–31 | 启动失败，reason `agent_internal_token_invalid`；不能静默不挂载 |
| token 长度 ≥ 32 | `Agent.Enabled=true`，reason `agent_internal_token_configured` |
| `CANVAS_AGENT_WORKER_ID` 与 `CANVAS_AGENT_WORKER_TOKEN` 都为空 | `WorkerBootstrap=absent`；Agent 仍可启用，等待管理员 provisioning 或后续 Worker 配置 |
| Worker id/token 只配置一个 | 启动失败，reason `agent_worker_bootstrap_incomplete` |
| Worker id 不符合 `identity/worker.ValidID` 或 token 长度 < 32 | 启动失败，reason `agent_worker_bootstrap_invalid` |
| `CANVAS_AGENT_WORKER_USER_ID` 非空但不符合后端用户 ID 的长度/字符集约束 | 启动失败，reason `agent_worker_user_invalid`；存在性由数据库在 bootstrap 时校验 |
| `CANVAS_UPDATER_TOKEN` 为空 | Updater disabled |
| `CANVAS_UPDATER_TOKEN` 非空但 socket 为空或非法 | 启动失败 |
| `CANVAS_DATABASE_DRIVER` 不在 `sqlite/postgres` | 启动失败 |
| postgres 且 `DATABASE_URL` 为空，或 sqlite 且 data dir 为空 | 启动失败 |
| CORS origin 含非法 URL/通配符组合 | 启动失败 |
| 任一 duration 为负或零且字段不允许零 | 启动失败 |

`AgentAvailability` 后续只消费 `AgentCapability` 和数据库中的 Worker 行；不再直接读 `os.Getenv`。`AgentCapability.Enabled` 只表示协议入口是否可用，Worker 在线/就绪仍由运行态数据判断，两者不能混为一个 bool。

### 3.2 `internal/policysettings`：严格解码、默认值、validate hook

`policysettings` 是叶子包，只依赖标准库；不 import `platform`、`app`、`handler`、`repository`、`model`。它拥有“如何安全读写一条设置”的合同，不拥有具体策略字段的业务语义。

```go
type Definition[T any] struct {
    Key         string
    Default     func() T
    Normalize   func(*T)
    Validate    func(context.Context, T) error
    AuditAction string
}

type Record[T any] struct {
    Value      T
    Revision   int64
    UpdatedBy  string
    UpdatedAt  time.Time
    Configured bool
}

type AuditFunc func(ctx context.Context, before, after []byte) error

type Mutation struct {
    ExpectedRevision int64
    ValueJSON        []byte
    ActorID          string
    Audit            AuditFunc
}

type Store interface {
    Load(ctx context.Context, key string) (raw []byte, revision int64, err error)
    CompareAndSwap(ctx context.Context, key string, mutation Mutation) (revision int64, err error)
    Delete(ctx context.Context, key string, expectedRevision int64, actorID string, audit AuditFunc) (revision int64, err error)
}
```

`Registry` 按 key 注册 `Definition[T]`，内部做类型擦除；重复 key、空 key、空 default、空 validate 在注册时失败。首批注册：

| key | owner | 默认值/校验 |
| --- | --- | --- |
| `feature_availability` | `platform` | `DefaultFeatureAvailability()`；descriptor 完整性校验 |
| `runtime_policy` | `platform` | `DefaultRuntimePolicy()`；`validateRuntimePolicy` |
| `credit_policy` | `app` | `defaultCreditPolicy()`；`validateCreditPolicy`（后续迁移） |
| `registration` / `email` | `auth` | 由 auth 提供默认值和校验（后续迁移） |
| `payment` / 电商设置 | `app` | 由对应域提供默认值和校验（后续迁移） |

解码规则：

1. key 不存在：返回 `Definition.Default()`，`Revision=0`、`Configured=false`。
2. 存在但 `ValueJSON` 为空、仅空白或 `null`：返回 `ErrInvalidSetting`，不能当成默认值。
3. 存在：先构造 `Default()`，再用 `json.Decoder` 解码；`DisallowUnknownFields()` 必须开启；解码后必须再读一次并确认 `io.EOF`。
4. 解码成功后执行 `Normalize`，再执行 `Validate`；任一失败返回带 key/field 的 `ErrInvalidSetting`。
5. 默认值函数必须返回深拷贝；map/slice 不能共享包级变量。
6. 未知字段、类型错误、非法枚举、越界值都 fail closed；不能静默忽略拼写错误。

启动期还要执行一次 `ValidateRegistered(ctx, store)`：对已注册 key 的现存行做严格解码和校验，损坏配置在启动时暴露，而不是等某个请求才失败。该检查只读，不自动修复、不覆盖。

错误类型：

```go
type ErrInvalidSetting struct {
    Key   string
    Field string
    Cause error
}

type ErrRevisionConflict struct {
    Key              string
    ExpectedRevision int64
    CurrentRevision  int64
}

type ErrUnknownSetting struct {
    Key string
}

type ErrStoreUnavailable struct {
    Cause error
}
```

`ErrInvalidSetting` 不携带原始值；`ErrRevisionConflict` 必须携带当前 revision，供 S1 投影为 409 details；`ErrStoreUnavailable` 包装底层错误，但公开 message 不得包含 DSN 或连接串。

### 3.3 revision / CAS / 同事务审计

`system_settings` 当前只有 `key/value_json/updated_by/created_at/updated_at`，没有 revision。S5 的写合同依赖数据层提供：

- `model.SystemSetting.Revision int64`，非空、默认 0；迁移号由 database owner 在下一个可用迁移中分配，不得占用 Agent 保留段（当时写作「v75 及之后」；2026-12-11 实测 fork Agent 运行时已用到 **v78**，上游到 v77，见 `architecture-current-state-2026-12-11.md` §9）。
- repository 提供按 key 集合单语句读取（供快照一致性）和条件更新/删除：

```go
SystemSettingsByKeys(keys ...string) ([]model.SystemSetting, error)
CompareAndSwapSystemSetting(key string, expectedRevision int64, valueJSON, updatedBy string, audit *model.AdminAuditEvent) (int64, error)
DeleteSystemSettingCAS(key string, expectedRevision int64, audit *model.AdminAuditEvent) (int64, error)
```

这些方法在 S5 主要落点之外，列为施工前置 D1；S5 先冻结接口、fake store 和错误语义，D1 完成后再接生产 adapter。

写路径规则：

- 所有策略写入必须携带 `expectedRevision`；首次写入使用 0。缺失、负数或与当前 revision 不一致都返回 `ErrRevisionConflict`。
- `CompareAndSwap` 在单个事务内完成“条件更新 + 审计写入”；审计失败必须回滚设置写入。
- 不允许先 `SaveSystemSetting` 再 `appendAdminAudit`；不允许 `_ = audit(...)`；不允许把审计失败吞掉后返回成功。
- Reset 必须保持 revision 单调。删除行后 revision 归零会产生 ABA，不能直接沿用当前 `DeleteSystemSetting`；D1 需选择软删除/墓碑或“写默认值 + revision+1”的方案。推荐软删除或独立 revision 行，具体 schema 由 D1 决定并在迁移文档中写明。
- 审计 metadata 的 before/after 必须经过 S2 的脱敏规则；注册/邮件等可能含密钥的设置不得把 secret 写入审计。

### 3.4 `FeatureDescriptor`：visibility 与 capability

扩展现有 `platform.FeatureAvailability`，不新建第二个 gate 包。

```go
type FeatureKind string

const (
    FeatureVisibility FeatureKind = "visibility"
    FeatureCapability FeatureKind = "capability"
)

type FeatureEnforcement string

const (
    EnforcementUIVisible  FeatureEnforcement = "ui_visible"
    EnforcementServerTrim FeatureEnforcement = "server_trim"
    EnforcementServerGuard FeatureEnforcement = "server_guard"
)

type FeatureDescriptor struct {
    Key            string             `json:"key"`
    Kind           FeatureKind        `json:"kind"`
    Default        bool               `json:"defaultEnabled"`
    Enforcement    FeatureEnforcement `json:"enforcement"`
    GuardKey       string             `json:"guardKey,omitempty"`
    Owner          string             `json:"owner,omitempty"`
}
```

语义：

- `visibility`：决定导航、入口、控件是否展示；如果该可见性会改变服务端返回的数据（如来源 ID/URL），必须使用 `server_trim`，由后端裁剪，不能只靠前端隐藏。
- `capability`：决定某项操作是否允许；必须有 `server_guard`，且 `GuardKey` 非空。`ui_visible` 不允许用于 capability。
- `FeatureRegistry.Validate()` 在启动时检查：key 唯一、默认值来自同一来源、capability 有 guard、visibility 的 `server_trim` 有明确消费者。
- `FeatureEnabled(feature)` 只接受注册 key；未知 key 返回 `ErrUnknownFeature`，不再返回笼统的“未知功能开放配置”。
- `RequireFeature` 保留为后端 guard 的统一入口；它消费 descriptor，不自行 switch 字符串。

```go
var (
    ErrUnknownFeature  = errors.New("unknown feature")
    ErrFeatureDisabled = errors.New("feature disabled")
)
```

首批分类：

| flag | kind | enforcement | 后端执行点/交接 |
| --- | --- | --- | --- |
| `shortDrama` | capability | server_guard | `handler/api.go` 的 project API `RequireFeature` |
| `shortplay` | capability | server_guard | `handler/api.go` 的 shortplay API `RequireFeature` |
| `taskCenter` | visibility | ui_visible | 任务中心入口；任务 API 仍由各自权限/归属校验 |
| `credits` | capability | server_guard | `app/credit_policy.go`、签到、积分扣费路径 |
| `customChannels` | capability | server_guard | `handler/channel_models.go`、`handler/custom_proxy.go` |
| `frontendModels` | capability | server_guard | `app/creation_platform_models.go`、`app/drama_models.go`、`app/task_creation_input.go` |
| `pluginCenter` | capability | server_guard | `handler/plugin.go` |
| `systemPluginsVisibleToUsers` | visibility | server_trim | `app/protocol_registry.go` 的用户可见插件投影 |
| `inspirationSourcesVisible` | visibility | server_trim | `inspirations.Feed` 裁剪 `sourceId/sourceUrl`；当前只在前端隐藏，必须补后端 |
| `timelineTranscription` | capability | server_guard | `app/task_timeline.go` |
| `imageWorkbench` | capability | server_guard | `app/workbench_bridge.go`、电商生成路径 |
| `videoWorkbench` | capability | server_guard | `app/workbench_bridge.go` |
| `ecommerce` | capability | server_guard | `app/ecommerce*.go` 的 `RequireFeature` |
| `ecommerceVideo` | capability | server_guard | 电商视频生成/准入路径 |
| `welcomeEnabled` | visibility | ui_visible | 公开 welcome 响应；不影响登录/权限 |

`PublicFeatureAvailability` 保留现有布尔字段，避免前端立即破坏；新增 `revision` 和只读 `catalog`（`[]FeatureDescriptor` 的公开 DTO）。前端路由/nav 元数据仍归 S9a，不塞进 descriptor。

### 3.5 `PolicySnapshot`：请求/任务边界加载一次

```go
type SnapshotMode int

const (
    SnapshotCached SnapshotMode = iota
    SnapshotFresh
)

type PolicyRevision struct {
    Features int64
    Runtime  int64
}

type PolicySnapshot struct {
    Revision PolicyRevision
    Runtime  RuntimePolicySetting
    Features FeatureAvailability
    ReadAt   time.Time
    Mode     SnapshotMode
}

func (s *Service) Snapshot(ctx context.Context, mode SnapshotMode) (PolicySnapshot, error)
func WithPolicySnapshot(ctx context.Context, snapshot PolicySnapshot) context.Context
func PolicySnapshotFrom(ctx context.Context) (PolicySnapshot, bool)
```

加载规则：

- 一次读取 `feature_availability` 与 `runtime_policy`，使用单条 `WHERE key IN (...)` 查询或等价的一致性读；两个 key 的 revision 一起放入 `PolicyRevision`。
- 缺失 key 使用各自默认值，revision 为 0；损坏 key 返回 `ErrInvalidSetting`，不能部分成功。
- `SnapshotFresh` 绕过 `BoundedReadCache`，直接读 DB；用于任务准入、计费、审批、权限、配额、Agent claim 等强路径。
- `SnapshotCached` 使用现有 `BoundedReadCache`，TTL 2 秒；只用于 UI、管理端展示和可短暂延迟的读投影。缓存 key 必须包含 mode，避免 fresh 结果污染 cached。
- `ReadAt` 是加载完成时间；日志和错误 details 可携带 `PolicyRevision`，便于解释边界行为。
- 请求边界由 handler 中间件调用 `SnapshotFresh` 或 `SnapshotCached` 并放入 context；任务边界由 task/app 显式传参。worker 领取时重新取 fresh snapshot，不复用上一个请求的快照。中间件不把 snapshot 强塞给所有路由：强写路径自行 `SnapshotFresh`，避免普通读请求替强路径决定新鲜度。
- 同一 admission 只允许一个 snapshot；`ActiveTaskLimit`、`RequireStorageCapacity`、计费/审批必须使用同一个 `PolicySnapshot`，不能各自再调 `RuntimePolicy()`。
- `PolicySnapshot` 不包含 model access；model access 由 identity/authz 的独立 resolver 提供，见 §7。

兼容策略：现有 `RuntimePolicy()` 和 `FeatureAvailability()` 保留为 `SnapshotCached` 的薄包装，仅用于尚未迁移的消费者；新代码不得新增对它们的依赖。迁移完成后删除包装，或将其改为显式 `SnapshotCached` 的别名。

### 3.6 依赖与接口冻结点

| 冻结点 | 冻结内容 | 依赖 | 允许变更的条件 |
| --- | --- | --- | --- |
| F1 `config.Deployment` | 分组、字段名、bool/duration/secret 语义、`AgentCapability` 派生 | 无 | 新增字段可以追加；改名/改语义需同步 `.env.example`、部署文档和全部消费者 |
| F2 `policysettings.Definition[T]` / `Store` | 默认值、严格解码、validate hook、错误类型 | F1 不需要；仅标准库 | 新增 key 追加注册；改变 `Store` 方法签名需同步 D1 adapter |
| F3 `policysettings` CAS/audit | `expectedRevision`、409 语义、审计同事务、reset revision 单调 | D1 数据层 | D1 未完成前只允许 fake store 和接口测试，不切生产写路径 |
| F4 `FeatureDescriptor` / catalog DTO | key、kind、default、enforcement、revision | F2 | 新增 flag 必须同时登记 descriptor、默认值和执行点；不得先加 flag 后补 guard |
| F5 `PolicySnapshot` | 字段、`SnapshotMode`、context helper、revision 语义 | F2/F4、D1 | 新增字段可追加；改变 fresh/cached 语义或 revision 组合方式需同步 S1/S6/S9a |

施工顺序固定为 `F1 → F2 → F3（D1 完成后接生产） → F4 → F5`。F1 落地后再做 F2；F4 依赖 F2 的严格解码；F5 依赖 F2/F4，且强路径切换必须在 D1 和 F3 通过后。S6、S9a 只依赖已冻结的 F4/F5 接口，不等待消费者全部迁移。

## 4. 原子施工切片

### 4.1 切片 A：typed deployment config

**涉及路径**

- `backend/internal/config/config.go`
- `backend/internal/config/env.go`
- `backend/internal/config/bool.go`
- `backend/internal/config/duration.go`
- `backend/internal/config/validate.go`
- `backend/internal/config/capability.go`
- `backend/internal/config/*_test.go`

**改动**

- 定义 `Deployment`、`ServerConfig`、`DatabaseConfig`、`AgentConfig`、`ProviderConfig`、`MediaConfig`、`UpdaterConfig`、`Secret`、`Capability`、`AgentCapability`。
- 实现 `Load(getenv func(string) string)` 与 `FromOS()`；所有 raw env 读取集中到 `FromOS`。
- 实现统一 bool/duration parser、必填/互斥/长度校验、secret 脱敏。
- 实现 Agent token/Worker bootstrap 的派生状态，不在这里连接数据库。

**退出条件**

- 表驱动测试覆盖 `1/0/true/false/yes/no/on/off`、非法 bool、空值默认、非法 duration、负 duration。
- Agent token 空、1–31 字符、≥32 字符、首尾空白、Worker 只配一半、Worker token 过短、Worker id 非法均有断言。
- `Secret` 的 `String()`、JSON、错误信息不出现原值。
- `go test ./internal/config` 通过。
- `go test ./internal/architecture` 在 `package_roles.go` 登记 `config` 后通过；登记动作属于架构交接，不在本切片直接改。

**回退**

- 删除 `internal/config` 目录；不接 bootstrap 时对生产无影响。

### 4.2 切片 B：policysettings registry 与严格解码

**涉及路径**

- `backend/internal/policysettings/definition.go`
- `backend/internal/policysettings/registry.go`
- `backend/internal/policysettings/decode.go`
- `backend/internal/policysettings/errors.go`
- `backend/internal/policysettings/*_test.go`

**改动**

- 定义泛型 `Definition[T]`、类型擦除的 registry entry、`Record[T]`、`Store` 接口。
- 实现默认值深拷贝、`DisallowUnknownFields`、EOF 检查、`Normalize`、`Validate`。
- 定义 `ErrInvalidSetting`、`ErrRevisionConflict`、`ErrUnknownSetting`。
- 实现 `ValidateRegistered` 的只读检查入口。

**退出条件**

- 缺 key 返回默认值；空 JSON、`null`、未知字段、类型错误、越界值全部返回 `ErrInvalidSetting`。
- 默认 map/slice 不被解码过程污染；两次 `Default()` 返回不同对象。
- registry 重复 key、空 key、空 default/validate 注册失败。
- `go test ./internal/policysettings` 通过。
- 包依赖检查：`policysettings` 只 import 标准库，不 import `platform/app/handler/repository/model`。

**回退**

- 删除 `internal/policysettings` 目录；`platform` 仍使用旧 `json.Unmarshal`。

### 4.3 切片 C：revision/CAS 合同与审计事务

**涉及路径**

- `backend/internal/policysettings/store.go`
- `backend/internal/policysettings/mutation.go`
- `backend/internal/policysettings/revision.go`
- `backend/internal/policysettings/*_test.go`
- `backend/internal/platform/policy_settings_store.go`（同面新增 adapter）

**外部前置 D1（不在 S5 主要落点）**

- `model.SystemSetting` 增加 `Revision int64`。
- database owner 添加迁移；不占用 Agent 保留段（原文「v75 及之后」为当日边界；2026-12-11 实测已用到 v78）。
- repository 增加 `SystemSettingsByKeys`、`CompareAndSwapSystemSetting`、`DeleteSystemSettingCAS`，并保证条件更新 + 审计同事务。
- Reset 的 revision 单调方案确定（推荐软删除/墓碑或写默认值 + revision+1），不能 delete 后归零。

**改动**

- 实现 `Mutation`、`AuditFunc`、CAS/Delete 接口和 fake store。
- `platform/policy_settings_store.go` 只做 repository 适配，不承载业务校验。
- 所有 adapter 写入必须在事务内调用 audit callback；审计失败返回错误并回滚。

**退出条件**

- 两个并发 writer 使用同一 `expectedRevision`，只有一个成功；失败方得到 `ErrRevisionConflict` 和当前 revision。
- 审计 callback 返回错误时，设置行不变。
- 过期 revision 的 update/delete 均失败；reset 后 revision 不归零或 ABA 被阻断。
- `go test ./internal/policysettings` 与 `go test ./internal/platform -run PolicySettingsStore` 通过。
- 若 D1 未完成，本切片只完成接口 + fake，不切换生产写路径；在交付中明确标记阻塞。

**回退**

- 保留旧 `SaveSystemSetting` 写路径；删除 adapter 或让其不被 `platform` 使用。

### 4.4 切片 D：FeatureDescriptor 与 feature settings 迁移

**涉及路径**

- `backend/internal/platform/feature_descriptor.go`
- `backend/internal/platform/feature_availability.go`
- `backend/internal/platform/feature_*_test.go`

**改动**

- 建立 descriptor 注册表、kind/enforcement 校验、默认值和公开 catalog DTO。
- `FeatureEnabled`/`RequireFeature` 改为 descriptor 查表；未知 key 返回 typed error。
- `readFeatureAvailability` 改为 `policysettings` 严格解码 + 默认值合并。
- `UpdateFeatureAvailability` 改为 `expectedRevision` + CAS + 同事务 audit；返回新 revision。
- `PublicFeatureAvailability` 增加 `revision` 与 `catalog`；现有布尔字段保持不变。
- 补齐 capability flag 的 guard 映射表测试；`inspirationSourcesVisible` 的后端裁剪作为消费者交接，不在本切片直接改 `inspirations` 包。

**退出条件**

- descriptor 注册表拒绝重复 key、capability 无 guard、capability 使用 `ui_visible`、visibility `server_trim` 无消费者。
- 严格解码拒绝未知字段；现有 `agentSubagentsEnabled` fixture 被修正或补成真实 descriptor。
- 未知 feature、关闭 feature、CAS 冲突均有测试。
- `go test ./internal/platform -run 'Feature'` 通过。
- `go test ./internal/app -run 'FeatureAvailability'` 通过（测试 fixture 迁移由消费者 owner 配合）。

**回退**

- descriptor 是增量结构；保留旧 `FeatureAvailability` 字段和旧读取路径即可回退。
- 一旦写路径切到 CAS，回退必须保留 `Revision` 列和 revision 单调语义，不能恢复 last-write-wins；否则会重新引入丢更新。

### 4.5 切片 E：PolicySnapshot 与 runtime policy 迁移

**涉及路径**

- `backend/internal/platform/policy_snapshot.go`
- `backend/internal/platform/runtime_policy.go`
- `backend/internal/platform/runtime_policy_validate.go`
- `backend/internal/platform/runtime_policy_*_test.go`

**改动**

- 定义 `SnapshotMode`、`PolicyRevision`、`PolicySnapshot`、context helper。
- `Snapshot` 一次读取两个 key，组装 revision、Runtime、Features、ReadAt、Mode。
- `SnapshotFresh` 绕过缓存；`SnapshotCached` 使用 2 秒 `BoundedReadCache`，缓存 key 含 mode。
- `readRuntimePolicy` 改为 `policysettings` 严格解码；`UpdateRuntimePolicySetting`/`ResetRuntimePolicySetting` 改为 CAS + 同事务 audit。
- 把 `validateRuntimePolicy` 从 `runtime_policy.go` 拆到 `runtime_policy_validate.go`，保持行为不变并下调架构基线。
- 旧 `RuntimePolicy()` 改为 `SnapshotCached` 薄包装；新增代码使用 `Snapshot`。

**退出条件**

- `Snapshot` 返回的两个值来自同一 revision；缺失 key 使用默认值，损坏 key 整体失败。
- fresh 不读缓存、cached 命中缓存；同一 admission 的 fake reader 计数为 1。
- CAS 冲突、审计回滚、reset revision 单调均有测试。
- `runtime_policy.go` 不超过 600 行；`validateRuntimePolicy` 行数/复杂度不超过当前基线，并同步下调或删除 `architecture/baseline.json` 对应条目。
- `go test ./internal/platform -run 'RuntimePolicy|Snapshot'` 通过；`go test ./internal/architecture` 通过。

**回退**

- 保留 `RuntimePolicy()` 旧签名和旧读取路径；快照代码可暂时不被消费者调用。

## 5. 消费者迁移顺序与旧路径删除

### 5.1 迁移顺序

| 顺序 | 消费者 | 改动 | owner/交接 |
| --- | --- | --- | --- |
| 1 | `platform` feature/runtime 内部 | 读走 `policysettings`，写走 CAS，新增 descriptor/snapshot | S5 |
| 2 | bootstrap + Agent 可用性 | `cmd/server` 用 `config.FromOS()`；`handler.RegisterInternalAgentRoutes` 接收 `config.AgentCapability`，不再读 env；`app.AgentAvailability` 由注入的同一 capability 投影 | 集成阶段，交接 main/handler/app |
| 3 | 任务准入 | `app/task_creation.go`、`task/creation.go` 接收 `PolicySnapshot`，一次读取；强路径 fresh | task/app owner，交接 S5 快照接口 |
| 4 | auth 注册/邮件、app 积分/支付/电商 | 注册 `policysettings.Definition`，使用严格解码、默认值、CAS/audit | auth/app owner，交接 S5 registry |
| 5 | env-only 能力 | `outbound`、`providercatalog`、`generation`、`logging` 改为消费 `config.Deployment` 或复用 config parser | 各包 owner，交接 config |
| 6 | 管理端前端 | `expectedRevision`、409 冲突刷新、feature catalog 消费 | S9a |
| 7 | 灵感 feed | `inspirationSourcesVisible` 关闭时后端裁剪 `sourceId/sourceUrl` | inspirations/handler owner |

### 5.2 旧路径删除条件

- `rg "os\\.Getenv" backend/internal backend/cmd` 只允许 `internal/config`、`logging` bootstrap 例外和测试代码；其他生产命中必须迁到 `config` 或登记明确债务。
- `rg "json\\.Unmarshal.*SystemSetting|SystemSetting.*json\\.Unmarshal"` 只允许 `policysettings`；domain 不再自行解码 `system_settings`。
- `rg "SaveSystemSetting|DeleteSystemSetting"` 的策略写入只允许 `policysettings` adapter；其他调用点迁移后删除。
- `rg "RuntimePolicy\\(\\)"` 在任务准入、计费、审批、权限、配额、Agent claim 路径为零；只保留兼容包装。
- `rg "FeatureEnabled\\("` 的直接消费者改为 snapshot 或 descriptor；`RequireFeature` 仍是后端 guard 入口。
- `backend/internal/app` 下没有新增子目录；没有新增 `internal/app/*capability*` 文件。
- `architecture/package_roles.go` 已登记 `config`、`policysettings`；`architecture/baseline.json` 中 `validateRuntimePolicy` 条目已下调或删除。

## 6. 门禁

### 6.1 硬门禁

- 非法 bool/duration/必填项/secret 长度在启动期失败；不能静默使用默认值或只打日志。
- Agent internal token 的空/短/长状态在 main、handler、availability 三处一致；1–31 字符不得出现“路由不挂载但显示已配置”。
- `system_settings` 未知字段、空 JSON、`null`、类型错误、越界值全部 fail closed。
- 策略写入必须 CAS；并发写不丢更新；冲突返回 409 和当前 revision。
- 设置写入与审计同事务；审计失败不得留下已保存设置。
- capability flag 必须有后端 guard；visibility 若影响服务端数据必须 `server_trim`。
- 同一请求/任务 admission 只使用一个 `PolicySnapshot`；强路径 fresh，cached 必须显式。
- `PolicySnapshot` 不包含 model access；不得出现第二套模型访问 resolver。
- 不新增 entitlement engine，不合并 credit/user group 定价。
- 不新增 `internal/app/...` 能力包。

### 6.2 软门禁

- 尚未迁移的 env 消费者可以暂时保留，但必须有 owner、迁移顺序和删除条件。
- 前端 `expectedRevision` 未接入前，管理端写路径不得宣称支持并发安全；冲突处理由 S9a 完成。
- 现有测试 fixture 的未知字段必须修正或补 descriptor；不得通过关闭 `DisallowUnknownFields` 绕过。
- 注册/邮件/支付等设置的 secret 审计脱敏依赖 S2；S2 未完成前不得把这些 key 的写路径切到生产 CAS。
- `inspirationSourcesVisible` 后端裁剪未完成前，不能把该 flag 当作已闭环的安全/隐私能力。

### 6.3 窄检查命令（后续施工/汇总执行，本轮不运行）

```powershell
cd backend
go test ./internal/config ./internal/policysettings ./internal/platform -count=1
go test ./internal/architecture -count=1
go test ./internal/app -run 'FeatureAvailability|RuntimePolicy|AgentScheduler' -count=1
go test ./internal/handler -run 'InternalAgent|Feature' -count=1
go test ./cmd/server -run 'Config|StreamDrain' -count=1
```

静态删除条件检查：

```powershell
rg -n "os\.Getenv|json\.Unmarshal|SaveSystemSetting|DeleteSystemSetting|RuntimePolicy\(\)" backend/internal backend/cmd
rg -n "internal/app" backend/internal/architecture/package_roles.go
```

全量 `go test ./...`、`bun run build`、lint、迁移回放和浏览器验收属于汇总阶段；S5 不单独跑全量 sweep。

## 7. 交接

### 7.1 与 S1 错误投影

S1 负责把 `config`/`policysettings`/`platform` 的 typed error 投影为统一 HTTP envelope；S5 不 import `apierr`，只定义领域错误。

| 错误 | 场景 | 投影 |
| --- | --- | --- |
| `config.ValidationError` | 启动期配置非法 | 进程启动失败；不进入 HTTP |
| `policysettings.ErrInvalidSetting` | 设置 JSON/字段/范围非法 | 400，`reason=settings_invalid`，`retryable=false`，details `{key, field}` |
| `policysettings.ErrRevisionConflict` | CAS 失败 | 409，`reason=settings_revision_conflict`，`retryable=false`，details `{key, expectedRevision, currentRevision}` |
| `policysettings.ErrUnknownSetting` | 未注册 key | 500/400 由调用面决定；`reason=settings_unknown`，不得回显内部路径 |
| `platform.ErrUnknownFeature` | 未注册 feature key | 400，`reason=feature_unknown`，details `{feature}` |
| `platform.ErrFeatureDisabled` | capability/guard 拒绝 | 403，`reason=feature_disabled`，details `{feature}` |
| `policysettings.ErrStoreUnavailable` | 设置存储不可用 | 503，`reason=settings_unavailable`，`retryable=true`，按 S1 规则带 `Retry-After` |

S1 必须保证：未知错误不默认重试；409 不被重试；details 中的 revision 可被前端读取；错误 message 不包含 secret 或原始配置值。

### 7.2 与 S9a feature catalog

- S9a 的唯一 feature key 来源是后端 `FeatureDescriptor` catalog；不得在 `web/src/components/auth/require-feature.tsx`、`router.tsx`、`studio-navigation-items.ts` 再维护第二套 key 或默认值。
- S9a 消费的公开 DTO 至少包含 `key`、`kind`、`defaultEnabled`、`enforcement`、`revision`；路由、导航、图标、文案仍归 S9a，不塞进 descriptor。
- `visibility` 用于导航/入口；`capability` 用于操作。前端 `RequireFeature` 只是 UX gate，不能替代后端 guard；capability 关闭时页面仍必须处理 403。
- 管理端 feature 写入必须带 `expectedRevision`；收到 409 时刷新当前 revision 并提示冲突，不得静默覆盖。
- S9a 的 `presentApiError` 使用 S1 的 reason/details；`settings_revision_conflict` 展示“配置已被其他人更新”，`feature_disabled` 展示具体功能名。
- S9a 若需要离线默认值，必须由 catalog 生成或做契约测试比对；不能手写一份与后端漂移的默认表。

### 7.3 与 identity/authz 的 model access

- model access policy 归外部 identity/authz 轨道的 `AUTHZ-01`；S5 不实现 `internal/access/modelaccess`，不把模型可见性加入 `FeatureAvailability` 或 `PolicySnapshot`。
- `FeatureFrontendModels` 只是部署级“前台模型目录是否开放”的 capability，不是某个用户对某个模型的 grant；不能用它替代 model access 判定。
- 请求边界如果需要同时使用策略快照和模型访问快照，分别加载：`PolicySnapshot` 管 runtime/feature，`ModelAccessSnapshot` 管用户/分组模型可见性；不合并成一个大 snapshot，不出现第二个模型 resolver。
- identity 轨道的 30 秒分组缓存与 Agent fresh reader 分叉由 `AUTHZ-01` 解决；S5 只在文档和边界上承认它，不复制其缓存或 override 解析。

### 7.4 与其他面的交接

| 面 | 交接 |
| --- | --- |
| S2 审计/脱敏 | `policysettings` 的 `AuditFunc` 由 S2 的 typed audit event/事务接口实现；设置 before/after 必须经 S2 脱敏 |
| S6 Agent 运行时 | Agent claim/run 创建使用 `SnapshotFresh`；`AgentAvailability` 使用 `config.AgentCapability`；不直接读 env |
| S9b 展示 | 只消费 S1 reason 和 S5 feature/capability 语义；不新增 feature key |
| 数据层 | D1：`SystemSetting.Revision`、迁移、`SystemSettingsByKeys`、CAS/delete、reset revision 单调 |
| 架构 | 登记 `config`、`policysettings` 包角色；下调 `validateRuntimePolicy` 基线；禁止 `internal/app` 新子目录 |
| 文档 | 后续同步 `.env.example`、部署文档、HTTP API 文档、数据库文档；本轮不改 |

## 8. 风险与决策

| 风险/决策 | 处理 |
| --- | --- |
| `system_settings` 没有 revision，CAS 无法落地 | D1 必须先加列/迁移和条件更新；在 D1 完成前切片 C 只到接口 + fake，不切生产写路径 |
| reset 删除行导致 revision 归零/ABA | 不直接复用 `DeleteSystemSetting`；D1 选择软删除/墓碑或写默认值 + revision+1，并写清迁移语义 |
| strict decode 破坏旧 fixture | 修正未知字段 fixture 或补真实 descriptor；不放宽 `DisallowUnknownFields` |
| `runtime_policy.go` 接近 600 行 | 先拆 `runtime_policy_validate.go`；新增 snapshot/descriptor 文件；同步下调架构基线 |
| Agent token 空/短/长语义再次分叉 | 只允许 `config.AgentCapability` 派生；main、handler、availability 都消费同一结果 |
| Worker bootstrap 与 Agent enabled 混淆 | `Agent.Enabled` 表示协议入口；Worker 在线/就绪仍由运行态表判断；`WorkerBootstrap` 单独表达 |
| 前端先接入 catalog 但后端未发布 | S9a 先使用接口 stub/契约 fixture；后端 handler/OpenAPI 接线由集成阶段完成，不能前端自造 key |
| 可见性 flag 只做 UI 隐藏 | descriptor 强制 `server_trim` 的消费者登记；`inspirationSourcesVisible` 必须有后端裁剪测试 |
| 把 model access 塞进 feature/snapshot | 明确拒绝；AUTHZ-01 独立 resolver，S5 不重复实现 |
| 过度抽象成 entitlement engine | 明确非目标；积分/通知/账单/配额继续各自拥有账本和幂等 |

## 9. 交付检查

- 只改 S5 主要落点；`internal/app` 没有新增能力实现或子目录。
- `config`/`policysettings` 包角色已登记，依赖方向合法。
- Agent token 长度/启用状态在 main、handler、availability 三处一致。
- `system_settings` 严格解码、默认值、validate hook 有负例。
- 策略写入 revision/CAS、409、同事务审计有并发和回滚测试。
- `FeatureDescriptor` 的 visibility/capability 分类完整，capability 有后端 guard。
- `PolicySnapshot` 在请求/任务边界只加载一次，fresh/cached 显式。
- 没有实现 model access、entitlement engine 或 credit/user group 定价合并。
- 验证只跑本面窄检查；全量测试、构建和浏览器验收留给汇总阶段，并如实记录未覆盖项。
