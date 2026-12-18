> **STATUS: SUPERSEDED（2026-12-12，同日）**
> 本文方案「creationplatform 保留为面向外部程序的消费包门面」**已被用户裁决否决**，不再执行。
> 取代原因：不做外部暴露；creationplatform 整体拆除，消费方直接消费 `task` / `generation` / `billing`。
> 现行方案见：`creationplatform-decommission-decision-2026-12-12.md`。
> 本文保留仅作历史快照与证据索引（其中的规模普查、文件行数、逐文件归属分析仍可引用；D1–D6 结论作废）。

# creationplatform 定位裁决与外部门面薄层边界（2026-12-12）

> 性质：**裁决 + 施工单**。本轮只写本文件，未改任何生产代码、未改 `architecture-current-state`、未跑测试。
> 基线：HEAD `8ca8970c1`，工作区约 142 项未提交改动；本文所有 file:line 以当前工作区为准，不复用 12-11 文档坐标。
> 前置裁决（用户）：**creationplatform 不退役**，定位改为「面向外部程序的消费包门面」——承接带报价的生成式任务（外部程序 → 报价 → 提交 → 读状态/费用）；基础能力归 `task` / `generation` / `billing`。
> 关联文档：`creationplatform-capability-overlap-recon-2026-12-11.md`（重合事实）、`creationplatform-capability-debt-2026-12-11.md`（CPDT 台账）、`billing-module-facade-analysis.md`、`architecture-current-state-2026-12-11.md`（§9 废弃叙述）。
> 归档说明（2026-12-14）：`creationplatform-capability-debt-2026-12-11.md` 等 CP 专项侦察稿已在裁决定稿后清理归档，此处文件名仅作历史出处标记；相关结论的现行口径见 `creationplatform-decommission-decision-2026-12-12.md`。

## 0. 结论先行

| # | 结论 | 等级 |
| --- | --- | --- |
| D1 | creationplatform 现状是**三件事粘在一个包里**：对外生成合同门面、画布创意会话 `CreationRun`（web 有生产调用方）、workbench/电商跨域适配器。薄层化必须先拆这三件，否则任何收敛都会连带改到画布创意交互。 | 事实 |
| D2 | 薄层保留集 = **20 个生产文件 / 约 2326 行**（现状 41 文件 / 5184 行），减 51% 文件、55% 行；移出 2672 行到 canvas（17 文件）、208 行到 workbench（3 文件）、83 行到 generation/task。 | 事实+推断 |
| D3 | 「面向外部程序」今天在**鉴权层不成立**：`/api/platform/v1` 身份只来自登录会话，无机器凭证；`application` 白名单是硬编码四项且含 `test`。薄层要真正对外，必须新增凭证与注册表，这是**新增能力**而非收敛。 | 事实 |
| D4 | per-app 计费**不能**做成独立 owner/钱包：`identity` 只有 `OwnerUser`，控制面提交显式拒绝非 user owner。可行形态是「app 代表某个已有用户身份 + app 归属标签」，额度复用用户额度。 | 事实 |
| D5 | 报价签名归属应为：**billing 持价格事实 → CP 出对外承诺（QuoteHash/TTL/上限）→ task 在提交/重试时执行**。当前唯一实质缺陷是授权上限双存储（提交记录 vs 任务行），实扣仍被 `ChargeLimitMicrocredits` 截断兜底。 | 事实 |
| D6 | 防复发必须靠**棘轮 + import 白名单**，不能靠评审自觉：冻结文件清单与总行数（只减不增）、禁止 CP import 兄弟业务域、禁止 CP 内出现能力枚举/参数键表字面量。 | 推断（建议） |

## 1. 薄层目标边界（逐文件）

### 1.1 保留：对外合同门面（20 文件 / 约 2326 行）

| 文件 | 行数 | 保留理由（对外合同形状） |
| --- | ---: | --- |
| `contract.go` | 295 | 请求/报价/快照/事件/目录/账务合同结构；`Capability.Valid()` 改为委托 `generation.NormalizeCapability`（`creationplatform/contract.go:20,23-31`） |
| `errors.go` | 84 | 稳定错误码与合同错误归一（对外可依契约分支） |
| `rules.go` | 77 | `QuoteTTL`/`QuoteHash`/`QuoteSpecFingerprint`/`BuildQuote`/`WithinCostLimit`/`IdempotencyReplay`/`NormalizeApplication`（`rules.go:12-88`） |
| `ports.go` | 61 | 组合根注入端口（`Platform`/`SubmissionStore`/`TaskStore`/`EventStore`/`TaskControl`/`AccountStore`） |
| `gateway.go` | 96 | `Submit`/`Quote`/`Models` 的合同校验、幂等回放、错误收敛（`gateway.go:22-95`） |
| `service.go` | 219 | 读面：`Task`/`Events`/`Cancel`/`Retry`/`RecoverMedia`/`Balance`/`BillingAggregate`（`service.go:54-236`） |
| `facts.go` | 227 | 快照投影组合：提交记录 + 任务事实 + 订单事实 → `SnapshotFor`/`BillingSummaryFor`（`facts.go:115-186`）；这是门面唯一允许自持的投影逻辑 |
| `references.go`（拆分后约 130） | 130 | 只留「对外请求的参考素材准入编排」（`MaterializeReferences`/`LoadOwnedReadyResource` 的调用编排）；`ApplyStoryboardBindingMetadata`/`NormalizeReferenceRole`/`ReferencesFromTaskInput` 移 canvas |
| `store/platform_reads.go` | 118 | 提交记录/订单读适配 |
| `store/facts.go` | 141 | 仓储行 → 门面事实映射（`store/facts.go:23-88`） |
| `store/errors.go` | 33 | 仓储错误 → 合同错误 |
| `store/control.go` | 37 | 动作转发到 task 控制面（`store/control.go:20-47`），纯转发 |
| `store/generation.go` | 26 | 价格签名/任务/提交记录读取（`store/generation.go:20-34`），纯转发 |
| `adapters/task_ports.go` | 121 | CP 合同 → task 提交权威的唯一适配器（`adapters/task_ports.go:50-81`） |
| `application/generation_contract.go` | 51 | `TaskPreparer`/`GenerationCommitter`/`GenerationStore`/`ModelCatalogPort` 端口 |
| `application/generation_errors.go` | 76 | 合同错误映射 |
| `application/generation_runtime.go` | 174 | 提交/报价/重试上限的编排（`generation_runtime.go:72-186`） |
| `application/generation_runtime_rules.go` | 233 | 请求→任务意图适配、幂等回放、报价签名（`generation_runtime_rules.go:13-248`） |
| `application/model_catalog.go` | 89 | 业务可见模型目录投影 |
| `application/contract_aliases.go` | 38 | 合同别名（零逻辑） |

**保留集允许自持**：请求校验、错误码、报价签名与 TTL、快照字段、application 白名单、参考素材准入编排、快照投影组合。
**保留集禁止自持**：能力枚举、参数键表、操作推导、状态机/租约/幂等/计费状态、画布文档规则、会话状态机。

### 1.2 移出（2672 + 208 + 83 行）

| 文件 | 行数 | 落点 | 依据 |
| --- | ---: | --- | --- |
| `application/canvas_raw.go` | 52 | `canvas/application` | 画布文档/对象/新增节点校验（`canvas_raw.go:12-39`；实现 `application_legacy_3.go:237,286`） |
| `application/canvas_decode.go` | 44 | `canvas/application` | 同上 |
| `application/canvas_diff.go` | 165 | `canvas/application` | 画布差异校验（`application_legacy_3.go:256`） |
| `application/validation_api.go` | 60 | `canvas/application` | 批获方案范围/画布差异/操作校验（`validation_api.go:8-60`） |
| `application/submission_scope.go` | 73 | `canvas/application` | 审批范围逐项比对（`submission_scope.go:5-75`） |
| `application/result_metadata.go` | 77 | `canvas/application` | 结果回写字段校验（`result_metadata.go:10-79`） |
| `application/task_intent_validation.go` | 70 | `canvas/application`（键表部分删） | 创作会话意图校验 + 手写规格键（`task_intent_validation.go:26-29,65-71`） |
| `application/application_projection.go` | 57 | `canvas/application` | `CreationQuoteFor` 供画布故事板报价（`application_projection.go:51-53`） |
| `application/application.go` | 185 | `canvas/application` | CreationRun 应用门面 |
| `application/application_api.go` | 127 | `canvas/application` | CreationRun 会话动作 |
| `application/application_contract.go` | 102 | `canvas/application` | CreationRun 端口/DTO |
| `application/application_legacy_1..4.go` | 1037 | `canvas/application` | CreationRun 会话主体；内部 `creationSafeConfig` 16 键白名单（`application_legacy_1.go:227`）删除并改为由 generation 目录派生 |
| `application/run_actions.go` | 133 | `canvas/application` | 会话级 45s lease/revision CAS（`run_actions.go:13-47,66-103`） |
| `store/creation_store.go` | 262 | `canvas/application`（或 canvas 持久化子包） | CreationRun 存储 |
| `application/workbench.go` | 117 | `workbench` | 工作台跨域适配 |
| `application/workbench_adapter.go` | 73 | `workbench` | 同上（import repository/workbench/task） |
| `application/workbench_api.go` | 18 | `workbench` | 同上 |
| `operation.go` | 83 | `task`（`TaskType`/`ReferenceGroupKey`）+ `generation`（`DeriveImageOperation`/`DeriveVideoOperation`/`DeriveOperation`） | 任务类型命名归控制面；操作推导归能力层（`operation.go:10-90`） |
| `references.go` 拆分出的约 120 行 | 120 | `canvas` | `ApplyStoryboardBindingMetadata`/`NormalizeReferenceRole`/`ReferencesFromTaskInput`（`references.go:151-250`） |

**移出后 CP 不再 import 任何兄弟业务域**（`canvas`、`canvas/capability`、`workbench`、`drama`、`shortplay`、`ecommerce*`），今天存在 `references.go` → `canvas/contract`、`application_legacy_3.go:6-7` → `canvas`+`canvas/capability` 的反向依赖。

## 2. 外部入口最小闭环

| # | 能力 | 落点 | 必须新增 | 不做的后果 |
| --- | --- | --- | --- | --- |
| E1 | **机器凭证**（app id / secret / token） | `auth` 能力包新增子包（`auth/appcredential`，继承 capability 角色，避免新顶层包登记）；校验后铸造 `identity.Principal` | 是 | 外部程序只能拿用户 cookie，等于把用户会话交给第三方；或根本无法接入。`/api/platform/v1` 今天只有会话身份（`handler/creation_platform.go:15-16,152-158`），无任何 Bearer/app-key 路径（handler 内 Bearer 仅用于 custom relay 透传第三方 key，`handler/custom_proxy.go:257-262`） |
| E2 | **application 注册表** | 数据表 + `auth/appcredential`（或 `platform`）持有写面；CP 改为从端口读注册表，替换 `registeredApplications` 硬编码（`rules.go:14-17`） | 是 | 外部 app 无法登记归属，写入会被 `NormalizeApplication` fail closed 拒绝（`rules.go:28-34`）；`BillingAggregate` 无法按 app 汇总；生产代码里长期带着 `test` 项 |
| E3 | **per-app 配额与计费归属** | 归属：`PlatformSubmission.Application`（已有列）+ `BusinessJSON`；额度/钱包：`billing`（沿用 user 账户）；配额校验：`task` 现有 `createWithinQuota` | 否（组合既有能力），但需新增「app 维度聚合读」 | 无法回答"哪个 app 花了多少"，也无法给 app 设独立上限。**注意 D4**：`identity` 只有 `OwnerUser`（`identity/types.go:8-12`），`ControlService.Submit` 拒绝非 user owner（`task/controlplane.go:126-128`）；app 独立钱包属 identity/authz/billing 跨层改造，不在本薄层范围 |
| E4 | **限流** | `platform` 运行时策略已有 `Request.TaskCreatePerMinute`；外部入口新增 key `tasks:app:<appID>` | 否（复用） | 单个 app 打满共享速率，影响同用户/全局调用；当前 `/platform/v1/generations` 只按 `tasks:<userID>` 限流（`handler/creation_platform.go:25`） |

**最小闭环判定**：E1+E2 是「外部程序能进门」的前置硬门禁（安全边界）；E3+E4 是「进门后可控」的运营门禁。E1/E2 不做，本薄层的存在理由不成立。

## 3. 「带报价的生成式任务」合同语义

```
外部程序                           creationplatform（薄层）                 task / billing / generation
  │ POST /platform/v1/quotes            │                                        │
  ├───────────────────────────────────►│ 校验合同/application/能力              │
  │                                    ├─ PrepareCreationTask ─────────────────►│ task.PrepareTask（路由解析+订单草稿）
  │                                    │◄───────────────────────────────────────┤
  │                                    ├─ BuildQuote(priceSignature, specFp)    │ billing 价格事实（QuoteUnified/QuoteChannel）
  │◄── Quote{amount, mode, qty,        │  QuoteHash = H(priceSig, specFp)       │
  │     Estimated, ExpiresAt=now+10m}  │                                        │
  │                                    │                                        │
  │ POST /platform/v1/generations      │                                        │
  │  {…, cost:{maxMicrocredits, quoteHash}}                                     │
  ├───────────────────────────────────►│ 幂等回放（PlatformSubmission）         │
  │                                    ├─ applyCostAuthorization               │
  │                                    │   ├ WithinCostLimit(amount, max)       │
  │                                    │   ├ 重算 quote 比对 quoteHash → quote_expired
  │                                    │   └ 写 order.ChargeLimit + task.AuthorizedCharge
  │                                    ├─ CommitCreationPlatformTask ──────────►│ 同事务：reserveBillingOrder
  │                                    │                                        │ + 任务行 + 提交记录 + Wake
  │◄── SubmitReceipt{snapshot}         │                                        │
  │                                    │                                        │
  │ GET /platform/v1/tasks/:id         │ SnapshotFor(提交记录+任务事实+订单事实) │
  │◄── {execution, resources, billing} │                                        │
```

| 语义 | 归属 | 证据 |
| --- | --- | --- |
| 价格事实（单价/倍率/分组/汇率/用量估算） | **billing**（不可变订单草稿） | `billing/unified_quote.go:16-58`；`billing/channel_quote.go:20-100` |
| 对外承诺（`QuoteHash`、`ExpiresAt=10m`、`Estimated`） | **CP**（只做签名与投影，不另算价格） | `rules.go:12,46-83` |
| 上限授权（`MaxMicrocredits` → `ChargeLimit` / `AuthorizedChargeMicrocredits`） | **CP 写入、task 执行** | `generation_runtime_rules.go:157-183`；`task/application/creation.go:111-127` |
| 提交（幂等、冻结、落库、拉起 worker） | **task** 唯一 | `adapters/task_ports.go:50-81`；`repository/finance.go:133-163`；`storage_admission.go:109-120` |
| 结算/退款（实扣） | **billing 写、task 触发** | `task/runtime/billing.go`；`repository/finance_billing.go:156-240,554-633` |

**重试/取消/恢复的上限一致性**：
- 重试：`ApplyRetryCap` 从提交记录读 `MaxChargeMicrocredits`，超限则拒绝且不冻结（`application/generation_runtime.go:166-186`）。
- 取消：`TerminalCoordinator` 退款/待核对，不改变上限（`task/runtime/terminal.go:210-219`）。
- 恢复：`settleRecoveredBilling` 对已退款订单 `RestoreRefunded` 后按同一 `ChargeLimit` 结算（`task/application/provider_recovery.go:341-363`）。
- **兜底**：任何路径的实扣都被 `ChargeLimitMicrocredits` 截断（`repository/finance_billing.go:192-195`），所以上限双存储的失效模式是「重试被错误允许/错误拒绝」，不是超额扣费。
- **收敛要求**：上限以提交记录为唯一真相，任务行字段在提交事务内由它派生；重试读不到记录时必须 fail closed（当前读不到即 `return nil` 放行，`generation_runtime.go:171-173`，这是 CPF-01 的具体缺陷点）。

## 4. 迁移顺序与可逆性

| 步 | 动作 | 可逆性 | 说明 |
| --- | --- | --- | --- |
| S0 | 加棘轮与 import 白名单（只登记，不改行为） | 完全可逆 | 删 baseline 即回退；先行是因为后面每步都要靠它防止回流 |
| S1 | 画布文档校验四件（`canvas_raw/decode/diff/validation_api`）回迁 `canvas/application`，删除 `canvas/application/document_raw.go` 的反向委托 | 可逆（双向薄别名过渡） | 测试随包迁移（`canvas_raw_test.go`）；无外部合同变化 |
| S2 | workbench 三件归位 `workbench` | 可逆 | 消除 CP→workbench 反向依赖；`capability_dependency_baseline.json:258-259` 的 reason 同批纠正 |
| S3 | 审批范围 + 结果回写校验 + 会话意图校验迁 `canvas/application` | 半可逆 | 与 S4 同批更安全：三者只服务 CreationRun |
| S4 | CreationRun 会话 + `store/creation_store.go` 迁 `canvas/application`；`/api/creation-runs/*` URL 不变，只改装配与 `internal/service` 别名 | **不可逆点**：装配切换后回滚需同批回退 handler 装配与别名 | web 调用方：`web/services/creative-agent-controller.ts:12` → `canvas-creative-interaction.tsx:12`；`web/services/approved-tool-execution.ts:2` → `art-critique-modal.tsx:29` |
| S5 | `operation.go` 拆解：`TaskType`/`ReferenceGroupKey` → `task`；`Derive*` → `generation`；`references.go` 故事板部分 → `canvas` | 可逆 | 与 CPDT-01 合并排期，或先只做 `TaskType` 部分 |
| S6 | E1 凭证 + E2 注册表（新增能力） | 代码可逆（feature flag），**外部接入后即合同承诺不可逆** | 需先定 app 与 user 的绑定模型（D4） |
| S7 | 删 legacy 键表、能力枚举、`Capability.Valid` 自持集合；`QuoteHash` 逻辑保持不动 | 可逆 | 与 CPDT-03/04 合并关闭 |

**顺序理由**：S1-S3 不触碰任何外部合同与计费语义；S4 动装配（属共享文件，由负责人改）；S5 是能力重合收敛；S6 才对外承诺。任何「先删门面再补能力」的顺序都会让 canvas 自行实现 admission/配额/幂等，踩 owner 归属、幂等、计费、数据完整性四项硬门禁。

## 5. 守卫方案（防薄层重新长回 5000 行）

按 AGENTS §11.1「守卫固化已裁决接法，不产生裁决」，扩展现有守卫而不是新建第二套：

1. **文件清单 + 总行数棘轮**（新增 `architecture/creationplatform_facade_baseline.json`，参照 `cmd_bootstrap_shrink_baseline.json` 形态）：`files: [...]`、`totalLines: 2326`，只减不增；新增文件或行数增长即失败。迁移期用 `baseline-moves.json` 做一对一 `from/to/reason`。
2. **import 白名单**（扩展 `architecture/composition_guard.go` 的既有白名单机制）：
   - 允许：`kernel`、`model`、`identity`、`assets`（参考素材）、`generation`（能力目录/归一化/操作名）、`logicalmodel`（仅 `contract_aliases` 与 store 读）、`protocol`（仅错误类型）。
   - 禁止：`canvas`、`canvas/capability`、`canvas/contract`、`workbench`、`drama`、`shortplay`、`ecommerce*`、`platform`（除非经端口）、`repository`（根包与 `application` 禁止；仅 `store` 允许）。
3. **字面量守卫**（report-only 起步，稳定后转 gate）：CP 内禁止出现 ≥3 项的能力枚举集合声明（`"text"/"image"/"video"/"audio"` 同时命中）与手写参数键表（同时出现 `size`+`quality`+`videoSeconds` 的字符串集合）。参照前端 eslint `no-restricted-syntax` 的双条件匹配思路，避免误报。
4. **门面函数体守卫**（可选）：`store/control.go`、`store/generation.go` 这类转发文件按 `facade_declaration` 规则只允许单 return 透传。

## 6. 技术债登记

### 6.1 现有 CPDT 条目重新定性

| ID | 原定性 | 新定性 | 处理 |
| --- | --- | --- | --- |
| CPDT-01 视频操作推导双真相 | P0 暂缓施工 | 维持，落点改为 `generation`；同时要求 `canvas/agentadapter/runops/video.go:44,61` 双分支补一致性负例 | 暂缓，随 S5 |
| CPDT-02 幂等第二套 | 已撤销，仅留 O3 | 维持撤销；O3 保留（`task/idempotency.go:9,28`） | 按既有 baseline |
| CPDT-03 legacy 键表漂移 | P2 真重合 | 转为「薄层守卫条目」：键表由 `generation.CapabilityOptions()` 派生，并纳入字面量守卫 | S7 关闭 |
| CPDT-04 能力集合第二份 | P2 真重合 | 转为「薄层守卫条目」：`Capability.Valid` 委托 `generation.NormalizeCapability` | S7 关闭 |

### 6.2 新增债务（CPF = creationplatform facade）

| ID | 标题 | 门禁 | 归属 | 退出条件 |
| --- | --- | --- | --- | --- |
| CPF-01 | 授权上限双存储（提交记录 `MaxChargeMicrocredits` vs 任务行 `AuthorizedChargeMicrocredits`），且重试读不到记录时默认放行 | 硬（计费/退款） | CP + task | 上限单点存于提交记录、任务行由同事务派生；重试读不到 fail closed；补「上限不一致」负例 |
| CPF-02 | 画布文档/连线/新增节点校验寄存在 CP，canvas 反向委托 | 软（数据完整性/可维护） | canvas | S1 完成；`canvas/application/document_raw.go` 不再 import CP |
| CPF-03 | CreationRun 会话与对外门面混居同包 | 软 | canvas | S3/S4 完成 |
| CPF-04 | 外部程序无机器凭证、application 白名单硬编码（含 `test`） | 硬（安全边界） | auth + CP | E1/E2 完成；外部入口只接受 app 凭证或显式用户会话 |
| CPF-05 | `workbench/tasks.go` 对 CP 的依赖用途与 O3 baseline reason 不符（实际消费 5 类符号） | 软（门禁可信度） | workbench | baseline reason 纠正 + 符号下沉到 task/generation |
| CPF-06 | 薄层无棘轮/白名单守卫，历史已从门面长成 5184 行 | 软 | architecture | S0 完成 |
| CPF-07 | CP→canvas 兄弟域 import（`references.go`、`application_legacy_3.go:6-7`） | 软 | CP | S1/S5 完成 |
| CPF-08 | `apierr`（foundation）→ CP 导入未登记 baseline | 软 | apierr | 改为中性错误类型或补登记 |
| CPF-09 | `/api/tasks/:id` 详情不联订单，缺 charged/refunded，与列表不对称 | 软（对外读费口径） | task | 详情补费用摘要投影（对外门面读同一事实） |

## 7. 附：建议插入 `architecture-current-state-2026-12-11.md` 的段落（待评审，本次不写入）

> **§5.1 `creationplatform`（2026-12-12 定位更新）**
> `creationplatform` 不退役，定位为**面向外部程序的消费包门面**：承接带报价的生成式任务（报价 → 提交 → 读状态/费用），基础能力归 `task`/`generation`/`billing`。
> 事实边界：只保留对外合同形状（`contract`/`errors`/`rules`/`ports`/`gateway`/`service`/`facts` + `store` 读适配 + `adapters/task_ports` + `application/generation_*`），约 20 个生产文件、2300 行；画布文档校验、`CreationRun` 会话、审批范围、workbench 适配、legacy 键表与操作推导分别归 `canvas`、`workbench`、`task`、`generation`。
> 约束：门面不得自持能力判定、状态机、租约、幂等、计费状态与画布规则；不得 import 任何兄弟 `business_domain`。文件清单与总行数由 `creationplatform_facade_baseline.json` 棘轮守卫，只减不增。
> 外部接入前置：机器凭证与 application 注册表尚未存在（当前 `/api/platform/v1/*` 仅接受登录会话），无凭证体系时不得对外宣称可接入。
> 同步修正 §4 包表与 §5 包表：`creationplatform` 子包由 `application`/`store` 补记 `adapters`，根文件数按迁移后清单更新。

## 8. 复核命令

```powershell
Get-ChildItem backend\internal\creationplatform -Recurse -Filter *.go |
  Where-Object { $_.Name -notlike "*_test.go" } |
  ForEach-Object { "{0}`t{1}" -f $_.FullName.Replace("$PWD\backend\internal\creationplatform\",""), (Get-Content $_.FullName | Measure-Object -Line).Lines }
Select-String -Path backend\internal\creationplatform\**\*.go -Pattern 'internal/(canvas|workbench|drama|shortplay|ecommerce)' -List
Select-String -Path backend\internal\creationplatform\rules.go -Pattern 'registeredApplications'
```
