# 基础能力前置总纲：拆包与应用拆分前的共享合同层

> **现状校正（2026-12-11）**：本文是 2026-12-06 的总纲快照。「让 `internal/app` 消失」的目标已达成（step 18，`9aada8da2`；`app_shrink_baseline.json` = `target:0` / `files:[]`），文中列出的基础能力包均已落地：`apierr`、`correlation`、`redact`、`durablejob`、`assets`、`config`、`policysettings`、`auth`、`authz`、`identity`、`observability`、`kernel`、`outbound`、`protocol`、`storage`、`eventbus`、`eventsync`、`retrypolicy`、`logging`。
> 文中债务清单的 `backend/internal/app/...` 行号证据属当时坐标，已随目录删除失效。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](./architecture-current-state-2026-12-11.md)，验证口径见 [验证手册](./verification-playbook-2026-12-11.md)。

> 日期：2026-12-06（2026-12-07 补执行状态与文档组索引）
> 工作树：`F:\Trae projects\open-ai-canvas-pr3`
> 分支：`codex/pr3-takeover`；当前 HEAD 以 `git rev-parse HEAD` 为准（断点坐标见 [基础能力线断点报告](foundational-capability-construction-2026-12-06/BREAKPOINT-2026-12-06.md)）
> 状态：总纲 + 施工排序；S1/S5/S3/S2 四面已落地首批代码，其余面仍为规划
> 文档组：[基础能力缺口侦察文档组](foundational-capability-recon-2026-12-06/README.md)、[基础能力施工分工编排](foundational-capability-construction-2026-12-06/README.md)
> 外部并行轨道：task 控制面、identity/authz 基础包由另一个并发会话负责；本文不重复其内部设计，只定义它们与其他基础能力的边界和消费关系。
> 提交与 PR：按 2026-12-06 用户裁决，本线的 commit 切分、`VERSION` bump、`CHANGELOG`、push 和 draft PR 全部移交 task 控制面会话执行；本文档线只负责文档与代码事实。

## 0. 结论先行

| 结论 | 落地口径 |
| --- | --- |
| 这些基础能力应先于拆包/拆 app，但不是“所有消费者迁完才能拆” | 先把共享合同、单一 owner、负例和架构守卫立起来，再开始拆包；消费者迁移可以与拆包并行推进。 |
| 需要的是多个窄基础能力，不是一个大一统 `common`/`platform` | 每个能力有独立 owner、稳定契约、失败语义和消费者集合；业务 payload、状态机和提示词仍留在域内。 |
| 最优先的横切合同是错误/重试与关联/审计/脱敏 | 它们被 handler、worker、SDK、前端和拆出的每个包同时消费；先拆包会让每个包复制一套 reason 和错误投影。 |
| 数据完整性的前置能力是 durable job 与资源生命周期 | 这两类不一致会随拆包扩散成多套 claim/lease 和删除/引用规则，且属于安全/数据硬门禁。 |
| 配置策略与 Agent 运行时能力也必须前置 | 否则 cloud agent、ecommerce、drama 等包拆出后会各自读 env、各自维护权限/工具/feature 名单。 |
| task 与 identity 是并行前置轨道，不是本文重复施工对象 | 它们提供 Principal/Grant/ExecutionLease 等合同；本文的基础能力应消费这些合同，而不是另造 owner 授权或任务状态机。 |

**一句话**：先把会随包边界扩散的横切不变量收口成可消费的窄合同，再拆包；拆包本身不应是发现和修复这些不变量缺失的手段。

### 0.1 执行状态（2026-12-06 断点）

| 面 | 能力 | 状态 | 落点 |
| --- | --- | --- | --- |
| S1 | 错误 / reason / 重试 | 已落地（合同 + handler 消费） | `internal/apierr`、`internal/retrypolicy` |
| S5 | 配置 / 策略 / feature 快照 | 已落地（合同 + platform 消费） | `internal/config`、`internal/policysettings`、`platform` |
| S3 | 持久作业原语 | 已落地（原语 + SQLite 契约） | `internal/durablejob` |
| S2 | 关联 / 审计 / 脱敏 | 已落地（合同 + 渠道与恢复路径消费） | `internal/correlation`、`internal/audit`、`internal/redact`、`logging` |
| S8 | 插件权限宿主 | 规划 | 后端 `protocol` + 前端 plugin host |
| S9a | Web 能力与 scope | 规划 | `web/src/lib` / `web/src/services` |
| S4 | 资源引用 / 生命周期 | 规划 | 扩展 `internal/assets` |
| S6 | Agent 运行时能力 | 规划 | 扩展 `agentprofiles` |
| S7 | 可观测性 / TaskLog | 规划 | 扩展 `observability` |
| S9b | Web 展示与生命周期 | 规划 | `web/src/lib` |
| S10 | 薄工具 / 协议辅助 | 规划 | 各自最小模块 |

首批四面共 8 个新包、43 个文件、2983 行生产代码 + 1446 行测试，全部窄检查通过；当时唯一的硬阻塞是 `internal/app` 接线撞上 app-shrink 棘轮（详见断点报告 §4）。该守卫已收敛为纯文件清单门禁：只硬拦新增生产文件，不统计行数与导出声明，`CAPABILITY-APP-SHRINK-01` 转为跟踪 app 文件数只减不增。S1/S5/S3/S2 的合同细节、已验证命令和技术债登记只在断点报告与各面施工文档中维护，本文不重复。

## 1. 为什么必须先于拆包

### 1.1 当前问题是“不变量没有 owner”

侦察结果反复出现同一模式：

- owner/actor 由各入口的裸字符串参数表达，授权靠各业务自己的 `ForUser` 查询；
- 同一个错误在不同链路得到不同的可重试判断；
- 同一个后台 job 生命周期在资源、短剧、支付、Agent、drama 各写一套 claim/lease/attempt；
- 同一个资源角色在画布用 `first-frame`，在 workbench/protocol 用 `first_frame`；
- 同一个 feature 或配置在 env、system setting、前端路由和 handler 各解释一次；
- 同一个 Agent 工具在审批、回执、CLI、读缓存各维护一份名单；
- 同一个任务/Agent 状态在前端多个页面各写一套终态和展示规则。

这不是“重复代码多”，而是每个业务包都在自己回答本应由共享层回答的问题。

### 1.2 先拆包会放大问题

拆包会把“同一文件里的重复”升级为“多个包之间的协议分叉”：

- 错误与 reason 一旦随 handler/服务拆出，前端会面对多套 envelope 和重试语义；
- job claim/lease 一旦随 worker 拆出，每一套队列都会形成自己的 fencing 规则；
- 资源引用/删除一旦随 canvas、shortplay、ecommerce、storage 拆出，删除安全和容量统计将无法统一审计；
- Agent 配置、权限模式、工具能力一旦随 cloud agent 拆出，新增业务 Agent 必须同时改多套名单；
- 配置和 feature gate 一旦随业务包拆出，新增开关会出现多套默认值和执行面；
- 前端状态/存储作用域一旦随页面拆出，切号和异步回调的隔离只能靠每个页面自觉。

**拆包不是这些问题的解法，反而会让它们更难回收。**

### 1.3 “前置”到什么程度

前置不要求先完成所有消费者迁移，也不要求第一版完美。每个能力达到以下状态即可进入拆包：

1. 有唯一 owner 包/模块；
2. 有类型化公共契约和明确错误/降级语义；
3. 至少一个真实生产消费者完成接入；
4. 硬门禁负例可运行并通过；
5. 有架构守卫阻止新代码继续绕过；
6. 其余消费者有明确迁移清单和旧路径删除条件。

这对应项目已确定的 0→1 与快速迭代纪律：先成立、再完善；硬门禁不放行，软门禁可登记债务，但不得冒充通过。

## 2. 判定标准：什么值得成为基础能力

一个候选只有同时满足以下条件，才建议成为共享基础能力：

| 判据 | 要求 |
| --- | --- |
| 多消费者 | 至少两个真实生产模块需要同一判断/协议/生命周期，或一个全局控制面需要被所有消费者遵守。 |
| 稳定契约 | 输入/输出、错误语义、失败关闭方式和幂等规则能独立描述，不依赖某个页面或 provider 私有字段。 |
| 独立变化原因 | 能力本身有独立演进节奏；业务 payload、优先级、提示词和状态机仍属域内。 |
| 单一 owner | 能指定一个包或模块拥有规则与执行面，而不是只提供“工具函数”让调用方继续自行判断。 |
| 可验证 | 能用契约测试、负例、并发/回放测试或架构守卫证明没有绕过。 |

**不应抽包的情况**：

- 只有一个消费者，或只是页面私有展示；
- 同名但语义不同，例如不同领域的 `failed/running` 状态；
- 纯业务策略，例如 drama 分池优先级、ecommerce 批次策略；
- 只是 1–3 行工具函数，且语义没有明显漂移；
- 把状态机、payload、错误分类和队列生命周期硬塞进“大一统框架”。

### 2.1 包落点硬规则：app 只做组合根

后续目标是让 `internal/app` 消失，因此抽出的能力不得再放到 `app` 下面，也不得以“先放 app 过渡”为默认路径：

- `internal/app` 只允许保留 `cmd/server` 的装配、端口注入、旧路径 bridge 和迁移期回退；不得新增能力实现、领域规则、公共 DTO 或新的子包。
- 新基础能力放 `backend/internal/<capability>`，例如 `apierr`、`correlation`、`audit`、`redact`、`durablejob`、`config`、`policysettings`；不要在 `internal/app` 下建同名目录。
- 已有域包的能力扩展放该域包的明确子面，例如 `assets` 的引用/生命周期、`agentprofiles` 的运行时描述符；不要为了“先抽出来”新建 `internal/app/assetsx`、`internal/app/agentx` 一类中间层。
- 消费者适配器放 `internal/taskadapters/<consumer>` 或对应业务域，例如 `internal/canvas/taskbinding`；不得放 `internal/app/...`。
- 前端同理：纯规则/展示放 `web/src/lib`，副作用和跨页面服务放 `web/src/services`，页面私有逻辑留在页面目录；不得把新平台能力塞进 `pages` 或新建“app”式大目录。
- 如果迁移期必须保留桥接代码，桥接只能是未导出的 wiring/adapter，且有明确删除阶段；新消费者不得依赖它。
- 架构守卫增加落点规则：禁止在 `internal/app` 下新增子目录；`app` 不得新增对外能力 API；新增包必须登记 `architecture/package_roles.go`，未知包不得以 app 为默认父级。

## 3. 能力地图

| ID | 能力族 | 缺的共享合同 | 建议 owner | 优先级 | 对应报告 |
| --- | --- | --- | --- | --- | --- |
| F0 | identity + authz | Principal/OwnerScope/Capability/Grant、目标授权器 | 并发会话负责 | 外部前置 | task-control-plane 方案 |
| F0T | task 控制面 | 全局任务身份、状态机、ExecutionLease、结果路由 | 并发会话负责 | 外部前置 | task-control-plane 方案 |
| F1 | API 错误 / reason / 重试 | 统一 HTTP 投影、按 surface 的 reason 注册表、可重试分类、Retry-After | `internal/apierr` + `internal/retrypolicy` | P0 | 04 / 07 / 05 |
| F2 | 请求关联 / 审计 / 脱敏 | request/trace 贯穿、结构化审计事件、共享敏感数据规则 | `internal/correlation`、`internal/audit`、`internal/redact` + 扩展 `logging` | P0 | 04 |
| F3 | 持久作业原语 | DB claim/lease/heartbeat/attempt/terminal CAS、纯退避策略 | `internal/durablejob` + 纯 retry policy | P0 | 03 / 07 |
| F4 | 资源引用 / 生命周期 | ResourceRef、角色词表、引用登记、删除仲裁、派生对象、representation | 扩展 `internal/assets` 的引用/生命周期面 | P0 | 02 / 05 / 07 |
| F5 | 配置 / 策略 / feature 快照 | typed config、policy settings registry、revision/CAS、feature descriptor、请求级快照 | `internal/config`、`internal/policysettings` + 扩展 `platform` | P0 | 01 / 05 |
| F6 | Agent 运行时能力 | Profile→不可变 RuntimeDescriptor、权限策略、工具能力元数据、run 生命周期 | 扩展 `agentprofiles` / Agent 域 | P0 | 06 / 05 |
| F7 | 可观测性 / TaskLog | 统一事件与指标发射面、结构化任务事件 | 扩展 `observability` + TaskLog | P1 | 04 |
| F8 | 插件权限宿主 | 版本化权限目录、contribution→权限映射、manifest 校验、宿主 fail-closed | 后端 protocol + 前端 plugin host | P1 | 06 / 05 |
| F9 | 前端平台合同 | feature catalog、任务/Agent presentation、user-scope storage/query、资源展示、错误展示 | `web/src/lib` / `web/src/services` 的窄模块 | P1 | 05 / 07 |
| F10 | 薄工具 / 客户端 | 分页解析、本机 runtime 客户端、明确的 Go helper 语义、随机 ID 生成 | 各自最小模块 | P2 | 07 |

## 4. P0：拆包前必须成立的能力

### F1. API 错误 / reason / 重试合同

**不变量**

- 同一个错误在 HTTP、SDK、前端、worker 中得到同一语义；
- reason 按 surface 分命名空间，不把 HTTP envelope、canvas 命令、Agent 事件混成一个全局枚举；
- “未提交 / 可重试 / 可重试但结果不确定 / 终止”必须显式区分；
- 客户端不得靠解析 `msg` 或重算 HTTP status 来猜测重试。

**现状证据**

- `kernel.AppError` 有 `Retryable`，但通用 HTTP 投影没有输出它：`backend/internal/handler/response.go:44-83`；
- `ModelError.Details` 在投影时丢失：`backend/internal/app/errors.go:65-95`、`backend/internal/handler/response.go`；
- 对象存储、轮询、协议创建、任务诊断、媒体恢复各自判断可重试：`backend/internal/storage/errors.go:53-63`、`backend/internal/generation/polling/poll.go:204-251`、`backend/internal/app/task_diagnostic.go:61-76`、`backend/internal/protocol/result_rules.go:189-205`；
- 前端 `ApiError` 已有机器字段，但页面普遍退化为 `error.message`：`web/src/services/api/request.ts:21`、`web/src/services/api/error-codes.ts:6`、`web/src/lib/generation-error.ts:27`；
- reason 注册表前后端漂移，Agent reason 未进入前端标准 union：`backend/internal/kernel/error_codes.go:28-64`、`backend/internal/kernel/agent_errors.go:5-16`、`web/src/services/api/error-codes.ts:15-43`。

**目标合同**

- `internal/apierr`：把任意错误投影为 `status/code/reason/message/retryable/details`，保留领域错误类型和 creation platform 稳定错误码；
- 按 surface 建注册表：HTTP envelope、canvas command、Agent event 各自有 typed reason；共享生成/校验工具，不共享业务语义；
- `internal/retrypolicy`：输出 `not_submitted / retryable / retryable_uncertain / terminal`，携带 `RetryAfter` 和来源；
- 前端复用同一 reason 契约，提供 `presentApiError()`，不新造错误类型；
- provider/SDK 的错误分类留在域内，只消费统一结果。

**消费者 / 硬门禁**

- 消费者：所有 handler、task/资源/支付/Agent worker、创作平台 SDK、Web `http`/页面。
- 硬门禁：未知错误不得默认重试；上游可能接单时必须进入 uncertain 而不是重复提交；重复任务/扣费负例；reason union 漂移必须由契约测试或生成校验阻断。

**不做**

- 不合并成一个全局 reason 枚举；
- 不替换 `creationplatform.Error` 或 task `LifecycleError`；
- 不把 provider 特定状态码搬进公共 policy。

### F2. 请求关联 / 管理员审计 / 脱敏基础合同

**不变量**

- 一次用户操作可以从 HTTP 请求串到 task、provider 调用、Agent run、任务日志和审计；
- 管理员高风险写操作必须有同事务审计，不允许 `_ = audit(...)` 静默丢失；
- 密钥、Header、DSN、上游地址和用户敏感正文进入日志/审计/诊断前必须有统一规则。

**现状证据**

- `handler` 生成 request/trace，但应用层没有 context helper；画布拆镜使用 `context.Background()`，cloud agent 把 `run.ID` 当 `TraceID`：`backend/internal/handler/request-context.go:21-54`、`backend/internal/app/canvas_storyboard_split.go:134-196`、`backend/internal/app/cloud_agent_runtime.go:360,536`；
- 系统渠道创建/复制/更新/删除无审计；5 处恢复操作丢弃审计错误：`backend/internal/app/admin_channels.go:89-119,122-196,221-271,302-321`、`backend/internal/app/provider_task_recovery.go:80,132,220,226`；
- 脱敏至少 5–6 套：`backend/internal/platform/api_call_payload.go`、`backend/internal/task/runtime/redaction.go`、`backend/internal/app/diagnostics.go`、`backend/internal/handler/custom_proxy.go`、`backend/internal/generation/errors.go`；
- 日志出口统一但字段合同缺失，约 110 处 `log.Printf` 与 `slog` 混用：`backend/internal/logging/logging.go`、`backend/internal/handler/response.go`。

**目标合同**

- `internal/correlation`：`WithRequest(ctx, IDs)` / `IDsFrom(ctx)`，handler 入口填充，task/agent/provider 显式继承；
- `internal/audit`：typed `AuditEvent{actor, action, target, reason, request_id, trace_id, metadata}`；`WithAudit(tx, event)`；action 常量目录；禁止调用点丢弃错误；
- `internal/redact`：Header/Query/Body/Text/URL/DSN 策略、统一占位符、流式适配器；诊断包白名单仍保留在诊断域；
- 扩展 `logging`：字段常量、`WithRequestContext`、错误日志强制关联 ID、`SafeError/SafeExcerpt`。

**消费者 / 硬门禁**

- 消费者：所有 handler、后台 worker、管理员写路径、诊断包、API 调用日志、Agent 事件。
- 硬门禁：trace 不能断在 HTTP 到任务/Agent；审计与业务写入同事务；密钥/敏感 Header 不入日志/审计；审计写入失败不得静默忽略。

**不做**

- 不新建第二套日志出口；
- 不删除诊断包自己的白名单和截断；
- 不把登录日志掩码、provider 错误分类强行并入通用 redactor。

### F3. 持久作业原语与纯退避策略

**不变量**

- 同一持久 job 在任意时刻至多一个有效 claim；
- lease 过期可接管，旧 claim 的 renew/finish/retry 必须失败；
- attempt、next attempt、terminal 状态和最终结果有单条件 CAS；
- 支付 inbox、资源删除、短剧终态等高风险路径不能被迟到 worker 覆盖。

**现状证据**

- 资源补传、资源删除、task worker、provider cancellation 各自复制 PostgreSQL `SKIP LOCKED` / SQLite 条件更新：`backend/internal/repository/resource_offload.go:25-63`、`resource_deletion.go:12-53`、`repository_tasks.go:61-110,400-425`；
- 短剧 `FinishShortplayJob` 只按 id 写终态，无 claim token：`backend/internal/repository/repository_shortplay_jobs.go:238-249`；
- payment notification 无 claim/lease，callback 与 worker 可并发处理：`backend/internal/model/models_payment.go:144-159`、`backend/internal/repository/payment.go:264-286`、`backend/internal/app/payment.go:360-389`；
- resource offload 有 lease 但不续租，最终资源切换不对 claim fencing：`backend/internal/app/resource_offload_worker.go:22-23,151-166`、`backend/internal/repository/resource_offload.go:85-101`；
- drama 项目锁 2 分钟无续租，后续整行 Save：`backend/internal/app/drama_orchestrator.go:20,75-84,253-254`、`backend/internal/repository/repository_drama_queries.go:247-249`；
- Agent tool op 只有 lease，无 attempts/next：`backend/internal/model/agent_scheduler.go:25-37`、`backend/internal/repository/agent_scheduler.go:163-199`；
- 退避公式至少 7 套：payment、resource deletion/offload、agent message、cloud agent recovery、canvas materialization、generation polling。

**目标合同**

- `internal/durablejob`：`Claim`、`Renew/Heartbeat`、`Retry`、`Finish`、`Fail`、`ReapExpired`；
- 只拥有数据库状态操作和方言适配，不拥有业务 payload、优先级、错误分类和用户可见文案；
- 提供 claim token/epoch、lease owner/expiry、attempts、next attempt、terminal CAS；
- 纯 `Backoff(attempt, base, cap, jitter, retryAfter)`，各队列自己选参数和可重试资格；
- task 控制面的 `ExecutionLease` 可消费该原语，但 task 仍是 task 表的唯一业务 owner；不得出现第二套 task 控制面。

**首批真实消费者**

- shortplay：claim token + 终态 CAS（最高价值、范围小）；
- payment notification：inbox claim + processed/failed 条件写；
- resource offload/deletion：续租 + 最终切换/删除 fencing；
- drama：项目 lease 续租或单 job token + 字段级 CAS；
- Agent tool operation：attempts/next/max budget。

**硬门禁**

- 两 claimant 只能一个成功；
- 旧 claim 的 renew/finish/retry 必须失败；
- 租约过期可接管且不产生双写；
- payment 重复通知不重复入账，inbox 状态不被迟到 failed 回退；
- 资源删除/切换不与 job 状态分叉；
- 多实例测试、SQLite/PostgreSQL 条件更新测试。

**不做**

- 不建“大一统 scheduler”；
- 不把 drama 分池、ecommerce 批次、provider 错误分类搬进公共包；
- 不替换 task 控制面，也不要求所有队列一次性迁移。

### F4. 资源引用 / 生命周期 / representation 合同

**不变量**

- 每个存储对象都有 typed 引用和可审计的生命周期；
- 删除前能找到所有业务引用，解析失败必须 fail closed；
- 同一资源角色在不同入口有同一语义；
- 角色 representation 的选择顺序和可用性判定只有一个 resolver；
- 原件、播放副本、缩略图等派生对象都进入删除和容量计量。

**现状证据**

- shortplay 直接媒体行和 ecommerce `PlanJSON` 未进入固定引用表清单：`backend/internal/model/models_shortplay.go:108`、`backend/internal/repository/repository_shortplay_media.go:92`、`backend/internal/model/models_ecommerce.go:39`、`backend/internal/repository/resource_reference.go:327`；
- 播放副本独立 `playback/`，删除 job 只冻结原始 `ObjectKey`，容量只算 `resources.size`：`backend/internal/model/models_project.go:52`、`backend/internal/app/resource_delete.go:308`、`backend/internal/app/video_transcode.go:311`、`backend/internal/repository/repository_storage_resources.go:133`；
- `thumbnail` 变体有访问回退但无生产端：`backend/internal/assets/access.go:139`、`backend/internal/repository/repository_storage_resources.go:158`、`web/src/components/canvas/canvas-node-media-content.tsx:521`；
- 角色词表分叉：`first-frame`/`first_frame`、`last-frame`/`last_frame`：`backend/internal/canvas/contract/generation.go:162`、`backend/internal/workbench/tasks.go:314`、`backend/internal/protocol/request_values.go:151`；
- representation 选择重复 `turnaround_sheet → primary → front`，且 readiness 不一致：`backend/internal/app/asset_library.go:117`、`backend/internal/app/cloud_agent_character.go:150`、`web/src/components/canvas/canvas-character-reference-modal.tsx:36`；
- 引用 JSON 解析失败返回空集合，白名单和删除二次检查偏窄：`backend/internal/assets/references.go:30,175,184`、`backend/internal/repository/resource_cleanup.go:82`；
- 旧 `CanvasMediaVersion` 仍是第二数据源：`backend/internal/database/migrations_media_versions.go:20,61`、`backend/internal/repository/canvas_media_versions.go:34`。

**目标合同**

- canonical `ResourceRef` / `ReferenceRole`，在入口边界归一化 `first_frame`/`first-frame` 等词表；
- 扩展 `internal/assets` 的引用/生命周期面：登记、扫描、引用仲裁、删除协调、派生对象、容量计量；
- 单一 representation resolver：输入资源、角色、readiness/MIME，输出选择结果和拒绝原因；
- 引用提取失败显式报错；删除事务中的二次检查复用同一提取器；
- storage 删除分派作为媒体/存储计划的扩展，不另立第二媒体模块。

**硬门禁**

- 有业务引用时不得物理删除；
- 损坏/未知引用文档不得被当成“无引用”；
- 派生对象不得永久孤儿化；
- 同一角色在不同入口的选择结果一致；
- 旧媒体版本行要么迁移清理，要么进入引用扫描，不能沉默漏删。

**不做**

- 不为 shortplay 的域内媒体指针再造通用资产版本模型；
- 不重做 `assets/access` 投递策略和浏览器本地优先方案；
- 不让资源生命周期包拥有 canvas/drama/ecommerce 的业务状态。

### F5. 配置 / 策略设置 / feature 快照合同

**不变量**

- 同一部署配置只有一个 effective 判定；
- `system_settings` 的读取、默认值、严格解码、校验和写入 revision 有统一合同；
- 策略写入有 CAS 和同事务审计；
- 能力型 feature flag 必须有后端执行面，不能只在 UI 隐藏；
- 一个请求/任务使用同一 policy snapshot，强校验路径显式使用 fresh 读取。

**现状证据**

- 生产代码约 76 处 `os.Getenv`，布尔值至少三套语义；Agent token 存在“空/非空/≥32 字符”三种判定：`backend/cmd/server/main.go:89-90`、`backend/internal/handler/internal_agent.go:28-30`、`backend/internal/app/agent_scheduler_policy.go:110-112`；
- system settings 各自 `json.Unmarshal`，未严格解码、默认值不一致：`backend/internal/platform/feature_availability.go:201-215`、`backend/internal/platform/runtime_policy.go:406-424`、`backend/internal/app/credit_policy.go:53-70`、`backend/internal/auth/registration.go:177-187`；
- 策略写入 last-write-wins，审计在保存后：`backend/internal/platform/feature_availability.go:107-115`、`backend/internal/platform/runtime_policy.go:365-377`、`backend/internal/app/credit_policy.go:95-105`；
- `inspirationSourcesVisible` 只在前端隐藏，公开 feed 仍返回来源：`backend/internal/handler/inspiration_feed.go:13-24`、`backend/internal/inspirations/feed.go:11-22`、`web/src/pages/inspirations/index.tsx:70-145`；
- 一次 admission 多次读 policy，2 秒缓存与文档“强校验直读 DB”不一致：`backend/internal/app/task_creation.go:105,175-190`、`backend/internal/platform/runtime_policy.go:290-303`、`backend/internal/platform/host.go:47`。

**目标合同**

- `internal/config`：typed loader、统一 bool/duration 解析、启动期校验、派生 `EffectiveCapability{Enabled,Reason}`；bootstrap 之外禁止新增 raw env 读取；
- `internal/policysettings`：按 key 注册类型、默认值、严格解码、validate hook；domain 保留自己的类型和业务校验；
- 写路径统一 `revision/expectedRevision` + CAS；保存和 audit 同事务；冲突返回 409 和当前 revision；
- 扩展 `platform.FeatureAvailability` 为 descriptor：区分 `visibility` 与 `capability`；capability flag 必须有后端 guard；
- `PolicySnapshot{Revision, Runtime, Features, ReadAt}` 在请求/任务领取边界加载一次；强路径 fresh，UI 路径显式 cached。

**边界**

- model access policy 属于并行 identity/authz 轨道的 `AUTHZ-01` 扩展；本文只记录 30 秒缓存与 Agent fresh reader 的分叉，不另造第二套访问策略。
- 不抽通用 entitlement/quota engine；积分、通知、账单各自有账本和幂等语义。

**硬门禁**

- Agent token 长度/启用状态在所有入口一致；
- 策略并发写入不丢更新，业务写入与审计同事务；
- capability flag 不能只在前端执行；
- 同一任务准入不混用多个 policy revision。

### F6. Agent 运行时能力合同

**不变量**

- 声明式 Profile 是运行时能力的唯一来源；
- 默认权限模式、合法模式集合和只读约束由服务端策略决定；
- 工具“是否写、是否审批、是否落画布、回执族、只读可用性”由同一份元数据派生；
- run 的 waiting/running/terminal 状态转移有统一清理规则。

**现状证据**

- Profile 注释称唯一来源，但运行时仍冻结硬编码 `AgentDefinition`：`backend/internal/app/agent_capabilities_view.go:18,178-191`、`backend/internal/app/agent_definition_registry.go:44`、`backend/internal/app/cloud_agent_run_create.go:129`、`backend/internal/app/agent_profiles_wiring_test.go:25`；
- 后端返回 `defaultPermissionMode`，前端零消费，面板默认自选 `auto`，本地会话硬编码 `request_approval`：`backend/internal/app/agent_capabilities_view.go:289`、`web/src/sdk/agent/contract.ts:222`、`web/src/components/agent/agent-panel.tsx:272`、`web/src/services/agent/conversation-controller.ts:61`；
- 工具能力名单分散在 registry/catalog/approval/receipt/CLI：`backend/internal/app/agent_tool_registry.go:16`、`backend/internal/app/agent_tool_catalog.go:90`、`backend/internal/app/cloud_agent_tools.go:290`、`backend/internal/agentreceipt/receipt.go:27`；
- 已出现漂移：`canvas_preflight` 被标 `writeOnly` 但文档为只读；`canvas` 可写但 CLI 标 `read`；`canvas_build_board` 审批写但不在画布写名单。

**目标合同**

- `AgentRuntimeDescriptor` / `AgentCapabilitySpec`：启动时从 Profile 生成并校验，运行时只冻结消费；Definition 仅作旧路径回退；
- `AgentPermissionPolicy`：模式常量、合法集合、默认模式解析、Profile/业务类型/只读约束、前后端合同；
- 工具注册项增加结构化能力位：`effect`、`approval`、`commit`、`schema variants`、业务归属、条件可用性；由注册表派生 `writeOnly`、审批、回执、CLI kind、读缓存失效；
- `AgentRunStateTransition` helper：集中处理 waiting/running/terminal 字段清理；先补不变量测试，不单独抽大包。

**边界**

- 不并入通用 authz；Agent 权限模式留在 Agent 域。
- 不把工具执行、参数校验和回执正文搬进元数据层。
- 插件权限是另一条 F8，不与工具权限合并。

**硬门禁**

- UI 声明与后端实际授予一致；
- 未声明/未授权工具不能进入审批绕过路径；
- 新增/改名工具必须同步影响审批、回执、CLI、只读过滤；
- run 终态后不得残留可被误读的等待字段。

## 5. P1：拆包可并行，但应在对应包迁移前收口

### F7. 可观测性与 TaskLog

- `observability` 已定义 7 类事件，但生产只发 4 个 Agent 点，无 `/metrics`，`Snapshot/MetricLabels` 无读取面：`backend/internal/observability/contract.go:7-56`、`backend/internal/app/cloud_agent_runtime.go:360,536`。
- TaskLog 仍是自由文本，约 39 处 `_ = s.log(...)`，payload 常写 `err.Error()`：`backend/internal/model/models_task.go:96-106`、`backend/internal/app/service.go:412-421`、`backend/internal/app/task_worker.go:99,180,287,317`。
- 目标：统一事件/指标 schema，补 task submit/claim/terminal、queue、worker、LLM/provider、tool 发射点；TaskLog 改为结构化事件 API；写入失败计数与降级。
- 不新建事件总线；沿用现有 `observability` 和 logging 出口。

### F8. 插件权限宿主

- 后端 manifest 权限只是 `[]string`，无枚举/contribution 校验：`backend/internal/protocol/types.go:238`、`backend/internal/protocol/manifest.go:269`。
- 前端只检查重复和 `ai.text`，`pluginMayRenderEditorSlot` 无生产调用者，asset source/auto-upload/editor slot 不检查权限：`web/src/lib/plugins/plugin-registry.ts:25`、`web/src/services/plugin-host.ts:7`、`web/src/lib/plugins/plugin-permission-check.ts:42`。
- 目标：版本化权限目录、manifest 校验、contribution→权限映射、前端统一 `requirePermission`、fail-closed。
- v2 manifest 若暂不开放，应显式拒绝或完整投影，不能静默降级为 v1。
- 不把它与 Agent 工具权限合并。

### F9. 前端平台合同

按页面影响面拆成窄模块，不建“前端大一统框架”：

- feature/capability catalog：路由、导航、⌘K、admin 控件共用；`RequireFeature` 不自定义第二套 key：`web/src/components/auth/require-feature.tsx:10`、`web/src/router.tsx:145`、`web/src/components/layout/studio-navigation-items.ts:3`。
- task presentation：扩展 `generation-task-display.ts`，输出 phase/terminal/saving/materialization/attention/canCancel/canRetry/progress；任务中心、工作台、画布共用。
- Agent run lifecycle：`presentAgentRun()` 统一 `isActive/isTerminal/isCleaning/canUndo/contextCompaction`；修复 `cleanupPending` 只在部分消费者识别的问题。
- user-scope persistence/query：`userScopedStorage`/`userScopedForage` registry，显式区分 device/user；Query key 带 auth epoch，集中 `resetUserQueryCache()`。
- resource presentation resolver：统一签名 access、variant、cache、fallback、credentials；`MediaPreview` 仍是 primitive。
- `presentApiError()`：复用 F1 的 reason/retryable，不新造错误类型。

**边界**：这些都是 UX/客户端合同，不是后端安全边界；D2 SessionScope 和画布同步由既有计划负责，本文只补其未覆盖的存储/展示合同。

## 6. P2：低风险、可后置

| 项 | 处理 |
| --- | --- |
| 本机 runtime 三客户端 | 抽 `local-runtime/transport` 或 `image-client`，统一 session refresh、bounded response、data URL/base64、输入大小；depth/lineart/pose 的 payload 和结果字段保留。 |
| handler 分页/游标解析 | 复用已有 `parsePaginationQuery`，补 `QueryInt/PageQuery/CursorQuery` 薄 helper；offset 和 cursor 语义不强行统一。 |
| Go 字符串/集合 helper | 只收口语义明确且已漂移的 TrimSpace、省略号、去重顺序；不建大而全 utils 包。 |
| 随机 ID | 只在确有统一格式需求时抽 `RandomHexID(bytes,prefix)`；迁移和命令投影的低收益改动不做。 |
| storage 删除分派 | 并入媒体/存储既有计划，不在本文单独立项。 |

## 7. 与 task / identity / 其他既有计划的关系

| 既有轨道 | 关系 | 本文动作 |
| --- | --- | --- |
| identity + authz | 提供 Principal/OwnerScope/Capability/Grant、TargetAuthorizer；model access policy 是其 `AUTHZ-01` 扩展 | 不重复设计身份/授权；F5 只消费其边界 |
| task 控制面 | 拥有 task 身份、状态机、ExecutionLease、结果路由 | F3 提供更底层的 durablejob 原语；不建第二套 task 控制面 |
| universal event bus | 只统一传输/游标/订阅/scope/去重/心跳 | 不把业务事件、Agent wake、任务状态机塞进总线 |
| browser-first media delivery | 拥有字节落点、上传/签名/删除/本地优先 | F4 只补引用生命周期、角色、representation 和派生对象；不重做媒体交付 |
| D2 SessionScope / 画布同步 | 拥有前端锁、存储 scope 和同步运行时 | F9 只补其未覆盖的 user-scope 持久化/Query/展示合同 |
| tool receipt 提案 | 拥有“给模型看什么”和回执形态 | F6 的上游工具能力元数据负责“工具是什么/何时审批/是否落画布” |
| generation / billing 门面 | 已立项的单一真相与门面 | 不重复拆包；F1/F5 只提供错误/策略投影 |
| assets/access 拆分 | 已完成的投递能力拆分 | F4 在其外侧补引用/生命周期，不恢复根包 re-export |
| app 组合根 | 只做装配、端口注入和迁移期 bridge；最终目标是消失 | 所有新包只落顶层能力包或既有域包子包，禁止落 `internal/app/...` |

## 8. 施工顺序

### Phase 0：冻结边界与守卫

- 将本总纲和 7 份报告入文档组；
- 建立能力 owner 清单、消费者迁移清单和技术债表；
- 在 `internal/architecture` 增加“新增绕过”规则：raw env、raw job claim SQL、reason 字面量、resource ref 形状、feature flag 执行面、tool metadata 名单、plugin permission 检查、user-localStorage key；
- 只加规则和基线，不迁消费者。

### Phase 1：P0 合同 + 单消费者验收

施工改为严格串行，同一时刻只允许一个 session 活跃；详细顺序和唤醒模板见[施工分工编排](foundational-capability-construction-2026-12-06/README.md)。

1. S1 错误/reason/重试
2. S5 config/policy/feature snapshot
3. S3 durablejob + 纯 backoff
4. S2 correlation/audit/redact
5. S8 插件权限宿主
6. S9a 前端 capability/scope
7. S4 资源引用/生命周期
8. S6 Agent runtime descriptor/permission/tool metadata
9. S7 observability/TaskLog
10. S9b 前端展示
11. S10 薄工具/协议辅助

每个能力只接一个真实消费者，先证明契约可消费和负例可运行，不要求全量迁移。上一面完成后由主控审查 diff 和窄检查结果，再唤醒下一面；不允许并行起多个 worktree 抢同一基线。

### Phase 2：拆包 / 拆 app 可以开始

拆包前置条件不是“所有消费者迁完”，而是：

- P0 合同已成立；
- 至少一个真实消费者通过硬门禁；
- 架构守卫能阻止新绕过；
- 旧路径有删除阶段和退出条件。

拆包时只允许新包消费共享合同，不允许把旧的 env/claim/reason/resource/feature/tool 逻辑复制到新包，也不允许把新包放进 `internal/app/...`。`app` 只做装配和旧路径 bridge；能力实现必须在顶层包或既有域包内，且 bridge 必须有删除阶段。

### Phase 3：消费者迁移与 P1

- 按依赖顺序迁移 shortplay、payment、resource worker、drama、Agent tool、scheduled sync；
- 前端按 feature catalog → task/agent presentation → user-scope storage/query → resource/error presentation 推进；
- 插件权限宿主在外部插件开放前完成；
- observability/TaskLog 随真实消费者接入。

### Phase 4：汇总收敛

- 关闭软门禁债务；
- 删除旧路径、旧 alias、旧表双真相；
- 全量测试、构建、迁移回放、跨账号/幂等/租约负例；
- 下调 architecture baseline，不新增例外。

## 9. 验证与架构守卫

### 9.1 每个能力的最小证据

- 契约测试：类型/序列化/错误投影/reason 生成；
- 负例：未知目标、空 owner、损坏引用、过期 lease、重复通知、跨账号、未授权插件/工具；
- 并发/回放：双 claim、迟到 writer、重复 submit、重放终态；
- 真实消费者：至少一条 happy path 和一条失败路径；
- 文档：契约、消费者、退出条件和债务 ID 同步。

### 9.2 硬门禁

- 安全：密钥/Cookie/敏感 Header 不入日志、审计、公开错误、诊断包；
- 归属：owner/tenant 只来自可信 Principal/Grant，不从请求体或 binding 行反推；
- 数据完整性：引用中的资源不删除；过期 claim 不能写终态；支付 inbox 不双处理；
- 计费：可重试但结果不确定不得直接重复提交/扣费；
- 跨账号：任务、资源、插件、Agent 工具的目标授权 fail closed；
- 编译/架构：新包可编译，依赖方向合法，守卫不新增例外。

### 9.3 软门禁

- 尚未迁移的消费者测试可暂时红，但必须有债务 ID、归属、影响、退出阶段和退出条件；
- 不得删除断言、跳过负例、放宽 fail-closed 或用 happy path 替代；
- 软门禁不阻断单阶段开发，但阻断汇总交付。

### 9.4 当前登记在案的软门禁

| 债务 ID | 现象 | 根因 | 归属 | 退出条件 |
| --- | --- | --- | --- | --- |
| `CAPABILITY-APP-SHRINK-01` | app-shrink 曾是逐行硬棘轮，基础能力线在 app 内接线时大面积撞红（87 条行数/导出超冻结值 + 新增测试文件），把“快速接通”逼成“先大规模搬迁” | 把软目标当成了行数 KPI：真正的意图是阻止 app 永久性回潮，而不是禁止一切增量 | 基础能力线 S2 与 app 拆空轨道共同所有 | 已收敛为文件清单门禁：只硬拦新增生产 `.go` 文件；行数、导出声明、测试文件不参与判定。剩余工作是随 `R6d`/`R6e` 把 app 接线实现移入域包，并保持文件数只减不增。 |

该债务不改变硬门禁：跨账号、空 Principal、禁用账号、过期 lease、fail closed、脱敏不回退。允许在快速迭代期红，但不得通过放宽基线、删除断言或把新文件登记进 `app_shrink_baseline.json` 来“修绿”。

## 10. 风险与反模式

| 反模式 | 后果 |
| --- | --- |
| 先拆包，后补共享合同 | 每个新包复制一套 reason、claim、resource ref、config、tool metadata；后续回收成本成倍增加。 |
| 建一个大一统 `common`/`platform` | 业务 payload、状态机和基础设施耦合，最终没人敢改。 |
| 只抽函数，不抽执行面 | 错误分类、授权、审计、feature guard 仍由调用方自行判断，重复继续。 |
| 把业务语义塞进公共层 | drama 分池、ecommerce 批次、provider 错误分类被硬合并，破坏域边界。 |
| 用 UX gate 冒充安全边界 | 前端隐藏不等于后端拒绝，resource/plugin/agent 仍可被直接调用绕过。 |
| 用 codegraph 单源下结论 | 漏 receiver/接口边；所有候选必须回到源码、调用点和测试。 |
| 只跑 happy path | 过期 lease、重复通知、损坏引用、跨账号等硬门禁未被覆盖。 |
| 迁移无删除条件 | 旧路径永久双真相，拆包后无法收敛。 |

## 11. 待裁决

1. `durablejob` 归属 `platform` 还是独立的 `internal/durablejob`；建议独立窄包，task 作为消费者。
2. `assets` 生命周期能力是根包扩展还是 `assets/lifecycle` 子包；按消费者集合和依赖闭包决定，不先拆公共面。
3. 配置/策略包命名：`internal/config` + `internal/policysettings`，还是并入现有 `platform`；建议部署配置与 DB 策略设置分开。
4. Agent 运行时能力是扩展 `agentprofiles` 还是新 `agentruntime`；建议先扩展现有包，避免第三套定义。
5. 前端模块边界：`web/src/lib` 的纯展示/状态合同与 `web/src/services` 的副作用必须分开；user-scope storage/query 归 services，presentation 归 lib。
6. 插件权限是否在后端只做 manifest 校验、前端做宿主执行；建议两端共享权限目录，但真实写入仍由后端域授权。
7. 是否将本总纲加入 `docs/index.md`。该文件当前有其他会话未提交修改，本文未直接改动；合并时再补一行索引更安全。

## 12. 文档组

本主题由三份文档组成，目录都在 `docs/design/` 下；三份都是设计/施工文档，不进入文档站构建，不受 `docs/content/docs/**` 的发布约束。

### 12.1 目录

| 目录 / 文件 | 性质 | 内容 |
| --- | --- | --- |
| `docs/design/foundational-capability-prerequisites.md` | 总纲（本文） | 为什么先于拆包、能力判定标准、能力地图、P0/P1/P2 排序、与 task/identity 及既有计划的边界 |
| `docs/design/foundational-capability-recon-2026-12-06/` | 侦察报告组（7 份 + 索引） | 逐能力域的源码证据、候选、反例、置信度；基线 `827416222` |
| `docs/design/foundational-capability-construction-2026-12-06/` | 施工合同组（11 份 + 编排 + 断点） | 每面目标/非目标、依赖冻结点、原子切片、消费者迁移与删除条件、门禁、交接 |

相邻但不属于本组的 task/identity 轨道文档：`docs/design/task-control-plane-construction.md`（施工合同）、`docs/design/task-control-plane-handoff-2026-12-06.md`（该轨道断点）、`docs/design/app-composition-root-cutover-plan.md`（app 拆空规划）。

### 12.2 施工合同组（按面）

- [施工分工编排](foundational-capability-construction-2026-12-06/README.md)：面清单、串行顺序、唤醒模板、协作规则
- [断点报告](foundational-capability-construction-2026-12-06/BREAKPOINT-2026-12-06.md)：S1/S5/S3/S2 的交付清单、真实验证结果、app-shrink 硬阻塞、技术债、PR 方案
- [01 API 错误 / reason / 重试（S1）](foundational-capability-construction-2026-12-06/01-api-error-retry.md)
- [02 关联、审计与脱敏（S2）](foundational-capability-construction-2026-12-06/02-correlation-audit-redaction.md)
- [03 持久作业原语（S3）](foundational-capability-construction-2026-12-06/03-durablejob.md)
- [04 资源引用 / 生命周期（S4）](foundational-capability-construction-2026-12-06/04-resource-lifecycle.md)
- [05 配置、策略与 feature（S5）](foundational-capability-construction-2026-12-06/05-config-policy.md)
- [06 Agent 运行时能力（S6）](foundational-capability-construction-2026-12-06/06-agent-runtime.md)
- [07 可观测性与 TaskLog（S7）](foundational-capability-construction-2026-12-06/07-observability-tasklog.md)
- [08 插件权限宿主（S8）](foundational-capability-construction-2026-12-06/08-plugin-permission.md)
- [09 Web 能力与 scope（S9a）](foundational-capability-construction-2026-12-06/09-web-capability-scope.md)
- [10 Web 展示与生命周期（S9b）](foundational-capability-construction-2026-12-06/10-web-presentation.md)
- [11 薄工具 / 协议辅助（S10）](foundational-capability-construction-2026-12-06/11-backend-shared-utilities.md)

### 12.3 侦察报告组

- [文档组索引与阅读顺序](foundational-capability-recon-2026-12-06/README.md)
- [01 配置与策略](foundational-capability-recon-2026-12-06/01-config-and-policy.md)
- [02 资源生命周期](foundational-capability-recon-2026-12-06/02-resource-lifecycle.md)
- [03 持久执行](foundational-capability-recon-2026-12-06/03-execution-runtime.md)
- [04 运维合同](foundational-capability-recon-2026-12-06/04-ops-contracts.md)
- [05 前端平台](foundational-capability-recon-2026-12-06/05-frontend-platform.md)
- [06 Agent 与插件](foundational-capability-recon-2026-12-06/06-agent-plugin.md)
- [07 codegraph 交叉扫描](foundational-capability-recon-2026-12-06/07-codegraph-crosscut.md)

### 12.4 阅读顺序

1. 本文 §0–§2：判断哪些候选值得成为基础能力，避免“什么都抽成包”。
2. 侦察组对应报告：核对源码证据、反例和置信度；行号以 `827416222` 为准，施工前按符号复核。
3. 施工组对应面的文档：按原子切片开工，不跨面扩范围。
4. 断点报告：提交前看交付事实、硬阻塞和债务，不要只看施工文档里的“已完成”。

### 12.5 维护规则

- 新增能力先改本文 §3 能力地图和 §2 判定标准，再写施工文档；不允许跳过总纲直接在施工文档里新增 P0 项。
- 每个面落地后回写三处：施工组 README 的进度看板、断点报告的交付与验证表、本文 §0.1 的执行状态。
- 债务必须带 ID、归属面和退出阶段；软门禁可以红，但不能没有 ID。
- 事实数字（调用点数、文件数、测试结果）必须写清测量命令或证据来源；不写无法复现的估算。

