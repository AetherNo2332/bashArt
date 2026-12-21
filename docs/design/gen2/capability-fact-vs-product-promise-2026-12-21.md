# 能力事实与产品承诺分层（2026-12-21 设计定调）

> 状态：**已裁决，待施工**。本文是 `docs/design/gen2/` 设计定稿，是"能力规格真源归谁"这一问题的真相源。
> `AGENTS.md` / `backend/ARCHITECTURE.md` 给通用施工判据；本文给本问题的专属裁决。
> 老项目 `open-ai-canvas-pr3` 只读侦察，不复制其目录结构、不搬 `protocol ===` 分支。
> 关联：`model-protocol-alignment-2026-12-21.md` §8 DEBT-PROTO-01（本文裁决该条）、
> `declaration-ledger.md`（协议能力规格声明清单条目）。

## 1. 结论先行

**两层都留，真源唯一：事实归渠道、承诺归模型、发布期校验约束、路由期按能力过滤。**

用户观察"逻辑模型声明的 spec 若渠道不支持，调用必失败"**成立**，且当前代码确实没拦——
`routing/internal/routing.go:44-89` 的 `Candidates()` 只看 route 启用、权重、渠道/模型 enabled、用户组可见性，
完全不校验渠道能力能否满足 revision spec。但结论"砍掉逻辑模型、渠道模型作唯一真源"是过度推论：
它把**能力事实**和**产品承诺**看成了同一份东西。

## 2. 真源归属（核心判据）

| 事实 | 是什么 | 唯一真源 | 形态 | 能否被对方替代 |
| --- | --- | --- | --- | --- |
| **能力事实** | 这个模型物理上能不能做 `16:9` / `4K` / 出视频 | **渠道模型** `ChannelModel.CapabilityConfigJSON` | 物理值域（协议 manifest 声明派生） | 不能——供应商客观属性 |
| **产品承诺** | 这个 SKU 对用户承诺支持什么、卖什么价 | **逻辑模型** `Revision.CapabilitySpecJSON` + `LogicalModel.PriceSKU` | 冻结的不可变 value + 商业语义 | 不能——产品决策 |

- `ChannelModel.CapabilityConfigJSON`（`channeladmin/api/contract.go:99`）是渠道侧物理能力；
  `Capability` / `Protocol` / `CapabilityVersion` 同属供应端事实。
- `Revision.CapabilitySpecJSON` / `DefaultOptionsJSON`（`logicalmodel/api/contract.go:67-68`）是发布时冻结的承诺快照，
  对应 `AGENTS.md`"发布不可变 revision"不变量。
- 渠道是**唯一能力事实源**这一点用户是对的；但逻辑模型不是"第二份 spec"，它是**产品承诺 + 稳定 ID + 定价 + 历史锁定**的载体。

## 3. 为什么不砍逻辑模型

砍掉逻辑模型、让渠道模型当唯一真源，会当场失去四样渠道模型结构上给不了的东西：

1. **多 SKU 归一**：480p/720p/1080p 三个渠道模型 → 一个"Seedance 2.5"。老项目专门写
   `migrate-logical-model-families` 做这件事。
2. **稳定 ID**：前端 / Agent / 账单 / 历史任务只认逻辑模型 ID，换供应商改路由、上层一行不动。
3. **定价分离**：`LogicalModelPriceSKU`（统一售价）独立于渠道价（`contract.go:85-103`），
   售价不该随供应商成本实时变。
4. **历史可重现**：`RouteAttempt` 锁定任务创建时走的那条线路，老项目迁移注释明说"任务和账务快照全保留"。

## 4. 两条门禁（把用户担心的失败挡在运行期之前）

### 4.1 发布期：绑定路由时覆盖校验（fail-closed）

- **落点**：`logicalmodel/module.go` 的 `SaveRoute(ctx, actor, route)`。
  这是唯一"revision spec 与渠道能力都在手"的时刻——`route.LogicalModelRevisionID` 给出承诺，
  `route.ChannelModelID` 给出能力事实。
- **动作**：取 `revision.CapabilitySpecJSON`（承诺）与该渠道模型的 `CapabilityConfigJSON`（事实），
  调能力覆盖判定；不满足 → 返回 `ErrCapabilityMismatch`，拒绝绑定，写审计失败记录。
- **为什么不在 `PublishRevision`**：发布 revision 时还没有路由，无法知道它会落到哪些渠道；
  校验必须挂在"承诺 ↔ 事实"发生关联的那一刻。

### 4.2 路由期：按能力过滤候选（纵深防御）

- **落点**：`routing/internal/routing.go` 的 `Candidates()`（`item.CapabilitySpecJSON` 已是 revision 承诺投影）。
- **动作**：对每个候选，用同一判定校验渠道能力覆盖 revision spec；不覆盖的候选continue，
  不进入权重选择。防止"发布后渠道能力被改小"导致的运行期调用失败。
- **判定函数是注入的端口**：`routing.Deps` 加 `Covers func(actual, promised string) bool`，由 `module.go`
  注入 `capabilityguard.Covers`。这样 `routing/internal` 不必 import 兄弟门面（守 G5：internal 只认本域 api + 自身子树）。

## 5. 能力覆盖判定不变量（capabilityguard 子包）

> **2026-12-21 施工期修正（重要）**：初版按 `protocol/api.CapabilitySpec`（ratios/resolutions/values）
> 实现，端到端测试暴露 schema 错位——revision 的 `CapabilitySpecJSON` 与渠道能力事实的权威 schema
> 都是 **`generationapi.CapabilitySpec`**（Version/Capability/Operations/Inputs/Options/Resolutions），
> 证据：`assembly/task_agent_preparer.go:157`、`workbench_preflight.go:128` 把 `resolved.CapabilitySpecJSON`
> 反序列化为 generation spec；老项目 `logicalmodel/coverage.go` 的 `ValidateProductSpecWithinRoutes`
> 比较的也是 generation spec 之间。**`protocol/api.CapabilitySpec` 是前端选择器声明，与后端覆盖判定正交**，
> 不得混用。以下为修正后口径。

新增 `capability/logicalmodel/capabilityguard/` 不变量子包，纯函数、无 IO、无状态、可伪造性判据走门面边。

判据形状用 `generationapi.CapabilitySpec` / `InputConstraint` / `OptionConstraint` / `ResolutionPreset`
（`generation/api/contract.go:30-57`）。**`Covers(actualJSON, promisedJSON string) bool` 语义**
（promised ⊆ actual，对齐老项目 `logicalmodel/coverage.go`，可机械判定）：

| 维度 | 覆盖规则 | 老项目参照 |
| --- | --- | --- |
| `promised` 为空/`{}`/解析失败 | `true`（无承诺即无约束；解析失败 fail-open 放行，不误伤无法识别的 spec） | — |
| `actual` 为空/`{}`/解析失败 | `true`——**空渠道能力 = 无约束（通配），不是无能力** | `hasUnrestrictedRoute` / `operationSupported` 空 Operations 当通配 |
| `capability` 类型不一致（两者都非空） | `false` | `validateRouteCapabilities` |
| `operations` | `promised.operations` 每个都要被 actual 支持；actual.operations 空 = 全支持 | `operationSupported` |
| `inputs`（`min`/`max`） | promised 每个 name 的 `[min,max]` 被某渠道同 name 约束覆盖（缺省约束 `{0,0}` 语义对齐老项目） | `InputConstraintCovered` |
| `options`（`values`/`min`/`max`） | promised 每个 value/区间被某渠道 option 覆盖；渠道缺该 option 且 promised 非空 → `false` | `OptionConstraintCovered` |
| `resolutions` | 预设按 name/width/height 比对；只做存在性/相等判定，不重写 generation 的 `matchResolution` 容差算法 | `matchResolution` |

- **空值语义是本轮关键**：端到端测试的渠道模型未配 `CapabilityConfigJSON`，其 revision spec 是正常 generation spec；
  若把空 actual 判 fail-closed，会打断整个现有生成链路。正确口径对齐老项目：**空 = 通配 = 放行**。
- 判定只做"operations/区间/值域/预设包含 + 能力类型一致"，**不算价、不判权限、不拼 URL**（守 `AGENTS.md §3.1` 薄厚原则）。
- 判据数据真源：渠道侧 `CapabilityConfigJSON` 由渠道配置维护，revision 侧 spec 发布时冻结；本子包不持有第二份值域表。

## 6. 不变量清单（可机械验收）

| 编号 | 不变量 | 验收方式 |
| --- | --- | --- |
| INV-1 | 能力事实唯一真源是渠道模型，逻辑模型不复制值域 | 守卫 + 代码审查：logicalmodel 不持有第二份 capability 值域表 |
| INV-2 | 发布不可变 revision 不被能力校验改写 | `SaveRoute` 只读 spec、不写 revision；窄测断言 |
| INV-3 | 承诺不被渠道能力覆盖时拒绝绑定 | `SaveRoute` 窄测：不匹配 → `ErrCapabilityMismatch` + 无 store 写入 |
| INV-4 | 路由期不选中能力不足的候选 | `routing` 窄测：能力不足候选被过滤，剩余按权重选 |
| INV-5 | 判定无 IO、无状态 | `capabilityguard` 子包 build/test 独立；无 net/http、无 database/sql |
| INV-6 | 空承诺/空渠道能力均不误伤（空=通配） | `Covers(_, "{}") == true` 且 `Covers("{}", 非空spec) == true` 窄测 |

## 7. 写域与批次（按 §5 写域隔离）

| 批次 | 写域 | 内容 |
| --- | --- | --- |
| A1 | `capability/channeladmin/**` | `ChannelModelAccess` DTO 带出 `CapabilityConfigJSON`（无凭据）+ module 投影 + 窄测 |
| A2 | `capability/logicalmodel/capabilityguard/**`（新建） | 纯判定子包 + 窄测 |
| A3 | `capability/logicalmodel/api/**` | `ChannelAccess` DTO 带出 `CapabilityConfigJSON`；新增 `ErrCapabilityMismatch` |
| B | `capability/logicalmodel/{module.go,routing/**,surface/http/**}` | `SaveRoute` 发布期校验、`Candidates` 路由期过滤、错误码映射（依赖 A1–A3 契约） |
| 集成 | `assembly/workbench_channel_access.go` | 适配器翻译 `CapabilityConfigJSON`（共享文件，集成者改） |

前端本轮不动：DEBT-PROTO-01 的编辑器降级缺口由本裁决消解了"语义未定"，但编辑器接线单独一批
（需先让 `AdminModelView` 携带渠道能力声明，属前端写域）。

## 8. 与旧三口径的关系

| 旧口径 | 按事实/承诺分层重新看 |
| --- | --- |
| A 单协议 | 错——把物理层协议绑死到产品层，换供应商即崩 |
| B 多协议交集/并集 | 方向对但机制错——不该发布时算交集，而应校验"每条 route 的渠道能力覆盖 spec" |
| C 模型级独立声明 | 对一半——承诺归模型，但不能脱离渠道事实独立存在，必须受覆盖校验约束 |

**本裁决 = C 的归属 + B 的校验**：spec 住在逻辑模型（产品承诺），真源是渠道能力；
发布期校验覆盖、路由期按能力过滤。DEBT-PROTO-01 从"等用户拍板 A/B/C"变为"有技术裁决、待施工"。
