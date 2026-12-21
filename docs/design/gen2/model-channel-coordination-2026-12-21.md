# 模型/渠道与 task·billing·generation 的协调边界（2026-12-21 设计定调）

> 状态：**已裁决，现状确认，无施工项**。本文是 `docs/design/gen2/` 设计定稿，是「model/channel 与 task/billing/generation 如何协调、是否要向老项目看齐」这一问题的真相源。
> `AGENTS.md` / `backend/ARCHITECTURE.md` 给通用施工判据；本文给本问题的专属裁决。
> 老项目 `open-ai-canvas-pr3` 只读侦察——只回答"哪些做法会出事"，不复制其目录结构、不搬其算价策略、不照其耦合方向。
> 关联：`capability-fact-vs-product-promise-2026-12-21.md`（能力事实/产品承诺分层，本文的协调边界建立在其上）、`backend/ARCHITECTURE.md:137`（billing 纯函数计价）。

## 1. 结论先行

**不需要向老项目看齐；新项目已有实质区别且方向正确。** 用户三个直觉全部成立——**billing 只管计费、task 是生成类任务编排、generation 关联度确实低**。

| 判断 | 裁决 |
| --- | --- |
| 协调方法要不要与老项目存在区别 | **要，且已经存在**。老项目耦合中偏紧（算价散在业务域、调用方自算价、task 直接感知逻辑模型）；新项目收敛为「assembly 组合根单点编排 + billing 纯函数计价 + task/generation 端口化纯引擎」 |
| billing 涉及计费 | 对。billing 只做计价/账本纯函数，价格由 assembly 解析后经 `QuoteRequest` 传入；model/channel 只在 assembly 侧参与定价，不进 billing 包 |
| task 是生成类任务 | 对。task 只做编排（冻结额度→执行→结算/退款），零 import 兄弟能力包，只经端口拿 billing/执行，不感知 model/channel |
| generation 关联度不高 | 对。**generation 是无状态纯引擎，`Deps` 为空，不 import 任何兄弟包、不定价、不决策路由**，只消费冻结后的 spec；关联的是「生成请求契约」，不是「模型能力事实」 |
| capabilityguard 依赖 `generationapi.CapabilitySpec` | **合理复用，保持现状，不搬迁**。该 schema 是能力规格事实权威 DTO，三处消费者已落地、老项目同构；唯一瑕疵是"消费方定义契约"的轻微归属倒置，已被定调裁决，不作债 |

## 2. 真源归属（协调的底座）

沿用 `capability-fact-vs-product-promise-2026-12-21.md` 的分层，协调边界由此派生：

| 事实 | 唯一真源 | 新项目落点 | 谁能协调它 |
| --- | --- | --- | --- |
| 能力事实（物理能不能做） | 渠道模型 | `ChannelModel.CapabilityConfigJSON` | 渠道配置维护；logicalmodel 路由期校验 |
| 产品承诺（SKU 承诺什么/卖什么价） | 逻辑模型 | `Revision.CapabilitySpecJSON` + `LogicalModel.PriceSKU` | 发布冻结；不可变 |
| 计价规则与账本 | billing | `pricing` 纯函数 + `Quote`/`Charge`/`Refund` | assembly 解析价格后传入，billing 不算"哪个模型多少钱" |
| 任务状态机/租约/幂等 | task | `task` 端口化引擎 | assembly 编排，task 不感知模型 |
| 生成执行/冻结/轮询 | generation | `generation` 无状态引擎 | assembly 调；只消费 spec |

**判据**：顺序与补偿是本分（task/assembly），单价与账本是越界（只有 billing 能算钱），能力事实与承诺分层归位（channel/logicalmodel）。见 `AGENTS.md §3.1`。

## 3. 新旧协调方式逐面对比

| 协调面 | 老项目 | 新项目 | 差异性质 |
| --- | --- | --- | --- |
| **定价真源** | logicalmodel 前台统一价（`unified`）+ channeladmin 渠道价档售价/成本**双策略**，按 `pricePolicy` 二选一，成本另存快照 | billing 计价**纯函数**；assembly 解析价格→`QuoteRequest` 传入；价格档只作快照审计（`PriceTierID` 进 `ReserveSnapshot`，不进 `QuoteRequest`） | 计价从"调用方自算"收敛为"能力包算 + 组合根解析" |
| **跨域协调** | 散落在 `task/application`、`logicalmodel/runtime` | 全部收敛到 assembly 的 `Preparer`/adapter（`workbench_preflight.go`、`task_agent_preparer.go`） | 组合根单点编排 |
| **task↔billing** | task 编排、冻结额度后执行，账务耦合较深 | 端口化：`Reserve`/`Order`/`MarkRunning`/`Settle`（无 `Quote`），task 只传 usage、不传金额 | 边界更纯 |
| **task↔model/channel** | task 直接感知逻辑模型解析 | task **零 import** logicalmodel/channeladmin/generation/billing 实现 | 耦合方向反转（域薄包厚） |
| **generation 定位** | 执行引擎，不 import lm/channel/billing/task；transport 执行期回读渠道配置 | **无状态纯引擎，`Deps` 为空**，只消费 spec；由 assembly 调，task 不调 generation | 更薄、关联度更低 |
| **能力覆盖** | 发布期 `logicalmodel/coverage.go` 校验前台承诺 ⊆ 路线 spec；路由期再 match intent | `SaveRoute` 发布期 fail-closed + `Candidates` 路由期按能力过滤 | 机制更严，schema 同构 |
| **历史快照** | task 固定 revision/route/channel；`RouteAttempt` 记线路与失败；订单固化价格；迁移只换目录不改历史 | 同构：`ResolvedRoute` 锁定线路、`PriceTierID` 进快照、revision 发布不可变 | 保持一致（不变量，非差异） |

### 证据链

**老项目**（只读侦察）：

| 事实 | 证据 |
| --- | --- |
| 定价双策略 | `internal/logicalmodel/runtime_billing_orders.go:55-62,101-136`；`internal/billing/unified_quote.go:33-51`；`internal/billing/channel_quote.go:65-94`；`internal/channeladmin/runtime_tiers.go:99,240`；`internal/model/credit_cost.go:17-22` |
| task 下单链路 | `internal/task/application/creation.go:66`；`internal/repository/finance.go:133-145`；`internal/task/application/worker_execution.go:135-146`；`internal/task/runtime/terminal.go:122,297` |
| generation 边界 | `internal/generation/deps.go:23-28,130-153`；`internal/generation/types.go:77-106`；`internal/provider/transport/config.go:80-104` |
| coverage 时机 | `internal/logicalmodel/coverage.go:14`；`internal/logicalmodel/service.go:400,584-594`；`internal/logicalmodel/runtime_router.go:353-379` |
| 历史快照 | `internal/model/models_logical_model.go:66-83`；`internal/model/models_finance.go:46-58`；`backend/cmd/migrate-logical-model-families/main.go:25-26`；`backend/cmd/migrate-channel-model-price-tiers/main.go:24-25,85` |
| taskcenter 只读 | `internal/taskcenter/service.go:1-4` |

**新项目**：

| 事实 | 证据 |
| --- | --- |
| 定价归口 | `assembly/workbench_preflight.go:179-227`；`capability/billing/api/contract.go:438-447`；`capability/billing/pricing/pricing.go:1-5`；`ARCHITECTURE.md:137` |
| model/channel 参与定价 | `assembly/workbench_preflight.go:179,134,193,450,242-245`（revision→PriceSKUs；渠道给 BillingMode/币种/ProviderModelKey） |
| Quote/Reserve/Settle | `assembly/workbench_preflight.go:227`；`assembly/workbench_adapters.go:204`；`capability/task/execution/execution.go:190`；`capability/task/api/contract.go:197-205` |
| task↔billing 端口 | `capability/task/api/deps.go:42-47`（无 Quote）；`capability/task/api/deps.go:29-34`（Quote 在 Preparer 侧） |
| task 零兄弟依赖 | `capability/task/**` 内 grep `capability/{logicalmodel,channeladmin,generation,billing}` 为空 |
| generation 职责 | `capability/generation/api/contract.go:1-4,133-143`；`capability/generation/api/deps.go:3-7`；`capability/generation/module.go:17-24` |
| 谁调谁 | `assembly/workbench_worker.go:639,682`（assembly 调 generation）；`assembly/workbench_preflight.go:146,150` |
| route 消费 | `assembly/workbench_preflight.go:115,127-130,150`；`assembly/task_agent_preparer.go:144,156-170`（CapabilitySpecJSON 反解为 generation spec 再 Freeze） |
| ChannelAccess 消费 | `assembly/workbench_channel_access.go:25-39`；`capability/logicalmodel/module.go:244,252` |

## 4. 定价链路（billing 怎么与 model/channel 协调）

一次生成任务的下单链路，新项目把"定价决策"和"计价计算"彻底分开：

```
用户提交 → assembly Preparer 解析：
  逻辑模型 revision → PriceSKUs（统一售价）
  渠道模型 → BillingMode / 币种 / ProviderModelKey（成本档只作快照）
        ↓
  QuoteRequest（价格已由 assembly 解析好）
        ↓
  billing.pricing 纯函数 Quote（不算"哪个模型多少钱"）
        ↓
  task Reserve（冻结额度，建 task，落 PriceTierID 快照）
        ↓
  assembly 调 generation 执行 → task Settle/Refund（按 usage）
```

**关键裁决**：价格档（PriceTier）只作快照审计，**不进 `QuoteRequest`**（`ARCHITECTURE.md:137`）。这与老项目"channel_quote 直接从渠道价档算价"是本质区别——老项目把"选哪个价策略"留在调用方，新项目把这个决策上移到 assembly，billing 退回纯计算。

## 5. task 编排与端口边界

- task 只做**顺序与补偿**：冻结额度→执行→结算/退款，失败补偿顺序由 task 编排。
- task **零 import** 兄弟能力包；billing 经 `task/api/deps.go:42-47` 的 `Reserve`/`Order`/`MarkRunning`/`Settle` 端口注入，Quote 在 Preparer 侧（`deps.go:29-34`）。
- task 只传 usage（`task/api/contract.go:197-205`），金额由 billing 侧账本持有——域内不算钱（`AGENTS.md §3.1` 机械判据②）。
- 这与老项目"task/application 直接感知逻辑模型解析并自算价"相反，是域薄包厚的直接体现。

## 6. generation 定位与关联度裁决

### 6.1 generation 是纯引擎，不是模型层

`generation/api/contract.go:1-4` 自述为 stateless capability-matching / reference-role / polling engine。八个方法（`contract.go:133-143`）：`ParseReferences`、`NormalizeReferenceRole`、`ReferenceGroupKey`、`DeriveVideoOperation`、`Freeze`、`StartPolling`、`ObservePolling`、`ShouldCreate`。四个子包（reference/operation/submission/polling）一一对应，`module.go:17-24` 只组合纯规则对象，**无目录/定价/渠道字段**。

模型目录与能力规格事实归 `logicalmodel`（`AGENTS.md:105,107,137`），渠道清单归 `logicalmodel`+`provider`。generation 只**消费**冻结后的 spec，不拥有它。

### 6.2 关联度：低，且这是设计意图

- generation 不 import `logicalmodel`/`channeladmin`/`billing`/`task`；`generation/api/deps.go:3-7` 的 `Deps` 为空。
- 由 assembly 调（`workbench_worker.go:639,682`），task 不调 generation。
- "模型→路由→价格→渠道凭据"的翻译全在 assembly 的 `taskPreparer`/`WorkerRuntime`（`workbench_preflight.go:28-34`、`workbench_worker.go:310-338`）。

**结论**：generation 与「生成请求契约」关联度高，与「模型能力事实」关联度低。用户"generation 关联度不高"的判断成立，且新项目已把它降到底层纯引擎——这不是缺口，是达成的设计目标。

### 6.3 capabilityguard 依赖 `generationapi.CapabilitySpec` 的裁决：保持现状

| 论据 | 证据 |
| --- | --- |
| 该 schema 是能力规格**事实权威 DTO**：revision 承诺与渠道事实共用它 | `logicalmodel/api/contract.go:67`、`channeladmin/api/contract.go:99`、`generation/api/contract.go:50-58` |
| 三处消费者已落地，端到端测试已证伪 protocol spec | `assembly/workbench_preflight.go:127-128`、`assembly/task_agent_preparer.go:156-157`、`capabilityguard.go:46,57` |
| 老项目同构：coverage 用的 spec 定义在 generation 包 | `open-ai-canvas-pr3/internal/generation/capability_spec.go:21`、`internal/logicalmodel/coverage.go:7,14` |
| 合法 A→B/api 契约边，不违 R3/薄厚原则 | `capabilityguard.go:45,72` 参数是 JSON 字符串/值 DTO，无 ORM tag/仓库/gorm |

**候选 schema 落点评估**：

| 候选落点 | 优点 | 代价 | 架构判据 |
| --- | --- | --- | --- |
| **A. 保持 generation/api（现状）** | 单一真源；三处消费者已在用；端到端已证伪 protocol spec；老项目同构 | 语义归属与"冻结引擎"职责不完全吻合 | **不违反**：契约边合法、DTO 出口纯 |
| B. 下沉 foundation | 业务中立、消除倒置 | spec 含 capability/operations 等业务语义，非基础件；把能力包 DTO 搬进 foundation | **违反** `AGENTS.md:128,133`（归属唯一、DTO 不下沉） |
| C. 移到 logicalmodel/api | 符合"模型内容唯一来源"（`AGENTS.md:107,137`） | `generation.Freeze` 须反向 import logicalmodel/api（底层依赖上层），方向倒置；需推翻现有定调 | 不违反硬判据，但引入新反向依赖 |

**裁决**：采纳 A。唯一瑕疵是"能力规格 schema 定义在冻结引擎包、由消费方定义契约"的轻微归属倒置，但已被 `capability-fact-vs-product-promise-2026-12-21.md §5` 裁决，且老项目同构，**不作为债登记、不搬迁**。

## 7. 不变量清单（可机械验收）

| 编号 | 不变量 | 验收方式 |
| --- | --- | --- |
| INV-1 | 计价只在 billing 纯函数；价格由 assembly 解析后传入 | grep：billing/pricing 无 model/channel import；`QuoteRequest` 无 PriceTier 字段 |
| INV-2 | task 零 import 兄弟能力包实现 | guard：`capability/task/**` 内无 `capability/{logicalmodel,channeladmin,generation,billing}` 实现 import |
| INV-3 | generation 无状态、Deps 空、不 import 兄弟 | `generation/api/deps.go` 空 Deps；build 独立 |
| INV-4 | assembly 是唯一跨域协调点 | model→price→route→credential 翻译只在 `assembly/**` |
| INV-5 | 能力规格 schema 单一真源 | 全 backend 仅 `generation/api/contract.go:51` 一处 `type CapabilitySpec struct`；protocol 不 import generation/api |
| INV-6 | 价格只作快照、不进 QuoteRequest | `ReserveSnapshot` 带 `PriceTierID`，`QuoteRequest` 不带 |

## 8. 与现有设计文档的关系

- 建立于 `capability-fact-vs-product-promise-2026-12-21.md` 的能力事实/产品承诺分层之上——本文解决的是"这三层与 task/billing/generation 怎么协调"，不重新裁决真源归属。
- 与 `model-protocol-alignment-2026-12-21.md` 正交：那份处理协议目录与前端配置选择器，本文处理后端的跨域协调边界。
- 本轮**只裁决、无施工**：现状已符合裁决，无需改代码。若后续有人提议"把 capabilityguard 的 spec 改到别的包"或"让 task 直接读逻辑模型定价"，以本文为准驳回。
