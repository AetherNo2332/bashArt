# S10 薄工具 / 协议辅助施工文档

> **现状校正（2026-12-11）**：本文是 S10 施工合同快照。薄工具与协议辅助现落在 `backend/internal/kernel`、`backend/internal/protocol`、`backend/internal/outbound`、`backend/internal/retrypolicy`；`internal/app` 已删除（step 18，`9aada8da2`），文中 `app/*.go` 证据路径失效。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

> 上位总纲：[基础能力前置总纲](../foundational-capability-prerequisites.md)
> 侦察依据：[codegraph 交叉扫描](../foundational-capability-recon-2026-12-06/07-codegraph-crosscut.md)
> 编排位置：[施工分工编排](README.md) §2、§3、§5；S10 / W3
> 串行裁决：本面主要落点不是文件锁；跨面接线可做最小改动并登记，完成本面当前阶段即停。
> 基线：`pr3` / `codex/pr3-takeover` / `827416222`
> 状态：施工规划；本文只定义切片、边界和门禁，不代表任何检查已运行

## 1. 目标与非目标

### 1.1 目标

只收口“语义已经明确、且已被多处复制”的后端薄工具，做到：

- handler 的分页、正整数和游标解析有唯一薄入口，非法值不再被静默吞掉；
- 明确语义的 Go 字符串/集合 helper 有契约测试，替换时行为可证明不变；
- 随机 ID 只抽纯生成器，失败策略由调用方显式选择；
- 每项都能独立落地、独立回退，不要求一次改完。

### 1.2 非目标

- 不建大一统 `internal/utils`、`internal/common` 或 `internal/platform` 工具箱；
- 不统一 offset 分页与 cursor 分页的语义、默认值或上限；
- 不统一业务 ID 前缀、长度、大小写和迁移脚本中的既有格式；
- 不改 S1 的 reason/retry 投影、S4 的资源生命周期、S2 的 logging、S6 的 Agent 运行时；
- 不在本面单独修改 app/storage 的归属或迁移 storage 删除分派；
- 不做迁移、命令投影等低收益随机 ID 替换。

### 1.3 落点硬规则

总纲 §2.1 继续生效：新能力不得放 `backend/internal/app/...`，也不得为过渡在 app 下建子包。

- handler 解析 helper 留在 `backend/internal/handler` 的既有薄工具面，不新建包；
- Go 字符串/集合 helper 只扩展 `backend/internal/kernel` 中已有、语义可命名的函数；
- 随机 ID 纯生成器放 `backend/internal/kernel`，由调用方保留前缀和失败策略；
- 若后续确需独立包，必须先登记 `backend/internal/architecture/package_roles.go`，未知包不得默认归到 app。

## 2. 主要落点与保护路径

### 2.1 主要落点

| 路径 | 允许的改动 |
| --- | --- |
| `backend/internal/handler/project.go` | 现有 `parsePositiveQueryInt` / `parsePaginationQuery` 的薄扩展或迁出到同包 helper 文件 |
| `backend/internal/handler/*_test.go` | 新增解析 helper 的表驱动测试 |
| `backend/internal/handler/agent_pagination.go` | 仅把通用区间解析收敛到薄 helper；Agent 专属默认值和错误文案留在本文件 |
| `backend/internal/handler/plugin.go` | 仅 `eagle/items` 的 `limit/offset` 解析 |
| `backend/internal/handler/agent_memory_document.go` | 仅 `limit` 解析 |
| `backend/internal/handler/ecommerce_*_routes.go` | 仅分页/游标入参解析 |
| `backend/internal/kernel/util.go` 及同包 `*_test.go` | 语义明确的字符串/集合 helper 与随机 ID 纯生成器 |
| 消费方文件 | 只替换对上述 helper 的调用；不顺手重构业务逻辑 |

### 2.2 保护路径

- `backend/internal/app/**`：本面不新增能力，也不为 helper 改 app 结构；
- `backend/internal/storage/**`、`backend/internal/assets/**`：storage 删除分派属于 S4/媒体计划扩展；
- `backend/internal/apierr/**`、`backend/internal/retrypolicy/**`：S1；
- `backend/internal/logging/**`、`backend/internal/correlation/**`：S2；
- `backend/internal/agentprofiles/**`、Agent 工具元数据：S6；
- `backend/internal/canvas/commands/**` 的 ID 生成和命令投影：本面只登记为不迁移项；
- `backend/internal/database/migrations_*.go`：迁移 ID 不替换。

## 3. 依赖与接口冻结点

### 3.1 依赖

| 依赖 | 用途 | 冻结方式 |
| --- | --- | --- |
| 现有 `parsePositiveQueryInt` / `parsePaginationQuery` | 已被 23 个生产路由函数使用，是已接受的分页入口 | 保持函数名与 `(value, fallback) -> (int, error)` 语义，先加能力再迁消费者 |
| `http-api.mdx` 的分页合同 | 各接口默认值、上限和游标字段以文档与 handler 现状为准 | 本面不改路由合同；只把解析集中，不改默认值 |
| `kernel` 现有 helper | `FirstNonEmpty`、`UniqueNonEmpty`、`TruncateRunes`、`NewID` 已有生产消费者 | 新语义用新名字或显式参数表达，不静默改变旧函数行为 |
| `architecture` 守卫 | 单文件 600 行、函数 120 行、圈复杂度 20；新包需登记角色 | 新 helper 文件不得把既有 handler 推过上限 |

### 3.2 接口冻结点

1. 分页 helper 只负责“解析 + 默认值 + 范围校验 + 返回错误”，不查询数据库、不决定业务默认值。
2. `PageQuery` 与 `CursorQuery` 是两个类型，不互相转换；cursor 不伪装成 page。
3. 字符串 helper 的 trim、省略号、去重顺序必须写进函数名或参数，不能靠调用方记忆。
4. 随机 ID 生成器只返回 `(string, error)` 或显式 `Must...`，不内置业务前缀、大小写或时间戳回退。

## 4. 原子施工切片

按“低风险、可后置”排序。前一片不完成，不开始后一片的消费者迁移。

### S10-1 分页/正整数薄 helper（先做）

**范围**

- 在 `backend/internal/handler` 增加 `QueryInt`、`PageQuery`、`CursorQuery` 三个薄 helper；
- 复用 `parsePositiveQueryInt` 和 `parsePaginationQuery`，不复制解析逻辑；
- 先补测试，再迁 6 组手写 `strconv.Atoi` 的绕过点。

**建议接口**

```go
type PageQuery struct {
    Page     int
    PageSize int
}

type CursorQuery struct {
    Cursor string
    Limit  int
}

func QueryInt(c *gin.Context, name string, fallback, min, max int) (int, error)
func PageQueryFrom(c *gin.Context, fallbackPageSize int) (PageQuery, error)
func CursorQueryFrom(c *gin.Context, cursorName string, fallbackLimit, maxLimit int) (CursorQuery, error)
```

约束：

- `QueryInt` 对缺省返回 fallback；显式空串、非整数、越界都返回错误，不静默回退；`max <= 0` 表示不设上限；
- `PageQueryFrom` 固定读取 `page` / `pageSize`，默认页仍为 1，页大小由调用方传入；
- `CursorQueryFrom` 只读取指定 cursor 字段和 `limit`，不假设 cursor 是数字或递增 ID；
- 错误文案带参数名，便于现有 400 响应定位；不在这里生成 reason，reason 仍由 S1 负责。

**首批迁移点**

| 文件 | 现状 | 迁移后 |
| --- | --- | --- |
| `backend/internal/handler/ecommerce_project_routes.go` | `Atoi(DefaultQuery("page"/"pageSize"))`，pageSize 只允许 20/50/100 | `PageQueryFrom` + 本路由保留 20/50/100 枚举校验 |
| `backend/internal/handler/ecommerce_knowledge_routes.go` | `Atoi(DefaultQuery("page"/"limit"))` | `QueryInt("page", 1, 1, 0)` + `QueryInt("limit", 20, 1, 0)` |
| `backend/internal/handler/ecommerce_round_routes.go` | `Atoi(DefaultQuery("limit"/"before"))`，before 可为 0 | `QueryInt("limit", 10, 1, 0)` + `QueryInt("before", 0, 0, 0)` |
| `backend/internal/handler/ecommerce_skill_catalog_routes.go` | 两处 `Atoi` 忽略错误 | `QueryInt("page", 1, 1, 0)` + `QueryInt("limit", 50, 1, 0)`，非法值返回 400 |
| `backend/internal/handler/plugin.go` | `limit/offset` 忽略错误 | `QueryInt("limit", 60, 1, 0)` + `QueryInt("offset", 0, 0, 0)` |
| `backend/internal/handler/agent_memory_document.go` | `Atoi(Query("limit"))` 忽略错误 | `QueryInt("limit", 0, 0, 0)`，0 表示沿用 service 默认 |

**退出条件**

- 上述 6 个文件的裸 `strconv.Atoi` 分页解析清零；
- `TestParsePaginationQueryUsesDefaultsAndRejectsInvalidValues` 保留并通过；
- 新增 `QueryInt` / `PageQueryFrom` / `CursorQueryFrom` 的表驱动测试，覆盖缺省、空串、非整数、0、负数、超上限；
- 各路由原有默认值、上限和错误状态码不变；
- 现有 `parsePaginationQuery` 调用面不改行为，可先不迁移。

**回退**

helper 是新增函数，回退只需把 6 个迁移点恢复为原解析；不涉及数据结构或路由合同。

**明确不做**

- 不把现有 `parsePaginationQuery` 调用面改成 `PageQueryFrom`；两者可长期并存；
- 不统一 `pageSize` 与 `limit` 的字段名；
- 不给 `page` 增加全局上限，除非该路由已有上限。

### S10-2 游标薄 helper（第二）

**范围**

- 复用 `taskTextEventCursor` 的“query 优先、header 兜底、取较大值”语义，抽出 `CursorQueryFrom` 的 header 支持；
- 先覆盖 `agent_wake_stream.go`、`agent.go` 的 SSE 游标，再评估 `canvas_events.go`；
- `creation_platform.go` 的 `after` 是字符串游标，不走数字 helper。

**现状差异**

| 位置 | 现状 | 处理 |
| --- | --- | --- |
| `backend/internal/handler/routes.go:298` | `after` 与 `Last-Event-ID` 都解析，取较大值，非法返回 400 | 作为数字 cursor helper 的基准语义 |
| `backend/internal/handler/agent_wake_stream.go:26` | `firstAgentCursor` 只取 header 或 query，不取较大值 | 迁移到同一 helper，保持“header 优先”还是改为“取较大值”必须先补测试确认 |
| `backend/internal/handler/agent.go:467` | 复用 `taskTextEventCursor` | 已一致，不重复改 |
| `backend/internal/handler/canvas_events.go:49` | `after` 是 int64 且要求 epoch | 只复用数字解析，epoch 规则留在 commands 域 |
| `backend/internal/handler/creation_platform.go:108` | `after` 是 opaque string | 不迁移 |

**退出条件**

- 数字 cursor helper 的测试覆盖：仅 query、仅 header、两者都有、非法、负数、超大 int64；
- `agent_wake_stream` 的 SSE 验收测试通过，事件顺序和去重不变；
- 不改变 `canvas_events` 的 `epoch` 必填规则和 reason。

**回退**

保留 `firstAgentCursor` 作为薄 wrapper 一个迭代；确认无差异后删除。

### S10-3 字符串/集合 helper 语义测试（第三）

**原则**

同名不等于同语义。先补测试，再决定是否替换；不为了“统一”改变现有输出。

**候选与真实差异**

| helper | 现状差异 | 建议 |
| --- | --- | --- |
| `firstNonEmpty` | `kernel`、`hostupdate`、`production` trim 后返回 trim 值；`jianying`、`protocol`、`shortplay`、`ecommerceagent` 只判断 trim 但返回原值；`app/resource.go` 已转调 kernel | 只把“返回 trim 值”的调用方迁到 `kernel.FirstNonEmpty`；“保留原值”的调用方保留本地函数或改用新名字 `FirstNonBlankRaw` |
| `truncateRunes` | `kernel` 加 `...`；`auth`、`production` 不加；`ecommerceagent` 加 `…`；`app/task_output.go`、`canvas/commands` 已转调 kernel | 新增 `TruncateRunesNoEllipsis` 或 `TruncateRunesWithSuffix`，旧 `TruncateRunes` 不改；新函数明确 `limit <= 0` 返回空串；按调用方语义逐个迁移 |
| `uniqueStrings` | `protocol/payment_rpc` 保留空串和首次顺序；`app/ark_portrait_admin` trim 并丢空；`prompts/prompt_template` 只去相邻重复；`repository/logical_models` 丢空但保留首次顺序 | 拆成 `UniqueStringsPreserveOrder`、`UniqueNonEmptyTrimmed`、`DedupeAdjacent` 三个明确函数；不做一个 `uniqueStrings` 通吃 |
| `containsString` | `auth/email_admin`、`canvas/capability`、`app/project_asset` 各自实现 | Go 1.25 直接用 `slices.Contains`，不抽 helper |
| `stringValue` / `stringSlice` | `any` 转字符串/切片的规则不同 | 本面不处理；属于 JSON 协议适配，留给对应域 |

**退出条件**

- 每个候选 helper 先有表驱动测试，覆盖空串、纯空白、中文、超长、重复、nil/空切片；
- 替换只发生在测试证明输出完全一致的调用点；
- `kernel` 新增函数有独立测试；旧函数保留，不删除导出 API；
- 不新增 `internal/utils` 包。

**回退**

逐个调用点替换，单点回退；新增函数可保留但不得被未迁移调用方使用。

### S10-4 随机 ID 纯生成器（第四）

**范围**

- 在 `kernel` 增加 `RandomHexID(bytes int) (string, error)` 和显式 `MustRandomHexID(bytes int) string`；
- 只迁移“纯随机 hex、失败可显式处理”的调用点；
- 不迁移迁移脚本、命令投影、财务后缀、剪映 UUID 等有格式或稳定性要求的点。

**现状差异**

| 位置 | 现状 | 处理 |
| --- | --- | --- |
| `backend/internal/kernel/util.go:12` | 16 字节 hex，失败回退 UnixNano | 保留 `NewID` 兼容；新代码用 `RandomHexID` |
| `backend/internal/handler/request-context.go:64` | 12 字节 hex，带 `req-` / `trace-` 前缀，失败返回 `prefix-unavailable` | 迁移到 `RandomHexID(12)`，前缀和失败文案留在 handler |
| `backend/internal/handler/resource_upload_session.go:57` | 12 字节 hex，失败回退 UnixNano | 迁移到 `RandomHexID(12)`，失败策略改为显式错误或保留回退需单独决定 |
| `backend/internal/repository/canvas_command_projection.go:16` | 16 字节 hex，失败返回 error | 可迁移到 `RandomHexID(16)` |
| `backend/internal/repository/finance.go:294` | 16 字节 hex，失败返回 `"fallback"` | 不迁移；财务后缀需要单独评估唯一性 |
| `backend/internal/jianying/draft.go:120` | 16 字节大写 UUID，忽略 rand 错误 | 不迁移；格式和容错是剪映合同 |
| `backend/internal/database/migrations_zzzzzzzz_canvas_field_source.go:196` | 16 字节 hex，失败返回 error | 不迁移；迁移稳定性优先 |

**退出条件**

- `RandomHexID` 测试覆盖长度、hex 字符集、不同调用不重复（抽样）、`bytes <= 0` 返回错误；
- `MustRandomHexID` 只用于测试或启动装配等 panic 可接受的位置，不进入请求处理路径；
- 迁移点保留原有前缀、长度和错误语义；
- 没有业务前缀、大小写或时间戳回退被塞进生成器；
- `go test ./internal/kernel` 和受影响包的窄测试通过。

**回退**

生成器是新增函数；单点回退不影响其他调用方。

### S10-5 storage 删除分派扩展（只登记，不实施）

**结论**

本面不单独修改 app/storage 归属。`backend/internal/app/resource_delete.go:292` 的 `deleteStoredResourceObject` 逐厂商 switch 和 `backend/internal/storage/objects.go` 的四个 Delete 函数，作为媒体/存储既有计划的扩展处理。

**交接**

- 归 S4 资源生命周期或 browser-first media delivery 的 §2.7.2；
- 若媒体计划先落地，S10 只消费其统一删除接口，不另建第二套 registry；
- 本面不新增 `storage.DeleteObject`，也不把 local 删除搬进 storage。

## 5. 消费者迁移顺序与旧路径删除条件

### 5.1 迁移顺序

1. S10-1 先迁 6 组手写分页解析，保留现有 `parsePaginationQuery` 调用面不动；
2. S10-2 迁数字 cursor，先 `agent_wake_stream`，再评估 `canvas_events`；
3. S10-3 按 helper 逐个补测试、逐个替换；
4. S10-4 只迁纯生成器调用点；
5. S10-5 等媒体计划。

### 5.2 旧路径删除条件

| 旧路径 | 删除条件 |
| --- | --- |
| 6 组手写 `strconv.Atoi` 分页解析 | 对应路由测试通过，且非法值返回 400 |
| `firstAgentCursor` | 数字 cursor helper 测试通过，SSE 验收测试通过 |
| 本地 `firstNonEmpty` / `truncateRunes` / `uniqueStrings` | 调用方全部迁移且测试证明输出一致；未迁移的保留 |
| `kernel.NewID` | 不删除；新代码不再新增调用即可 |
| `deleteStoredResourceObject` | 由 S4/媒体计划决定，不在本面删除 |

## 6. 硬门禁、软门禁与窄检查

### 6.1 硬门禁

- 分页/游标非法值不得静默变成默认值；
- `page` 与 cursor 不得互相转换；
- helper 不得改变现有路由的默认值、上限、状态码和错误文案语义；
- 字符串 helper 替换必须有输出一致性测试；
- 随机 ID 生成器不得内置业务前缀、大小写或时间戳回退；
- 新代码不得落 `internal/app`，不得新增未登记顶层包；
- 不新增 architecture baseline 条目。

### 6.2 软门禁

- 现有 `parsePaginationQuery` 调用面可暂不迁移，登记为后续收口；
- `canvas_events` 的 epoch 规则暂留 commands 域；
- 未迁移的本地 helper 可保留，但不得被新代码继续复制。

### 6.3 后续窄检查（规划阶段不执行）

```powershell
cd backend
go test ./internal/handler -run 'TestParsePaginationQuery|TestQueryInt|TestPageQuery|TestCursorQuery' -count=1
go test ./internal/kernel -count=1
go test ./internal/handler -run 'TestAgentWake|TestTaskTextEventCursor' -count=1
go test ./internal/architecture -count=1
```

涉及具体消费方时，只补该包的窄测试；全量 `go test ./...` 留给汇总阶段。

## 7. 与其他面的交接

| 面 | 交接点 | 规避 |
| --- | --- | --- |
| S1 API 错误/reason/retry | helper 只返回 `error`，不生成 reason；400 投影仍走现有 `fail` / `failService` | 不在本面新增 reason 常量或重试分类 |
| S2 correlation/audit/redaction | `request-context.go` 的 ID 生成可复用 `RandomHexID`，但 correlation 语义、header 校验和日志字段仍归 S2 | 不把 `RandomHexID` 做成 correlation 包 |
| S4 资源生命周期 | storage 删除分派只登记为扩展 | 不改 `app/resource_delete.go` 的归属，不建第二套删除 registry |
| S6 Agent 运行时 | `agent_pagination.go` 只收敛通用区间解析，Agent 默认值和错误文案保留 | 不改 Agent 工具元数据、权限或 run 生命周期 |
| S9 Web | 前端分页参数名和错误展示不由本面改 | 不改 `web/` |

## 8. 汇总阶段责任

- 汇总阶段统一跑后端全量测试、架构守卫和 OpenAPI 合同测试；
- 确认没有新增 `internal/app` 子目录或未登记包；
- 确认 architecture baseline 只下调或删除，不新增；
- 若 S10-1 改变了任何路由的 400 行为，必须同步 `docs/content/docs/backend/http-api.mdx` 和 OpenAPI；
- 交付说明列出实际运行的窄检查、未覆盖项和保留的旧路径。

## 9. 风险与反模式

| 风险/反模式 | 规避 |
| --- | --- |
| 把 `page` 和 cursor 统一成 `PageQuery` | 两个类型、两个入口，语义不互转 |
| 为“统一”改变 `firstNonEmpty` 的 trim 返回值 | 先测试，按调用方语义选函数 |
| 把 `truncateRunes` 统一加 `...` | 新增带后缀/不带后缀的明确函数，旧函数不改 |
| 把 `uniqueStrings` 做成一个通吃函数 | 按“保留空串/丢空/只去相邻”拆成三个函数 |
| 随机 ID 统一前缀和大小写 | 生成器只产 hex，前缀和大小写留在调用方 |
| 在 `internal/app` 下建 `utils` 过渡 | 禁止；helper 留 handler/kernel 或既有域包 |
| 为分页 helper 新建顶层包 | 先不建；确需时登记 `package_roles.go` |

## 10. 完成定义

- 6 组手写分页解析已迁移，非法值返回 400；
- 数字 cursor helper 有测试，`agent_wake_stream` 验收通过；
- 至少一个字符串 helper 完成“测试先行 + 一致替换”；
- `RandomHexID` 有测试，至少一个真实调用点迁移；
- storage 删除分派有明确交接记录，未在本面改归属；
- 未新增 `internal/app` 能力、未新增 architecture baseline 条目；
- 文档、测试和回退说明齐全。
