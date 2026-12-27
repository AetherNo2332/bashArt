# 消费包与能力包对齐（2026-12-17 裁决）

> 状态：**已裁决**。根 `AGENTS.md §3.3` 是施工摘要，本文是可回溯的设计记录。
> 关联：`docs/design/gen2/canvas-identity-integration-2026-12-16.md`（identity 判例）、
> `docs/design/gen2/domain-package-discipline-2026-12-14.md` §3.7（业务域薄、能力包厚）。
>
> **2026-12-27 修订（`admin-rulings-2026-12-24.md` §1 X13，用户确认）**：档③「薄转发端口」收紧为「别名转发端口」——消费端口签名直接引用提供方 `api` DTO（保留本域导出名用 `type X = 提供方api.X` 别名）；原文「消费包 `api/deps.go` 只声明自有类型窄端口」**已废止**，不得据此另造同形类型。下表档③行与 §4 已同步；其余 2026-12-17 原文保留作可回溯记录。

## 1. 裁决

**消费端优先对齐能力包公开契约：能力包是供多个消费包共同使用的高层基座，消费包（`modules/*`）适配能力包，而不是让能力包为单一消费方改形，也不在 `assembly/` 另造翻译 / 投影 / 缓存接线层。**

能力包对外暴露的能力不够时，**扩展的是能力包自己的 `api/` 合同与实现**（例如 canvas 等业务域消费生成侧 DTO 遇到缺口 → 扩生成侧 / 对应能力包的能力），不得在消费包另造等价类型，也不得把 `assets` 这类业务能力包 DTO 下沉 `foundation/`。

判例 canvas ↔ identity：`Principal` / `AccessRequest` / `Capability` 是业务中立的身份纯值词汇，下沉 `foundation/identity`，`modules/canvas/api` 与 `capability/identity/api` 都别名同一类型；`canvasapi.Authorizer` 与 `TargetAuthorizer.Authorize` 逐字一致；`identity.Module` 零适配器直注；`assembly/canvas.go` 用 `var _ canvasapi.Authorizer = (*identity.Module)(nil)` 固定。`foundation/` 只收业务中立纯值 / 底层公共契约（`identity` 词汇、`tx` / `sqltext` 纯层，以及更底层、被多消费方共用的 **generation 侧共享契约**才是候选），**不是 capability DTO 的投放处**。

## 2. 对齐优先级（能上就不下）

| 档 | 何时用 | 做法 | 禁止 |
| --- | --- | --- | --- |
| **① 消费端对齐能力包契约（首选）** | 消费包需要某能力包能力（含 DTO） | 端口语义、方法形状与 DTO 归属对齐能力包公开契约；能力不足先扩能力包 `api/` 合同与实现，再经 `assembly/` 注入；DTO 留在能力包 `api/` | 为单一消费方让能力包改形后另造第二份契约；把 `assets` 等业务 DTO 下沉 foundation |
| **② 零适配器直注** | 能力包 `Module` 方法集已满足消费包端口 | 直接注入 `*capability/<x>.Module`；`assembly/` 加编译期断言；只有业务中立纯值词汇才考虑下沉 `foundation/<轴>` 并由两侧别名（identity 判例） | 写身份投影、Grant 翻译、TTL 缓存适配器 |
| **③ 别名转发端口** | 能力包 DTO 形态与消费包自有类型确需隔离 | 消费端口签名直接引用提供方 `api` DTO；保留本域导出名时用 `type X = 提供方api.X` 别名；`assembly/` 只做语义映射（含错误映射）与单行转发（X13 修订；原「只声明自有类型窄端口」已废止） | 另声明自有类型 / 同形副本（同名或换名复制字段）；只做同形字段搬运的投影 / 适配层；适配器重算能力规则（计费 / 权限 / 幂等键 / URL 签发 / 模型能力事实） |
| **④ 反向消费（不建端口）** | 能力包是画布门面的消费方，或比消费包更底层 | 消费包只提供稳定门面，不建出向端口、不直接连接 | **generation 不直接与 canvas 相连**：后期 canvas 只通过 `task` 提交生成任务，`generation` 更底层（由 task / worker 驱动）；canvas 不建出向 generation 端口 |

## 3. 口径修正与能力包盘点（2026-12-17）

实际落盘的能力包（截至 2026-12-20 复核）：assets / audit / billing / channeladmin / generation / identity /
logicalmodel / policysettings / protocol / provider / **task** / **eventbus**（task、eventbus 截至本次复核已落盘）；
当前树另见 affiliate / agentgateway / announcements / mail / payment。原"尚无 `task`、`eventbus` 能力包"的口径已过时；
`skills` / `tools` / `authz` / `storage` 仍无对应目录。

> 2026-12-20 复核：上列盘点仅将 `task` / `eventbus` 由原"尚无"口径改为"已落盘"，属事实盘点更新；§1 裁决、§2 对齐优先级四档表与 §4 守卫口径维持 2026-12-17 裁决原文不变，保持可回溯。`task` / `eventbus` 的接线成熟度（canvas 侧 `ChangeSource` / 事件游标 / `Subscribe` 消费接线）本批未验证，不据此判定完全可用。

| 能力包 | 与 canvas 的关系 | 现状 / 对齐要求 |
| --- | --- | --- |
| **identity** | 已在用：`Authorizer` 端口 | **已零适配器对齐**；`"canvas"` 已在默认 identity scopes 注册 |
| **assets** | 设计上的 `AssetResolver` 端口（资产引用 / 版本钉住） | **DTO 留 `capability/assets/api`，不下沉 foundation**；能力不足扩 assets 合同。**assets 还须提供按 scope 查询归属的能力**（如 `canvasId` / project / `userId` 下的归属），具体怎么 scope 由对应编排处（canvas / 项目域等）决定，assets 只提供通用 scope 查询、不自认业务对象。canvas 端口按①对齐、必要时③薄转发；canvas 侧 `refs` / `slot` / 资产字段仍未实现 |
| **logicalmodel** | **模型内容唯一来源**：模型目录、能力规格与默认值（`Directory` / `Revision.CapabilitySpecJSON` / `DefaultOptionsJSON`） | 文档口径已修正：不再写 "generation 的模型目录"；canvas 只把 `model` 当字符串字段存储，**本批不建端口**；将来做提交前模型能力约束时，事实归 logicalmodel，`generation` 只消费规格做冻结 |
| **generation** | **不与 canvas 直接相连**：更底层，由 task / worker 驱动；canvas 后期只经 `task` 提交生成任务 | canvas **不建出向 generation 端口**；generation 与下游共享的底层公共契约（冻结 / 引用 / 协议基础件）才是下沉 foundation 的候选，不是 assets 等业务 DTO；canvas 侧 `submission` / `refs` 尚未实现 |
| **audit** | 管理审计 | canvas 当前不建端口（写路径已有命令日志）；`Entry` 已在业务中立的 `foundation/audit`，将来可由窄端口对齐 |
| **policysettings** | 策略 / 限额 / 开关 | canvas 当前无开关与限额需求，不建端口；将来按①对齐能力包契约、必要时③别名转发（X13），**不下沉 DTO 到 foundation** |
| **billing** | 不相关：计价 / 扣减归 task → generation 提交编排 | canvas 不在提交写路径，**不得**为 canvas 建计费端口 |
| **protocol / provider / channeladmin** | 生成执行 / 上游管道内部能力 | 与 canvas 无直接端口关系；由 task / generation 侧消费 |
| **task / eventbus（已落盘，接线成熟度待验证）** | `backend/capability/task/api/contract.go` 的 `ControlPlane` 提供 `SubmitForPrincipal` / `SubmitControlLease` / `QuoteTask` / `Snapshot` / `CancelTask` / `TypeForCapability`；`backend/capability/eventbus/api/contract.go` 的 `Bus` 提供 `Publish` / `Subscribe`。`ChangeSink` 已声明（当前由 `assembly/canvas.go` 的 `canvasSink` 经共享 KV seam 实现） | 能力包已落盘（2026-12-20 复核）；`ChangeSource` / 事件游标与 canvas 侧的接线成熟度尚未验证，不夸大为完全可用；对齐仍按①②③，canvas 的生成提交只经 task，不造占位端口 |

## 4. 守卫口径（提示方法，不判红）

`backend/scripts/arch/align_advisory.go` 在 G1–G7 之外运行**不判红**的对齐提示：

- 扫描每个 `modules/<d>/api/deps.go` 的导出端口接口；
- 若某 `capability/<x>` 根包 `Module` 的导出方法集满足端口（方法名 + 参数/返回个数）→ 输出
  `arch: observe: capability alignment: …`，提示直注与编译期断言（`assembly/` 已有断言则标注
  `compile-time assertion present`）；
- 否则若与某 `capability/<x>/api/contract.go` 的导出合同接口同形 → 提示**消费端对齐该能力包
  契约**：DTO 留在能力包 `api/`、能力不足先扩能力包合同与实现、`assembly/` 仅做别名直传与
  语义 / 错误映射（不做同形字段搬运；X13 修订）、
  **不提示把 DTO 下沉 foundation**；
- 不匹配则静默；**永不产生 Finding、不改变退出码**。实际判红仍是 G1–G7 的性质守卫（G2 依赖
  方向、G3 端口引用面、`api/` 种类白名单）。
- 夹具覆盖：直注提示、断言已存在、合同同形对齐提示（断言不出现下沉 foundation 建议）、无对应时静默（`align_advisory_test.go`）。