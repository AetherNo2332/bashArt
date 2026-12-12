# 可先成包的能力候选（2026-12-07 对齐版）

> **现状校正（2026-12-11）**：本文件是 2026-12-07 的候选清单，候选已全部落地——`internal/app` 于 step 18 删除，能力/业务域拆分按 `package_roles.go` 登记（capability 43 包 / business_domain 11 包 / agent 5 包）。
> 文中「task 控制面 = `internal/task` + `task/runtime` + `task/canvasbinding`」现为 `internal/task/{application,runtime,canvasbinding}`；`cloudagent` 现为 `internal/agent/**` 第三根（根 `doc.go`+`ports.go`，45 个直接子包）。
> 正文的 `app/appearance*.go`、`app/logical_model*.go` 等逐文件坐标是 2026-12-07 的取证位置，`internal/app` 已删除，对应实现现为 `internal/appearance`、`internal/logicalmodel`。
> 「先抽包、消费者后迁」的交付边界仍按 `AGENTS.md` §10.10/§10.11 执行。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 性质：候选清单，不是新方案。上游已有方案：[基础能力前置总纲](foundational-capability-prerequisites.md)、[施工分工编排](foundational-capability-construction-2026-12-06/README.md)、[app 拆解波次](app-dismantling-waves-2026-12-07.md)、[组合根切换计划](app-composition-root-cutover-plan.md)、[generation 能力合并分析](generation-capability-consolidation-analysis.md)。
> 交付边界：按 AGENTS.md §10.10，建包批次只做侦查、建包、门面收窄、DTO/协议，消费者行为迁移留给后续专项批次；按 §10.11，本片搬迁或改契约触及的测试同批迁移/改写（可单独派测试子 agent），不留给后续维护者。
> 本文只回答一件事：**在既有方案之外，还有哪些簇可以现在就成包**。已覆盖的项只列出处，不重复设计。

## 1. 已被方案覆盖，不要重复立项

| 能力 | 既有落点 | 出处 |
| --- | --- | --- |
| generation 能力配置 + ark | `internal/generation/capability_*.go`、`internal/ark` | [generation 能力合并分析](generation-capability-consolidation-analysis.md)、组合根计划 B1 |
| task 控制面 | `internal/task`、`task/runtime`、`task/canvasbinding` | task 控制面施工文档、组合根计划 B2 |
| canvas 读写门面 | `internal/canvas` 的 `Read/Mutate/Subscribe` | 组合根计划 B3 |
| billing / media / drama / ecommerce / workflow | `billing`、`drama`、`dramaruntime`、`ecommerce`、media 进 `assets` 子包、workflow 并入 `tools` | 组合根计划 B4 |
| cloud agent 编排 | `cloudagent`（或 `agentorchestration`） | 组合根计划 B5 |
| 错误/reason/重试、配置策略、durablejob、关联审计脱敏 | `apierr`、`retrypolicy`、`config`、`policysettings`、`durablejob`、`correlation`、`audit`、`redact` | 基础能力总纲 F1/F2/F3/F5，已落地 |
| 资源引用/生命周期、Agent 运行时、可观测性、插件权限、前端平台 | `assets` 扩展、`agentprofiles` 扩展、`observability` 扩展、`protocol` + 前端、`web/src/lib` | 基础能力总纲 F4/F6/F7/F8/F9 |
| identity + authz | `identity`、`authz`、`auth` | 并发轨道，已落地 |

**结论**：上述项已有 owner、契约和排期，不需要新文档，也不要另派侦察。

## 2. 方案未点名、但可先成包的簇

按“依赖轻、自包含、不会与在途波次撞车”排序。每项只做包 + DTO/协议 + app 门面，不迁消费者。

### P1 appearance（外观与皮肤）

- 现状：`app/appearance*.go` 6 个生产文件，仅依赖 `model`、`assets`，无 `repository`/`task`/`generation` 依赖。
- 包：`internal/appearance`
- 先落：`Skin`、`SkinModeTokens`、`SkinComponentTokens`、`SkinID`/颜色校验、公开 DTO。
- 门面：`app` 内保留零逻辑类型别名与校验入口透传。
- 风险：低。纯规则 + 校验，不碰存储与权限。
- 注意：前端消费在 `web/src/lib`/`site-appearance-and-skins.mdx`，本 PR 不迁。

### P1 system（系统指标与代理协议）

- 现状：`app/system_metrics_*.go` 5 个按平台分文件，零内部依赖；`system_proxy_protocol.go` 依赖 `model`、`protocol`。
- 包：`internal/systeminfo`（避免与标准库 `system` 语义混淆）
- 先落：`DiskUsage`、`PerformanceSnapshot` DTO；平台实现留在包内按 build tag 分文件。
- 门面：`app` 保留 `SystemPerformance*` 类型别名与调用透传。
- 风险：低。无业务规则，无持久化。
- 注意：`system_proxy_protocol.go` 与 `protocol` 有耦合，先只迁指标部分，代理协议留待 provider 波次。

### P2 logicalmodel（逻辑模型目录与报价）

- 现状：`app/logical_model*.go` 6 个生产文件，依赖 `model`、`protocol`、`repository`。
- 包：`internal/logicalmodel`
- 先落：`LogicalModel`、`LogicalModelSource`、`Quote`、`Billing` DTO 与纯换算函数。
- 门面：`app` 保留别名；`repository` 访问通过 `Store` 端口注入，不在包里直连。
- 风险：中。报价与计费相邻，必须保持 fail-closed；本 PR 只搬纯规则，不接计费执行。
- 注意：与 billing 波次（B4）有交集，先做包与 DTO，计费接线留给 B4。

### P2 video（视频计费与转码）

- 现状：`app/video_*.go` 4 个文件，依赖 `model`，其中 `video_transcode.go` 有 `os/exec`。
- 包：拆两个，`internal/billing/video`（token/reference 计费纯函数，经 `internal/billing` 单一入口再导出）与 `internal/transcode`（ffmpeg 调用与探测）。
- 先落：`TokenEstimate`、`ReferenceUsage`、`Dimensions`、`ProbeResult` DTO；转码执行器留接口。
- 门面：`app` 保留别名与调用透传。
- 风险：中。计费属硬门禁，纯函数迁移必须保持数值与舍入完全一致；转码涉及外部进程，先只定接口。
- 注意：不要与 `assets` 的播放副本投递合并，那是媒体交付计划的边界。
- 落点裁决（2026-12-07）：视频计费不建顶层包。按 [billing 门面分析](billing-module-facade-analysis.md)，`internal/billing` 是单一入口，视频计费作为 `billing/video` 子域，app 只 import `internal/billing`。

### P3 workflow（RunningHub 工作流协议）

- 现状：`app/workflow_*.go` 5 个文件，依赖 `model`、`protocol`、`generation`。
- 包：按组合根计划 B4 应并入 `internal/tools`，**不新建顶层包**。
- 先落：字段定义解析、参数取值换算、输出轮询 DTO。
- 风险：中。协议适配与 provider 波次相邻，建议等 W4 provider 波次一起做，避免重复搬。

### P3 analytics（统计与报表）

- 现状：`app/analytics_*.go` 5 个文件，依赖 `model`、`repository`、`assets`、`task`、`protocol`，是全簇里耦合最重的。
- 包：`internal/analytics`
- 先落：只迁 DTO 与聚合纯函数；查询通过 `Store` 端口注入。
- 风险：高。跨 task/asset/finance 三域，建议放到 W4 之后，且只做只读聚合。

## 3. 不建议现在动的

| 簇 | 原因 |
| --- | --- |
| `cloud_*`（261 文件） | 已在 B5 单独排期，且依赖 agent/task/canvas 全部收口 |
| `ecommerce_*`（52 文件） | 用户已明确留作 PR 后 ecommerce 专项 |
| `drama_*`（30 文件） | B4 已排期，且与 task target 迁移耦合 |
| `admin_*` / `channel_*` | W3 已合入 `internal/channeladmin`，剩余是门面与 admin 编排，等 W4 |
| `provider_*`（35 文件） | W4 波次，依赖 generation/ark 先收口 |
| `resource_*` | 属 F4 资源生命周期，已在基础能力总纲 |
| `text_*` | 与 generation 文本路径强耦合，随 W1 一起看 |

## 4. 建议派发顺序

1. **appearance + systeminfo**：可并行，两个独立 worktree，写域无交集，风险最低。
2. **billing/video + transcode**：可并行，但都在 `app/video_*`，必须同一 owner 串行拆成两片。
3. **logicalmodel**：等 W1 的 generation 能力收口后再做，避免 `protocol` 依赖撞车。
4. **workflow**：并入 W4 provider 波次，不单独派。
5. **analytics**：最后，且只做只读聚合 DTO。

## 5. 每片的固定交付物

- 新包目录 + `doc.go`（说明 owner 与不做的事）。
- DTO/协议文件，字段与现有 JSON 完全一致，round-trip 不丢字段。
- `app` 内零逻辑别名或透传门面，不保留第二份规则。
- `package_roles.go` 登记（由调度方合并时统一改）。
- 迁移债务清单：调用点、归属模块、退出条件。
- 本片搬迁或改契约触及的测试同批迁移/改写并跑通专项（可单独派测试子 agent）；确实无法覆盖的项写明“未跑”并登记债务，不声称通过。
