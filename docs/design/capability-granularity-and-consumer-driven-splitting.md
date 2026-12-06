# 基础能力模块粒度：消费者重叠度驱动的二级拆分（2026-12-06）

> 状态：**设计草案**。候选 A（`assets/access`）已于 2026-12-06 实施，其余候选未实施；初始侦察时本文只读，当前代码状态以施工手册和证据附录为准。
> 定位：`app-composition-root-cutover-plan.md` 解决的是“app 拆空、业务域包与基础能力包如何分层”；本文只回答下一层问题：**一个已经确定的基础能力包，是否还应继续拆成 A、B 两个能力包**。
> 不重复：业务域包怎么拆、进程怎么拆、门面守卫怎么建，分别见既有文档；本文只补“二级粒度”的判据与当前侦察。
> 证据基线：本地集成分支 HEAD `d2a9b092a`；目标 PR 的 `bashart/main` 为 `6a19bbe6a`。codegraph 已同步，`4,888 files / 83,427 nodes / 295,344 edges`，`[OK] Index is up to date`。包级依赖另用 `go list` 复核，避免把 codegraph 的模糊边当事实；合并前若行号漂移，以 `go list -deps` 的包级结果为准。

## 0. 结论先行

| 结论 | 落地口径 |
| --- | --- |
| 包粒度不能按文件数或行数决定 | 拆包的最小理由是“两个能力有各自稳定的公共面、消费者和变化原因”，不是“这个包太大”。 |
| Go 的 import 是包级的，拆文件不等于拆依赖 | 只有在消费者直接 import 子能力包时，import 才会变干净。若根包继续 re-export A/B，根包仍会 import 两边，拆分没有编译和依赖收益。 |
| 当前最明确的消费者分离案例是 `assets` | `access/delivery` 与 `reference/id` 的消费者集合为 `{app,canvas,handler}` 与 `{app,canvas,canvas/commands,canvas/snapshots,repository,task,task/canvasbinding}`，Jaccard = 2/8 = 0.25；前者依赖 `storage`，后者纯本地。拆掉后者对 `storage/outbound` 的传递依赖是实收益。 |
| 当前更紧急的是修一条传递依赖，而不是拆包 | `generation` 只用了 `platform.FirstJSONString`，却因 `platform/host.go` import `repository` 而把整个 repository 拖进 `generation` 的 `go list -deps`。应先把 JSON helper 移到纯包（如 `kernel`），不要为一个 helper 把 `platform` 大卸八块。 |
| `generation` 是下一批“能力级拆分”候选，但要等 B1 | 目前 14 文件 / 3,880 行 / 141 导出；`ModelCapabilityConfig` 被 admin/渠道/画布/Agent 使用，Engine/协议运行时/取消是另一类消费者，`workflow_field` 又只服务 workflow。先完成 B1 单一真相，再拆 `generation/capability`、`generation/engine`、`generation/workflow`。 |
| `task`、`billing` 不应为了“import 干净”拆公共包 | 二者都应是**一个模块、一个公共门面**；内部的 admission/lifecycle/output 或 credit/order/payment/settlement 可以是私有子包，但不让业务模块分别 import。 |
| `repository`、`model`、`kernel`、`canvas/commands` 不拆 | 分别涉及跨实体事务、共享词汇、通用错误、画布 CAS/回滚状态机。按消费者拆会制造事务句柄穿透和类型循环。 |

**一句话**：先找“消费者集合分离且依赖闭包不同”的两个能力，再拆成两个真正的公共包；消费者仍会同时使用两边时，只做内部子包，不做公共拆分。

---

## 1. 判据：什么时候值得拆成 A/B

### 1.1 先定义“能力面”

一个能力面不是一组文件，而是一组满足以下条件的导出 API：

- 有同一个变化原因，能被一句话命名；
- 有相对稳定的输入/输出契约；
- 可以被另一个业务模块复用，而不需要知道当前消费者是谁；
- 与包内其他能力之间没有不可分割的事务、状态机或规范化类型。

例如 `assets` 当前至少有两类：

| 能力面 | 主要符号 | 依赖 | 变化原因 |
| --- | --- | --- | --- |
| 资源访问/分发策略 | `AccessOptions`、`ResolveAccess`、`ResourceAccess`、`DeliveryMode` | `storage`、`model`、`kernel` | CDN/本地/代理/下载策略变化 |
| 资源引用/ID 解析 | `DocumentResourceReference`、`CollectDocumentResourceReferences`、`ResourceID`、`FileURL` | 标准库；少数类型依赖 `model` | 文档字段、引用遍历和 ID 形态变化 |

这两类放在同一个 `assets` 包里，导致只做引用解析的 `repository`、`task/canvasbinding`、`canvas/snapshots` 也被迫编译 `storage` 和 `outbound`。这是“包级 import”放大的典型。

### 1.2 四个可复算信号

对候选能力 A、B，分别计算：

| 信号 | 定义 | 用途 |
| --- | --- | --- |
| `C(A)` | 直接消费 A 的生产包集合；当前 app 尚未拆开时，可用 app 文件名主题簇做代理 | 判断消费者是否分离 |
| `J(A,B)` | 交集大小 / 并集大小：`overlap(C(A),C(B)) / union(C(A),C(B))` | 重叠越低，越像两个能力 |
| `D(A,B)` | 拆开后能从消费者依赖闭包中消失的包/依赖 | 判断 import 是否真的变干净 |
| `S(A,B)` | 是否共享事务、锁、状态机或规范化类型 | 一票否决项 |

建议阈值（用于排序，不是自动裁决）：

```text
拆公共包  ≈  |C(A)| ≥ 2
          ∧  |C(B)| ≥ 2
          ∧  J(A,B) ≤ 0.33
          ∧  D(A,B) 非空
          ∧  !S(A,B)

保留一包  ≈  J(A,B) ≥ 0.6
          ∨  S(A,B)
          ∨  两边共享同一套 canonical 类型
          ∨  其中一边只有 1 个消费者或少量薄函数
```

`J` 和 `D` 都不满足时，不应为了“看起来更模块化”拆包。

### 1.3 三条硬约束

1. **不能靠根包 re-export 维持兼容**。如果 `assets` 根包继续 `type = access.X`，根包就会 import `assets/access`，`assets/access` 又 import `storage`；只 import 根包的消费者仍然拿到旧依赖闭包。拆分必须同时迁移消费者 import，旧别名只能短暂存在，不能长期保留。
2. **不能拆开一个事务/状态机**。同一数据库事务里读写的表、同一把锁保护的状态、同一终态机的 CAS，必须留在一个包或同一私有子域；跨包拆只会把事务句柄和内部类型暴露出去。
3. **公共包名描述能力，不描述消费者**。可以有 `assets/access`、`generation/capability`；不能有 `assets-for-canvas`、`task-for-agent`。后者的门面会重新把“谁在用”写进签名，违反基础能力的单调性。

### 1.4 包级拆分与内部拆分要分开

| 形态 | 适用场景 | 对 import 的影响 |
| --- | --- | --- |
| 公共子包 | 两个能力都有外部消费者，且消费者集合分离 | 消费者直接 import 子包，依赖闭包变小 |
| 同包多文件 | 一个能力面，只是文件太长 | 无 import 收益，只改善可读性 |
| 私有子包 | 业务模块内部的适配器/状态机，不应被外部消费 | 外部 import 不变，内部边界更清楚 |
| 根门面 + 子包 | 只有一个稳定公共入口，子包只是实现 | 根门面 import 全部子包，消费者依赖不下降；除非根包只含 interface/纯类型 |

`task`、`billing` 属于“一个模块、一个门面”，内部拆子包合理，但不应让业务模块分别 import。

---

## 2. 侦察方法：codegraph 发现，`go list` 定案

### 2.1 本轮实际使用的步骤

1. `codegraph sync`：同步了 374 个变更文件（新增 112、修改 219、删除 43，5,831 个节点），确认 task 等新目录进入索引。
2. `codegraph status`：确认索引新鲜后，按 `nodes + edges(kind='calls'|'references'|'instantiates')` 聚合“消费者簇 → 目标包/文件”。
3. `go list -f '{{.ImportPath}} {{join .Imports " "}}' ./...`：生成精确的直接 import 图；它不受 codegraph 符号消歧影响。
4. `go list -deps <pkg>`：看消费者真正编译进来的传递依赖；这是“import 是否变干净”的硬证据。
5. `rg` + 源码：核对事务、锁、导出类型和实际调用点；所有 codegraph 候选都要回到这一层复核。

### 2.2 codegraph 的已知盲区

- `canvas/realtime.go` 在 codegraph 聚合里出现约 25 个消费者，但 `rg` 直接检查 `internal/canvas` import，生产代码只有 `app` 直接引入；其余多数是同名 `Event`/`Presence` 类型的模糊边。
- `generation` 的 capability 字段、`assets` 的 access 函数这类通过 receiver/字段转发的方法，容易漏边或误连。
- 当前 `app` 仍是单包，所谓“app:cloud_agent / app:drama / app:ecommerce”是按文件名前缀做的**代理簇**，不是真实包。它们适合发现候选，不能直接当最终消费者矩阵；app 拆空后必须重算。

因此本文的规则是：**codegraph 只负责提出候选；`go list` 和源码负责裁决。** 单一来源的调用图数字不能写进施工结论。

---

## 3. 当前后端的基础包形状

下表是当前生产代码（排除 `_test.go`）的规模与直接 importer 数，用于判断“是否还存在跨域消费者”：

| 包 | 文件 | 行数 | 导出 | 直接 importer |
| --- | ---: | ---: | ---: | ---: |
| `assets` | 5 | 558 | 24 | 8 |
| `generation` | 14 | 3,880 | 141 | 1（`app`） |
| `platform` | 9 | 1,878 | 33 | 3（`app`、`generation`、`task`） |
| `protocol` | 26 | 6,765 | 103 | 6 |
| `repository` | 129 | 24,567 | 90 | 18 |
| `model` | 72 | 4,742 | 281 | 31 |
| `kernel` | 5 | 334 | 30 | 24 |
| `canvas/commands` | 38 | 12,032 | 53 | 5 |
| `canvas/mediaversions` | 3 | 932 | 28 | 5 |
| `canvas/capability` | 16 | 3,647 | 21 | 8（全部 canvas 家族 + `app`） |
| `task` | 19 | 2,201 | 86 | 1（`app`） |

关键观察：

- `repository`、`model`、`kernel` 的高 fan-in 是底座属性，不是拆分信号。
- `canvas/capability` 的消费者全在 canvas 家族内，外加 app；它不是跨业务域基础包，拆它没有跨域 import 收益。
- `generation`、`task` 当前 top-level importer 很少，是因为 app 还没拆；它们的真实消费者要看 app 内主题簇，且必须在 app 拆空后重算。
- `assets` 是当前少数已经出现**跨域多消费者**、且内部能力依赖不同的包。

---

## 4. 候选 A（P1）：`assets` 拆出 access，根包保留引用/ID

### 4.1 消费者矩阵

| 能力面 | 消费者 |
| --- | --- |
| access/delivery：`AccessOptions`、`ResolveAccess`、`ResourceAccess`、`DeliveryMode` 等 | `app`、`canvas`、`handler` |
| reference/id：`DocumentResourceReference`、`CollectDocumentResourceReferences`、`ResourceID`、`FileURL` 等 | `app`、`canvas`、`canvas/commands`、`canvas/snapshots`、`repository`、`task`、`task/canvasbinding` |

交集是 `{app, canvas}`，并集 8 个包，`J = 2/8 = 0.25`。这不是“两个能力恰好被同一批人使用”，而是两个明显分离的消费者群。

### 4.2 依赖证据

- `assets/access/access.go` 直接 import `kernel`、`model`、`storage`；`assets/references.go` 和 `assets/urls.go` 只依赖标准库；`assets/content_type.go` 只依赖 `mime`/`strings`。
- 拆分前基线：执行 `go list -deps ./internal/canvas/snapshots`、`./internal/repository`、`./internal/task/canvasbinding`、`./internal/canvas/commands`，四者都包含 `assets`，并因 `assets → storage → outbound` 继续包含 `storage`、`outbound`；2026-12-06 收口后，四者的生产依赖已不再包含 `storage`、`outbound`。
- 这些包实际只使用引用/ID 函数，不使用 `ResolveAccess`。所以这是“包级 import 放大”，不是消费者主动需要分发策略。

### 4.3 目标形态

```text
internal/assets              # 引用、ID/URL、内容类型、共享 DTO；不 import storage
internal/assets/access       # 访问/分发策略；import storage/model/kernel
```

具体边界：

- 把 `access.go` 的访问类型和策略移入 `assets/access`；
- `ResourceDelivery` 依赖 `ResourceAccess`，随 access 一起迁，不留在根包；
- 根包保留 `references.go`、`urls.go`、`content_type.go` 和 `model.Resource` 相关 DTO；
- **不要在根包为 access 类型留别名**，否则根包重新 import access，拆分收益归零；
- 消费者逐处改 import：`handler`/app 资源分发走 `assets/access`，`repository`/task/canvas snapshots 只走 `assets`。

> 2026-12-06 已完成门面、消费者迁移和实现收口：`docs/design/assets-access-facade-and-migration.md`。根包不留 access 别名，四个引用型生产包的 `storage/outbound` 传递依赖已消失。

### 4.4 验收

拆分后至少验证：

```bash
cd backend
go test ./internal/assets/... ./internal/canvas/snapshots ./internal/repository ./internal/task/canvasbinding
go list -deps ./internal/canvas/snapshots ./internal/repository ./internal/task/canvasbinding
```

`go list -deps` 不再包含 `internal/storage` 和 `internal/outbound`（除非某个包本来就有别的直接依赖）。这是比“看起来更干净”更可靠的验收标准。

风险主要在类型迁移和测试：`ResourceAccess`/`ResourceDelivery` 的 JSON 字段不能变；`handler/resource_delivery.go` 仍要保留原来的 HTTP 行为；`assets/access_test.go` 和 content-delivery 测试随包迁移。

**不建议把 `content_type`、`urls` 再各拆一个包**：它们没有独立消费者，也没有独立的重依赖，继续拆只会增加 import 噪声。

---

## 5. 候选 B（P1，但排在 B1 后）：`generation` 的能力面

### 5.1 当前异质性

`generation` 有 14 个生产文件、3,880 行、141 个导出，至少混了三类东西：

| 能力面 | 文件/符号 | 当前消费证据 |
| --- | --- | --- |
| 模型能力配置/校验 | `types.go` 的 `ModelCapabilityConfig` 系列；B1 后并入的 `capability_*.go` | app:other 大量使用；app:cloud_agent、app:canvas、app:drama 使用 video/text capability 类型 |
| 生成执行/协议运行时 | `engine.go`、`protocol_*.go`、`cancellation.go`、`progress.go`、`polling` | app:provider 使用 protocol runtime/cancellation；task 使用终态错误 |
| workflow 字段 | `workflow_field.go` | app:workflow 20 条触点 |

这说明它不是一个单一能力面：能力配置是“纯规则/目录”，执行器是“带 I/O 的运行时”，workflow 字段是“特定协议输入形状”。B1 先把 app 的能力类型合并进 `generation` 是正确的前置；合并完成后不应继续把三件事永久塞在同一个包。

### 5.2 先修一条传递依赖

当前实测：

```text
generation
  → platform
      → host.go
          → repository
```

具体是 `generation/types.go:538` 只用了 `platform.FirstJSONString`，而 `platform/host.go:8` import `repository`。结果 `go list -deps ./internal/generation` 里出现 `repository`，尽管 generation 的领域规则并不需要持久化层。

建议先做小修，不要因此拆 `platform`：

- 把 `OptionalJSONString` / `RequireJSONString` / `FirstJSONString` 移到无内部依赖的纯包（`kernel` 或 `kernel/jsonutil`）；
- generation 改 import 纯包，`go list -deps ./internal/generation` 不再出现 `repository`；
- 这属于“提取一个通用纯函数”，不是“拆基础能力包”。

### 5.3 再评估能力级拆分

B1 完成、单一真相落位后，按以下方向复核：

```text
generation/capability     # capability types + decode/defaults/validate；纯规则，不 import outbound/platform/repository
generation/engine         # Engine、协议运行时、取消、进度；可 import protocol/outbound/platform
generation/workflow       # WorkflowField；只服务 workflow 输入
generation                # 根包只保留必须跨三者共享的小合同，或直接由 engine 作为根
```

约束：

- `capability` 不能 import `engine`，否则纯规则又拖回 I/O；
- `engine` 可以 import `capability` 与共享合同，但不能反向；
- `workflow` 与 `engine` 不互相 import；如果 `Config.WorkflowFields` 让共享合同同时依赖二者，先把 workflow 字段改成独立的 `WorkflowConfig`，不要用 `any` 绕过；
- 消费者按需 import 子包；不在根包做全量 re-export。

拆分顺序建议：**P0 修 platform 泄漏 → B1 完成 capability 单一真相 → 再拆 `generation/capability`**。在 B1 未完成时拆，会把两套 capability 真相分布到两个路径，风险高于收益。

---

## 6. 候选 C（P2/观察）：`platform` 先提取，不整体拆

`platform` 只有 9 个文件，但混了：

- 纯 JSON helper；
- runtime policy / feature availability；
- coordination / worker runtime；
- host/Service（依赖 `repository`）。

当前只有 `app` 同时使用完整 `platform.Service`，`generation` 只用一个 JSON helper，`task` 只用 runtime policy。这个形状说明：

- **不应该按文件把 platform 拆成 4–5 个公共包**；消费者太少，拆完只是把 import 变长；
- 应该先提取“被错误共享的纯函数”（见 5.2）；
- 如果后续 app 拆空后发现 cloud_agent、drama、ecommerce 需要不同的 runtime policy/coordination 子面，再把 `platform` 的纯规则与 host/Service 分离。

这是本文的反向例子：**消费者分离是拆分信号，但一个通用 helper 被一个域借用，不等于该 helper 所在包值得拆。**

---

## 7. 候选 D（P2/观察）：`protocol` 的独立子面

`protocol` 有 26 文件 / 6,765 行，内部至少有三类：

- adapter/manifest/registry 核心协议；
- `payment_rpc.go` 支付插件 RPC；
- `text_agent_stream_parser.go` 文本流解析。

当前它被 `app`、`generation`、`handler`、`payment`、`task`、`task/runtime` 直接 import，但核心协议类型被 generation 和 app 共用，不能按 vendor 文件切。可观察的候选是：

- `protocol/payment`：由 billing/payment 消费；
- `protocol/textstream`：由文本流/SSE 消费。

这两个子面只有在 `go list -deps` 证明拆分能让 `generation`/`task` 少拉依赖时才立项；否则保留单包。**不要按 `dashscope_*`、`volcengine_*` 这类供应商文件拆包**，它们共享同一套 manifest/registry 语义。

---

## 8. 不拆清单：这些包应保持一个公共面

| 包 | 不拆理由 | 正确做法 |
| --- | --- | --- |
| `repository` | 18 个直接 importer；跨实体事务、历史投影、任务绑定都共享同一 `*gorm.DB`；按 aggregate 拆会把事务句柄/表关系暴露成跨包协议 | 保持单一 adapter；消费者定义窄 Port，由组合根注入；禁止业务包 import `repository` 的具体方法面 |
| `model` | 31 个 importer，跨域共享实体与 JSON 字段，拆开会产生类型循环和重复模型 | 只拆文件/文件组，不拆包；字段语义由所属域定义 |
| `kernel` | 24 个 importer，错误码/基础工具本身就是通用底座；拆成多个小包会制造 import 噪声 | 保持单包；只接受无依赖的纯函数迁入 |
| `canvas/commands` | 12k 行、5 个 importer，但核心是同一个 CAS/回执/回滚状态机；按命令族拆会破坏事务不变量 | 同包内按命令族分文件；对外仍是统一 Mutate 门面 |
| `task` | 当前只有一个 `app` importer，公共面应是 Query/Submit/Receipt；拆成 query/submit 两个公共包会让消费者同时 import 两包 | 保持一个 Facade；内部 admission/lifecycle/output 可作为私有子包 |
| `billing`（规划中） | 计费的状态机、订单和退款必须在一个语义边界内；业务模块只应看到订单级单调动作 | 一个 `billing.Service`；内部 credit/order/payment/settlement 私有子包 |
| `canvas/capability` | 8 个 importer 全部是 canvas 家族 + app；field/descriptor/registry 的边界虽然可再分，但没有跨业务消费者 | 先按文件组整理；只有 canvas 家族外出现独立消费者时再拆 |
| `protocol` 的 vendor 适配文件 | 共享 manifest/registry 和协议类型；按供应商拆会复制注册逻辑 | 保持单包；只考虑 payment/textstream 这类真正独立的子面 |

---

## 9. 落地顺序与验收

| 序 | 动作 | 前置 | 验收 |
| --- | --- | --- | --- |
| 0 | 记录当前 `go list -deps` 基线：`generation`、`assets` 的四个引用消费者、`canvas/commands` | 无 | 结果存档，后续对比 |
| 1 | 修 `generation → platform → repository` 传递依赖：JSON helper 移到纯包 | 无 | `go list -deps ./internal/generation` 不再含 `repository` |
| 2 | `assets` 拆 `assets/access`；消费者改 import，根包不留 access 别名（`ResourceStream` 共享 DTO 别名保留） | 1 完成或并行 | `go list -deps` 的四个引用消费者不再含 `storage/outbound`；assets 测试通过 |
| 3 | B1 能力单一真相落地 | `generation` 接线 | `ModelCapabilityConfig` 只有一份真相；服务别名改指 generation |
| 4 | 拆 `generation/capability`；视情况再拆 `generation/workflow` | 3 完成 | capability 子包无 I/O 依赖；engine 不反向 import 业务；目标测试通过 |
| 5 | 观察 `platform`/`protocol`，只在 `go list -deps` 有实证收益时动手 | 4 之后 | 不新增无消费者的公共包 |

每步一意图一提交；不新增 `package_roles.go` 顶级包，优先用现有包的子包；不保留长期兼容别名。

### 9.1 结构守卫

现有 `internal/architecture` 只能可靠检查**直接 import**；本文的传递依赖问题需要额外验证：

- 在对应包的契约测试里加一个 `go list -deps` 断言，或由 CI 脚本对白名单包做传递依赖检查；
- 若新增顶级包，登记到 `package_roles.go`；子包随现有域包继承角色，不重复分类；
- 不允许通过 `any`/反射把类型依赖藏掉；
- 拆包后更新窄测试 `policy.packages` 的 `directory → group + pattern`，否则测试仍落到全量。

### 9.2 每批最小验证

| 批次 | 命令 |
| --- | --- |
| `assets` | `cd backend && go test ./internal/assets/... ./internal/canvas/snapshots ./internal/repository ./internal/task/canvasbinding`；再跑 `go list -deps` 对比 |
| `generation` P0 | `cd backend && go test ./internal/generation ./internal/handler`；`go list -deps ./internal/generation` |
| `generation` 二级拆分 | `cd backend && go test ./internal/generation/... ./internal/app -run 'TestModelCapability|TestGeneration'`；`go list -deps` 检查 capability 子包 |
| 文档/守卫 | `cd backend && go test -count=1 ./internal/architecture`（只在改守卫或子包登记时） |

本文只新增文档，没有改生产代码，因此没有运行构建/测试；以上命令是后续施工的验收门槛，不是本轮已通过的结果。

---

## 10. 开放问题

1. `assets/access` 是否最终有独立于 canvas 的第二个业务消费者？当前 `app`/`canvas`/`handler` 三个消费者已经足够，但若未来资源分发统一到独立服务，包名和 Port 需要再评估。
2. `generation/capability` 是否应在 B1 之前先以文件组形式落位，等消费者拆分后再升级为子包？本文建议先完成 B1，再做包级拆分。
3. app 拆空后，cloud_agent/drama/ecommerce 是否会同时 import `generation` 和 `task`？如果会，应按“消费者 × 能力面”重算矩阵，而不是沿用本文的 app 文件名代理。
4. `platform` 的 `Host`/`Service` 是否属于基础能力，还是应归入 app 的组合根适配？在 app 拆空前不做结论。

---

## 11. 证据附录

本轮在本地集成分支 `d2a9b092a` 实际执行并核对过的命令/结果；PR 目标 `bashart/main` 为 `6a19bbe6a`：

```text
codegraph sync
  Synced 374 changed files
  Added: 112, Modified: 219, Removed: 43 - 5,831 nodes

codegraph status
  Files: 4,888
  Nodes: 83,427
  Edges: 295,344
  [OK] Index is up to date

go list -deps ./internal/canvas/snapshots
go list -deps ./internal/repository
go list -deps ./internal/task/canvasbinding
go list -deps ./internal/canvas/commands
  -> 均包含 yingce/backend/internal/assets
  -> 均包含 yingce/backend/internal/storage
  -> 均包含 yingce/backend/internal/outbound

go list -deps ./internal/generation
  -> 包含 yingce/backend/internal/platform
  -> 包含 yingce/backend/internal/repository
  -> 包含 yingce/backend/internal/outbound
```

代码锚点：

- `backend/internal/assets/access/access.go`：`storage` 依赖所在；
- `backend/internal/assets/references.go`、`urls.go`：纯引用/ID 能力；
- `backend/internal/canvas/snapshots/history.go`：只用 `CollectOwnedDocumentReferences`、`SortedIDs`；
- `backend/internal/repository/canvas_history.go`、`canvas_command_projection.go`：只用文档引用；
- `backend/internal/generation/types.go:538`：`platform.FirstJSONString`；
- `backend/internal/platform/host.go:8`：`repository` import；
- `backend/internal/canvas/realtime.go`：codegraph 同名边误报的样例，实际只有 `app` 直接 import `canvas`。
