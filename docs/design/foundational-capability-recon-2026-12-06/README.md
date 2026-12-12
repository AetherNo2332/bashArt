# 基础能力缺口侦察文档组（2026-12-06）

> **现状校正（2026-12-11）**：本组是 2026-12-06 的只读侦察快照。文中「`internal/app` 只做组合根、最终目标是消失」已达成：该目录于 step 18（`9aada8da2`）删除。侦察列出的缺口大多已有对应包（`apierr`、`correlation`、`redact`、`durablejob`、`assets`、`config`、`policysettings`、`observability`、`eventbus`、`eventsync` 等），结论按当前代码复核。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)；验证口径见 [验证手册](../verification-playbook-2026-12-11.md)。

> 总纲：[基础能力前置总纲](../foundational-capability-prerequisites.md)
> 基线：`pr3` / `codex/pr3-takeover` / `827416222`
> 性质：只读侦察报告组，不是生产代码改动，也不是施工合同本身。

## 这组文档回答什么

项目里已经出现大量“同一判断、同一协议、同一生命周期在各业务包里重复实现”的现象。问题不是某几个函数写得重复，而是缺少可复用的中间层能力，导致：

- 身份/归属判断散落在各业务入口；
- 错误、reason、可重试性和关联 ID 各自维护；
- 后台 job 各自写 claim/lease/attempt/terminal；
- 资源引用、删除、变体、角色和 representation 各自解释；
- 配置、策略、feature gate 各自读 env/JSON；
- Agent 配置、工具能力、权限模式和插件权限各自维护名单；
- 前端任务状态、Agent 生命周期、存储 scope 和资源展示各自推断。

这些能力如果不在拆包/拆 app 前收口，就会随着包边界扩散成多套“事实标准”，后续每拆一个包都要先拆一套重复实现。

## 阅读顺序

1. 先读总纲：[基础能力前置总纲](../foundational-capability-prerequisites.md)。
2. 再按能力域读本组报告，核对证据与反例。
3. 施工时只从总纲的 P0/P1 批次进入，不从单份报告的候选序号直接开工。

## 施工落点

- `internal/app` 只做组合根、端口注入和迁移期 bridge，最终目标是消失。
- 新基础能力放 `backend/internal/<capability>`；域内能力扩展放既有域包子包；不放 `internal/app/...`。
- 消费者适配器放 `internal/taskadapters/<consumer>` 或对应业务域，不放进 app。
- 前端纯规则放 `web/src/lib`，副作用/服务放 `web/src/services`，页面私有逻辑留在页面目录。

## 报告索引

| # | 报告 | 覆盖范围 | 核心结论 |
| --- | --- | --- | --- |
| 01 | [配置与策略](01-config-and-policy.md) | 部署配置、system settings、feature gate、模型可见性、runtime policy | 缺 typed config 与 typed policy settings store；不缺通用 entitlement engine。 |
| 02 | [资源生命周期](02-resource-lifecycle.md) | 资源引用、删除、媒体变体、角色词表、representation、分片上传 | 缺资源引用登记/删除仲裁和 representation 合同；派生对象与配额未闭环。 |
| 03 | [持久执行](03-execution-runtime.md) | 非 task 后台 job、lease、attempt、inbox、定时同步 | 缺数据库 claim/lease/terminal CAS 窄原语；不应再建第二套 task 控制面。 |
| 04 | [运维合同](04-ops-contracts.md) | 错误、重试、关联 ID、日志、审计、脱敏、可观测性、TaskLog | 已有零件，缺共同合同和执行面；优先级是错误/重试/关联 ID。 |
| 05 | [前端平台](05-frontend-platform.md) | feature gate、任务/Agent 生命周期、user scope、资源展示、错误展示 | 缺共享展示与客户端 scope 合同；UX gate 不能当安全边界。 |
| 06 | [Agent 与插件](06-agent-plugin.md) | Agent Profile/Definition、权限模式、工具能力、插件权限、manifest | 缺 Agent 运行时能力快照、权限策略、工具能力元数据和插件权限宿主。 |
| 07 | [codegraph 交叉扫描](07-codegraph-crosscut.md) | 跨域重复函数、reason、退避、helper、分页、存储分派 | reason 契约、本机 runtime 三客户端、退避公式最值得先收口；工具重复要分层判断。 |

## 共同证据边界

- 全部为 2026-12-06 静态侦察；没有运行全量测试、构建、数据库迁移、浏览器验收或多实例竞态实验。
- 行号对应当前 `pr3` 工作树；后续其他会话的修改可能让行号漂移，施工前必须按路径和符号复核。
- codegraph 只作为候选召回，最终结论均回到 `rg`、源码、调用点和 `go list` 复核。
- 所有报告都排除了 task 控制面与 identity/authz 内部设计；这两条由并发会话负责。
- 报告中的“风险”是代码路径和结构风险，不冒充已经在线上发生的故障。

