# PR3 配置与策略基础能力缺口侦察

> **现状校正（2026-12-11）**：本文是 2026-12-06 的只读侦察快照，基线 `827416222`。侦察的配置/策略缺口现已落地为 `backend/internal/config`、`backend/internal/policysettings`（含 `responseinterception`、`secret`、`websearch`）与 `backend/internal/platform`；文中 `app/*.go` 证据路径已随 `internal/app` 删除（step 18，`9aada8da2`）。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

- 日期：2026-12-06
- 工作树：`F:\Trae projects\open-ai-canvas-pr3`
- 分支：`codex/pr3-takeover`
- HEAD：`827416222ce323d81f3d33a60f33cc6d049719c3`
- 范围：部署配置、DB 策略设置、feature gate、模型/渠道可见性、额度/配额/entitlement、运行时策略
- 性质：只读侦察；本文件之外未修改任何文件

## 结论

核心判断：

- **缺 typed deployment config loader**：后端生产代码有 76 处 `os.Getenv`，散在 19 个包/目录；布尔值至少有三套语义。
- **缺 typed policy settings store**：`system_settings` 的 JSON 读取、默认值、校验和写入版本控制由各域重复实现。
- **不缺通用 policy evaluator**：`RuntimePolicy` 已有类型和大量校验，`task/quota.go` 已是纯函数；缺的是请求级快照、revision 和一致的写合同。
- **model access policy 仍按 `AUTHZ-01` 扩展**：概念已覆盖；新证据是 30 秒分组缓存与 Agent fresh reader 的语义分叉。
- **feature gate 基础包已存在**：`platform.FeatureAvailability` 不是新建对象；缺的是“UI 可见性 vs 后端强制”的 descriptor 和执行面。
- **未发现独立 entitlement 边界**：额度、积分、通知、计费各自有账本和幂等语义，不建议抽统一 entitlement engine。

## 方法与证据边界

- 只读侦察：未修改、删除、格式化任何既有文件，未执行 `git add` / `commit` / `push`，未在仓库内生成临时文件。
- 工作树存在他人未提交修改和未跟踪文件；本次只新增本报告，未触碰这些内容。
- 使用 PowerShell 7、`rg`、源码阅读和 `go list` 复核包边界；未使用 WSL/bash。`go list` 仅确认 `platform/app/auth/outbound/providercatalog/generation/task/handler` 包可解析，不构成构建或测试。
- codegraph 未作为结论证据；所有候选均由源码行号和 `rg` 调用点复核。
- 行号对应当前 HEAD 和当前工作树；若文件被他人继续修改，行号可能漂移。
- 长文文档按标题、关键词和关键段落读取，未逐行通读全部设计文档。
- 未运行测试、构建、lint 或全量检查；本报告是静态侦察结论，不是运行验收。
- 已排除但不重复的方向：auth 重写；identity/authz + task 控制面/TargetAuthorizer/ResultSink；OwnerScopes 重建；`Task.ProjectID` 多义；裸 `http.Client` SSRF；legacy skill runtime；根任务旧路径；SSE/事件总线重复；assets access 拆分；媒体本地优先；generation/billing 门面；前端面板死配置/旧画布聊天链；D2 SessionScope/画布同步；app 组合根。

## 配置散落地图

- `auth`：`auth/oidc.go:27-41` 的 OIDC env；`auth/registration.go:16,177-187` 的 registration JSON + env 回退；`auth/email.go:287-299` 的邮件设置。
- `app`：`app/credit_policy.go:15,53-70`、`app/payment_settings.go:32,139-150`、`app/ecommerce_agent_provider.go:37-71` 的 `AI_MODE/TEXT_*/IMAGE_*`、`app/ecommerce_agent.go:235,299` 的动态 `ECOMMERCE_*_CHANNEL_ID`。
- `platform`：`platform/feature_availability.go:15,201-215`、`platform/runtime_policy.go:15,406-424`、`platform/agent_scheduler_policy.go:1-13`。
- `outbound/generation/providercatalog`：`outbound/outbound.go:489-497`、`generation/protocol_runtime.go:25-31`、`providercatalog/source.go:70` 都是 env-only 能力开关。

## 候选

| # | 缺口/现象 | 源码证据 | 受影响消费者 | 为什么是基础能力而非业务规则 | 风险 | 置信度 | 与现有计划关系 | 建议的最小基础能力 |
|---|---|---|---|---|---|---|---|---|
| 1 | 部署配置没有 typed loader/effective capability；Agent token 同时存在“空”“非空”“≥32 字符”三种判定 | `backend/cmd/server/main.go:89-90` 只检查空；`backend/internal/handler/internal_agent.go:28-30` 要求 `len >= 32` 才挂载；`backend/internal/app/agent_scheduler_policy.go:110-112` 只按非空报 `Configured`；`backend/internal/app/agent_scheduler_policy_test.go:18-20` 把 10 字符 `test-token` 当作已配置 | 启动流程、`/internal-agent` 路由、Agent 可用性面板、Agent 队列 | 这是部署配置的解析、校验和“有效能力”投影，不是某个业务规则；同一配置必须有一个权威判定 | 1–31 字符或空白 token 会导致路由不挂载，但状态仍显示“已配置”，运行停在 queued；布尔值还存在 `ParseBool` 拒绝 `yes`、registration/outbound 接受 `yes`、provider catalog 只接受 `1` 的分歧 | 高 | 新发现；`task-control-plane` 默认 token 已存在，未覆盖该判定分叉 | `config.Load()` 返回 typed config；统一 bool/duration parser；token 最小长度和 Worker 身份一致性在启动时校验；派生 `AgentCapability{Enabled,Reason}`，main、handler、availability 共用 |
| 2 | 策略设置读路径无 typed registry；各域直接 `SystemSetting` + `json.Unmarshal` + 自己的默认值和校验 | `backend/internal/platform/feature_availability.go:201-215`；`backend/internal/platform/runtime_policy.go:406-424`；`backend/internal/app/credit_policy.go:53-70`；`backend/internal/auth/registration.go:177-187`；`backend/internal/repository/repository_channels_settings.go:129-150` | `platform` 功能/运行时策略，`auth` 注册/邮件，`app` 积分/支付/电商，admin handlers | 共用 `system_settings` 的 key、JSON 编解码、默认合并、校验和审计基础设施；具体字段和业务语义仍留在各域 | 读取未启用 `DisallowUnknownFields`，拼错字段会被静默忽略；缺字段默认不一致（feature/runtime 从默认值合并，credit 从零值开始）；配置清单不可枚举，损坏只在使用时暴露 | 高 | 新发现；`task-control-plane` 只提关键功能开关复核，未提设置存储合同 | `internal/policysettings` registry：按 key 注册类型、默认值、严格解码和 validate hook；domain 保留自己的类型和规则 |
| 3 | 策略写路径没有统一 revision/CAS/audit 事务；核心策略是 last-write-wins | `backend/internal/platform/feature_availability.go:107-115` 保存后才写审计；`backend/internal/platform/runtime_policy.go:365-377` 同样；`backend/internal/app/credit_policy.go:95-105` 同样；正例 `backend/internal/repository/agent_admission.go:25-56` 用 revision CAS + audit + wake 同事务 | 所有 admin 策略写入者、策略读取者、审计查询 | 这是配置写入的通用并发和审计合同，不是某个策略的业务内容 | 两个管理员同时保存会丢失更新；配置已保存但审计失败时 API 返回错误；没有 409 让前端刷新；审计/config 可能不一致 | 高 | 新发现；与 #2 同一基础层的写路径，现有 task-control 计划未覆盖 | 统一 `revision/expectedRevision` + CAS；保存和 audit 同事务；冲突返回 409 和当前 revision |
| 4 | 模型访问策略仍 app-private 且双实现；30 秒分组缓存与 Agent fresh reader 语义分叉 | `backend/internal/app/user_groups.go:24` 30s TTL；`:152` 进程内快照；`:246-257` 按用户构造 access；`backend/internal/app/cloud_agent_selection_access.go:10-37` 直接读当前事务；`backend/internal/app/task_creation.go:267-289,455` 走缓存 access；`backend/internal/app/model_catalog.go:153` 和 `model_router.go:236` 各自消费 | 模型目录、报价、任务准入、Agent 模型选择、财务价格 | 这是跨目录/报价/准入共享的“模型可见性”决策和新鲜度合同，不是账号归属授权，也不是定价业务 | 普通路径撤权后最多 30 秒仍可见/可用，跨实例只靠 TTL；Agent 选择路径与普通准入可能看到不同分组状态；分组 override JSON 损坏时目录路径失败关闭，Agent 选择路径不校验 override | 高（重复/缓存分叉）；影响中高 | 扩展 `AUTHZ-01`：`task-control-plane-construction.md:571` 已覆盖“抽共享 model access policy”，新增证据是缓存模式和双 resolver 分叉 | `internal/access/modelaccess` 单一 resolver，显式 `cached / transaction-fresh` 模式；所有消费者返回同一 allow/deny + reason；定价、配额、归属授权继续留在各自域 |
| 5 | `FeatureAvailability` 混合 UI 可见性与后端强制；`inspirationSourcesVisible` 只在前端执行 | `backend/internal/platform/feature_availability.go:34-49` 同一结构混放 welcome/taskCenter/inspiration 与 credits/customChannels/ecommerce；`backend/internal/handler/inspiration_feed.go:13-24` 公开 feed 无 feature 检查；`backend/internal/inspirations/feed.go:11-22` 返回 `sourceId/sourceUrl`；`web/src/pages/inspirations/index.tsx:70-145` 只在前端隐藏 | 前端导航和路由守卫、公开灵感 feed、插件中心、provider catalog | feature 的声明、默认值、执行点和可见性范围是基础合同；具体功能行为仍属于各域 | 管理员关闭 `inspirationSourcesVisible` 后，公开 API 仍返回来源 ID/URL；其他 flag 也可能只在 UI 隐藏；`ENABLE_PROVIDER_PLUGINS`、`CANVAS_PROVIDER_CATALOG_DISABLED` 等 env-only 能力不在 feature 清单中 | 高（灵感源泄漏）；中（整体语义） | 扩展：基础包已存在，不新建第二套 feature gate；`partial-consolidation` 只覆盖前端死配置，不覆盖服务端执行面 | `FeatureDescriptor{Key,Kind: visibility/capability,Default,Enforcement}`；能力型 flag 必须有后端 guard，可见性型 flag 在服务端裁剪或拒绝；加测试保证“每个能力 flag 都有执行点”，env-only 能力进入有效能力清单 |
| 6 | 没有请求级/任务级 policy snapshot；同一 admission 多次读 `RuntimePolicy`/`FeatureEnabled`，缓存和文档语义不一致 | `backend/internal/app/task_creation.go:105,175-190` 创建一次任务内多次读 policy；`backend/internal/task/creation.go:159-170` 先取 `ActiveTaskLimit` 再取 `RequireStorageCapacity`；`backend/internal/platform/runtime_policy.go:290-303` 整份 policy 走缓存；`backend/internal/platform/host.go:47` 2 秒 TTL；`docs/content/docs/backend/task-runtime-stability.mdx:98` 写“强校验路径仍直接读 DB” | 任务准入、存储配额、worker 超时、feature gate、Cloud Agent | 这是策略读取的一致性、revision 和新鲜度合同，不是策略值本身 | 同一 admission 可能混用不同 revision；2 秒缓存与文档“强校验直读 DB”不一致；排障日志没有 policy revision；管理员改策略时边界行为难解释 | 中高 | 扩展 `task-control-plane-construction.md:200-205` 的“Principal/Capability 快照”：它覆盖身份能力，不覆盖 RuntimePolicy/FeatureAvailability 的读取版本 | `PolicySnapshot{Revision, Runtime, Features, ReadAt}` 在请求/任务领取边界加载一次并显式传参；强路径用 fresh 模式，UI 路径可显式 cached；worker 领取时重新取 fresh snapshot |

## 反例

- **通用 entitlement/quota 引擎**：`backend/internal/task/quota.go:17-76` 已是纯校验函数，`backend/internal/app/storage_quota.go:17-34` 只是薄适配；积分、通知、账单分别有不同账本和幂等键。抽统一 entitlement engine 会把不同生命周期硬合并，收益不足。
- **替换 `FeatureAvailability` 为新 feature gate 包**：它已有 typed 结构、持久化、管理员校验、审计和默认值（`backend/internal/platform/feature_availability.go:34-117`）。应扩展 descriptor/执行面，不应另起一套。
- **把 `CreditPolicy` 与 `UserGroup` 倍率统一成 policy engine**：两者确实是两个来源，但已在 `backend/internal/app/finance.go:728-746` 的 `groupTierPricesWithPolicy` 中显式组合；这是有意的价格计算，不是重复策略引擎。

## 读过的文档

- `docs/design/task-control-plane-construction.md`
- `docs/design/partial-consolidation-bypass-audit.md`
- `docs/design/universal-event-bus-module-proposal.md`
- `docs/design/browser-first-media-delivery-design.md`
- `docs/design/assets-access-facade-and-migration.md`：该工作树不存在；已检索 `docs/design`，改读最接近的 `docs/design/resource-delivery-architecture.md` 的标题和资源分发边界。
- `docs/design/pr189-d2-independent-review.md`
- `docs/design/user-diagnostic-bundle.mdx`（实际路径在 `docs/design/`，不是 `docs/content/`）
- `docs/design/task-module-independence-assessment.md`
- 额外核对：`docs/content/docs/backend/task-runtime-stability.mdx`、`http-api.mdx`、`production-deployment.mdx`、`backend-database.mdx`、`code-map.mdx`

## 验证状态

- `go list ./internal/platform ./internal/app ./internal/auth ./internal/outbound ./internal/providercatalog ./internal/generation ./internal/task ./internal/handler`：成功。
- 未运行测试、构建、lint、类型检查或全量检查。
- 未执行 `git add` / `commit` / `push`。
